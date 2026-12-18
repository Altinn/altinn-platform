package blob

import (
	"errors"
	"strings"

	storagev1 "github.com/Azure/azure-service-operator/v2/api/storage/v20250601"
	"github.com/Azure/azure-service-operator/v2/pkg/genruntime"
	"k8s.io/utils/ptr"

	blobv1alpha1 "github.com/Altinn/altinn-platform/services/dis-blob-operator/api/v1alpha1"
)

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
