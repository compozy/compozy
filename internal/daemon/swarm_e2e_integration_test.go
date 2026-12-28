//go:build integration && !windows

package daemon

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/extensions/swarm"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/config"
	protocol "github.com/compozy/compozy/internal/extensionprotocol"
	"github.com/compozy/compozy/internal/procutil"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/sessionpanel"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/testutil/acpmock"
	e2etest "github.com/compozy/compozy/internal/testutil/e2e"
	"github.com/compozy/compozy/internal/transcript"
	"github.com/compozy/compozy/internal/windowmanager"
)

const swarmIntegrationBrief = "Check invoices against the billing contract."

func TestDaemonSwarmStartAddAndRestore(t *testing.T) {
	t.Parallel()
	t.Run(
		"Should start and prompt an annotated child and preserve the feed across removal and restore",
		func(t *testing.T) {
			t.Parallel()
			driver := acpmock.RequireDriver(t)
			h := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
				ConfigSeed: e2etest.ConfigSeedOptions{
					DefaultProvider: acpmock.ProviderName,
					PermissionMode:  config.PermissionModeApproveAll,
					Providers: map[string]config.ProviderConfig{
						acpmock.ProviderName: acpmock.ProviderConfig(driver),
					},
				},
			})
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
			defer cancel()
			configureSwarmFixture(t, ctx, h, driver)
			lead, err := h.CreateSession(ctx, contract.CreateSessionRequest{
				AgentName: "swarm-member", Name: "Lead", WorkspacePath: h.WorkspaceRoot,
			})
			if err != nil {
				t.Fatal(err)
			}
			assertSwarmCommand(t, ctx, h, lead.ID)
			if _, err := h.PromptSession(ctx, lead.ID, "/swarm:swarm Audit the billing workspace"); err != nil {
				t.Fatal(err)
			}
			swarmID, memberID := assertSwarmFeed(t, ctx, h, lead.ID)
			child, err := h.GetSession(ctx, memberID)
			if err != nil {
				t.Fatal(err)
			}
			want := contract.SessionAnnotationPayload{
				Namespace: swarm.Name,
				Key:       swarmID,
				Kind:      "member",
				Name:      "api",
				Fold:      true,
			}
			if child.Annotation == nil || *child.Annotation != want ||
				child.Lineage == nil || child.Lineage.ParentSessionID != lead.ID {
				t.Fatalf("member = %#v, want child of %s annotated as %#v", child, lead.ID, want)
			}
			testutil.Eventually(t, "member brief and scripted reply", 40*time.Second, func() bool {
				page, err := h.SessionTranscript(ctx, memberID)
				return err == nil && transcriptHasText(page.Entries, "user", swarmIntegrationBrief) &&
					transcriptHasText(page.Entries, "assistant", "Billing brief received.")
			})
			assertSwarmPanel(t, ctx, h, lead.ID, swarmID)
			runSwarmCLI(t, ctx, h, "extension", "remove", swarm.Name, "--permanent")
			runSwarmCLI(t, ctx, h, "extension", "restore", swarm.Name)
			assertSwarmCommand(t, ctx, h, lead.ID)
			restoredSwarm, restoredMember := assertSwarmFeed(t, ctx, h, lead.ID)
			if restoredSwarm != swarmID || restoredMember != memberID {
				t.Fatal("restoring Swarm replaced its durable identities")
			}
		},
	)
}

