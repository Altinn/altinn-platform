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

// StorageAccountReconciler reconciles a StorageAccount object.
type StorageAccountReconciler struct {
	client.Client
	Scheme *runtime.Scheme
	// Config is the operator configuration. The reconciler does not use it
	// yet.
	Config config.OperatorConfig
}

// +kubebuilder:rbac:groups=blob.dis.altinn.cloud,resources=storageaccounts,verbs=get;list;watch

// Reconcile reads the StorageAccount and returns. It does not create Azure
// resources or write the status yet.
func (r *StorageAccountReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	var account blobv1alpha1.StorageAccount
	if err := r.Get(ctx, req.NamespacedName, &account); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}

	logf.FromContext(ctx).V(1).Info("Reconcile is not implemented yet", "generation", account.Generation)

	return ctrl.Result{}, nil
}

// SetupWithManager sets up the controller with the Manager.
func (r *StorageAccountReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&blobv1alpha1.StorageAccount{}).
		Named("storageaccount").
		Complete(r)
}
