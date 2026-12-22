package config

import (
	"fmt"
	"regexp"
	"strings"
)

const (
	envClusterName = "DISSLO_CLUSTER_NAME"
	envEnvironment = "DISSLO_ENV"
)

// labelValuePattern rejects a placeholder that nothing filled in, for example
// "${DISSLO_ENV}". Both values are labels on every recorded series.
var labelValuePattern = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9._-]*[A-Za-z0-9])?$`)

// OperatorConfig is runtime configuration for the SLO operator.
type OperatorConfig struct {
	// ClusterName is the value of the cluster label on each recorded series.
	ClusterName string
	// Environment is the value of the env label on each recorded series.
	Environment string
}

// Load reads the DISSLO_* environment variables with getenv and validates
// them. main passes os.Getenv.
func Load(getenv func(string) string) (*OperatorConfig, error) {
	cfg := &OperatorConfig{
		ClusterName: strings.TrimSpace(getenv(envClusterName)),
		Environment: strings.TrimSpace(getenv(envEnvironment)),
	}

	var missing []string
	required := [][2]string{{envClusterName, cfg.ClusterName}, {envEnvironment, cfg.Environment}}
	for _, variable := range required {
		if variable[1] == "" {
			missing = append(missing, variable[0])
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("missing required configuration: %s", strings.Join(missing, ", "))
	}
	for _, variable := range required {
		if !labelValuePattern.MatchString(variable[1]) {
			return nil, fmt.Errorf("invalid %s %q: use letters, digits, '.', '_' and '-', and start and end with a letter or a digit",
				variable[0], variable[1])
		}
	}

	return cfg, nil
}
