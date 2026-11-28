package database

import "strings"

// Sort is a structured order term. Only trusted, readable catalog columns
// and the literal asc/desc directions are accepted.
type Sort struct {
	Column    string `json:"column"`
	Direction string `json:"direction"`
}

func resolveOrder(relation Relation, requested []Sort) ([]Sort, error) {
	if len(requested) == 0 || len(requested) > 4 {
		return nil, ErrQuery
	}
	order := make([]Sort, 0, len(requested)+1)
	seen := map[string]bool{}
	for _, term := range requested {
		if seen[term.Column] || (term.Direction != "asc" && term.Direction != "desc") {
			return nil, ErrQuery
		}
		if _, err := allowedIdentifier(term.Column, relation.SortColumns); err != nil {
			return nil, err
		}
		if _, err := allowedIdentifier(term.Column, relation.ReadColumns); err != nil {
			return nil, err
		}
		seen[term.Column] = true
		order = append(order, term)
	}
	if !seen[relation.PrimaryKey] {
		if _, err := allowedIdentifier(relation.PrimaryKey, relation.ReadColumns); err != nil {
			return nil, err
		}
		order = append(order, Sort{Column: relation.PrimaryKey, Direction: "asc"})
	}
	return order, nil
}

func compileOrder(statement *Statement, relation Relation, order []Sort, after []interface{}) (string, string, error) {
	terms := make([]string, 0, len(order))
	for _, term := range order {
		column, err := allowedIdentifier(term.Column, relation.ReadColumns)
		if err != nil {
			return "", "", err
		}
		terms = append(terms, column+" "+strings.ToUpper(term.Direction)+" NULLS LAST")
	}
	orderSQL := strings.Join(terms, ", ")
	if after == nil {
		return orderSQL, "", nil
	}
	if len(after) != len(order) {
		return "", "", ErrQuery
	}
	prefix := make([]string, 0, len(order))
	branches := make([]string, 0, len(order))
	for i, term := range order {
		column, _ := QuoteIdentifier(term.Column) // Already checked above.
		value := after[i]
		if value == nil {
			if term.Column == relation.PrimaryKey {
				return "", "", ErrQuery
			}
			// NULLS LAST: no greater value at this position; later
			// terms may still advance within the NULL group.
			prefix = append(prefix, column+" IS NULL")
			continue
		}
		if !validScalar(value) {
			return "", "", ErrQuery
		}
		parameter := statement.bind(value)
		comparison := ">"
		if term.Direction == "desc" {
			comparison = "<"
		}
		next := column + " " + comparison + " " + parameter
		if term.Column != relation.PrimaryKey {
			next = "(" + next + " OR " + column + " IS NULL)"
		}
		parts := append(append([]string(nil), prefix...), next)
		branches = append(branches, "("+strings.Join(parts, " AND ")+")")
		prefix = append(prefix, column+" = "+parameter)
	}
	if len(branches) == 0 {
		return "", "", ErrQuery
	}
	return orderSQL, "(" + strings.Join(branches, " OR ") + ")", nil
}
