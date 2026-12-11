package config_test

import (
	"strings"
	"testing"

	"brain/internal/config"
)

func TestProductionRejectsTestDeliveryProviders(t *testing.T) {
	for _, environment := range []string{"production", " PROD "} {
		for _, provider := range []string{"local", "fake", "test", "memory", "mock", "stub", "noop", "console", "dev", " MOCK "} {
			t.Run(environment+"/"+provider, func(t *testing.T) {
				c := config.Config{HTTPAddress: ":8080", Environment: environment, AuthDeliveryProvider: provider}
				if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "test-only email/SMS delivery provider") {
					t.Fatalf("Validate() = %v, want test-only delivery rejection", err)
				}
				c.Environment = "development"
				if err := c.Validate(); err != nil {
					t.Fatalf("development delivery rejected: %v", err)
				}
			})
		}
	}
	for _, provider := range []string{"", "smtp"} {
		c := config.Config{HTTPAddress: ":8080", Environment: "production", AuthDeliveryProvider: provider}
		if err := c.Validate(); err != nil {
			t.Fatalf("production provider %q rejected by configuration validation: %v", provider, err)
		}
	}
}

func TestProductionOIDCConfiguration(t *testing.T) {
	valid := config.Config{
		HTTPAddress: ":8080", Environment: "production",
		OIDCIssuer: "https://identity.example.com", OIDCClientID: "brain-client",
		OIDCAudience: "brain-api", OIDCRedirectURI: "https://app.example.com/callback",
	}
	if err := valid.Validate(); err != nil {
		t.Fatalf("complete OIDC configuration rejected: %v", err)
	}
	for _, field := range []string{"issuer", "client ID", "audience", "redirect URI"} {
		t.Run("missing/"+field, func(t *testing.T) {
			c := valid
			switch field {
			case "issuer":
				c.OIDCIssuer = " "
			case "client ID":
				c.OIDCClientID = " "
			case "audience":
				c.OIDCAudience = " "
			case "redirect URI":
				c.OIDCRedirectURI = " "
			}
			if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "requires issuer, client ID, audience, and redirect URI") {
				t.Fatalf("Validate() = %v, want incomplete OIDC rejection", err)
			}
		})
	}
	for _, endpoint := range []string{"https://%zz", "http://identity.example.com", "https:///callback", "https://LOCALHOST", "https://127.0.0.1", "https://[::1]", "https://identity.local", "https://identity.test", "https://identity.example"} {
		t.Run(endpoint, func(t *testing.T) {
			for _, field := range []string{"issuer", "redirect"} {
				c := valid
				if field == "issuer" {
					c.OIDCIssuer = endpoint
				} else {
					c.OIDCRedirectURI = endpoint
				}
				if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "non-local HTTPS URLs") {
					t.Fatalf("%s: Validate() = %v, want unsafe endpoint rejection", field, err)
				}
			}
		})
	}
}

func TestIdentityConfigurationFromEnvironment(t *testing.T) {
	for key, value := range map[string]string{
		"HTTP_ADDRESS": ":8080", "RUNTIME_DSN": "runtime", "MIGRATION_DSN": "migration",
		"BRAIN_ENV": "production", "BRAIN_AUTH_DELIVERY_PROVIDER": "smtp",
		"BRAIN_OIDC_ISSUER": "https://identity.example.com", "BRAIN_OIDC_CLIENT_ID": "brain-client",
		"BRAIN_OIDC_AUDIENCE": "brain-api", "BRAIN_OIDC_REDIRECT_URI": "https://app.example.com/callback",
	} {
		t.Setenv(key, value)
	}
	want := config.Config{
		HTTPAddress: ":8080", RuntimeDSN: "runtime", MigrationDSN: "migration",
		Environment: "production", AuthDeliveryProvider: "smtp", OIDCIssuer: "https://identity.example.com",
		OIDCClientID: "brain-client", OIDCAudience: "brain-api", OIDCRedirectURI: "https://app.example.com/callback",
	}
	got := config.FromEnv()
	if got != want {
		t.Fatal("environment configuration did not match expected settings")
	}
	if err := got.Validate(); err != nil {
		t.Fatalf("environment configuration rejected: %v", err)
	}
}
