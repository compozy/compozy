//go:build integration

package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/api/contract"
	core "github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/api/udsapi"
	automationpkg "github.com/compozy/compozy/internal/automation"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/credential"
	compozydaemon "github.com/compozy/compozy/internal/daemon"
	extensionpkg "github.com/compozy/compozy/internal/extension"
	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/marketplace"

	"github.com/compozy/compozy/internal/observe"
	"github.com/compozy/compozy/internal/procutil"
	profilepkg "github.com/compozy/compozy/internal/profile"
	registrypkg "github.com/compozy/compozy/internal/registry"

	"github.com/compozy/compozy/internal/runtimemcp"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/soul"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	terminalpkg "github.com/compozy/compozy/internal/terminal"
	e2etest "github.com/compozy/compozy/internal/testutil/e2e"
	"github.com/compozy/compozy/internal/tools"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/worktree"
	"github.com/gin-gonic/gin"
	"github.com/spf13/cobra"
)

func TestCLIRoundTripIntegration(t *testing.T) {
	t.Parallel()

	h := newIntegrationHarness(t)

	startOut, _, err := executeRootCommand(t, h.deps, "daemon", "start", "-o", "json")
	if err != nil {
		t.Fatalf("daemon start error = %v", err)
	}
	var started DaemonStatus
	if err := json.Unmarshal([]byte(startOut), &started); err != nil {
		t.Fatalf("json.Unmarshal(start) error = %v", err)
	}
	if started.Status != "running" {
		t.Fatalf("start status = %q, want %q", started.Status, "running")
	}

	newOut, _, err := executeRootCommand(
		t,
		h.deps,
		"session",
		"new",
		"--agent",
		"coder",
		"--name",
		"demo",
		"--cwd",
		h.workspace,
		"-o",
		"json",
	)
	if err != nil {
		t.Fatalf("session new error = %v", err)
	}
	var created SessionRecord
	if err := json.Unmarshal([]byte(newOut), &created); err != nil {
		t.Fatalf("json.Unmarshal(session new) error = %v", err)
	}
	if created.ID == "" {
		t.Fatal("expected created session id")
	}

	humanOut, _, err := executeRootCommand(t, h.deps, "session", "list", "--all", "-o", "human")
	if err != nil {
		t.Fatalf("session list human error = %v", err)
	}
	if !strings.Contains(humanOut, "Sessions") || !strings.Contains(humanOut, created.ID) ||
		!strings.Contains(humanOut, "Page") || !strings.Contains(humanOut, "Has More") {
		t.Fatalf("human output = %q, want session table and page metadata", humanOut)
	}

	jsonOut, _, err := executeRootCommand(t, h.deps, "session", "list", "--all", "-o", "json")
	if err != nil {
		t.Fatalf("session list json error = %v", err)
	}
	var listed SessionListPage
	if err := json.Unmarshal([]byte(jsonOut), &listed); err != nil {
		t.Fatalf("json.Unmarshal(session list) error = %v", err)
	}
	if len(listed.Sessions) != 1 || listed.Sessions[0].ID != created.ID {
		t.Fatalf("listed = %#v, want one created session", listed)
	}

	toonOut, _, err := executeRootCommand(t, h.deps, "session", "list", "--all", "-o", "toon")
	if err != nil {
		t.Fatalf("session list toon error = %v", err)
	}
	if !strings.Contains(
		toonOut,
		"sessions[1]{id,profile_name,name,agent_name,parent_session_id,provider,state,badge,failure_kind,"+
			"workspace,health_state,health,updated_at,branch,pr,checks,review}:",
	) || !strings.Contains(toonOut, "page{") || !strings.Contains(toonOut, "has_more") {
		t.Fatalf("toon output = %q, want TOON table and page metadata", toonOut)
	}

	promptOut, _, err := executeRootCommand(
		t,
		h.deps,
		"session",
		"prompt",
		created.ID,
		"hello __usage__",
		"-o",
		"json",
	)
	if err != nil {
		t.Fatalf("session prompt error = %v", err)
	}
	var promptEvents []AgentEventRecord
	if err := json.Unmarshal([]byte(promptOut), &promptEvents); err != nil {
		t.Fatalf("json.Unmarshal(prompt) error = %v", err)
	}
	if len(promptEvents) < 2 {
		t.Fatalf("prompt events = %d, want at least 2", len(promptEvents))
	}

	usageOut := mustExecuteRoot(t, h.deps, "session", "usage", created.ID, "-o", "json")
	var usage SessionUsageRecord
	if err := json.Unmarshal([]byte(usageOut), &usage); err != nil {
		t.Fatalf("json.Unmarshal(session usage) error = %v", err)
	}
	if usage.TotalTokens == nil || *usage.TotalTokens != 15 ||
		usage.CostStatus != "unknown" || usage.CostSource != "none" {
		t.Fatalf("session usage = %#v, want 15 tokens with unknown/none provenance", usage)
	}

	eventsOut, _, err := executeRootCommand(t, h.deps, "session", "events", created.ID, "-o", "json")
	if err != nil {
		t.Fatalf("session events error = %v", err)
	}
	var events []SessionEventRecord
	if err := json.Unmarshal([]byte(eventsOut), &events); err != nil {
		t.Fatalf("json.Unmarshal(events) error = %v", err)
	}
	if len(events) < 2 {
		t.Fatalf("session events = %d, want at least 2", len(events))
	}

	stopOut := stopIntegrationSessionAndRead(t, h.deps, created.ID)
	var stopped SessionRecord
	if err := json.Unmarshal([]byte(stopOut), &stopped); err != nil {
		t.Fatalf("json.Unmarshal(stop) error = %v", err)
	}
	if stopped.State != session.StateStopped {
		t.Fatalf("stopped.State = %q, want %q", stopped.State, session.StateStopped)
	}

	daemonStopOut, _, err := executeRootCommand(t, h.deps, "daemon", "stop", "-o", "json")
	if err != nil {
		t.Fatalf("daemon stop error = %v", err)
	}
	var daemonStopped DaemonStatus
	if err := json.Unmarshal([]byte(daemonStopOut), &daemonStopped); err != nil {
		t.Fatalf("json.Unmarshal(daemon stop) error = %v", err)
	}
	if daemonStopped.Status != "stopped" {
		t.Fatalf("daemon stop status = %q, want %q", daemonStopped.Status, "stopped")
	}

	if err := h.runner.waitForExit(); err != nil {
		t.Fatalf("waitForExit() error = %v", err)
	}
}

func TestTerminalAgentCommandBodiesShouldMatchHTTPClientContracts(t *testing.T) { // IT-027, IT-034, IT-037
	client := &terminalAgentCommandClient{DaemonClient: newDefaultProfileTestClient(&stubClient{})}
	deps := newTestDeps(t, client)
	testCases := []struct {
		name     string
		command  *cobra.Command
		args     []string
		input    string
		contains string
	}{
		{
			"exec",
			newTerminalExecCommand(deps),
			[]string{
				"exec", "--workspace", "workspace-a", "--yield", "250ms",
				"--worktree", "wt-ready", "printf", "ok",
			},
			"",
			"ok",
		},
		{
			"signal",
			newTerminalSignalCommand(deps),
			[]string{"signal", "--workspace", "workspace-a", "--signal", "TERM", "term-a"},
			"",
			"SIGTERM delivered",
		},
		{
			"input requests",
			newTerminalInputRequestsCommand(deps),
			[]string{"input-requests", "--workspace", "workspace-a", "--all-profiles"},
			"",
			"input-a",
		},
		{
			"respond reject",
			newTerminalRespondCommand(deps),
			[]string{"respond", "--workspace", "workspace-a", "--request", "input-a", "--reject", "term-a"},
			"",
			"Rejected",
		},
		{
			"journal",
			newTerminalJournalCommand(deps),
			[]string{"journal", "--workspace", "workspace-a", "--all-profiles", "--limit", "25"},
			"",
			"No terminal commands matched",
		},
		{
			"record",
			newTerminalRecordCommand(deps),
			[]string{"record", "start", "--workspace", "workspace-a", "term-a"},
			"",
			"recording-a",
		},
		{
			"quote",
			newTerminalQuoteCommand(deps),
			[]string{"quote", "--workspace", "workspace-a", "--lines", "1-2", "term-a"},
			"",
			`<terminal_context terminal="term-a" lines="1-2">`,
		},
	}
	for _, testCase := range testCases {
		t.Run("Should execute "+testCase.name, func(t *testing.T) {
			root := newRootCommand(deps)
			terminalCommand := newTerminalCommand(deps)
			root.AddCommand(terminalCommand)
			terminalCommand.AddCommand(testCase.command)
			var stdout, stderr bytes.Buffer
			root.SetOut(&stdout)
			root.SetErr(&stderr)
			root.SetIn(strings.NewReader(testCase.input))
			root.SetArgs(append([]string{"terminal"}, testCase.args...))
			if err := root.ExecuteContext(t.Context()); err != nil {
				t.Fatalf("ExecuteContext() error = %v; stderr=%s", err, stderr.String())
			}
			if !strings.Contains(stdout.String(), testCase.contains) {
				t.Fatalf("stdout = %q, want %q", stdout.String(), testCase.contains)
			}
		})
	}
	t.Run("Should preserve the input-request code for a structured local failure", func(t *testing.T) {
		wasAllProfiles := client.inputAllProfiles
		client.noInputRequests = true
		exitCode, stdout, stderr := executeRootCommandWithExit(
			t,
			deps,
			"terminal",
			"respond",
			"--workspace",
			"workspace-a",
			"-o",
			"json",
			"term-a",
		)
		client.noInputRequests = false
		client.inputAllProfiles = wasAllProfiles
		if exitCode != 1 || stdout != "" {
			t.Fatalf("missing input request exit/stdout = %d/%q, want 1/empty", exitCode, stdout)
		}
		var payload contract.TerminalErrorResponse
		if err := json.Unmarshal([]byte(stderr), &payload); err != nil {
			t.Fatalf("json.Unmarshal(missing input request) error = %v; stderr=%s", err, stderr)
		}
		if payload.Error.Code != "input_request_not_found" {
			t.Fatalf("missing input request code = %q", payload.Error.Code)
		}
	})
	if client.exec.Workspace != "workspace-a" || client.exec.Request.YieldMs != 250 ||
		client.exec.Request.Worktree != "wt-ready" ||
		client.signal != "TERM" || !client.inputAllProfiles || !client.journalAllProfiles ||
		client.journal.Limit != 25 || client.rejected != "input-a" || client.recordAction != "start" ||
		client.readOptions.FromLine != 0 || client.readOptions.ToLine != 2 {
		t.Fatalf("terminal command calls = %#v", client)
	}
}

func TestTerminalAttachCommand(t *testing.T) {
	t.Parallel()
	t.Run("Should attach with shared writable input by default", func(t *testing.T) {
		t.Parallel()
		client := &terminalAgentCommandClient{
			DaemonClient: newDefaultProfileTestClient(&stubClient{}),
			terminal: contract.TerminalInfoPayload{
				ID:    "term-running",
				State: terminalStateRunning,
			},
		}
		deps := newTestDeps(t, client)
		stdout, _, err := executeRootCommand(
			t,
			deps,
			"terminal",
			"attach",
			"term-running",
			"--workspace",
			"workspace-a",
		)
		if err != nil {
			t.Fatalf("terminal attach error = %v", err)
		}
		if client.attaches != 1 {
			t.Fatalf("AttachTerminal() calls = %d, want one", client.attaches)
		}
		if client.attachOptions.Mode != terminalStreamModeWrite ||
			client.attachOptions.Flow != terminalStreamFlowAck {
			t.Fatalf("attach options = %#v, want shared write/ack", client.attachOptions)
		}
		if !strings.Contains(stdout, "shared input is active") {
			t.Fatalf("stdout = %q, want shared input banner", stdout)
		}
	})

	t.Run("Should report the exited terminal code and cause before opening a stream", func(t *testing.T) {
		t.Parallel()
		signal := contract.TerminalSignal(terminalpkg.SignalHUP)
		client := &terminalAgentCommandClient{
			DaemonClient: newDefaultProfileTestClient(&stubClient{}),
			terminal: contract.TerminalInfoPayload{
				ID:    "term-ended",
				State: "exited",
				Exit:  &contract.TerminalExitPayload{Cause: "signaled", Signal: &signal},
			},
		}
		deps := newTestDeps(t, client)
		exitCode, _, stderr := executeRootCommandWithExit(
			t,
			deps,
			"terminal",
			"attach",
			"term-ended",
			"--workspace",
			"workspace-a",
		)
		if exitCode != apiStatusExitCode(http.StatusConflict) {
			t.Fatalf("exit code = %d, want conflict exit code", exitCode)
		}
		for _, fragment := range []string{"terminal_exited", "term-ended", "signaled HUP"} {
			if !strings.Contains(stderr, fragment) {
				t.Fatalf("stderr = %q, want %q", stderr, fragment)
			}
		}
		if client.attaches != 0 {
			t.Fatalf("AttachTerminal() calls = %d, want zero", client.attaches)
		}
	})
}

func TestUninstallRegisteredWorktrees(t *testing.T) {
	t.Parallel()
	t.Run("Should protect a registered checkout outside the configured worktree roots", func(t *testing.T) {
		t.Parallel()
		deps, home, path := newPurgeCheckout(t, filepath.Join("custom", "draft"))
		db, err := globaldb.OpenGlobalDB(t.Context(), home.DatabaseFile)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		ws := workspacepkg.Workspace{ID: "ws-project", RootDir: t.TempDir(), Name: "project"}
		if err := db.InsertWorkspace(t.Context(), ws); err != nil {
			t.Fatal(err)
		}
		at := time.Now().UTC()
		if err := db.Worktrees.Insert(t.Context(), worktree.Worktree{
			ID: "wt-draft", ProfileID: store.DefaultProfileID, WorkspaceID: ws.ID, Name: "draft",
			Path: path, State: worktree.StateReady, Origin: worktree.OriginManual, SetupState: worktree.SetupNone,
			CreatedAt: at, UpdatedAt: at,
		}); err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(path, "private.txt")
		writeFile(t, file, "draft")
		_, _, err = executeRootCommand(t, deps, "uninstall", "--purge", "--force")
		assertErrorContains(t, err, "draft")
		if data, err := os.ReadFile(file); err != nil || string(data) != "draft" {
			t.Fatalf("custom worktree = %q, %v", data, err)
		}
	})
}

func TestConfigOfflineProfile(t *testing.T) {
	t.Parallel()
	t.Run("Should write only the remembered profile with a stopped daemon", func(t *testing.T) {
		t.Parallel()
		deps, home := newStoppedDaemonTestDeps(t)
		profiles := newToolIntegrationProfiles(t, home)
		chosen, err := profiles.Create(
			t.Context(),
			profilepkg.CreateInput{Name: "marketing", Color: "#E8572A", Icon: "megaphone"},
		)
		if err != nil {
			t.Fatal(err)
		}
		if err := profiles.PutSelection(
			t.Context(),
			profilepkg.Selection{Lens: profilepkg.SelectionLensGlobal, ProfileID: chosen.ID},
		); err != nil {
			t.Fatal(err)
		}
		if _, _, err := executeRootCommand(t, deps, "config", "set", "defaults.provider", "codex"); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(home.ProfilesDir, "marketing", "config.toml"))
		if err != nil || !strings.Contains(string(data), "codex") {
			t.Fatalf("profile file = %q, %v", data, err)
		}
		if data, err := os.ReadFile(
			home.ConfigFile,
		); err != nil && !errors.Is(err, os.ErrNotExist) ||
			strings.Contains(string(data), "codex") {
			t.Fatalf("global file = %q, %v", data, err)
		}
		for _, setting := range [][2]string{{"desktop.close_behavior", "tray"}, {"daemon.keep_awake", "working"}} {
			_, _, err := executeRootCommand(t, deps, "config", "set", "--scope", "user", setting[0], setting[1])
			if err != nil {
				t.Fatal(err)
			}
		}
		cfg, err := compozyconfig.LoadGlobalConfig(home)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Desktop.CloseBehavior != "tray" || cfg.Daemon.KeepAwake != "working" {
			t.Fatalf("user preferences = %q, %q", cfg.Desktop.CloseBehavior, cfg.Daemon.KeepAwake)
		}
		after, err := os.ReadFile(filepath.Join(home.ProfilesDir, "marketing", "config.toml"))
		if err != nil || !bytes.Equal(after, data) {
			t.Fatalf("user settings changed the remembered profile: %q, %v", after, err)
		}
	})
}

