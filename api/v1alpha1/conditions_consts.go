/*
Copyright 2026 Luther Monson.

Licensed under the MIT License. See LICENSE in the project root for details.
*/

package v1alpha1

const (
	// ClusterFinalizer allows cleaning up resources associated with a
	// LibvirtCluster before removing it from the API server.
	ClusterFinalizer = "libvirtcluster.infrastructure.cluster.x-k8s.io"

	// MachineFinalizer allows cleaning up resources associated with a
	// LibvirtMachine before removing it from the API server.
	MachineFinalizer = "libvirtmachine.infrastructure.cluster.x-k8s.io"
)

// Conditions and Reasons for LibvirtCluster.
const (
	// LibvirtClusterHostAvailableCondition documents the availability of the
	// underlying libvirt host used by the LibvirtCluster.
	LibvirtClusterHostAvailableCondition = "HostAvailable"

	// LibvirtClusterHostAvailableMissingControlPlaneEndpointReason documents a
	// LibvirtCluster that is waiting for a control plane endpoint to be provided.
	LibvirtClusterHostAvailableMissingControlPlaneEndpointReason = "MissingControlPlaneEndpoint"

	// LibvirtClusterHostAvailableDeletingReason documents a LibvirtCluster being
	// deleted.
	LibvirtClusterHostAvailableDeletingReason = "Deleting"
)

// Conditions and Reasons for LibvirtMachine.
const (
	// LibvirtMachineVirtualMachineProvisionedCondition documents the status of
	// the provisioning of a LibvirtMachine and its underlying domain.
	LibvirtMachineVirtualMachineProvisionedCondition = "VirtualMachineProvisioned"

	// LibvirtMachineVirtualMachineProvisionedWaitingForClusterInfrastructureReason
	// documents a LibvirtMachine waiting for the cluster infrastructure to be
	// ready.
	LibvirtMachineVirtualMachineProvisionedWaitingForClusterInfrastructureReason = "WaitingForClusterInfrastructure"

	// LibvirtMachineVirtualMachineProvisionedWaitingForBootstrapDataReason
	// documents a LibvirtMachine waiting for the bootstrap data secret to be
	// available.
	LibvirtMachineVirtualMachineProvisionedWaitingForBootstrapDataReason = "WaitingForBootstrapData"

	// LibvirtMachineVirtualMachineProvisionedCreatingReason documents a
	// LibvirtMachine whose domain is being created on the libvirt host.
	LibvirtMachineVirtualMachineProvisionedCreatingReason = "Creating"

	// LibvirtMachineVirtualMachineProvisionedAdoptedReason documents a
	// LibvirtMachine that adopted a pre-existing domain found on the host by name.
	LibvirtMachineVirtualMachineProvisionedAdoptedReason = "Adopted"

	// LibvirtMachineVirtualMachineProvisionedWaitingForAddressesReason documents
	// a LibvirtMachine waiting for the guest to report an address.
	LibvirtMachineVirtualMachineProvisionedWaitingForAddressesReason = "WaitingForAddresses"

	// LibvirtMachineVirtualMachineProvisionedProvisionFailedReason documents a
	// failure during domain provisioning.
	LibvirtMachineVirtualMachineProvisionedProvisionFailedReason = "VMProvisionFailed"

	// LibvirtMachineVirtualMachineProvisionedDeletingReason documents a
	// LibvirtMachine being deleted.
	LibvirtMachineVirtualMachineProvisionedDeletingReason = "Deleting"
)
