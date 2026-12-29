//go:build integration && !windows

package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/testutil/acpmock"
	e2etest "github.com/compozy/compozy/internal/testutil/e2e"
	"github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/transcript"
)

const (
	swarmJourneyTimeout = 40 * time.Second
	journeyLead         = "billing-lead"
	journeyMember       = "billing-member"
	journeyObjective    = "Migrate the billing pages to the new table"
)

func TestDaemonE2ESwarmRestrictedLead(t *testing.T) {
	t.Parallel()
	t.Run("Should land a two-member swarm through the transcript and CLI [E2E-001]", testSwarmRestrictedLeadJourney)
}

func testSwarmRestrictedLeadJourney(t *testing.T) {
	t.Parallel()
	acpmock.RequireDriver(t)
	gate := filepath.Join(t.TempDir(), "allow-lead-to-return")
	if err := syscall.Mkfifo(gate, 0o600); err != nil {
		t.Fatal(err)
	}
	fixture := filepath.Join(t.TempDir(), "billing-swarm.json")
	writeSessionOriginFixture(t, fixture, billingSwarmFixture(gate))
	h := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
		Workspace:  e2etest.WorkspaceSeedOptions{Root: initWorktreeE2ERepository(t)},
		ConfigSeed: e2etest.ConfigSeedOptions{PermissionMode: config.PermissionModeApproveAll},
		MockAgents: []e2etest.MockAgentSpec{
			{FixturePath: fixture, FixtureAgent: journeyLead, AgentName: journeyLead,
				Tools: []string{tools.ToolIDSessionStatus.String()}},
			{FixturePath: fixture, FixtureAgent: journeyMember, AgentName: journeyMember},
		},
	})
	ctx := t.Context()
	lead, err := h.CreateSession(ctx, contract.CreateSessionRequest{
		AgentName: journeyLead, Name: "Billing", WorkspacePath: h.WorkspaceRoot,
	})
	if err != nil {
		t.Fatal(err)
	}
	assertSwarmSessionToolCallable(t, h, swarmSessionPath(h, lead.ID), false)
	done := make(chan error, 1)
	go func() {
		_, err := h.PromptSession(ctx, lead.ID, "/swarm "+journeyObjective)
		done <- err
	}()
	invoiceCheckout := waitForBillingReports(t, h, gate)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	awaitSwarmState(t, h, lead.ID, "finished")
	assertBillingSwarmFinished(t, ctx, h, lead.ID)
	if _, err := os.Stat(invoiceCheckout); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("invoices working copy still exists or could not be checked: %s, %v", invoiceCheckout, err)
	}
}

// Invariant: an outside agent reads the result of a swarm and the turn of a member from the CLI.
// Owner: the Swarm extension and the session trace on a real daemon. Suite: this file.
func TestDaemonE2ESwarmResult(t *testing.T) {
	t.Parallel()
	t.Run(
		"Should print the result of a closed swarm and the turn of its member [swarm-ui E2E-003]",
		testSwarmResultJourney,
	)
}

