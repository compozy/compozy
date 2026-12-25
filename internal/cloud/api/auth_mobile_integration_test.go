// SPDX-License-Identifier: FSL-1.1-MIT

//go:build integration

package api_test

import (
	"cmp"
	"context"
	"crypto/ecdsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/compozy/compozy/internal/cloud"
	"github.com/compozy/compozy/internal/cloud/auth"
	"github.com/compozy/compozy/internal/cloud/billing"
	"github.com/compozy/compozy/internal/cloud/control"
	"github.com/compozy/compozy/internal/cloud/store"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/testutil/remotetest"
)

const (
	mobileAuthorizePath = "/v1/mobile/authorize"
	mobileTokenPath     = "/v1/mobile/token"
	mobileReauthPath    = "/v1/mobile/reauth"
	mobileEmailCodePath = "/v1/mobile/reauth/email-code"
	mobileApplePath     = "/v1/mobile/sign-in/apple"
	appleCallbackPath   = "/v1/auth/callback/apple"
	appleCallbackCookie = "__Host-compozy_apple"
)

func TestCloudMobileSignIn(t *testing.T) {
	t.Parallel()

	t.Run("Should store a mobile attempt and refuse a malformed one (UT-001, UT-002)", func(t *testing.T) {
		t.Parallel()
		f := newAuthFixture(t)
		attempt := f.beginMobile(t, auth.GitHub, remoteproto.MobilePurposeEnroll)
		location := attempt.redirect.Header.Get("Location")
		query := redirectQuery(t, attempt.redirect)
		if !strings.HasPrefix(location, f.provider.Origin+"/github/authorize?") ||
			query.Get("redirect_uri") != authOrigin+"/v1/auth/callback/github" ||
			query.Get("state") == "" || query.Get("state") == attempt.state {
			t.Fatal("mobile authorize did not redirect to GitHub with the fixed callback and its own state")
		}
		const mobileAttempts = `SELECT count(*) FROM cloud_oauth_attempts WHERE cookie_sha256 IS NULL
			AND device_code_sha256 IS NULL AND browser_request IS NULL AND mobile_purpose = 'enroll'
			AND mobile_redirect_uri = 'https://app.compozy.com/auth/callback'`
		assertAuthRow(t, f, mobileAttempts, 1)
		for _, invalid := range []struct{ field, value, code string }{
			{"redirect_uri", "compozy://x", "invalid_redirect_uri"},
			{"redirect_uri", "https://app.compozy.com/other", "invalid_redirect_uri"},
			{"provider", "gitlab", "invalid_request"},
			{"purpose", "admin", "invalid_request"},
			{"code_challenge_method", "plain", "invalid_request"},
			{"code_challenge", "short", "invalid_request"},
		} {
			form := mobileAuthorizeForm(auth.GitHub, remoteproto.MobilePurposeEnroll, auth.Secret(), auth.Secret())
			form.Set(invalid.field, invalid.value)
			f.request(t, http.MethodGet, mobileAuthorizePath+"?"+form.Encode(), nil).
				expect(t, http.StatusBadRequest, invalid.code)
		}
		assertAuthRow(t, f, "SELECT count(*) FROM cloud_oauth_attempts", 1)
	})

	t.Run("Should enroll each phone once and reuse the account (UT-003, IT-001, IT-002)", func(t *testing.T) {
		t.Parallel()
		f := newAuthFixture(t)
		owner := remotetest.ProviderProfile{Email: "phone@example.test", Verified: true}
		attempt := f.beginMobile(t, auth.GitHub, remoteproto.MobilePurposeEnroll)
		key, jwk := newDeviceKey(t)
		request := attempt.tokenRequest(f.mobileCode(t, attempt, owner), jwk)
		first := newMobilePhone(t, f.redeemMobile(t, request, key), key)
		f.redeemMobile(t, request, key).expect(t, http.StatusBadRequest, "invalid_grant")
		assertAuthRow(t, f, "SELECT count(*) FROM devices", 1)

		second := f.enrollMobile(t, auth.GitHub, owner)
		if second.account != first.account || second.id == first.id {
			t.Fatal("a repeat GitHub sign-in did not reuse the account with a second device")
		}
		assertAuthRow(t, f, "SELECT count(*) FROM accounts", 1)
		assertAuthRow(t, f, "SELECT count(*) FROM devices WHERE kind = 'mobile' AND NOT admin", 2)

		reply := remoteCloudRequest(t, f, second.remoteTestDevice, http.MethodGet, second.path(), nil)
		reply.expect(t, http.StatusOK, string(second.id))
		device := authJSON[remoteproto.AccountDevice](t, reply)
		if device.Kind != string(remoteproto.DeviceKindMobile) || device.Admin || !device.ThisDevice ||
			device.Platform != remoteproto.MobilePlatformAndroid || device.Model != "Pixel 11" {
			t.Fatalf("enrolled phone = %+v", device)
		}

		reauth := f.beginMobile(t, auth.GitHub, remoteproto.MobilePurposeReauth)
		freshKey, freshJWK := newDeviceKey(t)
		f.redeemMobile(t, reauth.tokenRequest(f.mobileCode(t, reauth, owner), freshJWK), freshKey).
			expect(t, http.StatusBadRequest, "invalid_grant")

		// A wrong verifier also ends the code.
		stolen := f.beginMobile(t, auth.GitHub, remoteproto.MobilePurposeEnroll)
		valid := stolen.tokenRequest(f.mobileCode(t, stolen, owner), freshJWK)
		wrong := valid
		wrong.CodeVerifier = auth.Secret()
		f.redeemMobile(t, wrong, freshKey).expect(t, http.StatusBadRequest, "invalid_grant")
		f.redeemMobile(t, valid, freshKey).expect(t, http.StatusBadRequest, "invalid_grant")
		assertAuthRow(t, f, "SELECT count(*) FROM devices", 2)
	})

	t.Run("Should refuse an expired code", func(t *testing.T) {
		t.Parallel()
		f := newAuthFixture(t)
		attempt := f.beginMobile(t, auth.Google, remoteproto.MobilePurposeEnroll)
		key, jwk := newDeviceKey(t)
		code := f.mobileCode(t, attempt, googleOwner())
		f.clock.Advance(2 * time.Minute)
		f.redeemMobile(t, attempt.tokenRequest(code, jwk), key).expect(t, http.StatusBadRequest, "invalid_grant")
		assertAuthRow(t, f, "SELECT count(*) FROM devices", 0)
	})

	t.Run("Should enroll no device for a suspended account (IT-003)", func(t *testing.T) {
		t.Parallel()
		f := newAuthFixture(t)
		attempt := f.beginMobile(t, auth.Google, remoteproto.MobilePurposeEnroll)
		key, jwk := newDeviceKey(t)
		code := f.mobileCode(t, attempt, googleOwner())
		f.db.Exec(t, "UPDATE %s.accounts SET state = 'suspended', suspended_at = $1", f.clock.Now())
		f.redeemMobile(t, attempt.tokenRequest(code, jwk), key).
			expect(t, http.StatusForbidden, "account_suspended")
		assertAuthRow(t, f, "SELECT count(*) FROM devices", 0)

		again := f.beginMobile(t, auth.Google, remoteproto.MobilePurposeEnroll)
		if got := f.completeMobile(
			t,
			again,
			googleOwner(),
		); got.Get("error") != "account_suspended" ||
			got.Has("code") {
			t.Fatalf("app redirect error = %q, want account_suspended and no code", got.Get("error"))
		}
	})

	t.Run("Should keep admin away from phones through every enrollment (UT-008, IT-009)", func(t *testing.T) {
		t.Parallel()
		f := newAuthFixture(t)
		const admins = "SELECT count(*) FROM devices WHERE admin"
		profile := providerProfile{subject: "G1", email: "owner@example.test", verified: true}
		phone := f.enrollMobile(t, auth.Google, googleOwner())
		assertAuthRow(t, f, admins, 0)

		// The phone does not count as the first device, so the first desktop becomes admin.
		key, jwk := newDeviceKey(t)
		if !f.enroll(t, newEnrollment(t, f, auth.Google, profile, false), key, enrollInput(jwk)).Admin {
			t.Fatal("the first desktop after a phone did not become admin")
		}

		phoneJWK, err := remoteproto.NewPublicJWK(phone.signer.Public())
		if err != nil {
			t.Fatal(err)
		}
		repeat := f.beginMobile(t, auth.Google, remoteproto.MobilePurposeEnroll)
		f.redeemMobile(t, repeat.tokenRequest(f.mobileCode(t, repeat, googleOwner()), phoneJWK), phone.signer).
			expect(t, http.StatusConflict, "device_key_revoked")
		token := newEnrollment(t, f, auth.Google, profile, false)
		f.deviceRequest(t, http.MethodPost, enrollPath, token.EnrollmentToken, phone.signer, enrollInput(phoneJWK)).
			expect(t, http.StatusConflict, "device_key_revoked")
		assertAuthRow(t, f, "SELECT count(*) FROM devices", 2)

		// With no admin left, a phone sign-in recovers nothing and a fresh desktop sign-in recovers admin.
		f.db.Exec(t, "UPDATE %s.devices SET admin = false")
		f.enrollMobile(t, auth.Google, googleOwner())
		assertAuthRow(t, f, admins, 0)
		profile.authTime = new(f.clock.Now())
		key, jwk = newDeviceKey(t)
		if !f.enroll(t, newEnrollment(t, f, auth.Google, profile, true), key, enrollInput(jwk)).Admin {
			t.Fatal("a fresh desktop sign-in did not recover admin")
		}
		assertAuthRow(t, f, "SELECT count(*) FROM devices WHERE admin AND kind = 'mobile'", 0)
	})
}

