package controller

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	policyv1alpha1 "github.com/linkerd/linkerd2/controller/gen/apis/policy/v1alpha1"
	valkeyv1alpha1 "github.com/valkey-io/valkey-operator/api/v1alpha1"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/yaml"
	"k8s.io/utils/ptr"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	cachev1alpha1 "github.com/Altinn/altinn-platform/services/dis-cache-operator/api/v1alpha1"
	cachepkg "github.com/Altinn/altinn-platform/services/dis-cache-operator/internal/cache"
)

const valkeyClusterCRD = "valkeyclusters.valkey.io"

// crdChangeTimeout is how long a spec waits for the API server to serve a
// changed CRD schema or its validation rules.
const crdChangeTimeout = 30 * time.Second

// valkeyOperatorPodLabels are the labels of the valkey-operator pods and the
// selector of their Deployment.
var valkeyOperatorPodLabels = map[string]string{"app.kubernetes.io/name": "valkey-operator"}

// installValkeyOperator creates the valkey-operator Deployment as the Helm
// chart labels it, at v0.10.0 and rolled out, with its one pod.
func installValkeyOperator() {
	Expect(k8sClient.Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: cachepkg.OperatorNamespace}})).To(Succeed())
	labels := valkeyOperatorPodLabels
	deployment := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: valkeyOperatorDeployment, Namespace: cachepkg.OperatorNamespace, Labels: labels},
		Spec: appsv1.DeploymentSpec{
			Replicas: ptr.To(int32(1)),
			Selector: &metav1.LabelSelector{MatchLabels: labels},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: labels},
				Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: "manager", Image: "valkey-operator"}}},
			},
		},
	}
	Expect(k8sClient.Create(ctx, deployment)).To(Succeed())
	setValkeyOperator("v0.10.0", true)
	createValkeyOperatorPod("valkey-operator-current", nil)
}

// createValkeyOperatorPod creates a pod of the valkey-operator Deployment.
func createValkeyOperatorPod(name string, finalizers []string) *corev1.Pod {
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name: name, Namespace: cachepkg.OperatorNamespace, Labels: valkeyOperatorPodLabels, Finalizers: finalizers,
		},
		Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "manager", Image: "valkey-operator"}}},
	}
	ExpectWithOffset(1, k8sClient.Create(ctx, pod)).To(Succeed())

	return pod
}

// setValkeyOperator sets the version label of the valkey-operator Deployment
// and whether its rollout is complete.
func setValkeyOperator(version string, rolledOut bool) {
	var deployment appsv1.Deployment
	key := types.NamespacedName{Namespace: cachepkg.OperatorNamespace, Name: valkeyOperatorDeployment}
	Expect(k8sClient.Get(ctx, key, &deployment)).To(Succeed())
	deployment.Labels[valkeyOperatorVersionLabel] = version
	Expect(k8sClient.Update(ctx, &deployment)).To(Succeed())

	deployment.Status = appsv1.DeploymentStatus{
		ObservedGeneration: deployment.Generation, Replicas: 1, UpdatedReplicas: 1, AvailableReplicas: 1, ReadyReplicas: 1,
	}
	if !rolledOut {
		deployment.Status.Replicas, deployment.Status.UpdatedReplicas = 2, 1
	}
	Expect(k8sClient.Status().Update(ctx, &deployment)).To(Succeed())
}

// legacyUsers returns spec.users as the operator before spec.acl.users
// stored it: the CRD defaults enabled, nopass, and resetpass, and the Go
// structs send empty objects.
func legacyUsers(cache *cachev1alpha1.Cache, keys ...string) []any {
	if len(keys) == 0 {
		keys = []string{cachepkg.AuthSecretPasswordKey}
	}

	return []any{
		map[string]any{
			"name": "default", "enabled": true, "nopass": false, "resetpass": true,
			"passwordSecret": map[string]any{},
			"commands":       map[string]any{"deny": []any{"@all"}},
			"keys":           map[string]any{},
			"channels":       map[string]any{},
		},
		map[string]any{
			"name": cachepkg.AuthUsername, "enabled": true, "nopass": false, "resetpass": false,
			"passwordSecret": map[string]any{"name": cachepkg.AuthSecretName(cache), "keys": toAny(keys)},
			"commands":       map[string]any{"allow": []any{"@all"}, "deny": []any{"@admin", "@dangerous"}},
			"keys":           map[string]any{"readWrite": []any{"*"}},
			"channels":       map[string]any{"patterns": []any{"*"}},
		},
	}
}

