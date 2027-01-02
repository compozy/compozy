// SPDX-License-Identifier: FSL-1.1-MIT

//go:build integration

package api_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Masterminds/semver/v3"
	"github.com/gorilla/websocket"
	"github.com/jonboulle/clockwork"

	"github.com/compozy/compozy/internal/cloud"
	"github.com/compozy/compozy/internal/cloud/api"
	"github.com/compozy/compozy/internal/cloud/auth"
	"github.com/compozy/compozy/internal/cloud/control"
	"github.com/compozy/compozy/internal/cloud/store"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/testutil/remotetest"
)

func TestCloudPublicEndpoints(t *testing.T) {
	t.Run("Should identify rate limit and drain responses from the selected replica", func(t *testing.T) {
		t.Parallel()
		draining := false
		router := api.NewRouter(nil, nil, func() bool { return true }, func() bool { return draining }, time.Now)
		router.SetDeployment("release", "cloud-1", "100")
		router.Routes().HandleFunc("/v1/test", func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusTooManyRequests)
		})
		for _, status := range []int{http.StatusTooManyRequests, http.StatusServiceUnavailable} {
			draining = status == http.StatusServiceUnavailable
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/v1/test", nil))
			if recorder.Code != status || recorder.Header().Get("X-Compozy-Cloud-Instance") != "cloud-1" {
				t.Fatalf("response = %d, %v, want %d from cloud-1", recorder.Code, recorder.Header(), status)
			}
		}
	})
	t.Run("Should require the minimum app version only on mobile enrollment and computer access", func(t *testing.T) {
		t.Parallel()
		router := api.NewRouter(nil, nil, func() bool { return true }, func() bool { return false }, time.Now)
		for _, path := range []string{"/v1/computers", "/v1/computers/cmp_1/grants", "/v1/mobile/token", "/v1/mobile/sign-in/apple", "/v1/devices/dev_1"} {
			router.Routes().
				HandleFunc(path, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
		}
		for _, tc := range []struct {
			method, path, platform, version string
			blocked                         bool
		}{
			{"GET", "/v1/computers", "ios", "1.9.0", true},
			{"GET", "/v1/computers", "android", "1.10.0", false},
			{"GET", "/v1/computers", "ios", "1.11.1", false},
			{"GET", "/v1/computers", "darwin", "0.1.0", false},
			{"GET", "/v1/computers", "", "", false},
			{"POST", "/v1/mobile/token", "android", "", true},
			{"POST", "/v1/mobile/sign-in/apple", "ios", "bad", true},
			{"POST", "/v1/computers/cmp_1/grants", "ios", "1.0.0", true},
			{"DELETE", "/v1/devices/dev_1", "android", "1.0.0", false},
		} {
			for _, floor := range []*semver.Version{nil, semver.MustParse("1.10.0")} {
				router.SetMobileMinVersion(floor)
				req := httptest.NewRequest(tc.method, tc.path, nil)
				req.Header.Set("X-Compozy-Platform", tc.platform)
				req.Header.Set("X-Compozy-Version", tc.version)
				recorder := httptest.NewRecorder()
				router.ServeHTTP(recorder, req)
				want := http.StatusNoContent
				if tc.blocked && floor != nil {
					want = http.StatusUpgradeRequired
				}
				if recorder.Code != want ||
					(want == http.StatusUpgradeRequired && !strings.Contains(recorder.Body.String(), remoteproto.AppUpdateRequired)) {
					t.Fatalf("%+v, floor %v returned %d %s", tc, floor, recorder.Code, recorder.Body.String())
				}
			}
		}
	})
	t.Parallel()

	t.Run("Should serve readiness and sign policy with a key from both JWKS routes (UT-127)", func(t *testing.T) {
		t.Parallel()
		db := remotetest.NewDatabase(t)
		db.Migrate(t)
		clock := clockwork.NewFakeClockAt(time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC))
		active := remotetest.NewSigner(t, "new")
		overlap := remotetest.NewSigner(t, "old")
		keys, err := api.NewSigningKeys(active, []remoteproto.JWK{overlap.PublicJWK()})
		if err != nil {
			t.Fatal(err)
		}
		replica := remotetest.StartReplica(t, cloud.Config{
			Postgres: db.Config(t, "api"), Keys: keys, Now: clock.Now,
			Revision: "release", Instance: "cloud-1", DeployedAt: "100",
		}, nil)
		client, baseURL := replica.Server.Client(), replica.Server.URL
		body, headers := getCloud(t, client, baseURL+"/healthz")
		if headers.Get("X-Compozy-Cloud-Revision") != "release" ||
			headers.Get("X-Compozy-Cloud-Instance") != "cloud-1" ||
			headers.Get("X-Compozy-Cloud-Settings") != "100" {
			t.Fatalf("unexpected deployment headers: %v", headers)
		}
		if body != `{"status":"ok"}` {
			t.Fatalf("health response = %s", body)
		}

		jwks, _ := getCloud(t, client, baseURL+"/v1/jwks")
		wellKnown, _ := getCloud(t, client, baseURL+"/.well-known/jwks.json")
		if jwks != wellKnown {
			t.Fatalf("JWKS aliases differ: %s and %s", jwks, wellKnown)
		}
		var keySet remoteproto.JWKS
		if err := json.Unmarshal([]byte(jwks), &keySet); err != nil || len(keySet.Keys) != 2 ||
			keySet.Keys[0].Kid != "new" || keySet.Keys[1].Kid != "old" {
			t.Fatalf("public keys = %+v, %v", keySet, err)
		}
		verifier, err := remoteproto.NewJWSVerifier(remoteproto.CloudIssuer, keySet, nil)
		if err != nil {
			t.Fatal(err)
		}

		signed, header := getCloud(t, client, baseURL+"/v1/gate-policy")
		if header.Get("Content-Type") != "application/jose" {
			t.Fatalf("signed policy content type = %s", header.Get("Content-Type"))
		}
		policy, err := verifier.VerifyGatePolicy(t.Context(), signed, clock.Now())
		if err != nil || policy.Mode != remoteproto.GateEnforce || policy.Until != nil {
			t.Fatalf("default policy = %+v, %v", policy, err)
		}

		until := clock.Now().Add(time.Hour)
		updated := remoteproto.GatePolicy{Mode: remoteproto.GateGrace, Until: &until, Message: "m"}
		for range 2 {
			if err := replica.App.Store.SetGatePolicy(
				t.Context(),
				"admin:operator@example.test",
				updated,
				clock.Now(),
			); err != nil {
				t.Fatalf("set gate policy: %v", err)
			}
		}
		signed, _ = getCloud(t, client, baseURL+"/v1/gate-policy")
		policy, err = verifier.VerifyGatePolicy(t.Context(), signed, clock.Now())
		if err != nil || !policy.GraceAt(clock.Now()) || !policy.Until.Equal(until) || policy.Message != "m" {
			t.Fatalf("signed grace policy = %+v, %v", policy, err)
		}
		assertGateAudit(t, db)
		tampered := strings.Split(signed, ".")
		if len(tampered) != 3 {
			t.Fatalf("expected compact JWS")
		}
		tampered[1] = base64.RawURLEncoding.EncodeToString([]byte(`{"mode":"enforce","until":null}`))
		_, err = verifier.VerifyGatePolicy(t.Context(), strings.Join(tampered, "."), clock.Now())
		if !errors.Is(err, remoteproto.ErrGatePolicyInvalid) {
			t.Fatalf("tampered policy = %v", err)
		}
	})

	t.Run("Should stay ready while a request holds the last database connection", func(t *testing.T) {
		// A busy replica must not leave the edge, because the other replicas would then fail for the same load.
		t.Parallel()
		db, config := controlDatabase(t)
		config.Postgres = db.Config(t, "busy")
		config.Postgres.MaxConns = 1
		replica := remotetest.StartReplica(t, config, nil)
		ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
		defer cancel()
		err := replica.App.Store.Transaction(ctx, func(*store.Queries) error {
			// Anyone can read the public keys, so that read must not take a readiness connection either.
			for name, read := range map[string]func(context.Context) error{
				"gate policy": func(ctx context.Context) error {
					_, err := replica.App.Store.GatePolicy(ctx)
					return err
				},
				"public keys": func(ctx context.Context) error {
					_, err := replica.App.Store.RetiredSigningKeys(ctx)
					return err
				},
			} {
				short, stop := context.WithTimeout(ctx, 100*time.Millisecond)
				err := read(short)
				stop()
				if !errors.Is(err, context.DeadlineExceeded) {
					t.Errorf("%s request with no free connection = %v", name, err)
				}
			}
			body, _ := getCloud(t, replica.Server.Client(), replica.Server.URL+"/healthz")
			if body != `{"status":"ok"}` {
				t.Errorf("health response = %s", body)
			}
			samples := make(map[string]float64)
			for _, sample := range replica.App.Store.PoolSamples() {
				samples[sample.Name] = sample.Value
			}
			if samples["cloud_db_pool_in_use"] != 1 || samples["cloud_db_pool_max"] != 1 ||
				samples["cloud_db_pool_canceled_waits_total"] < 1 {
				t.Errorf("pool samples = %v", samples)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})
}

func getCloud(t *testing.T, client *http.Client, url string) (string, http.Header) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s: status %d, body %s, err %v", url, resp.StatusCode, body, err)
	}
	return string(body), resp.Header
}

