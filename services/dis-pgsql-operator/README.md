# dis-pgsql-operator

## Description

`dis-pgsql-operator` provides self-service PostgreSQL provisioning for app teams.
It reconciles DIS storage APIs into Azure PostgreSQL Flexible Server resources
through Azure Service Operator (ASO), and provisions app/owner access inside
PostgreSQL with Kubernetes Jobs.

## API Model

The operator exposes two storage APIs:

- `DatabaseServer` provisions and configures an Azure PostgreSQL Flexible Server.
- `Database` provisions a PostgreSQL database on a same-namespace
  `DatabaseServer`.

`Database.spec.server.name` selects the `DatabaseServer`. `Database.spec.name`
is the PostgreSQL database name and maps directly to the ASO
`FlexibleServersDatabase.spec.azureName` field.

Dedicated and multitenant layouts use the same APIs:

- Dedicated: one `Database` per `DatabaseServer`.
- Multitenant: many `Database` resources on one shared `DatabaseServer`.

## Long-term Backup

The operator can keep a long-term backup of a `prod` server in an Azure Backup
vault. Terraform creates the vault, the backup policy and the roles of the
vault identity. A cluster gets a vault only when it needs one. The operator
creates one backup instance for each `DatabaseServer` that has the backup on,
after Azure has created the server.

`spec.longTermBackupEnabled` on a `DatabaseServer` sets the backup on or off.

| Value | `prod` (or `production`) server | Other server types |
|-------|---------------------------------|--------------------|
| empty | on | off |
| `true` | on | Not supported. The server gets no backup, and the status shows this. |
| `false` | off | off |

| Setting | Flag | Required | Description |
|---------|------|----------|-------------|
| `DISPG_BACKUP_POLICY_ID` | `--backup-policy-id` | No | ARM ID of the backup policy. The vault is the parent of the policy. |

- If the setting is empty, the operator creates no backup instance. If a person
  removes the setting, a backup that exists does not stop. The operator does
  not report that backup.
- If the value is not the ARM ID of a backup policy, the operator stops at start.
- If the setting has a value, ASO must have the CRD
  `backupvaultsbackupinstances.dataprotection.azure.com`
  (`dataprotection.azure.com/*` in the ASO CRD pattern). If the cluster does
  not have the CRD, the operator stops at start.

The backup instance is an ASO `BackupVaultsBackupInstance`. Its name is the
Azure name of the server (`status.serverName`). The condition
`LongTermBackupReady` on the `DatabaseServer` shows its state. It is `True`
only when Azure reports the state `ProtectionConfigured`. This condition does
not change `Ready`, and the backup does not wait for `Ready`.

These reasons show that the operator manages no long-term backup for a server:

| Reason | Meaning |
|--------|---------|
| `NoBackupVault` | The backup is on, but the operator has no backup policy on this cluster. |
| `ServerTypeNotSupported` | The field is `true` on a server that is not a `prod` server. |
| `Disabled` | The backup is off, but the server still has a backup instance. The message shows the state in Azure. |

If the backup is off and the server has no backup instance, the
`DatabaseServer` does not have the condition.

