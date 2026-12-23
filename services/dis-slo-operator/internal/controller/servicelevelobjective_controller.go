/*
Copyright 2026.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package controller

import (
	"context"
	"fmt"
	"strings"

	alertsv1 "github.com/Azure/azure-service-operator/v2/api/alertsmanagement/v1api20230301"
	"github.com/Azure/azure-service-operator/v2/pkg/common/annotations"
	"k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	logf "sigs.k8s.io/controller-runtime/pkg/log"

	slov1alpha1 "github.com/Altinn/altinn-platform/services/dis-slo-operator/api/v1alpha1"
	"github.com/Altinn/altinn-platform/services/dis-slo-operator/internal/config"
	"github.com/Altinn/altinn-platform/services/dis-slo-operator/internal/rulegroup"
	"github.com/Altinn/altinn-platform/services/dis-slo-operator/internal/slo"
)

// maxMessageLength keeps a condition message shorter than the CRD limit of
// 32768. A message can contain an error text from Azure.
const maxMessageLength = 4096

// ServiceLevelObjectiveReconciler reconciles a ServiceLevelObjective object.
type ServiceLevelObjectiveReconciler struct {
	client.Client
	Scheme *runtime.Scheme
	Config config.OperatorConfig
}

// +kubebuilder:rbac:groups=slo.dis.altinn.cloud,resources=servicelevelobjectives,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=slo.dis.altinn.cloud,resources=servicelevelobjectives/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=slo.dis.altinn.cloud,resources=servicelevelobjectives/finalizers,verbs=update
// +kubebuilder:rbac:groups=alertsmanagement.azure.com,resources=prometheusrulegroups,verbs=get;list;watch;create;patch

// Reconcile writes the two rule groups of the ServiceLevelObjective as ASO
// resources and reports their state in RulesReady and Ready. An invalid spec
// gives Ready=False and changes no rule group, so existing rule groups record
// with the last valid spec. There is no finalizer: the owner references delete
// the ASO resources, and their reconcile policy decides if Azure keeps the
// rule groups.
func (r *ServiceLevelObjectiveReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	var obj slov1alpha1.ServiceLevelObjective
	if err := r.Get(ctx, req.NamespacedName, &obj); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}
	if !obj.DeletionTimestamp.IsZero() {
		return ctrl.Result{}, nil
	}

	// Only a change of the spec fixes an invalid spec. That change brings its
	// own event, so the reconciler does not requeue an invalid spec.
	groups, err := slo.RuleGroups(&obj, r.Config.ClusterName, r.Config.Environment)
	if err != nil {
		return ctrl.Result{}, r.writeStatus(ctx, &obj, obj.Status.RuleGroupIDs,
			metav1.Condition{
				Type:    string(slov1alpha1.ConditionReady),
				Status:  metav1.ConditionFalse,
				Reason:  slo.ReasonInvalidSpec,
				Message: err.Error(),
			})
	}

	ruleGroups := make([]*alertsv1.PrometheusRuleGroup, 0, len(groups))
	ids := make([]string, 0, len(groups))
	for _, group := range groups {
		ruleGroup, err := r.apply(ctx, &obj, rulegroup.Build(&obj, group, r.Config))
		if err != nil {
			return ctrl.Result{}, r.applyFailed(ctx, &obj, err)
		}
		ruleGroups = append(ruleGroups, ruleGroup)
		if ruleGroup.Status.Id != nil {
			ids = append(ids, *ruleGroup.Status.Id)
		}
	}

	return ctrl.Result{}, r.writeRulesReady(ctx, &obj, ids, rulegroup.RulesReady(ruleGroups))
}

// apply creates the ASO resource desired, or changes it when it is different,
// and returns the stored object with its status. It changes only the spec, the
// owner reference and the reconcile policy, so the annotations of ASO stay.
func (r *ServiceLevelObjectiveReconciler) apply(
	ctx context.Context,
	obj *slov1alpha1.ServiceLevelObjective,
	desired *alertsv1.PrometheusRuleGroup,
) (*alertsv1.PrometheusRuleGroup, error) {
	stored := &alertsv1.PrometheusRuleGroup{ObjectMeta: metav1.ObjectMeta{Name: desired.Name, Namespace: desired.Namespace}}
	if err := r.write(ctx, obj, desired, stored); err != nil {
		return nil, fmt.Errorf("cannot write PrometheusRuleGroup %s: %w", desired.Name, err)
	}

	return stored, nil
}

// write reads the ASO resource into stored, sets the fields of desired, and
// creates or patches the resource.
func (r *ServiceLevelObjectiveReconciler) write(
	ctx context.Context,
	obj *slov1alpha1.ServiceLevelObjective,
	desired, stored *alertsv1.PrometheusRuleGroup,
) error {
	err := r.Get(ctx, client.ObjectKeyFromObject(stored), stored)
	if client.IgnoreNotFound(err) != nil {
		return err
	}
	exists := err == nil
	// The operator does not take a resource that a team created manually,
	// or one that ASO still deletes for an earlier SLO with this name.
	if exists && !metav1.IsControlledBy(stored, obj) {
		return fmt.Errorf("it exists, and this ServiceLevelObjective does not control it. " +
			"Someone created it by hand, or ASO still deletes it for an earlier ServiceLevelObjective")
	}

	before := stored.DeepCopy()
	stored.Spec = desired.Spec
	metav1.SetMetaDataAnnotation(&stored.ObjectMeta, annotations.ReconcilePolicy,
		desired.Annotations[annotations.ReconcilePolicy])
	if err := controllerutil.SetControllerReference(obj, stored, r.Scheme); err != nil {
		return err
	}
	if !exists {
		return r.Create(ctx, stored)
	}
	if equality.Semantic.DeepEqual(before, stored) {
		return nil
	}

	// With the optimistic lock, the API server refuses the patch when the
	// stored resource is not the version that the check above read.
	return r.Patch(ctx, stored, client.MergeFromWithOptions(before, client.MergeFromWithOptimisticLock{}))
}

// applyFailed records an error of apply and returns it, so that the controller
// tries again with backoff. AlreadyExists and Conflict only mean that the cache
// does not have the current ASO resource yet, so they do not change the status.
func (r *ServiceLevelObjectiveReconciler) applyFailed(
	ctx context.Context,
	obj *slov1alpha1.ServiceLevelObjective,
	err error,
) error {
	if apierrors.IsAlreadyExists(err) || apierrors.IsConflict(err) {
		return err
	}
	if statusErr := r.writeRulesReady(ctx, obj, obj.Status.RuleGroupIDs, metav1.Condition{
		Type:    string(slov1alpha1.ConditionRulesReady),
		Status:  metav1.ConditionFalse,
		Reason:  rulegroup.ReasonApplyFailed,
		Message: err.Error(),
	}); statusErr != nil {
		logf.FromContext(ctx).Error(statusErr, "Cannot write the apply error to the ServiceLevelObjective status")
	}

	return err
}

// writeRulesReady writes the RulesReady condition of a valid spec. Ready then
// has the same status, reason and message.
func (r *ServiceLevelObjectiveReconciler) writeRulesReady(
	ctx context.Context,
	obj *slov1alpha1.ServiceLevelObjective,
	ids []string,
	rulesReady metav1.Condition,
) error {
	ready := rulesReady
	ready.Type = string(slov1alpha1.ConditionReady)

	return r.writeStatus(ctx, obj, ids, ready, rulesReady)
}

// writeStatus sets the conditions, the IDs of the rule groups and the observed
// generation, and patches the ServiceLevelObjective when something changed.
func (r *ServiceLevelObjectiveReconciler) writeStatus(
	ctx context.Context,
	obj *slov1alpha1.ServiceLevelObjective,
	ids []string,
	newConditions ...metav1.Condition,
) error {
	orig := obj.DeepCopy()

	for _, condition := range newConditions {
		condition.ObservedGeneration = obj.Generation
		if len(condition.Message) > maxMessageLength {
			// The cut can split a character, and ToValidUTF8 removes the part.
			condition.Message = strings.ToValidUTF8(condition.Message[:maxMessageLength], "")
		}
		meta.SetStatusCondition(&obj.Status.Conditions, condition)
	}
	obj.Status.RuleGroupIDs = ids
	obj.Status.ObservedGeneration = obj.Generation

	// The client sends an empty patch too, so skip the round trip ourselves.
	if equality.Semantic.DeepEqual(orig.Status, obj.Status) {
		return nil
	}
	// A merge patch carries no resourceVersion, so a concurrent edit of the
	// spec does not turn into a conflict and a retry.
	return r.Status().Patch(ctx, obj, client.MergeFrom(orig))
}

// SetupWithManager registers the controller with the Manager. There are no
// predicates. A status write starts one more reconcile, which corrects a status
// that came from an old cache. Each write of ASO starts one too. Such a
// reconcile reads the cache and writes nothing when nothing changed.
func (r *ServiceLevelObjectiveReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&slov1alpha1.ServiceLevelObjective{}).
		Owns(&alertsv1.PrometheusRuleGroup{}).
		Named("servicelevelobjective").
		Complete(r)
}
