//go:build integration && !windows

package daemon

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/extensions/swarm"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/testutil/acpmock"
	e2etest "github.com/compozy/compozy/internal/testutil/e2e"
	"github.com/compozy/compozy/internal/transcript"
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
			child, err := h.GetUserSession(ctx, memberID)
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

func configureSwarmFixture(
	t *testing.T, ctx context.Context, h *e2etest.RuntimeHarness, driver string, extra ...acpmock.TurnFixture,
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
						{Kind: acpmock.StepKindNativeToolCall, ToolID: "ext__swarm__add", ToolCallID: "add",
							RawInput: json.RawMessage(`{"name":"api","assignment":"Check invoices","workspace":"shared",
								"brief":"` + swarmIntegrationBrief + `","request_id":"add"}`)},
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
	db := openSwarmIntegrationDB(t, h)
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
	dir, err := h.HomePaths.ExtensionDataPath(swarm.Name, h.WorkspaceID, store.DefaultProfileID)
	if err != nil {
		t.Fatal(err)
	}
	filename := url.URL{Scheme: "file", Path: filepath.ToSlash(filepath.Join(dir, "swarm.db")), RawQuery: "mode=ro"}
	db, err := sql.Open("sqlite", filename.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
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
