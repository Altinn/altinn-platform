package config

import (
	"fmt"
	"strings"
)

type OperatorConfig struct {
	// ResourceGroup is the Azure resource group that owns the VNet and
	// the Private DNS zones
	ResourceGroup    string
	DBVNetName       string
	AKSVNetName      string
	AKSResourceGroup string
	SubscriptionId   string
	TenantId         string

	// ClusterId is the deterministic, human-readable identifier of the cluster
	// this operator runs in (e.g. "admin-test", "admin-prod"). It is appended
	// to new Azure PostgreSQL Flexible Server names ("<db.Name>-<ClusterId>")
	// to keep them globally unique across clusters, and is the same value
	// out-of-cluster consumers (service-owner Terraform) use to derive the
	// server name without needing to read DatabaseServer.status.
	ClusterId string

	// UserProvisionImage is the image used for user provisioning Jobs.
	UserProvisionImage string

	// Location is the Azure region of the DBs VNet.
	// main.go reads it from Azure at startup and sets it after construction.
	// The operator creates every FlexibleServer in this region.
	// Azure requires a VNet-integrated server to be in the region of its VNet.
	Location string

	// UseAzFakes toggles Azure fake servers (used for kind/local).
	UseAzFakes bool

	// BaseTags are the platform-owned Azure tags (the RFC 0007 finops base
	// tag set) applied to every Azure resource this operator creates. It is
	// optional and set after construction: empty disables platform tagging.
	BaseTags map[string]string

	// BackupPolicyID is the ARM ID of the Azure Backup policy for the long-term
	// backup of prod servers. It is optional and set after construction: empty
	// turns the long-term backup off.
	BackupPolicyID string

	// BackupVaultID is the ARM ID of the Backup vault that has BackupPolicyID.
	// main.go derives it from BackupPolicyID.
	BackupVaultID string
}

// NewOperatorConfig builds and validates the OperatorConfig from already-parsed
// flag values. It does NOT read environment variables itself.
func NewOperatorConfig(resourceGroup, dbVnetName, aksVnetName, subscriptionId, tenantId, aksRG, userProvisionImage, clusterId string, useAzFakes bool) (*OperatorConfig, error) {
	var missing []string

	subscriptionId = strings.TrimSpace(subscriptionId)
	resourceGroup = strings.TrimSpace(resourceGroup)
	dbVnetName = strings.TrimSpace(dbVnetName)
	aksVnetName = strings.TrimSpace(aksVnetName)
	aksRG = strings.TrimSpace(aksRG)
	userProvisionImage = strings.TrimSpace(userProvisionImage)
	clusterId = strings.TrimSpace(clusterId)

	tenantId = strings.TrimSpace(tenantId)

	if subscriptionId == "" {
		missing = append(missing, "subscription-id")
	}
	if resourceGroup == "" {
		missing = append(missing, "resource-group")
	}
	if dbVnetName == "" {
		missing = append(missing, "db-vnet-name")
	}
	if aksVnetName == "" {
		missing = append(missing, "aks-vnet-name")
	}
	if tenantId == "" {
		missing = append(missing, "tenant-id")
	}
	if aksRG == "" {
		missing = append(missing, "aks-resource-group")
	}
	if userProvisionImage == "" {
		missing = append(missing, "user-provision-image")
	}
	if clusterId == "" {
		missing = append(missing, "cluster-id")
	}

	if len(missing) > 0 {
		return nil, fmt.Errorf("missing required configuration: %s", strings.Join(missing, ", "))
	}
	return &OperatorConfig{
		SubscriptionId:     subscriptionId,
		ResourceGroup:      resourceGroup,
		DBVNetName:         dbVnetName,
		AKSVNetName:        aksVnetName,
		AKSResourceGroup:   aksRG,
		TenantId:           tenantId,
		ClusterId:          clusterId,
		UserProvisionImage: userProvisionImage,
		UseAzFakes:         useAzFakes,
	}, nil
}
