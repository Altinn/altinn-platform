package blob

import (
	"regexp"
	"strings"
	"testing"
)

const (
	testSubscriptionID = "00000000-0000-0000-0000-000000000000"
	testResourceGroup  = "rg-dis-blob-at22"
)

var (
	azureNamePattern    = regexp.MustCompile(`^[a-z0-9]{3,24}$`)
	testResourceGroupID = ResourceGroupID(testSubscriptionID, testResourceGroup)
)

func TestResourceGroupID(t *testing.T) {
	t.Parallel()

	want := "/subscriptions/00000000-0000-0000-0000-000000000000/resourceGroups/rg-dis-blob-at22"
	if testResourceGroupID != want {
		t.Fatalf("got %q, want %q", testResourceGroupID, want)
	}
}

func TestAzureStorageAccountName(t *testing.T) {
	t.Parallel()

	longNamespace := strings.Repeat("n", 63)
	longName := strings.Repeat("a", 253)

	tests := map[string]struct {
		namespace, name, environment string
		wantPrefix                   string
	}{
		"short values":            {"team-a", "app-one", "at22", "teamaapponeat2"},
		"hyphens and digits":      {"product-a1", "app-2-data", "tt02", "producta1app2d"},
		"longest namespace, name": {longNamespace, longName, "prod", strings.Repeat("n", 14)},
		"one character each":      {"a", "b", "c", "abc"},
		"dots in the name":        {"team-a", "app.one", "at22", "teamaapponeat2"},
	}

	for desc, tt := range tests {
		t.Run(desc, func(t *testing.T) {
			t.Parallel()

			got := AzureStorageAccountName(tt.namespace, tt.name, tt.environment, testResourceGroupID)
			if !azureNamePattern.MatchString(got) {
				t.Fatalf("%q is not a valid storage account name", got)
			}
			if !strings.HasPrefix(got, tt.wantPrefix) {
				t.Fatalf("%q does not start with %q", got, tt.wantPrefix)
			}
			if len(got) != min(len(tt.wantPrefix)+azureNameHashLength, AzureNameMaxLength) {
				t.Fatalf("%q has length %d", got, len(got))
			}
			if again := AzureStorageAccountName(tt.namespace, tt.name, tt.environment, testResourceGroupID); again != got {
				t.Fatalf("the name changed from %q to %q", got, again)
			}
		})
	}
}

func TestAzureStorageAccountNameIsUnique(t *testing.T) {
	t.Parallel()

	long := strings.Repeat("a", 40)
	otherGroup := ResourceGroupID(testSubscriptionID, "rg-dis-blob-at22-b")
	otherSubscription := ResourceGroupID("11111111-1111-1111-1111-111111111111", testResourceGroup)

	// Each pair has the same prefix, because the name drops a character or
	// cuts the prefix, or because only the resource group is different. Only
	// the hash makes the names different.
	pairs := map[string][2][4]string{
		"hyphen dropped":         {{"team-a", "app-one", "at22", testResourceGroupID}, {"team-a", "appone", "at22", testResourceGroupID}},
		"hyphen moved":           {{"team-a", "app-one", "at22", testResourceGroupID}, {"teama", "app-one", "at22", testResourceGroupID}},
		"dot dropped":            {{"team-a", "app.one", "at22", testResourceGroupID}, {"team-a", "appone", "at22", testResourceGroupID}},
		"namespace and name":     {{"team-ab", "c", "at22", testResourceGroupID}, {"team-a", "bc", "at22", testResourceGroupID}},
		"environment":            {{"team-a", "app-one", "at22", testResourceGroupID}, {"team-a", "app-one", "at23", testResourceGroupID}},
		"end of a long name cut": {{"team-a", long + "1", "at22", testResourceGroupID}, {"team-a", long + "2", "at22", testResourceGroupID}},
		"resource group":         {{"team-a", "app-one", "at22", testResourceGroupID}, {"team-a", "app-one", "at22", otherGroup}},
		"subscription":           {{"team-a", "app-one", "at22", testResourceGroupID}, {"team-a", "app-one", "at22", otherSubscription}},
	}

	for desc, pair := range pairs {
		t.Run(desc, func(t *testing.T) {
			t.Parallel()

			first := AzureStorageAccountName(pair[0][0], pair[0][1], pair[0][2], pair[0][3])
			second := AzureStorageAccountName(pair[1][0], pair[1][1], pair[1][2], pair[1][3])
			if first == second {
				t.Fatalf("%v and %v both give %q", pair[0], pair[1], first)
			}
		})
	}
}

func TestAzureStorageAccountNameIgnoresResourceGroupCase(t *testing.T) {
	t.Parallel()

	upper := ResourceGroupID(strings.ToUpper(testSubscriptionID), strings.ToUpper(testResourceGroup))
	if a, b := AzureStorageAccountName("team-a", "app-one", "at22", testResourceGroupID),
		AzureStorageAccountName("team-a", "app-one", "at22", upper); a != b {
		t.Fatalf("the case of the resource group ID changed the name from %q to %q", a, b)
	}
}

func FuzzAzureStorageAccountName(f *testing.F) {
	f.Add("team-a", "app-one", "at22", testResourceGroupID)
	f.Add("", "", "", "")
	f.Add("ÆØÅ", "app_one", "AT22", "/subscriptions/X/resourceGroups/RG-Ø")
	f.Add(strings.Repeat("n", 63), strings.Repeat("a", 253), "prod", testResourceGroupID)

	f.Fuzz(func(t *testing.T, namespace, name, environment, resourceGroupID string) {
		got := AzureStorageAccountName(namespace, name, environment, resourceGroupID)
		if !azureNamePattern.MatchString(got) || len(got) < azureNameHashLength {
			t.Fatalf("%q, %q, %q, %q give %q", namespace, name, environment, resourceGroupID, got)
		}
		if again := AzureStorageAccountName(namespace, name, environment, resourceGroupID); again != got {
			t.Fatalf("the name changed from %q to %q", got, again)
		}
	})
}
