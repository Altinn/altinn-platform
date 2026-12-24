package blob

import (
	"strings"
	"testing"
	"time"

	storagev1 "github.com/Azure/azure-service-operator/v2/api/storage/v20250601"
	"github.com/Azure/azure-service-operator/v2/pkg/common/annotations"
	"github.com/Azure/azure-service-operator/v2/pkg/genruntime"
	"github.com/google/go-cmp/cmp"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/utils/ptr"

	blobv1alpha1 "github.com/Altinn/altinn-platform/services/dis-blob-operator/api/v1alpha1"
)

var (
	longestContainerName = strings.Repeat("a", blobv1alpha1.MaxContainerNameLength)
	// longestAccountRef is the longest name of a StorageAccount. The CRD
	// limits it to 63 characters.
	longestAccountRef = strings.Repeat("b", 63)
	// longestAccountName is the longest Azure name of a storage account.
	longestAccountName = strings.Repeat("s", AzureNameMaxLength)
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
	manage := map[string]string{
		annotations.ReconcilePolicy: string(annotations.ReconcilePolicyManage),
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
		"Delete gives the reconcile policy manage": {
			testContainer("app-one-data", blobv1alpha1.BlobContainerSpec{DeletionPolicy: blobv1alpha1.DeletionPolicyDelete}),
			"app-one-data", manage,
		},
		"longest names": {
			testContainer(longestContainerName, blobv1alpha1.BlobContainerSpec{
				Account: blobv1alpha1.StorageAccountRef{Name: longestAccountRef},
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
			if diff := cmp.Diff(ptr.To(storagev1.PublicAccess_None), got.Spec.PublicAccess); diff != "" {
				t.Errorf("public access (-want +got):\n%s", diff)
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

func TestAccountUID(t *testing.T) {
	t.Parallel()

	const oldUID, newUID = "old-uid", "new-uid"
	tests := map[string]struct {
		annotations map[string]string
		ready       metav1.ConditionStatus
		deleted     bool
		want        string
	}{
		"a new ASO container":                          {ready: metav1.ConditionTrue, want: newUID},
		"no UID, account not ready":                    {ready: metav1.ConditionFalse, want: newUID},
		"the UID of account, account not ready":        {annotations: accountUID(newUID), ready: metav1.ConditionFalse, want: newUID},
		"another UID, account has no status":           {annotations: accountUID(oldUID), want: oldUID},
		"another UID, account not ready":               {annotations: accountUID(oldUID), ready: metav1.ConditionFalse, want: oldUID},
		"another UID, account not ready and deleted":   {annotations: accountUID(oldUID), ready: metav1.ConditionFalse, deleted: true, want: newUID},
		"another UID, account ready":                   {annotations: accountUID(oldUID), ready: metav1.ConditionTrue, want: newUID},
		"another UID, account ready and being deleted": {annotations: accountUID(oldUID), ready: metav1.ConditionTrue, deleted: true, want: newUID},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			stored := &storagev1.StorageAccountsBlobServicesContainer{ObjectMeta: metav1.ObjectMeta{Annotations: tt.annotations}}
			account := &blobv1alpha1.StorageAccount{ObjectMeta: metav1.ObjectMeta{Name: "documents", UID: newUID}}
			if tt.ready != "" {
				account.Status.Conditions = []metav1.Condition{
					{Type: string(blobv1alpha1.ConditionBlobServiceReady), Status: tt.ready},
				}
			}
			if tt.deleted {
				account.DeletionTimestamp = ptr.To(metav1.Now())
			}
			if got := AccountUID(stored, account); got != tt.want {
				t.Fatalf("AccountUID() = %q, want %q", got, tt.want)
			}
		})
	}
}

func accountUID(uid string) map[string]string {
	return map[string]string{AccountUIDAnnotation: uid}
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

			got, err := ContainerResourceID(tt.accountID, tt.name)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}

	for _, input := range [][2]string{{"", "data"}, {"/", "data"}, {accountResourceID("appone"), ""}} {
		if got, err := ContainerResourceID(input[0], input[1]); err == nil {
			t.Errorf("ContainerResourceID(%q, %q) = %q, want an error", input[0], input[1], got)
		}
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

			got, err := ContainerURI(tt.endpoint, tt.name)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}

	for _, input := range [][2]string{{"", "data"}, {"/", "data"}, {"https://appone.blob.core.windows.net/", ""}} {
		if got, err := ContainerURI(input[0], input[1]); err == nil {
			t.Errorf("ContainerURI(%q, %q) = %q, want an error", input[0], input[1], got)
		}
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
	// The ASO object must have the name of the BlobContainer, not the
	// container name, and the owner must come from spec.account.name.
	if asoOne.Name == asoTwo.Name {
		t.Errorf("both ASO objects have the name %q", asoOne.Name)
	}
	if asoOne.Spec.Owner.Name != "app-one" || asoTwo.Spec.Owner.Name != "app-two" {
		t.Errorf("owners %q and %q, want app-one and app-two", asoOne.Spec.Owner.Name, asoTwo.Spec.Owner.Name)
	}

	if idOne, idTwo := containerIDOf(t, asoOne), containerIDOf(t, asoTwo); strings.EqualFold(idOne, idTwo) {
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
	if idOne, idTwo := containerIDOf(t, one), containerIDOf(t, two); idOne != idTwo {
		t.Errorf("ARM IDs %q and %q, want one ID for one Azure container", idOne, idTwo)
	}
}

// containerIDOf returns the ARM ID of the Azure container of an ASO object,
// from its owner and its azureName.
func containerIDOf(t *testing.T, aso *storagev1.StorageAccountsBlobServicesContainer) string {
	t.Helper()

	accountName := AzureStorageAccountName(aso.Namespace, aso.Spec.Owner.Name, "at22", testResourceGroupID)
	id, err := ContainerResourceID(accountResourceID(accountName), aso.Spec.AzureName)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	return id
}

// createdContainer returns a BlobContainer for the container "shared" in the
// StorageAccount "documents". second gives its creation time.
func createdContainer(name string, second int, mutate ...func(*blobv1alpha1.BlobContainer)) blobv1alpha1.BlobContainer {
	container := testContainer(name, blobv1alpha1.BlobContainerSpec{
		Name:    "shared",
		Account: blobv1alpha1.StorageAccountRef{Name: "documents"},
	})
	container.UID = types.UID(name)
	container.CreationTimestamp = metav1.NewTime(time.Date(2026, 12, 21, 10, 0, second, 0, time.UTC))
	for _, m := range mutate {
		m(container)
	}
	return *container
}

// asoContainerOf returns an ASO container with the blob service account as
// owner. A nil controller gives an ASO container that no object controls.
func asoContainerOf(name, account, azureName string, controller *blobv1alpha1.BlobContainer) storagev1.StorageAccountsBlobServicesContainer {
	aso := storagev1.StorageAccountsBlobServicesContainer{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "product-team-a"},
		Spec: storagev1.StorageAccountsBlobServicesContainer_Spec{
			AzureName: azureName,
			Owner:     &genruntime.KnownResourceReference{Name: account},
		},
	}
	if controller != nil {
		aso.OwnerReferences = []metav1.OwnerReference{{
			APIVersion: blobv1alpha1.GroupVersion.String(),
			Kind:       "BlobContainer",
			Name:       controller.Name,
			UID:        controller.UID,
			Controller: ptr.To(true),
		}}
	}
	return aso
}

func TestContainerNameHolder(t *testing.T) {
	t.Parallel()

	type asoList = []storagev1.StorageAccountsBlobServicesContainer
	type containerList = []blobv1alpha1.BlobContainer

	container := createdContainer("app-four", 4)
	appOne, appTwo, appThree := createdContainer("app-one", 1), createdContainer("app-two", 2), createdContainer("app-three", 3)
	own := asoContainerOf("app-four", "documents", "shared", &container)
	foreign := asoContainerOf("legacy", "documents", "shared", nil)
	armOwner := asoContainerOf("legacy", "documents", "shared", nil)
	armOwner.Spec.Owner = &genruntime.KnownResourceReference{ARMID: accountResourceID("documents") + "/blobServices/default"}
	noOwner := asoContainerOf("legacy", "documents", "shared", nil)
	noOwner.Spec.Owner = nil

	tests := map[string]struct {
		asoContainers asoList
		others        containerList
		want          string
	}{
		"no other object":               {nil, nil, ""},
		"only the BlobContainer itself": {nil, containerList{container}, ""},

		"its own ASO container":                            {asoList{own}, nil, ""},
		"its own ASO container and an older BlobContainer": {asoList{own}, containerList{appOne}, ""},
		"its own ASO container after a foreign one":        {asoList{foreign, own}, nil, ""},
		"an ASO container that no object controls":         {asoList{foreign}, nil, "the ASO container legacy"},
		"an ASO container of another BlobContainer": {
			asoList{asoContainerOf("app-one", "documents", "shared", &appOne)}, nil, "the BlobContainer app-one",
		},
		"an ASO container with the object name that the BlobContainer does not control": {
			asoList{asoContainerOf("app-four", "documents", "shared", nil)}, nil, "the ASO container app-four",
		},
		"an ASO container with an empty azureName and the container name as its name": {
			asoList{asoContainerOf("shared", "documents", "", nil)}, nil, "the ASO container shared",
		},
		"an ASO container wins over an older BlobContainer": {asoList{foreign}, containerList{appOne}, "the ASO container legacy"},
		"an ASO container of another storage account":       {asoList{asoContainerOf("legacy", "archive", "shared", nil)}, nil, ""},
		"an ASO container with another Azure name":          {asoList{asoContainerOf("legacy", "documents", "other", nil)}, nil, ""},
		"an ASO container with an empty azureName and another name": {
			asoList{asoContainerOf("legacy", "documents", "", nil)}, nil, "",
		},
		"an ASO container that gives its owner as an ARM ID": {asoList{armOwner}, nil, ""},
		"an ASO container without an owner":                  {asoList{noOwner}, nil, ""},

		"the oldest BlobContainer is last in the list": {nil, containerList{appTwo, appThree, appOne}, "the BlobContainer app-one"},
		"the oldest BlobContainer has a deletion timestamp": {
			nil,
			containerList{appTwo, createdContainer("app-one", 1, func(c *blobv1alpha1.BlobContainer) {
				c.DeletionTimestamp = ptr.To(metav1.Now())
			})},
			"the BlobContainer app-two",
		},
		"the oldest BlobContainer has another container name": {
			nil,
			containerList{appTwo, createdContainer("app-one", 1, func(c *blobv1alpha1.BlobContainer) { c.Spec.Name = "other" })},
			"the BlobContainer app-two",
		},
		"the oldest BlobContainer has another storage account": {
			nil,
			containerList{appTwo, createdContainer("app-one", 1, func(c *blobv1alpha1.BlobContainer) { c.Spec.Account.Name = "archive" })},
			"the BlobContainer app-two",
		},
		"only newer BlobContainers and the BlobContainer itself": {nil, containerList{createdContainer("app-five", 5), container}, ""},
		"the same creation time and a lower name":                {nil, containerList{createdContainer("app-eight", 4)}, "the BlobContainer app-eight"},
		"the same creation time and a higher name":               {nil, containerList{createdContainer("app-nine", 4)}, ""},
	}

	for desc, tt := range tests {
		t.Run(desc, func(t *testing.T) {
			t.Parallel()

			if got := ContainerNameHolder(&container, tt.asoContainers, tt.others); got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestCreatedBefore(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		a, b blobv1alpha1.BlobContainer
		want bool
	}{
		"an older BlobContainer with a higher name": {createdContainer("app-two", 1), createdContainer("app-one", 2), true},
		"a newer BlobContainer with a lower name":   {createdContainer("app-one", 2), createdContainer("app-two", 1), false},
		"the same time and a lower name":            {createdContainer("app-one", 1), createdContainer("app-two", 1), true},
		"the same time and a higher name":           {createdContainer("app-two", 1), createdContainer("app-one", 1), false},
	}

	for desc, tt := range tests {
		t.Run(desc, func(t *testing.T) {
			t.Parallel()

			if got := createdBefore(&tt.a, &tt.b); got != tt.want {
				t.Fatalf("got %t, want %t", got, tt.want)
			}
		})
	}
}

func TestSetAndClearContainerStatus(t *testing.T) {
	t.Parallel()

	ready := []metav1.Condition{{Type: string(blobv1alpha1.ConditionContainerReady), Status: metav1.ConditionTrue}}
	account := &blobv1alpha1.StorageAccount{Status: blobv1alpha1.StorageAccountStatus{
		ResourceID:   accountResourceID("stdocuments"),
		BlobEndpoint: "https://stdocuments.blob.core.windows.net/",
	}}

	status := blobv1alpha1.BlobContainerStatus{Conditions: ready, ObservedGeneration: 2}
	SetContainerStatus(&status, account, "shared")
	want := blobv1alpha1.BlobContainerStatus{
		Conditions:         ready,
		ObservedGeneration: 2,
		Name:               "shared",
		ResourceID:         accountResourceID("stdocuments") + "/blobServices/default/containers/shared",
		URI:                "https://stdocuments.blob.core.windows.net/shared",
	}
	if diff := cmp.Diff(want, status); diff != "" {
		t.Fatalf("status after the set (-want +got):\n%s", diff)
	}

	// An account without a resource ID and an endpoint clears no known value.
	empty := &blobv1alpha1.StorageAccount{}
	SetContainerStatus(&status, empty, "shared")
	if diff := cmp.Diff(want, status); diff != "" {
		t.Fatalf("status for an account with an empty status (-want +got):\n%s", diff)
	}

	ClearContainerStatus(&status)
	want.Name, want.ResourceID, want.URI = "", "", ""
	if diff := cmp.Diff(want, status); diff != "" {
		t.Fatalf("status after the clear (-want +got):\n%s", diff)
	}

	// For a new container, such an account gives only the name.
	SetContainerStatus(&status, empty, "shared")
	want.Name = "shared"
	if diff := cmp.Diff(want, status); diff != "" {
		t.Fatalf("status of a new container for an account with an empty status (-want +got):\n%s", diff)
	}
}
