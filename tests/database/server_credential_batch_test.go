package database_test

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"
	"time"

	"brain/internal/database"
	"brain/internal/project"
)

type credentialBatchDriver struct {
	transactionFaultDriver
	encoded []byte
	binding database.ServerCredentialBinding
	reads   []bool
}

func (d *credentialBatchDriver) Connect(context.Context) (driver.Conn, error) { return d, nil }
func (d *credentialBatchDriver) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	if query == "SELECT pg_catalog.set_config('brain.credential_receipt_id',$1,true)" {
		if len(args) != 1 || args[0].Value != d.binding.ID {
			return nil, errors.New("unexpected receipt identity")
		}
		return driver.RowsAffected(0), d.step("receipt_identity")
	}
	return d.transactionFaultDriver.ExecContext(ctx, query, args)
}

func (d *credentialBatchDriver) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	if !strings.HasPrefix(query, "SELECT scope FROM ") {
		return d.transactionFaultDriver.QueryContext(ctx, query, args)
	}
	if len(args) != 2 || args[0].Value != d.binding.ID || args[1].Value != d.binding.Generation {
		return nil, errors.New("unexpected credential binding")
	}
	d.reads = append(d.reads, strings.HasSuffix(query, " FOR SHARE"))
	return &credentialBatchRows{encoded: d.encoded}, nil
}

type credentialBatchRows struct{ encoded []byte }

func (*credentialBatchRows) Columns() []string { return []string{"scope"} }
func (*credentialBatchRows) Close() error      { return nil }
func (r *credentialBatchRows) Next(dest []driver.Value) error {
	if r.encoded == nil {
		return io.EOF
	}
	dest[0] = r.encoded
	r.encoded = nil
	return nil
}

func TestServerCredentialBatchAdmission(t *testing.T) {
	binding := database.ServerCredentialBinding{ProjectID: "alpha", ID: strings.Repeat("a", 32), Generation: 1}
	stored := []database.ServerCredentialGrant{
		{Database: "database", Table: "items", Operation: "read", ReadColumns: []string{"id", "name"}},
		{Database: "database", Table: "items", Operation: "update", ReadColumns: []string{"id"}, WriteColumns: []string{"rank"}},
	}
	encoded, err := json.Marshal(stored)
	if err != nil {
		t.Fatal(err)
	}
	denied := errors.New("commit authorization denied")
	for _, tc := range []struct {
		name      string
		column    string
		commitErr error
		want      error
		calls     int
		guards    int
		reads     []bool
	}{
		{"merged repeated reads", "name", nil, nil, 1, 2, []bool{true, false}},
		{"ungranted last read", "private", nil, database.ErrServerCredential, 0, 1, []bool{true}},
		{"invalid footprint", "bad.column", nil, database.ErrServerCredential, 0, 0, nil},
		{"commit denied", "name", denied, denied, 1, 2, []bool{true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := &credentialBatchDriver{transactionFaultDriver: transactionFaultDriver{rolledBack: make(chan struct{})}, encoded: encoded, binding: binding}
			pool := sql.OpenDB(d)
			defer pool.Close()
			store, err := database.NewStore(pool, time.Second)
			if err != nil {
				t.Fatal(err)
			}
			requests := []database.ServerCredentialGrant{
				{Database: "database", Table: "items", Operation: "read", ReadColumns: []string{"id"}},
				{Database: "database", Table: "items", Operation: "update", ReadColumns: []string{"id"}, WriteColumns: []string{"rank"}},
				{Database: "database", Table: "items", Operation: "read", ReadColumns: []string{tc.column}},
			}
			calls, guards := 0, 0
			ctx := project.WithCaller(context.Background(), "alpha", database.ServerCredentialPrincipal)
			err = store.WithinServerCredentialBatch(ctx, binding, requests, func(context.Context, *sql.Tx, database.Namespace) error {
				calls++
				return nil
			}, func() error {
				guards++
				// A guard cannot change the batch's admitted columns.
				requests[2].ReadColumns[0] = "name"
				if guards == 2 {
					return tc.commitErr
				}
				return nil
			})
			if !errors.Is(err, tc.want) || calls != tc.calls || guards != tc.guards || !reflect.DeepEqual(d.reads, tc.reads) {
				t.Fatalf("batch: calls=%d guards=%d reads=%v err=%v", calls, guards, d.reads, err)
			}
			bound := false
			for _, step := range d.steps {
				if step == "receipt_identity" {
					bound = true
				}
			}
			if bound != (tc.calls == 1) {
				t.Fatalf("receipt identity established outside authorized work: %v", d.steps)
			}
			if len(d.steps) != 0 {
				want := "rollback"
				if tc.want == nil {
					want = "commit"
				}
				if d.steps[len(d.steps)-1] != want {
					t.Fatalf("transaction ended with %v, want %s", d.steps, want)
				}
			}
		})
	}
}

func TestServerCredentialBatchRejectsInvalidBoundary(t *testing.T) {
	var store *database.Store
	ctx := project.WithCaller(context.Background(), "alpha", database.ServerCredentialPrincipal)
	binding := database.ServerCredentialBinding{ProjectID: "alpha", ID: strings.Repeat("a", 32), Generation: 1}
	grant := database.ServerCredentialGrant{Database: "database", Table: "items", Operation: "read", ReadColumns: []string{"name"}}
	work := func(context.Context, *sql.Tx, database.Namespace) error {
		t.Fatal("invalid batch reached work")
		return nil
	}
	guard := func() error {
		t.Fatal("invalid batch reached guard")
		return nil
	}
	if err := store.WithinServerCredentialBatch(ctx, binding, []database.ServerCredentialGrant{grant}, nil, guard); !errors.Is(err, database.ErrScopeRequired) {
		t.Fatal(err)
	}
	if err := store.WithinServerCredentialBatch(ctx, binding, []database.ServerCredentialGrant{grant}, work, nil); !errors.Is(err, database.ErrScopeRequired) {
		t.Fatal(err)
	}
	binding.ProjectID = "beta"
	if err := store.WithinServerCredentialBatch(ctx, binding, []database.ServerCredentialGrant{grant}, work, guard); !errors.Is(err, database.ErrServerCredential) {
		t.Fatal(err)
	}
}
