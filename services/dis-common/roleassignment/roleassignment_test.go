package roleassignment

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	authorizationv1 "github.com/Azure/azure-service-operator/v2/api/authorization/v1api20220401"
	"github.com/Azure/azure-service-operator/v2/pkg/genruntime"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const (
	testNamespace          = "product-team-a"
	testName               = "app-one"
	testSubscriptionID     = "00000000-0000-0000-0000-000000000000"
	testIdentityID         = "11111111-1111-1111-1111-111111111111"
	testGroupID            = "22222222-2222-2222-2222-222222222222"
	testServicePrincipalID = "33333333-3333-3333-3333-333333333333"
	testAzureName          = "44444444-4444-4444-4444-444444444444"

	storageGroup         = "storage.azure.com"
	storageContainerKind = "StorageAccountsBlobServicesContainer"

	// Role definition IDs of the Azure built-in roles in the tests.
	serviceBusDataSenderRoleID       = "69a216fc-b8fb-44d8-bc22-1f3c2cd27a39"
	storageBlobDataReaderRoleID      = "2a2b9908-6ea1-4ae2-8e65-a410df84e7d1"
	storageBlobDataContributorRoleID = "ba92f5b4-2d11-453d-a403-e96b0029c9fe"
	storageBlobDelegatorRoleID       = "db58b8e5-c6ad-4a2a-8342-4190687cbf4a"

	keyVaultSecretsOfficerRole = "Key Vault Secrets Officer"
	readerRole                 = "Reader"

	servicePrincipalType = authorizationv1.RoleAssignmentProperties_PrincipalType_ServicePrincipal
	groupType            = authorizationv1.RoleAssignmentProperties_PrincipalType_Group

	ownerError = "the owner must"
	roleError  = "the role must"
)

var (
	containerOwner = genruntime.ArbitraryOwnerReference{Group: storageGroup, Kind: storageContainerKind, Name: testName}
	readerByID     = RoleByID(testSubscriptionID, storageBlobDataReaderRoleID)
)

func validParams() Params {
	return Params{
		Name:      testName,
		Namespace: testNamespace,
		AzureName: testAzureName,
		Owner:     containerOwner,
		Principal: ManagedIdentity(testIdentityID),
		Role:      readerByID,
	}
}

func roleAssignment(
	labels map[string]string,
	owner genruntime.ArbitraryOwnerReference,
	principalID string,
	principalType authorizationv1.RoleAssignmentProperties_PrincipalType,
	role genruntime.WellKnownResourceReference,
) *authorizationv1.RoleAssignment {
	return &authorizationv1.RoleAssignment{
		ObjectMeta: metav1.ObjectMeta{Name: testName, Namespace: testNamespace, Labels: labels},
		Spec: authorizationv1.RoleAssignment_Spec{
			AzureName:               testAzureName,
			Owner:                   &owner,
			PrincipalId:             &principalID,
			PrincipalType:           &principalType,
			RoleDefinitionReference: &role,
		},
	}
}

func TestBuild(t *testing.T) {
	t.Parallel()

	labels := map[string]string{"dis.altinn.cloud/component": "blob"}
	accountOwner := genruntime.ArbitraryOwnerReference{Group: storageGroup, Kind: "StorageAccount", Name: testName}
	armOwner := genruntime.ArbitraryOwnerReference{
		ARMID: "/subscriptions/" + testSubscriptionID + "/resourceGroups/rg-team-a",
	}

	tests := map[string]struct {
		params Params
		want   *authorizationv1.RoleAssignment
	}{
		"reader on a container for a managed identity": {
			params: validParams(),
			want:   roleAssignment(nil, containerOwner, testIdentityID, servicePrincipalType, readerByID),
		},
		"contributor on a container for a group": {
			params: Params{
				Name: testName, Namespace: testNamespace, Labels: labels, AzureName: testAzureName,
				Owner: containerOwner, Principal: Group(testGroupID),
				Role: RoleByID(testSubscriptionID, storageBlobDataContributorRoleID),
			},
			want: roleAssignment(labels, containerOwner, testGroupID, groupType,
				RoleByID(testSubscriptionID, storageBlobDataContributorRoleID)),
		},
		"delegator on a storage account for a service principal": {
			params: Params{
				Name: testName, Namespace: testNamespace, Labels: labels, AzureName: testAzureName,
				Owner: accountOwner, Principal: ServicePrincipal(testServicePrincipalID),
				Role: RoleByID(testSubscriptionID, storageBlobDelegatorRoleID),
			},
			want: roleAssignment(labels, accountOwner, testServicePrincipalID, servicePrincipalType,
				RoleByID(testSubscriptionID, storageBlobDelegatorRoleID)),
		},
		"built-in role by name on an owner by ARM ID": {
			params: Params{
				Name: testName, Namespace: testNamespace, AzureName: testAzureName,
				Owner: armOwner, Principal: Group(testGroupID), Role: RoleByName(readerRole),
			},
			want: roleAssignment(nil, armOwner, testGroupID, groupType, RoleByName(readerRole)),
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got, err := Build(tt.params)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !reflect.DeepEqual(tt.want, got) {
				t.Fatalf("Build() mismatch\nwant: %s\ngot:  %s", mustJSON(t, tt.want), mustJSON(t, got))
			}
		})
	}
}

