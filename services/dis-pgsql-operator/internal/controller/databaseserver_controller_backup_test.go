package controller

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	dataprotectionv1 "github.com/Azure/azure-service-operator/v2/api/dataprotection/v1api20231101"
	dbforpostgresqlv1 "github.com/Azure/azure-service-operator/v2/api/dbforpostgresql/v20250801"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	storagev1alpha1 "github.com/Altinn/altinn-platform/services/dis-pgsql-operator/api/v1alpha1"
	"github.com/Altinn/altinn-platform/services/dis-pgsql-operator/internal/config"
	dbUtil "github.com/Altinn/altinn-platform/services/dis-pgsql-operator/internal/database"
)

// longTermBackupFixture returns a prod server that Azure has created.
func longTermBackupFixture(t *testing.T) (*storagev1alpha1.DatabaseServer, *dbforpostgresqlv1.FlexibleServer, *runtime.Scheme) {
	t.Helper()
	scheme := runtime.NewScheme()
	for _, add := range []func(*runtime.Scheme) error{
		storagev1alpha1.AddToScheme, dbforpostgresqlv1.AddToScheme, dataprotectionv1.AddToScheme,
	} {
		if err := add(scheme); err != nil {
			t.Fatalf("add to scheme: %v", err)
		}
	}

	db := &storagev1alpha1.DatabaseServer{
		ObjectMeta: metav1.ObjectMeta{Name: "app-one-db", Namespace: "team-a", UID: "db-uid-new"},
		Spec:       storagev1alpha1.DatabaseServerSpec{ServerType: "prod"},
	}
	serverID := "/subscriptions/00000000-0000-0000-0000-000000000000/resourceGroups/test-rg" +
		"/providers/Microsoft.DBforPostgreSQL/flexibleServers/app-one-db-test"
	location := testLocation
	server := &dbforpostgresqlv1.FlexibleServer{
		ObjectMeta: metav1.ObjectMeta{Name: db.Name, Namespace: db.Namespace},
		Spec:       dbforpostgresqlv1.FlexibleServer_Spec{AzureName: "app-one-db-test", Location: &location},
		Status:     dbforpostgresqlv1.FlexibleServer_STATUS{Id: &serverID},
	}
	if err := controllerutil.SetControllerReference(db, server, scheme); err != nil {
		t.Fatalf("set controller reference: %v", err)
	}
	return db, server, scheme
}

// TestEnsureLongTermBackupSourceOwner shows which FlexibleServer with the name
// of the DatabaseServer is a backup source. The server of a deleted
// DatabaseServer with the same name stays until garbage collection removes it.
func TestEnsureLongTermBackupSourceOwner(t *testing.T) {
	tests := []struct {
		name          string
		change        func(t *testing.T, db *storagev1alpha1.DatabaseServer, server *dbforpostgresqlv1.FlexibleServer, scheme *runtime.Scheme)
		wantInstances int
	}{
		{
			name: "owned by a deleted DatabaseServer with the same name",
			change: func(t *testing.T, db *storagev1alpha1.DatabaseServer, server *dbforpostgresqlv1.FlexibleServer, scheme *runtime.Scheme) {
				previous := db.DeepCopy()
				previous.UID = "db-uid-deleted"
				server.OwnerReferences = nil
				if err := controllerutil.SetControllerReference(previous, server, scheme); err != nil {
					t.Fatalf("set controller reference: %v", err)
				}
			},
		},
		{
			name: "in deletion",
			change: func(_ *testing.T, _ *storagev1alpha1.DatabaseServer, server *dbforpostgresqlv1.FlexibleServer, _ *runtime.Scheme) {
				now := metav1.Now()
				server.DeletionTimestamp = &now
				server.Finalizers = []string{"serviceoperator.azure.com/finalizer"}
			},
		},
		{
			name: "without an owner",
			change: func(_ *testing.T, _ *storagev1alpha1.DatabaseServer, server *dbforpostgresqlv1.FlexibleServer, _ *runtime.Scheme) {
				server.OwnerReferences = nil
			},
			wantInstances: 1,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db, server, scheme := longTermBackupFixture(t)
			tt.change(t, db, server, scheme)
			c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(db, server).WithStatusSubresource(db).Build()
			r := &DatabaseServerReconciler{Client: c, Scheme: scheme, Config: config.OperatorConfig{
				BackupPolicyID: testBackupPolicyID, BackupVaultID: testBackupVaultID,
			}}

			ctx := context.Background()
			if err := r.ensureLongTermBackup(ctx, db); err != nil {
				t.Fatalf("ensureLongTermBackup: %v", err)
			}
			var instances dataprotectionv1.BackupVaultsBackupInstanceList
			if err := c.List(ctx, &instances, client.InNamespace(db.Namespace)); err != nil {
				t.Fatalf("list backup instances: %v", err)
			}
			if len(instances.Items) != tt.wantInstances {
				t.Fatalf("backup instances = %d, want %d", len(instances.Items), tt.wantInstances)
			}
			cond := meta.FindStatusCondition(db.Status.Conditions, databaseServerConditionLongTermBackupReady)
			waiting := cond != nil && cond.Reason == databaseServerReasonLongTermBackupWaitingForServer
			if waiting != (tt.wantInstances == 0) {
				t.Fatalf("condition = %#v, instances = %d", cond, tt.wantInstances)
			}
		})
	}
}

