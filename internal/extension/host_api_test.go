package extensionpkg

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/compozy/compozy/internal/acp"
	actorpkg "github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/admission"
	apicontract "github.com/compozy/compozy/internal/api/contract"
	automationpkg "github.com/compozy/compozy/internal/automation"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/diagnostics"
	extensioncontract "github.com/compozy/compozy/internal/extension/contract"
	protocol "github.com/compozy/compozy/internal/extensionprotocol"
	hookspkg "github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/loop/execution"
	observepkg "github.com/compozy/compozy/internal/observe"
	"github.com/compozy/compozy/internal/procutil"
	profilepkg "github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/resources"
	"github.com/compozy/compozy/internal/runtimemcp"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/sessionprocess"
	skillspkg "github.com/compozy/compozy/internal/skills"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/store/sessiondb"
	"github.com/compozy/compozy/internal/subprocess"
	"github.com/compozy/compozy/internal/testutil"
	toolspkg "github.com/compozy/compozy/internal/tools"
	transcriptpkg "github.com/compozy/compozy/internal/transcript"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

func TestHostAPIHandlerLoopExecutions(t *testing.T) {
	t.Parallel()

	t.Run("Should inspect only the bound owner through the runtime dispatcher", func(t *testing.T) {
		t.Parallel()
		env := newHostAPITestEnv(t)
		foreignWorkspace := env.addForeignWorkspace(t)
		own := env.seedLoopExecution(t, "own-a", env.workspace.ID, env.marketingID)
		env.seedLoopExecution(t, "own-b", env.workspace.ID, env.marketingID)
		foreignProfile := env.seedLoopExecution(t, "default", env.workspace.ID, store.DefaultProfileID)
		foreignProject := env.seedLoopExecution(t, "foreign-project", foreignWorkspace.ID, env.marketingID)
		const name = "ext-loop-reader"
		methods := []string{"loops/executions/list", "loops/executions/get", "loops/executions/result"}
		key := ProfileInstanceKey(name, env.marketingID, env.workspace.ID)
		env.grant(key.runtimeID(), methods, nil)
		manager := &Manager{capChecker: env.checker}
		resourceSession := &hostAPIResourceSession{Actor: resources.MutationActor{
			Kind: resources.MutationActorKindExtension, ID: key.runtimeID(),
			MaxScope: resources.ResourceScope{
				Kind: resources.ResourceScopeKindWorkspaceProfile,
				ID:   profileWorkspaceScopeID(env.workspace.ID, "marketing"),
			},
		}}
		call := func(t *testing.T, method string, params any) (any, error) {
			t.Helper()
			raw, err := marshalParams(params)
			if err != nil {
				t.Fatal(err)
			}
			return manager.wrapHostHandler(
				key,
				method,
				resourceSession,
				env.handler.HandleMethod(method),
			)(
				t.Context(),
				raw,
			)
		}
		result, err := call(t, methods[0], map[string]any{"limit": 1})
		if err != nil {
			t.Fatal(err)
		}
		var first execution.List
		decodeResult(t, result, &first)
		if first.Page.Total != 2 || !first.Page.HasMore || first.Page.NextCursor == "" || len(first.Executions) != 1 ||
			first.Executions[0].ID != "own-b" || first.Executions[0].ProfileID != env.marketingID ||
			first.Executions[0].WorkspaceID != env.workspace.ID {
			t.Fatalf("first execution page = %+v", first)
		}
		result, err = call(t, methods[0], map[string]any{"limit": 1, "cursor": first.Page.NextCursor})
		if err != nil {
			t.Fatal(err)
		}
		var next execution.List
		decodeResult(t, result, &next)
		if next.Page.Total != 2 || next.Page.HasMore || len(next.Executions) != 1 ||
			next.Executions[0].ID != own.ExecutionID {
			t.Fatalf("next execution page = %+v", next)
		}
		result, err = call(t, methods[0], map[string]any{
			"run_id": own.RunID, "node_id": "work", "kind": []string{"worker"}, "status": "completed",
			"ended_since": env.currentTime().Add(-time.Minute),
		})
		if err != nil {
			t.Fatal(err)
		}
		var filtered execution.List
		decodeResult(t, result, &filtered)
		if filtered.Page.Total != 1 || len(filtered.Executions) != 1 || filtered.Executions[0].ID != own.ExecutionID {
			t.Fatalf("filtered execution page = %+v", filtered)
		}
		result, err = call(t, methods[1], map[string]any{"run_id": own.RunID, "execution_id": own.ExecutionID})
		if err != nil {
			t.Fatal(err)
		}
		var detail execution.Detail
		decodeResult(t, result, &detail)
		if detail.ID != own.ExecutionID || detail.ProfileID != env.marketingID || !detail.HasResult {
			t.Fatalf("execution detail = %+v", detail)
		}
		result, err = call(t, methods[2], map[string]any{
			"run_id": own.RunID, "execution_id": own.ExecutionID, "offset": 2, "limit": 5,
		})
		if err != nil {
			t.Fatal(err)
		}
		var page execution.ResultPage
		decodeResult(t, result, &page)
		payload := []byte(`{"message":"Olá世界"}`)
		got, err := base64.StdEncoding.DecodeString(page.DataBase64)
		if err != nil || !bytes.Equal(got, payload[2:7]) || page.Offset != 2 || page.NextOffset != 7 || page.EOF ||
			page.TotalBytes != int64(len(payload)) {
			t.Fatalf("execution result page = %+v (%q), %v", page, got, err)
		}
		for _, target := range []execution.Key{foreignProfile, foreignProject} {
			for _, method := range methods[1:] {
				_, err := call(t, method, map[string]any{"run_id": target.RunID, "execution_id": target.ExecutionID})
				assertRPCErrorCode(t, err, HostAPINotFoundCode)
				assertErrorContains(t, err, "Not found")
			}
		}
		for _, workspace := range []string{foreignWorkspace.ID, "@user"} {
			for _, method := range methods {
				_, err := call(t, method, map[string]any{
					"workspace_id": workspace, "run_id": own.RunID, "execution_id": own.ExecutionID,
				})
				assertRPCErrorCode(t, err, HostAPIInvalidParamsCode)
			}
		}
		for _, field := range []string{"profile", "profile_id", "all_profiles", "all_workspaces"} {
			for _, method := range methods {
				_, err := call(t, method, map[string]any{field: "foreign"})
				assertRPCErrorCode(t, err, HostAPIInvalidParamsCode)
				assertErrorContains(t, err, "unknown field")
			}
		}
		_, err = call(t, methods[2], map[string]any{
			"run_id": own.RunID, "execution_id": own.ExecutionID, "offset": -1,
		})
		assertRPCErrorCode(t, err, HostAPIInvalidParamsCode)
		assertErrorContains(t, err, "invalid result range")
		defaultKey := ProfileInstanceKey(name, store.DefaultProfileID, env.workspace.ID)
		env.grant(defaultKey.runtimeID(), methods, nil)
		raw, err := marshalParams(map[string]any{"cursor": first.Page.NextCursor})
		if err != nil {
			t.Fatal(err)
		}
		_, err = manager.wrapHostHandler(
			defaultKey,
			methods[0],
			nil,
			env.handler.HandleMethod(methods[0]),
		)(
			t.Context(),
			raw,
		)
		assertRPCErrorCode(t, err, HostAPIInvalidParamsCode)
		assertErrorContains(t, err, "cursor does not match filters")
		raw, err = marshalParams(map[string]any{"workspace_id": foreignWorkspace.ID})
		if err != nil {
			t.Fatal(err)
		}
		_, err = manager.wrapHostHandler(key, methods[0], nil, env.handler.HandleMethod(methods[0]))(t.Context(), raw)
		assertRPCErrorCode(t, err, HostAPIInvalidParamsCode)
		assertErrorContains(t, err, "conflicts with the bound workspace")
	})

	t.Run("Should keep global instances and User reads in one concrete profile", func(t *testing.T) {
		t.Parallel()
		env := newHostAPITestEnv(t)
		const name = "ext-global-loop-reader"
		env.grant(name, []string{"loops/executions/list", "loops/executions/get", "loops/executions/result"}, nil)
		for _, profile := range []string{store.DefaultProfileID, env.marketingID} {
			env.seedLoopExecution(t, "user-"+profile, "", profile)
			env.seedLoopExecution(t, "project-"+profile, env.workspace.ID, profile)
		}
		for _, profile := range []string{store.DefaultProfileID, env.marketingID} {
			ctx := withHostAPIInstanceKey(t.Context(), ProfileInstanceKey(name, profile, ""))
			for _, workspace := range []string{"@user", env.workspace.ID} {
				result, err := env.callWithContext(
					ctx,
					t,
					name,
					"loops/executions/list",
					map[string]any{"workspace_id": workspace},
				)
				if err != nil {
					t.Fatal(err)
				}
				var list execution.List
				decodeResult(t, result, &list)
				if list.Page.Total != 1 || len(list.Executions) != 1 || list.Executions[0].ProfileID != profile {
					t.Fatalf("global instance %s/%s = %+v", profile, workspace, list)
				}
				for _, method := range []string{"loops/executions/get", "loops/executions/result"} {
					_, err := env.callWithContext(ctx, t, name, method, map[string]any{
						"workspace_id": workspace,
						"run_id":       list.Executions[0].LoopRunID,
						"execution_id": list.Executions[0].ID,
					})
					if err != nil {
						t.Fatalf("%s %s/%s: %v", method, profile, workspace, err)
					}
				}
			}
			_, err := env.callWithContext(ctx, t, name, "loops/executions/list", nil)
			assertRPCErrorCode(t, err, HostAPIInvalidParamsCode)
			assertErrorContains(t, err, "workspace_id is required")
			foreignProfile := store.DefaultProfileID
			if profile == store.DefaultProfileID {
				foreignProfile = env.marketingID
			}
			for _, method := range []string{"loops/executions/get", "loops/executions/result"} {
				_, err := env.callWithContext(ctx, t, name, method, map[string]any{
					"workspace_id": "@user",
					"run_id":       "loop-user-" + foreignProfile,
					"execution_id": "user-" + foreignProfile,
				})
				assertRPCErrorCode(t, err, HostAPINotFoundCode)
				assertErrorContains(t, err, "Not found")
			}
		}
	})

	t.Run("Should require declared permissions trusted identity and a configured reader", func(t *testing.T) {
		t.Parallel()
		env := newHostAPITestEnv(t)
		const name = "ext-loop-boundary"
		methods := []string{"loops/executions/list", "loops/executions/get", "loops/executions/result"}
		ctx := withHostAPIInstanceKey(t.Context(), ProfileInstanceKey(name, env.marketingID, env.workspace.ID))
		for _, method := range methods {
			_, err := env.callWithContext(ctx, t, name, method, nil)
			assertRPCErrorCode(t, err, CapabilityDeniedCode)
			assertErrorContains(t, err, "Capability denied")
		}
		env.grant(name, methods[:1], nil)
		for _, method := range methods[1:] {
			_, err := env.callWithContext(ctx, t, name, method, nil)
			assertRPCErrorCode(t, err, CapabilityDeniedCode)
			assertErrorContains(t, err, "Capability denied")
		}
		env.grant(name, methods, nil)
		for _, method := range methods {
			_, err := env.call(t, name, method, map[string]any{"workspace_id": env.workspace.ID})
			assertRPCErrorCode(t, err, HostAPIUnavailableCode)
			assertErrorContains(t, err, "instance identity is required")
		}
		WithHostAPILoopExecutions(nil)(env.handler)
		for _, method := range methods {
			_, err := env.callWithContext(ctx, t, name, method, nil)
			assertRPCErrorCode(t, err, HostAPIUnavailableCode)
			assertErrorContains(t, err, "reader is not configured")
		}
	})

	t.Run("Should report host_api_retired for removed task methods", func(t *testing.T) {
		t.Parallel()
		env := newHostAPITestEnv(t)
		for _, method := range []string{"tasks", "tasks/get", "tasks/create", "tasks/runs"} {
			err := env.checker.CheckHostAPI("ext-retired-task", method)
			if _, ok := errors.AsType[*ErrHostAPIRetiredError](err); !ok {
				t.Fatalf("CheckHostAPI(%q) = %v, want ErrHostAPIRetiredError", method, err)
			}
			_, callErr := env.call(t, "ext-retired-task", method, map[string]any{"id": "task-1"})
			assertRPCErrorCode(t, callErr, HostAPIRetiredCode)
			rpcErr, ok := errors.AsType[*subprocess.RPCError](callErr)
			if !ok {
				t.Fatalf("Handle(%q) error = %T, want *subprocess.RPCError", method, callErr)
			}
			var data map[string]string
			if err := json.Unmarshal(rpcErr.Data, &data); err != nil {
				t.Fatalf("Handle(%q) unmarshal data %s: %v", method, string(rpcErr.Data), err)
			}
			if data["code"] != ErrCodeHostAPIRetired || data["method"] != method {
				t.Fatalf("Handle(%q) data = %#v, want code=%q method=%q",
					method, data, ErrCodeHostAPIRetired, method)
			}
		}
	})
}

func TestHostAPIHandlerSessionsRead(t *testing.T) {
	t.Parallel()
	const method = "sessions/read"
	const extensionName = "ext-session-reader"

	t.Run("Should return a bounded and redacted conversation for a stopped session", func(t *testing.T) {
		t.Parallel()
		env := newHostAPITestEnv(t)
		env.grant(extensionName, []string{method}, []string{"session.read"})
		const secret = "session-read-test-secret-value"
		t.Cleanup(diagnostics.RegisterDynamicSecret(secret))
		ctx := testutil.Context(t)
		sess, err := env.sessions.Create(ctx, new(session.CreateOpts{
			AgentName: "coder", Workspace: env.workspace.ID, Type: session.SessionTypeSystem, Name: "Review " + secret,
		}))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := env.sessions.Stop(testutil.Context(t), sess.ID); err != nil {
				t.Errorf("stop session: %v", err)
			}
		})

		for i := range sessionReadMessageLimit/2 + 1 {
			input := fmt.Sprintf("Prompt %d %s %s", i, secret, strings.Repeat("é", sessionReadTextBytes))
			events, err := env.sessions.Prompt(ctx, sess.ID, input)
			if err != nil {
				t.Fatal(err)
			}
			for range events {
			}
		}
		env.advanceTime(time.Minute)
		if err := env.sessions.Stop(ctx, sess.ID); err != nil {
			t.Fatal(err)
		}
		info, err := env.sessions.Status(ctx, sess.ID)
		if err != nil {
			t.Fatal(err)
		}
		result, err := env.callFromWorkspace(t, extensionName, method, map[string]string{"session_id": sess.ID})
		if err != nil {
			t.Fatal(err)
		}
		var got extensioncontract.SessionReadResult
		decodeResult(t, result, &got)
		if got.SessionID != sess.ID || !got.StartedAt.Equal(info.CreatedAt) ||
			!got.UpdatedAt.Equal(info.UpdatedAt) || got.Title != diagnostics.Redact("Review "+secret) {
			t.Fatalf("unexpected session metadata: id=%q title=%q started=%v updated=%v",
				got.SessionID, got.Title, got.StartedAt, got.UpdatedAt)
		}
		if got.MessageCount != sessionReadMessageLimit+2 ||
			len(got.Messages) != sessionReadMessageLimit || !got.HasOlder {
			t.Fatalf("unexpected bounds: count=%d excerpts=%d has_older=%t",
				got.MessageCount, len(got.Messages), got.HasOlder)
		}
		last := got.Messages[len(got.Messages)-1]
		if got.Messages[0].Role != "user" || !strings.HasPrefix(got.Messages[0].Text, "Prompt 1 ") ||
			last.Role != "assistant" || !strings.HasPrefix(last.Text, "ack: Prompt 6 ") {
			t.Fatal("expected the most recent user and assistant messages in transcript order")
		}
		for _, message := range got.Messages {
			if strings.Contains(message.Text, secret) || len(message.Text) > sessionReadTextBytes ||
				!utf8.ValidString(message.Text) || !strings.HasSuffix(message.Text, "...[truncated]") {
				t.Fatal("expected bounded, redacted UTF-8 text")
			}
		}
	})

	t.Run("Should omit tool payloads and tool-scoped text", func(t *testing.T) {
		t.Parallel()
		got := sessionReadProjection(&session.Info{}, transcriptpkg.Page{Entries: []transcriptpkg.Entry{{
			Message: transcriptpkg.UIMessage{
				Role: "assistant",
				Parts: []transcriptpkg.UIMessagePart{
					{Type: "text", Text: "Visible reply"},
					{Type: "text", Text: "Nested reply", ParentToolCallID: "tool-1"},
					{
						Type:   "dynamic-tool",
						Input:  json.RawMessage(`{"path":"private"}`),
						Output: json.RawMessage(`"private result"`),
					},
					{Type: "reasoning", Text: "Private reasoning"},
				},
			},
		}}})
		want := []extensioncontract.SessionReadMessage{{Role: "assistant", Text: "Visible reply"}}
		if !slices.Equal(got.Messages, want) {
			t.Fatalf("messages = %#v, want %#v", got.Messages, want)
		}
	})

	t.Run("Should require an explicit ID and deny foreign scope or a missing grant", func(t *testing.T) {
		t.Parallel()
		env := newHostAPITestEnv(t)
		env.grant(extensionName, []string{method}, []string{"session.read"})
		env.grant("ext-list-only", []string{"sessions/list"}, []string{"session.read"})
		sess := env.createSession(t)
		params := extensioncontract.SessionTargetParams{WorkspaceID: env.workspaceID, SessionID: sess.ID}
		_, err := env.call(t, "ext-list-only", method, params)
		assertCapabilityDenied(t, err, method)

		_, err = env.call(t, extensionName, method, extensioncontract.SessionTargetParams{WorkspaceID: env.workspaceID})
		assertRPCErrorCode(t, err, HostAPIInvalidParamsCode)

		foreign := env.addForeignWorkspace(t)
		_, err = env.call(t, extensionName, method, extensioncontract.SessionTargetParams{
			WorkspaceID: foreign.WorkspaceID, SessionID: sess.ID,
		})
		assertRPCErrorCode(t, err, HostAPINotFoundCode)

		ctx := withHostAPIInstanceKey(t.Context(), InstanceKey{Name: extensionName, ProfileID: env.marketingID})
		_, err = env.callWithContext(ctx, t, extensionName, method, params)
		assertRPCErrorCode(t, err, HostAPINotFoundCode)
	})
}

func TestHostAPIHandlerSessionsListReturnsAuthorizedSessions(t *testing.T) {
	t.Parallel()

	env := newHostAPITestEnv(t)
	env.grant("ext-allowed", []string{"sessions/list"}, []string{"session.read"})

	sess := env.createSession(t)
	result, err := env.call(t, "ext-allowed", "sessions/list", map[string]string{"workspace": env.workspaceID})
	if err != nil {
		t.Fatalf("Handle(sessions/list) error = %v", err)
	}

	var sessionsList []hostAPISessionSummary
	decodeResult(t, result, &sessionsList)
	if len(sessionsList) != 1 {
		t.Fatalf("sessions/list len = %d, want 1", len(sessionsList))
	}
	if sessionsList[0].ID != sess.ID {
		t.Fatalf("sessions/list[0].ID = %q, want %q", sessionsList[0].ID, sess.ID)
	}
	if sessionsList[0].Agent != "coder" {
		t.Fatalf("sessions/list[0].Agent = %q, want coder", sessionsList[0].Agent)
	}
	if sessionsList[0].Runtime.Status != sess.Info().RuntimeStatus {
		t.Fatalf(
			"sessions/list[0].Runtime.Status = %q, want %q",
			sessionsList[0].Runtime.Status,
			sess.Info().RuntimeStatus,
		)
	}

	t.Run("Should list the successor and hide its predecessor", func(t *testing.T) {
		t.Parallel()
		env := newHostAPITestEnv(t)
		env.grant("ext-allowed", []string{"sessions/list"}, []string{"session.read"})
		ctx := testutil.Context(t)
		source, err := env.sessions.CreateAccepted(ctx, new(session.CreateAcceptedOpts{Session: session.CreateOpts{
			AgentName: "coder", Workspace: env.workspaceID, Type: session.SessionTypeUser,
		}}))
		if err != nil {
			t.Fatal(err)
		}
		replacement, err := env.sessions.ContinueSession(ctx, session.ContinueSessionOpts{
			SourceSessionID: source.ID, WorkspaceID: env.workspaceID, ProfileID: source.ProfileID,
			AgentName: "coder", ReplaceSource: true, IdempotencyKey: "extension-list-replacement",
		})
		if err != nil || replacement.Child == nil {
			t.Fatalf("ContinueSession() = %+v, %v", replacement, err)
		}

		result, err := env.call(t, "ext-allowed", "sessions/list", map[string]string{"workspace": env.workspaceID})
		if err != nil {
			t.Fatal(err)
		}
		var rows []hostAPISessionSummary
		decodeResult(t, result, &rows)
		if len(rows) != 1 || rows[0].ID != replacement.Child.ID {
			t.Fatalf("sessions/list = %+v, want only successor %s", rows, replacement.Child.ID)
		}
	})

	// Invariant: the list takes the archive state from the inventory, and a workspace filter does not
	// read the sessions of other workspaces.
	t.Run("Should filter live, stopped and archived sessions without a status read for each", func(t *testing.T) {
		t.Parallel()
		env := newHostAPITestEnv(t)
		env.grant("ext-allowed", []string{"sessions/list"}, []string{"session.read"})
		foreign := env.addForeignWorkspace(t)
		create := func(workspaceID string, stop, archive bool) string {
			t.Helper()
			sess, err := env.sessions.Create(t.Context(), new(session.CreateOpts{
				AgentName: "coder", Workspace: workspaceID, Type: session.SessionTypeSystem,
			}))
			if err != nil {
				t.Fatal(err)
			}
			if stop {
				if err := env.sessions.Stop(t.Context(), sess.ID); err != nil {
					t.Fatal(err)
				}
			}
			if archive {
				if _, err := env.sessions.Archive(t.Context(), workspaceID, sess.ID); err != nil {
					t.Fatal(err)
				}
			}
			return sess.ID
		}
		live, stopped := create(env.workspaceID, false, false), create(env.workspaceID, true, false)
		archived := create(env.workspaceID, true, true)
		foreignLive, foreignStopped := create(foreign.ID, false, false), create(foreign.ID, true, false)
		foreignArchived := create(foreign.ID, true, true)

		for _, tc := range []struct {
			name      string
			params    map[string]string
			want      []string
			fullReads int
		}{
			{"active sessions of one workspace", map[string]string{"workspace": env.workspaceID},
				[]string{live, stopped}, 0},
			{"archived sessions of one workspace", map[string]string{"workspace": env.workspaceID, "archive": "only"},
				[]string{archived}, 0},
			{"every session of one workspace", map[string]string{"workspace": env.workspaceID, "archive": "include"},
				[]string{live, stopped, archived}, 0},
			{"active sessions of every workspace", map[string]string{},
				[]string{live, stopped, foreignLive, foreignStopped}, 1},
			{"archived sessions of every workspace", map[string]string{"archive": "only"},
				[]string{archived, foreignArchived}, 1},
		} {
			reads := &inventoryReadSessionManager{Manager: env.sessions}
			env.handler.sessions = reads
			result, err := env.call(t, "ext-allowed", "sessions/list", tc.params)
			if err != nil {
				t.Fatalf("%s: %v", tc.name, err)
			}
			var rows []hostAPISessionSummary
			decodeResult(t, result, &rows)
			got := make([]string, 0, len(rows))
			for _, row := range rows {
				got = append(got, row.ID)
				if want := row.ID == archived || row.ID == foreignArchived; (row.ArchivedAt != nil) != want {
					t.Fatalf(
						"%s: session %s archived_at = %v, want archived = %t",
						tc.name,
						row.ID,
						row.ArchivedAt,
						want,
					)
				}
			}
			slices.Sort(got)
			slices.Sort(tc.want)
			if !slices.Equal(got, tc.want) {
				t.Fatalf("%s: sessions/list = %v, want %v", tc.name, got, tc.want)
			}
			if reads.statusReads != 0 || reads.fullReads != tc.fullReads {
				t.Fatalf("%s: %d status reads and %d full reads, want 0 and %d",
					tc.name, reads.statusReads, reads.fullReads, tc.fullReads)
			}
		}
	})
}

// inventoryReadSessionManager counts the reads that make a list expensive on a large catalog.
type inventoryReadSessionManager struct {
	*session.Manager
	statusReads int
	fullReads   int
}

func (m *inventoryReadSessionManager) Status(ctx context.Context, id string) (*session.Info, error) {
	m.statusReads++
	return m.Manager.Status(ctx, id)
}

func (m *inventoryReadSessionManager) ListAll(ctx context.Context) ([]*session.Info, error) {
	m.fullReads++
	return m.Manager.ListAll(ctx)
}

// TestVerdictAndUsageWorkspaceBindings checks the Host API binding boundary.
func TestVerdictAndUsageWorkspaceBindings(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		method  protocol.HostAPIMethod
		binding HostAPIWorkspaceBinding
		field   string
	}{
		{protocol.HostAPIMethodSessionsVerdict, HostAPIWorkspaceBindingPath, "workspace"},
		{protocol.HostAPIMethodSessionsUsage, HostAPIWorkspaceBindingID, "workspace_id"},
		{protocol.HostAPIMethodSessionsUsageSummary, HostAPIWorkspaceBindingID, "workspace_id"},
	} {
		t.Run(string(tc.method), func(t *testing.T) {
			t.Parallel()
			binding, ok := HostAPIWorkspaceBindingFor(tc.method)
			if !ok || binding != tc.binding {
				t.Fatalf("binding = %v, %v; want %v", binding, ok, tc.binding)
			}
			raw, err := json.Marshal(map[string]string{tc.field: "foreign"})
			if err != nil {
				t.Fatal(err)
			}
			_, err = BindHostAPIWorkspaceParams(t.Context(), raw, binding, "bound", "/bound", nil)
			if err == nil || !strings.Contains(err.Error(), "conflicts with the bound workspace") {
				t.Fatalf("foreign workspace error = %v", err)
			}
		})
	}
}