func TestCloudAppleSignIn(t *testing.T) {
	t.Parallel()

	t.Run("Should enroll from a native token with a relay email and link no account (UT-004)", func(t *testing.T) {
		t.Parallel()
		f := newAuthFixture(t)
		other := f.beginMobile(t, auth.GitHub, remoteproto.MobilePurposeEnroll)
		f.mobileCode(t, other, remotetest.ProviderProfile{Email: "owner@example.test", Verified: true})
		phone, used := f.enrollApple(t, appleOwner())
		assertAuthRow(t, f, `SELECT count(*) FROM identities i JOIN accounts a ON a.id = i.account_id
			WHERE i.provider = 'apple' AND i.subject = 'A1' AND i.email = 'owner@privaterelay.appleid.com'
			AND a.name = 'Ana Lima' AND a.first_sign_in_provider = 'apple'`, 1)
		assertAuthRow(t, f, "SELECT count(*) FROM accounts", 2)

		again, _ := f.enrollApple(t, appleOwner())
		if again.account != phone.account || again.id == phone.id {
			t.Fatal("a repeat Apple sign-in did not reuse the account with a second device")
		}
		f.refreshMobile(t, phone)

		wrongNonce := f.appleNative(t, appleOwner())
		wrongNonce.Nonce = auth.Secret()
		webAudience := appleOwner()
		webAudience.Audience = remotetest.AppleServicesID
		for _, request := range []remoteproto.AppleSignInRequest{wrongNonce, f.appleNative(t, webAudience), used} {
			key, jwk := newDeviceKey(t)
			f.signInApple(t, request, key, jwk).expect(t, http.StatusUnauthorized, "apple_token_invalid")
		}
		assertAuthRow(t, f, "SELECT count(*) FROM devices", 2)
	})

	t.Run("Should finish browser and desktop sign-in through the form post (IT-025)", func(t *testing.T) {
		// The mobile web flow of IT-025 is in the Apple web re-authentication test.
		t.Parallel()
		f := newAuthFixture(t)
		grant := f.startGrant(t, auth.Apple)
		lax := f.openActivation(t, grant, auth.Apple)
		begin := f.continueGrant(t, grant, auth.Apple, lax, false)
		form := f.provider.AppleCallback(t, redirectQuery(t, begin), appleOwner())
		// Browsers do not send the Lax cookie on Apple's cross-site POST.
		f.request(t, http.MethodPost, appleCallbackPath, form).
			expect(t, http.StatusBadRequest, "sign_in_state_invalid")
		f.request(t, http.MethodPost, appleCallbackPath, form, appleCookie(t, begin)).
			expect(t, http.StatusOK, "Return to CompozyOS.")
		account := f.redeem(t, grant)

		seedBrowserComputer(t, f, account.AccountID)
		request := browserForm(t)
		request.Set("provider", auth.Apple)
		page := f.request(t, http.MethodGet, browserAuthorizePath+"?"+request.Encode(), nil)
		assertTurnstileFailure(t, page)
		request.Set("cf-turnstile-response", "pass-browser_authorize")
		begin = f.request(t, http.MethodPost, browserAuthorizePath, request, page.cookie(t, activationCookie))
		begin.expect(t, http.StatusSeeOther, "")
		form = f.provider.AppleCallback(t, redirectQuery(t, begin), appleOwner())
		f.request(t, http.MethodPost, appleCallbackPath, form).
			expect(t, http.StatusBadRequest, "sign_in_state_invalid")
		reply := f.request(t, http.MethodPost, appleCallbackPath, form, appleCookie(t, begin))
		assertBrowserRedirect(t, reply, request.Get("state"), "code")
		assertAuthRow(t, f, "SELECT count(*) FROM accounts", 1)
		assertAuthRow(t, f, "SELECT count(*) FROM provider_credentials WHERE provider = 'apple'", 1)
	})

	t.Run("Should accept a known Apple key for one day while Apple publishes no keys", func(t *testing.T) {
		t.Parallel()
		f := newAuthFixture(t)
		f.enrollApple(t, appleOwner())
		f.provider.HideKeys(true)
		f.clock.Advance(23 * time.Hour)
		f.enrollApple(t, appleOwner())
		f.clock.Advance(time.Hour)
		key, jwk := newDeviceKey(t)
		f.signInApple(t, f.appleNative(t, appleOwner()), key, jwk).
			expect(t, http.StatusBadGateway, "sign_in_provider_failed")
		f.provider.HideKeys(false)
		f.clock.Advance(time.Minute)
		f.enrollApple(t, appleOwner())
	})

	t.Run("Should offer Apple on no sign-in page while the cloud has no Apple key", func(t *testing.T) {
		t.Parallel()
		f := newAuthFixtureWithReplica(
			t,
			func(t *testing.T, cfg cloud.Config, register func(*cloud.App)) *remotetest.Replica {
				t.Helper()
				oauth, err := auth.NewOAuth(
					auth.OAuthClient{ID: googleClient, Secret: "google-secret"},
					auth.OAuthClient{ID: "github-client", Secret: "github-secret"},
				)
				if err != nil {
					t.Fatal(err)
				}
				cfg.Auth.OAuth = oauth
				return remotetest.StartReplica(t, cfg, register)
			},
		)
		grant := f.startGrant(t, "")
		pages := map[string]int{"/billing/upgrade": http.StatusOK}
		// A link can still select Apple after an operator turns it off.
		for _, provider := range []string{"", auth.Apple} {
			pages[activationURL(grant.UserCode, provider, false)] = http.StatusOK
			request := browserForm(t)
			request.Set("provider", provider)
			pages[browserAuthorizePath+"?"+request.Encode()] = http.StatusBadRequest
		}
		for path, status := range pages {
			page := f.request(t, http.MethodGet, path, nil)
			page.expect(t, status, `value="google"`)
			page.expect(t, status, `value="github"`)
			if strings.Contains(string(page.body), `value="apple"`) {
				t.Errorf("%s offers Apple", path)
			}
		}
		f.request(t, http.MethodPost, deviceFlowPath, remoteproto.DeviceFlowRequest{
			Provider: auth.Apple, InstallationID: testInstallation, ClientName: "MacBook Pro", ClientPlatform: "macOS",
		}).expect(t, http.StatusBadRequest, "invalid_request")
	})
}

