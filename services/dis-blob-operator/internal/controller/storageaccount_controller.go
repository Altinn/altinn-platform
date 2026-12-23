package controller

import (
	"context"
	"errors"
	"fmt"

	storagev1 "github.com/Azure/azure-service-operator/v2/api/storage/v20250601"
	"github.com/Azure/azure-service-operator/v2/pkg/common/annotations"
	"github.com/Azure/azure-service-operator/v2/pkg/genruntime"
	"k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/apiutil"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/predicate"

	blobv1alpha1 "github.com/Altinn/altinn-platform/services/dis-blob-operator/api/v1alpha1"
	"github.com/Altinn/altinn-platform/services/dis-blob-operator/internal/blob"
	"github.com/Altinn/altinn-platform/services/dis-blob-operator/internal/config"
)

const (
	// fieldOwner is the server-side apply field manager of this operator.
	fieldOwner = "dis-blob-operator"

	// storageAccountFinalizer keeps a deleted StorageAccount until
	// reconcileDelete has done the work that must come before the delete of
	// its ASO objects.
	storageAccountFinalizer = "blob.dis.altinn.cloud/finalizer"
)

// errNotControlled is the error of an ASO object that its DIS resource does
// not control. getControlled puts the kind of the DIS resource before it.
var errNotControlled = errors.New("does not control it")

// StorageAccountReconciler reconciles a StorageAccount object.
type StorageAccountReconciler struct {
	client.Client
	Scheme *runtime.Scheme
	Config config.OperatorConfig

	// APIReader reads from the API server, not from the cache.
	APIReader client.Reader
}

// +kubebuilder:rbac:groups=blob.dis.altinn.cloud,resources=storageaccounts,verbs=get;list;watch;patch
// +kubebuilder:rbac:groups=blob.dis.altinn.cloud,resources=storageaccounts/status,verbs=patch
// +kubebuilder:rbac:groups=blob.dis.altinn.cloud,resources=storageaccounts/finalizers,verbs=update
// +kubebuilder:rbac:groups=blob.dis.altinn.cloud,resources=blobcontainers,verbs=list;watch
// +kubebuilder:rbac:groups=storage.azure.com,resources=storageaccounts;storageaccountsblobservices,verbs=get;list;watch;create;patch

// Reconcile applies the ASO StorageAccount and StorageAccountsBlobService of
// a StorageAccount, and copies their Ready conditions to its status. Before
// the first apply, it adds a finalizer to the StorageAccount. When the
// StorageAccount is deleted, reconcileDelete writes the current reconcile
// policy to the ASO StorageAccount. It removes the finalizer when no
// BlobContainer refers to the StorageAccount. The owner references then
// delete the ASO objects, and the reconcile policy of the ASO StorageAccount
// decides if Azure keeps the storage account.
func (r *StorageAccountReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	var account blobv1alpha1.StorageAccount
	if err := r.Get(ctx, req.NamespacedName, &account); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}
	if !account.DeletionTimestamp.IsZero() {
		return ctrl.Result{}, r.reconcileDelete(ctx, &account)
	}
	// The patch does not change the generation, so storageAccountChanged
	// starts no new reconcile. This reconcile continues with the stored
	// object.
	if err := r.changeFinalizer(ctx, &account, controllerutil.AddFinalizer); err != nil {
		return ctrl.Result{}, fmt.Errorf("add the finalizer: %w", err)
	}

	// A foreign blob service stops the reconcile before the account apply.
	// Else Azure gets a storage account that the foreign blob service then
	// changes. The operator applies neither object, so both conditions show
	// the error.
	objectMeta := metav1.ObjectMeta{Name: account.Name, Namespace: account.Namespace}
	if _, err := getControlled(ctx, r.Client, r.Scheme, &account,
		&storagev1.StorageAccountsBlobService{ObjectMeta: objectMeta}); err != nil {
		return ctrl.Result{}, r.failed(ctx, &account, nil,
			applyFailed(blobv1alpha1.ConditionAccountReady, account.Generation, err),
			applyFailed(blobv1alpha1.ConditionBlobServiceReady, account.Generation, err), err)
	}

	asoAccount, err := r.applyStorageAccount(ctx, &account)
	if err != nil {
		return ctrl.Result{}, r.failed(ctx, &account, nil, applyFailed(blobv1alpha1.ConditionAccountReady,
			account.Generation, err), blobServiceReadyCondition(account.Generation, metav1.Condition{}, nil), err)
	}
	fields := accountFields(asoAccount)
	accountReady := asoReady(blobv1alpha1.ConditionAccountReady, ReasonAccountNotReady, account.Generation, asoAccount)

	service := blob.BuildBlobService(&account)
	if err := applyControlled(ctx, r.Client, r.Scheme, &account, service); err != nil {
		return ctrl.Result{}, r.failed(ctx, &account, fields, accountReady, applyFailed(
			blobv1alpha1.ConditionBlobServiceReady, account.Generation, err), err)
	}

	// The watches of the ASO objects bring the next reconcile when ASO
	// reports.
	return ctrl.Result{}, r.writeStatus(ctx, &account, fields, accountReady,
		blobServiceReadyCondition(account.Generation, accountReady, service))
}

