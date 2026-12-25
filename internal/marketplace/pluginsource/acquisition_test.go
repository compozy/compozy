package pluginsource

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/githubauth"
	"github.com/compozy/compozy/internal/registry"
	"github.com/compozy/compozy/internal/registry/gitsrc"
)

func TestResolveAndAcquire(t *testing.T) {
	t.Parallel()
	t.Run("Should retain canonical folder identity and acquire cached bytes after source deletion", func(t *testing.T) {
		t.Parallel()
		resolver, root, doc, snapshot := folderResolver(t)
		record, err := resolver.Resolve(t.Context(), doc, snapshot, doc.Plugins[0])
		if err != nil {
			t.Fatal(err)
		}
		if record.SourceRef != doc.SourceRef || record.EntryID != "tool" || record.PackagePath != "tool" ||
			record.ResolvedRef != doc.SourceRef+"@"+record.DigestSHA256 ||
			record.Version != record.DigestSHA256[:12] || record.Layout != "claude-plugin" {
			t.Fatalf("acquisition record = %+v", record)
		}
		second, err := resolver.Resolve(t.Context(), doc, snapshot, doc.Plugins[0])
		if err != nil || second != record {
			t.Fatalf("repeat acquisition = %+v, %v", second, err)
		}
		declared := doc.Plugins[0]
		declared.Version = "2.3.4"
		versioned, err := resolver.Resolve(t.Context(), doc, snapshot, declared)
		if err != nil || versioned.Version != declared.Version || versioned.DigestSHA256 != record.DigestSHA256 {
			t.Fatalf("declared version acquisition = %+v, %v", versioned, err)
		}
		if err := snapshot.Close(); err != nil {
			t.Fatal(err)
		}
		if err := os.RemoveAll(root); err != nil {
			t.Fatal(err)
		}
		assertAcquiredPackage(t, resolver, record)
		assertAcquisitionClean(t, resolver)
	})
	t.Run("Should reject an approval mismatch before touching cache or source", func(t *testing.T) {
		t.Parallel()
		listed, approved := strings.Repeat("a", 64), strings.Repeat("b", 64)
		resolver := &Resolver{}
		reader, err := resolver.Acquire(t.Context(), AcquisitionRecord{DigestSHA256: listed}, approved)
		mismatch, ok := errors.AsType[*registry.ArchiveDigestMismatchError](err)
		if reader != nil || !ok || mismatch.ExpectedSHA256 != approved || mismatch.ActualSHA256 != listed {
			t.Fatalf("precheck = %v, %v", reader, err)
		}
	})
	for _, mode := range []string{"missing", "corrupt"} {
		t.Run("Should recover "+mode+" cache bytes only from the same live package", func(t *testing.T) {
			t.Parallel()
			resolver, _, doc, snapshot := folderResolver(t)
			record, err := resolver.Resolve(t.Context(), doc, snapshot, doc.Plugins[0])
			if err != nil {
				t.Fatal(err)
			}
			blob := filepath.Join(resolver.Cache.Root, record.DigestSHA256+".tar")
			if mode == "corrupt" {
				err = os.WriteFile(blob, []byte("corrupt"), 0o600)
			} else {
				err = os.Remove(blob)
			}
			if err != nil {
				t.Fatal(err)
			}
			assertAcquiredPackage(t, resolver, record)
			reader, err := resolver.Cache.Open(t.Context(), record.DigestSHA256)
			if err != nil {
				t.Fatal(err)
			}
			if err := reader.Close(); err != nil {
				t.Fatal(err)
			}
			assertAcquisitionClean(t, resolver)
		})
	}
	t.Run("Should reject changed live bytes without publishing either digest", func(t *testing.T) {
		t.Parallel()
		resolver, root, doc, snapshot := folderResolver(t)
		record, err := resolver.Resolve(t.Context(), doc, snapshot, doc.Plugins[0])
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(filepath.Join(resolver.Cache.Root, record.DigestSHA256+".tar")); err != nil {
			t.Fatal(err)
		}
		writeMarketplaceDocument(t, root, "tool/README.md", []byte("changed since approval"))
		reader, err := resolver.Acquire(t.Context(), record, record.DigestSHA256)
		mismatch, ok := errors.AsType[*registry.ArchiveDigestMismatchError](err)
		if reader != nil || !ok || mismatch.ExpectedSHA256 != record.DigestSHA256 ||
			!validCacheDigest(mismatch.ActualSHA256) || mismatch.ActualSHA256 == record.DigestSHA256 {
			t.Fatalf("changed source = %v, %v", reader, err)
		}
		entries, err := os.ReadDir(resolver.Cache.Root)
		if err != nil || len(entries) != 0 {
			t.Fatalf("unapproved cache publication = %v, %v", entries, err)
		}
		assertAcquisitionClean(t, resolver)
	})
	t.Run("Should report an unreachable source when its approved bytes are absent", func(t *testing.T) {
		t.Parallel()
		resolver, root, doc, snapshot := folderResolver(t)
		record, err := resolver.Resolve(t.Context(), doc, snapshot, doc.Plugins[0])
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(filepath.Join(resolver.Cache.Root, record.DigestSHA256+".tar")); err != nil {
			t.Fatal(err)
		}
		if err := os.RemoveAll(root); err != nil {
			t.Fatal(err)
		}
		reader, err := resolver.Acquire(t.Context(), record, record.DigestSHA256)
		if reader != nil || !errors.Is(err, ErrSourceUnreachable) {
			t.Fatalf("unreachable acquisition = %v, %v", reader, err)
		}
		assertAcquisitionClean(t, resolver)
	})
	t.Run("Should reject a package outside the shared snapshot", func(t *testing.T) {
		t.Parallel()
		resolver, _, doc, snapshot := folderResolver(t)
		plugin := doc.Plugins[0]
		plugin.Source.Path = "../outside"
		if _, err := resolver.Resolve(t.Context(), doc, snapshot, plugin); !errors.Is(err, ErrSourceOutsideCheckout) {
			t.Fatalf("unconfined resolve = %v", err)
		}
		assertAcquisitionClean(t, resolver)
	})
}

