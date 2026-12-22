package controller

import (
	"context"
	"fmt"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	storagev1 "github.com/Azure/azure-service-operator/v2/api/storage/v20250601"
	"github.com/Azure/azure-service-operator/v2/pkg/common/annotations"
	"github.com/Azure/azure-service-operator/v2/pkg/genruntime"
	"github.com/Azure/azure-service-operator/v2/pkg/genruntime/conditions"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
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
	"github.com/Altinn/altinn-platform/services/dis-blob-operator/internal/config"
)

const testNamespace = "default"

func newStorageAccount(name string, mutate func(*blobv1alpha1.StorageAccount)) *blobv1alpha1.StorageAccount {
	account := &blobv1alpha1.StorageAccount{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: testNamespace,
		},
	}
	if mutate != nil {
		mutate(account)
	}

	return account
}

func createStorageAccount(account *blobv1alpha1.StorageAccount) {
	Expect(k8sClient.Create(ctx, account)).To(Succeed())
	DeferCleanup(func() {
		Expect(client.IgnoreNotFound(k8sClient.Delete(ctx, account))).To(Succeed())
		stored := &blobv1alpha1.StorageAccount{}
		err := k8sClient.Get(ctx, client.ObjectKeyFromObject(account), stored)
		if apierrors.IsNotFound(err) {
			return
		}
		Expect(err).NotTo(HaveOccurred())
		// No operator runs in the tests, so the cleanup removes the finalizers.
		stored.Finalizers = nil
		Expect(k8sClient.Update(ctx, stored)).To(Succeed())
	})
}

func expectInvalid(err error, message string) {
	Expect(apierrors.IsInvalid(err)).To(BeTrue(), "expected an Invalid error, got %v", err)
	Expect(err.Error()).To(ContainSubstring(message))
}

func manyTags(count int) map[string]string {
	tags := make(map[string]string, count)
	for i := range count {
		tags[fmt.Sprintf("tag-%02d", i)] = "value"
	}

	return tags
}

func tagKeyWith(character string) func(*blobv1alpha1.StorageAccount) {
	return func(a *blobv1alpha1.StorageAccount) {
		a.Spec.Tags = map[string]string{"team" + character + "a": "value"}
	}
}

