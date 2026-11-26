/*
Copyright 2026 Luther Monson.

Licensed under the MIT License. See LICENSE in the project root for details.
*/

package v1alpha1

import (
	"fmt"
	"net"
	"time"
)

const (
	// DefaultReconcilerRequeue is the default value for the reconcile retry.
	DefaultReconcilerRequeue = 15 * time.Second

	// DefaultControlPlaneEndpointPort is the default Kubernetes API server port.
	DefaultControlPlaneEndpointPort = 6443

	// ProviderIDPrefix is the scheme used for libvirt provider IDs. A machine's
	// providerID is formatted as libvirt://<host>/<domain-uuid>, where <host> is
	// the libvirt host (derived from LibvirtCluster.spec.connectionURI, default
	// "localhost") and <domain-uuid> is the UUID libvirt assigns the domain. See
	// LibvirtMachineSpec.ProviderID.
	ProviderIDPrefix = "libvirt://"
)

// VirtualMachineState describes the known lifecycle states of a libvirt domain
// as observed by the provider. It is a provider-internal summary and not a 1:1
// mapping of every libvirt domain state.
type VirtualMachineState string

const (
	// VirtualMachineStatePending means the domain is being created or is not yet
	// reconciled to the desired running state.
	VirtualMachineStatePending VirtualMachineState = "pending"

	// VirtualMachineStateReady means the domain exists, is running and has
	// reported at least one usable address.
	VirtualMachineStateReady VirtualMachineState = "ready"

	// VirtualMachineStateDeleting means the domain is being stopped and removed.
	VirtualMachineStateDeleting VirtualMachineState = "deleting"
)

// APIEndpoint represents a reachable Kubernetes API endpoint.
// +kubebuilder:validation:MinProperties=1
type APIEndpoint struct {
	// host is the hostname or IP address on which the API server is serving.
	// +optional
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=512
	Host string `json:"host,omitempty"`

	// port is the port on which the API server is serving.
	// +optional
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=65535
	Port int32 `json:"port,omitempty"`
}

// IsZero returns true if both host and port are zero values.
func (v APIEndpoint) IsZero() bool {
	return v.Host == "" && v.Port == 0
}

// String returns a formatted HOST:PORT representation of this APIEndpoint.
func (v APIEndpoint) String() string {
	return net.JoinHostPort(v.Host, fmt.Sprintf("%d", v.Port))
}
