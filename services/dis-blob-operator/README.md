# dis-blob-operator

Kubernetes operator that gives DIS app teams self-service Azure Blob Storage.

A team creates `StorageAccount` and `BlobContainer` custom resources in its product namespace. The operator creates the storage account and its blob containers in Azure. The operator does not call Azure itself: it creates Azure Service Operator (ASO) resources, as `dis-messaging-operator` and `dis-vault-operator` do.

The tracking issue is [Altinn/altinn-platform#2326](https://github.com/Altinn/altinn-platform/issues/2326).

## Status

This is a scaffold. It serves the `StorageAccount` CRD (`blob.dis.altinn.cloud/v1alpha1`) and registers an empty controller. It reads and validates its configuration at start. The `BlobContainer` CRD and the logic that creates the ASO resources land in follow-up pull requests.

## Configuration

The operator reads these environment variables at start. It removes spaces and newlines around each value. When a value is missing or not valid, the operator stops with one error that names every such variable.

| Variable | Required | Default | Value |
|---|---|---|---|
| `DISBLOB_AZURE_SUBSCRIPTION_ID` | Yes | | UUID of the subscription of the storage accounts |
| `DISBLOB_AZURE_TENANT_ID` | Yes | | UUID of the Entra tenant |
| `DISBLOB_RESOURCE_GROUP` | Yes | | Resource group of the storage accounts |
| `DISBLOB_LOCATION` | Yes | | Azure region, for example `norwayeast` |
| `DISBLOB_ENV` | Yes | | Environment, for example `at22`. Only lowercase letters and digits. It is part of the storage account name |
| `DISBLOB_AKS_SUBNET_IDS` | Yes | | Resource IDs of the cluster subnets, joined with `,` |
| `DISBLOB_BASE_TAGS` | Yes | | Platform tags as a JSON object of strings. At most 20 tags. The count includes the keys `repository`, `finops_product` and `product`, which the operator can add. `{}` when there are none |
| `DISBLOB_VPN_EXIT_NODE_SUBNET_ID` | No | No VPN subnet | Resource ID of the subnet of the VPN exit node |
| `DISBLOB_DEFAULT_REDUNDANCY` | No | `ZRS` | `LRS`, `ZRS`, `GRS` or `GZRS`. The redundancy when `spec.redundancy` is empty |
| `DISBLOB_MAX_ACCOUNTS_PER_NAMESPACE` | No | `10` | Positive integer. The limit of `StorageAccount` resources in a product namespace |

Flux puts the values into `config/default/deploy_vars_patch.yaml`. Each value is a block scalar (`|`), so it stays a string after the substitution, also when it is JSON, a number or empty.

## Storage account name

The operator makes the Azure name from the namespace, the `StorageAccount` name and `DISBLOB_ENV`. It removes all characters that are not lowercase letters or digits, keeps the first 14 characters, and adds 10 characters of a SHA-256 hash. The hash input is the three values and the resource ID of the resource group (`/subscriptions/<DISBLOB_AZURE_SUBSCRIPTION_ID>/resourceGroups/<DISBLOB_RESOURCE_GROUP>`) in lowercase. So two clusters with the same `DISBLOB_ENV` and different resource groups give different names. The same values always give the same name. A cluster that moves to another resource group gets new names.

## Development

```sh
make setup-local-env   # install tooling into bin/ (once per checkout)
make run-checks-ci-cache   # fmt, generate, manifests, test, lint
```

Unit and envtest suites run with `make test-cache`. See `AGENTS.md` for the required verification steps.