var _ = Describe("StorageAccount CRD schema", func() {
	It("admits a StorageAccount with an empty spec and applies the defaults", func() {
		createStorageAccount(newStorageAccount("defaults", nil))

		var stored blobv1alpha1.StorageAccount
		Expect(k8sClient.Get(ctx, types.NamespacedName{Namespace: testNamespace, Name: "defaults"}, &stored)).To(Succeed())
		Expect(stored.Spec.DeletionPolicy).To(Equal(blobv1alpha1.DeletionPolicyRetain))
		Expect(stored.Spec.Redundancy).To(BeEmpty(), "the operator configuration gives the default redundancy, not the CRD")
		Expect(stored.Spec.Tags).To(BeEmpty())
	})

	It("admits a name with 63 characters", func() {
		createStorageAccount(newStorageAccount(strings.Repeat("a", 63), nil))
	})

	DescribeTable("admits each redundancy",
		func(redundancy blobv1alpha1.Redundancy) {
			createStorageAccount(newStorageAccount("redundancy-"+strings.ToLower(string(redundancy)), func(a *blobv1alpha1.StorageAccount) {
				a.Spec.Redundancy = redundancy
			}))
		},
		Entry("LRS", blobv1alpha1.RedundancyLRS),
		Entry("ZRS", blobv1alpha1.RedundancyZRS),
		Entry("GRS", blobv1alpha1.RedundancyGRS),
		Entry("GZRS", blobv1alpha1.RedundancyGZRS),
	)

	It("admits tags at the limits and the Delete policy", func() {
		tags := manyTags(blobv1alpha1.MaxTags - 2)
		tags[strings.Repeat("k", 128)] = strings.Repeat("v", 256)
		tags["Cost-Center.team_a:1 +=@"] = ""
		Expect(tags).To(HaveLen(blobv1alpha1.MaxTags))

		createStorageAccount(newStorageAccount("explicit", func(a *blobv1alpha1.StorageAccount) {
			a.Spec.Tags = tags
			a.Spec.DeletionPolicy = blobv1alpha1.DeletionPolicyDelete
		}))
	})

	It("admits the highest number of tags with the longest keys", func() {
		tags := make(map[string]string, blobv1alpha1.MaxTags)
		for i := range blobv1alpha1.MaxTags {
			tags[fmt.Sprintf("%02d", i)+strings.Repeat("k", 126)] = "value"
		}

		createStorageAccount(newStorageAccount("long-keys", func(a *blobv1alpha1.StorageAccount) {
			a.Spec.Tags = tags
		}))
	})

	It("admits tag keys that differ in more than case", func() {
		// These keys contain characters of a regular expression. The case
		// rule must read each key as literal text.
		createStorageAccount(newStorageAccount("different-keys", func(a *blobv1alpha1.StorageAccount) {
			a.Spec.Tags = map[string]string{
				"a.b": "", "aXb": "",
				"a+": "", "aa": "",
				"(a)": "", "a": "",
				"[bc]": "", "b": "",
				"c|d": "", "d": "",
				"e*": "", "ee": "",
				"^f$": "", "f": "",
				"miljø": "", "miljo": "",
			}
		}))
	})

	DescribeTable("rejects an invalid StorageAccount",
		func(mutate func(*blobv1alpha1.StorageAccount), message string) {
			expectInvalid(k8sClient.Create(ctx, newStorageAccount("invalid", mutate)), message)
		},
		Entry("a redundancy Azure has but the API does not offer", func(a *blobv1alpha1.StorageAccount) {
			a.Spec.Redundancy = "RAGRS"
		}, `spec.redundancy: Unsupported value: "RAGRS"`),
		Entry("a redundancy in lowercase", func(a *blobv1alpha1.StorageAccount) {
			a.Spec.Redundancy = "zrs"
		}, `spec.redundancy: Unsupported value: "zrs"`),
		Entry("a name with more than 63 characters", func(a *blobv1alpha1.StorageAccount) {
			a.Name = strings.Repeat("a", 64)
		}, "metadata.name must have at most 63 characters"),
		Entry("an unknown deletionPolicy", func(a *blobv1alpha1.StorageAccount) {
			a.Spec.DeletionPolicy = "Orphan"
		}, `spec.deletionPolicy: Unsupported value: "Orphan"`),
		Entry("too many tags", func(a *blobv1alpha1.StorageAccount) {
			a.Spec.Tags = manyTags(blobv1alpha1.MaxTags + 1)
		}, fmt.Sprintf("spec.tags: Too many: %d", blobv1alpha1.MaxTags+1)),
		Entry("an empty tag key", func(a *blobv1alpha1.StorageAccount) {
			a.Spec.Tags = map[string]string{"": "value"}
		}, "a tag key must have 1 to 128 characters"),
		Entry("a tag key that is too long", func(a *blobv1alpha1.StorageAccount) {
			a.Spec.Tags = map[string]string{strings.Repeat("k", 129): "value"}
		}, "a tag key must have 1 to 128 characters"),
		Entry("a tag value that is too long", func(a *blobv1alpha1.StorageAccount) {
			a.Spec.Tags = map[string]string{"team": strings.Repeat("v", 257)}
		}, "a tag value must have at most 256 characters"),
		Entry("a tag key with <", tagKeyWith("<"), "a tag key must not contain these characters"),
		Entry("a tag key with >", tagKeyWith(">"), "a tag key must not contain these characters"),
		Entry("a tag key with %", tagKeyWith("%"), "a tag key must not contain these characters"),
		Entry("a tag key with &", tagKeyWith("&"), "a tag key must not contain these characters"),
		Entry("a tag key with ?", tagKeyWith("?"), "a tag key must not contain these characters"),
		Entry("a tag key with /", tagKeyWith("/"), "a tag key must not contain these characters"),
		Entry("a tag key with a backslash", tagKeyWith(`\`), "a tag key must not contain these characters"),
		Entry("two tag keys that differ only in case", func(a *blobv1alpha1.StorageAccount) {
			a.Spec.Tags = map[string]string{"Team": "team-a", "tEAM": "team-b"}
		}, "tag keys must be different when you ignore uppercase and lowercase"),
		Entry("two tag keys that differ only in the case of a non-ASCII letter", func(a *blobv1alpha1.StorageAccount) {
			a.Spec.Tags = map[string]string{"miljø": "team-a", "miljØ": "team-b", "other": "team-c"}
		}, "tag keys must be different when you ignore uppercase and lowercase"),
	)

	DescribeTable("admits an update that keeps the redundancy",
		func(redundancy blobv1alpha1.Redundancy) {
			account := newStorageAccount("keep-redundancy", func(a *blobv1alpha1.StorageAccount) {
				a.Spec.Redundancy = redundancy
			})
			createStorageAccount(account)

			account.Spec.Tags = map[string]string{"team": "team-a"}
			account.Spec.DeletionPolicy = blobv1alpha1.DeletionPolicyDelete
			Expect(k8sClient.Update(ctx, account)).To(Succeed())
		},
		Entry("redundancy set", blobv1alpha1.RedundancyZRS),
		Entry("redundancy not set", blobv1alpha1.Redundancy("")),
	)

	DescribeTable("rejects an update that changes the redundancy",
		func(from, to blobv1alpha1.Redundancy) {
			account := newStorageAccount("change-redundancy", func(a *blobv1alpha1.StorageAccount) {
				a.Spec.Redundancy = from
			})
			createStorageAccount(account)

			account.Spec.Redundancy = to
			expectInvalid(k8sClient.Update(ctx, account), "redundancy is immutable")
		},
		Entry("from one value to another", blobv1alpha1.RedundancyZRS, blobv1alpha1.RedundancyGZRS),
		Entry("from not set to set", blobv1alpha1.Redundancy(""), blobv1alpha1.RedundancyLRS),
		Entry("from set to not set", blobv1alpha1.RedundancyLRS, blobv1alpha1.Redundancy("")),
	)
})

const (
	testSubscriptionID = "00000000-0000-0000-0000-000000000000"
	testResourceGroup  = "rg-team-a"
	testSubnetID       = "/subscriptions/" + testSubscriptionID +
		"/resourceGroups/rg-network/providers/Microsoft.Network/virtualNetworks/vnet/subnets/aks"
	// pollerAnnotation is an annotation that ASO writes at the start and at
	// the end of a long Azure operation. ASO keeps the constant internal.
	pollerAnnotation = "serviceoperator.azure.com/poller-resume-token"
)

func newReconciler(mutate func(*config.OperatorConfig)) *StorageAccountReconciler {
	cfg := config.OperatorConfig{
		SubscriptionID:    testSubscriptionID,
		ResourceGroup:     testResourceGroup,
		Location:          "norwayeast",
		Environment:       "at22",
		AKSSubnetIDs:      []string{testSubnetID},
		DefaultRedundancy: blobv1alpha1.RedundancyZRS,
		BaseTags:          map[string]string{"env": "at22"},
	}
	if mutate != nil {
		mutate(&cfg)
	}

	return &StorageAccountReconciler{Client: k8sClient, Scheme: k8sClient.Scheme(), Config: cfg, APIReader: k8sClient}
}

// reconcile runs r for account and returns the stored StorageAccount.
func reconcile(r *StorageAccountReconciler, account *blobv1alpha1.StorageAccount) *blobv1alpha1.StorageAccount {
	_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(account)})
	Expect(err).NotTo(HaveOccurred())

	stored := &blobv1alpha1.StorageAccount{}
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(account), stored)).To(Succeed())
	return stored
}

func asoObjects(account *blobv1alpha1.StorageAccount) (*storagev1.StorageAccount, *storagev1.StorageAccountsBlobService) {
	asoAccount, service := &storagev1.StorageAccount{}, &storagev1.StorageAccountsBlobService{}
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(account), asoAccount)).To(Succeed())
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(account), service)).To(Succeed())
	return asoAccount, service
}

// report writes a Ready condition to obj for its current generation, as ASO
// does. fill changes other status fields first.
func report(obj genruntime.ARMMetaObject, status metav1.ConditionStatus, reason, message string, fill func()) {
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(obj), obj)).To(Succeed())
	if fill != nil {
		fill()
	}
	obj.SetConditions(conditions.Conditions{{
		Type:               conditions.ConditionTypeReady,
		Status:             status,
		Severity:           conditions.ConditionSeverityError,
		LastTransitionTime: metav1.Now(),
		ObservedGeneration: obj.GetGeneration(),
		Reason:             reason,
		Message:            message,
	}})
	Expect(k8sClient.Status().Update(ctx, obj)).To(Succeed())
}

func expectCondition(account *blobv1alpha1.StorageAccount, conditionType blobv1alpha1.ConditionType,
	status metav1.ConditionStatus, reason string) *metav1.Condition {
	condition := meta.FindStatusCondition(account.Status.Conditions, string(conditionType))
	Expect(condition).NotTo(BeNil(), "condition %s", conditionType)
	Expect(condition.Status).To(Equal(status), "condition %s", conditionType)
	Expect(condition.Reason).To(Equal(reason), "condition %s", conditionType)
	Expect(condition.ObservedGeneration).To(Equal(account.Generation), "condition %s", conditionType)
	return condition
}

func updateSpec(account *blobv1alpha1.StorageAccount, change func(*blobv1alpha1.StorageAccount)) {
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(account), account)).To(Succeed())
	change(account)
	Expect(k8sClient.Update(ctx, account)).To(Succeed())
}

// foreignStorageAccount returns an ASO StorageAccount that a team created by
// hand. It has no owner reference.
func foreignStorageAccount(name string) *storagev1.StorageAccount {
	foreign := &storagev1.StorageAccount{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: testNamespace}}
	foreign.Spec.Owner = &genruntime.KnownResourceReference{ARMID: blob.ResourceGroupID(testSubscriptionID, testResourceGroup)}
	foreign.Spec.Kind = ptr.To(storagev1.Kind_StorageV2)
	foreign.Spec.Location = ptr.To("norwayeast")
	foreign.Spec.Sku = &storagev1.Sku{Name: ptr.To(storagev1.SkuName_Standard_LRS)}
	return foreign
}

// reconcileGone runs r for a deleted account and expects that the
// StorageAccount is gone. The tests run no garbage collector, so the ASO
// objects stay for the checks.
func reconcileGone(r *StorageAccountReconciler, account *blobv1alpha1.StorageAccount) {
	_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(account)})
	Expect(err).NotTo(HaveOccurred())
	err = k8sClient.Get(ctx, client.ObjectKeyFromObject(account), &blobv1alpha1.StorageAccount{})
	Expect(apierrors.IsNotFound(err)).To(BeTrue(), "expected no StorageAccount, got %v", err)
}

// expectFinalizer expects that the stored StorageAccount still has the
// finalizer.
func expectFinalizer(account *blobv1alpha1.StorageAccount) {
	stored := &blobv1alpha1.StorageAccount{}
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(account), stored)).To(Succeed())
	Expect(stored.Finalizers).To(ContainElement(storageAccountFinalizer))
}

// interceptedClient returns a client of the test API server that calls funcs.
func interceptedClient(funcs interceptor.Funcs) client.Client {
	withWatch, err := client.NewWithWatch(cfg, client.Options{Scheme: k8sClient.Scheme()})
	Expect(err).NotTo(HaveOccurred())
	return interceptor.NewClient(withWatch, funcs)
}

// recordPolicyAtRemoval changes the client of r. When r removes the
// finalizer of a StorageAccount, the client records the reconcile policy that
// the stored ASO StorageAccount has at that time.
func recordPolicyAtRemoval(r *StorageAccountReconciler) *string {
	recorded := new(string)
	r.Client = interceptedClient(interceptor.Funcs{
		Patch: func(ctx context.Context, c client.WithWatch, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
			if _, ok := obj.(*blobv1alpha1.StorageAccount); ok && !controllerutil.ContainsFinalizer(obj, storageAccountFinalizer) {
				stored := &storagev1.StorageAccount{}
				if err := c.Get(ctx, client.ObjectKeyFromObject(obj), stored); err != nil {
					return err
				}
				*recorded = stored.Annotations[annotations.ReconcilePolicy]
			}
			return c.Patch(ctx, obj, patch, opts...)
		},
	})
	return recorded
}

var _ = Describe("StorageAccount reconciler", func() {
	It("returns without error for a StorageAccount that does not exist", func() {
		_, err := newReconciler(nil).Reconcile(ctx, ctrl.Request{
			NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "missing"},
		})
		Expect(err).NotTo(HaveOccurred())
	})

	It("creates both ASO objects with the StorageAccount as controller", func() {
		account := newStorageAccount("app-one", func(a *blobv1alpha1.StorageAccount) {
			a.Spec.Tags = map[string]string{"team": "team-a", "ENV": "prod"}
		})
		createStorageAccount(account)

		stored := reconcile(newReconciler(nil), account)
		Expect(stored.Finalizers).To(ConsistOf(storageAccountFinalizer))
		asoAccount, service := asoObjects(account)

		for _, obj := range []client.Object{asoAccount, service} {
			Expect(metav1.IsControlledBy(obj, stored)).To(BeTrue(), "%T", obj)
			Expect(obj.GetLabels()).To(HaveKeyWithValue(blob.ManagedByLabel, blob.ManagedByValue))
			Expect(obj.GetAnnotations()).To(HaveKeyWithValue(annotations.ReconcilePolicy,
				string(annotations.ReconcilePolicyDetachOnDelete)))
		}
		Expect(asoAccount.Spec.AzureName).To(HaveLen(24))
		Expect(asoAccount.Spec.Owner.ARMID).To(Equal(blob.ResourceGroupID(testSubscriptionID, testResourceGroup)))
		Expect(asoAccount.Spec.Location).To(HaveValue(Equal("norwayeast")))
		Expect(asoAccount.Spec.Sku.Name).To(HaveValue(Equal(storagev1.SkuName_Standard_ZRS)))
		Expect(asoAccount.Spec.AllowSharedKeyAccess).To(HaveValue(BeFalse()))
		Expect(asoAccount.Spec.NetworkAcls.VirtualNetworkRules).To(HaveLen(1))
		Expect(asoAccount.Spec.Tags).To(HaveKeyWithValue("env", "at22"))
		Expect(asoAccount.Spec.Tags).To(HaveKeyWithValue("team", "team-a"))
		Expect(asoAccount.Spec.Tags).NotTo(HaveKey("ENV"), "a platform tag wins")
		Expect(service.Spec.Owner.Name).To(Equal(account.Name))
		Expect(service.Spec.IsVersioningEnabled).To(HaveValue(BeTrue()))

		Expect(stored.Status.AzureName).To(Equal(asoAccount.Spec.AzureName))
		Expect(stored.Status.ObservedGeneration).To(Equal(stored.Generation))
		expectCondition(stored, blobv1alpha1.ConditionAccountReady, metav1.ConditionUnknown, conditions.ReasonReconciling.Name)
		expectCondition(stored, blobv1alpha1.ConditionBlobServiceReady, metav1.ConditionFalse, ReasonAccountNotReady)
		expectCondition(stored, blobv1alpha1.ConditionReady, metav1.ConditionUnknown, conditions.ReasonReconciling.Name)
	})

	It("follows ASO from not ready to account ready to ready", func() {
		account := newStorageAccount("app-two", nil)
		createStorageAccount(account)
		r := newReconciler(nil)
		reconcile(r, account)
		asoAccount, service := asoObjects(account)

		report(asoAccount, metav1.ConditionTrue, conditions.ReasonSucceeded, "", func() {
			asoAccount.Status.Id = ptr.To("/subscriptions/x/storageAccounts/" + asoAccount.Spec.AzureName)
			asoAccount.Status.PrimaryEndpoints = &storagev1.Endpoints_STATUS{Blob: ptr.To("https://a.blob.core.windows.net/")}
		})
		stored := reconcile(r, account)
		Expect(stored.Status.ResourceID).To(Equal("/subscriptions/x/storageAccounts/" + asoAccount.Spec.AzureName))
		Expect(stored.Status.BlobEndpoint).To(Equal("https://a.blob.core.windows.net/"))
		expectCondition(stored, blobv1alpha1.ConditionAccountReady, metav1.ConditionTrue, conditions.ReasonSucceeded)
		expectCondition(stored, blobv1alpha1.ConditionBlobServiceReady, metav1.ConditionUnknown, conditions.ReasonReconciling.Name)
		expectCondition(stored, blobv1alpha1.ConditionReady, metav1.ConditionUnknown, conditions.ReasonReconciling.Name)

		report(service, metav1.ConditionTrue, conditions.ReasonSucceeded, "", nil)
		stored = reconcile(r, account)
		expectCondition(stored, blobv1alpha1.ConditionBlobServiceReady, metav1.ConditionTrue, conditions.ReasonSucceeded)
		expectCondition(stored, blobv1alpha1.ConditionReady, metav1.ConditionTrue, ReasonReady)
		Expect(meta.FindStatusCondition(stored.Status.Conditions, string(blobv1alpha1.ConditionReady)).Message).
			To(Equal("the storage account is ready"))

		By("a second reconcile changes no object")
		asoAccount, service = asoObjects(account)
		again := reconcile(r, account)
		asoAgain, serviceAgain := asoObjects(account)
		Expect(again.ResourceVersion).To(Equal(stored.ResourceVersion))
		Expect(asoAgain.ResourceVersion).To(Equal(asoAccount.ResourceVersion))
		Expect(serviceAgain.ResourceVersion).To(Equal(service.ResourceVersion))
	})

	It("passes an ASO error of the storage account to AccountReady and Ready", func() {
		account := newStorageAccount("app-three", nil)
		createStorageAccount(account)
		r := newReconciler(nil)
		reconcile(r, account)
		asoAccount, _ := asoObjects(account)

		message := "The client has no permission to join the subnet"
		report(asoAccount, metav1.ConditionFalse, "LinkedAuthorizationFailed", message, nil)
		stored := reconcile(r, account)
		Expect(expectCondition(stored, blobv1alpha1.ConditionAccountReady, metav1.ConditionFalse,
			"LinkedAuthorizationFailed").Message).To(Equal(message))
		Expect(expectCondition(stored, blobv1alpha1.ConditionReady, metav1.ConditionFalse,
			"LinkedAuthorizationFailed").Message).To(Equal(message))
		expectCondition(stored, blobv1alpha1.ConditionBlobServiceReady, metav1.ConditionFalse, ReasonAccountNotReady)

		report(asoAccount, metav1.ConditionFalse, "Bad Reason", message, nil)
		stored = reconcile(r, account)
		Expect(expectCondition(stored, blobv1alpha1.ConditionAccountReady, metav1.ConditionFalse,
			ReasonAccountNotReady).Message).To(Equal("Bad Reason: " + message))
	})

	It("creates nothing when an ASO object exists that the StorageAccount does not control", func() {
		account := newStorageAccount("app-four", nil)
		foreign := &storagev1.StorageAccountsBlobService{ObjectMeta: metav1.ObjectMeta{Name: account.Name, Namespace: testNamespace}}
		foreign.Spec.Owner = &genruntime.KnownResourceReference{Name: account.Name}
		Expect(k8sClient.Create(ctx, foreign)).To(Succeed())
		createStorageAccount(account)

		_, err := newReconciler(nil).Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(account)})
		Expect(err).To(MatchError(ContainSubstring("StorageAccountsBlobService.storage.azure.com app-four exists")))
		stored := &blobv1alpha1.StorageAccount{}
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(account), stored)).To(Succeed())
		expectCondition(stored, blobv1alpha1.ConditionAccountReady, metav1.ConditionFalse, ReasonApplyFailed)
		Expect(expectCondition(stored, blobv1alpha1.ConditionBlobServiceReady, metav1.ConditionFalse,
			ReasonApplyFailed).Message).To(ContainSubstring("StorageAccountsBlobService.storage.azure.com"))
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(foreign), foreign)).To(Succeed())
		Expect(foreign.OwnerReferences).To(BeEmpty())
		err = k8sClient.Get(ctx, client.ObjectKeyFromObject(account), &storagev1.StorageAccount{})
		Expect(apierrors.IsNotFound(err)).To(BeTrue(), "expected no ASO StorageAccount, got %v", err)
	})

	It("refuses a foreign ASO StorageAccount, also in an apply with no check first", func() {
		account := newStorageAccount("app-eight", nil)
		foreign := foreignStorageAccount(account.Name)
		Expect(k8sClient.Create(ctx, foreign)).To(Succeed())
		createStorageAccount(account)
		r := newReconciler(nil)

		_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(account)})
		Expect(err).To(MatchError(ContainSubstring("StorageAccount.storage.azure.com app-eight exists")))
		desired := &storagev1.StorageAccount{
			ObjectMeta: metav1.ObjectMeta{Name: account.Name, Namespace: testNamespace},
			Spec:       *foreign.Spec.DeepCopy(),
		}
		Expect(applyControlled(ctx, r.Client, r.Scheme, account, desired)).To(MatchError(ContainSubstring("does not control it")))
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(foreign), foreign)).To(Succeed())
		Expect(foreign.OwnerReferences).To(BeEmpty())
	})

	It("creates no second storage account when the ASO StorageAccount is missing and the name changed", func() {
		account := newStorageAccount("app-nine", nil)
		createStorageAccount(account)
		oldName := reconcile(newReconciler(nil), account).Status.AzureName
		asoAccount, _ := asoObjects(account)
		Expect(k8sClient.Delete(ctx, asoAccount)).To(Succeed())

		moved := newReconciler(func(c *config.OperatorConfig) { c.ResourceGroup = "rg-other" })
		_, err := moved.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(account)})
		Expect(err).To(MatchError(ContainSubstring("does not create a second storage account")))
		stored := &blobv1alpha1.StorageAccount{}
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(account), stored)).To(Succeed())
		Expect(stored.Status.AzureName).To(Equal(oldName))
		Expect(expectCondition(stored, blobv1alpha1.ConditionAccountReady, metav1.ConditionFalse,
			ReasonApplyFailed).Message).To(ContainSubstring(oldName))
		err = k8sClient.Get(ctx, client.ObjectKeyFromObject(account), &storagev1.StorageAccount{})
		Expect(apierrors.IsNotFound(err)).To(BeTrue(), "expected no ASO StorageAccount, got %v", err)

		By("the old configuration creates the ASO StorageAccount again with the old name")
		reconcile(newReconciler(nil), account)
		asoAccount, _ = asoObjects(account)
		Expect(asoAccount.Spec.AzureName).To(Equal(oldName))
	})

	It("applies a change of spec.tags and of the deletion policy", func() {
		account := newStorageAccount("app-five", nil)
		createStorageAccount(account)
		r := newReconciler(nil)
		reconcile(r, account)
		asoAccount, _ := asoObjects(account)
		report(asoAccount, metav1.ConditionTrue, conditions.ReasonSucceeded, "", nil)

		updateSpec(account, func(a *blobv1alpha1.StorageAccount) {
			a.Spec.Tags = map[string]string{"team": "team-b"}
			a.Spec.DeletionPolicy = blobv1alpha1.DeletionPolicyDelete
		})
		stored := reconcile(r, account)
		expectCondition(stored, blobv1alpha1.ConditionAccountReady, metav1.ConditionUnknown,
			conditions.ReasonReconciling.Name) // the Ready condition of ASO is for the old generation
		asoAccount, service := asoObjects(account)
		Expect(asoAccount.Spec.Tags).To(HaveKeyWithValue("team", "team-b"))
		Expect(asoAccount.Annotations).To(HaveKeyWithValue(annotations.ReconcilePolicy,
			string(annotations.ReconcilePolicyManage)))
		Expect(service.Annotations).To(HaveKeyWithValue(annotations.ReconcilePolicy,
			string(annotations.ReconcilePolicyDetachOnDelete)), "ASO cannot delete a blob service")

		updateSpec(account, func(a *blobv1alpha1.StorageAccount) { a.Spec.DeletionPolicy = blobv1alpha1.DeletionPolicyRetain })
		reconcile(r, account)
		asoAccount, _ = asoObjects(account)
		Expect(asoAccount.Annotations).To(HaveKeyWithValue(annotations.ReconcilePolicy,
			string(annotations.ReconcilePolicyDetachOnDelete)))
	})

	It("uses spec.redundancy, and keeps the settings of an account that exists when the configuration changes", func() {
		set := newStorageAccount("app-six", func(a *blobv1alpha1.StorageAccount) { a.Spec.Redundancy = blobv1alpha1.RedundancyGRS })
		unset := newStorageAccount("app-seven", nil)
		createStorageAccount(set)
		createStorageAccount(unset)
		reconcile(newReconciler(nil), set)
		reconcile(newReconciler(nil), unset)
		before, _ := asoObjects(unset)

		changed := newReconciler(func(c *config.OperatorConfig) {
			c.DefaultRedundancy = blobv1alpha1.RedundancyLRS
			c.Location = "swedencentral"
			c.ResourceGroup = "rg-other"
		})
		reconcile(changed, set)
		reconcile(changed, unset)
		asoSet, _ := asoObjects(set)
		after, _ := asoObjects(unset)
		Expect(asoSet.Spec.Sku.Name).To(HaveValue(Equal(storagev1.SkuName_Standard_GRS)))
		Expect(after.Spec.Sku.Name).To(HaveValue(Equal(storagev1.SkuName_Standard_ZRS)))
		Expect(after.Spec.Location).To(HaveValue(Equal("norwayeast")))
		Expect(after.Spec.AzureName).To(Equal(before.Spec.AzureName))
		Expect(after.Spec.Owner).To(Equal(before.Spec.Owner))

		By("a set spec.redundancy replaces a change of the ASO SKU by hand")
		asoSet.Spec.Sku.Name = ptr.To(storagev1.SkuName_Standard_LRS)
		Expect(k8sClient.Update(ctx, asoSet)).To(Succeed())
		reconcile(changed, set)
		asoSet, _ = asoObjects(set)
		Expect(asoSet.Spec.Sku.Name).To(HaveValue(Equal(storagev1.SkuName_Standard_GRS)))
	})

	DescribeTable("passes an update of an ASO object only when it matters",
		func(change func(*storagev1.StorageAccount), want bool) {
			old := &storagev1.StorageAccount{ObjectMeta: metav1.ObjectMeta{Generation: 1}}
			updated := old.DeepCopy()
			change(updated)
			Expect(asoResourceChanged().Update(event.UpdateEvent{ObjectOld: old, ObjectNew: updated})).To(Equal(want))
		},
		Entry("generation", func(a *storagev1.StorageAccount) { a.Generation = 2 }, true),
		Entry("status", func(a *storagev1.StorageAccount) { a.Status.Id = ptr.To("id") }, true),
		Entry("reconcile policy", func(a *storagev1.StorageAccount) {
			a.Annotations = map[string]string{annotations.ReconcilePolicy: "manage"}
		}, true),
		Entry("controller", func(a *storagev1.StorageAccount) {
			a.OwnerReferences = []metav1.OwnerReference{{Name: "app-one", Controller: ptr.To(true)}}
		}, true),
		Entry("poller annotation of ASO", func(a *storagev1.StorageAccount) {
			a.Annotations = map[string]string{pollerAnnotation: "token"}
		}, false),
	)
})

var _ = Describe("StorageAccount reconciler on delete", func() {
	withPolicy := func(policy blobv1alpha1.DeletionPolicy) func(*blobv1alpha1.StorageAccount) {
		return func(a *blobv1alpha1.StorageAccount) { a.Spec.DeletionPolicy = policy }
	}

	It("writes detach-on-delete before it removes the finalizer when the delete comes before the reconcile of Retain", func() {
		account := newStorageAccount("app-ten", withPolicy(blobv1alpha1.DeletionPolicyDelete))
		createStorageAccount(account)
		reconcile(newReconciler(nil), account)
		asoAccount, _ := asoObjects(account)
		Expect(asoAccount.Annotations).To(HaveKeyWithValue(annotations.ReconcilePolicy,
			string(annotations.ReconcilePolicyManage)))

		updateSpec(account, withPolicy(blobv1alpha1.DeletionPolicyRetain))
		Expect(k8sClient.Delete(ctx, account)).To(Succeed())
		r := newReconciler(nil)
		policyAtRemoval := recordPolicyAtRemoval(r)
		reconcileGone(r, account)

		Expect(*policyAtRemoval).To(Equal(string(annotations.ReconcilePolicyDetachOnDelete)))
		asoAccount, service := asoObjects(account)
		Expect(asoAccount.Annotations).To(HaveKeyWithValue(annotations.ReconcilePolicy,
			string(annotations.ReconcilePolicyDetachOnDelete)))
		Expect(service.Annotations).To(HaveKeyWithValue(annotations.ReconcilePolicy,
			string(annotations.ReconcilePolicyDetachOnDelete)))
	})

	It("keeps manage for Delete, and the For predicate passes the delete", func() {
		account := newStorageAccount("app-eleven", withPolicy(blobv1alpha1.DeletionPolicyDelete))
		createStorageAccount(account)
		r := newReconciler(nil)
		stored := reconcile(r, account)

		Expect(k8sClient.Delete(ctx, account)).To(Succeed())
		deleting := &blobv1alpha1.StorageAccount{}
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(account), deleting)).To(Succeed())
		Expect(deleting.DeletionTimestamp).NotTo(BeNil())
		Expect(storageAccountChanged().Update(event.UpdateEvent{ObjectOld: stored, ObjectNew: deleting})).
			To(BeTrue(), "the API server changes the generation when it sets the deletion timestamp")

		reconcileGone(r, account)
		asoAccount, _ := asoObjects(account)
		Expect(asoAccount.Annotations).To(HaveKeyWithValue(annotations.ReconcilePolicy,
			string(annotations.ReconcilePolicyManage)))
	})

	It("removes the finalizer when the ASO StorageAccount is missing", func() {
		account := newStorageAccount("app-twelve", nil)
		createStorageAccount(account)
		r := newReconciler(nil)
		Expect(reconcile(r, account).Finalizers).To(ConsistOf(storageAccountFinalizer))
		asoAccount, _ := asoObjects(account)
		Expect(k8sClient.Delete(ctx, asoAccount)).To(Succeed())

		Expect(k8sClient.Delete(ctx, account)).To(Succeed())
		reconcileGone(r, account)
	})

	It("removes the finalizer and does not change an ASO StorageAccount that it does not control", func() {
		account := newStorageAccount("app-thirteen", withPolicy(blobv1alpha1.DeletionPolicyDelete))
		foreign := foreignStorageAccount(account.Name)
		Expect(k8sClient.Create(ctx, foreign)).To(Succeed())
		createStorageAccount(account)
		r := newReconciler(nil)
		_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(account)})
		Expect(err).To(MatchError(ContainSubstring("does not control it")))
		expectFinalizer(account)

		Expect(k8sClient.Delete(ctx, account)).To(Succeed())
		reconcileGone(r, account)
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(foreign), foreign)).To(Succeed())
		Expect(foreign.Annotations).NotTo(HaveKey(annotations.ReconcilePolicy))
		Expect(foreign.OwnerReferences).To(BeEmpty())
	})

	It("keeps the finalizer when the policy write fails", func() {
		account := newStorageAccount("app-fourteen", withPolicy(blobv1alpha1.DeletionPolicyDelete))
		createStorageAccount(account)
		reconcile(newReconciler(nil), account)
		updateSpec(account, withPolicy(blobv1alpha1.DeletionPolicyRetain))
		Expect(k8sClient.Delete(ctx, account)).To(Succeed())

		r := newReconciler(nil)
		r.Client = interceptedClient(interceptor.Funcs{
			Patch: func(ctx context.Context, c client.WithWatch, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
				if _, ok := obj.(*storagev1.StorageAccount); ok {
					return apierrors.NewServiceUnavailable("the webhook does not answer")
				}
				return c.Patch(ctx, obj, patch, opts...)
			},
		})
		_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(account)})
		Expect(err).To(MatchError(ContainSubstring("the webhook does not answer")))
		expectFinalizer(account)
	})

	It("keeps the finalizer when deletionPolicy changes during the delete, and writes the new policy next time", func() {
		account := newStorageAccount("app-fifteen", withPolicy(blobv1alpha1.DeletionPolicyDelete))
		createStorageAccount(account)
		reconcile(newReconciler(nil), account)
		Expect(k8sClient.Delete(ctx, account)).To(Succeed())

		r := newReconciler(nil)
		r.Client = interceptedClient(interceptor.Funcs{
			Patch: func(ctx context.Context, c client.WithWatch, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
				if _, ok := obj.(*blobv1alpha1.StorageAccount); ok {
					// The team changes the policy after the read of the reconciler.
					updateSpec(newStorageAccount(account.Name, nil), withPolicy(blobv1alpha1.DeletionPolicyRetain))
				}
				return c.Patch(ctx, obj, patch, opts...)
			},
		})
		_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(account)})
		Expect(apierrors.IsConflict(err)).To(BeTrue(), "expected a conflict, got %v", err)
		expectFinalizer(account)

		reconcileGone(newReconciler(nil), account)
		asoAccount, _ := asoObjects(account)
		Expect(asoAccount.Annotations).To(HaveKeyWithValue(annotations.ReconcilePolicy,
			string(annotations.ReconcilePolicyDetachOnDelete)))
	})

	It("does not change the stored ASO StorageAccount when the cache holds an old version", func() {
		account := newStorageAccount("app-sixteen", withPolicy(blobv1alpha1.DeletionPolicyDelete))
		createStorageAccount(account)
		reconcile(newReconciler(nil), account)
		cached, _ := asoObjects(account)

		By("a team replaces the ASO StorageAccount with its own, and the cache does not see it")
		Expect(k8sClient.Delete(ctx, cached.DeepCopy())).To(Succeed())
		foreign := foreignStorageAccount(account.Name)
		foreign.Annotations = map[string]string{annotations.ReconcilePolicy: string(annotations.ReconcilePolicyManage)}
		Expect(k8sClient.Create(ctx, foreign)).To(Succeed())
		updateSpec(account, withPolicy(blobv1alpha1.DeletionPolicyRetain))
		Expect(k8sClient.Delete(ctx, account)).To(Succeed())

		r := newReconciler(nil)
		r.Client = interceptedClient(interceptor.Funcs{
			Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
				if aso, ok := obj.(*storagev1.StorageAccount); ok {
					cached.DeepCopyInto(aso)
					return nil
				}
				return c.Get(ctx, key, obj, opts...)
			},
		})
		_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(account)})
		Expect(apierrors.IsConflict(err)).To(BeTrue(), "expected a conflict, got %v", err)
		expectFinalizer(account)
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(foreign), foreign)).To(Succeed())
		Expect(foreign.Annotations).To(HaveKeyWithValue(annotations.ReconcilePolicy,
			string(annotations.ReconcilePolicyManage)))
	})

	It("writes a later change of deletionPolicy while another finalizer keeps the StorageAccount", func() {
		account := newStorageAccount("app-seventeen", func(a *blobv1alpha1.StorageAccount) {
			a.Spec.DeletionPolicy = blobv1alpha1.DeletionPolicyDelete
			a.Finalizers = []string{"team-a.example.com/hold"}
		})
		createStorageAccount(account)
		r := newReconciler(nil)
		reconcile(r, account)
		Expect(k8sClient.Delete(ctx, account)).To(Succeed())
		Expect(reconcile(r, account).Finalizers).To(ConsistOf("team-a.example.com/hold"))

		updateSpec(account, withPolicy(blobv1alpha1.DeletionPolicyRetain))
		reconcile(r, account)
		asoAccount, _ := asoObjects(account)
		Expect(asoAccount.Annotations).To(HaveKeyWithValue(annotations.ReconcilePolicy,
			string(annotations.ReconcilePolicyDetachOnDelete)))
	})
})

// createReference creates a BlobContainer that refers to account.
func createReference(name string, account *blobv1alpha1.StorageAccount, finalizers ...string) *blobv1alpha1.BlobContainer {
	container := newBlobContainer(name, func(c *blobv1alpha1.BlobContainer) {
		c.Namespace = account.Namespace
		c.Finalizers = finalizers
		c.Spec.Account.Name = account.Name
	})
	Expect(k8sClient.Create(ctx, container)).To(Succeed())
	DeferCleanup(removeReference, container)
	return container
}

// removeReference deletes container and removes its finalizers. A container
// that is gone is not an error.
func removeReference(container *blobv1alpha1.BlobContainer) {
	Expect(client.IgnoreNotFound(k8sClient.Delete(ctx, container))).To(Succeed())
	noFinalizers := client.RawPatch(types.MergePatchType, []byte(`{"metadata":{"finalizers":null}}`))
	Expect(client.IgnoreNotFound(k8sClient.Patch(ctx, container.DeepCopy(), noFinalizers))).To(Succeed())
}

// expectDeleteWaits expects that the stored StorageAccount has the finalizer,
// and that Ready gives the names of the BlobContainers.
func expectDeleteWaits(stored *blobv1alpha1.StorageAccount, names string) {
	Expect(stored.Finalizers).To(ContainElement(storageAccountFinalizer))
	Expect(stored.Status.ObservedGeneration).To(Equal(stored.Generation))
	Expect(expectCondition(stored, blobv1alpha1.ConditionReady, metav1.ConditionFalse, ReasonBlobContainersExist).Message).
		To(Equal("the delete waits until these BlobContainer objects are gone: " + names))
}

// startAccountManager starts a manager with only the StorageAccount
// controller for namespace. The cleanup stops it.
func startAccountManager(namespace string) {
	mgr, err := ctrl.NewManager(cfg, ctrl.Options{
		Scheme:                 k8sClient.Scheme(),
		Metrics:                metricsserver.Options{BindAddress: "0"},
		HealthProbeBindAddress: "0",
		Cache:                  cache.Options{DefaultNamespaces: map[string]cache.Config{namespace: {}}},
		Controller:             ctrlconfig.Controller{SkipNameValidation: ptr.To(true)},
	})
	Expect(err).NotTo(HaveOccurred())
	r := newReconciler(nil)
	r.Client, r.APIReader = mgr.GetClient(), mgr.GetAPIReader()
	Expect(r.SetupWithManager(mgr)).To(Succeed())

	mgrCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer GinkgoRecover()
		defer close(done)
		Expect(mgr.Start(mgrCtx)).To(Succeed())
	}()
	DeferCleanup(func() {
		cancel()
		<-done
	})
}

var _ = Describe("StorageAccount reconciler on delete with a BlobContainer", func() {
	DescribeTable("keeps the StorageAccount and its ASO objects, and names the BlobContainers in Ready",
		func(name string, policy blobv1alpha1.DeletionPolicy) {
			account := newStorageAccount(name, func(a *blobv1alpha1.StorageAccount) { a.Spec.DeletionPolicy = policy })
			createStorageAccount(account)
			r := newReconciler(nil)
			reconcile(r, account)
			asoAccount, service := asoObjects(account)
			report(asoAccount, metav1.ConditionTrue, conditions.ReasonSucceeded, "", nil)
			report(service, metav1.ConditionTrue, conditions.ReasonSucceeded, "", nil)
			ready := reconcile(r, account)
			expectCondition(ready, blobv1alpha1.ConditionReady, metav1.ConditionTrue, ReasonReady)
			receipts := createReference(name+"-receipts", account)
			createReference(name+"-invoices", account)

			Expect(k8sClient.Delete(ctx, account)).To(Succeed())
			result, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(account)})
			Expect(err).NotTo(HaveOccurred())
			Expect(result).To(Equal(ctrl.Result{}), "the wait starts no retry")
			stored := &blobv1alpha1.StorageAccount{}
			Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(account), stored)).To(Succeed())
			expectDeleteWaits(stored, name+"-invoices, "+name+"-receipts")
			for _, kept := range []blobv1alpha1.ConditionType{
				blobv1alpha1.ConditionAccountReady, blobv1alpha1.ConditionBlobServiceReady,
			} {
				Expect(meta.FindStatusCondition(stored.Status.Conditions, string(kept))).
					To(Equal(meta.FindStatusCondition(ready.Status.Conditions, string(kept))), "condition %s", kept)
			}
			asoAccount, service = asoObjects(account)
			Expect(asoAccount.DeletionTimestamp).To(BeNil())
			Expect(service.DeletionTimestamp).To(BeNil())

			By("a second reconcile writes no status")
			Expect(reconcile(r, account).ResourceVersion).To(Equal(stored.ResourceVersion))

			By("the last BlobContainer still stops the delete")
			removeReference(receipts)
			expectDeleteWaits(reconcile(r, account), name+"-invoices")
		},
		Entry("with Retain", "app-eighteen", blobv1alpha1.DeletionPolicyRetain),
		Entry("with Delete", "app-nineteen", blobv1alpha1.DeletionPolicyDelete),
	)

	It("lets the StorageAccount go when the last BlobContainer is gone, and uses a deletionPolicy that changed during the wait", func() {
		account := newStorageAccount("app-one", func(a *blobv1alpha1.StorageAccount) {
			a.Namespace = createNamespace("product-team-")
			a.Spec.DeletionPolicy = blobv1alpha1.DeletionPolicyDelete
		})
		createStorageAccount(account)
		invoices, receipts := createReference("invoices", account), createReference("receipts", account)
		startAccountManager(account.Namespace)
		eventually := func(check func(Gomega, *blobv1alpha1.StorageAccount)) {
			GinkgoHelper()
			Eventually(func(g Gomega) {
				stored := &blobv1alpha1.StorageAccount{}
				g.Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(account), stored)).To(Succeed())
				check(g, stored)
			}, waitTimeout).Should(Succeed())
		}
		waitsFor := func(names string) {
			GinkgoHelper()
			eventually(func(g Gomega, stored *blobv1alpha1.StorageAccount) {
				ready := meta.FindStatusCondition(stored.Status.Conditions, string(blobv1alpha1.ConditionReady))
				g.Expect(ready).NotTo(BeNil())
				g.Expect(ready.Reason).To(Equal(ReasonBlobContainersExist))
				g.Expect(ready.Message).To(HaveSuffix(": " + names))
				g.Expect(ready.ObservedGeneration).To(Equal(stored.Generation))
			})
		}
		eventually(func(g Gomega, stored *blobv1alpha1.StorageAccount) {
			g.Expect(stored.Finalizers).To(ContainElement(storageAccountFinalizer))
			g.Expect(stored.Status.AzureName).NotTo(BeEmpty())
		})

		Expect(k8sClient.Delete(ctx, account)).To(Succeed())
		waitsFor("invoices, receipts")
		removeReference(invoices)
		waitsFor("receipts")

		updateSpec(account, func(a *blobv1alpha1.StorageAccount) { a.Spec.DeletionPolicy = blobv1alpha1.DeletionPolicyRetain })
		waitsFor("receipts")
		asoAccount, _ := asoObjects(account)
		Expect(asoAccount.Annotations).To(HaveKeyWithValue(annotations.ReconcilePolicy,
			string(annotations.ReconcilePolicyDetachOnDelete)), "Ready has the new generation only after the policy write")

		removeReference(receipts)
		Eventually(func() bool {
			return apierrors.IsNotFound(k8sClient.Get(ctx, client.ObjectKeyFromObject(account), &blobv1alpha1.StorageAccount{}))
		}, waitTimeout).Should(BeTrue(), "the StorageAccount is gone")
	})

	It("does not wait for a BlobContainer of another StorageAccount or in another namespace", func() {
		account := newStorageAccount("app-twenty", nil)
		createStorageAccount(account)
		createReference("other-account", newStorageAccount("app-twenty-old", nil))
		createReference("other-namespace", newStorageAccount(account.Name, func(a *blobv1alpha1.StorageAccount) {
			a.Namespace = createNamespace("product-team-")
		}))
		r := newReconciler(nil)
		reconcile(r, account)

		Expect(k8sClient.Delete(ctx, account)).To(Succeed())
		reconcileGone(r, account)
	})

	It("waits for a BlobContainer with a deletion timestamp that another finalizer keeps", func() {
		account := newStorageAccount("app-twenty-one", nil)
		createStorageAccount(account)
		container := createReference("held", account, "team-a.example.com/hold")
		r := newReconciler(nil)
		reconcile(r, account)

		Expect(k8sClient.Delete(ctx, container)).To(Succeed())
		Expect(k8sClient.Delete(ctx, account)).To(Succeed())
		expectDeleteWaits(reconcile(r, account), "held")

		removeReference(container)
		reconcileGone(r, account)
	})

	It("waits for a BlobContainer that the cache does not have yet", func() {
		account := newStorageAccount("app-twenty-two", nil)
		createStorageAccount(account)
		createReference("not-in-cache", account)
		r := newReconciler(nil)
		r.Client = interceptedClient(interceptor.Funcs{
			List: func(ctx context.Context, c client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
				if _, ok := list.(*blobv1alpha1.BlobContainerList); ok {
					return nil
				}
				return c.List(ctx, list, opts...)
			},
		})
		reconcile(r, account)

		Expect(k8sClient.Delete(ctx, account)).To(Succeed())
		expectDeleteWaits(reconcile(r, account), "not-in-cache")
	})

	It("writes no old condition when the cache does not have the last status yet", func() {
		account := newStorageAccount("app-twenty-five", nil)
		createStorageAccount(account)
		createReference("old-cache", account)
		r := newReconciler(nil)
		cached := reconcile(r, account)
		asoAccount, _ := asoObjects(account)
		report(asoAccount, metav1.ConditionTrue, conditions.ReasonSucceeded, "", nil)
		reconcile(r, account)
		Expect(k8sClient.Delete(ctx, account)).To(Succeed())

		By("the cache has the delete, but the status from before the last write")
		stored := &blobv1alpha1.StorageAccount{}
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(account), stored)).To(Succeed())
		cached.Generation, cached.DeletionTimestamp = stored.Generation, stored.DeletionTimestamp
		old := newReconciler(nil)
		old.Client = interceptedClient(interceptor.Funcs{
			Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
				if a, ok := obj.(*blobv1alpha1.StorageAccount); ok {
					cached.DeepCopyInto(a)
					return nil
				}
				return c.Get(ctx, key, obj, opts...)
			},
		})
		_, err := old.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(account)})
		Expect(apierrors.IsConflict(err)).To(BeTrue(), "expected a conflict, got %v", err)

		By("the next reconcile has the last status")
		stored = reconcile(r, account)
		expectDeleteWaits(stored, "old-cache")
		Expect(meta.IsStatusConditionTrue(stored.Status.Conditions, string(blobv1alpha1.ConditionAccountReady))).To(BeTrue())
	})

	It("waits also when the ASO StorageAccount is missing", func() {
		account := newStorageAccount("app-twenty-six", nil)
		createStorageAccount(account)
		createReference("no-aso-account", account)
		r := newReconciler(nil)
		reconcile(r, account)
		asoAccount, _ := asoObjects(account)
		Expect(k8sClient.Delete(ctx, asoAccount)).To(Succeed())

		Expect(k8sClient.Delete(ctx, account)).To(Succeed())
		expectDeleteWaits(reconcile(r, account), "no-aso-account")
	})

	It("keeps the finalizer when it cannot list the BlobContainers", func() {
		account := newStorageAccount("app-twenty-three", nil)
		createStorageAccount(account)
		r := newReconciler(nil)
		reconcile(r, account)
		r.APIReader = interceptedClient(interceptor.Funcs{
			List: func(context.Context, client.WithWatch, client.ObjectList, ...client.ListOption) error {
				return apierrors.NewServiceUnavailable("the API server does not answer")
			},
		})

		Expect(k8sClient.Delete(ctx, account)).To(Succeed())
		_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(account)})
		Expect(err).To(MatchError(ContainSubstring("the API server does not answer")))
		expectFinalizer(account)
	})

	It("writes no wait to the status when only another finalizer keeps the StorageAccount", func() {
		account := newStorageAccount("app-twenty-four", func(a *blobv1alpha1.StorageAccount) {
			a.Finalizers = []string{"team-a.example.com/hold"}
		})
		createStorageAccount(account)
		r := newReconciler(nil)
		reconcile(r, account)
		Expect(k8sClient.Delete(ctx, account)).To(Succeed())
		before := reconcile(r, account)
		Expect(before.Finalizers).To(ConsistOf("team-a.example.com/hold"))

		createReference("too-late", account)
		Expect(reconcile(r, account).ResourceVersion).To(Equal(before.ResourceVersion))
	})

	It("starts a reconcile of the StorageAccount only when a BlobContainer is gone", func() {
		container := newContainer("invoices", "app-one")
		Expect(accountOfContainer(ctx, container)).To(ConsistOf(ctrl.Request{
			NamespacedName: client.ObjectKey{Namespace: containerNamespace, Name: "app-one"},
		}))
		passes := blobContainerGone()
		Expect(passes.Delete(event.DeleteEvent{Object: container})).To(BeTrue())
		Expect(passes.Create(event.CreateEvent{Object: container})).To(BeFalse())
		Expect(passes.Update(event.UpdateEvent{ObjectOld: container, ObjectNew: container})).To(BeFalse())
		Expect(passes.Generic(event.GenericEvent{Object: container})).To(BeFalse())
	})
})
