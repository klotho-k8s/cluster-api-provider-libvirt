/*
Copyright 2026 Luther Monson.

Licensed under the MIT License. See LICENSE in the project root for details.
*/

// Package domainxml builds the libvirt domain XML for a provider-managed VM. It
// is a pure function of its Input (no libvirt connection), so it is unit tested
// directly. The production libvirt client (pkg/libvirt/libvirtd) calls Build and
// hands the result to DomainDefineXML.
//
// The generated domain is a KVM/QEMU guest with:
//   - a virtio qcow2 OS disk (a per-VM overlay backed by a base cloud image),
//   - a read-only cloud-init "cidata" seed attached as a CD-ROM (cloud-init's
//     NoCloud datasource finds it by the CIDATA filesystem label),
//   - a virtio NIC on a libvirt network (NAT by default) or a host bridge,
//   - a qemu-guest-agent channel (used for in-guest IP discovery),
//   - virtio rng and balloon devices, and a serial/pty console.
package domainxml

import (
	"encoding/xml"
	"fmt"
)

// DefaultEmulatorPath is the usual path to the x86_64 QEMU system emulator on a
// libvirt host. It is emitted into the domain XML; override via Input.EmulatorPath.
const DefaultEmulatorPath = "/usr/bin/qemu-system-x86_64"

// Input is the set of fields needed to render a domain. Paths are paths on the
// libvirt host (resolved by the controller from storage volumes before Build).
type Input struct {
	// Name is the libvirt domain name (unique on the host).
	Name string
	// UUID is the domain UUID. When empty, no <uuid> is emitted and libvirt
	// assigns one at define time.
	UUID string
	// MemoryBytes is the guest memory in bytes.
	MemoryBytes int64
	// VCPU is the number of virtual CPUs.
	VCPU int
	// OSDiskPath is the host path to the qcow2 overlay used as the OS disk.
	OSDiskPath string
	// CloudInitISOPath is the host path to the NoCloud cidata seed ISO. When
	// empty (for example an adopted VM re-rendered), no seed device is attached.
	CloudInitISOPath string
	// NetworkName is the libvirt network name or host bridge name.
	NetworkName string
	// NetworkType is "network" (a libvirt virtual network, the default) or
	// "bridge" (a host bridge).
	NetworkType string
	// MACAddress is an optional fixed NIC MAC. When empty libvirt assigns one.
	MACAddress string
	// EmulatorPath overrides DefaultEmulatorPath when set.
	EmulatorPath string
}