func TestTerminalCLIJSONShouldMatchHTTPAcrossProfileSelectors(t *testing.T) { // IT-020
	t.Parallel()

	fixed := time.Date(2026, time.August, 25, 12, 30, 0, 0, time.UTC)
	exitCode := 7
	exitSignal := contract.TerminalSignal("TERM")
	next := "journal-next"
	terminalID := contract.TerminalID("term-a")
	terminalPayload := contract.TerminalInfoPayload{
		ID:           terminalID,
		WorkspaceID:  "workspace-a",
		ProfileID:    "profile-work",
		ProfileName:  "work",
		Title:        "Build",
		Shell:        "/bin/zsh",
		Cwd:          "/workspace",
		Mode:         contract.TerminalMode(terminalpkg.ModePTY),
		State:        "exited",
		Viewers:      2,
		BoundRun:     &contract.TerminalRunPayload{SessionID: "session-a", RunID: "run-a", Generation: 7},
		Capabilities: contract.TerminalCapabilitiesPayload{Interactive: true},
		CreatedAt:    fixed,
		Exit: &contract.TerminalExitPayload{
			BackgroundProcessesStopped: true,
			Cause:                      "signal",
			Code:                       &exitCode,
			Signal:                     &exitSignal,
			At:                         fixed.Add(time.Minute),
		},
	}
	ended := terminalPayload
	ended.ID, ended.Run, ended.Exit = "term-ended", 7, nil
	ended.Ended = &contract.TerminalEndedPayload{Reason: "daemon_restarted", At: fixed, CanRunAgain: true}
	successor := ended
	successor.Run, successor.State, successor.Ended = 8, "running", nil
	journalPayload := contract.TerminalJournalResponse{
		Entries: []contract.TerminalCommandRowPayload{
			{
				ID:          "command-a",
				TerminalID:  &terminalID,
				ProfileID:   "profile-work",
				ProfileName: "work",
				Actor: contract.TerminalCommandActorPayload{
					Kind: contract.TerminalActorKind(terminalpkg.ActorKindAgent),
					ID:   "atlas",
				},
				Command:     "make gate",
				Cwd:         "/workspace",
				StartedAt:   fixed,
				ExitCode:    &exitCode,
				ExitCause:   "exit",
				DetectedBy:  "marker",
				Approval:    "allowed",
				OutputBytes: 2048,
			},
		},
		Next: &next,
	}

	var requestMu sync.Mutex
	terminalRequests := make([]string, 0, 8)
	server := httptest.NewTLSServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		path := request.URL.Path
		switch {
		case request.Method == http.MethodGet && path == "/api/profiles":
			writeRemoteCLIJSON(writer, http.StatusOK, []contract.Profile{
				{ID: "profile-default", Name: "default", State: "active"},
				{ID: "profile-work", Name: "work", State: "active"},
				{ID: "profile-archived", Name: "archived", State: "archived"},
			})
		case request.Method == http.MethodGet && path == "/api/profiles/selection":
			writeRemoteCLIJSON(writer, http.StatusOK, []contract.ProfileSelection{})
		case request.Method == http.MethodGet && path == "/api/workspaces/workspace-a":
			writeRemoteCLIJSON(writer, http.StatusOK, WorkspaceDetailRecord{Workspace: WorkspaceRecord{
				ID: "workspace-a", Name: "workspace-a", RootDir: "/workspace", CreatedAt: fixed, UpdatedAt: fixed,
			}})
		case request.Method == http.MethodGet && path == "/api/workspaces":
			writeRemoteCLIJSON(writer, http.StatusOK, map[string][]WorkspaceRecord{
				"workspaces": {{ID: "workspace-a", Name: "workspace-a", RootDir: "/workspace"}},
			})
		case request.Method == http.MethodGet &&
			(path == "/api/workspaces/workspace-a/terminals" || path == "/api/terminals"):
			requestMu.Lock()
			terminalRequests = append(terminalRequests, path+"?"+request.URL.Query().Encode())
			requestMu.Unlock()
			writeRemoteCLIJSON(
				writer,
				http.StatusOK,
				contract.TerminalListResponse{Terminals: []contract.TerminalInfoPayload{terminalPayload}},
			)
		case request.Method == http.MethodGet && path == "/api/workspaces/workspace-a/terminals/term-ended":
			if request.URL.Query().Get("include_run") != "true" || request.URL.Query().Get("profile") != "work" {
				t.Errorf("run lookup did not select the terminal profile and run: %s", request.URL)
			}
			writeRemoteCLIJSON(writer, http.StatusOK, contract.TerminalResponse{Terminal: ended})
		case request.Method == http.MethodPost && path == "/api/workspaces/workspace-a/terminals/term-ended/run-again":
			var input contract.TerminalRunAgainRequest
			if err := json.NewDecoder(request.Body).Decode(&input); err != nil || input.Run != ended.Run {
				t.Errorf("run again request = %+v, error = %v", input, err)
			}
			requestMu.Lock()
			terminalRequests = append(terminalRequests, path+"?"+request.URL.Query().Encode())
			requestMu.Unlock()
			writeRemoteCLIJSON(writer, http.StatusOK, contract.TerminalResponse{Terminal: successor})
		case request.Method == http.MethodGet && path == "/api/workspaces/workspace-a/terminals/term-a":
			requestMu.Lock()
			terminalRequests = append(terminalRequests, path+"?"+request.URL.Query().Encode())
			requestMu.Unlock()
			writeRemoteCLIJSON(writer, http.StatusOK, contract.TerminalResponse{Terminal: terminalPayload})
		case request.Method == http.MethodDelete && path == "/api/workspaces/workspace-a/terminals/term-a":
			if request.URL.Query().Get("include_cleanup") != "true" {
				t.Errorf("terminal kill did not request cleanup details: %s", request.URL)
			}
			writeRemoteCLIJSON(writer, http.StatusOK, contract.TerminalExitResponse{Exit: terminalPayload.Exit})
		case request.Method == http.MethodGet && path == "/api/workspaces/workspace-a/terminals/journal":
			requestMu.Lock()
			terminalRequests = append(terminalRequests, path+"?"+request.URL.Query().Encode())
			requestMu.Unlock()
			writeRemoteCLIJSON(writer, http.StatusOK, journalPayload)
		default:
			writeRemoteCLIJSON(writer, http.StatusNotFound, contract.ErrorPayload{Error: "not found"})
		}
	}))
	t.Cleanup(server.Close)

	client, err := NewClient(LocalClientTarget("/tmp/compozy-terminal-parity.sock"))
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	concrete := client.(*daemonClient)
	concrete.httpClient.Transport = redirectRoundTripper(server)
	concrete.streamClient.Transport = redirectRoundTripper(server)
	deps := newTestDeps(t, concrete)

	testCases := []struct {
		name        string
		args        []string
		wantPayload any
		wantRequest string
	}{
		{
			name:        "list across projects and profiles",
			args:        []string{"terminal", "list", "--all-workspaces", "--all-profiles", "-o", "json"},
			wantPayload: contract.TerminalListResponse{Terminals: []contract.TerminalInfoPayload{terminalPayload}},
			wantRequest: "/api/terminals?all_profiles=true&all_workspaces=true&include_cleanup=true&include_context=true&include_run=true",
		},
		{
			name:        "list with the default profile",
			args:        []string{"terminal", "list", "--workspace", "workspace-a", "-o", "json"},
			wantPayload: contract.TerminalListResponse{Terminals: []contract.TerminalInfoPayload{terminalPayload}},
			wantRequest: "/api/workspaces/workspace-a/terminals?include_cleanup=true&include_context=true&include_run=true&profile=default",
		},
		{
			name:        "list with an explicit profile",
			args:        []string{"terminal", "list", "--workspace", "workspace-a", "--profile", "work", "-o", "json"},
			wantPayload: contract.TerminalListResponse{Terminals: []contract.TerminalInfoPayload{terminalPayload}},
			wantRequest: "/api/workspaces/workspace-a/terminals?include_cleanup=true&include_context=true&include_run=true&profile=work",
		},
		{
			name:        "list across profiles",
			args:        []string{"terminal", "list", "--workspace", "workspace-a", "--all-profiles", "-o", "json"},
			wantPayload: contract.TerminalListResponse{Terminals: []contract.TerminalInfoPayload{terminalPayload}},
			wantRequest: "/api/workspaces/workspace-a/terminals?all_profiles=true&include_cleanup=true&include_context=true&include_run=true",
		},
		{
			name:        "get with the default profile",
			args:        []string{"terminal", "get", "--workspace", "workspace-a", "term-a", "-o", "json"},
			wantPayload: contract.TerminalResponse{Terminal: terminalPayload},
			wantRequest: "/api/workspaces/workspace-a/terminals/term-a?include_cleanup=true&include_context=true&include_run=true&profile=default",
		},
		{
			name: "get with an explicit profile",
			args: []string{
				"terminal",
				"get",
				"--workspace",
				"workspace-a",
				"--profile",
				"work",
				"term-a",
				"-o",
				"json",
			},
			wantPayload: contract.TerminalResponse{Terminal: terminalPayload},
			wantRequest: "/api/workspaces/workspace-a/terminals/term-a?include_cleanup=true&include_context=true&include_run=true&profile=work",
		},
		{
			name: "run again with the current run and profile",
			args: []string{
				"terminal",
				"run-again",
				"term-ended",
				"--workspace",
				"workspace-a",
				"--profile",
				"work",
				"-o",
				"json",
			},
			wantPayload: contract.TerminalResponse{Terminal: successor},
			wantRequest: "/api/workspaces/workspace-a/terminals/term-ended/run-again?profile=work",
		},
		{
			name:        "journal with the default profile",
			args:        []string{"terminal", "journal", "--workspace", "workspace-a", "-o", "json"},
			wantPayload: journalPayload,
			wantRequest: "/api/workspaces/workspace-a/terminals/journal?limit=50&profile=default",
		},
		{
			name: "journal with an explicit profile",
			args: []string{
				"terminal",
				"journal",
				"--workspace",
				"workspace-a",
				"--profile",
				"work",
				"-o",
				"json",
			},
			wantPayload: journalPayload,
			wantRequest: "/api/workspaces/workspace-a/terminals/journal?limit=50&profile=work",
		},
		{
			name: "journal with an archived profile",
			args: []string{
				"terminal",
				"journal",
				"--workspace",
				"workspace-a",
				"--profile",
				"archived",
				"-o",
				"json",
			},
			wantPayload: journalPayload,
			wantRequest: "/api/workspaces/workspace-a/terminals/journal?limit=50&profile=archived",
		},
		{
			name:        "journal across profiles",
			args:        []string{"terminal", "journal", "--workspace", "workspace-a", "--all-profiles", "-o", "json"},
			wantPayload: journalPayload,
			wantRequest: "/api/workspaces/workspace-a/terminals/journal?all_profiles=true&limit=50",
		},
	}
	for _, testCase := range testCases {
		t.Run("Should preserve HTTP parity for "+testCase.name, func(t *testing.T) {
			stdout, stderr, commandErr := executeRootCommand(t, deps, testCase.args...)
			if commandErr != nil {
				t.Fatalf("executeRootCommand() error = %v; stderr=%s", commandErr, stderr)
			}
			assertTerminalJSONParity(t, stdout, testCase.wantPayload)
			requestMu.Lock()
			gotRequest := terminalRequests[len(terminalRequests)-1]
			requestMu.Unlock()
			if gotRequest != testCase.wantRequest {
				t.Fatalf("terminal request = %q, want %q", gotRequest, testCase.wantRequest)
			}
		})
	}

	t.Run("Should preserve the cleanup outcome, signal and code of a terminal kill", func(t *testing.T) {
		stdout, stderr, err := executeRootCommand(
			t, deps, "terminal", "kill", "term-a", "--workspace", "workspace-a", "--profile", "work", "-o", "json",
		)
		if err != nil {
			t.Fatalf("terminal kill returned %v, stderr=%s", err, stderr)
		}
		var response contract.TerminalExitResponse
		if err := json.Unmarshal(
			[]byte(stdout),
			&response,
		); err != nil ||
			!reflect.DeepEqual(response.Exit, terminalPayload.Exit) {
			t.Fatalf("terminal kill returned %s, error = %v, want %+v", stdout, err, terminalPayload.Exit)
		}
	})

	t.Run("Should reject conflicting read selectors with structured JSON", func(t *testing.T) {
		exit, stdout, stderr := executeRootCommandWithExit(
			t,
			deps,
			"terminal",
			"list",
			"--workspace",
			"workspace-a",
			"--profile",
			"work",
			"--all-profiles",
			"-o",
			"json",
		)
		if exit != 1 || stdout != "" {
			t.Fatalf("conflicting selectors exit = %d, stdout = %q; want exit 1 and empty stdout", exit, stdout)
		}
		var payload contract.ProfileErrorPayload
		if err := json.Unmarshal([]byte(stderr), &payload); err != nil {
			t.Fatalf("json.Unmarshal(conflict) error = %v; stderr=%s", err, stderr)
		}
		if payload.Error.Code != "profile_selection_conflict" {
			t.Fatalf("conflict code = %q, want profile_selection_conflict", payload.Error.Code)
		}
	})

	t.Run("Should reject aggregate mutation selectors with structured JSON", func(t *testing.T) {
		exit, stdout, stderr := executeRootCommandWithExit(
			t, deps, "terminal", "open", "--workspace", "workspace-a", "--all-profiles", "--detach", "-o", "json",
		)
		if exit != 1 || stdout != "" {
			t.Fatalf("aggregate mutation exit = %d, stdout = %q; want exit 1 and empty stdout", exit, stdout)
		}
		var payload map[string]any
		if err := json.Unmarshal([]byte(stderr), &payload); err != nil {
			t.Fatalf("json.Unmarshal(aggregate mutation) error = %v; stderr=%s", err, stderr)
		}
		if _, ok := payload[clientErrorKey]; !ok {
			t.Fatalf("aggregate mutation error = %#v, want %q field", payload, clientErrorKey)
		}
	})

	t.Run("Should reject an archived profile for terminal mutations", func(t *testing.T) {
		exit, stdout, stderr := executeRootCommandWithExit(
			t,
			deps,
			"terminal",
			"open",
			"--workspace",
			"workspace-a",
			"--profile",
			"archived",
			"--detach",
			"-o",
			"json",
		)
		if exit != 1 || stdout != "" {
			t.Fatalf("archived mutation exit = %d, stdout = %q; want exit 1 and empty stdout", exit, stdout)
		}
		var payload contract.ProfileErrorPayload
		if err := json.Unmarshal([]byte(stderr), &payload); err != nil {
			t.Fatalf("json.Unmarshal(archived mutation) error = %v; stderr=%s", err, stderr)
		}
		if payload.Error.Code != "profile_archived" {
			t.Fatalf("archived mutation code = %q, want profile_archived", payload.Error.Code)
		}
	})
}

