package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/browser/driver/headless"
)

// Native apps and browser commands share the desktop transport and caller credentials.
func TestNativeAppCommandText(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve an explicit empty text flag and omit a missing flag", func(t *testing.T) {
		t.Parallel()
		var requests []map[string]any
		client := &daemonClient{
			target: LocalClientTarget("/tmp/compozy.sock"),
			httpClient: &http.Client{Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
				switch r.URL.Path {
				case "/api/profiles":
					return newHTTPResponse(http.StatusOK, `[{"name":"default","state":"active"}]`), nil
				case "/api/profiles/selection":
					return newHTTPResponse(http.StatusOK, `[]`), nil
				case "/api/sessions/sess-user":
					return newHTTPResponse(http.StatusOK, `{"session":{
						"id":"sess-user","profile_id":"default","workspace_id":"","state":"active","agent_name":"coder"
					}}`), nil
				case "/api/native-apps/act":
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Fatal(err)
					}
					requests = append(requests, body)
					return newHTTPResponse(http.StatusOK, `{"effect":"confirmed"}`), nil
				default:
					t.Fatalf("unexpected request: %s", r.URL)
					return nil, nil
				}
			})},
		}
		for _, extra := range [][]string{{"--text="}, nil} {
			deps := newTestDeps(t, client)
			deps.getenv = testAgentIdentityEnv("sess-user", "coder")
			args := []string{"native-apps", "act", "com.apple.TextEdit", "w", "s", "set_value",
				"--element-id", "body", "--workspace", "@user", "-o", "json"}
			out, _, err := executeRootCommand(t, deps, append(args, extra...)...)
			if err != nil || !strings.Contains(out, "confirmed") {
				t.Fatalf("act = %q, %v", out, err)
			}
		}
		if len(requests) != 2 || requests[0]["text"] != "" {
			t.Fatalf("requests = %v", requests)
		}
		if _, present := requests[1]["text"]; present {
			t.Fatal("a missing flag supplied text")
		}
	})
}

