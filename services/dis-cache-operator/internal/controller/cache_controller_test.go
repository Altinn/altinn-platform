package controller

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	policyv1alpha1 "github.com/linkerd/linkerd2/controller/gen/apis/policy/v1alpha1"
	serverv1beta3 "github.com/linkerd/linkerd2/controller/gen/apis/server/v1beta3"
	valkeyv1alpha1 "github.com/valkey-io/valkey-operator/api/v1alpha1"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	netv1 "k8s.io/api/networking/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/validation/field"
	utilyaml "k8s.io/apimachinery/pkg/util/yaml"
	"k8s.io/utils/ptr"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
	"sigs.k8s.io/controller-runtime/pkg/event"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"

	cachev1alpha1 "github.com/Altinn/altinn-platform/services/dis-cache-operator/api/v1alpha1"
	cachepkg "github.com/Altinn/altinn-platform/services/dis-cache-operator/internal/cache"
)

const testNamespace = "default"

func newCache(name string, mutate func(*cachev1alpha1.Cache)) *cachev1alpha1.Cache {
	cache := &cachev1alpha1.Cache{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: testNamespace},
	}
	if mutate != nil {
		mutate(cache)
	}

	return cache
}

func newReconciler() *CacheReconciler {
	return &CacheReconciler{
		Client:    k8sClient,
		APIReader: k8sClient,
		Scheme:    k8sClient.Scheme(),
		Images:    cachepkg.Images{Valkey: "registry.example/valkey:9"},
		Scraper:   cachepkg.Scraper{Namespace: "observability", ServiceAccount: "collector"},
	}
}

func reconcile(name string) {
	_, err := newReconciler().Reconcile(ctx, ctrl.Request{
		NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: name},
	})
	Expect(err).NotTo(HaveOccurred())
}

func getCache(name string) *cachev1alpha1.Cache {
	var cache cachev1alpha1.Cache
	Expect(k8sClient.Get(ctx, types.NamespacedName{Namespace: testNamespace, Name: name}, &cache)).To(Succeed())

	return &cache
}

func reconcileThrough(funcs interceptor.Funcs, name string) ctrl.Result {
	watchClient, err := client.NewWithWatch(cfg, client.Options{Scheme: k8sClient.Scheme()})
	Expect(err).NotTo(HaveOccurred())
	r := newReconciler()
	r.Client = interceptor.NewClient(watchClient, funcs)
	result, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: name}})
	Expect(err).NotTo(HaveOccurred())

	return result
}

func touchBusObject(name string, obj client.Object) {
	mustGet(name, obj)
	annotations := obj.GetAnnotations()
	if annotations == nil {
		annotations = map[string]string{}
	}
	annotations["example.com/touched"] = "true"
	obj.SetAnnotations(annotations)
	Expect(k8sClient.Update(ctx, obj)).To(Succeed())
}

func getValkeyCluster(name string) *valkeyv1alpha1.ValkeyCluster {
	var cluster valkeyv1alpha1.ValkeyCluster
	Expect(k8sClient.Get(ctx, types.NamespacedName{Namespace: testNamespace, Name: name}, &cluster)).To(Succeed())

	return &cluster
}

func getSecret(name string) *corev1.Secret {
	var secret corev1.Secret
	Expect(k8sClient.Get(ctx, types.NamespacedName{Namespace: testNamespace, Name: name}, &secret)).To(Succeed())

	return &secret
}

func getNetworkPolicy(name string) *netv1.NetworkPolicy {
	var policy netv1.NetworkPolicy
	Expect(k8sClient.Get(ctx, types.NamespacedName{Namespace: testNamespace, Name: name}, &policy)).To(Succeed())

	return &policy
}

func mustGet(name string, obj client.Object) {
	Expect(k8sClient.Get(ctx, types.NamespacedName{Namespace: testNamespace, Name: name}, obj)).To(Succeed())
}

func readyOf(cache *cachev1alpha1.Cache) *metav1.Condition {
	for i := range cache.Status.Conditions {
		if cache.Status.Conditions[i].Type == string(cachev1alpha1.ConditionReady) {
			return &cache.Status.Conditions[i]
		}
	}

	return nil
}

var _ = Describe("Cache CRD schema", func() {
	It("admits an empty-spec Cache and applies platform defaults", func() {
		cache := newCache("cache-defaults", nil)
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })

		stored := getCache("cache-defaults")
		Expect(stored.Spec.Size).To(Equal(cachev1alpha1.CacheSizeSmall))
		Expect(stored.Spec.EvictionPolicy).To(Equal(cachev1alpha1.CacheEvictionNoEviction))
		Expect(stored.Spec.Persistence).To(BeFalse())
	})

	It("rejects an unknown size value", func() {
		cache := newCache("cache-bad-size", func(c *cachev1alpha1.Cache) { c.Spec.Size = "gigantic" })
		Expect(k8sClient.Create(ctx, cache)).NotTo(Succeed())
	})

	It("rejects an unknown eviction policy", func() {
		cache := newCache("cache-bad-eviction", func(c *cachev1alpha1.Cache) { c.Spec.EvictionPolicy = "evict-everything" })
		Expect(k8sClient.Create(ctx, cache)).NotTo(Succeed())
	})

	It("admits a name at the length limit of the Valkey StatefulSet names", func() {
		cache := newCache(strings.Repeat("c", cachev1alpha1.MaxCacheNameLength), nil)
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })
	})

	It("rejects a name that makes the Valkey StatefulSet names too long", func() {
		cache := newCache(strings.Repeat("c", cachev1alpha1.MaxCacheNameLength+1), nil)
		Expect(k8sClient.Create(ctx, cache)).To(MatchError(ContainSubstring("at most 41 characters")))
	})

	It("rejects a name with a dot", func() {
		cache := newCache("cache.dotted", nil)
		Expect(k8sClient.Create(ctx, cache)).To(MatchError(ContainSubstring("must not contain a dot")))
	})
})

var _ = Describe("Cache reconciler", func() {
	It("creates the ValkeyCluster owned by the Cache and reports Provisioning", func() {
		cache := newCache("cache-create", nil)
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })

		reconcile("cache-create")

		cluster := getValkeyCluster("cache-create")
		Expect(metav1.IsControlledBy(cluster, getCache("cache-create"))).To(BeTrue())
		Expect(cluster.Spec.Shards).To(Equal(int32(1)))
		Expect(cluster.Spec.Image).To(Equal("registry.example/valkey:9"))
		Expect(cluster.Spec.ReplicasPerShard).To(Equal(int32(1)))
		Expect(legacySpecFields("cache-create")).To(BeEmpty())
		Expect(cluster.Spec.ACL.Users).To(HaveLen(2))
		Expect(cluster.Spec.ACL.Users[0].Name).To(Equal("default"))
		Expect(cluster.Spec.ACL.Users[0].State).To(Equal(valkeyv1alpha1.ACLUserStateDisabled))
		Expect(cluster.Spec.ACL.Users[0].PasswordType()).To(Equal(valkeyv1alpha1.ACLPasswordTypeDisabled))
		Expect(cluster.Spec.ACL.Users[1].Name).To(Equal(cachepkg.AuthUsername))
		Expect(cluster.Spec.PodMetadata.Annotations).To(HaveKeyWithValue("linkerd.io/inject", "enabled"))

		ready := readyOf(getCache("cache-create"))
		Expect(ready).NotTo(BeNil())
		Expect(ready.Status).To(Equal(metav1.ConditionFalse))
		Expect(ready.Reason).To(Equal(ReasonProvisioning))
	})

	It("creates the auth Secret owned by the Cache and keeps its password afterwards", func() {
		cache := newCache("cache-secret", nil)
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })

		reconcile("cache-secret")

		secret := getSecret(cachepkg.AuthSecretName(cache))
		Expect(metav1.IsControlledBy(secret, getCache("cache-secret"))).To(BeTrue())
		Expect(string(secret.Data[cachepkg.AuthSecretUsernameKey])).To(Equal(cachepkg.AuthUsername))
		password := secret.Data[cachepkg.AuthSecretPasswordKey]
		Expect(password).NotTo(BeEmpty())

		cluster := getValkeyCluster("cache-secret")
		Expect(cluster.Spec.ACL.Users[1].Password.Secret.Name).To(Equal(secret.Name))
		Expect(cluster.Spec.ACL.Users[1].Password.Secret.Keys).To(Equal([]string{cachepkg.AuthSecretPasswordKey}))

		reconcile("cache-secret")
		Expect(getSecret(secret.Name).Data[cachepkg.AuthSecretPasswordKey]).To(Equal(password))
	})

	It("creates the Secret again with a new password after someone deletes it", func() {
		cache := newCache("cache-secret-gone", nil)
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })
		reconcile("cache-secret-gone")

		secret := getSecret(cachepkg.AuthSecretName(cache))
		Expect(k8sClient.Delete(ctx, secret)).To(Succeed())
		reconcile("cache-secret-gone")

		recreated := getSecret(secret.Name)
		Expect(recreated.Data[cachepkg.AuthSecretPasswordKey]).NotTo(BeEmpty())
		Expect(recreated.Data[cachepkg.AuthSecretPasswordKey]).NotTo(Equal(secret.Data[cachepkg.AuthSecretPasswordKey]))
	})

	It("creates the NetworkPolicy owned by the Cache and restores its rules", func() {
		cache := newCache("cache-netpol", nil)
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })

		reconcile("cache-netpol")

		policy := getNetworkPolicy(cachepkg.NetworkPolicyName(cache))
		Expect(metav1.IsControlledBy(policy, getCache("cache-netpol"))).To(BeTrue())
		want := cachepkg.BuildNetworkPolicy(cache, newReconciler().Scraper).Spec.Ingress
		Expect(policy.Spec.Ingress).To(Equal(want))

		policy.Spec.Ingress = nil
		Expect(k8sClient.Update(ctx, policy)).To(Succeed())
		Expect(getNetworkPolicy(policy.Name).Spec.Ingress).To(BeEmpty())
		reconcile("cache-netpol")

		Expect(getNetworkPolicy(policy.Name).Spec.Ingress).To(Equal(want))
	})

	It("keeps a Secret that someone else created with the same name", func() {
		cache := newCache("cache-foreign-secret", nil)
		foreign := &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{Name: cachepkg.AuthSecretName(cache), Namespace: testNamespace},
			StringData: map[string]string{cachepkg.AuthSecretPasswordKey: "team-chosen"},
		}
		Expect(k8sClient.Create(ctx, foreign)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, foreign)).To(Succeed()) })
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })

		reconcile("cache-foreign-secret")

		secret := getSecret(foreign.Name)
		Expect(string(secret.Data[cachepkg.AuthSecretPasswordKey])).To(Equal("team-chosen"))
		Expect(secret.OwnerReferences).To(BeEmpty())
	})

	It("records a failed Secret create in the Ready condition", func() {
		cache := newCache("cache-secret-fails", nil)
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })

		watchClient, err := client.NewWithWatch(cfg, client.Options{Scheme: k8sClient.Scheme()})
		Expect(err).NotTo(HaveOccurred())
		failing := interceptor.NewClient(watchClient, interceptor.Funcs{
			Create: func(callCtx context.Context, c client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
				if _, isSecret := obj.(*corev1.Secret); isSecret {
					return errors.New("secrets are denied")
				}
				return c.Create(callCtx, obj, opts...)
			},
		})
		reconciler := newReconciler()
		reconciler.Client = failing
		_, err = reconciler.Reconcile(ctx, ctrl.Request{
			NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "cache-secret-fails"},
		})
		Expect(err).To(MatchError(ContainSubstring("secrets are denied")))

		ready := readyOf(getCache("cache-secret-fails"))
		Expect(ready).NotTo(BeNil())
		Expect(ready.Status).To(Equal(metav1.ConditionFalse))
		Expect(ready.Reason).To(Equal(ReasonSecretCreateFailed))
		Expect(ready.Message).To(ContainSubstring("secrets are denied"))
	})

	It("updates the ValkeyCluster when the Cache size changes", func() {
		cache := newCache("cache-resize", nil)
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })
		reconcile("cache-resize")
		Expect(getValkeyCluster("cache-resize").Spec.ReplicasPerShard).To(Equal(int32(1)))

		stored := getCache("cache-resize")
		stored.Spec.Size = cachev1alpha1.CacheSizeLarge
		Expect(k8sClient.Update(ctx, stored)).To(Succeed())
		reconcile("cache-resize")

		cluster := getValkeyCluster("cache-resize")
		Expect(cluster.Generation).To(Equal(int64(2)))
		Expect(cluster.Spec.ReplicasPerShard).To(Equal(int32(2)))
		Expect(getCache("cache-resize").Status.ObservedGeneration).To(Equal(int64(2)))
	})

	It("creates the linkerd policies owned by the Cache", func() {
		cache := newCache("cache-mesh", nil)
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })

		reconcile("cache-mesh")
		owner := getCache("cache-mesh")

		var clientServer, busServer serverv1beta3.Server
		mustGet(cachepkg.ClientServerName(cache), &clientServer)
		mustGet(cachepkg.BusServerName(cache), &busServer)
		Expect(metav1.IsControlledBy(&clientServer, owner)).To(BeTrue())
		Expect(clientServer.Spec.Port.IntValue()).To(Equal(6379))
		Expect(clientServer.Spec.ProxyProtocol).To(Equal("opaque"))
		Expect(busServer.Spec.Port.IntValue()).To(Equal(16379))
		Expect(busServer.Spec.ProxyProtocol).To(Equal("opaque"))

		var authentication policyv1alpha1.MeshTLSAuthentication
		mustGet(cachepkg.MeshAuthenticationName(cache), &authentication)
		Expect(metav1.IsControlledBy(&authentication, owner)).To(BeTrue())
		Expect(authentication.Spec.Identities).To(HaveLen(2))

		var metricsServer serverv1beta3.Server
		mustGet(cachepkg.MetricsServerName(cache), &metricsServer)
		Expect(metav1.IsControlledBy(&metricsServer, owner)).To(BeTrue())
		Expect(metricsServer.Spec.Port.IntValue()).To(Equal(9121))
		Expect(metricsServer.Spec.ProxyProtocol).To(Equal("HTTP/1"))
		var scrapers policyv1alpha1.MeshTLSAuthentication
		mustGet(cachepkg.ScraperAuthenticationName(cache), &scrapers)
		Expect(metav1.IsControlledBy(&scrapers, owner)).To(BeTrue())
		Expect(scrapers.Spec.Identities).To(ConsistOf("collector.observability.serviceaccount.identity.linkerd.cluster.local"))
		var metricsPolicy policyv1alpha1.AuthorizationPolicy
		mustGet(cachepkg.MetricsServerName(cache), &metricsPolicy)
		Expect(metav1.IsControlledBy(&metricsPolicy, owner)).To(BeTrue())
		Expect(string(metricsPolicy.Spec.TargetRef.Name)).To(Equal(cachepkg.MetricsServerName(cache)))
		Expect(string(metricsPolicy.Spec.RequiredAuthenticationRefs[0].Kind)).To(Equal("MeshTLSAuthentication"))
		Expect(string(metricsPolicy.Spec.RequiredAuthenticationRefs[0].Name)).To(Equal(cachepkg.ScraperAuthenticationName(cache)))

		for _, name := range []string{cachepkg.ClientServerName(cache), cachepkg.BusServerName(cache)} {
			var authorization policyv1alpha1.AuthorizationPolicy
			mustGet(name, &authorization)
			Expect(metav1.IsControlledBy(&authorization, owner)).To(BeTrue())
			Expect(string(authorization.Spec.TargetRef.Name)).To(Equal(name))
			Expect(authorization.Spec.RequiredAuthenticationRefs).To(HaveLen(1))
		}
	})

	It("removes an identity that someone added to the client or scraper authentication", func() {
		cache := newCache("cache-mesh-drift", nil)
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })
		reconcile("cache-mesh-drift")

		for _, name := range []string{cachepkg.MeshAuthenticationName(cache), cachepkg.ScraperAuthenticationName(cache)} {
			var authentication policyv1alpha1.MeshTLSAuthentication
			mustGet(name, &authentication)
			want := len(authentication.Spec.Identities)
			Expect(want).To(BeNumerically(">", 0), name)
			authentication.Spec.Identities = append(authentication.Spec.Identities, "*")
			Expect(k8sClient.Update(ctx, &authentication)).To(Succeed())
			mustGet(name, &authentication)
			Expect(authentication.Spec.Identities).To(HaveLen(want + 1))

			reconcile("cache-mesh-drift")
			mustGet(name, &authentication)
			Expect(authentication.Spec.Identities).To(HaveLen(want), name)
			Expect(authentication.Spec.Identities).NotTo(ContainElement("*"), name)
		}
	})

	It("converges: repeated reconciles stop writing the owned objects and the status", func() {
		cache := newCache("cache-twice", nil)
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })

		reconcile("cache-twice")
		reconcile("cache-twice")
		settled := getValkeyCluster("cache-twice")
		settledPolicy := getNetworkPolicy(cachepkg.NetworkPolicyName(cache))
		var settledAuthorization, againAuthorization policyv1alpha1.AuthorizationPolicy
		mustGet(cachepkg.ClientServerName(cache), &settledAuthorization)
		settledCache := getCache("cache-twice")
		reconcile("cache-twice")
		again := getValkeyCluster("cache-twice")
		Expect(again.ResourceVersion).To(Equal(settled.ResourceVersion))
		Expect(again.Generation).To(Equal(int64(1)))
		Expect(getNetworkPolicy(settledPolicy.Name).ResourceVersion).To(Equal(settledPolicy.ResourceVersion))
		mustGet(settledAuthorization.Name, &againAuthorization)
		Expect(againAuthorization.ResourceVersion).To(Equal(settledAuthorization.ResourceVersion))
		Expect(getCache("cache-twice").ResourceVersion).To(Equal(settledCache.ResourceVersion))
	})

	It("reports Ready with host and port when the upstream state is Ready", func() {
		cache := newCache("cache-ready", nil)
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })
		reconcile("cache-ready")

		cluster := getValkeyCluster("cache-ready")
		cluster.Status.State = valkeyv1alpha1.ClusterStateReady
		Expect(k8sClient.Status().Update(ctx, cluster)).To(Succeed())
		reconcile("cache-ready")

		stored := getCache("cache-ready")
		ready := readyOf(stored)
		Expect(ready.Status).To(Equal(metav1.ConditionTrue))
		Expect(ready.Reason).To(Equal(ReasonValkeyReady))
		Expect(stored.Status.Host).To(Equal("valkey-cache-ready.default.svc.cluster.local"))
		Expect(stored.Status.Port).To(Equal(int32(6379)))
		Expect(stored.Status.ObservedGeneration).To(Equal(stored.Generation))
	})

	It("reports the upstream failure message when the state is Failed", func() {
		cache := newCache("cache-failed", nil)
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })
		reconcile("cache-failed")

		cluster := getValkeyCluster("cache-failed")
		cluster.Status.State = valkeyv1alpha1.ClusterStateFailed
		cluster.Status.Message = "no nodes available"
		Expect(k8sClient.Status().Update(ctx, cluster)).To(Succeed())
		reconcile("cache-failed")

		ready := readyOf(getCache("cache-failed"))
		Expect(ready.Status).To(Equal(metav1.ConditionFalse))
		Expect(ready.Reason).To(Equal(ReasonValkeyFailed))
		Expect(ready.Message).To(Equal("no nodes available"))
		Expect(getCache("cache-failed").Status.Host).To(BeEmpty())
	})

	It("returns cleanly for a Cache that no longer exists", func() {
		reconcile("cache-missing")
	})
})

