APP_NAME ?= dis-cache-operator
# Keep the localhost/ prefix: in local Kind flows we load this image directly,
# and this avoids accidental registry lookups when the image name is overridden.
IMG ?= localhost/controller:latest
CONTAINER_TOOL ?= podman

# Consumed by Makefile.common: operator CI check suite and local tooling bootstrap.
RUN_CHECKS := fmt generate manifests test lint
SETUP_TOOLS := golangci-lint kustomize controller-gen setup-envtest

include ../../Makefile.common

##@ Cache-specific

VALKEY_OPERATOR_MODULE ?= github.com/valkey-io/valkey-operator
VALKEY_CRD_DIR ?= $(LOCALBIN)/valkey-crds
LINKERD_MODULE ?= github.com/linkerd/linkerd2
LINKERD_CRD_DIR ?= $(LOCALBIN)/linkerd-crds
LINKERD_POLICY_CRDS ?= server authorization-policy meshtls-authentication network-authentication

# The ValkeyCluster CRD of the valkey-operator before spec.acl, for the spec
# that runs the operator against it.
VALKEY_OLD_VERSION ?= v0.5.0
VALKEY_OLD_CRD_DIR ?= $(LOCALBIN)/valkey-crds-$(VALKEY_OLD_VERSION)
override VALKEY_OLD_CRD_DIR := $(abspath $(VALKEY_OLD_CRD_DIR))
export VALKEY_OLD_CRD_DIR

# The envtest controller suite needs the ValkeyCluster and linkerd policy
# CRDs on disk. This rule has no recipe. It adds the CRD targets as
# prerequisites of the shared setup-envtest target and keeps its recipe.
setup-envtest: valkey-crds valkey-old-crds linkerd-crds

.PHONY: valkey-crds
valkey-crds: ## Copy the valkey-operator CRDs from the Go module cache for envtest.
	@mkdir -p "$(VALKEY_CRD_DIR)"
	@module_dir="$$(GOWORK=off go list -m -f '{{.Dir}}' $(VALKEY_OPERATOR_MODULE))"; \
	cp -f "$$module_dir"/config/crd/bases/valkey.io_*.yaml "$(VALKEY_CRD_DIR)/" && chmod u+w "$(VALKEY_CRD_DIR)"/*.yaml

.PHONY: valkey-old-crds
valkey-old-crds: ## Copy the ValkeyCluster CRD of an older valkey-operator for envtest.
	@mkdir -p "$(VALKEY_OLD_CRD_DIR)"
	@module_dir="$$(cd "$$(mktemp -d)" && GOWORK=off GOFLAGS= go mod download -json $(VALKEY_OPERATOR_MODULE)@$(VALKEY_OLD_VERSION) | sed -n 's/^[[:space:]]*"Dir": "\(.*\)",$$/\1/p')"; \
	test -n "$$module_dir" && cp -f "$$module_dir"/config/crd/bases/valkey.io_valkeyclusters.yaml "$(VALKEY_OLD_CRD_DIR)/" && chmod u+w "$(VALKEY_OLD_CRD_DIR)"/*.yaml

.PHONY: linkerd-crds
linkerd-crds: ## Copy the linkerd policy CRDs from the Go module cache for envtest.
	@mkdir -p "$(LINKERD_CRD_DIR)"
	@module_dir="$$(GOWORK=off go list -m -f '{{.Dir}}' $(LINKERD_MODULE))"; \
	for crd in $(LINKERD_POLICY_CRDS); do \
		grep -v '{{' "$$module_dir/charts/linkerd-crds/templates/policy/$$crd.yaml" > "$(LINKERD_CRD_DIR)/$$crd.yaml"; \
	done

WORKSPACE_ROOT ?= $(abspath $(CURDIR)/../..)

# Local dev also initialises the go.work workspace so builds resolve this
# module when a checkout carries a dev go.work.
setup-local-env: workspace

.PHONY: workspace
workspace: ## Add dis-cache-operator to the local dev go.work (not committed).
	@cd "$(WORKSPACE_ROOT)" && \
	if [ -f go.work ]; then \
		echo "go.work already exists; updating modules"; \
		go work use ./services/dis-cache-operator; \
	else \
		GOWORK="$(WORKSPACE_ROOT)/go.work" go work init ./services/dis-cache-operator; \
	fi
	@echo "Local workspace at $(WORKSPACE_ROOT)/go.work (ignored by git)."

.PHONY: workspace-clean
workspace-clean: ## Remove local go.work/go.work.sum (dev only).
	@rm -f "$(WORKSPACE_ROOT)/go.work" "$(WORKSPACE_ROOT)/go.work.sum"
