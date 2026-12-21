package controller

import (
	"context"
	"fmt"

	authorizationv1 "github.com/Azure/azure-service-operator/v2/api/authorization/v1api20220401"
	dbforpostgresqlv1 "github.com/Azure/azure-service-operator/v2/api/dbforpostgresql/v20250801"
	networkv1 "github.com/Azure/azure-service-operator/v2/api/network/v1api20240601"
	"github.com/Azure/azure-service-operator/v2/pkg/common/annotations"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	apimeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/log"

	storagev1alpha1 "github.com/Altinn/altinn-platform/services/dis-pgsql-operator/api/v1alpha1"
	dbUtil "github.com/Altinn/altinn-platform/services/dis-pgsql-operator/internal/database"
)

const (
	// databaseServerEventAzureServerRetained is the reason of the event that
	// says that a delete of a DatabaseServer kept the Azure server.
	databaseServerEventAzureServerRetained = "AzureServerRetained"

	// databaseServerReasonDeleting is the reason of the Ready condition after
	// the delete of a DatabaseServer has started. It also marks that
	// status.deletionPolicy is the policy of that delete.
	databaseServerReasonDeleting = "Deleting"
)

// +kubebuilder:rbac:groups=events.k8s.io,resources=events,verbs=create;patch

// reconcileDeletionPolicy writes the deletion policy of db to its status and
// to its ASO objects.
//
// ASO deletes the Azure resource of an object that is deleted, unless the
// object has the reconcile policy detach-on-delete. A delete of the namespace
// deletes the ASO objects at the same time as the DatabaseServer, so the
// delete path is too late for them. Thus each reconcile keeps the policy on
// the objects.
func (r *DatabaseServerReconciler) reconcileDeletionPolicy(
	ctx context.Context,
	db *storagev1alpha1.DatabaseServer,
) error {
	policy := dbUtil.ResolveDeletionPolicy(db.Spec.ServerType, db.Spec.DeletionPolicy)
	if db.Status.DeletionPolicy != policy {
		db.Status.DeletionPolicy = policy
		if err := r.Status().Update(ctx, db); err != nil {
			return fmt.Errorf("update database server status with the deletion policy: %w", err)
		}
	}
	return r.writeReconcilePolicy(ctx, r.Client, db, policy)
}

// deletePolicy returns the deletion policy for the delete of db. The first pass
// of the delete takes the policy of the current spec, and writes it to the
// status with the reason Deleting. This covers a change of deletionPolicy that
// no reconcile has applied. The passes that follow use the policy in the
// status. So a change of the spec after the start of the delete does not give
// a mix of kept and deleted Azure objects. The result is found=false when the
// DatabaseServer is already gone.
func (r *DatabaseServerReconciler) deletePolicy(
	ctx context.Context,
	db *storagev1alpha1.DatabaseServer,
) (policy storagev1alpha1.DatabaseServerDeletionPolicy, found bool, err error) {
	ready := apimeta.FindStatusCondition(db.Status.Conditions, databaseServerConditionReady)
	if ready != nil && ready.Reason == databaseServerReasonDeleting && db.Status.DeletionPolicy != "" {
		return db.Status.DeletionPolicy, true, nil
	}

	policy = dbUtil.ResolveDeletionPolicy(db.Spec.ServerType, db.Spec.DeletionPolicy)
	db.Status.DeletionPolicy = policy
	apimeta.SetStatusCondition(&db.Status.Conditions, metav1.Condition{
		Type:               databaseServerConditionReady,
		Status:             metav1.ConditionFalse,
		Reason:             databaseServerReasonDeleting,
		Message:            fmt.Sprintf("The DatabaseServer is in deletion with the deletion policy %s", policy),
		ObservedGeneration: db.Generation,
	})
	// The update fails with a conflict when the DatabaseServer changed after
	// the read. The next pass then takes the policy of the new spec.
	if err := r.Status().Update(ctx, db); err != nil {
		if apierrors.IsNotFound(err) {
			return "", false, nil
		}
		return "", false, fmt.Errorf("update database server status with the policy of the delete: %w", err)
	}
	return policy, true, nil
}

