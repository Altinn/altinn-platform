package controller

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	alertsv1 "github.com/Azure/azure-service-operator/v2/api/alertsmanagement/v1api20230301"
	"github.com/Azure/azure-service-operator/v2/pkg/genruntime"
	"github.com/Azure/azure-service-operator/v2/pkg/genruntime/conditions"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/yaml"
	"k8s.io/client-go/discovery"
	"k8s.io/utils/ptr"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"

	slov1alpha1 "github.com/Altinn/altinn-platform/services/dis-slo-operator/api/v1alpha1"
	"github.com/Altinn/altinn-platform/services/dis-slo-operator/internal/config"
)

const (
	testNamespace = "default"
	errorQuery    = `sum(rate(http_requests_total{app="app-one", code=~"5.."}[{{.window}}]))`
	totalQuery    = `sum(rate(http_requests_total{app="app-one"}[{{.window}}]))`
	ratioQuery    = `1 - avg_over_time(probe_success{app="app-one"}[{{.window}}])`

	objectiveMessage = "objective must be a number greater than 0 and less than 100"
	sliFormMessage   = "Set exactly one SLI form: events or raw."

	resourceGroupID = "/subscriptions/00000000-0000-0000-0000-000000000000/resourceGroups/rg-one"
	workspaceID     = resourceGroupID + "/providers/Microsoft.Monitor/accounts/workspace-one"

	reconcilePolicy = "serviceoperator.azure.com/reconcile-policy"
	pollerToken     = "serviceoperator.azure.com/poller-resume-token"
)

var testConfig = config.OperatorConfig{
	ClusterName:     "cluster-a",
	Environment:     "test",
	WorkspaceID:     workspaceID,
	ResourceGroupID: resourceGroupID,
	Location:        "norwayeast",
}

var sloGVK = slov1alpha1.GroupVersion.WithKind("ServiceLevelObjective")

func newSLO(name string, mutate func(*slov1alpha1.ServiceLevelObjective)) *slov1alpha1.ServiceLevelObjective {
	slo := &slov1alpha1.ServiceLevelObjective{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: testNamespace,
		},
		Spec: slov1alpha1.ServiceLevelObjectiveSpec{
			Service:   "app-one",
			Objective: "99.9",
			SLI: slov1alpha1.SLISpec{
				Events: &slov1alpha1.EventsSLISpec{ErrorQuery: errorQuery, TotalQuery: totalQuery},
			},
		},
	}
	if mutate != nil {
		mutate(slo)
	}

	return slo
}

func useRawSLI(slo *slov1alpha1.ServiceLevelObjective) {
	slo.Spec.SLI = slov1alpha1.SLISpec{Raw: &slov1alpha1.RawSLISpec{ErrorRatioQuery: ratioQuery}}
}

func createSLO(slo client.Object) {
	GinkgoHelper()
	Expect(k8sClient.Create(ctx, slo)).To(Succeed())
	DeferCleanup(func() {
		Expect(k8sClient.Delete(ctx, slo)).To(Succeed())
		// The test API server has no garbage collector.
		Expect(k8sClient.DeleteAllOf(ctx, &alertsv1.PrometheusRuleGroup{}, client.InNamespace(slo.GetNamespace()))).To(Succeed())
	})
}

// storedObject reads the object as the API server stores it, so that a test
// sees each default and each field name.
func storedObject(name string) map[string]any {
	GinkgoHelper()
	stored := &unstructured.Unstructured{}
	stored.SetGroupVersionKind(sloGVK)
	Expect(k8sClient.Get(ctx, types.NamespacedName{Namespace: testNamespace, Name: name}, stored)).To(Succeed())

	return stored.Object
}

func expectInvalid(err error, message string) {
	GinkgoHelper()
	Expect(err).To(MatchError(apierrors.IsInvalid, "IsInvalid"))
	Expect(err).To(MatchError(ContainSubstring(message)))
}