// failed writes the conditions of an apply error and returns the error, so
// that the controller tries again with backoff.
func (r *StorageAccountReconciler) failed(
	ctx context.Context,
	account *blobv1alpha1.StorageAccount,
	fields func(*blobv1alpha1.StorageAccountStatus),
	accountReady, blobServiceReady metav1.Condition,
	err error,
) error {
	if statusErr := r.writeStatus(ctx, account, fields, accountReady, blobServiceReady); statusErr != nil {
		logf.FromContext(ctx).Error(statusErr, "Cannot write the apply error to the StorageAccount status")
	}

	return err
}

// reconcileDelete runs when the StorageAccount has a deletion timestamp. It
// writes the reconcile policy of the current deletionPolicy to the ASO
// StorageAccount. So ASO uses the current policy also when the delete comes
// before the reconcile of a changed deletionPolicy. Then it removes the
// finalizer, but not while a BlobContainer refers to the StorageAccount.
//
// The policy write comes first, so a later change of deletionPolicy reaches
// ASO while a BlobContainer or another finalizer keeps the StorageAccount.
func (r *StorageAccountReconciler) reconcileDelete(ctx context.Context, account *blobv1alpha1.StorageAccount) error {
	if err := r.writeReconcilePolicy(ctx, account); err != nil {
		return fmt.Errorf("write the reconcile policy before the delete: %w", err)
	}
	// Only another finalizer keeps the StorageAccount now. The API server
	// refuses a new finalizer, so the operator cannot stop the delete.
	if !controllerutil.ContainsFinalizer(account, storageAccountFinalizer) {
		return nil
	}

	// The read goes to the API server, because the result permits the delete
	// of data and the cache can miss a new BlobContainer. A BlobContainer
	// that is created after this read does not stop the delete.
	var containers blobv1alpha1.BlobContainerList
	if err := r.APIReader.List(ctx, &containers, client.InNamespace(account.Namespace)); err != nil {
		return fmt.Errorf("list the BlobContainer objects before the delete: %w", err)
	}
	if names := blob.ContainersOfAccount(account, containers.Items); len(names) > 0 {
		// The wait is not an error. The delete of a BlobContainer starts the
		// next reconcile.
		return r.writeDeleteWaits(ctx, account, names)
	}

	// The patch fails with a conflict when the StorageAccount changed after
	// the read. The next reconcile then writes the policy of the new spec.
	if err := r.changeFinalizer(ctx, account, controllerutil.RemoveFinalizer); client.IgnoreNotFound(err) != nil {
		return fmt.Errorf("remove the finalizer: %w", err)
	}

	return nil
}

