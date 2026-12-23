package controller

import (
	"context"
	"strings"
	"testing"

	authorizationv1 "github.com/Azure/azure-service-operator/v2/api/authorization/v1api20220401"
	dbforpostgresqlv1 "github.com/Azure/azure-service-operator/v2/api/dbforpostgresql/v20250801"
	networkv1 "github.com/Azure/azure-service-operator/v2/api/network/v1api20240601"
	"github.com/Azure/azure-service-operator/v2/pkg/common/annotations"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/tools/events"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	storagev1alpha1 "github.com/Altinn/altinn-platform/services/dis-pgsql-operator/api/v1alpha1"
)

const (
	testASOFinalizer   = "serviceoperator.azure.com/finalizer"
	testServerTypeProd = "prod"
	testPolicyDetach   = string(annotations.ReconcilePolicyDetachOnDelete)
	testPolicyManage   = string(annotations.ReconcilePolicyManage)
)

// deletionFixture returns a prod server in deletion, and a scheme with the ASO
// kinds that follow the deletion policy.
func deletionFixture(t *testing.T) (*storagev1alpha1.DatabaseServer, *runtime.Scheme) {
	t.Helper()
	scheme := runtime.NewScheme()
	for _, add := range []func(*runtime.Scheme) error{
		storagev1alpha1.AddToScheme, dbforpostgresqlv1.AddToScheme, networkv1.AddToScheme, authorizationv1.AddToScheme,
		corev1.AddToScheme,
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
		Spec: storagev1alpha1.DatabaseServerSpec{ServerType: testServerTypeProd},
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

// TestReconcileDeleteWritesPolicyBeforeDelete shows that the first pass of a
// delete with Retain writes detach-on-delete to an object without that policy
// before it deletes the object.
func TestReconcileDeleteWritesPolicyBeforeDelete(t *testing.T) {
	db, scheme := deletionFixture(t)
	// The ASO finalizer keeps the server, as ASO does until it has handled the delete.
	server := asoChild(t, db, scheme, &dbforpostgresqlv1.FlexibleServer{}, db.Name, testPolicyManage)
	server.Finalizers = []string{testASOFinalizer}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(db, server).WithStatusSubresource(db).Build()
	r := &DatabaseServerReconciler{Client: c, Scheme: scheme}

	result, err := r.reconcileDelete(context.Background(), db)
	if err != nil {
		t.Fatalf("reconcileDelete: %v", err)
	}
	if result.RequeueAfter != databaseServerDeleteRequeueInterval {
		t.Fatalf("requeue = %v, want a wait for the server", result.RequeueAfter)
	}
	if got := reconcilePolicyOf(t, c, server); got != testPolicyDetach {
		t.Fatalf("reconcile policy = %q, want %q", got, testPolicyDetach)
	}
	if server.DeletionTimestamp.IsZero() {
		t.Fatalf("the operator did not delete the server")
	}
}

// TestReconcileDeleteReportsRetainedServer shows that a delete with Retain
// reports the Azure server when only ASO has its resource ID.
func TestReconcileDeleteReportsRetainedServer(t *testing.T) {
	db, scheme := deletionFixture(t)
	db.Spec.Mode = storagev1alpha1.DatabaseServerModeShared
	db.Status.ServerName = "app-one-db-test"
	serverID := "/subscriptions/00000000-0000-0000-0000-000000000000/resourceGroups/test-rg" +
		"/providers/Microsoft.DBforPostgreSQL/flexibleServers/app-one-db-test"
	server := asoChild(t, db, scheme, &dbforpostgresqlv1.FlexibleServer{}, db.Name, testPolicyDetach)
	server.Status.Id = &serverID
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(db, server).WithStatusSubresource(db).Build()
	recorder := events.NewFakeRecorder(1)
	r := &DatabaseServerReconciler{Client: c, Scheme: scheme, Recorder: recorder}

	if _, err := r.reconcileDelete(context.Background(), db); err != nil {
		t.Fatalf("reconcileDelete: %v", err)
	}
	select {
	case event := <-recorder.Events:
		if !strings.Contains(event, databaseServerEventAzureServerRetained) || !strings.Contains(event, serverID) {
			t.Fatalf("event = %q, want the reason and the resource ID", event)
		}
	default:
		t.Fatalf("no event for the retained server")
	}
}

// TestWriteReconcilePolicyOnObjectInDeletion shows that an object in deletion
// gets detach-on-delete, but never manage. A server parameter that the
// operator removed stays in deletion while the Azure server exists.
func TestWriteReconcilePolicyOnObjectInDeletion(t *testing.T) {
	tests := []struct {
		name    string
		current string
		policy  storagev1alpha1.DatabaseServerDeletionPolicy
		want    string
	}{
		{"Retain releases an object with manage", testPolicyManage, storagev1alpha1.DatabaseServerDeletionPolicyRetain, testPolicyDetach},
		{"Delete keeps detach-on-delete", testPolicyDetach, storagev1alpha1.DatabaseServerDeletionPolicyDelete, testPolicyDetach},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db, scheme := deletionFixture(t)
			db.DeletionTimestamp = nil
			parameter := asoChild(t, db, scheme, &dbforpostgresqlv1.FlexibleServersConfiguration{}, "app-one-db-param", tt.current)
			parameter.Labels = map[string]string{databaseServerNameLabelKey: db.Name}
			parameter.Finalizers = []string{testASOFinalizer}
			now := metav1.Now()
			parameter.DeletionTimestamp = &now
			c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(db, parameter).WithStatusSubresource(db).Build()
			r := &DatabaseServerReconciler{Client: c, Scheme: scheme}

			if err := r.writeReconcilePolicy(context.Background(), db, tt.policy, false); err != nil {
				t.Fatalf("writeReconcilePolicy: %v", err)
			}
			if got := reconcilePolicyOf(t, c, parameter); got != tt.want {
				t.Fatalf("reconcile policy = %q, want %q", got, tt.want)
			}
		})
	}
}

