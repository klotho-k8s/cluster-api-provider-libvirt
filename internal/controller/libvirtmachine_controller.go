/*
Copyright 2026 Luther Monson.

Licensed under the MIT License. See LICENSE in the project root for details.
*/

package controller

import (
	"context"
	"fmt"

	"github.com/pkg/errors"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/tools/record"
	"k8s.io/klog/v2"
	"k8s.io/utils/ptr"
	clusterv1 "sigs.k8s.io/cluster-api/api/core/v1beta2"
	"sigs.k8s.io/cluster-api/util"
	"sigs.k8s.io/cluster-api/util/annotations"
	"sigs.k8s.io/cluster-api/util/conditions"
	"sigs.k8s.io/cluster-api/util/patch"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	ctrlutil "sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/log"

	infrav1 "github.com/klotho-k8s/cluster-api-provider-libvirt/api/v1alpha1"
	"github.com/klotho-k8s/cluster-api-provider-libvirt/internal/service/vmservice"
	"github.com/klotho-k8s/cluster-api-provider-libvirt/pkg/libvirt"
)

// ClientFactory builds a libvirt.Client for a cluster's connection URI and
// optional credentials Secret data. The production factory connects to libvirtd;
// tests can inject one returning a fake. The returned client is Close()d at the
// end of each reconcile.
type ClientFactory func(ctx context.Context, uri string, secretData map[string][]byte) (libvirt.Client, error)

// LibvirtMachineReconciler reconciles a LibvirtMachine object.
type LibvirtMachineReconciler struct {
	client.Client
	Scheme   *runtime.Scheme
	Recorder record.EventRecorder
	// NewClient builds the per-cluster libvirt connection from the
	// LibvirtCluster's connectionURI and credentials Secret.
	NewClient ClientFactory
}

// SetupWithManager sets up the controller with the Manager.
func (r *LibvirtMachineReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&infrav1.LibvirtMachine{}).
		Watches(
			&clusterv1.Machine{},
			handler.EnqueueRequestsFromMapFunc(util.MachineToInfrastructureMapFunc(infrav1.GroupVersion.WithKind(infrav1.LibvirtMachineKind))),
		).
		Complete(r)
}

// +kubebuilder:rbac:groups=infrastructure.cluster.x-k8s.io,resources=libvirtmachines,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=infrastructure.cluster.x-k8s.io,resources=libvirtmachines/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=infrastructure.cluster.x-k8s.io,resources=libvirtmachines/finalizers,verbs=update
// +kubebuilder:rbac:groups=infrastructure.cluster.x-k8s.io,resources=libvirtmachinetemplates,verbs=get;list;watch
// +kubebuilder:rbac:groups=cluster.x-k8s.io,resources=machines;machines/status,verbs=get;list;watch
// +kubebuilder:rbac:groups="",resources=secrets,verbs=get;list;watch
// +kubebuilder:rbac:groups="",resources=events,verbs=get;list;watch;create;update;patch

