package pluginsource

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/outboundpolicy"
	"github.com/compozy/compozy/internal/registry/github"
	"github.com/compozy/compozy/internal/registry/gitsrc"
)

func TestFetchGitHubMarketplace(t *testing.T) {
	t.Parallel()
	for _, location := range []string{"marketplace.json", ".claude-plugin/marketplace.json", ".agents/plugins/marketplace.json"} {
		t.Run("Should fetch "+location+" from the exact resolved commit", func(t *testing.T) {
			t.Parallel()
			commit := strings.Repeat("a", 40)
			calls := 0
			source := githubMarketplaceSource(t, func(request *http.Request) (*http.Response, error) {
				calls++
				if strings.Contains(request.URL.Path, "/commits/") {
					return marketplaceHTTPResponse(t, request, http.StatusOK, commit), nil
				}
				if request.URL.Query().Get("ref") != commit {
					t.Error("document request did not retain the resolved commit")
				}
				if request.URL.Path == "/repos/owner/repo/contents/"+location {
					return marketplaceHTTPResponse(t, request, http.StatusOK, `{"name":"team","plugins":[]}`), nil
				}
				return marketplaceHTTPResponse(t, request, http.StatusNotFound, "missing"), nil
			})
			doc, err := source.Fetch(t.Context())
			wantCalls := 2
			if location != "marketplace.json" {
				wantCalls = 3
				if location == codexDocumentPath {
					wantCalls = 4
				}
			}
			if err != nil || doc.Name != "team" || doc.Path != location || doc.SourceRef != "github:owner/repo" ||
				doc.ResolvedRef != "github:owner/repo@"+commit || calls != wantCalls {
				t.Fatalf("Fetch = %+v, %v, requests %d", doc, err, calls)
			}
		})
	}
	t.Run(
		"Should report checked locations without disguising malformed or oversized root documents",
		func(t *testing.T) {
			t.Parallel()
			for _, body := range []string{"missing", `{"plugins":`, strings.Repeat("x", MaxDocumentBytes+1)} {
				calls := 0
				source := githubMarketplaceSource(t, func(request *http.Request) (*http.Response, error) {
					calls++
					if strings.Contains(request.URL.Path, "/commits/") {
						return marketplaceHTTPResponse(t, request, http.StatusOK, strings.Repeat("a", 40)), nil
					}
					status := http.StatusOK
					if body == "missing" {
						status = http.StatusNotFound
					}
					return marketplaceHTTPResponse(t, request, status, body), nil
				})
				_, err := source.Fetch(t.Context())
				switch body {
				case "missing":
					missing, ok := errors.AsType[*NotMarketplaceError](err)
					if !ok || len(missing.Checked) != 3 || calls != 4 {
						t.Fatalf("missing documents = %v, requests %d", err, calls)
					}
				case `{"plugins":`:
					if !errors.Is(err, ErrNotMarketplace) || calls != 2 {
						t.Fatalf("malformed document = %v, requests %d", err, calls)
					}
				default:
					if !errors.Is(err, ErrDocumentTooLarge) || calls != 2 {
						t.Fatalf("oversized document = %v, requests %d", err, calls)
					}
				}
			}
		},
	)
	t.Run("Should expose rate limiting with actionable authentication guidance", func(t *testing.T) {
		t.Parallel()
		calls := 0
		source := githubMarketplaceSource(t, func(request *http.Request) (*http.Response, error) {
			calls++
			response := marketplaceHTTPResponse(t, request, http.StatusForbidden, "rate limited")
			response.Header.Set("X-RateLimit-Remaining", "0")
			return response, nil
		})
		_, err := source.Fetch(t.Context())
		failure, ok := errors.AsType[*SourceError](err)
		if !ok || !errors.Is(err, ErrSourceUnreachable) || failure.Reason != "rate_limited" || calls != 1 ||
			!strings.Contains(err.Error(), "gh auth login") {
			t.Fatalf("rate limit = %v, requests %d", err, calls)
		}
	})
	t.Run("Should bound retries to three and preserve cancellation", func(t *testing.T) {
		t.Parallel()
		calls := 0
		source := githubMarketplaceSource(t, func(request *http.Request) (*http.Response, error) {
			calls++
			return marketplaceHTTPResponse(t, request, http.StatusServiceUnavailable, "unavailable"), nil
		})
		// Retry count and cancellation belong to acquisition; elapsed backoff is not this invariant.
		waits := 0
		github.WithSleep(func(ctx context.Context, _ time.Duration) error {
			waits++
			return ctx.Err()
		})(source.client)
		if _, err := source.Fetch(t.Context()); !errors.Is(err, ErrSourceUnreachable) || calls != 4 || waits != 3 {
			t.Fatalf("retries = %v, requests %d, waits %d", err, calls, waits)
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := source.Fetch(ctx); !errors.Is(err, context.Canceled) || calls != 4 || waits != 3 {
			t.Fatalf("canceled request = %v, requests %d, waits %d", err, calls, waits)
		}
	})
	// Invariant: source diagnostics expose status without forwarding upstream text or credentials.
	t.Run("Should retain a safe upstream HTTP failure classification", func(t *testing.T) {
		t.Parallel()
		source := githubMarketplaceSource(t, func(request *http.Request) (*http.Response, error) {
			return marketplaceHTTPResponse(t, request, http.StatusUnsupportedMediaType,
				`{"message":"private upstream details token=secret-value"}`), nil
		})
		_, err := source.Fetch(t.Context())
		failure, ok := errors.AsType[*SourceError](err)
		if !ok || failure.Reason != "http_415" || !errors.Is(err, ErrSourceUnreachable) {
			t.Fatalf("source failure = %v", err)
		}
		if strings.Contains(err.Error(), "secret-value") || strings.Contains(err.Error(), "private upstream") {
			t.Fatal("source diagnostic exposed upstream response text")
		}
	})
	for _, tc := range []struct {
		name   string
		cause  error
		reason string
	}{
		{"Should classify a blocked destination", outboundpolicy.ErrBlockedDestination, "network_blocked"},
		{"Should classify insecure transport", outboundpolicy.ErrInsecureTransport, "network_blocked"},
		{"Should classify DNS failure", &net.DNSError{Err: "private resolver details", Name: "private.test"}, "dns_failed"},
		{"Should classify TLS verification failure", &tls.CertificateVerificationError{Err: errors.New("private certificate details")}, "tls_failed"},
		{"Should classify a missing repository", fmt.Errorf("private Git output: %w", gitsrc.ErrRepositoryNotFound), "repository_not_found"},
		{"Should classify a private repository", fmt.Errorf("private Git output: %w", gitsrc.ErrAuthenticationRequired), "authentication_required"},
		{"Should classify an unknown revision", fmt.Errorf("private Git output: %w", gitsrc.ErrRefNotFound), "ref_not_found"},
		{"Should classify a silent host", fmt.Errorf("private Git output: %w", gitsrc.ErrHostUnreachable), "host_unreachable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := remoteSourceError(tc.cause)
			failure, ok := errors.AsType[*SourceError](err)
			if !ok || failure.Reason != tc.reason || !errors.Is(err, tc.cause) {
				t.Fatalf("source failure = %v, want %s with preserved cause", err, tc.reason)
			}
			if strings.Contains(err.Error(), "private") {
				t.Fatal("source diagnostic exposed private transport details")
			}
			if errors.Is(tc.cause, outboundpolicy.ErrInsecureTransport) && !strings.Contains(err.Error(), "use HTTPS") {
				t.Fatal("insecure transport failure omitted recovery guidance")
			}
		})
	}
}