// TestPruneDebugAccessRoleAssignmentDeletesInAzure shows that the role
// assignment of a removed debug access principal gets the reconcile policy
// manage before its delete, also on a server with Retain, and that it keeps
// that policy while it is in deletion. With a stale cache, the list calls give
// the role assignment as it was before the operator wrote detach-on-delete.
func TestPruneDebugAccessRoleAssignmentDeletesInAzure(t *testing.T) {
	for _, staleCache := range []bool{false, true} {
		name := "current cache"
		if staleCache {
			name = "stale cache"
		}
		t.Run(name, func(t *testing.T) {
			db, scheme := deletionFixture(t)
			db.DeletionTimestamp = nil
			assignment := asoChild(t, db, scheme, &authorizationv1.RoleAssignment{}, "app-one-db-dbg-ra-1", testPolicyManage)
			assignment.Labels = map[string]string{
				databaseServerNameLabelKey:   db.Name,
				debugAccessComponentLabelKey: debugAccessComponentLabelValue,
			}
			assignment.Finalizers = []string{testASOFinalizer}
			ctx := context.Background()

			var stale *authorizationv1.RoleAssignment
			builder := fake.NewClientBuilder().WithScheme(scheme).WithObjects(db, assignment).WithStatusSubresource(db)
			if staleCache {
				builder = builder.WithInterceptorFuncs(interceptor.Funcs{
					List: func(ctx context.Context, c client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
						assignments, ok := list.(*authorizationv1.RoleAssignmentList)
						if !ok || stale == nil {
							return c.List(ctx, list, opts...)
						}
						assignments.Items = []authorizationv1.RoleAssignment{*stale.DeepCopy()}
						return nil
					},
				})
			}
			c := builder.Build()
			r := &DatabaseServerReconciler{Client: c, Scheme: scheme}

			if err := c.Get(ctx, client.ObjectKeyFromObject(assignment), assignment); err != nil {
				t.Fatalf("get role assignment: %v", err)
			}
			stale = assignment.DeepCopy()
			if err := r.patchReconcilePolicy(ctx, assignment, annotations.ReconcilePolicyDetachOnDelete); err != nil {
				t.Fatalf("write detach-on-delete: %v", err)
			}

			if err := r.pruneDebugAccessRoleAssignments(ctx, db, nil); err != nil {
				t.Fatalf("pruneDebugAccessRoleAssignments: %v", err)
			}
			if got := reconcilePolicyOf(t, c, assignment); got != testPolicyManage {
				t.Fatalf("reconcile policy after the prune = %q, want %q", got, testPolicyManage)
			}
			if assignment.DeletionTimestamp.IsZero() {
				t.Fatalf("the operator did not delete the role assignment")
			}

			if err := r.writeReconcilePolicy(ctx, db, storagev1alpha1.DatabaseServerDeletionPolicyRetain, false); err != nil {
				t.Fatalf("writeReconcilePolicy: %v", err)
			}
			if got := reconcilePolicyOf(t, c, assignment); got != testPolicyManage {
				t.Fatalf("reconcile policy in deletion = %q, want %q", got, testPolicyManage)
			}
		})
	}
}