// changeFinalizer adds or removes the finalizer with change, and patches the
// StorageAccount when the finalizers changed. With the optimistic lock, the
// patch fails with a conflict when the StorageAccount changed after the read.
// The patch sends only the finalizers, so it keeps the fields that this
// version of the operator does not know.
func (r *StorageAccountReconciler) changeFinalizer(
	ctx context.Context,
	account *blobv1alpha1.StorageAccount,
	change func(client.Object, string) bool,
) error {
	patch := client.MergeFromWithOptions(account.DeepCopy(), client.MergeFromWithOptimisticLock{})
	if !change(account, storageAccountFinalizer) {
		return nil
	}

	return r.Patch(ctx, account, patch)
}

// writeReconcilePolicy writes the reconcile policy of the builder output to
// the ASO StorageAccount, as the apply does, and makes sure that the stored
// object has it. The blob service keeps detach-on-delete. A missing ASO
// StorageAccount, or one that account does not control, gets no change and
// does not stop the delete.
func (r *StorageAccountReconciler) writeReconcilePolicy(ctx context.Context, account *blobv1alpha1.StorageAccount) error {
	asoAccount := &storagev1.StorageAccount{ObjectMeta: metav1.ObjectMeta{Name: account.Name, Namespace: account.Namespace}}
	found, err := getControlled(ctx, r.Client, r.Scheme, account, asoAccount)
	switch {
	case errors.Is(err, errNotControlled):
		logf.FromContext(ctx).Info("The delete does not change an ASO StorageAccount that the StorageAccount does not control")
		return nil
	case err != nil:
		return err
	case !found:
		return nil
	}

	desired, err := r.desiredStorageAccount(ctx, account)
	if err != nil {
		return err
	}
	policy := desired.Annotations[annotations.ReconcilePolicy]

	// With the optimistic lock, the patch fails when the cache holds an old
	// version. So the patch changes the version that the check above read.
	patch := client.MergeFromWithOptions(asoAccount.DeepCopy(), client.MergeFromWithOptimisticLock{})
	metav1.SetMetaDataAnnotation(&asoAccount.ObjectMeta, annotations.ReconcilePolicy, policy)
	if err := r.Patch(ctx, asoAccount, patch, client.FieldOwner(fieldOwner)); err != nil {
		return client.IgnoreNotFound(err)
	}
	// The patch response is the stored object.
	if stored := asoAccount.Annotations[annotations.ReconcilePolicy]; stored != policy {
		return fmt.Errorf("the ASO StorageAccount has the reconcile policy %q, not %q", stored, policy)
	}
	logf.FromContext(ctx).Info("The ASO StorageAccount has the reconcile policy for the delete", "reconcilePolicy", policy)

	return nil
}

// desiredStorageAccount returns the builder output for account: the ASO
// StorageAccount with the redundancy of the spec or of the configuration,
// and the final tags.
func (r *StorageAccountReconciler) desiredStorageAccount(
	ctx context.Context,
	account *blobv1alpha1.StorageAccount,
) (*storagev1.StorageAccount, error) {
	redundancy := account.Spec.Redundancy
	if redundancy == "" {
		redundancy = r.Config.DefaultRedundancy
	}
	tags, dropped := blob.Tags(account, r.Config.BaseTags)
	if len(dropped) > 0 {
		logf.FromContext(ctx).Info("Platform tags replace team tags with the same key", "droppedKeys", dropped)
	}

	return blob.BuildStorageAccount(account, &r.Config, redundancy, tags)
}