// writeReconcilePolicy makes the ASO reconcile policy of each ASO object of db
// agree with policy: detach-on-delete for Retain, manage for Delete. An object
// without the annotation has the policy manage. The policy skip stays, because
// only a person sets it, and ASO deletes nothing in Azure with it. An object in
// deletion keeps the policy that it was deleted with.
func (r *DatabaseServerReconciler) writeReconcilePolicy(
	ctx context.Context,
	reader client.Reader,
	db *storagev1alpha1.DatabaseServer,
	policy storagev1alpha1.DatabaseServerDeletionPolicy,
) error {
	desired := annotations.ReconcilePolicyDetachOnDelete
	if policy == storagev1alpha1.DatabaseServerDeletionPolicyDelete {
		desired = annotations.ReconcilePolicyManage
	}

	objects, err := r.asoObjectsWithReconcilePolicy(ctx, reader, db)
	if err != nil {
		return err
	}
	for _, obj := range objects {
		current := annotations.ReconcilePolicyValue(obj.GetAnnotations()[annotations.ReconcilePolicy])
		if current == "" {
			current = annotations.ReconcilePolicyManage
		}
		if current == desired || current == annotations.ReconcilePolicySkip || !obj.GetDeletionTimestamp().IsZero() {
			continue
		}
		if err := r.patchReconcilePolicy(ctx, obj, desired); err != nil {
			return err
		}
	}
	return nil
}

// allowAzureDelete writes the reconcile policy manage to an ASO object that
// the operator deletes while the server stays, for example the role assignment
// of a debug access principal that is no longer in the spec. Without this, the
// policy of a server with Retain keeps the Azure resource of the object.
func (r *DatabaseServerReconciler) allowAzureDelete(ctx context.Context, obj client.Object) error {
	if obj.GetAnnotations()[annotations.ReconcilePolicy] != string(annotations.ReconcilePolicyDetachOnDelete) {
		return nil
	}
	return r.patchReconcilePolicy(ctx, obj, annotations.ReconcilePolicyManage)
}

// patchReconcilePolicy writes the ASO reconcile policy to obj.
func (r *DatabaseServerReconciler) patchReconcilePolicy(
	ctx context.Context,
	obj client.Object,
	policy annotations.ReconcilePolicyValue,
) error {
	before, ok := obj.DeepCopyObject().(client.Object)
	if !ok {
		return fmt.Errorf("copy %T %s/%s", obj, obj.GetNamespace(), obj.GetName())
	}
	objAnnotations := obj.GetAnnotations()
	if objAnnotations == nil {
		objAnnotations = map[string]string{}
	}
	objAnnotations[annotations.ReconcilePolicy] = string(policy)
	obj.SetAnnotations(objAnnotations)
	if err := r.Patch(ctx, obj, client.MergeFrom(before)); client.IgnoreNotFound(err) != nil {
		return fmt.Errorf("write the reconcile policy to %T %s/%s: %w", obj, obj.GetNamespace(), obj.GetName(), err)
	}
	log.FromContext(ctx).Info("wrote the ASO reconcile policy",
		"kind", fmt.Sprintf("%T", obj),
		"name", obj.GetName(),
		"reconcilePolicy", string(policy),
	)
	return nil
}

