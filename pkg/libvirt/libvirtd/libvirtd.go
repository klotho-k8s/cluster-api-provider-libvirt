/*
Copyright 2026 Luther Monson.

Licensed under the MIT License. See LICENSE in the project root for details.
*/

// Package libvirtd is the production implementation of libvirt.Client. It
// connects to libvirtd over the libvirt wire protocol using
// github.com/digitalocean/go-libvirt, which speaks that protocol directly in Go
// (no cgo, no libvirt client library on the host). Because libvirtd is itself
// the daemon that owns the QEMU domains and exposes a remote API, the controller
// drives VMs by talking to it directly — there is no custom host agent.
//
// This file is the only place go-libvirt is imported. It builds on any platform
// (pure Go); a live run needs a reachable libvirtd. The provider's XML
// generation (pkg/domainxml) and cloud-init seed (pkg/cloudinit) are separate,
// pure packages that are unit tested without a connection.
package libvirtd

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"net/url"

	golibvirt "github.com/digitalocean/go-libvirt"
	"github.com/google/uuid"

	"github.com/klotho-k8s/cluster-api-provider-libvirt/pkg/cloudinit"
	"github.com/klotho-k8s/cluster-api-provider-libvirt/pkg/domainxml"
	"github.com/klotho-k8s/cluster-api-provider-libvirt/pkg/libvirt"
)

// Client is a libvirt.Client backed by a live libvirtd connection.
type Client struct {
	l       *golibvirt.Libvirt
	cleanup func()
}

var _ libvirt.Client = (*Client)(nil)

// Connect dials libvirtd at the given connection URI (qemu+tcp://host/system,
// qemu+tls://host:16514/system, qemu+ssh://user@host/system, or a local
// qemu:///system socket) and returns a connected Client. cleanup, if non-nil, is
// run on Close (used by the credentials helper to remove materialized key files).
func Connect(uri string, cleanup func()) (*Client, error) {
	u, err := url.Parse(uri)
	if err != nil {
		return nil, fmt.Errorf("libvirtd: parsing connection URI %q: %w", uri, err)
	}
	l, err := golibvirt.ConnectToURI(u)
	if err != nil {
		if cleanup != nil {
			cleanup()
		}
		return nil, fmt.Errorf("libvirtd: connecting to %q: %w", uri, err)
	}
	return &Client{l: l, cleanup: cleanup}, nil
}

// GetDomain looks up a domain by name.
func (c *Client) GetDomain(_ context.Context, name string) (*libvirt.Domain, error) {
	dom, err := c.l.DomainLookupByName(name)
	if err != nil {
		if golibvirt.IsNotFound(err) {
			return nil, libvirt.ErrDomainNotFound
		}
		return nil, fmt.Errorf("libvirtd: looking up domain %q: %w", name, err)
	}
	return c.domainView(dom)
}

