package github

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
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
	"unicode/utf8"

	"github.com/compozy/compozy/internal/heartbeat/source"

	extensioncontract "github.com/compozy/compozy/internal/extension/contract"
	compozysdk "github.com/compozy/compozy/sdk/go"
)

// Canonical suite: GitHub forge credential, HTTP, and pull-request behavior.
func TestCredentialResolverIT036(t *testing.T) {
	t.Parallel()

	t.Run("Should request only the public GitHub login without prompting", func(t *testing.T) {
		t.Parallel()
		if runtime.GOOS == "windows" {
			t.Skip("shell fixture requires a POSIX host")
		}
		path := filepath.Join(t.TempDir(), "gh")
		if err := os.WriteFile(path, []byte(`#!/bin/sh
[ "$*" = "auth token --hostname github.com" ] && [ "$GH_PROMPT_DISABLED" = 1 ] && echo public-login
`), 0o700); err != nil {
			t.Fatal(err)
		}
		resolver := newCredentialResolver()
		resolver.getenv = func(string) string { return "" }
		resolver.lookPath = func(string) (string, error) { return path, nil }
		got, err := resolver.resolve(t.Context())
		if err != nil || got.token != "public-login" {
			t.Fatalf("public login = %q, %v", got.token, err)
		}
	})

	t.Run("Should prefer the bound token without invoking gh", func(t *testing.T) {
		t.Parallel()
		ghCalls := 0
		resolver := credentialResolver{
			getenv: func(string) string { return " bound-token " },
			lookPath: func(string) (string, error) {
				t.Fatal("lookPath must not run when the binding is present")
				return "", nil
			},
			runGH: func(context.Context, string) ([]byte, error) {
				ghCalls++
				return nil, nil
			},
		}
		got, err := resolver.resolve(t.Context())
		if err != nil || got != (credential{token: "bound-token", source: "binding"}) || ghCalls != 0 {
			t.Fatalf("resolve() = %#v, %v, gh calls %d", got, err, ghCalls)
		}
	})

	t.Run("Should fall back to the native gh login", func(t *testing.T) {
		t.Parallel()
		resolver := credentialResolver{
			getenv:   func(string) string { return "" },
			lookPath: func(string) (string, error) { return "/usr/bin/gh", nil },
			runGH:    func(context.Context, string) ([]byte, error) { return []byte(" gh-token\n"), nil },
		}
		got, err := resolver.resolve(t.Context())
		if err != nil || got != (credential{token: "gh-token", source: "gh"}) {
			t.Fatalf("resolve() = %#v, %v", got, err)
		}
	})

	t.Run("Should report an absent credential when neither source is available", func(t *testing.T) {
		t.Parallel()
		resolver := credentialResolver{
			getenv:   func(string) string { return "" },
			lookPath: func(string) (string, error) { return "", exec.ErrNotFound },
			runGH:    func(context.Context, string) ([]byte, error) { return nil, errors.New("unexpected gh call") },
		}
		got, err := resolver.resolve(t.Context())
		if err != nil || got != (credential{}) {
			t.Fatalf("resolve() = %#v, %v", got, err)
		}
	})

	t.Run("Should preserve cancellation from native gh lookup", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		resolver := credentialResolver{
			getenv:   func(string) string { return "" },
			lookPath: func(string) (string, error) { return "/usr/bin/gh", nil },
			runGH: func(ctx context.Context, _ string) ([]byte, error) {
				return nil, ctx.Err()
			},
		}
		if _, err := resolver.resolve(ctx); !errors.Is(err, context.Canceled) {
			t.Fatalf("resolve(canceled) error = %v, want context.Canceled", err)
		}
	})

	t.Run("Should share a running gh lookup and never keep its result", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			release := make(chan string)
			var ghCalls atomic.Int32
			provider := &Provider{credentials: credentialResolver{
				getenv:   func(string) string { return "" },
				lookPath: func(string) (string, error) { return "/usr/bin/gh", nil },
				runGH: func(ctx context.Context, _ string) ([]byte, error) {
					ghCalls.Add(1)
					select {
					case <-ctx.Done():
						return nil, ctx.Err()
					case token := <-release:
						return []byte(token), nil
					}
				},
			}}
			defer provider.closeBatches()

			type result struct {
				value credential
				err   error
			}
			ask := func(ctx context.Context) <-chan result {
				answer := make(chan result, 1)
				go func() {
					value, err := provider.sharedCredential(ctx)
					answer <- result{value, err}
				}()
				synctest.Wait()
				return answer
			}
			// The caller that started the lookup leaves, and its siblings still get the token.
			firstCtx, cancelFirst := context.WithCancel(t.Context())
			first, second, third := ask(firstCtx), ask(t.Context()), ask(t.Context())
			cancelFirst()
			if got := <-first; !errors.Is(got.err, context.Canceled) {
				t.Fatalf("canceled caller = %#v, want context.Canceled", got)
			}
			release <- "token-1"
			for _, answer := range []<-chan result{second, third} {
				if got := <-answer; got.err != nil || got.value.token != "token-1" {
					t.Fatalf("shared lookup = %#v, want token-1", got)
				}
			}
			if calls := ghCalls.Load(); calls != 1 {
				t.Fatalf("gh calls = %d, want 1 for 3 concurrent requests", calls)
			}

			next := ask(t.Context())
			release <- "token-2"
			if got := <-next; got.err != nil || got.value.token != "token-2" || ghCalls.Load() != 2 {
				t.Fatalf("later lookup = %#v after %d gh calls, want token-2 from a new call", got, ghCalls.Load())
			}
		})
	})
}

func TestRunProviderForgeProtocolConformanceIT035(t *testing.T) {
	t.Parallel()

	runtime := newForgeRuntimeHarness(t)
	initialize := runtime.call(t, 1, "initialize", forgeInitializeParams())
	if initialize.Error != nil {
		t.Fatalf("initialize RPC error = %#v", initialize.Error)
	}
	var initializeResult struct {
		ImplementedMethods []string                         `json:"implemented_methods"`
		SourceKinds        []compozysdk.HeartbeatSourceKind `json:"heartbeat_source_kinds"`
	}
	if err := json.Unmarshal(initialize.Result, &initializeResult); err != nil {
		t.Fatalf("decode initialize result: %v; result=%s", err, initialize.Result)
	}
	for _, method := range []string{"forge/capabilities", "forge/status", "forge/pr_create", "heartbeat/source_poll"} {
		if !slices.Contains(initializeResult.ImplementedMethods, method) {
			t.Fatalf("implemented methods = %#v, want %q", initializeResult.ImplementedMethods, method)
		}
	}

	if len(initializeResult.SourceKinds) != 1 || initializeResult.SourceKinds[0].Kind != "issues" ||
		initializeResult.SourceKinds[0].Title != "New GitHub issues" {
		t.Fatalf("source descriptors = %+v", initializeResult.SourceKinds)
	}

	sourceResponse := runtime.call(t, 3, "heartbeat/source_poll", map[string]any{
		"kind": "issues", "params": map[string]string{"repo": "invalid"},
	})
	if sourceResponse.Error == nil || !strings.Contains(string(sourceResponse.Error.Data), "source_params_invalid") {
		t.Fatalf("source RPC response = %+v", sourceResponse)
	}

	for _, test := range []struct {
		name   string
		method string
		params any
	}{
		{
			name: "capabilities", method: "forge/capabilities",
			params: extensioncontract.ForgeCapabilitiesRequest{RemoteURLs: []string{"https://gitlab.com/acme/repo.git"}},
		},
		{
			name: "status", method: "forge/status",
			params: extensioncontract.ForgeStatusRequest{
				RemoteURLs: []string{"https://gitlab.com/acme/repo.git"}, Branch: "feature/exit",
			},
		},
		{
			name: "pull request create", method: "forge/pr_create",
			params: extensioncontract.ForgePRCreateRequest{
				RemoteURLs: []string{"https://gitlab.com/acme/repo.git"}, Head: "feature/exit", Base: "main",
				Title: "Exit feature worktree",
			},
		},
	} {
		t.Run("Should serve "+test.name+" through the public SDK", func(t *testing.T) {
			result := runtime.call(t, 2, test.method, test.params)
			if result.Error != nil {
				t.Fatalf("%s RPC error = %#v", test.method, result.Error)
			}
			var response struct {
				Cause string `json:"cause"`
			}
			if err := json.Unmarshal(result.Result, &response); err != nil {
				t.Fatalf("decode %s result: %v; result=%s", test.method, err, result.Result)
			}
			if response.Cause != extensioncontract.ForgeCauseUnsupportedRemote {
				t.Fatalf(
					"%s cause = %q, want %q",
					test.method,
					response.Cause,
					extensioncontract.ForgeCauseUnsupportedRemote,
				)
			}
		})
	}
}

type forgeRPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      int             `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *struct {
		Code    int             `json:"code"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	} `json:"error,omitempty"`
}

type forgeRuntimeHarness struct {
	extensionInput   *io.PipeReader
	daemonWriter     *io.PipeWriter
	daemonReaderPipe *io.PipeReader
	daemonReader     *bufio.Reader
	extensionOutput  *io.PipeWriter
	cancel           context.CancelFunc
	done             chan error
	stderr           *bytes.Buffer
}

func newForgeRuntimeHarness(t testing.TB) *forgeRuntimeHarness {
	t.Helper()
	extensionInput, daemonWriter := io.Pipe()
	daemonReaderPipe, extensionOutput := io.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	harness := &forgeRuntimeHarness{
		extensionInput:   extensionInput,
		daemonWriter:     daemonWriter,
		daemonReaderPipe: daemonReaderPipe,
		daemonReader:     bufio.NewReader(daemonReaderPipe),
		extensionOutput:  extensionOutput,
		cancel:           cancel,
		done:             make(chan error, 1),
		stderr:           &bytes.Buffer{},
	}
	go func() {
		harness.done <- RunProvider(ctx, extensionInput, extensionOutput, harness.stderr)
	}()
	t.Cleanup(func() {
		var cleanupErr error
		cleanupErr = errors.Join(cleanupErr, daemonWriter.Close())
		select {
		case runErr := <-harness.done:
			cleanupErr = errors.Join(cleanupErr, runErr)
		case <-time.After(2 * time.Second):
			cancel()
			select {
			case runErr := <-harness.done:
				cleanupErr = errors.Join(cleanupErr, runErr)
			case <-time.After(2 * time.Second):
				cleanupErr = errors.Join(cleanupErr, errors.New("github forge runtime did not stop"))
			}
		}
		cancel()
		cleanupErr = errors.Join(
			cleanupErr,
			extensionInput.Close(),
			extensionOutput.Close(),
			daemonReaderPipe.Close(),
		)
		if cleanupErr != nil {
			t.Errorf("close forge runtime: %v; stderr=%s", cleanupErr, harness.stderr.String())
		}
	})
	return harness
}

func (h *forgeRuntimeHarness) call(t testing.TB, id int, method string, params any) forgeRPCResponse {
	t.Helper()
	request, err := json.Marshal(struct {
		JSONRPC string `json:"jsonrpc"`
		ID      int    `json:"id"`
		Method  string `json:"method"`
		Params  any    `json:"params"`
	}{JSONRPC: "2.0", ID: id, Method: method, Params: params})
	if err != nil {
		t.Fatalf("marshal %s request: %v", method, err)
	}
	if _, err := h.daemonWriter.Write(append(request, '\n')); err != nil {
		t.Fatalf("write %s request: %v", method, err)
	}
	line, err := h.daemonReader.ReadBytes('\n')
	if err != nil {
		t.Fatalf("read %s response: %v; stderr=%s", method, err, h.stderr.String())
	}
	var response forgeRPCResponse
	if err := json.Unmarshal(bytes.TrimSpace(line), &response); err != nil {
		t.Fatalf("decode %s RPC response: %v; response=%s stderr=%s", method, err, line, h.stderr.String())
	}
	if response.ID != id {
		t.Fatalf("%s response id = %d, want %d", method, response.ID, id)
	}
	return response
}

func forgeInitializeParams() map[string]any {
	return map[string]any{
		"protocol_version":            "1",
		"supported_protocol_versions": []string{"1"},
		"compozy_version":             "test",
		"session_nonce":               "nonce",
		"extension": map[string]any{
			"name": Name, "version": "0.1.0", "source_tier": "bundled",
		},
		"capabilities": map[string]any{
			"provides":                []string{"forge.provider", "heartbeat.source"},
			"granted_permissions":     []string{},
			"granted_resource_kinds":  []string{},
			"granted_resource_scopes": []string{},
		},
		"methods": map[string]any{
			"daemon_requests": []string{"health_check", "shutdown"},
			"extension_services": []string{
				"forge/capabilities",
				"forge/status",
				"forge/pr_create",
				"heartbeat/source_poll",
			},
		},
		"runtime": map[string]any{
			"health_check_interval_ms": 30000,
			"health_check_timeout_ms":  5000,
			"shutdown_timeout_ms":      10000,
			"default_hook_timeout_ms":  5000,
		},
	}
}

