package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	compozydaemon "github.com/compozy/compozy/internal/daemon"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	compozyupdate "github.com/compozy/compozy/internal/update"
	"github.com/compozy/compozy/internal/windowmanager"
)

func TestWorkspaceConfigApproval(t *testing.T) {
	t.Parallel()
	newFixture := func(t *testing.T) (commandDeps, *projectApprovalsTestClient) {
		t.Helper()
		root := t.TempDir()
		client := &projectApprovalsTestClient{profileAwareStubClient: newDefaultProfileTestClient(&stubClient{
			getWorkspaceRegistrationFn: func(context.Context, string) (WorkspaceRecord, error) {
				return WorkspaceRecord{ID: "ws-project", RootDir: root}, nil
			},
		})}
		return newTestDeps(t, client), client
	}
	run := func(t *testing.T, deps commandDeps, args ...string) (string, string) {
		t.Helper()
		args = append(args, "--workspace", "project", "--scope", "workspace", "-o", "json")
		out, warnings, err := executeRootCommand(t, deps, append([]string{"config"}, args...)...)
		if err != nil || !json.Valid([]byte(out)) {
			t.Fatalf("config %v: %v, %s, %s", args, err, out, warnings)
		}
		return out, warnings
	}
	t.Run("Should approve only the changed workspace declaration and skip a repeated save", func(t *testing.T) {
		t.Parallel()
		deps, client := newFixture(t)
		home, err := deps.resolveHome()
		if err != nil {
			t.Fatal(err)
		}
		writeFile(t, home.ConfigFile, "[permissions]\nmode = \"approve-edits\"\n")
		run(t, deps, "set", "permissions.mode", "approve-all")
		if client.body.WorkspaceID != "ws-project" || client.body.Profile != "default" ||
			client.body.Digest == "" || client.revoke {
			t.Fatalf("approval = %+v", client.body)
		}
		run(t, deps, "set", "permissions.mode", "approve-all")
		run(t, deps, "unset", "permissions.mode")
		want := []string{compozyconfig.ProjectDeclarationID("permissions", ".compozy/config.toml", "mode")}
		if !slices.Equal(client.ids, want) {
			t.Fatalf("approved declarations = %v, want %v", client.ids, want)
		}
	})
	t.Run("Should leave an unchanged permission increase waiting in the selected profile", func(t *testing.T) {
		t.Parallel()
		deps, client := newFixture(t)
		client.profiles = append(client.profiles, contract.Profile{Name: "marketing", State: "active"})
		home, err := deps.resolveHome()
		if err != nil {
			t.Fatal(err)
		}
		profilePath := filepath.Join(home.ProfilesDir, "marketing", compozyconfig.ConfigName)
		writeFile(t, profilePath, "[permissions]\nmode = \"approve-edits\"\n")
		ws, err := client.GetWorkspaceRegistration(t.Context(), "project")
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(ws.RootDir, compozyconfig.DirName, compozyconfig.ConfigName)
		writeFile(t, path, "[permissions]\nmode = \"approve-all\"\n")
		_, stderr := run(t, deps, "set", "permissions.mode", "approve-all", "--profile", "marketing")
		if client.body != (contract.ProjectDeclarationApprovalRequest{}) || client.revoke || stderr != "" {
			t.Fatalf("unchanged save: approval = %+v, stderr = %q", client.body, stderr)
		}
		run(t, deps, "set", "permissions.mode", "auto", "--profile", "marketing")
		if client.body.Profile != "marketing" || client.body.Digest == "" || client.revoke {
			t.Fatalf("changed save: approval = %+v", client.body)
		}
	})
	t.Run("Should save the default user permission level without approval or warnings", func(t *testing.T) {
		t.Parallel()
		deps, client := newFixture(t)
		out, stderr := run(t, deps, "set", "permissions.mode", "approve-all")
		var record configSetRecord
		if err := json.Unmarshal([]byte(out), &record); err != nil {
			t.Fatal(err)
		}
		if client.body != (contract.ProjectDeclarationApprovalRequest{}) || client.revoke {
			t.Fatalf("unexpected approval = %+v", client.body)
		}
		if stderr != "" || len(record.Warnings) != 0 {
			t.Fatalf("unexpected warnings: stderr = %q, JSON = %q", stderr, record.Warnings)
		}
	})
}

func TestConfigCommandsMutateValidateAndInspectTempHome(t *testing.T) {
	t.Parallel()
	t.Run("Should retain the last valid forwarding limit", func(t *testing.T) {
		t.Parallel()
		deps := newDefaultProfileWorkspaceTestDeps(t, &stubClient{})
		home, err := deps.resolveHome()
		if err != nil {
			t.Fatal(err)
		}
		const path = "session.messaging.max_hops"
		if _, _, err := executeRootCommand(t, deps, "config", "set", "--scope", "user", path, "16"); err != nil {
			t.Fatal(err)
		}
		_, _, err = executeRootCommand(t, deps, "config", "set", "--scope", "user", path, "65")
		assertErrorContains(t, err, path)
		cfg, err := compozyconfig.LoadGlobalConfig(home)
		if err != nil || cfg.Session.Messaging.MaxHops != 16 {
			t.Fatalf("stored messaging settings = %+v, error = %v", cfg.Session.Messaging, err)
		}
	})
	t.Run("Should write only valid browser stream settings at user scope", func(t *testing.T) {
		t.Parallel()
		deps := newDefaultProfileWorkspaceTestDeps(t, &stubClient{})
		home, err := deps.resolveHome()
		if err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct {
			key, value, wantErr string
		}{
			{"browser.stream_max_fps", "60", ""},
			{"browser.render_density", "1", ""},
			{"browser.stream_max_fps", "61", "must be between 1 and 60"},
			{"browser.render_density", "3", "must be 1 or 2"},
			{"browser.remote.max_fps", "12", "is not supported by config set"},
		} {
			_, _, err := executeRootCommand(t, deps, "config", "set", "--scope", "user", tc.key, tc.value, "-o", "json")
			if tc.wantErr != "" {
				assertErrorContains(t, err, tc.wantErr)
			} else if err != nil {
				t.Fatalf("config set %s %s error = %v", tc.key, tc.value, err)
			}
		}
		cfg, err := compozyconfig.LoadGlobalConfig(home)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Browser.StreamMaxFPS != 60 || cfg.Browser.RenderDensity != 1 || cfg.Browser.Remote.MaxFPS != 30 {
			t.Fatalf("stored browser settings = %+v", cfg.Browser)
		}
	})

	t.Run("Should reject retired window-manager mutations before changing the file", func(t *testing.T) {
		t.Parallel()
		for _, key := range []string{
			"raise_on_focus", "drag_away_policy", "group_move_modifier", "snap.edge_band", "snap.corner_reach",
			"snap.exit_slack", "snap.repeat_ratios", "bindings.top_center", "bindings.bottom_center",
		} {
			t.Run(key, func(t *testing.T) {
				t.Parallel()
				client := &stubClient{reloadSettingsFn: func(context.Context) (SettingsMutationRecord, error) {
					t.Fatal("retired mutation reached the daemon")
					return SettingsMutationRecord{}, nil
				}}
				deps := newDefaultProfileWorkspaceTestDeps(t, client)
				home, err := deps.resolveHome()
				if err != nil {
					t.Fatal(err)
				}
				if err := os.MkdirAll(filepath.Dir(home.ConfigFile), 0o755); err != nil {
					t.Fatal(err)
				}
				const before = "[window_manager]\nhistory_limit = 61\nraise_on_focus = true\n"
				if err := os.WriteFile(home.ConfigFile, []byte(before), 0o600); err != nil {
					t.Fatal(err)
				}
				out, stderr, err := executeRootCommand(
					t,
					deps,
					"config",
					"set",
					"window_manager."+key,
					"arbitrary retired value",
					"--scope",
					"user",
					"-o",
					"json",
				)
				if err == nil {
					t.Fatalf("retired mutation accepted: %s, %s", out, stderr)
				}
				after, err := os.ReadFile(home.ConfigFile)
				if err != nil {
					t.Fatal(err)
				}
				if string(after) != before {
					t.Fatalf("retired mutation changed config: %s", after)
				}
			})
		}
	})
	t.Run("Should reject a new floating policy before writing", func(t *testing.T) {
		t.Parallel()
		deps := newDefaultProfileWorkspaceTestDeps(t, &stubClient{})
		out, stderr, err := executeRootCommand(
			t,
			deps,
			"config",
			"set",
			"window_manager.new_window_policy",
			"floating",
			"--scope",
			"user",
			"-o",
			"json",
		)
		if err == nil {
			t.Fatalf("retired policy accepted: %s, %s", out, stderr)
		}
	})
	t.Run("Should persist reference-only session environment declarations", func(t *testing.T) {
		t.Parallel()
		deps := newDefaultProfileWorkspaceTestDeps(t, &stubClient{})
		path := "providers.claude.session_env.GH_TOKEN"
		if _, _, err := executeRootCommand(
			t,
			deps,
			"config",
			"set",
			path,
			"env:DECLARED_TOKEN",
			"-o",
			"json",
		); err != nil {
			t.Fatalf("set declaration: %v", err)
		}
		if _, _, err := executeRootCommand(t, deps, "config", "set", "providers.claude.session_env.SSH_AUTH_SOCK",
			`{"ref":"env:SSH_AUTH_SOCK","required":false}`, "-o", "json"); err != nil {
			t.Fatalf("set optional socket: %v", err)
		}
		home, err := deps.resolveHome()
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := compozyconfig.LoadGlobalConfig(home)
		if err != nil {
			t.Fatal(err)
		}
		env := cfg.Providers["claude"].SessionEnv
		if env["SSH_AUTH_SOCK"].Ref != "env:SSH_AUTH_SOCK" {
			t.Fatal("optional socket declaration was not persisted")
		}
		if env["GH_TOKEN"].Ref != "env:DECLARED_TOKEN" || !env["GH_TOKEN"].Required || env["SSH_AUTH_SOCK"].Required {
			t.Fatalf("persisted declarations: %#v", env)
		}
		const literal = "private-literal-canary"
		out, stderr, err := executeRootCommand(t, deps, "config", "set", path, literal, "-o", "json")
		if err == nil {
			t.Fatal("literal accepted")
		}
		if strings.Contains(out+stderr+err.Error(), literal) {
			t.Fatal("rejected literal leaked in diagnostic")
		}
	})
	t.Run("Should set and read the global desktop editor command", func(t *testing.T) {
		t.Parallel()
		deps := newDefaultProfileWorkspaceTestDeps(t, &stubClient{})
		const path = "desktop.editor_command"
		if _, _, err := executeRootCommand(t, deps, "config", "set", path, "zed {path}", "-o", "json"); err != nil {
			t.Fatalf("config set %s error = %v", path, err)
		}
		home, err := deps.resolveHome()
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := compozyconfig.LoadGlobalConfig(home)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Desktop.EditorCommand != "zed {path}" {
			t.Fatalf("global desktop.editor_command = %q, want %q", cfg.Desktop.EditorCommand, "zed {path}")
		}
		getOut, _, err := executeRootCommand(t, deps, "config", "get", path, "-o", "json")
		if err != nil {
			t.Fatalf("config get %s error = %v", path, err)
		}
		var valueRecord configValueRecord
		if err := json.Unmarshal([]byte(getOut), &valueRecord); err != nil {
			t.Fatalf("json.Unmarshal(config get) error = %v", err)
		}
		if valueRecord.Path != path || valueRecord.Value != "zed {path}" || valueRecord.Redacted {
			t.Fatalf("config get record = %#v, want %s=zed {path}", valueRecord, path)
		}
		_, _, err = executeRootCommand(t, deps, "config", "set", path, "code -g", "-o", "json")
		if err == nil || !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), "must contain {path}") {
			t.Fatalf("config set invalid template error = %v, want must contain {path}", err)
		}
	})
	t.Run("Should mutate validate and inspect a temporary home [IT-016]", func(t *testing.T) {
		t.Parallel()

		deps := newDefaultProfileWorkspaceTestDeps(t, &stubClient{})
		homePaths, err := deps.resolveHome()
		if err != nil {
			t.Fatalf("resolveHome() error = %v", err)
		}

		setOut, _, err := executeRootCommand(t, deps, "config", "set", "defaults.provider", "claude", "-o", "json")
		if err != nil {
			t.Fatalf("config set defaults.provider error = %v", err)
		}
		var setRecord configSetRecord
		if err := json.Unmarshal([]byte(setOut), &setRecord); err != nil {
			t.Fatalf("json.Unmarshal(config set) error = %v", err)
		}
		if setRecord.Path != "defaults.provider" || setRecord.Value != "claude" {
			t.Fatalf("config set record = %#v, want defaults.provider=claude", setRecord)
		}
		deadlineOut, _, err := executeRootCommand(
			t,
			deps,
			"config",
			"set",
			"session.supervision.prompt_deadline",
			"8s",
			"-o",
			"json",
		)
		if err != nil {
			t.Fatalf("config set session.supervision.prompt_deadline error = %v", err)
		}
		var deadlineSetRecord configSetRecord
		if err := json.Unmarshal([]byte(deadlineOut), &deadlineSetRecord); err != nil {
			t.Fatalf("json.Unmarshal(config set session.supervision.prompt_deadline) error = %v", err)
		}
		if deadlineSetRecord.Path != "session.supervision.prompt_deadline" || deadlineSetRecord.Value != "8s" {
			t.Fatalf(
				"config set prompt deadline record = %#v, want session.supervision.prompt_deadline=8s",
				deadlineSetRecord,
			)
		}

		cfg, err := compozyconfig.LoadGlobalConfig(homePaths)
		if err != nil {
			t.Fatalf("LoadGlobalConfig() error = %v", err)
		}
		if cfg.Defaults.Provider != "claude" {
			t.Fatalf("Defaults.Provider = %q, want claude", cfg.Defaults.Provider)
		}
		if got, want := cfg.Session.Supervision.PromptDeadline.String(), "8s"; got != want {
			t.Fatalf("Session.Supervision.PromptDeadline = %q, want %q", got, want)
		}

		getOut, _, err := executeRootCommand(t, deps, "config", "get", "defaults.provider", "-o", "json")
		if err != nil {
			t.Fatalf("config get defaults.provider error = %v", err)
		}
		var valueRecord configValueRecord
		if err := json.Unmarshal([]byte(getOut), &valueRecord); err != nil {
			t.Fatalf("json.Unmarshal(config get) error = %v", err)
		}
		if valueRecord.Value != "claude" || valueRecord.Redacted {
			t.Fatalf("config get record = %#v, want unredacted claude", valueRecord)
		}

		validateOut, _, err := executeRootCommand(t, deps, "config", "validate", "-o", "json")
		if err != nil {
			t.Fatalf("config validate error = %v", err)
		}
		var validateRecord configValidateRecord
		if err := json.Unmarshal([]byte(validateOut), &validateRecord); err != nil {
			t.Fatalf("json.Unmarshal(config validate) error = %v", err)
		}
		if validateRecord.Status != "valid" || validateRecord.ConfigFile != homePaths.ConfigFile {
			t.Fatalf("config validate record = %#v, want valid config file", validateRecord)
		}

		pathOut, _, err := executeRootCommand(t, deps, "config", "path", "-o", "json")
		if err != nil {
			t.Fatalf("config path error = %v", err)
		}
		var pathRecord configPathRecord
		if err := json.Unmarshal([]byte(pathOut), &pathRecord); err != nil {
			t.Fatalf("json.Unmarshal(config path) error = %v", err)
		}
		if pathRecord.GlobalConfig != homePaths.ConfigFile ||
			pathRecord.GlobalMCPJSON != filepath.Join(homePaths.HomeDir, compozyconfig.MCPJSONName) {
			t.Fatalf("config path record = %#v, want resolved home paths", pathRecord)
		}

		if _, _, err := executeRootCommand(
			t,
			deps,
			"config",
			"set",
			"window_manager.snap.repeat_ratios",
			`[0.5,0.75,0.25]`,
		); err == nil {
			t.Fatal("config set accepted removed window manager ratios")
		}
		if _, _, err := executeRootCommand(
			t,
			deps,
			"config",
			"set",
			"window_manager.shortcuts.window.focus.left",
			`["alt+KeyH","control+alt+shift+KeyH"]`,
		); err != nil {
			t.Fatalf("config set window manager shortcut error = %v", err)
		}
		configured, err := compozyconfig.LoadGlobalConfig(homePaths)
		if err != nil {
			t.Fatalf("LoadGlobalConfig(window manager) error = %v", err)
		}
		contents, err := os.ReadFile(homePaths.ConfigFile)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(contents), "repeat_ratios") {
			t.Fatalf("config set persisted retired ratios: %s", contents)
		}
		if got, want := configured.WindowManager.Shortcuts["window.focus.left"], (windowmanager.ShortcutBinding{"alt+KeyH", "control+alt+shift+KeyH"}); !slices.Equal(
			got,
			want,
		) {
			t.Fatalf("WindowManager.Shortcuts[window.focus.left] = %q, want %q", got, want)
		}
		if _, _, err := executeRootCommand(
			t,
			deps,
			"config",
			"set",
			"window_manager.global_shortcuts.session.new",
			"meta+shift+KeyN",
		); err != nil {
			t.Fatalf("config set window manager global shortcut error = %v", err)
		}
		configured, err = compozyconfig.LoadGlobalConfig(homePaths)
		if err != nil {
			t.Fatalf("LoadGlobalConfig(global shortcuts) error = %v", err)
		}
		if got, want := configured.WindowManager.GlobalShortcuts["session.new"], "meta+shift+KeyN"; got != want {
			t.Fatalf("WindowManager.GlobalShortcuts[session.new] = %q, want %q", got, want)
		}
		discoveryOut, _, err := executeRootCommand(
			t,
			deps,
			"config",
			"get",
			"window_manager",
			"-o",
			"json",
		)
		if err != nil {
			t.Fatalf("config get window_manager error = %v", err)
		}
		var discoveryRecord configValueRecord
		if err := json.Unmarshal([]byte(discoveryOut), &discoveryRecord); err != nil {
			t.Fatalf("json.Unmarshal(config get window_manager) error = %v", err)
		}
		discovery, ok := discoveryRecord.Value.(map[string]any)
		if !ok || discovery["defaults"] == nil || discovery["effective"] == nil ||
			!strings.Contains(discoveryOut, "global_shortcuts") ||
			!strings.Contains(discoveryOut, "session.new") {
			t.Fatalf("config get window_manager value = %#v, want global_shortcuts.session.new", discoveryRecord.Value)
		}
		if _, _, invalidErr := executeRootCommand(
			t,
			deps,
			"config",
			"set",
			"window_manager.shortcuts.window.focus.left",
			`["alt+KeyH",42]`,
		); invalidErr == nil {
			t.Fatal("config set invalid shortcut array error = nil")
		}
		unchanged, err := compozyconfig.LoadGlobalConfig(homePaths)
		if err != nil {
			t.Fatalf("LoadGlobalConfig(after rejected shortcut array) error = %v", err)
		}
		if got, want := unchanged.WindowManager.Shortcuts["window.focus.left"], (windowmanager.ShortcutBinding{"alt+KeyH", "control+alt+shift+KeyH"}); !slices.Equal(
			got,
			want,
		) {
			t.Fatalf("shortcut after atomic rejection = %q, want %q", got, want)
		}

		for _, mutation := range [][2]string{
			{"attention.toasts", "false"},
			{"attention.sound", "false"},
			{"attention.system", "true"},
		} {
			if _, _, err := executeRootCommand(t, deps, "config", "set", mutation[0], mutation[1]); err != nil {
				t.Fatalf("config set %s error = %v", mutation[0], err)
			}
		}
		configured, err = compozyconfig.LoadGlobalConfig(homePaths)
		if err != nil {
			t.Fatalf("LoadGlobalConfig(attention) error = %v", err)
		}
		if configured.Attention.Toasts || configured.Attention.Sound || !configured.Attention.System {
			t.Fatalf("Attention = %#v, want false/false/true", configured.Attention)
		}

		for _, mutation := range [][2]string{
			{"shell.sessions.sort", "attention"},
			{"shell.sessions.scope", "all-workspaces"},
			{"shell.sessions.computers", "together"},
		} {
			if _, _, err := executeRootCommand(t, deps, "config", "set", mutation[0], mutation[1]); err != nil {
				t.Fatalf("config set %s error = %v", mutation[0], err)
			}
		}
		configured, err = compozyconfig.LoadGlobalConfig(homePaths)
		if err != nil {
			t.Fatalf("LoadGlobalConfig(shell) error = %v", err)
		}
		if configured.Shell.Sessions.Sort != compozyconfig.ShellSessionSortAttention ||
			configured.Shell.Sessions.Scope != compozyconfig.ShellSessionScopeAllWorkspaces {
			t.Fatalf("Shell = %#v, want attention/all-workspaces", configured.Shell)
		}
		const computersPath = "shell.sessions.computers"
		getOut, _, err = executeRootCommand(t, deps, "config", "get", computersPath, "-o", "json")
		if err != nil {
			t.Fatalf("config get %s error = %v", computersPath, err)
		}
		var layout configValueRecord
		if err := json.Unmarshal([]byte(getOut), &layout); err != nil {
			t.Fatalf("decode config get %s: %v", computersPath, err)
		}
		if layout.Value != "together" || layout.Redacted {
			t.Fatalf("config get %s = %#v, want unredacted together", computersPath, layout)
		}

		const alwaysOnPath = "shell.sessions.always_on"
		readAlwaysOn := func() string {
			t.Helper()
			out, _, getErr := executeRootCommand(t, deps, "config", "get", alwaysOnPath, "-o", "json")
			if getErr != nil {
				t.Fatalf("config get %s error = %v", alwaysOnPath, getErr)
			}
			var record configValueRecord
			if decodeErr := json.Unmarshal([]byte(out), &record); decodeErr != nil {
				t.Fatalf("decode config get %s: %v", alwaysOnPath, decodeErr)
			}
			return fmt.Sprint(record.Value)
		}
		if _, _, err := executeRootCommand(t, deps, "config", "set", alwaysOnPath, "drawer"); err != nil {
			t.Fatalf("config set %s error = %v", alwaysOnPath, err)
		}
		if got := readAlwaysOn(); got != "drawer" {
			t.Fatalf("config get %s = %q, want drawer", alwaysOnPath, got)
		}
		if _, _, err := executeRootCommand(t, deps, "config", "set", alwaysOnPath, "sideways"); err == nil ||
			!strings.Contains(err.Error(), "must be inline, strip or drawer") {
			t.Fatalf("config set %s sideways error = %v, want placement validation error", alwaysOnPath, err)
		}
		if _, _, err := executeRootCommand(t, deps, "config", "unset", alwaysOnPath); err != nil {
			t.Fatalf("config unset %s error = %v", alwaysOnPath, err)
		}
		if got := readAlwaysOn(); got != "inline" {
			t.Fatalf("config get %s after unset = %q, want inline", alwaysOnPath, got)
		}

		if _, _, err := executeRootCommand(
			t,
			deps,
			"config",
			"set",
			"roles",
			`{"auto_title":{"enabled":true,"provider":"pi","model":"anthropic/claude-haiku-4"}}`,
		); err != nil {
			t.Fatalf("config set roles error = %v", err)
		}
		configured, err = compozyconfig.LoadGlobalConfig(homePaths)
		if err != nil {
			t.Fatalf("LoadGlobalConfig(roles) error = %v", err)
		}
		if got := configured.Roles.AutoTitle; got.Model != "anthropic/claude-haiku-4" {
			t.Fatalf("Roles.AutoTitle = %#v, want configured model", got)
		}
	})
}

