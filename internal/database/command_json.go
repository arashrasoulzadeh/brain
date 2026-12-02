package database

import (
	"bytes"
	"encoding/json"
)

// uniqueCommandJSON is called only after the bounded command has passed
// json.Unmarshal, which also enforces the JSON nesting limit.
func uniqueCommandJSON(payload []byte) bool {
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.UseNumber()
	return uniqueCommandValue(decoder)
}

func uniqueCommandValue(decoder *json.Decoder) bool {
	token, err := decoder.Token()
	if err != nil {
		return false
	}
	switch token {
	case json.Delim('{'):
		seen := map[string]bool{}
		for decoder.More() {
			key, err := decoder.Token()
			name, ok := key.(string)
			if err != nil || !ok || seen[name] {
				return false
			}
			seen[name] = true
			if !uniqueCommandValue(decoder) {
				return false
			}
		}
	case json.Delim('['):
		for decoder.More() {
			if !uniqueCommandValue(decoder) {
				return false
			}
		}
	default:
		return true
	}
	_, err = decoder.Token()
	return err == nil
}