// A fresh re-authentication is the only thing that lets a phone delete its account (Invariant 9).
func TestCloudMobileReauth(t *testing.T) {
	t.Parallel()

	t.Run("Should bound Google logins and the deletion window (UT-005, UT-009, IT-004)", func(t *testing.T) {
		t.Parallel()
		f := newAuthFixture(t)
		phone := f.enrollMobile(t, auth.Google, googleOwner())
		f.deleteAccount(t, phone, googleOwner().Email).expect(t, http.StatusForbidden, "fresh_auth_required")

		attempt := f.beginMobile(t, auth.Google, remoteproto.MobilePurposeReauth)
		query := redirectQuery(t, attempt.redirect)
		if query.Get("prompt") != "login" || query.Get("max_age") != "0" {
			t.Fatal("Google re-authentication did not force a new login")
		}
		f.redeemReauth(t, phone, attempt, googleOwner()).expect(t, http.StatusForbidden, "fresh_auth_required")
		f.reauthMobile(t, phone, auth.Google, f.loginAged(googleOwner(), 61*time.Second)).
			expect(t, http.StatusForbidden, "fresh_auth_required")
		assertReauth(t, f, 0)
		f.reauthMobile(t, phone, auth.Google, f.loginAged(googleOwner(), time.Minute)).
			expect(t, http.StatusNoContent, "")
		assertReauth(t, f, 1)

		f.clock.Advance(control.MobileFreshAuthWindow + time.Second)
		f.deleteAccount(t, phone, googleOwner().Email).expect(t, http.StatusForbidden, "fresh_auth_required")
		phone = f.refreshMobile(t, phone)
		f.reauthMobile(t, phone, auth.Google, f.loginAged(googleOwner(), 0)).expect(t, http.StatusNoContent, "")
		f.clock.Advance(control.MobileFreshAuthWindow)
		f.deleteAccount(t, phone, "other@example.test").expect(t, http.StatusBadRequest, "confirm_email_mismatch")
		assertReauth(t, f, 1)
		f.deleteAccount(t, phone, googleOwner().Email).expect(t, http.StatusAccepted, `"state":"deleting"`)
	})

	t.Run("Should refuse a proof that is not of the phone's account (UT-009)", func(t *testing.T) {
		t.Parallel()
		f := newAuthFixture(t)
		phone := f.enrollMobile(t, auth.Google, googleOwner())
		enroll := f.beginMobile(t, auth.Google, remoteproto.MobilePurposeEnroll)
		f.redeemReauth(t, phone, enroll, f.loginAged(googleOwner(), 0)).
			expect(t, http.StatusBadRequest, "invalid_grant")

		member := remotetest.ProviderProfile{Subject: "G2", Email: "member@example.test", Verified: true}
		f.mobileCode(t, f.beginMobile(t, auth.Google, remoteproto.MobilePurposeEnroll), member)
		stranger := remotetest.ProviderProfile{Subject: "G3", Email: "stranger@example.test", Verified: true}
		for _, profile := range []remotetest.ProviderProfile{member, stranger} {
			f.reauthMobile(t, phone, auth.Google, f.loginAged(profile, 0)).
				expect(t, http.StatusForbidden, "reauth_account_mismatch")
		}
		assertAuthRow(t, f, "SELECT count(*) FROM accounts", 2)
		assertReauth(t, f, 0)

		profile := providerProfile{subject: "G1", email: googleOwner().Email, verified: true}
		key, jwk := newDeviceKey(t)
		token := newEnrollment(t, f, auth.Google, profile, false)
		desktop := f.enroll(t, token, key, enrollInput(jwk))
		remoteCloudRequest(t, f, remoteTestDevice{key, desktop.AccessToken, desktop.DeviceID, token.AccountID},
			http.MethodPost, mobileReauthPath, remoteproto.MobileReauthRequest{}).
			expect(t, http.StatusForbidden, "operation_not_allowed_for_device_kind")
	})

	t.Run("Should need the email code after a GitHub login (UT-009, IT-004)", func(t *testing.T) {
		t.Parallel()
		f, resend := newAccountEmailFixture(t, false)
		codes := reauthMailCodes(resend)
		owner := remotetest.ProviderProfile{Email: "phone@example.test", Verified: true}
		phone := f.enrollMobile(t, auth.GitHub, owner)
		requestCode := func() string {
			t.Helper()
			f.clock.Advance(time.Second)
			reply := f.reauthMobile(t, phone, auth.GitHub, owner)
			reply.expect(t, http.StatusAccepted, "email_code")
			next := authJSON[remoteproto.MobileReauthNext](t, reply)
			if next.Next != remoteproto.MobileReauthNextEmailCode || next.SentTo != "p•••@example.test" {
				t.Fatalf("next re-authentication step = %+v", next)
			}
			select {
			case code := <-codes:
				if code == "" {
					t.Fatal("the email has no 6-digit code")
				}
				return code
			default:
				t.Fatal("the code email was not sent before the reply")
				return ""
			}
		}
		sendCode := func(code string) authReply {
			t.Helper()
			return remoteCloudRequest(t, f, phone.remoteTestDevice, http.MethodPost, mobileEmailCodePath,
				remoteproto.MobileEmailCodeRequest{Code: code})
		}

		code := requestCode()
		assertReauth(t, f, 0)
		wrong := "000000"
		if code == wrong {
			wrong = "000001"
		}
		for range 5 {
			sendCode(wrong).expect(t, http.StatusForbidden, "fresh_auth_required")
		}
		sendCode(code).expect(t, http.StatusForbidden, "fresh_auth_required")
		assertAuthRow(t, f, "SELECT count(*) FROM reauth_email_codes", 0)

		code = requestCode()
		f.clock.Advance(10 * time.Minute)
		sendCode(code).expect(t, http.StatusForbidden, "fresh_auth_required")
		assertReauth(t, f, 0)

		phone = f.refreshMobile(t, phone)
		code = requestCode()
		sendCode(code).expect(t, http.StatusNoContent, "")
		sendCode(code).expect(t, http.StatusForbidden, "fresh_auth_required")
		assertReauth(t, f, 1)
		f.deleteAccount(t, phone, owner.Email).expect(t, http.StatusAccepted, `"state":"deleting"`)
	})

	t.Run("Should bound the posted Apple token on the web flow (UT-009, IT-004, IT-025)", func(t *testing.T) {
		t.Parallel()
		f := newAuthFixture(t)
		phone := f.enrollMobile(t, auth.Apple, appleOwner())
		// The code exchange always returns a new token, so only the posted token can be old.
		old := appleOwner()
		old.IssuedAt = new(f.clock.Now().Add(-61 * time.Second))
		for _, profile := range []remotetest.ProviderProfile{old, f.loginAged(appleOwner(), 61*time.Second)} {
			f.reauthMobile(t, phone, auth.Apple, profile).expect(t, http.StatusForbidden, "fresh_auth_required")
		}
		forged := appleOwner()
		forged.Nonce = auth.Secret()
		attempt := f.beginMobile(t, auth.Apple, remoteproto.MobilePurposeReauth)
		if got := f.completeMobile(t, attempt, forged); got.Get("error") != "apple_token_invalid" || got.Has("code") {
			t.Fatalf("app redirect error = %q, want apple_token_invalid and no code", got.Get("error"))
		}
		assertReauth(t, f, 0)
		old.IssuedAt = new(f.clock.Now().Add(-time.Minute))
		f.reauthMobile(t, phone, auth.Apple, old).expect(t, http.StatusNoContent, "")
		assertReauth(t, f, 1)
		f.deleteAccount(t, phone, appleOwner().Email).expect(t, http.StatusAccepted, `"state":"deleting"`)
	})

	t.Run("Should bound the native Apple token and need no email (UT-009)", func(t *testing.T) {
		t.Parallel()
		f := newAuthFixture(t)
		phone, _ := f.enrollApple(t, appleOwner())
		// The app requests no scope for a re-authentication, so Apple sends no email.
		proof := remotetest.ProviderProfile{Subject: appleOwner().Subject}
		proof.IssuedAt = new(f.clock.Now().Add(-61 * time.Second))
		f.reauthApple(t, phone, proof).expect(t, http.StatusForbidden, "fresh_auth_required")
		f.reauthApple(t, phone, f.loginAged(remotetest.ProviderProfile{Subject: appleOwner().Subject}, 61*time.Second)).
			expect(t, http.StatusForbidden, "fresh_auth_required")
		f.reauthApple(t, phone, remotetest.ProviderProfile{Subject: "A2"}).
			expect(t, http.StatusForbidden, "reauth_account_mismatch")
		assertReauth(t, f, 0)
		proof.IssuedAt = new(f.clock.Now().Add(-time.Minute))
		f.reauthApple(t, phone, proof).expect(t, http.StatusNoContent, "")
		assertReauth(t, f, 1)
	})
}

