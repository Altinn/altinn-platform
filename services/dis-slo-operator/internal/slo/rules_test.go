package slo

import (
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/yaml"
	"k8s.io/utils/ptr"

	slov1alpha1 "github.com/Altinn/altinn-platform/services/dis-slo-operator/api/v1alpha1"
)

const (
	testCluster     = "cluster-a"
	testEnvironment = "test"

	// $L in an expected expression is the selector of the sample SLO.
	sampleSelector = `{cluster="cluster-a",env="test",namespace="product-team-a",team="team-a",service="app-one",slo="app-one-availability"}`
	sampleErrors   = `sum(rate(http_requests_total{namespace="product-team-a", app="app-one", code=~"5.."}[5m]))`
	sampleTotal    = `sum(rate(http_requests_total{namespace="product-team-a", app="app-one"}[5m]))`
)

var (
	sampleLabels = map[string]string{
		"cluster": "cluster-a", "env": "test", "namespace": "product-team-a",
		"team": "team-a", "service": "app-one", "slo": "app-one-availability",
	}

	sampleFast = [][2]string{
		{"dis_slo:errors:rate5m", "sum(" + sampleErrors + "\n) or sum(" + sampleTotal + "\n) * 0"},
		{"dis_slo:total:rate5m", "sum(" + sampleTotal + "\n)"},
		{"dis_slo:sli_error:ratio_rate5m", "dis_slo:errors:rate5m$L / (dis_slo:total:rate5m$L > 0)"},
		{"dis_slo:sli_error:ratio_rate30m", "sum_over_time(dis_slo:errors:rate5m$L[30m]) / (sum_over_time(dis_slo:total:rate5m$L[30m]) > 0)"},
		{"dis_slo:sli_error:ratio_rate1h", "sum_over_time(dis_slo:errors:rate5m$L[1h]) / (sum_over_time(dis_slo:total:rate5m$L[1h]) > 0)"},
		{"dis_slo:sli_error:ratio_rate2h", "sum_over_time(dis_slo:errors:rate5m$L[2h]) / (sum_over_time(dis_slo:total:rate5m$L[2h]) > 0)"},
		{"dis_slo:sli_error:ratio_rate6h", "sum_over_time(dis_slo:errors:rate5m$L[6h]) / (sum_over_time(dis_slo:total:rate5m$L[6h]) > 0)"},
		{"dis_slo:sli_error:ratio_rate1d", "sum_over_time(dis_slo:errors:rate5m$L[1d]) / (sum_over_time(dis_slo:total:rate5m$L[1d]) > 0)"},
		{"dis_slo:sli_error:ratio_rate3d", "sum_over_time(dis_slo:errors:rate5m$L[3d]) / (sum_over_time(dis_slo:total:rate5m$L[3d]) > 0)"},
		{"dis_slo:objective:ratio", "vector(0.999)"},
		{"dis_slo:error_budget:ratio", "vector(0.001)"},
		{"dis_slo:period:days", "vector(30)"},
		{"dis_slo:min_failures:count", "vector(10)"},
		{"dis_slo:low_traffic_damping:enabled", "vector(1)"},
		{"dis_slo:alerting:enabled", "vector(1)"},
		{"dis_slo:current_burn_rate:ratio", "dis_slo:sli_error:ratio_rate5m$L / 0.001"},
	}

	sampleSlow = [][2]string{
		{"dis_slo:sli_error:ratio_rate30d", "sum_over_time(dis_slo:errors:rate5m$L[30d]) / (sum_over_time(dis_slo:total:rate5m$L[30d]) > 0)"},
		{"dis_slo:total:rate30d", "avg_over_time(dis_slo:total:rate5m$L[30d])"},
		{"dis_slo:period_burn_rate:ratio", "last_over_time(dis_slo:sli_error:ratio_rate30d$L[10m]) / 0.001"},
		{"dis_slo:error_budget_remaining:ratio", "1 - last_over_time(dis_slo:sli_error:ratio_rate30d$L[10m]) / 0.001"},
	}

	seriesPattern   = regexp.MustCompile(`dis_slo:[a-z0-9_:]+`)
	selectorPattern = regexp.MustCompile(`dis_slo:[a-z0-9_:]+\{([^}]*)\}`)
	matcherPattern  = regexp.MustCompile(`([a-z]+)=("(?:[^"\\]|\\.)*")`)
)

