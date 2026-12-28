//go:build integration && !windows

package daemon

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/extensions/swarm"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/config"
	protocol "github.com/compozy/compozy/internal/extensionprotocol"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/sessionpanel"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/testutil/acpmock"
	e2etest "github.com/compozy/compozy/internal/testutil/e2e"
	"github.com/compozy/compozy/internal/transcript"
)

const (
	recoveryWake     = "@api Check the recovered invoice."
	retryStartPrompt = "Retry the interrupted start"
	replayedWake     = "New messages from #1"
	spendPrompt      = "Check the invoice totals"
)

type swarmRecoveryStatus struct {
	SwarmID    string `json:"swarm_id"`
	State      string `json:"state"`
	PauseCause string `json:"pause_cause"`
	Wakes      struct {
		Outstanding int `json:"outstanding"`
		Lost        int `json:"lost"`
	} `json:"wakes"`
}

func TestDaemonSwarmReconciliation(t *testing.T) {
	t.Parallel()
	for _, step := range []int{2, 3} {
		t.Run(fmt.Sprintf("Should recover a member restart after step %d [IT-004]", step), func(t *testing.T) {
			t.Parallel()
			testSwarmMemberRecovery(t, step)
		})
	}
	t.Run("Should resume Swarm setup after Antigravity ends a turn with a gateway warning", testSwarmAgyRecovery)
	t.Run("Should recover wake reservations and admission receipts after restart [IT-012]", testSwarmRestartRecovery)
	t.Run("Should fence lead stops, recover an archived lead at its limit and repair a start [IT-013, swarm-ui IT-023]",
		testSwarmLeadRecovery)
	t.Run("Should recover an open swarm after disable and enable [IT-021]", testSwarmDisableRecovery)
	t.Run("Should reconcile a stored non-default profile before making any profile request", testSwarmProfileRecovery)
	t.Run("Should show the outcome and open items of the lead in the catalog [swarm-ui IT-013, IT-014]",
		testSwarmLeadOutcome)
}

func testSwarmAgyRecovery(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	fixture := filepath.Join(t.TempDir(), "agy-swarm.json")
	writeSessionOriginFixture(t, fixture, acpmock.Fixture{
		Version: acpmock.FixtureVersion,
		Agents: []acpmock.AgentFixture{
			{Name: journeyLead, Provider: "agy", Turns: []acpmock.TurnFixture{
				{Name: "interrupted", Match: acpmock.TurnMatch{RawUserTextContains: journeyObjective},
					Steps: []acpmock.Step{
						catalogTool(t, "start", "start", `{"objective":"`+journeyObjective+`","request_id":"billing"}`),
						{Kind: acpmock.StepKindAssistant, Text: "\n⚠ Request contains an invalid argument.\n"},
					}},
				{Name: "resume", Match: acpmock.TurnMatch{RawUserTextContains: "Updates for the lead"},
					Steps: []acpmock.Step{
						catalogTool(t, "status", "status", "{}"),
						catalogTool(t, "plan", "plan", `{"groups":[{"name":"checks","title":"Checks"}]}`),
						catalogTool(t, "add", "api", `{"name":"api","group":"checks","assignment":"Check invoices",
							"brief":"`+swarmIntegrationBrief+`","workspace":"shared","agent":"billing-member",
							"runtime":{"provider":"acpmock"},"request_id":"api"}`),
						{Kind: acpmock.StepKindAssistant, Text: "Member admitted."},
					}},
			}},
			{Name: journeyMember, Provider: acpmock.ProviderName, Turns: []acpmock.TurnFixture{
				{Name: "member", Match: acpmock.TurnMatch{RawUserTextContains: swarmIntegrationBrief},
					Steps: []acpmock.Step{{Kind: acpmock.StepKindAssistant, Text: "Brief received."}}},
			}},
		},
	})
	h := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
		ConfigSeed: e2etest.ConfigSeedOptions{PermissionMode: config.PermissionModeApproveAll,
			Providers: map[string]config.ProviderConfig{"agy": acpmock.ProviderConfig(acpmock.RequireDriver(t))}},
		MockAgents: []e2etest.MockAgentSpec{
			{FixturePath: fixture, FixtureAgent: journeyLead, AgentName: journeyLead, ProviderName: "agy"},
			{FixturePath: fixture, FixtureAgent: journeyMember, AgentName: journeyMember},
		},
	})
	lead, err := h.CreateSession(
		ctx,
		contract.CreateSessionRequest{AgentName: journeyLead, WorkspacePath: h.WorkspaceRoot},
	)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.PromptSession(ctx, lead.ID, "/swarm "+journeyObjective); err != nil {
		t.Fatal(err)
	}
	testutil.Eventually(t, "lead resumes planning before the ordinary stall timeout", swarmJourneyTimeout, func() bool {
		page, err := h.SessionTranscript(ctx, lead.ID)
		return err == nil && transcriptHasText(page.Entries, "assistant", "Member admitted.")
	})
	assertSwarmFeed(t, ctx, h, lead.ID)
}