func toAny(values []string) []any {
	out := make([]any, len(values))
	for i, v := range values {
		out[i] = v
	}

	return out
}

// legacySpecFields returns the deprecated spec fields that the stored
// ValkeyCluster of a Cache still has.
func legacySpecFields(name string) []string {
	cluster := &unstructured.Unstructured{}
	cluster.SetGroupVersionKind(valkeyv1alpha1.GroupVersion.WithKind("ValkeyCluster"))
	ExpectWithOffset(1, k8sClient.Get(ctx, types.NamespacedName{Namespace: testNamespace, Name: name}, cluster)).To(Succeed())
	var fields []string
	for _, field := range []string{"users", "replicas"} {
		if _, found, _ := unstructured.NestedFieldNoCopy(cluster.Object, "spec", field); found {
			fields = append(fields, field)
		}
	}

	return fields
}

// storeLegacyValkeyCluster stores the ValkeyCluster of a Cache with spec.users
// and spec.replicas. The CRD rejects a new value in either field, so the rules
// are off during the write, as in the CRD before v0.10.0. The function waits
// until the API server enforces the rules again: the stored object is one it
// now accepts only unchanged.
func storeLegacyValkeyCluster(cache *cachev1alpha1.Cache, replicas int64, users []any) {
	setRules := func(rules []apiextensionsv1.ValidationRule) {
		Eventually(func() error {
			var crd apiextensionsv1.CustomResourceDefinition
			if err := k8sClient.Get(ctx, types.NamespacedName{Name: valkeyClusterCRD}, &crd); err != nil {
				return err
			}
			spec := crd.Spec.Versions[0].Schema.OpenAPIV3Schema.Properties["spec"]
			spec.XValidations = rules
			crd.Spec.Versions[0].Schema.OpenAPIV3Schema.Properties["spec"] = spec
			return k8sClient.Update(ctx, &crd)
		}, crdChangeTimeout).Should(Succeed())
	}
	var crd apiextensionsv1.CustomResourceDefinition
	Expect(k8sClient.Get(ctx, types.NamespacedName{Name: valkeyClusterCRD}, &crd)).To(Succeed())
	original := crd.Spec.Versions[0].Schema.OpenAPIV3Schema.Properties["spec"].XValidations
	relaxed := slices.DeleteFunc(slices.Clone(original), func(rule apiextensionsv1.ValidationRule) bool {
		return strings.Contains(rule.Message, "is deprecated and cannot be added or changed")
	})
	Expect(relaxed).To(HaveLen(len(original) - 2))

	DeferCleanup(func() { setRules(original) })
	setRules(relaxed)
	Eventually(func() error { return applyLegacyValkeyCluster(cache, replicas, users) }, crdChangeTimeout).Should(Succeed())
	setRules(original)
	Eventually(func() error {
		return applyLegacyValkeyCluster(cache, replicas+1, users, client.DryRunAll)
	}, crdChangeTimeout).Should(MatchError(ContainSubstring("is deprecated")))
}

// applyLegacyValkeyCluster writes the ValkeyCluster of a Cache as the
// operator before spec.acl.users wrote it: with spec.users and spec.replicas,
// under the same field manager.
func applyLegacyValkeyCluster(cache *cachev1alpha1.Cache, replicas int64, users []any, opts ...client.ApplyOption) error {
	cluster := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "valkey.io/v1alpha1",
		"kind":       "ValkeyCluster",
		"metadata":   map[string]any{"name": cache.Name, "namespace": cache.Namespace},
		"spec":       map[string]any{"shards": int64(1), "replicas": replicas, "users": users},
	}}
	if err := controllerutil.SetControllerReference(cache, cluster, k8sClient.Scheme()); err != nil {
		return err
	}
	opts = append([]client.ApplyOption{client.FieldOwner(fieldOwner), client.ForceOwnership}, opts...)

	return k8sClient.Apply(ctx, client.ApplyConfigurationFromUnstructured(cluster), opts...)
}

