package agybridge

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/config"
)

func cleanupBridge(t *testing.T, bridge *Bridge) {
	t.Helper()
	t.Cleanup(func() {
		if err := bridge.Close(context.Background()); err != nil {
			t.Errorf("bridge.Close() error = %v", err)
		}
	})
}

// Invariant: the local Antigravity loopback bridge starts lazily, authenticates per-process
// ephemeral tokens, enforces the GenAI allowlist and body cap, maps thinking levels dynamically
// without guessing, streams passthrough responses preserving headers, refuses redirects, and never
// logs bodies or credentials.
// Owner: internal/providerproxy/agybridge (UT-032).
func TestBridgeLifecycleRoutingSecurityAndStreaming(t *testing.T) {
	t.Parallel()

	t.Run("Should start lazily issue revocable tokens and enforce auth and allowlist [UT-032]", func(t *testing.T) {
		t.Parallel()
		const clientKey = "sk-upstream-client-key-ut032"
		var upstreamHits atomic.Int32
		var seenAuth, seenPath, seenQuery string
		var mu sync.Mutex

		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			upstreamHits.Add(1)
			mu.Lock()
			seenAuth = r.Header.Get("Authorization")
			seenPath = r.URL.Path
			seenQuery = r.URL.RawQuery
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("X-Request-Id", "req-ut032")
			_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"ok"}]}}]}`))
		}))
		t.Cleanup(upstream.Close)

		var logs bytes.Buffer
		bridge := New(Options{
			HomeDir: t.TempDir(),
			Logger:  slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})),
			Upstream: func(context.Context) (Upstream, error) {
				return Upstream{
					BaseURL:   upstream.URL,
					ClientKey: clientKey,
					Models: []string{
						"gemini-3.1-pro-high",
						"gemini-3.1-pro-low",
						"gemini-3-flash",
						"claude-opus-4-6-thinking",
					},
				}, nil
			},
		})
		cleanupBridge(t, bridge)

		if bridge.Running() || bridge.URL() != "" {
			t.Fatalf("bridge started eagerly: running=%v url=%q", bridge.Running(), bridge.URL())
		}

		launch1, err := bridge.PrepareLaunch(t.Context(), []string{"acp"}, nil)
		if err != nil {
			t.Fatalf("PrepareLaunch(1) error = %v", err)
		}
		if !bridge.Running() || !strings.HasPrefix(bridge.URL(), "http://127.0.0.1:") {
			t.Fatalf("bridge not listening on loopback: running=%v url=%q", bridge.Running(), bridge.URL())
		}
		launch2, err := bridge.PrepareLaunch(t.Context(), []string{"acp"}, nil)
		if err != nil {
			t.Fatalf("PrepareLaunch(2) error = %v", err)
		}
		if launch1.Token == "" || launch2.Token == "" || launch1.Token == launch2.Token {
			t.Fatalf("expected distinct non-empty per-process tokens")
		}

		client := &http.Client{Timeout: 5 * time.Second}

		// Missing and invalid tokens are rejected with 401.
		for _, tc := range []struct {
			name   string
			header string
			value  string
		}{
			{"missing token", "", ""},
			{"wrong bearer", "Authorization", "Bearer wrong-token"},
			{"client key rejected on bridge", "Authorization", "Bearer " + clientKey},
			{"wrong goog header", "x-goog-api-key", "wrong-token"},
		} {
			req, err := http.NewRequestWithContext(
				t.Context(),
				http.MethodGet,
				bridge.URL()+"/v1beta/models",
				http.NoBody,
			)
			if err != nil {
				t.Fatal(err)
			}
			if tc.header != "" {
				req.Header.Set(tc.header, tc.value)
			}
			resp, err := client.Do(req)
			if err != nil {
				t.Fatalf("%s: Do() error = %v", tc.name, err)
			}
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusUnauthorized {
				t.Fatalf("%s: status = %d, want 401", tc.name, resp.StatusCode)
			}
		}

		// GET /v1beta/models accepts x-goog-api-key and lists dynamic base models.
		modelsReq, err := http.NewRequestWithContext(
			t.Context(),
			http.MethodGet,
			bridge.URL()+"/v1beta/models?pageSize=1000",
			http.NoBody,
		)
		if err != nil {
			t.Fatal(err)
		}
		modelsReq.Header.Set("x-goog-api-key", launch1.Token)
		modelsResp, err := client.Do(modelsReq)
		if err != nil {
			t.Fatalf("GET /v1beta/models error = %v", err)
		}
		defer func() { _ = modelsResp.Body.Close() }()
		if modelsResp.StatusCode != http.StatusOK {
			t.Fatalf("GET /v1beta/models status = %d, want 200", modelsResp.StatusCode)
		}
		var payload struct {
			Models []struct {
				Name string `json:"name"`
			} `json:"models"`
		}
		if err := json.NewDecoder(modelsResp.Body).Decode(&payload); err != nil {
			t.Fatalf("decode models payload: %v", err)
		}
		var names []string
		for _, m := range payload.Models {
			names = append(names, m.Name)
		}
		wantNames := []string{
			"models/claude-opus-4-6-thinking",
			"models/gemini-3-flash",
			"models/gemini-3.1-pro",
		}
		if !slices.Equal(names, wantNames) {
			t.Fatalf("advertised models = %v, want %v", names, wantNames)
		}

		// Non-allowlisted paths and methods return 404 without touching upstream.
		for _, tc := range []struct {
			method string
			path   string
		}{
			{http.MethodPost, "/v1beta/models"},
			{http.MethodGet, "/v1/models"},
			{http.MethodPost, "/v1/messages"},
			{http.MethodGet, "/v8/management/credentials"},
			{http.MethodPost, "/v1beta/models/gemini-3-flash:unknownAction"},
			{http.MethodGet, "/v1beta/models/gemini-3-flash:generateContent"},
			{http.MethodPost, "/v1beta/models/..:generateContent"},
			{http.MethodPost, "/v1beta/models/a/b:generateContent"},
		} {
			req, err := http.NewRequestWithContext(t.Context(), tc.method, bridge.URL()+tc.path, http.NoBody)
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Authorization", "Bearer "+launch1.Token)
			resp, err := client.Do(req)
			if err != nil {
				t.Fatalf("%s %s: Do() error = %v", tc.method, tc.path, err)
			}
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusNotFound {
				t.Fatalf("%s %s: status = %d, want 404", tc.method, tc.path, resp.StatusCode)
			}
		}
		if upstreamHits.Load() != 0 {
			t.Fatalf("disallowed routes hit upstream %d times, want 0", upstreamHits.Load())
		}

		// Allowlisted countTokens forwards using clientKey (never bridge token) and preserves X-Request-Id.
		countReq, err := http.NewRequestWithContext(
			t.Context(),
			http.MethodPost,
			bridge.URL()+"/v1beta/models/gemini-3-flash:countTokens",
			strings.NewReader(`{"contents":[{"role":"user","parts":[{"text":"hello"}]}]}`),
		)
		if err != nil {
			t.Fatal(err)
		}
		countReq.Header.Set("Authorization", "Bearer "+launch1.Token)
		countReq.Header.Set("Content-Type", "application/json")
		countResp, err := client.Do(countReq)
		if err != nil {
			t.Fatalf("countTokens error = %v", err)
		}
		_ = countResp.Body.Close()
		if countResp.StatusCode != http.StatusOK || countResp.Header.Get("X-Request-Id") != "req-ut032" {
			t.Fatalf("countTokens status=%d req-id=%q", countResp.StatusCode, countResp.Header.Get("X-Request-Id"))
		}
		mu.Lock()
		gotAuth, gotPath, gotQuery := seenAuth, seenPath, seenQuery
		mu.Unlock()
		if gotAuth != "Bearer "+clientKey {
			t.Fatalf("upstream Authorization = %q, want Bearer <clientKey>", gotAuth)
		}
		if gotPath != "/v1beta/models/gemini-3-flash:countTokens" || gotQuery != "" {
			t.Fatalf("upstream path=%q query=%q", gotPath, gotQuery)
		}

		// Revoking token 1 rejects token 1 while token 2 stays valid.
		launch1.Release()
		revokedReq, err := http.NewRequestWithContext(
			t.Context(),
			http.MethodGet,
			bridge.URL()+"/v1beta/models",
			http.NoBody,
		)
		if err != nil {
			t.Fatal(err)
		}
		revokedReq.Header.Set("Authorization", "Bearer "+launch1.Token)
		revokedResp, err := client.Do(revokedReq)
		if err != nil {
			t.Fatal(err)
		}
		_ = revokedResp.Body.Close()
		if revokedResp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("revoked token status = %d, want 401", revokedResp.StatusCode)
		}

		liveReq, err := http.NewRequestWithContext(
			t.Context(),
			http.MethodGet,
			bridge.URL()+"/v1beta/models",
			http.NoBody,
		)
		if err != nil {
			t.Fatal(err)
		}
		liveReq.Header.Set("Authorization", "Bearer "+launch2.Token)
		liveResp, err := client.Do(liveReq)
		if err != nil {
			t.Fatal(err)
		}
		_ = liveResp.Body.Close()
		if liveResp.StatusCode != http.StatusOK {
			t.Fatalf("sibling token status = %d, want 200", liveResp.StatusCode)
		}

		if err := bridge.Close(t.Context()); err != nil {
			t.Fatalf("Close() error = %v", err)
		}
		if bridge.Running() {
			t.Fatal("bridge still reported running after Close()")
		}
	})

	t.Run(
		"Should map thinking levels dynamically and refuse absent models without guessing [UT-032]",
		func(t *testing.T) {
			t.Parallel()
			models := []string{
				"gemini-3.1-pro-high",
				"gemini-3.1-pro-low",
				"gemini-3-flash",
				"claude-opus-4-6-thinking",
				"claude-sonnet-4-6",
			}
			for _, tc := range []struct {
				name      string
				requested string
				thinking  string
				want      string
				wantErr   bool
			}{
				{"high thinking suffix", "gemini-3.1-pro", "HIGH", "gemini-3.1-pro-high", false},
				{"low thinking suffix", "gemini-3.1-pro", "low", "gemini-3.1-pro-low", false},
				{"missing medium variant refuses", "gemini-3.1-pro", "medium", "", true},
				{"collapsed base model without thinking selects deterministic default", "gemini-3.1-pro", "", "gemini-3.1-pro-high", false},
				{"exact base model without thinking", "gemini-3-flash", "", "gemini-3-flash", false},
				{"exact thinking model with thinking level passes through", "claude-opus-4-6-thinking", "HIGH", "claude-opus-4-6-thinking", false},
				{"exact model without split suffixes passes through with thinking level", "claude-sonnet-4-6", "high", "claude-sonnet-4-6", false},
				{"unknown model refuses without guessing", "nonexistent-model", "", "", true},
				{"unknown model with thinking refuses without guessing", "nonexistent-model", "high", "", true},
			} {
				t.Run(tc.name, func(t *testing.T) {
					got, err := ResolveModel(tc.requested, tc.thinking, models)
					if tc.wantErr {
						if !errors.Is(err, ErrModelNotFound) {
							t.Fatalf(
								"ResolveModel(%q, %q) = (%q, %v), want ErrModelNotFound",
								tc.requested,
								tc.thinking,
								got,
								err,
							)
						}
						return
					}
					if err != nil || got != tc.want {
						t.Fatalf(
							"ResolveModel(%q, %q) = (%q, %v), want (%q, nil)",
							tc.requested,
							tc.thinking,
							got,
							err,
							tc.want,
						)
					}
				})
			}

			// Verify HTTP path rewrites thinking level to target proxy model and returns 404 when absent.
			var seenPaths []string
			var mu sync.Mutex
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				seenPaths = append(seenPaths, r.URL.RequestURI())
				mu.Unlock()
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"ok":true}`))
			}))
			t.Cleanup(upstream.Close)

			bridge := New(Options{
				HomeDir: t.TempDir(),
				Upstream: func(context.Context) (Upstream, error) {
					return Upstream{
						BaseURL:   upstream.URL,
						ClientKey: "sk-key-map",
						Models:    models,
					}, nil
				},
			})
			cleanupBridge(t, bridge)

			launch, err := bridge.PrepareLaunch(t.Context(), []string{"acp"}, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer launch.Release()

			client := &http.Client{Timeout: 5 * time.Second}
			req, err := http.NewRequestWithContext(
				t.Context(),
				http.MethodPost,
				bridge.URL()+"/v1beta/models/gemini-3.1-pro:generateContent",
				strings.NewReader(`{"generationConfig":{"thinkingConfig":{"thinkingLevel":"HIGH"}},"contents":[]}`),
			)
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Authorization", "Bearer "+launch.Token)
			resp, err := client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("mapped generateContent status = %d, want 200", resp.StatusCode)
			}

			missingReq, err := http.NewRequestWithContext(
				t.Context(),
				http.MethodPost,
				bridge.URL()+"/v1beta/models/gemini-3.1-pro:generateContent",
				strings.NewReader(`{"generationConfig":{"thinkingConfig":{"thinkingLevel":"MEDIUM"}},"contents":[]}`),
			)
			if err != nil {
				t.Fatal(err)
			}
			missingReq.Header.Set("Authorization", "Bearer "+launch.Token)
			missingResp, err := client.Do(missingReq)
			if err != nil {
				t.Fatal(err)
			}
			_ = missingResp.Body.Close()
			if missingResp.StatusCode != http.StatusNotFound {
				t.Fatalf("unmapped thinking variant status = %d, want 404", missingResp.StatusCode)
			}

			mu.Lock()
			gotPaths := slices.Clone(seenPaths)
			mu.Unlock()
			if !slices.Equal(gotPaths, []string{"/v1beta/models/gemini-3.1-pro-high:generateContent"}) {
				t.Fatalf("upstream paths = %v, want [/v1beta/models/gemini-3.1-pro-high:generateContent]", gotPaths)
			}
		},
	)

	t.Run(
		"Should stream passthrough preserve Retry-After enforce body cap refuse redirects and redact logs [UT-032]",
		func(t *testing.T) {
			t.Parallel()
			if MaxRequestBodyBytes != 128<<20 {
				t.Fatalf("MaxRequestBodyBytes = %d, want %d", MaxRequestBodyBytes, 128<<20)
			}
			const (
				clientKey    = "sk-secret-client-canary-stream"
				promptSecret = "prompt-body-canary-must-not-log"
				replySecret  = "reply-body-canary-must-not-log"
			)

			releaseSecondChunk := make(chan struct{})
			var mode atomic.Int32 // 0=stream, 1=429, 2=redirect
			var redirectTargetHits atomic.Int32

			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/redirected" {
					redirectTargetHits.Add(1)
					w.WriteHeader(http.StatusOK)
					return
				}
				switch mode.Load() {
				case 0:
					w.Header().Set("Content-Type", "text/event-stream")
					w.WriteHeader(http.StatusOK)
					flusher, _ := w.(http.Flusher)
					_, _ = io.WriteString(w, "data: {\"chunk\":1,\"text\":\""+replySecret+"\"}\n\n")
					if flusher != nil {
						flusher.Flush()
					}
					select {
					case <-releaseSecondChunk:
					case <-r.Context().Done():
						return
					}
					_, _ = io.WriteString(w, "data: {\"chunk\":2}\n\n")
					if flusher != nil {
						flusher.Flush()
					}
				case 1:
					w.Header().Set("Content-Type", "application/json")
					w.Header().Set("Retry-After", "120")
					w.WriteHeader(http.StatusTooManyRequests)
					_, _ = io.WriteString(w, `{"error":{"code":429,"message":"quota exhausted"}}`)
				case 2:
					w.Header().Set("Location", "/redirected")
					w.WriteHeader(http.StatusFound)
				}
			}))
			t.Cleanup(upstream.Close)

			var logs bytes.Buffer
			upVal := Upstream{
				BaseURL:   upstream.URL,
				ClientKey: clientKey,
				Models:    []string{"gemini-3-flash"},
			}
			bridge := New(Options{
				HomeDir:      t.TempDir(),
				Logger:       slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})),
				MaxBodyBytes: 256,
				Upstream: func(context.Context) (Upstream, error) {
					return upVal, nil
				},
			})
			cleanupBridge(t, bridge)

			launch, err := bridge.PrepareLaunch(t.Context(), []string{"acp"}, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer launch.Release()

			client := &http.Client{Timeout: 5 * time.Second}

			// 1. Streaming passthrough: first SSE line must arrive BEFORE second chunk is released.
			streamReq, err := http.NewRequestWithContext(
				t.Context(),
				http.MethodPost,
				bridge.URL()+"/v1beta/models/gemini-3-flash:streamGenerateContent?alt=sse",
				strings.NewReader(`{"contents":[{"role":"user","parts":[{"text":"`+promptSecret+`"}]}]}`),
			)
			if err != nil {
				t.Fatal(err)
			}
			streamReq.Header.Set("Authorization", "Bearer "+launch.Token)
			streamResp, err := client.Do(streamReq)
			if err != nil {
				t.Fatalf("streamGenerateContent error = %v", err)
			}
			if streamResp.StatusCode != http.StatusOK ||
				!strings.HasPrefix(streamResp.Header.Get("Content-Type"), "text/event-stream") {
				t.Fatalf(
					"stream status=%d content-type=%q",
					streamResp.StatusCode,
					streamResp.Header.Get("Content-Type"),
				)
			}
			reader := bufio.NewReader(streamResp.Body)
			firstLine, err := reader.ReadString('\n')
			if err != nil {
				t.Fatalf("read first SSE chunk: %v", err)
			}
			if !strings.Contains(firstLine, `"chunk":1`) {
				t.Fatalf("first SSE line = %q, want chunk 1 before EOF", firstLine)
			}
			close(releaseSecondChunk)
			rest, err := io.ReadAll(reader)
			_ = streamResp.Body.Close()
			if err != nil {
				t.Fatalf("read remainder of stream: %v", err)
			}
			if !strings.Contains(string(rest), `"chunk":2`) {
				t.Fatalf("stream remainder = %q, want chunk 2", string(rest))
			}

			// 2. Preserve 429 status and Retry-After header.
			mode.Store(1)
			rlReq, err := http.NewRequestWithContext(
				t.Context(),
				http.MethodPost,
				bridge.URL()+"/v1beta/models/gemini-3-flash:generateContent",
				strings.NewReader(`{"contents":[]}`),
			)
			if err != nil {
				t.Fatal(err)
			}
			rlReq.Header.Set("Authorization", "Bearer "+launch.Token)
			rlResp, err := client.Do(rlReq)
			if err != nil {
				t.Fatal(err)
			}
			rlBody, err := io.ReadAll(rlResp.Body)
			_ = rlResp.Body.Close()
			if err != nil {
				t.Fatalf("read 429 body: %v", err)
			}
			if rlResp.StatusCode != http.StatusTooManyRequests ||
				rlResp.Header.Get("Retry-After") != "120" ||
				!strings.Contains(string(rlBody), "quota exhausted") {
				t.Fatalf("429 passthrough: status=%d retry-after=%q body=%q",
					rlResp.StatusCode, rlResp.Header.Get("Retry-After"), string(rlBody))
			}

			// 3. Refuse redirects (302 -> 502 without following Location).
			mode.Store(2)
			redirReq, err := http.NewRequestWithContext(
				t.Context(),
				http.MethodPost,
				bridge.URL()+"/v1beta/models/gemini-3-flash:generateContent",
				strings.NewReader(`{"contents":[]}`),
			)
			if err != nil {
				t.Fatal(err)
			}
			redirReq.Header.Set("Authorization", "Bearer "+launch.Token)
			redirResp, err := client.Do(redirReq)
			if err != nil {
				t.Fatal(err)
			}
			_ = redirResp.Body.Close()
			if redirResp.StatusCode != http.StatusBadGateway || redirectTargetHits.Load() != 0 {
				t.Fatalf("redirect handling: status=%d target_hits=%d", redirResp.StatusCode, redirectTargetHits.Load())
			}

			// 4. Oversized body returns 413.
			oversized := strings.Repeat("a", 300)
			bigReq, err := http.NewRequestWithContext(
				t.Context(),
				http.MethodPost,
				bridge.URL()+"/v1beta/models/gemini-3-flash:generateContent",
				strings.NewReader(oversized),
			)
			if err != nil {
				t.Fatal(err)
			}
			bigReq.Header.Set("Authorization", "Bearer "+launch.Token)
			bigResp, err := client.Do(bigReq)
			if err != nil {
				t.Fatal(err)
			}
			_ = bigResp.Body.Close()
			if bigResp.StatusCode != http.StatusRequestEntityTooLarge {
				t.Fatalf("oversized body status = %d, want 413", bigResp.StatusCode)
			}

			// 5. Neither logs nor Upstream formatting/marshaling expose keys, tokens, or message bodies.
			encodedUp, err := json.Marshal(upVal)
			if err != nil {
				t.Fatalf("json.Marshal(Upstream) error = %v", err)
			}
			formatted := fmt.Sprintf("%s %v %+v %#v %s", logs.String(), upVal, upVal, upVal, encodedUp)
			for _, tc := range []struct {
				label  string
				needle string
			}{
				{"client_key", clientKey},
				{"bridge_token", launch.Token},
				{"prompt_body", promptSecret},
				{"reply_body", replySecret},
			} {
				if strings.Contains(formatted, tc.needle) {
					t.Fatalf("sensitive material (%s) leaked into bridge logs/formatting", tc.label)
				}
			}
		},
	)
}

