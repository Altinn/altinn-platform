package controller

import (
	"fmt"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"

	blobv1alpha1 "github.com/Altinn/altinn-platform/services/dis-blob-operator/api/v1alpha1"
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

var _ = Describe("BlobContainer reconciler", func() {
	It("reconciles an existing BlobContainer without error", func() {
		createBlobContainer(newBlobContainer("reconcile", nil))

		reconciler := &BlobContainerReconciler{Client: k8sClient, Scheme: k8sClient.Scheme()}
		_, err := reconciler.Reconcile(ctx, ctrl.Request{
			NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "reconcile"},
		})
		Expect(err).NotTo(HaveOccurred())
	})

	It("returns without error for a BlobContainer that does not exist", func() {
		reconciler := &BlobContainerReconciler{Client: k8sClient, Scheme: k8sClient.Scheme()}
		_, err := reconciler.Reconcile(ctx, ctrl.Request{
			NamespacedName: types.NamespacedName{Namespace: testNamespace, Name: "missing"},
		})
		Expect(err).NotTo(HaveOccurred())
	})
})