// applyStorageAccount applies the ASO StorageAccount and returns the stored
// object with its status. An ASO StorageAccount that exists is the record of
// the settings that the operator must not change. So the operator keeps its
// Azure name, owner and location, also when the configuration changed. It
// keeps the SKU when spec.redundancy is empty. A set spec.redundancy cannot
// change, so it is a record too. ASO refuses a change of the Azure name or
// the owner.
func (r *StorageAccountReconciler) applyStorageAccount(
	ctx context.Context,
	account *blobv1alpha1.StorageAccount,
) (*storagev1.StorageAccount, error) {
	current := storagev1.StorageAccount{ObjectMeta: metav1.ObjectMeta{Name: account.Name, Namespace: account.Namespace}}
	found, err := getControlled(ctx, r.Client, r.Scheme, account, &current)
	if err != nil {
		return nil, err
	}

	desired, err := r.desiredStorageAccount(ctx, account)
	if err != nil {
		return nil, err
	}
	switch {
	case found:
		desired.Spec.AzureName = current.Spec.AzureName
		desired.Spec.Owner = current.Spec.Owner
		if current.Spec.Location != nil {
			desired.Spec.Location = current.Spec.Location
		}
		if current.Spec.Sku != nil && account.Spec.Redundancy == "" {
			desired.Spec.Sku = current.Spec.Sku
		}
	case account.Status.AzureName != "" && account.Status.AzureName != desired.Spec.AzureName:
		// The ASO StorageAccount is missing, for example after a delete by
		// hand, and the configuration gives another name now. A new ASO
		// StorageAccount makes a second storage account in Azure.
		return nil, fmt.Errorf("the ASO StorageAccount of storage account %s is missing, and the configuration "+
			"now gives the name %s. The operator does not create a second storage account",
			account.Status.AzureName, desired.Spec.AzureName)
	}

	return desired, applyControlled(ctx, r.Client, r.Scheme, account, desired)
}

// getControlled reads the stored version of obj, found by the name and
// namespace of obj, into obj. It returns false when the object does not
// exist. An object that owner does not control gives errNotControlled: the
// operator does not adopt an ASO object that a team created by hand.
func getControlled(ctx context.Context, c client.Reader, scheme *runtime.Scheme, owner, obj client.Object) (bool, error) {
	switch err := c.Get(ctx, client.ObjectKeyFromObject(obj), obj); {
	case apierrors.IsNotFound(err):
		return false, nil
	case err != nil:
		return false, err
	case !metav1.IsControlledBy(obj, owner):
		gvk, _ := apiutil.GVKForObject(obj, scheme)
		ownerGVK, _ := apiutil.GVKForObject(owner, scheme)
		return false, fmt.Errorf("%s %s exists and this %s %w", gvk.GroupKind(), obj.GetName(), ownerGVK.Kind,
			errNotControlled)
	}

	return true, nil
}

// applyControlled writes obj with server-side apply and owner as its
// controller, and copies the stored object, status included, to obj.
// Server-side apply also changes the reconcile policy when the deletion
// policy changes, and it keeps the annotations that ASO writes.
func applyControlled(ctx context.Context, c client.Client, scheme *runtime.Scheme, owner, obj client.Object) error {
	gvk, err := apiutil.GVKForObject(obj, scheme)
	if err != nil {
		return err
	}
	// With ForceOwnership, the apply adopts an object that a team created by
	// hand. So each apply first makes sure that owner controls obj.
	existing, err := scheme.New(gvk)
	if err != nil {
		return err
	}
	stored, ok := existing.(client.Object)
	if !ok {
		return fmt.Errorf("%s is not a Kubernetes object", gvk.Kind)
	}
	stored.SetName(obj.GetName())
	stored.SetNamespace(obj.GetNamespace())
	if _, err := getControlled(ctx, c, scheme, owner, stored); err != nil {
		return err
	}
	if err := controllerutil.SetControllerReference(owner, obj, scheme); err != nil {
		return err
	}
	obj.GetObjectKind().SetGroupVersionKind(gvk)

	content, err := runtime.DefaultUnstructuredConverter.ToUnstructured(obj)
	if err != nil {
		return err
	}
	applied := &unstructured.Unstructured{Object: content}
	unstructured.RemoveNestedField(applied.Object, "status")
	unstructured.RemoveNestedField(applied.Object, "metadata", "creationTimestamp")
	if err := c.Apply(ctx, client.ApplyConfigurationFromUnstructured(applied),
		client.FieldOwner(fieldOwner), client.ForceOwnership); err != nil {
		return err
	}

	// The apply response is the stored object. The informer cache can still
	// hold the version before the apply.
	return runtime.DefaultUnstructuredConverter.FromUnstructured(applied.Object, obj)
}

