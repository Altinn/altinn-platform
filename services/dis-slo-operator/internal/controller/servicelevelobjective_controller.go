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

	"k8s.io/apimachinery/pkg/api/equality"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/predicate"

	slov1alpha1 "github.com/Altinn/altinn-platform/services/dis-slo-operator/api/v1alpha1"
	"github.com/Altinn/altinn-platform/services/dis-slo-operator/internal/config"
	"github.com/Altinn/altinn-platform/services/dis-slo-operator/internal/slo"
)

// ReasonRulesNotWritten is the Ready reason of a valid ServiceLevelObjective
// while the operator writes no rule groups to Azure. slo.ReasonInvalidSpec is
// the other reason.
const ReasonRulesNotWritten = "RulesNotWritten"

// ServiceLevelObjectiveReconciler reconciles a ServiceLevelObjective object.
type ServiceLevelObjectiveReconciler struct {
	client.Client
	Scheme *runtime.Scheme
	Config config.OperatorConfig
}

// +kubebuilder:rbac:groups=slo.dis.altinn.cloud,resources=servicelevelobjectives,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=slo.dis.altinn.cloud,resources=servicelevelobjectives/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=slo.dis.altinn.cloud,resources=servicelevelobjectives/finalizers,verbs=update

// Reconcile generates the recording rules of the ServiceLevelObjective and
// reports the result in the Ready condition. An invalid spec gives
// Ready=False. The operator writes no rule groups to Azure yet, so a valid
// spec gives Ready=Unknown, and the status does not have RulesReady.
func (r *ServiceLevelObjectiveReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	var obj slov1alpha1.ServiceLevelObjective
	if err := r.Get(ctx, req.NamespacedName, &obj); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}

	// Only a change of the spec fixes an invalid spec. That change brings its
	// own event, so the reconciler does not requeue an invalid spec.
	groups, err := slo.RuleGroups(&obj, r.Config.ClusterName, r.Config.Environment)
	if err != nil {
		return ctrl.Result{}, r.writeReady(ctx, &obj, metav1.ConditionFalse, slo.ReasonInvalidSpec, err.Error())
	}

	rules := 0
	for _, group := range groups {
		rules += len(group.Rules)
	}
	return ctrl.Result{}, r.writeReady(ctx, &obj, metav1.ConditionUnknown, ReasonRulesNotWritten, fmt.Sprintf(
		"the spec gives %d recording rules in %d rule groups, but this version of the operator does not write rule groups to Azure",
		rules, len(groups)))
}

// writeReady sets the Ready condition and the observed generation, and
// patches the ServiceLevelObjective when something changed.
func (r *ServiceLevelObjectiveReconciler) writeReady(
	ctx context.Context,
	obj *slov1alpha1.ServiceLevelObjective,
	status metav1.ConditionStatus,
	reason, message string,
) error {
	orig := obj.DeepCopy()

	meta.SetStatusCondition(&obj.Status.Conditions, metav1.Condition{
		Type:               string(slov1alpha1.ConditionReady),
		Status:             status,
		ObservedGeneration: obj.Generation,
		Reason:             reason,
		Message:            message,
	})
	obj.Status.ObservedGeneration = obj.Generation

	// The client sends an empty patch too, so skip the round trip ourselves.
	if equality.Semantic.DeepEqual(orig.Status, obj.Status) {
		return nil
	}
	// A merge patch carries no resourceVersion, so a concurrent edit of the
	// spec does not turn into a conflict and a retry.
	return r.Status().Patch(ctx, obj, client.MergeFrom(orig))
}

// SetupWithManager sets up the controller with the Manager. A status write
// does not change the generation, so it does not start a new reconcile.
func (r *ServiceLevelObjectiveReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&slov1alpha1.ServiceLevelObjective{}, builder.WithPredicates(predicate.GenerationChangedPredicate{})).
		Named("servicelevelobjective").
		Complete(r)
}
