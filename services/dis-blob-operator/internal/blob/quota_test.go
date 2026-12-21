package blob

import (
	"testing"

	"github.com/google/go-cmp/cmp"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestIsProductNamespace(t *testing.T) {
	t.Parallel()

	tests := map[string]bool{
		"product-team-a": true,
		"product-a":      true,
		"product-":       false,
		"product":        false,
		"team-a":         false,
		"my-product-a":   false,
		"":               false,
	}

	for namespace, want := range tests {
		t.Run(namespace, func(t *testing.T) {
			t.Parallel()

			if got := IsProductNamespace(namespace); got != want {
				t.Fatalf("IsProductNamespace(%q) = %v, want %v", namespace, got, want)
			}
		})
	}
}

func TestBuildResourceQuota(t *testing.T) {
	t.Parallel()

	quota := func(limit string) *corev1.ResourceQuota {
		return &corev1.ResourceQuota{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "dis-blob",
				Namespace: "product-team-a",
				Labels:    map[string]string{"blob.dis.altinn.cloud/managed-by": "dis-blob-operator"},
			},
			Spec: corev1.ResourceQuotaSpec{
				Hard: corev1.ResourceList{
					"count/storageaccounts.blob.dis.altinn.cloud": resource.MustParse(limit),
				},
			},
		}
	}

	tests := map[string]struct {
		namespace   string
		maxAccounts int
		want        *corev1.ResourceQuota
	}{
		"default limit":   {namespace: "product-team-a", maxAccounts: 10, want: quota("10")},
		"lowest limit":    {namespace: "product-team-a", maxAccounts: 1, want: quota("1")},
		"high limit":      {namespace: "product-team-a", maxAccounts: 500, want: quota("500")},
		"empty namespace": {maxAccounts: 10},
		"zero accounts":   {namespace: "product-team-a"},
		"negative limit":  {namespace: "product-team-a", maxAccounts: -1},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got, err := BuildResourceQuota(tt.namespace, tt.maxAccounts)
			if tt.want == nil {
				if err == nil {
					t.Fatalf("expected an error, got %v", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Fatalf("ResourceQuota mismatch (-want +got):\n%s", diff)
			}
		})
	}
}
