package database

import (
	"strings"
	"testing"

	dataprotectionv1 "github.com/Azure/azure-service-operator/v2/api/dataprotection/v1api20231101"
	dbforpostgresqlv1 "github.com/Azure/azure-service-operator/v2/api/dbforpostgresql/v20250801"
	"github.com/Azure/azure-service-operator/v2/pkg/genruntime"
	"github.com/Azure/azure-service-operator/v2/pkg/genruntime/conditions"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

const (
	testBackupVaultID  = "/subscriptions/00000000-0000-0000-0000-000000000000/resourceGroups/test-rg/providers/Microsoft.DataProtection/backupVaults/test-vault"
	testBackupPolicyID = testBackupVaultID + "/backupPolicies/weekly-12-months"
	testBackupServerID = "/subscriptions/00000000-0000-0000-0000-000000000000/resourceGroups/test-rg/providers/Microsoft.DBforPostgreSQL/flexibleServers/app-one-db-test"
	testBackupServer   = "app-one-db-test"
	testBackupLocation = "swedencentral"
)

func TestResolveLongTermBackupEnabled(t *testing.T) {
	on, off := true, false
	tests := []struct {
		name          string
		serverType    string
		requested     *bool
		want          bool
		wantSupported bool
	}{
		{name: "prod default", serverType: serverTypeProd, want: true, wantSupported: true},
		{name: "production default", serverType: "production", want: true, wantSupported: true},
		{name: "dev default", serverType: serverTypeDev},
		{name: "unknown server type default", serverType: "team-a"},
		{name: "prod with false", serverType: serverTypeProd, requested: &off, wantSupported: true},
		{name: "prod with true", serverType: serverTypeProd, requested: &on, want: true, wantSupported: true},
		{name: "dev with true", serverType: serverTypeDev, requested: &on, want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ResolveLongTermBackupEnabled(tt.serverType, tt.requested); got != tt.want {
				t.Errorf("ResolveLongTermBackupEnabled(%q) = %t, want %t", tt.serverType, got, tt.want)
			}
			if got := LongTermBackupSupported(tt.serverType); got != tt.wantSupported {
				t.Errorf("LongTermBackupSupported(%q) = %t, want %t", tt.serverType, got, tt.wantSupported)
			}
		})
	}
}

func TestBackupVaultIDFromPolicyID(t *testing.T) {
	vaultID, err := BackupVaultIDFromPolicyID(testBackupPolicyID)
	if err != nil {
		t.Fatalf("expected a valid policy ID, got error: %v", err)
	}
	if vaultID != testBackupVaultID {
		t.Fatalf("vault ID = %q, want %q", vaultID, testBackupVaultID)
	}
	if !strings.HasPrefix(testBackupPolicyID, vaultID+"/") {
		t.Fatalf("vault ID %q is not the prefix of the policy ID", vaultID)
	}
}

func TestBackupVaultIDFromPolicyIDRejectsOtherValues(t *testing.T) {
	tests := []struct {
		name     string
		policyID string
	}{
		{name: "not an ARM ID", policyID: "weekly-12-months"},
		{name: "unsubstituted placeholder", policyID: "${DISPG_BACKUP_POLICY_ID}"},
		{name: "the vault and not the policy", policyID: testBackupVaultID},
		{name: "another resource type", policyID: testBackupServerID},
		{
			name:     "policy without a resource group",
			policyID: "/subscriptions/00000000-0000-0000-0000-000000000000/providers/Microsoft.DataProtection/backupVaults/test-vault/backupPolicies/weekly-12-months",
		},
		{name: "no policy name", policyID: testBackupVaultID + "/backupPolicies"},
		{name: "slash at the end", policyID: testBackupPolicyID + "/"},
		{name: "empty segment", policyID: strings.Replace(testBackupPolicyID, "/backupPolicies/", "//backupPolicies/", 1)},
		{name: "child of a policy", policyID: testBackupPolicyID + "/versions/one"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			vaultID, err := BackupVaultIDFromPolicyID(tt.policyID)
			if err == nil {
				t.Fatalf("expected an error for %q, got vault ID %q", tt.policyID, vaultID)
			}
			if !strings.Contains(err.Error(), tt.policyID) {
				t.Fatalf("expected the error to name the value %q, got: %v", tt.policyID, err)
			}
		})
	}
}