func TestUsersMatch(t *testing.T) {
	t.Parallel()

	desired := cachepkg.BuildValkeyCluster(&cachev1alpha1.Cache{
		ObjectMeta: metav1.ObjectMeta{Name: "app-one-cache", Namespace: "team-a"},
	}, cachepkg.Images{}).Spec.ACL.Users

	if !usersMatch(desired, desired) {
		t.Fatal("identical users must match")
	}

	pruned := desired[:1]
	if usersMatch(desired, pruned) {
		t.Error("a missing app user must be a mismatch")
	}

	weakened := make([]valkeyv1alpha1.ACLUserSpec, len(desired))
	copy(weakened, desired)
	weakened[0].State = valkeyv1alpha1.ACLUserStateEnabled
	if usersMatch(desired, weakened) {
		t.Error("an enabled default user must be a mismatch")
	}

	open := make([]valkeyv1alpha1.ACLUserSpec, len(desired))
	copy(open, desired)
	open[0].Password = &valkeyv1alpha1.ACLUserPassword{Type: valkeyv1alpha1.ACLPasswordTypeAny}
	if usersMatch(desired, open) {
		t.Error("a default user without a password must be a mismatch")
	}
}

func TestSpecKept(t *testing.T) {
	t.Parallel()

	desired := cachepkg.BuildValkeyCluster(&cachev1alpha1.Cache{
		ObjectMeta: metav1.ObjectMeta{Name: "app-one-cache", Namespace: "team-a"},
	}, cachepkg.Images{})

	if !specKept(desired, desired.DeepCopy()) {
		t.Fatal("an identical spec must be kept")
	}
	for name, prune := range map[string]func(*valkeyv1alpha1.ValkeyCluster){
		"acl":              func(c *valkeyv1alpha1.ValkeyCluster) { c.Spec.ACL = nil },
		"replicasPerShard": func(c *valkeyv1alpha1.ValkeyCluster) { c.Spec.ReplicasPerShard = 0 },
		"podMetadata":      func(c *valkeyv1alpha1.ValkeyCluster) { c.Spec.PodMetadata = nil },
		"annotation":       func(c *valkeyv1alpha1.ValkeyCluster) { c.Spec.PodMetadata.Annotations = nil },
	} {
		stored := desired.DeepCopy()
		prune(stored)
		if specKept(desired, stored) {
			t.Errorf("a stored spec without %s must not be kept", name)
		}
	}
}

// TestRolesGrantNoSecretReads guards the generated roles: the operator
// creates Secrets but must never be able to read them.
func TestRolesGrantNoSecretReads(t *testing.T) {
	t.Parallel()

	files, err := filepath.Glob(filepath.Join("..", "..", "config", "rbac", "*.yaml"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no rbac files: %v", err)
	}

	found := false
	for _, file := range files {
		for _, role := range readRoles(t, file) {
			for _, rule := range role.Rules {
				if slices.Contains(rule.APIGroups, "*") || slices.Contains(rule.Resources, "*") {
					t.Errorf("%s: wildcard rule can grant Secret reads: %+v", file, rule)
				}
				if !slices.Contains(rule.Resources, "secrets") {
					continue
				}
				found = true
				if !slices.Equal(rule.APIGroups, []string{""}) {
					t.Errorf("%s: secrets apiGroups: want [\"\"], got %v", file, rule.APIGroups)
				}
				if !slices.Equal(rule.Verbs, []string{"create", "patch"}) {
					t.Errorf("%s: secrets verbs: want [create patch], got %v", file, rule.Verbs)
				}
			}
		}
	}
	if !found {
		t.Fatal("no rbac file has a rule for secrets")
	}
}

type rbacRole struct {
	Kind  string              `json:"kind"`
	Rules []rbacv1.PolicyRule `json:"rules"`
}

// readRoles returns every Role and ClusterRole document in a YAML file.
func readRoles(t *testing.T, file string) []rbacRole {
	t.Helper()

	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}

	var roles []rbacRole
	decoder := utilyaml.NewYAMLOrJSONDecoder(bytes.NewReader(raw), 4096)
	for {
		var role rbacRole
		if err := decoder.Decode(&role); err != nil {
			if errors.Is(err, io.EOF) {
				return roles
			}
			t.Fatalf("%s: %v", file, err)
		}
		if role.Kind == "Role" || role.Kind == "ClusterRole" {
			roles = append(roles, role)
		}
	}
}

func TestValkeyObjectToCache(t *testing.T) {
	t.Parallel()

	labelled := metav1.ObjectMeta{
		Name: "valkey-app-one-cache-0-0", Namespace: "team-a", Labels: map[string]string{"valkey.io/cluster": "app-one-cache"},
	}
	for name, obj := range map[string]client.Object{
		"node":         &valkeyv1alpha1.ValkeyNode{ObjectMeta: labelled},
		"pod metadata": &metav1.PartialObjectMetadata{ObjectMeta: labelled},
	} {
		got := valkeyObjectToCache(context.Background(), obj)
		if len(got) != 1 || got[0].Namespace != "team-a" || got[0].Name != "app-one-cache" {
			t.Errorf("%s: want the Cache named after the cluster label, got %v", name, got)
		}
	}
	for name, obj := range map[string]client.Object{
		"node":         &valkeyv1alpha1.ValkeyNode{},
		"pod metadata": &metav1.PartialObjectMetadata{ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "web"}}},
	} {
		if got := valkeyObjectToCache(context.Background(), obj); len(got) != 0 {
			t.Errorf("%s without the cluster label maps to nothing, got %v", name, got)
		}
	}
}

func TestACLAppliedChanged(t *testing.T) {
	t.Parallel()

	withACL := func(status metav1.ConditionStatus) *valkeyv1alpha1.ValkeyNode {
		node := &valkeyv1alpha1.ValkeyNode{}
		meta.SetStatusCondition(&node.Status.Conditions, metav1.Condition{
			Type: valkeyv1alpha1.ValkeyNodeConditionACLApplied, Status: status, Reason: "Test",
		})
		return node
	}
	pred := aclAppliedChanged()
	if !pred.Update(event.UpdateEvent{ObjectOld: withACL(metav1.ConditionFalse), ObjectNew: withACL(metav1.ConditionTrue)}) {
		t.Error("a flip of ACLApplied must pass")
	}
	same := withACL(metav1.ConditionTrue)
	touched := same.DeepCopy()
	touched.Status.Ready = true
	if pred.Update(event.UpdateEvent{ObjectOld: same, ObjectNew: touched}) {
		t.Error("an update without an ACLApplied change must not pass")
	}
	if pred.Create(event.CreateEvent{Object: &valkeyv1alpha1.ValkeyNode{}}) {
		t.Error("a new node without the condition must not pass")
	}
	if !pred.Create(event.CreateEvent{Object: withACL(metav1.ConditionTrue)}) {
		t.Error("a node seen first with the condition must pass")
	}
}

func TestValkeyClusterChanged(t *testing.T) {
	t.Parallel()

	base := &valkeyv1alpha1.ValkeyCluster{ObjectMeta: metav1.ObjectMeta{Name: "app-one-cache", Generation: 1}}
	statusChanged := base.DeepCopy()
	statusChanged.Status.State = valkeyv1alpha1.ClusterStateReady
	generationChanged := base.DeepCopy()
	generationChanged.Generation = 2
	labelsChanged := base.DeepCopy()
	labelsChanged.Labels = map[string]string{"touched": "yes"}

	tests := []struct {
		name string
		new  client.Object
		want bool
	}{
		{name: "status change", new: statusChanged, want: true},
		{name: "generation change", new: generationChanged, want: true},
		{name: "labels only", new: labelsChanged, want: false},
		{name: "same object", new: base.DeepCopy(), want: false},
		{name: "other kind", new: &corev1.Secret{}, want: true},
	}
	pred := valkeyClusterChanged()
	for _, tt := range tests {
		if got := pred.Update(event.UpdateEvent{ObjectOld: base, ObjectNew: tt.new}); got != tt.want {
			t.Errorf("%s: want %v, got %v", tt.name, tt.want, got)
		}
	}
}

// rotationPeriod is the default period in these specs. The fixed clock moves
// past it when a spec needs the period to end.
const rotationPeriod = time.Hour

// rotationReconciler returns a reconciler with a fixed clock and the spec
// period.
func rotationReconciler(now *time.Time) *CacheReconciler {
	r := newReconciler()
	r.PreviousValidFor = rotationPeriod
	r.Now = func() time.Time { return *now }

	return r
}

func reconcileWith(r *CacheReconciler, name string) ctrl.Result {
	result, err := r.Reconcile(ctx, ctrl.Request{
		NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: name},
	})
	Expect(err).NotTo(HaveOccurred())

	return result
}

func rotatedOf(cache *cachev1alpha1.Cache) *metav1.Condition {
	return meta.FindStatusCondition(cache.Status.Conditions, string(cachev1alpha1.ConditionPasswordRotated))
}

// requestRotation writes a rotation request with the given marker time.
func requestRotation(name string, at time.Time) {
	cache := getCache(name)
	if cache.Spec.PasswordRotation == nil {
		cache.Spec.PasswordRotation = &cachev1alpha1.PasswordRotationSpec{}
	}
	cache.Spec.PasswordRotation.RequestedAt = &metav1.Time{Time: at}
	Expect(k8sClient.Update(ctx, cache)).To(Succeed())
}

