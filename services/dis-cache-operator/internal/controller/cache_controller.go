package controller

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"time"

	policyv1alpha1 "github.com/linkerd/linkerd2/controller/gen/apis/policy/v1alpha1"
	serverv1beta3 "github.com/linkerd/linkerd2/controller/gen/apis/server/v1beta3"
	valkeyv1alpha1 "github.com/valkey-io/valkey-operator/api/v1alpha1"
	corev1 "k8s.io/api/core/v1"
	netv1 "k8s.io/api/networking/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/apiutil"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/predicate"

	cachev1alpha1 "github.com/Altinn/altinn-platform/services/dis-cache-operator/api/v1alpha1"
	cachepkg "github.com/Altinn/altinn-platform/services/dis-cache-operator/internal/cache"
)

// fieldOwner is the server-side apply field manager of this operator.
const fieldOwner = "dis-cache-operator"

// CacheReconciler reconciles a Cache object.
type CacheReconciler struct {
	client.Client
	// APIReader reads without the manager cache. It lists the pods of the
	// valkey-operator Deployment, which the pod cache does not hold, and
	// reads the bus exception objects before a conditional write.
	APIReader client.Reader
	Scheme    *runtime.Scheme
	// Images are the container images set on every ValkeyCluster.
	Images cachepkg.Images
	// PreviousValidFor is the default period the previous password stays
	// valid after a rotation. Zero means DefaultPreviousValidFor.
	PreviousValidFor time.Duration
	// Now returns the current time. Tests set it; nil means time.Now.
	Now func() time.Time
	// Scraper is the meshed collector that may read the exporter port of
	// every Cache. The exporter port accepts its identity and nothing else.
	Scraper cachepkg.Scraper
}

// The operator creates and patches Secrets. It never reads one back: it has
// no get, list, or watch on Secrets, the manager cache excludes them, and the
// rotation patches go through a metadata-only handle, so their responses
// carry no Secret data.
// The other owned objects are watched (list, watch) and written with
// server-side apply (create, patch). Owner references delete all of them.
// The objects that admit Valkey pods without a proxy to the bus port are also
// deleted by the operator, once no Valkey pod without a proxy has an IP. The
// pod watch caches only the Valkey pods. The valkey-operator Deployment and
// its pods are read uncached, to find out which operator version runs.
// The finalizers permission is for clusters that run the
// OwnerReferencesPermissionEnforcement admission plugin: it checks that
// permission when an owner reference sets blockOwnerDeletion.
// +kubebuilder:rbac:groups="",resources=secrets,verbs=create;patch
// +kubebuilder:rbac:groups=networking.k8s.io,resources=networkpolicies,verbs=list;watch;create;patch
// +kubebuilder:rbac:groups=policy.linkerd.io,resources=servers;meshtlsauthentications,verbs=list;watch;create;patch
// +kubebuilder:rbac:groups=policy.linkerd.io,resources=authorizationpolicies;networkauthentications,verbs=get;list;watch;create;patch;delete
// +kubebuilder:rbac:groups="",resources=pods,verbs=list;watch
// +kubebuilder:rbac:groups=apps,resources=deployments,verbs=get,resourceNames=valkey-operator
// +kubebuilder:rbac:groups=cache.dis.altinn.cloud,resources=caches,verbs=get;list;watch
// +kubebuilder:rbac:groups=cache.dis.altinn.cloud,resources=caches/status,verbs=patch
// +kubebuilder:rbac:groups=cache.dis.altinn.cloud,resources=caches/finalizers,verbs=update
// +kubebuilder:rbac:groups=valkey.io,resources=valkeyclusters,verbs=list;watch;create;patch
// +kubebuilder:rbac:groups=valkey.io,resources=valkeynodes,verbs=list;watch

