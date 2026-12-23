package config

import (
	"maps"
	"strings"
	"testing"
)

const (
	testResourceGroupID = "/subscriptions/00000000-0000-0000-0000-000000000000/resourceGroups/rg-one"
	testWorkspaceID     = testResourceGroupID + "/providers/Microsoft.Monitor/accounts/workspace-one"
)

func getenv(overrides map[string]string) func(string) string {
	env := map[string]string{
		envClusterName:     "cluster-a",
		envEnvironment:     "test",
		envWorkspaceID:     testWorkspaceID,
		envResourceGroupID: testResourceGroupID,
		envLocation:        "norwayeast",
	}
	maps.Copy(env, overrides)
	return func(key string) string { return env[key] }
}

func TestLoad(t *testing.T) {
	t.Parallel()

	want := func(change func(*OperatorConfig)) OperatorConfig {
		cfg := OperatorConfig{
			ClusterName: "cluster-a", Environment: "test",
			WorkspaceID: testWorkspaceID, ResourceGroupID: testResourceGroupID, Location: "norwayeast",
		}
		change(&cfg)
		return cfg
	}
	unchanged := func(*OperatorConfig) {}
	lowerCaseID := strings.ToLower(testWorkspaceID)
	longest := strings.Repeat("a", 63)
	upperCaseID := "/subscriptions/ABCDEF12-3456-7890-ABCD-EF1234567890/resourceGroups/rg-one"

	tests := map[string]struct {
		overrides map[string]string
		want      OperatorConfig
	}{
		"a subscription ID in upper case": {map[string]string{envResourceGroupID: upperCaseID},
			want(func(cfg *OperatorConfig) { cfg.ResourceGroupID = upperCaseID })},
		"plain values": {nil, want(unchanged)},
		"white space around": {map[string]string{
			envClusterName: " cluster-a\n", envEnvironment: "\ttest ", envWorkspaceID: testWorkspaceID + "\n",
			envResourceGroupID: testResourceGroupID + "\n", envLocation: "norwayeast\n",
		}, want(unchanged)},
		"every allowed sign": {map[string]string{envClusterName: "Cluster_a.b-1", envEnvironment: "t"},
			want(func(cfg *OperatorConfig) { cfg.ClusterName, cfg.Environment = "Cluster_a.b-1", "t" })},
		"the longest cluster name": {map[string]string{envClusterName: longest},
			want(func(cfg *OperatorConfig) { cfg.ClusterName = longest })},
		"a resource ID in lower case": {map[string]string{envWorkspaceID: lowerCaseID},
			want(func(cfg *OperatorConfig) { cfg.WorkspaceID = lowerCaseID })},
		"other variables exist": {map[string]string{"DISSLO_OTHER": "x"}, want(unchanged)},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			cfg, err := Load(getenv(tt.overrides))
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if *cfg != tt.want {
				t.Fatalf("got %+v, want %+v", *cfg, tt.want)
			}
		})
	}
}

