/*
Copyright 2026 Luther Monson.

Licensed under the MIT License. See LICENSE in the project root for details.
*/

// Package fake provides an in-memory implementation of libvirt.Client for tests.
// It needs no running libvirtd.
package fake

import (
	"context"
	"fmt"
	"sync"

	"github.com/google/uuid"

	"github.com/klotho-k8s/cluster-api-provider-libvirt/pkg/libvirt"
)

// Client is an in-memory libvirt.Client. It records the domains it knows about
// and the addresses to report for them, and it counts the operations invoked so
// tests can assert on provider behavior (for example that an existing domain was
// adopted rather than re-created).
type Client struct {
	mu sync.Mutex

	// Domains is the set of known domains keyed by name. Pre-populate it to
	// simulate a domain that an external tool created out of band (adoption).
	Domains map[string]*libvirt.Domain
	// Addresses to report from GetDomainIPs, keyed by domain name.
	Addresses map[string][]string

	// Error injection: when set, the matching method returns this error.
	CreateErr error
	GetErr    error

	// Call counters for assertions.
	CreateCalls   int
	StartCalls    int
	DestroyCalls  int
	UndefineCalls int

	// LastCreateInput records the most recent CreateDomain input so tests can
	// assert the bootstrap bytes and domain parameters crossed the boundary.
	LastCreateInput *libvirt.CreateDomainInput
}

// New returns an empty fake client.
func New() *Client {
	return &Client{
		Domains:   map[string]*libvirt.Domain{},
		Addresses: map[string][]string{},
	}
}

var _ libvirt.Client = (*Client)(nil)

// GetDomain returns a copy of the named domain or libvirt.ErrDomainNotFound.
func (c *Client) GetDomain(_ context.Context, name string) (*libvirt.Domain, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.GetErr != nil {
		return nil, c.GetErr
	}
	d, ok := c.Domains[name]
	if !ok {
		return nil, libvirt.ErrDomainNotFound
	}
	cp := *d
	return &cp, nil
}

// CreateDomain records a new domain in the Shutoff state.
func (c *Client) CreateDomain(_ context.Context, in libvirt.CreateDomainInput) (*libvirt.Domain, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.CreateErr != nil {
		return nil, c.CreateErr
	}
	if _, ok := c.Domains[in.Name]; ok {
		return nil, fmt.Errorf("fake: domain %q already exists", in.Name)
	}
	c.CreateCalls++
	cp := in
	c.LastCreateInput = &cp
	d := &libvirt.Domain{
		Name:  in.Name,
		UUID:  uuid.NewString(),
		State: libvirt.StateShutoff,
	}
	c.Domains[in.Name] = d
	out := *d
	return &out, nil
}

// StartDomain moves the domain to Running.
func (c *Client) StartDomain(_ context.Context, name string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	d, ok := c.Domains[name]
	if !ok {
		return libvirt.ErrDomainNotFound
	}
	c.StartCalls++
	d.State = libvirt.StateRunning
	return nil
}

// DestroyDomain moves the domain to Shutoff.
func (c *Client) DestroyDomain(_ context.Context, name string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	d, ok := c.Domains[name]
	if !ok {
		return libvirt.ErrDomainNotFound
	}
	c.DestroyCalls++
	d.State = libvirt.StateShutoff
	return nil
}

// UndefineDomain forgets the domain and its volumes.
func (c *Client) UndefineDomain(_ context.Context, name string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.Domains[name]; !ok {
		return libvirt.ErrDomainNotFound
	}
	c.UndefineCalls++
	delete(c.Domains, name)
	delete(c.Addresses, name)
	return nil
}

// GetDomainIPs returns the configured addresses for the domain.
func (c *Client) GetDomainIPs(_ context.Context, name string) ([]string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.Addresses[name], nil
}

// Close is a no-op for the fake.
func (c *Client) Close() error { return nil }
