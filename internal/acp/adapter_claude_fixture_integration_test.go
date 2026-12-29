//go:build integration && !windows

package acp

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

// The managed install omits the SDK's optional native package. CI supplies its locked CLI separately.
// The fixture replaces only the provider endpoint. Claude Code still performs MCP discovery.
func configureClaudeProbe(t *testing.T, env []string) []string {
	t.Helper()
	cli := os.Getenv("COMPOZY_TEST_CLAUDE_CLI")
	if !filepath.IsAbs(cli) {
		t.Fatal("COMPOZY_TEST_CLAUDE_CLI must identify the native Claude executable")
	}
	if _, err := exec.LookPath(cli); err != nil {
		t.Fatalf("cannot execute the locked Claude CLI: %v", err)
	}

	const key = "local-claude-probe"
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-Key") != key {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var body string
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/models":
			body = `{"data":[{"id":"claude-sonnet-4-6","type":"model","display_name":"Claude Sonnet 4.6",
"created_at":"2026-02-17T00:00:00Z"}],"first_id":"claude-sonnet-4-6","last_id":"claude-sonnet-4-6","has_more":false}`
		case r.Method == http.MethodPost && r.URL.Path == "/v1/messages/count_tokens":
			body = `{"input_tokens":1}`
		default:
			// A promptless session needs no inference. Never forward a request to an upstream service.
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if _, err := io.WriteString(w, body); err != nil && r.Context().Err() == nil {
			t.Errorf("write Claude gateway response: %v", err)
		}
	}))
	t.Cleanup(gateway.Close)
	return append(slices.Clone(env),
		"CLAUDE_CODE_EXECUTABLE="+cli,
		"ANTHROPIC_BASE_URL="+gateway.URL,
		"ANTHROPIC_API_KEY="+key,
		"CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1",
		"ENABLE_CLAUDEAI_MCP_SERVERS=false",
	)
}