// useOldValkeyClusterCRD serves the ValkeyCluster CRD of an older
// valkey-operator until the spec ends: the one in VALKEY_OLD_CRD_DIR, which
// make test sets, or else the v0.5.0 one in bin.
func useOldValkeyClusterCRD() {
	dir := os.Getenv("VALKEY_OLD_CRD_DIR")
	if dir == "" {
		dir = filepath.Join("..", "..", "bin", "valkey-crds-v0.5.0")
	}
	raw, err := os.ReadFile(filepath.Join(dir, "valkey.io_valkeyclusters.yaml"))
	Expect(err).NotTo(HaveOccurred())
	var old apiextensionsv1.CustomResourceDefinition
	Expect(yaml.Unmarshal(raw, &old)).To(Succeed())

	var crd apiextensionsv1.CustomResourceDefinition
	Expect(k8sClient.Get(ctx, types.NamespacedName{Name: valkeyClusterCRD}, &crd)).To(Succeed())
	current := crd.Spec.DeepCopy()
	setSpec := func(spec apiextensionsv1.CustomResourceDefinitionSpec, declaresACL bool) {
		Eventually(func() error {
			var crd apiextensionsv1.CustomResourceDefinition
			if err := k8sClient.Get(ctx, types.NamespacedName{Name: valkeyClusterCRD}, &crd); err != nil {
				return err
			}
			crd.Spec = spec
			return k8sClient.Update(ctx, &crd)
		}, crdChangeTimeout).Should(Succeed())
		probe := &unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "valkey.io/v1alpha1",
			"kind":       "ValkeyCluster",
			"metadata":   map[string]any{"name": "crd-probe", "namespace": testNamespace},
			"spec":       map[string]any{"shards": int64(1), "acl": map[string]any{}},
		}}
		Eventually(func() bool {
			err := k8sClient.Apply(ctx, client.ApplyConfigurationFromUnstructured(probe.DeepCopy()),
				client.FieldOwner("crd-probe"), client.DryRunAll)
			return err == nil || !strings.Contains(err.Error(), "field not declared in schema")
		}, crdChangeTimeout).Should(Equal(declaresACL))
	}

	DeferCleanup(func() { setSpec(*current, true) })
	setSpec(old.Spec, false)
}

// createValkeyPod creates a pod of the Valkey cluster of a Cache, with or
// without the annotation of the linkerd proxy injector, and with the given
// pod IPs.
func createValkeyPod(cache *cachev1alpha1.Cache, name string, meshed bool, podIPs ...string) *corev1.Pod {
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name: name, Namespace: cache.Namespace,
			Labels: map[string]string{cachepkg.ValkeyClusterLabel: cachepkg.ValkeyClusterName(cache)},
		},
		Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "valkey-server", Image: "valkey"}}},
	}
	if meshed {
		pod.Annotations = map[string]string{cachepkg.MeshProxyAnnotation: "edge-26.4.1"}
	}
	Expect(k8sClient.Create(ctx, pod)).To(Succeed())
	DeferCleanup(func() { Expect(client.IgnoreNotFound(k8sClient.Delete(ctx, pod))).To(Succeed()) })
	if len(podIPs) > 0 {
		setPodIPs(pod, podIPs...)
	}

	return pod
}

// setPodIPs sets the pod IPs as the kubelet reports them.
func setPodIPs(pod *corev1.Pod, podIPs ...string) {
	pod.Status.PodIP = podIPs[0]
	pod.Status.PodIPs = nil
	for _, ip := range podIPs {
		pod.Status.PodIPs = append(pod.Status.PodIPs, corev1.PodIP{IP: ip})
	}
	ExpectWithOffset(1, k8sClient.Status().Update(ctx, pod)).To(Succeed())
}

// networksOf returns the networks a NetworkAuthentication admits.
func networksOf(authentication *policyv1alpha1.NetworkAuthentication) []string {
	networks := make([]string, 0, len(authentication.Spec.Networks))
	for _, network := range authentication.Spec.Networks {
		networks = append(networks, network.Cidr)
	}

	return networks
}

