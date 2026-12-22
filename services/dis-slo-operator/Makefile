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

ASO_MODULE ?= github.com/Azure/azure-service-operator/v2
ASO_CRD_DIR ?= $(LOCALBIN)/aso-crds
ASO_CRDS ?= prometheusrulegroups.alertsmanagement.azure.com

# The envtest controller suite needs the ASO CRDs on disk. This rule has no
# recipe. It adds aso-crds as a prerequisite of the shared setup-envtest
# target and keeps its recipe.
setup-envtest: aso-crds

# ASO publishes its CRDs only as one release bundle. envtest installs every
# CRD that it finds, so this target copies only the CRDs that the operator
# writes.
.PHONY: aso-crds
aso-crds: ## Copy the ASO CRDs of the go.mod version from the ASO release bundle for envtest.
	@set -e; mkdir -p "$(ASO_CRD_DIR)"; \
	version="$$(GOWORK=off go list -m -f '{{.Version}}' $(ASO_MODULE))"; \
	bundle="$(LOCALBIN)/aso-crds-$$version.yaml"; \
	if [ ! -f "$$bundle" ]; then \
		curl -fsSL -o "$$bundle.tmp" "https://github.com/Azure/azure-service-operator/releases/download/$$version/azureserviceoperator_customresourcedefinitions_$$version.yaml"; \
		mv "$$bundle.tmp" "$$bundle"; \
	fi; \
	for crd in $(ASO_CRDS); do \
		out="$(ASO_CRD_DIR)/$$crd.yaml"; \
		grep -qx "    app.kubernetes.io/version: $$version" "$$out" 2>/dev/null && continue; \
		awk -v name="$$crd" '/^---$$/ { if (found) for (i = 1; i <= n; i++) print lines[i]; n = 0; found = 0; next } \
			{ lines[++n] = $$0 } $$0 == "  name: " name { found = 1 } \
			END { if (found) for (i = 1; i <= n; i++) print lines[i] }' "$$bundle" > "$$out"; \
		[ -s "$$out" ] || { rm -f "$$out"; echo "CRD $$crd not found in $$bundle" >&2; exit 1; }; \
	done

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

# A Kind cluster has no ASO, so no webhook converts the versions of an ASO CRD.
.PHONY: install-aso-crds-kind
install-aso-crds-kind: setup-test-e2e aso-crds ## Install the ASO CRDs in the Kind cluster with no conversion webhook.
	@set -e; for crd in $(ASO_CRDS); do \
		KUBECONFIG=$(KIND_KUBECONFIG) "$(KUBECTL)" --context kind-$(KIND_CLUSTER) apply --server-side --force-conflicts -f "$(ASO_CRD_DIR)/$$crd.yaml"; \
		KUBECONFIG=$(KIND_KUBECONFIG) "$(KUBECTL)" --context kind-$(KIND_CLUSTER) patch crd "$$crd" --type=json -p='[{"op":"replace","path":"/spec/conversion","value":{"strategy":"None"}}]'; \
	done

# config/default has placeholders that Flux fills in. config/kind sets fixed
# values and installs the ASO CRDs, so the operator starts in a local Kind
# cluster.
.PHONY: deploy-kind
deploy-kind: setup-test-e2e manifests kustomize install-aso-crds-kind ## Deploy controller to a Kind cluster with the fixed values of config/kind.
	@set -e; \
		kustomize_file="config/manager/kustomization.yaml"; \
		kustomize_backup="$$(mktemp)"; \
		cp "$$kustomize_file" "$$kustomize_backup"; \
		trap 'cp "$$kustomize_backup" "$$kustomize_file"; rm -f "$$kustomize_backup"' EXIT; \
		( cd config/manager && "$(KUSTOMIZE)" edit set image controller=${IMG} ); \
		"$(KUSTOMIZE)" build config/kind | KUBECONFIG=$(KIND_KUBECONFIG) "$(KUBECTL)" --context kind-$(KIND_CLUSTER) apply -f -
