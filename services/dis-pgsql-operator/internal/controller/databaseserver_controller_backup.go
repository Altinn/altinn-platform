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
	// instance of a server in the Backup vault. It never changes Ready. A server
	// that asks for no long-term backup has this condition only when it still
	// has a backup instance.
	databaseServerConditionLongTermBackupReady = "LongTermBackupReady"

	// The operator has no backup policy, so the cluster has no vault to use.
	databaseServerReasonLongTermBackupNoVault = "NoBackupVault"
	// The server asks for a backup, but its server type cannot have one.
	databaseServerReasonLongTermBackupNotSupported = "ServerTypeNotSupported"
	// The server asks for no backup, but it still has a backup instance.
	databaseServerReasonLongTermBackupDisabled = "Disabled"
	// Azure has not created the server yet, so there is nothing to protect.
	databaseServerReasonLongTermBackupWaitingForServer = "WaitingForServer"
	// The cluster did not accept the backup instance object.
	databaseServerReasonLongTermBackupApplyFailed = "ApplyFailed"
)

// ASO: backup instance in the Backup vault. The operator has no delete verb.
// +kubebuilder:rbac:groups=dataprotection.azure.com,resources=backupvaultsbackupinstances,verbs=get;list;watch;create;update

// reconcileLongTermBackup runs the long-term backup step after a successful
// reconcile of the server: a backup instance in the Backup vault for each
// server that asks for one. The step does not wait for Ready. A backup failure
// never changes Ready, and it changes the requeue only when the server
// reconcile asked for none.
func (r *DatabaseServerReconciler) reconcileLongTermBackup(
	ctx context.Context,
	db *storagev1alpha1.DatabaseServer,
	result ctrl.Result,
) (ctrl.Result, error) {
	if backupErr := r.ensureLongTermBackup(ctx, db); backupErr != nil {
		log.FromContext(ctx).Error(backupErr, "failed to ensure the long-term backup for database server")
		if result.IsZero() {
			return ctrl.Result{}, backupErr
		}
	}
	return result, nil
}

// ensureLongTermBackup creates the backup instance for a server that asks for
// a long-term backup, when the operator has a backup policy. Terraform owns the
// vault, the policy and the roles of the vault identity.
//
// ASO has no right to delete a backup instance in Azure. With detach-on-delete,
// ASO releases the Kubernetes object without a call to Azure, so the backup
// instance and its copies stay when the DatabaseServer is deleted. The operator
// never deletes the object: garbage collection removes it with its owner.
func (r *DatabaseServerReconciler) ensureLongTermBackup(
	ctx context.Context,
	db *storagev1alpha1.DatabaseServer,
) error {
	off, offCond := longTermBackupOff(db)
	switch {
	case r.Config.BackupPolicyID == "" && !off:
		return r.setLongTermBackupCondition(ctx, db, &metav1.Condition{
			Status:  metav1.ConditionFalse,
			Reason:  databaseServerReasonLongTermBackupNoVault,
			Message: "The operator has no backup policy on this cluster, so it creates no long-term backup for this server",
		})
	case r.Config.BackupPolicyID == "":
		// The operator does not look for a backup instance here, because the
		// cluster can be without the ASO kind.
		return r.setLongTermBackupCondition(ctx, db, offCond)
	case off:
		return r.releaseLongTermBackup(ctx, db, offCond)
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

// longTermBackupOff reports whether the server gets no long-term backup. The
// condition is nil, unless the server asks for a backup that its server type
// cannot have.
func longTermBackupOff(db *storagev1alpha1.DatabaseServer) (bool, *metav1.Condition) {
	if !dbUtil.ResolveLongTermBackupEnabled(db.Spec.ServerType, db.Spec.LongTermBackupEnabled) {
		return true, nil
	}
	if !dbUtil.LongTermBackupSupported(db.Spec.ServerType) {
		return true, &metav1.Condition{
			Status:  metav1.ConditionFalse,
			Reason:  databaseServerReasonLongTermBackupNotSupported,
			Message: fmt.Sprintf("Only a prod server can have a long-term backup, and serverType is %q", db.Spec.ServerType),
		}
	}
	return false, nil
}

// releaseLongTermBackup stops the management of a backup instance that a server
// without a long-term backup still has. The operator and ASO have no right to
// stop a backup, so a person must do that in Azure. ASO sends the full spec to
// Azure at each sync, and Azure does not document what that does to a stopped
// backup. With skip, ASO only reads the state. A server that asks for a backup
// again has detach-on-delete again.
//
// The backup instance has the Azure name of the server, which the server
// reconcile writes to status.serverName. cond is the condition of a server that
// has no backup instance.
func (r *DatabaseServerReconciler) releaseLongTermBackup(
	ctx context.Context,
	db *storagev1alpha1.DatabaseServer,
	cond *metav1.Condition,
) error {
	name := db.Status.ServerName
	if name == "" {
		return r.setLongTermBackupCondition(ctx, db, cond)
	}
	var instance dataprotectionv1.BackupVaultsBackupInstance
	err := r.Get(ctx, client.ObjectKey{Name: name, Namespace: db.Namespace}, &instance)
	if client.IgnoreNotFound(err) != nil {
		return fmt.Errorf("get BackupVaultsBackupInstance %s/%s: %w", db.Namespace, name, err)
	}
	if err != nil || !metav1.IsControlledBy(&instance, db) {
		return r.setLongTermBackupCondition(ctx, db, cond)
	}

	if instance.Annotations[annotations.ReconcilePolicy] != string(annotations.ReconcilePolicySkip) {
		metav1.SetMetaDataAnnotation(&instance.ObjectMeta, annotations.ReconcilePolicy, string(annotations.ReconcilePolicySkip))
		if err := r.Update(ctx, &instance); err != nil {
			return fmt.Errorf("release BackupVaultsBackupInstance %s/%s: %w", db.Namespace, name, err)
		}
		log.FromContext(ctx).Info("the long-term backup is off, released the backup instance for database server", "name", name)
	}

	if cond == nil {
		cond = &metav1.Condition{
			Status:  metav1.ConditionFalse,
			Reason:  databaseServerReasonLongTermBackupDisabled,
			Message: "The long-term backup of this server is off",
		}
	}
	protection := dbUtil.BackupProtectionOf(&instance)
	if protection.Protected {
		protection.Message = fmt.Sprintf("Backup instance %s continues to make copies until the platform team stops it in Azure", name)
	}
	cond.Message += ". " + protection.Message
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
