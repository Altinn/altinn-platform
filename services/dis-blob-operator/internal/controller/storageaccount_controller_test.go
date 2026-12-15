package controller

import (
	"fmt"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"

	blobv1alpha1 "github.com/Altinn/altinn-platform/services/dis-blob-operator/api/v1alpha1"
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
		Expect(k8sClient.Delete(ctx, account)).To(Succeed())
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

var _ = Describe("StorageAccount reconciler", func() {
	It("reconciles an existing StorageAccount without error", func() {
		createStorageAccount(newStorageAccount("reconcile", nil))

		reconciler := &StorageAccountReconciler{Client: k8sClient, Scheme: k8sClient.Scheme()}
		_, err := reconciler.Reconcile(ctx, ctrl.Request{
			NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "reconcile"},
		})
		Expect(err).NotTo(HaveOccurred())
	})

	It("returns without error for a StorageAccount that does not exist", func() {
		reconciler := &StorageAccountReconciler{Client: k8sClient, Scheme: k8sClient.Scheme()}
		_, err := reconciler.Reconcile(ctx, ctrl.Request{
			NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "missing"},
		})
		Expect(err).NotTo(HaveOccurred())
	})
})
