- Feature Name: self_service_blob_storage
- Title: Self-service blob storage
- Start Date: 2026-12-08
- RFC PR: [altinn/altinn-platform#4574](https://github.com/Altinn/altinn-platform/pull/4574)
- Github Issue: [altinn/altinn-platform#2326](https://github.com/Altinn/altinn-platform/issues/2326)
- Product/Category: Container Runtime
- State: **REVIEW** (possible states are: **REVIEW**, **ACCEPTED** and **REJECTED**)

# Summary
[summary]: #summary

This RFC adds a new operator with the working name `dis-blob-operator`. It gives app teams self-service Azure Blob Storage.

A team declares a `StorageAccount` and one or more `BlobContainer` resources in its product namespace. The operator creates them in Azure through Azure Service Operator (ASO), with the security settings of the platform. It grants the team's DIS application identities a role on each container. The app authenticates with Entra ID, so there is no account key to store or rotate.

The first version is for apps that run in a DIS cluster. Queues, file shares and tables in a storage account are not in scope.

# Motivation
[motivation]: #motivation

Several products keep files in Azure Blob Storage. Today a team needs Terraform code that it writes by hand:

- Every new storage account, and every new container, needs a pull request to an infrastructure repository.
- Each product has its own mix of settings for redundancy, retention and network.
- The firewall of each storage account is a list of subnets that a person maintains. One list has 18 subnets.
- Most apps read an account key from a key vault. An account key gives full access to all data in the storage account, and it does not expire.
- A person configures the backup for each storage account separately.
- A team gets no status in the cluster. It reads pipeline logs.

We want the same model as for databases, key vaults, caches and queues. The team declares a resource together with its app. The operator applies safe defaults. The team reads the status and the connection values from the cluster.

# Guide-level explanation
[guide-level-explanation]: #guide-level-explanation

The feature uses these concepts:

| Concept | Meaning |
|---|---|
| Storage account | The Azure resource that holds blob containers. It sets the redundancy and the firewall. It is also the unit of cost. |
| Blob container | A named group of blobs in a storage account. A blob is a file. The team grants access per container. |
| User delegation key | A key that Azure gives to an identity for a limited time. The app uses it to sign a link to a container or to a blob. |

## A container for two apps

A team declares a storage account and a container in its product namespace. One app writes blobs, and one app reads them:

```yaml
apiVersion: blob.dis.altinn.cloud/v1alpha1
kind: StorageAccount
metadata:
  name: documents
  namespace: product-team-a
spec:
  redundancy: ZRS
---
apiVersion: blob.dis.altinn.cloud/v1alpha1
kind: BlobContainer
metadata:
  name: invoices
  namespace: product-team-a
spec:
  account:
    name: documents
  access:
    principals:
      - role: writer
        identityRef:
          name: app-one
      - role: reader
        identityRef:
          name: app-two
```

Then the operator does these steps:

1. It creates a storage account with a generated name. The team does not select the Azure name. See Naming.
2. It applies the platform settings: no account keys, no anonymous access, the firewall, blob versions and soft delete.
3. It creates the container `invoices` in that storage account.
4. It grants `app-one` the writer role on the container. It grants `app-two` the role Storage Blob Data Reader. See Roles.
5. It writes the status and the `Ready` condition on both resources.
6. It writes one ConfigMap per identity, for example `app-one-dis-blob`. The ConfigMap has one key per container.

The app reads the URI of the container from the ConfigMap. It connects with its workload identity:

```yaml
env:
  - name: BlobStorage__ContainerUri
    valueFrom:
      configMapKeyRef:
        name: app-one-dis-blob
        key: invoices
```

## An app that signs links to blobs

Some apps give another system a link to one blob that is valid for a short time. Such a link is a shared access signature (SAS). Without an account key, the app signs the link with a user delegation key. The team permits this for a principal:

```yaml
  access:
    principals:
      - role: writer
        userDelegationKey: true
        identityRef:
          name: app-one
```

A signed link has these limits:

- The link gives no more access than the app has on the blob.
- Azure limits the lifetime of a user delegation key to seven days.
- The firewall also applies to a request with a link. The link works for another app in the cluster. It does not work for a browser on the internet.

## Many storage accounts for one app

Some apps keep the data of each data owner in a separate storage account. A data owner is an organization that owns a part of the data in the app. Such a team declares one `StorageAccount` and one `BlobContainer` per data owner. Each container grants a role to the same identity. The team generates the declarations from its list of data owners.

The app gets the URIs of all its containers from the ConfigMap of its identity. For example, it mounts the ConfigMap as a volume and gets one file per container.

## An app that uses an account key today

The operator disables account keys on the storage account. An app that uses a connection string with an account key must change to its workload identity. In .NET, the change is one line:

```csharp
var container = new BlobContainerClient(new Uri(settings.ContainerUri), new DefaultAzureCredential());
```

An app that signs links with the account key must change to a user delegation key. The app can keep a connection string for the emulator in local development and in tests.

# Reference-level explanation
[reference-level-explanation]: #reference-level-explanation

## Scope

- In scope: blob containers in general-purpose v2 storage accounts of the Standard tier, for apps in a DIS cluster.
- Not in scope: queues in a storage account. [RFC 0018](https://github.com/Altinn/altinn-platform/blob/main/rfcs/0018-self-service-messaging.md) gives queues on Azure Service Bus (ASB).
- Not in scope: file shares, tables, Premium storage accounts, and storage accounts with a hierarchical namespace.
- Not in scope: storage accounts that only the platform uses, such as the accounts for logs and backups. Terraform continues to create them.
- Not in scope: apps outside the cluster, such as Azure Container Apps and Azure Functions. See Future possibilities.

## CRD contract

The API has two namespaced kinds in the group `blob.dis.altinn.cloud/v1alpha1`. The custom resource definition (CRD) validates fields with Common Expression Language (CEL) rules. The operator reports other errors as conditions. There is no admission webhook.

The spec of `StorageAccount` has these fields:

- `redundancy` (optional): `LRS` (locally redundant storage), `ZRS` (zone-redundant storage), `GRS` (geo-redundant storage) or `GZRS` (geo-zone-redundant storage). The default comes from the operator configuration. It is immutable in the first version, because Azure cannot change every redundancy in place.
- `tags` (optional): tags that the operator adds to the platform tags. A platform tag wins over a team tag with the same key.
- `deletionPolicy` (optional): `Retain` or `Delete`. The default is `Retain`.

The status of `StorageAccount` has `azureName`, `resourceId`, `blobEndpoint`, `conditions[]` (`Ready`, `AccountReady`, `BlobServiceReady`) and `observedGeneration`. `Ready` is `True` when the other conditions are `True`.

The spec of `BlobContainer` has these fields:

- `account.name` (required): a `StorageAccount` in the same namespace. It is immutable.
- `name` (optional): the Azure container name. The default is `metadata.name`. It is immutable.
- `access.principals[]` (optional): the principals that get a role on the container. See Roles.
- `deletionPolicy` (optional): `Retain` or `Delete`. The default is `Retain`.

The status of `BlobContainer` has `name`, `resourceId`, `uri`, `conditions[]` (`Ready`, `ContainerReady`, `AccessReady`) and `observedGeneration`. `Ready` is `True` when the other conditions are `True`.

We keep the spec small, because we can add fields later. The [Kubernetes deprecation policy](https://kubernetes.io/docs/reference/deprecation-policy/) does not let us remove a field without a new API version.

## Platform settings of a storage account

The team cannot change these settings in the first version:

| Setting | Value | Note |
|---|---|---|
| Kind and tier | General-purpose v2, Standard | |
| `allowSharedKeyAccess` | `false` | Azure refuses an account key and a SAS that an account key signs. A SAS that a user delegation key signs continues to work |
| `allowBlobPublicAccess` | `false` | No anonymous read |
| `defaultToOAuthAuthentication` | `true` | The Azure portal uses Entra ID by default, not an account key |
| `allowCrossTenantReplication` | `false` | No object replication with a storage account in another Entra tenant. Azure uses `false` as the default for new storage accounts. The platform sets it explicitly |
| Transport | HTTPS only, Transport Layer Security (TLS) 1.2 as the minimum | |
| Firewall | Default action Deny. One virtual network rule for each cluster subnet and for the subnet of the virtual private network (VPN) exit node | See Network |
| `networkAcls.bypass` | `None` | No exception for trusted Azure services, as for `Vault` |
| Blob versions | On | Each overwrite keeps the old version of the blob |
| Soft delete | 30 days for blobs and for containers | |
| Tags | Platform tags per [RFC 0007](https://github.com/Altinn/altinn-platform/blob/main/rfcs/0007-finops-resource-tags.md) and `spec.tags` | The operator uses `dis-common/platformtags`. A platform tag wins |
| Location and resource group | From the operator configuration | The DIS resource group of the cluster |

The platform does not set `allowedCopyScope`. It is a preview setting. With `AAD`, Azure permits a copy only from a storage account in the same Entra tenant.

## Roles

Each principal has a `role` and exactly one source, as in the `Queue` API of [RFC 0018](https://github.com/Altinn/altinn-platform/blob/main/rfcs/0018-self-service-messaging.md):

- `identityRef{name, namespace}`: an `ApplicationIdentity`. `namespace` is optional. Its default is the namespace of the `BlobContainer`. The operator resolves the reference with `dis-common/identityref`.
- `group{name, principalId}`: an Entra group, for example for developers who connect through the VPN.
- `servicePrincipal{name, principalId}`: any other principal.

If an identity is missing or not ready, the operator sets `AccessReady=False` with reason `IdentityNotReady` and tries again later. The role assignments that exist stay until every identity is ready.

| API value | Azure role | Scope |
|---|---|---|
| `role: reader` | Storage Blob Data Reader | The container |
| `role: writer` | A custom role: Storage Blob Data Contributor without `containers/delete` | The container |
| `userDelegationKey: true` | Storage Blob Delegator | The storage account |

The writer role permits the read, the write and the delete of blobs. It does not permit the delete of the container. Storage Blob Data Contributor permits that delete. After such a delete, ASO creates an empty container with the same name, and Azure cannot restore the deleted container while that container exists. The first version has no backup. So soft delete is the only way to restore a deleted container. There is no owner role in the API.

Azure accepts the request for a user delegation key only with a role on the storage account or on a higher scope. So the operator grants Storage Blob Delegator on the storage account. That role gives no access to data. A signed link gives the permissions that the link and the app have in common. The `StorageAccount` owns one Storage Blob Delegator role assignment per principal. The operator calculates the list of principals from all `BlobContainer` resources of the storage account. So two containers that ask for a user delegation key for one identity do not create two role assignments.

The operator creates one ASO `RoleAssignment` per principal, Azure role and scope. The Azure name is a name-based universally unique identifier (UUID version 5). Its input is the product namespace, the name of the owner resource, the scope, the principal ID and the Azure role ID. When no principal in the spec needs a `RoleAssignment`, the operator deletes it, and ASO removes the role assignment in Azure.

A team can grant a role to an identity from another product namespace. The team that owns the container decides who can use it. RFC 0018 gives the reasons for this exception to the same-namespace rule.

## Naming

Azure permits only lowercase letters and numbers in a storage account name, with 3 to 24 characters. The name must be unique in all of Azure. So the operator generates the name. It uses the namespace, the resource name and the environment, without the characters that Azure does not permit. It adds a hash of these three values and of the resource group ID. The name stays the same in each reconciliation. `dis-vault-operator` uses a similar method for key vaults, without the resource group ID. The team reads the name from `status.azureName`.

A container name has 3 to 63 characters: lowercase letters, numbers and hyphens. It starts and ends with a letter or a number, and it has no consecutive hyphens. The CRD validates this rule on `spec.name`. When `spec.name` is empty, it validates the rule on `metadata.name`. Two `BlobContainer` resources cannot use the same container name in one storage account. The oldest one keeps the name. Each of the others gets `ContainerReady=False` with reason `Conflict`, and it gets no ASO resources.

## ASO resources

The operator uses the storage kinds in the ASO group `storage.azure.com`, version `v20250601`. It uses `RoleAssignment` in the group `authorization.azure.com`, version `v1api20220401`.

| DIS resource | ASO resources |
|---|---|
| `StorageAccount` | One `StorageAccount`. One `StorageAccountsBlobService`, which sets blob versions and soft delete. One `RoleAssignment` per principal that has `userDelegationKey`, with the storage account as scope |
| `BlobContainer` | One `StorageAccountsBlobServicesContainer`. One `RoleAssignment` per principal, with the container as scope |

The operator creates the ASO resources in the product namespace with a controller owner reference.

## Connection details

The operator maintains one ConfigMap per `ApplicationIdentity` that has a role on a container in its own namespace:

- The name is `<identityRef>-dis-blob`. The operator adds a hash when the name has more than 63 characters, as `dis-vault-operator` does. A team can calculate the name before it deploys.
- The ConfigMap has one key per `BlobContainer` that grants a role to the identity. The key is `metadata.name` of the `BlobContainer`.
- The value is the URI of the container, `https://<account>.blob.core.windows.net/<container>`.
- The labels are `blob.dis.altinn.cloud/principal` and `blob.dis.altinn.cloud/component=connection`.

A pod cannot read a ConfigMap in another namespace. So an identity from another namespace gets no ConfigMap. The team that owns the container gives `status.uri` to the other team.

There is no Secret. The app authenticates with its workload identity.

## Reconciliation flow

```mermaid
sequenceDiagram
participant dev as App Team
participant kapi as Kubernetes API
participant blobop as dis-blob-operator
participant aso as Azure Service Operator
participant az as Azure

dev->>kapi: Create StorageAccount and BlobContainer
kapi->>blobop: Reconcile StorageAccount
blobop->>kapi: Create or update ASO StorageAccount, StorageAccountsBlobService
kapi->>aso: Reconcile ASO resources
aso->>az: Create storage account, set versions and soft delete
aso->>kapi: Write ASO status
blobop->>kapi: Read ASO status, write StorageAccount status
kapi->>blobop: Reconcile BlobContainer
blobop->>kapi: Read StorageAccount status, read ApplicationIdentity status
blobop->>kapi: Create or update StorageAccountsBlobServicesContainer, RoleAssignments
kapi->>aso: Reconcile ASO resources
aso->>az: Create container, role assignments
aso->>kapi: Write ASO status
blobop->>kapi: Read ASO status, write BlobContainer status and ConfigMaps
```

The operator watches `StorageAccount`, `BlobContainer` and `ApplicationIdentity` resources in the whole cluster. A `BlobContainer` waits for its storage account with `ContainerReady=False` and reason `AccountNotReady`. When an identity changes, the operator again reconciles each `BlobContainer` that refers to it. When the principals with `userDelegationKey` change, the operator again reconciles the `StorageAccount`. In each reconciliation, the operator applies the full ASO spec again, with one exception. For an ASO `StorageAccount` that exists, it keeps the Azure name, the resource group and the location. It also keeps the redundancy when `spec.redundancy` is empty. So a change of these values in the operator configuration applies only to new storage accounts. The operator never creates a second storage account for one `StorageAccount`.

## Network

The firewall refuses all networks by default. It permits the cluster subnets and the subnet of the VPN exit node, which the operator gets as configuration. This is the model of `Vault` in [RFC 0009](https://github.com/Altinn/altinn-platform/blob/main/rfcs/0009-self-service-key-vault.md). A virtual network rule needs the `Microsoft.Storage` service endpoint on each subnet. The public endpoint of the storage account stays enabled, because a virtual network rule uses it. The `Microsoft.Storage` service endpoint connects only to storage accounts in the region of the subnet. So each permitted subnet must be in the region `DISBLOB_LOCATION`. A subnet in another region needs the `Microsoft.Storage.Global` service endpoint.

The first version has no network field in the API. A client outside the permitted subnets cannot read or write, also with a valid token or a signed link. Developers connect through the VPN, as they do for databases and key vaults.

## Data protection

Blob versions and soft delete protect against an incorrect overwrite or delete of a blob or a container. The redundancy protects against the loss of a zone or a region. `Retain` protects against the delete of a declaration. The first version has no backup to a second location. See Unresolved questions.

## Deletion

The default of `deletionPolicy` is `Retain` on both kinds. With `Retain`, the operator sets `serviceoperator.azure.com/reconcile-policy: detach-on-delete` on the ASO `StorageAccount` or `StorageAccountsBlobServicesContainer`. So the Azure resource and its data stay when the team deletes the declaration. This is the rule of [RFC 0013](https://github.com/Altinn/altinn-platform/blob/main/rfcs/0013-multitenant-dis-databases.md). The operator always sets `detach-on-delete` on the ASO `StorageAccountsBlobService`. ASO cannot delete this kind in Azure. Without the annotation, the ASO resource stays in the `Deleting` state.

ASO reads the policy when Kubernetes deletes the ASO resource. So the operator has a finalizer on the `StorageAccount`. Before the delete continues, the operator writes the policy of the current `deletionPolicy` to the ASO `StorageAccount`. A delete with foreground propagation and the delete of the namespace do not wait for the finalizer.

With both policies, the delete of a `BlobContainer` also deletes its `RoleAssignment` resources. ASO then removes the role assignments in Azure. A retained container keeps its blobs, but no app has access to it.

A team can use a retained resource again when it declares it with the same name in the same namespace. The generated Azure name is then the same, and ASO manages the resource that exists. The immutable settings must be the same, for example the redundancy. The operator has no record of a retained storage account, so the team sets `spec.redundancy` to the redundancy that the storage account has. To remove a retained resource, the team declares it again with `deletionPolicy: Delete`. When the resource is `Ready`, the team deletes it. With `Delete` on a `StorageAccount`, ASO deletes the storage account in Azure, with all its data. The operator does not delete a `StorageAccount` while a `BlobContainer` refers to it. With `Delete` on a `BlobContainer`, Azure keeps the container for the 30 days of soft delete. Azure cannot restore it while a container with the same name exists.

## Limits

The operator maintains a `ResourceQuota` named `dis-blob` in every product namespace. The quota uses an [object count](https://kubernetes.io/docs/concepts/policy/resource-quotas/#quota-on-object-count) for `StorageAccount`, as RFC 0018 does for `Queue`. The limit is one value per cluster, from configuration.

## Operator's configuration

The operator reads environment variables with the prefix `DISBLOB_`. It validates them at start-up, as `dis-vault-operator` does:

| Variable | Meaning |
|---|---|
| `DISBLOB_AZURE_SUBSCRIPTION_ID` | Subscription of the storage accounts |
| `DISBLOB_AZURE_TENANT_ID` | Entra tenant |
| `DISBLOB_RESOURCE_GROUP` | Resource group of the storage accounts |
| `DISBLOB_LOCATION` | Azure region |
| `DISBLOB_ENV` | Environment ID. It is part of the generated name |
| `DISBLOB_AKS_SUBNET_IDS` | Cluster subnets for the firewall |
| `DISBLOB_VPN_EXIT_NODE_SUBNET_ID` | Subnet of the VPN exit node for the firewall |
| `DISBLOB_WRITER_ROLE_DEFINITION_ID` | Role definition ID of the custom writer role |
| `DISBLOB_BASE_TAGS` | Platform tags |
| `DISBLOB_DEFAULT_REDUNDANCY` | Default of `spec.redundancy` |
| `DISBLOB_MAX_ACCOUNTS_PER_NAMESPACE` | Quota per product namespace |

## Infrastructure changes

| Part | Change |
|---|---|
| Terraform modules for ASO | Add `storage.azure.com/*` to the CRD pattern of ASO. Add the read, write and delete actions for storage accounts and containers to the custom role of the ASO identity. Add the read and write actions for blob services to that role. Give the ASO identity `Microsoft.Network/virtualNetworks/subnets/joinViaServiceEndpoint/action` on the permitted subnets ([dis-way/terraform-azurerm-dis-modules#182](https://github.com/dis-way/terraform-azurerm-dis-modules/pull/182)). Add the custom writer role ([dis-way/terraform-azurerm-dis-modules#187](https://github.com/dis-way/terraform-azurerm-dis-modules/pull/187)). The ASO identity can assign it, Storage Blob Data Reader and Storage Blob Delegator, but not Storage Blob Data Contributor |
| GitOps manifests of the platform | Add `storage.azure.com` and the service account of the operator to the admission policy `aso-product-writes` ([dis-way/gitops-manifests#2684](https://github.com/dis-way/gitops-manifests/pull/2684)). The policy and the CRD pattern must change together. Add a platform-system package for the operator, per [RFC 0012](https://github.com/Altinn/altinn-platform/blob/main/rfcs/0012-platform-system-flux-syncroot.md) ([dis-way/gitops-manifests#2688](https://github.com/dis-way/gitops-manifests/pull/2688)). The package reads the `DISBLOB_*` values from the Key Vault of the platform |
| Terraform code of the clusters | Use a version of the ASO module with the changes above. Give it the subnet of the VPN exit node, so that the ASO identity can permit that subnet in a firewall. Give the ID of the custom writer role to the operator. The cluster subnets and the subnet of the VPN exit node already have the `Microsoft.Storage` service endpoint |
| Terraform code of the operator | The Flux configuration of the operator ([dis-way/terraform-azurerm-dis-modules#183](https://github.com/dis-way/terraform-azurerm-dis-modules/pull/183)). The code writes the `DISBLOB_*` values to the Key Vault of the platform |

The ASO identity has the `Role Based Access Control Administrator` role on the DIS resource group. An attribute-based access control (ABAC) condition on that role lists the role IDs that the identity can assign. Azure refuses every role that is not on the list.

## Isolation between products

The ABAC condition does not limit the scope or the principal. So the ASO identity can grant a role on each storage account in the DIS resource group. These rules isolate the storage accounts of two products:

- The admission policy `aso-product-writes` permits only the DIS operators to write ASO resources in a product namespace. A team cannot declare a `RoleAssignment` itself.
- The operator accepts in `account.name` only a `StorageAccount` in the same namespace.
- Do not put other storage accounts in the DIS resource group.

# Drawbacks
[drawbacks]: #drawbacks

- The platform must operate and update one more operator.
- An app that uses an account key must change its code.
- Only the cluster and the VPN can connect to a storage account. A product that gives blobs to browsers or to apps outside the cluster cannot use the first version.
- `Retain` keeps storage accounts in Azure that no declaration manages. They cost money until someone removes them.
- `deletionPolicy` is mutable. Two changes in a product repository can delete a storage account with all its data. The first sets `Delete`, and the second removes the declaration. There is no backup.
- Blob versions use more storage, because no rule deletes the old versions in the first version.
- Azure permits 250 storage accounts per region in a subscription, and 1000 on request. A product with many storage accounts uses a large part of that limit.
- Azure permits 5000 role assignments per subscription, and this limit is fixed. Each principal on each container uses one. The other DIS operators use the same subscription.
- The custom writer role is a copy of Storage Blob Data Contributor without one action. When Microsoft changes the built-in role, the platform must change the custom role too.

# Rationale and alternatives
[rationale-and-alternatives]: #rationale-and-alternatives

1. **Keep Terraform code for each product.** We rejected this. It keeps the pull requests to infrastructure repositories, the different settings and the account keys.
2. **Give teams the ASO `storage.azure.com` kinds.** We rejected this. The ASO API becomes the contract with the teams. Each team must set every security setting itself, and Azure permits account keys unless a setting disables them.
3. **One operator for all services of a storage account: blobs, queues, file shares and tables.** We rejected this for the first version. Queues are in RFC 0018. This RFC is for apps in a DIS cluster that use blobs. We can add file shares and tables later as new kinds.
4. **Only a `BlobContainer` kind, with one storage account per product namespace that the platform creates.** The API is smaller. We rejected this, because the storage account sets the redundancy, the firewall and the cost. Some products also need many storage accounts.
5. **Only a `StorageAccount` kind, with a list of containers in its spec.** We rejected this. When a team removes one entry from the list, the operator deletes a container. The status of each container and its principals becomes one long list. Two kinds follow `DatabaseServer` and `Database` in RFC 0013.
6. **An object store in the cluster.** We rejected this. The apps use the Azure Blob Storage client libraries, and the platform must then operate a stateful store.
7. **A delete lock on each storage account in prod.** It stops the delete of a storage account with `deletionPolicy: Delete`. We rejected this. A delete lock also stops the delete of role assignments on the storage account and its containers. So ASO cannot remove access when a team removes a principal.

If we do not do this, each product keeps its own Terraform code and its account keys. A product that needs blob storage cannot move to DIS without platform work for each environment.

# Prior art
[prior-art]: #prior-art

- [RFC 0009 - self_service_key_vault](https://github.com/Altinn/altinn-platform/blob/main/rfcs/0009-self-service-key-vault.md): the firewall with subnet rules, generated Azure names, role assignments owned by the resource, no exception for trusted Azure services.
- [RFC 0013 - multitenant_dis_databases](https://github.com/Altinn/altinn-platform/blob/main/rfcs/0013-multitenant-dis-databases.md): two kinds in one group, `Retain` by default.
- [RFC 0018 - self_service_messaging](https://github.com/Altinn/altinn-platform/blob/main/rfcs/0018-self-service-messaging.md): the list of principals, the reference to an identity in another namespace, the quota, `detach-on-delete`.
- The Kubernetes [Container Object Storage Interface](https://container-object-storage-interface.sigs.k8s.io/): kinds for a bucket claim and for access to a bucket. It needs a driver for Azure that the platform must operate. This design uses ASO and `ApplicationIdentity`, as the other DIS operators do.

# Unresolved questions
[unresolved-questions]: #unresolved-questions

- **The name.** `dis-blob-operator`, `blob.dis.altinn.cloud`, `StorageAccount` and `BlobContainer` are working names. `dis-storage` is not possible, because Altinn Storage is a product. `storage.dis.altinn.cloud` is the group of `dis-pgsql-operator`. If the operator later gets queues or file shares, `dis-storageaccount-operator` is a better name. The kind `StorageAccount` has the same name as the ASO kind, as `Vault` has today.
- **Backup.** The first version has versions and soft delete only. Azure Backup for blobs has two tiers:
  - Operational backup keeps the data in the storage account and adds a restore to a point in time. It adds a delete lock to the storage account. RFC 0018 states that ASO cannot delete resources under a delete lock. The lock also stops the delete of role assignments, so ASO cannot remove access.
  - Vaulted backup copies the data to a Backup vault. It needs a path through the firewall.
  - A new backup policy always includes vaulted backup. Both tiers need the role Storage Account Backup Contributor for the Backup vault on the storage account. The ABAC condition must then permit that role.
- **The default redundancy** for each environment.
- **Old versions.** A rule that deletes old versions after a number of days: a platform value, a field, or no rule.
- **Storage accounts that exist.** The operator creates new storage accounts only. An import needs an explicit Azure name and a resource group in the API.
- **The quota.** The limit of `StorageAccount` resources per product namespace. A product with one storage account per data owner needs a high limit.
- **Retained storage accounts.** Who removes them, and when.

# Future possibilities
[future-possibilities]: #future-possibilities

- **Apps outside the cluster.** An Azure Container App or an Azure Function can get a role through `servicePrincipal` today. It also needs a firewall rule for its subnet. The platform can add a list of extra subnets to the operator configuration, or a network field with limits to the API.
- A private endpoint for a storage account.
- IP rules, or a content delivery network, for a product that gives blobs to browsers.
- Premium storage accounts for block blobs, and storage accounts with a hierarchical namespace.
- Rules that move old blobs to a cooler tier.
- Persistent volumes. A pod can mount a blob container or a file share as a volume through a storage class. This RFC gives access through the Azure API only.
- File shares and tables, as new kinds. Queues stay in RFC 0018.
- An inventory in dis-console of the storage accounts that no declaration manages.