// The end-to-end fixture exercises manifest activation, the fixed source input, and both tree validators.
func assertSwarmPanel(t *testing.T, ctx context.Context, h *e2etest.RuntimeHarness, lead, swarmID string) {
	t.Helper()
	const panelID = "ext.swarm.swarm"
	root := "/api/workspaces/" + url.PathEscape(h.WorkspaceID) + "/sessions/" + url.PathEscape(lead) + "/panels"
	var panels sessionpanel.PanelListResponse
	if err := h.HTTPJSON(ctx, http.MethodGet, root, nil, &panels); err != nil {
		t.Fatal(err)
	}
	if len(panels.Panels) != 1 || panels.Panels[0].ID != panelID || panels.Panels[0].Icon != "network" {
		t.Fatalf("Swarm panel projection = %+v", panels)
	}

	var read sessionpanel.PanelReadResponse
	path := root + "/" + panelID
	if err := h.HTTPJSON(ctx, http.MethodGet, path+"?tab=overview", nil, &read); err != nil {
		t.Fatal(err)
	}
	partition := string(windowmanager.GlobalDesktopWorkspaceID)
	client := registerViewProgramClientInWorkspace(ctx, t, h, partition, "swarm-panel-test")
	var open sessionpanel.PanelOpenResponse
	request := sessionpanel.PanelOpenRequest{
		AttachmentToken: client.AttachmentToken, ProtocolVersion: 1, Capabilities: []string{"resync"},
	}
	doViewProgramJSON(t, ctx, h, http.MethodPost, path+"/open", request, "", http.StatusCreated, &open, partition)
	defer closeViewProgram(t, ctx, h, open.ViewSession, client.AttachmentToken)
	if read.Tree == nil || read.Tree.Header == nil || open.FirstFrame.Payload == nil ||
		open.FirstFrame.Payload.Panel == nil || open.FirstFrame.Payload.Panel.Header == nil {
		t.Fatalf("missing tree in read = %+v or open = %+v", read, open)
	}
	fromSource, fromProgram := read.Tree.Header, open.FirstFrame.Payload.Panel.Header
	if fromSource.ID != swarmID || fromProgram.ID != swarmID || fromSource.Title != fromProgram.Title ||
		len(fromProgram.Menu) != 2 || fromProgram.Menu[0].Tool != "ext__swarm__stop" ||
		fromProgram.Menu[0].Confirm == nil || fromProgram.Menu[1].Tool != "ext__swarm__finish" ||
		fromProgram.Menu[1].Confirm == nil {
		t.Fatalf("Swarm panel headers: source = %+v; program = %+v", fromSource, fromProgram)
	}
	assertSwarmPanelView(t, ctx, h, &open, client.AttachmentToken, "member:"+swarmID+":api")
	assertSwarmPanelReads(t, ctx, h, path, lead, swarmID)
}

// assertSwarmPanelView drives one live view through the event route and the stream [IT-009, IT-021].
func assertSwarmPanelView(
	t *testing.T, ctx context.Context, h *e2etest.RuntimeHarness, open *sessionpanel.PanelOpenResponse,
	token, member string,
) {
	t.Helper()
	shows := func(want string) func(*protocol.Panel) bool {
		return func(tree *protocol.Panel) bool {
			return len(tree.Tabs) == 4 && !slices.ContainsFunc(tree.Tabs, func(tab protocol.PanelTab) bool {
				return tab.Deferred == (tab.ID == want) || (len(tab.Blocks) > 0) != (tab.ID == want)
			})
		}
	}
	if tree := open.FirstFrame.Payload.Panel; !shows("overview")(tree) {
		t.Fatalf("first frame tabs = %+v", tree.Tabs)
	}
	view := contract.CmdPaletteViewSessionOpenResponse{ViewSession: open.ViewSession, StreamToken: open.StreamToken}
	seq := open.LastEventSeq
	// A new stream starts with the full tree, so each step is also a reconnect.
	follow := func(handler string, arg any, done func(*protocol.Panel) bool) {
		t.Helper()
		sent := false
		testutil.Eventually(t, "the live panel answers "+handler, 20*time.Second, func() bool {
			response, reader := openViewProgramStream(t, ctx, h, view)
			frame := readViewProgramFrame(t, reader)
			closeViewProgramBody(t, response.Body)
			if frame.Payload == nil || frame.Payload.Panel == nil {
				return false
			}
			if done(frame.Payload.Panel) {
				return true
			}
			if !sent {
				seq++
				sent = sendSwarmPanelEvent(
					t,
					ctx,
					h,
					view.ViewSession,
					token,
					contract.CmdPaletteViewSessionEventRequest{
						Handler: handler, Args: []any{arg}, Revision: frame.Revision, Seq: seq,
					},
				)
			}
			return false
		})
	}
	hasMember := func(tree *protocol.Panel) bool {
		return tree.Detail != nil && tree.Detail.Ref == member && tree.Detail.Error == nil &&
			len(tree.Detail.Blocks) > 0 && shows("")(tree)
	}
	for _, tab := range []string{"activity", "messages", "overview"} {
		follow("tab.select", tab, shows(tab))
		follow("part", map[string]any{"ref": member}, hasMember)
		follow("part", map[string]any{"ref": member, "close": true}, shows(tab))
	}
	follow("part", map[string]any{"ref": member + "-unknown"}, func(tree *protocol.Panel) bool {
		return tree.Detail != nil && tree.Detail.Error != nil && len(tree.Detail.Blocks) == 0
	})
	follow("part", map[string]any{"ref": member}, hasMember)
}

