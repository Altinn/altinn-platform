package config

import (
	"fmt"
	"regexp"
	"strings"
)

const (
	envClusterName     = "DISSLO_CLUSTER_NAME"
	envEnvironment     = "DISSLO_ENV"
	envWorkspaceID     = "DISSLO_WORKSPACE_RESOURCE_ID"
	envResourceGroupID = "DISSLO_RULE_GROUP_RESOURCE_GROUP_ID"
	envLocation        = "DISSLO_LOCATION"

	labelValueHint = "use letters, digits, '.', '_' and '-', start and end with a letter or a digit, and use at most 63 characters"

	// subscriptionID is the pattern of an Azure subscription ID.
	subscriptionID = `[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}`
)

// Each pattern rejects a placeholder that nothing replaced, for example
// "${DISSLO_ENV}".
var (
	// labelValuePattern has the length limit of an AKS cluster name. The
	// names of the rule groups in Azure need this limit.
	labelValuePattern      = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9._-]{0,61}[A-Za-z0-9])?$`)
	resourceGroupIDPattern = regexp.MustCompile(`(?i)^/subscriptions/` + subscriptionID + `/resourceGroups/[-\w.()]+$`)
	workspaceIDPattern     = regexp.MustCompile(`(?i)^/subscriptions/` + subscriptionID + `/resourceGroups/[-\w.()]+/providers/Microsoft\.Monitor/accounts/[-\w]+$`)
	locationPattern        = regexp.MustCompile(`^[a-z0-9]+$`)
)

// OperatorConfig is runtime configuration for the SLO operator.
type OperatorConfig struct {
	// ClusterName is the value of the cluster label on each recorded series
	// and the clusterName of each rule group.
	ClusterName string
	// Environment is the value of the env label on each recorded series.
	Environment string
	// WorkspaceID is the ARM ID of the Azure Monitor workspace that the
	// rules read from and write to.
	WorkspaceID string
	// ResourceGroupID is the ARM ID of the resource group that contains the
	// rule groups.
	ResourceGroupID string
	// Location is the Azure region of the rule groups.
	Location string
}

// Load reads the DISSLO_* environment variables with getenv and validates
// them. main passes os.Getenv.
func Load(getenv func(string) string) (*OperatorConfig, error) {
	cfg := &OperatorConfig{}
	required := []struct {
		name    string
		value   *string
		pattern *regexp.Regexp
		hint    string
	}{
		{envClusterName, &cfg.ClusterName, labelValuePattern, labelValueHint},
		{envEnvironment, &cfg.Environment, labelValuePattern, labelValueHint},
		{envWorkspaceID, &cfg.WorkspaceID, workspaceIDPattern, "use the ARM ID of a Microsoft.Monitor/accounts resource"},
		{envResourceGroupID, &cfg.ResourceGroupID, resourceGroupIDPattern, "use the ARM ID of a resource group"},
		{envLocation, &cfg.Location, locationPattern, "use the name of an Azure region, for example norwayeast"},
	}

	var missing []string
	for _, variable := range required {
		if *variable.value = strings.TrimSpace(getenv(variable.name)); *variable.value == "" {
			missing = append(missing, variable.name)
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("missing required configuration: %s", strings.Join(missing, ", "))
	}
	for _, variable := range required {
		if !variable.pattern.MatchString(*variable.value) {
			return nil, fmt.Errorf("invalid %s %q: %s", variable.name, *variable.value, variable.hint)
		}
	}

	return cfg, nil
}