func assertGateAudit(t *testing.T, db *remotetest.Database) {
	t.Helper()
	var count int
	query := "SELECT count(*) FROM " + db.Schema + ".security_events" +
		" WHERE type = 'gate_policy_changed' AND actor = 'admin:operator@example.test'"
	if err := db.Pool.QueryRow(t.Context(), query).Scan(&count); err != nil || count != 1 {
		t.Fatalf("gate policy audit count = %d, %v", count, err)
	}
}

func TestCloudComputerAdmission(t *testing.T) {
	t.Parallel()

	t.Run("Should bind grants to the owning account and active device key (IT-013)", func(t *testing.T) {
		t.Parallel()
		db, config := controlDatabase(t)
		now, signer := config.Now, config.Keys.Signer()
		db.SeedAccount(t, "acc_other")
		owner := db.SeedControlDevice(t, "acc_owner", "dev_owner", true, signer, now())
		other := db.SeedControlDevice(t, "acc_other", "dev_other", true, signer, now())
		hostKey := db.SeedControlComputer(t, owner.AccountID, "cmp_owner", now())
		replica := startControlReplica(t, db, "grants", config)
		const path = "/v1/computers/cmp_owner/grants"

		result := controlRequest(t, replica, now(), other, http.MethodPost, path, map[string]string{"route": "ssh"})
		result.requireError(t, http.StatusForbidden, "computer_not_owned")
		result = controlRequest(t, replica, now(), owner, http.MethodPost, path, map[string]string{"route": "cloud"})
		result.requireError(t, http.StatusPaymentRequired, "plan_required")
		result = controlRequest(t, replica, now(), owner, http.MethodPost, path, map[string]string{"route": "relay"})
		result.requireError(t, http.StatusBadRequest, "invalid_request")

		var grant control.Grant
		controlRequest(t, replica, now(), owner, http.MethodPost, path, map[string]string{"route": "ssh"}).
			decode(t, http.StatusOK, &grant)
		verifier, err := remoteproto.NewJWSVerifier(remoteproto.CloudIssuer, replica.App.Keys.JWKS(), nil)
		if err != nil {
			t.Fatal(err)
		}
		claims, err := verifier.VerifyGrant(t.Context(), grant.Grant, now())
		if err != nil || claims.Audience != "cmp_owner" || claims.AccountID != owner.AccountID ||
			claims.Subject != owner.ID || claims.Cnf.JKT != owner.JKT || claims.SecurityEpoch != 1 ||
			claims.Route != remoteproto.RouteSSH || claims.ExpiresAt-claims.IssuedAt != 60 ||
			!slices.Equal(claims.Scopes, remoteproto.HostScopes(true, false)) {
			t.Fatalf("grant claims = %+v, %v", claims, err)
		}
		endpoint := "ws" + strings.TrimPrefix(
			replica.Server.URL,
			"http",
		) + "/v1/computers/control?computer_id=cmp_owner"
		link, resp, err := websocket.DefaultDialer.DialContext(t.Context(), endpoint, nil)
		if err != nil {
			if resp != nil {
				if closeErr := resp.Body.Close(); closeErr != nil {
					t.Log(closeErr)
				}
			}
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := link.Close(); err != nil {
				t.Log(err)
			}
		})
		frame := remotetest.ReadControlMessage(t, link, 2*time.Second)
		var challenge remoteproto.ComputerChallenge
		if frame.Type != remoteproto.ControlChallenge || json.Unmarshal(frame.Data, &challenge) != nil ||
			challenge.Nonce == "" {
			t.Fatal("missing host challenge")
		}
		remotetest.SendControl(t, link, remoteproto.ControlAuthenticate, remoteproto.ComputerAuthentication{
			Signature: remoteproto.SignComputerChallenge(
				hostKey,
				remoteproto.CloudIssuer,
				"cmp_owner",
				challenge.Nonce,
			),
			BrowserScopes:       true,
			LegacySnapshotEpoch: claims.SecurityEpoch,
		})
		frame = remotetest.ReadControlMessage(t, link, 2*time.Second)
		var token string
		if frame.Type != remoteproto.ControlSnapshot || json.Unmarshal(frame.Data, &token) != nil {
			t.Fatal("missing security snapshot")
		}
		snapshot, err := verifier.VerifySnapshot(t.Context(), token)
		if err != nil || snapshot.SecurityEpoch <= claims.SecurityEpoch || len(snapshot.Devices) != 1 ||
			!slices.Equal(
				snapshot.Devices[0].Scopes,
				remoteproto.DefaultScopesFor(remoteproto.DeviceKindDesktop, true),
			) {
			t.Fatalf("capable snapshot = %+v, error = %v", snapshot, err)
		}
		controlRequest(
			t,
			replica,
			now(),
			owner,
			http.MethodPost,
			path,
			map[string]string{"route": "ssh"},
		).decode(t, http.StatusOK, &grant)
		renewed, err := verifier.VerifyGrant(t.Context(), grant.Grant, now())
		if err != nil ||
			!slices.Equal(renewed.Scopes, remoteproto.DefaultScopesFor(remoteproto.DeviceKindDesktop, true)) {
			t.Fatalf("renewed capable grant = %+v, error = %v", renewed, err)
		}
	})

	t.Run("Should move the Free slot from a revalidated reservation into the link (IT-014)", func(t *testing.T) {
		t.Parallel()
		db, config := controlDatabase(t)
		now := config.Now
		owner := db.SeedControlDevice(t, "acc_owner", "dev_owner", true, config.Keys.Signer(), now())
		replica := startControlReplica(t, db, "reservation", config)
		const reservations = "/v1/computers/reservations"
		var first, previous store.SlotReservation
		controlRequest(t, replica, now(), owner, http.MethodPost, reservations, nil).
			decode(t, http.StatusCreated, &first)
		controlRequest(t, replica, now(), owner, http.MethodPost, reservations,
			map[string]string{"previous_reservation_id": first.ID}).decode(t, http.StatusCreated, &previous)
		if first.ID == "" || previous.ID != first.ID || !previous.ExpiresAt.Equal(first.ExpiresAt) {
			t.Fatalf("revalidated reservation = %+v, initial %+v", previous, first)
		}
		var token control.LinkToken
		controlRequest(t, replica, now(), owner, http.MethodPost, "/v1/computers/link-tokens",
			map[string]string{"reservation_id": first.ID}).decode(t, http.StatusCreated, &token)
		var link, retry struct {
			ID      remoteproto.ComputerID `json:"computer_id"`
			Account string                 `json:"account_id"`
		}
		linkRequest := newComputerLinkRequest(t, token.Token)
		controlRequest(
			t,
			replica,
			now(),
			remotetest.ControlDevice{},
			http.MethodPost,
			"/v1/computers/link",
			linkRequest,
		).
			decode(t, http.StatusOK, &link)
		controlRequest(
			t,
			replica,
			now(),
			remotetest.ControlDevice{},
			http.MethodPost,
			"/v1/computers/link",
			linkRequest,
		).
			decode(t, http.StatusOK, &retry)
		if link.ID == "" || link.Account != owner.AccountID || retry != link {
			t.Fatalf("link = %+v, retry %+v", link, retry)
		}
		controlRequest(t, replica, now(), remotetest.ControlDevice{}, http.MethodPost, "/v1/computers/link",
			newComputerLinkRequest(t, token.Token)).requireError(t, http.StatusConflict, "link_token_used")
		controlRequest(t, replica, now(), owner, http.MethodPost, reservations, nil).
			requireError(t, http.StatusPaymentRequired, "plan_limit_reached")
		controlRequest(t, replica, now(), owner, http.MethodDelete, "/v1/computers/"+string(link.ID), nil).
			requireEmpty(t, http.StatusNoContent)

		var replacement store.SlotReservation
		controlRequest(t, replica, now(), owner, http.MethodPost, reservations,
			map[string]string{"previous_reservation_id": first.ID}).decode(t, http.StatusCreated, &replacement)
		if replacement.ID == "" || replacement.ID == first.ID {
			t.Fatalf("the consumed reservation was reused: %+v", replacement)
		}
		controlRequest(t, replica, now(), owner, http.MethodDelete, reservations+"/"+replacement.ID, nil).
			requireEmpty(t, http.StatusNoContent)
		controlRequest(t, replica, now(), owner, http.MethodPost, reservations,
			map[string]string{"previous_reservation_id": replacement.ID}).decode(t, http.StatusCreated, &previous)
		if previous.ID == replacement.ID {
			t.Fatalf("the released reservation was reused: %+v", previous)
		}
	})

	t.Run("Should give concurrent Free requests at most one slot across replicas (IT-015)", func(t *testing.T) {
		t.Parallel()
		db, config := controlDatabase(t)
		now := config.Now
		owner := db.SeedControlDevice(t, "acc_owner", "dev_owner", true, config.Keys.Signer(), now())
		first := startControlReplica(t, db, "first", config)
		second := startControlReplica(t, db, "second", config)
		barrier := make(chan struct{})
		type response struct {
			result controlTestResponse
			err    error
		}
		results := make(chan response, 2)
		var arrived sync.WaitGroup
		arrived.Add(2)
		for _, replica := range []*remotetest.Replica{first, second} {
			ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
			defer cancel()
			req := newControlRequest(t, ctx, replica, now(), owner, http.MethodPost, "/v1/computers/reservations", nil)
			go func() {
				arrived.Done()
				<-barrier
				result, err := sendControlRequest(replica, req)
				results <- response{result: result, err: err}
			}()
		}
		arrived.Wait()
		close(barrier)
		var statuses []int
		for range 2 {
			response := <-results
			if response.err != nil {
				t.Fatal(response.err)
			}
			result := response.result
			statuses = append(statuses, result.status)
			if result.status == http.StatusCreated {
				var reservation store.SlotReservation
				result.decode(t, http.StatusCreated, &reservation)
				if reservation.ID == "" || reservation.ExpiresAt.Sub(now()) != 15*time.Minute {
					t.Fatalf("reservation = %+v", reservation)
				}
			} else {
				result.requireError(t, http.StatusPaymentRequired, "plan_limit_reached")
			}
		}
		slices.Sort(statuses)
		if !slices.Equal(statuses, []int{http.StatusCreated, http.StatusPaymentRequired}) {
			t.Fatalf("two replica statuses = %v", statuses)
		}
	})
}

