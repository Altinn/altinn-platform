package database

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
)

// ensureAADPrincipal creates the Entra principal when its role is missing. When
// the role exists but is bound to another Entra object id or principal type, it
// rebinds the role in place, so that its grants, memberships and ownerships stay.
// When the binding is already correct this costs one query.
func ensureAADPrincipal(ctx context.Context, conn pgxConn, name, principalID, principalType string) error {
	if principalID == "" {
		return fmt.Errorf("principal id is required for Entra user provisioning")
	}

	var currentID, currentType *string
	err := conn.QueryRow(ctx, aadPrincipalSQL(), name).Scan(&currentID, &currentType)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		if _, err := conn.Exec(ctx, createAADPrincipalSQL(), name, principalID, principalType); err != nil {
			return fmt.Errorf("create Entra principal: %w", err)
		}
		return nil
	case err != nil:
		return fmt.Errorf("look up Entra principal %s: %w", name, err)
	case currentID == nil:
		return fmt.Errorf("role %s exists but is not an Entra principal", name)
	}

	if strings.EqualFold(*currentID, principalID) && currentType != nil && strings.EqualFold(*currentType, principalType) {
		return nil
	}
	if _, err := conn.Exec(ctx, updateAADPrincipalSQL(), name, principalID, principalType); err != nil {
		return fmt.Errorf("update Entra principal %s: %w", name, err)
	}
	return nil
}

func createAADPrincipalSQL() string {
	return "SELECT * FROM pgaadauth_create_principal_with_oid($1, $2, $3, false, false)"
}

func updateAADPrincipalSQL() string {
	return "SELECT * FROM pgaadauth_update_principal_with_oid($1, $2, $3, false, false)"
}

// aadPrincipalSQL returns no row when the role is missing, and NULL columns
// when the role exists but is not an Entra principal.
func aadPrincipalSQL() string {
	return `SELECT principal.objectid::text, principal.principaltype::text
FROM pg_roles role
LEFT JOIN pgaadauth_list_principals(false) principal ON principal.rolname = role.rolname
WHERE role.rolname = $1`
}
