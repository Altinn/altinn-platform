package blob

import (
	"fmt"
	"slices"
	"strings"

	storagev1 "github.com/Azure/azure-service-operator/v2/api/storage/v20250601"
	"github.com/Azure/azure-service-operator/v2/pkg/common/annotations"
	"github.com/Azure/azure-service-operator/v2/pkg/genruntime"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"

	blobv1alpha1 "github.com/Altinn/altinn-platform/services/dis-blob-operator/api/v1alpha1"
	"github.com/Altinn/altinn-platform/services/dis-blob-operator/internal/config"
)

const (
	// ManagedByLabel marks the objects that this operator manages.
	ManagedByLabel = "blob.dis.altinn.cloud/managed-by"
	// ManagedByValue is the value of ManagedByLabel.
	ManagedByValue = "dis-blob-operator"

	// SoftDeleteDays is the number of days that Azure keeps a deleted blob or
	// a deleted container.
	SoftDeleteDays = 30

	// bypassNone gives no firewall exception to trusted Azure services.
	bypassNone = "None"
)

var skuNames = map[blobv1alpha1.Redundancy]storagev1.SkuName{
	blobv1alpha1.RedundancyLRS:  storagev1.SkuName_Standard_LRS,
	blobv1alpha1.RedundancyZRS:  storagev1.SkuName_Standard_ZRS,
	blobv1alpha1.RedundancyGRS:  storagev1.SkuName_Standard_GRS,
	blobv1alpha1.RedundancyGZRS: storagev1.SkuName_Standard_GZRS,
}

// BuildStorageAccount returns the ASO StorageAccount of account, with the
// platform settings of RFC 0024. The ASO object has the name and the
// namespace of account.
//
// redundancy is the redundancy to use. The caller decides it, because the
// default in cfg applies only to a new storage account. tags are the final
// tags from Tags.
//
// The ASO object has no operatorSpec, so ASO writes no account key or
// endpoint to a Secret or a ConfigMap.
func BuildStorageAccount(
	account *blobv1alpha1.StorageAccount,
	cfg *config.OperatorConfig,
	redundancy blobv1alpha1.Redundancy,
	tags map[string]string,
) (*storagev1.StorageAccount, error) {
	sku, ok := skuNames[redundancy]
	if !ok {
		return nil, fmt.Errorf("redundancy %q is not LRS, ZRS, GRS or GZRS", redundancy)
	}
	resourceGroupID := ResourceGroupID(cfg.SubscriptionID, cfg.ResourceGroup)

	aso := &storagev1.StorageAccount{
		ObjectMeta: objectMeta(account),
		Spec: storagev1.StorageAccount_Spec{
			AzureName: AzureStorageAccountName(account.Namespace, account.Name, cfg.Environment, resourceGroupID),
			Owner:     &genruntime.KnownResourceReference{ARMID: resourceGroupID},
			Location:  ptr.To(cfg.Location),
			Kind:      ptr.To(storagev1.Kind_StorageV2),
			Sku:       &storagev1.Sku{Name: ptr.To(sku)},

			AllowSharedKeyAccess:     ptr.To(false),
			AllowBlobPublicAccess:    ptr.To(false),
			SupportsHttpsTrafficOnly: ptr.To(true),
			MinimumTlsVersion:        ptr.To(storagev1.MinimumTlsVersion_TLS1_2),
			// The Azure Portal uses Microsoft Entra authorization by default,
			// not an account key.
			DefaultToOAuthAuthentication: ptr.To(true),
			// Object replication to or from a storage account in another
			// Entra tenant is not possible. Azure uses false for a new
			// storage account. The platform sets the value, so that it does
			// not depend on the Azure default.
			AllowCrossTenantReplication: ptr.To(false),

			// A virtual network rule uses the public endpoint.
			PublicNetworkAccess: ptr.To(storagev1.PublicNetworkAccess_Enabled),
			NetworkAcls: &storagev1.NetworkRuleSet{
				DefaultAction:       ptr.To(storagev1.NetworkRuleSet_DefaultAction_Deny),
				Bypass:              ptr.To(bypassNone),
				VirtualNetworkRules: virtualNetworkRules(cfg),
			},

			Tags: tags,
		},
	}

	aso.Annotations = reconcilePolicy(account.Spec.DeletionPolicy)
	return aso, nil
}

