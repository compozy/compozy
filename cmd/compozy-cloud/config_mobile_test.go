// SPDX-License-Identifier: FSL-1.1-MIT

package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"slices"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/cloud"
	"github.com/compozy/compozy/internal/cloud/auth"
	"github.com/compozy/compozy/internal/remoteproto"
)

const stagingIssuer = "https://cloud.staging.compozy.test"

func testEnv(values map[string]string) func(string) string {
	return func(name string) string { return values[name] }
}

// A replaced Google endpoint can sign in as any account, so production must not start with one.
func TestLoadGoogleEndpoints(t *testing.T) {
	t.Parallel()

	override := map[string]string{
		envGoogleAuthorize: "https://oidc.example.test/authorize",
		envGoogleToken:     "http://127.0.0.1:9000/token",
		envGoogleJWKS:      "http://localhost:9000/keys",
	}
	for _, tt := range []struct {
		name, issuer string
		env          map[string]string
		options      int
		wantErr      string
	}{
		{name: "Should keep the Google endpoints without an override", issuer: remoteproto.CloudIssuer},
		{name: "Should accept an override outside production", issuer: stagingIssuer, env: override, options: 1},
		{
			name: "Should refuse an override with the production issuer", issuer: remoteproto.CloudIssuer,
			env: override, wantErr: "not allowed with the production issuer",
		},
		{
			name: "Should refuse one overridden endpoint with the production issuer", issuer: remoteproto.CloudIssuer,
			env: map[string]string{envGoogleJWKS: override[envGoogleJWKS]}, wantErr: "not allowed with the production issuer",
		},
		{
			name: "Should refuse a partial override", issuer: stagingIssuer,
			env: map[string]string{envGoogleJWKS: override[envGoogleJWKS]}, wantErr: envGoogleAuthorize,
		},
		{
			name: "Should refuse a remote HTTP endpoint", issuer: stagingIssuer,
			env: map[string]string{
				envGoogleAuthorize: override[envGoogleAuthorize], envGoogleToken: "http://oidc.example.test/token",
				envGoogleJWKS: override[envGoogleJWKS],
			},
			wantErr: envGoogleToken,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			options, err := loadGoogleEndpoints(testEnv(tt.env), tt.issuer)
			requireConfigError(t, err, tt.wantErr)
			if len(options) != tt.options {
				t.Fatalf("Google endpoint options = %d, want %d", len(options), tt.options)
			}
		})
	}

	t.Run("Should stop the cloud sign-in configuration in every environment", func(t *testing.T) {
		t.Parallel()
		for _, environment := range []string{production, staging, development} {
			config, err := loadCloudAuth(testEnv(override), environment, remoteproto.CloudIssuer)
			requireConfigError(t, err, "not allowed with the production issuer")
			if config != nil {
				t.Fatalf("%s returned a sign-in configuration with replaced Google endpoints", environment)
			}
		}
	})
}

// Production runs without the store and phone credentials until the app is in the stores.
func TestLoadServeConfig(t *testing.T) {
	t.Run("Should parse only complete mobile store release versions", func(t *testing.T) {
		t.Parallel()
		for _, bad := range []string{"1.0", "v1.0.0", "1.2.3+test", "1.0.0-beta", "text", "01.2.3"} {
			if _, err := loadMobileMinVersion(testEnv(map[string]string{envMobileMinVersion: bad})); err == nil {
				t.Fatalf("accepted %q", bad)
			}
		}
		env := productionEnv()
		env[envMobileMinVersion] = "1.10.0"
		settings, err := loadServeConfig(testEnv(env))
		requireConfigError(t, err, "")
		if settings.Cloud.MobileMinVersion == nil || settings.Cloud.MobileMinVersion.String() != "1.10.0" {
			t.Fatal("the mobile floor was lost")
		}
	})
	t.Parallel()

	t.Run("Should require an explicit decision to remove expired cloud records", func(t *testing.T) {
		t.Parallel()
		for _, value := range []string{"", "false", "true", "yes"} {
			env := productionEnv()
			env[envCompactExpired] = value
			settings, err := loadServeConfig(testEnv(env))
			if value == "yes" {
				requireConfigError(t, err, envCompactExpired)
				continue
			}
			requireConfigError(t, err, "")
			if settings.Cloud.Auth.CompactExpiredRecords != (value == "true") {
				t.Fatalf("unexpected retention for %q", value)
			}
		}
	})

	t.Run("Should start production without the Apple, push, and RevenueCat credentials", func(t *testing.T) {
		t.Parallel()
		settings, err := loadServeConfig(testEnv(productionEnv()))
		requireConfigError(t, err, "")
		if settings.Cloud.RevenueCat != nil || settings.Cloud.Push != (cloud.PushConfig{}) {
			t.Fatal("the cloud enabled store or push access without credentials")
		}
	})

	for _, test := range []struct {
		name, value string
		want        int32
		wantErr     string
	}{
		{name: "Should limit the database connections of a replica by default", want: defaultMaxConns},
		{name: "Should use the configured database connection limit", value: "35", want: 35},
		{name: "Should refuse a database connection limit of zero", value: "0", wantErr: envMaxConns},
		{name: "Should refuse a database connection limit that is not a number", value: "many", wantErr: envMaxConns},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			env := productionEnv()
			env[envMaxConns] = test.value
			settings, err := loadServeConfig(testEnv(env))
			requireConfigError(t, err, test.wantErr)
			if settings.Cloud.Postgres.MaxConns != test.want {
				t.Fatalf("database connection limit = %d, want %d", settings.Cloud.Postgres.MaxConns, test.want)
			}
		})
	}
}