func TestResolveRemotePackages(t *testing.T) {
	t.Setenv("GITHUB_TOKEN", "acquisition-sentinel")
	commit := strings.Repeat("e", 40)
	tests := []struct {
		name   string
		source PluginSource
	}{
		{name: "Should pin a GitHub object and confine its package subdirectory", source: PluginSource{
			Kind: SourceGitHub, Ref: "github:owner/repository", GitRef: "release", Path: "tool",
		}},
		{name: "Should pin a GitHub HTTPS repository to its resolved commit", source: PluginSource{
			Kind: SourceHTTPS, Ref: "https://github.com/owner/repository", Path: "tool",
		}},
		{name: "Should fingerprint a public HTTPS archive package after removing its wrapper", source: PluginSource{
			Kind: SourceHTTPS, Ref: "https://8.8.8.8/tool.tar.gz",
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			path := "repository/tool/.claude-plugin/plugin.json"
			if isArchiveRef(tc.source.Ref) {
				path = "tool/.claude-plugin/plugin.json"
			}
			writeMarketplaceDocument(t, root, path, []byte(`{"name":"tool"}`))
			archive := githubSnapshotArchive(t, root)
			requests := 0
			client := &http.Client{
				Transport: marketplaceRoundTripper(func(request *http.Request) (*http.Response, error) {
					requests++
					wantAuthorization := ""
					if request.URL.Host == "api.github.com" {
						wantAuthorization = "Bearer acquisition-sentinel"
					}
					if request.Header.Get("Authorization") != wantAuthorization || request.Header.Get("Cookie") != "" {
						t.Error("package acquisition crossed its credential boundary")
					}
					if strings.Contains(request.URL.Path, "/commits/") {
						ref := tc.source.GitRef
						if ref == "" {
							ref = "HEAD"
						}
						if !strings.HasSuffix(request.URL.Path, "/"+ref) {
							t.Errorf("resolved the wrong authored Git ref: %s", request.URL.Path)
						}
						return marketplaceHTTPResponse(t, request, http.StatusOK, commit), nil
					}
					if !isArchiveRef(tc.source.Ref) && !strings.HasSuffix(request.URL.Path, "/tarball/"+commit) {
						t.Errorf("download did not use the resolved commit: %s", request.URL.Path)
					}
					response := marketplaceHTTPResponse(t, request, http.StatusOK, string(archive))
					response.Header.Set("Content-Type", "application/gzip")
					return response, nil
				}),
			}
			resolver := &Resolver{Cache: &PackageCache{Root: t.TempDir()}, Sources: Sources{
				TempDir: t.TempDir(), HTTPClient: client, GitHubOptions: []GitHubOption{WithGitHubHTTPClient(client)},
			}}
			doc := Document{SourceRef: "github:team/marketplace"}
			record, err := resolver.Resolve(t.Context(), doc, nil, Plugin{Name: "tool", Source: tc.source})
			if err != nil {
				t.Fatal(err)
			}
			resolved, version, count := "github:owner/repository@"+commit, commit[:12], 2
			if isArchiveRef(tc.source.Ref) {
				resolved, version, count = tc.source.Ref+"@"+record.DigestSHA256, record.DigestSHA256[:12], 1
			}
			if record.ResolvedRef != resolved || record.Version != version || record.Layout != "claude-plugin" ||
				record.SourceRef != doc.SourceRef || requests != count {
				t.Fatalf("remote record = %+v, requests %d", record, requests)
			}
			assertAcquiredPackage(t, resolver, record)
			assertAcquisitionClean(t, resolver)
		})
	}
	// Invariant: packages share upstream quota backoff only within their Sources owner.
	// Owner: remote acquisition; canonical suite: TestResolveRemotePackages.
	t.Run("Should suppress later packages after quota and release them at reset", func(t *testing.T) {
		t.Parallel()
		now := time.Date(2100, 11, 15, 12, 0, 0, 0, time.UTC)
		reset := now.Add(time.Hour)
		var calls atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			calls.Add(1)
			w.Header().Set("X-RateLimit-Remaining", "0")
			w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(reset.Unix(), 10))
			http.Error(w, "rate limited", http.StatusForbidden)
		}))
		t.Cleanup(server.Close)
		options := []GitHubOption{
			WithGitHubBaseURL(server.URL), WithGitHubHTTPClient(server.Client()),
			WithGitHubNow(func() time.Time { return now }),
		}
		sources := &Sources{GitHubOptions: options}
		for _, name := range []string{"one", "two", "three", "four", "five"} {
			plugin := PluginSource{Kind: SourceGitHub, Ref: "github:owner/" + name}
			snapshot, err := sources.openPlugin(t.Context(), plugin)
			limited, ok := errors.AsType[*githubauth.RateLimitError](err)
			if snapshot != nil || !ok || !limited.RetryAt.Equal(reset) || calls.Load() != 1 {
				t.Fatalf("package %s quota = %v, requests=%d", name, err, calls.Load())
			}
		}
		independent := &Sources{GitHubOptions: options}
		plugin := PluginSource{Kind: SourceGitHub, Ref: "github:owner/other"}
		_, err := independent.openPlugin(t.Context(), plugin)
		if !errors.Is(err, githubauth.ErrRateLimited) || calls.Load() != 2 {
			t.Fatalf("independent owner quota = %v, requests=%d", err, calls.Load())
		}
		now = reset
		_, err = sources.openPlugin(t.Context(), plugin)
		if !errors.Is(err, githubauth.ErrRateLimited) || calls.Load() != 3 {
			t.Fatalf("request at reset = %v, requests=%d", err, calls.Load())
		}
	})

	for _, ref := range []string{"abcdef1", "main", ""} {
		t.Run("Should use Git rather than REST for GitHub ref "+ref, func(t *testing.T) {
			t.Parallel()
			lookedUp := false
			sources := Sources{
				TempDir: t.TempDir(),
				GitOptions: []gitsrc.Option{gitsrc.WithLookPath(func(string) (string, error) {
					lookedUp = true
					return "", errors.New("fixture Git unavailable")
				})},
				HTTPClient: &http.Client{
					Transport: marketplaceRoundTripper(func(*http.Request) (*http.Response, error) {
						t.Error("unexpected HTTP API request")
						return nil, errors.New("unexpected HTTP request")
					}),
				},
			}
			snapshot, err := sources.openPlugin(
				t.Context(),
				PluginSource{Kind: SourceURL, Ref: "https://github.com/owner/repository.git", GitRef: ref},
			)
			if snapshot != nil || err == nil || !lookedUp {
				t.Fatalf("snapshot=%v err=%v Git lookup=%v", snapshot, err, lookedUp)
			}
		})
	}

	t.Run("Should acquire a pinned GitHub subdirectory without REST API requests", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeMarketplaceDocument(t, root, "repo/tool/.claude-plugin/plugin.json", []byte(`{"name":"tool"}`))
		archive := githubSnapshotArchive(t, root)
		requests := 0
		client := &http.Client{Transport: marketplaceRoundTripper(func(req *http.Request) (*http.Response, error) {
			requests++
			if req.URL.String() != "https://github.com/owner/repository/archive/"+commit+".tar.gz" {
				t.Errorf("unexpected URL: %s", req.URL)
			}
			response := marketplaceHTTPResponse(t, req, http.StatusOK, string(archive))
			response.Header.Set("Content-Type", "application/gzip")
			return response, nil
		})}
		resolver := &Resolver{
			Cache:   &PackageCache{Root: t.TempDir()},
			Sources: Sources{TempDir: t.TempDir(), HTTPClient: client},
		}
		record, err := resolver.Resolve(
			t.Context(),
			Document{SourceRef: "github:team/gallery"},
			nil,
			Plugin{
				Name: "tool",
				Source: PluginSource{
					Kind:   SourceGitSubdir,
					Ref:    "https://github.com/owner/repository.git",
					GitRef: commit,
					Path:   "tool",
				},
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		if requests != 1 || record.ResolvedRef != "github:owner/repository@"+commit {
			t.Fatalf("record=%+v requests=%d", record, requests)
		}
		assertAcquiredPackage(t, resolver, record)
		assertAcquisitionClean(t, resolver)
	})

	t.Run("Should finish an archive that takes longer than a document request", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			root := t.TempDir()
			writeMarketplaceDocument(t, root, "plugin.json", []byte(`{"name":"tool"}`))
			archive := githubSnapshotArchive(t, root)
			client := &http.Client{
				Transport: marketplaceRoundTripper(func(request *http.Request) (*http.Response, error) {
					response := marketplaceHTTPResponse(t, request, http.StatusOK, string(archive))
					response.Header.Set("Content-Type", "application/gzip")
					response.Body = io.NopCloser(&slowArchive{
						request: request,
						content: bytes.NewReader(archive),
						part:    len(archive)/4 + 1,
						pause:   fetchTimeout / 2,
					})
					return response, nil
				}),
			}
			sources := Sources{TempDir: t.TempDir(), HTTPClient: client}
			snapshot, err := sources.openArchive(t.Context(), "https://8.8.8.8/tool.tar.gz")
			if err != nil {
				t.Fatalf("slow archive = %v", err)
			}
			if err := snapshot.Close(); err != nil {
				t.Fatal(err)
			}
		})
	})
	t.Run("Should remove extracted archives when the HTTP reader fails to close", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeMarketplaceDocument(t, root, "plugin.json", []byte(`{"name":"tool"}`))
		archive := githubSnapshotArchive(t, root)
		closeErr := errors.New("HTTP reader cleanup failed")
		client := &http.Client{Transport: marketplaceRoundTripper(func(request *http.Request) (*http.Response, error) {
			response := marketplaceHTTPResponse(t, request, http.StatusOK, string(archive))
			response.Header.Set("Content-Type", "application/gzip")
			response.Body = &acquisitionCloseFailure{Reader: bytes.NewReader(archive), err: closeErr}
			return response, nil
		})}
		resolver := &Resolver{
			Cache:   &PackageCache{Root: t.TempDir()},
			Sources: Sources{TempDir: t.TempDir(), HTTPClient: client},
		}
		_, err := resolver.Resolve(t.Context(), Document{SourceRef: "github:team/gallery"}, nil, Plugin{
			Name: "tool", Source: PluginSource{Kind: SourceHTTPS, Ref: "https://8.8.8.8/tool.tar.gz"},
		})
		if !errors.Is(err, closeErr) {
			t.Fatalf("reader cleanup failure = %v", err)
		}
		assertAcquisitionClean(t, resolver)
		assertCacheEmpty(t, resolver.Cache)
	})
}

