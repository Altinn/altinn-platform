package database

import (
	"fmt"
	"strings"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore/arm"
	to "github.com/Azure/azure-sdk-for-go/sdk/azcore/to"
	dataprotectionv1 "github.com/Azure/azure-service-operator/v2/api/dataprotection/v1api20231101"
	dbforpostgresqlv1 "github.com/Azure/azure-service-operator/v2/api/dbforpostgresql/v20250801"
	"github.com/Azure/azure-service-operator/v2/pkg/genruntime"
	"github.com/Azure/azure-service-operator/v2/pkg/genruntime/conditions"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const (
	backupPolicyResourceType     = "Microsoft.DataProtection/backupVaults/backupPolicies"
	backupDatasourceResourceType = "Microsoft.DBforPostgreSQL/flexibleServers"

	// BackupReasonConfigured marks that Azure protects the server.
	BackupReasonConfigured = "Configured"
	// BackupReasonWaiting marks that ASO or Azure has not reported a state yet.
	BackupReasonWaiting = "Waiting"
)

// LongTermBackupSupported reports whether a server of this type can have a
// backup instance in the Backup vault. Only prod servers can.
func LongTermBackupSupported(serverType string) bool {
	return isProdServerType(serverType)
}

// ResolveLongTermBackupEnabled reports whether the server asks for a long-term
// backup. Without a requested value, only prod servers ask for one. The server
// type must also support it, see LongTermBackupSupported.
func ResolveLongTermBackupEnabled(serverType string, requested *bool) bool {
	if requested != nil {
		return *requested
	}
	return isProdServerType(serverType)
}

// BackupVaultIDFromPolicyID checks that policyID is the ARM ID of a backup
// policy in a Backup vault. It returns the ARM ID of that vault, which is the
// parent of the policy.
func BackupVaultIDFromPolicyID(policyID string) (string, error) {
	const want = "/subscriptions/<id>/resourceGroups/<group>/providers/" +
		"Microsoft.DataProtection/backupVaults/<vault>/backupPolicies/<policy>"

	parsed, err := arm.ParseResourceID(policyID)
	if err != nil {
		return "", fmt.Errorf("backup policy ID %q is not an ARM resource ID, want %s: %w", policyID, want, err)
	}
	resourceType := parsed.ResourceType.String()
	if !strings.EqualFold(resourceType, backupPolicyResourceType) || parsed.ResourceGroupName == "" {
		return "", fmt.Errorf("backup policy ID %q has the resource type %q, want %s", policyID, resourceType, want)
	}
	// The parser accepts an ID without a policy name and an ID with empty
	// segments. ASO rejects both later, on each backup instance.
	if parsed.Name == "" || !strings.EqualFold(parsed.String(), policyID) {
		return "", fmt.Errorf("backup policy ID %q is not complete, want %s", policyID, want)
	}
	return parsed.Parent.String(), nil
}

// BackupInstanceKindServed returns an error when the cluster does not serve
// the ASO kind of the backup instance.
func BackupInstanceKindServed(mapper meta.RESTMapper) error {
	gvk := dataprotectionv1.GroupVersion.WithKind("BackupVaultsBackupInstance")
	if _, err := mapper.RESTMapping(gvk.GroupKind(), gvk.Version); err != nil {
		return fmt.Errorf(
			"backup-policy-id is set, but the cluster does not serve %s; add dataprotection.azure.com/* to the ASO CRD pattern: %w",
			gvk, err,
		)
	}
	return nil
}

// BackupSource is the Azure server that a backup instance protects.
type BackupSource struct {
	ResourceID string
	Name       string
	Location   string
}

// BackupSourceFromServer returns the Azure identity of the server. It reports
// false until ASO has published the ARM ID, which it does after Azure has
// created the server.
func BackupSourceFromServer(server *dbforpostgresqlv1.FlexibleServer) (BackupSource, bool) {
	if server.Status.Id == nil || server.Spec.Location == nil {
		return BackupSource{}, false
	}
	source := BackupSource{
		ResourceID: strings.TrimSpace(*server.Status.Id),
		Name:       strings.TrimSpace(server.Spec.AzureName),
		Location:   strings.TrimSpace(*server.Spec.Location),
	}
	return source, source.ResourceID != "" && source.Name != "" && source.Location != ""
}

// BackupProtection is the state of a backup instance, as the status of the
// DatabaseServer shows it.
type BackupProtection struct {
	Protected bool
	Reason    string
	Message   string
}

// BackupProtectionOf maps the status of a backup instance. Protected is true
// only when ASO has applied the current spec and Azure reports the state
// ProtectionConfigured. ASO reports a state that is not final, such as
// ProtectionError, only as a failure of its check after the reconcile, so the
// state from Azure replaces that text. ASO reads the state at each sync.
func BackupProtectionOf(instance *dataprotectionv1.BackupVaultsBackupInstance) BackupProtection {
	const configured = dataprotectionv1.BackupInstance_CurrentProtectionState_STATUS_ProtectionConfigured
	name := instance.Spec.AzureName

	var state dataprotectionv1.BackupInstance_CurrentProtectionState_STATUS
	var detail string
	if properties := instance.Status.Properties; properties != nil {
		if properties.CurrentProtectionState != nil {
			state = *properties.CurrentProtectionState
		}
		if failure := properties.ProtectionErrorDetails; failure != nil && failure.Message != nil {
			detail = ": " + *failure.Message
		}
	}
	notProtected := BackupProtection{
		Reason:  string(state),
		Message: fmt.Sprintf("Azure reports the protection state %s for backup instance %s%s", state, name, detail),
	}
	stateKnown := state != "" && state != configured

	var ready conditions.Condition
	for _, cond := range instance.Status.Conditions {
		// A condition for an older spec says nothing about the current one.
		if cond.Type == conditions.ConditionTypeReady && cond.ObservedGeneration == instance.Generation {
			ready = cond
		}
	}
	switch {
	case ready.Status == metav1.ConditionFalse && ready.Reason == conditions.ReasonPostReconcileFailure.Name && stateKnown:
		return notProtected
	case ready.Status != metav1.ConditionTrue:
		waiting := BackupProtection{Reason: ready.Reason, Message: ready.Message}
		if waiting.Reason == "" {
			waiting.Reason = BackupReasonWaiting
		}
		if waiting.Message == "" {
			waiting.Message = "Waiting for ASO to apply the backup instance"
		}
		return waiting
	case stateKnown:
		return notProtected
	case state != configured:
		return BackupProtection{Reason: BackupReasonWaiting, Message: "Waiting for Azure to report the protection state"}
	}
	return BackupProtection{
		Protected: true,
		Reason:    BackupReasonConfigured,
		Message:   fmt.Sprintf("Backup instance %s protects the server", name),
	}
}

// BackupInstanceSpec returns the spec of the backup instance for one server.
// The backup instance has the Azure name of the server. That name is unique in
// Azure, so two servers never get the same backup instance in one vault.
// The values of the data source follow the Microsoft REST example:
// https://learn.microsoft.com/en-us/azure/backup/backup-azure-database-postgresql-flex-use-rest-api
func BackupInstanceSpec(
	vaultID, policyID string,
	source BackupSource,
	tags map[string]string,
) dataprotectionv1.BackupVaultsBackupInstance_Spec {
	return dataprotectionv1.BackupVaultsBackupInstance_Spec{
		AzureName: source.Name,
		Owner:     &genruntime.KnownResourceReference{ARMID: vaultID},
		Properties: &dataprotectionv1.BackupInstance{
			ObjectType: to.Ptr("BackupInstance"),
			DataSourceInfo: &dataprotectionv1.Datasource{
				ObjectType:        to.Ptr("Datasource"),
				DatasourceType:    to.Ptr(backupDatasourceResourceType),
				ResourceType:      to.Ptr(backupDatasourceResourceType),
				ResourceReference: &genruntime.ResourceReference{ARMID: source.ResourceID},
				ResourceName:      to.Ptr(source.Name),
				ResourceLocation:  to.Ptr(source.Location),
			},
			DataSourceSetInfo: &dataprotectionv1.DatasourceSet{
				ObjectType:        to.Ptr("DatasourceSet"),
				DatasourceType:    to.Ptr(backupDatasourceResourceType),
				ResourceType:      to.Ptr(backupDatasourceResourceType),
				ResourceReference: &genruntime.ResourceReference{ARMID: source.ResourceID},
				ResourceName:      to.Ptr(source.Name),
				ResourceLocation:  to.Ptr(source.Location),
			},
			PolicyInfo: &dataprotectionv1.PolicyInfo{
				PolicyReference: &genruntime.ResourceReference{ARMID: policyID},
			},
		},
		Tags: tags,
	}
}