// aclApplied sets the ACLApplied condition on a ValkeyNode of the Cache, as
// the valkey-operator does after it loaded the ACL on that node. The node is
// created when it does not exist. The transition time decides whether the
// condition counts for the staged password.
func aclApplied(cacheName, node string, status metav1.ConditionStatus, at time.Time) {
	name := "valkey-" + cacheName + "-" + node
	var vn valkeyv1alpha1.ValkeyNode
	err := k8sClient.Get(ctx, types.NamespacedName{Namespace: testNamespace, Name: name}, &vn)
	if err != nil {
		Expect(client.IgnoreNotFound(err)).To(Succeed())
		vn = valkeyv1alpha1.ValkeyNode{
			ObjectMeta: metav1.ObjectMeta{
				Name: name, Namespace: testNamespace, Labels: map[string]string{cachepkg.ValkeyClusterLabel: cacheName},
			},
			Spec: valkeyv1alpha1.ValkeyNodeSpec{ConfigRevision: "000000000000", SharedConfigMapName: "valkey-" + cacheName + "-scripts"},
		}
		Expect(k8sClient.Create(ctx, &vn)).To(Succeed())
		DeferCleanup(func() { Expect(client.IgnoreNotFound(k8sClient.Delete(ctx, &vn))).To(Succeed()) })
	}
	meta.SetStatusCondition(&vn.Status.Conditions, metav1.Condition{
		Type: valkeyv1alpha1.ValkeyNodeConditionACLApplied, Status: status, Reason: "Test",
	})
	cond := meta.FindStatusCondition(vn.Status.Conditions, valkeyv1alpha1.ValkeyNodeConditionACLApplied)
	cond.LastTransitionTime = metav1.NewTime(at)
	Expect(k8sClient.Status().Update(ctx, &vn)).To(Succeed())
}

// markClusterProcessed marks the ValkeyCluster of the Cache as reconciled by the
// valkey-operator at its current generation, as the valkey-operator does
// when it writes a condition.
func markClusterProcessed(cacheName string) {
	cluster := getValkeyCluster(cacheName)
	meta.SetStatusCondition(&cluster.Status.Conditions, metav1.Condition{
		Type: valkeyv1alpha1.ConditionReady, Status: metav1.ConditionTrue, Reason: "Test", ObservedGeneration: cluster.Generation,
	})
	Expect(k8sClient.Status().Update(ctx, cluster)).To(Succeed())
}