func TestHostAPIHandlerBindsWorkspaceScopedExtensionCalls(t *testing.T) {
	t.Parallel()

	t.Run("Should bind workspace-scoped extension calls", func(t *testing.T) {
		t.Parallel()

		for _, method := range protocol.AllHostAPIMethods() {
			if _, ok := hostAPIWorkspaceBindings[method]; !ok {
				t.Fatalf("workspace binding decision missing for %q", method)
			}
		}

		env := newHostAPITestEnv(t)
		const extensionName = "ext-workspace-bound"
		env.grant(extensionName, []string{
			"sessions/list",
			"automation/jobs/get",
			"automation/jobs/update",
			"automation/jobs/delete",
			"automation/jobs/trigger",
			"automation/jobs/runs",
			"automation/triggers/get",
			"automation/triggers/update",
			"automation/triggers/delete",
			"automation/triggers/runs",
			"automation/runs",
		}, []string{"session.read", "automation.read", "automation.write"})

		owned := env.createSession(t)
		foreignWorkspace := env.addForeignWorkspace(t)
		foreign, err := env.sessions.Create(testutil.Context(t), new(session.CreateOpts{
			AgentName: "coder",
			Workspace: foreignWorkspace.ID,
			Type:      session.SessionTypeSystem,
		}))
		if err != nil {
			t.Fatalf("sessions.Create(foreign) error = %v", err)
		}
		t.Cleanup(func() {
			if err := env.sessions.Stop(testutil.Context(t), foreign.ID); err != nil {
				t.Errorf("sessions.Stop(foreign) cleanup error = %v", err)
			}
		})

		ctx := withHostAPIResourceSession(testutil.Context(t), &hostAPIResourceSession{
			Actor: resources.MutationActor{
				Kind: resources.MutationActorKindExtension,
				ID:   extensionName,
				MaxScope: resources.ResourceScope{
					Kind: resources.ResourceScopeKindWorkspace,
					ID:   env.workspace.ID,
				},
			},
		})
		result, err := env.callWithContext(ctx, t, extensionName, "sessions/list", nil)
		if err != nil {
			t.Fatalf("Handle(sessions/list omitted workspace) error = %v", err)
		}
		var sessionsList []hostAPISessionSummary
		decodeResult(t, result, &sessionsList)
		if len(sessionsList) != 1 || sessionsList[0].ID != owned.ID {
			t.Fatalf("sessions/list = %#v, want only owned session %q", sessionsList, owned.ID)
		}

		_, err = env.callWithContext(ctx, t, extensionName, "sessions/list", map[string]string{
			"workspace": foreignWorkspace.ID,
		})
		assertRPCErrorCode(t, err, HostAPIInvalidParamsCode)
		assertErrorContains(t, err, "conflicts with the bound workspace")

		foreignJob, err := env.automation.CreateJob(testutil.Context(t), automationpkg.Job{
			Name:        "foreign-boundary-job",
			Scope:       automationpkg.AutomationScopeWorkspace,
			WorkspaceID: foreignWorkspace.ID,
			AgentName:   "coder",
			Prompt:      "foreign",
			Schedule: &automationpkg.ScheduleSpec{
				Mode:     automationpkg.ScheduleModeEvery,
				Interval: "1h",
			},
			Enabled:   true,
			Retry:     automationpkg.DefaultRetryConfig(),
			FireLimit: automationpkg.DefaultFireLimitConfig(),
			Source:    automationpkg.JobSourceDynamic,
		})
		if err != nil {
			t.Fatalf("CreateJob(foreign) error = %v", err)
		}
		ownedJob := foreignJob
		ownedJob.ID = ""
		ownedJob.Name = "owned-boundary-job"
		ownedJob.WorkspaceID = env.workspace.ID
		ownedJob, err = env.automation.CreateJob(testutil.Context(t), ownedJob)
		if err != nil {
			t.Fatalf("CreateJob(owned) error = %v", err)
		}
		foreignTrigger, err := env.automation.CreateTrigger(testutil.Context(t), automationpkg.Trigger{
			Name:        "foreign-boundary-trigger",
			Scope:       automationpkg.AutomationScopeWorkspace,
			WorkspaceID: foreignWorkspace.ID,
			AgentName:   "coder",
			Event:       "ext.boundary.foreign",
			Prompt:      "foreign",
			Enabled:     true,
			Retry:       automationpkg.DefaultRetryConfig(),
			FireLimit:   automationpkg.DefaultFireLimitConfig(),
			Source:      automationpkg.JobSourceDynamic,
		}, automationpkg.WebhookSecretWrite{})
		if err != nil {
			t.Fatalf("CreateTrigger(foreign) error = %v", err)
		}

		for _, tc := range []struct {
			name          string
			method        string
			foreignParams map[string]any
			missingParams map[string]any
		}{
			{
				name:          "Should hide a foreign job read",
				method:        "automation/jobs/get",
				foreignParams: map[string]any{"id": foreignJob.ID},
				missingParams: map[string]any{"id": "job-missing"},
			},
			{
				name:          "Should hide a foreign job update",
				method:        "automation/jobs/update",
				foreignParams: map[string]any{"id": foreignJob.ID, "prompt": "changed"},
				missingParams: map[string]any{"id": "job-missing", "prompt": "changed"},
			},
			{
				name:          "Should hide a foreign job deletion",
				method:        "automation/jobs/delete",
				foreignParams: map[string]any{"id": foreignJob.ID},
				missingParams: map[string]any{"id": "job-missing"},
			},
			{
				name:          "Should hide a foreign job trigger",
				method:        "automation/jobs/trigger",
				foreignParams: map[string]any{"id": foreignJob.ID},
				missingParams: map[string]any{"id": "job-missing"},
			},
			{
				name:          "Should hide foreign job runs",
				method:        "automation/jobs/runs",
				foreignParams: map[string]any{"id": foreignJob.ID},
				missingParams: map[string]any{"id": "job-missing"},
			},
			{
				name:          "Should hide a foreign trigger read",
				method:        "automation/triggers/get",
				foreignParams: map[string]any{"id": foreignTrigger.ID},
				missingParams: map[string]any{"id": "trigger-missing"},
			},
			{
				name:          "Should hide a foreign trigger update",
				method:        "automation/triggers/update",
				foreignParams: map[string]any{"id": foreignTrigger.ID, "prompt": "changed"},
				missingParams: map[string]any{"id": "trigger-missing", "prompt": "changed"},
			},
			{
				name:          "Should hide a foreign trigger deletion",
				method:        "automation/triggers/delete",
				foreignParams: map[string]any{"id": foreignTrigger.ID},
				missingParams: map[string]any{"id": "trigger-missing"},
			},
			{
				name:          "Should hide foreign trigger runs",
				method:        "automation/triggers/runs",
				foreignParams: map[string]any{"id": foreignTrigger.ID},
				missingParams: map[string]any{"id": "trigger-missing"},
			},
			{
				name:          "Should hide foreign filtered runs",
				method:        "automation/runs",
				foreignParams: map[string]any{"job_id": foreignJob.ID},
				missingParams: map[string]any{"job_id": "job-missing"},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				_, missingErr := env.callWithContext(ctx, t, extensionName, tc.method, tc.missingParams)
				if missingErr == nil {
					t.Fatalf("Handle(%s missing) error = nil, want not found", tc.method)
				}
				_, foreignErr := env.callWithContext(ctx, t, extensionName, tc.method, tc.foreignParams)
				if foreignErr == nil {
					t.Fatalf("Handle(%s foreign) error = nil, want not found", tc.method)
				}
				if fmt.Sprintf("%T:%v", foreignErr, foreignErr) != fmt.Sprintf("%T:%v", missingErr, missingErr) {
					t.Fatalf(
						"Handle(%s foreign) error = %T:%v, want missing-target result %T:%v",
						tc.method,
						foreignErr,
						foreignErr,
						missingErr,
						missingErr,
					)
				}
			})
		}

		ownedResult, err := env.callWithContext(
			ctx,
			t,
			extensionName,
			"automation/jobs/get",
			map[string]any{"id": ownedJob.ID},
		)
		if err != nil {
			t.Fatalf("Handle(automation/jobs/get owned) error = %v", err)
		}
		var fetchedOwned automationpkg.Job
		decodeResult(t, ownedResult, &fetchedOwned)
		if fetchedOwned.ID != ownedJob.ID {
			t.Fatalf("automation/jobs/get owned id = %q, want %q", fetchedOwned.ID, ownedJob.ID)
		}

		canceledCtx, cancel := context.WithCancel(ctx)
		cancel()
		if _, err := env.handler.automationJobForBoundSession(
			canceledCtx,
			env.automation,
			ownedJob.ID,
		); !errors.Is(err, context.Canceled) {
			t.Fatalf("automationJobForBoundSession(canceled) error = %v, want context.Canceled", err)
		}
		if _, err := env.handler.automationTriggerForBoundSession(
			canceledCtx,
			env.automation,
			foreignTrigger.ID,
		); !errors.Is(err, context.Canceled) {
			t.Fatalf("automationTriggerForBoundSession(canceled) error = %v, want context.Canceled", err)
		}
	})
}

func TestHostAPIHandlerSessionsListReturnsCapabilityDeniedWithoutSessionRead(t *testing.T) {
	t.Parallel()

	env := newHostAPITestEnv(t)
	env.grant("ext-denied", nil, nil)

	_, err := env.call(t, "ext-denied", "sessions/list", nil)
	assertCapabilityDenied(t, err, "sessions/list")
}

func TestHostAPIHandlerSessionsCreateReturnsSessionID(t *testing.T) {
	t.Parallel()

	env := newHostAPITestEnv(t)
	env.grant("ext-create", []string{"sessions/create"}, []string{"session.write"})

	result, err := env.call(t, "ext-create", "sessions/create", map[string]any{
		"agent":     "coder",
		"workspace": env.workspaceID,
	})
	if err != nil {
		t.Fatalf("Handle(sessions/create) error = %v", err)
	}

	var created hostAPISessionCreateResult
	decodeResult(t, result, &created)
	if created.SessionID == "" {
		t.Fatal("sessions/create session_id = empty, want non-empty")
	}
	waitForHostAPISessionState(t, env.sessions, created.SessionID, session.StateActive)

	_, err = env.call(t, "ext-create", "sessions/create", map[string]any{
		"agent":         "coder",
		"workspace":     env.workspaceID,
		"unknown_field": "legacy",
	})
	assertRPCErrorCode(t, err, HostAPIInvalidParamsCode)
	assertErrorContains(t, err, "unknown_field")
}

func TestHostAPIHandlerSessionsCreateUsesDurableLogicalAcceptance(t *testing.T) {
	t.Parallel()

	t.Run("Should accept a logical session without prompt or runtime", func(t *testing.T) {
		t.Parallel()

		sessions := &recordingHostAPISessionManager{}
		handler := &HostAPIHandler{sessions: sessions}
		raw := json.RawMessage(`{
			"agent":"coder",
			"workspace":"ws-alpha"
		}`)

		ctx := withHostAPIInstanceKey(t.Context(), ProfileInstanceKey("ext-origin", "profile-marketing", "ws-alpha"))
		result, err := handler.handleSessionsCreate(withHostAPIExtensionName(ctx, "ext-origin"), raw)
		if err != nil {
			t.Fatalf("handleSessionsCreate() error = %v", err)
		}
		if len(sessions.createCalls) != 0 {
			t.Fatalf("Create() calls = %#v, want atomic accepted create only", sessions.createCalls)
		}
		if len(sessions.acceptedCreateCalls) != 1 {
			t.Fatalf("CreateAccepted() calls = %#v, want one", sessions.acceptedCreateCalls)
		}
		accepted := sessions.acceptedCreateCalls[0]
		if string(accepted.Session.Origin.Kind) != "extension" || accepted.Session.Origin.ID != "ext-origin" {
			t.Fatalf("origin = %#v", accepted.Session.Origin)
		}
		if accepted.Session.AgentName != "coder" || accepted.Session.Workspace != "ws-alpha" {
			t.Fatalf("CreateAccepted() Session = %#v", accepted.Session)
		}
		if accepted.Session.ProfileID != "profile-marketing" {
			t.Fatalf("CreateAccepted() profile = %q, want profile-marketing", accepted.Session.ProfileID)
		}
		var created hostAPISessionCreateResult
		decodeResult(t, result, &created)
		if created.SessionID != "sess-accepted" {
			t.Fatalf("sessions/create result = %#v", created)
		}
	})
}

func TestDecodeHostAPIParamsRejectsUnknownFieldsByDefault(t *testing.T) {
	t.Parallel()

	var params struct {
		WorkspaceID string `json:"workspace_id"`
	}
	err := decodeHostAPIParams(json.RawMessage(`{"workspace_id":"ws-1","legacy":true}`), &params)
	assertRPCErrorCode(t, err, HostAPIInvalidParamsCode)
	assertErrorContains(t, err, "legacy")
}

func TestHostAPIHandlerSessionsCreateReturnsCapabilityDeniedWithoutSessionWrite(t *testing.T) {
	t.Parallel()

	env := newHostAPITestEnv(t)
	env.grant("ext-denied", nil, nil)

	_, err := env.call(t, "ext-denied", "sessions/create", map[string]string{
		"agent":     "coder",
		"workspace": env.workspaceID,
	})
	assertCapabilityDenied(t, err, "sessions/create")
}

func TestHostAPIHandlerSessionsPromptReturnsTurnIDAndPersistsEvents(t *testing.T) {
	t.Parallel()

	env := newHostAPITestEnv(t)
	env.grant("ext-prompt", []string{"sessions/prompt"}, []string{"session.write"})

	sess := env.createSession(t)
	result, err := env.call(t, "ext-prompt", "sessions/prompt", map[string]string{
		"workspace_id":    env.workspaceID,
		"session_id":      sess.ID,
		"message":         "hello from extension",
		"message_id":      "msg-extension",
		"idempotency_key": "idem-extension",
	})
	if err != nil {
		t.Fatalf("Handle(sessions/prompt) error = %v", err)
	}

	var prompt hostAPISessionPromptResult
	decodeResult(t, result, &prompt)
	if prompt.TurnID == "" {
		t.Fatal("sessions/prompt turn_id = empty, want non-empty")
	}
	if prompt.MessageID != "msg-extension" || prompt.IdempotencyKey != "idem-extension" || prompt.Replayed {
		t.Fatalf("sessions/prompt identity result = %#v", prompt)
	}

	events, err := env.sessions.Events(testutil.Context(t), sess.ID, store.EventQuery{TurnID: prompt.TurnID})
	if err != nil {
		t.Fatalf("sessions.Events(%q) error = %v", sess.ID, err)
	}
	if len(events) == 0 {
		t.Fatal("sessions events = empty, want prompt events")
	}
	if events[0].TurnID != prompt.TurnID {
		t.Fatalf("events[0].TurnID = %q, want %q", events[0].TurnID, prompt.TurnID)
	}
}

func TestHostAPIHandlerSessionsPromptRequiresDurableIdentity(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		params map[string]any
		want   string
	}{
		{
			name: "Should reject a missing message id",
			params: map[string]any{
				"workspace_id": "ws-1", "session_id": "sess-1", "message": "hello", "idempotency_key": "idem-1",
			},
			want: "message_id is required",
		},
		{
			name: "Should reject a missing idempotency key",
			params: map[string]any{
				"workspace_id": "ws-1", "session_id": "sess-1", "message": "hello", "message_id": "msg-1",
			},
			want: "idempotency_key is required",
		},
		{
			name: "Should reject a sender reservation request with a new invocation",
			params: map[string]any{
				"session_id": "sess-1", "message": "hello", "message_id": "msg-1", "idempotency_key": "idem-1",
				"require_sender_reservation": true, "invocation_id": "next", "wait": "admission", "when_busy": "queue",
			},
			want: "require_sender_reservation requires a background admission with when_busy set to queue",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler := &HostAPIHandler{}
			_, err := handler.handleSessionsPrompt(testutil.Context(t), mustMarshalRawMessage(t, tt.params))
			assertRPCErrorCode(t, err, HostAPIInvalidParamsCode)
			assertErrorContains(t, err, tt.want)
		})
	}
}

func TestHostAPIHandlerSessionsStopStopsSession(t *testing.T) {
	t.Parallel()

	env := newHostAPITestEnv(t)
	env.grant("ext-stop", []string{"sessions/stop"}, []string{"session.write"})

	sess := env.createSession(t)
	captured := false
	env.handler.archiveProcesses = hostAPIArchiveProcessFixture{refresh: func() {
		current, err := env.sessions.Status(t.Context(), sess.ID)
		if err != nil || current.State == session.StateStopped {
			t.Fatalf("process ownership capture after stop: %+v, %v", current, err)
		}
		captured = true
	}}
	if _, err := env.call(t, "ext-stop", "sessions/stop", map[string]string{
		"workspace_id": env.workspaceID,
		"session_id":   sess.ID,
	}); err != nil {
		t.Fatalf("Handle(sessions/stop) error = %v", err)
	}

	if !captured {
		t.Fatal("stop did not capture the session process ownership")
	}
	info, err := env.sessions.Status(testutil.Context(t), sess.ID)
	if err != nil {
		t.Fatalf("sessions.Status(%q) error = %v", sess.ID, err)
	}
	if info.State != session.StateStopped {
		t.Fatalf("stopped session state = %q, want %q", info.State, session.StateStopped)
	}
}

func TestHostAPIHandlerSessionsArchiveRoundTrip(t *testing.T) {
	t.Parallel()

	t.Run("Should archive and unarchive a stopped session", func(t *testing.T) {
		t.Parallel()

		env := newHostAPITestEnv(t)
		env.grant(
			"ext-archive",
			[]string{"sessions/archive", "sessions/unarchive", "sessions/list"},
			[]string{"session.write", "session.read"},
		)
		sess := env.createSession(t)
		if err := env.sessions.Stop(testutil.Context(t), sess.ID); err != nil {
			t.Fatalf("sessions.Stop() error = %v", err)
		}

		result, err := env.call(t, "ext-archive", "sessions/archive", map[string]string{
			"workspace_id": env.workspaceID,
			"session_id":   sess.ID,
		})
		if err != nil {
			t.Fatalf("Handle(sessions/archive) error = %v", err)
		}
		var archived hostAPISessionStatus
		decodeResult(t, result, &archived)
		if archived.ArchivedAt == nil || archived.State != session.StateStopped {
			t.Fatalf("sessions/archive result = %#v, want archived stopped session", archived)
		}

		defaultResult, err := env.call(
			t,
			"ext-archive",
			"sessions/list",
			map[string]string{"workspace": env.workspaceID},
		)
		if err != nil {
			t.Fatalf("Handle(sessions/list default) error = %v", err)
		}
		var defaultList []hostAPISessionSummary
		decodeResult(t, defaultResult, &defaultList)
		if len(defaultList) != 0 {
			t.Fatalf("sessions/list default = %#v, want archived session excluded", defaultList)
		}

		archiveResult, err := env.call(t, "ext-archive", "sessions/list", map[string]string{
			"workspace": env.workspaceID,
			"archive":   "only",
		})
		if err != nil {
			t.Fatalf("Handle(sessions/list archive=only) error = %v", err)
		}
		var archivedList []hostAPISessionSummary
		decodeResult(t, archiveResult, &archivedList)
		if len(archivedList) != 1 || archivedList[0].ID != sess.ID || archivedList[0].ArchivedAt == nil {
			t.Fatalf("sessions/list archive=only = %#v, want archived session", archivedList)
		}

		result, err = env.call(t, "ext-archive", "sessions/unarchive", map[string]string{
			"workspace_id": env.workspaceID,
			"session_id":   sess.ID,
		})
		if err != nil {
			t.Fatalf("Handle(sessions/unarchive) error = %v", err)
		}
		var restored hostAPISessionStatus
		decodeResult(t, result, &restored)
		if restored.ArchivedAt != nil {
			t.Fatalf("sessions/unarchive result = %#v, want archive marker cleared", restored)
		}
	})

	t.Run("Should terminate archived session processes within the owning profile and workspace", func(t *testing.T) {
		t.Parallel()
		env := newHostAPITestEnv(t)
		env.grant("ext-archive", []string{"sessions/archive"}, []string{"session.write"})
		parent := env.createSession(t)
		plain := map[string]string{"workspace_id": env.workspaceID, "session_id": parent.ID, "processes": "terminate"}
		_, refused := env.call(t, "ext-archive", "sessions/archive", plain)
		assertRPCErrorCode(t, refused, CapabilityDeniedCode)
		if rpc, ok := errors.AsType[*subprocess.RPCError](
			refused,
		); !ok ||
			!bytes.Contains(rpc.Data, []byte("processes_not_owned")) {
			t.Fatalf("unowned archive request = %v", refused)
		}
		WithHostAPISessionChildren(env.registry, env.sessions, nil)(env.handler)
		receipt, err := json.Marshal(childCreationReceipt{
			Owner: "ext-archive", Intent: childCreationIntent{ParentID: parent.ID, Agent: "coder"},
		})
		if err != nil {
			t.Fatal(err)
		}
		sess, err := env.sessions.CreateAccepted(t.Context(), &session.CreateAcceptedOpts{
			Session: session.CreateOpts{
				AgentName: "coder", Workspace: env.workspace.ID, Type: session.SessionTypeUser,
				Origin:  workspaceaccess.Origin{Kind: workspaceaccess.ActorExtension, ID: "ext-archive"},
				Lineage: &store.SessionLineage{ParentSessionID: parent.ID, Kind: store.LineageKindProvenance},
			},
			Annotation: &store.SessionAnnotation{
				Namespace: "ext-archive",
				Key:       "owned",
				Kind:      "member",
				Name:      "test",
			},
			AnnotationIntent: string(receipt),
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := env.sessions.Stop(t.Context(), sess.ID); err != nil {
			t.Fatal(err)
		}
		terminations := 0
		owner := sessionprocess.Owner{
			SessionID:   sess.ID,
			WorkspaceID: env.workspaceID,
			ProfileID:   store.DefaultProfileID,
		}
		captured := sessionprocess.Identity{PID: 3001, StartedAt: time.Now().UTC()}
		targetProcess := procutil.ScannedProcess{PID: captured.PID, StartedAt: captured.StartedAt}
		otherProcess := procutil.ScannedProcess{PID: 3002}
		processFixture := hostAPIArchiveProcessFixture{
			processes: []sessionprocess.Process{
				{
					Owner:          owner,
					ScannedProcess: targetProcess,
				},
				{Owner: sessionprocess.Owner{SessionID: "another-session", WorkspaceID: env.workspaceID,
					ProfileID: store.DefaultProfileID}, ScannedProcess: otherProcess},
			},
			terminate: func(id string, targets []sessionprocess.Identity, scope sessionprocess.Scope, allowed func(sessionprocess.Owner) bool) {
				terminations++
				foreignProfile, foreignWorkspace := owner, owner
				foreignProfile.ProfileID = "other"
				foreignWorkspace.WorkspaceID = "other"
				if id != sess.ID || scope != sessionprocess.Captured || len(targets) != 1 || targets[0] != captured ||
					!allowed(owner) || allowed(foreignProfile) || allowed(foreignWorkspace) {
					t.Fatalf("unexpected process cleanup scope: id=%q, scope=%v targets=%v", id, scope, targets)
				}
			},
		}
		input := map[string]string{"workspace_id": env.workspaceID, "session_id": sess.ID}
		env.handler.archiveProcesses = hostAPIArchiveProcessFixture{unsupported: true}
		input["processes"] = "terminate"
		_, unsupported := env.call(t, "ext-archive", "sessions/archive", input)
		if rpc, ok := errors.AsType[*subprocess.RPCError](
			unsupported,
		); !ok ||
			!bytes.Contains(rpc.Data, []byte("processes_unsupported")) {
			t.Fatalf("unsupported archive request = %v", unsupported)
		}
		env.handler.archiveProcesses = processFixture
		delete(input, "processes")
		if _, err := env.call(t, "ext-archive", "sessions/archive", input); err != nil || terminations != 0 {
			t.Fatalf("legacy archive ran cleanup: calls=%d, error=%v", terminations, err)
		}
		input["processes"] = "terminate"
		for range 2 {
			result, err := env.call(t, "ext-archive", "sessions/archive", input)
			if err != nil {
				t.Fatal(err)
			}
			var archived hostAPISessionStatus
			decodeResult(t, result, &archived)
			if archived.ArchivedAt == nil {
				t.Fatal("cleanup lost the archived state")
			}
		}
		if terminations != 2 {
			t.Fatalf(
				"retry must finish process cleanup even if the session is already archived: %d calls",
				terminations,
			)
		}
		env.handler.archiveCaptureStore = env.registry
		env.handler.archiveProcesses = hostAPIArchiveProcessFixture{refreshErr: errors.New("capture failed")}
		if err := env.handler.captureProcessesBeforeStop(t.Context(), sess.ID); err != nil {
			t.Fatal(err)
		}
		env.handler.archiveProcesses = processFixture
		_, failed := env.call(t, "ext-archive", "sessions/archive", input)
		if rpc, ok := errors.AsType[*subprocess.RPCError](failed); !ok ||
			!bytes.Contains(rpc.Data, []byte("processes_capture_incomplete")) || terminations != 2 {
			t.Fatalf("cleanup uncertainty was lost: calls=%d, err=%v", terminations, failed)
		}
	})

	t.Run("Should publish stable session conflict codes", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			err  error
			code string
		}{
			{session.ErrSessionArchived, "session_archived"},
			{session.ErrSessionInLater, "session_in_later"},
			{session.ErrSessionNotActive, "session_not_active"},
			{session.ErrSessionArchiveRequiresStopped, "session_archive_requires_stopped"},
			{store.ErrSessionPromptIdempotencyConflict, "session_prompt_idempotency_conflict"},
		} {
			err := normalizeHostAPIRPCError("sessions/archive", tc.err)
			rpc, ok := errors.AsType[*subprocess.RPCError](err)
			var data map[string]any
			if !ok || json.Unmarshal(rpc.Data, &data) != nil || data["code"] != tc.code {
				t.Errorf("%v normalized to %v with data %v, want %q", tc.err, err, data, tc.code)
			}
		}
	})

	t.Run("Should add a code to admission refusals without changing their envelope", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			err  error
			code string
		}{
			{admission.ErrStarting, "daemon_starting"},
			{admission.ErrDraining, "daemon_draining"},
		} {
			err := normalizeHostAPIRPCError("sessions/prompt", fmt.Errorf("submit prompt: %w", tc.err))
			rpc, ok := errors.AsType[*subprocess.RPCError](err)
			var data map[string]any
			if !ok || rpc.Code != -32603 || rpc.Message != "Internal error" ||
				json.Unmarshal(rpc.Data, &data) != nil || data["code"] != tc.code ||
				data["error"] != "submit prompt: "+tc.err.Error() {
				t.Errorf("%v normalized to %v with data %v, want %q", tc.err, err, data, tc.code)
			}
		}
	})
}

