// Package asodelete prepares Azure Service Operator (ASO) objects before
// Kubernetes removes the DIS object that is their owner. When Kubernetes starts
// to delete an ASO object, ASO reads the reconcile policy of the object. The
// policy tells ASO to delete the Azure resource or to keep it.
//
// A team can delete the DIS object before the operator writes a changed deletion
// policy to the ASO object. ASO then uses the old policy. To prevent this, the
// operator adds a finalizer to the DIS object. When the DIS object has a
// deletion timestamp, the operator writes the policy to each ASO object that the
// DIS object controls. Then it removes the finalizer.
//
// If the DIS object is the only owner of the ASO object, Kubernetes garbage
// collection then deletes the ASO object. When spec.owner of the ASO object
// gives the name of a Kubernetes object, ASO adds a second owner reference.
// Garbage collection then keeps the ASO object. As a result, the operator must
// call EnsureDeleted for this ASO object. The operator can remove the finalizer
// when EnsureDeleted returns true, or when the API server has no such object.
//
// When a person deletes the namespace, Kubernetes deletes the ASO object and
// does not wait for the finalizer. Kubernetes does the same when a person tells
// it to delete the owned objects before their owner. As a result, the operator
// must also write the policy each time that it reconciles the DIS object. After
// ASO tells Azure to delete a resource, a change of the policy does not stop
// Azure.
//
// Each patch and each request to delete an object has an optimistic lock. If
// the object changed after the operator read it, the API server refuses the
// request with a conflict. The operator must then read the object again. When a
// patch fails, the object in memory has the same values as before the call.
package asodelete

import (
	"context"
	"fmt"
	"reflect"

	"github.com/Azure/azure-service-operator/v2/pkg/common/annotations"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
)

// deletionPolicyDelete is the deletion policy that tells the operator to delete
// the Azure resource. The CRDs of all DIS operators use this value.
const deletionPolicyDelete = "Delete"

// ReconcilePolicy returns the ASO reconcile policy for the deletion policy of a
// DIS object. For "Delete", it returns manage, and ASO deletes the Azure
// resource. For all other values and for an empty value, it returns
// detach-on-delete, and ASO keeps the Azure resource. An operator can have a
// different default for an empty value. It must then replace the empty value
// before it calls ReconcilePolicy.
//
// Always write a policy to an ASO object. If the object has no policy, ASO uses
// the policy of the namespace or its own default.
func ReconcilePolicy[P ~string](deletionPolicy P) annotations.ReconcilePolicyValue {
	if deletionPolicy == deletionPolicyDelete {
		return annotations.ReconcilePolicyManage
	}
	return annotations.ReconcilePolicyDetachOnDelete
}

// WriteReconcilePolicy writes policy to the ASO object obj and changes no other
// field. The caller must read obj before it calls WriteReconcilePolicy. The
// result is nil when the stored object has the policy, and also when the object
// does not exist. When the API server accepts the patch, obj becomes the stored
// object.
//
// The policy must be manage or detach-on-delete. For all other values,
// WriteReconcilePolicy returns an error and writes nothing. The reason is that
// ASO uses its default for a policy that it does not know.
//
// In two conditions, WriteReconcilePolicy keeps the policy that obj has, and the
// result is nil when the stored object has that policy:
//
//   - obj has the policy skip. A person or an operator sets skip to stop ASO.
//     With skip, ASO does not delete the Azure resource.
//   - The policy is manage and obj has a deletion timestamp. Kubernetes started
//     to delete obj with a policy that keeps the Azure resource, and that
//     decision stays.
//
// WriteReconcilePolicy always sends a patch, because the cache can give an old
// version of obj. When the policy does not change, the patch changes no field,
// but the API server compares the versions.
//
// An admission webhook can change the policy in the patch. The result is then
// an error, and obj is the stored object with the policy of the webhook.
func WriteReconcilePolicy(
	ctx context.Context,
	c client.Writer,
	obj client.Object,
	policy annotations.ReconcilePolicyValue,
) error {
	return client.IgnoreNotFound(writePolicy(ctx, c, obj, policy))
}