// slowArchive gives one part after each pause. As a real connection, it stops with its request.
type slowArchive struct {
	request *http.Request
	content io.Reader
	part    int
	pause   time.Duration
}

func (r *slowArchive) Read(destination []byte) (int, error) {
	select {
	case <-time.After(r.pause):
		return r.content.Read(destination[:min(len(destination), r.part)])
	case <-r.request.Context().Done():
		return 0, r.request.Context().Err()
	}
}

type acquisitionCloseFailure struct {
	io.Reader
	err error
}

func (r *acquisitionCloseFailure) Close() error { return r.err }

func folderResolver(t *testing.T) (*Resolver, string, Document, *Snapshot) {
	t.Helper()
	root := filepath.Join(t.TempDir(), "team@work")
	writeMarketplaceDocument(t, root, "marketplace.json", []byte(`{"plugins":[{"name":"tool","source":"./tool"}]}`))
	writeMarketplaceDocument(t, root, "tool/.claude-plugin/plugin.json", []byte(`{"name":"tool"}`))
	resolver := &Resolver{Cache: &PackageCache{Root: t.TempDir()}, Sources: Sources{TempDir: t.TempDir()}}
	doc, err := resolver.Sources.Fetch(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := resolver.Sources.OpenSnapshot(t.Context(), doc)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := snapshot.Close(); err != nil {
			t.Error(err)
		}
	})
	return resolver, root, doc, snapshot
}

