package database

import (
	"fmt"
	"slices"
	"strings"
)

// FindPrincipalBindingConflict reports a principal name that would bind one
// PostgreSQL role to two Entra objects. PostgreSQL roles are global on a server,
// so the access Job of each Database would rebind the shared role to its own
// object, and the grants of the other Databases would follow the role.
//
// own holds the principals of the Database being reconciled. others holds the
// principals of the other Databases on the same server, by Database name.
// Conflicts among the other Databases alone are not reported here: their own
// reconciles report them. It returns "" when there is no conflict.
func FindPrincipalBindingConflict(own []AccessPrincipal, others map[string][]AccessPrincipal) string {
	bound := make(map[string]AccessPrincipal, len(own))
	for _, principal := range own {
		first, ok := bound[principal.Name]
		if !ok {
			bound[principal.Name] = principal
			continue
		}
		if !sameEntraObject(first, principal) {
			return fmt.Sprintf("principal name %q is used for two Entra objects (%s and %s) in this Database",
				principal.Name, first.PrincipalID, principal.PrincipalID)
		}
	}

	names := make([]string, 0, len(others))
	for name := range others {
		names = append(names, name)
	}
	slices.Sort(names)

	for _, databaseName := range names {
		for _, principal := range others[databaseName] {
			mine, ok := bound[principal.Name]
			if ok && !sameEntraObject(mine, principal) {
				return fmt.Sprintf("principal name %q is bound to Entra object %s here, but to %s in Database %q on the same server",
					principal.Name, mine.PrincipalID, principal.PrincipalID, databaseName)
			}
		}
	}
	return ""
}

func sameEntraObject(a, b AccessPrincipal) bool {
	return a.PrincipalType == b.PrincipalType && strings.EqualFold(a.PrincipalID, b.PrincipalID)
}
