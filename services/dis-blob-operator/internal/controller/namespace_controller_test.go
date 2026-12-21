package controller

import (
	"context"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/utils/ptr"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
	ctrlconfig "sigs.k8s.io/controller-runtime/pkg/config"
	"sigs.k8s.io/controller-runtime/pkg/event"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"

	blobv1alpha1 "github.com/Altinn/altinn-platform/services/dis-blob-operator/api/v1alpha1"
	"github.com/Altinn/altinn-platform/services/dis-blob-operator/internal/blob"
	"github.com/Altinn/altinn-platform/services/dis-blob-operator/internal/config"
)

// createNamespace creates a namespace for one spec. envtest cannot delete a
// namespace, so the API server adds a random suffix to generateName.
func createNamespace(generateName string) string {
	namespace := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{GenerateName: generateName}}
	Expect(k8sClient.Create(ctx, namespace)).To(Succeed())
	return namespace.Name
}

func quotaKey(namespace string) client.ObjectKey {
	return client.ObjectKey{Namespace: namespace, Name: blob.ResourceQuotaName}
}

func getQuota(namespace string) *corev1.ResourceQuota {
	var quota corev1.ResourceQuota
	Expect(k8sClient.Get(ctx, quotaKey(namespace), &quota)).To(Succeed())
	return &quota
}

func expectNoQuota(namespace string) {
	err := k8sClient.Get(ctx, quotaKey(namespace), &corev1.ResourceQuota{})
	Expect(apierrors.IsNotFound(err)).To(BeTrue(), "expected NotFound, got %v", err)
}

func accountLimit(quota *corev1.ResourceQuota) int64 {
	limit := quota.Spec.Hard[blob.StorageAccountCountResource]
	return limit.Value()
}

// foreignQuota creates a dis-blob quota without the managed-by label.
func foreignQuota(namespace string) {
	foreign := &corev1.ResourceQuota{
		ObjectMeta: metav1.ObjectMeta{Name: blob.ResourceQuotaName, Namespace: namespace},
		Spec: corev1.ResourceQuotaSpec{Hard: corev1.ResourceList{
			blob.StorageAccountCountResource: resource.MustParse("5"),
		}},
	}
	Expect(k8sClient.Create(ctx, foreign)).To(Succeed())
}

func expectForeignQuota(namespace string) {
	stored := getQuota(namespace)
	Expect(stored.Labels).To(BeEmpty())
	Expect(accountLimit(stored)).To(BeEquivalentTo(5))
}

// hidingClient returns a client whose Get does not find a ResourceQuota for
// which hidden is true, as the manager cache would not. A hidden quota leaves
// obj as it is, as a cache miss does.
func hidingClient(hidden func(client.Object) bool) client.Client {
	direct, err := client.NewWithWatch(cfg, client.Options{Scheme: k8sClient.Scheme()})
	Expect(err).NotTo(HaveOccurred())
	return interceptor.NewClient(direct, interceptor.Funcs{
		Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, obj client.Object,
			opts ...client.GetOption) error {
			quota, ok := obj.(*corev1.ResourceQuota)
			if !ok {
				return c.Get(ctx, key, obj, opts...)
			}
			stored := &corev1.ResourceQuota{}
			if err := c.Get(ctx, key, stored, opts...); err != nil {
				return err
			}
			if hidden(stored) {
				return apierrors.NewNotFound(corev1.Resource("resourcequotas"), key.Name)
			}
			stored.DeepCopyInto(quota)
			return nil
		},
	})
}