func notFound(name string, obj client.Object) bool {
	err := k8sClient.Get(ctx, types.NamespacedName{Namespace: testNamespace, Name: name}, obj)

	return apierrors.IsNotFound(err)
}

var _ = Describe("Cache reconciler against an older valkey-operator", Serial, func() {
	It("does not create a ValkeyCluster while the valkey-operator is older than v0.10.0", func() {
		setValkeyOperator("v0.5.0", true)
		DeferCleanup(func() { setValkeyOperator("v0.10.0", true) })
		cache := newCache("cache-old-operator", nil)
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })

		result := reconcileWith(newReconciler(), "cache-old-operator")

		Expect(result.RequeueAfter).To(Equal(upstreamRecheckInterval))
		Expect(notFound("cache-old-operator", &valkeyv1alpha1.ValkeyCluster{})).To(BeTrue())
		ready := readyOf(getCache("cache-old-operator"))
		Expect(ready.Reason).To(Equal(ReasonUpstreamSpecMismatch))
		Expect(ready.Message).To(ContainSubstring(`version "v0.5.0"`))

		setValkeyOperator("v0.10.0", true)
		reconcile("cache-old-operator")
		Expect(getValkeyCluster("cache-old-operator").Spec.ACL).NotTo(BeNil())
	})

	It("does not move a ValkeyCluster to spec.acl.users while the older valkey-operator still runs", func() {
		cache := newCache("cache-rolling-operator", nil)
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })
		storeLegacyValkeyCluster(getCache("cache-rolling-operator"), 1, legacyUsers(cache))
		setValkeyOperator("v0.10.0", false)
		DeferCleanup(func() { setValkeyOperator("v0.10.0", true) })

		result := reconcileWith(newReconciler(), "cache-rolling-operator")

		Expect(result.RequeueAfter).To(Equal(upstreamRecheckInterval))
		Expect(legacySpecFields("cache-rolling-operator")).To(ConsistOf("users", "replicas"))
		Expect(readyOf(getCache("cache-rolling-operator")).Message).To(ContainSubstring("previous version"))
	})

	It("keeps PasswordRotated pending while the gate blocks the removal of the previous password", func() {
		now := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
		r := rotationReconciler(&now)
		cache := newCache("cache-rotate-blocked", nil)
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })
		reconcileWith(r, "cache-rotate-blocked")

		// The period of a rotation, with the ValkeyCluster still in the
		// format of the previous operator.
		secret := getSecret(cachepkg.AuthSecretName(cache))
		secret.Data[cachepkg.AuthSecretPreviousPasswordKey] = []byte("old-password")
		secret.Annotations[cachepkg.RotationStepAnnotation] = cachepkg.RotationStepReplaced
		Expect(k8sClient.Update(ctx, secret)).To(Succeed())
		withStatus := getCache("cache-rotate-blocked")
		meta.SetStatusCondition(&withStatus.Status.Conditions, metav1.Condition{
			Type: string(cachev1alpha1.ConditionPasswordRotated), Status: metav1.ConditionFalse,
			Reason: ReasonPreviousPasswordValid, Message: "in the period",
		})
		withStatus.Status.PasswordRotation = &cachev1alpha1.PasswordRotationStatus{
			LastRotatedAt: &metav1.Time{Time: now}, PreviousValidUntil: &metav1.Time{Time: now.Add(time.Hour)},
		}
		Expect(k8sClient.Status().Update(ctx, withStatus)).To(Succeed())
		Expect(k8sClient.Delete(ctx, getValkeyCluster("cache-rotate-blocked"))).To(Succeed())
		Eventually(func() bool {
			return notFound("cache-rotate-blocked", &valkeyv1alpha1.ValkeyCluster{})
		}).Should(BeTrue())
		storeLegacyValkeyCluster(getCache("cache-rotate-blocked"), 1,
			legacyUsers(cache, cachepkg.AuthSecretPasswordKey, cachepkg.AuthSecretPreviousPasswordKey))
		setValkeyOperator("v0.10.0", false)
		DeferCleanup(func() { setValkeyOperator("v0.10.0", true) })

		now = now.Add(time.Hour)
		result := reconcileWith(r, "cache-rotate-blocked")

		Expect(result.RequeueAfter).To(Equal(upstreamRecheckInterval))
		blocked := getCache("cache-rotate-blocked")
		cond := rotatedOf(blocked)
		Expect(cond.Status).To(Equal(metav1.ConditionFalse))
		Expect(cond.Reason).To(Equal(ReasonRemovingPreviousPassword))
		Expect(blocked.Status.PasswordRotation.PreviousValidUntil).NotTo(BeNil())
		Expect(getSecret(secret.Name).Data).To(HaveKey(cachepkg.AuthSecretPreviousPasswordKey))
		Expect(legacySpecFields("cache-rotate-blocked")).To(ConsistOf("users", "replicas"))

		setValkeyOperator("v0.10.0", true)
		reconcileWith(r, "cache-rotate-blocked")

		done := getCache("cache-rotate-blocked")
		Expect(rotatedOf(done).Status).To(Equal(metav1.ConditionTrue))
		Expect(rotatedOf(done).Reason).To(Equal(ReasonRotated))
		Expect(done.Status.PasswordRotation.PreviousValidUntil).To(BeNil())
		Expect(getSecret(secret.Name).Data).NotTo(HaveKey(cachepkg.AuthSecretPreviousPasswordKey))
		Expect(getValkeyCluster("cache-rotate-blocked").Spec.ACL.Users[1].Password.Secret.Keys).To(Equal([]string{cachepkg.AuthSecretPasswordKey}))
	})

	It("waits for a terminating valkey-operator pod when the Deployment reports no terminating count", func() {
		cache := newCache("cache-terminating-operator", nil)
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })
		old := createValkeyOperatorPod("valkey-operator-old", []string{"test.dis.altinn.cloud/hold"})
		Expect(k8sClient.Delete(ctx, old)).To(Succeed())
		release := func() {
			var pod corev1.Pod
			if err := k8sClient.Get(ctx, client.ObjectKeyFromObject(old), &pod); err != nil {
				Expect(apierrors.IsNotFound(err)).To(BeTrue())
				return
			}
			pod.Finalizers = nil
			Expect(k8sClient.Update(ctx, &pod)).To(Succeed())
		}
		DeferCleanup(release)

		result := reconcileWith(newReconciler(), "cache-terminating-operator")

		Expect(result.RequeueAfter).To(Equal(upstreamRecheckInterval))
		Expect(notFound("cache-terminating-operator", &valkeyv1alpha1.ValkeyCluster{})).To(BeTrue())
		Expect(readyOf(getCache("cache-terminating-operator")).Message).To(ContainSubstring("terminating pod"))

		release()
		Eventually(func() bool {
			return apierrors.IsNotFound(k8sClient.Get(ctx, client.ObjectKeyFromObject(old), &corev1.Pod{}))
		}).Should(BeTrue())
		reconcile("cache-terminating-operator")
		Expect(getValkeyCluster("cache-terminating-operator").Spec.ACL).NotTo(BeNil())
	})

	It("reports UpstreamSpecMismatch and writes nothing when the ValkeyCluster CRD is from v0.5.0", func() {
		cache := newCache("cache-old-crd", nil)
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })
		useOldValkeyClusterCRD()

		_, err := newReconciler().Reconcile(ctx, ctrl.Request{
			NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "cache-old-crd"},
		})

		Expect(err).To(MatchError(ContainSubstring("field not declared in schema")))
		Expect(notFound("cache-old-crd", &valkeyv1alpha1.ValkeyCluster{})).To(BeTrue())
		ready := readyOf(getCache("cache-old-crd"))
		Expect(ready.Reason).To(Equal(ReasonUpstreamSpecMismatch))
		Expect(ready.Message).To(ContainSubstring("v0.10.0 or later"))
	})
})

