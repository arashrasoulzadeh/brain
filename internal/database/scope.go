// Package database contains host-owned relational storage primitives.
package database

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"regexp"

	"brain/internal/project"
)

var (
	ErrScopeRequired = errors.New("database project scope required")
	ErrIdentifier    = errors.New("invalid database identifier")
	identifier       = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]{0,62}$`)
)

type Namespace struct {
	Schema  string
	Runtime string
	Owner   string
	Writer  string
}

// Names uses fixed-width, case-sensitive project identity hashes. PostgreSQL
// truncates identifiers at 63 bytes, so raw project IDs must not be used.
func Names(projectID string) (Namespace, error) {
	if project.ValidateID(projectID) != nil {
		return Namespace{}, ErrScopeRequired
	}
	digest := sha256.Sum256([]byte(projectID))
	suffix := hex.EncodeToString(digest[:27])
	return Namespace{
		Schema:  "p_" + suffix,
		Runtime: "api_" + suffix,
		Owner:   "owner_" + suffix,
		Writer:  "writer_" + suffix,
	}, nil
}

// QuoteIdentifier accepts one unqualified ASCII identifier. Qualified names
// must be assembled from individually validated components.
func QuoteIdentifier(value string) (string, error) {
	if !identifier.MatchString(value) {
		return "", ErrIdentifier
	}
	return `"` + value + `"`, nil
}
