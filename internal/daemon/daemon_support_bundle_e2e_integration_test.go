//go:build integration && !windows

package daemon

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentidentity"
	compozycontract "github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/providerproxy"
	"github.com/compozy/compozy/internal/providerproxy/proxytest"
	"github.com/compozy/compozy/internal/support"
	e2etest "github.com/compozy/compozy/internal/testutil/e2e"
)

type supportBundleE2EResult struct {
	Operation compozycontract.SupportBundleOperationPayload `json:"operation"`
	Path      string                                        `json:"path"`
}

func TestDaemonE2ESupportBundleCompletesThroughCLI(t *testing.T) {
	t.Run("Should create poll and download a support bundle", func(t *testing.T) {
		t.Parallel()

		ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
		defer cancel()

		home := e2etest.NewHomePaths(t)
		crashBundles := filepath.Join(home.LogsDir, "crash-bundles")
		if err := os.MkdirAll(crashBundles, 0o700); err != nil {
			t.Fatalf("os.MkdirAll(%q) error = %v", crashBundles, err)
		}
		expiredBundle := filepath.Join(crashBundles, "expired.json")
		for _, path := range []string{expiredBundle, filepath.Join(crashBundles, "recent.json")} {
			if err := os.WriteFile(path, []byte(`{"session_id":"sess-crash"}`), 0o600); err != nil {
				t.Fatalf("os.WriteFile(%q) error = %v", path, err)
			}
		}
		expiredAt := time.Now().Add(-90 * 24 * time.Hour)
		if err := os.Chtimes(expiredBundle, expiredAt, expiredAt); err != nil {
			t.Fatalf("os.Chtimes(%q) error = %v", expiredBundle, err)
		}

		harness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{HomePaths: home})
		waitForCondition(t, "expired crash bundle is removed at start", func() bool {
			_, err := os.Stat(expiredBundle)
			return errors.Is(err, os.ErrNotExist)
		})
		outputPath := filepath.Join(t.TempDir(), "support-bundle.tar.gz")
		stdout, stderr, err := harness.CLI.RunInDir(
			ctx,
			harness.WorkspaceRoot,
			"support",
			"bundle",
			"--yes",
			"--output",
			outputPath,
			"--json",
		)
		if err != nil {
			t.Fatalf("support bundle CLI error = %v; stdout=%s stderr=%s", err, stdout, stderr)
		}
		if stderr != "" {
			t.Fatalf("support bundle CLI stderr = %q, want empty", stderr)
		}

		var result supportBundleE2EResult
		if err := json.Unmarshal([]byte(stdout), &result); err != nil {
			t.Fatalf("json.Unmarshal(support bundle result) error = %v; stdout=%s", err, stdout)
		}
		if result.Operation.Status != string(support.OperationCompleted) {
			t.Fatalf(
				"support bundle status = %q, want %q",
				result.Operation.Status,
				support.OperationCompleted,
			)
		}
		if result.Path != outputPath {
			t.Fatalf("support bundle path = %q, want %q", result.Path, outputPath)
		}
		info, err := os.Stat(outputPath)
		if err != nil {
			t.Fatalf("os.Stat(%q) error = %v", outputPath, err)
		}
		if info.Size() <= 0 || info.Size() != result.Operation.SizeBytes {
			t.Fatalf(
				"downloaded support bundle size = %d, operation size = %d, want matching positive values",
				info.Size(),
				result.Operation.SizeBytes,
			)
		}

		manifest := readSupportBundleE2EManifest(t, outputPath)
		if manifest.OperationID != result.Operation.OperationID {
			t.Fatalf(
				"support bundle manifest operation id = %q, want %q",
				manifest.OperationID,
				result.Operation.OperationID,
			)
		}
		crashArtifact := support.ManifestArtifact{}
		for _, artifact := range manifest.Artifacts {
			if artifact.Path == "crash-bundles.json" {
				crashArtifact = artifact
			}
		}
		if !crashArtifact.Included || crashArtifact.Truncated {
			t.Fatalf("crash-bundles.json = %#v, want the complete recent evidence", crashArtifact)
		}

		stdout, stderr, err = harness.CLI.RunInDir(ctx, harness.WorkspaceRoot, "support", "bundle", "--yes", "--json")
		if err != nil {
			t.Fatalf("support bundle without --output error = %v; stdout=%s stderr=%s", err, stdout, stderr)
		}
		var stored supportBundleE2EResult
		if err := json.Unmarshal([]byte(stdout), &stored); err != nil {
			t.Fatalf("json.Unmarshal(stored support bundle) error = %v; stdout=%s", err, stdout)
		}
		if got, want := filepath.Dir(stored.Path), support.BundlesDir(home); got != want {
			t.Fatalf("stored support bundle directory = %q, want %q", got, want)
		}
		if got := readSupportBundleE2EManifest(t, stored.Path).OperationID; got != stored.Operation.OperationID {
			t.Fatalf("stored bundle operation id = %q, want %q", got, stored.Operation.OperationID)
		}
	})
}

