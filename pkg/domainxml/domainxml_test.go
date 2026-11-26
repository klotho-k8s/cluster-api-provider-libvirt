/*
Copyright 2026 Luther Monson.

Licensed under the MIT License. See LICENSE in the project root for details.
*/

package domainxml

import (
	"encoding/xml"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBuild_WellFormedAndComplete(t *testing.T) {
	out, err := Build(Input{
		Name:             "node0",
		UUID:             "11111111-2222-3333-4444-555555555555",
		MemoryBytes:      2048 * 1024 * 1024,
		VCPU:             2,
		OSDiskPath:       "/var/lib/libvirt/images/node0.qcow2",
		CloudInitISOPath: "/var/lib/libvirt/images/node0-cidata.iso",
		NetworkName:      "default",
		NetworkType:      "network",
		MACAddress:       "52:54:00:ab:cd:ef",
	})
	require.NoError(t, err)

	// Must be well-formed XML.
	var probe struct{}
	require.NoError(t, xml.Unmarshal([]byte(out), &probe), "domain XML must be well formed")

	// Identity and sizing.
	require.Contains(t, out, `<domain type="kvm">`)
	require.Contains(t, out, "<name>node0</name>")
	require.Contains(t, out, "<uuid>11111111-2222-3333-4444-555555555555</uuid>")
	require.Contains(t, out, `<memory unit="KiB">2097152</memory>`)
	require.Contains(t, out, "<vcpu")
	require.Contains(t, out, ">2</vcpu>")

	// virtio qcow2 OS disk backed by the overlay path.
	require.Contains(t, out, `<driver name="qemu" type="qcow2"></driver>`)
	require.Contains(t, out, `<source file="/var/lib/libvirt/images/node0.qcow2">`)
	require.Contains(t, out, `<target dev="vda" bus="virtio">`)

	// cloud-init cidata attached as a read-only cdrom.
	require.Contains(t, out, `device="cdrom"`)
	require.Contains(t, out, `<source file="/var/lib/libvirt/images/node0-cidata.iso">`)
	require.Contains(t, out, "<readonly>")

	// virtio NIC on the libvirt NAT network with the fixed MAC.
	require.Contains(t, out, `<interface type="network">`)
	require.Contains(t, out, `<source network="default">`)
	require.Contains(t, out, `<mac address="52:54:00:ab:cd:ef">`)
	require.Contains(t, out, `<model type="virtio">`)

	// qemu-guest-agent channel for IP discovery, plus rng and balloon.
	require.Contains(t, out, `name="org.qemu.guest_agent.0"`)
	require.Contains(t, out, `<rng model="virtio">`)
	require.Contains(t, out, `<memballoon model="virtio">`)
}

func TestBuild_BridgeNetwork(t *testing.T) {
	out, err := Build(Input{
		Name:        "n1",
		MemoryBytes: 512 * 1024 * 1024,
		VCPU:        1,
		OSDiskPath:  "/img/n1.qcow2",
		NetworkName: "br0",
		NetworkType: "bridge",
	})
	require.NoError(t, err)
	require.Contains(t, out, `<interface type="bridge">`)
	require.Contains(t, out, `<source bridge="br0">`)
	// No UUID requested -> none emitted (libvirt assigns one at define time).
	require.NotContains(t, out, "<uuid>")
}

func TestBuild_NoCloudInitOmitsSeedDevice(t *testing.T) {
	out, err := Build(Input{
		Name:        "n1",
		MemoryBytes: 512 * 1024 * 1024,
		VCPU:        1,
		OSDiskPath:  "/img/n1.qcow2",
	})
	require.NoError(t, err)
	require.NotContains(t, out, "cdrom")
}

func TestBuild_Validation(t *testing.T) {
	_, err := Build(Input{Name: "", MemoryBytes: 1, VCPU: 1, OSDiskPath: "/x"})
	require.Error(t, err)
	_, err = Build(Input{Name: "n", MemoryBytes: 0, VCPU: 1, OSDiskPath: "/x"})
	require.Error(t, err)
	_, err = Build(Input{Name: "n", MemoryBytes: 1, VCPU: 0, OSDiskPath: "/x"})
	require.Error(t, err)
	_, err = Build(Input{Name: "n", MemoryBytes: 1, VCPU: 1, OSDiskPath: ""})
	require.Error(t, err)
	_, err = Build(Input{Name: "n", MemoryBytes: 1, VCPU: 1, OSDiskPath: "/x", NetworkType: "bogus"})
	require.Error(t, err)
}

func TestOverlayVolumeXML(t *testing.T) {
	out, err := OverlayVolumeXML("node0.qcow2", "/base/ubuntu.qcow2", 10*1024*1024*1024)
	require.NoError(t, err)
	require.Contains(t, out, "<name>node0.qcow2</name>")
	require.Contains(t, out, `<format type="qcow2">`)
	require.Contains(t, out, "<backingStore>")
	require.Contains(t, out, "<path>/base/ubuntu.qcow2</path>")
	require.Contains(t, out, `<capacity unit="bytes">10737418240</capacity>`)

	_, err = OverlayVolumeXML("", "/base", 1)
	require.Error(t, err)
}

func TestRawVolumeXML(t *testing.T) {
	out, err := RawVolumeXML("seed.iso", 364544)
	require.NoError(t, err)
	require.Contains(t, out, "<name>seed.iso</name>")
	require.Contains(t, out, `<format type="raw">`)
	require.False(t, strings.Contains(out, "backingStore"), "raw seed volume has no backing store")
}