// BuildBlobService returns the ASO StorageAccountsBlobService of account. It
// sets blob versions and soft delete for blobs and containers. Its owner
// is the ASO StorageAccount from BuildStorageAccount, and it has the same
// name. Azure always names the blob service "default".
//
// The ASO object always has the reconcile policy detach-on-delete, because
// ASO cannot delete a blob service in Azure. Azure deletes the blob service
// with the storage account.
func BuildBlobService(account *blobv1alpha1.StorageAccount) *storagev1.StorageAccountsBlobService {
	softDelete := func() *storagev1.DeleteRetentionPolicy {
		return &storagev1.DeleteRetentionPolicy{Enabled: ptr.To(true), Days: ptr.To(SoftDeleteDays)}
	}

	service := &storagev1.StorageAccountsBlobService{
		ObjectMeta: objectMeta(account),
		Spec: storagev1.StorageAccountsBlobService_Spec{
			Owner:                          &genruntime.KnownResourceReference{Name: account.Name},
			IsVersioningEnabled:            ptr.To(true),
			DeleteRetentionPolicy:          softDelete(),
			ContainerDeleteRetentionPolicy: softDelete(),
		},
	}
	service.Annotations = map[string]string{
		annotations.ReconcilePolicy: string(annotations.ReconcilePolicyDetachOnDelete),
	}
	return service
}

// objectMeta returns the metadata of an ASO object of obj, a StorageAccount
// or a BlobContainer. The name of obj is unique for its kind in the
// namespace. A StorageAccount and a BlobContainer can have the same name,
// but the builders that call objectMeta give them ASO objects of different
// kinds, one object of each kind per DIS object. So these ASO objects never
// have the same kind and name.
//
// ASO puts the name of the owner in a label value of each object that it
// owns, and cuts it at 63 characters. A cut name can end with "-" or ".",
// and then the label value is not valid. The StorageAccount and the
// BlobContainer CRDs limit metadata.name to 63 characters, so that an ASO
// object with this name can own other ASO objects.
func objectMeta(obj metav1.Object) metav1.ObjectMeta {
	return metav1.ObjectMeta{
		Name:      obj.GetName(),
		Namespace: obj.GetNamespace(),
		Labels:    map[string]string{ManagedByLabel: ManagedByValue},
	}
}

// reconcilePolicy returns the ASO reconcile policy annotation for the
// deletion policy of a DIS object. Delete gives manage, so ASO deletes the
// Azure resource. Retain and an empty policy give detach-on-delete, so the
// Azure resource stays. The annotation is always set, because ASO uses the
// policy of the namespace or its own default when the object has none.
func reconcilePolicy(policy blobv1alpha1.DeletionPolicy) map[string]string {
	value := annotations.ReconcilePolicyDetachOnDelete
	if policy == blobv1alpha1.DeletionPolicyDelete {
		value = annotations.ReconcilePolicyManage
	}
	return map[string]string{annotations.ReconcilePolicy: string(value)}
}

// virtualNetworkRules returns one firewall rule for each AKS subnet and one
// for the VPN exit node subnet when cfg has it. Azure ignores the case of a
// subnet ID, so there is one rule for IDs that are equal when case is
// ignored.
func virtualNetworkRules(cfg *config.OperatorConfig) []storagev1.VirtualNetworkRule {
	subnetIDs := slices.Clone(cfg.AKSSubnetIDs)
	if cfg.VPNExitNodeSubnetID != "" {
		subnetIDs = append(subnetIDs, cfg.VPNExitNodeSubnetID)
	}

	rules := make([]storagev1.VirtualNetworkRule, 0, len(subnetIDs))
	seen := map[string]bool{}
	for _, id := range subnetIDs {
		if seen[strings.ToLower(id)] {
			continue
		}
		seen[strings.ToLower(id)] = true
		rules = append(rules, storagev1.VirtualNetworkRule{
			Action:    ptr.To(storagev1.VirtualNetworkRule_Action_Allow),
			Reference: &genruntime.ResourceReference{ARMID: id},
		})
	}
	return rules
}
