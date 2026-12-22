package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

// Redundancy is how Azure keeps copies of the data in a storage account.
// +kubebuilder:validation:Enum=LRS;ZRS;GRS;GZRS
type Redundancy string

const (
	// RedundancyLRS is locally redundant storage: three copies in one data
	// center.
	RedundancyLRS Redundancy = "LRS"

	// RedundancyZRS is zone-redundant storage: copies in three availability
	// zones of the region.
	RedundancyZRS Redundancy = "ZRS"

	// RedundancyGRS is geo-redundant storage: LRS, plus a copy in the paired
	// region.
	RedundancyGRS Redundancy = "GRS"

	// RedundancyGZRS is geo-zone-redundant storage: ZRS, plus a copy in the
	// paired region.
	RedundancyGZRS Redundancy = "GZRS"
)

// DeletionPolicy is what the operator does with the Azure resource and its
// data when the team deletes the resource in the cluster.
// +kubebuilder:validation:Enum=Retain;Delete
type DeletionPolicy string

const (
	// DeletionPolicyRetain keeps the Azure resource and its data.
	DeletionPolicyRetain DeletionPolicy = "Retain"

	// DeletionPolicyDelete deletes the Azure resource and its data.
	DeletionPolicyDelete DeletionPolicy = "Delete"
)

// MaxTags is the highest number of tags in spec.tags. Azure permits 50 tags
// on a resource, and the operator adds the platform tags. Keep it equal to
// the MaxProperties marker on StorageAccountSpec.Tags.
const MaxTags = 30

// StorageAccountSpec defines the desired state of StorageAccount.
// +kubebuilder:validation:XValidation:rule="has(self.redundancy) == has(oldSelf.redundancy) && (!has(self.redundancy) || self.redundancy == oldSelf.redundancy)",message="redundancy is immutable: you cannot set, change or remove it after creation",fieldPath=".redundancy"
type StorageAccountSpec struct {
	// redundancy is how Azure keeps copies of the data. When it is not set,
	// the operator uses the default from its configuration. It is immutable,
	// because Azure cannot change every redundancy in place.
	// +optional
	Redundancy Redundancy `json:"redundancy,omitempty"`

	// The last rule on tags makes a regular expression from each key, because
	// CEL in Kubernetes can change only the letters A to Z to lowercase.
	// (?i) ignores the case of all letters, and \Q...\E makes the key literal
	// text. The rule is correct only while another rule refuses a backslash
	// in a key. It does not make a regular expression from a key that is
	// longer than the limit of the first rule, so that the API server does
	// not compile a very long one.

	// tags are Azure tags that the operator adds to the platform tags. A
	// platform tag wins over a tag here with the same key.
	// +optional
	// +kubebuilder:validation:MaxProperties=30
	// +kubebuilder:validation:XValidation:rule="self.all(k, size(k) >= 1 && size(k) <= 128 && size(self[k]) <= 256)",message="a tag key must have 1 to 128 characters, and a tag value must have at most 256 characters"
	// +kubebuilder:validation:XValidation:rule="self.all(k, !k.matches(r'[<>%&?/\\\\]'))",message="a tag key must not contain these characters: < > % & ? / \\"
	// +kubebuilder:validation:XValidation:rule="self.all(k, size(k) > 128 || self.exists_one(j, j.matches(r'(?i)^\\Q' + k + r'\\E$')))",message="tag keys must be different when you ignore uppercase and lowercase, because Azure ignores the case of a tag key"
	Tags map[string]string `json:"tags,omitempty"`

	// deletionPolicy is what the operator does with the Azure storage account
	// and its data when you delete this resource. Retain keeps them. Delete
	// deletes them.
	// +optional
	// +kubebuilder:default=Retain
	DeletionPolicy DeletionPolicy `json:"deletionPolicy,omitempty"`
}

// StorageAccountStatus defines the observed state of StorageAccount.
type StorageAccountStatus struct {
	// azureName is the name of the storage account in Azure. The operator
	// makes the name.
	// +optional
	AzureName string `json:"azureName,omitempty"`

	// resourceId is the Azure resource ID of the storage account.
	// +optional
	ResourceID string `json:"resourceId,omitempty"`

	// blobEndpoint is the URL of the blob service of the storage account.
	// +optional
	BlobEndpoint string `json:"blobEndpoint,omitempty"`

	// conditions are the current state of this StorageAccount.
	// +listType=map
	// +listMapKey=type
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`

	// observedGeneration is the latest generation that the operator
	// reconciled.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`
}

// ConditionType is the type of a status condition.
type ConditionType string

const (
	// ConditionReady is True when all other conditions are True. It is False
	// while the delete of a StorageAccount waits for a BlobContainer.
	ConditionReady ConditionType = "Ready"

	// ConditionAccountReady reports the Azure storage account.
	ConditionAccountReady ConditionType = "AccountReady"

	// ConditionBlobServiceReady reports the blob service of the storage
	// account: blob versions and soft delete.
	ConditionBlobServiceReady ConditionType = "BlobServiceReady"
)

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="Ready",type="string",JSONPath=".status.conditions[?(@.type=='Ready')].status"
// +kubebuilder:printcolumn:name="Reason",type="string",JSONPath=".status.conditions[?(@.type=='Ready')].reason"
// +kubebuilder:printcolumn:name="AzureName",type="string",JSONPath=".status.azureName"
// +kubebuilder:printcolumn:name="BlobEndpoint",type="string",JSONPath=".status.blobEndpoint"
// +kubebuilder:validation:XValidation:rule="size(self.metadata.name) <= 63",message="metadata.name must have at most 63 characters, because ASO puts the name in a label value of the blob service and the containers"

// StorageAccount is the Schema for the storageaccounts API.
type StorageAccount struct {
	metav1.TypeMeta `json:",inline"`

	// Metadata is standard object metadata.
	// +optional
	metav1.ObjectMeta `json:"metadata,omitzero"`

	// Spec defines the desired state of StorageAccount.
	// +required
	Spec StorageAccountSpec `json:"spec"`

	// Status defines the observed state of StorageAccount.
	// +optional
	Status StorageAccountStatus `json:"status,omitzero"`
}

// +kubebuilder:object:root=true

// StorageAccountList contains a list of StorageAccount.
type StorageAccountList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitzero"`
	Items           []StorageAccount `json:"items"`
}

func init() {
	SchemeBuilder.Register(func(s *runtime.Scheme) error {
		s.AddKnownTypes(SchemeGroupVersion, &StorageAccount{}, &StorageAccountList{})
		return nil
	})
}