// Build keeps each value as given: it does not trim spaces and it does not
// change the letter case. The operators that use this package later depend on
// this, because their role assignments must stay the same.
func TestBuildKeepsValues(t *testing.T) {
	t.Parallel()

	pad := func(s string) string { return " " + s + " " }
	const principalID = "ABCDEF01-2345-6789-abcd-EF0123456789"

	for name, role := range map[string]genruntime.WellKnownResourceReference{
		"role by ID":   {ResourceReference: genruntime.ResourceReference{ARMID: pad(readerByID.ARMID)}},
		"role by name": RoleByName(pad(readerRole)),
	} {
		params := Params{
			Name:      pad(testName),
			Namespace: pad(testNamespace),
			AzureName: testAzureName,
			Owner: genruntime.ArbitraryOwnerReference{
				Group: pad(storageGroup), Kind: pad(storageContainerKind), Name: pad(testName),
			},
			Principal: ManagedIdentity(pad(principalID)),
			Role:      role,
		}

		got, err := Build(params)
		if err != nil {
			t.Fatalf("%s: unexpected error: %v", name, err)
		}
		if got.Name != params.Name || got.Namespace != params.Namespace ||
			*got.Spec.Owner != params.Owner ||
			*got.Spec.PrincipalId != params.Principal.ID ||
			*got.Spec.RoleDefinitionReference != params.Role {
			t.Fatalf("%s: Build() changed a value\nparams: %+v\ngot: %s", name, params, mustJSON(t, got))
		}
	}
}

// Build accepts a GUID in upper case and the nil GUID, and keeps the value as
// given.
func TestBuildAcceptsGUIDForms(t *testing.T) {
	t.Parallel()

	for _, azureName := range []string{
		"ABCDEF01-2345-6789-ABCD-EF0123456789",
		"00000000-0000-0000-0000-000000000000",
	} {
		params := validParams()
		params.AzureName = azureName

		got, err := Build(params)
		if err != nil {
			t.Fatalf("Build() with Azure name %q: unexpected error: %v", azureName, err)
		}
		if got.Spec.AzureName != azureName {
			t.Fatalf("Build() changed the Azure name %q to %q", azureName, got.Spec.AzureName)
		}
	}
}

// Build copies the maps, so a change to the RoleAssignment does not change
// the Params of the caller.
func TestBuildCopiesMaps(t *testing.T) {
	t.Parallel()

	params := validParams()
	params.Labels = map[string]string{"team": "team-a"}
	params.Annotations = map[string]string{"note": "one"}

	got, err := Build(params)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	got.Labels["team"] = "team-b"
	got.Annotations["note"] = "two"

	if params.Labels["team"] != "team-a" || params.Annotations["note"] != "one" {
		t.Fatalf("Build() shares maps with its Params: labels %v, annotations %v", params.Labels, params.Annotations)
	}
}

