/*
Copyright 2026 Luther Monson.

Licensed under the MIT License. See LICENSE in the project root for details.
*/

package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	clusterv1 "sigs.k8s.io/cluster-api/api/core/v1beta2"
)

const (
	// LibvirtMachineKind is the LibvirtMachine kind.
	LibvirtMachineKind = "LibvirtMachine"

	// NetworkTypeNetwork attaches the VM NIC to a named libvirt virtual network
	// (the default NAT network is "default").
	NetworkTypeNetwork = "network"

	// NetworkTypeBridge attaches the VM NIC directly to a host bridge interface.
	NetworkTypeBridge = "bridge"
)

// NetworkSpec selects the libvirt network the VM's virtio NIC attaches to.
type NetworkSpec struct {
	// name is the name of the libvirt virtual network (when type is "network",
	// the default is the libvirt NAT network "default") or of the host bridge
	// interface (when type is "bridge", for example "br0").
	// +optional
	// +kubebuilder:validation:MaxLength=63
	// +kubebuilder:default=default
	Name string `json:"name,omitempty"`

	// type selects how the NIC is attached: "network" (a libvirt virtual network,
	// the default) or "bridge" (a host bridge).
	// +optional
	// +kubebuilder:validation:Enum=network;bridge
	// +kubebuilder:default=network
	Type string `json:"type,omitempty"`
}

// LibvirtMachineSpec defines the desired state of a LibvirtMachine.
type LibvirtMachineSpec struct {
	// providerID is the libvirt domain identity formatted as
	// libvirt://<host>/<domain-uuid>, where <host> is derived from the cluster
	// connection URI and <domain-uuid> is the UUID libvirt assigns the domain. It
	// is set by the controller once the domain exists.
	// +optional
	ProviderID string `json:"providerID,omitempty"`

	// domainName is the name the libvirt domain has (or will have). When set, the
	// provider looks up an existing domain by this exact name and adopts it if it
	// already exists; otherwise it defines one with this name. This is the key to
	// the "boot node zero out of band, then let the provider adopt it" workflow
	// (klotho hand-boots a "<cluster>-bootstrap" domain). When empty, the provider
	// derives the name from the owning Machine's name.
	// +optional
	// +kubebuilder:validation:MaxLength=100
	DomainName string `json:"domainName,omitempty"`

	// image is the name of the base cloud image volume, inside the storage pool,
	// used as the backing file for the VM's qcow2 overlay disk. The volume must
	// already exist in the pool; the provider does not download or build it. Use a
	// cloud-init enabled qcow2 cloud image (for example an Ubuntu cloud image).
	// +required
	// +kubebuilder:validation:MinLength=1
	Image string `json:"image"`

	// storagePool is the libvirt storage pool that holds the base image and into
	// which the per-VM qcow2 overlay and the cloud-init seed are created. Defaults
	// to "default".
	// +optional
	// +kubebuilder:default=default
	StoragePool string `json:"storagePool,omitempty"`

	// network selects the libvirt network the VM's virtio NIC attaches to.
	// Defaults to the "default" NAT network.
	// +optional
	Network NetworkSpec `json:"network,omitempty"`

	// cpuCount is the number of virtual CPUs assigned to the VM.
	// +optional
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:default=2
	CPUCount int32 `json:"cpuCount,omitempty"`

	// memoryMiB is the memory of the VM, in MiB.
	// +optional
	// +kubebuilder:validation:Minimum=512
	// +kubebuilder:default=2048
	MemoryMiB int32 `json:"memoryMiB,omitempty"`

	// diskSizeGiB optionally grows the qcow2 overlay's virtual capacity to this
	// size (the guest still needs to grow its filesystem, which cloud-init's
	// growpart/resizefs do by default). When zero, the overlay inherits the base
	// image's virtual size.
	// +optional
	// +kubebuilder:validation:Minimum=0
	DiskSizeGiB int32 `json:"diskSizeGiB,omitempty"`
}

