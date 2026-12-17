package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

// AccessRole is the role that a principal gets on the container.
// +kubebuilder:validation:Enum=reader;writer
type AccessRole string

const (
	// AccessRoleReader grants Storage Blob Data Reader on the container.
	AccessRoleReader AccessRole = "reader"

	// AccessRoleWriter grants Storage Blob Data Contributor on the container.
	AccessRoleWriter AccessRole = "writer"
)

// MaxPrincipals is the highest number of principals on one container. Keep
// it equal to the MaxItems marker on AccessSpec.Principals.
const MaxPrincipals = 50

// MaxContainerNameLength is the highest number of characters in an Azure
// container name, and in metadata.name of a BlobContainer. Keep it equal to
// the MaxLength marker on BlobContainerSpec.Name and to the rule on
// metadata.name.
const MaxContainerNameLength = 63

// StorageAccountRef points to a StorageAccount in the same namespace.
type StorageAccountRef struct {
	// name is the name of the StorageAccount.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	Name string `json:"name"`
}

// ApplicationIdentityRef points to an ApplicationIdentity.
type ApplicationIdentityRef struct {
	// name is the name of the ApplicationIdentity.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	Name string `json:"name"`

	// namespace is the namespace of the ApplicationIdentity. The default is
	// the namespace of the BlobContainer.
	// +optional
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=63
	Namespace string `json:"namespace,omitempty"`
}

// GroupPrincipalSpec identifies an Entra group.
type GroupPrincipalSpec struct {
	// name is the display name of the Entra group.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=256
	Name string `json:"name"`

	// principalId is the object ID of the Entra group, as a GUID in
	// lowercase.
	// +kubebuilder:validation:MaxLength=36
	// +kubebuilder:validation:Pattern=`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`
	PrincipalId string `json:"principalId"`
}

// ServicePrincipalSpec identifies an Entra service principal that has no
// ApplicationIdentity in the cluster.
type ServicePrincipalSpec struct {
	// name is a label for the principal, for example the name of the managed
	// identity.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=256
	Name string `json:"name"`

	// principalId is the object ID of the Entra service principal, as a GUID
	// in lowercase.
	// +kubebuilder:validation:MaxLength=36
	// +kubebuilder:validation:Pattern=`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`
	PrincipalId string `json:"principalId"`
}

// AccessPrincipalSpec is one principal and the role that it gets.
// +kubebuilder:validation:XValidation:rule="(has(self.identityRef) ? 1 : 0) + (has(self.group) ? 1 : 0) + (has(self.servicePrincipal) ? 1 : 0) == 1",message="a principal must have exactly one source: identityRef, group or servicePrincipal"
type AccessPrincipalSpec struct {
	// role is the role that the principal gets on the container.
	Role AccessRole `json:"role"`

	// userDelegationKey lets the principal get a user delegation key, to sign
	// links to blobs. The operator grants Storage Blob Delegator on the
	// storage account. A link gives no more access than the role.
	// +optional
	UserDelegationKey bool `json:"userDelegationKey,omitempty"`

	// identityRef points to an ApplicationIdentity. The operator reads the
	// principal ID from its status.
	// +optional
	IdentityRef *ApplicationIdentityRef `json:"identityRef,omitempty"`

	// group identifies an Entra group.
	// +optional
	Group *GroupPrincipalSpec `json:"group,omitempty"`

	// servicePrincipal identifies an Entra service principal.
	// +optional
	ServicePrincipal *ServicePrincipalSpec `json:"servicePrincipal,omitempty"`
}

// AccessSpec lists the principals that get a role on the container.
type AccessSpec struct {
	// principals are the principals and their roles. Two principals must not
	// have the same identityRef or the same principalId.
	// +listType=atomic
	// +kubebuilder:validation:MaxItems=50
	// +kubebuilder:validation:XValidation:rule="self.all(p, self.filter(q, (has(p.identityRef) && has(q.identityRef) && p.identityRef == q.identityRef) || ((has(p.group) || has(p.servicePrincipal)) && (has(q.group) || has(q.servicePrincipal)) && (has(p.group) ? p.group.principalId : p.servicePrincipal.principalId) == (has(q.group) ? q.group.principalId : q.servicePrincipal.principalId))).size() <= 1)",message="two principals must not have the same identityRef or the same principalId"
	Principals []AccessPrincipalSpec `json:"principals"`
}

