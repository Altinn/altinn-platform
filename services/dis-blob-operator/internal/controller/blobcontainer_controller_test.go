package controller

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/Altinn/altinn-platform/services/dis-common/identityref"
	identityv1alpha1 "github.com/Altinn/altinn-platform/services/dis-identity-operator/api/v1alpha1"
	storagev1 "github.com/Azure/azure-service-operator/v2/api/storage/v20250601"
	"github.com/Azure/azure-service-operator/v2/pkg/common/annotations"
	"github.com/Azure/azure-service-operator/v2/pkg/genruntime"
	"github.com/Azure/azure-service-operator/v2/pkg/genruntime/conditions"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/utils/ptr"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
	ctrlconfig "sigs.k8s.io/controller-runtime/pkg/config"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/event"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"

	blobv1alpha1 "github.com/Altinn/altinn-platform/services/dis-blob-operator/api/v1alpha1"
	"github.com/Altinn/altinn-platform/services/dis-blob-operator/internal/blob"
)

const (
	groupID                 = "11111111-1111-1111-1111-111111111111"
	servicePrincipalID      = "22222222-2222-2222-2222-222222222222"
	otherGroupID            = "33333333-3333-3333-3333-333333333333"
	otherServicePrincipalID = "44444444-4444-4444-4444-444444444444"
	nameRuleMessage         = "name must have only lowercase letters, digits and hyphens"
	metadataMessage         = "metadata.name must be a valid container name when spec.name is not set"
	duplicateMessage        = "two principals must not have the same identityRef or the same principalId"
)

func newBlobContainer(name string, mutate func(*blobv1alpha1.BlobContainer)) *blobv1alpha1.BlobContainer {
	container := &blobv1alpha1.BlobContainer{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: testNamespace,
		},
		Spec: blobv1alpha1.BlobContainerSpec{
			Account: blobv1alpha1.StorageAccountRef{Name: "documents"},
		},
	}
	if mutate != nil {
		mutate(container)
	}

	return container
}

func createBlobContainer(container *blobv1alpha1.BlobContainer) {
	Expect(k8sClient.Create(ctx, container)).To(Succeed())
	DeferCleanup(func() {
		Expect(k8sClient.Delete(ctx, container)).To(Succeed())
	})
}

func identityPrincipal(name, namespace string) blobv1alpha1.AccessPrincipalSpec {
	return blobv1alpha1.AccessPrincipalSpec{
		Role:        blobv1alpha1.AccessRoleReader,
		IdentityRef: &blobv1alpha1.ApplicationIdentityRef{Name: name, Namespace: namespace},
	}
}

func groupPrincipal(name, principalID string) blobv1alpha1.AccessPrincipalSpec {
	return blobv1alpha1.AccessPrincipalSpec{
		Role:  blobv1alpha1.AccessRoleReader,
		Group: &blobv1alpha1.GroupPrincipalSpec{Name: name, PrincipalId: principalID},
	}
}

func servicePrincipal(name, principalID string) blobv1alpha1.AccessPrincipalSpec {
	return blobv1alpha1.AccessPrincipalSpec{
		Role:             blobv1alpha1.AccessRoleWriter,
		ServicePrincipal: &blobv1alpha1.ServicePrincipalSpec{Name: name, PrincipalId: principalID},
	}
}

func withPrincipals(principals ...blobv1alpha1.AccessPrincipalSpec) func(*blobv1alpha1.BlobContainer) {
	return func(c *blobv1alpha1.BlobContainer) {
		c.Spec.Access = &blobv1alpha1.AccessSpec{Principals: principals}
	}
}

func withContainerName(name string) func(*blobv1alpha1.BlobContainer) {
	return func(c *blobv1alpha1.BlobContainer) {
		c.Spec.Name = name
	}
}

func identityPrincipals(count int) []blobv1alpha1.AccessPrincipalSpec {
	principals := make([]blobv1alpha1.AccessPrincipalSpec, 0, count)
	for i := range count {
		principals = append(principals, identityPrincipal(fmt.Sprintf("app-%02d", i), ""))
	}

	return principals
}

var _ = Describe("BlobContainer CRD schema", func() {
	It("admits a BlobContainer with only an account and applies the defaults", func() {
		createBlobContainer(newBlobContainer("defaults", nil))

		var stored blobv1alpha1.BlobContainer
		Expect(k8sClient.Get(ctx, types.NamespacedName{Namespace: testNamespace, Name: "defaults"}, &stored)).To(Succeed())
		Expect(stored.Spec.DeletionPolicy).To(Equal(blobv1alpha1.DeletionPolicyRetain))
		Expect(stored.Spec.Name).To(BeEmpty(), "the operator uses metadata.name when spec.name is not set")
		Expect(stored.Spec.Access).To(BeNil())
	})

	It("admits each source, both roles, a user delegation key and the Delete policy", func() {
		writer := identityPrincipal("app-one", "")
		writer.Role = blobv1alpha1.AccessRoleWriter
		writer.UserDelegationKey = true
		createBlobContainer(newBlobContainer("all-sources", func(c *blobv1alpha1.BlobContainer) {
			withPrincipals(writer, groupPrincipal("developers", groupID), servicePrincipal("app-three", servicePrincipalID))(c)
			c.Spec.DeletionPolicy = blobv1alpha1.DeletionPolicyDelete
		}))
	})

	It("admits the highest number of principals", func() {
		createBlobContainer(newBlobContainer("max-principals",
			withPrincipals(identityPrincipals(blobv1alpha1.MaxPrincipals)...)))
	})

	It("admits principals with different sources", func() {
		// The CRD compares identityRef as it is written. It cannot know that
		// an empty namespace is the namespace of the BlobContainer.
		createBlobContainer(newBlobContainer("different-sources", withPrincipals(
			identityPrincipal("app-one", ""),
			identityPrincipal("app-one", "product-team-b"),
			identityPrincipal("app-two", "product-team-b"),
			groupPrincipal("developers", groupID),
			groupPrincipal("operators", otherGroupID),
			servicePrincipal("app-three", servicePrincipalID),
			servicePrincipal("app-four", otherServicePrincipalID),
		)))
	})

	DescribeTable("admits a valid container name",
		func(metadataName, containerName string) {
			createBlobContainer(newBlobContainer(metadataName, withContainerName(containerName)))
		},
		Entry("3 characters in spec.name", "short-name", "abc"),
		Entry("63 characters in spec.name", "long-name", strings.Repeat("a", blobv1alpha1.MaxContainerNameLength-1)+"1"),
		Entry("hyphens and digits in spec.name", "hyphens", "app-one-2"),
		Entry("3 characters in metadata.name", "abc", ""),
		Entry("63 characters in metadata.name", strings.Repeat("b", blobv1alpha1.MaxContainerNameLength), ""),
		Entry("a metadata.name with a dot and a valid spec.name", "app.one", "app-one"),
		Entry("a metadata.name with two hyphens and a valid spec.name", "app--one", "app-one"),
		Entry("a metadata.name with 2 characters and a valid spec.name", "ab", "app-one"),
	)

	DescribeTable("rejects an invalid BlobContainer",
		func(name string, mutate func(*blobv1alpha1.BlobContainer), message string) {
			expectInvalid(k8sClient.Create(ctx, newBlobContainer(name, mutate)), message)
		},
		Entry("an empty account name", "invalid", func(c *blobv1alpha1.BlobContainer) {
			c.Spec.Account.Name = ""
		}, "spec.account.name in body should be at least 1 chars long"),
		Entry("a container name with an uppercase letter", "invalid", withContainerName("App-one"), nameRuleMessage),
		Entry("a container name with two hyphens in sequence", "invalid", withContainerName("app--one"), nameRuleMessage),
		Entry("a container name with a hyphen at the start", "invalid", withContainerName("-app"), nameRuleMessage),
		Entry("a container name with a hyphen at the end", "invalid", withContainerName("app-"), nameRuleMessage),
		Entry("a container name with a dot", "invalid", withContainerName("app.one"), nameRuleMessage),
		Entry("a container name with 2 characters", "invalid", withContainerName("ab"),
			"spec.name in body should be at least 3 chars long"),
		Entry("a container name with 64 characters", "invalid",
			withContainerName(strings.Repeat("a", blobv1alpha1.MaxContainerNameLength+1)),
			"spec.name: Too long"),
		Entry("a metadata.name with a dot", "app.one", nil, metadataMessage),
		Entry("a metadata.name with two hyphens in sequence", "app--one", nil, metadataMessage),
		Entry("a metadata.name with 2 characters", "ab", nil, metadataMessage),
		Entry("a metadata.name with 64 characters", strings.Repeat("b", blobv1alpha1.MaxContainerNameLength+1), nil,
			"metadata.name must have at most 63 characters"),
		Entry("a metadata.name with 64 characters and a valid spec.name",
			strings.Repeat("b", blobv1alpha1.MaxContainerNameLength+1),
			withContainerName("app-one"), "metadata.name must have at most 63 characters"),
		Entry("an unknown role", "invalid", func(c *blobv1alpha1.BlobContainer) {
			principal := identityPrincipal("app-one", "")
			principal.Role = "owner"
			withPrincipals(principal)(c)
		}, `spec.access.principals[0].role: Unsupported value: "owner"`),
		Entry("a principal with no source", "invalid", withPrincipals(blobv1alpha1.AccessPrincipalSpec{
			Role: blobv1alpha1.AccessRoleReader,
		}), "a principal must have exactly one source"),
		Entry("a principal with two sources", "invalid", func(c *blobv1alpha1.BlobContainer) {
			principal := identityPrincipal("app-one", "")
			principal.Group = groupPrincipal("developers", groupID).Group
			withPrincipals(principal)(c)
		}, "a principal must have exactly one source"),
		Entry("a principalId that is not a GUID", "invalid", withPrincipals(groupPrincipal("developers", "developers")),
			"spec.access.principals[0].group.principalId in body should match"),
		Entry("a principalId in uppercase", "invalid",
			withPrincipals(servicePrincipal("app-three", strings.ToUpper("aaaaaaaa-1111-1111-1111-111111111111"))),
			"spec.access.principals[0].servicePrincipal.principalId in body should match"),
		Entry("one principal more than the maximum", "invalid",
			withPrincipals(identityPrincipals(blobv1alpha1.MaxPrincipals+1)...),
			fmt.Sprintf("spec.access.principals: Too many: %d", blobv1alpha1.MaxPrincipals+1)),
		Entry("two principals with the same identityRef", "invalid",
			withPrincipals(identityPrincipal("app-one", ""), identityPrincipal("app-one", "")), duplicateMessage),
		Entry("two groups with the same principalId", "invalid",
			withPrincipals(groupPrincipal("developers", groupID), groupPrincipal("operators", groupID)), duplicateMessage),
		Entry("two service principals with the same principalId", "invalid",
			withPrincipals(servicePrincipal("app-three", servicePrincipalID), servicePrincipal("app-four", servicePrincipalID)),
			duplicateMessage),
		Entry("a group and a service principal with the same principalId", "invalid",
			withPrincipals(groupPrincipal("developers", groupID), servicePrincipal("app-three", groupID)), duplicateMessage),
		Entry("an unknown deletionPolicy", "invalid", func(c *blobv1alpha1.BlobContainer) {
			c.Spec.DeletionPolicy = "Orphan"
		}, `spec.deletionPolicy: Unsupported value: "Orphan"`),
	)

	DescribeTable("admits an update that keeps the account and the container name",
		func(containerName string) {
			container := newBlobContainer("keep-names", withContainerName(containerName))
			createBlobContainer(container)

			withPrincipals(identityPrincipal("app-one", ""))(container)
			container.Spec.DeletionPolicy = blobv1alpha1.DeletionPolicyDelete
			Expect(k8sClient.Update(ctx, container)).To(Succeed())
		},
		Entry("name set", "invoices"),
		Entry("name not set", ""),
	)

	It("rejects an update that changes the account", func() {
		container := newBlobContainer("change-account", nil)
		createBlobContainer(container)

		container.Spec.Account.Name = "archive"
		expectInvalid(k8sClient.Update(ctx, container), "account.name is immutable")
	})

	DescribeTable("rejects an update that changes the container name",
		func(from, to string) {
			container := newBlobContainer("change-name", withContainerName(from))
			createBlobContainer(container)

			container.Spec.Name = to
			expectInvalid(k8sClient.Update(ctx, container), "spec.name: Invalid value: name is immutable")
		},
		Entry("from one value to another", "invoices", "receipts"),
		Entry("from not set to set", "", "change-name"),
		Entry("from set to not set", "invoices", ""),
	)
})