func TestProvider(t *testing.T) {
	t.Parallel()
	t.Run(
		"Should resolve a repository rename and use a configured fork parent for reads and writes",
		func(t *testing.T) {
			t.Parallel()
			remotes := []string{"https://github.com/old/repo.git", "git@github.com:acme/project.git"}
			var posts atomic.Int32
			provider, closeServer := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/repos/old/repo":
					http.Redirect(w, r, "/repositories/17", http.StatusMovedPermanently)
				case "/repositories/17":
					writeJSON(t, w, http.StatusOK, repositoryPayload{
						FullName: "alice/repo", DefaultBranch: "work", Fork: true,
						Parent: &repositoryPayload{FullName: "acme/project", DefaultBranch: "trunk"},
					})
				case "/repos/acme/project/pulls":
					if r.Method == http.MethodGet {
						if r.URL.Query().Get("head") != "alice:feature/exit" {
							t.Errorf("head = %v", r.URL.Query())
						}
						writeJSON(t, w, http.StatusOK, []pullPayload{})
						return
					}
					posts.Add(1)
					var body struct{ Head, Base string }
					if err := json.NewDecoder(r.Body).
						Decode(&body); err != nil || body.Head != "alice:feature/exit" ||
						body.Base != "trunk" {
						t.Errorf("create = %#v, %v", body, err)
					}
					writeJSON(
						t,
						w,
						http.StatusCreated,
						pullPayload{Number: 8, HTMLURL: "https://github.com/acme/project/pull/8"},
					)
				default:
					t.Errorf("unexpected request %s %s", r.Method, r.URL)
				}
			})
			defer closeServer()
			provider.api.client.CheckRedirect = followRepositoryRedirect
			caps, err := provider.Capabilities(
				t.Context(),
				extensioncontract.ForgeCapabilitiesRequest{RemoteURLs: remotes},
			)
			if err != nil || caps.BaseRepository != "acme/project" || caps.HeadOwner != "alice" ||
				caps.DefaultBranch != "trunk" ||
				caps.CompareURLTemplate != "https://github.com/acme/project/compare/{base}...alice:{head}" {
				t.Fatalf("capabilities = %+v, %v", caps, err)
			}
			if _, err := provider.Status(
				t.Context(),
				extensioncontract.ForgeStatusRequest{RemoteURLs: remotes, Branch: "feature/exit", Base: "trunk"},
			); err != nil {
				t.Fatal(err)
			}
			req := createRequest()
			req.Base, req.RemoteURLs = "trunk", remotes
			if result, err := provider.CreatePR(
				t.Context(),
				req,
			); err != nil || result.Number != 8 ||
				posts.Load() != 1 {
				t.Fatalf("created = %+v, %v", result, err)
			}
			req.RemoteURLs = remotes[:1]
			caps, err = provider.Capabilities(
				t.Context(),
				extensioncontract.ForgeCapabilitiesRequest{RemoteURLs: req.RemoteURLs},
			)
			if err != nil || caps.BaseRepository != "alice/repo" || caps.HeadOwner != "" {
				t.Fatalf("fork without parent remote = %+v, %v", caps, err)
			}
		},
	)
	for _, tc := range []struct {
		name     string
		options  []providerOption
		lifetime time.Duration
	}{
		{"keep the fork target for eleven minutes by default", nil, 11 * time.Minute},
		{"preserve the capability cache margin for a short lifetime", []providerOption{withTargetCacheLifetime(time.Minute)}, 11 * time.Minute},
		{"honor a longer target lifetime", []providerOption{withTargetCacheLifetime(20 * time.Minute)}, 20 * time.Minute},
	} {
		t.Run("Should "+tc.name, func(t *testing.T) {
			t.Parallel()
			provider := newProvider(tc.options...)
			now := time.Now()
			provider.now = func() time.Time { return now }
			remotes := []string{"https://github.com/alice/repo", "https://github.com/acme/project"}
			origin, ok := selectRepository(remotes)
			if !ok {
				t.Fatal("missing fork origin")
			}
			provider.rememberTarget(remotes, origin, &repositoryPayload{
				FullName: "alice/repo", Fork: true, Parent: &repositoryPayload{FullName: "acme/project"},
			})
			now = now.Add(tc.lifetime - time.Nanosecond)
			if got, ok := provider.pullTarget(
				remotes,
			); !ok || got.base.url != remotes[1] ||
				got.head("topic") != "alice:topic" {
				t.Fatalf("target before expiry = %+v, found = %t", got, ok)
			}
			now = now.Add(time.Nanosecond)
			if got, ok := provider.pullTarget(remotes); !ok || got.base != origin || got.head("topic") != "topic" {
				t.Fatalf("target at expiry = %+v, found = %t", got, ok)
			}
		})
	}
	for _, state := range []string{"empty", "expired", "conflicting"} {
		t.Run("Should use the selected parent when the target cache is "+state, func(t *testing.T) {
			t.Parallel()
			var writes atomic.Int32
			pull := pullPayload{
				Number: 7, State: "open", HTMLURL: "https://github.com/acme/repo/pull/7",
				Head: pullRef{Ref: "topic", SHA: "abc"}, Base: pullRef{Ref: "main"}, Draft: new(false),
			}
			provider, closeServer := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/repos/acme/repo/pulls" {
					t.Errorf("unexpected repository: %s", r.URL.Path)
					w.WriteHeader(http.StatusNotFound)
					return
				}
				if r.Method == http.MethodGet {
					if head := r.URL.Query().Get("head"); head != "alice:topic" {
						t.Errorf("lookup head = %q", head)
					}
					if writes.Load() == 0 {
						writeJSON(t, w, http.StatusOK, []pullPayload{})
					} else {
						writeJSON(t, w, http.StatusOK, []pullPayload{pull})
					}
					return
				}
				var body struct{ Head, Base string }
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil ||
					r.Method != http.MethodPost || body.Head != "alice:topic" || body.Base != "main" {
					t.Errorf("creation = %s %+v, %v", r.Method, body, err)
				}
				writes.Add(1)
				writeJSON(t, w, http.StatusCreated, pull)
			})
			defer closeServer()
			parent := []string{"https://github.com/acme/repo"}
			if state != "empty" {
				provider.rememberTarget(parent, repository{}, &repositoryPayload{FullName: "other/repo"})
				if state == "expired" {
					later := provider.now().Add(defaultTargetCacheLifetime)
					provider.now = func() time.Time { return later }
				}
			}
			request := extensioncontract.ForgePRCreateRequest{
				RemoteURLs: parent, Head: "alice:topic", HeadSHA: "abc", Base: "main", Title: "Update",
			}
			for _, want := range []string{"created", "opened_existing"} {
				got, err := provider.CreatePR(t.Context(), request)
				if err != nil || got.Status != want || got.URL != pull.HTMLURL || got.Number != 7 ||
					writes.Load() != 1 {
					t.Fatalf("creation = %+v, error = %v, writes = %d", got, err, writes.Load())
				}
			}
			got, err := provider.Status(t.Context(), extensioncontract.ForgeStatusRequest{
				RemoteURLs: parent, Branch: request.Head, HeadSHA: request.HeadSHA, Base: request.Base,
			})
			if err != nil || got.PRURL != pull.HTMLURL || got.Head != "topic" {
				t.Fatalf("status = %+v, error = %v", got, err)
			}
		})
	}
	t.Run("Should refuse redirected writes and reads outside the API origin", func(t *testing.T) {
		t.Parallel()
		get := httptest.NewRequestWithContext(
			t.Context(),
			http.MethodGet,
			"https://api.github.com/repos/old/repo",
			http.NoBody,
		)
		post := httptest.NewRequestWithContext(
			t.Context(),
			http.MethodPost,
			"https://api.github.com/repos/old/repo/pulls",
			http.NoBody,
		)
		for _, tc := range []struct {
			name, url string
			via       []*http.Request
		}{
			{"refuse a different host", "https://other.example/repos/acme/repo", []*http.Request{get}},
			{"refuse a downgrade to HTTP", "http://api.github.com/repos/acme/repo", []*http.Request{get}},
			{"refuse a redirected write", "https://api.github.com/repos/acme/repo", []*http.Request{post}},
			{"refuse a fourth redirect", "https://api.github.com/repos/acme/repo", []*http.Request{get, get, get, get}},
		} {
			t.Run("Should "+tc.name, func(t *testing.T) {
				t.Parallel()
				next := httptest.NewRequestWithContext(t.Context(), http.MethodGet, tc.url, http.NoBody)
				err := followRepositoryRedirect(next, tc.via)
				if err == nil || !strings.Contains(err.Error(), "github forge: refused repository redirect") {
					t.Fatalf("redirect to %s returned %v, want repository redirect refusal", tc.url, err)
				}
			})
		}
	})
	// Invariant: discovery scopes search to the repository and preserves PR number, title and branch.
	// Owner: forge provider I/O; canonical provider suite.
	for _, tc := range []struct {
		name, state string
		mergeable   *bool
		want        string
	}{
		{"dirty", "dirty", new(false), "conflicting"},
		{"clean", "clean", new(true), "mergeable"},
		{"draft conflict", "draft", new(false), "conflicting"},
		{"retarget", "dirty", new(false), "conflicting"},
		{"unknown", "unknown", new(false), "unknown"},
		{"null", "dirty", nil, "unknown"},
		{"head mismatch", "dirty", new(false), "unknown"},
		{"closed detail", "dirty", new(false), "unknown"},
	} {
		t.Run("Should map REST mergeability "+tc.name, func(t *testing.T) {
			t.Parallel()
			var details atomic.Int32
			provider, closeServer := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
				pull := pullPayload{
					Number: 7, HTMLURL: "https://github.com/acme/repo/pull/7", State: "open",
					UpdatedAt: time.Date(2026, 11, 4, 12, 0, 0, 0, time.UTC),
					Head:      pullRef{Ref: "topic", SHA: "a"}, Base: pullRef{Ref: "main"},
				}
				pull.Head.Repo = &struct {
					FullName string `json:"full_name"`
				}{FullName: "acme/repo"}
				if r.URL.Path == "/repos/acme/repo/pulls/7" {
					details.Add(1)
					pull.Mergeable, pull.MergeableState = tc.mergeable, tc.state
					if tc.name == "head mismatch" {
						pull.Head.SHA = "b"
					}
					if tc.name == "closed detail" {
						pull.State = "closed"
					}
					if tc.name == "retarget" {
						pull.Base.Ref = "release"
					}
					writeJSON(t, w, http.StatusOK, pull)
				} else {
					writeJSON(t, w, http.StatusOK, []pullPayload{pull})
				}
			})
			defer closeServer()
			got, err := provider.restDisplayStatus(
				t.Context(), repository{owner: "acme", name: "repo"}, "topic", "token",
			)
			wantBase := "main"
			if tc.name == "retarget" {
				wantBase = "release"
			}
			if err != nil || got.Mergeable != tc.want || got.Base != wantBase || details.Load() != 1 {
				t.Fatalf("status = %+v, err = %v, detail calls = %d", got, err, details.Load())
			}
		})
	}
	t.Run("Should discover a bounded page and resolve PR identity", func(t *testing.T) {
		t.Parallel()
		provider, closeServer := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/graphql":
				var body struct {
					Variables struct {
						Query string
						First int
						After string
					}
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Fatal(err)
				}
				if body.Variables.Query != `repo:acme/repo is:pr "review" sort:updated-desc` ||
					body.Variables.First != 1 ||
					body.Variables.After != "Y3Vyc29yOjE=" {
					t.Errorf("variables=%+v", body.Variables)
				}
				writeJSON(
					t,
					w,
					http.StatusOK,
					map[string]any{
						"data": map[string]any{
							"search": map[string]any{
								"nodes": []any{
									nil,
									map[string]any{
										"number":         42,
										"title":          "Linked work",
										"url":            "https://github.com/acme/repo/pull/42",
										"state":          "OPEN",
										"headRefName":    "topic",
										"headRepository": map[string]any{"nameWithOwner": "contributor/repo"},
									},
								},
								"pageInfo": map[string]any{"hasNextPage": true},
							},
						},
						"errors": []any{map[string]any{"type": "NOT_FOUND"}},
					},
				)
			default:
				t.Errorf("unexpected path=%s", r.URL.Path)
				w.WriteHeader(http.StatusNotFound)
			}
		})
		defer closeServer()
		result, err := provider.SearchPRs(
			t.Context(),
			extensioncontract.ForgePRSearchRequest{
				RemoteURLs: []string{"https://github.com/acme/repo.git"},
				Query:      "review",
				Page:       2,
				Limit:      1,
			},
		)
		if err != nil || len(result.Items) != 1 || !result.HasMore {
			t.Fatalf("result=%+v error=%v", result, err)
		}
		item := result.Items[0]
		if item.Number != 42 || item.Title != "Linked work" || item.Branch != "topic" ||
			item.HeadRepository != "github.com/contributor/repo" ||
			item.URL != "https://github.com/acme/repo/pull/42" || item.State != "open" {
			t.Fatalf("candidate=%+v", item)
		}
	})

	// Invariant: a rate-limited discovery or exact delivery read reports the cause and reset the daemon
	// needs to hold every forge read, not a bare request error or a cause without its reset.
	t.Run("Should report discovery and delivery rate limits with their reset", func(t *testing.T) {
		t.Parallel()
		provider, closeServer := testProvider(t, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("X-RateLimit-Remaining", "0")
			w.Header().Set("X-RateLimit-Reset", "1800000000")
			writeJSON(t, w, http.StatusForbidden, map[string]string{"message": "API rate limit exceeded"})
		})
		defer closeServer()
		remotes := []string{"https://github.com/acme/repo.git"}
		_, searchErr := provider.SearchPRs(t.Context(), extensioncontract.ForgePRSearchRequest{RemoteURLs: remotes})
		_, readErr := provider.ReadPR(t.Context(), extensioncontract.ForgePRReadRequest{RemoteURLs: remotes, Number: 7})
		for _, err := range []error{searchErr, readErr} {
			rpc, ok := errors.AsType[*compozysdk.RPCError](err)
			if !ok || !strings.Contains(string(rpc.Data), `"code":"rate_limited"`) ||
				!strings.Contains(string(rpc.Data), `"retry_after":"2027-01-15T08:00:00Z"`) {
				t.Fatalf("discovery error = %#v", err)
			}
		}
		got, err := provider.Status(t.Context(), extensioncontract.ForgeStatusRequest{
			RemoteURLs: remotes, Branch: "topic", Base: "main", HeadSHA: "abc",
		})
		if err != nil || got.Cause != extensioncontract.ForgeCauseRateLimited || got.RetryAfter == nil ||
			got.RetryAfter.Unix() != 1800000000 {
			t.Fatalf("delivery status = %#v, %v", got, err)
		}
	})

	// Invariant: HTTP 200 GraphQL rate limits retain the reset even with partial search results.
	// Owner: GitHub discovery provider; canonical provider suite.
	for _, partial := range []bool{false, true} {
		t.Run(
			fmt.Sprintf("Should preserve GraphQL search quota reset with partial results %t", partial),
			func(t *testing.T) {
				t.Parallel()
				provider, closeServer := testProvider(t, func(w http.ResponseWriter, _ *http.Request) {
					w.Header().Set("X-RateLimit-Remaining", "0")
					w.Header().Set("X-RateLimit-Reset", "1800000000")
					nodes := []any{}
					if partial {
						nodes = append(nodes, map[string]any{"number": 7, "headRefName": "topic", "state": "OPEN"})
					}
					writeJSON(t, w, http.StatusOK, map[string]any{
						"data":   map[string]any{"search": map[string]any{"nodes": nodes}},
						"errors": []any{map[string]string{"type": "RATE_LIMITED"}},
					})
				})
				defer closeServer()
				_, err := provider.SearchPRs(
					t.Context(),
					extensioncontract.ForgePRSearchRequest{RemoteURLs: []string{"https://github.com/acme/repo.git"}},
				)
				rpc, ok := errors.AsType[*compozysdk.RPCError](err)
				if !ok || !strings.Contains(string(rpc.Data), `"code":"rate_limited"`) ||
					!strings.Contains(string(rpc.Data), `"retry_after":"2027-01-15T08:00:00Z"`) {
					t.Fatalf("GraphQL search error = %#v", err)
				}
			},
		)
	}

	for _, scenario := range []string{"open first", "terminal newest", "incomplete", "bounded", "qualified fork"} {
		t.Run("Should preserve REST display selection for "+scenario, func(t *testing.T) {
			t.Parallel()
			provider, closeServer := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/graphql" {
					w.WriteHeader(http.StatusNotFound)
					return
				}
				if r.URL.Path == "/repos/acme/repo/pulls/3" || r.URL.Path == "/repos/acme/repo/pulls/2" {
					if scenario != "open first" && scenario != "qualified fork" {
						t.Error("unexpected detail lookup")
					}
					writeJSON(t, w, http.StatusOK, pullPayload{
						Number: 3, State: "open", Head: pullRef{SHA: "abc"},
						Mergeable: new(false), MergeableState: "dirty",
					})
					return
				}
				if scenario == "qualified fork" && r.URL.Query().Get("head") != "fork:topic" {
					t.Errorf("head=%q, want fork:topic", r.URL.Query().Get("head"))
				}
				if r.URL.Query().Get("sort") != "updated" || r.URL.Query().Get("direction") != "desc" {
					t.Errorf("selection query=%s", r.URL.RawQuery)
				}
				if r.URL.Query().Get("state") == "open" && scenario == "terminal newest" {
					writeJSON(t, w, http.StatusOK, []pullPayload{})
					return
				}
				state := r.URL.Query().Get("state")
				if scenario == "open first" && state != "open" {
					t.Error("terminal population requested despite matching open PR")
				}
				pulls := make([]pullPayload, 0, 3)
				for i, owner := range []string{"acme/repo", "fork/repo", "acme/repo"} {
					pull := pullPayload{
						Number:    i + 1,
						State:     state,
						HTMLURL:   fmt.Sprintf("https://github.com/acme/repo/pull/%d", i+1),
						UpdatedAt: time.Unix(int64(i+1), 0),
						Head:      pullRef{Ref: "topic", SHA: "abc"},
					}
					pull.Head.Repo = &struct {
						FullName string `json:"full_name"`
					}{owner}
					if owner == "fork/repo" {
						pull.UpdatedAt = time.Unix(100, 0)
					}
					pulls = append(pulls, pull)
				}
				if scenario == "incomplete" {
					pulls[0].Head.Repo = nil
				}
				if scenario == "bounded" {
					fork := pulls[1]
					pulls = make([]pullPayload, 100)
					for i := range pulls {
						pulls[i] = fork
					}
				}
				writeJSON(t, w, http.StatusOK, pulls)
			})
			defer closeServer()
			branch, want := "topic", 3
			if scenario == "qualified fork" {
				branch, want = "fork:topic", 2
			}
			got, err := provider.Status(
				t.Context(),
				extensioncontract.ForgeStatusRequest{
					RemoteURLs: []string{"https://github.com/acme/repo"},
					Branch:     branch,
				},
			)
			if err != nil {
				t.Fatal(err)
			}
			if scenario == "incomplete" || scenario == "bounded" {
				if got.Selection != "incomplete" || got.PRNumber != nil {
					t.Fatalf("incomplete=%#v", got)
				}
				return
			}
			if got.PRNumber == nil || *got.PRNumber != want || got.Selection != "complete" {
				t.Fatalf("selection=%#v", got)
			}
		})
	}

	t.Run("Should expose authenticated GitHub capabilities and the default branch", func(t *testing.T) {
		t.Parallel()
		var calls atomic.Int32
		provider, closeServer := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			if r.Method != http.MethodGet || r.URL.Path != "/repos/acme/repo" ||
				r.Header.Get("Authorization") != "Bearer secret" {
				t.Fatalf("request = %s %s auth=%q", r.Method, r.URL.Path, r.Header.Get("Authorization"))
			}
			writeJSON(t, w, http.StatusOK, repositoryPayload{DefaultBranch: "trunk"})
		})
		defer closeServer()

		got, err := provider.Capabilities(t.Context(), extensioncontract.ForgeCapabilitiesRequest{
			RemoteURLs: []string{"git@github.com:acme/repo.git"},
		})
		if err != nil || !got.Served || !got.Available || got.Provider != "github" ||
			got.CredentialSource != "binding" || got.DefaultBranch != "trunk" || calls.Load() != 1 {
			t.Fatalf("Capabilities() = %#v, %v; calls=%d", got, err, calls.Load())
		}
	})

	// Invariant: only a refusal GitHub marks as a rate limit is classified as one, and its reset
	// travels with the capability answer so the daemon can hold every read until then.
	for _, testCase := range []struct {
		name       string
		statusCode int
		header     map[string]string
		message    string
		cause      string
		retryAfter int64
	}{
		{name: "an SSO requirement", statusCode: http.StatusForbidden, header: map[string]string{"X-GitHub-SSO": "required"}, cause: extensioncontract.ForgeCauseSSORequired},
		{name: "a missing repository", statusCode: http.StatusNotFound, cause: extensioncontract.ForgeCauseRepositoryNotFound},
		{name: "expired credentials", statusCode: http.StatusUnauthorized, cause: extensioncontract.ForgeCauseCredentialExpired},
		{
			name: "an exhausted primary rate limit", statusCode: http.StatusForbidden,
			header: map[string]string{"X-RateLimit-Remaining": "0", "X-RateLimit-Reset": "1800000000"},
			cause:  extensioncontract.ForgeCauseRateLimited, retryAfter: 1800000000,
		},
		{
			name: "a secondary rate limit message", statusCode: http.StatusForbidden,
			message: "You have exceeded a secondary rate limit", cause: extensioncontract.ForgeCauseRateLimited,
		},
		{
			name: "a secondary rate limit with Retry-After", statusCode: http.StatusTooManyRequests,
			header: map[string]string{"Retry-After": "Fri, 15 Jan 2027 08:00:00 GMT", "X-RateLimit-Reset": "1"},
			cause:  extensioncontract.ForgeCauseRateLimited, retryAfter: 1800000000,
		},
	} {
		t.Run("Should classify "+testCase.name+" without retrying", func(t *testing.T) {
			t.Parallel()
			var calls atomic.Int32
			provider, closeServer := testProvider(t, func(w http.ResponseWriter, _ *http.Request) {
				calls.Add(1)
				for key, value := range testCase.header {
					w.Header().Set(key, value)
				}
				writeJSON(t, w, testCase.statusCode, map[string]string{"message": testCase.message})
			})
			defer closeServer()
			got, err := provider.Capabilities(t.Context(), extensioncontract.ForgeCapabilitiesRequest{
				RemoteURLs: []string{"https://github.com/acme/repo.git"},
			})
			if err != nil || got.Cause != testCase.cause || calls.Load() != 1 {
				t.Fatalf("Capabilities() = %#v, %v; calls=%d", got, err, calls.Load())
			}
			if (testCase.retryAfter == 0) != (got.RetryAfter == nil) ||
				(got.RetryAfter != nil && got.RetryAfter.Unix() != testCase.retryAfter) {
				t.Fatalf("RetryAfter = %v, want unix %d", got.RetryAfter, testCase.retryAfter)
			}
		})
	}
	t.Run("Should not mistake a permission refusal for a rate limit", func(t *testing.T) {
		t.Parallel()
		provider, closeServer := testProvider(t, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("X-RateLimit-Remaining", "4000")
			writeJSON(
				t,
				w,
				http.StatusForbidden,
				map[string]string{"message": "Resource not accessible by integration"},
			)
		})
		defer closeServer()
		got, err := provider.Capabilities(t.Context(), extensioncontract.ForgeCapabilitiesRequest{
			RemoteURLs: []string{"https://github.com/acme/repo.git"},
		})
		if err != nil || got.Cause != extensioncontract.ForgeCauseAccessDenied {
			t.Fatalf("Capabilities() = %#v, %v; want a permission refusal", got, err)
		}
	})
	t.Run("Should choose the reset that GitHub's headers imply", func(t *testing.T) {
		t.Parallel()
		now := time.Date(2026, time.November, 4, 15, 0, 0, 0, time.UTC)
		primary := strconv.FormatInt(now.Add(30*time.Minute).Unix(), 10)
		for _, test := range []struct {
			name   string
			header http.Header
			want   *time.Time
		}{
			{"Retry-After seconds", http.Header{"Retry-After": {"90"}}, new(now.Add(90 * time.Second))},
			{
				"a later primary reset over a shorter Retry-After",
				http.Header{"Retry-After": {"90"}, "X-Ratelimit-Remaining": {"0"}, "X-Ratelimit-Reset": {primary}},
				new(now.Add(30 * time.Minute)),
			},
			{
				"the one-minute fallback for a secondary limit with quota left",
				http.Header{"X-Ratelimit-Remaining": {"12"}, "X-Ratelimit-Reset": {primary}},
				nil,
			},
		} {
			failure := classifyGitHubResponse(
				http.StatusForbidden, test.header, []byte("secondary rate limit"), now,
			).(*githubAPIError)
			if failure.cause != extensioncontract.ForgeCauseRateLimited ||
				(test.want == nil) != (failure.retryAfter == nil) ||
				(test.want != nil && !failure.retryAfter.Equal(*test.want)) {
				t.Fatalf("%s: classified = %#v", test.name, failure)
			}
		}
	})

	t.Run("Should return an existing open pull request without creating another", func(t *testing.T) {
		t.Parallel()
		var getCalls, postCalls atomic.Int32
		provider, closeServer := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodPost {
				postCalls.Add(1)
				t.Fatal("CreatePR must not post when an open pull request already exists")
			}
			getCalls.Add(1)
			if got := r.URL.Query().Get("head"); got != "acme:feature/exit" {
				t.Fatalf("head query = %q", got)
			}
			writeJSON(
				t,
				w,
				http.StatusOK,
				[]pullPayload{{Number: 41, HTMLURL: "https://github.com/acme/repo/pull/41", State: "open"}},
			)
		})
		defer closeServer()
		got, err := provider.CreatePR(t.Context(), createRequest())
		if err != nil || got.Status != "opened_existing" || got.Number != 41 || getCalls.Load() != 1 ||
			postCalls.Load() != 0 {
			t.Fatalf("CreatePR() = %#v, %v; GET=%d POST=%d", got, err, getCalls.Load(), postCalls.Load())
		}
	})

	t.Run("Should create one pull request after confirming none exists", func(t *testing.T) {
		t.Parallel()
		var getCalls, postCalls atomic.Int32
		provider, closeServer := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
			switch r.Method {
			case http.MethodGet:
				getCalls.Add(1)
				writeJSON(t, w, http.StatusOK, []pullPayload{})
			case http.MethodPost:
				postCalls.Add(1)
				var body extensioncontract.ForgePRCreateRequest
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Fatalf("decode create body: %v", err)
				}
				if body.Head != "feature/exit" || body.Base != "main" || body.Title != "Exit worktree" || !body.Draft {
					t.Fatalf("create body = %#v", body)
				}
				writeJSON(
					t,
					w,
					http.StatusCreated,
					pullPayload{Number: 42, HTMLURL: "https://github.com/acme/repo/pull/42", State: "open"},
				)
			default:
				t.Fatalf("unexpected method %s", r.Method)
			}
		})
		defer closeServer()
		got, err := provider.CreatePR(t.Context(), createRequest())
		if err != nil || got.Status != "created" || got.Number != 42 || getCalls.Load() != 1 || postCalls.Load() != 1 {
			t.Fatalf("CreatePR() = %#v, %v; GET=%d POST=%d", got, err, getCalls.Load(), postCalls.Load())
		}
	})

	t.Run("Should say why GitHub refused a pull request as invalid", func(t *testing.T) {
		t.Parallel()
		secret := "ghp_" + strings.Repeat("a1B2", 9)
		provider, closeServer := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodGet {
				writeJSON(t, w, http.StatusOK, []pullPayload{})
				return
			}
			writeJSON(t, w, http.StatusUnprocessableEntity, map[string]any{
				"message": "Validation Failed",
				"errors": []any{
					map[string]string{"resource": "PullRequest", "field": "base", "code": "invalid"},
					map[string]string{"code": "custom", "message": "No commits between main and feature/exit"},
					"Head was refused with " + secret,
				},
			})
		})
		defer closeServer()
		_, err := provider.CreatePR(t.Context(), createRequest())
		if err == nil {
			t.Fatal("CreatePR(invalid) error = nil, want the refusal")
		}
		for _, want := range []string{
			"status 422", "Validation Failed", "base invalid", "No commits between main and feature/exit",
		} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("CreatePR(invalid) error = %q, want %q", err, want)
			}
		}
		if strings.Contains(err.Error(), secret) {
			t.Error("CreatePR(invalid) error kept a credential")
		}
	})

	t.Run("Should reject an empty successful pull request response", func(t *testing.T) {
		t.Parallel()
		provider, closeServer := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodGet {
				writeJSON(t, w, http.StatusOK, []pullPayload{})
				return
			}
			w.WriteHeader(http.StatusCreated)
		})
		defer closeServer()
		if got, err := provider.CreatePR(t.Context(), createRequest()); err == nil ||
			!strings.Contains(err.Error(), "invalid created pull request") {
			t.Fatalf("CreatePR(empty success) = %#v, %v; want invalid created pull request", got, err)
		}
	})

	for _, branch := range []string{"feature/exit", "contributor:feature/exit"} {
		t.Run("Should reconcile only the exact draft delivery candidate for "+branch, func(t *testing.T) {
			t.Parallel()
			draft := true
			candidate := pullPayload{Number: 44, HTMLURL: "https://github.com/acme/repo/pull/44", State: "open",
				Head: pullRef{Ref: "feature/exit", SHA: "reviewed-sha"}, Base: pullRef{Ref: "main"}, Draft: &draft}
			provider, closeServer := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Query().Get("state") != "open" {
					t.Errorf("unexpected candidate lookup %s %s", r.Method, r.URL)
				}
				wantHead := branch
				if !strings.Contains(branch, ":") {
					wantHead = "acme:" + branch
				}
				if r.URL.Query().Get("head") != wantHead {
					t.Errorf("head=%q, want %q", r.URL.Query().Get("head"), wantHead)
				}
				writeJSON(t, w, http.StatusOK, []pullPayload{candidate})
			})
			defer closeServer()
			status, err := provider.Status(t.Context(), extensioncontract.ForgeStatusRequest{
				RemoteURLs: []string{
					"https://github.com/acme/repo",
				},
				Branch:  branch,
				Base:    "main",
				HeadSHA: "reviewed-sha",
			})
			if err != nil || status.Head != "feature/exit" || status.Base != "main" ||
				status.HeadSHA != "reviewed-sha" || status.Draft == nil || !*status.Draft {
				t.Fatalf("exact candidate status = %#v, %v", status, err)
			}
			request := createRequest()
			request.HeadSHA = "reviewed-sha"
			request.Head = branch
			created, err := provider.CreatePR(t.Context(), request)
			if err != nil || created.Status != "opened_existing" || created.Number != candidate.Number {
				t.Fatalf("reconciled create = %#v, %v", created, err)
			}
		})
	}

	for _, mismatch := range []string{"base", "head", "sha", "draft", "unknown draft", "ambiguous"} {
		t.Run("Should reject mismatched delivery "+mismatch+" before publishing", func(t *testing.T) {
			t.Parallel()
			draft := true
			candidate := pullPayload{Number: 44, HTMLURL: "https://github.com/acme/repo/pull/44", State: "open",
				Head: pullRef{Ref: "feature/exit", SHA: "reviewed-sha"}, Base: pullRef{Ref: "main"}, Draft: &draft}
			switch mismatch {
			case "base":
				candidate.Base.Ref = "other"
			case "head":
				candidate.Head.Ref = "other"
			case "sha":
				candidate.Head.SHA = "changed-sha"
			case "draft":
				draft = false
			case "unknown draft":
				candidate.Draft = nil
			}
			var posts atomic.Int32
			provider, closeServer := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPost {
					posts.Add(1)
				}
				pulls := []pullPayload{candidate}
				if mismatch == "ambiguous" {
					pulls = append(pulls, candidate)
				}
				writeJSON(t, w, http.StatusOK, pulls)
			})
			defer closeServer()
			request := createRequest()
			request.HeadSHA = "reviewed-sha"
			want := "does not match the delivery candidate"
			if mismatch == "ambiguous" {
				want = "multiple pull requests match"
			}
			if got, err := provider.CreatePR(t.Context(), request); err == nil ||
				!strings.Contains(err.Error(), want) || posts.Load() != 0 {
				t.Fatalf("mismatched CreatePR = %#v, %v, posts=%d; want %q", got, err, posts.Load(), want)
			}
		})
	}

	t.Run("Should find the exact candidate beyond the first lookup page", func(t *testing.T) {
		t.Parallel()
		draft := true
		var calls atomic.Int32
		provider, closeServer := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			if r.URL.Query().Get("page") == "1" {
				pulls := make([]pullPayload, 100)
				for i := range pulls {
					pulls[i].Head.Ref = "other"
				}
				writeJSON(t, w, http.StatusOK, pulls)
				return
			}
			writeJSON(t, w, http.StatusOK, []pullPayload{
				{
					Number:  45,
					HTMLURL: "https://github.com/acme/repo/pull/45",
					State:   "open",
					Head:    pullRef{Ref: "feature/exit", SHA: "reviewed-sha"},
					Base:    pullRef{Ref: "main"},
					Draft:   &draft,
				},
			})
		})
		defer closeServer()
		got, err := provider.Status(t.Context(), extensioncontract.ForgeStatusRequest{
			RemoteURLs: []string{
				"https://github.com/acme/repo",
			},
			Branch:  "feature/exit",
			Base:    "main",
			HeadSHA: "reviewed-sha",
		})
		if err != nil || got.PRNumber == nil || *got.PRNumber != 45 || calls.Load() != 2 {
			t.Fatalf("paged exact status = %#v, %v, calls=%d", got, err, calls.Load())
		}
	})

	t.Run("Should report merged pull request status", func(t *testing.T) {
		t.Parallel()
		mergedAt := time.Date(2026, time.August, 12, 10, 0, 0, 0, time.UTC)
		provider, closeServer := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/graphql" {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			if r.URL.Query().Get("state") == "open" {
				writeJSON(t, w, http.StatusOK, []pullPayload{})
				return
			}
			writeJSON(t, w, http.StatusOK, []pullPayload{{
				UpdatedAt: mergedAt, Head: pullRef{Ref: "feature/exit", Repo: &struct {
					FullName string `json:"full_name"`
				}{"acme/repo"}},
				Number: 43, HTMLURL: "https://github.com/acme/repo/pull/43", State: "closed", MergedAt: &mergedAt,
			}})
		})
		defer closeServer()
		got, err := provider.Status(t.Context(), extensioncontract.ForgeStatusRequest{
			RemoteURLs: []string{"https://github.com/acme/repo"}, Branch: "feature/exit",
		})
		if err != nil || got.PRState == nil || *got.PRState != "merged" || got.Merged == nil || !*got.Merged {
			t.Fatalf("Status() = %#v, %v", got, err)
		}
	})
}

