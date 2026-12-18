package controller

import (
	"context"
	"errors"
	"fmt"

	dataprotectionv1 "github.com/Azure/azure-service-operator/v2/api/dataprotection/v1api20231101"
	dbforpostgresqlv1 "github.com/Azure/azure-service-operator/v2/api/dbforpostgresql/v20250801"
	"github.com/Azure/azure-service-operator/v2/pkg/common/annotations"
	apiequality "k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/log"

	storagev1alpha1 "github.com/Altinn/altinn-platform/services/dis-pgsql-operator/api/v1alpha1"
	dbUtil "github.com/Altinn/altinn-platform/services/dis-pgsql-operator/internal/database"
)

const (
	// databaseServerConditionLongTermBackupReady reports the state of the backup
	// instance of a prod server in the Backup vault. It never changes Ready.
	// A server without a long-term backup does not have this condition.
	databaseServerConditionLongTermBackupReady = "LongTermBackupReady"

	// Azure has not created the server yet, so there is nothing to protect.
	databaseServerReasonLongTermBackupWaitingForServer = "WaitingForServer"
	// The cluster did not accept the backup instance object.
	databaseServerReasonLongTermBackupApplyFailed = "ApplyFailed"
)

// ASO: backup instance in the Backup vault. The operator has no delete verb.
// +kubebuilder:rbac:groups=dataprotection.azure.com,resources=backupvaultsbackupinstances,verbs=get;list;watch;create;update

// reconcileLongTermBackup runs the long-term backup step after the reconcile
// of the server: a backup instance in the Backup vault for prod servers. The
// step does not wait for Ready. A backup failure never changes Ready, and it
// changes the requeue only when the server reconcile asked for none.
func (r *DatabaseServerReconciler) reconcileLongTermBackup(
	ctx context.Context,
	db *storagev1alpha1.DatabaseServer,
	result ctrl.Result,
	err error,
) (ctrl.Result, error) {
	// After an error, db can hold status that was not saved and an old
	// resourceVersion. The reconcile that follows runs the backup step.
	if err != nil {
		return result, err
	}
	if backupErr := r.ensureLongTermBackup(ctx, db); backupErr != nil {
		log.FromContext(ctx).Error(backupErr, "failed to ensure the long-term backup for database server")
		if result.IsZero() {
			return ctrl.Result{}, backupErr
		}
	}
	return result, nil
}