func TestBuildErrors(t *testing.T) {
	t.Parallel()

	with := func(change func(*Params)) Params {
		p := validParams()
		change(&p)
		return p
	}

	tests := map[string]struct {
		params  Params
		wantErr string
	}{
		"no name":              {with(func(p *Params) { p.Name = "" }), "the name must not be empty"},
		"no namespace":         {with(func(p *Params) { p.Namespace = " " }), "the namespace must not be empty"},
		"no Azure name":        {with(func(p *Params) { p.AzureName = "" }), "the Azure name must not be empty"},
		"Azure name not GUID":  {with(func(p *Params) { p.AzureName = testName }), "is not a GUID"},
		"Azure name in braces": {with(func(p *Params) { p.AzureName = "{" + testAzureName + "}" }), "is not a GUID"},
		"no principal ID":      {with(func(p *Params) { p.Principal.ID = "" }), "the principal ID must not be empty"},
		"no principal type":    {with(func(p *Params) { p.Principal.Type = "" }), "the principal type must not be empty"},
		"no owner":             {with(func(p *Params) { p.Owner = genruntime.ArbitraryOwnerReference{} }), ownerError},
		"owner without kind":   {with(func(p *Params) { p.Owner.Kind = "" }), ownerError},
		"owner by object and ARM ID": {
			with(func(p *Params) { p.Owner.ARMID = "/subscriptions/" + testSubscriptionID }), ownerError,
		},
		"owner with blank name": {with(func(p *Params) { p.Owner.Name = " " }), ownerError},
		"no role":               {with(func(p *Params) { p.Role = genruntime.WellKnownResourceReference{} }), roleError},
		"two roles":             {with(func(p *Params) { p.Role.WellKnownName = readerRole }), roleError},
		"role by blank name":    {with(func(p *Params) { p.Role = RoleByName(" ") }), roleError},
		"role with Kubernetes name": {
			with(func(p *Params) { p.Role.Name = testName }), roleError,
		},
		"role without subscription": {
			with(func(p *Params) { p.Role = RoleByID("", storageBlobDataReaderRoleID) }), "has an empty part",
		},
		"role without role ID": {
			with(func(p *Params) { p.Role = RoleByID(testSubscriptionID, "") }), "has an empty part",
		},
		"all errors": {Params{}, strings.Join([]string{
			"the name must not be empty",
			"the namespace must not be empty",
			"the Azure name must not be empty",
			"the principal ID must not be empty",
			"the principal type must not be empty",
			ownerError + " have a group, a kind and a name, or only an ARM ID",
			roleError + " have only an ARM ID or only a well-known name",
		}, "\n")},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got, err := Build(tt.params)
			if err == nil {
				t.Fatalf("expected an error, got %s", mustJSON(t, got))
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("error %q does not contain %q", err, tt.wantErr)
			}
		})
	}
}

func TestPrincipals(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		got  Principal
		want authorizationv1.RoleAssignmentProperties_PrincipalType
	}{
		"managed identity":  {ManagedIdentity(testIdentityID), servicePrincipalType},
		"service principal": {ServicePrincipal(testIdentityID), servicePrincipalType},
		"group":             {Group(testIdentityID), groupType},
	}

	for name, tt := range tests {
		if tt.got.ID != testIdentityID || tt.got.Type != tt.want {
			t.Errorf("%s: got %+v, want ID %s and type %s", name, tt.got, testIdentityID, tt.want)
		}
	}
}

func TestRoles(t *testing.T) {
	t.Parallel()

	wantARMID := "/subscriptions/00000000-0000-0000-0000-000000000000/providers/Microsoft.Authorization/roleDefinitions/" +
		storageBlobDataReaderRoleID
	got := RoleByID(testSubscriptionID, storageBlobDataReaderRoleID)
	if got.ARMID != wantARMID || got.WellKnownName != "" {
		t.Errorf("RoleByID() = %+v, want only ARM ID %s", got, wantARMID)
	}
	if got = RoleByName(readerRole); got.WellKnownName != readerRole || got.ARMID != "" {
		t.Errorf("RoleByName() = %+v, want only well-known name %s", got, readerRole)
	}
}

func TestAzureName(t *testing.T) {
	t.Parallel()

	name := AzureName(testNamespace, testName, testIdentityID, readerRole)
	if !isGUID(name) {
		t.Fatalf("AzureName() = %q, want a GUID", name)
	}
	if again := AzureName(testNamespace, testName, testIdentityID, readerRole); again != name {
		t.Fatalf("AzureName() is not deterministic: %q and %q", name, again)
	}
	if other := AzureName(testNamespace, testName, testGroupID, readerRole); other == name {
		t.Fatalf("AzureName() = %q for two principals", name)
	}
	// The parts are joined with "/", so the seed is the joined string.
	seed := strings.Join([]string{testNamespace, testName, testIdentityID, readerRole}, "/")
	if joined := AzureName(seed); joined != name {
		t.Fatalf("AzureName() = %q for the joined seed, want %q", joined, name)
	}
}