const emptyGraphChecks = `{"data":{"repository":{"object":{"oid":"head-a"}}}}`

const graphOpenPull = `{"data":{"repository":{"terminalPullRequests":{"nodes":[]},"pullRequests":{"nodes":[{"number":2,"url":"https://github.com/acme/repo/pull/2","state":"OPEN","headRefOid":"head-a","headRepository":{"nameWithOwner":"acme/repo"}}],"pageInfo":{"hasNextPage":false}}}}}`

func graphTopicRequest() extensioncontract.ForgeStatusRequest {
	return extensioncontract.ForgeStatusRequest{RemoteURLs: []string{"https://github.com/acme/repo"}, Branch: "topic"}
}

// graphServer answers the open pull request selection itself and every other query through respond.
func graphServer(t *testing.T, respond func(string, map[string]any) string) (*Provider, func()) {
	t.Helper()
	return testProvider(t, func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Query     string
			Variables map[string]any
		}
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if strings.Contains(input.Query, "$branch") {
			writeGraphBody(t, w, graphOpenPull)
			return
		}
		body := respond(input.Query, input.Variables)
		if status, ok := strings.CutPrefix(body, "status:"); ok {
			code, err := strconv.Atoi(status)
			if err != nil {
				t.Error(err)
			}
			w.WriteHeader(code)
			return
		}
		writeGraphBody(t, w, body)
	})
}