func testSwarmProfileRecovery(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	h, _ := startSwarmWakeHarness(t, ctx)
	startIntegrationSwarm(t, ctx, h)
	var profile contract.Profile
	if err := h.UDSJSON(ctx, http.MethodPost, "/api/profiles",
		contract.CreateProfileRequest{Name: "swarm-recovery"}, &profile); err != nil {
		t.Fatal(err)
	}
	runSwarmCLI(t, ctx, h, "extension", "disable", swarm.Name)
	if err := h.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	dir, err := h.HomePaths.ExtensionDataPath(swarm.Name, h.WorkspaceID, profile.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	stageProfileSwarmRecovery(
		t.Context(),
		t,
		h,
		store.DefaultProfileID,
		"VACUUM INTO ?",
		filepath.Join(dir, "swarm.db"),
	)
	stageProfileSwarmRecovery(t.Context(), t, h, profile.ID, `INSERT INTO swarms
		(id, workspace_id, lead_session_id, objective, title, state, request_id,
		 limit_live_members, helpers_enabled, stall_minutes, created_at)
		VALUES ('sw_alt_abandoned', ?, 'sess_nonexistent', 'Repair', 'Repair', 'starting',
		 'alt-abandoned', 8, 1, 5, '2000-01-01T00:00:00.000Z')`, h.WorkspaceID)
	h.Restart(t)
	db := openSwarmSQLite(t, filepath.Join(dir, "swarm.db"), true, defaultSwarmSQLiteBusyTimeout)
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	testutil.Eventually(
		t,
		"non-default profile discards an expired start without a profile request",
		45*time.Second,
		func() bool {
			return swarmDBCount(t, db, "SELECT COUNT(*) FROM swarms WHERE id = 'sw_alt_abandoned'") == 0
		},
	)
}

func testSwarmLeadRecovery(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	h, _ := startSwarmWakeHarness(t, ctx)
	lead, member := startIntegrationSwarm(t, ctx, h)
	assertLeadStopRecovery(t, ctx, h, lead, member)
	repairLead, err := h.CreateSession(ctx, contract.CreateSessionRequest{
		AgentName: "swarm-member", Name: "Repair lead", WorkspacePath: h.WorkspaceRoot,
	})
	if err != nil {
		t.Fatal(err)
	}
	runSwarmCLI(t, ctx, h, "extension", "disable", swarm.Name)
	stageSwarmRecovery(t, h, `INSERT INTO swarms (id, workspace_id, lead_session_id, objective, title, state,
		request_id, limit_live_members, helpers_enabled, stall_minutes)
		VALUES ('sw_repair', ?, ?, 'Repair', 'Repair', 'starting', 'repair', 8, 1, 5)`, h.WorkspaceID, repairLead.ID)
	runSwarmCLI(t, ctx, h, "extension", "enable", swarm.Name)
	// Background repair cannot annotate a session that the operator started (Safety Invariant 8).
	// The lead retries start with the journaled request ID, and that invocation finishes the start.
	sendSwarmFixturePrompt(t, ctx, h, repairLead.ID, retryStartPrompt)
	awaitSwarmState(t, h, repairLead.ID, "open")
	current, err := h.GetSession(ctx, repairLead.ID)
	if err != nil || current.ArchivedAt != nil || current.State == session.StateStopped ||
		current.Annotation == nil || current.Annotation.Key != "sw_repair" {
		t.Fatalf("repaired lead = %+v, %v", current, err)
	}
}

func assertLeadStopRecovery(t *testing.T, ctx context.Context, h *e2etest.RuntimeHarness, lead, member string) {
	t.Helper()
	var stopped swarmRecoveryStatus
	invokeSwarmControl(t, ctx, h, lead, "stop", "{}", &stopped)
	info, err := h.GetSession(ctx, lead)
	if err != nil || info.StoppedBy == "human" {
		t.Fatalf("swarm stop acted on lead: %+v, %v", info, err)
	}
	invokeSwarmControl(t, ctx, h, lead, "resume", "{}", &stopped)
	sendSwarmFixturePrompt(t, ctx, h, lead, spendPrompt)
	if err := h.StopSession(ctx, lead); err != nil {
		t.Fatal(err)
	}
	awaitSwarmState(t, h, lead, "paused")
	invokeSwarmControl(t, ctx, h, lead, "status", "{}", &stopped)
	if stopped.PauseCause != "operator_stopped" {
		t.Fatalf("lead stop pause cause = %q", stopped.PauseCause)
	}
	var posted struct {
		NotWoken []struct{ Reason string } `json:"not_woken"`
	}
	invokeSwarmControl(t, ctx, h, lead, "post", `{"text":"@api Hold for review","request_id":"paused"}`, &posted)
	if len(posted.NotWoken) != 1 || posted.NotWoken[0].Reason != "paused" {
		t.Fatalf("wake escaped the lead stop: %+v", posted)
	}
	invokeSwarmControl(t, ctx, h, lead, "limits", `{"spend_tokens":400}`, &struct{}{})
	if err := h.HTTPJSON(ctx, http.MethodPost, swarmSessionPath(h, lead)+"/archive?stop=true", nil, nil); err != nil {
		t.Fatal(err)
	}
	db := openSwarmIntegrationDB(t, h)
	testutil.Eventually(t, "archived lead pauses the swarm", 40*time.Second, func() bool {
		return swarmDBCount(
			t,
			db,
			"SELECT COUNT(*) FROM swarms WHERE lead_session_id = ? AND state = 'paused' AND pause_cause = 'lead_archived'",
			lead,
		) == 1
	})
	item, err := h.GetSession(ctx, member)
	if err != nil || item.ArchivedAt != nil {
		t.Fatalf("archiving the lead retired its member: %+v, %v", item, err)
	}
	command := "compozy session unarchive " + lead
	if text := awaitPausedPanel(t, ctx, h, lead, "lead_archived", false); !strings.Contains(text, command) {
		t.Fatalf("panel text = %q, want %q", text, command)
	}
	if err := h.HTTPJSON(ctx, http.MethodPost, swarmSessionPath(h, lead)+"/unarchive", nil, nil); err != nil {
		t.Fatal(err)
	}
	if text := awaitPausedPanel(t, ctx, h, lead, "limit", false); strings.Contains(text, command) {
		t.Fatalf("panel text after the unarchive = %q", text)
	}
	invokeSwarmControl(t, ctx, h, lead, "limits", `{"spend_tokens":1000000}`, &struct{}{})
	awaitPausedPanel(t, ctx, h, lead, "paused", true)
	invokeSwarmControl(t, ctx, h, lead, "resume", "{}", &stopped)
	awaitSwarmState(t, h, lead, "open")
	invokeSwarmControl(t, ctx, h, lead, "finish", `{"summary":"Reviewed after restoring the lead"}`, &struct{}{})
	awaitSwarmState(t, h, lead, "finished")
	assertArchivedSwarmMember(t, ctx, h, member)
}

// awaitPausedPanel waits until the header has the pause code, checks "Resume", and returns the text of the read.
func awaitPausedPanel(
	t *testing.T, ctx context.Context, h *e2etest.RuntimeHarness, lead, code string, resume bool,
) string {
	t.Helper()
	path := swarmSessionPath(h, lead) + "/panels/ext.swarm.swarm?tab=overview"
	var read sessionpanel.PanelReadResponse
	testutil.Eventually(t, "the panel shows the pause "+code, 40*time.Second, func() bool {
		read = sessionpanel.PanelReadResponse{}
		err := h.HTTPJSON(ctx, http.MethodGet, path, nil, &read)
		return err == nil && read.Tree != nil && read.Tree.Header != nil && read.Tree.Header.State != nil &&
			read.Tree.Header.State.Code == code
	})
	offered := slices.ContainsFunc(read.Tree.Header.Actions, func(action protocol.PanelAction) bool {
		return action.Tool == "ext__swarm__resume"
	})
	if offered != resume {
		t.Fatalf("actions of the pause %s = %+v, want Resume = %t", code, read.Tree.Header.Actions, resume)
	}
	return read.Text
}

func testSwarmRestartRecovery(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	h, _ := startSwarmWakeHarness(t, ctx)
	lead, member := startIntegrationSwarm(t, ctx, h)
	id, _ := assertSwarmFeed(t, ctx, h, lead)
	var post struct{ Seq int }
	invokeSwarmControl(t, ctx, h, lead, "post", `{"text":"`+recoveryWake+`","request_id":"recovery-wake"}`, &post)
	waitSwarmIdle(t, ctx, h, member)
	assertFeedResult(t, ctx, h, member, recoveryWake)
	db := openSwarmIntegrationDB(t, h)
	feedSize := swarmDBCount(t, db, "SELECT COUNT(*) FROM messages WHERE swarm_id = ?", id)
	cursor := swarmDBCount(t, db, "SELECT read_seq FROM members WHERE session_id = ?", member)
	if err := h.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	stageAdmittedSwarmWake(t, h, id, post.Seq)
	stagePendingSwarmWake(t, h, id)
	stageSwarmRecovery(t, h, `INSERT INTO members
		(swarm_id,name,kind,state,added_by,request_id,request_json)
		VALUES (?,'missing','member','adding','lead','interrupted','{"brief":"The original interrupted brief"}')`, id)
	h.Restart(t)
	waitSwarmUserPrompt(t, ctx, h, lead, replayedWake)
	testutil.Eventually(t, "restart settles both wakes and the incomplete add", 40*time.Second, func() bool {
		return swarmDBCount(t, db, `SELECT COUNT(*) FROM outbox WHERE swarm_id = ? AND
			((target_name = 'api' AND reason = 'mention' AND state = 'consumed') OR
			(idempotency_key = 'crash-pending' AND state = 'consumed' AND origin = 'extension'))`, id) == 2 &&
			swarmDBCount(t, db, "SELECT COUNT(*) FROM members WHERE swarm_id = ? AND state = 'add_failed'", id) == 1
	})
	assertSwarmRecoveryFeed(t, ctx, h, lead, member, db, id, feedSize)
	if swarmDBCount(t, db, "SELECT read_seq FROM members WHERE session_id = ?", member) != cursor {
		t.Fatal("restart changed the member's feed cursor")
	}
}

func assertSwarmRecoveryFeed(
	t *testing.T,
	ctx context.Context,
	h *e2etest.RuntimeHarness,
	lead, member string,
	db *sql.DB,
	id string,
	feedSize int,
) {
	t.Helper()
	page, err := h.SessionTranscript(ctx, member)
	if err != nil || countSwarmPrompts(page, "Read them with ext__swarm__read.") != 1 {
		t.Fatalf("member transcript after recovery = %+v, %v", page, err)
	}
	page, err = h.SessionTranscript(ctx, lead)
	if err != nil || countSwarmPrompts(page, replayedWake) != 1 ||
		swarmDBCount(t, db, "SELECT COUNT(*) FROM messages WHERE swarm_id = ? AND seq <= ?", id, feedSize) != feedSize {
		t.Fatalf("recovery duplicated a notice or damaged the feed: %+v, %v", page, err)
	}
	for _, entry := range page.Entries {
		if entry.Message.Role != transcript.UIRoleUser {
			continue
		}
		var meta struct {
			MessageID string                     `json:"message_id"`
			Origin    *contract.PromptOriginMeta `json:"origin"`
		}
		if err := json.Unmarshal(entry.Message.Metadata, &meta); err != nil {
			t.Fatal(err)
		}
		if meta.MessageID == "crash-pending" {
			if meta.Origin == nil || meta.Origin.Kind != "extension" || meta.Origin.Provenance != "extension:swarm" {
				t.Fatalf("recovered wake lost the host identity: %+v", meta.Origin)
			}
			return
		}
	}
	t.Fatal("missing recovered wake identity")
}

func testSwarmLeadOutcome(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
	defer cancel()
	driver := acpmock.RequireDriver(t)
	h := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
		ConfigSeed: e2etest.ConfigSeedOptions{
			DefaultProvider: acpmock.ProviderName, PermissionMode: config.PermissionModeApproveAll,
			Providers: map[string]config.ProviderConfig{acpmock.ProviderName: acpmock.ProviderConfig(driver)},
		},
	})
	configureSwarmFixture(t, ctx, h, driver, acpmock.TurnFixture{
		Name: "next-swarm", Match: acpmock.TurnMatch{UserTextContains: "Audit the receipts"},
		Steps: []acpmock.Step{
			billingTool("start", "start-next", `{"objective":"Audit the receipts","request_id":"next"}`),
			{Kind: acpmock.StepKindAssistant, Text: "The next swarm is open."},
		},
	})
	lead, _ := startIntegrationSwarm(t, ctx, h)
	id, _ := assertSwarmFeed(t, ctx, h, lead)
	want := contract.SessionAnnotationPayload{Namespace: swarm.Name, Key: id, Kind: "lead", Name: "lead"}
	awaitCatalogAnnotation(t, ctx, h, lead, want)
	invokeSwarmControl(t, ctx, h, lead, "finish", `{"summary":"The billing audit is complete.","outcome":"delivered",
		"left":[{"title":"Merge the pull request"},{"title":"Tell the finance team"}]}`, &struct{}{})
	want.Outcome, want.Left = store.SessionAnnotationOutcomeDelivered, 2
	awaitCatalogAnnotation(t, ctx, h, lead, want)
	invokeSwarmControl(t, ctx, h, lead, "mark_handled", `{"item":1,"handled":true}`, &struct{}{})
	want.Left = 1
	awaitCatalogAnnotation(t, ctx, h, lead, want)

	runSwarmCLI(t, ctx, h, "extension", "disable", swarm.Name)
	awaitCatalogAnnotation(t, ctx, h, lead, want)
	runSwarmCLI(t, ctx, h, "extension", "enable", swarm.Name)
	assertSwarmCommand(t, ctx, h, lead)

	sendSwarmFixturePrompt(t, ctx, h, lead, "Audit the receipts")
	db := openSwarmIntegrationDB(t, h)
	var next string
	if err := db.QueryRowContext(ctx, "SELECT id FROM swarms WHERE lead_session_id = ? AND state = 'open'", lead).
		Scan(&next); err != nil {
		t.Fatal(err)
	}
	awaitCatalogAnnotation(t, ctx, h, lead, contract.SessionAnnotationPayload{
		Namespace: swarm.Name, Key: next, Kind: "lead", Name: "lead",
	})
}