func TestGitHubMarketplaceCredentialIsolation(t *testing.T) {
	// Invariant: the daemon credential reaches the configured HTTPS or exact loopback HTTP API origin.
	t.Run("Should authenticate HTTPS and loopback HTTP catalog requests", func(t *testing.T) {
		t.Setenv("GITHUB_TOKEN", "marketplace-sentinel")
		for _, secure := range []bool{true, false} {
			handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				want := "Bearer marketplace-sentinel"
				if r.Header.Get("Authorization") != want {
					t.Error("unexpected catalog authentication")
				}
				body := `{"plugins":[]}`
				if strings.Contains(r.URL.Path, "/commits/") {
					body = strings.Repeat("a", 40)
				}
				if _, err := io.WriteString(w, body); err != nil {
					t.Error(err)
				}
			})
			var server *httptest.Server
			if secure {
				server = httptest.NewTLSServer(handler)
			} else {
				server = httptest.NewServer(handler)
			}
			t.Cleanup(server.Close)
			source, err := NewGitHubSource(
				"owner/repo",
				WithGitHubBaseURL(server.URL),
				WithGitHubHTTPClient(server.Client()),
			)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := source.Fetch(t.Context()); err != nil {
				t.Fatal(err)
			}
			if err := source.Close(); err != nil {
				t.Error(err)
			}
		}
	})
	// not parallel: ambient credentials are set only within this serial test.
	t.Run("Should reuse GitHub credentials without cookies or mutating the supplied client", func(t *testing.T) {
		t.Setenv("GITHUB_TOKEN", "test-ambient-token")
		jar, err := cookiejar.New(nil)
		if err != nil {
			t.Fatal(err)
		}
		origin := &url.URL{Scheme: "https", Host: "api.github.com"}
		jar.SetCookies(origin, []*http.Cookie{{Name: "auth", Value: "test-cookie"}})
		client := &http.Client{
			Jar: jar,
			Transport: marketplaceRoundTripper(func(request *http.Request) (*http.Response, error) {
				if request.Header.Get("Authorization") != "Bearer test-ambient-token" ||
					request.Header.Get("Cookie") != "" {
					t.Error("marketplace request must reuse the token without cookies")
				}
				if strings.Contains(request.URL.Path, "/commits/") {
					return marketplaceHTTPResponse(t, request, http.StatusOK, strings.Repeat("a", 40)), nil
				}
				return marketplaceHTTPResponse(t, request, http.StatusOK, `{"plugins":[]}`), nil
			}),
		}
		source, err := NewGitHubSource("owner/repo", WithGitHubHTTPClient(client))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := source.Close(); err != nil {
				t.Error(err)
			}
		})
		if _, err := source.Fetch(t.Context()); err != nil {
			t.Fatal(err)
		}
		if client.Jar != jar || client.Timeout != 0 {
			t.Fatal("source mutated the supplied HTTP client")
		}
	})
}