// Build validates the input and returns the domain XML document.
func Build(in Input) (string, error) {
	if in.Name == "" {
		return "", fmt.Errorf("domainxml: name must not be empty")
	}
	if in.MemoryBytes <= 0 {
		return "", fmt.Errorf("domainxml: memoryBytes must be > 0")
	}
	if in.VCPU <= 0 {
		return "", fmt.Errorf("domainxml: vcpu must be > 0")
	}
	if in.OSDiskPath == "" {
		return "", fmt.Errorf("domainxml: osDiskPath must not be empty")
	}

	emulator := in.EmulatorPath
	if emulator == "" {
		emulator = DefaultEmulatorPath
	}

	netType := in.NetworkType
	if netType == "" {
		netType = "network"
	}
	netName := in.NetworkName
	if netName == "" {
		netName = "default"
	}
	src := ifaceSource{}
	switch netType {
	case "network":
		src.Network = netName
	case "bridge":
		src.Bridge = netName
	default:
		return "", fmt.Errorf("domainxml: unknown network type %q (want network or bridge)", netType)
	}

	dom := domain{
		Type:          "kvm",
		Name:          in.Name,
		UUID:          in.UUID,
		Memory:        memory{Unit: "KiB", Value: in.MemoryBytes / 1024},
		CurrentMemory: memory{Unit: "KiB", Value: in.MemoryBytes / 1024},
		VCPU:          vcpu{Placement: "static", Value: in.VCPU},
		OS: osSpec{
			Type: osType{Arch: "x86_64", Machine: "q35", Value: "hvm"},
			Boot: bootDev{Dev: "hd"},
		},
		Features:   features{ACPI: &empty{}, APIC: &empty{}},
		CPU:        cpuSpec{Mode: "host-passthrough"},
		Clock:      clock{Offset: "utc"},
		OnPoweroff: "destroy",
		OnReboot:   "restart",
		OnCrash:    "restart",
		Devices: devices{
			Emulator: emulator,
			Disks: []disk{
				{
					Type:   "file",
					Device: "disk",
					Driver: diskDriver{Name: "qemu", Type: "qcow2"},
					Source: diskSource{File: in.OSDiskPath},
					Target: diskTarget{Dev: "vda", Bus: "virtio"},
				},
			},
			Interface: iface{
				Type:   netType,
				Source: src,
				MAC:    macAddr(in.MACAddress),
				Model:  ifaceModel{Type: "virtio"},
			},
			Channel: channel{
				Type:   "unix",
				Target: channelTarget{Type: "virtio", Name: "org.qemu.guest_agent.0"},
			},
			Serial:     &devPty{Type: "pty"},
			Console:    &devPty{Type: "pty"},
			RNG:        rng{Model: "virtio", Backend: rngBackend{Model: "random", Value: "/dev/urandom"}},
			MemBalloon: memBalloon{Model: "virtio"},
			Graphics:   graphics{Type: "vnc", Port: -1, Autoport: "yes", Listen: "127.0.0.1"},
		},
	}

	if in.CloudInitISOPath != "" {
		dom.Devices.Disks = append(dom.Devices.Disks, disk{
			Type:     "file",
			Device:   "cdrom",
			Driver:   diskDriver{Name: "qemu", Type: "raw"},
			Source:   diskSource{File: in.CloudInitISOPath},
			Target:   diskTarget{Dev: "sda", Bus: "sata"},
			ReadOnly: &empty{},
		})
	}

	out, err := xml.MarshalIndent(dom, "", "  ")
	if err != nil {
		return "", fmt.Errorf("domainxml: marshaling domain: %w", err)
	}
	return xml.Header + string(out) + "\n", nil
}

func macAddr(addr string) *macElem {
	if addr == "" {
		return nil
	}
	return &macElem{Address: addr}
}

// OverlayVolumeXML returns the storage volume XML for a qcow2 overlay backed by
// backingPath (the base cloud image). The overlay is thin: only the guest's
// writes consume space. capacityBytes is the overlay's virtual size; pass the
// base image's virtual size (or larger) so the guest disk is at least that big.
func OverlayVolumeXML(name, backingPath string, capacityBytes int64) (string, error) {
	if name == "" || backingPath == "" {
		return "", fmt.Errorf("domainxml: overlay volume needs a name and a backing path")
	}
	v := storageVol{
		Name:         name,
		Capacity:     capacity{Unit: "bytes", Value: capacityBytes},
		Target:       volTarget{Format: volFormat{Type: "qcow2"}},
		BackingStore: &backingStore{Path: backingPath, Format: volFormat{Type: "qcow2"}},
	}
	return marshalVol(v)
}

// RawVolumeXML returns the storage volume XML for a raw volume of capacityBytes,
// used for the cloud-init cidata seed (an iso9660 image uploaded into it).
func RawVolumeXML(name string, capacityBytes int64) (string, error) {
	if name == "" {
		return "", fmt.Errorf("domainxml: raw volume needs a name")
	}
	v := storageVol{
		Name:     name,
		Capacity: capacity{Unit: "bytes", Value: capacityBytes},
		Target:   volTarget{Format: volFormat{Type: "raw"}},
	}
	return marshalVol(v)
}

func marshalVol(v storageVol) (string, error) {
	out, err := xml.MarshalIndent(v, "", "  ")
	if err != nil {
		return "", fmt.Errorf("domainxml: marshaling volume: %w", err)
	}
	return string(out) + "\n", nil
}

type storageVol struct {
	XMLName      xml.Name      `xml:"volume"`
	Name         string        `xml:"name"`
	Capacity     capacity      `xml:"capacity"`
	Target       volTarget     `xml:"target"`
	BackingStore *backingStore `xml:"backingStore"`
}

type capacity struct {
	Unit  string `xml:"unit,attr"`
	Value int64  `xml:",chardata"`
}

type volTarget struct {
	Format volFormat `xml:"format"`
}

