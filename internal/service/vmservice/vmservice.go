/*
Copyright 2026 Luther Monson.

Licensed under the MIT License. See LICENSE in the project root for details.
*/

// Package vmservice contains the libvirt domain lifecycle logic used by the
// LibvirtMachine controller: adopt-or-create on the normal path and
// destroy-then-undefine on delete. It operates on a Scope that bundles the
// Cluster API objects with a libvirt.Client, so it can be unit tested with a
// fake client and no running libvirtd.
package vmservice

import (
	"context"
	"errors"
	"fmt"
	"net/url"

	"github.com/go-logr/logr"
	clusterv1 "sigs.k8s.io/cluster-api/api/core/v1beta2"

	infrav1 "github.com/klotho-k8s/cluster-api-provider-libvirt/api/v1alpha1"
	"github.com/klotho-k8s/cluster-api-provider-libvirt/pkg/libvirt"
)

// mibToBytes converts mebibytes to bytes.
const mibToBytes = 1024 * 1024

// gibToBytes converts gibibytes to bytes.
const gibToBytes = 1024 * 1024 * 1024

// Scope bundles everything the domain lifecycle needs. The controller builds it
// per reconcile; tests build it directly.
type Scope struct {
	// Client is the libvirt backend (a connection to libvirtd in production).
	Client libvirt.Client
	// Cluster is the owning Cluster API Cluster.
	Cluster *clusterv1.Cluster
	// LibvirtCluster is the infrastructure cluster.
	LibvirtCluster *infrav1.LibvirtCluster
	// Machine is the owning Cluster API Machine.
	Machine *clusterv1.Machine
	// LibvirtMachine is the infrastructure machine being reconciled; ReconcileVM
	// and DeleteVM mutate its spec/status in place for the controller to persist.
	LibvirtMachine *infrav1.LibvirtMachine
	// BootstrapData is the decoded bootstrap secret, delivered to the guest as
	// cloud-init user-data through a NoCloud cidata seed.
	BootstrapData []byte
	// Logger is the scoped logger.
	Logger logr.Logger
}

// DomainName returns the name the domain has (or will have) on the host.
// Precedence: explicit spec.domainName, then the owning Machine name, then the
// LibvirtMachine name. This is the name used for adoption lookups, so klotho's
// hand-booted "<cluster>-bootstrap" domain must be named to match.
func (s *Scope) DomainName() string {
	if s.LibvirtMachine.Spec.DomainName != "" {
		return s.LibvirtMachine.Spec.DomainName
	}
	if s.Machine != nil && s.Machine.Name != "" {
		return s.Machine.Name
	}
	return s.LibvirtMachine.Name
}

// host returns the libvirt host recorded in the providerID. It is parsed from
// the cluster connection URI and defaults to "localhost" for a local socket URI.
func (s *Scope) host() string {
	if s.LibvirtCluster != nil {
		if u, err := url.Parse(s.LibvirtCluster.Spec.ConnectionURI); err == nil {
			if h := u.Hostname(); h != "" {
				return h
			}
		}
	}
	return "localhost"
}

// ReconcileVM brings the domain to the desired running state and updates the
// LibvirtMachine in place. It LOOKS UP the domain by name first and adopts it if
// it already exists (klotho's bootstrap-node workflow), creating one only when it
// is absent. It returns the current domain view.
func ReconcileVM(ctx context.Context, s *Scope) (*libvirt.Domain, error) {
	name := s.DomainName()

	dom, err := s.Client.GetDomain(ctx, name)
	switch {
	case err == nil:
		// A domain with this name already exists: adopt it. Record adoption the
		// first time we see it so the distinction survives in status.
		if s.LibvirtMachine.Status.Adopted == nil {
			s.Logger.Info("adopting pre-existing libvirt domain", "domain", name)
			s.LibvirtMachine.Status.Adopted = boolPtr(true)
		}
	case errors.Is(err, libvirt.ErrDomainNotFound):
		// No domain yet: define it (overlay + cidata seed) then record it.
		dom, err = s.Client.CreateDomain(ctx, s.createInput(name))
		if err != nil {
			return nil, fmt.Errorf("creating domain %q: %w", name, err)
		}
		s.LibvirtMachine.Status.Adopted = boolPtr(false)
	default:
		return nil, fmt.Errorf("looking up domain %q: %w", name, err)
	}

	// Ensure the domain is running (covers a freshly defined domain and an
	// adopted domain that happens to be stopped).
	if dom.State != libvirt.StateRunning {
		s.Logger.Info("starting libvirt domain", "domain", name, "state", dom.State)
		if err := s.Client.StartDomain(ctx, name); err != nil {
			return nil, fmt.Errorf("starting domain %q: %w", name, err)
		}
		if dom, err = s.Client.GetDomain(ctx, name); err != nil {
			return nil, fmt.Errorf("re-reading domain %q after start: %w", name, err)
		}
	}

	// Record identity and observed state.
	s.LibvirtMachine.Spec.ProviderID = fmt.Sprintf("%s%s/%s", infrav1.ProviderIDPrefix, s.host(), dom.UUID)

	addrs, err := s.Client.GetDomainIPs(ctx, name)
	if err != nil {
		return nil, fmt.Errorf("getting addresses for domain %q: %w", name, err)
	}
	s.LibvirtMachine.Status.Addresses = toMachineAddresses(addrs)

	if dom.IsRunning() && len(addrs) > 0 {
		s.LibvirtMachine.Status.VMState = infrav1.VirtualMachineStateReady
	} else {
		s.LibvirtMachine.Status.VMState = infrav1.VirtualMachineStatePending
	}

	return dom, nil
}

