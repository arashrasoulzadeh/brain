package plugin

import (
	"net/url"
	"slices"
	"strings"
)

// AdminCustomView declares a sandboxed iframe UI extension or view replacement
// rendered by the host admin shell. The iframe never receives operator cookies
// or credentials and cannot bypass trusted host confirmation dialogs.
type AdminCustomView struct {
	ID                  string   `yaml:"id" json:"id"`
	Title               string   `yaml:"title" json:"title"`
	Slot                string   `yaml:"slot,omitempty" json:"slot,omitempty"`
	ReplacesView        string   `yaml:"replaces_view,omitempty" json:"replaces_view,omitempty"`
	Origin              string   `yaml:"origin" json:"origin"`
	Sandbox             []string `yaml:"sandbox" json:"sandbox"`
	AllowedActions      []string `yaml:"allowed_actions,omitempty" json:"allowed_actions,omitempty"`
	RequireConfirmation bool     `yaml:"require_confirmation,omitempty" json:"require_confirmation,omitempty"`
}

// CustomViewBridgeMessage is a typed postMessage action sent from a sandboxed
// custom view iframe to the host admin bridge.
type CustomViewBridgeMessage struct {
	Origin    string         `json:"origin"`
	ViewID    string         `json:"view_id"`
	Operation string         `json:"operation"`
	Payload   map[string]any `json:"payload,omitempty"`
}

var allowedSandboxTokens = map[string]bool{
	"allow-scripts": true,
	"allow-forms":   true,
}

var forbiddenBridgeKeys = map[string]bool{
	"authorization": true,
	"cookie":        true,
	"cookies":       true,
	"token":         true,
	"bearer":        true,
	"secret":        true,
	"password":      true,
	"session":       true,
	"csrf":          true,
}

func validCustomViewOrigin(origin string) bool {
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	return u.Scheme == "https" || (u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1"))
}

// ValidateAdminCustomView enforces strict sandbox isolation (never combining
// allow-scripts with allow-same-origin, never allow-top-navigation), valid
// origin, and declared allowed operations.
func ValidateAdminCustomView(m Manifest, view AdminCustomView) error {
	if !adminPageID.MatchString(view.ID) || strings.TrimSpace(view.Title) == "" || !validCustomViewOrigin(view.Origin) {
		return ErrInvalidManifest
	}
	if view.ReplacesView != "" && !adminTarget.MatchString(view.ReplacesView) {
		return ErrInvalidManifest
	}
	if len(view.Sandbox) == 0 || len(view.Sandbox) > 4 {
		return ErrInvalidManifest
	}
	for _, token := range view.Sandbox {
		if !allowedSandboxTokens[token] {
			return ErrInvalidManifest
		}
	}
	if len(view.AllowedActions) > 32 {
		return ErrInvalidManifest
	}
	for _, op := range view.AllowedActions {
		if _, ok := m.Route(op); !ok {
			return ErrInvalidManifest
		}
	}
	return nil
}

// ValidateCustomViewBridgeAction verifies a sandboxed custom view postMessage
// against the view's declared origin, allowed actions, sensitive-key blocklist,
// and trusted host confirmation requirements.
func ValidateCustomViewBridgeAction(view AdminCustomView, hostOrigin string, msg CustomViewBridgeMessage, operatorConfirmed bool) error {
	if msg.ViewID != view.ID || msg.Origin != view.Origin || msg.Origin == hostOrigin || !validCustomViewOrigin(msg.Origin) {
		return ErrActorDenied
	}
	if !slices.Contains(view.AllowedActions, msg.Operation) {
		return ErrGrantDenied
	}
	if view.RequireConfirmation && !operatorConfirmed {
		return ErrActorDenied
	}
	if containsSensitiveBridgeKey(msg.Payload) {
		return ErrInvalidWorkerRequest
	}
	return nil
}

func containsSensitiveBridgeKey(values map[string]any) bool {
	for k, v := range values {
		if forbiddenBridgeKeys[strings.ToLower(strings.TrimSpace(k))] {
			return true
		}
		if nested, ok := v.(map[string]any); ok && containsSensitiveBridgeKey(nested) {
			return true
		}
	}
	return false
}

var allowedDeploymentStages = map[string]bool{
	"test":        true,
	"build":       true,
	"preflight":   true,
	"post-deploy": true,
}

var forbiddenDeploymentCredentials = []string{
	"DOCKER_HOST",
	"GITHUB_TOKEN",
	"GHCR_TOKEN",
	"BRAIN_DATABASE_DSN",
	"BRAIN_DATABASE_MIGRATION_DSN",
	"OPERATOR_SECRET",
	"DOCKER_SOCKET",
	"/var/run/docker.sock",
}

// ValidateDeploymentScope enforces strict separation between project-scoped
// plugins and deployment-scoped plugins.
func ValidateDeploymentScope(m Manifest) error {
	switch m.Scope {
	case "", "project":
		if len(m.DeploymentHooks) != 0 {
			return ErrInvalidManifest
		}
		return nil
	case "deployment":
		if len(m.DeploymentHooks) == 0 || len(m.DeploymentHooks) > 4 {
			return ErrInvalidManifest
		}
		seen := map[string]bool{}
		for _, stage := range m.DeploymentHooks {
			if !allowedDeploymentStages[stage] || seen[stage] {
				return ErrInvalidManifest
			}
			seen[stage] = true
		}
		// Deployment plugins must never claim project application data capabilities.
		for _, capName := range m.Capabilities {
			for _, prefix := range []string{"database.", "auth.", "files.", "tables."} {
				if strings.HasPrefix(capName, prefix) {
					return ErrInvalidManifest
				}
			}
		}
		return nil
	default:
		return ErrInvalidManifest
	}
}

// AuthorizeDeploymentHook verifies that a deployment-scoped plugin is approved
// for stage and that no privileged publishing, database, operator, or Docker
// credentials are present in its stage environment.
func AuthorizeDeploymentHook(m Manifest, stage string, stageEnv map[string]string) error {
	if err := ValidateDeploymentScope(m); err != nil || m.Scope != "deployment" {
		return ErrGrantDenied
	}
	if !slices.Contains(m.DeploymentHooks, stage) {
		return ErrGrantDenied
	}
	for k, v := range stageEnv {
		upperK := strings.ToUpper(strings.TrimSpace(k))
		for _, forbidden := range forbiddenDeploymentCredentials {
			if upperK == strings.ToUpper(forbidden) || strings.Contains(v, "/var/run/docker.sock") {
				return ErrActorDenied
			}
		}
	}
	return nil
}
