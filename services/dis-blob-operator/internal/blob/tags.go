package blob

import (
	"maps"
	"slices"
	"strings"
	"unicode"

	"github.com/Altinn/altinn-platform/services/dis-common/platformtags"

	blobv1alpha1 "github.com/Altinn/altinn-platform/services/dis-blob-operator/api/v1alpha1"
)

// Tags returns the Azure tags of a storage account: the platform tags for its
// namespace from baseTags, and the team tags in spec.tags. Azure ignores the
// case of a tag key. So the result has no two keys that are equal when case
// is ignored, and a platform tag wins over a team tag with such a key.
//
// dropped contains the team tag keys that are not in the result, in sorted
// order. It is empty when all team tags are in the result.
func Tags(account *blobv1alpha1.StorageAccount, baseTags map[string]string) (tags map[string]string, dropped []string) {
	tags = map[string]string{}
	usedKeys := map[string]bool{}
	addTags(tags, usedKeys, platformtags.ForNamespace(baseTags, account.Namespace))
	dropped = addTags(tags, usedKeys, account.Spec.Tags)
	slices.Sort(dropped)

	if len(tags) == 0 {
		return nil, dropped
	}
	return tags, dropped
}

// addTags copies the entries of from to tags. usedKeys has the foldKey of
// each key in tags. addTags does not copy an entry when the foldKey of its key
// is in usedKeys, and it returns the keys of these entries. It reads from in
// reverse byte order of the keys. So when two keys in from are equal when case
// is ignored, the larger key in byte order wins. A lowercase key is larger
// than the same key with uppercase letters. So a key that
// platformtags.ForNamespace adds, such as "product", wins over "Product" in
// the base tags.
func addTags(tags map[string]string, usedKeys map[string]bool, from map[string]string) (skipped []string) {
	for _, key := range slices.Backward(slices.Sorted(maps.Keys(from))) {
		folded := foldKey(key)
		if usedKeys[folded] {
			skipped = append(skipped, key)
			continue
		}
		usedKeys[folded] = true
		tags[key] = from[key]
	}
	return skipped
}

// foldKey returns the same string for two keys that are equal when case is
// ignored, as strings.EqualFold compares them. It changes each character to
// the smallest character that Unicode simple case folding makes equal to it.
// For example, "s", "S" and the long s "ſ" all become "S". strings.ToLower
// does not do this, because it does not change "ſ".
func foldKey(key string) string {
	return strings.Map(func(r rune) rune {
		smallest := r
		for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
			smallest = min(smallest, f)
		}
		return smallest
	}, key)
}