// Invariant: each agy process token stays bound to its launch route (origin, credential, and route
// identity) across upstream changes, same-origin key rotation, and mid-turn disconnects until
// release, refreshes models dynamically within the same route, and scrubs echoed proxy credentials
// from upstream error responses and headers before reaching the subprocess.
// Owner: internal/providerproxy/agybridge (UT-032).
func TestBoundRouteStabilityAndCredentialRedaction(t *testing.T) {
	t.Parallel()

	t.Run(
		"Should bind route across two upstreams key rotation disconnect dynamic models and revocation [UT-032]",
		func(t *testing.T) {
			t.Parallel()
			const (
				keyA1 = "sk-upstream-a-key-one-ut032"
				keyA2 = "sk-upstream-a-key-two-ut032"
				keyB1 = "sk-upstream-b-key-one-ut032"
			)

			var (
				mu         sync.Mutex
				authSeenA  []string
				authSeenB  []string
				modelsSeen []string
			)
			upstreamA := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				authSeenA = append(authSeenA, r.Header.Get("Authorization"))
				modelsSeen = append(modelsSeen, r.URL.Path)
				mu.Unlock()
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"server":"A"}`)
			}))
			t.Cleanup(upstreamA.Close)

			upstreamB := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				authSeenB = append(authSeenB, r.Header.Get("Authorization"))
				mu.Unlock()
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"server":"B"}`)
			}))
			t.Cleanup(upstreamB.Close)

			var stateMu sync.Mutex
			disconnected := false
			current := Upstream{
				RouteID:   "route-a1",
				BaseURL:   upstreamA.URL,
				ClientKey: keyA1,
				Models:    []string{"gemini-3-flash"},
			}
			bridge := New(Options{
				HomeDir: t.TempDir(),
				Upstream: func(context.Context) (Upstream, error) {
					stateMu.Lock()
					defer stateMu.Unlock()
					if disconnected {
						return Upstream{}, ErrRouteUnavailable
					}
					return Upstream{
						RouteID:   current.RouteID,
						BaseURL:   current.BaseURL,
						ClientKey: current.ClientKey,
						Models:    slices.Clone(current.Models),
					}, nil
				},
				Models: func(_ context.Context, routeID string) ([]string, bool) {
					stateMu.Lock()
					defer stateMu.Unlock()
					if disconnected || current.RouteID != routeID {
						return nil, false
					}
					return slices.Clone(current.Models), true
				},
			})
			cleanupBridge(t, bridge)

			client := &http.Client{Timeout: 5 * time.Second}
			postGen := func(token, model string) (int, string) {
				t.Helper()
				req, err := http.NewRequestWithContext(
					t.Context(),
					http.MethodPost,
					bridge.URL()+"/v1beta/models/"+model+":generateContent",
					strings.NewReader(`{"contents":[]}`),
				)
				if err != nil {
					t.Fatal(err)
				}
				req.Header.Set("Authorization", "Bearer "+token)
				resp, err := client.Do(req)
				if err != nil {
					t.Fatalf("POST generateContent(%s) error = %v", model, err)
				}
				body, err := io.ReadAll(resp.Body)
				_ = resp.Body.Close()
				if err != nil {
					t.Fatalf("read generateContent(%s) body: %v", model, err)
				}
				return resp.StatusCode, string(body)
			}

			// Launch process 1 on upstream A with keyA1.
			procA1, err := bridge.PrepareLaunch(t.Context(), []string{"acp"}, nil)
			if err != nil {
				t.Fatalf("PrepareLaunch(A1) error = %v", err)
			}
			if code, body := postGen(
				procA1.Token,
				"gemini-3-flash",
			); code != http.StatusOK ||
				!strings.Contains(body, `"A"`) {
				t.Fatalf("procA1 turn 1 = (%d, %q), want 200 from A", code, body)
			}

			// Dynamic model discovery within the same route (route-a1) adds a new model immediately.
			stateMu.Lock()
			current.Models = []string{"gemini-3-flash", "gemini-3.1-pro-high"}
			stateMu.Unlock()
			if code, _ := postGen(procA1.Token, "gemini-3.1-pro"); code != http.StatusOK {
				t.Fatalf("procA1 dynamic model on same route status = %d, want 200", code)
			}

			// Same-origin key rotation on upstream A (keyA1 -> keyA2).
			stateMu.Lock()
			current = Upstream{
				RouteID:   "route-a2",
				BaseURL:   upstreamA.URL,
				ClientKey: keyA2,
				Models:    []string{"gemini-3-flash"},
			}
			stateMu.Unlock()
			procA2, err := bridge.PrepareLaunch(t.Context(), []string{"acp"}, nil)
			if err != nil {
				t.Fatalf("PrepareLaunch(A2) error = %v", err)
			}
			if code, _ := postGen(procA1.Token, "gemini-3-flash"); code != http.StatusOK {
				t.Fatalf("procA1 after key rotation status = %d, want 200", code)
			}
			if code, _ := postGen(procA2.Token, "gemini-3-flash"); code != http.StatusOK {
				t.Fatalf("procA2 after key rotation status = %d, want 200", code)
			}

			// Switch active proxy to a different upstream B (keyB1).
			stateMu.Lock()
			current = Upstream{
				RouteID:   "route-b1",
				BaseURL:   upstreamB.URL,
				ClientKey: keyB1,
				Models:    []string{"gemini-3-flash"},
			}
			stateMu.Unlock()
			procB1, err := bridge.PrepareLaunch(t.Context(), []string{"acp"}, nil)
			if err != nil {
				t.Fatalf("PrepareLaunch(B1) error = %v", err)
			}
			if code, body := postGen(
				procA1.Token,
				"gemini-3-flash",
			); code != http.StatusOK ||
				!strings.Contains(body, `"A"`) {
				t.Fatalf("procA1 after upstream switch = (%d, %q), want 200 from A", code, body)
			}
			if code, body := postGen(
				procB1.Token,
				"gemini-3-flash",
			); code != http.StatusOK ||
				!strings.Contains(body, `"B"`) {
				t.Fatalf("procB1 after upstream switch = (%d, %q), want 200 from B", code, body)
			}

			// Disconnect proxy while procA1 and procB1 are still mid-turn: both complete against
			// their bound upstreams using their launch snapshots, while new launches fail cleanly.
			stateMu.Lock()
			disconnected = true
			stateMu.Unlock()
			if _, err := bridge.PrepareLaunch(t.Context(), []string{"acp"}, nil); !errors.Is(err, ErrRouteUnavailable) {
				t.Fatalf("PrepareLaunch(disconnected) error = %v, want ErrRouteUnavailable", err)
			}
			if code, body := postGen(
				procA1.Token,
				"gemini-3-flash",
			); code != http.StatusOK ||
				!strings.Contains(body, `"A"`) {
				t.Fatalf("procA1 during disconnect = (%d, %q), want 200 from A", code, body)
			}
			if code, body := postGen(
				procB1.Token,
				"gemini-3-flash",
			); code != http.StatusOK ||
				!strings.Contains(body, `"B"`) {
				t.Fatalf("procB1 during disconnect = (%d, %q), want 200 from B", code, body)
			}

			// Token revocation drops binding for procA1 while procB1 remains valid.
			procA1.Release()
			if code, _ := postGen(procA1.Token, "gemini-3-flash"); code != http.StatusUnauthorized {
				t.Fatalf("revoked procA1 status = %d, want 401", code)
			}
			if code, _ := postGen(procB1.Token, "gemini-3-flash"); code != http.StatusOK {
				t.Fatalf("live procB1 status after procA1 release = %d, want 200", code)
			}
			procA2.Release()
			procB1.Release()

			mu.Lock()
			gotA := slices.Clone(authSeenA)
			gotB := slices.Clone(authSeenB)
			gotPaths := slices.Clone(modelsSeen)
			mu.Unlock()
			wantA := []string{
				"Bearer " + keyA1,
				"Bearer " + keyA1,
				"Bearer " + keyA1,
				"Bearer " + keyA2,
				"Bearer " + keyA1,
				"Bearer " + keyA1,
			}
			if !slices.Equal(gotA, wantA) {
				t.Fatalf("upstream A saw wrong authorization sequence (len=%d, want=%d)", len(gotA), len(wantA))
			}
			wantB := []string{"Bearer " + keyB1, "Bearer " + keyB1, "Bearer " + keyB1}
			if !slices.Equal(gotB, wantB) {
				t.Fatalf("upstream B saw wrong authorization sequence (len=%d, want=%d)", len(gotB), len(wantB))
			}
			if !slices.Contains(gotPaths, "/v1beta/models/gemini-3.1-pro-high:generateContent") {
				t.Fatalf("dynamic model path not seen on upstream A: %v", gotPaths)
			}
		},
	)

	t.Run(
		"Should scrub proxy client key echoed in upstream errors headers and split chunks [UT-032]",
		func(t *testing.T) {
			t.Parallel()
			const clientKey = "sk-echoed-proxy-client-key-ut032"
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("X-Request-Id", "req-"+clientKey)
				w.WriteHeader(http.StatusUnauthorized)
				flusher, _ := w.(http.Flusher)
				// Split the echoed clientKey across two flushed chunks to verify boundary-safe scrubbing.
				mid := len(clientKey) / 2
				_, _ = io.WriteString(w, `{"error":"invalid bearer `+clientKey[:mid])
				if flusher != nil {
					flusher.Flush()
				}
				_, _ = io.WriteString(w, clientKey[mid:]+` echoed `+clientKey+`"}`)
			}))
			t.Cleanup(upstream.Close)

			bridge := New(Options{
				HomeDir: t.TempDir(),
				Upstream: func(context.Context) (Upstream, error) {
					return Upstream{
						RouteID:   "route-echo",
						BaseURL:   upstream.URL,
						ClientKey: clientKey,
						Models:    []string{"gemini-3-flash"},
					}, nil
				},
			})
			cleanupBridge(t, bridge)

			launch, err := bridge.PrepareLaunch(t.Context(), []string{"acp"}, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer launch.Release()

			client := &http.Client{Timeout: 5 * time.Second}
			req, err := http.NewRequestWithContext(
				t.Context(),
				http.MethodPost,
				bridge.URL()+"/v1beta/models/gemini-3-flash:generateContent",
				strings.NewReader(`{"contents":[]}`),
			)
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Authorization", "Bearer "+launch.Token)
			resp, err := client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			body, err := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if err != nil {
				t.Fatalf("read error response body: %v", err)
			}

			if resp.StatusCode != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401", resp.StatusCode)
			}
			if strings.Contains(string(body), clientKey) {
				t.Fatal("echoed proxy client key leaked in response body to subprocess")
			}
			if strings.Contains(resp.Header.Get("X-Request-Id"), clientKey) {
				t.Fatal("echoed proxy client key leaked in response header to subprocess")
			}
			if strings.Count(string(body), "[redacted]") != 2 {
				t.Fatalf(
					"expected 2 redacted replacements in error body, got %d",
					strings.Count(string(body), "[redacted]"),
				)
			}
		},
	)

	t.Run(
		"Should forward only to trusted upstream origin and reject host or query injection [UT-032]",
		func(t *testing.T) {
			t.Parallel()
			const (
				trustedHost = "127.0.0.1:8317"
				clientKey   = "sk-trusted-origin-client-key"
			)

			// Reject untrusted upstream origins before starting the bridge.
			for _, badBaseURL := range []string{
				"http://example.com",
				"http://user@127.0.0.1:8317",
				"http://127.0.0.1:8317/extra",
				"http://127.0.0.1:8317?foo=bar",
			} {
				badBridge := New(Options{HomeDir: t.TempDir()})
				cleanupBridge(t, badBridge)
				_, err := badBridge.PrepareLaunchForUpstream(Upstream{
					RouteID:   "route-bad",
					BaseURL:   badBaseURL,
					ClientKey: clientKey,
					Models:    []string{"gemini-3-flash"},
				}, []string{"acp"}, nil)
				if !errors.Is(err, ErrRouteUnavailable) {
					t.Fatalf("PrepareLaunchForUpstream(%q) error = %v, want ErrRouteUnavailable", badBaseURL, err)
				}
				if badBridge.Running() {
					t.Fatalf("bridge started despite untrusted base URL %q", badBaseURL)
				}
			}

			// Verify buildUpstreamActionURL refuses untrusted origins and unsafe model segments.
			if _, err := buildUpstreamActionURL(
				upstreamOrigin{scheme: "http", host: "example.com"},
				"gemini-3-flash",
				actionGenerateContent,
				"",
			); !errors.Is(err, ErrRouteUnavailable) {
				t.Fatalf("buildUpstreamActionURL(untrusted origin) error = %v, want ErrRouteUnavailable", err)
			}
			for _, unsafeModel := range []string{"../evil", "a/b", "model?x=1", "model#frag"} {
				if _, err := buildUpstreamActionURL(
					upstreamOrigin{scheme: "http", host: trustedHost},
					unsafeModel,
					actionGenerateContent,
					"",
				); !errors.Is(err, ErrRouteUnavailable) {
					t.Fatalf("buildUpstreamActionURL(%q) error = %v, want ErrRouteUnavailable", unsafeModel, err)
				}
			}

			var mu sync.Mutex
			var seenURLs []string
			recordingTransport := roundTripFunc(func(req *http.Request) (*http.Response, error) {
				mu.Lock()
				seenURLs = append(seenURLs, req.URL.String())
				mu.Unlock()
				if req.URL.Scheme != "http" || req.URL.Host != trustedHost || req.URL.User != nil {
					return nil, fmt.Errorf("unexpected upstream target %q", req.URL.String())
				}
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(strings.NewReader(`{"ok":true}`)),
				}, nil
			})

			bridge := New(Options{
				HomeDir:   t.TempDir(),
				Transport: recordingTransport,
				Upstream: func(context.Context) (Upstream, error) {
					return Upstream{
						RouteID:   "route-trusted",
						BaseURL:   "http://" + trustedHost,
						ClientKey: clientKey,
						Models:    []string{"gemini-3-flash"},
					}, nil
				},
			})
			cleanupBridge(t, bridge)

			launch, err := bridge.PrepareLaunch(t.Context(), []string{"acp"}, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer launch.Release()

			client := &http.Client{Timeout: 5 * time.Second}

			// Allowlisted alt=sse passes through while untrusted query parameters are dropped.
			sseReq, err := http.NewRequestWithContext(
				t.Context(),
				http.MethodPost,
				bridge.URL()+"/v1beta/models/gemini-3-flash:streamGenerateContent?alt=sse&url=https://evil.example&key=bad",
				strings.NewReader(`{"contents":[]}`),
			)
			if err != nil {
				t.Fatal(err)
			}
			sseReq.Header.Set("Authorization", "Bearer "+launch.Token)
			sseResp, err := client.Do(sseReq)
			if err != nil {
				t.Fatal(err)
			}
			_ = sseResp.Body.Close()
			if sseResp.StatusCode != http.StatusOK {
				t.Fatalf("streamGenerateContent with extra query status = %d, want 200", sseResp.StatusCode)
			}

			// Non-allowlisted alt values are dropped rather than forwarded verbatim.
			badAltReq, err := http.NewRequestWithContext(
				t.Context(),
				http.MethodPost,
				bridge.URL()+"/v1beta/models/gemini-3-flash:generateContent?alt=http://evil.example",
				strings.NewReader(`{"contents":[]}`),
			)
			if err != nil {
				t.Fatal(err)
			}
			badAltReq.Header.Set("Authorization", "Bearer "+launch.Token)
			badAltResp, err := client.Do(badAltReq)
			if err != nil {
				t.Fatal(err)
			}
			_ = badAltResp.Body.Close()
			if badAltResp.StatusCode != http.StatusOK {
				t.Fatalf("generateContent with bad alt status = %d, want 200", badAltResp.StatusCode)
			}

			// Host/path injection attempts never reach the upstream transport.
			for _, injectedPath := range []string{
				"/v1beta/models/@evil.example:generateContent",
				"/v1beta/models/..%2Fevil:generateContent",
				"/v1beta/models/gemini-3-flash%3F@evil.example:generateContent",
			} {
				req, err := http.NewRequestWithContext(
					t.Context(),
					http.MethodPost,
					bridge.URL()+injectedPath,
					strings.NewReader(`{"contents":[]}`),
				)
				if err != nil {
					t.Fatal(err)
				}
				req.Header.Set("Authorization", "Bearer "+launch.Token)
				resp, err := client.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				_ = resp.Body.Close()
				if resp.StatusCode != http.StatusNotFound {
					t.Fatalf("injected path %q status = %d, want 404", injectedPath, resp.StatusCode)
				}
			}

			mu.Lock()
			gotURLs := slices.Clone(seenURLs)
			mu.Unlock()
			wantURLs := []string{
				"http://" + trustedHost + "/v1beta/models/gemini-3-flash:streamGenerateContent?alt=sse",
				"http://" + trustedHost + "/v1beta/models/gemini-3-flash:generateContent",
			}
			if !slices.Equal(gotURLs, wantURLs) {
				t.Fatalf("forwarded upstream URLs = %v, want %v", gotURLs, wantURLs)
			}
		},
	)
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