var _ = Describe("Namespace reconciler", func() {
	var r *NamespaceReconciler
	reconcile := func(namespace string) {
		_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKey{Name: namespace}})
		Expect(err).NotTo(HaveOccurred())
	}

	BeforeEach(func() {
		r = &NamespaceReconciler{
			Client:    k8sClient,
			APIReader: k8sClient,
			Config:    config.OperatorConfig{MaxAccountsPerNamespace: 10},
		}
	})

	It("returns cleanly for a product namespace that does not exist", func() {
		reconcile("product-missing")
	})

	It("creates the quota with the configured limit in a product namespace and none in another namespace", func() {
		product, other := createNamespace("product-team-"), createNamespace("team-")
		reconcile(product)
		reconcile(other)

		quota := getQuota(product)
		Expect(quota.Labels).To(HaveKeyWithValue(blob.ManagedByLabel, blob.ManagedByValue))
		Expect(quota.OwnerReferences).To(BeEmpty())
		Expect(quota.Spec.Hard).To(HaveLen(1))
		Expect(accountLimit(quota)).To(BeEquivalentTo(10))
		expectNoQuota(other)
	})

	It("follows a new limit and keeps the labels of others", func() {
		namespace := createNamespace("product-team-")
		reconcile(namespace)
		quota := getQuota(namespace)
		quota.Labels["owner"] = "team-a"
		Expect(k8sClient.Update(ctx, quota)).To(Succeed())

		r.Config.MaxAccountsPerNamespace = 25
		reconcile(namespace)
		quota = getQuota(namespace)
		Expect(quota.Labels).To(HaveKeyWithValue("owner", "team-a"))
		Expect(accountLimit(quota)).To(BeEquivalentTo(25))
	})

	It("sets back the limits of a quota that were changed by hand", func() {
		namespace := createNamespace("product-team-")
		reconcile(namespace)
		quota := getQuota(namespace)
		quota.Spec.Hard[blob.StorageAccountCountResource] = resource.MustParse("100")
		quota.Spec.Hard[corev1.ResourcePods] = resource.MustParse("1")
		Expect(k8sClient.Update(ctx, quota)).To(Succeed())

		reconcile(namespace)
		quota = getQuota(namespace)
		Expect(quota.Spec.Hard).To(HaveLen(1))
		Expect(accountLimit(quota)).To(BeEquivalentTo(10))
	})

	It("returns an error and writes no quota when the limit is not valid", func() {
		namespace := createNamespace("product-team-")
		r.Config.MaxAccountsPerNamespace = 0
		_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKey{Name: namespace}})
		Expect(err).To(MatchError(ContainSubstring("max accounts must be at least 1")))
		expectNoQuota(namespace)
	})

	DescribeTable("does not change a quota without the managed-by label, and takes over after its delete",
		func(cached bool) {
			namespace := createNamespace("product-team-")
			foreignQuota(namespace)
			if cached {
				r.Client = hidingClient(func(obj client.Object) bool { return !managed(obj) })
			}

			result, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKey{Name: namespace}})
			Expect(err).NotTo(HaveOccurred())
			Expect(result.RequeueAfter).To(Equal(notManagedRecheck))
			expectForeignQuota(namespace)

			Expect(k8sClient.Delete(ctx, getQuota(namespace))).To(Succeed())
			reconcile(namespace)
			Expect(getQuota(namespace).Labels).To(HaveKeyWithValue(blob.ManagedByLabel, blob.ManagedByValue))
		},
		Entry("read from the API server", false),
		Entry("hidden by the label-selected cache", true),
	)

	It("retries when the cache is behind its own Create", func() {
		namespace := createNamespace("product-team-")
		reconcile(namespace)

		r.Client = hidingClient(func(client.Object) bool { return true })
		_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKey{Name: namespace}})
		Expect(apierrors.IsAlreadyExists(err)).To(BeTrue(), "expected AlreadyExists, got %v", err)
		Expect(getQuota(namespace).Labels).To(HaveKeyWithValue(blob.ManagedByLabel, blob.ManagedByValue))
	})
})

var _ = Describe("Namespace watches", func() {
	It("maps a quota to its namespace", func() {
		quota := &corev1.ResourceQuota{ObjectMeta: metav1.ObjectMeta{Name: "quota", Namespace: "product-team-a"}}
		Expect(namespaceOf(ctx, quota)).To(ConsistOf(ctrl.Request{NamespacedName: client.ObjectKey{Name: "product-team-a"}}))
	})

	It("passes only the create event of a product namespace", func() {
		product := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "product-team-a"}}
		other := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "team-a"}}
		Expect(productNamespaceCreated().Create(event.CreateEvent{Object: product})).To(BeTrue())
		Expect(productNamespaceCreated().Create(event.CreateEvent{Object: other})).To(BeFalse())
		Expect(productNamespaceCreated().Update(event.UpdateEvent{ObjectOld: product, ObjectNew: product})).To(BeFalse())
		Expect(productNamespaceCreated().Delete(event.DeleteEvent{Object: product})).To(BeFalse())
		Expect(productNamespaceCreated().Generic(event.GenericEvent{Object: product})).To(BeFalse())
	})
})

