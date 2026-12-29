package account

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/cloudclient"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/jonboulle/clockwork"
	"github.com/zalando/go-keyring"
)

const testAccountID = "acc_test"

func TestAccountSignIn(t *testing.T) {
	t.Parallel()

	t.Run("Should persist an enrolled account and emit one change (UT-001)", func(t *testing.T) {
		t.Parallel()
		cloud := accountCloudStub{start: testGrant, poll: testAuthorized, enroll: testEnroll, profile: testProfile}
		s, store, clock := newAccountTest(t, &cloud, &Installation{State: SignedOut})
		events, stop := s.SubscribeSignIn()
		defer stop()
		attempt := startTestLogin(t, s, "google")
		advanceSignIn(t, clock)
		expectSignIn(t, events, SignInEvent{AttemptID: attempt.AttemptID, State: "signed_in"})
		requireSignedIn(t, new(s.Status()))
		requireSignedIn(t, new(store.current()))
		s.mu.Lock()
		g := s.generation
		changes := g.replay("4294967296") // Beginning of the first signed-in generation.
		s.mu.Unlock()
		if len(changes) != 1 || changes[0].Event != "account.changed" || changes[0].Data.Kind != "sign_in" {
			t.Fatalf("account changes = %#v, want one sign-in event", changes)
		}
	})

	t.Run("Should replay only the current sign-in completion to a reconnecting subscriber", func(t *testing.T) {
		t.Parallel()
		cloud := accountCloudStub{start: testGrant, poll: testAuthorized, enroll: testEnroll, profile: testProfile}
		s, _, clock := newAccountTest(t, &cloud, &Installation{State: SignedOut})
		attempt := startTestLogin(t, s, "google")
		live, stop := s.SubscribeSignIn()
		defer stop()

		advanceSignIn(t, clock)
		completion := SignInEvent{AttemptID: attempt.AttemptID, State: "signed_in"}
		expectSignIn(t, live, completion)

		resumed, stopResumed := s.SubscribeSignIn()
		defer stopResumed()
		expectSignIn(t, resumed, completion)

		if err := s.Logout(t.Context()); err != nil {
			t.Fatal(err)
		}
		signedOut, stopSignedOut := s.SubscribeSignIn()
		defer stopSignedOut()
		select {
		case event := <-signedOut:
			t.Fatalf("unexpected progress after sign-out: %#v", event)
		default:
		}
	})

	for _, tc := range []struct {
		name  string
		optIn bool
		want  int
	}{
		{"Should send one authenticated preference after enrollment for checked consent (UT-122)", true, 1},
		{"Should send no preference for unchecked consent (UT-122)", false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// Safety Invariant 26. The unauthenticated attempt never carries consent.
			var enrolled atomic.Bool
			var patches atomic.Int32
			cloud := accountCloudStub{
				start:   testGrant,
				poll:    testAuthorized,
				profile: testProfile,
				enroll: func(request remoteproto.DeviceEnrollRequest) (remoteproto.DeviceEnrollResponse, error) {
					enrolled.Store(true)
					return testEnroll(request)
				},
				patchEmail: func(creds cloudclient.Credentials, patch remoteproto.AccountEmailPatch) (remoteproto.AccountSummary, error) {
					if !enrolled.Load() || creds.AccessToken == "" || creds.Key == nil || patch.Source != "sign_in" ||
						patch.MarketingOptIn == nil || !*patch.MarketingOptIn {
						t.Error("unexpected consent write")
					}
					patches.Add(1)
					profile, err := testProfile()
					profile.MarketingOptIn = true
					return profile, err
				},
			}
			s, _, clock := newAccountTest(t, &cloud, &Installation{State: SignedOut})
			events, stop := s.SubscribeSignIn()
			defer stop()
			attempt, err := s.StartLoginWithConsent(t.Context(), "google", tc.optIn)
			if err != nil {
				t.Fatal(err)
			}
			advanceSignIn(t, clock)
			expectSignIn(t, events, SignInEvent{AttemptID: attempt.AttemptID, State: "signed_in"})
			// Enrollment holds the session lock until it has applied or skipped the preference.
			s.sessionMu.Lock()
			calls := patches.Load()
			s.sessionMu.Unlock()
			if int(calls) != tc.want {
				t.Errorf("consent writes = %d, want %d", calls, tc.want)
			}
		})
	}

	t.Run("Should expire at the deadline and discard a late authorization (UT-002)", func(t *testing.T) {
		t.Parallel()
		polling, release := make(chan struct{}, 1), make(chan struct{})
		unblock := sync.OnceFunc(func() { close(release) })
		cloud := accountCloudStub{start: testGrant, poll: func(string) (remoteproto.DeviceFlowTokenResponse, error) {
			polling <- struct{}{}
			<-release
			return testAuthorized("")
		}}
		s, store, clock := newAccountTest(t, &cloud, &Installation{State: SignedOut})
		defer unblock()
		events, stop := s.SubscribeSignIn()
		defer stop()
		attempt := startTestLogin(t, s, "google")
		advanceSignIn(t, clock)
		awaitAccountTest(t, polling)
		clock.Advance(2 * time.Second)
		expectSignIn(
			t,
			events,
			SignInEvent{AttemptID: attempt.AttemptID, State: "expired", Code: "account_login_expired"},
		)
		unblock()
		s.Close()
		if status := s.Status(); status.State != SignedOut || store.current().AuthGeneration != 0 {
			t.Fatalf("expired sign-in changed installation = %#v", status)
		}
		for event := range events {
			t.Errorf("unexpected event after expiry: %#v", event)
		}
	})

	t.Run("Should enroll an issued grant during an unrelated Cloud retry wait", func(t *testing.T) {
		t.Parallel()
		var logs bytes.Buffer
		logger := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
		clock := clockwork.NewFakeClockAt(accountTestTime())
		var polls, enrollments atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var result any
			switch r.URL.Path {
			case "/v1/device-flow":
				result = remoteproto.DeviceFlowResponse{DeviceCode: "private-device-code", Interval: 1, ExpiresIn: 30}
			case "/v1/gate-policy":
				w.Header().Set("Retry-After", "300")
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			case "/v1/device-flow/token":
				switch polls.Add(1) {
				case 1:
					w.WriteHeader(http.StatusBadRequest)
					result = map[string]string{"code": "authorization_pending", "reason": "private-cloud-detail"}
				case 2:
					w.Header().Set("Retry-After", "7")
					w.WriteHeader(http.StatusServiceUnavailable)
					return
				default:
					result = remoteproto.DeviceFlowTokenResponse{
						AccountID:       testAccountID,
						Email:           "pedro@example.com",
						EnrollmentToken: "private-enrollment-token",
					}
				}
			case "/v1/devices/enroll":
				if enrollments.Add(1) == 1 {
					w.Header().Set("Retry-After", "8")
					w.WriteHeader(http.StatusTooManyRequests)
					return
				}
				result = remoteproto.DeviceEnrollResponse{
					DeviceID: "dev_test",
					DeviceSessionTokens: remoteproto.DeviceSessionTokens{
						AccessToken: "private-access-token", RefreshToken: "private-refresh-token",
					},
				}
			default:
				t.Errorf("unexpected Cloud path %q", r.URL.Path)
				w.WriteHeader(http.StatusNotFound)
				return
			}
			if err := json.MarshalWrite(w, result); err != nil {
				t.Errorf("write Cloud response: %v", err)
			}
		}))
		t.Cleanup(server.Close)
		cloud, err := cloudclient.New(cloudclient.WithBaseURL(server.URL), cloudclient.WithClock(clock.Now))
		if err != nil {
			t.Fatal(err)
		}
		s, store, _ := newAccountTest(t, cloud, &Installation{State: SignedOut},
			WithClock(clock), WithLogger(logger), WithSignInRequired(false))
		events, stop := s.SubscribeSignIn()
		defer stop()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		attempt, err := s.StartLogin(ctx, "google")
		if err != nil {
			t.Fatal(err)
		}
		cancel()
		if _, err := cloud.GatePolicy(t.Context()); cloudclient.RetryDelay(clock.Now(), err) != 5*time.Minute {
			t.Fatalf("gate policy error = %v, want a five-minute Cloud retry wait", err)
		}

		advanceSignIn(t, clock)
		advanceSignIn(t, clock)
		blockAccountClock(t, clock, 2)
		clock.Advance(7 * time.Second)
		expectSignIn(t, events, SignInEvent{AttemptID: attempt.AttemptID, State: "authorized"})
		blockAccountClock(t, clock, 2)
		clock.Advance(8 * time.Second)
		expectSignIn(t, events, SignInEvent{AttemptID: attempt.AttemptID, State: "signed_in"})
		s.Close()
		if status := store.current(); status.State != SignedIn || status.AccountID != testAccountID ||
			status.Profile.Device.ID != "dev_test" {
			t.Fatalf("persisted account = %#v, want the enrolled device", status)
		}
		if polls.Load() != 3 || enrollments.Load() != 2 {
			t.Fatalf("Cloud calls = %d polls and %d enrollments, want three and two", polls.Load(), enrollments.Load())
		}
		output := logs.String()
		for _, diagnostic := range []string{
			"code=authorization_pending retry_delay=1s",
			"stage=poll code=account_cloud_unreachable reason=cloud_retry_after retry_delay=7s",
			"stage=enroll code=rate_limited reason=cloud_retry_after retry_delay=8s",
		} {
			if !strings.Contains(output, diagnostic) {
				t.Errorf("missing sign-in diagnostic %q", diagnostic)
			}
		}
		if strings.Contains(output, "private-") {
			t.Error("sign-in logs exposed a fixture secret or Cloud response detail")
		}
	})

	t.Run("Should keep local state signed out when the cloud refuses a connection (UT-003)", func(t *testing.T) {
		t.Parallel()
		cloud := accountCloudStub{start: func(string) (remoteproto.DeviceFlowResponse, error) {
			return remoteproto.DeviceFlowResponse{}, &cloudclient.Failure{
				Status: http.StatusServiceUnavailable, Code: "account_cloud_unreachable",
			}
		}}
		s, store, _ := newAccountTest(t, &cloud, &Installation{State: SignedOut})
		_, err := s.StartLogin(t.Context(), "")
		if cloudclient.FailureCode(err) != "account_cloud_unreachable" ||
			s.Status().State != SignedOut || store.current().State != SignedOut {
			t.Fatalf("offline sign-in left state %s, error %v", s.Status().State, err)
		}
		// The service owns account admission only. IT-012 exercises local session creation.
	})

	t.Run("Should cancel the replaced cloud grant and ignore its late result (UT-124)", func(t *testing.T) {
		t.Parallel()
		polling, release, canceled := make(chan struct{}, 1), make(chan struct{}), make(chan string, 1)
		unblock := sync.OnceFunc(func() { close(release) })
		cloud := accountCloudStub{start: testGrant, cancelGrant: func(code string) { canceled <- code },
			poll: func(code string) (remoteproto.DeviceFlowTokenResponse, error) {
				if code == "google" {
					polling <- struct{}{}
					<-release
				}
				return testAuthorized(code)
			}}
		s, store, clock := newAccountTest(t, &cloud, &Installation{State: SignedOut})
		defer unblock()
		events, stop := s.SubscribeSignIn()
		defer stop()
		first := startTestLogin(t, s, "google")
		advanceSignIn(t, clock)
		awaitAccountTest(t, polling)
		second := startTestLogin(t, s, "github")
		if code := awaitAccountTest(t, canceled); code != "google" {
			t.Fatalf("canceled grant = %q, want the first grant", code)
		}
		expectSignIn(t, events, SignInEvent{
			AttemptID: first.AttemptID,
			State:     "cancelled", //nolint:misspell // Account sign-in wire state.
		})
		expectSignIn(t, events, SignInEvent{AttemptID: second.AttemptID, State: "waiting"})
		unblock()
		s.Close()
		if status := store.current(); status.State != SignedOut || status.AuthGeneration != 0 {
			t.Fatalf("superseded grant changed persisted state: %#v", status)
		}
		for event := range events {
			t.Errorf("unexpected event after provider switch: %#v", event)
		}
	})

	t.Run(
		"Should replace the key of a revoked device and keep the cloud's admin decision (UT-126)",
		func(t *testing.T) {
			t.Parallel()
			for _, tc := range []struct {
				name  string
				admin bool
			}{
				{name: "Should preserve ordinary device trust"},
				{name: "Should honor admin recovery after fresh sign-in", admin: true},
			} {
				t.Run(tc.name, func(t *testing.T) {
					t.Parallel()
					attempted := make(chan remoteproto.JWK, 2)
					cloud := accountCloudStub{start: testGrant, poll: testAuthorized,
						enroll: func(input remoteproto.DeviceEnrollRequest) (remoteproto.DeviceEnrollResponse, error) {
							attempted <- input.PublicJWK
							if len(attempted) == 1 {
								return remoteproto.DeviceEnrollResponse{}, &cloudclient.Failure{
									Status: http.StatusConflict, Code: "device_key_revoked",
								}
							}
							device, err := testEnroll(input)
							device.Admin = tc.admin
							return device, err
						},
						profile: func() (remoteproto.AccountSummary, error) {
							profile, err := testProfile()
							profile.Device.Admin = tc.admin
							return profile, err
						},
					}
					s, _, clock := newAccountTest(t, &cloud, &Installation{State: SignedOut})
					oldKey, err := s.credentials.deviceKey(testAccountID, true)
					if err != nil {
						t.Fatal(err)
					}
					oldJWK, err := remoteproto.NewPublicJWK(oldKey.Public())
					if err != nil {
						t.Fatal(err)
					}
					events, stop := s.SubscribeSignIn()
					defer stop()
					attempt := startTestLogin(t, s, "google")
					advanceSignIn(t, clock)
					expectSignIn(t, events, SignInEvent{AttemptID: attempt.AttemptID, State: "signed_in"})
					first, second := awaitAccountTest(t, attempted), awaitAccountTest(t, attempted)
					updated, err := s.credentials.deviceKey(testAccountID, false)
					if err != nil {
						t.Fatal(err)
					}
					expected, err := remoteproto.NewPublicJWK(updated.Public())
					if err != nil {
						t.Fatal(err)
					}
					if first != oldJWK || second == first || second != expected ||
						s.Status().Profile.Device.Admin != tc.admin {
						t.Fatal("revoked key was not replaced or cloud admin decision was lost")
					}
				})
			}
		},
	)
}