func writeGraphBody(t *testing.T, w http.ResponseWriter, body string) {
	t.Helper()
	if _, err := w.Write([]byte(body)); err != nil {
		t.Error(err)
	}
}

// Invariant: canonical selection uses origin identity and immutable-head aggregate facts.
// Owner: GitHub provider; canonical httptest provider suite.
func TestProviderGraphQL(t *testing.T) {
	t.Parallel()
	// Invariant: one repository lookup uses aliases and all PR states without interpolating branch values.
	t.Run("Should batch branches in one repository query", func(t *testing.T) {
		t.Parallel()
		var calls atomic.Int32
		provider, closeServer := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			var input struct {
				Query     string
				Variables map[string]any
			}
			if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
				t.Error(err)
				return
			}
			if input.Variables["owner"] != "acme" || input.Variables["branch0"] != "feature/one" ||
				input.Variables["branch1"] != "feature/two" ||
				strings.Contains(input.Query, "feature/") ||
				strings.Count(
					input.Query,
					"states:[OPEN]",
				) != 2 || strings.Count(input.Query, "states:[MERGED,CLOSED]") != 2 {
				t.Errorf("batch query=%s vars=%v", input.Query, input.Variables)
			}
			writeGraphBody(
				t,
				w,
				`{"data":{"repository":{"branch0Open":{"nodes":[{"number":1,"state":"OPEN"}]},"branch0Terminal":{"nodes":[]},"branch1Open":{"nodes":[]},"branch1Terminal":{"nodes":[{"number":2,"state":"MERGED"}]}}}}`,
			)
		})
		defer closeServer()
		batch := &pullBatch{branches: []string{"feature/one", "feature/two"}, done: make(chan struct{})}
		provider.batchCtx = t.Context()
		provider.runPullBatch(t.Context(), pullBatchKey{}, repository{owner: "acme", name: "repo"}, "secret", batch)
		if batch.err != nil || calls.Load() != 1 || batch.pages["feature/one"][0].Nodes[0].Number != 1 ||
			batch.pages["feature/two"][1].Nodes[0].Number != 2 {
			t.Fatalf("batch=%+v calls=%d", batch, calls.Load())
		}
	})
	// Invariant: concurrent callers share one lookup, and one caller's cancellation leaves its siblings' results intact.
	t.Run("Should coalesce concurrent callers and isolate a canceled caller", func(t *testing.T) {
		t.Parallel()
		var calls atomic.Int32
		received := make(chan struct{})
		release := make(chan struct{})
		releaseHandler := sync.OnceFunc(func() { close(release) })
		provider, closeServer := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			var input struct{ Variables map[string]any }
			if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
				t.Error(err)
				return
			}
			close(received)
			<-release
			var pages []string
			for i := range 3 {
				number := slices.Index(
					[]string{"one", "two", "three"},
					strings.TrimPrefix(fmt.Sprint(input.Variables[fmt.Sprintf("branch%d", i)]), "feature/"),
				) + 1
				pages = append(
					pages,
					fmt.Sprintf(
						`"branch%dOpen":{"nodes":[{"number":%d,"state":"OPEN"}]},"branch%dTerminal":{"nodes":[]}`,
						i,
						number,
						i,
					),
				)
			}
			writeGraphBody(t, w, `{"data":{"repository":{`+strings.Join(pages, ",")+`}}}`)
		})
		defer closeServer()
		defer releaseHandler()
		flush := make(chan struct{})
		provider.batchFlush = flush
		repo := repository{owner: "acme", name: "repo"}
		canceledCtx, cancel := context.WithCancel(t.Context())
		type outcome struct {
			branch string
			pages  [2]graphPage
			err    error
		}
		results := make(chan outcome, 3)
		for _, branch := range []string{"feature/one", "feature/two", "feature/three"} {
			ctx := t.Context()
			if branch == "feature/two" {
				ctx = canceledCtx
			}
			go func() {
				pages, err := provider.batchedPullPages(ctx, repo, branch, "secret")
				results <- outcome{branch, pages, err}
			}()
		}
		deadline := time.Now().Add(5 * time.Second)
		for joined := 0; joined < 3; time.Sleep(time.Millisecond) {
			provider.batchMu.Lock()
			joined = 0
			for _, batch := range provider.batches {
				joined += len(batch.branches)
			}
			batches := len(provider.batches)
			provider.batchMu.Unlock()
			if batches > 1 || time.Now().After(deadline) {
				t.Fatalf("callers joined=%d across %d batches, want 3 in one batch", joined, batches)
			}
		}
		close(flush)
		<-received
		cancel()
		first := <-results
		if first.branch != "feature/two" || !errors.Is(first.err, context.Canceled) {
			t.Fatalf("first outcome=%+v, want canceled feature/two", first)
		}
		releaseHandler()
		for range 2 {
			got := <-results
			want := map[string]int{"feature/one": 1, "feature/three": 3}[got.branch]
			if got.err != nil || len(got.pages[0].Nodes) != 1 || got.pages[0].Nodes[0].Number != want {
				t.Fatalf("sibling outcome=%+v, want PR %d", got, want)
			}
		}
		if calls.Load() != 1 {
			t.Fatalf("GraphQL calls=%d, want one shared lookup", calls.Load())
		}
	})
	// Invariant: provider shutdown cancels waiting callers, joins batch workers, and rejects later lookups.
	t.Run("Should cancel waiting callers when the provider closes", func(t *testing.T) {
		t.Parallel()
		received := make(chan struct{})
		provider, closeServer := testProvider(t, func(_ http.ResponseWriter, r *http.Request) {
			// Drain the body so the server observes the client's cancellation.
			if _, err := io.Copy(io.Discard, r.Body); err != nil {
				t.Error(err)
			}
			close(received)
			<-r.Context().Done()
		})
		defer closeServer()
		repo := repository{owner: "acme", name: "repo"}
		errs := make(chan error, 1)
		go func() {
			_, err := provider.batchedPullPages(t.Context(), repo, "feature/one", "secret")
			errs <- err
		}()
		<-received
		provider.closeBatches()
		if err := <-errs; !errors.Is(err, context.Canceled) {
			t.Fatalf("waiting caller err=%v after provider shutdown, want context.Canceled", err)
		}
		if _, err := provider.batchedPullPages(
			t.Context(),
			repo,
			"feature/two",
			"secret",
		); !errors.Is(
			err,
			context.Canceled,
		) {
			t.Fatalf("lookup after shutdown err=%v, want context.Canceled", err)
		}
	})
	t.Run("Should prefer an open PR over a newer terminal PR", func(t *testing.T) {
		t.Parallel()
		provider, closeServer := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
			var input struct{ Query string }
			if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
				t.Error(err)
				return
			}
			if strings.Contains(input.Query, "$branch") {
				writeGraphBody(
					t,
					w,
					`{"data":{"repository":{"terminalPullRequests":{"nodes":[{"number":3,"state":"MERGED","updatedAt":"2026-08-12T11:00:00Z","headRepository":{"nameWithOwner":"acme/repo"}}]},"pullRequests":{"nodes":[{"number":2,"url":"https://github.com/acme/repo/pull/2","state":"OPEN","headRefOid":"head-a","headRepository":{"nameWithOwner":"acme/repo"}}]}}}}`,
				)
				return
			}
			if strings.Contains(input.Query, "$oid") {
				writeGraphBody(t, w, emptyGraphChecks)
				return
			}
			writeGraphBody(t, w, `{"data":{"repository":{"pullRequest":{}}}}`)
		})
		defer closeServer()
		got, err := provider.Status(t.Context(), graphTopicRequest())
		if err != nil || got.PRNumber == nil || *got.PRNumber != 2 || *got.PRState != "open" {
			t.Fatalf("status=%+v err=%v", got, err)
		}
	})
	t.Run("Should mark HTTP 200 GraphQL errors as failed calls", func(t *testing.T) {
		t.Parallel()
		var logs bytes.Buffer
		provider, closeServer := testProvider(t, func(w http.ResponseWriter, _ *http.Request) {
			writeGraphBody(t, w, `{"errors":[{"type":"SERVICE_UNAVAILABLE"}]}`)
		})
		defer closeServer()
		provider.api.logger = slog.New(slog.NewJSONHandler(&logs, nil))
		if _, err := provider.Status(t.Context(), graphTopicRequest()); err == nil {
			t.Fatal("GraphQL execution error unexpectedly succeeded")
		}
		var record map[string]any
		if err := json.Unmarshal(logs.Bytes(), &record); err != nil {
			t.Fatal(err)
		}
		if record["status"] != float64(200) || record["api"] != "graphql" ||
			record["source"] != "forge/status/pull_lookup" ||
			record["failed"] != true {
			t.Fatalf("GraphQL error log=%s", logs.String())
		}
	})
	// Invariant: only a typed GraphQL RATE_LIMITED error marks a call rate limited; payload text never does.
	t.Run("Should not mark REST payload text as a GraphQL rate limit", func(t *testing.T) {
		t.Parallel()
		var logs bytes.Buffer
		provider, closeServer := testProvider(t, func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(t, w, http.StatusOK, map[string]any{"title": "RATE_LIMITED"})
		})
		defer closeServer()
		provider.api.logger = slog.New(slog.NewJSONHandler(&logs, nil))
		var out map[string]any
		if err := provider.api.request(
			t.Context(),
			http.MethodGet,
			"/repos/acme/repo/pulls/1",
			"secret",
			nil,
			&out,
		); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(logs.String(), "graphql_rate_limited") {
			t.Fatalf("REST payload text marked a GraphQL rate limit: %s", logs.String())
		}
	})
	// Invariant: a GraphQL body that cannot decode into the typed response is logged as a failed call.
	t.Run("Should mark undecodable GraphQL responses as failed calls", func(t *testing.T) {
		t.Parallel()
		var logs bytes.Buffer
		provider, closeServer := testProvider(t, func(w http.ResponseWriter, _ *http.Request) {
			writeGraphBody(t, w, `{"data":{"repository":"unexpected"}}`)
		})
		defer closeServer()
		provider.api.logger = slog.New(slog.NewJSONHandler(&logs, nil))
		if _, err := provider.Status(t.Context(), graphTopicRequest()); err == nil ||
			!strings.Contains(err.Error(), "decode response") {
			t.Fatalf("Status err=%v, want a decode response failure", err)
		}
		var record map[string]any
		if err := json.Unmarshal(logs.Bytes(), &record); err != nil {
			t.Fatal(err)
		}
		if record["api"] != "graphql" || record["failed"] != true {
			t.Fatalf("decode failure log=%s", logs.String())
		}
	})
	t.Run("Should attribute rate limited calls without logging credentials", func(t *testing.T) {
		t.Parallel()
		var logs bytes.Buffer
		provider, closeServer := testProvider(t, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("X-RateLimit-Remaining", "300")
			w.Header().Set("X-RateLimit-Reset", "1800000000")
			w.Header().Set("Retry-After", "60")
			w.WriteHeader(http.StatusForbidden)
			writeGraphBody(t, w, `{"message":"secondary rate limit secret"}`)
		})
		defer closeServer()
		provider.api.logger = slog.New(slog.NewJSONHandler(&logs, nil))
		got, err := provider.Capabilities(
			t.Context(),
			extensioncontract.ForgeCapabilitiesRequest{RemoteURLs: []string{"https://github.com/acme/repo"}},
		)
		if err != nil || got.Cause != "rate_limited" {
			t.Fatalf("capabilities=%+v err=%v", got, err)
		}
		var record map[string]any
		if err := json.Unmarshal(logs.Bytes(), &record); err != nil {
			t.Fatal(err)
		}
		if record["source"] != "forge/capabilities" || record["method"] != "GET" || record["api"] != "rest" ||
			record["status"] != float64(403) ||
			record["remaining_quota"] != float64(300) ||
			record["secondary_limit"] != true ||
			record["retry_after_seconds"] != float64(60) ||
			record["reset_at"] == nil ||
			record["retry_at"] == nil ||
			strings.Contains(logs.String(), "secret") {
			t.Fatalf("log=%s", logs.String())
		}
	})
	t.Run("Should select an explicitly qualified fork head and read its checks and reviews", func(t *testing.T) {
		t.Parallel()
		for _, state := range []string{"OPEN", "MERGED", "CLOSED"} {
			t.Run(state, func(t *testing.T) {
				t.Parallel()
				var checks, reviews atomic.Int32
				provider, closeServer := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
					var input struct {
						Query     string
						Variables map[string]any
					}
					if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
						t.Error(err)
						w.WriteHeader(http.StatusBadRequest)
						return
					}
					switch {
					case strings.Contains(input.Query, "$branch"):
						if input.Variables["branch0"] != "topic" {
							t.Errorf("branch=%v, want topic", input.Variables["branch0"])
						}
						alias, otherAlias := "pullRequests", "terminalPullRequests"
						if state != "OPEN" {
							alias, otherAlias = "terminalPullRequests", "pullRequests"
						}
						writeGraphBody(
							t,
							w,
							fmt.Sprintf(
								`{"data":{"repository":{%q:{"nodes":[]},%q:{"nodes":[{"number":2,"state":"OPEN","headRefOid":"base-head","headRepository":{"nameWithOwner":"acme/repo"}},{"number":7,"state":%q,"headRefOid":"fork-head","headRepository":{"nameWithOwner":"contributor/renamed-fork"}}]}}}}`,
								otherAlias,
								alias,
								state,
							),
						)
					case strings.Contains(input.Query, "$oid"):
						checks.Add(1)
						if input.Variables["oid"] != "fork-head" {
							t.Errorf("oid=%v, want fork-head", input.Variables["oid"])
						}
						writeGraphBody(
							t,
							w,
							`{"data":{"repository":{"object":{"oid":"fork-head","statusCheckRollup":{"contexts":{"totalCount":1,"checkRunCountsByState":[{"state":"SUCCESS","count":1}],"statusContextCountsByState":[],"nodes":[]}}}}}}`,
						)
					default:
						reviews.Add(1)
						writeGraphBody(t, w, `{"data":{"repository":{"pullRequest":{}}}}`)
					}
				})
				defer closeServer()
				request := graphTopicRequest()
				request.Branch = "contributor:topic"
				got, err := provider.Status(t.Context(), request)
				wantReviews := int32(0)
				if state == "OPEN" {
					wantReviews = 1
				}
				if err != nil || got.PRNumber == nil || *got.PRNumber != 7 || got.HeadSHA != "fork-head" ||
					got.PRState == nil || !strings.EqualFold(*got.PRState, state) ||
					got.Checks == nil || got.Checks.State != "passing" || checks.Load() != 1 || reviews.Load() != wantReviews {
					t.Fatalf("observation=%#v err=%v checks=%d reviews=%d", got, err, checks.Load(), reviews.Load())
				}
			})
		}
	})
	t.Run("Should skip forks and read complete checks for the selected immutable head", func(t *testing.T) {
		t.Parallel()
		var calls atomic.Int32
		provider, closeServer := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
			var input struct {
				Query     string
				Variables map[string]any
			}
			if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
				t.Error(err)
				w.WriteHeader(400)
				return
			}
			calls.Add(1)
			if strings.Contains(input.Query, "$oid") {
				if input.Variables["oid"] != "head-a" {
					t.Errorf("checks oid=%v", input.Variables["oid"])
				}
				writeGraphBody(
					t,
					w,
					`{"data":{"repository":{"object":{"oid":"head-a","statusCheckRollup":{"contexts":{"totalCount":102,`+
						`"checkRunCountsByState":[{"state":"SUCCESS","count":98},{"state":"NEUTRAL","count":1},`+
						`{"state":"SKIPPED","count":1},{"state":"FAILURE","count":1}],`+
						`"statusContextCountsByState":[{"state":"PENDING","count":1}],"nodes":[{"name":"lint","conclusion":"FAILURE"}]}}}}}}`,
				)
				return
			}
			writeGraphBody(t, w, `{"data":{"repository":{"terminalPullRequests":{"nodes":[]},"pullRequests":{"nodes":[`+
				`{"number":1,"headRepository":{"nameWithOwner":"fork/repo"}},`+
				`{"number":2,"url":"https://github.com/acme/repo/pull/2","state":"OPEN","headRefOid":"head-a",`+
				`"headRepository":{"nameWithOwner":"acme/repo"},"reviewDecision":"APPROVED","mergeable":"MERGEABLE"}],`+
				`"pageInfo":{"hasNextPage":false}}}}}`)
		})
		defer closeServer()
		got, err := provider.Status(
			t.Context(),
			extensioncontract.ForgeStatusRequest{RemoteURLs: []string{"https://github.com/acme/repo"}, Branch: "topic"},
		)
		if err != nil || got.PRNumber == nil || *got.PRNumber != 2 || got.HeadSHA != "head-a" || got.Checks == nil ||
			got.Checks.State != "failing" ||
			got.Checks.Passed != 100 ||
			got.Checks.Failed != 1 ||
			got.Checks.Pending != 1 ||
			got.ReviewDecision != "approved" ||
			calls.Load() != 3 {
			t.Fatalf("observation=%#v %v calls=%d", got, err, calls.Load())
		}
	})
	t.Run("Should page contexts until every failure on a long PR is named", func(t *testing.T) {
		t.Parallel()
		var checkCalls atomic.Int32
		provider, closeServer := graphServer(t, func(query string, variables map[string]any) string {
			if !strings.Contains(query, "$oid") {
				return `{"data":{"repository":{"pullRequest":{}}}}`
			}
			checkCalls.Add(1)
			page, next := `[{"name":"early","conclusion":"FAILURE"}]`, `true,"endCursor":"more"`
			if variables["after"] != nil {
				page, next = `[{"name":"late","conclusion":"TIMED_OUT"},{"context":"status","state":"FAILURE"}]`, `false`
			}
			return `{"data":{"repository":{"object":{"oid":"head-a","statusCheckRollup":{"contexts":{"totalCount":249,` +
				`"checkRunCountsByState":[{"state":"SUCCESS","count":246},{"state":"FAILURE","count":2}],` +
				`"statusContextCountsByState":[{"state":"FAILURE","count":1}],"nodes":` + page +
				`,"pageInfo":{"hasNextPage":` + next + `}}}}}}}`
		})
		defer closeServer()
		got, err := provider.Status(t.Context(), graphTopicRequest())
		if err != nil || got.Checks == nil ||
			!slices.Equal(got.Checks.FailedNames, []string{"early", "late", "status"}) ||
			checkCalls.Load() != 2 {
			t.Fatalf("checks = %+v err = %v calls = %d", got.Checks, err, checkCalls.Load())
		}
	})
	t.Run("Should stop paging once its failures are named", func(t *testing.T) {
		t.Parallel()
		var checkCalls atomic.Int32
		provider, closeServer := graphServer(t, func(query string, _ map[string]any) string {
			if !strings.Contains(query, "$oid") {
				return `{"data":{"repository":{"pullRequest":{}}}}`
			}
			checkCalls.Add(1)
			return `{"data":{"repository":{"object":{"oid":"head-a","statusCheckRollup":{"contexts":{"totalCount":201,` +
				`"checkRunCountsByState":[{"state":"SUCCESS","count":200},{"state":"FAILURE","count":1}],` +
				`"statusContextCountsByState":[],"nodes":[{"name":"lint","conclusion":"FAILURE"}],` +
				`"pageInfo":{"hasNextPage":true,"endCursor":"more"}}}}}}}`
		})
		defer closeServer()
		got, err := provider.Status(t.Context(), graphTopicRequest())
		if err != nil || got.Checks == nil || checkCalls.Load() != 1 {
			t.Fatalf("checks = %+v err = %v calls = %d", got.Checks, err, checkCalls.Load())
		}
	})
	t.Run("Should leave out canceled checks only when a newer workflow run replaced them", func(t *testing.T) {
		t.Parallel()
		check := func(name, conclusion, event string, run int) string {
			return fmt.Sprintf(`{"name":%q,"conclusion":%q,"status":"COMPLETED","checkSuite":{"workflowRun":`+
				`{"event":%q,"runNumber":%d,"workflow":{"id":"ci"}}}}`, name, conclusion, event, run)
		}
		canceled := check("test", graphCheckCancelled, "pull_request", 1)
		for _, testCase := range []struct {
			name, conclusions string
			nodes             []string
			total             int
			detail            string
			want              extensioncontract.ForgeChecks
		}{
			{
				name:        "replaced run",
				conclusions: "SUCCESS", nodes: []string{canceled, check("test", "SUCCESS", "pull_request", 2)},
				want: extensioncontract.ForgeChecks{State: "passing", Passed: 1},
			},
			{
				name:        "failure in the newest run",
				conclusions: "FAILURE", nodes: []string{canceled, check("lint", "FAILURE", "pull_request", 2)},
				want: extensioncontract.ForgeChecks{State: "failing", Failed: 1, FailedNames: []string{"lint"}},
			},
			{
				name:        "canceled newest run",
				conclusions: "SUCCESS", nodes: []string{check("test", "SUCCESS", "pull_request", 0), canceled},
				want: extensioncontract.ForgeChecks{
					State: "failing", Passed: 1, Failed: 1, FailedNames: []string{"test"},
				},
			},
			{
				name:        "run of another event",
				conclusions: "SUCCESS",
				nodes: []string{
					check("test", graphCheckCancelled, "push", 1), check("test", "SUCCESS", "push", 2),
				},
				want: extensioncontract.ForgeChecks{
					State: "failing", Passed: 1, Failed: 1, FailedNames: []string{"test"},
				},
			},
			{
				name:        "more checks than the page limit",
				conclusions: "SUCCESS", nodes: []string{canceled, check("test", "SUCCESS", "pull_request", 2)}, total: 600,
				want: extensioncontract.ForgeChecks{
					State: "failing", Passed: 599, Failed: 1, FailedNames: []string{"test"},
				},
			},
			{
				name:        "missing workflow endpoint",
				conclusions: "SUCCESS", nodes: []string{canceled, check("test", "SUCCESS", "pull_request", 2)},
				detail: "status:404",
				want: extensioncontract.ForgeChecks{
					State: "failing", Passed: 1, Failed: 1, FailedNames: []string{"test"},
				},
			},
			{
				name:        "token without access to workflow runs",
				conclusions: "SUCCESS", nodes: []string{canceled, check("test", "SUCCESS", "pull_request", 2)},
				detail: `{"data":{"repository":null},"errors":[{"type":"FORBIDDEN"}]}`,
				want: extensioncontract.ForgeChecks{
					State: "failing", Passed: 1, Failed: 1, FailedNames: []string{"test"},
				},
			},
		} {
			t.Run("Should retain the correct counts for "+testCase.name, func(t *testing.T) {
				provider, closeServer := graphServer(t, func(query string, _ map[string]any) string {
					if !strings.Contains(query, "$oid") {
						return `{"data":{"repository":{"pullRequest":{}}}}`
					}
					if testCase.detail != "" && strings.Contains(query, "workflowRun") {
						return testCase.detail
					}
					total := max(testCase.total, len(testCase.nodes))
					return fmt.Sprintf(
						`{"data":{"repository":{"object":{"oid":"head-a","statusCheckRollup":{"contexts":{`+
							`"totalCount":%d,"checkRunCountsByState":[{"state":%q,"count":%d},{"state":%q,"count":1}],`+
							`"statusContextCountsByState":[],"nodes":[%s],"pageInfo":{"hasNextPage":%t,"endCursor":"more"}}}}}}}`,
						total,
						testCase.conclusions,
						total-1,
						graphCheckCancelled,
						strings.Join(testCase.nodes, ","),
						total > len(testCase.nodes),
					)
				})
				defer closeServer()
				got, err := provider.Status(t.Context(), graphTopicRequest())
				if err != nil || got.Checks == nil {
					t.Fatalf("%s: checks = %+v err = %v", testCase.name, got.Checks, err)
				}
				if got.Checks.State != testCase.want.State || got.Checks.Passed != testCase.want.Passed ||
					got.Checks.Failed != testCase.want.Failed || got.Checks.Pending != 0 ||
					!slices.Equal(got.Checks.FailedNames, testCase.want.FailedNames) {
					t.Fatalf("%s: checks = %+v, want %+v", testCase.name, *got.Checks, testCase.want)
				}
			})
		}
	})
	t.Run("Should map submitted reviews and unresolved threads", func(t *testing.T) {
		t.Parallel()
		provider, closeServer := graphServer(t, func(query string, variables map[string]any) string {
			if strings.Contains(query, "$oid") {
				return emptyGraphChecks
			}
			if variables["number"] != float64(2) {
				t.Errorf("number = %v", variables["number"])
			}
			threads := `{"nodes":[{"id":"t2","isResolved":false}],"pageInfo":{"hasPreviousPage":true,"startCursor":"p2"}}`
			if variables["before"] != nil {
				threads = `{"nodes":[{"id":"t0","isResolved":true},{"id":"t1","isResolved":false,"comments":{"nodes":[{"originalCommit":{"oid":"head-old"}}]}}],"pageInfo":{"hasPreviousPage":false}}`
			}
			return `{"data":{"repository":{"pullRequest":{"reviews":{"nodes":[` +
				`{"id":"r1","state":"CHANGES_REQUESTED","submittedAt":"2026-11-02T17:09:56Z","author":{"__typename":"Bot","login":"reviewer[bot]"},"commit":{"oid":"head-a"}},` +
				`{"id":"r2","state":"COMMENTED","submittedAt":"2026-11-02T17:10:00Z","author":{"__typename":"User","login":"someone"},"commit":{"oid":"head-old"}},` +
				`{"id":"r3","state":"APPROVED","submittedAt":"2026-11-02T17:11:00Z","author":null,"commit":null},` +
				`{"id":"r4","state":"PENDING","author":{"__typename":"User","login":"viewer"}}` +
				`],"pageInfo":{"hasPreviousPage":false}},"reviewThreads":` + threads + `}}}}`
		})
		defer closeServer()
		got, err := provider.Status(t.Context(), graphTopicRequest())
		if err != nil || got.Reviews == nil || got.Reviews.UnresolvedThreads != 2 || got.Reviews.Truncated ||
			len(got.Reviews.Items) != 3 {
			t.Fatalf("reviews = %+v err = %v", got.Reviews, err)
		}
		first := got.Reviews.Items[0]
		if first.ID != "r1" || first.State != extensioncontract.ForgeReviewChangesRequested || !first.IsBot ||
			first.Author != "reviewer[bot]" || first.Commit != "head-a" || first.SubmittedAt == nil {
			t.Fatalf("first review = %+v", first)
		}
		if ghost := got.Reviews.Items[2]; ghost.Author != "" || ghost.IsBot || ghost.Commit != "" {
			t.Fatalf("authorless review = %+v", ghost)
		}
		wantThreads := []extensioncontract.ForgeReviewThread{{ID: "t1", Commit: "head-old"}, {ID: "t2"}}
		if !slices.Equal(got.Reviews.Threads, wantThreads) {
			t.Fatalf("threads = %+v", got.Reviews.Threads)
		}
		sdk := forgeStatusSDKResponse(got)
		if sdk.Reviews == nil || sdk.Reviews.UnresolvedThreads != 2 || len(sdk.Reviews.Items) != 3 ||
			sdk.Reviews.Items[0].ID != "r1" || sdk.Reviews.Threads[0].Commit != "head-old" {
			t.Fatalf("SDK reviews = %+v", sdk.Reviews)
		}
	})
	t.Run("Should flag reviews it could not read whole", func(t *testing.T) {
		t.Parallel()
		provider, closeServer := graphServer(t, func(query string, _ map[string]any) string {
			if strings.Contains(query, "$oid") {
				return emptyGraphChecks
			}
			return `{"data":{"repository":{"pullRequest":{"reviews":{"nodes":[],"pageInfo":{"hasPreviousPage":false}},` +
				`"reviewThreads":{"nodes":[{"id":"t1","isResolved":false}],"pageInfo":{"hasPreviousPage":true,"startCursor":"more"}}}}}}`
		})
		defer closeServer()
		got, err := provider.Status(t.Context(), graphTopicRequest())
		if err != nil || got.Reviews == nil || !got.Reviews.Truncated ||
			got.Reviews.UnresolvedThreads != maxReviewThreadPages {
			t.Fatalf("reviews = %+v err = %v", got.Reviews, err)
		}
	})
	t.Run("Should flag threads it cannot page past", func(t *testing.T) {
		t.Parallel()
		provider, closeServer := graphServer(t, func(query string, _ map[string]any) string {
			if strings.Contains(query, "$oid") {
				return emptyGraphChecks
			}
			return `{"data":{"repository":{"pullRequest":{"reviews":{"nodes":[],"pageInfo":{"hasPreviousPage":false}},` +
				`"reviewThreads":{"nodes":[{"id":"t1","isResolved":false}],"pageInfo":{"hasPreviousPage":true,"startCursor":""}}}}}}`
		})
		defer closeServer()
		got, err := provider.Status(t.Context(), graphTopicRequest())
		if err != nil || got.Reviews == nil || !got.Reviews.Truncated || got.Reviews.UnresolvedThreads != 1 {
			t.Fatalf("reviews = %+v err = %v", got.Reviews, err)
		}
	})
	t.Run("Should keep serving checks when review activity cannot be read", func(t *testing.T) {
		t.Parallel()
		provider, closeServer := graphServer(t, func(query string, _ map[string]any) string {
			if strings.Contains(query, "$oid") {
				return emptyGraphChecks
			}
			return `{"errors":[{"type":"FORBIDDEN"}]}`
		})
		defer closeServer()
		got, err := provider.Status(t.Context(), graphTopicRequest())
		if err != nil || got.Cause != "" || got.Checks == nil || got.Reviews != nil {
			t.Fatalf("status = %+v err = %v", got, err)
		}
		if forgeStatusSDKResponse(got).Reviews != nil || got.ReviewsUnavailable {
			t.Fatalf("a refused query read as observable or as a failure: %+v", got)
		}
	})
	for _, testCase := range []struct {
		name, response string
		unavailable    bool
	}{
		{"Should mark reviews unavailable on a server error", "status:503", true},
		{"Should mark reviews unavailable on a transient GraphQL error", `{"errors":[{"type":"SERVICE_UNAVAILABLE"}]}`, true},
		{"Should mark reviews unavailable on an undecodable response", `not json`, true},
		{"Should mark reviews unavailable on an untyped execution error", `{"errors":[{"message":"Something went wrong"}]}`, true},
		{"Should report no capability when the endpoint is missing", "status:404", false},
		{"Should keep checks when the server does not implement reviews", "status:501", false},
		{"Should report no capability when the schema lacks the field", `{"errors":[{"extensions":{"code":"undefinedField"},"message":"Field 'x' doesn't exist on type 'y'"}]}`, false},
		{"Should report no capability when the query is forbidden", `{"errors":[{"type":"FORBIDDEN"}]}`, false},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			provider, closeServer := graphServer(t, func(query string, _ map[string]any) string {
				if strings.Contains(query, "$oid") {
					return emptyGraphChecks
				}
				return testCase.response
			})
			defer closeServer()
			got, err := provider.Status(t.Context(), graphTopicRequest())
			if err != nil || got.Cause != "" || got.PRNumber == nil || *got.PRNumber != 2 ||
				got.HeadSHA != "head-a" || got.Checks == nil || got.Reviews != nil ||
				got.ReviewsUnavailable != testCase.unavailable {
				t.Fatalf("status = %+v err = %v", got, err)
			}
			if forgeStatusSDKResponse(got).ReviewsUnavailable != testCase.unavailable {
				t.Fatal("the SDK response lost the failed read")
			}
		})
	}
	t.Run("Should mark reviews unavailable when the connection dies", func(t *testing.T) {
		t.Parallel()
		provider, closeServer := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
			var input struct{ Query string }
			if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
				t.Error(err)
				return
			}
			switch {
			case strings.Contains(input.Query, "$branch"):
				writeGraphBody(t, w, graphOpenPull)
			case strings.Contains(input.Query, "$oid"):
				writeGraphBody(t, w, emptyGraphChecks)
			default:
				panic(http.ErrAbortHandler)
			}
		})
		defer closeServer()
		got, err := provider.Status(t.Context(), graphTopicRequest())
		if err != nil || !got.ReviewsUnavailable || got.Checks == nil {
			t.Fatalf("status = %+v err = %v", got, err)
		}
	})
	t.Run("Should keep the newest threads and the full count past the contract bound", func(t *testing.T) {
		t.Parallel()
		reviews := &extensioncontract.ForgeReviews{UnresolvedThreads: extensioncontract.MaxForgeThreads + 5}
		for i := range extensioncontract.MaxForgeThreads + 5 {
			reviews.Threads = append(reviews.Threads, extensioncontract.ForgeReviewThread{ID: strconv.Itoa(i)})
		}
		bounded := boundGraphThreads(reviews)
		if len(bounded.Threads) != extensioncontract.MaxForgeThreads || !bounded.Truncated ||
			bounded.UnresolvedThreads != extensioncontract.MaxForgeThreads+5 || bounded.Threads[0].ID != "5" {
			t.Fatalf("bounded = %d threads, truncated %v", len(bounded.Threads), bounded.Truncated)
		}
	})
	t.Run("Should let a rate limit on reviews apply to the whole read", func(t *testing.T) {
		t.Parallel()
		provider, closeServer := graphServer(t, func(query string, _ map[string]any) string {
			if strings.Contains(query, "$oid") {
				return emptyGraphChecks
			}
			return `{"errors":[{"type":"RATE_LIMITED"}]}`
		})
		defer closeServer()
		got, err := provider.Status(t.Context(), graphTopicRequest())
		if err != nil || got.Cause != extensioncontract.ForgeCauseRateLimited {
			t.Fatalf("status = %+v err = %v", got, err)
		}
	})
	t.Run("Should not read reviews of a pull request that ended", func(t *testing.T) {
		t.Parallel()
		var reviewCalls atomic.Int32
		provider, closeServer := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
			var input struct{ Query string }
			if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
				t.Error(err)
				return
			}
			body := `{"data":{"repository":{"pullRequests":{"nodes":[]},"terminalPullRequests":{"nodes":[{"number":2,"url":"https://github.com/acme/repo/pull/2","state":"MERGED","merged":true,"headRefOid":"head-a","headRepository":{"nameWithOwner":"acme/repo"}}],"pageInfo":{"hasNextPage":false}}}}}`
			switch {
			case strings.Contains(input.Query, "$oid"):
				body = emptyGraphChecks
			case strings.Contains(input.Query, "$number"):
				reviewCalls.Add(1)
			}
			if _, err := w.Write([]byte(body)); err != nil {
				t.Error(err)
			}
		})
		defer closeServer()
		got, err := provider.Status(t.Context(), graphTopicRequest())
		if err != nil || got.PRState == nil || *got.PRState != "merged" || reviewCalls.Load() != 0 {
			t.Fatalf("status = %+v err = %v review calls = %d", got, err, reviewCalls.Load())
		}
	})
	t.Run("Should bound candidate pages without confirming an incomplete population", func(t *testing.T) {
		t.Parallel()
		var calls atomic.Int32
		provider, closeServer := testProvider(t, func(w http.ResponseWriter, _ *http.Request) {
			calls.Add(1)
			writeGraphBody(
				t,
				w,
				`{"data":{"repository":{"terminalPullRequests":{"nodes":[]},"pullRequests":{"nodes":[{"number":1,"headRepository":{"nameWithOwner":"fork/repo"}}],"pageInfo":{"hasNextPage":true,"endCursor":"next"}}}}}`,
			)
		})
		defer closeServer()
		got, err := provider.Status(
			t.Context(),
			extensioncontract.ForgeStatusRequest{RemoteURLs: []string{"https://github.com/acme/repo"}, Branch: "topic"},
		)
		if err != nil || got.PRNumber != nil || got.Selection != "incomplete" || calls.Load() != 2 {
			t.Fatalf("bounded=%#v %v calls=%d", got, err, calls.Load())
		}
	})
	t.Run("Should reject checks returned for another head", func(t *testing.T) {
		t.Parallel()
		provider, closeServer := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
			var input struct{ Query string }
			if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
				t.Error(err)
				return
			}
			if strings.Contains(input.Query, "$oid") {
				_, _ = w.Write([]byte(`{"data":{"repository":{"object":{"oid":"head-b"}}}}`))
				return
			}
			_, _ = w.Write(
				[]byte(
					`{"data":{"repository":{"terminalPullRequests":{"nodes":[]},"pullRequests":{"nodes":[{"number":2,"state":"OPEN","headRefOid":"head-a","headRepository":{"nameWithOwner":"acme/repo"}}],"pageInfo":{"hasNextPage":false}}}}}`,
				),
			)
		})
		defer closeServer()
		_, err := provider.Status(
			t.Context(),
			extensioncontract.ForgeStatusRequest{RemoteURLs: []string{"https://github.com/acme/repo"}, Branch: "topic"},
		)
		if err == nil {
			t.Fatal("mismatched checks accepted")
		}
	})
	for _, testCase := range []struct {
		name   string
		status int
	}{
		{"Should retain the HTTP rate limit reset without retrying", http.StatusForbidden},
		{"Should retain the GraphQL rate limit reset without retrying", http.StatusOK},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			var calls atomic.Int32
			provider, closeServer := testProvider(t, func(w http.ResponseWriter, _ *http.Request) {
				calls.Add(1)
				w.Header().Set("X-RateLimit-Remaining", "0")
				w.Header().Set("X-RateLimit-Reset", "1800000000")
				w.WriteHeader(testCase.status)
				if testCase.status == http.StatusOK {
					if _, err := w.Write([]byte(`{"errors":[{"type":"RATE_LIMITED"}]}`)); err != nil {
						t.Error(err)
					}
				}
			})
			defer closeServer()
			got, err := provider.Status(
				t.Context(),
				extensioncontract.ForgeStatusRequest{
					RemoteURLs: []string{"https://github.com/acme/repo"},
					Branch:     "topic",
				},
			)
			if err != nil || got.Cause != extensioncontract.ForgeCauseRateLimited || got.RetryAfter == nil ||
				got.RetryAfter.Unix() != 1800000000 ||
				calls.Load() != 1 {
				t.Fatalf("rate limit=%#v %v", got, err)
			}
		})
	}
}