func TestConfigSetShouldManageLoopLifecycleDefaults(t *testing.T) {
	t.Parallel()
	t.Run("Should persist every agent mutable loop lifecycle path", func(t *testing.T) {
		t.Parallel()

		deps := newDefaultProfileWorkspaceTestDeps(t, &stubClient{})
		values := []struct {
			path  string
			value string
		}{
			{path: "loops.defaults.delivery.retry.max_attempts", value: "4"},
			{path: "loops.defaults.delivery.retry.backoff_base", value: "2s"},
			{path: "loops.defaults.delivery.retry.backoff_max", value: "45s"},
			{path: "loops.defaults.delivery.liveness.silence_window", value: "20m"},
			{path: "loops.defaults.delivery.resume.death_streak_limit", value: "4"},
			{path: "loops.defaults.delivery.predicates.cost_limit", value: "12000"},
			{path: "loops.defaults.delivery.waits.admission_attempts", value: "4"},
			{path: "loops.defaults.delivery.waits.admission_retry_interval", value: "75s"},
			{path: "loops.defaults.delivery.admission.tombstone_horizon", value: "240h"},
			{path: "loops.defaults.watch.retry.max_attempts", value: "2"},
			{path: "loops.defaults.watch.retry.backoff_base", value: "3s"},
			{path: "loops.defaults.watch.retry.backoff_max", value: "20s"},
			{path: "loops.defaults.watch.liveness.silence_window", value: "0s"},
			{path: "loops.defaults.watch.resume.death_streak_limit", value: "5"},
			{path: "loops.defaults.watch.predicates.cost_limit", value: "9000"},
			{path: "loops.defaults.watch.waits.admission_attempts", value: "2"},
			{path: "loops.defaults.watch.waits.admission_retry_interval", value: "30s"},
			{path: "loops.defaults.watch.admission.tombstone_horizon", value: "96h"},
			{path: "loops.breaker.threshold", value: "7"},
			{path: "loops.breaker.probe_interval", value: "90s"},
		}

		for _, value := range values {
			t.Run("Should set and get "+value.path, func(t *testing.T) {
				setOut, _, err := executeRootCommand(
					t,
					deps,
					"config",
					"set",
					value.path,
					value.value,
					"-o",
					"json",
				)
				if err != nil {
					t.Fatalf("config set %s error = %v", value.path, err)
				}

				var setRecord configSetRecord
				if err := json.Unmarshal([]byte(setOut), &setRecord); err != nil {
					t.Fatalf("json.Unmarshal(config set %s) error = %v", value.path, err)
				}
				if setRecord.Path != value.path {
					t.Fatalf("config set record path = %q, want %q", setRecord.Path, value.path)
				}

				getOut, _, err := executeRootCommand(t, deps, "config", "get", value.path, "-o", "json")
				if err != nil {
					t.Fatalf("config get %s error = %v", value.path, err)
				}
				var valueRecord configValueRecord
				if err := json.Unmarshal([]byte(getOut), &valueRecord); err != nil {
					t.Fatalf("json.Unmarshal(config get %s) error = %v", value.path, err)
				}
				if got := fmt.Sprint(valueRecord.Value); got != value.value {
					t.Fatalf("config get %s value = %q, want %q", value.path, got, value.value)
				}
			})
		}
	})
}

const (
	moveSizeConfigPath    = "agents.always_on.move.max_payload_bytes"
	moveTimeoutConfigPath = "agents.always_on.move.phase_timeout"
)

func TestConfigSetAgentOverrideIsOperatorOnly(t *testing.T) {
	t.Parallel()
	const path = "agents.overrides.orchestrator.permissions"

	t.Run("Should let the operator set the daily notice limit to zero", func(t *testing.T) {
		t.Parallel()
		deps := newDefaultProfileWorkspaceTestDeps(t, &stubClient{})
		const key = "agents.always_on.notices_per_day"
		if _, _, err := executeRootCommand(t, deps, "config", "set", key, "0", "-o", "json"); err != nil {
			t.Fatal(err)
		}
		out, _, err := executeRootCommand(t, deps, "config", "get", key, "-o", "json")
		if err != nil {
			t.Fatal(err)
		}
		var record configValueRecord
		if err := json.Unmarshal([]byte(out), &record); err != nil || fmt.Sprint(record.Value) != "0" {
			t.Fatal(out, err)
		}
	})
	t.Run("Should persist an operator override for a bundled agent", func(t *testing.T) {
		t.Parallel()
		deps := newDefaultProfileWorkspaceTestDeps(t, &stubClient{})
		if _, _, err := executeRootCommand(t, deps, "config", "set", path, "approve-all", "-o", "json"); err != nil {
			t.Fatalf("config set %s error = %v", path, err)
		}
		getOut, _, err := executeRootCommand(t, deps, "config", "get", path, "-o", "json")
		if err != nil {
			t.Fatalf("config get %s error = %v", path, err)
		}
		var valueRecord configValueRecord
		if err := json.Unmarshal([]byte(getOut), &valueRecord); err != nil {
			t.Fatalf("json.Unmarshal(config get) error = %v", err)
		}
		if got := fmt.Sprint(valueRecord.Value); got != "approve-all" {
			t.Fatalf("config get %s value = %q, want approve-all", path, got)
		}
	})

	t.Run("Should refuse set and unset from an agent session", func(t *testing.T) {
		t.Parallel()
		for _, identity := range []struct{ key, value string }{
			{key: agentidentity.EnvSessionID, value: "sess-agent"},
			{key: agentidentity.EnvAgent, value: "orchestrator"},
		} {
			deps := newDefaultProfileWorkspaceTestDeps(t, &stubClient{})
			deps.getenv = func(key string) string {
				if key == identity.key {
					return identity.value
				}
				return ""
			}
			for _, args := range [][]string{
				{"set", path, "approve-all"}, {"unset", path},
				{"edit"}, {"reload"},
				{"set", "roles.action_review.enabled", "false"}, {"unset", "roles.action_review.enabled"},
				{"set", "roles", "{}"}, {"unset", "roles"},
				{"set", moveSizeConfigPath, "16777216"},
				{"unset", moveSizeConfigPath},
				{"set", moveTimeoutConfigPath, "10m"}, {"unset", moveTimeoutConfigPath},
				{"set", "agents.always_on.hold_timeout", "1ms"}, {"unset", "agents.always_on.hold_timeout"},
				{"set", "agents.always_on.delivery_check", "false"}, {"unset", "agents.always_on.delivery_check"},
				{"set", "remote.push.enabled", "false"}, {"unset", "remote.push.enabled"},
				{"set", "agents.always_on.notices_per_day", "0"}, {"unset", "agents.always_on.notices_per_day"},
				{"set", "agents.always_on.monthly_usd_limit", "0"}, {"unset", "agents.always_on.monthly_usd_limit"},
				{"set", "agents.always_on.monthly_token_limit", "0"}, {"unset", "agents.always_on.monthly_token_limit"},
				{"set", "permissions.mode", "approve-all"}, {"unset", "permissions.mode"},
			} {
				_, _, err := executeRootCommand(t, deps, append([]string{"config"}, args...)...)
				if err == nil || !strings.Contains(err.Error(), "agent_override_operator_only") {
					t.Fatalf("config %s with %s error = %v, want agent_override_operator_only", args[0],
						identity.key, err)
				}
			}
		}
	})
}

func TestConfigCommandsManageDynamicLoopInputDefaults(t *testing.T) {
	t.Parallel()

	var calls []contract.PutLoopInputDefaultRequest
	client := &stubClient{
		putLoopInputDefaultFn: func(
			_ context.Context,
			workspaceID string,
			loopName string,
			key string,
			request contract.PutLoopInputDefaultRequest,
		) (contract.LoopInputDefaultResponse, error) {
			if workspaceID != "/workspace/project" || loopName != "review-and-fix" || key == "" {
				t.Fatalf("PutLoopInputDefault() target = %s/%s/%s", workspaceID, loopName, key)
			}
			calls = append(calls, request)
			return contract.LoopInputDefaultResponse{
				LoopName: loopName, Key: key, Scope: request.Scope, Present: true, Value: request.Value,
			}, nil
		},
	}
	deps := newDefaultProfileWorkspaceTestDeps(t, client)
	for _, testCase := range []struct {
		path      string
		rawValue  string
		wantValue any
	}{
		{path: "loops.inputs.review-and-fix.auto_commit", rawValue: "false", wantValue: false},
		{path: "loops.inputs.review-and-fix.retries", rawValue: "0", wantValue: float64(0)},
		{path: "loops.inputs.review-and-fix.reviewer", rawValue: "", wantValue: ""},
		{
			path:      "loops.inputs.review-and-fix.runtime",
			rawValue:  `{"provider":"codex","model":"gpt-5.6","reasoning":"high"}`,
			wantValue: map[string]any{"provider": "codex", "model": "gpt-5.6", "reasoning": "high"},
		},
	} {
		stdout, _, err := executeRootCommand(
			t,
			deps,
			"config", "set", testCase.path, testCase.rawValue, "-o", "json",
		)
		if err != nil {
			t.Fatalf("config set %s error = %v", testCase.path, err)
		}
		var setRecord configSetRecord
		if err := json.Unmarshal([]byte(stdout), &setRecord); err != nil {
			t.Fatalf("json.Unmarshal(config set %s) error = %v", testCase.path, err)
		}
		if setRecord.Path != testCase.path || !reflect.DeepEqual(setRecord.Value, testCase.wantValue) {
			t.Fatalf("config set %s record = %#v, want %#v", testCase.path, setRecord, testCase.wantValue)
		}
	}
	if len(calls) != 4 {
		t.Fatalf("PutLoopInputDefault() calls = %d, want 4", len(calls))
	}
	for _, call := range calls {
		if call.Scope != contract.LoopInputDefaultsScopeUser {
			t.Fatalf("PutLoopInputDefault() scope = %q, want user", call.Scope)
		}
	}
}

func TestConfigSetReportsMutationLifecycle(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name             string
		path             string
		value            string
		wantLifecycle    string
		wantApplied      bool
		wantRestart      bool
		wantRestartScope string
	}{
		{
			name: "Should apply a new log level without a daemon restart",
			path: "log.level", value: "debug", wantLifecycle: "live", wantApplied: true,
		},
		{
			name: "Should apply the payload size limit to new agent moves without a daemon restart",
			path: moveSizeConfigPath, value: "1048576", wantLifecycle: "live", wantApplied: true,
		},
		{
			name: "Should apply the phase timeout to new agent moves without a daemon restart",
			path: moveTimeoutConfigPath, value: "15m", wantLifecycle: "live", wantApplied: true,
		},
		{
			name: "Should disable agent notices on the phone without a daemon restart",
			path: "remote.push.notices", value: "false", wantLifecycle: "live", wantApplied: true,
		},
		{
			name:             "Should report daemon restart for the forwarding limit",
			path:             "session.messaging.max_hops",
			value:            "16",
			wantLifecycle:    "restart-required",
			wantRestart:      true,
			wantRestartScope: "daemon",
		},
		{
			name:             "Should report daemon restart for persisted log rotation",
			path:             "log.max_size_mb",
			value:            "20",
			wantLifecycle:    "restart-required",
			wantRestart:      true,
			wantRestartScope: "daemon",
		},
		{
			name:          "Should report applied now for disabled skills",
			path:          "skills.disabled_skills",
			value:         `["agent-browser"]`,
			wantLifecycle: "live",
			wantApplied:   true,
		},
		{
			name:          "Should apply command palette personalization live",
			path:          "cmd_palette.personalization",
			value:         "false",
			wantLifecycle: "live",
			wantApplied:   true,
		},
		{
			name:          "Should apply command palette fallback targets live",
			path:          "cmd_palette.fallback_targets",
			value:         `["agent"]`,
			wantLifecycle: "live",
			wantApplied:   true,
		},
		{
			name:          "Should apply the extension side-load policy live",
			path:          "extensions.trust.allow_unverified",
			value:         "true",
			wantLifecycle: "live",
			wantApplied:   true,
		},
		{
			name:          "Should apply the client request budget live",
			path:          "client.request_timeout",
			value:         "2m",
			wantLifecycle: "live",
			wantApplied:   true,
		},
		{
			name:          "Should apply the Marketplace catalog base URL live",
			path:          "marketplace.catalog.base_url",
			value:         "http://127.0.0.1:64135",
			wantLifecycle: "live",
			wantApplied:   true,
		},
		{
			name:          "Should apply the Marketplace catalog TTL live",
			path:          "marketplace.catalog.ttl",
			value:         "30m",
			wantLifecycle: "live",
			wantApplied:   true,
		},
		{
			name:          "Should apply the Marketplace catalog timeout live",
			path:          "marketplace.catalog.timeout",
			value:         "5s",
			wantLifecycle: "live",
			wantApplied:   true,
		},
		{
			name:             "Should report daemon restart for loop defaults",
			path:             "loops.defaults.delivery.fan_out_width",
			value:            "3",
			wantLifecycle:    "restart-required",
			wantRestart:      true,
			wantRestartScope: "daemon",
		},
		{
			name:             "Should report daemon restart for Goal context policy",
			path:             "goals.context_nudge_ratio",
			value:            "0.4",
			wantLifecycle:    "restart-required",
			wantRestart:      true,
			wantRestartScope: "daemon",
		},
		{
			name:             "Should report daemon restart for Goal outbox batch size",
			path:             "goals.outbox_batch_size",
			value:            "64",
			wantLifecycle:    "restart-required",
			wantRestart:      true,
			wantRestartScope: "daemon",
		},
		{
			name:             "Should report daemon restart for Goal outbox poll interval",
			path:             "goals.outbox_poll_interval",
			value:            "750ms",
			wantLifecycle:    "restart-required",
			wantRestart:      true,
			wantRestartScope: "daemon",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			deps := newDefaultProfileWorkspaceTestDeps(t, &stubClient{})
			out, _, err := executeRootCommand(t, deps, "config", "set", tt.path, tt.value, "-o", "json")
			if err != nil {
				t.Fatalf("config set %s error = %v", tt.path, err)
			}
			var record configSetRecord
			if err := json.Unmarshal([]byte(out), &record); err != nil {
				t.Fatalf("json.Unmarshal(config set %s) error = %v", tt.path, err)
			}
			if record.Lifecycle != tt.wantLifecycle {
				t.Fatalf("config set %s lifecycle = %q, want %q", tt.path, record.Lifecycle, tt.wantLifecycle)
			}
			if record.Applied != tt.wantApplied {
				t.Fatalf("config set %s applied = %v, want %v", tt.path, record.Applied, tt.wantApplied)
			}
			if record.RestartRequired != tt.wantRestart {
				t.Fatalf(
					"config set %s restart_required = %v, want %v",
					tt.path,
					record.RestartRequired,
					tt.wantRestart,
				)
			}
			if record.RestartScope != tt.wantRestartScope {
				t.Fatalf("config set %s restart_scope = %q, want %q", tt.path, record.RestartScope, tt.wantRestartScope)
			}
		})
	}

	t.Run("Should tell the user to start a new session for the permission mode", func(t *testing.T) {
		t.Parallel()

		deps := newDefaultProfileWorkspaceTestDeps(t, &stubClient{})
		out, _, err := executeRootCommand(t, deps, "config", "set", "permissions.mode", "approve-reads", "-o", "json")
		if err != nil {
			t.Fatalf("config set permissions.mode error = %v", err)
		}
		var record configSetRecord
		if err := json.Unmarshal([]byte(out), &record); err != nil {
			t.Fatalf("json.Unmarshal(config set permissions.mode) error = %v", err)
		}
		if record.Lifecycle != "session-rebind" || record.NextAction != "new-session" ||
			!record.Applied || record.RestartRequired {
			t.Fatalf("config set permissions.mode record = %#v, want applied to new sessions", record)
		}
	})

	t.Run("Should require a daemon restart for local CPU export", func(t *testing.T) {
		t.Parallel()
		deps := newDefaultProfileWorkspaceTestDeps(t, &stubClient{})
		for key, value := range map[string]string{"observability.pyroscope.enabled": "true", "observability.pyroscope.port": "4041"} {
			out, _, err := executeRootCommand(t, deps, "config", "set", key, value, "-o", "json")
			if err != nil {
				t.Fatal(err)
			}
			var record configSetRecord
			if err := json.Unmarshal([]byte(out), &record); err != nil {
				t.Fatal(err)
			}
			if !record.RestartRequired || record.Applied || record.NextAction != "restart-daemon" {
				t.Fatalf("config set %s = %+v", key, record)
			}
		}
		if _, _, err := executeRootCommand(
			t,
			deps,
			"config",
			"set",
			"observability.pyroscope.port",
			"65536",
		); !errors.Is(err, compozyconfig.ErrPyroscopePort) {
			t.Fatalf("invalid port error = %v", err)
		}
	})

	t.Run("Should report a daemon restart for the OTel export switch [UT-008]", func(t *testing.T) {
		t.Parallel()

		deps := newDefaultProfileWorkspaceTestDeps(t, &stubClient{})
		out, _, err := executeRootCommand(t, deps, "config", "set", "observability.otel.enabled", "true", "-o", "json")
		if err != nil {
			t.Fatalf("config set observability.otel.enabled error = %v", err)
		}
		var record configSetRecord
		if err := json.Unmarshal([]byte(out), &record); err != nil {
			t.Fatalf("json.Unmarshal(config set observability.otel.enabled) error = %v", err)
		}
		if record.Value != true || record.Lifecycle != "restart-required" || record.NextAction != "restart-daemon" ||
			record.Applied || !record.RestartRequired || record.RestartScope != "daemon" {
			t.Fatalf(
				"config set observability.otel.enabled record = %#v, want saved restart-required daemon restart",
				record,
			)
		}
	})

	t.Run("Should reject an OTel endpoint carrying a secret without saving or echoing it", func(t *testing.T) {
		t.Parallel()

		deps := newDefaultProfileWorkspaceTestDeps(t, &stubClient{})
		const endpoint = "https://user:s3cret@collector.example:4318/otlp?token=s3cret"
		out, stderr, err := executeRootCommand(t, deps, "config", "set", "observability.otel.endpoint", endpoint)
		if want := "observability.otel.endpoint must be an http(s) URL with a host"; err == nil ||
			!strings.Contains(err.Error(), want) {
			t.Fatalf("config set observability.otel.endpoint error = %v, want %q", err, want)
		}
		if strings.Contains(err.Error()+out+stderr, "s3cret") {
			t.Fatalf("config set echoed the secret: err=%v stdout=%q stderr=%q", err, out, stderr)
		}
		homePaths, err := deps.resolveHome()
		if err != nil {
			t.Fatalf("resolveHome() error = %v", err)
		}
		if _, err := os.Stat(homePaths.ConfigFile); !os.IsNotExist(err) {
			t.Fatalf("global config stat error = %v, want no file written", err)
		}
	})

	t.Run("Should reject global-only Marketplace catalog writes at workspace scope", func(t *testing.T) {
		t.Parallel()

		deps := newDefaultProfileWorkspaceTestDeps(t, &stubClient{})
		workspaceRoot := t.TempDir()
		_, _, err := executeRootCommand(
			t,
			deps,
			"config",
			"set",
			"marketplace.catalog.ttl",
			"30m",
			"--scope",
			"workspace",
			"--workspace",
			workspaceRoot,
		)
		if err == nil || !strings.Contains(err.Error(), "global-only") {
			t.Fatalf("config set workspace Marketplace error = %v, want global-only rejection", err)
		}
		workspaceConfig := filepath.Join(workspaceRoot, compozyconfig.DirName, compozyconfig.ConfigName)
		if _, statErr := os.Stat(workspaceConfig); !os.IsNotExist(statErr) {
			t.Fatalf("workspace config stat error = %v, want no file", statErr)
		}
	})
}

