package database

import (
	"bytes"
	"encoding/json"
)

// ChangeScope is a bounded capture-time audience hint, not a credential.
// A consumer must independently recheck the current publication and broker.
type ChangeScope struct {
	Mode  string `json:"mode"`
	Owner string `json:"owner,omitempty"`
}

func validChangeScope(ns Namespace, scope *ChangeScope) bool {
	if scope == nil {
		return false
	}
	switch scope.Mode {
	case "private", "public", "authenticated":
		return scope.Owner == ""
	case "owner":
		_, err := ownerIdentity(ns, "user:"+scope.Owner)
		return err == nil
	default:
		return false
	}
}

func decodeChangeScope(ns Namespace, raw []byte) (*ChangeScope, error) {
	if raw == nil {
		return nil, nil
	}
	if len(raw) > 512 || !json.Valid(raw) {
		return nil, ErrSchemaDrift
	}
	var scope *ChangeScope
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&scope) != nil || !validChangeScope(ns, scope) {
		return nil, ErrSchemaDrift
	}
	return scope, nil
}

// ChangeScopeMatches selects possible recipients of an invalidation only.
// Private/unscoped events never match an application-facing audience. This
// does not check the current grant, session, schema, or visibility of a row.
func ChangeScopeMatches(projectID, principal string, scope *ChangeScope) bool {
	ns, err := Names(projectID)
	if err != nil || !validChangeScope(ns, scope) {
		return false
	}
	switch scope.Mode {
	case "public":
		return principal == "public"
	case "authenticated", "owner":
		identity, err := ownerIdentity(ns, principal)
		return err == nil && (scope.Mode == "authenticated" || identity == scope.Owner)
	default:
		return false
	}
}

func scopedCaptureTablePlan(ns Namespace, name string) ([]string, error) {
	target, err := qualifiedRelation(ns, name)
	if err != nil {
		return nil, err
	}
	function, err := qualifiedRelation(ns, "_brain_capture_scoped_v1")
	if err != nil {
		return nil, err
	}
	return []string{
		`DROP TRIGGER "_brain_capture" ON ` + target,
		`CREATE TRIGGER "_brain_capture" AFTER INSERT OR UPDATE OR DELETE ON ` + target + " FOR EACH ROW EXECUTE FUNCTION " + function + "()",
	}, nil
}