func TestCloudComputerPlan(t *testing.T) {
	t.Parallel()
	t.Run(
		"Should retain the most recently used computer on Free and promote the next when it is disabled",
		func(t *testing.T) {
			t.Parallel()
			db, config := controlDatabase(t)
			now := config.Now
			owner := db.SeedControlDevice(t, "acc_owner", "dev_owner", true, config.Keys.Signer(), now())
			firstKey := db.SeedControlComputer(t, owner.AccountID, "cmp_first", now())
			db.SeedControlComputer(t, owner.AccountID, "cmp_second", now().Add(-time.Hour))
			db.Exec(
				t,
				"INSERT INTO %s.subscriptions (id, source, account_id, status, ends_at) VALUES ('sub', 'complimentary', $1, 'active', $2)",
				owner.AccountID,
				now().Add(time.Hour),
			)
			replica := startControlReplica(t, db, "plan", config)
			host := remotetest.AuthenticateControlLink(t, t.Context(), replica.Server.URL, "cmp_first", firstKey)
			initial := remotetest.ReadControlMessage(t, host, 2*time.Second)
			if initial.Type != remoteproto.ControlSnapshot {
				t.Fatalf("first authenticated control frame = %s", initial.Type)
			}
			remotetest.SendControl(t, host, remoteproto.ControlSessionMinted, remoteproto.SessionMinted{
				DeviceID: owner.ID, JKT: owner.JKT, At: now().Unix(),
			})
			remotetest.SendControl(
				t,
				host,
				remoteproto.ControlAck,
				remoteproto.SecurityAck{SecurityEpoch: initial.SecurityEpoch},
			)
			lease := remotetest.ReadControlMessage(t, host, 2*time.Second)
			if lease.Type != remoteproto.ControlLease || lease.SecurityEpoch != initial.SecurityEpoch {
				t.Fatalf("initial entitlement = %+v", lease)
			}
			var grant control.Grant
			controlRequest(t, replica, now(), owner, http.MethodPost, "/v1/computers/cmp_second/grants",
				map[string]string{"route": "cloud"}).decode(t, http.StatusOK, &grant)
			if grant.Grant == "" {
				t.Fatal("Pro did not issue a hosted grant")
			}
			db.Exec(t, "UPDATE %s.subscriptions SET ends_at = $1 WHERE id = 'sub'", now())
			assertPlanLimited(t, replica, now(), owner, "cmp_second")
			controlRequest(t, replica, now(), owner, http.MethodPost, "/v1/computers/cmp_second/grants",
				map[string]string{"route": "direct"}).requireError(t, http.StatusPaymentRequired, "plan_required")

			path := "/v1/computers/cmp_first"
			patch := []byte(`{"remote_enabled":false}`)
			req := newControlRequest(
				t,
				t.Context(),
				replica,
				now(),
				remotetest.ControlDevice{},
				http.MethodPatch,
				path,
				patch,
			)
			proof, err := remoteproto.SignComputerProof(
				firstKey,
				req.Method,
				remoteproto.CloudIssuer+path,
				patch,
				now(),
			)
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set(remoteproto.ComputerProofHeader, proof)
			result, err := sendControlRequest(replica, req)
			if err != nil {
				t.Fatal(err)
			}
			var disabled control.Computer
			result.decode(t, http.StatusOK, &disabled)
			if disabled.ID != "cmp_first" || disabled.RemoteEnabled {
				t.Fatalf("disabled = %+v", disabled)
			}
			assertPlanLimited(t, replica, now(), owner, "")
			controlRequest(t, replica, now(), owner, http.MethodPost, "/v1/computers/cmp_second/grants",
				map[string]string{"route": "ssh"}).decode(t, http.StatusOK, &grant)
			replay := newControlRequest(
				t,
				t.Context(),
				replica,
				now(),
				remotetest.ControlDevice{},
				http.MethodPatch,
				path,
				patch,
			)
			replay.Header.Set(remoteproto.ComputerProofHeader, proof)
			result, err = sendControlRequest(replica, replay)
			if err != nil {
				t.Fatal(err)
			}
			result.requireError(t, http.StatusUnauthorized, "computer_proof_replayed")
		},
	)
}

