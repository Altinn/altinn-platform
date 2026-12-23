# dis-slo-operator

Kubernetes operator that gives DIS app teams self-service Service Level Objectives (SLOs).

A team creates a `ServiceLevelObjective` custom resource in its product namespace, with its own PromQL queries. The operator writes the recording rules for the SLO to Azure Prometheus rule groups. The operator does not call Azure itself: it creates Azure Service Operator (ASO) resources, as `dis-messaging-operator` and `dis-vault-operator` do. Alert rules in the central Grafana read the recorded series.

See [RFC 0022 - Self-service SLOs](../../rfcs/0022-self-service-slo.md) for the full design.

## Status

The operator serves the `ServiceLevelObjective` CRD (`slo.dis.altinn.cloud/v1alpha1`, short name `slo`). For each SLO, it writes two ASO `PrometheusRuleGroup` resources in the namespace of the SLO. Their names are `<SLO name>-fast` (16 rules, each minute) and `<SLO name>-slow` (4 rules, each 5 minutes). No part of this ran on Azure Prometheus yet.

| `Ready` | Reason | Meaning |
|---|---|---|
| `True` | `RuleGroupsReady` | Azure has the current rule groups. |
| `Unknown` | `RuleGroupsReconciling` | ASO works on a rule group. |
| `False` | `RuleGroupFailed` | ASO reports an error. The message has the text from Azure. |
| `False` | `ApplyFailed` | The operator cannot write an ASO resource. |
| `False` | `InvalidSpec` | The spec is not valid. The operator does not change the rule groups, so they record with the last valid spec. |

`RulesReady` has the same value as `Ready`, but an invalid spec does not change it. `status.ruleGroupIds` has the Azure IDs in the order fast, slow. It has only the IDs that ASO reported, so it can have one ID or none.

With `deletionPolicy: Retain` (the default), the rule groups stay in Azure and continue to record after the deletion of the SLO. With `Delete`, ASO deletes them. The operator applies a new `deletionPolicy` at its next reconcile of a valid spec. Before you delete an SLO, check that `status.observedGeneration` is the same as `metadata.generation`. Also check that the reason of `Ready` is not `InvalidSpec` or `ApplyFailed`. With one of these reasons, a rule group can still have the old policy.

The name of a rule group in Azure is `<cluster>_<namespace>_<SLO name>_<fast or slow>`. The CRD permits at most 63 characters in the SLO name. The longest Azure name then has 196 characters, and [Azure permits 260](https://learn.microsoft.com/en-us/azure/azure-resource-manager/management/resource-name-rules#microsoftalertsmanagement).

## Configuration

The operator reads these environment variables at start. It stops with an error when one is missing or not valid.

| Variable | Meaning |
|---|---|
| `DISSLO_CLUSTER_NAME` | The cluster name. It is the label `cluster` on each recorded series and the `clusterName` of each rule group. It must be the same as the label `cluster` that Azure puts on the metrics of the cluster. By default, that is [the name of the cluster resource](https://learn.microsoft.com/en-us/azure/azure-monitor/metrics/prometheus-rule-groups). |
| `DISSLO_ENV` | The environment. It is the label `env` on each recorded series. |
| `DISSLO_WORKSPACE_RESOURCE_ID` | The ARM ID of the Azure Monitor workspace (`Microsoft.Monitor/accounts`). The rules read from it and write to it. |
| `DISSLO_RULE_GROUP_RESOURCE_GROUP_ID` | The ARM ID of the resource group that contains the rule groups. It must be in the subscription of the ASO credential. |
| `DISSLO_LOCATION` | The Azure region of the rule groups. Use the region of the workspace. |

The Microsoft documentation does not say that the location of a rule group must be the region of the workspace. The Azure portal [uses the region of the workspace](https://learn.microsoft.com/en-us/azure/azure-monitor/metrics/prometheus-rule-groups). The page about recommended alert rules [advises the region of the cluster](https://learn.microsoft.com/en-us/azure/azure-monitor/containers/kubernetes-metric-alerts).

Do not change these variables after the first SLO exists:

- `DISSLO_CLUSTER_NAME` and `DISSLO_RULE_GROUP_RESOURCE_GROUP_ID`: ASO refuses a new Azure name or a new owner after it starts to create a rule group. Each SLO then gets `ApplyFailed`. To correct a wrong value, delete the ASO resources: the operator creates them again. With `deletionPolicy: Retain`, the old rule groups stay in Azure and continue to record until someone deletes them there.
- `DISSLO_CLUSTER_NAME`, `DISSLO_ENV` and `DISSLO_WORKSPACE_RESOURCE_ID`: the rules read their own recorded series, with these labels, from this workspace. With a new value, the error budget starts again with no history.
- `DISSLO_WORKSPACE_RESOURCE_ID`: the Microsoft documentation says [for the Azure portal](https://learn.microsoft.com/en-us/azure/azure-monitor/metrics/prometheus-rule-groups) that the workspace of an existing rule group cannot change. It does not say if Azure accepts the change from ASO.
- `DISSLO_LOCATION`: the Microsoft documentation does not say that Azure accepts a new location for an existing rule group.

ASO must install the CRD `prometheusrulegroups.alertsmanagement.azure.com` before the operator starts. When the cluster does not have it, the operator stops with an error after 2 minutes.

Flux puts the values into `config/default/deploy_vars_patch.yaml`. Each value is a block scalar (`|`), so it stays a string after the substitution, also when it looks like a number.

`make deploy` and `make build-installer` use `config/default` with no substitution, so the operator stops at start until something supplies the values. For a local Kind cluster, `make deploy-kind` uses `config/kind`, which sets fixed values. It also installs the ASO CRD. A Kind cluster has no ASO, so an SLO there stays at `Ready=Unknown`.

## Development

```sh
make setup-local-env   # install tooling into bin/ (once per checkout)
make run-checks-ci-cache   # fmt, generate, manifests, test, lint
```

Unit and envtest suites run with `make test-cache`. See `AGENTS.md` for the required verification steps.