func TestLoadRejectsInvalidConfiguration(t *testing.T) {
	t.Parallel()

	const (
		signs           = ": use letters, digits, '.', '_' and '-', start and end with a letter or a digit, and use at most 63 characters"
		workspaceID     = ": use the ARM ID of a Microsoft.Monitor/accounts resource"
		resourceGroupID = ": use the ARM ID of a resource group"
		location        = ": use the name of an Azure region, for example norwayeast"
		all             = "missing required configuration: DISSLO_CLUSTER_NAME, DISSLO_ENV, DISSLO_WORKSPACE_RESOURCE_ID, " +
			"DISSLO_RULE_GROUP_RESOURCE_GROUP_ID, DISSLO_LOCATION"
	)
	longName := strings.Repeat("a", 64)

	tests := map[string]struct {
		overrides map[string]string
		want      string
	}{
		"nothing set": {
			map[string]string{envClusterName: "", envEnvironment: "", envWorkspaceID: "", envResourceGroupID: "", envLocation: ""},
			all,
		},
		"only white space": {
			map[string]string{envClusterName: " ", envEnvironment: "\n", envWorkspaceID: "\t", envResourceGroupID: " \n", envLocation: " "},
			all,
		},
		"no cluster name": {
			map[string]string{envClusterName: ""},
			"missing required configuration: DISSLO_CLUSTER_NAME",
		},
		"no environment": {
			map[string]string{envEnvironment: ""},
			"missing required configuration: DISSLO_ENV",
		},
		"no workspace": {
			map[string]string{envWorkspaceID: ""},
			"missing required configuration: DISSLO_WORKSPACE_RESOURCE_ID",
		},
		"no resource group": {
			map[string]string{envResourceGroupID: ""},
			"missing required configuration: DISSLO_RULE_GROUP_RESOURCE_GROUP_ID",
		},
		"no location": {
			map[string]string{envLocation: ""},
			"missing required configuration: DISSLO_LOCATION",
		},
		"a placeholder that nothing filled in": {
			map[string]string{envClusterName: "${DISSLO_CLUSTER_NAME}"},
			`invalid DISSLO_CLUSTER_NAME "${DISSLO_CLUSTER_NAME}"` + signs,
		},
		"an environment with a quote": {
			map[string]string{envEnvironment: `te"st`},
			`invalid DISSLO_ENV "te\"st"` + signs,
		},
		"an environment with a space": {
			map[string]string{envEnvironment: "test 1"},
			`invalid DISSLO_ENV "test 1"` + signs,
		},
		"a cluster name that ends with a dash": {
			map[string]string{envClusterName: "cluster-"},
			`invalid DISSLO_CLUSTER_NAME "cluster-"` + signs,
		},
		"a cluster name of 64 characters": {
			map[string]string{envClusterName: longName},
			`invalid DISSLO_CLUSTER_NAME "` + longName + `"` + signs,
		},
		"the ID of a resource group as the workspace": {
			map[string]string{envWorkspaceID: testResourceGroupID},
			`invalid DISSLO_WORKSPACE_RESOURCE_ID "` + testResourceGroupID + `"` + workspaceID,
		},
		"a placeholder in the workspace": {
			map[string]string{envWorkspaceID: "${DISSLO_WORKSPACE_RESOURCE_ID}"},
			`invalid DISSLO_WORKSPACE_RESOURCE_ID "${DISSLO_WORKSPACE_RESOURCE_ID}"` + workspaceID,
		},
		"the ID of a workspace as the resource group": {
			map[string]string{envResourceGroupID: testWorkspaceID},
			`invalid DISSLO_RULE_GROUP_RESOURCE_GROUP_ID "` + testWorkspaceID + `"` + resourceGroupID,
		},
		"the name of a resource group": {
			map[string]string{envResourceGroupID: "rg-one"},
			`invalid DISSLO_RULE_GROUP_RESOURCE_GROUP_ID "rg-one"` + resourceGroupID,
		},
		"a placeholder in a resource group ID": {
			map[string]string{envResourceGroupID: "/subscriptions/${SUBSCRIPTION}/resourceGroups/rg-one"},
			`invalid DISSLO_RULE_GROUP_RESOURCE_GROUP_ID "/subscriptions/${SUBSCRIPTION}/resourceGroups/rg-one"` + resourceGroupID,
		},
		"a subscription ID of only hyphens in a resource group ID": {
			map[string]string{envResourceGroupID: "/subscriptions/" + strings.Repeat("-", 36) + "/resourceGroups/rg-one"},
			`invalid DISSLO_RULE_GROUP_RESOURCE_GROUP_ID "/subscriptions/` + strings.Repeat("-", 36) + `/resourceGroups/rg-one"` + resourceGroupID,
		},
		"a subscription ID with wrong groups in the workspace": {
			map[string]string{envWorkspaceID: strings.Replace(testWorkspaceID, "00000000-0000-", "000000000000--", 1)},
			`invalid DISSLO_WORKSPACE_RESOURCE_ID "` + strings.Replace(testWorkspaceID, "00000000-0000-", "000000000000--", 1) + `"` + workspaceID,
		},
		"the display name of a region": {
			map[string]string{envLocation: "Norway East"},
			`invalid DISSLO_LOCATION "Norway East"` + location,
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			cfg, err := Load(getenv(tt.overrides))
			if err == nil || err.Error() != tt.want {
				t.Fatalf("got error %v, want %q", err, tt.want)
			}
			if cfg != nil {
				t.Fatalf("got a configuration for an invalid environment: %+v", *cfg)
			}
		})
	}
}