var _ = Describe("ServiceLevelObjective CRD schema", func() {
	It("admits a minimal ServiceLevelObjective and applies only the deletionPolicy default", func() {
		createSLO(newSLO("defaults", nil))

		Expect(storedObject("defaults")["spec"]).To(Equal(map[string]any{
			"service":        "app-one",
			"objective":      "99.9",
			"sli":            map[string]any{"events": map[string]any{"errorQuery": errorQuery, "totalQuery": totalQuery}},
			"deletionPolicy": "Retain",
		}))
	})

	It("admits a ServiceLevelObjective with every field", func() {
		createSLO(newSLO("explicit", func(slo *slov1alpha1.ServiceLevelObjective) {
			slo.Spec.Period = slov1alpha1.Period30Days
			slo.Spec.Alerting = &slov1alpha1.AlertingSpec{
				Enabled:           true,
				MinFailures:       ptr.To[int32](10),
				LowTrafficDamping: ptr.To(true),
			}
			slo.Spec.DeletionPolicy = slov1alpha1.DeletionPolicyDelete
		}))

		spec := storedObject("explicit")["spec"]
		Expect(spec).To(HaveKeyWithValue("period", "30d"))
		Expect(spec).To(HaveKeyWithValue("deletionPolicy", "Delete"))
		Expect(spec).To(HaveKeyWithValue("alerting", map[string]any{
			"enabled":           true,
			"minFailures":       int64(10),
			"lowTrafficDamping": true,
		}))
	})

	It("applies only the enabled default in an alerting block", func() {
		createSLO(newSLO("alerting-defaults", func(slo *slov1alpha1.ServiceLevelObjective) {
			slo.Spec.Alerting = &slov1alpha1.AlertingSpec{}
		}))

		Expect(storedObject("alerting-defaults")["spec"]).To(HaveKeyWithValue("alerting", map[string]any{"enabled": false}))
	})

	It("keeps a minFailures of zero and a lowTrafficDamping of false", func() {
		createSLO(newSLO("alerting-zero", func(slo *slov1alpha1.ServiceLevelObjective) {
			slo.Spec.Alerting = &slov1alpha1.AlertingSpec{MinFailures: ptr.To[int32](0), LowTrafficDamping: ptr.To(false)}
		}))

		Expect(storedObject("alerting-zero")["spec"]).To(HaveKeyWithValue("alerting", map[string]any{
			"enabled":           false,
			"minFailures":       int64(0),
			"lowTrafficDamping": false,
		}))
	})

	It("admits the raw SLI form", func() {
		createSLO(newSLO("raw", useRawSLI))
	})

	DescribeTable("admits a service that is a DNS label",
		func(service string) {
			createSLO(newSLO("service", func(slo *slov1alpha1.ServiceLevelObjective) {
				slo.Spec.Service = service
			}))
		},
		Entry("one character", "a"),
		Entry("digits and dashes", "app-1-two"),
		Entry("63 characters", strings.Repeat("a", 63)),
	)

	It("admits a name of 63 characters and rejects a longer name", func() {
		createSLO(newSLO(strings.Repeat("a", 63), nil))

		expectInvalid(k8sClient.Create(ctx, newSLO(strings.Repeat("a", 64), nil)), "metadata.name must be at most 63 characters")
	})

	DescribeTable("admits an objective greater than 0 and less than 100",
		func(objective string) {
			createSLO(newSLO("objective", func(slo *slov1alpha1.ServiceLevelObjective) {
				slo.Spec.Objective = objective
			}))
		},
		Entry("a small number", "0.001"),
		Entry("a number with no fraction", "50"),
		Entry("a number near 100", "99.999"),
	)

	DescribeTable("rejects an invalid ServiceLevelObjective",
		func(mutate func(*slov1alpha1.ServiceLevelObjective), message string) {
			expectInvalid(k8sClient.Create(ctx, newSLO("invalid", mutate)), message)
		},
		Entry("an empty service", func(slo *slov1alpha1.ServiceLevelObjective) {
			slo.Spec.Service = ""
		}, "spec.service in body should be at least 1 chars long"),
		Entry("a service with a space", func(slo *slov1alpha1.ServiceLevelObjective) {
			slo.Spec.Service = "app one"
		}, "spec.service in body should match"),
		Entry("a service with a line break", func(slo *slov1alpha1.ServiceLevelObjective) {
			slo.Spec.Service = "app-one\n"
		}, "spec.service in body should match"),
		Entry("a service with an upper-case letter", func(slo *slov1alpha1.ServiceLevelObjective) {
			slo.Spec.Service = "App-one"
		}, "spec.service in body should match"),
		Entry("a service that starts with a dash", func(slo *slov1alpha1.ServiceLevelObjective) {
			slo.Spec.Service = "-app-one"
		}, "spec.service in body should match"),
		Entry("a service that ends with a dash", func(slo *slov1alpha1.ServiceLevelObjective) {
			slo.Spec.Service = "app-one-"
		}, "spec.service in body should match"),
		Entry("a service with a quote", func(slo *slov1alpha1.ServiceLevelObjective) {
			slo.Spec.Service = `app"one`
		}, "spec.service in body should match"),
		Entry("a service with a dot", func(slo *slov1alpha1.ServiceLevelObjective) {
			slo.Spec.Service = "app.one"
		}, "spec.service in body should match"),
		Entry("a service longer than 63 characters", func(slo *slov1alpha1.ServiceLevelObjective) {
			slo.Spec.Service = strings.Repeat("a", 64)
		}, "spec.service: Too long"),
		Entry("an objective of 0", func(slo *slov1alpha1.ServiceLevelObjective) {
			slo.Spec.Objective = "0"
		}, objectiveMessage),
		Entry("an objective of 100", func(slo *slov1alpha1.ServiceLevelObjective) {
			slo.Spec.Objective = "100"
		}, objectiveMessage),
		Entry("an objective that rounds to 100", func(slo *slov1alpha1.ServiceLevelObjective) {
			slo.Spec.Objective = "99.99999999999999999"
		}, objectiveMessage),
		Entry("an objective below 0", func(slo *slov1alpha1.ServiceLevelObjective) {
			slo.Spec.Objective = "-1"
		}, objectiveMessage),
		Entry("an objective with a comma", func(slo *slov1alpha1.ServiceLevelObjective) {
			slo.Spec.Objective = "99,9"
		}, objectiveMessage),
		Entry("an objective with an exponent", func(slo *slov1alpha1.ServiceLevelObjective) {
			slo.Spec.Objective = "9e1"
		}, objectiveMessage),
		Entry("an objective with a percent sign", func(slo *slov1alpha1.ServiceLevelObjective) {
			slo.Spec.Objective = "99.9%"
		}, objectiveMessage),
		Entry("an empty objective", func(slo *slov1alpha1.ServiceLevelObjective) {
			slo.Spec.Objective = ""
		}, objectiveMessage),
		Entry("a period other than 30d", func(slo *slov1alpha1.ServiceLevelObjective) {
			slo.Spec.Period = "7d"
		}, "spec.period"),
		Entry("no SLI form", func(slo *slov1alpha1.ServiceLevelObjective) {
			slo.Spec.SLI = slov1alpha1.SLISpec{}
		}, sliFormMessage),
		Entry("two SLI forms", func(slo *slov1alpha1.ServiceLevelObjective) {
			slo.Spec.SLI.Raw = &slov1alpha1.RawSLISpec{ErrorRatioQuery: ratioQuery}
		}, sliFormMessage),
		Entry("an empty errorQuery", func(slo *slov1alpha1.ServiceLevelObjective) {
			slo.Spec.SLI.Events.ErrorQuery = ""
		}, "spec.sli.events.errorQuery"),
		Entry("an empty totalQuery", func(slo *slov1alpha1.ServiceLevelObjective) {
			slo.Spec.SLI.Events.TotalQuery = ""
		}, "spec.sli.events.totalQuery"),
		Entry("an empty errorRatioQuery", func(slo *slov1alpha1.ServiceLevelObjective) {
			slo.Spec.SLI = slov1alpha1.SLISpec{Raw: &slov1alpha1.RawSLISpec{}}
		}, "spec.sli.raw.errorRatioQuery"),
		Entry("a minFailures below 0", func(slo *slov1alpha1.ServiceLevelObjective) {
			slo.Spec.Alerting = &slov1alpha1.AlertingSpec{MinFailures: ptr.To[int32](-1)}
		}, "spec.alerting.minFailures"),
		Entry("an unknown deletionPolicy", func(slo *slov1alpha1.ServiceLevelObjective) {
			slo.Spec.DeletionPolicy = "Orphan"
		}, "spec.deletionPolicy"),
	)

	DescribeTable("rejects a ServiceLevelObjective without a required field",
		func(mutate func(*slov1alpha1.ServiceLevelObjective), field ...string) {
			object, err := runtime.DefaultUnstructuredConverter.ToUnstructured(newSLO("missing-field", mutate))
			Expect(err).NotTo(HaveOccurred())
			unstructured.RemoveNestedField(object, field...)
			slo := &unstructured.Unstructured{Object: object}
			slo.SetGroupVersionKind(sloGVK)

			expectInvalid(k8sClient.Create(ctx, slo), strings.Join(field, ".")+": Required value")
		},
		Entry("spec", nil, "spec"),
		Entry("service", nil, "spec", "service"),
		Entry("objective", nil, "spec", "objective"),
		Entry("sli", nil, "spec", "sli"),
		Entry("errorQuery", nil, "spec", "sli", "events", "errorQuery"),
		Entry("totalQuery", nil, "spec", "sli", "events", "totalQuery"),
		Entry("errorRatioQuery", useRawSLI, "spec", "sli", "raw", "errorRatioQuery"),
	)

	It("rejects an objective that is a number and not a string", func() {
		object, err := runtime.DefaultUnstructuredConverter.ToUnstructured(newSLO("objective-number", nil))
		Expect(err).NotTo(HaveOccurred())
		Expect(unstructured.SetNestedField(object, 99.9, "spec", "objective")).To(Succeed())
		slo := &unstructured.Unstructured{Object: object}
		slo.SetGroupVersionKind(sloGVK)

		expectInvalid(k8sClient.Create(ctx, slo), "spec.objective in body must be of type string")
	})

	It("admits a change to a field other than service", func() {
		slo := newSLO("mutable", nil)
		createSLO(slo)

		slo.Spec.Objective = "99.5"
		Expect(k8sClient.Update(ctx, slo)).To(Succeed())
	})

	It("rejects a change to service", func() {
		slo := newSLO("immutable", nil)
		createSLO(slo)

		slo.Spec.Service = "app-two"
		expectInvalid(k8sClient.Update(ctx, slo), "service is immutable")
	})

	It("stores the status fields", func() {
		slo := newSLO("status", nil)
		createSLO(slo)

		for _, conditionType := range []slov1alpha1.ConditionType{slov1alpha1.ConditionReady, slov1alpha1.ConditionRulesReady} {
			meta.SetStatusCondition(&slo.Status.Conditions, metav1.Condition{
				Type:   string(conditionType),
				Status: metav1.ConditionTrue,
				Reason: "Test",
			})
		}
		slo.Status.RuleGroupIDs = []string{"rule-group-fast", "rule-group-slow"}
		slo.Status.ObservedGeneration = slo.Generation
		Expect(k8sClient.Status().Update(ctx, slo)).To(Succeed())

		status := storedObject("status")["status"]
		Expect(status).To(HaveKeyWithValue("conditions", HaveLen(2)))
		Expect(status).To(HaveKeyWithValue("ruleGroupIds", []any{"rule-group-fast", "rule-group-slow"}))
		Expect(status).To(HaveKeyWithValue("observedGeneration", int64(1)))
	})

	It("serves the short name slo", func() {
		discoveryClient, err := discovery.NewDiscoveryClientForConfig(cfg)
		Expect(err).NotTo(HaveOccurred())
		resources, err := discoveryClient.ServerResourcesForGroupVersion(slov1alpha1.GroupVersion.String())
		Expect(err).NotTo(HaveOccurred())

		Expect(resources.APIResources).To(ContainElement(SatisfyAll(
			HaveField("Name", "servicelevelobjectives"),
			HaveField("Namespaced", BeTrue()),
			HaveField("ShortNames", ConsistOf("slo")),
		)))
	})

	It("admits the sample with strict field validation", func() {
		data, err := os.ReadFile(filepath.Join("..", "..", "config", "samples", "slo_v1alpha1_servicelevelobjective.yaml"))
		Expect(err).NotTo(HaveOccurred())
		sample := &unstructured.Unstructured{}
		Expect(yaml.Unmarshal(data, &sample.Object)).To(Succeed())

		namespace := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: sample.GetNamespace()}}
		Expect(client.IgnoreAlreadyExists(k8sClient.Create(ctx, namespace))).To(Succeed())

		// Strict field validation rejects a field that the CRD does not know.
		strictClient := client.WithFieldValidation(k8sClient, metav1.FieldValidationStrict)
		Expect(strictClient.Create(ctx, sample)).To(Succeed())
		DeferCleanup(func() {
			Expect(k8sClient.Delete(ctx, sample)).To(Succeed())
		})
	})
})