func TestTerminalAgentHTTPClientShouldHonorBoundaryContract(t *testing.T) {
	const (
		workspaceID = "workspace /a"
		terminalID  = "term /a"
		requestID   = "request /a"
		profileName = "work profile"
		basePath    = "/api/workspaces/workspace%20%2Fa/terminals"
	)
	exitCode := 0
	terminalIDPayload := contract.TerminalID(terminalID)
	requestedAt := time.Date(2026, time.August, 25, 12, 0, 0, 0, time.UTC)
	resolvedAt := requestedAt.Add(time.Minute)
	testCases := []struct {
		name     string
		method   string
		path     string
		query    string
		body     string
		status   int
		response string
		wantErr  string
		invoke   func(context.Context, *daemonClient) error
	}{
		{
			name:   "Should accept a completed terminal exec response without terminal ownership",
			method: http.MethodPost,
			path:   basePath + "/exec",
			query:  "include_cleanup=true&profile=work+profile",
			body:   `{"command":"printf","args":["%s","ok"],"cwd":"sub dir","env":{"MODE":"test"},"yield_ms":250,"visible":true,"output":{"max_bytes":1024,"strategy":"head_tail","grep":"warn"}}`,
			status: http.StatusOK,
			response: string(mustJSON(t, contract.TerminalExecResponse{
				ExitCode: &exitCode, Output: "ok", Untrusted: true, DurationMs: 12,
				CommandID: "command-a", BackgroundCleanupFailed: true,
			})),
			invoke: func(ctx context.Context, client *daemonClient) error {
				result, err := client.ExecTerminal(ctx, workspaceID, TerminalExecRequest{
					Command: "printf", Args: []string{"%s", "ok"}, Cwd: "sub dir",
					Env: map[string]string{"MODE": "test"}, YieldMs: 250, Visible: true,
					Output: terminalpkg.OutputShape{MaxBytes: 1024, Strategy: "head_tail", Grep: "warn"},
				})
				if err == nil && (result.CommandID != "command-a" || result.Output != "ok" ||
					result.ExitCode == nil || *result.ExitCode != exitCode || result.DurationMs != 12 ||
					result.TerminalID != nil || result.StillRunning || !result.Untrusted ||
					!result.BackgroundCleanupFailed || result.BackgroundProcessesStopped) {
					return fmt.Errorf("exec result = %#v, want complete command-a response", result)
				}
				return err
			},
		},
		{
			name:   "Should require terminal ownership for a running terminal exec response",
			method: http.MethodPost,
			path:   basePath + "/exec",
			query:  "include_cleanup=true&profile=work+profile",
			body:   `{"command":"sleep","args":["30"],"yield_ms":250,"visible":true}`,
			status: http.StatusAccepted,
			response: string(mustJSON(t, contract.TerminalExecResponse{
				CommandID: "command-running", TerminalID: &terminalIDPayload, StillRunning: true,
			})),
			invoke: func(ctx context.Context, client *daemonClient) error {
				result, err := client.ExecTerminal(ctx, workspaceID, TerminalExecRequest{
					Command: "sleep", Args: []string{"30"}, YieldMs: 250, Visible: true,
				})
				if err == nil && (result.CommandID != "command-running" || result.TerminalID == nil ||
					string(*result.TerminalID) != terminalID || !result.StillRunning) {
					return fmt.Errorf("exec result = %#v, want running command with terminal ownership", result)
				}
				return err
			},
		},
		{
			name:   "Should reject a running terminal exec response without terminal ownership",
			method: http.MethodPost,
			path:   basePath + "/exec",
			query:  "include_cleanup=true&profile=work+profile",
			body:   `{"command":"sleep","args":["30"],"yield_ms":250,"visible":true}`,
			status: http.StatusAccepted,
			response: string(mustJSON(t, contract.TerminalExecResponse{
				CommandID: "command-running", StillRunning: true,
			})),
			wantErr: "missing terminal_id for a running command",
			invoke: func(ctx context.Context, client *daemonClient) error {
				_, err := client.ExecTerminal(ctx, workspaceID, TerminalExecRequest{
					Command: "sleep", Args: []string{"30"}, YieldMs: 250, Visible: true,
				})
				return err
			},
		},
		{
			name:   "Should open a terminal for the named session",
			method: http.MethodPost,
			path:   basePath,
			query:  "include_cleanup=true&include_context=true&include_run=true&profile=work+profile&session_id=sess-child",
			body:   `{"shell":"zsh"}`,
			status: http.StatusCreated,
			response: string(mustJSON(t, contract.TerminalResponse{Terminal: contract.TerminalInfoPayload{
				ID: terminalIDPayload,
				Owner: &contract.TerminalOwnerPayload{
					SessionID: "sess-child", HomeSessionID: "sess-root", OpenedBy: "human",
				},
			}})),
			invoke: func(ctx context.Context, client *daemonClient) error {
				terminal, err := client.CreateTerminal(
					ctx, workspaceID, " sess-child ", TerminalCreateRequest{Shell: "zsh"},
				)
				if err == nil && (terminal.Owner == nil || terminal.Owner.SessionID != "sess-child" ||
					terminal.Owner.HomeSessionID != "sess-root") {
					return fmt.Errorf("terminal owner = %#v, want sess-child under sess-root", terminal.Owner)
				}
				return err
			},
		},
		{
			name:   "Should encode terminal read scope and filters",
			method: http.MethodGet, path: basePath + "/term%20%2Fa/read",
			query: "from=2&grep=fail+%2Fnow&include_context=true&include_run=true&max_bytes=2048&profile=work+profile" +
				"&since_seq=9&to=4&view=lines",
			status: http.StatusOK,
			response: string(mustJSON(t, contract.TerminalReadResponse{
				Content: "screen", Seq: contract.TerminalSequence("9"), Truncated: true, Untrusted: true,
				InputPending: true,
			})),
			invoke: func(ctx context.Context, client *daemonClient) error {
				result, err := client.ReadTerminal(ctx, workspaceID, terminalID, TerminalReadOptions{
					View: "lines", MaxBytes: 2048, SinceSeq: 9, FromLine: 2, ToLine: 4, Grep: "fail /now",
				})
				if err == nil && (result.Content != "screen" || result.Seq != 9 || !result.Truncated ||
					result.Busy || !result.Untrusted || !result.InputPending) {
					return fmt.Errorf("read result = %#v, want complete screen response", result)
				}
				return err
			},
		},
		{
			name:   "Should dismiss only the ended run and report the recorded cause",
			method: http.MethodDelete,
			path:   basePath + "/term%20%2Fa/record",
			query:  "profile=work+profile&run=2",
			status: http.StatusNoContent,
			invoke: func(ctx context.Context, client *daemonClient) error {
				exit, err := client.DeleteTerminal(ctx, workspaceID, terminalID, "HUP")
				if err == nil && (exit.Cause != "daemon_restarted" || !exit.At.Equal(requestedAt) || exit.Code != nil) {
					return fmt.Errorf("dismissed terminal: %+v", exit)
				}
				return err
			},
		},
		{
			name:   "Should send terminal signal to the escaped resource",
			method: http.MethodPost, path: basePath + "/term%20%2Fa/signal", query: "profile=work+profile",
			body: `{"signal":"TERM","run":2}`, status: http.StatusNoContent,
			invoke: func(ctx context.Context, client *daemonClient) error {
				return client.SignalTerminal(ctx, workspaceID, terminalID, "TERM")
			},
		},
		{
			name:   "Should list scoped terminal input requests",
			method: http.MethodGet, path: basePath + "/input-requests",
			query: "include_context=true&profile=work+profile&terminal_id=term+%2Fa", status: http.StatusOK,
			response: string(mustJSON(t, contract.TerminalInputRequestsResponse{
				Pending: []contract.TerminalPendingInputRequest{{
					ID: requestID, TerminalID: terminalIDPayload, WorkspaceID: workspaceID,
					ProfileID: "profile-a", ProfileName: profileName, Reason: "password",
					PromptExcerpt: "Password:", Redacted: true, RequestedAt: requestedAt,
					Requester: contract.TerminalInputActorPayload{Kind: "agent", ID: "agent-a"},
					Source:    contract.TerminalInputSourceDetected, ExpiresAt: &resolvedAt,
					SessionID: "sess-child", HomeSessionID: "sess-root",
				}},
				Resolved: []contract.TerminalResolvedInputRequest{{
					ID: "resolved-a", TerminalID: terminalIDPayload, WorkspaceID: workspaceID,
					ProfileID: "profile-a", ProfileName: profileName,
					Requester:  contract.TerminalInputActorPayload{Kind: "agent", ID: "agent-a"},
					Outcome:    contract.TerminalInputResolutionOutcomeAnswered,
					ResolvedBy: contract.TerminalInputActorPayload{Kind: "human", ID: "operator"},
					Redacted:   true, Length: 4, RequestedAt: requestedAt, ResolvedAt: resolvedAt,
				}},
			})),
			invoke: func(ctx context.Context, client *daemonClient) error {
				requests, err := client.ListTerminalInputRequests(
					ctx,
					workspaceID,
					TerminalInputRequestQuery{TerminalID: terminalID},
				)
				if err == nil && (len(requests.Pending) != 1 || len(requests.Resolved) != 1 ||
					requests.Pending[0].Requester.ID != "agent-a" ||
					requests.Pending[0].Source != terminalpkg.InputSourceDetected ||
					requests.Pending[0].ExpiresAt == nil || !requests.Pending[0].ExpiresAt.Equal(resolvedAt) ||
					requests.Pending[0].SessionID != "sess-child" ||
					requests.Pending[0].HomeSessionID != "sess-root" ||
					requests.Resolved[0].Outcome != terminalpkg.InputResolutionOutcomeAnswered ||
					requests.Resolved[0].Length != 4) {
					return fmt.Errorf("input requests = %#v, want complete pending/resolved response", requests)
				}
				return err
			},
		},

		{
			name:     "Should treat an absent identity endpoint as unsupported",
			method:   http.MethodGet,
			path:     "/api/status/identity",
			query:    "profile=work+profile",
			status:   http.StatusNotFound,
			response: "not found",
			invoke: func(ctx context.Context, client *daemonClient) error {
				supported, err := client.terminalCredentialCapability(ctx)
				if supported {
					return errors.New("unexpected credential support")
				}
				return err
			},
		},
		{
			name:   "Should read credential support from the target identity",
			method: http.MethodGet, path: "/api/status/identity", query: "profile=work+profile", status: http.StatusOK,
			response: "{\"capabilities\":[\"credentials.v1\"]}",
			invoke: func(ctx context.Context, client *daemonClient) error {
				supported, err := client.terminalCredentialCapability(ctx)
				if err == nil && !supported {
					return errors.New("missing credential support")
				}
				return err
			},
		},
		{
			name:   "Should send only the reference to the answer endpoint",
			method: http.MethodPost, path: basePath + "/term%20%2Fa/input-requests/request%20%2Fa/answer",
			query: "profile=work+profile", body: "{\"credential\":{\"ref\":\"op://a/b/c\"}}", status: http.StatusOK,
			response: "{\"delivered\":true,\"redacted\":true}",
			invoke: func(ctx context.Context, client *daemonClient) error {
				return client.answerTerminalCredential(ctx, workspaceID, terminalID, requestID, "op://a/b/c")
			},
		},
		{
			name:   "Should answer an escaped terminal input request",
			method: http.MethodPost, path: basePath + "/term%20%2Fa/input-requests/request%20%2Fa/answer",
			query: "profile=work+profile", body: `{"input":"yes\n"}`, status: http.StatusOK,
			response: `{"delivered_bytes":4,"redacted":true}`,
			invoke: func(ctx context.Context, client *daemonClient) error {
				delivered, redacted, err := client.AnswerTerminalInputRequest(
					ctx, workspaceID, terminalID, requestID, []byte("yes\n"),
				)
				if err == nil && (delivered != 4 || !redacted) {
					return fmt.Errorf("answer result = %d/%t, want 4/true", delivered, redacted)
				}
				return err
			},
		},
		{
			name:   "Should reject an escaped terminal input request",
			method: http.MethodPost, path: basePath + "/term%20%2Fa/input-requests/request%20%2Fa/reject",
			query: "profile=work+profile", body: `{"reason":"unsafe input"}`, status: http.StatusNoContent,
			invoke: func(ctx context.Context, client *daemonClient) error {
				return client.RejectTerminalInputRequest(ctx, workspaceID, terminalID, requestID, "unsafe input")
			},
		},
		{
			name:     "Should encode every terminal journal filter",
			method:   http.MethodGet,
			path:     basePath + "/journal",
			query:    "actor=atlas&cursor=next+page&failed=true&limit=25&profile=work+profile&since=2026-08-25T12%3A00%3A00Z&terminal_id=term+%2Fa",
			status:   http.StatusOK,
			response: `{"entries":[],"next":"next-a"}`,
			invoke: func(ctx context.Context, client *daemonClient) error {
				page, err := client.QueryTerminalJournal(ctx, workspaceID, TerminalJournalQuery{
					Actor: "atlas", Since: "2026-08-25T12:00:00Z", TerminalID: terminalID,
					Failed: true, Limit: 25, Cursor: "next page",
				})
				if err == nil && page.Next != "next-a" {
					return fmt.Errorf("journal next = %q, want next-a", page.Next)
				}
				return err
			},
		},
		{
			name:   "Should control recording on the escaped terminal",
			method: http.MethodPost,
			path:   basePath + "/term%20%2Fa/recording",
			query:  "profile=work+profile",
			body:   `{"action":"start"}`,
			status: http.StatusOK,
			response: string(
				mustJSON(t, contract.TerminalRecordingResponse{Recording: contract.TerminalRecordingPayload{
					ID: "recording-a", State: contract.TerminalRecordingStateRecording, TerminalID: terminalIDPayload,
					ProfileID: "profile-a", Digest: "digest-a", StartedAt: requestedAt, Bytes: 0,
					ExpiresAt: time.Date(2026, time.September, 25, 12, 0, 0, 0, time.UTC),
				}}),
			),
			invoke: func(ctx context.Context, client *daemonClient) error {
				recording, err := client.ControlTerminalRecording(ctx, workspaceID, terminalID, "start")
				if err == nil && (recording.ID != "recording-a" || recording.State != "recording" ||
					string(recording.TerminalID) != terminalID || recording.ProfileID != "profile-a" ||
					recording.Digest != "digest-a") {
					return fmt.Errorf("recording = %#v, want complete recording response", recording)
				}
				return err
			},
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			captured := make(chan terminalAgentHTTPRequest, 1)
			server := httptest.NewTLSServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				if request.Method == http.MethodGet && request.URL.EscapedPath() == basePath+"/term%20%2Fa" {
					if request.URL.Query().Get("include_run") != "true" ||
						request.URL.Query().Get("profile") != profileName {
						t.Errorf("missing run or profile: %s", request.URL)
					}
					info := contract.TerminalInfoPayload{ID: terminalIDPayload, Run: 2}
					if testCase.method == http.MethodDelete {
						info.Ended = &contract.TerminalEndedPayload{Reason: "daemon_restarted", At: requestedAt}
					}
					writeRemoteCLIJSON(writer, http.StatusOK, contract.TerminalResponse{Terminal: info})
					return
				}
				body, err := io.ReadAll(request.Body)
				if err != nil {
					captured <- terminalAgentHTTPRequest{err: err}
					writer.WriteHeader(http.StatusInternalServerError)
					return
				}
				captured <- terminalAgentHTTPRequest{
					method: request.Method, path: request.URL.EscapedPath(),
					query: request.URL.Query().Encode(), body: string(body),
				}
				if testCase.response != "" {
					writer.Header().Set("Content-Type", "application/json")
				}
				writer.WriteHeader(testCase.status)
				if testCase.response != "" {
					if _, err := writer.Write([]byte(testCase.response)); err != nil {
						t.Errorf("write terminal client response error = %v", err)
					}
				}
			}))
			t.Cleanup(server.Close)

			client, err := NewClient(LocalClientTarget("/tmp/compozy-terminal-agent-boundary.sock"))
			if err != nil {
				t.Fatalf("NewClient() error = %v", err)
			}
			concrete := client.(*daemonClient)
			concrete.httpClient.Transport = redirectRoundTripper(server)
			ctx := context.WithValue(
				t.Context(), profileReadSelectionContextKey{}, profileReadSelection{Profile: profileName},
			)
			invokeErr := testCase.invoke(ctx, concrete)
			if testCase.wantErr == "" && invokeErr != nil {
				t.Fatalf("terminal client invocation error = %v", invokeErr)
			}
			if testCase.wantErr != "" && (invokeErr == nil || !strings.Contains(invokeErr.Error(), testCase.wantErr)) {
				t.Fatalf("terminal client invocation error = %v, want containing %q", invokeErr, testCase.wantErr)
			}
			request := <-captured
			if request.err != nil {
				t.Fatalf("capture terminal request error = %v", request.err)
			}
			if request.method != testCase.method || request.path != testCase.path || request.query != testCase.query {
				t.Fatalf(
					"terminal request = %s %s?%s, want %s %s?%s",
					request.method, request.path, request.query, testCase.method, testCase.path, testCase.query,
				)
			}
			assertTerminalRequestJSON(t, request.body, testCase.body)
		})
	}
}

type terminalAgentHTTPRequest struct {
	method string
	path   string
	query  string
	body   string
	err    error
}

func assertTerminalRequestJSON(t *testing.T, got, want string) {
	t.Helper()
	if want == "" {
		if got != "" {
			t.Fatalf("terminal request body = %q, want empty", got)
		}
		return
	}
	var gotJSON any
	if err := json.Unmarshal([]byte(got), &gotJSON); err != nil {
		t.Fatalf("json.Unmarshal(terminal request) error = %v; body=%s", err, got)
	}
	var wantJSON any
	if err := json.Unmarshal([]byte(want), &wantJSON); err != nil {
		t.Fatalf("json.Unmarshal(wanted terminal request) error = %v; body=%s", err, want)
	}
	if !reflect.DeepEqual(gotJSON, wantJSON) {
		t.Fatalf("terminal request JSON = %#v, want %#v", gotJSON, wantJSON)
	}
}

func assertTerminalJSONParity(t *testing.T, stdout string, want any) {
	t.Helper()
	var gotPayload any
	if err := json.Unmarshal([]byte(stdout), &gotPayload); err != nil {
		t.Fatalf("json.Unmarshal(CLI output) error = %v; output=%s", err, stdout)
	}
	wantJSON, err := json.Marshal(want)
	if err != nil {
		t.Fatalf("json.Marshal(HTTP payload) error = %v", err)
	}
	var wantPayload any
	if err := json.Unmarshal(wantJSON, &wantPayload); err != nil {
		t.Fatalf("json.Unmarshal(HTTP payload) error = %v", err)
	}
	if !reflect.DeepEqual(gotPayload, wantPayload) {
		t.Fatalf("CLI JSON = %#v, want HTTP JSON %#v", gotPayload, wantPayload)
	}
}

type terminalAgentCommandClient struct {
	credentialSupport             bool
	capabilityCalls, pendingCalls int
	credentialAnswer              string
	DaemonClient
	terminal      contract.TerminalInfoPayload
	attaches      int
	attachOptions TerminalAttachOptions
	exec          struct {
		Workspace string
		Request   TerminalExecRequest
	}
	signal             string
	inputAllProfiles   bool
	journalAllProfiles bool
	journal            TerminalJournalQuery
	readOptions        TerminalReadOptions
	rejected           string
	recordAction       string
	noInputRequests    bool
}

var errUnexpectedTerminalClientCall = errors.New("unexpected terminal client call")

func (*terminalAgentCommandClient) CreateTerminal(
	context.Context,
	string,
	string,
	TerminalCreateRequest,
) (contract.TerminalInfoPayload, error) {
	return contract.TerminalInfoPayload{}, errUnexpectedTerminalClientCall
}
func (*terminalAgentCommandClient) ListTerminals(
	context.Context,
	string,
) ([]contract.TerminalInfoPayload, error) {
	return nil, errUnexpectedTerminalClientCall
}
func (c *terminalAgentCommandClient) GetTerminal(
	context.Context,
	string,
	string,
) (contract.TerminalInfoPayload, error) {
	return c.terminal, nil
}
func (*terminalAgentCommandClient) DeleteTerminal(context.Context, string, string, string) (TerminalExitRecord, error) {
	return TerminalExitRecord{}, errUnexpectedTerminalClientCall
}

func (c *terminalAgentCommandClient) AttachTerminal(
	_ context.Context,
	_ string,
	_ string,
	options TerminalAttachOptions,
	_ io.Reader,
	_ io.Writer,
) error {
	c.attaches++
	c.attachOptions = options
	return nil
}
func (c *terminalAgentCommandClient) ExecTerminal(
	_ context.Context,
	workspace string,
	request TerminalExecRequest,
) (terminalpkg.ExecResult, error) {
	c.exec.Workspace, c.exec.Request = workspace, request
	return terminalpkg.ExecResult{CommandID: "cmd-a", Output: "ok", Untrusted: true}, nil
}
func (c *terminalAgentCommandClient) ReadTerminal(
	_ context.Context,
	_ string,
	_ string,
	options TerminalReadOptions,
) (terminalpkg.ReadResult, error) {
	c.readOptions = options
	return terminalpkg.ReadResult{Content: "first\nsecond", Untrusted: true}, nil
}
func (c *terminalAgentCommandClient) SignalTerminal(_ context.Context, _, _, signal string) error {
	c.signal = signal
	return nil
}
func (c *terminalAgentCommandClient) ListTerminalInputRequests(
	ctx context.Context,
	_ string,
	_ TerminalInputRequestQuery,
) (TerminalInputRequests, error) {
	selection, ok := ctx.Value(profileReadSelectionContextKey{}).(profileReadSelection)
	c.pendingCalls++
	c.inputAllProfiles = ok && selection.AllProfiles
	if c.noInputRequests {
		return TerminalInputRequests{}, nil
	}
	return TerminalInputRequests{
		Pending: []terminalpkg.PendingInputRequest{{ID: "input-a", TerminalID: "term-a"}},
	}, nil
}
func (*terminalAgentCommandClient) AnswerTerminalInputRequest(
	context.Context,
	string,
	string,
	string,
	[]byte,
) (int, bool, error) {
	return 0, false, errUnexpectedTerminalClientCall
}
func (c *terminalAgentCommandClient) RejectTerminalInputRequest(_ context.Context, _, _, requestID, _ string) error {
	c.rejected = requestID
	return nil
}
func (c *terminalAgentCommandClient) QueryTerminalJournal(
	ctx context.Context,
	_ string,
	query TerminalJournalQuery,
) (terminalpkg.Page, error) {
	selection, ok := ctx.Value(profileReadSelectionContextKey{}).(profileReadSelection)
	c.journalAllProfiles = ok && selection.AllProfiles
	c.journal = query
	return terminalpkg.Page{}, nil
}
func (c *terminalAgentCommandClient) ControlTerminalRecording(
	_ context.Context,
	_, _, action string,
) (terminalpkg.RecordingRef, error) {
	c.recordAction = action
	return terminalpkg.RecordingRef{ID: "recording-a"}, nil
}

func writeRemoteCLIJSON(writer http.ResponseWriter, status int, value any) {
	writer.WriteHeader(status)
	if err := json.NewEncoder(writer).Encode(value); err != nil {
		return
	}
}

func redirectRoundTripper(server *httptest.Server) http.RoundTripper {
	base := server.Client().Transport
	return roundTripperFunc(func(request *http.Request) (*http.Response, error) {
		redirected := request.Clone(request.Context())
		if request.URL.Host == "unix" {
			redirected.Header.Set("X-Compozy-Test-Local", "true")
		}
		redirected.URL.Scheme = "https"
		redirected.URL.Host = strings.TrimPrefix(server.URL, "https://")
		return base.RoundTrip(redirected)
	})
}

func TestCLISessionRemoveAndWorkspaceRemoveIntegration(t *testing.T) {
	t.Parallel()

	t.Run("Should delete session artifacts through daemon routes", func(t *testing.T) {
		t.Parallel()

		h := newIntegrationHarness(t)
		mustExecuteRoot(t, h.deps, "daemon", "start", "-o", "json")

		workspaceOut := mustExecuteRoot(t, h.deps, "workspace", "add", h.workspace, "--name", "alpha", "-o", "json")
		var registered WorkspaceRecord
		if err := json.Unmarshal([]byte(workspaceOut), &registered); err != nil {
			t.Fatalf("json.Unmarshal(workspace add) error = %v", err)
		}
		if registered.ID == "" {
			t.Fatal("workspace add returned empty id")
		}

		active := createIntegrationSession(t, h, "delete-active", "alpha")
		activeDir := filepath.Join(h.homePaths.SessionsDir, active.ID)
		assertPathExists(t, store.SessionDBFile(activeDir))
		removeOut := mustExecuteRoot(t, h.deps, "session", "remove", active.ID, "-o", "json")
		var removed SessionRecord
		if err := json.Unmarshal([]byte(removeOut), &removed); err != nil {
			t.Fatalf("json.Unmarshal(session remove) error = %v", err)
		}
		if removed.ID != active.ID {
			t.Fatalf("removed.ID = %q, want %q", removed.ID, active.ID)
		}
		assertPathMissing(t, activeDir)

		cascade := createIntegrationSession(t, h, "workspace-cascade", "alpha")
		cascadeStopOut := stopIntegrationSessionAndRead(t, h.deps, cascade.ID)
		var stoppedCascade SessionRecord
		if err := json.Unmarshal([]byte(cascadeStopOut), &stoppedCascade); err != nil {
			t.Fatalf("json.Unmarshal(session stop) error = %v", err)
		}
		if stoppedCascade.State != session.StateStopped {
			t.Fatalf("stoppedCascade.State = %q, want %q", stoppedCascade.State, session.StateStopped)
		}
		cascadeDir := filepath.Join(h.homePaths.SessionsDir, cascade.ID)
		assertPathExists(t, store.SessionDBFile(cascadeDir))

		workspaceRemoveOut := mustExecuteRoot(t, h.deps, "workspace", "remove", "alpha", "-o", "json")
		var removedWorkspace WorkspaceRecord
		if err := json.Unmarshal([]byte(workspaceRemoveOut), &removedWorkspace); err != nil {
			t.Fatalf("json.Unmarshal(workspace remove) error = %v", err)
		}
		if removedWorkspace.ID != registered.ID {
			t.Fatalf("removedWorkspace.ID = %q, want %q", removedWorkspace.ID, registered.ID)
		}
		assertPathMissing(t, cascadeDir)

		exitCode, _, stderr := executeRootCommandWithExit(t, h.deps, "session", "status", active.ID, "-o", "json")
		if exitCode == 0 {
			t.Fatalf("session status after remove exit code = 0, want failure; stderr=%s", stderr)
		}
	})
}

func createIntegrationSession(t *testing.T, h integrationHarness, name string, workspace string) SessionRecord {
	t.Helper()

	out := mustExecuteRoot(
		t,
		h.deps,
		"session",
		"new",
		"--agent",
		"coder",
		"--name",
		name,
		"--workspace",
		workspace,
		"-o",
		"json",
	)
	var created SessionRecord
	if err := json.Unmarshal([]byte(out), &created); err != nil {
		t.Fatalf("json.Unmarshal(session new) error = %v", err)
	}
	if created.ID == "" || created.State != session.StateActive {
		t.Fatalf("created session = %#v, want active session with id", created)
	}
	return created
}

func assertPathExists(t *testing.T, path string) {
	t.Helper()

	if _, err := os.Stat(path); err != nil {
		t.Fatalf("Stat(%q) error = %v, want existing path", path, err)
	}
}

