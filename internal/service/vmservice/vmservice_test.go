/*
Copyright 2026 Luther Monson.

Licensed under the MIT License. See LICENSE in the project root for details.
*/

package vmservice

import (
	"context"
	"testing"

	"github.com/go-logr/logr"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	clusterv1 "sigs.k8s.io/cluster-api/api/core/v1beta2"

	infrav1 "github.com/klotho-k8s/cluster-api-provider-libvirt/api/v1alpha1"
	"github.com/klotho-k8s/cluster-api-provider-libvirt/pkg/libvirt"
	lvfake "github.com/klotho-k8s/cluster-api-provider-libvirt/pkg/libvirt/fake"
)

func newScope(client libvirt.Client) *Scope {
	return &Scope{
		Client:         client,
		Cluster:        &clusterv1.Cluster{ObjectMeta: metav1.ObjectMeta{Name: "c1"}},
		LibvirtCluster: &infrav1.LibvirtCluster{Spec: infrav1.LibvirtClusterSpec{ConnectionURI: "qemu+tcp://host1/system"}},
		Machine:        &clusterv1.Machine{ObjectMeta: metav1.ObjectMeta{Name: "node0"}},
		LibvirtMachine: &infrav1.LibvirtMachine{
			ObjectMeta: metav1.ObjectMeta{Name: "node0"},
			Spec: infrav1.LibvirtMachineSpec{
				Image:       "ubuntu-24.04.qcow2",
				StoragePool: "default",
				CPUCount:    2,
				MemoryMiB:   2048,
			},
		},
		BootstrapData: []byte("#cloud-config\n"),
		Logger:        logr.Discard(),
	}
}

func TestReconcileVM_CreatesWhenAbsent(t *testing.T) {
	client := lvfake.New()
	s := newScope(client)

	dom, err := ReconcileVM(context.Background(), s)
	require.NoError(t, err)
	require.Equal(t, 1, client.CreateCalls, "should have created a domain")
	require.Equal(t, 1, client.StartCalls, "should have started the domain")
	require.NotNil(t, client.LastCreateInput)
	require.Equal(t, []byte("#cloud-config\n"), client.LastCreateInput.BootstrapData, "bootstrap data must cross to the client")
	require.Equal(t, "node0", client.LastCreateInput.Hostname)
	require.Equal(t, int64(2048)*mibToBytes, client.LastCreateInput.MemoryBytes)
	require.NotNil(t, s.LibvirtMachine.Status.Adopted)
	require.False(t, *s.LibvirtMachine.Status.Adopted, "freshly created domain is not adopted")
	require.Equal(t, "libvirt://host1/"+dom.UUID, s.LibvirtMachine.Spec.ProviderID)
}

func TestReconcileVM_AdoptsExisting(t *testing.T) {
	client := lvfake.New()
	client.Domains["node0"] = &libvirt.Domain{Name: "node0", UUID: "abc-123", State: libvirt.StateRunning}
	client.Addresses["node0"] = []string{"192.168.122.5"}
	s := newScope(client)

	_, err := ReconcileVM(context.Background(), s)
	require.NoError(t, err)
	require.Equal(t, 0, client.CreateCalls, "existing domain must be adopted, not re-created")
	require.Equal(t, 0, client.StartCalls, "already-running adopted domain must not be restarted")
	require.NotNil(t, s.LibvirtMachine.Status.Adopted)
	require.True(t, *s.LibvirtMachine.Status.Adopted)
	require.Equal(t, "libvirt://host1/abc-123", s.LibvirtMachine.Spec.ProviderID)
	require.Equal(t, infrav1.VirtualMachineStateReady, s.LibvirtMachine.Status.VMState)
}

func TestReconcileVM_UsesDomainNameOverride(t *testing.T) {
	client := lvfake.New()
	client.Domains["cluster-bootstrap"] = &libvirt.Domain{Name: "cluster-bootstrap", UUID: "id9", State: libvirt.StateRunning}
	s := newScope(client)
	s.LibvirtMachine.Spec.DomainName = "cluster-bootstrap"

	_, err := ReconcileVM(context.Background(), s)
	require.NoError(t, err)
	require.Equal(t, 0, client.CreateCalls)
	require.True(t, *s.LibvirtMachine.Status.Adopted)
	require.Equal(t, "libvirt://host1/id9", s.LibvirtMachine.Spec.ProviderID)
}

func TestReconcileVM_StartsAdoptedStoppedDomain(t *testing.T) {
	client := lvfake.New()
	client.Domains["node0"] = &libvirt.Domain{Name: "node0", UUID: "u1", State: libvirt.StateShutoff}
	s := newScope(client)

	_, err := ReconcileVM(context.Background(), s)
	require.NoError(t, err)
	require.Equal(t, 0, client.CreateCalls, "adopted, not created")
	require.Equal(t, 1, client.StartCalls, "a stopped adopted domain is started")
}

func TestDeleteVM_DestroysThenUndefines(t *testing.T) {
	client := lvfake.New()
	client.Domains["node0"] = &libvirt.Domain{Name: "node0", UUID: "id", State: libvirt.StateRunning}
	s := newScope(client)

	// Running -> destroy, not done.
	done, err := DeleteVM(context.Background(), s)
	require.NoError(t, err)
	require.False(t, done)
	require.Equal(t, 1, client.DestroyCalls)
	require.Equal(t, 0, client.UndefineCalls)

	// Shutoff -> undefine, not done.
	done, err = DeleteVM(context.Background(), s)
	require.NoError(t, err)
	require.False(t, done)
	require.Equal(t, 1, client.UndefineCalls)

	// Absent -> done.
	done, err = DeleteVM(context.Background(), s)
	require.NoError(t, err)
	require.True(t, done)
}