type hostAPIArchiveProcessFixture struct {
	unsupported bool
	refresh     func()
	refreshErr  error
	processes   []sessionprocess.Process
	terminate   func(string, []sessionprocess.Identity, sessionprocess.Scope, func(sessionprocess.Owner) bool)
}

func (f hostAPIArchiveProcessFixture) Refresh(context.Context) (sessionprocess.Snapshot, error) {
	if f.refresh != nil {
		f.refresh()
	}
	return sessionprocess.Snapshot{Supported: !f.unsupported, Processes: f.processes}, f.refreshErr
}

func (f hostAPIArchiveProcessFixture) Terminate(
	_ context.Context, id string, targets []sessionprocess.Identity, scope sessionprocess.Scope,
	allowed func(sessionprocess.Owner) bool,
) ([]sessionprocess.Result, error) {
	f.terminate(id, targets, scope, allowed)
	return []sessionprocess.Result{{Outcome: "terminated"}}, nil
}

func TestHostAPIHandlerSessionsStatusReturnsAuthorizedState(t *testing.T) {
	t.Parallel()

	env := newHostAPITestEnv(t)
	env.grant("ext-status", []string{"sessions/status"}, []string{"session.read"})

	sess := env.createSession(t)
	result, err := env.call(t, "ext-status", "sessions/status", map[string]string{
		"workspace_id": env.workspaceID,
		"session_id":   sess.ID,
	})
	if err != nil {
		t.Fatalf("Handle(sessions/status) error = %v", err)
	}

	var status hostAPISessionStatus
	decodeResult(t, result, &status)
	if status.SessionID != sess.ID {
		t.Fatalf("sessions/status session_id = %q, want %q", status.SessionID, sess.ID)
	}
	if status.State != session.StateActive {
		t.Fatalf("sessions/status state = %q, want %q", status.State, session.StateActive)
	}
	if status.Runtime.Status != sess.Info().RuntimeStatus {
		t.Fatalf(
			"sessions/status runtime status = %q, want %q",
			status.Runtime.Status,
			sess.Info().RuntimeStatus,
		)
	}

	foreign := env.workspace
	foreign.ID = "ws-foreign-registry"
	foreign.WorkspaceID = "ws-foreign"
	foreign.ID = "ws-foreign-registry"
	foreign.RootDir = t.TempDir()
	foreign.Name = "foreign"
	env.workspaces.upsert(&foreign)
	_, err = env.call(t, "ext-status", "sessions/status", map[string]string{
		"workspace_id": foreign.WorkspaceID,
		"session_id":   sess.ID,
	})
	assertRPCErrorCode(t, err, HostAPINotFoundCode)
}

func TestHostAPIHandlerSessionRuntime(t *testing.T) {
	t.Parallel()
	t.Run("Should project nested runtime through session reads", func(t *testing.T) {
		t.Parallel()

		const workspaceID = "ws-runtime"
		info := &session.Info{
			ID:                "sess-runtime",
			Name:              "Runtime session",
			AgentName:         "coder",
			Provider:          "codex",
			Model:             "gpt-5.6",
			ReasoningEffort:   "high",
			Speed:             "fast",
			RuntimeStatus:     session.RuntimeStatusReady,
			RuntimeTransition: session.RuntimeTransitionLiveConfiguration,
			RuntimeFailure:    "runtime warning",
			WorkspaceID:       workspaceID,
			Workspace:         "/tmp/runtime",
			State:             session.StateActive,
			ACPSessionID:      "acp-runtime",
			ACPCapsKnown:      true,
			ACPCaps: acp.Caps{
				SupportsLoadSession:   true,
				PromptImage:           true,
				PromptAudio:           true,
				PromptEmbeddedContext: true,
				SupportedModes:        []string{"edit"},
				ConfigOptions: []acp.SessionConfigOption{
					{ID: "effort", Kind: acp.SessionConfigOptionKindSelect, CurrentValueID: "high"},
					{ID: "fast", Kind: acp.SessionConfigOptionKindBoolean, CurrentBool: new(true)},
				},
			},
			CreatedAt: time.Date(2026, 7, 30, 12, 0, 0, 0, time.UTC),
			UpdatedAt: time.Date(2026, 7, 30, 12, 1, 0, 0, time.UTC),
		}
		handler := &HostAPIHandler{sessions: promptSessionManagerStub{
			listAllFn: func(context.Context) ([]*session.Info, error) {
				return []*session.Info{info}, nil
			},
			statusFn: func(context.Context, string) (*session.Info, error) {
				return info, nil
			},
		}}

		listResult, err := handler.handleSessionsList(testutil.Context(t), nil)
		if err != nil {
			t.Fatalf("handleSessionsList() error = %v", err)
		}
		var listed []hostAPISessionSummary
		decodeResult(t, listResult, &listed)
		if len(listed) != 1 {
			t.Fatalf("sessions/list len = %d, want 1", len(listed))
		}
		assertHostAPISessionRuntimePayload(t, listed[0].Runtime)

		statusResult, err := handler.handleSessionsStatus(
			testutil.Context(t),
			mustMarshalRawMessage(t, map[string]string{
				"workspace_id": workspaceID,
				"session_id":   info.ID,
			}),
		)
		if err != nil {
			t.Fatalf("handleSessionsStatus() error = %v", err)
		}
		var status hostAPISessionStatus
		decodeResult(t, statusResult, &status)
		assertHostAPISessionRuntimePayload(t, status.Runtime)
	})

	t.Run("Should set and clear the durable runtime selection with CAS", func(t *testing.T) {
		t.Parallel()

		env := newHostAPITestEnv(t)
		env.grant(
			"ext-runtime",
			[]string{"sessions/runtime/set", "sessions/runtime/clear"},
			[]string{"session.write"},
		)
		sess := env.createSession(t)
		startsBeforeMutation := env.driver.startSeq.Load()

		setResult, err := env.call(t, "ext-runtime", "sessions/runtime/set", map[string]any{
			"workspace_id": env.workspaceID,
			"session_id":   sess.ID,
			"runtime": map[string]any{
				"provider":         "fake-alt",
				"model":            "model-max",
				"reasoning_effort": "max",
				"speed":            "fast",
			},
			"expected_revision": 0,
		})
		if err != nil {
			t.Fatalf("Handle(sessions/runtime/set) error = %v", err)
		}
		var selected hostAPISessionStatus
		decodeResult(t, setResult, &selected)
		if selected.Runtime.Selected == nil || selected.Runtime.Selected.Provider != "fake-alt" ||
			selected.Runtime.Selected.Model != "model-max" ||
			selected.Runtime.Selected.ReasoningEffort != "max" ||
			selected.Runtime.Selected.Speed != "fast" ||
			selected.Runtime.SelectionRevision != 1 {
			t.Fatalf("sessions/runtime/set runtime = %#v, want selected fake-alt at revision 1", selected.Runtime)
		}

		_, err = env.call(t, "ext-runtime", "sessions/runtime/set", map[string]any{
			"workspace_id": env.workspaceID,
			"session_id":   sess.ID,
			"runtime": map[string]any{
				"provider": "fake",
				"model":    "stale-model",
			},
			"expected_revision": 0,
		})
		assertRPCErrorCode(t, err, 409)

		_, err = env.call(t, "ext-runtime", "sessions/runtime/clear", map[string]any{
			"workspace_id":      env.workspaceID,
			"session_id":        sess.ID,
			"expected_revision": 0,
		})
		assertRPCErrorCode(t, err, 409)

		unchanged, err := env.sessions.Status(testutil.Context(t), sess.ID)
		if err != nil {
			t.Fatalf("Status(after stale runtime mutations) error = %v", err)
		}
		if unchanged.SelectedRuntime == nil || unchanged.SelectedRuntime.Provider != "fake-alt" ||
			unchanged.SelectedRuntime.Model != "model-max" ||
			unchanged.SelectedRuntime.ReasoningEffort != "max" ||
			unchanged.SelectedRuntime.Speed != "fast" || unchanged.RuntimeSelectionRevision != 1 {
			t.Fatalf("runtime after stale mutations = %#v, want unchanged revision 1", unchanged)
		}

		clearResult, err := env.call(t, "ext-runtime", "sessions/runtime/clear", map[string]any{
			"workspace_id":      env.workspaceID,
			"session_id":        sess.ID,
			"expected_revision": 1,
		})
		if err != nil {
			t.Fatalf("Handle(sessions/runtime/clear) error = %v", err)
		}
		var cleared hostAPISessionStatus
		decodeResult(t, clearResult, &cleared)
		if cleared.Runtime.Selected != nil || cleared.Runtime.SelectionRevision != 2 {
			t.Fatalf("sessions/runtime/clear runtime = %#v, want no selection at revision 2", cleared.Runtime)
		}
		if got := env.driver.startSeq.Load(); got != startsBeforeMutation {
			t.Fatalf("runtime selection process starts = %d, want unchanged %d", got, startsBeforeMutation)
		}
	})
}

func TestHostAPISessionRuntimePayloadFromInfoCapabilities(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name  string
		known bool
		caps  acp.Caps
		want  *apicontract.ACPCapsPayload
	}{
		{
			name: "Should omit capabilities before ACP negotiation",
		},
		{
			name:  "Should project negotiated all-false capabilities",
			known: true,
			want:  &apicontract.ACPCapsPayload{},
		},
		{
			name:  "Should project an image-only prompt capability",
			known: true,
			caps:  acp.Caps{PromptImage: true},
			want:  &apicontract.ACPCapsPayload{PromptImage: true},
		},
		{
			name:  "Should project an embedded-context-only prompt capability",
			known: true,
			caps:  acp.Caps{PromptEmbeddedContext: true},
			want:  &apicontract.ACPCapsPayload{PromptEmbeddedContext: true},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := hostAPISessionRuntimePayloadFromInfo(&session.Info{
				ACPCaps:      tc.caps,
				ACPCapsKnown: tc.known,
			}).ACPCaps
			if tc.want == nil {
				if got != nil {
					t.Fatalf("hostAPISessionRuntimePayloadFromInfo() capabilities = %#v, want nil", got)
				}
				return
			}
			if got == nil {
				t.Fatal("hostAPISessionRuntimePayloadFromInfo() capabilities = nil, want payload")
			}
			if got.SupportsLoadSession != tc.want.SupportsLoadSession ||
				got.PromptImage != tc.want.PromptImage ||
				got.PromptAudio != tc.want.PromptAudio ||
				got.PromptEmbeddedContext != tc.want.PromptEmbeddedContext ||
				len(got.SupportedModes) != 0 || len(got.ConfigOptions) != 0 {
				t.Fatalf("hostAPISessionRuntimePayloadFromInfo() capabilities = %#v, want %#v", got, tc.want)
			}
		})
	}
}

func TestHostAPIHandlerSessionsPromptReturnsInterruptRuntimeAdmission(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve the operator wait and the original stop reason in extension receipts", func(t *testing.T) {
		t.Parallel()
		result := hostAPISessionPromptResultFromAdmission(session.SendPromptResult{
			Status: store.SessionPromptResultStatusQueued, Delivery: "queued", QueueEntryID: "pending",
			OperatorWaitReason: "failure",
		})
		if !result.WaitingForOperator || result.StopReason != "failure" ||
			result.Disposition != session.DispositionQueued || result.QueueEntryID != "pending" {
			t.Fatalf("extension receipt = %+v", result)
		}
	})
	t.Run("Should preserve the busy-input mode and expected turn in prompt admission", func(t *testing.T) {
		t.Parallel()

		const workspaceID = "ws-queued-runtime"
		var received session.SendPromptOpts
		handler := &HostAPIHandler{sessions: promptSessionManagerStub{
			statusFn: func(context.Context, string) (*session.Info, error) {
				return &session.Info{ID: "sess-queued-runtime", WorkspaceID: workspaceID}, nil
			},
			eventsFn: func(context.Context, string, store.EventQuery) ([]store.SessionEvent, error) {
				return nil, nil
			},
			sendPromptFn: func(_ context.Context, _ string, opts session.SendPromptOpts) (session.SendPromptResult, error) {
				received = opts
				return session.SendPromptResult{
					Status:          "interrupting",
					Mode:            session.BusyInputModeInterrupt,
					MessageID:       "msg-queued-runtime",
					IdempotencyKey:  "idem-queued-runtime",
					QueueEntryID:    "input-queued",
					QueueGeneration: 7,
					Delivery:        store.SessionInputDeliveryInterruptThenPrompt,
				}, nil
			},
		}}

		result, err := handler.handleSessionsPrompt(testutil.Context(t), mustMarshalRawMessage(t, map[string]any{
			"workspace_id":     workspaceID,
			"session_id":       "sess-queued-runtime",
			"message":          "Replace the active turn with this runtime.",
			"message_id":       "msg-queued-runtime",
			"idempotency_key":  "idem-queued-runtime",
			"mode":             "interrupt",
			"expected_turn_id": "turn-active",
			"runtime": map[string]string{
				"provider":         "codex",
				"model":            "gpt-5.6",
				"reasoning_effort": "high",
				"speed":            "fast",
			},
		}))
		if err != nil {
			t.Fatalf("handleSessionsPrompt() error = %v", err)
		}
		if received.MessageID != "msg-queued-runtime" || received.IdempotencyKey != "idem-queued-runtime" ||
			received.Mode != session.BusyInputModeInterrupt || received.ExpectedTurnID != "turn-active" ||
			received.Runtime == nil || received.Runtime.Provider != "codex" ||
			received.Runtime.Model != "gpt-5.6" || received.Runtime.ReasoningEffort != "high" ||
			received.Runtime.Speed != "fast" {
			t.Fatalf("SendPrompt runtime = %#v, want requested runtime snapshot", received.Runtime)
		}

		var admission hostAPISessionPromptResult
		decodeResult(t, result, &admission)
		if admission.Status != "interrupting" || admission.Mode != apicontract.PromptModeInterrupt ||
			admission.Delivery != store.SessionInputDeliveryInterruptThenPrompt || admission.QueueEntryID != "input-queued" ||
			admission.QueueGeneration != 7 {
			t.Fatalf("sessions/prompt admission = %#v, want interrupt admission metadata", admission)
		}
		if admission.TurnID != "" {
			t.Fatalf("sessions/prompt interrupt turn_id = %q, want empty before delivery", admission.TurnID)
		}
	})
}

func TestHostAPIHandlerSessionInputsUseDurableManagerOperations(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve the stamped sender across queue and conversation reads", func(t *testing.T) {
		t.Parallel()
		const notice = "[swarm test] Updates for the lead"
		raw := json.RawMessage(`{"kind":"extension","provenance":"extension:swarm"}`)
		queued := hostAPISessionInputFromPending(session.PendingInput{Text: notice, Origin: raw})
		message := transcriptpkg.UIMessage{
			Role:     transcriptpkg.UIRoleUser,
			Parts:    []transcriptpkg.UIMessagePart{{Type: "text", Text: notice}},
			Metadata: mustMarshalRawMessage(t, map[string]json.RawMessage{"origin": raw}),
		}
		manual := message
		manual.Metadata = nil
		got := sessionReadProjection(&session.Info{}, transcriptpkg.Page{
			Entries: []transcriptpkg.Entry{{Message: message}, {Message: manual}},
		})
		want := extensioncontract.SessionInputOrigin{Kind: "extension", Provenance: "extension:swarm"}
		if queued.Origin == nil || *queued.Origin != want || len(got.Messages) != 2 ||
			got.Messages[0].Origin == nil || *got.Messages[0].Origin != want || got.Messages[1].Origin != nil {
			t.Fatalf("queue origin = %+v, messages = %+v", queued.Origin, got.Messages)
		}
		wake := hostAPISessionInputFromPending(session.PendingInput{
			OwnerKind: "synthetic", SyntheticKind: "monitor", CoalescedWakes: 3,
		})
		if wake.Origin != nil || wake.OwnerKind != "synthetic" || wake.SyntheticKind != "monitor" ||
			wake.CoalescedWakes != 3 {
			t.Fatalf("coalesced wake = %+v", wake)
		}
	})

	t.Run("Should deny pending inputs and events from a foreign profile", func(t *testing.T) {
		t.Parallel()
		handler := &HostAPIHandler{sessions: promptSessionManagerStub{
			statusFn: func(context.Context, string) (*session.Info, error) {
				return &session.Info{ID: "s", WorkspaceID: "w", ProfileID: "foreign"}, nil
			},
		}}
		raw := mustMarshalRawMessage(t, map[string]string{"workspace_id": "w", "session_id": "s"})
		_, err := handler.handleSessionsInputsList(testutil.Context(t), raw)
		assertRPCErrorCode(t, err, HostAPINotFoundCode)
		_, err = handler.handleSessionsEvents(testutil.Context(t), raw)
		assertRPCErrorCode(t, err, HostAPINotFoundCode)
	})

	t.Run("Should list replace cancel and promote pending input without local state", func(t *testing.T) {
		t.Parallel()

		const (
			workspaceID = "ws-session-inputs"
			sessionID   = "sess-session-inputs"
			entryID     = "input-session-1"
		)
		enqueuedAt := time.Date(2026, 8, 3, 15, 4, 0, 0, time.UTC)
		pending := session.PendingInput{
			ID:              entryID,
			SessionID:       sessionID,
			MessageID:       "msg-original",
			IdempotencyKey:  "idem-original",
			TargetTurnID:    "turn-active",
			Status:          "queued",
			Mode:            session.BusyInputModeQueue,
			Delivery:        store.SessionInputDeliveryAfterTurn,
			Text:            "Run the next check.",
			QueueGeneration: 5,
			EnqueuedAt:      enqueuedAt,
			Runtime: &session.RuntimeSelection{
				Provider: "codex", Model: "gpt-5.6", ReasoningEffort: "high", Speed: "fast",
			},
		}
		handler := &HostAPIHandler{sessions: promptSessionManagerStub{
			statusFn: func(context.Context, string) (*session.Info, error) {
				return &session.Info{ID: sessionID, WorkspaceID: workspaceID}, nil
			},
			listPendingInputsFn: func(_ context.Context, gotSessionID string) ([]session.PendingInput, error) {
				if gotSessionID != sessionID {
					t.Fatalf("ListPendingInputs() session id = %q, want %q", gotSessionID, sessionID)
				}
				return []session.PendingInput{pending}, nil
			},
			replacePendingInputFn: func(
				_ context.Context,
				gotSessionID string,
				gotEntryID string,
				opts session.ReplacePendingInputOpts,
			) (session.PendingInput, error) {
				if gotSessionID != sessionID || gotEntryID != entryID || opts.Text != "Use the narrow check." ||
					opts.MessageID != "msg-replaced" || opts.IdempotencyKey != "idem-replaced" {
					t.Fatalf("ReplacePendingInput() = (%q, %q, %#v)", gotSessionID, gotEntryID, opts)
				}
				updated := pending
				updated.MessageID = opts.MessageID
				updated.IdempotencyKey = opts.IdempotencyKey
				updated.Text = opts.Text
				return updated, nil
			},
			cancelQueuedPromptFn: func(
				_ context.Context,
				gotSessionID string,
				gotEntryID string,
			) (session.SendPromptResult, error) {
				if gotSessionID != sessionID || gotEntryID != entryID {
					t.Fatalf("CancelQueuedPrompt() = (%q, %q)", gotSessionID, gotEntryID)
				}
				return session.SendPromptResult{
					Status: "canceled", Mode: session.BusyInputModeQueue, Delivery: store.SessionInputDeliveryNone,
					QueueEntryID: entryID, QueueGeneration: 5,
				}, nil
			},
			promotePendingInputFn: func(
				_ context.Context,
				gotSessionID string,
				gotEntryID string,
				opts session.PromotePendingInputOpts,
			) (session.SendPromptResult, error) {
				if gotSessionID != sessionID || gotEntryID != entryID || opts.Text != "Prioritize this." ||
					opts.MessageID != "msg-promoted" || opts.IdempotencyKey != "idem-promoted" ||
					opts.ExpectedTurnID != "turn-active" {
					t.Fatalf("PromotePendingInputToSteer() = (%q, %q, %#v)", gotSessionID, gotEntryID, opts)
				}
				return session.SendPromptResult{
					Status: "steering", Mode: session.BusyInputModeSteer,
					Delivery:  store.SessionInputDeliveryInterruptThenPrompt,
					MessageID: "msg-promoted", IdempotencyKey: "idem-promoted", QueueEntryID: entryID,
					QueueGeneration: 6,
				}, nil
			},
		}}

		listResult, err := handler.handleSessionsInputsList(
			testutil.Context(t),
			mustMarshalRawMessage(t, map[string]string{
				"workspace_id": workspaceID, "session_id": sessionID,
			}),
		)
		if err != nil {
			t.Fatalf("handleSessionsInputsList() error = %v", err)
		}
		listed, ok := listResult.(hostAPISessionInputListResult)
		if !ok || len(listed.Inputs) != 1 || listed.Inputs[0].ID != entryID ||
			listed.Inputs[0].Delivery != store.SessionInputDeliveryAfterTurn ||
			listed.Inputs[0].Runtime == nil || listed.Inputs[0].Runtime.Provider != "codex" {
			t.Fatalf("sessions/inputs/list result = %#v", listResult)
		}

		replaceResult, err := handler.handleSessionsInputsReplace(
			testutil.Context(t),
			mustMarshalRawMessage(t, map[string]string{
				"workspace_id": workspaceID, "session_id": sessionID, "queue_entry_id": entryID,
				"text": "Use the narrow check.", "message_id": "msg-replaced", "idempotency_key": "idem-replaced",
			}),
		)
		if err != nil {
			t.Fatalf("handleSessionsInputsReplace() error = %v", err)
		}
		replaced, ok := replaceResult.(hostAPISessionInputResult)
		if !ok || replaced.Input.MessageID != "msg-replaced" || replaced.Input.IdempotencyKey != "idem-replaced" {
			t.Fatalf("sessions/inputs/replace result = %#v", replaceResult)
		}

		cancelResult, err := handler.handleSessionsInputsCancel(
			testutil.Context(t),
			mustMarshalRawMessage(t, map[string]string{
				"workspace_id": workspaceID, "session_id": sessionID, "queue_entry_id": entryID,
			}),
		)
		if err != nil {
			t.Fatalf("handleSessionsInputsCancel() error = %v", err)
		}
		canceled, ok := cancelResult.(hostAPISessionPromptResult)
		if !ok || canceled.Status != "canceled" || canceled.Delivery != store.SessionInputDeliveryNone ||
			canceled.QueueEntryID != entryID {
			t.Fatalf("sessions/inputs/cancel result = %#v", cancelResult)
		}

		promoteResult, err := handler.handleSessionsInputsPromote(
			testutil.Context(t),
			mustMarshalRawMessage(t, map[string]string{
				"workspace_id": workspaceID, "session_id": sessionID, "queue_entry_id": entryID,
				"text": "Prioritize this.", "message_id": "msg-promoted", "idempotency_key": "idem-promoted",
				"expected_turn_id": "turn-active",
			}),
		)
		if err != nil {
			t.Fatalf("handleSessionsInputsPromote() error = %v", err)
		}
		promoted, ok := promoteResult.(hostAPISessionPromptResult)
		if !ok || promoted.Status != "steering" || promoted.Delivery != store.SessionInputDeliveryInterruptThenPrompt ||
			promoted.MessageID != "msg-promoted" || promoted.IdempotencyKey != "idem-promoted" {
			t.Fatalf("sessions/inputs/promote result = %#v", promoteResult)
		}
	})
}

func assertHostAPISessionRuntimePayload(t testing.TB, runtime apicontract.SessionRuntimePayload) {
	t.Helper()

	if runtime.Status != session.RuntimeStatusReady ||
		runtime.Transition != session.RuntimeTransitionLiveConfiguration ||
		runtime.Failure != "runtime warning" || runtime.ACPSessionID != "acp-runtime" {
		t.Fatalf("runtime lifecycle payload = %#v", runtime)
	}
	if runtime.Effective == nil || runtime.Effective.Provider != "codex" ||
		runtime.Effective.Model != "gpt-5.6" || runtime.Effective.ReasoningEffort != "high" ||
		runtime.Effective.Speed != "fast" {
		t.Fatalf("runtime effective payload = %#v", runtime.Effective)
	}
	if runtime.ACPCaps == nil || !runtime.ACPCaps.SupportsLoadSession ||
		!runtime.ACPCaps.PromptImage || !runtime.ACPCaps.PromptAudio ||
		!runtime.ACPCaps.PromptEmbeddedContext ||
		len(runtime.ACPCaps.SupportedModes) != 1 || runtime.ACPCaps.SupportedModes[0] != "edit" {
		t.Fatalf("runtime ACP caps payload = %#v", runtime.ACPCaps)
	}
}

