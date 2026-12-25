package mobilebridge

import (
	"compress/gzip"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/asn1"
	"encoding/json/v2"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/testutil/tunnelfixture"
)

func TestSignerAdapter(t *testing.T) {
	t.Parallel()

	t.Run("Should turn a raw signature into DER that the remote host verifier accepts", func(t *testing.T) {
		t.Parallel()
		// UT-032. Safety Invariant 6.
		native := newFakeSigner(t)
		adapter, err := newSignerAdapter(native)
		if err != nil {
			t.Fatalf("newSignerAdapter() error = %v", err)
		}
		digest := sha256Digest("compozy")
		der, err := adapter.Sign(rand.Reader, digest, crypto.SHA256)
		if err != nil {
			t.Fatalf("Sign() error = %v", err)
		}
		verifyDER(t, &native.key.PublicKey, digest, der)
		now := time.Unix(1_797_078_000, 0)
		const computer = remoteproto.ComputerID("cmp_adapter")
		const credential = "fixture-credential"
		proof, err := remoteproto.BuildTunnelDPoP(adapter, computer, http.MethodGet, "/api/sessions", credential, now)
		if err != nil {
			t.Fatalf("BuildTunnelDPoP() error = %v", err)
		}
		jwk, err := remoteproto.NewPublicJWK(native.key.Public())
		if err != nil {
			t.Fatal(err)
		}
		jkt, err := jwk.Thumbprint()
		if err != nil {
			t.Fatal(err)
		}
		binding := remoteproto.DPoPBinding{
			Method: http.MethodGet, URL: "https://" + remoteproto.TunnelHost + "/api/sessions",
			JKT: jkt, Credential: credential, Audience: computer,
		}
		if _, err := remoteproto.NewDPoPVerifier().VerifyDPoP(proof, binding, now); err != nil {
			t.Fatalf("VerifyDPoP() error = %v", err)
		}
		binding.Credential = "other-credential"
		if _, err := remoteproto.NewDPoPVerifier().VerifyDPoP(proof, binding, now); err == nil {
			t.Fatal("VerifyDPoP() accepted a proof whose ath binds another credential")
		}
	})

	t.Run("Should accept a DER signature from native code", func(t *testing.T) {
		t.Parallel()
		native := newFakeSigner(t)
		native.der = true
		adapter, err := newSignerAdapter(native)
		if err != nil {
			t.Fatalf("newSignerAdapter() error = %v", err)
		}
		digest := sha256Digest("compozy")
		der, err := adapter.Sign(rand.Reader, digest, crypto.SHA256)
		if err != nil {
			t.Fatalf("Sign() error = %v", err)
		}
		verifyDER(t, &native.key.PublicKey, digest, der)
	})

	t.Run("Should reject a signature from a key that is not the public JWK", func(t *testing.T) {
		t.Parallel()
		native := newFakeSigner(t)
		adapter, err := newSignerAdapter(native)
		if err != nil {
			t.Fatalf("newSignerAdapter() error = %v", err)
		}
		native.key = newFakeSigner(t).key
		_, err = adapter.Sign(rand.Reader, sha256Digest("compozy"), crypto.SHA256)
		if errorCode(err) != CodeSignerInvalid {
			t.Fatalf("Sign() error = %v, want %s", err, CodeSignerInvalid)
		}
	})
}

