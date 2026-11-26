# Makefile for cluster-api-provider-libvirt.
#
# controller-gen and kustomize are invoked with `go run` at pinned versions, so
# no separately installed kubebuilder/controller-gen is required.
#
# The whole provider is pure Go: the controller talks to libvirtd over the
# libvirt wire protocol via github.com/digitalocean/go-libvirt, so it builds and
# unit-tests on any platform with CGO off. A live run needs a reachable libvirtd.

CONTROLLER_GEN_VER ?= v0.19.0
KUSTOMIZE_VER ?= v5.8.1
CONTROLLER_GEN = go run sigs.k8s.io/controller-tools/cmd/controller-gen@$(CONTROLLER_GEN_VER)
KUSTOMIZE = go run sigs.k8s.io/kustomize/kustomize/v5@$(KUSTOMIZE_VER)

.PHONY: all
all: generate manifests fmt vet build test

.PHONY: generate
generate: ## Generate DeepCopy methods.
	$(CONTROLLER_GEN) object:headerFile="hack/boilerplate.go.txt" paths="./api/v1alpha1"

.PHONY: manifests
manifests: ## Generate CRDs and RBAC.
	$(CONTROLLER_GEN) crd paths="./api/v1alpha1" output:crd:artifacts:config=config/crd/bases
	$(CONTROLLER_GEN) rbac:roleName=manager-role paths="./internal/controller/..." output:rbac:artifacts:config=config/rbac

.PHONY: fmt
fmt: ## Run gofmt.
	gofmt -w .

.PHONY: vet
vet: ## Run go vet for the Linux controller build.
	GOOS=linux CGO_ENABLED=0 go vet ./...

.PHONY: build
build: ## Build the Linux controller (manager) binary.
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -o bin/manager ./cmd/manager

.PHONY: test
test: ## Run unit tests (no libvirtd required).
	CGO_ENABLED=0 go test ./... -count=1

.PHONY: release-manifests
release-manifests: manifests ## Render the infrastructure-components manifest.
	$(KUSTOMIZE) build config/default > infrastructure-components.yaml
