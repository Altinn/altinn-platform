package controller

import (
	"context"
	"regexp"
	"strings"
	"unicode/utf8"

	storagev1 "github.com/Azure/azure-service-operator/v2/api/storage/v20250601"
	"github.com/Azure/azure-service-operator/v2/pkg/genruntime"
	"github.com/Azure/azure-service-operator/v2/pkg/genruntime/conditions"
	"k8s.io/apimachinery/pkg/api/equality"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"

	blobv1alpha1 "github.com/Altinn/altinn-platform/services/dis-blob-operator/api/v1alpha1"
	"github.com/Altinn/altinn-platform/services/dis-blob-operator/internal/blob"
)

// Reasons of the StorageAccount conditions. The other reasons come from ASO.
const (
	// ReasonApplyFailed means that the operator cannot write an ASO object.
	ReasonApplyFailed = "ApplyFailed"
	// ReasonAccountNotReady means that the blob service or a container waits
	// for the storage account, or replaces an ASO reason that is not valid.
	ReasonAccountNotReady = "AccountNotReady"
	// ReasonBlobServiceNotReady replaces an ASO reason of the blob service
	// that is not valid.
	ReasonBlobServiceNotReady = "BlobServiceNotReady"
	// ReasonBlobContainersExist means that the delete of the StorageAccount
	// waits, because a BlobContainer refers to it.
	ReasonBlobContainersExist = "BlobContainersExist"
	// ReasonReady is the reason of Ready when all conditions are True.
	ReasonReady = "Ready"

	// maxMessageLength keeps a message much shorter than the CRD limit.
	maxMessageLength = 1024
)

// reasonPattern is the pattern of a condition reason in the API server.
var reasonPattern = regexp.MustCompile(`^[A-Za-z]([A-Za-z0-9_,:]*[A-Za-z0-9_])?$`)

// writeStatus sets AccountReady, BlobServiceReady and Ready, lets fields
// change the other status fields, and patches the status only when it
// changed. A nil fields keeps the other status fields.
func (r *StorageAccountReconciler) writeStatus(
	ctx context.Context,
	account *blobv1alpha1.StorageAccount,
	fields func(*blobv1alpha1.StorageAccountStatus),
	accountReady, blobServiceReady metav1.Condition,
) error {
	orig := account.DeepCopy()
	meta.SetStatusCondition(&account.Status.Conditions, accountReady)
	meta.SetStatusCondition(&account.Status.Conditions, blobServiceReady)
	meta.SetStatusCondition(&account.Status.Conditions, readyCondition(account.Generation,
		"the storage account is ready", accountReady, blobServiceReady))
	if fields != nil {
		fields(&account.Status)
	}
	account.Status.ObservedGeneration = account.Generation

	if equality.Semantic.DeepEqual(orig.Status, account.Status) {
		return nil
	}
	// A merge patch has no resourceVersion, so a write of the spec at the
	// same time does not cause a conflict.
	return r.Status().Patch(ctx, account, client.MergeFrom(orig))
}

// writeDeleteWaits sets Ready to False with the names of the BlobContainers
// that stop the delete, and patches the status only when it changed. The
// other conditions keep their values.
func (r *StorageAccountReconciler) writeDeleteWaits(
	ctx context.Context,
	account *blobv1alpha1.StorageAccount,
	names []string,
) error {
	orig := account.DeepCopy()
	meta.SetStatusCondition(&account.Status.Conditions, newCondition(blobv1alpha1.ConditionReady, account.Generation,
		metav1.ConditionFalse, ReasonBlobContainersExist, blob.DeleteWaitsMessage(names)))
	account.Status.ObservedGeneration = account.Generation

	if equality.Semantic.DeepEqual(orig.Status, account.Status) {
		return nil
	}
	// The patch replaces all conditions, and no later reconcile corrects the
	// other two. With the optimistic lock, it fails with a conflict when the
	// cache does not have the last status yet.
	return r.Status().Patch(ctx, account, client.MergeFromWithOptions(orig, client.MergeFromWithOptimisticLock{}))
}

