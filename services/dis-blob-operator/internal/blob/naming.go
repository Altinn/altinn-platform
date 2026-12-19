package blob

import (
	"crypto/sha256"
	"encoding/base32"
	"strings"
)

const (
	// AzureNameMaxLength is the largest length of a storage account name.
	AzureNameMaxLength = 24
	// azureNameHashLength is the length of the hash at the end of the name.
	// Ten base32 characters hold 50 bits of the hash.
	azureNameHashLength = 10
)

var lowerBase32 = base32.NewEncoding("abcdefghijklmnopqrstuvwxyz234567").WithPadding(base32.NoPadding)

// ResourceGroupID returns the ARM ID of a resource group.
func ResourceGroupID(subscriptionID, resourceGroup string) string {
	return "/subscriptions/" + subscriptionID + "/resourceGroups/" + resourceGroup
}

// AzureStorageAccountName returns the Azure name of a StorageAccount.
// resourceGroupID is the ARM ID of the resource group of the storage account.
//
// The name starts with the namespace, the name and the environment, without
// the characters that Azure does not permit. It ends with a hash of these
// three values and of resourceGroupID. So two clusters with the same
// environment and different resource groups give different names. Azure
// ignores the case of a resource group ID, so the hash also ignores it. The
// same values always give the same name.
//
// The name has 10 to 24 lowercase letters and digits. It has at least 13
// when the namespace, the name and the environment each have a letter or a
// digit. Valid Kubernetes names and a valid DISBLOB_ENV always have one.
func AzureStorageAccountName(namespace, name, environment, resourceGroupID string) string {
	// A Kubernetes name and the environment have no '/'. So the first three
	// '/' separate the values, and two different combinations of the values
	// give two different hash inputs.
	sum := sha256.Sum256([]byte(namespace + "/" + name + "/" + environment + "/" + strings.ToLower(resourceGroupID)))
	hash := lowerBase32.EncodeToString(sum[:])[:azureNameHashLength]

	prefix := lowerAlphanumeric(namespace + name + environment)
	prefix = prefix[:min(len(prefix), AzureNameMaxLength-azureNameHashLength)]

	return prefix + hash
}

// lowerAlphanumeric changes s to lowercase and removes all characters that
// are not the letters a to z or the digits 0 to 9.
func lowerAlphanumeric(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}
