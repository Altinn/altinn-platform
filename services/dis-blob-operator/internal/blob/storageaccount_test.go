package blob

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"

	storagev1 "github.com/Azure/azure-service-operator/v2/api/storage/v20250601"
	"github.com/Azure/azure-service-operator/v2/pkg/common/annotations"
	"github.com/google/go-cmp/cmp"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	blobv1alpha1 "github.com/Altinn/altinn-platform/services/dis-blob-operator/api/v1alpha1"
	"github.com/Altinn/altinn-platform/services/dis-blob-operator/internal/config"
)

var updateGolden = flag.Bool("update", false, "write the golden files in testdata")

const subnetPrefix = "/subscriptions/" + testSubscriptionID +
	"/resourceGroups/rg-network/providers/Microsoft.Network/virtualNetworks/vnet-aks/subnets/"

var (
	syspool  = subnetPrefix + "aks-syspool"
	workpool = subnetPrefix + "aks-workpool"
	vpn      = "/subscriptions/11111111-1111-1111-1111-111111111111" +
		"/resourceGroups/rg-vpn/providers/Microsoft.Network/virtualNetworks/vnet-vpn/subnets/exit-node"
)

func testConfig(vpnSubnetID string, aksSubnetIDs ...string) *config.OperatorConfig {
	return &config.OperatorConfig{
		SubscriptionID:      testSubscriptionID,
		TenantID:            "22222222-2222-2222-2222-222222222222",
		ResourceGroup:       testResourceGroup,
		Location:            "norwayeast",
		Environment:         "at22",
		AKSSubnetIDs:        aksSubnetIDs,
		VPNExitNodeSubnetID: vpnSubnetID,
		DefaultRedundancy:   blobv1alpha1.RedundancyLRS,
		BaseTags:            map[string]string{"env": "at22"},
	}
}

func testAccount(spec blobv1alpha1.StorageAccountSpec) *blobv1alpha1.StorageAccount {
	return &blobv1alpha1.StorageAccount{
		ObjectMeta: metav1.ObjectMeta{Name: "app-one", Namespace: "product-team-a"},
		Spec:       spec,
	}
}

func buildStorageAccount(t *testing.T, account *blobv1alpha1.StorageAccount, cfg *config.OperatorConfig, redundancy blobv1alpha1.Redundancy) *storagev1.StorageAccount {
	t.Helper()

	tags, _ := Tags(account, cfg.BaseTags)
	got, err := BuildStorageAccount(account, cfg, redundancy, tags)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	return got
}

// Each file in testdata has the JSON of an ASO object from a builder. Run
// the tests with -update to write the files again, and read the diff.
func TestBuildersMatchGoldenFiles(t *testing.T) {
	t.Parallel()

	account := testAccount(blobv1alpha1.StorageAccountSpec{
		Tags:           map[string]string{"team": "a", "ENV": "prod"},
		DeletionPolicy: blobv1alpha1.DeletionPolicyRetain,
	})
	objects := map[string]any{
		"storageaccount.json": buildStorageAccount(t, account, testConfig(vpn, syspool, workpool), blobv1alpha1.RedundancyZRS),
		"blobservice.json":    BuildBlobService(account),
		"blobcontainer.json": BuildBlobContainer(testContainer("app-one-data", blobv1alpha1.BlobContainerSpec{
			Account: blobv1alpha1.StorageAccountRef{Name: account.Name},
			Name:    "data",
		})),
	}

	for golden, object := range objects {
		t.Run(golden, func(t *testing.T) {
			t.Parallel()

			got, err := json.MarshalIndent(object, "", "  ")
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			got = append(got, '\n')
			path := filepath.Join("testdata", golden)
			if *updateGolden {
				if err := os.WriteFile(path, got, 0o600); err != nil {
					t.Fatalf("write golden file: %v", err)
				}
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read golden file: %v", err)
			}
			if !bytes.Equal(want, got) {
				t.Fatalf("the object is not the same as %s\nwant:\n%s\ngot:\n%s", path, want, got)
			}
		})
	}
}

