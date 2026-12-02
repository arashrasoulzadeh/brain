package plugin_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"brain/internal/plugin"
)

func TestBrokerReclaimsAbandonedExpiredCredentials(t *testing.T) {
	r := plugin.NewRegistry(1)
	m := plugin.Manifest{ID: "reclaim", Version: "1", HostAPI: 1, Capabilities: []string{"write"}}
	for _, err := range []error{r.Register(m), r.Install("dev", m.ID, m.Version), r.Grant("dev", m.ID, m.Version, "write"), r.SetReadiness(m.ID, m.Version, true), r.Enable("dev", m.ID, m.Version)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	b := plugin.Broker{Registry: r, ActorAllows: func(_, _, _ string) bool { return true }}
	now := time.Unix(100, 0)
	call := plugin.HostCall{ProjectID: "dev", ActorID: "actor", PluginID: m.ID, Version: m.Version, Capability: "write"}
	issue := func(at time.Time, ttl time.Duration) plugin.InvocationCredential {
		t.Helper()
		credential, err := b.Issue(call, at, ttl)
		if err != nil {
			t.Fatal(err)
		}
		return credential
	}
	abandoned := issue(now, time.Second)
	live := issue(now, 5*time.Minute)
	for i := 0; i < 32; i++ {
		issue(now, time.Second)
	}
	later := now.Add(time.Minute)
	fresh := issue(later, time.Minute)
	// This sequential inspection checks retention rather than just rejection:
	// an expired token must not remain stored until somebody commits it.
	if got := reflect.ValueOf(&b).Elem().FieldByName("issuedTokens").Len(); got != 2 {
		t.Fatalf("retained %d tokens; want only the two live credentials", got)
	}
	if err := b.CommitCredential(abandoned, later); !errors.Is(err, plugin.ErrInvocationExpired) {
		t.Fatalf("expired credential: %v", err)
	}
	for _, credential := range []plugin.InvocationCredential{live, fresh} {
		if err := b.CommitCredential(credential, later); err != nil {
			t.Fatalf("live credential: %v", err)
		}
		if err := b.CommitCredential(credential, later); !errors.Is(err, plugin.ErrInvocationExpired) {
			t.Fatalf("replayed credential: %v", err)
		}
	}
}