func TestConfigSkillSourceValuesAndValidationRendering(t *testing.T) {
	t.Parallel()

	t.Run("Should parse comma JSON and empty list forms identically", func(t *testing.T) {
		t.Parallel()

		for _, testCase := range []struct {
			name string
			raw  string
			want []string
		}{
			{name: "comma separated", raw: "agents,claude", want: []string{"agents", "claude"}},
			{name: "JSON array", raw: `["agents","claude"]`, want: []string{"agents", "claude"}},
			{name: "empty", raw: "", want: []string{}},
		} {
			t.Run("Should parse "+testCase.name, func(t *testing.T) {
				t.Parallel()

				deps := newDefaultProfileWorkspaceTestDeps(t, &stubClient{})
				out, _, err := executeRootCommand(
					t, deps, "config", "set", "skills.sources", testCase.raw, "-o", "json",
				)
				if err != nil {
					t.Fatalf("config set skills.sources error = %v", err)
				}
				var record configSetRecord
				if err := json.Unmarshal([]byte(out), &record); err != nil {
					t.Fatalf("json.Unmarshal(config set skills.sources) error = %v", err)
				}
				got, ok := record.Value.([]any)
				if !ok || len(got) != len(testCase.want) {
					t.Fatalf("config set skills.sources value = %#v, want %#v", record.Value, testCase.want)
				}
				for index := range testCase.want {
					if got[index] != testCase.want[index] {
						t.Fatalf(
							"config set skills.sources value[%d] = %#v, want %q",
							index,
							got[index],
							testCase.want[index],
						)
					}
				}
			})
		}
	})

	t.Run("Should render an unknown preset as the portable JSON error with exit one", func(t *testing.T) {
		t.Parallel()

		deps := newDefaultProfileWorkspaceTestDeps(t, &stubClient{})
		exitCode, _, stderr := executeRootCommandWithExit(
			t, deps, "config", "set", "skills.sources", "agnets", "-o", "json",
		)
		if exitCode != 1 {
			t.Fatalf("config set skills.sources exit code = %d, want 1", exitCode)
		}
		var payload contract.SkillSourceValidationErrorResponse
		if err := json.Unmarshal([]byte(stderr), &payload); err != nil {
			t.Fatalf("json.Unmarshal(config source error) error = %v; body=%q", err, stderr)
		}
		if payload.Error.Code != "unknown_skill_source" ||
			payload.Error.Suggestion != "agents" ||
			!slices.Equal(payload.Error.Valid, []string{"agents", "claude"}) {
			t.Fatalf("config source error = %#v, want portable unknown-source payload", payload)
		}
	})

	t.Run("Should reject a non-source workspace skill field without writing a file", func(t *testing.T) {
		t.Parallel()

		deps := newDefaultProfileWorkspaceTestDeps(t, &stubClient{})
		workspaceRoot := t.TempDir()
		exitCode, _, stderr := executeRootCommandWithExit(
			t,
			deps,
			"config", "set", "skills.poll_interval", "9s",
			"--scope", "workspace", "--workspace", workspaceRoot, "-o", "json",
		)
		if exitCode != 1 {
			t.Fatalf("config set skills.poll_interval exit code = %d, want 1", exitCode)
		}
		var payload contract.SkillSourceValidationErrorResponse
		if err := json.Unmarshal([]byte(stderr), &payload); err != nil {
			t.Fatalf("json.Unmarshal(config source error) error = %v; body=%q", err, stderr)
		}
		if payload.Error.Code != "workspace_scope_field_forbidden" || payload.Error.Field != "poll_interval" {
			t.Fatalf("config source error = %#v, want forbidden poll_interval", payload)
		}
		workspaceConfig := filepath.Join(workspaceRoot, compozyconfig.DirName, compozyconfig.ConfigName)
		if _, err := os.Stat(workspaceConfig); !os.IsNotExist(err) {
			t.Fatalf("workspace config stat error = %v, want no file", err)
		}
	})
}

func TestConfigSetDisabledSkillsUsesDaemonSettingsWhenRunning(t *testing.T) {
	t.Parallel()

	var captured UpdateSettingsSkillsRequest
	client := &stubClient{
		updateSettingsSkillsFn: func(
			_ context.Context,
			request UpdateSettingsSkillsRequest,
		) (SettingsMutationRecord, error) {
			captured = request
			return SettingsMutationRecord{
				Section:          "skills",
				Scope:            contract.SettingsScopeUser,
				Lifecycle:        contract.SettingsApplyLifecycleLive,
				ApplyRecordID:    "cfgapp-test",
				Applied:          true,
				ActiveGeneration: 1,
				ActiveConfigHash: "sha256:test",
				NextAction:       contract.SettingsApplyNextActionNone,
			}, nil
		},
	}

	deps := newDefaultProfileWorkspaceTestDeps(t, client)
	deps.readDaemonInfo = func(string) (compozydaemon.Info, error) {
		return compozydaemon.Info{PID: 42, Port: 2123, StartedAt: fixedTestNow}, nil
	}
	deps.processAlive = func(pid int) bool { return pid == 42 }

	out, _, err := executeRootCommand(
		t,
		deps,
		"config",
		"set",
		"skills.disabled_skills",
		`["agent-browser"]`,
		"-o",
		"json",
	)
	if err != nil {
		t.Fatalf("config set disabled skills error = %v", err)
	}

	if got, want := captured.Config.DisabledSkills, []string{
		"agent-browser",
	}; strings.Join(
		got,
		",",
	) != strings.Join(
		want,
		",",
	) {
		t.Fatalf("daemon settings payload disabled_skills = %#v, want %#v", got, want)
	}
	if !captured.Config.Enabled {
		t.Fatal("daemon settings payload unexpectedly disabled skills subsystem")
	}

	homePaths, err := deps.resolveHome()
	if err != nil {
		t.Fatalf("resolveHome() error = %v", err)
	}
	if _, err := os.Stat(homePaths.ConfigFile); !os.IsNotExist(err) {
		t.Fatalf("config set wrote local overlay while daemon-backed path should own persistence: stat err=%v", err)
	}

	var record configSetRecord
	if err := json.Unmarshal([]byte(out), &record); err != nil {
		t.Fatalf("json.Unmarshal(config set disabled skills) error = %v", err)
	}
	if record.Lifecycle != string(contract.SettingsApplyLifecycleLive) || !record.Applied {
		t.Fatalf("config set disabled skills record = %#v, want live/applied=true", record)
	}
}

func TestConfigSetSkillSourcesRoutesProfileAndWorkspaceThroughDaemon(t *testing.T) {
	t.Parallel()
	t.Run("Should route scoped skill source writes through the daemon", func(t *testing.T) {
		t.Parallel()

		workspaceRoot := t.TempDir()
		type capturedCall struct {
			query   settingsSkillsScopeQuery
			request UpdateSettingsSkillsRequest
		}
		var captured []capturedCall
		base := &stubClient{
			getWorkspaceFn: func(_ context.Context, ref string) (WorkspaceDetailRecord, error) {
				if strings.TrimSpace(ref) != workspaceRoot && strings.TrimSpace(ref) != "ws-alpha" {
					return WorkspaceDetailRecord{}, fmt.Errorf("unexpected workspace ref %q", ref)
				}
				return WorkspaceDetailRecord{
					Workspace: WorkspaceRecord{ID: "ws-alpha", Name: "alpha", RootDir: workspaceRoot},
				}, nil
			},
		}
		client := &profileAwareStubClient{
			stubClient: base,
			profileClientStub: &profileClientStub{profiles: []contract.Profile{
				{Name: "default", State: "active"},
				{Name: "marketing", State: "active"},
			}},
			updateSettingsSkillsAtScopeFn: func(
				_ context.Context,
				query settingsSkillsScopeQuery,
				request UpdateSettingsSkillsRequest,
			) (SettingsMutationRecord, error) {
				captured = append(captured, capturedCall{query: query, request: request})
				return SettingsMutationRecord{
					Section: "skills", Scope: query.Scope,
					Lifecycle: contract.SettingsApplyLifecycleLive, Applied: true,
				}, nil
			},
		}
		deps := newTestDeps(t, client)
		deps.getwd = func() (string, error) { return workspaceRoot, nil }
		deps.readDaemonInfo = func(string) (compozydaemon.Info, error) {
			return compozydaemon.Info{PID: 42, Port: 2123, StartedAt: fixedTestNow}, nil
		}
		deps.processAlive = func(pid int) bool { return pid == 42 }

		_, _, err := executeRootCommand(
			t, deps,
			"--profile", "marketing", "config", "set", "skills.sources", "agents,claude",
			"--scope", "profile", "--workspace", workspaceRoot,
		)
		if err != nil {
			t.Fatalf("profile config set skills.sources error = %v", err)
		}
		_, _, err = executeRootCommand(
			t, deps,
			"config", "set", "skills.custom_sources", "./team-skills",
			"--scope", "workspace", "--workspace", workspaceRoot,
		)
		if err != nil {
			t.Fatalf("workspace config set skills.custom_sources error = %v", err)
		}
		_, _, err = executeRootCommand(
			t, deps,
			"config", "unset", "skills.sources",
			"--scope", "workspace", "--workspace", workspaceRoot,
		)
		if err != nil {
			t.Fatalf("workspace config unset skills.sources error = %v", err)
		}
		if len(captured) != 3 {
			t.Fatalf("scoped daemon calls = %d, want 3", len(captured))
		}
		profileOverride := captured[0].request.Override
		if captured[0].query.Scope != contract.SettingsScopeProfile || captured[0].query.Profile != "marketing" ||
			profileOverride == nil || !profileOverride.Sources.Present || profileOverride.Sources.Null ||
			!slices.Equal(profileOverride.Sources.Value, []string{"agents", "claude"}) ||
			profileOverride.CustomSources.Present {
			t.Fatalf("profile daemon call = %#v", captured[0])
		}
		workspaceOverride := captured[1].request.Override
		if captured[1].query.Scope != contract.SettingsScopeWorkspace || captured[1].query.WorkspaceID != "ws-alpha" ||
			workspaceOverride == nil || workspaceOverride.Sources.Present ||
			!workspaceOverride.CustomSources.Present ||
			!slices.Equal(workspaceOverride.CustomSources.Value, []string{"./team-skills"}) {
			t.Fatalf("workspace daemon call = %#v", captured[1])
		}
		unsetOverride := captured[2].request.Override
		if unsetOverride == nil || !unsetOverride.Sources.Present || !unsetOverride.Sources.Null ||
			unsetOverride.CustomSources.Present {
			t.Fatalf("workspace unset daemon call = %#v", captured[2])
		}
	})
}

func TestConfigSetWindowManagerWritesOverlayAndReloadsWhenDaemonRuns(t *testing.T) {
	t.Parallel()

	var reloadCalls int
	client := &stubClient{
		reloadSettingsFn: func(context.Context) (SettingsMutationRecord, error) {
			reloadCalls++
			return SettingsMutationRecord{
				Section:          "window-manager",
				Scope:            contract.SettingsScopeUser,
				Lifecycle:        contract.SettingsApplyLifecycleLive,
				ApplyRecordID:    "cfgapp-window-manager",
				Applied:          true,
				ActiveGeneration: 2,
				ActiveConfigHash: "sha256:window-manager",
				NextAction:       contract.SettingsApplyNextActionNone,
			}, nil
		},
	}

	deps := newDefaultProfileWorkspaceTestDeps(t, client)
	deps.readDaemonInfo = func(string) (compozydaemon.Info, error) {
		return compozydaemon.Info{PID: 42, Port: 2123, StartedAt: fixedTestNow}, nil
	}
	deps.processAlive = func(pid int) bool { return pid == 42 }

	out, _, err := executeRootCommand(
		t,
		deps,
		"config",
		"set",
		"window_manager.nav_stack_limit",
		"1",
		"-o",
		"json",
	)
	if err != nil {
		t.Fatalf("config set window_manager.nav_stack_limit error = %v", err)
	}
	if reloadCalls != 1 {
		t.Fatalf("ReloadSettings calls = %d, want 1", reloadCalls)
	}

	homePaths, err := deps.resolveHome()
	if err != nil {
		t.Fatalf("resolveHome() error = %v", err)
	}
	cfg, err := compozyconfig.LoadGlobalConfig(homePaths)
	if err != nil {
		t.Fatalf("LoadGlobalConfig() error = %v", err)
	}
	if cfg.WindowManager.NavStackLimit != 1 {
		t.Fatalf("WindowManager.NavStackLimit = %d, want 1", cfg.WindowManager.NavStackLimit)
	}

	var record configSetRecord
	if err := json.Unmarshal([]byte(out), &record); err != nil {
		t.Fatalf("json.Unmarshal(config set window manager) error = %v", err)
	}
	if record.Lifecycle != string(contract.SettingsApplyLifecycleLive) || !record.Applied ||
		record.RestartRequired {
		t.Fatalf("config set window manager record = %#v, want live/applied=true", record)
	}

	t.Run("Should save a permitted shell edit without a global settings reload", func(t *testing.T) {
		client.getSessionFn = func(_ context.Context, id string) (SessionRecord, error) {
			if id != "session" {
				t.Fatalf("unexpected session lookup %q", id)
			}
			return SessionRecord{
				ID: "session", ProfileID: store.DefaultProfileID, AgentName: "coder",
				State: session.StateActive,
			}, nil
		}
		deps.getenv = testAgentIdentityEnv("session", "coder")
		for _, args := range [][]string{
			{"config", "set", "window_manager.nav_stack_limit", "2", "-o", "json"},
			{"config", "unset", "window_manager.nav_stack_limit", "-o", "json"},
		} {
			output, _, err := executeRootCommand(t, deps, args...)
			if err != nil {
				t.Fatal(err)
			}
			var result configSetRecord
			if err := json.Unmarshal([]byte(output), &result); err != nil {
				t.Fatal(err)
			}
			if reloadCalls != 1 || result.Applied || !strings.Contains(result.NextAction, "compozy config reload") {
				t.Fatalf("shell %s: %d reloads, response %s", args[1], reloadCalls, output)
			}
		}
	})
}

func TestConfigSetAttentionUsesDaemonSettingsWhenRunning(t *testing.T) {
	t.Parallel()

	var captured UpdateSettingsAttentionRequest
	client := &stubClient{
		updateSettingsAttentionFn: func(
			_ context.Context,
			request UpdateSettingsAttentionRequest,
		) (SettingsMutationRecord, error) {
			captured = request
			return SettingsMutationRecord{
				Section:          "attention",
				Scope:            contract.SettingsScopeUser,
				Lifecycle:        contract.SettingsApplyLifecycleLive,
				ApplyRecordID:    "cfgapp-attention",
				Applied:          true,
				ActiveGeneration: 3,
				ActiveConfigHash: "sha256:attention",
				NextAction:       contract.SettingsApplyNextActionNone,
			}, nil
		},
	}

	deps := newDefaultProfileWorkspaceTestDeps(t, client)
	deps.readDaemonInfo = func(string) (compozydaemon.Info, error) {
		return compozydaemon.Info{PID: 42, Port: 2123, StartedAt: fixedTestNow}, nil
	}
	deps.processAlive = func(pid int) bool { return pid == 42 }

	out, _, err := executeRootCommand(t, deps, "config", "set", "attention.system", "true", "-o", "json")
	if err != nil {
		t.Fatalf("config set attention.system error = %v", err)
	}
	if !captured.Config.System || !captured.Config.Toasts || !captured.Config.Sound {
		t.Fatalf("daemon attention payload = %#v, want complete defaults with system=true", captured.Config)
	}
	if captured.Config.MutedWorkspaces != nil {
		t.Fatal("daemon attention muted_workspaces was sent by config set, want profile mutes untouched")
	}
	payload, err := json.Marshal(captured.Config)
	if err != nil {
		t.Fatalf("json.Marshal(daemon attention payload) error = %v", err)
	}
	if bytes.Contains(payload, []byte(`"muted_workspaces"`)) {
		t.Fatalf("daemon attention payload JSON = %s, want profile mutes omitted", payload)
	}

	homePaths, err := deps.resolveHome()
	if err != nil {
		t.Fatalf("resolveHome() error = %v", err)
	}
	if _, err := os.Stat(homePaths.ConfigFile); !os.IsNotExist(err) {
		t.Fatalf("config set wrote local overlay while daemon-backed path should own persistence: stat err=%v", err)
	}

	var record configSetRecord
	if err := json.Unmarshal([]byte(out), &record); err != nil {
		t.Fatalf("json.Unmarshal(config set attention) error = %v", err)
	}
	if record.Lifecycle != string(contract.SettingsApplyLifecycleLive) || !record.Applied ||
		record.RestartRequired {
		t.Fatalf("config set attention record = %#v, want live/applied=true", record)
	}
}

func TestConfigSetProviderAdaptersUsesDaemonSettingsWhenRunning(t *testing.T) {
	t.Parallel()
	t.Run("Should apply the adapter policy to the running daemon", func(t *testing.T) {
		t.Parallel()
		var captured []UpdateSettingsProviderAdaptersRequest
		client := &stubClient{
			updateSettingsProviderAdaptersFn: func(
				_ context.Context,
				request UpdateSettingsProviderAdaptersRequest,
			) (SettingsMutationRecord, error) {
				captured = append(captured, request)
				return SettingsMutationRecord{
					Section: "provider-adapters", Scope: contract.SettingsScopeUser,
					Lifecycle: contract.SettingsApplyLifecycleLive, Applied: true,
				}, nil
			},
		}
		deps := newDefaultProfileWorkspaceTestDeps(t, client)
		deps.readDaemonInfo = func(string) (compozydaemon.Info, error) {
			return compozydaemon.Info{PID: 42, Port: 2123, StartedAt: fixedTestNow}, nil
		}
		deps.processAlive = func(pid int) bool { return pid == 42 }
		out, _, err := executeRootCommand(
			t, deps, "config", "set", "provider_adapters.auto_update", "false", "-o", "json",
		)
		if err != nil {
			t.Fatal(err)
		}
		var record configSetRecord
		if err := json.Unmarshal([]byte(out), &record); err != nil {
			t.Fatal(err)
		}
		if len(captured) != 1 || captured[0].Config.AutoUpdate || !record.Applied {
			t.Fatalf("requests = %+v, record = %+v", captured, record)
		}
	})
}

