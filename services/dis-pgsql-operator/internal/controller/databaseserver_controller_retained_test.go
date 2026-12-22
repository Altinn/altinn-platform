package controller

import (
	"context"
	"reflect"
	"testing"

	dbforpostgresqlv1 "github.com/Azure/azure-service-operator/v2/api/dbforpostgresql/v20250801"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	storagev1alpha1 "github.com/Altinn/altinn-platform/services/dis-pgsql-operator/api/v1alpha1"
	"github.com/Altinn/altinn-platform/services/dis-pgsql-operator/internal/network"
	"github.com/Altinn/altinn-platform/services/dis-pgsql-operator/internal/retained"
)

// retainedServersConfigMap returns the ConfigMap with the given records.
func retainedServersConfigMap(t *testing.T, records ...retained.Record) *corev1.ConfigMap {
	t.Helper()
	cm := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{Namespace: testOperatorNamespace, Name: retained.ConfigMapName},
		Data:       map[string]string{},
	}
	for _, record := range records {
		value, err := retained.Encode(record)
		if err != nil {
			t.Fatalf("encode record: %v", err)
		}
		cm.Data[retained.Key(record.Namespace, record.Name)] = value
	}
	return cm
}

// recordOf reads the record of db from the ConfigMap of the operator.
func recordOf(t *testing.T, c client.Client, db *storagev1alpha1.DatabaseServer) *retained.Record {
	t.Helper()
	var cm corev1.ConfigMap
	key := client.ObjectKey{Namespace: testOperatorNamespace, Name: retained.ConfigMapName}
	if err := c.Get(context.Background(), key, &cm); err != nil {
		t.Fatalf("get the ConfigMap with the records: %v", err)
	}
	record, err := retained.Find(cm.Data, db.Namespace, db.Name)
	if err != nil {
		t.Fatalf("find record: %v", err)
	}
	return record
}

// TestReconcileDeleteRecordsRetainedServer shows that a delete with Retain
// writes the record from the status. The delete of a namespace can remove the
// FlexibleServer before the operator handles the delete, so the test has none.
func TestReconcileDeleteRecordsRetainedServer(t *testing.T) {
	db, scheme := deletionFixture(t)
	status := storagev1alpha1.DatabaseServerStatus{
		ServerName:              db.Name + "-test",
		ResourceID:              "/subscriptions/sub/resourceGroups/rg/providers/Microsoft.DBforPostgreSQL/flexibleServers/" + db.Name,
		SubnetCIDR:              buildTestSubnets(2)[1].CIDR,
		SkuName:                 "Standard_D8ads_v5",
		AvailabilityZone:        "3",
		StandbyAvailabilityZone: "1",
	}
	db.Status = status
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(db).WithStatusSubresource(db).Build()
	r := &DatabaseServerReconciler{Client: c, Scheme: scheme, OperatorNamespace: testOperatorNamespace}

	if _, err := r.reconcileDelete(context.Background(), db); err != nil {
		t.Fatalf("reconcileDelete: %v", err)
	}

	want := &retained.Record{
		Namespace:               db.Namespace,
		Name:                    db.Name,
		AzureName:               status.ServerName,
		ResourceID:              status.ResourceID,
		SubnetCIDR:              status.SubnetCIDR,
		SkuName:                 status.SkuName,
		AvailabilityZone:        status.AvailabilityZone,
		StandbyAvailabilityZone: status.StandbyAvailabilityZone,
	}
	if got := recordOf(t, c, db); !reflect.DeepEqual(got, want) {
		t.Fatalf("record = %+v, want %+v", got, want)
	}
}

// TestReconcileDeleteKeepsRecordOfServerThatAzureDidNotReport shows the delete
// of a DatabaseServer that continued on a retained server, before Azure
// reported that server. With a resource ID, a delete with Retain keeps the
// values that the status does not have. Without one, no delete changes the
// record.
func TestReconcileDeleteKeepsRecordOfServerThatAzureDidNotReport(t *testing.T) {
	tests := []struct {
		name       string
		policy     storagev1alpha1.DatabaseServerDeletionPolicy
		resourceID string
	}{
		{"Retain with a resource ID", storagev1alpha1.DatabaseServerDeletionPolicyRetain, "new-id"},
		{"Retain without a resource ID", storagev1alpha1.DatabaseServerDeletionPolicyRetain, ""},
		{"Delete without a resource ID", storagev1alpha1.DatabaseServerDeletionPolicyDelete, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db, scheme := deletionFixture(t)
			db.Spec.DeletionPolicy = tt.policy
			db.Status.ResourceID = tt.resourceID
			earlier := retained.Record{
				Namespace: db.Namespace, Name: db.Name, AzureName: db.Name, ResourceID: "old-id",
				SubnetCIDR: buildTestSubnets(1)[0].CIDR, SkuName: "Standard_D8ads_v5", AvailabilityZone: "3",
			}
			cm := retainedServersConfigMap(t, earlier)
			c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(db, cm).WithStatusSubresource(db).Build()
			r := &DatabaseServerReconciler{Client: c, Scheme: scheme, OperatorNamespace: testOperatorNamespace}

			if _, err := r.reconcileDelete(context.Background(), db); err != nil {
				t.Fatalf("reconcileDelete: %v", err)
			}

			want := earlier
			if tt.resourceID != "" {
				want.ResourceID = tt.resourceID
			}
			if got := recordOf(t, c, db); got == nil || !reflect.DeepEqual(*got, want) {
				t.Fatalf("record = %+v, want %+v", got, want)
			}
		})
	}
}

