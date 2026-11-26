/*
Copyright 2026 Luther Monson.

Licensed under the MIT License. See LICENSE in the project root for details.
*/

package main

import (
	"context"
	"fmt"

	"github.com/klotho-k8s/cluster-api-provider-libvirt/pkg/libvirt"
	"github.com/klotho-k8s/cluster-api-provider-libvirt/pkg/libvirt/libvirtd"
)

// newLibvirtClient is the production controller.ClientFactory. It materializes
// any credentials Secret data into on-disk key files, augments the connection
// URI to reference them, and connects to libvirtd over the libvirt wire protocol
// (pure Go). The returned client removes the key files on Close.
func newLibvirtClient(_ context.Context, uri string, secretData map[string][]byte) (libvirt.Client, error) {
	if uri == "" {
		return nil, fmt.Errorf("LibvirtCluster.spec.connectionURI is empty")
	}
	fullURI, cleanup, err := libvirtd.ApplyCredentials(uri, secretData)
	if err != nil {
		return nil, err
	}
	return libvirtd.Connect(fullURI, cleanup)
}
