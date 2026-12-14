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

// AzureStorageAccountName returns the Azure name of a StorageAccount. The
// name has 11 to 24 lowercase letters and digits. It starts with the
// namespace, the name and the environment, without the characters that Azure
// does not permit, and it ends with a hash of the three values. The same
// values always give the same name.
func AzureStorageAccountName(namespace, name, environment string) string {
	// A Kubernetes name has no '/', so the hash input is different for two
	// different combinations of namespace and name.
	sum := sha256.Sum256([]byte(namespace + "/" + name + "/" + environment))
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