func testSwarmResultJourney(t *testing.T) {
	t.Parallel()
	const headline = "The stream now flushes at the end of a turn"
	ctx := t.Context()
	fixture := filepath.Join(t.TempDir(), "swarm-result.json")
	writeSessionOriginFixture(t, fixture, resultSwarmFixture(headline))
	acpmock.RequireDriver(t)
	h := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
		ConfigSeed: e2etest.ConfigSeedOptions{PermissionMode: config.PermissionModeApproveAll},
		MockAgents: []e2etest.MockAgentSpec{
			{FixturePath: fixture, FixtureAgent: journeyLead, AgentName: journeyLead},
			{FixturePath: fixture, FixtureAgent: journeyMember, AgentName: journeyMember},
		},
	})
	lead, err := h.CreateSession(
		ctx, contract.CreateSessionRequest{AgentName: journeyLead, WorkspacePath: h.WorkspaceRoot},
	)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.PromptSession(ctx, lead.ID, "/swarm "+journeyObjective); err != nil {
		t.Fatal(err)
	}
	awaitSwarmState(t, h, lead.ID, "finished")

	member := assertSwarmResult(t, ctx, h, lead.ID)
	var feed struct {
		Messages []struct{ Kind, Headline string }
	}
	invokeSwarmControl(t, ctx, h, lead.ID, "read", `{"kind":"done"}`, &feed)
	if len(feed.Messages) != 1 || feed.Messages[0].Headline != headline {
		t.Fatalf("report of the member = %+v", feed.Messages)
	}
	var trace contract.SessionTraceResponse
	if err := h.CLI.RunJSON(ctx, &trace, "session", "trace", member, "-o", "json"); err != nil {
		t.Fatal(err)
	}
	if len(trace.Turns) == 0 || trace.Turns[0].EndedAt == nil ||
		!slices.ContainsFunc(trace.Turns[0].Calls, func(call transcript.TraceCall) bool {
			return call.ID == "stream-done" && call.Status == transcript.TraceStatusDone
		}) {
		t.Fatalf("trace of the member = %+v", trace)
	}
}

// assertSwarmResult reads the golden path of the result and returns the session of the member.
func assertSwarmResult(t *testing.T, ctx context.Context, h *e2etest.RuntimeHarness, lead string) string {
	t.Helper()
	var status struct {
		State  string
		Result struct {
			Outcome, Sentence, Proof string
			Links                    []struct{ Label, URL string }
			Left                     []struct {
				ID      int
				Title   string
				Handled bool
			}
		}
		Assignments struct{ Total, Finished, Closed int }
		Members     []struct {
			Name      string
			SessionID string `json:"session_id"`
		}
	}
	// The end of the swarm retires its members, and a compact status omits them.
	invokeSwarmControl(t, ctx, h, lead, "status", "{}", &status)
	result := status.Result
	if status.State != "finished" || result.Outcome != "delivered" ||
		result.Sentence != "The last lines of an answer no longer disappear." || result.Proof != "76 checks passed" {
		t.Fatalf("result of the swarm = %+v", status)
	}
	if len(result.Links) != 1 || result.Links[0].Label != "Open the pull request" ||
		result.Links[0].URL != "https://example.com/compozy/pull/2391" {
		t.Fatalf("links of the result = %+v", result.Links)
	}
	if len(result.Left) != 1 || result.Left[0].ID != 1 || result.Left[0].Handled ||
		result.Left[0].Title != "Tell users to restart the app after the update" {
		t.Fatalf("items left for the operator = %+v", result.Left)
	}
	if status.Assignments.Total != 1 || status.Assignments.Finished != 1 || status.Assignments.Closed != 0 {
		t.Fatalf("tasks of the swarm = %+v", status.Assignments)
	}
	for _, member := range status.Members {
		if member.Name == "stream" && member.SessionID != "" {
			return member.SessionID
		}
	}
	t.Fatalf("the status has no session for the member: %+v", status.Members)
	return ""
}

