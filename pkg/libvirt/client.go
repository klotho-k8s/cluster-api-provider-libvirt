/*
Copyright 2026 Luther Monson.

Licensed under the MIT License. See LICENSE in the project root for details.
*/

// Package libvirt provides a small, fakeable abstraction over the subset of
// libvirt domain and storage operations the Cluster API provider uses. The
// controller talks to this interface; the production implementation
// (pkg/libvirt/libvirtd) connects to libvirtd over the libvirt wire protocol
// with github.com/digitalocean/go-libvirt (pure Go, no cgo). Tests inject a fake
// instead, so no running libvirtd is required to exercise the provider's logic.
package libvirt

import (
	"context"
	"errors"
)

// ErrDomainNotFound is returned by GetDomain when no domain with the requested
// name exists on the host.
var ErrDomainNotFound = errors.New("libvirt: domain not found")

// Normalized domain power states. They map libvirt's VIR_DOMAIN_* states to a
// small, stable set the provider reasons about.
const (
	StateRunning     = "Running"
	StateShutoff     = "Shutoff"
	StatePaused      = "Paused"
	StateShutdown    = "Shutdown"
	StateCrashed     = "Crashed"
	StatePMSuspended = "PMSuspended"
	StateNostate     = "Nostate"
)

// Domain is the provider's view of a libvirt domain.
type Domain struct {
	// Name is the domain name on the host (unique within a host).
	Name string
	// UUID is the domain UUID libvirt assigned, formatted as the canonical
	// 8-4-4-4-12 string. It is the stable identity used to build the Cluster API
	// providerID (libvirt://<host>/<uuid>).
	UUID string
	// State is the normalized power state, for example "Running" or "Shutoff".
	State string
}

// IsRunning reports whether the domain is in the Running state.
func (d *Domain) IsRunning() bool {
	return d != nil && d.State == StateRunning
}

// CreateDomainInput is everything needed to define (but not start) a new domain:
// a qcow2 overlay backed by the base image, a NoCloud cidata seed built from the
// bootstrap data, and the domain XML tying them together on the chosen network.
type CreateDomainInput struct {
	// Name is the domain name to define.
	Name string
	// MemoryBytes is the guest memory in bytes.
	MemoryBytes int64
	// VCPU is the number of virtual CPUs.
	VCPU int
	// BaseImage is the name of the base cloud image volume in StoragePool used as
	// the overlay's backing file.
	BaseImage string
	// StoragePool is the libvirt storage pool for the base image, the per-VM
	// overlay, and the cidata seed volume.
	StoragePool string
	// DiskSizeBytes optionally sets the overlay's virtual capacity. When zero the
	// overlay inherits the base image's virtual size.
	DiskSizeBytes int64
	// NetworkName is the libvirt network name or host bridge name for the NIC.
	NetworkName string
	// NetworkType is "network" (a libvirt virtual network) or "bridge".
	NetworkType string
	// BootstrapData is the cloud-init user-data (the bootstrap secret verbatim);
	// the client builds a NoCloud cidata seed from it.
	BootstrapData []byte
	// Hostname is the guest hostname written into the cloud-init meta-data.
	Hostname string
}

// Client is the fakeable libvirt surface used by the provider. In production it
// is a connection to libvirtd.
type Client interface {
	// GetDomain returns the domain with the given name, or ErrDomainNotFound.
	GetDomain(ctx context.Context, name string) (*Domain, error)
	// CreateDomain creates the overlay disk and cidata seed and DEFINES the
	// domain (persistent, not started). StartDomain boots it.
	CreateDomain(ctx context.Context, in CreateDomainInput) (*Domain, error)
	// StartDomain boots a defined domain.
	StartDomain(ctx context.Context, name string) error
	// DestroyDomain force-stops a running domain (equivalent to virsh destroy).
	DestroyDomain(ctx context.Context, name string) error
	// UndefineDomain removes the domain definition and deletes its per-VM overlay
	// and cidata volumes. The base image is never touched.
	UndefineDomain(ctx context.Context, name string) error
	// GetDomainIPs returns the guest IP addresses libvirt knows about (from the
	// network DHCP leases and, when available, the qemu-guest-agent).
	GetDomainIPs(ctx context.Context, name string) ([]string, error)
	// Close releases the connection to libvirtd.
	Close() error
}