var _ = Describe("Cache reconciler moving a ValkeyCluster off spec.users", Serial, func() {
	It("moves a ValkeyCluster as the previous operator stored it, in one update", func() {
		cache := newCache("cache-legacy", func(c *cachev1alpha1.Cache) { c.Spec.Size = cachev1alpha1.CacheSizeLarge })
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })
		storeLegacyValkeyCluster(getCache("cache-legacy"), 1, legacyUsers(cache))

		reconcile("cache-legacy")

		Expect(legacySpecFields("cache-legacy")).To(BeEmpty())
		cluster := getValkeyCluster("cache-legacy")
		Expect(cluster.Generation).To(Equal(int64(2)))
		Expect(cluster.Spec.ReplicasPerShard).To(Equal(int32(1)), "the move keeps the stored count")
		Expect(cluster.Spec.ACL.Users).To(HaveLen(2))
		Expect(cluster.Spec.ACL.Users[0].State).To(Equal(valkeyv1alpha1.ACLUserStateDisabled))
		Expect(cluster.Spec.PodMetadata.Annotations).To(HaveKeyWithValue("linkerd.io/inject", "enabled"))
		Expect(readyOf(getCache("cache-legacy")).Reason).NotTo(Equal(ReasonUpstreamSpecMismatch))

		reconcile("cache-legacy")
		Expect(getValkeyCluster("cache-legacy").Spec.ReplicasPerShard).To(Equal(int32(2)))
	})

	It("keeps all three password keys when it moves a ValkeyCluster with a staged password", func() {
		now := time.Date(2026, 12, 17, 8, 0, 0, 0, time.UTC)
		r := rotationReconciler(&now)
		cache := newCache("cache-legacy-staged", nil)
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })
		reconcileWith(r, "cache-legacy-staged")
		first := getSecret(cachepkg.AuthSecretName(cache)).Data[cachepkg.AuthSecretPasswordKey]
		aclApplied("cache-legacy-staged", "0-0", metav1.ConditionTrue, now.Add(-time.Hour))
		requestRotation("cache-legacy-staged", now)
		reconcileWith(r, "cache-legacy-staged")
		keys := []string{cachepkg.AuthSecretPasswordKey, cachepkg.AuthSecretPreviousPasswordKey, cachepkg.AuthSecretNextPasswordKey}
		Expect(getValkeyCluster("cache-legacy-staged").Spec.ACL.Users[1].Password.Secret.Keys).To(Equal(keys))

		// The previous operator staged the same password with spec.users.
		Expect(k8sClient.Delete(ctx, getValkeyCluster("cache-legacy-staged"))).To(Succeed())
		Eventually(func() bool {
			return notFound("cache-legacy-staged", &valkeyv1alpha1.ValkeyCluster{})
		}).Should(BeTrue())
		storeLegacyValkeyCluster(getCache("cache-legacy-staged"), 1, legacyUsers(cache, keys...))

		reconcileWith(r, "cache-legacy-staged")

		Expect(legacySpecFields("cache-legacy-staged")).To(BeEmpty())
		Expect(getValkeyCluster("cache-legacy-staged").Spec.ACL.Users[1].Password.Secret.Keys).To(Equal(keys))
		staged := getSecret(cachepkg.AuthSecretName(cache))
		Expect(staged.Data[cachepkg.AuthSecretPasswordKey]).To(Equal(first), "the move does not promote")

		markClusterProcessed("cache-legacy-staged")
		now = now.Add(time.Minute)
		aclApplied("cache-legacy-staged", "0-0", metav1.ConditionTrue, now)
		reconcileWith(r, "cache-legacy-staged")
		Expect(getSecret(staged.Name).Data[cachepkg.AuthSecretPasswordKey]).To(Equal(staged.Data[cachepkg.AuthSecretNextPasswordKey]))
	})
})