// SetupWithManager sets up the controller with the Manager. A StorageAccount
// is reconciled again when storageAccountChanged passes the event. An ASO
// object reconciles its StorageAccount when asoResourceChanged passes the
// event. A BlobContainer reconciles the StorageAccount of spec.account.name
// when it is gone.
func (r *StorageAccountReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&blobv1alpha1.StorageAccount{}, builder.WithPredicates(storageAccountChanged())).
		Owns(&storagev1.StorageAccount{}, builder.WithPredicates(asoResourceChanged())).
		Owns(&storagev1.StorageAccountsBlobService{}, builder.WithPredicates(asoResourceChanged())).
		Watches(&blobv1alpha1.BlobContainer{}, handler.EnqueueRequestsFromMapFunc(accountOfContainer),
			builder.WithPredicates(blobContainerGone())).
		Named("storageaccount").
		Complete(r)
}

// accountOfContainer returns a request for the StorageAccount that the
// BlobContainer obj refers to.
func accountOfContainer(_ context.Context, obj client.Object) []ctrl.Request {
	container, ok := obj.(*blobv1alpha1.BlobContainer)
	if !ok {
		return nil
	}

	return []ctrl.Request{{NamespacedName: client.ObjectKey{
		Namespace: container.Namespace, Name: container.Spec.Account.Name,
	}}}
}

// blobContainerGone passes only the event that a BlobContainer is gone. No
// other event can end the wait of a deleted StorageAccount:
// spec.account.name cannot change, and a BlobContainer with a deletion
// timestamp still stops the delete.
func blobContainerGone() predicate.Funcs {
	return predicate.Funcs{
		CreateFunc:  func(event.CreateEvent) bool { return false },
		UpdateFunc:  func(event.UpdateEvent) bool { return false },
		DeleteFunc:  func(event.DeleteEvent) bool { return true },
		GenericFunc: func(event.GenericEvent) bool { return false },
	}
}

// storageAccountChanged passes an update of a StorageAccount only when its
// generation changed. So a write of the status or of the finalizer starts no
// reconcile. A change of the spec changes the generation. The API server also
// adds one to the generation when it sets the deletion timestamp, so a delete
// starts a reconcile too.
func storageAccountChanged() predicate.Predicate {
	return predicate.GenerationChangedPredicate{}
}

// asoResourceChanged passes an update of an ASO object only when its
// generation, its controller, its reconcile policy or its status changed.
// ASO also writes other metadata, for example the poller annotation at the
// start and at the end of a long Azure operation. Without this filter, each
// of these writes starts a reconcile and an apply.
func asoResourceChanged() predicate.Funcs {
	return predicate.Funcs{
		UpdateFunc: func(e event.UpdateEvent) bool {
			oldObj, ok := e.ObjectOld.(genruntime.ARMMetaObject)
			if !ok {
				return true
			}
			newObj, ok := e.ObjectNew.(genruntime.ARMMetaObject)
			if !ok {
				return true
			}

			return oldObj.GetGeneration() != newObj.GetGeneration() ||
				oldObj.GetAnnotations()[annotations.ReconcilePolicy] != newObj.GetAnnotations()[annotations.ReconcilePolicy] ||
				!equality.Semantic.DeepEqual(metav1.GetControllerOf(oldObj), metav1.GetControllerOf(newObj)) ||
				!equality.Semantic.DeepEqual(oldObj.GetStatus(), newObj.GetStatus())
		},
	}
}
