package blob

import (
	"maps"
	"testing"

	"github.com/Altinn/altinn-platform/services/dis-common/platformtags"
	"github.com/google/go-cmp/cmp"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	blobv1alpha1 "github.com/Altinn/altinn-platform/services/dis-blob-operator/api/v1alpha1"
)

func TestTags(t *testing.T) {
	t.Parallel()

	base := map[string]string{"env": "at22", "finops_environment": "at22"}
	platform := map[string]string{
		"env":                "at22",
		"finops_environment": "at22",
		"finops_product":     "team-a",
		"product":            "team-a",
		"repository":         platformtags.RepositoryURL,
	}
	with := func(extra map[string]string) map[string]string {
		tags := maps.Clone(platform)
		maps.Copy(tags, extra)
		return tags
	}

	tests := map[string]struct {
		base, teamTags map[string]string
		want           map[string]string
		wantDropped    []string
	}{
		"no team tags": {
			base: base,
			want: platform,
		},
		"team tags with new keys": {
			base:     base,
			teamTags: map[string]string{"team": "a", "cost-center": "42"},
			want:     with(map[string]string{"team": "a", "cost-center": "42"}),
		},
		"team tag with a platform key, same case": {
			base:        base,
			teamTags:    map[string]string{"env": "prod", "team": "a"},
			want:        with(map[string]string{"team": "a"}),
			wantDropped: []string{"env"},
		},
		"team tags with a platform key, other case": {
			base:        base,
			teamTags:    map[string]string{"ENV": "prod", "Product": "other", "team": "a"},
			want:        with(map[string]string{"team": "a"}),
			wantDropped: []string{"ENV", "Product"},
		},
		"team tag with a platform key, Unicode case folding": {
			base:        base,
			teamTags:    map[string]string{"repo\u017fitory": "other", "team": "a"},
			want:        with(map[string]string{"team": "a"}),
			wantDropped: []string{"repo\u017fitory"},
		},
		"no base tags": {
			teamTags: map[string]string{"team": "a"},
			want:     map[string]string{"team": "a"},
		},
		"no tags": {},
		"two base tag keys equal when case is ignored": {
			base: map[string]string{"env": "at22", "OWNER": "b", "Owner": "a"},
			want: map[string]string{
				"env":            "at22",
				"Owner":          "a",
				"finops_product": "team-a",
				"product":        "team-a",
				"repository":     platformtags.RepositoryURL,
			},
		},
		"base tag key equal to an added key when case is ignored": {
			base: map[string]string{"env": "at22", "Product": "dis-core"},
			want: map[string]string{
				"env":            "at22",
				"finops_product": "team-a",
				"product":        "team-a",
				"repository":     platformtags.RepositoryURL,
			},
		},
	}

	for desc, tt := range tests {
		t.Run(desc, func(t *testing.T) {
			t.Parallel()

			account := &blobv1alpha1.StorageAccount{
				ObjectMeta: metav1.ObjectMeta{Name: "app-one", Namespace: "product-team-a"},
				Spec:       blobv1alpha1.StorageAccountSpec{Tags: tt.teamTags},
			}
			got, dropped := Tags(account, tt.base)
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("tags (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(tt.wantDropped, dropped); diff != "" {
				t.Errorf("dropped keys (-want +got):\n%s", diff)
			}
		})
	}
}
