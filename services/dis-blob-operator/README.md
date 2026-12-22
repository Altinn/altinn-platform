# dis-blob-operator

Kubernetes operator that gives DIS app teams self-service Azure Blob Storage.

A team creates `StorageAccount` and `BlobContainer` custom resources in its product namespace. The operator creates the storage account and its blob containers in Azure. The operator does not call Azure itself: it creates Azure Service Operator (ASO) resources, as `dis-messaging-operator` and `dis-vault-operator` do.

The tracking issue is [Altinn/altinn-platform#2326](https://github.com/Altinn/altinn-platform/issues/2326).

## Status

The operator serves the `StorageAccount` and `BlobContainer` CRDs (`blob.dis.altinn.cloud/v1alpha1`). For each `StorageAccount`, it creates an ASO `StorageAccount` and an ASO `StorageAccountsBlobService` with the same name in the same namespace, and reports their state. For each `BlobContainer`, it creates an ASO `StorageAccountsBlobServicesContainer` with the same name in the same namespace, and reports its state. It does not create role assignments yet. The operator needs the ASO CRDs `storageaccounts.storage.azure.com`, `storageaccountsblobservices.storage.azure.com` and `storageaccountsblobservicescontainers.storage.azure.com` on the cluster.

## Conditions of a StorageAccount

| Condition | Meaning |
|---|---|
| `AccountReady` | The `Ready` condition of the ASO `StorageAccount`, with its reason and message. An Azure error shows here, for example `LinkedAuthorizationFailed` when ASO cannot join a subnet |
| `BlobServiceReady` | The `Ready` condition of the ASO blob service. It is `False` with reason `AccountNotReady` while `AccountReady` is not `True` |
| `Ready` | `True` with reason `Ready` when both conditions are `True`. Else the status, the reason and the message of `AccountReady` when it is not `True`, then of `BlobServiceReady`. `False` with reason `BlobContainersExist` while the delete waits for a `BlobContainer`: see [Deletion policy](#deletion-policy) |

Other reasons: `Reconciling` while ASO has not reconciled the current spec, and `ApplyFailed` when the operator cannot write an ASO object, for example because an ASO object with the same name exists and the `StorageAccount` does not control it. When ASO gives a reason that is not a valid condition reason, the operator puts the ASO reason in the message. The reason is then `Succeeded` when the condition is `True`, else `AccountNotReady` or `BlobServiceNotReady`.

`status.resourceId` and `status.blobEndpoint` come from the status of the ASO `StorageAccount`. ASO writes them when it reads the storage account from Azure.

## Settings that do not change

When the ASO `StorageAccount` exists, the operator keeps its Azure name, owner and location. It also keeps the SKU when `spec.redundancy` is empty. So a change of `DISBLOB_DEFAULT_REDUNDANCY`, `DISBLOB_LOCATION`, `DISBLOB_RESOURCE_GROUP`, `DISBLOB_ENV` or `DISBLOB_AZURE_SUBSCRIPTION_ID` applies only to new storage accounts. When `spec.redundancy` is set, the operator always sends it, because it cannot change.

When the ASO `StorageAccount` is missing but `status.azureName` is set, the operator creates the ASO `StorageAccount` again. If the configuration now gives another name, the operator does not create a second storage account. `AccountReady` is `False` with reason `ApplyFailed`. To continue, use the old configuration again, or delete the `StorageAccount` and declare it again to get a new storage account. With an empty `spec.redundancy`, the operator sends the current default SKU, because it has no record of the old SKU. If the default changed, ASO tries to change the SKU of the storage account in Azure.

A retained storage account is different. When a team deletes a `StorageAccount` with `deletionPolicy: Retain`, the ASO objects go, and the storage account stays in Azure. When the team declares it again, the operator has no record of the old settings:

- With an empty `spec.redundancy`, the operator sends the current default. If the default changed, ASO tries to change the SKU of the storage account in Azure. So declare a retained storage account again with the same `spec.redundancy` that it had.
- If `DISBLOB_LOCATION` changed, Azure refuses the new location, and `AccountReady` shows the error.
- If `DISBLOB_RESOURCE_GROUP` changed, the name is different. The operator creates a new, empty storage account, and the retained one stays as it is.

## Deletion policy

The operator writes `deletionPolicy` to the ASO `StorageAccount` as the reconcile policy of ASO: `detach-on-delete` for `Retain`, the default, and `manage` for `Delete`. ASO reads the policy when Kubernetes deletes the ASO object. The ASO blob service always has `detach-on-delete`.

Each `StorageAccount` has the finalizer `blob.dis.altinn.cloud/finalizer`. When you delete a `StorageAccount`, the operator first writes the policy of the current `deletionPolicy` to the ASO `StorageAccount`. When no `BlobContainer` refers to the `StorageAccount`, it then removes the finalizer. So ASO uses the current policy, also when you delete the `StorageAccount` right after a change of `deletionPolicy`. While a `BlobContainer` or another finalizer keeps a deleted `StorageAccount`, the operator also writes each later change of `deletionPolicy`. When the ASO `StorageAccount` is missing, or the `StorageAccount` does not control it, the operator writes no policy. While the operator does not run, a deleted `StorageAccount` stays in the cluster.

Flux and `kubectl delete` with no options use background propagation. Then Kubernetes deletes the ASO objects after the operator removes the finalizer. Two deletes do not wait for the finalizer, so they also do not wait for the `BlobContainer` resources: `kubectl delete --cascade=foreground` and the delete of the namespace. They delete the ASO objects at the same time, and ASO uses the policy that the ASO object has then. After a change of `deletionPolicy`, these deletes must wait for the reconcile. Wait until `Ready` is `True` and its `observedGeneration` is equal to `metadata.generation`.

### A StorageAccount with BlobContainer resources

The operator does not remove the finalizer while a `BlobContainer` in the namespace has the name of the `StorageAccount` in `spec.account.name`. The rule is the same for `Retain` and `Delete`. A `BlobContainer` with a deletion timestamp counts until it is gone.

While the delete waits, `Ready` is `False` with reason `BlobContainersExist`. The message names at most five of the `BlobContainer` resources, and gives the number of the others. `AccountReady` and `BlobServiceReady` do not change during this time. When the last `BlobContainer` is gone, the operator removes the finalizer and does not change the status again.

Kubernetes cannot cancel a delete. To complete it, delete the `BlobContainer` resources. The policies then decide what stays in Azure. To keep the storage account and the data, do these steps:

1. Set `deletionPolicy: Retain` on the `StorageAccount` and on each `BlobContainer`.
2. Wait until the changes reach ASO. The `observedGeneration` of `Ready` on the `StorageAccount`, and of `ContainerReady` on each `BlobContainer`, must be equal to `metadata.generation`. `ContainerReady` must be `True`. A `BlobContainer` with an empty `status.name` has no ASO container, so it does not need this wait.
3. Delete the `BlobContainer` resources, and wait until the `StorageAccount` is gone.
4. Declare all of them again with the same names and settings. The section "Settings that do not change" tells which settings are important. The operator then uses the storage account and the containers that exist in Azure.

These steps do not keep the data after a delete with `--cascade=foreground` or a delete of the namespace. ASO can start the delete in Azure immediately, and a later change to `Retain` does not stop it. The `StorageAccount` can still show `BlobContainersExist` at that time.

With `deletionPolicy: Delete` on the `StorageAccount`, Azure deletes the storage account with all its containers. This includes a container that stayed in Azure after the delete of a `BlobContainer` with `Retain`. No `BlobContainer` refers to that container, so it does not stop the delete.

## Limit of storage accounts

The operator keeps a `ResourceQuota` named `dis-blob` in every product namespace. A product namespace has a name that starts with `product-`. The quota sets the object count `count/storageaccounts.blob.dis.altinn.cloud` to `DISBLOB_MAX_ACCOUNTS_PER_NAMESPACE`. The API server then refuses a new `StorageAccount` above the limit. The operator sets back each change to the limits of the quota, and creates the quota again when it is deleted.

To change the limit, change `DISBLOB_MAX_ACCOUNTS_PER_NAMESPACE`. The operator starts again and writes the new limit to all quotas. When the new limit is lower than the number of `StorageAccount` resources in a namespace, these resources stay, and the API server permits their updates and deletes. It refuses new ones until the number is below the limit.

The operator does not change a `dis-blob` quota without the label `blob.dis.altinn.cloud/managed-by: dis-blob-operator`. It logs that it skipped the quota, and reads the quota again after 10 minutes. When the other quota is gone, the operator creates its own quota at the next read.

## Conditions of a BlobContainer

| Condition | Meaning |
|---|---|
| `ContainerReady` | The `Ready` condition of the ASO container, with its reason and message. The operator creates no ASO container, and sets `False`, when the `StorageAccount` of `spec.account.name` does not exist (`AccountNotFound`), has a deletion timestamp (`AccountDeleting`) or does not report `BlobServiceReady=True` (`AccountNotReady`), or when another object has the container name (`Conflict`). `ApplyFailed` means that the operator cannot write the ASO container, for example because an ASO container with the name of the `BlobContainer` exists and the `BlobContainer` does not control it. In that case `status.name`, `status.resourceId` and `status.uri` are empty, and the operator checks again each minute. When ASO gives a reason that is not a valid condition reason, the reason is `Succeeded` or `ContainerNotReady`, and the message has the ASO reason |
| `AccessReady` | `True` with reason `NoPrincipals` when the container has no principals. This version of the operator does not create role assignments. So a container with principals gets `False` with reason `RoleAssignmentsNotSupported` |
| `Ready` | `True` with reason `Ready` when both conditions are `True`. Else the status, the reason and the message of `ContainerReady` when it is not `True`, then of `AccessReady` |

`status.name` is the Azure container name: `spec.name`, or `metadata.name` when `spec.name` is empty. The operator makes `status.resourceId` and `status.uri` from `status.resourceId` and `status.blobEndpoint` of the `StorageAccount`.

## Container name

One Azure container must have only one ASO object. So when two `BlobContainer` resources in one namespace have the same `spec.account.name` and the same container name, only one of them gets the name:

1. An ASO container with the owner and the container name has the name. When a `BlobContainer` controls it, that `BlobContainer` keeps the name.
2. Else the oldest `BlobContainer` gets the name. The creation time decides, then `metadata.name`. An older `BlobContainer` keeps the name also when the operator cannot apply its ASO container, for example with `ApplyFailed`. Correct or delete it to give the name to the next one.

Each other `BlobContainer` gets `ContainerReady=False` with reason `Conflict`, no ASO container, and an empty `status.name`, `status.resourceId` and `status.uri`. The message names the object that has the name. The rule uses only data in the API server, so a restart of the operator does not change the result. A `BlobContainer` with a conflict checks the name again each minute. When the ASO container of the holder is gone, for example after the delete of its `BlobContainer`, the next `BlobContainer` gets the name.

## Deletion policy of a BlobContainer

The operator writes `deletionPolicy` to the ASO container as the reconcile policy of ASO: `detach-on-delete` for `Retain`, the default, and `manage` for `Delete`. A `BlobContainer` has no finalizer yet. When you delete a `BlobContainer`, Kubernetes deletes the ASO container, and ASO uses the policy that the ASO container has at that time. So after a change of `deletionPolicy`, wait until `ContainerReady` is `True` and its `observedGeneration` is equal to `metadata.generation`. Then delete the `BlobContainer`. Use `ContainerReady`, because `Ready` stays `False` for a container with principals in this version.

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

The operator makes the Azure name from the namespace, the `StorageAccount` name and `DISBLOB_ENV`. It removes all characters that are not lowercase letters or digits, keeps the first 14 characters, and adds 10 characters of a SHA-256 hash. The hash input is the three values and the resource ID of the resource group (`/subscriptions/<DISBLOB_AZURE_SUBSCRIPTION_ID>/resourceGroups/<DISBLOB_RESOURCE_GROUP>`) in lowercase. So two clusters with the same `DISBLOB_ENV` and different resource groups give different names. The same values always give the same name. A storage account that exists keeps its name. A cluster that moves to another resource group gets new names for new storage accounts.

## Development

```sh
make setup-local-env   # install tooling into bin/ (once per checkout)
make run-checks-ci-cache   # fmt, generate, manifests, test, lint
```

Unit and envtest suites run with `make test-cache`. See `AGENTS.md` for the required verification steps.
