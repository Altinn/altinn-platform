# dis-cache-operator

Kubernetes operator that gives DIS app teams a self-service cache.

A team creates a `Cache` custom resource in its namespace. The operator creates a Valkey instance in the cluster. The operator does not run Valkey itself: it creates `ValkeyCluster` resources for the official [valkey-operator](https://github.com/valkey-io/valkey-operator), and that operator runs Valkey. This is the same pattern that `dis-pgsql-operator` and `dis-vault-operator` use with Azure Service Operator.

See RFC 0014 (self-service cache) for the full design.

## Requirements

- valkey-operator v0.10.0 or later, with its CRDs, installed as the Helm release `valkey-operator` in `valkey-operator-system`. The operator sets `spec.acl.users`, `spec.replicasPerShard`, and `spec.podMetadata` on every `ValkeyCluster`. With older CRDs the API server rejects or drops these fields. The operator then does not apply the `ValkeyCluster` and reports `Ready=False` with reason `UpstreamSpecMismatch`. It also waits with that reason before it creates a `ValkeyCluster`, or moves one off `spec.users`, until the `valkey-operator` Deployment runs v0.10.0 or later on every pod. The check reads the Deployment label `app.kubernetes.io/version`, which the chart sets from `image.tag`. Without the Deployment, no new Cache gets a `ValkeyCluster`; the operator tries again every minute. A valkey-operator pod stuck in `Terminating` holds the wait until the pod is gone or force-deleted. Force-delete it only once the old process has stopped, for example when its node is gone; otherwise the old valkey-operator keeps writing.
- Linkerd. The operator meshes the Valkey pods with the pod annotation `linkerd.io/inject: enabled`. The team namespace does not need the annotation. While a Valkey pod runs without a proxy, the operator lets its pod IP reach the cluster bus port of the meshed pods.
- Permissions on pods: `list` and `watch` on every pod in the cluster. The operator caches only the pods with the `valkey.io/cluster` label.
- Substitution for the image variables. `config/default` sets `DISCACHE_VALKEY_IMAGE` and `DISCACHE_EXPORTER_IMAGE` as `${VAR:=}` placeholders, which Flux `postBuild` substitution (or `flux envsubst`; GNU `envsubst` does not support `${VAR:=}`) fills; an empty value keeps the upstream image. Plain `kustomize build` output, as `make deploy` and `make build-installer` use it, keeps them literal.

## Rollback

- Roll this operator back only to a version that writes `spec.acl.users` and `spec.replicasPerShard`. Every version before this one writes `spec.users` and `spec.replicas`, which the v0.10.0 CRD rejects on a moved `ValkeyCluster`, so that version cannot update the Cache. Before you replace this operator with an older version, wait until no Cache has `PasswordRotated` with reason `RemovingPreviousPassword`.
- Do not roll the valkey-operator back below v0.10.0 after this operator has moved a `ValkeyCluster` to `spec.acl.users`. The v0.5.0 operator builds the ACL from `spec.users` only, so the `app` user and the locked `default` user disappear from the ACL. To recover, roll the valkey-operator forward to v0.10.0 or later again.
- A version of this operator from before the reason `RemovingPreviousPassword` leaves a Cache that it finds at `PasswordRotated=False` with that reason there: the previous password stays in the Secret, and no rotation starts until a newer version runs again.
- A version of this operator from before the bus exception does not delete `<cache>-cache-bus-unmeshed` and `<cache>-cache-pod-network`. After such a rollback, once every Valkey pod has a proxy, delete them by hand, by name. First check that the controller owner reference of both objects has the UID of the Cache; afterwards check that only these two are gone:

  ```sh
  kubectl -n <namespace> get caches.cache.dis.altinn.cloud <cache> -o jsonpath='{.metadata.uid}{"\n"}'
  kubectl -n <namespace> get authorizationpolicies.policy.linkerd.io/<cache>-cache-bus-unmeshed networkauthentications.policy.linkerd.io/<cache>-cache-pod-network \
    -o jsonpath='{range .items[*]}{.kind} {.metadata.ownerReferences[?(@.controller==true)].uid}{"\n"}{end}'
  kubectl -n <namespace> delete authorizationpolicies.policy.linkerd.io <cache>-cache-bus-unmeshed
  kubectl -n <namespace> delete networkauthentications.policy.linkerd.io <cache>-cache-pod-network
  kubectl -n <namespace> get authorizationpolicies.policy.linkerd.io,networkauthentications.policy.linkerd.io -l cache.dis.altinn.cloud/cache=<cache>
  ```

## Development

```sh
make setup-local-env   # install tooling into bin/ (once per checkout)
make run-checks-ci-cache   # fmt, generate, manifests, test, lint
```

Unit and envtest suites run with `make test-cache`. See `AGENTS.md` for the required verification steps.