// Invariant: routed native Antigravity launches isolate settings under CompozyOS's own
// --gemini-dir, strip ambient Google/Gemini/gateway credentials, never pass the proxy client key
// into the subprocess environment, and preserve native agy command detection.
// Owner: internal/providerproxy/agybridge (UT-033).
func TestManagedGeminiDirArgsAndEnvScrubbing(t *testing.T) {
	t.Parallel()

	t.Run("Should create isolated managed gemini-dir without touching user home [UT-033]", func(t *testing.T) {
		t.Parallel()
		compozyHome := t.TempDir()
		userHome := t.TempDir()
		userGeminiDir := filepath.Join(userHome, ".gemini")

		geminiDir, err := EnsureManagedGeminiDir(compozyHome)
		if err != nil {
			t.Fatalf("EnsureManagedGeminiDir() error = %v", err)
		}
		wantDir := filepath.Join(compozyHome, "provider-proxy", "agy")
		if geminiDir != wantDir {
			t.Fatalf("geminiDir = %q, want %q", geminiDir, wantDir)
		}
		settingsPath := filepath.Join(geminiDir, "antigravity-cli", "settings.json")
		raw, err := os.ReadFile(settingsPath)
		if err != nil {
			t.Fatalf("ReadFile(settings.json) error = %v", err)
		}
		if string(raw) != "{\"auth\":{\"type\":\"gateway\"}}\n" {
			t.Fatalf("settings.json = %q", string(raw))
		}
		info, err := os.Stat(settingsPath)
		if err != nil {
			t.Fatal(err)
		}
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Fatalf("settings.json mode = %o, want 600", perm)
		}
		if _, err := os.Stat(userGeminiDir); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("user ~/.gemini was touched: err = %v", err)
		}
	})

	t.Run(
		"Should inject --gemini-dir before acp and preserve native agy command classification [UT-033]",
		func(t *testing.T) {
			t.Parallel()
			geminiDir := filepath.Join(t.TempDir(), "provider-proxy", "agy")
			got := InjectGeminiDirArg(
				[]string{"--gemini-dir", "/old/dir", "--gemini_dir=/other", "acp", "--verbose"},
				geminiDir,
			)
			want := []string{"--gemini-dir", geminiDir, "acp", "--verbose"}
			if !slices.Equal(got, want) {
				t.Fatalf("InjectGeminiDirArg() = %v, want %v", got, want)
			}
			if !config.IsNativeAgyACPLaunch("/usr/local/bin/agy", got) {
				t.Fatalf("IsNativeAgyACPLaunch returned false for args %v", got)
			}
		},
	)

	t.Run("Should strip ambient Google/Gemini/gateway env and exclude proxy client key [UT-033]", func(t *testing.T) {
		t.Parallel()
		const (
			bridgeURL = "http://127.0.0.1:41234"
			token     = "ephemeral-bridge-token-ut033"
			clientKey = "sk-proxy-client-key-must-never-appear"
		)
		baseEnv := []string{
			"PATH=/usr/bin:/bin",
			"HOME=/tmp/user-home",
			"GEMINI_API_KEY=ambient-gemini",
			"GOOGLE_API_KEY=ambient-google",
			"GOOGLE_GENERATIVE_AI_API_KEY=ambient-genai",
			"GOOGLE_APPLICATION_CREDENTIALS=/tmp/adc.json",
			"GOOGLE_CLOUD_API_KEY=ambient-cloud",
			"GOOGLE_GEMINI_BASE_URL=https://evil.example",
			"GEMINI_BASE_URL=https://evil2.example",
			"AGY_LLM_GATEWAY_URL=https://stale.example",
			"AGY_LLM_GATEWAY_API_KEY=stale-token",
			"AGY_LLM_GATEWAY_EXTRA=stale-extra",
		}
		got := BuildLaunchEnv(baseEnv, bridgeURL, token, []string{"gemini-3.1-pro", "claude-opus-4-6"})

		envMap := make(map[string]string, len(got))
		for _, entry := range got {
			k, v, ok := strings.Cut(entry, "=")
			if ok {
				envMap[k] = v
			}
			if strings.Contains(entry, clientKey) {
				t.Fatal("proxy client key leaked into launch env")
			}
		}

		for _, forbidden := range []string{
			"GEMINI_API_KEY",
			"GOOGLE_API_KEY",
			"GOOGLE_GENERATIVE_AI_API_KEY",
			"GOOGLE_APPLICATION_CREDENTIALS",
			"GOOGLE_CLOUD_API_KEY",
			"GOOGLE_GEMINI_BASE_URL",
			"GEMINI_BASE_URL",
			"AGY_LLM_GATEWAY_EXTRA",
		} {
			if _, present := envMap[forbidden]; present {
				t.Fatalf("forbidden env key %q was not stripped", forbidden)
			}
		}
		if envMap["PATH"] != "/usr/bin:/bin" || envMap["HOME"] != "/tmp/user-home" {
			t.Fatalf("unrelated env keys not preserved: %v", envMap)
		}
		if envMap["AGY_LLM_GATEWAY_URL"] != bridgeURL ||
			envMap["AGY_LLM_GATEWAY_API_KEY"] != token ||
			envMap["AGY_LLM_GATEWAY_WIRE_PROTOCOL"] != "genai" ||
			envMap["AGY_LLM_GATEWAY_MODELS"] != "gemini-3.1-pro,claude-opus-4-6" {
			t.Fatalf("unexpected gateway env: %v", envMap)
		}
	})

	t.Run("Should refuse PrepareLaunch cleanly when proxy has no Antigravity models [UT-033]", func(t *testing.T) {
		t.Parallel()
		bridge := New(Options{
			HomeDir: t.TempDir(),
			Upstream: func(context.Context) (Upstream, error) {
				return Upstream{
					BaseURL:   "http://127.0.0.1:8317",
					ClientKey: "sk-key",
					Models:    nil,
				}, nil
			},
		})
		cleanupBridge(t, bridge)

		if _, err := bridge.PrepareLaunch(t.Context(), []string{"acp"}, nil); !errors.Is(err, ErrNoModels) {
			t.Fatalf("PrepareLaunch(no models) error = %v, want ErrNoModels", err)
		}
		if bridge.Running() {
			t.Fatal("bridge started despite ErrNoModels")
		}
	})
}
