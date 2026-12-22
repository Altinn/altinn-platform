package controller

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"time"

	storagev1 "github.com/Azure/azure-service-operator/v2/api/storage/v20250601"
	"k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/predicate"

	blobv1alpha1 "github.com/Altinn/altinn-platform/services/dis-blob-operator/api/v1alpha1"
	"github.com/Altinn/altinn-platform/services/dis-blob-operator/internal/blob"
	"github.com/Altinn/altinn-platform/services/dis-blob-operator/internal/config"
)

const (
	// blobContainerAccountField is the field index of spec.account.name on
	// BlobContainer objects.
	blobContainerAccountField = "spec.account.name"

	// conflictRetryInterval is the time after which a BlobContainer checks
	// again when another object has its container name, or when a foreign ASO
	// object is in the way. No watch tells it that the other object is gone.
	conflictRetryInterval = time.Minute
)

// Reasons of the BlobContainer conditions. The other reasons come from ASO,
// or they are the reasons of the StorageAccount conditions.
const (
	// ReasonAccountNotFound means that the StorageAccount of the container
	// does not exist.
	ReasonAccountNotFound = "AccountNotFound"
	// ReasonAccountDeleting means that the StorageAccount of the container
	// has a deletion timestamp.
	ReasonAccountDeleting = "AccountDeleting"
	// ReasonConflict means that another object has the container name in the
	// storage account.
	ReasonConflict = "Conflict"
	// ReasonContainerNotReady replaces an ASO reason of the container that is
	// not valid.
	ReasonContainerNotReady = "ContainerNotReady"
	// ReasonNoPrincipals is the reason of AccessReady when the container has
	// no principals.
	ReasonNoPrincipals = "NoPrincipals"
	// ReasonRoleAssignmentsNotSupported is the reason of AccessReady when the
	// container has principals. This version of the operator does not create
	// role assignments.
	ReasonRoleAssignmentsNotSupported = "RoleAssignmentsNotSupported"
)

// BlobContainerReconciler reconciles a BlobContainer object.
type BlobContainerReconciler struct {
	client.Client
	Scheme *runtime.Scheme
	// Config is the operator configuration. The reconciler does not use it
	// yet.
	Config config.OperatorConfig

	// apiReader reads from the API server, not from the cache.
	// SetupWithManager sets it.
	apiReader client.Reader
}

// +kubebuilder:rbac:groups=blob.dis.altinn.cloud,resources=blobcontainers,verbs=get;list;watch
// +kubebuilder:rbac:groups=blob.dis.altinn.cloud,resources=blobcontainers/status,verbs=patch
// +kubebuilder:rbac:groups=blob.dis.altinn.cloud,resources=blobcontainers/finalizers,verbs=update
// +kubebuilder:rbac:groups=blob.dis.altinn.cloud,resources=storageaccounts,verbs=get;list;watch
// +kubebuilder:rbac:groups=storage.azure.com,resources=storageaccountsblobservices,verbs=get;list;watch
// +kubebuilder:rbac:groups=storage.azure.com,resources=storageaccountsblobservicescontainers,verbs=get;list;watch;create;patch

// Reconcile applies the ASO StorageAccountsBlobServicesContainer of a
// BlobContainer when its StorageAccount is ready and no other object has the
// container name. It copies the Ready condition of the ASO container to
// ContainerReady. The BlobContainer has no finalizer yet. When it is deleted,
// the owner reference deletes the ASO container, and the reconcile policy of
// the ASO container decides if Azure keeps the container.
func (r *BlobContainerReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	var container blobv1alpha1.BlobContainer
	if err := r.Get(ctx, req.NamespacedName, &container); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}
	if !container.DeletionTimestamp.IsZero() {
		return ctrl.Result{}, nil
	}

	containerReady, fields, err := r.reconcileContainer(ctx, &container)
	statusErr := r.writeStatus(ctx, &container, fields, containerReady)
	// No watch reports that the object in the way is gone: a foreign ASO
	// object has no owner, and a BlobContainer event goes only to that
	// BlobContainer. So the reconciler checks again after a fixed time. The
	// condition has the message, so the error is not returned.
	foreign := errors.Is(err, errNotControlled)
	if statusErr == nil && (foreign || err == nil && containerReady.Reason == ReasonConflict) {
		return ctrl.Result{RequeueAfter: conflictRetryInterval}, nil
	}

	// The watches bring the next reconcile when the StorageAccount or the ASO
	// container changes. An error gives a retry with backoff.
	return ctrl.Result{}, errors.Join(err, statusErr)
}

