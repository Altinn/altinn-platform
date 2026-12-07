package database

import (
	"context"
	"regexp"
	"strings"
	"testing"

	pgxmock "github.com/pashagolub/pgxmock/v4"
)

const (
	aadRole  = "app-user"
	aadOldID = "11111111-1111-1111-1111-111111111111"
	aadNewID = "22222222-2222-2222-2222-222222222222"
)

func TestEnsureAADPrincipal(t *testing.T) {
	cases := []struct {
		name        string
		missing     bool
		currentID   *string
		currentType *string
		wantExec    string
		wantErr     string
	}{
		{
			name:     "missing role is created",
			missing:  true,
			wantExec: createAADPrincipalSQL(),
		},
		{
			name:        "same object id is a no-op",
			currentID:   ptr(strings.ToUpper(aadNewID)),
			currentType: ptr("service"),
		},
		{
			name:        "changed object id updates the principal",
			currentID:   ptr(aadOldID),
			currentType: ptr("service"),
			wantExec:    updateAADPrincipalSQL(),
		},
		{
			name:        "changed principal type updates the principal",
			currentID:   ptr(aadNewID),
			currentType: ptr("group"),
			wantExec:    updateAADPrincipalSQL(),
		},
		{
			name:    "plain role is refused",
			wantErr: "is not an Entra principal",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mock, err := pgxmock.NewConn()
			if err != nil {
				t.Fatalf("new mock: %v", err)
			}
			defer func() {
				_ = mock.Close(context.Background())
			}()

			rows := pgxmock.NewRows([]string{"objectid", "principaltype"})
			if !tc.missing {
				rows.AddRow(tc.currentID, tc.currentType)
			}
			mock.ExpectQuery(regexp.QuoteMeta(aadPrincipalSQL())).WithArgs(aadRole).WillReturnRows(rows)
			if tc.wantExec != "" {
				mock.ExpectExec(regexp.QuoteMeta(tc.wantExec)).
					WithArgs(aadRole, aadNewID, "service").
					WillReturnResult(pgxmock.NewResult("SELECT", 1))
			}

			err = ensurePrincipal(context.Background(), mock, aadRole, aadNewID, "service", true)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("ensurePrincipal error = %v, want %q", err, tc.wantErr)
				}
			} else if err != nil {
				t.Fatalf("ensurePrincipal: %v", err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatalf("expectations: %v", err)
			}
		})
	}
}

func ptr(s string) *string { return &s }
