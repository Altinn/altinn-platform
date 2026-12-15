# dis-slo-operator

Kubernetes operator that gives DIS app teams self-service Service Level Objectives (SLOs).

A team creates a `ServiceLevelObjective` custom resource in its product namespace, with its own PromQL queries. The operator writes the recording rules for the SLO to Azure Prometheus rule groups. The operator does not call Azure itself: it creates Azure Service Operator (ASO) resources, as `dis-messaging-operator` and `dis-vault-operator` do. Alert rules in the central Grafana read the recorded series.

See [RFC 0022 - Self-service SLOs](../../rfcs/0022-self-service-slo.md) for the full design.

## Status

This is a scaffold. It serves the `ServiceLevelObjective` CRD (`slo.dis.altinn.cloud/v1alpha1`, short name `slo`) and registers an empty controller. The configuration from `DISSLO_` environment variables and the logic that creates the ASO resources land in follow-up pull requests.

## Development

```sh
make setup-local-env   # install tooling into bin/ (once per checkout)
make run-checks-ci-cache   # fmt, generate, manifests, test, lint
```

Unit and envtest suites run with `make test-cache`. See `AGENTS.md` for the required verification steps.
