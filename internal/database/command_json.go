package database

import (
	"bytes"
	"encoding/json"
	"strings"
)

// Track the typed wire objects separately from arbitrary record JSON.
// encoding/json matches struct fields case-insensitively, but map keys
// remain case-sensitive. A single legacy spelling is still accepted.
type commandJSONShape uint8

const (
	commandJSONAny commandJSONShape = iota
	commandJSONObject
	commandJSONStruct
	commandJSONPredicate
	commandJSONChild
)

// uniqueCommandJSON is called only after the bounded command has passed
// json.Unmarshal, which also enforces the JSON nesting limit.
func uniqueCommandJSON(payload []byte) bool {
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.UseNumber()
	return uniqueCommandValue(decoder, commandJSONObject)
}

func uniqueCommandValue(decoder *json.Decoder, shape commandJSONShape) bool {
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
			if shape == commandJSONStruct || shape == commandJSONPredicate || shape == commandJSONChild {
				// No typed child object has more than five fields. Bound
				// comparisons even for a deliberately oversized object.
				if len(seen) >= 5 {
					return false
				}
				for existing := range seen {
					if strings.EqualFold(name, existing) {
						return false
					}
				}
			}
			seen[name] = true
			if !uniqueCommandValue(decoder, commandJSONMember(shape, name)) {
				return false
			}
		}
	case json.Delim('['):
		for decoder.More() {
			if !uniqueCommandValue(decoder, shape) {
				return false
			}
		}
	default:
		return true
	}
	_, err = decoder.Token()
	return err == nil
}

func commandJSONMember(shape commandJSONShape, name string) commandJSONShape {
	switch shape {
	case commandJSONObject:
		switch name {
		case "filters":
			return commandJSONPredicate
		case "order_by", "metrics", "rows", "include":
			return commandJSONStruct
		case "operations":
			return commandJSONChild
		}
	case commandJSONPredicate:
		if strings.EqualFold(name, "and") || strings.EqualFold(name, "or") {
			return commandJSONPredicate
		}
	case commandJSONChild:
		if strings.EqualFold(name, "payload") {
			return commandJSONObject
		}
	}
	return commandJSONAny
}
