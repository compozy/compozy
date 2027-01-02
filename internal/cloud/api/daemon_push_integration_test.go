// SPDX-License-Identifier: FSL-1.1-MIT

//go:build integration && (darwin || linux)

package api_test

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json/v2"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/cli"
	"github.com/compozy/compozy/internal/cloud"
	"github.com/compozy/compozy/internal/cloud/push"
	"github.com/compozy/compozy/internal/cloud/store"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/testutil/acpmock"
	"github.com/compozy/compozy/internal/testutil/remotetest"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

const (
	pushFixturePrompt  = "Change the protected file"
	pushFixtureCommand = "Edit protected-by-operator.txt"
	// pushFixtureTitle is the name makeFixtureSession gives to its session.
	pushFixtureTitle = "Remote session"
	pushAPNsPath     = "/3/device/"
)

// pushDelivery is one message that reached the fake Apple service.
type pushDelivery struct {
	token, pushType, expiration string
	body                        []byte
	payload                     struct {
		APS struct {
			Alert struct {
				TitleKey  string   `json:"title-loc-key"`
				TitleArgs []string `json:"title-loc-args"`
			} `json:"alert"`
			MutableContent   int `json:"mutable-content"`
			ContentAvailable int `json:"content-available"`
		} `json:"aps"`
		Compozy map[string]string `json:"compozy"`
	}
}

// shows reports whether the alert names one title of the app. An empty computer means that the title names none.
func (d pushDelivery) shows(key, computer string) bool {
	alert := d.payload.APS.Alert
	if computer == "" {
		return alert.TitleKey == key && len(alert.TitleArgs) == 0
	}
	return alert.TitleKey == key && slices.Equal(alert.TitleArgs, []string{computer})
}

// pushServices plays Apple and Google, and keeps every byte that Compozy Cloud and both services receive.
type pushServices struct {
	t        testing.TB
	mu       sync.Mutex
	apple    []pushDelivery
	google   [][]byte
	captured bytes.Buffer
}

func (s *pushServices) capture(req *http.Request) ([]byte, error) {
	body, err := io.ReadAll(req.Body)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.captured.WriteString(req.URL.String() + "\n")
	s.captured.Write(body)
	s.captured.WriteByte('\n')
	return body, nil
}

func (s *pushServices) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	body, err := s.capture(req)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	switch token, apple := strings.CutPrefix(req.URL.Path, pushAPNsPath); {
	case apple:
		delivery := pushDelivery{
			token:      token,
			pushType:   req.Header.Get("apns-push-type"),
			expiration: req.Header.Get("apns-expiration"),
			body:       body,
		}
		if err := json.Unmarshal(body, &delivery.payload); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		s.mu.Lock()
		s.apple = append(s.apple, delivery)
		s.mu.Unlock()
		w.Header().Set("apns-id", "apns-fixture")
	case req.URL.Path == "/token":
		s.reply(w, `{"access_token":"fixture","expires_in":3600}`)
	default:
		s.mu.Lock()
		s.google = append(s.google, body)
		s.mu.Unlock()
		w.WriteHeader(http.StatusNotFound)
		s.reply(w, `{"error":{"status":"NOT_FOUND","details":[{"errorCode":"UNREGISTERED"}]}}`)
	}
}

func (s *pushServices) reply(w io.Writer, body string) {
	if _, err := io.WriteString(w, body); err != nil {
		s.t.Errorf("answer a push service request: %v", err)
	}
}

// recordCloud captures the requests of the daemon and the phones before the real cloud handles them.
func (s *pushServices) recordCloud(app *cloud.App) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodGet {
			body, err := s.capture(req)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			req.Body = io.NopCloser(bytes.NewReader(body))
		}
		app.ServeHTTP(w, req)
	})
}

func (s *pushServices) deliveries() []pushDelivery {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]pushDelivery(nil), s.apple...)
}

func (s *pushServices) googleRequests() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.google)
}

func (s *pushServices) bytes() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return bytes.Clone(s.captured.Bytes())
}

// awaitDelivery waits until Apple has count messages and returns the last one.
func (s *pushServices) awaitDelivery(t *testing.T, label string, count int) pushDelivery {
	t.Helper()
	var received []pushDelivery
	testutil.Eventually(t, label, 15*time.Second, func() bool {
		received = s.deliveries()
		return len(received) >= count
	})
	if len(received) != count {
		t.Fatalf("Apple received %d messages, want %d", len(received), count)
	}
	return received[count-1]
}

