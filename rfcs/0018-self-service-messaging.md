- Feature Name: self_service_messaging
- Title: Self-service messaging
- Start Date: 2026-10-07
- RFC PR: [altinn/altinn-platform#4197](https://github.com/Altinn/altinn-platform/pull/4197)
- Github Issue: [altinn/altinn-platform#2545](https://github.com/Altinn/altinn-platform/issues/2545)
- Product/Category: Container Runtime
- State: **ACCEPTED** (possible states are: **REVIEW**, **ACCEPTED** and **REJECTED**)

# Summary
[summary]: #summary

This RFC adds a new operator: `dis-messaging-operator`. It gives app teams self-service queues on Azure Service Bus (ASB).

The platform operates one ASB namespace per cluster. Terraform creates it. A team declares `Queue` resources in its product namespace. The operator creates the queues in the shared ASB namespace. It grants the team's DIS application identities the sender role or the receiver role on them. The app authenticates with Entra ID, so there is no connection string or key to store or rotate.

The platform owns the ASB namespace and decides who can use it. The team owns its queues.

# Motivation
[motivation]: #motivation

Several apps use ASB. Today three teams create their ASB namespaces with three tools and three sets of rules:

- Every new queue, and every new app that uses a queue, needs a pull request to an infrastructure repository.
- The apps that share an ASB namespace have the owner role on all of it. Each app can delete the queues of the other apps.
- Eight Premium ASB namespaces each have one messaging unit. Most of them have almost no load.
- A team gets no status in the cluster. It reads pipeline logs.

The epic [#2545](https://github.com/Altinn/altinn-platform/issues/2545) asks for ASB with as few settings as possible. It also asks for access through a DIS application identity.

We want the same model as for databases, key vaults and caches. The team declares a resource together with its app. The operator applies safe defaults. The team reads the status and the connection values from the cluster.

# Guide-level explanation
[guide-level-explanation]: #guide-level-explanation

## A queue between two apps

A team declares a queue in its product namespace. One app sends messages, and one app receives them:

```yaml
apiVersion: messaging.dis.altinn.cloud/v1alpha1
kind: Queue
metadata:
  name: orders
  namespace: product-myproduct
spec:
  name: myproduct.orders
  access:
    principals:
      - role: sender
        identityRef:
          name: my-api
      - role: consumer
        identityRef:
          name: my-worker
```

Then the operator does these steps:

1. It checks that `spec.name` starts with the product prefix, `myproduct.`.
2. It creates the queue in the shared ASB namespace of the cluster.
3. It grants `my-api` the Azure role Service Bus Data Sender on the queue. It grants `my-worker` the roles Data Sender and Data Receiver. A consumer needs both roles, because a retry sends a scheduled copy of the message to the same queue.
4. It writes `status.name` and the `Ready` condition.
5. It adds the queue to the ConfigMap `dis-messaging` in the product namespace.

The apps read the host name from the key `endpoint` and the queue name from the key `queue.orders`. They connect with their workload identity.

## A queue that another product uses

A team can grant a role to an identity from another product namespace. The team that owns the queue decides who can use it:

```yaml
apiVersion: messaging.dis.altinn.cloud/v1alpha1
kind: Queue
metadata:
  name: sync-requests
  namespace: product-myproduct
spec:
  name: myproduct.sync.requests
  access:
    principals:
      - role: sender
        identityRef:
          name: other-api
          namespace: product-other
      - role: consumer
        identityRef:
          name: my-worker
```

The reference stays correct when the identity changes. When the other team creates `other-api` again, its managed identity gets a new principal ID. The operator then updates the role assignment.

## A queue that an Azure service delivers to

Azure Event Grid delivers events over the public network with its own managed identity. The team grants a role to that identity by its principal ID, because the identity has no `ApplicationIdentity`:

```yaml
apiVersion: messaging.dis.altinn.cloud/v1alpha1
kind: Queue
metadata:
  name: delivery-reports
  namespace: product-myproduct
spec:
  name: myproduct.delivery.reports
  requiresDuplicateDetection: true
  access:
    principals:
      - role: sender
        servicePrincipal:
          name: email-event-grid-topic
          principalId: 11111111-2222-3333-4444-555555555555
      - role: consumer
        identityRef:
          name: my-api
```

The team then sets `status.resourceId` as the destination of its Event Grid subscription. The firewall allows trusted Azure services on the Premium tier only. So this delivery works in the production and staging environments. It does not work in the test environments.

## An app that creates its own queues today

Many .NET messaging libraries create their queues when the app starts. Such an app must have the owner role on the whole ASB namespace. In a shared ASB namespace, that role lets the app delete the queues of other products, so the operator does not grant it. The team declares its queues in Git instead, and the app uses the sender and receiver roles.

The Core apps use the Wolverine library, and for that library the change is small. The example below is the Core app that needs the largest change, with neutral names. `dis-example-app` has three components with three identities, nine queues, and one external producer.

The shared configuration code changes in one method. The method connects with workload identity when the settings have a host name. It does not create queues, and it does not create the system queues of Wolverine. It purges the queues only when an explicit setting is on:

```csharp
var bus = string.IsNullOrEmpty(settings.ServiceBusNamespace)
    ? opts.UseAzureServiceBus(settings.ServiceBusConnectionString)
    : opts.UseAzureServiceBus(settings.ServiceBusNamespace, new DefaultAzureCredential());

bus.SystemQueuesAreEnabled(false);

if (settings.PurgeOnStartup)
{
    bus.AutoPurgeOnStartup();
}
```

The method keeps the branch with the connection string for the emulator in local development and in tests. The method does not call `AutoProvision()` any more. The queue names in the settings file do not change, because they already start with the product prefix.

Each component gets the host name from the ConfigMap:

```yaml
env:
  - name: WolverineSettings__ServiceBusNamespace
    valueFrom:
      configMapKeyRef:
        name: dis-messaging
        key: endpoint
```

The team declares the nine queues. Here are two of them in full:

```yaml
apiVersion: messaging.dis.altinn.cloud/v1alpha1
kind: Queue
metadata:
  name: jobs-a
  namespace: product-example
spec:
  name: example.jobs.a
  access:
    principals:
      - role: sender
        identityRef:
          name: example-api
      - role: consumer
        identityRef:
          name: example-worker
---
apiVersion: messaging.dis.altinn.cloud/v1alpha1
kind: Queue
metadata:
  name: reports-a
  namespace: product-example
spec:
  name: example.reports.a
  access:
    principals:
      - role: sender
        servicePrincipal:
          name: reports-event-grid-topic
          principalId: 11111111-2222-3333-4444-555555555555
      - role: consumer
        identityRef:
          name: example-api
```

The other seven follow the same pattern:

| Queue | Sender | Consumer |
|---|---|---|
| `example.jobs.b` | example-api | example-worker |
| `example.jobs.c` | example-api | example-dispatcher |
| `example.jobs.a.status` | example-worker | example-worker |
| `example.jobs.a.result` | example-worker | example-api |
| `example.jobs.a.ratelimit` | example-worker | example-api |
| `example.jobs.c.result` | example-dispatcher | example-api |
| `example.reports.c` | example-dispatcher | example-api |

In total, the team changes one method and two settings. It adds one environment variable per component and nine declarations of about 14 lines each. The declarations repeat the list of queue names that the team already has in its settings file.

# Reference-level explanation
[reference-level-explanation]: #reference-level-explanation

## Ownership

The platform and the teams own different resources:

- The platform owns the ASB namespace: tier, capacity, firewall, private endpoint, authentication, diagnostics, tags and cost. It decides who can use the ASB namespace, and with which roles.
- The team owns its queues: names, settings and lifetime. The team declares them in Git.

The reason is how Azure limits roles. Azure can limit a role to one queue. Azure cannot limit the right to create a queue to less than the whole ASB namespace, because the queue does not exist yet. So an app that creates its own queues needs the owner role on the ASB namespace. On a shared ASB namespace, that role removes the isolation between products. In the first version the operator creates the queues and refuses the owner role. See Roles.

## CRD contract

The API has one kind, `Queue`. It is a namespaced kind in the group `messaging.dis.altinn.cloud/v1alpha1`. The custom resource definition (CRD) validates fields with Common Expression Language (CEL) rules. The operator reports other errors as conditions. There is no admission webhook.

The spec has these fields:

- `name` (required): the Azure queue name. It is immutable. It must start with the product prefix. Azure allows dots and slashes in the name.
- `lockDuration`, `maxDeliveryCount`, `defaultMessageTimeToLive`, `maxSizeInMegabytes`, `deadLetteringOnMessageExpiration` (optional): the Azure defaults apply. A duration is a Kubernetes duration, for example `1m` or `336h`. The operator changes it to the ISO 8601 form that Azure uses.
- `requiresSession`, `requiresDuplicateDetection` (optional): the default is `false`. They are immutable, because Azure does not allow a change after creation.
- `access.principals[]` (optional): the principals that get a role on the queue, 50 at most. See Roles.
- `deletionPolicy` (optional): `Retain` or `Delete`. The default is `Retain`.

The status has `name`, `resourceId`, `conditions[]` (`Ready`, `QueueReady`, `AccessReady`) and `observedGeneration`. `QueueReady` gives the status of the Azure queue. `AccessReady` gives the status of the role assignments. `Ready` is `True` when both are `True`. If not, `Ready` shows the reason of the condition that is not `True`.

Azure does not allow a slash in a resource name, and writes `~` for it. So `status.name` is the queue name that apps use, with the slash, and `status.resourceId` has the `~`. The `metadata.name` of a `Queue` has at most 63 characters, because the operator puts it in a label value.

We keep the spec small, because we can add fields later. The [Kubernetes deprecation policy](https://kubernetes.io/docs/reference/deprecation-policy/) does not let us remove a field without a new API version.

## Roles

Each principal has a `role` and exactly one source, as in the `dis-pgsql-operator` `Database` API:

- `identityRef{name, namespace}`: an `ApplicationIdentity`. `namespace` is optional. Its default is the namespace of the `Queue`. The operator resolves the reference with `dis-common/identityref`, which already supports a namespace. If an identity is missing or not ready, the operator sets `AccessReady=False` with reason `IdentityNotReady` and tries again later. The role assignments that exist stay until every identity is ready.
- `group{name, principalId}`: an Entra group.
- `servicePrincipal{name, principalId}`: any other principal, such as an Azure service or an app in another cluster.

| Role | Azure roles on the queue |
|---|---|
| `sender` | Azure Service Bus Data Sender |
| `receiver` | Azure Service Bus Data Receiver |
| `consumer` | Data Sender and Data Receiver |
| `owner` | The operator does not grant it in the first version |

The `consumer` role exists because an app that receives messages needs both Azure roles. When a handler fails, Wolverine and MassTransit send a scheduled copy of the message to the same queue.

A reference to another product namespace is an exception to the same-namespace rule in [RFC 0013](https://github.com/Altinn/altinn-platform/blob/main/rfcs/0013-multitenant-dis-databases.md). That rule prevents the use of a team's objects by another team. Here the team that owns the queue grants a role on its own queue. The identity of the other team gets a permission and no obligation. The principal ID of an identity is not a secret. A copied principal ID becomes incorrect when the other team creates the identity again. A reference stays correct. Use `servicePrincipal` only for a principal that has no `ApplicationIdentity` in the cluster.

The `owner` role is in the API so that the platform can permit it later, for an ASB namespace where all apps trust each other. In the first version, the operator sets `AccessReady=False` with reason `RoleNotAllowed` for this role. Azure also refuses the role, because it is not in the attribute-based access control (ABAC) condition of the Azure Service Operator (ASO) identity. See Infrastructure changes.

The operator creates one ASO `RoleAssignment` per principal and Azure role, so a `consumer` gets two. The Azure name is a UUIDv5. Its input is the product namespace, the `Queue` name, the queue resource ID, the principal ID and the Azure role ID. So two `Queue` resources never share a role assignment. The operator sets `principalType` to `ServicePrincipal` for identities and service principals, and `Group` for groups. It deletes a role assignment when the team removes the principal from the spec. It does not change other role assignments.

## Naming

Every queue name starts with the product prefix. The default prefix is the product name and a dot, for example `myproduct.` for the namespace `product-myproduct`. The platform can set another prefix for a product namespace with the annotation `messaging.dis.altinn.cloud/prefix`. The platform does this when a product already has queue names with another prefix. The prefix of one product namespace must not be the start of the prefix of another product namespace. For a name without the prefix, the operator sets `QueueReady=False` with reason `InvalidName`.

The prefix shows the owner of every queue to a person or an agent that reads the name. It also prevents two products from using the same name in the shared ASB namespace.

Two `Queue` resources in the cluster cannot use the same queue name. Azure sees no difference between upper-case and lower-case letters in a queue name, and the operator follows that rule. The operator lists the `Queue` resources that have the same name, and the oldest one keeps the name. Each of the others gets `QueueReady=False` with reason `Conflict`, and it gets no ASO resources. The operator ignores a `Queue` with an invalid name in this check. The operator does not change an ASO resource that it does not own.

## The shared ASB namespace

Terraform creates one ASB namespace per cluster, with these settings:

| Setting | Value | Note |
|---|---|---|
| Tier | Premium in the production and staging environments, Standard in the test environments | The Standard tier shares 1000 operations per second across all products |
| Capacity | Premium: 1 messaging unit, autoscale to 2 | Azure scales without downtime. After creation, Terraform ignores the capacity field, because Azure changes it |
| `disableLocalAuth` | `true` | Entra ID is the only authentication method |
| `minimumTlsVersion` | `1.2` | |
| IP address type | Dual-stack: IPv4 and IPv6 | A client with an IPv6 address uses IPv6 first |
| Firewall | Default action Deny. The firewall allows the IPv4 and IPv6 egress prefixes of the cluster and the VPN exit node. It allows trusted services on the Premium tier only | Developers connect to the ASB namespace through the VPN, as they do for databases and key vaults. The Standard tier has no setting for trusted services |
| Diagnostic settings | Management operations and errors to Log Analytics | See Audit |
| Delete protection | `prevent_destroy` in Terraform | We do not use an Azure delete lock. A lock also applies to the queues and their role assignments, and then ASO cannot delete them |
| Tags | Platform tags per [RFC 0007](https://github.com/Altinn/altinn-platform/blob/main/rfcs/0007-finops-resource-tags.md) | |

The operator gets the resource ID of the ASB namespace as configuration. The operator never creates, changes or deletes an ASB namespace.

A private endpoint for the ASB namespace is part of a second phase. It needs subnet join rights for ASO and a private DNS zone per cluster. Event Grid [cannot deliver through a private endpoint](https://learn.microsoft.com/en-us/azure/event-grid/managed-service-identity#private-endpoints), so the firewall must continue to allow trusted services.

## ASO resources

The operator uses the ASO kind `NamespacesQueue` in the group `servicebus.azure.com`, version `v1api20240101`.

| DIS resource | ASO resources |
|---|---|
| `Queue` | One `NamespacesQueue`. Its owner is the ASB namespace, through `owner.armId`. One `RoleAssignment` per principal and Azure role, with the queue as scope |

The operator creates the ASO resources in the product namespace with a controller owner reference.

## Connection details

The operator maintains one ConfigMap named `dis-messaging` in every product namespace that has a `Queue`:

- Key `endpoint`: the host name of the shared ASB namespace, `<name>.servicebus.windows.net`.
- One key per `Queue`, `queue.<metadata.name>`, with the Azure queue name.
- The label `messaging.dis.altinn.cloud/component=connection`.

The operator writes a key before `QueueReady` is `True`. So a short Azure failure does not remove a key that an app needs at restart. A `Queue` gets no key when its name is invalid, when it has the reason `Conflict`, or when its deletion started.

There is no Secret. The app authenticates with its workload identity.

## Reconciliation flow

```mermaid
sequenceDiagram
participant dev as App Team
participant kapi as Kubernetes API
participant msgop as dis-messaging-operator
participant aso as Azure Service Operator
participant az as Azure

dev->>kapi: Create Queue
kapi->>msgop: Reconcile Queue
msgop->>kapi: Check prefix, read ApplicationIdentity status
msgop->>kapi: Create or update NamespacesQueue, RoleAssignments
aso->>az: Create queue, role assignments
msgop->>kapi: Write status, update ConfigMap
```

The operator watches `Queue` and `ApplicationIdentity` resources in the whole cluster. When an identity changes, the operator again reconciles each `Queue` that refers to it, in any product namespace. In each reconciliation, the operator applies the full ASO spec again. `Ready` combines the other conditions, as in `dis-vault`.

## Deletion

The default of `deletionPolicy` is `Retain`. The operator sets `serviceoperator.azure.com/reconcile-policy: detach-on-delete` on the `NamespacesQueue`, so the queue and its messages stay in Azure when the team deletes the `Queue`. This is the rule of [RFC 0013](https://github.com/Altinn/altinn-platform/blob/main/rfcs/0013-multitenant-dis-databases.md).

With `Delete`, Azure deletes the queue and its messages immediately.

With both policies, Azure deletes the role assignments when the team deletes the `Queue`. A retained queue keeps its messages, but no app has access to it.

A team can use a retained queue again when it declares a `Queue` with the same `spec.name`. ASO then manages the Azure queue that exists. The immutable settings must be the same as on the retained queue. To remove a retained queue, the team declares it again with `deletionPolicy: Delete`. When the `Queue` is `Ready`, the team deletes it. Only the product that owns the prefix can do this. The platform does not delete a retained queue after a time limit. It deletes one when the team asks, or when the product namespace does not exist any more.

## Limits

The operator maintains a `ResourceQuota` named `dis-messaging` in every product namespace. The quota uses an [object count](https://kubernetes.io/docs/concepts/policy/resource-quotas/#quota-on-object-count) for `Queue`. The API server applies the quota when a team creates a `Queue`. The team sees the refusal in the status of its Flux Kustomization. The limit is 50 per product namespace. It is one value per cluster, from configuration. The largest app that we know needs 10 queues. The Premium tier allows [1000 queues per messaging unit](https://learn.microsoft.com/en-us/azure/service-bus-messaging/service-bus-quotas), so one unit is sufficient for 20 product namespaces that use their full quota. A team that needs more than 50 asks the platform.

## Operating the shared ASB namespace

No app has the owner role, and that keeps the products isolated. These measures are for the other risks:

- **Inventory.** The operator lists the queues in the ASB namespace at regular intervals, with the Reader role. It reports every queue that matches no product prefix, and every queue that has no `Queue` resource. That report is the list of queues to clean up. It shows the retained queues and each queue that someone created outside Git.
- **Audit.** The diagnostic logs record every management operation on the ASB namespace with the principal's object ID. The operator reads the logs from Log Analytics and replaces the object ID with the name of the `ApplicationIdentity`. It then writes each operation as a Kubernetes event in the product namespace of that identity.
- **Capacity.** The metrics of the operator show the current messaging units and the load of the ASB namespace. So a team can see when its load caused the second unit.
- **Purge rule.** A Wolverine app must purge its queues at start-up only when an explicit setting is on. It must not use the environment name for this decision. A Kyverno audit policy reports a pod in a product namespace that has `ASPNETCORE_ENVIRONMENT=Development`.

dis-console can show the inventory, the audit events and the capacity for each cluster. It can also give the same data to agents.

## Operator's configuration

The operator reads environment variables with the prefix `DISMSG_`. It validates them at start-up, as `dis-vault-operator` does:

| Variable | Meaning |
|---|---|
| `DISMSG_AZURE_SUBSCRIPTION_ID` | Subscription of the ASB namespace |
| `DISMSG_AZURE_TENANT_ID` | Entra tenant |
| `DISMSG_NAMESPACE_RESOURCE_ID` | Resource ID of the shared ASB namespace |
| `DISMSG_ENV` | Environment ID |
| `DISMSG_MAX_QUEUES_PER_NAMESPACE` | Quota per product namespace. Optional, the default is 50 |

## Infrastructure changes

| Part | Change |
|---|---|
| New Terraform module for messaging | The ASB namespace with the settings in The shared ASB namespace. The operator identity, with the Reader role on that ASB namespace. The Flux configuration of the operator, with the `DISMSG_*` substitutions |
| Terraform modules for ASO | Add `servicebus.azure.com/*` to the CRD pattern of ASO. Add the read, write and delete actions for queues to the custom role. Add the Data Sender and Data Receiver role IDs to the roles that the ASO identity can assign |
| GitOps manifests of the platform | A platform-system package for the operator, per [RFC 0012](https://github.com/Altinn/altinn-platform/blob/main/rfcs/0012-platform-system-flux-syncroot.md) |

The ASO identity has the `Role Based Access Control Administrator` role on the DIS resource group. An ABAC condition on that role lists the role definition IDs that the identity can assign. This RFC adds Data Sender and Data Receiver to the list. The Data Owner role is not on the list. So Azure refuses to assign the owner role, even if the operator asks for it.

## Migration

The four Core apps use Wolverine. They need the change that the guide shows: one method, the change from a connection string to workload identity, and the declared queues. Their queue names already start with a product prefix.

The register and Dialogporten apps use MassTransit. At every start, MassTransit reads every queue through the ASB management API. It also creates queues and topics itself. So it needs the owner role on the ASB namespace. Both teams keep the ASB namespaces that they have today. Future possibilities describes the owner role on a shared ASB namespace.

## Cost

These are list prices for Norway East in NOK. We read them from [Azure Service Bus pricing](https://azure.microsoft.com/en-us/pricing/details/service-bus/) on 2026-10-13. One Premium messaging unit costs 8.83 NOK per hour, which is about 6 450 NOK per month.

| Model | Premium ASB namespaces in the three environments that use the Premium tier today | Cost per year |
|---|---|---|
| One ASB namespace per product, as today | 9 | about 696 000 NOK |
| One shared ASB namespace per environment | 3 | about 232 000 NOK |

The test environments use the Standard tier, at about 95 NOK per month for each ASB namespace.

# Drawbacks
[drawbacks]: #drawbacks

- The platform must operate and update one more operator.
- A team that lets its library create queues must declare them in Git instead. A MassTransit app cannot do that without the owner role, so it cannot use the shared ASB namespace.
- All products in a cluster share the capacity of one ASB namespace. The platform must monitor the capacity and increase it when necessary.
- `Retain` keeps queues in Azure that no `Queue` resource manages. The inventory shows them, and the team that owns them must remove them. See Deletion.
- The test environments use the Standard tier, so an Azure service cannot deliver to a queue there.

# Rationale and alternatives
[rationale-and-alternatives]: #rationale-and-alternatives

1. **One ASB namespace per team, created by the operator.** This was the first draft of this RFC. We rejected it for the first version. It costs about 464 000 NOK more per year for the same apps. The operator would also need to write the firewall rules through the Azure SDK, because ASO has no kind for them.
2. **A shared ASB namespace where every app has the owner role.** This works for all six apps without a code change, also for the MassTransit apps. We rejected it as the default. Each app can delete the queues of every other product, so only trust and rules isolate the products. It is possible later as an extension.
3. **Give teams the ASO `servicebus.azure.com` kinds.** We rejected this. The ASO API becomes the contract with the teams, and the ASO defaults keep shared access signature (SAS) keys on.
4. **No operator: Terraform and a field for role assignments on `ApplicationIdentity`.** This is sufficient for an ASB namespace where all apps trust each other. We rejected it, because the declared queues, the prefix check, the inventory and the audit events need an operator.
5. **A broker in the cluster.** We rejected this. The apps use ASB client libraries, and the platform would have to operate a stateful broker.

If we do not do this, three teams keep three ways to operate ASB. The Core apps keep the owner role on an ASB namespace that they share. A product that needs ASB cannot move to DIS without platform work for each environment.

# Prior art
[prior-art]: #prior-art

- [RFC 0009 - self_service_key_vault](https://github.com/Altinn/altinn-platform/blob/main/rfcs/0009-self-service-key-vault.md): role assignments owned by the resource, operator configuration by environment.
- [RFC 0013 - multitenant_dis_databases](https://github.com/Altinn/altinn-platform/blob/main/rfcs/0013-multitenant-dis-databases.md): the shared tier, explicit entity names, `Retain` by default, the ConfigMap contract.
- [RFC 0014 - self_service_cache](https://github.com/Altinn/altinn-platform/blob/main/rfcs/0014-self-service-cache.md): a small spec and platform defaults.
- The RabbitMQ messaging topology operator: kinds for queues, exchanges and permissions on a shared broker, and `retain` as a deletion option. RabbitMQ can limit the right to create a queue to a name pattern. ASB cannot. That is why the operator creates the queues in this design.

# Unresolved questions
[unresolved-questions]: #unresolved-questions

- The second phase with a private endpoint, and how the VPN exit node connects to it.

# Future possibilities
[future-possibilities]: #future-possibilities

- **The owner role on an ASB namespace.** The platform enables `owner` in the operator and adds the Data Owner role to the ABAC list. Then the apps in that ASB namespace create their own queues and topics, and all apps trust each other. MassTransit apps need this to use the shared ASB namespace. It needs no change to the `Queue` API.
- A `Topic` kind with subscriptions and rules. No app that moves to the shared ASB namespace uses a topic today, so the first version has no such kind. A `Topic` kind can use the same access model as `Queue`.
- An ASB namespace per product, for a team that needs isolation of capacity or cost. It is a second ASB namespace in the same operator configuration.
- A private endpoint for the ASB namespace.
- A quota for one product namespace, set by the platform, for a team that needs more than the value of the cluster.
- An interface in dis-console that gives the inventory and the audit events to agents.