func TestAccountRefresh(t *testing.T) {
	t.Parallel()

	t.Run("Should retain a pending refresh across sleep and replace its ID after rotation", func(t *testing.T) {
		t.Parallel()
		var rotations []string
		cloud := &accountCloudStub{
			rotate: func(input remoteproto.DeviceRefreshRequest) (remoteproto.DeviceSessionTokens, error) {
				rotations = append(rotations, input.RotationID)
				if len(rotations) == 1 {
					return remoteproto.DeviceSessionTokens{}, context.DeadlineExceeded
				}
				return remoteproto.DeviceSessionTokens{RefreshToken: "after", AccessToken: "access"}, nil
			},
		}
		s, _, clock := newAccountTest(t, cloud, new(signedInInstallation()))
		if _, err := s.refresh(
			s.generation,
			true,
		); !errors.Is(err, context.DeadlineExceeded) ||
			s.Status().State != SignedIn {
			t.Fatalf("lost refresh response: %v, state %v", err, s.Status().State)
		}
		for range 2 {
			clock.Advance(18 * time.Hour)
			if _, err := s.refresh(s.generation, true); err != nil {
				t.Fatal(err)
			}
		}
		if len(rotations) != 3 || rotations[0] == "" || rotations[0] != rotations[1] || rotations[1] == rotations[2] {
			t.Fatal("a retry must keep its operation ID until the next rotation")
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := s.credentials.refreshRotation(ctx, testAccountID, "next"); !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled rotation returned %v", err)
		}
		if err := s.credentials.removeSession(ctx, testAccountID); err != nil {
			t.Fatal(err)
		}
		for _, entry := range []string{refreshEntry, rotationEntry} {
			if _, err := s.credentials.read(entry, testAccountID); !errors.Is(err, keyring.ErrNotFound) {
				t.Fatalf("entry %s survived sign-out: %v", entry, err)
			}
		}
	})

	t.Run("Should keep a pending operation on the original credential store during an outage", func(t *testing.T) {
		t.Parallel()
		system := &accountKeyringStub{}
		file := &sealedKeyring{dir: filepath.Join(t.TempDir(), "account")}
		c := &credentials{ring: system, fallback: file, scope: "session"}
		if err := c.write(refreshEntry, testAccountID, "token"); err != nil {
			t.Fatal(err)
		}
		first, err := c.refreshRotation(t.Context(), testAccountID, "token")
		if err != nil || first == "" {
			t.Fatalf("prepare rotation: %v", err)
		}
		system.readErr = os.ErrNotExist
		if _, err := c.refreshRotation(t.Context(), testAccountID, "token"); !errors.Is(err, errKeyring) {
			t.Fatalf("keyring outage returned %v", err)
		}
		system.readErr = nil
		if retry, err := c.refreshRotation(t.Context(), testAccountID, "token"); err != nil || retry != first {
			t.Fatalf("lost pending operation after recovery: %v", err)
		}
		system.writeErr = os.ErrNotExist
		if _, err := c.refreshRotation(t.Context(), testAccountID, "next"); !errors.Is(err, errKeyring) {
			t.Fatalf("rotation write outage returned %v", err)
		}
		if err := c.write(refreshEntry, testAccountID, "next"); !errors.Is(err, errKeyring) {
			t.Fatalf("successor write outage returned %v", err)
		}
		if _, err := os.Stat(filepath.Join(file.dir, sealedCredentialsFile)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("outage created a second credential file: %v", err)
		}
	})

	t.Run("Should keep sealed storage available for first enrollment without Secret Service", func(t *testing.T) {
		t.Parallel()
		file := &sealedKeyring{dir: filepath.Join(t.TempDir(), "account")}
		system := &accountKeyringStub{readErr: os.ErrNotExist}
		c := &credentials{ring: system, fallback: file, scope: "fresh"}
		if _, err := c.deviceKey(testAccountID, true); err != nil {
			t.Fatal(err)
		}
		if err := c.write(refreshEntry, testAccountID, "token"); err != nil {
			t.Fatal(err)
		}
		first, err := c.refreshRotation(t.Context(), testAccountID, "token")
		if err != nil {
			t.Fatal(err)
		}
		reopened := &credentials{ring: file, scope: c.scope}
		if _, err := reopened.deviceKey(testAccountID, false); err != nil {
			t.Fatal(err)
		}
		if retry, err := reopened.refreshRotation(t.Context(), testAccountID, "token"); err != nil || retry != first {
			t.Fatalf("lost sealed operation after restart: %v", err)
		}
	})

	t.Run("Should keep a cold signed-in state and respect transient retry deadlines (UT-116)", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name, code string
			status     int
			delay      time.Duration
		}{
			{name: "Should retain sign-in on transport failure", code: "account_cloud_unreachable", status: 503, delay: time.Minute},
			{name: "Should retain sign-in on server failure", code: "account_cloud_unreachable", status: 500, delay: time.Minute},
			{name: "Should honor rate limit backoff", code: "rate_limited", status: 429, delay: 2 * time.Minute},
			{name: "Should honor cloud unavailability backoff", code: "account_cloud_unreachable", status: 503, delay: 2 * time.Minute},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				var calls atomic.Int32
				failure := &cloudclient.Failure{Code: tc.code, Status: tc.status}
				if tc.delay > time.Minute {
					failure.RetryAt = accountTestTime().Add(tc.delay)
				}
				cloud := accountCloudStub{refresh: func() (remoteproto.DeviceSessionTokens, error) {
					if calls.Add(1) == 1 {
						return remoteproto.DeviceSessionTokens{}, failure
					}
					return testTokens(), nil
				}}
				s, store, clock := newAccountTest(t, &cloud, new(signedInInstallation()))
				if _, err := s.refresh(s.generation, true); err != failure || s.Status().State != SignedIn {
					t.Fatalf("cold offline refresh = %v, state %s", err, s.Status().State)
				}
				clock.Advance(tc.delay - time.Second)
				if _, err := s.refresh(s.generation, true); err != failure || calls.Load() != 1 {
					t.Fatalf("refresh before retry deadline = %v, calls %d", err, calls.Load())
				}
				clock.Advance(time.Second)
				if _, err := s.refresh(s.generation, true); err != nil || calls.Load() != 2 ||
					!store.current().LastValidatedAt.Equal(clock.Now()) {
					t.Fatalf(
						"refresh at retry deadline = %v, calls %d, persisted %#v",
						err,
						calls.Load(),
						store.current(),
					)
				}
			})
		}
	})

	t.Run("Should refresh exactly once after 24 hours while idle (UT-116)", func(t *testing.T) {
		t.Parallel()
		calls := make(chan struct{}, 2)
		cloud := accountCloudStub{refresh: func() (remoteproto.DeviceSessionTokens, error) {
			calls <- struct{}{}
			return testTokens(), nil
		}}
		s, store, clock := newAccountTest(t, &cloud, new(signedInInstallation()))
		blockAccountClock(t, clock, 1)
		clock.Advance(24*time.Hour - time.Second)
		select {
		case <-calls:
			t.Fatal("idle refresh ran before 24 hours")
		default:
		}
		clock.Advance(time.Second)
		awaitAccountTest(t, calls)
		s.Close()
		if !store.current().LastValidatedAt.Equal(clock.Now()) || len(calls) != 0 {
			t.Fatalf("daily refresh did not persist exactly once: %#v", store.current())
		}
	})

	t.Run("Should retry a failed access refresh before the next daily refresh", func(t *testing.T) {
		// AST-006: A scheduled credential retry attempts the exchange as soon as backoff elapses.
		t.Parallel()
		calls := make(chan struct{}, 2)
		unreachable := &cloudclient.Failure{Status: http.StatusServiceUnavailable}
		var count atomic.Int32
		cloud := accountCloudStub{refresh: func() (remoteproto.DeviceSessionTokens, error) {
			calls <- struct{}{}
			if count.Add(1) == 1 {
				return remoteproto.DeviceSessionTokens{}, unreachable
			}
			return testTokens(), nil
		}}
		s, store, clock := newAccountTest(t, &cloud, new(signedInInstallation()))
		if _, err := s.refresh(s.generation, true); !errors.Is(err, unreachable) {
			t.Fatalf("access refresh error = %v", err)
		}
		awaitAccountTest(t, calls)
		clock.Advance(minRefreshBackoff)
		awaitAccountTest(t, calls)
		s.Close()
		if state := store.current(); state.State != SignedIn || !state.LastValidatedAt.Equal(clock.Now()) {
			t.Fatalf("scheduled retry did not validate the session: %+v", state)
		}
	})

	t.Run("Should give a user call credentials one minute after a long outage ends", func(t *testing.T) {
		t.Parallel()
		unreachable := &cloudclient.Failure{Status: http.StatusServiceUnavailable, Code: "account_cloud_unreachable"}
		var online atomic.Bool
		cloud := accountCloudStub{refresh: func() (remoteproto.DeviceSessionTokens, error) {
			if !online.Load() {
				return remoteproto.DeviceSessionTokens{}, unreachable
			}
			return testTokens(), nil
		}}
		s, _, clock := newAccountTest(t, &cloud, new(signedInInstallation()))
		for range 6 {
			clock.Advance(maxRefreshBackoff)
			if _, err := s.refresh(s.generation, true); !errors.Is(err, unreachable) {
				t.Fatalf("offline access refresh error = %v", err)
			}
		}
		online.Store(true)
		clock.Advance(minRefreshBackoff)
		if creds, err := s.refresh(s.generation, true); err != nil || creds.AccessToken == "" {
			t.Fatalf("user call after the outage = %v, has token %t", err, creds.AccessToken != "")
		}
	})

	t.Run("Should renew an access token that the cloud calls too old", func(t *testing.T) {
		t.Parallel()
		tooOld := &cloudclient.Failure{
			Status: http.StatusUnauthorized, Code: string(ReauthRequired), Reason: "session_invalid",
		}
		unreachable := &cloudclient.Failure{Status: http.StatusServiceUnavailable, Code: "account_cloud_unreachable"}
		for _, tc := range []struct {
			name     string
			rejected int
			offline  bool
			want     error
			used     []string
		}{
			{name: "Should repeat the call once with the new token", rejected: 1, used: []string{"access-1", "access-2"}},
			{name: "Should return a second rejection", rejected: 2, want: tooOld, used: []string{"access-1", "access-2"}},
			{name: "Should report the network and not an ended session", rejected: 1, offline: true, want: unreachable,
				used: []string{"access-1"}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				var refreshes atomic.Int32
				cloud := accountCloudStub{refresh: func() (remoteproto.DeviceSessionTokens, error) {
					count := refreshes.Add(1)
					if tc.offline && count > 1 {
						return remoteproto.DeviceSessionTokens{}, unreachable
					}
					return remoteproto.DeviceSessionTokens{
						AccessToken: fmt.Sprintf("access-%d", count), RefreshToken: "refresh",
					}, nil
				}}
				s, _, _ := newAccountTest(t, &cloud, new(signedInInstallation()))
				var used []string
				err := s.UseDevice(t.Context(), func(_ context.Context, creds cloudclient.Credentials) error {
					used = append(used, creds.AccessToken)
					if len(used) <= tc.rejected {
						return tooOld
					}
					return nil
				})
				if !errors.Is(err, tc.want) || !slices.Equal(used, tc.used) || refreshes.Load() != 2 {
					t.Fatalf("call = %v with tokens %v after %d refreshes, want %v with %v after 2",
						err, used, refreshes.Load(), tc.want, tc.used)
				}
				if state := s.Status().State; state != SignedIn {
					t.Fatalf("state = %s, want %s", state, SignedIn)
				}
			})
		}
	})

	t.Run("Should persist explicit revocation or suspension and close the session (UT-116)", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct{ name, reason string }{
			{name: "Should require sign-in after device revocation", reason: "device_revoked"},
			{name: "Should require sign-in after account suspension", reason: "account_suspended"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				cloud := accountCloudStub{refresh: func() (remoteproto.DeviceSessionTokens, error) {
					return remoteproto.DeviceSessionTokens{}, &cloudclient.Failure{
						Status: http.StatusUnauthorized, Code: "reauth_required", Reason: tc.reason,
					}
				}}
				s, store, _ := newAccountTest(t, &cloud, new(signedInInstallation()))
				events, stop := s.SubscribeSignIn()
				defer stop()
				g := s.generation
				previous := s.Status().AuthGeneration
				_, err := s.refresh(g, true)
				if reauthReason(err) != tc.reason || g.ctx.Err() == nil {
					t.Fatalf("reauth refresh = %v, previous lifetime error %v", err, g.ctx.Err())
				}
				state := store.current()
				if state.State != ReauthRequired || state.SignedOutReason != tc.reason ||
					state.AuthGeneration != previous+1 {
					t.Fatalf("persisted reauth state = %#v", state)
				}
				expectSignIn(t, events, SignInEvent{State: "reauth_required", SignedOutReason: tc.reason})
				s.Close()
				for event := range events {
					t.Errorf("duplicate account state event: %#v", event)
				}
			})
		}
	})

	t.Run("Should deliver the next account change after bare empty SSE frames", func(t *testing.T) {
		t.Parallel()
		cloud := &accountFeedCloudStub{
			profile: testProfile,
			refresh: func() (remoteproto.DeviceSessionTokens, error) { return testTokens(), nil },
			stream:  "data:\n\ndata:\ndata:\n\nevent: approval.pending\ndata: {\"approval_id\":\"apr_next\"}\n\n",
		}
		s, _, _ := newAccountTest(t, cloud, new(signedInInstallation()))
		g := s.generation
		if connected, err := s.receiveFeed(t.Context(), g); !connected || err != nil {
			t.Fatalf("receiveFeed = %v, %v, want one uninterrupted stream", connected, err)
		}
		s.mu.Lock()
		changes := g.replay(strconv.FormatUint(g.base, 10))
		s.mu.Unlock()
		if len(changes) != 1 || changes[0].Data.Kind != "approval.pending" || changes[0].Data.ApprovalID != "apr_next" {
			t.Fatalf("account changes = %+v, want only the pending approval", changes)
		}

		cloud.stream = "event: approval.pending\ndata:\n\n"
		connected, err := s.receiveFeed(t.Context(), g)
		syntaxErr, ok := errors.AsType[*jsontext.SyntacticError](err)
		if !connected || !ok || !errors.Is(syntaxErr, io.ErrUnexpectedEOF) {
			t.Fatalf(
				"receiveFeed = %v, %v, want true and *jsontext.SyntacticError wrapping io.ErrUnexpectedEOF for the named event",
				connected,
				err,
			)
		}
	})

	t.Run("Should stay signed out on restart after logout (UT-116)", func(t *testing.T) {
		t.Parallel()
		cloud := accountCloudStub{}
		s, store, clock := newAccountTest(t, &cloud, new(signedInInstallation()))
		// UT-093. Safety Invariant 11. An old account stream has one final eviction notice.
		sub, err := s.Subscribe("")
		if err != nil {
			t.Fatal(err)
		}
		defer sub.Close()
		if err := s.Logout(t.Context()); err != nil {
			t.Fatal(err)
		}
		select {
		case <-sub.Done:
			if event := sub.Eviction(); event == nil || event.Event != "account.changed" || !event.Data.EvictRemote {
				t.Fatalf("account eviction = %+v", event)
			}
		default:
			t.Fatal("the old account stream remained open after sign-out")
		}
		s.Close()
		reopened, err := New(
			t.Context(),
			store,
			&cloud,
			t.TempDir(),
			WithClock(clock),
			WithKeyring(&accountKeyringStub{}),
		)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(reopened.Close)
		if reopened.Status().State != SignedOut {
			t.Fatalf("reopened state = %s", reopened.Status().State)
		}
	})

	t.Run("Should sign out and close the account lifetime with a locked keyring", func(t *testing.T) {
		// RC-12: Local sign-out closes account access even when the credential cannot be sent to Cloud.
		t.Parallel()
		installation := signedInInstallation()
		installation.InstallationID = "ins_test"
		store := &accountStoreStub{state: installation}
		cloud := &accountCloudStub{logout: func() error {
			t.Error("cloud logout called without credentials")
			return nil
		}}
		s, err := New(t.Context(), store, cloud, t.TempDir(), WithKeyring(&accountKeyringStub{locked: true}),
			WithClock(clockwork.NewFakeClockAt(accountTestTime())))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(s.Close)
		lifetime, _, err := s.SessionLifetime()
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Logout(t.Context()); err != nil {
			t.Fatal(err)
		}
		if state := store.current(); lifetime.Err() == nil || state.State != SignedOut || state.AccountID != "" {
			t.Fatalf("local sign-out did not clear the account: %+v", state)
		}
	})
}