func TestCloudMobileRevoke(t *testing.T) {
	t.Parallel()

	t.Run("Should let a phone revoke phones only and drop their push rows (IT-006)", func(t *testing.T) {
		// Decision D6 and Invariant 17.
		t.Parallel()
		f := newAuthFixture(t)
		desktop := newBillingDevice(t, f, "owner@example.test")
		owner := remotetest.ProviderProfile{Subject: "owner@example.test", Email: "owner@example.test", Verified: true}
		leaving, kept, lost := f.enrollMobile(t, auth.Google, owner), f.enrollMobile(t, auth.Google, owner),
			f.enrollMobile(t, auth.Google, owner)
		f.seedPushRows(t, leaving, kept, lost)
		revoke := func(caller mobilePhone, path string) authReply {
			t.Helper()
			return remoteCloudRequest(t, f, caller.remoteTestDevice, http.MethodDelete, path, nil)
		}
		const revoked = `SELECT count(*) FROM devices d JOIN device_keys k ON k.device_id = d.id
			JOIN device_sessions s ON s.device_id = d.id WHERE d.revoked_at IS NOT NULL AND k.state = 'revoked'
			AND s.revoked_at IS NOT NULL AND NOT EXISTS (
				SELECT 1 FROM push_registrations p WHERE p.device_id = d.id
			)`

		revoke(leaving, leaving.path()).expect(t, http.StatusNoContent, "")
		assertAuthRow(t, f, revoked, 1)
		assertAuthRow(t, f, "SELECT count(*) FROM push_registrations", 2)
		assertAuthRow(t, f, waitingPushAlerts, 2)
		f.deviceRequest(t, http.MethodPost, refreshPath, leaving.refresh, leaving.signer, nil).
			expect(t, http.StatusUnauthorized, `"reason":"device_revoked"`)

		revoke(kept, lost.path()).expect(t, http.StatusNoContent, "")
		assertAuthRow(t, f, revoked, 2)
		revoke(kept, "/v1/devices/"+string(desktop.id)).
			expect(t, http.StatusForbidden, "device_kind_not_allowed")
		assertAuthRow(t, f, "SELECT count(*) FROM devices WHERE revoked_at IS NULL", 2)
		assertAuthRow(t, f, "SELECT count(*) FROM push_registrations", 1)
		assertAuthRow(t, f, waitingPushAlerts, 1)
		assertAuthRow(t, f, `SELECT count(*) FROM push_outbox
			WHERE state = 'dropped' AND reason = 'device_revoked' AND terminal_at IS NOT NULL`, 2)
	})

	for _, test := range []struct {
		name string
		end  func(*testing.T, adminFixture, mobilePhone)
	}{
		{"Should drop the push rows of a phone that signs out", func(t *testing.T, f adminFixture, phone mobilePhone) {
			t.Helper()
			f.deviceRequest(t, http.MethodPost, logoutPath, phone.refresh, phone.signer, nil).
				expect(t, http.StatusNoContent, "")
		}},
		{"Should drop the push rows of a phone after refresh reuse", func(
			t *testing.T, f adminFixture, phone mobilePhone,
		) {
			t.Helper()
			f.refreshMobile(t, phone)
			f.clock.Advance(2 * time.Minute)
			f.deviceRequest(t, http.MethodPost, refreshPath, phone.refresh, phone.signer, nil).
				expect(t, http.StatusUnauthorized, `"reason":"session_invalid"`)
		}},
		{"Should drop the push rows of a phone after an operator revokes its session", func(
			t *testing.T, f adminFixture, phone mobilePhone,
		) {
			t.Helper()
			var session string
			if err := f.conn.QueryRow(t.Context(), "SELECT id FROM device_sessions WHERE device_id = $1",
				string(phone.id)).Scan(&session); err != nil {
				t.Fatal(err)
			}
			f.action(t, url.Values{"account_id": {phone.account}, "target": {session}}, "revoke-session",
				"device_session_revoked")
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			f := newAdminFixture(t, nil)
			owner := remotetest.ProviderProfile{
				Subject: "owner@example.test", Email: "owner@example.test", Verified: true,
			}
			leaving, kept, silent := f.enrollMobile(t, auth.Google, owner), f.enrollMobile(t, auth.Google, owner),
				f.enrollMobile(t, auth.Google, owner)
			f.seedPushRows(t, leaving, kept)
			assertSnapshotPhones(t, f.authFixture, leaving, kept, silent)
			epoch := readSecurityEpoch(t, f.authFixture, leaving.account)

			test.end(t, f, leaving)
			assertAuthRow(t, f.authFixture, "SELECT count(*) FROM devices WHERE revoked_at IS NULL", 3)
			assertAuthRow(t, f.authFixture, `SELECT count(*) FROM push_registrations p
				JOIN device_sessions s ON s.device_id = p.device_id AND s.revoked_at IS NULL`, 1)
			assertAuthRow(t, f.authFixture, "SELECT count(*) FROM push_registrations", 1)
			assertAuthRow(t, f.authFixture, waitingPushAlerts, 1)
			assertAuthRow(t, f.authFixture, `SELECT count(*) FROM push_outbox
				WHERE state = 'dropped' AND reason = 'not_registered' AND terminal_at IS NOT NULL`, 1)
			if next := readSecurityEpoch(t, f.authFixture, leaving.account); next != epoch+1 {
				t.Fatalf("security epoch = %d, want %d without the attestation of the phone", next, epoch+1)
			}
			assertSnapshotPhones(t, f.authFixture, kept, silent)

			// A computer drops the connections of a phone that a newer snapshot omits. A phone that never
			// registered for push must lose its access too.
			test.end(t, f, silent)
			if next := readSecurityEpoch(t, f.authFixture, leaving.account); next != epoch+2 {
				t.Fatalf("security epoch = %d, want %d without the phone that has no push registration", next, epoch+2)
			}
			assertSnapshotPhones(t, f.authFixture, kept)
		})
	}
}