func TestParseRepository(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct {
		name string
		url  string
		ok   bool
	}{
		{name: "HTTPS", url: "https://github.com/acme/repo.git", ok: true},
		{name: "SSH", url: "git@github.com:acme/repo.git", ok: true},
		{name: "uppercase HTTPS host", url: "https://GITHUB.COM/acme/repo.git", ok: true},
		{name: "uppercase SSH host", url: "git@GITHUB.COM:acme/repo.git", ok: true},
		{name: "SSH URL", url: "ssh://git@github.com/acme/repo.git", ok: true},
		{name: "file URL", url: "file://github.com/acme/repo.git", ok: false},
		{name: "dot owner", url: "https://github.com/../repo.git", ok: false},
		{name: "encoded path", url: "https://github.com/acme%2Frepo.git", ok: false},
		{name: "enterprise host", url: "https://github.mycompany.com/acme/repo.git", ok: false},
		{name: "non GitHub remote", url: "https://gitlab.com/acme/repo.git", ok: false},
	} {
		t.Run("Should classify "+testCase.name, func(t *testing.T) {
			t.Parallel()
			repository, ok := parseRepository(testCase.url)
			if ok != testCase.ok {
				t.Fatalf("parseRepository(%q) = %#v, %t", testCase.url, repository, ok)
			}
			if ok && (repository.owner != "acme" || repository.name != "repo" ||
				repository.url != "https://github.com/acme/repo") {
				t.Fatalf("parseRepository(%q) = %#v", testCase.url, repository)
			}
		})
	}
}

