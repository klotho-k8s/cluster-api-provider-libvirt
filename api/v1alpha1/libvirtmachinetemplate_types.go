/*
Copyright 2026 Luther Monson.

Licensed under the MIT License. See LICENSE in the project root for details.
*/

package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const (
	// LibvirtMachineTemplateKind is the LibvirtMachineTemplate kind.
	LibvirtMachineTemplateKind = "LibvirtMachineTemplate"
)

// LibvirtMachineTemplateResource describes the data needed to create a
// LibvirtMachine from a template.
type LibvirtMachineTemplateResource struct {
	// metadata is the standard object metadata for the templated machine.
	// +optional
	ObjectMeta metav1.ObjectMeta `json:"metadata,omitempty"`

	// spec is the LibvirtMachine spec to stamp out.
	// +required
	Spec LibvirtMachineSpec `json:"spec"`
}

// LibvirtMachineTemplateSpec defines the desired state of a
// LibvirtMachineTemplate.
type LibvirtMachineTemplateSpec struct {
	// template is the LibvirtMachine template.
	// +required
	Template LibvirtMachineTemplateResource `json:"template"`
}

// +kubebuilder:object:root=true
// +kubebuilder:resource:path=libvirtmachinetemplates,scope=Namespaced,categories=cluster-api,shortName=lvmt
// +kubebuilder:storageversion
// +kubebuilder:metadata:labels=cluster.x-k8s.io/v1beta1=v1alpha1
// +kubebuilder:metadata:labels=cluster.x-k8s.io/v1beta2=v1alpha1

// LibvirtMachineTemplate is the Schema for the libvirtmachinetemplates API.
type LibvirtMachineTemplate struct {
	metav1.TypeMeta `json:",inline"`
	// metadata is the standard object metadata.
	// +optional
	metav1.ObjectMeta `json:"metadata,omitempty"`

	// spec is the LibvirtMachineTemplate spec.
	// +optional
	Spec LibvirtMachineTemplateSpec `json:"spec,omitempty"`
}

// +kubebuilder:object:root=true

// LibvirtMachineTemplateList contains a list of LibvirtMachineTemplate.
type LibvirtMachineTemplateList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []LibvirtMachineTemplate `json:"items"`
}

func init() {
	objectTypes = append(objectTypes, &LibvirtMachineTemplate{}, &LibvirtMachineTemplateList{})
}
