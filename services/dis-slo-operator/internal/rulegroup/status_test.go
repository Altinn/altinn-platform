package rulegroup

import (
	"testing"

	alertsv1 "github.com/Azure/azure-service-operator/v2/api/alertsmanagement/v1api20230301"
	"github.com/Azure/azure-service-operator/v2/pkg/genruntime/conditions"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const testGeneration = 3

func ready(status metav1.ConditionStatus, severity conditions.ConditionSeverity, reason, message string) *conditions.Condition {
	return &conditions.Condition{
		Type: conditions.ConditionTypeReady, Status: status, Severity: severity,
		ObservedGeneration: testGeneration, Reason: reason, Message: message,
	}
}

func withCondition(name string, condition *conditions.Condition) *alertsv1.PrometheusRuleGroup {
	ruleGroup := &alertsv1.PrometheusRuleGroup{ObjectMeta: metav1.ObjectMeta{Name: name, Generation: testGeneration}}
	if condition != nil {
		ruleGroup.Status.Conditions = []conditions.Condition{*condition}
	}

	return ruleGroup
}

func TestRulesReady(t *testing.T) {
	t.Parallel()

	succeeded := ready(metav1.ConditionTrue, conditions.ConditionSeverityNone, "Succeeded", "")
	old := *succeeded
	old.ObservedGeneration = testGeneration - 1
	oldFailure := *ready(metav1.ConditionFalse, conditions.ConditionSeverityError, "BadRequest", "old query")
	oldFailure.ObservedGeneration = testGeneration - 1
	badRequest := ready(metav1.ConditionFalse, conditions.ConditionSeverityError, "BadRequest", "the query is not valid")

	tests := map[string]struct {
		fast, slow *conditions.Condition
		status     metav1.ConditionStatus
		reason     string
		message    string
	}{
		"both ready": {succeeded, succeeded,
			metav1.ConditionTrue, "RuleGroupsReady", "Azure has the rule groups of the SLO"},
		"no condition yet": {nil, nil,
			metav1.ConditionUnknown, "RuleGroupsReconciling", "Azure Service Operator works on a-fast, a-slow"},
		"one ready, one with no condition": {succeeded, nil,
			metav1.ConditionUnknown, "RuleGroupsReconciling", "Azure Service Operator works on a-slow"},
		"ASO reconciles": {ready(metav1.ConditionFalse, conditions.ConditionSeverityInfo, "Reconciling", "in progress"), succeeded,
			metav1.ConditionUnknown, "RuleGroupsReconciling", "Azure Service Operator works on a-fast"},
		"an Unknown condition": {succeeded, ready(metav1.ConditionUnknown, conditions.ConditionSeverityNone, "Unknown", ""),
			metav1.ConditionUnknown, "RuleGroupsReconciling", "Azure Service Operator works on a-slow"},
		"ready for an older generation": {&old, succeeded,
			metav1.ConditionUnknown, "RuleGroupsReconciling", "Azure Service Operator works on a-fast"},
		"failed for an older generation": {succeeded, &oldFailure,
			metav1.ConditionUnknown, "RuleGroupsReconciling", "Azure Service Operator works on a-slow"},
		"Azure does not accept one": {badRequest, succeeded,
			metav1.ConditionFalse, "RuleGroupFailed", "a-fast: BadRequest: the query is not valid"},
		"an error is more important than work": {nil, badRequest,
			metav1.ConditionFalse, "RuleGroupFailed", "a-slow: BadRequest: the query is not valid"},
		"a warning is an error too": {ready(metav1.ConditionFalse, conditions.ConditionSeverityWarning, "Some.Code 1", "try later"), succeeded,
			metav1.ConditionFalse, "RuleGroupFailed", "a-fast: Some.Code 1: try later"},
		"both failed": {badRequest, ready(metav1.ConditionFalse, conditions.ConditionSeverityError, "AuthorizationFailed", "no access"),
			metav1.ConditionFalse, "RuleGroupFailed", "a-fast: BadRequest: the query is not valid; a-slow: AuthorizationFailed: no access"},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got := RulesReady([]*alertsv1.PrometheusRuleGroup{withCondition("a-fast", tt.fast), withCondition("a-slow", tt.slow)})
			want := metav1.Condition{Type: "RulesReady", Status: tt.status, Reason: tt.reason, Message: tt.message}
			if got != want {
				t.Errorf("got %+v, want %+v", got, want)
			}
		})
	}
}