var _ = Describe("Cache password rotation", func() {
	It("stages the password, promotes it once every node accepts it, and removes the old one after the period", func() {
		now := time.Date(2026, 9, 19, 8, 0, 0, 0, time.UTC)
		r := rotationReconciler(&now)
		cache := newCache("cache-rotate", nil)
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })
		reconcileWith(r, "cache-rotate")
		secret := getSecret(cachepkg.AuthSecretName(cache))
		first := secret.Data[cachepkg.AuthSecretPasswordKey]
		Expect(secret.Annotations[cachepkg.RotationStepAnnotation]).To(Equal(cachepkg.RotationStepIdle))
		// A node whose ACL was loaded before the rotation does not count.
		aclApplied("cache-rotate", "0-0", metav1.ConditionTrue, now.Add(-time.Hour))

		requestRotation("cache-rotate", now)
		result := reconcileWith(r, "cache-rotate")

		// The stage: the new password sits under the next key, the previous
		// key holds a copy of the current one, and the password key is
		// unchanged.
		staged := getSecret(secret.Name)
		Expect(staged.Data[cachepkg.AuthSecretPasswordKey]).To(Equal(first))
		Expect(staged.Data[cachepkg.AuthSecretPreviousPasswordKey]).To(Equal(first))
		Expect(staged.Data[cachepkg.AuthSecretNextPasswordKey]).NotTo(BeEmpty())
		Expect(staged.Annotations[cachepkg.RotationStepAnnotation]).To(Equal(cachepkg.RotationStepStaged))
		updated := getCache("cache-rotate")
		Expect(rotatedOf(updated).Reason).To(Equal(ReasonPasswordStaged))
		Expect(updated.Status.PasswordRotation.StagedAt.Time).To(BeTemporally("==", now))
		// The stage runs before the apply, so the same reconcile lists both
		// keys and starts the wait for the nodes.
		Expect(getValkeyCluster("cache-rotate").Spec.ACL.Users[1].Password.Secret.Keys).To(Equal([]string{cachepkg.AuthSecretPasswordKey, cachepkg.AuthSecretPreviousPasswordKey, cachepkg.AuthSecretNextPasswordKey}))
		Expect(getValkeyCluster("cache-rotate").Annotations[cachepkg.PasswordStagedAtAnnotation]).To(Equal("2026-09-19T08:00:00Z"))
		Expect(result.RequeueAfter).To(Equal(aclApplyRequeue))

		// Until the valkey-operator has processed the new key list, nothing
		// else counts.
		now = now.Add(20 * time.Second)
		aclApplied("cache-rotate", "0-0", metav1.ConditionTrue, now)
		result = reconcileWith(r, "cache-rotate")
		Expect(getSecret(secret.Name).Data[cachepkg.AuthSecretPasswordKey]).To(Equal(first))
		Expect(rotatedOf(getCache("cache-rotate")).Message).To(ContainSubstring("the valkey-operator"))
		Expect(result.RequeueAfter).To(Equal(aclApplyRequeue))
		markClusterProcessed("cache-rotate")

		// One node accepts the staged password, the other does not yet. The
		// condition message names the node that blocks.
		aclApplied("cache-rotate", "0-1", metav1.ConditionFalse, now)
		result = reconcileWith(r, "cache-rotate")
		Expect(getSecret(secret.Name).Data[cachepkg.AuthSecretPasswordKey]).To(Equal(first))
		Expect(rotatedOf(getCache("cache-rotate")).Message).To(ContainSubstring("valkey-cache-rotate-0-1"))
		Expect(result.RequeueAfter).To(Equal(aclApplyRequeue))

		// Every node accepts it: the promote moves the passwords.
		now = now.Add(10 * time.Second)
		aclApplied("cache-rotate", "0-1", metav1.ConditionTrue, now)
		rotatedAt := now
		result = reconcileWith(r, "cache-rotate")
		rotated := getSecret(secret.Name)
		Expect(rotated.Data[cachepkg.AuthSecretPreviousPasswordKey]).To(Equal(first))
		Expect(rotated.Data[cachepkg.AuthSecretPasswordKey]).To(Equal(staged.Data[cachepkg.AuthSecretNextPasswordKey]))
		Expect(rotated.Annotations[cachepkg.RotationStepAnnotation]).To(Equal(cachepkg.RotationStepReplaced))
		updated = getCache("cache-rotate")
		cond := rotatedOf(updated)
		Expect(cond.Status).To(Equal(metav1.ConditionFalse))
		Expect(cond.Reason).To(Equal(ReasonPreviousPasswordValid))
		Expect(updated.Status.PasswordRotation.StagedAt).To(BeNil())
		Expect(updated.Status.PasswordRotation.RequestedAt.Time).To(BeTemporally("==", rotatedAt.Add(-30*time.Second)))
		Expect(updated.Status.PasswordRotation.LastRotatedAt.Time).To(BeTemporally("==", rotatedAt))
		Expect(updated.Status.PasswordRotation.PreviousValidUntil.Time).To(BeTemporally("==", rotatedAt.Add(time.Hour)))
		// The first requeue is short: the next reconcile lists the previous
		// key and writes the rotation time on the ValkeyCluster.
		Expect(result.RequeueAfter).To(Equal(time.Second))
		result = reconcileWith(r, "cache-rotate")
		Expect(result.RequeueAfter).To(Equal(time.Hour))
		Expect(getValkeyCluster("cache-rotate").Spec.ACL.Users[1].Password.Secret.Keys).To(Equal([]string{cachepkg.AuthSecretPasswordKey, cachepkg.AuthSecretPreviousPasswordKey}))
		Expect(getValkeyCluster("cache-rotate").Annotations).To(HaveKeyWithValue(cachepkg.PasswordRotatedAtAnnotation, "2026-09-19T08:00:30Z"))
		Expect(getValkeyCluster("cache-rotate").Annotations).NotTo(HaveKey(cachepkg.PasswordStagedAtAnnotation))

		// A further reconcile inside the period changes nothing.
		reconcileWith(r, "cache-rotate")
		Expect(getSecret(secret.Name).Data).To(Equal(rotated.Data))

		// After the period the old passwords go away and one key is left.
		now = now.Add(time.Hour)
		result = reconcileWith(r, "cache-rotate")
		final := getSecret(secret.Name)
		Expect(final.Data).NotTo(HaveKey(cachepkg.AuthSecretPreviousPasswordKey))
		Expect(final.Data).NotTo(HaveKey(cachepkg.AuthSecretNextPasswordKey))
		Expect(final.Data[cachepkg.AuthSecretPasswordKey]).To(Equal(rotated.Data[cachepkg.AuthSecretPasswordKey]))
		Expect(final.Annotations[cachepkg.RotationStepAnnotation]).To(Equal(cachepkg.RotationStepIdle))
		Expect(getValkeyCluster("cache-rotate").Spec.ACL.Users[1].Password.Secret.Keys).To(Equal([]string{cachepkg.AuthSecretPasswordKey}))
		updated = getCache("cache-rotate")
		Expect(rotatedOf(updated).Status).To(Equal(metav1.ConditionTrue))
		Expect(rotatedOf(updated).Reason).To(Equal(ReasonRotated))
		Expect(updated.Status.PasswordRotation.PreviousValidUntil).To(BeNil())
		// The default schedule of 90 days wakes the operator once a day.
		Expect(result.RequeueAfter).To(Equal(scheduleRecheck))
	})

	It("stages only once every node reports its ACL applied", func() {
		now := time.Date(2026, 9, 19, 8, 30, 0, 0, time.UTC)
		r := rotationReconciler(&now)
		cache := newCache("cache-rotate-settle", nil)
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })
		reconcileWith(r, "cache-rotate-settle")
		idle := getSecret(cachepkg.AuthSecretName(cache))

		// Without a node, and then with a node that still catches up with an
		// earlier change, the Secret stays idle and the key list stays short.
		requestRotation("cache-rotate-settle", now)
		result := reconcileWith(r, "cache-rotate-settle")
		Expect(result.RequeueAfter).To(Equal(aclApplyRequeue))
		Expect(getSecret(idle.Name).Data).To(Equal(idle.Data))
		Expect(rotatedOf(getCache("cache-rotate-settle")).Reason).To(Equal(ReasonRotating))
		Expect(rotatedOf(getCache("cache-rotate-settle")).Message).To(ContainSubstring("a Valkey node"))
		aclApplied("cache-rotate-settle", "0-0", metav1.ConditionFalse, now)
		now = now.Add(time.Minute)
		result = reconcileWith(r, "cache-rotate-settle")
		Expect(result.RequeueAfter).To(Equal(aclApplyRequeue))
		Expect(getSecret(idle.Name).Data).To(Equal(idle.Data))
		Expect(getValkeyCluster("cache-rotate-settle").Spec.ACL.Users[1].Password.Secret.Keys).To(Equal([]string{cachepkg.AuthSecretPasswordKey}))
		Expect(rotatedOf(getCache("cache-rotate-settle")).Message).To(ContainSubstring("valkey-cache-rotate-settle-0-0"))

		// The node settles for the old file: the stage happens, and that
		// transition does not count for the staged password.
		aclApplied("cache-rotate-settle", "0-0", metav1.ConditionTrue, now)
		now = now.Add(time.Minute)
		reconcileWith(r, "cache-rotate-settle")
		Expect(getSecret(idle.Name).Annotations[cachepkg.RotationStepAnnotation]).To(Equal(cachepkg.RotationStepStaged))
		Expect(rotatedOf(getCache("cache-rotate-settle")).Reason).To(Equal(ReasonPasswordStaged))
		now = now.Add(time.Minute)
		reconcileWith(r, "cache-rotate-settle")
		Expect(getSecret(idle.Name).Annotations[cachepkg.RotationStepAnnotation]).To(Equal(cachepkg.RotationStepStaged))

		// A transition in the same second as the stage counts.
		markClusterProcessed("cache-rotate-settle")
		stagedAt := getCache("cache-rotate-settle").Status.PasswordRotation.StagedAt.Time
		aclApplied("cache-rotate-settle", "0-0", metav1.ConditionTrue, stagedAt)
		reconcileWith(r, "cache-rotate-settle")
		Expect(getSecret(idle.Name).Annotations[cachepkg.RotationStepAnnotation]).To(Equal(cachepkg.RotationStepReplaced))
	})

	It("never promotes on a node without a transition, and stages again until a node proves it", func() {
		now := time.Date(2026, 9, 19, 8, 45, 0, 0, time.UTC)
		r := rotationReconciler(&now)
		cache := newCache("cache-rotate-restage", nil)
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })
		reconcileWith(r, "cache-rotate-restage")
		first := getSecret(cachepkg.AuthSecretName(cache)).Data[cachepkg.AuthSecretPasswordKey]
		aclApplied("cache-rotate-restage", "0-0", metav1.ConditionTrue, now.Add(-time.Hour))

		requestRotation("cache-rotate-restage", now)
		reconcileWith(r, "cache-rotate-restage")
		staged := getSecret(cachepkg.AuthSecretName(cache))
		Expect(staged.Annotations[cachepkg.RotationStepAnnotation]).To(Equal(cachepkg.RotationStepStaged))

		// While the valkey-operator has not read the new key list, nothing
		// happens after the wait either: no promote, no new stage.
		now = now.Add(restageAfter)
		reconcileWith(r, "cache-rotate-restage")
		Expect(getSecret(staged.Name).Data).To(Equal(staged.Data))
		Expect(rotatedOf(getCache("cache-rotate-restage")).Message).To(ContainSubstring("the valkey-operator"))

		// The valkey-operator has read the key list, but the node reports True
		// without a transition. That is no proof: the operator stages a fresh
		// password and moves the stage time. The key password does not change.
		markClusterProcessed("cache-rotate-restage")
		reconcileWith(r, "cache-rotate-restage")
		restaged := getSecret(staged.Name)
		Expect(restaged.Annotations[cachepkg.RotationStepAnnotation]).To(Equal(cachepkg.RotationStepStaged))
		Expect(restaged.Data[cachepkg.AuthSecretPasswordKey]).To(Equal(first))
		Expect(restaged.Data[cachepkg.AuthSecretNextPasswordKey]).NotTo(Equal(staged.Data[cachepkg.AuthSecretNextPasswordKey]))
		updated := getCache("cache-rotate-restage")
		Expect(updated.Status.PasswordRotation.StagedAt.Time).To(BeTemporally("==", now))
		Expect(rotatedOf(updated).Message).To(ContainSubstring("staged the new password again"))
		Expect(rotatedOf(updated).Message).To(ContainSubstring("valkey-cache-rotate-restage-0-0"))

		// Before the next wait ends, the old transition still gives no proof.
		now = now.Add(restageAfter - time.Second)
		reconcileWith(r, "cache-rotate-restage")
		Expect(getSecret(staged.Name).Data).To(Equal(restaged.Data))

		// The node reloads the fresh ACL: the transition is the proof, and the
		// promote uses the fresh value.
		aclApplied("cache-rotate-restage", "0-0", metav1.ConditionTrue, now)
		reconcileWith(r, "cache-rotate-restage")
		promoted := getSecret(staged.Name)
		Expect(promoted.Annotations[cachepkg.RotationStepAnnotation]).To(Equal(cachepkg.RotationStepReplaced))
		Expect(promoted.Data[cachepkg.AuthSecretPasswordKey]).To(Equal(restaged.Data[cachepkg.AuthSecretNextPasswordKey]))
		Expect(rotatedOf(getCache("cache-rotate-restage")).Reason).To(Equal(ReasonPreviousPasswordValid))
	})

	It("does not count a transition from before a new stage, also when another node proved the first value", func() {
		now := time.Date(2026, 9, 19, 8, 47, 0, 0, time.UTC)
		r := rotationReconciler(&now)
		cache := newCache("cache-rotate-twonode", nil)
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })
		reconcileWith(r, "cache-rotate-twonode")
		first := getSecret(cachepkg.AuthSecretName(cache)).Data[cachepkg.AuthSecretPasswordKey]
		aclApplied("cache-rotate-twonode", "0-0", metav1.ConditionTrue, now.Add(-time.Hour))
		aclApplied("cache-rotate-twonode", "0-1", metav1.ConditionTrue, now.Add(-time.Hour))
		requestRotation("cache-rotate-twonode", now)
		reconcileWith(r, "cache-rotate-twonode")
		markClusterProcessed("cache-rotate-twonode")

		// Node A proves the first staged value; node B never transitions.
		aclApplied("cache-rotate-twonode", "0-0", metav1.ConditionTrue, now.Add(time.Minute))
		now = now.Add(restageAfter)
		reconcileWith(r, "cache-rotate-twonode")
		restaged := getSecret(cachepkg.AuthSecretName(cache))
		Expect(rotatedOf(getCache("cache-rotate-twonode")).Message).To(ContainSubstring("valkey-cache-rotate-twonode-0-1"))
		Expect(restaged.Data[cachepkg.AuthSecretPasswordKey]).To(Equal(first))

		// Node B now reports a transition after the new stage. Node A only
		// proved the first value, so the operator must wait for node A too.
		now = now.Add(time.Minute)
		aclApplied("cache-rotate-twonode", "0-1", metav1.ConditionFalse, now)
		aclApplied("cache-rotate-twonode", "0-1", metav1.ConditionTrue, now)
		reconcileWith(r, "cache-rotate-twonode")
		Expect(getSecret(restaged.Name).Annotations[cachepkg.RotationStepAnnotation]).To(Equal(cachepkg.RotationStepStaged))
		Expect(getSecret(restaged.Name).Data[cachepkg.AuthSecretPasswordKey]).To(Equal(first))

		aclApplied("cache-rotate-twonode", "0-0", metav1.ConditionFalse, now)
		aclApplied("cache-rotate-twonode", "0-0", metav1.ConditionTrue, now)
		reconcileWith(r, "cache-rotate-twonode")
		promoted := getSecret(restaged.Name)
		Expect(promoted.Annotations[cachepkg.RotationStepAnnotation]).To(Equal(cachepkg.RotationStepReplaced))
		Expect(promoted.Data[cachepkg.AuthSecretPasswordKey]).To(Equal(restaged.Data[cachepkg.AuthSecretNextPasswordKey]))
	})

	It("moves the stage time even when the re-stage patch fails", func() {
		now := time.Date(2026, 9, 19, 8, 48, 0, 0, time.UTC)
		good := rotationReconciler(&now)
		cache := newCache("cache-rotate-restagefail", nil)
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })
		reconcileWith(good, "cache-rotate-restagefail")
		aclApplied("cache-rotate-restagefail", "0-0", metav1.ConditionTrue, now.Add(-time.Hour))
		requestRotation("cache-rotate-restagefail", now)
		reconcileWith(good, "cache-rotate-restagefail")
		markClusterProcessed("cache-rotate-restagefail")
		staged := getSecret(cachepkg.AuthSecretName(cache))

		watchClient, err := client.NewWithWatch(cfg, client.Options{Scheme: k8sClient.Scheme()})
		Expect(err).NotTo(HaveOccurred())
		failing := interceptor.NewClient(watchClient, interceptor.Funcs{
			Patch: func(callCtx context.Context, c client.WithWatch, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
				if _, isMeta := obj.(*metav1.PartialObjectMetadata); isMeta && patch.Type() == types.JSONPatchType {
					return errors.New("the API server is not available")
				}
				return c.Patch(callCtx, obj, patch, opts...)
			},
		})
		bad := rotationReconciler(&now)
		bad.Client = failing
		now = now.Add(restageAfter)
		_, err = bad.Reconcile(ctx, ctrl.Request{
			NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "cache-rotate-restagefail"},
		})
		Expect(err).To(HaveOccurred())

		// The Secret is unchanged, but the stage time moved: the old
		// transition of the node counts for nothing any more.
		Expect(getSecret(staged.Name).Data).To(Equal(staged.Data))
		Expect(getCache("cache-rotate-restagefail").Status.PasswordRotation.StagedAt.Time).To(BeTemporally("==", now))
		aclApplied("cache-rotate-restagefail", "0-0", metav1.ConditionTrue, now.Add(-time.Second))
		reconcileWith(good, "cache-rotate-restagefail")
		Expect(getSecret(staged.Name).Annotations[cachepkg.RotationStepAnnotation]).To(Equal(cachepkg.RotationStepStaged))
	})

	It("keeps the key list short when the stage patch fails, and stages on the next reconcile", func() {
		now := time.Date(2026, 9, 19, 8, 50, 0, 0, time.UTC)
		cache := newCache("cache-rotate-stagefail", nil)
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })
		good := rotationReconciler(&now)
		reconcileWith(good, "cache-rotate-stagefail")
		aclApplied("cache-rotate-stagefail", "0-0", metav1.ConditionTrue, now.Add(-time.Hour))
		idle := getSecret(cachepkg.AuthSecretName(cache))

		watchClient, err := client.NewWithWatch(cfg, client.Options{Scheme: k8sClient.Scheme()})
		Expect(err).NotTo(HaveOccurred())
		failing := interceptor.NewClient(watchClient, interceptor.Funcs{
			Patch: func(callCtx context.Context, c client.WithWatch, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
				if _, isMeta := obj.(*metav1.PartialObjectMetadata); isMeta && patch.Type() == types.JSONPatchType {
					return errors.New("the API server is not available")
				}
				return c.Patch(callCtx, obj, patch, opts...)
			},
		})
		bad := rotationReconciler(&now)
		bad.Client = failing
		requestRotation("cache-rotate-stagefail", now)
		_, err = bad.Reconcile(ctx, ctrl.Request{
			NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "cache-rotate-stagefail"},
		})
		Expect(err).To(HaveOccurred())
		Expect(getSecret(idle.Name).Data).To(Equal(idle.Data))
		cond := rotatedOf(getCache("cache-rotate-stagefail"))
		Expect(cond.Reason).To(Equal(ReasonRotating))
		Expect(getCache("cache-rotate-stagefail").Status.PasswordRotation.StagedAt).To(BeNil())

		// The next reconcile stages, and only then the key list grows.
		reconcileWith(good, "cache-rotate-stagefail")
		Expect(getSecret(idle.Name).Annotations[cachepkg.RotationStepAnnotation]).To(Equal(cachepkg.RotationStepStaged))
		Expect(getValkeyCluster("cache-rotate-stagefail").Spec.ACL.Users[1].Password.Secret.Keys).To(Equal([]string{cachepkg.AuthSecretPasswordKey}))
		reconcileWith(good, "cache-rotate-stagefail")
		Expect(getValkeyCluster("cache-rotate-stagefail").Spec.ACL.Users[1].Password.Secret.Keys).To(Equal([]string{cachepkg.AuthSecretPasswordKey, cachepkg.AuthSecretPreviousPasswordKey, cachepkg.AuthSecretNextPasswordKey}))
	})

	It("finds a promote whose status write was lost", func() {
		now := time.Date(2026, 9, 19, 8, 55, 0, 0, time.UTC)
		cache := newCache("cache-rotate-promotelost", nil)
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })
		good := rotationReconciler(&now)
		reconcileWith(good, "cache-rotate-promotelost")
		aclApplied("cache-rotate-promotelost", "0-0", metav1.ConditionTrue, now.Add(-time.Hour))
		requestRotation("cache-rotate-promotelost", now)
		reconcileWith(good, "cache-rotate-promotelost")
		markClusterProcessed("cache-rotate-promotelost")
		now = now.Add(time.Minute)
		aclApplied("cache-rotate-promotelost", "0-0", metav1.ConditionTrue, now)

		watchClient, err := client.NewWithWatch(cfg, client.Options{Scheme: k8sClient.Scheme()})
		Expect(err).NotTo(HaveOccurred())
		silent := interceptor.NewClient(watchClient, interceptor.Funcs{
			SubResourcePatch: func(context.Context, client.Client, string, client.Object, client.Patch, ...client.SubResourcePatchOption) error {
				return nil
			},
		})
		amnesic := rotationReconciler(&now)
		amnesic.Client = silent
		reconcileWith(amnesic, "cache-rotate-promotelost")
		Expect(getSecret(cachepkg.AuthSecretName(cache)).Annotations[cachepkg.RotationStepAnnotation]).To(Equal(cachepkg.RotationStepReplaced))
		Expect(rotatedOf(getCache("cache-rotate-promotelost")).Reason).To(Equal(ReasonPasswordStaged))

		// The next reconcile probes the replaced step and records the
		// rotation; the key list stays valid throughout.
		reconcileWith(good, "cache-rotate-promotelost")
		Expect(rotatedOf(getCache("cache-rotate-promotelost")).Reason).To(Equal(ReasonPreviousPasswordValid))
		Expect(getValkeyCluster("cache-rotate-promotelost").Spec.ACL.Users[1].Password.Secret.Keys).To(Equal([]string{cachepkg.AuthSecretPasswordKey, cachepkg.AuthSecretPreviousPasswordKey, cachepkg.AuthSecretNextPasswordKey}))
	})

	It("carries out a request made during the period when the period ends", func() {
		now := time.Date(2026, 9, 19, 9, 0, 0, 0, time.UTC)
		r := rotationReconciler(&now)
		cache := newCache("cache-rotate-again", nil)
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })
		reconcileWith(r, "cache-rotate-again")
		aclApplied("cache-rotate-again", "0-0", metav1.ConditionTrue, now.Add(-time.Hour))
		requestRotation("cache-rotate-again", now)
		reconcileWith(r, "cache-rotate-again")
		markClusterProcessed("cache-rotate-again")
		now = now.Add(time.Minute)
		aclApplied("cache-rotate-again", "0-0", metav1.ConditionTrue, now)
		reconcileWith(r, "cache-rotate-again")
		second := getSecret(cachepkg.AuthSecretName(cache)).Data[cachepkg.AuthSecretPasswordKey]
		Expect(rotatedOf(getCache("cache-rotate-again")).Reason).To(Equal(ReasonPreviousPasswordValid))

		// The new request waits: the password does not change inside the period.
		now = now.Add(time.Minute)
		requestRotation("cache-rotate-again", now)
		reconcileWith(r, "cache-rotate-again")
		Expect(getSecret(cachepkg.AuthSecretName(cache)).Data[cachepkg.AuthSecretPasswordKey]).To(Equal(second))

		// The period ends: the old passwords are removed, then the waiting
		// request stages the next one.
		now = now.Add(time.Hour)
		reconcileWith(r, "cache-rotate-again")
		Expect(getSecret(cachepkg.AuthSecretName(cache)).Data).NotTo(HaveKey(cachepkg.AuthSecretPreviousPasswordKey))
		reconcileWith(r, "cache-rotate-again")
		third := getSecret(cachepkg.AuthSecretName(cache))
		Expect(third.Data[cachepkg.AuthSecretPasswordKey]).To(Equal(second))
		Expect(third.Data[cachepkg.AuthSecretNextPasswordKey]).NotTo(BeEmpty())
		Expect(third.Annotations[cachepkg.RotationStepAnnotation]).To(Equal(cachepkg.RotationStepStaged))
	})

	It("resets the rotation when the Secret is created again during the period", func() {
		now := time.Date(2026, 9, 19, 10, 0, 0, 0, time.UTC)
		r := rotationReconciler(&now)
		cache := newCache("cache-rotate-reset", nil)
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })
		reconcileWith(r, "cache-rotate-reset")
		aclApplied("cache-rotate-reset", "0-0", metav1.ConditionTrue, now.Add(-time.Hour))
		requestRotation("cache-rotate-reset", now)
		reconcileWith(r, "cache-rotate-reset")
		markClusterProcessed("cache-rotate-reset")
		now = now.Add(time.Minute)
		aclApplied("cache-rotate-reset", "0-0", metav1.ConditionTrue, now)
		reconcileWith(r, "cache-rotate-reset")
		Expect(rotatedOf(getCache("cache-rotate-reset")).Reason).To(Equal(ReasonPreviousPasswordValid))

		Expect(k8sClient.Delete(ctx, getSecret(cachepkg.AuthSecretName(cache)))).To(Succeed())
		reconcileWith(r, "cache-rotate-reset")

		recreated := getSecret(cachepkg.AuthSecretName(cache))
		Expect(recreated.Data).To(HaveLen(2))
		Expect(recreated.Annotations[cachepkg.RotationStepAnnotation]).To(Equal(cachepkg.RotationStepIdle))
		Expect(getValkeyCluster("cache-rotate-reset").Spec.ACL.Users[1].Password.Secret.Keys).To(Equal([]string{cachepkg.AuthSecretPasswordKey}))
		updated := getCache("cache-rotate-reset")
		Expect(rotatedOf(updated).Status).To(Equal(metav1.ConditionTrue))
		Expect(updated.Status.PasswordRotation.PreviousValidUntil).To(BeNil())
		Expect(updated.Status.PasswordRotation.StagedAt).To(BeNil())
	})

	It("marks a Secret from before the annotation idle and then rotates it", func() {
		now := time.Date(2026, 9, 19, 11, 0, 0, 0, time.UTC)
		r := rotationReconciler(&now)
		cache := newCache("cache-rotate-old", nil)
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })
		reconcileWith(r, "cache-rotate-old")
		old := getSecret(cachepkg.AuthSecretName(cache))
		old.Annotations = nil
		Expect(k8sClient.Update(ctx, old)).To(Succeed())

		aclApplied("cache-rotate-old", "0-0", metav1.ConditionTrue, now.Add(-time.Hour))
		requestRotation("cache-rotate-old", now)
		// One reconcile adopts the Secret and stages; the key list grows on
		// the next reconcile.
		reconcileWith(r, "cache-rotate-old")
		Expect(getSecret(old.Name).Annotations[cachepkg.RotationStepAnnotation]).To(Equal(cachepkg.RotationStepStaged))
		Expect(getValkeyCluster("cache-rotate-old").Spec.ACL.Users[1].Password.Secret.Keys).To(Equal([]string{cachepkg.AuthSecretPasswordKey}))
		reconcileWith(r, "cache-rotate-old")
		Expect(getValkeyCluster("cache-rotate-old").Spec.ACL.Users[1].Password.Secret.Keys).To(HaveLen(3))
		markClusterProcessed("cache-rotate-old")
		now = now.Add(time.Minute)
		aclApplied("cache-rotate-old", "0-0", metav1.ConditionTrue, now)
		reconcileWith(r, "cache-rotate-old")

		rotated := getSecret(old.Name)
		Expect(rotated.Data[cachepkg.AuthSecretPreviousPasswordKey]).To(Equal(old.Data[cachepkg.AuthSecretPasswordKey]))
		Expect(rotated.Annotations[cachepkg.RotationStepAnnotation]).To(Equal(cachepkg.RotationStepReplaced))
	})

	It("takes a Secret from the previous rotation order back to idle and starts over", func() {
		now := time.Date(2026, 9, 19, 11, 30, 0, 0, time.UTC)
		r := rotationReconciler(&now)
		cache := newCache("cache-rotate-copied", nil)
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })
		reconcileWith(r, "cache-rotate-copied")
		copied := getSecret(cachepkg.AuthSecretName(cache))
		first := copied.Data[cachepkg.AuthSecretPasswordKey]
		copied.Data[cachepkg.AuthSecretPreviousPasswordKey] = first
		copied.Annotations[cachepkg.RotationStepAnnotation] = cachepkg.RotationStepCopied
		Expect(k8sClient.Update(ctx, copied)).To(Succeed())

		aclApplied("cache-rotate-copied", "0-0", metav1.ConditionTrue, now.Add(-time.Hour))
		requestRotation("cache-rotate-copied", now)
		// One reconcile resets the Secret to idle and stages it again: the
		// previous key holds the copy again, and the next key the new value.
		reconcileWith(r, "cache-rotate-copied")
		staged := getSecret(copied.Name)
		Expect(staged.Data[cachepkg.AuthSecretPasswordKey]).To(Equal(first))
		Expect(staged.Data[cachepkg.AuthSecretPreviousPasswordKey]).To(Equal(first))
		Expect(staged.Data).To(HaveKey(cachepkg.AuthSecretNextPasswordKey))
		Expect(staged.Annotations[cachepkg.RotationStepAnnotation]).To(Equal(cachepkg.RotationStepStaged))
		Expect(rotatedOf(getCache("cache-rotate-copied")).Reason).To(Equal(ReasonPasswordStaged))
	})

	It("stages again when someone takes the Secret back to idle while a password is staged", func() {
		now := time.Date(2026, 9, 19, 11, 45, 0, 0, time.UTC)
		r := rotationReconciler(&now)
		cache := newCache("cache-rotate-idled", nil)
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })
		reconcileWith(r, "cache-rotate-idled")
		aclApplied("cache-rotate-idled", "0-0", metav1.ConditionTrue, now.Add(-time.Hour))
		requestRotation("cache-rotate-idled", now)
		reconcileWith(r, "cache-rotate-idled")
		markClusterProcessed("cache-rotate-idled")

		// Someone removes the extra keys and sets the step back to idle.
		idled := getSecret(cachepkg.AuthSecretName(cache))
		delete(idled.Data, cachepkg.AuthSecretPreviousPasswordKey)
		delete(idled.Data, cachepkg.AuthSecretNextPasswordKey)
		idled.Annotations[cachepkg.RotationStepAnnotation] = cachepkg.RotationStepIdle
		Expect(k8sClient.Update(ctx, idled)).To(Succeed())

		now = now.Add(time.Minute)
		aclApplied("cache-rotate-idled", "0-0", metav1.ConditionTrue, now)
		reconcileWith(r, "cache-rotate-idled")
		Expect(rotatedOf(getCache("cache-rotate-idled")).Reason).To(Equal(ReasonRotating))
		Expect(getCache("cache-rotate-idled").Status.PasswordRotation.StagedAt).To(BeNil())
		now = now.Add(time.Minute)
		reconcileWith(r, "cache-rotate-idled")
		Expect(getSecret(idled.Name).Annotations[cachepkg.RotationStepAnnotation]).To(Equal(cachepkg.RotationStepStaged))
		Expect(getSecret(idled.Name).Data).To(HaveKey(cachepkg.AuthSecretNextPasswordKey))
	})

	It("finishes a rotation that the operator before the staged key left in its period", func() {
		now := time.Date(2026, 9, 19, 11, 50, 0, 0, time.UTC)
		r := rotationReconciler(&now)
		cache := newCache("cache-rotate-legacy-period", nil)
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })
		reconcileWith(r, "cache-rotate-legacy-period")

		// The state the previous operator left: step replaced, the previous
		// key, no next key, and the period in the status.
		legacy := getSecret(cachepkg.AuthSecretName(cache))
		current := legacy.Data[cachepkg.AuthSecretPasswordKey]
		legacy.Data[cachepkg.AuthSecretPreviousPasswordKey] = []byte("old-password")
		legacy.Annotations[cachepkg.RotationStepAnnotation] = cachepkg.RotationStepReplaced
		Expect(k8sClient.Update(ctx, legacy)).To(Succeed())
		withStatus := getCache("cache-rotate-legacy-period")
		meta.SetStatusCondition(&withStatus.Status.Conditions, metav1.Condition{
			Type: string(cachev1alpha1.ConditionPasswordRotated), Status: metav1.ConditionFalse,
			Reason: ReasonPreviousPasswordValid, Message: "left by the previous operator",
		})
		withStatus.Status.PasswordRotation = &cachev1alpha1.PasswordRotationStatus{
			LastRotatedAt: &metav1.Time{Time: now}, PreviousValidUntil: &metav1.Time{Time: now.Add(time.Hour)},
		}
		Expect(k8sClient.Status().Update(ctx, withStatus)).To(Succeed())

		// The key list names only keys that exist.
		reconcileWith(r, "cache-rotate-legacy-period")
		Expect(getValkeyCluster("cache-rotate-legacy-period").Spec.ACL.Users[1].Password.Secret.Keys).To(Equal(
			[]string{cachepkg.AuthSecretPasswordKey, cachepkg.AuthSecretPreviousPasswordKey}))

		// After the period the remove works without a next key.
		now = now.Add(time.Hour)
		reconcileWith(r, "cache-rotate-legacy-period")
		final := getSecret(legacy.Name)
		Expect(final.Data).NotTo(HaveKey(cachepkg.AuthSecretPreviousPasswordKey))
		Expect(final.Data).NotTo(HaveKey(cachepkg.AuthSecretNextPasswordKey))
		Expect(final.Data[cachepkg.AuthSecretPasswordKey]).To(Equal(current))
		Expect(final.Annotations[cachepkg.RotationStepAnnotation]).To(Equal(cachepkg.RotationStepIdle))
		Expect(rotatedOf(getCache("cache-rotate-legacy-period")).Reason).To(Equal(ReasonRotated))
	})

	It("takes over a rotation that the operator before the staged key left at PasswordCopied", func() {
		now := time.Date(2026, 9, 19, 11, 55, 0, 0, time.UTC)
		r := rotationReconciler(&now)
		cache := newCache("cache-rotate-legacy-copied", nil)
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })
		reconcileWith(r, "cache-rotate-legacy-copied")
		aclApplied("cache-rotate-legacy-copied", "0-0", metav1.ConditionTrue, now.Add(-time.Hour))
		legacy := getSecret(cachepkg.AuthSecretName(cache))
		current := legacy.Data[cachepkg.AuthSecretPasswordKey]
		legacy.Data[cachepkg.AuthSecretPreviousPasswordKey] = current
		legacy.Annotations[cachepkg.RotationStepAnnotation] = cachepkg.RotationStepCopied
		Expect(k8sClient.Update(ctx, legacy)).To(Succeed())
		withStatus := getCache("cache-rotate-legacy-copied")
		meta.SetStatusCondition(&withStatus.Status.Conditions, metav1.Condition{
			Type: string(cachev1alpha1.ConditionPasswordRotated), Status: metav1.ConditionFalse,
			Reason: "PasswordCopied", Message: "left by the previous operator",
		})
		Expect(k8sClient.Status().Update(ctx, withStatus)).To(Succeed())

		// One reconcile takes the Secret back to idle, the next stages.
		reconcileWith(r, "cache-rotate-legacy-copied")
		Expect(getSecret(legacy.Name).Annotations[cachepkg.RotationStepAnnotation]).To(Equal(cachepkg.RotationStepIdle))
		now = now.Add(time.Second)
		reconcileWith(r, "cache-rotate-legacy-copied")
		staged := getSecret(legacy.Name)
		Expect(staged.Annotations[cachepkg.RotationStepAnnotation]).To(Equal(cachepkg.RotationStepStaged))
		Expect(staged.Data[cachepkg.AuthSecretPasswordKey]).To(Equal(current))
		Expect(rotatedOf(getCache("cache-rotate-legacy-copied")).Reason).To(Equal(ReasonPasswordStaged))
	})

	It("removes the previous password at once when the Cache sets a zero period", func() {
		now := time.Date(2026, 9, 19, 12, 0, 0, 0, time.UTC)
		r := rotationReconciler(&now)
		cache := newCache("cache-rotate-zero", func(c *cachev1alpha1.Cache) {
			c.Spec.PasswordRotation = &cachev1alpha1.PasswordRotationSpec{PreviousValidFor: &metav1.Duration{}}
		})
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })
		reconcileWith(r, "cache-rotate-zero")
		first := getSecret(cachepkg.AuthSecretName(cache)).Data[cachepkg.AuthSecretPasswordKey]

		aclApplied("cache-rotate-zero", "0-0", metav1.ConditionTrue, now.Add(-time.Hour))
		requestRotation("cache-rotate-zero", now)
		reconcileWith(r, "cache-rotate-zero")
		markClusterProcessed("cache-rotate-zero")
		now = now.Add(time.Minute)
		aclApplied("cache-rotate-zero", "0-0", metav1.ConditionTrue, now)
		reconcileWith(r, "cache-rotate-zero")
		reconcileWith(r, "cache-rotate-zero")

		final := getSecret(cachepkg.AuthSecretName(cache))
		Expect(final.Data).NotTo(HaveKey(cachepkg.AuthSecretPreviousPasswordKey))
		Expect(final.Data).NotTo(HaveKey(cachepkg.AuthSecretNextPasswordKey))
		Expect(final.Data[cachepkg.AuthSecretPasswordKey]).NotTo(Equal(first))
		Expect(rotatedOf(getCache("cache-rotate-zero")).Status).To(Equal(metav1.ConditionTrue))
	})
})

