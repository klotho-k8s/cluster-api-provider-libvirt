/*
Copyright 2026 Luther Monson.

Licensed under the MIT License. See LICENSE in the project root for details.
*/

package libvirtd

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
)

// tlsFiles are the libvirt PKI filenames looked for in the credentials Secret
// for a qemu+tls connection. They are written into a pkipath directory.
var tlsFiles = []string{"cacert.pem", "clientcert.pem", "clientkey.pem"}

// sshKeyNames are the private key filenames looked for in the Secret for a
// qemu+ssh / qemu+libssh connection.
var sshKeyNames = []string{"id_ed25519", "id_rsa"}

// ApplyCredentials materializes a credentials Secret's data into on-disk files
// and augments the connection URI to reference them, returning the augmented URI
// and a cleanup func that removes the files (call it on Close). When data is
// empty it is a no-op: the original URI is returned with a no-op cleanup, and
// libvirt falls back to its default PKI paths / the pod's SSH config.
//
// Recognized keys:
//   - qemu+tls: cacert.pem, clientcert.pem, clientkey.pem -> a pkipath directory
//     ( ?pkipath=... ), unless the URI already sets pkipath.
//   - qemu+ssh / qemu+libssh: id_ed25519 or id_rsa -> ?keyfile=..., and
//     known_hosts -> ?known_hosts=..., unless already set on the URI.
func ApplyCredentials(uri string, data map[string][]byte) (string, func(), error) {
	noop := func() {}
	if len(data) == 0 {
		return uri, noop, nil
	}

	u, err := url.Parse(uri)
	if err != nil {
		return "", noop, fmt.Errorf("libvirtd: parsing connection URI %q: %w", uri, err)
	}

	dir, err := os.MkdirTemp("", "capi-libvirt-creds-")
	if err != nil {
		return "", noop, fmt.Errorf("libvirtd: creating credentials dir: %w", err)
	}
	cleanup := func() { _ = os.RemoveAll(dir) }

	if err := writeFiles(dir, data); err != nil {
		cleanup()
		return "", noop, err
	}

	q := u.Query()
	if hasAll(data, tlsFiles) && q.Get("pkipath") == "" {
		q.Set("pkipath", dir)
	}
	for _, name := range sshKeyNames {
		if _, ok := data[name]; ok && q.Get("keyfile") == "" {
			q.Set("keyfile", filepath.Join(dir, name))
			break
		}
	}
	if _, ok := data["known_hosts"]; ok && q.Get("known_hosts") == "" {
		q.Set("known_hosts", filepath.Join(dir, "known_hosts"))
	}
	u.RawQuery = q.Encode()

	return u.String(), cleanup, nil
}

// writeFiles writes every recognized credential key to dir with tight perms.
func writeFiles(dir string, data map[string][]byte) error {
	recognized := map[string]bool{"known_hosts": true}
	for _, n := range tlsFiles {
		recognized[n] = true
	}
	for _, n := range sshKeyNames {
		recognized[n] = true
	}
	for name, content := range data {
		if !recognized[name] {
			continue
		}
		if err := os.WriteFile(filepath.Join(dir, name), content, 0o600); err != nil {
			return fmt.Errorf("libvirtd: writing credential %q: %w", name, err)
		}
	}
	return nil
}

func hasAll(data map[string][]byte, names []string) bool {
	for _, n := range names {
		if _, ok := data[n]; !ok {
			return false
		}
	}
	return true
}