// CreateDomain creates the per-VM qcow2 overlay (backed by the base image) and a
// NoCloud cidata seed volume, then DEFINES (does not start) the domain. The
// domain UUID is chosen here and used both in the domain XML and as the
// cloud-init instance-id, so the node's provider-id (built from instance-id)
// matches the Cluster API providerID (built from the domain UUID).
func (c *Client) CreateDomain(_ context.Context, in libvirt.CreateDomainInput) (*libvirt.Domain, error) {
	pool, err := c.l.StoragePoolLookupByName(in.StoragePool)
	if err != nil {
		return nil, fmt.Errorf("libvirtd: storage pool %q: %w", in.StoragePool, err)
	}

	base, err := c.l.StorageVolLookupByName(pool, in.BaseImage)
	if err != nil {
		return nil, fmt.Errorf("libvirtd: base image volume %q in pool %q: %w", in.BaseImage, in.StoragePool, err)
	}
	basePath, err := c.l.StorageVolGetPath(base)
	if err != nil {
		return nil, fmt.Errorf("libvirtd: resolving base image path: %w", err)
	}
	_, baseCap, _, err := c.l.StorageVolGetInfo(base)
	if err != nil {
		return nil, fmt.Errorf("libvirtd: reading base image info: %w", err)
	}
	capacity := int64(baseCap)
	if in.DiskSizeBytes > capacity {
		capacity = in.DiskSizeBytes
	}

	// qcow2 overlay backed by the base image.
	overlayXML, err := domainxml.OverlayVolumeXML(in.Name+".qcow2", basePath, capacity)
	if err != nil {
		return nil, err
	}
	overlayVol, err := c.l.StorageVolCreateXML(pool, overlayXML, 0)
	if err != nil {
		return nil, fmt.Errorf("libvirtd: creating overlay disk: %w", err)
	}
	overlayPath, err := c.l.StorageVolGetPath(overlayVol)
	if err != nil {
		return nil, fmt.Errorf("libvirtd: resolving overlay path: %w", err)
	}

	// Choose the domain UUID up front; it is also the cloud-init instance-id.
	domUUID := uuid.NewString()

	// Build and upload the NoCloud cidata seed into a raw volume.
	seed, err := cloudinit.Build(in.BootstrapData, cloudinit.Metadata{
		InstanceID: domUUID,
		Hostname:   in.Hostname,
	})
	if err != nil {
		return nil, err
	}
	seedXML, err := domainxml.RawVolumeXML(in.Name+"-cidata.iso", int64(len(seed)))
	if err != nil {
		return nil, err
	}
	seedVol, err := c.l.StorageVolCreateXML(pool, seedXML, 0)
	if err != nil {
		return nil, fmt.Errorf("libvirtd: creating cidata volume: %w", err)
	}
	if err := c.l.StorageVolUpload(seedVol, bytes.NewReader(seed), 0, uint64(len(seed)), 0); err != nil {
		return nil, fmt.Errorf("libvirtd: uploading cidata seed: %w", err)
	}
	seedPath, err := c.l.StorageVolGetPath(seedVol)
	if err != nil {
		return nil, fmt.Errorf("libvirtd: resolving cidata path: %w", err)
	}

	domXML, err := domainxml.Build(domainxml.Input{
		Name:             in.Name,
		UUID:             domUUID,
		MemoryBytes:      in.MemoryBytes,
		VCPU:             in.VCPU,
		OSDiskPath:       overlayPath,
		CloudInitISOPath: seedPath,
		NetworkName:      in.NetworkName,
		NetworkType:      in.NetworkType,
	})
	if err != nil {
		return nil, err
	}

	dom, err := c.l.DomainDefineXML(domXML)
	if err != nil {
		return nil, fmt.Errorf("libvirtd: defining domain %q: %w", in.Name, err)
	}
	return c.domainView(dom)
}

// StartDomain boots a defined domain.
func (c *Client) StartDomain(_ context.Context, name string) error {
	dom, err := c.l.DomainLookupByName(name)
	if err != nil {
		if golibvirt.IsNotFound(err) {
			return libvirt.ErrDomainNotFound
		}
		return fmt.Errorf("libvirtd: looking up domain %q: %w", name, err)
	}
	if err := c.l.DomainCreate(dom); err != nil {
		return fmt.Errorf("libvirtd: starting domain %q: %w", name, err)
	}
	return nil
}

// DestroyDomain force-stops a running domain (virsh destroy).
func (c *Client) DestroyDomain(_ context.Context, name string) error {
	dom, err := c.l.DomainLookupByName(name)
	if err != nil {
		if golibvirt.IsNotFound(err) {
			return libvirt.ErrDomainNotFound
		}
		return fmt.Errorf("libvirtd: looking up domain %q: %w", name, err)
	}
	if err := c.l.DomainDestroy(dom); err != nil {
		return fmt.Errorf("libvirtd: destroying domain %q: %w", name, err)
	}
	return nil
}