func TestAccountDeviceRename(t *testing.T) {
	t.Parallel()
	rename := func(t *testing.T, id string) (*Service, *accountStoreStub, uint64, remoteproto.AccountDevice) {
		t.Helper()
		cloud := &deviceRenameCloudStub{
			refresh: func() (remoteproto.DeviceSessionTokens, error) { return testTokens(), nil }}
		s, store, _ := newAccountTest(t, cloud, new(signedInInstallation()))
		s.mu.Lock()
		before := s.generation.sequence
		s.mu.Unlock()
		device, err := s.PatchDevice(t.Context(), id, remoteproto.AccountDevicePatch{Name: new("Studio laptop")})
		if err != nil {
			t.Fatal(err)
		}
		return s, store, before, device
	}
	t.Run("Should refresh the cached name and emit a profile change when renaming this device", func(t *testing.T) {
		t.Parallel()
		s, store, before, device := rename(t, "dev_test")
		if device.Name != "Studio laptop" || s.Status().Profile.Device.Name != "Studio laptop" ||
			store.current().Profile.Device.Name != "Studio laptop" {
			t.Fatalf("device %+v, cached %q, persisted %q",
				device, s.Status().Profile.Device.Name, store.current().Profile.Device.Name)
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.generation.sequence != before+1 ||
			s.generation.rendered[s.generation.sequence%accountReplayLimit].Data.Kind != changeProfile {
			t.Fatalf("account events after rename: sequence %d -> %d", before, s.generation.sequence)
		}
	})
	t.Run("Should leave the cached profile unchanged when renaming another device", func(t *testing.T) {
		t.Parallel()
		s, store, before, device := rename(t, "dev_other")
		if device.Name != "Studio laptop" || s.Status().Profile.Device.Name != "" ||
			store.current().Profile.Device.Name != "" {
			t.Fatalf("device %+v, cached %q, persisted %q",
				device, s.Status().Profile.Device.Name, store.current().Profile.Device.Name)
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.generation.sequence != before {
			t.Fatalf("renaming another device emitted %d account events", s.generation.sequence-before)
		}
	})
}

type deviceRenameCloudStub struct {
	accountCloudStub
}

func (*deviceRenameCloudStub) PatchDevice(
	_ context.Context, _ cloudclient.Credentials, id string, patch remoteproto.AccountDevicePatch,
) (remoteproto.AccountDevice, error) {
	return remoteproto.AccountDevice{ID: remoteproto.DeviceID(id), Name: *patch.Name}, nil
}

func TestLauncherAccountToken(t *testing.T) {
	t.Parallel()

	t.Run("Should exchange a launcher token only for the current daemon lifetime", func(t *testing.T) {
		// AST-003: A source-token installation needs launcher reinjection, even with the same home.
		t.Parallel()
		home := t.TempDir()
		ring := &accountKeyringStub{}
		store := &accountStoreStub{state: Installation{InstallationID: "ins_test", State: SignedOut}}
		cloud := &launcherTokenCloudStub{}
		options := []Option{WithKeyring(ring), WithClock(clockwork.NewFakeClockAt(accountTestTime()))}
		start := func(token string) *Service {
			t.Helper()
			s, err := New(t.Context(), store, cloud, home, append(options, WithAccountToken(token))...)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(s.Close)
			return s
		}
		s := start("fixture-launcher")
		if state := s.Status(); state.State != SignedIn || state.Source != SourceToken {
			t.Fatalf("launcher identity did not sign in: %+v", state)
		}
		if _, err := s.credentials.read(legacyTokenEntry, "ins_test"); !errors.Is(err, keyring.ErrNotFound) {
			t.Fatal("launcher credential was written to the keyring")
		}
		s.Close()
		// A previous implementation may have left a token on disk.
		if err := s.credentials.write(legacyTokenEntry, "ins_test", "fixture-legacy"); err != nil {
			t.Fatal(err)
		}
		restarted := start("")
		if state := restarted.Status(); state.State != ReauthRequired || state.SignedOutReason != "session_invalid" ||
			cloud.calls.Load() != 1 {
			t.Fatalf("restart without launcher token: %+v, exchanges %d", state, cloud.calls.Load())
		}
		if _, err := restarted.credentials.read(legacyTokenEntry, "ins_test"); !errors.Is(err, keyring.ErrNotFound) {
			t.Fatal("legacy launcher credential remained in the keyring")
		}
		restarted.Close()
		if state := start("fixture-reinjected").Status(); state.State != SignedIn || state.Source != SourceToken ||
			cloud.calls.Load() != 2 {
			t.Fatalf("reinjected launcher token did not sign in: %+v, exchanges %d", state, cloud.calls.Load())
		}
	})

	t.Run("Should boot a token-sourced home with a locked keyring", func(t *testing.T) {
		// RC-11: The keyring cannot block boot when the previous identity came from the launcher.
		t.Parallel()
		installation := signedInInstallation()
		installation.InstallationID, installation.Source = "ins_test", SourceToken
		store := &accountStoreStub{state: installation}
		cloud := &launcherTokenCloudStub{}
		s, err := New(t.Context(), store, cloud, t.TempDir(), WithKeyring(&accountKeyringStub{locked: true}),
			WithClock(clockwork.NewFakeClockAt(accountTestTime())))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(s.Close)
		if state := s.Status(); state.State != ReauthRequired || cloud.calls.Load() != 0 {
			t.Fatalf("boot without a fresh launcher credential: %+v, exchanges %d", state, cloud.calls.Load())
		}
	})
}

type launcherTokenCloudStub struct {
	accountCloudStub
	calls atomic.Int32
}

func (s *launcherTokenCloudStub) ExchangeAccountToken(
	context.Context, string, string,
) (remoteproto.AccountTokenIdentity, error) {
	s.calls.Add(1)
	return remoteproto.AccountTokenIdentity{
		AccountID: testAccountID, TokenID: "atk_test", TokenName: "ci", Email: "pedro@example.com",
	}, nil
}

type accountStoreStub struct {
	mu    sync.Mutex
	state Installation
}

func (s *accountStoreStub) current() Installation {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state
}

func (s *accountStoreStub) ReadInstallationAccount(context.Context) (Installation, error) {
	return s.current(), nil
}

func (s *accountStoreStub) SaveInstallationAccount(_ context.Context, _ int64, state *Installation) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state = *state
	return nil
}

type accountKeyringStub struct {
	entries  sync.Map
	locked   bool
	readErr  error
	writeErr error
}

func (s *accountKeyringStub) Get(service, user string) (string, error) {
	if s.readErr != nil {
		return "", s.readErr
	}
	if s.locked {
		return "", errors.New("fixture keyring locked")
	}
	value, ok := s.entries.Load([2]string{service, user})
	if !ok {
		return "", keyring.ErrNotFound
	}
	return value.(string), nil
}

func (s *accountKeyringStub) Set(service, user, value string) error {
	if s.writeErr != nil {
		return s.writeErr
	}
	s.entries.Store([2]string{service, user}, value)
	return nil
}

func (s *accountKeyringStub) Delete(service, user string) error {
	if s.locked {
		return errors.New("fixture keyring locked")
	}
	s.entries.Delete([2]string{service, user})
	return nil
}

type accountFeedCloudStub struct {
	accountCloudStub
	stream string
}

func (s *accountFeedCloudStub) OpenAccountEvents(context.Context, cloudclient.Credentials) (io.ReadCloser, error) {
	return io.NopCloser(strings.NewReader(s.stream)), nil
}

func (*accountFeedCloudStub) Approvals(
	context.Context,
	cloudclient.Credentials,
) ([]remoteproto.AccountApproval, error) {
	return nil, nil
}

type accountCloudStub struct {
	Cloud
	start       func(string) (remoteproto.DeviceFlowResponse, error)
	poll        func(string) (remoteproto.DeviceFlowTokenResponse, error)
	cancelGrant func(string)
	enroll      func(remoteproto.DeviceEnrollRequest) (remoteproto.DeviceEnrollResponse, error)
	profile     func() (remoteproto.AccountSummary, error)
	patchEmail  func(cloudclient.Credentials, remoteproto.AccountEmailPatch) (remoteproto.AccountSummary, error)
	logout      func() error
	rotate      func(remoteproto.DeviceRefreshRequest) (remoteproto.DeviceSessionTokens, error)
	refresh     func() (remoteproto.DeviceSessionTokens, error)
}

func (s *accountCloudStub) StartDeviceFlow(
	_ context.Context,
	input remoteproto.DeviceFlowRequest,
) (remoteproto.DeviceFlowResponse, error) {
	return s.start(input.Provider)
}

func (s *accountCloudStub) PollDeviceFlow(_ context.Context, code string) (remoteproto.DeviceFlowTokenResponse, error) {
	return s.poll(code)
}

func (s *accountCloudStub) CancelDeviceFlow(_ context.Context, code string) error {
	s.cancelGrant(code)
	return nil
}

func (s *accountCloudStub) Enroll(
	_ context.Context,
	_ string,
	_ crypto.Signer,
	input remoteproto.DeviceEnrollRequest,
) (remoteproto.DeviceEnrollResponse, error) {
	return s.enroll(input)
}

func (s *accountCloudStub) Account(context.Context, cloudclient.Credentials) (remoteproto.AccountSummary, error) {
	if s.profile == nil {
		return remoteproto.AccountSummary{}, errors.New("test stub: cloud profile unavailable")
	}
	return s.profile()
}

func (s *accountCloudStub) PatchAccountEmail(
	_ context.Context, creds cloudclient.Credentials, patch remoteproto.AccountEmailPatch,
) (remoteproto.AccountSummary, error) {
	return s.patchEmail(creds, patch)
}

func (s *accountCloudStub) Refresh(
	_ context.Context, _ string, _ crypto.Signer, input remoteproto.DeviceRefreshRequest,
) (remoteproto.DeviceSessionTokens, error) {
	if s.rotate != nil {
		return s.rotate(input)
	}
	if s.refresh == nil {
		return remoteproto.DeviceSessionTokens{}, errors.New("test stub: cloud refresh unavailable")
	}
	return s.refresh()
}

func (*accountCloudStub) OpenAccountEvents(context.Context, cloudclient.Credentials) (io.ReadCloser, error) {
	return nil, errors.New("test stub: cloud account events unavailable")
}

func (*accountCloudStub) Approvals(
	context.Context,
	cloudclient.Credentials,
) ([]remoteproto.AccountApproval, error) {
	return nil, errors.New("test stub: cloud approvals unavailable")
}

func (s *accountCloudStub) Logout(context.Context, string, crypto.Signer) error {
	if s.logout != nil {
		return s.logout()
	}
	return nil
}

func accountTestTime() time.Time { return time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC) }

