package database

import "slices"

func cloneServerCredentialScope(scope []ServerCredentialGrant) []ServerCredentialGrant {
	cloned := slices.Clone(scope)
	for i := range cloned {
		cloned[i].ReadColumns = slices.Clone(cloned[i].ReadColumns)
		cloned[i].WriteColumns = slices.Clone(cloned[i].WriteColumns)
	}
	return cloned
}