// sendSwarmPanelEvent returns false when the daemon refuses the event, for example after a newer frame.
func sendSwarmPanelEvent(
	t *testing.T, ctx context.Context, h *e2etest.RuntimeHarness, view, token string,
	event contract.CmdPaletteViewSessionEventRequest,
) bool {
	t.Helper()
	body, err := json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}
	path := "/api/cmd-palette/view-sessions/" + url.PathEscape(view) + "/events"
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, h.HTTPURL(path), bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Compozy-Client-Token", token)
	response, err := h.HTTPClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	closeViewProgramBody(t, response.Body)
	return response.StatusCode == http.StatusAccepted
}

// assertSwarmPanelReads compares the host read and the direct tool read of the same parts [IT-021].
func assertSwarmPanelReads(
	t *testing.T, ctx context.Context, h *e2etest.RuntimeHarness, path, lead, swarmID string,
) {
	t.Helper()
	const seq = 900
	// Each character takes six bytes in JSON, so the text needs more than one chunk.
	long := strings.Repeat("<", 30<<10)
	stageSwarmRecovery(t, h, `INSERT INTO messages (swarm_id, seq, author_name, author_kind, kind, text)
		VALUES (?, ?, 'api', 'member', 'note', ?)`, swarmID, seq, long)
	host := func(query url.Values) *protocol.Panel {
		t.Helper()
		var read sessionpanel.PanelReadResponse
		if err := h.HTTPJSON(ctx, http.MethodGet, path+"?"+query.Encode(), nil, &read); err != nil {
			t.Fatal(err)
		}
		return read.Tree
	}
	direct := func(query url.Values) *protocol.Panel {
		t.Helper()
		input := map[string]string{"session_id": lead}
		for key := range query {
			input[key] = query.Get(key)
		}
		wire, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		var read protocol.PanelSourceResult
		invokeSwarmControl(t, ctx, h, lead, "panel_read", string(wire), &read)
		return read.Tree
	}
	for name, read := range map[string]func(url.Values) *protocol.Panel{"host": host, "direct tool": direct} {
		var text strings.Builder
		chunks := 0
		for cursor, more := "", true; more && chunks < 16; chunks++ {
			query := url.Values{"part": {"text:" + swarmID + ":message:" + strconv.Itoa(seq)}}
			if cursor != "" {
				query.Set("cursor", cursor)
			}
			tree := read(query)
			if tree == nil || tree.Part == nil {
				t.Fatalf("%s read of a text = %+v", name, tree)
			}
			text.WriteString(tree.Part.Text)
			cursor, more = tree.Part.Next, tree.Part.Next != ""
		}
		if chunks < 2 || text.String() != long {
			t.Fatalf("%s read gave %d chunks and %d bytes, want %d bytes", name, chunks, text.Len(), len(long))
		}
		if tree := read(url.Values{"part": {"member:" + swarmID + ":api"}}); tree == nil || tree.Detail == nil ||
			len(tree.Detail.Blocks) == 0 {
			t.Fatalf("%s read of a member = %+v", name, tree)
		}
		if tree := read(
			url.Values{"tab": {"progress"}},
		); tree == nil || len(tree.Tabs) != 5 ||
			len(tree.Warnings) != 1 {
			t.Fatalf("%s read of Progress = %+v", name, tree)
		}
	}
}