func newSLO(mutate func(*slov1alpha1.ServiceLevelObjective)) *slov1alpha1.ServiceLevelObjective {
	slo := &slov1alpha1.ServiceLevelObjective{
		ObjectMeta: metav1.ObjectMeta{Name: "app-one-availability", Namespace: "product-team-a"},
		Spec: slov1alpha1.ServiceLevelObjectiveSpec{
			Service:   "app-one",
			Objective: "99.9",
			SLI: slov1alpha1.SLISpec{Events: &slov1alpha1.EventsSLISpec{
				ErrorQuery: `sum(rate(requests_total{app="app-one", code=~"5.."}[{{.window}}]))`,
				TotalQuery: `sum(rate(requests_total{app="app-one"}[{{.window}}]))`,
			}},
		},
	}
	if mutate != nil {
		mutate(slo)
	}
	return slo
}

func mustRuleGroups(t *testing.T, slo *slov1alpha1.ServiceLevelObjective) []Group {
	t.Helper()
	groups, err := RuleGroups(slo, testCluster, testEnvironment)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	return groups
}

// expressions returns the expression of each rule by series name.
func expressions(groups []Group) map[string]string {
	byRecord := map[string]string{}
	for _, group := range groups {
		for _, rule := range group.Rules {
			byRecord[rule.Record] = rule.Expression
		}
	}
	return byRecord
}

// selectors returns the label matchers of each selector of a recorded series
// in expression.
func selectors(t *testing.T, expression string) []map[string]string {
	t.Helper()
	matches := selectorPattern.FindAllStringSubmatch(expression, -1)
	found := make([]map[string]string, 0, len(matches))
	for _, selector := range matches {
		matchers := map[string]string{}
		for _, matcher := range matcherPattern.FindAllStringSubmatch(selector[1], -1) {
			value, err := strconv.Unquote(matcher[2])
			if err != nil {
				t.Fatalf("cannot read the matcher %s: %v", matcher[0], err)
			}
			matchers[matcher[1]] = value
		}
		found = append(found, matchers)
	}
	return found
}

// selects reports if a selector with matchers returns a series with labels.
func selects(matchers, labels map[string]string) bool {
	for name, value := range matchers {
		if labels[name] != value {
			return false
		}
	}
	return true
}

