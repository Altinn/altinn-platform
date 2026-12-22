// Package slo turns a ServiceLevelObjective into the recording rules of
// RFC 0022. It has no Kubernetes client and no Azure types.
package slo

import (
	"fmt"
	"maps"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"time"

	"k8s.io/utils/ptr"

	slov1alpha1 "github.com/Altinn/altinn-platform/services/dis-slo-operator/api/v1alpha1"
)

const (
	// ReasonInvalidSpec is the Ready condition reason for a
	// ServiceLevelObjective that RuleGroups rejects.
	ReasonInvalidSpec = "InvalidSpec"

	// GroupFast is the key of the rule group with an interval of 1 minute.
	GroupFast = "fast"
	// GroupSlow is the key of the rule group with an interval of 5 minutes.
	// It holds the rules that depend on a 30-day range.
	GroupSlow = "slow"

	// DefaultMinFailures is the guard of an SLO that does not set
	// alerting.minFailures.
	DefaultMinFailures int32 = 10
	// DefaultLowTrafficDamping is the damping of an SLO that does not set
	// alerting.lowTrafficDamping.
	DefaultLowTrafficDamping = true

	seriesPrefix      = "dis_slo:"
	windowPlaceholder = "{{.window}}"
	baseWindow        = "5m"
	// slowLookback is two intervals of the slow rule group. An instant
	// selector can find no sample of a series with an interval of 5 minutes.
	slowLookback = "10m"

	productNamespacePrefix = "product-"
)

var (
	objectivePattern = regexp.MustCompile(`^([0-9]{1,2})(?:\.([0-9]+))?$`)
	// flag is the value of a constant series that is on or off.
	flag = map[bool]string{false: "0", true: "1"}
)

// Rule is one recording rule.
type Rule struct {
	// Record is the name of the recorded series.
	Record string
	// Expression is the PromQL expression of the rule.
	Expression string
	// Labels are the labels of the recorded series.
	Labels map[string]string
}

// Group is one rule group of an SLO.
type Group struct {
	// Key is GroupFast or GroupSlow.
	Key string
	// Interval is the time between two evaluations of the rules.
	Interval time.Duration
	Rules    []Rule
}