// reconcileContainer applies the ASO container and returns ContainerReady and
// the function that sets the other status fields. A nil function keeps the
// status fields.
func (r *BlobContainerReconciler) reconcileContainer(
	ctx context.Context,
	container *blobv1alpha1.BlobContainer,
) (metav1.Condition, func(*blobv1alpha1.BlobContainerStatus), error) {
	account, waiting, err := r.readyAccount(ctx, container)
	if account == nil {
		return waiting, nil, err
	}

	// A container that controls its ASO container has the name. A foreign
	// ASO container with the name of the BlobContainer stops the reconcile.
	// The read goes to the API server: after a delete of the ASO container,
	// the cache can still show it, and the apply then creates a second ASO
	// object for the Azure container of another BlobContainer.
	asoContainer := blob.BuildBlobContainer(container)
	found, err := getControlled(ctx, r.apiReader, r.Scheme, container, asoContainer.DeepCopy())
	if errors.Is(err, errNotControlled) {
		return applyFailed(blobv1alpha1.ConditionContainerReady, container.Generation, err), noContainer, err
	}
	if err != nil {
		return applyFailed(blobv1alpha1.ConditionContainerReady, container.Generation, err), nil, err
	}
	if !found {
		holder, err := r.nameHolder(ctx, container)
		if err != nil {
			return applyFailed(blobv1alpha1.ConditionContainerReady, container.Generation, err), nil, err
		}
		if holder != "" {
			return newCondition(blobv1alpha1.ConditionContainerReady, container.Generation, metav1.ConditionFalse,
				ReasonConflict, shortened(fmt.Sprintf("%s has the container name %s in the StorageAccount %s",
					holder, asoContainer.Spec.AzureName, container.Spec.Account.Name))), noContainer, nil
		}
	}

	if err := applyControlled(ctx, r.Client, r.Scheme, container, asoContainer); err != nil {
		return applyFailed(blobv1alpha1.ConditionContainerReady, container.Generation, err), nil, err
	}

	return asoReady(blobv1alpha1.ConditionContainerReady, ReasonContainerNotReady, container.Generation, asoContainer),
		containerFields(account, asoContainer.Spec.AzureName), nil
}

// readyAccount returns the StorageAccount of container when it reports
// BlobServiceReady=True. Else it returns nil and the ContainerReady condition
// that tells why the container waits. The StorageAccount controller sets
// BlobServiceReady=True only when the StorageAccount controls the ASO blob
// service with its name. So the ASO container never gets a foreign owner.
func (r *BlobContainerReconciler) readyAccount(
	ctx context.Context,
	container *blobv1alpha1.BlobContainer,
) (*blobv1alpha1.StorageAccount, metav1.Condition, error) {
	name := container.Spec.Account.Name
	waiting := func(reason, message string) metav1.Condition {
		return newCondition(blobv1alpha1.ConditionContainerReady, container.Generation, metav1.ConditionFalse, reason,
			shortened(message))
	}

	account := &blobv1alpha1.StorageAccount{}
	switch err := r.Get(ctx, types.NamespacedName{Namespace: container.Namespace, Name: name}, account); {
	case apierrors.IsNotFound(err):
		return nil, waiting(ReasonAccountNotFound, "the StorageAccount "+name+" does not exist"), nil
	case err != nil:
		return nil, waiting(ReasonAccountNotReady, err.Error()), err
	case !account.DeletionTimestamp.IsZero():
		return nil, waiting(ReasonAccountDeleting, "the StorageAccount "+name+" has a deletion timestamp"), nil
	case !meta.IsStatusConditionTrue(account.Status.Conditions, string(blobv1alpha1.ConditionBlobServiceReady)):
		return nil, waiting(ReasonAccountNotReady, "the StorageAccount "+name+" does not report BlobServiceReady=True"), nil
	}

	// The StorageAccount status can be older than the ASO blob service. This
	// check also covers the time until the StorageAccount controller reports
	// a change of the blob service. The read goes to the API server, because
	// the cache can still show a blob service that was replaced.
	service := &storagev1.StorageAccountsBlobService{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: container.Namespace}}
	found, err := getControlled(ctx, r.apiReader, r.Scheme, account, service)
	if err == nil && !found {
		err = fmt.Errorf("the ASO blob service %s does not exist", name)
	}
	if err != nil {
		return nil, waiting(ReasonAccountNotReady, err.Error()), err
	}

	return account, metav1.Condition{}, nil
}

