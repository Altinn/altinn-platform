package rulegroup

import (
	"maps"
	"strings"
	"testing"

	alertsv1 "github.com/Azure/azure-service-operator/v2/api/alertsmanagement/v1api20230301"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"

	slov1alpha1 "github.com/Altinn/altinn-platform/services/dis-slo-operator/api/v1alpha1"
	"github.com/Altinn/altinn-platform/services/dis-slo-operator/internal/config"
	"github.com/Altinn/altinn-platform/services/dis-slo-operator/internal/slo"
)

const (
	reconcilePolicy = "serviceoperator.azure.com/reconcile-policy"

	testResourceGroupID = "/subscriptions/00000000-0000-0000-0000-000000000000/resourceGroups/rg-one"
	testWorkspaceID     = testResourceGroupID + "/providers/Microsoft.Monitor/accounts/workspace-one"
)

var testConfig = config.OperatorConfig{
	ClusterName:     "cluster-a",
	Environment:     "test",
	WorkspaceID:     testWorkspaceID,
	ResourceGroupID: testResourceGroupID,
	Location:        "norwayeast",
}

func newSLO(namespace, name string) *slov1alpha1.ServiceLevelObjective {
	return &slov1alpha1.ServiceLevelObjective{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace},
		Spec: slov1alpha1.ServiceLevelObjectiveSpec{
			Service:   "app-one",
			Objective: "99.9",
			SLI: slov1alpha1.SLISpec{Events: &slov1alpha1.EventsSLISpec{
				ErrorQuery: "sum(rate(requests_total{app=\"app-one\",\n  code=~\"5..\"}[{{.window}}])) # errors",
				TotalQuery: `sum(rate(requests_total{app="app-one"}[{{.window}}]))`,
			}},
		},
	}
}

func build(t *testing.T, objective *slov1alpha1.ServiceLevelObjective) (fast, slow *alertsv1.PrometheusRuleGroup) {
	t.Helper()

	groups, err := slo.RuleGroups(objective, testConfig.ClusterName, testConfig.Environment)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(groups) != 2 {
		t.Fatalf("got %d rule groups, want 2", len(groups))
	}

	return Build(objective, groups[0], testConfig), Build(objective, groups[1], testConfig)
}

func TestBuild(t *testing.T) {
	t.Parallel()

	fast, slow := build(t, newSLO("product-team-a", "app-one-availability"))

	tests := map[string]struct {
		got                       *alertsv1.PrometheusRuleGroup
		name, azureName, interval string
		rules                     int
	}{
		"fast": {fast, "app-one-availability-fast", "cluster-a_product-team-a_app-one-availability_fast", "PT1M", 16},
		"slow": {slow, "app-one-availability-slow", "cluster-a_product-team-a_app-one-availability_slow", "PT5M", 4},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			spec := tt.got.Spec
			for field, values := range map[string][2]string{
				"name":        {tt.got.Name, tt.name},
				"namespace":   {tt.got.Namespace, "product-team-a"},
				"azureName":   {spec.AzureName, tt.azureName},
				"clusterName": {ptr.Deref(spec.ClusterName, ""), "cluster-a"},
				"interval":    {ptr.Deref(spec.Interval, ""), tt.interval},
				"location":    {ptr.Deref(spec.Location, ""), "norwayeast"},
				"owner":       {spec.Owner.ARMID, testResourceGroupID},
			} {
				if values[0] != values[1] {
					t.Errorf("got %s %q, want %q", field, values[0], values[1])
				}
			}
			if len(spec.ScopesReferences) != 1 || spec.ScopesReferences[0].ARMID != testWorkspaceID {
				t.Errorf("got scopes %v, want only %s", spec.ScopesReferences, testWorkspaceID)
			}
			if len(spec.Rules) != tt.rules {
				t.Errorf("got %d rules, want %d", len(spec.Rules), tt.rules)
			}
			if len(tt.got.OwnerReferences) != 0 || len(tt.got.Labels) != 0 || len(spec.Tags) != 0 {
				t.Errorf("got owner references %v, labels %v and tags %v, want none", tt.got.OwnerReferences, tt.got.Labels, spec.Tags)
			}
		})
	}
}