func configureSwarmFixture(
	t *testing.T, ctx context.Context, h *e2etest.RuntimeHarness, driver string, extra ...acpmock.TurnFixture,
) {
	t.Helper()
	configureSwarmCheckoutFixture(t, ctx, h, driver, "shared", extra...)
}

func configureSwarmCheckoutFixture(
	t *testing.T, ctx context.Context, h *e2etest.RuntimeHarness, driver, checkout string, extra ...acpmock.TurnFixture,
) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "swarm-fixture.json")
	writeSessionOriginFixture(t, path, acpmock.Fixture{
		Version: acpmock.FixtureVersion,
		Agents: []acpmock.AgentFixture{{
			Name: "swarm-member", Provider: acpmock.ProviderName,
			Turns: append([]acpmock.TurnFixture{
				{
					Name: "lead", Match: acpmock.TurnMatch{UserTextContains: "Audit the billing workspace"},
					Steps: []acpmock.Step{
						{
							Kind:       acpmock.StepKindNativeToolCall,
							ToolID:     "ext__swarm__start",
							ToolCallID: "start",
							RawInput: json.RawMessage(
								`{"objective":"Audit the billing workspace","request_id":"start"}`,
							),
						},
						{
							Kind:       acpmock.StepKindNativeToolCall,
							ToolID:     "ext__swarm__add",
							ToolCallID: "add",
							RawInput: json.RawMessage(
								`{"name":"api","assignment":"Check invoices","workspace":"` + checkout + `",
								"brief":"` + swarmIntegrationBrief + `","request_id":"add"}`,
							),
						},
						{Kind: acpmock.StepKindAssistant, Text: "Lead finished provisioning."},
					},
				},
				{
					Name: "member", Match: acpmock.TurnMatch{UserTextContains: swarmIntegrationBrief},
					Steps: []acpmock.Step{{Kind: acpmock.StepKindAssistant, Text: "Billing brief received."}},
				},
			}, extra...),
		}},
	})
	configureExtensionAgentFixture(t, ctx, h, extensionAgentFixtureConfig{
		DriverPath: driver, FixturePath: path, FixtureAgentName: "swarm-member", ExtensionAgentName: "swarm-member",
		DiagnosticsPath: filepath.Join(h.HomePaths.LogsDir, "swarm-fixture.jsonl"),
	})
}

func TestDaemonSwarmRetire(t *testing.T) {
	t.Parallel()
	t.Run("Should stop and archive a member and remove its landed checkout [IT-011]", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
		defer cancel()
		driver := acpmock.RequireDriver(t)
		h := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
			Workspace: e2etest.WorkspaceSeedOptions{Root: initWorktreeE2ERepository(t)},
			ConfigSeed: e2etest.ConfigSeedOptions{
				DefaultProvider: acpmock.ProviderName,
				PermissionMode:  config.PermissionModeApproveAll,
				Providers: map[string]config.ProviderConfig{
					acpmock.ProviderName: acpmock.ProviderConfig(driver),
				},
			},
		})
		configureSwarmCheckoutFixture(t, ctx, h, driver, "own")
		lead, member := startIntegrationSwarm(t, ctx, h)
		child, err := h.GetSession(ctx, member)
		if err != nil || child.WorktreeID == "" {
			t.Fatalf("member checkout = %#v, %v", child, err)
		}
		db := openSwarmIntegrationDB(t, h)
		var path, branch string
		if err := db.QueryRowContext(ctx, "SELECT worktree_path, branch FROM members WHERE session_id = ?", member).
			Scan(&path, &branch); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("member checkout was not created: %v", err)
		}
		if branch == "" ||
			strings.TrimSpace(runWorktreeE2EGit(t, ctx, h.WorkspaceRoot, "branch", "--list", branch)) == "" {
			t.Fatalf("expected a local branch for the new member: %q", branch)
		}
		pid := startSwarmMemberProcess(ctx, t, h, member)
		owned := waitForSwarmMemberProcess(ctx, t, h, member, pid)
		var result struct {
			State    string `json:"state"`
			Worktree struct {
				Removed bool `json:"removed"`
			} `json:"worktree"`
		}
		invokeSwarmControl(t, ctx, h, lead, "retire", `{"name":"api"}`, &result)
		if result.State != "retired" || !result.Worktree.Removed {
			t.Fatalf("retire result = %#v", result)
		}
		assertArchivedSwarmMember(t, ctx, h, member)
		observed, err := procutil.InspectProcess(owned.PID)
		if !errors.Is(err, procutil.ErrProcessIdentityGone) &&
			(err != nil || (!observed.Zombie && observed.StartedAt.Equal(owned.StartedAt))) {
			t.Fatalf("retired member still owns a live process: %+v, %v", observed, err)
		}
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("retired member checkout at %s still present or cannot be read: %v", path, err)
		}
		if remaining := runWorktreeE2EGit(t, ctx, h.WorkspaceRoot, "branch", "--list", branch); remaining != "" {
			t.Fatalf("landed Swarm branch is still present: %s", remaining)
		}
	})
}

