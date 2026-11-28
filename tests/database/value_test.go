package database_test

import (
	"encoding/json"
	"errors"
	"testing"

	"brain/internal/database"
)

func TestWireNumbersRemainLossless(t *testing.T) {
	bigint := database.Column{Name: "counter", Type: "bigint"}
	value, err := database.NormalizeValue(bigint, "9223372036854775807")
	if err != nil || value != int64(9223372036854775807) {
		t.Fatalf("bigint = %v, %v", value, err)
	}
	if _, err := database.NormalizeValue(bigint, json.Number("9223372036854775807")); !errors.Is(err, database.ErrQuery) {
		t.Fatalf("accepted unsafe wire number: %v", err)
	}
	decimal := database.Column{Name: "amount", Type: "decimal"}
	if value, err := database.NormalizeValue(decimal, "12345678901234567890.123456"); err != nil || value != "12345678901234567890.123456" {
		t.Fatalf("decimal = %v, %v", value, err)
	}
	if _, err := database.NormalizeValue(decimal, json.Number("1.2")); !errors.Is(err, database.ErrQuery) {
		t.Fatalf("accepted lossy decimal: %v", err)
	}
}
