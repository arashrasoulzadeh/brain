package database_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"brain/internal/database"
	"brain/internal/project"
)

func verifyServerCredentialCrossHostReplay(t *testing.T, ctx context.Context, runtimeURL url.URL, config database.PoolConfig, first *database.Store, projectID string) {
	t.Helper()
	t.Run("server_credential_cross_host_replay", func(t *testing.T) {
		pool, err := database.OpenPool(ctx, runtimeURL.String(), config)
		if err != nil {
			t.Fatal(err)
		}
		defer pool.Close()
		second, err := database.NewStore(pool, 5*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		caller := project.WithCaller(ctx, projectID, database.ServerCredentialPrincipal)
		allow := func() error { return nil }
		grant := database.ServerCredentialGrant{Database: "database", Table: "items", Operation: "update", ReadColumns: []string{"id"}, WriteColumns: []string{"name"}}
		scope := []database.ServerCredentialGrant{grant}
		binding, bearer, err := first.IssueServerCredential(caller, scope, time.Hour, allow)
		if err != nil {
			t.Fatal(err)
		}
		otherBinding, err := second.AuthenticateServerCredential(caller, bearer, allow)
		if err != nil || otherBinding != binding {
			t.Fatal("independent host failed to authenticate credential")
		}
		digest := strings.Repeat("a", 64)
		var calls atomic.Int32
		work := func(context.Context, *sql.Tx, database.Namespace) (json.RawMessage, error) {
			calls.Add(1)
			return json.RawMessage(`{"accepted":true}`), nil
		}
		type outcome struct {
			result json.RawMessage
			err    error
		}
		start := make(chan struct{})
		results := make(chan outcome, 2)
		for _, host := range []*database.Store{first, second} {
			go func(host *database.Store) {
				<-start
				result, err := host.ReplayServerCredentialWrite(caller, binding, scope, "concurrent", digest, work, allow)
				results <- outcome{result, err}
			}(host)
		}
		close(start)
		for i := 0; i < 2; i++ {
			select {
			case got := <-results:
				var response struct {
					Accepted bool `json:"accepted"`
				}
				if got.err != nil || json.Unmarshal(got.result, &response) != nil || !response.Accepted {
					t.Fatalf("cross-host replay failed: %v", got.err)
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
		}
		if got := calls.Load(); got != 1 {
			t.Fatalf("duplicate execution across hosts: %d", got)
		}
		denied := errors.New("commit authorization revoked")
		guards := 0
		result, err := first.ReplayServerCredentialWrite(caller, binding, scope, "rollback", digest, work, func() error {
			guards++
			if guards == 2 {
				return denied
			}
			return nil
		})
		if !errors.Is(err, denied) || result != nil || calls.Load() != 2 {
			t.Fatalf("denied commit leaked receipt or skipped work: %v", err)
		}
		result, err = second.ReplayServerCredentialWrite(caller, binding, scope, "rollback", digest, work, allow)
		if err != nil || result == nil || calls.Load() != 3 {
			t.Fatalf("other host could not recover rolled-back receipt: %v", err)
		}
		if err := second.RevokeServerCredential(caller, binding.ID, allow); err != nil {
			t.Fatal(err)
		}
		for _, key := range []string{"concurrent", "unseen"} {
			result, err := first.ReplayServerCredentialWrite(caller, binding, scope, key, digest, work, allow)
			if !errors.Is(err, database.ErrServerCredential) || result != nil || calls.Load() != 3 {
				t.Fatalf("revoked credential admitted on other host: %v", err)
			}
		}
	})
}