func resultSwarmFixture(headline string) acpmock.Fixture {
	const brief = "Flush the stream at the end of a turn"
	return acpmock.Fixture{
		Version: acpmock.FixtureVersion,
		Agents: []acpmock.AgentFixture{
			{Name: journeyLead, Provider: acpmock.ProviderName, Turns: []acpmock.TurnFixture{
				{Name: "start-stream", Match: acpmock.TurnMatch{RawUserTextContains: journeyObjective},
					Steps: []acpmock.Step{
						billingTool("start", "start", `{"objective":"`+journeyObjective+`","request_id":"stream"}`),
						billingTool(
							"add",
							"add-stream",
							`{"name":"stream","assignment":"Stream flush","brief":"`+brief+`",
							"workspace":"shared","agent":"`+journeyMember+`","request_id":"add-stream"}`,
						),
						{Kind: acpmock.StepKindAssistant, Text: "The member works on the stream."},
					}},
				{
					Name:  "close-stream",
					Match: acpmock.TurnMatch{RawUserTextContains: "Read them with ext__swarm__read."},
					Steps: []acpmock.Step{
						billingTool("read", "read-stream", "{}"),
						billingTool(
							"finish",
							"finish-stream",
							`{"summary":"The stream now flushes at the end of a turn.",
							"outcome":"delivered","result":"The last lines of an answer no longer disappear.",
							"links":[{"label":"Open the pull request","url":"https://example.com/compozy/pull/2391"}],
							"proof":"76 checks passed",
							"left":[{"title":"Tell users to restart the app after the update"}]}`,
						),
					},
				},
			}},
			{Name: journeyMember, Provider: acpmock.ProviderName, Turns: []acpmock.TurnFixture{
				{Name: "flush-stream", Match: acpmock.TurnMatch{RawUserTextContains: brief},
					Steps: []acpmock.Step{
						billingTool("done", "stream-done", `{"summary":"The flush runs before the turn ends.",
							"headline":"`+headline+`","request_id":"stream-done"}`),
					}},
			}},
		},
	}
}

// Invariant: only the operator can change an item that a finished swarm left.
// Owner: daemon tool policy with the Swarm extension. Suite: this file.
func TestDaemonSwarmLeftItems(t *testing.T) {
	t.Parallel()
	t.Run("Should keep mark_handled closed to the lead and open to the operator [IT-003]", testSwarmLeftItems)
}

func testSwarmLeftItems(t *testing.T) {
	t.Parallel()
	const markInput = `{"item":1,"handled":true}`
	ctx := t.Context()
	fixture := filepath.Join(t.TempDir(), "left-items.json")
	writeSessionOriginFixture(t, fixture, acpmock.Fixture{
		Version: acpmock.FixtureVersion,
		Agents: []acpmock.AgentFixture{{Name: journeyLead, Provider: "agy", Turns: []acpmock.TurnFixture{{
			Name: "finish-and-mark", Match: acpmock.TurnMatch{RawUserTextContains: journeyObjective},
			Steps: []acpmock.Step{
				catalogTool(t, "start", "start", `{"objective":"`+journeyObjective+`","request_id":"billing"}`),
				catalogTool(t, "finish", "finish", `{"summary":"The table is ready.","outcome":"delivered",
					"left":[{"title":"Approve the release"}]}`),
				catalogTool(t, "mark_handled", "agent-mark", markInput),
				{Kind: acpmock.StepKindAssistant, Text: "The operator must approve the release."},
			},
		}}}},
	})
	h := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
		ConfigSeed: e2etest.ConfigSeedOptions{PermissionMode: config.PermissionModeApproveAll,
			Providers: map[string]config.ProviderConfig{"agy": acpmock.ProviderConfig(acpmock.RequireDriver(t))}},
		MockAgents: []e2etest.MockAgentSpec{
			{FixturePath: fixture, FixtureAgent: journeyLead, AgentName: journeyLead, ProviderName: "agy"},
		},
	})
	lead, err := h.CreateSession(
		ctx, contract.CreateSessionRequest{AgentName: journeyLead, WorkspacePath: h.WorkspaceRoot},
	)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.PromptSession(ctx, lead.ID, "/swarm "+journeyObjective); err != nil {
		t.Fatal(err)
	}
	awaitSwarmState(t, h, lead.ID, "finished")
	db := openSwarmIntegrationDB(t, h)
	open := func() int {
		return swarmDBCount(t, db, "SELECT COUNT(*) FROM swarm_left WHERE id = 1 AND handled_at IS NULL")
	}

	list := getPaletteFixtureJSON[contract.ToolsResponse](t, ctx, h, swarmSessionPath(h, lead.ID)+"/tools")
	if slices.ContainsFunc(list.Tools, func(tool contract.ToolPayload) bool {
		return tool.Descriptor.ToolID == "ext__swarm__mark_handled"
	}) {
		t.Fatal("the tool list of the lead has mark_handled")
	}
	testutil.Eventually(t, "the gateway denies the call of the lead", swarmJourneyTimeout, func() bool {
		return deniedToolCall(t, h, lead.ID, "agent-mark")
	})
	stdout, stderr, err := h.CLI.RunInDirWithEnv(ctx, h.WorkspaceRoot, map[string]string{
		agentidentity.EnvSessionID: lead.ID, agentidentity.EnvAgent: journeyLead,
	}, "tool", "invoke", "ext__swarm__mark_handled", "--workspace", h.WorkspaceRoot, "--session", lead.ID,
		"--input", markInput, "-o", "json")
	if err == nil || !strings.Contains(stdout+stderr, "tool_denied") ||
		!strings.Contains(stdout+stderr, "visibility_denied") {
		t.Fatalf("CLI call of the lead = %v, stdout=%s, stderr=%s", err, stdout, stderr)
	}
	if open() != 1 {
		t.Fatal("a denied call changed the item")
	}

	var marked struct{ Item, Open int }
	invokeSwarmControl(t, ctx, h, lead.ID, "mark_handled", markInput, &marked)
	if marked.Item != 1 || marked.Open != 0 || open() != 0 {
		t.Fatalf("operator call = %+v", marked)
	}
}