func productionEnv() map[string]string {
	key := base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	dsn := "postgresql://cloud@db.example.test/cloud?sslmode=verify-full"
	return map[string]string{
		envEnvironment: production, envNeonPooled: dsn, envNeonDirect: dsn,
		envSigningKID: "production-1", envSigningSeed: key,
		envGoogleID: "google", envGoogleSecret: "value", envGitHubID: "github", envGitHubSecret: "value",
		envTurnstileSite: "site", envTurnstileKey: "value", envPKCEKey: key,
		"COMPOZY_CLOUD_RESEND_API_KEY": "value", "COMPOZY_CLOUD_UNSUBSCRIBE_KEY": key,
	}
}

func TestLoadApple(t *testing.T) {
	t.Parallel()

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	private := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	env := func(pemText, services, bundle string) map[string]string {
		return map[string]string{
			envAppleTeamID: "TEAM", envAppleKeyID: "KEY", envApplePrivateKey: pemText,
			envAppleServicesID: services, envAppleBundleID: bundle,
		}
	}
	for _, tt := range []struct {
		name    string
		env     map[string]string
		options int
		wantErr string
	}{
		{name: "Should keep Apple off without settings"},
		{name: "Should accept a multi-line key", env: env(private, "com.example.web", "com.example.app"), options: 1},
		{
			name: "Should accept an escaped one-line key with one client ID",
			env:  env(strings.ReplaceAll(private, "\n", `\n`), "", "com.example.app"), options: 1,
		},
		{name: "Should refuse a key without a client ID", env: env(private, "", ""), wantErr: envAppleServicesID},
		{
			name: "Should refuse a client ID without a key",
			env:  map[string]string{envAppleBundleID: "com.example.app"}, wantErr: envAppleTeamID,
		},
		{name: "Should refuse a malformed key", env: env("secret", "", "com.example.app"), wantErr: envApplePrivateKey},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			options, err := loadApple(testEnv(tt.env))
			requireConfigError(t, err, tt.wantErr)
			if len(options) != tt.options {
				t.Fatalf("Apple options = %d, want %d", len(options), tt.options)
			}
		})
	}
}

func TestLoadMobileRedirects(t *testing.T) {
	t.Parallel()

	const refused = envMobileRedirects + " has an invalid redirect URI"
	for _, tt := range []struct {
		name, value string
		want        []string
		wantErr     string
	}{
		{name: "Should use the app link by default", want: []string{auth.DefaultMobileRedirectURI}},
		{
			name:  "Should read a list of app links",
			value: "https://app.example.test/auth/callback, https://beta.example.test/auth/callback",
			want:  []string{"https://app.example.test/auth/callback", "https://beta.example.test/auth/callback"},
		},
		{name: "Should refuse a private scheme", value: "compozy://auth/callback", wantErr: refused},
		{
			name:  "Should refuse a list with one plain HTTP link",
			value: "https://app.example.test/auth/callback,http://app.example.test/auth/callback", wantErr: refused,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			redirects, err := loadMobileRedirects(testEnv(map[string]string{envMobileRedirects: tt.value}))
			requireConfigError(t, err, tt.wantErr)
			if !slices.Equal(redirects, tt.want) {
				t.Fatalf("mobile redirects = %v, want %v", redirects, tt.want)
			}
		})
	}
}

// requireConfigError accepts no error for an empty fragment.
func requireConfigError(t *testing.T, err error, fragment string) {
	t.Helper()
	if fragment == "" {
		if err != nil {
			t.Fatal(err)
		}
		return
	}
	if err == nil || !strings.Contains(err.Error(), fragment) {
		t.Fatalf("configuration error = %v, want %q", err, fragment)
	}
	if strings.Contains(err.Error(), "PRIVATE KEY") || strings.Contains(err.Error(), "secret") {
		t.Fatal("the configuration error contains the private key")
	}
}