func TestHostAPIHandlerSessionsEventsSupportsSinceFilter(t *testing.T) {
	t.Parallel()

	t.Run("Should default to 200 events and continue from the last sequence", func(t *testing.T) {
		t.Parallel()
		const total = 202
		handler := &HostAPIHandler{sessions: promptSessionManagerStub{
			eventsFn: func(_ context.Context, _ string, q store.EventQuery) ([]store.SessionEvent, error) {
				if q.Limit <= 0 || q.Limit > 200 || q.Type != "example" {
					t.Fatalf("query = %#v", q)
				}
				start := q.AfterSequence + 1
				if !q.Forward && q.AfterSequence == 0 {
					start = total - int64(q.Limit) + 1
				}
				events := make([]store.SessionEvent, 0, q.Limit)
				for seq := start; seq <= total && len(events) < q.Limit; seq++ {
					events = append(events, store.SessionEvent{Sequence: seq, Content: "{}"})
				}
				return events, nil
			},
		}}
		query := store.EventQuery{Type: "example"}
		tail, err := handler.sessionEventPage(t.Context(), "normal", query)
		if err != nil || len(tail) != 200 || tail[0].Sequence != 3 || tail[199].Sequence != total {
			t.Fatalf("tail length = %d, error = %v", len(tail), err)
		}
		query.Forward = true
		page, err := handler.sessionEventPage(t.Context(), "normal", query)
		if err != nil || len(page) != 200 || page[0].Sequence != 1 || page[199].Sequence != 200 {
			t.Fatalf("first page length = %d, error = %v", len(page), err)
		}
		query.AfterSequence = page[len(page)-1].Sequence
		next, err := handler.sessionEventPage(t.Context(), "normal", query)
		if err != nil || len(next) != 2 || next[0].Sequence != 201 || next[1].Sequence != total {
			t.Fatalf("next page = %v, error = %v", next, err)
		}
		query.AfterSequence, query.Limit = 0, total
		all, err := handler.sessionEventPage(t.Context(), "normal", query)
		if err != nil || len(all) != total {
			t.Fatalf("explicit limit returned %d events, error = %v", len(all), err)
		}
		for i, event := range all {
			if event.Sequence != int64(i+1) {
				t.Fatalf("event %d has sequence %d, want %d", i, event.Sequence, i+1)
			}
		}
	})
	t.Run("Should refuse oversized event data and negative limits", func(t *testing.T) {
		t.Parallel()
		handler := &HostAPIHandler{sessions: promptSessionManagerStub{
			eventsFn: func(_ context.Context, _ string, q store.EventQuery) ([]store.SessionEvent, error) {
				if q.Limit != 200 {
					t.Fatalf("query = %#v", q)
				}
				return []store.SessionEvent{
					{Sequence: 1, Content: strings.Repeat("x", subprocess.DefaultMaxMessageBytes+1)},
				}, nil
			},
		}}
		_, err := handler.sessionEventPage(t.Context(), "large", store.EventQuery{})
		assertRPCErrorCode(t, err, HostAPIInvalidParamsCode)
		_, err = handler.sessionEventPage(t.Context(), "normal", store.EventQuery{Limit: -1})
		assertRPCErrorCode(t, err, HostAPIInvalidParamsCode)
	})
	env := newHostAPITestEnv(t)
	env.grant("ext-events", []string{"sessions/events", "sessions/prompt"}, []string{"session.read", "session.write"})

	sess := env.createSession(t)
	if _, err := env.call(t, "ext-events", "sessions/events", map[string]any{
		"workspace_id": env.workspaceID,
		"session_id":   sess.ID,
		"limit":        10,
	}); err != nil {
		t.Fatalf("Handle(sessions/events baseline) error = %v", err)
	}

	since := env.currentTime().Add(-time.Second).Format(time.RFC3339Nano)
	if _, err := env.submitPrompt(t, "ext-events", sess.ID, "show me the timeline"); err != nil {
		t.Fatalf("submitPrompt() error = %v", err)
	}

	result, err := env.call(t, "ext-events", "sessions/events", map[string]any{
		"workspace_id": env.workspaceID,
		"session_id":   sess.ID,
		"since":        since,
		"limit":        10,
	})
	if err != nil {
		t.Fatalf("Handle(sessions/events) error = %v", err)
	}

	var events []hostAPISessionEvent
	decodeResult(t, result, &events)
	if len(events) == 0 {
		t.Fatal("sessions/events len = 0, want prompt-related events")
	}
}

func TestHostAPIHandlerSessionsMethodsRequireConfiguredManager(t *testing.T) {
	t.Parallel()

	checker := &CapabilityChecker{}
	checker.Register("ext-sessions", SourceUser, &Manifest{
		Permissions: PermissionsConfig{Requires: []string{"sessions/stop", "sessions/status", "sessions/events"}},
	})

	handler := NewHostAPIHandler(
		nil,
		nil,
		nil,
		WithHostAPICapabilityChecker(checker),
		WithHostAPIRateLimit(1000, 1000),
	)

	tests := []struct {
		name   string
		method string
		params any
	}{
		{
			name:   "ShouldRejectStopWithoutManager",
			method: "sessions/stop",
			params: map[string]any{"workspace_id": "ws-1", "session_id": "sess-1"},
		},
		{
			name:   "ShouldRejectStatusWithoutManager",
			method: "sessions/status",
			params: map[string]any{"workspace_id": "ws-1", "session_id": "sess-1"},
		},
		{
			name:   "ShouldRejectEventsWithoutManager",
			method: "sessions/events",
			params: map[string]any{"workspace_id": "ws-1", "session_id": "sess-1"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			params, err := marshalParams(tt.params)
			if err != nil {
				t.Fatalf("marshalParams() error = %v", err)
			}

			_, err = handler.Handle(testutil.Context(t), "ext-sessions", tt.method, params)
			assertErrorContains(t, err, "session manager is not configured")
		})
	}
}

func TestHostAPIHandlerResourcesListAndGetEnforceSameSourceAndGrantedKinds(t *testing.T) {
	t.Parallel()

	// Invariant: resource calls preserve the complete workspace-profile scope for kernel authorization.
	// Owner: Host API resource boundary; canonical suite: resource handler integration.
	t.Run("Should preserve workspace-profile resource scope", func(t *testing.T) {
		t.Parallel()

		env := newHostAPITestEnv(t)
		const extensionName, nonce = "ext-profile-resources", "nonce-profile-resources"
		env.grantWithResources(t, extensionName,
			[]string{"resources/list", "resources/snapshot"}, nil,
			[]string{"tools"}, resources.ResourceScopeKindWorkspaceProfile)
		env.activateResourceSession(t, extensionName, nonce)
		scope := resources.ResourceScope{
			Kind: resources.ResourceScopeKindWorkspaceProfile,
			ID:   profileWorkspaceScopeID(env.workspace.ID, "marketing"),
		}
		ctx := env.resourceContext(t, extensionName, nonce)
		resourceSession, ok := hostAPIResourceSessionFromContext(ctx)
		if !ok {
			t.Fatal("resource session is missing")
		}
		resourceSession.Actor.MaxScope = scope
		ctx = withHostAPIResourceSession(ctx, resourceSession)
		ctx = withHostAPIInstanceKey(ctx, ProfileInstanceKey(extensionName, env.marketingID, env.workspace.ID))
		params := map[string]any{
			"source_version": 1,
			"records": []map[string]any{{
				"kind": "tool", "id": "profile-search", "scope": scope,
				"spec": hostAPITestToolSpec("profile_search", "Search profile", toolspkg.ToolSourceExtension.String()),
			}},
		}
		if _, err := env.callWithContext(ctx, t, extensionName, "resources/snapshot", params); err != nil {
			t.Fatalf("Handle(resources/snapshot profile) error = %v, data = %v", err, decodeRPCData(t, err))
		}
		result, err := env.callWithContext(ctx, t, extensionName, "resources/list", map[string]any{
			"kind": "tool", "scope": scope,
		})
		if err != nil {
			t.Fatalf("Handle(resources/list profile) error = %v", err)
		}
		var listed []hostAPIResourceRecord
		decodeResult(t, result, &listed)
		if len(listed) != 1 || listed[0].Scope != scope {
			t.Fatalf("resources/list = %#v, want one resource under %#v", listed, scope)
		}
		params["source_version"] = 2
		params["records"].([]map[string]any)[0]["scope"] = resources.ResourceScope{
			Kind: resources.ResourceScopeKindWorkspaceProfile,
			ID:   profileWorkspaceScopeID(env.workspace.ID, "other-profile"),
		}
		_, err = env.callWithContext(ctx, t, extensionName, "resources/snapshot", params)
		assertRPCErrorCode(t, err, 403)
	})

	env := newHostAPITestEnv(t)
	env.grantWithResources(
		t,
		"ext-resources",
		[]string{"resources/list", "resources/get", "resources/snapshot"},
		[]string{"resources.read", "resources.write"},
		[]string{"tools"},
		resources.ResourceScopeKindWorkspace,
	)

	sessionNonce := "nonce-resources"
	env.activateResourceSession(t, "ext-resources", sessionNonce)

	if _, err := env.callResource(t, "ext-resources", sessionNonce, "resources/snapshot", map[string]any{
		"source_version": 1,
		"records": []map[string]any{
			{
				"kind":  "tool",
				"id":    "grep",
				"scope": map[string]any{"kind": "workspace", "id": env.workspaceID},
				"spec":  hostAPITestToolSpec("grep", "search workspace", toolspkg.ToolSourceExtension.String()),
			},
		},
	}); err != nil {
		t.Fatalf("Handle(resources/snapshot) error = %v", err)
	}

	if _, err := env.resources.PutRaw(testutil.Context(t), resources.MutationActor{
		Kind: resources.MutationActorKindDaemon,
		ID:   "host-api-tests",
		Source: resources.ResourceSource{
			Kind: resources.ResourceSourceKind("daemon"),
			ID:   "host-api-tests",
		},
		MaxScope: resources.ResourceScope{Kind: resources.ResourceScopeKindUser},
	}, resources.RawDraft{
		Kind:  resources.ResourceKind("tool"),
		ID:    "foreign",
		Scope: resources.ResourceScope{Kind: resources.ResourceScopeKindWorkspace, ID: env.workspaceID},
		SpecJSON: mustMarshalJSON(t, map[string]any{
			"command": "foreign",
		}),
	}); err != nil {
		t.Fatalf("PutRaw(foreign) error = %v", err)
	}

	listResult, err := env.callResource(t, "ext-resources", sessionNonce, "resources/list", map[string]any{
		"kind": "tool",
	})
	if err != nil {
		t.Fatalf("Handle(resources/list) error = %v", err)
	}

	var listed []hostAPIResourceRecord
	decodeResult(t, listResult, &listed)
	if got, want := len(listed), 1; got != want {
		t.Fatalf("len(resources/list) = %d, want %d", got, want)
	}
	if got, want := listed[0].ID, "grep"; got != want {
		t.Fatalf("resources/list[0].id = %q, want %q", got, want)
	}

	getResult, err := env.callResource(t, "ext-resources", sessionNonce, "resources/get", map[string]any{
		"kind": "tool",
		"id":   "grep",
	})
	if err != nil {
		t.Fatalf("Handle(resources/get own) error = %v", err)
	}

	var own hostAPIResourceRecord
	decodeResult(t, getResult, &own)
	if got, want := own.ID, "grep"; got != want {
		t.Fatalf("resources/get own id = %q, want %q", got, want)
	}
	if got, want := own.Version, int64(1); got != want {
		t.Fatalf("resources/get version = %d, want %d", got, want)
	}

	_, err = env.callResource(t, "ext-resources", sessionNonce, "resources/get", map[string]any{
		"kind": "tool",
		"id":   "foreign",
	})
	assertRPCErrorCode(t, err, 403)

	_, err = env.callResource(t, "ext-resources", sessionNonce, "resources/list", map[string]any{
		"kind": "mcp_server",
	})
	assertRPCErrorCode(t, err, 403)
}

func TestHostAPIHandlerResourcesSnapshotRejectsStaleVersionAndInactiveNonce(t *testing.T) {
	t.Parallel()

	env := newHostAPITestEnv(t)
	env.grantWithResources(
		t,
		"ext-snapshot",
		[]string{"resources/snapshot"},
		[]string{"resources.write"},
		[]string{"tools"},
		resources.ResourceScopeKindWorkspace,
	)

	sessionNonce := "nonce-active"
	env.activateResourceSession(t, "ext-snapshot", sessionNonce)

	params := map[string]any{
		"source_version": 1,
		"records": []map[string]any{
			{
				"kind":  "tool",
				"id":    "grep",
				"scope": map[string]any{"kind": "workspace", "id": env.workspaceID},
				"spec":  hostAPITestToolSpec("grep", "search workspace", toolspkg.ToolSourceExtension.String()),
			},
		},
	}
	if _, err := env.callResource(t, "ext-snapshot", sessionNonce, "resources/snapshot", params); err != nil {
		t.Fatalf("first Handle(resources/snapshot) error = %v", err)
	}

	_, err := env.callResource(t, "ext-snapshot", sessionNonce, "resources/snapshot", params)
	assertRPCErrorCode(t, err, 409)

	env.activateResourceSession(t, "ext-snapshot", "nonce-next")

	_, err = env.callResource(t, "ext-snapshot", sessionNonce, "resources/snapshot", map[string]any{
		"source_version": 2,
		"records":        params["records"],
	})
	assertRPCErrorCode(t, err, 409)
}

func TestHostAPIHandlerResourceSnapshotRequiresWritePermission(t *testing.T) {
	t.Parallel()

	t.Run("Should reject snapshots without write permission", func(t *testing.T) {
		t.Parallel()

		env := newHostAPITestEnv(t)
		env.grantWithResources(
			t,
			"resource-reader",
			[]string{"resources/list"},
			[]string{"resources.read"},
			[]string{"tools"},
			resources.ResourceScopeKindWorkspace,
		)

		sessionNonce := "nonce-resource"
		env.activateResourceSession(t, "resource-reader", sessionNonce)
		if _, err := env.callResource(t, "resource-reader", sessionNonce, "resources/snapshot", map[string]any{
			"source_version": 1,
			"records": []map[string]any{
				{
					"kind":  "tool",
					"id":    "grep",
					"scope": map[string]any{"kind": "workspace", "id": env.workspaceID},
					"spec":  hostAPITestToolSpec("grep", "search workspace", toolspkg.ToolSourceExtension.String()),
				},
			},
		}); err == nil {
			t.Fatal("Handle(resources/snapshot) error = nil, want capability denial without resources/snapshot action")
		} else {
			assertRPCErrorCode(t, err, 403)
		}
	})
}

func TestHostAPIHandlerRetiredMethodReturnsMethodNotFound(t *testing.T) {
	t.Parallel()

	t.Run("Should return method-not-found for a retired Host API call", func(t *testing.T) {
		t.Parallel()

		env := newRegistryTestEnv(t)
		marker := filepath.Join(t.TempDir(), "retired-host-api.json")
		fixture := createManagerTestExtension(t, managerTestManifest("ext-retired", managerManifestOptions{
			command:      helperCommand(t),
			args:         helperArgs(),
			withEnv:      helperEnv("retired_host_call", marker),
			capabilities: []string{"tool.provider"},
			permissions:  []string{"logs/list"},
		}), nil)
		installManagerFixture(t, env.registry, fixture, SourceUser, true)
		manager := NewManager(env.registry)
		if err := manager.Start(t.Context()); err != nil {
			t.Fatalf("Start() error = %v", err)
		}
		t.Cleanup(func() {
			if err := manager.Stop(testutil.Context(t)); err != nil {
				t.Errorf("Stop() error = %v", err)
			}
		})
		manager.mu.RLock()
		var process processHandle
		for _, ext := range manager.extensions {
			process = ext.process
		}
		manager.mu.RUnlock()
		if process == nil {
			t.Fatal("running extension process is missing")
		}
		if err := process.Call(t.Context(), "health_check", nil, nil); err != nil {
			t.Fatalf("Call(health_check) error = %v", err)
		}
		waitForManagerCondition(t, time.Second, func() bool {
			_, err := os.Stat(marker)
			return err == nil
		})
		response, err := os.ReadFile(marker)
		if err != nil {
			t.Fatalf("ReadFile() error = %v", err)
		}
		var rpcError struct {
			Code int `json:"code"`
		}
		if err := json.Unmarshal(response, &rpcError); err != nil {
			t.Fatalf("Unmarshal() error = %v", err)
		}
		if rpcError.Code != -32601 {
			t.Fatalf("Host API error = %s, want method-not-found", response)
		}
		statuses := manager.Statuses()
		if len(statuses) != 1 || !statuses[0].Active {
			t.Fatalf("Statuses() = %#v, want a running extension", statuses)
		}
	})

	t.Run("Should return host_api_retired with replacement over transport", func(t *testing.T) {
		t.Parallel()

		env := newRegistryTestEnv(t)
		marker := filepath.Join(t.TempDir(), "retired-task-host-api.json")
		fixture := createManagerTestExtension(t, managerTestManifest("ext-retired-task", managerManifestOptions{
			command:      helperCommand(t),
			args:         helperArgs(),
			withEnv:      helperEnv("retired_task_host_call", marker),
			capabilities: []string{"tool.provider"},
			permissions:  []string{"logs/list"},
		}), nil)
		installManagerFixture(t, env.registry, fixture, SourceUser, true)
		hostAPI := NewHostAPIHandler(nil, nil, nil)
		manager := NewManager(env.registry, WithHostAPIHandlers(hostAPI))
		if err := manager.Start(t.Context()); err != nil {
			t.Fatalf("Start() error = %v", err)
		}
		t.Cleanup(func() {
			if err := manager.Stop(testutil.Context(t)); err != nil {
				t.Errorf("Stop() error = %v", err)
			}
		})
		manager.mu.RLock()
		var process processHandle
		for _, ext := range manager.extensions {
			process = ext.process
		}
		manager.mu.RUnlock()
		if process == nil {
			t.Fatal("running extension process is missing")
		}
		if err := process.Call(t.Context(), "health_check", nil, nil); err != nil {
			t.Fatalf("Call(health_check) error = %v", err)
		}
		waitForManagerCondition(t, time.Second, func() bool {
			_, err := os.Stat(marker)
			return err == nil
		})
		response, err := os.ReadFile(marker)
		if err != nil {
			t.Fatalf("ReadFile() error = %v", err)
		}
		var rpcError struct {
			Code    int            `json:"code"`
			Message string         `json:"message"`
			Data    map[string]any `json:"data"`
		}
		if err := json.Unmarshal(response, &rpcError); err != nil {
			t.Fatalf("Unmarshal() error = %v", err)
		}
		if rpcError.Code != HostAPIRetiredCode {
			t.Fatalf("Host API error = %s, want code %d", response, HostAPIRetiredCode)
		}
		if rpcError.Data["code"] != ErrCodeHostAPIRetired {
			t.Fatalf("Host API error data.code = %v, want %q", rpcError.Data["code"], ErrCodeHostAPIRetired)
		}
		if rpcError.Data["method"] != "tasks/get" {
			t.Fatalf("Host API error data.method = %v, want tasks/get", rpcError.Data["method"])
		}
		if rpcError.Data["replacement"] != "loops/executions/get" {
			t.Fatalf("Host API error data.replacement = %v, want loops/executions/get", rpcError.Data["replacement"])
		}
		if rpcError.Data["removed_in"] != "v0.8.5" {
			t.Fatalf("Host API error data.removed_in = %v, want v0.8.5", rpcError.Data["removed_in"])
		}
		statuses := manager.Statuses()
		if len(statuses) != 1 || !statuses[0].Active {
			t.Fatalf("Statuses() = %#v, want a running extension", statuses)
		}
	})
}

func TestHostAPIHandlerObserveHealthReturnsSnapshot(t *testing.T) {
	t.Parallel()

	env := newHostAPITestEnv(t)
	env.grant("ext-observe", []string{"observe/health"}, []string{"observe.read"})

	env.createSession(t)
	result, err := env.call(t, "ext-observe", "observe/health", nil)
	if err != nil {
		t.Fatalf("Handle(observe/health) error = %v", err)
	}

	var health observepkg.Health
	decodeResult(t, result, &health)
	if health.ActiveSessions != 1 {
		t.Fatalf("observe/health active_sessions = %d, want 1", health.ActiveSessions)
	}
	if health.Status != "ok" {
		t.Fatalf("observe/health status = %q, want ok", health.Status)
	}
}

func TestHostAPIHandlerListLogsReturnsFilteredEventsWithSince(t *testing.T) {
	t.Parallel()

	env := newHostAPITestEnv(t)
	env.grant("ext-observe", []string{"sessions/prompt", "logs/list"}, []string{"session.write", "logs.read"})

	sess := env.createSession(t)
	since := env.currentTime().Add(-time.Second).Format(time.RFC3339Nano)
	if _, err := env.submitPrompt(t, "ext-observe", sess.ID, "collect observe event"); err != nil {
		t.Fatalf("submitPrompt() error = %v", err)
	}

	result, err := env.call(t, "ext-observe", "logs/list", map[string]any{
		"workspace_id": env.workspaceID,
		"session_id":   sess.ID,
		"since":        since,
		"limit":        20,
	})
	if err != nil {
		t.Fatalf("Handle(logs/list) error = %v", err)
	}

	var events []hostAPISessionEvent
	decodeResult(t, result, &events)
	if len(events) == 0 {
		t.Fatal("logs/list len = 0, want at least one event")
	}

	// The sequence of an event is the cursor, so an extension reads the same rows in smaller pages.
	want := make([]int64, 0, len(events))
	for index := range events {
		want = append(want, events[index].Sequence)
	}
	slices.Sort(want)
	limit, cursor := max(1, len(want)/3), want[len(want)-1]+1
	var paged []int64
	for full := true; full && len(paged) <= len(want); {
		result, err := env.call(t, "ext-observe", "logs/list", map[string]any{
			"workspace_id": env.workspaceID,
			"session_id":   sess.ID,
			"since":        since,
			"limit":        limit,
			"before_seq":   cursor,
		})
		if err != nil {
			t.Fatalf("Handle(logs/list before %d) error = %v", cursor, err)
		}
		var page []hostAPISessionEvent
		decodeResult(t, result, &page)
		for index := range page {
			cursor = min(cursor, page[index].Sequence)
			paged = append(paged, page[index].Sequence)
		}
		full = len(page) == limit
	}
	slices.Sort(paged)
	if want[0] <= 0 || !slices.Equal(paged, want) {
		t.Fatalf("logs/list pages = %v, want the sequences %v", paged, want)
	}
}

func TestHostAPIHandlerListLogsRequiresPermission(t *testing.T) {
	t.Parallel()

	checker := &CapabilityChecker{}
	checker.Register("ext-observe", SourceUser, &Manifest{
		Permissions: PermissionsConfig{Requires: []string{"observe/health"}},
	})
	handler := NewHostAPIHandler(nil, nil, nil, WithHostAPICapabilityChecker(checker))

	_, err := handler.Handle(t.Context(), "ext-observe", "logs/list", mustMarshalRawMessage(t, map[string]any{
		"workspace_id": "ws-permission-check",
		"limit":        1,
	}))
	assertCapabilityDenied(t, err, "logs/list")
	data := decodeRPCData(t, err)
	required, ok := data["required"].([]any)
	if !ok || len(required) != 1 || required[0] != "logs/list" {
		t.Fatalf("rpc data required = %#v, want [logs/list]", data["required"])
	}
}

func TestHostAPIHandlerSkillsListReturnsWorkspaceSkills(t *testing.T) {
	t.Parallel()

	env := newHostAPITestEnv(t)
	env.grant("ext-skills", []string{"skills/list"}, []string{"skills.read"})

	result, err := env.call(t, "ext-skills", "skills/list", map[string]any{"workspace": env.workspaceID})
	if err != nil {
		t.Fatalf("Handle(skills/list) error = %v", err)
	}

	var listed []hostAPISkillSummary
	decodeResult(t, result, &listed)
	if len(listed) == 0 {
		t.Fatal("skills/list len = 0, want workspace skill")
	}
	if listed[0].Name != "workspace-review" {
		t.Fatalf("skills/list[0].Name = %q, want workspace-review", listed[0].Name)
	}
	if !listed[0].Enabled || !listed[0].Activation.Active {
		t.Fatalf("skills/list[0] = %#v, want enabled and active", listed[0])
	}
	if listed[0].Origin != "" {
		t.Fatalf("skills/list[0].Origin = %q, want compozy-native empty origin", listed[0].Origin)
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("json.Marshal(skills/list result) error = %v", err)
	}
	if !bytes.Contains(encoded, []byte(`"origin":""`)) {
		t.Fatalf("skills/list result = %s, want explicit origin field", encoded)
	}
}

func TestPromptSubmissionFromStoredEventsUsesSyntheticBoundary(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 4, 18, 14, 0, 0, 0, time.UTC)
	events := []store.SessionEvent{
		mustStoredPromptEvent(t, "ev-synth", 1, acp.AgentEvent{
			Type:      acp.EventTypeSyntheticReentry,
			TurnID:    "turn-synth",
			Timestamp: now,
			Text:      "daemon wake-up",
			Synthetic: &acp.PromptSyntheticMeta{
				TaskRunID: "run-1",
				Reason:    "task_run_completed",
				Summary:   "background work finished",
			},
		}),
		mustStoredPromptEvent(t, "ev-agent", 2, acp.AgentEvent{
			Type:      acp.EventTypeAgentMessage,
			TurnID:    "turn-synth",
			Timestamp: now.Add(time.Second),
			Text:      "ready",
		}),
	}

	submission, err := promptSubmissionFromStoredEvents(events)
	if err != nil {
		t.Fatalf("promptSubmissionFromStoredEvents() error = %v", err)
	}
	if got, want := submission.TurnID, "turn-synth"; got != want {
		t.Fatalf("submission.TurnID = %q, want %q", got, want)
	}
}

func TestPromptTurnIDFromStoredEventsPrefersFirstPromptBoundary(t *testing.T) {
	t.Parallel()

	events := []store.SessionEvent{
		{Type: acp.EventTypeToolCall, TurnID: "turn-tool"},
		{Type: acp.EventTypeUserMessage, TurnID: "turn-user"},
		{Type: acp.EventTypeSyntheticReentry, TurnID: "turn-synth"},
	}

	if got, want := promptTurnIDFromStoredEvents(events), "turn-user"; got != want {
		t.Fatalf("promptTurnIDFromStoredEvents() = %q, want %q", got, want)
	}
}

func TestPromptSubmissionFromStoredEventsRejectsMissingPromptBoundary(t *testing.T) {
	t.Parallel()

	_, err := promptSubmissionFromStoredEvents([]store.SessionEvent{{
		Type:   acp.EventTypeAgentMessage,
		TurnID: "turn-agent",
	}})
	if err == nil {
		t.Fatal("promptSubmissionFromStoredEvents() error = nil, want missing boundary error")
	}
	if !strings.Contains(err.Error(), "turn id not found") {
		t.Fatalf("promptSubmissionFromStoredEvents() error = %v, want turn id failure", err)
	}
}