func TestRuleGroupsOfTheSample(t *testing.T) {
	t.Parallel()

	data, err := os.ReadFile(filepath.Join("..", "..", "config", "samples", "slo_v1alpha1_servicelevelobjective.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	sample := &slov1alpha1.ServiceLevelObjective{}
	if err := yaml.UnmarshalStrict(data, sample); err != nil {
		t.Fatal(err)
	}

	groups := mustRuleGroups(t, sample)
	want := []struct {
		key      string
		interval time.Duration
		rules    [][2]string
	}{
		{GroupFast, time.Minute, sampleFast},
		{GroupSlow, 5 * time.Minute, sampleSlow},
	}
	if len(groups) != len(want) {
		t.Fatalf("got %d groups, want %d", len(groups), len(want))
	}
	for i, group := range groups {
		if group.Key != want[i].key || group.Interval != want[i].interval {
			t.Errorf("group %d: got %s with interval %s, want %s with interval %s",
				i, group.Key, group.Interval, want[i].key, want[i].interval)
		}
		if len(group.Rules) != len(want[i].rules) {
			t.Fatalf("group %s: got %d rules, want %d", group.Key, len(group.Rules), len(want[i].rules))
		}
		for j, rule := range group.Rules {
			wantExpression := strings.ReplaceAll(want[i].rules[j][1], "$L", sampleSelector)
			if rule.Record != want[i].rules[j][0] || rule.Expression != wantExpression {
				t.Errorf("group %s rule %d:\n got %s = %s\nwant %s = %s",
					group.Key, j, rule.Record, rule.Expression, want[i].rules[j][0], wantExpression)
			}
			if !maps.Equal(rule.Labels, sampleLabels) {
				t.Errorf("rule %s: got labels %v, want %v", rule.Record, rule.Labels, sampleLabels)
			}
		}
	}
}

func TestRuleGroupsRejectsAnInvalidSpec(t *testing.T) {
	t.Parallel()

	objective := func(value string) func(*slov1alpha1.ServiceLevelObjective) {
		return func(slo *slov1alpha1.ServiceLevelObjective) { slo.Spec.Objective = value }
	}
	objectiveMessage := func(value string) string {
		return "objective " + strconv.Quote(value) + " must be a number greater than 0 and less than 100, for example 99.9"
	}

	tests := map[string]struct {
		mutate func(*slov1alpha1.ServiceLevelObjective)
		want   string
	}{
		"the raw SLI form": {
			mutate: func(slo *slov1alpha1.ServiceLevelObjective) {
				slo.Spec.SLI = slov1alpha1.SLISpec{Raw: &slov1alpha1.RawSLISpec{ErrorRatioQuery: "vector(0)"}}
			},
			want: "sli.raw is not supported yet: use sli.events",
		},
		"no SLI form": {
			mutate: func(slo *slov1alpha1.ServiceLevelObjective) { slo.Spec.SLI = slov1alpha1.SLISpec{} },
			want:   "sli.raw is not supported yet: use sli.events",
		},
		"an errorQuery of only white space": {
			mutate: func(slo *slov1alpha1.ServiceLevelObjective) { slo.Spec.SLI.Events.ErrorQuery = " \t\n" },
			want:   "sli.events.errorQuery must not be empty",
		},
		"a totalQuery of only white space": {
			mutate: func(slo *slov1alpha1.ServiceLevelObjective) { slo.Spec.SLI.Events.TotalQuery = "\n\n" },
			want:   "sli.events.totalQuery must not be empty",
		},
		"a period other than 30d": {
			mutate: func(slo *slov1alpha1.ServiceLevelObjective) { slo.Spec.Period = "7d" },
			want:   `period "7d" is not supported: use 30d`,
		},
		"an objective of 0":                 {mutate: objective("0"), want: objectiveMessage("0")},
		"an objective of 0.000":             {mutate: objective("0.000"), want: objectiveMessage("0.000")},
		"an objective of 100":               {mutate: objective("100"), want: objectiveMessage("100")},
		"an objective below 0":              {mutate: objective("-1"), want: objectiveMessage("-1")},
		"an objective with a comma":         {mutate: objective("99,9"), want: objectiveMessage("99,9")},
		"an objective with an exponent":     {mutate: objective("1e1"), want: objectiveMessage("1e1")},
		"an objective with a space":         {mutate: objective(" 99.9"), want: objectiveMessage(" 99.9")},
		"an objective with no fraction":     {mutate: objective("99."), want: objectiveMessage("99.")},
		"an objective that is not a number": {mutate: objective("high"), want: objectiveMessage("high")},
		"an empty objective":                {mutate: objective(""), want: objectiveMessage("")},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			groups, err := RuleGroups(newSLO(tt.mutate), testCluster, testEnvironment)
			if err == nil || err.Error() != tt.want {
				t.Fatalf("got error %v, want %q", err, tt.want)
			}
			if groups != nil {
				t.Fatalf("got %d groups for an invalid spec", len(groups))
			}
		})
	}
}

func TestObjectiveAndBudgetAreExactDecimals(t *testing.T) {
	t.Parallel()

	tests := map[string]struct{ objective, budget string }{
		"99.9":                      {"0.999", "0.001"},
		"99.90":                     {"0.999", "0.001"},
		"99.95":                     {"0.9995", "0.0005"},
		"99.999":                    {"0.99999", "0.00001"},
		"99":                        {"0.99", "0.01"},
		"90":                        {"0.9", "0.1"},
		"50":                        {"0.5", "0.5"},
		"5":                         {"0.05", "0.95"},
		"09.5":                      {"0.095", "0.905"},
		"0.001":                     {"0.00001", "0.99999"},
		"99.9999999999999999999999": {"0.999999999999999999999999", "0.000000000000000000000001"},
	}

	for objective, want := range tests {
		t.Run(objective, func(t *testing.T) {
			t.Parallel()

			got := expressions(mustRuleGroups(t, newSLO(func(slo *slov1alpha1.ServiceLevelObjective) {
				slo.Spec.Objective = objective
			})))
			if got["dis_slo:objective:ratio"] != "vector("+want.objective+")" {
				t.Errorf("got objective %s, want vector(%s)", got["dis_slo:objective:ratio"], want.objective)
			}
			if got["dis_slo:error_budget:ratio"] != "vector("+want.budget+")" {
				t.Errorf("got budget %s, want vector(%s)", got["dis_slo:error_budget:ratio"], want.budget)
			}
			for _, series := range []string{"current_burn_rate", "period_burn_rate", "error_budget_remaining"} {
				if expression := got["dis_slo:"+series+":ratio"]; !strings.HasSuffix(expression, " / "+want.budget) {
					t.Errorf("%s does not divide by the budget %s: %s", series, want.budget, expression)
				}
			}
		})
	}
}