// asoObjectsWithReconcilePolicy returns the ASO objects of db that get the
// reconcile policy of the deletion policy: the server, its parameters, its
// administrator, the debug access role assignments, the private DNS zone and
// its links. The backup instance and the databases always have
// detach-on-delete. An object that a different owner controls is not in the
// result. That is, for example, an object of a deleted DatabaseServer with the
// same name that garbage collection has not removed yet.
func (r *DatabaseServerReconciler) asoObjectsWithReconcilePolicy(
	ctx context.Context,
	reader client.Reader,
	db *storagev1alpha1.DatabaseServer,
) ([]client.Object, error) {
	var objects []client.Object
	seen := map[string]struct{}{}
	add := func(obj client.Object) {
		key := fmt.Sprintf("%T/%s", obj, obj.GetName())
		if _, ok := seen[key]; ok {
			return
		}
		if owner := metav1.GetControllerOf(obj); owner == nil || owner.UID == db.UID {
			seen[key] = struct{}{}
			objects = append(objects, obj)
		}
	}

	// The delete path deletes the server, the links and the zone by name, so
	// the read of them is by name too. A read by the server label misses an
	// object without the label. A server from before the zone rename has a
	// zone with the Azure name. Only a dedicated server has a zone and links.
	named := []struct {
		name string
		obj  client.Object
	}{
		{db.Name, &dbforpostgresqlv1.FlexibleServer{}},
		{fmt.Sprintf("%s-admin", db.Name), &dbforpostgresqlv1.FlexibleServersAdministrator{}},
	}
	if databaseServerMode(db) == storagev1alpha1.DatabaseServerModeDedicated {
		named = append(named, []struct {
			name string
			obj  client.Object
		}{
			{dbVNetLinkNameForDatabaseServer(db), &networkv1.PrivateDnsZonesVirtualNetworkLink{}},
			{aksVNetLinkNameForDatabaseServer(db), &networkv1.PrivateDnsZonesVirtualNetworkLink{}},
			{zoneCRNameForDatabaseServer(db), &networkv1.PrivateDnsZone{}},
			{zoneAzureNameForDatabaseServer(db), &networkv1.PrivateDnsZone{}},
		}...)
	}
	for _, child := range named {
		err := reader.Get(ctx, types.NamespacedName{Name: child.name, Namespace: db.Namespace}, child.obj)
		if client.IgnoreNotFound(err) != nil {
			return nil, fmt.Errorf("get %T %s/%s: %w", child.obj, db.Namespace, child.name, err)
		}
		if err == nil {
			add(child.obj)
		}
	}

	for _, list := range []client.ObjectList{
		&dbforpostgresqlv1.FlexibleServersConfigurationList{},
		&authorizationv1.RoleAssignmentList{},
	} {
		if err := reader.List(ctx, list,
			client.InNamespace(db.Namespace),
			client.MatchingLabels{databaseServerNameLabelKey: db.Name},
		); err != nil {
			return nil, fmt.Errorf("list %T of DatabaseServer %s/%s: %w", list, db.Namespace, db.Name, err)
		}
		if err := apimeta.EachListItem(list, func(item runtime.Object) error {
			obj, ok := item.(client.Object)
			if !ok {
				return fmt.Errorf("%T is not a client.Object", item)
			}
			add(obj)
			return nil
		}); err != nil {
			return nil, err
		}
	}
	return objects, nil
}

// recordAzureServerRetained writes an event and a log line that say that the
// delete of db kept the Azure server. The event stays for a short time after
// the DatabaseServer is gone, and the log line stays longer.
func (r *DatabaseServerReconciler) recordAzureServerRetained(
	ctx context.Context,
	db *storagev1alpha1.DatabaseServer,
) {
	// Without a resource ID, Azure never reported a server to the operator.
	if db.Status.ResourceID == "" {
		return
	}
	log.FromContext(ctx).Info("kept the Azure server of the deleted DatabaseServer",
		"serverName", db.Status.ServerName,
		"resourceID", db.Status.ResourceID,
	)
	if r.Recorder == nil {
		return
	}
	r.Recorder.Eventf(db, nil, corev1.EventTypeNormal, databaseServerEventAzureServerRetained, "Delete",
		"The delete kept the Azure server %s (resource ID %s), because the deletion policy is %s",
		db.Status.ServerName,
		db.Status.ResourceID,
		storagev1alpha1.DatabaseServerDeletionPolicyRetain,
	)
}