func TestHostAPIHandlerSubmitPromptRejectsMissingSessionManager(t *testing.T) {
	t.Parallel()

	var handler HostAPIHandler
	_, err := handler.submitPrompt(testutil.Context(t), "sess-1", hostAPIPromptRequest{
		Message: "hello", MessageID: "msg-1", IdempotencyKey: "idem-1",
	})
	if err == nil {
		t.Fatal("submitPrompt() error = nil, want missing session manager error")
	}
	if !strings.Contains(err.Error(), "session manager is not configured") {
		t.Fatalf("submitPrompt() error = %v, want session manager configuration failure", err)
	}
}

func TestHostAPIHandlerAdmissionLifetime(t *testing.T) {
	t.Parallel()
	t.Run("Should retain delivery setup after the admission caller disconnects", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		var stream context.Context
		handler := HostAPIHandler{sessions: promptSessionManagerStub{
			sendPromptFn: func(run context.Context, _ string, opts session.SendPromptOpts) (session.SendPromptResult, error) {
				cancel()
				stream = opts.DeliveryContext
				if run.Err() != nil || stream == nil || stream.Err() != nil {
					t.Fatal("client disconnect canceled admission before dispatch")
				}
				return session.SendPromptResult{}, nil
			},
		}}
		if _, err := handler.submitPrompt(ctx, "target", hostAPIPromptRequest{AdmissionOnly: true}); err != nil {
			t.Fatal(err)
		}
		if stream.Err() == nil {
			t.Fatal("unused subscription still open after admission")
		}
	})
}

func TestHostAPIHandlerSubmitPromptRejectsMissingBoundaryEvents(t *testing.T) {
	t.Parallel()

	promptEvents := make(chan acp.AgentEvent)
	close(promptEvents)

	handler := &HostAPIHandler{
		sessions: promptSessionManagerStub{
			sendPromptFn: func(
				_ context.Context,
				_ string,
				_ session.SendPromptOpts,
			) (session.SendPromptResult, error) {
				return session.SendPromptResult{Events: promptEvents}, nil
			},
			eventsFn: func(_ context.Context, _ string, query store.EventQuery) ([]store.SessionEvent, error) {
				if query.Limit == 1 {
					return nil, nil
				}
				return []store.SessionEvent{{
					ID:        "ev-agent",
					Sequence:  1,
					TurnID:    "turn-agent",
					Type:      acp.EventTypeAgentMessage,
					AgentName: "coder",
					Content:   `{"schema":"compozy.session.event.v1","type":"agent_message","text":"reply"}`,
					Timestamp: time.Date(2026, 4, 18, 14, 6, 0, 0, time.UTC),
				}}, nil
			},
		},
	}

	_, err := handler.submitPrompt(testutil.Context(t), "sess-1", hostAPIPromptRequest{
		Message: "hello", MessageID: "msg-1", IdempotencyKey: "idem-1",
	})
	if err == nil {
		t.Fatal("submitPrompt() error = nil, want missing boundary error")
	}
	if !strings.Contains(err.Error(), "turn id not found") {
		t.Fatalf("submitPrompt() error = %v, want turn id failure", err)
	}
}

func TestHostAPIHandlerSubmitPromptRejectsUnexpectedStubCalls(t *testing.T) {
	t.Parallel()

	closedPromptEvents := func() <-chan acp.AgentEvent {
		ch := make(chan acp.AgentEvent)
		close(ch)
		return ch
	}

	tests := []struct {
		name     string
		sessions promptSessionManagerStub
		wantErr  string
	}{
		{
			name: "ShouldRejectMissingPromptCallback",
			sessions: promptSessionManagerStub{
				eventsFn: func(_ context.Context, _ string, _ store.EventQuery) ([]store.SessionEvent, error) {
					return []store.SessionEvent{{
						ID:        "ev-user",
						Sequence:  1,
						TurnID:    "turn-user",
						Type:      acp.EventTypeUserMessage,
						Content:   `{"schema":"compozy.session.event.v1","type":"user_message","text":"hello"}`,
						Timestamp: time.Date(2026, 4, 19, 12, 0, 0, 0, time.UTC),
					}}, nil
				},
			},
			wantErr: "unexpected send prompt call",
		},
		{
			name: "ShouldRejectMissingEventsCallback",
			sessions: promptSessionManagerStub{
				sendPromptFn: func(
					_ context.Context,
					_ string,
					_ session.SendPromptOpts,
				) (session.SendPromptResult, error) {
					return session.SendPromptResult{Events: closedPromptEvents()}, nil
				},
			},
			wantErr: "unexpected events call",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler := &HostAPIHandler{sessions: tt.sessions}
			_, err := handler.submitPrompt(testutil.Context(t), "sess-1", hostAPIPromptRequest{
				Message: "hello", MessageID: "msg-1", IdempotencyKey: "idem-1",
			})
			if err == nil {
				t.Fatalf("submitPrompt() error = nil, want %q", tt.wantErr)
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("submitPrompt() error = %v, want %q", err, tt.wantErr)
			}
		})
	}
}

func TestHostAPIHandlerUnknownMethodReturnsMethodNotFound(t *testing.T) {
	t.Parallel()

	handler := NewHostAPIHandler(nil, nil, nil)
	_, err := handler.Handle(t.Context(), "ext-any", "sessions/missing", nil)
	assertRPCErrorCode(t, err, HostAPIMethodNotFoundCode)
}

func TestHostAPIHandlerRateLimitExceededReturnsRetryAfter(t *testing.T) {
	t.Parallel()

	env := newHostAPITestEnv(t)
	env.grant("ext-rate", []string{"observe/health"}, []string{"observe.read"})

	handler := NewHostAPIHandler(
		env.sessions,
		env.observer,
		env.skills,
		WithHostAPICapabilityChecker(env.checker),
		WithHostAPIWorkspaceResolver(env.workspaces),
		WithHostAPINow(func() time.Time { return env.currentTime() }),
		WithHostAPIRateLimit(1, 1),
	)

	if _, err := handler.Handle(testutil.Context(t), "ext-rate", "observe/health", nil); err != nil {
		t.Fatalf("first Handle(observe/health) error = %v, want nil", err)
	}
	_, err := handler.Handle(testutil.Context(t), "ext-rate", "observe/health", nil)
	assertRPCErrorCode(t, err, HostAPIRateLimitedCode)

	data := decodeRPCData(t, err)
	if _, ok := data["retry_after_ms"]; !ok {
		t.Fatalf("rate limit data = %#v, want retry_after_ms", data)
	}
	if got := data["scope"]; got != "host_api.observe/health" {
		t.Fatalf("rate limit scope = %v, want host_api.observe/health", got)
	}
}

func TestHostAPIHandlerRateLimitUsesConfiguredClockRegardlessOfOptionOrder(t *testing.T) {
	t.Parallel()

	env := newHostAPITestEnv(t)
	env.grant("ext-rate", []string{"observe/health"}, []string{"observe.read"})

	handler := NewHostAPIHandler(
		env.sessions,
		env.observer,
		env.skills,
		WithHostAPICapabilityChecker(env.checker),
		WithHostAPIWorkspaceResolver(env.workspaces),
		WithHostAPIRateLimit(1, 1),
		WithHostAPINow(func() time.Time { return env.currentTime() }),
	)

	if _, err := handler.Handle(testutil.Context(t), "ext-rate", "observe/health", nil); err != nil {
		t.Fatalf("first Handle(observe/health) error = %v, want nil", err)
	}

	env.advanceTime(2 * time.Second)
	if _, err := handler.Handle(testutil.Context(t), "ext-rate", "observe/health", nil); err != nil {
		t.Fatalf("second Handle(observe/health) error = %v, want nil after refill from injected clock", err)
	}
}

func TestHostAPIHandlerWorkspaceRateScopesKeepIndependentBudgets(t *testing.T) {
	t.Parallel()
	env := newHostAPITestEnv(t)
	const name = "ext-scoped-rate"
	methods := []string{hostAPIListLogsPath}
	env.grant(name, methods, []string{"observe.read"})
	other := &workspacepkg.ResolvedWorkspace{ID: "other", RootDir: t.TempDir()}
	env.workspaces.upsert(other)
	resolver := &hostAPIRegistrationFakeResolver{hostAPIFakeWorkspaceResolver: env.workspaces}
	handler := NewHostAPIHandler(env.sessions, env.observer, env.skills,
		WithHostAPICapabilityChecker(env.checker), WithHostAPIWorkspaceResolver(resolver),
		WithHostAPIRateLimit(1, 1), WithHostAPIWorkspaceRateScopes(name),
		WithHostAPINow(func() time.Time { return env.currentTime() }),
	)
	ctx := withHostAPIInstanceKey(t.Context(), ProfileInstanceKey(name, store.DefaultProfileID, ""))
	request := func(workspace string) error {
		raw, err := json.Marshal(map[string]string{"workspace_id": workspace})
		if err != nil {
			t.Fatal(err)
		}
		_, err = handler.Handle(ctx, name, methods[0], raw)
		return err
	}
	if err := request(other.ID); err != nil {
		t.Fatal(err)
	}
	assertRPCErrorCode(t, request(other.RootDir), HostAPIRateLimitedCode)
	if err := request(env.workspaceID); err != nil {
		t.Fatalf("second workspace used the first workspace's budget: %v", err)
	}

	if got := resolver.registrations.Load(); got != 3 {
		t.Fatalf("registration reads = %d, want one for each of 3 requests", got)
	}

	env.advanceTime(11 * time.Minute)
	if err := request(env.workspaceID); err != nil {
		t.Fatal(err)
	}
	if entries := len(handler.limiter.entries); entries != 1 {
		t.Fatalf("idle full rate-limit buckets were retained: %d", entries)
	}
}

func TestHostAPIHandlerCapabilityErrorsCarryMethodAndRequiredCapabilities(t *testing.T) {
	t.Parallel()

	checker := &CapabilityChecker{}
	checker.Register("ext-denied", SourceUser, &Manifest{})
	handler := NewHostAPIHandler(nil, nil, nil, WithHostAPICapabilityChecker(checker))

	tests := []struct {
		method string
		params any
	}{
		{method: "sessions/list", params: nil},
		{method: "sessions/create", params: map[string]any{"agent": "coder", "workspace": "ws-permission-check"}},
		{
			method: "sessions/prompt",
			params: map[string]any{"workspace_id": "ws-permission-check", "session_id": "sess-1", "message": "hello"},
		},
		{
			method: "sessions/stop",
			params: map[string]any{"workspace_id": "ws-permission-check", "session_id": "sess-1"},
		},
		{
			method: "sessions/status",
			params: map[string]any{"workspace_id": "ws-permission-check", "session_id": "sess-1"},
		},
		{
			method: "sessions/events",
			params: map[string]any{"workspace_id": "ws-permission-check", "session_id": "sess-1"},
		},
		{method: "observe/health", params: nil},
		{method: "logs/list", params: map[string]any{"limit": 1}},
		{method: "skills/list", params: map[string]any{"workspace": "ws-permission-check"}},
		{
			method: "automation/jobs",
			params: map[string]any{"scope": "workspace", "workspace_id": "ws-permission-check"},
		},
		{method: "automation/jobs/create", params: map[string]any{
			"name":         "host-api-job",
			"scope":        "workspace",
			"workspace_id": "ws-permission-check",
			"agent_name":   "coder",
			"prompt":       "do work",
			"schedule": map[string]any{
				"mode":     "every",
				"interval": "5m",
			},
		}},
		{method: "automation/triggers/fire", params: map[string]any{
			"event":        "ext.github.push",
			"scope":        "workspace",
			"workspace_id": "ws-permission-check",
		}},
	}

	for _, tt := range tests {
		t.Run(tt.method, func(t *testing.T) {
			t.Parallel()

			_, err := handler.Handle(t.Context(), "ext-denied", tt.method, mustMarshalRawMessage(t, tt.params))
			assertCapabilityDenied(t, err, tt.method)
		})
	}
}

func TestManagerWrapHostHandlerInjectsExtensionNameForHostAPIHandler(t *testing.T) {
	t.Parallel()
	t.Run("Should authorize the session grant while preserving the extension name", func(t *testing.T) {
		t.Parallel()

		checker := &CapabilityChecker{}
		handler := NewHostAPIHandler(nil, nil, nil, WithHostAPICapabilityChecker(checker))
		key := GlobalInstanceKey("ext-wrapped")
		grantID := extensionCapabilityGrantID(key, "session-nonce")
		checker.Register(grantID, SourceUser, &Manifest{
			Permissions: PermissionsConfig{Requires: []string{"observe/health"}},
		})

		var handledExtensionName string
		handler.methods["observe/health"] = func(ctx context.Context, _ json.RawMessage) (any, error) {
			handledExtensionName = hostAPIExtensionNameFromContext(ctx)
			return observepkg.Health{Status: "ok"}, nil
		}

		manager := NewManager(nil, WithCapabilityChecker(checker))
		wrapped := manager.wrapHostHandler(
			key,
			"observe/health",
			&hostAPIResourceSession{Actor: resources.MutationActor{ID: grantID}},
			handler.HandleMethod("observe/health"),
		)

		result, err := wrapped(testutil.Context(t), nil)
		if err != nil {
			t.Fatalf("wrapHostHandler(observe/health) error = %v", err)
		}

		var health observepkg.Health
		decodeResult(t, result, &health)
		if health.Status != "ok" {
			t.Fatalf("wrapped observe/health status = %q, want ok", health.Status)
		}
		if handledExtensionName != key.Name {
			t.Fatalf("handled extension name = %q, want %q", handledExtensionName, key.Name)
		}
	})
}

func TestHostAPIContextHelpersCloneResourceSession(t *testing.T) {
	t.Parallel()

	t.Run("Should isolate resource session snapshots", func(t *testing.T) {
		t.Parallel()

		baseCtx := t.Context()

		if got := withHostAPIResourceSession(baseCtx, nil); got != baseCtx {
			t.Fatalf("withHostAPIResourceSession(background, nil) = %#v, want background context", got)
		}
		if _, ok := hostAPIResourceSessionFromContext(baseCtx); ok {
			t.Fatal("hostAPIResourceSessionFromContext(background) = ok, want false")
		}

		session := &hostAPIResourceSession{
			Actor: resources.MutationActor{
				Kind:         resources.MutationActorKindExtension,
				ID:           "ext-runtime",
				SessionNonce: "nonce-1",
				Source: resources.ResourceSource{
					Kind: resources.ResourceSourceKind("extension"),
					ID:   "ext-runtime",
				},
				MaxScope:      resources.ResourceScope{Kind: resources.ResourceScopeKindUser},
				GrantedKinds:  []resources.ResourceKind{"tool.definition"},
				GrantedScopes: []resources.ResourceScopeKind{resources.ResourceScopeKindUser},
			},
		}

		ctx := withHostAPIResourceSession(baseCtx, session)

		session.Actor.GrantedKinds[0] = "tool.call"

		storedSession, ok := hostAPIResourceSessionFromContext(ctx)
		if !ok {
			t.Fatal("hostAPIResourceSessionFromContext(ctx) = false, want true")
		}
		if got, want := storedSession.Actor.GrantedKinds, []resources.ResourceKind{
			"tool.definition",
		}; !slices.Equal(
			got,
			want,
		) {
			t.Fatalf("storedSession.Actor.GrantedKinds = %#v, want %#v", got, want)
		}
		storedSession.Actor.GrantedKinds[0] = "tool.call"
		reloadedSession, ok := hostAPIResourceSessionFromContext(ctx)
		if !ok {
			t.Fatal("hostAPIResourceSessionFromContext(ctx) after mutation = false, want true")
		}
		if got, want := reloadedSession.Actor.GrantedKinds, []resources.ResourceKind{
			"tool.definition",
		}; !slices.Equal(
			got,
			want,
		) {
			t.Fatalf("reloadedSession.Actor.GrantedKinds = %#v, want %#v", got, want)
		}
	})
}

func TestNormalizeHostAPIRPCErrorMapsResourceStatuses(t *testing.T) {
	t.Parallel()

	sameRPC := subprocess.NewRPCError(499, "unchanged", map[string]string{"error": "keep"})
	sameErr := errors.New("boom")
	const rawToken = "compozy_claim_host-api-error-secret"

	tests := []struct {
		name         string
		method       string
		err          error
		wantCode     int
		wantMessage  string
		wantSame     bool
		wantRedacted bool
	}{
		{name: "nil", method: "resources/list", err: nil},
		{name: "non resource", method: "observe/health", err: sameErr, wantSame: true},
		{name: "rpc passthrough", method: "resources/list", err: sameRPC, wantSame: true},
		{
			name:         "non resource raw claim error",
			method:       "tasks/runs/start",
			err:          fmt.Errorf("provider returned %s", rawToken),
			wantRedacted: true,
		},
		{
			name:   "rpc message and nested data raw claim error",
			method: "tasks/runs/start",
			err: subprocess.NewRPCError(451, "provider returned "+rawToken, map[string]any{
				"claim_token": rawToken,
				"nested": []any{
					map[string]any{"detail": "provider returned " + rawToken},
				},
				rawToken: "discarded",
			}),
			wantCode:     451,
			wantMessage:  "provider returned compozy_claim_[REDACTED]",
			wantRedacted: true,
		},
		{
			name:   "rate limited",
			method: "resources/list",
			err: subprocess.NewRPCError(
				HostAPIRateLimitedCode,
				"slow down",
				map[string]string{"error": "slow"},
			),
			wantCode:    429,
			wantMessage: "Rate limited",
		},
		{
			name:        "forbidden",
			method:      "resources/get",
			err:         resources.ErrPermissionDenied,
			wantCode:    403,
			wantMessage: "Forbidden",
		},
		{
			name:        "conflict",
			method:      "resources/snapshot",
			err:         resources.ErrSessionNotActive,
			wantCode:    409,
			wantMessage: "Conflict",
		},
		{
			name:        "payload too large",
			method:      "resources/snapshot",
			err:         resources.ErrPayloadTooLarge,
			wantCode:    413,
			wantMessage: "Payload too large",
		},
		{
			name:        "not found",
			method:      "resources/get",
			err:         resources.ErrNotFound,
			wantCode:    HostAPINotFoundCode,
			wantMessage: "Not found",
		},
		{
			name:        "invalid params",
			method:      "resources/list",
			err:         resources.ErrValidation,
			wantCode:    HostAPIInvalidParamsCode,
			wantMessage: "Invalid params",
		},
		{name: "default passthrough", method: "resources/list", err: sameErr, wantSame: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := normalizeHostAPIRPCError(tt.method, tt.err)
			if tt.err == nil {
				if got != nil {
					t.Fatalf("normalizeHostAPIRPCError() = %v, want nil", got)
				}
				return
			}
			if tt.wantSame {
				if got != tt.err {
					t.Fatalf("normalizeHostAPIRPCError() = %#v, want original %#v", got, tt.err)
				}
				return
			}
			if tt.wantRedacted {
				if strings.Contains(got.Error(), rawToken) {
					t.Fatalf("normalizeHostAPIRPCError() = %q, leaked raw bearer", got)
				}
				if errors.Unwrap(got) != nil {
					t.Fatalf("normalizeHostAPIRPCError() = %#v, want public error without raw cause", got)
				}
				rpcErr, rpcErrMatched := errors.AsType[*subprocess.RPCError](got)
				if rpcErrMatched {
					if strings.Contains(rpcErr.Message, rawToken) || strings.Contains(string(rpcErr.Data), rawToken) {
						t.Fatalf("sanitized rpc error = %#v, leaked raw bearer", rpcErr)
					}
					if rpcErr.Code != tt.wantCode {
						t.Fatalf("sanitized rpc error code = %d, want %d", rpcErr.Code, tt.wantCode)
					}
					if tt.wantMessage != "" && rpcErr.Message != tt.wantMessage {
						t.Fatalf("sanitized rpc error message = %q, want %q", rpcErr.Message, tt.wantMessage)
					}
					var decoded any
					if len(rpcErr.Data) > 0 && json.Unmarshal(rpcErr.Data, &decoded) != nil {
						t.Fatalf("sanitized rpc data = %s, want valid JSON", rpcErr.Data)
					}
				}
				return
			}

			rpcErr, rpcErrMatched2 := errors.AsType[*subprocess.RPCError](got)
			if !rpcErrMatched2 {
				t.Fatalf("normalizeHostAPIRPCError() type = %T, want *subprocess.RPCError", got)
			}
			if rpcErr.Code != tt.wantCode {
				t.Fatalf("rpcErr.Code = %d, want %d", rpcErr.Code, tt.wantCode)
			}
			if rpcErr.Message != tt.wantMessage {
				t.Fatalf("rpcErr.Message = %q, want %q", rpcErr.Message, tt.wantMessage)
			}
		})
	}
}

func TestRPCCapabilityDeniedUsesHTTPStatusForResourceMethods(t *testing.T) {
	t.Parallel()

	resourceErr := rpcCapabilityDenied(newCapabilityDeniedError("resources/get", []string{"resources.read"}, nil))
	assertRPCErrorCode(t, resourceErr, 403)
	data := decodeRPCData(t, resourceErr)
	if got := data["method"]; got != "resources/get" {
		t.Fatalf("rpc data method = %#v, want resources/get", got)
	}

	observeErr := rpcCapabilityDenied(newCapabilityDeniedError("observe/health", []string{"observe.read"}, nil))
	assertRPCErrorCode(t, observeErr, CapabilityDeniedCode)
}

func TestHostAPIHandlerAutomationTriggerFireRejectsNonExtensionEvent(t *testing.T) {
	t.Parallel()

	env := newHostAPITestEnv(t)
	env.grant("ext-automation", []string{"automation/triggers/fire"}, []string{"automation.write"})

	_, err := env.call(t, "ext-automation", "automation/triggers/fire", map[string]any{
		"event": "session.stopped",
		"scope": "workspace",
		"payload": map[string]any{
			"session_id": "sess-1",
		},
		"workspace_id": env.workspaceID,
	})
	assertRPCErrorCode(t, err, HostAPIInvalidParamsCode)
	data := decodeRPCData(t, err)
	if got := data["error"]; got != `trigger_fire.event must start with "ext."` {
		t.Fatalf("rpc data error = %#v, want ext prefix validation", got)
	}
}

func TestHostAPIHandlerAutomationJobCRUDAndRunQueries(t *testing.T) {
	t.Parallel()

	env := newHostAPITestEnv(t)
	env.grant(
		"ext-automation",
		[]string{
			"automation/jobs",
			"automation/jobs/get",
			"automation/jobs/create",
			"automation/jobs/update",
			"automation/jobs/delete",
			"automation/jobs/trigger",
			"automation/jobs/runs",
			"automation/runs",
		},
		[]string{"automation.read", "automation.write"},
	)

	createResult, err := env.call(t, "ext-automation", "automation/jobs/create", map[string]any{
		"name":         "host-api-job",
		"scope":        "workspace",
		"workspace_id": env.workspace.RootDir,
		"agent_name":   "coder",
		"prompt":       "Original host API job prompt",
		"schedule": map[string]any{
			"mode":     "every",
			"interval": "5m",
		},
	})
	if err != nil {
		t.Fatalf("Handle(automation/jobs/create) error = %v", err)
	}

	var created automationpkg.Job
	decodeResult(t, createResult, &created)
	if created.ID == "" || created.Name != "host-api-job" || created.Source != automationpkg.JobSourceDynamic {
		t.Fatalf("automation/jobs/create result = %#v, want named dynamic job with an ID", created)
	}
	if got, want := created.WorkspaceID, env.workspaceID; got != want {
		t.Fatalf("created workspace_id = %q, want %q", got, want)
	}
	if got, want := created.FailureLimit, automationpkg.DefaultFailureLimit(); got != want {
		t.Fatalf("created failure_limit = %d, want %d", got, want)
	}

	listResult, err := env.call(t, "ext-automation", "automation/jobs", map[string]any{
		"scope":        "workspace",
		"workspace_id": env.workspace.RootDir,
		"enabled":      true,
	})
	if err != nil {
		t.Fatalf("Handle(automation/jobs) error = %v", err)
	}
	var listed extensioncontract.AutomationJobsResult
	decodeResult(t, listResult, &listed)
	if got, want := len(listed.Jobs), 1; got != want {
		t.Fatalf("len(automation/jobs) = %d, want %d", got, want)
	}
	if got, want := listed.Page.Total, 1; got != want {
		t.Fatalf("automation/jobs page total = %d, want %d", got, want)
	}

	getResult, err := env.call(t, "ext-automation", "automation/jobs/get", map[string]any{"id": created.ID})
	if err != nil {
		t.Fatalf("Handle(automation/jobs/get) error = %v", err)
	}
	var fetched automationpkg.Job
	decodeResult(t, getResult, &fetched)
	if got, want := fetched.ID, created.ID; got != want {
		t.Fatalf("automation/jobs/get id = %q, want %q", got, want)
	}

	updateResult, err := env.call(t, "ext-automation", "automation/jobs/update", map[string]any{
		"id":     created.ID,
		"prompt": "Updated host API job prompt",
		"schedule": map[string]any{
			"mode":     "every",
			"interval": "15m",
		},
	})
	if err != nil {
		t.Fatalf("Handle(automation/jobs/update) error = %v", err)
	}
	var updated automationpkg.Job
	decodeResult(t, updateResult, &updated)
	if got, want := updated.Prompt, "Updated host API job prompt"; got != want {
		t.Fatalf("updated prompt = %q, want %q", got, want)
	}
	if updated.Schedule == nil || updated.Schedule.Interval != "15m" {
		t.Fatalf("updated schedule = %#v, want interval 15m", updated.Schedule)
	}

	triggerResult, err := env.call(t, "ext-automation", "automation/jobs/trigger", map[string]any{"id": created.ID})
	if err != nil {
		t.Fatalf("Handle(automation/jobs/trigger) error = %v", err)
	}
	var run automationpkg.Run
	decodeResult(t, triggerResult, &run)
	if got, want := run.JobID, created.ID; got != want {
		t.Fatalf("triggered run job_id = %q, want %q", got, want)
	}

	runsByJobResult, err := env.call(t, "ext-automation", "automation/jobs/runs", map[string]any{"id": created.ID})
	if err != nil {
		t.Fatalf("Handle(automation/jobs/runs) error = %v", err)
	}
	var runsByJob []automationpkg.Run
	decodeResult(t, runsByJobResult, &runsByJob)
	if got, want := len(runsByJob), 1; got != want {
		t.Fatalf("len(automation/jobs/runs) = %d, want %d", got, want)
	}

	allRunsResult, err := env.call(t, "ext-automation", "automation/runs", map[string]any{"job_id": created.ID})
	if err != nil {
		t.Fatalf("Handle(automation/runs) error = %v", err)
	}
	var allRuns []automationpkg.Run
	decodeResult(t, allRunsResult, &allRuns)
	if got, want := len(allRuns), 1; got != want {
		t.Fatalf("len(automation/runs) = %d, want %d", got, want)
	}

	if _, err := env.call(t, "ext-automation", "automation/jobs/delete", map[string]any{"id": created.ID}); err != nil {
		t.Fatalf("Handle(automation/jobs/delete) error = %v", err)
	}
}

