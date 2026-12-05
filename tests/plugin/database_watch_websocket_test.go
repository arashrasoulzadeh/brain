package plugin_test

import (
	"testing"

	"brain/internal/plugin"
)

func TestWebSocketRegistryTargetedSessionAndPrincipalRevocation(t *testing.T) {
	reg := plugin.NewWebSocketRegistry()
	var closed []string
	mk := func(name string) plugin.WebSocketConnection {
		return closeFunc(func() error {
			closed = append(closed, name)
			return nil
		})
	}
	if err := reg.RegisterProject("s1", "alpha", mk("s1")); err != nil {
		t.Fatal(err)
	}
	if err := reg.RegisterProject("s2", "alpha", mk("s2")); err != nil {
		t.Fatal(err)
	}
	if err := reg.RegisterProject("s3", "beta", mk("s3")); err != nil {
		t.Fatal(err)
	}
	reg.BindPrincipal("s1", "user:alpha:alice", "digest-a")
	reg.BindPrincipal("s2", "user:alpha:alice", "digest-b")
	reg.BindPrincipal("s3", "user:beta:alice", "digest-a")

	// Closing session digest-a in alpha must close ONLY s1 (never s2 or beta's s3).
	if err := reg.CloseSession("alpha", "digest-a"); err != nil {
		t.Fatal(err)
	}
	if len(closed) != 1 || closed[0] != "s1" || reg.Count() != 2 {
		t.Fatalf("unexpected CloseSession result: closed=%v count=%d", closed, reg.Count())
	}

	// Closing principal user:alpha:alice in alpha must close ONLY s2 (never beta's s3).
	if err := reg.ClosePrincipal("alpha", "user:alpha:alice"); err != nil {
		t.Fatal(err)
	}
	if len(closed) != 2 || closed[1] != "s2" || reg.Count() != 1 {
		t.Fatalf("unexpected ClosePrincipal result: closed=%v count=%d", closed, reg.Count())
	}
}

type closeFunc func() error

func (f closeFunc) Close() error { return f() }
