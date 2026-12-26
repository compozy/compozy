// SPDX-License-Identifier: FSL-1.1-MIT

package main

import (
	"fmt"
	"net/netip"
	"net/url"
	"strings"

	"github.com/Masterminds/semver/v3"

	"github.com/compozy/compozy/internal/cloud/auth"
	"github.com/compozy/compozy/internal/remoteproto"
)

const (
	envAppleTeamID      = "COMPOZY_CLOUD_APPLE_TEAM_ID"
	envAppleKeyID       = "COMPOZY_CLOUD_APPLE_KEY_ID"
	envApplePrivateKey  = "COMPOZY_CLOUD_APPLE_PRIVATE_KEY" // #nosec G101 -- environment variable name.
	envAppleServicesID  = "COMPOZY_CLOUD_APPLE_SERVICES_ID"
	envAppleBundleID    = "COMPOZY_CLOUD_APPLE_BUNDLE_ID"
	envMobileMinVersion = "COMPOZY_CLOUD_MOBILE_MIN_VERSION"
	envMobileRedirects  = "COMPOZY_CLOUD_MOBILE_REDIRECT_URIS"

	envGoogleAuthorize = "COMPOZY_CLOUD_GOOGLE_AUTHORIZE_URL"
	envGoogleToken     = "COMPOZY_CLOUD_GOOGLE_TOKEN_URL" // #nosec G101 -- environment variable name.
	envGoogleJWKS      = "COMPOZY_CLOUD_GOOGLE_JWKS_URL"
)

// loadGoogleEndpoints reads the fixture OIDC server of a non-production cloud. The production
// issuer refuses every override, so nobody can replace the Google identity check of real accounts.
func loadGoogleEndpoints(getenv func(string) string, issuer string) ([]auth.OAuthOption, error) {
	names := [...]string{envGoogleAuthorize, envGoogleToken, envGoogleJWKS}
	var values [len(names)]string
	configured := 0
	for i, name := range names {
		values[i] = strings.TrimSpace(getenv(name))
		if values[i] != "" {
			configured++
		}
	}
	if configured == 0 {
		return nil, nil
	}
	if issuer == remoteproto.CloudIssuer {
		return nil, fmt.Errorf("%s, %s, and %s are not allowed with the production issuer",
			envGoogleAuthorize, envGoogleToken, envGoogleJWKS)
	}
	for i, name := range names {
		if !validProviderEndpoint(values[i]) {
			return nil, fmt.Errorf("%s must be an HTTPS URL, or an HTTP loopback URL", name)
		}
	}
	return []auth.OAuthOption{auth.WithGoogleEndpoints(auth.GoogleEndpoints{
		Authorize: values[0], Token: values[1], JWKS: values[2],
	})}, nil
}

func validProviderEndpoint(endpoint string) bool {
	parsed, err := url.Parse(endpoint)
	if err != nil || parsed.Hostname() == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return false
	}
	if parsed.Scheme == "http" {
		address, err := netip.ParseAddr(parsed.Hostname())
		return parsed.Hostname() == "localhost" || err == nil && address.IsLoopback()
	}
	return parsed.Scheme == "https"
}

// loadApple reads Sign in with Apple. It is optional: with no Apple key set, Apple stays off.
// With any key set, the team, key, private key, and at least one client ID are required.
func loadApple(getenv func(string) string) ([]auth.OAuthOption, error) {
	team, keyID := strings.TrimSpace(getenv(envAppleTeamID)), strings.TrimSpace(getenv(envAppleKeyID))
	pem := strings.ReplaceAll(strings.TrimSpace(getenv(envApplePrivateKey)), `\n`, "\n")
	services, bundle := strings.TrimSpace(getenv(envAppleServicesID)), strings.TrimSpace(getenv(envAppleBundleID))
	if team == "" && keyID == "" && pem == "" && services == "" && bundle == "" {
		return nil, nil
	}
	if team == "" || keyID == "" || pem == "" || (services == "" && bundle == "") {
		return nil, fmt.Errorf("sign in with Apple requires %s, %s, %s, and %s or %s",
			envAppleTeamID, envAppleKeyID, envApplePrivateKey, envAppleServicesID, envAppleBundleID)
	}
	key, err := auth.ParseApplePrivateKey(pem)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", envApplePrivateKey, err)
	}
	return []auth.OAuthOption{auth.WithApple(auth.AppleConfig{
		TeamID: team, KeyID: keyID, ServicesID: services, BundleID: bundle, PrivateKey: key,
	})}, nil
}

// loadMobileMinVersion accepts a store version only. An empty setting keeps the gate off.
func loadMobileMinVersion(getenv func(string) string) (*semver.Version, error) {
	value := strings.TrimSpace(getenv(envMobileMinVersion))
	if value == "" {
		return nil, nil
	}
	version, err := semver.StrictNewVersion(value)
	if err != nil || version.Prerelease() != "" || version.Metadata() != "" {
		return nil, fmt.Errorf("%s must be a release version such as 1.0.0", envMobileMinVersion)
	}
	return version, nil
}

// loadMobileRedirects reads the comma-separated app redirect URIs. The default is the app link.
func loadMobileRedirects(getenv func(string) string) ([]string, error) {
	raw := strings.TrimSpace(getenv(envMobileRedirects))
	if raw == "" {
		return []string{auth.DefaultMobileRedirectURI}, nil
	}
	var redirects []string
	for item := range strings.SplitSeq(raw, ",") {
		redirect := strings.TrimSpace(item)
		if !validMobileRedirect(redirect) {
			return nil, fmt.Errorf("%s has an invalid redirect URI", envMobileRedirects)
		}
		redirects = append(redirects, redirect)
	}
	return redirects, nil
}

// validMobileRedirect accepts an HTTPS app link only. Another app can claim a private scheme.
func validMobileRedirect(redirect string) bool {
	parsed, err := url.Parse(redirect)
	return err == nil && parsed.Scheme == "https" && parsed.Hostname() != "" && parsed.User == nil &&
		parsed.Fragment == "" && parsed.RawQuery == ""
}