func TestCloudMobileDeletion(t *testing.T) {
	t.Parallel()

	t.Run("Should retry the Apple revocation before it removes the identity (IT-005)", func(t *testing.T) {
		t.Parallel()
		f := newAuthFixture(t)
		phone, request := f.enrollApple(t, appleOwner())
		f.seedPushRows(t, phone)
		f.db.Exec(t, "UPDATE %s.devices SET last_fresh_auth_at = $1", f.clock.Now())
		f.provider.FailAppleRevokes(1)
		f.deleteAccount(t, phone, appleOwner().Email).expect(t, http.StatusAccepted, `"state":"deleting"`)
		assertAuthRow(t, f, "SELECT count(*) FROM push_registrations", 0)
		assertAuthRow(t, f, waitingPushAlerts, 0)
		retryAt := f.clock.Now().Add(time.Minute)
		awaitDeletionSweep(t, f, func() bool {
			var waiting int
			err := f.conn.QueryRow(t.Context(), `SELECT count(*) FROM account_deletion_jobs
				WHERE step = 8 AND store_cleanup_done AND retry_at = $1`, retryAt).Scan(&waiting)
			return err == nil && waiting == 1
		})
		if calls := f.provider.AppleRevocations(); len(calls) != 0 {
			t.Fatalf("Apple accepted %d revocations before the retry", len(calls))
		}
		assertAuthRow(t, f, "SELECT count(*) FROM identities", 1)

		f.clock.Advance(2 * time.Minute)
		awaitDeletionSweep(t, f, func() bool {
			deleted, err := f.replica.App.Store.AuthAccountDeleted(t.Context(), phone.account)
			return err == nil && deleted
		})
		want := []remotetest.AppleRevocation{{
			Client: remotetest.AppleBundleID, Token: remotetest.AppleRefreshToken(request.AuthorizationCode),
		}}
		if !slices.Equal(f.provider.AppleRevocations(), want) {
			t.Fatal("deletion did not revoke the stored Apple refresh token once")
		}
		assertAuthRow(t, f, "SELECT count(*) FROM provider_credentials", 0)
		assertAuthRow(t, f, "SELECT count(*) FROM push_outbox", 0)
		assertDeletedAccount(t, f)
	})

	t.Run("Should keep an Apple credential that a replica cannot open until one can", func(t *testing.T) {
		t.Parallel()
		f := newAuthFixture(t)
		phone, request := f.enrollApple(t, appleOwner())
		f.db.Exec(t, "UPDATE %s.devices SET last_fresh_auth_at = $1", f.clock.Now())
		var sealed []byte
		if err := f.conn.QueryRow(t.Context(), "SELECT refresh_token_enc FROM provider_credentials").
			Scan(&sealed); err != nil {
			t.Fatal(err)
		}
		f.db.Exec(t, "UPDATE %s.provider_credentials SET refresh_token_enc = $1", []byte("sealed with another key"))
		f.deleteAccount(t, phone, appleOwner().Email).expect(t, http.StatusAccepted, `"state":"deleting"`)
		retryAt := f.clock.Now().Add(time.Minute)
		awaitDeletionSweep(t, f, func() bool {
			var waiting int
			err := f.conn.QueryRow(t.Context(), `SELECT count(*) FROM account_deletion_jobs
				WHERE step = 8 AND store_cleanup_done AND retry_at = $1`, retryAt).Scan(&waiting)
			return err == nil && waiting == 1
		})
		assertAuthRow(t, f, "SELECT count(*) FROM provider_credentials", 1)

		f.db.Exec(t, "UPDATE %s.provider_credentials SET refresh_token_enc = $1", sealed)
		f.clock.Advance(2 * time.Minute)
		awaitDeletionSweep(t, f, func() bool {
			deleted, err := f.replica.App.Store.AuthAccountDeleted(t.Context(), phone.account)
			return err == nil && deleted
		})
		want := []remotetest.AppleRevocation{{
			Client: remotetest.AppleBundleID, Token: remotetest.AppleRefreshToken(request.AuthorizationCode),
		}}
		if !slices.Equal(f.provider.AppleRevocations(), want) {
			t.Fatal("deletion did not revoke the Apple refresh token after its key returned")
		}
	})

	t.Run("Should drop a credential that no key opens one day after the first attempt", func(t *testing.T) {
		// The deletion request is older than the limit, because earlier steps can take longer than one day.
		t.Parallel()
		db := remotetest.NewDatabase(t)
		db.Migrate(t)
		clock := clockwork.NewFakeClockAt(time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC))
		const account = "acc_unreadable"
		db.SeedAccount(t, account)
		db.Exec(t, "UPDATE %s.accounts SET state = 'deleting' WHERE id = $1", account)
		db.Exec(t, `INSERT INTO %s.account_deletion_jobs (account_id, requested_at, step, retry_at)
			VALUES ($1, $2, 8, $2)`, account, clock.Now().Add(-25*time.Hour))
		db.Exec(t, `INSERT INTO %s.provider_credentials (provider, subject, account_id, refresh_token_enc)
			VALUES ('apple', 'A1', $1, $2)`, account, []byte("sealed"))
		cloudStore, err := store.Open(t.Context(), db.Config(t, "unreadable"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(cloudStore.Close)
		service := control.NewService(cloudStore, control.ServiceConfig{
			Now: clock.Now, Billing: billing.New(cloudStore, billing.Config{Now: clock.Now}),
			ProviderRevoker: &fixtureRevoker{failures: 3, failure: store.ErrProviderCredentialUnreadable},
		})
		for _, wait := range []time.Duration{0, 24*time.Hour - time.Second} {
			clock.Advance(wait)
			if err := service.SweepAccountDeletions(
				t.Context(),
			); !errors.Is(
				err,
				store.ErrProviderCredentialUnreadable,
			) {
				t.Fatalf("deletion with an unreadable credential = %v, want a retry", err)
			}
		}
		clock.Advance(2 * time.Minute)
		if err := service.SweepAccountDeletions(t.Context()); err != nil {
			t.Fatal(err)
		}
		deleted, err := cloudStore.AuthAccountDeleted(t.Context(), account)
		if err != nil || !deleted {
			t.Fatalf("account deleted = %t, %v", deleted, err)
		}
	})

	t.Run("Should run the new cleanup once for a job past the identities step (IT-005)", func(t *testing.T) {
		t.Parallel()
		// No replica runs here: its background sweep would race the cleanup hook of this test.
		db := remotetest.NewDatabase(t)
		db.Migrate(t)
		clock := clockwork.NewFakeClockAt(time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC))
		const account = "acc_inflight"
		db.SeedAccount(t, account)
		db.Exec(t, "UPDATE %s.accounts SET state = 'deleting' WHERE id = $1", account)
		db.Exec(t, `INSERT INTO %s.account_deletion_jobs (account_id, requested_at, step, retry_at)
			VALUES ($1, $2, 4, $2)`, account, clock.Now())
		db.Exec(t, `INSERT INTO %s.provider_credentials (provider, subject, account_id, refresh_token_enc)
			VALUES ('apple', 'A1', $1, $2)`, account, []byte("sealed"))
		cloudStore, err := store.Open(t.Context(), db.Config(t, "inflight"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(cloudStore.Close)
		revoker := &fixtureRevoker{failures: 1}
		var cleaned []string
		service := control.NewService(cloudStore, control.ServiceConfig{
			Now: clock.Now, Billing: billing.New(cloudStore, billing.Config{Now: clock.Now}), ProviderRevoker: revoker,
			StoreCleanup: func(_ context.Context, id string) error {
				cleaned = append(cleaned, id)
				return nil
			},
		})
		if err := service.SweepAccountDeletions(t.Context()); err == nil {
			t.Fatal("deletion finished with an unconfirmed provider revocation")
		}
		clock.Advance(2 * time.Minute)
		if err := service.SweepAccountDeletions(t.Context()); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(cleaned, []string{account}) || !slices.Equal(revoker.subjects, []string{"A1"}) {
			t.Fatalf("store cleanups = %v, revoked subjects = %v, want one of each", cleaned, revoker.subjects)
		}
		deleted, err := cloudStore.AuthAccountDeleted(t.Context(), account)
		if err != nil || !deleted {
			t.Fatalf("account deleted = %t, %v", deleted, err)
		}
	})

	t.Run("Should retry the deletion while a replica cannot clean the store (IT-005, IT-013)", func(t *testing.T) {
		t.Parallel()
		db := remotetest.NewDatabase(t)
		db.Migrate(t)
		clock := clockwork.NewFakeClockAt(time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC))
		const account = "acc_store"
		db.SeedAccount(t, account)
		db.Exec(t, "UPDATE %s.accounts SET state = 'deleting' WHERE id = $1", account)
		db.Exec(t, `INSERT INTO %s.account_deletion_jobs (account_id, requested_at, step, retry_at)
			VALUES ($1, $2, 8, $2)`, account, clock.Now())
		db.Exec(t, `INSERT INTO %s.subscriptions
			(id, source, account_id, status, store_status, store_original_transaction_id)
			VALUES ('sub_store', 'apple', $1, 'active', 'active', 'otid_store')`, account)
		cloudStore, err := store.Open(t.Context(), db.Config(t, "store-cleanup"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(cloudStore.Close)
		// This replica has no RevenueCat key, but the account has a store subscription.
		bills := billing.New(cloudStore, billing.Config{Now: clock.Now})
		sweep := func(cleanup control.StoreCleanup) error {
			return control.NewService(cloudStore, control.ServiceConfig{
				Now: clock.Now, Billing: bills, StoreCleanup: cleanup,
			}).SweepAccountDeletions(t.Context())
		}
		for range 2 {
			if err := sweep(bills.CleanupStoreForDeletion); !errors.Is(err, billing.ErrUnavailable) {
				t.Fatalf("deletion without a RevenueCat key = %v, want %v", err, billing.ErrUnavailable)
			}
			deleted, err := cloudStore.AuthAccountDeleted(t.Context(), account)
			if err != nil || deleted {
				t.Fatalf("account deleted = %t, %v, want a waiting job", deleted, err)
			}
			clock.Advance(2 * time.Minute)
		}
		cleanups := 0
		if err := sweep(func(context.Context, string) error { cleanups++; return nil }); err != nil {
			t.Fatal(err)
		}
		deleted, err := cloudStore.AuthAccountDeleted(t.Context(), account)
		if err != nil || !deleted || cleanups != 1 {
			t.Fatalf("account deleted = %t, %v after %d store cleanups, want one", deleted, err, cleanups)
		}
	})
}

type fixtureRevoker struct {
	failures int
	failure  error
	subjects []string
}

func (r *fixtureRevoker) RevokeProviderCredential(_ context.Context, credential store.ProviderCredential) error {
	if r.failures > 0 {
		r.failures--
		return cmp.Or(r.failure, errors.New("fixture revoke failure"))
	}
	r.subjects = append(r.subjects, credential.Subject)
	return nil
}

func googleOwner() remotetest.ProviderProfile {
	return remotetest.ProviderProfile{Subject: "G1", Email: "owner@example.test", Verified: true}
}

func appleOwner() remotetest.ProviderProfile {
	return remotetest.ProviderProfile{Subject: "A1", Email: "owner@privaterelay.appleid.com", Verified: true}
}

// loginAged returns profile with a provider-proved login time in the past.
func (f authFixture) loginAged(profile remotetest.ProviderProfile, age time.Duration) remotetest.ProviderProfile {
	profile.AuthTime = new(f.clock.Now().Add(-age))
	return profile
}

type mobileAttempt struct {
	provider, verifier, state string
	redirect                  authReply
}

// mobilePhone is an enrolled phone with its session.
type mobilePhone struct {
	remoteTestDevice
	signer  *ecdsa.PrivateKey
	refresh string
}

// waitingPushAlerts counts the alerts that can still reach a phone or still hold a preview.
const waitingPushAlerts = "SELECT count(*) FROM push_outbox WHERE state = 'queued' OR payload IS NOT NULL"

// seedPushRows gives each phone of one account an attested registration and an alert that is not due yet.
func (f authFixture) seedPushRows(t *testing.T, phones ...mobilePhone) {
	t.Helper()
	const computer = "cmp_push"
	f.db.SeedControlComputer(t, phones[0].account, computer, f.clock.Now())
	for _, phone := range phones {
		f.db.Exec(t, `INSERT INTO %s.push_registrations (device_id, platform, token, environment, push_attestation)
			VALUES ($1, 'fcm', $1, 'production', 'signed')`, string(phone.id))
		f.db.Exec(t, `INSERT INTO %s.push_outbox (id, event_id, device_id, account_id, computer_id, session_id,
				group_key, seq, kind, payload, state, next_attempt_at, created_at)
			VALUES ($1, $1, $1, $2, $3, 'ses_1', 'group-1', 1, 'needs_you', '{}', 'queued', $4, $4)`,
			string(phone.id), phone.account, computer, f.clock.Now().Add(time.Hour))
	}
}

func readSecurityEpoch(t *testing.T, f authFixture, account string) int64 {
	t.Helper()
	var epoch int64
	if err := f.conn.QueryRow(t.Context(), "SELECT security_epoch FROM accounts WHERE id = $1", account).
		Scan(&epoch); err != nil {
		t.Fatal(err)
	}
	return epoch
}

// assertSnapshotPhones checks the phones that the security snapshot of the push computer admits.
func assertSnapshotPhones(t *testing.T, f authFixture, phones ...mobilePhone) {
	t.Helper()
	devices, err := f.replica.App.Store.ControlSnapshotDevices(t.Context(), phones[0].account, "cmp_push")
	if err != nil {
		t.Fatal(err)
	}
	var got, want []remoteproto.DeviceID
	for _, device := range devices {
		got = append(got, device.DeviceID)
	}
	for _, phone := range phones {
		want = append(want, phone.id)
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("security snapshot devices = %v, want %v", got, want)
	}
}

func (p mobilePhone) path() string {
	return "/v1/devices/" + string(p.id)
}

func newMobilePhone(t *testing.T, reply authReply, key *ecdsa.PrivateKey) mobilePhone {
	t.Helper()
	reply.expect(t, http.StatusOK, "refresh_token")
	result := authJSON[remoteproto.MobileTokenResponse](t, reply)
	if result.DeviceID == "" || result.Admin || result.Account.ID == "" || result.Account.Plan != "free" {
		t.Fatalf("mobile enrollment = device %q, admin %t, account %+v", result.DeviceID, result.Admin, result.Account)
	}
	return mobilePhone{
		remoteTestDevice: remoteTestDevice{key, result.AccessToken, result.DeviceID, result.Account.ID},
		signer:           key, refresh: result.RefreshToken,
	}
}

func mobileAuthorizeForm(provider, purpose, verifier, state string) url.Values {
	digest := sha256.Sum256([]byte(verifier))
	return url.Values{
		"provider": {provider}, "purpose": {purpose}, "redirect_uri": {auth.DefaultMobileRedirectURI},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(digest[:])},
		"code_challenge_method": {"S256"}, "state": {state},
	}
}

func (f authFixture) beginMobile(t *testing.T, provider, purpose string) mobileAttempt {
	t.Helper()
	attempt := mobileAttempt{provider: provider, verifier: auth.Secret(), state: auth.Secret()}
	form := mobileAuthorizeForm(provider, purpose, attempt.verifier, attempt.state)
	attempt.redirect = f.request(t, http.MethodGet, mobileAuthorizePath+"?"+form.Encode(), nil)
	attempt.redirect.expect(t, http.StatusFound, "")
	return attempt
}

// completeMobile returns the query of the app redirect that ends the provider sign-in.
func (f authFixture) completeMobile(
	t *testing.T, attempt mobileAttempt, profile remotetest.ProviderProfile,
) url.Values {
	t.Helper()
	query := redirectQuery(t, attempt.redirect)
	var reply authReply
	if attempt.provider == auth.Apple {
		reply = f.request(t, http.MethodPost, appleCallbackPath, f.provider.AppleCallback(t, query, profile))
	} else {
		callback := url.Values{"state": {query.Get("state")}, "code": {f.provider.IssueCode(query, profile)}}
		reply = f.request(t, http.MethodGet, "/v1/auth/callback/"+attempt.provider+"?"+callback.Encode(), nil)
	}
	reply.expect(t, http.StatusSeeOther, "")
	result := redirectQuery(t, reply)
	if !strings.HasPrefix(reply.Header.Get("Location"), auth.DefaultMobileRedirectURI+"?") ||
		result.Get("state") != attempt.state {
		t.Fatal("the callback did not return to the app link with the app state")
	}
	return result
}

func (f authFixture) mobileCode(t *testing.T, attempt mobileAttempt, profile remotetest.ProviderProfile) string {
	t.Helper()
	result := f.completeMobile(t, attempt, profile)
	if !strings.HasPrefix(result.Get("code"), "mc_") {
		t.Fatalf("the app redirect has no mobile code, error = %q", result.Get("error"))
	}
	return result.Get("code")
}

func (a mobileAttempt) tokenRequest(code string, jwk remoteproto.JWK) remoteproto.MobileTokenRequest {
	return remoteproto.MobileTokenRequest{
		Code: code, CodeVerifier: a.verifier, RedirectURI: auth.DefaultMobileRedirectURI,
		PublicJWK: jwk, Name: "Work phone", Platform: remoteproto.MobilePlatformAndroid, Model: "Pixel 11",
	}
}

func (f authFixture) redeemMobile(
	t *testing.T, request remoteproto.MobileTokenRequest, key *ecdsa.PrivateKey,
) authReply {
	t.Helper()
	return f.deviceRequest(t, http.MethodPost, mobileTokenPath, "", key, request)
}

func (f authFixture) enrollMobile(t *testing.T, provider string, profile remotetest.ProviderProfile) mobilePhone {
	t.Helper()
	attempt := f.beginMobile(t, provider, remoteproto.MobilePurposeEnroll)
	key, jwk := newDeviceKey(t)
	return newMobilePhone(t, f.redeemMobile(t, attempt.tokenRequest(f.mobileCode(t, attempt, profile), jwk), key), key)
}

func (f authFixture) redeemReauth(
	t *testing.T, phone mobilePhone, attempt mobileAttempt, profile remotetest.ProviderProfile,
) authReply {
	t.Helper()
	return remoteCloudRequest(t, f, phone.remoteTestDevice, http.MethodPost, mobileReauthPath,
		remoteproto.MobileReauthRequest{
			Code: f.mobileCode(t, attempt, profile), CodeVerifier: attempt.verifier,
			RedirectURI: auth.DefaultMobileRedirectURI,
		})
}

func (f authFixture) reauthMobile(
	t *testing.T, phone mobilePhone, provider string, profile remotetest.ProviderProfile,
) authReply {
	t.Helper()
	return f.redeemReauth(t, phone, f.beginMobile(t, provider, remoteproto.MobilePurposeReauth), profile)
}

func (f authFixture) refreshMobile(t *testing.T, phone mobilePhone) mobilePhone {
	t.Helper()
	reply := f.deviceRequest(t, http.MethodPost, refreshPath, phone.refresh, phone.signer, nil)
	reply.expect(t, http.StatusOK, "refresh_token")
	tokens := authJSON[remoteproto.DeviceSessionTokens](t, reply)
	phone.access, phone.refresh = tokens.AccessToken, tokens.RefreshToken
	return phone
}

func (f authFixture) deleteAccount(t *testing.T, phone mobilePhone, email string) authReply {
	t.Helper()
	return remoteCloudRequest(t, f, phone.remoteTestDevice, http.MethodDelete, cloudAccountPath,
		remoteproto.AccountDeleteRequest{ConfirmEmail: email})
}

// appleNative returns the Sign in with Apple result of the iOS app. Apple gets the hashed nonce.
func (f authFixture) appleNative(
	t *testing.T, profile remotetest.ProviderProfile,
) remoteproto.AppleSignInRequest {
	t.Helper()
	nonce := auth.Secret()
	digest := sha256.Sum256([]byte(nonce))
	token, code := f.provider.AppleNative(t, profile, hex.EncodeToString(digest[:]))
	return remoteproto.AppleSignInRequest{IdentityToken: token, AuthorizationCode: code, Nonce: nonce}
}

func (f authFixture) signInApple(
	t *testing.T, request remoteproto.AppleSignInRequest, key *ecdsa.PrivateKey, jwk remoteproto.JWK,
) authReply {
	t.Helper()
	request.PublicJWK, request.Name, request.Platform = &jwk, "Ana's iPhone", remoteproto.MobilePlatformIOS
	request.FullName = &remoteproto.AppleFullName{Given: "Ana", Family: "Lima"}
	return f.deviceRequest(t, http.MethodPost, mobileApplePath, "", key, request)
}

func (f authFixture) enrollApple(
	t *testing.T, profile remotetest.ProviderProfile,
) (mobilePhone, remoteproto.AppleSignInRequest) {
	t.Helper()
	request := f.appleNative(t, profile)
	key, jwk := newDeviceKey(t)
	return newMobilePhone(t, f.signInApple(t, request, key, jwk), key), request
}

func (f authFixture) reauthApple(t *testing.T, phone mobilePhone, profile remotetest.ProviderProfile) authReply {
	t.Helper()
	proof, err := remoteproto.BuildDPoP(
		phone.key, http.MethodPost, f.replica.App.Issuer+mobileApplePath, phone.access, f.clock.Now(),
	)
	if err != nil {
		t.Fatal(err)
	}
	return callAuth(t, f.replica, http.MethodPost, mobileApplePath, f.appleNative(t, profile), nil, map[string]string{
		"Authorization": "DPoP " + phone.access, "DPoP": proof,
		remoteproto.MobilePurposeHeader: remoteproto.MobilePurposeReauth,
	})
}

// appleCookie returns the cookie that survives Apple's cross-site form post.
func appleCookie(t *testing.T, reply authReply) *http.Cookie {
	t.Helper()
	for _, cookie := range reply.Cookies() {
		if cookie.Name != appleCallbackCookie {
			continue
		}
		if !cookie.Secure || !cookie.HttpOnly || cookie.Path != "/" || cookie.Domain != "" ||
			cookie.SameSite != http.SameSiteNoneMode {
			t.Fatal("the Apple cookie lacks host-only Secure/HttpOnly/None attributes")
		}
		return cookie
	}
	t.Fatal("the response has no Apple cookie")
	return nil
}

var reauthCodePattern = regexp.MustCompile(`\b[0-9]{6}\b`)

// reauthMailCodes returns the code of each confirmation email that the fixture receives.
func reauthMailCodes(resend *remotetest.ResendFixture) <-chan string {
	codes := make(chan string, 8)
	resend.SetOnSend(func(message remotetest.ResendMessage) {
		if message.Subject == "Your CompozyOS confirmation code" {
			codes <- reauthCodePattern.FindString(message.Text)
		}
	})
	return codes
}

// assertReauth checks how many phones have a fresh login. No re-authentication enrolls a device.
func assertReauth(t *testing.T, f authFixture, fresh int) {
	t.Helper()
	assertAuthRow(t, f, "SELECT count(*) FROM devices WHERE last_fresh_auth_at IS NOT NULL", fresh)
	assertAuthRow(t, f, "SELECT count(*) FROM devices", 1)
}