func TestCloudDeviceTrust(t *testing.T) {
	t.Parallel()

	t.Run("Should require current admin trust and issue narrowed grants after an epoch change", func(t *testing.T) {
		t.Parallel()
		db, config := controlDatabase(t)
		now, signer := config.Now, config.Keys.Signer()
		owner := db.SeedControlDevice(t, "acc_owner", "dev_owner", true, signer, now())
		member := db.SeedControlDevice(t, "acc_owner", "dev_member", false, signer, now())
		db.SeedControlComputer(t, owner.AccountID, "cmp_owner", now())
		replica := startControlReplica(t, db, "devices", config)
		const path = "/v1/devices/dev_member"
		patch := remoteproto.AccountDevicePatch{
			Admin: new(true), Scopes: map[remoteproto.ComputerID][]remoteproto.Scope{
				"cmp_owner": {remoteproto.ScopeSessions},
			},
		}
		controlRequest(t, replica, now(), member, http.MethodPatch, path, patch).
			requireError(t, http.StatusForbidden, "account_admin_required")
		var updated remoteproto.AccountDevice
		for range 2 {
			controlRequest(t, replica, now(), owner, http.MethodPatch, path, patch).decode(t, http.StatusOK, &updated)
			if updated.ID != member.ID || !updated.Admin || updated.ThisDevice {
				t.Fatalf("device after promotion = %+v", updated)
			}
		}
		var grant control.Grant
		controlRequest(t, replica, now(), member, http.MethodPost, "/v1/computers/cmp_owner/grants",
			map[string]string{"route": "direct"}).decode(t, http.StatusOK, &grant)
		verifier, err := remoteproto.NewJWSVerifier(remoteproto.CloudIssuer, replica.App.Keys.JWKS(), nil)
		if err != nil {
			t.Fatal(err)
		}
		claims, err := verifier.VerifyGrant(t.Context(), grant.Grant, now())
		if err != nil || claims.SecurityEpoch != 2 ||
			!slices.Equal(claims.Scopes, []remoteproto.Scope{remoteproto.ScopeSessions}) {
			t.Fatalf("grant after narrowing = %+v, %v", claims, err)
		}
		controlRequest(t, replica, now(), owner, http.MethodDelete, path, nil).requireEmpty(t, http.StatusNoContent)
		controlRequest(t, replica, now(), member, http.MethodPost, "/v1/computers/cmp_owner/grants",
			map[string]string{"route": "direct"}).requireError(t, http.StatusForbidden, "device_revoked")
		assertDeviceSecurityEvents(t, db, owner.AccountID)
	})

	t.Run(
		"Should let members rename only themselves and admins rename any device without an epoch change",
		func(t *testing.T) {
			t.Parallel()
			db, config := controlDatabase(t)
			now, signer := config.Now, config.Keys.Signer()
			owner := db.SeedControlDevice(t, "acc_owner", "dev_owner", true, signer, now())
			member := db.SeedControlDevice(t, "acc_owner", "dev_member", false, signer, now())
			replica := startControlReplica(t, db, "device-names", config)
			epoch := func() int64 {
				t.Helper()
				var value int64
				if err := db.Pool.QueryRow(t.Context(), "SELECT security_epoch FROM "+db.Schema+
					".accounts WHERE id = $1", owner.AccountID).Scan(&value); err != nil {
					t.Fatal(err)
				}
				return value
			}
			before := epoch()
			rename := func(name string) remoteproto.AccountDevicePatch {
				return remoteproto.AccountDevicePatch{Name: new(name)}
			}
			var renamed remoteproto.AccountDevice
			controlRequest(
				t,
				replica,
				now(),
				member,
				http.MethodPatch,
				"/v1/devices/dev_member",
				rename("  Member laptop "),
			).
				decode(t, http.StatusOK, &renamed)
			if renamed.ID != member.ID || renamed.Name != "Member laptop" || !renamed.ThisDevice {
				t.Fatalf("member self-rename = %+v", renamed)
			}
			controlRequest(t, replica, now(), member, http.MethodPatch, "/v1/devices/dev_owner", rename("Taken over")).
				requireError(t, http.StatusForbidden, "account_admin_required")
			controlRequest(
				t,
				replica,
				now(),
				owner,
				http.MethodPatch,
				"/v1/devices/dev_member",
				rename("Shared tablet"),
			).
				decode(t, http.StatusOK, &renamed)
			if renamed.ID != member.ID || renamed.Name != "Shared tablet" || renamed.ThisDevice {
				t.Fatalf("admin rename = %+v", renamed)
			}
			for _, name := range []string{"   ", strings.Repeat("a", 129), "bad\\u0007name"} {
				controlRequest(t, replica, now(), owner, http.MethodPatch, "/v1/devices/dev_member",
					[]byte(`{"name":"`+name+`"}`)).requireError(t, http.StatusBadRequest, "invalid_request")
			}
			var directory struct {
				Devices []remoteproto.AccountDevice `json:"devices"`
			}
			controlRequest(t, replica, now(), owner, http.MethodGet, "/v1/devices", nil).
				decode(t, http.StatusOK, &directory)
			names := make(map[remoteproto.DeviceID]string, len(directory.Devices))
			for _, device := range directory.Devices {
				names[device.ID] = device.Name
			}
			if names[member.ID] != "Shared tablet" || names[owner.ID] == "Taken over" {
				t.Fatalf("device names after renames = %v", names)
			}
			if after := epoch(); after != before {
				t.Fatalf("security epoch moved from %d to %d on rename", before, after)
			}
		},
	)
}