// The manager has the label-selected cache of cmd/main.go. It runs only in
// this container, so it does not reconcile the namespaces of later specs.
var _ = Describe("Namespace controller in a manager", Ordered, Serial, func() {
	var existing, foreign string

	BeforeAll(func() {
		existing, foreign = createNamespace("product-team-"), createNamespace("product-team-")
		foreignQuota(foreign)

		mgr, err := ctrl.NewManager(cfg, ctrl.Options{
			Scheme:                 k8sClient.Scheme(),
			Metrics:                metricsserver.Options{BindAddress: "0"},
			HealthProbeBindAddress: "0",
			Cache: cache.Options{ByObject: map[client.Object]cache.ByObject{
				&corev1.ResourceQuota{}: {Label: labels.SelectorFromSet(labels.Set{blob.ManagedByLabel: blob.ManagedByValue})},
			}},
			Controller: ctrlconfig.Controller{SkipNameValidation: ptr.To(true)},
		})
		Expect(err).NotTo(HaveOccurred())
		Expect((&NamespaceReconciler{
			Client:    mgr.GetClient(),
			APIReader: mgr.GetAPIReader(),
			Config:    config.OperatorConfig{MaxAccountsPerNamespace: 3},
		}).SetupWithManager(mgr)).To(Succeed())

		mgrCtx, stop := context.WithCancel(ctx)
		done := make(chan struct{})
		go func() {
			defer GinkgoRecover()
			defer close(done)
			Expect(mgr.Start(mgrCtx)).To(Succeed())
		}()
		DeferCleanup(func() {
			stop()
			Eventually(done).WithTimeout(30 * time.Second).Should(BeClosed())
		})
	})

	limit := func(namespace string) func() (int64, error) {
		return func() (int64, error) {
			var quota corev1.ResourceQuota
			if err := k8sClient.Get(ctx, quotaKey(namespace), &quota); err != nil {
				return 0, err
			}
			return accountLimit(&quota), nil
		}
	}

	It("creates the quota at start-up in a product namespace that exists", func() {
		Eventually(limit(existing)).WithTimeout(10 * time.Second).Should(BeEquivalentTo(3))
	})

	It("creates the quota in a new product namespace", func() {
		namespace := createNamespace("product-team-")
		Eventually(limit(namespace)).WithTimeout(10 * time.Second).Should(BeEquivalentTo(3))
	})

	It("does not change a quota without the managed-by label", func() {
		Consistently(func() map[string]string { return getQuota(foreign).Labels }).
			WithTimeout(2 * time.Second).Should(BeEmpty())
		expectForeignQuota(foreign)
	})

	It("sets back a quota that was changed by hand", func() {
		quota := getQuota(existing)
		quota.Spec.Hard[blob.StorageAccountCountResource] = resource.MustParse("100")
		Expect(k8sClient.Update(ctx, quota)).To(Succeed())
		Eventually(limit(existing)).WithTimeout(10 * time.Second).Should(BeEquivalentTo(3))
	})

	It("creates the quota again after a delete by hand", func() {
		Expect(k8sClient.Delete(ctx, getQuota(existing))).To(Succeed())
		Eventually(limit(existing)).WithTimeout(10 * time.Second).Should(BeEquivalentTo(3))
	})
})

// envtest runs the ResourceQuota admission plugin of the API server, but not
// the quota controller of kube-controller-manager. The admission plugin
// counts only against status.hard and status.used. So the spec writes the
// status, as the quota controller does after each change of the quota or of
// the StorageAccounts.
var _ = Describe("ResourceQuota admission", func() {
	It("refuses a StorageAccount above the limit, and permits updates and deletes above it", func() {
		namespace := createNamespace("product-team-")
		r := &NamespaceReconciler{
			Client:    k8sClient,
			APIReader: k8sClient,
			Config:    config.OperatorConfig{MaxAccountsPerNamespace: 2},
		}
		reconcile := func() {
			_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKey{Name: namespace}})
			Expect(err).NotTo(HaveOccurred())
		}
		writeStatus := func(used int64) {
			quota := getQuota(namespace)
			quota.Status = corev1.ResourceQuotaStatus{
				Hard: quota.Spec.Hard,
				Used: corev1.ResourceList{blob.StorageAccountCountResource: *resource.NewQuantity(used, resource.DecimalSI)},
			}
			Expect(k8sClient.Status().Update(ctx, quota)).To(Succeed())
		}
		account := func(name string) *blobv1alpha1.StorageAccount {
			return &blobv1alpha1.StorageAccount{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace}}
		}
		// The admission plugin reads the quotas from an informer, which can be
		// behind the status write. A create that it permits is deleted again.
		refused := func(name string) func() error {
			return func() error {
				extra := account(name)
				err := k8sClient.Create(ctx, extra)
				if err == nil {
					Expect(k8sClient.Delete(ctx, extra)).To(Succeed())
				}
				return err
			}
		}
		exceeded := func(limit string) OmegaMatcher {
			return And(
				WithTransform(apierrors.IsForbidden, BeTrue()),
				MatchError(ContainSubstring("exceeded quota: dis-blob")),
				MatchError(ContainSubstring("limited: "+string(blob.StorageAccountCountResource)+"="+limit)),
			)
		}

		reconcile()
		first, second := account("app-one"), account("app-two")
		Expect(k8sClient.Create(ctx, first)).To(Succeed())
		Expect(k8sClient.Create(ctx, second)).To(Succeed())
		writeStatus(2)
		Eventually(refused("app-three")).WithTimeout(10 * time.Second).Should(exceeded("2"))

		By("lowering the limit below the number of StorageAccounts")
		r.Config.MaxAccountsPerNamespace = 1
		reconcile()
		writeStatus(2)
		Expect(accountLimit(getQuota(namespace))).To(BeEquivalentTo(1))
		first.Spec.Tags = map[string]string{"team": "a"}
		Expect(k8sClient.Update(ctx, first)).To(Succeed())
		Eventually(refused("app-three")).WithTimeout(10 * time.Second).Should(exceeded("1"))
		Expect(k8sClient.Delete(ctx, second)).To(Succeed())
	})
})
