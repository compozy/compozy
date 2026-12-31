package update

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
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
	"testing/iotest"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/appstatecontract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/githubauth"
)

func TestManagerCheck(t *testing.T) {
	t.Run("Should recommend a manual Windows update without probing the install folder", func(t *testing.T) {
		t.Parallel()
		manager, _ := newManagerWithExecutable(t, &Config{RuntimeOS: runtimeOSWindows, RuntimeArch: runtimeArchAMD64})
		manager.canReplaceBinary = func(string) bool {
			t.Fatal("Windows direct installs must not probe the install folder")
			return false
		}
		state := manager.composeState(
			installInfo{Method: string(InstallMethodDirectBinary)},
			&Release{Version: "v1.1.0"},
			nil,
		)
		if state.Status != StatusUnsupported || !state.Available || state.Supported ||
			!strings.Contains(state.Recommendation, compozyWindowsBinaryName) {
			t.Fatalf("Windows direct update = %+v", state)
		}
	})

	t.Run("Should refuse a download when the direct install folder is read only", func(t *testing.T) {
		t.Parallel()
		manager, path := newManagerWithExecutable(t, &Config{RuntimeOS: runtimeOSLinux, RuntimeArch: runtimeArchAMD64})
		manager.canReplaceBinary = func(actual string) bool {
			if actual != path {
				t.Fatalf("executable = %q, want %q", actual, path)
			}
			return false
		}
		state := manager.composeState(
			installInfo{Method: string(InstallMethodDirectBinary)},
			&Release{Version: "v1.1.0"},
			nil,
		)
		if state.Status != StatusUnsupported || state.Supported ||
			!strings.Contains(state.Recommendation, filepath.Dir(path)) {
			t.Fatalf("unwritable target state = %+v", state)
		}
	})

	for _, tc := range []struct {
		name          string
		withInstaller bool
		wantApp       Status
	}{
		{name: "Should hide a Windows app update when the release omits the installer", wantApp: StatusUpToDate},
		{name: "Should offer the Windows app update when the release includes the installer", withInstaller: true, wantApp: StatusAvailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			const version = "v1.2.0"
			assets := []githubAssetResponse{{
				Name: "compozy_windows_x86_64.zip", BrowserDownloadURL: "https://downloads.example/runtime.zip",
			}}
			if tc.withInstaller {
				assets = append(assets, githubAssetResponse{
					Name: "CompozyOS-1.2.0-win-x64.exe", BrowserDownloadURL: "https://downloads.example/app.exe",
				})
			}
			manager, _ := newManagerWithExecutable(t, &Config{
				RuntimeOS: runtimeOSWindows, RuntimeArch: runtimeArchAMD64,
				HTTPClient: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
					return jsonHTTPResponse(
						t,
						http.StatusOK,
						githubReleaseResponse{TagName: version, Assets: assets},
					), nil
				})},
			})
			appState, err := json.Marshal(appStateSnapshot{
				SchemaVersion: appstatecontract.SchemaVersion, AppVersion: "v1.0.0",
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(filepath.Dir(manager.homePaths.AppStateFile), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(manager.homePaths.AppStateFile, appState, 0o600); err != nil {
				t.Fatal(err)
			}
			state, _, err := manager.CheckAll(t.Context(), CheckOptions{ForceRefresh: true})
			if err != nil || state.App == nil || state.App.Status != tc.wantApp ||
				state.Runtime.LatestVersion != version {
				t.Fatalf("CheckAll() = app %#v, runtime %#v, %v, want app %s and runtime %s",
					state.App, state.Runtime, err, tc.wantApp, version)
			}
		})
	}

	t.Run("Should check releases anonymously when gh and environment credentials are absent", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "" {
				t.Error("anonymous check carried credentials")
			}
			if _, err := io.WriteString(w, `{"tag_name":"v1.2.0"}`); err != nil {
				t.Error(err)
			}
		}))
		t.Cleanup(server.Close)
		manager, _ := newManagerWithExecutable(t, &Config{
			Getenv: func(string) string { return "" },
			HTTPClient: &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
				forward := request.Clone(request.Context())
				forward.URL.Host = server.Listener.Addr().String()
				return server.Client().Transport.RoundTrip(forward)
			})},
		})
		manager.githubCredentials = githubauth.NewResolver(manager.getenv)
		if release, err := manager.fetchLatestRelease(t.Context()); err != nil || release.Version != "v1.2.0" {
			t.Fatalf("anonymous release = %+v, %v", release, err)
		}
	})
	t.Run("Should authenticate release checks without exposing the credential on rate limits", func(t *testing.T) {
		t.Parallel()
		var calls atomic.Int32
		now := time.Date(2026, 11, 15, 12, 0, 0, 0, time.UTC)
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			if r.Header.Get("Authorization") != "Bearer update-sentinel" {
				t.Error("release request is not authenticated")
			}
			w.Header().Set("X-RateLimit-Remaining", "0")
			w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(now.Add(time.Hour).Unix(), 10))
			http.Error(w, "update-sentinel", http.StatusForbidden)
		}))
		t.Cleanup(server.Close)
		manager, _ := newManagerWithExecutable(t, &Config{
			Getenv: func(string) string { return "update-sentinel" }, Now: func() time.Time { return now },
			HTTPClient: &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
				forward := request.Clone(request.Context())
				forward.URL.Host = server.Listener.Addr().String()
				return server.Client().Transport.RoundTrip(forward)
			})},
		})
		manager.githubCredentials = githubauth.NewResolver(manager.getenv)
		for range 2 {
			state, _, err := manager.Check(t.Context(), CheckOptions{ForceRefresh: true})
			limited, ok := errors.AsType[*githubauth.RateLimitError](err)
			if !ok || !limited.Authenticated || !strings.Contains(state.LastError, "(authenticated)") ||
				strings.Contains(state.LastError, "update-sentinel") {
				t.Fatal("release rate limit diagnostic is missing or unsafe")
			}
		}
		if calls.Load() != 1 {
			t.Fatalf("requests during backoff = %d", calls.Load())
		}
	})
	t.Run("Should keep deadline failures visible and throttle subsequent manual checks", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			var requests atomic.Int32
			manager, _ := newManagerWithExecutable(t, &Config{
				HTTPClient: &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
					if requests.Add(1) > 1 {
						return nil, errors.New("unexpected duplicate check")
					}
					<-request.Context().Done()
					return nil, request.Context().Err()
				})},
			})
			checkedAt := time.Now().UTC().Add(-time.Hour)
			if err := writeCache(manager.cachePath(), testCacheEntry(t, manager, "v1.0.0",
				"https://github.com/compozy/compozy/releases/tag/v1.0.0", checkedAt)); err != nil {
				t.Fatal(err)
			}
			if _, err := manager.Refresh(t.Context()); !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("timed-out Refresh error = %v", err)
			}
			for range 2 {
				snapshot, err := manager.Refresh(t.Context())
				if err != nil || !strings.Contains(snapshot.Runtime.LastError, context.DeadlineExceeded.Error()) ||
					snapshot.Runtime.CheckedAt == nil || !snapshot.Runtime.CheckedAt.Equal(checkedAt) {
					t.Fatalf("Refresh after timeout = %#v, %v", snapshot, err)
				}
			}
			if requests.Load() != 1 {
				t.Fatalf("requests after timeout = %d, want one throttled attempt", requests.Load())
			}
		})
	})
	t.Run("Should complete a bounded manual refresh after the client disconnects", func(t *testing.T) {
		t.Parallel()
		manager, _ := newManagerWithExecutable(t, &Config{
			HTTPClient: &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
				if err := request.Context().Err(); err != nil {
					return nil, err
				}
				deadline, ok := request.Context().Deadline()
				if !ok || time.Until(deadline) > defaultHTTPTimeout {
					t.Errorf("manual refresh deadline = %v, present %t", deadline, ok)
				}
				return jsonHTTPResponse(t, http.StatusOK, githubReleaseResponse{
					TagName: "v1.2.0", HTMLURL: "https://github.com/compozy/compozy/releases/tag/v1.2.0",
					Assets: testGitHubAssets(t, nil),
				}), nil
			})},
		})
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		state, err := manager.Refresh(ctx)
		if err != nil || state.Runtime.LatestVersion != "v1.2.0" || state.Runtime.CheckedAt == nil {
			t.Fatalf("Refresh after disconnect = %#v, %v", state, err)
		}
	})
	t.Run("Should retry immediately after cancellation without hiding upstream failures", func(t *testing.T) {
		t.Parallel()
		var requests atomic.Int32
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		manager, _ := newManagerWithExecutable(t, &Config{
			HTTPClient: &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
				if requests.Add(1) == 1 {
					cancel()
					return nil, request.Context().Err()
				}
				return nil, errors.New("upstream unavailable")
			})},
		})
		if _, _, err := manager.Check(ctx, CheckOptions{ForceRefresh: true}); !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled Check error = %v", err)
		}
		state, _, err := manager.Check(
			t.Context(),
			CheckOptions{ForceRefresh: true, MinimumRefreshInterval: time.Minute},
		)
		if requests.Load() != 2 || err == nil || !strings.Contains(state.LastError, "upstream unavailable") {
			t.Fatalf("retry = %#v, %v, requests %d", state, err, requests.Load())
		}
	})
	t.Run("Should honor GitHub reset deadlines across manual and background checks", func(t *testing.T) {
		t.Parallel()
		now := time.Date(2026, 10, 18, 14, 18, 0, 0, time.UTC)
		reset := now.Add(time.Hour)
		var requests atomic.Int32
		manager, _ := newManagerWithExecutable(t, &Config{
			Now: func() time.Time { return now },
			HTTPClient: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
				requests.Add(1)
				return &http.Response{
					StatusCode: http.StatusForbidden,
					Status:     "403 Forbidden",
					Header: http.Header{
						"X-Ratelimit-Remaining": {"0"},
						"X-Ratelimit-Reset":     {strconv.FormatInt(reset.Unix(), 10)},
						"Retry-After":           {"120"},
					},
					Body: io.NopCloser(strings.NewReader("{}")),
				}, nil
			})},
		})
		if err := writeCache(manager.cachePath(), testCacheEntry(t, manager, "v1.0.0",
			"https://github.com/compozy/compozy/releases/tag/v1.0.0", now.Add(-time.Hour))); err != nil {
			t.Fatal(err)
		}
		if _, err := manager.Refresh(t.Context()); err != nil {
			t.Fatal(err)
		}
		now = now.Add(15 * time.Minute)
		state, _, err := manager.CheckAll(t.Context(), CheckOptions{ForceRefresh: true, AllowCachedOnFailure: true})
		if err != nil || state.Runtime.LastError == "" || requests.Load() != 1 {
			t.Fatalf("rate limited snapshot = %#v, %v, requests %d", state, err, requests.Load())
		}
		now = reset
		if _, err := manager.Refresh(t.Context()); err != nil {
			t.Fatal(err)
		}
		if requests.Load() != 2 {
			t.Fatalf("requests after reset = %d, want 2", requests.Load())
		}
	})
	t.Run("Should discover a published release on manual refresh and coalesce repeated clients", func(t *testing.T) {
		t.Parallel()
		now := time.Date(2026, 10, 18, 14, 18, 0, 0, time.UTC)
		var requests atomic.Int32
		manager, _ := newManagerWithExecutable(t, &Config{
			Now: func() time.Time { return now },
			HTTPClient: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
				requests.Add(1)
				return jsonHTTPResponse(t, http.StatusOK, githubReleaseResponse{
					TagName: "v1.2.0", HTMLURL: "https://github.com/compozy/compozy/releases/tag/v1.2.0",
					PublishedAt: now.Add(-18 * time.Minute), Assets: testGitHubAssets(t, nil),
				}), nil
			})},
		})
		if err := writeCache(manager.cachePath(), testCacheEntry(t, manager, "v1.0.0",
			"https://github.com/compozy/compozy/releases/tag/v1.0.0", now.Add(-time.Hour))); err != nil {
			t.Fatal(err)
		}
		cached, err := manager.Snapshot(t.Context())
		if err != nil || cached.Runtime.LatestVersion != "v1.0.0" || requests.Load() != 0 {
			t.Fatalf("Snapshot = %#v, %v, requests %d", cached, err, requests.Load())
		}
		var clients sync.WaitGroup
		for range 3 {
			clients.Go(func() {
				fresh, err := manager.Refresh(t.Context())
				if err != nil || fresh.Runtime.LatestVersion != "v1.2.0" || fresh.Runtime.CheckedAt == nil ||
					!fresh.Runtime.CheckedAt.Equal(now) {
					t.Errorf("Refresh = %#v, %v", fresh, err)
				}
			})
		}
		clients.Wait()
		if requests.Load() != 1 {
			t.Fatalf("requests = %d, want one shared refresh", requests.Load())
		}
		now = now.Add(time.Minute)
		if _, err := manager.Refresh(t.Context()); err != nil {
			t.Fatal(err)
		}
		if requests.Load() != 2 {
			t.Fatalf("requests after cooldown = %d, want 2", requests.Load())
		}
	})

	t.Run("Should preserve the successful check time and failure during manual refresh cooldown", func(t *testing.T) {
		t.Parallel()
		now := time.Date(2026, 10, 18, 14, 18, 0, 0, time.UTC)
		var requests atomic.Int32
		manager, _ := newManagerWithExecutable(t, &Config{
			Now: func() time.Time { return now },
			HTTPClient: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
				requests.Add(1)
				return nil, errors.New("upstream unavailable")
			})},
		})
		checkedAt := now.Add(-time.Hour)
		if err := writeCache(manager.cachePath(), testCacheEntry(t, manager, "v1.0.0",
			"https://github.com/compozy/compozy/releases/tag/v1.0.0", checkedAt)); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			state, err := manager.Refresh(t.Context())
			if err != nil || state.Runtime.LastError == "" || state.Runtime.CheckedAt == nil ||
				!state.Runtime.CheckedAt.Equal(checkedAt) {
				t.Fatalf("Refresh = %#v, %v", state, err)
			}
		}
		if requests.Load() != 1 {
			t.Fatalf("failed requests = %d, want 1", requests.Load())
		}
	})

	t.Run("Should use the cached release snapshot while it is still fresh", func(t *testing.T) {
		t.Parallel()

		now := time.Date(2026, 5, 3, 21, 0, 0, 0, time.UTC)
		var requests atomic.Int32
		manager, _ := newManagerWithExecutable(t, &Config{
			RuntimeOS:   runtimeOSLinux,
			RuntimeArch: runtimeArchAMD64,
			Now: func() time.Time {
				return now
			},
			HTTPClient: &http.Client{
				Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
					requests.Add(1)
					return nil, errors.New("unexpected refresh")
				}),
			},
		})

		checkedAt := now.Add(-2 * time.Hour)
		err := writeCache(manager.cachePath(), testCacheEntry(
			t,
			manager,
			"v1.1.0",
			"https://github.com/compozy/compozy/releases/tag/v1.1.0",
			checkedAt,
		))
		if err != nil {
			t.Fatalf("writeCache() error = %v", err)
		}

		state, release, err := manager.Check(t.Context(), CheckOptions{})
		if err != nil {
			t.Fatalf("Check() error = %v", err)
		}
		if requests.Load() != 0 {
			t.Fatalf("refresh requests = %d, want 0", requests.Load())
		}
		if release == nil || release.Version != "v1.1.0" {
			t.Fatalf("release = %#v, want cached v1.1.0", release)
		}
		if state.Status != StatusAvailable || !state.Available {
			t.Fatalf("state = %#v, want available cached snapshot", state)
		}
		if state.CheckedAt == nil || !state.CheckedAt.Equal(checkedAt) {
			t.Fatalf("state.CheckedAt = %v, want %s", state.CheckedAt, checkedAt)
		}
	})

	t.Run("Should preserve applyable release metadata across cache hits", func(t *testing.T) {
		t.Parallel()

		now := time.Date(2026, 5, 3, 21, 30, 0, 0, time.UTC)
		var requests atomic.Int32
		manager, _ := newManagerWithExecutable(t, &Config{
			RuntimeOS:   runtimeOSLinux,
			RuntimeArch: runtimeArchAMD64,
			Now: func() time.Time {
				return now
			},
		})
		archiveName, err := ArchiveAssetName(manager.runtimeOS, manager.runtimeArch)
		if err != nil {
			t.Fatalf("ArchiveAssetName() error = %v", err)
		}
		manager.httpClient = &http.Client{
			Transport: roundTripFunc(func(_ *http.Request) (*http.Response, error) {
				requests.Add(1)
				return jsonHTTPResponse(t, http.StatusOK, githubReleaseResponse{
					TagName:     "v1.1.0",
					HTMLURL:     "https://github.com/compozy/compozy/releases/tag/v1.1.0",
					PublishedAt: now.Add(-time.Hour),
					Assets: []githubAssetResponse{
						{Name: archiveName, BrowserDownloadURL: "https://downloads.example/archive"},
						{Name: checksumsAssetName, BrowserDownloadURL: "https://downloads.example/checksums.txt"},
						{
							Name:               checksumsBundleAssetName,
							BrowserDownloadURL: "https://downloads.example/checksums.txt.sigstore.json",
						},
						{Name: compatibilityAssetName, BrowserDownloadURL: "https://downloads.example/compat.json"},
					},
				}), nil
			}),
		}

		_, freshRelease, err := manager.Check(t.Context(), CheckOptions{})
		if err != nil {
			t.Fatalf("Check(fresh) error = %v", err)
		}
		if _, err := manager.resolveReleaseAssets(freshRelease); err != nil {
			t.Fatalf("resolveReleaseAssets(fresh) error = %v", err)
		}
		_, cachedRelease, err := manager.Check(t.Context(), CheckOptions{})
		if err != nil {
			t.Fatalf("Check(cached) error = %v", err)
		}
		if got := requests.Load(); got != 1 {
			t.Fatalf("release refresh requests = %d, want 1", got)
		}
		if _, err := manager.resolveReleaseAssets(cachedRelease); err != nil {
			t.Fatalf("resolveReleaseAssets(cached) error = %v", err)
		}
	})

	t.Run("Should refresh stale cache entries and persist the new latest release", func(t *testing.T) {
		t.Parallel()
		// Invariant: cache refresh preserves update availability for a supported direct-binary platform.
		// Owner: Manager.Check; canonical suite: TestManagerCheck.

		now := time.Date(2026, 5, 3, 22, 0, 0, 0, time.UTC)
		var requests atomic.Int32
		manager, _ := newManagerWithExecutable(t, &Config{
			RuntimeOS:   runtimeOSLinux,
			RuntimeArch: runtimeArchAMD64,
			Now: func() time.Time {
				return now
			},
			HTTPClient: &http.Client{
				Transport: roundTripFunc(func(_ *http.Request) (*http.Response, error) {
					requests.Add(1)
					return jsonHTTPResponse(t, http.StatusOK, githubReleaseResponse{
						TagName:     "v1.2.0",
						HTMLURL:     "https://github.com/compozy/compozy/releases/tag/v1.2.0",
						PublishedAt: now.Add(-time.Hour),
						Assets:      testGitHubAssets(t, nil),
					}), nil
				}),
			},
		})

		err := writeCache(manager.cachePath(), testCacheEntry(
			t,
			manager,
			"v1.1.0",
			"https://github.com/compozy/compozy/releases/tag/v1.1.0",
			now.Add(-(cacheTTL+time.Hour)),
		))
		if err != nil {
			t.Fatalf("writeCache() error = %v", err)
		}

		state, release, err := manager.Check(t.Context(), CheckOptions{})
		if err != nil {
			t.Fatalf("Check() error = %v", err)
		}
		if requests.Load() != 1 {
			t.Fatalf("refresh requests = %d, want 1", requests.Load())
		}
		if release == nil || release.Version != "v1.2.0" {
			t.Fatalf("release = %#v, want refreshed v1.2.0", release)
		}
		if state.LatestVersion != "v1.2.0" || state.Status != StatusAvailable {
			t.Fatalf("state = %#v, want refreshed available snapshot", state)
		}

		cached, err := readCache(manager.cachePath())
		if err != nil {
			t.Fatalf("readCache() error = %v", err)
		}
		if cached.LatestVersion != "v1.2.0" {
			t.Fatalf("cached.LatestVersion = %q, want %q", cached.LatestVersion, "v1.2.0")
		}
	})

	t.Run(
		"Should fall back to the cached snapshot when refresh fails and cached fallback is allowed",
		func(t *testing.T) {
			t.Parallel()

			now := time.Date(2026, 5, 3, 23, 0, 0, 0, time.UTC)
			manager, _ := newManagerWithExecutable(t, &Config{
				RuntimeOS:   runtimeOSLinux,
				RuntimeArch: runtimeArchAMD64,
				Now: func() time.Time {
					return now
				},
				HTTPClient: &http.Client{
					Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
						return nil, errors.New("network unavailable")
					}),
				},
			})

			err := writeCache(manager.cachePath(), testCacheEntry(
				t,
				manager,
				"v1.1.0",
				"https://github.com/compozy/compozy/releases/tag/v1.1.0",
				now.Add(-(cacheTTL+time.Hour)),
			))
			if err != nil {
				t.Fatalf("writeCache() error = %v", err)
			}

			state, release, err := manager.Check(t.Context(), CheckOptions{
				AllowCachedOnFailure: true,
			})
			if err != nil {
				t.Fatalf("Check() error = %v", err)
			}
			if release == nil || release.Version != "v1.1.0" {
				t.Fatalf("release = %#v, want cached release on refresh failure", release)
			}
			if state.Status != StatusAvailable || !state.Available {
				t.Fatalf("state = %#v, want cached available snapshot", state)
			}
			if !strings.Contains(state.LastError, "network unavailable") {
				t.Fatalf("state.LastError = %q, want refresh failure detail", state.LastError)
			}
		},
	)

	t.Run("Should refuse self-update for dev builds", func(t *testing.T) {
		t.Parallel()

		manager := &Manager{currentVersion: "dev"}

		state := manager.composeState(
			installInfo{Method: string(InstallMethodDirectBinary)},
			&Release{Version: "v1.1.0"},
			nil,
		)
		if state.Status != StatusUnsupported {
			t.Fatalf("state.Status = %q, want %q", state.Status, StatusUnsupported)
		}
		if !strings.Contains(state.Recommendation, "tagged CompozyOS release") {
			t.Fatalf("state.Recommendation = %q, want tagged release guidance", state.Recommendation)
		}
	})

	t.Run("Should skip release refresh for untagged builds", func(t *testing.T) {
		t.Parallel()

		var requests atomic.Int32
		manager, _ := newManagerWithExecutable(t, &Config{
			CurrentVersion: "25bd6116",
			HTTPClient: &http.Client{
				Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
					requests.Add(1)
					return nil, errors.New("release refresh should not run")
				}),
			},
		})

		state, release, err := manager.Check(t.Context(), CheckOptions{})
		if err != nil {
			t.Fatalf("Check() error = %v", err)
		}
		if requests.Load() != 0 {
			t.Fatalf("refresh requests = %d, want 0", requests.Load())
		}
		if release != nil {
			t.Fatalf("release = %#v, want nil for untagged build", release)
		}
		if state.Status != StatusUnsupported {
			t.Fatalf("state.Status = %q, want %q", state.Status, StatusUnsupported)
		}
		if state.LastError != "" {
			t.Fatalf("state.LastError = %q, want empty", state.LastError)
		}
	})

	for _, tc := range []struct {
		name, current, promoted string
		bundled                 bool
		wantRequests            int32
	}{
		{"Should update the standalone CLI at the bridge despite old app state", "1.1.0", "1.2.0", false, 3},
		{"Should offer the bridge to an old app even with a newer daemon", "1.2.0", "1.2.0", false, 3},
		{"Should follow the app for a bundled runtime", "1.1.0", "1.2.0", true, 3},
		{"Should resolve a promoted bridge tag only once", "1.1.0", "1.1.0", false, 2},
		{"Should not offer the bridge before its promotion", "1.1.0", "1.0.5", false, 2},
		{"Should not offer the bridge to a bundled runtime before its promotion", "1.1.0", "1.0.5", true, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			const bridge = "1.1.0"
			var requests atomic.Int32
			manager, _ := newManagerWithExecutable(t, &Config{
				RuntimeOS: runtimeOSDarwin, RuntimeArch: runtimeArchARM64, CurrentVersion: tc.current,
				HTTPClient: &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
					requests.Add(1)
					if request.URL.String() == stableGenerationURL {
						return stableGenerationResponse(t, tc.promoted), nil
					}
					tag := strings.TrimPrefix(request.URL.Path, "/repos/compozy/compozy/releases/tags/v")
					if tag != bridge && tag != tc.promoted {
						t.Fatalf("unexpected release request %s", request.URL)
					}
					return jsonHTTPResponse(t, http.StatusOK, githubReleaseResponse{
						TagName: "v" + tag, HTMLURL: "https://example.test/" + tag,
						Prerelease: tag != bridge, Assets: testGitHubAssets(t, nil),
					}), nil
				})},
			})
			manager.appleTeamBridge = bridge
			if tc.bundled {
				manager.install = &installInfo{Method: string(InstallMethodDesktopApp)}
			}
			// Reuse both caches across app upgrades and a return to the old beta.
			opts := CheckOptions{MinimumRefreshInterval: time.Minute}
			for _, step := range []struct{ installed, wantApp string }{
				{"1.0.0", bridge}, {bridge, tc.promoted}, {"0.3.0-beta.39", bridge},
			} {
				writeMacAppVersion(t, manager, step.installed)
				if tc.promoted < bridge {
					step.wantApp = tc.promoted
				}
				wantRuntime := tc.promoted
				if tc.bundled {
					wantRuntime = step.wantApp
				}
				state, release, err := manager.CheckAll(t.Context(), opts)
				if err != nil || release == nil || release.Version != "v"+wantRuntime ||
					state.Runtime.LatestVersion != release.Version || state.Runtime.ReleaseURL != "https://example.test/"+wantRuntime ||
					state.App == nil || state.App.LatestVersion != "v"+step.wantApp || state.App.ReleaseURL != "https://example.test/"+step.wantApp {
					t.Fatalf(
						"installed %s: state %+v, app %+v, release %+v, err %v",
						step.installed,
						state,
						state.App,
						release,
						err,
					)
				}
				if !tc.bundled && tc.current < tc.promoted && state.Runtime.Status != StatusAvailable {
					t.Fatalf("standalone runtime = %+v, want promoted update", state.Runtime)
				}
				if step.installed < step.wantApp && state.App.Status != StatusAvailable {
					t.Fatalf("app = %+v, want available", state.App)
				}
				runtime, latest, err := manager.Check(t.Context(), opts)
				if err != nil || latest == nil || latest.Version != release.Version ||
					runtime.LatestVersion != release.Version {
					t.Fatalf("Check() = %+v, %+v, %v, want runtime %s", runtime, latest, err, release.Version)
				}
			}
			if requests.Load() != tc.wantRequests {
				t.Fatalf("metadata requests = %d, want %d", requests.Load(), tc.wantRequests)
			}
			if _, err := readCache(manager.cachePath()); !errors.Is(err, ErrNoCachedRelease) {
				t.Fatalf("pre-bridge cache changed: %v", err)
			}
		})
	}

	t.Run("Should isolate the standalone runtime from missing or unreadable Mac app state", func(t *testing.T) {
		t.Parallel()
		manager, _ := newManagerWithExecutable(t, &Config{
			RuntimeOS: runtimeOSDarwin, RuntimeArch: runtimeArchARM64, CurrentVersion: "1.1.0",
			HTTPClient: &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
				if request.URL.String() == stableGenerationURL {
					return stableGenerationResponse(t, "1.2.0"), nil
				}
				return jsonHTTPResponse(t, http.StatusOK, githubReleaseResponse{
					TagName: "v1.2.0", Assets: testGitHubAssets(t, nil),
				}), nil
			})},
		})
		manager.appleTeamBridge = "1.1.0"
		state, _, err := manager.CheckAll(t.Context(), CheckOptions{})
		if err != nil || state.App != nil || state.Runtime.LatestVersion != "v1.2.0" {
			t.Fatalf("missing app = %+v, %v", state, err)
		}
		invalidVersion := fmt.Sprintf(`{"schema_version":%d,"app_version":"unknown"}`, appstatecontract.SchemaVersion)
		// The transport answers the bridge tag with another release, so the bridge lookup of this app fails.
		bridgeFailure := fmt.Sprintf(`{"schema_version":%d,"app_version":"1.0.0"}`, appstatecontract.SchemaVersion)
		for _, data := range []string{"{", `{"schema_version":-1}`, invalidVersion, bridgeFailure} {
			if err := os.WriteFile(manager.homePaths.AppStateFile, []byte(data), 0o600); err != nil {
				t.Fatal(err)
			}
			runtime, release, err := manager.Check(t.Context(), CheckOptions{ForceRefresh: true})
			if err != nil || runtime.Status != StatusAvailable || release == nil || release.Version != "v1.2.0" {
				t.Fatalf("Check() = %+v, %+v, %v", runtime, release, err)
			}
			state, _, err = manager.CheckAll(t.Context(), CheckOptions{})
			if target, _ := ErrorTarget(err); target != TargetApp || state.Runtime.LatestVersion != "v1.2.0" {
				t.Fatalf("CheckAll() = %+v, %v, want app error and standalone release", state, err)
			}
			snapshot, err := manager.Refresh(t.Context())
			if err != nil || snapshot.Runtime.LatestVersion != "v1.2.0" || snapshot.Aggregate != StatusAvailable {
				t.Fatalf("Refresh() = %+v, %v, want the standalone runtime", snapshot, err)
			}
			// The Web catalog translates this exact text.
			const incomplete = "The app update check did not complete. Check for updates again."
			if snapshot.App == nil || snapshot.App.Status != StatusUnsupported || snapshot.App.LastError == "" ||
				snapshot.App.Message != incomplete {
				t.Fatalf("Refresh() app = %+v, want the failed app check", snapshot.App)
			}
		}
	})

	t.Run("Should reject a beta version in the stable generation before resolving its tag", func(t *testing.T) {
		t.Parallel()
		manager, _ := newManagerWithExecutable(t, &Config{
			HTTPClient: &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
				if request.URL.String() != stableGenerationURL {
					t.Fatalf("unexpected release request %s", request.URL)
				}
				return jsonHTTPResponse(t, http.StatusOK, map[string]any{
					"encoding": "base64",
					"content": []byte(`{"operation_id":"stable","operation":"publish","version":"1.2.0-beta.1",
						"min_app_version":"1.0.0","published_at":"2026-12-25T12:00:00Z"}`),
				}), nil
			})},
		})
		manager.appleTeamBridge = "1.1.0"
		_, _, err := manager.Check(t.Context(), CheckOptions{})
		if err == nil || !strings.Contains(err.Error(), "prerelease") {
			t.Fatalf("Check() error = %v, want prerelease rejection", err)
		}
	})

	t.Run("Should reject prerelease metadata from the latest-release endpoint", func(t *testing.T) {
		t.Parallel()

		manager, _ := newManagerWithExecutable(t, &Config{
			HTTPClient: &http.Client{
				Transport: roundTripFunc(func(_ *http.Request) (*http.Response, error) {
					return jsonHTTPResponse(t, http.StatusOK, githubReleaseResponse{
						TagName:    "v1.2.0-rc.1",
						HTMLURL:    "https://github.com/compozy/compozy/releases/tag/v1.2.0-rc.1",
						Prerelease: true,
					}), nil
				}),
			},
		})

		_, err := manager.fetchLatestRelease(t.Context())
		if err == nil {
			t.Fatal("fetchLatestRelease() error = nil, want prerelease rejection")
		}
		if !strings.Contains(err.Error(), "not a stable release") {
			t.Fatalf("fetchLatestRelease() error = %v, want stable-release validation", err)
		}
	})

	t.Run("Should select the newest beta from the current release line", func(t *testing.T) {
		t.Parallel()

		now := time.Date(2026, 7, 27, 9, 0, 0, 0, time.UTC)
		manager, _ := newManagerWithExecutable(t, &Config{
			RuntimeOS:      runtimeOSLinux,
			RuntimeArch:    runtimeArchAMD64,
			CurrentVersion: "v0.3.0-beta.1",
			Now:            func() time.Time { return now },
			HTTPClient: &http.Client{
				Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
					if got := request.URL.String(); got != githubReleasesAPIURL {
						t.Fatalf("release URL = %q, want %q", got, githubReleasesAPIURL)
					}
					return jsonHTTPResponse(t, http.StatusOK, []githubReleaseResponse{
						{
							TagName:     "v0.2.15",
							HTMLURL:     "https://github.com/compozy/compozy/releases/tag/v0.2.15",
							PublishedAt: now.Add(-5 * time.Hour),
						},
						{
							TagName:     "v0.3.0-beta.2",
							HTMLURL:     "https://github.com/compozy/compozy/releases/tag/v0.3.0-beta.2",
							Prerelease:  true,
							PublishedAt: now.Add(-4 * time.Hour),
							Assets:      testGitHubAssets(t, nil),
						},
						{
							TagName:     "v0.4.0-beta.9",
							Prerelease:  true,
							PublishedAt: now.Add(-3 * time.Hour),
						},
						{
							TagName:     "v0.3.0-rc.1",
							Prerelease:  true,
							PublishedAt: now.Add(-2 * time.Hour),
						},
						{
							TagName:     "v0.3.0-beta.3",
							Draft:       true,
							Prerelease:  true,
							PublishedAt: now.Add(-time.Hour),
						},
					}), nil
				}),
			},
		})

		state, release, err := manager.Check(t.Context(), CheckOptions{ForceRefresh: true})
		if err != nil {
			t.Fatalf("Check() error = %v", err)
		}
		if release == nil || release.Version != "v0.3.0-beta.2" {
			t.Fatalf("release = %#v, want current-line beta.2", release)
		}
		if state.Status != StatusAvailable || !state.Available {
			t.Fatalf("state = %#v, want available beta update", state)
		}
		if !strings.HasSuffix(manager.cachePath(), "update-state-beta.json") {
			t.Fatalf("cachePath() = %q, want beta-specific cache", manager.cachePath())
		}
	})

	t.Run("Should move a beta install onto a newer stable release", func(t *testing.T) {
		t.Parallel()

		now := time.Date(2026, 10, 23, 9, 0, 0, 0, time.UTC)
		manager, _ := newManagerWithExecutable(t, &Config{
			RuntimeOS:      runtimeOSLinux,
			RuntimeArch:    runtimeArchAMD64,
			CurrentVersion: "v0.3.0-beta.38",
			Now:            func() time.Time { return now },
			HTTPClient: &http.Client{
				Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
					return jsonHTTPResponse(t, http.StatusOK, []githubReleaseResponse{
						{
							TagName:     "v0.4.0",
							HTMLURL:     "https://github.com/compozy/compozy/releases/tag/v0.4.0",
							PublishedAt: now.Add(-time.Hour),
							Assets:      testGitHubAssets(t, nil),
						},
						{
							TagName:     "v0.3.0-beta.38",
							Prerelease:  true,
							PublishedAt: now.Add(-24 * time.Hour),
						},
						{
							TagName:     "v0.2.15",
							PublishedAt: now.Add(-48 * time.Hour),
						},
					}), nil
				}),
			},
		})

		state, release, err := manager.Check(t.Context(), CheckOptions{ForceRefresh: true})
		if err != nil {
			t.Fatalf("Check() error = %v", err)
		}
		if release == nil || release.Version != "v0.4.0" {
			t.Fatalf("release = %#v, want stable v0.4.0", release)
		}
		if state.Status != StatusAvailable || !state.Available {
			t.Fatalf("state = %#v, want available stable update", state)
		}
		npmState := manager.composeState(installInfo{Method: string(InstallMethodNPM), Managed: true}, release, nil)
		if !strings.Contains(npmState.Recommendation, "npm install -g @compozy/cli`") {
			t.Fatalf("npm recommendation = %q, want the plain stable package", npmState.Recommendation)
		}
	})

	t.Run("Should mark Windows direct-binary installs as manual-only", func(t *testing.T) {
		t.Parallel()

		manager := &Manager{currentVersion: "v1.0.0", runtimeOS: runtimeOSWindows, runtimeArch: runtimeArchAMD64}

		release := &Release{
			Version:    "v1.1.0",
			ReleaseURL: "https://github.com/compozy/compozy/releases/tag/v1.1.0",
		}
		state := manager.composeState(installInfo{Method: string(InstallMethodDirectBinary)}, release, nil)
		if state.Status != StatusUnsupported {
			t.Fatalf("state.Status = %q, want %q", state.Status, StatusUnsupported)
		}
		if !strings.Contains(state.Recommendation, "compozy.exe") {
			t.Fatalf("state.Recommendation = %q, want Windows manual guidance", state.Recommendation)
		}
		goState := manager.composeState(
			installInfo{Method: string(InstallMethodGoInstall), Managed: true},
			release,
			nil,
		)
		if !strings.Contains(goState.Recommendation, "compozy.exe") {
			t.Fatalf("Go recommendation = %q, want Windows manual guidance", goState.Recommendation)
		}
	})

	t.Run("Should defer managed npm and go-install updates with package-specific guidance", func(t *testing.T) {
		t.Parallel()

		goBinDir := filepath.Join("dora's code", "bin")
		quotedGoBinDir := "'" + strings.ReplaceAll(goBinDir, "'", `'\''`) + "'"
		manager := &Manager{
			currentVersion: "v1.0.0", runtimeOS: runtimeOSLinux, runtimeArch: runtimeArchAMD64,
			executablePath: filepath.Join(goBinDir, "compozy"),
		}
		tests := []struct {
			name   string
			method InstallMethod
			want   string
		}{
			{
				name:   "Should recommend npm global update for npm installs",
				method: InstallMethodNPM,
				want:   "npm update -g @compozy/cli",
			},
			{
				name:   "Should replace a binary in the Go directory with the hosted installer",
				method: InstallMethodGoInstall,
				want: "Use `curl -fsSL https://compozy.com/install.sh | sh -s -- --version v1.1.0 --skip-bootstrap --dir " +
					quotedGoBinDir + "`.",
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				state := manager.composeState(
					installInfo{Method: string(tc.method), Managed: true},
					&Release{Version: "v1.1.0"},
					nil,
				)
				if state.Status != StatusAvailable || !state.Managed {
					t.Fatalf("state = %#v, want deferred managed update", state)
				}
				if !strings.Contains(state.Recommendation, tc.want) {
					t.Fatalf("state.Recommendation = %q, want %q", state.Recommendation, tc.want)
				}
			})
		}
	})

	t.Run("Should update a Linux package from the release files unless its manager is declared", func(t *testing.T) {
		t.Parallel()

		const downloads = "https://github.com/compozy/compozy/releases/download/v1.1.0/"
		release := &Release{
			Version:    "v1.1.0",
			ReleaseURL: "https://github.com/compozy/compozy/releases/tag/v1.1.0",
		}
		for _, name := range []string{
			"CompozyOS-1.1.0-linux-x64.deb",
			"compozy-1.1.0-1.aarch64.rpm",
			"compozy-1.1.0-1.x86_64.rpm.sbom.json",
			"compozy-1.1.0-1.x86_64.rpm",
			"CompozyOS-1.1.0-linux-x64.pacman",
			"compozy-1.1.0-1-aarch64.pkg.tar.zst",
			"compozy-1.1.0-1-x86_64.pkg.tar.zst.sbom.json",
			"compozy-1.1.0-1-x86_64.pkg.tar.zst",
			"compozy_1.1.0_amd64.deb.sbom.json",
			"compozy_1.1.0_amd64.deb",
			"compozy_1.1.0_arm64.deb",
		} {
			release.Assets = append(release.Assets, ReleaseAsset{Name: name, DownloadURL: downloads + name})
		}
		tests := []struct {
			name     string
			declared string
			tools    []string
			arch     string
			want     string
		}{
			{
				name:  "Should download and install the .deb file on amd64",
				tools: []string{"dpkg"},
				arch:  runtimeArchAMD64,
				want: "Use `curl -fLO " + downloads + "compozy_1.1.0_amd64.deb && " +
					"sudo apt install ./compozy_1.1.0_amd64.deb`.",
			},
			{
				name:  "Should download and install the .deb file on arm64",
				tools: []string{"dpkg"},
				arch:  runtimeArchARM64,
				want: "Use `curl -fLO " + downloads + "compozy_1.1.0_arm64.deb && " +
					"sudo apt install ./compozy_1.1.0_arm64.deb`.",
			},
			{
				name:  "Should install the .rpm file with dnf",
				tools: []string{"rpm", "dnf"},
				arch:  runtimeArchAMD64,
				want:  "Use `sudo dnf install " + downloads + "compozy-1.1.0-1.x86_64.rpm`.",
			},
			{
				name:  "Should install the .rpm file with rpm when dnf is absent",
				tools: []string{"rpm"},
				arch:  runtimeArchARM64,
				want:  "Use `sudo rpm -U " + downloads + "compozy-1.1.0-1.aarch64.rpm`.",
			},
			{
				name:  "Should install the .pkg.tar.zst file with pacman on amd64",
				tools: []string{"pacman"},
				arch:  runtimeArchAMD64,
				want: "Use `curl -fLO " + downloads + "compozy-1.1.0-1-x86_64.pkg.tar.zst && " +
					"sudo pacman -U ./compozy-1.1.0-1-x86_64.pkg.tar.zst`.",
			},
			{
				name:  "Should install the .pkg.tar.zst file with pacman on arm64",
				tools: []string{"pacman"},
				arch:  runtimeArchARM64,
				want: "Use `curl -fLO " + downloads + "compozy-1.1.0-1-aarch64.pkg.tar.zst && " +
					"sudo pacman -U ./compozy-1.1.0-1-aarch64.pkg.tar.zst`.",
			},
			{
				name:     "Should point a declared pacman install at the release package",
				declared: "archlinux",
				tools:    []string{"pacman"},
				arch:     runtimeArchAMD64,
				want: "Download the CompozyOS package for this computer from " + release.ReleaseURL +
					" and install it with your package manager.",
			},
			{
				name:     "Should keep the repository command of a declared manager",
				declared: "apt",
				tools:    []string{"dpkg"},
				arch:     runtimeArchAMD64,
				want:     "Use `sudo apt update && sudo apt upgrade compozy`.",
			},
			{
				name:  "Should link the release when it has no package for the architecture",
				tools: []string{"dpkg"},
				arch:  "riscv64",
				want: "Download the CompozyOS package for this computer from " + release.ReleaseURL +
					" and install it with your package manager.",
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				manager := testManager(t, &Config{
					RuntimeOS:   runtimeOSLinux,
					RuntimeArch: tc.arch,
					ExecutablePath: func() (string, error) {
						return managedPathUsrBin, nil
					},
					Getenv: func(key string) string {
						if key == ManagedEnvName {
							return tc.declared
						}
						return ""
					},
					LookPath: func(name string) (string, error) {
						if slices.Contains(tc.tools, name) {
							return "/usr/bin/" + name, nil
						}
						return "", os.ErrNotExist
					},
					RunCommand: func(context.Context, string, ...string) (string, error) {
						return "compozy", nil
					},
				})
				install, err := manager.detectInstall(t.Context())
				if err != nil {
					t.Fatalf("detectInstall() error = %v", err)
				}
				state := manager.composeState(install, release, nil)
				if state.Status != StatusAvailable || !state.Managed {
					t.Fatalf("state = %#v, want deferred managed update", state)
				}
				if state.Recommendation != tc.want {
					t.Fatalf("state.Recommendation = %q, want %q", state.Recommendation, tc.want)
				}
			})
		}
	})

	t.Run("Should self-apply a desktop-owned runtime", func(t *testing.T) {
		t.Parallel()

		manager := &Manager{currentVersion: "v1.0.0", runtimeOS: runtimeOSLinux, runtimeArch: runtimeArchAMD64}
		state := manager.composeState(
			installInfo{Method: string(InstallMethodDesktopApp)},
			&Release{Version: "v1.1.0"},
			nil,
		)
		if !state.Supported || state.Managed || state.Status != StatusAvailable ||
			state.Recommendation != "Run `compozy update`." {
			t.Fatalf("desktop state = %#v, want supported self-apply", state)
		}
	})

	t.Run("Should keep beta recommendations on beta-capable distribution paths", func(t *testing.T) {
		t.Parallel()

		manager := &Manager{
			currentVersion: "v0.3.0-beta.1", releaseTrack: releaseTrackBeta,
			runtimeOS: runtimeOSLinux, runtimeArch: runtimeArchAMD64,
		}
		tests := []struct {
			name      string
			method    InstallMethod
			want      string
			forbidden string
		}{
			{
				name:   "Should keep a selected beta on the npm beta tag",
				method: InstallMethodNPM,
				want:   "npm install -g @compozy/cli@beta",
			},
			{
				name:   "Should pin the exact beta for Go installs",
				method: InstallMethodGoInstall,
				want:   "curl -fsSL https://compozy.com/install.sh | sh -s -- --version v0.3.0-beta.2 ",
			},
			{
				name:      "Should route Homebrew beta users to the hosted installer",
				method:    InstallMethodHomebrew,
				want:      "curl -fsSL https://compozy.com/install.sh | sh",
				forbidden: "brew ",
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				state := manager.composeState(
					installInfo{Method: string(tc.method), Managed: true},
					&Release{Version: "v0.3.0-beta.2"},
					nil,
				)
				if state.Status != StatusAvailable || !state.Managed {
					t.Fatalf("state = %#v, want deferred managed beta update", state)
				}
				if !strings.Contains(state.Recommendation, tc.want) {
					t.Fatalf("state.Recommendation = %q, want %q", state.Recommendation, tc.want)
				}
				if tc.forbidden != "" && strings.Contains(state.Recommendation, tc.forbidden) {
					t.Fatalf("state.Recommendation = %q, must not contain %q", state.Recommendation, tc.forbidden)
				}
			})
		}
	})

	t.Run("Should suppress automatic app checks after an archived installer failure", func(t *testing.T) {
		t.Parallel()

		archived := &Operation{
			LastError: "installer exited before relaunch",
			App: &AppOperationState{
				ToVersion:           "v1.2.0",
				AttemptID:           "attempt-2",
				Phase:               PhaseFailed,
				ConsecutiveFailures: 2,
			},
		}
		background := &AppTrackState{
			Status: StatusAvailable, CurrentVersion: "v1.1.0", LatestVersion: "v1.2.0",
		}
		applyArchivedAppFailure(background, archived, false)
		if background.Status != StatusFailed || background.AttemptID != "attempt-2" ||
			background.LastError != archived.LastError || !strings.Contains(background.Message, "paused") {
			t.Fatalf("background app state = %#v, want archived failure suppression", background)
		}

		manual := &AppTrackState{
			Status: StatusAvailable, CurrentVersion: "v1.1.0", LatestVersion: "v1.2.0",
		}
		applyArchivedAppFailure(manual, archived, true)
		if manual.Status != StatusAvailable || manual.AttemptID != "" || manual.LastError != "" {
			t.Fatalf("manual app state = %#v, want recovery to remain available", manual)
		}

		updated := &AppTrackState{
			Status: StatusUpToDate, CurrentVersion: "v1.2.0", LatestVersion: "v1.2.0",
		}
		applyArchivedAppFailure(updated, archived, false)
		if updated.Status != StatusUpToDate || updated.AttemptID != "" || updated.LastError != "" {
			t.Fatalf("updated app state = %#v, want stale failure ignored", updated)
		}
		if got := consecutiveAppFailures("v1.1.0", archived); got != 2 {
			t.Fatalf("consecutiveAppFailures(old version) = %d, want 2", got)
		}
		if got := consecutiveAppFailures("v1.2.0", archived); got != 0 {
			t.Fatalf("consecutiveAppFailures(updated version) = %d, want 0", got)
		}
	})

	t.Run("Should select only the platform-supported desktop updater asset", func(t *testing.T) {
		t.Parallel()

		release := &Release{
			Version: "v1.2.0",
			Assets: []ReleaseAsset{
				{Name: "CompozyOS-1.2.0-mac-arm64-debug.zip"},
				{Name: "CompozyOS-1.2.0-mac-arm64.dmg"},
				{Name: "CompozyOS-1.2.0-mac-arm64.zip"},
				{Name: "CompozyOS-1.2.0-mac-x64.zip"},
				{Name: "CompozyOS-1.2.0-linux-x64.AppImage"},
				{Name: "CompozyOS-1.2.0-win-x64.exe"},
				{Name: "compozy_darwin_x86_64.tar.gz"},
				{Name: checksumsAssetName},
				{Name: checksumsBundleAssetName},
				{Name: compatibilityAssetName},
			},
		}
		mac := &Manager{runtimeOS: runtimeOSDarwin, runtimeArch: runtimeArchARM64}
		macAsset, err := mac.resolveAppReleaseAsset(t.Context(), release, "")
		if err != nil {
			t.Fatalf("resolveAppReleaseAsset(macOS) error = %v", err)
		}
		if macAsset.Name != "CompozyOS-1.2.0-mac-arm64.zip" {
			t.Fatalf("resolveAppReleaseAsset(macOS) = %q, want zip", macAsset.Name)
		}
		for _, tc := range []struct {
			name   string
			output string
			err    error
			asset  string
		}{
			{name: "Should match Apple Silicon hardware under Rosetta", output: "1\n", asset: "arm64"},
			{name: "Should retain Intel app on Intel hardware", output: "0\n", asset: "x64"},
			{name: "Should retain Intel app when hardware cannot be probed", err: errors.New("sysctl unavailable"), asset: "x64"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				manager := &Manager{
					runtimeOS: runtimeOSDarwin, runtimeArch: runtimeArchAMD64,
					runCommand: func(ctx context.Context, name string, args ...string) (string, error) {
						if name != "/usr/sbin/sysctl" || !slices.Equal(args, []string{"-n", "hw.optional.arm64"}) {
							t.Fatalf("hardware probe = %s %v, want Apple Silicon capability", name, args)
						}
						if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > time.Second {
							t.Fatal("hardware probe must have a bounded lifetime")
						}
						return tc.output, tc.err
					},
				}
				asset, err := manager.resolveAppReleaseAsset(t.Context(), release, "")
				if err != nil || asset.Name != "CompozyOS-1.2.0-mac-"+tc.asset+".zip" {
					t.Fatalf("resolveAppReleaseAsset() = %q, %v, want %s app", asset.Name, err, tc.asset)
				}
				assets, err := manager.resolvePlanReleaseAssets(release, true)
				if err != nil || assets.archive.Name != "compozy_darwin_x86_64.tar.gz" {
					t.Fatalf("runtime archive = %q, %v, want unchanged amd64", assets.archive.Name, err)
				}
			})
		}

		linux := &Manager{runtimeOS: runtimeOSLinux, runtimeArch: runtimeArchAMD64}
		linuxAsset, err := linux.resolveAppReleaseAsset(t.Context(), release, "")
		if err != nil {
			t.Fatalf("resolveAppReleaseAsset(Linux) error = %v", err)
		}
		if linuxAsset.Name != "CompozyOS-1.2.0-linux-x64.AppImage" {
			t.Fatalf("resolveAppReleaseAsset(Linux) = %q, want AppImage", linuxAsset.Name)
		}
		packaged := &Release{Version: "v0.8.23", Assets: []ReleaseAsset{
			{Name: "CompozyOS-0.8.23-linux-x64.AppImage"},
			{Name: "CompozyOS-0.8.23-linux-x64.deb"},
			{Name: "CompozyOS-0.8.23-linux-x64.pacman"},
		}}
		appImageOnly := &Release{Version: "0.8.23", Assets: packaged.Assets[:1]}
		for _, tc := range []struct {
			name        string
			release     *Release
			packageType PackageType
			asset       string
			wantErr     string
		}{
			{
				name: "plan the deb asset for a deb install", release: packaged, packageType: PackageTypeDeb,
				asset: "CompozyOS-0.8.23-linux-x64.deb",
			},
			{
				name: "plan the pacman asset for a pacman install", release: packaged,
				packageType: PackageTypePacman, asset: "CompozyOS-0.8.23-linux-x64.pacman",
			},
			{
				name: "plan the AppImage for an AppImage install", release: packaged,
				packageType: PackageTypeAppImage, asset: "CompozyOS-0.8.23-linux-x64.AppImage",
			},
			{
				name: "plan the AppImage without a package type", release: packaged,
				asset: "CompozyOS-0.8.23-linux-x64.AppImage",
			},
			{
				name: "refuse a deb install when the release lacks the deb", release: appImageOnly,
				packageType: PackageTypeDeb,
				wantErr:     `release "0.8.23" does not publish CompozyOS-0.8.23-linux-x64.deb for amd64`,
			},
			{
				name: "refuse a pacman install when the release lacks the pacman", release: appImageOnly,
				packageType: PackageTypePacman,
				wantErr:     `release "0.8.23" does not publish CompozyOS-0.8.23-linux-x64.pacman for amd64`,
			},
			{
				name: "refuse an rpm install", release: packaged, packageType: PackageTypeRPM,
				wantErr: `release "v0.8.23" does not publish a desktop rpm package for amd64`,
			},
		} {
			t.Run("Should "+tc.name, func(t *testing.T) {
				t.Parallel()
				asset, err := linux.resolveAppReleaseAsset(t.Context(), tc.release, tc.packageType)
				if tc.wantErr != "" {
					if err == nil || !strings.Contains(err.Error(), tc.wantErr) || asset.Name != "" {
						t.Fatalf("resolveAppReleaseAsset() = %q, %v, want error containing %q",
							asset.Name, err, tc.wantErr)
					}
					return
				}
				if err != nil || asset.Name != tc.asset {
					t.Fatalf("resolveAppReleaseAsset() = %q, %v, want %s", asset.Name, err, tc.asset)
				}
			})
		}

		linuxARM := &Manager{runtimeOS: runtimeOSLinux, runtimeArch: runtimeArchARM64}
		if _, err := linuxARM.resolveAppReleaseAsset(t.Context(), release, ""); err == nil ||
			!strings.Contains(err.Error(), "unsupported on linux/arm64") {
			t.Fatalf("resolveAppReleaseAsset(Linux ARM) error = %v, want unsupported", err)
		}

		windows := &Manager{runtimeOS: runtimeOSWindows, runtimeArch: runtimeArchAMD64}
		asset, err := windows.resolveAppReleaseAsset(t.Context(), release, "")
		if err != nil || asset.Name != "CompozyOS-1.2.0-win-x64.exe" {
			t.Fatalf("resolveAppReleaseAsset(Windows) = %q, %v, want NSIS installer", asset.Name, err)
		}
		windowsARM := &Manager{runtimeOS: runtimeOSWindows, runtimeArch: runtimeArchARM64}
		if _, err := windowsARM.resolveAppReleaseAsset(t.Context(), release, ""); err == nil {
			t.Fatal("resolveAppReleaseAsset(Windows arm64) must reject an unpublished native architecture")
		}
	})

	t.Run("Should plan the package format the desktop app state reports", func(t *testing.T) {
		t.Parallel()

		for _, tc := range []struct {
			raw   string
			want  PackageType
			asset string
		}{
			{raw: "deb", want: PackageTypeDeb, asset: "CompozyOS-0.8.23-linux-x64.deb"},
			{raw: "pacman", want: PackageTypePacman, asset: "CompozyOS-0.8.23-linux-x64.pacman"},
			{raw: "", asset: "CompozyOS-0.8.23-linux-x64.AppImage"},
			{raw: "snap", asset: "CompozyOS-0.8.23-linux-x64.AppImage"},
		} {
			t.Run("Should plan "+tc.asset+" for package type "+strconv.Quote(tc.raw), func(t *testing.T) {
				t.Parallel()
				manager, _ := newManagerWithExecutable(
					t,
					&Config{RuntimeOS: runtimeOSLinux, RuntimeArch: runtimeArchAMD64},
				)
				appState, err := json.Marshal(appStateSnapshot{
					SchemaVersion: appstatecontract.SchemaVersion, AppVersion: "0.8.22", PackageType: tc.raw,
				})
				if err != nil {
					t.Fatal(err)
				}
				if err := os.MkdirAll(filepath.Dir(manager.homePaths.AppStateFile), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(manager.homePaths.AppStateFile, appState, 0o600); err != nil {
					t.Fatal(err)
				}
				app, err := manager.readAppTrack("")
				if err != nil || app == nil || app.PackageType != tc.want {
					t.Fatalf("readAppTrack() = %+v, %v, want package type %q", app, err, tc.want)
				}
				status, err := json.Marshal(app)
				if err != nil {
					t.Fatal(err)
				}
				wantField, present := `"package_type"`, false
				if tc.want != "" {
					wantField, present = `"package_type":"`+string(tc.want)+`"`, true
				}
				if strings.Contains(string(status), wantField) != present {
					t.Fatalf("app status JSON = %s, want package_type %q", status, tc.want)
				}

				release := &Release{Version: "v0.8.23"}
				var checksums strings.Builder
				for _, ext := range []string{"AppImage", "deb", "pacman"} {
					name := "CompozyOS-0.8.23-linux-x64." + ext
					release.Assets = append(release.Assets, ReleaseAsset{Name: name})
					if _, err := fmt.Fprintf(&checksums, "%s  %s\n", sha256Hex([]byte(name)), name); err != nil {
						t.Fatal(err)
					}
				}
				checksumsPath := filepath.Join(t.TempDir(), checksumsAssetName)
				if err := os.WriteFile(checksumsPath, []byte(checksums.String()), 0o600); err != nil {
					t.Fatal(err)
				}
				planned, err := manager.plannedAppState(t.Context(), operationPlan{
					state:      MultiState{App: app},
					release:    release,
					downloaded: downloadedReleaseArtifacts{checksumsPath: checksumsPath},
				})
				if err != nil || planned.Asset != tc.asset || planned.Digest != "sha256:"+sha256Hex([]byte(tc.asset)) {
					t.Fatalf(
						"plannedAppState() = %+v, %v, want %s with its signed catalog digest",
						planned,
						err,
						tc.asset,
					)
				}
			})
		}
	})

	t.Run("Should omit the runtime payload from app-only planning downloads", func(t *testing.T) {
		t.Parallel()

		var requested []string
		manager, _ := newManagerWithExecutable(t, &Config{
			RuntimeOS: runtimeOSLinux, RuntimeArch: runtimeArchAMD64,
			HTTPClient: &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
				requested = append(requested, request.URL.String())
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     make(http.Header),
					Body:       io.NopCloser(strings.NewReader("verified support artifact")),
				}, nil
			})},
		})
		release := &Release{Version: "v1.2.0", Assets: []ReleaseAsset{
			{Name: checksumsAssetName, DownloadURL: "https://downloads.example/checksums"},
			{Name: checksumsBundleAssetName, DownloadURL: "https://downloads.example/bundle"},
			{Name: compatibilityAssetName, DownloadURL: "https://downloads.example/compatibility"},
			{Name: "CompozyOS-1.2.0-linux-x64.AppImage", DownloadURL: "https://downloads.example/app"},
		}}
		assets, err := manager.resolvePlanReleaseAssets(release, false)
		if err != nil {
			t.Fatalf("resolvePlanReleaseAssets(app-only) error = %v", err)
		}
		if assets.archive.Name != "" {
			t.Fatalf("app-only archive = %#v, want omitted", assets.archive)
		}
		if _, err := manager.downloadReleaseArtifacts(t.Context(), t.TempDir(), assets, nil); err != nil {
			t.Fatalf("downloadReleaseArtifacts(app-only) error = %v", err)
		}
		if len(requested) != 3 {
			t.Fatalf("app-only download requests = %v, want three support artifacts", requested)
		}
		for _, requestURL := range requested {
			if requestURL == "https://downloads.example/app" {
				t.Fatalf("app-only planning downloaded install payload: %s", requestURL)
			}
		}
	})

	for _, tc := range []struct {
		name        string
		targets     []Target
		minApp      string
		wantTargets []Target
	}{
		{"Should record the bridge ZIP when only the app updates", []Target{TargetApp}, "v1.1.0", []Target{TargetApp}},
		{
			"Should verify and record each release in a split update",
			[]Target{TargetRuntime, TargetApp}, "v1.0.0", []Target{TargetRuntime, TargetApp},
		},
		{
			"Should install only the bridge when the promoted runtime needs it",
			[]Target{TargetRuntime, TargetApp}, "v1.1.0", []Target{TargetApp},
		},
		{
			"Should plan a standalone runtime despite unreadable app state",
			[]Target{TargetRuntime}, "v1.1.0", []Target{TargetRuntime},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			verifier := &stubBundleVerifier{}
			manager, _ := newManagerWithExecutable(t, &Config{
				RuntimeOS: runtimeOSDarwin, RuntimeArch: runtimeArchARM64, CurrentVersion: "1.1.0",
				Now: func() time.Time { return testOperationNow }, BundleVerifier: verifier,
			})
			manager.operationStore.now = manager.now
			manager.appleTeamBridge = "1.1.0"
			writeMacAppVersion(t, manager, "1.0.0")
			if !slices.Contains(tc.targets, TargetApp) {
				if err := os.WriteFile(manager.homePaths.AppStateFile, []byte("{"), 0o600); err != nil {
					t.Fatal(err)
				}
			}

			const zip = "CompozyOS-1.1.0-mac-arm64.zip"
			appDigest := sha256Hex([]byte("bridge app"))
			promoted := []byte("promoted runtime")
			bridge, _, bridgeServer := newReleaseFixtureServer(t, manager, assetFixture{
				checksumsBody: fmt.Appendf(nil, "%s  %s\n", appDigest, zip),
				bundleBody:    []byte("{}"),
			})
			t.Cleanup(bridgeServer.Close)
			bridge.Assets = append(bridge.Assets, ReleaseAsset{Name: zip, DownloadURL: bridgeServer.URL + "/app"})
			channel, archive, channelServer := newReleaseFixtureServer(t, manager, assetFixture{
				archiveBody: promoted, bundleBody: []byte("{}"),
				compatibilityBody: fmt.Appendf(nil, `{"runtime_version":"v1.2.0","min_app_version":%q}`, tc.minApp),
			})
			t.Cleanup(channelServer.Close)
			channel.Version = "v1.2.0"
			manager.httpClient = &http.Client{
				Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
					if request.URL.Host != "api.github.com" {
						return channelServer.Client().Transport.RoundTrip(request)
					}
					if request.URL.String() == stableGenerationURL {
						return stableGenerationResponse(t, "1.2.0"), nil
					}
					for _, release := range []*Release{bridge, channel} {
						if request.URL.Path != "/repos/compozy/compozy/releases/tags/"+release.Version {
							continue
						}
						payload := githubReleaseResponse{TagName: release.Version}
						for _, asset := range release.Assets {
							payload.Assets = append(payload.Assets, githubAssetResponse{
								Name: asset.Name, BrowserDownloadURL: asset.DownloadURL,
							})
						}
						return jsonHTTPResponse(t, http.StatusOK, payload), nil
					}
					return nil, fmt.Errorf("unexpected request %s", request.URL)
				}),
			}
			request, err := manager.PlanOperation(
				t.Context(),
				ActorCLI,
				tc.targets,
				operationTestRequest(testOperationNow).Holder,
			)
			if err != nil {
				t.Fatal(err)
			}
			operation, err := manager.AcquireOperation(t.Context(), request)
			if err != nil {
				t.Fatal(err)
			}
			recorded, err := manager.operationStore.Read(t.Context())
			if err != nil || recorded == nil || recorded.ID != operation.ID || verifier.calls != len(tc.targets) {
				t.Fatalf("recorded = %+v, err %v, verified catalogs %d", recorded, err, verifier.calls)
			}
			if !slices.Equal(recorded.Targets, tc.wantTargets) ||
				(recorded.Runtime != nil) != slices.Contains(tc.wantTargets, TargetRuntime) {
				t.Fatalf("recorded = %+v, want targets %v", recorded, tc.wantTargets)
			}
			if slices.Contains(tc.wantTargets, TargetApp) &&
				(recorded.App == nil || recorded.App.ReleaseTag != "v1.1.0" ||
					recorded.App.ToVersion != "v1.1.0" || recorded.App.Asset != zip || recorded.App.Digest != "sha256:"+appDigest) {
				t.Fatalf("recorded app = %+v, want bridge identity", recorded.App)
			}
			if slices.Contains(tc.wantTargets, TargetRuntime) &&
				(recorded.Runtime == nil || recorded.Runtime.ReleaseTag != "v1.2.0" ||
					recorded.Runtime.ToVersion != "v1.2.0" || recorded.Runtime.Asset != archive ||
					recorded.Runtime.Digest != "sha256:"+sha256Hex(promoted)) {
				t.Fatalf("recorded runtime = %+v, want promoted identity", recorded.Runtime)
			}
		})
	}

	t.Run("Should plan desktop-owned joint updates through the app bundle", func(t *testing.T) {
		t.Parallel()

		for _, tc := range []struct {
			name           string
			desktopOwned   bool
			managed        string
			currentVersion string
			appVersion     string
			targets        []Target
			wantTargets    []Target
			wantError      string
		}{
			{
				name: "Should plan only the app when its bundle owns both requested updates", desktopOwned: true,
				targets: []Target{TargetRuntime, TargetApp}, wantTargets: []Target{TargetApp},
			},
			{
				name: "Should preserve an explicit desktop runtime-only request", desktopOwned: true,
				targets: []Target{TargetRuntime}, wantTargets: []Target{TargetRuntime},
			},
			{
				name: "Should preserve a joint update for an independently installed runtime", appVersion: "v1.0.0",
				targets: []Target{TargetRuntime, TargetApp}, wantTargets: []Target{TargetRuntime, TargetApp},
			},
			{
				name: "Should plan only the app when the runtime needs a newer app", appVersion: "v0.9.0",
				targets: []Target{TargetRuntime, TargetApp}, wantTargets: []Target{TargetApp},
			},
			{
				name:    "Should preserve a standalone runtime update",
				targets: []Target{TargetRuntime}, wantTargets: []Target{TargetRuntime},
			},
			{
				name: "Should preserve managed runtime refusal before collapsing targets", desktopOwned: true,
				managed: string(InstallMethodDesktopApp), targets: []Target{TargetRuntime, TargetApp},
				wantError: "runtime is not eligible",
			},
			{
				name: "Should preserve app eligibility checks before collapsing targets", desktopOwned: true,
				appVersion: "v1.1.0", targets: []Target{TargetRuntime, TargetApp},
				wantError: "desktop app update is not available",
			},
			{
				name: "Should preserve runtime eligibility checks before collapsing targets", desktopOwned: true,
				currentVersion: "v1.1.0", appVersion: "v1.0.0", targets: []Target{TargetRuntime, TargetApp},
				wantError: "runtime is not eligible",
			},
			{
				name: "Should preserve target order validation before collapsing targets", desktopOwned: true,
				targets: []Target{TargetApp, TargetRuntime}, wantError: "runtime must be the first target",
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				paths, err := compozyconfig.ResolveHomePathsFrom(filepath.Join(t.TempDir(), "home"))
				if err != nil {
					t.Fatal(err)
				}
				binaryPath := filepath.Join(paths.BinDir, compozyBinaryName)
				if err := os.MkdirAll(paths.BinDir, 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(binaryPath, []byte("current-runtime"), 0o700); err != nil {
					t.Fatal(err)
				}
				if tc.desktopOwned {
					if err := WriteDesktopProvenance(paths, binaryPath, DesktopProvenanceMetadata{
						AppVersion: "v1.0.0", Channel: "beta", RuntimeVersion: "v1.0.0",
					}); err != nil {
						t.Fatal(err)
					}
				}
				if tc.appVersion != "" {
					appState, err := json.Marshal(appStateSnapshot{
						SchemaVersion: appstatecontract.SchemaVersion, AppVersion: tc.appVersion,
					})
					if err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(paths.AppStateFile, appState, 0o600); err != nil {
						t.Fatal(err)
					}
				}
				verifier := &stubBundleVerifier{}
				manager, _ := newManagerWithExecutable(t, &Config{
					HomePaths: paths, CurrentVersion: tc.currentVersion,
					RuntimeOS: runtimeOSDarwin, RuntimeArch: runtimeArchARM64,
					ExecutablePath: func() (string, error) { return binaryPath, nil },
					Getenv: func(key string) string {
						if key == ManagedEnvName {
							return tc.managed
						}
						return ""
					},
					Now: func() time.Time { return testOperationNow }, BundleVerifier: verifier,
				})
				manager.operationStore.now = manager.now
				archiveBody := createTarGzBinary(t, compozyBinaryName, []byte("new-runtime"), 0o755)
				archiveName, err := ArchiveAssetName(manager.runtimeOS, manager.runtimeArch)
				if err != nil {
					t.Fatal(err)
				}
				appAsset := "CompozyOS-1.1.0-mac-arm64.zip"
				appDigest := sha256Hex([]byte("new-app"))
				release, _, server := newReleaseFixtureServer(t, manager, assetFixture{
					archiveBody: archiveBody, bundleBody: []byte(`{}`),
					checksumsBody: fmt.Appendf(nil, "%s  %s\n%s  %s\n",
						sha256Hex(archiveBody), archiveName, appDigest, appAsset),
				})
				t.Cleanup(server.Close)
				release.Assets = append(release.Assets, ReleaseAsset{Name: appAsset, DownloadURL: server.URL + "/app"})
				payload := githubReleaseResponse{TagName: release.Version, HTMLURL: release.ReleaseURL}
				for _, asset := range release.Assets {
					payload.Assets = append(payload.Assets, githubAssetResponse{
						Name: asset.Name, BrowserDownloadURL: asset.DownloadURL,
					})
				}
				var archiveRequests, supportRequests atomic.Int32
				manager.httpClient = &http.Client{
					Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
						if request.URL.Host == "api.github.com" {
							return jsonHTTPResponse(t, http.StatusOK, payload), nil
						}
						if request.URL.Path == "/archive" {
							archiveRequests.Add(1)
						} else {
							supportRequests.Add(1)
						}
						return server.Client().Transport.RoundTrip(request)
					}),
				}
				targets := slices.Clone(tc.targets)
				request, err := manager.PlanOperation(
					t.Context(),
					ActorWeb,
					targets,
					operationTestRequest(testOperationNow).Holder,
				)
				if !slices.Equal(targets, tc.targets) {
					t.Fatalf("caller targets = %v, want unchanged %v", targets, tc.targets)
				}
				if tc.wantError != "" {
					if err == nil || !strings.Contains(err.Error(), tc.wantError) {
						t.Fatalf("PlanOperation() error = %v, want %q", err, tc.wantError)
					}
					if verifier.calls != 0 || archiveRequests.Load() != 0 || supportRequests.Load() != 0 {
						t.Fatal("invalid plan acquired release artifacts")
					}
					return
				}
				if err != nil {
					t.Fatalf("PlanOperation() error = %v", err)
				}
				if !slices.Equal(request.Targets, tc.wantTargets) {
					t.Errorf("planned targets = %v, want %v", request.Targets, tc.wantTargets)
				}
				wantRuntime := slices.Contains(tc.wantTargets, TargetRuntime)
				if (request.Runtime != nil) != wantRuntime || archiveRequests.Load() != 0 {
					t.Errorf("runtime plan = %#v, archive requests = %d, want runtime=%t and no archive download",
						request.Runtime, archiveRequests.Load(), wantRuntime)
				}
				if wantRuntime && request.Runtime != nil && request.Runtime.Digest != "sha256:"+sha256Hex(archiveBody) {
					t.Errorf("runtime digest = %q, want the digest of the signed catalog", request.Runtime.Digest)
				}
				if verifier.calls != 1 || supportRequests.Load() != 3 {
					t.Errorf(
						"verification calls = %d, support requests = %d, want 1 and 3",
						verifier.calls,
						supportRequests.Load(),
					)
				}
				if slices.Contains(tc.wantTargets, TargetApp) &&
					(request.App == nil || request.App.Digest != "sha256:"+appDigest) {
					t.Fatalf("app plan = %#v, want verified release digest", request.App)
				}
				operation, err := manager.AcquireOperation(t.Context(), request)
				if err != nil {
					t.Fatalf("AcquireOperation() error = %v", err)
				}
				if !slices.Equal(operation.Targets, tc.wantTargets) || operation.ActiveTarget != tc.wantTargets[0] {
					t.Errorf(
						"acquired targets = %v, active = %q, want %v",
						operation.Targets,
						operation.ActiveTarget,
						tc.wantTargets,
					)
				}
			})
		}
	})

	t.Run("Should reject invalid planner identity before network work", func(t *testing.T) {
		t.Parallel()

		var requests atomic.Int32
		manager, _ := newManagerWithExecutable(t, &Config{
			HTTPClient: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
				requests.Add(1)
				return nil, errors.New("unexpected network request")
			})},
		})
		_, err := manager.PlanOperation(t.Context(), Actor("invalid"), []Target{TargetRuntime}, Holder{})
		if err == nil || !strings.Contains(err.Error(), "invalid requester") {
			t.Fatalf("PlanOperation(invalid identity) error = %v, want requester refusal", err)
		}
		if got := requests.Load(); got != 0 {
			t.Fatalf("planner network requests = %d, want zero", got)
		}
	})
}

