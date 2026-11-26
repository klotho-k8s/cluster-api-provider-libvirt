/*
Copyright 2026 Luther Monson.

Licensed under the MIT License. See LICENSE in the project root for details.
*/

package v1alpha1

import (
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	clusterv1 "sigs.k8s.io/cluster-api/api/core/v1beta2"
)

const (
	// LibvirtClusterKind is the LibvirtCluster kind.
	LibvirtClusterKind = "LibvirtCluster"
)

// LibvirtClusterSpec defines the desired state of a LibvirtCluster.
type LibvirtClusterSpec struct {
	// controlPlaneEndpoint represents the endpoint used to communicate with the
	// control plane.
	//
	// This experimental single-node provider does not provision a load balancer.
	// The endpoint is the address of the single control plane VM (klotho sets it
	// from the hand-booted bootstrap node) or a user-provided static address; the
	// provider only validates and stores it.
	// +optional
	ControlPlaneEndpoint APIEndpoint `json:"controlPlaneEndpoint,omitempty"`

	// connectionURI is the libvirt connection URI the controller uses to reach
	// libvirtd, for example "qemu+tcp://host/system", "qemu+tls://host:16514/system",
	// "qemu+ssh://user@host/system" or a local socket "qemu:///system". libvirtd
	// is the daemon that owns the QEMU domains and exposes this remote API, so the
	// controller drives VMs by connecting to it directly: there is no custom host
	// agent. The host portion is recorded in the machine providerID
	// (libvirt://<host>/<domain-uuid>).
	// +required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=512
	ConnectionURI string `json:"connectionURI"`

	// secretRef optionally references a Secret, in the LibvirtCluster's namespace,
	// holding the credentials for the connection: TLS client certificates
	// (cacert.pem, clientcert.pem, clientkey.pem) for a qemu+tls URI, or an SSH
	// private key (id_ed25519 / id_rsa) and optional known_hosts for a qemu+ssh
	// URI. When empty, the controller relies on libvirt's default PKI paths and
	// the pod's SSH configuration.
	// +optional
	SecretRef *corev1.LocalObjectReference `json:"secretRef,omitempty"`

	// failureDomains is an optional list of failure domain names that machines
	// may be placed into. libvirt failure domains are purely informational in this
	// single-host provider; the provider does not enforce placement.
	// +optional
	// +listType=set
	FailureDomains []string `json:"failureDomains,omitempty"`
}

// LibvirtClusterStatus defines the observed state of a LibvirtCluster.
type LibvirtClusterStatus struct {
	// conditions represents the observations of a LibvirtCluster's current state.
	// +optional
	// +listType=map
	// +listMapKey=type
	// +kubebuilder:validation:MaxItems=32
	Conditions []metav1.Condition `json:"conditions,omitempty"`

	// initialization provides observations of the LibvirtCluster initialization
	// process. NOTE: fields in this struct are part of the Cluster API contract
	// and are used to orchestrate initial Cluster provisioning.
	// +optional
	Initialization LibvirtClusterInitializationStatus `json:"initialization,omitempty"`

	// failureDomains is a list of failure domain information surfaced for the
	// Cluster API topology.
	// +optional
	FailureDomains []clusterv1.FailureDomain `json:"failureDomains,omitempty"`
}

// LibvirtClusterInitializationStatus provides observations of the
// LibvirtCluster initialization process.
// +kubebuilder:validation:MinProperties=1
type LibvirtClusterInitializationStatus struct {
	// provisioned is true when the infrastructure provider reports that the
	// Cluster's infrastructure is fully provisioned.
	// NOTE: this field is part of the Cluster API contract.
	// +optional
	Provisioned *bool `json:"provisioned,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:resource:path=libvirtclusters,scope=Namespaced,categories=cluster-api,shortName=lvc
// +kubebuilder:storageversion
// +kubebuilder:subresource:status
// +kubebuilder:metadata:labels=cluster.x-k8s.io/v1beta1=v1alpha1
// +kubebuilder:metadata:labels=cluster.x-k8s.io/v1beta2=v1alpha1
// +kubebuilder:printcolumn:name="Cluster",type="string",JSONPath=".metadata.labels['cluster\\.x-k8s\\.io/cluster-name']",description="Cluster"
// +kubebuilder:printcolumn:name="Ready",type="string",JSONPath=".status.initialization.provisioned",description="Cluster infrastructure is ready"
// +kubebuilder:printcolumn:name="Endpoint",type="string",JSONPath=".spec.controlPlaneEndpoint.host",description="API Endpoint host"

// LibvirtCluster is the Schema for the libvirtclusters API.
type LibvirtCluster struct {
	metav1.TypeMeta `json:",inline"`
	// metadata is the standard object metadata.
	// +optional
	metav1.ObjectMeta `json:"metadata,omitempty"`

	// spec is the LibvirtCluster spec.
	// +optional
	Spec LibvirtClusterSpec `json:"spec,omitempty"`

	// status is the LibvirtCluster status.
	// +optional
	Status LibvirtClusterStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// LibvirtClusterList contains a list of LibvirtCluster.
type LibvirtClusterList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []LibvirtCluster `json:"items"`
}

// GetConditions returns the observations of the operational state of the
// LibvirtCluster resource.
func (c *LibvirtCluster) GetConditions() []metav1.Condition {
	return c.Status.Conditions
}

// SetConditions sets the underlying service state of the LibvirtCluster.
func (c *LibvirtCluster) SetConditions(conditions []metav1.Condition) {
	c.Status.Conditions = conditions
}

func init() {
	objectTypes = append(objectTypes, &LibvirtCluster{}, &LibvirtClusterList{})
}