func TestBrowserCommands(t *testing.T) {
	t.Run("Should show the local server wait in each language and preserve the JSON response", func(t *testing.T) {
		since := time.Date(2026, time.December, 23, 14, 2, 11, 0, time.Local)
		for _, tc := range []struct{ lang, line, stream string }{
			{"", "Waiting  localhost:3000 since 14:02:11", "Stream   density"},
			{cliPortuguese, "Aguardando  localhost:3000 desde 14:02:11", "Transmissão   densidade"},
		} {
			t.Setenv("COMPOZY_LANG", tc.lang)
			for _, viewed := range []bool{false, true} {
				tab := map[string]any{
					"tab_id":             "test",
					"waiting_for_server": browser.ServerWait{Address: "localhost:3000", Since: since.UTC()},
				}
				if viewed {
					tab["stream"] = browser.StreamStats{Density: 2}
				}
				raw, err := json.Marshal(tab)
				if err != nil {
					t.Fatal(err)
				}
				cmd, out := newOutputTestCommand(t, OutputHuman)
				if err := browserOperationOutput(cmd, "get", raw); err != nil {
					t.Fatal(err)
				}
				got := out.String()
				if strings.Count(got, tc.line) != 1 || strings.Contains(got, "waiting_for_server") ||
					strings.Contains(got, tc.stream) != viewed {
					t.Fatal(got)
				}
				cmd, out = newOutputTestCommand(t, OutputJSON)
				if err := browserOperationOutput(cmd, "get", raw); err != nil {
					t.Fatal(err)
				}
				var compact bytes.Buffer
				if err := json.Compact(&compact, out.Bytes()); err != nil || !bytes.Equal(compact.Bytes(), raw) {
					t.Fatalf("JSON output = %q, %v", out.String(), err)
				}
			}
		}
	})
	t.Run("Should show stream metrics only for a viewed tab", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			body  string
			lines int
		}{
			{`{"runtime":"headless","stream":{"width":2880,"height":1720,"density":2,"fps":29.6,"max_fps":30}}`, 1},
			{`{"runtime":"desktop"}`, 0}, {`{"runtime":"headless"}`, 0},
		} {
			cmd, out := newOutputTestCommand(t, OutputHuman)
			if err := browserOperationOutput(cmd, "get", json.RawMessage(tc.body)); err != nil {
				t.Fatal(err)
			}
			if strings.Count(out.String(), "Stream   density") != tc.lines ||
				strings.Contains(out.String(), "Waiting  ") {
				t.Fatal(out.String())
			}
		}
	})
	t.Parallel()
	t.Run("Should list User tabs for a User agent with an explicit workspace selector", func(t *testing.T) {
		t.Parallel()
		client := &daemonClient{
			target: LocalClientTarget("/tmp/compozy.sock"),
			httpClient: &http.Client{Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
				switch r.URL.Path {
				case "/api/profiles":
					return newHTTPResponse(http.StatusOK, `[{"name":"default","state":"active"}]`), nil
				case "/api/profiles/selection":
					return newHTTPResponse(http.StatusOK, `[]`), nil
				case "/api/sessions/sess-user":
					return newHTTPResponse(http.StatusOK, `{"session":{
						"id":"sess-user","profile_id":"default","workspace_id":"","state":"active","agent_name":"coder"
					}}`), nil
				case "/api/workspaces/@user/browsers":
					if r.Method != http.MethodGet || r.Header.Get(agentidentity.HeaderSessionID) != "sess-user" ||
						r.Header.Get(agentidentity.HeaderAgent) != "coder" {
						t.Fatal("expected a User-scoped GET with the calling agent credentials")
					}
					return newHTTPResponse(http.StatusOK, `{"tabs":[{"tab_id":"brw_user"}]}`), nil
				default:
					t.Fatalf("unexpected request: %s", r.URL)
					return nil, nil
				}
			})},
		}
		deps := newTestDeps(t, client)
		deps.getenv = testAgentIdentityEnv("sess-user", "coder")
		stdout, _, err := executeRootCommand(t, deps, "browser", "list", "--workspace", "@user", "-o", "json")
		if err != nil || !strings.Contains(stdout, "brw_user") {
			t.Fatalf("browser list = %q, %v", stdout, err)
		}
	})
	t.Run("Should order all Browser pages for people and keep the JSON cursor", func(t *testing.T) {
		t.Parallel()
		const first = `{"tabs":[
			{"tab_id":"brw_a","group":{"order":2},"position":1},
			{"tab_id":"brw_b","group":{"order":1},"position":2},
			{"tab_id":"brw_c","group":{"order":1},"position":1}
		],"next_cursor":"brw_c"}`
		const second = `{"tabs":[
			{"tab_id":"brw_d","pinned":true,"group":{"order":2},"position":3},
			{"tab_id":"brw_e","group":{"order":1},"position":2},
			{"tab_id":"brw_f","group":{"key":"operator","order":1},"position":9}
		],"next_cursor":""}`
		for _, tc := range []struct {
			mode   OutputFormat
			limit  string
			closed bool
			want   []string
		}{
			{OutputHuman, "", false, []string{"brw_d", "brw_f", "brw_c", "brw_b", "brw_e", "brw_a"}},
			{OutputHuman, "3", false, []string{"brw_d", "brw_f", "brw_c"}},
			{OutputHuman, "3", true, []string{"brw_e", "brw_b", "brw_a"}},
			{OutputJSON, "3", false, nil},
		} {
			args := []string{"browser", "list", "--workspace", "@user", "--session", "team",
				"--cursor", "brw_0", "-o", string(tc.mode)}
			if tc.limit != "" {
				args = append(args, "--limit", tc.limit)
			}
			start, end := first, second
			if tc.closed {
				args = append(args, "--closed")
				start = `{"tabs":[
					{"tab_id":"brw_a","closed_at":"2026-12-22T12:00:02Z"},
					{"tab_id":"brw_b","closed_at":"2026-12-22T12:00:03Z"},
					{"tab_id":"brw_c","closed_at":"2026-12-22T12:00:01Z"}
				],"next_cursor":"brw_c"}`
				end = `{"tabs":[
					{"tab_id":"brw_d","pinned":true,"closed_at":"2026-12-22T12:00:00Z"},
					{"tab_id":"brw_e","closed_at":"2026-12-22T12:00:03Z"}
				]}`
			}
			calls := 0
			client := &daemonClient{
				target: LocalClientTarget("/tmp/compozy.sock"),
				httpClient: &http.Client{Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
					switch r.URL.Path {
					case "/api/profiles":
						return newHTTPResponse(http.StatusOK, `[{"name":"default","state":"active"}]`), nil
					case "/api/profiles/selection":
						return newHTTPResponse(http.StatusOK, `[]`), nil
					case "/api/workspaces/@user/browsers":
						q := r.URL.Query()
						if q.Get("session_id") != "team" || q.Get("limit") != tc.limit ||
							(q.Get("closed") == "true") != tc.closed {
							t.Fatal(q)
						}
						calls++
						if calls == 1 && q.Get("cursor") == "brw_0" {
							return newHTTPResponse(http.StatusOK, start), nil
						}
						if calls == 2 && q.Get("cursor") == "brw_c" {
							return newHTTPResponse(http.StatusOK, end), nil
						}
					}
					t.Fatalf("Unexpected request %s", r.URL)
					return nil, nil
				})},
			}
			out, _, err := executeRootCommand(t, newTestDeps(t, client), args...)
			if err != nil {
				t.Fatal(err)
			}
			if tc.mode == OutputJSON {
				var page browser.TabPage
				if json.Unmarshal([]byte(out), &page) != nil || calls != 1 || page.NextCursor != "brw_c" ||
					len(page.Tabs) != 3 || page.Tabs[0].TabID != "brw_a" || page.Tabs[2].TabID != "brw_c" {
					t.Fatal(out)
				}
				continue
			}
			lines := strings.Split(strings.TrimSpace(out), "\n")
			if calls != 2 || len(lines) != len(tc.want)+1 {
				t.Fatalf("%v made %d requests and printed %q", args, calls, out)
			}
			for i, id := range tc.want {
				if !strings.HasPrefix(strings.TrimSpace(lines[i+1]), id) {
					t.Fatal(out)
				}
			}
		}
	})
	t.Run("Should refuse the workspace flag for profile operations", func(t *testing.T) {
		t.Parallel()
		client, calls := newRenameDaemonClient(t, map[string]string{"GET /api/browser-profiles": `{"profiles":[]}`})
		args := []string{"browser", "profiles", "list", "-o", "json"}
		stdout, stderr, err := executeRootCommand(t, newTestDeps(t, client), args...)
		if err != nil || stderr != "" || !json.Valid([]byte(stdout)) {
			t.Fatalf("profiles: %q, %q, %v", stdout, stderr, err)
		}
		_, _, err = executeRootCommand(t, newTestDeps(t, client), append(args, "--workspace", "unused")...)
		if err == nil || len(calls()) != 1 {
			t.Fatalf("retired selector: %v, calls=%v", err, calls())
		}
	})
	t.Run("Should keep engine status as structured JSON", func(t *testing.T) {
		t.Parallel()
		client, _ := newRenameDaemonClient(
			t,
			map[string]string{"GET /api/browser/engine": `{"engine":{"state":"installed"},"active_tabs":2}`},
		)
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
			if err := cmd.ParseFlags(
				[]string{"--browser-profile", "saved", "--reveal", "--viewport", `{"width":900,"height":600}`},
			); err != nil {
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
			if err := json.Unmarshal(
				raw,
				&result,
			); err != nil || result.Profile != "saved" || !result.Reveal || result.Viewport.Width != 900 ||
				result.URL != "https://example.com" {
				t.Fatalf("input = %s, %v", raw, err)
			}
			return
		}
		t.Fatal("missing open command")
	})
	t.Run("Should preserve selectors, false flags and the first position on the wire", func(t *testing.T) {
		t.Parallel()
		deps := commandDeps{getenv: func(string) string { return "caller" }}
		for _, tc := range []struct {
			op, args, flags, method, path, body, query string
		}{
			{"open", "https://example.com", "", "POST", "browsers", `{"url":"https://example.com"}`, ""},
			{"open", "https://example.com", "--readiness none", "POST", "browsers",
				`{"readiness":"none","url":"https://example.com"}`, ""},
			{"list", "", "--mine --session= --group agent:child --creator-session-id child --state asleep --closed", "GET",
				"browsers", "null", "closed=true&creator_session_id=child&group=agent%3Achild&mine=true&session_id=&state=asleep"},
			{browserTrustOp, "a", "--challenge crt_1", "POST", "browsers/a/certificate-trust", `{"challenge_id":"crt_1"}`, ""},
			{"close", "a", "", "DELETE", "browsers/a", "null", ""},
			{"close", "a b", "", "POST", "browser-close", `{"tab_ids":["a","b"]}`, ""},
			{"close", "", "--mine", "POST", "browser-close", `{"mine":true}`, ""},
			{"close", "", "--group agent:child --session team", "POST", "browser-close",
				`{"group":"agent:child","session_id":"team"}`, ""},
			{"reopen", "", "", "POST", "browser-reopen", `{"session_id":""}`, ""},
			{"reopen", "", "--session team", "POST", "browser-reopen", `{"session_id":"team"}`, ""},
			{"reopen", "a", "", "POST", "browsers/a/reopen", "{}", ""},
			{"update", "a", "--pinned=false --muted=true --after=", "PATCH", "browsers/a",
				`{"after_tab_id":"","muted":true,"pinned":false}`, ""},
		} {
			var spec browserCommandSpec
			for _, candidate := range browserCommands {
				if candidate.op == tc.op {
					spec = candidate
					break
				}
			}
			cmd := newBrowserOperation(deps, spec)
			if err := cmd.ParseFlags(strings.Fields(tc.flags)); err != nil {
				t.Fatal(err)
			}
			args := strings.Fields(tc.args)
			spec, err := selectBrowserOperation(cmd, deps, spec, args)
			if err != nil {
				t.Fatal(err)
			}
			body, query, err := browserArguments(cmd, spec, args)
			if err != nil {
				t.Fatal(err)
			}
			raw, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			path, err := browserRequestPath(cmd, spec.op, spec.path, args)
			if err != nil || spec.method != tc.method || path != "/api/workspaces/:workspace_id/"+tc.path ||
				string(raw) != tc.body || query.Encode() != tc.query {
				t.Fatalf("%s %s = %s %s %s %s, %v", tc.op, tc.flags, spec.method, path, raw, query.Encode(), err)
			}
		}
	})
	t.Run("Should reject ambiguous closes and mine outside a session before a request", func(t *testing.T) {
		t.Parallel()
		client, calls := newRenameDaemonClient(t, nil)
		for _, args := range []string{"list --mine", "close --mine", "close", "close --group agent:a", "close a --session b", "reopen a --session b"} {
			_, _, err := executeRootCommand(
				t,
				newTestDeps(t, client),
				append([]string{"browser"}, strings.Fields(args)...)...)
			if err == nil || cliExitCodeForError(err) != 2 || len(calls()) != 0 {
				t.Fatalf("%s = %v, calls = %+v", args, err, calls())
			}
			if strings.Contains(args, "--mine") && err.Error() != "--mine needs a session. Use --session or a tab id." {
				t.Fatalf("Missing session = %v", err)
			}
		}
	})
	t.Run("Should print each failed close and preserve the JSON body on exit one", func(t *testing.T) {
		t.Parallel()
		raw := json.RawMessage(
			`{"closed":["a"],"failed":[{"tab_id":"b","code":"bad","message":"First"},{"tab_id":"c","code":"bad","message":"Second"}]}`,
		)
		for _, mode := range []OutputFormat{OutputHuman, OutputJSON} {
			cmd, out := newOutputTestCommand(t, mode)
			err := browserOperationOutput(cmd, browserBulkCloseOp, raw)
			if err == nil || cliExitCodeForError(err) != 1 {
				t.Fatalf("Partial close error = %v", err)
			}
			if mode == OutputJSON {
				var compact bytes.Buffer
				if err := json.Compact(&compact, out.Bytes()); err != nil || !bytes.Equal(compact.Bytes(), raw) {
					t.Fatalf("JSON result = %s, %v", out, err)
				}
			} else if !strings.Contains(out.String(), "b  bad  First") || !strings.Contains(out.String(), "c  bad  Second") {
				t.Fatalf("Close failures = %s", out)
			}
		}
	})
	t.Run("Should preserve the error envelope and tab IDs at each Browser limit", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			scope, fields, ids string
		}{
			{"workspace", `,"awake":2,"own_tab_ids":[]`, "[]"},
			{"daemon", `,"own_tab_ids":[]`, "[]"},
			{"workspace", `,"awake":2`, "[]"},
			{"daemon", `,"own_tab_ids":null`, "[]"},
			{"daemon", `,"own_tab_ids":["brw_mine"]`, `["brw_mine"]`},
		} {
			body := `{"code":"browser_tab_limit_reached","message":"No free slot.","scope":"` + tc.scope +
				`","limit":2` + tc.fields + `}`
			err := readAPIErrorBody(http.StatusConflict, "409 Conflict", []byte(body))
			for _, mode := range []string{"json", "jsonl"} {
				var stderr bytes.Buffer
				args := []string{"browser", "open", "-o", mode}
				code := writeExecutionError(&stderr, args, err)
				if code != agentidentity.ExitIdentityInvalid || bytes.Count(stderr.Bytes(), []byte{'\n'}) != 1 {
					t.Fatalf("Exit %d, stderr %q", code, stderr.String())
				}
				raw := stderr.Bytes()
				if mode == "jsonl" {
					var line struct {
						Type  string          `json:"type"`
						Error json.RawMessage `json:"error"`
					}
					if err := json.Unmarshal(raw, &line); err != nil || line.Type != "error" {
						t.Fatal(stderr.String(), err)
					}
					raw = line.Error
				}
				var got struct {
					Error, Code, Scope, Message string
					Limit                       int
					Awake                       *int
					IDs                         json.RawMessage `json:"own_tab_ids"`
				}
				if err := json.Unmarshal(raw, &got); err != nil {
					t.Fatal(err)
				}
				if got.Error != "daemon api 409 Conflict: "+body || got.Code != "browser_tab_limit_reached" ||
					got.Message != "No free slot." || got.Scope != tc.scope || got.Limit != 2 || string(got.IDs) != tc.ids ||
					tc.scope == "daemon" && got.Awake != nil ||
					tc.scope == "workspace" && (got.Awake == nil || *got.Awake != 2) {
					t.Fatal(stderr.String())
				}
			}
		}
	})
	t.Run("Should preserve journal filters and runtime scope", func(t *testing.T) {
		t.Parallel()
		for _, spec := range browserCommands {
			switch spec.op {
			case "journal-export":
				cmd := newBrowserOperation(commandDeps{}, spec)
				if err := cmd.ParseFlags([]string{"--tab", "brw_a", "--format", "markdown-zip"}); err != nil {
					t.Fatal(err)
				}
				_, q, err := browserArguments(cmd, spec, nil)
				if err != nil || q.Get("tab_id") != "brw_a" || q.Get("format") != "markdown-zip" {
					t.Fatalf("Journal query = %v, error = %v", q, err)
				}
			case "runtime":
				cmd := newBrowserOperation(commandDeps{}, spec)
				body, _, err := browserArguments(cmd, spec, []string{"brw_a", "desktop"})
				fields, ok := body.(map[string]any)
				if err != nil || !ok || fields["scope"] != "profile" || fields["runtime"] != "desktop" {
					t.Fatalf("Runtime = %v, error = %v", body, err)
				}
			}
		}
	})
}