// nameHolder returns the object that has the Azure container name of
// container in its storage account, or "" when container can take the name.
// The rule gives the same result in each reconcile, also after a restart:
//
//  1. An ASO container with the owner and the Azure name has the name. When
//     container controls it, container has the name. The operator reads the
//     ASO containers from the API server, because the cache can miss an ASO
//     container that the last reconcile created. An ASO container that gives
//     its owner as an ARM ID does not count.
//  2. Else the oldest BlobContainer with the account and the Azure name gets
//     the name. The creation time decides, then the name. An older
//     BlobContainer that cannot apply its ASO container also keeps the name.
func (r *BlobContainerReconciler) nameHolder(ctx context.Context, container *blobv1alpha1.BlobContainer) (string, error) {
	account, azureName := container.Spec.Account.Name, blob.AzureContainerName(container)

	var asoContainers storagev1.StorageAccountsBlobServicesContainerList
	if err := r.apiReader.List(ctx, &asoContainers, client.InNamespace(container.Namespace)); err != nil {
		return "", err
	}
	holder := ""
	for i := range asoContainers.Items {
		aso := &asoContainers.Items[i]
		if aso.Spec.Owner == nil || aso.Spec.Owner.Name != account || cmp.Or(aso.Spec.AzureName, aso.Name) != azureName {
			continue
		}
		if aso.Name == container.Name && metav1.IsControlledBy(aso, container) {
			return "", nil
		}
		holder = "the ASO container " + aso.Name
		if owner := metav1.GetControllerOf(aso); owner != nil && owner.Kind == "BlobContainer" {
			holder = "the BlobContainer " + owner.Name
		}
	}
	if holder != "" {
		return holder, nil
	}

	var others blobv1alpha1.BlobContainerList
	if err := r.List(ctx, &others, client.InNamespace(container.Namespace),
		client.MatchingFields{blobContainerAccountField: account}); err != nil {
		return "", err
	}
	if oldest := oldestBefore(container, azureName, others.Items); oldest != nil {
		return "the BlobContainer " + oldest.Name, nil
	}

	return "", nil
}

// oldestBefore returns the oldest of others that has the Azure name
// azureName, has no deletion timestamp, and comes before container. It
// returns nil when there is no such BlobContainer. The list from the cache
// has no order, so the function compares all items. Then the message always
// names the BlobContainer that has the name.
func oldestBefore(
	container *blobv1alpha1.BlobContainer,
	azureName string,
	others []blobv1alpha1.BlobContainer,
) *blobv1alpha1.BlobContainer {
	var oldest *blobv1alpha1.BlobContainer
	for i := range others {
		other := &others[i]
		if other.UID != container.UID && other.DeletionTimestamp.IsZero() &&
			blob.AzureContainerName(other) == azureName && createdBefore(other, container) &&
			(oldest == nil || createdBefore(other, oldest)) {
			oldest = other
		}
	}

	return oldest
}

// noContainer clears the status fields of a BlobContainer that has no ASO
// container. The status must not show the Azure container of another object.
func noContainer(status *blobv1alpha1.BlobContainerStatus) {
	status.Name, status.ResourceID, status.URI = "", "", ""
}

// createdBefore reports whether a comes before b: by the creation time, and
// by the name when the creation time is the same.
func createdBefore(a, b *blobv1alpha1.BlobContainer) bool {
	if !a.CreationTimestamp.Equal(&b.CreationTimestamp) {
		return a.CreationTimestamp.Before(&b.CreationTimestamp)
	}

	return a.Name < b.Name
}

// containerFields sets the Azure name, the resource ID and the URI of the
// container. The resource ID and the URI come from the status of account.
// When a value of account is empty, the field is empty.
func containerFields(account *blobv1alpha1.StorageAccount, azureName string) func(*blobv1alpha1.BlobContainerStatus) {
	return func(status *blobv1alpha1.BlobContainerStatus) {
		status.Name = azureName
		// Each function returns "" with its error when a value is empty.
		status.ResourceID, _ = blob.ContainerResourceID(account.Status.ResourceID, azureName)
		status.URI, _ = blob.ContainerURI(account.Status.BlobEndpoint, azureName)
	}
}

