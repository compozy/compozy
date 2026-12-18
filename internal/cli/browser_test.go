package cli

import (
	"encoding/json"
	"testing"
)

func TestBrowserCommands(t *testing.T) {
	t.Parallel()
	t.Run("Should keep engine status as structured JSON", func(t *testing.T) {
		t.Parallel()
		client, _ := newRenameDaemonClient(t, map[string]string{"GET /api/browser/engine": `{"engine":{"state":"installed"},"active_tabs":2}`})
		stdout, _, err := executeRootCommand(t, newTestDeps(t, client), "browser", "status", "-o", "json")
		if err != nil {
			t.Fatal(err)
		}
		var result struct {
			Active int `json:"active_tabs"`
		}
		if err := json.Unmarshal([]byte(stdout), &result); err != nil || result.Active != 2 {
			t.Fatalf("status = %q, %v", stdout, err)
		}
	})
	t.Run("Should preserve typed browser fields and distinguish the browser profile", func(t *testing.T) {
		t.Parallel()
		for _, spec := range browserCommands {
			if spec.op != "open" {
				continue
			}
			cmd := newBrowserOperation(commandDeps{}, spec)
			if err := cmd.ParseFlags([]string{"--browser-profile", "saved", "--reveal", "--viewport", `{"width":900,"height":600}`}); err != nil {
				t.Fatal(err)
			}
			params, _, err := browserArguments(cmd, spec, []string{"https://example.com"})
			if err != nil {
				t.Fatal(err)
			}
			raw, err := json.Marshal(params)
			if err != nil {
				t.Fatal(err)
			}
			var result struct {
				Profile  string `json:"browser_profile"`
				Reveal   bool
				Viewport struct{ Width int }
				URL      string
			}
			if err := json.Unmarshal(raw, &result); err != nil || result.Profile != "saved" || !result.Reveal || result.Viewport.Width != 900 || result.URL != "https://example.com" {
				t.Fatalf("input = %s, %v", raw, err)
			}
			return
		}
		t.Fatal("missing open command")
	})
}