// The files in testdata hold the RoleAssignment that a builder of an existing
// operator gives today, as JSON from json.MarshalIndent. Each file comes from a
// run of that builder with the input of the test case. Build must give the same
// JSON for the same input, so that the operator can use this package with no
// change to the Azure name of a role assignment that exists.
func TestBuildMatchesOperatorBuilders(t *testing.T) {
	t.Parallel()

	// dis-messaging-operator: the seed is the namespace, the Queue name, the
	// queue path, the principal ID and the role ID.
	queuePath := "/subscriptions/" + testSubscriptionID +
		"/resourceGroups/rg-messaging/providers/Microsoft.ServiceBus/namespaces/sb-messaging/queues/team-a.app-one"
	queueAzureName := AzureName(testNamespace, testName, queuePath, testIdentityID, serviceBusDataSenderRoleID)

	// dis-vault-operator: the seed is the namespace, the Azure name of the key
	// vault, the principal ID and the role name.
	const keyVaultAzureName = "kv-app-one-1a2b3c"
	keyVaultOwner := genruntime.ArbitraryOwnerReference{Group: "keyvault.azure.com", Kind: "Vault", Name: "app-one-akv"}

	tests := map[string]struct {
		golden string
		params Params
	}{
		"dis-messaging-operator BuildRoleAssignments": {
			golden: "messaging-queue-sender.json",
			params: Params{
				Name:      testName + "-" + queueAzureName,
				Namespace: testNamespace,
				Labels: map[string]string{
					"messaging.dis.altinn.cloud/managed-by": "dis-messaging-operator",
					"messaging.dis.altinn.cloud/queue":      testName,
				},
				Annotations: map[string]string{"serviceoperator.azure.com/reconcile-policy": "manage"},
				AzureName:   queueAzureName,
				Owner: genruntime.ArbitraryOwnerReference{
					Group: "servicebus.azure.com", Kind: "NamespacesQueue", Name: testName,
				},
				Principal: ManagedIdentity(testIdentityID),
				Role:      RoleByID(testSubscriptionID, serviceBusDataSenderRoleID),
			},
		},
		"dis-vault-operator BuildOwnerRoleAssignmentResource": {
			golden: "vault-owner.json",
			params: Params{
				Name:      testName + "-owner-ra",
				Namespace: testNamespace,
				Labels:    map[string]string{"vault.dis.altinn.cloud/name": testName},
				AzureName: AzureName(testNamespace, keyVaultAzureName, testIdentityID, keyVaultSecretsOfficerRole),
				Owner:     keyVaultOwner,
				Principal: ManagedIdentity(testIdentityID),
				Role:      RoleByName(keyVaultSecretsOfficerRole),
			},
		},
		"dis-vault-operator BuildGroupRoleAssignmentResource": {
			golden: "vault-group.json",
			params: Params{
				Name:      testName + "-group-ra",
				Namespace: testNamespace,
				Labels: map[string]string{
					"vault.dis.altinn.cloud/name":            testName,
					"vault.dis.altinn.cloud/assignment-kind": "group",
				},
				AzureName: AzureName(testNamespace, keyVaultAzureName, testGroupID, keyVaultSecretsOfficerRole),
				Owner:     keyVaultOwner,
				Principal: Group(testGroupID),
				Role:      RoleByName(keyVaultSecretsOfficerRole),
			},
		},
		// dis-pgsql-operator: the seed is the namespace, the DatabaseServer
		// name, the principal ID and the role name.
		"dis-pgsql-operator buildDebugAccessRoleAssignment": {
			golden: "pgsql-debug-access.json",
			params: Params{
				Name:      testName + "-dbg-ra-8a731a7d55",
				Namespace: testNamespace,
				Labels: map[string]string{
					"dis.altinn.cloud/database-server-name": testName,
					"dis.altinn.cloud/component":            "debug-access",
				},
				AzureName: AzureName(testNamespace, testName, testGroupID, readerRole),
				Owner: genruntime.ArbitraryOwnerReference{
					Group: "dbforpostgresql.azure.com", Kind: "FlexibleServer", Name: testName,
				},
				Principal: Group(testGroupID),
				Role:      RoleByName(readerRole),
			},
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			want, err := os.ReadFile(filepath.Join("testdata", tt.golden))
			if err != nil {
				t.Fatalf("read golden file: %v", err)
			}
			got, err := Build(tt.params)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if gotJSON := mustJSON(t, got) + "\n"; !bytes.Equal(want, []byte(gotJSON)) {
				t.Fatalf("Build() is not the same as testdata/%s\nwant:\n%s\ngot:\n%s", tt.golden, want, gotJSON)
			}
		})
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()

	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(b)
}
