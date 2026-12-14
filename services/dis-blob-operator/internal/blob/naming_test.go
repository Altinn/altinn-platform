package blob

import (
	"regexp"
	"strings"
	"testing"
)

var azureNamePattern = regexp.MustCompile(`^[a-z0-9]{3,24}$`)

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

			got := AzureStorageAccountName(tt.namespace, tt.name, tt.environment)
			if !azureNamePattern.MatchString(got) {
				t.Fatalf("%q is not a valid storage account name", got)
			}
			if !strings.HasPrefix(got, tt.wantPrefix) {
				t.Fatalf("%q does not start with %q", got, tt.wantPrefix)
			}
			if len(got) != min(len(tt.wantPrefix)+azureNameHashLength, AzureNameMaxLength) {
				t.Fatalf("%q has length %d", got, len(got))
			}
			if again := AzureStorageAccountName(tt.namespace, tt.name, tt.environment); again != got {
				t.Fatalf("the name changed from %q to %q", got, again)
			}
		})
	}
}

func TestAzureStorageAccountNameIsUnique(t *testing.T) {
	t.Parallel()

	long := strings.Repeat("a", 40)

	// Each pair has the same prefix, because the name drops a character or
	// cuts the prefix. Only the hash makes the names different.
	pairs := map[string][2][3]string{
		"hyphen dropped":         {{"team-a", "app-one", "at22"}, {"team-a", "appone", "at22"}},
		"hyphen moved":           {{"team-a", "app-one", "at22"}, {"teama", "app-one", "at22"}},
		"dot dropped":            {{"team-a", "app.one", "at22"}, {"team-a", "appone", "at22"}},
		"namespace and name":     {{"team-ab", "c", "at22"}, {"team-a", "bc", "at22"}},
		"environment":            {{"team-a", "app-one", "at22"}, {"team-a", "app-one", "at23"}},
		"end of a long name cut": {{"team-a", long + "1", "at22"}, {"team-a", long + "2", "at22"}},
	}

	for desc, pair := range pairs {
		t.Run(desc, func(t *testing.T) {
			t.Parallel()

			first := AzureStorageAccountName(pair[0][0], pair[0][1], pair[0][2])
			second := AzureStorageAccountName(pair[1][0], pair[1][1], pair[1][2])
			if first == second {
				t.Fatalf("%v and %v both give %q", pair[0], pair[1], first)
			}
		})
	}
}

func FuzzAzureStorageAccountName(f *testing.F) {
	f.Add("team-a", "app-one", "at22")
	f.Add("", "", "")
	f.Add("ÆØÅ", "app_one", "AT22")
	f.Add(strings.Repeat("n", 63), strings.Repeat("a", 253), "prod")

	f.Fuzz(func(t *testing.T, namespace, name, environment string) {
		got := AzureStorageAccountName(namespace, name, environment)
		if !azureNamePattern.MatchString(got) {
			t.Fatalf("%q, %q, %q give %q", namespace, name, environment, got)
		}
		if again := AzureStorageAccountName(namespace, name, environment); again != got {
			t.Fatalf("the name changed from %q to %q", got, again)
		}
	})
}
