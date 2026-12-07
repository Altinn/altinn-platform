package controller

import (
	"context"
	"fmt"
	"strings"

	identityv1alpha1 "github.com/Altinn/altinn-platform/services/dis-identity-operator/api/v1alpha1"
	storagev1alpha1 "github.com/Altinn/altinn-platform/services/dis-pgsql-operator/api/v1alpha1"
	"github.com/Altinn/altinn-platform/services/dis-pgsql-operator/internal/connection"
	dbUtil "github.com/Altinn/altinn-platform/services/dis-pgsql-operator/internal/database"
	"github.com/Altinn/altinn-platform/services/dis-pgsql-operator/internal/naming"
	dbforpostgresqlv1 "github.com/Azure/azure-service-operator/v2/api/dbforpostgresql/v20250801"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/log"
)

func (r *DatabaseReconciler) ensureDatabaseAccess(
	ctx context.Context,
	database *storagev1alpha1.Database,
) (bool, string, string, error) {
	serverName := strings.TrimSpace(database.Spec.Server.Name)
	var db storagev1alpha1.DatabaseServer
	if err := r.Get(ctx, types.NamespacedName{
		Name:      serverName,
		Namespace: database.Namespace,
	}, &db); err != nil {
		if apierrors.IsNotFound(err) {
			return false, databaseReasonProvisioning, "Referenced DatabaseServer is not available", nil
		}
		return false, "", "", fmt.Errorf("get DatabaseServer %s/%s: %w", database.Namespace, serverName, err)
	}

	adminIdentity, requeue, err := r.resolveAdminIdentity(ctx, &db)
	if err != nil {
		return false, "", "", err
	}
	if requeue {
		return false, databaseReasonProvisioning, "Waiting for DatabaseServer admin identity", nil
	}

	accessPrincipals, serviceConnections, requeue, message, err := r.resolveDatabaseAccessPrincipals(ctx, database)
	if err != nil {
		return false, "", "", err
	}
	if requeue {
		return false, databaseReasonProvisioning, message, nil
	}

	conflict, err := r.principalBindingConflict(ctx, database, serverName, accessPrincipals)
	if err != nil {
		return false, "", "", err
	}
	if conflict != "" {
		return false, databaseReasonPrincipalClash, conflict, nil
	}

	var asoDatabase dbforpostgresqlv1.FlexibleServersDatabase
	asoDatabaseName := databaseASOResourceName(serverName, database.Status.DatabaseName)
	if err := r.Get(ctx, types.NamespacedName{
		Name:      asoDatabaseName,
		Namespace: database.Namespace,
	}, &asoDatabase); err != nil {
		if apierrors.IsNotFound(err) {
			return false, databaseReasonProvisioning, "Waiting for the database", nil
		}
		return false, "", "", fmt.Errorf("get FlexibleServersDatabase %s/%s: %w", database.Namespace, asoDatabaseName, err)
	}

	var flexibleServer dbforpostgresqlv1.FlexibleServer
	if err := r.Get(ctx, types.NamespacedName{
		Name:      serverName,
		Namespace: database.Namespace,
	}, &flexibleServer); err != nil {
		if apierrors.IsNotFound(err) {
			return false, databaseReasonProvisioning, "Waiting for the database server", nil
		}
		return false, "", "", fmt.Errorf("get FlexibleServer %s/%s: %w", database.Namespace, serverName, err)
	}

	wantedHash := databaseAccessHash(database, serverName, databaseAccessTargetUIDs{
		DatabaseServer: db.UID,
		FlexibleServer: flexibleServer.UID,
		Database:       asoDatabase.UID,
	}, adminIdentity, accessPrincipals)
	if database.Status.ProvisionedAccessHash == wantedHash {
		// The wanted access is in place. A Job is not necessary.
		// The finished Job can be gone, because its TTL deletes it.
		if err := r.publishDatabaseConnections(ctx, database, serviceConnections); err != nil {
			return false, "", "", err
		}
		return true, databaseReasonReady, "Database access is ready", nil
	}
	if database.Status.ProvisionedAccessHash != "" {
		// The wanted access changed. Clear the record before a new Job starts.
		// A Job thus runs only while the record is empty.
		// The next reconcile creates the Job.
		database.Status.ProvisionedAccessHash = ""
		return false, databaseReasonProvisioning, "Database access changed and is provisioned again", nil
	}

	jobName := databaseAccessProvisionJobName(database, wantedHash)
	complete, err := r.ensureUserProvisionJobForTarget(ctx, userProvisionJobSpec{
		Owner:               database,
		JobName:             jobName,
		Labels:              databaseAccessJobLabels(serverName, database.Name),
		ServiceAccountName:  adminIdentity.ServiceAccountName,
		AdminIdentityName:   adminIdentity.Name,
		ServerName:          serverName,
		DatabaseHost:        database.Status.Host,
		DatabaseName:        database.Status.DatabaseName,
		SchemaName:          database.Status.DatabaseName,
		AccessPrincipals:    accessPrincipals,
		RevokePublicConnect: true,
		SearchPathScope:     searchPathScopeDatabase,
	})
	if err != nil {
		return false, "", "", err
	}
	if complete {
		if err := r.publishDatabaseConnections(ctx, database, serviceConnections); err != nil {
			return false, "", "", err
		}
		database.Status.ProvisionedAccessHash = wantedHash
		return true, databaseReasonReady, "Database access is ready", nil
	}

	return false, databaseReasonProvisioning, "Database access provisioning job is running", nil
}

