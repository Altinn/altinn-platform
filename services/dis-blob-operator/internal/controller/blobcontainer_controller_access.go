package controller

import (
	"context"
	"fmt"
	"strings"

	"github.com/Altinn/altinn-platform/services/dis-common/identityref"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	blobv1alpha1 "github.com/Altinn/altinn-platform/services/dis-blob-operator/api/v1alpha1"
	"github.com/Altinn/altinn-platform/services/dis-blob-operator/internal/blob"
)

// blobContainerIdentityField is the field index of the ApplicationIdentities
// in spec.access.principals on BlobContainer objects. A key is the namespace
// and the name of one ApplicationIdentity.
const blobContainerIdentityField = "spec.access.principals.identityRef"

// accessReadyCondition is True when container has no principals. It is False
// with reason IdentityNotReady when an ApplicationIdentity is missing or not
// ready. The message has these identities in the order of the spec, up to the
// length limit of a message.
// When all identities are ready, it is False too, because this version of the
// operator does not create role assignments yet. A read error gives
// IdentityNotReady and the error.
func (r *BlobContainerReconciler) accessReadyCondition(
	ctx context.Context,
	container *blobv1alpha1.BlobContainer,
) (metav1.Condition, error) {
	if container.Spec.Access == nil || len(container.Spec.Access.Principals) == 0 {
		return newCondition(blobv1alpha1.ConditionAccessReady, container.Generation, metav1.ConditionTrue,
			ReasonNoPrincipals, "the container has no principals"), nil
	}

	var notReady []string
	for _, identity := range blob.IdentityRefs(container) {
		resolved, _, err := identityref.ResolveOwnerIdentity(ctx, r.Client, identityref.Source{
			Namespace:       identity.Namespace,
			IdentityRefName: &identity.Name,
		})
		if err != nil {
			err = fmt.Errorf("read the ApplicationIdentity %s: %w", identity, err)
			return identityNotReady(container, err.Error()), err
		}
		if resolved.IsPending() {
			notReady = append(notReady, resolved.PendingMessage)
		}
	}
	if len(notReady) > 0 {
		return identityNotReady(container, strings.Join(notReady, "; ")), nil
	}

	return newCondition(blobv1alpha1.ConditionAccessReady, container.Generation, metav1.ConditionFalse,
		ReasonRoleAssignmentsNotSupported, "this version of the operator does not create role assignments yet, "+
			"so the principals get no role on the container"), nil
}

func identityNotReady(container *blobv1alpha1.BlobContainer, message string) metav1.Condition {
	return newCondition(blobv1alpha1.ConditionAccessReady, container.Generation, metav1.ConditionFalse,
		identityref.ReasonIdentityNotReady, shortened(message))
}

// identityKeys returns the keys of a BlobContainer for
// blobContainerIdentityField.
func identityKeys(obj client.Object) []string {
	container, ok := obj.(*blobv1alpha1.BlobContainer)
	if !ok {
		return nil
	}

	identities := blob.IdentityRefs(container)
	keys := make([]string, 0, len(identities))
	for _, identity := range identities {
		keys = append(keys, identity.String())
	}

	return keys
}

// containersOfIdentity returns a request for each BlobContainer in the
// cluster that refers to the ApplicationIdentity obj.
func (r *BlobContainerReconciler) containersOfIdentity(ctx context.Context, obj client.Object) []ctrl.Request {
	return r.containerRequests(ctx, obj, client.MatchingFields{
		blobContainerIdentityField: client.ObjectKeyFromObject(obj).String(),
	})
}