// TestNewASOObjectHasReconcilePolicy shows that a new ASO object has the
// reconcile policy of the deletion policy from its create, and that an update
// does not change a policy that a person set.
func TestNewASOObjectHasReconcilePolicy(t *testing.T) {
	tests := []struct {
		name       string
		serverType string
		want       string
	}{
		{"Retain is the default of a prod server", testServerTypeProd, testPolicyDetach},
		{"Delete is the default of a dev server", "dev", testPolicyManage},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db, scheme := deletionFixture(t)
			db.DeletionTimestamp = nil
			db.Spec.ServerType = tt.serverType
			c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(db).WithStatusSubresource(db).Build()
			r := &DatabaseServerReconciler{Client: c, Scheme: scheme}
			ctx := context.Background()

			parameter := &dbforpostgresqlv1.FlexibleServersConfiguration{
				ObjectMeta: metav1.ObjectMeta{Name: "app-one-db-param", Namespace: db.Namespace},
			}
			if err := r.ensureFlexibleServerConfigurationWithLabels(ctx, db, parameter.Name, "max_connections", "100", nil); err != nil {
				t.Fatalf("ensureFlexibleServerConfigurationWithLabels: %v", err)
			}
			if got := reconcilePolicyOf(t, c, parameter); got != tt.want {
				t.Errorf("reconcile policy of the new server parameter = %q, want %q", got, tt.want)
			}

			assignment := &authorizationv1.RoleAssignment{
				ObjectMeta: metav1.ObjectMeta{Name: "app-one-db-dbg-ra-1", Namespace: db.Namespace},
			}
			if err := r.upsertDebugAccessRoleAssignment(ctx, db, assignment.DeepCopy()); err != nil {
				t.Fatalf("upsertDebugAccessRoleAssignment: %v", err)
			}
			if got := reconcilePolicyOf(t, c, assignment); got != tt.want {
				t.Errorf("reconcile policy of the new role assignment = %q, want %q", got, tt.want)
			}

			if err := r.patchReconcilePolicy(ctx, assignment, annotations.ReconcilePolicySkip); err != nil {
				t.Fatalf("write skip: %v", err)
			}
			desired := assignment.DeepCopy()
			desired.Labels = map[string]string{debugAccessComponentLabelKey: debugAccessComponentLabelValue}
			if err := r.upsertDebugAccessRoleAssignment(ctx, db, desired); err != nil {
				t.Fatalf("upsertDebugAccessRoleAssignment: %v", err)
			}
			if got := reconcilePolicyOf(t, c, assignment); got != string(annotations.ReconcilePolicySkip) {
				t.Errorf("reconcile policy after an update = %q, want skip", got)
			}
			if assignment.Labels[debugAccessComponentLabelKey] != debugAccessComponentLabelValue {
				t.Errorf("the update did not write the label")
			}
		})
	}
}
