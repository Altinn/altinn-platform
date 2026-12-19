package controller

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/version"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/apiutil"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	cachev1alpha1 "github.com/Altinn/altinn-platform/services/dis-cache-operator/api/v1alpha1"
	cachepkg "github.com/Altinn/altinn-platform/services/dis-cache-operator/internal/cache"
)

const (
	// valkeyOperatorDeployment is the Deployment of the valkey-operator Helm
	// release on the clusters.
	valkeyOperatorDeployment = "valkey-operator"
	// valkeyOperatorVersionLabel holds the operator version on that
	// Deployment. The chart sets it from the image tag.
	valkeyOperatorVersionLabel = "app.kubernetes.io/version"
	// upstreamRecheckInterval is how often the operator looks again at an
	// upstream that is too old. Nothing it watches changes when the
	// valkey-operator is upgraded.
	upstreamRecheckInterval = time.Minute
	// foreignObjectRecheckInterval is how often the operator looks again at a
	// Cache that reports ForeignObject.
	foreignObjectRecheckInterval = time.Minute
	// staleWriteRecheckInterval is how soon the operator reads again after a
	// write failed because the object changed since it was read.
	staleWriteRecheckInterval = time.Second
)

// minValkeyOperatorVersion is the first valkey-operator that reads
// spec.acl.users, spec.replicasPerShard, and spec.podMetadata.
var minValkeyOperatorVersion = version.MustParseSemantic("v0.10.0")

// errSpecPruned means the API server would not store the ValkeyCluster as the
// operator applies it. The operator does not apply it then.
var errSpecPruned = errors.New("the API server would not keep the ValkeyCluster users, replicas, or pod annotations as applied")

// errForeignObject means an object with the name of a transitional bus object
// exists and is not controlled by the Cache. The operator neither changes nor
// deletes it, and looks again after foreignObjectRecheckInterval: nothing it
// watches changes when someone deletes the object.
var errForeignObject = errors.New("the object exists and is not controlled by this Cache; the operator neither changes nor deletes it")

// valkeyOperatorBlocker returns why the running valkey-operator cannot take
// a ValkeyCluster in the form this operator writes, or "" when it can.
//
// Helm applies the new CRDs before the new operator pod takes over. In that
// window the API server accepts spec.acl.users and spec.replicasPerShard, and
// the old operator reads neither: it would run Valkey with no replicas and an
// open default user. The Deployment shows which version runs: its version
// label changes with the upgrade, and the rollout status shows when no older
// pod is left. The chart sets the label from image.tag, so an image.tag that
// names another version misleads this check.
func (r *CacheReconciler) valkeyOperatorBlocker(ctx context.Context) (string, error) {
	var deployment appsv1.Deployment
	key := types.NamespacedName{Namespace: cachepkg.OperatorNamespace, Name: valkeyOperatorDeployment}
	if err := r.Get(ctx, key, &deployment); err != nil {
		if apierrors.IsNotFound(err) {
			return fmt.Sprintf("the valkey-operator Deployment %s does not exist", key), nil
		}
		return "", err
	}

	label := deployment.Labels[valkeyOperatorVersionLabel]
	running, err := version.ParseSemantic(label)
	if err != nil || running.LessThan(minValkeyOperatorVersion) {
		return fmt.Sprintf("the valkey-operator is version %q; this operator needs v%s or later", label, minValkeyOperatorVersion), nil
	}
	if !rolledOut(&deployment) {
		return "the valkey-operator Deployment still runs pods of the previous version", nil
	}
	left, err := r.terminatingPodsLeft(ctx, &deployment)
	if err != nil {
		return "", err
	}
	if left {
		return "the valkey-operator Deployment still has a terminating pod", nil
	}

	return "", nil
}

// rolledOut reports whether every pod of the Deployment that is not
// terminating runs its current template. Status.Replicas does not count a
// terminating pod.
func rolledOut(deployment *appsv1.Deployment) bool {
	replicas := deploymentReplicas(deployment)
	status := deployment.Status

	return status.ObservedGeneration >= deployment.Generation &&
		status.UpdatedReplicas == replicas && status.Replicas == replicas && status.AvailableReplicas == replicas
}