func TestConfigSetProviderUsageUsesDaemonSettingsWhenRunning(t *testing.T) {
	t.Parallel()

	// A full reload would also carry unrelated restart-required edits already
	// on disk; the section apply changes only provider usage, live.
	var captured []UpdateSettingsProviderUsageRequest
	var collectionProfiles []string
	client := &stubClient{
		updateSettingsProviderUsageFn: func(
			_ context.Context,
			request UpdateSettingsProviderUsageRequest,
			collectionProfile string,
		) (SettingsMutationRecord, error) {
			captured = append(captured, request)
			collectionProfiles = append(collectionProfiles, collectionProfile)
			return SettingsMutationRecord{
				Section:          "provider-usage",
				Scope:            contract.SettingsScopeUser,
				Lifecycle:        contract.SettingsApplyLifecycleLive,
				ApplyRecordID:    "cfgapp-provider-usage",
				Applied:          true,
				ActiveGeneration: 4,
				ActiveConfigHash: "sha256:provider-usage",
				NextAction:       contract.SettingsApplyNextActionNone,
			}, nil
		},
		reloadSettingsFn: func(context.Context) (SettingsMutationRecord, error) {
			t.Fatal("config set provider_usage reloaded the whole config, want the section apply")
			return SettingsMutationRecord{}, nil
		},
	}

	deps := newWorkspaceTestDeps(t, &profileAwareStubClient{
		stubClient: withWorkspaceResolution(client),
		profileClientStub: &profileClientStub{profiles: []contract.Profile{
			{Name: "default", State: "active"},
			{Name: "work", State: "active"},
		}},
	})
	deps.readDaemonInfo = func(string) (compozydaemon.Info, error) {
		return compozydaemon.Info{PID: 42, Port: 2123, StartedAt: fixedTestNow}, nil
	}
	deps.processAlive = func(pid int) bool { return pid == 42 }

	cases := []struct {
		args  []string
		check func(contract.SettingsProviderUsagePayload) bool
	}{
		{
			args:  []string{"provider_usage.enabled", "false"},
			check: func(p contract.SettingsProviderUsagePayload) bool { return !p.Enabled },
		},
		{
			args: []string{"provider_usage.refresh_interval", "10m"},
			check: func(p contract.SettingsProviderUsagePayload) bool {
				return p.Enabled && p.RefreshInterval == "10m0s"
			},
		},
		{
			args: []string{"provider_usage.providers.cursor.enabled", "false"},
			check: func(p contract.SettingsProviderUsagePayload) bool {
				cursor, ok := p.Providers["cursor"]
				return ok && cursor.Enabled != nil && !*cursor.Enabled && cursor.KeychainAccess == nil
			},
		},
		{
			args: []string{"provider_usage.providers.claude.keychain_access", "true"},
			check: func(p contract.SettingsProviderUsagePayload) bool {
				claude, ok := p.Providers["claude"]
				return ok && claude.KeychainAccess != nil && *claude.KeychainAccess
			},
		},
	}
	for _, tc := range cases {
		args := append([]string{"config", "set"}, tc.args...)
		out, _, err := executeRootCommand(t, deps, append(args, "-o", "json")...)
		if err != nil {
			t.Fatalf("config set %v error = %v", tc.args, err)
		}
		got := captured[len(captured)-1].Config
		if !tc.check(got) {
			t.Fatalf("config set %v daemon payload = %#v", tc.args, got)
		}
		var record configSetRecord
		if err := json.Unmarshal([]byte(out), &record); err != nil {
			t.Fatalf("json.Unmarshal(config set %v) error = %v", tc.args, err)
		}
		if record.Lifecycle != string(contract.SettingsApplyLifecycleLive) || !record.Applied {
			t.Fatalf("config set %v record = %#v, want live/applied=true", tc.args, record)
		}
	}

	// Consent from a CLI acting as another profile collects for that profile.
	_, _, err := executeRootCommand(t, deps,
		"config", "set", "provider_usage.providers.claude.keychain_access", "true",
		"--scope", "user", "--profile", "work", "-o", "json",
	)
	if err != nil {
		t.Fatalf("config set keychain_access --profile work error = %v", err)
	}
	if got := collectionProfiles[len(collectionProfiles)-1]; got != "work" {
		t.Fatalf("collection profile = %q, want work", got)
	}
}

func TestConfigSetShellUsesDaemonSettingsWhenRunning(t *testing.T) {
	t.Run("Should write only the selected shell setting through the daemon", func(t *testing.T) {
		t.Parallel()

		var captured UpdateSettingsShellRequest
		client := &stubClient{
			updateSettingsShellFn: func(
				_ context.Context,
				request UpdateSettingsShellRequest,
			) (SettingsMutationRecord, error) {
				captured = request
				return SettingsMutationRecord{
					Section:          "shell",
					Scope:            contract.SettingsScopeUser,
					Lifecycle:        contract.SettingsApplyLifecycleLive,
					ApplyRecordID:    "cfgapp-shell",
					Applied:          true,
					ActiveGeneration: 4,
					ActiveConfigHash: "sha256:shell",
					NextAction:       contract.SettingsApplyNextActionNone,
				}, nil
			},
		}

		deps := newDefaultProfileWorkspaceTestDeps(t, client)
		deps.readDaemonInfo = func(string) (compozydaemon.Info, error) {
			return compozydaemon.Info{PID: 42, Port: 2123, StartedAt: fixedTestNow}, nil
		}
		deps.processAlive = func(pid int) bool { return pid == 42 }

		out, _, err := executeRootCommand(
			t,
			deps,
			"config",
			"set",
			"shell.sessions.scope",
			"all-workspaces",
			"-o",
			"json",
		)
		if err != nil {
			t.Fatalf("config set shell.sessions.scope error = %v", err)
		}
		if captured.Config.Sessions.Sort != "" || captured.Config.Sessions.GroupBy != "" ||
			captured.Config.Sessions.Scope != contract.SettingsShellSessionScopeAllWorkspaces ||
			captured.Config.Sessions.Computers != nil ||
			captured.Config.Appearance != nil {
			t.Fatalf("daemon shell payload = %#v, want only scope=all-workspaces", captured.Config)
		}

		homePaths, err := deps.resolveHome()
		if err != nil {
			t.Fatalf("resolveHome() error = %v", err)
		}
		if _, err := os.Stat(homePaths.ConfigFile); !os.IsNotExist(err) {
			t.Fatalf("config set wrote local overlay while daemon-backed path should own persistence: stat err=%v", err)
		}

		var record configSetRecord
		if err := json.Unmarshal([]byte(out), &record); err != nil {
			t.Fatalf("json.Unmarshal(config set shell) error = %v", err)
		}
		if record.Lifecycle != string(contract.SettingsApplyLifecycleLive) || !record.Applied ||
			record.RestartRequired {
			t.Fatalf("config set shell record = %#v, want live/applied=true", record)
		}

		if _, _, err := executeRootCommand(
			t,
			deps,
			"config",
			"set",
			"shell.sessions.computers",
			"together",
		); err != nil {
			t.Fatalf("config set shell.sessions.computers error = %v", err)
		}
		want := contract.SettingsShellPayload{Sessions: contract.SettingsShellSessionsPayload{
			Computers: new(contract.SettingsShellSessionComputersTogether),
		}}
		if !reflect.DeepEqual(captured.Config, want) {
			t.Fatalf("daemon shell payload = %#v, want only computers=together", captured.Config)
		}
	})

	t.Run("Should send only the selected shell appearance value through the daemon", func(t *testing.T) {
		t.Parallel()

		calls := 0
		var captured UpdateSettingsShellRequest
		client := &stubClient{
			updateSettingsShellFn: func(
				_ context.Context,
				request UpdateSettingsShellRequest,
			) (SettingsMutationRecord, error) {
				calls++
				captured = request
				return SettingsMutationRecord{
					Section:    "shell",
					Scope:      contract.SettingsScopeUser,
					Lifecycle:  contract.SettingsApplyLifecycleLive,
					Applied:    true,
					NextAction: contract.SettingsApplyNextActionNone,
				}, nil
			},
		}
		deps := newDefaultProfileWorkspaceTestDeps(t, client)
		deps.readDaemonInfo = func(string) (compozydaemon.Info, error) {
			return compozydaemon.Info{PID: 42, Port: 2123, StartedAt: fixedTestNow}, nil
		}
		deps.processAlive = func(pid int) bool { return pid == 42 }

		if _, _, err := executeRootCommand(
			t, deps, "config", "set", "shell.appearance.mono_font", "JetBrains Mono", "-o", "json",
		); err != nil {
			t.Fatalf("config set shell.appearance.mono_font error = %v", err)
		}
		appearance := captured.Config.Appearance
		if appearance == nil || appearance.UIFont != nil || appearance.MonoFont == nil ||
			*appearance.MonoFont != "JetBrains Mono" || captured.Config.Sessions != (contract.SettingsShellSessionsPayload{}) {
			t.Fatalf("daemon shell payload = %#v, want only mono_font=JetBrains Mono", captured.Config)
		}

		if _, _, err := executeRootCommand(
			t, deps, "config", "set", "shell.appearance.ui_font", "Inter; color: red", "-o", "json",
		); err == nil || !strings.Contains(err.Error(), "shell.appearance.ui_font") {
			t.Fatalf("config set unsafe ui_font error = %v, want shell.appearance.ui_font validation error", err)
		}
		if calls != 1 {
			t.Fatalf("UpdateSettingsShell calls = %d, want unsafe font rejected before the daemon", calls)
		}

		if _, _, err := executeRootCommand(
			t, deps, "config", "set", "shell.appearance.text_size", "large", "-o", "json",
		); err != nil {
			t.Fatalf("config set shell.appearance.text_size error = %v", err)
		}
		appearance = captured.Config.Appearance
		if appearance == nil || appearance.MonoFont != nil || appearance.LetterSpacing != nil ||
			appearance.TextSize == nil || *appearance.TextSize != contract.SettingsShellTextSizeLarge {
			t.Fatalf("daemon shell payload = %#v, want only text_size=large", captured.Config)
		}

		if _, _, err := executeRootCommand(
			t, deps, "config", "set", "shell.appearance.letter_spacing", "loose", "-o", "json",
		); err == nil || !strings.Contains(err.Error(), "shell.appearance.letter_spacing") {
			t.Fatalf("config set unknown letter_spacing error = %v, want shell.appearance.letter_spacing error", err)
		}
		if calls != 2 {
			t.Fatalf("UpdateSettingsShell calls = %d, want unknown spacing rejected before the daemon", calls)
		}
	})

	t.Run("Should unset a shell font from the user config", func(t *testing.T) {
		t.Parallel()

		deps := newDefaultProfileWorkspaceTestDeps(t, &stubClient{})
		homePaths, err := deps.resolveHome()
		if err != nil {
			t.Fatalf("resolveHome() error = %v", err)
		}
		if err := os.MkdirAll(filepath.Dir(homePaths.ConfigFile), 0o755); err != nil {
			t.Fatalf("MkdirAll(config dir) error = %v", err)
		}
		if err := os.WriteFile(
			homePaths.ConfigFile,
			[]byte("[shell.appearance]\nui_font = \"Inter\"\nmono_font = \"JetBrains Mono\"\n"+
				"text_size = \"large\"\nletter_spacing = \"wide\"\n"),
			0o600,
		); err != nil {
			t.Fatalf("WriteFile(config) error = %v", err)
		}

		if _, _, err := executeRootCommand(
			t, deps, "config", "unset", "shell.appearance.ui_font", "-o", "json",
		); err != nil {
			t.Fatalf("config unset shell.appearance.ui_font error = %v", err)
		}
		loaded, err := compozyconfig.LoadForHome(homePaths)
		if err != nil {
			t.Fatalf("LoadForHome() error = %v", err)
		}
		if loaded.Shell.Appearance.UIFont != "" || loaded.Shell.Appearance.MonoFont != "JetBrains Mono" {
			t.Fatalf(
				"appearance after unset = %#v, want default ui_font and preserved mono_font",
				loaded.Shell.Appearance,
			)
		}

		if _, _, err := executeRootCommand(
			t, deps, "config", "unset", "shell.appearance.text_size", "-o", "json",
		); err != nil {
			t.Fatalf("config unset shell.appearance.text_size error = %v", err)
		}
		loaded, err = compozyconfig.LoadForHome(homePaths)
		if err != nil {
			t.Fatalf("LoadForHome() error = %v", err)
		}
		if loaded.Shell.Appearance.TextSize != "" ||
			loaded.Shell.Appearance.LetterSpacing != compozyconfig.ShellLetterSpacingWide {
			t.Fatalf(
				"appearance after text_size unset = %#v, want default size and preserved wide spacing",
				loaded.Shell.Appearance,
			)
		}
	})
}

func TestConfigSetReloadsReachableDaemonWhenProcessTimestampMetadataLags(t *testing.T) {
	t.Parallel()
	t.Run("Should reload a reachable daemon when process timestamp metadata lags", func(t *testing.T) {
		t.Parallel()

		reloadCalled := false
		client := &stubClient{
			daemonStatusFn: func(context.Context) (DaemonStatus, error) {
				return DaemonStatus{Status: "running", PID: 42}, nil
			},
			reloadSettingsFn: func(context.Context) (SettingsMutationRecord, error) {
				reloadCalled = true
				return SettingsMutationRecord{
					Lifecycle:        contract.SettingsApplyLifecycleLive,
					ApplyRecordID:    "cfgapp-late-metadata",
					Applied:          true,
					ActiveGeneration: 2,
					ActiveConfigHash: "sha256:late-metadata",
					NextAction:       contract.SettingsApplyNextActionNone,
				}, nil
			},
		}

		deps := newDefaultProfileWorkspaceTestDeps(t, client)
		deps.readDaemonInfo = func(string) (compozydaemon.Info, error) {
			return compozydaemon.Info{PID: 42, Port: 2123, StartedAt: fixedTestNow}, nil
		}
		deps.processAlive = func(pid int) bool { return pid == 42 }
		deps.processMatchesStartTime = func(int, time.Time) bool { return false }

		out, _, err := executeRootCommand(
			t,
			deps,
			"config",
			"set",
			"marketplace.catalog.base_url",
			"http://127.0.0.1:64135",
			"-o",
			"json",
		)
		if err != nil {
			t.Fatalf("config set marketplace catalog base URL error = %v", err)
		}
		if !reloadCalled {
			t.Fatal("ReloadSettings was not called through the reachable daemon")
		}

		var record configSetRecord
		if err := json.Unmarshal([]byte(out), &record); err != nil {
			t.Fatalf("json.Unmarshal(config set marketplace catalog base URL) error = %v", err)
		}
		if record.ApplyRecordID != "cfgapp-late-metadata" || record.ActiveGeneration != 2 || !record.Applied {
			t.Fatalf("config set record = %#v, want daemon-confirmed active generation", record)
		}
	})
}

func TestConfigSetPreservesOverriddenFeedbackAfterDaemonReload(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve overridden feedback after daemon reload", func(t *testing.T) {
		t.Parallel()

		client := &stubClient{
			daemonStatusFn: func(context.Context) (DaemonStatus, error) {
				return DaemonStatus{Status: "running", PID: 42}, nil
			},
			reloadSettingsFn: func(context.Context) (SettingsMutationRecord, error) {
				return SettingsMutationRecord{
					Lifecycle:     contract.SettingsApplyLifecycleLive,
					ApplyRecordID: "cfgapp-overridden",
					Applied:       true,
					NextAction:    contract.SettingsApplyNextActionNone,
				}, nil
			},
		}
		deps := newDefaultProfileWorkspaceTestDeps(t, client)
		deps.readDaemonInfo = func(string) (compozydaemon.Info, error) {
			return compozydaemon.Info{PID: 42, Port: 2123, StartedAt: fixedTestNow}, nil
		}
		deps.processAlive = func(pid int) bool { return pid == 42 }
		deps.processMatchesStartTime = func(int, time.Time) bool { return true }
		workspaceRoot := t.TempDir()
		workspaceConfig := filepath.Join(workspaceRoot, compozyconfig.DirName, compozyconfig.ConfigName)
		if err := os.MkdirAll(filepath.Dir(workspaceConfig), 0o755); err != nil {
			t.Fatalf("MkdirAll(workspace config) error = %v", err)
		}
		if err := os.WriteFile(
			workspaceConfig,
			[]byte("[loops.defaults.delivery]\niteration_cap = 17\n"),
			0o644,
		); err != nil {
			t.Fatalf("WriteFile(workspace config) error = %v", err)
		}

		out, _, err := executeRootCommand(
			t,
			deps,
			"config",
			"set",
			"loops.defaults.delivery.iteration_cap",
			"9",
			"--scope",
			"user",
			"--workspace",
			workspaceRoot,
			"-o",
			"json",
		)
		if err != nil {
			t.Fatalf("config set overridden value error = %v", err)
		}
		var record configSetRecord
		if err := json.Unmarshal([]byte(out), &record); err != nil {
			t.Fatalf("json.Unmarshal(config set overridden value) error = %v", err)
		}
		if record.Status != configStatusOverridden || record.WinningLayer != "workspace" || record.Applied ||
			record.NextAction != "saved but not applied — workspace wins" {
			t.Fatalf("config set record = %#v, want persistent workspace override feedback", record)
		}
		if record.ApplyRecordID != "cfgapp-overridden" {
			t.Fatalf("config set apply record id = %q, want daemon reload metadata", record.ApplyRecordID)
		}
	})
}

func TestConfigSetRejectsRemovedMutationPaths(t *testing.T) {
	t.Parallel()

	t.Run("Should refuse an explicit retired memory setting without writing config [UT-005]", func(t *testing.T) {
		t.Parallel()
		deps := newDefaultProfileWorkspaceTestDeps(t, &stubClient{})
		homePaths, err := deps.resolveHome()
		if err != nil {
			t.Fatal(err)
		}
		_, _, err = executeRootCommand(t, deps, "config", "set", "memory.enabled", "true")
		if err == nil || err.Error() != `cli: config path "memory.enabled" is not supported by config set` {
			t.Fatalf("config set error = %v", err)
		}
		if _, err := os.Stat(homePaths.ConfigFile); !os.IsNotExist(err) {
			t.Fatalf("config set wrote a retired setting: stat error = %v", err)
		}
	})

	tests := []struct {
		name string
		path string
	}{
		{name: "Should reject retired marketplace MCP policy", path: "skills.allowed_marketplace_mcp"},
		{name: "Should reject legacy defaults environment", path: "defaults.environment"},
		{name: "Should reject legacy environment profile", path: "environments.dev.backend"},
		{name: "Should reject recall signal metrics", path: "memory.recall.signals.metrics_enabled"},
		{name: "Should reject retired task config", path: "task.orchestration.context_recent_events"},
		{name: "Should reject retired coordinator role", path: "roles.coordinator.enabled"},
		{name: "Should reject retired autonomy config", path: "autonomy.enabled"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			deps := newDefaultProfileWorkspaceTestDeps(t, &stubClient{})
			_, _, err := executeRootCommand(t, deps, "config", "set", tt.path, "local")
			if err == nil {
				t.Fatalf("config set %s error = nil, want unsupported path", tt.path)
			}
			if !strings.Contains(err.Error(), "is not supported by config set") {
				t.Fatalf("config set %s error = %v, want unsupported path", tt.path, err)
			}
		})
	}

	t.Run("Should allow config unset to remove retired task and coordinator keys [UT-029]", func(t *testing.T) {
		t.Parallel()

		deps := newDefaultProfileWorkspaceTestDeps(t, &stubClient{})
		homePaths, err := deps.resolveHome()
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(homePaths.ConfigFile), 0o755); err != nil {
			t.Fatal(err)
		}
		initial := "[task]\nenabled = true\n[roles.coordinator]\nenabled = true\n"
		if err := os.WriteFile(homePaths.ConfigFile, []byte(initial), 0o600); err != nil {
			t.Fatal(err)
		}
		for _, retiredPath := range []string{"task", "roles.coordinator"} {
			if _, _, err := executeRootCommand(t, deps, "config", "unset", retiredPath, "-o", "json"); err != nil {
				t.Fatalf("config unset %s error = %v", retiredPath, err)
			}
		}
		data, err := os.ReadFile(homePaths.ConfigFile)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), "[task]") || strings.Contains(string(data), "coordinator") {
			t.Fatalf("config file still contains retired tables:\n%s", string(data))
		}
	})
}

func TestConfigWarningOutput(t *testing.T) {
	t.Parallel()
	const want = "ignoring retired config keys: tasks.limit (remove with `compozy config unset <key>`)"
	warn := func(args ...string) (*configWarnings, string) {
		var stderr bytes.Buffer
		warnings := newConfigWarnings(args, &stderr)
		logger := slog.New(warnings)
		for range 2 {
			logger.Warn("retired.reference_ignored", "owner", "config.toml", "keys", []string{"tasks.limit"})
		}
		logger.Info("config: loaded")
		return warnings, stderr.String()
	}
	t.Run("Should show a person one line for each warning", func(t *testing.T) {
		t.Parallel()
		if _, got := warn("version"); got != "warning: "+want+"\n" {
			t.Fatalf("human warnings = %q", got)
		}
	})
	for _, args := range [][]string{{"version", "-o", "json"}, {"version", "-o", "toon"}, {"__complete", "ver"}} {
		t.Run("Should keep warnings out of the stderr of "+strings.Join(args, " "), func(t *testing.T) {
			t.Parallel()
			if _, got := warn(args...); got != "" {
				t.Fatalf("machine warnings = %q", got)
			}
		})
	}
	for _, tc := range []struct {
		args []string
		want int
	}{
		{[]string{"mcp", "serve"}, 1},
		{[]string{"tool", "mcp"}, 1},
		{[]string{"daemon", "start", "--foreground"}, 0},
	} {
		t.Run("Should route the saved key warning for "+strings.Join(tc.args, " "), func(t *testing.T) {
			t.Parallel()
			// The logger and the first use of the saved key belong to one process.
			const helper = "COMPOZY_TEST_CLI_WORKTREE_WARNING"
			if os.Getenv(helper) == "1" {
				WithConfigWarnings(t.Context(), tc.args, os.Stderr)
				home := mustTestHomePaths(t)
				writeFile(t, home.ConfigFile, "[worktrees]\nclone_child_checkouts = false\n")
				for range 2 {
					cfg, err := compozyconfig.LoadGlobalConfig(home)
					if err != nil || cfg.Worktrees.CloneCheckouts {
						t.Fatalf("load = %t, error = %v", cfg.Worktrees.CloneCheckouts, err)
					}
				}
				return
			}

			binary, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			cmd := exec.CommandContext(t.Context(), binary, "-test.run="+t.Name())
			cmd.Env = append(os.Environ(), helper+"=1")
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			stdout, err := cmd.Output()
			if err != nil {
				t.Fatalf("warning process: %v, stdout %q, stderr %q", err, stdout, stderr.String())
			}
			for _, field := range []string{"config.deprecated_key", "worktrees.clone_child_checkouts", "worktrees.clone_checkouts"} {
				if bytes.Contains(stdout, []byte(field)) || strings.Count(stderr.String(), field) != tc.want {
					t.Fatalf(
						"want %q only on stderr %d times, stdout %q, stderr %q",
						field,
						tc.want,
						stdout,
						stderr.String(),
					)
				}
			}
		})
	}
	t.Run("Should give a script the warnings in the result of config validate", func(t *testing.T) {
		t.Parallel()
		args := []string{"config", "validate", "-o", "json"}
		warnings, _ := warn(args...)
		ctx := context.WithValue(t.Context(), configWarningsContextKey{}, warnings)
		deps := newDefaultProfileWorkspaceTestDeps(t, &stubClient{})
		var stdout, stderr bytes.Buffer
		code := executeContextWithDeps(ctx, deps, args, &stdout, &stderr)
		var record configValidateRecord
		if err := json.Unmarshal(stdout.Bytes(), &record); err != nil {
			t.Fatalf("config validate = exit %d, stdout %q, stderr %q: %v", code, stdout.String(), stderr.String(), err)
		}
		if code != 0 || !slices.Equal(record.Warnings, []string{want}) {
			t.Fatalf("config validate = exit %d, warnings %q", code, record.Warnings)
		}
	})
}

