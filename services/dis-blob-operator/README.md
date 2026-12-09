# dis-blob-operator

Kubernetes operator that gives DIS app teams self-service Azure Blob Storage.

A team creates `StorageAccount` and `BlobContainer` custom resources in its product namespace. The operator creates the storage account and its blob containers in Azure. The operator does not call Azure itself: it creates Azure Service Operator (ASO) resources, as `dis-messaging-operator` and `dis-vault-operator` do.

The tracking issue is [Altinn/altinn-platform#2326](https://github.com/Altinn/altinn-platform/issues/2326).

## Status

This is the `kubebuilder init` scaffold. It has no API and no controller yet. The `StorageAccount` and `BlobContainer` CRDs (API group `blob.dis.altinn.cloud`) and the logic that creates the ASO resources land in follow-up pull requests.

## Development

```sh
make setup-local-env   # install tooling into bin/ (once per checkout)
make run-checks-ci-cache   # fmt, generate, manifests, test, lint
```

Unit and envtest suites run with `make test-cache`. See `AGENTS.md` for the required verification steps.