func testProvider(t *testing.T, handler http.HandlerFunc) (*Provider, func()) {
	t.Helper()
	server := httptest.NewServer(handler)
	provider := newProvider()
	provider.credentials = credentialResolver{
		getenv:   func(string) string { return "secret" },
		lookPath: func(string) (string, error) { return "", exec.ErrNotFound },
		runGH:    func(context.Context, string) ([]byte, error) { return nil, errors.New("unexpected gh call") },
	}
	provider.api = githubClient{baseURL: server.URL, client: server.Client()}
	provider.now = func() time.Time { return time.Date(2026, time.August, 12, 12, 0, 0, 0, time.UTC) }
	return provider, func() { provider.closeBatches(); server.Close() }
}

func createRequest() extensioncontract.ForgePRCreateRequest {
	return extensioncontract.ForgePRCreateRequest{
		RemoteURLs: []string{"https://github.com/acme/repo.git"}, Head: "feature/exit", Base: "main",
		Title: "Exit worktree", Body: "Ready", Draft: true,
	}
}

func writeJSON(t *testing.T, w http.ResponseWriter, status int, value any) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil && !strings.Contains(err.Error(), "closed") {
		t.Errorf("encode response: %v", err)
	}
}

// Invariants: issue delivery advances only through the consumed batch; GitHub I/O stays in the provider.
func TestProviderIssues(t *testing.T) {
	t.Parallel()
	t.Run("Should bound titles and count deterministic attribute overflow", func(t *testing.T) {
		t.Parallel()
		issue := graphIssue{Number: 1, Title: strings.Repeat("界", 256), Body: strings.Repeat("界", 450)}
		for i := range 15 {
			issue.ClosedByPullRequestsReferences.Nodes = append(
				issue.ClosedByPullRequestsReferences.Nodes,
				issuePull{
					Number: i + 1,
					Title:  strings.Repeat("界", 200),
					URL:    fmt.Sprintf("https://example.com/pr/%d", i),
					State:  "OPEN",
				},
			)
		}
		for range 100 {
			issue.Labels.Nodes = append(issue.Labels.Nodes, struct{ Name string }{Name: strings.Repeat("label", 50)})
		}
		var first []byte
		for range 2 {
			result, err := issueBatch(
				[]graphIssue{issue},
				issuesParams{},
				repository{owner: "a", name: "b"},
				issuesState{},
				compozysdk.HeartbeatSourceLimits{MaxItems: 20, MaxSummaryBytes: 8192},
			)
			if err != nil || len(result.Items) != 1 {
				t.Fatalf("result=%+v err=%v", result, err)
			}
			item := result.Items[0]
			if utf8.RuneCountInString(item.Title) != 200 || len(item.Attributes) > 2048 {
				t.Fatalf("item=%+v", item)
			}
			var attrs struct {
				Omitted int `json:"omitted"`
			}
			if err := json.Unmarshal(item.Attributes, &attrs); err != nil || attrs.Omitted == 0 {
				t.Fatalf("attrs=%s err=%v", item.Attributes, err)
			}
			var canonical map[string]any
			if err := json.Unmarshal(item.Attributes, &canonical); err != nil {
				t.Fatal(err)
			}
			data, err := json.Marshal(canonical)
			if err != nil {
				t.Fatal(err)
			}
			if first != nil && !slices.Equal(data, first) {
				t.Fatal("nondeterministic overflow")
			}
			first = data
		}
	})
	t.Run("Should baseline without delivering old issues UT050", func(t *testing.T) {
		t.Parallel()
		provider := issueTestProvider(t, []map[string]any{issueFixture(1201), issueFixture(1202)}, http.StatusOK)
		result, err := provider.pollIssues(t.Context(), issueRequest("", `{"repo":"compozy/compozy"}`))
		if err != nil || len(result.Items) != 0 ||
			string(result.State) != `{"max_number":1202,"since":"2026-08-12T12:00:00Z"}` {
			t.Fatalf("result=%+v err=%v", result, err)
		}
	})
	t.Run("Should deliver issue fields and bounded Unicode excerpt UT051", func(t *testing.T) {
		t.Parallel()
		issue := issueFixture(1201)
		issue["body"] = strings.Repeat("界", 450)
		provider := issueTestProvider(t, []map[string]any{issue}, http.StatusOK)
		result, err := provider.pollIssues(
			t.Context(),
			issueRequest(`{"max_number":1200}`, `{"repo":"compozy/compozy"}`),
		)
		if err != nil || len(result.Items) != 1 {
			t.Fatalf("result=%+v err=%v", result, err)
		}
		data, err := json.Marshal(result)
		if err != nil {
			t.Fatal(err)
		}
		var validated source.Result
		if err := json.Unmarshal(data, &validated); err != nil {
			t.Fatal(err)
		}
		if err := source.ValidateResult(validated, source.Limits{MaxItems: 20, MaxStateBytes: 16384}); err != nil {
			t.Fatal(err)
		}
		item := result.Items[0]
		var attrs struct {
			Author      string
			Labels      []string
			BodyExcerpt string `json:"body_excerpt"`
		}
		if err := json.Unmarshal(item.Attributes, &attrs); err != nil {
			t.Fatal(err)
		}
		if item.Key != "compozy/compozy#1201" || item.Title != "Issue 1201" ||
			item.URL != "https://github.com/compozy/compozy/issues/1201" ||
			attrs.Author != "pedro" ||
			!slices.Equal(attrs.Labels, []string{"bug"}) ||
			len([]rune(attrs.BodyExcerpt)) != 400 ||
			len(item.Summary) > 1024 || !utf8.ValidString(item.Summary) ||
			string(result.State) != `{"max_number":1201,"since":"2026-08-12T12:00:00Z"}` {
			t.Fatalf("item=%+v attrs=%+v state=%s", item, attrs, result.State)
		}
	})
	t.Run("Should combine closing and cross references from open PRs UT052", func(t *testing.T) {
		t.Parallel()
		issue := issueFixture(1201)
		open := map[string]any{
			"__typename": "PullRequest",
			"number":     1203,
			"url":        "https://github.com/compozy/compozy/pull/1203",
			"state":      "OPEN",
		}
		closed := map[string]any{"number": 1204, "url": "closed", "state": "CLOSED"}
		cross := map[string]any{"__typename": "PullRequest", "number": 1205, "url": "cross", "state": "OPEN"}
		issue["closedByPullRequestsReferences"] = map[string]any{"nodes": []any{open, closed}}
		issue["timelineItems"] = map[string]any{
			"nodes": []any{
				map[string]any{"source": open},
				map[string]any{"source": cross},
				map[string]any{"source": closed},
			},
		}
		provider := issueTestProvider(t, []map[string]any{issue}, http.StatusOK)
		result, err := provider.pollIssues(
			t.Context(),
			issueRequest(`{"max_number":1200}`, `{"repo":"compozy/compozy"}`),
		)
		if err != nil || len(result.Items) != 1 {
			t.Fatalf("result=%+v err=%v", result, err)
		}
		var attrs struct {
			PRs []linkedIssuePR `json:"linked_open_prs"`
		}
		if err := json.Unmarshal(result.Items[0].Attributes, &attrs); err != nil {
			t.Fatal(err)
		}
		if len(attrs.PRs) != 2 || attrs.PRs[0].Number != 1203 || !attrs.PRs[0].Closes || attrs.PRs[1].Number != 1205 ||
			attrs.PRs[1].Closes {
			t.Fatalf("PRs=%+v", attrs.PRs)
		}
	})
	t.Run("Should drain oldest first without losing remaining issues UT053", func(t *testing.T) {
		t.Parallel()
		issues := make([]map[string]any, 0, 30)
		for n := 1230; n > 1200; n-- {
			issues = append(issues, issueFixture(n))
		}
		provider := issueTestProvider(t, issues, http.StatusOK)
		req := issueRequest(`{"max_number":1200}`, `{"repo":"compozy/compozy"}`)
		first, err := provider.pollIssues(t.Context(), req)
		if err != nil || len(first.Items) != 20 || !first.More || first.Items[0].Key != "compozy/compozy#1201" ||
			string(
				first.State,
			) != `{"max_number":1220,"drain_started":"2026-08-12T12:00:00Z","scan_floor":1200,"page_max":1220}` {
			t.Fatalf("first=%+v err=%v", first, err)
		}
		req.State = first.State
		second, err := provider.pollIssues(t.Context(), req)
		if err != nil || len(second.Items) != 10 || second.More || second.Items[0].Key != "compozy/compozy#1221" ||
			string(second.State) != `{"max_number":1230,"since":"2026-08-12T12:00:00Z"}` {
			t.Fatalf("second=%+v err=%v", second, err)
		}
		req.State = second.State
		last, err := provider.pollIssues(t.Context(), req)
		if err != nil || len(last.Items) != 0 || string(last.State) != string(second.State) {
			t.Fatalf("last=%+v err=%v", last, err)
		}
	})
	t.Run("Should filter labels and exclude pull requests UT055", func(t *testing.T) {
		t.Parallel()
		excluded := issueFixture(1202)
		excluded["labels"] = map[string]any{"nodes": []any{map[string]string{"name": "wontfix"}}}
		pr := issueFixture(1203)
		pr["__typename"] = "PullRequest"
		provider := issueTestProvider(t, []map[string]any{pr, excluded, issueFixture(1201)}, http.StatusOK)
		result, err := provider.pollIssues(
			t.Context(),
			issueRequest(
				`{"max_number":1200}`,
				`{"repo":"compozy/compozy","labels":["BUG"],"exclude_labels":["wontfix"]}`,
			),
		)
		if err != nil || len(result.Items) != 1 || result.Items[0].Key != "compozy/compozy#1201" ||
			string(result.State) != `{"max_number":1202,"since":"2026-08-12T12:00:00Z"}` {
			t.Fatalf("result=%+v err=%v", result, err)
		}
	})
	t.Run("Should backfill within the first window across batches UT057", func(t *testing.T) {
		t.Parallel()
		old := issueFixture(1200)
		old["createdAt"] = "2026-08-10T00:00:00Z"
		provider := issueTestProvider(t, []map[string]any{issueFixture(1202), issueFixture(1201), old}, http.StatusOK)
		req := issueRequest("", `{"repo":"compozy/compozy","backfill":"24h"}`)
		req.Limits.MaxItems = 1
		first, err := provider.pollIssues(t.Context(), req)
		if err != nil || len(first.Items) != 1 || !first.More ||
			string(
				first.State,
			) != `{"max_number":1201,"backfill_since":"2026-08-11T12:00:00Z","drain_started":"2026-08-12T12:00:00Z","scan_floor":0,"page_max":1201}` {
			t.Fatalf("first=%+v err=%v", first, err)
		}
		req.State = first.State
		second, err := provider.pollIssues(t.Context(), req)
		if err != nil || len(second.Items) != 1 || second.More ||
			string(second.State) != `{"max_number":1202,"since":"2026-08-12T12:00:00Z"}` {
			t.Fatalf("second=%+v err=%v", second, err)
		}
	})
}

