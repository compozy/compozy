package testutil

import (
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"net/http"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/store/globaldb"
)

// RemoteRequestContext admits a device through the same scope checks as the remote router.
func RemoteRequestContext(t *testing.T, scopes ...remoteproto.Scope) context.Context {
	t.Helper()
	return remoteRequestContext(t, remoteproto.DeviceKindDesktop, scopes...)
}

// MobileRemoteRequestContext admits a phone, so the mobile operation gate applies.
func MobileRemoteRequestContext(t *testing.T, scopes ...remoteproto.Scope) context.Context {
	t.Helper()
	return remoteRequestContext(t, remoteproto.DeviceKindMobile, scopes...)
}

func remoteRequestContext(t *testing.T, kind remoteproto.DeviceKind, scopes ...remoteproto.Scope) context.Context {
	t.Helper()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("admit remote device: %v", err)
		}
	}
	now := time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)
	ctx := t.Context()
	sessions, identity, signer := remoteRequestSessions(t, now, must)
	device, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	must(err)
	jwk, err := remoteproto.NewPublicJWK(device.Public())
	must(err)
	jkt, err := jwk.Thumbprint()
	must(err)
	const deviceID = "dev_member"
	_, err = sessions.ApplySnapshot(ctx, remoteproto.SecuritySnapshot{
		AccountID: identity.AccountID, SecurityEpoch: 7, Linked: true,
		Devices: []remoteproto.SnapshotDevice{{
			DeviceID: deviceID, JKTs: []string{jkt}, Kind: kind, Scopes: scopes,
			Admin: slices.Contains(scopes, remoteproto.ScopeAdmin),
		}},
	})
	must(err)
	// Phones connect only through the hosted route.
	route, listener := remoteproto.RouteSSH, remotehost.ListenerTunnel
	if kind == remoteproto.DeviceKindMobile {
		route, listener = remoteproto.RouteCloud, remotehost.ListenerHosted
	}
	must(sessions.ApplyLease(ctx, remoteproto.EntitlementLease{
		ComputerID: identity.ComputerID, AccountID: identity.AccountID, Plan: "pro", Sequence: 1,
		AllowedRoutes: []remoteproto.RouteKind{remoteproto.RouteDirect, remoteproto.RouteSSH, remoteproto.RouteCloud},
		ValidUntil:    now.Add(remoteproto.LeaseTTL).Unix(), SecurityEpoch: 7,
	}))
	grant, err := signer.SignGrant(remoteproto.GrantClaims{
		Issuer:        remoteproto.CloudIssuer,
		AccountID:     identity.AccountID,
		Audience:      identity.ComputerID,
		Subject:       deviceID,
		Cnf:           remoteproto.Confirmation{JKT: jkt},
		JTI:           rand.Text(),
		SecurityEpoch: 7,
		IssuedAt:      now.Unix(),
		ExpiresAt:     now.Add(remoteproto.GrantTTL).Unix(),
		Route:         route,
		Scopes:        scopes,
	})
	must(err)
	proof := func(method, path, credential string) remotehost.DPoPProof {
		t.Helper()
		url := "https://compozy-remote" + path
		token, err := remoteproto.BuildDPoP(device, method, url, credential, now)
		must(err)
		return remotehost.DPoPProof{Token: token, Method: method, URL: url, Listener: listener}
	}
	mint, err := sessions.Mint(
		ctx,
		remotehost.MintInput{Grant: grant, Proof: proof(http.MethodPost, remotehost.SessionPath, "")},
	)
	must(err)
	principal, err := sessions.Authenticate(
		ctx,
		mint.Credential,
		proof(http.MethodGet, "/api/sessions", mint.Credential),
		now,
	)
	must(err)
	requestCtx, release, err := sessions.BeginRequest(ctx, principal, false)
	must(err)
	t.Cleanup(release)
	return requestCtx
}

func remoteRequestSessions(
	t *testing.T, now time.Time, must func(error),
) (*remotehost.Sessions, remotehost.Identity, *remoteproto.Signer) {
	t.Helper()
	ctx := t.Context()
	db, err := globaldb.OpenGlobalDB(ctx, filepath.Join(t.TempDir(), "compozy.db"))
	must(err)
	t.Cleanup(func() {
		if err := db.Close(context.Background()); err != nil {
			t.Errorf("close remote database: %v", err)
		}
	})
	identity := remotehost.Identity{
		ComputerID:      "cmp_fixture",
		AccountID:       "acc_fixture",
		LinkedAt:        now,
		TLSLeafNotAfter: now.Add(time.Hour),
	}
	must(db.SaveRemoteIdentity(ctx, identity))
	_, key, err := ed25519.GenerateKey(rand.Reader)
	must(err)
	signer, err := remoteproto.NewSigner("fixture", key)
	must(err)
	verifier, err := remoteproto.NewJWSVerifier(remoteproto.CloudIssuer, remoteproto.JWKS{
		Keys: []remoteproto.JWK{signer.PublicJWK()},
	}, nil)
	must(err)
	sessions, err := remotehost.NewSessions(
		ctx,
		db,
		identity,
		verifier,
		remotehost.SessionOptions{Now: func() time.Time { return now }},
	)
	must(err)
	return sessions, identity, signer
}