func TestBackupInstanceSpec(t *testing.T) {
	source := BackupSource{ResourceID: testBackupServerID, Name: testBackupServer, Location: testBackupLocation}
	tags := map[string]string{"dis-database": "app-one-db"}

	spec := BackupInstanceSpec(testBackupVaultID, testBackupPolicyID, source, tags)

	if spec.AzureName != source.Name {
		t.Errorf("AzureName = %q, want the Azure name of the server %q", spec.AzureName, source.Name)
	}
	if spec.Owner == nil || spec.Owner.ARMID != testBackupVaultID || spec.Owner.Name != "" {
		t.Errorf("Owner = %#v, want the vault by ARM ID", spec.Owner)
	}
	if spec.Tags["dis-database"] != "app-one-db" {
		t.Errorf("Tags = %#v, want the given tags", spec.Tags)
	}

	properties := spec.Properties
	if properties == nil || properties.DataSourceInfo == nil || properties.DataSourceSetInfo == nil || properties.PolicyInfo == nil {
		t.Fatalf("Properties = %#v, want data source, data source set and policy", properties)
	}
	if got := deref(properties.ObjectType); got != "BackupInstance" {
		t.Errorf("ObjectType = %q, want BackupInstance", got)
	}
	if got := properties.PolicyInfo.PolicyReference; got == nil || got.ARMID != testBackupPolicyID {
		t.Errorf("PolicyReference = %#v, want the policy by ARM ID", got)
	}

	const serverType = "Microsoft.DBforPostgreSQL/flexibleServers"
	info, set := properties.DataSourceInfo, properties.DataSourceSetInfo
	checks := []struct {
		field     string
		got, want string
	}{
		{"dataSourceInfo.objectType", deref(info.ObjectType), "Datasource"},
		{"dataSourceInfo.datasourceType", deref(info.DatasourceType), serverType},
		{"dataSourceInfo.resourceType", deref(info.ResourceType), serverType},
		{"dataSourceInfo.resourceID", armID(info.ResourceReference), testBackupServerID},
		{"dataSourceInfo.resourceName", deref(info.ResourceName), source.Name},
		{"dataSourceInfo.resourceLocation", deref(info.ResourceLocation), source.Location},
		{"dataSourceSetInfo.objectType", deref(set.ObjectType), "DatasourceSet"},
		{"dataSourceSetInfo.datasourceType", deref(set.DatasourceType), serverType},
		{"dataSourceSetInfo.resourceType", deref(set.ResourceType), serverType},
		{"dataSourceSetInfo.resourceID", armID(set.ResourceReference), testBackupServerID},
		{"dataSourceSetInfo.resourceName", deref(set.ResourceName), source.Name},
		{"dataSourceSetInfo.resourceLocation", deref(set.ResourceLocation), source.Location},
	}
	for _, check := range checks {
		if check.got != check.want {
			t.Errorf("%s = %q, want %q", check.field, check.got, check.want)
		}
	}
}

