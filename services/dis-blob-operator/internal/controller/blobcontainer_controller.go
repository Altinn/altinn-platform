package controller

import (
	"context"
	"errors"
	"fmt"
	"time"

	identityv1alpha1 "github.com/Altinn/altinn-platform/services/dis-identity-operator/api/v1alpha1"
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

// Reasons of the BlobContainer conditions. The other reasons come from ASO or
// from identityref, or they are the reasons of the StorageAccount conditions.
const (
	// ReasonAccountNotFound means that the StorageAccount of the container
	// does not exist.
	ReasonAccountNotFound = "AccountNotFound"
	// ReasonAccountDeleting means that the container has no ASO container and
	// gets none, because its StorageAccount has a deletion timestamp.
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
	// container has principals and each identity is ready. This version of the
	// operator does not create role assignments.
	ReasonRoleAssignmentsNotSupported = "RoleAssignmentsNotSupported"
)

// BlobContainerReconciler reconciles a BlobContainer object.
type BlobContainerReconciler struct {
	client.Client
	Scheme *runtime.Scheme
	// Config is the operator configuration. The reconciler does not use it
	// yet.
	Config config.OperatorConfig

	// APIReader reads from the API server, not from the cache.
	APIReader client.Reader
}

// +kubebuilder:rbac:groups=blob.dis.altinn.cloud,resources=blobcontainers,verbs=get;list;watch
// +kubebuilder:rbac:groups=blob.dis.altinn.cloud,resources=blobcontainers/status,verbs=patch
// +kubebuilder:rbac:groups=blob.dis.altinn.cloud,resources=blobcontainers/finalizers,verbs=update
// +kubebuilder:rbac:groups=blob.dis.altinn.cloud,resources=storageaccounts,verbs=get;list;watch
// +kubebuilder:rbac:groups=storage.azure.com,resources=storageaccountsblobservices,verbs=get;list;watch
// +kubebuilder:rbac:groups=storage.azure.com,resources=storageaccountsblobservicescontainers,verbs=get;list;watch;create;patch
// +kubebuilder:rbac:groups=application.dis.altinn.cloud,resources=applicationidentities,verbs=list;watch

// Reconcile creates the ASO StorageAccountsBlobServicesContainer of a
// BlobContainer when its StorageAccount is ready and no other object has the
// container name. Then it applies each change, also while the StorageAccount
// is not ready. It copies the Ready condition of the ASO container to
// ContainerReady. When the StorageAccount was deleted and declared again,
// ContainerReady waits for the new StorageAccount. AccessReady shows the
// identities that are not ready, and the ASO container does not wait for them.
// The BlobContainer has no finalizer yet. When it is deleted, the owner
// reference deletes the ASO container, and the reconcile policy of the ASO
// container decides if Azure keeps the container.
func (r *BlobContainerReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	// The read goes to the API server. writeStatus patches only the fields
	// that are different from this read. The cache can miss the status that the
	// last reconcile wrote. Then a field that gets its older value again is not
	// in the patch, and it stays wrong.
	var container blobv1alpha1.BlobContainer
	if err := r.APIReader.Get(ctx, req.NamespacedName, &container); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}
	if !container.DeletionTimestamp.IsZero() {
		return ctrl.Result{}, nil
	}

	containerReady, fields, err := r.reconcileContainer(ctx, &container)
	accessReady, accessErr := r.accessReadyCondition(ctx, &container)
	statusErr := r.writeStatus(ctx, &container, fields, containerReady, accessReady)
	// No watch reports that the object in the way is gone: a foreign ASO
	// object has no owner, and a BlobContainer event goes only to that
	// BlobContainer. So the reconciler checks again after a fixed time. The
	// condition has the message, so the error is not returned.
	foreign := errors.Is(err, errNotControlled)
	if accessErr == nil && statusErr == nil && (foreign || err == nil && containerReady.Reason == ReasonConflict) {
		return ctrl.Result{RequeueAfter: conflictRetryInterval}, nil
	}

	// The watches bring the next reconcile when the StorageAccount, the ASO
	// container or an ApplicationIdentity changes. An error gives a retry with
	// backoff.
	return ctrl.Result{}, errors.Join(err, accessErr, statusErr)
}

