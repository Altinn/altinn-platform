APP_NAME ?= dis-slo-operator
# Keep the localhost/ prefix: in local Kind flows we load this image directly,
# and this avoids accidental registry lookups when the image name is overridden.
IMG ?= localhost/controller:latest
CONTAINER_TOOL ?= podman

# Consumed by Makefile.common: operator CI check suite and local tooling bootstrap.
RUN_CHECKS := fmt generate manifests test lint
SETUP_TOOLS := golangci-lint kustomize controller-gen setup-envtest

# Tool versions for the kubebuilder 4.16 scaffold, overriding the Makefile.common
# defaults. Keep GOLANGCI_LINT_VERSION in sync with .custom-gcl.yml and the
# golangci-lint version in .github/workflows/dis-slo-lint-test.yml.
KUSTOMIZE_VERSION ?= v5.8.1
CONTROLLER_TOOLS_VERSION ?= v0.22.0
GOLANGCI_LINT_VERSION ?= v2.15.0

include ../../Makefile.common

##@ SLO-specific

WORKSPACE_ROOT ?= $(abspath $(CURDIR)/../..)

# Local dev also initialises the go.work workspace so builds resolve this
# module when a checkout carries a dev go.work.
setup-local-env: workspace

.PHONY: workspace
workspace: ## Add dis-slo-operator to the local dev go.work (not committed).
	@cd "$(WORKSPACE_ROOT)" && \
	if [ -f go.work ]; then \
		echo "go.work already exists; updating modules"; \
		go work use ./services/dis-slo-operator; \
	else \
		GOWORK="$(WORKSPACE_ROOT)/go.work" go work init ./services/dis-slo-operator; \
	fi
	@echo "Local workspace at $(WORKSPACE_ROOT)/go.work (ignored by git)."

.PHONY: workspace-clean
workspace-clean: ## Remove local go.work/go.work.sum (dev only).
	@rm -f "$(WORKSPACE_ROOT)/go.work" "$(WORKSPACE_ROOT)/go.work.sum"

##@ Kind

KIND_IMAGE_ARCHIVE := bin/dis-slo-operator_image.tar

.PHONY: kind-load
kind-load: setup-test-e2e ## Load the controller image into the Kind cluster.
	$(CONTAINER_TOOL) save -o $(KIND_IMAGE_ARCHIVE) $(IMG)
	$(KIND) load image-archive --name $(KIND_CLUSTER) $(KIND_IMAGE_ARCHIVE)

# config/default has placeholders that Flux fills in. config/kind sets fixed
# values, so the operator starts in a local Kind cluster.
.PHONY: deploy-kind
deploy-kind: setup-test-e2e manifests kustomize ## Deploy controller to a Kind cluster with the fixed values of config/kind.
	@set -e; \
		kustomize_file="config/manager/kustomization.yaml"; \
		kustomize_backup="$$(mktemp)"; \
		cp "$$kustomize_file" "$$kustomize_backup"; \
		trap 'cp "$$kustomize_backup" "$$kustomize_file"; rm -f "$$kustomize_backup"' EXIT; \
		( cd config/manager && "$(KUSTOMIZE)" edit set image controller=${IMG} ); \
		"$(KUSTOMIZE)" build config/kind | KUBECONFIG=$(KIND_KUBECONFIG) "$(KUBECTL)" --context kind-$(KIND_CLUSTER) apply -f -
