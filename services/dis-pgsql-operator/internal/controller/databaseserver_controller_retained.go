package controller

import (
	"context"
	"fmt"
	"maps"

	to "github.com/Azure/azure-sdk-for-go/sdk/azcore/to"
	dbforpostgresqlv1 "github.com/Azure/azure-service-operator/v2/api/dbforpostgresql/v20250801"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	storagev1alpha1 "github.com/Altinn/altinn-platform/services/dis-pgsql-operator/api/v1alpha1"
	"github.com/Altinn/altinn-platform/services/dis-pgsql-operator/internal/retained"
)

// retainedServers reads the ConfigMap with the records of the retained servers
// from the API server. found is false when the ConfigMap does not exist yet.
func (r *DatabaseServerReconciler) retainedServers(ctx context.Context) (cm *corev1.ConfigMap, found bool, err error) {
	key := client.ObjectKey{Namespace: r.OperatorNamespace, Name: retained.ConfigMapName}
	cm = &corev1.ConfigMap{}
	if err := r.liveReader().Get(ctx, key, cm); err != nil {
		if !apierrors.IsNotFound(err) {
			return nil, false, fmt.Errorf("get ConfigMap %s: %w", key, err)
		}
		return &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Namespace: key.Namespace, Name: key.Name}}, false, nil
	}
	return cm, true, nil
}

// writeRetainedServers applies change to the records. An update fails with a
// conflict when the ConfigMap changed after the read, and the reconcile then
// runs again.
func (r *DatabaseServerReconciler) writeRetainedServers(ctx context.Context, change func(data map[string]string) error) error {
	cm, found, err := r.retainedServers(ctx)
	if err != nil {
		return err
	}
	before := maps.Clone(cm.Data)
	if cm.Data == nil {
		cm.Data = map[string]string{}
	}
	if err := change(cm.Data); err != nil {
		return err
	}
	if maps.Equal(before, cm.Data) {
		return nil
	}
	if found {
		err = r.Update(ctx, cm)
	} else {
		err = r.Create(ctx, cm)
	}
	if err != nil {
		return fmt.Errorf("write ConfigMap %s/%s: %w", cm.Namespace, cm.Name, err)
	}
	return nil
}

// recordRetainedServer writes the record of the Azure server of db. The data
// comes from the status of db, because the ASO objects can be gone already
// when the namespace is deleted. A value that the status does not have comes
// from the record that db continued on.
func (r *DatabaseServerReconciler) recordRetainedServer(ctx context.Context, db *storagev1alpha1.DatabaseServer) error {
	record := retained.Record{
		Namespace:               db.Namespace,
		Name:                    db.Name,
		AzureName:               db.Status.ServerName,
		ResourceID:              db.Status.ResourceID,
		SubnetCIDR:              db.Status.SubnetCIDR,
		SkuName:                 db.Status.SkuName,
		AvailabilityZone:        db.Status.AvailabilityZone,
		StandbyAvailabilityZone: db.Status.StandbyAvailabilityZone,
	}
	return r.writeRetainedServers(ctx, func(data map[string]string) error {
		earlier, err := retained.Find(data, db.Namespace, db.Name)
		if err != nil {
			return err
		}
		value, err := retained.Encode(record.WithValuesOf(earlier))
		data[retained.Key(db.Namespace, db.Name)] = value
		return err
	})
}

// forgetRetainedServer removes the record of the Azure server of db.
func (r *DatabaseServerReconciler) forgetRetainedServer(ctx context.Context, db *storagev1alpha1.DatabaseServer) error {
	return r.writeRetainedServers(ctx, func(data map[string]string) error {
		delete(data, retained.Key(db.Namespace, db.Name))
		return nil
	})
}

// retainedServerOf returns the record of the retained Azure server on which db
// continues, or nil. When Azure has provisioned the server of db, db has all
// data of the record in its status and its FlexibleServer, so the record goes.
// That check reads the cache, because a late removal has no effect.
func (r *DatabaseServerReconciler) retainedServerOf(
	ctx context.Context,
	db *storagev1alpha1.DatabaseServer,
	provisioned bool,
) (*retained.Record, error) {
	if !provisioned {
		cm, _, err := r.retainedServers(ctx)
		if err != nil {
			return nil, err
		}
		return retained.Find(cm.Data, db.Namespace, db.Name)
	}

	var cm corev1.ConfigMap
	key := client.ObjectKey{Namespace: r.OperatorNamespace, Name: retained.ConfigMapName}
	if err := r.Get(ctx, key, &cm); err != nil {
		return nil, client.IgnoreNotFound(err)
	}
	if _, ok := cm.Data[retained.Key(db.Namespace, db.Name)]; !ok {
		return nil, nil
	}
	return nil, r.forgetRetainedServer(ctx, db)
}

// flexibleServerPlacement returns the SKU and the zones in the spec of a
// FlexibleServer.
func flexibleServerPlacement(spec *dbforpostgresqlv1.FlexibleServer_Spec) (skuName, zone, standbyZone string) {
	if spec.Sku != nil && spec.Sku.Name != nil {
		skuName = *spec.Sku.Name
	}
	if spec.AvailabilityZone != nil {
		zone = *spec.AvailabilityZone
	}
	if ha := spec.HighAvailability; ha != nil && ha.StandbyAvailabilityZone != nil {
		standbyZone = *ha.StandbyAvailabilityZone
	}
	return skuName, zone, standbyZone
}

// retainedServerSpec returns the values of a retained Azure server that a new
// FlexibleServer must keep: the Azure name, the SKU and the zones.
func retainedServerSpec(record *retained.Record) dbforpostgresqlv1.FlexibleServer_Spec {
	spec := dbforpostgresqlv1.FlexibleServer_Spec{AzureName: record.AzureName}
	if record.SkuName != "" {
		spec.Sku = &dbforpostgresqlv1.Sku{Name: to.Ptr(record.SkuName)}
	}
	if record.AvailabilityZone != "" {
		spec.AvailabilityZone = to.Ptr(record.AvailabilityZone)
	}
	if record.StandbyAvailabilityZone != "" {
		spec.HighAvailability = &dbforpostgresqlv1.HighAvailability{
			StandbyAvailabilityZone: to.Ptr(record.StandbyAvailabilityZone),
		}
	}
	return spec
}