var _ = Describe("Cache reconciler while the Valkey pods roll into the mesh", func() {
	It("opens the bus port to the pod IPs of the pods without a proxy until every pod has one", func() {
		cache := newCache("cache-mesh-roll", nil)
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })
		primary := createValkeyPod(cache, "valkey-cache-mesh-roll-0-0-0", false, "10.240.0.10", "fd10:59f0:8c79:240::a")
		replica := createValkeyPod(cache, "valkey-cache-mesh-roll-0-1-0", false, "10.240.0.11")

		reconcile("cache-mesh-roll")

		var authentication policyv1alpha1.NetworkAuthentication
		mustGet(cachepkg.PodNetworkAuthenticationName(cache), &authentication)
		Expect(metav1.IsControlledBy(&authentication, getCache("cache-mesh-roll"))).To(BeTrue())
		Expect(networksOf(&authentication)).To(Equal([]string{"10.240.0.10/32", "10.240.0.11/32", "fd10:59f0:8c79:240::a/128"}))
		var policy policyv1alpha1.AuthorizationPolicy
		mustGet(cachepkg.UnmeshedBusPolicyName(cache), &policy)
		Expect(metav1.IsControlledBy(&policy, getCache("cache-mesh-roll"))).To(BeTrue())
		Expect(string(policy.Spec.TargetRef.Name)).To(Equal(cachepkg.BusServerName(cache)))

		// The replica rolls first: one pod with a proxy, one without.
		Expect(k8sClient.Delete(ctx, replica)).To(Succeed())
		createValkeyPod(cache, "valkey-cache-mesh-roll-0-1-1", true, "10.240.0.12")
		reconcile("cache-mesh-roll")
		mustGet(cachepkg.UnmeshedBusPolicyName(cache), &policy)
		mustGet(cachepkg.PodNetworkAuthenticationName(cache), &authentication)
		Expect(networksOf(&authentication)).To(Equal([]string{"10.240.0.10/32", "fd10:59f0:8c79:240::a/128"}))

		Expect(k8sClient.Delete(ctx, primary)).To(Succeed())
		createValkeyPod(cache, "valkey-cache-mesh-roll-0-0-1", true, "10.240.0.13")
		reconcile("cache-mesh-roll")

		Expect(notFound(cachepkg.UnmeshedBusPolicyName(cache), &policyv1alpha1.AuthorizationPolicy{})).To(BeTrue())
		Expect(notFound(cachepkg.PodNetworkAuthenticationName(cache), &policyv1alpha1.NetworkAuthentication{})).To(BeTrue())
		var busPolicy policyv1alpha1.AuthorizationPolicy
		mustGet(cachepkg.BusServerName(cache), &busPolicy)
	})

	It("opens the bus port only once a pod without a proxy has an IP", func() {
		cache := newCache("cache-mesh-pending", nil)
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })
		createValkeyPod(cache, "valkey-cache-mesh-pending-0-0-0", true, "10.240.0.20")
		pending := createValkeyPod(cache, "valkey-cache-mesh-pending-0-1-0", false)

		reconcile("cache-mesh-pending")

		Expect(notFound(cachepkg.UnmeshedBusPolicyName(cache), &policyv1alpha1.AuthorizationPolicy{})).To(BeTrue())
		Expect(notFound(cachepkg.PodNetworkAuthenticationName(cache), &policyv1alpha1.NetworkAuthentication{})).To(BeTrue())

		setPodIPs(pending, "10.240.0.21")
		reconcile("cache-mesh-pending")

		var authentication policyv1alpha1.NetworkAuthentication
		mustGet(cachepkg.PodNetworkAuthenticationName(cache), &authentication)
		Expect(networksOf(&authentication)).To(Equal([]string{"10.240.0.21/32"}))
	})

	It("does not delete bus objects of the same names that the Cache does not control", func() {
		cache := newCache("cache-mesh-foreign", nil)
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })
		foreign := cachepkg.BuildUnmeshedBusPolicies(cache, []string{"10.240.9.9"})
		for _, obj := range []client.Object{foreign.Authentication, foreign.Policy} {
			Expect(k8sClient.Create(ctx, obj)).To(Succeed())
			DeferCleanup(func() { Expect(k8sClient.Delete(ctx, obj)).To(Succeed()) })
		}
		createValkeyPod(cache, "valkey-cache-mesh-foreign-0-0-0", true, "10.240.0.50")

		reconcile("cache-mesh-foreign")

		mustGet(cachepkg.PodNetworkAuthenticationName(cache), &policyv1alpha1.NetworkAuthentication{})
		mustGet(cachepkg.UnmeshedBusPolicyName(cache), &policyv1alpha1.AuthorizationPolicy{})
	})

	It("does not overwrite bus objects of the same names that the Cache does not control", func() {
		cache := newCache("cache-mesh-taken", nil)
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })
		foreign := cachepkg.BuildUnmeshedBusPolicies(cache, []string{"10.240.9.9"})
		Expect(k8sClient.Create(ctx, foreign.Authentication)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, foreign.Authentication)).To(Succeed()) })
		createValkeyPod(cache, "valkey-cache-mesh-taken-0-0-0", false, "10.240.0.60")

		_, err := newReconciler().Reconcile(ctx, ctrl.Request{
			NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "cache-mesh-taken"},
		})

		Expect(err).To(MatchError(errForeignObject))
		var authentication policyv1alpha1.NetworkAuthentication
		mustGet(cachepkg.PodNetworkAuthenticationName(cache), &authentication)
		Expect(networksOf(&authentication)).To(Equal([]string{"10.240.9.9/32"}))
		Expect(authentication.OwnerReferences).To(BeEmpty())
		Expect(notFound(cachepkg.UnmeshedBusPolicyName(cache), &policyv1alpha1.AuthorizationPolicy{})).To(BeTrue())
		ready := readyOf(getCache("cache-mesh-taken"))
		Expect(ready.Reason).To(Equal(ReasonForeignObject))
		Expect(ready.Message).To(ContainSubstring("NetworkAuthentication default/" + cachepkg.PodNetworkAuthenticationName(cache)))
	})

	It("does not open the bus port for a Cache whose pods start meshed", func() {
		cache := newCache("cache-mesh-new", nil)
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })

		reconcile("cache-mesh-new")
		createValkeyPod(cache, "valkey-cache-mesh-new-0-0-0", true, "10.240.0.30")
		reconcile("cache-mesh-new")

		Expect(notFound(cachepkg.UnmeshedBusPolicyName(cache), &policyv1alpha1.AuthorizationPolicy{})).To(BeTrue())
		Expect(notFound(cachepkg.PodNetworkAuthenticationName(cache), &policyv1alpha1.NetworkAuthentication{})).To(BeTrue())
	})
})

