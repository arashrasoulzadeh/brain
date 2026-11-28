package database

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
)

type ImportFieldMapping struct {
	Source string `json:"source"`
	Target string `json:"target"`
}

type ImportMapping struct {
	IdentityMode  string               `json:"identity_mode"`
	IdentityField string               `json:"identity_field,omitempty"`
	Fields        []ImportFieldMapping `json:"fields"`
}

func validateImportMapping(mapping ImportMapping) (string, error) {
	if len(mapping.Fields) > 124 || (mapping.IdentityMode != "position" && mapping.IdentityMode != "field") ||
		(mapping.IdentityMode == "position" && mapping.IdentityField != "") ||
		(mapping.IdentityMode == "field" && !validLegacyName(mapping.IdentityField)) {
		return "", ErrQuery
	}
	seen := map[string]bool{"id": true, "legacy_index": true, "legacy_payload": true, "legacy_sha256": true}
	for _, field := range mapping.Fields {
		if !validLegacyName(field.Source) || seen[field.Target] {
			return "", ErrQuery
		}
		if _, err := schemaObjectName(field.Target); err != nil {
			return "", err
		}
		seen[field.Target] = true
	}
	encoded, err := json.Marshal(mapping)
	if err != nil {
		return "", ErrQuery
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:]), nil
}

type legacyRow struct {
	index int
	raw   json.RawMessage
}

func decodeLegacyObject(raw json.RawMessage) (map[string]interface{}, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	opening, err := decoder.Token()
	if err != nil || opening != json.Delim('{') {
		return nil, ErrQuery
	}
	values := map[string]interface{}{}
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return nil, ErrQuery
		}
		name, ok := token.(string)
		if !ok {
			return nil, ErrQuery
		}
		if _, duplicate := values[name]; duplicate {
			return nil, ErrQuery
		}
		var value interface{}
		if err := decoder.Decode(&value); err != nil {
			return nil, ErrQuery
		}
		values[name] = value
	}
	closing, err := decoder.Token()
	if err != nil || closing != json.Delim('}') {
		return nil, ErrQuery
	}
	return values, nil
}

func mappedRecordID(projectID, source string, row legacyRow, values map[string]interface{}, mapping ImportMapping) (string, error) {
	if mapping.IdentityMode == "position" {
		return LegacyRecordID(projectID, source, row.index), nil
	}
	value := values[mapping.IdentityField]
	switch value.(type) {
	case string, json.Number:
	default:
		return "", ErrQuery
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", ErrQuery
	}
	sum := sha256.Sum256(append([]byte(projectID+"\x00"+source+"\x00field\x00"), encoded...))
	sum[6] = (sum[6] & 0x0f) | 0x80
	sum[8] = (sum[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", sum[:4], sum[4:6], sum[6:8], sum[8:10], sum[10:16]), nil
}

func validateImportTarget(table Table, mapping ImportMapping) error {
	for name, typ := range map[string]string{"legacy_index": "bigint", "legacy_payload": "string", "legacy_sha256": "string"} {
		col := table.Column(name)
		if col.Type != typ || col.Nullable || !col.Insertable || !col.Readable {
			return ErrSchemaDrift
		}
	}
	for _, field := range mapping.Fields {
		col := table.Column(field.Target)
		if col.Name == "" || !col.Readable || !col.Insertable || columnTypes[col.Type] == "" {
			return ErrSchemaDrift
		}
	}
	return nil
}

func prepareLegacyRows(projectID, source string, table Table, mapping ImportMapping, rows []legacyRow) ([]BulkRow, error) {
	result := make([]BulkRow, 0, len(rows))
	for _, row := range rows {
		values, err := decodeLegacyObject(row.raw)
		if err != nil {
			return nil, err
		}
		id, err := mappedRecordID(projectID, source, row, values, mapping)
		if err != nil {
			return nil, err
		}
		digest := sha256.Sum256(row.raw)
		fields := map[string]interface{}{"id": id, "legacy_index": int64(row.index), "legacy_payload": string(row.raw), "legacy_sha256": hex.EncodeToString(digest[:])}
		for _, field := range mapping.Fields {
			value, present := values[field.Source]
			if !present {
				continue
			}
			column := table.Column(field.Target)
			if number, ok := value.(json.Number); ok && (column.Type == "bigint" || column.Type == "decimal") {
				value = string(number)
			}
			normalized, err := NormalizeValue(column, value)
			if err != nil {
				return nil, err
			}
			fields[field.Target] = normalized
		}
		result = append(result, BulkRow{ID: id, Fields: fields})
	}
	return result, nil
}