func assertPathMissing(t *testing.T, path string) {
	t.Helper()

	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		entries, readErr := os.ReadDir(path)
		entryNames := make([]string, 0, len(entries))
		for _, entry := range entries {
			entryNames = append(entryNames, entry.Name())
		}
		meta, metaErr := store.ReadSessionMeta(store.SessionMetaFile(path))
		t.Fatalf(
			"Stat(%q) error = %v, want os.ErrNotExist; entries=%v read_error=%v meta=%#v meta_error=%v",
			path,
			err,
			entryNames,
			readErr,
			meta,
			metaErr,
		)
	}
}

func TestCLISessionProviderOverrideIntegration(t *testing.T) {
	t.Parallel()

	h := newIntegrationHarness(t)
	h.runner.cfg.Providers["fake-alt"] = compozyconfig.ProviderConfig{Command: "fake-alt-agent"}

	mustExecuteRoot(t, h.deps, "daemon", "start", "-o", "json")
	newOut, _, err := executeRootCommand(
		t,
		h.deps,
		"session",
		"new",
		"--agent",
		"coder",
		"--name",
		"provider-demo",
		"--cwd",
		h.workspace,
		"-o",
		"json",
	)
	if err != nil {
		t.Fatalf("session new --provider error = %v", err)
	}

	var created SessionRecord
	if err := json.Unmarshal([]byte(newOut), &created); err != nil {
		t.Fatalf("json.Unmarshal(session new --provider) error = %v", err)
	}
	if created.Runtime.Effective != nil {
		t.Fatalf("created runtime = %#v, want unbound session", created.Runtime)
	}
	if _, _, err := executeRootCommand(
		t,
		h.deps,
		"session",
		"prompt",
		created.ID,
		"use the alternate provider",
		"--provider",
		"fake-alt",
		"-o",
		"json",
	); err != nil {
		t.Fatalf("session prompt --provider error = %v", err)
	}

	statusOut, _, err := executeRootCommand(t, h.deps, "session", "status", created.ID, "-o", "json")
	if err != nil {
		t.Fatalf("session status error = %v", err)
	}

	var status SessionStatusRecord
	if err := json.Unmarshal([]byte(statusOut), &status); err != nil {
		t.Fatalf("json.Unmarshal(session status) error = %v", err)
	}
	if status.SessionID != created.ID || status.AgentName != "coder" {
		t.Fatalf("status = %#v, want coder session health status", status)
	}

	listOut, _, err := executeRootCommand(t, h.deps, "session", "list", "--all", "-o", "json")
	if err != nil {
		t.Fatalf("session list error = %v", err)
	}

	var listed SessionListPage
	if err := json.Unmarshal([]byte(listOut), &listed); err != nil {
		t.Fatalf("json.Unmarshal(session list) error = %v", err)
	}
	if got, want := len(listed.Sessions), 1; got != want {
		t.Fatalf("len(listed) = %d, want %d", got, want)
	}
	if sessionRuntimeProvider(&listed.Sessions[0]) != "fake-alt" {
		t.Fatalf("listed runtime provider = %q, want fake-alt", sessionRuntimeProvider(&listed.Sessions[0]))
	}

	stopOut := stopIntegrationSessionAndRead(t, h.deps, created.ID)

	var stopped SessionRecord
	if err := json.Unmarshal([]byte(stopOut), &stopped); err != nil {
		t.Fatalf("json.Unmarshal(session stop) error = %v", err)
	}
	if sessionRuntimeProvider(&stopped) != "fake-alt" || stopped.State != session.StateStopped {
		t.Fatalf("stopped = %#v, want stopped fake-alt session", stopped)
	}

	if _, _, err := executeRootCommand(t, h.deps, "session", "resume", created.ID, "-o", "json"); err == nil {
		t.Fatal("session resume stopped provider override error = nil, want attach rejection")
	} else if !strings.Contains(err.Error(), "session not attachable") {
		t.Fatalf("session resume stopped provider override error = %v, want not attachable", err)
	}
}

func TestCLIAgentAuthoredContextIntegration(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve authored context and list persisted checks over CLI and UDS", func(t *testing.T) {
		t.Parallel()

		h := newIntegrationHarness(t)
		mustExecuteRoot(t, h.deps, "daemon", "start", "--json")
		writeWorkspaceAgentDef(t, h.workspace, "coder")
		mustExecuteRoot(t, h.deps, "workspace", "add", h.workspace, "--name", "alpha", "--json")

		soulBodyPath := filepath.Join(t.TempDir(), "SOUL.md")
		soulBody := strings.Join([]string{
			"---",
			`version: "1"`,
			"role: Reviewer",
			"tone:",
			"  - concise",
			"principles:",
			"  - Keep scope tight",
			"---",
			"Review implementation behavior.",
			"",
		}, "\n")
		if err := os.WriteFile(soulBodyPath, []byte(soulBody), 0o600); err != nil {
			t.Fatalf("os.WriteFile(SOUL.md) error = %v", err)
		}

		soulWriteOut, soulWriteStderr, soulWriteErr := executeRootCommand(
			t,
			h.deps,
			"agent",
			"soul",
			"write",
			"coder",
			"--file",
			soulBodyPath,
			"--expected-digest",
			"",
			"--workspace",
			"alpha",
			"--json",
		)
		if soulWriteErr != nil {
			t.Fatalf("agent soul write error = %v; stderr=%s; stdout=%s", soulWriteErr, soulWriteStderr, soulWriteOut)
		}
		var soulMutation AgentSoulMutationRecord
		if err := json.Unmarshal([]byte(soulWriteOut), &soulMutation); err != nil {
			t.Fatalf("json.Unmarshal(agent soul write) error = %v", err)
		}
		if !soulMutation.Soul.Valid || soulMutation.Soul.Digest == "" {
			t.Fatalf("soul mutation = %#v, want valid digest", soulMutation)
		}

		soulInspectOut := mustExecuteRoot(
			t,
			h.deps,
			"agent",
			"soul",
			"inspect",
			"coder",
			"--workspace",
			"alpha",
			"--json",
		)
		var soulInspect AgentSoulRecord
		if err := json.Unmarshal([]byte(soulInspectOut), &soulInspect); err != nil {
			t.Fatalf("json.Unmarshal(agent soul inspect) error = %v", err)
		}
		if soulInspect.Digest != soulMutation.Soul.Digest || strings.Contains(soulInspectOut, h.homePaths.HomeDir) {
			t.Fatalf("soul inspect = %#v, want redacted matching digest", soulInspect)
		}

		heartbeatBodyPath := filepath.Join(t.TempDir(), "HEARTBEAT.md")
		heartbeatBody := strings.Join([]string{
			"---",
			`version: "1"`,
			"enabled: true",
			`summary: "Inspect state before waking work."`,
			"preferences:",
			`  min_interval: "30m"`,
			"context:",
			"  include:",
			"    - self",
			"    - session_health",
			"---",
			"Check session health before requesting work.",
			"",
		}, "\n")
		if err := os.WriteFile(heartbeatBodyPath, []byte(heartbeatBody), 0o600); err != nil {
			t.Fatalf("os.WriteFile(HEARTBEAT.md) error = %v", err)
		}

		heartbeatWriteOut := mustExecuteRoot(
			t,
			h.deps,
			"agent",
			"heartbeat",
			"write",
			"coder",
			"--file",
			heartbeatBodyPath,
			"--if-match",
			"",
			"--workspace",
			"alpha",
			"--json",
		)
		var heartbeatMutation AgentHeartbeatMutationRecord
		if err := json.Unmarshal([]byte(heartbeatWriteOut), &heartbeatMutation); err != nil {
			t.Fatalf("json.Unmarshal(agent heartbeat write) error = %v", err)
		}
		if !heartbeatMutation.Heartbeat.Valid || heartbeatMutation.Heartbeat.ConfigDigest == "" {
			t.Fatalf("heartbeat mutation = %#v, want valid policy with config digest", heartbeatMutation)
		}

		sessionOut := mustExecuteRoot(t, h.deps, "session", "new", "--agent", "coder", "--workspace", "alpha", "--json")
		var created SessionRecord
		if err := json.Unmarshal([]byte(sessionOut), &created); err != nil {
			t.Fatalf("json.Unmarshal(session new) error = %v", err)
		}

		heartbeatStatusOut := mustExecuteRoot(
			t,
			h.deps,
			"agent",
			"heartbeat",
			"status",
			"coder",
			"--workspace",
			"alpha",
			"--session",
			created.ID,
			"--json",
		)
		var heartbeatStatus AgentHeartbeatStatusRecord
		if err := json.Unmarshal([]byte(heartbeatStatusOut), &heartbeatStatus); err != nil {
			t.Fatalf("json.Unmarshal(agent heartbeat status) error = %v", err)
		}
		if heartbeatStatus.ConfigDigest == "" || heartbeatStatus.SessionHealth == nil {
			t.Fatalf("heartbeat status = %#v, want config digest and session health", heartbeatStatus)
		}

		db, err := globaldb.OpenGlobalDB(t.Context(), h.homePaths.DatabaseFile)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		profiles, err := profilepkg.NewManager(profilepkg.WithStore(db), profilepkg.WithHomePaths(h.homePaths))
		if err != nil {
			t.Fatal(err)
		}
		foreignProfile, err := profiles.Create(
			t.Context(),
			profilepkg.CreateInput{Name: "marketing", Color: "#E8572A", Icon: "megaphone"},
		)
		if err != nil {
			t.Fatal(err)
		}
		now := time.Date(2026, 11, 6, 23, 0, 0, 0, time.UTC)
		for eventID, profileID := range map[string]string{
			"cli-check": store.DefaultProfileID, "foreign-check": foreignProfile.ID,
		} {
			instance, _, err := db.Instances().AdmitCreate(t.Context(), agentinstance.Instance{
				ProfileID:         profileID,
				WorkspaceID:       created.WorkspaceID,
				AgentName:         "coder",
				PermissionCeiling: "{}",
				CreatedByKind:     "human",
			}, 10)
			if err != nil {
				t.Fatal(err)
			}
			_, err = db.DB().ExecContext(t.Context(), `INSERT INTO agent_heartbeat_wake_events
        (id,workspace_id,agent_name,source,result,reason,instance_id,created_at,expires_at)
        VALUES (?, ?, 'coder', 'instance_check', 'quiet', 'quiet', ?, ?, ?)`,
				eventID, created.WorkspaceID, instance.ID, store.FormatTimestamp(now), store.FormatTimestamp(now.Add(time.Hour)))
			if err != nil {
				t.Fatal(err)
			}
		}
		auditOut := mustExecuteRoot(
			t,
			h.deps,
			"agent",
			"heartbeat",
			"status",
			"coder",
			"--workspace",
			"alpha",
			"--include-wake-events",
			"--json",
		)
		var audit AgentHeartbeatStatusRecord
		if err := json.Unmarshal([]byte(auditOut), &audit); err != nil {
			t.Fatal(err)
		}
		if len(audit.WakeEvents) != 1 || audit.WakeEvents[0].ID != "cli-check" ||
			audit.WakeEvents[0].Source != contract.HeartbeatWakeSourceInstanceCheck {
			t.Fatalf("CLI/UDS audit = %+v", audit.WakeEvents)
		}

		sessionHealthOut := mustExecuteRoot(t, h.deps, "session", "health", created.ID, "--json")
		var sessionHealth SessionHealthRecord
		if err := json.Unmarshal([]byte(sessionHealthOut), &sessionHealth); err != nil {
			t.Fatalf("json.Unmarshal(session health) error = %v", err)
		}
		if sessionHealth.SessionID != created.ID || sessionHealth.AgentName != "coder" {
			t.Fatalf("session health = %#v, want created coder session", sessionHealth)
		}

		sessionInspectOut := mustExecuteRoot(t, h.deps, "session", "inspect", created.ID, "--json")
		var sessionInspect SessionInspectRecord
		if err := json.Unmarshal([]byte(sessionInspectOut), &sessionInspect); err != nil {
			t.Fatalf("json.Unmarshal(session inspect) error = %v", err)
		}
		if sessionInspect.SessionID != created.ID || sessionInspect.ConfigDigest == "" {
			t.Fatalf("session inspect = %#v, want policy correlation", sessionInspect)
		}
	})
}

func TestExtensionCommandRoundTripIntegration(t *testing.T) {
	t.Parallel()
	t.Run("Should report malformed TOML with its source location", func(t *testing.T) {
		t.Parallel()

		runtime := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{})
		dir := t.TempDir()
		manifestPath := filepath.Join(dir, "extension.toml")
		writeExtensionManifest(t, manifestPath, `[extension]
name = "broken"
[[requires.extensions]]
ref = "/x"\nmin_version = "9.0.0"
`)
		install := contract.InstallExtensionRequest{
			Source: contract.InstallExtensionSourceLocalPath, Ref: dir, AllowUnverified: true,
		}
		request, err := http.NewRequestWithContext(t.Context(), http.MethodPost,
			runtime.HTTPURL("/api/extensions/preview-install"), bytes.NewReader(mustJSON(t, install)))
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Content-Type", "application/json")
		response, err := runtime.HTTPClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		body, readErr := io.ReadAll(response.Body)
		if err := errors.Join(readErr, response.Body.Close()); err != nil {
			t.Fatal(err)
		}
		if response.StatusCode != http.StatusUnprocessableEntity {
			t.Fatalf("preview = HTTP %d %s, want 422", response.StatusCode, body)
		}
		assertMalformedExtensionManifestPayload(t, body, "extension.toml")

		client, err := NewClient(LocalClientTarget(runtime.Config.Daemon.Socket))
		if err != nil {
			t.Fatal(err)
		}
		_, err = client.InstallExtension(t.Context(), install)
		validationErr, ok := errors.AsType[*extensionValidationAPIError](err)
		if !ok || validationErr.statusCode != http.StatusUnprocessableEntity {
			t.Fatalf("install through daemon = %v, want 422 validation error", err)
		}
		assertMalformedExtensionManifestPayload(t, mustJSON(t, validationErr.payload), "extension.toml")

		args := []string{"extension", "install", dir, "--allow-unverified", "--yes"}
		stdout, stderr, err := runtime.CLI.Run(t.Context(), args...)
		if exit, ok := errors.AsType[*exec.ExitError](err); !ok || exit.ExitCode() != 1 || stdout != "" ||
			!strings.Contains(stderr, "extension.toml") || !strings.Contains(stderr, "toml: line 4") {
			t.Fatalf("text install = stdout %q, stderr %q, error %v", stdout, stderr, err)
		}
		stdout, stderr, err = runtime.CLI.Run(t.Context(), append(args, "-o", "json")...)
		if exit, ok := errors.AsType[*exec.ExitError](err); !ok || exit.ExitCode() != 1 || stdout != "" {
			t.Fatalf("JSON install = stdout %q, stderr %q, error %v", stdout, stderr, err)
		}
		assertMalformedExtensionManifestPayload(t, []byte(stderr), manifestPath)
	})

	t.Run("Should install an extension and round-trip profile enablement", func(t *testing.T) {
		t.Parallel()

		runtime := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
			ConfigSeed: e2etest.ConfigSeedOptions{Mutate: func(cfg *compozyconfig.Config) {
				cfg.Extensions.Trust.AllowUnverified = true
			}},
		})
		h := integrationHarness{deps: toolIntegrationDeps(t, runtime.HomePaths, runtime.Config)}
		h.deps.getwd = func() (string, error) { return runtime.WorkspaceRoot, nil }
		h.deps.resolveHomeForWorkspace = func(string) (compozyconfig.HomePaths, error) { return runtime.HomePaths, nil }
		before, err := runtime.ListExtensions(t.Context())
		if err != nil {
			t.Fatal(err)
		}

		dir := writeExtensionFixture(t, "integration-ext", extensionFixtureOptions{})
		installOut := mustExecuteRoot(
			t,
			h.deps,
			"extension",
			"install",
			dir,
			"--allow-unverified",
			"--yes",
			"-o",
			"json",
		)
		var installed ExtensionRecord
		if err := json.Unmarshal([]byte(installOut), &installed); err != nil {
			t.Fatalf("json.Unmarshal(extension install) error = %v", err)
		}
		if installed.Name != "integration-ext" || installed.State != "active" || !installed.Enabled ||
			!installed.DaemonRunning {
			t.Fatalf(
				"installed extension = %#v, want active default-on extension",
				installed,
			)
		}

		listOut, _, err := executeRootCommand(t, h.deps, "extension", "list", "-o", "json")
		if err != nil {
			t.Fatalf("extension list error = %v", err)
		}
		var listed []ExtensionRecord
		if err := json.Unmarshal([]byte(listOut), &listed); err != nil {
			t.Fatalf("json.Unmarshal(extension list) error = %v", err)
		}
		if len(listed) != len(before)+1 {
			t.Fatalf("extension count = %d, want %d", len(listed), len(before)+1)
		}
		found := false
		for _, item := range listed {
			if item.Name == "integration-ext" {
				found = item.State == "active" && item.Enabled
			}
		}
		if !found {
			t.Fatalf("listed extensions = %#v, want active installed extension", listed)
		}

		statusOut, _, err := executeRootCommand(t, h.deps, "extension", "status", "integration-ext", "-o", "json")
		if err != nil {
			t.Fatalf("extension status error = %v", err)
		}
		var status ExtensionRecord
		if err := json.Unmarshal([]byte(statusOut), &status); err != nil {
			t.Fatalf("json.Unmarshal(extension status) error = %v", err)
		}
		if status.Name != "integration-ext" || status.State != "active" || !status.Enabled {
			t.Fatalf("extension status = %#v, want active extension", status)
		}

		inventoryOut := mustExecuteRoot(t, h.deps, "extension", "inventory", "integration-ext", "-o", "json")
		var inventory ExtensionInventoryRecord
		if err := json.Unmarshal([]byte(inventoryOut), &inventory); err != nil {
			t.Fatalf("json.Unmarshal(extension inventory) error = %v", err)
		}
		if inventory.Extension != "integration-ext" || !inventory.Enabled || len(inventory.Items) != 0 {
			t.Fatalf("extension inventory = %#v, want enabled empty kit", inventory)
		}

		disableOut := mustExecuteRoot(t, h.deps, "extension", "disable", "integration-ext", "-o", "json")
		var disabled ExtensionEnablementRecord
		if err := json.Unmarshal([]byte(disableOut), &disabled); err != nil {
			t.Fatalf("json.Unmarshal(extension disable) error = %v", err)
		}
		if disabled.Profile != "default" || disabled.Enabled {
			t.Fatalf("disabled extension = %#v, want default-profile exception", disabled)
		}

		enableOut := mustExecuteRoot(t, h.deps, "extension", "enable", "integration-ext", "-o", "json")
		var enabled ExtensionEnablementRecord
		if err := json.Unmarshal([]byte(enableOut), &enabled); err != nil {
			t.Fatalf("json.Unmarshal(extension enable) error = %v", err)
		}
		if enabled.Profile != "default" || !enabled.Enabled {
			t.Fatalf("enabled extension = %#v, want enabled default-profile result", enabled)
		}
	})
}

func assertMalformedExtensionManifestPayload(t *testing.T, body []byte, manifestPath string) {
	t.Helper()
	var payload contract.ExtensionValidationErrorPayload
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatalf("decode manifest validation payload %q: %v", body, err)
	}
	if !strings.Contains(payload.Error, fmt.Sprintf("decode manifest %q", manifestPath)) ||
		!strings.Contains(payload.Error, "toml: line 4") ||
		len(payload.Issues) != 1 || payload.Issues[0].Path != "extension.toml" ||
		payload.Issues[0].Line != 4 || payload.Issues[0].Column < 1 ||
		payload.Issues[0].Severity != contract.IssueSeverityError || payload.Issues[0].Message == "" {
		t.Fatalf("manifest validation payload = %s, want positioned issue for extension.toml", body)
	}
}