// Reconcile creates the objects for a Cache and mirrors the ValkeyCluster
// readiness into the Cache status. The Secret and the access policies come
// first, so the Valkey pods find the password and the network rules on their
// first start. An error in any step is recorded in the Ready condition.
func (r *CacheReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	logger := logf.FromContext(ctx)

	var cache cachev1alpha1.Cache
	if err := r.Get(ctx, req.NamespacedName, &cache); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}
	// Owner references delete everything the operator created.
	if !cache.DeletionTimestamp.IsZero() {
		return ctrl.Result{}, nil
	}

	// The bus exception goes first: a Valkey pod without a proxy needs its IP
	// listed while it rolls, also when a later step fails. Its authorization
	// names the bus Server and does not need the Server to exist. A foreign
	// object stays untouched and is reported at the end; the other steps do
	// not depend on the exception.
	busErr := r.reconcileUnmeshedBusPolicies(ctx, &cache)
	foreign := errors.Is(busErr, errForeignObject)
	switch {
	case busErr == nil || foreign:
	case staleWrite(busErr):
		return retryStaleWrite(ctx, busErr)
	default:
		return ctrl.Result{}, r.failed(ctx, &cache, ReasonApplyFailed, busErr)
	}

	secretCreated, err := r.ensureAuthSecret(ctx, &cache)
	if err != nil {
		return ctrl.Result{}, r.failed(ctx, &cache, ReasonSecretCreateFailed, err)
	}
	// The rotation state decides how many password keys the ValkeyCluster
	// lists, so it is settled before the apply.
	if err := r.beginRotation(ctx, &cache, secretCreated); err != nil {
		return ctrl.Result{}, r.rotationFailed(ctx, &cache, err)
	}
	if _, err := r.apply(ctx, &cache, cachepkg.BuildNetworkPolicy(&cache, r.Scraper)); err != nil {
		return ctrl.Result{}, r.failed(ctx, &cache, ReasonApplyFailed, err)
	}
	if err := r.applyMeshPolicies(ctx, &cache); err != nil {
		return ctrl.Result{}, r.failed(ctx, &cache, ReasonApplyFailed, err)
	}

	desired := cachepkg.BuildValkeyCluster(&cache, r.Images)
	// The API server removes the deprecated spec.replicas only in an update
	// that sets the same count in spec.replicasPerShard. A size change waits
	// for the next reconcile.
	var stored valkeyv1alpha1.ValkeyCluster
	upstreamMustBeCurrent := false
	switch err := r.Get(ctx, client.ObjectKeyFromObject(desired), &stored); {
	case apierrors.IsNotFound(err):
		upstreamMustBeCurrent = true
	case err != nil:
		return ctrl.Result{}, r.failed(ctx, &cache, ReasonApplyFailed, err)
	default:
		//nolint:staticcheck // SA1019: the move off spec.users and spec.replicas reads them.
		legacyReplicas, legacyUsers := stored.Spec.Replicas, stored.Spec.Users
		if legacyReplicas != 0 {
			desired.Spec.ReplicasPerShard = legacyReplicas
		}
		upstreamMustBeCurrent = legacyReplicas != 0 || len(legacyUsers) > 0
		// The apply must not create the ValkeyCluster when it was deleted
		// since the read: the version gate only runs for a new one. The API
		// server drops a resourceVersion when an apply creates the object,
		// but rejects an apply with a UID and no object.
		desired.SetUID(stored.UID)
	}
	if upstreamMustBeCurrent {
		blocker, err := r.valkeyOperatorBlocker(ctx)
		if err != nil {
			return ctrl.Result{}, r.failed(ctx, &cache, ReasonApplyFailed, err)
		}
		if blocker != "" {
			_ = r.failed(ctx, &cache, ReasonUpstreamSpecMismatch, errors.New(blocker))
			return ctrl.Result{RequeueAfter: upstreamRecheckInterval}, nil
		}
	}
	// With older valkey-operator CRDs the API server rejects or prunes the
	// users, the replicas, and the pod annotations, and the old operator would
	// then run Valkey with an open default user. The dry run shows what would
	// be stored.
	dryRun, err := r.applyValkeyCluster(ctx, &cache, desired, client.DryRunAll)
	if err != nil {
		if staleWrite(err) {
			return retryStaleWrite(ctx, err)
		}
		if rejected := schemaRejection(err); rejected != nil {
			return ctrl.Result{}, r.failed(ctx, &cache, ReasonUpstreamSpecMismatch, rejected)
		}
		return ctrl.Result{}, r.failed(ctx, &cache, ReasonApplyFailed, err)
	}
	if !specKept(desired, dryRun) {
		return ctrl.Result{}, r.failed(ctx, &cache, ReasonUpstreamSpecMismatch, errSpecPruned)
	}
	current, err := r.applyValkeyCluster(ctx, &cache, desired)
	if err != nil {
		if staleWrite(err) {
			return retryStaleWrite(ctx, err)
		}
		return ctrl.Result{}, r.failed(ctx, &cache, ReasonApplyFailed, err)
	}

	// The Secret changes only after the ValkeyCluster lists the matching keys.
	requeueAfter, err := r.completeRotation(ctx, &cache, current)
	if err != nil {
		return ctrl.Result{}, r.rotationFailed(ctx, &cache, err)
	}

	if requeueAfter == 0 {
		requeueAfter = r.untilScheduledRotation(&cache)
	}

	ready := readyCondition(cache.Generation, current)
	if foreign {
		_ = r.failed(ctx, &cache, ReasonForeignObject, fmt.Errorf("%w\nValkeyCluster %s: %s", busErr, ready.Reason, ready.Message))

		return ctrl.Result{RequeueAfter: min(cmp.Or(requeueAfter, foreignObjectRecheckInterval), foreignObjectRecheckInterval)}, nil
	}
	if err := r.writeStatus(ctx, &cache, ready); err != nil {
		return ctrl.Result{}, err
	}
	logger.V(1).Info("reconciled", "valkeyCluster", desired.Name)

	return ctrl.Result{RequeueAfter: requeueAfter}, nil
}

