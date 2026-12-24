package blob

import (
	"cmp"
	"errors"
	"strings"

	storagev1 "github.com/Azure/azure-service-operator/v2/api/storage/v20250601"
	"github.com/Azure/azure-service-operator/v2/pkg/genruntime"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"

	blobv1alpha1 "github.com/Altinn/altinn-platform/services/dis-blob-operator/api/v1alpha1"
)

// AccountUIDAnnotation has the UID of the StorageAccount of an ASO container.
// A StorageAccount that is deleted and declared again has the same name and
// another UID. AccountUID has the rule for the value.
const AccountUIDAnnotation = "blob.dis.altinn.cloud/storage-account-uid"

// AzureContainerName returns the Azure name of the container of container:
// spec.name, or metadata.name when spec.name is empty. The CRD makes sure
// that the result is a valid container name.
func AzureContainerName(container *blobv1alpha1.BlobContainer) string {
	if container.Spec.Name != "" {
		return container.Spec.Name
	}
	return container.Name
}

// BuildBlobContainer returns the ASO StorageAccountsBlobServicesContainer of
// container. The ASO object has the name and the namespace of container.
// Its owner is the ASO StorageAccountsBlobService of the storage account,
// which has the name spec.account.name in the same namespace.
//
// Call it only when the StorageAccount spec.account.name exists. The CRD
// permits 253 characters in spec.account.name, but a StorageAccount has at
// most 63. ASO puts the owner name in a label, and a longer name can make a
// label value that is not valid.
//
// The container has no anonymous access. The reconcile policy is manage for
// the deletion policy Delete, and detach-on-delete for Retain. The other
// fields keep the Azure defaults. The ASO object has no operatorSpec, so ASO
// writes no value to a Secret or a ConfigMap.
func BuildBlobContainer(container *blobv1alpha1.BlobContainer) *storagev1.StorageAccountsBlobServicesContainer {
	aso := &storagev1.StorageAccountsBlobServicesContainer{
		ObjectMeta: objectMeta(container),
		Spec: storagev1.StorageAccountsBlobServicesContainer_Spec{
			AzureName:    AzureContainerName(container),
			Owner:        &genruntime.KnownResourceReference{Name: container.Spec.Account.Name},
			PublicAccess: ptr.To(storagev1.PublicAccess_None),
		},
	}
	aso.Annotations = reconcilePolicy(container.Spec.DeletionPolicy)
	return aso
}

// AccountUID returns the value of AccountUIDAnnotation for the ASO container
// of account. stored is the ASO container before the apply. When stored has
// the UID of an old StorageAccount, it keeps this UID until account reports
// BlobServiceReady=True, because the Ready condition of stored is about the
// old storage account until then. In two cases, the result is the UID of
// account at once:
//
//   - account has a deletion timestamp. The operator does not write
//     BlobServiceReady of such a StorageAccount again, so it never becomes
//     ready.
//   - stored has no annotation. It is a new ASO container, or version 0.1.0 of
//     the operator created it.
func AccountUID(stored *storagev1.StorageAccountsBlobServicesContainer, account *blobv1alpha1.StorageAccount) string {
	uid := stored.Annotations[AccountUIDAnnotation]
	if uid == "" || ServiceReady(account) || !account.DeletionTimestamp.IsZero() {
		return string(account.UID)
	}
	return uid
}

// ServiceReady reports whether account has BlobServiceReady=True.
func ServiceReady(account *blobv1alpha1.StorageAccount) bool {
	return meta.IsStatusConditionTrue(account.Status.Conditions, string(blobv1alpha1.ConditionBlobServiceReady))
}

// ContainerResourceID returns the ARM ID of the container containerName in
// the storage account with the ARM ID accountResourceID. Azure always names
// the blob service "default". It returns an error when a value is empty.
//
// The ARM ID identifies the Azure container, not the BlobContainer. Two
// BlobContainers with the same container name in one storage account get
// the same ARM ID. The caller must find this conflict.
//
// Azure ignores the case of an ARM ID, but the result keeps the case of
// accountResourceID. Use status.resourceId of the StorageAccount as the only
// source. A role assignment name is made from a seed with this ID, and the
// seed must never change.
func ContainerResourceID(accountResourceID, containerName string) (string, error) {
	accountResourceID = strings.TrimSuffix(accountResourceID, "/")
	if accountResourceID == "" || containerName == "" {
		return "", errors.New("the storage account ID and the container name must not be empty")
	}
	return accountResourceID + "/blobServices/default/containers/" + containerName, nil
}