func TestSessionEventsFollowIntegration(t *testing.T) {
	t.Parallel()

	t.Run("Should finish the followed session before daemon teardown", func(t *testing.T) {
		t.Parallel()

		h := newIntegrationHarness(t)
		mustExecuteRoot(t, h.deps, "daemon", "start", "-o", "json")
		sessionOut, _, err := executeRootCommand(
			t,
			h.deps,
			"session",
			"new",
			"--agent",
			"coder",
			"--name",
			"demo",
			"--cwd",
			h.workspace,
			"-o",
			"json",
		)
		if err != nil {
			t.Fatalf("session new error = %v", err)
		}
		var created SessionRecord
		if err := json.Unmarshal([]byte(sessionOut), &created); err != nil {
			t.Fatalf("json.Unmarshal(session new) error = %v", err)
		}

		if _, _, err := executeRootCommand(
			t, h.deps, "session", "prompt", created.ID, "hello", "-o", "json",
		); err != nil {
			t.Fatalf("session prompt error = %v", err)
		}

		cmd := newRootCommand(h.deps)
		var stderr bytes.Buffer
		stdout := &lockedBuffer{}
		cmd.SetOut(stdout)
		cmd.SetErr(&stderr)
		cmd.SetArgs([]string{"session", "events", created.ID, "--follow", "-o", "json"})

		done := make(chan error, 1)
		go func() {
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			done <- cmd.ExecuteContext(ctx)
		}()

		waitForCondition(t, 3*time.Second, func() bool {
			return strings.Contains(stdout.String(), `"type":"agent_message"`)
		})

		// Join session finalization before daemon teardown; a terminal stream frame is not a stop receipt.
		stopIntegrationSessionAndRead(t, h.deps, created.ID)

		if err := <-done; err != nil {
			t.Fatalf("follow command error = %v", err)
		}

		lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
		if len(lines) < 2 {
			t.Fatalf("follow output lines = %d, want at least 2", len(lines))
		}
		var sawAgentMessage, sawSessionStopped bool
		for _, line := range lines {
			var event SessionEventRecord
			if err := json.Unmarshal([]byte(line), &event); err != nil {
				t.Fatalf("json.Unmarshal(follow line) error = %v; line=%s", err, line)
			}
			if event.Type == "agent_message" {
				sawAgentMessage = true
			}
			if event.Type == session.EventTypeSessionStopped {
				sawSessionStopped = true
			}
		}
		if !sawAgentMessage || !sawSessionStopped {
			t.Fatalf("follow output = %q, want streamed agent_message and session_stopped events", stdout.String())
		}
		if _, _, err := executeRootCommand(t, h.deps, "daemon", "stop", "-o", "json"); err != nil {
			t.Fatalf("daemon stop error = %v", err)
		}
	})
}

func TestWorkspaceCommandsIntegration(t *testing.T) {
	t.Parallel()

	h := newIntegrationHarness(t)
	mustExecuteRoot(t, h.deps, "daemon", "start", "-o", "json")
	addOut, _, err := executeRootCommand(t, h.deps, "workspace", "add", h.workspace, "--name", "alpha", "-o", "json")
	if err != nil {
		t.Fatalf("workspace add error = %v", err)
	}
	var registered WorkspaceRecord
	if err := json.Unmarshal([]byte(addOut), &registered); err != nil {
		t.Fatalf("json.Unmarshal(workspace add) error = %v", err)
	}
	if registered.ID == "" {
		t.Fatal("expected registered workspace id")
	}

	infoOut, _, err := executeRootCommand(t, h.deps, "workspace", "info", "alpha", "-o", "json")
	if err != nil {
		t.Fatalf("workspace info error = %v", err)
	}
	var detail WorkspaceDetailRecord
	if err := json.Unmarshal([]byte(infoOut), &detail); err != nil {
		t.Fatalf("json.Unmarshal(workspace info) error = %v", err)
	}
	if detail.Workspace.ID != registered.ID {
		t.Fatalf("workspace info id = %q, want %q", detail.Workspace.ID, registered.ID)
	}

	sessionOut, _, err := executeRootCommand(
		t,
		h.deps,
		"session",
		"new",
		"--agent",
		"coder",
		"--name",
		"demo",
		"--workspace",
		"alpha",
		"-o",
		"json",
	)
	if err != nil {
		t.Fatalf("session new with workspace error = %v", err)
	}
	var created SessionRecord
	if err := json.Unmarshal([]byte(sessionOut), &created); err != nil {
		t.Fatalf("json.Unmarshal(session new) error = %v", err)
	}
	if created.WorkspaceID != registered.ID {
		t.Fatalf("created.WorkspaceID = %q, want %q", created.WorkspaceID, registered.ID)
	}

	listOut, _, err := executeRootCommand(t, h.deps, "session", "list", "--workspace", "alpha", "--all", "-o", "json")
	if err != nil {
		t.Fatalf("session list --workspace error = %v", err)
	}
	var listed SessionListPage
	if err := json.Unmarshal([]byte(listOut), &listed); err != nil {
		t.Fatalf("json.Unmarshal(session list) error = %v", err)
	}
	if len(listed.Sessions) != 1 || listed.Sessions[0].ID != created.ID {
		t.Fatalf("listed = %#v, want one workspace-filtered session", listed)
	}
}