func TestProviderIssuesAssigneeFilters(t *testing.T) {
	t.Parallel()
	otherLabel := issueFixture(1204, "alex")
	otherLabel["labels"] = map[string]any{"nodes": []any{map[string]string{"name": "enhancement"}}}
	issues := []map[string]any{
		issueFixture(1201, "Alex"),
		issueFixture(1202, "SomeoneElse", "alex", "TriageBot"),
		issueFixture(1203),
		otherLabel,
	}
	for _, tc := range []struct {
		name     string
		filters  string
		backfill bool
		wantKeys []string
	}{
		{
			name:     "Should find a login anywhere in the assignee list regardless of case",
			filters:  `"assignee":"ALEX"`,
			wantKeys: []string{"compozy/compozy#1201", "compozy/compozy#1202", "compozy/compozy#1204"},
		},
		{
			name:     "Should deliver only unassigned issues in the backfill window",
			filters:  `"assignee":"none","backfill":"24h"`,
			backfill: true,
			wantKeys: []string{"compozy/compozy#1203"},
		},
		{
			name:     "Should exclude a matching co-assignee regardless of case",
			filters:  `"exclude_assignee":"triagebot"`,
			wantKeys: []string{"compozy/compozy#1201", "compozy/compozy#1203", "compozy/compozy#1204"},
		},
		{
			name:     "Should require the assignee and label while vetoing an excluded co-assignee",
			filters:  `"assignee":"alex","exclude_assignee":"triagebot","labels":["bug"]`,
			wantKeys: []string{"compozy/compozy#1201"},
		},
		{
			name:    "Should reject every issue when the same login is included and excluded",
			filters: `"assignee":"Alex","exclude_assignee":"alex"`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			state := `{"max_number":1200}`
			if tc.backfill {
				state = ""
			}
			req := issueRequest(state, `{"repo":"compozy/compozy",`+tc.filters+`}`)
			req.Now = time.Date(2026, time.August, 12, 12, 0, 0, 0, time.UTC)
			provider := issueTestProvider(t, issues, http.StatusOK)
			result, err := provider.pollIssues(t.Context(), req)
			if err != nil {
				t.Fatal(err)
			}
			keys := make([]string, 0, len(result.Items))
			for _, item := range result.Items {
				keys = append(keys, item.Key)
			}
			if !slices.Equal(keys, tc.wantKeys) || result.More ||
				string(result.State) != `{"max_number":1204,"since":"2026-08-12T12:00:00Z"}` {
				t.Fatalf("keys=%v want=%v state=%s more=%v", keys, tc.wantKeys, result.State, result.More)
			}
		})
	}
}

func TestProviderIssuesErrors(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		status int
		absent bool
		code   string
	}{
		{"Should report missing credentials UT054", 200, true, "source_credential_absent"},
		{"Should report expired credentials UT054", 401, false, "source_credential_expired"},
		{"Should report secondary rate limits UT054", 403, false, "source_rate_limited"},
		{"Should report exhausted rate limits UT054", 429, false, "source_rate_limited"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			provider := issueTestProvider(t, nil, tc.status)
			if tc.absent {
				provider.credentials.getenv = func(string) string { return "" }
			}
			_, err := provider.pollIssues(t.Context(), issueRequest("", `{"repo":"compozy/compozy"}`))
			rpc, ok := errors.AsType[*compozysdk.RPCError](err)
			if !ok || !strings.Contains(string(rpc.Data), tc.code) ||
				(tc.absent && !strings.Contains(rpc.Message, "gh auth login")) {
				t.Fatalf("error=%+v", err)
			}
		})
	}
	for _, tc := range []struct {
		name  string
		limit int
	}{
		{"Should reject a zero body concurrency limit", 0},
		{"Should reject a body concurrency above the number of issue pairs in a page", 26},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			req := issueRequest("", fmt.Sprintf(`{"repo":"compozy/compozy","body_concurrency":%d}`, tc.limit))
			_, _, err := resolveIssuesParams(t.Context(), req)
			rpc, ok := errors.AsType[*compozysdk.RPCError](err)
			if !ok || !strings.Contains(string(rpc.Data), "source_params_invalid") {
				t.Fatalf("error = %v", err)
			}
		})
	}
	t.Run("Should name the issue if a body read is canceled before the request", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		provider := &Provider{}
		err := provider.readIssueBodies(
			ctx,
			repository{},
			"",
			[]graphIssue{{Number: 42}},
			issuesParams{BodyConcurrency: 1},
			1,
		)
		if !errors.Is(err, context.Canceled) || !strings.Contains(err.Error(), "#42") {
			t.Fatalf("error = %v", err)
		}
	})
	for _, tc := range []struct {
		name   string
		status int
		code   string
	}{
		{"Should retain the body request rate limit classification", http.StatusTooManyRequests, "source_rate_limited"},
		{"Should retain the body request credential classification", http.StatusUnauthorized, "source_credential_expired"},
		{"Should identify the failed issue pair", http.StatusInternalServerError, ""},
		{"Should identify a missing body in a pair", http.StatusOK, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			provider, closeServer := issueServer(t, func(w http.ResponseWriter, r *http.Request) {
				var req struct{ Query string }
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					t.Error(err)
					return
				}
				status := http.StatusOK
				repo := map[string]any{}
				switch req.Query {
				case issuesQuery:
					nodes := []map[string]any{issueFixture(1201), issueFixture(1202)}
					for _, node := range nodes {
						delete(node, "body")
					}
					repo["issues"] = map[string]any{"nodes": nodes}
				case issueBodiesQuery:
					status = tc.status
					repo["first"] = issueFixture(1201)
				default:
					t.Error("unexpected query")
				}
				writeJSON(t, w, status, map[string]any{"data": map[string]any{"repository": repo}})
			})
			t.Cleanup(closeServer)
			req := issueRequest(`{"max_number":1200}`, `{"repo":"compozy/compozy"}`)
			result, err := provider.pollIssues(t.Context(), req)
			if err == nil || len(result.Items) > 0 || len(result.State) > 0 {
				t.Fatalf("result = %+v, error = %v", result, err)
			}
			if tc.code != "" {
				rpc, ok := errors.AsType[*compozysdk.RPCError](err)
				if !ok || !strings.Contains(string(rpc.Data), tc.code) {
					t.Fatalf("error = %v", err)
				}
			} else if !strings.Contains(err.Error(), "#1202") || (tc.status != http.StatusOK && !strings.Contains(err.Error(), "#1201")) {
				t.Fatalf("error = %v", err)
			}
		})
	}
	t.Run("Should require repo for a non GitHub origin UT056", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		for _, args := range [][]string{{"init", root}, {"-C", root, "remote", "add", "origin", "https://gitlab.com/acme/repo.git"}} {
			if out, err := exec.CommandContext(t.Context(), "git", args...).CombinedOutput(); err != nil {
				t.Fatalf("git: %s %v", out, err)
			}
		}
		req := issueRequest("", `{}`)
		req.Workspace.RootDir = root
		_, _, err := resolveIssuesParams(t.Context(), req)
		rpc, ok := errors.AsType[*compozysdk.RPCError](err)
		if !ok || !strings.Contains(string(rpc.Data), "source_params_invalid") ||
			!strings.Contains(rpc.Message, "set with.repo") {
			t.Fatalf("error=%+v", err)
		}
		if out, err := exec.CommandContext(t.Context(), "git", "-C", root, "remote", "set-url", "origin", "git@github.com:compozy/compozy.git").
			CombinedOutput(); err != nil {
			t.Fatalf("git: %s %v", out, err)
		}
		_, repo, err := resolveIssuesParams(t.Context(), req)
		if err != nil || repo.owner != "compozy" || repo.name != "compozy" {
			t.Fatalf("repo=%+v err=%v", repo, err)
		}
	})
}

