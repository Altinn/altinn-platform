// Package asodelete contains the steps before the delete of a DIS object that
// owns Azure Service Operator (ASO) objects. ASO reads the reconcile policy of
// an ASO object when it handles the delete, and then deletes or keeps the Azure
// resource. A delete can come before the reconcile of a changed deletion policy.
// Thus the operator has a finalizer on the DIS object. At the delete, it writes
// the current policy to each ASO object that the DIS object controls, and then
// removes the finalizer.
//
// Kubernetes garbage collection then deletes the ASO object, but only when the
// DIS object is its only owner. When spec.owner of the ASO object is a
// Kubernetes object, ASO adds a second owner reference, and the ASO object
// stays. The operator must delete such an object before it removes the
// finalizer.
//
// A delete of the namespace and a foreground delete do not wait for the
// finalizer. Thus the operator also writes the policy in each reconcile. The
// policy has no effect on an Azure delete that ASO has in progress.
//
// Each write has an optimistic lock: the API server refuses it with a conflict
// when the object changed after the read. The operator then reads the object
// again. After a failed write, the object in memory is the same as before the
// call.
package asodelete

import (
	"context"
	"fmt"

	"github.com/Azure/azure-service-operator/v2/pkg/common/annotations"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
)

// deletionPolicyDelete is the value of a deletion policy that deletes the
// Azure resource. It is the same in the CRDs of all DIS operators.
const deletionPolicyDelete = "Delete"

// ReconcilePolicy returns the ASO reconcile policy for the deletion policy of a
// DIS object. "Delete" gives manage, and ASO then deletes the Azure resource.
// All other values, also an empty one, give detach-on-delete, and the Azure
// resource stays. An operator with a different default applies it before the
// call. Always set the policy on an ASO object. Without the annotation, ASO uses
// the policy of the namespace or its own default.
func ReconcilePolicy[P ~string](deletionPolicy P) annotations.ReconcilePolicyValue {
	if deletionPolicy == deletionPolicyDelete {
		return annotations.ReconcilePolicyManage
	}
	return annotations.ReconcilePolicyDetachOnDelete
}

// WriteReconcilePolicy writes policy to the ASO object obj and changes no other
// field. It replaces each other policy, also skip. The caller reads obj before
// the call. The result is nil when the stored object has the policy, or when the
// object does not exist. After a successful write, obj is the stored object.
//
// The policy must be manage or detach-on-delete. Each other value is an error
// with no write, because ASO uses its default for a value that it does not know.
//
// WriteReconcilePolicy sends the patch also when obj has the policy, because
// obj can be an old version from the cache. The patch then changes no field, but
// the API server compares the version.
func WriteReconcilePolicy(
	ctx context.Context,
	c client.Writer,
	obj client.Object,
	policy annotations.ReconcilePolicyValue,
) error {
	if policy != annotations.ReconcilePolicyManage && policy != annotations.ReconcilePolicyDetachOnDelete {
		return fmt.Errorf("the reconcile policy %q is not manage or detach-on-delete", policy)
	}

	before, patch := lockedPatch(obj)
	values := obj.GetAnnotations()
	if values == nil {
		values = map[string]string{}
	}
	values[annotations.ReconcilePolicy] = string(policy)
	obj.SetAnnotations(values)

	if err := c.Patch(ctx, obj, patch); err != nil {
		obj.SetAnnotations(before.GetAnnotations())
		return client.IgnoreNotFound(err)
	}
	// An admission webhook can change the annotation. obj is now the response
	// of the API server, so it has the stored value.
	if stored := obj.GetAnnotations()[annotations.ReconcilePolicy]; stored != string(policy) {
		return fmt.Errorf("the stored object has the reconcile policy %q, not %q", stored, policy)
	}
	return nil
}

// AddFinalizer adds finalizer to obj and writes only the finalizers. It writes
// nothing when obj has the finalizer. After a successful write, obj is the
// stored object.
func AddFinalizer(ctx context.Context, c client.Writer, obj client.Object, finalizer string) error {
	return changeFinalizer(ctx, c, obj, finalizer, controllerutil.AddFinalizer)
}

// RemoveFinalizer removes finalizer from obj and writes only the finalizers. It
// writes nothing when obj does not have the finalizer. A not found error means
// that the object is already gone. After a conflict, write the reconcile policy
// again before the next remove, because the deletion policy can be different.
func RemoveFinalizer(ctx context.Context, c client.Writer, obj client.Object, finalizer string) error {
	return changeFinalizer(ctx, c, obj, finalizer, controllerutil.RemoveFinalizer)
}

// changeFinalizer changes the finalizers of obj with change, and patches obj
// when change reports a difference.
func changeFinalizer(
	ctx context.Context,
	c client.Writer,
	obj client.Object,
	finalizer string,
	change func(client.Object, string) bool,
) error {
	before, patch := lockedPatch(obj)
	if !change(obj, finalizer) {
		return nil
	}
	if err := c.Patch(ctx, obj, patch); err != nil {
		obj.SetFinalizers(before.GetFinalizers())
		return err
	}
	return nil
}

// lockedPatch returns a copy of obj and a merge patch with the changes that the
// caller makes to obj after this call. The patch contains the resource version
// of obj, so the API server refuses it when the stored object has a different
// version. The caller uses the copy to put obj back after a failed patch.
func lockedPatch(obj client.Object) (client.Object, client.Patch) {
	before := obj.DeepCopyObject().(client.Object)
	return before, client.MergeFromWithOptions(before, client.MergeFromWithOptimisticLock{})
}
