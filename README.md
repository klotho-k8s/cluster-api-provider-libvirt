# cluster-api-provider-libvirt

A [Cluster API](https://cluster-api.sigs.k8s.io/) infrastructure provider for
**libvirt / KVM** (QEMU virtual machines). It reconciles Cluster API `Machine`s
into QEMU VMs on a libvirt host, delivering bootstrap data over a NoCloud
cloud-init seed.

> **⚠️ Experimental / alpha — single-node dev clusters.**
> This provider is **experimental** and intended for local development. It is
> **not** production-ready: no multi-host scheduling, no load balancer, no HA.
> The agreed shape is a **flat, single control-plane-node cluster**. The
> controller builds, unit tests, and implements the Cluster API v1beta2 provider
> contract, and the libvirt client is written against the real
> `github.com/digitalocean/go-libvirt` API. A klotho-driven live run on real
> qemu/KVM has **booted node zero, brought this controller (and the other three
> Cluster API controllers) to Ready, and adopted the `LibvirtCluster`**; a full
> `create → pivot → delete` on the current template is still being re-verified.
> See "What is and is not verified" below.

## Why libvirt is the easy local-hypervisor provider

The sibling local-hypervisor providers each needed a **custom host agent**: the
Hyper-V provider needed a gRPC daemon to reach WMI, and the
Virtualization.framework provider needs a daemon plus a per-VM runner because the
framework is in-process and has no remote API.

**libvirt already ships that daemon.** `libvirtd` owns the QEMU domains *and*
exposes a remote API (over TCP, TLS, SSH, or a local socket). So this provider's
controller talks **straight to libvirtd** — there is no custom host agent to
build, sign, install, or supervise.

```
 Linux pod (in the mgmt cluster)                    libvirt host
 ┌───────────────────────────────┐                 ┌──────────────────────────┐
 │ manager (this controller)      │  libvirt wire   │ libvirtd                 │
 │  LibvirtCluster / LibvirtMachine│ ──────────────▶ │  owns the QEMU domains   │
 │  reconcilers                   │  qemu+tcp/tls/ssh│  + storage pools         │
 │  go-libvirt (pure Go, no cgo)  │                 │  ┌────────┐  ┌────────┐   │
 └───────────────────────────────┘                 │  │ domain │  │ domain │   │
                                                    │  │ (QEMU) │  │ (QEMU) │   │
                                                    │  └────────┘  └────────┘   │
                                                    └──────────────────────────┘
```

The controller uses [`github.com/digitalocean/go-libvirt`](https://github.com/digitalocean/go-libvirt),
which speaks the libvirt RPC wire protocol **directly in Go — no cgo, no libvirt
client library on the build or run host**. So the whole provider builds and
unit-tests on any platform (`GOOS=linux CGO_ENABLED=0 go build ./...`); only a
live run needs a reachable `libvirtd`.

## CRDs

Four CRDs in the `infrastructure.cluster.x-k8s.io` group (API version
`v1alpha1`, targeting the CAPI **v1beta2** contract):

| Kind | Purpose |
| --- | --- |
| `LibvirtCluster` / `LibvirtClusterTemplate` | Cluster-level infra: the control plane endpoint, the libvirtd **connectionURI**, an optional credentials **secretRef**, and optional failure domains. |
| `LibvirtMachine` / `LibvirtMachineTemplate` | A single libvirt domain backing a Cluster API `Machine`: base image, storage pool, network, CPU/memory. |

Every CRD carries the Cluster API contract-version labels
(`cluster.x-k8s.io/v1beta1` and `cluster.x-k8s.io/v1beta2`) so clusterctl and the
core controllers recognize which contract the types satisfy.

## Connecting to libvirtd

`LibvirtCluster.spec.connectionURI` is a standard libvirt URI:

| URI | Transport |
| --- | --- |
| `qemu+tcp://host/system` | plain TCP (no encryption — development only) |
| `qemu+tls://host:16514/system` | TLS with x509 client certificates |
| `qemu+ssh://user@host/system` | tunneled over SSH |
| `qemu:///system` | local Unix socket (controller running on the host) |

The host portion is recorded in the machine providerID
(`libvirt://<host>/<domain-uuid>`).

### Credentials (TLS / SSH) from a Secret

`LibvirtCluster.spec.secretRef` optionally points at a `Secret` in the same
namespace. The controller materializes recognized keys onto disk for the
connection and removes them when the connection closes:

- **TLS** (`qemu+tls`): `cacert.pem`, `clientcert.pem`, `clientkey.pem` → used as
  the libvirt `pkipath`.
- **SSH** (`qemu+ssh`): `id_ed25519` or `id_rsa` → the private key; optional
  `known_hosts`.

When no `secretRef` is set, libvirt falls back to its default PKI paths and the
pod's SSH configuration.

## Adoption by name (boot node zero, then adopt)

The machine controller **looks up an existing domain by name first and adopts it
if present**, defining one only when none exists. This is what lets klotho
hand-boot a `<cluster>-bootstrap` domain out of band and then hand it to Cluster
API, which **takes ownership without recreating it**. Lookup name precedence:

1. `LibvirtMachine.spec.domainName`, else
2. the owning `Machine`'s name, else
3. the `LibvirtMachine`'s name.

Adopted domains are recorded with `status.adopted: true` and are **not**
re-provisioned (no new seed, no new disk); the provider only ensures they run.

## VM creation

For a domain it creates (not adopts) the provider, via libvirtd:

1. Creates a **qcow2 overlay** in the storage pool, backed by the base cloud
   image volume (`spec.image`) — only the guest's writes consume space; the base
   image is never modified.
2. Builds a **NoCloud `cidata` seed** (an iso9660 image, volume label `CIDATA`,
   containing `user-data` = the bootstrap secret verbatim and `meta-data`) in the
   controller, creates a raw volume for it, and **uploads** the bytes into that
   volume via libvirt's storage stream (so nothing assumes a shared filesystem
   between the controller and the host).
3. Defines a domain with a **virtio** OS disk, the seed attached as a read-only
   **CD-ROM** (cloud-init's NoCloud datasource finds it by the `CIDATA` label), a
   **virtio NIC** on the libvirt NAT network (default) or a bridge, a
   **qemu-guest-agent** channel for IP discovery, and virtio **rng**/**balloon**.
4. Chooses the domain **UUID** up front and uses it as the cloud-init
   `instance-id`, so the node's kubelet `--provider-id` (built from
   `instance_id`) matches the Cluster API providerID (built from the UUID).
5. Starts the domain.

The domain-XML and seed builders are pure functions (`pkg/domainxml`,
`pkg/cloudinit`) and are unit tested directly.

## Provider ID

```
libvirt://<host>/<domain-uuid>
```

`<host>` is parsed from `LibvirtCluster.spec.connectionURI` (default `localhost`
for a local socket); `<domain-uuid>` is the UUID libvirt assigns the domain,
which is also the cloud-init `instance-id`.

## Guest IP discovery

Addresses come from libvirt: first the network's DHCP leases
(`DomainInterfaceAddresses`, lease source), falling back to the
**qemu-guest-agent** when the guest is up. The endpoint for the flat single-node
template is node zero's address (klotho sets the control plane endpoint from the
bootstrap node); kube-vip is intentionally out of scope for the single-node shape.

## Teardown — a clean finisher for the last node

Because libvirtd is reachable **from outside the cluster**, the controller (and
klotho) can tear a VM down by calling libvirtd directly, even when the VM being
destroyed is the **last control-plane node running the management cluster**. This
sidesteps the self-hosted-delete deadlock where a node cannot delete itself:
libvirtd is the external actor that finishes the job.

Delete is a stepped, requeued state machine:

- **active domain** → force **destroy** (virsh-destroy), requeue;
- **stopped domain** → **undefine** and delete the per-VM overlay and cidata
  volumes it references (the base image, only a backing store, is left intact),
  requeue;
- **absent domain** → finalizer removed, done.

If the owning `Machine` is already gone while the `LibvirtMachine` is being
deleted, the finalizer is removed to unblock cluster deletion (the underlying
domain should then be verified by an administrator), mirroring CAPD/CAPMOX.

## Install

```sh
# Install the provider CRDs/controller (rendered manifest):
kubectl apply -f infrastructure-components.yaml

# (optional) credentials Secret for a qemu+tls or qemu+ssh connection:
kubectl create secret generic my-cluster-libvirt-creds -n default \
  --from-file=cacert.pem --from-file=clientcert.pem --from-file=clientkey.pem
```

With `clusterctl`, this repo is a local provider: `metadata.yaml` maps the v0.1
series to the v1beta2 contract, `templates/cluster-template.yaml` is the flat
single-node topology, and `infrastructure-components.yaml` is the rendered
install manifest.

## Live-testing on a libvirt host

Unit tests need nothing; a real bring-up needs a `libvirtd` you can reach.

1. **Host**: any machine with KVM + libvirt (`libvirtd`). Enable a remote
   transport (for example TLS on `16514`, or SSH), or run the controller on the
   host and use `qemu:///system`.
2. **Base image**: put a cloud-init enabled **qcow2** cloud image into a storage
   pool (default pool `default`, usually `/var/lib/libvirt/images`), e.g.
   ```sh
   virsh vol-create-as default ubuntu-24.04.qcow2 10G --format qcow2
   virsh vol-upload --pool default ubuntu-24.04.qcow2 noble-server-cloudimg-amd64.img
   ```
   Set `LibvirtMachine.spec.image` to that volume's name and
   `spec.storagePool` to the pool.
3. **Network**: the default libvirt NAT network (`default`) works out of the box;
   or set `spec.network.type: bridge` with a host bridge name.
4. **Connection**: set `LibvirtCluster.spec.connectionURI` (and `secretRef` for
   TLS/SSH), and `${LIBVIRT_HOST}` in the template so the kubelet provider-id
   matches.

```sh
clusterctl generate cluster my-cluster \
  --from templates/cluster-template.yaml \
  --kubernetes-version v1.33.0 \
  | kubectl apply -f -
```

## Repository layout

```
api/v1alpha1/                 CRD types + generated deepcopy (contract labels)
internal/controller/          LibvirtCluster and LibvirtMachine reconcilers
internal/service/vmservice/   adopt-or-create and destroy-then-undefine lifecycle
pkg/libvirt/                  libvirt.Client interface + in-memory fake
pkg/libvirt/libvirtd/         production client over go-libvirt + credential materialization
pkg/domainxml/                pure domain-XML and storage-volume-XML builders
pkg/cloudinit/                NoCloud cidata seed builder
cmd/manager/                  the Linux controller
config/                       CRDs, RBAC, manager Deployment, kustomize
templates/                    flat single-node Cluster API topology
Dockerfile.linux              controller image
```

## What is and is not verified

- **Verified (Linux/CI):** `GOOS=linux CGO_ENABLED=0 go build ./...`, `go vet`,
  and the unit tests — domain-XML generation, the cidata seed, adopt-by-name, and
  destroy-then-undefine teardown against a fake libvirt interface. No `libvirtd`
  is required for any of this.
- **Exercised live (real qemu/KVM):** a klotho-driven run on a real libvirt/KVM
  host booted **node zero**, brought all four Cluster API controllers — including
  this libvirt infrastructure controller — to **Ready**, and the controller
  **adopted the `LibvirtCluster`**. The provider has therefore run against real
  `libvirtd`, not only the in-memory fake.
- **Still being re-verified:** a full, unattended `create → pivot → delete` on
  the current released `templates/cluster-template.yaml`. That template was just
  corrected to the CAPI v1.12.9 KubeadmControlPlane v1beta2 contract (nested
  `machineTemplate.spec.infrastructureRef`), and the complete lifecycle on the
  shipped template is being re-run before it is signed off. Treat the provider as
  **alpha**: real hardware has booted a node and the controller reconciles live,
  but the end-to-end cluster lifecycle is not yet fully verified.

## Developing

Requires Go 1.26+. `controller-gen` and `kustomize` run via `go run` at pinned
versions, so no kubebuilder install is needed.

```sh
make generate          # DeepCopy
make manifests         # CRDs + RBAC
make build             # Linux controller binary
make test              # unit tests (no libvirtd required)
make release-manifests # render infrastructure-components.yaml
```

## License

MIT (see [LICENSE](LICENSE)). Note the Cluster API ecosystem norm is Apache-2.0;
switch the license if you prefer to align with upstream conventions.
