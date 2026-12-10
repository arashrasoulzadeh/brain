package router_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"brain/internal/project"
	"brain/internal/router"
)

func TestRouterResponseSerializationContract(t *testing.T) {
	for _, tc := range []struct {
		name    string
		res     router.Response
		want    string
		wantErr bool
	}{
		{"raw_precedes_data", router.Response{RawJSON: []byte(`{"n":9007199254740993123}`), Data: "ignored", NoStore: true}, `{"n":9007199254740993123}`, false},
		{"typed_data", router.Response{Data: map[string]any{"ok": true}}, `{"ok":true}`, false},
		{"no_content", router.Response{Data: "ignored", NoContent: true}, "", false},
		{"empty", router.Response{}, "", false},
		{"unsupported_data", router.Response{Data: make(chan int)}, "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := tc.res.MarshalJSONBytes()
			if (err != nil) != tc.wantErr || string(raw) != tc.want {
				t.Fatalf("response serialization = %q, error = %v", raw, err)
			}
		})
	}
}

func TestRouterTypedErrorContract(t *testing.T) {
	original := &router.Error{Code: "conflict", Status: http.StatusConflict, Message: "fixture conflict"}
	if original.Error() != original.Message {
		t.Fatal("typed error lost message")
	}
	var empty *router.Error
	if empty.Error() != "" {
		t.Fatal("nil router error must have empty message")
	}
	if typed, ok := router.AsError(fmt.Errorf("wrapped: %w", original)); !ok || typed != original {
		t.Fatal("wrapped router error lost identity")
	}
	for _, err := range []error{nil, errors.New("untyped fixture")} {
		if typed, ok := router.AsError(err); ok || typed != nil {
			t.Fatalf("untyped error accepted: %v", err)
		}
	}
}

func TestRouterProjectIdentityContract(t *testing.T) {
	bound := project.Project{ID: "proj-alpha", Slug: "alpha"}
	for _, key := range []string{"project_id", "projectId", "project"} {
		for _, tc := range []struct {
			value string
			want  bool
		}{
			{`"proj-alpha"`, true}, {`"alpha"`, true}, {`"beta"`, false},
			{`""`, false}, {`null`, false}, {`123`, false}, {`{}`, false}, {`"`, false},
		} {
			fields := map[string]json.RawMessage{key: json.RawMessage(tc.value)}
			if got := router.CheckProjectIdentity(bound, fields); got != tc.want {
				t.Errorf("project identity %s=%s: got %t, want %t", key, tc.value, got, tc.want)
			}
		}
	}
	if !router.CheckProjectIdentity(bound, nil) {
		t.Fatal("absent project identity must use bound context")
	}
	if router.CheckProjectIdentity(bound, map[string]json.RawMessage{
		"project_id": json.RawMessage(`"proj-alpha"`), "project": json.RawMessage(`"beta"`),
	}) {
		t.Fatal("conflicting secondary identity accepted")
	}
}