func TestConfigValidateRepairEnvRepairsWorkspaceDotEnvWithoutLeakingValues(t *testing.T) {
	t.Parallel()

	deps := newDefaultProfileWorkspaceTestDeps(t, &stubClient{})
	workspaceRoot := t.TempDir()
	dotenvPath := filepath.Join(workspaceRoot, ".env")
	before := "COMPOZY_TASK09_API_KEY=very-secret\u200b-token OTHER=value\n"
	if err := os.WriteFile(dotenvPath, []byte(before), 0o600); err != nil {
		t.Fatalf("os.WriteFile(.env) error = %v", err)
	}

	stdout, _, err := executeRootCommand(
		t,
		deps,
		"config",
		"validate",
		"--workspace",
		workspaceRoot,
		"--repair-env",
		"-o",
		"json",
	)
	if err != nil {
		t.Fatalf("config validate --repair-env error = %v", err)
	}
	if strings.Contains(stdout, "very-secret") {
		t.Fatalf("config validate --repair-env leaked .env value:\n%s", stdout)
	}

	var record configValidateRecord
	if err := json.Unmarshal([]byte(stdout), &record); err != nil {
		t.Fatalf("json.Unmarshal(config validate --repair-env) error = %v", err)
	}
	if record.DotEnv == nil {
		t.Fatal("config validate --repair-env DotEnv = nil, want repair report")
	}
	if record.DotEnv.Status != compozyconfig.DotEnvStatusRepaired || !record.DotEnv.Repaired {
		t.Fatalf("DotEnv report = %#v, want repaired", record.DotEnv)
	}
	if len(record.DotEnv.Diagnostics) != 2 {
		t.Fatalf("DotEnv diagnostics = %#v, want multi-key and sanitizer diagnostics", record.DotEnv.Diagnostics)
	}

	after, readErr := os.ReadFile(dotenvPath)
	if readErr != nil {
		t.Fatalf("os.ReadFile(.env after repair) error = %v", readErr)
	}
	for _, want := range []string{
		"COMPOZY_TASK09_API_KEY=very-secret-token",
		"OTHER=value",
	} {
		if !strings.Contains(string(after), want) {
			t.Fatalf("repaired .env missing %q:\n%s", want, string(after))
		}
	}
}

func TestConfigValidateUsesWorkspaceDotEnvForHomeResolution(t *testing.T) {
	workspaceRoot := t.TempDir()
	nested := filepath.Join(workspaceRoot, "nested")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatalf("MkdirAll(nested) error = %v", err)
	}
	dotEnvHome := filepath.Join(t.TempDir(), "dotenv-home")
	processHome := filepath.Join(t.TempDir(), "process-home")
	dotenvPath := filepath.Join(workspaceRoot, ".env")
	if err := os.WriteFile(dotenvPath, []byte("COMPOZY_HOME="+dotEnvHome+"\n"), 0o600); err != nil {
		t.Fatalf("os.WriteFile(.env) error = %v", err)
	}

	deps := newDefaultProfileWorkspaceTestDeps(t, &stubClient{
		getWorkspaceFn: func(context.Context, string) (WorkspaceDetailRecord, error) {
			return WorkspaceDetailRecord{
				Workspace: WorkspaceRecord{ID: "ws-root", RootDir: workspaceRoot},
			}, nil
		},
	})
	deps.getwd = func() (string, error) {
		return nested, nil
	}
	deps.resolveHomeForWorkspace = compozyconfig.ResolveHomePathsForWorkspace

	restoreEnvAfterTest(t, "COMPOZY_HOME")
	if err := os.Unsetenv("COMPOZY_HOME"); err != nil {
		t.Fatalf("os.Unsetenv(COMPOZY_HOME) error = %v", err)
	}
	daemonHome, err := deps.resolveHome()
	if err != nil {
		t.Fatalf("resolveHome() error = %v", err)
	}
	stdout, stderr, err := executeRootCommand(t, deps, "config", "validate", "--repair-env", "-o", "json")
	if err != nil {
		t.Fatalf("config validate --repair-env from nested cwd error = %v", err)
	}
	for _, want := range []string{dotenvPath, dotEnvHome, daemonHome.HomeDir} {
		if strings.Count(stderr, "warning:") != 1 || !strings.Contains(stderr, want) {
			t.Fatalf("stderr = %q, want one warning that names %q", stderr, want)
		}
	}
	var cwdRecord configValidateRecord
	if err := json.Unmarshal([]byte(stdout), &cwdRecord); err != nil {
		t.Fatalf("json.Unmarshal(config validate cwd) error = %v", err)
	}
	if cwdRecord.ConfigFile != filepath.Join(dotEnvHome, compozyconfig.ConfigName) {
		t.Fatalf("ConfigFile = %q, want dotenv home", cwdRecord.ConfigFile)
	}
	if cwdRecord.WorkspaceRoot != workspaceRoot {
		t.Fatalf("WorkspaceRoot = %q, want %q", cwdRecord.WorkspaceRoot, workspaceRoot)
	}

	stdout, _, err = executeRootCommand(t, deps, "config", "validate", "--workspace", workspaceRoot, "-o", "json")
	if err != nil {
		t.Fatalf("config validate --workspace error = %v", err)
	}
	var workspaceRecord configValidateRecord
	if err := json.Unmarshal([]byte(stdout), &workspaceRecord); err != nil {
		t.Fatalf("json.Unmarshal(config validate workspace) error = %v", err)
	}
	if workspaceRecord.ConfigFile != filepath.Join(dotEnvHome, compozyconfig.ConfigName) {
		t.Fatalf("workspace ConfigFile = %q, want dotenv home", workspaceRecord.ConfigFile)
	}

	if err := os.Setenv("COMPOZY_HOME", processHome); err != nil {
		t.Fatalf("os.Setenv(COMPOZY_HOME) error = %v", err)
	}
	deps.resolveHome = compozyconfig.ResolveHomePaths
	stdout, stderr, err = executeRootCommand(t, deps, "config", "validate", "--workspace", workspaceRoot, "-o", "json")
	if err != nil {
		t.Fatalf("config validate process COMPOZY_HOME error = %v", err)
	}
	if strings.Contains(stderr, "COMPOZY_HOME") {
		t.Fatalf("stderr = %q, want no warning when the process sets COMPOZY_HOME", stderr)
	}
	var processRecord configValidateRecord
	if err := json.Unmarshal([]byte(stdout), &processRecord); err != nil {
		t.Fatalf("json.Unmarshal(config validate process) error = %v", err)
	}
	if processRecord.ConfigFile != filepath.Join(processHome, compozyconfig.ConfigName) {
		t.Fatalf("process ConfigFile = %q, want process COMPOZY_HOME", processRecord.ConfigFile)
	}
}

func restoreEnvAfterTest(t *testing.T, key string) {
	t.Helper()

	value, existed := os.LookupEnv(key)
	t.Cleanup(func() {
		if existed {
			if err := os.Setenv(key, value); err != nil {
				t.Errorf("restore %s error = %v", key, err)
			}
			return
		}
		if err := os.Unsetenv(key); err != nil {
			t.Errorf("unset %s error = %v", key, err)
		}
	})
}

// newStoppedDaemonTestDeps loads the real configuration of its home. No daemon listens on the socket.
func newStoppedDaemonTestDeps(t *testing.T) (commandDeps, compozyconfig.HomePaths) {
	t.Helper()
	deps := newTestDeps(t, &daemonClient{
		target: LocalClientTarget("/tmp/compozy-stopped-fixture.sock"),
		httpClient: &http.Client{Transport: roundTripperFunc(func(*http.Request) (*http.Response, error) {
			return nil, syscall.ECONNREFUSED
		})},
	})
	homePaths, err := deps.resolveHome()
	if err != nil {
		t.Fatalf("resolveHome() error = %v", err)
	}
	deps.loadConfig = func() (compozyconfig.Config, error) { return compozyconfig.LoadForHome(homePaths) }
	workingDir := t.TempDir()
	deps.getwd = func() (string, error) { return workingDir, nil }
	return deps, homePaths
}

// Invariant: the config commands work on files, so they work while no daemon runs.
func TestConfigCommandsWithoutDaemon(t *testing.T) {
	t.Parallel()

	t.Run("Should show the workspace path when the profile database is unreadable", func(t *testing.T) {
		t.Parallel()
		deps, home := newStoppedDaemonTestDeps(t)
		writeFile(t, home.DatabaseFile, "invalid SQLite database")
		workspace := t.TempDir()

		stdout, _, err := executeRootCommand(
			t, deps, "config", "path", "--scope", "workspace", "--workspace", workspace, "-o", "json",
		)
		if err != nil {
			t.Fatalf("config path error = %v", err)
		}
		var record configPathRecord
		if err := json.Unmarshal([]byte(stdout), &record); err != nil {
			t.Fatalf("decode config path: %v", err)
		}
		want := filepath.Join(workspace, compozyconfig.DirName, compozyconfig.ConfigName)
		if record.Scope != "workspace" || record.WorkspaceConfig != want || record.SelectedConfigTarget != want {
			t.Fatalf("config path = %#v, want workspace target %q", record, want)
		}
	})

	t.Run("Should validate the user file and name the reduced scope once", func(t *testing.T) {
		t.Parallel()
		deps, homePaths := newStoppedDaemonTestDeps(t)
		writeFile(t, homePaths.ConfigFile, "[defaults]\nprovider = \"codex\"\n")

		stdout, stderr, err := executeRootCommand(t, deps, "config", "validate", "-o", "json")
		if err != nil {
			t.Fatalf("config validate error = %v", err)
		}
		var record configValidateRecord
		if err := json.Unmarshal([]byte(stdout), &record); err != nil {
			t.Fatalf("decode config validate: %v", err)
		}
		if record.Status != "valid" || record.ConfigFile != homePaths.ConfigFile || record.WorkspaceRoot != "" {
			t.Fatalf("config validate = %#v, want the valid user file", record)
		}
		if strings.Count(stderr, "no daemon answers") != 1 {
			t.Fatalf("stderr = %q, want one note about the reduced scope", stderr)
		}
	})

	t.Run("Should validate the config of the current folder", func(t *testing.T) {
		t.Parallel()
		deps, _ := newStoppedDaemonTestDeps(t)
		workspace, err := deps.getwd()
		if err != nil {
			t.Fatal(err)
		}
		overlay := filepath.Join(workspace, compozyconfig.DirName, compozyconfig.ConfigName)
		if err := os.MkdirAll(filepath.Dir(overlay), 0o700); err != nil {
			t.Fatal(err)
		}
		writeFile(t, overlay, "[defaults\n")

		stdout, _, commandErr := executeRootCommand(t, deps, "config", "validate", "-o", "json")
		if commandErr == nil {
			t.Fatal("config validate error = nil, want the invalid folder config")
		}
		var record configValidateRecord
		if err := json.Unmarshal([]byte(stdout), &record); err != nil {
			t.Fatalf("decode config validate: %v; command error = %v", err, commandErr)
		}
		if record.WorkspaceRoot != workspace || len(record.Errors) != 1 || record.Errors[0].File != overlay {
			t.Fatalf("config validate = %#v, want the error of %q", record, overlay)
		}
	})

	t.Run("Should correct a value that stops the configuration from loading", func(t *testing.T) {
		t.Parallel()
		deps, homePaths := newStoppedDaemonTestDeps(t)
		writeFile(t, homePaths.ConfigFile, "[client]\nrequest_timeout = \"1s\"\n")

		if _, _, err := executeRootCommand(t, deps, "config", "set", "client.request_timeout", "1m"); err != nil {
			t.Fatalf("config set error = %v", err)
		}
		cfg, err := compozyconfig.LoadForHome(homePaths)
		if err != nil || cfg.Client.RequestTimeout != time.Minute {
			t.Fatalf("request timeout after repair = %v, %v; want 1m", cfg.Client.RequestTimeout, err)
		}
	})

	t.Run("Should refuse a profile that only the daemon can confirm", func(t *testing.T) {
		t.Parallel()
		deps, _ := newStoppedDaemonTestDeps(t)
		_, _, err := executeRootCommand(t, deps, "config", "show", "--profile", "work", "-o", "json")
		if failure, ok := errors.AsType[*profileCommandError](err); !ok ||
			failure.payload.Error.Code != "profile_unavailable" {
			t.Fatalf("config show error = %v, want profile_unavailable", err)
		}
	})
}

func TestConfigValidateReportsInvalidConfigAsJSON(t *testing.T) {
	t.Run("Should emit an invalid JSON record for TOML parse errors", func(t *testing.T) {
		t.Parallel()

		// The broken file also stops the daemon, so the command gets no workspace and no profile from it.
		deps, homePaths := newStoppedDaemonTestDeps(t)
		writeFile(t, homePaths.ConfigFile, "[[mcp_servers\nname = \"oops\"\n")
		stdout, _, commandErr := executeRootCommand(t, deps, "config", "validate", "-o", "json")
		if commandErr == nil {
			t.Fatal("config validate error = nil, want invalid config failure")
		}

		var record configValidateRecord
		if decodeErr := json.Unmarshal([]byte(stdout), &record); decodeErr != nil {
			t.Fatalf(
				"json.Unmarshal(config validate invalid) error = %v; command error=%v; stdout=%s",
				decodeErr,
				commandErr,
				stdout,
			)
		}
		if record.Status != "invalid" {
			t.Fatalf("Status = %q, want invalid", record.Status)
		}
		if len(record.Errors) != 1 {
			t.Fatalf("Errors = %#v, want one config parse error", record.Errors)
		}
		got := record.Errors[0]
		if got.Code != "config.parse" {
			t.Fatalf("Errors[0].Code = %q, want config.parse", got.Code)
		}
		if got.File != homePaths.ConfigFile {
			t.Fatalf("Errors[0].File = %q, want %q", got.File, homePaths.ConfigFile)
		}
		if got.Line == 0 || strings.TrimSpace(got.Message) == "" {
			t.Fatalf("Errors[0] = %#v, want line and message", got)
		}
	})

	t.Run("Should include config path for validation errors", func(t *testing.T) {
		t.Parallel()

		homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		if err := os.MkdirAll(filepath.Dir(homePaths.ConfigFile), 0o755); err != nil {
			t.Fatalf("os.MkdirAll(config dir) error = %v", err)
		}
		config := []byte("[defaults]\nagent = \"\"\nprovider = \"codex\"\n")
		if err := os.WriteFile(homePaths.ConfigFile, config, 0o600); err != nil {
			t.Fatalf("os.WriteFile(config) error = %v", err)
		}

		deps := newDefaultProfileWorkspaceTestDeps(t, &stubClient{})
		deps.resolveHome = func() (compozyconfig.HomePaths, error) {
			return homePaths, nil
		}
		deps.resolveHomeForWorkspace = func(string) (compozyconfig.HomePaths, error) {
			return homePaths, nil
		}
		stdout, _, commandErr := executeRootCommand(t, deps, "config", "validate", "-o", "json")
		if commandErr == nil {
			t.Fatal("config validate error = nil, want validation failure")
		}

		var record configValidateRecord
		if decodeErr := json.Unmarshal([]byte(stdout), &record); decodeErr != nil {
			t.Fatalf(
				"json.Unmarshal(config validate validation) error = %v; command error=%v; stdout=%s",
				decodeErr,
				commandErr,
				stdout,
			)
		}
		if record.Status != "invalid" {
			t.Fatalf("Status = %q, want invalid", record.Status)
		}
		if len(record.Errors) != 1 {
			t.Fatalf("Errors = %#v, want one validation error", record.Errors)
		}
		got := record.Errors[0]
		if got.Code != "config.validation" {
			t.Fatalf("Errors[0].Code = %q, want config.validation", got.Code)
		}
		if got.Path != "defaults.agent" {
			t.Fatalf("Errors[0].Path = %q, want defaults.agent", got.Path)
		}
		if got.Message != "defaults.agent is required" {
			t.Fatalf("Errors[0].Message = %q, want defaults.agent is required", got.Message)
		}
	})
}

func TestConfigCommandsUseWorkspaceScopeAndValidateBeforeWriting(t *testing.T) {
	t.Parallel()

	deps := newDefaultProfileWorkspaceTestDeps(t, &stubClient{})
	homePaths, err := deps.resolveHome()
	if err != nil {
		t.Fatalf("resolveHome() error = %v", err)
	}
	workspaceRoot := t.TempDir()
	deps.getwd = func() (string, error) {
		return workspaceRoot, nil
	}

	if _, _, err := executeRootCommand(
		t,
		deps,
		"config",
		"set",
		"loops.defaults.delivery.iteration_cap",
		"12",
		"--scope",
		"workspace",
		"-o",
		"json",
	); err != nil {
		t.Fatalf("workspace config set error = %v", err)
	}
	if _, _, err := executeRootCommand(
		t,
		deps,
		"config",
		"set",
		"terminal.recording",
		"true",
		"--scope",
		"workspace",
		"-o",
		"json",
	); err != nil {
		t.Fatalf("workspace terminal config set error = %v", err)
	}

	workspaceConfig := filepath.Join(workspaceRoot, compozyconfig.DirName, compozyconfig.ConfigName)
	contents, err := os.ReadFile(workspaceConfig)
	if err != nil {
		t.Fatalf("ReadFile(workspace config) error = %v", err)
	}
	if !strings.Contains(string(contents), "iteration_cap = 12") {
		t.Fatalf("workspace config = %s, want loops iteration_cap 12", string(contents))
	}
	loaded, err := compozyconfig.LoadForHome(homePaths, compozyconfig.WithWorkspaceRoot(workspaceRoot))
	if err != nil {
		t.Fatalf("LoadForHome() error = %v", err)
	}
	if got, want := loaded.Loops.Defaults.Delivery.IterationCap, 12; got != want {
		t.Fatalf("Loops.Defaults.Delivery.IterationCap = %d, want %d", got, want)
	}
	wantRevisions := compozyconfig.DefaultLoopsConfig().Defaults.Delivery.Gates.MaxRevisions
	if got := loaded.Loops.Defaults.Delivery.Gates.MaxRevisions; got != wantRevisions {
		t.Fatalf("Loops.Defaults.Delivery.Gates.MaxRevisions = %d, want default %d", got, wantRevisions)
	}
	if !loaded.Terminal.Recording {
		t.Fatal("Terminal.Recording = false, want workspace config set value")
	}

	before := string(contents)
	_, _, err = executeRootCommand(
		t,
		deps,
		"config",
		"set",
		"http.port",
		"70000",
		"--scope",
		"workspace",
	)
	if err == nil {
		t.Fatal("config set invalid http.port error = nil, want validation failure")
	}
	after, readErr := os.ReadFile(workspaceConfig)
	if readErr != nil {
		t.Fatalf("ReadFile(workspace config after invalid set) error = %v", readErr)
	}
	if string(after) != before {
		t.Fatalf("workspace config changed after invalid set\nbefore:\n%s\nafter:\n%s", before, string(after))
	}
}