// ensureAuthSecret creates the auth Secret when it does not exist. It reports
// whether it created one: that is the only signal that a new password exists.
func (r *CacheReconciler) ensureAuthSecret(ctx context.Context, owner *cachev1alpha1.Cache) (bool, error) {
	secret := cachepkg.BuildAuthSecret(owner, rand.Text())
	if err := controllerutil.SetControllerReference(owner, secret, r.Scheme); err != nil {
		return false, err
	}

	if err := r.Create(ctx, secret); err != nil {
		if apierrors.IsAlreadyExists(err) {
			return false, nil
		}
		return false, err
	}
	// Apps must read the Secret again after this.
	logf.FromContext(ctx).Info("created the auth Secret", "secret", secret.Name)

	return true, nil
}

// applyMeshPolicies writes the linkerd objects that let clients reach the
// Valkey pods under the clusters' default inbound policy (deny). The
// authorizations go before the Servers, so a Server never exists without
// its authorization.
func (r *CacheReconciler) applyMeshPolicies(ctx context.Context, owner *cachev1alpha1.Cache) error {
	policies := cachepkg.BuildMeshPolicies(owner)
	metrics := cachepkg.BuildMetricsPolicies(owner, r.Scraper)
	for _, obj := range []client.Object{
		policies.Authentication,
		metrics.Authentication,
		policies.ClientPolicy,
		policies.BusPolicy,
		metrics.Policy,
		policies.ClientServer,
		policies.BusServer,
		metrics.Server,
	} {
		if _, err := r.apply(ctx, owner, obj); err != nil {
			return err
		}
	}

	return nil
}

// applyValkeyCluster applies the ValkeyCluster and returns the stored object
// from the API server response, with defaults, generation, and status. The
// informer cache can still hold the version before the apply.
func (r *CacheReconciler) applyValkeyCluster(ctx context.Context, owner *cachev1alpha1.Cache, desired *valkeyv1alpha1.ValkeyCluster, opts ...client.ApplyOption) (*valkeyv1alpha1.ValkeyCluster, error) {
	applied, err := r.apply(ctx, owner, desired, opts...)
	if err != nil {
		return nil, err
	}
	stored := &valkeyv1alpha1.ValkeyCluster{}
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(applied.Object, stored); err != nil {
		return nil, err
	}

	return stored, nil
}

func retryStaleWrite(ctx context.Context, err error) (ctrl.Result, error) {
	logf.FromContext(ctx).V(1).Info("an object changed since it was read; reading it again", "reason", err.Error())

	return ctrl.Result{RequeueAfter: staleWriteRecheckInterval}, nil
}

// apply writes obj with server-side apply and the Cache as its controller,
// and returns the stored object from the API server response. The API server
// and the CRDs default many fields; a read-modify-write would fight those
// defaults on every reconcile, and a merge patch would not remove fields that
// another writer added.
func (r *CacheReconciler) apply(ctx context.Context, owner *cachev1alpha1.Cache, obj client.Object, opts ...client.ApplyOption) (*unstructured.Unstructured, error) {
	gvk, err := apiutil.GVKForObject(obj, r.Scheme)
	if err != nil {
		return nil, err
	}
	obj.GetObjectKind().SetGroupVersionKind(gvk)
	if err := controllerutil.SetControllerReference(owner, obj, r.Scheme); err != nil {
		return nil, err
	}

	content, err := runtime.DefaultUnstructuredConverter.ToUnstructured(obj)
	if err != nil {
		return nil, err
	}
	applied := &unstructured.Unstructured{Object: content}
	// An apply configuration must not carry a status or a creation timestamp.
	// The converter omits both today; this keeps it so when a type changes.
	unstructured.RemoveNestedField(applied.Object, "status")
	unstructured.RemoveNestedField(applied.Object, "metadata", "creationTimestamp")

	opts = append([]client.ApplyOption{client.FieldOwner(fieldOwner), client.ForceOwnership}, opts...)
	if err := r.Apply(ctx, client.ApplyConfigurationFromUnstructured(applied), opts...); err != nil {
		return nil, err
	}

	return applied, nil
}