// BlobContainerSpec defines the desired state of BlobContainer.
// +kubebuilder:validation:XValidation:rule="has(self.name) == has(oldSelf.name) && (!has(self.name) || self.name == oldSelf.name)",message="name is immutable: you cannot set, change or remove it after creation",fieldPath=".name"
type BlobContainerSpec struct {
	// account is the StorageAccount that holds the container. It is
	// immutable.
	// +kubebuilder:validation:XValidation:rule="self.name == oldSelf.name",message="account.name is immutable"
	Account StorageAccountRef `json:"account"`

	// name is the name of the container in Azure. The default is
	// metadata.name. It has 3 to 63 characters: lowercase letters, digits
	// and hyphens. It starts and ends with a letter or a digit, and it has no
	// two hyphens in sequence. It is immutable.
	// +optional
	// +kubebuilder:validation:MinLength=3
	// +kubebuilder:validation:MaxLength=63
	// +kubebuilder:validation:XValidation:rule="self.matches('^[a-z0-9]+(-[a-z0-9]+)*$')",message="name must have only lowercase letters, digits and hyphens, start and end with a letter or a digit, and have no two hyphens in sequence"
	Name string `json:"name,omitempty"`

	// access lists the principals that get a role on the container.
	// +optional
	Access *AccessSpec `json:"access,omitempty"`

	// deletionPolicy is what the operator does with the Azure container and
	// its blobs when you delete this resource. Retain keeps them. Delete
	// deletes them.
	// +optional
	// +kubebuilder:default=Retain
	DeletionPolicy DeletionPolicy `json:"deletionPolicy,omitempty"`
}

// BlobContainerStatus defines the observed state of BlobContainer.
type BlobContainerStatus struct {
	// name is the name of the container in Azure.
	// +optional
	Name string `json:"name,omitempty"`

	// resourceId is the Azure resource ID of the container.
	// +optional
	ResourceID string `json:"resourceId,omitempty"`

	// uri is the URI of the container, for example
	// https://<account>.blob.core.windows.net/<container>.
	// +optional
	URI string `json:"uri,omitempty"`

	// conditions are the current state of this BlobContainer.
	// +listType=map
	// +listMapKey=type
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`

	// observedGeneration is the latest generation that the operator
	// reconciled.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`
}

const (
	// ConditionContainerReady reports the Azure container.
	ConditionContainerReady ConditionType = "ContainerReady"

	// ConditionAccessReady reports the role assignments of the principals.
	ConditionAccessReady ConditionType = "AccessReady"
)

// The second rule on metadata.name does not use a regular expression.
// Kubernetes already makes sure that metadata.name has only lowercase
// letters, digits, hyphens and dots, and that it starts and ends with a
// letter or a digit. Before Kubernetes 1.37, the CEL type of metadata.name
// has no maximum length, and the API server estimates the cost of a regular
// expression on it with the maximum size of a request.

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="Account",type="string",JSONPath=".spec.account.name"
// +kubebuilder:printcolumn:name="Container",type="string",JSONPath=".status.name"
// +kubebuilder:printcolumn:name="Ready",type="string",JSONPath=".status.conditions[?(@.type=='Ready')].status"
// +kubebuilder:printcolumn:name="Reason",type="string",JSONPath=".status.conditions[?(@.type=='Ready')].reason"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"
// +kubebuilder:validation:XValidation:rule="size(self.metadata.name) <= 63",message="metadata.name must have at most 63 characters"
// +kubebuilder:validation:XValidation:rule="has(self.spec.name) || (size(self.metadata.name) >= 3 && !self.metadata.name.contains('.') && !self.metadata.name.contains('--'))",message="metadata.name must be a valid container name when spec.name is not set: at least 3 characters, no dots and no two hyphens in sequence"

// BlobContainer is the Schema for the blobcontainers API.
type BlobContainer struct {
	metav1.TypeMeta `json:",inline"`

	// Metadata is standard object metadata.
	// +optional
	metav1.ObjectMeta `json:"metadata,omitzero"`

	// Spec defines the desired state of BlobContainer.
	// +required
	Spec BlobContainerSpec `json:"spec"`

	// Status defines the observed state of BlobContainer.
	// +optional
	Status BlobContainerStatus `json:"status,omitzero"`
}

// +kubebuilder:object:root=true

// BlobContainerList contains a list of BlobContainer.
type BlobContainerList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitzero"`
	Items           []BlobContainer `json:"items"`
}

func init() {
	SchemeBuilder.Register(func(s *runtime.Scheme) error {
		s.AddKnownTypes(SchemeGroupVersion, &BlobContainer{}, &BlobContainerList{})
		return nil
	})
}
