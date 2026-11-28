package plugin_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"brain/internal/plugin"
)

func TestDatabaseChangeObservationRequiresLiveLeasedSource(t *testing.T) {
	r := plugin.NewRegistry(1)
	if err := r.PublishDurableHostObservation("alpha", "database", "0.1.0", "tableChanged", strings.Repeat("a", 64), json.RawMessage(`{"table":"items"}`)); !errors.Is(err, plugin.ErrGrantDenied) {
		t.Fatalf("generic publication bypassed lease: %v", err)
	}
	if _, err := r.DrainDatabaseObservations(context.Background(), "alpha", "0.1.0"); !errors.Is(err, plugin.ErrStoredResourceMissing) {
		t.Fatalf("missing relational store did not fail closed: %v", err)
	}
	if _, err := r.DrainDatabaseObservations(context.Background(), "../bad", "0.1.0"); !errors.Is(err, plugin.ErrProjectInvalid) {
		t.Fatalf("invalid project: %v", err)
	}
}
