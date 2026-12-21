package controller

import (
	"context"
	"testing"

	authorizationv1 "github.com/Azure/azure-service-operator/v2/api/authorization/v1api20220401"
	dbforpostgresqlv1 "github.com/Azure/azure-service-operator/v2/api/dbforpostgresql/v20250801"
	networkv1 "github.com/Azure/azure-service-operator/v2/api/network/v1api20240601"
	"github.com/Azure/azure-service-operator/v2/pkg/common/annotations"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	storagev1alpha1 "github.com/Altinn/altinn-platform/services/dis-pgsql-operator/api/v1alpha1"
)

const (
	testASOFinalizer = "serviceoperator.azure.com/finalizer"
	testPolicyDetach = string(annotations.ReconcilePolicyDetachOnDelete)
	testPolicyManage = string(annotations.ReconcilePolicyManage)
)

// deletionFixture returns a prod server in deletion, and a scheme with the ASO
// kinds that follow the deletion policy.
func deletionFixture(t *testing.T) (*storagev1alpha1.DatabaseServer, *runtime.Scheme) {
	t.Helper()
	scheme := runtime.NewScheme()
	for _, add := range []func(*runtime.Scheme) error{
		storagev1alpha1.AddToScheme, dbforpostgresqlv1.AddToScheme, networkv1.AddToScheme, authorizationv1.AddToScheme,
	} {
		if err := add(scheme); err != nil {
			t.Fatalf("add to scheme: %v", err)
		}
	}

	now := metav1.Now()
	db := &storagev1alpha1.DatabaseServer{
		ObjectMeta: metav1.ObjectMeta{
			Name:              "app-one-db",
			Namespace:         "team-a",
			UID:               "db-uid",
			Finalizers:        []string{databaseServerFinalizer},
			DeletionTimestamp: &now,
		},
		Spec: storagev1alpha1.DatabaseServerSpec{ServerType: "prod"},
	}
	return db, scheme
}

// asoChild sets the name, the reconcile policy and the owner of an ASO object
// of db. The object has no server label.
func asoChild[T client.Object](
	t *testing.T,
	db *storagev1alpha1.DatabaseServer,
	scheme *runtime.Scheme,
	obj T,
	name, policy string,
) T {
	t.Helper()
	obj.SetName(name)
	obj.SetNamespace(db.Namespace)
	obj.SetAnnotations(map[string]string{annotations.ReconcilePolicy: policy})
	if err := controllerutil.SetControllerReference(db, obj, scheme); err != nil {
		t.Fatalf("set controller reference: %v", err)
	}
	return obj
}

func reconcilePolicyOf(t *testing.T, c client.Client, obj client.Object) string {
	t.Helper()
	if err := c.Get(context.Background(), client.ObjectKeyFromObject(obj), obj); err != nil {
		t.Fatalf("get %T %s: %v", obj, obj.GetName(), err)
	}
	return obj.GetAnnotations()[annotations.ReconcilePolicy]
}

// TestReconcileDeleteWritesPolicyOfCurrentSpec shows that the delete path
// writes the policy of the spec to the ASO objects when no reconcile has
// applied a change of deletionPolicy. The objects have no server label, as the
// delete path must find them by name.
func TestReconcileDeleteWritesPolicyOfCurrentSpec(t *testing.T) {
	db, scheme := deletionFixture(t)
	db.Spec.Mode = storagev1alpha1.DatabaseServerModeShared
	db.Spec.DeletionPolicy = storagev1alpha1.DatabaseServerDeletionPolicyDelete
	db.Status.DeletionPolicy = storagev1alpha1.DatabaseServerDeletionPolicyRetain
	server := asoChild(t, db, scheme, &dbforpostgresqlv1.FlexibleServer{}, db.Name, testPolicyDetach)
	admin := asoChild(t, db, scheme, &dbforpostgresqlv1.FlexibleServersAdministrator{}, db.Name+"-admin", testPolicyDetach)
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(db, server, admin).WithStatusSubresource(db).Build()
	r := &DatabaseServerReconciler{Client: c, Scheme: scheme}

	if _, err := r.reconcileDelete(context.Background(), db); err != nil {
		t.Fatalf("reconcileDelete: %v", err)
	}
	for _, obj := range []client.Object{server, admin} {
		if got := reconcilePolicyOf(t, c, obj); got != testPolicyManage {
			t.Errorf("reconcile policy of %T = %q, want %q", obj, got, testPolicyManage)
		}
	}
	err := c.Get(context.Background(), client.ObjectKeyFromObject(db), &storagev1alpha1.DatabaseServer{})
	if !apierrors.IsNotFound(err) {
		t.Fatalf("the DatabaseServer is not released: %v", err)
	}
}

