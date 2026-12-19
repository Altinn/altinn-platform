package controller

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/version"
	"sigs.k8s.io/controller-runtime/pkg/client"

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
)

// minValkeyOperatorVersion is the first valkey-operator that reads
// spec.acl.users, spec.replicasPerShard, and spec.podMetadata.
var minValkeyOperatorVersion = version.MustParseSemantic("v0.10.0")

// errSpecPruned means the API server would not store the ValkeyCluster as the
// operator applies it. The operator does not apply it then.
var errSpecPruned = errors.New("the API server would not keep the ValkeyCluster users, replicas, or pod annotations as applied")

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
	if err := r.APIReader.Get(ctx, key, &deployment); err != nil {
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
