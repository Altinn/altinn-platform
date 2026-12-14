package config

import (
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"strings"
	"testing"

	blobv1alpha1 "github.com/Altinn/altinn-platform/services/dis-blob-operator/api/v1alpha1"
)

const (
	testSubscriptionID = "00000000-0000-0000-0000-000000000001"
	testTenantID       = "00000000-0000-0000-0000-000000000002"
	testSubnetPrefix   = "/subscriptions/" + testSubscriptionID +
		"/resourceGroups/rg-network/providers/Microsoft.Network/virtualNetworks/vnet-a/subnets/"
)

func getenv(overrides map[string]string) func(string) string {
	env := map[string]string{
		envSubscriptionID: testSubscriptionID,
		envTenantID:       testTenantID,
		envResourceGroup:  "rg-blob",
		envLocation:       "norwayeast",
		envEnvironment:    "at22",
		envAKSSubnetIDs:   testSubnetPrefix + "aks-a," + testSubnetPrefix + "aks-b",
		envBaseTags:       `{"finops_environment":"test","finops_product":"dis"}`,
	}
	maps.Copy(env, overrides)
	return func(key string) string { return env[key] }
}

// tagsJSON gives count tags. The keys of platformtags.ForNamespace are
// part of the count.
func tagsJSON(count int) string {
	tags := map[string]string{"repository": "r", "finops_product": "p", "product": "p"}
	for i := range count - len(tags) {
		tags[fmt.Sprintf("tag%d", i)] = "value"
	}
	raw, _ := json.Marshal(tags)
	return string(raw)
}

func TestLoadRequiredOnly(t *testing.T) {
	t.Parallel()

	cfg, err := Load(getenv(nil))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := OperatorConfig{
		SubscriptionID:          testSubscriptionID,
		TenantID:                testTenantID,
		ResourceGroup:           "rg-blob",
		Location:                "norwayeast",
		Environment:             "at22",
		AKSSubnetIDs:            []string{testSubnetPrefix + "aks-a", testSubnetPrefix + "aks-b"},
		DefaultRedundancy:       blobv1alpha1.RedundancyZRS,
		MaxAccountsPerNamespace: 10,
		BaseTags:                map[string]string{"finops_environment": "test", "finops_product": "dis"},
	}
	if !reflect.DeepEqual(*cfg, want) {
		t.Fatalf("got %+v, want %+v", *cfg, want)
	}
}

func TestLoadAllValuesWithSpaces(t *testing.T) {
	t.Parallel()

	// Flux gives each value with a newline at the end.
	cfg, err := Load(getenv(map[string]string{
		envSubscriptionID:          testSubscriptionID + "\n",
		envResourceGroup:           " rg-blob\n",
		envEnvironment:             "at22\n",
		envAKSSubnetIDs:            testSubnetPrefix + "aks-a , " + testSubnetPrefix + "aks-b\n",
		envVPNExitNodeSubnetID:     " " + testSubnetPrefix + "vpn\n",
		envDefaultRedundancy:       "GZRS\n",
		envMaxAccountsPerNamespace: " 25\n",
		envBaseTags:                "{}\n",
	}))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.SubscriptionID != testSubscriptionID || cfg.ResourceGroup != "rg-blob" || cfg.Environment != "at22" {
		t.Fatalf("values are not trimmed: %+v", *cfg)
	}
	if want := []string{testSubnetPrefix + "aks-a", testSubnetPrefix + "aks-b"}; !reflect.DeepEqual(cfg.AKSSubnetIDs, want) {
		t.Fatalf("got subnets %v, want %v", cfg.AKSSubnetIDs, want)
	}
	if cfg.VPNExitNodeSubnetID != testSubnetPrefix+"vpn" {
		t.Fatalf("got VPN subnet %q", cfg.VPNExitNodeSubnetID)
	}
	if cfg.DefaultRedundancy != blobv1alpha1.RedundancyGZRS || cfg.MaxAccountsPerNamespace != 25 {
		t.Fatalf("got redundancy %q and limit %d", cfg.DefaultRedundancy, cfg.MaxAccountsPerNamespace)
	}
	if cfg.BaseTags != nil {
		t.Fatalf("got base tags %v, want nil", cfg.BaseTags)
	}
}

func TestLoadOptionalValuesEmpty(t *testing.T) {
	t.Parallel()

	cfg, err := Load(getenv(map[string]string{
		envVPNExitNodeSubnetID:     "",
		envDefaultRedundancy:       " ",
		envMaxAccountsPerNamespace: "\n",
	}))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.VPNExitNodeSubnetID != "" || cfg.DefaultRedundancy != DefaultRedundancy ||
		cfg.MaxAccountsPerNamespace != DefaultMaxAccountsPerNamespace {
		t.Fatalf("got %+v, want the defaults", *cfg)
	}
}