func TestAlertingDefaults(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		alerting                      *slov1alpha1.AlertingSpec
		enabled, minFailures, damping string
	}{
		"no alerting block":    {nil, "0", "10", "1"},
		"empty alerting block": {&slov1alpha1.AlertingSpec{}, "0", "10", "1"},
		"alerts on":            {&slov1alpha1.AlertingSpec{Enabled: true}, "1", "10", "1"},
		"a guard of zero":      {&slov1alpha1.AlertingSpec{MinFailures: ptr.To[int32](0)}, "0", "0", "1"},
		"every field": {
			&slov1alpha1.AlertingSpec{Enabled: true, MinFailures: ptr.To[int32](25), LowTrafficDamping: ptr.To(false)},
			"1", "25", "0",
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got := expressions(mustRuleGroups(t, newSLO(func(slo *slov1alpha1.ServiceLevelObjective) {
				slo.Spec.Alerting = tt.alerting
			})))
			want := map[string]string{
				"dis_slo:objective:ratio":             "vector(0.999)",
				"dis_slo:error_budget:ratio":          "vector(0.001)",
				"dis_slo:period:days":                 "vector(30)",
				"dis_slo:min_failures:count":          "vector(" + tt.minFailures + ")",
				"dis_slo:low_traffic_damping:enabled": "vector(" + tt.damping + ")",
				"dis_slo:alerting:enabled":            "vector(" + tt.enabled + ")",
			}
			for series, expression := range want {
				if got[series] != expression {
					t.Errorf("%s: got %q, want %q", series, got[series], expression)
				}
			}
			if len(got) != 20 {
				t.Errorf("got %d rules, want 20", len(got))
			}
		})
	}

	if DefaultMinFailures != 10 || !DefaultLowTrafficDamping {
		t.Errorf("the defaults changed: minFailures %d, lowTrafficDamping %t", DefaultMinFailures, DefaultLowTrafficDamping)
	}
}

func TestQueryPlaceholder(t *testing.T) {
	t.Parallel()

	tests := map[string]struct{ query, want string }{
		"one placeholder":            {"sum(rate(a_total[{{.window}}]))", "sum(rate(a_total[5m]))"},
		"two placeholders":           {"sum(rate(a_total[{{.window}}])) + sum(rate(b_total[{{.window}}]))", "sum(rate(a_total[5m])) + sum(rate(b_total[5m]))"},
		"no placeholder":             {"sum(rate(a_total[10m]))", "sum(rate(a_total[10m]))"},
		"white space around":         {"\n  sum(rate(a_total[{{.window}}]))\n", "sum(rate(a_total[5m]))"},
		"other template text":        {`a_total{path="{{ .window }}{{ printf 1 }}"}`, `a_total{path="{{ .window }}{{ printf 1 }}"}`},
		"a format verb":              {`a_total{path="%s%d%!"}`, `a_total{path="%s%d%!"}`},
		"a comment on the last line": {"sum(rate(a_total[{{.window}}])) # all", "sum(rate(a_total[5m])) # all"},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got := expressions(mustRuleGroups(t, newSLO(func(slo *slov1alpha1.ServiceLevelObjective) {
				slo.Spec.SLI.Events.ErrorQuery = tt.query
				slo.Spec.SLI.Events.TotalQuery = tt.query
			})))
			if want := "sum(" + tt.want + "\n)"; got["dis_slo:total:rate5m"] != want {
				t.Errorf("total: got %q, want %q", got["dis_slo:total:rate5m"], want)
			}
			if want := "sum(" + tt.want + "\n) or sum(" + tt.want + "\n) * 0"; got["dis_slo:errors:rate5m"] != want {
				t.Errorf("errors: got %q, want %q", got["dis_slo:errors:rate5m"], want)
			}
		})
	}
}