func deniedToolCall(t *testing.T, h *e2etest.RuntimeHarness, session, call string) bool {
	t.Helper()
	page, err := h.SessionEvents(t.Context(), session)
	if err != nil {
		return false
	}
	for _, stored := range page.Events {
		event, err := transcript.UnmarshalAgentEvent(string(stored.Content))
		if err != nil || event.ToolCallID != call || event.ToolStatus() != "failed" {
			continue
		}
		content := string(stored.Content)
		if !strings.Contains(content, "tool_denied") || !strings.Contains(content, "visibility_denied") {
			t.Fatalf("denied call = %s", content)
		}
		return true
	}
	return false
}

// catalogTool calls a Swarm tool through the catalog router. Antigravity lists only core tools.
func catalogTool(t *testing.T, name, id, input string) acpmock.Step {
	t.Helper()
	step := billingTool(name, id, input)
	raw, err := json.Marshal(map[string]any{"tool_id": step.ToolID, "arguments": step.RawInput})
	if err != nil {
		t.Fatal(err)
	}
	step.ToolID, step.RawInput = tools.ToolIDToolCall.String(), raw
	return step
}

func waitForBillingReports(t *testing.T, h *e2etest.RuntimeHarness, gate string) string {
	t.Helper()
	var release *os.File
	testutil.Eventually(t, "lead waits for both billing reports", swarmJourneyTimeout, func() bool {
		var err error
		release, err = os.OpenFile(gate, os.O_WRONLY|syscall.O_NONBLOCK, 0)
		return err == nil
	})
	defer func() {
		if err := release.Close(); err != nil {
			t.Error(err)
		}
	}()
	db := openSwarmIntegrationDB(t, h)
	testutil.Eventually(t, "two members finish their assignments", swarmJourneyTimeout, func() bool {
		return swarmDBCount(t, db, "SELECT COUNT(*) FROM members WHERE assignment_state = 'finished'") == 2
	})
	var path string
	if err := db.QueryRowContext(t.Context(), "SELECT worktree_path FROM members WHERE name = 'invoices'").
		Scan(&path); err != nil || path == "" {
		t.Fatalf("invoices working copy = %q, %v", path, err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("invoices working copy missing before retire: %v", err)
	}
	return path
}

func assertBillingSwarmFinished(t *testing.T, ctx context.Context, h *e2etest.RuntimeHarness, lead string) {
	t.Helper()
	var status struct {
		swarmRecoveryStatus
		Assignments   struct{ Finished, Total int }
		KeptWorktrees []json.RawMessage `json:"kept_worktrees"`
		Members       []struct {
			Name, Kind string
			SessionID  string `json:"session_id"`
		}
	}
	invokeSwarmControl(t, ctx, h, lead, "status", "{}", &status)
	if status.State != "finished" || status.Assignments.Finished != 2 || status.Assignments.Total != 2 ||
		status.Wakes.Outstanding != 0 || len(status.KeptWorktrees) != 0 || len(status.Members) != 3 {
		t.Fatalf("finished billing swarm = %+v", status)
	}
	for _, item := range status.Members {
		if item.Kind != "lead" {
			assertArchivedSwarmMember(t, ctx, h, item.SessionID)
		}
	}
	file, err := os.ReadFile(filepath.Join(h.WorkspaceRoot, "invoice-table.txt"))
	if err != nil || string(file) != "billing table\n" {
		t.Fatalf("invoices commit was not landed: %q, %v", file, err)
	}
}

func billingSwarmFixture(gate string) acpmock.Fixture {
	return acpmock.Fixture{
		Version: acpmock.FixtureVersion,
		Agents: []acpmock.AgentFixture{
			{Name: journeyLead, Provider: acpmock.ProviderName, Turns: []acpmock.TurnFixture{
				{Name: "plan-billing", Match: acpmock.TurnMatch{RawUserTextContains: journeyObjective},
					Steps: []acpmock.Step{
						billingTool("start", "start", `{"objective":"`+journeyObjective+`","request_id":"billing"}`),
						billingTool(
							"plan",
							"plan",
							`{"title":"Billing table","groups":[{"name":"pages","title":"Pages"}]}`,
						),
						billingTool("add", "invoices", `{"name":"invoices","group":"pages","assignment":"Invoices",
							"brief":"Write the invoice table file","workspace":"own","agent":"billing-member","request_id":"invoices"}`),
						billingTool("add", "receipts", `{"name":"receipts","group":"pages","assignment":"Receipts",
							"brief":"Review receipt table consumers","workspace":"own","agent":"billing-member","request_id":"receipts"}`),
						{
							Kind:       acpmock.StepKindCommand,
							Command:    "cat",
							Args:       []string{gate},
							ToolCallID: "wait-billing",
						},
					}},
				{
					Name:  "land-billing",
					Match: acpmock.TurnMatch{RawUserTextContains: "Read them with ext__swarm__read."},
					Steps: billingFinishSteps(),
				},
			}},
			{Name: journeyMember, Provider: acpmock.ProviderName, Turns: []acpmock.TurnFixture{
				{Name: "invoices", Match: acpmock.TurnMatch{RawUserTextContains: "Write the invoice table file"},
					Steps: []acpmock.Step{
						{
							Kind:           acpmock.StepKindCommand,
							Command:        "sh",
							ToolCallID:     "commit-invoices",
							ExpectExitCode: new(0),
							Args: []string{"-ec", `printf 'billing table\n' > invoice-table.txt
git add invoice-table.txt
git -c user.name=Swarm -c user.email=swarm@example.com commit -m 'Migrate invoice table'`},
						},
						billingTool(
							"post",
							"invoices-post",
							`{"text":"Invoice table committed","request_id":"invoices-post"}`,
						),
						billingTool(
							"done",
							"invoices-done",
							`{"summary":"Invoice table is ready","request_id":"invoices-done"}`,
						),
					}},
				{Name: "receipts", Match: acpmock.TurnMatch{RawUserTextContains: "Review receipt table consumers"},
					Steps: []acpmock.Step{
						billingTool(
							"post",
							"receipts-post",
							`{"text":"Receipt consumers reviewed","request_id":"receipts-post"}`,
						),
						billingTool(
							"done",
							"receipts-done",
							`{"summary":"Receipt consumers are ready","request_id":"receipts-done"}`,
						),
					}},
			}},
		},
	}
}

func billingFinishSteps() []acpmock.Step {
	return []acpmock.Step{
		billingTool("read", "read-billing", "{}"),
		{Kind: acpmock.StepKindCommand, Command: "sh", ToolCallID: "merge-invoices", ExpectExitCode: new(0),
			Args: []string{"-ec", `branch=$(git for-each-ref --format='%(refname)' 'refs/heads/swarm/*/invoices')
git merge --ff-only "$branch"`}},
		billingTool("retire", "retire-invoices", `{"name":"invoices"}`),
		billingTool("retire", "retire-receipts", `{"name":"receipts"}`),
		billingTool("finish", "finish-billing", `{"summary":"Billing table migration landed"}`),
	}
}

func billingTool(name, id, input string) acpmock.Step {
	return acpmock.Step{Kind: acpmock.StepKindNativeToolCall, ToolID: "ext__swarm__" + name,
		ToolCallID: id, RawInput: json.RawMessage(input)}
}

func TestDaemonE2ESwarmMemberRestart(t *testing.T) {
	t.Parallel()
	t.Run(
		"Should replace a working member and finish after its new session reports [E2E-001]",
		testSwarmMemberRestartJourney,
	)
}

func testSwarmMemberRestartJourney(t *testing.T) {
	t.Parallel()
	acpmock.RequireDriver(t)
	fixture := filepath.Join(t.TempDir(), "restart.json")
	writeSessionOriginFixture(t, fixture, memberRestartJourneyFixture())
	h := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
		Workspace:  e2etest.WorkspaceSeedOptions{Root: initWorktreeE2ERepository(t)},
		ConfigSeed: e2etest.ConfigSeedOptions{PermissionMode: config.PermissionModeApproveAll},
		MockAgents: []e2etest.MockAgentSpec{
			{FixturePath: fixture, FixtureAgent: journeyLead, AgentName: journeyLead},
			{FixturePath: fixture, FixtureAgent: journeyMember, AgentName: journeyMember},
		},
	})
	ctx := t.Context()
	lead, err := h.CreateSession(
		ctx,
		contract.CreateSessionRequest{AgentName: journeyLead, WorkspacePath: h.WorkspaceRoot},
	)
	if err != nil {
		t.Fatal(err)
	}
	sendSwarmFixturePrompt(t, ctx, h, lead.ID, "/swarm Improve remote scroll")
	db := openSwarmIntegrationDB(t, h)
	var old string
	if err := db.QueryRowContext(ctx, "SELECT session_id FROM members WHERE name='stream'").Scan(&old); err != nil {
		t.Fatal(err)
	}
	testutil.Eventually(t, "the original member works on pacing", swarmJourneyTimeout, func() bool {
		var status contract.SessionStatusResponse
		return swarmDBCount(t, db, "SELECT COUNT(*) FROM messages WHERE text='Testing pacing.'") == 1 &&
			h.HTTPJSON(
				ctx,
				http.MethodGet,
				swarmSessionPath(h, old)+"/status",
				nil,
				&status,
			) == nil && status.ActivePrompt
	})
	sendSwarmFixturePrompt(t, ctx, h, lead.ID, "Restart the scroll investigation")
	awaitSwarmState(t, h, lead.ID, "finished")
	assertArchivedSwarmMember(t, ctx, h, old)
	waitSwarmUserPrompt(t, ctx, h, old, "Try four pacing values.")
	var status struct {
		Members []struct {
			Name, State string
			SessionID   string `json:"session_id"`
			Restarts    int
			Previous    []string `json:"previous_session_ids"`
		}
		Assignments struct{ Finished int }
	}
	invokeSwarmControl(t, ctx, h, lead.ID, "status", "{}", &status)
	if len(status.Members) != 2 || status.Assignments.Finished != 1 {
		t.Fatalf("final roster = %+v", status)
	}
	m := &status.Members[1]
	if m.Name != "stream" || m.State != "retired" || m.Restarts != 1 || m.SessionID == old ||
		!slices.Equal(m.Previous, []string{old}) {
		t.Fatalf("member = %+v", m)
	}
	assertArchivedSwarmMember(t, ctx, h, m.SessionID)
	page, err := h.SessionTranscript(ctx, m.SessionID)
	if err != nil || countSwarmPrompts(page, "You continue as stream: Smooth remote scroll") != 1 ||
		countSwarmPrompts(
			page,
			"Do not tune pacing again.",
		) != 1 || countSwarmPrompts(page, "Try four pacing values.") != 0 {
		t.Fatalf("new context = %+v, %v", page, err)
	}
	var feed struct {
		Messages []struct {
			Author struct{ Name string }
			Text   string
		}
	}
	invokeSwarmControl(t, ctx, h, lead.ID, "read", `{"kind":"done"}`, &feed)
	if len(feed.Messages) != 1 || feed.Messages[0].Author.Name != "stream" ||
		feed.Messages[0].Text != "The stream meets the target." {
		t.Fatalf("report = %+v", feed)
	}
}