// Model the long-lived process a member leaves behind. Use the same scope
// markers the daemon passes to a provider process, then assert the real
// scanner observes exactly this PID before trying to retire the member.
func startSwarmMemberProcess(ctx context.Context, t *testing.T, h *e2etest.RuntimeHarness, member string) int {
	t.Helper()
	cmd := exec.CommandContext(ctx, "sleep", "180")
	cmd.Env = append(os.Environ(), "COMPOZY_HOME="+h.HomePaths.HomeDir, "COMPOZY_SESSION_ID="+member,
		"COMPOZY_PROFILE_ID="+store.DefaultProfileID, "COMPOZY_WORKSPACE_ID="+h.WorkspaceID)
	procutil.ConfigureCommandProcessGroup(cmd)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
			t.Errorf("stop Swarm member process fixture: %v", err)
		}
		if err := cmd.Wait(); err != nil {
			if _, ok := errors.AsType[*exec.ExitError](err); !ok {
				t.Errorf("wait for Swarm member process fixture: %v", err)
			}
		}
	})
	return cmd.Process.Pid
}

func waitForSwarmMemberProcess(
	ctx context.Context, t *testing.T, h *e2etest.RuntimeHarness, member string, pid int,
) contract.SessionProcessPayload {
	t.Helper()
	var owned contract.SessionProcessPayload
	path := swarmSessionPath(h, member) + "/processes"
	testutil.Eventually(t, "member process is attributed to the Swarm session", 20*time.Second, func() bool {
		var listed contract.SessionProcessesResponse
		if err := h.HTTPJSON(ctx, http.MethodGet, path, nil, &listed); err != nil {
			return false
		}
		for _, item := range listed.Items {
			if item.PID == pid {
				owned = item
				return true
			}
		}
		return false
	})
	return owned
}

func startIntegrationSwarm(t *testing.T, ctx context.Context, h *e2etest.RuntimeHarness) (string, string) {
	t.Helper()
	lead, err := h.CreateSession(ctx, contract.CreateSessionRequest{
		AgentName: "swarm-member", Name: "Lead", WorkspacePath: h.WorkspaceRoot,
	})
	if err != nil {
		t.Fatal(err)
	}
	sendSwarmFixturePrompt(t, ctx, h, lead.ID, "/swarm:swarm Audit the billing workspace")
	_, member := assertSwarmFeed(t, ctx, h, lead.ID)
	waitSwarmReply(t, ctx, h, member, "Billing brief received.")
	waitSwarmIdle(t, ctx, h, member)
	return lead.ID, member
}