func TestHostAPIHandlerAutomationCreateTargetParity(t *testing.T) {
	t.Parallel()

	env := newHostAPITestEnv(t, withHostAPITestLoopStarter(&hostAPITestLoopStarter{}))
	env.grant(
		"ext-automation-targets",
		[]string{"automation/jobs/create", "automation/triggers/create"},
		[]string{"automation.write"},
	)

	_, err := env.call(t, "ext-automation-targets", "automation/jobs/create", map[string]any{
		"name":         "host-api-task-job",
		"scope":        "workspace",
		"workspace_id": env.workspace.RootDir,
		"target_kind":  "agent",
		"schedule": map[string]any{
			"mode":     "every",
			"interval": "5m",
		},
		"task": map[string]any{
			"title": "Scheduled task",
		},
	})
	assertRPCErrorCode(t, err, HostAPIInvalidParamsCode)

	triggerResult, err := env.call(
		t,
		"ext-automation-targets",
		"automation/triggers/create",
		map[string]any{
			"name":         "host-api-loop-trigger",
			"scope":        "workspace",
			"workspace_id": env.workspace.RootDir,
			"target_kind":  "loop",
			"event":        "ext.release.ready",
			"loop_target": map[string]any{
				"workspace_id": env.workspaceID,
				"loop_name":    "release",
				"inputs":       map[string]any{"environment": "staging"},
				"input_mapping": map[string]string{
					"commit": "data.sha",
				},
			},
		},
	)
	if err != nil {
		t.Fatalf("Handle(automation/triggers/create loop target) error = %v", err)
	}
	var trigger apicontract.TriggerPayload
	decodeResult(t, triggerResult, &trigger)
	if trigger.TargetKind != automationpkg.TargetKindLoop || trigger.LoopTarget == nil {
		t.Fatalf("created loop trigger = %#v, want preserved loop target", trigger)
	}
	if got, want := trigger.LoopTarget.LoopName, "release"; got != want {
		t.Fatalf("created loop target name = %q, want %q", got, want)
	}
}

func TestHostAPIHandlerAutomationJobUpdateLoopInputCommand(t *testing.T) {
	t.Parallel()

	createLoopJob := func(t *testing.T, env *hostAPITestEnv, extName string, inputCommand string) automationpkg.Job {
		t.Helper()

		loopTarget := map[string]any{
			"workspace_id": env.workspaceID,
			"loop_name":    "overnight",
			"inputs":       map[string]any{"channel": "nightly"},
		}
		if inputCommand != "" {
			loopTarget["input_command"] = inputCommand
		}
		createResult, err := env.call(t, extName, "automation/jobs/create", map[string]any{
			"name":         "host-api-loop-command",
			"scope":        "workspace",
			"workspace_id": env.workspace.RootDir,
			"target_kind":  "loop",
			"schedule": map[string]any{
				"mode":     "every",
				"interval": "5m",
			},
			"loop_target": loopTarget,
		})
		if err != nil {
			t.Fatalf("Handle(automation/jobs/create loop target) error = %v", err)
		}
		var created automationpkg.Job
		decodeResult(t, createResult, &created)
		if created.LoopTarget == nil {
			t.Fatalf("created loop job = %#v, want a Loop target", created)
		}
		return created
	}

	t.Run("Should patch only the command and preserve a concurrent edit", func(t *testing.T) {
		t.Parallel()

		env := newHostAPITestEnv(t, withHostAPITestLoopStarter(&hostAPITestLoopStarter{}))
		extName := "ext-automation-loop-command"
		env.grant(
			extName,
			[]string{"automation/jobs/create", "automation/jobs/update"},
			[]string{"automation.write"},
		)
		created := createLoopJob(t, env, extName, "scripts/old.sh")

		stored, err := env.automation.GetJob(testutil.Context(t), created.ID)
		if err != nil {
			t.Fatalf("GetJob() error = %v", err)
		}
		if stored.LoopTarget == nil {
			t.Fatalf("stored loop job = %#v, want a Loop target", stored)
		}
		stored.Name = "concurrent-name"
		stored.LoopTarget.Inputs["channel"] = "concurrent"
		if _, err := env.automation.UpdateJob(testutil.Context(t), stored); err != nil {
			t.Fatalf("UpdateJob(concurrent edit) error = %v", err)
		}

		updateResult, err := env.call(t, extName, "automation/jobs/update", map[string]any{
			"id":                 created.ID,
			"loop_input_command": "scripts/next-spec.sh",
		})
		if err != nil {
			t.Fatalf("Handle(automation/jobs/update loop input command) error = %v", err)
		}
		var updated automationpkg.Job
		decodeResult(t, updateResult, &updated)
		if updated.LoopTarget == nil {
			t.Fatalf("updated loop job = %#v, want a Loop target", updated)
		}
		if got, want := updated.LoopTarget.InputCommand, "scripts/next-spec.sh"; got != want {
			t.Fatalf("updated input_command = %q, want %q", got, want)
		}
		if got, want := updated.LoopTarget.LoopName, "overnight"; got != want {
			t.Fatalf("updated loop_name = %q, want the stored %q", got, want)
		}
		if got, want := updated.LoopTarget.Inputs["channel"], "concurrent"; got != want {
			t.Fatalf("updated inputs[channel] = %#v, want the concurrent edit %#v", got, want)
		}
		if got, want := updated.Name, "concurrent-name"; got != want {
			t.Fatalf("updated name = %q, want the concurrent edit %q", got, want)
		}
	})

	t.Run("Should clear the command with an empty value", func(t *testing.T) {
		t.Parallel()

		env := newHostAPITestEnv(t, withHostAPITestLoopStarter(&hostAPITestLoopStarter{}))
		extName := "ext-automation-loop-clear"
		env.grant(
			extName,
			[]string{"automation/jobs/create", "automation/jobs/update"},
			[]string{"automation.write"},
		)
		created := createLoopJob(t, env, extName, "scripts/old.sh")

		updateResult, err := env.call(t, extName, "automation/jobs/update", map[string]any{
			"id":                 created.ID,
			"loop_input_command": "",
		})
		if err != nil {
			t.Fatalf("Handle(automation/jobs/update cleared loop input command) error = %v", err)
		}
		var updated automationpkg.Job
		decodeResult(t, updateResult, &updated)
		if updated.LoopTarget == nil {
			t.Fatalf("updated loop job = %#v, want a Loop target", updated)
		}
		if got := updated.LoopTarget.InputCommand; got != "" {
			t.Fatalf("updated input_command = %q, want empty", got)
		}
		if got, want := updated.LoopTarget.Inputs["channel"], "nightly"; got != want {
			t.Fatalf("updated inputs[channel] = %#v, want the stored %#v", got, want)
		}
	})

	t.Run("Should reject a command-only update on a non-Loop job", func(t *testing.T) {
		t.Parallel()

		env := newHostAPITestEnv(t)
		extName := "ext-automation-agent-command"
		env.grant(
			extName,
			[]string{"automation/jobs/create", "automation/jobs/update"},
			[]string{"automation.write"},
		)
		createResult, err := env.call(t, extName, "automation/jobs/create", map[string]any{
			"name":         "host-api-agent-command",
			"scope":        "workspace",
			"workspace_id": env.workspace.RootDir,
			"agent_name":   "coder",
			"prompt":       "Review the queue",
			"schedule": map[string]any{
				"mode":     "every",
				"interval": "5m",
			},
		})
		if err != nil {
			t.Fatalf("Handle(automation/jobs/create agent target) error = %v", err)
		}
		var created automationpkg.Job
		decodeResult(t, createResult, &created)

		_, err = env.call(t, extName, "automation/jobs/update", map[string]any{
			"id":                 created.ID,
			"loop_input_command": "scripts/next-spec.sh",
		})
		assertRPCErrorCode(t, err, HostAPIInvalidParamsCode)
		assertErrorContains(t, err, "requires a Loop target job")
	})
}

func TestHostAPIHandlerAutomationTriggerCRUDAndConfigGuardrails(t *testing.T) {
	t.Parallel()

	t.Run("Should manage automation trigger CRUD and config guardrails", func(t *testing.T) {
		t.Parallel()

		env := newHostAPITestEnv(t)
		env.grant(
			"ext-automation",
			[]string{
				"automation/triggers",
				"automation/triggers/get",
				"automation/triggers/create",
				"automation/triggers/update",
				"automation/triggers/delete",
				"automation/triggers/runs",
				"automation/triggers/fire",
				"automation/jobs/delete",
				"automation/jobs/update",
			},
			[]string{"automation.read", "automation.write"},
		)

		createResult, err := env.call(t, "ext-automation", "automation/triggers/create", map[string]any{
			"name":         "host-api-trigger",
			"scope":        "workspace",
			"workspace_id": env.workspace.RootDir,
			"agent_name":   "coder",
			"event":        "ext.github.push",
			"prompt":       `Review {{ index .Data "repo" }}`,
			"filter": map[string]string{
				"data.repo": "acme/api",
			},
		})
		if err != nil {
			t.Fatalf("Handle(automation/triggers/create) error = %v", err)
		}

		var created apicontract.TriggerPayload
		decodeResult(t, createResult, &created)
		if got, want := created.WorkspaceID, env.workspaceID; got != want {
			t.Fatalf("created trigger workspace_id = %q, want %q", got, want)
		}
		var createdRaw map[string]any
		decodeResult(t, createResult, &createdRaw)
		if _, ok := createdRaw["webhook_secret_ref"]; ok {
			t.Fatalf("created trigger result includes webhook_secret_ref: %#v", createdRaw)
		}

		listResult, err := env.call(t, "ext-automation", "automation/triggers", map[string]any{
			"scope":        "workspace",
			"workspace_id": env.workspace.RootDir,
			"event":        "ext.github.push",
			"enabled":      true,
		})
		if err != nil {
			t.Fatalf("Handle(automation/triggers) error = %v", err)
		}
		var listed extensioncontract.AutomationTriggersResult
		decodeResult(t, listResult, &listed)
		if got, want := len(listed.Triggers), 1; got != want {
			t.Fatalf("len(automation/triggers) = %d, want %d", got, want)
		}
		if got, want := listed.Page.Total, 1; got != want {
			t.Fatalf("automation/triggers page total = %d, want %d", got, want)
		}

		getResult, err := env.call(t, "ext-automation", "automation/triggers/get", map[string]any{"id": created.ID})
		if err != nil {
			t.Fatalf("Handle(automation/triggers/get) error = %v", err)
		}
		var fetched apicontract.TriggerPayload
		decodeResult(t, getResult, &fetched)
		if got, want := fetched.ID, created.ID; got != want {
			t.Fatalf("automation/triggers/get id = %q, want %q", got, want)
		}

		updateResult, err := env.call(t, "ext-automation", "automation/triggers/update", map[string]any{
			"id":     created.ID,
			"prompt": `Updated {{ index .Data "repo" }}`,
			"filter": map[string]string{
				"data.repo": "acme/api",
			},
		})
		if err != nil {
			t.Fatalf("Handle(automation/triggers/update) error = %v", err)
		}
		var updated apicontract.TriggerPayload
		decodeResult(t, updateResult, &updated)
		if got, want := updated.Prompt, `Updated {{ index .Data "repo" }}`; got != want {
			t.Fatalf("updated trigger prompt = %q, want %q", got, want)
		}

		fireResult, err := env.call(t, "ext-automation", "automation/triggers/fire", map[string]any{
			"event":        "ext.github.push",
			"scope":        "workspace",
			"workspace_id": env.workspaceID,
			"payload": map[string]any{
				"repo": "acme/api",
			},
		})
		if err != nil {
			t.Fatalf("Handle(automation/triggers/fire) error = %v", err)
		}
		var fire automationpkg.TriggerResult
		decodeResult(t, fireResult, &fire)
		if got, want := fire.Matched, 1; got != want {
			t.Fatalf("automation/triggers/fire matched = %d, want %d", got, want)
		}
		if _, err := env.call(t, "ext-automation", "automation/triggers/fire", map[string]any{
			"event":        " ext.github.push",
			"scope":        "workspace",
			"workspace_id": env.workspaceID,
		}); err == nil || !strings.Contains(err.Error(), "Invalid params") {
			t.Fatalf("Handle(automation/triggers/fire padded event) error = %v, want invalid params", err)
		}

		runsResult, err := env.call(t, "ext-automation", "automation/triggers/runs", map[string]any{"id": created.ID})
		if err != nil {
			t.Fatalf("Handle(automation/triggers/runs) error = %v", err)
		}
		var triggerRuns []automationpkg.Run
		decodeResult(t, runsResult, &triggerRuns)
		if got, want := len(triggerRuns), 1; got != want {
			t.Fatalf("len(automation/triggers/runs) = %d, want %d", got, want)
		}

		configJob, err := env.registry.CreateJob(testutil.Context(t), automationpkg.Job{
			ProfileID:   store.DefaultProfileID,
			ID:          "job-config-host-api",
			Scope:       automationpkg.AutomationScopeWorkspace,
			Name:        "config-host-api-job",
			AgentName:   "coder",
			WorkspaceID: env.workspaceID,
			Prompt:      "Config-backed prompt",
			Schedule: &automationpkg.ScheduleSpec{
				Mode:     automationpkg.ScheduleModeEvery,
				Interval: "1h",
			},
			Enabled:   true,
			Retry:     automationpkg.DefaultRetryConfig(),
			FireLimit: automationpkg.DefaultFireLimitConfig(),
			Source:    automationpkg.JobSourceConfig,
		})
		if err != nil {
			t.Fatalf("CreateJob(config) error = %v", err)
		}
		if _, err := env.call(t, "ext-automation", "automation/jobs/update", map[string]any{
			"id":      configJob.ID,
			"enabled": false,
		}); err != nil {
			t.Fatalf("Handle(automation/jobs/update enabled-only) error = %v", err)
		}
		_, err = env.call(t, "ext-automation", "automation/jobs/update", map[string]any{
			"id":     configJob.ID,
			"prompt": "should fail",
		})
		assertRPCErrorCode(t, err, HostAPIInvalidParamsCode)
		_, err = env.call(t, "ext-automation", "automation/jobs/update", map[string]any{
			"id":                 configJob.ID,
			"enabled":            false,
			"loop_input_command": "scripts/next-spec.sh",
		})
		assertRPCErrorCode(t, err, HostAPIInvalidParamsCode)
		assertErrorContains(t, err, "only accept enabled updates")
		_, err = env.call(t, "ext-automation", "automation/jobs/delete", map[string]any{"id": configJob.ID})
		assertRPCErrorCode(t, err, HostAPIInvalidParamsCode)

		configTrigger, err := env.registry.CreateTrigger(testutil.Context(t), automationpkg.Trigger{
			ProfileID:   store.DefaultProfileID,
			ID:          "trigger-config-host-api",
			Scope:       automationpkg.AutomationScopeWorkspace,
			Name:        "config-host-api-trigger",
			AgentName:   "coder",
			WorkspaceID: env.workspaceID,
			Prompt:      `Config {{ index .Data "repo" }}`,
			Event:       "ext.github.push",
			Enabled:     true,
			Retry:       automationpkg.DefaultRetryConfig(),
			FireLimit:   automationpkg.DefaultFireLimitConfig(),
			Source:      automationpkg.JobSourceConfig,
		})
		if err != nil {
			t.Fatalf("CreateTrigger(config) error = %v", err)
		}
		if _, err := env.call(t, "ext-automation", "automation/triggers/update", map[string]any{
			"id":      configTrigger.ID,
			"enabled": false,
		}); err != nil {
			t.Fatalf("Handle(automation/triggers/update enabled-only) error = %v", err)
		}
		_, err = env.call(t, "ext-automation", "automation/triggers/update", map[string]any{
			"id":     configTrigger.ID,
			"prompt": "should fail",
		})
		assertRPCErrorCode(t, err, HostAPIInvalidParamsCode)
		_, err = env.call(t, "ext-automation", "automation/triggers/delete", map[string]any{"id": configTrigger.ID})
		assertRPCErrorCode(t, err, HostAPIInvalidParamsCode)

		if _, err := env.call(
			t,
			"ext-automation",
			"automation/triggers/delete",
			map[string]any{"id": created.ID},
		); err != nil {
			t.Fatalf("Handle(automation/triggers/delete) error = %v", err)
		}
	})

	t.Run("Should let a client only turn a package automation on or off", func(t *testing.T) {
		t.Parallel()

		env := newHostAPITestEnv(t)
		extName := "ext-automation-package"
		env.grant(
			extName,
			[]string{
				"automation/jobs/update",
				"automation/jobs/delete",
				"automation/triggers/update",
				"automation/triggers/delete",
			},
			[]string{"automation.write"},
		)
		job, err := env.registry.CreateJob(testutil.Context(t), automationpkg.Job{
			ProfileID:   store.DefaultProfileID,
			ID:          "job-package-host-api",
			Scope:       automationpkg.AutomationScopeWorkspace,
			Name:        "package-host-api-job",
			AgentName:   "coder",
			WorkspaceID: env.workspaceID,
			Prompt:      "Package prompt",
			Schedule: &automationpkg.ScheduleSpec{
				Mode:     automationpkg.ScheduleModeEvery,
				Interval: "1h",
			},
			Enabled:   true,
			Retry:     automationpkg.DefaultRetryConfig(),
			FireLimit: automationpkg.DefaultFireLimitConfig(),
			Source:    automationpkg.JobSourcePackage,
		})
		if err != nil {
			t.Fatalf("CreateJob(package) error = %v", err)
		}
		trigger, err := env.registry.CreateTrigger(testutil.Context(t), automationpkg.Trigger{
			ProfileID:   store.DefaultProfileID,
			ID:          "trigger-package-host-api",
			Scope:       automationpkg.AutomationScopeWorkspace,
			Name:        "package-host-api-trigger",
			AgentName:   "coder",
			WorkspaceID: env.workspaceID,
			Prompt:      `Package {{ index .Data "repo" }}`,
			Event:       "ext.github.push",
			Enabled:     true,
			Retry:       automationpkg.DefaultRetryConfig(),
			FireLimit:   automationpkg.DefaultFireLimitConfig(),
			Source:      automationpkg.JobSourcePackage,
		})
		if err != nil {
			t.Fatalf("CreateTrigger(package) error = %v", err)
		}

		for _, refused := range []struct {
			method string
			params map[string]any
		}{
			{
				method: "automation/jobs/update",
				params: map[string]any{"id": job.ID, "enabled": false, "expires_at": "2099-01-01T00:00:00Z"},
			},
			{
				method: "automation/triggers/update",
				params: map[string]any{
					"id": trigger.ID, "enabled": false, "target_instance_scope": env.workspaceID,
				},
			},
			{method: "automation/jobs/delete", params: map[string]any{"id": job.ID}},
			{method: "automation/triggers/delete", params: map[string]any{"id": trigger.ID}},
		} {
			_, err := env.call(t, extName, refused.method, refused.params)
			assertRPCErrorCode(t, err, HostAPIInvalidParamsCode)
			assertErrorContains(t, err, "managed automation")
		}

		for method, id := range map[string]string{
			"automation/jobs/update":     job.ID,
			"automation/triggers/update": trigger.ID,
		} {
			result, err := env.call(t, extName, method, map[string]any{"id": id, "enabled": false})
			if err != nil {
				t.Fatalf("Handle(%s package enabled-only) error = %v", method, err)
			}
			var updated struct {
				Enabled bool `json:"enabled"`
			}
			decodeResult(t, result, &updated)
			if updated.Enabled {
				t.Fatalf("Handle(%s package enabled-only) enabled = true, want false", method)
			}
		}
	})
}

func TestHostAPIHandlerAutomationInstanceSettings(t *testing.T) {
	t.Parallel()

	const extName = "ext-automation-instance"
	grantWrites := func(env *hostAPITestEnv) {
		env.grant(
			extName,
			[]string{
				"automation/jobs/create",
				"automation/jobs/update",
				"automation/triggers/create",
				"automation/triggers/update",
			},
			[]string{"automation.write"},
		)
	}

	t.Run("Should return the compatibility warning and accept explicit Act mode", func(t *testing.T) {
		t.Parallel()
		env := newHostAPITestEnv(t)
		grantWrites(env)
		params := map[string]any{
			"name":         "legacy",
			"scope":        "workspace",
			"workspace_id": env.workspace.RootDir,
			"target_kind":  "agent_instance",
			"agent_name":   "coder",
			"prompt":       "Prepare the report.",
			"schedule":     map[string]any{"mode": "every", "interval": "5m"},
		}
		legacy, err := env.call(t, extName, "automation/jobs/create", params)
		if err != nil {
			t.Fatal(err)
		}
		var created automationpkg.Job
		decodeResult(t, legacy, &created)
		if created.DeliveryMode != "check" || created.Warning != automationpkg.DeliveryModeWarning {
			t.Fatalf("legacy job: %+v", created)
		}
		params["name"], params["delivery_mode"] = "explicit", "act"
		explicit, err := env.call(t, extName, "automation/jobs/create", params)
		if err != nil {
			t.Fatal(err)
		}
		var acting automationpkg.Job
		decodeResult(t, explicit, &acting)
		if acting.DeliveryMode != "act" || acting.Warning != "" {
			t.Fatalf("Act job: %+v", acting)
		}
	})
	t.Run("Should store every setting of an agent instance job", func(t *testing.T) {
		t.Parallel()

		env := newHostAPITestEnv(t)
		grantWrites(env)
		createResult, err := env.call(t, extName, "automation/jobs/create", map[string]any{
			"name":                  "host-api-instance-job",
			"scope":                 "workspace",
			"workspace_id":          env.workspace.RootDir,
			"target_kind":           "agent_instance",
			"target_instance_scope": env.workspace.RootDir,
			"agent_name":            "coder",
			"schedule":              map[string]any{"mode": "every", "interval": "5m"},
			"expires_at":            "2099-01-01T00:00:00Z",
			"delivery_mode":         "report_always",
			"respect_quiet_window":  false,
			"required_reads": []map[string]any{{
				"id":            "thread",
				"tool":          "mcp__mail__get_thread",
				"expected_args": map[string]string{"threadId": "A"},
			}},
		})
		if err != nil {
			t.Fatalf("Handle(automation/jobs/create instance settings) error = %v", err)
		}
		var created automationpkg.Job
		decodeResult(t, createResult, &created)
		stored, err := env.automation.GetJob(testutil.Context(t), created.ID)
		if err != nil {
			t.Fatalf("GetJob(created) error = %v", err)
		}
		if got, want := stored.TargetInstanceScope, env.workspaceID; got != want {
			t.Fatalf("created target_instance_scope = %q, want the resolved workspace %q", got, want)
		}
		wantExpiry := time.Date(2099, time.January, 1, 0, 0, 0, 0, time.UTC)
		if stored.ExpiresAt == nil || !stored.ExpiresAt.Equal(wantExpiry) {
			t.Fatalf("created expires_at = %v, want %v", stored.ExpiresAt, wantExpiry)
		}
		if got, want := stored.DeliveryMode, "report_always"; got != want {
			t.Fatalf("created delivery_mode = %q, want %q", got, want)
		}
		if stored.RespectsQuietWindow() {
			t.Fatal("created respect_quiet_window = true, want false")
		}
		if len(stored.RequiredReads) != 1 || stored.RequiredReads[0].ID != "thread" ||
			stored.RequiredReads[0].ExpectedArgs["threadId"] != "A" {
			t.Fatalf("created required_reads = %#v, want the thread read", stored.RequiredReads)
		}

		if _, err := env.call(t, extName, "automation/jobs/update", map[string]any{
			"id":                   created.ID,
			"clear_expires_at":     true,
			"delivery_mode":        "check",
			"respect_quiet_window": true,
			"required_reads":       []map[string]any{},
		}); err != nil {
			t.Fatalf("Handle(automation/jobs/update instance settings) error = %v", err)
		}
		stored, err = env.automation.GetJob(testutil.Context(t), created.ID)
		if err != nil {
			t.Fatalf("GetJob(updated) error = %v", err)
		}
		if stored.ExpiresAt != nil || stored.EffectiveDeliveryMode() != "check" || !stored.RespectsQuietWindow() ||
			len(stored.RequiredReads) != 0 {
			t.Fatalf("updated job settings = %#v, want them cleared", stored)
		}
	})

	t.Run("Should store the instance scope of a trigger and refuse a change of it", func(t *testing.T) {
		t.Parallel()

		env := newHostAPITestEnv(t)
		grantWrites(env)
		createResult, err := env.call(t, extName, "automation/triggers/create", map[string]any{
			"name":                  "host-api-instance-trigger",
			"scope":                 "workspace",
			"workspace_id":          env.workspaceID,
			"target_kind":           "agent_instance",
			"target_instance_scope": env.workspaceID,
			"agent_name":            "coder",
			"event":                 "ext.github.push",
		})
		if err != nil {
			t.Fatalf("Handle(automation/triggers/create instance scope) error = %v", err)
		}
		var created apicontract.TriggerPayload
		decodeResult(t, createResult, &created)
		stored, err := env.automation.GetTrigger(testutil.Context(t), created.ID)
		if err != nil {
			t.Fatalf("GetTrigger(created) error = %v", err)
		}
		if got, want := stored.TargetInstanceScope, env.workspaceID; got != want {
			t.Fatalf("created target_instance_scope = %q, want %q", got, want)
		}

		_, err = env.call(t, extName, "automation/triggers/update", map[string]any{
			"id":                    created.ID,
			"target_instance_scope": "global",
		})
		assertRPCErrorCode(t, err, HostAPIInvalidParamsCode)
		assertErrorContains(t, err, "target identity is immutable")
	})
}