// publishDatabaseConnections writes one connection ConfigMap for each service
// connection of the Database.
func (r *DatabaseReconciler) publishDatabaseConnections(
	ctx context.Context,
	database *storagev1alpha1.Database,
	serviceConnections []resolvedServiceConnection,
) error {
	coords := make([]connection.Coordinates, 0, len(serviceConnections))
	for _, sc := range serviceConnections {
		coords = append(coords, connection.Coordinates{
			Host:        database.Status.Host,
			Port:        database.Status.Port,
			DBName:      database.Status.DatabaseName,
			User:        sc.ManagedIdentityName,
			IdentityRef: sc.IdentityRef,
		})
	}
	return r.reconcileConnectionConfigMaps(ctx, database, coords)
}

// resolvedServiceConnection pairs a service principal's spec identityRef.name
// (known at authoring time; drives the connection ConfigMap name and principal
// label) with the resolved managed-identity name the app authenticates as.
type resolvedServiceConnection struct {
	IdentityRef         string
	ManagedIdentityName string
}

func (r *DatabaseReconciler) resolveDatabaseAccessPrincipals(
	ctx context.Context,
	database *storagev1alpha1.Database,
) ([]dbUtil.AccessPrincipal, []resolvedServiceConnection, bool, string, error) {
	logger := log.FromContext(ctx)
	accessPrincipals := make([]dbUtil.AccessPrincipal, 0, len(database.Spec.Access.Principals))
	serviceConnections := make([]resolvedServiceConnection, 0, len(database.Spec.Access.Principals))
	seen := map[string]struct{}{}
	add := func(accessPrincipal dbUtil.AccessPrincipal) bool {
		key := string(accessPrincipal.PrincipalType) + ":" + strings.ToLower(accessPrincipal.PrincipalID)
		if _, ok := seen[key]; ok {
			return false
		}
		seen[key] = struct{}{}
		accessPrincipals = append(accessPrincipals, accessPrincipal)
		return true
	}

	for _, principal := range database.Spec.Access.Principals {
		// group and servicePrincipal principals get no connection ConfigMap:
		// there is no ApplicationIdentity to wire a consumer to.
		if accessPrincipal, ok := specAccessPrincipal(principal); ok {
			add(accessPrincipal)
			continue
		}
		if principal.IdentityRef == nil {
			continue
		}

		refName := strings.TrimSpace(principal.IdentityRef.Name)
		managedIdentityName, principalID, waiting, err := r.resolveIdentityRef(ctx, database.Namespace, refName)
		if err != nil {
			return nil, nil, false, "", err
		}
		if waiting != "" {
			logger.Info("ApplicationIdentity for Database access not resolved yet", "name", refName, "state", waiting)
			return nil, nil, true, waiting, nil
		}

		if add(dbUtil.AccessPrincipal{
			Role:          databaseAccessPayloadRole(principal.Role),
			Name:          managedIdentityName,
			PrincipalID:   principalID,
			PrincipalType: dbUtil.PrincipalTypeService,
		}) {
			serviceConnections = append(serviceConnections, resolvedServiceConnection{
				IdentityRef:         refName,
				ManagedIdentityName: managedIdentityName,
			})
		}
	}

	if len(accessPrincipals) == 0 {
		return nil, nil, false, "", fmt.Errorf("database access principal resolution produced no principals")
	}
	return accessPrincipals, serviceConnections, false, "", nil
}

