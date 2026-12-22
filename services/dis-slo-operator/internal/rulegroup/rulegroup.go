// Package rulegroup builds the Azure Service Operator (ASO) resource for a
// rule group of a ServiceLevelObjective. ASO writes the rule group to Azure.
package rulegroup

import (
	"strings"
	"time"

	alertsv1 "github.com/Azure/azure-service-operator/v2/api/alertsmanagement/v1api20230301"
	"github.com/Azure/azure-service-operator/v2/pkg/common/annotations"
	"github.com/Azure/azure-service-operator/v2/pkg/genruntime"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"

	slov1alpha1 "github.com/Altinn/altinn-platform/services/dis-slo-operator/api/v1alpha1"
	"github.com/Altinn/altinn-platform/services/dis-slo-operator/internal/config"
	"github.com/Altinn/altinn-platform/services/dis-slo-operator/internal/slo"
)

// intervals gives the ISO 8601 form of each interval that slo.RuleGroups uses.
var intervals = map[time.Duration]string{time.Minute: "PT1M", 5 * time.Minute: "PT5M"}

// Build returns the ASO PrometheusRuleGroup for one rule group of objective.
// It has no owner reference: the reconciler sets it.
func Build(
	objective *slov1alpha1.ServiceLevelObjective,
	group slo.Group,
	cfg config.OperatorConfig,
) *alertsv1.PrometheusRuleGroup {
	rules := make([]alertsv1.PrometheusRule, 0, len(group.Rules))
	for _, rule := range group.Rules {
		rules = append(rules, alertsv1.PrometheusRule{
			Record:     ptr.To(rule.Record),
			Expression: ptr.To(rule.Expression),
			Labels:     rule.Labels,
		})
	}

	// Retain is the default, so an empty policy also keeps the rule group.
	// Build always sets the annotation: with none, ASO uses the policy of the
	// namespace or its own default.
	policy := annotations.ReconcilePolicyDetachOnDelete
	if objective.Spec.DeletionPolicy == slov1alpha1.DeletionPolicyDelete {
		policy = annotations.ReconcilePolicyManage
	}

	return &alertsv1.PrometheusRuleGroup{
		ObjectMeta: metav1.ObjectMeta{
			Name:        objective.Name + "-" + group.Key,
			Namespace:   objective.Namespace,
			Annotations: map[string]string{annotations.ReconcilePolicy: string(policy)},
		},
		Spec: alertsv1.PrometheusRuleGroup_Spec{
			AzureName:        azureName(cfg.ClusterName, objective.Namespace, objective.Name, group.Key),
			ClusterName:      ptr.To(cfg.ClusterName),
			Interval:         ptr.To(intervals[group.Interval]),
			Location:         ptr.To(cfg.Location),
			Owner:            &genruntime.KnownResourceReference{ARMID: cfg.ResourceGroupID},
			Rules:            rules,
			ScopesReferences: []genruntime.ResourceReference{{ARMID: cfg.WorkspaceID}},
		},
	}
}

// azureName joins the parts with "_". Kubernetes permits no "_" in a namespace
// or in the name of an SLO, so two SLOs never get the same name. With "-",
// the SLO "b-c" in "product-a" and the SLO "c" in "product-a-b" get the same
// name. Azure permits 260 characters, and the longest name has 196:
// https://learn.microsoft.com/azure/azure-resource-manager/management/resource-name-rules#microsoftalertsmanagement
func azureName(cluster, namespace, name, key string) string {
	return strings.Join([]string{cluster, namespace, name, key}, "_")
}
