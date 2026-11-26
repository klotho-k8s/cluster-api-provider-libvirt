/*
Copyright 2026 Luther Monson.

Licensed under the MIT License. See LICENSE in the project root for details.
*/

package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const (
	// LibvirtClusterTemplateKind is the LibvirtClusterTemplate kind.
	LibvirtClusterTemplateKind = "LibvirtClusterTemplate"
)

// LibvirtClusterTemplateResource describes the data needed to create a
// LibvirtCluster from a template.
type LibvirtClusterTemplateResource struct {
	// metadata is the standard object metadata for the templated cluster.
	// +optional
	ObjectMeta metav1.ObjectMeta `json:"metadata,omitempty"`

	// spec is the LibvirtCluster spec to stamp out.
	// +required
	Spec LibvirtClusterSpec `json:"spec"`
}

// LibvirtClusterTemplateSpec defines the desired state of a
// LibvirtClusterTemplate.
type LibvirtClusterTemplateSpec struct {
	// template is the LibvirtCluster template.
	// +required
	Template LibvirtClusterTemplateResource `json:"template"`
}

// +kubebuilder:object:root=true
// +kubebuilder:resource:path=libvirtclustertemplates,scope=Namespaced,categories=cluster-api,shortName=lvct
// +kubebuilder:storageversion
// +kubebuilder:metadata:labels=cluster.x-k8s.io/v1beta1=v1alpha1
// +kubebuilder:metadata:labels=cluster.x-k8s.io/v1beta2=v1alpha1

// LibvirtClusterTemplate is the Schema for the libvirtclustertemplates API.
type LibvirtClusterTemplate struct {
	metav1.TypeMeta `json:",inline"`
	// metadata is the standard object metadata.
	// +optional
	metav1.ObjectMeta `json:"metadata,omitempty"`

	// spec is the LibvirtClusterTemplate spec.
	// +optional
	Spec LibvirtClusterTemplateSpec `json:"spec,omitempty"`
}

// +kubebuilder:object:root=true

// LibvirtClusterTemplateList contains a list of LibvirtClusterTemplate.
type LibvirtClusterTemplateList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []LibvirtClusterTemplate `json:"items"`
}

func init() {
	objectTypes = append(objectTypes, &LibvirtClusterTemplate{}, &LibvirtClusterTemplateList{})
}