func TestConfigProfileLayerWriteTargetsIT043E2E006(t *testing.T) {
	t.Parallel()
	t.Run("Should write and resolve user, profile, and workspace layers", func(t *testing.T) {
		t.Parallel()

		workspaceRoot := t.TempDir()
		client := &profileAwareStubClient{
			stubClient: withWorkspaceResolution(&stubClient{}),
			profileClientStub: &profileClientStub{profiles: []contract.Profile{
				{Name: "default", State: "active"},
				{Name: "marketing", State: "active"},
			}},
		}
		deps := newTestDeps(t, client)
		deps.getwd = func() (string, error) { return workspaceRoot, nil }
		homePaths, err := deps.resolveHome()
		if err != nil {
			t.Fatalf("resolveHome() error = %v", err)
		}

		set := func(profile string, extra []string, path string, value string) configSetRecord {
			t.Helper()
			args := []string{"--profile", profile, "config", "set", path, value, "--workspace", workspaceRoot}
			args = append(args, extra...)
			args = append(args, "-o", "json")
			stdout, _, err := executeRootCommand(t, deps, args...)
			if err != nil {
				t.Fatalf("config set profile=%s path=%s error = %v", profile, path, err)
			}
			var record configSetRecord
			if err := json.Unmarshal([]byte(stdout), &record); err != nil {
				t.Fatalf("decode config set profile=%s path=%s: %v", profile, path, err)
			}
			return record
		}

		user := set("default", nil, "defaults.provider", "claude")
		if user.Scope != "user" || user.Target != homePaths.ConfigFile {
			t.Fatalf("default profile write = %#v, want user config", user)
		}
		profile := set("marketing", nil, "defaults.provider", "codex")
		profilePath := filepath.Join(homePaths.ProfilesDir, "marketing", compozyconfig.ConfigName)
		if profile.Scope != "profile" || profile.Target != profilePath {
			t.Fatalf("marketing write = %#v, want profile config", profile)
		}
		stdout, _, err := executeRootCommand(
			t, deps,
			"--profile", "marketing", "config", "get", "defaults.provider", "--scope", "profile", "-o", "json",
		)
		if err != nil {
			t.Fatalf("config get marketing profile value error = %v", err)
		}
		var profileValue configValueRecord
		if err := json.Unmarshal([]byte(stdout), &profileValue); err != nil {
			t.Fatalf("decode config get marketing profile value: %v", err)
		}
		if profileValue.Value != "codex" {
			t.Fatalf("marketing defaults.provider = %#v, want codex", profileValue.Value)
		}
		override := set("marketing", []string{"--scope", "user"}, "defaults.agent", "user-agent")
		if override.Scope != "user" || override.Target != homePaths.ConfigFile {
			t.Fatalf("explicit user write = %#v, want user config", override)
		}
		workspace := set(
			"marketing",
			[]string{"--scope", "workspace"},
			"defaults.provider",
			"gemini",
		)
		workspacePath := filepath.Join(workspaceRoot, compozyconfig.DirName, compozyconfig.ConfigName)
		if workspace.Scope != "workspace" || workspace.Target != workspacePath {
			t.Fatalf("explicit workspace write = %#v, want workspace config", workspace)
		}
		userBelowWorkspace := set("marketing", []string{"--scope", "user"}, "defaults.provider", "codex")
		if userBelowWorkspace.Status != configStatusOverridden || userBelowWorkspace.WinningLayer != "workspace" ||
			userBelowWorkspace.Applied {
			t.Fatalf("explicit user write below workspace = %#v, want workspace winner", userBelowWorkspace)
		}

		lower := set("marketing", nil, "defaults.provider", "openrouter")
		if lower.Status != configStatusOverridden || lower.WinningLayer != "workspace" || lower.Applied {
			t.Fatalf("profile write below workspace = %#v, want workspace winner", lower)
		}
		stdout, _, err = executeRootCommand(
			t,
			deps,
			"--profile",
			"marketing",
			"config",
			"get",
			"defaults.provider",
			"--scope",
			"workspace",
			"--workspace",
			workspaceRoot,
			"-o",
			"json",
		)
		if err != nil {
			t.Fatalf("config get effective profile value error = %v", err)
		}
		var effective configValueRecord
		if err := json.Unmarshal([]byte(stdout), &effective); err != nil {
			t.Fatalf("decode config get effective profile value: %v", err)
		}
		if effective.Value != "gemini" {
			t.Fatalf("effective defaults.provider = %#v, want gemini", effective.Value)
		}

		pathOut, _, err := executeRootCommand(
			t, deps,
			"--profile", "marketing", "config", "path", "--workspace", workspaceRoot, "-o", "json",
		)
		if err != nil {
			t.Fatalf("config path under marketing error = %v", err)
		}
		var paths configPathRecord
		if err := json.Unmarshal([]byte(pathOut), &paths); err != nil {
			t.Fatalf("decode config path under marketing: %v", err)
		}
		if paths.Scope != "profile" || paths.SelectedConfigTarget != profilePath {
			t.Fatalf("marketing config path = %#v, want profile target", paths)
		}
		_, _, err = executeRootCommand(
			t, deps,
			"--profile", "marketing", "config", "set", "http.port", "2124",
			"--workspace", workspaceRoot, "-o", "json",
		)
		validation, validationOK := errors.AsType[compozyconfig.ValidationError](err)
		if err == nil || !validationOK || validation.Code != "profile_config_key_denied" ||
			!strings.Contains(err.Error(), "--scope user") {
			t.Fatalf("profile denylist error = %v, want stable code and --scope user guidance", err)
		}

		if err := os.WriteFile(profilePath, []byte("[defaults\n"), 0o600); err != nil {
			t.Fatalf("write invalid marketing profile config: %v", err)
		}
		if _, _, err := executeRootCommand(t, deps, "config", "validate", "-o", "json"); err != nil {
			t.Fatalf("default config validate loaded marketing profile: %v", err)
		}
		for _, command := range []string{"validate", "check"} {
			_, _, err := executeRootCommand(
				t, deps, "--profile", "marketing", "config", command, "-o", "json",
			)
			_, validationFailureOK := errors.AsType[configValidationFailedError](err)
			if err == nil || !validationFailureOK {
				t.Fatalf("marketing config %s error = %v, want profile validation failure", command, err)
			}
		}
	})

	t.Run("Should write an explicit user layer while the daemon is unavailable", func(t *testing.T) {
		t.Parallel()

		workspaceRoot := t.TempDir()
		deps := newTestDeps(t, nil)
		deps.getwd = func() (string, error) { return workspaceRoot, nil }
		deps.newClient = func(ClientTarget) (DaemonClient, error) {
			return nil, errors.New("daemon unavailable")
		}
		homePaths, err := deps.resolveHome()
		if err != nil {
			t.Fatalf("resolveHome() error = %v", err)
		}

		stdout, _, err := executeRootCommand(
			t,
			deps,
			"config", "set", "defaults.provider", "codex", "--scope", "user", "-o", "json",
		)
		if err != nil {
			t.Fatalf("offline explicit user config set error = %v", err)
		}
		var record configSetRecord
		if err := json.Unmarshal([]byte(stdout), &record); err != nil {
			t.Fatalf("decode offline explicit user config set: %v", err)
		}
		if record.Scope != "user" || record.Target != homePaths.ConfigFile {
			t.Fatalf("offline explicit user config set = %#v, want user target", record)
		}
	})
}

func TestConfigSetSupportsWorktreeLifecyclePaths(t *testing.T) {
	t.Parallel()

	t.Run("Should persist typed worktree lifecycle values", func(t *testing.T) {
		t.Parallel()
		deps := newDefaultProfileWorkspaceTestDeps(t, &stubClient{})
		homePaths, err := deps.resolveHome()
		if err != nil {
			t.Fatalf("resolveHome() error = %v", err)
		}
		workspaceRoot := t.TempDir()
		deps.getwd = func() (string, error) { return workspaceRoot, nil }

		for _, mutation := range []struct {
			path  string
			value string
		}{
			{path: "worktrees.root", value: filepath.Join(t.TempDir(), "checkouts")},
			{path: "worktrees.run_branch_namespace", value: "qa/run/"},
			{path: "worktrees.copy_list", value: `[".env", ".secrets/*"]`},
			{path: "worktrees.setup_command", value: "bun install"},
			{path: "worktrees.setup_timeout", value: "45s"},
			{path: "worktrees.clone_child_checkouts", value: "false"},
			{path: "worktrees.teardown_command", value: "cleanup"},
			{path: "worktrees.teardown_timeout", value: "3s"},
			{path: "worktrees.discovery_cache_ttl", value: "5s"},
		} {
			if _, _, err := executeRootCommand(
				t,
				deps,
				"config",
				"set",
				mutation.path,
				mutation.value,
				"--scope",
				"workspace",
				"-o",
				"json",
			); err != nil {
				t.Fatalf("config set %s error = %v", mutation.path, err)
			}
		}

		loaded, err := compozyconfig.LoadForHome(homePaths, compozyconfig.WithWorkspaceRoot(workspaceRoot))
		if err != nil {
			t.Fatalf("LoadForHome() error = %v", err)
		}
		if loaded.Worktrees.CloneCheckouts || loaded.Worktrees.SetupCommand != "bun install" ||
			loaded.Worktrees.SetupTimeout != 45*time.Second ||
			loaded.Worktrees.TeardownCommand != "cleanup" ||
			loaded.Worktrees.TeardownTimeout != 3*time.Second ||
			loaded.Worktrees.DiscoveryCacheTTL != 5*time.Second ||
			len(loaded.Worktrees.CopyList) != 2 {
			t.Fatalf("Worktrees config = %#v, want typed lifecycle values", loaded.Worktrees)
		}
	})
}

func TestWorktreeCloneConfigCommands(t *testing.T) {
	t.Parallel()
	const oldPath = "worktrees.clone_child_checkouts"
	const newPath = "worktrees.clone_checkouts"
	run := func(t *testing.T, deps commandDeps, verb, path string, extra ...string) map[string]any {
		t.Helper()
		args := []string{"config", verb, path}
		if verb == "set" {
			args = append(args, "false")
		}
		args = append(args, "--scope", "user", "-o", "json")
		out, stderr, err := executeRootCommand(t, deps, append(args, extra...)...)
		if err != nil {
			t.Fatalf("%v: %v, stderr = %q", args, err, stderr)
		}
		var record map[string]any
		if err := json.Unmarshal([]byte(out), &record); err != nil || record["path"] != path {
			t.Fatalf("%v: stdout = %q, error = %v", args, out, err)
		}
		if path == oldPath {
			if !strings.Contains(stderr, newPath) || !strings.Contains(stderr, "v0.10.0") ||
				strings.Contains(out, "v0.10.0") || strings.Contains(out, newPath) {
				t.Fatalf("%v: stdout = %q, stderr = %q", args, out, stderr)
			}
		} else if strings.Contains(stderr, "v0.10.0") {
			t.Fatalf("%v: unexpected warning = %q", args, stderr)
		}
		return record
	}
	for _, path := range []string{oldPath, newPath} {
		for _, tc := range []struct {
			name string
			keys string
		}{
			{"the old key", "clone_child_checkouts = true\n"},
			{"the new key", "clone_checkouts = true\n"},
			{"both keys", "clone_child_checkouts = false\nclone_checkouts = true\n"},
			{"neither key", ""},
		} {
			t.Run("Should edit "+path+" with "+tc.name, func(t *testing.T) {
				t.Parallel()
				deps := newDefaultProfileWorkspaceTestDeps(t, &stubClient{})
				home, err := deps.resolveHome()
				if err != nil {
					t.Fatal(err)
				}
				const sibling = "setup_command = \"build\""
				initial := "[worktrees]\n" + sibling + "\n" + tc.keys
				assertFile := func(set bool) {
					t.Helper()
					content, err := os.ReadFile(home.ConfigFile)
					if err != nil {
						t.Fatal(err)
					}
					text := string(content)
					if strings.Contains(text, "clone_child_checkouts") || !strings.Contains(text, sibling) ||
						strings.Contains(text, "clone_checkouts") != set {
						t.Fatalf("set = %t, saved file = %s", set, text)
					}
				}
				unset := func(wantDeleted bool) {
					t.Helper()
					got := run(t, deps, "unset", path)
					if got["deleted"] != wantDeleted || got["lifecycle"] != "live" {
						t.Fatalf("unset = %v, want deleted = %t", got, wantDeleted)
					}
					assertFile(false)
					if got := run(t, deps, "get", path); got["value"] != true {
						t.Fatalf("default = %v", got)
					}
				}
				writeFile(t, home.ConfigFile, initial)
				unset(tc.keys != "")
				writeFile(t, home.ConfigFile, initial)
				if got := run(t, deps, "set", path); got["value"] != false || got["lifecycle"] != "live" {
					t.Fatalf("set = %v", got)
				}
				assertFile(true)
				for _, read := range []string{oldPath, newPath} {
					if got := run(t, deps, "get", read); got["value"] != false || len(got) != 3 {
						t.Fatalf("get = %v", got)
					}
				}
				unset(true)
			})
		}
		t.Run("Should report a workspace override of "+path+" through the other name", func(t *testing.T) {
			t.Parallel()
			deps := newDefaultProfileWorkspaceTestDeps(t, &stubClient{})
			root := t.TempDir()
			key := "clone_child_checkouts"
			if path == oldPath {
				key = "clone_checkouts"
			}
			writeFile(
				t,
				filepath.Join(root, compozyconfig.DirName, compozyconfig.ConfigName),
				"[worktrees]\n"+key+" = true\n",
			)
			got := run(t, deps, "set", path, "--workspace", root)
			if got["status"] != configStatusOverridden || got["winning_layer"] != "workspace" ||
				got["applied"] != false {
				t.Fatalf("override = %v", got)
			}
		})
	}
	t.Run("Should show the effective worktree clone setting under both names", func(t *testing.T) {
		t.Parallel()
		deps := newDefaultProfileWorkspaceTestDeps(t, &stubClient{})
		home, err := deps.resolveHome()
		if err != nil {
			t.Fatal(err)
		}
		writeFile(t, home.ConfigFile, "[worktrees]\nclone_child_checkouts = true\nclone_checkouts = false\n")
		out, _, err := executeRootCommand(t, deps, "config", "show", "-o", "json")
		if err != nil {
			t.Fatal(err)
		}
		var record configShowRecord
		if err := json.Unmarshal([]byte(out), &record); err != nil {
			t.Fatal(err)
		}
		values, ok := record.Config["worktrees"].(map[string]any)
		if !ok || values["clone_checkouts"] != false || values["clone_child_checkouts"] != false {
			t.Fatalf("worktrees = %v", values)
		}
	})
}

func TestConfigCommandsResolveContextBeforeSelectingOverlays(t *testing.T) {
	t.Parallel()

	t.Run("Should read the cwd workspace overlay from a nested directory", func(t *testing.T) {
		t.Parallel()

		workspaceRoot := t.TempDir()
		nested := filepath.Join(workspaceRoot, "nested")
		if err := os.MkdirAll(nested, 0o755); err != nil {
			t.Fatalf("MkdirAll(nested) error = %v", err)
		}
		deps := newDefaultProfileWorkspaceTestDeps(t, &stubClient{
			getWorkspaceFn: func(context.Context, string) (WorkspaceDetailRecord, error) {
				return WorkspaceDetailRecord{
					Workspace: WorkspaceRecord{ID: "ws-root", RootDir: workspaceRoot},
				}, nil
			},
		})
		deps.getwd = func() (string, error) { return nested, nil }

		if _, _, err := executeRootCommand(
			t,
			deps,
			"config",
			"set",
			"loops.defaults.delivery.iteration_cap",
			"12",
			"--scope",
			"workspace",
		); err != nil {
			t.Fatalf("config set workspace overlay error = %v", err)
		}
		stdout, _, err := executeRootCommand(
			t,
			deps,
			"config",
			"get",
			"loops.defaults.delivery.iteration_cap",
			"-o",
			"json",
		)
		if err != nil {
			t.Fatalf("config get from nested cwd error = %v", err)
		}
		var record configValueRecord
		if err := json.Unmarshal([]byte(stdout), &record); err != nil {
			t.Fatalf("json.Unmarshal(config get) error = %v", err)
		}
		if got := int(record.Value.(float64)); got != 12 {
			t.Fatalf("config get value = %#v, want 12", record.Value)
		}
	})

	t.Run("Should honor an explicit workspace when selecting the global home", func(t *testing.T) {
		t.Parallel()

		workspaceRoot := t.TempDir()
		cwd := t.TempDir()
		workspaceHome, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom(workspace) error = %v", err)
		}
		cwdHome, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom(cwd) error = %v", err)
		}
		deps := newDefaultProfileWorkspaceTestDeps(t, &stubClient{
			getWorkspaceFn: func(context.Context, string) (WorkspaceDetailRecord, error) {
				return WorkspaceDetailRecord{
					Workspace: WorkspaceRecord{ID: "ws-explicit", RootDir: workspaceRoot},
				}, nil
			},
		})
		deps.getwd = func() (string, error) { return cwd, nil }
		deps.resolveHomeForWorkspace = func(path string) (compozyconfig.HomePaths, error) {
			if path == workspaceRoot {
				return workspaceHome, nil
			}
			return cwdHome, nil
		}

		if _, _, err := executeRootCommand(
			t,
			deps,
			"config",
			"set",
			"defaults.provider",
			"claude",
			"--workspace",
			workspaceRoot,
		); err != nil {
			t.Fatalf("config set global with explicit workspace error = %v", err)
		}
		if _, err := os.Stat(workspaceHome.ConfigFile); err != nil {
			t.Fatalf("Stat(workspace global config) error = %v", err)
		}
		if _, err := os.Stat(cwdHome.ConfigFile); !os.IsNotExist(err) {
			t.Fatalf("Stat(cwd global config) error = %v, want not exist", err)
		}
	})

	t.Run("Should not load the operator global file as an isolated runtime workspace overlay", func(t *testing.T) {
		t.Parallel()

		operatorHome := t.TempDir()
		operatorConfigDir := filepath.Join(operatorHome, compozyconfig.DirName)
		if err := os.MkdirAll(operatorConfigDir, 0o755); err != nil {
			t.Fatalf("MkdirAll(operator config) error = %v", err)
		}
		if err := os.WriteFile(
			filepath.Join(operatorConfigDir, compozyconfig.ConfigName),
			[]byte("[gateway]\nprivate_port = 5252\n"),
			0o600,
		); err != nil {
			t.Fatalf("WriteFile(operator config) error = %v", err)
		}
		runtimeHome, err := compozyconfig.ResolveHomePathsFrom(filepath.Join(t.TempDir(), "runtime"))
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom(runtime) error = %v", err)
		}
		if err := compozyconfig.EnsureHomeLayout(runtimeHome); err != nil {
			t.Fatalf("EnsureHomeLayout(runtime) error = %v", err)
		}
		deps := newDefaultProfileWorkspaceTestDeps(t, &stubClient{
			getWorkspaceFn: func(context.Context, string) (WorkspaceDetailRecord, error) {
				return WorkspaceDetailRecord{
					Workspace: WorkspaceRecord{ID: "ws-operator-home", RootDir: operatorHome},
				}, nil
			},
		})
		deps.getwd = func() (string, error) { return operatorHome, nil }
		deps.resolveHomeForWorkspace = func(string) (compozyconfig.HomePaths, error) {
			return runtimeHome, nil
		}
		baseGetenv := deps.getenv
		deps.getenv = func(key string) string {
			if key == "HOME" {
				return operatorHome
			}
			return baseGetenv(key)
		}

		stdout, _, err := executeRootCommand(t, deps, "config", "list", "-o", "json")
		if err != nil {
			t.Fatalf("config list error = %v", err)
		}
		var record configListRecord
		if err := json.Unmarshal([]byte(stdout), &record); err != nil {
			t.Fatalf("json.Unmarshal(config list) error = %v", err)
		}
		if record.WorkspaceRoot != operatorHome {
			t.Fatalf("WorkspaceRoot = %q, want %q", record.WorkspaceRoot, operatorHome)
		}
		if _, _, err := executeRootCommand(t, deps, "config", "validate", "-o", "json"); err != nil {
			t.Fatalf("config validate error = %v", err)
		}
	})
}

func TestConfigSetSupportsAgentAuthoredContextPaths(t *testing.T) {
	t.Parallel()

	t.Run("Should write valid agent Soul and Heartbeat overlays and reject invalid values", func(t *testing.T) {
		t.Parallel()

		deps := newDefaultProfileWorkspaceTestDeps(t, &stubClient{})
		homePaths, err := deps.resolveHome()
		if err != nil {
			t.Fatalf("resolveHome() error = %v", err)
		}
		workspaceRoot := t.TempDir()
		deps.getwd = func() (string, error) {
			return workspaceRoot, nil
		}

		if _, _, err := executeRootCommand(
			t,
			deps,
			"config",
			"set",
			"agents.soul.context_projection_bytes",
			"1536",
			"--scope",
			"workspace",
			"-o",
			"json",
		); err != nil {
			t.Fatalf("config set agents.soul.context_projection_bytes error = %v", err)
		}
		if _, _, err := executeRootCommand(
			t,
			deps,
			"config",
			"set",
			"agents.heartbeat.default_interval",
			"25m",
			"--scope",
			"workspace",
			"-o",
			"json",
		); err != nil {
			t.Fatalf("config set agents.heartbeat.default_interval error = %v", err)
		}

		loaded, err := compozyconfig.LoadForHome(homePaths, compozyconfig.WithWorkspaceRoot(workspaceRoot))
		if err != nil {
			t.Fatalf("LoadForHome() error = %v", err)
		}
		if got := loaded.Agents.Soul.ContextProjectionBytes; got != 1536 {
			t.Fatalf("Agents.Soul.ContextProjectionBytes = %d, want 1536", got)
		}
		if got := loaded.Agents.Heartbeat.DefaultInterval.String(); got != "25m0s" {
			t.Fatalf("Agents.Heartbeat.DefaultInterval = %q, want 25m0s", got)
		}

		workspaceConfig := filepath.Join(workspaceRoot, compozyconfig.DirName, compozyconfig.ConfigName)
		before, err := os.ReadFile(workspaceConfig)
		if err != nil {
			t.Fatalf("ReadFile(workspace config) error = %v", err)
		}
		if _, _, err := executeRootCommand(
			t,
			deps,
			"config",
			"set",
			"agents.soul.context_projection_bytes",
			"0",
			"--scope",
			"workspace",
		); err == nil {
			t.Fatal("config set invalid agents.soul.context_projection_bytes error = nil, want validation failure")
		}
		if _, _, err := executeRootCommand(
			t,
			deps,
			"config",
			"set",
			"agents.heartbeat.default_interval",
			"0s",
			"--scope",
			"workspace",
		); err == nil {
			t.Fatal("config set invalid agents.heartbeat.default_interval error = nil, want validation failure")
		}
		after, err := os.ReadFile(workspaceConfig)
		if err != nil {
			t.Fatalf("ReadFile(workspace config after invalid set) error = %v", err)
		}
		if !bytes.Equal(after, before) {
			t.Fatalf("workspace config changed after invalid agent config set\nbefore:\n%s\nafter:\n%s", before, after)
		}
	})
}