// A phone gets sessions:operate and no more, on computers that enforce the mobile gate only.
func TestCloudMobileGate(t *testing.T) {
	t.Parallel()

	t.Run("Should grant a phone only on a computer that reports the mobile gate (UT-013, IT-033)", func(t *testing.T) {
		t.Parallel()
		db, config := controlDatabase(t)
		now, signer := config.Now, config.Keys.Signer()
		owner := db.SeedControlDevice(t, "acc_owner", "dev_owner", true, signer, now())
		phone := seedPhone(t, db, config, "dev_phone")
		key := db.SeedControlComputer(t, owner.AccountID, "cmp_owner", now())
		giveControlPro(t, db, owner.AccountID, now())
		replica := startControlReplica(t, db, "mobile-gate", config)
		routeGrant := func(device remotetest.ControlDevice, route remoteproto.RouteKind) controlTestResponse {
			t.Helper()
			return controlRequest(t, replica, now(), device, http.MethodPost, "/v1/computers/cmp_owner/grants",
				map[string]string{"route": string(route)})
		}
		// Business Rule 16. A phone connects only through the hosted route.
		grant := func(device remotetest.ControlDevice) controlTestResponse {
			t.Helper()
			if device.ID == phone.ID {
				return routeGrant(device, remoteproto.RouteCloud)
			}
			return routeGrant(device, remoteproto.RouteSSH)
		}
		requireDesktop := func() {
			t.Helper()
			var result control.Grant
			grant(owner).decode(t, http.StatusOK, &result)
			if result.Grant == "" {
				t.Fatal("the mobile gate stopped a desktop grant")
			}
		}

		grant(phone).requireError(t, http.StatusConflict, "computer_update_required")
		if snapshot := connectSnapshot(t, replica, "cmp_owner", key); snapshot.SecurityEpoch != 1 {
			t.Fatalf("security epoch of a computer without the gate = %d, want 1", snapshot.SecurityEpoch)
		}
		grant(phone).requireError(t, http.StatusConflict, "computer_update_required")
		requireDesktop()

		// The first report advances the epoch, so the computer accepts a snapshot with device kinds.
		for range 2 {
			snapshot := connectSnapshot(t, replica, "cmp_owner", key, remoteproto.CapabilityMobileGate)
			if snapshot.SecurityEpoch != 2 || len(snapshot.Devices) != 2 {
				t.Fatalf("snapshot of a gated computer = %+v, want epoch 2 and 2 devices", snapshot)
			}
			for _, device := range snapshot.Devices {
				want := remoteproto.SnapshotDevice{
					DeviceID: owner.ID, JKTs: []string{owner.JKT}, Admin: true, Kind: remoteproto.DeviceKindDesktop,
					Scopes: remoteproto.HostScopes(true, true),
				}
				if device.DeviceID == phone.ID {
					want = remoteproto.SnapshotDevice{
						DeviceID: phone.ID, JKTs: []string{phone.JKT}, Kind: remoteproto.DeviceKindMobile,
						Scopes: []remoteproto.Scope{remoteproto.ScopeSessions},
					}
				}
				if device.DeviceID != want.DeviceID || !slices.Equal(device.JKTs, want.JKTs) ||
					device.Admin != want.Admin || device.Kind != want.Kind || !slices.Equal(device.Scopes, want.Scopes) {
					t.Fatalf("snapshot device = %+v, want %+v", device, want)
				}
			}
		}
		claims := decodeGrant(t, replica, grant(phone), now())
		if claims.Kind != remoteproto.DeviceKindMobile || claims.Subject != phone.ID || claims.SecurityEpoch != 2 ||
			claims.Route != remoteproto.RouteCloud ||
			!slices.Equal(claims.Scopes, []remoteproto.Scope{remoteproto.ScopeSessions}) {
			t.Fatalf("phone grant = %+v", claims)
		}
		for _, route := range []remoteproto.RouteKind{remoteproto.RouteSSH, remoteproto.RouteDirect} {
			routeGrant(phone, route).
				requireError(t, http.StatusForbidden, "operation_not_allowed_for_device_kind")
			var result control.Grant
			routeGrant(owner, route).decode(t, http.StatusOK, &result)
		}

		// A computer that goes back to an older version loses the phone grants.
		connectSnapshot(t, replica, "cmp_owner", key)
		grant(phone).requireError(t, http.StatusConflict, "computer_update_required")
		requireDesktop()
	})

	t.Run("Should intersect the scope rows of a phone with its ceiling (IT-009)", func(t *testing.T) {
		t.Parallel()
		db, config := controlDatabase(t)
		now := config.Now
		phone := seedPhone(t, db, config, "dev_phone")
		key := db.SeedControlComputer(t, phone.AccountID, "cmp_owner", now())
		giveControlPro(t, db, phone.AccountID, now())
		replica := startControlReplica(t, db, "mobile-scopes", config)
		sessions := []remoteproto.Scope{remoteproto.ScopeSessions}
		for _, tt := range []struct {
			name      string
			row, want []remoteproto.Scope
		}{
			{name: "absent", want: sessions},
			{name: "mixed", row: []remoteproto.Scope{remoteproto.ScopeSessions, remoteproto.ScopeTerminal}, want: sessions},
			{name: "disjoint", row: []remoteproto.Scope{remoteproto.ScopeTerminal, remoteproto.ScopeAdmin}},
			{name: "empty", row: []remoteproto.Scope{}},
		} {
			db.Exec(t, "DELETE FROM %s.device_scopes")
			if tt.row != nil {
				db.Exec(t, "INSERT INTO %s.device_scopes (device_id, computer_id, scopes) VALUES ($1, 'cmp_owner', $2)",
					string(phone.ID), tt.row)
			}
			snapshot := connectSnapshot(t, replica, "cmp_owner", key, remoteproto.CapabilityMobileGate)
			if len(snapshot.Devices) != 1 || !slices.Equal(snapshot.Devices[0].Scopes, tt.want) {
				t.Fatalf("snapshot with %s scope rows = %+v, want scopes %v", tt.name, snapshot.Devices, tt.want)
			}
			claims := decodeGrant(t, replica, controlRequest(t, replica, now(), phone, http.MethodPost,
				"/v1/computers/cmp_owner/grants", map[string]string{"route": string(remoteproto.RouteCloud)}), now())
			if claims.Kind != remoteproto.DeviceKindMobile || !slices.Equal(claims.Scopes, tt.want) {
				t.Fatalf("grant with %s scope rows = %+v, want scopes %v", tt.name, claims, tt.want)
			}
		}
	})

	t.Run("Should list what a phone needs to show each computer status (US-009, US-012)", func(t *testing.T) {
		t.Parallel()
		db, config := controlDatabase(t)
		now := config.Now
		owner := db.SeedControlDevice(t, "acc_owner", "dev_owner", true, config.Keys.Signer(), now())
		phone := seedPhone(t, db, config, "dev_phone")
		key := db.SeedControlComputer(t, owner.AccountID, "cmp_owner", now())
		replica := startControlReplica(t, db, "mobile-list", config)
		list := func(device remotetest.ControlDevice) control.Computer {
			t.Helper()
			var directory struct {
				Computers []control.Computer `json:"computers"`
			}
			controlRequest(t, replica, now(), device, http.MethodGet, "/v1/computers", nil).
				decode(t, http.StatusOK, &directory)
			if len(directory.Computers) != 1 {
				t.Fatalf("directory = %+v, want one computer", directory.Computers)
			}
			return directory.Computers[0]
		}
		allowed := func(computer control.Computer) bool {
			t.Helper()
			if computer.PhoneAccessAllowed == nil {
				t.Fatalf("the phone list has no phone access field: %+v", computer)
			}
			return *computer.PhoneAccessAllowed
		}

		// A computer that reports nothing has an empty list, not an absent one (Business Rule 20).
		before := list(phone)
		if !allowed(before) || before.Capabilities == nil || len(before.Capabilities) != 0 ||
			!before.LastSeenAt.IsZero() || before.Version != "0.8.0" {
			t.Fatalf("computer before its first control link = %+v", before)
		}
		connectSnapshot(t, replica, "cmp_owner", key, remoteproto.CapabilityMobileGate)
		after := list(phone)
		if !allowed(after) || !slices.Equal(after.Capabilities, []string{remoteproto.CapabilityMobileGate}) ||
			after.LastSeenAt.IsZero() || after.Version != "0.9.0" {
			t.Fatalf("computer after its control link = %+v", after)
		}
		db.Exec(t, "INSERT INTO %s.device_scopes (device_id, computer_id, scopes) VALUES ($1, 'cmp_owner', $2)",
			string(phone.ID), []remoteproto.Scope{remoteproto.ScopeTerminal})
		if allowed(list(phone)) {
			t.Fatal("the list admits a phone with no session scope on the computer")
		}

		// A desktop keeps the released record.
		desktop := list(owner)
		if desktop.PhoneAccessAllowed != nil || desktop.Capabilities != nil || !desktop.LastSeenAt.IsZero() ||
			desktop.Version != "0.8.0" {
			t.Fatalf("desktop record = %+v, want no phone fields", desktop)
		}
	})

	t.Run("Should refuse admin and extra scopes for a phone (UT-007, UT-008)", func(t *testing.T) {
		t.Parallel()
		db, config := controlDatabase(t)
		now := config.Now
		owner := db.SeedControlDevice(t, "acc_owner", "dev_owner", true, config.Keys.Signer(), now())
		phone := seedPhone(t, db, config, "dev_phone")
		db.SeedControlComputer(t, owner.AccountID, "cmp_owner", now())
		replica := startControlReplica(t, db, "mobile-patch", config)
		patch := func(input remoteproto.AccountDevicePatch) controlTestResponse {
			t.Helper()
			return controlRequest(t, replica, now(), owner, http.MethodPatch, "/v1/devices/dev_phone", input)
		}
		scopes := func(values ...remoteproto.Scope) map[remoteproto.ComputerID][]remoteproto.Scope {
			return map[remoteproto.ComputerID][]remoteproto.Scope{"cmp_owner": values}
		}
		for _, refused := range []remoteproto.AccountDevicePatch{
			{Name: new("Renamed"), Scopes: scopes(remoteproto.ScopeSessions, remoteproto.ScopeTerminal)},
			{Name: new("Renamed"), Admin: new(true)},
		} {
			patch(refused).requireError(t, http.StatusBadRequest, "scope_not_allowed_for_device_kind")
		}
		var name string
		var admin bool
		var epoch, rows int64
		if err := db.Pool.QueryRow(t.Context(), "SELECT d.name, d.admin, a.security_epoch, (SELECT count(*) FROM "+
			db.Schema+".device_scopes) FROM "+db.Schema+".devices d JOIN "+db.Schema+
			".accounts a ON a.id = d.account_id WHERE d.id = $1", string(phone.ID)).
			Scan(&name, &admin, &epoch, &rows); err != nil {
			t.Fatal(err)
		}
		if name != "dev_phone" || admin || epoch != 1 || rows != 0 {
			t.Fatalf(
				"phone after refused patches = name %q, admin %t, epoch %d, scope rows %d",
				name,
				admin,
				epoch,
				rows,
			)
		}
		var updated remoteproto.AccountDevice
		patch(remoteproto.AccountDevicePatch{Name: new("Renamed"), Scopes: scopes(remoteproto.ScopeSessions)}).
			decode(t, http.StatusOK, &updated)
		if updated.Name != "Renamed" || updated.Admin || updated.Kind != string(remoteproto.DeviceKindMobile) {
			t.Fatalf("phone after an allowed patch = %+v", updated)
		}
	})

	t.Run("Should refuse a phone on every route outside the mobile operation set (IT-032)", func(t *testing.T) {
		t.Parallel()
		f, stripe := newBillingFixture(t, nil)
		const email = "owner@example.test"
		desktop := newBillingDevice(t, f, email)
		phone := f.enrollMobile(
			t,
			auth.Google,
			remotetest.ProviderProfile{Subject: email, Email: email, Verified: true},
		)
		const refused = "operation_not_allowed_for_device_kind"
		var checked []string
		for _, pattern := range cloudRoutePatterns(t) {
			if api.MobileCloudOperations[pattern] || slices.Contains(nonDeviceCloudRoutes, pattern) {
				continue
			}
			method, path, _ := strings.Cut(pattern, " ")
			var input any
			if method == http.MethodPost || method == http.MethodPatch {
				input = struct{}{}
			}
			path = routeParameter.ReplaceAllString(path, "none")
			reply := remoteCloudRequest(t, f, phone.remoteTestDevice, method, path, input)
			if reply.StatusCode != http.StatusForbidden || !bytes.Contains(reply.body, []byte(refused)) {
				t.Errorf("%s: phone status = %d, want 403 %s; classify a new route", pattern, reply.StatusCode, refused)
			}
			checked = append(checked, pattern)
		}
		for _, pattern := range []string{
			"POST /v1/computers/link-tokens", "DELETE /v1/computers/{id}", "POST /v1/billing/portal",
		} {
			if !slices.Contains(checked, pattern) {
				t.Errorf("the route walk did not check %s", pattern)
			}
		}

		// The same routes keep their released behavior for a desktop.
		f.db.SeedControlComputer(t, desktop.account, "cmp_walk", f.clock.Now())
		remoteCloudRequest(t, f, desktop, http.MethodDelete, "/v1/computers/cmp_walk", nil).
			expect(t, http.StatusNoContent, "")
		reply := remoteCloudRequest(t, f, desktop, http.MethodPost, "/v1/computers/reservations", nil)
		reply.expect(t, http.StatusCreated, "id")
		remoteCloudRequest(t, f, desktop, http.MethodPost, "/v1/computers/link-tokens",
			map[string]string{"reservation_id": authJSON[store.SlotReservation](t, reply).ID}).
			expect(t, http.StatusCreated, "token")
		subscription := proStripeSub(f.clock.Now(), "sub_walk", desktop.account)
		stripe.Put(subscription)
		deliverStripeEvent(t, f, "evt_walk", stripeSubCreated, subscription.ID)
		remoteCloudRequest(t, f, desktop, http.MethodPost, "/v1/billing/portal", nil).
			expect(t, http.StatusOK, "billing.stripe.com")

		// A phone reaches the store routes. This cloud has no RevenueCat key, so the sync is unavailable.
		remoteCloudRequest(t, f, phone.remoteTestDevice, http.MethodPost, storePurchaseIntentPath, struct{}{}).
			expect(t, http.StatusOK, "already_pro")
		remoteCloudRequest(t, f, phone.remoteTestDevice, http.MethodPost, storeSyncPath, struct{}{}).
			expect(t, http.StatusServiceUnavailable, "cloud_unavailable")
	})
}

