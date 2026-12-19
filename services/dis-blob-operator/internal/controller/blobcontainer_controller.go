package controller

import (
	"context"

	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	logf "sigs.k8s.io/controller-runtime/pkg/log"

	blobv1alpha1 "github.com/Altinn/altinn-platform/services/dis-blob-operator/api/v1alpha1"
	"github.com/Altinn/altinn-platform/services/dis-blob-operator/internal/config"
)

// BlobContainerReconciler reconciles a BlobContainer object.
type BlobContainerReconciler struct {
	client.Client
	Scheme *runtime.Scheme
	// Config is the operator configuration. The reconciler does not use it
	// yet.
	Config config.OperatorConfig
}

// +kubebuilder:rbac:groups=blob.dis.altinn.cloud,resources=blobcontainers,verbs=get;list;watch

// Reconcile reads the BlobContainer and returns. It does not create Azure
// resources or write the status yet.
func (r *BlobContainerReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	var container blobv1alpha1.BlobContainer
	if err := r.Get(ctx, req.NamespacedName, &container); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}

	logf.FromContext(ctx).V(1).Info("Reconcile is not implemented yet", "generation", container.Generation)

	return ctrl.Result{}, nil
}

// SetupWithManager sets up the controller with the Manager.
func (r *BlobContainerReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&blobv1alpha1.BlobContainer{}).
		Named("blobcontainer").
		Complete(r)
}
