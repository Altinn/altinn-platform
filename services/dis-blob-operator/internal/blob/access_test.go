package blob

import (
	"testing"

	"github.com/google/go-cmp/cmp"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	blobv1alpha1 "github.com/Altinn/altinn-platform/services/dis-blob-operator/api/v1alpha1"
)

func TestIdentityRefs(t *testing.T) {
	t.Parallel()

	identity := func(name, namespace string) blobv1alpha1.AccessPrincipalSpec {
		return blobv1alpha1.AccessPrincipalSpec{
			IdentityRef: &blobv1alpha1.ApplicationIdentityRef{Name: name, Namespace: namespace},
		}
	}
	group := blobv1alpha1.AccessPrincipalSpec{Group: &blobv1alpha1.GroupPrincipalSpec{Name: "developers"}}
	service := blobv1alpha1.AccessPrincipalSpec{ServicePrincipal: &blobv1alpha1.ServicePrincipalSpec{Name: "app-three"}}

	tests := map[string]struct {
		access *blobv1alpha1.AccessSpec
		want   []types.NamespacedName
	}{
		"no access":         {nil, nil},
		"no principals":     {&blobv1alpha1.AccessSpec{}, nil},
		"no identityRef":    {&blobv1alpha1.AccessSpec{Principals: []blobv1alpha1.AccessPrincipalSpec{group, service}}, nil},
		"the default value": {&blobv1alpha1.AccessSpec{Principals: []blobv1alpha1.AccessPrincipalSpec{identity("app-one", "")}}, []types.NamespacedName{{Namespace: "product-team-a", Name: "app-one"}}},
		"the order of the spec, and each identity one time": {
			&blobv1alpha1.AccessSpec{Principals: []blobv1alpha1.AccessPrincipalSpec{
				identity("app-two", "product-team-b"),
				group,
				identity("app-one", ""),
				identity("app-one", "product-team-b"),
				identity("app-one", "product-team-a"),
				identity(" app-one ", ""),
			}},
			[]types.NamespacedName{
				{Namespace: "product-team-b", Name: "app-two"},
				{Namespace: "product-team-a", Name: "app-one"},
				{Namespace: "product-team-b", Name: "app-one"},
			},
		},
	}

	for desc, tt := range tests {
		t.Run(desc, func(t *testing.T) {
			t.Parallel()

			container := &blobv1alpha1.BlobContainer{
				ObjectMeta: metav1.ObjectMeta{Namespace: "product-team-a", Name: "invoices"},
				Spec:       blobv1alpha1.BlobContainerSpec{Access: tt.access},
			}
			if diff := cmp.Diff(tt.want, IdentityRefs(container)); diff != "" {
				t.Fatalf("identities (-want +got):\n%s", diff)
			}
		})
	}
}
