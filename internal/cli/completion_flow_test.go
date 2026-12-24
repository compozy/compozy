package cli

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
)

func assertCompletionStderrClean(t *testing.T, stderr string) {
	t.Helper()

	var unexpected []string
	for line := range strings.SplitSeq(stderr, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "Completion ended with directive:") {
			continue
		}
		unexpected = append(unexpected, line)
	}
	if len(unexpected) > 0 {
		t.Fatalf("unexpected completion stderr:\n%s", strings.Join(unexpected, "\n"))
	}
}

func TestCompletionIntegration(t *testing.T) {
	t.Parallel()

	t.Run("Should complete Browser tab IDs for the selected operation and workspace", func(t *testing.T) {
		t.Parallel()

		for _, tc := range []struct{ args, want string }{
			{"update --workspace project brw_", "brw_a\nbrw_b\nbrw_c\n:4\n"},
			{"close --workspace project brw_a brw_b brw_", "brw_c\n:4\n"},
			{"reopen --workspace @user brw_", "brw_closed\n:4\n"},
			{"close --workspace project --session team brw_", ":4\n"},
			{"close --workspace project --mine brw_", ":4\n"},
			{"reopen --workspace @user --session team brw_", ":4\n"},
			{"update --workspace unknown brw_", ":4\n"},
		} {
			client := &daemonClient{
				target: LocalClientTarget("/tmp/compozy.sock"),
				httpClient: &http.Client{Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
					if r.Method != http.MethodGet {
						t.Fatalf("unexpected method %s", r.Method)
					}
					query := r.URL.Query()
					switch r.URL.Path {
					case "/api/workspaces/project":
						return newHTTPResponse(http.StatusOK, `{"workspace":{"id":"ws_project"}}`), nil
					case "/api/workspaces/unknown":
						return newHTTPResponse(http.StatusNotFound, `{"error":"unknown workspace"}`), nil
					case "/api/workspaces/ws_project/browsers":
						if query.Has("closed") {
							t.Fatalf("unexpected closed filter for %s", tc.args)
						}
						switch query.Get("cursor") {
						case "":
							return newHTTPResponse(
								http.StatusOK,
								`{"tabs":[{"tab_id":"brw_a"},{"tab_id":"brw_b"}],"next_cursor":"brw_b"}`,
							), nil
						case "brw_b":
							return newHTTPResponse(
								http.StatusOK,
								`{"tabs":[{"tab_id":"brw_c","title":"Private"},{"tab_id":"other"}]}`,
							), nil
						}
					case "/api/workspaces/@user/browsers":
						if query.Get("closed") == "true" {
							return newHTTPResponse(http.StatusOK, `{"tabs":[{"tab_id":"brw_closed"}]}`), nil
						}
					}
					t.Fatalf("unexpected request for %s: %s", tc.args, r.URL)
					return nil, nil
				})},
			}
			args := append([]string{"__complete", "browser"}, strings.Fields(tc.args)...)
			code, stdout, stderr := executeRootCommandWithExit(t, newTestDeps(t, client), args...)
			assertCompletionStderrClean(t, stderr)
			if code != 0 || stdout != tc.want {
				t.Fatalf("%s: exit = %d, stdout = %q, want %q", tc.args, code, stdout, tc.want)
			}
		}
	})

	t.Run("Should complete Browser tabs with the active agent identity", func(t *testing.T) {
		t.Parallel()
		client := &daemonClient{
			target: LocalClientTarget("/tmp/compozy.sock"),
			httpClient: &http.Client{Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
				switch r.URL.Path {
				case "/api/sessions/sess-a":
					return newHTTPResponse(http.StatusOK, `{"session":{
						"id":"sess-a","profile_id":"default","workspace_id":"ws_a","state":"active","agent_name":"coder"
					}}`), nil
				case "/api/workspaces/ws_a/browsers":
					if r.Header.Get(agentidentity.HeaderSessionID) != "sess-a" ||
						r.Header.Get(agentidentity.HeaderAgent) != "coder" {
						t.Fatal("missing agent credentials on Browser completion")
					}
					return newHTTPResponse(http.StatusOK, `{"tabs":[{"tab_id":"brw_agent"}]}`), nil
				default:
					t.Fatalf("unexpected request: %s", r.URL)
					return nil, nil
				}
			})},
		}
		deps := newTestDeps(t, client)
		deps.getenv = testAgentIdentityEnv("sess-a", "coder")
		code, stdout, stderr := executeRootCommandWithExit(t, deps, "__complete", "browser", "close", "brw_")
		assertCompletionStderrClean(t, stderr)
		if code != 0 || stdout != "brw_agent\n:4\n" {
			t.Fatalf("agent completion exit = %d, stdout = %q", code, stdout)
		}
	})

	t.Run("Should complete renderable component IDs from the selected workspace", func(t *testing.T) {
		t.Parallel()
		stub := &completionStubClient{
			stubClient: &stubClient{
				getWorkspaceRegistrationFn: func(_ context.Context, ref string) (WorkspaceRecord, error) {
					if ref != "checkout-api" {
						t.Fatalf("workspace ref = %q, want checkout-api", ref)
					}
					return WorkspaceRecord{ID: "ws_checkout"}, nil
				},
			},
			listExtensionComponentsFn: func(
				_ context.Context, extension, workspace string,
			) (contract.ExtensionComponentsResponse, error) {
				if extension != "" || workspace != "ws_checkout" {
					t.Fatalf("catalog scope = (%q, %q), want all extensions in ws_checkout", extension, workspace)
				}
				component := contract.ExtensionComponentListItem{
					ID: "ext.linear.issue", Title: "Issue", Status: contract.ExtensionComponentOK,
				}
				inactive := component
				inactive.ID, inactive.Status = "ext.linear.disabled", contract.ExtensionComponentInactive
				return contract.ExtensionComponentsResponse{
					Components: []contract.ExtensionComponentListItem{component, inactive},
				}, nil
			},
		}
		code, stdout, stderr := executeRootCommandWithExit(
			t,
			newTestDeps(t, stub),
			"__complete", "extension", "component", "render", "--workspace", "checkout-api", "ext.linear.",
		)
		assertCompletionStderrClean(t, stderr)
		if code != 0 || stdout != "ext.linear.issue\tIssue\n:4\n" {
			t.Fatalf("component completion exit = %d, stdout = %q", code, stdout)
		}
	})

	t.Run("Should complete session inspect IDs with NoFileComp directive and exit 0", func(t *testing.T) {
		t.Parallel()

		stub := &stubClient{
			listSessionsFn: func(context.Context, SessionListQuery) ([]SessionRecord, error) {
				return []SessionRecord{
					{ID: "sess-123", Name: "Inspect task"},
					{ID: "other-999", Name: "Ignored"},
				}, nil
			},
		}
		code, stdout, stderr := executeRootCommandWithExit(
			t,
			newTestDeps(t, stub),
			"__complete", "session", "inspect", "sess-",
		)
		if code != 0 {
			t.Fatalf("exit code = %d, want 0 (stderr=%q)", code, stderr)
		}
		assertCompletionStderrClean(t, stderr)
		if !strings.Contains(stdout, "sess-123\tInspect task\n:4\n") {
			t.Fatalf("stdout = %q, want sess-123 candidate and :4 directive", stdout)
		}
		if strings.Contains(stdout, "other-999") {
			t.Fatalf("stdout = %q, should filter out non-matching prefix", stdout)
		}
	})

	t.Run("Should complete a session ID for a search only when the first argument is an ID", func(t *testing.T) {
		t.Parallel()

		stub := &stubClient{
			listSessionsFn: func(context.Context, SessionListQuery) ([]SessionRecord, error) {
				return []SessionRecord{{ID: "sess-123", Name: "Search task"}}, nil
			},
		}
		for _, tc := range []struct {
			args []string
			want string
		}{
			{args: []string{"session", "search", ""}, want: "sess-123\tSearch task\n:4\n"},
			{args: []string{"session", "search", "--all=false", ""}, want: "sess-123\tSearch task\n:4\n"},
			{args: []string{"session", "search", "--all", ""}, want: ":4\n"},
			{args: []string{"session", "search", "--all", "sess-"}, want: ":4\n"},
		} {
			code, stdout, stderr := executeRootCommandWithExit(
				t, newTestDeps(t, stub), append([]string{"__complete"}, tc.args...)...,
			)
			if code != 0 {
				t.Fatalf("exit code of %q = %d, want 0 (stderr=%q)", tc.args, code, stderr)
			}
			assertCompletionStderrClean(t, stderr)
			if stdout != tc.want {
				t.Fatalf("completion of %q = %q, want %q", tc.args, stdout, tc.want)
			}
		}
	})

	t.Run(
		"Should return no candidates, exit 0, and keep stderr clean on client failure",
		func(t *testing.T) {
			t.Parallel()

			deps := commandDeps{
				getenv: func(string) string { return "" },
				newClient: func(ClientTarget) (DaemonClient, error) {
					return nil, errors.New("daemon offline")
				},
			}
			code, stdout, stderr := executeRootCommandWithExit(
				t,
				deps,
				"__complete", "session", "inspect", "sess-",
			)
			if code != 0 {
				t.Fatalf("exit code = %d, want 0", code)
			}
			assertCompletionStderrClean(t, stderr)
			if stdout != ":4\n" {
				t.Fatalf("stdout = %q, want only :4", stdout)
			}
		},
	)

	t.Run(
		"Should suppress retired config warnings through the completion loader",
		func(t *testing.T) {
			t.Parallel()

			homeDir := t.TempDir()
			if err := os.WriteFile(
				filepath.Join(homeDir, "config.toml"),
				[]byte("[window_manager]\nnew_window_policy = \"floating\"\n"),
				0o600,
			); err != nil {
				t.Fatalf("WriteFile(config.toml) error = %v", err)
			}
			homePaths, err := compozyconfig.ResolveHomePathsFrom(homeDir)
			if err != nil {
				t.Fatalf("ResolveHomePathsFrom() error = %v", err)
			}

			warnings := 0
			warning := compozyconfig.WithWindowManagerWarning(func(string, bool) { warnings++ })
			if _, err := compozyconfig.LoadForHome(homePaths, warning); err != nil {
				t.Fatalf("baseline LoadForHome() error = %v", err)
			}
			if warnings == 0 {
				t.Fatal("baseline config load did not emit the retired warning")
			}

			deps := commandDeps{
				defaultLoadConfig:    true,
				windowManagerWarning: warning,
				resolveHome: func() (compozyconfig.HomePaths, error) {
					return homePaths, nil
				},
				ensureHome: func(compozyconfig.HomePaths) error { return nil },
				getwd:      func() (string, error) { return homeDir, nil },
				getenv:     func(string) string { return "" },
				newClient: func(ClientTarget) (DaemonClient, error) {
					return nil, errors.New("daemon offline")
				},
			}
			completionDeps := completionCommandDeps(t.Context(), deps, nil)
			before := warnings
			if _, err := completionDeps.loadConfig(); err != nil {
				t.Fatalf("completion loadConfig() error = %v", err)
			}
			if warnings != before {
				t.Fatalf("completion loader emitted %d retired warnings", warnings-before)
			}
		},
	)

	t.Run("Should apply --profile to completion requests", func(t *testing.T) {
		t.Parallel()

		var gotProfile string
		stub := &stubClient{
			listSessionsFn: func(ctx context.Context, _ SessionListQuery) ([]SessionRecord, error) {
				if selection, ok := ctx.Value(profileReadSelectionContextKey{}).(profileReadSelection); ok {
					gotProfile = selection.Profile
				}
				return []SessionRecord{{ID: "sess-work", Name: "Work session"}}, nil
			},
		}
		deps := newTestDeps(t, stub)
		deps.newClient = func(ClientTarget) (DaemonClient, error) { return stub, nil }
		code, stdout, stderr := executeRootCommandWithExit(
			t,
			deps,
			"__complete", "session", "inspect", "--profile", "work", "",
		)
		if code != 0 {
			t.Fatalf("exit code = %d, want 0 (stderr=%q)", code, stderr)
		}
		if gotProfile != "work" {
			t.Fatalf("completion profile = %q, want %q", gotProfile, "work")
		}
		if !strings.Contains(stdout, "sess-work") {
			t.Fatalf("stdout = %q, want sess-work candidate", stdout)
		}
	})

	t.Run("Should complete --workspace flag with workspace candidates", func(t *testing.T) {
		t.Parallel()

		stub := &stubClient{
			listWorkspacesFn: func(context.Context) ([]WorkspaceRecord, error) {
				return []WorkspaceRecord{
					{ID: "ws_1", Name: "compozy", RootDir: "/repo/compozy"},
				}, nil
			},
		}
		code, stdout, stderr := executeRootCommandWithExit(
			t,
			newTestDeps(t, stub),
			"__complete", "session", "list", "--workspace", "",
		)
		if code != 0 {
			t.Fatalf("exit code = %d, want 0", code)
		}
		assertCompletionStderrClean(t, stderr)
		if !strings.Contains(stdout, "compozy\t/repo/compozy\n:4\n") {
			t.Fatalf("stdout = %q, want workspace candidate + :4", stdout)
		}
	})

	t.Run("Should keep default file directive for workspace add", func(t *testing.T) {
		t.Parallel()

		code, stdout, stderr := executeRootCommandWithExit(
			t,
			newTestDeps(t, &stubClient{}),
			"__complete", "workspace", "add", "",
		)
		if code != 0 {
			t.Fatalf("exit code = %d, want 0", code)
		}
		assertCompletionStderrClean(t, stderr)
		if stdout != ":0\n" {
			t.Fatalf("stdout = %q, want :0 default file directive", stdout)
		}
	})

	t.Run("Should preserve static ValidArgs for daemon profile", func(t *testing.T) {
		t.Parallel()

		code, stdout, stderr := executeRootCommandWithExit(
			t,
			newTestDeps(t, &stubClient{}),
			"__complete", "daemon", "profile", "",
		)
		if code != 0 {
			t.Fatalf("exit code = %d, want 0", code)
		}
		assertCompletionStderrClean(t, stderr)
		for _, want := range []string{"cpu\n", "heap\n", ":4\n"} {
			if !strings.Contains(stdout, want) {
				t.Fatalf("stdout = %q, missing %q", stdout, want)
			}
		}
	})
}