func TestConfigOutputRedactsMCPAndProviderSecrets(t *testing.T) {
	t.Parallel()

	deps := newDefaultProfileWorkspaceTestDeps(t, &stubClient{})
	homePaths, err := deps.resolveHome()
	if err != nil {
		t.Fatalf("resolveHome() error = %v", err)
	}
	writeFile(t, homePaths.ConfigFile, `
[[mcp_servers]]
name = "remote"
command = "remote-mcp"
secret_env = { MCP_TOKEN = "env:MCP_TOKEN" }

[providers.private]
command = "private-acp"
auth_mode = "native_cli"
auth_login_command = "private login --token raw-login-secret"

[loops.inputs.publish]
api_token = "raw-loop-secret"
channel = "stable"
`)

	listOut, _, err := executeRootCommand(t, deps, "config", "list", "-o", "json")
	if err != nil {
		t.Fatalf("config list error = %v", err)
	}
	if strings.Contains(listOut, "env:MCP_TOKEN") ||
		strings.Contains(listOut, "raw-login-secret") ||
		strings.Contains(listOut, "raw-loop-secret") {
		t.Fatalf("config list leaked secret values:\n%s", listOut)
	}
	if !strings.Contains(listOut, compozyconfig.RedactedValue()) {
		t.Fatalf("config list = %s, want redacted placeholder", listOut)
	}

	getOut, _, err := executeRootCommand(t, deps, "config", "get", "mcp_servers[0].secret_env.MCP_TOKEN", "-o", "json")
	if err != nil {
		t.Fatalf("config get redacted MCP env error = %v", err)
	}
	var valueRecord configValueRecord
	if err := json.Unmarshal([]byte(getOut), &valueRecord); err != nil {
		t.Fatalf("json.Unmarshal(config get redacted) error = %v", err)
	}
	if valueRecord.Value != compozyconfig.RedactedValue() || !valueRecord.Redacted {
		t.Fatalf("redacted config value = %#v, want placeholder/redacted", valueRecord)
	}

	loginGetOut, _, err := executeRootCommand(
		t,
		deps,
		"config",
		"get",
		"providers.private.auth_login_command",
		"-o",
		"json",
	)
	if err != nil {
		t.Fatalf("config get write-only provider login command error = %v", err)
	}
	var loginRecord configValueRecord
	if err := json.Unmarshal([]byte(loginGetOut), &loginRecord); err != nil {
		t.Fatalf("json.Unmarshal(config get provider login) error = %v", err)
	}
	if loginRecord.Value != compozyconfig.RedactedValue() || !loginRecord.Redacted {
		t.Fatalf("provider login config value = %#v, want placeholder/redacted", loginRecord)
	}

	for path, want := range map[string]configValueRecord{
		"loops.inputs.publish.api_token": {
			Path: "loops.inputs.publish.api_token", Value: compozyconfig.RedactedValue(), Redacted: true,
		},
		"loops.inputs.publish.channel": {Path: "loops.inputs.publish.channel", Value: "stable"},
	} {
		loopInputOut, _, getErr := executeRootCommand(t, deps, "config", "get", path, "-o", "json")
		if getErr != nil {
			t.Fatalf("config get %s error = %v", path, getErr)
		}
		var loopInput configValueRecord
		if err := json.Unmarshal([]byte(loopInputOut), &loopInput); err != nil {
			t.Fatalf("json.Unmarshal(config get %s) error = %v", path, err)
		}
		if loopInput != want {
			t.Fatalf("config get %s = %#v, want %#v", path, loopInput, want)
		}
	}

	for _, command := range [][]string{{"config", "show", "-o", "json"}, {"config", "diff", "-o", "json"}} {
		output, _, commandErr := executeRootCommand(t, deps, command...)
		if commandErr != nil {
			t.Fatalf("%s error = %v", strings.Join(command, " "), commandErr)
		}
		if strings.Contains(output, "raw-loop-secret") {
			t.Fatalf("%s leaked a secret Loop input:\n%s", strings.Join(command, " "), output)
		}
		if strings.Contains(output, "raw-login-secret") || strings.Contains(output, "private login --token") {
			t.Fatalf("%s leaked provider login command:\n%s", strings.Join(command, " "), output)
		}
	}

	setOut, _, err := executeRootCommand(
		t,
		deps,
		"config",
		"set",
		"providers.private.auth_login_command",
		"private login --token replacement-secret",
		"-o",
		"json",
	)
	if err != nil {
		t.Fatalf("config set write-only provider login command error = %v", err)
	}
	var loginSetRecord configSetRecord
	if err := json.Unmarshal([]byte(setOut), &loginSetRecord); err != nil {
		t.Fatalf("json.Unmarshal(config set provider login) error = %v", err)
	}
	if loginSetRecord.Value != compozyconfig.RedactedValue() || !loginSetRecord.Redacted {
		t.Fatalf("provider login config set record = %#v, want placeholder/redacted", loginSetRecord)
	}
	if strings.Contains(setOut, "replacement-secret") || strings.Contains(setOut, "private login --token") {
		t.Fatalf("config set leaked provider login command:\n%s", setOut)
	}
}

func TestConfigRenderingAndMutationHelpers(t *testing.T) {
	t.Parallel()

	entries := []configEntry{
		{Path: "defaults.provider", Value: "claude"},
		{Path: "http.port", Value: int64(4141)},
		{Path: "telemetry.enabled", Value: true},
		{Path: "mcp_servers[0].env.API_TOKEN", Value: compozyconfig.RedactedValue(), Redacted: true},
		{Path: "providers.claude.models", Value: []string{"sonnet", "opus"}},
	}

	t.Run("Should flatten anonymous TOML fields into canonical parent paths", func(t *testing.T) {
		t.Parallel()

		cfg := compozyconfig.Config{Roles: compozyconfig.DefaultRolesConfig()}
		flattened := flattenConfigEntries(redactedConfigMap(&cfg))
		foundCanonical := false
		for _, entry := range flattened {
			switch entry.Path {
			case "roles.auto_title.enabled":
				foundCanonical = true
			case "roles.auto_title.roleconfig.enabled":
				t.Fatalf("config list exposed embedded Go field path %q", entry.Path)
			}
		}
		if !foundCanonical {
			t.Fatal("config list omitted canonical path roles.auto_title.enabled")
		}
	})

	t.Run("Should render show bundle outputs", func(t *testing.T) {
		t.Parallel()

		showBundle := configShowBundle(configShowRecord{
			Scope:    "global",
			Redacted: true,
			Config:   map[string]any{"defaults": map[string]any{"provider": "claude"}},
		}, entries)
		showHuman, err := showBundle.human()
		if err != nil {
			t.Fatalf("configShowBundle.human() error = %v", err)
		}
		if !strings.Contains(showHuman, "defaults.provider") || !strings.Contains(showHuman, "true") {
			t.Fatalf("config show human = %q, want rows", showHuman)
		}
		showToon, err := showBundle.toon()
		if err != nil {
			t.Fatalf("configShowBundle.toon() error = %v", err)
		}
		if !strings.Contains(showToon, "config[5]") {
			t.Fatalf("config show toon = %q, want toon rows", showToon)
		}
	})

	t.Run("Should render list bundle outputs", func(t *testing.T) {
		t.Parallel()

		listBundle := configListBundle(configListRecord{Scope: "global", Entries: entries})
		listHuman, err := listBundle.human()
		if err != nil {
			t.Fatalf("configListBundle.human() error = %v", err)
		}
		if !strings.Contains(listHuman, "mcp_servers[0].env.API_TOKEN") {
			t.Fatalf("config list human = %q, want redacted entry", listHuman)
		}
		listToon, err := listBundle.toon()
		if err != nil {
			t.Fatalf("configListBundle.toon() error = %v", err)
		}
		if !strings.Contains(listToon, "config[5]") {
			t.Fatalf("config list toon = %q, want toon rows", listToon)
		}
	})

	t.Run("Should render path bundle outputs", func(t *testing.T) {
		t.Parallel()

		pathBundle := configPathBundle(configPathRecord{
			HomeDir:              "/home/compozy",
			GlobalConfig:         "/home/compozy/config.toml",
			GlobalMCPJSON:        "/home/compozy/mcp.json",
			Scope:                "workspace",
			WorkspaceRoot:        "/workspace/project",
			WorkspaceConfig:      "/workspace/project/.compozy/config.toml",
			WorkspaceMCPJSON:     "/workspace/project/.compozy/mcp.json",
			Managed:              true,
			Manager:              "homebrew",
			SelectedConfigTarget: "/workspace/project/.compozy/config.toml",
		})
		pathHuman, err := pathBundle.human()
		if err != nil {
			t.Fatalf("configPathBundle.human() error = %v", err)
		}
		if !strings.Contains(pathHuman, "Workspace Config") || !strings.Contains(pathHuman, "homebrew") {
			t.Fatalf("config path human = %q, want workspace details", pathHuman)
		}
		pathToon, err := pathBundle.toon()
		if err != nil {
			t.Fatalf("configPathBundle.toon() error = %v", err)
		}
		if !strings.Contains(pathToon, "config_paths") || !strings.Contains(pathToon, "/workspace/project") {
			t.Fatalf("config path toon = %q, want workspace fields", pathToon)
		}
	})

	t.Run("Should classify mutation paths", func(t *testing.T) {
		t.Parallel()

		testCases := []struct {
			name        string
			path        string
			wantKind    configSetValueKind
			wantRedact  bool
			wantAllowed bool
		}{
			{name: "Should allow operator Claude Keychain consent",
				path: "provider_usage.providers.claude.keychain_access", wantKind: configSetBool, wantAllowed: true},

			{
				name:        "Should allow provider command",
				path:        "providers.claude.command",
				wantKind:    configSetStringOrStringSlice,
				wantAllowed: true,
			},
			{
				name:        "Should allow provider model default",
				path:        "providers.codex.models.default",
				wantKind:    configSetString,
				wantAllowed: true,
			},
			{
				name:        "Should allow provider model discovery enabled",
				path:        "providers.codex.models.discovery.enabled",
				wantKind:    configSetBool,
				wantAllowed: true,
			},
			{
				name:        "Should classify loop predicate cost as unsigned",
				path:        "loops.defaults.delivery.predicates.cost_limit",
				wantKind:    configSetUint64,
				wantAllowed: true,
			},
			{
				name:        "Should allow Marketplace catalog base URL",
				path:        "marketplace.catalog.base_url",
				wantKind:    configSetString,
				wantAllowed: true,
			},
			{
				name:        "Should allow Marketplace catalog TTL",
				path:        "marketplace.catalog.ttl",
				wantKind:    configSetDuration,
				wantAllowed: true,
			},
			{
				name:        "Should allow Marketplace catalog timeout",
				path:        "marketplace.catalog.timeout",
				wantKind:    configSetDuration,
				wantAllowed: true,
			},
			{
				name:        "Should allow extension unverified trust policy",
				path:        "extensions.trust.allow_unverified",
				wantKind:    configSetBool,
				wantAllowed: true,
			},
			{
				name:        "Should allow GitHub extension source toggle",
				path:        "extensions.sources.github.enabled",
				wantKind:    configSetBool,
				wantAllowed: true,
			},
			{
				name:        "Should allow GitHub extension source base URL",
				path:        "extensions.sources.github.base_url",
				wantKind:    configSetString,
				wantAllowed: true,
			},
			{
				name:        "Should allow direct Git extension source toggle",
				path:        "extensions.sources.git.enabled",
				wantKind:    configSetBool,
				wantAllowed: true,
			},
			{
				name:        "Should allow extension dev watch interval",
				path:        "extensions.dev.watch_interval",
				wantKind:    configSetDuration,
				wantAllowed: true,
			},
			{
				name:        "Should allow window manager string behavior",
				path:        "window_manager.new_window_policy",
				wantKind:    configSetString,
				wantAllowed: true,
			},
			{
				name:        "Should allow command palette personalization",
				path:        "cmd_palette.personalization",
				wantKind:    configSetBool,
				wantAllowed: true,
			},
			{
				name:        "Should allow command palette fallback targets",
				path:        "cmd_palette.fallback_targets",
				wantKind:    configSetStringSlice,
				wantAllowed: true,
			},
			{
				name:        "Should allow window manager boolean behavior",
				path:        "window_manager.focus_wrap",
				wantKind:    configSetBool,
				wantAllowed: true,
			},
			{
				name:        "Should reject the retired window manager edge band",
				path:        "window_manager.snap.edge_band",
				wantAllowed: false,
			},
			{
				name:        "Should allow the window manager navigation stack limit",
				path:        "window_manager.nav_stack_limit",
				wantKind:    configSetInt,
				wantAllowed: true,
			},
			{
				name:        "Should allow the window manager closed entry limit",
				path:        "window_manager.closed_entry_limit",
				wantKind:    configSetInt,
				wantAllowed: true,
			},
			{
				name: "Should reject retired window manager ratio arrays",
				path: "window_manager.snap.repeat_ratios",
			},
			{
				name:        "Should allow window manager shortcut entries",
				path:        "window_manager.shortcuts.window.focus.left",
				wantKind:    configSetStringOrStringSlice,
				wantAllowed: true,
			},
			{
				name:        "Should reject unknown window manager values",
				path:        "window_manager.snap.unknown",
				wantAllowed: false,
			},
			{
				name:        "Should allow provider enabled toggle",
				path:        "providers.gemini.enabled",
				wantKind:    configSetBool,
				wantAllowed: true,
			},
			{
				name:        "Should allow full roles section",
				path:        "roles",
				wantKind:    configSetTable,
				wantAllowed: true,
			},
			{
				name:        "Should allow auto title role model",
				path:        "roles.auto_title.model",
				wantKind:    configSetString,
				wantAllowed: true,
			},
			{
				name:        "Should allow the OTel export switch [UT-008]",
				path:        "observability.otel.enabled",
				wantKind:    configSetBool,
				wantAllowed: true,
			},
			{
				name:        "Should allow the OTel protocol [UT-008]",
				path:        "observability.otel.protocol",
				wantKind:    configSetString,
				wantAllowed: true,
			},
			{
				name:        "Should allow the OTel endpoint [UT-008]",
				path:        "observability.otel.endpoint",
				wantKind:    configSetString,
				wantAllowed: true,
			},
			{
				name:        "Should allow the OTel trace switch [UT-008]",
				path:        "observability.otel.traces",
				wantKind:    configSetBool,
				wantAllowed: true,
			},
			{
				name:        "Should allow the OTel metric switch [UT-008]",
				path:        "observability.otel.metrics",
				wantKind:    configSetBool,
				wantAllowed: true,
			},
			{
				name:        "Should allow the OTel sample ratio [UT-008]",
				path:        "observability.otel.sample_ratio",
				wantKind:    configSetFloat,
				wantAllowed: true,
			},
			{
				name:        "Should allow the slow statement duration",
				path:        "observability.slow.statement_threshold",
				wantKind:    configSetDuration,
				wantAllowed: true,
			},
			{
				name:        "Should allow the slow request duration",
				path:        "observability.slow.request_threshold",
				wantKind:    configSetDuration,
				wantAllowed: true,
			},
			{
				name:        "Should allow the OTel metric interval [UT-008]",
				path:        "observability.otel.metric_interval",
				wantKind:    configSetDuration,
				wantAllowed: true,
			},
			{
				name:        "Should allow the OTel service name [UT-008]",
				path:        "observability.otel.service_name",
				wantKind:    configSetString,
				wantAllowed: true,
			},
			{
				name:        "Should allow the OTel slow write threshold [UT-008]",
				path:        "observability.otel.slow_db_write_ms",
				wantKind:    configSetInt,
				wantAllowed: true,
			},
			{
				name:        "Should allow OTel provider forwarding [UT-008]",
				path:        "observability.otel.forward_to_providers",
				wantKind:    configSetBool,
				wantAllowed: true,
			},
			{
				name:        "Should leave the OTel header table to file edits",
				path:        "observability.otel.headers",
				wantAllowed: false,
			},
			{
				name:        "Should leave single OTel header refs to file edits",
				path:        "observability.otel.headers.api-key",
				wantAllowed: false,
			},
			{name: "Should reject removed dream agent", path: "memory.dream.agent", wantAllowed: false},
			{name: "Should reject removed dream enabled", path: "memory.dream.enabled", wantAllowed: false},
			{name: "Should reject removed extractor model", path: "memory.extractor.model", wantAllowed: false},
			{name: "Should reject removed extractor enabled", path: "memory.extractor.enabled", wantAllowed: false},
			{name: "Should reject removed controller model", path: "memory.controller.llm.model", wantAllowed: false},
		}
		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				_, kind, redacted, err := configMutationPath(tc.path)
				allowed := err == nil
				if allowed != tc.wantAllowed || (allowed && (kind != tc.wantKind || redacted != tc.wantRedact)) {
					t.Fatalf(
						"classifyConfigMutationPath(%q) = (%v, %v, %v), want (%v, %v, %v)",
						tc.path,
						kind,
						redacted,
						allowed,
						tc.wantKind,
						tc.wantRedact,
						tc.wantAllowed,
					)
				}
			})
		}
	})

	t.Run("Should reject removed extension paths with replacements", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			path        string
			replacement string
		}{
			{path: "extensions.marketplace.allow_unverified", replacement: "extensions.trust.allow_unverified"},
			{path: "extensions.marketplace.base_url", replacement: "extensions.sources.github.base_url"},
			{path: "extensions.marketplace.registry", replacement: "extensions.sources.github.enabled"},
			{path: "extensions.marketplace.enabled", replacement: "extensions.trust or extensions.sources"},
		}
		for _, tt := range tests {
			_, _, _, err := configMutationPath(tt.path)
			if err == nil {
				t.Fatalf("configMutationPath(%q) error = nil, want removed-path rejection", tt.path)
			}
			if !strings.Contains(err.Error(), tt.path) || !strings.Contains(err.Error(), tt.replacement) {
				t.Fatalf("configMutationPath(%q) error = %v, want replacement %q", tt.path, err, tt.replacement)
			}
		}
	})

	t.Run("Should parse string slice values", func(t *testing.T) {
		t.Parallel()

		values, err := parseStringSliceValue(`["alpha","beta"]`)
		if err != nil {
			t.Fatalf("parseStringSliceValue(json) error = %v", err)
		}
		if strings.Join(values, ",") != "alpha,beta" {
			t.Fatalf("parseStringSliceValue(json) = %#v, want alpha,beta", values)
		}
		values, err = parseStringSliceValue("alpha, beta, ,gamma")
		if err != nil {
			t.Fatalf("parseStringSliceValue(csv) error = %v", err)
		}
		if strings.Join(values, ",") != "alpha,beta,gamma" {
			t.Fatalf("parseStringSliceValue(csv) = %#v, want alpha,beta,gamma", values)
		}
		values, err = parseStringSliceValue(" ")
		if err != nil {
			t.Fatalf("parseStringSliceValue(empty) error = %v", err)
		}
		if len(values) != 0 {
			t.Fatalf("parseStringSliceValue(empty) = %#v, want empty", values)
		}
		if _, err := parseStringSliceValue(`["ok",1]`); err == nil {
			t.Fatal("parseStringSliceValue(invalid json) error = nil, want error")
		} else if !strings.Contains(err.Error(), "string") {
			t.Fatalf("parseStringSliceValue(invalid json) error = %v, want element type detail", err)
		}
	})

	t.Run("Should parse a complete roles object", func(t *testing.T) {
		t.Parallel()

		value, err := parseConfigSetValue(
			configSetTable,
			`{"auto_title":{"enabled":true,"fallback_chain":[{"provider":"codex","model":"gpt-5-mini"}]}}`,
		)
		if err != nil {
			t.Fatalf("parseConfigSetValue(roles object) error = %v", err)
		}
		table, ok := value.(map[string]any)
		if !ok || table["auto_title"] == nil {
			t.Fatalf("parseConfigSetValue(roles object) = %#v, want object", value)
		}
		if _, err := parseConfigSetValue(configSetTable, `[]`); err == nil {
			t.Fatal("parseConfigSetValue(array) error = nil, want object error")
		}
	})

	t.Run("Should enforce unsigned integer bounds", func(t *testing.T) {
		t.Parallel()

		value, err := parseConfigSetValue(configSetUint64, "18446744073709551615")
		if err != nil || value != uint64(18446744073709551615) {
			t.Fatalf("parseConfigSetValue(max uint64) = (%#v, %v), want max uint64", value, err)
		}
		for _, invalid := range []string{"-1", "18446744073709551616"} {
			if _, err := parseConfigSetValue(configSetUint64, invalid); err == nil {
				t.Fatalf("parseConfigSetValue(%q) error = nil, want bounds error", invalid)
			}
		}
	})
}