func TestAutomationTriggerHistoryAndRunsIntegration(t *testing.T) {
	t.Parallel()

	// Invariant: one source session produces one completed run in both history surfaces.
	// Owner: CLI integration; filter out the automation session's own stop event.
	h := newIntegrationHarness(t)
	mustExecuteRoot(t, h.deps, "daemon", "start", "-o", "json")
	humanOut, _, err := executeRootCommand(
		t,
		h.deps,
		"automation", "jobs", "create",
		"--name", "nightly-human",
		"--scope", "global",
		"--schedule", "every:30m",
		"--agent", "coder",
		"--prompt", "review repo",
		"-o", "human",
	)
	if err != nil {
		t.Fatalf("automation jobs create human error = %v", err)
	}
	if !strings.Contains(humanOut, "Automation Job") || !strings.Contains(humanOut, "nightly-human") {
		t.Fatalf("human output = %q, want created job detail", humanOut)
	}

	jsonOut, _, err := executeRootCommand(
		t,
		h.deps,
		"automation", "jobs", "create",
		"--name", "nightly-json",
		"--scope", "global",
		"--schedule", "every:45m",
		"--agent", "coder",
		"--prompt", "review repo later",
		"-o", "json",
	)
	if err != nil {
		t.Fatalf("automation jobs create json error = %v", err)
	}
	var created JobRecord
	if err := json.Unmarshal([]byte(jsonOut), &created); err != nil {
		t.Fatalf("json.Unmarshal(automation jobs create) error = %v", err)
	}
	if created.ID == "" || created.Name != "nightly-json" || created.Scope != automationpkg.AutomationScopeGlobal {
		t.Fatalf("created job = %#v, want global created job", created)
	}

	workspaceOut := mustExecuteRoot(t, h.deps, "workspace", "add", h.workspace, "--name", "alpha", "-o", "json")
	var workspace WorkspaceRecord
	if err := json.Unmarshal([]byte(workspaceOut), &workspace); err != nil {
		t.Fatalf("json.Unmarshal(workspace add) error = %v", err)
	}
	if workspace.ID == "" {
		t.Fatal("expected workspace id after registration")
	}

	triggerOut := mustExecuteRoot(
		t,
		h.deps,
		"automation", "triggers", "create",
		"--name", "stop-review",
		"--scope", "workspace",
		"--workspace", "alpha",
		"--event", "session.stopped",
		"--filter", "data.session_name=demo",
		"--agent", "coder",
		"--prompt", `review {{ index .Data "session_id" }}`,
		"-o", "json",
	)
	var createdTrigger TriggerRecord
	if err := json.Unmarshal([]byte(triggerOut), &createdTrigger); err != nil {
		t.Fatalf("json.Unmarshal(trigger create) error = %v", err)
	}
	if createdTrigger.ID == "" || createdTrigger.WorkspaceID != workspace.ID {
		t.Fatalf("created trigger = %#v, want workspace-bound trigger", createdTrigger)
	}

	sessionOut := mustExecuteRoot(
		t,
		h.deps,
		"session",
		"new",
		"--agent",
		"coder",
		"--name",
		"demo",
		"--workspace",
		"alpha",
		"-o",
		"json",
	)
	var createdSession SessionRecord
	if err := json.Unmarshal([]byte(sessionOut), &createdSession); err != nil {
		t.Fatalf("json.Unmarshal(session new) error = %v", err)
	}
	if createdSession.ID == "" {
		t.Fatal("expected session id for trigger test")
	}

	if _, _, err := executeRootCommand(t, h.deps, "session", "stop", createdSession.ID, "-o", "json"); err != nil {
		t.Fatalf("session stop error = %v", err)
	}

	waitForCondition(t, 5*time.Second, func() bool {
		stdout, _, err := executeRootCommand(
			t,
			h.deps,
			"automation",
			"triggers",
			"history",
			createdTrigger.ID,
			"-o",
			"json",
		)
		if err != nil {
			return false
		}
		var runs contract.RunsResponse
		if err := json.Unmarshal([]byte(stdout), &runs); err != nil {
			return false
		}
		return len(runs.Runs) > 0
	})

	historyHuman, _, err := executeRootCommand(
		t,
		h.deps,
		"automation",
		"triggers",
		"history",
		createdTrigger.ID,
		"-o",
		"human",
	)
	if err != nil {
		t.Fatalf("automation triggers history human error = %v", err)
	}
	if !strings.Contains(historyHuman, "Automation Runs") ||
		!strings.Contains(historyHuman, "trigger:"+createdTrigger.ID) {
		t.Fatalf("history human output = %q, want trigger run table", historyHuman)
	}

	historyJSON, _, err := executeRootCommand(
		t,
		h.deps,
		"automation",
		"triggers",
		"history",
		createdTrigger.ID,
		"-o",
		"json",
	)
	if err != nil {
		t.Fatalf("automation triggers history json error = %v", err)
	}
	var triggerRuns contract.RunsResponse
	if err := json.Unmarshal([]byte(historyJSON), &triggerRuns); err != nil {
		t.Fatalf("json.Unmarshal(trigger history) error = %v", err)
	}
	if len(triggerRuns.Runs) != 1 || triggerRuns.Runs[0].TriggerID != createdTrigger.ID {
		t.Fatalf("trigger runs = %#v, want exactly one run for trigger %q", triggerRuns, createdTrigger.ID)
	}

	runsHuman, _, err := executeRootCommand(t, h.deps, "automation", "runs", "-o", "human")
	if err != nil {
		t.Fatalf("automation runs human error = %v", err)
	}
	if !strings.Contains(runsHuman, "Automation Runs") || !strings.Contains(runsHuman, createdTrigger.ID) {
		t.Fatalf("runs human output = %q, want shared run table", runsHuman)
	}

	runsJSON, _, err := executeRootCommand(t, h.deps, "automation", "runs", "-o", "json")
	if err != nil {
		t.Fatalf("automation runs json error = %v", err)
	}
	var allRuns contract.RunsResponse
	if err := json.Unmarshal([]byte(runsJSON), &allRuns); err != nil {
		t.Fatalf("json.Unmarshal(automation runs) error = %v", err)
	}
	if len(allRuns.Runs) != 1 {
		t.Fatalf("shared history has %d runs, want exactly one", len(allRuns.Runs))
	}
	found := false
	for _, run := range allRuns.Runs {
		if run.TriggerID == createdTrigger.ID {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("allRuns = %#v, want one run for trigger %q", allRuns, createdTrigger.ID)
	}
	waitForCondition(t, 10*time.Second, func() bool {
		stdout, _, err := executeRootCommand(t, h.deps, "automation", "runs", "-o", "json")
		if err != nil {
			return false
		}
		var runs contract.RunsResponse
		if err := json.Unmarshal([]byte(stdout), &runs); err != nil {
			return false
		}
		for _, run := range runs.Runs {
			if run.TriggerID == createdTrigger.ID && run.SessionID != "" &&
				run.Status == automationpkg.RunCompleted {
				return true
			}
		}
		return false
	})
}

func assertNoActiveSessions(t *testing.T, deps commandDeps) {
	t.Helper()

	statusOut := mustExecuteRoot(t, deps, "status", "-o", "json")
	var status StatusRecord
	if err := json.Unmarshal([]byte(statusOut), &status); err != nil {
		t.Fatalf("json.Unmarshal(status) error = %v", err)
	}
	if status.Sessions.Active != 0 {
		t.Fatalf("status.Sessions.Active = %d, want 0", status.Sessions.Active)
	}
}

type integrationHarness struct {
	deps      commandDeps
	homePaths compozyconfig.HomePaths
	workspace string
	runner    *integrationDaemon
}

func registerIntegrationHarnessCleanup(t *testing.T, h integrationHarness) {
	t.Helper()

	t.Cleanup(func() {
		if err := h.stopAndWait(t); err != nil {
			t.Errorf("integration daemon cleanup error = %v", err)
		}
	})
}

func (h integrationHarness) stopAndWait(t *testing.T) error {
	t.Helper()

	var cleanupErr error
	forceStop := func() {
		if signalErr := h.runner.signalProcess(h.runner.pid, syscall.SIGTERM); signalErr != nil {
			cleanupErr = errors.Join(
				cleanupErr,
				fmt.Errorf("force integration daemon shutdown: %w", signalErr),
			)
		}
	}

	if h.runner.processAlive(h.runner.pid) {
		_, infoErr := h.deps.readDaemonInfo(h.homePaths.DaemonInfo)
		switch {
		case errors.Is(infoErr, os.ErrNotExist):
			forceStop()
		case infoErr != nil:
			cleanupErr = fmt.Errorf("read integration daemon info: %w", infoErr)
			forceStop()
		default:
			_, stderr, stopErr := executeRootCommand(t, h.deps, "daemon", "stop", "-o", "json")
			if stopErr != nil {
				cleanupErr = fmt.Errorf("stop integration daemon: %w; stderr=%s", stopErr, stderr)
				if h.runner.processAlive(h.runner.pid) {
					forceStop()
				}
			}
		}
	}

	if waitErr := h.runner.waitForExitWithin(h.deps.stopTimeout); waitErr != nil {
		cleanupErr = errors.Join(cleanupErr, fmt.Errorf("wait for integration daemon exit: %w", waitErr))
		if h.runner.processAlive(h.runner.pid) {
			forceStop()
			if forcedWaitErr := h.runner.waitForExitWithin(h.deps.stopTimeout); forcedWaitErr != nil {
				cleanupErr = errors.Join(
					cleanupErr,
					fmt.Errorf("wait for forced integration daemon exit: %w", forcedWaitErr),
				)
			}
		}
	}
	return cleanupErr
}

type integrationSoulRunActivityChecker struct{}

func (integrationSoulRunActivityChecker) HasActiveRunForSession(context.Context, string, time.Time) (bool, error) {
	return false, nil
}

type integrationDaemon struct {
	t         *testing.T
	homePaths compozyconfig.HomePaths
	cfg       compozyconfig.Config
	pid       int
	startedAt time.Time

	mu       sync.Mutex
	running  bool
	cancel   context.CancelFunc
	exitDone chan struct{}
	exitErr  error

	driver           *integrationDriver
	manager          *session.Manager
	observer         core.Observer
	extensions       *integrationExtensionService
	extensionSources []registrypkg.Source
	extensionTrust   *extensionpkg.MarketplaceTrustEvidence
}

type integrationDaemonProcess struct {
	pid       int
	done      <-chan struct{}
	waitCh    <-chan error
	terminate context.CancelFunc
}

func (d *integrationDaemon) extensionMarketplaceLoader() extensionpkg.MarketplaceSourceLoader {
	return func(context.Context) ([]registrypkg.Source, error) {
		sources := append([]registrypkg.Source(nil), d.extensionSources...)
		if len(sources) == 0 {
			return nil, errors.New("integration extension marketplace source is not configured")
		}
		return sources, nil
	}
}

type integrationExtensionService struct {
	homePaths                        compozyconfig.HomePaths
	registry                         *extensionpkg.Registry
	manager                          *extensionpkg.Manager
	profiles                         *profilepkg.Manager
	marketplaceLoader                extensionpkg.MarketplaceSourceLoader
	marketplacePolicyAllowUnverified bool
	marketplaceTrust                 *extensionpkg.MarketplaceTrustEvidence
}

func (s *integrationExtensionService) Search(
	context.Context,
	contract.ExtensionSearchRequest,
) (contract.ExtensionSearchResponse, error) {
	return contract.ExtensionSearchResponse{}, nil
}

func (s *integrationExtensionService) UpdateBatch(
	context.Context,
	contract.UpdateExtensionsRequest,
	actor.Context,
) ([]contract.ManagedExtensionUpdatePayload, error) {
	return nil, nil
}

type integrationNotifierFanout struct {
	notifiers []session.Notifier
}

type integrationDriver struct {
	mu            sync.Mutex
	nextPID       int
	nextSess      int
	states        map[*session.AgentProcess]chan struct{}
	blocked       map[string]chan struct{}
	compactStatus string
}

var _ session.AgentExitVerifier = (*integrationDriver)(nil)

type lockedBuffer struct {
	mu     sync.Mutex
	buffer bytes.Buffer
}

func (s *integrationExtensionService) List(ctx context.Context) ([]contract.ExtensionPayload, error) {
	infos, err := s.registry.List()
	if err != nil {
		return nil, err
	}

	items := make([]contract.ExtensionPayload, 0, len(infos))
	for _, info := range infos {
		item, err := s.Status(ctx, info.Name)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, nil
}

func (s *integrationExtensionService) Install(
	ctx context.Context,
	req contract.InstallExtensionRequest,
	_ actor.Context,
) (contract.ExtensionPayload, error) {
	if req.Source != contract.InstallExtensionSourceLocalPath {
		sourceFilter := string(req.Source)
		if req.Source == contract.InstallExtensionSourceCurated {
			sourceFilter = ""
		}
		info, err := extensionpkg.InstallMarketplaceManaged(
			ctx,
			s.homePaths,
			s.registry,
			s.marketplaceLoader,
			extensionpkg.MarketplaceInstallRequest{
				Slug:                   req.Ref,
				SourceFilter:           sourceFilter,
				Version:                req.Version,
				Asset:                  req.Asset,
				PolicyAllowsUnverified: s.marketplacePolicyAllowUnverified,
				AllowUnverified:        req.AllowUnverified,
				InstalledBy:            "cli-integration",
				Trust:                  s.marketplaceTrust,
			},
		)
		if err != nil {
			return contract.ExtensionPayload{}, err
		}
		if err := s.manager.Reload(ctx); err != nil {
			return contract.ExtensionPayload{}, err
		}
		return s.Status(ctx, info.Name)
	}
	manifest, err := extensionpkg.LoadManifest(req.Ref)
	if err != nil {
		return contract.ExtensionPayload{}, err
	}
	if err := extensionpkg.ValidateUnverifiedSideLoad(
		manifest.Name,
		req.Ref,
		s.marketplacePolicyAllowUnverified,
		req.AllowUnverified,
	); err != nil {
		return contract.ExtensionPayload{}, err
	}
	checksum, err := extensionpkg.ComputeDirectoryChecksum(req.Ref)
	if err != nil {
		return contract.ExtensionPayload{}, err
	}
	if err := extensionpkg.InstallLocalManaged(s.homePaths, s.registry, manifest, req.Ref, checksum); err != nil {
		return contract.ExtensionPayload{}, err
	}
	if err := s.manager.Reload(ctx); err != nil {
		return contract.ExtensionPayload{}, err
	}
	return s.Status(ctx, manifest.Name)
}

func (s *integrationExtensionService) PreviewInstall(
	ctx context.Context,
	req contract.InstallExtensionRequest,
	_ actor.Context,
) (_ contract.ExtensionInstallPreviewPayload, resultErr error) {
	if s.marketplaceTrust == nil {
		if err := extensionpkg.ValidateUnverifiedSideLoad(
			req.Ref, req.Ref, s.marketplacePolicyAllowUnverified, req.AllowUnverified,
		); err != nil {
			return contract.ExtensionInstallPreviewPayload{}, err
		}
	}
	sourceFilter := string(req.Source)
	if req.Source == contract.InstallExtensionSourceCurated {
		sourceFilter = ""
	}
	prepared, err := extensionpkg.PrepareMarketplaceManagedInstall(
		ctx, s.homePaths, s.registry, s.marketplaceLoader, extensionpkg.MarketplaceInstallRequest{
			Slug: req.Ref, SourceFilter: sourceFilter, Version: req.Version, Asset: req.Asset,
			ExpectedDigest: req.ExpectedDigest, PolicyAllowsUnverified: s.marketplacePolicyAllowUnverified,
			AllowUnverified: req.AllowUnverified, Trust: s.marketplaceTrust,
		},
	)
	if err != nil {
		return contract.ExtensionInstallPreviewPayload{}, err
	}
	defer func() { resultErr = errors.Join(resultErr, prepared.Close()) }()
	manifest := prepared.Manifest()
	plan, err := extensionpkg.BuildDeclaredProfilePlan(ctx, s.profiles, manifest)
	if err != nil {
		return contract.ExtensionInstallPreviewPayload{}, err
	}
	preview := contract.ExtensionInstallPreviewPayload{
		Name: prepared.Name(), DigestSHA256: prepared.Digest(),
		Inputs:           make([]contract.MarketplaceInputPayload, 0, len(manifest.Inputs)),
		DeclaredProfiles: make([]contract.ExtensionInstallDeclaredProfilePayload, 0, len(plan.Profiles)),
	}
	for _, input := range manifest.Inputs {
		preview.Inputs = append(preview.Inputs, contract.MarketplaceInputPayload{
			ID: input.ID, Prompt: input.Prompt, Type: input.Type, Required: input.Required,
		})
	}
	for _, profile := range plan.Profiles {
		preview.DeclaredProfiles = append(preview.DeclaredProfiles, contract.ExtensionInstallDeclaredProfilePayload{
			Name: profile.Name, Create: profile.Create,
		})
	}
	return preview, nil
}

func (s *integrationExtensionService) Update(
	ctx context.Context,
	name string,
	req contract.UpdateExtensionRequest,
	_ actor.Context,
) (contract.ManagedExtensionUpdatePayload, error) {
	items, err := extensionpkg.UpdateMarketplaceManaged(
		ctx,
		s.homePaths,
		s.registry,
		s.marketplaceLoader,
		extensionpkg.MarketplaceUpdateRequest{
			Names:                  []string{name},
			CheckOnly:              req.CheckOnly,
			Version:                req.Version,
			PolicyAllowsUnverified: s.marketplacePolicyAllowUnverified,
			AllowUnverified:        req.AllowUnverified,
			InstalledBy:            "cli-integration",
		},
		func(context.Context) error {
			return s.manager.Reload(ctx)
		},
	)
	if err != nil {
		return contract.ManagedExtensionUpdatePayload{}, err
	}
	if len(items) == 0 {
		return contract.ManagedExtensionUpdatePayload{}, extensionpkg.ErrExtensionNotFound
	}
	item := items[0]
	return contract.ManagedExtensionUpdatePayload{
		Name:           item.Name,
		Slug:           item.Slug,
		Registry:       item.Registry,
		CurrentVersion: item.CurrentVersion,
		LatestVersion:  item.LatestVersion,
		Path:           item.Path,
		Status:         item.Status,
	}, nil
}

func (s *integrationExtensionService) Remove(
	ctx context.Context,
	name string,
	_ actor.Context,
) (contract.ManagedExtensionRemovePayload, error) {
	info, err := s.registry.Get(name)
	if err != nil {
		return contract.ManagedExtensionRemovePayload{}, err
	}
	path := extensionpkg.ManagedInstallPath(s.homePaths, info.Name)
	if err := s.registry.Uninstall(name); err != nil {
		return contract.ManagedExtensionRemovePayload{}, err
	}
	if err := os.RemoveAll(path); err != nil {
		return contract.ManagedExtensionRemovePayload{}, fmt.Errorf("remove extension install %q: %w", path, err)
	}
	if err := s.manager.Reload(ctx); err != nil {
		return contract.ManagedExtensionRemovePayload{}, err
	}
	return contract.ManagedExtensionRemovePayload{Name: info.Name, Path: path, Status: "removed"}, nil
}

func (s *integrationExtensionService) Enable(
	ctx context.Context,
	name string,
	_ contract.EnableExtensionRequest,
	_ actor.Context,
) (contract.ExtensionEnableResult, error) {
	if err := s.registry.Enable(name); err != nil {
		return contract.ExtensionEnableResult{}, err
	}
	if err := s.manager.Reload(ctx); err != nil {
		return contract.ExtensionEnableResult{}, err
	}
	item, err := s.Status(ctx, name)
	return contract.ExtensionEnableResult{Extension: item}, err
}

func (s *integrationExtensionService) Disable(
	ctx context.Context,
	name string,
	_ actor.Context,
) (contract.ExtensionPayload, error) {
	if err := s.registry.Disable(name); err != nil {
		return contract.ExtensionPayload{}, err
	}
	if err := s.manager.Reload(ctx); err != nil {
		return contract.ExtensionPayload{}, err
	}
	return s.Status(ctx, name)
}

func (s *integrationExtensionService) Status(_ context.Context, name string) (contract.ExtensionPayload, error) {
	ext, err := s.manager.Get(name)
	if err != nil {
		return contract.ExtensionPayload{}, err
	}
	if ext.Manifest == nil && strings.TrimSpace(ext.Info.ManifestPath) != "" {
		manifest, loadErr := extensionpkg.LoadManifest(filepath.Dir(ext.Info.ManifestPath))
		if loadErr == nil {
			ext.Manifest = manifest
		}
	}
	return extensionpkg.DescribeExtension(ext, true, time.Now().UTC()), nil
}

func (s *integrationExtensionService) InventoryScoped(
	ctx context.Context,
	name string,
	_ actor.Context,
) (contract.ExtensionInventoryPayload, error) {
	if err := s.requireEmptyIntegrationExtensionKit(ctx, name); err != nil {
		return contract.ExtensionInventoryPayload{}, err
	}
	status, err := s.Status(ctx, name)
	if err != nil {
		return contract.ExtensionInventoryPayload{}, err
	}
	return contract.ExtensionInventoryPayload{
		Extension: status.Name,
		Enabled:   status.Enabled,
		Items:     []contract.ExtensionKitItemPayload{},
	}, nil
}

func (s *integrationExtensionService) Preview(
	ctx context.Context,
	name string,
) (contract.ExtensionEnablePreviewPayload, error) {
	if err := s.requireEmptyIntegrationExtensionKit(ctx, name); err != nil {
		return contract.ExtensionEnablePreviewPayload{}, err
	}
	status, err := s.Status(ctx, name)
	if err != nil {
		return contract.ExtensionEnablePreviewPayload{}, err
	}
	return contract.ExtensionEnablePreviewPayload{
		Extension:          status.Name,
		Changes:            []contract.ExtensionKitChangePayload{},
		AgentConflicts:     []string{},
		MissingEnv:         append([]string(nil), status.MissingEnv...),
		AutomationStarting: []string{},
	}, nil
}

func (s *integrationExtensionService) requireEmptyIntegrationExtensionKit(ctx context.Context, name string) error {
	extension, err := s.manager.InspectPackageResources(ctx, name)
	if err != nil {
		return err
	}
	if extension == nil || extension.Manifest == nil {
		return errors.New("integration extension package inspection returned no manifest")
	}
	resources := extension.Manifest.Resources
	if len(extension.StaticAgents) > 0 || len(extension.Skills) > 0 || len(extension.Loops) > 0 ||
		len(extension.AutomationJobs) > 0 || len(extension.AutomationTriggers) > 0 || len(extension.Layouts) > 0 ||
		len(extension.Hooks) > 0 || len(resources.Tools) > 0 || len(resources.MCPServers) > 0 ||
		len(resources.CommandGroups) > 0 {
		return errors.New("integration extension kit resources are unsupported")
	}
	return nil
}

func (*integrationExtensionService) ListExtensionSecrets(
	context.Context,
	string,
	actor.Context,
) (contract.ExtensionSecretsPayload, error) {
	return contract.ExtensionSecretsPayload{}, errors.New("integration extension secrets are unsupported")
}

func (*integrationExtensionService) SetExtensionSecrets(
	context.Context,
	string,
	contract.SetExtensionSecretsRequest,
	actor.Context,
) (contract.ExtensionSecretsPayload, error) {
	return contract.ExtensionSecretsPayload{}, errors.New("integration extension secrets are unsupported")
}

func (*integrationExtensionService) DeleteExtensionSecret(
	context.Context,
	string,
	string,
	actor.Context,
) error {
	return errors.New("integration extension secrets are unsupported")
}

func (s *integrationExtensionService) Provenance(
	ctx context.Context,
	name string,
) (contract.ExtensionProvenancePayload, error) {
	status, err := s.Status(ctx, name)
	if err != nil {
		return contract.ExtensionProvenancePayload{}, err
	}
	if status.Provenance == nil {
		return contract.ExtensionProvenancePayload{}, errors.New("integration extension provenance is missing")
	}
	return *status.Provenance, nil
}

func (s *integrationExtensionService) MarketplaceTrust(
	_ context.Context,
	evidence extensionpkg.MarketplaceTrustEvidence,
) (contract.ExtensionTrustReportPayload, error) {
	return extensionpkg.MarketplaceEntryTrustReport(evidence, s.marketplacePolicyAllowUnverified)
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buffer.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buffer.String()
}

func newIntegrationHarness(t *testing.T) integrationHarness {
	t.Helper()

	homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
	if err != nil {
		t.Fatalf("ResolveHomePathsFrom() error = %v", err)
	}
	socketPath := shortSocketPath(t)
	if err := compozyconfig.EnsureHomeLayout(homePaths); err != nil {
		t.Fatalf("EnsureHomeLayout() error = %v", err)
	}
	workspace := t.TempDir()
	writeAgentDef(t, homePaths, "coder")

	cfg := compozyconfig.DefaultWithHome(homePaths)
	cfg.Daemon.Socket = socketPath

	cfg.Providers = map[string]compozyconfig.ProviderConfig{
		"fake": {Command: "fake-agent"},
	}

	runner := &integrationDaemon{
		t:         t,
		homePaths: homePaths,
		cfg:       cfg,
		pid:       os.Getpid(),
		startedAt: time.Now().UTC(),
	}

	deps := commandDeps{
		loadConfig: func() (compozyconfig.Config, error) {
			return cfg, nil
		},
		resolveHome: func() (compozyconfig.HomePaths, error) {
			return homePaths, nil
		},
		ensureHome: compozyconfig.EnsureHomeLayout,
		newClient: func(target ClientTarget) (DaemonClient, error) {
			client, err := NewClient(target)
			if err == nil {
				transportClient := client.(*daemonClient)
				t.Cleanup(transportClient.httpClient.CloseIdleConnections)
			}
			return client, err
		},
		newDaemon: func() (daemonRunner, error) {
			return runner, nil
		},
		readDaemonInfo: compozydaemon.ReadInfo,
		signalProcess:  runner.signalProcess,
		processAlive:   runner.processAlive,
		inspectProcess: func(pid int) (procutil.ScannedProcess, error) {
			if !runner.processAlive(pid) {
				return procutil.ScannedProcess{}, procutil.ErrProcessIdentityGone
			}
			return procutil.ScannedProcess{PID: pid, StartedAt: runner.startedAt}, nil
		},
		processMatchesStartTime: func(pid int, startedAt time.Time) bool {
			return pid == runner.pid && startedAt.Equal(runner.startedAt)
		},
		processOwnsFileLock: func(pid int, path string) (bool, error) {
			return path == homePaths.DaemonLock && runner.processAlive(pid), nil
		},
		getwd: func() (string, error) {
			return workspace, nil
		},
		getenv: func(string) string { return "" },
		now: func() time.Time {
			return time.Now().UTC()
		},
		pollInterval: 10 * time.Millisecond,
		startTimeout: 5 * time.Second,
		stopTimeout:  5 * time.Second,
		spawnDetached: func(context.Context, compozyconfig.HomePaths) (daemonProcess, error) {
			return runner.spawnDetached()
		},
	}
	h := integrationHarness{
		deps:      deps,
		homePaths: homePaths,
		workspace: workspace,
		runner:    runner,
	}
	registerIntegrationHarnessCleanup(t, h)
	return h
}

func (p *integrationDaemonProcess) PID() int {
	return p.pid
}

func (p *integrationDaemonProcess) Done() <-chan struct{} {
	return p.done
}

func (p *integrationDaemonProcess) Wait() error {
	return <-p.waitCh
}

func (p *integrationDaemonProcess) Terminate() error {
	if p.terminate != nil {
		p.terminate()
	}
	return nil
}

func (d *integrationDaemon) spawnDetached() (daemonProcess, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.running {
		return nil, errors.New("integration daemon already running")
	}

	ctx, cancel := context.WithCancel(context.Background())
	waitCh := make(chan error, 1)
	done := make(chan struct{})
	exitDone := make(chan struct{})
	d.running = true
	d.cancel = cancel
	d.exitDone = exitDone
	d.exitErr = nil

	go func() {
		err := d.Run(ctx)
		waitCh <- err
		close(waitCh)
		d.mu.Lock()
		d.running = false
		d.cancel = nil
		d.exitErr = err
		close(exitDone)
		d.mu.Unlock()
		close(done)
	}()

	return &integrationDaemonProcess{pid: d.pid, done: done, waitCh: waitCh, terminate: cancel}, nil
}

func (d *integrationDaemon) Run(ctx context.Context) (runErr error) {
	joinRunError := func(operation string, cleanupErr error) {
		if cleanupErr == nil {
			return
		}
		if errors.Is(cleanupErr, context.DeadlineExceeded) {
			stacks := make([]byte, 1<<20)
			written := runtime.Stack(stacks, true)
			cleanupErr = fmt.Errorf(
				"%w; bounded shutdown goroutines (count=%d, at_capacity=%t):\n%s",
				cleanupErr, runtime.NumGoroutine(), written == len(stacks), stacks[:written],
			)
		}
		runErr = errors.Join(runErr, fmt.Errorf("%s: %w", operation, cleanupErr))
	}

	registry, err := globaldb.OpenGlobalDB(context.Background(), d.homePaths.DatabaseFile)
	if err != nil {
		return fmt.Errorf("open global db: %w", err)
	}
	defer func() {
		joinRunError("close global db", registry.Close(context.Background()))
	}()
	profiles, err := profilepkg.NewManager(
		profilepkg.WithStore(registry),
		profilepkg.WithHomePaths(d.homePaths),
		profilepkg.WithLogger(discardLogger()),
	)
	if err != nil {
		return fmt.Errorf("new profile manager: %w", err)
	}

	fanout := &integrationNotifierFanout{}
	resolver, err := workspacepkg.NewResolver(
		registry,
		workspacepkg.WithHomePaths(d.homePaths),
		workspacepkg.WithProfileAvailabilityChecker(profiles),
		workspacepkg.WithLogger(discardLogger()),
		workspacepkg.WithConfigLoader(func(string) (compozyconfig.Config, error) { return d.cfg, nil }),
		workspacepkg.WithProfileConfigLoader(func(string, string) (compozyconfig.Config, error) {
			return d.cfg, nil
		}),
	)
	if err != nil {
		return fmt.Errorf("new workspace resolver: %w", err)
	}

	manager, err := session.NewManager(
		session.WithHomePaths(d.homePaths),
		session.WithRuntimeMCPReader(runtimemcp.Reader{DigestKey: []byte("session-runtime-mcp-test-key")}),
		session.WithWorkspaceResolver(resolver),
		session.WithLogger(discardLogger()),
		session.WithDriver(func() *integrationDriver {
			driver := newIntegrationDriver()
			d.mu.Lock()
			d.driver = driver
			d.mu.Unlock()
			return driver
		}()),
		session.WithNotifier(fanout),

		session.WithSoulSnapshotStore(registry),
		session.WithSoulRunActivityChecker(integrationSoulRunActivityChecker{}),
		session.WithSessionHealthStore(registry),
		session.WithSessionPromptAdmissionStore(registry),
		session.WithSessionHealthConfig(d.cfg.Agents.Heartbeat),
		session.WithSessionCatalog(registry),
	)
	if err != nil {
		return fmt.Errorf("new session manager: %w", err)
	}
	manager.SetMCPAuthorityResolver(cliIntegrationMCPAuthority{sessions: manager})
	d.mu.Lock()
	d.manager = manager
	d.mu.Unlock()
	resolver.SetUnregisterPreparer(
		func(
			ctx context.Context,
			workspace workspacepkg.Workspace,
		) (workspacepkg.UnregisterPreparation, error) {
			return manager.PrepareWorkspaceRemoval(ctx, workspace.ID)
		},
	)

	observer, err := observe.New(
		context.Background(),
		observe.WithHomePaths(d.homePaths),
		observe.WithRegistry(registry),
		observe.WithSessionSource(manager),

		observe.WithLogger(discardLogger()),
		observe.WithStartTime(d.startedAt),
	)
	if err != nil {
		return fmt.Errorf("new observer: %w", err)
	}
	d.mu.Lock()
	d.observer = observer
	d.mu.Unlock()
	defer func() {
		joinRunError("close observer", observer.Close(context.Background()))
	}()
	fanout.notifiers = append(fanout.notifiers, observer)

	extRegistry := extensionpkg.NewRegistry(registry.DB())
	extManager := extensionpkg.NewManager(
		extRegistry,
		extensionpkg.WithLogger(discardLogger()),
	)
	if err := extManager.Start(context.Background()); err != nil {
		return fmt.Errorf("start extension manager: %w", err)
	}
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		joinRunError("stop extension manager", extManager.Stop(shutdownCtx))
	}()
	extService := &integrationExtensionService{
		homePaths:                        d.homePaths,
		registry:                         extRegistry,
		manager:                          extManager,
		profiles:                         profiles,
		marketplaceLoader:                d.extensionMarketplaceLoader(),
		marketplacePolicyAllowUnverified: d.cfg.Extensions.Trust.AllowUnverified,
		marketplaceTrust:                 d.extensionTrust,
	}

	d.mu.Lock()
	d.extensions = extService
	d.mu.Unlock()

	marketplaceStore, err := marketplace.NewSQLiteStore(registry)
	if err != nil {
		return fmt.Errorf("new marketplace store: %w", err)
	}
	feed, err := marketplace.NewSource(d.cfg.Marketplace.Catalog.EffectiveBaseURL(),
		&http.Client{Timeout: time.Second})
	if err != nil {
		return fmt.Errorf("new marketplace feed: %w", err)
	}
	marketplaceService, err := marketplace.NewService(ctx, marketplaceStore, []marketplace.SourceBinding{{
		Config: marketplace.ResolvedSource{
			Name: marketplace.CompozyCatalogSource, Ref: marketplace.CompozyCatalogRef,
			Kind: marketplace.SourceKindFeed, Enabled: true,
		},
		Fetcher: feed,
	}}, time.Minute, time.Minute)
	if err != nil {
		return fmt.Errorf("new marketplace service: %w", err)
	}
	defer func() {
		joinRunError("close marketplace service", marketplaceService.Close(context.Background()))
	}()

	automationManager, err := automationpkg.New(
		automationpkg.WithStore(registry),
		automationpkg.WithSessions(manager),
		automationpkg.WithWorkspaceResolver(resolver),
		automationpkg.WithConfig(d.cfg.Automation),
		automationpkg.WithLogger(discardLogger()),
	)
	if err != nil {
		return fmt.Errorf("new automation manager: %w", err)
	}
	if err := automationManager.Start(ctx); err != nil {
		return fmt.Errorf("start automation manager: %w", err)
	}
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		joinRunError("shutdown automation manager", automationManager.Shutdown(shutdownCtx))
	}()
	fanout.notifiers = append(fanout.notifiers, automationManager.SessionObserver())

	soulAuthoring, err := soul.NewManagedSoulAuthoringService(registry)
	if err != nil {
		return fmt.Errorf("new soul authoring service: %w", err)
	}
	heartbeatAuthoring, err := heartbeat.NewManagedHeartbeatAuthoringService(registry)
	if err != nil {
		return fmt.Errorf("new heartbeat authoring service: %w", err)
	}
	heartbeatStatus, err := heartbeat.NewManagedHeartbeatStatusService(
		registry,
		heartbeat.WithHeartbeatStatusSessionHealthReader(manager),
	)
	if err != nil {
		return fmt.Errorf("new heartbeat status service: %w", err)
	}

	server, err := udsapi.New(
		udsapi.WithHomePaths(d.homePaths),
		udsapi.WithConfig(&d.cfg),
		udsapi.WithSocketPath(d.cfg.Daemon.Socket),
		udsapi.WithLogger(discardLogger()),
		udsapi.WithStartedAt(d.startedAt),
		udsapi.WithPollInterval(10*time.Millisecond),
		udsapi.WithSessionManager(manager),
		udsapi.WithSessionCatalog(registry),

		udsapi.WithObserver(observer),
		udsapi.WithAutomation(automationManager),

		udsapi.WithWorkspaceResolver(resolver),
		udsapi.WithExtensionService(extService),
		udsapi.WithMarketplaceCatalogService(marketplaceService),
		udsapi.WithSoulAuthoring(soulAuthoring),
		udsapi.WithSoulRefresher(manager),
		udsapi.WithHeartbeatAuthoring(heartbeatAuthoring),
		udsapi.WithHeartbeatStatus(heartbeatStatus),
		udsapi.WithSessionHealthReader(manager),
		udsapi.WithHeartbeatWakeEventReader(registry),
		udsapi.WithProfileService(profiles),
	)
	if err != nil {
		return fmt.Errorf("new uds server: %w", err)
	}

	if err := server.Start(context.Background()); err != nil {
		return fmt.Errorf("start uds server: %w", err)
	}
	d.mu.Lock()

	d.mu.Unlock()
	defer func() {
		shutdown := func(operation string, stop func(context.Context) error) {
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			started := time.Now()
			err := stop(shutdownCtx)
			joinRunError(fmt.Sprintf("%s (elapsed %s, budget 2s)", operation, time.Since(started)), err)
		}
		shutdown("shutdown automation manager", automationManager.Shutdown)
		for _, info := range manager.List() {
			if info == nil || info.State == session.StateStopped {
				continue
			}
			shutdown(
				fmt.Sprintf(
					"stop active session %q (manager=%p, acp_session=%q, state=%s, runtime=%s, pending_permission=%t)",
					info.ID, manager, info.ACPSessionID, info.State, info.RuntimeStatus, info.PendingPermission,
				),
				func(ctx context.Context) error {
					err := manager.StopWithCause(ctx, info.ID, session.CauseShutdown, "integration daemon shutdown")
					// Match daemon.stopSessions: an already finalized session is no longer a stop target.
					if errors.Is(err, session.ErrSessionNotFound) {
						return nil
					}
					return err
				},
			)
		}
		shutdown("wait for session finalizations", manager.WaitForFinalizations)

		shutdown("shutdown UDS server", server.Shutdown)
		joinRunError("remove daemon info", compozydaemon.RemoveInfo(d.homePaths.DaemonInfo))
		d.mu.Lock()

		d.manager = nil
		d.driver = nil
		d.observer = nil
		d.mu.Unlock()
	}()

	if err := compozydaemon.WriteInfo(d.homePaths.DaemonInfo, compozydaemon.Info{
		PID:       d.pid,
		Port:      d.cfg.HTTP.Port,
		StartedAt: d.startedAt,
	}); err != nil {
		return fmt.Errorf("write daemon info: %w", err)
	}

	<-ctx.Done()
	if errors.Is(ctx.Err(), context.Canceled) {
		return nil
	}
	return ctx.Err()
}