// setLastRotated writes the time of the last rotation into the Cache status,
// as an earlier rotation would.
func setLastRotated(name string, at time.Time) {
	cache := getCache(name)
	cache.Status.PasswordRotation = &cachev1alpha1.PasswordRotationStatus{LastRotatedAt: &metav1.Time{Time: at}}
	Expect(k8sClient.Status().Update(ctx, cache)).To(Succeed())
}

func withInterval(days int32) func(*cachev1alpha1.Cache) {
	return func(c *cachev1alpha1.Cache) {
		c.Spec.PasswordRotation = &cachev1alpha1.PasswordRotationSpec{IntervalDays: &days}
	}
}

var _ = Describe("Cache password rotation on a schedule", func() {
	It("defaults the schedule to 90 days", func() {
		cache := newCache("cache-schedule-default", nil)
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })

		stored := getCache("cache-schedule-default")
		Expect(stored.Spec.PasswordRotation).NotTo(BeNil())
		Expect(stored.Spec.PasswordRotation.IntervalDays).To(HaveValue(Equal(int32(90))))
	})

	It("starts a rotation when the interval has passed since the last rotation, and wakes up for it", func() {
		start := time.Date(2026, 9, 20, 8, 0, 0, 0, time.UTC)
		now := start
		r := rotationReconciler(&now)
		cache := newCache("cache-schedule", withInterval(7))
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })
		reconcileWith(r, "cache-schedule")
		aclApplied("cache-schedule", "0-0", metav1.ConditionTrue, start.Add(-time.Hour))
		setLastRotated("cache-schedule", start)

		// Two hours before the interval ends: no rotation, and the operator
		// asks to be woken when it ends.
		now = start.Add(7*24*time.Hour - 2*time.Hour)
		result := reconcileWith(r, "cache-schedule")
		Expect(rotatedOf(getCache("cache-schedule"))).To(BeNil())
		Expect(getSecret(cachepkg.AuthSecretName(cache)).Annotations[cachepkg.RotationStepAnnotation]).To(Equal(cachepkg.RotationStepIdle))
		Expect(result.RequeueAfter).To(Equal(2 * time.Hour))

		// The interval ends: the rotation starts with no request.
		now = start.Add(7 * 24 * time.Hour)
		reconcileWith(r, "cache-schedule")
		Expect(getSecret(cachepkg.AuthSecretName(cache)).Annotations[cachepkg.RotationStepAnnotation]).To(Equal(cachepkg.RotationStepStaged))
		Expect(rotatedOf(getCache("cache-schedule")).Reason).To(Equal(ReasonPasswordStaged))
	})

	It("counts from the time the operator wrote the first password", func() {
		start := time.Date(2026, 9, 20, 9, 0, 0, 0, time.UTC)
		now := start
		r := rotationReconciler(&now)
		cache := newCache("cache-schedule-new", withInterval(7))
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })
		reconcileWith(r, "cache-schedule-new")
		Expect(getCache("cache-schedule-new").Status.PasswordRotation.LastRotatedAt.Time).To(BeTemporally("==", start))
		aclApplied("cache-schedule-new", "0-0", metav1.ConditionTrue, start)

		now = start.Add(7*24*time.Hour - time.Second)
		reconcileWith(r, "cache-schedule-new")
		Expect(rotatedOf(getCache("cache-schedule-new"))).To(BeNil())

		now = now.Add(time.Second)
		reconcileWith(r, "cache-schedule-new")
		Expect(rotatedOf(getCache("cache-schedule-new")).Reason).To(Equal(ReasonPasswordStaged))
	})

	It("counts again from now when the Secret comes back while the Cache is idle", func() {
		start := time.Date(2026, 9, 20, 10, 0, 0, 0, time.UTC)
		now := start
		r := rotationReconciler(&now)
		cache := newCache("cache-schedule-recreated", withInterval(7))
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })
		reconcileWith(r, "cache-schedule-recreated")

		now = start.Add(6 * 24 * time.Hour)
		Expect(k8sClient.Delete(ctx, getSecret(cachepkg.AuthSecretName(cache)))).To(Succeed())
		result := reconcileWith(r, "cache-schedule-recreated")
		Expect(getCache("cache-schedule-recreated").Status.PasswordRotation.LastRotatedAt.Time).To(BeTemporally("==", now))
		Expect(result.RequeueAfter).To(Equal(scheduleRecheck))
	})

	It("keeps the period at most half of a short interval", func() {
		start := time.Date(2026, 9, 20, 11, 0, 0, 0, time.UTC)
		now := start
		r := newReconciler()
		r.Now = func() time.Time { return now }
		cache := newCache("cache-schedule-short", withInterval(7))
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })
		reconcileWith(r, "cache-schedule-short")
		aclApplied("cache-schedule-short", "0-0", metav1.ConditionTrue, start.Add(-time.Hour))

		// The default period is 7 days, as long as the interval itself.
		requestRotation("cache-schedule-short", now)
		reconcileWith(r, "cache-schedule-short")
		markClusterProcessed("cache-schedule-short")
		now = now.Add(time.Minute)
		aclApplied("cache-schedule-short", "0-0", metav1.ConditionTrue, now)
		reconcileWith(r, "cache-schedule-short")
		status := getCache("cache-schedule-short").Status.PasswordRotation
		Expect(status.PreviousValidUntil.Time).To(BeTemporally("==", now.Add(84*time.Hour)))
	})

	It("counts the next interval from the last rotation, also a requested one", func() {
		start := time.Date(2026, 9, 21, 8, 0, 0, 0, time.UTC)
		now := start
		r := rotationReconciler(&now)
		cache := newCache("cache-schedule-request", withInterval(7))
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })
		reconcileWith(r, "cache-schedule-request")
		aclApplied("cache-schedule-request", "0-0", metav1.ConditionTrue, start.Add(-time.Hour))
		setLastRotated("cache-schedule-request", start)

		// A request on day 5 rotates at once.
		now = start.Add(5 * 24 * time.Hour)
		requestRotation("cache-schedule-request", now)
		reconcileWith(r, "cache-schedule-request")
		markClusterProcessed("cache-schedule-request")
		now = now.Add(time.Minute)
		aclApplied("cache-schedule-request", "0-0", metav1.ConditionTrue, now)
		reconcileWith(r, "cache-schedule-request")
		rotatedAt := getCache("cache-schedule-request").Status.PasswordRotation.LastRotatedAt.Time
		Expect(rotatedAt).To(BeTemporally("==", now))
		now = now.Add(time.Hour)
		reconcileWith(r, "cache-schedule-request")
		Expect(rotatedOf(getCache("cache-schedule-request")).Reason).To(Equal(ReasonRotated))

		// Day 7 of the first count passes without a rotation: the count
		// started again at the requested rotation.
		now = start.Add(7*24*time.Hour + time.Hour)
		result := reconcileWith(r, "cache-schedule-request")
		Expect(rotatedOf(getCache("cache-schedule-request")).Reason).To(Equal(ReasonRotated))
		Expect(result.RequeueAfter).To(Equal(scheduleRecheck))
	})

	It("never rotates and never requeues for the schedule when intervalDays is 0", func() {
		start := time.Date(2026, 9, 22, 8, 0, 0, 0, time.UTC)
		now := start
		r := rotationReconciler(&now)
		cache := newCache("cache-schedule-off", withInterval(0))
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })
		Expect(getCache("cache-schedule-off").Spec.PasswordRotation.IntervalDays).To(HaveValue(Equal(int32(0))))
		reconcileWith(r, "cache-schedule-off")
		setLastRotated("cache-schedule-off", start)

		now = start.Add(400 * 24 * time.Hour)
		result := reconcileWith(r, "cache-schedule-off")
		Expect(rotatedOf(getCache("cache-schedule-off"))).To(BeNil())
		Expect(result.RequeueAfter).To(BeZero())
	})

	It("does not try a foreign Secret again on schedule", func() {
		start := time.Date(2026, 9, 23, 8, 0, 0, 0, time.UTC)
		now := start
		r := rotationReconciler(&now)
		cache := newCache("cache-schedule-foreign", withInterval(7))
		foreign := &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{Name: cachepkg.AuthSecretName(cache), Namespace: testNamespace},
			Data:       map[string][]byte{cachepkg.AuthSecretPasswordKey: []byte("theirs")},
		}
		Expect(k8sClient.Create(ctx, foreign)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, foreign)).To(Succeed()) })
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })
		reconcileWith(r, "cache-schedule-foreign")
		setLastRotated("cache-schedule-foreign", start)

		now = start.Add(7 * 24 * time.Hour)
		_, err := r.Reconcile(ctx, ctrl.Request{
			NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "cache-schedule-foreign"},
		})
		Expect(err).To(HaveOccurred())
		Expect(rotatedOf(getCache("cache-schedule-foreign")).Reason).To(Equal(ReasonRotationFailed))

		// The schedule is still due, but the operator does not try again.
		now = now.Add(time.Hour)
		result := reconcileWith(r, "cache-schedule-foreign")
		Expect(rotatedOf(getCache("cache-schedule-foreign")).Reason).To(Equal(ReasonRotationFailed))
		Expect(getSecret(foreign.Name).Annotations).NotTo(HaveKey(cachepkg.RotationStepAnnotation))
		Expect(result.RequeueAfter).To(BeZero())
	})
})

