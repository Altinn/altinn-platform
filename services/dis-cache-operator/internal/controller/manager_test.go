package controller

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	policyv1alpha1 "github.com/linkerd/linkerd2/controller/gen/apis/policy/v1alpha1"
	valkeyv1alpha1 "github.com/valkey-io/valkey-operator/api/v1alpha1"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/yaml"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/apiutil"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
	"sigs.k8s.io/controller-runtime/pkg/event"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"

	cachev1alpha1 "github.com/Altinn/altinn-platform/services/dis-cache-operator/api/v1alpha1"
	cachepkg "github.com/Altinn/altinn-platform/services/dis-cache-operator/internal/cache"
)

const (
	managerNamespace = "manager-test"
	// operatorUser is the service account the operator runs as.
	operatorUser = "system:serviceaccount:dis-cache-operator-system:dis-cache-operator-controller-manager"
	// manualFieldManager is the field manager of the transitional objects
	// that were applied by hand before this operator version.
	manualFieldManager = "manual-transitional-bus"
)

// grantOperatorRole binds the ClusterRole in config/rbac/role.yaml to the
// operator's service account.
func grantOperatorRole() {
	raw, err := os.ReadFile(filepath.Join("..", "..", "config", "rbac", "role.yaml"))
	Expect(err).NotTo(HaveOccurred())
	var role rbacv1.ClusterRole
	Expect(yaml.Unmarshal(raw, &role)).To(Succeed())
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
		Client:  mgr.GetClient(),
		Scheme:  mgr.GetScheme(),
		Images:  cachepkg.Images{Valkey: "registry.example/valkey:9"},
		Scraper: cachepkg.Scraper{Namespace: "observability", ServiceAccount: "collector"},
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

// applyByHand applies obj without an owner, under another field manager, as
// the remedy for a stalled roll does.
func applyByHand(obj client.Object) {
	gvk, err := apiutil.GVKForObject(obj, k8sClient.Scheme())
	Expect(err).NotTo(HaveOccurred())
	obj.GetObjectKind().SetGroupVersionKind(gvk)
	content, err := runtime.DefaultUnstructuredConverter.ToUnstructured(obj)
	Expect(err).NotTo(HaveOccurred())
	applied := client.ApplyConfigurationFromUnstructured(&unstructured.Unstructured{Object: content})
	Expect(k8sClient.Apply(ctx, applied, client.FieldOwner(manualFieldManager))).To(Succeed())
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
	It("adopts hand-applied bus objects, follows the pod IPs, and deletes them when a pod event shows every pod meshed", func() {
		Expect(k8sClient.Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: managerNamespace}})).To(Succeed())
		cache := newCache("bff", func(c *cachev1alpha1.Cache) { c.Namespace = managerNamespace })

		// The at23 state: the replica rolled into the mesh, the primary did
		// not, and the transitional objects were applied by hand.
		primary := createValkeyPod(cache, "valkey-bff-0-0-0", false, "10.240.0.40")
		createValkeyPod(cache, "valkey-bff-0-1-1", true, "10.240.0.41")
		starting := createValkeyPod(cache, "valkey-bff-0-2-0", false)
		other := &corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{Name: "app", Namespace: managerNamespace},
			Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: "app", Image: "app"}}},
		}
		Expect(k8sClient.Create(ctx, other)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, other)).To(Succeed()) })
		byHand := cachepkg.BuildUnmeshedBusPolicies(cache, []string{"10.240.0.40"})
		applyByHand(byHand.Authentication)
		applyByHand(byHand.Policy)

		grantOperatorRole()
		mgr := startOperator()
		Expect(k8sClient.Create(ctx, cache)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, cache)).To(Succeed()) })

		By("reading the valkey-operator Deployment uncached with a get on one name")
		Eventually(func(g Gomega) {
			var cluster valkeyv1alpha1.ValkeyCluster
			g.Expect(k8sClient.Get(ctx, types.NamespacedName{Namespace: managerNamespace, Name: "bff"}, &cluster)).To(Succeed())
		}, 30*time.Second).Should(Succeed())

		By("adopting the hand-applied objects")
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
