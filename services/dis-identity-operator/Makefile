APP_NAME ?= dis-identity-operator
IMG ?= controller:latest
CONTAINER_TOOL ?= docker

# Tool versions matching the kubebuilder v4.16.0 scaffold (override the
# Makefile.common defaults). Keep GOLANGCI_LINT_VERSION in sync with
# .custom-gcl.yml and the golangci-lint-action version in CI.
KUSTOMIZE_VERSION ?= v5.8.1
CONTROLLER_TOOLS_VERSION ?= v0.22.0
GOLANGCI_LINT_VERSION ?= v2.15.0

# e2e: test values for the placeholders in config/default, which `make deploy` needs.
E2E_ENV := DISID_ISSUER_URL=https://issuer.example.test DISID_TARGET_RESOURCE_GROUP=e2e-rg \
	DISID_TARGET_TENANT_ID=00000000-0000-0000-0000-000000000000 DISID_BASE_TAGS=

include ../../Makefile.common

##@ Identity-specific

ASO_CRD_VERSION ?= v2.13.0

# The envtest controller suite needs the Azure Service Operator CRDs on disk.
# This recipe-less rule augments the setup-envtest target from Makefile.common
# with an extra prerequisite (it does not override the recipe).
setup-envtest: aso-crds

.PHONY: aso-crds
aso-crds: ## Download the ASO CRDs locally if necessary.
	@mkdir -p $(LOCALBIN)/aso-crds
	curl -sSL https://github.com/Azure/azure-service-operator/releases/download/$(ASO_CRD_VERSION)/azureserviceoperator_customresourcedefinitions_$(ASO_CRD_VERSION).yaml -o $(LOCALBIN)/aso-crds/azureserviceoperator_customresourcedefinitions_$(ASO_CRD_VERSION).yaml
