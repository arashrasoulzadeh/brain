package database_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"brain/internal/database"
	"brain/internal/project"
)

func TestServerCredentialCancellationBeforeStorage(t *testing.T) {
	// A nil store makes any accidental attempt to enter the transaction
	// visible as ErrUnavailable instead of the required cancellation error.
	var store *database.Store
	ctx := project.WithCaller(context.Background(), "alpha", database.ServerCredentialPrincipal)
	id := strings.Repeat("a", 32)
	token := id + "." + strings.Repeat("b", 64)
	binding := database.ServerCredentialBinding{ProjectID: "alpha", ID: id, Generation: 1}
	grant := database.ServerCredentialGrant{Database: "database", Table: "items", Operation: "read", ReadColumns: []string{"name"}}
	for _, tc := range []struct {
		name string
		call func(*testing.T, context.Context, func() error) error
	}{
		{"issue", func(t *testing.T, ctx context.Context, guard func() error) error {
			got, bearer, err := store.IssueServerCredential(ctx, []database.ServerCredentialGrant{grant}, time.Hour, guard)
			if got != (database.ServerCredentialBinding{}) || bearer != "" {
				t.Fatal("cancelled issuance returned credentials")
			}
			return err
		}},
		{"authenticate", func(t *testing.T, ctx context.Context, guard func() error) error {
			got, err := store.AuthenticateServerCredential(ctx, token, guard)
			if got != (database.ServerCredentialBinding{}) {
				t.Fatal("cancelled authentication returned authority")
			}
			return err
		}},
		{"check", func(_ *testing.T, ctx context.Context, guard func() error) error {
			return store.CheckServerCredential(ctx, binding, grant, guard)
		}},
		{"rotate", func(t *testing.T, ctx context.Context, guard func() error) error {
			got, bearer, err := store.RotateServerCredential(ctx, binding, time.Hour, guard)
			if got != (database.ServerCredentialBinding{}) || bearer != "" {
				t.Fatal("cancelled rotation returned credentials")
			}
			return err
		}},
		{"revoke", func(_ *testing.T, ctx context.Context, guard func() error) error {
			return store.RevokeServerCredential(ctx, id, guard)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, early := range []bool{true, false} {
				callCtx, cancel := context.WithCancel(ctx)
				if early {
					cancel()
				}
				calls := 0
				err := tc.call(t, callCtx, func() error {
					calls++
					cancel()
					return nil
				})
				cancel()
				wantCalls := 1
				if early {
					wantCalls = 0
				}
				if !errors.Is(err, context.Canceled) || calls != wantCalls {
					t.Errorf("early=%v: error=%v guard calls=%d want=%d", early, err, calls, wantCalls)
				}
			}
		})
	}
}

func TestServerCredentialRejectsOversizedSerializedScope(t *testing.T) {
	var store *database.Store
	ctx := project.WithCaller(context.Background(), "alpha", database.ServerCredentialPrincipal)
	columns := make([]string, 128)
	for i := range columns {
		columns[i] = fmt.Sprintf("c%03d_%s", i, strings.Repeat("x", 57))
	}
	scope := make([]database.ServerCredentialGrant, 8)
	for i := range scope {
		scope[i] = database.ServerCredentialGrant{Database: "database", Table: fmt.Sprintf("table_%d", i), Operation: "read", ReadColumns: columns}
	}
	raw, err := json.Marshal(scope)
	if err != nil || len(raw) <= 60000 {
		t.Fatal("scope fixture does not exceed encoded size limit")
	}
	guard := func() error {
		t.Fatal("oversized scope reached authorization")
		return nil
	}
	binding, bearer, err := store.IssueServerCredential(ctx, scope, time.Hour, guard)
	if !errors.Is(err, database.ErrServerCredential) || binding != (database.ServerCredentialBinding{}) || bearer != "" {
		t.Fatalf("oversized scope admitted: %v", err)
	}
}