func TestBuildStorageAccountRedundancy(t *testing.T) {
	t.Parallel()

	tests := map[blobv1alpha1.Redundancy]storagev1.SkuName{
		blobv1alpha1.RedundancyLRS:  storagev1.SkuName_Standard_LRS,
		blobv1alpha1.RedundancyZRS:  storagev1.SkuName_Standard_ZRS,
		blobv1alpha1.RedundancyGRS:  storagev1.SkuName_Standard_GRS,
		blobv1alpha1.RedundancyGZRS: storagev1.SkuName_Standard_GZRS,
	}

	for redundancy, want := range tests {
		t.Run(string(redundancy), func(t *testing.T) {
			t.Parallel()

			// The default of the configuration is LRS. The builder must use
			// the redundancy that it gets.
			got := buildStorageAccount(t, testAccount(blobv1alpha1.StorageAccountSpec{}), testConfig("", syspool), redundancy)
			if *got.Spec.Sku.Name != want {
				t.Fatalf("SKU %q, want %q", *got.Spec.Sku.Name, want)
			}
		})
	}

	for _, redundancy := range []blobv1alpha1.Redundancy{"", "RAGRS", "lrs"} {
		if _, err := BuildStorageAccount(testAccount(blobv1alpha1.StorageAccountSpec{}), testConfig("", syspool), redundancy, nil); err == nil {
			t.Errorf("redundancy %q: want an error", redundancy)
		}
	}
}

func TestBuildersDeletionPolicy(t *testing.T) {
	t.Parallel()

	detach := map[string]string{
		annotations.ReconcilePolicy: string(annotations.ReconcilePolicyDetachOnDelete),
	}
	manage := map[string]string{
		annotations.ReconcilePolicy: string(annotations.ReconcilePolicyManage),
	}
	tests := map[string]struct {
		policy blobv1alpha1.DeletionPolicy
		want   map[string]string
	}{
		"Retain keeps the storage account":         {blobv1alpha1.DeletionPolicyRetain, detach},
		"empty policy keeps the storage account":   {"", detach},
		"Delete gives the reconcile policy manage": {blobv1alpha1.DeletionPolicyDelete, manage},
	}

	for desc, tt := range tests {
		t.Run(desc, func(t *testing.T) {
			t.Parallel()

			account := testAccount(blobv1alpha1.StorageAccountSpec{DeletionPolicy: tt.policy})
			got := buildStorageAccount(t, account, testConfig("", syspool), blobv1alpha1.RedundancyZRS)
			if diff := cmp.Diff(tt.want, got.Annotations); diff != "" {
				t.Errorf("StorageAccount annotations (-want +got):\n%s", diff)
			}
			// ASO cannot delete a blob service, so it always detaches it.
			if diff := cmp.Diff(detach, BuildBlobService(account).Annotations); diff != "" {
				t.Errorf("StorageAccountsBlobService annotations (-want +got):\n%s", diff)
			}
		})
	}
}

func TestBuildStorageAccountFirewall(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		cfg  *config.OperatorConfig
		want []string
	}{
		"one AKS subnet":                    {testConfig("", syspool), []string{syspool}},
		"several AKS subnets":               {testConfig("", syspool, workpool), []string{syspool, workpool}},
		"one AKS subnet and the VPN":        {testConfig(vpn, syspool), []string{syspool, vpn}},
		"several AKS subnets and the VPN":   {testConfig(vpn, syspool, workpool), []string{syspool, workpool, vpn}},
		"the same subnet with another case": {testConfig(subnetPrefix+"AKS-SYSPOOL", syspool), []string{syspool}},
	}

	for desc, tt := range tests {
		t.Run(desc, func(t *testing.T) {
			t.Parallel()

			got := buildStorageAccount(t, testAccount(blobv1alpha1.StorageAccountSpec{}), tt.cfg, blobv1alpha1.RedundancyZRS)
			acls := got.Spec.NetworkAcls
			if *acls.DefaultAction != storagev1.NetworkRuleSet_DefaultAction_Deny || *acls.Bypass != "None" {
				t.Fatalf("default action %q and bypass %q, want Deny and None", *acls.DefaultAction, *acls.Bypass)
			}
			subnets := make([]string, 0, len(acls.VirtualNetworkRules))
			for _, rule := range acls.VirtualNetworkRules {
				if *rule.Action != storagev1.VirtualNetworkRule_Action_Allow {
					t.Errorf("rule for %s has action %q", rule.Reference.ARMID, *rule.Action)
				}
				subnets = append(subnets, rule.Reference.ARMID)
			}
			if diff := cmp.Diff(tt.want, subnets); diff != "" {
				t.Errorf("subnets of the rules (-want +got):\n%s", diff)
			}
		})
	}
}

func TestBuildBlobServiceOwner(t *testing.T) {
	t.Parallel()

	account := testAccount(blobv1alpha1.StorageAccountSpec{})
	storageAccount := buildStorageAccount(t, account, testConfig("", syspool), blobv1alpha1.RedundancyZRS)
	service := BuildBlobService(account)
	if service.Spec.Owner.Name != storageAccount.Name || service.Namespace != storageAccount.Namespace {
		t.Fatalf("owner %s/%s, want the ASO StorageAccount %s/%s",
			service.Namespace, service.Spec.Owner.Name, storageAccount.Namespace, storageAccount.Name)
	}
}