const (
	// containerNamespace is the namespace of the BlobContainer reconciler
	// specs. The cache of their manager has only this namespace and
	// identityNamespace.
	containerNamespace = "product-team-a"
	// identityNamespace is another namespace with ApplicationIdentities.
	identityNamespace = "product-team-b"
	accountIDPrefix   = "/subscriptions/" + testSubscriptionID + "/resourceGroups/" + testResourceGroup +
		"/providers/Microsoft.Storage/storageAccounts/"
	waitTimeout = 10 * time.Second
)

// stopManager stops the manager of the current BlobContainer reconciler spec.
var stopManager func()

// startManager starts a manager with only the BlobContainer controller, and
// returns a function that stops the manager.
func startManager() func() {
	mgr, err := ctrl.NewManager(cfg, ctrl.Options{
		Scheme:                 k8sClient.Scheme(),
		Metrics:                metricsserver.Options{BindAddress: "0"},
		HealthProbeBindAddress: "0",
		Cache: cache.Options{DefaultNamespaces: map[string]cache.Config{
			containerNamespace: {}, identityNamespace: {},
		}},
		Controller: ctrlconfig.Controller{SkipNameValidation: ptr.To(true)},
	})
	Expect(err).NotTo(HaveOccurred())
	Expect((&BlobContainerReconciler{
		Client: mgr.GetClient(), Scheme: mgr.GetScheme(), APIReader: mgr.GetAPIReader(),
	}).SetupWithManager(mgr)).To(Succeed())

	mgrCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer GinkgoRecover()
		defer close(done)
		Expect(mgr.Start(mgrCtx)).To(Succeed())
	}()

	return func() {
		cancel()
		<-done
	}
}

// newContainer returns a BlobContainer in containerNamespace for the
// StorageAccount account.
func newContainer(name, account string, mutate ...func(*blobv1alpha1.BlobContainer)) *blobv1alpha1.BlobContainer {
	return newBlobContainer(name, func(c *blobv1alpha1.BlobContainer) {
		c.Namespace = containerNamespace
		c.Spec.Account.Name = account
		for _, m := range mutate {
			m(c)
		}
	})
}

// createAccount creates a StorageAccount in containerNamespace. When ready is
// true, it also creates the ASO blob service with the StorageAccount as
// controller, and writes the status of a ready blob service, as the
// StorageAccount controller does.
func createAccount(name string, ready bool) *blobv1alpha1.StorageAccount {
	account := newStorageAccount(name, func(a *blobv1alpha1.StorageAccount) { a.Namespace = containerNamespace })
	createStorageAccount(account)
	if ready {
		makeAccountReady(account)
	}

	return account
}

func makeAccountReady(account *blobv1alpha1.StorageAccount) {
	createBlobService(account)
	setAccountStatus(account, "https://"+account.Name+".blob.core.windows.net/")
}

// createBlobService creates the ASO blob service of account with account as
// controller, and writes no status.
func createBlobService(account *blobv1alpha1.StorageAccount) *storagev1.StorageAccountsBlobService {
	service := blob.BuildBlobService(account)
	Expect(controllerutil.SetControllerReference(account, service, k8sClient.Scheme())).To(Succeed())
	Expect(k8sClient.Create(ctx, service)).To(Succeed())

	return service
}

// setAccountStatus writes BlobServiceReady=True, the resource ID and
// blobEndpoint to the status of account.
func setAccountStatus(account *blobv1alpha1.StorageAccount, blobEndpoint string) {
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(account), account)).To(Succeed())
	account.Status.ResourceID = accountIDPrefix + account.Name
	account.Status.BlobEndpoint = blobEndpoint
	meta.SetStatusCondition(&account.Status.Conditions, metav1.Condition{
		Type:               string(blobv1alpha1.ConditionBlobServiceReady),
		Status:             metav1.ConditionTrue,
		ObservedGeneration: account.Generation,
		Reason:             conditions.ReasonSucceeded,
	})
	Expect(k8sClient.Status().Update(ctx, account)).To(Succeed())
}

// setAccountNotReady writes the status that account has while the operator
// creates its ASO StorageAccount again: BlobServiceReady=False, and no
// resource ID and no blob endpoint.
func setAccountNotReady(account *blobv1alpha1.StorageAccount) {
	setAccountStatus(account, "")
	account.Status.ResourceID = ""
	meta.SetStatusCondition(&account.Status.Conditions, blobServiceReadyCondition(account.Generation, metav1.Condition{}, nil))
	Expect(k8sClient.Status().Update(ctx, account)).To(Succeed())
}

// deleteAndKeep deletes account. A finalizer keeps it with a deletion
// timestamp.
func deleteAndKeep(account *blobv1alpha1.StorageAccount) {
	updateSpec(account, func(a *blobv1alpha1.StorageAccount) {
		a.Finalizers = append(a.Finalizers, "test.dis.altinn.cloud/keep")
	})
	Expect(k8sClient.Delete(ctx, account)).To(Succeed())
}

// createForeignBlobService creates the ASO blob service of account without
// an owner reference, as a team can do by hand.
func createForeignBlobService(account *blobv1alpha1.StorageAccount) {
	foreign := &storagev1.StorageAccountsBlobService{ObjectMeta: metav1.ObjectMeta{Name: account.Name, Namespace: containerNamespace}}
	foreign.Spec.Owner = &genruntime.KnownResourceReference{Name: account.Name}
	Expect(k8sClient.Create(ctx, foreign)).To(Succeed())
}