// nonDeviceCloudRoutes accept no device session: they are public, or they take a one-time secret,
// a computer proof, or a webhook signature.
var nonDeviceCloudRoutes = []string{
	"GET /v1/jwks", "GET /v1/gate-policy",
	"POST /v1/device-flow", "DELETE /v1/device-flow/{device_code}", "POST /v1/device-flow/token",
	"POST /v1/devices/enroll", "GET /v1/mobile/authorize", "POST /v1/mobile/token",
	"POST " + remoteproto.BrowserRedemptionPath, "POST " + remoteproto.AccountTokenExchangePath,
	"GET /v1/computers/control", "POST /v1/computers/{id}/revalidate",
	"POST /v1/computers/{id}/device-mutations", "POST /v1/computers/{id}/tunnel",
	"DELETE /v1/computers/{id}/{resource}",
	"POST /v1/computers/{id}/notifications", "GET /v1/computers/{id}/notifications/{event_id}",
	"POST /v1/billing/stripe-webhook", "POST /v1/billing/revenuecat-webhook",
	"POST /v1/agent-instance-moves/read",
}

var (
	routeRegistration = regexp.MustCompile(`mux\.Handle(?:Func)?\(\s*"([A-Z]+) (/[^"]*"|"\s*\+\s*remoteproto\.\w+)`)
	routeParameter    = regexp.MustCompile(`\{\w+\}`)
)