// reconcileContainer applies the ASO container and returns ContainerReady and
// the function that sets the other status fields. A nil function keeps the
// status fields.
func (r *BlobContainerReconciler) reconcileContainer(
	ctx context.Context,
	container *blobv1alpha1.BlobContainer,
) (metav1.Condition, func(*blobv1alpha1.BlobContainerStatus), error) {
	name := container.Spec.Account.Name
	account := &blobv1alpha1.StorageAccount{}
	switch err := r.Get(ctx, types.NamespacedName{Namespace: container.Namespace, Name: name}, account); {
	case apierrors.IsNotFound(err):
		return accountCondition(container, ReasonAccountNotFound, "the StorageAccount "+name+" does not exist"), nil, nil
	case err != nil:
		return accountCondition(container, ReasonAccountNotReady, err.Error()), nil, err
	}

	// A container that controls its ASO container has the name. A foreign
	// ASO container with the name of the BlobContainer stops the reconcile.
	// The read goes to the API server: after a delete of the ASO container,
	// the cache can still show it, and the apply then creates a second ASO
	// object for the Azure container of another BlobContainer.
	asoContainer := blob.BuildBlobContainer(container)
	stored := asoContainer.DeepCopy()
	found, err := getControlled(ctx, r.APIReader, r.Scheme, container, stored)
	if errors.Is(err, errNotControlled) {
		return applyFailed(blobv1alpha1.ConditionContainerReady, container.Generation, err), blob.ClearContainerStatus, err
	}
	if err != nil {
		return applyFailed(blobv1alpha1.ConditionContainerReady, container.Generation, err), nil, err
	}
	// status.name shows if the BlobContainer has an ASO container, also when
	// ContainerReady is False.
	fields := blob.ClearContainerStatus
	if found {
		fields = func(status *blobv1alpha1.BlobContainerStatus) { status.Name = asoContainer.Spec.AzureName }
	}
	// The operator creates no ASO container while the StorageAccount is not
	// ready. One that exists gets the changes in that time, unless
	// checkBlobService finds an error. The StorageAccount is not ready during
	// each update and each error of the storage account. In that time, and
	// while the StorageAccount waits for its delete, a change of deletionPolicy
	// must reach the ASO container. Else ASO deletes the Azure container with
	// an old policy.
	if !found && (!account.DeletionTimestamp.IsZero() || !blob.ServiceReady(account)) {
		return waitCondition(container, account), fields, nil
	}
	// After the StorageAccount was deleted and declared again, AccountUID
	// returns the UID of the old one while the container must wait for the new
	// one. In that time, the Ready condition of the ASO container is about the
	// old storage account. So the operator applies the changes, but
	// ContainerReady is False.
	accountUID := blob.AccountUID(stored, account)
	asoContainer.Annotations[blob.AccountUIDAnnotation] = accountUID
	// With the UID, the API server refuses the apply when the ASO container
	// is gone after the read. So the apply does not create it again without
	// the wait. A new ASO container has no UID.
	asoContainer.UID = stored.UID
	if err := r.checkBlobService(ctx, account); err != nil {
		return accountCondition(container, ReasonAccountNotReady, err.Error()), fields, err
	}
	if !found {
		holder, err := r.nameHolder(ctx, container)
		if err != nil {
			return applyFailed(blobv1alpha1.ConditionContainerReady, container.Generation, err), fields, err
		}
		if holder != "" {
			return newCondition(blobv1alpha1.ConditionContainerReady, container.Generation, metav1.ConditionFalse,
				ReasonConflict, shortened(fmt.Sprintf("%s has the container name %s in the StorageAccount %s",
					holder, asoContainer.Spec.AzureName, name))), fields, nil
		}
	}

	if err := applyControlled(ctx, r.Client, r.Scheme, container, asoContainer); err != nil {
		return applyFailed(blobv1alpha1.ConditionContainerReady, container.Generation, err), fields, err
	}
	if accountUID != string(account.UID) {
		return waitCondition(container, account), fields, nil
	}

	return asoReady(blobv1alpha1.ConditionContainerReady, ReasonContainerNotReady, container.Generation, asoContainer),
		func(status *blobv1alpha1.BlobContainerStatus) {
			blob.SetContainerStatus(status, account, asoContainer.Spec.AzureName)
		}, nil
}

// waitCondition returns the ContainerReady condition of a container that waits
// for account, because account has a deletion timestamp or does not report
// BlobServiceReady=True.
func waitCondition(container *blobv1alpha1.BlobContainer, account *blobv1alpha1.StorageAccount) metav1.Condition {
	if !account.DeletionTimestamp.IsZero() {
		return accountCondition(container, ReasonAccountDeleting,
			"the StorageAccount "+account.Name+" has a deletion timestamp")
	}

	return accountCondition(container, ReasonAccountNotReady,
		"the StorageAccount "+account.Name+" does not report BlobServiceReady=True")
}

// accountCondition returns the ContainerReady condition of a container that is
// not ready because of its StorageAccount.
func accountCondition(container *blobv1alpha1.BlobContainer, reason, message string) metav1.Condition {
	return newCondition(blobv1alpha1.ConditionContainerReady, container.Generation, metav1.ConditionFalse, reason,
		shortened(message))
}