func TestLoadBaseTagLimit(t *testing.T) {
	t.Parallel()

	cfg, err := Load(getenv(map[string]string{envBaseTags: tagsJSON(MaxBaseTags)}))
	if err != nil {
		t.Fatalf("unexpected error for %d tags: %v", MaxBaseTags, err)
	}
	if len(cfg.BaseTags) != MaxBaseTags {
		t.Fatalf("got %d tags", len(cfg.BaseTags))
	}

	_, err = Load(getenv(map[string]string{envBaseTags: tagsJSON(MaxBaseTags + 1)}))
	if err == nil || !strings.Contains(err.Error(), "21 tags") {
		t.Fatalf("expected an error about the tag limit, got %v", err)
	}

	// The count includes the keys of platformtags.ForNamespace that are not
	// in the base tags.
	otherTags := func(count int, keys ...string) string {
		tags := make(map[string]string)
		for i := range count {
			tags[fmt.Sprintf("tag%d", i)] = "value"
		}
		for _, key := range keys {
			tags[key] = "value"
		}
		raw, _ := json.Marshal(tags)
		return string(raw)
	}
	for desc, tt := range map[string]struct {
		raw     string
		wantErr bool
	}{
		"17 tags and none of the keys": {otherTags(17), false},
		"18 tags and none of the keys": {otherTags(18), true},
		"18 tags and one of the keys":  {otherTags(17, "finops_product"), false},
		"19 tags and one of the keys":  {otherTags(18, "finops_product"), true},
	} {
		_, err := Load(getenv(map[string]string{envBaseTags: tt.raw}))
		if tt.wantErr != (err != nil) {
			t.Errorf("%s: got error %v", desc, err)
		}
		if err != nil && !strings.Contains(err.Error(), "21 tags (the keys repository, finops_product, product included)") {
			t.Errorf("%s: got error %v", desc, err)
		}
	}
}

func TestLoadNamesEveryMissingVariable(t *testing.T) {
	t.Parallel()

	_, err := Load(func(string) string { return " \n" })
	want := "missing required configuration: DISBLOB_AZURE_SUBSCRIPTION_ID, DISBLOB_AZURE_TENANT_ID, " +
		"DISBLOB_RESOURCE_GROUP, DISBLOB_LOCATION, DISBLOB_ENV, DISBLOB_AKS_SUBNET_IDS, DISBLOB_BASE_TAGS"
	if err == nil || err.Error() != want {
		t.Fatalf("expected %q, got %v", want, err)
	}
}

func TestLoadNamesEveryInvalidVariable(t *testing.T) {
	t.Parallel()

	_, err := Load(getenv(map[string]string{
		envTenantID:                "",
		envSubscriptionID:          "sub-a",
		envDefaultRedundancy:       "RA-GRS",
		envMaxAccountsPerNamespace: "0",
	}))
	if err == nil {
		t.Fatal("expected an error")
	}
	for _, want := range []string{
		"missing required configuration: " + envTenantID,
		"invalid " + envSubscriptionID,
		"invalid " + envDefaultRedundancy,
		"invalid " + envMaxAccountsPerNamespace,
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("expected the error to contain %q, got %q", want, err)
		}
	}
}

func TestLoadRejectsInvalidValues(t *testing.T) {
	t.Parallel()

	keyVaultID := "/subscriptions/" + testSubscriptionID + "/resourceGroups/rg-a/providers/Microsoft.KeyVault/vaults/kv-a"

	tests := map[string]struct{ key, value string }{
		"subscription is not a UUID":       {envSubscriptionID, "sub-a"},
		"tenant is not a UUID":             {envTenantID, "00000000-0000-0000-0000-00000000000"},
		"resource group ends with a dot":   {envResourceGroup, "rg-blob."},
		"resource group has a slash":       {envResourceGroup, "rg/blob"},
		"resource group is too long":       {envResourceGroup, strings.Repeat("r", 91)},
		"location is a display name":       {envLocation, "Norway East"},
		"location has upper case":          {envLocation, "NorwayEast"},
		"environment has upper case":       {envEnvironment, "AT22"},
		"environment has a hyphen":         {envEnvironment, "at-22"},
		"subnet is another resource":       {envAKSSubnetIDs, keyVaultID},
		"subnet list has an empty item":    {envAKSSubnetIDs, testSubnetPrefix + "aks-a,"},
		"subnet is the virtual network":    {envAKSSubnetIDs, strings.TrimSuffix(testSubnetPrefix, "/subnets/")},
		"VPN subnet is another resource":   {envVPNExitNodeSubnetID, keyVaultID},
		"redundancy in lower case":         {envDefaultRedundancy, "zrs"},
		"redundancy is not supported":      {envDefaultRedundancy, "RA-GZRS"},
		"limit is zero":                    {envMaxAccountsPerNamespace, "0"},
		"limit is negative":                {envMaxAccountsPerNamespace, "-1"},
		"limit is not a number":            {envMaxAccountsPerNamespace, "ten"},
		"base tags are not JSON":           {envBaseTags, "finops_product=dis"},
		"base tags are a Flux placeholder": {envBaseTags, "${DISBLOB_BASE_TAGS}"},
		"base tag value is a number":       {envBaseTags, `{"finops_product":1}`},
		"base tag key is empty":            {envBaseTags, `{" ":"dis"}`},
	}

	for desc, tt := range tests {
		t.Run(desc, func(t *testing.T) {
			t.Parallel()

			cfg, err := Load(getenv(map[string]string{tt.key: tt.value}))
			if err == nil {
				t.Fatalf("expected an error, got config %+v", *cfg)
			}
			if !strings.Contains(err.Error(), "invalid "+tt.key+":") {
				t.Fatalf("expected the error to name %s, got %q", tt.key, err)
			}
		})
	}
}