func memberRestartJourneyFixture() acpmock.Fixture {
	return acpmock.Fixture{Version: acpmock.FixtureVersion, Agents: []acpmock.AgentFixture{
		{Name: journeyLead, Provider: acpmock.ProviderName, Turns: []acpmock.TurnFixture{
			{
				Name:  "start",
				Match: acpmock.TurnMatch{RawUserTextContains: "Improve remote scroll"},
				Steps: []acpmock.Step{
					billingTool("start", "start", `{"objective":"Improve remote scroll","request_id":"start"}`),
					billingTool(
						"add",
						"add",
						`{"name":"stream","assignment":"Smooth remote scroll","workspace":"own","agent":"`+journeyMember+`","brief":"Try four pacing values.","request_id":"stream"}`,
					),
				},
			},
			{
				Name:  "restart",
				Match: acpmock.TurnMatch{UserText: "Restart the scroll investigation"},
				Steps: []acpmock.Step{
					billingTool(
						"restart",
						"restart",
						`{"name":"stream","brief":"Requirement: at 120 ms round trip and 20 Mbit/s, a scroll shows 20 or more pictures each second.\nState: commit 98e5ae35b, 14.9 pictures each second in CI.\nFailed: four pacing values between 16 and 60 ms. Do not tune pacing again.\nTry: find why a finished picture waits before it is sent. Read-only analysis first, then one commit.\nDone: CI run E2E-014 shows 20 or more. Report to @lead.","request_id":"restart-stream-1"}`,
					),
				},
			},
			{
				Name:  "close",
				Match: acpmock.TurnMatch{RawUserTextContains: "Read them with ext__swarm__read."},
				Steps: []acpmock.Step{
					billingTool("read", "read", "{}"), billingTool("retire", "retire", `{"name":"stream"}`),
					billingTool("finish", "finish", `{"summary":"The stream meets the target."}`),
				},
			},
		}},
		{Name: journeyMember, Provider: acpmock.ProviderName, Turns: []acpmock.TurnFixture{
			{
				Name:  "initial",
				Match: acpmock.TurnMatch{RawUserTextContains: "Try four pacing values."},
				Steps: []acpmock.Step{
					billingTool("post", "working", `{"text":"Testing pacing.","request_id":"working"}`),
					{
						Kind:          acpmock.StepKindDriverControl,
						DriverControl: &acpmock.DriverControlStep{Action: acpmock.DriverControlBlockUntilCancel},
					},
				},
			},
			{
				Name:  "replacement",
				Match: acpmock.TurnMatch{RawUserTextContains: "You continue as stream"},
				Steps: []acpmock.Step{
					billingTool("done", "report", `{"summary":"The stream meets the target.","request_id":"done"}`),
				},
			},
		}},
	}}
}
