package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
)

type Config struct {
	HTTPAddress          string
	RuntimeDSN           string
	MigrationDSN         string
	Environment          string
	AuthDeliveryProvider string
	OIDCIssuer           string
	OIDCClientID         string
	OIDCAudience         string
	OIDCRedirectURI      string
}

// LocalTest returns deterministic, isolated settings for fast non-PostgreSQL tests.
func LocalTest() Config {
	return Config{HTTPAddress: "127.0.0.1:0", RuntimeDSN: "file:local-test?mode=memory&cache=shared", MigrationDSN: "file:local-test-migrations?mode=memory&cache=shared"}
}

func FromEnv() Config {
	return Config{
		HTTPAddress:          os.Getenv("HTTP_ADDRESS"),
		RuntimeDSN:           os.Getenv("RUNTIME_DSN"),
		MigrationDSN:         os.Getenv("MIGRATION_DSN"),
		Environment:          os.Getenv("BRAIN_ENV"),
		AuthDeliveryProvider: os.Getenv("BRAIN_AUTH_DELIVERY_PROVIDER"),
		OIDCIssuer:           os.Getenv("BRAIN_OIDC_ISSUER"),
		OIDCClientID:         os.Getenv("BRAIN_OIDC_CLIENT_ID"),
		OIDCAudience:         os.Getenv("BRAIN_OIDC_AUDIENCE"),
		OIDCRedirectURI:      os.Getenv("BRAIN_OIDC_REDIRECT_URI"),
	}
}

func isProductionEnvironment(env string) bool {
	switch strings.ToLower(strings.TrimSpace(env)) {
	case "production", "prod":
		return true
	default:
		return false
	}
}

func isTestOnlyDeliveryProvider(provider string) bool {
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case "local", "fake", "test", "memory", "mock", "stub", "noop", "console", "dev":
		return true
	default:
		return false
	}
}

func isLocalOrTestURL(raw string) bool {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || !strings.EqualFold(parsed.Scheme, "https") || parsed.Hostname() == "" {
		return true
	}
	host := strings.ToLower(parsed.Hostname())
	return host == "localhost" || host == "127.0.0.1" || host == "::1" ||
		strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".test") || strings.HasSuffix(host, ".example")
}

func (c Config) Validate() error {
	if strings.TrimSpace(c.HTTPAddress) == "" {
		return errors.New("HTTP_ADDRESS is required")
	}
	if c.RuntimeDSN != "" && c.RuntimeDSN == c.MigrationDSN {
		return errors.New("RUNTIME_DSN and MIGRATION_DSN must differ")
	}
	if isProductionEnvironment(c.Environment) {
		if c.AuthDeliveryProvider != "" && isTestOnlyDeliveryProvider(c.AuthDeliveryProvider) {
			return errors.New("test-only email/SMS delivery provider is forbidden in production")
		}
		oidcAny := c.OIDCIssuer != "" || c.OIDCClientID != "" || c.OIDCAudience != "" || c.OIDCRedirectURI != ""
		if oidcAny {
			if strings.TrimSpace(c.OIDCIssuer) == "" || strings.TrimSpace(c.OIDCClientID) == "" ||
				strings.TrimSpace(c.OIDCAudience) == "" || strings.TrimSpace(c.OIDCRedirectURI) == "" {
				return errors.New("production OIDC configuration requires issuer, client ID, audience, and redirect URI")
			}
			if isLocalOrTestURL(c.OIDCIssuer) || isLocalOrTestURL(c.OIDCRedirectURI) {
				return errors.New("production OIDC issuer and redirect URI must use non-local HTTPS URLs")
			}
		}
	}
	return nil
}

func (c Config) SafeError() error {
	if err := c.Validate(); err != nil {
		return fmt.Errorf("invalid configuration: %w", err)
	}
	return nil
}