// specAccessPrincipal returns the access principal of a group or servicePrincipal
// entry, which the spec defines in full.
func specAccessPrincipal(principal storagev1alpha1.DatabaseAccessPrincipalSpec) (dbUtil.AccessPrincipal, bool) {
	role := databaseAccessPayloadRole(principal.Role)
	switch {
	case principal.Group != nil:
		return dbUtil.AccessPrincipal{
			Role:          role,
			Name:          strings.TrimSpace(principal.Group.Name),
			PrincipalID:   strings.TrimSpace(principal.Group.PrincipalId),
			PrincipalType: dbUtil.PrincipalTypeGroup,
		}, true
	case principal.ServicePrincipal != nil:
		return dbUtil.AccessPrincipal{
			Role:          role,
			Name:          strings.TrimSpace(principal.ServicePrincipal.Name),
			PrincipalID:   strings.TrimSpace(principal.ServicePrincipal.PrincipalId),
			PrincipalType: dbUtil.PrincipalTypeService,
		}, true
	default:
		return dbUtil.AccessPrincipal{}, false
	}
}

// resolveIdentityRef returns the managed identity name and principal id of an
// ApplicationIdentity. While they are not available it returns a message that
// says what it waits for.
func (r *DatabaseReconciler) resolveIdentityRef(
	ctx context.Context,
	namespace, refName string,
) (string, string, string, error) {
	var appIdentity identityv1alpha1.ApplicationIdentity
	if err := r.Get(ctx, types.NamespacedName{Name: refName, Namespace: namespace}, &appIdentity); err != nil {
		if apierrors.IsNotFound(err) {
			return "", "", fmt.Sprintf("Waiting for ApplicationIdentity %q", refName), nil
		}
		return "", "", "", fmt.Errorf("get ApplicationIdentity %s/%s: %w", namespace, refName, err)
	}

	if ready, readyFound := applicationIdentityReady(&appIdentity); readyFound && !ready {
		return "", "", fmt.Sprintf("Waiting for ApplicationIdentity %q to be ready", refName), nil
	}

	var managedIdentityName, principalID string
	if appIdentity.Status.ManagedIdentityName != nil {
		managedIdentityName = strings.TrimSpace(*appIdentity.Status.ManagedIdentityName)
	}
	if appIdentity.Status.PrincipalID != nil {
		principalID = strings.TrimSpace(*appIdentity.Status.PrincipalID)
	}
	if managedIdentityName == "" || principalID == "" {
		return "", "", fmt.Sprintf("Waiting for ApplicationIdentity %q status", refName), nil
	}
	return managedIdentityName, principalID, "", nil
}

// principalBindingConflict reports a principal name of the Database that another
// Database on the same server binds to another Entra object. The access Job
// rebinds an existing role to the object it is given, so without this check the
// Jobs of the two Databases would move the shared role, and the grants of both
// Databases, between the two objects. Both Databases wait until the conflict is
// resolved. The lookups read from the cache.
func (r *DatabaseReconciler) principalBindingConflict(
	ctx context.Context,
	database *storagev1alpha1.Database,
	serverName string,
	accessPrincipals []dbUtil.AccessPrincipal,
) (string, error) {
	var databases storagev1alpha1.DatabaseList
	if err := r.List(ctx, &databases, client.InNamespace(database.Namespace)); err != nil {
		return "", fmt.Errorf("list Databases in %s: %w", database.Namespace, err)
	}

	others := map[string][]dbUtil.AccessPrincipal{}
	for i := range databases.Items {
		other := &databases.Items[i]
		if other.UID == database.UID || !other.DeletionTimestamp.IsZero() ||
			strings.TrimSpace(other.Spec.Server.Name) != serverName {
			continue
		}
		principals, err := r.peerAccessPrincipals(ctx, other)
		if err != nil {
			return "", err
		}
		others[other.Name] = principals
	}
	return dbUtil.FindPrincipalBindingConflict(accessPrincipals, others), nil
}

