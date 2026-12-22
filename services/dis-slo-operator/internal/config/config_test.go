package config

import (
	"maps"
	"testing"
)

func getenv(overrides map[string]string) func(string) string {
	env := map[string]string{
		envClusterName: "cluster-a",
		envEnvironment: "test",
	}
	maps.Copy(env, overrides)
	return func(key string) string { return env[key] }
}

func TestLoad(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		overrides map[string]string
		want      OperatorConfig
	}{
		"plain values":          {nil, OperatorConfig{ClusterName: "cluster-a", Environment: "test"}},
		"white space around":    {map[string]string{envClusterName: " cluster-a\n", envEnvironment: "\ttest "}, OperatorConfig{ClusterName: "cluster-a", Environment: "test"}},
		"every allowed sign":    {map[string]string{envClusterName: "Cluster_a.b-1", envEnvironment: "t"}, OperatorConfig{ClusterName: "Cluster_a.b-1", Environment: "t"}},
		"other variables exist": {map[string]string{"DISSLO_OTHER": "x"}, OperatorConfig{ClusterName: "cluster-a", Environment: "test"}},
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

	const signs = ": use letters, digits, '.', '_' and '-', and start and end with a letter or a digit"

	tests := map[string]struct {
		overrides map[string]string
		want      string
	}{
		"nothing set": {
			map[string]string{envClusterName: "", envEnvironment: ""},
			"missing required configuration: DISSLO_CLUSTER_NAME, DISSLO_ENV",
		},
		"only white space": {
			map[string]string{envClusterName: " ", envEnvironment: "\n"},
			"missing required configuration: DISSLO_CLUSTER_NAME, DISSLO_ENV",
		},
		"no cluster name": {
			map[string]string{envClusterName: ""},
			"missing required configuration: DISSLO_CLUSTER_NAME",
		},
		"no environment": {
			map[string]string{envEnvironment: ""},
			"missing required configuration: DISSLO_ENV",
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