func awaitCatalogAnnotation(
	t *testing.T, ctx context.Context, h *e2etest.RuntimeHarness, id string, want contract.SessionAnnotationPayload,
) {
	t.Helper()
	path := "/api/sessions?workspace_id=" + url.QueryEscape(h.WorkspaceID)
	testutil.Eventually(t, fmt.Sprintf("catalog shows %+v", want), 40*time.Second, func() bool {
		var catalog contract.SessionCatalogResponse
		if err := h.HTTPJSON(ctx, http.MethodGet, path, nil, &catalog); err != nil {
			return false
		}
		return slices.ContainsFunc(catalog.Sessions, func(item contract.SessionPayload) bool {
			return item.ID == id && item.Annotation != nil && *item.Annotation == want
		})
	})
}

func testSwarmDisableRecovery(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	h, _ := startSwarmWakeHarness(t, ctx)
	lead, member := startIntegrationSwarm(t, ctx, h)
	id, _ := assertSwarmFeed(t, ctx, h, lead)
	runSwarmCLI(t, ctx, h, "extension", "disable", swarm.Name)
	stagePendingSwarmWake(t, h, id)
	var commands contract.SessionCommandsResponse
	if err := h.HTTPJSON(ctx, http.MethodGet, swarmSessionPath(h, lead)+"/commands", nil, &commands); err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(commands.Commands, func(item contract.SessionCommandPayload) bool {
		return item.Available && (item.CanonicalToken == "/swarm" || item.CanonicalToken == "/swarm:swarm")
	}) {
		t.Fatal("the disabled extension still exposes /swarm")
	}
	assertDisabledSwarm(t, ctx, h, id, member)
	runSwarmCLI(t, ctx, h, "extension", "enable", swarm.Name)
	assertSwarmCommand(t, ctx, h, lead)
	waitSwarmUserPrompt(t, ctx, h, lead, replayedWake)
	var status swarmRecoveryStatus
	invokeSwarmControl(t, ctx, h, lead, "status", "{}", &status)
	if status.State != "open" || status.Wakes.Lost != 0 {
		t.Fatalf("enabled swarm = %+v", status)
	}
	invokeSwarmControl(t, ctx, h, lead, "post", `{"text":"`+recoveryWake+`","request_id":"after-enable"}`, &struct{}{})
	assertFeedResult(t, ctx, h, member, recoveryWake)
}

