//go:build integration && !windows

package daemon

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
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

type providerUsageForbiddenValue struct {
	field string
	value string
}

// IT-003: usage over HTTP, UDS, SSE stream, CLI, and native tool with masking boundaries.
func TestProviderProxyUsageTransportAndMasking(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	h := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{HomePaths: e2etest.NewHomePaths(t)})
	upstream := proxytest.New(t)
	upstream.Set("/v1/models", proxytest.Response{
		Status: http.StatusOK,
		Body:   `{"data":[{"id":"gpt-5.4","owned_by":"openai"}]}`,
	})
	upstream.Set("/v8/management/credentials", proxytest.Response{
		Status: http.StatusOK,
		Body: `{"files":[` +
			`{"provider":"codex","name":"codex-account-1","email":"alice@example.test","auth_index":"auth-idx-codex-1","id_token":{"chatgpt_account_id":"upstream-codex-1"}},` +
			`{"provider":"codex","name":"codex-account-2","email":"bob@example.test","auth_index":"auth-idx-codex-2","id_token":{"chatgpt_account_id":"upstream-codex-2"}}` +
			`]}`,
	})
	apiCallResp, err := json.Marshal(map[string]any{
		"status_code": http.StatusOK,
		"body":        `{"plan_type":"pro","rate_limit":{"primary_window":{"used_percent":35,"limit_window_seconds":18000}}}`,
	})
	if err != nil {
		t.Fatal(err)
	}
	upstream.Set("/v8/management/requests/api-call", proxytest.Response{
		Status: http.StatusOK,
		Body:   string(apiCallResp),
	})

	connectReq := providerproxy.ConnectRequest{
		BaseURL:       upstream.URL,
		ClientKey:     upstream.ClientKey,
		ManagementKey: upstream.ManagementKey,
	}
	var connected providerproxy.Status
	if err := h.HTTPJSON(ctx, http.MethodPut, "/api/provider-proxy", connectReq, &connected); err != nil {
		t.Fatalf("connect provider proxy error = %v", err)
	}

	forbiddenValues := []providerUsageForbiddenValue{
		{field: "account_email", value: "alice@example.test"},
		{field: "account_email", value: "bob@example.test"},
		{field: "client_key", value: upstream.ClientKey},
		{field: "management_key", value: upstream.ManagementKey},
	}

	var refreshOnce sync.Once
	var refreshErr error
	ensureRefreshed := func(t *testing.T) {
		t.Helper()
		refreshOnce.Do(func() {
			waitMS := int64(15000)
			var refreshed compozycontract.ProviderUsageEnvelope
			refreshErr = h.HTTPJSON(
				ctx,
				http.MethodPost,
				"/api/provider-usage/refresh",
				compozycontract.ProviderUsageRefreshRequest{
					ProviderIDs: []string{"codex"},
					Intent:      "explicit",
					WaitMS:      &waitMS,
				},
				&refreshed,
			)
		})
		if refreshErr != nil {
			t.Fatalf("refresh provider usage error = %v", refreshErr)
		}
	}

	t.Run("Should stream provider usage SSE events without leaking account labels or secrets", func(t *testing.T) {
		streamCtx, cancelStream := context.WithCancel(ctx)
		defer cancelStream()
		streamReq, err := http.NewRequestWithContext(
			streamCtx,
			http.MethodGet,
			h.HTTPURL("/api/provider-usage/stream"),
			http.NoBody,
		)
		if err != nil {
			t.Fatal(err)
		}
		streamRes, err := h.HTTPClient.Do(streamReq)
		if err != nil {
			t.Fatalf("open provider usage stream error = %v", err)
		}

		streamLines := make(chan string, 32)
		streamDone := make(chan error, 1)
		go func() {
			defer close(streamLines)
			scanner := bufio.NewScanner(streamRes.Body)
			for scanner.Scan() {
				select {
				case streamLines <- scanner.Text():
				case <-streamCtx.Done():
					streamDone <- nil
					return
				}
			}
			streamDone <- scanner.Err()
		}()

		closeStream := sync.OnceFunc(func() {
			cancelStream()
			if closeErr := streamRes.Body.Close(); closeErr != nil && !errors.Is(closeErr, net.ErrClosed) {
				t.Errorf("close provider usage stream body error = %v", closeErr)
			}
			if scanErr := <-streamDone; scanErr != nil &&
				!errors.Is(scanErr, context.Canceled) &&
				!errors.Is(scanErr, net.ErrClosed) &&
				!errors.Is(scanErr, http.ErrBodyReadAfterClose) {
				t.Errorf("provider usage SSE scanner error = %v", scanErr)
			}
		})
		t.Cleanup(closeStream)

		waitForSSEEvent := func(want string) string {
			t.Helper()
			var collected strings.Builder
			deadline := time.NewTimer(15 * time.Second)
			defer deadline.Stop()
			for {
				select {
				case line, ok := <-streamLines:
					if !ok {
						t.Fatalf("SSE stream ended before %q (bytes=%d)", want, collected.Len())
					}
					collected.WriteString(line)
					collected.WriteByte('\n')
					if strings.Contains(collected.String(), "event: "+want) && strings.HasPrefix(line, "data:") {
						return collected.String()
					}
				case <-deadline.C:
					t.Fatalf("timed out waiting for SSE event %q (bytes=%d)", want, collected.Len())
				}
			}
		}

		readyPayload := waitForSSEEvent("ready")
		for _, secret := range forbiddenValues {
			if strings.Contains(readyPayload, secret.value) {
				t.Fatalf("SSE ready event leaked forbidden %s", secret.field)
			}
		}

		ensureRefreshed(t)

		changedPayload := waitForSSEEvent("provider_usage_changed")
		for _, secret := range forbiddenValues {
			if strings.Contains(changedPayload, secret.value) {
				t.Fatalf("SSE provider_usage_changed event leaked forbidden %s", secret.field)
			}
		}
		closeStream()
	})

	t.Run("Should mask default HTTP usage reads and reveal full labels for operator", func(t *testing.T) {
		ensureRefreshed(t)
		assertProviderUsageTransportMasking(t, ctx, "http", h.HTTPJSON, forbiddenValues)
	})

	t.Run("Should mask default UDS usage reads and reveal full labels for operator", func(t *testing.T) {
		ensureRefreshed(t)
		assertProviderUsageTransportMasking(t, ctx, "uds", h.UDSJSON, forbiddenValues)
	})

	t.Run("Should enforce masked labels for non-operator agent headers requesting full names", func(t *testing.T) {
		ensureRefreshed(t)
		agentReq, err := http.NewRequestWithContext(
			ctx,
			http.MethodGet,
			h.HTTPURL("/api/provider-usage/providers/codex?account_names=full"),
			http.NoBody,
		)
		if err != nil {
			t.Fatal(err)
		}
		agentReq.Header.Set(agentidentity.HeaderShellSession, "fixture-shell")
		agentRes, err := h.HTTPClient.Do(agentReq)
		if err != nil {
			t.Fatalf("agent usage request error = %v", err)
		}
		agentBody, err := io.ReadAll(agentRes.Body)
		if closeErr := agentRes.Body.Close(); closeErr != nil {
			t.Errorf("agentRes.Body.Close() error = %v", closeErr)
		}
		if err != nil || agentRes.StatusCode != http.StatusOK {
			t.Fatalf("agent usage status = %d, err = %v (body_bytes=%d)", agentRes.StatusCode, err, len(agentBody))
		}
		if bytes.Contains(agentBody, []byte("alice@example.test")) ||
			!bytes.Contains(agentBody, []byte("al***@***.test")) {
			t.Fatalf("agent usage response failed masked label boundary check (body_bytes=%d)", len(agentBody))
		}
	})

	t.Run("Should mask labels and omit secrets in compozy__provider_usage_list tool output", func(t *testing.T) {
		ensureRefreshed(t)
		var toolRaw json.RawMessage
		if err := h.CLI.RunJSON(
			ctx,
			&toolRaw,
			"tool",
			"invoke",
			"compozy__provider_usage_list",
			"--input",
			`{"provider_id":"codex"}`,
			"-o",
			"json",
		); err != nil {
			t.Fatalf("tool invoke compozy__provider_usage_list error = %v", err)
		}
		for _, secret := range forbiddenValues {
			if bytes.Contains(toolRaw, []byte(secret.value)) {
				t.Fatalf("compozy__provider_usage_list output leaked forbidden %s", secret.field)
			}
		}
		if !bytes.Contains(toolRaw, []byte("al***@***.test")) {
			t.Fatalf("compozy__provider_usage_list output missing masked account label (bytes=%d)", len(toolRaw))
		}
	})

	t.Run("Should mask labels by default and reveal them with --show-accounts in CLI output", func(t *testing.T) {
		ensureRefreshed(t)
		maskedCLI, _, err := h.CLI.Run(ctx, "provider", "usage", "list", "codex", "--accounts")
		if err != nil {
			t.Fatalf("cli usage list --accounts error = %v", err)
		}
		if !strings.Contains(maskedCLI, "al***@***.test") || strings.Contains(maskedCLI, "alice@example.test") {
			t.Fatalf("cli usage list --accounts failed masked label check (bytes=%d)", len(maskedCLI))
		}
		fullCLI, _, err := h.CLI.Run(ctx, "provider", "usage", "list", "codex", "--accounts", "--show-accounts")
		if err != nil {
			t.Fatalf("cli usage list --accounts --show-accounts error = %v", err)
		}
		if !strings.Contains(fullCLI, "alice@example.test") {
			t.Fatalf("cli usage list --accounts --show-accounts missing full account label (bytes=%d)", len(fullCLI))
		}
	})
}