// ensureLongTermBackup creates the backup instance for a prod server when the
// operator has a backup policy. Terraform owns the vault, the policy and the
// roles of the vault identity.
//
// ASO has no right to delete a backup instance in Azure. With detach-on-delete,
// ASO releases the Kubernetes object without a call to Azure, so the backup
// instance and its copies stay when the DatabaseServer is deleted. The operator
// never deletes the object: garbage collection removes it with its owner.
func (r *DatabaseServerReconciler) ensureLongTermBackup(
	ctx context.Context,
	db *storagev1alpha1.DatabaseServer,
) error {
	if r.Config.BackupPolicyID == "" || !dbUtil.LongTermBackupEnabled(db.Spec.ServerType) {
		return r.setLongTermBackupCondition(ctx, db, nil)
	}

	var server dbforpostgresqlv1.FlexibleServer
	if err := r.Get(ctx, client.ObjectKeyFromObject(db), &server); client.IgnoreNotFound(err) != nil {
		return fmt.Errorf("get FlexibleServer %s/%s: %w", db.Namespace, db.Name, err)
	}
	// The FlexibleServer of a deleted DatabaseServer with the same name stays
	// until garbage collection removes it. That server is not a source. A
	// server without an owner is one that the operator took by its name.
	owner := metav1.GetControllerOf(&server)
	if !server.DeletionTimestamp.IsZero() || (owner != nil && owner.UID != db.UID) {
		server = dbforpostgresqlv1.FlexibleServer{}
	}
	source, ok := dbUtil.BackupSourceFromServer(&server)
	if !ok {
		return r.setLongTermBackupCondition(ctx, db, &metav1.Condition{
			Status:  metav1.ConditionFalse,
			Reason:  databaseServerReasonLongTermBackupWaitingForServer,
			Message: "Waiting for Azure to create the server",
		})
	}

	// The object has the Azure name of the server, as the backup instance in
	// Azure has. A server with a new Azure name gets a new backup instance.
	instance := &dataprotectionv1.BackupVaultsBackupInstance{
		ObjectMeta: metav1.ObjectMeta{Name: source.Name, Namespace: db.Namespace},
	}
	op, err := controllerutil.CreateOrUpdate(ctx, r.Client, instance, func() error {
		if instance.Labels == nil {
			instance.Labels = map[string]string{}
		}
		instance.Labels[databaseServerNameLabelKey] = db.Name
		if instance.Annotations == nil {
			instance.Annotations = map[string]string{}
		}
		instance.Annotations[annotations.ReconcilePolicy] = string(annotations.ReconcilePolicyDetachOnDelete)
		instance.Spec = dbUtil.BackupInstanceSpec(r.Config.BackupVaultID, r.Config.BackupPolicyID, source, r.resourceTags(db))
		return controllerutil.SetControllerReference(db, instance, r.Scheme)
	})
	if err != nil {
		err = fmt.Errorf("reconcile BackupVaultsBackupInstance %s/%s: %w", instance.Namespace, instance.Name, err)
		// A cache that is not up to date gives a conflict or "already exists".
		// The next reconcile corrects that, so the condition does not change.
		if apierrors.IsConflict(err) || apierrors.IsAlreadyExists(err) {
			return err
		}
		// ASO rejects, for example, a change of the vault of a backup instance.
		return errors.Join(err, r.setLongTermBackupCondition(ctx, db, &metav1.Condition{
			Status:  metav1.ConditionFalse,
			Reason:  databaseServerReasonLongTermBackupApplyFailed,
			Message: err.Error(),
		}))
	}
	if op != controllerutil.OperationResultNone {
		log.FromContext(ctx).Info("reconciled the backup instance for database server", "name", instance.Name, "operation", op)
	}

	protection := dbUtil.BackupProtectionOf(instance)
	cond := &metav1.Condition{Status: metav1.ConditionFalse, Reason: protection.Reason, Message: protection.Message}
	if protection.Protected {
		cond.Status = metav1.ConditionTrue
	}
	return r.setLongTermBackupCondition(ctx, db, cond)
}

// watchesBackupInstances reports whether the controller watches backup
// instances. ASO installs their CRD only when its CRD pattern has the
// dataprotection group, and a watch on a kind that the cluster does not serve
// stops the controller after it took the leader lease. So there is no watch
// without a backup policy, and with one a missing CRD is an error at start.
func (r *DatabaseServerReconciler) watchesBackupInstances(mapper meta.RESTMapper) (bool, error) {
	if r.Config.BackupPolicyID == "" {
		return false, nil
	}
	return true, dbUtil.BackupInstanceKindServed(mapper)
}

// setLongTermBackupCondition writes the LongTermBackupReady condition, or
// removes it when cond is nil. It writes the status only when it changes.
func (r *DatabaseServerReconciler) setLongTermBackupCondition(
	ctx context.Context,
	db *storagev1alpha1.DatabaseServer,
	cond *metav1.Condition,
) error {
	previousStatus := db.Status.DeepCopy()
	if cond == nil {
		meta.RemoveStatusCondition(&db.Status.Conditions, databaseServerConditionLongTermBackupReady)
	} else {
		cond.Type = databaseServerConditionLongTermBackupReady
		cond.ObservedGeneration = db.Generation
		meta.SetStatusCondition(&db.Status.Conditions, *cond)
	}

	if apiequality.Semantic.DeepEqual(previousStatus, &db.Status) {
		return nil
	}
	return r.Status().Update(ctx, db)
}