func assertDisabledSwarm(t *testing.T, ctx context.Context, h *e2etest.RuntimeHarness, id, member string) {
	t.Helper()
	info, err := h.GetSession(ctx, member)
	if err != nil || info.ArchivedAt != nil || info.State == session.StateStopped {
		t.Fatalf("disabled extension changed the member session: %+v, %v", info, err)
	}
	db := openSwarmProfileDB(t, h, store.DefaultProfileID, true)
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	if swarmDBCount(t, db, "SELECT COUNT(*) FROM swarms WHERE id = ? AND state = 'open'", id) != 1 ||
		swarmDBCount(
			t,
			db,
			"SELECT COUNT(*) FROM outbox WHERE idempotency_key = 'crash-pending' AND state = 'pending'",
		) != 1 {
		t.Fatal("disabled runtime changed the swarm or its pending wake")
	}
}

func awaitSwarmState(t *testing.T, h *e2etest.RuntimeHarness, lead, state string) {
	t.Helper()
	db := openSwarmIntegrationDB(t, h)
	testutil.Eventually(t, "swarm reaches "+state, 40*time.Second, func() bool {
		return swarmDBCount(
			t,
			db,
			"SELECT COUNT(*) FROM swarms WHERE lead_session_id = ? AND state = ?",
			lead,
			state,
		) == 1
	})
}

