# dis-slo-operator

Kubernetes operator that gives DIS app teams self-service Service Level Objectives (SLOs).

A team creates a `ServiceLevelObjective` custom resource in its product namespace, with its own PromQL queries. The operator writes the recording rules for the SLO to Azure Prometheus rule groups. The operator does not call Azure itself: it creates Azure Service Operator (ASO) resources, as `dis-messaging-operator` and `dis-vault-operator` do. Alert rules in the central Grafana read the recorded series.

See [RFC 0022 - Self-service SLOs](../../rfcs/0022-self-service-slo.md) for the full design.

## Status

The operator serves the `ServiceLevelObjective` CRD (`slo.dis.altinn.cloud/v1alpha1`, short name `slo`). It generates the recording rules of each SLO and reports an invalid spec as `Ready=False`. It does not write rule groups to Azure yet, so a valid SLO has `Ready=Unknown` with the reason `RulesNotWritten`. The logic that creates the ASO resources lands in a follow-up pull request.

## Configuration

The operator reads these environment variables at start. It stops with an error when one is missing or not valid.

| Variable | Meaning |
|---|---|
| `DISSLO_CLUSTER_NAME` | The cluster name. It is the label `cluster` on each recorded series. |
| `DISSLO_ENV` | The environment. It is the label `env` on each recorded series. |

Flux puts the values into `config/default/deploy_vars_patch.yaml`. Each value is a block scalar (`|`), so it stays a string after the substitution, also when it looks like a number.

`make deploy` and `make build-installer` use `config/default` with no substitution, so the operator stops at start until something fills in the two values. For a local Kind cluster, `make deploy-kind` uses `config/kind`, which sets fixed values.

## Development

```sh
make setup-local-env   # install tooling into bin/ (once per checkout)
make run-checks-ci-cache   # fmt, generate, manifests, test, lint
```

Unit and envtest suites run with `make test-cache`. See `AGENTS.md` for the required verification steps.