// LibvirtMachineStatus defines the observed state of a LibvirtMachine.
type LibvirtMachineStatus struct {
	// conditions defines current service state of the LibvirtMachine.
	// +optional
	// +listType=map
	// +listMapKey=type
	// +kubebuilder:validation:MaxItems=32
	Conditions []metav1.Condition `json:"conditions,omitempty"`

	// initialization provides observations of the LibvirtMachine initialization
	// process. NOTE: fields in this struct are part of the Cluster API contract.
	// +optional
	Initialization LibvirtMachineInitializationStatus `json:"initialization,omitempty"`

	// addresses contains the associated addresses for the libvirt domain.
	// +optional
	// +listType=atomic
	Addresses []clusterv1.MachineAddress `json:"addresses,omitempty"`

	// vmState is the last observed provider view of the domain state.
	// +optional
	VMState VirtualMachineState `json:"vmState,omitempty"`

	// adopted is true when the domain backing this machine was pre-existing on the
	// host and adopted by the provider rather than created by it.
	// +optional
	Adopted *bool `json:"adopted,omitempty"`
}

// LibvirtMachineInitializationStatus provides observations of the
// LibvirtMachine initialization process.
// +kubebuilder:validation:MinProperties=1
type LibvirtMachineInitializationStatus struct {
	// provisioned is true when the infrastructure provider reports that the
	// Machine's infrastructure is fully provisioned.
	// NOTE: this field is part of the Cluster API contract.
	// +optional
	Provisioned *bool `json:"provisioned,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:resource:path=libvirtmachines,scope=Namespaced,categories=cluster-api,shortName=lvm
// +kubebuilder:storageversion
// +kubebuilder:subresource:status
// +kubebuilder:metadata:labels=cluster.x-k8s.io/v1beta1=v1alpha1
// +kubebuilder:metadata:labels=cluster.x-k8s.io/v1beta2=v1alpha1
// +kubebuilder:printcolumn:name="Cluster",type="string",JSONPath=".metadata.labels['cluster\\.x-k8s\\.io/cluster-name']",description="Cluster to which this LibvirtMachine belongs"
// +kubebuilder:printcolumn:name="Ready",type="string",JSONPath=".status.initialization.provisioned",description="Machine ready status"
// +kubebuilder:printcolumn:name="State",type="string",JSONPath=".status.vmState",description="libvirt domain state"
// +kubebuilder:printcolumn:name="ProviderID",type="string",JSONPath=".spec.providerID",description="Provider ID"
// +kubebuilder:printcolumn:name="Machine",type="string",JSONPath=".metadata.ownerReferences[?(@.kind==\"Machine\")].name",description="Machine object which owns this LibvirtMachine"

// LibvirtMachine is the Schema for the libvirtmachines API.
type LibvirtMachine struct {
	metav1.TypeMeta `json:",inline"`
	// metadata is the standard object metadata.
	// +optional
	metav1.ObjectMeta `json:"metadata,omitempty"`

	// spec is the LibvirtMachine spec.
	// +optional
	Spec LibvirtMachineSpec `json:"spec,omitempty"`

	// status is the LibvirtMachine status.
	// +optional
	Status LibvirtMachineStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// LibvirtMachineList contains a list of LibvirtMachine.
type LibvirtMachineList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []LibvirtMachine `json:"items"`
}

// GetConditions returns the observations of the operational state of the
// LibvirtMachine resource.
func (m *LibvirtMachine) GetConditions() []metav1.Condition {
	return m.Status.Conditions
}

// SetConditions sets the underlying service state of the LibvirtMachine.
func (m *LibvirtMachine) SetConditions(conditions []metav1.Condition) {
	m.Status.Conditions = conditions
}

func init() {
	objectTypes = append(objectTypes, &LibvirtMachine{}, &LibvirtMachineList{})
}