// createInput builds the CreateDomainInput from the machine spec, filling in
// provider defaults for anything the CRD defaulting did not.
func (s *Scope) createInput(name string) libvirt.CreateDomainInput {
	spec := s.LibvirtMachine.Spec

	pool := spec.StoragePool
	if pool == "" {
		pool = "default"
	}
	netName := spec.Network.Name
	if netName == "" {
		netName = "default"
	}
	netType := spec.Network.Type
	if netType == "" {
		netType = infrav1.NetworkTypeNetwork
	}

	return libvirt.CreateDomainInput{
		Name:          name,
		MemoryBytes:   int64(spec.MemoryMiB) * mibToBytes,
		VCPU:          int(spec.CPUCount),
		BaseImage:     spec.Image,
		StoragePool:   pool,
		DiskSizeBytes: int64(spec.DiskSizeGiB) * gibToBytes,
		NetworkName:   netName,
		NetworkType:   netType,
		BootstrapData: s.BootstrapData,
		Hostname:      name,
	}
}

// DeleteVM destroys then undefines the domain. It returns done=true once the
// domain is gone. Each call makes at most one state transition so the controller
// can requeue between steps:
//   - active domain  -> force destroy, done=false
//   - stopped domain -> undefine (+ delete overlay/cidata volumes), done=false
//   - absent domain  -> done=true
func DeleteVM(ctx context.Context, s *Scope) (bool, error) {
	name := s.DomainName()
	s.LibvirtMachine.Status.VMState = infrav1.VirtualMachineStateDeleting

	dom, err := s.Client.GetDomain(ctx, name)
	if errors.Is(err, libvirt.ErrDomainNotFound) {
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("looking up domain %q for delete: %w", name, err)
	}

	if isActive(dom.State) {
		s.Logger.Info("destroying libvirt domain for deletion", "domain", name, "state", dom.State)
		if err := s.Client.DestroyDomain(ctx, name); err != nil {
			return false, fmt.Errorf("destroying domain %q: %w", name, err)
		}
		return false, nil
	}

	s.Logger.Info("undefining libvirt domain", "domain", name)
	if err := s.Client.UndefineDomain(ctx, name); err != nil {
		return false, fmt.Errorf("undefining domain %q: %w", name, err)
	}
	return false, nil
}

// isActive reports whether a domain in this state still needs to be force-stopped
// before it can be undefined and have its disks reclaimed.
func isActive(state string) bool {
	switch state {
	case libvirt.StateRunning, libvirt.StatePaused, libvirt.StateShutdown, libvirt.StatePMSuspended:
		return true
	default:
		return false
	}
}

// toMachineAddresses converts raw IP strings to Cluster API machine addresses.
// The NAT network reports guest addresses without distinguishing internal from
// external, so they are surfaced as InternalIP, the conventional choice for a
// private virtualization backend.
func toMachineAddresses(ips []string) []clusterv1.MachineAddress {
	if len(ips) == 0 {
		return nil
	}
	out := make([]clusterv1.MachineAddress, 0, len(ips))
	for _, ip := range ips {
		out = append(out, clusterv1.MachineAddress{
			Type:    clusterv1.MachineInternalIP,
			Address: ip,
		})
	}
	return out
}

func boolPtr(b bool) *bool { return &b }