// cloudRoutePatterns reads the /v1 registrations of the api package. ServeMux has no route list, and
// a new route must not skip the phone check.
func cloudRoutePatterns(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	constants := map[string]string{
		"BrowserRedemptionPath":    remoteproto.BrowserRedemptionPath,
		"AccountTokenExchangePath": remoteproto.AccountTokenExchangePath,
	}
	var patterns []string
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		source, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, match := range routeRegistration.FindAllStringSubmatch(string(source), -1) {
			path := strings.TrimSuffix(match[2], `"`)
			if _, name, ok := strings.Cut(match[2], "remoteproto."); ok {
				if path = constants[name]; path == "" {
					t.Fatalf("%s registers the unknown path constant %s", file, name)
				}
			}
			if strings.HasPrefix(path, "/v1/") {
				patterns = append(patterns, match[1]+" "+path)
			}
		}
	}
	return patterns
}

func seedPhone(
	t *testing.T, db *remotetest.Database, config cloud.Config, id remoteproto.DeviceID,
) remotetest.ControlDevice {
	t.Helper()
	phone := db.SeedControlDevice(t, "acc_owner", id, false, config.Keys.Signer(), config.Now())
	db.Exec(t, "UPDATE %s.devices SET kind = 'mobile', platform = 'ios' WHERE id = $1", string(id))
	return phone
}