var _ = Describe("Cache password rotation of a foreign Secret", func() {
	It("refuses to rotate a Secret that someone else created with the same name", func() {
		now := time.Date(2026, 9, 19, 13, 0, 0, 0, time.UTC)
		r := rotationReconciler(&now)
		cache := newCache("cache-rotate-foreign", nil)
		foreign := &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{Name: cachepkg.AuthSecretName(cache), Namespace: testNamespace},
			Data:       map[string][]byte{cachepkg.AuthSecretPasswordKey: []byte("theirs")},
		}
		Expect(k8sClient.Create(ctx, foreign)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, foreign)).To(Succeed()) })
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })
		reconcileWith(r, "cache-rotate-foreign")

		aclApplied("cache-rotate-foreign", "0-0", metav1.ConditionTrue, now.Add(-time.Hour))
		requestRotation("cache-rotate-foreign", now)
		_, err := r.Reconcile(ctx, ctrl.Request{
			NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "cache-rotate-foreign"},
		})
		Expect(err).To(HaveOccurred())

		kept := getSecret(foreign.Name)
		Expect(kept.Data).To(Equal(map[string][]byte{cachepkg.AuthSecretPasswordKey: []byte("theirs")}))
		cond := rotatedOf(getCache("cache-rotate-foreign"))
		Expect(cond.Status).To(Equal(metav1.ConditionFalse))
		Expect(cond.Reason).To(Equal(ReasonRotationFailed))
		Expect(cond.Message).NotTo(ContainSubstring("theirs"))
		Expect(cond.Message).NotTo(ContainSubstring("dGhlaXJz"))
		Expect(getValkeyCluster("cache-rotate-foreign").Spec.ACL.Users[1].Password.Secret.Keys).To(Equal([]string{cachepkg.AuthSecretPasswordKey}))

		// The request counts as handled: the next reconcile does not retry.
		reconcileWith(r, "cache-rotate-foreign")
		Expect(getSecret(foreign.Name).Annotations).NotTo(HaveKey(cachepkg.RotationStepAnnotation))
		Expect(rotatedOf(getCache("cache-rotate-foreign")).Reason).To(Equal(ReasonRotationFailed))
	})
})

var _ = Describe("Cache password rotation after a passing error", func() {
	It("keeps the step and completes the removal on the next reconcile", func() {
		now := time.Date(2026, 9, 19, 14, 0, 0, 0, time.UTC)
		cache := newCache("cache-rotate-retry", func(c *cachev1alpha1.Cache) {
			c.Spec.PasswordRotation = &cachev1alpha1.PasswordRotationSpec{PreviousValidFor: &metav1.Duration{}}
		})
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })
		good := rotationReconciler(&now)
		reconcileWith(good, "cache-rotate-retry")
		aclApplied("cache-rotate-retry", "0-0", metav1.ConditionTrue, now.Add(-time.Hour))
		requestRotation("cache-rotate-retry", now)
		reconcileWith(good, "cache-rotate-retry")
		markClusterProcessed("cache-rotate-retry")
		now = now.Add(time.Minute)
		aclApplied("cache-rotate-retry", "0-0", metav1.ConditionTrue, now)
		reconcileWith(good, "cache-rotate-retry")

		// The remove patch fails once, as an API server error would.
		watchClient, err := client.NewWithWatch(cfg, client.Options{Scheme: k8sClient.Scheme()})
		Expect(err).NotTo(HaveOccurred())
		failing := interceptor.NewClient(watchClient, interceptor.Funcs{
			Patch: func(callCtx context.Context, c client.WithWatch, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
				if _, isMeta := obj.(*metav1.PartialObjectMetadata); isMeta && patch.Type() == types.JSONPatchType {
					return errors.New("the API server is not available")
				}
				return c.Patch(callCtx, obj, patch, opts...)
			},
		})
		bad := rotationReconciler(&now)
		bad.Client = failing
		_, err = bad.Reconcile(ctx, ctrl.Request{
			NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "cache-rotate-retry"},
		})
		Expect(err).To(HaveOccurred())
		cond := rotatedOf(getCache("cache-rotate-retry"))
		Expect(cond.Status).To(Equal(metav1.ConditionFalse))
		Expect(cond.Reason).To(Equal(ReasonRemovingPreviousPassword))
		Expect(cond.Message).To(ContainSubstring("not available"))
		Expect(getSecret(cachepkg.AuthSecretName(cache)).Data).To(HaveKey(cachepkg.AuthSecretPreviousPasswordKey))

		// The next reconcile resumes at the same step and removes the key.
		reconcileWith(good, "cache-rotate-retry")
		Expect(getSecret(cachepkg.AuthSecretName(cache)).Data).NotTo(HaveKey(cachepkg.AuthSecretPreviousPasswordKey))
		Expect(getCache("cache-rotate-retry").Status.PasswordRotation.PreviousValidUntil).To(BeNil())
		Expect(rotatedOf(getCache("cache-rotate-retry")).Reason).To(Equal(ReasonRotated))
	})
})

var _ = Describe("Cache password rotation after lost status writes", func() {
	It("finds the step on the Secret and completes the rotation", func() {
		now := time.Date(2026, 9, 19, 15, 0, 0, 0, time.UTC)
		cache := newCache("cache-rotate-lost", nil)
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })
		good := rotationReconciler(&now)
		reconcileWith(good, "cache-rotate-lost")
		first := getSecret(cachepkg.AuthSecretName(cache)).Data[cachepkg.AuthSecretPasswordKey]

		// Every status write of the first rotation reconcile is lost, as a
		// crash right after the Secret patches would lose them.
		watchClient, err := client.NewWithWatch(cfg, client.Options{Scheme: k8sClient.Scheme()})
		Expect(err).NotTo(HaveOccurred())
		silent := interceptor.NewClient(watchClient, interceptor.Funcs{
			SubResourcePatch: func(context.Context, client.Client, string, client.Object, client.Patch, ...client.SubResourcePatchOption) error {
				return nil
			},
		})
		aclApplied("cache-rotate-lost", "0-0", metav1.ConditionTrue, now.Add(-time.Hour))
		requestRotation("cache-rotate-lost", now)
		amnesic := rotationReconciler(&now)
		amnesic.Client = silent
		reconcileWith(amnesic, "cache-rotate-lost")
		Expect(getSecret(cachepkg.AuthSecretName(cache)).Annotations[cachepkg.RotationStepAnnotation]).To(Equal(cachepkg.RotationStepStaged))
		Expect(rotatedOf(getCache("cache-rotate-lost"))).To(BeNil())

		// The next reconciles see no rotation state, probe the Secret, and
		// find the staged password. The wait starts from this reconcile.
		now = now.Add(time.Minute)
		reconcileWith(good, "cache-rotate-lost")
		Expect(rotatedOf(getCache("cache-rotate-lost")).Reason).To(Equal(ReasonPasswordStaged))
		Expect(getCache("cache-rotate-lost").Status.PasswordRotation.StagedAt.Time).To(BeTemporally("==", now))
		markClusterProcessed("cache-rotate-lost")
		now = now.Add(time.Minute)
		aclApplied("cache-rotate-lost", "0-0", metav1.ConditionTrue, now)
		reconcileWith(good, "cache-rotate-lost")
		reconcileWith(good, "cache-rotate-lost")
		rotated := getSecret(cachepkg.AuthSecretName(cache))
		Expect(rotated.Data[cachepkg.AuthSecretPreviousPasswordKey]).To(Equal(first))
		Expect(rotated.Data[cachepkg.AuthSecretPasswordKey]).NotTo(Equal(first))
		Expect(rotatedOf(getCache("cache-rotate-lost")).Reason).To(Equal(ReasonPreviousPasswordValid))
		Expect(getValkeyCluster("cache-rotate-lost").Spec.ACL.Users[1].Password.Secret.Keys).To(Equal([]string{cachepkg.AuthSecretPasswordKey, cachepkg.AuthSecretPreviousPasswordKey}))
	})
})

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
	deployment := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: valkeyOperatorDeployment, Namespace: cachepkg.OperatorNamespace, Labels: valkeyOperatorPodLabels},
		Spec: appsv1.DeploymentSpec{
			Replicas: ptr.To(int32(1)),
			Selector: &metav1.LabelSelector{MatchLabels: valkeyOperatorPodLabels},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: valkeyOperatorPodLabels},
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
	for _, key := range []string{"users", "replicas"} {
		if _, found, _ := unstructured.NestedFieldNoCopy(cluster.Object, "spec", key); found {
			fields = append(fields, key)
		}
	}

	return fields
}

