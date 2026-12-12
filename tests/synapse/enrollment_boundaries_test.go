package synapse_test

import (
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"testing"

	"brain/internal/synapse"
)

func TestEnrolledTLSConfigurationAndIdentityBoundaries(t *testing.T) {
	a := ca(t)
	server := leaf(t, a, true)
	worker := leaf(t, a, false, "spiffe://brain/neurons/worker")
	rollover := leaf(t, a, false, "spiffe://brain/neurons/worker")
	ambiguous := leaf(t, a, false, "spiffe://brain/neurons/worker", "spiffe://brain/neurons/other")
	pin := func(cert tls.Certificate) string {
		sum := sha256.Sum256(cert.Certificate[0])
		return "sha256:" + hex.EncodeToString(sum[:])
	}
	pins := map[string][]string{"worker": {pin(worker), pin(rollover)}}
	if cfg, err := synapse.EnrolledServerTLS(tls.Certificate{}, a.pool, pins); cfg != nil || !errors.Is(err, synapse.ErrTLSIdentity) {
		t.Fatalf("missing server certificate: config=%v error=%v", cfg != nil, err)
	}
	if cfg, err := synapse.EnrolledServerTLS(server, nil, pins); cfg != nil || !errors.Is(err, synapse.ErrTLSIdentity) {
		t.Fatalf("missing trust roots: config=%v error=%v", cfg != nil, err)
	}
	// A matching fingerprint must not bypass canonical identity validation.
	cfg, err := synapse.EnrolledServerTLS(server, a.pool, map[string][]string{"worker": {pin(worker), pin(ambiguous)}})
	if err != nil {
		t.Fatal(err)
	}
	client, err := synapse.ClientTLS(ambiguous, a.pool, "brain.test")
	if err != nil {
		t.Fatal(err)
	}
	if _, serverErr, _ := handshake(t, cfg, client); !errors.Is(serverErr, synapse.ErrTLSIdentity) {
		t.Fatalf("ambiguous pinned identity accepted: %v", serverErr)
	}
	// Both explicitly enrolled certificates must remain usable during rollover.
	cfg, err = synapse.EnrolledServerTLS(server, a.pool, pins)
	if err != nil {
		t.Fatal(err)
	}
	for _, cert := range []tls.Certificate{worker, rollover} {
		client, err := synapse.ClientTLS(cert, a.pool, "brain.test")
		if err != nil {
			t.Fatal(err)
		}
		state, serverErr, clientErr := handshake(t, cfg, client)
		if serverErr != nil || clientErr != nil {
			t.Fatal(serverErr, clientErr)
		}
		if id, err := synapse.NeuronIdentity(state); err != nil || id != "worker" {
			t.Fatalf("unexpected rollover identity: %q %v", id, err)
		}
	}
}