func assertAcquiredPackage(t *testing.T, resolver *Resolver, record AcquisitionRecord) {
	t.Helper()
	reader, err := resolver.Acquire(t.Context(), record, record.DigestSHA256)
	if err != nil {
		t.Fatal(err)
	}
	content, readErr := io.ReadAll(reader)
	if err := errors.Join(readErr, reader.Close()); err != nil {
		t.Fatal(err)
	}
	archive := tar.NewReader(bytes.NewReader(content))
	found := false
	for {
		header, err := archive.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if header.Name == ".claude-plugin/plugin.json" {
			manifest, err := io.ReadAll(archive)
			if err != nil || string(manifest) != `{"name":"tool"}` {
				t.Fatalf("acquired manifest = %q, %v", manifest, err)
			}
			found = true
		}
	}
	if !found {
		t.Fatal("acquired archive has no authored manifest")
	}
}

func assertAcquisitionClean(t *testing.T, resolver *Resolver) {
	t.Helper()
	entries, err := os.ReadDir(resolver.Sources.TempDir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("acquisition retained staging or inspection resources: %v, %v", entries, err)
	}
}

func TestGitSourceSnapshot(t *testing.T) {
	t.Parallel()
	t.Run("Should acquire a real pinned Git tree through an isolated repository transport", func(t *testing.T) {
		t.Parallel()
		executable, err := exec.LookPath("git")
		if err != nil {
			t.Fatal(err)
		}
		fixture := t.TempDir()
		writeMarketplaceDocument(
			t,
			fixture,
			".claude-plugin/marketplace.json",
			[]byte(`{"plugins":[{"name":"tool","source":"./tool"}]}`),
		)
		writeMarketplaceDocument(t, fixture, "tool/plugin.json", []byte(`{"name":"tool","version":"1.0.0"}`))
		writeMarketplaceDocument(t, fixture, "plugin.json", []byte(`{"name":"whole"}`))
		commands := [][]string{
			{"init", "-b", "main", fixture},
			{"-C", fixture, "add", "."},
			{"-C", fixture, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.com",
				"-c", "core.hooksPath=" + os.DevNull, "commit", "--no-gpg-sign", "-m", "fixture"},
		}
		for _, args := range commands {
			if err := runFixtureGit(t.Context(), t, executable, args...); err != nil {
				t.Fatal(err)
			}
		}
		bare := filepath.Join(t.TempDir(), "fixture.git")
		if err := runFixtureGit(t.Context(), t, executable, "clone", "--bare", fixture, bare); err != nil {
			t.Fatal(err)
		}

		temporary := t.TempDir()
		repository := "https://8.8.8.8/owner/repo"
		source, err := NewGitSource("git+"+repository,
			gitsrc.WithLookPath(func(string) (string, error) { return executable, nil }),
			gitsrc.WithCheckoutTempDir(temporary),
			gitsrc.WithRunner(func(ctx context.Context, executable string, args ...string) error {
				for index, arg := range args {
					if arg == repository {
						args[index] = bare
					}
				}
				return runFixtureGit(
					ctx,
					t,
					executable,
					append([]string{"-c", "protocol.file.allow=always"}, args...)...)
			}),
		)
		if err != nil {
			t.Fatal(err)
		}
		resolver := &Resolver{Cache: &PackageCache{Root: t.TempDir()}, Sources: Sources{
			GitOptions: source.options, TempDir: temporary,
		}}
		document, err := resolver.Sources.Fetch(t.Context(), source.ref)
		if err != nil || document.Path != ".claude-plugin/marketplace.json" {
			t.Fatalf("Git document = %+v, %v", document, err)
		}
		entries, err := os.ReadDir(temporary)
		if err != nil || len(entries) != 0 {
			t.Fatalf("Fetch retained its checkout: %v, %v", entries, err)
		}
		snapshot, err := resolver.Sources.OpenSnapshot(t.Context(), document)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := snapshot.Close(); err != nil {
				t.Error(err)
			}
		})
		if snapshot.ResolvedRef != document.ResolvedRef {
			t.Fatalf("snapshot revision %q differs from document %q", snapshot.ResolvedRef, document.ResolvedRef)
		}
		record, err := resolver.Resolve(t.Context(), document, snapshot, document.Plugins[0])
		if err != nil {
			t.Fatal(err)
		}
		if record.ResolvedRef != document.ResolvedRef || record.PackagePath != "tool" || record.Layout != "standard" {
			t.Fatalf("Git acquisition record = %+v", record)
		}
		if err := snapshot.Close(); err != nil {
			t.Fatal(err)
		}
		entries, err = os.ReadDir(temporary)
		if err != nil || len(entries) != 0 {
			t.Fatalf("Close retained its checkout: %v, %v", entries, err)
		}
		if err := os.Remove(filepath.Join(resolver.Cache.Root, record.DigestSHA256+".tar")); err != nil {
			t.Fatal(err)
		}
		reader, err := resolver.Acquire(t.Context(), record, record.DigestSHA256)
		if err != nil {
			t.Fatal(err)
		}
		if err := reader.Close(); err != nil {
			t.Fatal(err)
		}
		assertAcquisitionClean(t, resolver)
		unpinned := document
		unpinned.ResolvedRef = document.SourceRef + "@main"
		if _, err := source.OpenSnapshot(t.Context(), unpinned, temporary); err == nil {
			t.Fatal("accepted a branch in a resolved repository revision")
		}
		_, commit, _ := strings.CutLast(record.ResolvedRef, "@")
		for _, ref := range []string{commit, commit[:8], "main", ""} {
			external, err := resolver.Resolve(
				t.Context(),
				document,
				nil,
				Plugin{
					Name:   "tool",
					Source: PluginSource{Kind: SourceGitSubdir, Ref: repository, GitRef: ref, Path: "tool"},
				},
			)
			if err != nil || external.DigestSHA256 != record.DigestSHA256 ||
				external.ResolvedRef != record.ResolvedRef {
				t.Fatalf("ref %q = %+v, %v", ref, external, err)
			}
		}

		externalDoc := Document{SourceRef: "github:team/gallery"}
		external, err := resolver.Resolve(t.Context(), externalDoc, nil, Plugin{
			Name: "tool", Source: PluginSource{Kind: SourceHTTPS, Ref: repository, Path: "tool"},
		})
		if err != nil || external.SourceRef != externalDoc.SourceRef ||
			external.ResolvedRef != record.ResolvedRef || external.DigestSHA256 != record.DigestSHA256 {
			t.Fatalf("external Git acquisition = %+v, %v", external, err)
		}
		commit = strings.TrimPrefix(record.ResolvedRef, source.ref+"@")
		// Advance the branch so the pinned subdirectory must retain the original bytes.
		writeMarketplaceDocument(t, fixture, "tool/plugin.json", []byte(`{"name":"tool","version":"2.0.0"}`))
		for _, args := range [][]string{
			{"-C", fixture, "add", "."},
			{"-C", fixture, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.com", "-c", "core.hooksPath=" + os.DevNull, "commit", "--no-gpg-sign", "-m", "advance"},
			{"-C", fixture, "push", bare, "main"},
		} {
			if err := runFixtureGit(t.Context(), t, executable, args...); err != nil {
				t.Fatal(err)
			}
		}
		for _, kind := range []Kind{SourceGitSubdir, SourceURL} {
			path := "tool"
			if kind == SourceURL {
				path = ""
			}
			external, err := resolver.Resolve(
				t.Context(),
				externalDoc,
				nil,
				Plugin{Name: "tool", Source: PluginSource{Kind: kind, Ref: repository, GitRef: commit, Path: path}},
			)
			if err != nil || external.ResolvedRef != record.ResolvedRef {
				t.Fatalf("%s acquisition = %+v, %v", kind, external, err)
			}
			if kind == SourceGitSubdir &&
				(external.PackagePath != "tool" || external.DigestSHA256 != record.DigestSHA256) {
				t.Fatalf("pinned subtree = %+v", external)
			}
			reader, err := resolver.Cache.Open(t.Context(), external.DigestSHA256)
			if err != nil {
				t.Fatal(err)
			}
			raw, readErr := io.ReadAll(reader)
			if err := errors.Join(readErr, reader.Close()); err != nil {
				t.Fatal(err)
			}
			archive := tar.NewReader(bytes.NewReader(raw))
			found := false
			for {
				header, err := archive.Next()
				if errors.Is(err, io.EOF) {
					break
				}
				if err != nil {
					t.Fatal(err)
				}
				if header.Name == "plugin.json" {
					found = true
				}
				if kind == SourceGitSubdir && header.Name != "plugin.json" {
					t.Fatalf("subtree included %q", header.Name)
				}
			}
			if !found {
				t.Fatal("package root has no manifest")
			}
			assertAcquisitionClean(t, resolver)
		}

		assertAcquisitionClean(t, resolver)
	})
}

