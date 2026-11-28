package database

import (
	"math"
	"strings"
)

func validScalar(value interface{}) bool {
	switch value := value.(type) {
	case string:
		return len(value) <= 64*1024 && !strings.ContainsRune(value, 0)
	case bool, int, int64, int32:
		return true
	case float64:
		return !math.IsNaN(value) && !math.IsInf(value, 0)
	default:
		return false
	}
}
