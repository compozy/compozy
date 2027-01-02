package daemon

import (
	"bytes"
	"encoding/json/v2"
	"slices"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/instancemove"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/sessionprocess"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/tools"
)

func TestSessionMoveWriters(t *testing.T) {
	t.Parallel()

	t.Run("Should include a retained child terminal only in the source checkout and owner scope", func(t *testing.T) {
		t.Parallel()
		info := &session.Info{ID: "root", WorkspaceID: "project", ProfileID: "personal", WorktreeID: "topic"}
		now := time.Now()
		children := []store.SessionInfo{
			{ID: "child", WorkspaceID: "project", ProfileID: "personal", WorktreeID: "topic", ArchivedAt: &now},
			{ID: "other", WorkspaceID: "project", ProfileID: "personal", WorktreeID: "independent"},
		}
		process := func(id, profile, workspace string) sessionprocess.Process {
			return sessionprocess.Process{
				Owner: sessionprocess.Owner{SessionID: id, ProfileID: profile, WorkspaceID: workspace},
			}
		}
		terminal := process("child", "personal", "project")
		terminal.TerminalID, terminal.PID, terminal.StartedAt = "term-1", 17, now
		writers := sessionMoveWriters(info, children, []sessionprocess.Process{
			process("root", "personal", "project"), terminal,
			process("other", "personal", "project"), process("unrelated", "personal", "project"),
			process("child", "personal", "elsewhere"), process("child", "office", "project"),
		})
		if len(writers) != 2 || writers[0].OwnerSessionID != info.ID || writers[1].OwnerSessionID != "child" ||
			writers[1].Kind != "terminal" || writers[1].ID != terminal.TerminalID ||
			writers[1].PID != terminal.PID || !writers[1].StartedAt.Equal(now) {
			t.Fatalf("unexpected move writers: %+v", writers)
		}
	})
}

// IT-018. Admission compares names through metadata. The message and journal exclude credentials.
func TestInstanceMoveAccess(t *testing.T) {
	t.Parallel()
	t.Run("Should include only shared servers admitted to the main session", func(t *testing.T) {
		t.Parallel()
		manager := new(session.Manager)
		manager.SetMCPAuthorityResolver(sessionMCPAuthorityStub{servers: []string{"shared"}})
		auth := &nativeMCPAuthStatusProvider{status: tools.MCPAuthStatus{Status: "authenticated"}}
		boot := &bootState{sessions: manager, mcpAuthStatus: auth}
		boot.cfg.MCPServers = []config.MCPServer{
			{Name: "shared", SecretEnv: map[string]string{"TOKEN": "vault:mcp/shared/token"}},
			{Name: "other", SecretEnv: map[string]string{"TOKEN": "vault:mcp/other/token"}},
		}
		state := instanceMoveState{state: boot}
		res := globaldb.MoveResources{Main: "main"}
		var plan instancemove.Plan
		state.moveAccessNames(t.Context(), instancemove.Endpoint{}, &config.AgentDef{}, &res, &plan)
		if !slices.Equal(plan.Definition.MCPLogins, []string{"shared"}) ||
			!slices.Equal(plan.Definition.VaultNames, []string{"mcp/shared/token"}) || len(plan.Missing) != 0 {
			t.Fatalf("shared server plan = %+v", plan)
		}
	})
	t.Run("Should keep declared connections when the main session authority is unavailable", func(t *testing.T) {
		t.Parallel()
		state := instanceMoveState{
			state: &bootState{sessions: new(session.Manager), mcpAuthStatus: &nativeMCPAuthStatusProvider{}},
		}
		agent := config.AgentDef{MCPServers: []config.MCPServer{{Name: "declared"}}}
		res := globaldb.MoveResources{Main: "main"}
		var plan instancemove.Plan
		state.moveAccessNames(t.Context(), instancemove.Endpoint{}, &agent, &res, &plan)
		want := []instancemove.Item{{Code: "mcp_logins", Detail: "check_on_target"}}
		if !slices.Equal(plan.Definition.MCPLogins, []string{"declared"}) || !slices.Equal(plan.Missing, want) {
			t.Fatalf("incomplete authority plan = %+v", plan)
		}
	})
	ctx := t.Context()
	target := instancemove.Endpoint{ProfileID: "personal", WorkspaceID: "target"}
	auth := &nativeMCPAuthStatusProvider{status: tools.MCPAuthStatus{Status: "authenticated"}}
	state := instanceMoveState{state: &bootState{mcpAuthStatus: auth}}
	agent := config.AgentDef{
		SessionEnv: config.SessionEnv{"TOKEN": {Ref: "vault:sessions/present"}},
		MCPServers: []config.MCPServer{{
			Name: "linear", SecretHeaders: map[string]string{"Authorization": "vault:sessions/present"},
			Headers: map[string]string{"local": "source-secret"},
		}},
	}
	res := globaldb.MoveResources{VaultRefs: []string{"vault:automation/missing", "env:HOME"}}
	m := instancemove.Message{Operation: "admit"}
	var plan instancemove.Plan
	state.moveAccessNames(ctx, instancemove.Endpoint{}, &agent, &res, &plan)
	m.Definition = plan.Definition
	if !slices.Equal(m.Definition.VaultNames, []string{"automation/missing", "sessions/present"}) ||
		!slices.Equal(m.Definition.MCPLogins, []string{"linear"}) {
		t.Fatal("The request must contain only the referenced names.")
	}
	db := newExtensionSecretVaultFake()
	db.values["vault:sessions/present"] = "target-secret"
	journal := instancemove.Journal{}
	journal.Missing = missingMoveAccess(ctx, target, &m.Definition, db.GetMetadata, auth)
	want := []instancemove.Item{{Code: "vault", Name: "automation/missing"}}
	if !slices.Equal(journal.Missing, want) || db.resolveCalls != 0 || db.metadataCalls != 2 ||
		auth.source.ProfileID != target.ProfileID || auth.source.WorkspaceID != target.WorkspaceID {
		t.Fatal("The destination must request only the absent entry and use metadata.")
	}
	for _, record := range []any{&m, &journal} {
		raw, err := json.Marshal(record)
		if err != nil || bytes.Contains(raw, []byte("source-secret")) || bytes.Contains(raw, []byte("target-secret")) {
			t.Fatal("A move record failed to encode without credentials.")
		}
	}
	auth.status.Status = "needs_login"
	want = append(want, instancemove.Item{Code: "mcp_logins", Name: "linear"})
	if !slices.Equal(missingMoveAccess(ctx, target, &m.Definition, db.GetMetadata, auth), want) {
		t.Fatal("The destination must list the server that needs a sign-in.")
	}
	unknown := missingMoveAccess(ctx, target, &m.Definition, nil, nil)
	if len(unknown) != 3 {
		t.Fatal("The destination must retain all unknown names.")
	}
	for _, item := range unknown {
		if item.Detail != "check_on_target" || item.Name == "" {
			t.Fatalf("unresolved item = %+v", item)
		}
	}
}
