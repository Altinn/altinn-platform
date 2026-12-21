package controller

import (
	"context"
	"errors"
	"maps"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/predicate"

	"github.com/Altinn/altinn-platform/services/dis-blob-operator/internal/blob"
	"github.com/Altinn/altinn-platform/services/dis-blob-operator/internal/config"
)

// notManagedRecheck is the time after which the operator reads a quota
// without the managed-by label again. The cache holds only managed quotas, so
// the delete of the other quota starts no reconcile.
const notManagedRecheck = 10 * time.Minute

// errNotManaged is the error of a quota that exists without the managed-by
// label.
var errNotManaged = errors.New("the quota exists without the managed-by label")

// NamespaceReconciler keeps the ResourceQuota dis-blob in every product
// namespace. The quota limits the number of StorageAccounts.
type NamespaceReconciler struct {
	client.Client
	// APIReader reads from the API server, not from the cache.
	APIReader client.Reader
	Config    config.OperatorConfig
}

// +kubebuilder:rbac:groups="",resources=namespaces,verbs=list;watch
// +kubebuilder:rbac:groups="",resources=resourcequotas,verbs=list;watch;create
// +kubebuilder:rbac:groups="",resources=resourcequotas,resourceNames=dis-blob,verbs=get;update

// Reconcile creates or updates the quota of a product namespace, so the API
// server limits the StorageAccounts from the first one. The operator owns the
// spec.hard of the quota and sets back each change to it. It keeps the labels
// of others. A quota with the same name and without the managed-by label
// belongs to someone else. The operator does not change it and logs that.
// It reads the quota again after notManagedRecheck. So it creates its own
// quota when the owner deletes the other quota.
func (r *NamespaceReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	if !blob.IsProductNamespace(req.Name) {
		return ctrl.Result{}, nil
	}
	var namespace corev1.Namespace
	if err := r.Get(ctx, client.ObjectKey{Name: req.Name}, &namespace); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}
	// The deletion of the namespace deletes the quota.
	if !namespace.DeletionTimestamp.IsZero() {
		return ctrl.Result{}, nil
	}

	want, err := blob.BuildResourceQuota(namespace.Name, r.Config.MaxAccountsPerNamespace)
	if err != nil {
		return ctrl.Result{}, err
	}
	quota := &corev1.ResourceQuota{ObjectMeta: metav1.ObjectMeta{Name: want.Name, Namespace: want.Namespace}}
	_, err = controllerutil.CreateOrUpdate(ctx, r.Client, quota, func() error {
		if quota.ResourceVersion != "" && !managed(quota) {
			return errNotManaged
		}
		if quota.Labels == nil {
			quota.Labels = map[string]string{}
		}
		maps.Copy(quota.Labels, want.Labels)
		quota.Spec.Hard = want.Spec.Hard
		return nil
	})
	if apierrors.IsAlreadyExists(err) {
		err = r.checkManaged(ctx, quota, err)
	}
	if errors.Is(err, errNotManaged) {
		logf.FromContext(ctx).Info("Skipped a quota without the managed-by label",
			"resourceQuota", quota.Name, "label", blob.ManagedByLabel+"="+blob.ManagedByValue)
		return ctrl.Result{RequeueAfter: notManagedRecheck}, nil
	}

	return ctrl.Result{}, err
}

// checkManaged handles the AlreadyExists error of a Create. The cache holds
// only the managed quotas, so a quota without the managed-by label gives
// NotFound in the cache and AlreadyExists on the Create. The cache can also
// be behind the Create of the last reconcile. So checkManaged reads the quota
// from the API server. It returns errNotManaged for a quota without the
// label. For a managed quota, it returns err, and the next try finds the
// quota in the cache.
func (r *NamespaceReconciler) checkManaged(ctx context.Context, quota *corev1.ResourceQuota, err error) error {
	stored := &corev1.ResourceQuota{}
	if readErr := r.APIReader.Get(ctx, client.ObjectKeyFromObject(quota), stored); readErr != nil {
		return readErr
	}
	if managed(stored) {
		return err
	}

	return errNotManaged
}

func managed(obj client.Object) bool {
	return obj.GetLabels()[blob.ManagedByLabel] == blob.ManagedByValue
}

// SetupWithManager sets up the controller with the Manager. A product
// namespace is reconciled when it is created, and when its managed quota
// changes or goes. At start-up every namespace comes as a create event, so a
// new limit reaches every product namespace.
func (r *NamespaceReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&corev1.Namespace{}, builder.WithPredicates(productNamespaceCreated())).
		Watches(&corev1.ResourceQuota{}, handler.EnqueueRequestsFromMapFunc(namespaceOf),
			builder.WithPredicates(predicate.NewPredicateFuncs(managed))).
		Named("namespace").
		Complete(r)
}

// namespaceOf maps an object to its namespace.
func namespaceOf(_ context.Context, obj client.Object) []ctrl.Request {
	return []ctrl.Request{{NamespacedName: client.ObjectKey{Name: obj.GetNamespace()}}}
}

// productNamespaceCreated passes only the create event of a product
// namespace. The name of a namespace cannot change, so an update cannot make
// a namespace a product namespace. The deletion of a namespace deletes its
// quota.
func productNamespaceCreated() predicate.Funcs {
	return predicate.Funcs{
		CreateFunc:  func(e event.CreateEvent) bool { return blob.IsProductNamespace(e.Object.GetName()) },
		UpdateFunc:  func(event.UpdateEvent) bool { return false },
		DeleteFunc:  func(event.DeleteEvent) bool { return false },
		GenericFunc: func(event.GenericEvent) bool { return false },
	}
}
