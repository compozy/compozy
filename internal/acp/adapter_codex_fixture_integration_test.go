//go:build integration && !windows

package acp

import (
	"crypto/rand"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

// The adapter asks the app-server about authentication before session/new.
// Select a custom provider at startup. Only model metadata is available in this fixture.
func configureCodexProbe(t *testing.T, env []string) []string {
	t.Helper()
	var home string
	isolated := make([]string, 0, len(env)+3)
	for _, entry := range env {
		key, value, _ := strings.Cut(entry, "=")
		switch key {
		case "HOME":
			home = value
		case "TMPDIR", "PATH", "CI", "DO_NOT_TRACK", "CODEX_PATH":
		default:
			continue
		}
		isolated = append(isolated, entry)
	}
	if !filepath.IsAbs(home) || home == os.Getenv("HOME") {
		t.Fatal("the Codex probe requires an isolated home directory")
	}
	codexHome, err := os.MkdirTemp(home, "codex-probe-")
	if err != nil {
		t.Fatal("cannot create the Codex probe directory")
	}

	token := rand.Text()
	var catalogs, denied atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1/models" {
			denied.Add(1)
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+token {
			http.Error(w, "invalid probe token", http.StatusUnauthorized)
			return
		}
		catalogs.Add(1)
		w.Header().Set("Content-Type", "application/json")
		if _, err := fmt.Fprint(
			w,
			`{"object":"list","data":[{"id":"gpt-5.5","object":"model","created":0,"owned_by":"fixture"}]}`,
		); err != nil {
			t.Error("cannot send the Codex probe model catalog")
		}
	}))
	t.Cleanup(func() {
		provider.Close()
		// The locked CLI takes this lock before its first remote marketplace request.
		lock := filepath.Join(codexHome, ".tmp", "plugins.sync.lock")
		if _, err := os.Lstat(lock); err == nil {
			t.Error("the Codex probe started a remote plugin sync")
		} else if !errors.Is(err, os.ErrNotExist) {
			t.Errorf("inspect the Codex plugin sync lock: %v", err)
		}
		t.Logf("Codex loopback provider catalog_reads=%d other_requests_denied=%d", catalogs.Load(), denied.Load())
	})

	// Without an account, the app-server fetches the curated plugin repository at startup.
	// Disable that network task in both probes. The CLI ships the model and handles MCP discovery.
	config := fmt.Sprintf(`model = "gpt-5.5"
model_provider = "compozy_probe"
openai_base_url = "%[1]s/v1"
chatgpt_base_url = "%[1]s/backend-api"
cli_auth_credentials_store = "file"
check_for_update_on_startup = false
features.plugins = false
analytics.enabled = false
feedback.enabled = false

[model_providers.compozy_probe]
name = "CompozyOS CI"
base_url = "%[1]s/v1"
wire_api = "responses"
env_key = "CODEX_PROBE_TOKEN"
requires_openai_auth = false
`, provider.URL)
	if err := os.WriteFile(filepath.Join(codexHome, "config.toml"), []byte(config), 0o600); err != nil {
		t.Fatal("cannot write the Codex probe configuration")
	}
	return append(isolated, "CODEX_HOME="+codexHome, "MODEL_PROVIDER=compozy_probe", "CODEX_PROBE_TOKEN="+token)
}
