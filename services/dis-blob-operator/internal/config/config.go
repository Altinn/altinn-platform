package config

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/Altinn/altinn-platform/services/dis-common/platformtags"

	blobv1alpha1 "github.com/Altinn/altinn-platform/services/dis-blob-operator/api/v1alpha1"
)

const (
	envSubscriptionID          = "DISBLOB_AZURE_SUBSCRIPTION_ID"
	envTenantID                = "DISBLOB_AZURE_TENANT_ID"
	envResourceGroup           = "DISBLOB_RESOURCE_GROUP"
	envLocation                = "DISBLOB_LOCATION"
	envEnvironment             = "DISBLOB_ENV"
	envAKSSubnetIDs            = "DISBLOB_AKS_SUBNET_IDS"
	envBaseTags                = "DISBLOB_BASE_TAGS"
	envVPNExitNodeSubnetID     = "DISBLOB_VPN_EXIT_NODE_SUBNET_ID"
	envDefaultRedundancy       = "DISBLOB_DEFAULT_REDUNDANCY"
	envMaxAccountsPerNamespace = "DISBLOB_MAX_ACCOUNTS_PER_NAMESPACE"

	// DefaultRedundancy is the redundancy when DISBLOB_DEFAULT_REDUNDANCY is
	// empty. ZRS keeps the data when one availability zone fails.
	DefaultRedundancy = blobv1alpha1.RedundancyZRS
	// DefaultMaxAccountsPerNamespace is the limit when
	// DISBLOB_MAX_ACCOUNTS_PER_NAMESPACE is empty.
	DefaultMaxAccountsPerNamespace = 10
	// MaxBaseTags is the largest number of platform tags. It includes the
	// keys that platformtags.ForNamespace can add. Azure permits 50 tags on a
	// resource, and the CRD permits 30 team tags.
	MaxBaseTags = 20
)

var (
	uuidPattern   = regexp.MustCompile(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)
	subnetPattern = regexp.MustCompile(`(?i)^/subscriptions/[^/]+/resourceGroups/[^/]+/providers/Microsoft\.Network/virtualNetworks/[^/]+/subnets/[^/]+$`)
	// Azure permits 1 to 90 letters, digits, '-', '_', '.', '(' and ')' in a
	// resource group name. The name does not end with '.'.
	resourceGroupPattern = regexp.MustCompile(`^[-\w.()]{0,89}[-\w()]$`)
	locationPattern      = regexp.MustCompile(`^[a-z0-9]+$`)
	// The environment is part of the storage account name. One environment
	// must always give the same name, so only one form is valid.
	environmentPattern = regexp.MustCompile(`^[a-z0-9]+$`)
	// platformtags.ForNamespace can add these keys to the base tags.
	addedTagKeys = []string{"repository", "finops_product", "product"}
)

// OperatorConfig is the configuration of the blob operator.
type OperatorConfig struct {
	SubscriptionID string
	TenantID       string
	ResourceGroup  string
	Location       string
	Environment    string

	// AKSSubnetIDs are the cluster subnets that the storage account firewall
	// permits.
	AKSSubnetIDs []string
	// VPNExitNodeSubnetID is the subnet of the VPN exit node that the
	// firewall permits. It is empty when there is no VPN exit node.
	VPNExitNodeSubnetID string

	// DefaultRedundancy is the redundancy when spec.redundancy is empty.
	DefaultRedundancy blobv1alpha1.Redundancy
	// MaxAccountsPerNamespace is the StorageAccount quota per product
	// namespace.
	MaxAccountsPerNamespace int

	// BaseTags are the platform tags. The map is nil when there are none.
	BaseTags map[string]string
}

