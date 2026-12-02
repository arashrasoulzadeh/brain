package database

import (
	"cmp"
	"slices"
)

func cloneServerCredentialScope(scope []ServerCredentialGrant) []ServerCredentialGrant {
	cloned := slices.Clone(scope)
	for i := range cloned {
		cloned[i].ReadColumns = slices.Clone(cloned[i].ReadColumns)
		cloned[i].WriteColumns = slices.Clone(cloned[i].WriteColumns)
	}
	return cloned
}

// MergeServerCredentialFootprints forms a canonical union of host-compiled
// operation footprints before batch admission. It neither issues credentials
// nor changes stored grants. Every operation must be individually valid and
// the merged read/write column sets must remain within the scope limits.
func MergeServerCredentialFootprints(operations []ServerCredentialGrant) ([]ServerCredentialGrant, error) {
	if len(operations) == 0 || len(operations) > 128 {
		return nil, ErrServerCredential
	}
	merged := make([]ServerCredentialGrant, 0, len(operations))
	positions := make(map[[3]string]int, len(operations))
	for _, operation := range operations {
		if !validServerCredentialGrant(operation) {
			return nil, ErrServerCredential
		}
		key := [3]string{operation.Database, operation.Table, operation.Operation}
		index, exists := positions[key]
		if !exists {
			index = len(merged)
			positions[key] = index
			merged = append(merged, ServerCredentialGrant{Database: operation.Database, Table: operation.Table, Operation: operation.Operation})
		}
		grant := &merged[index]
		grant.ReadColumns = mergeCredentialColumns(grant.ReadColumns, operation.ReadColumns)
		grant.WriteColumns = mergeCredentialColumns(grant.WriteColumns, operation.WriteColumns)
		if len(grant.ReadColumns) > 128 || len(grant.WriteColumns) > 128 {
			return nil, ErrServerCredential
		}
	}
	slices.SortFunc(merged, func(a, b ServerCredentialGrant) int {
		if order := cmp.Compare(a.Database, b.Database); order != 0 {
			return order
		}
		if order := cmp.Compare(a.Table, b.Table); order != 0 {
			return order
		}
		return cmp.Compare(a.Operation, b.Operation)
	})
	return merged, nil
}

// destination is exclusively owned by the merged scope; incoming columns
// are copied and never modified or retained by reference.
func mergeCredentialColumns(destination, incoming []string) []string {
	destination = append(destination, incoming...)
	slices.Sort(destination)
	return slices.Compact(destination)
}