func TestClientRequest(t *testing.T) {
	t.Parallel()

	t.Run("Should re-mint once and retry once when the credential expired", func(t *testing.T) {
		t.Parallel()
		// UT-033.
		client, fixture, grants := connectFixture(t, tunnelfixture.Options{})
		id := string(fixture.ComputerID)
		first, err := client.Request(id, requestJSON(t, http.MethodGet, "/api/sessions"))
		if err != nil {
			t.Fatalf("Request() error = %v", err)
		}
		if result := decodeResult(
			t,
			first,
		); result.Status != http.StatusOK ||
			string(result.Body) != `{"sessions":[]}` {
			t.Fatalf("Request() = %d %s, want 200 with an empty list", result.Status, result.Body)
		}
		fixture.ExpireCredentials()
		second, err := client.Request(id, requestJSON(t, http.MethodGet, "/api/sessions"))
		if err != nil {
			t.Fatalf("Request() after expiry error = %v", err)
		}
		if result := decodeResult(t, second); result.Status != http.StatusOK {
			t.Fatalf("Request() after expiry status = %d, want 200", result.Status)
		}
		if got := grants.calls.Load(); got != 2 {
			t.Fatalf("grant calls = %d, want 2", got)
		}
		if got := fixture.Mints(); got != 2 {
			t.Fatalf("mints = %d, want 2", got)
		}
		if got := countInner(fixture, "/api/sessions"); got != 3 {
			t.Fatalf("session list arrivals = %d, want 3 (first, expired, one retry)", got)
		}
	})

	t.Run("Should decode a compressed response and own the encoding header", func(t *testing.T) {
		t.Parallel()
		app := http.NewServeMux()
		app.HandleFunc("GET /api/packed", func(w http.ResponseWriter, req *http.Request) {
			if got := req.Header.Get("Accept-Encoding"); got != "gzip" {
				t.Errorf("Accept-Encoding = %q, want the value of the transport", got)
			}
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Content-Encoding", "gzip")
			writer := gzip.NewWriter(w)
			if _, err := writer.Write([]byte(`{"packed":true}`)); err != nil {
				t.Errorf("write packed body: %v", err)
			}
			if err := writer.Close(); err != nil {
				t.Errorf("close packed body: %v", err)
			}
		})
		client, fixture, _ := connectFixture(t, tunnelfixture.Options{App: app})
		request, err := json.Marshal(bridgeRequest{
			Method: http.MethodGet, Path: "/api/packed", Headers: map[string]string{"accept-encoding": "identity"},
		})
		if err != nil {
			t.Fatal(err)
		}
		data, err := client.Request(string(fixture.ComputerID), request)
		if err != nil {
			t.Fatalf("Request() error = %v", err)
		}
		result := decodeResult(t, data)
		if result.Status != http.StatusOK || string(result.Body) != `{"packed":true}` ||
			result.Headers["Content-Encoding"] != "" {
			t.Fatalf("Request() = %d %v %s, want the decoded body", result.Status, result.Headers, result.Body)
		}
	})

	t.Run("Should pass a computer refusal through as a result", func(t *testing.T) {
		t.Parallel()
		client, fixture, _ := connectFixture(t, tunnelfixture.Options{})
		data, err := client.Request(string(fixture.ComputerID), requestJSON(t, http.MethodGet, "/api/unknown"))
		if err != nil {
			t.Fatalf("Request() error = %v", err)
		}
		if result := decodeResult(t, data); result.Status != http.StatusNotFound {
			t.Fatalf("Request() status = %d, want 404", result.Status)
		}
	})

	t.Run("Should refuse paths outside the computer API", func(t *testing.T) {
		t.Parallel()
		client, fixture, _ := connectFixture(t, tunnelfixture.Options{})
		for _, path := range []string{"/remote/v1/session", "/api/../remote/v1/session", "https://evil.test/api/x"} {
			_, err := client.Request(string(fixture.ComputerID), requestJSON(t, http.MethodGet, path))
			if errorCode(err) != CodeInvalidRequest {
				t.Fatalf("Request(%q) error = %v, want %s", path, err, CodeInvalidRequest)
			}
		}
	})

	t.Run("Should discard a completion that started before Forget", func(t *testing.T) {
		t.Parallel()
		// UT-034.
		release := make(chan struct{})
		app := http.NewServeMux()
		app.Handle("/api/sessions", tunnelfixture.DefaultApp())
		app.HandleFunc("GET /api/slow", func(w http.ResponseWriter, req *http.Request) {
			select {
			case <-release:
			case <-req.Context().Done():
			}
			w.WriteHeader(http.StatusOK)
		})
		client, fixture, grants := connectFixture(t, tunnelfixture.Options{App: app})
		id := string(fixture.ComputerID)
		slow := requestJSON(t, http.MethodGet, "/api/slow")
		done := make(chan error, 1)
		go func() {
			_, err := client.Request(id, slow)
			done <- err
		}()
		testutil.Eventually(t, "slow request arrives", 5*time.Second, func() bool {
			return countInner(fixture, "/api/slow") == 1
		})
		client.Forget()
		close(release)
		if err := <-done; errorCode(err) != CodeForgotten {
			t.Fatalf("in-flight Request() error = %v, want %s", err, CodeForgotten)
		}
		if _, err := client.Request(
			id,
			requestJSON(t, http.MethodGet, "/api/sessions"),
		); errorCode(
			err,
		) != CodeNotConnected {
			t.Fatalf("Request() after Forget error = %v, want %s", err, CodeNotConnected)
		}
		if err := client.Connect(id, fixture.URL, fixture.Pin); err != nil {
			t.Fatalf("Connect() after Forget error = %v", err)
		}
		if _, err := client.Request(id, requestJSON(t, http.MethodGet, "/api/sessions")); err != nil {
			t.Fatalf("Request() after reconnect error = %v", err)
		}
		if got := grants.calls.Load(); got != 2 {
			t.Fatalf("grant calls = %d, want a new grant after Forget", got)
		}
	})

	t.Run("Should fail an in-flight read on Suspend without a new tunnel", func(t *testing.T) {
		t.Parallel()
		app := http.NewServeMux()
		app.Handle("/api/sessions", tunnelfixture.DefaultApp())
		app.HandleFunc("GET /api/slow", func(_ http.ResponseWriter, req *http.Request) { <-req.Context().Done() })
		client, fixture, grants := connectFixture(t, tunnelfixture.Options{App: app})
		id := string(fixture.ComputerID)
		slow := requestJSON(t, http.MethodGet, "/api/slow")
		done := make(chan error, 1)
		go func() {
			_, err := client.Request(id, slow)
			done <- err
		}()
		testutil.Eventually(t, "slow request arrives", 5*time.Second, func() bool {
			return countInner(fixture, "/api/slow") == 1
		})
		client.Suspend()
		if err := <-done; errorCode(err) != CodeSuspended {
			t.Fatalf("in-flight Request() error = %v, want %s", err, CodeSuspended)
		}
		if got := fixture.CountEvents(tunnelfixture.EventUpgrade); got != 1 {
			t.Fatalf("WebSocket upgrades while suspended = %d, want 1", got)
		}
		if _, err := client.Request(id, requestJSON(t, http.MethodGet, "/api/sessions")); err != nil {
			t.Fatalf("Request() after Suspend error = %v", err)
		}
		if got := fixture.CountEvents(tunnelfixture.EventUpgrade); got != 2 {
			t.Fatalf("WebSocket upgrades after the next call = %d, want 2", got)
		}
		if got := grants.calls.Load(); got != 1 {
			t.Fatalf("grant calls = %d, want the credential kept across Suspend", got)
		}
	})

	t.Run("Should end a call that waits for a grant when the client suspends", func(t *testing.T) {
		t.Parallel()
		fixture := tunnelfixture.Serve(t, tunnelfixture.Options{})
		grants := &fixtureGrants{fixture: fixture, hold: make(chan struct{})}
		client := NewClient(newFakeSigner(t), grants)
		t.Cleanup(client.Forget)
		done := make(chan error, 1)
		go func() { done <- client.Connect(string(fixture.ComputerID), fixture.URL, fixture.Pin) }()
		testutil.Eventually(t, "grant call starts", 5*time.Second, func() bool { return grants.calls.Load() == 1 })
		client.Suspend()
		select {
		case err := <-done:
			if errorCode(err) != CodeSuspended {
				t.Fatalf("Connect() error = %v, want %s", err, CodeSuspended)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("Connect() still waits for the native grant after Suspend")
		}
		close(grants.hold)
		if err := client.Connect(string(fixture.ComputerID), fixture.URL, fixture.Pin); err != nil {
			t.Fatalf("Connect() after Suspend error = %v", err)
		}
	})

	t.Run("Should return the cloud code that the grant source reports", func(t *testing.T) {
		t.Parallel()
		fixture := tunnelfixture.Serve(t, tunnelfixture.Options{})
		grants := &fixtureGrants{fixture: fixture}
		message := "computer_update_required: Update CompozyOS on this computer."
		grants.fail.Store(&message)
		client := NewClient(newFakeSigner(t), grants)
		t.Cleanup(client.Forget)
		err := client.Connect(string(fixture.ComputerID), fixture.URL, fixture.Pin)
		if errorCode(err) != "computer_update_required" {
			t.Fatalf("Connect() error = %v, want computer_update_required", err)
		}
	})
}

func TestClientDrain(t *testing.T) {
	t.Parallel()

	t.Run("Should finish a write after Suspend while the streams wait for Resume", func(t *testing.T) {
		t.Parallel()
		release := make(chan struct{})
		gate := newStreamGate(1)
		app := heldPrompt(release)
		app.Handle("/api/sessions", tunnelfixture.DefaultApp())
		app.HandleFunc("GET /api/gated", gate.serve)
		client, fixture, _ := connectFixture(t, tunnelfixture.Options{App: app})
		id := string(fixture.ComputerID)
		sink := newRecordingSink()
		stream, err := client.Stream(id, "/api/gated", "", sink)
		if err != nil {
			t.Fatalf("Stream() error = %v", err)
		}
		t.Cleanup(stream.Close)
		sink.await(t, 1, 5*time.Second)
		prompt := startPrompt(t, client, fixture)

		client.Suspend()
		gate.open(2)
		close(release)
		if got := <-prompt; got.err != nil || got.status != http.StatusCreated {
			t.Fatalf("in-flight prompt = %d, %v, want 201", got.status, got.err)
		}
		// The app reads the session again after its prompt. This read must not start the streams.
		if _, err := client.Request(id, requestJSON(t, http.MethodGet, "/api/sessions")); err != nil {
			t.Fatalf("Request() while suspended error = %v", err)
		}
		if got := fixture.CountEvents(tunnelfixture.EventUpgrade); got != 2 {
			t.Fatalf("WebSocket upgrades while suspended = %d, want 2", got)
		}
		client.Resume()
		if got := sink.await(t, 1, 5*time.Second); !slices.Equal(got, []string{"2"}) {
			t.Fatalf("events after Resume = %v, want [2]", got)
		}
		if got := streamOpens(fixture, "/api/gated"); !slices.Equal(got, []string{"", "1"}) {
			t.Fatalf("stream Last-Event-ID headers = %q, want [\"\" \"1\"]", got)
		}
		if got := fixture.CountEvents(tunnelfixture.EventUpgrade); got != 3 {
			t.Fatalf("WebSocket upgrades after Resume = %d, want 3", got)
		}
	})

	t.Run("Should keep the tunnel of a write that still runs on Resume", func(t *testing.T) {
		t.Parallel()
		release := make(chan struct{})
		client, fixture, _ := connectFixture(t, tunnelfixture.Options{App: heldPrompt(release)})
		prompt := startPrompt(t, client, fixture)
		client.Suspend()
		client.Resume()
		close(release)
		if got := <-prompt; got.err != nil || got.status != http.StatusCreated {
			t.Fatalf("prompt = %d, %v, want 201", got.status, got.err)
		}
		if got := fixture.CountEvents(tunnelfixture.EventUpgrade); got != 1 {
			t.Fatalf("WebSocket upgrades = %d, want 1", got)
		}
	})

	t.Run("Should end a write that outlives the drain", func(t *testing.T) {
		t.Parallel()
		client, fixture, _ := connectFixture(t, tunnelfixture.Options{App: heldPrompt(nil)})
		client.drainLimit = 20 * time.Millisecond
		prompt := startPrompt(t, client, fixture)
		client.Suspend()
		select {
		case got := <-prompt:
			if errorCode(got.err) != CodeSuspended {
				t.Fatalf("prompt error = %v, want %s", got.err, CodeSuspended)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("the prompt still runs after the drain")
		}
	})

	t.Run("Should end a write on Resume when the system froze the app for longer than the drain", func(t *testing.T) {
		t.Parallel()
		release := make(chan struct{})
		client, fixture, _ := connectFixture(t, tunnelfixture.Options{App: heldPrompt(release)})
		var frozen atomic.Int64
		client.now = func() time.Time { return time.Now().Add(time.Duration(frozen.Load())) }
		prompt := startPrompt(t, client, fixture)
		client.Suspend()
		frozen.Store(int64(client.drainLimit))
		client.Resume()
		if got := <-prompt; errorCode(got.err) != CodeSuspended {
			t.Fatalf("prompt error = %v, want %s", got.err, CodeSuspended)
		}
		close(release)
		if got := <-startPrompt(t, client, fixture); got.err != nil || got.status != http.StatusCreated {
			t.Fatalf("prompt after Resume = %d, %v, want 201", got.status, got.err)
		}
	})

	t.Run("Should hold AwaitDrain until the last call ends or the client resumes", func(t *testing.T) {
		t.Parallel()
		release := make(chan struct{})
		client, fixture, _ := connectFixture(t, tunnelfixture.Options{App: heldPrompt(release)})
		client.drainLinger = time.Millisecond
		awaitDrain := func() <-chan bool {
			busy := make(chan bool, 1)
			go func() {
				client.AwaitDrain()
				busy <- client.busy()
			}()
			return busy
		}
		prompt := startPrompt(t, client, fixture)

		client.Suspend()
		resumed := awaitDrain()
		client.Resume()
		if busy := <-resumed; !busy {
			t.Fatal("the prompt ended before Resume released AwaitDrain")
		}
		client.Suspend()
		drained := awaitDrain()
		close(release)
		if got := <-prompt; got.err != nil {
			t.Fatalf("prompt error = %v", got.err)
		}
		if busy := <-drained; busy {
			t.Fatal("AwaitDrain() returned while the prompt was in progress")
		}
	})
}

// heldPrompt serves POST /api/prompt. The answer waits until release closes.
func heldPrompt(release <-chan struct{}) *http.ServeMux {
	app := http.NewServeMux()
	app.HandleFunc("POST /api/prompt", func(w http.ResponseWriter, req *http.Request) {
		select {
		case <-release:
			w.WriteHeader(http.StatusCreated)
		case <-req.Context().Done():
		}
	})
	return app
}

type promptResult struct {
	status int
	err    error
}

// startPrompt sends a prompt and returns when the computer has it.
func startPrompt(t *testing.T, client *Client, fixture *tunnelfixture.Served) <-chan promptResult {
	t.Helper()
	request := requestJSON(t, http.MethodPost, "/api/prompt")
	before := countInner(fixture, "/api/prompt")
	done := make(chan promptResult, 1)
	go func() {
		data, err := client.Request(string(fixture.ComputerID), request)
		var response bridgeResponse
		if err == nil {
			err = json.Unmarshal(data, &response)
		}
		done <- promptResult{status: response.Status, err: err}
	}()
	testutil.Eventually(t, "the prompt arrives", 5*time.Second, func() bool {
		return countInner(fixture, "/api/prompt") > before
	})
	return done
}

// streamOpens returns the Last-Event-ID of each request for the path.
func streamOpens(fixture *tunnelfixture.Served, path string) []string {
	var opens []string
	for _, event := range fixture.Events() {
		if event.Kind == tunnelfixture.EventInner && event.Path == path {
			opens = append(opens, event.LastEventID)
		}
	}
	return opens
}

func TestClientStream(t *testing.T) {
	t.Parallel()

	t.Run("Should resume after Suspend with the stored Last-Event-ID and no duplicate", func(t *testing.T) {
		t.Parallel()
		// UT-031.
		gate := newStreamGate(3)
		app := http.NewServeMux()
		app.Handle("/api/sessions", tunnelfixture.DefaultApp())
		app.HandleFunc("GET /api/gated", gate.serve)
		client, fixture, _ := connectFixture(t, tunnelfixture.Options{App: app})
		sink := newRecordingSink()
		stream, err := client.Stream(string(fixture.ComputerID), "/api/gated", "", sink)
		if err != nil {
			t.Fatalf("Stream() error = %v", err)
		}
		t.Cleanup(stream.Close)
		if got := sink.await(t, 3, 5*time.Second); !slices.Equal(got, []string{"1", "2", "3"}) {
			t.Fatalf("events before Suspend = %v, want [1 2 3]", got)
		}
		client.Suspend()
		gate.open(6)
		client.Resume()
		if got := sink.await(t, 3, 5*time.Second); !slices.Equal(got, []string{"4", "5", "6"}) {
			t.Fatalf("events after Resume = %v, want [4 5 6]", got)
		}
		if got := sink.delivered(); !slices.Equal(got, []string{"1", "2", "3", "4", "5", "6"}) {
			t.Fatalf("delivered = %v, want each event once", got)
		}
		if got := streamOpens(fixture, "/api/gated"); !slices.Equal(got, []string{"", "3"}) {
			// Exactly two opens also proves that the suspended stream did not reconnect on its own.
			t.Fatalf("stream Last-Event-ID headers = %q, want [\"\" \"3\"]", got)
		}
		stream.Close()
		select {
		case <-sink.closed:
		case <-time.After(5 * time.Second):
			t.Fatal("OnClose was not called after Close")
		}
	})

	t.Run("Should deliver a snapshot whose ID repeats or goes back", func(t *testing.T) {
		t.Parallel()
		app := http.NewServeMux()
		app.HandleFunc("GET /api/reset", func(w http.ResponseWriter, req *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			body := "id: 3\ndata: {}\n\n"
			switch req.Header.Get("Last-Event-ID") {
			case "":
				body = "id: 5\ndata: {}\n\n"
			case "5":
				// The computer lost the position and sends a snapshot, then a second page at one cursor.
				body = "id: 2\ndata: {}\n\nid: 2\ndata: {}\n\n"
			}
			if _, err := w.Write([]byte(body)); err != nil {
				return
			}
			if req.Header.Get("Last-Event-ID") == "2" {
				if err := http.NewResponseController(w).Flush(); err != nil {
					return
				}
				<-req.Context().Done()
			}
		})
		client, fixture, _ := connectFixture(t, tunnelfixture.Options{App: app})
		sink := newRecordingSink()
		stream, err := client.Stream(string(fixture.ComputerID), "/api/reset", "", sink)
		if err != nil {
			t.Fatalf("Stream() error = %v", err)
		}
		t.Cleanup(stream.Close)
		if got := sink.await(t, 4, 10*time.Second); !slices.Equal(got, []string{"5", "2", "2", "3"}) {
			t.Fatalf("events = %v, want [5 2 2 3]", got)
		}
	})

	t.Run("Should increase the wait when the computer ends each stream at once", func(t *testing.T) {
		t.Parallel()
		arrivals := make(chan time.Time, 16)
		app := http.NewServeMux()
		app.HandleFunc("GET /api/stopped", func(w http.ResponseWriter, _ *http.Request) {
			arrivals <- time.Now()
			w.Header().Set("Content-Type", "text/event-stream")
			if _, err := w.Write([]byte("event: session_stopped\ndata: {}\n\n")); err != nil {
				return
			}
		})
		client, fixture, _ := connectFixture(t, tunnelfixture.Options{App: app})
		stream, err := client.Stream(string(fixture.ComputerID), "/api/stopped", "", newRecordingSink())
		if err != nil {
			t.Fatalf("Stream() error = %v", err)
		}
		t.Cleanup(stream.Close)
		first := <-arrivals
		<-arrivals
		<-arrivals
		if got, want := (<-arrivals).Sub(first), 7*minStreamBackoff; got < want {
			t.Fatalf("three reconnects took %s, want at least %s", got, want)
		}
	})

	t.Run("Should report forgotten before OnClose when the client forgets", func(t *testing.T) {
		t.Parallel()
		client, fixture, _ := connectFixture(t, tunnelfixture.Options{})
		sink := newRecordingSink()
		if _, err := client.Stream(string(fixture.ComputerID), tunnelfixture.StreamPath, "", sink); err != nil {
			t.Fatalf("Stream() error = %v", err)
		}
		sink.await(t, 5, 5*time.Second)
		client.Forget()
		select {
		case <-sink.closed:
		case <-time.After(5 * time.Second):
			t.Fatal("OnClose was not called after Forget")
		}
		if got := sink.reported(); !slices.Equal(got, []string{CodeForgotten}) {
			t.Fatalf("stream errors = %v, want [%s]", got, CodeForgotten)
		}
	})

	t.Run("Should refuse a stream for a computer that is not connected", func(t *testing.T) {
		t.Parallel()
		client := NewClient(newFakeSigner(t), &fixtureGrants{})
		_, err := client.Stream("cmp_unknown", "/api/gated", "", newRecordingSink())
		if errorCode(err) != CodeNotConnected {
			t.Fatalf("Stream() error = %v, want %s", err, CodeNotConnected)
		}
	})
}

// streamGate serves an SSE stream whose last available event the test controls. A resumed stream
// starts after Last-Event-ID, as the session stream of the daemon does.
type streamGate struct {
	mu      sync.Mutex
	limit   int
	changed chan struct{}
}

func newStreamGate(limit int) *streamGate {
	return &streamGate{limit: limit, changed: make(chan struct{})}
}

func (g *streamGate) open(limit int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.limit = limit
	close(g.changed)
	g.changed = make(chan struct{})
}

func (g *streamGate) serve(w http.ResponseWriter, req *http.Request) {
	next := 1
	if after, err := strconv.Atoi(req.Header.Get("Last-Event-ID")); err == nil && after > 0 {
		next = after + 1
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()
	for {
		g.mu.Lock()
		limit, changed := g.limit, g.changed
		g.mu.Unlock()
		for ; next <= limit; next++ {
			if _, err := fmt.Fprintf(w, "id: %d\nevent: gated\ndata: {\"seq\":%d}\n\n", next, next); err != nil {
				return
			}
			flusher.Flush()
		}
		select {
		case <-req.Context().Done():
			return
		case <-changed:
		}
	}
}

// fakeSigner is a native-signer stand-in with a software P-256 key.
type fakeSigner struct {
	key *ecdsa.PrivateKey
	der bool
}

var _ Signer = (*fakeSigner)(nil)

func newFakeSigner(t *testing.T) *fakeSigner {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return &fakeSigner{key: key}
}

func (s *fakeSigner) PublicJWK() string {
	jwk, err := remoteproto.NewPublicJWK(s.key.Public())
	if err != nil {
		return ""
	}
	data, err := json.Marshal(jwk)
	if err != nil {
		return ""
	}
	return string(data)
}

func (s *fakeSigner) SignES256(digest []byte) ([]byte, error) {
	if s.der {
		return ecdsa.SignASN1(rand.Reader, s.key, digest)
	}
	r, sig, err := ecdsa.Sign(rand.Reader, s.key, digest)
	if err != nil {
		return nil, err
	}
	raw := make([]byte, rawSignatureSize)
	r.FillBytes(raw[:32])
	sig.FillBytes(raw[32:])
	return raw, nil
}

// fixtureGrants issues single-use fixture grants and counts calls.
type fixtureGrants struct {
	fixture *tunnelfixture.Served
	calls   atomic.Int32
	hold    chan struct{} // when set, Grant waits until it closes
	fail    atomic.Pointer[string]
}

var _ GrantSource = (*fixtureGrants)(nil)

func (g *fixtureGrants) Grant(string) (string, error) {
	g.calls.Add(1)
	if g.hold != nil {
		<-g.hold
	}
	if message := g.fail.Load(); message != nil {
		return "", errors.New(*message)
	}
	return g.fixture.Grant(), nil
}

// recordingSink collects stream callbacks.
type recordingSink struct {
	mu     sync.Mutex
	ids    []string
	codes  []string
	events chan string
	closed chan struct{}
	once   sync.Once
}

var _ StreamSink = (*recordingSink)(nil)

func newRecordingSink() *recordingSink {
	return &recordingSink{events: make(chan string, 256), closed: make(chan struct{})}
}

func (s *recordingSink) OnEvent(id string, _ string, _ []byte) {
	s.mu.Lock()
	s.ids = append(s.ids, id)
	s.mu.Unlock()
	s.events <- id
}

func (s *recordingSink) OnError(code string, _ string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.codes = append(s.codes, code)
}

func (s *recordingSink) OnClose() { s.once.Do(func() { close(s.closed) }) }

func (s *recordingSink) delivered() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.ids...)
}

func (s *recordingSink) reported() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.codes)
}