func deploymentReplicas(deployment *appsv1.Deployment) int32 {
	if deployment.Spec.Replicas == nil {
		return 1
	}

	return *deployment.Spec.Replicas
}

// terminatingPodsLeft reports whether the Deployment may still have a
// terminating pod. An old pod can hold the leader lease until it is gone.
// Without a TerminatingReplicas count from the API server, the count is
// unknown, and the pods of the Deployment tell. A pod that has finished
// (Succeeded or Failed, for example after an eviction) runs no container and
// stays until the pod garbage collector removes it, so it does not count.
// Of the other pods none may be terminating, and their number must be the
// replica count.
func (r *CacheReconciler) terminatingPodsLeft(ctx context.Context, deployment *appsv1.Deployment) (bool, error) {
	if terminating := deployment.Status.TerminatingReplicas; terminating != nil {
		return *terminating != 0, nil
	}
	selector, err := metav1.LabelSelectorAsSelector(deployment.Spec.Selector)
	if err != nil {
		return false, err
	}
	var pods corev1.PodList
	if err := r.APIReader.List(ctx, &pods, client.InNamespace(deployment.Namespace),
		client.MatchingLabelsSelector{Selector: selector}); err != nil {
		return false, err
	}

	running := 0
	for _, pod := range pods.Items {
		if pod.Status.Phase == corev1.PodSucceeded || pod.Status.Phase == corev1.PodFailed {
			continue
		}
		if pod.DeletionTimestamp != nil {
			return true, nil
		}
		running++
	}

	return running != int(deploymentReplicas(deployment)), nil
}

// schemaRejection wraps the error of an apply that the API server refused
// because the ValkeyCluster CRD does not declare a field. Server-side apply
// builds a typed patch from the CRD schema, and a field the schema lacks
// fails that step before any pruning.
func schemaRejection(err error) error {
	if !strings.Contains(err.Error(), "field not declared in schema") {
		return nil
	}

	return fmt.Errorf("the ValkeyCluster CRD lacks a field this operator sets; it needs the CRDs of valkey-operator v%s or later: %w",
		minValkeyOperatorVersion, err)
}

// reconcileUnmeshedBusPolicies keeps the cluster bus port open to the Valkey
// pods without a proxy while the cluster has any. When the pods roll into the
// mesh, the pods that still run without a proxy must reach the meshed ones on
// the bus port: the primary sends its failover vote there, and the roll of
// the primary waits for that failover. The exception names the pod IPs of
// those pods. Once no such pod has an IP, the objects are deleted.
func (r *CacheReconciler) reconcileUnmeshedBusPolicies(ctx context.Context, cache *cachev1alpha1.Cache) error {
	podIPs, err := r.unmeshedValkeyPodIPs(ctx, cache)
	if err != nil {
		return err
	}
	policies := cachepkg.BuildUnmeshedBusPolicies(cache, podIPs)
	objects := []client.Object{policies.Authentication, policies.Policy}

	if len(policies.Authentication.Spec.Networks) > 0 {
		// One foreign object stops both writes. A policy of this Cache would
		// bind the bus Server to a foreign authentication of the same name,
		// so it is deleted.
		existing := make([]client.Object, len(objects))
		var foreign []error
		foreignAuthentication := false
		for i, obj := range objects {
			var err error
			existing[i], err = r.readControlled(ctx, cache, obj)
			switch {
			case errors.Is(err, errForeignObject):
				foreign = append(foreign, err)
				foreignAuthentication = foreignAuthentication || obj == policies.Authentication
			case err != nil:
				return err
			}
		}
		if foreignAuthentication && existing[1] != nil {
			if err := r.deleteRead(ctx, existing[1]); err != nil {
				return err
			}
		}
		if len(foreign) > 0 {
			return errors.Join(foreign...)
		}
		// The writes carry what was read: a Create fails when another
		// object took the name since, and the apply of the resourceVersion
		// fails when the object changed or was replaced.
		for i, obj := range objects {
			if existing[i] == nil {
				if err := controllerutil.SetControllerReference(cache, obj, r.Scheme); err != nil {
					return err
				}
				if err := r.Create(ctx, obj, client.FieldOwner(fieldOwner)); err != nil {
					return err
				}
				continue
			}
			obj.SetResourceVersion(existing[i].GetResourceVersion())
			if _, err := r.apply(ctx, cache, obj); err != nil {
				return err
			}
		}
		return nil
	}

	// An object of another owner is reported, not deleted: it can be a
	// hand-applied exception that still admits more than the Valkey pods.
	var foreign []error
	for _, obj := range slices.Backward(objects) {
		existing, err := r.readControlled(ctx, cache, obj)
		switch {
		case errors.Is(err, errForeignObject):
			foreign = append(foreign, err)
			continue
		case err != nil:
			return err
		case existing == nil:
			continue
		}
		if err := r.deleteRead(ctx, existing); err != nil {
			return err
		}
	}

	return errors.Join(foreign...)
}