// TestBuildKeepsEveryRule compares each rule with the output of the generator,
// so a line break in a query stays as it is.
func TestBuildKeepsEveryRule(t *testing.T) {
	t.Parallel()

	objective := newSLO("product-team-a", "app-one-availability")
	groups, err := slo.RuleGroups(objective, testConfig.ClusterName, testConfig.Environment)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(groups[0].Rules[0].Expression, "\n  code") {
		t.Fatalf("the first rule has no line break in its query: %q", groups[0].Rules[0].Expression)
	}

	for _, group := range groups {
		rules := Build(objective, group, testConfig).Spec.Rules
		if len(rules) != len(group.Rules) {
			t.Fatalf("got %d rules in group %s, want %d", len(rules), group.Key, len(group.Rules))
		}
		for i, want := range group.Rules {
			got := rules[i]
			if ptr.Deref(got.Record, "") != want.Record || ptr.Deref(got.Expression, "") != want.Expression || !maps.Equal(got.Labels, want.Labels) {
				t.Errorf("got rule %d of group %s %+v, want %+v", i, group.Key, got, want)
			}
			if got.Alert != nil {
				t.Errorf("rule %d of group %s is an alert rule", i, group.Key)
			}
		}
	}
}

func TestBuildReconcilePolicy(t *testing.T) {
	t.Parallel()

	detach := map[string]string{reconcilePolicy: "detach-on-delete"}
	manage := map[string]string{reconcilePolicy: "manage"}
	tests := map[string]struct {
		policy slov1alpha1.DeletionPolicy
		want   map[string]string
	}{
		"Retain":     {slov1alpha1.DeletionPolicyRetain, detach},
		"Delete":     {slov1alpha1.DeletionPolicyDelete, manage},
		"not set":    {"", detach},
		"other text": {"Orphan", detach},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			objective := newSLO("product-team-a", "app-one-availability")
			objective.Spec.DeletionPolicy = tt.policy
			fast, slow := build(t, objective)
			for _, got := range []*alertsv1.PrometheusRuleGroup{fast, slow} {
				if !maps.Equal(got.Annotations, tt.want) {
					t.Errorf("got annotations %v on %s, want %v", got.Annotations, got.Name, tt.want)
				}
			}
		})
	}
}

func TestAzureNamesAreUnique(t *testing.T) {
	t.Parallel()

	seen := map[string]string{}
	for _, key := range [][2]string{
		{"product-a", "b-c"}, {"product-a-b", "c"}, {"product-a", "b.c"}, {"product-a", "b-c-fast"}, {"product-b", "b-c"},
	} {
		fast, slow := build(t, newSLO(key[0], key[1]))
		for _, group := range []*alertsv1.PrometheusRuleGroup{fast, slow} {
			owner := key[0] + "/" + group.Name
			if other, ok := seen[group.Spec.AzureName]; ok {
				t.Errorf("%s and %s have the same Azure name %q", owner, other, group.Spec.AzureName)
			}
			seen[group.Spec.AzureName] = owner
		}
	}
}

// TestAzureNameLimit uses the longest cluster name, namespace and SLO name
// that the operator accepts.
func TestAzureNameLimit(t *testing.T) {
	t.Parallel()

	long := strings.Repeat("a", 63)
	name := azureName(long, long, long, slo.GroupSlow)
	if len(name) != 196 {
		t.Errorf("got an Azure name of %d characters, want 196 (the limit is 260)", len(name))
	}
	// These are the characters that the Microsoft documentation of resource
	// names and the ASO CRD do not permit.
	name = azureName("Cluster_a.b-1", "product-a", "b.c", slo.GroupFast)
	if strings.ContainsAny(name, "<>*%{}&:\\?+/#|@ ") {
		t.Errorf("the Azure name %q has a sign that Azure does not permit", name)
	}
}