type marketplaceRoundTripper func(*http.Request) (*http.Response, error)

func (f marketplaceRoundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func githubMarketplaceSource(t *testing.T, handler marketplaceRoundTripper) *GitHubSource {
	t.Helper()
	// General fetch/error fixtures remain anonymous; the credential-isolation suite owns authentication.
	source, err := NewGitHubSource("owner/repo", WithGitHubBaseURL("https://api.example.test"),
		WithGitHubHTTPClient(&http.Client{Transport: handler}))
	if err != nil {
		t.Fatal(err)
	}
	github.WithToken("")(source.client)
	t.Cleanup(func() {
		if err := source.Close(); err != nil {
			t.Error(err)
		}
	})
	return source
}

func marketplaceHTTPResponse(t *testing.T, request *http.Request, status int, body string) *http.Response {
	t.Helper()
	return &http.Response{
		StatusCode: status, Status: http.StatusText(status), Request: request, Header: make(http.Header),
		Body: io.NopCloser(strings.NewReader(body)), ContentLength: int64(len(body)),
	}
}

func TestReadMarketplaceDirectory(t *testing.T) {
	t.Parallel()
	for _, location := range []string{"marketplace.json", ".claude-plugin/marketplace.json", ".agents/plugins/marketplace.json"} {
		t.Run("Should read the document at "+location, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			raw := []byte(`{"name":"team","plugins":[{"name":"plugin","source":"./plugin"}]}`)
			writeMarketplaceDocument(t, root, location, raw)
			doc, err := ReadDirectory(t.Context(), root)
			if err != nil || doc.Path != location || doc.Name != "team" || len(doc.Plugins) != 1 ||
				doc.DigestSHA256 != cacheDigest(raw) {
				t.Fatalf("ReadDirectory = %+v, %v", doc, err)
			}
		})
	}
	t.Run("Should use root precedence and refuse to hide a malformed root document", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeMarketplaceDocument(t, root, "marketplace.json", []byte(`{"name":"root","plugins":[]}`))
		writeMarketplaceDocument(t, root, ".claude-plugin/marketplace.json", []byte(`{"name":"nested","plugins":[]}`))
		writeMarketplaceDocument(t, root, codexDocumentPath, []byte(`{"name":"codex","plugins":[]}`))
		doc, err := ReadDirectory(t.Context(), root)
		if err != nil || doc.Name != "root" || doc.Path != "marketplace.json" {
			t.Fatalf("root precedence = %+v, %v", doc, err)
		}
		writeMarketplaceDocument(t, root, "marketplace.json", []byte(`{"plugins":`))
		if _, err := ReadDirectory(t.Context(), root); !errors.Is(err, ErrNotMarketplace) {
			t.Fatalf("malformed root = %v", err)
		}
	})
	t.Run("Should prefer Claude over Codex and refuse a malformed Claude document", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeMarketplaceDocument(t, root, clientDocumentPath, []byte(`{"name":"claude","plugins":[]}`))
		writeMarketplaceDocument(t, root, codexDocumentPath, []byte(`{"name":"codex","plugins":[]}`))
		doc, err := ReadDirectory(t.Context(), root)
		if err != nil || doc.Name != "claude" || doc.Path != clientDocumentPath {
			t.Fatalf("document = %+v, %v", doc, err)
		}
		writeMarketplaceDocument(t, root, clientDocumentPath, []byte(`{"plugins":`))
		if _, err := ReadDirectory(t.Context(), root); !errors.Is(err, ErrNotMarketplace) {
			t.Fatalf("malformed Claude document = %v", err)
		}
	})

	t.Run("Should distinguish missing documents from an unreachable source", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		for _, createChild := range []bool{false, true} {
			if createChild {
				if err := os.Mkdir(filepath.Join(root, ".claude-plugin"), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			_, err := ReadDirectory(t.Context(), root)
			missing, ok := errors.AsType[*NotMarketplaceError](err)
			if !ok || !errors.Is(err, ErrNotMarketplace) || errors.Is(err, ErrSourceUnreachable) ||
				!reflect.DeepEqual(
					missing.Checked,
					[]string{"marketplace.json", ".claude-plugin/marketplace.json", ".agents/plugins/marketplace.json"},
				) {
				t.Fatalf("missing document = %v", err)
			}
		}
		if _, err := ReadDirectory(t.Context(), filepath.Join(root, "absent")); !errors.Is(err, ErrSourceUnreachable) ||
			!errors.Is(err, os.ErrNotExist) || errors.Is(err, ErrNotMarketplace) {
			t.Fatalf("unreachable root = %v", err)
		}
	})
	t.Run("Should refuse documents and document directories that escape through symlinks", func(t *testing.T) {
		t.Parallel()
		outside := t.TempDir()
		writeMarketplaceDocument(t, outside, "marketplace.json", []byte(`{"plugins":[]}`))
		for _, location := range []string{"marketplace.json", ".claude-plugin", ".agents", ".agents/plugins", codexDocumentPath} {
			root := t.TempDir()
			target := outside
			if strings.HasSuffix(location, "marketplace.json") {
				target = filepath.Join(outside, "marketplace.json")
			}
			if err := os.MkdirAll(filepath.Dir(filepath.Join(root, location)), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, filepath.Join(root, location)); err != nil {
				t.Fatal(err)
			}
			if _, err := ReadDirectory(t.Context(), root); !errors.Is(err, ErrSourceUnreachable) {
				t.Fatalf("symlink %s = %v", location, err)
			}
		}
	})
	t.Run("Should bound file reads and honor cancellation before opening a source", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeMarketplaceDocument(t, root, "marketplace.json", []byte(strings.Repeat(" ", MaxDocumentBytes+1)))
		if _, err := ReadDirectory(t.Context(), root); !errors.Is(err, ErrDocumentTooLarge) {
			t.Fatalf("oversized file = %v", err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := ReadDirectory(ctx, filepath.Join(root, "absent")); !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled read = %v", err)
		}
	})
}