// writePolicy does the work of WriteReconcilePolicy. If the object does not
// exist, the result is a NotFound error.
func writePolicy(
	ctx context.Context,
	c client.Writer,
	obj client.Object,
	policy annotations.ReconcilePolicyValue,
) error {
	if policy != annotations.ReconcilePolicyManage && policy != annotations.ReconcilePolicyDetachOnDelete {
		return fmt.Errorf("the reconcile policy %q is not manage or detach-on-delete", policy)
	}

	before, patch := lockedPatch(obj)
	current := annotations.ReconcilePolicyValue(obj.GetAnnotations()[annotations.ReconcilePolicy])
	if current == annotations.ReconcilePolicySkip ||
		policy == annotations.ReconcilePolicyManage && !obj.GetDeletionTimestamp().IsZero() {
		policy = current
	} else {
		values := obj.GetAnnotations()
		if values == nil {
			values = map[string]string{}
		}
		values[annotations.ReconcilePolicy] = string(policy)
		obj.SetAnnotations(values)
	}

	if err := c.Patch(ctx, obj, patch); err != nil {
		restore(obj, before)
		return err
	}
	// After the patch, obj has the value that the API server stored.
	if stored := obj.GetAnnotations()[annotations.ReconcilePolicy]; stored != string(policy) {
		return fmt.Errorf("the stored object has the reconcile policy %q, not %q", stored, policy)
	}
	return nil
}

// EnsureDeleted writes policy to the ASO object obj and then deletes the object
// from Kubernetes. The result is true when no object with this name exists. The
// result is false when the object exists, for example while ASO deletes the
// Azure resource. The caller must then keep the finalizer of the DIS object.
// After an interval, the caller must read the object and call EnsureDeleted
// again. If the API server has no such object, the caller can remove the
// finalizer. The interval is necessary, because an ASO object without a
// controller reference sends no event to the operator.
//
// The caller must read obj from the API server, because the cache can miss a
// new object. The caller must also make sure that obj belongs to the DIS
// object, because EnsureDeleted does not examine the owner.
//
// EnsureDeleted writes the policy as WriteReconcilePolicy does: it can keep the
// policy that obj has, and it changes obj. If it cannot write the policy, it
// does not delete the object. If the object changed after the caller read it,
// the result is a conflict, and EnsureDeleted does not delete the object. If a
// new object has the same name, the result is a conflict or false, and the new
// object stays. The caller must then read the object again.
//
// apiReader must read from the API server, because the cache can be old.
func EnsureDeleted(
	ctx context.Context,
	c client.Writer,
	apiReader client.Reader,
	obj client.Object,
	policy annotations.ReconcilePolicyValue,
) (deleted bool, err error) {
	err = writePolicy(ctx, c, obj, policy)
	if err == nil && obj.GetDeletionTimestamp().IsZero() {
		version := obj.GetResourceVersion()
		err = c.Delete(ctx, obj, client.Preconditions{ResourceVersion: &version})
	}
	if client.IgnoreNotFound(err) != nil {
		return false, err
	}

	// A copy receives the stored object, so that obj does not become a new
	// object that has the same name.
	stored := obj.DeepCopyObject().(client.Object)
	err = apiReader.Get(ctx, client.ObjectKeyFromObject(obj), stored)
	return apierrors.IsNotFound(err), client.IgnoreNotFound(err)
}

// AddFinalizer adds finalizer to obj and writes only the finalizers. If obj has
// the finalizer, AddFinalizer writes nothing. When the API server accepts the
// patch, obj becomes the stored object.
func AddFinalizer(ctx context.Context, c client.Writer, obj client.Object, finalizer string) error {
	return changeFinalizer(ctx, c, obj, finalizer, controllerutil.AddFinalizer)
}

// RemoveFinalizer removes finalizer from obj and writes only the finalizers. If
// obj does not have the finalizer, RemoveFinalizer writes nothing. If the object
// does not exist, the result is a NotFound error. After a conflict, the deletion
// policy can be different. The caller must then write the reconcile policy again
// before it removes the finalizer.
func RemoveFinalizer(ctx context.Context, c client.Writer, obj client.Object, finalizer string) error {
	return changeFinalizer(ctx, c, obj, finalizer, controllerutil.RemoveFinalizer)
}

// changeFinalizer calls change to add or to remove finalizer. When change
// returns true, changeFinalizer sends a patch with the finalizers of obj.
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
		restore(obj, before)
		return err
	}
	return nil
}

// lockedPatch returns a copy of obj and a merge patch. The patch contains the
// changes that the caller makes to obj after this call. It also contains the
// resource version of obj. The API server refuses the patch when the stored
// object has a different version. If the patch fails, the caller uses the copy
// to give obj its old values.
func lockedPatch(obj client.Object) (client.Object, client.Patch) {
	before := obj.DeepCopyObject().(client.Object)
	return before, client.MergeFromWithOptions(before, client.MergeFromWithOptimisticLock{})
}

// restore gives obj all the values of before. The client can change each field
// of obj when it cannot decode the response of the API server.
func restore(obj, before client.Object) {
	reflect.ValueOf(obj).Elem().Set(reflect.ValueOf(before).Elem())
}