func stageAdmittedSwarmWake(t *testing.T, h *e2etest.RuntimeHarness, id string, seq int) {
	t.Helper()
	stageSwarmRecovery(t, h, `UPDATE outbox SET state = 'admitted'
		WHERE swarm_id = ? AND target_name = 'api' AND reason = 'mention'`, id)
	stageSwarmRecovery(t, h, `UPDATE members SET outstanding_wake_id =
		(SELECT o.id FROM outbox o WHERE o.swarm_id = members.swarm_id AND o.target_name = members.name
			AND o.state = 'admitted' AND o.first_unread_seq <= ? AND o.reason = 'mention')
		WHERE swarm_id = ? AND name = 'api'`, seq, id)
}

func stagePendingSwarmWake(t *testing.T, h *e2etest.RuntimeHarness, id string) {
	t.Helper()
	stageSwarmRecovery(t, h, `INSERT INTO outbox (swarm_id, target_name, first_unread_seq, reason, origin, state,
		idempotency_key) VALUES (?, 'lead', 1, 'mention', 'invocation', 'pending', 'crash-pending')`, id)
	stageSwarmRecovery(t, h, `UPDATE members SET outstanding_wake_id =
		(SELECT id FROM outbox WHERE swarm_id = ? AND idempotency_key = 'crash-pending')
		WHERE swarm_id = ? AND kind = 'lead'`, id, id)
}

