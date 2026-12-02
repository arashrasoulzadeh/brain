package admin

import "strings"

// uniqueFunctionDraft selects one exact project/name pair from persisted
// state. Never merge grants or pick a winner when the snapshot is ambiguous.
func uniqueFunctionDraft(drafts []FunctionDraft, projectID, name string) (FunctionDraft, bool) {
	name = strings.TrimSpace(name)
	if name == "" || projectID == "" {
		return FunctionDraft{}, false
	}
	var found FunctionDraft
	for _, draft := range drafts {
		if draft.ProjectID != projectID || draft.Name != name {
			continue
		}
		if found.Name != "" {
			return FunctionDraft{}, false
		}
		found = draft
	}
	return found, found.Name != ""
}