type volFormat struct {
	Type string `xml:"type,attr"`
}

type backingStore struct {
	Path   string    `xml:"path"`
	Format volFormat `xml:"format"`
}

// --- XML model -------------------------------------------------------------

type domain struct {
	XMLName       xml.Name `xml:"domain"`
	Type          string   `xml:"type,attr"`
	Name          string   `xml:"name"`
	UUID          string   `xml:"uuid,omitempty"`
	Memory        memory   `xml:"memory"`
	CurrentMemory memory   `xml:"currentMemory"`
	VCPU          vcpu     `xml:"vcpu"`
	OS            osSpec   `xml:"os"`
	Features      features `xml:"features"`
	CPU           cpuSpec  `xml:"cpu"`
	Clock         clock    `xml:"clock"`
	OnPoweroff    string   `xml:"on_poweroff"`
	OnReboot      string   `xml:"on_reboot"`
	OnCrash       string   `xml:"on_crash"`
	Devices       devices  `xml:"devices"`
}

type memory struct {
	Unit  string `xml:"unit,attr"`
	Value int64  `xml:",chardata"`
}

type vcpu struct {
	Placement string `xml:"placement,attr,omitempty"`
	Value     int    `xml:",chardata"`
}

type osSpec struct {
	Type osType  `xml:"type"`
	Boot bootDev `xml:"boot"`
}

type osType struct {
	Arch    string `xml:"arch,attr"`
	Machine string `xml:"machine,attr"`
	Value   string `xml:",chardata"`
}

type bootDev struct {
	Dev string `xml:"dev,attr"`
}

type features struct {
	ACPI *empty `xml:"acpi"`
	APIC *empty `xml:"apic"`
}

type cpuSpec struct {
	Mode string `xml:"mode,attr"`
}

type clock struct {
	Offset string `xml:"offset,attr"`
}

type empty struct{}

type devices struct {
	Emulator   string     `xml:"emulator"`
	Disks      []disk     `xml:"disk"`
	Interface  iface      `xml:"interface"`
	Channel    channel    `xml:"channel"`
	Serial     *devPty    `xml:"serial"`
	Console    *devPty    `xml:"console"`
	RNG        rng        `xml:"rng"`
	MemBalloon memBalloon `xml:"memballoon"`
	Graphics   graphics   `xml:"graphics"`
}

type disk struct {
	Type     string     `xml:"type,attr"`
	Device   string     `xml:"device,attr"`
	Driver   diskDriver `xml:"driver"`
	Source   diskSource `xml:"source"`
	Target   diskTarget `xml:"target"`
	ReadOnly *empty     `xml:"readonly"`
}

type diskDriver struct {
	Name string `xml:"name,attr"`
	Type string `xml:"type,attr"`
}

type diskSource struct {
	File string `xml:"file,attr"`
}

type diskTarget struct {
	Dev string `xml:"dev,attr"`
	Bus string `xml:"bus,attr"`
}

type iface struct {
	Type   string      `xml:"type,attr"`
	Source ifaceSource `xml:"source"`
	MAC    *macElem    `xml:"mac"`
	Model  ifaceModel  `xml:"model"`
}

type ifaceSource struct {
	Network string `xml:"network,attr,omitempty"`
	Bridge  string `xml:"bridge,attr,omitempty"`
}

type macElem struct {
	Address string `xml:"address,attr"`
}

type ifaceModel struct {
	Type string `xml:"type,attr"`
}

type channel struct {
	Type   string        `xml:"type,attr"`
	Target channelTarget `xml:"target"`
}

type channelTarget struct {
	Type string `xml:"type,attr"`
	Name string `xml:"name,attr"`
}

type devPty struct {
	Type string `xml:"type,attr"`
}

type rng struct {
	Model   string     `xml:"model,attr"`
	Backend rngBackend `xml:"backend"`
}

type rngBackend struct {
	Model string `xml:"model,attr"`
	Value string `xml:",chardata"`
}

type memBalloon struct {
	Model string `xml:"model,attr"`
}

type graphics struct {
	Type     string `xml:"type,attr"`
	Port     int    `xml:"port,attr"`
	Autoport string `xml:"autoport,attr"`
	Listen   string `xml:"listen,attr"`
}