// TestReconcileDeleteKeepsPolicyOfFirstPass shows that a change of
// deletionPolicy after the start of the delete does not change the policy of
// the delete.
func TestReconcileDeleteKeepsPolicyOfFirstPass(t *testing.T) {
	db, scheme := deletionFixture(t)
	db.Spec.DeletionPolicy = storagev1alpha1.DatabaseServerDeletionPolicyDelete
	db.Status.DeletionPolicy = storagev1alpha1.DatabaseServerDeletionPolicyRetain
	db.Status.Conditions = []metav1.Condition{{
		Type:               databaseServerConditionReady,
		Status:             metav1.ConditionFalse,
		Reason:             databaseServerReasonDeleting,
		LastTransitionTime: metav1.Now(),
	}}
	// The ASO finalizer keeps the zone, so the delete does not complete.
	zone := asoChild(t, db, scheme, &networkv1.PrivateDnsZone{}, db.Name, testPolicyDetach)
	zone.Finalizers = []string{testASOFinalizer}
	admin := asoChild(t, db, scheme, &dbforpostgresqlv1.FlexibleServersAdministrator{}, db.Name+"-admin", testPolicyDetach)
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(db, zone, admin).WithStatusSubresource(db).Build()
	r := &DatabaseServerReconciler{Client: c, Scheme: scheme}

	result, err := r.reconcileDelete(context.Background(), db)
	if err != nil {
		t.Fatalf("reconcileDelete: %v", err)
	}
	if result.RequeueAfter != databaseServerDeleteRequeueInterval {
		t.Fatalf("requeue = %v, want a wait for the zone", result.RequeueAfter)
	}
	for _, obj := range []client.Object{zone, admin} {
		if got := reconcilePolicyOf(t, c, obj); got != testPolicyDetach {
			t.Errorf("reconcile policy of %T = %q, want %q", obj, got, testPolicyDetach)
		}
	}
	if zone.DeletionTimestamp.IsZero() {
		t.Errorf("the operator did not delete the zone")
	}
}

// TestPruneDebugAccessRoleAssignmentDeletesInAzure shows that the role
// assignment of a removed debug access principal gets the reconcile policy
// manage before its delete, also on a server with Retain, and that it keeps
// that policy while it is in deletion.
func TestPruneDebugAccessRoleAssignmentDeletesInAzure(t *testing.T) {
	db, scheme := deletionFixture(t)
	db.DeletionTimestamp = nil
	assignment := asoChild(t, db, scheme, &authorizationv1.RoleAssignment{}, "app-one-db-dbg-ra-1", testPolicyDetach)
	assignment.Labels = map[string]string{
		databaseServerNameLabelKey:   db.Name,
		debugAccessComponentLabelKey: debugAccessComponentLabelValue,
	}
	assignment.Finalizers = []string{testASOFinalizer}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(db, assignment).WithStatusSubresource(db).Build()
	r := &DatabaseServerReconciler{Client: c, Scheme: scheme}
	ctx := context.Background()

	if err := r.pruneDebugAccessRoleAssignments(ctx, db, nil); err != nil {
		t.Fatalf("pruneDebugAccessRoleAssignments: %v", err)
	}
	if got := reconcilePolicyOf(t, c, assignment); got != testPolicyManage {
		t.Fatalf("reconcile policy after the prune = %q, want %q", got, testPolicyManage)
	}
	if assignment.DeletionTimestamp.IsZero() {
		t.Fatalf("the operator did not delete the role assignment")
	}

	if err := r.writeReconcilePolicy(ctx, c, db, storagev1alpha1.DatabaseServerDeletionPolicyRetain); err != nil {
		t.Fatalf("writeReconcilePolicy: %v", err)
	}
	if got := reconcilePolicyOf(t, c, assignment); got != testPolicyManage {
		t.Fatalf("reconcile policy in deletion = %q, want %q", got, testPolicyManage)
	}
}
