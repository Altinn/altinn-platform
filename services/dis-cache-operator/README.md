# dis-cache-operator

Kubernetes operator that gives DIS app teams a self-service cache.

A team creates a `Cache` custom resource in its namespace. The operator creates a Valkey instance in the cluster. The operator does not run Valkey itself: it creates `ValkeyCluster` resources for the official [valkey-operator](https://github.com/valkey-io/valkey-operator), and that operator runs Valkey. This is the same pattern that `dis-pgsql-operator` and `dis-vault-operator` use with Azure Service Operator.

See RFC 0014 (self-service cache) for the full design.

## Requirements

- valkey-operator v0.10.0 or later, with its CRDs, installed as the Helm release `valkey-operator` in `valkey-operator-system`. The operator sets `spec.acl.users`, `spec.replicasPerShard`, and `spec.podMetadata` on every `ValkeyCluster`. With older CRDs the API server rejects or drops these fields. The operator then does not apply the `ValkeyCluster` and reports `Ready=False` with reason `UpstreamSpecMismatch`. It also waits with that reason before it creates a `ValkeyCluster`, or moves one off `spec.users`, until the `valkey-operator` Deployment runs v0.10.0 or later on every pod. The check reads the Deployment label `app.kubernetes.io/version`, which the chart sets from `image.tag`. Without the Deployment, no new Cache gets a `ValkeyCluster`; the operator tries again every minute. A valkey-operator pod stuck in `Terminating` holds the wait until the pod is gone or force-deleted.
- Linkerd. The operator meshes the Valkey pods with the pod annotation `linkerd.io/inject: enabled`. The team namespace does not need the annotation. While a Valkey pod runs without a proxy, the operator lets it reach the cluster bus port of the meshed pods.
- Permissions on pods: `list` and `watch` on every pod in the cluster. The operator caches only the metadata of pods with the `valkey.io/cluster` label.

## Development

```sh
make setup-local-env   # install tooling into bin/ (once per checkout)
make run-checks-ci-cache   # fmt, generate, manifests, test, lint
```

Unit and envtest suites run with `make test-cache`. See `AGENTS.md` for the required verification steps.
