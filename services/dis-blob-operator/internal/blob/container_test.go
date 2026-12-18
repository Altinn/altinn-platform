package blob

import (
	"strings"
	"testing"

	storagev1 "github.com/Azure/azure-service-operator/v2/api/storage/v20250601"
	"github.com/Azure/azure-service-operator/v2/pkg/common/annotations"
	"github.com/google/go-cmp/cmp"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	blobv1alpha1 "github.com/Altinn/altinn-platform/services/dis-blob-operator/api/v1alpha1"
)

var (
	longestContainerName = strings.Repeat("a", blobv1alpha1.MaxContainerNameLength)
	longestAccountName   = strings.Repeat("s", AzureNameMaxLength)
)

func testContainer(name string, spec blobv1alpha1.BlobContainerSpec) *blobv1alpha1.BlobContainer {
	if spec.Account.Name == "" {
		spec.Account.Name = "app-one"
	}
	return &blobv1alpha1.BlobContainer{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "product-team-a"},
		Spec:       spec,
	}
}

func accountResourceID(azureName string) string {
	return testResourceGroupID + "/providers/Microsoft.Storage/storageAccounts/" + azureName
}

func TestAzureContainerName(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		container *blobv1alpha1.BlobContainer
		want      string
	}{
		"spec.name is set":             {testContainer("app-one-data", blobv1alpha1.BlobContainerSpec{Name: "data"}), "data"},
		"spec.name is empty":           {testContainer("app-one-data", blobv1alpha1.BlobContainerSpec{}), "app-one-data"},
		"longest spec.name":            {testContainer("data", blobv1alpha1.BlobContainerSpec{Name: longestContainerName}), longestContainerName},
		"longest metadata.name":        {testContainer(longestContainerName, blobv1alpha1.BlobContainerSpec{}), longestContainerName},
		"spec.name wins over a dot":    {testContainer("app.one", blobv1alpha1.BlobContainerSpec{Name: "app-one"}), "app-one"},
		"shortest valid metadata.name": {testContainer("abc", blobv1alpha1.BlobContainerSpec{}), "abc"},
	}

	for desc, tt := range tests {
		t.Run(desc, func(t *testing.T) {
			t.Parallel()

			if got := AzureContainerName(tt.container); got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestBuildBlobContainer(t *testing.T) {
	t.Parallel()

	detach := map[string]string{
		annotations.ReconcilePolicy: string(annotations.ReconcilePolicyDetachOnDelete),
	}
	tests := map[string]struct {
		container       *blobv1alpha1.BlobContainer
		wantAzureName   string
		wantAnnotations map[string]string
	}{
		"spec.name and Retain": {
			testContainer("app-one-data", blobv1alpha1.BlobContainerSpec{Name: "data", DeletionPolicy: blobv1alpha1.DeletionPolicyRetain}),
			"data", detach,
		},
		"no spec.name and an empty policy": {
			testContainer("app-one-data", blobv1alpha1.BlobContainerSpec{}),
			"app-one-data", detach,
		},
		"Delete lets ASO delete the container": {
			testContainer("app-one-data", blobv1alpha1.BlobContainerSpec{DeletionPolicy: blobv1alpha1.DeletionPolicyDelete}),
			"app-one-data", nil,
		},
		"longest names": {
			testContainer(longestContainerName, blobv1alpha1.BlobContainerSpec{
				Account: blobv1alpha1.StorageAccountRef{Name: longestContainerName},
				Name:    longestContainerName,
			}),
			longestContainerName, detach,
		},
	}

	for desc, tt := range tests {
		t.Run(desc, func(t *testing.T) {
			t.Parallel()

			got := BuildBlobContainer(tt.container)
			if got.Name != tt.container.Name || got.Namespace != tt.container.Namespace {
				t.Errorf("object %s/%s, want %s/%s", got.Namespace, got.Name, tt.container.Namespace, tt.container.Name)
			}
			if diff := cmp.Diff(map[string]string{ManagedByLabel: ManagedByValue}, got.Labels); diff != "" {
				t.Errorf("labels (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(tt.wantAnnotations, got.Annotations); diff != "" {
				t.Errorf("annotations (-want +got):\n%s", diff)
			}
			if got.Spec.AzureName != tt.wantAzureName {
				t.Errorf("azureName %q, want %q", got.Spec.AzureName, tt.wantAzureName)
			}
			if got.Spec.Owner.Name != tt.container.Spec.Account.Name || got.Spec.Owner.ARMID != "" {
				t.Errorf("owner %+v, want the name %q", *got.Spec.Owner, tt.container.Spec.Account.Name)
			}
			if *got.Spec.PublicAccess != storagev1.PublicAccess_None {
				t.Errorf("public access %q, want None", *got.Spec.PublicAccess)
			}
			if len(got.OwnerReferences) != 0 {
				t.Errorf("owner references %v, want none: the reconciler sets them", got.OwnerReferences)
			}
		})
	}
}

func TestBuildBlobContainerOwnerIsTheBlobService(t *testing.T) {
	t.Parallel()

	service := BuildBlobService(testAccount(blobv1alpha1.StorageAccountSpec{}))
	container := BuildBlobContainer(testContainer("app-one-data", blobv1alpha1.BlobContainerSpec{}))
	if container.Spec.Owner.Name != service.Name || container.Namespace != service.Namespace {
		t.Fatalf("owner %s/%s, want the ASO StorageAccountsBlobService %s/%s",
			container.Namespace, container.Spec.Owner.Name, service.Namespace, service.Name)
	}
}

func TestContainerResourceID(t *testing.T) {
	t.Parallel()

	prefix := testResourceGroupID + "/providers/Microsoft.Storage/storageAccounts/"
	tests := map[string]struct {
		accountID, name, want string
	}{
		"container data": {
			accountResourceID("appone"), "data",
			prefix + "appone/blobServices/default/containers/data",
		},
		"account ID with a / at the end": {
			accountResourceID("appone") + "/", "data",
			prefix + "appone/blobServices/default/containers/data",
		},
		"longest names": {
			accountResourceID(longestAccountName), longestContainerName,
			prefix + longestAccountName + "/blobServices/default/containers/" + longestContainerName,
		},
	}

	for desc, tt := range tests {
		t.Run(desc, func(t *testing.T) {
			t.Parallel()

			if got := ContainerResourceID(tt.accountID, tt.name); got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestContainerURI(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		endpoint, name, want string
	}{
		"endpoint with a / at the end": {
			"https://appone.blob.core.windows.net/", "data", "https://appone.blob.core.windows.net/data",
		},
		"endpoint without a / at the end": {
			"https://appone.blob.core.windows.net", "data", "https://appone.blob.core.windows.net/data",
		},
		"other DNS suffix": {
			"https://appone.blob.core.example.net/", "data", "https://appone.blob.core.example.net/data",
		},
		"longest names": {
			"https://" + longestAccountName + ".blob.core.windows.net/", longestContainerName,
			"https://" + longestAccountName + ".blob.core.windows.net/" + longestContainerName,
		},
	}

	for desc, tt := range tests {
		t.Run(desc, func(t *testing.T) {
			t.Parallel()

			if got := ContainerURI(tt.endpoint, tt.name); got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}

// Two storage accounts can each have a container with the same name. The
// ASO objects and the ARM IDs must still be different.
func TestSameContainerNameInTwoAccounts(t *testing.T) {
	t.Parallel()

	one := testContainer("app-one-data", blobv1alpha1.BlobContainerSpec{
		Account: blobv1alpha1.StorageAccountRef{Name: "app-one"}, Name: "data",
	})
	two := testContainer("app-two-data", blobv1alpha1.BlobContainerSpec{
		Account: blobv1alpha1.StorageAccountRef{Name: "app-two"}, Name: "data",
	})
	asoOne, asoTwo := BuildBlobContainer(one), BuildBlobContainer(two)

	if asoOne.Spec.AzureName != "data" || asoTwo.Spec.AzureName != "data" {
		t.Fatalf("azureNames %q and %q, want data", asoOne.Spec.AzureName, asoTwo.Spec.AzureName)
	}
	if asoOne.Name == asoTwo.Name {
		t.Errorf("both ASO objects have the name %q", asoOne.Name)
	}
	if asoOne.Spec.Owner.Name == asoTwo.Spec.Owner.Name {
		t.Errorf("both ASO objects have the owner %q", asoOne.Spec.Owner.Name)
	}

	if idOne, idTwo := containerIDOf(asoOne), containerIDOf(asoTwo); strings.EqualFold(idOne, idTwo) {
		t.Errorf("both containers have the ARM ID %q", idOne)
	}
}

// Two BlobContainers with the same container name in one storage account
// get two ASO objects for one Azure container. The builder cannot see this.
// The reconciler must find the conflict (RFC 0024, Naming) before it builds
// the ASO object.
func TestSameContainerNameInOneAccount(t *testing.T) {
	t.Parallel()

	one := BuildBlobContainer(testContainer("data", blobv1alpha1.BlobContainerSpec{}))
	two := BuildBlobContainer(testContainer("app-one-data", blobv1alpha1.BlobContainerSpec{Name: "data"}))

	if one.Name == two.Name {
		t.Errorf("both ASO objects have the name %q", one.Name)
	}
	if idOne, idTwo := containerIDOf(one), containerIDOf(two); idOne != idTwo {
		t.Errorf("ARM IDs %q and %q, want one ID for one Azure container", idOne, idTwo)
	}
}

// containerIDOf returns the ARM ID of the Azure container of an ASO object,
// from its owner and its azureName.
func containerIDOf(aso *storagev1.StorageAccountsBlobServicesContainer) string {
	accountName := AzureStorageAccountName(aso.Namespace, aso.Spec.Owner.Name, "at22", testResourceGroupID)
	return ContainerResourceID(accountResourceID(accountName), aso.Spec.AzureName)
}