func readSupportBundleE2EManifest(t *testing.T, path string) support.Manifest {
	t.Helper()

	file, err := os.Open(path)
	if err != nil {
		t.Fatalf("os.Open(%q) error = %v", path, err)
	}
	defer func() {
		if err := file.Close(); err != nil {
			t.Errorf("close support bundle %q error = %v", path, err)
		}
	}()

	gzipReader, err := gzip.NewReader(file)
	if err != nil {
		t.Fatalf("gzip.NewReader(%q) error = %v", path, err)
	}
	defer func() {
		if err := gzipReader.Close(); err != nil {
			t.Errorf("close support bundle gzip reader error = %v", err)
		}
	}()

	tarReader := tar.NewReader(gzipReader)
	for {
		header, err := tarReader.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("read support bundle tar entry error = %v", err)
		}
		if header.Name != "manifest.json" {
			continue
		}
		data, err := io.ReadAll(tarReader)
		if err != nil {
			t.Fatalf("read support bundle manifest error = %v", err)
		}
		var manifest support.Manifest
		if err := json.Unmarshal(data, &manifest); err != nil {
			t.Fatalf("json.Unmarshal(support bundle manifest) error = %v", err)
		}
		return manifest
	}
	t.Fatalf("support bundle %q is missing manifest.json", path)
	return support.Manifest{}
}