// TestReconcileDeleteForgetsRetainedServer shows that a delete with Delete
// removes the record of an earlier delete with Retain, and no other record.
func TestReconcileDeleteForgetsRetainedServer(t *testing.T) {
	db, scheme := deletionFixture(t)
	db.Spec.DeletionPolicy = storagev1alpha1.DatabaseServerDeletionPolicyDelete
	db.Status.ResourceID = "/subscriptions/sub/resourceGroups/rg/providers/Microsoft.DBforPostgreSQL/flexibleServers/x"
	subnets := buildTestSubnets(2)
	other := &storagev1alpha1.DatabaseServer{ObjectMeta: metav1.ObjectMeta{Namespace: db.Namespace, Name: "app-two-db"}}
	cm := retainedServersConfigMap(t,
		retained.Record{Namespace: db.Namespace, Name: db.Name, SubnetCIDR: subnets[0].CIDR},
		retained.Record{Namespace: other.Namespace, Name: other.Name, SubnetCIDR: subnets[1].CIDR},
	)
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(db, cm).WithStatusSubresource(db).Build()
	r := &DatabaseServerReconciler{Client: c, Scheme: scheme, OperatorNamespace: testOperatorNamespace}

	if _, err := r.reconcileDelete(context.Background(), db); err != nil {
		t.Fatalf("reconcileDelete: %v", err)
	}

	if got := recordOf(t, c, db); got != nil {
		t.Errorf("record of the deleted server = %+v, want none", got)
	}
	if got := recordOf(t, c, other); got == nil || got.SubnetCIDR != subnets[1].CIDR {
		t.Errorf("record of the other server = %+v, want it unchanged", got)
	}
}

// TestAllocateSubnetWithRetainedServers shows that the subnet of a retained
// server is not free, and that a DatabaseServer with the namespace and name of
// a retained server gets the subnet of that server.
func TestAllocateSubnetWithRetainedServers(t *testing.T) {
	const retainedName, newName = "app-five-db", "app-three-db"
	subnets := buildTestSubnets(4)
	tests := []struct {
		name   string
		db     string
		record string
		want   string
	}{
		{"a new server gets the first subnet that no server uses", newName, subnets[2].CIDR, subnets[3].CIDR},
		{"a server that is created again gets the subnet of its record", retainedName, subnets[2].CIDR, subnets[2].CIDR},
		{"a subnet of a record that a DatabaseServer uses is an error", retainedName, subnets[1].CIDR, ""},
		{"a subnet of a record that is not in the catalog is an error", retainedName, "10.200.0.0/28", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fixture, scheme := deletionFixture(t)
			namespace := fixture.Namespace
			catalog, err := network.NewSubnetCatalog(subnets)
			if err != nil {
				t.Fatalf("subnet catalog: %v", err)
			}
			running := &storagev1alpha1.DatabaseServer{
				ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: "app-four-db"},
				Status:     storagev1alpha1.DatabaseServerStatus{SubnetCIDR: subnets[1].CIDR},
			}
			db := &storagev1alpha1.DatabaseServer{ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: tt.db}}
			cm := retainedServersConfigMap(t,
				retained.Record{Namespace: namespace, Name: "app-six-db", SubnetCIDR: subnets[0].CIDR},
				retained.Record{Namespace: namespace, Name: retainedName, SubnetCIDR: tt.record},
			)
			c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(running, db, cm).
				WithStatusSubresource(running, db).Build()
			r := &DatabaseServerReconciler{
				Client: c, Scheme: scheme, SubnetCatalog: catalog, OperatorNamespace: testOperatorNamespace,
			}

			err = r.allocateSubnetForDatabaseServer(context.Background(), db)
			if (err != nil) != (tt.want == "") {
				t.Fatalf("allocateSubnetForDatabaseServer: error = %v, want subnet %q", err, tt.want)
			}
			if db.Status.SubnetCIDR != tt.want {
				t.Fatalf("subnet = %q, want %q", db.Status.SubnetCIDR, tt.want)
			}
		})
	}
}

// TestASOResourcesReadyIgnoresFlexibleServerOfEarlierDatabaseServer shows that
// a DatabaseServer that is created again does not take the host of the
// FlexibleServer of the DatabaseServer before it. Garbage collection removes
// that object later. With its host, the operator removes the record of the
// retained server before the new FlexibleServer has the values of the record.
func TestASOResourcesReadyIgnoresFlexibleServerOfEarlierDatabaseServer(t *testing.T) {
	for name, earlier := range map[string]bool{"FlexibleServer of db": false, "FlexibleServer of an earlier DatabaseServer": true} {
		t.Run(name, func(t *testing.T) {
			db, scheme := deletionFixture(t)
			db.DeletionTimestamp, db.Finalizers = nil, nil
			owner := db.DeepCopy()
			if earlier {
				owner.UID = "earlier-" + db.UID
			}
			host := db.Name + ".postgres.database.azure.com"
			server := asoChild(t, owner, scheme, &dbforpostgresqlv1.FlexibleServer{}, db.Name, testPolicyDetach)
			server.Status.FullyQualifiedDomainName = &host
			c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(db, server).WithStatusSubresource(db).Build()
			r := &DatabaseServerReconciler{Client: c, Scheme: scheme}

			if _, err := r.asoResourcesReady(context.Background(), db); err != nil {
				t.Fatalf("asoResourcesReady: %v", err)
			}
			want := host
			if earlier {
				want = ""
			}
			if db.Status.Host != want {
				t.Fatalf("status.host = %q, want %q", db.Status.Host, want)
			}
		})
	}
}