func writeMarketplaceDocument(t *testing.T, root, location string, raw []byte) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(location))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestNormalizeRef(t *testing.T) {
	t.Parallel()
	t.Run("Should join equivalent repository spellings into one origin", func(t *testing.T) {
		t.Parallel()
		for _, input := range []string{
			"owner/repo", "github:owner/repo", "https://github.com/owner/repo",
			" git+https://GitHub.com/Owner/Repo.git/ ", "https://github.com:443/OWNER/REPO",
		} {
			got, err := NormalizeRef(input)
			if err != nil || got != "github:owner/repo" {
				t.Fatalf("NormalizeRef(%q) = %q, %v", input, got, err)
			}
		}
	})
	t.Run("Should preserve folder and generic Git source identity", func(t *testing.T) {
		t.Parallel()
		folder := filepath.Join(t.TempDir(), "folder with spaces")
		want := (&url.URL{Scheme: "file", Path: filepath.ToSlash(folder)}).String()
		for _, input := range []string{folder, want, folder + string(filepath.Separator)} {
			got, err := NormalizeRef(input)
			if err != nil || got != want {
				t.Fatalf("NormalizeRef(%q) = %q, %v", input, got, err)
			}
		}
		got, err := NormalizeRef("git+https://GitLab.com/Team/Repo.git/")
		if err != nil || got != "git+https://gitlab.com/Team/Repo.git" {
			t.Fatalf("Git reference = %q, %v", got, err)
		}
	})
	t.Run("Should reject ambiguous credentials and unsupported source references", func(t *testing.T) {
		t.Parallel()
		for _, input := range []string{
			"", "owner", "owner/repo/child", "../repo", "github:owner/..", "github:owner/repo?token=x",
			"https://user:secret@github.com/owner/repo", "https://github.com/owner/repo#main",
			"https://github.com/owner/repo?", "https://github.com/owner/repo#",
			"https://gitlab.com/team/repo", "git+http://gitlab.com/team/repo",
			"git+https://127.0.0.1/repo", "git+https://example.com/", "git+https://example.com:0/repo",
			"file://remote/path", "file:relative", "file:///tmp/%00", "/tmp/\x00", "file:///tmp/a?token=x",
			"ssh://git@github.com/owner/repo", "https://github.com/%zz",
		} {
			if got, err := NormalizeRef(input); !errors.Is(err, ErrInvalidRef) || got != "" {
				t.Fatalf("NormalizeRef(%q) = %q, %v", input, got, err)
			}
		}
	})
}