// await reads n event IDs or fails the test after budget.
func (s *recordingSink) await(t *testing.T, n int, budget time.Duration) []string {
	t.Helper()
	timer := time.NewTimer(budget)
	defer timer.Stop()
	got := make([]string, 0, n)
	for len(got) < n {
		select {
		case id := <-s.events:
			got = append(got, id)
		case <-timer.C:
			t.Fatalf("received %v before the deadline, want %d events", got, n)
		}
	}
	return got
}

func connectFixture(t *testing.T, opts tunnelfixture.Options) (*Client, *tunnelfixture.Served, *fixtureGrants) {
	t.Helper()
	fixture := tunnelfixture.Serve(t, opts)
	grants := &fixtureGrants{fixture: fixture}
	client := NewClient(newFakeSigner(t), grants)
	t.Cleanup(client.Forget)
	if err := client.Connect(string(fixture.ComputerID), fixture.URL, fixture.Pin); err != nil {
		t.Fatalf("Connect() error = %v", err)
	}
	return client, fixture, grants
}

func requestJSON(t *testing.T, method, path string) []byte {
	t.Helper()
	data, err := json.Marshal(bridgeRequest{Method: method, Path: path})
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func decodeResult(t *testing.T, data []byte) bridgeResponse {
	t.Helper()
	var result bridgeResponse
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatalf("decode bridge result: %v", err)
	}
	return result
}

func errorCode(err error) string {
	if bridge, ok := errors.AsType[*Error](err); ok {
		return bridge.Code
	}
	return ""
}

func countInner(fixture *tunnelfixture.Served, path string) int {
	count := 0
	for _, event := range fixture.Events() {
		if event.Kind == tunnelfixture.EventInner && event.Path == path {
			count++
		}
	}
	return count
}

func verifyDER(t *testing.T, public *ecdsa.PublicKey, digest, der []byte) {
	t.Helper()
	var parts struct{ R, S *big.Int }
	rest, err := asn1.Unmarshal(der, &parts)
	if err != nil || len(rest) != 0 {
		t.Fatalf("signature is not ASN.1 DER: %v", err)
	}
	if !ecdsa.VerifyASN1(public, digest, der) {
		t.Fatal("DER signature does not verify")
	}
}

func sha256Digest(data string) []byte {
	sum := sha256.Sum256([]byte(data))
	return sum[:]
}
