package plugin_test

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"brain/internal/plugin"
)

func TestBrokerSlowAuthorizationDoesNotBlockIndependentCredentials(t *testing.T) {
	r := plugin.NewRegistry(1)
	m := plugin.Manifest{ID: "independent", Version: "1", HostAPI: 1, Capabilities: []string{"write"}}
	for _, err := range []error{r.Register(m), r.Install("dev", m.ID, m.Version), r.Grant("dev", m.ID, m.Version, "write"), r.SetReadiness(m.ID, m.Version, true), r.Enable("dev", m.ID, m.Version)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	entered, release := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	defer unblock()
	var blocking atomic.Bool
	b := plugin.Broker{Registry: r, ActorAllows: func(actor, _, _ string) bool {
		if actor == "slow" && blocking.Load() {
			close(entered)
			<-release
			return false
		}
		return true
	}}
	now := time.Unix(100, 0)
	issue := func(actor string) (plugin.InvocationCredential, error) {
		return b.Issue(plugin.HostCall{ProjectID: "dev", ActorID: actor, PluginID: m.ID, Version: m.Version, Capability: "write"}, now, time.Minute)
	}
	slow, err := issue("slow")
	if err != nil {
		t.Fatal(err)
	}
	blocking.Store(true)
	finished := make(chan error, 1)
	go func() { finished <- b.CommitCredential(slow, now) }()
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("slow authorization was not entered")
	}
	independent := make(chan error, 1)
	go func() {
		if err := b.CommitCredential(slow, now); !errors.Is(err, plugin.ErrInvocationExpired) {
			independent <- errors.New("in-flight credential was reusable")
			return
		}
		fast, err := issue("fast")
		if err == nil {
			err = b.CommitCredential(fast, now)
		}
		independent <- err
	}()
	select {
	case err := <-independent:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("independent credential blocked behind authorization callback")
	}
	unblock()
	if err := <-finished; !errors.Is(err, plugin.ErrActorDenied) {
		t.Fatalf("slow denial ignored: %v", err)
	}
	if err := b.CommitCredential(slow, now); !errors.Is(err, plugin.ErrInvocationExpired) {
		t.Fatal("denied credential was not consumed")
	}
}

func TestNilBrokerCommitCredentialFailsClosed(t *testing.T) {
	var b *plugin.Broker
	if err := b.CommitCredential(plugin.InvocationCredential{}, time.Now()); !errors.Is(err, plugin.ErrRegistryUnavailable) {
		t.Fatalf("nil broker: %v", err)
	}
}