// UndefineDomain removes the domain definition and deletes the per-VM overlay
// and cidata volumes it references. The base image (only a backing store, never
// a domain disk source) is left untouched.
func (c *Client) UndefineDomain(_ context.Context, name string) error {
	dom, err := c.l.DomainLookupByName(name)
	if err != nil {
		if golibvirt.IsNotFound(err) {
			return nil
		}
		return fmt.Errorf("libvirtd: looking up domain %q: %w", name, err)
	}

	// Collect the disk source paths before removing the definition.
	paths := c.diskSourcePaths(dom)

	if err := c.l.DomainUndefine(dom); err != nil {
		return fmt.Errorf("libvirtd: undefining domain %q: %w", name, err)
	}

	for _, p := range paths {
		vol, err := c.l.StorageVolLookupByPath(p)
		if err != nil {
			// The base image is referenced as a backing store, not a disk source,
			// so it never appears here; a missing/looked-up-elsewhere volume is a
			// best-effort skip.
			continue
		}
		_ = c.l.StorageVolDelete(vol, 0)
	}
	return nil
}

// GetDomainIPs returns the guest IPv4/IPv6 addresses libvirt knows about. It
// prefers the network DHCP leases and falls back to the qemu-guest-agent.
func (c *Client) GetDomainIPs(_ context.Context, name string) ([]string, error) {
	dom, err := c.l.DomainLookupByName(name)
	if err != nil {
		if golibvirt.IsNotFound(err) {
			return nil, libvirt.ErrDomainNotFound
		}
		return nil, fmt.Errorf("libvirtd: looking up domain %q: %w", name, err)
	}

	addrs := c.interfaceAddrs(dom, uint32(golibvirt.DomainInterfaceAddressesSrcLease))
	if len(addrs) == 0 {
		addrs = c.interfaceAddrs(dom, uint32(golibvirt.DomainInterfaceAddressesSrcAgent))
	}
	return addrs, nil
}

// Close disconnects from libvirtd and runs any credential cleanup.
func (c *Client) Close() error {
	var err error
	if c.l != nil {
		err = c.l.Disconnect()
	}
	if c.cleanup != nil {
		c.cleanup()
	}
	return err
}

func (c *Client) interfaceAddrs(dom golibvirt.Domain, source uint32) []string {
	ifaces, err := c.l.DomainInterfaceAddresses(dom, source, 0)
	if err != nil {
		return nil
	}
	var out []string
	for _, iface := range ifaces {
		for _, a := range iface.Addrs {
			if a.Addr != "" {
				out = append(out, a.Addr)
			}
		}
	}
	return out
}

func (c *Client) domainView(dom golibvirt.Domain) (*libvirt.Domain, error) {
	state, _, err := c.l.DomainGetState(dom, 0)
	if err != nil {
		return nil, fmt.Errorf("libvirtd: reading state of domain %q: %w", dom.Name, err)
	}
	return &libvirt.Domain{
		Name:  dom.Name,
		UUID:  formatUUID(dom.UUID),
		State: normalizeState(state),
	}, nil
}

func (c *Client) diskSourcePaths(dom golibvirt.Domain) []string {
	desc, err := c.l.DomainGetXMLDesc(dom, 0)
	if err != nil {
		return nil
	}
	var parsed struct {
		Devices struct {
			Disks []struct {
				Source struct {
					File string `xml:"file,attr"`
				} `xml:"source"`
			} `xml:"disk"`
		} `xml:"devices"`
	}
	if err := xml.Unmarshal([]byte(desc), &parsed); err != nil {
		return nil
	}
	var paths []string
	for _, d := range parsed.Devices.Disks {
		if d.Source.File != "" {
			paths = append(paths, d.Source.File)
		}
	}
	return paths
}

func formatUUID(u golibvirt.UUID) string {
	return fmt.Sprintf("%x-%x-%x-%x-%x", u[0:4], u[4:6], u[6:8], u[8:10], u[10:16])
}

func normalizeState(state int32) string {
	switch golibvirt.DomainState(state) {
	case golibvirt.DomainRunning:
		return libvirt.StateRunning
	case golibvirt.DomainShutoff:
		return libvirt.StateShutoff
	case golibvirt.DomainPaused:
		return libvirt.StatePaused
	case golibvirt.DomainShutdown:
		return libvirt.StateShutdown
	case golibvirt.DomainCrashed:
		return libvirt.StateCrashed
	case golibvirt.DomainPmsuspended:
		return libvirt.StatePMSuspended
	default:
		return libvirt.StateNostate
	}
}