func stableGenerationResponse(t *testing.T, version string) *http.Response {
	t.Helper()
	generation := fmt.Appendf(nil, `{"operation_id":"stable","operation":"publish","version":%q,
		"min_app_version":"1.0.0","published_at":"2026-12-25T12:00:00Z"}`, version)
	return jsonHTTPResponse(t, http.StatusOK, map[string]any{"content": generation, "encoding": "base64"})
}

func writeMacAppVersion(t *testing.T, manager *Manager, version string) {
	t.Helper()
	data, err := json.Marshal(appStateSnapshot{SchemaVersion: appstatecontract.SchemaVersion, AppVersion: version})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(manager.homePaths.AppStateFile), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manager.homePaths.AppStateFile, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestManagerFetchGitHubJSONCleanup(t *testing.T) {
	t.Parallel()

	t.Run("Should bound early response draining and preserve status and close failures", func(t *testing.T) {
		t.Parallel()

		closeErr := errors.New("close response")
		body := &updateReadCloserProbe{
			reader:   strings.NewReader(strings.Repeat("x", int(maxUpdateResponseDrainBytes)+1)),
			closeErr: closeErr,
		}
		manager, _ := newManagerWithExecutable(t, &Config{
			HTTPClient: &http.Client{
				Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
					return &http.Response{
						StatusCode: http.StatusInternalServerError,
						Status:     "500 Internal Server Error",
						Body:       body,
					}, nil
				}),
			},
		})

		var release githubReleaseResponse
		err := manager.fetchGitHubJSON(t.Context(), "https://example.invalid/releases", &release)
		if err == nil {
			t.Fatal("fetchGitHubJSON() error = nil, want status and close failures")
		}
		if !strings.Contains(err.Error(), "500 Internal Server Error") {
			t.Fatalf("fetchGitHubJSON() error = %v, want status failure", err)
		}
		if !errors.Is(err, closeErr) {
			t.Fatalf("fetchGitHubJSON() error = %v, want close failure", err)
		}
		if !body.closed {
			t.Fatal("response body closed = false, want true")
		}
		if body.read != maxUpdateResponseDrainBytes {
			t.Fatalf("response body bytes drained = %d, want %d", body.read, maxUpdateResponseDrainBytes)
		}
	})

	t.Run("Should join early response drain and close failures", func(t *testing.T) {
		t.Parallel()

		drainErr := errors.New("drain cleanup-sentinel")
		closeErr := errors.New("close cleanup-sentinel")
		body := &updateReadCloserProbe{
			reader:   iotest.ErrReader(drainErr),
			closeErr: closeErr,
		}
		manager, _ := newManagerWithExecutable(t, &Config{
			Getenv: func(string) string { return "cleanup-sentinel" },
			HTTPClient: &http.Client{
				Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
					return &http.Response{
						StatusCode: http.StatusInternalServerError,
						Status:     "500 Internal Server Error",
						Body:       body,
					}, nil
				}),
			},
		})

		manager.githubCredentials = githubauth.NewResolver(manager.getenv)
		var release githubReleaseResponse
		err := manager.fetchGitHubJSON(t.Context(), "https://api.github.com/releases", &release)
		if err == nil {
			t.Fatal("fetchGitHubJSON() error = nil, want status, drain, and close failures")
		}
		if !errors.Is(err, drainErr) {
			t.Fatalf("fetchGitHubJSON() error = %v, want drain failure", err)
		}
		if !errors.Is(err, closeErr) {
			t.Fatalf("fetchGitHubJSON() error = %v, want close failure", err)
		}
		if strings.Contains(err.Error(), "cleanup-sentinel") {
			t.Fatal("cleanup exposed the credential")
		}
		if !body.closed {
			t.Fatal("response body closed = false, want true")
		}
	})
}