// peerAccessPrincipals returns every principal of another Database whose role
// name is known. Unlike resolveDatabaseAccessPrincipals it does not stop at an
// identityRef that is not resolved yet: that one is left out, since its role
// name is not known, but the other principals still count for conflicts.
func (r *DatabaseReconciler) peerAccessPrincipals(
	ctx context.Context,
	database *storagev1alpha1.Database,
) ([]dbUtil.AccessPrincipal, error) {
	principals := make([]dbUtil.AccessPrincipal, 0, len(database.Spec.Access.Principals))
	for _, principal := range database.Spec.Access.Principals {
		if accessPrincipal, ok := specAccessPrincipal(principal); ok {
			principals = append(principals, accessPrincipal)
			continue
		}
		if principal.IdentityRef == nil {
			continue
		}
		name, principalID, waiting, err := r.resolveIdentityRef(ctx, database.Namespace, strings.TrimSpace(principal.IdentityRef.Name))
		if err != nil {
			return nil, err
		}
		if waiting != "" {
			continue
		}
		principals = append(principals, dbUtil.AccessPrincipal{
			Name:          name,
			PrincipalID:   principalID,
			PrincipalType: dbUtil.PrincipalTypeService,
		})
	}
	return principals, nil
}

func databaseAccessPayloadRole(role storagev1alpha1.DatabaseAccessRole) dbUtil.AccessRole {
	switch role {
	case storagev1alpha1.DatabaseAccessRoleReader:
		return dbUtil.AccessRoleReader
	case storagev1alpha1.DatabaseAccessRoleWriter:
		return dbUtil.AccessRoleWriter
	case storagev1alpha1.DatabaseAccessRoleOwner:
		return dbUtil.AccessRoleOwner
	default:
		return dbUtil.AccessRole(role)
	}
}

// databaseAccessTargetUIDs holds the UIDs of the resources that an access Job
// provisions against. A resource that is created again has a new UID.
type databaseAccessTargetUIDs struct {
	DatabaseServer types.UID
	FlexibleServer types.UID
	Database       types.UID
}

// databaseAccessHash returns the hash of the wanted access of a Database.
// The hash changes when an input of the provisioning Job changes.
// The hash also changes when the DatabaseServer, the FlexibleServer or the
// database resource is created again.
// A change to this payload makes the operator provision the access of all
// Databases again.
func databaseAccessHash(
	database *storagev1alpha1.Database,
	serverName string,
	targetUIDs databaseAccessTargetUIDs,
	adminIdentity resolvedAdminIdentity,
	accessPrincipals []dbUtil.AccessPrincipal,
) string {
	accessPayload, err := dbUtil.MarshalAccessPrincipals(accessPrincipals)
	if err != nil {
		accessPayload = err.Error()
	}
	payload := strings.Join([]string{
		"server=" + serverName,
		"serverUID=" + string(targetUIDs.DatabaseServer),
		"flexibleServerUID=" + string(targetUIDs.FlexibleServer),
		"database=" + database.Status.DatabaseName,
		"databaseUID=" + string(targetUIDs.Database),
		"host=" + database.Status.Host,
		"adminSA=" + adminIdentity.ServiceAccountName,
		"admin=" + adminIdentity.Name,
		"access=" + accessPayload,
		"schema=" + database.Status.DatabaseName,
		"revokePublicConnect=true",
		"searchPathScope=database",
	}, ";")
	return naming.StableSHA256Hex(payload)
}

// databaseAccessProvisionJobName returns the Job name for an access hash.
// A complete Job with this name shows that the access with this hash is
// provisioned.
func databaseAccessProvisionJobName(database *storagev1alpha1.Database, accessHash string) string {
	base := fmt.Sprintf("%s-access-provision", database.Name)
	return naming.WithRequiredSuffix(base, "-"+accessHash[:8], 63, "ldb")
}

func databaseAccessJobLabels(serverName, databaseName string) map[string]string {
	return map[string]string{
		databaseServerNameLabelKey:                   serverName,
		databaseNameLabelKey:                         databaseName,
		databaseAccessProvisionLabelKey:              labelValueTrue,
		"dis.altinn.cloud/database-access-provision": labelValueTrue,
	}
}