func TestProviderProxyTransportAndPrivacy(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	h := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{HomePaths: e2etest.NewHomePaths(t)})
	upstream := proxytest.New(t)
	const path = "/api/provider-proxy"
	input := providerproxy.ConnectRequest{
		BaseURL:       upstream.URL,
		ClientKey:     upstream.ClientKey,
		ManagementKey: upstream.ManagementKey,
	}
	private := []string{upstream.ClientKey, upstream.ManagementKey, "fixture-private", "fixture-index"}
	safe := func(data []byte) {
		t.Helper()
		for _, needle := range private {
			if bytes.Contains(data, []byte(needle)) {
				t.Fatal("private proxy data in public output")
			}
		}
	}
	for _, transport := range []struct {
		name string
		call func(context.Context, string, string, any, any) error
	}{
		{name: "HTTP", call: h.HTTPJSON},
		{name: "UDS", call: h.UDSJSON},
	} {
		t.Run("Should manage and validate proxy over "+transport.name, func(t *testing.T) {
			var raw json.RawMessage
			if err := transport.call(ctx, http.MethodPut, path, input, &raw); err != nil {
				t.Fatalf("connect failed: %v", err)
			}
			safe(raw)
			var status providerproxy.Status
			if json.Unmarshal(raw, &status) != nil || status.State != "connected" || status.Version != "8.1.36" {
				t.Fatalf("unexpected status: %+v", status)
			}
			saved, err := os.ReadFile(h.HomePaths.ConfigFile)
			if err != nil {
				t.Fatal(err)
			}
			safe(saved)
			for _, bad := range []struct {
				name     string
				req      providerproxy.ConnectRequest
				wantCode string
			}{
				{
					name:     "Should reject bad client key over " + transport.name,
					req:      providerproxy.ConnectRequest{BaseURL: upstream.URL, ClientKey: upstream.ManagementKey},
					wantCode: providerproxy.ProblemCodeClientKeyRefused,
				},
				{
					name: "Should reject bad management key over " + transport.name,
					req: providerproxy.ConnectRequest{
						BaseURL:       upstream.URL,
						ClientKey:     upstream.ClientKey,
						ManagementKey: upstream.ClientKey,
					},
					wantCode: providerproxy.ProblemCodeManagementKeyRefused,
				},
				{
					name:     "Should reject unreachable proxy over " + transport.name,
					req:      providerproxy.ConnectRequest{BaseURL: "http://127.0.0.1:1", ClientKey: upstream.ClientKey},
					wantCode: providerproxy.ProblemCodeUnreachable,
				},
			} {
				t.Run(bad.name, func(t *testing.T) {
					err := transport.call(ctx, http.MethodPut, path, bad.req, &raw)
					if err == nil {
						t.Fatal("accepted invalid connection")
					}
					msg := err.Error()
					safe([]byte(msg))
					if !strings.Contains(msg, "status 400:") || !strings.Contains(msg, bad.wantCode) {
						t.Fatalf("error = %q, want status 400 with code %q", msg, bad.wantCode)
					}
					after, readErr := os.ReadFile(h.HomePaths.ConfigFile)
					if readErr != nil || !bytes.Equal(after, saved) {
						t.Fatal("failed check changed settings")
					}
				})
			}
			upstream.Set("/v1/models", proxytest.Response{Status: 503})
			if err := transport.call(ctx, http.MethodPost, path+"/check", nil, &raw); err == nil {
				t.Fatal("accepted offline proxy")
			} else if msg := err.Error(); !strings.Contains(msg, "status 400:") ||
				!strings.Contains(msg, providerproxy.ProblemCodeUnreachable) {
				t.Fatalf("offline check error = %q, want status 400 unreachable", msg)
			}
			if err := transport.call(
				ctx,
				http.MethodGet,
				path,
				nil,
				&status,
			); err != nil ||
				status.State != "unreachable" {
				t.Fatalf("missing offline state: err=%v status=%+v", err, status)
			}
			upstream.Set("/v1/models", proxytest.Response{Status: 200, Body: `{"data":[]}`})
			if err := transport.call(
				ctx,
				http.MethodPost,
				path+"/check",
				nil,
				&status,
			); err != nil ||
				status.State != "connected" {
				t.Fatalf("failed to recover with stored credentials: err=%v status=%+v", err, status)
			}
		})
	}
	t.Run("Should reject agent mutation of provider proxy", func(t *testing.T) {
		req, err := http.NewRequestWithContext(ctx, http.MethodDelete, h.HTTPURL(path), http.NoBody)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set(agentidentity.HeaderShellSession, "fixture")
		res, err := h.HTTPClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		if err := res.Body.Close(); err != nil {
			t.Fatalf("close agent denial body: %v", err)
		}
		if res.StatusCode != http.StatusForbidden && res.StatusCode != http.StatusUnauthorized {
			t.Fatalf("agent write status = %d, want 401 or 403", res.StatusCode)
		}
	})
	t.Run("Should include sanitized proxy status in support bundle", func(t *testing.T) {
		var bundle supportBundleE2EResult
		if err := h.CLI.RunJSON(ctx, &bundle, "support", "bundle", "--yes", "--json"); err != nil {
			t.Fatalf("bundle failed: %v", err)
		}
		f, err := os.Open(bundle.Path)
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if closeErr := f.Close(); closeErr != nil {
				t.Errorf("close support bundle file: %v", closeErr)
			}
		}()
		gz, err := gzip.NewReader(f)
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if closeErr := gz.Close(); closeErr != nil {
				t.Errorf("close support bundle gzip reader: %v", closeErr)
			}
		}()
		tr := tar.NewReader(gz)
		found := false
		for {
			hdr, e := tr.Next()
			if errors.Is(e, io.EOF) {
				break
			}
			if e != nil {
				t.Fatal(e)
			}
			data, e := io.ReadAll(tr)
			if e != nil {
				t.Fatal(e)
			}
			safe(data)
			if hdr.Name == "provider-proxy.json" && bytes.Contains(data, []byte("connected")) {
				found = true
			}
		}
		if !found {
			t.Fatal("missing proxy status")
		}
	})
	t.Run("Should complete CLI lifecycle and delete Vault keys on disconnect", func(t *testing.T) {
		for _, args := range [][]string{
			{"status"},
			{"off"},
			{"on"},
			{"check"},
			{"connect", upstream.URL, "--keys-from-vault", "--except", "codex"},
			{"disconnect", "--yes"},
		} {
			var data json.RawMessage
			command := append([]string{"provider", "proxy"}, args...)
			if err := h.CLI.RunJSON(ctx, &data, append(command, "--json")...); err != nil {
				t.Fatalf("proxy %s failed: %v", args[0], err)
			}
			safe(data)
			var result providerproxy.Status
			if err := json.Unmarshal(data, &result); err != nil {
				t.Fatal(err)
			}
			if want := args[0] != "off" && args[0] != "disconnect"; result.Enabled != want {
				t.Fatalf("proxy %s enabled=%v", args[0], result.Enabled)
			}
			if args[0] == "disconnect" && (result.HasClientKey || result.HasManagementKey || result.BaseURL != "") {
				t.Fatal("connection remains")
			}
		}
		err := h.UDSJSON(
			ctx,
			http.MethodPut,
			path,
			providerproxy.ConnectRequest{BaseURL: upstream.URL, KeysFromVault: true},
			nil,
		)
		if err == nil {
			t.Fatal("disconnect retained Vault keys")
		}
		if msg := err.Error(); !strings.Contains(msg, "status 400:") ||
			!strings.Contains(msg, providerproxy.ProblemCodeClientKeyRefused) {
			t.Fatalf(
				"post-disconnect connect error = %q, want status 400 %q",
				msg,
				providerproxy.ProblemCodeClientKeyRefused,
			)
		}
	})
	t.Run("Should exclude proxy secrets from events and logs", func(t *testing.T) {
		events, err := querySQLiteText(h.HomePaths.DatabaseFile+".telemetry.db",
			"SELECT COALESCE(summary, '') || char(10) || content_json FROM event_summaries ORDER BY seq")
		if err != nil {
			t.Fatal(err)
		}
		safe([]byte(events))
		for _, secret := range private {
			assertNoSecretInTree(t, h.HomePaths.LogsDir, secret, "proxy")
		}
	})
}