func invokeSwarmControl(
	t *testing.T, ctx context.Context, h *e2etest.RuntimeHarness, lead, tool, input string, result any,
) {
	t.Helper()
	stdout, stderr, err := h.CLI.RunInDir(ctx, h.WorkspaceRoot, "tool", "invoke", "ext__swarm__"+tool,
		"--workspace", h.WorkspaceRoot, "--session", lead, "--input", input, "-o", "json")
	if err != nil {
		t.Fatalf("swarm %s: %v, stdout=%s, stderr=%s", tool, err, stdout, stderr)
	}
	var envelope struct {
		Status string `json:"status"`
		Result struct {
			Structured json.RawMessage `json:"structured"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(stdout), &envelope); err != nil || envelope.Status != "completed" {
		t.Fatalf("swarm %s returned %s, decode error = %v", tool, stdout, err)
	}
	if err := json.Unmarshal(envelope.Result.Structured, result); err != nil {
		t.Fatalf("swarm %s result = %s, decode error = %v", tool, envelope.Result.Structured, err)
	}
}

func assertArchivedSwarmMember(t *testing.T, ctx context.Context, h *e2etest.RuntimeHarness, member string) {
	t.Helper()
	item, err := h.GetSession(ctx, member)
	if err != nil || item.ArchivedAt == nil || item.State != session.StateStopped {
		t.Fatalf("retired member = %#v, %v", item, err)
	}
	var catalog contract.SessionCatalogResponse
	path := "/api/sessions?workspace_id=" + url.QueryEscape(h.WorkspaceID)
	if err := h.HTTPJSON(ctx, http.MethodGet, path, nil, &catalog); err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(catalog.Sessions, func(item contract.SessionPayload) bool { return item.ID == member }) {
		t.Fatalf("archived member %s is in the active catalog", member)
	}
}

func assertSwarmCommand(t *testing.T, ctx context.Context, h *e2etest.RuntimeHarness, sessionID string) {
	t.Helper()
	path := "/api/workspaces/" + url.PathEscape(h.WorkspaceID) + "/sessions/" + url.PathEscape(sessionID) + "/commands"
	var catalog contract.SessionCommandsResponse
	if err := h.HTTPJSON(ctx, http.MethodGet, path, nil, &catalog); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(catalog.Commands, func(item contract.SessionCommandPayload) bool {
		return item.Available && (item.CanonicalToken == "/swarm" || item.CanonicalToken == "/swarm:swarm")
	}) {
		t.Fatalf("no available bundled swarm command in %v", catalog.Commands)
	}
}

func assertSwarmFeed(t *testing.T, ctx context.Context, h *e2etest.RuntimeHarness, lead string) (string, string) {
	t.Helper()
	db := openSwarmProfileDB(t, h, store.DefaultProfileID, true)
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	var swarmID, memberID, brief string
	err := db.QueryRowContext(ctx, `SELECT s.id, m.session_id, b.text FROM swarms s
		JOIN members m ON m.swarm_id=s.id AND m.name='api'
		JOIN messages b ON b.swarm_id=s.id AND b.seq=m.brief_seq AND b.kind='brief'
		WHERE s.lead_session_id=? AND s.state='open' AND m.state='live'`, lead).Scan(&swarmID, &memberID, &brief)
	if err != nil || brief != swarmIntegrationBrief {
		t.Fatalf("read original brief %q: %v", brief, err)
	}
	return swarmID, memberID
}

func openSwarmIntegrationDB(t *testing.T, h *e2etest.RuntimeHarness) *sql.DB {
	t.Helper()
	db := openSwarmProfileDB(t, h, store.DefaultProfileID, true)
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	return db
}

const defaultSwarmSQLiteBusyTimeout = 5 * time.Second

func openSwarmProfileDB(t *testing.T, h *e2etest.RuntimeHarness, profile string, readOnly bool) *sql.DB {
	t.Helper()
	dir, err := h.HomePaths.ExtensionDataPath(swarm.Name, h.WorkspaceID, profile)
	if err != nil {
		t.Fatal(err)
	}
	return openSwarmSQLite(t, filepath.Join(dir, "swarm.db"), readOnly, defaultSwarmSQLiteBusyTimeout)
}

func openSwarmSQLite(t *testing.T, path string, readOnly bool, busyTimeout time.Duration) *sql.DB {
	t.Helper()
	if busyTimeout <= 0 {
		busyTimeout = defaultSwarmSQLiteBusyTimeout
	}
	normalized := filepath.ToSlash(path)
	if !strings.HasPrefix(normalized, "/") {
		normalized = "/" + normalized
	}
	filename := url.URL{Scheme: "file", Path: normalized}
	query := filename.Query()
	query.Add("_pragma", "busy_timeout("+strconv.FormatInt(busyTimeout.Milliseconds(), 10)+")")
	query.Add("_pragma", "foreign_keys(1)")
	if readOnly {
		query.Set("mode", "ro")
	} else {
		query.Set("mode", "rw")
		query.Set("_txlock", "immediate")
	}
	filename.RawQuery = query.Encode()
	db, err := sql.Open("sqlite", filename.String())
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	return db
}

func runSwarmCLI(t *testing.T, ctx context.Context, h *e2etest.RuntimeHarness, args ...string) {
	t.Helper()
	if stdout, stderr, err := h.CLI.Run(ctx, args...); err != nil {
		t.Fatalf("CLI %v = %v, stdout=%s, stderr=%s", args, err, stdout, stderr)
	}
}

func transcriptHasText(entries []transcript.Entry, role, want string) bool {
	for _, entry := range entries {
		if entry.Message.Role == role &&
			slices.ContainsFunc(entry.Message.Parts, func(part transcript.UIMessagePart) bool {
				return strings.Contains(part.Text, want)
			}) {
			return true
		}
	}
	return false
}

// The active lead invokes restart. The CLI operator can inspect and retire the member.
func TestDaemonSwarmMemberRestart(t *testing.T) {
	t.Parallel()
	for _, land := range []bool{false, true} {
		name := "Should retain an unfinished checkout after restart [IT-005]"
		if land {
			name = "Should remove a landed checkout after restart [IT-005]"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
			defer cancel()
			h, lead, member := startRestartSwarm(t, ctx)
			db := openSwarmIntegrationDB(t, h)
			var path string
			if err := db.QueryRowContext(ctx, "SELECT worktree_path FROM members WHERE session_id=?", member).
				Scan(&path); err != nil {
				t.Fatal(err)
			}
			original, err := h.GetSession(ctx, member)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(path, "first"), []byte("durable\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			runWorktreeE2EGit(t, ctx, path, "add", "first")
			runWorktreeE2EGit(t, ctx, path, "commit", "-m", "Record the original work")
			head := runWorktreeE2EGit(t, ctx, path, "rev-parse", "HEAD")
			runWorktreeE2EGit(t, ctx, path, "switch", "-c", "topic")
			pending := filepath.Join(path, "pending")
			if err := os.WriteFile(pending, []byte("unfinished\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			next := restartIntegrationMember(t, ctx, h, lead, member, "one")
			current, err := h.GetSession(ctx, next)
			if err != nil || current.WorktreeID == "" || current.WorktreeID != original.WorktreeID {
				t.Fatalf("replacement = %+v, %v", current, err)
			}
			if runWorktreeE2EGit(t, ctx, path, "rev-parse", "HEAD") != head ||
				strings.TrimSpace(runWorktreeE2EGit(t, ctx, path, "branch", "--show-current")) != "topic" {
				t.Fatal("restart changed HEAD")
			}
			if data, err := os.ReadFile(pending); err != nil || string(data) != "unfinished\n" {
				t.Fatalf("pending = %q, %v", data, err)
			}
			waitSwarmUserPrompt(t, ctx, h, next, path+" (branch topic, 1 uncommitted file)")
			if land {
				sendSwarmFixturePrompt(t, ctx, h, next, "Commit pending work")
				runWorktreeE2EGit(t, ctx, h.WorkspaceRoot, "merge", "--ff-only", "topic")
				if data, err := os.ReadFile(
					filepath.Join(h.WorkspaceRoot, "pending"),
				); err != nil ||
					string(data) != "unfinished\n" {
					t.Fatalf("landed = %q, %v", data, err)
				}
			}
			var result struct {
				Worktree struct {
					Removed bool
					Path    string
					Kept    string `json:"kept_reason"`
				}
			}
			invokeSwarmControl(t, ctx, h, lead, "retire", `{"name":"api"}`, &result)
			_, err = os.Stat(path)
			if result.Worktree.Removed != land || land && !errors.Is(err, os.ErrNotExist) ||
				!land &&
					(err != nil || result.Worktree.Path != path || result.Worktree.Kept != "worktree_dirty_requires_force") {
				t.Fatalf("retire = %+v, path error = %v", result, err)
			}
		})
	}
	t.Run("Should terminate the original process and archive each session in order [IT-006]", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
		defer cancel()
		h, lead, old := startRestartSwarm(t, ctx)
		pid := startSwarmMemberProcess(ctx, t, h, old)
		owned := waitForSwarmMemberProcess(ctx, t, h, old, pid)
		first := restartIntegrationMember(t, ctx, h, lead, old, "one")
		observed, err := procutil.InspectProcess(owned.PID)
		if !errors.Is(err, procutil.ErrProcessIdentityGone) &&
			(err != nil || !observed.Zombie && observed.StartedAt.Equal(owned.StartedAt)) {
			t.Fatalf("process still active = %+v, %v", observed, err)
		}
		second := restartIntegrationMember(t, ctx, h, lead, first, "two")
		var result struct{ State string }
		invokeSwarmControl(t, ctx, h, lead, "retire", `{"name":"api"}`, &result)
		if result.State != "retired" {
			t.Fatalf("retire = %+v", result)
		}
		assertArchivedSwarmMember(t, ctx, h, second)
	})
}

func startRestartSwarm(t *testing.T, ctx context.Context) (*e2etest.RuntimeHarness, string, string) {
	t.Helper()
	driver := acpmock.RequireDriver(t)
	h := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
		Workspace: e2etest.WorkspaceSeedOptions{Root: initWorktreeE2ERepository(t)},
		ConfigSeed: e2etest.ConfigSeedOptions{
			DefaultProvider: acpmock.ProviderName,
			PermissionMode:  config.PermissionModeApproveAll,
			Providers:       map[string]config.ProviderConfig{acpmock.ProviderName: acpmock.ProviderConfig(driver)},
		},
	})
	var extra []acpmock.TurnFixture
	for _, key := range []string{"one", "two"} {
		extra = append(
			extra,
			acpmock.TurnFixture{
				Name:  "restart-" + key,
				Match: acpmock.TurnMatch{UserText: "Restart API " + key},
				Steps: []acpmock.Step{
					billingTool(
						"restart",
						"restart-"+key,
						`{"name":"api","brief":"Review existing files.","request_id":"`+key+`"}`,
					),
				},
			},
		)
	}
	extra = append(
		extra,
		acpmock.TurnFixture{Name: "replacement", Match: acpmock.TurnMatch{UserTextContains: "Review existing files."},
			Steps: []acpmock.Step{{Kind: acpmock.StepKindAssistant, Text: "Existing files reviewed."}}},
		acpmock.TurnFixture{
			Name:  "commit",
			Match: acpmock.TurnMatch{UserText: "Commit pending work"},
			Steps: []acpmock.Step{
				{Kind: acpmock.StepKindCommand, Command: "sh", ToolCallID: "commit-pending", ExpectExitCode: new(0),
					Args: []string{"-ec", "git add pending && git commit -m 'Complete pending work'"}},
			},
		},
	)
	configureSwarmCheckoutFixture(t, ctx, h, driver, "own", extra...)
	lead, member := startIntegrationSwarm(t, ctx, h)
	return h, lead, member
}

func restartIntegrationMember(
	t *testing.T,
	ctx context.Context,
	h *e2etest.RuntimeHarness,
	lead, old, key string,
) string {
	t.Helper()
	sendSwarmFixturePrompt(t, ctx, h, lead, "Restart API "+key)
	var next string
	db := openSwarmIntegrationDB(t, h)
	const query = `SELECT session_id FROM member_restarts
 WHERE previous_session_id=? AND state='done' AND delivery='sent'`
	if err := db.QueryRowContext(ctx, query, old).
		Scan(&next); err != nil ||
		next == old {
		t.Fatalf("restart of %s = %q, %v", old, next, err)
	}
	assertArchivedSwarmMember(t, ctx, h, old)
	waitSwarmReply(t, ctx, h, next, "Existing files reviewed.")
	waitSwarmIdle(t, ctx, h, next)
	return next
}