func TestManagedModeBlocksConfigMutation(t *testing.T) {
	t.Parallel()

	managedDeps := newDefaultProfileWorkspaceTestDeps(t, &stubClient{})
	managedDeps.getenv = func(key string) string {
		if key == compozyupdate.ManagedEnvName {
			return "homebrew"
		}
		return ""
	}
	_, _, err := executeRootCommand(t, managedDeps, "config", "set", "defaults.provider", "claude")
	if err == nil {
		t.Fatal("managed config set error = nil, want managed mutation refusal")
	}
	if !strings.Contains(err.Error(), "managed by homebrew") {
		t.Fatalf("managed config set error = %v, want homebrew detail", err)
	}
}

func TestCompletionCommandEmitsShellCompletion(t *testing.T) {
	t.Parallel()

	out, _, err := executeRootCommand(t, newDefaultProfileWorkspaceTestDeps(t, &stubClient{}), "completion", "bash")
	if err != nil {
		t.Fatalf("completion bash error = %v", err)
	}
	for _, want := range []string{"bash completion V2 for compozy", "__start_compozy"} {
		if !strings.Contains(out, want) {
			t.Fatalf("completion output missing %q\n%s", want, out[:min(len(out), 400)])
		}
	}
}

func TestTerminalConfigSetPathsMatchPublicSurface(t *testing.T) {
	t.Parallel()
	want := map[string]configSetValueKind{
		"terminal.default_shell":                     configSetString,
		"terminal.shell_integration":                 configSetBool,
		"terminal.scrollback_bytes":                  configSetInt,
		"terminal.detached_ttl":                      configSetDuration,
		"terminal.exit_retention":                    configSetDuration,
		"terminal.agent_idle_ttl":                    configSetDuration,
		"terminal.recording":                         configSetBool,
		"terminal.recording_retention_days":          configSetInt,
		"terminal.max_per_workspace":                 configSetInt,
		"terminal.max_per_daemon":                    configSetInt,
		"terminal.max_subscribers":                   configSetInt,
		"terminal.appearance.cursor_style":           configSetString,
		"terminal.appearance.cursor_blink":           configSetBool,
		"terminal.appearance.scrollback_lines":       configSetInt,
		"terminal.appearance.minimum_contrast_ratio": configSetFloat,
	}
	got := terminalConfigSetPathKinds()
	if !maps.Equal(got, want) {
		t.Fatalf("terminal config-set paths = %#v, want %#v", got, want)
	}
}

func TestConfigCommandsAlwaysOnPathAlias(t *testing.T) {
	t.Parallel()
	for _, verb := range []string{"get", "set", "unset"} {
		for _, path := range []struct {
			name string
			key  string
		}{
			{name: "retired path", key: "agents.stays_on.max_proposals"},
			{name: "padded retired path", key: "agents. stays_on.max_proposals"},
			{name: "retired path with padded segments", key: " agents . stays_on . max_proposals "},
		} {
			t.Run("Should reject "+path.name+" on "+verb, func(t *testing.T) {
				t.Parallel()
				deps := newDefaultProfileWorkspaceTestDeps(t, &stubClient{})
				args := []string{"config", verb, path.key}
				if verb == "set" {
					args = append(args, "3")
				}
				if _, _, err := executeRootCommand(
					t,
					deps,
					args...); err == nil ||
					!strings.Contains(err.Error(), "agents.always_on.max_proposals") {
					t.Fatalf("error = %v", err)
				}
			})
		}
	}
}

func TestConfigSetCarriesDaemonReloadWarnings(t *testing.T) {
	t.Parallel()
	t.Run("Should render daemon reload warnings in JSON and human output", func(t *testing.T) {
		t.Parallel()

		const warning = "configuration changes were not applied live: pending restart"
		client := &stubClient{
			daemonStatusFn: func(context.Context) (DaemonStatus, error) {
				return DaemonStatus{Status: "running", PID: 42}, nil
			},
			reloadSettingsFn: func(context.Context) (SettingsMutationRecord, error) {
				return SettingsMutationRecord{
					Lifecycle:       contract.SettingsApplyLifecycleRestartRequired,
					NextAction:      contract.SettingsApplyNextActionRestartDaemon,
					RestartRequired: true,
					Warnings:        []string{warning},
				}, nil
			},
		}
		deps := newDefaultProfileWorkspaceTestDeps(t, client)
		deps.readDaemonInfo = func(string) (compozydaemon.Info, error) {
			return compozydaemon.Info{PID: 42, Port: 2123, StartedAt: fixedTestNow}, nil
		}
		deps.processAlive = func(pid int) bool { return pid == 42 }
		deps.processMatchesStartTime = func(int, time.Time) bool { return true }

		out, _, err := executeRootCommand(t, deps, "config", "set", "providers.gemini.enabled", "false", "-o", "json")
		if err != nil {
			t.Fatalf("config set providers.gemini.enabled error = %v", err)
		}
		var record configSetRecord
		if err := json.Unmarshal([]byte(out), &record); err != nil {
			t.Fatalf("json.Unmarshal(config set) error = %v", err)
		}
		if len(record.Warnings) != 1 || record.Warnings[0] != warning || !record.RestartRequired {
			t.Fatalf("config set record = %#v, want the daemon warning and restart required", record)
		}

		human, _, err := executeRootCommand(
			t,
			deps,
			"config",
			"set",
			"providers.gemini.enabled",
			"false",
			"-o",
			"human",
		)
		if err != nil {
			t.Fatalf("config set human error = %v", err)
		}
		if !strings.Contains(human, warning) {
			t.Fatalf("config set human output = %q, want the warning", human)
		}
	})
	t.Run("Should not report a restart-only key as active when the reload applied other edits", func(t *testing.T) {
		t.Parallel()

		client := &stubClient{
			daemonStatusFn: func(context.Context) (DaemonStatus, error) {
				return DaemonStatus{Status: "running", PID: 42}, nil
			},
			reloadSettingsFn: func(context.Context) (SettingsMutationRecord, error) {
				return SettingsMutationRecord{
					Lifecycle:       contract.SettingsApplyLifecycleLive,
					ApplyRecordID:   "cfgapp-other-edit",
					Applied:         true,
					NextAction:      contract.SettingsApplyNextActionRestartDaemon,
					RestartRequired: true,
					RestartScope:    "daemon",
				}, nil
			},
		}
		deps := newDefaultProfileWorkspaceTestDeps(t, client)
		deps.readDaemonInfo = func(string) (compozydaemon.Info, error) {
			return compozydaemon.Info{PID: 42, Port: 2123, StartedAt: fixedTestNow}, nil
		}
		deps.processAlive = func(pid int) bool { return pid == 42 }
		deps.processMatchesStartTime = func(int, time.Time) bool { return true }

		out, _, err := executeRootCommand(t, deps, "config", "set", "log.max_size_mb", "20", "-o", "json")
		if err != nil {
			t.Fatalf("config set log.max_size_mb error = %v", err)
		}
		var record configSetRecord
		if err := json.Unmarshal([]byte(out), &record); err != nil {
			t.Fatalf("json.Unmarshal(config set log.max_size_mb) error = %v", err)
		}
		if record.ApplyRecordID != "cfgapp-other-edit" || record.Applied || !record.RestartRequired ||
			record.Lifecycle != "restart-required" || record.NextAction != "restart-daemon" {
			t.Fatalf("config set log.max_size_mb record = %#v, want a pending restart", record)
		}
	})
}

// IT-007: CLI owns warning placement across bootstrap and effective config loads.
func TestConfigShowRetiredWindowManagerKeys(t *testing.T) {
	t.Run("Should print each retired key once on stderr for every config inspection verb", func(t *testing.T) {
		client := &stubClient{reloadSettingsFn: func(context.Context) (SettingsMutationRecord, error) {
			return SettingsMutationRecord{Applied: true}, nil
		}}
		deps := newDefaultProfileWorkspaceTestDeps(t, client)
		home, err := deps.resolveHome()
		if err != nil {
			t.Fatal(err)
		}
		t.Setenv("COMPOZY_HOME", home.HomeDir)
		// Exercise the production bootstrap loader as well as each verb's effective-config load.
		deps.loadConfig = nil
		var logs bytes.Buffer
		previousLogger := slog.Default()
		slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
		t.Cleanup(func() { slog.SetDefault(previousLogger) })
		if err := os.MkdirAll(filepath.Dir(home.ConfigFile), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(home.ConfigFile, []byte(`[window_manager]
raise_on_focus = "invalid"
drag_away_policy = 123
group_move_modifier = false
new_window_policy = "floating"
[window_manager.snap]
edge_band = -4
corner_reach = "ignored"
exit_slack = false
repeat_ratios = false
[window_manager.bindings]
top_center = 123
bottom_center = false
`), 0o600); err != nil {
			t.Fatal(err)
		}
		wantWarnings := []string{
			windowmanager.RetiredConfigWarning("new_window_policy", true),
		}
		for _, key := range []string{
			"raise_on_focus", "drag_away_policy", "group_move_modifier", "snap.edge_band", "snap.corner_reach",
			"snap.exit_slack", "snap.repeat_ratios", "bindings.top_center", "bindings.bottom_center",
		} {
			wantWarnings = append(wantWarnings, windowmanager.RetiredConfigWarning(key, false))
		}
		slices.Sort(wantWarnings)
		for _, verb := range []string{"show", "get", "list", "validate", "reload"} {
			t.Run("Should warn once for config "+verb, func(t *testing.T) {
				args := []string{"config", verb}
				if verb == "get" {
					args = append(args, "window_manager")
				}
				args = append(args, "-o", "json")
				stdout, stderr, err := executeRootCommand(t, deps, args...)
				if err != nil {
					t.Fatalf("config %s: %v stderr=%s", verb, err, stderr)
				}
				warnings := strings.Split(strings.TrimSpace(stderr), "\n")
				slices.Sort(warnings)
				if !slices.Equal(warnings, wantWarnings) || logs.Len() != 0 {
					t.Fatalf(
						"config %s stderr = %q, slog = %q; want exactly %q",
						verb,
						stderr,
						logs.String(),
						wantWarnings,
					)
				}
				if !json.Valid([]byte(stdout)) || strings.Contains(stdout, "warning:") {
					t.Fatalf("config %s stdout = %q", verb, stdout)
				}
				if verb != "show" {
					return
				}
				var output configShowRecord
				if err := json.Unmarshal([]byte(stdout), &output); err != nil {
					t.Fatal(err)
				}
				windowConfig := output.Config["window_manager"].(map[string]any)
				if windowConfig["new_window_policy"] != "tab" {
					t.Fatalf("config = %v", windowConfig)
				}
				for _, key := range []string{"raise_on_focus", "drag_away_policy", "group_move_modifier", "snap", "bindings"} {
					if _, present := windowConfig[key]; present {
						t.Fatalf("retired key %s retained", key)
					}
				}
			})
		}
	})
}

func TestConfigOutputLanguage(t *testing.T) {
	t.Run("Should localize override messages and keep user values, paths and warning details", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		record := configSetRecord{
			Path: "defaults.provider", Value: "active", Target: "/profile/config.toml", Scope: "user",
			NextAction: "saved but not applied — profile wins", Status: configStatusOverridden, WinningLayer: "profile",
			Warnings: []string{"configuration changes were not applied live: failed", "active"},
		}
		bundle := configSetBundle(record)
		got, err := bundle.human()
		if err != nil || !strings.Contains(got, "A camada perfil tem prioridade") ||
			!strings.Contains(got, "as alterações de configuração: failed; active") ||
			!strings.Contains(got, record.Target) {
			t.Fatalf("config set = %q, %v", got, err)
		}
		toon, err := bundle.toon()
		if err != nil || !strings.Contains(toon, record.NextAction) || !strings.Contains(toon, record.Warnings[0]) {
			t.Fatalf("config set TOON = %q, %v", toon, err)
		}
		list := configListBundle(configListRecord{Entries: []configEntry{{Path: "enabled", Value: false}}})
		got, err = list.human()
		if err != nil || !strings.Contains(got, "enabled") || !strings.Contains(got, "false") ||
			!strings.Contains(got, "não") {
			t.Fatalf("config value and redaction flag = %q, %v", got, err)
		}
	})
	t.Run("Should localize apply history while preserving actors and generations", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		history := SettingsApplyHistoryRecord{Entries: []contract.ConfigApplyRecordPayload{
			{
				ID:         "pending_apply",
				Generation: 2345,
				Actor:      "active",
				Status:     contract.ConfigApplyStatusPendingApply,
				Lifecycle:  contract.SettingsApplyLifecycleRestartRequired,
				NextAction: contract.SettingsApplyNextActionRestartDaemon,
				UpdatedAt:  time.Date(2026, 4, 3, 15, 45, 0, 0, time.UTC),
			},
		}}
		got, err := configApplyHistoryBundle(history).human()
		if err != nil || !strings.Contains(got, "pending_apply") || !strings.Contains(got, "active") ||
			!strings.Contains(got, "2345") || !strings.Contains(got, "03/04/2026 15:45:00") ||
			!strings.Contains(got, "aguardando aplicação") || !strings.Contains(got, "reiniciar o daemon") {
			t.Fatalf("config history = %q, %v", got, err)
		}
	})
	t.Run("Should keep env locations and structured diagnostics intact", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		const message = ".env line is not a KEY=VALUE assignment"
		report := &compozyconfig.DotEnvRepairReport{
			Status:      compozyconfig.DotEnvStatusUnsupported,
			Diagnostics: []compozyconfig.DotEnvDiagnostic{{Key: "active", Line: 1987, Message: message}},
		}
		got, err := configValidateBundle(configValidateRecord{Status: "invalid", DotEnv: report}).human()
		if err != nil || !strings.Contains(got, "linha 1987 active: a linha do .env não segue o formato KEY=VALUE") ||
			report.Diagnostics[0].Message != message {
			t.Fatalf("env report = %q, %v", got, err)
		}
	})
}

func TestConfigValueLanguage(t *testing.T) {
	t.Run("Should localize parsed values and preserve quoted input and parse errors", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		_, err := parseConfigSetValue(configSetInt, "active")
		got, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, "falha ao interpretar o número inteiro \"active\"") ||
			!strings.Contains(err.Error(), "parse integer value \"active\"") || errors.Unwrap(err) == nil {
			t.Fatalf("config integer = %q, machine = %v", got, err)
		}
	})
	t.Run("Should localize rejected profiling limits and keep the machine error", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		deps := newDefaultProfileWorkspaceTestDeps(t, &stubClient{})
		for key, value := range map[string]string{
			"observability.capture.cpu_percent":      "0",
			"observability.capture.sustained":        "1ms",
			"observability.capture.seconds":          "121",
			"observability.capture.cooldown":         "1ms",
			"observability.capture.max_count":        "101",
			"observability.capture.max_bytes":        "1",
			"observability.slow.statement_threshold": "-1s",
			"observability.slow.request_threshold":   "-1s",
			"observability.pyroscope.port":           "65536",
		} {
			_, _, err := executeRootCommand(t, deps, "config", "set", "--", key, value)
			got, ok := renderHumanExecutionError(err)
			if !ok || !strings.Contains(got, key+" deve ") || !strings.Contains(err.Error(), key+" must be ") {
				t.Errorf("%s = %q, machine = %v", key, got, err)
			}
		}
	})
	t.Run("Should describe valid Loop inputs without changing machine diagnostics", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		_, err := parseConfigSetValue(configSetLoopInput, "[1,2]")
		got, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, "uma string, um booleano, um número ou um objeto") ||
			!strings.Contains(err.Error(), "a string, boolean, or number, or object") {
			t.Fatalf("loop input = %q, machine = %v", got, err)
		}
	})
	t.Run("Should withhold invalid session environment values in both languages", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		_, err := parseConfigSetValue(configSetSessionEnv, "{private-value")
		got, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, "session_env requer um objeto JSON válido") ||
			strings.Contains(got, "private-value") || strings.Contains(err.Error(), "private-value") {
			t.Fatalf("session environment = %q, machine = %v", got, err)
		}
	})
}

func TestConfigScopeLanguage(t *testing.T) {
	t.Run("Should preserve global config paths, command options and the policy error", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		err := validateConfigMutationScope(compozyconfig.WriteScopeWorkspace, []string{"computers", "active"})
		got, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, "\"computers.active\" é exclusivo do escopo global") ||
			!strings.Contains(got, "--scope user") || !strings.Contains(err.Error(), "is global-only") ||
			errors.Unwrap(err) == nil {
			t.Fatalf("scope error = %q, machine = %v", got, err)
		}
	})
	t.Run("Should preserve quoted source and replacement keys", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		_, err := parseDottedConfigPath("agents.stays_on.active")
		got, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, "\"agents.stays_on.active\" foi removida. Use \"agents.always_on.active\"") ||
			!strings.Contains(err.Error(), "removed config key") {
			t.Fatalf("key migration = %q, machine = %v", got, err)
		}
	})
}

func TestConfigEditorLanguage(t *testing.T) {
	t.Run("Should keep environment variable names and the machine error", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		deps := commandDeps{getenv: func(string) string { return "" }}
		err := runConfigEditor(newConfigEditCommand(deps), deps, "config.toml")
		got, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, "defina VISUAL ou EDITOR para usar config edit") ||
			err.Error() != "cli: config edit requires VISUAL or EDITOR" {
			t.Fatalf("editor failure = %q, machine = %v", got, err)
		}
	})
	t.Run("Should keep the manager name and its package command", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		deps := commandDeps{getenv: func(string) string { return "homebrew" }}
		err := requireUnmanagedForMutation(deps, "edit config")
		got, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, "homebrew gerencia o CompozyOS") ||
			!strings.Contains(
				got,
				"editar a configuração",
			) || !strings.Contains(got, "brew upgrade compozy/compozy/compozy") ||
			!strings.Contains(err.Error(), "refusing to edit config") {
			t.Fatalf("manager error = %q, machine = %v", got, err)
		}
	})
	t.Run("Should distinguish operation reports from user settings with the same spelling", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		edit := configSetBundle(configSetRecord{Value: "edited", Target: "/config.toml"})
		got, err := edit.human()
		if err != nil || !strings.Contains(got, "editada") {
			t.Fatalf("editor report = %q, %v", got, err)
		}
		toon, err := edit.toon()
		if err != nil || !strings.Contains(toon, "edited") {
			t.Fatalf("editor TOON = %q, %v", toon, err)
		}
		got, err = configSetBundle(configSetRecord{Path: "defaults.model", Value: "edited"}).human()
		if err != nil || !strings.Contains(got, "edited") {
			t.Fatalf("config write = %q, %v", got, err)
		}
	})
}

func TestConfigMutationLanguage(t *testing.T) {
	t.Run("Should name the replacement worktree key in Portuguese", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		deps := newDefaultProfileWorkspaceTestDeps(t, &stubClient{})
		_, stderr, err := executeRootCommand(
			t,
			deps,
			"config",
			"get",
			"worktrees.clone_child_checkouts",
			"--scope",
			"user",
		)
		if err != nil || !strings.Contains(stderr, "está obsoleta. Use worktrees.clone_checkouts.") ||
			!strings.Contains(stderr, "v0.10.0") {
			t.Fatalf("warning = %q, error = %v", stderr, err)
		}
	})

	t.Run("Should keep the dotted key and Go type across languages without disclosing the value", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		cfg := compozyconfig.AttentionConfig{Sound: true}
		err := applyAttentionConfigValue(&cfg, []string{"attention", "sound"}, "private-value")
		got, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, "\"attention.sound\" requer um valor do tipo booleano") ||
			!strings.Contains(err.Error(), "expects boolean, got string") || strings.Contains(got, "private-value") ||
			!cfg.Sound {
			t.Fatalf("attention write = %q, machine = %v, config = %#v", got, err, cfg)
		}
	})
	t.Run("Should keep duration parse failures available to callers", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		path := []string{"provider_usage", "refresh_interval"}
		err := applyProviderUsageConfigValue(&compozyconfig.ProviderUsageConfig{}, path, "active")
		got, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, "falha em config set \"provider_usage.refresh_interval\"") ||
			!strings.Contains(got, "active") || errors.Unwrap(err) == nil {
			t.Fatalf("provider usage interval = %q, machine = %v", got, err)
		}
	})
	t.Run("Should keep skill source paths and the requested value unchanged on rejection", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		path := []string{"skills", "sources"}
		err := validateSkillSourceConfigValue(compozyconfig.WriteScopeUser, path, "private-value")
		got, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, "\"skills.sources\" requer uma lista de strings") ||
			!strings.Contains(err.Error(), "expects a string slice payload, got string") ||
			strings.Contains(got, "private-value") {
			t.Fatalf("skill sources = %q, machine = %v", got, err)
		}
	})
}
