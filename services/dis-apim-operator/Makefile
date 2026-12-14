APP_NAME ?= dis-apim-operator
IMG ?= controller:latest
CONTAINER_TOOL ?= podman

# Tool versions matching the kubebuilder v4.16.0 scaffold (override the
# Makefile.common defaults). Keep GOLANGCI_LINT_VERSION in sync with
# .custom-gcl.yml and the golangci-lint-action version in CI.
KUSTOMIZE_VERSION ?= v5.8.1
CONTROLLER_TOOLS_VERSION ?= v0.22.0
GOLANGCI_LINT_VERSION ?= v2.15.0

# e2e: test values for the placeholders in config/default, which `make deploy` needs.
E2E_ENV := DISAPIM_SUBSCRIPTION_ID=00000000-0000-0000-0000-000000000000 DISAPIM_RESOURCE_GROUP=e2e-rg \
	DISAPIM_APIM_SERVICE_NAME=e2e-apim DISAPIM_DEFAULT_LOGGER_ID=e2e-logger DISAPIM_NAMESPACE_SUFFIX=e2e \
	DISAPIM_WORKLOAD_IDENTITY_CLIENT_ID=00000000-0000-0000-0000-000000000000

include ../../Makefile.common