// deleteRead deletes the object as it was read. The preconditions keep the
// delete from hitting an object that replaced or changed it since.
func (r *CacheReconciler) deleteRead(ctx context.Context, existing client.Object) error {
	uid, resourceVersion := existing.GetUID(), existing.GetResourceVersion()

	return client.IgnoreNotFound(r.Delete(ctx, existing, client.Preconditions{UID: &uid, ResourceVersion: &resourceVersion}))
}

// readControlled reads the object with the name and kind of obj. It returns
// nil when there is none, and errForeignObject when the Cache is not its
// controller.
func (r *CacheReconciler) readControlled(ctx context.Context, cache *cachev1alpha1.Cache, obj client.Object) (client.Object, error) {
	existing, ok := obj.DeepCopyObject().(client.Object)
	if !ok {
		return nil, fmt.Errorf("%T is not a client.Object", obj)
	}
	// The preconditions of the write compare against this read, so a read
	// from the lagging cache would fail most writes during a roll.
	if err := r.APIReader.Get(ctx, client.ObjectKeyFromObject(obj), existing); err != nil {
		return nil, client.IgnoreNotFound(err)
	}
	if metav1.IsControlledBy(existing, cache) {
		return existing, nil
	}
	gvk, err := apiutil.GVKForObject(obj, r.Scheme)
	if err != nil {
		return nil, err
	}

	return nil, fmt.Errorf("%w: %s %s/%s", errForeignObject, gvk.Kind, existing.GetNamespace(), existing.GetName())
}

// unmeshedValkeyPodIPs returns the pod IPs of the Valkey pods of the Cache
// that run without the linkerd proxy.
func (r *CacheReconciler) unmeshedValkeyPodIPs(ctx context.Context, cache *cachev1alpha1.Cache) ([]string, error) {
	var pods corev1.PodList
	if err := r.List(ctx, &pods, client.InNamespace(cache.Namespace),
		client.MatchingLabels{cachepkg.ValkeyClusterLabel: cachepkg.ValkeyClusterName(cache)}); err != nil {
		return nil, err
	}

	var podIPs []string
	for _, pod := range pods.Items {
		if _, meshed := pod.Annotations[cachepkg.MeshProxyAnnotation]; meshed {
			continue
		}
		for _, podIP := range pod.Status.PodIPs {
			podIPs = append(podIPs, podIP.IP)
		}
	}

	return podIPs, nil
}

// staleWrite reports whether a write failed because the object changed since
// it was read: a taken name, a resourceVersion conflict, a missing object for
// an apply with a UID, or a recreated object with another UID.
func staleWrite(err error) bool {
	if apierrors.IsConflict(err) || apierrors.IsAlreadyExists(err) {
		return true
	}
	var status apierrors.APIStatus
	if !apierrors.IsInvalid(err) || !errors.As(err, &status) || status.Status().Details == nil {
		return false
	}

	return slices.ContainsFunc(status.Status().Details.Causes, func(cause metav1.StatusCause) bool {
		return cause.Field == "metadata.uid"
	})
}
