package agybridge

import (
	"bufio"
	"bytes"
	"compress/gzip"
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
	"testing/iotest"
	"time"
	"unicode/utf16"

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
					RouteID:   "route-ut032",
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

		// Cross-provider allowlisted routes return 401 for an agy token without touching upstream.
		for _, tc := range []struct {
			method string
			path   string
		}{
			{http.MethodGet, "/v1/models"},
			{http.MethodPost, "/v1/messages"},
			{http.MethodPost, "/v1/messages/count_tokens"},
			{http.MethodPost, "/v1/responses"},
			{http.MethodPost, "/v1/responses/compact"},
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
			if resp.StatusCode != http.StatusUnauthorized {
				t.Fatalf("%s %s: status = %d, want 401", tc.method, tc.path, resp.StatusCode)
			}
		}

		// Non-allowlisted paths and methods return 404 without touching upstream.
		for _, tc := range []struct {
			method string
			path   string
		}{
			{http.MethodPost, "/v1beta/models"},
			{http.MethodPost, "/v1/models"},
			{http.MethodPost, "/v1/chat/completions"},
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
						RouteID:   "route-map",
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
				RouteID:   "route-stream",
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
				_, err := badBridge.PrepareLaunchForUpstream(t.Context(), Upstream{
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

		geminiDir, err := EnsureManagedGeminiDir(t.Context(), compozyHome)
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
					RouteID:   "route-empty-models",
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

func makeGzipBytes(t *testing.T, raw []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	if _, err := gw.Write(raw); err != nil {
		t.Fatalf("gzip.Write() error = %v", err)
	}
	if err := gw.Close(); err != nil {
		t.Fatalf("gzip.Close() error = %v", err)
	}
	return buf.Bytes()
}

type lockedLogBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedLogBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedLogBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// Invariant: the single shared loopback bridge binds Claude Code, Codex, and Antigravity onto one
// listener and token store, enforces non-empty route identity, family-specific credential headers,
// ambiguous-credential rejection, cross-family isolation, transparent passthrough, revocation
// cancellation, and listener lifetime independent of process-start deadlines.
// Owner: internal/providerproxy/agybridge (ADR-003, ADR-007).
func TestSharedBridgeBindingsIsolationAndPassthrough(t *testing.T) {
	t.Parallel()

	t.Run(
		"Should share one listener require route id redact binding and isolate families and headers",
		func(t *testing.T) {
			t.Parallel()
			const (
				claudeKey = "sk-claude-client-key-shared"
				codexKey  = "sk-codex-client-key-shared"
				agyKey    = "sk-agy-client-key-shared"
			)

			var (
				mu          sync.Mutex
				seenAuths   []string
				seenAPIKeys []string
				seenPaths   []string
			)
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				seenAuths = append(seenAuths, r.Header.Get("Authorization"))
				seenAPIKeys = append(seenAPIKeys, r.Header.Get("X-Api-Key"))
				seenPaths = append(seenPaths, r.Method+" "+r.URL.Path)
				mu.Unlock()
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusOK)
				if _, err := io.WriteString(w, `{"ok":true}`); err != nil {
					t.Errorf("write upstream response: %v", err)
				}
			}))
			t.Cleanup(upstream.Close)

			bridge := New(Options{HomeDir: t.TempDir()})
			cleanupBridge(t, bridge)

			// Validation: unsupported family, empty RouteID, empty ClientKey, and untrusted origin fail before start.
			if _, err := bridge.BindRoute(t.Context(), "opencode", Upstream{
				RouteID:   "r1",
				BaseURL:   upstream.URL,
				ClientKey: claudeKey,
			}); !errors.Is(err, ErrUnsupportedFamily) {
				t.Fatalf("BindRoute(unsupported) error = %v, want ErrUnsupportedFamily", err)
			}
			for _, bad := range []Upstream{
				{RouteID: "", BaseURL: upstream.URL, ClientKey: claudeKey},
				{RouteID: "r1", BaseURL: upstream.URL, ClientKey: ""},
				{RouteID: "r1", BaseURL: upstream.URL + "/v1", ClientKey: claudeKey},
				{RouteID: "r1", BaseURL: "http://example.com", ClientKey: claudeKey},
			} {
				if _, err := bridge.BindRoute(t.Context(), FamilyClaude, bad); !errors.Is(err, ErrRouteUnavailable) {
					t.Fatalf("BindRoute(%+v) error = %v, want ErrRouteUnavailable", bad, err)
				}
			}
			if bridge.Running() {
				t.Fatal("bridge started despite rejected BindRoute inputs")
			}

			// Mutating caller slice after BindRoute must not affect bound models.
			models := []string{"gemini-3-flash"}
			claudeBind, err := bridge.BindRoute(t.Context(), FamilyClaude, Upstream{
				RouteID:   "route-claude",
				BaseURL:   upstream.URL,
				ClientKey: claudeKey,
			})
			if err != nil {
				t.Fatalf("BindRoute(claude) error = %v", err)
			}
			defer claudeBind.Release()

			codexBind, err := bridge.BindRoute(t.Context(), FamilyCodex, Upstream{
				RouteID:   "route-codex",
				BaseURL:   upstream.URL,
				ClientKey: codexKey,
			})
			if err != nil {
				t.Fatalf("BindRoute(codex) error = %v", err)
			}
			defer codexBind.Release()

			agyBind, err := bridge.BindRoute(t.Context(), FamilyAgy, Upstream{
				RouteID:   "route-agy",
				BaseURL:   upstream.URL,
				ClientKey: agyKey,
				Models:    models,
			})
			if err != nil {
				t.Fatalf("BindRoute(agy) error = %v", err)
			}
			defer agyBind.Release()
			models[0] = "mutated-model"

			if claudeBind.URL != codexBind.URL || codexBind.URL != agyBind.URL || claudeBind.URL != bridge.URL() {
				t.Fatalf("expected single shared listener URL, got claude=%q codex=%q agy=%q bridge=%q",
					claudeBind.URL, codexBind.URL, agyBind.URL, bridge.URL())
			}
			if claudeBind.Token == codexBind.Token || codexBind.Token == agyBind.Token {
				t.Fatal("expected distinct per-process tokens across families")
			}

			// RouteBinding never exposes its token in formatting, logging, or JSON.
			bindJSON, err := json.Marshal(claudeBind)
			if err != nil {
				t.Fatalf("json.Marshal(RouteBinding) error = %v", err)
			}
			rendered := fmt.Sprintf(
				"%v %+v %#v %s %v",
				claudeBind,
				claudeBind,
				claudeBind,
				bindJSON,
				claudeBind.LogValue(),
			)
			if strings.Contains(rendered, claudeBind.Token) {
				t.Fatal("RouteBinding leaked token in formatting, log value, or JSON")
			}

			client := &http.Client{Timeout: 5 * time.Second}
			doReq := func(method, path string, headers http.Header) int {
				t.Helper()
				var body io.Reader = http.NoBody
				if method == http.MethodPost {
					body = strings.NewReader(`{}`)
				}
				req, reqErr := http.NewRequestWithContext(t.Context(), method, bridge.URL()+path, body)
				if reqErr != nil {
					t.Fatal(reqErr)
				}
				for k, vals := range headers {
					for _, v := range vals {
						req.Header.Add(k, v)
					}
				}
				resp, doErr := client.Do(req)
				if doErr != nil {
					t.Fatalf("%s %s error = %v", method, path, doErr)
				}
				if closeErr := resp.Body.Close(); closeErr != nil {
					t.Fatalf("close response body: %v", closeErr)
				}
				return resp.StatusCode
			}

			// Header/family matching and ambiguity checks, including shared GET /v1/models.
			cases := []struct {
				name    string
				method  string
				path    string
				headers http.Header
				want    int
			}{
				{
					name:   "claude models via X-Api-Key with placeholder Authorization",
					method: http.MethodGet,
					path:   "/v1/models",
					headers: http.Header{
						"X-Api-Key":     {claudeBind.Token},
						"Authorization": {"Bearer claude-placeholder"},
					},
					want: http.StatusOK,
				},
				{
					name:    "codex models via Bearer",
					method:  http.MethodGet,
					path:    "/v1/models",
					headers: http.Header{"Authorization": {"Bearer " + codexBind.Token}},
					want:    http.StatusOK,
				},
				{
					name:    "claude token in Bearer rejected on shared models path",
					method:  http.MethodGet,
					path:    "/v1/models",
					headers: http.Header{"Authorization": {"Bearer " + claudeBind.Token}},
					want:    http.StatusUnauthorized,
				},
				{
					name:    "codex token in X-Api-Key rejected on shared models path",
					method:  http.MethodGet,
					path:    "/v1/models",
					headers: http.Header{"X-Api-Key": {codexBind.Token}},
					want:    http.StatusUnauthorized,
				},
				{
					name:    "agy token rejected on shared models path",
					method:  http.MethodGet,
					path:    "/v1/models",
					headers: http.Header{"Authorization": {"Bearer " + agyBind.Token}},
					want:    http.StatusUnauthorized,
				},
				{
					name:   "ambiguous claude X-Api-Key plus live codex Bearer rejected",
					method: http.MethodGet,
					path:   "/v1/models",
					headers: http.Header{
						"X-Api-Key":     {claudeBind.Token},
						"Authorization": {"Bearer " + codexBind.Token},
					},
					want: http.StatusUnauthorized,
				},
				{
					name:    "ambiguous codex Bearer plus X-Api-Key rejected",
					method:  http.MethodPost,
					path:    "/v1/responses",
					headers: http.Header{"Authorization": {"Bearer " + codexBind.Token}, "X-Api-Key": {"extra"}},
					want:    http.StatusUnauthorized,
				},
				{
					name:    "ambiguous duplicate X-Api-Key headers rejected",
					method:  http.MethodPost,
					path:    "/v1/messages",
					headers: http.Header{"X-Api-Key": {claudeBind.Token, claudeBind.Token}},
					want:    http.StatusUnauthorized,
				},
				{
					name:   "ambiguous agy Bearer plus x-goog-api-key rejected",
					method: http.MethodGet,
					path:   "/v1beta/models",
					headers: http.Header{
						"Authorization":  {"Bearer " + agyBind.Token},
						"X-Goog-Api-Key": {agyBind.Token},
					},
					want: http.StatusUnauthorized,
				},
				{
					name:    "claude token on codex responses rejected with 401",
					method:  http.MethodPost,
					path:    "/v1/responses",
					headers: http.Header{"X-Api-Key": {claudeBind.Token}},
					want:    http.StatusUnauthorized,
				},
				{
					name:    "codex token on claude messages rejected with 401",
					method:  http.MethodPost,
					path:    "/v1/messages",
					headers: http.Header{"Authorization": {"Bearer " + codexBind.Token}},
					want:    http.StatusUnauthorized,
				},
				{
					name:    "claude token on disallowed management path returns 404",
					method:  http.MethodGet,
					path:    "/v8/management/credentials",
					headers: http.Header{"X-Api-Key": {claudeBind.Token}},
					want:    http.StatusNotFound,
				},
				{
					name:    "codex token on disallowed chat completions returns 404",
					method:  http.MethodPost,
					path:    "/v1/chat/completions",
					headers: http.Header{"Authorization": {"Bearer " + codexBind.Token}},
					want:    http.StatusNotFound,
				},
			}
			for _, tc := range cases {
				if got := doReq(tc.method, tc.path, tc.headers); got != tc.want {
					t.Fatalf("%s: status = %d, want %d", tc.name, got, tc.want)
				}
			}

			mu.Lock()
			gotPaths := slices.Clone(seenPaths)
			gotAuths := slices.Clone(seenAuths)
			gotAPIKeys := slices.Clone(seenAPIKeys)
			mu.Unlock()
			if !slices.Equal(gotPaths, []string{"GET /v1/models", "GET /v1/models"}) {
				t.Fatalf("upstream paths = %v, want two GET /v1/models calls", gotPaths)
			}
			if gotAPIKeys[0] != claudeKey || gotAuths[0] != "" {
				t.Fatalf("claude upstream creds = (apiKey=%q, auth=%q), want X-Api-Key only",
					gotAPIKeys[0], gotAuths[0])
			}
			if gotAuths[1] != "Bearer "+codexKey || gotAPIKeys[1] != "" {
				t.Fatalf("codex upstream creds = (apiKey=%q, auth=%q), want Bearer only",
					gotAPIKeys[1], gotAuths[1])
			}
		},
	)

	t.Run(
		"Should forward Claude and Codex transparently preserving encoding query affinity headers and streaming",
		func(t *testing.T) {
			t.Parallel()
			const (
				claudeKey = "sk-claude-passthrough-key"
				codexKey  = "sk-codex-passthrough-key"
			)

			gzipReqBody := makeGzipBytes(t, []byte(`{"model":"claude-sonnet-4-6","messages":[]}`))
			padding := strings.Repeat("p", streamCopyBufferSize-len(`{"id":"msg_1","error":"`)-10)
			gzipPlainResp := `{"id":"msg_1","error":"` + padding + claudeKey + `","echo":"` + claudeKey + `"}`
			gzipRespBody := makeGzipBytes(t, []byte(gzipPlainResp))
			releaseChunk := make(chan struct{})

			var (
				mu           sync.Mutex
				gotReqBody   []byte
				gotReqHeader http.Header
				gotReqQuery  string
				redirectHits atomic.Int32
			)
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/redirected":
					redirectHits.Add(1)
					w.WriteHeader(http.StatusOK)
				case "/v1/messages":
					body, readErr := io.ReadAll(r.Body)
					if readErr != nil {
						t.Errorf("read upstream body: %v", readErr)
					}
					mu.Lock()
					gotReqBody = body
					gotReqHeader = r.Header.Clone()
					gotReqQuery = r.URL.RawQuery
					mu.Unlock()
					w.Header().Set("Content-Type", "application/json")
					w.Header().Set("Content-Encoding", "gzip")
					w.Header().Set("X-Session-Affinity", "sticky-acct-1")
					w.WriteHeader(http.StatusOK)
					if _, err := w.Write(gzipRespBody); err != nil {
						t.Errorf("write gzip response: %v", err)
					}
				case "/v1/messages/count_tokens":
					w.Header().Set("Location", "/redirected")
					w.WriteHeader(http.StatusFound)
				case "/v1/responses":
					w.Header().Set("Content-Type", "text/event-stream")
					w.WriteHeader(http.StatusOK)
					flusher, _ := w.(http.Flusher)
					if _, err := io.WriteString(w, "data: {\"seq\":1}\n\n"); err != nil {
						return
					}
					if flusher != nil {
						flusher.Flush()
					}
					select {
					case <-releaseChunk:
					case <-r.Context().Done():
						return
					}
					if _, err := io.WriteString(w, "data: {\"seq\":2}\n\n"); err != nil {
						return
					}
					if flusher != nil {
						flusher.Flush()
					}
				case "/v1/responses/compact":
					w.Header().Set("Content-Type", "application/json")
					w.Header().Set("Retry-After", "45")
					w.WriteHeader(http.StatusTooManyRequests)
					if _, err := io.WriteString(w, `{"error":"rate_limited"}`); err != nil {
						t.Errorf("write 429 response: %v", err)
					}
				}
			}))
			t.Cleanup(upstream.Close)

			bridge := New(Options{HomeDir: t.TempDir(), MaxBodyBytes: 512})
			cleanupBridge(t, bridge)

			claudeBind, err := bridge.BindRoute(t.Context(), FamilyClaude, Upstream{
				RouteID:   "r-claude",
				BaseURL:   upstream.URL,
				ClientKey: claudeKey,
			})
			if err != nil {
				t.Fatal(err)
			}
			defer claudeBind.Release()

			codexBind, err := bridge.BindRoute(t.Context(), FamilyCodex, Upstream{
				RouteID:   "r-codex",
				BaseURL:   upstream.URL,
				ClientKey: codexKey,
			})
			if err != nil {
				t.Fatal(err)
			}
			defer codexBind.Release()

			// Disable automatic decompression in the test client so we inspect raw Content-Encoding bytes.
			client := &http.Client{
				Timeout:   5 * time.Second,
				Transport: &http.Transport{DisableCompression: true},
			}

			// 1. Claude POST /v1/messages sends Accept-Encoding: identity, decodes gzip responses,
			// strips Content-Encoding and Content-Length, and redacts the client key across chunks.
			msgReq, err := http.NewRequestWithContext(
				t.Context(),
				http.MethodPost,
				claudeBind.URL+"/v1/messages?beta=true&b=2&a=1",
				bytes.NewReader(gzipReqBody),
			)
			if err != nil {
				t.Fatal(err)
			}
			msgReq.Header.Set("X-Api-Key", claudeBind.Token)
			msgReq.Header.Set("Authorization", "Bearer placeholder-strip-me")
			msgReq.Header.Set("Proxy-Authorization", "Basic c3RyaXAtbWU=")
			msgReq.Header.Set("Content-Type", "application/json")
			msgReq.Header.Set("Content-Encoding", "gzip")
			msgReq.Header.Set("Accept-Encoding", "gzip, br")
			msgReq.Header.Set("Anthropic-Version", "2023-06-01")
			msgReq.Header.Set("X-Session-Id", "sess-affinity-42")

			msgResp, err := client.Do(msgReq)
			if err != nil {
				t.Fatalf("POST /v1/messages error = %v", err)
			}
			respBytes, err := io.ReadAll(msgResp.Body)
			if closeErr := msgResp.Body.Close(); closeErr != nil {
				t.Fatalf("close msgResp body: %v", closeErr)
			}
			if err != nil {
				t.Fatalf("read msgResp body: %v", err)
			}
			wantDecoded := strings.ReplaceAll(gzipPlainResp, claudeKey, redactedString)
			if msgResp.StatusCode != http.StatusOK ||
				msgResp.Header.Get("Content-Encoding") != "" ||
				msgResp.Header.Get("Content-Length") != "" ||
				msgResp.Header.Get("X-Session-Affinity") != "sticky-acct-1" ||
				strings.Contains(string(respBytes), claudeKey) ||
				string(respBytes) != wantDecoded {
				t.Fatalf(
					"gzip redaction mismatch: status=%d ce=%q cl=%q affinity=%q leaked=%v len=%d wantLen=%d",
					msgResp.StatusCode,
					msgResp.Header.Get("Content-Encoding"),
					msgResp.Header.Get("Content-Length"),
					msgResp.Header.Get("X-Session-Affinity"),
					strings.Contains(string(respBytes), claudeKey),
					len(respBytes),
					len(wantDecoded),
				)
			}

			mu.Lock()
			seenBody := slices.Clone(gotReqBody)
			seenHeader := gotReqHeader.Clone()
			seenQuery := gotReqQuery
			mu.Unlock()
			if !bytes.Equal(seenBody, gzipReqBody) ||
				seenQuery != "beta=true&b=2&a=1" ||
				seenHeader.Get("Content-Encoding") != "gzip" ||
				seenHeader.Get("Accept-Encoding") != "identity" ||
				seenHeader.Get("Anthropic-Version") != "2023-06-01" ||
				seenHeader.Get("X-Session-Id") != "sess-affinity-42" ||
				seenHeader.Get("X-Api-Key") != claudeKey ||
				seenHeader.Get("Authorization") != "" ||
				seenHeader.Get("Proxy-Authorization") != "" {
				t.Fatalf("upstream request headers/query/body mismatch: query=%q headers=%v",
					seenQuery, seenHeader)
			}

			// 2. Redirect on POST /v1/messages/count_tokens returns 502 without following Location.
			redirReq, err := http.NewRequestWithContext(
				t.Context(),
				http.MethodPost,
				claudeBind.URL+"/v1/messages/count_tokens",
				strings.NewReader(`{}`),
			)
			if err != nil {
				t.Fatal(err)
			}
			redirReq.Header.Set("X-Api-Key", claudeBind.Token)
			redirResp, err := client.Do(redirReq)
			if err != nil {
				t.Fatal(err)
			}
			if closeErr := redirResp.Body.Close(); closeErr != nil {
				t.Fatalf("close redirResp body: %v", closeErr)
			}
			if redirResp.StatusCode != http.StatusBadGateway || redirectHits.Load() != 0 {
				t.Fatalf("redirect status=%d hits=%d, want 502/0", redirResp.StatusCode, redirectHits.Load())
			}

			// 3. Codex POST /v1/responses streams chunk 1 before chunk 2 is released.
			streamReq, err := http.NewRequestWithContext(
				t.Context(),
				http.MethodPost,
				codexBind.URL+"/v1/responses",
				strings.NewReader(`{"model":"gpt-5","stream":true}`),
			)
			if err != nil {
				t.Fatal(err)
			}
			streamReq.Header.Set("Authorization", "Bearer "+codexBind.Token)
			streamResp, err := client.Do(streamReq)
			if err != nil {
				t.Fatalf("POST /v1/responses error = %v", err)
			}
			reader := bufio.NewReader(streamResp.Body)
			line1, err := reader.ReadString('\n')
			if err != nil || !strings.Contains(line1, `"seq":1`) {
				t.Fatalf("stream chunk 1 = (%q, %v), want seq 1 before EOF", line1, err)
			}
			close(releaseChunk)
			rem, err := io.ReadAll(reader)
			if closeErr := streamResp.Body.Close(); closeErr != nil {
				t.Fatalf("close streamResp body: %v", closeErr)
			}
			if err != nil || !strings.Contains(string(rem), `"seq":2`) {
				t.Fatalf("stream remainder = (%q, %v), want seq 2", string(rem), err)
			}

			// 4. Codex POST /v1/responses/compact preserves 429 + Retry-After, and enforces body cap (413).
			rlReq, err := http.NewRequestWithContext(
				t.Context(),
				http.MethodPost,
				codexBind.URL+"/v1/responses/compact",
				strings.NewReader(`{}`),
			)
			if err != nil {
				t.Fatal(err)
			}
			rlReq.Header.Set("Authorization", "Bearer "+codexBind.Token)
			rlResp, err := client.Do(rlReq)
			if err != nil {
				t.Fatal(err)
			}
			if closeErr := rlResp.Body.Close(); closeErr != nil {
				t.Fatalf("close rlResp body: %v", closeErr)
			}
			if rlResp.StatusCode != http.StatusTooManyRequests || rlResp.Header.Get("Retry-After") != "45" {
				t.Fatalf("429 passthrough status=%d retry-after=%q, want 429/45",
					rlResp.StatusCode, rlResp.Header.Get("Retry-After"))
			}

			bigReq, err := http.NewRequestWithContext(
				t.Context(),
				http.MethodPost,
				codexBind.URL+"/v1/responses",
				strings.NewReader(strings.Repeat("x", 600)),
			)
			if err != nil {
				t.Fatal(err)
			}
			bigReq.Header.Set("Authorization", "Bearer "+codexBind.Token)
			bigResp, err := client.Do(bigReq)
			if err != nil {
				t.Fatal(err)
			}
			if closeErr := bigResp.Body.Close(); closeErr != nil {
				t.Fatalf("close bigResp body: %v", closeErr)
			}
			if bigResp.StatusCode != http.StatusRequestEntityTooLarge {
				t.Fatalf("oversized codex body status = %d, want 413", bigResp.StatusCode)
			}

			// 5. Stopped upstream proxy returns 502.
			upstream.Close()
			downReq, err := http.NewRequestWithContext(
				t.Context(),
				http.MethodGet,
				codexBind.URL+"/v1/models",
				http.NoBody,
			)
			if err != nil {
				t.Fatal(err)
			}
			downReq.Header.Set("Authorization", "Bearer "+codexBind.Token)
			downResp, err := client.Do(downReq)
			if err != nil {
				t.Fatal(err)
			}
			if closeErr := downResp.Body.Close(); closeErr != nil {
				t.Fatalf("close downResp body: %v", closeErr)
			}
			if downResp.StatusCode != http.StatusBadGateway {
				t.Fatalf("stopped proxy status = %d, want 502", downResp.StatusCode)
			}
		},
	)

	t.Run(
		"Should decode gzip responses across chunks and reject unsupported or broken encodings on passthrough and agy",
		func(t *testing.T) {
			t.Parallel()
			const (
				claudeKey = "sk-fictional-claude-enc-key-9911"
				codexKey  = "sk-fictional-codex-enc-key-8822"
				agyKey    = "sk-fictional-agy-enc-key-7733"
			)

			releaseGzipSSE := make(chan struct{})
			var (
				mu                  sync.Mutex
				seenAcceptEncodings []string
			)

			var truncatedBuf bytes.Buffer
			truncGW := gzip.NewWriter(&truncatedBuf)
			if _, err := io.WriteString(truncGW, "safe-prefix-"); err != nil {
				t.Fatal(err)
			}
			if err := truncGW.Flush(); err != nil {
				t.Fatal(err)
			}
			truncatedGzip := slices.Clone(truncatedBuf.Bytes())
			multiEncodingGzip := makeGzipBytes(t, []byte("multi-"+claudeKey))

			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				seenAcceptEncodings = append(seenAcceptEncodings, r.Header.Get("Accept-Encoding"))
				mu.Unlock()

				mode := r.URL.Query().Get("mode")
				switch {
				case r.URL.Path == "/v1/messages" && mode == "gzip-429-split":
					w.Header().Set("Content-Type", "application/json")
					w.Header().Set("Content-Encoding", "gzip")
					w.Header().Set("Retry-After", "30")
					w.WriteHeader(http.StatusTooManyRequests)
					gw := gzip.NewWriter(w)
					flusher, _ := w.(http.Flusher)
					if _, err := io.WriteString(gw, `{"error":"denied `+claudeKey[:12]); err != nil {
						return
					}
					if err := gw.Flush(); err != nil {
						return
					}
					if flusher != nil {
						flusher.Flush()
					}
					if _, err := io.WriteString(gw, claudeKey[12:]+`"}`); err != nil {
						return
					}
					if err := gw.Close(); err != nil {
						t.Errorf("close gzip-429-split writer: %v", err)
					}
				case r.URL.Path == "/v1/messages" && mode == "unsupported-br":
					w.Header().Set("Content-Type", "application/json")
					w.Header().Set("Content-Encoding", "br")
					w.WriteHeader(http.StatusOK)
					if _, err := io.WriteString(w, "raw-br-payload-"+claudeKey); err != nil {
						return
					}
				case r.URL.Path == "/v1/messages" && mode == "multi-encoding":
					w.Header().Set("Content-Type", "application/json")
					w.Header().Add("Content-Encoding", "gzip")
					w.Header().Add("Content-Encoding", "br")
					w.WriteHeader(http.StatusOK)
					if _, err := w.Write(multiEncodingGzip); err != nil {
						return
					}
				case r.URL.Path == "/v1/messages" && mode == "invalid-gzip-header":
					w.Header().Set("Content-Type", "application/json")
					w.Header().Set("Content-Encoding", "gzip")
					w.WriteHeader(http.StatusOK)
					if _, err := io.WriteString(w, "plain-not-gzip-"+claudeKey); err != nil {
						return
					}
				case r.URL.Path == "/v1/messages" && mode == "truncated-gzip":
					w.Header().Set("Content-Type", "application/json")
					w.Header().Set("Content-Encoding", "gzip")
					w.WriteHeader(http.StatusOK)
					if _, err := w.Write(truncatedGzip); err != nil {
						return
					}
				case r.URL.Path == "/v1/responses":
					w.Header().Set("Content-Type", "text/event-stream")
					w.Header().Set("Content-Encoding", "gzip")
					w.WriteHeader(http.StatusOK)
					gw := gzip.NewWriter(w)
					flusher, _ := w.(http.Flusher)
					if _, err := io.WriteString(gw, "data: {\"seq\":1}\n\n"); err != nil {
						return
					}
					if err := gw.Flush(); err != nil {
						return
					}
					if flusher != nil {
						flusher.Flush()
					}
					select {
					case <-releaseGzipSSE:
					case <-r.Context().Done():
						return
					}
					if _, err := io.WriteString(gw, "data: "+codexKey[:11]); err != nil {
						return
					}
					if err := gw.Flush(); err != nil {
						return
					}
					if flusher != nil {
						flusher.Flush()
					}
					if _, err := io.WriteString(gw, codexKey[11:]+"\n\n"); err != nil {
						return
					}
					if err := gw.Close(); err != nil {
						t.Errorf("close gzip SSE writer: %v", err)
					}
					if flusher != nil {
						flusher.Flush()
					}
				case strings.HasPrefix(r.URL.Path, "/v1beta/models/gemini-3-flash:generateContent"):
					w.Header().Set("Content-Type", "application/json")
					w.Header().Set("Content-Encoding", "gzip")
					w.WriteHeader(http.StatusOK)
					gw := gzip.NewWriter(w)
					flusher, _ := w.(http.Flusher)
					if _, err := io.WriteString(gw, `{"error":"`+agyKey[:10]); err != nil {
						return
					}
					if err := gw.Flush(); err != nil {
						return
					}
					if flusher != nil {
						flusher.Flush()
					}
					if _, err := io.WriteString(gw, agyKey[10:]+`"}`); err != nil {
						return
					}
					if err := gw.Close(); err != nil {
						t.Errorf("close agy gzip writer: %v", err)
					}
				}
			}))
			t.Cleanup(upstream.Close)

			var logs lockedLogBuffer
			bridge := New(Options{
				HomeDir: t.TempDir(),
				Logger:  slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})),
			})
			cleanupBridge(t, bridge)

			claudeBind, err := bridge.BindRoute(t.Context(), FamilyClaude, Upstream{
				RouteID:   "r-claude-enc",
				BaseURL:   upstream.URL,
				ClientKey: claudeKey,
			})
			if err != nil {
				t.Fatal(err)
			}
			defer claudeBind.Release()

			codexBind, err := bridge.BindRoute(t.Context(), FamilyCodex, Upstream{
				RouteID:   "r-codex-enc",
				BaseURL:   upstream.URL,
				ClientKey: codexKey,
			})
			if err != nil {
				t.Fatal(err)
			}
			defer codexBind.Release()

			agyBind, err := bridge.BindRoute(t.Context(), FamilyAgy, Upstream{
				RouteID:   "r-agy-enc",
				BaseURL:   upstream.URL,
				ClientKey: agyKey,
				Models:    []string{"gemini-3-flash"},
			})
			if err != nil {
				t.Fatal(err)
			}
			defer agyBind.Release()

			client := &http.Client{
				Timeout:   5 * time.Second,
				Transport: &http.Transport{DisableCompression: true},
			}

			// 1. Claude 429 gzip response with client key split across two chunks preserves 429 + Retry-After.
			req429, err := http.NewRequestWithContext(
				t.Context(),
				http.MethodPost,
				claudeBind.URL+"/v1/messages?mode=gzip-429-split",
				strings.NewReader(`{}`),
			)
			if err != nil {
				t.Fatal(err)
			}
			req429.Header.Set("X-Api-Key", claudeBind.Token)
			req429.Header.Set("Accept-Encoding", "gzip")
			resp429, err := client.Do(req429)
			if err != nil {
				t.Fatal(err)
			}
			body429, err := io.ReadAll(resp429.Body)
			if closeErr := resp429.Body.Close(); closeErr != nil {
				t.Fatalf("close resp429 body: %v", closeErr)
			}
			if err != nil {
				t.Fatal(err)
			}
			if resp429.StatusCode != http.StatusTooManyRequests ||
				resp429.Header.Get("Retry-After") != "30" ||
				resp429.Header.Get("Content-Encoding") != "" ||
				resp429.Header.Get("Content-Length") != "" ||
				string(body429) != `{"error":"denied [redacted]"}` {
				t.Fatalf("gzip 429 mismatch: status=%d retry=%q ce=%q cl=%q body=%q",
					resp429.StatusCode, resp429.Header.Get("Retry-After"),
					resp429.Header.Get("Content-Encoding"), resp429.Header.Get("Content-Length"), string(body429))
			}

			// 2. Unsupported single encoding, multiple encodings, and invalid gzip header return 502 with 0 leaked bytes.
			for _, mode := range []string{"unsupported-br", "multi-encoding", "invalid-gzip-header"} {
				req, reqErr := http.NewRequestWithContext(
					t.Context(),
					http.MethodPost,
					claudeBind.URL+"/v1/messages?mode="+mode,
					strings.NewReader(`{}`),
				)
				if reqErr != nil {
					t.Fatal(reqErr)
				}
				req.Header.Set("X-Api-Key", claudeBind.Token)
				req.Header.Set("Accept-Encoding", "br, gzip")
				resp, doErr := client.Do(req)
				if doErr != nil {
					t.Fatalf("%s: error = %v", mode, doErr)
				}
				body, readErr := io.ReadAll(resp.Body)
				if closeErr := resp.Body.Close(); closeErr != nil {
					t.Fatalf("%s: close body = %v", mode, closeErr)
				}
				if readErr != nil {
					t.Fatalf("%s: read body = %v", mode, readErr)
				}
				if resp.StatusCode != http.StatusBadGateway ||
					strings.Contains(string(body), claudeKey) ||
					strings.Contains(string(body), "raw-br-payload") ||
					strings.Contains(string(body), "plain-not-gzip") {
					t.Fatalf(
						"%s: status=%d body=%q, want 502 without upstream bytes",
						mode,
						resp.StatusCode,
						string(body),
					)
				}
			}

			// 3. Truncated gzip mid-stream breaks the response, so the agent cannot accept a part as the full answer.
			// It never sends raw bytes or the secret, and it writes a debug log without content.
			truncReq, err := http.NewRequestWithContext(
				t.Context(),
				http.MethodPost,
				claudeBind.URL+"/v1/messages?mode=truncated-gzip",
				strings.NewReader(`{}`),
			)
			if err != nil {
				t.Fatal(err)
			}
			truncReq.Header.Set("X-Api-Key", claudeBind.Token)
			truncResp, err := client.Do(truncReq)
			if err != nil {
				t.Fatal(err)
			}
			truncBody, err := io.ReadAll(truncResp.Body)
			if closeErr := truncResp.Body.Close(); closeErr != nil {
				t.Fatalf("close truncResp body: %v", closeErr)
			}
			if err == nil {
				t.Fatalf("truncated gzip ended cleanly with body=%q, want a read error", string(truncBody))
			}
			if truncResp.StatusCode != http.StatusOK ||
				string(truncBody) != "safe-prefix-" ||
				bytes.Contains(truncBody, truncatedGzip) ||
				strings.Contains(string(truncBody), claudeKey) {
				t.Fatalf("truncated gzip mismatch: status=%d body=%q", truncResp.StatusCode, string(truncBody))
			}

			// 4. Gzipped SSE streams event 1 before event 2 is released and redacts key split across chunks.
			sseReq, err := http.NewRequestWithContext(
				t.Context(),
				http.MethodPost,
				codexBind.URL+"/v1/responses",
				strings.NewReader(`{"stream":true}`),
			)
			if err != nil {
				t.Fatal(err)
			}
			sseReq.Header.Set("Authorization", "Bearer "+codexBind.Token)
			sseReq.Header.Set("Accept-Encoding", "gzip")
			sseResp, err := client.Do(sseReq)
			if err != nil {
				t.Fatal(err)
			}
			sseReader := bufio.NewReader(sseResp.Body)
			line1, err := sseReader.ReadString('\n')
			if err != nil || !strings.Contains(line1, `"seq":1`) {
				t.Fatalf("gzip SSE chunk 1 = (%q, %v), want seq 1 before EOF", line1, err)
			}
			close(releaseGzipSSE)
			sseRem, err := io.ReadAll(sseReader)
			if closeErr := sseResp.Body.Close(); closeErr != nil {
				t.Fatalf("close sseResp body: %v", closeErr)
			}
			if err != nil {
				t.Fatal(err)
			}
			if sseResp.Header.Get("Content-Encoding") != "" ||
				!strings.Contains(string(sseRem), "data: [redacted]") ||
				strings.Contains(string(sseRem), codexKey) {
				t.Fatalf("gzip SSE remainder mismatch: ce=%q rem=%q",
					sseResp.Header.Get("Content-Encoding"), string(sseRem))
			}

			// 5. Agy (Gemini) path decodes gzip with cross-chunk redaction and rejects unsupported encodings.
			agyGzipReq, err := http.NewRequestWithContext(
				t.Context(),
				http.MethodPost,
				agyBind.URL+"/v1beta/models/gemini-3-flash:generateContent",
				strings.NewReader(`{"contents":[]}`),
			)
			if err != nil {
				t.Fatal(err)
			}
			agyGzipReq.Header.Set("X-Goog-Api-Key", agyBind.Token)
			agyGzipReq.Header.Set("Accept-Encoding", "gzip, br")
			agyGzipResp, err := client.Do(agyGzipReq)
			if err != nil {
				t.Fatal(err)
			}
			agyGzipBody, err := io.ReadAll(agyGzipResp.Body)
			if closeErr := agyGzipResp.Body.Close(); closeErr != nil {
				t.Fatalf("close agyGzipResp body: %v", closeErr)
			}
			if err != nil {
				t.Fatal(err)
			}
			if agyGzipResp.StatusCode != http.StatusOK ||
				agyGzipResp.Header.Get("Content-Encoding") != "" ||
				agyGzipResp.Header.Get("Content-Length") != "" ||
				string(agyGzipBody) != `{"error":"[redacted]"}` {
				t.Fatalf("agy gzip mismatch: status=%d ce=%q cl=%q body=%q",
					agyGzipResp.StatusCode, agyGzipResp.Header.Get("Content-Encoding"),
					agyGzipResp.Header.Get("Content-Length"), string(agyGzipBody))
			}

			// Forward unsupported encoding check on agy path via dedicated upstream.
			agyBrUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				seenAcceptEncodings = append(seenAcceptEncodings, r.Header.Get("Accept-Encoding"))
				mu.Unlock()
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("Content-Encoding", "br")
				w.WriteHeader(http.StatusOK)
				if _, err := io.WriteString(w, "agy-br-"+agyKey); err != nil {
					return
				}
			}))
			t.Cleanup(agyBrUpstream.Close)
			agyBrBind, err := bridge.BindRoute(t.Context(), FamilyAgy, Upstream{
				RouteID:   "r-agy-br",
				BaseURL:   agyBrUpstream.URL,
				ClientKey: agyKey,
				Models:    []string{"gemini-3-flash"},
			})
			if err != nil {
				t.Fatal(err)
			}
			defer agyBrBind.Release()

			agyBrReq, err := http.NewRequestWithContext(
				t.Context(),
				http.MethodPost,
				agyBrBind.URL+"/v1beta/models/gemini-3-flash:generateContent",
				strings.NewReader(`{"contents":[]}`),
			)
			if err != nil {
				t.Fatal(err)
			}
			agyBrReq.Header.Set("X-Goog-Api-Key", agyBrBind.Token)
			agyBrReq.Header.Set("Accept-Encoding", "br")
			agyBrResp, err := client.Do(agyBrReq)
			if err != nil {
				t.Fatal(err)
			}
			agyBrBody, err := io.ReadAll(agyBrResp.Body)
			if closeErr := agyBrResp.Body.Close(); closeErr != nil {
				t.Fatalf("close agyBrResp body: %v", closeErr)
			}
			if err != nil {
				t.Fatal(err)
			}
			if agyBrResp.StatusCode != http.StatusBadGateway ||
				strings.Contains(string(agyBrBody), agyKey) ||
				strings.Contains(string(agyBrBody), "agy-br-") {
				t.Fatalf(
					"agy unsupported encoding mismatch: status=%d body=%q",
					agyBrResp.StatusCode,
					string(agyBrBody),
				)
			}

			// Every upstream request across Claude, Codex, and Agy must carry Accept-Encoding: identity.
			mu.Lock()
			gotAccepts := slices.Clone(seenAcceptEncodings)
			mu.Unlock()
			if len(gotAccepts) != 8 {
				t.Fatalf("seen Accept-Encoding count = %d (%v), want 8", len(gotAccepts), gotAccepts)
			}
			for i, ae := range gotAccepts {
				if ae != "identity" {
					t.Fatalf("upstream request %d Accept-Encoding = %q, want %q", i, ae, "identity")
				}
			}

			// Debug logs must record invalid/truncated gzip without leaking any key or payload content.
			logText := logs.String()
			if !strings.Contains(logText, "invalid gzip upstream response") ||
				!strings.Contains(logText, "upstream response is incomplete") {
				t.Fatalf("expected debug logs for invalid and truncated gzip, got: %s", logText)
			}
			for _, secret := range []string{claudeKey, codexKey, agyKey, "safe-prefix-", "plain-not-gzip"} {
				if strings.Contains(logText, secret) {
					t.Fatalf("debug log leaked sensitive content %q: %s", secret, logText)
				}
			}
		},
	)

	t.Run(
		"Should keep listener alive after start context ends and cancel active upstream requests on revocation",
		func(t *testing.T) {
			t.Parallel()
			upstreamStarted := make(chan struct{})
			upstreamCanceled := make(chan struct{})

			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/v1/models" {
					w.WriteHeader(http.StatusOK)
					return
				}
				// The server sees a closed connection only after the handler reads the complete request body.
				if _, err := io.Copy(io.Discard, r.Body); err != nil {
					t.Errorf("read upstream request body: %v", err)
				}
				close(upstreamStarted)
				<-r.Context().Done()
				close(upstreamCanceled)
			}))
			t.Cleanup(upstream.Close)

			bridge := New(Options{HomeDir: t.TempDir()})
			cleanupBridge(t, bridge)

			// Start listener with a short-lived process-start context, then cancel it immediately.
			startCtx, cancelStart := context.WithCancel(t.Context())
			binding, err := bridge.BindRoute(startCtx, FamilyCodex, Upstream{
				RouteID:   "route-lifetime",
				BaseURL:   upstream.URL,
				ClientKey: "sk-lifetime-key",
			})
			if err != nil {
				t.Fatalf("BindRoute() error = %v", err)
			}
			defer binding.Release()
			cancelStart()

			client := &http.Client{Timeout: 5 * time.Second}
			pingReq, err := http.NewRequestWithContext(
				t.Context(),
				http.MethodGet,
				binding.URL+"/v1/models",
				http.NoBody,
			)
			if err != nil {
				t.Fatal(err)
			}
			pingReq.Header.Set("Authorization", "Bearer "+binding.Token)
			pingResp, err := client.Do(pingReq)
			if err != nil {
				t.Fatalf("listener died after start context canceled: %v", err)
			}
			if closeErr := pingResp.Body.Close(); closeErr != nil {
				t.Fatalf("close pingResp body: %v", closeErr)
			}
			if pingResp.StatusCode != http.StatusOK {
				t.Fatalf("post-cancel ping status = %d, want 200", pingResp.StatusCode)
			}

			// Start an in-flight request, then revoke the token; the upstream request must cancel promptly.
			done := make(chan int, 1)
			go func() {
				req, reqErr := http.NewRequestWithContext(
					t.Context(),
					http.MethodPost,
					binding.URL+"/v1/responses",
					strings.NewReader(`{}`),
				)
				if reqErr != nil {
					done <- -1
					return
				}
				req.Header.Set("Authorization", "Bearer "+binding.Token)
				resp, doErr := client.Do(req)
				if doErr != nil {
					done <- 0
					return
				}
				_ = resp.Body.Close()
				done <- resp.StatusCode
			}()

			select {
			case <-upstreamStarted:
			case <-time.After(3 * time.Second):
				t.Fatal("timed out waiting for upstream request to start")
			}

			binding.Release()

			select {
			case <-upstreamCanceled:
			case <-time.After(3 * time.Second):
				t.Fatal("active upstream request was not canceled upon token revocation")
			}
			select {
			case code := <-done:
				if code != http.StatusUnauthorized && code != 0 {
					t.Fatalf("revoked in-flight request returned unexpected status %d", code)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("in-flight client call did not unwind after token revocation")
			}
		},
	)
}

