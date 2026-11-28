package database

import (
	"encoding/json"
	"io"
)

const (
	MaxLegacyRows                = 1000000
	MaxLegacyRowBytes            = 64 * 1024
	MaxLegacySnapshotBytes int64 = 512 * 1024 * 1024
)

// WalkLegacyRows streams a JSON array, retaining each object's original JSON
// bytes. Per-decode read limits bound allocation even on malformed input.
func WalkLegacyRows(reader io.Reader, visit func(int, json.RawMessage) error) error {
	if reader == nil || visit == nil {
		return ErrQuery
	}
	limited := &io.LimitedReader{R: reader, N: MaxLegacyRowBytes + 4096}
	decoder := json.NewDecoder(limited)
	opening, err := decoder.Token()
	if err != nil || opening != json.Delim('[') {
		return ErrQuery
	}
	for index := 0; ; index++ {
		limited.N = MaxLegacyRowBytes + 4096
		if !decoder.More() {
			break
		}
		if index >= MaxLegacyRows {
			return ErrQuery
		}
		limited.N = MaxLegacyRowBytes + 4096
		var raw json.RawMessage
		if err := decoder.Decode(&raw); err != nil || len(raw) == 0 || len(raw) > MaxLegacyRowBytes || raw[0] != '{' {
			return ErrQuery
		}
		if err := visit(index, raw); err != nil {
			return err
		}
	}
	limited.N = MaxLegacyRowBytes + 4096
	closing, err := decoder.Token()
	if err != nil || closing != json.Delim(']') {
		return ErrQuery
	}
	// Do not mistake the temporary per-row read limit for end-of-source.
	remainder := io.MultiReader(decoder.Buffered(), reader)
	var buf [4096]byte
	for {
		n, err := remainder.Read(buf[:])
		for _, b := range buf[:n] {
			if b != ' ' && b != '\t' && b != '\r' && b != '\n' {
				return ErrQuery
			}
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}