func TestBrowserLogins(t *testing.T) {
	t.Parallel()

	const (
		base    = `"supported":true,"enabled":true,`
		details = `"source":"chrome","source_profile":{"id":"Default","name":"Person 1"},"kept_count":3,` +
			`"last_synced_at":"2026-04-03T11:59:48Z",`
		active  = `{` + base + details + `"state":"active","keep_in_sync":true,"site_count":142,"paused_reason":""}`
		missing = `{"code":"browser_login_import_missing","message":"Import your browser logins in the Browser app first."}`
		names   = `{"profiles":[{"id":"default","name":"Default"},{"id":"compozy_agents","name":"Agents"}]}`
	)
	type answer struct {
		status int
		body   string
	}
	for _, tc := range []struct {
		name    string
		args    string
		answers map[string]answer
		exit    int
		stdout  string
		stderr  string
	}{
		{
			name:    "Should print the status of an active import",
			args:    "status",
			answers: map[string]answer{"GET": {http.StatusOK, active}},
			stdout: "STATE   SOURCE             SITES  KEPT  SYNC  LAST SYNC\n" +
				"active  Chrome / Person 1  142    3     on    12s ago\n",
		},
		{
			name: "Should name Dia as the source",
			args: "status",
			answers: map[string]answer{
				"GET": {http.StatusOK, strings.Replace(active, `"source":"chrome"`, `"source":"dia"`, 1)},
			},
			stdout: "STATE   SOURCE          SITES  KEPT  SYNC  LAST SYNC\n" +
				"active  Dia / Person 1  142    3     on    12s ago\n",
		},
		{
			name: "Should print the reason of a paused import",
			args: "status",
			answers: map[string]answer{"GET": {http.StatusOK, `{` + base + details +
				`"state":"paused","keep_in_sync":true,"site_count":1,"paused_reason":"key_access"}`}},
			stdout: "STATE                SOURCE             SITES  KEPT  SYNC  LAST SYNC\n" +
				"paused (key_access)  Chrome / Person 1  1      3     on    12s ago\n",
		},
		{
			name:    "Should turn the sync off",
			args:    "sync off",
			answers: map[string]answer{`PATCH {"keep_in_sync":false}`: {http.StatusOK, active}},
			stdout:  "Keep in sync is off. Imported logins stay in CompozyOS.\n",
		},
		{
			name:    "Should turn the sync on",
			args:    "sync on",
			answers: map[string]answer{`PATCH {"keep_in_sync":true}`: {http.StatusOK, active}},
			stdout:  "Keep in sync is on.\n",
		},
		{
			name:    "Should exit one when no import can sync",
			args:    "sync on",
			answers: map[string]answer{`PATCH {"keep_in_sync":true}`: {http.StatusConflict, missing}},
			exit:    1,
			stderr:  "error: import your browser logins in the Browser app first (browser_login_import_missing)\n",
		},
		{
			name:    "Should keep the code of a refusal in the JSON error",
			args:    "sync on -o json",
			answers: map[string]answer{`PATCH {"keep_in_sync":true}`: {http.StatusConflict, missing}},
			exit:    1,
			stderr: `{"error":"import your browser logins in the Browser app first (browser_login_import_missing)",` +
				`"code":"browser_login_import_missing"}` + "\n",
		},
		{
			name: "Should send the macOS prompt to the app",
			args: "sync on",
			answers: map[string]answer{`PATCH {"keep_in_sync":true}`: {http.StatusConflict,
				`{"code":"browser_login_import_needs_app","message":"Do this in the Browser app or in Settings."}`}},
			exit:   agentidentity.ExitIdentityInvalid,
			stderr: "error: Do this in the Browser app or in Settings (browser_login_import_needs_app)\n",
		},
		{
			name:   "Should reject a different value for the sync",
			args:   "sync maybe",
			exit:   2,
			stderr: "error: Specify on or off.\n",
		},
		{
			name:    "Should count the sites and remove nothing without a confirmation",
			args:    "remove",
			answers: map[string]answer{"GET": {http.StatusOK, active}},
			exit:    1,
			stderr: "error: This removes the logins of 142 sites from CompozyOS. The source browser does not change. " +
				"Add --yes to continue.\n",
		},
		{
			name: "Should name the destinations that wait",
			args: "remove --yes",
			answers: map[string]answer{
				"GET " + browserProfilesPath: {http.StatusOK, names},
				"DELETE": {http.StatusOK, `{"removed_sites":142,"waiting_destinations":[` +
					`{"browser_profile":"compozy_agents","runtime":"headless"}],"failed_destinations":[]}`},
			},
			stdout: "Removed the logins of 142 sites from CompozyOS. The source browser did not change.\n" +
				"Agents (headless) finishes before its next page.\n",
		},
		{
			name: "Should name a destination that failed and exit one [IT-007]",
			args: "remove --yes",
			answers: map[string]answer{
				"GET " + browserProfilesPath: {http.StatusOK, names},
				"DELETE": {http.StatusOK, `{"removed_sites":1,"waiting_destinations":[],"failed_destinations":[` +
					`{"browser_profile":"default","runtime":"desktop"}]}`},
			},
			exit: 1,
			stdout: "Removed the logins of 1 site from CompozyOS. The source browser did not change.\n" +
				"Default (desktop) failed. It tries again before its next page.\n",
			stderr: "error: The daemon could not remove the logins from each destination.\n",
		},
		{
			name: "Should ask for a confirmation before it finishes the open removals",
			args: "remove --outstanding",
			exit: 1,
			stderr: "error: This finishes only the open removals. The import does not change. " +
				"Add --yes to continue.\n",
		},
		{
			name: "Should finish only the open removals [IT-007]",
			args: "remove --outstanding --yes",
			answers: map[string]answer{
				"GET " + browserProfilesPath: {http.StatusOK, names},
				"DELETE ?outstanding=true": {http.StatusOK, `{"removed_sites":0,"waiting_destinations":[` +
					`{"browser_profile":"default","runtime":"desktop"}],"failed_destinations":[` +
					`{"browser_profile":"default","runtime":"headless"}]}`},
			},
			exit: 1,
			stdout: "Default (desktop) finishes before its next page.\n" +
				"Default (headless) failed. It tries again before its next page.\n",
			stderr: "error: The daemon could not remove the logins from each destination.\n",
		},
		{
			name: "Should say that no removal is open",
			args: "remove --outstanding --yes",
			answers: map[string]answer{
				"GET " + browserProfilesPath: {http.StatusOK, names},
				"DELETE ?outstanding=true": {http.StatusOK,
					`{"removed_sites":0,"waiting_destinations":[],"failed_destinations":[]}`},
			},
			stdout: "No removal is open.\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			client := &daemonClient{
				target: LocalClientTarget("/tmp/compozy.sock"),
				httpClient: &http.Client{Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
					key := r.Method
					if r.URL.Path != browserLoginsPath {
						key += " " + r.URL.Path
					}
					if query := r.URL.Query(); query.Has("outstanding") {
						key += " ?outstanding=" + query.Get("outstanding")
					}
					if r.Body != nil {
						body, err := io.ReadAll(r.Body)
						if err != nil {
							t.Fatal(err)
						}
						if len(body) > 0 {
							key += " " + string(body)
						}
					}
					found, ok := tc.answers[key]
					if !ok {
						t.Fatalf("Unexpected request %s", key)
					}
					return newHTTPResponse(found.status, found.body), nil
				})},
			}
			args := append([]string{"browser", "logins"}, strings.Fields(tc.args)...)
			exit, stdout, stderr := executeRootCommandWithExit(t, newTestDeps(t, client), args...)
			if exit != tc.exit || stdout != tc.stdout || stderr != tc.stderr {
				t.Fatalf("exit %d, stdout %q, stderr %q", exit, stdout, stderr)
			}
		})
	}
	t.Run("Should print the wire body of the status as JSON", func(t *testing.T) {
		t.Parallel()
		client, _ := newRenameDaemonClient(t, map[string]string{"GET " + browserLoginsPath: active})
		stdout, _, err := executeRootCommand(t, newTestDeps(t, client), "browser", "logins", "status", "--json")
		var got, want any
		if err != nil || json.Unmarshal([]byte(stdout), &got) != nil || json.Unmarshal([]byte(active), &want) != nil ||
			!reflect.DeepEqual(got, want) {
			t.Fatalf("status = %s, %v", stdout, err)
		}
	})
	t.Run("Should give an agent only the state and refuse each change before a request [IT-006]", func(t *testing.T) {
		t.Parallel()
		client, calls := newRenameDaemonClient(t, map[string]string{
			"GET /api/profiles":           `[{"name":"default","state":"active"}]`,
			"GET /api/profiles/selection": `[]`,
			"GET /api/sessions/sess-user": `{"session":{"id":"sess-user","profile_id":"default","workspace_id":"",` +
				`"state":"active","agent_name":"coder"}}`,
			"GET " + browserLoginsPath: `{` + base + `"state":"active"}`,
		})
		deps := newTestDeps(t, client)
		deps.getenv = testAgentIdentityEnv("sess-user", "coder")
		stdout, _, err := executeRootCommand(t, deps, "browser", "logins", "status")
		if err != nil || stdout != "STATE\nactive\n" {
			t.Fatalf("status = %q, %v", stdout, err)
		}
		before := len(calls())
		for _, args := range []string{"sync on", "sync off", "remove", "remove --yes", "remove --outstanding --yes"} {
			_, _, err := executeRootCommand(t, deps, append([]string{"browser", "logins"}, strings.Fields(args)...)...)
			if err == nil || err.Error() != "browser_operator_only" || len(calls()) != before {
				t.Fatalf("%s = %v, requests = %d", args, err, len(calls())-before)
			}
		}
	})
	t.Run("Should say where the import starts and have no import command", func(t *testing.T) {
		t.Parallel()
		stdout, _, err := executeRootCommand(t, newTestDeps(t, nil), "browser", "logins", "--help")
		if err != nil || !strings.Contains(stdout, "Start the import in the Browser app.") {
			t.Fatalf("help = %q, %v", stdout, err)
		}
		for _, cmd := range newBrowserLoginsCommand(newTestDeps(t, nil)).Commands() {
			if cmd.Name() == "import" {
				t.Fatal("The CLI must not start an import.")
			}
		}
	})
}

