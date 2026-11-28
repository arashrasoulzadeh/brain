package database

import (
	"encoding/base64"
	"encoding/json"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	decimalPattern = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?$`)
	uuidPattern    = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
)

func validScalar(value interface{}) bool {
	switch value := value.(type) {
	case string:
		return len(value) <= 64*1024 && !strings.ContainsRune(value, 0)
	case bool, int, int64, int32:
		return true
	case float64:
		return !math.IsNaN(value) && !math.IsInf(value, 0)
	case []byte:
		return len(value) <= 64*1024
	case time.Time:
		return true
	default:
		return false
	}
}

// NormalizeValue converts JSON wire values to lossless SQL parameters. JSON
// numbers for decimal and bigint are forbidden; use decimal strings instead.
func NormalizeValue(column Column, value interface{}) (interface{}, error) {
	if column.Name == "" {
		return nil, ErrQuery
	}
	if value == nil {
		if column.Nullable {
			return nil, nil
		}
		return nil, ErrQuery
	}
	text, stringValue := value.(string)
	switch column.Type {
	case "string":
		if stringValue && validScalar(text) {
			return text, nil
		}
	case "uuid":
		if stringValue && uuidPattern.MatchString(text) {
			return text, nil
		}
	case "integer":
		if number, ok := value.(json.Number); ok {
			if parsed, err := strconv.ParseInt(string(number), 10, 32); err == nil {
				return parsed, nil
			}
		}
	case "bigint":
		if stringValue {
			if parsed, err := strconv.ParseInt(text, 10, 64); err == nil {
				return parsed, nil
			}
		}
	case "decimal":
		if stringValue && len(text) <= 128 && decimalPattern.MatchString(text) {
			return text, nil
		}
	case "float":
		if number, ok := value.(json.Number); ok {
			if parsed, err := number.Float64(); err == nil && validScalar(parsed) {
				return parsed, nil
			}
		}
	case "boolean":
		if boolean, ok := value.(bool); ok {
			return boolean, nil
		}
	case "date":
		if stringValue {
			if _, err := time.Parse("2006-01-02", text); err == nil {
				return text, nil
			}
		}
	case "timestamp":
		if stringValue {
			if parsed, err := time.Parse(time.RFC3339Nano, text); err == nil {
				return parsed, nil
			}
		}
	case "json":
		if encoded, err := json.Marshal(value); err == nil && len(encoded) <= 64*1024 {
			return string(encoded), nil
		}
	case "binary":
		if stringValue && len(text) <= 88*1024 {
			if decoded, err := base64.StdEncoding.DecodeString(text); err == nil && len(decoded) <= 64*1024 {
				return decoded, nil
			}
		}
	}
	return nil, ErrQuery
}