// giveControlPro gives the account the plan that the hosted route needs.
func giveControlPro(t *testing.T, db *remotetest.Database, account string, now time.Time) {
	t.Helper()
	db.Exec(t, `INSERT INTO %s.subscriptions (id, source, account_id, status, ends_at)
		VALUES ('sub', 'complimentary', $1, 'active', $2)`, account, now.Add(time.Hour))
}

// connectSnapshot opens a control link with the reported capabilities and returns its first snapshot.
func connectSnapshot(
	t *testing.T,
	replica *remotetest.Replica,
	id remoteproto.ComputerID,
	key ed25519.PrivateKey,
	capabilities ...string,
) remoteproto.SecuritySnapshot {
	t.Helper()
	link := remotetest.AuthenticateControlHello(t, replica, id, key, remoteproto.ComputerAuthentication{
		BrowserScopes: true, Version: "0.9.0", Capabilities: capabilities,
	})
	frame := remotetest.ReadControlMessage(t, link, 2*time.Second)
	var token string
	if frame.Type != remoteproto.ControlSnapshot || json.Unmarshal(frame.Data, &token) != nil {
		t.Fatalf("first authenticated control frame = %s, want a snapshot", frame.Type)
	}
	snapshot, err := cloudVerifier(t, replica).VerifySnapshot(t.Context(), token)
	if err != nil {
		t.Fatal(err)
	}
	return snapshot
}

func decodeGrant(
	t *testing.T, replica *remotetest.Replica, response controlTestResponse, now time.Time,
) remoteproto.GrantClaims {
	t.Helper()
	var grant control.Grant
	response.decode(t, http.StatusOK, &grant)
	claims, err := cloudVerifier(t, replica).VerifyGrant(t.Context(), grant.Grant, now)
	if err != nil {
		t.Fatal(err)
	}
	return claims
}

func cloudVerifier(t *testing.T, replica *remotetest.Replica) *remoteproto.JWSVerifier {
	t.Helper()
	verifier, err := remoteproto.NewJWSVerifier(remoteproto.CloudIssuer, replica.App.Keys.JWKS(), nil)
	if err != nil {
		t.Fatal(err)
	}
	return verifier
}

// UT-139 also covers the concrete producers of the device audit events.
func assertDeviceSecurityEvents(t *testing.T, db *remotetest.Database, account string) {
	t.Helper()
	var events []string
	err := db.Pool.QueryRow(t.Context(), "SELECT array_agg(type ORDER BY id) FROM "+db.Schema+
		".security_events WHERE account_id = $1", account).Scan(&events)
	want := []string{"device_admin_changed", "device_scopes_changed", "device_revoked"}
	if err != nil || !slices.Equal(events, want) {
		t.Fatalf("account device audit events = %v, %v", events, err)
	}
}

func assertPlanLimited(
	t *testing.T, replica *remotetest.Replica, now time.Time, owner remotetest.ControlDevice, id remoteproto.ComputerID,
) {
	t.Helper()
	var directory struct {
		Computers []control.Computer `json:"computers"`
	}
	controlRequest(t, replica, now, owner, http.MethodGet, "/v1/computers", nil).decode(t, http.StatusOK, &directory)
	if len(directory.Computers) != 2 {
		t.Fatalf("directory = %+v", directory.Computers)
	}
	for _, computer := range directory.Computers {
		if computer.PlanLimited != (computer.ID == id) {
			t.Fatalf("computer %s limited=%t, expected only %s limited", computer.ID, computer.PlanLimited, id)
		}
	}
}

func controlDatabase(t *testing.T) (*remotetest.Database, cloud.Config) {
	t.Helper()
	db := remotetest.NewDatabase(t)
	db.Migrate(t)
	db.SeedAccount(t, "acc_owner")
	clock := clockwork.NewFakeClockAt(time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC))
	return db, remotetest.ControlConfig(t, clock.Now, nil)
}

func startControlReplica(
	t *testing.T, db *remotetest.Database, name string, config cloud.Config,
) *remotetest.Replica {
	t.Helper()
	config.Postgres = db.Config(t, name)
	return remotetest.StartReplica(t, config, nil)
}

func newComputerLinkRequest(t *testing.T, token string) any {
	t.Helper()
	public, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	jwk, err := remoteproto.NewPublicJWK(public)
	if err != nil {
		t.Fatal(err)
	}
	return struct {
		control.LinkRequest
		LinkToken string `json:"link_token"`
	}{
		Name:          "host",
		Platform:      "linux_x86_64",
		Version:       "0.8.0",
		ComputerJWK:   jwk,
		TLSRootSHA256: strings.Repeat("a", 64),
		LinkToken:     token,
	}
}

type controlTestResponse struct {
	status int
	body   []byte
}

func (r controlTestResponse) decode(t *testing.T, status int, value any) {
	t.Helper()
	if r.status != status {
		t.Fatalf("request status=%d, want %d: %s", r.status, status, r.body)
	}
	if err := json.Unmarshal(r.body, value); err != nil {
		t.Fatalf("decode HTTP response: %v", err)
	}
}

func (r controlTestResponse) requireError(t *testing.T, status int, code string) {
	t.Helper()
	var failure api.ErrorResponse
	r.decode(t, status, &failure)
	if failure.Code != code || failure.Error == "" {
		t.Fatalf("request error = %+v, want %s", failure, code)
	}
}

func (r controlTestResponse) requireEmpty(t *testing.T, status int) {
	t.Helper()
	if r.status != status || len(r.body) != 0 {
		t.Fatalf("request status=%d body=%s, want %d and an empty body", r.status, r.body, status)
	}
}

func controlRequest(
	t *testing.T,
	replica *remotetest.Replica,
	now time.Time,
	device remotetest.ControlDevice,
	method, path string,
	body any,
) controlTestResponse {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()
	request := newControlRequest(t, ctx, replica, now, device, method, path, body)
	result, err := sendControlRequest(replica, request)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func newControlRequest(
	t *testing.T, ctx context.Context, replica *remotetest.Replica, now time.Time,
	device remotetest.ControlDevice, method, path string, body any,
) *http.Request {
	t.Helper()
	var data []byte
	switch body := body.(type) {
	case nil:
	case []byte:
		data = body
	default:
		var err error
		data, err = json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, replica.Server.URL+path, bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if data != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if device.Access != "" {
		device.AuthorizeRequest(t, req, now)
	}
	return req
}

func sendControlRequest(replica *remotetest.Replica, req *http.Request) (controlTestResponse, error) {
	resp, err := replica.Server.Client().Do(req)
	if err != nil {
		return controlTestResponse{}, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	return controlTestResponse{status: resp.StatusCode, body: data}, err
}