// Reconcile moves the current state of a LibvirtMachine closer to its desired
// state.
func (r *LibvirtMachineReconciler) Reconcile(ctx context.Context, req ctrl.Request) (_ ctrl.Result, reterr error) {
	logger := log.FromContext(ctx)

	libvirtMachine := &infrav1.LibvirtMachine{}
	if err := r.Get(ctx, req.NamespacedName, libvirtMachine); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	machine, err := util.GetOwnerMachine(ctx, r.Client, libvirtMachine.ObjectMeta)
	if err != nil {
		// The owner Machine OwnerRef is set but the Machine is gone. Without this
		// branch a being-deleted LibvirtMachine would error-loop forever and never
		// drop its finalizer, blocking cluster deletion. Mirror the CAPD/CAPMOX
		// unblock behavior.
		if apierrors.IsNotFound(err) {
			if !libvirtMachine.DeletionTimestamp.IsZero() {
				logger.Info("Owner Machine not found while LibvirtMachine is being deleted; removing finalizer to unblock cluster delete. The underlying domain may still exist and should be verified by an administrator.")
				if ctrlutil.RemoveFinalizer(libvirtMachine, infrav1.MachineFinalizer) {
					if err := r.Update(ctx, libvirtMachine); err != nil {
						return ctrl.Result{}, errors.Wrap(err, "removing finalizer after owner Machine not found")
					}
				}
				return ctrl.Result{}, nil
			}
			logger.Info("Owner Machine not found and LibvirtMachine is not being deleted; skipping reconcile.")
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}
	if machine == nil {
		logger.Info("Machine Controller has not yet set OwnerRef")
		return ctrl.Result{}, nil
	}

	logger = logger.WithValues("machine", klog.KObj(machine))

	cluster, err := util.GetClusterFromMetadata(ctx, r.Client, machine.ObjectMeta)
	if err != nil {
		logger.Info("Machine is missing cluster label or cluster does not exist")
		return ctrl.Result{}, nil
	}

	if annotations.IsPaused(cluster, libvirtMachine) {
		logger.Info("LibvirtMachine or linked Cluster is marked as paused, not reconciling")
		return ctrl.Result{}, nil
	}

	logger = logger.WithValues("cluster", klog.KObj(cluster))

	libvirtCluster := &infrav1.LibvirtCluster{}
	infraClusterKey := client.ObjectKey{
		Namespace: libvirtMachine.Namespace,
		Name:      cluster.Spec.InfrastructureRef.Name,
	}
	if err := r.Client.Get(ctx, infraClusterKey, libvirtCluster); err != nil {
		logger.Info("LibvirtCluster is not available yet")
		return ctrl.Result{}, nil
	}

	patchHelper, err := patch.NewHelper(libvirtMachine, r.Client)
	if err != nil {
		return ctrl.Result{}, errors.Wrap(err, "failed to init patch helper")
	}
	defer func() {
		if err := patchHelper.Patch(ctx, libvirtMachine); err != nil && reterr == nil {
			reterr = err
		}
	}()

	// Build the per-cluster libvirt connection. Every path that touches the host
	// (create, start, destroy, undefine) needs it.
	lvClient, err := r.libvirtClientFor(ctx, libvirtCluster)
	if err != nil {
		return ctrl.Result{}, errors.Wrap(err, "connecting to libvirtd")
	}
	defer func() { _ = lvClient.Close() }()

	scope := &vmservice.Scope{
		Client:         lvClient,
		Cluster:        cluster,
		LibvirtCluster: libvirtCluster,
		Machine:        machine,
		LibvirtMachine: libvirtMachine,
		Logger:         logger,
	}

	if !libvirtMachine.DeletionTimestamp.IsZero() {
		return r.reconcileDelete(ctx, scope)
	}

	return r.reconcileNormal(ctx, scope, patchHelper)
}

func (r *LibvirtMachineReconciler) reconcileNormal(ctx context.Context, scope *vmservice.Scope, patchHelper *patch.Helper) (ctrl.Result, error) {
	libvirtMachine := scope.LibvirtMachine

	if !ptr.Deref(scope.Cluster.Status.Initialization.InfrastructureProvisioned, false) {
		scope.Logger.Info("Cluster infrastructure is not ready yet")
		conditions.Set(libvirtMachine, metav1.Condition{
			Type:   infrav1.LibvirtMachineVirtualMachineProvisionedCondition,
			Status: metav1.ConditionFalse,
			Reason: infrav1.LibvirtMachineVirtualMachineProvisionedWaitingForClusterInfrastructureReason,
		})
		return ctrl.Result{}, nil
	}

	if scope.Machine.Spec.Bootstrap.DataSecretName == nil {
		scope.Logger.Info("Bootstrap data secret reference is not yet available")
		conditions.Set(libvirtMachine, metav1.Condition{
			Type:   infrav1.LibvirtMachineVirtualMachineProvisionedCondition,
			Status: metav1.ConditionFalse,
			Reason: infrav1.LibvirtMachineVirtualMachineProvisionedWaitingForBootstrapDataReason,
		})
		return ctrl.Result{}, nil
	}

	// Register the finalizer before any domain is created so a delete can never
	// orphan a domain. Persist it immediately: the deferred status patch is not
	// enough, because a crash between domain creation and that patch would lose
	// the finalizer and leak the domain.
	if ctrlutil.AddFinalizer(libvirtMachine, infrav1.MachineFinalizer) {
		if err := patchHelper.Patch(ctx, libvirtMachine); err != nil {
			return ctrl.Result{}, errors.Wrap(err, "failed to persist finalizer")
		}
	}

	bootstrapData, err := r.getBootstrapData(ctx, scope)
	if err != nil {
		return ctrl.Result{}, err
	}
	scope.BootstrapData = bootstrapData

	dom, err := vmservice.ReconcileVM(ctx, scope)
	if err != nil {
		scope.Logger.Error(err, "error reconciling domain")
		conditions.Set(libvirtMachine, metav1.Condition{
			Type:    infrav1.LibvirtMachineVirtualMachineProvisionedCondition,
			Status:  metav1.ConditionFalse,
			Reason:  infrav1.LibvirtMachineVirtualMachineProvisionedProvisionFailedReason,
			Message: err.Error(),
		})
		return ctrl.Result{}, errors.Wrap(err, "failed to reconcile domain")
	}

	if libvirtMachine.Status.VMState != infrav1.VirtualMachineStateReady {
		scope.Logger.Info("domain is not ready yet", "state", libvirtMachine.Status.VMState, "domainState", dom.State)
		conditions.Set(libvirtMachine, metav1.Condition{
			Type:   infrav1.LibvirtMachineVirtualMachineProvisionedCondition,
			Status: metav1.ConditionFalse,
			Reason: infrav1.LibvirtMachineVirtualMachineProvisionedWaitingForAddressesReason,
		})
		return ctrl.Result{RequeueAfter: infrav1.DefaultReconcilerRequeue}, nil
	}

	libvirtMachine.Status.Initialization.Provisioned = ptr.To(true)
	conditions.Set(libvirtMachine, metav1.Condition{
		Type:   infrav1.LibvirtMachineVirtualMachineProvisionedCondition,
		Status: metav1.ConditionTrue,
		Reason: "Provisioned",
	})
	scope.Logger.Info("LibvirtMachine is ready", "providerID", libvirtMachine.Spec.ProviderID)

	return ctrl.Result{}, nil
}

func (r *LibvirtMachineReconciler) reconcileDelete(ctx context.Context, scope *vmservice.Scope) (ctrl.Result, error) {
	scope.Logger.Info("Handling deleted LibvirtMachine")

	conditions.Set(scope.LibvirtMachine, metav1.Condition{
		Type:   infrav1.LibvirtMachineVirtualMachineProvisionedCondition,
		Status: metav1.ConditionFalse,
		Reason: infrav1.LibvirtMachineVirtualMachineProvisionedDeletingReason,
	})

	done, err := vmservice.DeleteVM(ctx, scope)
	if err != nil {
		return ctrl.Result{}, err
	}
	if !done {
		// A domain state transition happened (destroy or undefine); requeue to
		// continue.
		return ctrl.Result{RequeueAfter: infrav1.DefaultReconcilerRequeue}, nil
	}

	ctrlutil.RemoveFinalizer(scope.LibvirtMachine, infrav1.MachineFinalizer)
	return ctrl.Result{}, nil
}

// libvirtClientFor builds the per-cluster libvirt connection, loading the
// optional credentials Secret referenced by the LibvirtCluster.
func (r *LibvirtMachineReconciler) libvirtClientFor(ctx context.Context, libvirtCluster *infrav1.LibvirtCluster) (libvirt.Client, error) {
	var secretData map[string][]byte
	if ref := libvirtCluster.Spec.SecretRef; ref != nil && ref.Name != "" {
		secret := &corev1.Secret{}
		key := types.NamespacedName{Namespace: libvirtCluster.Namespace, Name: ref.Name}
		if err := r.Client.Get(ctx, key, secret); err != nil {
			return nil, errors.Wrapf(err, "failed to retrieve credentials secret %s", key)
		}
		secretData = secret.Data
	}
	return r.NewClient(ctx, libvirtCluster.Spec.ConnectionURI, secretData)
}

// getBootstrapData returns the decoded bootstrap secret for the machine.
func (r *LibvirtMachineReconciler) getBootstrapData(ctx context.Context, scope *vmservice.Scope) ([]byte, error) {
	secret := &corev1.Secret{}
	key := types.NamespacedName{
		Namespace: scope.LibvirtMachine.Namespace,
		Name:      *scope.Machine.Spec.Bootstrap.DataSecretName,
	}
	if err := r.Client.Get(ctx, key, secret); err != nil {
		return nil, errors.Wrapf(err, "failed to retrieve bootstrap data secret %s", key)
	}
	value, ok := secret.Data["value"]
	if !ok {
		return nil, fmt.Errorf("bootstrap data secret %s is missing the \"value\" key", key)
	}
	return value, nil
}