func newPushAuthFixture(t *testing.T) (authFixture, *pushServices) {
	t.Helper()
	services := &pushServices{t: t}
	server := httptest.NewServer(services)
	t.Cleanup(server.Close)
	tunnels := newHostedFakeCloudflare(t)
	f := newAuthFixtureWithReplica(
		t,
		func(t *testing.T, cfg cloud.Config, register func(*cloud.App)) *remotetest.Replica {
			cfg.HostedTunnels = tunnels.client
			cfg.Push = pushSenders(t, server, cfg.Now)
			return remotetest.StartLocalReplicaWithHandler(t, cfg, register, services.recordCloud)
		},
	)
	return f, services
}

func pushSenders(t *testing.T, server *httptest.Server, now func() time.Time) cloud.PushConfig {
	t.Helper()
	appleKey, _ := newDeviceKey(t)
	googleKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	apple, err := push.NewAPNs(push.APNsConfig{
		KeyPEM: pkcs8PEM(t, appleKey), KeyID: "KEY", TeamID: "TEAM", Topic: "com.compozy.test",
		Production: server.URL, Sandbox: server.URL, Client: server.Client(), Now: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	credentials, err := json.Marshal(map[string]string{
		"project_id":   "compozy-test",
		"client_email": "push@compozy.test",
		"private_key":  string(pkcs8PEM(t, googleKey)),
	})
	if err != nil {
		t.Fatal(err)
	}
	google, err := push.NewFCM(push.FCMConfig{
		Credentials: credentials, Endpoint: server.URL, TokenURL: server.URL + "/token",
		Client: server.Client(), Now: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	return cloud.PushConfig{APNs: apple, FCM: google}
}

func pkcs8PEM(t *testing.T, key crypto.Signer) []byte {
	t.Helper()
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
}

// pushPhone is an enrolled phone that owns its push key.
type pushPhone struct {
	remoteTestDevice
	secret       *ecdsa.PrivateKey
	registration remoteproto.PushRegistration
}

func enrollPushPhone(t *testing.T, f authFixture, name, platform string) pushPhone {
	t.Helper()
	device, _ := enrollRemotePhone(t, f, hostedFixtureEmail, "push-"+strings.ToLower(name))
	f.db.Exec(t, "UPDATE %s.devices SET name = $2 WHERE id = $1", string(device.id), name)
	secret, key := newPushKey(t)
	attestation, err := remoteproto.BuildPushAttestation(device.key, key, device.id, f.clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	phone := pushPhone{remoteTestDevice: device, secret: secret, registration: remoteproto.PushRegistration{
		Platform: platform, Environment: remoteproto.PushEnvironmentSandbox, Token: "token-" + name,
		PushAttestation: attestation,
	}}
	phone.register(t, f)
	return phone
}

func (p pushPhone) register(t *testing.T, f authFixture) {
	t.Helper()
	remoteCloudRequest(t, f, p.remoteTestDevice, http.MethodPut, "/v1/devices/self/push", p.registration).
		expect(t, http.StatusNoContent, "")
}

func (p pushPhone) decrypt(t *testing.T, sealed string) remoteproto.PushPayload {
	t.Helper()
	object, err := jose.ParseEncryptedCompact(
		sealed, []jose.KeyAlgorithm{jose.ECDH_ES}, []jose.ContentEncryption{jose.A256GCM},
	)
	if err != nil {
		t.Fatalf("parse the encrypted preview: %v", err)
	}
	plaintext, err := object.Decrypt(p.secret)
	if err != nil {
		t.Fatalf("decrypt the preview with the phone key: %v", err)
	}
	var payload remoteproto.PushPayload
	if err := json.Unmarshal(plaintext, &payload); err != nil {
		t.Fatal(err)
	}
	return payload
}

func newPushKey(t *testing.T) (*ecdsa.PrivateKey, remoteproto.PushKey) {
	t.Helper()
	secret, _ := newDeviceKey(t)
	public, err := secret.PublicKey.ECDH()
	if err != nil {
		t.Fatal(err)
	}
	key, err := remoteproto.NewPushKey(public)
	if err != nil {
		t.Fatal(err)
	}
	return secret, key
}

// startPushDaemon links a Pro computer whose agent asks for permission before it edits a file.
func startPushDaemon(t *testing.T, f authFixture, home string) (daemonAccountFixture, string) {
	t.Helper()
	fixture := acpmock.Fixture{Version: acpmock.FixtureVersion, Agents: []acpmock.AgentFixture{{
		Name: computerFixtureAgent, Provider: acpmock.ProviderName, Permissions: "approve-reads",
		Turns: []acpmock.TurnFixture{{
			Name: "permission", Match: acpmock.TurnMatch{UserTextContains: pushFixturePrompt},
			Steps: []acpmock.Step{{
				Kind: acpmock.StepKindPermission, ToolCallID: "push-permission", Title: pushFixtureCommand,
				ToolKind: "edit", Path: "protected-by-operator.txt", Status: "pending",
				ExpectDecision: "allow-once", EmitDecision: true,
			}},
		}},
	}}}
	data, err := json.Marshal(fixture)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "permission.json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	registerComputerACP(t, home, acpmock.RegisterOptions{
		FixturePath: path, AgentName: computerFixtureAgent, ProviderName: acpmock.ProviderName,
	})
	host, _, id := startHostedDaemon(t, f, home, "")
	host.uds(t, http.MethodPatch, contract.RemotePath, contract.RemotePatchRequest{CloudRoute: new(true)}).
		expect(t, http.StatusOK, string(id))
	waitHostedRouteReady(t, host)
	var name string
	if err := f.conn.QueryRow(t.Context(), "SELECT name FROM computers WHERE id = $1", id).Scan(&name); err != nil {
		t.Fatal(err)
	}
	return host, name
}

func waitPushStatus(
	t *testing.T, host daemonAccountFixture, label string, ready func(remoteproto.PushStatus) bool,
) {
	t.Helper()
	testutil.Eventually(t, label, 12*time.Second, func() bool {
		status := readRemoteDaemonStatus(t, host).Push
		return status != nil && ready(*status)
	})
}

func pushRecipients(recipients, unattested int) func(remoteproto.PushStatus) bool {
	return func(status remoteproto.PushStatus) bool {
		return status.Recipients == recipients && status.Unattested == unattested
	}
}

// askPermission starts a turn and returns the session with its unanswered request.
func askPermission(t *testing.T, host daemonAccountFixture) (string, contract.PendingInteractionPayload) {
	t.Helper()
	session := makeFixtureSession(t, host, "")
	startFixturePrompt(t, host, session, "", pushFixturePrompt)
	var pending contract.PendingInteractionPayload
	testutil.Eventually(t, "the session waits for a permission", 12*time.Second, func() bool {
		reply := host.uds(t, http.MethodGet, pushSessionPath(session)+"/interactions", nil)
		if reply.StatusCode != http.StatusOK {
			return false
		}
		interactions := authJSON[contract.SessionInteractionsResponse](t, reply).Interactions
		if len(interactions) != 1 {
			return false
		}
		pending = interactions[0]
		return true
	})
	return session, pending
}

func pushSessionPath(session string) string {
	return "/api/workspaces/" + workspaceaccess.UserSelector + "/sessions/" + session
}

func runPushCLI(t *testing.T, home string, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := cli.ExecuteContextInHome(t.Context(), home, args, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func TestDaemonPhonePush(t *testing.T) {
	// IT-025. Token traffic is not a notification. The store must authorize the notification first.
	t.Run("Should record a notice after token acquisition and before either provider request", func(t *testing.T) {
		t.Parallel()
		services := &pushServices{t: t}
		var tokens int
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			if req.URL.Path == "/token" {
				services.mu.Lock()
				tokens++
				first := tokens == 1
				services.mu.Unlock()
				if first {
					w.WriteHeader(http.StatusServiceUnavailable)
					return
				}
			}
			services.ServeHTTP(w, req)
		}))
		t.Cleanup(server.Close)
		providers := pushSenders(t, server, time.Now)
		var marks int
		message := push.Message{
			Kind: remoteproto.PushKindNotice, Token: "fixture", EventID: "notice-1",
			BeginDispatch: func(context.Context) error {
				marks++
				return context.Canceled
			},
		}
		sent := providers.FCM.Send(t.Context(), message)
		if !sent.Retry || sent.Code != "access_token_failed" || marks != 0 {
			t.Fatalf("token failure = %+v, dispatch marks = %d", sent, marks)
		}
		for _, sender := range []push.Sender{providers.FCM, providers.APNs} {
			if sent := sender.Send(t.Context(), message); !errors.Is(sent.DispatchError, context.Canceled) {
				t.Fatalf("send without a dispatch mark = %+v", sent)
			}
		}
		services.mu.Lock()
		defer services.mu.Unlock()
		if marks != 2 || tokens != 2 || len(services.google)+len(services.apple) != 0 {
			t.Fatalf(
				"marks = %d, tokens = %d, FCM = %d, APNs = %d",
				marks,
				tokens,
				len(services.google),
				len(services.apple),
			)
		}
	})

	t.Run("Should send a localized reminder to Apple and a data message to Google", func(t *testing.T) {
		t.Parallel()
		now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
		services := &pushServices{t: t}
		server := httptest.NewServer(services)
		t.Cleanup(server.Close)
		providers := pushSenders(t, server, func() time.Time { return now })
		for _, computer := range []string{"Workstation", ""} {
			message := push.Message{
				Kind: remoteproto.PushKindReminder, Token: "fixture", SessionID: "session-1",
				EventID: "reminder-1", Computer: computer, JWE: "sealed-preview", Seq: 3,
			}
			if sent := providers.APNs.Send(t.Context(), message); !sent.Accepted {
				t.Fatalf("APNs refused: %s", sent.Code)
			}
			key := "mobile_notifications_alert_reminder"
			if computer == "" {
				key += "_anonymous"
			}
			deliveries := services.deliveries()
			apple := deliveries[len(deliveries)-1]
			data := apple.payload.Compozy
			if apple.pushType != "alert" || !apple.shows(key, computer) || apple.payload.APS.MutableContent != 1 ||
				data["kind"] != message.Kind || data["session_id"] != message.SessionID || data["jwe"] != message.JWE ||
				data["computer"] != "" || data["request_id"] != "" {
				t.Fatalf("unexpected APNs reminder: %s", apple.body)
			}
			if sent := providers.FCM.Send(t.Context(), message); !sent.Unregistered {
				t.Fatalf("FCM fixture returned %s", sent.Code)
			}
			services.mu.Lock()
			body := services.google[len(services.google)-1]
			services.mu.Unlock()
			var google struct {
				Message struct {
					Data    map[string]string `json:"data"`
					Android struct {
						Priority string `json:"priority"`
					} `json:"android"`
					Notification map[string]any `json:"notification"`
				} `json:"message"`
			}
			if err := json.Unmarshal(body, &google); err != nil {
				t.Fatal(err)
			}
			data = google.Message.Data
			if google.Message.Notification != nil || google.Message.Android.Priority != "HIGH" ||
				data["kind"] != message.Kind || data["session_id"] != message.SessionID || data["jwe"] != message.JWE ||
				data["computer"] != computer || data["request_id"] != "" {
				t.Fatalf("unexpected FCM reminder: %s", body)
			}
		}
	})

	t.Run("Should send the request deadline to both push providers", func(t *testing.T) {
		t.Parallel()
		now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
		services := &pushServices{t: t}
		server := httptest.NewServer(services)
		t.Cleanup(server.Close)
		providers := pushSenders(t, server, func() time.Time { return now })
		message := push.Message{Kind: remoteproto.PushKindNeedsYou, ExpiresAt: now.Add(2 * time.Hour), Token: "fixture"}
		if sent := providers.APNs.Send(t.Context(), message); !sent.Accepted {
			t.Fatalf("APNs refused: %s", sent.Code)
		}
		if got := services.deliveries()[0].expiration; got != strconv.FormatInt(message.ExpiresAt.Unix(), 10) {
			t.Fatalf("apns-expiration = %q", got)
		}
		message.Kind = remoteproto.PushKindResolved
		if sent := providers.FCM.Send(t.Context(), message); !sent.Unregistered {
			t.Fatalf("FCM fixture returned %s", sent.Code)
		}
		if !bytes.Contains(services.bytes(), []byte(`"ttl":"7200s"`)) {
			t.Fatal("FCM did not keep the resolution for two hours")
		}
	})

	t.Parallel()
	root := t.TempDir()

	t.Run("Should alert the phone about a request and withdraw the alert after the answer", func(t *testing.T) {
		t.Parallel()
		reserveDaemonLab(t)
		// IT-014, IT-015, IT-016 and IT-018. Safety Invariants 11 and 12.
		f, services := newPushAuthFixture(t)
		home := filepath.Join(root, "journey")
		host, computer := startPushDaemon(t, f, home)
		iphone := enrollPushPhone(t, f, "iPhone", remoteproto.PushPlatformAPNs)
		pixel := enrollPushPhone(t, f, "Pixel", remoteproto.PushPlatformFCM)
		epoch := readSecurityEpoch(t, f, pixel.account)
		pixel.registration.Prefs = &remoteproto.PushPrefs{NeedsYou: false}
		pixel.register(t, f)
		if next := readSecurityEpoch(t, f, pixel.account); next != epoch {
			t.Fatalf("a preference change moved the security epoch from %d to %d", epoch, next)
		}
		waitPushStatus(t, host, "both phones are attested recipients", pushRecipients(2, 0))

		session, request := askPermission(t, host)
		alert := services.awaitDelivery(t, "Apple receives the alert", 1)
		data := alert.payload.Compozy
		if alert.token != iphone.registration.Token || alert.pushType != "alert" ||
			alert.payload.APS.MutableContent != 1 || !alert.shows("mobile_notifications_alert_needs_you", computer) ||
			data["kind"] != remoteproto.PushKindNeedsYou || data["session_id"] != session ||
			data["request_id"] != request.InteractionID {
			t.Fatalf("alert to %s as %s = %s", alert.token, alert.pushType, alert.body)
		}
		preview := iphone.decrypt(t, data["jwe"])
		if preview.Title != computer+" · "+pushFixtureTitle || !strings.Contains(preview.Body, pushFixtureCommand) {
			t.Fatalf("decrypted preview = %+v, want the session title and the request", preview)
		}
		var state, reason string
		if err := f.conn.QueryRow(t.Context(),
			"SELECT state, reason FROM push_outbox WHERE event_id = $1 AND device_id = $2",
			data["event_id"], string(pixel.id)).Scan(&state, &reason); err != nil {
			t.Fatal(err)
		}
		if state != remoteproto.PushStateDropped || reason != remoteproto.PushReasonKindDisabled {
			t.Fatalf("event for the phone without request alerts = %s %s, want dropped kind_disabled", state, reason)
		}

		host.uds(t, http.MethodPost, pushSessionPath(session)+"/approve", contract.ApproveSessionRequest{
			RequestID: request.ProviderRequestID, TurnID: request.TurnID, Decision: "allow-once",
		}).expect(t, http.StatusOK, request.ProviderRequestID)
		withdrawal := services.awaitDelivery(t, "Apple receives the withdrawal", 2)
		resolved := withdrawal.payload.Compozy
		if withdrawal.token != iphone.registration.Token || withdrawal.pushType != "background" ||
			withdrawal.payload.APS.ContentAvailable != 1 || withdrawal.payload.APS.Alert.TitleKey != "" ||
			resolved["kind"] != remoteproto.PushKindResolved || resolved["request_id"] != data["request_id"] ||
			resolved["group_key"] != data["group_key"] {
			t.Fatalf("withdrawal as %s = %s, want request %s in group %s",
				withdrawal.pushType, withdrawal.body, data["request_id"], data["group_key"])
		}
		if requests := services.googleRequests(); requests != 0 {
			t.Fatalf("Google received %d messages for a phone without request alerts", requests)
		}
		captured := services.bytes()
		if !bytes.Contains(captured, []byte(data["event_id"])) {
			t.Fatal("the capture misses the relay request")
		}
		for _, private := range []string{pushFixtureTitle, pushFixtureCommand, pushFixturePrompt} {
			if bytes.Contains(captured, []byte(private)) {
				t.Errorf("Compozy Cloud or a push service received %q", private)
			}
		}

		code, stdout, stderr := runPushCLI(t, home, "remote", "push", "test")
		if code != 0 {
			t.Fatalf("remote push test exit %d: %s %s", code, stdout, stderr)
		}
		lines := strings.Split(strings.TrimSpace(stdout), "\n")
		for _, want := range []string{
			"iPhone (" + string(iphone.id) + ") delivered to Apple",
			"Pixel (" + string(pixel.id) + ") rejected by Google: token no longer valid",
			"1 of 2 phones: the push service accepted the test notification.",
		} {
			found := false
			for _, line := range lines {
				found = found || strings.Join(strings.Fields(line), " ") == want
			}
			if !found {
				t.Errorf("remote push test output lacks %q:\n%s", want, stdout)
			}
		}
		test := services.awaitDelivery(t, "Apple receives the test notification", 3)
		if !test.shows("mobile_notifications_alert_test", computer) {
			t.Fatalf("test notification = %s", test.body)
		}

		host.uds(t, http.MethodPatch, contract.RemotePath, contract.RemotePatchRequest{CloudRoute: new(false)}).
			expect(t, http.StatusOK, `"state":"off"`)
		code, stdout, stderr = runPushCLI(t, home, "remote", "push", "test")
		if code == 0 || !strings.Contains(stdout+stderr, "push_route_off") {
			t.Fatalf("test push without the hosted route exit %d: %s %s", code, stdout, stderr)
		}
	})

	t.Run("Should send only generic text to a push key the phone did not sign [IT-029]", func(t *testing.T) {
		t.Parallel()
		reserveDaemonLab(t)
		// Safety Invariant 13. Compozy Cloud swaps the push key to read the previews.
		f, services := newPushAuthFixture(t)
		home := filepath.Join(root, "swapped-key")
		host, computer := startPushDaemon(t, f, home)
		phone := enrollPushPhone(t, f, "iPhone", remoteproto.PushPlatformAPNs)
		waitPushStatus(t, host, "the phone is an attested recipient", pushRecipients(1, 0))
		swapPushKey(t, f, phone)
		waitPushStatus(t, host, "status reports the unattested phone", pushRecipients(1, 1))

		askPermission(t, host)
		alert := services.awaitDelivery(t, "Apple receives the generic alert", 1)
		if _, sealed := alert.payload.Compozy["jwe"]; sealed ||
			!alert.shows("mobile_notifications_alert_needs_you", computer) {
			t.Fatalf("alert for the swapped key = %s", alert.body)
		}
		captured := services.bytes()
		if !bytes.Contains(captured, []byte(`"fallback":"named"`)) || bytes.Contains(captured, []byte(`"jwe":"`)) {
			t.Fatal("the computer did not send only the named fallback for the swapped key")
		}

		code, stdout, stderr := runPushCLI(t, home, "remote", "push", "test", "-o", "json")
		var result contract.RemotePushTestResponse
		if err := json.Unmarshal([]byte(stdout), &result); code != 0 || err != nil {
			t.Fatalf("remote push test exit %d, decode %v: %s %s", code, err, stdout, stderr)
		}
		if len(result.Results) != 1 || result.Results[0].Stage != remoteproto.PushStateProviderAccepted ||
			result.Results[0].Preview != remoteproto.PushPreviewGeneric ||
			result.Results[0].PreviewReason != remoteproto.PushPreviewReasonNoKey {
			t.Fatalf("remote push test = %+v, want an accepted generic notification", result.Results)
		}
		services.awaitDelivery(t, "Apple receives the test notification", 2)

		code, stdout, stderr = runPushCLI(t, home, "config", "set", "remote.push.preview", "none")
		if code != 0 {
			t.Fatalf("config set exit %d: %s %s", code, stdout, stderr)
		}
		waitPushStatus(
			t,
			host,
			"the preview setting applies without a restart",
			func(status remoteproto.PushStatus) bool {
				return status.Preview == "none"
			},
		)
		askPermission(t, host)
		anonymous := services.awaitDelivery(t, "Apple receives the anonymous alert", 3)
		if !anonymous.shows("mobile_notifications_alert_needs_you_anonymous", "") ||
			bytes.Contains(anonymous.body, []byte(computer)) {
			t.Fatalf("alert without a preview = %s", anonymous.body)
		}
	})
}

// swapPushKey stores an attestation that another key signed and publishes a new security snapshot.
func swapPushKey(t *testing.T, f authFixture, phone pushPhone) {
	t.Helper()
	attacker, _ := newDeviceKey(t)
	_, key := newPushKey(t)
	attestation, err := remoteproto.BuildPushAttestation(attacker, key, phone.id, f.clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	f.db.Exec(t, "UPDATE %s.push_registrations SET push_attestation = $2 WHERE device_id = $1",
		string(phone.id), attestation)
	if err := f.replica.App.Store.Transaction(t.Context(), func(q *store.Queries) error {
		_, err := q.AdvanceSecurity(t.Context(), store.ControlEvent{
			Type: remoteproto.ControlSnapshot, AccountID: phone.account,
		})
		return err
	}); err != nil {
		t.Fatal(err)
	}
}
