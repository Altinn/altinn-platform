package blob

import (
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
// The container has no anonymous access. The other fields keep the Azure
// defaults. The ASO object has no operatorSpec, so ASO writes no value to a
// Secret or a ConfigMap.
func BuildBlobContainer(container *blobv1alpha1.BlobContainer) *storagev1.StorageAccountsBlobServicesContainer {
	aso := &storagev1.StorageAccountsBlobServicesContainer{
		ObjectMeta: objectMeta(container),
		Spec: storagev1.StorageAccountsBlobServicesContainer_Spec{
			AzureName:    AzureContainerName(container),
			Owner:        &genruntime.KnownResourceReference{Name: container.Spec.Account.Name},
			PublicAccess: ptr.To(storagev1.PublicAccess_None),
		},
	}

	// Retain is the default, so an empty policy also keeps the Azure
	// container and its blobs.
	if container.Spec.DeletionPolicy != blobv1alpha1.DeletionPolicyDelete {
		aso.Annotations = detachOnDelete()
	}
	return aso
}

// ContainerResourceID returns the ARM ID of the container containerName in
// the storage account with the ARM ID accountResourceID. Azure always names
// the blob service "default". A container name is unique only in its
// storage account, but the ARM ID is unique in Azure.
//
// The ARM ID identifies the Azure container, not the BlobContainer. Two
// BlobContainers with the same container name in one storage account get
// the same ARM ID. The caller must find this conflict. The caller must also
// make sure that accountResourceID is not empty.
func ContainerResourceID(accountResourceID, containerName string) string {
	return strings.TrimSuffix(accountResourceID, "/") + "/blobServices/default/containers/" + containerName
}

// ContainerURI returns the URI of the container containerName. blobEndpoint
// is the blob endpoint that Azure reports for the storage account, for
// example https://<account>.blob.core.windows.net/. Azure gives the endpoint
// with a "/" at the end, but the result is the same without it. The caller
// must make sure that blobEndpoint is not empty.
func ContainerURI(blobEndpoint, containerName string) string {
	return strings.TrimSuffix(blobEndpoint, "/") + "/" + containerName
}