// Load reads the DISBLOB_* environment variables with getenv and validates
// them. main gives os.Getenv. The error names every variable that is missing
// or not valid.
func Load(getenv func(string) string) (*OperatorConfig, error) {
	value := func(key string) string { return strings.TrimSpace(getenv(key)) }

	cfg := &OperatorConfig{
		SubscriptionID:          value(envSubscriptionID),
		TenantID:                value(envTenantID),
		ResourceGroup:           value(envResourceGroup),
		Location:                value(envLocation),
		Environment:             value(envEnvironment),
		VPNExitNodeSubnetID:     value(envVPNExitNodeSubnetID),
		DefaultRedundancy:       DefaultRedundancy,
		MaxAccountsPerNamespace: DefaultMaxAccountsPerNamespace,
	}
	rawSubnetIDs := value(envAKSSubnetIDs)
	rawBaseTags := value(envBaseTags)

	var missing []string
	for _, required := range [][2]string{
		{envSubscriptionID, cfg.SubscriptionID},
		{envTenantID, cfg.TenantID},
		{envResourceGroup, cfg.ResourceGroup},
		{envLocation, cfg.Location},
		{envEnvironment, cfg.Environment},
		{envAKSSubnetIDs, rawSubnetIDs},
		{envBaseTags, rawBaseTags},
	} {
		if required[1] == "" {
			missing = append(missing, required[0])
		}
	}

	var errs []error
	if len(missing) > 0 {
		errs = append(errs, fmt.Errorf("missing required configuration: %s", strings.Join(missing, ", ")))
	}
	invalid := func(key, format string, args ...any) {
		errs = append(errs, fmt.Errorf("invalid %s: %s", key, fmt.Sprintf(format, args...)))
	}

	if cfg.SubscriptionID != "" && !uuidPattern.MatchString(cfg.SubscriptionID) {
		invalid(envSubscriptionID, "must be a UUID")
	}
	if cfg.TenantID != "" && !uuidPattern.MatchString(cfg.TenantID) {
		invalid(envTenantID, "must be a UUID")
	}
	if cfg.ResourceGroup != "" && !resourceGroupPattern.MatchString(cfg.ResourceGroup) {
		invalid(envResourceGroup, "%q is not a valid resource group name", cfg.ResourceGroup)
	}
	if cfg.Location != "" && !locationPattern.MatchString(cfg.Location) {
		invalid(envLocation, "%q must be an Azure region name such as norwayeast", cfg.Location)
	}
	if cfg.Environment != "" && !environmentPattern.MatchString(cfg.Environment) {
		invalid(envEnvironment, "%q must have only lowercase letters and digits", cfg.Environment)
	}

	if rawSubnetIDs != "" {
		for id := range strings.SplitSeq(rawSubnetIDs, ",") {
			id = strings.TrimSpace(id)
			if !subnetPattern.MatchString(id) {
				invalid(envAKSSubnetIDs, "%q is not the resource ID of a subnet", id)
				continue
			}
			cfg.AKSSubnetIDs = append(cfg.AKSSubnetIDs, id)
		}
	}
	if cfg.VPNExitNodeSubnetID != "" && !subnetPattern.MatchString(cfg.VPNExitNodeSubnetID) {
		invalid(envVPNExitNodeSubnetID, "%q is not the resource ID of a subnet", cfg.VPNExitNodeSubnetID)
	}

	if raw := value(envDefaultRedundancy); raw != "" {
		switch redundancy := blobv1alpha1.Redundancy(raw); redundancy {
		case blobv1alpha1.RedundancyLRS, blobv1alpha1.RedundancyZRS,
			blobv1alpha1.RedundancyGRS, blobv1alpha1.RedundancyGZRS:
			cfg.DefaultRedundancy = redundancy
		default:
			invalid(envDefaultRedundancy, "%q must be LRS, ZRS, GRS or GZRS", raw)
		}
	}

	if raw := value(envMaxAccountsPerNamespace); raw != "" {
		limit, err := strconv.Atoi(raw)
		if err != nil || limit < 1 {
			invalid(envMaxAccountsPerNamespace, "%q must be a positive integer", raw)
		} else {
			cfg.MaxAccountsPerNamespace = limit
		}
	}

	if rawBaseTags != "" {
		tags, err := platformtags.ParseBase(rawBaseTags)
		count := len(tags)
		for _, key := range addedTagKeys {
			if _, ok := tags[key]; !ok {
				count++
			}
		}
		switch {
		case err != nil:
			invalid(envBaseTags, "%v", err)
		case count > MaxBaseTags:
			invalid(envBaseTags, "%d tags (the keys %s included), but the limit is %d",
				count, strings.Join(addedTagKeys, ", "), MaxBaseTags)
		default:
			cfg.BaseTags = tags
		}
	}

	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return cfg, nil
}
