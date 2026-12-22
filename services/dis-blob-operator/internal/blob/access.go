package blob

import (
	"cmp"
	"slices"
	"strings"

	"k8s.io/apimachinery/pkg/types"

	blobv1alpha1 "github.com/Altinn/altinn-platform/services/dis-blob-operator/api/v1alpha1"
)

// IdentityRefs returns the name and the namespace of each ApplicationIdentity
// that a principal of container refers to, in the order of the spec. An
// identityRef without a namespace refers to the namespace of container. So two
// principals can refer to one ApplicationIdentity, one with the namespace and
// one without it. The result has that ApplicationIdentity one time. The names
// have no spaces around them, because identityref also removes these spaces
// before it reads the ApplicationIdentity.
func IdentityRefs(container *blobv1alpha1.BlobContainer) []types.NamespacedName {
	if container.Spec.Access == nil {
		return nil
	}

	var identities []types.NamespacedName
	for _, principal := range container.Spec.Access.Principals {
		if principal.IdentityRef == nil {
			continue
		}
		identity := types.NamespacedName{
			Namespace: cmp.Or(principal.IdentityRef.Namespace, container.Namespace),
			Name:      strings.TrimSpace(principal.IdentityRef.Name),
		}
		if !slices.Contains(identities, identity) {
			identities = append(identities, identity)
		}
	}

	return identities
}