func TestLabels(t *testing.T) {
	t.Parallel()

	t.Run("each rule has the six labels in its own map", func(t *testing.T) {
		t.Parallel()

		groups := mustRuleGroups(t, newSLO(nil))
		want := map[string]string{
			"cluster": testCluster, "env": testEnvironment, "namespace": "product-team-a",
			"team": "team-a", "service": "app-one", "slo": "app-one-availability",
		}
		for _, group := range groups {
			for _, rule := range group.Rules {
				if !maps.Equal(rule.Labels, want) {
					t.Errorf("rule %s: got labels %v, want %v", rule.Record, rule.Labels, want)
				}
			}
		}
		groups[0].Rules[0].Labels["slo"] = "changed"
		if got := groups[0].Rules[1].Labels["slo"]; got != "app-one-availability" {
			t.Errorf("two rules share one label map: got slo %q", got)
		}
	})

	t.Run("the team label comes from the namespace", func(t *testing.T) {
		t.Parallel()

		for namespace, want := range map[string]string{
			"product-team-a":    "team-a",
			"product-product-a": "product-a",
			"platform-a":        "platform-a",
			"team-a":            "team-a",
			"product-":          "product-",
			"my-product-team-a": "my-product-team-a",
		} {
			groups := mustRuleGroups(t, newSLO(func(slo *slov1alpha1.ServiceLevelObjective) { slo.Namespace = namespace }))
			for _, group := range groups {
				for _, rule := range group.Rules {
					if rule.Labels["team"] != want || rule.Labels["namespace"] != namespace {
						t.Errorf("namespace %s, rule %s: got team %q and namespace %q, want team %q",
							namespace, rule.Record, rule.Labels["team"], rule.Labels["namespace"], want)
					}
				}
			}
		}
	})

	t.Run("a selector quotes a label value", func(t *testing.T) {
		t.Parallel()

		groups, err := RuleGroups(newSLO(nil), `a"b\c}`, testEnvironment)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := `dis_slo:total:rate5m{cluster="a\"b\\c}",env="test",`
		if got := expressions(groups)["dis_slo:total:rate30d"]; !strings.Contains(got, want) {
			t.Errorf("got %s, want it to contain %s", got, want)
		}
	})
}

// TestTwoSLOsDoNotMix checks the selectors of two SLOs that differ in one
// label. Every reference to a recorded series must have a selector, and the
// selector must return the series of its own SLO and not the series of the
// other SLO.
func TestTwoSLOsDoNotMix(t *testing.T) {
	t.Parallel()

	type input struct {
		slo                  *slov1alpha1.ServiceLevelObjective
		cluster, environment string
	}
	base := input{newSLO(nil), testCluster, testEnvironment}

	others := map[string]input{
		"another name":        {newSLO(func(slo *slov1alpha1.ServiceLevelObjective) { slo.Name = "app-one-latency" }), testCluster, testEnvironment},
		"a name that extends": {newSLO(func(slo *slov1alpha1.ServiceLevelObjective) { slo.Name = "app-one-availability-2" }), testCluster, testEnvironment},
		"another namespace":   {newSLO(func(slo *slov1alpha1.ServiceLevelObjective) { slo.Namespace = "product-team-b" }), testCluster, testEnvironment},
		"another service":     {newSLO(func(slo *slov1alpha1.ServiceLevelObjective) { slo.Spec.Service = "app-two" }), testCluster, testEnvironment},
		"another cluster":     {newSLO(nil), "cluster-b", testEnvironment},
		"another environment": {newSLO(nil), testCluster, "prod"},
		// The namespaces differ and the team label is the same.
		"a namespace with the same team": {newSLO(func(slo *slov1alpha1.ServiceLevelObjective) { slo.Namespace = "team-a" }), testCluster, testEnvironment},
	}

	// 2 rules read raw data, 6 rules are constants, and the other 12 rules
	// have 20 references to a recorded series in total.
	const wantSelectors = 20

	check := func(t *testing.T, own, other input) {
		t.Helper()
		ownGroups, err := RuleGroups(own.slo, own.cluster, own.environment)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		otherGroups, err := RuleGroups(other.slo, other.cluster, other.environment)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		ownLabels, otherLabels := ownGroups[0].Rules[0].Labels, otherGroups[0].Rules[0].Labels
		if maps.Equal(ownLabels, otherLabels) {
			t.Fatalf("the two SLOs have the same labels: %v", ownLabels)
		}

		count := 0
		for _, group := range ownGroups {
			for _, rule := range group.Rules {
				found := selectors(t, rule.Expression)
				if references := len(seriesPattern.FindAllString(rule.Expression, -1)); references != len(found) {
					t.Errorf("rule %s: %d references to a recorded series, %d selectors: %s",
						rule.Record, references, len(found), rule.Expression)
				}
				for _, matchers := range found {
					count++
					if len(matchers) != 6 {
						t.Errorf("rule %s: a selector has %d matchers, want 6: %v", rule.Record, len(matchers), matchers)
					}
					if !selects(matchers, ownLabels) {
						t.Errorf("rule %s: the selector %v does not return its own series %v", rule.Record, matchers, ownLabels)
					}
					if selects(matchers, otherLabels) {
						t.Errorf("rule %s: the selector %v returns the series of the other SLO %v", rule.Record, matchers, otherLabels)
					}
				}
			}
		}
		if count != wantSelectors {
			t.Errorf("got %d selectors, want %d", count, wantSelectors)
		}
	}

	for name, other := range others {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			check(t, base, other)
			check(t, other, base)
		})
	}
}
