package rulegroup

import (
	"fmt"
	"strings"

	alertsv1 "github.com/Azure/azure-service-operator/v2/api/alertsmanagement/v1api20230301"
	"github.com/Azure/azure-service-operator/v2/pkg/genruntime/conditions"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	slov1alpha1 "github.com/Altinn/altinn-platform/services/dis-slo-operator/api/v1alpha1"
)

// These are the reasons of the RulesReady condition.
const (
	// ReasonReady means that Azure has the current rule groups.
	ReasonReady = "RuleGroupsReady"
	// ReasonReconciling means that ASO works on a rule group.
	ReasonReconciling = "RuleGroupsReconciling"
	// ReasonFailed means that ASO reports an error for a rule group, for
	// example because Azure does not accept a query.
	ReasonFailed = "RuleGroupFailed"
	// ReasonApplyFailed means that the operator cannot write the ASO resource
	// of a rule group.
	ReasonApplyFailed = "ApplyFailed"
)

// RulesReady returns the RulesReady condition for the ASO resources of an SLO.
// It is False when ASO reports an error for one of them. It is Unknown while
// ASO works: ASO then has no Ready condition for the current generation, or
// one with the severity Info. The ASO reason goes into the message, because it
// can be an Azure error code that is not a valid condition reason.
func RulesReady(ruleGroups []*alertsv1.PrometheusRuleGroup) metav1.Condition {
	var failed, waiting []string
	for _, ruleGroup := range ruleGroups {
		ready, found := conditions.GetCondition(ruleGroup, conditions.ConditionTypeReady)
		switch {
		case !found, ready.ObservedGeneration != ruleGroup.Generation, ready.Status == metav1.ConditionUnknown,
			ready.Status == metav1.ConditionFalse && ready.Severity == conditions.ConditionSeverityInfo:
			waiting = append(waiting, ruleGroup.Name)
		case ready.Status == metav1.ConditionFalse:
			failed = append(failed, fmt.Sprintf("%s: %s: %s", ruleGroup.Name, ready.Reason, ready.Message))
		}
	}

	condition := metav1.Condition{
		Type:    string(slov1alpha1.ConditionRulesReady),
		Status:  metav1.ConditionTrue,
		Reason:  ReasonReady,
		Message: "Azure has the rule groups of the SLO",
	}
	switch {
	case len(failed) > 0:
		condition.Status, condition.Reason = metav1.ConditionFalse, ReasonFailed
		condition.Message = strings.Join(failed, "; ")
	case len(waiting) > 0:
		condition.Status, condition.Reason = metav1.ConditionUnknown, ReasonReconciling
		condition.Message = "Azure Service Operator works on " + strings.Join(waiting, ", ")
	}

	return condition
}