// accessReadyCondition is True when container has no principals. This
// version of the operator does not create role assignments yet.
func accessReadyCondition(container *blobv1alpha1.BlobContainer) metav1.Condition {
	if container.Spec.Access == nil || len(container.Spec.Access.Principals) == 0 {
		return newCondition(blobv1alpha1.ConditionAccessReady, container.Generation, metav1.ConditionTrue,
			ReasonNoPrincipals, "the container has no principals")
	}

	return newCondition(blobv1alpha1.ConditionAccessReady, container.Generation, metav1.ConditionFalse,
		ReasonRoleAssignmentsNotSupported, "this version of the operator does not create role assignments yet, "+
			"so the principals get no role on the container")
}

// writeStatus sets ContainerReady, AccessReady and Ready, lets fields change
// the other status fields, and patches the status only when it changed. A nil
// fields keeps the other status fields.
func (r *BlobContainerReconciler) writeStatus(
	ctx context.Context,
	container *blobv1alpha1.BlobContainer,
	fields func(*blobv1alpha1.BlobContainerStatus),
	containerReady metav1.Condition,
) error {
	orig := container.DeepCopy()
	accessReady := accessReadyCondition(container)
	meta.SetStatusCondition(&container.Status.Conditions, containerReady)
	meta.SetStatusCondition(&container.Status.Conditions, accessReady)
	meta.SetStatusCondition(&container.Status.Conditions, readyCondition(container.Generation,
		"the container is ready", containerReady, accessReady))
	if fields != nil {
		fields(&container.Status)
	}
	container.Status.ObservedGeneration = container.Generation

	if equality.Semantic.DeepEqual(orig.Status, container.Status) {
		return nil
	}
	// A merge patch has no resourceVersion, so a write of the spec at the
	// same time does not cause a conflict.
	return r.Status().Patch(ctx, container, client.MergeFrom(orig))
}

// SetupWithManager adds the controller and the field index of
// spec.account.name to the Manager. A BlobContainer is reconciled again when its
// generation changes, when its ASO container changes, and when
// storageAccountStatusChanged passes an event of its StorageAccount.
func (r *BlobContainerReconciler) SetupWithManager(mgr ctrl.Manager) error {
	r.apiReader = mgr.GetAPIReader()
	if err := mgr.GetFieldIndexer().IndexField(context.Background(), &blobv1alpha1.BlobContainer{},
		blobContainerAccountField, func(obj client.Object) []string {
			container, ok := obj.(*blobv1alpha1.BlobContainer)
			if !ok {
				return nil
			}
			return []string{container.Spec.Account.Name}
		}); err != nil {
		return err
	}

	return ctrl.NewControllerManagedBy(mgr).
		For(&blobv1alpha1.BlobContainer{}, builder.WithPredicates(predicate.GenerationChangedPredicate{})).
		Owns(&storagev1.StorageAccountsBlobServicesContainer{}, builder.WithPredicates(asoResourceChanged())).
		Watches(&blobv1alpha1.StorageAccount{}, handler.EnqueueRequestsFromMapFunc(r.containersOfAccount),
			builder.WithPredicates(storageAccountStatusChanged())).
		Named("blobcontainer").
		Complete(r)
}

// containersOfAccount returns a request for each BlobContainer that refers to
// the StorageAccount obj.
func (r *BlobContainerReconciler) containersOfAccount(ctx context.Context, obj client.Object) []ctrl.Request {
	var containers blobv1alpha1.BlobContainerList
	if err := r.List(ctx, &containers, client.InNamespace(obj.GetNamespace()),
		client.MatchingFields{blobContainerAccountField: obj.GetName()}); err != nil {
		logf.FromContext(ctx).Error(err, "Cannot list the BlobContainer objects of a StorageAccount",
			"storageAccount", obj.GetName())
		return nil
	}
	requests := make([]ctrl.Request, 0, len(containers.Items))
	for i := range containers.Items {
		requests = append(requests, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(&containers.Items[i])})
	}

	return requests
}

// storageAccountStatusChanged passes an update of a StorageAccount only when
// its generation or its status changed. The generation also changes when the
// API server sets the deletion timestamp. A create and a delete always pass.
func storageAccountStatusChanged() predicate.Funcs {
	return predicate.Funcs{
		UpdateFunc: func(e event.UpdateEvent) bool {
			oldAccount, ok := e.ObjectOld.(*blobv1alpha1.StorageAccount)
			if !ok {
				return true
			}
			newAccount, ok := e.ObjectNew.(*blobv1alpha1.StorageAccount)
			if !ok {
				return true
			}

			return oldAccount.Generation != newAccount.Generation ||
				!equality.Semantic.DeepEqual(oldAccount.Status, newAccount.Status)
		},
	}
}