func TestBrowserLanguage(t *testing.T) {
	t.Run("Should translate tab state and preserve group names and addresses", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		cmd, out := newOutputTestCommand(t, OutputHuman)
		raw := json.RawMessage(
			`{"tabs":[{"tab_id":"a","group":{"label":"Checkout"},"state":"dormant","url":"https://example.test/awake"}]}`,
		)
		if err := browserListOutput(cmd, nil, "", nil, raw); err != nil {
			t.Fatal(err)
		}
		for _, text := range []string{"ABA", "GRUPO", "em suspensão", "Checkout", "https://example.test/awake"} {
			if !strings.Contains(out.String(), text) {
				t.Fatalf("Missing %q in %s", text, out)
			}
		}
	})
	t.Run("Should keep the host failure code and remediation command intact", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		err := headless.ClassifyHostFailure("linux", "amd64", 1000, "no usable sandbox")
		got, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, "browser_host_setup_required: o host bloqueia") ||
			!strings.Contains(got, "Execute compozy browser setup.") ||
			!strings.Contains(err.Error(), "The host blocks Chromium user namespaces") {
			t.Fatalf("setup error = %q, %v", got, err)
		}
	})
	t.Run("Should translate flag errors without rewriting browser responses", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		cmd, out := newOutputTestCommand(t, OutputHuman)
		spec := browserCommandSpec{fields: "viewport"}
		addBrowserFlags(cmd, spec.fields)
		if err := cmd.Flags().Set("viewport", "{"); err != nil {
			t.Fatal(err)
		}
		_, _, err := browserArguments(cmd, spec, nil)
		if err == nil || err.Error() != "invalid JSON for --viewport" ||
			humanCLIErrorText(err) != "JSON inválido para --viewport" {
			t.Fatalf("viewport error = %v", err)
		}
		raw := json.RawMessage("{\"title\":\"active\",\"body\":\"the browser client is unavailable\"}")
		if err := browserOutput(cmd, raw); err != nil || !strings.Contains(out.String(), "\"title\": \"active\"") ||
			!strings.Contains(out.String(), "the browser client is unavailable") {
			t.Fatalf("browser output = %q, %v", out.String(), err)
		}
	})
}

