package controller

import (
	"os"
	"path/filepath"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/yaml"
	"k8s.io/client-go/discovery"
	"k8s.io/utils/ptr"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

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
)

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
	var reconciler *ServiceLevelObjectiveReconciler

	BeforeEach(func() {
		reconciler = &ServiceLevelObjectiveReconciler{
			Client: k8sClient,
			Scheme: k8sClient.Scheme(),
			Config: config.OperatorConfig{ClusterName: "cluster-a", Environment: "test"},
		}
	})

	// reconcile runs one reconcile and returns the stored object.
	reconcile := func(name string) *slov1alpha1.ServiceLevelObjective {
		GinkgoHelper()
		key := types.NamespacedName{Namespace: testNamespace, Name: name}
		result, err := reconciler.Reconcile(ctx, ctrl.Request{NamespacedName: key})
		Expect(err).NotTo(HaveOccurred())
		Expect(result).To(Equal(ctrl.Result{}))

		stored := &slov1alpha1.ServiceLevelObjective{}
		Expect(k8sClient.Get(ctx, key, stored)).To(Succeed())

		return stored
	}

	expectReady := func(stored *slov1alpha1.ServiceLevelObjective, status metav1.ConditionStatus, reason, message string) {
		GinkgoHelper()
		Expect(stored.Status.Conditions).To(ConsistOf(SatisfyAll(
			HaveField("Type", "Ready"),
			HaveField("Status", status),
			HaveField("Reason", reason),
			HaveField("Message", message),
			HaveField("ObservedGeneration", stored.Generation),
		)))
		Expect(stored.Status.ObservedGeneration).To(Equal(stored.Generation))
		Expect(stored.Status.RuleGroupIDs).To(BeEmpty())
	}

	const validMessage = "the spec gives 20 recording rules in 2 rule groups, " +
		"but this version of the operator does not write rule groups to Azure"

	It("reports a valid ServiceLevelObjective as Ready=Unknown and claims no rule groups", func() {
		createSLO(newSLO("valid", nil))

		stored := reconcile("valid")
		expectReady(stored, metav1.ConditionUnknown, "RulesNotWritten", validMessage)
		Expect(meta.FindStatusCondition(stored.Status.Conditions, string(slov1alpha1.ConditionRulesReady))).To(BeNil())
	})

	DescribeTable("reports an invalid ServiceLevelObjective as Ready=False",
		func(name string, mutate func(*slov1alpha1.ServiceLevelObjective), message string) {
			createSLO(newSLO(name, mutate))

			expectReady(reconcile(name), metav1.ConditionFalse, "InvalidSpec", message)
		},
		Entry("the raw SLI form", "invalid-raw", useRawSLI, "sli.raw is not supported yet: use sli.events"),
		Entry("an errorQuery of only white space", "invalid-error-query", func(slo *slov1alpha1.ServiceLevelObjective) {
			slo.Spec.SLI.Events.ErrorQuery = " \n"
		}, "sli.events.errorQuery must not be empty"),
		Entry("a totalQuery of only white space", "invalid-total-query", func(slo *slov1alpha1.ServiceLevelObjective) {
			slo.Spec.SLI.Events.TotalQuery = "\t"
		}, "sli.events.totalQuery must not be empty"),
	)

	It("follows the spec from invalid to valid and back", func() {
		createSLO(newSLO("changes", useRawSLI))
		stored := reconcile("changes")
		expectReady(stored, metav1.ConditionFalse, "InvalidSpec", "sli.raw is not supported yet: use sli.events")

		stored.Spec.SLI = slov1alpha1.SLISpec{Events: &slov1alpha1.EventsSLISpec{ErrorQuery: errorQuery, TotalQuery: totalQuery}}
		Expect(k8sClient.Update(ctx, stored)).To(Succeed())
		stored = reconcile("changes")
		Expect(stored.Generation).To(Equal(int64(2)))
		expectReady(stored, metav1.ConditionUnknown, "RulesNotWritten", validMessage)

		stored.Spec.SLI.Events.TotalQuery = " "
		Expect(k8sClient.Update(ctx, stored)).To(Succeed())
		stored = reconcile("changes")
		Expect(stored.Generation).To(Equal(int64(3)))
		expectReady(stored, metav1.ConditionFalse, "InvalidSpec", "sli.events.totalQuery must not be empty")
	})

	It("does not write the status again when nothing changed", func() {
		createSLO(newSLO("stable", nil))

		first := reconcile("stable")
		second := reconcile("stable")
		Expect(second.ResourceVersion).To(Equal(first.ResourceVersion))
		Expect(second.Status).To(Equal(first.Status))
	})

	It("returns cleanly for a ServiceLevelObjective that no longer exists", func() {
		_, err := reconciler.Reconcile(ctx, ctrl.Request{
			NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "missing"},
		})
		Expect(err).NotTo(HaveOccurred())
	})
})