// SetupWithManager sets up the controller with the Manager. A Cache is
// reconciled again when its spec changes, not when the operator writes its
// status. Updates of the owned objects only matter when their spec generation
// or their status changes; metadata-only writes (for example managed fields
// after an apply) must not trigger another reconcile. Secrets are not watched.
func (r *CacheReconciler) SetupWithManager(mgr ctrl.Manager) error {
	generationChanged := builder.WithPredicates(predicate.GenerationChangedPredicate{})

	return ctrl.NewControllerManagedBy(mgr).
		For(&cachev1alpha1.Cache{}, generationChanged).
		Owns(&netv1.NetworkPolicy{}, generationChanged).
		Owns(&serverv1beta3.Server{}, generationChanged).
		Owns(&policyv1alpha1.MeshTLSAuthentication{}, generationChanged).
		Owns(&policyv1alpha1.AuthorizationPolicy{}, generationChanged).
		Owns(&policyv1alpha1.NetworkAuthentication{}, generationChanged).
		Owns(&valkeyv1alpha1.ValkeyCluster{}, builder.WithPredicates(valkeyClusterChanged())).
		Watches(&valkeyv1alpha1.ValkeyNode{}, handler.EnqueueRequestsFromMapFunc(valkeyObjectToCache),
			builder.WithPredicates(aclAppliedChanged())).
		Watches(&corev1.Pod{}, handler.EnqueueRequestsFromMapFunc(valkeyObjectToCache),
			builder.WithPredicates(meshProxyChanged())).
		Named("cache").
		Complete(r)
}

// valkeyObjectToCache maps a ValkeyNode or a Valkey pod to the Cache with the
// same name as its ValkeyCluster. The valkey-operator labels every node and
// pod with the cluster name, and the operator names the ValkeyCluster after
// the Cache.
func valkeyObjectToCache(_ context.Context, obj client.Object) []ctrl.Request {
	name, ok := obj.GetLabels()[cachepkg.ValkeyClusterLabel]
	if !ok {
		return nil
	}

	return []ctrl.Request{{NamespacedName: types.NamespacedName{Namespace: obj.GetNamespace(), Name: name}}}
}

// aclAppliedChanged lets a ValkeyNode event through when its ACLApplied
// condition changed. That is the event a staged password waits for; every
// other node change is the valkey-operator's business.
func aclAppliedChanged() predicate.Funcs {
	aclApplied := func(obj client.Object) *metav1.Condition {
		node, ok := obj.(*valkeyv1alpha1.ValkeyNode)
		if !ok {
			return nil
		}

		return meta.FindStatusCondition(node.Status.Conditions, valkeyv1alpha1.ValkeyNodeConditionACLApplied)
	}

	return predicate.Funcs{
		CreateFunc: func(e event.CreateEvent) bool { return aclApplied(e.Object) != nil },
		DeleteFunc: func(event.DeleteEvent) bool { return false },
		UpdateFunc: func(e event.UpdateEvent) bool {
			return !equality.Semantic.DeepEqual(aclApplied(e.ObjectOld), aclApplied(e.ObjectNew))
		},
	}
}

// meshProxyChanged lets a Valkey pod event through when a pod comes or goes,
// or when its proxy annotation, its valkey.io/cluster label, or its pod IPs
// change. Those events decide which pod IPs the bus exception lists. The map
// function enqueues the Caches of both the old and the new label.
func meshProxyChanged() predicate.Funcs {
	return predicate.Funcs{
		UpdateFunc: func(e event.UpdateEvent) bool {
			_, before := e.ObjectOld.GetAnnotations()[cachepkg.MeshProxyAnnotation]
			_, after := e.ObjectNew.GetAnnotations()[cachepkg.MeshProxyAnnotation]
			if before != after {
				return true
			}
			if e.ObjectOld.GetLabels()[cachepkg.ValkeyClusterLabel] != e.ObjectNew.GetLabels()[cachepkg.ValkeyClusterLabel] {
				return true
			}
			oldPod, ok := e.ObjectOld.(*corev1.Pod)
			if !ok {
				return true
			}
			newPod, ok := e.ObjectNew.(*corev1.Pod)
			if !ok {
				return true
			}

			return !equality.Semantic.DeepEqual(oldPod.Status.PodIPs, newPod.Status.PodIPs)
		},
	}
}

func valkeyClusterChanged() predicate.Funcs {
	return predicate.Funcs{
		UpdateFunc: func(e event.UpdateEvent) bool {
			oldCluster, ok := e.ObjectOld.(*valkeyv1alpha1.ValkeyCluster)
			if !ok {
				return true
			}
			newCluster, ok := e.ObjectNew.(*valkeyv1alpha1.ValkeyCluster)
			if !ok {
				return true
			}

			return oldCluster.Generation != newCluster.Generation ||
				!equality.Semantic.DeepEqual(oldCluster.Status, newCluster.Status)
		},
	}
}