var _ = Describe("ServiceLevelObjective reconciler", func() {
	var (
		reconciler *ServiceLevelObjectiveReconciler
		// writes counts the write requests of the reconciler.
		writes int
	)

	BeforeEach(func() {
		writes = 0
		counting := interceptor.NewClient(k8sClient, interceptor.Funcs{
			Create: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
				writes++
				return c.Create(ctx, obj, opts...)
			},
			Update: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.UpdateOption) error {
				writes++
				return c.Update(ctx, obj, opts...)
			},
			Patch: func(ctx context.Context, c client.WithWatch, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
				writes++
				return c.Patch(ctx, obj, patch, opts...)
			},
			Apply: func(ctx context.Context, c client.WithWatch, obj runtime.ApplyConfiguration, opts ...client.ApplyOption) error {
				writes++
				return c.Apply(ctx, obj, opts...)
			},
			SubResourceUpdate: func(ctx context.Context, c client.Client, name string, obj client.Object, opts ...client.SubResourceUpdateOption) error {
				writes++
				return c.SubResource(name).Update(ctx, obj, opts...)
			},
			SubResourcePatch: func(ctx context.Context, c client.Client, name string, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
				writes++
				return c.SubResource(name).Patch(ctx, obj, patch, opts...)
			},
		})
		reconciler = &ServiceLevelObjectiveReconciler{Client: counting, Scheme: k8sClient.Scheme(), Config: testConfig}
	})

	storedSLO := func(name string) *slov1alpha1.ServiceLevelObjective {
		GinkgoHelper()
		stored := &slov1alpha1.ServiceLevelObjective{}
		Expect(k8sClient.Get(ctx, types.NamespacedName{Namespace: testNamespace, Name: name}, stored)).To(Succeed())

		return stored
	}

	// tryReconcile runs one reconcile and returns its error and the stored
	// object.
	tryReconcile := func(name string) (*slov1alpha1.ServiceLevelObjective, error) {
		GinkgoHelper()
		key := types.NamespacedName{Namespace: testNamespace, Name: name}
		result, err := reconciler.Reconcile(ctx, ctrl.Request{NamespacedName: key})
		Expect(result).To(Equal(ctrl.Result{}))

		return storedSLO(name), err
	}

	reconcile := func(name string) *slov1alpha1.ServiceLevelObjective {
		GinkgoHelper()
		stored, err := tryReconcile(name)
		Expect(err).NotTo(HaveOccurred())

		return stored
	}

	ruleGroup := func(name string) *alertsv1.PrometheusRuleGroup {
		GinkgoHelper()
		stored := &alertsv1.PrometheusRuleGroup{}
		Expect(k8sClient.Get(ctx, types.NamespacedName{Namespace: testNamespace, Name: name}, stored)).To(Succeed())

		return stored
	}

	// ruleGroups returns the fast and the slow rule group of an SLO.
	ruleGroups := func(name string) []*alertsv1.PrometheusRuleGroup {
		GinkgoHelper()
		return []*alertsv1.PrometheusRuleGroup{ruleGroup(name + "-fast"), ruleGroup(name + "-slow")}
	}

	expectNoRuleGroups := func() {
		GinkgoHelper()
		list := &alertsv1.PrometheusRuleGroupList{}
		Expect(k8sClient.List(ctx, list, client.InNamespace(testNamespace))).To(Succeed())
		Expect(list.Items).To(BeEmpty())
	}

	azureID := func(name string) string {
		return resourceGroupID + "/providers/Microsoft.AlertsManagement/prometheusRuleGroups/" + name
	}

	// report writes the status that ASO writes for the current generation.
	// With an empty id, the status has no Azure ID.
	report := func(name, id string, status metav1.ConditionStatus, severity conditions.ConditionSeverity, reason, message string) {
		GinkgoHelper()
		stored := ruleGroup(name)
		stored.Status.Conditions = []conditions.Condition{{
			Type: conditions.ConditionTypeReady, Status: status, Severity: severity,
			ObservedGeneration: stored.Generation, LastTransitionTime: metav1.Now(), Reason: reason, Message: message,
		}}
		if id != "" {
			stored.Status.Id = ptr.To(id)
		}
		Expect(k8sClient.Status().Update(ctx, stored)).To(Succeed())
	}

	reportReady := func(name string) {
		GinkgoHelper()
		report(name, azureID(name), metav1.ConditionTrue, conditions.ConditionSeverityNone, "Succeeded", "")
	}

	condition := func(conditionType string, generation int64, status metav1.ConditionStatus, reason, message string) any {
		return SatisfyAll(
			HaveField("Type", conditionType),
			HaveField("Status", status),
			HaveField("Reason", reason),
			HaveField("Message", message),
			HaveField("ObservedGeneration", generation),
		)
	}

	// expectState checks that RulesReady and Ready have the same value for
	// the current generation, and that no other condition exists.
	expectState := func(stored *slov1alpha1.ServiceLevelObjective, status metav1.ConditionStatus, reason, message string, ids ...string) {
		GinkgoHelper()
		Expect(stored.Status.Conditions).To(ConsistOf(
			condition("Ready", stored.Generation, status, reason, message),
			condition("RulesReady", stored.Generation, status, reason, message),
		))
		Expect(stored.Status.ObservedGeneration).To(Equal(stored.Generation))
		Expect(stored.Status.RuleGroupIDs).To(HaveExactElements(ids))
	}

	const readyMessage = "Azure has the rule groups of the SLO"

	It("creates the two rule groups of a valid ServiceLevelObjective and waits for ASO", func() {
		slo := newSLO("valid", nil)
		createSLO(slo)

		stored := reconcile("valid")
		expectState(stored, metav1.ConditionUnknown, "RuleGroupsReconciling", "Azure Service Operator works on valid-fast, valid-slow")

		groups := ruleGroups("valid")
		Expect(groups[0].Spec.Rules).To(HaveLen(16))
		Expect(groups[1].Spec.Rules).To(HaveLen(4))
		for i, want := range [][2]string{{"PT1M", "cluster-a_default_valid_fast"}, {"PT5M", "cluster-a_default_valid_slow"}} {
			Expect(groups[i].Spec.Interval).To(HaveValue(Equal(want[0])))
			Expect(groups[i].Spec.AzureName).To(Equal(want[1]))
			Expect(groups[i].Spec.Location).To(HaveValue(Equal("norwayeast")))
			Expect(groups[i].Spec.Owner.ARMID).To(Equal(resourceGroupID))
			Expect(groups[i].Spec.ScopesReferences).To(ConsistOf(HaveField("ARMID", workspaceID)))
			Expect(groups[i].Annotations).To(Equal(map[string]string{reconcilePolicy: "detach-on-delete"}))
			Expect(groups[i].OwnerReferences).To(ConsistOf(SatisfyAll(
				HaveField("APIVersion", "slo.dis.altinn.cloud/v1alpha1"),
				HaveField("Kind", "ServiceLevelObjective"),
				HaveField("Name", "valid"),
				HaveField("UID", slo.UID),
				HaveField("Controller", HaveValue(BeTrue())),
			)))
		}
	})

	It("gives the cluster name and the environment to the rules in the correct order", func() {
		createSLO(newSLO("labels", nil))
		reconcile("labels")

		for _, group := range ruleGroups("labels") {
			Expect(group.Spec.ClusterName).To(HaveValue(Equal("cluster-a")))
			for _, rule := range group.Spec.Rules {
				Expect(rule.Labels).To(HaveKeyWithValue("cluster", "cluster-a"))
				Expect(rule.Labels).To(HaveKeyWithValue("env", "test"))
			}
			Expect(group.Spec.Rules).To(ContainElement(HaveField("Expression",
				HaveValue(ContainSubstring(`{cluster="cluster-a",env="test",namespace="default",`)))))
		}
	})

	It("stores a query with more than one line unchanged", func() {
		createSLO(newSLO("lines", func(slo *slov1alpha1.ServiceLevelObjective) {
			slo.Spec.SLI.Events.TotalQuery = "sum(\n  rate(requests_total[{{.window}}]) # all\n)\n"
		}))
		reconcile("lines")

		Expect(ruleGroup("lines-fast").Spec.Rules[1].Expression).To(HaveValue(Equal("sum(sum(\n  rate(requests_total[5m]) # all\n)\n)")))
	})

	It("follows ASO from work to an error and to ready", func() {
		createSLO(newSLO("states", nil))
		reconcile("states")

		By("one rule group is ready and ASO works on the other one")
		reportReady("states-fast")
		report("states-slow", "", metav1.ConditionFalse, conditions.ConditionSeverityInfo, "Reconciling", "in progress")
		expectState(reconcile("states"), metav1.ConditionUnknown, "RuleGroupsReconciling",
			"Azure Service Operator works on states-slow", azureID("states-fast"))

		By("Azure does not accept one rule group")
		report("states-slow", "", metav1.ConditionFalse, conditions.ConditionSeverityError, "BadRequest", "the query is not valid")
		expectState(reconcile("states"), metav1.ConditionFalse, "RuleGroupFailed",
			"states-slow: BadRequest: the query is not valid", azureID("states-fast"))

		By("both rule groups are ready")
		reportReady("states-slow")
		expectState(reconcile("states"), metav1.ConditionTrue, "RuleGroupsReady", readyMessage,
			azureID("states-fast"), azureID("states-slow"))
	})

	It("changes the rule groups when the spec changes and waits for ASO again", func() {
		createSLO(newSLO("update", nil))
		reconcile("update")
		reportReady("update-fast")
		reportReady("update-slow")
		stored := reconcile("update")

		stored.Spec.Objective = "99.5"
		Expect(k8sClient.Update(ctx, stored)).To(Succeed())
		stored = reconcile("update")

		Expect(stored.Generation).To(Equal(int64(2)))
		expectState(stored, metav1.ConditionUnknown, "RuleGroupsReconciling", "Azure Service Operator works on update-fast, update-slow",
			azureID("update-fast"), azureID("update-slow"))
		Expect(ruleGroup("update-fast").Spec.Rules).To(ContainElement(SatisfyAll(
			HaveField("Record", HaveValue(Equal("dis_slo:objective:ratio"))),
			HaveField("Expression", HaveValue(Equal("vector(0.995)"))),
		)))
	})

	It("puts back a rule group that someone changed or deleted", func() {
		createSLO(newSLO("drift", nil))
		reconcile("drift")

		changed := ruleGroup("drift-fast")
		changed.Spec.Rules = changed.Spec.Rules[:1]
		delete(changed.Annotations, reconcilePolicy)
		Expect(k8sClient.Update(ctx, changed)).To(Succeed())
		Expect(k8sClient.Delete(ctx, ruleGroup("drift-slow"))).To(Succeed())
		reconcile("drift")

		groups := ruleGroups("drift")
		Expect(groups[0].Spec.Rules).To(HaveLen(16))
		Expect(groups[0].Annotations).To(HaveKeyWithValue(reconcilePolicy, "detach-on-delete"))
		Expect(groups[1].Spec.Rules).To(HaveLen(4))
	})

	It("writes nothing when nothing changed, also after ASO polled Azure", func() {
		createSLO(newSLO("stable", nil))
		reconcile("stable")
		reportReady("stable-fast")
		reportReady("stable-slow")
		before := reconcile("stable")
		// The reconciler does two creates and two status writes.
		Expect(writes).To(Equal(4))

		polled := ruleGroup("stable-fast")
		metav1.SetMetaDataAnnotation(&polled.ObjectMeta, pollerToken, "token-one")
		Expect(k8sClient.Update(ctx, polled)).To(Succeed())
		groups := ruleGroups("stable")

		writes = 0
		Expect(reconcile("stable")).To(Equal(before))
		Expect(writes).To(BeZero())
		Expect(ruleGroups("stable")).To(Equal(groups))
	})

	It("changes only the reconcile policy when deletionPolicy changes", func() {
		createSLO(newSLO("policy", nil))
		reconcile("policy")
		withToken := ruleGroup("policy-fast")
		metav1.SetMetaDataAnnotation(&withToken.ObjectMeta, pollerToken, "token-one")
		Expect(k8sClient.Update(ctx, withToken)).To(Succeed())
		specs := ruleGroups("policy")

		for _, step := range []struct {
			policy     slov1alpha1.DeletionPolicy
			fast, slow map[string]string
		}{
			{slov1alpha1.DeletionPolicyDelete,
				map[string]string{pollerToken: "token-one", reconcilePolicy: "manage"},
				map[string]string{reconcilePolicy: "manage"}},
			{slov1alpha1.DeletionPolicyRetain,
				map[string]string{pollerToken: "token-one", reconcilePolicy: "detach-on-delete"},
				map[string]string{reconcilePolicy: "detach-on-delete"}},
		} {
			stored := storedSLO("policy")
			stored.Spec.DeletionPolicy = step.policy
			Expect(k8sClient.Update(ctx, stored)).To(Succeed())
			reconcile("policy")

			groups := ruleGroups("policy")
			Expect(groups[0].Annotations).To(Equal(step.fast))
			Expect(groups[1].Annotations).To(Equal(step.slow))
			for i := range groups {
				Expect(groups[i].Spec).To(Equal(specs[i].Spec))
				Expect(groups[i].Generation).To(Equal(int64(1)))
			}
		}
	})

	It("keeps the annotations of ASO that the cache does not have yet", func() {
		createSLO(newSLO("old-annotations", nil))
		stored := reconcile("old-annotations")
		withToken := ruleGroup("old-annotations-fast")
		metav1.SetMetaDataAnnotation(&withToken.ObjectMeta, pollerToken, "token-one")
		Expect(k8sClient.Update(ctx, withToken)).To(Succeed())

		reconciler.Client = interceptor.NewClient(k8sClient, interceptor.Funcs{
			Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
				err := c.Get(ctx, key, obj, opts...)
				if group, ok := obj.(*alertsv1.PrometheusRuleGroup); ok {
					delete(group.Annotations, pollerToken)
				}
				return err
			},
		})
		stored.Spec.DeletionPolicy = slov1alpha1.DeletionPolicyDelete
		Expect(k8sClient.Update(ctx, stored)).To(Succeed())
		reconcile("old-annotations")

		Expect(ruleGroup("old-annotations-fast").Annotations).To(Equal(
			map[string]string{pollerToken: "token-one", reconcilePolicy: "manage"}))
	})

	It("creates the rule groups with the reconcile policy manage for deletionPolicy Delete", func() {
		createSLO(newSLO("policy-delete", func(slo *slov1alpha1.ServiceLevelObjective) {
			slo.Spec.DeletionPolicy = slov1alpha1.DeletionPolicyDelete
		}))
		reconcile("policy-delete")

		for _, group := range ruleGroups("policy-delete") {
			Expect(group.Annotations).To(Equal(map[string]string{reconcilePolicy: "manage"}))
		}
	})

	DescribeTable("reports an invalid ServiceLevelObjective as Ready=False and creates no rule group",
		func(name string, mutate func(*slov1alpha1.ServiceLevelObjective), message string) {
			createSLO(newSLO(name, mutate))

			stored := reconcile(name)
			Expect(stored.Status.Conditions).To(ConsistOf(condition("Ready", stored.Generation, metav1.ConditionFalse, "InvalidSpec", message)))
			Expect(stored.Status.ObservedGeneration).To(Equal(stored.Generation))
			Expect(stored.Status.RuleGroupIDs).To(BeEmpty())
			expectNoRuleGroups()
		},
		Entry("the raw SLI form", "invalid-raw", useRawSLI, "sli.raw is not supported yet: use sli.events"),
		Entry("an errorQuery of only white space", "invalid-error-query", func(slo *slov1alpha1.ServiceLevelObjective) {
			slo.Spec.SLI.Events.ErrorQuery = " \n"
		}, "sli.events.errorQuery must not be empty"),
		Entry("a totalQuery of only white space", "invalid-total-query", func(slo *slov1alpha1.ServiceLevelObjective) {
			slo.Spec.SLI.Events.TotalQuery = "\t"
		}, "sli.events.totalQuery must not be empty"),
	)

	It("keeps the rule groups of the last valid spec when the spec becomes invalid", func() {
		createSLO(newSLO("changes", nil))
		reconcile("changes")
		reportReady("changes-fast")
		reportReady("changes-slow")
		stored := reconcile("changes")
		groups := ruleGroups("changes")

		stored.Spec.SLI.Events.TotalQuery = " "
		Expect(k8sClient.Update(ctx, stored)).To(Succeed())
		stored = reconcile("changes")

		Expect(stored.Generation).To(Equal(int64(2)))
		Expect(stored.Status.Conditions).To(ConsistOf(
			condition("Ready", 2, metav1.ConditionFalse, "InvalidSpec", "sli.events.totalQuery must not be empty"),
			condition("RulesReady", 1, metav1.ConditionTrue, "RuleGroupsReady", readyMessage),
		))
		Expect(stored.Status.ObservedGeneration).To(Equal(int64(2)))
		Expect(stored.Status.RuleGroupIDs).To(HaveExactElements(azureID("changes-fast"), azureID("changes-slow")))
		Expect(ruleGroups("changes")).To(Equal(groups))

		stored.Spec.SLI.Events.TotalQuery = totalQuery
		Expect(k8sClient.Update(ctx, stored)).To(Succeed())
		expectState(reconcile("changes"), metav1.ConditionTrue, "RuleGroupsReady", readyMessage,
			azureID("changes-fast"), azureID("changes-slow"))
	})

	It("does not take a rule group that it does not control", func() {
		createSLO(newSLO("foreign", nil))
		foreign := &alertsv1.PrometheusRuleGroup{
			ObjectMeta: metav1.ObjectMeta{Name: "foreign-slow", Namespace: testNamespace},
			Spec: alertsv1.PrometheusRuleGroup_Spec{
				AzureName:        "by-hand",
				Location:         ptr.To("norwayeast"),
				Owner:            &genruntime.KnownResourceReference{ARMID: resourceGroupID},
				Rules:            []alertsv1.PrometheusRule{{Expression: ptr.To("vector(1)")}},
				ScopesReferences: []genruntime.ResourceReference{{ARMID: workspaceID}},
			},
		}
		Expect(k8sClient.Create(ctx, foreign)).To(Succeed())
		foreign = ruleGroup("foreign-slow")

		stored, err := tryReconcile("foreign")
		message := "cannot write PrometheusRuleGroup foreign-slow: it exists, and this ServiceLevelObjective does not control it. " +
			"Someone created it by hand, or ASO still deletes it for an earlier ServiceLevelObjective"
		Expect(err).To(MatchError(message))
		expectState(stored, metav1.ConditionFalse, "ApplyFailed", message)
		Expect(ruleGroup("foreign-slow")).To(Equal(foreign))
	})

	It("reports an ASO resource that the API server refuses, in a message that fits the status", func() {
		reconciler.Client = interceptor.NewClient(k8sClient, interceptor.Funcs{
			Create: func(context.Context, client.WithWatch, client.Object, ...client.CreateOption) error {
				return apierrors.NewBadRequest(strings.Repeat("å", 40000))
			},
		})
		createSLO(newSLO("refused", nil))

		stored, err := tryReconcile("refused")
		Expect(err).To(MatchError(apierrors.IsBadRequest, "IsBadRequest"))
		ready := meta.FindStatusCondition(stored.Status.Conditions, "Ready")
		Expect(ready).To(HaveValue(SatisfyAll(HaveField("Status", metav1.ConditionFalse), HaveField("Reason", "ApplyFailed"))))
		Expect(ready.Message).To(HavePrefix("cannot write PrometheusRuleGroup refused-fast: å"))
		Expect(ready.Message).To(HaveSuffix("å"))
		Expect(len(ready.Message)).To(BeNumerically("<=", 4096))
	})

	It("keeps the Azure IDs when it cannot change a rule group", func() {
		createSLO(newSLO("refused-change", nil))
		reconcile("refused-change")
		reportReady("refused-change-fast")
		reportReady("refused-change-slow")
		stored := reconcile("refused-change")

		reconciler.Client = interceptor.NewClient(k8sClient, interceptor.Funcs{
			Patch: func(context.Context, client.WithWatch, client.Object, client.Patch, ...client.PatchOption) error {
				return apierrors.NewBadRequest("refused")
			},
		})
		stored.Spec.Objective = "99.5"
		Expect(k8sClient.Update(ctx, stored)).To(Succeed())
		stored, err := tryReconcile("refused-change")

		Expect(err).To(MatchError(apierrors.IsBadRequest, "IsBadRequest"))
		expectState(stored, metav1.ConditionFalse, "ApplyFailed", "cannot write PrometheusRuleGroup refused-change-fast: refused",
			azureID("refused-change-fast"), azureID("refused-change-slow"))
	})

	It("does not change the status when only the cache is old", func() {
		createSLO(newSLO("old-cache", nil))
		before := reconcile("old-cache")

		reconciler.Client = interceptor.NewClient(k8sClient, interceptor.Funcs{
			Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
				if _, ok := obj.(*alertsv1.PrometheusRuleGroup); ok {
					return apierrors.NewNotFound(schema.GroupResource{Resource: "prometheusrulegroups"}, key.Name)
				}
				return c.Get(ctx, key, obj, opts...)
			},
		})
		stored, err := tryReconcile("old-cache")
		Expect(err).To(MatchError(apierrors.IsAlreadyExists, "IsAlreadyExists"))
		Expect(stored).To(Equal(before))
	})

	It("does not change a rule group that replaced the one in the cache", func() {
		createSLO(newSLO("replaced", nil))
		stored := reconcile("replaced")
		cached := ruleGroup("replaced-fast")
		Expect(k8sClient.Delete(ctx, cached)).To(Succeed())
		Expect(k8sClient.Create(ctx, &alertsv1.PrometheusRuleGroup{
			ObjectMeta: metav1.ObjectMeta{Name: "replaced-fast", Namespace: testNamespace},
			Spec:       *cached.Spec.DeepCopy(),
		})).To(Succeed())
		replacement := ruleGroup("replaced-fast")

		reconciler.Client = interceptor.NewClient(k8sClient, interceptor.Funcs{
			Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
				if group, ok := obj.(*alertsv1.PrometheusRuleGroup); ok && key.Name == "replaced-fast" {
					cached.DeepCopyInto(group)
					return nil
				}
				return c.Get(ctx, key, obj, opts...)
			},
		})
		stored.Spec.Objective = "99.5"
		Expect(k8sClient.Update(ctx, stored)).To(Succeed())
		before := storedSLO("replaced")
		stored, err := tryReconcile("replaced")

		Expect(err).To(MatchError(apierrors.IsConflict, "IsConflict"))
		Expect(stored).To(Equal(before))
		Expect(ruleGroup("replaced-fast")).To(Equal(replacement))
	})

	It("does not create rule groups for a ServiceLevelObjective that waits for its delete", func() {
		slo := newSLO("deleted", func(slo *slov1alpha1.ServiceLevelObjective) {
			slo.Finalizers = []string{"example.com/test"}
		})
		Expect(k8sClient.Create(ctx, slo)).To(Succeed())
		Expect(k8sClient.Delete(ctx, slo)).To(Succeed())
		DeferCleanup(func() {
			stored := storedSLO("deleted")
			stored.Finalizers = nil
			Expect(k8sClient.Update(ctx, stored)).To(Succeed())
		})

		reconcile("deleted")
		expectNoRuleGroups()
	})

	It("returns cleanly for a ServiceLevelObjective that no longer exists", func() {
		_, err := reconciler.Reconcile(ctx, ctrl.Request{
			NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "missing"},
		})
		Expect(err).NotTo(HaveOccurred())
	})

	It("reconciles again in a manager when ASO reports, when the status is wrong and when a rule group is deleted", func() {
		mgr, err := ctrl.NewManager(cfg, ctrl.Options{
			Scheme:  k8sClient.Scheme(),
			Metrics: metricsserver.Options{BindAddress: "0"},
			Cache:   cache.Options{DefaultNamespaces: map[string]cache.Config{testNamespace: {}}},
		})
		Expect(err).NotTo(HaveOccurred())
		Expect((&ServiceLevelObjectiveReconciler{
			Client: mgr.GetClient(), Scheme: mgr.GetScheme(), Config: testConfig,
		}).SetupWithManager(mgr)).To(Succeed())
		managerCtx, stop := context.WithCancel(ctx)
		stopped := make(chan error, 1)
		go func() { stopped <- mgr.Start(managerCtx) }()

		createSLO(newSLO("watched", nil))
		// Cleanup runs in reverse order, so the manager stops before the
		// test deletes the rule groups.
		DeferCleanup(func() {
			stop()
			Eventually(stopped, "10s").Should(Receive(Succeed()))
		})
		status := func(g Gomega) metav1.ConditionStatus {
			stored := &slov1alpha1.ServiceLevelObjective{}
			g.Expect(k8sClient.Get(ctx, types.NamespacedName{Namespace: testNamespace, Name: "watched"}, stored)).To(Succeed())
			ready := meta.FindStatusCondition(stored.Status.Conditions, "Ready")
			g.Expect(ready).NotTo(BeNil())
			return ready.Status
		}

		Eventually(status, "10s").Should(Equal(metav1.ConditionUnknown))
		reportReady("watched-fast")
		reportReady("watched-slow")
		Eventually(status, "10s").Should(Equal(metav1.ConditionTrue))

		// A reconcile with an old cache can write a wrong status.
		wrong := storedSLO("watched")
		wrong.Status.Conditions[0].Status = metav1.ConditionFalse
		wrong.Status.Conditions[1].Status = metav1.ConditionFalse
		Expect(k8sClient.Status().Update(ctx, wrong)).To(Succeed())
		Eventually(status, "10s").Should(Equal(metav1.ConditionTrue))

		Expect(k8sClient.Delete(ctx, ruleGroup("watched-slow"))).To(Succeed())
		Eventually(status, "10s").Should(Equal(metav1.ConditionUnknown))
		Expect(ruleGroup("watched-slow").Spec.Rules).To(HaveLen(4))
	})
})