func TestBrowserOperationWaitBudget(t *testing.T) {
	t.Parallel()
	// The client must outlive the wait of the daemon, or its limit ends the operation.
	const answerLimit = time.Minute
	for _, tc := range []struct {
		name string
		args []string
		wait time.Duration
	}{
		{
			"Should add the requested timeout",
			[]string{"wait", "brw_a", "--workspace", "@user", "--control-available", "--timeout-ms", "60000"},
			time.Minute,
		},
		{
			"Should add the default timeout of a page wait",
			[]string{"wait", "brw_a", "--workspace", "@user", "--control-available"},
			10 * time.Second,
		},
		{
			"Should add the default timeout of a navigation",
			[]string{"navigate", "brw_a", "https://example.com", "--workspace", "@user"},
			30 * time.Second,
		},
		{"Should add the wait of an engine installation", []string{"engine", "install"}, 45 * time.Second},
		{
			"Should bound a timeout that is too large",
			[]string{"evaluate", "brw_a", "1", "--workspace", "@user", "--timeout-ms", "18446744073709551615"},
			24 * time.Hour,
		},
		{"Should keep the answer limit of a read", []string{"get", "brw_a", "--workspace", "@user"}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var budget time.Duration
			client := &daemonClient{
				target: LocalClientTarget("/tmp/compozy.sock"),
				httpClient: &http.Client{
					Timeout: answerLimit,
					Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
						switch r.URL.Path {
						case "/api/profiles":
							return newHTTPResponse(http.StatusOK, `[{"name":"default","state":"active"}]`), nil
						case "/api/profiles/selection":
							return newHTTPResponse(http.StatusOK, `[]`), nil
						}
						if deadline, ok := r.Context().Deadline(); ok {
							budget = time.Until(deadline)
						}
						return newHTTPResponse(http.StatusOK, `{}`), nil
					}),
				},
			}
			// The command gets no deadline of its own, because it can be shorter than the budget.
			cmd := newRootCommand(newTestDeps(t, client))
			cmd.SetOut(io.Discard)
			cmd.SetErr(io.Discard)
			cmd.SetArgs(append([]string{"browser", "-o", "json"}, tc.args...))
			if err := cmd.ExecuteContext(t.Context()); err != nil {
				t.Fatal(err)
			}
			const setup = 5 * time.Second
			if want := answerLimit + tc.wait; budget > want || budget < want-setup {
				t.Fatalf("%q has a budget of %s, want %s", tc.args, budget, want)
			}
		})
	}
}

func TestBrowserWaitControlAvailable(t *testing.T) {
	t.Parallel()
	for _, spec := range browserCommands {
		if spec.op != "wait" {
			continue
		}
		cmd := newBrowserOperation(commandDeps{}, spec)
		if err := cmd.ParseFlags([]string{"--control-available", "--timeout-ms", "23"}); err != nil {
			t.Fatal(err)
		}
		params, _, err := browserArguments(cmd, spec, []string{"brw_test"})
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(params)
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]any
		if err := json.Unmarshal(
			raw,
			&fields,
		); err != nil || fields["control_available"] != true || fields["timeout_ms"] != float64(23) ||
			len(fields) != 2 {
			t.Fatalf("Wait payload = %s, error = %v", raw, err)
		}
		return
	}
	t.Fatal("The browser wait command is absent.")
}