func TestSignInGate(t *testing.T) {
	t.Parallel()
	// UT-134. Safety Invariants 14 and 33 protect admission, stream lifetime and the offline deadline.
	t.Run("Should close the current operator lifetime once the signed policy expires", func(t *testing.T) {
		t.Parallel()
		cloud := testGateCloud(t, time.Hour, false)
		service, _, clock := newAccountTest(t, cloud, &Installation{State: SignedOut}, WithSignInRequired(true))
		assertTestGate(t, service, GateGrace, "policy")
		lifetime := service.OperatorLifetime()
		clock.Advance(time.Hour + time.Second)
		assertTestGate(t, service, GateEnforced, "")
		if !errors.Is(context.Cause(lifetime), ErrSignInRequired) || service.OperatorLifetime() != lifetime {
			t.Fatalf("operator lifetime was replaced or closed without the sign-in cause: %v", context.Cause(lifetime))
		}
	})

	for _, tc := range []struct {
		name    string
		until   time.Duration
		foreign bool
		enabled bool
		state   State
		want    string
	}{
		{name: "Should refuse an unknown signing key", until: time.Hour, foreign: true, enabled: true, state: SignedOut, want: GateEnforced},
		{name: "Should refuse an expired signed policy", until: -time.Second, enabled: true, state: SignedOut, want: GateEnforced},
		{name: "Should refuse grace after a device is revoked", until: time.Hour, enabled: true, state: ReauthRequired, want: GateEnforced},
		{name: "Should leave development admission open", until: time.Hour, state: SignedOut, want: GateOff},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			initial := Installation{State: tc.state, PreAccountInstall: true}
			if tc.state == ReauthRequired {
				initial.SignedOutReason = "device_revoked"
			}
			service, store, _ := newAccountTest(
				t,
				testGateCloud(t, tc.until, tc.foreign),
				&initial,
				WithSignInRequired(tc.enabled),
			)
			assertTestGate(t, service, tc.want, "")
			if tc.foreign && !store.current().GatePolicyFetchedAt.IsZero() {
				t.Fatal("unverified policy was recorded as first contact")
			}
		})
	}

	t.Run("Should persist the original offline deadline across errors and restart", func(t *testing.T) {
		t.Parallel()
		cloud := testGateCloud(t, time.Hour, false)
		cloud.failure.Store(
			&cloudclient.Failure{Code: "account_cloud_unreachable", Status: http.StatusServiceUnavailable},
		)
		service, store, clock := newAccountTest(t, cloud, &Installation{
			State: SignedOut, PreAccountInstall: true,
		}, WithSignInRequired(true))
		assertTestGate(t, service, GateGrace, "offline")
		original := store.current().OfflineGraceStartedAt
		if !original.Equal(clock.Now()) {
			t.Fatalf("offline grace started at %s", original)
		}
		service.Close()
		clock.Advance(3 * 24 * time.Hour)
		cloud.failure.Store(&cloudclient.Failure{Code: "cloud_unavailable", Status: http.StatusServiceUnavailable})
		restarted, err := New(t.Context(), store, cloud, t.TempDir(), WithClock(clock), WithSignInRequired(true))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(restarted.Close)
		assertTestGate(t, restarted, GateGrace, "offline")
		if got := store.current().OfflineGraceStartedAt; !got.Equal(original) {
			t.Fatalf("restart moved offline deadline: %s != %s", got, original)
		}
		clock.Advance(4*24*time.Hour + time.Second)
		assertTestGate(t, restarted, GateEnforced, "")
	})

	t.Run("Should end offline grace at the first verified policy", func(t *testing.T) {
		t.Parallel()
		cloud := testGateCloud(t, 0, false)
		cloud.failure.Store(&cloudclient.Failure{Status: http.StatusServiceUnavailable})
		service, store, clock := newAccountTest(t, cloud, &Installation{
			State: SignedOut, PreAccountInstall: true,
		}, WithSignInRequired(true))
		assertTestGate(t, service, GateGrace, "offline")
		service.Close()
		clock.Advance(2 * 24 * time.Hour)
		cloud.failure.Store(nil)
		restarted, err := New(t.Context(), store, cloud, t.TempDir(), WithClock(clock), WithSignInRequired(true))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(restarted.Close)
		assertTestGate(t, restarted, GateEnforced, "")
	})

	t.Run("Should recover offline grace after a previously recorded failed fetch", func(t *testing.T) {
		t.Parallel()
		cloud := testGateCloud(t, 0, false)
		cloud.failure.Store(&cloudclient.Failure{Status: http.StatusProxyAuthRequired})
		service, store, _ := newAccountTest(t, cloud, &Installation{
			State: SignedOut, PreAccountInstall: true, GatePolicyFetchedAt: accountTestTime(),
		}, WithSignInRequired(true))
		assertTestGate(t, service, GateGrace, "offline")
		if !store.current().GatePolicyFetchedAt.IsZero() {
			t.Fatal("first contact without a verified policy was retained")
		}
	})

	t.Run("Should enforce sign-in immediately for a fresh offline home", func(t *testing.T) {
		t.Parallel()
		cloud := testGateCloud(t, 0, false)
		cloud.failure.Store(&cloudclient.Failure{Status: http.StatusServiceUnavailable})
		service, store, _ := newAccountTest(t, cloud, &Installation{State: SignedOut}, WithSignInRequired(true))
		assertTestGate(t, service, GateEnforced, "")
		if !store.current().OfflineGraceStartedAt.IsZero() {
			t.Fatal("fresh home recorded an offline grace deadline")
		}
	})

	t.Run("Should keep verified grace when a later policy fails verification", func(t *testing.T) {
		t.Parallel()
		service, store, clock := newAccountTest(t, testGateCloud(t, time.Hour, false),
			&Installation{State: SignedOut}, WithSignInRequired(true))
		assertTestGate(t, service, GateGrace, "policy")
		cached := store.current()
		lifetime := service.OperatorLifetime()
		clock.Advance(time.Minute)
		service.fetchGatePolicy(t.Context(), testGateCloud(t, 0, true))
		assertTestGate(t, service, GateGrace, "policy")
		if state := store.current(); state.GatePolicyJWS != cached.GatePolicyJWS ||
			state.GatePolicyKeys != cached.GatePolicyKeys || !state.GatePolicyFetchedAt.Equal(cached.GatePolicyFetchedAt) ||
			lifetime.Err() != nil {
			t.Fatalf("unverified policy displaced the working policy or operator lifetime: %v", lifetime.Err())
		}
	})

	for _, tc := range []struct {
		name  string
		setup func(*gateCloudStub)
	}{
		{"rate limiting", func(cloud *gateCloudStub) {
			cloud.failure.Store(&cloudclient.Failure{Status: http.StatusTooManyRequests})
		}},
		{"JWKS unavailability", func(cloud *gateCloudStub) {
			cloud.keysFailure.Store(&cloudclient.Failure{Status: http.StatusServiceUnavailable})
		}},
		{"a forbidden policy response", func(cloud *gateCloudStub) {
			cloud.failure.Store(&cloudclient.Failure{Status: http.StatusForbidden})
		}},
		{"a missing policy endpoint", func(cloud *gateCloudStub) {
			cloud.failure.Store(&cloudclient.Failure{Status: http.StatusNotFound})
		}},
		{"a proxy authentication response", func(cloud *gateCloudStub) {
			cloud.failure.Store(&cloudclient.Failure{Status: http.StatusProxyAuthRequired})
		}},
	} {
		t.Run("Should keep signed grace through "+tc.name, func(t *testing.T) {
			// RC-07: A failed policy verification fetch cannot revoke an unexpired signed grace.
			t.Parallel()
			cloud := testGateCloud(t, time.Hour, false)
			service, store, _ := newAccountTest(t, cloud, &Installation{State: SignedOut}, WithSignInRequired(true))
			assertTestGate(t, service, GateGrace, "policy")
			cached := store.current()
			lifetime := service.OperatorLifetime()
			tc.setup(cloud)
			service.fetchGatePolicy(t.Context(), cloud)
			assertTestGate(t, service, GateGrace, "policy")
			if state := store.current(); state.GatePolicyJWS != cached.GatePolicyJWS ||
				state.GatePolicyKeys != cached.GatePolicyKeys || !state.GatePolicyFetchedAt.Equal(cached.GatePolicyFetchedAt) ||
				lifetime.Err() != nil {
				t.Fatalf("temporary failure displaced the working policy or operator lifetime: %v", lifetime.Err())
			}
		})

		t.Run("Should keep offline grace available after "+tc.name, func(t *testing.T) {
			// RC-07: Only an authoritative response ends offline first-contact eligibility.
			t.Parallel()
			cloud := testGateCloud(t, 0, false)
			tc.setup(cloud)
			service, store, _ := newAccountTest(t, cloud, &Installation{
				State: SignedOut, PreAccountInstall: true,
			}, WithSignInRequired(true))
			assertTestGate(t, service, GateGrace, "offline")
			cloud.failure.Store(&cloudclient.Failure{Status: http.StatusServiceUnavailable})
			service.fetchGatePolicy(t.Context(), cloud)
			assertTestGate(t, service, GateGrace, "offline")
			if state := store.current(); !state.GatePolicyFetchedAt.IsZero() {
				t.Fatal("unavailable policy was recorded as first contact")
			}
		})
	}
}