A delete of a `DatabaseServer` removes the `BackupVaultsBackupInstance` object
from the cluster, and the backup continues in Azure. If you create the
`DatabaseServer` again on a [retained server](#retained-servers) with the
backup off, the operator does not create that object again. The
`DatabaseServer` then does not have the condition, and Azure continues to make
copies. The platform team must stop that backup in Azure.

A backup instance cannot move to another vault. If the setting changes to a
policy in another vault, ASO rejects the change for each server that has a
backup instance and the backup on, and `LongTermBackupReady` shows the error.
For a server with the backup off, the operator sends no change, so there is no
error. If you set the backup on again for that server, ASO rejects the change,
and the backup instance keeps the reconcile policy `skip`.

The operator never deletes a backup instance, and it has no way to stop a
backup. When you delete a `DatabaseServer`, the backup instance and its copies
stay in the vault.

To stop the backup of a server on a cluster with the setting
`DISPG_BACKUP_POLICY_ID`:

1. Set `longTermBackupEnabled: false`. The operator sets the ASO reconcile
   policy `skip` on the backup instance. ASO then sends no change of the backup
   instance to Azure. Azure continues to make copies.
2. Wait until the reason of `LongTermBackupReady` is `Disabled`. The message
   then names the backup instance and its state in Azure.
3. The platform team makes sure that `observedGeneration` of the condition is
   equal to `metadata.generation`. If it is not, the condition is older than
   the last change of the `DatabaseServer`.
4. The platform team selects **Stop Protection** on the backup instance in the
   Azure portal. To keep the copies, select one of the two options that retain
   the data.

A change of `serverType` from `prod` to another type has the same result as
step 1. The reason is then `ServerTypeNotSupported` if the field is `true`.

ASO reads the state in Azure about one time each hour, so the condition can
show an old state after a change in the Azure portal. The operator does not
remove the ASO object of a stopped backup, and the condition stays. If the
platform team also deletes the backup instance in Azure, it must delete the
`BackupVaultsBackupInstance` object in the cluster too.

To start the backup again, set `longTermBackupEnabled: true` or remove the
field. The operator sets the reconcile policy `detach-on-delete` again. If the
platform team stopped the backup in Azure, it must also select **Resume
Backup** on the backup instance in the Azure portal.

## Deletion Policy

`spec.deletionPolicy` on a `DatabaseServer` tells the operator what to do with
the Azure server when you delete the `DatabaseServer`.

| Value | Result of a delete |
|-------|--------------------|
| `Retain` | The operator removes only the Kubernetes objects. The Azure server, its data, its private DNS zone and its network links stay in Azure. |
| `Delete` | The operator deletes the Azure server and all data on it. |

- If the field is empty, the policy is `Retain` for `serverType: prod` (or
  `production`) and `Delete` for all other server types.
  `status.deletionPolicy` shows the policy that the operator uses.
- To delete the Azure server of a server with `Retain`, do two steps. First
  set `deletionPolicy: Delete`. Then delete the `DatabaseServer`.
- A change of `serverType` also changes the policy, if `deletionPolicy` is
  empty.
- The delete uses the policy that the `DatabaseServer` has when the operator
  starts to handle the delete. This is a short time after the delete request
  while the operator runs. If the operator does not run, it is the moment at
  which the operator starts again. A change of `deletionPolicy` between the
  delete request and that moment changes the delete. A change after that
  moment does not.
- After a delete with `Retain`, the operator log gives the name and the
  resource ID of the Azure server. The event `AzureServerRetained` gives the
  same data, but Kubernetes writes no event when the namespace is deleted
  too. The platform team removes a retained server in Azure when it is no
  longer necessary.
- The operator keeps the ASO reconcile policy `detach-on-delete` on each ASO
  object of a server with `Retain`, and `manage` on each ASO object of a
  server with `Delete`. It also changes a value that a person set, or that
  comes from the namespace. The exception is `skip`: the operator does not
  change an ASO object on which a person set the reconcile policy `skip`.
  This does not apply to the backup instance. [Long-term
  Backup](#long-term-backup) tells which policy it has.
- A retained server keeps the access that it has at the delete. This includes
  the Azure role and the database access of a debug access principal, also
  when the removal of that principal was not complete.
- The policy does not protect against a delete in Azure itself.

### Retained servers

A delete with `Retain` writes a record of the Azure server to the ConfigMap
`dis-pgsql-retained-servers` in the namespace of the operator. The key of a
record is `<namespace>.<name>` of the `DatabaseServer`. The record has the
Azure name, the resource ID, the subnet, the SKU and the availability zones
of the server.

- The subnet in a record is not free. A new dedicated server does not get it.
- A new `DatabaseServer` with the namespace and the name of a record continues
  on the retained Azure server. It gets the Azure name, the subnet, the SKU
  and the zones of the record, and not the defaults of a new server. It gets
  the SKU only if its `serverType` accepts that SKU. Use the same `mode` as
  before. The operator removes the record when Azure reports the server
  again.
- The new `DatabaseServer` does not remove the access of a debug access
  principal of the `DatabaseServer` before it. If the new `DatabaseServer`
  does not list that principal, the Azure role of the principal stays, and
  the platform team must remove it in Azure.
- A delete with `Delete` removes the record of the server. If the delete comes
  before the `DatabaseServer` has the resource ID of the Azure server, the
  record stays. The platform team must then examine the server in Azure and
  remove the record.
- When the platform team removes a retained server in Azure, it must also
  remove the record from the ConfigMap. If the record stays, the subnet stays
  reserved, and a new `DatabaseServer` with that name gets the old values.
- A record must be valid JSON. If one record is not, the operator gives no
  subnet to a new dedicated server, and its log names the record.
- `status.skuName`, `status.availabilityZone` and
  `status.standbyAvailabilityZone` show the SKU and the zones that the
  operator set on the server.

## Connection ConfigMaps

Once a `Database` is fully ready (its Azure resources exist and access has been
provisioned), the operator publishes one **non-secret** ConfigMap per
`identityRef` access principal so consuming apps can read the connection
coordinates declaratively. Access principals declared as Entra `group`s or
`servicePrincipal`s do not get a ConfigMap (there is no `ApplicationIdentity`
to derive a consumer from).

The ConfigMap name is derivable before the database is deployed, from values
known at authoring time:

```
<database.metadata.name>-<identityRef.name>-dis-pgsql
```

The name is lowercased/sanitized to a valid DNS-1123 name. If it would exceed 63
characters it is truncated and given a deterministic hash suffix — in that case,
select the ConfigMap by labels rather than recomputing the name.

Data keys (CloudNativePG-style):

| key       | value                                                              |
|-----------|--------------------------------------------------------------------|
| `host`    | PostgreSQL server FQDN                                              |
| `port`    | `5432`                                                             |
| `dbname`  | database name                                                      |
| `user`    | the resolved managed-identity / Postgres role the app connects as  |
| `sslmode` | `require`                                                          |
| `uri`     | `postgresql://<user>@<host>:<port>/<dbname>?sslmode=require`        |

There is **no password / pgpass** key: authentication is Entra (Azure AD) token
based, so the ConfigMap holds no secrets.

Labels (the binding contract; a consumer or a kro resource graph can select on
these even when the name is hash-suffixed):

- `pgsql.dis.altinn.cloud/database`: the `Database` name
- `pgsql.dis.altinn.cloud/principal`: the `identityRef.name`
- `pgsql.dis.altinn.cloud/component`: `connection`

The ConfigMap is owned by the `Database`, so it is garbage-collected when the
`Database` is deleted, and removed when its principal is dropped from
`spec.access.principals`.

Apps can consume it directly with `envFrom`:

```yaml
envFrom:
  - configMapRef:
      name: <database>-<identityRef>-dis-pgsql
```

## Backup and Recovery

[Backup, high availability and recovery](docs/backup-and-recovery.md) tells you what a server gets when a failure occurs, and what your team must do.

## Getting Started

### Prerequisites
- go version v1.24.6+
- docker version 17.03+.
- kubectl version v1.11.3+.
- Access to a Kubernetes v1.11.3+ cluster.

### To Deploy on the cluster
**Build and push your image to the location specified by `IMG`:**

```sh
make docker-build docker-push IMG=<some-registry>/dis-pgsql-operator:tag
```

**NOTE:** This image ought to be published in the personal registry you specified.
And it is required to have access to pull the image from the working environment.
Make sure you have the proper permission to the registry if the above commands don’t work.

**Install the CRDs into the cluster:**

```sh
make install
```

**Deploy the Manager to the cluster with the image specified by `IMG`:**

```sh
make deploy IMG=<some-registry>/dis-pgsql-operator:tag
```

> **NOTE**: If you encounter RBAC errors, you may need to grant yourself cluster-admin
privileges or be logged in as admin.

**Create instances of your solution**
You can apply the samples from `config/samples`:

```sh
kubectl apply -k config/samples/
```

The samples include both a dedicated layout and a multitenant layout.

### To Uninstall
**Delete the instances (CRs) from the cluster:**

```sh
kubectl delete -k config/samples/
```

**Delete the APIs(CRDs) from the cluster:**

```sh
make uninstall
```

**UnDeploy the controller from the cluster:**

```sh
make undeploy
```

## Project Distribution

Following the options to release and provide this solution to the users.

### By providing a bundle with all YAML files

1. Build the installer for the image built and published in the registry:

```sh
make build-installer IMG=<some-registry>/dis-pgsql-operator:tag
```

**NOTE:** The makefile target mentioned above generates an 'install.yaml'
file in the dist directory. This file contains all the resources built
with Kustomize, which are necessary to install this project without its
dependencies.

2. Using the installer

Users can just run 'kubectl apply -f <URL for YAML BUNDLE>' to install
the project, i.e.:

```sh
kubectl apply -f https://raw.githubusercontent.com/<org>/dis-pgsql-operator/<tag or branch>/dist/install.yaml
```

### By providing a Helm Chart

1. Build the chart using the optional helm plugin

```sh
kubebuilder edit --plugins=helm/v2-alpha
```

2. See that a chart was generated under 'dist/chart', and users
can obtain this solution from there.

**NOTE:** If you change the project, you need to update the Helm Chart
using the same command above to sync the latest changes. Furthermore,
if you create webhooks, you need to use the above command with
the '--force' flag and manually ensure that any custom configuration
previously added to 'dist/chart/values.yaml' or 'dist/chart/manager/manager.yaml'
is manually re-applied afterwards.

## Contributing

**NOTE:** Run `make help` for more information on all potential `make` targets

More information can be found via the [Kubebuilder Documentation](https://book.kubebuilder.io/introduction.html)

## License

Copyright 2025.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