func (d *integrationDaemon) signalProcess(pid int, sig syscall.Signal) error {
	d.mu.Lock()
	cancel := d.cancel
	running := d.running
	d.mu.Unlock()

	if !running || pid != d.pid {
		return fmt.Errorf("integration daemon pid %d is not running", pid)
	}
	if sig != syscall.SIGTERM {
		return fmt.Errorf("unsupported signal %v", sig)
	}
	cancel()
	return nil
}

func (d *integrationDaemon) processAlive(pid int) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.running && pid == d.pid
}

func (d *integrationDaemon) waitForExit() error {
	return d.waitForExitWithin(0)
}

func (d *integrationDaemon) waitForExitWithin(timeout time.Duration) error {
	d.mu.Lock()
	exitDone := d.exitDone
	d.mu.Unlock()
	if exitDone == nil {
		return nil
	}

	if timeout <= 0 {
		<-exitDone
	} else {
		timer := time.NewTimer(timeout)
		defer timer.Stop()
		select {
		case <-exitDone:
		case <-timer.C:
			return fmt.Errorf("integration daemon did not exit within %s", timeout)
		}
	}

	d.mu.Lock()
	defer d.mu.Unlock()
	return d.exitErr
}

func (f *integrationNotifierFanout) OnSessionCreated(ctx context.Context, sess *session.Session) {
	for _, notifier := range f.notifiers {
		notifier.OnSessionCreated(ctx, sess)
	}
}

func (f *integrationNotifierFanout) OnSessionStopped(ctx context.Context, sess *session.Session) {
	for _, notifier := range f.notifiers {
		notifier.OnSessionStopped(ctx, sess)
	}
}

func (f *integrationNotifierFanout) OnAgentEvent(ctx context.Context, sessionID string, event any) {
	for _, notifier := range f.notifiers {
		notifier.OnAgentEvent(ctx, sessionID, event)
	}
}

func newIntegrationDriver() *integrationDriver {
	return &integrationDriver{
		nextPID:  2000,
		nextSess: 1,
		states:   make(map[*session.AgentProcess]chan struct{}),
		blocked:  make(map[string]chan struct{}),
	}
}

// Integration handles use synthetic PIDs; their owned completion channel is
// the process identity, so host PID reuse cannot decide whether they exited.
func (*integrationDriver) VerifyExit(proc *session.AgentProcess) (bool, error) {
	if proc == nil {
		return false, errors.New("integration driver: process is required")
	}
	select {
	case <-proc.Done():
		return true, nil
	default:
		return false, nil
	}
}

func (d *integrationDriver) Start(_ context.Context, opts acp.StartOpts) (*session.AgentProcess, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	d.nextPID++
	d.nextSess++
	done := make(chan struct{})
	sessionID := strings.TrimSpace(opts.ResumeSessionID)
	if sessionID == "" {
		sessionID = fmt.Sprintf("acp-session-%d", d.nextSess)
	}

	proc := session.NewAgentProcess(session.AgentProcessOptions{
		PID:       d.nextPID,
		AgentName: opts.AgentName,
		Command:   opts.Command,
		Cwd:       opts.Cwd,
		SessionID: sessionID,
		Caps: acp.Caps{
			SupportsLoadSession: true,
		},
		StartedAt: time.Now().UTC(),
		Done:      done,
		Wait: func() error {
			<-done
			return nil
		},
	})
	d.states[proc] = done
	return proc, nil
}

func (d *integrationDriver) Prompt(
	_ context.Context,
	proc *session.AgentProcess,
	req acp.PromptRequest,
) (<-chan acp.AgentEvent, error) {
	ch := make(chan acp.AgentEvent, 4)
	tool := acp.AgentEvent{
		Type:       acp.EventTypeToolCall,
		SessionID:  proc.SessionID,
		TurnID:     req.TurnID,
		Timestamp:  time.Now().UTC(),
		ToolCallID: "cross-turn",
	}
	switch {
	case strings.Contains(req.Message, "__tool_result__"):
		ch <- tool
		tool.Type = acp.EventTypeToolResult
		ch <- tool
	case strings.Contains(req.Message, "__tool_call__"):
		ch <- tool.WithTool("Read", json.RawMessage(`{"path":"docs/guide.md"}`), false)
	}
	if strings.Contains(req.Message, "__advertise_compact__") {
		ch <- acp.AgentEvent{Type: acp.EventTypeAvailableCommands, SessionID: proc.SessionID,
			TurnID: req.TurnID, Timestamp: time.Now().UTC()}.WithAvailableCommands([]store.SessionAdvertisedCommand{{Name: "compact"}})
	}
	if req.Message == "/compact" {
		d.mu.Lock()
		status := d.compactStatus
		d.mu.Unlock()
		if status != "" {
			ch <- acp.AgentEvent{Type: acp.EventTypeCompaction, SessionID: proc.SessionID,
				TurnID: req.TurnID, Timestamp: time.Now().UTC(),
				Compaction: &acp.CompactionObservation{CompactionID: "cli-c1", Status: status, Terminal: true}}
		}
	}
	ch <- acp.AgentEvent{
		Type:      "agent_message",
		SessionID: proc.SessionID,
		TurnID:    req.TurnID,
		Timestamp: time.Now().UTC(),
		Text:      req.Message,
	}
	if strings.Contains(req.Message, "__block__") {
		release := make(chan struct{})
		d.mu.Lock()
		d.blocked[proc.SessionID] = release
		d.mu.Unlock()

		go func() {
			<-release
			ch <- acp.AgentEvent{
				Type:       "done",
				SessionID:  proc.SessionID,
				TurnID:     req.TurnID,
				Timestamp:  time.Now().UTC(),
				StopReason: "end_turn",
			}
			close(ch)
			d.mu.Lock()
			delete(d.blocked, proc.SessionID)
			d.mu.Unlock()
		}()
		return ch, nil
	}
	var usage *acp.TokenUsage
	if strings.Contains(req.Message, "__usage__") {
		input := int64(10)
		output := int64(5)
		total := input + output
		usage = &acp.TokenUsage{
			InputTokens:  &input,
			OutputTokens: &output,
			TotalTokens:  &total,
		}
	}
	ch <- acp.AgentEvent{
		Type:       "done",
		SessionID:  proc.SessionID,
		TurnID:     req.TurnID,
		Timestamp:  time.Now().UTC(),
		StopReason: "end_turn",
		Usage:      usage,
	}
	close(ch)
	return ch, nil
}

func (d *integrationDriver) releaseBlocked(sessionID string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	release := d.blocked[sessionID]
	if release == nil {
		return
	}
	select {
	case <-release:
	default:
		close(release)
	}
}

