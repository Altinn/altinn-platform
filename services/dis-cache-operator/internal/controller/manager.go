package controller

import (
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/selection"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"

	cachepkg "github.com/Altinn/altinn-platform/services/dis-cache-operator/internal/cache"
)

// ManagerOptions returns the manager options that the RBAC rules of the
// operator depend on: what the client reads uncached and which pods the
// cache holds.
func ManagerOptions(scheme *runtime.Scheme) ctrl.Options {
	return ctrl.Options{
		Scheme: scheme,
		// The operator only creates Secrets. Without this, a future read
		// would start an informer that lists every Secret in the cluster.
		// It reads one Deployment, rarely, and may not list Deployments.
		Client: client.Options{
			Cache: &client.CacheOptions{DisableFor: []client.Object{&corev1.Secret{}, &appsv1.Deployment{}}},
		},
		Cache: cache.Options{
			ByObject: map[client.Object]cache.ByObject{
				&corev1.Pod{}: {Label: valkeyPodSelector()},
			},
		},
	}
}

// valkeyPodSelector selects the pods the valkey-operator labels with their
// ValkeyCluster.
func valkeyPodSelector() labels.Selector {
	requirement, err := labels.NewRequirement(cachepkg.ValkeyClusterLabel, selection.Exists, nil)
	if err != nil {
		panic(err)
	}

	return labels.NewSelector().Add(*requirement)
}
