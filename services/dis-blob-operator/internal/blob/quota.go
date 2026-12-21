package blob

import (
	"fmt"
	"strings"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	blobv1alpha1 "github.com/Altinn/altinn-platform/services/dis-blob-operator/api/v1alpha1"
)

const (
	// ResourceQuotaName is the name of the ResourceQuota that limits the
	// StorageAccounts of a product namespace. The RBAC marker of the
	// Namespace reconciler has the same name in resourceNames.
	ResourceQuotaName = "dis-blob"

	productNamespacePrefix = "product-"
)

// StorageAccountCountResource is the ResourceQuota object count of
// StorageAccounts.
var StorageAccountCountResource = corev1.ResourceName("count/storageaccounts." + blobv1alpha1.GroupVersion.Group)

// IsProductNamespace reports whether namespace is a product namespace: its
// name is "product-" followed by at least one character.
func IsProductNamespace(namespace string) bool {
	product, ok := strings.CutPrefix(namespace, productNamespacePrefix)
	return ok && product != ""
}

// BuildResourceQuota returns the ResourceQuota that limits the number of
// StorageAccounts in namespace to maxAccounts.
func BuildResourceQuota(namespace string, maxAccounts int) (*corev1.ResourceQuota, error) {
	if namespace == "" {
		return nil, fmt.Errorf("namespace must not be empty")
	}
	if maxAccounts < 1 {
		return nil, fmt.Errorf("max accounts must be at least 1, got %d", maxAccounts)
	}

	return &corev1.ResourceQuota{
		ObjectMeta: metav1.ObjectMeta{
			Name:      ResourceQuotaName,
			Namespace: namespace,
			Labels:    map[string]string{ManagedByLabel: ManagedByValue},
		},
		Spec: corev1.ResourceQuotaSpec{
			Hard: corev1.ResourceList{
				StorageAccountCountResource: *resource.NewQuantity(int64(maxAccounts), resource.DecimalSI),
			},
		},
	}, nil
}