func (d *integrationDriver) waitForBlocked(sessionID string, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		d.mu.Lock()
		_, ok := d.blocked[sessionID]
		d.mu.Unlock()
		if ok {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

func (d *integrationDriver) Cancel(_ context.Context, proc *session.AgentProcess) error {
	d.releaseBlocked(proc.SessionID)
	return nil
}

func (d *integrationDriver) Stop(_ context.Context, proc *session.AgentProcess) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	done, ok := d.states[proc]
	if !ok {
		return nil
	}
	select {
	case <-done:
	default:
		close(done)
	}
	delete(d.states, proc)
	if release, ok := d.blocked[proc.SessionID]; ok {
		select {
		case <-release:
		default:
			close(release)
		}
		delete(d.blocked, proc.SessionID)
	}
	return nil
}

func (d *integrationDaemon) releaseBlocked(sessionID string) {
	d.mu.Lock()
	driver := d.driver
	manager := d.manager
	d.mu.Unlock()
	if driver == nil {
		return
	}
	target := sessionID
	if manager != nil {
		if info, err := manager.Status(
			context.Background(),
			sessionID,
		); err == nil &&
			strings.TrimSpace(info.ACPSessionID) != "" {
			target = info.ACPSessionID
		}
	}
	driver.releaseBlocked(target)
}

func (d *integrationDaemon) waitForBlocked(sessionID string, timeout time.Duration) bool {
	d.mu.Lock()
	driver := d.driver
	manager := d.manager
	d.mu.Unlock()
	if driver == nil {
		return false
	}
	target := sessionID
	if manager != nil {
		if info, err := manager.Status(
			context.Background(),
			sessionID,
		); err == nil &&
			strings.TrimSpace(info.ACPSessionID) != "" {
			target = info.ACPSessionID
		}
	}
	return driver.waitForBlocked(target, timeout)
}

func (d *integrationDaemon) blockSession(sessionID string) (<-chan acp.AgentEvent, error) {
	d.mu.Lock()
	manager := d.manager
	d.mu.Unlock()
	if manager == nil {
		return nil, errors.New("integration daemon session manager is not ready")
	}
	return manager.Prompt(context.Background(), sessionID, "__block__")
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func shortSocketPath(t *testing.T) string {
	t.Helper()

	root, err := os.MkdirTemp(os.TempDir(), "compozyc-")
	if err != nil {
		t.Fatalf("os.MkdirTemp() error = %v", err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(root); err != nil {
			t.Errorf("os.RemoveAll(%q) error = %v", root, err)
		}
	})
	return filepath.Join(root, "daemon.sock")
}

func writeAgentDef(t *testing.T, homePaths compozyconfig.HomePaths, name string) {
	t.Helper()

	agentDir := filepath.Join(homePaths.AgentsDir, name)
	writeAgentDefInDir(t, agentDir, name)
}

func writeWorkspaceAgentDef(t *testing.T, root string, name string) {
	t.Helper()

	agentDir := filepath.Join(root, compozyconfig.DirName, compozyconfig.AgentsDirName, name)
	writeAgentDefInDir(t, agentDir, name)
}

func writeAgentDefInDir(t *testing.T, agentDir string, name string) {
	t.Helper()

	if err := os.MkdirAll(agentDir, 0o755); err != nil {
		t.Fatalf("os.MkdirAll(%q) error = %v", agentDir, err)
	}
	content := strings.Join([]string{
		"---",
		"name: " + name,
		"provider: fake",
		"model: fake-model",
		"---",
		"",
		"You are the integration test agent.",
	}, "\n")
	if err := os.WriteFile(filepath.Join(agentDir, "AGENT.md"), []byte(content), 0o644); err != nil {
		t.Fatalf("os.WriteFile(AGENT.md) error = %v", err)
	}
}

func mustExecuteRoot(t *testing.T, deps commandDeps, args ...string) string {
	t.Helper()

	stdout, stderr, err := executeRootCommand(t, deps, args...)
	if err != nil {
		t.Fatalf("executeRootCommand(%v) error = %v; stderr=%s", args, err, stderr)
	}
	return stdout
}

func waitForCondition(t *testing.T, timeout time.Duration, fn func() bool) {
	t.Helper()

	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if fn() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timed out waiting for condition")
}

// Lifecycle journeys require verified termination before reading final session fields.
func stopIntegrationSessionAndRead(t *testing.T, deps commandDeps, id string) string {
	t.Helper()
	output := mustExecuteRoot(t, deps, "session", "stop", id, "--wait", "-o", "json")
	var receipt SessionStopRecord
	if err := json.Unmarshal([]byte(output), &receipt); err != nil {
		t.Fatalf("decode waited stop: %v", err)
	}
	if receipt.SessionID != id || !receipt.Verified || receipt.State != session.StateStopped {
		t.Fatalf("waited stop = %#v, want verified stopped session %q", receipt, id)
	}
	client, err := clientFromDeps(deps)
	if err != nil {
		t.Fatal(err)
	}
	info, err := client.GetSession(t.Context(), id)
	if err != nil {
		t.Fatalf("GetSession(after waited stop): %v", err)
	}
	payload, err := json.Marshal(info)
	if err != nil {
		t.Fatal(err)
	}
	return string(payload)
}

// Presence does not create a durable conversation channel; seed its explicit owner.

// IT-027: the CLI owns waiting for the requested turn and printing its observed outcome.
func TestSessionCompactIntegration(t *testing.T) {
	t.Parallel()
	for _, test := range []struct{ status, outcome string }{
		{status: "completed", outcome: "completed"},
		{outcome: "turn_completed"},
	} {
		t.Run(test.outcome, func(t *testing.T) {
			t.Parallel()
			h := newIntegrationHarness(t)
			if _, _, err := executeRootCommand(t, h.deps, "daemon", "start", "-o", "json"); err != nil {
				t.Fatal(err)
			}
			createdJSON, _, err := executeRootCommand(
				t,
				h.deps,
				"session",
				"new",
				"--agent",
				"coder",
				"--cwd",
				h.workspace,
				"-o",
				"json",
			)
			if err != nil {
				t.Fatal(err)
			}
			var created SessionRecord
			if err := json.Unmarshal([]byte(createdJSON), &created); err != nil {
				t.Fatal(err)
			}
			if _, _, err := executeRootCommand(
				t,
				h.deps,
				"session",
				"prompt",
				created.ID,
				"__advertise_compact__",
				"-o",
				"json",
			); err != nil {
				t.Fatal(err)
			}
			h.runner.mu.Lock()
			driver := h.runner.driver
			manager := h.runner.manager
			h.runner.mu.Unlock()
			settled, err := manager.LatestSettledTurn(t.Context(), created.ID)
			if err != nil {
				t.Fatal(err)
			}
			primeTurn := settled.TurnID
			if primeTurn == "" {
				t.Fatal("advertising prompt did not return a turn")
			}
			if _, err := manager.AwaitTurnQuiesced(
				t.Context(),
				created.ID,
				primeTurn,
			); err != nil &&
				!errors.Is(err, session.ErrPromptNotInProgress) {
				t.Fatal(err)
			}
			driver.mu.Lock()
			driver.compactStatus = test.status
			driver.mu.Unlock()
			output, _, err := executeRootCommand(t, h.deps, "session", "compact", created.ID, "-o", "json")
			if err != nil {
				t.Fatal(err)
			}
			var got map[string]string
			if err := json.Unmarshal([]byte(output), &got); err != nil {
				t.Fatal(err)
			}
			if len(got) != 4 || got["session_id"] != created.ID || got["prompt_id"] == "" ||
				got["command"] != "compact" ||
				got["outcome"] != test.outcome {
				t.Fatalf("compact result = %s", output)
			}
		})
	}
}

// Invariant: creation and local prompts default to the managed caller, which stamps the daemon-validated
// sender origin. --from-session none keeps operator input, and so does a call outside a managed session.
// --from-session auto outside a session, and --in-reply-to or --supersede without a sender, are refused.
// Owner: CLI integration (#760, #2336).
func TestSessionPromptOriginIntegration(t *testing.T) {
	t.Parallel()
	t.Run("Should infer the managed caller for creation and local prompts", func(t *testing.T) {
		t.Parallel()

		h := newIntegrationHarness(t)
		mustExecuteRoot(t, h.deps, "daemon", "start", "-o", "json")
		newSession := func(name string) SessionRecord {
			out := mustExecuteRoot(
				t, h.deps, "session", "new", "--agent", "coder", "--name", name, "--cwd", h.workspace, "-o", "json",
			)
			var record SessionRecord
			if err := json.Unmarshal([]byte(out), &record); err != nil {
				t.Fatalf("json.Unmarshal(session new) error = %v", err)
			}
			return record
		}
		sender, target := newSession("origin-sender"), newSession("origin-target")
		inside := h.deps
		inside.getenv = func(key string) string {
			switch key {
			case agentidentity.EnvSessionID:
				return sender.ID
			case agentidentity.EnvAgent:
				return sender.AgentName
			default:
				return ""
			}
		}
		// Creation infers the managed caller. Explicit "none" keeps operator behavior.
		for _, creation := range []struct {
			name       string
			args       []string
			wantParent string
		}{
			{name: "Should infer the managed caller by default", wantParent: sender.ID},
			{name: "Should omit the parent for an explicit none", args: []string{"--from-session", "none"}},
			{name: "Should infer the managed caller for auto", args: []string{"--from-session", "auto"}, wantParent: sender.ID},
			{name: "Should use the specified source session", args: []string{"--from-session", target.ID}, wantParent: target.ID},
			{name: "Should honor the explicit parent flag", args: []string{"--parent", target.ID}, wantParent: target.ID},
		} {
			t.Run(creation.name, func(t *testing.T) {
				args := append(
					[]string{"session", "new", "--agent", "coder", "--cwd", h.workspace, "-o", "json"},
					creation.args...)
				var record SessionRecord
				if err := json.Unmarshal([]byte(mustExecuteRoot(t, inside, args...)), &record); err != nil {
					t.Fatalf("json.Unmarshal(session new inside the sender) error = %v", err)
				}
				parent := ""
				if record.Lineage != nil {
					parent = record.Lineage.ParentSessionID
				}
				if parent != creation.wantParent {
					t.Fatalf("session new %v parent = %q, want %q", creation.args, parent, creation.wantParent)
				}
			})
		}
		prompt := func(deps commandDeps, message string, extra ...string) string {
			t.Helper()
			args := append([]string{"session", "prompt", target.ID, message, "-o", "json"}, extra...)
			_, stderr, err := executeRootCommand(t, deps, args...)
			if err != nil {
				t.Fatalf("session prompt %q error = %v", message, err)
			}
			return stderr
		}
		reply := []string{"--in-reply-to", "msg-question"}
		if warning := prompt(inside, "from inside the sender", reply...); warning != "" {
			t.Fatalf("inside reply stderr = %q, want no warning", warning)
		}
		if warning := prompt(inside, "default sender input"); warning != "" {
			t.Fatalf("inside default stderr = %q, want no warning", warning)
		}
		if warning := prompt(inside, "selected operator input", "--from-session", "none"); warning != "" {
			t.Fatalf("explicit operator stderr = %q, want no warning", warning)
		}
		if hint := prompt(h.deps, "plain operator input"); hint != "" {
			t.Fatalf("outside stderr = %q, want no hint", hint)
		}
		for _, refused := range []struct {
			deps commandDeps
			args []string
			want string
		}{
			{
				deps: inside, args: []string{"--from-session", "none", "--in-reply-to", "msg-question"},
				want: "--in-reply-to requires a calling agent session",
			},
			{
				deps: h.deps, args: []string{"--supersede"},
				want: "--supersede requires a calling agent session",
			},
			{
				deps: h.deps, args: []string{"--from-session", "auto"},
				want: "--from-session auto requires a managed session",
			},
		} {
			args := append([]string{"session", "prompt", target.ID, "refused"}, refused.args...)
			if _, _, err := executeRootCommand(t, refused.deps, args...); err == nil ||
				!strings.Contains(err.Error(), refused.want) {
				t.Fatalf("session prompt %v error = %v, want %q", refused.args, err, refused.want)
			}
		}

		eventsOut := mustExecuteRoot(t, h.deps, "session", "events", target.ID, "--type", "user_message", "-o", "json")
		var events []SessionEventRecord
		if err := json.Unmarshal([]byte(eventsOut), &events); err != nil {
			t.Fatalf("json.Unmarshal(session events) error = %v; out=%s", err, eventsOut)
		}
		origins := map[string]*contract.PromptOriginMeta{}
		for _, event := range events {
			var payload struct {
				Text string `json:"text"`
			}
			if err := json.Unmarshal(event.Content, &payload); err != nil {
				t.Fatalf("json.Unmarshal(event content) error = %v", err)
			}
			for _, message := range []string{
				"from inside the sender", "default sender input", "selected operator input", "plain operator input",
			} {
				if strings.Contains(payload.Text, message) {
					origins[message] = event.Origin
				}
			}
		}
		if len(origins) != 4 {
			t.Fatalf("user messages = %v, want the four admitted prompts", origins)
		}
		// IT-012: the CLI reads the same receipt that the UDS catalog exposes.
		out := mustExecuteRoot(t, h.deps, "session", "messages", "--all-workspaces", "--limit", "2", "--json")
		var page contract.SessionMessagesResponse
		if err := json.Unmarshal(
			[]byte(out),
			&page,
		); err != nil || len(page.Messages) != 2 || page.NextCursor != "" || page.Messages[0].Kind != "answer" ||
			page.Messages[0].From.SessionID != sender.ID || page.Messages[0].To.SessionID != target.ID ||
			page.Messages[1].From.SessionID != sender.ID || page.Messages[1].To.SessionID != target.ID ||
			strings.Contains(out, "from inside the sender") || strings.Contains(out, "default sender input") {
			t.Fatalf("session messages = %s, %v", out, err)
		}
		stamped := origins["from inside the sender"]
		if stamped == nil || stamped.SessionID != sender.ID || stamped.Hop != 1 || stamped.InReplyTo != "msg-question" {
			t.Fatalf("inside origin = %+v, want sender %s at hop 1 replying to msg-question", stamped, sender.ID)
		}
		inferred := origins["default sender input"]
		if inferred == nil || inferred.SessionID != sender.ID || inferred.Hop != 1 || inferred.InReplyTo != "" {
			t.Fatalf("default origin = %+v, want sender %s at hop 1", inferred, sender.ID)
		}
		for _, message := range []string{"selected operator input", "plain operator input"} {
			if origins[message] != nil {
				t.Fatalf("operator origin for %q = %+v, want none", message, origins[message])
			}
		}
	})
}

func TestIntegrationHarnessDaemonStopWaitsForExit(t *testing.T) {
	t.Parallel()
	t.Run("Should wait until the harness daemon exits regardless of test process age", func(t *testing.T) {
		t.Parallel()

		h := newIntegrationHarness(t)
		// Simulate a test binary older than procutil's 2s start-time match tolerance.
		h.runner.startedAt = time.Now().UTC().Add(10 * time.Second)
		mustExecuteRoot(t, h.deps, "daemon", "start", "-o", "json")
		waitForCondition(t, h.deps.startTimeout, func() bool {
			_, err := os.Stat(h.homePaths.DaemonInfo)
			return err == nil
		})

		mustExecuteRoot(t, h.deps, "daemon", "stop", "-o", "json")
		if h.runner.processAlive(h.runner.pid) {
			t.Fatalf("daemon stop returned while integration daemon was still running")
		}
		if _, err := os.Stat(h.homePaths.DaemonInfo); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("daemon info stat after daemon stop = %v, want not exist", err)
		}
	})
}

// cliIntegrationMCPAuthority decodes the stored lineage intent; this harness has no daemon resolver.
type cliIntegrationMCPAuthority struct{ sessions *session.Manager }

func (r cliIntegrationMCPAuthority) EffectiveMCPAuthority(
	ctx context.Context,
	id string,
) (store.SessionPermissionPolicy, error) {
	info := session.MCPAuthoritySession(ctx, id)
	if info == nil {
		var err error
		info, err = r.sessions.StoredStatus(ctx, id)
		if err != nil {
			return store.SessionPermissionPolicy{}, err
		}
	}
	lineage := store.NormalizeSessionLineage(id, info.Lineage)
	policy := store.DecodeIntent(lineage.PermissionPolicy.Thaw(), lineage.Kind, string(info.Type))
	policy.MCPServers = store.BoundMCPServers(policy, nil)
	return policy, nil
}

func TestSessionToolPageIntegration(t *testing.T) {
	// Run sequentially so this harness does not stack another concurrent daemon onto -race peak memory.
	h := newIntegrationHarness(t)
	mustExecuteRoot(t, h.deps, "daemon", "start", "-o", "json")
	mustExecuteRoot(t, h.deps, "workspace", "add", h.workspace, "--name", "alpha", "-o", "json")
	created := createIntegrationSession(t, h, "tool-page", "alpha")
	answer := mustExecuteRoot(t, h.deps, "session", "prompt", created.ID, "Say this.")
	if !strings.Contains(answer, "Say this.") || strings.Contains(answer, "Prompt Events") {
		t.Fatalf("session prompt answer = %q, want the text of the agent without an event table", answer)
	}
	for _, msg := range []string{"__tool_call__", "__tool_result__"} {
		mustExecuteRoot(t, h.deps, "session", "prompt", created.ID, msg, "-o", "json")
	}
	for _, args := range [][]string{
		{"session", "events", created.ID, "--type", "tool_result", "--last", "1", "-o", "json"},
		{"session", "history", created.ID, "--last", "1", "-o", "json"},
	} {
		output := mustExecuteRoot(t, h.deps, args...)
		var compact bytes.Buffer
		if err := json.Compact(&compact, []byte(output)); err != nil {
			t.Fatal(err)
		}
		for _, field := range []string{`"canonical_tool_id":"Read"`, `"tool_target":"docs/guide.md"`, `"tool_outcome":"completed"`} {
			if !strings.Contains(compact.String(), field) {
				t.Fatalf("%v missing %s in %s", args, field, output)
			}
		}
	}
}

func (c *terminalAgentCommandClient) terminalCredentialCapability(context.Context) (bool, error) {
	c.capabilityCalls++
	return c.credentialSupport, nil
}
func (c *terminalAgentCommandClient) answerTerminalCredential(_ context.Context, _, _, id, ref string) error {
	c.credentialAnswer = id + " " + ref
	return nil
}

// IT-007, IT-008. A missing capability must stop the command before prompt lookup or stdin.
func TestTerminalCredentialCommands(t *testing.T) {
	const ref = "op://vault/login/password"
	for _, tc := range []struct {
		name      string
		supported bool
		args      []string
	}{
		{"Should stop an unsupported exec", false, []string{"exec", "--credential-stdin", ref, "tool"}},
		{"Should stop an unsupported answer", false, []string{"respond", "--credential", ref, "term-a"}},
		{"Should send both exec bindings", true, []string{"exec", "--credential", "KEY=" + ref, "--credential-stdin", "op://vault/login/otp", "tool"}},
		{"Should answer only the selected request", true, []string{"respond", "--credential", ref, "--request", "input-a", "term-a"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &terminalAgentCommandClient{
				DaemonClient:      newDefaultProfileTestClient(&stubClient{}),
				credentialSupport: tc.supported,
			}
			root := newRootCommand(newTestDeps(t, client))
			in := strings.NewReader("untouched")
			root.SetIn(in)
			root.SetOut(io.Discard)
			root.SetErr(io.Discard)
			root.SetArgs(append([]string{"terminal", tc.args[0], "--workspace", "workspace-a"}, tc.args[1:]...))
			err := root.ExecuteContext(t.Context())
			if client.capabilityCalls != 1 || client.pendingCalls != 0 || in.Len() != len("untouched") {
				t.Fatal("unexpected lookup or stdin read")
			}
			if !tc.supported {
				if !errors.Is(err, credential.ErrUnsupported) ||
					client.exec.Workspace != "" ||
					client.credentialAnswer != "" {
					t.Fatalf("unsupported call: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if tc.args[0] == "respond" {
				if client.credentialAnswer != "input-a "+ref {
					t.Fatal("wrong answer")
				}
			} else if fields := client.exec.Request.Credentials; len(fields) != 2 || fields[0].Env != "KEY" || fields[0].Ref != ref || !fields[1].Stdin {
				t.Fatal("incorrect exec fields")
			}
		})
	}
}

type restartImpactFixture struct{ core.DaemonDrainController }

func (restartImpactFixture) RestartImpact(context.Context, tools.Scope) (contract.RestartImpact, error) {
	return contract.RestartImpact{
		Counts: contract.RestartImpactCounts{Continues: 1, Ends: 1},
		Items: []contract.RestartImpactItem{
			{Kind: "turn", ID: "turn-a", SessionID: "sess-a", Label: "Payment", Effect: "continues"},
			{Kind: "terminal", ID: "term-a", Label: "go test", Effect: "ends"},
		},
		WaitsFor: []contract.RestartWait{{Reason: "running_turn", SessionID: "sess-a", Label: "Payment"}},
		Hidden:   contract.RestartHidden{Items: 4},
	}, nil
}

func TestRestartReportLanguage(t *testing.T) {
	t.Run("Should translate the relaunch reason only in human output (IT-050)", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/workspaces":
				writeRemoteCLIJSON(w, http.StatusOK, map[string][]WorkspaceRecord{"workspaces": {}})
			case "/api/profiles":
				writeRemoteCLIJSON(w, http.StatusOK, []contract.Profile{
					{ID: store.DefaultProfileID, Name: "default", State: "active"},
				})
			case "/api/profiles/selection":
				writeRemoteCLIJSON(w, http.StatusOK, []contract.ProfileSelection{})
			case "/api/daemon/restarts/rst-test":
				if r.Method != http.MethodGet || r.URL.Query().Get("profile") != "default" ||
					r.URL.Query().Has("all_profiles") {
					t.Errorf("unexpected report request %s %s", r.Method, r.URL)
				}
				writeRemoteCLIJSON(w, http.StatusOK, contract.RestartReport{
					Items: []contract.RestartReportItem{
						{Kind: "terminal", Label: "bun dev", Outcome: "ended", Reason: "port_in_use"},
						{Kind: "turn", Label: "Import orders", Outcome: "needs_you", Reason: "continuation_failed"},
					},
				})
			default:
				t.Errorf("unexpected request %s %s", r.Method, r.URL)
				http.NotFound(w, r)
			}
		}))
		t.Cleanup(server.Close)
		deps := newTestDeps(t, testDaemonHTTPClient(t, server))
		dir := t.TempDir()
		deps.getwd = func() (string, error) { return dir, nil }
		out, _, err := executeRootCommand(t, deps, "daemon", "restarts", "rst-test")
		if err != nil || !strings.Contains(out, "Outro processo usa a porta.") || !strings.Contains(out, "bun dev") ||
			!strings.Contains(out, "O CompozyOS não conseguiu continuar o turno. Tente de novo.") {
			t.Fatalf("human report=%q err=%v", out, err)
		}
		out, _, err = executeRootCommand(t, deps, "daemon", "restarts", "rst-test", "-o", "json")
		var report contract.RestartReport
		if err != nil || json.Unmarshal([]byte(out), &report) != nil || len(report.Items) != 2 ||
			report.Items[0].Reason != "port_in_use" || report.Items[1].Reason != "continuation_failed" {
			t.Fatalf("JSON report=%q err=%v", out, err)
		}
	})
}

func TestRestartCLIIntegration(t *testing.T) {
	t.Parallel()
	t.Run("Should print the HTTP impact without changing its scope or counts (IT-040)", func(t *testing.T) {
		t.Parallel()
		router := gin.New()
		core.RegisterScheduledRestartRoutes(
			router.Group("/api"),
			&core.BaseHandlers{DrainController: restartImpactFixture{}},
		)
		server := httptest.NewServer(router)
		t.Cleanup(server.Close)
		client := testDaemonHTTPClient(t, server)
		want, err := client.RestartImpact(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		out, _, err := executeRootCommand(t, newTestDeps(t, client), "daemon", "restart", "--dry-run", "-o", "json")
		if err != nil {
			t.Fatal(err)
		}
		var got contract.RestartImpact
		if err := json.Unmarshal([]byte(out), &got); err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("CLI impact = %s, HTTP = %+v, err = %v", out, want, err)
		}
	})
	t.Run("Should use the selected restart and cursor for the CLI report (IT-050)", func(t *testing.T) {
		t.Parallel()
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			q := r.URL.Query()
			if r.Method != http.MethodGet || r.URL.Path != "/api/daemon/restarts/rst-test" ||
				q.Get("all_profiles") != "true" ||
				q.Get("limit") != "1" ||
				q.Get("cursor") != "opaque" {
				t.Errorf("unexpected request %s %s", r.Method, r.URL)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			writeRemoteCLIJSON(w, http.StatusOK, contract.RestartReport{
				ID: "rst-test", Counts: contract.RestartCounts{NeedsYou: 2},
				Items: []contract.RestartReportItem{
					{ID: "turn-test", Outcome: "needs_you", Label: "Payments"},
				},
				NextCursor: "more",
			})
		}))
		t.Cleanup(server.Close)
		out, _, err := executeRootCommand(
			t,
			newTestDeps(t, testDaemonHTTPClient(t, server)),
			"daemon",
			"restarts",
			"rst-test",
			"--all-profiles",
			"--limit",
			"1",
			"--cursor",
			"opaque",
			"-o",
			"json",
		)
		if err != nil {
			t.Fatal(err)
		}
		var got contract.RestartReport
		if err := json.Unmarshal(
			[]byte(out),
			&got,
		); err != nil || got.Counts.NeedsYou != 2 || got.NextCursor != "more" || len(got.Items) != 1 ||
			got.Items[0].Label != "Payments" {
			t.Fatalf("report=%s err=%v", out, err)
		}
	})
	t.Run("Should follow the same update across a daemon replacement with --wait (IT-043)", func(t *testing.T) {
		t.Parallel()
		var writes, reads atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			row := contract.ScheduledRestart{
				ID:       "srs-update",
				State:    "waiting",
				Action:   "update",
				Targets:  []contract.SettingsUpdateTarget{"app"},
				Revision: 1,
			}
			switch {
			case r.Method == http.MethodGet && r.URL.Path == contract.ScheduledRestartsPath:
				writeRemoteCLIJSON(w, http.StatusOK, contract.ScheduledRestartResponse{})
				return
			case r.Method == http.MethodPost && r.URL.Path == contract.ScheduledRestartsPath:
				var request contract.ScheduleRestartRequest
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil ||
					request.Action != "update" || !reflect.DeepEqual(request.Targets, row.Targets) {
					t.Errorf("scheduled request = %+v, error = %v", request, err)
					http.Error(w, "invalid request", http.StatusBadRequest)
					return
				}
				writes.Add(1)
				writeRemoteCLIJSON(w, http.StatusAccepted, contract.ScheduledRestartResponse{ScheduledRestart: &row})
				return
			case r.Method == http.MethodGet && r.URL.Path == contract.ScheduledRestartsPath+"/"+row.ID:
				switch reads.Add(1) {
				case 1:
					http.Error(w, "starting", http.StatusServiceUnavailable)
					return
				case 2:
					row.State = "applying"
				default:
					row.State = "applied"
				}
				row.OperationID = "operation-a"
				writeRemoteCLIJSON(w, http.StatusOK, contract.ScheduledRestartResponse{ScheduledRestart: &row})
			default:
				http.NotFound(w, r)
			}
		}))
		t.Cleanup(server.Close)
		cmd := newRootCommand(scheduledAppDeps(t, server))
		cmd.SetArgs([]string{"update", "--when-idle", "--wait", "-o", "json"})
		ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
		defer cancel()
		var out bytes.Buffer
		cmd.SetOut(&out)
		err := cmd.ExecuteContext(ctx)
		if err != nil || reads.Load() != 3 || writes.Load() != 1 {
			t.Fatalf("wait = %q, reads %d, posts %d, error %v", out.String(), reads.Load(), writes.Load(), err)
		}
		var result contract.ScheduledRestartResponse
		if err := json.Unmarshal(out.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if row := result.ScheduledRestart; row == nil || row.ID != "srs-update" || row.State != "applied" ||
			row.OperationID != "operation-a" {
			t.Fatalf("final schedule = %+v", row)
		}
	})
}