// storeLegacyValkeyCluster stores the ValkeyCluster of a Cache with spec.users
// and one replica in spec.replicas. The CRD rejects a new value in either
// field, so the rules are off during the write, as in the CRD before v0.10.0.
// The function waits until the API server enforces the rules again: the
// stored object is one it now accepts only unchanged.
func storeLegacyValkeyCluster(cache *cachev1alpha1.Cache, users []any) {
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
	Eventually(func() error { return applyLegacyValkeyCluster(cache, 1, users) }, crdChangeTimeout).Should(Succeed())
	setRules(original)
	Eventually(func() error {
		return applyLegacyValkeyCluster(cache, 2, users, client.DryRunAll)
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
	Expect(utilyaml.Unmarshal(raw, &old)).To(Succeed())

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
	It("does not re-create a ValkeyCluster deleted after the read, and runs the gate on the next reconcile", func() {
		cache := newCache("cache-gate-deleted", nil)
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })
		reconcile("cache-gate-deleted")
		setValkeyOperator("v0.5.0", true)
		DeferCleanup(func() { setValkeyOperator("v0.10.0", true) })

		result := reconcileThrough(interceptor.Funcs{
			Apply: func(callCtx context.Context, c client.WithWatch, obj runtime.ApplyConfiguration, opts ...client.ApplyOption) error {
				if kind, ok := obj.(interface{ GetKind() string }); ok && kind.GetKind() == "ValkeyCluster" {
					Expect(client.IgnoreNotFound(c.Delete(callCtx, &valkeyv1alpha1.ValkeyCluster{
						ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: "cache-gate-deleted"},
					}))).To(Succeed())
				}
				return c.Apply(callCtx, obj, opts...)
			},
		}, "cache-gate-deleted")

		Expect(result.RequeueAfter).To(Equal(staleWriteRecheckInterval))
		Expect(notFound("cache-gate-deleted", &valkeyv1alpha1.ValkeyCluster{})).To(BeTrue())

		result = reconcileWith(newReconciler(), "cache-gate-deleted")
		Expect(result.RequeueAfter).To(Equal(upstreamRecheckInterval))
		Expect(notFound("cache-gate-deleted", &valkeyv1alpha1.ValkeyCluster{})).To(BeTrue())
		Expect(readyOf(getCache("cache-gate-deleted")).Reason).To(Equal(ReasonUpstreamSpecMismatch))
	})

	It("reads again when the ValkeyCluster was replaced after the read", func() {
		cache := newCache("cache-cluster-replaced", nil)
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })
		reconcile("cache-cluster-replaced")
		var replacedUID types.UID

		result := reconcileThrough(interceptor.Funcs{
			Apply: func(callCtx context.Context, c client.WithWatch, obj runtime.ApplyConfiguration, opts ...client.ApplyOption) error {
				if kind, ok := obj.(interface{ GetKind() string }); ok && kind.GetKind() == "ValkeyCluster" && replacedUID == "" {
					stored := getValkeyCluster("cache-cluster-replaced")
					Expect(c.Delete(callCtx, stored)).To(Succeed())
					stored.ResourceVersion, stored.UID, stored.ManagedFields = "", "", nil
					Expect(c.Create(callCtx, stored)).To(Succeed())
					replacedUID = stored.UID
				}
				return c.Apply(callCtx, obj, opts...)
			},
		}, "cache-cluster-replaced")

		Expect(result.RequeueAfter).To(Equal(staleWriteRecheckInterval))
		Expect(getValkeyCluster("cache-cluster-replaced").UID).To(Equal(replacedUID))
		Expect(readyOf(getCache("cache-cluster-replaced")).Reason).To(Equal(ReasonProvisioning))

		reconcile("cache-cluster-replaced")
		Expect(readyOf(getCache("cache-cluster-replaced")).Reason).To(Equal(ReasonProvisioning))
	})

	It("updates an ACL-format ValkeyCluster that still exists without the gate", func() {
		cache := newCache("cache-gate-unchanged", nil)
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })
		reconcile("cache-gate-unchanged")
		setValkeyOperator("v0.5.0", true)
		DeferCleanup(func() { setValkeyOperator("v0.10.0", true) })
		stored := getCache("cache-gate-unchanged")
		stored.Spec.Size = cachev1alpha1.CacheSizeLarge
		Expect(k8sClient.Update(ctx, stored)).To(Succeed())

		reconcile("cache-gate-unchanged")

		Expect(getValkeyCluster("cache-gate-unchanged").Spec.ReplicasPerShard).To(Equal(cachepkg.ProfileFor(cachev1alpha1.CacheSizeLarge).Replicas))
		Expect(readyOf(getCache("cache-gate-unchanged")).Reason).To(Equal(ReasonProvisioning))
	})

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
		storeLegacyValkeyCluster(getCache("cache-rolling-operator"), legacyUsers(cache))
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
		storeLegacyValkeyCluster(getCache("cache-rotate-blocked"),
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

	It("does not wait for a finished valkey-operator pod that is left until garbage collection", func() {
		cache := newCache("cache-failed-operator-pod", nil)
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })
		evicted := createValkeyOperatorPod("valkey-operator-evicted", nil)
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, evicted)).To(Succeed()) })
		evicted.Status.Phase = corev1.PodFailed
		evicted.Status.Reason = "Evicted"
		Expect(k8sClient.Status().Update(ctx, evicted)).To(Succeed())

		result := reconcileWith(newReconciler(), "cache-failed-operator-pod")

		Expect(result.RequeueAfter).NotTo(Equal(upstreamRecheckInterval))
		Expect(getValkeyCluster("cache-failed-operator-pod").Spec.ACL).NotTo(BeNil())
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
		storeLegacyValkeyCluster(getCache("cache-legacy"), legacyUsers(cache))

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
		storeLegacyValkeyCluster(getCache("cache-legacy-staged"), legacyUsers(cache, keys...))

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

	It("reports bus objects of the same names that the Cache does not control, keeps them, and recovers once they are gone", func() {
		cache := newCache("cache-mesh-foreign", nil)
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })
		foreign := cachepkg.BuildUnmeshedBusPolicies(cache, []string{"10.240.9.9"})
		for _, obj := range []client.Object{foreign.Authentication, foreign.Policy} {
			Expect(k8sClient.Create(ctx, obj)).To(Succeed())
			DeferCleanup(func() { Expect(client.IgnoreNotFound(k8sClient.Delete(ctx, obj))).To(Succeed()) })
		}
		createValkeyPod(cache, "valkey-cache-mesh-foreign-0-0-0", true, "10.240.0.50")

		result := reconcileWith(newReconciler(), "cache-mesh-foreign")

		Expect(result.RequeueAfter).To(Equal(foreignObjectRecheckInterval))
		mustGet(cachepkg.PodNetworkAuthenticationName(cache), &policyv1alpha1.NetworkAuthentication{})
		mustGet(cachepkg.UnmeshedBusPolicyName(cache), &policyv1alpha1.AuthorizationPolicy{})
		ready := readyOf(getCache("cache-mesh-foreign"))
		Expect(ready.Reason).To(Equal(ReasonForeignObject))
		Expect(ready.Message).To(ContainSubstring("AuthorizationPolicy default/" + cachepkg.UnmeshedBusPolicyName(cache)))
		Expect(ready.Message).To(ContainSubstring("NetworkAuthentication default/" + cachepkg.PodNetworkAuthenticationName(cache)))
		getSecret(cachepkg.AuthSecretName(cache))
		cluster := getValkeyCluster("cache-mesh-foreign")

		cluster.Status.State = valkeyv1alpha1.ClusterStateReady
		Expect(k8sClient.Status().Update(ctx, cluster)).To(Succeed())
		result = reconcileWith(newReconciler(), "cache-mesh-foreign")
		Expect(result.RequeueAfter).To(Equal(foreignObjectRecheckInterval))
		ready = readyOf(getCache("cache-mesh-foreign"))
		Expect(ready.Status).To(Equal(metav1.ConditionFalse))
		Expect(ready.Reason).To(Equal(ReasonForeignObject))
		Expect(ready.Message).To(HaveSuffix("\nValkeyCluster ValkeyReady: the Valkey instance is ready"))

		Expect(k8sClient.Delete(ctx, foreign.Policy)).To(Succeed())
		Expect(k8sClient.Delete(ctx, foreign.Authentication)).To(Succeed())
		reconcile("cache-mesh-foreign")

		Expect(readyOf(getCache("cache-mesh-foreign")).Reason).To(Equal(ReasonValkeyReady))
	})

	It("does not overwrite bus objects of the same names that the Cache does not control, and recovers once they are gone", func() {
		cache := newCache("cache-mesh-taken", nil)
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })
		foreign := cachepkg.BuildUnmeshedBusPolicies(cache, []string{"10.240.9.9"})
		Expect(k8sClient.Create(ctx, foreign.Authentication)).To(Succeed())
		DeferCleanup(func() { Expect(client.IgnoreNotFound(k8sClient.Delete(ctx, foreign.Authentication))).To(Succeed()) })
		createValkeyPod(cache, "valkey-cache-mesh-taken-0-0-0", false, "10.240.0.60")

		result := reconcileWith(newReconciler(), "cache-mesh-taken")

		Expect(result.RequeueAfter).To(Equal(foreignObjectRecheckInterval))
		var authentication policyv1alpha1.NetworkAuthentication
		mustGet(cachepkg.PodNetworkAuthenticationName(cache), &authentication)
		Expect(networksOf(&authentication)).To(Equal([]string{"10.240.9.9/32"}))
		Expect(authentication.OwnerReferences).To(BeEmpty())
		Expect(notFound(cachepkg.UnmeshedBusPolicyName(cache), &policyv1alpha1.AuthorizationPolicy{})).To(BeTrue())
		ready := readyOf(getCache("cache-mesh-taken"))
		Expect(ready.Reason).To(Equal(ReasonForeignObject))
		Expect(ready.Message).To(ContainSubstring("NetworkAuthentication default/" + cachepkg.PodNetworkAuthenticationName(cache)))
		getSecret(cachepkg.AuthSecretName(cache))
		getValkeyCluster("cache-mesh-taken")

		Expect(k8sClient.Delete(ctx, foreign.Authentication)).To(Succeed())
		reconcile("cache-mesh-taken")

		mustGet(cachepkg.PodNetworkAuthenticationName(cache), &authentication)
		Expect(metav1.IsControlledBy(&authentication, getCache("cache-mesh-taken"))).To(BeTrue())
		Expect(networksOf(&authentication)).To(Equal([]string{"10.240.0.60/32"}))
		Expect(readyOf(getCache("cache-mesh-taken")).Reason).NotTo(Equal(ReasonForeignObject))
	})

	It("deletes its bus policy when the authentication of the same name belongs to another owner", func() {
		cache := newCache("cache-mesh-auth-taken", nil)
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })
		unmeshed := createValkeyPod(cache, "valkey-cache-mesh-auth-taken-0-0-0", false, "10.240.0.85")
		reconcile("cache-mesh-auth-taken")
		mustGet(cachepkg.UnmeshedBusPolicyName(cache), &policyv1alpha1.AuthorizationPolicy{})
		var authentication policyv1alpha1.NetworkAuthentication
		mustGet(cachepkg.PodNetworkAuthenticationName(cache), &authentication)
		Expect(k8sClient.Delete(ctx, &authentication)).To(Succeed())
		foreign := cachepkg.BuildUnmeshedBusPolicies(cache, []string{"10.240.9.9"}).Authentication
		Expect(k8sClient.Create(ctx, foreign)).To(Succeed())
		DeferCleanup(func() { Expect(client.IgnoreNotFound(k8sClient.Delete(ctx, foreign))).To(Succeed()) })

		expectOnlyForeignAuthentication := func() {
			result := reconcileWith(newReconciler(), "cache-mesh-auth-taken")
			Expect(result.RequeueAfter).To(Equal(foreignObjectRecheckInterval))
			Expect(notFound(cachepkg.UnmeshedBusPolicyName(cache), &policyv1alpha1.AuthorizationPolicy{})).To(BeTrue())
			var kept policyv1alpha1.NetworkAuthentication
			mustGet(cachepkg.PodNetworkAuthenticationName(cache), &kept)
			Expect(kept.UID).To(Equal(foreign.UID))
			Expect(kept.ResourceVersion).To(Equal(foreign.ResourceVersion))
			ready := readyOf(getCache("cache-mesh-auth-taken"))
			Expect(ready.Reason).To(Equal(ReasonForeignObject))
			Expect(ready.Message).To(ContainSubstring("NetworkAuthentication default/" + cachepkg.PodNetworkAuthenticationName(cache)))
		}
		expectOnlyForeignAuthentication()

		Expect(k8sClient.Delete(ctx, unmeshed)).To(Succeed())
		createValkeyPod(cache, "valkey-cache-mesh-auth-taken-0-0-1", true, "10.240.0.86")
		expectOnlyForeignAuthentication()
	})

	It("does not write over an object that another owner created after the read", func() {
		cache := newCache("cache-mesh-race-create", nil)
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })
		createValkeyPod(cache, "valkey-cache-mesh-race-create-0-0-0", false, "10.240.0.80")
		foreign := cachepkg.BuildUnmeshedBusPolicies(cache, []string{"10.240.9.9"})
		DeferCleanup(func() { Expect(client.IgnoreNotFound(k8sClient.Delete(ctx, foreign.Authentication))).To(Succeed()) })

		result := reconcileThrough(interceptor.Funcs{
			Create: func(callCtx context.Context, c client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
				if _, ok := obj.(*policyv1alpha1.NetworkAuthentication); ok {
					Expect(c.Create(callCtx, foreign.Authentication)).To(Succeed())
				}
				return c.Create(callCtx, obj, opts...)
			},
		}, "cache-mesh-race-create")

		Expect(result.RequeueAfter).To(Equal(staleWriteRecheckInterval))
		var authentication policyv1alpha1.NetworkAuthentication
		mustGet(cachepkg.PodNetworkAuthenticationName(cache), &authentication)
		Expect(authentication.OwnerReferences).To(BeEmpty())
		Expect(networksOf(&authentication)).To(Equal([]string{"10.240.9.9/32"}))
		Expect(notFound(cachepkg.UnmeshedBusPolicyName(cache), &policyv1alpha1.AuthorizationPolicy{})).To(BeTrue())

		reconcileWith(newReconciler(), "cache-mesh-race-create")
		Expect(readyOf(getCache("cache-mesh-race-create")).Reason).To(Equal(ReasonForeignObject))
	})

	It("does not apply over an object that changed after the read, and applies on the next reconcile", func() {
		cache := newCache("cache-mesh-race-apply", nil)
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })
		createValkeyPod(cache, "valkey-cache-mesh-race-apply-0-0-0", false, "10.240.0.90")
		reconcile("cache-mesh-race-apply")
		createValkeyPod(cache, "valkey-cache-mesh-race-apply-0-1-0", false, "10.240.0.91")

		result := reconcileThrough(interceptor.Funcs{
			Apply: func(callCtx context.Context, c client.WithWatch, obj runtime.ApplyConfiguration, opts ...client.ApplyOption) error {
				if kind, ok := obj.(interface{ GetKind() string }); ok && kind.GetKind() == "NetworkAuthentication" {
					touchBusObject(cachepkg.PodNetworkAuthenticationName(cache), &policyv1alpha1.NetworkAuthentication{})
				}
				return c.Apply(callCtx, obj, opts...)
			},
		}, "cache-mesh-race-apply")

		Expect(result.RequeueAfter).To(Equal(staleWriteRecheckInterval))
		var authentication policyv1alpha1.NetworkAuthentication
		mustGet(cachepkg.PodNetworkAuthenticationName(cache), &authentication)
		Expect(networksOf(&authentication)).To(Equal([]string{"10.240.0.90/32"}))

		reconcile("cache-mesh-race-apply")
		mustGet(cachepkg.PodNetworkAuthenticationName(cache), &authentication)
		Expect(networksOf(&authentication)).To(Equal([]string{"10.240.0.90/32", "10.240.0.91/32"}))
	})

	It("does not delete an object that changed after the read, and deletes it on the next reconcile", func() {
		cache := newCache("cache-mesh-race-delete", nil)
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })
		unmeshed := createValkeyPod(cache, "valkey-cache-mesh-race-delete-0-0-0", false, "10.240.0.95")
		reconcile("cache-mesh-race-delete")
		Expect(k8sClient.Delete(ctx, unmeshed)).To(Succeed())
		createValkeyPod(cache, "valkey-cache-mesh-race-delete-0-0-1", true, "10.240.0.96")

		result := reconcileThrough(interceptor.Funcs{
			Delete: func(callCtx context.Context, c client.WithWatch, obj client.Object, opts ...client.DeleteOption) error {
				if _, ok := obj.(*policyv1alpha1.AuthorizationPolicy); ok {
					touchBusObject(obj.GetName(), &policyv1alpha1.AuthorizationPolicy{})
				}
				return c.Delete(callCtx, obj, opts...)
			},
		}, "cache-mesh-race-delete")

		Expect(result.RequeueAfter).To(Equal(staleWriteRecheckInterval))
		mustGet(cachepkg.UnmeshedBusPolicyName(cache), &policyv1alpha1.AuthorizationPolicy{})

		reconcile("cache-mesh-race-delete")
		Expect(notFound(cachepkg.UnmeshedBusPolicyName(cache), &policyv1alpha1.AuthorizationPolicy{})).To(BeTrue())
		Expect(notFound(cachepkg.PodNetworkAuthenticationName(cache), &policyv1alpha1.NetworkAuthentication{})).To(BeTrue())
	})

	It("lists the IP of a pod without a proxy even when a later step fails", func() {
		cache := newCache("cache-mesh-secret-fails", nil)
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })
		createValkeyPod(cache, "valkey-cache-mesh-secret-fails-0-0-0", false, "10.240.0.70")

		watchClient, err := client.NewWithWatch(cfg, client.Options{Scheme: k8sClient.Scheme()})
		Expect(err).NotTo(HaveOccurred())
		failing := interceptor.NewClient(watchClient, interceptor.Funcs{
			Create: func(callCtx context.Context, c client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
				if _, isSecret := obj.(*corev1.Secret); isSecret {
					return errors.New("secrets are denied")
				}
				return c.Create(callCtx, obj, opts...)
			},
		})
		reconciler := newReconciler()
		reconciler.Client = failing
		_, err = reconciler.Reconcile(ctx, ctrl.Request{
			NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "cache-mesh-secret-fails"},
		})

		Expect(err).To(MatchError(ContainSubstring("secrets are denied")))
		var authentication policyv1alpha1.NetworkAuthentication
		mustGet(cachepkg.PodNetworkAuthenticationName(cache), &authentication)
		Expect(networksOf(&authentication)).To(Equal([]string{"10.240.0.70/32"}))
		mustGet(cachepkg.UnmeshedBusPolicyName(cache), &policyv1alpha1.AuthorizationPolicy{})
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