func TestDecodePluginDocument(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve plugin metadata and every supported source form", func(t *testing.T) {
		t.Parallel()
		raw := []byte(`{"name":"team","owner":{"name":"Team","email":"team@example.com"},"future":true,
		"plugins":[{"name":"local","source":"./plugins/local","description":"Local tools","version":"1.2.3",
		"author":{"name":"Author"},"homepage":"https://example.com","repository":"https://github.com/o/r",
		"license":"MIT","keywords":["tools","local"],"category":"developer","icon":"icon.svg","unknown":{}},
		{"name":"remote","source":{"source":"github","repo":"O/R","ref":"stable","path":"plugins/tool","future":42}},
		{"name":"archive","source":"https://example.com/plugin.tar.gz","author":"Other"}]}`)
		doc, err := DecodeDocument(raw)
		if err != nil {
			t.Fatal(err)
		}
		if doc.Name != "team" || doc.Owner != "Team" || doc.DigestSHA256 != cacheDigest(raw) ||
			len(doc.Plugins) != 3 || len(doc.Diagnostics) != 0 {
			t.Fatalf("document = %+v", doc)
		}
		want := Plugin{
			Name: "local", Description: "Local tools", Version: "1.2.3", Author: "Author",
			Homepage: "https://example.com", Repository: "https://github.com/o/r", License: "MIT",
			Keywords: []string{"tools", "local"}, Category: "developer", Icon: "icon.svg",
			Source: PluginSource{Kind: SourceRelative, Path: "./plugins/local"},
		}
		if !reflect.DeepEqual(doc.Plugins[0], want) {
			t.Fatalf("local plugin = %+v", doc.Plugins[0])
		}
		if doc.Plugins[1].Source != (PluginSource{Kind: SourceGitHub, Ref: "github:o/r", GitRef: "stable", Path: "plugins/tool"}) {
			t.Fatalf("GitHub source = %+v", doc.Plugins[1].Source)
		}
		if doc.Plugins[2].Source != (PluginSource{Kind: SourceHTTPS, Ref: "https://example.com/plugin.tar.gz"}) ||
			doc.Plugins[2].Author != "Other" {
			t.Fatalf("archive plugin = %+v", doc.Plugins[2])
		}
	})
	t.Run("Should decode url and git-subdir repositories and curated metadata", func(t *testing.T) {
		t.Parallel()
		doc, err := DecodeDocument([]byte(`{"plugins":[
 {"name":"whole","source":{"source":"url","url":"https://gitlab.com/o/r.git","ref":"main"},"category":"database","x-compozy":{"category":"data","featured":true,"supersedes":["other/whole"]}},
 {"name":"sub","source":{"source":"git-subdir","url":"https://github.com/o/mono.git","path":"plugins/x","ref":"4f2a9c1"}}]}`))
		if err != nil || len(doc.Plugins) != 2 || len(doc.Diagnostics) != 0 {
			t.Fatalf("document = %+v, %v", doc, err)
		}
		if doc.Plugins[0].Source != (PluginSource{Kind: SourceURL, Ref: "https://gitlab.com/o/r.git", GitRef: "main"}) ||
			doc.Plugins[1].Source != (PluginSource{Kind: SourceGitSubdir, Ref: "https://github.com/o/mono.git", Path: "plugins/x", GitRef: "4f2a9c1"}) {
			t.Fatalf("sources = %+v", doc.Plugins)
		}
		plugin := doc.Plugins[0]
		if plugin.Category != "database" || plugin.CompozyCategory != "data" || !plugin.Featured ||
			!reflect.DeepEqual(plugin.Supersedes, []string{"other/whole"}) {
			t.Fatalf("metadata = %+v", plugin)
		}
	})
	t.Run("Should drop invalid repository objects without exposing credentials", func(t *testing.T) {
		t.Parallel()
		for _, source := range []string{
			`{"source":"git-subdir","url":"https://gitlab.com/o/r"}`,
			`{"source":"git-subdir","url":"https://gitlab.com/o/r","path":"../x"}`,
			`{"source":"git-subdir","url":"https://gitlab.com/o/r","path":"a/../x"}`,
			`{"source":"git-subdir","url":"https://gitlab.com/o/r","path":"/x"}`,
			`{"source":"git-subdir","url":"https://gitlab.com/o/r","path":"C:\\x"}`,
			`{"source":"git-subdir","url":"http://gitlab.com/o/r","path":"x"}`,
			`{"source":"url","url":"http://gitlab.com/o/r"}`,
			`{"source":"url","url":"https://u:secret@gitlab.com/o/r"}`,
			`{"source":"url","url":"https://gitlab.com/o/r?token=secret"}`,
			`{"source":"url","url":"https://gitlab.com/o/r#secret"}`,
		} {
			doc, err := DecodeDocument(
				[]byte(`{"plugins":[{"name":"bad","source":` + source + `},{"name":"healthy","source":"."}]}`),
			)
			if err != nil || len(doc.Plugins) != 1 || doc.Plugins[0].Name != "healthy" || len(doc.Diagnostics) != 1 {
				t.Fatalf("document = %+v, %v", doc, err)
			}
			diagnostic := doc.Diagnostics[0]
			if diagnostic.Plugin != "bad" || diagnostic.Code != "unsupported_source" ||
				strings.Contains(diagnostic.Message, "secret") {
				t.Fatalf("diagnostic = %+v", diagnostic)
			}
		}
	})

	t.Run("Should ignore optional metadata drift and retain paths for confinement at resolution", func(t *testing.T) {
		t.Parallel()
		doc, err := DecodeDocument([]byte(`{"name":42,"owner":[],"plugins":[{"name":"tool","source":"../outside",
		"description":false,"author":{"name":7},"keywords":["valid",42]}]}`))
		if err != nil || len(doc.Plugins) != 1 || len(doc.Diagnostics) != 0 {
			t.Fatalf("document = %+v, %v", doc, err)
		}
		plugin := doc.Plugins[0]
		if plugin.Source.Path != "../outside" || plugin.Description != "" || plugin.Author != "" ||
			plugin.Keywords != nil {
			t.Fatalf("plugin = %+v", plugin)
		}
	})
	t.Run("Should drop invalid and duplicate plugins without hiding healthy neighbors", func(t *testing.T) {
		t.Parallel()
		doc, err := DecodeDocument([]byte(`{"plugins":[null,42,{"name":"bad/name","source":"."},
		{"name":"first","source":"."},{"name":"first","source":"./other"},
		{"name":"missing"},{"name":"unknown","source":{"source":"npm","package":"x"}},
		{"name":"repo","source":{"source":"github","repo":"owner"}},
		{"name":"typed","source":{"source":"github","repo":"o/r","ref":42}},
		{"name":"last","source":"./last"}]}`))
		if err != nil || len(doc.Plugins) != 2 || len(doc.Diagnostics) != 8 {
			t.Fatalf("document = %+v, %v", doc, err)
		}
		if doc.Plugins[0].Name != "first" || doc.Plugins[1].Name != "last" ||
			doc.Diagnostics[3].Code != "duplicate_plugin" || doc.Diagnostics[4].Code != "unsupported_source" ||
			doc.Diagnostics[4].Plugin != "missing" {
			t.Fatalf("document = %+v", doc)
		}
	})
	t.Run("Should reject unsupported string sources without exposing supplied credentials", func(t *testing.T) {
		t.Parallel()
		doc, err := DecodeDocument([]byte(`{"plugins":[
		{"name":"auth","source":"https://user:secret@example.com/repo"},
		{"name":"http","source":"http://example.com/repo"},
		{"name":"local","source":"/outside"},
		{"name":"windows","source":"..\\outside"},
		{"name":"host","source":"//example.com/repo"},
		{"name":"null","source":"\u0000"},
		{"name":"empty","source":" "} ]}`))
		if err != nil || len(doc.Plugins) != 0 || len(doc.Diagnostics) != 7 {
			t.Fatalf("document = %+v, %v", doc, err)
		}
		for _, diagnostic := range doc.Diagnostics {
			if diagnostic.Code != "unsupported_source" || strings.Contains(diagnostic.Message, "secret") {
				t.Fatalf("diagnostic = %+v", diagnostic)
			}
		}
	})
	t.Run("Should accept empty marketplaces and bound the complete document", func(t *testing.T) {
		t.Parallel()
		raw := []byte(`{"plugins":[]}` + strings.Repeat(" ", MaxDocumentBytes-len(`{"plugins":[]}`)))
		doc, err := DecodeDocument(raw)
		if err != nil || doc.Plugins == nil || len(doc.Plugins) != 0 {
			t.Fatalf("empty document = %+v, %v", doc, err)
		}
		if _, err := DecodeDocument(append(raw, ' ')); !errors.Is(err, ErrDocumentTooLarge) {
			t.Fatalf("oversized document = %v", err)
		}
	})
	t.Run("Should reject non-marketplaces and trailing JSON", func(t *testing.T) {
		t.Parallel()
		for _, raw := range []string{"", "null", "[]", "{}", `{"plugins":null}`, `{"plugins":{}}`,
			`{"plugins":[]} {}`, `{"plugins":[`} {
			if _, err := DecodeDocument([]byte(raw)); !errors.Is(err, ErrNotMarketplace) {
				t.Fatalf("DecodeDocument(%q) = %v", raw, err)
			}
		}
	})
}

func TestSourceSHAPin(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"url", "git-subdir", "github"} {
		t.Run("Should prefer immutable SHA for "+kind, func(t *testing.T) {
			t.Parallel()
			source, err := decodePluginSource(
				json.RawMessage(
					`{"source":"` + kind + `","url":"https://github.com/owner/repo.git","repo":"owner/repo","path":"tool","ref":"main","sha":"0123456789012345678901234567890123456789"}`,
				),
			)
			if err != nil || source.GitRef != "0123456789012345678901234567890123456789" {
				t.Fatalf("source = %+v, error = %v", source, err)
			}
		})
	}
}