// ContainerURI returns the URI of the container containerName. blobEndpoint
// is the blob endpoint that Azure reports for the storage account, for
// example https://<account>.blob.core.windows.net/. Azure gives the endpoint
// with a "/" at the end, but the result is the same without it. It returns
// an error when a value is empty.
func ContainerURI(blobEndpoint, containerName string) (string, error) {
	blobEndpoint = strings.TrimSuffix(blobEndpoint, "/")
	if blobEndpoint == "" || containerName == "" {
		return "", errors.New("the blob endpoint and the container name must not be empty")
	}
	return blobEndpoint + "/" + containerName, nil
}

// ContainerNameHolder returns the object that has the Azure container name of
// container in its storage account, or "" when container can take the name.
// asoContainers and others are the ASO containers and the BlobContainers in
// the namespace of container. The rule gives the same result for the same
// objects, also after a restart of the operator:
//
//  1. An ASO container with the owner and the Azure name has the name. When
//     container controls it, container has the name. An ASO container that
//     gives its owner as an ARM ID does not count.
//  2. Else the oldest BlobContainer with the account and the Azure name gets
//     the name. The creation time decides, then the name. An older
//     BlobContainer that cannot apply its ASO container also keeps the name.
func ContainerNameHolder(
	container *blobv1alpha1.BlobContainer,
	asoContainers []storagev1.StorageAccountsBlobServicesContainer,
	others []blobv1alpha1.BlobContainer,
) string {
	account, azureName := container.Spec.Account.Name, AzureContainerName(container)

	holder := ""
	for i := range asoContainers {
		aso := &asoContainers[i]
		if aso.Spec.Owner == nil || aso.Spec.Owner.Name != account || cmp.Or(aso.Spec.AzureName, aso.Name) != azureName {
			continue
		}
		if aso.Name == container.Name && metav1.IsControlledBy(aso, container) {
			return ""
		}
		holder = "the ASO container " + aso.Name
		if owner := metav1.GetControllerOf(aso); owner != nil && owner.Kind == "BlobContainer" {
			holder = "the BlobContainer " + owner.Name
		}
	}
	if holder != "" {
		return holder
	}

	if oldest := oldestBefore(container, others); oldest != nil {
		return "the BlobContainer " + oldest.Name
	}
	return ""
}

// oldestBefore returns the oldest of others that has the account and the
// Azure name of container, has no deletion timestamp, and comes before
// container. It returns nil when there is no such BlobContainer. The function
// compares all items, so the order of others does not change the result.
func oldestBefore(container *blobv1alpha1.BlobContainer, others []blobv1alpha1.BlobContainer) *blobv1alpha1.BlobContainer {
	account, azureName := container.Spec.Account.Name, AzureContainerName(container)

	var oldest *blobv1alpha1.BlobContainer
	for i := range others {
		other := &others[i]
		if other.UID != container.UID && other.DeletionTimestamp.IsZero() &&
			other.Spec.Account.Name == account && AzureContainerName(other) == azureName &&
			createdBefore(other, container) && (oldest == nil || createdBefore(other, oldest)) {
			oldest = other
		}
	}
	return oldest
}

// createdBefore reports whether a comes before b: by the creation time, and
// by the name when the creation time is the same.
func createdBefore(a, b *blobv1alpha1.BlobContainer) bool {
	if !a.CreationTimestamp.Equal(&b.CreationTimestamp) {
		return a.CreationTimestamp.Before(&b.CreationTimestamp)
	}
	return a.Name < b.Name
}

// SetContainerStatus sets the Azure name, the resource ID and the URI of the
// container azureName in status. The resource ID and the URI come from the
// status of account. When a value of account is empty, the field does not
// change. The value of account is empty when the ASO StorageAccount is created
// again, until ASO writes its status.
func SetContainerStatus(status *blobv1alpha1.BlobContainerStatus, account *blobv1alpha1.StorageAccount, azureName string) {
	status.Name = azureName
	// Each function returns an error only when a value is empty.
	if resourceID, err := ContainerResourceID(account.Status.ResourceID, azureName); err == nil {
		status.ResourceID = resourceID
	}
	if uri, err := ContainerURI(account.Status.BlobEndpoint, azureName); err == nil {
		status.URI = uri
	}
}

// ClearContainerStatus clears the status fields of a BlobContainer that has
// no ASO container. The status must not show the Azure container of another
// object.
func ClearContainerStatus(status *blobv1alpha1.BlobContainerStatus) {
	status.Name, status.ResourceID, status.URI = "", "", ""
}