// TestEnsureLongTermBackupWithoutPolicy shows that an operator without a
// backup policy creates no backup instance, also for a prod server that Azure
// has created.
func TestEnsureLongTermBackupWithoutPolicy(t *testing.T) {
	db, server, scheme := longTermBackupFixture(t)
	// A condition from the time when the operator had a backup policy.
	db.Status.Conditions = []metav1.Condition{{
		Type: databaseServerConditionLongTermBackupReady, Status: metav1.ConditionTrue, Reason: dbUtil.BackupReasonConfigured,
	}}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(db, server).WithStatusSubresource(db).Build()
	r := &DatabaseServerReconciler{Client: c, Scheme: scheme}

	ctx := context.Background()
	if err := r.ensureLongTermBackup(ctx, db); err != nil {
		t.Fatalf("ensureLongTermBackup: %v", err)
	}

	var instances dataprotectionv1.BackupVaultsBackupInstanceList
	if err := c.List(ctx, &instances, client.InNamespace(db.Namespace)); err != nil {
		t.Fatalf("list backup instances: %v", err)
	}
	if len(instances.Items) != 0 {
		t.Fatalf("expected no backup instance without a backup policy, got %d", len(instances.Items))
	}
	var stored storagev1alpha1.DatabaseServer
	if err := c.Get(ctx, client.ObjectKeyFromObject(db), &stored); err != nil {
		t.Fatalf("get DatabaseServer: %v", err)
	}
	if cond := meta.FindStatusCondition(stored.Status.Conditions, databaseServerConditionLongTermBackupReady); cond != nil {
		t.Fatalf("expected no %s condition without a backup policy, got %#v", databaseServerConditionLongTermBackupReady, cond)
	}
}

// TestEnsureLongTermBackupApplyErrors shows what the condition reports when
// the cluster does not accept the backup instance. ASO rejects, for example, a
// change of the vault. An error from a cache that is not up to date must not
// change the condition.
func TestEnsureLongTermBackupApplyErrors(t *testing.T) {
	instances := schema.GroupResource{Group: dataprotectionv1.GroupVersion.Group, Resource: "backupvaultsbackupinstances"}
	tests := []struct {
		name       string
		createErr  error
		wantStatus metav1.ConditionStatus
		wantReason string
	}{
		{
			name:       "the cluster rejects the object",
			createErr:  errors.New("updating 'spec.owner.armId' is not allowed"),
			wantStatus: metav1.ConditionFalse,
			wantReason: databaseServerReasonLongTermBackupApplyFailed,
		},
		{
			name:       "the cache does not have the object yet",
			createErr:  apierrors.NewAlreadyExists(instances, "app-one-db-test"),
			wantStatus: metav1.ConditionTrue,
			wantReason: dbUtil.BackupReasonConfigured,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db, server, scheme := longTermBackupFixture(t)
			db.Status.Conditions = []metav1.Condition{{
				Type: databaseServerConditionLongTermBackupReady, Status: metav1.ConditionTrue, Reason: dbUtil.BackupReasonConfigured,
			}}
			c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(db, server).WithStatusSubresource(db).
				WithInterceptorFuncs(interceptor.Funcs{
					Create: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
						if _, ok := obj.(*dataprotectionv1.BackupVaultsBackupInstance); ok {
							return tt.createErr
						}
						return c.Create(ctx, obj, opts...)
					},
				}).Build()
			r := &DatabaseServerReconciler{Client: c, Scheme: scheme, Config: config.OperatorConfig{
				BackupPolicyID: testBackupPolicyID, BackupVaultID: testBackupVaultID,
			}}

			if err := r.ensureLongTermBackup(context.Background(), db); !errors.Is(err, tt.createErr) {
				t.Fatalf("expected the apply error, got: %v", err)
			}
			var stored storagev1alpha1.DatabaseServer
			if err := c.Get(context.Background(), client.ObjectKeyFromObject(db), &stored); err != nil {
				t.Fatalf("get DatabaseServer: %v", err)
			}
			cond := meta.FindStatusCondition(stored.Status.Conditions, databaseServerConditionLongTermBackupReady)
			if cond == nil || cond.Status != tt.wantStatus || cond.Reason != tt.wantReason {
				t.Fatalf("condition = %#v, want %s/%s", cond, tt.wantStatus, tt.wantReason)
			}
			if tt.wantStatus == metav1.ConditionFalse && !strings.Contains(cond.Message, tt.createErr.Error()) {
				t.Fatalf("expected the condition to give the error, got: %q", cond.Message)
			}
		})
	}
}