func issueFixture(number int, assignees ...string) map[string]any {
	nodes := make([]map[string]string, 0, len(assignees))
	for _, login := range assignees {
		nodes = append(nodes, map[string]string{"login": login})
	}
	return map[string]any{
		"__typename": "Issue",
		"number":     number,
		"title":      fmt.Sprintf("Issue %d", number),
		"body":       "Details",
		"url":        fmt.Sprintf("https://github.com/compozy/compozy/issues/%d", number),
		"createdAt":  "2026-08-12T10:00:00Z",
		"author":     map[string]string{"login": "pedro"},
		"labels":     map[string]any{"nodes": []any{map[string]string{"name": "bug"}}},
		"assignees":  map[string]any{"nodes": nodes},
	}
}
func issueRequest(state, params string) compozysdk.HeartbeatSourceRequest {
	return compozysdk.HeartbeatSourceRequest{
		Version: 1,
		Kind:    "issues",
		Params:  []byte(params),
		State:   []byte(state),
		Limits:  compozysdk.HeartbeatSourceLimits{MaxItems: 20, MaxSummaryBytes: 8192},
	}
}
func issueServer(t *testing.T, handler http.HandlerFunc) (*Provider, func()) {
	t.Helper()
	return testProvider(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Date", "Wed, 12 Aug 2026 12:00:10 GMT")
		handler(w, r)
	})
}

func issueTestProvider(t *testing.T, issues []map[string]any, status int) *Provider {
	t.Helper()
	provider, closeServer := issueServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/graphql" || r.Header.Get("Authorization") != "Bearer secret" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL)
		}
		var query struct{ Query string }
		if err := json.NewDecoder(r.Body).Decode(&query); err != nil {
			t.Error(err)
		}
		if !strings.Contains(query.Query, "issues(states:OPEN") ||
			!strings.Contains(query.Query, "assignees(first:10){nodes{login}}") ||
			!strings.Contains(query.Query, "CROSS_REFERENCED_EVENT") {
			t.Errorf("unexpected query: %s", query.Query)
		}
		if status == http.StatusForbidden {
			w.Header().Set("X-RateLimit-Remaining", "0")
		}
		writeJSON(
			t,
			w,
			status,
			map[string]any{
				"data": map[string]any{
					"repository": map[string]any{
						"issues": map[string]any{"nodes": issues, "pageInfo": map[string]any{"hasNextPage": false}},
					},
				},
			},
		)
	})
	t.Cleanup(closeServer)
	return provider
}

func TestProviderIssuesPagination(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		params string
		limit  int32
	}{
		{"Should fetch four issue pairs concurrently and preserve delivery order", `{"repo":"compozy/compozy"}`, 4},
		{"Should honor a lower body concurrency limit", `{"repo":"compozy/compozy","body_concurrency":2}`, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var calls, active atomic.Int32
			firstWave := make(chan struct{})
			provider, closeServer := issueServer(t, func(w http.ResponseWriter, r *http.Request) {
				var req struct {
					Query     string
					Variables struct{ First, Second int }
				}
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					t.Error(err)
					return
				}
				repo := map[string]any{}
				switch req.Query {
				case issuesQuery:
					nodes := make([]map[string]any, 20)
					for i := range nodes {
						nodes[i] = issueFixture(1201 + i)
						delete(nodes[i], "body")
					}
					repo["issues"] = map[string]any{"nodes": nodes}
				case issueBodiesQuery:
					if n := active.Add(1); n > tc.limit {
						t.Errorf("received %d concurrent body requests", n)
					}
					if calls.Add(1) == tc.limit {
						close(firstWave)
					}
					select {
					case <-firstWave:
					case <-r.Context().Done():
						return
					}
					active.Add(-1)
					for name, number := range map[string]int{"first": req.Variables.First, "second": req.Variables.Second} {
						repo[name] = map[string]any{"number": number, "body": fmt.Sprintf("Details %d", number)}
					}
				default:
					t.Error("unexpected issue query")
				}
				writeJSON(t, w, http.StatusOK, map[string]any{"data": map[string]any{"repository": repo}})
			})
			t.Cleanup(closeServer)

			req := issueRequest(`{"max_number":1200}`, tc.params)
			result, err := provider.pollIssues(t.Context(), req)
			if err != nil || len(result.Items) != 20 || result.More || calls.Load() != 10 ||
				string(result.State) != `{"max_number":1220,"since":"2026-08-12T12:00:00Z"}` {
				t.Fatalf(
					"items = %d, calls = %d, state = %s, error = %v",
					len(result.Items),
					calls.Load(),
					result.State,
					err,
				)
			}
			for i, item := range result.Items {
				if item.Key != fmt.Sprintf("compozy/compozy#%d", 1201+i) ||
					item.Summary != fmt.Sprintf("Details %d", 1201+i) {
					t.Fatalf("issue %d = %+v", i, item)
				}
			}
		})
	}
	t.Run("Should skip old issues and request bodies only for the current batch", func(t *testing.T) {
		t.Parallel()
		var calls atomic.Int32
		provider, closeServer := issueServer(t, func(w http.ResponseWriter, r *http.Request) {
			var req struct {
				Query     string
				Variables struct {
					Since string
					First int
					Pair  bool
				}
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Error(err)
			}
			repo := map[string]any{}
			switch calls.Add(1) {
			case 1, 2:
				if !strings.Contains(req.Query, "filterBy:{since:$since}") || strings.Contains(req.Query, " body ") {
					t.Errorf("list query = %s", req.Query)
				}
				nodes := []map[string]any{issueFixture(1100)}
				if req.Variables.Since != "" {
					if req.Variables.Since != "2026-08-12T12:00:00Z" {
						t.Errorf("since = %s", req.Variables.Since)
					}
					nodes = []map[string]any{issueFixture(1201)}
					delete(nodes[0], "body")
				}
				repo["issues"] = map[string]any{"nodes": nodes}
			case 3:
				if req.Variables.First != 1201 || req.Variables.Pair {
					t.Errorf("body variables = %+v", req.Variables)
				}
				repo["first"] = map[string]any{"number": 1201, "body": "fresh"}
			default:
				t.Error("unexpected call")
			}
			writeJSON(t, w, http.StatusOK, map[string]any{"data": map[string]any{"repository": repo}})
		})
		t.Cleanup(closeServer)
		req := issueRequest(`{"max_number":1200}`, `{"repo":"compozy/compozy"}`)
		result, err := provider.pollIssues(t.Context(), req)
		if err != nil || result.More || len(result.Items) != 0 || calls.Load() != 1 {
			t.Fatalf("legacy drain = %+v, %v", result, err)
		}
		req.State = result.State
		result, err = provider.pollIssues(t.Context(), req)
		if err != nil || result.More || len(result.Items) != 1 || result.Items[0].Summary != "fresh" ||
			calls.Load() != 3 {
			t.Fatalf("filtered poll = %+v, %v", result, err)
		}
	})
	t.Run("Should keep the GitHub scan boundary across transferred issues and a fast daemon clock", func(t *testing.T) {
		t.Parallel()
		var calls atomic.Int32
		provider, closeServer := issueServer(t, func(w http.ResponseWriter, r *http.Request) {
			var req struct{ Variables struct{ After, Since string } }
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Error(err)
				return
			}
			n, next := 1204, "next"
			switch calls.Add(1) {
			case 1:
				w.Header().Set("Date", "Wed, 12 Aug 2026 12:00:00 GMT")
				if req.Variables.After != "" || req.Variables.Since != "" {
					t.Errorf("first page = %+v", req.Variables)
				}
			case 2:
				w.Header().Set("Date", "Wed, 12 Aug 2026 12:00:20 GMT")
				if req.Variables.After != "next" || req.Variables.Since != "" {
					t.Errorf("second page = %+v", req.Variables)
				}
				n, next = 1201, ""
			case 3:
				w.Header().Set("Date", "Wed, 12 Aug 2026 12:00:40 GMT")
				if req.Variables.After != "" || req.Variables.Since != "2026-08-12T11:59:50Z" {
					t.Errorf("next scan = %+v", req.Variables)
				}
				n, next = 1205, ""
			default:
				t.Error("unexpected page")
			}
			issue := issueFixture(n)
			if n == 1205 {
				issue["createdAt"] = "2026-08-12T12:00:10Z"
			}
			repo := map[string]any{
				"latest": map[string]any{"nodes": []any{map[string]int{"number": 1201}}},
				"issues": map[string]any{
					"nodes":    []map[string]any{issue},
					"pageInfo": map[string]any{"hasNextPage": next != "", "endCursor": next},
				},
			}
			writeJSON(t, w, http.StatusOK, map[string]any{"data": map[string]any{"repository": repo}})
		})
		t.Cleanup(closeServer)
		req := issueRequest(`{"max_number":1200}`, `{"repo":"compozy/compozy"}`)
		req.Now = time.Date(2026, time.August, 12, 12, 0, 30, 0, time.UTC)
		for i, n := range []int{1204, 1201, 1205} {
			result, err := provider.pollIssues(t.Context(), req)
			if err != nil || result.More != (i == 0) || len(result.Items) != 1 ||
				result.Items[0].Key != fmt.Sprintf("compozy/compozy#%d", n) {
				t.Fatalf("page %d = %+v, error = %v", i, result, err)
			}
			if i == 1 && string(result.State) != `{"max_number":1204,"since":"2026-08-12T11:59:50Z"}` {
				t.Fatalf("completed scan = %s", result.State)
			}
			req.State = result.State
			req.Now = req.Now.Add(20 * time.Second)
		}
	})
	t.Run("Should keep the old filter if the first page lacks a valid GitHub date", func(t *testing.T) {
		t.Parallel()
		provider, closeServer := issueServer(t, func(w http.ResponseWriter, r *http.Request) {
			var req struct{ Variables struct{ After string } }
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Error(err)
				return
			}
			more := req.Variables.After == ""
			if more {
				w.Header().Set("Date", "invalid")
			}
			issues := map[string]any{"pageInfo": map[string]any{"hasNextPage": more, "endCursor": "next"}}
			writeJSON(
				t,
				w,
				http.StatusOK,
				map[string]any{"data": map[string]any{"repository": map[string]any{"issues": issues}}},
			)
		})
		t.Cleanup(closeServer)
		const original = `{"max_number":1200,"since":"2026-08-12T09:00:00Z"}`
		req := issueRequest(original, `{"repo":"compozy/compozy"}`)
		first, err := provider.pollIssues(t.Context(), req)
		if err != nil || !first.More {
			t.Fatalf("first = %+v, error = %v", first, err)
		}
		req.State = first.State
		second, err := provider.pollIssues(t.Context(), req)
		if err != nil || second.More || string(second.State) != original {
			t.Fatalf("second = %+v, error = %v", second, err)
		}
	})
	t.Run("Should bound each poll and advance only through delivered oldest pages", func(t *testing.T) {
		t.Parallel()
		var calls atomic.Int32
		provider, closeServer := issueServer(t, func(w http.ResponseWriter, r *http.Request) {
			var request struct{ Variables struct{ After *string } }
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Error(err)
			}
			calls.Add(1)
			nodes := []map[string]any{issueFixture(1201), issueFixture(1202)}
			more, cursor := true, "page2"
			if request.Variables.After != nil {
				if *request.Variables.After != "page2" {
					t.Errorf("cursor=%s", *request.Variables.After)
				}
				nodes = []map[string]any{issueFixture(1203), issueFixture(1204)}
				more, cursor = false, ""
			}
			writeJSON(
				t,
				w,
				http.StatusOK,
				map[string]any{
					"data": map[string]any{
						"repository": map[string]any{
							"issues": map[string]any{
								"nodes":    nodes,
								"pageInfo": map[string]any{"hasNextPage": more, "endCursor": cursor},
							},
						},
					},
				},
			)
		})
		t.Cleanup(closeServer)
		req := issueRequest(`{"max_number":1200}`, `{"repo":"compozy/compozy"}`)
		req.Limits.MaxItems = 2
		req.Limits.MaxSummaryBytes = 3
		result, err := provider.pollIssues(t.Context(), req)
		if err != nil || calls.Load() != 1 || len(result.Items) != 2 || !result.More ||
			result.Items[0].Key != "compozy/compozy#1201" ||
			string(
				result.State,
			) != `{"max_number":1202,"cursor":"page2","drain_started":"2026-08-12T12:00:00Z","scan_floor":1200}` ||
			result.Items[0].Summary != "Det" ||
			result.Items[1].Summary != "" {
			t.Fatalf("result=%+v calls=%d err=%v", result, calls.Load(), err)
		}
		req.State = result.State
		result, err = provider.pollIssues(t.Context(), req)
		if err != nil || calls.Load() != 2 || result.More || len(result.Items) != 2 ||
			result.Items[0].Key != "compozy/compozy#1203" ||
			string(result.State) != `{"max_number":1204,"since":"2026-08-12T12:00:00Z"}` {
			t.Fatalf("result=%+v err=%v", result, err)
		}
	})
	t.Run("Should map GraphQL rate limits without accepting partial data", func(t *testing.T) {
		t.Parallel()
		provider, closeServer := issueServer(t, func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(t, w, http.StatusOK, map[string]any{"errors": []any{map[string]string{"type": "RATE_LIMITED"}}})
		})
		t.Cleanup(closeServer)
		_, err := provider.pollIssues(t.Context(), issueRequest(`{"max_number":1200}`, `{"repo":"compozy/compozy"}`))
		rpc, ok := errors.AsType[*compozysdk.RPCError](err)
		if !ok || !strings.Contains(string(rpc.Data), "source_rate_limited") {
			t.Fatalf("error=%v", err)
		}
	})
}