func TestDescribeExtensionProjectsHealthAndState(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 4, 11, 10, 0, 0, 0, time.UTC)
	payload := DescribeExtension(&Extension{
		Manifest: &Manifest{
			Capabilities: CapabilitiesConfig{Provides: []string{"runtime"}},
			Permissions:  PermissionsConfig{Requires: []string{"automation/jobs"}},
			Subprocess:   SubprocessConfig{Command: "ext-runtime"},
		},
		Info: ExtensionInfo{
			Name:    "ext-runtime",
			Version: "1.0.0",
			Enabled: true,
			Source:  SourceUser,
			Capabilities: CapabilitiesConfig{
				Provides: []string{"runtime"},
			},
			Permissions: PermissionsConfig{Requires: []string{"automation/jobs"}},
		},
		Status: ExtensionStatus{
			Active:        true,
			Healthy:       true,
			Registered:    true,
			PID:           42,
			LastStartedAt: now.Add(-5 * time.Minute),
		},
	}, true, now)

	if got, want := payload.Type, "subprocess"; got != want {
		t.Fatalf("DescribeExtension() type = %q, want %q", got, want)
	}
	if got, want := payload.State, "active"; got != want {
		t.Fatalf("DescribeExtension() state = %q, want %q", got, want)
	}
	if got, want := payload.Health, "healthy"; got != want {
		t.Fatalf("DescribeExtension() health = %q, want %q", got, want)
	}
	if payload.UptimeSeconds <= 0 {
		t.Fatalf("DescribeExtension() uptime_seconds = %d, want positive", payload.UptimeSeconds)
	}

	disabled := DescribeExtension(&Extension{
		Info: ExtensionInfo{
			Name:    "ext-disabled",
			Version: "1.0.0",
			Enabled: false,
			Source:  SourceWorkspace,
		},
		Status: ExtensionStatus{Registered: true},
	}, false, now)
	if got, want := disabled.Type, "resource"; got != want {
		t.Fatalf("DescribeExtension(disabled) type = %q, want %q", got, want)
	}
	if got, want := disabled.State, "disabled"; got != want {
		t.Fatalf("DescribeExtension(disabled) state = %q, want %q", got, want)
	}
	if got, want := disabled.Health, "unknown"; got != want {
		t.Fatalf("DescribeExtension(disabled) health = %q, want %q", got, want)
	}

	disabledLive := DescribeExtension(&Extension{
		Info: ExtensionInfo{
			Name:    "ext-disabled-live",
			Version: "1.0.0",
			Enabled: false,
			Source:  SourceUser,
		},
		Status: ExtensionStatus{Registered: true},
	}, true, now)
	if got, want := disabledLive.State, "disabled"; got != want {
		t.Fatalf("DescribeExtension(disabled, daemon running) state = %q, want %q", got, want)
	}
	if got, want := disabledLive.Health, "unknown"; got != want {
		t.Fatalf("DescribeExtension(disabled, daemon running) health = %q, want %q", got, want)
	}

	registered := DescribeExtension(&Extension{
		Info: ExtensionInfo{
			Name:    "ext-registered",
			Version: "1.0.0",
			Enabled: true,
			Source:  SourceUser,
		},
		Status: ExtensionStatus{
			Registered: true,
		},
	}, true, now)
	if got, want := registered.State, "registered"; got != want {
		t.Fatalf("DescribeExtension(registered) state = %q, want %q", got, want)
	}
	if got, want := registered.Health, "healthy"; got != want {
		t.Fatalf("DescribeExtension(registered) health = %q, want %q", got, want)
	}

	unhealthy := DescribeExtension(&Extension{
		Manifest: &Manifest{
			Capabilities: CapabilitiesConfig{Provides: []string{"runtime"}},
			Subprocess:   SubprocessConfig{Command: "ext-runtime"},
		},
		Info: ExtensionInfo{
			Name:    "ext-unhealthy",
			Version: "1.0.0",
			Enabled: true,
			Source:  SourceUser,
			Capabilities: CapabilitiesConfig{
				Provides: []string{"runtime"},
			},
		},
		Status: ExtensionStatus{
			LastError: "boom",
		},
	}, true, now)
	if got, want := unhealthy.State, "error"; got != want {
		t.Fatalf("DescribeExtension(unhealthy) state = %q, want %q", got, want)
	}
	if got, want := unhealthy.Health, "unhealthy"; got != want {
		t.Fatalf("DescribeExtension(unhealthy) health = %q, want %q", got, want)
	}

	enabled := DescribeExtension(&Extension{
		Info: ExtensionInfo{
			Name:    "ext-enabled",
			Version: "1.0.0",
			Enabled: true,
			Source:  SourceUser,
		},
	}, false, now)
	if got, want := enabled.State, "enabled"; got != want {
		t.Fatalf("DescribeExtension(enabled daemon stopped) state = %q, want %q", got, want)
	}
}

func TestHostAPIHandlerAutomationGetterAndMethodHandlers(t *testing.T) {
	t.Parallel()

	env := newHostAPITestEnv(t)
	handler := NewHostAPIHandler(
		env.sessions,
		env.observer,
		env.skills,
		WithHostAPICapabilityChecker(env.checker),
		WithHostAPIWorkspaceResolver(env.workspaces),
		WithHostAPIAutomationGetter(func() HostAPIAutomationManager {
			return env.automation
		}),
	)

	handlers := handler.MethodHandlers()
	if _, ok := handlers[string(protocol.HostAPIMethodAutomationJobs)]; !ok {
		t.Fatal("MethodHandlers() missing automation/jobs handler")
	}
	for _, method := range []protocol.HostAPIMethod{
		protocol.HostAPIMethodLoopExecutionsList,
		protocol.HostAPIMethodLoopExecutionsGet,
		protocol.HostAPIMethodLoopExecutionsResult,
	} {
		if _, ok := handlers[string(method)]; !ok {
			t.Fatalf("MethodHandlers() missing %s handler", method)
		}
	}

	env.checker.Register("ext-automation", SourceUser, &Manifest{
		Permissions: PermissionsConfig{Requires: []string{"automation/jobs"}},
	})

	result, err := handler.Handle(testutil.Context(t), "ext-automation", "automation/jobs", json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("Handle(automation/jobs via getter) error = %v", err)
	}

	var jobsResult extensioncontract.AutomationJobsResult
	decodeResult(t, result, &jobsResult)
	if jobsResult.Jobs == nil {
		t.Fatal("automation/jobs result = nil, want empty slice")
	}
	if got, want := jobsResult.Page.Limit, automationpkg.DefaultListLimit; got != want {
		t.Fatalf("automation/jobs page limit = %d, want %d", got, want)
	}
	if jobsResult.Page.Total != 0 || jobsResult.Page.HasMore || jobsResult.Page.NextCursor != "" {
		t.Fatalf("automation/jobs page = %#v, want empty terminal page", jobsResult.Page)
	}
}

type hostAPITestEnv struct {
	nowMu          sync.RWMutex
	now            time.Time
	promptSequence atomic.Int64
	homePaths      compozyconfig.HomePaths
	workspaceID    string
	workspace      workspacepkg.ResolvedWorkspace
	registry       *globaldb.GlobalDB
	sessions       *session.Manager
	automation     HostAPIAutomationManager
	observer       *observepkg.Observer
	skills         *skillspkg.Registry
	workspaces     *hostAPIFakeWorkspaceResolver
	driver         *hostAPIFakeDriver
	resources      *resources.Kernel
	checker        *CapabilityChecker
	handler        *HostAPIHandler
	profiles       hostAPIProfileReader
	marketingID    string
}

type hostAPITestEnvConfig struct {
	hooks          *hookspkg.Hooks
	loopStarter    automationpkg.LoopStarter
	hostedMCP      session.HostedMCPLauncher
	sessionOpts    []session.Option
	promptQueue    bool
	admissionStore func(*globaldb.GlobalDB) store.SessionPromptAdmissionStore
}

type hostAPITestEnvOption func(*hostAPITestEnvConfig)

func withHostAPITestLoopStarter(starter automationpkg.LoopStarter) hostAPITestEnvOption {
	return func(cfg *hostAPITestEnvConfig) {
		cfg.loopStarter = starter
	}
}

type hostAPITestLoopStarter struct{}

func (*hostAPITestLoopStarter) ValidateLoopTarget(
	context.Context,
	automationpkg.LoopTargetValidationRequest,
) error {
	return nil
}

func (*hostAPITestLoopStarter) StartLoop(
	context.Context,
	automationpkg.LoopStartRequest,
) (automationpkg.LoopStartResult, error) {
	return automationpkg.LoopStartResult{RunID: "looprun-host-api"}, nil
}

func newHostAPITestEnv(t *testing.T, opts ...hostAPITestEnvOption) *hostAPITestEnv {
	t.Helper()

	cfg := hostAPITestEnvConfig{}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}

	homePaths, err := compozyconfig.ResolveHomePathsFrom(filepath.Join(t.TempDir(), "home"))
	if err != nil {
		t.Fatalf("ResolveHomePathsFrom() error = %v", err)
	}
	if err := compozyconfig.EnsureHomeLayout(homePaths); err != nil {
		t.Fatalf("EnsureHomeLayout() error = %v", err)
	}

	workspaceRoot := filepath.Join(t.TempDir(), "workspace")
	skillDir := filepath.Join(workspaceRoot, compozyconfig.DirName, compozyconfig.SkillsDirName, "workspace-review")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatalf("MkdirAll(skillDir) error = %v", err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte(`---
name: workspace-review
description: Review workspace changes
---

Review the workspace changes carefully.
`), 0o644); err != nil {
		t.Fatalf("WriteFile(SKILL.md) error = %v", err)
	}

	baseNow := time.Date(2026, 4, 10, 18, 0, 0, 0, time.UTC)
	env := &hostAPITestEnv{now: baseNow, homePaths: homePaths}
	resolvedWorkspace := workspacepkg.ResolvedWorkspace{
		ID:          "ws-host-api",
		RootDir:     workspaceRoot,
		Name:        "host-api-workspace",
		WorkspaceID: "ws-host-api",
		Config: compozyconfig.Config{
			Defaults: compozyconfig.DefaultsConfig{Agent: "coder"},
			Providers: map[string]compozyconfig.ProviderConfig{
				"fake":     {Command: "fake-agent"},
				"fake-alt": {Command: "fake-agent"},
			},
			Permissions: compozyconfig.PermissionsConfig{Mode: compozyconfig.PermissionModeApproveAll},
		},
		Agents: []compozyconfig.AgentDef{{
			Name:        "coder",
			Provider:    "fake",
			Permissions: string(compozyconfig.PermissionModeApproveAll),
			Prompt:      "You are a reliable coder.",
		}},
		Skills: []workspacepkg.SkillPath{{
			Dir:    skillDir,
			Source: "workspace",
		}},
		ResolvedAt: baseNow,
	}

	workspaces := newHostAPIFakeWorkspaceResolver(&resolvedWorkspace)
	driver := newHostAPIFakeDriver(baseNow)
	source := &hostAPISessionSource{}
	if err := extensionTestGlobalSeed.Clone(homePaths.DatabaseFile); err != nil {
		t.Fatalf("global store seed Clone() error = %v", err)
	}
	registry, err := globaldb.OpenGlobalDB(testutil.Context(t), homePaths.DatabaseFile)
	if err != nil {
		t.Fatalf("globaldb.OpenGlobalDB() error = %v", err)
	}
	t.Cleanup(func() {
		if err := registry.Close(testutil.Context(t)); err != nil {
			t.Errorf("registry.Close() cleanup error = %v", err)
		}
	})
	if err := registry.InsertWorkspace(testutil.Context(t), resolvedWorkspace.Workspace); err != nil {
		t.Fatalf("registry.InsertWorkspace() error = %v", err)
	}
	profileManager, err := profilepkg.NewManager(
		profilepkg.WithStore(registry),
		profilepkg.WithHomePaths(homePaths),
		profilepkg.WithClock(func() time.Time { return env.currentTime() }),
	)
	if err != nil {
		t.Fatalf("profile.NewManager() error = %v", err)
	}
	marketingProfile, err := profileManager.Create(testutil.Context(t), profilepkg.CreateInput{
		Name: "marketing", Color: "#E8572A", Icon: "megaphone",
	})
	if err != nil {
		t.Fatalf("profiles.Create(marketing) error = %v", err)
	}
	resourceKernel, err := resources.NewKernel(
		registry.DB(),
		resources.WithNow(func() time.Time { return env.currentTime() }),
	)
	if err != nil {
		t.Fatalf("resources.NewKernel() error = %v", err)
	}
	resourceCodecs := resources.NewCodecRegistry()
	toolCodec, err := toolspkg.NewResourceCodec()
	if err != nil {
		t.Fatalf("toolspkg.NewResourceCodec() error = %v", err)
	}
	if err := resources.RegisterCodec(resourceCodecs, toolCodec); err != nil {
		t.Fatalf("resources.RegisterCodec(tool) error = %v", err)
	}
	mcpCodec, err := compozyconfig.NewMCPServerResourceCodec()
	if err != nil {
		t.Fatalf("compozyconfig.NewMCPServerResourceCodec() error = %v", err)
	}
	if err := resources.RegisterCodec(resourceCodecs, mcpCodec); err != nil {
		t.Fatalf("resources.RegisterCodec(mcp) error = %v", err)
	}

	observer, err := observepkg.New(testutil.Context(t),
		observepkg.WithRegistry(registry),
		observepkg.WithHomePaths(homePaths),
		observepkg.WithSessionSource(source),
		observepkg.WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))),
		observepkg.WithNow(func() time.Time { return env.currentTime().Add(time.Hour) }),
		observepkg.WithStartTime(baseNow),
	)
	if err != nil {
		t.Fatalf("observe.New() error = %v", err)
	}
	t.Cleanup(func() {
		if err := observer.Close(testutil.Context(t)); err != nil {
			t.Fatalf("observer.Close() error = %v", err)
		}
	})

	var admissionStore store.SessionPromptAdmissionStore = registry
	if cfg.admissionStore != nil {
		admissionStore = cfg.admissionStore(registry)
	}
	sessionOptions := []session.Option{
		session.WithHomePaths(homePaths),
		session.WithProfileNameResolver(profileManager),
		session.WithRuntimeMCPReader(runtimemcp.Reader{DigestKey: []byte("session-runtime-mcp-test-key")}),
		session.WithDriver(driver),
		session.WithHostedMCPLauncher(cfg.hostedMCP),
		session.WithNotifier(observer),
		session.WithWorkspaceResolver(workspaces),
		session.WithStore(storeSessionDB),
		session.WithSessionCatalog(registry),
		session.WithSessionPromptAdmissionStore(admissionStore),
		session.WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))),
		session.WithNow(func() time.Time { return env.currentTime() }),
		session.WithSessionIDGenerator(sequentialSessionIDGenerator("sess")),
		session.WithTurnIDGenerator(sequentialSessionIDGenerator("turn")),
	}
	if cfg.promptQueue {
		sessionOptions = append(sessionOptions, session.WithSessionInputQueueStore(registry))
	}
	sessions, err := session.NewManager(append(sessionOptions, cfg.sessionOpts...)...)
	if err != nil {
		t.Fatalf("session.NewManager() error = %v", err)
	}
	sessions.SetMCPAuthorityResolver(hostAPITestMCPAuthority{sessions: sessions})
	source.manager = sessions

	skillsRegistry := skillspkg.NewRegistry(
		skillspkg.RegistryConfig{},
		skillspkg.WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))),
	)
	checker := &CapabilityChecker{}
	automationOpts := []automationpkg.Option{
		automationpkg.WithStore(registry),
		automationpkg.WithSessions(sessions),
		automationpkg.WithWorkspaceResolver(workspaces),
		automationpkg.WithConfig(compozyconfig.AutomationConfig{
			Timezone:          automationpkg.DefaultTimezone,
			MaxConcurrentJobs: automationpkg.DefaultMaxConcurrentJobs,
			DefaultFireLimit:  automationpkg.DefaultFireLimitConfig(),
		}),
		automationpkg.WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))),
	}
	if cfg.hooks != nil {
		automationOpts = append(automationOpts, automationpkg.WithHooks(cfg.hooks))
	}
	if cfg.loopStarter != nil {
		automationOpts = append(automationOpts, automationpkg.WithLoopStarter(cfg.loopStarter))
	}
	automationManager, err := automationpkg.New(automationOpts...)
	if err != nil {
		t.Fatalf("automation.New() error = %v", err)
	}
	if err := automationManager.Start(testutil.Context(t)); err != nil {
		t.Fatalf("automation.Start() error = %v", err)
	}
	t.Cleanup(func() {
		if err := automationManager.Shutdown(testutil.Context(t)); err != nil {
			t.Fatalf("automation.Shutdown() error = %v", err)
		}
	})

	handler := NewHostAPIHandler(
		sessions,
		observer,
		skillsRegistry,
		WithHostAPIAutomationManager(automationManager),
		WithHostAPILoopExecutions(registry),
		WithHostAPIProfileReader(profileManager),
		WithHostAPICapabilityChecker(checker),
		WithHostAPIWorkspaceResolver(workspaces),
		WithHostAPIResourceStore(resourceKernel),
		WithHostAPIResourceCodecRegistry(resourceCodecs),
		WithHostAPINow(func() time.Time { return env.currentTime() }),
		WithHostAPIRateLimit(1000, 1000),
	)

	env.workspaceID = resolvedWorkspace.WorkspaceID
	env.workspace = resolvedWorkspace
	env.registry = registry
	env.sessions = sessions
	env.automation = automationManager
	env.observer = observer
	env.skills = skillsRegistry
	env.workspaces = workspaces
	env.driver = driver
	env.resources = resourceKernel
	env.checker = checker
	env.handler = handler
	env.profiles = profileManager
	env.marketingID = marketingProfile.ID
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		manager := env.sessions
		if manager == nil {
			return
		}
		activeSessions := manager.List()
		if waitForHostAPIPromptsToSettle(ctx, t, manager, activeSessions) {
			if err := manager.WaitForPromptDrains(ctx); err != nil {
				t.Errorf("sessions.WaitForPromptDrains() cleanup error = %v", err)
			}
		}
		for _, info := range activeSessions {
			if info == nil {
				continue
			}
			if err := manager.Stop(ctx, info.ID); err != nil && !errors.Is(err, session.ErrSessionNotFound) {
				t.Errorf("sessions.Stop(%q) cleanup error = %v", info.ID, err)
			}
		}
		if err := manager.WaitForFinalizations(ctx); err != nil {
			t.Errorf("sessions.WaitForFinalizations() cleanup error = %v", err)
		}
		if err := manager.WaitForPromptDrains(ctx); err != nil {
			t.Errorf("sessions.WaitForPromptDrains() after stop cleanup error = %v", err)
		}
	})
	return env
}