func runFixtureGit(ctx context.Context, t *testing.T, executable string, args ...string) error {
	t.Helper()
	command := exec.CommandContext(ctx, executable, args...)
	for _, item := range os.Environ() {
		if !strings.HasPrefix(item, "GIT_") {
			command.Env = append(command.Env, item)
		}
	}
	command.Env = append(command.Env, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_TERMINAL_PROMPT=0")
	if output, err := command.CombinedOutput(); err != nil {
		return fmt.Errorf("fixture git: %w: %s", err, output)
	}
	return nil
}

func TestGitHubSnapshot(t *testing.T) {
	t.Parallel()
	t.Run("Should capture relative packages from one pinned repository snapshot", func(t *testing.T) {
		t.Parallel()
		manifest := []byte(`{"name":"team","plugins":[{"name":"tool","source":"./plugins/tool"}]}`)
		checkout := t.TempDir()
		writeMarketplaceDocument(t, checkout, "snapshot/marketplace.json", manifest)
		writeMarketplaceDocument(
			t,
			checkout,
			"snapshot/plugins/tool/plugin.json",
			[]byte(`{"name":"tool","version":"1.0.0"}`),
		)
		archive := githubSnapshotArchive(t, checkout)
		archiveRequests := 0
		source := githubSnapshotSource(t, manifest, archive, &archiveRequests)
		document, err := source.Fetch(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		temporary := t.TempDir()
		snapshot, err := source.OpenSnapshot(t.Context(), document, temporary)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := snapshot.Close(); err != nil {
				t.Error(err)
			}
		})
		if snapshot.ResolvedRef != document.ResolvedRef || archiveRequests != 1 {
			t.Fatalf("snapshot = %+v, archive requests %d", snapshot, archiveRequests)
		}
		cache := &PackageCache{Root: t.TempDir()}
		digest, err := CapturePackage(t.Context(), snapshot.Root, document.Plugins[0].Source.Path, cache)
		if err != nil {
			t.Fatal(err)
		}
		if err := snapshot.Close(); err != nil {
			t.Fatal(err)
		}
		entries, readErr := os.ReadDir(temporary)
		if readErr != nil || len(entries) != 0 {
			t.Fatalf("snapshot cleanup left %v, %v", entries, readErr)
		}
		reader, err := cache.Open(t.Context(), digest)
		if err != nil {
			t.Fatal(err)
		}
		if err := reader.Close(); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("Should remove a snapshot whose document differs or whose archive is unsafe", func(t *testing.T) {
		t.Parallel()
		manifest := []byte(`{"plugins":[]}`)
		for _, failure := range []string{"different_document", "symlink_entry"} {
			checkout := t.TempDir()
			writeMarketplaceDocument(
				t,
				checkout,
				"snapshot/marketplace.json",
				[]byte(`{"name":"changed","plugins":[]}`),
			)
			if failure == "symlink_entry" {
				if err := os.Symlink("../outside", filepath.Join(checkout, "snapshot", "escape")); err != nil {
					t.Fatal(err)
				}
			}
			requests := 0
			source := githubSnapshotSource(t, manifest, githubSnapshotArchive(t, checkout), &requests)
			document, err := source.Fetch(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			temporary := t.TempDir()
			if snapshot, err := source.OpenSnapshot(t.Context(), document, temporary); err == nil || snapshot != nil {
				t.Fatalf("%s accepted snapshot %+v, %v", failure, snapshot, err)
			}
			entries, readErr := os.ReadDir(temporary)
			if readErr != nil || len(entries) != 0 {
				t.Fatalf("snapshot cleanup left %v, %v", entries, readErr)
			}
		}
	})
}

func TestDirectorySnapshot(t *testing.T) {
	t.Parallel()
	t.Run("Should capture a local source without taking ownership of the operator folder", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeMarketplaceDocument(t, root, "marketplace.json", []byte(`{"plugins":[{"name":"tool","source":"./tool"}]}`))
		writeMarketplaceDocument(t, root, "tool/plugin.json", []byte(`{"name":"tool"}`))
		source, err := NewDirectorySource(root)
		if err != nil {
			t.Fatal(err)
		}
		document, err := source.Fetch(t.Context())
		if err != nil || document.SourceRef != folderRef(root) {
			t.Fatalf("local document = %+v, %v", document, err)
		}
		snapshot, err := source.OpenSnapshot(t.Context(), document)
		if err != nil {
			t.Fatal(err)
		}
		cache := &PackageCache{Root: t.TempDir()}
		if _, err := CapturePackage(t.Context(), snapshot.Root, document.Plugins[0].Source.Path, cache); err != nil {
			t.Fatal(err)
		}
		if err := snapshot.Close(); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(root, "marketplace.json")); err != nil {
			t.Fatalf("source folder changed during snapshot close: %v", err)
		}
	})
	t.Run("Should reject changed documents and mismatched source identity before capture", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeMarketplaceDocument(t, root, "marketplace.json", []byte(`{"plugins":[]}`))
		source, err := NewDirectorySource(root)
		if err != nil {
			t.Fatal(err)
		}
		document, err := source.Fetch(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		foreign := document
		foreign.SourceRef = folderRef(t.TempDir())
		if _, err := source.OpenSnapshot(t.Context(), foreign); err == nil {
			t.Fatal("accepted a document from a different source")
		}
		writeMarketplaceDocument(t, root, "marketplace.json", []byte(`{"name":"changed","plugins":[]}`))
		if _, err := source.OpenSnapshot(t.Context(), document); err == nil {
			t.Fatal("accepted a changed document")
		}
		if _, err := NewDirectorySource("github:owner/repo"); !errors.Is(err, ErrInvalidRef) {
			t.Fatalf("directory source accepted a repository: %v", err)
		}
	})
}

func githubSnapshotArchive(t *testing.T, root string) []byte {
	t.Helper()
	var archive bytes.Buffer
	if _, err := fileutil.WriteTarGzipDirectory(
		t.Context(),
		&archive,
		root,
		nil,
		fileutil.TarGzipLimits{},
	); err != nil {
		t.Fatal(err)
	}
	return archive.Bytes()
}

func githubSnapshotSource(t *testing.T, manifest, archive []byte, requests *int) *GitHubSource {
	t.Helper()
	commit := strings.Repeat("c", 40)
	return githubMarketplaceSource(t, func(request *http.Request) (*http.Response, error) {
		switch {
		case strings.Contains(request.URL.Path, "/commits/"):
			return marketplaceHTTPResponse(t, request, http.StatusOK, commit), nil
		case strings.Contains(request.URL.Path, "/tarball/"):
			*requests++
			if request.Header.Get("Accept") != "application/vnd.github+json" {
				return marketplaceHTTPResponse(
					t,
					request,
					http.StatusUnsupportedMediaType,
					"unsupported archive API media type",
				), nil
			}
			if !strings.HasSuffix(request.URL.Path, "/"+commit) {
				t.Error("snapshot download did not use the fetched document commit")
			}
			response := marketplaceHTTPResponse(t, request, http.StatusOK, string(archive))
			response.Header.Set("Content-Type", "application/gzip")
			return response, nil
		default:
			return marketplaceHTTPResponse(t, request, http.StatusOK, string(manifest)), nil
		}
	})
}

func TestCapturePackage(t *testing.T) {
	t.Parallel()
	t.Run("Should retain the same confined package bytes after the checkout is removed", func(t *testing.T) {
		t.Parallel()
		checkout := t.TempDir()
		manifest := []byte(`{"name":"tool","version":"1.0.0"}`)
		writeMarketplaceDocument(t, checkout, "plugins/tool/plugin.json", manifest)
		writeMarketplaceDocument(t, checkout, "plugins/tool/.git/config", []byte("private Git configuration"))
		writeMarketplaceDocument(t, checkout, "unrelated.txt", []byte("outside the package"))
		cache := &PackageCache{Root: t.TempDir()}
		first, err := CapturePackage(t.Context(), checkout, "./plugins/tool", cache)
		if err != nil {
			t.Fatal(err)
		}
		stamp := time.Date(2026, 9, 13, 0, 0, 0, 0, time.UTC)
		if err := os.Chtimes(filepath.Join(checkout, "plugins", "tool", "plugin.json"), stamp, stamp); err != nil {
			t.Fatal(err)
		}
		second, err := CapturePackage(t.Context(), checkout, "plugins/tool", cache)
		if err != nil || first != second {
			t.Fatalf("repeat capture digest = %q, want %q, %v", second, first, err)
		}
		if err := os.RemoveAll(checkout); err != nil {
			t.Fatal(err)
		}
		reopened := &PackageCache{Root: cache.Root}
		reader, err := reopened.Open(t.Context(), first)
		if err != nil {
			t.Fatal(err)
		}
		raw, readErr := io.ReadAll(reader)
		closeErr := reader.Close()
		if readErr != nil || closeErr != nil || cacheDigest(raw) != first {
			t.Fatalf("cached package integrity: read %v, close %v", readErr, closeErr)
		}
		archive := tar.NewReader(bytes.NewReader(raw))
		header, err := archive.Next()
		if err != nil || header.Name != "plugin.json" {
			t.Fatalf("package entry = %+v, %v", header, err)
		}
		payload, err := io.ReadAll(archive)
		if err != nil || !bytes.Equal(payload, manifest) {
			t.Fatalf("cached manifest = %q, %v", payload, err)
		}
		if _, err := archive.Next(); !errors.Is(err, io.EOF) {
			t.Fatalf("package included extra checkout/Git entries: %v", err)
		}
	})
	t.Run("Should refuse traversal absolute paths and symlink package roots without caching them", func(t *testing.T) {
		t.Parallel()
		checkout := t.TempDir()
		outside := t.TempDir()
		writeMarketplaceDocument(t, outside, "plugin.json", []byte(`{"name":"outside"}`))
		if err := os.Symlink(outside, filepath.Join(checkout, "escape")); err != nil {
			t.Fatal(err)
		}
		cache := &PackageCache{Root: t.TempDir()}
		for _, path := range []string{"../outside", outside, "escape", "..\\outside", "\x00"} {
			if _, err := CapturePackage(t.Context(), checkout, path, cache); !errors.Is(err, ErrSourceOutsideCheckout) {
				t.Fatalf("CapturePackage(%q) = %v", path, err)
			}
		}
		assertCacheEmpty(t, cache)
	})
	t.Run("Should leave the cache empty when a package exceeds its budget or cannot be read", func(t *testing.T) {
		t.Parallel()
		checkout := t.TempDir()
		writeMarketplaceDocument(t, checkout, "plugin.json", []byte(strings.Repeat("x", 4096)))
		cache := &PackageCache{Root: t.TempDir(), MaxBytes: 1024}
		if _, err := CapturePackage(t.Context(), checkout, "", cache); !errors.Is(err, fileutil.ErrTarSizeLimit) {
			t.Fatalf("oversized package = %v", err)
		}
		if _, err := CapturePackage(t.Context(), checkout, "missing", cache); !errors.Is(err, ErrSourceUnreachable) {
			t.Fatalf("missing package = %v", err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		cancel()
		if _, err := CapturePackage(ctx, checkout, ".", cache); !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled package = %v", err)
		}
		assertCacheEmpty(t, cache)
	})
}

func TestPackageSymlinks(t *testing.T) {
	t.Parallel()
	for _, replace := range []string{"package", "ancestor"} {
		t.Run("Should reject a replaced "+replace+" after validation", func(t *testing.T) {
			t.Parallel()
			checkout := t.TempDir()
			writeMarketplaceDocument(t, checkout, "parent/package/file", []byte("approved"))
			outside := t.TempDir()
			writeMarketplaceDocument(t, outside, "package/file", []byte("secret"))
			packagePath := filepath.Join(checkout, "parent", "package")
			directory, err := fileutil.OpenDirectory(packagePath)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := directory.Close(); err != nil {
					t.Error(err)
				}
			})
			swapPath, target := packagePath, filepath.Join(outside, "package")
			if replace == "ancestor" {
				swapPath, target = filepath.Dir(packagePath), outside
			}
			if err := os.Rename(swapPath, swapPath+"-held"); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, swapPath); err != nil {
				t.Skipf("Symlink unavailable: %v", err)
			}
			spool := t.TempDir()
			archive, err := capturePackageDirectory(t.Context(), directory, packagePath, 1<<20, spool)
			if archive != nil {
				if closeErr := archive.Close(); closeErr != nil {
					t.Error(closeErr)
				}
				t.Fatal("replaced package returned publishable bytes")
			}
			if !errors.Is(err, fileutil.ErrSymlink) {
				t.Fatalf("capture replaced package = %v, want identity rejection", err)
			}
			entries, err := os.ReadDir(spool)
			if err != nil || len(entries) != 0 {
				t.Fatalf("failed capture left spool entries: %v, %v", entries, err)
			}
		})
	}
	for _, format := range []string{"tar", "gzip", "checkout"} {
		for _, fixture := range []struct {
			name   string
			target string
			second string
			want   string
			reject bool
		}{
			{name: "Should materialize an internal file", target: "data/file", want: "alias"},
			{name: "Should materialize an internal directory", target: "data", want: "alias/file"},
			{name: "Should materialize a link chain", target: "second", second: "data/file", want: "alias"},
			{name: "Should reject a sibling package target", target: "../sibling/file", reject: true},
			{name: "Should reject an archive escape", target: "../../../outside", reject: true},
			{name: "Should reject an absolute target", target: "/etc/passwd", reject: true},
			{name: "Should reject a dangling target", target: "missing", reject: true},
			{name: "Should reject a link cycle", target: "second", second: "alias", reject: true},
			{name: "Should reject a recursive directory", target: ".", reject: true},
		} {
			t.Run(fixture.name+" from "+format, func(t *testing.T) {
				t.Parallel()
				checkout := t.TempDir()
				writeMarketplaceDocument(t, checkout, "repo/package/data/file", []byte("payload"))
				writeMarketplaceDocument(t, checkout, "repo/sibling/file", []byte("secret"))
				if err := os.Symlink(fixture.target, filepath.Join(checkout, "repo", "package", "alias")); err != nil {
					t.Fatal(err)
				}
				if fixture.second != "" {
					if err := os.Symlink(
						fixture.second,
						filepath.Join(checkout, "repo", "package", "second"),
					); err != nil {
						t.Fatal(err)
					}
				}
				root := checkout
				var extractErr error
				if format != "checkout" {
					var raw bytes.Buffer
					contentType := registry.TarContentType
					if format == "gzip" {
						raw.Write(githubSnapshotArchive(t, checkout))
						contentType = "application/gzip"
					} else {
						if _, err := fileutil.WriteTarDirectory(
							t.Context(),
							&raw,
							checkout,
							nil,
							fileutil.TarLimits{},
						); err != nil {
							t.Fatal(err)
						}
					}
					root = t.TempDir()
					extractErr = extractSnapshot(
						t.Context(),
						root,
						&registry.DownloadResult{
							Reader:      io.NopCloser(bytes.NewReader(raw.Bytes())),
							ContentType: contentType,
						},
					)
				}
				cache := &PackageCache{Root: t.TempDir()}
				var digest string
				err := extractErr
				if err == nil {
					digest, err = CapturePackage(t.Context(), root, "repo/package", cache)
				}
				if fixture.reject {
					if err == nil {
						t.Fatal("unsafe link accepted")
					}
					assertCacheEmpty(t, cache)
					return
				}
				if err != nil {
					t.Fatal(err)
				}
				reader, err := cache.Open(t.Context(), digest)
				if err != nil {
					t.Fatal(err)
				}
				defer func() {
					if err := reader.Close(); err != nil {
						t.Error(err)
					}
				}()
				archive := tar.NewReader(reader)
				found := false
				for {
					header, err := archive.Next()
					if errors.Is(err, io.EOF) {
						break
					}
					if err != nil {
						t.Fatal(err)
					}
					if header.Typeflag == tar.TypeSymlink {
						t.Fatal("cached package retained a symlink")
					}
					if header.Name == fixture.want {
						content, err := io.ReadAll(archive)
						if err != nil || string(content) != "payload" {
							t.Fatalf("materialized content = %q, %v", content, err)
						}
						found = true
					}
				}
				if !found {
					t.Fatalf("missing materialized entry %q", fixture.want)
				}
			})
		}
	}
}