var _ = Describe("Cache name at the length limit", func() {
	It("creates the ValkeyCluster for the largest size", func() {
		name := strings.Repeat("l", cachev1alpha1.MaxCacheNameLength)
		cache := newCache(name, func(c *cachev1alpha1.Cache) { c.Spec.Size = cachev1alpha1.CacheSizeLarge })
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })

		reconcile(name)

		Expect(getValkeyCluster(name).Spec.ReplicasPerShard).To(Equal(cachepkg.ProfileFor(cachev1alpha1.CacheSizeLarge).Replicas))
		Expect(readyOf(getCache(name)).Reason).To(Equal(ReasonProvisioning))
	})
})

func TestRolledOut(t *testing.T) {
	t.Parallel()

	done := appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Generation: 2},
		Spec:       appsv1.DeploymentSpec{Replicas: ptr.To(int32(1))},
		Status:     appsv1.DeploymentStatus{ObservedGeneration: 2, Replicas: 1, UpdatedReplicas: 1, AvailableReplicas: 1},
	}
	if !rolledOut(&done) {
		t.Fatal("a Deployment with every pod on the current template must count as rolled out")
	}
	for name, change := range map[string]func(*appsv1.Deployment){
		"not observed":   func(d *appsv1.Deployment) { d.Status.ObservedGeneration = 1 },
		"old pod left":   func(d *appsv1.Deployment) { d.Status.Replicas = 2 },
		"new pod not up": func(d *appsv1.Deployment) { d.Status.UpdatedReplicas = 0 },
		"not available":  func(d *appsv1.Deployment) { d.Status.AvailableReplicas = 0 },
	} {
		deployment := done.DeepCopy()
		change(deployment)
		if rolledOut(deployment) {
			t.Errorf("%s: must not count as rolled out", name)
		}
	}
}

func TestTerminatingPodsLeftFromTheCount(t *testing.T) {
	t.Parallel()

	// A reported count decides without a pod list, so the reconciler needs
	// no reader here.
	r := &CacheReconciler{}
	for count, want := range map[int32]bool{0: false, 1: true} {
		deployment := &appsv1.Deployment{Status: appsv1.DeploymentStatus{TerminatingReplicas: ptr.To(count)}}
		got, err := r.terminatingPodsLeft(t.Context(), deployment)
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("%d terminating: want %v, got %v", count, want, got)
		}
	}
}
