package admin

import (
	"context"
	"encoding/json"
	"os"
	"strings"

	"brain/internal/database"
	"brain/internal/execution"
	"brain/internal/project"
)

type LegacyFunctionMigrationResult struct {
	ImportedPublications int `json:"imported_publications"`
	SkippedDrafts        int `json:"skipped_drafts"`
}

// MigrateLegacyFunctionsToPostgres imports pinned published function versions
// for projectID from a legacy .local/function-drafts.json file into PostgreSQL
// _brain_function_publications idempotently without replaying historical outbox rows.
func MigrateLegacyFunctionsToPostgres(
	ctx context.Context,
	store *database.Store,
	projectID, draftsPath string,
	guard func() error,
) (LegacyFunctionMigrationResult, error) {
	if store == nil || projectID == "" || draftsPath == "" || guard == nil {
		return LegacyFunctionMigrationResult{}, ErrFunctionDraftInvalid
	}
	raw, err := os.ReadFile(draftsPath)
	if err != nil {
		return LegacyFunctionMigrationResult{}, err
	}
	var drafts []FunctionDraft
	if err := json.Unmarshal(raw, &drafts); err != nil {
		return LegacyFunctionMigrationResult{}, ErrFunctionDraftInvalid
	}
	trigCtx := project.WithCaller(ctx, projectID, database.FunctionTriggerPrincipal)
	var out LegacyFunctionMigrationResult
	for _, draft := range drafts {
		if draft.ProjectID != projectID {
			continue
		}
		draft = adoptLegacyPublication(draft)
		if len(draft.PublishedVersions) == 0 {
			out.SkippedDrafts++
			continue
		}
		for ver, pub := range draft.PublishedVersions {
			if pub.Version != ver || pub.Digest != execution.ArtifactDigest([]byte(pub.Source)) {
				return out, ErrFunctionDraftInvalid
			}
			method := pub.Method
			if method == "" {
				method = "POST"
			}
			if err := store.UpsertFunctionPublication(trigCtx, database.DurableFunctionPublication{
				FunctionName:   draft.Name,
				Version:        pub.Version,
				SourceCode:     pub.Source,
				Method:         method,
				Digest:         strings.TrimPrefix(pub.Digest, "sha256:"),
				DatabaseGrants: pub.DatabaseGrants,
				Active:         draft.Public && draft.ActivePublication == pub.Version,
			}, guard); err != nil {
				return out, err
			}
			out.ImportedPublications++
		}
	}
	return out, nil
}