// accountFields copies the Azure name, the resource ID and the blob endpoint
// from the ASO StorageAccount.
func accountFields(asoAccount *storagev1.StorageAccount) func(*blobv1alpha1.StorageAccountStatus) {
	return func(status *blobv1alpha1.StorageAccountStatus) {
		status.AzureName = asoAccount.Spec.AzureName
		status.ResourceID = ptr.Deref(asoAccount.Status.Id, "")
		status.BlobEndpoint = ""
		if asoAccount.Status.PrimaryEndpoints != nil {
			status.BlobEndpoint = ptr.Deref(asoAccount.Status.PrimaryEndpoints.Blob, "")
		}
	}
}

func applyFailed(conditionType blobv1alpha1.ConditionType, generation int64, err error) metav1.Condition {
	return newCondition(conditionType, generation, metav1.ConditionFalse, ReasonApplyFailed, shortened(err.Error()))
}

// blobServiceReadyCondition is False while the storage account is not ready,
// because ASO creates the blob service only after the storage account.
func blobServiceReadyCondition(
	generation int64,
	accountReady metav1.Condition,
	service *storagev1.StorageAccountsBlobService,
) metav1.Condition {
	if accountReady.Status != metav1.ConditionTrue {
		return newCondition(blobv1alpha1.ConditionBlobServiceReady, generation, metav1.ConditionFalse,
			ReasonAccountNotReady, "the blob service waits for the storage account")
	}

	return asoReady(blobv1alpha1.ConditionBlobServiceReady, ReasonBlobServiceNotReady, generation, service)
}

// asoReady copies the ASO Ready condition of obj to conditionType. ASO uses
// the Azure error code as the reason, for example LinkedAuthorizationFailed.
// The API server refuses a reason that does not match reasonPattern. So the
// operator puts such a reason in the message, and notReadyReason or
// Succeeded replaces it. A Ready
// condition of an older generation of obj does not count, because ASO has
// not reconciled the current spec.
func asoReady(
	conditionType blobv1alpha1.ConditionType,
	notReadyReason string,
	generation int64,
	obj genruntime.MetaObject,
) metav1.Condition {
	for _, c := range obj.GetConditions() {
		if c.Type != conditions.ConditionTypeReady || c.ObservedGeneration != obj.GetGeneration() {
			continue
		}
		reason, message := c.Reason, c.Message
		if len(reason) > maxMessageLength || !reasonPattern.MatchString(reason) {
			reason = notReadyReason
			if c.Status == metav1.ConditionTrue {
				reason = conditions.ReasonSucceeded
			}
			message = strings.TrimPrefix(c.Reason+": "+c.Message, ": ")
		}
		return newCondition(conditionType, generation, c.Status, reason, shortened(message))
	}

	return newCondition(conditionType, generation, metav1.ConditionUnknown, conditions.ReasonReconciling.Name,
		"Azure Service Operator has not reconciled the current spec")
}

// shortened cuts message to at most maxMessageLength bytes. It cuts before
// the start of a character, so that it does not split a character of more
// than one byte.
func shortened(message string) string {
	if len(message) <= maxMessageLength {
		return message
	}
	end := maxMessageLength
	for end > 0 && !utf8.RuneStart(message[end]) {
		end--
	}
	return message[:end]
}

// readyCondition is True with readyMessage when all inputs are True. Else it
// takes the status, the reason and the message of the first input that is
// not True. Give first the input that the others wait for, for example the
// account before the blob service.
func readyCondition(generation int64, readyMessage string, inputs ...metav1.Condition) metav1.Condition {
	for _, c := range inputs {
		if c.Status != metav1.ConditionTrue {
			return newCondition(blobv1alpha1.ConditionReady, generation, c.Status, c.Reason, c.Message)
		}
	}

	return newCondition(blobv1alpha1.ConditionReady, generation, metav1.ConditionTrue, ReasonReady, readyMessage)
}

func newCondition(
	conditionType blobv1alpha1.ConditionType,
	generation int64,
	status metav1.ConditionStatus,
	reason, message string,
) metav1.Condition {
	return metav1.Condition{
		Type:               string(conditionType),
		Status:             status,
		ObservedGeneration: generation,
		Reason:             reason,
		Message:            message,
	}
}