type gateCloudStub struct {
	accountCloudStub
	policy      string
	keys        remoteproto.JWKS
	failure     atomic.Pointer[cloudclient.Failure]
	keysFailure atomic.Pointer[cloudclient.Failure]
}

func (s *gateCloudStub) GatePolicy(context.Context) (string, error) {
	if failure := s.failure.Load(); failure != nil {
		return "", failure
	}
	return s.policy, nil
}

func (s *gateCloudStub) JWKS(context.Context) (remoteproto.JWKS, error) {
	if failure := s.keysFailure.Load(); failure != nil {
		return remoteproto.JWKS{}, failure
	}
	return s.keys, nil
}

func testGateCloud(t *testing.T, until time.Duration, foreign bool) *gateCloudStub {
	t.Helper()
	signer := func(id string) *remoteproto.Signer {
		_, key, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		result, err := remoteproto.NewSigner(id, key)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	trusted := signer("trusted")
	issuer := trusted
	if foreign {
		issuer = signer("foreign")
	}
	now := accountTestTime()
	policy := remoteproto.GatePolicy{Mode: "enforce", IssuedAt: now.Unix()}
	if until != 0 {
		policy.Mode, policy.Until = "grace", new(now.Add(until))
	}
	token, err := issuer.SignGatePolicy(policy)
	if err != nil {
		t.Fatal(err)
	}
	return &gateCloudStub{policy: token, keys: remoteproto.JWKS{Keys: []remoteproto.JWK{trusted.PublicJWK()}}}
}

func assertTestGate(t *testing.T, service *Service, want, source string) {
	t.Helper()
	err := service.AdmitNewWork()
	if want == GateEnforced && !errors.Is(err, ErrSignInRequired) || want != GateEnforced && err != nil {
		t.Fatalf("gate %s admission = %v", want, err)
	}
	status := service.Status()
	if status.Gate != want || source == "" && status.Grace != nil ||
		source != "" && (status.Grace == nil || status.Grace.Source != source) {
		t.Fatalf("gate = %s, grace = %+v; want %s and %q", status.Gate, status.Grace, want, source)
	}
}

func signedInInstallation() Installation {
	profile, _ := testProfile()
	return Installation{
		State:           SignedIn,
		Source:          "session",
		AccountID:       testAccountID,
		Profile:         profile,
		LastValidatedAt: accountTestTime(),
	}
}

func newAccountTest(
	t *testing.T,
	cloud Cloud,
	initial *Installation,
	options ...Option,
) (*Service, *accountStoreStub, *clockwork.FakeClock) {
	t.Helper()
	initial.InstallationID = "ins_test"
	store := &accountStoreStub{state: *initial}
	clock := clockwork.NewFakeClockAt(accountTestTime())
	options = append([]Option{WithClock(clock), WithKeyring(&accountKeyringStub{})}, options...)
	s, err := New(t.Context(), store, cloud, t.TempDir(), options...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	if initial.State == SignedIn {
		if _, err := s.credentials.deviceKey(initial.AccountID, true); err != nil {
			t.Fatal(err)
		}
		if err := s.credentials.write(refreshEntry, initial.AccountID, "refresh"); err != nil {
			t.Fatal(err)
		}
	}
	return s, store, clock
}

func testGrant(provider string) (remoteproto.DeviceFlowResponse, error) {
	return remoteproto.DeviceFlowResponse{DeviceCode: provider, Interval: 1, ExpiresIn: 3}, nil
}

func testAuthorized(string) (remoteproto.DeviceFlowTokenResponse, error) {
	return remoteproto.DeviceFlowTokenResponse{
		AccountID:       testAccountID,
		EnrollmentToken: "enroll",
		Email:           "pedro@example.com",
	}, nil
}

func testProfile() (remoteproto.AccountSummary, error) {
	return remoteproto.AccountSummary{Email: "pedro@example.com", Plan: "free",
		Device: remoteproto.AccountDevice{ID: "dev_test", Admin: true}}, nil
}

func testEnroll(remoteproto.DeviceEnrollRequest) (remoteproto.DeviceEnrollResponse, error) {
	return remoteproto.DeviceEnrollResponse{DeviceID: "dev_test", Admin: true, DeviceSessionTokens: testTokens()}, nil
}

func testTokens() remoteproto.DeviceSessionTokens {
	return remoteproto.DeviceSessionTokens{AccessToken: "access", RefreshToken: "refresh"}
}

func requireSignedIn(t *testing.T, installation *Installation) {
	t.Helper()
	if installation.State != SignedIn || installation.Profile.Email != "pedro@example.com" ||
		installation.Profile.Plan != "free" {
		t.Fatalf("installation = %#v, want signed-in Free account", installation)
	}
}

func startTestLogin(t *testing.T, s *Service, provider string) Login {
	t.Helper()
	attempt, err := s.StartLogin(t.Context(), provider)
	if err != nil {
		t.Fatal(err)
	}
	return attempt
}

func advanceSignIn(t *testing.T, clock *clockwork.FakeClock) {
	t.Helper()
	blockAccountClock(t, clock, 2)
	clock.Advance(time.Second)
}

func blockAccountClock(t *testing.T, clock *clockwork.FakeClock, timers int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := clock.BlockUntilContext(ctx, timers); err != nil {
		t.Fatalf("wait for %d account timers: %v", timers, err)
	}
}

func awaitAccountTest[T any](t *testing.T, source <-chan T) T {
	t.Helper()
	select {
	case value, open := <-source:
		if !open {
			t.Fatal("account event stream closed")
		}
		return value
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for account operation")
		var zero T
		return zero
	}
}

func expectSignIn(t *testing.T, events <-chan SignInEvent, want SignInEvent) {
	t.Helper()
	for {
		event := awaitAccountTest(t, events)
		if event.State == want.State {
			if event != want {
				t.Fatalf("sign-in event = %#v, want %#v", event, want)
			}
			return
		}
	}
}
