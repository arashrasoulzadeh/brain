package database_test

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"brain/internal/database"
)

func TestNormalizeValueWireTypeBoundaries(t *testing.T) {
	if got, err := database.NormalizeValue(database.Column{Type: "string"}, "value"); !errors.Is(err, database.ErrQuery) || got != nil {
		t.Fatalf("unnamed column accepted: %v, %v", got, err)
	}
	stamp := time.Date(2026, 12, 11, 12, 0, 0, 123, time.UTC)
	binary := []byte{0, 1, 255}
	for _, tc := range []struct {
		kind     string
		in, want interface{}
	}{
		{"float", json.Number("1.25"), float64(1.25)},
		{"boolean", false, false},
		{"date", "2024-02-29", "2024-02-29"},
		{"timestamp", stamp.Format(time.RFC3339Nano), stamp},
		{"json", map[string]interface{}{"n": json.Number("9007199254740993")}, `{"n":9007199254740993}`},
		{"binary", base64.StdEncoding.EncodeToString(binary), binary},
		{"binary", base64.StdEncoding.EncodeToString(make([]byte, 65536)), make([]byte, 65536)},
	} {
		got, err := database.NormalizeValue(database.Column{Name: "value", Type: tc.kind}, tc.in)
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("valid %s: unexpected normalized value or error: %v", tc.kind, err)
		}
	}
	for _, tc := range []struct {
		kind string
		in   interface{}
	}{
		{"float", json.Number("1e999")},
		{"float", json.Number("NaN")},
		{"float", "1.25"},
		{"boolean", "true"},
		{"date", "2023-02-29"},
		{"timestamp", "2026-12-11T12:00:00"},
		{"json", make(chan int)},
		{"json", strings.Repeat("x", 65536)},
		{"binary", "not base64"},
		{"binary", base64.StdEncoding.EncodeToString(make([]byte, 65537))},
		{"binary", strings.Repeat("A", 88*1024+1)},
		{"integer", json.Number("2147483648")},
		{"bigint", "9223372036854775808"},
		{"decimal", "1e4"},
		{"uuid", "not-a-uuid"},
		{"string", "embedded\x00null"},
		{"unknown", "value"},
	} {
		if got, err := database.NormalizeValue(database.Column{Name: "value", Type: tc.kind}, tc.in); !errors.Is(err, database.ErrQuery) || got != nil {
			t.Fatalf("invalid %s accepted: %v", tc.kind, err)
		}
	}
	if got, err := database.NormalizeValue(database.Column{Name: "value", Type: "string", Nullable: true}, nil); err != nil || got != nil {
		t.Fatalf("nullable value: %v, %v", got, err)
	}
	if got, err := database.NormalizeValue(database.Column{Name: "value", Type: "string"}, nil); !errors.Is(err, database.ErrQuery) || got != nil {
		t.Fatalf("non-nullable value: %v, %v", got, err)
	}
}

func TestQueryScalarParameterTypeBoundaries(t *testing.T) {
	ns, err := database.Names("alpha")
	if err != nil {
		t.Fatal(err)
	}
	relation := database.Relation{Name: "items", PrimaryKey: "id", ReadColumns: []string{"id", "value"}, FilterColumns: []string{"value"}}
	for _, value := range []interface{}{float64(1.25), []byte{0, 255}, time.Unix(1000, 0).UTC(), int32(42), make([]byte, 65536)} {
		query := database.Select{Columns: []string{"id"}, Filters: []database.Predicate{{Column: "value", Operator: "eq", Value: value}}, Limit: 1}
		stmt, err := database.BuildSelect(ns, relation, query)
		if err != nil || !strings.Contains(stmt.SQL, `"value" = $1`) || !reflect.DeepEqual(stmt.Args, []interface{}{value, 2}) {
			t.Fatalf("valid scalar %T not bound: %v", value, err)
		}
	}
	for _, value := range []interface{}{math.NaN(), math.Inf(1), make([]byte, 65537), map[string]interface{}{"unexpected": true}} {
		query := database.Select{Columns: []string{"id"}, Filters: []database.Predicate{{Column: "value", Operator: "eq", Value: value}}, Limit: 1}
		stmt, err := database.BuildSelect(ns, relation, query)
		if !errors.Is(err, database.ErrQuery) || stmt.SQL != "" || len(stmt.Args) != 0 {
			t.Fatalf("invalid scalar %T accepted: %v", value, err)
		}
	}
}