// RuleGroups returns the recording rules of slo: 16 rules in the fast group
// and 4 rules in the slow group. cluster and environment come from the
// configuration of the operator. Each derived rule selects all six labels of
// the SLO, so it reads only the series of its own SLO. Every error sets
// Ready=False with ReasonInvalidSpec on the ServiceLevelObjective.
func RuleGroups(slo *slov1alpha1.ServiceLevelObjective, cluster, environment string) ([]Group, error) {
	spec := slo.Spec
	if spec.SLI.Events == nil {
		return nil, fmt.Errorf("sli.raw is not supported yet: use sli.events")
	}
	errorQuery, err := query("errorQuery", spec.SLI.Events.ErrorQuery)
	if err != nil {
		return nil, err
	}
	totalQuery, err := query("totalQuery", spec.SLI.Events.TotalQuery)
	if err != nil {
		return nil, err
	}
	if spec.Period != "" && spec.Period != slov1alpha1.Period30Days {
		return nil, fmt.Errorf("period %q is not supported: use 30d", spec.Period)
	}
	objective, budget, err := ratios(spec.Objective)
	if err != nil {
		return nil, err
	}
	alerting := ptr.Deref(spec.Alerting, slov1alpha1.AlertingSpec{})

	labels := [][2]string{
		{"cluster", cluster}, {"env", environment}, {"namespace", slo.Namespace},
		{"team", team(slo.Namespace)}, {"service", spec.Service}, {"slo", slo.Name},
	}
	labelSet, matchers := map[string]string{}, make([]string, 0, len(labels))
	for _, label := range labels {
		labelSet[label[0]] = label[1]
		matchers = append(matchers, label[0]+"="+strconv.Quote(label[1]))
	}
	selector := "{" + strings.Join(matchers, ",") + "}"

	rule := func(series, expression string) Rule {
		return Rule{Record: seriesPrefix + series, Expression: expression, Labels: maps.Clone(labelSet)}
	}
	constant := func(series, value string) Rule { return rule(series, "vector("+value+")") }
	own := func(series string) string { return seriesPrefix + series + selector }
	ratio := func(window string) Rule {
		return rule("sli_error:ratio_rate"+window, fmt.Sprintf("sum_over_time(%s[%s]) / (sum_over_time(%s[%s]) > 0)",
			own("errors:rate5m"), window, own("total:rate5m"), window))
	}

	fast := []Rule{
		// sum removes the labels of each query, so the errors, the zero and
		// the total always match. The line break before each ")" ends a
		// comment on the last line of a query.
		rule("errors:rate5m", fmt.Sprintf("sum(%s\n) or sum(%s\n) * 0", errorQuery, totalQuery)),
		rule("total:rate5m", fmt.Sprintf("sum(%s\n)", totalQuery)),
		rule("sli_error:ratio_rate5m", own("errors:rate5m")+" / ("+own("total:rate5m")+" > 0)"),
	}
	for _, window := range []string{"30m", "1h", "2h", "6h", "1d", "3d"} {
		fast = append(fast, ratio(window))
	}
	fast = append(fast,
		constant("objective:ratio", objective),
		constant("error_budget:ratio", budget),
		constant("period:days", "30"),
		constant("min_failures:count", strconv.Itoa(int(ptr.Deref(alerting.MinFailures, DefaultMinFailures)))),
		constant("low_traffic_damping:enabled", flag[ptr.Deref(alerting.LowTrafficDamping, DefaultLowTrafficDamping)]),
		constant("alerting:enabled", flag[alerting.Enabled]),
		rule("current_burn_rate:ratio", own("sli_error:ratio_rate5m")+" / "+budget),
	)

	periodRatio := "last_over_time(" + own("sli_error:ratio_rate30d") + "[" + slowLookback + "])"
	slow := []Rule{
		ratio("30d"),
		rule("total:rate30d", "avg_over_time("+own("total:rate5m")+"[30d])"),
		rule("period_burn_rate:ratio", periodRatio+" / "+budget),
		rule("error_budget_remaining:ratio", "1 - "+periodRatio+" / "+budget),
	}

	return []Group{
		{Key: GroupFast, Interval: time.Minute, Rules: fast},
		{Key: GroupSlow, Interval: 5 * time.Minute, Rules: slow},
	}, nil
}

// query fills in the placeholder with plain text replacement. A query of a
// team never goes through a template engine.
func query(field, text string) (string, error) {
	text = strings.TrimSpace(strings.ReplaceAll(text, windowPlaceholder, baseWindow))
	if text == "" {
		return "", fmt.Errorf("sli.events.%s must not be empty", field)
	}
	return text, nil
}

// team returns the value of the team label. The namespace "product-<name>"
// gives "<name>". Any other namespace gives its full name.
func team(namespace string) string {
	if product, ok := strings.CutPrefix(namespace, productNamespacePrefix); ok && product != "" {
		return product
	}
	return namespace
}

// ratios returns the objective and the budget as decimal text: "99.9" gives
// "0.999" and "0.001". It uses no float arithmetic, because 1 - 0.999 is
// 0.0010000000000000009 in float64, and the alerts multiply by the budget.
func ratios(objective string) (string, string, error) {
	percent, match := new(big.Int), objectivePattern.FindStringSubmatch(objective)
	if match != nil {
		percent.SetString(match[1]+match[2], 10)
	}
	if percent.Sign() == 0 {
		return "", "", fmt.Errorf("objective %q must be a number greater than 0 and less than 100, for example 99.9", objective)
	}
	// The objective as a ratio is percent / 10^scale.
	scale := len(match[2]) + 2
	one := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(scale)), nil)
	return decimal(percent, scale), decimal(one.Sub(one, percent), scale), nil
}

// decimal writes n / 10^scale with no trailing zero, for 0 < n < 10^scale.
func decimal(n *big.Int, scale int) string {
	return strings.TrimRight(fmt.Sprintf("0.%0*d", scale, n), "0")
}