// Invariant: transport header timeouts bound hung upstreams without terminating long streams,
// expired Close force-closes active handlers, caller contexts propagate through launch/bind I/O,
// and uppercase thinking suffixes resolve back to their original variant IDs.
// Owner: internal/providerproxy/agybridge.
func TestBridgeReviewFindingsHardening(t *testing.T) {
	t.Parallel()

	t.Run("Should redact the client key in plain text and JSON escapes across reads", func(t *testing.T) {
		t.Parallel()
		const key = `fictional-<client>&"key"/é😀one`
		encoded, err := json.Marshal(key)
		if err != nil {
			t.Fatal(err)
		}
		escaped := strings.TrimSuffix(strings.TrimPrefix(string(encoded), `"`), `"`)
		var unicodeEscaped strings.Builder
		for _, unit := range utf16.Encode([]rune(key)) {
			fmt.Fprintf(&unicodeEscaped, `\u%04X`, unit)
		}
		cases := []struct {
			name string
			body string
			want string
		}{
			{name: "plain text", body: "denied " + key + " end", want: "denied [redacted] end"},
			{name: "plain text after a backslash", body: `denied \` + key, want: `denied \[redacted]`},
			{name: "JSON escapes", body: `{"error":"` + escaped + `"}`, want: `{"error":"[redacted]"}`},
			{
				name: "JSON escape of a slash",
				body: `{"error":"` + strings.ReplaceAll(escaped, "/", `\/`) + `"}`,
				want: `{"error":"[redacted]"}`,
			},
			{
				name: "JSON escape of each character in an event",
				body: "data: {\"error\":\"" + unicodeEscaped.String() + "\"}\n\n",
				want: "data: {\"error\":\"[redacted]\"}\n\n",
			},
			{name: "escaped backslash", body: `{"path":"C:\\u0026\\"}`, want: `{"path":"C:\\u0026\\"}`},
			{name: "start of the key at the end", body: escaped[:14], want: escaped[:14]},
		}
		for _, tc := range cases {
			readers := map[string]io.Reader{
				"one read":       strings.NewReader(tc.body),
				"one byte reads": iotest.OneByteReader(strings.NewReader(tc.body)),
			}
			for mode, reader := range readers {
				recorder := httptest.NewRecorder()
				if err := streamRedactedResponseBody(recorder, reader, key); err != nil {
					t.Fatalf("%s, %s: streamRedactedResponseBody() error = %v", tc.name, mode, err)
				}
				if got := recorder.Body.String(); got != tc.want {
					t.Errorf("%s, %s: body = %q, want %q", tc.name, mode, got, tc.want)
				}
			}
		}
	})

	t.Run("Should bound upstream response header waits without imposing a total stream deadline", func(t *testing.T) {
		t.Parallel()
		if defaultResponseHeaderTimeout <= 10*time.Minute {
			t.Fatalf(
				"defaultResponseHeaderTimeout = %v, want > 10m to exceed client non-streaming limits",
				defaultResponseHeaderTimeout,
			)
		}
		releaseHung := make(chan struct{})

		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/v1/messages" {
				// The server sees a closed connection only after the handler reads the complete request body.
				if _, err := io.Copy(io.Discard, r.Body); err != nil {
					t.Errorf("read upstream request body: %v", err)
				}
				// Never send response headers until request cancels.
				select {
				case <-r.Context().Done():
				case <-releaseHung:
				}
				return
			}
			// Send headers immediately, then stream chunk 2 well past ResponseHeaderTimeout.
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			flusher, _ := w.(http.Flusher)
			if _, err := io.WriteString(w, "data: 1\n\n"); err != nil {
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
			time.Sleep(150 * time.Millisecond)
			if _, err := io.WriteString(w, "data: 2\n\n"); err != nil {
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
		}))
		t.Cleanup(upstream.Close)
		// Cleanups run in reverse order: release the handler before Close waits for it.
		t.Cleanup(func() { close(releaseHung) })

		bridge := New(Options{
			HomeDir:               t.TempDir(),
			ResponseHeaderTimeout: 60 * time.Millisecond,
		})
		cleanupBridge(t, bridge)

		claudeBind, err := bridge.BindRoute(t.Context(), FamilyClaude, Upstream{
			RouteID:   "route-timeout",
			BaseURL:   upstream.URL,
			ClientKey: "sk-timeout-key",
		})
		if err != nil {
			t.Fatal(err)
		}
		defer claudeBind.Release()

		codexBind, err := bridge.BindRoute(t.Context(), FamilyCodex, Upstream{
			RouteID:   "route-stream-long",
			BaseURL:   upstream.URL,
			ClientKey: "sk-stream-key",
		})
		if err != nil {
			t.Fatal(err)
		}
		defer codexBind.Release()

		client := &http.Client{Timeout: 5 * time.Second}
		hungReq, err := http.NewRequestWithContext(
			t.Context(),
			http.MethodPost,
			claudeBind.URL+"/v1/messages",
			strings.NewReader(`{}`),
		)
		if err != nil {
			t.Fatal(err)
		}
		hungReq.Header.Set("X-Api-Key", claudeBind.Token)
		hungResp, err := client.Do(hungReq)
		if err != nil {
			t.Fatalf("hung header request error = %v", err)
		}
		if closeErr := hungResp.Body.Close(); closeErr != nil {
			t.Fatalf("close hungResp body: %v", closeErr)
		}
		if hungResp.StatusCode != http.StatusBadGateway {
			t.Fatalf("hung upstream header status = %d, want 502", hungResp.StatusCode)
		}

		streamReq, err := http.NewRequestWithContext(
			t.Context(),
			http.MethodPost,
			codexBind.URL+"/v1/responses",
			strings.NewReader(`{}`),
		)
		if err != nil {
			t.Fatal(err)
		}
		streamReq.Header.Set("Authorization", "Bearer "+codexBind.Token)
		streamResp, err := client.Do(streamReq)
		if err != nil {
			t.Fatalf("long stream error = %v", err)
		}
		body, err := io.ReadAll(streamResp.Body)
		if closeErr := streamResp.Body.Close(); closeErr != nil {
			t.Fatalf("close streamResp body: %v", closeErr)
		}
		if err != nil {
			t.Fatalf("read long stream body: %v", err)
		}
		if streamResp.StatusCode != http.StatusOK || !strings.Contains(string(body), "data: 2") {
			t.Fatalf("long stream status=%d body=%q, want 200 with chunk 2", streamResp.StatusCode, string(body))
		}
	})

	t.Run(
		"Should force-close active connections and cancel forwarding when graceful Close expires",
		func(t *testing.T) {
			t.Parallel()
			upstreamStarted := make(chan struct{})
			upstreamCanceled := make(chan struct{})

			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				w.WriteHeader(http.StatusOK)
				if flusher, ok := w.(http.Flusher); ok {
					if _, err := io.WriteString(w, "data: open\n\n"); err == nil {
						flusher.Flush()
					}
				}
				close(upstreamStarted)
				<-r.Context().Done()
				close(upstreamCanceled)
			}))
			t.Cleanup(upstream.Close)

			bridge := New(Options{HomeDir: t.TempDir()})
			binding, err := bridge.BindRoute(t.Context(), FamilyCodex, Upstream{
				RouteID:   "route-close",
				BaseURL:   upstream.URL,
				ClientKey: "sk-close-key",
			})
			if err != nil {
				t.Fatal(err)
			}

			client := &http.Client{Timeout: 5 * time.Second}
			reqDone := make(chan struct{})
			go func() {
				defer close(reqDone)
				req, reqErr := http.NewRequestWithContext(
					t.Context(),
					http.MethodPost,
					binding.URL+"/v1/responses",
					strings.NewReader(`{}`),
				)
				if reqErr != nil {
					return
				}
				req.Header.Set("Authorization", "Bearer "+binding.Token)
				resp, doErr := client.Do(req)
				if doErr != nil {
					return
				}
				_, _ = io.ReadAll(resp.Body)
				_ = resp.Body.Close()
			}()

			select {
			case <-upstreamStarted:
			case <-time.After(3 * time.Second):
				t.Fatal("timed out waiting for streaming handler to start")
			}

			closeCtx, cancel := context.WithTimeout(t.Context(), 30*time.Millisecond)
			defer cancel()
			closeErr := bridge.Close(closeCtx)
			if !errors.Is(closeErr, context.DeadlineExceeded) {
				t.Fatalf("Close(expired) error = %v, want context.DeadlineExceeded", closeErr)
			}

			select {
			case <-upstreamCanceled:
			case <-time.After(3 * time.Second):
				t.Fatal("upstream forwarding survived expired Close")
			}
			select {
			case <-reqDone:
			case <-time.After(3 * time.Second):
				t.Fatal("client connection remained open after expired Close")
			}
		},
	)

	t.Run("Should propagate caller context cancellation across launch and bind boundaries", func(t *testing.T) {
		t.Parallel()
		canceledCtx, cancel := context.WithCancel(t.Context())
		cancel()

		bridge := New(Options{HomeDir: t.TempDir()})
		cleanupBridge(t, bridge)

		if _, err := bridge.EnsureStarted(canceledCtx); !errors.Is(err, context.Canceled) {
			t.Fatalf("EnsureStarted(canceled) error = %v, want context.Canceled", err)
		}
		if _, err := EnsureManagedGeminiDir(canceledCtx, t.TempDir()); !errors.Is(err, context.Canceled) {
			t.Fatalf("EnsureManagedGeminiDir(canceled) error = %v, want context.Canceled", err)
		}
		if _, err := bridge.BindRoute(canceledCtx, FamilyClaude, Upstream{
			RouteID:   "route-canceled",
			BaseURL:   "http://127.0.0.1:8317",
			ClientKey: "sk-key",
		}); !errors.Is(err, context.Canceled) {
			t.Fatalf("BindRoute(canceled) error = %v, want context.Canceled", err)
		}
		if _, err := bridge.PrepareLaunchForUpstream(canceledCtx, Upstream{
			RouteID:   "route-canceled",
			BaseURL:   "http://127.0.0.1:8317",
			ClientKey: "sk-key",
			Models:    []string{"gemini-3-flash"},
		}, []string{"acp"}, nil); !errors.Is(err, context.Canceled) {
			t.Fatalf("PrepareLaunchForUpstream(canceled) error = %v, want context.Canceled", err)
		}
		if bridge.Running() {
			t.Fatal("bridge started despite canceled context")
		}
	})

	t.Run("Should collapse and resolve uppercase thinking variants consistently", func(t *testing.T) {
		t.Parallel()
		available := []string{"gemini-3.1-pro-HIGH", "gemini-3.1-pro-LOW", "gemini-3-flash"}
		advertised := AdvertisedModels(available)
		wantAdvertised := []string{"gemini-3-flash", "gemini-3.1-pro"}
		if !slices.Equal(advertised, wantAdvertised) {
			t.Fatalf("AdvertisedModels() = %v, want %v", advertised, wantAdvertised)
		}
		for _, tc := range []struct {
			name      string
			requested string
			thinking  string
			want      string
			wantErr   bool
		}{
			{"Should resolve uppercase HIGH variant", "gemini-3.1-pro", "HIGH", "gemini-3.1-pro-HIGH", false},
			{"Should resolve lowercase thinking to uppercase LOW variant", "gemini-3.1-pro", "low", "gemini-3.1-pro-LOW", false},
			{
				"Should resolve default thinking order to uppercase HIGH variant",
				"gemini-3.1-pro", "", "gemini-3.1-pro-HIGH", false,
			},
			{
				"Should rewrite explicit uppercase variant to sibling level",
				"gemini-3.1-pro-HIGH", "LOW", "gemini-3.1-pro-LOW", false,
			},
			{"Should reject absent medium level for uppercase variants", "gemini-3.1-pro", "medium", "", true},
		} {
			t.Run(tc.name, func(t *testing.T) {
				got, err := ResolveModel(tc.requested, tc.thinking, available)
				if tc.wantErr {
					if !errors.Is(err, ErrModelNotFound) {
						t.Fatalf("ResolveModel(%q, %q) = (%q, %v), want ErrModelNotFound",
							tc.requested, tc.thinking, got, err)
					}
					return
				}
				if err != nil || got != tc.want {
					t.Fatalf("ResolveModel(%q, %q) = (%q, %v), want (%q, nil)",
						tc.requested, tc.thinking, got, err, tc.want)
				}
			})
		}
	})

	t.Run(
		"Should bound inbound body reads by deadline, concurrency, and token release without timing out response streams",
		func(t *testing.T) {
			t.Parallel()
			var upstreamHits atomic.Int32
			releaseChunk2 := make(chan struct{})
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				upstreamHits.Add(1)
				if _, err := io.Copy(io.Discard, r.Body); err != nil {
					t.Errorf("read upstream body: %v", err)
					return
				}
				if r.URL.Path == "/v1/messages" {
					w.Header().Set("Content-Type", "text/event-stream")
					w.WriteHeader(http.StatusOK)
					flusher, _ := w.(http.Flusher)
					if _, err := io.WriteString(w, "data: 1\n\n"); err != nil {
						return
					}
					if flusher != nil {
						flusher.Flush()
					}
					select {
					case <-releaseChunk2:
					case <-r.Context().Done():
						return
					}
					if _, err := io.WriteString(w, "data: 2\n\n"); err != nil {
						return
					}
					if flusher != nil {
						flusher.Flush()
					}
					return
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusOK)
				if _, err := io.WriteString(w, `{"ok":true}`); err != nil {
					return
				}
			}))
			t.Cleanup(upstream.Close)
			t.Cleanup(func() {
				select {
				case <-releaseChunk2:
				default:
					close(releaseChunk2)
				}
			})

			// 1. Concurrent body-read limit + immediate end on token release.
			concBridge := New(Options{
				HomeDir:                t.TempDir(),
				BodyReadTimeout:        10 * time.Second,
				MaxConcurrentBodyReads: 1,
			})
			req2Blocked := make(chan struct{})
			var markBlocked sync.Once
			concBridge.onBodyReadBlocked = func() { markBlocked.Do(func() { close(req2Blocked) }) }
			cleanupBridge(t, concBridge)

			bind1, err := concBridge.BindRoute(t.Context(), FamilyCodex, Upstream{
				RouteID:   "route-a11-1",
				BaseURL:   upstream.URL,
				ClientKey: "sk-a11-key-1",
			})
			if err != nil {
				t.Fatal(err)
			}
			defer bind1.Release()

			bind2, err := concBridge.BindRoute(t.Context(), FamilyCodex, Upstream{
				RouteID:   "route-a11-2",
				BaseURL:   upstream.URL,
				ClientKey: "sk-a11-key-2",
			})
			if err != nil {
				t.Fatal(err)
			}
			defer bind2.Release()

			client := &http.Client{Timeout: 5 * time.Second}
			pr1, pw1 := io.Pipe()
			t.Cleanup(func() {
				if closeErr := pw1.Close(); closeErr != nil {
					t.Errorf("close pipe writer 1: %v", closeErr)
				}
			})
			req1, err := http.NewRequestWithContext(t.Context(), http.MethodPost, bind1.URL+"/v1/responses", pr1)
			if err != nil {
				t.Fatal(err)
			}
			req1.Header.Set("Authorization", "Bearer "+bind1.Token)

			type reqResult struct {
				status int
				err    error
			}
			req1Done := make(chan reqResult, 1)
			go func() {
				resp, doErr := client.Do(req1)
				if doErr != nil {
					req1Done <- reqResult{err: doErr}
					return
				}
				status := resp.StatusCode
				if closeErr := resp.Body.Close(); closeErr != nil {
					req1Done <- reqResult{status: status, err: closeErr}
					return
				}
				req1Done <- reqResult{status: status}
			}()
			// Synchronous pipe write completes once the bridge enters io.ReadAll and holds the single slot.
			if _, err := pw1.Write([]byte("{")); err != nil {
				t.Fatalf("write partial body 1: %v", err)
			}

			// While req1 holds the single body-read slot, req2 blocks on the concurrency limit.
			req2, err := http.NewRequestWithContext(
				t.Context(),
				http.MethodPost,
				bind2.URL+"/v1/responses",
				strings.NewReader(`{"ok":true}`),
			)
			if err != nil {
				t.Fatal(err)
			}
			req2.Header.Set("Authorization", "Bearer "+bind2.Token)
			req2Done := make(chan reqResult, 1)
			go func() {
				resp, doErr := client.Do(req2)
				if doErr != nil {
					req2Done <- reqResult{err: doErr}
					return
				}
				status := resp.StatusCode
				if closeErr := resp.Body.Close(); closeErr != nil {
					req2Done <- reqResult{status: status, err: closeErr}
					return
				}
				req2Done <- reqResult{status: status}
			}()
			select {
			case <-req2Blocked:
			case <-time.After(2 * time.Second):
				t.Fatal("req2 did not block on concurrent body-read limit")
			}
			if upstreamHits.Load() != 0 {
				t.Fatalf("upstream hit while body read slot saturated: %d", upstreamHits.Load())
			}

			// Releasing bind1 ends req1's stalled body read immediately (well before 10s BodyReadTimeout),
			// releasing the slot so req2 succeeds.
			bind1.Release()
			select {
			case res := <-req1Done:
				if res.err == nil && res.status != http.StatusUnauthorized {
					t.Fatalf("revoked stalled body status = %d, want 401 or closed conn", res.status)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("stalled body read did not end promptly after token release")
			}
			select {
			case res := <-req2Done:
				if res.err != nil || res.status != http.StatusOK {
					t.Fatalf("queued req2 after slot release = (%d, %v), want (200, nil)", res.status, res.err)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("queued req2 did not proceed after slot release")
			}

			// 2. Response stream must NOT inherit BodyReadTimeout.
			streamBridge := New(Options{
				HomeDir:                t.TempDir(),
				BodyReadTimeout:        60 * time.Millisecond,
				MaxConcurrentBodyReads: 2,
			})
			cleanupBridge(t, streamBridge)
			streamBind, err := streamBridge.BindRoute(t.Context(), FamilyClaude, Upstream{
				RouteID:   "route-a11-stream",
				BaseURL:   upstream.URL,
				ClientKey: "sk-a11-stream",
			})
			if err != nil {
				t.Fatal(err)
			}
			defer streamBind.Release()
			stallBind, err := streamBridge.BindRoute(t.Context(), FamilyCodex, Upstream{
				RouteID:   "route-a11-stall",
				BaseURL:   upstream.URL,
				ClientKey: "sk-a11-stall",
			})
			if err != nil {
				t.Fatal(err)
			}
			defer stallBind.Release()

			streamReq, err := http.NewRequestWithContext(
				t.Context(),
				http.MethodPost,
				streamBind.URL+"/v1/messages",
				strings.NewReader(`{}`),
			)
			if err != nil {
				t.Fatal(err)
			}
			streamReq.Header.Set("X-Api-Key", streamBind.Token)
			streamResp, err := client.Do(streamReq)
			if err != nil {
				t.Fatalf("stream request error = %v", err)
			}
			defer func() {
				if closeErr := streamResp.Body.Close(); closeErr != nil {
					t.Errorf("close streamResp body: %v", closeErr)
				}
			}()
			if streamResp.StatusCode != http.StatusOK {
				t.Fatalf("stream status = %d, want 200", streamResp.StatusCode)
			}
			firstChunk := make([]byte, len("data: 1\n\n"))
			if _, err := io.ReadFull(streamResp.Body, firstChunk); err != nil {
				t.Fatalf("read first stream chunk: %v", err)
			}
			if string(firstChunk) != "data: 1\n\n" {
				t.Fatalf("first stream chunk = %q, want %q", string(firstChunk), "data: 1\n\n")
			}

			// Prove BodyReadTimeout elapses while the stream stays open by running a stalled upload to 408.
			prStall, pwStall := io.Pipe()
			t.Cleanup(func() {
				if closeErr := pwStall.Close(); closeErr != nil {
					t.Errorf("close stall pipe writer: %v", closeErr)
				}
			})
			stallReq, err := http.NewRequestWithContext(
				t.Context(),
				http.MethodPost,
				stallBind.URL+"/v1/responses",
				prStall,
			)
			if err != nil {
				t.Fatal(err)
			}
			stallReq.Header.Set("Authorization", "Bearer "+stallBind.Token)
			stallDone := make(chan reqResult, 1)
			go func() {
				resp, doErr := client.Do(stallReq)
				if doErr != nil {
					stallDone <- reqResult{err: doErr}
					return
				}
				status := resp.StatusCode
				if closeErr := resp.Body.Close(); closeErr != nil {
					stallDone <- reqResult{status: status, err: closeErr}
					return
				}
				stallDone <- reqResult{status: status}
			}()
			if _, err := pwStall.Write([]byte("{")); err != nil {
				t.Fatalf("write partial stall body: %v", err)
			}
			select {
			case res := <-stallDone:
				if res.err == nil && res.status != http.StatusRequestTimeout {
					t.Fatalf("stalled upload status = %d, want 408 or closed conn", res.status)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("stalled upload did not hit BodyReadTimeout")
			}

			// Now release chunk 2 and verify the response stream completes intact past BodyReadTimeout.
			close(releaseChunk2)
			rest, err := io.ReadAll(streamResp.Body)
			if err != nil {
				t.Fatalf("read second stream chunk: %v", err)
			}
			if string(rest) != "data: 2\n\n" {
				t.Fatalf("second stream chunk = %q, want %q", string(rest), "data: 2\n\n")
			}
		},
	)
}