// checkBlobService returns an error when account does not control the ASO
// blob service with its name, or when the blob service does not exist. So the
// operator applies no ASO container that has a foreign owner. The
// StorageAccount status can be older than the blob service, so it does not
// replace this check. The read goes to the API server, because the cache can
// still show a blob service that was replaced.
func (r *BlobContainerReconciler) checkBlobService(ctx context.Context, account *blobv1alpha1.StorageAccount) error {
	service := &storagev1.StorageAccountsBlobService{ObjectMeta: metav1.ObjectMeta{
		Name: account.Name, Namespace: account.Namespace,
	}}
	found, err := getControlled(ctx, r.APIReader, r.Scheme, account, service)
	if err == nil && !found {
		err = fmt.Errorf("the ASO blob service %s does not exist", account.Name)
	}

	return err
}

// nameHolder returns the object that has the Azure container name of
// container in its storage account, or "" when container can take the name.
// blob.ContainerNameHolder has the rule. Both lists come from the API server.
// The cache can miss an ASO container that the last reconcile created, and it
// can be older than container, which also comes from the API server.
func (r *BlobContainerReconciler) nameHolder(ctx context.Context, container *blobv1alpha1.BlobContainer) (string, error) {
	var asoContainers storagev1.StorageAccountsBlobServicesContainerList
	if err := r.APIReader.List(ctx, &asoContainers, client.InNamespace(container.Namespace)); err != nil {
		return "", err
	}
	var others blobv1alpha1.BlobContainerList
	if err := r.APIReader.List(ctx, &others, client.InNamespace(container.Namespace)); err != nil {
		return "", err
	}

	return blob.ContainerNameHolder(container, asoContainers.Items, others.Items), nil
}

// writeStatus sets ContainerReady, AccessReady and Ready, lets fields change
// the other status fields, and patches the status only when it changed. A nil
// fields keeps the other status fields.
func (r *BlobContainerReconciler) writeStatus(
	ctx context.Context,
	container *blobv1alpha1.BlobContainer,
	fields func(*blobv1alpha1.BlobContainerStatus),
	containerReady, accessReady metav1.Condition,
) error {
	orig := container.DeepCopy()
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

// SetupWithManager adds the controller and the field indexes of the
// StorageAccount and of the ApplicationIdentities to the Manager. A
// BlobContainer is reconciled again when its generation changes, when its ASO
// container changes, and when storageAccountStatusChanged passes an event of
// its StorageAccount. Each event of an ApplicationIdentity, also the create
// and the delete, reconciles the BlobContainers that refer to it. So an
// identity that is not ready needs no timed requeue.
func (r *BlobContainerReconciler) SetupWithManager(mgr ctrl.Manager) error {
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
	if err := mgr.GetFieldIndexer().IndexField(context.Background(), &blobv1alpha1.BlobContainer{},
		blobContainerIdentityField, identityKeys); err != nil {
		return err
	}

	return ctrl.NewControllerManagedBy(mgr).
		For(&blobv1alpha1.BlobContainer{}, builder.WithPredicates(predicate.GenerationChangedPredicate{})).
		Owns(&storagev1.StorageAccountsBlobServicesContainer{}, builder.WithPredicates(asoResourceChanged())).
		Watches(&blobv1alpha1.StorageAccount{}, handler.EnqueueRequestsFromMapFunc(r.containersOfAccount),
			builder.WithPredicates(storageAccountStatusChanged())).
		Watches(&identityv1alpha1.ApplicationIdentity{}, handler.EnqueueRequestsFromMapFunc(r.containersOfIdentity)).
		Named("blobcontainer").
		Complete(r)
}

// containersOfAccount returns a request for each BlobContainer that refers to
// the StorageAccount obj.
func (r *BlobContainerReconciler) containersOfAccount(ctx context.Context, obj client.Object) []ctrl.Request {
	return r.containerRequests(ctx, obj, client.InNamespace(obj.GetNamespace()),
		client.MatchingFields{blobContainerAccountField: obj.GetName()})
}

// containerRequests returns a request for each BlobContainer that opts
// select. obj is the object of the event.
func (r *BlobContainerReconciler) containerRequests(
	ctx context.Context,
	obj client.Object,
	opts ...client.ListOption,
) []ctrl.Request {
	var containers blobv1alpha1.BlobContainerList
	if err := r.List(ctx, &containers, opts...); err != nil {
		logf.FromContext(ctx).Error(err, "Cannot list the BlobContainer objects of an event",
			"object", client.ObjectKeyFromObject(obj))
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