func assertProviderUsageTransportMasking(
	t *testing.T,
	ctx context.Context,
	transportName string,
	call func(context.Context, string, string, any, any) error,
	forbiddenValues []providerUsageForbiddenValue,
) {
	t.Helper()

	var rawMasked json.RawMessage
	if err := call(
		ctx,
		http.MethodGet,
		"/api/provider-usage/providers/codex",
		nil,
		&rawMasked,
	); err != nil {
		t.Fatalf("%s masked usage read error = %v", transportName, err)
	}
	for _, secret := range forbiddenValues {
		if bytes.Contains(rawMasked, []byte(secret.value)) {
			t.Fatalf("%s default usage read leaked forbidden %s", transportName, secret.field)
		}
	}
	var env compozycontract.ProviderUsageEnvelope
	if err := json.Unmarshal(rawMasked, &env); err != nil {
		t.Fatal(err)
	}
	if len(env.Targets) != 1 || env.Targets[0].Pool == nil || env.Targets[0].Pool.AccountsTotal != 2 ||
		len(env.Targets[0].Accounts) != 2 {
		poolTotal := -1
		accountsLen := 0
		if len(env.Targets) > 0 {
			if env.Targets[0].Pool != nil {
				poolTotal = env.Targets[0].Pool.AccountsTotal
			}
			accountsLen = len(env.Targets[0].Accounts)
		}
		t.Fatalf(
			"%s pooled target shape mismatch: targets=%d pool_total=%d accounts=%d",
			transportName,
			len(env.Targets),
			poolTotal,
			accountsLen,
		)
	}
	if env.Targets[0].Accounts[0].Label != "al***@***.test" ||
		env.Targets[0].Accounts[1].Label != "bo***@***.test" {
		t.Fatalf("%s default usage accounts failed masked label check", transportName)
	}

	var fullEnv compozycontract.ProviderUsageEnvelope
	if err := call(
		ctx,
		http.MethodGet,
		"/api/provider-usage/providers/codex?account_names=full",
		nil,
		&fullEnv,
	); err != nil {
		t.Fatalf("%s full operator usage read error = %v", transportName, err)
	}
	if len(fullEnv.Targets) != 1 || len(fullEnv.Targets[0].Accounts) != 2 ||
		fullEnv.Targets[0].Accounts[0].Label != "alice@example.test" ||
		fullEnv.Targets[0].Accounts[1].Label != "bob@example.test" {
		t.Fatalf("%s full operator usage accounts failed full label check", transportName)
	}
}