const (
	managerNamespace = "manager-test"
	// operatorUser is the service account the operator runs as.
	operatorUser = "system:serviceaccount:dis-cache-operator-system:dis-cache-operator-controller-manager"
)

// grantOperatorRole binds the ClusterRole in config/rbac/role.yaml to the
// operator's service account.
func grantOperatorRole() {
	raw, err := os.ReadFile(filepath.Join("..", "..", "config", "rbac", "role.yaml"))
	Expect(err).NotTo(HaveOccurred())
	var role rbacv1.ClusterRole
	Expect(utilyaml.Unmarshal(raw, &role)).To(Succeed())
	Expect(k8sClient.Create(ctx, &role)).To(Succeed())
	DeferCleanup(func() { Expect(k8sClient.Delete(ctx, &role)).To(Succeed()) })

	binding := &rbacv1.ClusterRoleBinding{
		ObjectMeta: metav1.ObjectMeta{Name: role.Name},
		RoleRef:    rbacv1.RoleRef{APIGroup: rbacv1.GroupName, Kind: "ClusterRole", Name: role.Name},
		Subjects: []rbacv1.Subject{{
			Kind: rbacv1.ServiceAccountKind, Namespace: "dis-cache-operator-system", Name: "dis-cache-operator-controller-manager",
		}},
	}
	Expect(k8sClient.Create(ctx, binding)).To(Succeed())
	DeferCleanup(func() { Expect(k8sClient.Delete(ctx, binding)).To(Succeed()) })
}

// startOperator runs the operator as main.go builds it, as the operator's
// service account, until the spec ends.
func startOperator() ctrl.Manager {
	user, err := testEnv.AddUser(envtest.User{Name: operatorUser, Groups: []string{"system:serviceaccounts"}}, cfg)
	Expect(err).NotTo(HaveOccurred())

	options := ManagerOptions(k8sClient.Scheme())
	options.Metrics = metricsserver.Options{BindAddress: "0"}
	mgr, err := ctrl.NewManager(user.Config(), options)
	Expect(err).NotTo(HaveOccurred())
	Expect((&CacheReconciler{
		Client:    mgr.GetClient(),
		APIReader: mgr.GetAPIReader(),
		Scheme:    mgr.GetScheme(),
		Images:    cachepkg.Images{Valkey: "registry.example/valkey:9"},
		Scraper:   cachepkg.Scraper{Namespace: "observability", ServiceAccount: "collector"},
	}).SetupWithManager(mgr)).To(Succeed())

	managerCtx, stop := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() {
		defer GinkgoRecover()
		done <- mgr.Start(managerCtx)
	}()
	DeferCleanup(func() {
		stop()
		Eventually(done, 30*time.Second).Should(Receive(Not(HaveOccurred())))
	})

	return mgr
}

func managedBy(obj client.Object, manager string) bool {
	for _, entry := range obj.GetManagedFields() {
		if entry.Manager == manager {
			return true
		}
	}

	return false
}

var _ = Describe("Operator manager", Serial, func() {
	It("creates the bus objects for the pods without a proxy, follows their IPs, and deletes them when a pod event shows every pod meshed", func() {
		Expect(k8sClient.Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: managerNamespace}})).To(Succeed())
		cache := newCache("bff", func(c *cachev1alpha1.Cache) { c.Namespace = managerNamespace })

		// The replica rolled into the mesh, the primary did not.
		primary := createValkeyPod(cache, "valkey-bff-0-0-0", false, "10.240.0.40")
		createValkeyPod(cache, "valkey-bff-0-1-1", true, "10.240.0.41")
		starting := createValkeyPod(cache, "valkey-bff-0-2-0", false)
		other := &corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{Name: "app", Namespace: managerNamespace},
			Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: "app", Image: "app"}}},
		}
		Expect(k8sClient.Create(ctx, other)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, other)).To(Succeed()) })

		grantOperatorRole()
		mgr := startOperator()
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })

		By("reading the valkey-operator Deployment uncached with a get on one name")
		Eventually(func(g Gomega) {
			var cluster valkeyv1alpha1.ValkeyCluster
			g.Expect(k8sClient.Get(ctx, types.NamespacedName{Namespace: managerNamespace, Name: "bff"}, &cluster)).To(Succeed())
		}, 30*time.Second).Should(Succeed())

		By("creating the objects controlled by the Cache")
		stored := getCacheIn(managerNamespace, "bff")
		for name, obj := range map[string]client.Object{
			cachepkg.PodNetworkAuthenticationName(cache): &policyv1alpha1.NetworkAuthentication{},
			cachepkg.UnmeshedBusPolicyName(cache):        &policyv1alpha1.AuthorizationPolicy{},
		} {
			Eventually(func(g Gomega) {
				g.Expect(k8sClient.Get(ctx, types.NamespacedName{Namespace: managerNamespace, Name: name}, obj)).To(Succeed())
				g.Expect(metav1.IsControlledBy(obj, stored)).To(BeTrue())
				g.Expect(managedBy(obj, fieldOwner)).To(BeTrue())
			}, 30*time.Second).Should(Succeed())
		}

		By("caching only the Valkey pods")
		var cached corev1.PodList
		Expect(mgr.GetCache().List(ctx, &cached, client.InNamespace(managerNamespace))).To(Succeed())
		names := make([]string, 0, len(cached.Items))
		for _, pod := range cached.Items {
			names = append(names, pod.Name)
		}
		Expect(names).To(ConsistOf("valkey-bff-0-0-0", "valkey-bff-0-1-1", "valkey-bff-0-2-0"))

		authenticationKey := types.NamespacedName{Namespace: managerNamespace, Name: cachepkg.PodNetworkAuthenticationName(cache)}
		By("listing the IP of a pod without a proxy once the pod has one")
		setPodIPs(starting, "10.240.0.42", "fd10:59f0:8c79:240::2a")
		Eventually(func(g Gomega) {
			var authentication policyv1alpha1.NetworkAuthentication
			g.Expect(k8sClient.Get(ctx, authenticationKey, &authentication)).To(Succeed())
			g.Expect(networksOf(&authentication)).To(Equal([]string{"10.240.0.40/32", "10.240.0.42/32", "fd10:59f0:8c79:240::2a/128"}))
		}, 30*time.Second).Should(Succeed())

		By("deleting both objects after the pods roll into the mesh")
		Expect(k8sClient.Delete(ctx, starting)).To(Succeed())
		Expect(k8sClient.Delete(ctx, primary)).To(Succeed())
		createValkeyPod(cache, "valkey-bff-0-0-1", true, "10.240.0.43")
		Eventually(func(g Gomega) {
			for name, obj := range map[string]client.Object{
				cachepkg.PodNetworkAuthenticationName(cache): &policyv1alpha1.NetworkAuthentication{},
				cachepkg.UnmeshedBusPolicyName(cache):        &policyv1alpha1.AuthorizationPolicy{},
			} {
				err := k8sClient.Get(ctx, types.NamespacedName{Namespace: managerNamespace, Name: name}, obj)
				g.Expect(apierrors.IsNotFound(err)).To(BeTrue(), name)
			}
		}, 30*time.Second).Should(Succeed())
	})
})

func getCacheIn(namespace, name string) *cachev1alpha1.Cache {
	var cache cachev1alpha1.Cache
	ExpectWithOffset(1, k8sClient.Get(ctx, types.NamespacedName{Namespace: namespace, Name: name}, &cache)).To(Succeed())

	return &cache
}

func TestValkeyPodSelector(t *testing.T) {
	t.Parallel()

	selector := valkeyPodSelector()
	tests := []struct {
		labels labels.Set
		want   bool
	}{
		{labels: labels.Set{cachepkg.ValkeyClusterLabel: "app-one-cache"}, want: true},
		{labels: labels.Set{cachepkg.ValkeyClusterLabel: "app-one-cache", "app": "web"}, want: true},
		{labels: labels.Set{"app": "web"}, want: false},
		{labels: labels.Set{}, want: false},
	}
	for _, tt := range tests {
		if got := selector.Matches(tt.labels); got != tt.want {
			t.Errorf("%v: want %v, got %v", tt.labels, tt.want, got)
		}
	}
}

func TestStaleWrite(t *testing.T) {
	t.Parallel()

	gk := schema.GroupKind{Group: "valkey.io", Kind: "ValkeyCluster"}
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{name: "conflict", err: apierrors.NewConflict(schema.GroupResource{}, "c", errors.New("changed")), want: true},
		{name: "already exists", err: apierrors.NewAlreadyExists(schema.GroupResource{}, "c"), want: true},
		{name: "replaced object", err: apierrors.NewInvalid(gk, "c", field.ErrorList{field.Invalid(field.NewPath("metadata", "uid"), "a", "field is immutable")}), want: true},
		{name: "invalid spec", err: apierrors.NewInvalid(gk, "c", field.ErrorList{field.Invalid(field.NewPath("spec", "users"), "a", "deprecated")}), want: false},
		{name: "other error", err: errors.New("connection refused"), want: false},
	}
	for _, tt := range tests {
		if got := staleWrite(tt.err); got != tt.want {
			t.Errorf("%s: want %v, got %v", tt.name, tt.want, got)
		}
	}
}

func TestMeshProxyChanged(t *testing.T) {
	t.Parallel()

	pod := func(annotations map[string]string, podIPs ...string) *corev1.Pod {
		pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Annotations: annotations}}
		for _, ip := range podIPs {
			pod.Status.PodIPs = append(pod.Status.PodIPs, corev1.PodIP{IP: ip})
		}
		return pod
	}
	unmeshed := pod(nil)
	meshed := pod(map[string]string{cachepkg.MeshProxyAnnotation: "edge-26.4.1"})
	upgraded := pod(map[string]string{cachepkg.MeshProxyAnnotation: "edge-26.5.1"})
	touched := pod(map[string]string{"other": "value"})
	labeled := func(cluster string) *corev1.Pod {
		pod := pod(nil)
		pod.Labels = map[string]string{cachepkg.ValkeyClusterLabel: cluster, "other": cluster}
		return pod
	}
	relabeled := labeled("cache-a")
	relabeled.Labels["other"] = "changed"
	addressed := pod(nil, "10.240.0.7")
	dualStack := pod(nil, "10.240.0.7", "fd10:59f0:8c79:240::7")

	pred := meshProxyChanged()
	tests := []struct {
		name     string
		old, new client.Object
		want     bool
	}{
		{name: "proxy added", old: unmeshed, new: meshed, want: true},
		{name: "proxy removed", old: meshed, new: unmeshed, want: true},
		{name: "proxy version changed", old: meshed, new: upgraded, want: false},
		{name: "other annotation", old: unmeshed, new: touched, want: false},
		{name: "cluster label changed", old: labeled("cache-a"), new: labeled("cache-b"), want: true},
		{name: "other label changed", old: labeled("cache-a"), new: relabeled, want: false},
		{name: "pod IP assigned", old: unmeshed, new: addressed, want: true},
		{name: "pod IP added", old: addressed, new: dualStack, want: true},
		{name: "same pod IPs", old: dualStack, new: pod(nil, "10.240.0.7", "fd10:59f0:8c79:240::7"), want: false},
	}
	for _, tt := range tests {
		if got := pred.Update(event.UpdateEvent{ObjectOld: tt.old, ObjectNew: tt.new}); got != tt.want {
			t.Errorf("%s: want %v, got %v", tt.name, tt.want, got)
		}
	}
	if !pred.Create(event.CreateEvent{Object: meshed}) {
		t.Error("a new pod must pass")
	}
	if !pred.Delete(event.DeleteEvent{Object: unmeshed}) {
		t.Error("a deleted pod must pass")
	}
}