// setDeletionPolicy uses a merge patch, so a status write of the operator at
// the same time does not cause a conflict.
func setDeletionPolicy(container *blobv1alpha1.BlobContainer, policy blobv1alpha1.DeletionPolicy) {
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(container), container)).To(Succeed())
	patch := client.MergeFrom(container.DeepCopy())
	container.Spec.DeletionPolicy = policy
	Expect(k8sClient.Patch(ctx, container, patch)).To(Succeed())
}

// waitForReconcilePolicy waits until the ASO container of container has the
// reconcile policy.
func waitForReconcilePolicy(container *blobv1alpha1.BlobContainer, policy annotations.ReconcilePolicyValue) {
	Eventually(func(g Gomega) {
		g.Expect(asoContainerOf(container).Annotations).To(HaveKeyWithValue(annotations.ReconcilePolicy, string(policy)))
	}, waitTimeout).Should(Succeed(), "reconcile policy of %s", container.Name)
}

// foreignContainer returns an ASO container that a team created by hand. It
// has no owner reference.
func foreignContainer(name, account, azureName string) *storagev1.StorageAccountsBlobServicesContainer {
	foreign := &storagev1.StorageAccountsBlobServicesContainer{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: containerNamespace}}
	foreign.Spec.AzureName = azureName
	foreign.Spec.Owner = &genruntime.KnownResourceReference{Name: account}
	return foreign
}

// waitForCondition waits until the stored container has the condition with
// status and reason for its current generation. It returns the stored
// container.
func waitForCondition(container *blobv1alpha1.BlobContainer, conditionType blobv1alpha1.ConditionType,
	status metav1.ConditionStatus, reason string) *blobv1alpha1.BlobContainer {
	stored := &blobv1alpha1.BlobContainer{}
	Eventually(func(g Gomega) {
		g.Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(container), stored)).To(Succeed())
		g.Expect(stored.Status.ObservedGeneration).To(Equal(stored.Generation))
		condition := meta.FindStatusCondition(stored.Status.Conditions, string(conditionType))
		g.Expect(condition).NotTo(BeNil())
		g.Expect([]any{condition.Status, condition.Reason, condition.ObservedGeneration}).
			To(Equal([]any{status, reason, stored.Generation}))
	}, waitTimeout).Should(Succeed(), "condition %s of %s", conditionType, container.Name)

	return stored
}

func waitForURI(container *blobv1alpha1.BlobContainer, uri string) {
	Eventually(func(g Gomega) {
		stored := &blobv1alpha1.BlobContainer{}
		g.Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(container), stored)).To(Succeed())
		g.Expect(stored.Status.URI).To(Equal(uri))
	}, waitTimeout).Should(Succeed(), "URI of %s", container.Name)
}

func conditionMessage(stored *blobv1alpha1.BlobContainer, conditionType blobv1alpha1.ConditionType) string {
	return meta.FindStatusCondition(stored.Status.Conditions, string(conditionType)).Message
}

// expectReconcile reconciles container one time. It compares the error,
// ContainerReady, and the values in the stored status.
func expectReconcile(r *BlobContainerReconciler, container *blobv1alpha1.BlobContainer, matchErr OmegaMatcher,
	status metav1.ConditionStatus, reason string, values ...string) {
	GinkgoHelper()
	_, err := reconcileContainerOnce(r, container)
	Expect(err).To(matchErr)
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(container), container)).To(Succeed())
	condition := meta.FindStatusCondition(container.Status.Conditions, string(blobv1alpha1.ConditionContainerReady))
	Expect([]any{condition.Status, condition.Reason}).To(Equal([]any{status, reason}), condition.Message)
	Expect(statusValues(container)).To(Equal(values))
}

func setContainerStatus(container *blobv1alpha1.BlobContainer, status blobv1alpha1.BlobContainerStatus) {
	container.Status = status
	Expect(k8sClient.Status().Update(ctx, container)).To(Succeed())
}

// containerValues returns the status values of a BlobContainer with the Azure
// name name in account.
func containerValues(account *blobv1alpha1.StorageAccount, name string) []string {
	return []string{name, account.Status.ResourceID + "/blobServices/default/containers/" + name, account.Status.BlobEndpoint + name}
}

// statusValues returns the Azure name, the resource ID and the URI in the
// status of container.
func statusValues(container *blobv1alpha1.BlobContainer) []string {
	return []string{container.Status.Name, container.Status.ResourceID, container.Status.URI}
}

// asoContainerOf waits for the ASO container with the name of container and
// returns it.
func asoContainerOf(container *blobv1alpha1.BlobContainer) *storagev1.StorageAccountsBlobServicesContainer {
	aso := &storagev1.StorageAccountsBlobServicesContainer{}
	Eventually(func() error {
		return k8sClient.Get(ctx, client.ObjectKeyFromObject(container), aso)
	}, waitTimeout).Should(Succeed(), "ASO container %s", container.Name)

	return aso
}

func expectNoASOContainer(container *blobv1alpha1.BlobContainer) {
	err := k8sClient.Get(ctx, client.ObjectKeyFromObject(container), &storagev1.StorageAccountsBlobServicesContainer{})
	Expect(apierrors.IsNotFound(err)).To(BeTrue(), "expected no ASO container %s, got %v", container.Name, err)
}

// createASOContainerOf creates the ASO container of container, as the
// reconciler does.
func createASOContainerOf(container *blobv1alpha1.BlobContainer) {
	aso := blob.BuildBlobContainer(container)
	Expect(controllerutil.SetControllerReference(container, aso, k8sClient.Scheme())).To(Succeed())
	Expect(k8sClient.Create(ctx, aso)).To(Succeed())
}

// oldCacheReconciler returns a reconciler for a direct call of Reconcile,
// without a manager. Its client stands for an informer cache that is older
// than the API server. cached fills an object that the cache has and returns
// true. It returns false for an object that the client must read from the
// API server. The lists of the cache are empty. The API reader of the
// reconciler always reads the API server.
func oldCacheReconciler(cached func(client.Object) bool) *BlobContainerReconciler {
	return &BlobContainerReconciler{
		Scheme:    k8sClient.Scheme(),
		APIReader: k8sClient,
		Client: interceptedClient(interceptor.Funcs{
			Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, obj client.Object,
				opts ...client.GetOption) error {
				obj.SetName(key.Name)
				obj.SetNamespace(key.Namespace)
				if cached != nil && cached(obj) {
					return nil
				}
				return c.Get(ctx, key, obj, opts...)
			},
			List: func(context.Context, client.WithWatch, client.ObjectList, ...client.ListOption) error {
				return nil
			},
		}),
	}
}

// createIdentity creates an ApplicationIdentity without a status, as before
// the first reconcile of the identity operator.
func createIdentity(namespace, name string) *identityv1alpha1.ApplicationIdentity {
	identity := &identityv1alpha1.ApplicationIdentity{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace}}
	Expect(k8sClient.Create(ctx, identity)).To(Succeed())
	DeferCleanup(func() {
		Expect(client.IgnoreNotFound(k8sClient.Delete(ctx, identity))).To(Succeed())
	})

	return identity
}

// setIdentityReady writes the status of a ready ApplicationIdentity, or the
// same status with Ready=False.
func setIdentityReady(identity *identityv1alpha1.ApplicationIdentity, ready bool) {
	status := metav1.ConditionFalse
	if ready {
		status = metav1.ConditionTrue
	}
	identity.Status.ManagedIdentityName = ptr.To(identity.Name)
	identity.Status.PrincipalID = ptr.To(servicePrincipalID)
	meta.SetStatusCondition(&identity.Status.Conditions, metav1.Condition{
		Type: string(identityv1alpha1.ConditionReady), Status: status, Reason: "Test",
	})
	Expect(k8sClient.Status().Update(ctx, identity)).To(Succeed())
}

// waitForIdentityMessage waits until AccessReady is False with reason
// IdentityNotReady and message.
func waitForIdentityMessage(container *blobv1alpha1.BlobContainer, message string) {
	Eventually(func(g Gomega) {
		stored := &blobv1alpha1.BlobContainer{}
		g.Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(container), stored)).To(Succeed())
		condition := meta.FindStatusCondition(stored.Status.Conditions, string(blobv1alpha1.ConditionAccessReady))
		g.Expect(condition).NotTo(BeNil())
		g.Expect([]any{condition.Status, condition.Reason, condition.Message}).To(
			Equal([]any{metav1.ConditionFalse, identityref.ReasonIdentityNotReady, message}))
	}, waitTimeout).Should(Succeed(), "AccessReady of %s", container.Name)
}

func reconcileContainerOnce(r *BlobContainerReconciler, container *blobv1alpha1.BlobContainer) (ctrl.Result, error) {
	return r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(container)})
}