// Stage the durable cut while the owning provider is offline. The harness uses
// a disposable profile and the restart path recovers via the real Host API.
func stageSwarmRecovery(t *testing.T, h *e2etest.RuntimeHarness, query string, args ...any) {
	t.Helper()
	stageProfileSwarmRecovery(t.Context(), t, h, store.DefaultProfileID, query, args...)
}

func stageProfileSwarmRecovery(
	ctx context.Context,
	t *testing.T,
	h *e2etest.RuntimeHarness,
	profile, query string,
	args ...any,
) {
	t.Helper()
	db := openSwarmProfileDB(t, h, profile, false)
	_, writeErr := db.ExecContext(ctx, query, args...)
	closeErr := db.Close()
	if writeErr != nil || closeErr != nil {
		t.Fatalf("stage offline fixture: write=%v, close=%v", writeErr, closeErr)
	}
}

func swarmDBCount(t *testing.T, db *sql.DB, query string, args ...any) int {
	t.Helper()
	var n int
	if err := db.QueryRowContext(t.Context(), query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func swarmSessionPath(h *e2etest.RuntimeHarness, id string) string {
	return "/api/workspaces/" + url.PathEscape(h.WorkspaceID) + "/sessions/" + url.PathEscape(id)
}

func waitSwarmUserPrompt(t *testing.T, ctx context.Context, h *e2etest.RuntimeHarness, id, text string) {
	t.Helper()
	testutil.Eventually(t, "transcript contains "+text, 40*time.Second, func() bool {
		page, err := h.SessionTranscript(ctx, id)
		return err == nil && countSwarmPrompts(page, text) > 0
	})
}

func countSwarmPrompts(page contract.SessionTranscriptResponse, text string) int {
	count := 0
	for _, entry := range page.Entries {
		if entry.Message.Role == "user" &&
			slices.ContainsFunc(entry.Message.Parts, func(part transcript.UIMessagePart) bool {
				return strings.Contains(part.Text, text)
			}) {
			count++
		}
	}
	return count
}

func testSwarmMemberRecovery(t *testing.T, step int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	h, lead, old := startRestartSwarm(t, ctx)
	db := openSwarmIntegrationDB(t, h)
	var path, worktree string
	if err := db.QueryRowContext(ctx, "SELECT worktree_path,worktree_id FROM members WHERE session_id=?", old).
		Scan(&path, &worktree); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "first"), []byte("committed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runWorktreeE2EGit(t, ctx, path, "add", "first")
	runWorktreeE2EGit(t, ctx, path, "commit", "-m", "Preserve member work")
	head := runWorktreeE2EGit(t, ctx, path, "rev-parse", "HEAD")
	pending := filepath.Join(path, "pending")
	if err := os.WriteFile(pending, []byte("unfinished\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Freeze the last durable step, including the error handler, until the test daemon stops.
	runSwarmCLI(t, ctx, h, "extension", "disable", swarm.Name)
	stageSwarmRecovery(t, h, fmt.Sprintf(`CREATE TRIGGER interrupt_restart BEFORE UPDATE ON member_restarts
		WHEN OLD.step=%d BEGIN SELECT RAISE(ABORT,'interrupted restart'); END`, step))
	runSwarmCLI(t, ctx, h, "extension", "enable", swarm.Name)
	waitSwarmIdle(t, ctx, h, lead)
	if _, err := h.PromptSession(ctx, lead, "Restart API one"); err != nil {
		t.Fatal(err)
	}
	var child string
	const interrupted = `SELECT session_id FROM member_restarts
		WHERE previous_session_id=? AND step=? AND state='running'`
	if err := db.QueryRowContext(ctx, interrupted, old, step).Scan(&child); err != nil || child == old || child == "" {
		t.Fatalf("step %d replacement = %q, %v", step, child, err)
	}
	if err := h.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	stageSwarmRecovery(t, h, "DROP TRIGGER interrupt_restart")
	stageSwarmRecovery(t, h, "UPDATE member_restarts SET started_ms=0 WHERE previous_session_id=?", old)
	h.Restart(t)

	live, archived := old, child
	expected := "failed"
	if step == 3 {
		live, archived, expected = child, old, "done"
	}
	testutil.Eventually(t, "Swarm settles the interrupted restart", 45*time.Second, func() bool {
		return swarmDBCount(t, db, `SELECT COUNT(*) FROM member_restarts r
		JOIN members m ON m.swarm_id=r.swarm_id AND m.name=r.member_name
		WHERE r.previous_session_id=? AND r.state=? AND m.state='live' AND m.session_id=?
		AND ((r.state='failed' AND r.child_archived=1) OR (r.state='done' AND r.delivery='sent'))`,
			old, expected, live) == 1
	})
	assertArchivedSwarmMember(t, ctx, h, archived)
	current, err := h.GetSession(ctx, live)
	if err != nil || current.ArchivedAt != nil || current.WorktreeID != worktree || worktree == "" {
		t.Fatalf("recovered member = %+v, %v", current, err)
	}
	if step == 3 {
		waitSwarmReply(t, ctx, h, child, "Existing files reviewed.")
		page, err := h.SessionTranscript(ctx, child)
		if err != nil || countSwarmPrompts(page, "Review existing files.") != 1 {
			t.Fatalf("first prompt = %+v, %v", page, err)
		}
	}
	if data, err := os.ReadFile(pending); err != nil || string(data) != "unfinished\n" ||
		runWorktreeE2EGit(t, ctx, path, "rev-parse", "HEAD") != head ||
		swarmDBCount(t, db, "SELECT COUNT(*) FROM orphan_checkout_cleanup") != 0 {
		t.Fatalf("recovery changed the checkout, pending file = %q, %v", data, err)
	}
}
