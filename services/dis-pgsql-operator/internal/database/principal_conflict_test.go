package database

import (
	"strings"
	"testing"
)

func TestFindPrincipalBindingConflict(t *testing.T) {
	const (
		idA     = "11111111-1111-1111-1111-111111111111"
		idB     = "22222222-2222-2222-2222-222222222222"
		otherDB = "other"
	)
	group := func(name, id string) AccessPrincipal {
		return AccessPrincipal{Role: AccessRoleReader, Name: name, PrincipalID: id, PrincipalType: PrincipalTypeGroup}
	}
	service := func(name, id string) AccessPrincipal {
		return AccessPrincipal{Role: AccessRoleWriter, Name: name, PrincipalID: id, PrincipalType: PrincipalTypeService}
	}

	cases := []struct {
		name   string
		own    []AccessPrincipal
		others map[string][]AccessPrincipal
		want   string
	}{
		{
			name: "no other Databases",
			own:  []AccessPrincipal{group("team", idA)},
		},
		{
			name:   "same name and object in another Database",
			own:    []AccessPrincipal{group("team", idA)},
			others: map[string][]AccessPrincipal{otherDB: {group("team", strings.ToUpper(idA))}},
		},
		{
			name:   "other names in another Database",
			own:    []AccessPrincipal{group("team", idA)},
			others: map[string][]AccessPrincipal{otherDB: {group("other-team", idB)}},
		},
		{
			name:   "same name bound to another object in another Database",
			own:    []AccessPrincipal{group("team", idA)},
			others: map[string][]AccessPrincipal{otherDB: {group("team", idB)}},
			want:   `in Database "other"`,
		},
		{
			name:   "same name and id but another principal type",
			own:    []AccessPrincipal{group("team", idA)},
			others: map[string][]AccessPrincipal{otherDB: {service("team", idA)}},
			want:   `in Database "other"`,
		},
		{
			name: "same name for two objects in this Database",
			own:  []AccessPrincipal{group("team", idA), group("team", idB)},
			want: "in this Database",
		},
		{
			name: "conflict among other Databases only is not reported",
			own:  []AccessPrincipal{group("mine", idA)},
			others: map[string][]AccessPrincipal{
				"one": {group("team", idA)},
				"two": {group("team", idB)},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := FindPrincipalBindingConflict(tc.own, tc.others)
			if tc.want == "" {
				if got != "" {
					t.Fatalf("unexpected conflict: %s", got)
				}
				return
			}
			if !strings.Contains(got, tc.want) {
				t.Fatalf("conflict = %q, want it to contain %q", got, tc.want)
			}
		})
	}
}