var _ = Describe("BlobContainer reconciler", func() {
	BeforeEach(func() {
		for _, name := range []string{containerNamespace, identityNamespace} {
			err := k8sClient.Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: name}})
			Expect(client.IgnoreAlreadyExists(err)).To(Succeed())
		}
		// The cleanups run in reverse order: this one runs after the stop of
		// the manager. The tests run no garbage collector.
		DeferCleanup(func() {
			for _, obj := range []client.Object{
				&storagev1.StorageAccountsBlobServicesContainer{}, &storagev1.StorageAccountsBlobService{},
			} {
				Expect(k8sClient.DeleteAllOf(ctx, obj, client.InNamespace(containerNamespace))).To(Succeed())
			}
		})
		stopManager = startManager()
		DeferCleanup(func() { stopManager() })
	})

	It("returns without error for a BlobContainer that does not exist", func() {
		reconciler := &BlobContainerReconciler{Client: k8sClient, Scheme: k8sClient.Scheme(), APIReader: k8sClient}
		_, err := reconciler.Reconcile(ctx, ctrl.Request{
			NamespacedName: types.NamespacedName{Namespace: containerNamespace, Name: "missing"},
		})
		Expect(err).NotTo(HaveOccurred())
	})

	It("creates the ASO container with the BlobContainer as controller and reports the status", func() {
		account := createAccount("account-one", true)
		retained := newContainer("invoices", account.Name)
		deleted := newContainer("receipts-object", account.Name, withContainerName("receipts"),
			func(c *blobv1alpha1.BlobContainer) { c.Spec.DeletionPolicy = blobv1alpha1.DeletionPolicyDelete })
		createBlobContainer(retained)
		createBlobContainer(deleted)

		for container, policy := range map[*blobv1alpha1.BlobContainer]annotations.ReconcilePolicyValue{
			retained: annotations.ReconcilePolicyDetachOnDelete,
			deleted:  annotations.ReconcilePolicyManage,
		} {
			aso := asoContainerOf(container)
			Expect(metav1.IsControlledBy(aso, container)).To(BeTrue(), container.Name)
			Expect(aso.Spec.Owner.Name).To(Equal(account.Name))
			Expect(aso.Spec.AzureName).To(Equal(blob.AzureContainerName(container)))
			Expect(aso.Annotations).To(HaveKeyWithValue(annotations.ReconcilePolicy, string(policy)))
		}

		stored := waitForCondition(retained, blobv1alpha1.ConditionContainerReady, metav1.ConditionUnknown,
			conditions.ReasonReconciling.Name)
		Expect(stored.Status.Name).To(Equal("invoices"))
		Expect(stored.Status.ResourceID).To(Equal(accountIDPrefix + "account-one/blobServices/default/containers/invoices"))
		Expect(stored.Status.URI).To(Equal("https://account-one.blob.core.windows.net/invoices"))
		waitForCondition(retained, blobv1alpha1.ConditionAccessReady, metav1.ConditionTrue, ReasonNoPrincipals)
		waitForCondition(retained, blobv1alpha1.ConditionReady, metav1.ConditionUnknown, conditions.ReasonReconciling.Name)
		Expect(waitForCondition(deleted, blobv1alpha1.ConditionContainerReady, metav1.ConditionUnknown,
			conditions.ReasonReconciling.Name).Status.Name).To(Equal("receipts"))

		report(asoContainerOf(retained), metav1.ConditionTrue, conditions.ReasonSucceeded, "", nil)
		waitForCondition(retained, blobv1alpha1.ConditionContainerReady, metav1.ConditionTrue, conditions.ReasonSucceeded)
		waitForCondition(retained, blobv1alpha1.ConditionReady, metav1.ConditionTrue, ReasonReady)

		report(asoContainerOf(retained), metav1.ConditionFalse, "ContainerOperationFailure", "Azure refused the container", nil)
		Expect(conditionMessage(waitForCondition(retained, blobv1alpha1.ConditionReady, metav1.ConditionFalse,
			"ContainerOperationFailure"), blobv1alpha1.ConditionReady)).To(Equal("Azure refused the container"))

		By("a change of deletionPolicy changes the reconcile policy")
		setDeletionPolicy(retained, blobv1alpha1.DeletionPolicyDelete)
		waitForReconcilePolicy(retained, annotations.ReconcilePolicyManage)
	})

	It("waits for a missing StorageAccount, and follows its status when it is ready", func() {
		container := newContainer("waits", "account-two")
		createBlobContainer(container)
		Expect(conditionMessage(waitForCondition(container, blobv1alpha1.ConditionContainerReady, metav1.ConditionFalse,
			ReasonAccountNotFound), blobv1alpha1.ConditionContainerReady)).To(Equal("the StorageAccount account-two does not exist"))
		waitForCondition(container, blobv1alpha1.ConditionReady, metav1.ConditionFalse, ReasonAccountNotFound)
		expectNoASOContainer(container)

		account := createAccount("account-two", false)
		waitForCondition(container, blobv1alpha1.ConditionContainerReady, metav1.ConditionFalse, ReasonAccountNotReady)
		expectNoASOContainer(container)

		makeAccountReady(account)
		stored := waitForCondition(container, blobv1alpha1.ConditionContainerReady, metav1.ConditionUnknown,
			conditions.ReasonReconciling.Name)
		Expect(stored.Status.URI).To(Equal("https://account-two.blob.core.windows.net/waits"))
		Expect(metav1.IsControlledBy(asoContainerOf(container), stored)).To(BeTrue())

		By("a new blob endpoint of the StorageAccount changes the URI")
		setAccountStatus(account, "https://account-two-new.blob.core.windows.net/")
		waitForURI(container, "https://account-two-new.blob.core.windows.net/waits")
	})

	It("applies each change to an ASO container that exists, also while the StorageAccount is not ready or is deleted", func() {
		account := createAccount("account-fifteen", true)
		container := newContainer("invoices", account.Name)
		createBlobContainer(container)
		report(asoContainerOf(container), metav1.ConditionTrue, conditions.ReasonSucceeded, "", nil)
		before := waitForCondition(container, blobv1alpha1.ConditionContainerReady, metav1.ConditionTrue, conditions.ReasonSucceeded)
		Expect(before.Status.ResourceID).NotTo(BeEmpty())
		Expect(before.Status.URI).NotTo(BeEmpty())

		By("the StorageAccount is not ready, and its resource ID and its blob endpoint are empty for a time")
		setAccountNotReady(account)
		setDeletionPolicy(container, blobv1alpha1.DeletionPolicyDelete)
		waitForReconcilePolicy(container, annotations.ReconcilePolicyManage)
		stored := waitForCondition(container, blobv1alpha1.ConditionContainerReady, metav1.ConditionTrue, conditions.ReasonSucceeded)
		Expect(stored.Status.ResourceID).To(Equal(before.Status.ResourceID))
		Expect(stored.Status.URI).To(Equal(before.Status.URI))

		By("a new BlobContainer of the same StorageAccount waits")
		waiting := newContainer("receipts", account.Name)
		createBlobContainer(waiting)
		Expect(conditionMessage(waitForCondition(waiting, blobv1alpha1.ConditionContainerReady, metav1.ConditionFalse,
			ReasonAccountNotReady), blobv1alpha1.ConditionContainerReady)).To(
			Equal("the StorageAccount account-fifteen does not report BlobServiceReady=True"))
		expectNoASOContainer(waiting)

		By("the StorageAccount has a deletion timestamp, and it was not ready before the delete")
		setAccountStatus(account, "https://account-fifteen.blob.core.windows.net/")
		asoContainerOf(waiting)
		setAccountNotReady(account)
		deleteAndKeep(account)
		setDeletionPolicy(container, blobv1alpha1.DeletionPolicyRetain)
		waitForReconcilePolicy(container, annotations.ReconcilePolicyDetachOnDelete)
		waitForCondition(container, blobv1alpha1.ConditionContainerReady, metav1.ConditionTrue, conditions.ReasonSucceeded)
		report(asoContainerOf(container), metav1.ConditionFalse, "ContainerOperationFailure", "Azure refused the container", nil)
		waitForCondition(container, blobv1alpha1.ConditionContainerReady, metav1.ConditionFalse, "ContainerOperationFailure")

		By("a new BlobContainer, and one that lost its ASO container, get no ASO container")
		late := newContainer("reports", account.Name)
		createBlobContainer(late)
		Expect(k8sClient.Delete(ctx, asoContainerOf(waiting))).To(Succeed())
		for _, c := range []*blobv1alpha1.BlobContainer{late, waiting} {
			Expect(conditionMessage(waitForCondition(c, blobv1alpha1.ConditionContainerReady, metav1.ConditionFalse,
				ReasonAccountDeleting), blobv1alpha1.ConditionContainerReady)).To(
				Equal("the StorageAccount account-fifteen has a deletion timestamp"), c.Name)
			expectNoASOContainer(c)
		}

		By("without the StorageAccount, the operator does not change the ASO container")
		updateSpec(account, func(a *blobv1alpha1.StorageAccount) { a.Finalizers = nil })
		setDeletionPolicy(container, blobv1alpha1.DeletionPolicyDelete)
		waitForCondition(container, blobv1alpha1.ConditionContainerReady, metav1.ConditionFalse, ReasonAccountNotFound)
		Expect(asoContainerOf(container).Annotations).To(HaveKeyWithValue(annotations.ReconcilePolicy,
			string(annotations.ReconcilePolicyDetachOnDelete)))
	})

	It("waits again when its StorageAccount is deleted and declared again, and keeps its values in that time", func() {
		old := createAccount("account-twenty-one", false)
		service := createBlobService(old)
		setAccountStatus(old, "https://account-old.blob.core.windows.net/")
		container := newContainer("invoices", old.Name)
		createBlobContainer(container)
		report(asoContainerOf(container), metav1.ConditionTrue, conditions.ReasonSucceeded, "", nil)
		waitForCondition(container, blobv1alpha1.ConditionReady, metav1.ConditionTrue, ReasonReady)
		Expect(asoContainerOf(container).Annotations).To(HaveKeyWithValue(blob.AccountUIDAnnotation, string(old.UID)))
		values := []string{"invoices", accountIDPrefix + old.Name + "/blobServices/default/containers/invoices",
			"https://account-old.blob.core.windows.net/invoices"}

		By("the StorageAccount is gone")
		Expect(k8sClient.Delete(ctx, old)).To(Succeed())
		Expect(k8sClient.Delete(ctx, service)).To(Succeed())
		Expect(statusValues(waitForCondition(container, blobv1alpha1.ConditionContainerReady, metav1.ConditionFalse,
			ReasonAccountNotFound))).To(Equal(values))

		By("the new StorageAccount has no ASO blob service yet")
		account := createAccount(old.Name, false)
		expectWaiting := func(message string) {
			GinkgoHelper()
			Eventually(func(g Gomega) {
				stored := waitForCondition(container, blobv1alpha1.ConditionContainerReady, metav1.ConditionFalse, ReasonAccountNotReady)
				g.Expect(conditionMessage(stored, blobv1alpha1.ConditionContainerReady)).To(Equal(message))
				g.Expect(statusValues(stored)).To(Equal(values))
			}, waitTimeout).Should(Succeed())
		}
		expectWaiting("the ASO blob service account-twenty-one does not exist")

		By("the new StorageAccount has its ASO blob service, and Azure still creates the storage account")
		const notReady = "the StorageAccount account-twenty-one does not report BlobServiceReady=True"
		createBlobService(account)
		expectWaiting(notReady)

		By("a change of deletionPolicy reaches the ASO container, and the BlobContainer still waits")
		setDeletionPolicy(container, blobv1alpha1.DeletionPolicyDelete)
		waitForReconcilePolicy(container, annotations.ReconcilePolicyManage)
		expectWaiting(notReady)
		Expect(asoContainerOf(container).Annotations).To(HaveKeyWithValue(blob.AccountUIDAnnotation, string(old.UID)))

		By("the new StorageAccount is ready")
		setAccountStatus(account, "https://account-new.blob.core.windows.net/")
		waitForURI(container, "https://account-new.blob.core.windows.net/invoices")
		waitForCondition(container, blobv1alpha1.ConditionContainerReady, metav1.ConditionTrue, conditions.ReasonSucceeded)
		Expect(asoContainerOf(container).Annotations).To(HaveKeyWithValue(blob.AccountUIDAnnotation, string(account.UID)))

		By("the new StorageAccount is not ready for a time, and the BlobContainer does not wait")
		setAccountNotReady(account)
		setDeletionPolicy(container, blobv1alpha1.DeletionPolicyRetain)
		waitForReconcilePolicy(container, annotations.ReconcilePolicyDetachOnDelete)
		stored := waitForCondition(container, blobv1alpha1.ConditionContainerReady, metav1.ConditionTrue, conditions.ReasonSucceeded)
		Expect(stored.Status.URI).To(Equal("https://account-new.blob.core.windows.net/invoices"))
	})

	It("stops the wait for a new StorageAccount when it is ready or has a deletion timestamp", func() {
		stopManager()
		account := createAccount("account-twenty-two", true)
		endpoint, values := account.Status.BlobEndpoint, containerValues(account, "files")
		container := newContainer("invoices", account.Name, withContainerName("files"))
		createBlobContainer(container)
		older := container.DeepCopy()
		reconciler := oldCacheReconciler(func(obj client.Object) bool {
			cached, ok := obj.(*blobv1alpha1.BlobContainer)
			if ok {
				older.DeepCopyInto(cached)
			}
			return ok
		})
		expectReady := func() {
			GinkgoHelper()
			expectReconcile(reconciler, container, Succeed(), metav1.ConditionTrue, conditions.ReasonSucceeded, values...)
			Expect(asoContainerOf(container).Annotations).To(HaveKeyWithValue(blob.AccountUIDAnnotation, string(account.UID)))
		}
		replaceAccount := func() {
			Expect(k8sClient.Delete(ctx, account)).To(Succeed())
			Expect(k8sClient.Delete(ctx, blob.BuildBlobService(account))).To(Succeed())
			account = createAccount(account.Name, false)
		}
		expectReconcile(reconciler, container, Succeed(), metav1.ConditionUnknown, conditions.ReasonReconciling.Name, values...)
		report(asoContainerOf(container), metav1.ConditionTrue, conditions.ReasonSucceeded, "", nil)
		expectReady()
		older = container.DeepCopy()

		By("the ASO container has no UID, and the same StorageAccount is not ready for a time")
		aso := asoContainerOf(container)
		delete(aso.Annotations, blob.AccountUIDAnnotation)
		Expect(k8sClient.Update(ctx, aso)).To(Succeed())
		setAccountNotReady(account)
		expectReady()

		By("a new StorageAccount has an endpoint but is not ready, and the last status write failed")
		replaceAccount()
		setAccountStatus(account, "https://account-new.blob.core.windows.net/")
		meta.SetStatusCondition(&account.Status.Conditions, blobServiceReadyCondition(account.Generation, metav1.Condition{}, nil))
		Expect(k8sClient.Status().Update(ctx, account)).To(Succeed())
		setContainerStatus(container, blobv1alpha1.BlobContainerStatus{})
		expectReconcile(reconciler, container, MatchError(ContainSubstring("does not exist")),
			metav1.ConditionFalse, ReasonAccountNotReady, "files", "", "")
		createBlobService(account)
		setContainerStatus(container, blobv1alpha1.BlobContainerStatus{})
		expectReconcile(reconciler, container, Succeed(), metav1.ConditionFalse, ReasonAccountNotReady, "files", "", "")

		By("the new StorageAccount is ready, and the cache still has the status from before the replacement")
		setAccountStatus(account, endpoint)
		expectReady()

		By("a new StorageAccount gets a deletion timestamp before it is ready, so it never becomes ready")
		replaceAccount()
		createBlobService(account)
		expectReconcile(reconciler, container, Succeed(), metav1.ConditionFalse, ReasonAccountNotReady, values...)
		deleteAndKeep(account)
		expectReady()

		By("the ASO container is gone, and the StorageAccount has a deletion timestamp")
		Expect(k8sClient.Delete(ctx, asoContainerOf(container))).To(Succeed())
		expectReconcile(reconciler, container, Succeed(), metav1.ConditionFalse, ReasonAccountDeleting, "", "", "")
	})

	It("keeps the status values when a request fails, and clears them when there is no ASO container", func() {
		stopManager()
		account := createAccount("account-twenty-three", true)
		values := containerValues(account, "files")
		container := newContainer("invoices", account.Name, withContainerName("files"))
		createBlobContainer(container)
		expectReconcile(oldCacheReconciler(nil), container, Succeed(),
			metav1.ConditionUnknown, conditions.ReasonReconciling.Name, values...)

		noAnswer := apierrors.NewServiceUnavailable("no answer")
		expectFailed := func(funcs interceptor.Funcs, reason string, want ...string) {
			GinkgoHelper()
			c := interceptedClient(funcs)
			reconciler := &BlobContainerReconciler{Client: c, APIReader: c, Scheme: k8sClient.Scheme()}
			expectReconcile(reconciler, container, MatchError(noAnswer), metav1.ConditionFalse, reason, want...)
		}
		failedGet := func(failed client.Object) interceptor.Funcs {
			return interceptor.Funcs{Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, obj client.Object,
				opts ...client.GetOption) error {
				if reflect.TypeOf(obj) == reflect.TypeOf(failed) {
					return noAnswer
				}
				return c.Get(ctx, key, obj, opts...)
			}}
		}
		failedList := func(failed client.ObjectList) interceptor.Funcs {
			return interceptor.Funcs{List: func(ctx context.Context, c client.WithWatch, list client.ObjectList,
				opts ...client.ListOption) error {
				if reflect.TypeOf(list) == reflect.TypeOf(failed) {
					return noAnswer
				}
				return c.List(ctx, list, opts...)
			}}
		}
		failedApply := interceptor.Funcs{Apply: func(context.Context, client.WithWatch, runtime.ApplyConfiguration,
			...client.ApplyOption) error {
			return noAnswer
		}}

		By("the ASO container exists")
		expectFailed(failedGet(&blobv1alpha1.StorageAccount{}), ReasonAccountNotReady, values...)
		expectFailed(failedGet(&storagev1.StorageAccountsBlobServicesContainer{}), ReasonApplyFailed, values...)
		expectFailed(failedApply, ReasonApplyFailed, values...)

		By("the ASO container is gone")
		Expect(k8sClient.Delete(ctx, asoContainerOf(container))).To(Succeed())
		withValues := container.Status
		for _, funcs := range []interceptor.Funcs{
			failedList(&storagev1.StorageAccountsBlobServicesContainerList{}),
			failedList(&blobv1alpha1.BlobContainerList{}),
			failedApply,
		} {
			setContainerStatus(container, withValues)
			expectFailed(funcs, ReasonApplyFailed, "", "", "")
		}
	})

	It("does not create an ASO container again that goes away between the read and the apply", func() {
		stopManager()
		account := createAccount("account-twenty", true)
		container := newContainer("invoices", account.Name)
		createBlobContainer(container)
		reconciler := oldCacheReconciler(nil)
		_, err := reconcileContainerOnce(reconciler, container)
		Expect(err).NotTo(HaveOccurred())
		deleteAndKeep(account)

		reconciler.APIReader = interceptedClient(interceptor.Funcs{
			Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
				if err := c.Get(ctx, key, obj, opts...); err != nil {
					return err
				}
				if _, ok := obj.(*storagev1.StorageAccountsBlobServicesContainer); ok {
					return k8sClient.Delete(ctx, asoContainerOf(container))
				}
				return nil
			},
		})
		_, err = reconcileContainerOnce(reconciler, container)
		Expect(apierrors.IsConflict(err)).To(BeTrue(), "got %v", err)
		expectNoASOContainer(container)

		By("the next reconcile waits for the StorageAccount")
		reconciler.APIReader = k8sClient
		_, err = reconcileContainerOnce(reconciler, container)
		Expect(err).NotTo(HaveOccurred())
		waitForCondition(container, blobv1alpha1.ConditionContainerReady, metav1.ConditionFalse, ReasonAccountDeleting)
	})

	It("stops the apply to an ASO container that exists when the ASO blob service is missing or foreign", func() {
		account := createAccount("account-sixteen", true)
		container := newContainer("invoices", account.Name)
		createBlobContainer(container)
		asoContainerOf(container)

		service := &storagev1.StorageAccountsBlobService{ObjectMeta: metav1.ObjectMeta{Name: account.Name, Namespace: containerNamespace}}
		Expect(k8sClient.Delete(ctx, service)).To(Succeed())
		setDeletionPolicy(container, blobv1alpha1.DeletionPolicyDelete)
		Expect(conditionMessage(waitForCondition(container, blobv1alpha1.ConditionContainerReady, metav1.ConditionFalse,
			ReasonAccountNotReady), blobv1alpha1.ConditionContainerReady)).To(
			Equal("the ASO blob service account-sixteen does not exist"))

		By("the retry of the controller finds the foreign blob service")
		createForeignBlobService(account)
		Eventually(func() string {
			return conditionMessage(waitForCondition(container, blobv1alpha1.ConditionContainerReady, metav1.ConditionFalse,
				ReasonAccountNotReady), blobv1alpha1.ConditionContainerReady)
		}, waitTimeout).Should(Equal(
			"StorageAccountsBlobService.storage.azure.com account-sixteen exists and this StorageAccount does not control it"))
		Expect(asoContainerOf(container).Annotations).To(HaveKeyWithValue(annotations.ReconcilePolicy,
			string(annotations.ReconcilePolicyDetachOnDelete)))
	})

	It("gives the container name to the oldest BlobContainer, and keeps the winner after a restart", func() {
		appOne := newContainer("app-one", "account-three", withContainerName("shared"))
		appTwo := newContainer("app-two", "account-three", withContainerName("shared"))
		createBlobContainer(appOne)
		createBlobContainer(appTwo)
		account := createAccount("account-three", true)

		asoContainerOf(appOne)
		stored := waitForCondition(appTwo, blobv1alpha1.ConditionContainerReady, metav1.ConditionFalse, ReasonConflict)
		Expect(conditionMessage(stored, blobv1alpha1.ConditionContainerReady)).To(
			Equal("the BlobContainer app-one has the container name shared in the StorageAccount account-three"))
		waitForCondition(appTwo, blobv1alpha1.ConditionReady, metav1.ConditionFalse, ReasonConflict)
		Expect(stored.Status.Name).To(BeEmpty())
		expectNoASOContainer(appTwo)

		By("a restart and a change of the StorageAccount reconcile both, and the winner stays")
		stopManager()
		stopManager = startManager()
		setAccountStatus(account, "https://account-three-new.blob.core.windows.net/")
		waitForURI(appOne, "https://account-three-new.blob.core.windows.net/shared")
		Consistently(func(g Gomega) {
			g.Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(appTwo), stored)).To(Succeed())
			g.Expect(meta.FindStatusCondition(stored.Status.Conditions,
				string(blobv1alpha1.ConditionContainerReady)).Reason).To(Equal(ReasonConflict))
			err := k8sClient.Get(ctx, client.ObjectKeyFromObject(appTwo), &storagev1.StorageAccountsBlobServicesContainer{})
			g.Expect(apierrors.IsNotFound(err)).To(BeTrue())
		}, 2*time.Second).Should(Succeed())
	})

	It("keeps the container name with the BlobContainer that controls the ASO container, also when another is older", func() {
		older := newContainer("app-one", "account-four", withContainerName("taken"))
		newer := newContainer("app-two", "account-four", withContainerName("taken"))
		createBlobContainer(older)
		createBlobContainer(newer)
		waitForCondition(older, blobv1alpha1.ConditionContainerReady, metav1.ConditionFalse, ReasonAccountNotFound)

		By("the newer BlobContainer controls an ASO container, as after a race")
		aso := blob.BuildBlobContainer(newer)
		Expect(controllerutil.SetControllerReference(newer, aso, k8sClient.Scheme())).To(Succeed())
		Expect(k8sClient.Create(ctx, aso)).To(Succeed())
		createAccount("account-four", true)

		Expect(waitForCondition(newer, blobv1alpha1.ConditionContainerReady, metav1.ConditionUnknown,
			conditions.ReasonReconciling.Name).Status.Name).To(Equal("taken"))
		waitForURI(newer, "https://account-four.blob.core.windows.net/taken")
		Expect(conditionMessage(waitForCondition(older, blobv1alpha1.ConditionContainerReady, metav1.ConditionFalse,
			ReasonConflict), blobv1alpha1.ConditionContainerReady)).To(
			Equal("the BlobContainer app-two has the container name taken in the StorageAccount account-four"))
		expectNoASOContainer(older)

		By("without its ASO container, the newer BlobContainer loses the name and its status fields")
		Expect(k8sClient.Delete(ctx, aso)).To(Succeed())
		stored := waitForCondition(newer, blobv1alpha1.ConditionContainerReady, metav1.ConditionFalse, ReasonConflict)
		Expect(conditionMessage(stored, blobv1alpha1.ConditionContainerReady)).To(
			Equal("the BlobContainer app-one has the container name taken in the StorageAccount account-four"))
		Expect([]string{stored.Status.Name, stored.Status.ResourceID, stored.Status.URI}).To(Equal([]string{"", "", ""}))
		expectNoASOContainer(newer)

		By("the next reconcile of the older BlobContainer gives it the name")
		setDeletionPolicy(older, blobv1alpha1.DeletionPolicyDelete)
		Expect(waitForCondition(older, blobv1alpha1.ConditionContainerReady, metav1.ConditionUnknown,
			conditions.ReasonReconciling.Name).Status.URI).To(Equal("https://account-four.blob.core.windows.net/taken"))
		Expect(metav1.IsControlledBy(asoContainerOf(older), older)).To(BeTrue())
	})

	It("keeps the container name with an older BlobContainer that cannot apply its ASO container", func() {
		account := createAccount("account-eight", true)
		Expect(k8sClient.Create(ctx, foreignContainer("app-one", account.Name, "other"))).To(Succeed())
		older := newContainer("app-one", account.Name, withContainerName("stuck"))
		createBlobContainer(older)
		waitForCondition(older, blobv1alpha1.ConditionContainerReady, metav1.ConditionFalse, ReasonApplyFailed)

		for _, name := range []string{"app-two", "app-three"} {
			newer := newContainer(name, account.Name, withContainerName("stuck"))
			createBlobContainer(newer)
			Expect(conditionMessage(waitForCondition(newer, blobv1alpha1.ConditionContainerReady, metav1.ConditionFalse,
				ReasonConflict), blobv1alpha1.ConditionContainerReady)).To(
				Equal("the BlobContainer app-one has the container name stuck in the StorageAccount account-eight"), name)
			expectNoASOContainer(newer)
		}
	})

	It("gives one container name to a BlobContainer in each StorageAccount and in each namespace", func() {
		first := newContainer("app-one", createAccount("account-nine", true).Name, withContainerName("data"))
		createBlobContainer(first)
		asoContainerOf(first)
		second := newContainer("app-two", createAccount("account-ten", true).Name, withContainerName("data"))
		createBlobContainer(second)

		Expect(asoContainerOf(second).Spec.Owner.Name).To(Equal("account-ten"))
		Expect(waitForCondition(second, blobv1alpha1.ConditionContainerReady, metav1.ConditionUnknown,
			conditions.ReasonReconciling.Name).Status.URI).To(Equal("https://account-ten.blob.core.windows.net/data"))

		By("an older BlobContainer in another namespace has the same names")
		account := createAccount("account-twenty-four", true)
		other := newContainer("app-one", account.Name, withContainerName("data"))
		other.Namespace = identityNamespace
		createBlobContainer(other)
		createASOContainerOf(other)
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, asoContainerOf(other))).To(Succeed()) })
		third := newContainer("app-three", account.Name, withContainerName("data"))
		createBlobContainer(third)
		asoContainerOf(third)
	})

	It("does not change a foreign ASO container with the name or the container name of a BlobContainer", func() {
		account := createAccount("account-five", true)
		sameObjectName := foreignContainer("app-one", account.Name, "app-one")
		sameAzureName := foreignContainer("hand-made", account.Name, "files")
		Expect(k8sClient.Create(ctx, sameObjectName)).To(Succeed())
		Expect(k8sClient.Create(ctx, sameAzureName)).To(Succeed())

		// Without the ASO webhook, the Azure name stays empty. ASO then uses
		// the object name.
		noAzureName := foreignContainer("reports", account.Name, "")
		Expect(k8sClient.Create(ctx, noAzureName)).To(Succeed())

		first := newContainer("app-one", account.Name)
		second := newContainer("app-two", account.Name, withContainerName("files"))
		third := newContainer("app-three", account.Name, withContainerName("reports"))
		createBlobContainer(first)
		createBlobContainer(second)
		createBlobContainer(third)
		Expect(conditionMessage(waitForCondition(third, blobv1alpha1.ConditionContainerReady, metav1.ConditionFalse,
			ReasonConflict), blobv1alpha1.ConditionContainerReady)).To(
			Equal("the ASO container reports has the container name reports in the StorageAccount account-five"))
		expectNoASOContainer(third)
		Expect(conditionMessage(waitForCondition(first, blobv1alpha1.ConditionContainerReady, metav1.ConditionFalse,
			ReasonApplyFailed), blobv1alpha1.ConditionContainerReady)).To(Equal(
			"StorageAccountsBlobServicesContainer.storage.azure.com app-one exists and this BlobContainer does not control it"))
		Expect(conditionMessage(waitForCondition(second, blobv1alpha1.ConditionContainerReady, metav1.ConditionFalse,
			ReasonConflict), blobv1alpha1.ConditionContainerReady)).To(
			Equal("the ASO container hand-made has the container name files in the StorageAccount account-five"))
		expectNoASOContainer(second)

		for _, foreign := range []*storagev1.StorageAccountsBlobServicesContainer{sameObjectName, sameAzureName} {
			stored := &storagev1.StorageAccountsBlobServicesContainer{}
			Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(foreign), stored)).To(Succeed())
			Expect(stored.OwnerReferences).To(BeEmpty())
			Expect(stored.Annotations).NotTo(HaveKey(annotations.ReconcilePolicy))
			Expect(stored.Generation).To(Equal(foreign.Generation))
		}
	})

	It("gives a conflict from the API server when the cache is older", func() {
		stopManager()
		account := createAccount("account-eleven", true)
		older := newContainer("app-one", account.Name, withContainerName("files"))
		holder := newContainer("app-two", account.Name, withContainerName("files"))
		createBlobContainer(older)
		createBlobContainer(holder)
		createASOContainerOf(holder)

		expectConflict := func(reconciler *BlobContainerReconciler, container, other *blobv1alpha1.BlobContainer) {
			GinkgoHelper()
			result, err := reconcileContainerOnce(reconciler, container)
			Expect(err).NotTo(HaveOccurred())
			Expect(result.RequeueAfter).To(Equal(conflictRetryInterval))
			Expect(conditionMessage(waitForCondition(container, blobv1alpha1.ConditionContainerReady, metav1.ConditionFalse,
				ReasonConflict), blobv1alpha1.ConditionContainerReady)).To(
				Equal("the BlobContainer " + other.Name + " has the container name files in the StorageAccount account-eleven"))
			expectNoASOContainer(container)
		}

		By("the cache still has an ASO container of the older BlobContainer that is deleted")
		expectConflict(oldCacheReconciler(func(obj client.Object) bool {
			aso, ok := obj.(*storagev1.StorageAccountsBlobServicesContainer)
			if !ok || aso.Name != older.Name {
				return false
			}
			blob.BuildBlobContainer(older).DeepCopyInto(aso)
			Expect(controllerutil.SetControllerReference(older, aso, k8sClient.Scheme())).To(Succeed())
			return true
		}), older, holder)

		By("the cache does not have the ASO container of the other BlobContainer yet")
		expectConflict(oldCacheReconciler(nil), older, holder)

		By("no BlobContainer has an ASO container, and the cache does not have the older BlobContainer yet")
		Expect(k8sClient.Delete(ctx, asoContainerOf(holder))).To(Succeed())
		expectConflict(oldCacheReconciler(nil), holder, older)
	})

	It("clears the status and checks again each minute while a foreign ASO container has the object name", func() {
		stopManager()
		account := createAccount("account-twelve", true)
		container := newContainer("app-one", account.Name)
		createBlobContainer(container)
		reconciler := oldCacheReconciler(nil)
		statusFields := func() []string {
			stored := &blobv1alpha1.BlobContainer{}
			Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(container), stored)).To(Succeed())
			return []string{stored.Status.Name, stored.Status.ResourceID, stored.Status.URI}
		}
		ownFields := []string{
			"app-one",
			accountIDPrefix + "account-twelve/blobServices/default/containers/app-one",
			"https://account-twelve.blob.core.windows.net/app-one",
		}

		_, err := reconcileContainerOnce(reconciler, container)
		Expect(err).NotTo(HaveOccurred())
		Expect(statusFields()).To(Equal(ownFields))

		By("a foreign ASO container replaces the ASO container")
		Expect(k8sClient.Delete(ctx, asoContainerOf(container))).To(Succeed())
		foreign := foreignContainer("app-one", account.Name, "other")
		Expect(k8sClient.Create(ctx, foreign)).To(Succeed())
		result, err := reconcileContainerOnce(reconciler, container)
		Expect(err).NotTo(HaveOccurred())
		Expect(result.RequeueAfter).To(Equal(conflictRetryInterval))
		waitForCondition(container, blobv1alpha1.ConditionContainerReady, metav1.ConditionFalse, ReasonApplyFailed)
		Expect(statusFields()).To(Equal([]string{"", "", ""}))

		By("the foreign ASO container is gone")
		Expect(k8sClient.Delete(ctx, foreign)).To(Succeed())
		_, err = reconcileContainerOnce(reconciler, container)
		Expect(err).NotTo(HaveOccurred())
		Expect(metav1.IsControlledBy(asoContainerOf(container), container)).To(BeTrue())
		Expect(statusFields()).To(Equal(ownFields))
	})

	It("does not create the ASO container of a BlobContainer that has a deletion timestamp", func() {
		stopManager()
		account := createAccount("account-thirteen", true)
		container := newContainer("app-one", account.Name, func(c *blobv1alpha1.BlobContainer) {
			c.Finalizers = []string{"example.com/keep"}
		})
		Expect(k8sClient.Create(ctx, container)).To(Succeed())
		DeferCleanup(func() {
			Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(container), container)).To(Succeed())
			container.Finalizers = nil
			Expect(k8sClient.Update(ctx, container)).To(Succeed())
		})
		Expect(k8sClient.Delete(ctx, container)).To(Succeed())

		result, err := reconcileContainerOnce(oldCacheReconciler(nil), container)
		Expect(err).NotTo(HaveOccurred())
		Expect(result).To(Equal(ctrl.Result{}))
		expectNoASOContainer(container)
	})

	It("creates nothing under a foreign ASO blob service that the cache does not have yet", func() {
		stopManager()
		account := createAccount("account-fourteen", false)
		createForeignBlobService(account)
		setAccountStatus(account, "https://account-fourteen.blob.core.windows.net/")
		container := newContainer("app-one", account.Name)
		createBlobContainer(container)

		// The cache still has the blob service that the StorageAccount controls.
		reconciler := oldCacheReconciler(func(obj client.Object) bool {
			service, ok := obj.(*storagev1.StorageAccountsBlobService)
			if !ok {
				return false
			}
			blob.BuildBlobService(account).DeepCopyInto(service)
			Expect(controllerutil.SetControllerReference(account, service, k8sClient.Scheme())).To(Succeed())
			return true
		})
		result, err := reconcileContainerOnce(reconciler, container)
		Expect(err).NotTo(HaveOccurred())
		Expect(result.RequeueAfter).To(Equal(conflictRetryInterval))
		waitForCondition(container, blobv1alpha1.ConditionContainerReady, metav1.ConditionFalse, ReasonAccountNotReady)
		expectNoASOContainer(container)
	})

	It("creates nothing under a foreign ASO blob service, also when the StorageAccount still reports BlobServiceReady=True", func() {
		account := createAccount("account-seven", false)
		createForeignBlobService(account)
		setAccountStatus(account, "https://account-seven.blob.core.windows.net/")

		container := newContainer("app-one", account.Name)
		createBlobContainer(container)
		Expect(conditionMessage(waitForCondition(container, blobv1alpha1.ConditionContainerReady, metav1.ConditionFalse,
			ReasonAccountNotReady), blobv1alpha1.ConditionContainerReady)).To(Equal(
			"StorageAccountsBlobService.storage.azure.com account-seven exists and this StorageAccount does not control it"))
		expectNoASOContainer(container)
	})

	It("follows an identity that is missing, not ready, ready and deleted, and the ASO container does not wait for it", func() {
		container := newContainer("invoices", "account-seventeen", withPrincipals(identityPrincipal("app-one", "")))
		createBlobContainer(container)
		waitForCondition(container, blobv1alpha1.ConditionContainerReady, metav1.ConditionFalse, ReasonAccountNotFound)
		waitForIdentityMessage(container, `ApplicationIdentity "product-team-a/app-one" not found`)

		createAccount("account-seventeen", true)
		report(asoContainerOf(container), metav1.ConditionTrue, conditions.ReasonSucceeded, "", nil)
		waitForCondition(container, blobv1alpha1.ConditionContainerReady, metav1.ConditionTrue, conditions.ReasonSucceeded)
		waitForIdentityMessage(container, `ApplicationIdentity "product-team-a/app-one" not found`)
		waitForCondition(container, blobv1alpha1.ConditionReady, metav1.ConditionFalse, identityref.ReasonIdentityNotReady)

		identity := createIdentity(containerNamespace, "app-one")
		waitForIdentityMessage(container, `ApplicationIdentity "product-team-a/app-one" is not ready`)
		setIdentityReady(identity, true)
		waitForCondition(container, blobv1alpha1.ConditionAccessReady, metav1.ConditionFalse, ReasonRoleAssignmentsNotSupported)
		setIdentityReady(identity, false)
		waitForIdentityMessage(container, `ApplicationIdentity "product-team-a/app-one" is not ready`)
		Expect(k8sClient.Delete(ctx, identity)).To(Succeed())
		waitForIdentityMessage(container, `ApplicationIdentity "product-team-a/app-one" not found`)
	})

	It("names each identity that is not ready, also an identity in another namespace", func() {
		account := createAccount("account-eighteen", true)
		setIdentityReady(createIdentity(containerNamespace, "app-one"), true)
		otherNamespace := createIdentity(identityNamespace, "app-one")
		mixed := newContainer("mixed", account.Name, withPrincipals(
			identityPrincipal("app-two", ""),
			groupPrincipal("developers", groupID),
			identityPrincipal("app-one", ""),
			identityPrincipal("app-one", identityNamespace),
			identityPrincipal("app-two", containerNamespace),
		))
		other := newContainer("other", account.Name, withPrincipals(identityPrincipal("app-one", identityNamespace)))
		createBlobContainer(mixed)
		createBlobContainer(other)
		waitForIdentityMessage(mixed, `ApplicationIdentity "product-team-a/app-two" not found; `+
			`ApplicationIdentity "product-team-b/app-one" is not ready`)
		waitForIdentityMessage(other, `ApplicationIdentity "product-team-b/app-one" is not ready`)

		By("one identity in the other namespace reconciles both containers")
		setIdentityReady(otherNamespace, true)
		waitForIdentityMessage(mixed, `ApplicationIdentity "product-team-a/app-two" not found`)
		waitForCondition(other, blobv1alpha1.ConditionAccessReady, metav1.ConditionFalse, ReasonRoleAssignmentsNotSupported)

		setIdentityReady(createIdentity(containerNamespace, "app-two"), true)
		waitForCondition(mixed, blobv1alpha1.ConditionAccessReady, metav1.ConditionFalse, ReasonRoleAssignmentsNotSupported)
	})

	It("applies the ASO container and returns the error when it cannot read an identity", func() {
		stopManager()
		account := createAccount("account-nineteen", true)
		container := newContainer("invoices", account.Name, withPrincipals(identityPrincipals(blobv1alpha1.MaxPrincipals)...))
		createBlobContainer(container)
		reconciler := oldCacheReconciler(nil)
		direct := reconciler.Client
		reconciler.Client = interceptedClient(interceptor.Funcs{
			Get: func(ctx context.Context, _ client.WithWatch, key client.ObjectKey, obj client.Object, _ ...client.GetOption) error {
				if _, ok := obj.(*identityv1alpha1.ApplicationIdentity); ok {
					return apierrors.NewServiceUnavailable("no answer")
				}
				return direct.Get(ctx, key, obj)
			},
			List: func(ctx context.Context, _ client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
				return direct.List(ctx, list, opts...)
			},
		})

		By("the error starts a retry with backoff, also when a foreign ASO container is in the way")
		foreign := foreignContainer("invoices", account.Name, "other")
		Expect(k8sClient.Create(ctx, foreign)).To(Succeed())
		result, err := reconcileContainerOnce(reconciler, container)
		Expect(err).To(MatchError(ContainSubstring("no answer")))
		Expect(result).To(Equal(ctrl.Result{}))
		Expect(k8sClient.Delete(ctx, foreign)).To(Succeed())

		_, err = reconcileContainerOnce(reconciler, container)
		Expect(apierrors.IsServiceUnavailable(err)).To(BeTrue(), "got %v", err)
		asoContainerOf(container)
		waitForIdentityMessage(container, "read the ApplicationIdentity product-team-a/app-00: no answer")

		By("the message of many identities is cut")
		reconciler.Client = direct
		_, err = reconcileContainerOnce(reconciler, container)
		Expect(err).NotTo(HaveOccurred())
		Expect(conditionMessage(waitForCondition(container, blobv1alpha1.ConditionAccessReady, metav1.ConditionFalse,
			identityref.ReasonIdentityNotReady), blobv1alpha1.ConditionAccessReady)).To(HaveLen(maxMessageLength))
	})

	It("reports AccessReady=False for principals, because it does not create role assignments yet", func() {
		account := createAccount("account-six", true)
		container := newContainer("shared-files", account.Name, withPrincipals(groupPrincipal("developers", groupID)))
		createBlobContainer(container)
		report(asoContainerOf(container), metav1.ConditionTrue, conditions.ReasonSucceeded, "", nil)

		waitForCondition(container, blobv1alpha1.ConditionContainerReady, metav1.ConditionTrue, conditions.ReasonSucceeded)
		Expect(conditionMessage(waitForCondition(container, blobv1alpha1.ConditionAccessReady, metav1.ConditionFalse,
			ReasonRoleAssignmentsNotSupported), blobv1alpha1.ConditionAccessReady)).To(
			ContainSubstring("does not create role assignments yet"))
		waitForCondition(container, blobv1alpha1.ConditionReady, metav1.ConditionFalse, ReasonRoleAssignmentsNotSupported)

		By("a container with no principals is ready")
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(container), container)).To(Succeed())
		container.Spec.Access = nil
		Expect(k8sClient.Update(ctx, container)).To(Succeed())
		waitForCondition(container, blobv1alpha1.ConditionAccessReady, metav1.ConditionTrue, ReasonNoPrincipals)
		waitForCondition(container, blobv1alpha1.ConditionReady, metav1.ConditionTrue, ReasonReady)
	})
})

var _ = Describe("BlobContainer watch of a StorageAccount", func() {
	DescribeTable("passes an update of a StorageAccount only when its generation or its status changed",
		func(change func(*blobv1alpha1.StorageAccount), passes bool) {
			oldAccount := newStorageAccount("documents", nil)
			oldAccount.Generation = 1
			newAccount := oldAccount.DeepCopy()
			change(newAccount)
			Expect(storageAccountStatusChanged().Update(event.UpdateEvent{ObjectOld: oldAccount, ObjectNew: newAccount})).
				To(Equal(passes))
		},
		Entry("a new status", func(a *blobv1alpha1.StorageAccount) { a.Status.BlobEndpoint = "https://a.blob.core.windows.net/" }, true),
		Entry("a new generation", func(a *blobv1alpha1.StorageAccount) { a.Generation = 2 }, true),
		Entry("only a new finalizer", func(a *blobv1alpha1.StorageAccount) { a.Finalizers = []string{storageAccountFinalizer} }, false),
	)
})