// TestReconcileLongTermBackup shows how the backup step uses the result of the
// server reconcile. After a failed server reconcile, the DatabaseServer in
// memory can hold status that was not saved, so the backup step does not run.
// A backup failure does not replace a requeue that the server reconcile asked
// for.
func TestReconcileLongTermBackup(t *testing.T) {
	serverFailure := errors.New("update DatabaseServer status: conflict")
	backupFailure := errors.New("the cache is not available")
	requeue := ctrl.Result{RequeueAfter: 15 * time.Second}

	tests := []struct {
		name         string
		result       ctrl.Result
		err          error
		backupFails  bool
		wantResult   ctrl.Result
		wantErr      error
		wantInstance bool
	}{
		{name: "the server reconcile failed", result: requeue, err: serverFailure, wantResult: requeue, wantErr: serverFailure},
		{name: "the backup failed and the server asked for no requeue", backupFails: true, wantErr: backupFailure},
		{name: "the backup failed and the server asked for a requeue", result: requeue, backupFails: true, wantResult: requeue},
		{name: "the backup succeeded", result: requeue, wantResult: requeue, wantInstance: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db, server, scheme := longTermBackupFixture(t)
			c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(db, server).WithStatusSubresource(db).
				WithInterceptorFuncs(interceptor.Funcs{
					Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
						if _, ok := obj.(*dbforpostgresqlv1.FlexibleServer); ok && tt.backupFails {
							return backupFailure
						}
						return c.Get(ctx, key, obj, opts...)
					},
				}).Build()
			r := &DatabaseServerReconciler{Client: c, Scheme: scheme, Config: config.OperatorConfig{
				BackupPolicyID: testBackupPolicyID, BackupVaultID: testBackupVaultID,
			}}

			ctx := context.Background()
			result, err := r.reconcileLongTermBackup(ctx, db, tt.result, tt.err)
			if result != tt.wantResult {
				t.Fatalf("result = %#v, want %#v", result, tt.wantResult)
			}
			if (tt.wantErr == nil) != (err == nil) || (tt.wantErr != nil && !errors.Is(err, tt.wantErr)) {
				t.Fatalf("error = %v, want %v", err, tt.wantErr)
			}

			var instances dataprotectionv1.BackupVaultsBackupInstanceList
			if err := c.List(ctx, &instances, client.InNamespace(db.Namespace)); err != nil {
				t.Fatalf("list backup instances: %v", err)
			}
			if got := len(instances.Items) == 1; got != tt.wantInstance {
				t.Fatalf("backup instances = %d, want instance %t", len(instances.Items), tt.wantInstance)
			}
			var stored storagev1alpha1.DatabaseServer
			if err := c.Get(ctx, client.ObjectKeyFromObject(db), &stored); err != nil {
				t.Fatalf("get DatabaseServer: %v", err)
			}
			cond := meta.FindStatusCondition(stored.Status.Conditions, databaseServerConditionLongTermBackupReady)
			if tt.err != nil && cond != nil {
				t.Fatalf("expected no status write after a failed server reconcile, got %#v", cond)
			}
		})
	}
}

// TestWatchesBackupInstances covers the start of the controller on a cluster
// where ASO has not installed the dataprotection CRDs.
func TestWatchesBackupInstances(t *testing.T) {
	withoutCRD := meta.NewDefaultRESTMapper(nil)

	r := &DatabaseServerReconciler{}
	if watch, err := r.watchesBackupInstances(withoutCRD); watch || err != nil {
		t.Fatalf("without a backup policy: watch=%t err=%v, want no watch and no error", watch, err)
	}

	r.Config.BackupPolicyID = testBackupPolicyID
	if _, err := r.watchesBackupInstances(withoutCRD); err == nil {
		t.Fatal("expected an error with a backup policy on a cluster without the CRD")
	}

	withCRD := meta.NewDefaultRESTMapper([]schema.GroupVersion{dataprotectionv1.GroupVersion})
	withCRD.Add(dataprotectionv1.GroupVersion.WithKind("BackupVaultsBackupInstance"), meta.RESTScopeNamespace)
	if watch, err := r.watchesBackupInstances(withCRD); !watch || err != nil {
		t.Fatalf("with a backup policy and the CRD: watch=%t err=%v, want a watch and no error", watch, err)
	}
}
