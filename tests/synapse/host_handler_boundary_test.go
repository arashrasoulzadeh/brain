package synapse_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"brain/internal/execution"
	"brain/internal/synapse"
)

func TestHostCallHandlerIsBoundToAcceptedLease(t *testing.T) {
	s := newSession(t, 2, 2, 0, 0)
	r := req("without-handler")
	r.Runtime.Kind = execution.UserFunctionRuntimeKind
	r.Artifact.ProjectID = r.ProjectID
	r.Artifact.Entrypoint, r.Auth.Capability, r.Auth.Resource = "functions.invoke", "functions.invoke", "sample"
	r.Auth.OriginalCaller, r.Auth.Caller = "operator:root", "operator:root"
	input := json.RawMessage(`{"table":"items"}`)
	const operation = "database.records.list"
	if !execution.FunctionHostCallAllowed(r, operation) || !execution.ValidHostCall(operation, input) {
		t.Fatal("fixture did not reach the handler authorization boundary")
	}
	first := submit(s, context.Background(), r)
	a := next(t, s).Assignment
	if err := s.Accept(a.Lease); err != nil {
		t.Fatal(err)
	}
	// An authorized sibling on the same connection must not lend its handler.
	other := r
	other.ID, other.TraceID = "with-handler", "with-handler"
	other.ProjectID, other.Artifact.ProjectID, other.Auth.ProjectID = "beta", "beta", "beta"
	calls := 0
	ctx := execution.WithHostHandler(context.Background(), func(ctx context.Context, op string, payload json.RawMessage) (json.RawMessage, error) {
		calls++
		if parent, ok := execution.ParentFromContext(ctx); !ok || parent != execution.ScopeOf(other) || op != operation || string(payload) != string(input) {
			t.Fatal("handler received a substituted parent or input")
		}
		return payload, nil
	})
	second := submit(s, ctx, other)
	b := next(t, s).Assignment
	if err := s.Accept(b.Lease); err != nil {
		t.Fatal(err)
	}
	deny := func() {
		t.Helper()
		callCtx, handler, err := s.BeginHostCall(a.Lease, 1, operation, input)
		if !errors.Is(err, synapse.ErrProtocol) || callCtx != nil || handler != nil || s.FinishHostCall(a.Lease, 1) {
			t.Fatal("lease without a handler acquired host authority", err)
		}
	}
	deny()
	callCtx, handler, err := s.BeginHostCall(b.Lease, 1, operation, input)
	if err != nil || callCtx == nil || handler == nil {
		t.Fatal("authorized sibling could not begin its first call", err)
	}
	deny()
	if got, err := handler(callCtx, operation, input); err != nil || string(got) != string(input) || calls != 1 {
		t.Fatal("authorized handler failed", err)
	}
	if !s.FinishHostCall(b.Lease, 1) || !errors.Is(callCtx.Err(), context.Canceled) {
		t.Fatal("completed handler was not revoked")
	}
	deny()
	for _, v := range []struct {
		lease synapse.Lease
		id    string
		done  <-chan outcome
	}{{a.Lease, r.ID, first}, {b.Lease, other.ID, second}} {
		if err := s.Complete(v.lease, success(v.id)); err != nil {
			t.Fatal(err)
		}
		if got := receive(t, v.done); got.err != nil || got.result.Status != execution.Succeeded {
			t.Fatal(got)
		}
	}
}