func deref(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func armID(ref *genruntime.ResourceReference) string {
	if ref == nil {
		return ""
	}
	return ref.ARMID
}

// TestBackupInstanceKindServed covers the start check for a cluster where ASO
// has not installed the dataprotection CRDs.
func TestBackupInstanceKindServed(t *testing.T) {
	gvk := dataprotectionv1.GroupVersion.WithKind("BackupVaultsBackupInstance")

	err := BackupInstanceKindServed(meta.NewDefaultRESTMapper(nil))
	if err == nil || !meta.IsNoMatchError(err) {
		t.Fatalf("expected a no-match error for a cluster without the CRD, got: %v", err)
	}
	if !strings.Contains(err.Error(), "dataprotection.azure.com/*") {
		t.Fatalf("expected the error to name the ASO CRD pattern, got: %v", err)
	}

	served := meta.NewDefaultRESTMapper([]schema.GroupVersion{dataprotectionv1.GroupVersion})
	served.Add(gvk, meta.RESTScopeNamespace)
	if err := BackupInstanceKindServed(served); err != nil {
		t.Fatalf("expected no error for a cluster with the CRD, got: %v", err)
	}
}

func TestBackupSourceFromServer(t *testing.T) {
	serverID, location := testBackupServerID, testBackupLocation
	server := &dbforpostgresqlv1.FlexibleServer{
		Spec: dbforpostgresqlv1.FlexibleServer_Spec{AzureName: testBackupServer, Location: &location},
	}

	if source, ok := BackupSourceFromServer(server); ok {
		t.Fatalf("expected no source before ASO has the ARM ID of the server, got %#v", source)
	}
	if _, ok := BackupSourceFromServer(&dbforpostgresqlv1.FlexibleServer{}); ok {
		t.Fatal("expected no source for a server that does not exist")
	}

	server.Status.Id = &serverID
	source, ok := BackupSourceFromServer(server)
	want := BackupSource{ResourceID: testBackupServerID, Name: testBackupServer, Location: testBackupLocation}
	if !ok || source != want {
		t.Fatalf("source = %#v (ok=%t), want %#v", source, ok, want)
	}
}

func TestBackupProtectionOf(t *testing.T) {
	asoReady := func(status metav1.ConditionStatus, reason, message string) []conditions.Condition {
		return []conditions.Condition{{Type: conditions.ConditionTypeReady, Status: status, Reason: reason, Message: message}}
	}
	state := func(value dataprotectionv1.BackupInstance_CurrentProtectionState_STATUS) *dataprotectionv1.BackupInstance_STATUS {
		return &dataprotectionv1.BackupInstance_STATUS{CurrentProtectionState: &value}
	}
	// ASO keeps Ready=False while Azure reports ProtectionError.
	missingRole := "the vault identity has no role on the server"
	protectionError := state(dataprotectionv1.BackupInstance_CurrentProtectionState_STATUS_ProtectionError)
	protectionError.ProtectionErrorDetails = &dataprotectionv1.UserFacingError_STATUS{Message: &missingRole}

	tests := []struct {
		name        string
		generation  int64
		conditions  []conditions.Condition
		properties  *dataprotectionv1.BackupInstance_STATUS
		want        bool
		wantReason  string
		wantMessage string
	}{
		{name: "ASO has not reported yet", wantReason: BackupReasonWaiting},
		{
			name:        "ASO reports an Azure error",
			conditions:  asoReady(metav1.ConditionFalse, "AuthorizationFailed", "no right on the vault"),
			wantReason:  "AuthorizationFailed",
			wantMessage: "no right on the vault",
		},
		{
			name:        "Azure reports a protection error",
			conditions:  asoReady(metav1.ConditionFalse, "PostReconciliationFailure", "Backup Instance is in non terminal state"),
			properties:  protectionError,
			wantReason:  "ProtectionError",
			wantMessage: missingRole,
		},
		{
			name:       "Azure reports that the protection is stopped",
			conditions: asoReady(metav1.ConditionTrue, "Succeeded", ""),
			properties: state(dataprotectionv1.BackupInstance_CurrentProtectionState_STATUS_ProtectionStopped),
			wantReason: "ProtectionStopped",
		},
		{
			name:       "ASO applies a change to a protected server",
			conditions: asoReady(metav1.ConditionFalse, "Reconciling", "The resource is in the process of being reconciled"),
			properties: state(dataprotectionv1.BackupInstance_CurrentProtectionState_STATUS_ProtectionConfigured),
			wantReason: "Reconciling",
		},
		{
			name:        "ASO reports an Azure error after the protection was stopped",
			conditions:  asoReady(metav1.ConditionFalse, "AuthorizationFailed", "no right on the vault"),
			properties:  state(dataprotectionv1.BackupInstance_CurrentProtectionState_STATUS_ProtectionStopped),
			wantReason:  "AuthorizationFailed",
			wantMessage: "no right on the vault",
		},
		{
			name:       "ASO has not applied the current spec",
			generation: 2,
			conditions: asoReady(metav1.ConditionTrue, "Succeeded", ""),
			properties: state(dataprotectionv1.BackupInstance_CurrentProtectionState_STATUS_ProtectionConfigured),
			wantReason: BackupReasonWaiting,
		},
		{
			name:       "ASO is ready and gives no protection state",
			conditions: asoReady(metav1.ConditionTrue, "Succeeded", ""),
			wantReason: BackupReasonWaiting,
		},
		{
			name:       "Azure reports that the protection is configured",
			conditions: asoReady(metav1.ConditionTrue, "Succeeded", ""),
			properties: state(dataprotectionv1.BackupInstance_CurrentProtectionState_STATUS_ProtectionConfigured),
			want:       true,
			wantReason: BackupReasonConfigured,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			instance := &dataprotectionv1.BackupVaultsBackupInstance{}
			instance.Spec.AzureName = testBackupServer
			instance.Generation = tt.generation
			instance.Status.Conditions = tt.conditions
			instance.Status.Properties = tt.properties

			got := BackupProtectionOf(instance)
			if got.Protected != tt.want || got.Reason != tt.wantReason {
				t.Fatalf("protection = %t/%s, want %t/%s", got.Protected, got.Reason, tt.want, tt.wantReason)
			}
			if got.Message == "" || !strings.Contains(got.Message, tt.wantMessage) {
				t.Fatalf("message = %q, want it to contain %q", got.Message, tt.wantMessage)
			}
		})
	}
}