func waitForHostAPIPromptsToSettle(
	ctx context.Context,
	t testing.TB,
	manager *session.Manager,
	sessions []*session.Info,
) bool {
	t.Helper()

	if manager == nil || len(sessions) == 0 {
		return true
	}

	for {
		allSettled := true
		for _, info := range sessions {
			if info != nil && manager.IsPrompting(info.ID) {
				allSettled = false
				break
			}
		}
		if allSettled {
			return true
		}
		if ctx != nil && ctx.Err() != nil {
			t.Errorf("timed out waiting for host API prompt cleanup: %v", ctx.Err())
			return false
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func waitForHostAPISessionState(
	t testing.TB,
	manager *session.Manager,
	sessionID string,
	want session.State,
) *session.Info {
	t.Helper()

	ctx, cancel := context.WithTimeout(testutil.Context(t), 2*time.Second)
	defer cancel()
	for {
		info, err := manager.Status(ctx, sessionID)
		if err == nil && info.State == want {
			return info
		}
		select {
		case <-ctx.Done():
			t.Fatalf("timed out waiting for session %q state %q: last info=%#v error=%v", sessionID, want, info, err)
			return nil
		case <-time.After(5 * time.Millisecond):
		}
	}
}

func (e *hostAPITestEnv) grant(extName string, permissions []string, _ []string) {
	e.checker.Register(extName, SourceUser, &Manifest{
		Permissions: PermissionsConfig{Requires: append([]string(nil), permissions...)},
	})
}

func (e *hostAPITestEnv) grantWithResources(
	t testing.TB,
	extName string,
	permissions []string,
	_ []string,
	resourceFamilies []string,
	maxScope resources.ResourceScopeKind,
) {
	t.Helper()

	_, err := e.checker.RegisterForSession(extName, SourceUser, &Manifest{
		Permissions: PermissionsConfig{Requires: append([]string(nil), permissions...)},
		Resources: ResourcesConfig{
			Publish: ResourceGrantRequest{
				Families: append([]string(nil), resourceFamilies...),
				MaxScope: maxScope,
			},
		},
	}, resources.ResourceScopeKindUser)
	if err != nil {
		t.Fatalf("RegisterForSession(%q) error = %v", extName, err)
	}
}

func (e *hostAPITestEnv) currentTime() time.Time {
	e.nowMu.RLock()
	defer e.nowMu.RUnlock()
	return e.now
}

func hostAPITestToolSpec(name string, description string, source string) map[string]any {
	return map[string]any{
		"id":            "ext__host_api__" + name,
		"display_title": name,
		"description":   description,
		"backend": map[string]any{
			"kind":         "extension_host",
			"extension_id": "host-api",
			"handler":      name,
		},
		"input_schema": map[string]any{"type": "object"},
		"source": map[string]any{
			"kind":          source,
			"owner":         "host-api",
			"raw_tool_name": name,
		},
		"visibility":       "operator",
		"risk":             "read",
		"read_only":        true,
		"concurrency_safe": true,
	}
}

func (e *hostAPITestEnv) advanceTime(delta time.Duration) time.Time {
	e.nowMu.Lock()
	defer e.nowMu.Unlock()
	e.now = e.now.Add(delta)
	return e.now
}

func (e *hostAPITestEnv) call(t testing.TB, extName string, method string, params any) (any, error) {
	t.Helper()

	eRaw, err := marshalParams(params)
	if err != nil {
		return nil, err
	}
	return e.handler.Handle(testutil.Context(t), extName, method, eRaw)
}

func (e *hostAPITestEnv) callFromWorkspace(
	t testing.TB,
	extName string,
	method string,
	params any,
) (any, error) {
	t.Helper()

	ctx := withHostAPIResourceSession(testutil.Context(t), &hostAPIResourceSession{
		Actor: resources.MutationActor{
			Kind:     resources.MutationActorKindExtension,
			ID:       extName,
			Source:   extensionResourceSource(extName),
			MaxScope: resources.ResourceScope{Kind: resources.ResourceScopeKindWorkspace, ID: e.workspaceID},
		},
	})
	return e.callWithContext(ctx, t, extName, method, params)
}

func (e *hostAPITestEnv) callWithContext(
	ctx context.Context,
	t testing.TB,
	extName string,
	method string,
	params any,
) (any, error) {
	t.Helper()

	eRaw, err := marshalParams(params)
	if err != nil {
		return nil, err
	}
	return e.handler.Handle(ctx, extName, method, eRaw)
}

func (e *hostAPITestEnv) resourceContext(t testing.TB, extName string, sessionNonce string) context.Context {
	t.Helper()

	grant := e.checker.Grant(extName)
	return withHostAPIResourceSession(testutil.Context(t), &hostAPIResourceSession{
		Actor: resources.MutationActor{
			Kind:         resources.MutationActorKindExtension,
			ID:           extName,
			SessionNonce: sessionNonce,
			Source: resources.ResourceSource{
				Kind: resources.ResourceSourceKind("extension"),
				ID:   extName,
			},
			MaxScope:      resources.ResourceScope{Kind: resources.ResourceScopeKindUser},
			GrantedKinds:  append([]resources.ResourceKind(nil), grant.ResourceKinds...),
			GrantedScopes: append([]resources.ResourceScopeKind(nil), grant.ResourceScopes...),
		},
	})
}

func (e *hostAPITestEnv) activateResourceSession(t testing.TB, extName string, sessionNonce string) {
	t.Helper()

	if e.resources == nil {
		t.Fatal("resource kernel is not configured")
	}
	if err := e.resources.ActivateSourceSession(testutil.Context(t), resources.MutationActor{
		Kind: resources.MutationActorKindDaemon,
		ID:   "host-api-tests",
		Source: resources.ResourceSource{
			Kind: resources.ResourceSourceKind("daemon"),
			ID:   "host-api-tests",
		},
		MaxScope: resources.ResourceScope{Kind: resources.ResourceScopeKindUser},
	}, resources.ResourceSource{
		Kind: resources.ResourceSourceKind("extension"),
		ID:   extName,
	}, sessionNonce); err != nil {
		t.Fatalf("ActivateSourceSession(%q) error = %v", extName, err)
	}
}

func (e *hostAPITestEnv) callResource(
	t testing.TB,
	extName string,
	sessionNonce string,
	method string,
	params any,
) (any, error) {
	t.Helper()
	return e.callWithContext(e.resourceContext(t, extName, sessionNonce), t, extName, method, params)
}

func (e *hostAPITestEnv) submitPrompt(
	t testing.TB,
	extName string,
	sessionID string,
	message string,
) (hostAPISessionPromptResult, error) {
	return e.submitPromptWithRuntime(t, extName, sessionID, message, nil)
}

func (e *hostAPITestEnv) submitPromptWithRuntime(
	t testing.TB,
	extName string,
	sessionID string,
	message string,
	runtimeSelection *apicontract.PromptRuntimeSelectionPayload,
) (hostAPISessionPromptResult, error) {
	t.Helper()

	sequence := e.promptSequence.Add(1)
	params := map[string]any{
		"workspace_id":    e.workspaceID,
		"session_id":      sessionID,
		"message":         message,
		"message_id":      fmt.Sprintf("msg-host-%d", sequence),
		"idempotency_key": fmt.Sprintf("idem-host-%d", sequence),
	}
	if runtimeSelection != nil {
		params["runtime"] = runtimeSelection
	}
	result, err := e.call(t, extName, "sessions/prompt", params)
	if err != nil {
		return hostAPISessionPromptResult{}, err
	}
	var prompt hostAPISessionPromptResult
	decodeResult(t, result, &prompt)
	return prompt, nil
}

func (e *hostAPITestEnv) addForeignWorkspace(t testing.TB) workspacepkg.ResolvedWorkspace {
	t.Helper()

	foreign := e.workspace
	foreign.ID = "ws-foreign-registry"
	foreign.WorkspaceID = "ws-foreign"
	foreign.RootDir = t.TempDir()
	foreign.Name = "foreign"
	if err := e.registry.InsertWorkspace(testutil.Context(t), foreign.Workspace); err != nil {
		t.Fatalf("registry.InsertWorkspace(foreign) error = %v", err)
	}
	e.workspaces.upsert(&foreign)
	return foreign
}

func (e *hostAPITestEnv) createSession(t *testing.T) *session.Session {
	t.Helper()

	sess, err := e.sessions.Create(testutil.Context(t), new(session.CreateOpts{
		AgentName: "coder",
		Workspace: e.workspace.ID,
		Type:      session.SessionTypeSystem,
	}))
	if err != nil {
		t.Fatalf("sessions.Create() error = %v", err)
	}
	t.Cleanup(func() {
		if stopErr := e.sessions.Stop(testutil.Context(t), sess.ID); stopErr != nil &&
			!errors.Is(stopErr, session.ErrSessionNotFound) {
			t.Errorf("sessions.Stop(%q) cleanup error = %v", sess.ID, stopErr)
		}
	})
	return sess
}

func (e *hostAPITestEnv) seedLoopExecution(t *testing.T, id, workspaceID, profileID string) execution.Key {
	t.Helper()
	ctx, now := t.Context(), e.currentTime()
	runID := "loop-" + id
	if _, err := e.registry.DB().ExecContext(ctx, `INSERT INTO loop_runs
		(id, profile_id, workspace_id, loop_name, status, last_progress_at, inputs_json, created_at)
		VALUES (?, ?, ?, 'delivery', 'done', ?, '{}', ?)`, runID, profileID, workspaceID, now, now); err != nil {
		t.Fatal(err)
	}
	if _, err := e.registry.DB().ExecContext(ctx, `INSERT INTO loop_executions
		(id, profile_id, workspace_id, loop_run_id, kind, generation, node_id, item_index,
		status, attempt, origin_kind, origin_ref, queued_at, ended_at, metadata_json, result_json)
		VALUES (?, ?, ?, ?, 'worker', 1, 'work', 0, 'completed', 1, 'daemon', 'loop-coordinator', ?, ?, '{}', ?)`,
		id, profileID, workspaceID, runID, store.FormatTimestamp(now), store.FormatTimestamp(now),
		`{"message":"Olá世界"}`); err != nil {
		t.Fatal(err)
	}
	return execution.Key{
		ReadScope:   actorpkg.ReadScope{ProfileID: profileID},
		WorkspaceID: workspaceID,
		RunID:       runID,
		ExecutionID: id,
	}
}

type hostAPISessionSource struct {
	manager *session.Manager
}

func (s *hostAPISessionSource) List() []*session.Info {
	if s == nil || s.manager == nil {
		return nil
	}
	return s.manager.List()
}

type recordingHostAPISessionManager struct {
	infos               []*session.Info
	createCalls         []session.CreateOpts
	acceptedCreateCalls []session.CreateAcceptedOpts
}

func (m *recordingHostAPISessionManager) Create(
	_ context.Context,
	optsInput *session.CreateOpts,
) (*session.Session, error) {
	opts := *optsInput

	m.createCalls = append(m.createCalls, opts)
	return &session.Session{
		ID:          "sess-bridge",
		AgentName:   opts.AgentName,
		Provider:    "claude",
		WorkspaceID: opts.Workspace,
		Workspace:   opts.Workspace,
		Type:        opts.Type,
		State:       session.StateActive,
	}, nil
}

func (m *recordingHostAPISessionManager) CreateAccepted(
	_ context.Context,
	optsInput *session.CreateAcceptedOpts,
) (*session.Info, error) {
	opts := *optsInput

	m.acceptedCreateCalls = append(m.acceptedCreateCalls, opts)
	return &session.Info{
		ID:        "sess-accepted",
		AgentName: opts.Session.AgentName,
		Provider:  opts.Session.Provider,
		State:     session.StateStarting,
	}, nil
}

func (m *recordingHostAPISessionManager) ListAll(context.Context) ([]*session.Info, error) {
	if m.infos != nil {
		return m.infos, nil
	}
	return nil, errors.New("unexpected ListAll call")
}

func (m *recordingHostAPISessionManager) ListForWorkspace(
	ctx context.Context, _ string, _ store.ReadScope,
) ([]*session.Info, error) {
	return m.ListAll(ctx)
}

func (m *recordingHostAPISessionManager) Status(_ context.Context, id string) (*session.Info, error) {
	for _, info := range m.infos {
		if info.ID == id {
			return info, nil
		}
	}
	return nil, errors.New("unexpected Status call")
}

func (*recordingHostAPISessionManager) Events(
	context.Context,
	string,
	store.EventQuery,
) ([]store.SessionEvent, error) {
	return nil, errors.New("unexpected Events call")
}

func (*recordingHostAPISessionManager) Stop(context.Context, string) error {
	return errors.New("unexpected Stop call")
}

func (*recordingHostAPISessionManager) Prompt(
	context.Context,
	string,
	string,
) (<-chan acp.AgentEvent, error) {
	return nil, errors.New("unexpected Prompt call")
}

type hostAPIFakeWorkspaceResolver struct {
	mu       sync.Mutex
	resolved map[string]workspacepkg.ResolvedWorkspace
}

// hostAPIRegistrationFakeResolver adds the light registration read of the production resolver.
type hostAPIRegistrationFakeResolver struct {
	*hostAPIFakeWorkspaceResolver
	registrations atomic.Int32
}

func (r *hostAPIRegistrationFakeResolver) ResolveRegistration(
	ctx context.Context,
	ref string,
) (workspacepkg.Workspace, error) {
	r.registrations.Add(1)
	resolved, err := r.Resolve(ctx, ref)
	return resolved.Workspace, err
}

func newHostAPIFakeWorkspaceResolver(workspace *workspacepkg.ResolvedWorkspace) *hostAPIFakeWorkspaceResolver {
	resolver := &hostAPIFakeWorkspaceResolver{
		resolved: make(map[string]workspacepkg.ResolvedWorkspace),
	}
	resolver.upsert(workspace)
	return resolver
}

func (r *hostAPIFakeWorkspaceResolver) Resolve(
	ctx context.Context,
	idOrPath string,
) (workspacepkg.ResolvedWorkspace, error) {
	if err := ctx.Err(); err != nil {
		return workspacepkg.ResolvedWorkspace{}, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	if resolved, ok := r.resolved[strings.TrimSpace(idOrPath)]; ok {
		return cloneResolvedWorkspaceForHostAPITests(&resolved), nil
	}
	if resolved, ok := r.resolved[normalizeHostAPIPath(idOrPath)]; ok {
		return cloneResolvedWorkspaceForHostAPITests(&resolved), nil
	}
	return workspacepkg.ResolvedWorkspace{}, workspacepkg.ErrWorkspaceNotFound
}

func (r *hostAPIFakeWorkspaceResolver) ResolveOrRegister(
	ctx context.Context,
	path string,
) (workspacepkg.ResolvedWorkspace, error) {
	return r.Resolve(ctx, path)
}

func (r *hostAPIFakeWorkspaceResolver) ResolveForProfile(
	ctx context.Context,
	idOrPath string,
	profileName string,
) (workspacepkg.ResolvedWorkspace, error) {
	resolved, err := r.Resolve(ctx, idOrPath)
	if err != nil {
		return workspacepkg.ResolvedWorkspace{}, err
	}
	resolved.ProfileName = strings.TrimSpace(profileName)
	return resolved, nil
}

func (r *hostAPIFakeWorkspaceResolver) ResolveOrRegisterForProfile(
	ctx context.Context,
	path string,
	profileName string,
) (workspacepkg.ResolvedWorkspace, error) {
	return r.ResolveForProfile(ctx, path, profileName)
}

func (r *hostAPIFakeWorkspaceResolver) upsert(workspace *workspacepkg.ResolvedWorkspace) {
	if workspace == nil {
		return
	}
	cloned := cloneResolvedWorkspaceForHostAPITests(workspace)
	if strings.TrimSpace(cloned.WorkspaceID) == "" {
		cloned.WorkspaceID = strings.TrimSpace(cloned.ID)
	}
	r.resolved[cloned.ID] = cloned
	if workspaceID := strings.TrimSpace(cloned.WorkspaceID); workspaceID != "" {
		r.resolved[workspaceID] = cloned
	}
	if name := strings.TrimSpace(cloned.Name); name != "" {
		r.resolved[name] = cloned
	}
	if root := normalizeHostAPIPath(cloned.RootDir); root != "" {
		r.resolved[root] = cloned
	}
}

func cloneResolvedWorkspaceForHostAPITests(src *workspacepkg.ResolvedWorkspace) workspacepkg.ResolvedWorkspace {
	if src == nil {
		return workspacepkg.ResolvedWorkspace{}
	}

	dst := *src
	dst.AdditionalDirs = append([]string(nil), src.AdditionalDirs...)
	dst.Agents = append([]compozyconfig.AgentDef(nil), src.Agents...)
	dst.Skills = append([]workspacepkg.SkillPath(nil), src.Skills...)
	return dst
}

func normalizeHostAPIPath(path string) string {
	target := strings.TrimSpace(path)
	if target == "" {
		return ""
	}
	absPath, err := filepath.Abs(target)
	if err != nil {
		return filepath.Clean(target)
	}
	return filepath.Clean(absPath)
}

type hostAPIFakeDriver struct {
	mu         sync.Mutex
	now        time.Time
	processes  map[*session.AgentProcess]*hostAPIFakeProcess
	usage      *acp.TokenUsage
	promptLog  []acp.PromptRequest
	promptHook func(context.Context, acp.PromptRequest) (<-chan acp.AgentEvent, error)
	canLoad    bool
	prompts    []acp.PromptRequest
	startSeq   atomic.Int64
}

type hostAPIFakeProcess struct {
	done sync.Once
	ch   chan struct{}
}

func newHostAPIFakeDriver(now time.Time) *hostAPIFakeDriver {
	return &hostAPIFakeDriver{
		now:       now,
		processes: make(map[*session.AgentProcess]*hostAPIFakeProcess),
	}
}

func (d *hostAPIFakeDriver) Start(_ context.Context, opts acp.StartOpts) (*session.AgentProcess, error) {
	seq := d.startSeq.Add(1)
	acpSessionID := fmt.Sprintf("acp-%d", seq)
	if d.canLoad && opts.ResumeSessionID != "" {
		acpSessionID = opts.ResumeSessionID
	}
	procState := &hostAPIFakeProcess{ch: make(chan struct{})}
	proc := session.NewAgentProcess(session.AgentProcessOptions{
		PID:       int(seq),
		AgentName: opts.AgentName,
		Command:   opts.Command,
		Cwd:       opts.Cwd,
		ToolHost:  opts.ToolHost,
		SessionID: acpSessionID,
		Caps:      acp.Caps{SupportsLoadSession: d.canLoad},
		StartedAt: d.now.Add(time.Duration(seq) * time.Millisecond),
		Done:      procState.ch,
		Wait: func() error {
			<-procState.ch
			return nil
		},
	})

	d.mu.Lock()
	d.processes[proc] = procState
	d.mu.Unlock()
	return proc, nil
}

func (d *hostAPIFakeDriver) Prompt(
	ctx context.Context,
	_ *session.AgentProcess,
	req acp.PromptRequest,
) (<-chan acp.AgentEvent, error) {
	d.mu.Lock()
	d.promptLog = append(d.promptLog, req)
	d.mu.Unlock()

	d.mu.Lock()
	d.prompts = append(d.prompts, req)
	d.mu.Unlock()

	if d.promptHook != nil {
		return d.promptHook(ctx, req)
	}
	events := make(chan acp.AgentEvent, 3)
	go func() {
		defer close(events)
		events <- acp.AgentEvent{
			Type:      acp.EventTypeAgentMessage,
			TurnID:    req.TurnID,
			Timestamp: time.Now().UTC(),
			Text:      "ack: " + req.Message,
		}
		if d.usage != nil {
			events <- acp.AgentEvent{Type: acp.EventTypeUsage, TurnID: req.TurnID, Usage: d.usage}
		}
		events <- acp.AgentEvent{
			Type:             acp.EventTypeDone,
			TurnID:           req.TurnID,
			Timestamp:        time.Now().UTC(),
			PromptStopReason: acp.PromptStopReasonEndTurn,
		}
	}()
	return events, nil
}

// VerifyExit is the fake's OS-identity seam: the process is gone once its done channel closed.
func (d *hostAPIFakeDriver) VerifyExit(proc *session.AgentProcess) (bool, error) {
	if proc == nil {
		return true, nil
	}
	select {
	case <-proc.Done():
		return true, nil
	default:
		return false, nil
	}
}

func (d *hostAPIFakeDriver) Cancel(context.Context, *session.AgentProcess) error {
	return nil
}

func (d *hostAPIFakeDriver) Stop(_ context.Context, proc *session.AgentProcess) error {
	d.mu.Lock()
	state := d.processes[proc]
	d.mu.Unlock()
	if state == nil {
		return nil
	}
	state.done.Do(func() { close(state.ch) })
	return nil
}

func storeSessionDB(
	ctx context.Context,
	owner store.SessionDBOwner,
	path string,
) (session.EventRecorder, error) {
	return sessiondbOpen(ctx, owner, path)
}

func sessiondbOpen(
	ctx context.Context,
	owner store.SessionDBOwner,
	path string,
) (session.EventRecorder, error) {
	return sessiondb.OpenSessionDB(ctx, owner, path)
}

func mustStoredPromptEvent(t *testing.T, id string, sequence int64, event acp.AgentEvent) store.SessionEvent {
	t.Helper()

	payload, err := transcriptpkg.MarshalAgentEvent(event)
	if err != nil {
		t.Fatalf("MarshalAgentEvent() error = %v", err)
	}
	return store.SessionEvent{
		ID:        id,
		Sequence:  sequence,
		TurnID:    event.TurnID,
		Type:      event.Type,
		AgentName: "coder",
		Content:   payload,
		Timestamp: event.Timestamp,
	}
}

type promptSessionManagerStub struct {
	sendPromptFn          func(context.Context, string, session.SendPromptOpts) (session.SendPromptResult, error)
	listPendingInputsFn   func(context.Context, string) ([]session.PendingInput, error)
	replacePendingInputFn func(context.Context, string, string, session.ReplacePendingInputOpts) (session.PendingInput, error)
	cancelQueuedPromptFn  func(context.Context, string, string) (session.SendPromptResult, error)
	promotePendingInputFn func(context.Context, string, string, session.PromotePendingInputOpts) (session.SendPromptResult, error)
	eventsFn              func(context.Context, string, store.EventQuery) ([]store.SessionEvent, error)
	statusFn              func(context.Context, string) (*session.Info, error)
	listAllFn             func(context.Context) ([]*session.Info, error)
}

func (s promptSessionManagerStub) Create(context.Context, *session.CreateOpts) (*session.Session, error) {
	return nil, errors.New("unexpected create call")
}

func (s promptSessionManagerStub) ListAll(ctx context.Context) ([]*session.Info, error) {
	if s.listAllFn != nil {
		return s.listAllFn(ctx)
	}
	return nil, errors.New("unexpected list call")
}

func (s promptSessionManagerStub) ListForWorkspace(
	ctx context.Context, _ string, _ store.ReadScope,
) ([]*session.Info, error) {
	return s.ListAll(ctx)
}

func (s promptSessionManagerStub) Status(ctx context.Context, id string) (*session.Info, error) {
	if s.statusFn != nil {
		return s.statusFn(ctx, id)
	}
	return nil, errors.New("unexpected status call")
}

func (s promptSessionManagerStub) Events(
	ctx context.Context,
	id string,
	query store.EventQuery,
) ([]store.SessionEvent, error) {
	if s.eventsFn == nil {
		return nil, errors.New("unexpected events call")
	}
	return s.eventsFn(ctx, id, query)
}

func (s promptSessionManagerStub) Stop(context.Context, string) error {
	return errors.New("unexpected stop call")
}

func (promptSessionManagerStub) Prompt(context.Context, string, string) (<-chan acp.AgentEvent, error) {
	return nil, errors.New("unexpected prompt call")
}

func (s promptSessionManagerStub) SendPrompt(
	ctx context.Context,
	id string,
	opts session.SendPromptOpts,
) (session.SendPromptResult, error) {
	if s.sendPromptFn == nil {
		return session.SendPromptResult{}, errors.New("unexpected send prompt call")
	}
	return s.sendPromptFn(ctx, id, opts)
}

func (s promptSessionManagerStub) ListPendingInputs(ctx context.Context, id string) ([]session.PendingInput, error) {
	if s.listPendingInputsFn == nil {
		return nil, errors.New("unexpected list pending inputs call")
	}
	return s.listPendingInputsFn(ctx, id)
}

func (s promptSessionManagerStub) ClearPendingInputs(
	context.Context,
	string,
	session.PromptCaller,
	...string,
) (session.ClearPendingInputsResult, error) {
	return session.ClearPendingInputsResult{}, errors.New("unexpected clear pending inputs call")
}

func (s promptSessionManagerStub) ReplacePendingInput(
	ctx context.Context,
	id string,
	entryID string,
	opts session.ReplacePendingInputOpts,
) (session.PendingInput, error) {
	if s.replacePendingInputFn == nil {
		return session.PendingInput{}, errors.New("unexpected replace pending input call")
	}
	return s.replacePendingInputFn(ctx, id, entryID, opts)
}

func (s promptSessionManagerStub) CancelQueuedPrompt(
	ctx context.Context,
	id string,
	entryID string,
) (session.SendPromptResult, error) {
	if s.cancelQueuedPromptFn == nil {
		return session.SendPromptResult{}, errors.New("unexpected cancel queued prompt call")
	}
	return s.cancelQueuedPromptFn(ctx, id, entryID)
}

func (s promptSessionManagerStub) PromotePendingInputToSteer(
	ctx context.Context,
	id string,
	entryID string,
	opts session.PromotePendingInputOpts,
) (session.SendPromptResult, error) {
	if s.promotePendingInputFn == nil {
		return session.SendPromptResult{}, errors.New("unexpected promote pending input call")
	}
	return s.promotePendingInputFn(ctx, id, entryID, opts)
}

func sequentialSessionIDGenerator(prefix string) session.IDGenerator {
	var counter atomic.Int64
	return func() (string, error) {
		return fmt.Sprintf("%s-%d", prefix, counter.Add(1)), nil
	}
}

func marshalParams(params any) (json.RawMessage, error) {
	if params == nil {
		return nil, nil
	}
	encoded, err := json.Marshal(params)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(encoded), nil
}

func mustMarshalRawMessage(t testing.TB, params any) json.RawMessage {
	t.Helper()

	raw, err := marshalParams(params)
	if err != nil {
		t.Fatalf("marshalParams() error = %v", err)
	}
	return raw
}

func mustMarshalJSON(t testing.TB, value any) []byte {
	t.Helper()

	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("json.Marshal() error = %v", err)
	}
	return encoded
}

func decodeResult(t testing.TB, result any, target any) {
	t.Helper()

	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("json.Marshal(result) error = %v", err)
	}
	if err := json.Unmarshal(encoded, target); err != nil {
		t.Fatalf("json.Unmarshal(result) error = %v", err)
	}
}

func assertCapabilityDenied(t testing.TB, err error, wantMethod string) {
	t.Helper()

	assertRPCErrorCode(t, err, CapabilityDeniedCode)
	data := decodeRPCData(t, err)
	if got := data["method"]; got != wantMethod {
		t.Fatalf("rpc data method = %v, want %q", got, wantMethod)
	}
	required, ok := data["required"].([]any)
	if !ok || len(required) == 0 {
		t.Fatalf("rpc data required = %#v, want non-empty slice", data["required"])
	}
}

func assertRPCErrorCode(t testing.TB, err error, want int) {
	t.Helper()

	rpcErr, rpcErrMatched := errors.AsType[*subprocess.RPCError](err)
	if !rpcErrMatched {
		t.Fatalf("error type = %T, want *subprocess.RPCError", err)
	}
	if rpcErr.Code != want {
		t.Fatalf("rpc error code = %d, want %d", rpcErr.Code, want)
	}
}

func assertErrorContains(t testing.TB, err error, fragment string) {
	t.Helper()

	if err == nil {
		t.Fatalf("error = nil, want containing %q", fragment)
	}
	if strings.Contains(err.Error(), fragment) {
		return
	}

	data := decodeRPCData(t, err)
	if raw, ok := data["error"].(string); ok && strings.Contains(raw, fragment) {
		return
	}
	t.Fatalf("error = %q with data %#v, want containing %q", err.Error(), data, fragment)
}

func decodeRPCData(t testing.TB, err error) map[string]any {
	t.Helper()

	rpcErr, rpcErrMatched := errors.AsType[*subprocess.RPCError](err)
	if !rpcErrMatched {
		t.Fatalf("error type = %T, want *subprocess.RPCError", err)
	}

	var data map[string]any
	if len(rpcErr.Data) == 0 {
		return data
	}
	if unmarshalErr := json.Unmarshal(rpcErr.Data, &data); unmarshalErr != nil {
		t.Fatalf("json.Unmarshal(rpcErr.Data) error = %v", unmarshalErr)
	}
	return data
}

func (r *hostAPIFakeWorkspaceResolver) Get(ctx context.Context, ref string) (workspacepkg.Workspace, error) {
	resolved, err := r.Resolve(ctx, ref)
	if err != nil {
		return workspacepkg.Workspace{}, err
	}
	return workspacepkg.Workspace{ID: resolved.ID, Name: resolved.Name, RootDir: resolved.RootDir}, nil
}

func TestHostAPIHiddenTriage(t *testing.T) {
	t.Run("Should hide triage from extension lists and reject by-id reads and writes", func(t *testing.T) {
		t.Parallel()
		env := newHostAPITestEnv(t)
		env.grant(
			"ext-triage",
			[]string{"sessions/list", "sessions/status", "sessions/stop", "sessions/prompt"},
			[]string{"session.read", "session.write"},
		)
		env.handler.sessions = &recordingHostAPISessionManager{infos: []*session.Info{
			{
				ID:          "hidden",
				WorkspaceID: env.workspaceID,
				ProfileID:   store.DefaultProfileID,
				Type:        session.SessionTypeTriage,
				State:       session.StateActive,
			},
			// Invariant: extension list populations hide a side and its descendants, with a matching visible control.
			{ID: "side", WorkspaceID: env.workspaceID, ProfileID: store.DefaultProfileID,
				Type: session.SessionTypeUser, State: session.StateActive,
				Lineage: &store.SessionLineage{Kind: store.LineageKindSide, ParentSessionID: "visible"}},
			{ID: "side-child", WorkspaceID: env.workspaceID, ProfileID: store.DefaultProfileID,
				Type: session.SessionTypeSpawned, State: session.StateActive,
				Lineage: &store.SessionLineage{Kind: store.LineageKindSpawn, ParentSessionID: "side"}},
			{ID: "visible-child", WorkspaceID: env.workspaceID, ProfileID: store.DefaultProfileID,
				Type: session.SessionTypeSpawned, State: session.StateActive,
				Lineage: &store.SessionLineage{Kind: store.LineageKindSpawn, ParentSessionID: "visible"}},
			// A fork is a new top-level session. A title session is internal work of the daemon.
			{ID: "side-fork", WorkspaceID: env.workspaceID, ProfileID: store.DefaultProfileID,
				Type: session.SessionTypeUser, State: session.StateActive,
				Lineage: &store.SessionLineage{Kind: store.LineageKindFork, ParentSessionID: "side"}},
			{ID: "title", WorkspaceID: env.workspaceID, ProfileID: store.DefaultProfileID,
				Type: session.SessionTypeSpawned, State: session.StateActive,
				Lineage: &store.SessionLineage{
					Kind: store.LineageKindSpawn, ParentSessionID: "visible", SpawnRole: session.SpawnRoleAutoTitle,
				}},
			{
				ID:          "visible",
				WorkspaceID: env.workspaceID,
				ProfileID:   store.DefaultProfileID,
				Type:        session.SessionTypeUser,
				State:       session.StateActive,
			},
		}}
		result, err := env.call(t, "ext-triage", "sessions/list", map[string]string{"workspace": env.workspaceID})
		if err != nil {
			t.Fatal(err)
		}
		var visible []hostAPISessionSummary
		decodeResult(t, result, &visible)
		if len(visible) != 3 ||
			!slices.ContainsFunc(visible, func(info hostAPISessionSummary) bool { return info.ID == "visible" }) ||
			!slices.ContainsFunc(visible, func(info hostAPISessionSummary) bool { return info.ID == "side-fork" }) ||
			!slices.ContainsFunc(visible, func(info hostAPISessionSummary) bool { return info.ID == "visible-child" }) {
			t.Fatalf("public list=%+v", visible)
		}
		for _, method := range []string{"sessions/status", "sessions/stop", "sessions/prompt"} {
			params := map[string]string{"workspace_id": env.workspaceID, "session_id": "hidden"}
			if method == "sessions/prompt" {
				params["message"] = "Run work"
				params["message_id"] = "msg-hidden"
				params["idempotency_key"] = "hidden-key"
			}
			_, err := env.call(t, "ext-triage", method, params)
			assertRPCErrorCode(t, err, HostAPINotFoundCode)
		}
	})
}

// The host API fixture declares no external MCP sources.
type hostAPITestMCPAuthority struct{ sessions *session.Manager }

var _ session.MCPAuthorityResolver = hostAPITestMCPAuthority{}

func (r hostAPITestMCPAuthority) EffectiveMCPAuthority(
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
