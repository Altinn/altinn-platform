package blob

import (
	"fmt"
	"slices"
	"strings"

	blobv1alpha1 "github.com/Altinn/altinn-platform/services/dis-blob-operator/api/v1alpha1"
)

// maxNamesInMessage is the highest number of BlobContainer names in the
// message of DeleteWaitsMessage. A name has at most 63 characters, so the
// message stays short.
const maxNamesInMessage = 5

// ContainersOfAccount returns the names of the BlobContainers in containers
// that refer to account, in alphabetical order. containers are BlobContainers
// in the namespace of account. A BlobContainer with a deletion timestamp
// counts too, because it still exists.
func ContainersOfAccount(account *blobv1alpha1.StorageAccount, containers []blobv1alpha1.BlobContainer) []string {
	var names []string
	for i := range containers {
		if containers[i].Spec.Account.Name == account.Name {
			names = append(names, containers[i].Name)
		}
	}
	slices.Sort(names)

	return names
}

// DeleteWaitsMessage returns the condition message of a deleted
// StorageAccount that waits for the BlobContainers names. It gives the first
// names and the number of the others. The same names always give the same
// message, so a reconcile with no change writes no status.
func DeleteWaitsMessage(names []string) string {
	others := ""
	if count := len(names) - maxNamesInMessage; count > 0 {
		names, others = names[:maxNamesInMessage], fmt.Sprintf(" and %d more", count)
	}

	return "the delete waits until these BlobContainer objects are gone: " + strings.Join(names, ", ") + others
}
