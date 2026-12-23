package blob

import (
	"testing"

	"github.com/google/go-cmp/cmp"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"

	blobv1alpha1 "github.com/Altinn/altinn-platform/services/dis-blob-operator/api/v1alpha1"
)

func TestContainersOfAccount(t *testing.T) {
	t.Parallel()

	account := &blobv1alpha1.StorageAccount{ObjectMeta: metav1.ObjectMeta{Name: "app-one", Namespace: "product-team-a"}}
	container := func(name, account string) blobv1alpha1.BlobContainer {
		return *testContainer(name, blobv1alpha1.BlobContainerSpec{Account: blobv1alpha1.StorageAccountRef{Name: account}})
	}
	deleting := container("invoices", "app-one")
	deleting.DeletionTimestamp = ptr.To(metav1.Now())

	tests := map[string]struct {
		containers []blobv1alpha1.BlobContainer
		want       []string
	}{
		"no BlobContainer": {nil, nil},
		"other accounts": {
			[]blobv1alpha1.BlobContainer{container("invoices", "app-two"), container("receipts", "app-one-old")}, nil,
		},
		"a deletion timestamp": {[]blobv1alpha1.BlobContainer{deleting}, []string{"invoices"}},
		"a mixed list with no order": {
			[]blobv1alpha1.BlobContainer{container("c", "app-one"), container("b", "app-two"), container("a", "app-one")},
			[]string{"a", "c"},
		},
	}

	for desc, tt := range tests {
		t.Run(desc, func(t *testing.T) {
			t.Parallel()

			if diff := cmp.Diff(tt.want, ContainersOfAccount(account, tt.containers)); diff != "" {
				t.Errorf("ContainersOfAccount() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestDeleteWaitsMessage(t *testing.T) {
	t.Parallel()

	const start = "the delete waits until these BlobContainer objects are gone: "
	tests := map[string]struct {
		names []string
		want  string
	}{
		"one name":                 {[]string{"a"}, start + "a"},
		"the highest number":       {[]string{"a", "b", "c", "d", "e"}, start + "a, b, c, d, e"},
		"one more than the number": {[]string{"a", "b", "c", "d", "e", "f"}, start + "a, b, c, d, e and 1 more"},
		"many more":                {[]string{"a", "b", "c", "d", "e", "f", "g", "h"}, start + "a, b, c, d, e and 3 more"},
	}

	for desc, tt := range tests {
		t.Run(desc, func(t *testing.T) {
			t.Parallel()

			if got := DeleteWaitsMessage(tt.names); got != tt.want {
				t.Errorf("DeleteWaitsMessage() = %q, want %q", got, tt.want)
			}
		})
	}
}
