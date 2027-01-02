package daemon

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/acp"
	actorpkg "github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/admission"
	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/agentmemory"
	"github.com/compozy/compozy/internal/api/contract"
	core "github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/api/httpapi"
	apitest "github.com/compozy/compozy/internal/api/testutil"
	"github.com/compozy/compozy/internal/api/udsapi"
	"github.com/compozy/compozy/internal/apptoken"
	attachmentspkg "github.com/compozy/compozy/internal/attachments"
	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/browser/driver/headless"
	"github.com/compozy/compozy/internal/cmdpalette"
	commandpkg "github.com/compozy/compozy/internal/command"
	"github.com/compozy/compozy/internal/computers"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/config/lifecycle"
	"github.com/compozy/compozy/internal/credential"
	"github.com/compozy/compozy/internal/diagnosticcontract"
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/events"
	extensionpkg "github.com/compozy/compozy/internal/extension"
	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/heartbeat"
	hookspkg "github.com/compozy/compozy/internal/hooks"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/dsl"
	"github.com/compozy/compozy/internal/mobilepush"
	"github.com/compozy/compozy/internal/modelcatalog"
	monitorpkg "github.com/compozy/compozy/internal/monitor"
	"github.com/compozy/compozy/internal/nativeapps"
	"github.com/compozy/compozy/internal/observe"
	profilepkg "github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/projectfiles"
	"github.com/compozy/compozy/internal/projectfiles/changes"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/resources"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/sessioncleanup"
	"github.com/compozy/compozy/internal/sessionprocess"
	settingspkg "github.com/compozy/compozy/internal/settings"
	"github.com/compozy/compozy/internal/skills"
	speedpkg "github.com/compozy/compozy/internal/speed"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/store/sessiondb"
	"github.com/compozy/compozy/internal/store/workspacedb"
	terminalpkg "github.com/compozy/compozy/internal/terminal"
	terminaljournal "github.com/compozy/compozy/internal/terminal/journal"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/toolruntime"
	toolspkg "github.com/compozy/compozy/internal/tools"
	builtintools "github.com/compozy/compozy/internal/tools/builtin"
	"github.com/compozy/compozy/internal/transcript"
	"github.com/compozy/compozy/internal/vault"
	"github.com/compozy/compozy/internal/windowmanager"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/workspaceaccess"
	"github.com/compozy/compozy/internal/worktree"
	skillbundled "github.com/compozy/compozy/skills"
	"github.com/gin-gonic/gin"
	"github.com/go-jose/go-jose/v4"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

func TestNativeTerminalProviderShouldUseBootStateDependency(t *testing.T) {
	t.Run("Should call terminal tools through the daemon dependency builder", func(t *testing.T) {
		t.Parallel()
		manager, err := terminalpkg.NewManager(terminalpkg.WithJournal(nativeTerminalJournalStub{}))
		if err != nil {
			t.Fatalf("terminal.NewManager() error = %v", err)
		}
		if err := manager.Start(t.Context()); err != nil {
			t.Fatalf("terminal manager Start() error = %v", err)
		}
		t.Cleanup(func() {
			ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), 3*time.Second)
			defer cancel()
			if err := manager.Shutdown(ctx); err != nil {
				t.Errorf("terminal manager Shutdown() error = %v", err)
			}
		})

		daemon := &Daemon{}
		state := &bootState{
			logger:    discardLogger(),
			terminals: manager,
			sessions: &apitest.StubSessionManager{
				StatusFn: func(_ context.Context, id string) (*session.Info, error) {
					return &session.Info{
						ID: id, WorkspaceID: "workspace-a", ProfileID: "profile-a", AgentName: "agent-a",
						State: session.StateActive, RuntimeGeneration: 1,
					}, nil
				},
				ActivePromptRunFn: func(_ context.Context, id string) (session.PromptRunIdentity, error) {
					return session.PromptRunIdentity{
						WorkspaceID: "workspace-a", ProfileID: "profile-a", SessionID: id,
						RunID: "run-a", Generation: 1,
					}, nil
				},
			},
		}
		deps := daemon.nativeToolsDeps(state, func() toolspkg.Registry { return nil })
		registry := newDaemonNativeRegistry(t, &deps, nativeApproveAllPolicyInputs())
		result, err := registry.Call(t.Context(), toolspkg.Scope{
			WorkspaceID: "workspace-a", ProfileID: "profile-a", SessionID: "session-a",
			RunID: "run-a", Generation: 1, AgentName: "agent-a",
		}, toolspkg.CallRequest{ToolID: toolspkg.ToolIDTerminalList, Input: json.RawMessage(`{}`)})
		if err != nil {
			t.Fatalf("terminal list through daemon provider error = %v", err)
		}
		requireNativeStructuredContains(t, result, []byte(`"terminals":[]`))
	})

	t.Run("Should mark terminal tools unavailable when terminal boot did not produce a manager", func(t *testing.T) {
		t.Parallel()
		daemon := &Daemon{}
		state := &bootState{logger: discardLogger()}
		deps := daemon.nativeToolsDeps(state, func() toolspkg.Registry { return nil })
		if manager := deps.Terminals(); manager != nil {
			t.Fatalf("terminal dependency = %#v, want nil", manager)
		}
		registry := newDaemonNativeRegistry(t, &deps, nativeApproveAllPolicyInputs())
		_, err := registry.Call(t.Context(), toolspkg.Scope{
			WorkspaceID: "workspace-a", ProfileID: "profile-a", AgentName: "agent-a",
		}, toolspkg.CallRequest{ToolID: toolspkg.ToolIDTerminalList, Input: json.RawMessage(`{}`)})
		requireToolReason(t, err, toolspkg.ErrToolUnavailable, toolspkg.ReasonDependencyMissing)
	})
}

func TestNativeTerminalListShouldCountExcludedRowsAndBoundTitles(t *testing.T) {
	t.Parallel()
	owner := &terminalpkg.Owner{SessionID: "mine", HomeSessionID: "mine", OpenedBy: terminalpkg.ActorKindAgent}
	items := []terminalpkg.Info{
		{ID: "other", State: "running", Owner: &terminalpkg.Owner{SessionID: "other", HomeSessionID: "mine"}},
		{ID: "human", State: "running"},
		{ID: "exited", State: "exited", Owner: owner},
		{ID: "first", State: "running", Owner: owner, Title: strings.Repeat("界", 80) + "extra"},
		{ID: "second", State: "running", Owner: owner},
	}
	limit := 1
	input := terminalListInput{Scope: "session", State: "running", Limit: &limit}
	rows, omitted := input.selectTerminals(
		items,
		terminalpkg.Actor{Kind: terminalpkg.ActorKindAgent, SessionID: "mine"},
	)
	if len(rows) != 1 || rows[0].ID != "first" || omitted != (terminalListOmissions{Scope: 2, State: 1, Limit: 1}) {
		t.Fatalf("rows = %+v, omissions = %+v", rows, omitted)
	}
	adapter := &daemonNativeTools{deps: &daemonNativeToolsDeps{}}
	payload, err := adapter.terminalToolInfos(t.Context(), rows)
	if err != nil {
		t.Fatal(err)
	}
	compact, err := terminalListResult(toolspkg.ResultViewCompact, payload, omitted)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(compact.Structured, []byte(strings.Repeat("界", 80))) ||
		bytes.Contains(compact.Structured, []byte("extra")) {
		t.Fatalf("compact title = %s", compact.Structured)
	}
	all, counts := (terminalListInput{Scope: "project", State: "all"}).selectTerminals(
		items,
		terminalpkg.Actor{Kind: terminalpkg.ActorKindAgent, SessionID: "mine"},
	)
	if !reflect.DeepEqual(all, items) || counts != (terminalListOmissions{}) {
		t.Fatalf("full list = %+v, omissions = %+v", all, counts)
	}
}

func nativeTerminalListViewFixtures(t *testing.T) []nativeResultViewFixture {
	t.Helper()
	adapter := &daemonNativeTools{deps: &daemonNativeToolsDeps{}}
	code := 0
	items, err := adapter.terminalToolInfos(t.Context(), []terminalpkg.Info{{
		ID: "term-aaaaaaaaaaaa", State: "exited", Title: strings.Repeat("界", 81), Mode: terminalpkg.ModePTY,
		Owner: &terminalpkg.Owner{SessionID: "mine", HomeSessionID: "mine", OpenedBy: terminalpkg.ActorKindAgent},
		Exit: &terminalpkg.Exit{
			Code: &code, Cause: "exit", At: time.Now().UTC(), BackgroundCleanupFailed: true,
		},
		CreatedAt: time.Now().UTC(),
	}})
	if err != nil {
		t.Fatal(err)
	}
	return []nativeResultViewFixture{
		{
			ToolID: toolspkg.ToolIDTerminalList,
			Name:   "exited",
			Result: func(view toolspkg.ResultView) (toolspkg.ToolResult, error) {
				return terminalListResult(view, items, terminalListOmissions{})
			},
			MustKeep: []string{
				"terminals.0.title_preview",
				"terminals.0.owner.session_id",
				"terminals.0.exit.code",
				"omitted.limit",
			},
		},
	}
}

func TestNativeTerminalBodiesShouldEnforceScopeAndUntrustedResults(
	t *testing.T,
) { // UT-068, UT-089, UT-090, IT-008, IT-034, IT-036
	t.Parallel()
	handle := &terminalNativeHandleStub{
		info: terminalpkg.Info{
			ID:        "term-aaaaaaaaaaaa",
			WS:        "workspace-a",
			ProfileID: "profile-a",
			State:     "running",
			Owner: &terminalpkg.Owner{
				SessionID:     "session-a",
				HomeSessionID: "session-a",
				OpenedBy:      terminalpkg.ActorKindAgent,
			},
		},
		read: &terminalpkg.ReadResult{Content: "terminal bytes", Seq: 12, Untrusted: true},
	}
	manager := &terminalNativeManagerStub{handle: handle}
	adapter := &daemonNativeTools{deps: &daemonNativeToolsDeps{
		Terminals: func() terminalpkg.Manager { return manager },
		Workspaces: apitest.StubWorkspaceService{GetFn: func(
			_ context.Context,
			id string,
		) (workspacepkg.Workspace, error) {
			return workspacepkg.Workspace{ID: id}, nil
		}},
		Sessions: &apitest.StubSessionManager{
			StatusFn: func(_ context.Context, id string) (*session.Info, error) {
				return &session.Info{ID: id, AgentName: "agent-a", RuntimeGeneration: 4}, nil
			},
			ActivePromptRunFn: func(_ context.Context, id string) (session.PromptRunIdentity, error) {
				return session.PromptRunIdentity{
					WorkspaceID: "workspace-a", ProfileID: "profile-a", SessionID: id,
					RunID: "run-a", Generation: 4,
				}, nil
			},
		},
	}}
	scope := toolspkg.Scope{
		WorkspaceID: "workspace-a", ProfileID: "profile-a", SessionID: "session-a", AgentName: "agent-a",
		RunID: "run-a", Generation: 4,
	}
	for _, operation := range []struct {
		name string
		call func(context.Context, toolspkg.Scope, toolspkg.CallRequest) (toolspkg.ToolResult, error)
		id   toolspkg.ToolID
	}{
		{"Should reject a blank exec worktree before approval", adapter.terminalExec, toolspkg.ToolIDTerminalExec},
		{"Should reject a blank open worktree before root resolution", adapter.terminalOpen, toolspkg.ToolIDTerminalOpen},
	} {
		t.Run(operation.name, func(t *testing.T) {
			_, err := operation.call(t.Context(), scope, toolspkg.CallRequest{
				ToolID: operation.id, SessionID: scope.SessionID, RunID: scope.RunID,
				Generation: scope.Generation, AgentName: scope.AgentName,
				Input: json.RawMessage(`{"worktree":"  "}`),
			})
			requireToolCode(t, err, toolspkg.ErrorCodeInvalidInput)
			if !strings.Contains(err.Error(), "worktree") {
				t.Fatalf("blank selector error = %v", err)
			}
		})
	}

	t.Run("Should authorize a terminal ID in its workspace before reading output", func(t *testing.T) {
		t.Parallel()
		h := &terminalNativeHandleStub{
			info: terminalpkg.Info{ID: "term-aaaaaaaaaaaa", WS: "workspace-b", ProfileID: "other-profile"},
			read: &terminalpkg.ReadResult{Content: "remote bytes", Untrusted: true},
		}
		m := &terminalNativeManagerStub{handle: h}
		policy := &recordingNativeWorkspaceAccessPolicy{}
		local := &daemonNativeTools{deps: &daemonNativeToolsDeps{
			Terminals: func() terminalpkg.Manager { return m }, WorkspaceAccess: policy,
			Sessions: &apitest.StubSessionManager{
				StatusFn: func(_ context.Context, id string) (*session.Info, error) {
					return &session.Info{
						ID:                id,
						State:             session.StateActive,
						ProfileID:         scope.ProfileID,
						WorkspaceID:       scope.WorkspaceID,
						AgentName:         scope.AgentName,
						RuntimeGeneration: scope.Generation,
					}, nil
				},
				ActivePromptRunFn: func(_ context.Context, id string) (session.PromptRunIdentity, error) {
					return session.PromptRunIdentity{
						SessionID:   id,
						WorkspaceID: scope.WorkspaceID,
						ProfileID:   scope.ProfileID,
						RunID:       scope.RunID,
						Generation:  scope.Generation,
					}, nil
				},
			},
		}}
		req := toolspkg.CallRequest{
			ToolID:     toolspkg.ToolIDTerminalRead,
			SessionID:  scope.SessionID,
			RunID:      scope.RunID,
			Generation: scope.Generation,
			Input:      json.RawMessage(`{"terminal_id":"term-aaaaaaaaaaaa","view":"tail"}`),
		}
		_, err := local.terminalRead(t.Context(), scope, req)
		requireToolReason(t, err, toolspkg.ErrToolDenied, toolspkg.ReasonWorkspaceAccessDenied)
		if h.screenCalls != 0 || policy.last.Target.WorkspaceID != "workspace-b" ||
			policy.last.Target.ProfileID != h.info.ProfileID ||
			policy.last.Actor.WorkspaceID != scope.WorkspaceID {
			t.Fatalf("read before authorization or wrong target: %+v", policy.last)
		}
		h.info.WS = scope.WorkspaceID
		_, err = local.terminalRead(t.Context(), scope, req)
		requireToolReason(t, err, toolspkg.ErrToolDenied, toolspkg.ReasonWorkspaceAccessDenied)
		if h.screenCalls != 0 || policy.last.Target.WorkspaceID != scope.WorkspaceID ||
			policy.last.Target.ProfileID != h.info.ProfileID {
			t.Fatalf("same workspace, foreign profile = %+v", policy.last)
		}
		policy.decision.Allowed = true
		result, err := local.terminalRead(t.Context(), scope, req)
		if err != nil {
			t.Fatal(err)
		}
		requireNativeStructuredContains(t, result, []byte("remote bytes"))
	})
	t.Run("Should keep the live source run when the destination changes", func(t *testing.T) {
		t.Parallel()
		dest := &terminalNativeManagerStub{}
		local := &daemonNativeTools{
			deps: &daemonNativeToolsDeps{
				Terminals: func() terminalpkg.Manager { return dest },
				Sessions:  adapter.deps.Sessions,
			},
		}
		result, err := local.terminalExec(t.Context(), scope, toolspkg.CallRequest{
			ToolID:          toolspkg.ToolIDTerminalExec,
			SessionID:       scope.SessionID,
			RunID:           scope.RunID,
			Generation:      scope.Generation,
			ApprovalGranted: true,
			Input:           json.RawMessage(`{"workspace":"workspace-b","command":"pwd"}`),
		})
		if err != nil {
			t.Fatal(err)
		}
		requireNativeStructuredContains(t, result, []byte(`"workspace_id":"workspace-b"`))
		received := dest.execRequest
		if received.WS != "workspace-b" || received.Actor.RunScope(received.WS).WorkspaceID != scope.WorkspaceID ||
			received.Actor.SessionID != scope.SessionID {
			t.Fatalf("incorrect run or destination: %+v", received)
		}
	})
	t.Run("Should use a verified sender without a local run and reject remote credentials", func(t *testing.T) {
		t.Parallel()
		dest := &terminalNativeManagerStub{
			handle: &terminalNativeHandleStub{
				info: terminalpkg.Info{ID: "term-aaaaaaaaaaaa", WS: "workspace-b", ProfileID: "profile-a"},
			},
		}
		remote := &daemonNativeTools{
			deps: &daemonNativeToolsDeps{Terminals: func() terminalpkg.Manager { return dest }},
		}
		caller := &toolspkg.RemoteCaller{
			Kind:        "computer",
			ComputerID:  "cmp-a",
			DeviceID:    "device-a",
			DisplayName: "Studio",
			AgentName:   "builder",
			SessionID:   "source",
			Title:       "Build",
		}
		target := toolspkg.Scope{
			Operator:     true,
			ProfileID:    "profile-a",
			WorkspaceID:  "workspace-b",
			RemoteCaller: caller,
		}
		req := toolspkg.CallRequest{
			ToolID:          toolspkg.ToolIDTerminalExec,
			ApprovalGranted: true,
			Input:           json.RawMessage(`{"command":"pwd"}`),
		}
		_, err := remote.terminalExec(t.Context(), target, req)
		requireToolCode(t, err, toolspkg.ErrorCodeInvalidInput)
		req.Input = json.RawMessage(
			`{"workspace":"workspace-b","command":"pwd","credentials":[{"ref":"op://Agents/Demo/key","env":"KEY"}]}`,
		)
		_, err = remote.terminalExec(t.Context(), target, req)
		requireToolCode(t, err, "credential_remote_unsupported")
		req.Input = json.RawMessage(`{"workspace":"workspace-b","command":"rm","args":["-rf","/"]}`)
		_, err = remote.terminalExec(t.Context(), target, req)
		requireToolCode(t, err, toolspkg.ErrorCodeDenied)
		req.Input = json.RawMessage(`{"workspace":"workspace-b","command":"pwd"}`)
		req.ApprovalLabel = terminalpkg.ApprovalOnSource
		_, err = remote.terminalExec(t.Context(), target, req)
		requireToolCode(t, err, toolspkg.ErrorCodeApprovalRequired)
		caller.VerifiedAt = time.Unix(1, 0)
		if _, err = remote.terminalExec(t.Context(), target, req); err != nil {
			t.Fatal(err)
		}
		a := dest.execRequest.Actor
		if dest.execCalls != 1 || dest.execRequest.Approval != terminalpkg.ApprovalOnSource ||
			a.Kind != terminalpkg.ActorKindRemoteAgent ||
			a.ID != caller.AgentName ||
			a.SenderKey != caller.SenderKey() ||
			a.SessionID != "" ||
			a.Remote.ComputerID != caller.ComputerID ||
			a.Remote.Title != caller.Title {
			t.Fatalf("incorrect remote identity: %+v", a)
		}
		dest.handle = &terminalNativeHandleStub{
			info: terminalpkg.Info{
				ID:        "term-aaaaaaaaaaaa",
				WS:        "workspace-b",
				ProfileID: "profile-a",
				State:     "running",
				Owner:     &terminalpkg.Owner{OpenedBy: a.Kind, Remote: a.Remote},
			},
		}
		for _, view := range []toolspkg.ResultView{toolspkg.ResultViewCompact, toolspkg.ResultViewFull} {
			result, err := remote.terminalList(
				t.Context(),
				target,
				toolspkg.CallRequest{
					ToolID: toolspkg.ToolIDTerminalList,
					View:   view,
					Input:  json.RawMessage(`{"workspace":"workspace-b","scope":"project"}`),
				},
			)
			if err != nil {
				t.Fatal(err)
			}
			requireNativeStructuredContains(t, result, []byte(`"computer_name":"Studio"`))
			if bytes.Contains(result.Structured, []byte(caller.DeviceID)) ||
				bytes.Contains(result.Structured, []byte(a.SenderKey)) {
				t.Fatal("terminal list disclosed internal identity")
			}
		}
		caller.Kind, caller.ComputerID, caller.DisplayName = "device", "", "Phone"
		if _, err := remote.terminalOpen(
			t.Context(),
			target,
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDTerminalOpen,
				Input:  json.RawMessage(`{"workspace":"workspace-b"}`),
			},
		); err != nil {
			t.Fatal(err)
		}
		if got := dest.openRequest.Actor.Remote; got == nil ||
			*got != (terminalpkg.RemoteOwner{ComputerName: "Phone"}) {
			t.Fatalf("device identity = %+v", got)
		}
	})
	t.Run("Should deny terminal lists without an active session even for project scope", func(t *testing.T) {
		operator := toolspkg.Scope{WorkspaceID: scope.WorkspaceID, ProfileID: scope.ProfileID, Operator: true}
		for _, input := range []string{`{}`, `{"scope":"session"}`, `{"scope":"project","state":"all"}`} {
			_, err := adapter.terminalList(t.Context(), operator, toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDTerminalList, Input: json.RawMessage(input),
			})
			requireToolCode(t, err, toolspkg.ErrorCodeDenied)
			requireToolReason(t, err, terminalpkg.ErrRunIdentityIncomplete, toolspkg.ReasonSessionDenied)
		}
	})

	t.Run("Should keep non-domain native identity failures generic", func(t *testing.T) {
		t.Parallel()

		testCases := []struct {
			name       string
			prepare    func(*daemonNativeToolsDeps, *toolspkg.Scope)
			wantCode   toolspkg.ErrorCode
			wantReason toolspkg.ReasonCode
		}{
			{
				name: "Should reject a missing profile as invalid scope",
				prepare: func(_ *daemonNativeToolsDeps, candidate *toolspkg.Scope) {
					candidate.ProfileID = ""
				},
				wantCode: toolspkg.ErrorCodeInvalidInput, wantReason: toolspkg.ReasonSchemaInvalid,
			},
			{
				name: "Should report an absent session service as unavailable",
				prepare: func(deps *daemonNativeToolsDeps, _ *toolspkg.Scope) {
					deps.Sessions = nil
				},
				wantCode: toolspkg.ErrorCodeUnavailable, wantReason: toolspkg.ReasonBackendUnhealthy,
			},
			{
				name: "Should deny an unknown session identity",
				prepare: func(deps *daemonNativeToolsDeps, _ *toolspkg.Scope) {
					deps.Sessions = &apitest.StubSessionManager{StatusFn: func(
						context.Context,
						string,
					) (*session.Info, error) {
						return nil, nil
					}}
				},
				wantCode: toolspkg.ErrorCodeDenied, wantReason: toolspkg.ReasonSessionDenied,
			},
		}
		for _, testCase := range testCases {
			t.Run(testCase.name, func(t *testing.T) {
				t.Parallel()
				candidateScope := scope
				deps := daemonNativeToolsDeps{
					Terminals: func() terminalpkg.Manager { return manager },
					Sessions: &apitest.StubSessionManager{
						StatusFn: func(_ context.Context, id string) (*session.Info, error) {
							return &session.Info{ID: id, AgentName: "agent-a", RuntimeGeneration: 4}, nil
						},
						ActivePromptRunFn: func(_ context.Context, id string) (session.PromptRunIdentity, error) {
							return session.PromptRunIdentity{
								WorkspaceID: "workspace-a", ProfileID: "profile-a", SessionID: id,
								RunID: "run-a", Generation: 4,
							}, nil
						},
					},
				}
				testCase.prepare(&deps, &candidateScope)
				request := toolspkg.CallRequest{
					ToolID: toolspkg.ToolIDTerminalRead, SessionID: candidateScope.SessionID,
					RunID: candidateScope.RunID, Generation: candidateScope.Generation,
					AgentName: candidateScope.AgentName,
				}
				_, _, _, contextErr := (&daemonNativeTools{deps: &deps}).nativeTerminalContext(
					t.Context(), candidateScope, request, nativeTerminalTarget{},
				)
				mapped := terminalToolError(request.ToolID, contextErr)
				toolErr, ok := errors.AsType[*toolspkg.ToolError](mapped)
				_, isDomainErr := errors.AsType[*terminalpkg.Error](mapped)
				if !ok || toolErr.Code != testCase.wantCode ||
					!slices.Contains(toolErr.ReasonCodes, testCase.wantReason) || isDomainErr {
					t.Fatalf(
						"native identity error = %#v, want %s/%s without terminal code",
						mapped,
						testCase.wantCode,
						testCase.wantReason,
					)
				}
			})
		}
	})
	normalizedRequest := func(req toolspkg.CallRequest) toolspkg.CallRequest {
		req.SessionID = scope.SessionID
		req.RunID = scope.RunID
		req.AgentName = scope.AgentName
		req.Generation = scope.Generation
		return req
	}
	registry := newDaemonNativeRegistry(t, adapter.deps, nativeApproveAllPolicyInputs())
	_, err := registry.Call(t.Context(), scope, toolspkg.CallRequest{
		ToolID: toolspkg.ToolIDTerminalWrite,
		Input:  json.RawMessage(`{"terminal_id":"term-aaaaaaaaaaaa","data":""}`),
	})
	requireToolReason(t, err, toolspkg.ErrToolInvalidInput, toolspkg.ReasonSchemaInvalid)
	if handle.writeCalls != 0 || handle.screenCalls != 0 {
		t.Fatalf(
			"terminal_write empty data I/O calls = write %d, screen %d; want zero",
			handle.writeCalls,
			handle.screenCalls,
		)
	}

	_, err = adapter.terminalRead(t.Context(), scope, toolspkg.CallRequest{
		ToolID: toolspkg.ToolIDTerminalRead, TurnID: "run-a",
		Input: json.RawMessage(`{"terminal_id":"term-aaaaaaaaaaaa","view":"tail"}`),
	})
	requireToolReason(
		t,
		err,
		terminalpkg.ErrRunIdentityIncomplete,
		toolspkg.ReasonSessionDenied,
	)
	unknownCodeErr := terminalToolError(toolspkg.ToolIDTerminalRead, &terminalpkg.Error{
		Code: "terminal_future_error", Message: "future refusal", Err: errors.New("future terminal failure"),
	})
	unknownToolErr, ok := errors.AsType[*toolspkg.ToolError](unknownCodeErr)
	if !ok || unknownToolErr.Code != toolspkg.ErrorCodeBackendFailed ||
		slices.Contains(unknownToolErr.ReasonCodes, "terminal_future_error") {
		t.Fatalf("unknown terminal code mapping = %#v, want generic backend failure", unknownToolErr)
	}
	shutdownErr := terminalToolError(
		toolspkg.ToolIDTerminalWrite,
		fmt.Errorf("terminal manager stopping: %w", terminalpkg.ErrShuttingDown),
	)
	shutdownToolErr, ok := errors.AsType[*toolspkg.ToolError](shutdownErr)
	if !ok || shutdownToolErr.Code != toolspkg.ErrorCodeUnavailable {
		t.Fatalf("terminal shutdown mapping = %#v, want generic tool unavailable", shutdownToolErr)
	}
	resolvedErr := terminalToolError(
		toolspkg.ToolIDTerminalWrite,
		fmt.Errorf("terminal input already rejected: %w", terminalpkg.ErrInputResolved),
	)
	resolvedToolErr, ok := errors.AsType[*toolspkg.ToolError](resolvedErr)
	if !ok || resolvedToolErr.Code != toolspkg.ErrorCodeConflict {
		t.Fatalf("resolved input mapping = %#v, want generic tool conflict", resolvedToolErr)
	}

	read, err := adapter.terminalRead(t.Context(), scope, normalizedRequest(toolspkg.CallRequest{
		ToolID: toolspkg.ToolIDTerminalRead,
		Input:  json.RawMessage(`{"terminal_id":"term-aaaaaaaaaaaa","view":"tail"}`),
	}))
	if err != nil {
		t.Fatalf("terminalRead() error = %v", err)
	}
	if !strings.Contains(string(read.Structured), `"untrusted":true`) {
		t.Fatalf("terminalRead() structured = %s", read.Structured)
	}
	if read.Trust != toolspkg.ResultTrustUntrustedModel {
		t.Fatalf("terminalRead() trust = %q, want untrusted model data", read.Trust)
	}

	foreign := scope
	foreign.ProfileID = "profile-b"
	_, err = adapter.terminalRead(t.Context(), foreign, normalizedRequest(toolspkg.CallRequest{
		ToolID: toolspkg.ToolIDTerminalRead,
		Input:  json.RawMessage(`{"terminal_id":"term-aaaaaaaaaaaa","view":"tail"}`),
	}))
	requireToolReason(t, err, terminalpkg.ErrRunIdentityIncomplete, toolspkg.ReasonSessionDenied)
	requireToolCode(t, err, toolspkg.ErrorCodeDenied)
	_, err = adapter.terminalWrite(t.Context(), foreign, normalizedRequest(toolspkg.CallRequest{
		ToolID: toolspkg.ToolIDTerminalWrite,
		Input:  json.RawMessage(`{"terminal_id":"term-aaaaaaaaaaaa","data":"hidden"}`),
	}))
	requireToolReason(t, err, terminalpkg.ErrRunIdentityIncomplete, toolspkg.ReasonSessionDenied)
	requireToolCode(t, err, toolspkg.ErrorCodeDenied)
	_, err = adapter.terminalClose(t.Context(), foreign, normalizedRequest(toolspkg.CallRequest{
		ToolID: toolspkg.ToolIDTerminalClose,
		Input:  json.RawMessage(`{"terminal_id":"term-aaaaaaaaaaaa"}`),
	}))
	requireToolReason(t, err, terminalpkg.ErrRunIdentityIncomplete, toolspkg.ReasonSessionDenied)
	requireToolCode(t, err, toolspkg.ErrorCodeDenied)
	crossWorkspace := scope
	crossWorkspace.WorkspaceID = "workspace-b"
	_, err = adapter.terminalRead(t.Context(), crossWorkspace, normalizedRequest(toolspkg.CallRequest{
		ToolID: toolspkg.ToolIDTerminalRead,
		Input:  json.RawMessage(`{"terminal_id":"term-aaaaaaaaaaaa","view":"tail"}`),
	}))
	requireToolReason(t, err, terminalpkg.ErrRunIdentityIncomplete, toolspkg.ReasonSessionDenied)
	requireToolCode(t, err, toolspkg.ErrorCodeDenied)

	withoutWorkspace := scope
	withoutWorkspace.WorkspaceID = ""
	_, err = adapter.terminalRead(t.Context(), withoutWorkspace, normalizedRequest(toolspkg.CallRequest{
		ToolID: toolspkg.ToolIDTerminalRead,
		Input:  json.RawMessage(`{"terminal_id":"term-aaaaaaaaaaaa","view":"tail"}`),
	}))
	if err == nil || !strings.Contains(err.Error(), "terminal_requires_workspace") {
		t.Fatalf("terminalRead(global session) error = %v", err)
	}

	_, err = adapter.terminalClose(t.Context(), scope, normalizedRequest(toolspkg.CallRequest{
		ToolID: toolspkg.ToolIDTerminalClose, TurnID: "turn-close",
		Input: json.RawMessage(`{"terminal_id":"term-aaaaaaaaaaaa"}`),
	}))
	if err != nil {
		t.Fatalf("terminalClose() error = %v", err)
	}
	if manager.closeActor.Generation != 4 || manager.closeActor.SessionID != "session-a" ||
		manager.closeActor.RunID != "run-a" {
		t.Fatalf("terminalClose() actor = %#v", manager.closeActor)
	}

	_, err = adapter.terminalExec(t.Context(), scope, normalizedRequest(toolspkg.CallRequest{
		ToolID: toolspkg.ToolIDTerminalExec,
		Input:  json.RawMessage(`{"command":"rm","args":["-rf","/"]}`),
	}))
	rejected, rejectedOK := errors.AsType[*toolspkg.ToolError](err)
	if !rejectedOK || rejected.Code != toolspkg.ErrorCodeDenied ||
		!slices.Equal(rejected.ReasonCodes, []toolspkg.ReasonCode{toolspkg.ReasonPolicyDenied}) ||
		!errors.Is(err, terminalpkg.ErrPolicyDenied) || manager.execCalls != 0 {
		t.Fatalf("terminalExec(irreversible) error/calls = %v/%d", err, manager.execCalls)
	}
	_, err = adapter.terminalExec(t.Context(), scope, normalizedRequest(toolspkg.CallRequest{
		ToolID: toolspkg.ToolIDTerminalExec,
		Input:  json.RawMessage(`{"command":"bun","args":["test"]}`),
	}))
	required, requiredOK := errors.AsType[*toolspkg.ToolError](err)
	if !requiredOK || required.Code != toolspkg.ErrorCodeApprovalRequired ||
		!slices.Equal(required.ReasonCodes, []toolspkg.ReasonCode{"approval_required"}) || manager.execCalls != 0 {
		t.Fatalf("terminalExec(unapproved) error/calls = %v/%d", err, manager.execCalls)
	}
	_, err = adapter.terminalExec(t.Context(), scope, normalizedRequest(toolspkg.CallRequest{
		ToolID: toolspkg.ToolIDTerminalExec, TurnID: "turn-exec", ApprovalToken: "approval-token",
		Input: json.RawMessage(`{"command":"bun","args":["test"],"worktree":"wt-ready"}`),
	}))
	if err != nil || manager.execCalls != 1 || manager.execRequest.Approval != "approved_once" ||
		manager.execRequest.Worktree != "wt-ready" || manager.execRequest.Actor.TurnID != "turn-exec" ||
		manager.execRequest.Actor.RunID != "run-a" || manager.execRequest.Actor.Generation != 4 {
		t.Fatalf("terminalExec(approved) error/calls/request = %v/%d/%#v", err, manager.execCalls, manager.execRequest)
	}
	approver := &terminalExecApproverStub{label: "approved_always"}
	adapter.deps.TerminalExecApprover = approver
	_, err = adapter.terminalExec(t.Context(), scope, normalizedRequest(toolspkg.CallRequest{
		ToolID: toolspkg.ToolIDTerminalExec, ApprovalGranted: true, ApprovalLabel: terminalpkg.ApprovalOnSource,
		Input: json.RawMessage(`{"command":"bun","args":["test"]}`),
	}))
	if err != nil || manager.execCalls != 2 || manager.execRequest.Approval != "approved_always" ||
		approver.calls != 1 {
		t.Fatalf(
			"terminalExec(prompted) error/calls/request/approvals = %v/%d/%#v/%d",
			err, manager.execCalls, manager.execRequest, approver.calls,
		)
	}
}

func TestNativeTerminalBodiesShouldCoverEveryUnregisteredOperation(t *testing.T) { // IT-016, IT-025, IT-028
	t.Parallel()
	handle := &terminalNativeHandleStub{
		info: terminalpkg.Info{
			ID:        "term-aaaaaaaaaaaa",
			WS:        "workspace-a",
			ProfileID: "profile-a",
			State:     "running",
			Owner: &terminalpkg.Owner{
				SessionID:     "session-a",
				HomeSessionID: "session-a",
				OpenedBy:      terminalpkg.ActorKindAgent,
			},
		},
		read:        &terminalpkg.ReadResult{Content: "tail", Seq: 4, Untrusted: true},
		wait:        &terminalpkg.WaitResult{Reason: "match", Screen: "matched", Untrusted: true},
		inputResult: &terminalpkg.InputOutcome{Outcome: "answered", Redacted: true, Length: 4},
	}
	manager := &terminalNativeManagerStub{handle: handle}
	adapter := &daemonNativeTools{deps: &daemonNativeToolsDeps{
		Terminals: func() terminalpkg.Manager { return manager },
		Workspaces: apitest.StubWorkspaceService{GetFn: func(
			_ context.Context,
			id string,
		) (workspacepkg.Workspace, error) {
			return workspacepkg.Workspace{ID: id}, nil
		}},
		Sessions: &apitest.StubSessionManager{
			StatusFn: func(_ context.Context, id string) (*session.Info, error) {
				return &session.Info{ID: id, AgentName: "agent-a", RuntimeGeneration: 7}, nil
			},
			ActivePromptRunFn: func(_ context.Context, id string) (session.PromptRunIdentity, error) {
				return session.PromptRunIdentity{
					WorkspaceID: "workspace-a", ProfileID: "profile-a", SessionID: id,
					RunID: "run-a", Generation: 7,
				}, nil
			},
		},
	}}
	scope := toolspkg.Scope{
		WorkspaceID: "workspace-a",
		ProfileID:   "profile-a",
		SessionID:   "session-a",
		RunID:       "run-a",
		Generation:  7,
		AgentName:   "agent-a",
	}
	normalizedRequest := func(req toolspkg.CallRequest) toolspkg.CallRequest {
		req.SessionID = scope.SessionID
		req.RunID = scope.RunID
		req.Generation = scope.Generation
		req.AgentName = scope.AgentName
		return req
	}
	testCases := []struct {
		name  string
		call  func() (toolspkg.ToolResult, error)
		check func(*testing.T, toolspkg.ToolResult)
	}{
		{
			name: "open", call: func() (toolspkg.ToolResult, error) {
				return adapter.terminalOpen(t.Context(), scope, normalizedRequest(toolspkg.CallRequest{
					ToolID: toolspkg.ToolIDTerminalOpen, TurnID: "turn-open",
					Input: json.RawMessage(`{}`),
				}))
			},
			check: func(t *testing.T, result toolspkg.ToolResult) {
				requireNativeStructuredContains(t, result, []byte(`"terminal_id":"term-aaaaaaaaaaaa"`))
			},
		},
		{
			name: "write", call: func() (toolspkg.ToolResult, error) {
				return adapter.terminalWrite(t.Context(), scope, normalizedRequest(toolspkg.CallRequest{
					ToolID: toolspkg.ToolIDTerminalWrite,
					Input:  json.RawMessage(`{"terminal_id":"term-aaaaaaaaaaaa","data":"go\n"}`),
				}))
			},
			check: func(t *testing.T, result toolspkg.ToolResult) {
				requireNativeStructuredContains(t, result, []byte(`"accepted":true`))
			},
		},
		{
			name: "wait", call: func() (toolspkg.ToolResult, error) {
				return adapter.terminalWait(t.Context(), scope, normalizedRequest(toolspkg.CallRequest{
					ToolID: toolspkg.ToolIDTerminalWait,
					Input:  json.RawMessage(`{"terminal_id":"term-aaaaaaaaaaaa","until":"match","pattern":"ok"}`),
				}))
			},
			check: func(t *testing.T, result toolspkg.ToolResult) {
				requireNativeStructuredContains(t, result, []byte(`"untrusted":true`))
			},
		},
		{
			name: "signal", call: func() (toolspkg.ToolResult, error) {
				return adapter.terminalSignal(t.Context(), scope, normalizedRequest(toolspkg.CallRequest{
					ToolID: toolspkg.ToolIDTerminalSignal,
					Input:  json.RawMessage(`{"terminal_id":"term-aaaaaaaaaaaa","signal":"TERM"}`),
				}))
			},
			check: func(t *testing.T, result toolspkg.ToolResult) {
				requireNativeStructuredContains(t, result, []byte(`"delivered":true`))
			},
		},
		{
			name: "list", call: func() (toolspkg.ToolResult, error) {
				return adapter.terminalList(
					t.Context(),
					scope,
					normalizedRequest(
						toolspkg.CallRequest{ToolID: toolspkg.ToolIDTerminalList, Input: json.RawMessage(`{}`)},
					),
				)
			},
			check: func(t *testing.T, result toolspkg.ToolResult) {
				requireNativeStructuredContains(t, result, []byte(`"term-aaaaaaaaaaaa"`))
			},
		},
		{
			name: "request input", call: func() (toolspkg.ToolResult, error) {
				return adapter.terminalRequestInput(t.Context(), scope, normalizedRequest(toolspkg.CallRequest{
					ToolID: toolspkg.ToolIDTerminalRequestInput,
					Input: json.RawMessage(
						`{"terminal_id":"term-aaaaaaaaaaaa","reason":"password","prompt_excerpt":"Password:","redact":true}`,
					),
				}))
			},
			check: func(t *testing.T, result toolspkg.ToolResult) {
				requireNativeStructuredContains(t, result, []byte(`"outcome":"answered"`))
			},
		},
	}
	for _, testCase := range testCases {
		t.Run("Should execute "+testCase.name, func(t *testing.T) {
			result, err := testCase.call()
			if err != nil {
				t.Fatalf("native terminal %s error = %v", testCase.name, err)
			}
			testCase.check(t, result)
		})
	}
	handle.wait = &terminalpkg.WaitResult{Reason: "timeout", Screen: "still running", Untrusted: true}
	timedOut, err := adapter.terminalWait(t.Context(), scope, normalizedRequest(toolspkg.CallRequest{
		ToolID: toolspkg.ToolIDTerminalWait,
		Input:  json.RawMessage(`{"terminal_id":"term-aaaaaaaaaaaa","until":"exit","timeout_ms":1}`),
	}))
	if err != nil || timedOut.Preview != "terminal wait timed out" {
		t.Fatalf("terminalWait(timeout) = %#v, %v", timedOut, err)
	}
	// An agent that waits must learn that only the operator can continue the program.
	handle.wait = &terminalpkg.WaitResult{Reason: "still_running", Screen: "Password:", InputPending: true}
	waiting, err := adapter.terminalWait(t.Context(), scope, normalizedRequest(toolspkg.CallRequest{
		ToolID: toolspkg.ToolIDTerminalWait,
		Input:  json.RawMessage(`{"terminal_id":"term-aaaaaaaaaaaa","until":"exit"}`),
	}))
	if err != nil || !handle.condition.ReturnOnInput || waiting.Preview != "terminal waits for operator input" {
		t.Fatalf("terminalWait(input pending) = %#v, %v, condition %#v", waiting, err, handle.condition)
	}
	requireNativeStructuredContains(t, waiting, []byte(`"input_pending":true`))
	handle.read = &terminalpkg.ReadResult{Content: "Password:", InputPending: true}
	pendingRead, err := adapter.terminalRead(t.Context(), scope, normalizedRequest(toolspkg.CallRequest{
		ToolID: toolspkg.ToolIDTerminalRead,
		Input:  json.RawMessage(`{"terminal_id":"term-aaaaaaaaaaaa"}`),
	}))
	if err != nil {
		t.Fatalf("terminalRead(input pending) error = %v", err)
	}
	requireNativeStructuredContains(t, pendingRead, []byte(`"input_pending":true`))
	adapter.deps.Workspaces = apitest.StubWorkspaceService{GetFn: func(
		_ context.Context,
		id string,
	) (workspacepkg.Workspace, error) {
		return workspacepkg.Workspace{ID: id}, nil
	}}
	_, err = adapter.terminalExec(t.Context(), scope, normalizedRequest(toolspkg.CallRequest{
		ToolID: toolspkg.ToolIDTerminalExec, TurnID: "turn-exec", ApprovalToken: "approval-token",
		Input: json.RawMessage(`{"command":"pwd"}`),
	}))
	if err != nil {
		t.Fatalf("native terminalExec() error = %v", err)
	}
	if manager.execRequest.Actor.RunID != "run-a" {
		t.Fatalf("native exec request = %#v", manager.execRequest)
	}
	if string(handle.writeInput) != "go\n" || handle.writeActor.Generation != 7 ||
		handle.signal != terminalpkg.SignalTERM ||
		manager.openRequest.Actor.Generation != 7 || manager.openRequest.Actor.RunID != "run-a" {
		t.Fatalf("native calls lost actor/input state: handle=%#v manager=%#v", handle, manager)
	}
}

type nativeTerminalJournalStub struct{}

func (nativeTerminalJournalStub) ReserveCommandID(context.Context, string) (string, error) {
	return "cmd-0000000000000001", nil
}

func (nativeTerminalJournalStub) ReleaseCommandID(string, string) {}

func (nativeTerminalJournalStub) ReserveRecordingID(context.Context, string) (string, error) {
	return "rec-0000000000000001", nil
}

func (nativeTerminalJournalStub) ReleaseRecordingID(string, string) {}

func (nativeTerminalJournalStub) Record(context.Context, string, terminalpkg.CommandRow) error {
	return nil
}

func (j nativeTerminalJournalStub) RecordQueued(
	ctx context.Context,
	info terminalpkg.Info,
	row terminalpkg.CommandRow,
) error {
	return j.Record(ctx, info.WS, row)
}

func (nativeTerminalJournalStub) Query(
	context.Context,
	string,
	store.ReadScope,
	terminalpkg.Query,
) (*terminalpkg.Page, error) {
	return &terminalpkg.Page{}, nil
}

func (nativeTerminalJournalStub) LinkRecording(
	context.Context,
	string,
	terminalpkg.ID,
	terminalpkg.RecordingRef,
) error {
	return nil
}

func (nativeTerminalJournalStub) Recording(
	context.Context,
	string,
	store.ReadScope,
	string,
) (*terminalpkg.RecordingRef, io.ReadCloser, error) {
	return nil, nil, errors.New("recording not found")
}

func (nativeTerminalJournalStub) Artifact(
	context.Context,
	string,
	store.ReadScope,
	string,
) (io.ReadCloser, error) {
	return nil, errors.New("artifact not found")
}

func (nativeTerminalJournalStub) RemoveWorkspace(context.Context, string) error { return nil }

func (nativeTerminalJournalStub) PrepareWorkspaceRemoval(
	context.Context,
	string,
) (workspacepkg.UnregisterPreparation, error) {
	return nativeWorkspaceRemovalPreparation{}, nil
}

func (nativeTerminalJournalStub) PrepareWorkspaceRemovalAt(
	context.Context,
	string,
	string,
) (workspacepkg.UnregisterPreparation, error) {
	return nativeWorkspaceRemovalPreparation{}, nil
}

func (nativeTerminalJournalStub) ConsumeMarkerFacts(
	context.Context,
	terminalpkg.Info,
	[]terminalpkg.MarkerFacts,
) error {
	return nil
}

func (nativeTerminalJournalStub) RegisterTerminal(
	terminalpkg.Info,
	func(bool),
	func(terminalpkg.Event),
) {
}

func (nativeTerminalJournalStub) CloseTerminal(context.Context, terminalpkg.Info) error { return nil }

func (nativeTerminalJournalStub) ReserveInput(
	terminalpkg.Info,
	terminalpkg.JournalInput,
) (terminalpkg.JournalInputReservation, bool) {
	return nativeTerminalJournalReservation{}, true
}

func (nativeTerminalJournalStub) ObserveOutput(terminalpkg.Info, []byte) {}
func (nativeTerminalJournalStub) Shutdown(context.Context) error         { return nil }

func (nativeTerminalJournalStub) PersistRecording(
	context.Context,
	string,
	terminalpkg.ID,
	terminalpkg.RecordingRef,
	[]byte,
) (terminalpkg.RecordingRef, error) {
	return terminalpkg.RecordingRef{}, nil
}

func (nativeTerminalJournalStub) WriteArtifact(
	context.Context,
	string,
	string,
	string,
	*terminalpkg.ID,
	[]byte,
	time.Time,
) (terminalpkg.SpillRef, error) {
	return terminalpkg.SpillRef{}, nil
}

type nativeTerminalJournalReservation struct{}

func (nativeTerminalJournalReservation) Commit(terminalpkg.Actor, terminalpkg.JournalInput) {}
func (nativeTerminalJournalReservation) Release()                                           {}

type terminalExecApproverStub struct {
	label string
	err   error
	calls int
}

func (a *terminalExecApproverStub) ApproveTerminalExec(
	context.Context,
	toolspkg.Scope,
	toolspkg.CallRequest,
) (string, error) {
	a.calls++
	return a.label, a.err
}

type nativeSessionPageHealthManager struct {
	apitest.StubSessionManager
	healthByID  map[string]heartbeat.SessionHealth
	healthCalls int
	healthInfos []*session.Info
}

type nativeSessionCommandManager struct {
	apitest.StubSessionManager
	catalog commandpkg.Catalog
}

type nativeNotificationSessionManager struct {
	publish func(context.Context, session.NotifyRequest) (session.NotifyResult, error)
	apitest.StubSessionManager
	requests []session.NotifyRequest
	result   session.NotifyResult
	err      error
}

type nativeOrchestrationSessionManager struct {
	treeTarget string
	treeCalls  int
	apitest.StubSessionManager
	requestStopFn      func(context.Context, string, session.StopCause, string) error
	awaitStoppedFn     func(context.Context, string) (session.StopOutcome, error)
	cancelQuotaWaitsFn func(context.Context, string) error
	hasActiveResumeFn  func(string) bool
	requestDescFn      func(context.Context, string, string)
	waitFn             func(context.Context, session.WaitRequest) (session.WaitOutcome, error)
	spawnFn            func(context.Context, *session.SpawnOpts) (*session.Session, error)
	spawnPromptFn      func(context.Context, session.SpawnPromptRequest) (session.SendPromptResult, error)
	spawnWsFn          func(context.Context, string, string) (string, error)
}

func (m *nativeOrchestrationSessionManager) RequestStopDescendants(ctx context.Context, workspace, id string) {
	m.treeTarget = workspace + "/" + id
	m.treeCalls++
	if m.requestDescFn != nil {
		m.requestDescFn(ctx, workspace, id)
	}
}

func (m *nativeOrchestrationSessionManager) CancelStoppedSessionQuotaWaits(ctx context.Context, id string) error {
	if m.cancelQuotaWaitsFn == nil {
		return nil
	}
	return m.cancelQuotaWaitsFn(ctx, id)
}

func (m *nativeOrchestrationSessionManager) HasActiveResumeOrLive(id string) bool {
	if m.hasActiveResumeFn == nil {
		return false
	}
	return m.hasActiveResumeFn(id)
}

func (m *nativeOrchestrationSessionManager) ResolveSpawnWorkspace(
	ctx context.Context,
	parentSessionID string,
	workspaceRef string,
) (string, error) {
	if m.spawnWsFn == nil {
		return "", errors.New("unexpected ResolveSpawnWorkspace call")
	}
	return m.spawnWsFn(ctx, parentSessionID, workspaceRef)
}

type nativeCoreOnlySessionManager struct {
	core.SessionManager
}

type terminalNativeManagerStub struct {
	handle      terminalpkg.Handle
	closeActor  terminalpkg.Actor
	execRequest terminalpkg.ExecRequest
	openRequest terminalpkg.OpenRequest
	execCalls   int
}

func (m *terminalNativeManagerStub) TerminalDestination(id terminalpkg.ID) (terminalpkg.Destination, bool) {
	if m.handle == nil {
		return terminalpkg.Destination{}, false
	}
	info := m.handle.Info()
	return terminalpkg.Destination{WorkspaceID: info.WS, ProfileID: info.ProfileID}, info.ID == id
}

func (m *terminalNativeManagerStub) Open(
	_ context.Context,
	request terminalpkg.OpenRequest,
) (terminalpkg.Handle, error) {
	m.openRequest = request
	return m.handle, nil
}

func (m *terminalNativeManagerStub) Exec(
	_ context.Context,
	request terminalpkg.ExecRequest,
) (*terminalpkg.ExecResult, error) {
	m.execCalls++
	m.execRequest = request
	return &terminalpkg.ExecResult{Untrusted: true, CommandID: "cmd-a"}, nil
}

func (m *terminalNativeManagerStub) Handle(
	_ context.Context,
	workspaceID, profileID string,
	_ terminalpkg.ID,
) (terminalpkg.Handle, error) {
	if m.handle == nil || m.handle.Info().WS != workspaceID || m.handle.Info().ProfileID != profileID {
		return nil, &terminalpkg.Error{
			Code:    "terminal_not_found",
			Message: "terminal not found",
			Err:     terminalpkg.ErrNotFound,
		}
	}
	return m.handle, nil
}

func (m *terminalNativeManagerStub) Get(
	ctx context.Context,
	workspaceID, profileID string,
	id terminalpkg.ID,
) (*terminalpkg.Info, error) {
	handle, err := m.Handle(ctx, workspaceID, profileID, id)
	if err != nil {
		return nil, err
	}
	info := handle.Info()
	return &info, nil
}
func (m *terminalNativeManagerStub) List(context.Context, string, store.ReadScope) ([]terminalpkg.Info, error) {
	if m.handle == nil {
		return nil, nil
	}
	return []terminalpkg.Info{m.handle.Info()}, nil
}
func (*terminalNativeManagerStub) ActiveRecordings(
	context.Context,
	string,
	store.ReadScope,
) ([]terminalpkg.RecordingRef, error) {
	return nil, nil
}

func (*terminalNativeManagerStub) Activity(
	context.Context,
	string,
	string,
	terminalpkg.ID,
) (terminalpkg.Activity, error) {
	return terminalpkg.Activity{}, terminalpkg.ErrUnsupported
}
func (*terminalNativeManagerStub) CloseIfIdle(
	context.Context, string, terminalpkg.ID, terminalpkg.Actor, terminalpkg.Signal, string,
) (*terminalpkg.Exit, error) {
	return nil, terminalpkg.ErrUnsupported
}

func (*terminalNativeManagerStub) Capabilities(context.Context, string) (terminalpkg.Capabilities, error) {
	return terminalpkg.Capabilities{Interactive: true}, nil
}
func (*terminalNativeManagerStub) MintAttachTicket(
	context.Context,
	terminalpkg.AttachTicketBinding,
	terminalpkg.Actor,
) (terminalpkg.AttachTicket, error) {
	return terminalpkg.AttachTicket{}, terminalpkg.ErrUnsupported
}
func (*terminalNativeManagerStub) AttachWithTicket(
	context.Context,
	string,
	string,
	terminalpkg.ID,
	string,
	terminalpkg.AttachOptions,
) (terminalpkg.Handle, terminalpkg.Subscription, terminalpkg.AttachTicket, error) {
	return nil, nil, terminalpkg.AttachTicket{}, terminalpkg.ErrUnsupported
}
func (m *terminalNativeManagerStub) Close(
	_ context.Context,
	workspaceID string,
	_ terminalpkg.ID,
	actor terminalpkg.Actor,
	_ terminalpkg.Signal,
) (*terminalpkg.Exit, error) {
	if m.handle == nil || m.handle.Info().WS != workspaceID || m.handle.Info().ProfileID != actor.ProfileID {
		return nil, &terminalpkg.Error{
			Code:    "terminal_not_found",
			Message: "terminal not found",
			Err:     terminalpkg.ErrNotFound,
		}
	}
	m.closeActor = actor
	return &terminalpkg.Exit{Cause: "signaled"}, nil
}
func (*terminalNativeManagerStub) Journal() terminalpkg.Journal                     { return nil }
func (*terminalNativeManagerStub) Shutdown(context.Context) error                   { return nil }
func (*terminalNativeManagerStub) Observe(func(context.Context, terminalpkg.Event)) {}
func (*terminalNativeManagerStub) ArchiveProfile(context.Context, string) error     { return nil }
func (*terminalNativeManagerStub) ArchiveWorkspace(context.Context, string) error   { return nil }
func (*terminalNativeManagerStub) PrepareWorkspaceRemoval(
	context.Context,
	string,
) (workspacepkg.UnregisterPreparation, error) {
	return nativeWorkspaceRemovalPreparation{}, nil
}

type nativeWorkspaceRemovalPreparation struct{}

func (nativeWorkspaceRemovalPreparation) BeforeDelete(context.Context) error { return nil }
func (nativeWorkspaceRemovalPreparation) Commit(context.Context) error       { return nil }
func (nativeWorkspaceRemovalPreparation) Rollback(context.Context) error     { return nil }
func (*terminalNativeManagerStub) RunEnded(context.Context, string, terminalpkg.Actor) int {
	return 0
}
func (*terminalNativeManagerStub) SessionRunEnded(
	context.Context,
	string,
	string,
	string,
	string,
	int64,
) int {
	return 0
}
func (*terminalNativeManagerStub) RuntimeRecovered(
	context.Context,
	string,
	terminalpkg.Actor,
	terminalpkg.Actor,
) int {
	return 0
}
func (*terminalNativeManagerStub) InputRequests(
	context.Context,
	string,
	store.ReadScope,
	terminalpkg.ID,
) ([]terminalpkg.PendingInputRequest, error) {
	return nil, nil
}

func (*terminalNativeManagerStub) ResolvedInputRequests(
	context.Context,
	string,
	store.ReadScope,
	terminalpkg.ID,
) ([]terminalpkg.ResolvedInputRequest, error) {
	return nil, nil
}

type terminalNativeHandleStub struct {
	info        terminalpkg.Info
	read        *terminalpkg.ReadResult
	wait        *terminalpkg.WaitResult
	condition   terminalpkg.WaitCondition
	inputResult *terminalpkg.InputOutcome
	writeActor  terminalpkg.Actor
	writeInput  []byte
	writeCalls  int
	screenCalls int
	signal      terminalpkg.Signal
}

func (h *terminalNativeHandleStub) Info() terminalpkg.Info { return h.info }
func (*terminalNativeHandleStub) MarkerNonce() string      { return "" }
func (*terminalNativeHandleStub) Attach(context.Context, terminalpkg.AttachOptions) (terminalpkg.Subscription, error) {
	return nil, terminalpkg.ErrUnsupported
}
func (h *terminalNativeHandleStub) Write(_ context.Context, actor terminalpkg.Actor, input []byte) error {
	h.writeCalls++
	h.writeActor = actor
	h.writeInput = append([]byte(nil), input...)
	return nil
}
func (h *terminalNativeHandleStub) Screen(context.Context, terminalpkg.ReadOptions) (*terminalpkg.ReadResult, error) {
	h.screenCalls++
	return h.read, nil
}
func (h *terminalNativeHandleStub) Wait(
	_ context.Context,
	condition terminalpkg.WaitCondition,
) (*terminalpkg.WaitResult, error) {
	h.condition = condition
	return h.wait, nil
}
func (h *terminalNativeHandleStub) RequestInput(
	context.Context,
	terminalpkg.Actor,
	terminalpkg.InputRequest,
) (*terminalpkg.InputOutcome, error) {
	return h.inputResult, nil
}

func (*terminalNativeHandleStub) AnswerInput(
	context.Context,
	terminalpkg.Actor,
	terminalpkg.InputRequestID,
	terminalpkg.InputAnswer,
) (*terminalpkg.InputOutcome, error) {
	return &terminalpkg.InputOutcome{Outcome: "answered"}, nil
}

func (*terminalNativeHandleStub) RejectInput(
	context.Context,
	terminalpkg.Actor,
	terminalpkg.InputRequestID,
	string,
) error {
	return nil
}
func (*terminalNativeHandleStub) PendingInput(
	terminalpkg.InputRequestID,
) (*terminalpkg.PendingInputRequest, error) {
	return nil, terminalpkg.ErrInputNotFound
}
func (h *terminalNativeHandleStub) Signal(_ context.Context, _ terminalpkg.Actor, signal terminalpkg.Signal) error {
	h.signal = signal
	return nil
}
func (*terminalNativeHandleStub) StartRecording(context.Context, terminalpkg.Actor) (terminalpkg.RecordingRef, error) {
	return terminalpkg.RecordingRef{}, nil
}
func (*terminalNativeHandleStub) StopRecording(context.Context, terminalpkg.Actor) (terminalpkg.RecordingRef, error) {
	return terminalpkg.RecordingRef{}, nil
}

type nativeEntityAgentCatalog struct {
	global          []core.AgentCatalogEntry
	workspace       []core.AgentCatalogEntry
	listedWorkspace string
}

type nativeProfileReaderStub struct {
	profiles []profilepkg.WithCounts
}

func (s nativeProfileReaderStub) List(context.Context) ([]profilepkg.WithCounts, error) {
	return append([]profilepkg.WithCounts(nil), s.profiles...), nil
}

func (s nativeProfileReaderStub) ProfileName(_ context.Context, profileID string) (string, error) {
	for _, profile := range s.profiles {
		if profile.ID == profileID {
			return profile.Name, nil
		}
	}
	if profileID == store.DefaultProfileID {
		return "default", nil
	}
	return "", profilepkg.ErrNotFound
}

func (c *nativeEntityAgentCatalog) ListAgents(context.Context) ([]core.AgentCatalogEntry, error) {
	return slices.Clone(c.global), nil
}

func (c *nativeEntityAgentCatalog) ListAgentsForWorkspace(
	_ context.Context,
	workspace *workspacepkg.ResolvedWorkspace,
) ([]core.AgentCatalogEntry, error) {
	if workspace != nil {
		c.listedWorkspace = workspace.ID
	}
	return slices.Clone(c.workspace), nil
}

func (c *nativeEntityAgentCatalog) GetAgent(
	_ context.Context,
	name string,
) (core.AgentCatalogEntry, error) {
	entries := append(slices.Clone(c.global), c.workspace...)
	for i := range entries {
		entry := &entries[i]
		if entry.Def.Name == name {
			return *entry, nil
		}
	}
	return core.AgentCatalogEntry{}, os.ErrNotExist
}

type nativeEntityVaultService struct {
	prefix string
	rows   []vault.Metadata
}

func (s *nativeEntityVaultService) GetMetadata(context.Context, string) (vault.Metadata, error) {
	return vault.Metadata{}, vault.ErrSecretNotFound
}

func (s *nativeEntityVaultService) ListMetadata(
	_ context.Context,
	prefix string,
) ([]vault.Metadata, error) {
	s.prefix = prefix
	return slices.Clone(s.rows), nil
}

func (s *nativeEntityVaultService) PutSecret(
	context.Context,
	string,
	string,
	string,
) (vault.Metadata, error) {
	return vault.Metadata{}, nil
}

func (s *nativeEntityVaultService) DeleteSecret(context.Context, string) error {
	return nil
}

func (m *nativeOrchestrationSessionManager) RequestStopWithCause(
	ctx context.Context,
	id string,
	cause session.StopCause,
	detail string,
) error {
	return m.requestStopFn(ctx, id, cause, detail)
}

func (m *nativeOrchestrationSessionManager) AwaitStopped(ctx context.Context, id string) (session.StopOutcome, error) {
	return m.awaitStoppedFn(ctx, id)
}

func (m *nativeOrchestrationSessionManager) WaitForBadge(
	ctx context.Context,
	req session.WaitRequest,
) (session.WaitOutcome, error) {
	return m.waitFn(ctx, req)
}

func (m *nativeOrchestrationSessionManager) Spawn(
	ctx context.Context,
	opts *session.SpawnOpts,
) (*session.Session, error) {
	return m.spawnFn(ctx, opts)
}

func (m *nativeOrchestrationSessionManager) SendSpawnPrompt(
	ctx context.Context,
	req session.SpawnPromptRequest,
) (session.SendPromptResult, error) {
	if m.spawnPromptFn == nil {
		return session.SendPromptResult{}, errors.New("unexpected SendSpawnPrompt call")
	}
	return m.spawnPromptFn(ctx, req)
}

type nativeOrchestrationClarifyBroker struct {
	answerFn func(
		context.Context,
		toolspkg.Scope,
		string,
		toolspkg.ClarifyAnswerRequest,
	) (toolspkg.ClarifyAnswerResult, error)
}

func (nativeOrchestrationClarifyBroker) Ask(
	context.Context,
	toolspkg.Scope,
	toolspkg.ClarifyQuestion,
) (toolspkg.ClarifyAnswer, error) {
	return toolspkg.ClarifyAnswer{}, errors.New("native orchestration clarify broker: unexpected Ask call")
}

func (nativeOrchestrationClarifyBroker) Pending(
	context.Context,
	toolspkg.Scope,
) ([]toolspkg.ClarifyPending, error) {
	return nil, errors.New("native orchestration clarify broker: unexpected Pending call")
}

func (b nativeOrchestrationClarifyBroker) Answer(
	ctx context.Context,
	scope toolspkg.Scope,
	requestID string,
	request toolspkg.ClarifyAnswerRequest,
) (toolspkg.ClarifyAnswerResult, error) {
	return b.answerFn(ctx, scope, requestID, request)
}

func (m *nativeNotificationSessionManager) PublishOperatorNotification(
	ctx context.Context,
	req session.NotifyRequest,
) (session.NotifyResult, error) {
	if err := ctx.Err(); err != nil {
		return session.NotifyResult{}, err
	}
	m.requests = append(m.requests, req)
	if m.publish != nil {
		return m.publish(ctx, req)
	}
	return m.result, m.err
}

func (m *nativeSessionCommandManager) CommandCatalog(
	ctx context.Context,
	id string,
) (commandpkg.Catalog, error) {
	if err := ctx.Err(); err != nil {
		return commandpkg.Catalog{}, err
	}
	if id != "sess-command" {
		return commandpkg.Catalog{}, fmt.Errorf("command catalog session = %q", id)
	}
	return m.catalog, nil
}

type nativeClarifyBrokerStub struct{}

func (nativeClarifyBrokerStub) Ask(
	context.Context,
	toolspkg.Scope,
	toolspkg.ClarifyQuestion,
) (toolspkg.ClarifyAnswer, error) {
	choice := 0
	return toolspkg.ClarifyAnswer{Choice: &choice}, nil
}

func (nativeClarifyBrokerStub) Pending(
	context.Context,
	toolspkg.Scope,
) ([]toolspkg.ClarifyPending, error) {
	return nil, nil
}

func (nativeClarifyBrokerStub) Answer(
	context.Context,
	toolspkg.Scope,
	string,
	toolspkg.ClarifyAnswerRequest,
) (toolspkg.ClarifyAnswerResult, error) {
	return toolspkg.ClarifyAnswerResult{}, errors.New("native clarify broker stub: unexpected Answer call")
}

func (m *nativeSessionPageHealthManager) SessionHealthForPage(
	_ context.Context,
	infos []*session.Info,
) (map[string]heartbeat.SessionHealth, error) {
	m.healthCalls++
	m.healthInfos = append([]*session.Info(nil), infos...)
	return m.healthByID, nil
}

func nativeTestWorkspaceService(t *testing.T) apitest.StubWorkspaceService {
	return nativeTestWorkspaceServiceWithRootAndIdentity(t, t.TempDir(), "")
}

func nativeTestWorkspaceServiceWithRoot(
	t *testing.T,
	root string,
) apitest.StubWorkspaceService {
	return nativeTestWorkspaceServiceWithRootAndIdentity(t, root, "")
}

func nativeTestWorkspaceServiceWithRootAndAdditionalDirs(
	t *testing.T,
	root string,
	additionalDirs []string,
) apitest.StubWorkspaceService {
	t.Helper()

	service := nativeTestWorkspaceServiceWithRoot(t, root)
	resolve := service.ResolveFn
	service.ResolveFn = func(ctx context.Context, ref string) (workspacepkg.ResolvedWorkspace, error) {
		resolved, err := resolve(ctx, ref)
		if err != nil {
			return workspacepkg.ResolvedWorkspace{}, err
		}
		resolved.AdditionalDirs = slices.Clone(additionalDirs)
		return resolved, nil
	}
	return service
}

func nativeTestWorkspaceServiceWithRootAndIdentity(
	t *testing.T,
	root string,
	identityID string,
) apitest.StubWorkspaceService {
	t.Helper()

	resolve := func(ctx context.Context, ref string) (workspacepkg.ResolvedWorkspace, error) {
		if err := ctx.Err(); err != nil {
			return workspacepkg.ResolvedWorkspace{}, err
		}
		workspaceID := strings.TrimSpace(ref)
		if workspaceID == "" {
			return workspacepkg.ResolvedWorkspace{}, workspacepkg.ErrWorkspaceNotFound
		}
		resolvedIdentityID := strings.TrimSpace(identityID)
		if resolvedIdentityID == "" {
			resolvedIdentityID = workspaceID
		}
		return workspacepkg.ResolvedWorkspace{
			ID:          workspaceID,
			RootDir:     root,
			Name:        workspaceID,
			WorkspaceID: resolvedIdentityID,
		}, nil
	}
	return apitest.StubWorkspaceService{
		GetFn: func(ctx context.Context, ref string) (workspacepkg.Workspace, error) {
			resolved, err := resolve(ctx, ref)
			return resolved.Workspace, err
		},
		ResolveFn: resolve,
	}
}

func nativeTestSessionManager(workspaceID string, profileIDs ...string) *apitest.StubSessionManager {
	profileID := store.DefaultProfileID
	if len(profileIDs) > 0 && strings.TrimSpace(profileIDs[0]) != "" {
		profileID = strings.TrimSpace(profileIDs[0])
	}
	return &apitest.StubSessionManager{
		StatusFn: func(ctx context.Context, id string) (*session.Info, error) {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			sessionID := strings.TrimSpace(id)
			if sessionID == "" {
				return nil, session.ErrSessionNotFound
			}
			return &session.Info{
				ID:          sessionID,
				ProfileID:   profileID,
				AgentName:   "coder",
				WorkspaceID: workspaceID,
				State:       session.StateActive,
			}, nil
		},
	}
}

type monitorTestPage struct{ browser.PageDriver }

func (monitorTestPage) DriverGeneration() uint64                                     { return 1 }
func (monitorTestPage) Call(context.Context, string, uint64, string, any, any) error { return nil }
func (monitorTestPage) SubscribeEvents(context.Context) (<-chan browser.CDPEvent, error) {
	return nil, nil
}
func (monitorTestPage) Close(context.Context) error { return nil }

func newLiveConfig(
	t *testing.T,
	home compozyconfig.HomePaths,
) (*toolspkg.RuntimeRegistry, settingspkg.Service, func() compozyconfig.Config) {
	t.Helper()
	ctx := t.Context()
	db := openDaemonTestGlobalDB(t)
	profiles, err := profilepkg.NewManager(profilepkg.WithStore(db), profilepkg.WithHomePaths(home))
	if err != nil {
		t.Fatal(err)
	}
	svc, err := settingspkg.NewService(home, settingspkg.Dependencies{
		ProfileResolver: profiles, AttentionWorkspaceMutes: db,
		ApplyRecords: settingspkg.NewConfigApplyRecordRepository(db.DB(), time.Now),
	})
	if err != nil {
		t.Fatal(err)
	}
	registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
		HomePaths: home, Settings: func() core.SettingsService { return svc },
	}, nativeApproveAllPolicyInputs())
	active := func() compozyconfig.Config {
		t.Helper()
		cfg, err := svc.ActiveConfig(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return cfg
	}
	return registry, svc, active
}

// TestDaemonNativeTools exercises native tool dispatch, authorization, and resource ownership through the daemon registry.
func TestDaemonNativeTools(t *testing.T) {
	t.Parallel()
	t.Run("Should guard the native router binding [UT-053]", func(t *testing.T) {
		t.Parallel()
		registry := newDaemonNativeRegistry(
			t,
			&daemonNativeToolsDeps{Config: compozyconfig.DefaultWithHome(compozyconfig.HomePaths{})},
			toolspkg.DefaultPolicyInputs(),
		)
		if _, err := registry.Get(t.Context(), toolspkg.Scope{Operator: true}, toolspkg.ToolIDToolCall); err != nil {
			t.Fatal(err)
		}
		binding := (&daemonNativeTools{}).registryToolBindings(nil)[toolspkg.ToolIDToolCall]
		if _, err := binding.call(
			t.Context(),
			toolspkg.Scope{},
			toolspkg.CallRequest{},
		); !errors.Is(
			err,
			toolspkg.ErrToolBackendFailed,
		) {
			t.Fatalf("guard = %v", err)
		}
	})

	t.Run("Should restrict credential status and cancellation to the active owner", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		a := newTerminalApprovals(t, t.TempDir(), "workspace-a", &credentialProbe{root: t.TempDir()}, nil)
		r := a.request(t, credential.Destination{Command: &credential.Command{Command: "true", Cwd: a.root}},
			[]credential.FieldBinding{{Ref: probePasswordRef, Env: "PASSWORD"}})
		sessions := nativeTestSessionManager(a.caller.WorkspaceID)
		status := sessions.StatusFn
		sessions.StatusFn = func(ctx context.Context, id string) (*session.Info, error) {
			info, err := status(ctx, id)
			if err == nil {
				info.RuntimeGeneration = 1
			}
			return info, err
		}
		sessions.ActivePromptRunFn = func(_ context.Context, id string) (session.PromptRunIdentity, error) {
			return session.PromptRunIdentity{
				SessionID:   id,
				RunID:       "run",
				Generation:  1,
				WorkspaceID: a.caller.WorkspaceID,
				ProfileID:   a.caller.ProfileID,
			}, nil
		}
		adapter := &daemonNativeTools{deps: &daemonNativeToolsDeps{Sessions: sessions, Credentials: a.engine}}
		call := func(id toolspkg.ToolID, owner string, generation int64, input string) (toolspkg.ToolResult, error) {
			scope := toolspkg.Scope{
				ProfileID:   a.caller.ProfileID,
				WorkspaceID: a.caller.WorkspaceID,
				SessionID:   owner,
				RunID:       "run",
				Generation:  generation,
			}
			return adapter.credentialTool(
				ctx,
				scope,
				toolspkg.CallRequest{
					ToolID:     id,
					SessionID:  owner,
					RunID:      "run",
					Generation: generation,
					Input:      json.RawMessage(input),
				},
			)
		}
		input := fmt.Sprintf(`{"request_id":%q}`, r.RequestID)
		for _, id := range []toolspkg.ToolID{toolspkg.ToolIDCredentialStatus, toolspkg.ToolIDCredentialCancel} {
			if _, err := call(id, "session-b", 1, input); err == nil {
				t.Fatal("another session accessed the request")
			}
			if _, err := call(id, a.caller.SessionID, 2, input); err == nil {
				t.Fatal("stale run accessed the request")
			}
			if _, err := call(id, a.caller.SessionID, 1, `{"session_id":"session-b"}`); err == nil {
				t.Fatal("accepted caller override")
			}
		}
		for _, body := range []string{`{}`, input} {
			result, err := call(toolspkg.ToolIDCredentialStatus, a.caller.SessionID, 1, body)
			if err != nil {
				t.Fatal(err)
			}
			requireNativeStructuredContains(t, result, []byte(r.RequestID))
			requireNativeStructuredExcludes(t, result, []byte("terminal test"))
			requireNativeStructuredExcludes(t, result, []byte("subject"))
		}
		result, err := call(toolspkg.ToolIDCredentialCancel, a.caller.SessionID, 1, input)
		if err != nil {
			t.Fatal(err)
		}
		requireNativeStructuredContains(t, result, []byte(credential.RequestCanceled))
		if wakes, err := a.db.DueCredentialWakes(ctx); err != nil || len(wakes) != 0 {
			t.Fatalf("agent cancellation scheduled a wake: %v", err)
		}
	})

	t.Run("Should preserve checkpoint visibility and remote scopes", testNativeCheckpointTools)
	t.Run("Should preserve retryable boot rejection for session prompts", func(t *testing.T) {
		t.Parallel()
		err := nativeSessionOrchestrationError(toolspkg.ToolIDSessionPrompt, admission.ErrStarting)
		refusal, ok := errors.AsType[*toolspkg.ToolError](err)
		if !ok || string(refusal.Code) != admission.StartingCode || !refusal.Retryable ||
			refusal.HTTPStatus != http.StatusServiceUnavailable || refusal.Message != admission.ErrStarting.Error() {
			t.Fatalf("native prompt error = %+v", err)
		}
	})

	t.Run("Should return a retryable refusal when the provider does not start", func(t *testing.T) {
		t.Parallel()
		err := nativeSessionOrchestrationError(toolspkg.ToolIDSessionPrompt, &session.ProviderStartError{
			Provider: "codex", Cause: errors.New("initialize timed out"),
		})
		refusal, ok := errors.AsType[*toolspkg.ToolError](err)
		if !ok || string(refusal.Code) != session.ProviderStartFailedCode || !refusal.Retryable ||
			refusal.HTTPStatus != http.StatusConflict || refusal.ProviderError != "initialize timed out" ||
			!strings.Contains(refusal.PublicMessage, "Retry, or select another provider.") {
			t.Fatalf("native prompt error = %+v, want the retryable provider refusal", err)
		}
	})

	t.Run("Should return a retryable rebind timeout from a native session prompt", func(t *testing.T) {
		t.Parallel()
		const secret = "sk-live-0123456789abcdefghijklmnopqrstuv"
		manager := nativeTestSessionManager("ws-native")
		manager.SendPromptFn = func(context.Context, string, session.SendPromptOpts) (session.SendPromptResult, error) {
			return session.SendPromptResult{}, &session.RebindTimeoutError{
				LoadTimeout: context.DeadlineExceeded,
				Fallback:    fmt.Errorf("hosted proxy bind failed: Authorization: Bearer %s", secret),
			}
		}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Config:     compozyconfig.DefaultWithHome(compozyconfig.HomePaths{}),
			Sessions:   manager,
			Workspaces: nativeTestWorkspaceServiceWithRoot(t, t.TempDir()),
		}, nativeApproveAllPolicyInputs())
		_, err := registry.Call(t.Context(), toolspkg.Scope{Operator: true}, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDSessionPrompt,
			Input: json.RawMessage(`{"workspace":"ws-native","session_id":"sess-native","message":"retry",` +
				`"message_id":"msg-native","idempotency_key":"idem-native"}`),
		})
		refusal, ok := errors.AsType[*toolspkg.ToolError](err)
		if !ok || refusal.Code != toolspkg.ErrorCodeSessionRebindTimeout ||
			refusal.HTTPStatus != http.StatusGatewayTimeout || !refusal.Retryable ||
			!strings.Contains(refusal.PublicMessage, "Retry") {
			t.Fatalf("native prompt error = %+v, want retryable rebind timeout", err)
		}
		if !strings.Contains(refusal.ProviderError, "hosted proxy bind failed") ||
			strings.Contains(refusal.ProviderError, secret) {
			t.Fatalf("provider_error = %q, want redacted replay failure", refusal.ProviderError)
		}
	})

	t.Run("Should bound default tool search results with continuation metadata", func(t *testing.T) {
		t.Parallel()
		deps := &daemonNativeToolsDeps{}
		newDaemonNativeRegistry(t, deps, nativeApproveAllPolicyInputs())
		result, err := (&daemonNativeTools{deps: deps}).toolSearch(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDToolSearch, Input: json.RawMessage(`{"query":""}`),
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		var page struct {
			Tools      []json.RawMessage `json:"tools"`
			HasMore    bool              `json:"has_more"`
			NextOffset int               `json:"next_offset"`
			Total      int               `json:"total"`
		}
		if err := json.Unmarshal(result.Structured, &page); err != nil {
			t.Fatal(err)
		}
		if len(page.Tools) != 20 || !page.HasMore || page.NextOffset != len(page.Tools) {
			t.Fatalf(
				"default search returned %d tools, has_more=%v, next_offset=%d",
				len(page.Tools),
				page.HasMore,
				page.NextOffset,
			)
		}
		seen := map[toolspkg.ToolID]bool{}
		offset := 0
		for {
			input, err := json.Marshal(toolSearchInput{Query: "", Offset: offset, Limit: 37})
			if err != nil {
				t.Fatal(err)
			}
			result, err := (&daemonNativeTools{deps: deps}).toolSearch(
				t.Context(),
				toolspkg.Scope{Operator: true},
				toolspkg.CallRequest{ToolID: toolspkg.ToolIDToolSearch, Input: input},
			)
			if err != nil {
				t.Fatal(err)
			}
			var next struct {
				Tools      []toolspkg.ToolView `json:"tools"`
				Total      int                 `json:"total"`
				HasMore    bool                `json:"has_more"`
				NextOffset int                 `json:"next_offset"`
			}
			if err := json.Unmarshal(result.Structured, &next); err != nil {
				t.Fatal(err)
			}
			for _, view := range next.Tools {
				if seen[view.Descriptor.ID] {
					t.Fatalf("duplicate tool %s", view.Descriptor.ID)
				}
				seen[view.Descriptor.ID] = true
			}
			if !next.HasMore {
				if len(seen) != next.Total {
					t.Fatalf("found %d of %d", len(seen), next.Total)
				}
				break
			}
			if next.NextOffset <= offset {
				t.Fatal("offset did not advance")
			}
			offset = next.NextOffset
		}
	})
	t.Run("Should explain invalid monitor fields without creating a monitor or exposing input", func(t *testing.T) {
		t.Parallel()
		service, err := monitorpkg.NewService(t.Context(), nil, &monitorSessionWaker{})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := service.Shutdown(context.WithoutCancel(t.Context())); err != nil {
				t.Error(err)
			}
		})
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Sessions:   nativeTestSessionManager("ws-1"),
			Workspaces: nativeTestWorkspaceServiceWithRoot(t, t.TempDir()),
			Monitors:   func() *monitorpkg.Service { return service },
		}, nativeApproveAllPolicyInputs())
		for _, tc := range []struct{ name, input string }{
			{"Should reject a missing monitor description", `{"kind":"timer","delay_seconds":5,"note":"secret-value"}`},
			{"Should reject an overlong monitor description", `{"kind":"timer","delay_seconds":5,"description":"` + strings.Repeat("secret-value", 20) + `"}`},
		} {
			t.Run(tc.name, func(t *testing.T) {
				_, err := registry.Call(t.Context(), toolspkg.Scope{SessionID: "sess-1", WorkspaceID: "ws-1"},
					toolspkg.CallRequest{ToolID: toolspkg.ToolIDMonitorCreate, Input: json.RawMessage(tc.input)})
				detail, ok := errors.AsType[*toolspkg.ToolError](err)
				if !ok || detail.Operator == nil || !strings.Contains(detail.Operator.Cause, "description") ||
					strings.Contains(detail.Operator.Cause, "secret-value") {
					t.Fatalf("monitor correction = %#v, want safe description guidance", detail)
				}
				encoded, marshalErr := json.Marshal(detail)
				if marshalErr != nil {
					t.Fatal(marshalErr)
				}
				if strings.Contains(string(encoded)+detail.Error(), "secret-value") {
					t.Fatal("native monitor error exposed submitted input")
				}
				if len(service.List("sess-1")) != 0 {
					t.Fatal("invalid input created a monitor")
				}
			})
		}
	})

	t.Run("Should refuse a pull_request monitor that carries another kind's fields", func(t *testing.T) {
		t.Parallel()
		service, err := monitorpkg.NewService(t.Context(), nil, &monitorSessionWaker{})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := service.Shutdown(context.WithoutCancel(t.Context())); err != nil {
				t.Error(err)
			}
		})
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Sessions:   nativeTestSessionManager("ws-1"),
			Workspaces: nativeTestWorkspaceServiceWithRoot(t, t.TempDir()),
			Monitors:   func() *monitorpkg.Service { return service },
		}, nativeApproveAllPolicyInputs())
		_, err = registry.Call(t.Context(), toolspkg.Scope{SessionID: "sess-1", WorkspaceID: "ws-1"},
			toolspkg.CallRequest{ToolID: toolspkg.ToolIDMonitorCreate, Input: json.RawMessage(
				`{"kind":"pull_request","description":"watch my PR","delay_seconds":5}`)})
		detail, ok := errors.AsType[*toolspkg.ToolError](err)
		if !ok || detail.Operator == nil || !strings.Contains(detail.Operator.Cause, "branch") {
			t.Fatalf("monitor correction = %#v", detail)
		}
	})

	t.Run("Should create a browser monitor only for a tab in the caller workspace", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		pages := browser.NewService(&browser.ServiceConfig{
			OpenPage: func(context.Context, headless.Profile) (browser.PageDriver, error) {
				return monitorTestPage{}, nil
			},
		})
		defer func() {
			if err := pages.Shutdown(ctx); err != nil {
				t.Error(err)
			}
		}()
		openTab := func(workspace string) string {
			t.Helper()
			owner := browser.Actor{
				Kind:        browser.ActorHuman,
				ID:          "operator",
				ProfileID:   store.DefaultProfileID,
				WorkspaceID: workspace,
			}
			tab, err := pages.Open(ctx, owner, browser.OpenRequest{Ephemeral: true})
			if err != nil {
				t.Fatal(err)
			}
			return tab.TabID
		}
		local, foreign := openTab("ws-1"), openTab("ws-2")
		service, err := monitorpkg.NewService(ctx, nil, &monitorSessionWaker{}, monitorpkg.WithBrowserSource(pages))
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := service.Shutdown(ctx); err != nil {
				t.Error(err)
			}
		}()
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Sessions:   nativeTestSessionManager("ws-1"),
			Workspaces: nativeTestWorkspaceServiceWithRoot(t, t.TempDir()),
			Monitors:   func() *monitorpkg.Service { return service },
		}, nativeApproveAllPolicyInputs())
		scope := toolspkg.Scope{SessionID: "sess-1", WorkspaceID: "ws-1", ProfileID: store.DefaultProfileID}
		create := func(input string) (toolspkg.ToolResult, error) {
			return registry.Call(ctx, scope, toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDMonitorCreate, Input: json.RawMessage(input),
			})
		}
		const watch = `{"kind":"browser","description":"Watch checkout","tab_id":%q,"until":"http_error","status_min":500}`
		_, err = create(fmt.Sprintf(watch, foreign))
		requireToolCode(t, err, toolspkg.ErrorCode(browser.ErrorCodeTabNotFound))
		_, err = create(
			fmt.Sprintf(
				`{"kind":"terminal","description":"Watch build","terminal_id":"term-0123456789ab","tab_id":%q}`,
				local,
			),
		)
		requireToolCode(t, err, toolspkg.ErrorCodeInvalidInput)
		if len(service.List(scope.SessionID)) != 0 {
			t.Fatal("A rejected request created a monitor.")
		}
		result, err := create(fmt.Sprintf(watch, local))
		if err != nil {
			t.Fatal(err)
		}
		var response struct {
			Monitor monitorpkg.Monitor `json:"monitor"`
		}
		if err := json.Unmarshal(result.Structured, &response); err != nil {
			t.Fatal(err)
		}
		got := response.Monitor
		if got.Kind != monitorpkg.KindBrowser || got.BrowserTabID != local || got.Until != monitorpkg.UntilHTTPError ||
			got.StatusMin != 500 || got.Status != monitorpkg.StatusActive || got.SessionID != scope.SessionID {
			t.Fatalf("Unexpected browser monitor = %+v", got)
		}
	})

	t.Run("Should keep monitor targets local when the workspace access policy is missing", func(t *testing.T) {
		t.Parallel()
		sessions := nativeTestSessionManager("ws-1")
		targets := monitorSessionTargets{sessions: func() any { return sessions }}
		service, err := monitorpkg.NewService(t.Context(), nil, &monitorSessionWaker{},
			monitorpkg.WithSessionTargets(targets))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := service.Shutdown(context.WithoutCancel(t.Context())); err != nil {
				t.Error(err)
			}
		})
		status := sessions.StatusFn
		sessions.StatusFn = func(ctx context.Context, id string) (*session.Info, error) {
			info, err := status(ctx, id)
			if err == nil && id == "sess-other" {
				info.WorkspaceID = "ws-2"
			}
			if err == nil && id == "sess-foreign" {
				info.ProfileID = "profile-other"
			}
			if err == nil && id != "sess-1" {
				info.State = session.StateStarting
			}
			return info, err
		}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Sessions:   sessions,
			Workspaces: nativeTestWorkspaceServiceWithRoot(t, t.TempDir()),
			Monitors:   func() *monitorpkg.Service { return service },
		}, nativeApproveAllPolicyInputs())
		call := func(input string) (toolspkg.ToolResult, error) {
			return registry.Call(t.Context(), toolspkg.Scope{SessionID: "sess-1", WorkspaceID: "ws-1"},
				toolspkg.CallRequest{ToolID: toolspkg.ToolIDMonitorCreate, Input: json.RawMessage(input)})
		}
		for _, tc := range []struct {
			name, target string
			code         toolspkg.ErrorCode
		}{
			{"Should refuse a target in another workspace", "sess-other", toolspkg.ErrorCodeDenied},
			{"Should refuse a target in another profile", "sess-foreign", toolspkg.ErrorCodeDenied},
			{"Should refuse the calling session", "sess-1", toolspkg.ErrorCodeDenied},
		} {
			t.Run(tc.name, func(t *testing.T) {
				_, err := call(`{"kind":"session","description":"wait","target_session_ids":["` + tc.target + `"]}`)
				requireToolCode(t, err, tc.code)
				if len(service.List("sess-1")) != 0 {
					t.Fatal("refused target created a monitor")
				}
			})
		}
		_, err = call(`{"kind":"session","description":"wait","target_session_ids":["sess-1"]}`)
		requireToolReason(t, err, toolspkg.ErrToolDenied, toolspkg.ReasonSelfTargetDenied)
		_, err = call(`{"kind":"timer","description":"wait","delay_seconds":5,"target_session_ids":["sess-foreign"]}`)
		requireToolCode(t, err, toolspkg.ErrorCodeInvalidInput)
		if _, err := call(
			`{"kind":"session","description":"wait","target_session_ids":["sess-2","sess-3"],"until":"any"}`,
		); err != nil {
			t.Fatalf("Call() error = %v", err)
		}
		listed := service.List("sess-1")
		if len(listed) != 1 || listed[0].Kind != monitorpkg.KindSession || listed[0].Until != monitorpkg.UntilAny ||
			!slices.Equal(listed[0].TargetSessionIDs, []string{"sess-2", "sess-3"}) {
			t.Fatalf("monitors = %+v, want the session monitor", listed)
		}
	})

	t.Run("Should read assistant answers without hydrating tool payloads", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db, err := sessiondb.OpenSessionDB(ctx, store.SessionDBOwner{
			SessionID: "sess-answer", WorkspaceID: "ws-1",
		}, filepath.Join(t.TempDir(), "events.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.WithoutCancel(ctx)); err != nil {
				t.Error(err)
			}
		})
		for _, turn := range []string{"turn-older", "turn-newer"} {
			for _, event := range []store.SessionEvent{
				{Type: acp.EventTypeToolResult, Content: `{"tool_call_id":"payload","raw":{"raw_output":"` + strings.Repeat("tool-output", 100000) + `"}}`},
				{Type: acp.EventTypeAgentMessage, Content: `{"text":"Answer ` + turn + `: "}`},
				{Type: acp.EventTypeAgentMessage, Content: `{"text":"café ready"}`},
			} {
				event.TurnID, event.AgentName = turn, "coder"
				if err := db.Record(ctx, event); err != nil {
					t.Fatal(err)
				}
			}
		}
		manager := &nativeSessionPageHealthManager{
			StatusFn: nativeTestSessionManager("ws-1").StatusFn,
			EventsFn: func(ctx context.Context, _ string, query store.EventQuery) ([]store.SessionEvent, error) {
				if query.Type != acp.EventTypeAgentMessage {
					t.Fatalf("answer read did not filter before storage: %#v", query)
				}
				return db.Query(ctx, query)
			},
		}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Sessions: manager, Workspaces: nativeTestWorkspaceServiceWithRoot(t, t.TempDir()),
		}, nativeApproveAllPolicyInputs())
		for _, tc := range []struct {
			name, cursor, turn string
			more               bool
		}{
			{"Should read the newest answer", "", "turn-newer", true},
			{"Should read the previous answer", `,"before_sequence":5`, "turn-older", false},
			{"Should page forward from the beginning", `,"after_sequence":0`, "turn-older", true},
			{"Should page forward to the newest answer", `,"after_sequence":2`, "turn-newer", false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				result, err := registry.Call(ctx, toolspkg.Scope{SessionID: "sess-reader", WorkspaceID: "ws-1"},
					toolspkg.CallRequest{ToolID: toolspkg.ToolIDSessionHistory, Input: json.RawMessage(
						`{"session_id":"sess-answer","type":"agent_message","limit":1` + tc.cursor + `}`)})
				if err != nil {
					t.Fatal(err)
				}
				var payload struct {
					History []struct {
						TurnID string `json:"turn_id"`
						Events []struct {
							Content struct {
								Text string `json:"text"`
							} `json:"content"`
						} `json:"events"`
					} `json:"history"`
					Page nativeSessionPage `json:"page"`
				}
				if err := json.Unmarshal(result.Structured, &payload); err != nil {
					t.Fatal(err)
				}
				if result.Truncated || len(result.Artifacts) != 0 || len(result.Structured) > 4096 ||
					len(payload.History) != 1 || payload.History[0].TurnID != tc.turn ||
					len(payload.History[0].Events) != 2 || payload.Page.HasMore != tc.more {
					t.Fatalf("answer page = %s, want complete inline answer for %s", result.Structured, tc.turn)
				}
				answer := payload.History[0].Events[0].Content.Text + payload.History[0].Events[1].Content.Text
				if answer != "Answer "+tc.turn+": café ready" {
					t.Fatalf("answer = %q", answer)
				}
			})
		}
	})

	bundledSkills := newLoadedNativeSkillRegistry(t)

	t.Run("Should expose the session-bound profile through read-only native tools [UT-073]", func(t *testing.T) {
		t.Parallel()
		const marketingID = "01PROFILEMARKETING000000000"
		sessions := nativeTestSessionManager("ws-native-profile")
		sessions.StatusFn = func(context.Context, string) (*session.Info, error) {
			return &session.Info{
				ID:          "sess-profile",
				ProfileID:   marketingID,
				WorkspaceID: "ws-native-profile",
				State:       session.StateActive,
			}, nil
		}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Profiles: nativeProfileReaderStub{profiles: []profilepkg.WithCounts{
				{
					ID:    store.DefaultProfileID,
					Name:  "default",
					State: profilepkg.StateActive,
				},
				{
					ID: marketingID, Name: "marketing", State: profilepkg.StateActive,
					WorkItems: 3, NeedsSetup: true,
					CredentialRequirements: []profilepkg.CredentialRequirement{{
						Provider: "openai", Slot: "api_key", SourceExtension: "marketing-kit", Missing: true,
					}},
				},
			}},
			Sessions:   sessions,
			Workspaces: nativeTestWorkspaceService(t),
		}, nativeApproveAllPolicyInputs())
		scope := toolspkg.Scope{SessionID: "sess-profile", WorkspaceID: "ws-native-profile", AgentName: "coder"}
		list, err := registry.Call(t.Context(), scope, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDProfileList, Input: json.RawMessage(`{}`),
		})
		if err != nil {
			t.Fatalf("profile list error = %v", err)
		}
		if !bytes.Contains(list.Structured, []byte(`"name":"marketing","state":"active","current":true`)) {
			t.Fatalf("profile list = %s", list.Structured)
		}
		if !bytes.Contains(
			list.Structured,
			[]byte(
				`"credential_requirements":[{"provider":"openai","slot":"api_key","source_extension":"marketing-kit","missing":true}]`,
			),
		) {
			t.Fatalf("profile list credential requirements = %s", list.Structured)
		}
		current, err := registry.Call(t.Context(), scope, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDProfileCurrent, Input: json.RawMessage(`{}`),
		})
		if err != nil {
			t.Fatalf("profile current error = %v", err)
		}
		if !bytes.Contains(current.Structured, []byte(`"profile":"marketing"`)) ||
			!bytes.Contains(current.Structured, []byte(`"source":"session"`)) {
			t.Fatalf("profile current = %s", current.Structured)
		}

		unbound, err := registry.Call(t.Context(), toolspkg.Scope{
			Operator: true, ProfileID: marketingID, WorkspaceID: "ws-native-profile",
		}, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDProfileCurrent, Input: json.RawMessage(`{}`),
		})
		if err != nil {
			t.Fatalf("profile current unbound override error = %v", err)
		}
		if !bytes.Contains(unbound.Structured, []byte(`"profile":"default"`)) ||
			!bytes.Contains(unbound.Structured, []byte(`"source":"default"`)) {
			t.Fatalf("profile current unbound override = %s", unbound.Structured)
		}
	})

	t.Run("Should execute the session orchestration tool chain with scoped typed results", func(t *testing.T) {
		t.Parallel()

		const workspaceID = "ws-orchestration"
		const callerID = "sess-caller"
		const targetID = "sess-target"
		ttl := time.Date(2026, 8, 16, 18, 0, 0, 0, time.UTC)
		var waitRequest session.WaitRequest
		var spawnOpts session.SpawnOpts
		var stopTarget string
		stopVerified := true
		stopRequests, stopWaits := 0, 0
		var approval acp.ApproveRequest
		var canceledTarget string
		base := nativeTestSessionManager(workspaceID)
		base.StatusFn = func(_ context.Context, id string) (*session.Info, error) {
			switch strings.TrimSpace(id) {
			case callerID:
				return &session.Info{
					ID:          callerID,
					ProfileID:   store.DefaultProfileID,
					AgentName:   "creator",
					WorkspaceID: workspaceID,
					State:       session.StateActive,
				}, nil
			case targetID:
				return &session.Info{
					ID:          targetID,
					ProfileID:   store.DefaultProfileID,
					AgentName:   "worker",
					WorkspaceID: workspaceID,
					State:       session.StateActive,
				}, nil
			default:
				return nil, session.ErrSessionNotFound
			}
		}
		base.ApproveFn = func(_ context.Context, id string, req acp.ApproveRequest) (session.ApprovalResult, error) {
			if id != targetID {
				t.Fatalf("ApprovePermission() session = %q, want %q", id, targetID)
			}
			approval = req
			return session.ApprovalResult{Outcome: "applied", RequestID: req.RequestID, Decision: req.Decision}, nil
		}
		base.RequestCompactionFn = func(_ context.Context, id string) (session.CompactionRequestResult, <-chan acp.AgentEvent, error) {
			if id != targetID {
				t.Fatalf("compaction target=%q", id)
			}
			return session.CompactionRequestResult{SessionID: id, PromptID: "compact-1", Command: "compact"}, nil, nil
		}
		base.CancelPromptFn = func(_ context.Context, id string) (session.PromptCancelResult, error) {
			canceledTarget = id
			return session.PromptCancelResult{Outcome: session.PromptCancelOutcomeCanceled, TurnID: "turn-1"}, nil
		}
		manager := &nativeOrchestrationSessionManager{
			StubSessionManager: *base,
			requestStopFn: func(_ context.Context, id string, cause session.StopCause, detail string) error {
				stopTarget = id
				stopRequests++
				if id != targetID || cause != session.CauseUserRequested || !strings.Contains(detail, callerID) {
					t.Fatalf("request stop = %s/%v/%s", id, cause, detail)
				}
				return nil
			},
			awaitStoppedFn: func(_ context.Context, id string) (session.StopOutcome, error) {
				stopWaits++
				if id != targetID {
					t.Fatalf("await stop = %s", id)
				}
				outcome := session.StopOutcome{
					FinalState: session.StateStopped,
					Verified:   stopVerified,
					Escalated:  true,
					Cause:      session.CauseUserRequested,
					Phase:      session.StopPhaseKilled,
					Elapsed:    time.Second,
				}
				if !stopVerified {
					outcome.FinalState = session.StateStopping
					return outcome, session.ErrStopVerificationFailed
				}
				return outcome, nil
			},
			waitFn: func(_ context.Context, req session.WaitRequest) (session.WaitOutcome, error) {
				waitRequest = req
				return session.WaitOutcome{
					Outcome: session.WaitResultStateReached, State: session.BadgeIdle,
					Waited: 25 * time.Millisecond, Revision: 7,
				}, nil
			},
			spawnFn: func(_ context.Context, opts *session.SpawnOpts) (*session.Session, error) {
				spawnOpts = *opts
				return &session.Session{
					ID: "sess-child", AgentName: opts.AgentName, WorkspaceID: workspaceID,
					State: session.StateActive, Type: session.SessionTypeSpawned,
					Lineage: &store.SessionLineage{
						ParentSessionID: callerID, RootSessionID: callerID, SpawnDepth: 1,
						SpawnRole: "worker", TTLExpiresAt: &ttl, NotifyCreator: opts.NotifyCreator,
					},
				}, nil
			},
		}
		var clarifyChoice *int
		clarify := nativeOrchestrationClarifyBroker{answerFn: func(
			_ context.Context,
			scope toolspkg.Scope,
			requestID string,
			request toolspkg.ClarifyAnswerRequest,
		) (toolspkg.ClarifyAnswerResult, error) {
			if scope.SessionID != targetID || scope.WorkspaceID != workspaceID {
				t.Fatalf("clarify answer scope/request = %#v/%q", scope, requestID)
			}
			if requestID == "clr-full" {
				return toolspkg.ClarifyAnswerResult{}, store.ErrSessionInputQueueFull
			}
			if requestID != "clr-1" {
				t.Fatalf("clarify request = %q, want clr-1", requestID)
			}
			clarifyChoice = request.ChoiceIndex
			return toolspkg.ClarifyAnswerResult{
				Outcome: "answered", RequestID: requestID, ResolvedAnswer: "second",
			}, nil
		}}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Sessions: manager, Workspaces: nativeTestWorkspaceService(t),
			Clarify: func() toolspkg.ClarifyBroker { return clarify },
		}, nativeApproveAllPolicyInputs())
		scope := toolspkg.Scope{WorkspaceID: workspaceID, SessionID: callerID, AgentName: "creator"}
		calls := []struct {
			id    toolspkg.ToolID
			input string
			want  string
		}{
			{
				toolspkg.ToolIDSessionWait,
				`{"session_id":"sess-target","until":["idle"],"timeout_ms":120000}`,
				`"outcome":"state-reached"`,
			},
			{
				toolspkg.ToolIDSessionSpawn,
				`{"agent_name":"researcher","provider":"codex","model":"gpt-test","reasoning_effort":"high","speed":"fast","acp_options":[{"id":"context","value_id":"1m"},{"id":"thinking","bool_value":true}],"ttl_seconds":3600,"notify_creator":false}`,
				`"session_id":"sess-child"`,
			},
			{
				toolspkg.ToolIDSessionStop,
				`{"session_id":"sess-target","wait":false,"include_children":true}`,
				`"status":"stopping"`,
			},
			{toolspkg.ToolIDSessionStop, `{"session_id":"sess-target","wait":true}`, `"verified":true`},
			{
				toolspkg.ToolIDSessionApprove,
				`{"session_id":"sess-target","request_id":"perm-1","decision":"allow-once"}`,
				`"outcome":"applied"`,
			},
			{
				toolspkg.ToolIDSessionClarifyAnswer,
				`{"session_id":"sess-target","request_id":"clr-1","choice":2}`,
				`"outcome":"answered"`,
			},
			{toolspkg.ToolIDSessionPromptCancel, `{"session_id":"sess-target"}`, `"turn_id":"turn-1"`},
			{toolspkg.ToolIDSessionCompact, `{"session_id":"sess-target"}`, `"status":"accepted"`},
		}
		for _, call := range calls {
			result, err := registry.Call(t.Context(), scope, toolspkg.CallRequest{
				ToolID: call.id, Input: json.RawMessage(call.input),
			})
			if err != nil {
				t.Fatalf("Registry.Call(%s) error = %v", call.id, err)
			}
			if !bytes.Contains(result.Structured, []byte(call.want)) {
				t.Fatalf("Registry.Call(%s) result = %s, want %s", call.id, result.Structured, call.want)
			}
		}
		if manager.treeTarget != workspaceID+"/"+targetID {
			t.Fatalf("tree target=%q", manager.treeTarget)
		}
		if stopRequests != 2 || stopWaits != 1 {
			t.Fatalf("stop acceptance/wait calls = %d/%d", stopRequests, stopWaits)
		}
		stopVerified = false
		failedStop, stopErr := registry.Call(t.Context(), scope, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDSessionStop, Input: json.RawMessage(`{"session_id":"sess-target","wait":true}`),
		})
		if stopErr != nil {
			t.Fatal(stopErr)
		}
		var failedPayload contract.SessionStopPayload
		if err := json.Unmarshal(failedStop.Structured, &failedPayload); err != nil {
			t.Fatal(err)
		}
		if stopRequests != 3 || stopWaits != 2 {
			t.Fatalf("stop acceptance/wait calls after failed verification = %d/%d", stopRequests, stopWaits)
		}
		if failedPayload.State != session.StateStopping || failedPayload.Verified || !failedPayload.Escalated ||
			failedPayload.Attention != "stop_verification_failed" {
			t.Fatalf("unverified native stop = %#v", failedPayload)
		}
		if waitRequest.SessionID != targetID || waitRequest.Timeout != 2*time.Minute ||
			!slices.Equal(waitRequest.Until, []session.Badge{session.BadgeIdle}) {
			t.Fatalf("WaitForBadge() request = %#v", waitRequest)
		}
		if spawnOpts.ParentSessionID != callerID || spawnOpts.Provider != "codex" ||
			spawnOpts.Model != "gpt-test" || spawnOpts.ReasoningEffort != "high" ||
			spawnOpts.Speed != speedpkg.SpeedFast || len(spawnOpts.ACPOptions) != 2 ||
			spawnOpts.NotifyCreator || !spawnOpts.NotifyCreatorSet {
			t.Fatalf("Spawn() opts = %#v, want runtime overrides and explicit notify_creator=false", spawnOpts)
		}
		if spawnOpts.ACPOptions[0].ID != "context" || spawnOpts.ACPOptions[0].ValueID != "1m" ||
			spawnOpts.ACPOptions[0].BoolValue != nil || spawnOpts.ACPOptions[1].ID != "thinking" ||
			spawnOpts.ACPOptions[1].ValueID != "" || spawnOpts.ACPOptions[1].BoolValue == nil ||
			!*spawnOpts.ACPOptions[1].BoolValue {
			t.Fatalf("Spawn() ACP options = %#v, want typed context and thinking values", spawnOpts.ACPOptions)
		}
		if stopTarget != targetID || approval.RequestID != "perm-1" ||
			approval.ResolvedBy != "agent_session:"+callerID || canceledTarget != targetID {
			t.Fatalf("stop/approve/cancel targets = %q/%#v/%q", stopTarget, approval, canceledTarget)
		}
		if clarifyChoice == nil || *clarifyChoice != 1 {
			t.Fatalf("clarify choice_index = %#v, want zero-based 1", clarifyChoice)
		}
		_, err := registry.Call(t.Context(), scope, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDSessionClarifyAnswer,
			Input:  json.RawMessage(`{"session_id":"sess-target","request_id":"clr-full","choice":2}`),
		})
		refusal, ok := errors.AsType[*toolspkg.ToolError](err)
		if !ok || refusal.Code != toolspkg.ErrorCodeUnavailable || !refusal.Retryable ||
			!slices.Contains(refusal.ReasonCodes, "queue_full") {
			t.Fatalf("full queue clarification error = %#v, want retryable queue_full", err)
		}
	})

	t.Run(
		"Should stop a stopped snapshot with an active resume instead of returning already-stopped",
		func(t *testing.T) {
			t.Parallel()
			for _, tc := range []struct {
				name         string
				activeResume bool
				wait         bool
				wantStatus   string
				wantState    session.State
				wantVerified bool
				wantOrder    []string
			}{
				{
					name:         "active resume with wait true",
					activeResume: true,
					wait:         true,
					wantStatus:   "stopped",
					wantState:    session.StateStopped,
					wantVerified: true,
					wantOrder:    []string{"cancel", "check", "request_stop", "descendants", "await"},
				},
				{
					name:         "active resume with wait false",
					activeResume: true,
					wait:         false,
					wantStatus:   "stopping",
					wantState:    session.StateStopping,
					wantVerified: false,
					wantOrder:    []string{"cancel", "check", "request_stop", "descendants"},
				},
				{
					name:         "stopped without resume and wait true",
					activeResume: false,
					wait:         true,
					wantStatus:   "already-stopped",
					wantState:    session.StateStopped,
					wantVerified: true,
					wantOrder:    []string{"cancel", "check", "descendants"},
				},
				{
					name:         "stopped without resume and wait false",
					activeResume: false,
					wait:         false,
					wantStatus:   "already-stopped",
					wantState:    session.StateStopped,
					wantVerified: true,
					wantOrder:    []string{"cancel", "check", "descendants"},
				},
			} {
				t.Run(tc.name, func(t *testing.T) {
					t.Parallel()
					processes := &nativeProcessPolicyService{supported: true, alive: true}
					info := &session.Info{
						ID: "sess-target", WorkspaceID: "ws-1", ProfileID: store.DefaultProfileID,
						State: session.StateStopped, Type: session.SessionTypeUser,
					}
					var order []string
					var stopCause session.StopCause
					var stopCalls, awaitCalls int
					manager := &nativeOrchestrationSessionManager{
						StatusFn: func(context.Context, string) (*session.Info, error) { return info, nil },
						cancelQuotaWaitsFn: func(_ context.Context, id string) error {
							if id != info.ID {
								t.Errorf("CancelStoppedSessionQuotaWaits id = %q, want %q", id, info.ID)
							}
							order = append(order, "cancel")
							return nil
						},
						hasActiveResumeFn: func(id string) bool {
							if id != info.ID {
								t.Errorf("HasActiveResumeOrLive id = %q, want %q", id, info.ID)
							}
							order = append(order, "check")
							return tc.activeResume
						},
						requestStopFn: func(_ context.Context, id string, cause session.StopCause, _ string) error {
							if id != info.ID {
								t.Errorf("RequestStopWithCause id = %q, want %q", id, info.ID)
							}
							stopCalls++
							stopCause = cause
							order = append(order, "request_stop")
							return nil
						},
						requestDescFn: func(_ context.Context, _, _ string) {
							order = append(order, "descendants")
						},
						awaitStoppedFn: func(_ context.Context, id string) (session.StopOutcome, error) {
							if id != info.ID {
								t.Errorf("AwaitStopped id = %q, want %q", id, info.ID)
							}
							awaitCalls++
							order = append(order, "await")
							return session.StopOutcome{
								Verified: true, FinalState: session.StateStopped, Cause: session.CauseUserRequested,
							}, nil
						},
					}
					registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
						Sessions: manager, Workspaces: nativeTestWorkspaceService(t),
						Processes: func() core.SessionProcessService { return processes },
					}, nativeApproveAllPolicyInputs())
					input, err := json.Marshal(map[string]any{
						"session_id": info.ID, "wait": tc.wait,
						"include_children": true, "processes": "terminate",
					})
					if err != nil {
						t.Fatal(err)
					}
					res, err := registry.Call(
						t.Context(),
						toolspkg.Scope{Operator: true, WorkspaceID: "ws-1"},
						toolspkg.CallRequest{ToolID: toolspkg.ToolIDSessionStop, Input: input},
					)
					if err != nil {
						t.Fatalf("Registry.Call(session_stop) error = %v", err)
					}
					var payload contract.SessionStopPayload
					if err := json.Unmarshal(res.Structured, &payload); err != nil {
						t.Fatal(err)
					}
					if payload.Status != tc.wantStatus || payload.State != tc.wantState ||
						payload.Verified != tc.wantVerified {
						t.Fatalf("payload = %#v, want status=%q state=%q verified=%t",
							payload, tc.wantStatus, tc.wantState, tc.wantVerified)
					}
					if !slices.Equal(order, tc.wantOrder) {
						t.Fatalf("call order = %v, want %v", order, tc.wantOrder)
					}
					if manager.treeCalls != 1 {
						t.Fatalf("RequestStopDescendants calls = %d, want 1", manager.treeCalls)
					}
					if tc.activeResume {
						if stopCalls != 1 || stopCause != session.CauseUserRequested {
							t.Fatalf("RequestStopWithCause = (calls=%d cause=%v), want (1, CauseUserRequested)",
								stopCalls, stopCause)
						}
						if tc.wait {
							if awaitCalls != 1 || processes.alive {
								t.Fatalf("wait=true active resume: awaitCalls=%d alive=%t, want (1, false)",
									awaitCalls, processes.alive)
							}
						} else if awaitCalls != 0 || processes.afterStop == nil {
							t.Fatalf("wait=false active resume: awaitCalls=%d afterStop=%t, want (0, true)",
								awaitCalls, processes.afterStop != nil)
						}
					} else if stopCalls != 0 || awaitCalls != 0 || processes.alive {
						t.Fatalf("stopped without resume: stopCalls=%d awaitCalls=%d alive=%t, want (0, 0, false)",
							stopCalls, awaitCalls, processes.alive)
					}
				})
			}
		},
	)

	t.Run("Should preserve native compaction domain error codes structurally", func(t *testing.T) {
		t.Parallel()
		cases := []struct {
			name  string
			cause error
			code  toolspkg.ErrorCode
		}{
			{"Should expose busy admission", session.ErrPromptInProgress, toolspkg.ErrorCodeSessionBusy},
			{
				"Should expose unsupported capability",
				session.ErrCompactionUnsupported,
				toolspkg.ErrorCodeCompactionUnsupported,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				manager := nativeTestSessionManager("ws-native")
				manager.RequestCompactionFn = func(context.Context, string) (session.CompactionRequestResult, <-chan acp.AgentEvent, error) {
					return session.CompactionRequestResult{}, nil, fmt.Errorf("request rejected: %w", tc.cause)
				}
				registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
					Sessions: manager, Workspaces: nativeTestWorkspaceService(t),
				}, nativeApproveAllPolicyInputs())
				_, err := registry.Call(
					t.Context(),
					toolspkg.Scope{Operator: true, WorkspaceID: "ws-native"},
					toolspkg.CallRequest{
						ToolID: toolspkg.ToolIDSessionCompact,
						Input:  json.RawMessage(`{"session_id":"sess-123"}`),
					},
				)
				toolErr, ok := errors.AsType[*toolspkg.ToolError](err)
				if !ok || toolErr.Code != tc.code || !errors.Is(err, tc.cause) {
					t.Fatalf("error = %#v, want %s wrapping %v", err, tc.code, tc.cause)
				}
				encoded, marshalErr := json.Marshal(toolErr)
				if marshalErr != nil {
					t.Fatal(marshalErr)
				}
				var decoded toolspkg.ToolError
				if decodeErr := json.Unmarshal(encoded, &decoded); decodeErr != nil {
					t.Fatal(decodeErr)
				}
				if decoded.Code != tc.code || decoded.ToolID != toolspkg.ToolIDSessionCompact {
					t.Fatalf("public error = %s", encoded)
				}
			})
		}
	})

	t.Run("Should report a failed stop-first archive as a structured conflict", func(t *testing.T) {
		t.Parallel()

		manager := nativeTestSessionManager("ws-native")
		stopErr := fmt.Errorf(
			"%w: sess-123: %w",
			session.ErrSessionArchiveStopFailed,
			session.ErrStopVerificationFailed,
		)
		manager.ArchiveWithStopFn = func(context.Context, string, string) (*session.Info, error) {
			return nil, stopErr
		}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Sessions: manager, Workspaces: nativeTestWorkspaceService(t),
		}, nativeApproveAllPolicyInputs())
		_, err := registry.Call(
			t.Context(),
			toolspkg.Scope{WorkspaceID: "ws-native", SessionID: "sess-caller", AgentName: "coder"},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSessionArchive,
				Input:  json.RawMessage(`{"session_id":"sess-123","stop":true}`),
			},
		)
		toolErr, ok := errors.AsType[*toolspkg.ToolError](err)
		if !ok || toolErr.Code != toolspkg.ErrorCodeSessionArchiveStopFailed ||
			!errors.Is(err, session.ErrSessionArchiveStopFailed) {
			t.Fatalf("error = %#v, want session_archive_stop_failed wrapping the stop failure", err)
		}
	})

	t.Run("Should restrict native child session mutations to the delegator and operator", func(t *testing.T) {
		t.Parallel()
		const child, parent, workspace = "sess-child", "sess-parent", "ws-native"
		for _, tc := range []struct {
			name  string
			tool  toolspkg.ToolID
			input json.RawMessage
		}{
			{"Should protect stop-first archive", toolspkg.ToolIDSessionArchive,
				json.RawMessage(`{"session_id":"sess-child","stop":true}`)},
			{"Should protect unarchive", toolspkg.ToolIDSessionUnarchive, json.RawMessage(`{"session_id":"sess-child"}`)},
			{"Should protect stop", toolspkg.ToolIDSessionStop, json.RawMessage(`{"session_id":"sess-child","wait":true}`)},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				manager := &nativeOrchestrationSessionManager{StubSessionManager: *nativeTestSessionManager(workspace)}
				status := manager.StatusFn
				manager.StatusFn = func(ctx context.Context, id string) (*session.Info, error) {
					info, err := status(ctx, id)
					if err == nil && id == child {
						info.Lineage = &store.SessionLineage{
							ParentSessionID: parent,
							SpawnRole:       store.SubagentSpawnRole,
						}
					}
					return info, err
				}
				var calls int
				mutate := func(ctx context.Context, _ string, id string) (*session.Info, error) {
					if id != child {
						t.Fatalf("mutation target = %q, want %q", id, child)
					}
					calls++
					return status(ctx, id)
				}
				manager.ArchiveWithStopFn = mutate
				manager.UnarchiveFn = mutate
				manager.requestStopFn = func(ctx context.Context, id string, _ session.StopCause, _ string) error {
					_, err := mutate(ctx, workspace, id)
					return err
				}
				manager.awaitStoppedFn = func(ctx context.Context, id string) (session.StopOutcome, error) {
					if id != child {
						t.Fatalf("stop verification target = %q, want %q", id, child)
					}
					return session.StopOutcome{Verified: true, FinalState: session.StateStopped}, ctx.Err()
				}
				registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
					Sessions: manager, Workspaces: nativeTestWorkspaceService(t),
				}, nativeApproveAllPolicyInputs())
				request := toolspkg.CallRequest{ToolID: tc.tool, Input: tc.input}
				caller := toolspkg.Scope{WorkspaceID: workspace, SessionID: "sess-other", AgentName: "coder"}
				_, err := registry.Call(t.Context(), caller, request)
				if !errors.Is(err, session.ErrSessionNotFound) || calls != 0 {
					t.Fatalf("foreign caller error = %v, mutations = %d", err, calls)
				}
				caller.SessionID = parent
				if _, err := registry.Call(t.Context(), caller, request); err != nil || calls != 1 {
					t.Fatalf("delegator error = %v, mutations = %d", err, calls)
				}
				operator := toolspkg.Scope{WorkspaceID: workspace, Operator: true}
				if _, err := registry.Call(t.Context(), operator, request); err != nil || calls != 2 {
					t.Fatalf("operator error = %v, mutations = %d", err, calls)
				}
			})
		}
	})

	t.Run("Should deny a stop-first archive whose stop would cascade to the caller", func(t *testing.T) {
		t.Parallel()

		manager := nativeTestSessionManager("ws-native")
		status := manager.StatusFn
		// sess-grandchild descends from sess-parent through a subagent and an auto-stop
		// spawn link; sess-continued and sess-forked only name sess-parent as their source.
		lineages := map[string]*store.SessionLineage{
			"sess-grandchild": {ParentSessionID: "sess-child", SpawnRole: store.SubagentSpawnRole},
			"sess-child":      {ParentSessionID: "sess-parent", AutoStopOnParent: true},
			"sess-continued":  {ParentSessionID: "sess-parent", Kind: store.LineageKindContinue},
			"sess-forked":     {ParentSessionID: "sess-parent", Kind: store.LineageKindFork},
			// A corrupt subagent cycle must end the walk, not loop.
			"sess-loop-a": {ParentSessionID: "sess-loop-b", SpawnRole: store.SubagentSpawnRole},
			"sess-loop-b": {ParentSessionID: "sess-loop-a", SpawnRole: store.SubagentSpawnRole},
		}
		manager.StatusFn = func(ctx context.Context, id string) (*session.Info, error) {
			info, err := status(ctx, id)
			if err == nil {
				info.Lineage = lineages[id]
			}
			return info, err
		}
		archived := 0
		manager.ArchiveWithStopFn = func(context.Context, string, string) (*session.Info, error) {
			archived++
			return &session.Info{ID: "sess-other", State: session.StateStopped}, nil
		}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Sessions: manager, Workspaces: nativeTestWorkspaceService(t),
		}, nativeApproveAllPolicyInputs())
		scope := toolspkg.Scope{WorkspaceID: "ws-native", SessionID: "sess-grandchild", AgentName: "coder"}
		_, err := registry.Call(t.Context(), scope, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDSessionArchive,
			Input:  json.RawMessage(`{"session_id":"sess-parent","stop":true}`),
		})
		requireToolReason(t, err, toolspkg.ErrToolDenied, toolspkg.ReasonSelfTargetDenied)
		if _, err := registry.Call(t.Context(), scope, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDSessionArchive,
			Input:  json.RawMessage(`{"session_id":"sess-other","stop":true}`),
		}); err != nil || archived != 1 {
			t.Fatalf("stop-first archive of an unrelated session = %v, calls=%d, want one archive", err, archived)
		}
		// Archiving a continue/fork source never stops the derived caller.
		for _, caller := range []string{"sess-continued", "sess-forked", "sess-loop-a"} {
			derived := toolspkg.Scope{WorkspaceID: "ws-native", SessionID: caller, AgentName: "coder"}
			if _, err := registry.Call(t.Context(), derived, toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSessionArchive,
				Input:  json.RawMessage(`{"session_id":"sess-parent","stop":true}`),
			}); err != nil {
				t.Fatalf("stop-first archive of the source from %s = %v, want allowed", caller, err)
			}
		}
		if archived != 4 {
			t.Fatalf("archive calls = %d, want 4", archived)
		}
	})

	t.Run("Should deny an archive with children whose tree contains the caller", func(t *testing.T) {
		t.Parallel()

		manager := nativeTestSessionManager("ws-native")
		status := manager.StatusFn
		// Adopted children do not stop with their parent, but they are in its tree.
		lineages := map[string]*store.SessionLineage{
			"sess-adopted":   {ParentSessionID: "sess-parent", Kind: store.LineageKindProvenance},
			"sess-continued": {ParentSessionID: "sess-parent", Kind: store.LineageKindContinue},
		}
		manager.StatusFn = func(ctx context.Context, id string) (*session.Info, error) {
			info, err := status(ctx, id)
			if err == nil {
				info.Lineage = lineages[id]
			}
			return info, err
		}
		tree := &nativeTreeSessions{StubSessionManager: manager}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Sessions: tree, Workspaces: nativeTestWorkspaceService(t),
		}, nativeApproveAllPolicyInputs())
		input := json.RawMessage(`{"session_id":"sess-parent","stop":true,"with_children":true}`)
		_, err := registry.Call(t.Context(),
			toolspkg.Scope{WorkspaceID: "ws-native", SessionID: "sess-adopted", AgentName: "coder"},
			toolspkg.CallRequest{ToolID: toolspkg.ToolIDSessionArchive, Input: input},
		)
		requireToolReason(t, err, toolspkg.ErrToolDenied, toolspkg.ReasonSelfTargetDenied)
		if len(tree.calls) != 0 {
			t.Fatalf("archive calls after denial = %v, want none", tree.calls)
		}
		if _, err := registry.Call(t.Context(),
			toolspkg.Scope{WorkspaceID: "ws-native", SessionID: "sess-continued", AgentName: "coder"},
			toolspkg.CallRequest{ToolID: toolspkg.ToolIDSessionArchive, Input: input},
		); err != nil || len(tree.calls) != 1 {
			t.Fatalf("archive from a continued session = %v, calls=%v, want one archive", err, tree.calls)
		}
		if got := tree.calls[0]; !got.Stop || got.RefuseMember != "sess-continued" {
			t.Fatalf("archive options = %#v, want stop and the caller fenced", got)
		}
		// Adoption after the first check is caught by the manager's locked walk.
		tree.err = session.ErrSessionTreeContainsCaller
		_, err = registry.Call(t.Context(),
			toolspkg.Scope{WorkspaceID: "ws-native", SessionID: "sess-continued", AgentName: "coder"},
			toolspkg.CallRequest{ToolID: toolspkg.ToolIDSessionArchive, Input: input},
		)
		requireToolReason(t, err, toolspkg.ErrToolDenied, toolspkg.ReasonSelfTargetDenied)
	})

	t.Run("Should pin and unpin only the selected session in its profile and workspace", func(t *testing.T) {
		t.Parallel()
		manager := &nativeLaterSessionManager{StubSessionManager: *nativeTestSessionManager("ws-native")}
		deps := &daemonNativeToolsDeps{Sessions: manager, Workspaces: nativeTestWorkspaceService(t)}
		registry := newDaemonNativeRegistry(t, deps, nativeApproveAllPolicyInputs())
		scope := toolspkg.Scope{
			SessionID:   "caller",
			WorkspaceID: "ws-native",
			ProfileID:   store.DefaultProfileID,
			AgentName:   "coder",
		}
		req := toolspkg.CallRequest{Input: json.RawMessage(`{"session_id":"main"}`)}
		for _, id := range []toolspkg.ToolID{toolspkg.ToolIDSessionPin, toolspkg.ToolIDSessionUnpin} {
			req.ToolID = id
			if _, err := registry.Call(t.Context(), scope, req); err != nil {
				t.Fatalf("%s: %v", id, err)
			}
		}
		if !slices.Equal(manager.pins, []string{"pin ws-native/main", "unpin ws-native/main"}) {
			t.Fatalf("pin operations = %v", manager.pins)
		}
		manager.err = &store.SessionSupersededError{CurrentMainSessionID: "next"}
		_, err := registry.Call(t.Context(), scope, req)
		if stale, ok := errors.AsType[*toolspkg.ToolError](err); !ok || stale.Code != "session_superseded" ||
			string(stale.RemoteDetails["current_main_session_id"]) != `"next"` {
			t.Fatalf("stale pin = %#v", err)
		}
		manager.err = nil
		native := &daemonNativeTools{deps: deps}
		for _, wrong := range []toolspkg.Scope{
			{WorkspaceID: "other", ProfileID: store.DefaultProfileID},
			{WorkspaceID: "ws-native", ProfileID: "other"},
		} {
			if _, err := native.sessionPin(t.Context(), wrong, req); err == nil || len(manager.pins) != 2 {
				t.Fatalf("pin escaped scope %+v: %v", wrong, err)
			}
		}
	})
	t.Run("Should resolve a User pin in the selected profile", func(t *testing.T) {
		t.Parallel()
		manager := &nativeLaterSessionManager{StubSessionManager: *nativeTestSessionManager("")}
		workspaces := nativeTestWorkspaceService(t)
		workspaces.ResolveUserFn = func(_ context.Context, profile string) (workspacepkg.ResolvedWorkspace, error) {
			if profile != store.DefaultProfileID {
				t.Fatalf("User profile = %q", profile)
			}
			return workspacepkg.ResolvedWorkspace{Scope: workspacepkg.ScopeUser}, nil
		}
		native := &daemonNativeTools{deps: &daemonNativeToolsDeps{Sessions: manager, Workspaces: workspaces}}
		_, err := native.sessionPin(
			t.Context(),
			toolspkg.Scope{ProfileID: store.DefaultProfileID},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSessionPin, Input: json.RawMessage(`{"workspace":"@user","session_id":"main"}`),
			},
		)
		if err != nil || !slices.Equal(manager.pins, []string{"pin /main"}) {
			t.Fatalf("User pin = %v, %v", manager.pins, err)
		}
	})

	t.Run("Should park through session_later and deny parking the caller's own tree", func(t *testing.T) {
		t.Parallel()

		manager := nativeTestSessionManager("ws-native")
		status := manager.StatusFn
		// Any hierarchy child is parked with its parent; continue and fork only name a source.
		lineages := map[string]*store.SessionLineage{
			"sess-child":     {ParentSessionID: "sess-parent", Kind: store.LineageKindProvenance},
			"sess-continued": {ParentSessionID: "sess-parent", Kind: store.LineageKindContinue},
			"sess-forked":    {ParentSessionID: "sess-parent", Kind: store.LineageKindFork},
		}
		manager.StatusFn = func(ctx context.Context, id string) (*session.Info, error) {
			info, err := status(ctx, id)
			if err == nil {
				info.Lineage = lineages[id]
			}
			return info, err
		}
		later := &nativeLaterSessionManager{StubSessionManager: *manager}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Sessions: later, Workspaces: nativeTestWorkspaceService(t),
		}, nativeApproveAllPolicyInputs())
		child := toolspkg.Scope{WorkspaceID: "ws-native", SessionID: "sess-child", AgentName: "coder"}
		_, err := registry.Call(t.Context(), child, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDSessionLater,
			Input:  json.RawMessage(`{"session_id":"sess-parent"}`),
		})
		requireToolReason(t, err, toolspkg.ErrToolDenied, toolspkg.ReasonSelfTargetDenied)
		for _, caller := range []string{"sess-continued", "sess-forked"} {
			derived := toolspkg.Scope{WorkspaceID: "ws-native", SessionID: caller, AgentName: "coder"}
			if _, err := registry.Call(t.Context(), derived, toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSessionLater,
				Input: json.RawMessage(
					`{"session_id":"sess-parent","reason":"after billing","return_at":"2026-11-03T09:00:00Z"}`,
				),
			}); err != nil {
				t.Fatalf("session_later of the source from %s = %v, want allowed", caller, err)
			}
		}
		later.err = store.ErrSessionLaterInstanceMain
		_, err = registry.Call(
			t.Context(),
			toolspkg.Scope{WorkspaceID: "ws-native", SessionID: "sess-other"},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSessionLater,
				Input:  json.RawMessage(`{"session_id":"sess-parent"}`),
			},
		)
		if refusal, ok := errors.AsType[*toolspkg.ToolError](
			err,
		); !ok ||
			refusal.Code != "session_later_instance_main" {
			t.Fatalf("Later(main) = %v", err)
		}
		later.err = fmt.Errorf(
			"%w: sess-parent: %w",
			session.ErrSessionLaterStopFailed,
			session.ErrStopVerificationFailed,
		)
		_, err = registry.Call(
			t.Context(),
			toolspkg.Scope{WorkspaceID: "ws-native", SessionID: "sess-other"},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSessionLater,
				Input:  json.RawMessage(`{"session_id":"sess-parent"}`),
			},
		)
		if toolErr, ok := errors.AsType[*toolspkg.ToolError](err); !ok ||
			toolErr.Code != toolspkg.ErrorCodeSessionLaterStopFailed {
			t.Fatalf("session_later stop failure = %#v, want session_later_stop_failed", err)
		}
		later.err = nil
		want := time.Date(2026, 11, 3, 9, 0, 0, 0, time.UTC)
		if len(later.parked) != 2 || later.parked[0].Reason != "after billing" || later.parked[0].ReturnAt == nil ||
			!later.parked[0].ReturnAt.Equal(want) {
			t.Fatalf("MoveToLater requests = %#v, want two parks with reason and return time", later.parked)
		}
	})

	t.Run("Should enforce caller scope before a native batch preview or acknowledgement", func(t *testing.T) {
		t.Parallel()
		m := &nativeLaterSessionManager{StubSessionManager: *nativeTestSessionManager("ws-native")}
		m.StatusFn = func(_ context.Context, id string) (*session.Info, error) {
			return &session.Info{
				ID:          id,
				ProfileID:   store.DefaultProfileID,
				WorkspaceID: "ws-native",
				State:       session.StateActive,
			}, nil
		}
		registry := newDaemonNativeRegistry(
			t,
			&daemonNativeToolsDeps{Sessions: m, Workspaces: nativeTestWorkspaceService(t)},
			nativeApproveAllPolicyInputs(),
		)
		scope := toolspkg.Scope{WorkspaceID: "ws-native", SessionID: "sess-other", AgentName: "coder"}
		call := func(input string) (toolspkg.ToolResult, error) {
			return registry.Call(
				t.Context(),
				scope,
				toolspkg.CallRequest{ToolID: toolspkg.ToolIDSessionMarkSeenBatch, Input: json.RawMessage(input)},
			)
		}
		_, err := call(`{"all_workspaces":true,"dry_run":true}`)
		requireToolReason(t, err, toolspkg.ErrToolDenied, toolspkg.ReasonWorkspaceAccessDenied)
		if m.targetReads != 0 {
			t.Fatal("read targets before authorization")
		}
		// The dispatcher binds the caller's workspace. It must not conflict with chosen sessions.
		if _, err := call(`{"session_ids":["sess-parent"],"dry_run":true}`); err != nil {
			t.Fatal(err)
		}
		for _, preview := range []bool{true, false} {
			result, err := call(
				fmt.Sprintf(`{"workspace":"ws-native","dry_run":%t,"acknowledge_blockers":true}`, preview),
			)
			if err != nil {
				t.Fatal(err)
			}
			var report contract.SessionMarkSeenBatchResponse
			if err := json.Unmarshal(
				result.Structured,
				&report,
			); err != nil || report.DryRun != preview || report.Acknowledged != 1 || report.Marked != 1 ||
				(len(m.seen) == 0) != preview {
				t.Fatalf("batch report %+v, writes %v, error %v", report, m.seen, err)
			}
		}
	})
	t.Run("Should mark Needs you as seen and keep the refusal code agents branch on", func(t *testing.T) {
		t.Parallel()

		later := &nativeLaterSessionManager{StubSessionManager: *nativeTestSessionManager("ws-native")}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Sessions: later, Workspaces: nativeTestWorkspaceService(t),
		}, nativeApproveAllPolicyInputs())
		scope := toolspkg.Scope{WorkspaceID: "ws-native", SessionID: "sess-other", AgentName: "coder"}
		request := toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDSessionMarkSeen,
			Input:  json.RawMessage(`{"session_id":"sess-parent"}`),
		}
		if _, err := registry.Call(t.Context(), scope, request); err != nil || len(later.seen) != 1 {
			t.Fatalf("session_mark_seen = %v, seen=%v, want one mark", err, later.seen)
		}
		later.err = &session.AttentionRequiresActionError{
			SessionID: "sess-parent", Blocker: session.AttentionBlockerPendingPermission,
		}
		_, err := registry.Call(t.Context(), scope, request)
		if toolErr, ok := errors.AsType[*toolspkg.ToolError](err); !ok ||
			toolErr.Code != toolspkg.ErrorCodeAttentionRequiresAction {
			t.Fatalf("session_mark_seen refusal = %#v, want attention_requires_action", err)
		}
	})

	t.Run("Should deny session orchestration self actions before calling services", func(t *testing.T) {
		t.Parallel()

		manager := &nativeOrchestrationSessionManager{
			StubSessionManager: *nativeTestSessionManager("ws-native"),
			waitFn: func(context.Context, session.WaitRequest) (session.WaitOutcome, error) {
				return session.WaitOutcome{}, errors.New("WaitForBadge() must not run")
			},
			spawnFn: func(context.Context, *session.SpawnOpts) (*session.Session, error) {
				return nil, errors.New("Spawn() must not run")
			},
		}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Sessions: manager, Workspaces: nativeTestWorkspaceService(t),
			Clarify: func() toolspkg.ClarifyBroker { return nativeClarifyBrokerStub{} },
		}, nativeApproveAllPolicyInputs())
		scope := toolspkg.Scope{WorkspaceID: "ws-native", SessionID: "sess-self", AgentName: "coder"}
		cases := []struct {
			id     toolspkg.ToolID
			input  string
			reason toolspkg.ReasonCode
		}{
			{toolspkg.ToolIDSessionWait, `{"session_id":"sess-self"}`, toolspkg.ReasonSelfTargetDenied},
			{toolspkg.ToolIDSessionStop, `{"session_id":"sess-self","wait":true}`, toolspkg.ReasonSelfTargetDenied},
			{toolspkg.ToolIDSessionStop, `{"session_id":"sess-self","wait":false}`, toolspkg.ReasonSelfTargetDenied},
			{toolspkg.ToolIDSessionPromptCancel, `{"session_id":"sess-self"}`, toolspkg.ReasonSelfTargetDenied},
			{
				toolspkg.ToolIDSessionArchive,
				`{"session_id":"sess-self","stop":true}`,
				toolspkg.ReasonSelfTargetDenied,
			},
			{
				toolspkg.ToolIDSessionApprove,
				`{"session_id":"sess-self","request_id":"perm-1","decision":"allow-once"}`,
				toolspkg.ReasonApprovalSelfDenied,
			},
			{
				toolspkg.ToolIDSessionClarifyAnswer,
				`{"session_id":"sess-self","request_id":"clr-1","text":"answer"}`,
				toolspkg.ReasonApprovalSelfDenied,
			},
		}
		for _, testCase := range cases {
			_, err := registry.Call(t.Context(), scope, toolspkg.CallRequest{
				ToolID: testCase.id, Input: json.RawMessage(testCase.input),
			})
			requireToolReason(t, err, toolspkg.ErrToolDenied, testCase.reason)
		}
	})

	t.Run("Should deny every targeted orchestration action across workspaces", func(t *testing.T) {
		t.Parallel()

		base := nativeTestSessionManager("ws-native")
		base.StatusFn = func(_ context.Context, id string) (*session.Info, error) {
			workspaceID := "ws-native"
			if strings.TrimSpace(id) == "sess-foreign" {
				workspaceID = "ws-foreign"
			}
			return &session.Info{
				ID: strings.TrimSpace(id), ProfileID: store.DefaultProfileID,
				AgentName: "coder", WorkspaceID: workspaceID, State: session.StateActive,
			}, nil
		}
		manager := &nativeOrchestrationSessionManager{
			StubSessionManager: *base,
			waitFn: func(context.Context, session.WaitRequest) (session.WaitOutcome, error) {
				return session.WaitOutcome{}, errors.New("WaitForBadge() must not run across workspaces")
			},
			spawnFn: func(context.Context, *session.SpawnOpts) (*session.Session, error) {
				return nil, errors.New("Spawn() is not part of targeted cross-workspace calls")
			},
		}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Sessions: manager, Workspaces: nativeTestWorkspaceService(t),
			Clarify: func() toolspkg.ClarifyBroker { return nativeClarifyBrokerStub{} },
		}, nativeApproveAllPolicyInputs())
		scope := toolspkg.Scope{WorkspaceID: "ws-native", SessionID: "sess-caller", AgentName: "coder"}
		calls := []struct {
			id    toolspkg.ToolID
			input string
		}{
			{toolspkg.ToolIDSessionWait, `{"session_id":"sess-foreign"}`},
			{toolspkg.ToolIDSessionStop, `{"session_id":"sess-foreign","wait":true}`},
			{
				toolspkg.ToolIDSessionApprove,
				`{"session_id":"sess-foreign","request_id":"perm-1","decision":"allow-once"}`,
			},
			{toolspkg.ToolIDSessionClarifyAnswer, `{"session_id":"sess-foreign","request_id":"clr-1","text":"answer"}`},
			{toolspkg.ToolIDSessionPromptCancel, `{"session_id":"sess-foreign"}`},
		}
		for _, call := range calls {
			_, err := registry.Call(t.Context(), scope, toolspkg.CallRequest{
				ToolID: call.id, Input: json.RawMessage(call.input),
			})
			requireToolReason(t, err, toolspkg.ErrToolDenied, toolspkg.ReasonWorkspaceAccessDenied)
		}
	})

	t.Run("Should report wait and spawn unavailable without their domain services", func(t *testing.T) {
		t.Parallel()

		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Sessions: nativeCoreOnlySessionManager{
				SessionManager: nativeTestSessionManager("ws-native"),
			},
			Workspaces: nativeTestWorkspaceService(t),
		}, nativeApproveAllPolicyInputs())
		views, err := registry.DiagnosticProjection(t.Context(), toolspkg.Scope{
			WorkspaceID: "ws-native", SessionID: "sess-caller", AgentName: "coder",
		})
		if err != nil {
			t.Fatalf("DiagnosticProjection() error = %v", err)
		}
		requireNativeToolUnavailableReason(t, views, toolspkg.ToolIDSessionWait)
		requireNativeToolUnavailableReason(t, views, toolspkg.ToolIDSessionSpawn)
		requireNativeToolAvailable(t, views, toolspkg.ToolIDSessionStop)
		requireNativeToolAvailable(t, views, toolspkg.ToolIDSessionPromptCancel)
	})

	t.Run("Should require every session orchestration dependency before advertising tools", func(t *testing.T) {
		t.Parallel()

		manager := &nativeOrchestrationSessionManager{
			StubSessionManager: *nativeTestSessionManager("ws-native"),
			waitFn: func(context.Context, session.WaitRequest) (session.WaitOutcome, error) {
				return session.WaitOutcome{}, errors.New("WaitForBadge() must not run without workspace resolution")
			},
			spawnFn: func(context.Context, *session.SpawnOpts) (*session.Session, error) {
				return nil, errors.New("Spawn() must not run without workspace resolution")
			},
		}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Sessions: manager,
			Clarify:  func() toolspkg.ClarifyBroker { return nativeClarifyBrokerStub{} },
		}, nativeApproveAllPolicyInputs())
		views, err := registry.DiagnosticProjection(t.Context(), toolspkg.Scope{
			WorkspaceID: "ws-native", SessionID: "sess-caller", AgentName: "coder",
		})
		if err != nil {
			t.Fatalf("DiagnosticProjection() error = %v", err)
		}
		for _, id := range []toolspkg.ToolID{
			toolspkg.ToolIDSessionWait,
			toolspkg.ToolIDSessionSpawn,
			toolspkg.ToolIDSessionStop,
			toolspkg.ToolIDSessionApprove,
			toolspkg.ToolIDSessionClarifyAnswer,
			toolspkg.ToolIDSessionPromptCancel,
		} {
			requireNativeToolUnavailableReason(t, views, id)
		}

		clarifyOnlyRegistry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Workspaces: nativeTestWorkspaceService(t),
			Clarify:    func() toolspkg.ClarifyBroker { return nativeClarifyBrokerStub{} },
		}, nativeApproveAllPolicyInputs())
		clarifyOnlyViews, err := clarifyOnlyRegistry.DiagnosticProjection(t.Context(), toolspkg.Scope{
			WorkspaceID: "ws-native", SessionID: "sess-caller", AgentName: "coder",
		})
		if err != nil {
			t.Fatalf("DiagnosticProjection(clarify only) error = %v", err)
		}
		requireNativeToolUnavailableReason(t, clarifyOnlyViews, toolspkg.ToolIDSessionClarifyAnswer)
	})

	t.Run(
		"Should commit a phone notice once with a connected desktop and survive restart [IT-031]",
		func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			path := filepath.Join(t.TempDir(), store.GlobalDatabaseName)
			open := func() *globaldb.GlobalDB {
				db, err := openDaemonTestGlobalDBAtPath(ctx, path)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() {
					if err := db.Close(testutil.Context(t)); err != nil {
						t.Error(err)
					}
				})
				return db
			}
			db := open()
			ws := workspacepkg.Workspace{ID: "ws-native", Name: "Notices", RootDir: t.TempDir()}
			if err := db.InsertWorkspace(ctx, ws); err != nil {
				t.Fatal(err)
			}
			const sid = "sess-native"
			if err := db.RegisterSession(
				ctx,
				&store.SessionInfo{
					ID:            sid,
					ProfileID:     store.DefaultProfileID,
					WorkspaceID:   ws.ID,
					AgentName:     "coder",
					State:         "active",
					RuntimeStatus: store.SessionRuntimeUnbound,
					SessionType:   "user",
				},
			); err != nil {
				t.Fatal(err)
			}
			instance, err := db.Instances().Adopt(ctx, agentinstance.Instance{ProfileID: store.DefaultProfileID,
				WorkspaceID: ws.ID, AgentName: "coder", CreatedByKind: "human", PermissionCeiling: "{}"}, sid, 10)
			if err != nil {
				t.Fatal(err)
			}
			db.SetNoticePolicy(
				func() int { return 1 },
				func(context.Context, string) (*time.Location, error) { return time.UTC, nil },
			)
			now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
			var elapsed atomic.Int64
			manager, err := session.NewManager(
				session.WithHomePaths(apitest.NewTestHomePaths(t)),
				session.WithSessionPromptAdmissionStore(db),
				session.WithAttentionWorkspaceMuteReader(db),
				session.WithSessionCatalog(db),
				session.WithNow(func() time.Time { return now.Add(time.Duration(elapsed.Load())) }),
			)
			if err != nil {
				t.Fatal(err)
			}
			shutdown := sync.OnceValue(func() error { return manager.Shutdown(testutil.Context(t)) })
			defer func() {
				if err := shutdown(); err != nil {
					t.Error(err)
				}
			}()
			_, cancel, err := manager.SubscribeSessionCatalogEvents(ctx, session.CatalogScope{
				ReadScope: store.ReadScope{AllProfiles: true}, AllWorkspaces: true,
			})
			if err != nil {
				t.Fatal(err)
			}
			defer cancel()
			sender := &nativeNotificationSessionManager{StubSessionManager: *nativeTestSessionManager(ws.ID),
				publish: manager.PublishOperatorNotification}
			registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
				Sessions: sender, Workspaces: nativeTestWorkspaceService(t),
			}, nativeApproveAllPolicyInputs())
			for _, want := range []session.NotifyOutcome{session.NotifyOutcomeDelivered, session.NotifyOutcomeHeldDaily} {
				result, err := registry.Call(ctx, toolspkg.Scope{
					WorkspaceID: ws.ID, SessionID: sid, ProfileID: store.DefaultProfileID, AgentName: "coder",
				}, toolspkg.CallRequest{ToolID: toolspkg.ToolIDNotify, Input: json.RawMessage(`{"title":"Review"}`)})
				if err != nil {
					t.Fatal(err)
				}
				var got struct {
					Outcome session.NotifyOutcome `json:"outcome"`
				}
				if err := json.Unmarshal(result.Structured, &got); err != nil || got.Outcome != want {
					t.Fatal(got, err)
				}
				elapsed.Add(int64(session.NotificationRateWindow))
			}
			rows, err := db.NoticeCandidates(ctx)
			if err != nil || len(rows) != 1 || rows[0].Title != "Review" || rows[0].SessionID != sid {
				t.Fatal(rows, err)
			}
			if err := manager.MarkNoticeSeen(ctx, "other", rows[0].ID); err != nil {
				t.Fatal(err)
			}
			if err := shutdown(); err != nil {
				t.Fatal(err)
			}
			input := agentinstance.ReportInput{Kind: "failure", SourceKey: "occ:notice",
				Payload: []byte(`{"reason":"access_denied","detail":"Review access."}`)}
			if _, err := db.DB().ExecContext(ctx, `CREATE TRIGGER fail_notice BEFORE INSERT ON notice_pushes
 BEGIN SELECT RAISE(ABORT, 'interrupt notice'); END`); err != nil {
				t.Fatal(err)
			}
			if _, err := db.InstanceReports().AppendReport(ctx, instance.ID, input); err == nil {
				t.Fatal("The report survived an interrupted write.")
			}
			if err := db.Close(ctx); err != nil {
				t.Fatal(err)
			}
			db = open()
			if _, err := db.DB().ExecContext(ctx, "DROP TRIGGER fail_notice"); err != nil {
				t.Fatal(err)
			}
			report, err := db.InstanceReports().AppendReport(ctx, instance.ID, input)
			if err != nil {
				t.Fatal(err)
			}
			if err := db.Close(ctx); err != nil {
				t.Fatal(err)
			}
			db = open()
			if _, err := db.InstanceReports().AppendReport(ctx, instance.ID, input); err != nil {
				t.Fatal(err)
			}
			rows, err = db.NoticeCandidates(ctx)
			if err != nil || len(rows) != 2 {
				t.Fatal(rows, err)
			}
			id := "report:" + report.ID
			if !slices.ContainsFunc(rows, func(row store.NoticePush) bool { return row.ID == id && row.Urgent }) {
				t.Fatal(rows)
			}
			if err := db.MarkNoticeSeen(ctx, sid, id); err != nil {
				t.Fatal(err)
			}
			rows, err = db.NoticeCandidates(ctx)
			if err != nil || len(rows) != 1 || rows[0].Kind != "direct" {
				t.Fatal(rows, err)
			}
			if err := db.ReplaceAttentionWorkspaceMutes(ctx, store.DefaultProfileID, []string{ws.ID}); err != nil {
				t.Fatal(err)
			}
			if claimed, err := db.ClaimNotices(ctx, rows, "after-mute", now); err != nil || claimed {
				t.Fatal(claimed, err)
			}
			rows, err = db.NoticeCandidates(ctx)
			if err != nil || len(rows) != 1 || !rows[0].Muted {
				t.Fatal(rows, err)
			}
		},
	)

	t.Run("Should notify from the bound session without crossing workspaces", func(t *testing.T) {
		t.Parallel()

		base := nativeTestSessionManager("ws-native")
		manager := &nativeNotificationSessionManager{
			StubSessionManager: *base,
			result:             session.NotifyResult{Outcome: session.NotifyOutcomeDelivered},
		}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Sessions: manager, Workspaces: nativeTestWorkspaceService(t),
		}, nativeApproveAllPolicyInputs())
		input := json.RawMessage(`{"title":"Deps audit done","body":"3 findings"}`)
		result, err := registry.Call(t.Context(), toolspkg.Scope{
			WorkspaceID: "ws-native", SessionID: "sess-native", AgentName: "coder",
		}, toolspkg.CallRequest{ToolID: toolspkg.ToolIDNotify, Input: input})
		if err != nil {
			t.Fatalf("Registry.Call(compozy__notify) error = %v", err)
		}
		if len(manager.requests) != 1 || manager.requests[0].SessionID != "sess-native" ||
			manager.requests[0].WorkspaceID != "ws-native" || manager.requests[0].Title != "Deps audit done" {
			t.Fatalf("PublishOperatorNotification() requests = %#v, want bound session request", manager.requests)
		}
		var payload struct {
			Outcome string `json:"outcome"`
		}
		if err := json.Unmarshal(result.Structured, &payload); err != nil {
			t.Fatalf("json.Unmarshal(compozy__notify result) error = %v", err)
		}
		if payload.Outcome != string(session.NotifyOutcomeDelivered) {
			t.Fatalf("compozy__notify outcome = %q, want delivered", payload.Outcome)
		}

		_, err = registry.Call(t.Context(), toolspkg.Scope{
			WorkspaceID: "ws-foreign", SessionID: "sess-native", AgentName: "coder",
		}, toolspkg.CallRequest{ToolID: toolspkg.ToolIDNotify, Input: input})
		requireToolReason(t, err, toolspkg.ErrToolDenied, toolspkg.ReasonWorkspaceAccessDenied)
		if len(manager.requests) != 1 {
			t.Fatalf("PublishOperatorNotification() requests after denial = %d, want 1", len(manager.requests))
		}
	})

	t.Run(
		"Should allow compozy__notify to escalate a descendant child session and refuse unrelated targets",
		func(t *testing.T) {
			t.Parallel()
			base := nativeTestSessionManager("ws-native")
			sessions := map[string]*session.Info{
				"sess-parent": {ID: "sess-parent", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-native"},
				"sess-child": {
					ID: "sess-child", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-native",
					Lineage: &store.SessionLineage{ParentSessionID: "sess-parent", Kind: store.LineageKindSpawn},
				},
				"sess-triage": {
					ID: "sess-triage", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-native",
					Type:    session.SessionTypeTriage,
					Lineage: &store.SessionLineage{ParentSessionID: "sess-parent", Kind: store.LineageKindSpawn},
				},
				"sess-other": {ID: "sess-other", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-native"},
			}
			base.StatusFn = func(_ context.Context, id string) (*session.Info, error) {
				info, ok := sessions[id]
				if !ok {
					return nil, session.ErrSessionNotFound
				}
				return info, nil
			}
			manager := &nativeNotificationSessionManager{
				StubSessionManager: *base,
				result:             session.NotifyResult{Outcome: session.NotifyOutcomeDelivered},
			}
			registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
				Sessions: manager, Workspaces: nativeTestWorkspaceService(t),
			}, nativeApproveAllPolicyInputs())
			scope := toolspkg.Scope{WorkspaceID: "ws-native", SessionID: "sess-parent", AgentName: "coder"}

			_, err := registry.Call(t.Context(), scope, toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDNotify,
				Input: json.RawMessage(
					`{"title":"Child needs approval","body":"Confirm deploy","target_session_id":"sess-child"}`,
				),
			})
			if err != nil {
				t.Fatalf("Registry.Call(compozy__notify child target) error = %v", err)
			}
			if len(manager.requests) != 1 || manager.requests[0].SessionID != "sess-child" ||
				manager.requests[0].RateLimitSessionID != "sess-parent" {
				t.Fatalf("escalated notify requests = %#v, want child target + parent rate limit", manager.requests)
			}

			for _, badTarget := range []string{"sess-other", "sess-triage"} {
				_, err = registry.Call(t.Context(), scope, toolspkg.CallRequest{
					ToolID: toolspkg.ToolIDNotify,
					Input:  json.RawMessage(`{"title":"Rejected","target_session_id":"` + badTarget + `"}`),
				})
				requireToolCode(t, err, toolspkg.ErrorCodeInvalidInput)
			}

			childScope := toolspkg.Scope{WorkspaceID: "ws-native", SessionID: "sess-child", AgentName: "coder"}
			_, err = registry.Call(t.Context(), childScope, toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDNotify,
				Input:  json.RawMessage(`{"title":"Child direct"}`),
			})
			requireToolCode(t, err, toolspkg.ErrorCodeInvalidInput)
			if len(manager.requests) != 1 {
				t.Fatalf("requests after rejected targets/callers = %d, want 1", len(manager.requests))
			}
		},
	)

	t.Run("Should read a native session prompt attachment path within its workspace", func(t *testing.T) {
		t.Parallel()

		workspaceRoot := t.TempDir()
		prefixedPath := filepath.Join(workspaceRoot, "att_from-path.txt")
		if err := os.WriteFile(prefixedPath, []byte("prefixed path attachment"), 0o600); err != nil {
			t.Fatalf("WriteFile(prefixed path attachment) error = %v", err)
		}

		name, data, err := readNativeAttachmentPath(
			t.Context(),
			[]string{workspaceRoot},
			prefixedPath,
			math.MaxInt64,
		)
		if err != nil {
			t.Fatalf("readNativeAttachmentPath(MaxInt64) error = %v", err)
		}
		if got, want := name, "att_from-path.txt"; got != want {
			t.Fatalf("readNativeAttachmentPath(MaxInt64) name = %q, want %q", got, want)
		}
		if got, want := string(data), "prefixed path attachment"; got != want {
			t.Fatalf("readNativeAttachmentPath(MaxInt64) = %q, want %q", got, want)
		}
	})

	t.Run("Should reject an oversized native session prompt attachment path", func(t *testing.T) {
		t.Parallel()

		workspaceRoot := t.TempDir()
		path := filepath.Join(workspaceRoot, "oversized.txt")
		if err := os.WriteFile(path, []byte("oversized"), 0o600); err != nil {
			t.Fatalf("WriteFile(oversized attachment) error = %v", err)
		}

		_, _, err := readNativeAttachmentPath(t.Context(), []string{workspaceRoot}, path, 3)
		if !errors.Is(err, attachmentspkg.ErrTooLarge) {
			t.Fatalf("readNativeAttachmentPath(oversized) error = %v, want too-large error", err)
		}
	})

	t.Run("Should reject a nonregular native session prompt attachment path", func(t *testing.T) {
		t.Parallel()

		workspaceRoot := t.TempDir()
		_, _, err := readNativeAttachmentPath(
			t.Context(),
			[]string{workspaceRoot},
			workspaceRoot,
			math.MaxInt64,
		)
		if !errors.Is(err, fileutil.ErrDirectory) {
			t.Fatalf("readNativeAttachmentPath(directory) error = %v, want ErrDirectory", err)
		}
	})

	t.Run("Should honor cancellation before reading a native session prompt attachment path", func(t *testing.T) {
		t.Parallel()

		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		_, _, err := readNativeAttachmentPath(ctx, []string{t.TempDir()}, "ignored.txt", math.MaxInt64)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("readNativeAttachmentPath(canceled) error = %v, want context canceled", err)
		}
	})

	t.Run("Should resolve native session prompt attachment paths and scoped ids", func(t *testing.T) {
		t.Parallel()

		cfg := compozyconfig.DefaultWithHome(compozyconfig.HomePaths{})
		workspaceRoot := t.TempDir()
		attachmentStore, err := attachmentspkg.OpenFilesystemAttachmentStore(
			t.Context(),
			attachmentspkg.FilesystemStoreConfig{
				Root:      t.TempDir(),
				Retention: attachmentspkg.AttachmentRetention{MaxCount: 20, MaxBytes: 1 << 20, MaxAge: time.Hour},
				Limits: attachmentspkg.StoreLimits{
					MaxFileBytes: cfg.Session.Attachments.MaxFileBytes,
					AllowedMIME:  cfg.Session.Attachments.AllowedMIME,
				},
			},
		)
		if err != nil {
			t.Fatalf("OpenFilesystemAttachmentStore() error = %v", err)
		}
		path := filepath.Join(workspaceRoot, "from-path.txt")
		if err := os.WriteFile(path, []byte("path attachment"), 0o600); err != nil {
			t.Fatalf("WriteFile(path attachment) error = %v", err)
		}
		prefixedPath := filepath.Join(workspaceRoot, "att_from-path.txt")
		if err := os.WriteFile(prefixedPath, []byte("prefixed path attachment"), 0o600); err != nil {
			t.Fatalf("WriteFile(prefixed path attachment) error = %v", err)
		}
		additionalDir := t.TempDir()
		additionalPath := filepath.Join(additionalDir, "from-additional-dir.txt")
		if err := os.WriteFile(additionalPath, []byte("additional directory attachment"), 0o600); err != nil {
			t.Fatalf("WriteFile(additional directory attachment) error = %v", err)
		}
		stored, err := attachmentStore.Put(t.Context(), attachmentspkg.PutRequest{
			WorkspaceID: "ws-native",
			SessionID:   "sess-native",
			Name:        "stored.txt",
			Data:        []byte("stored attachment"),
		})
		if err != nil {
			t.Fatalf("Put(stored attachment) error = %v", err)
		}

		var submitted session.SendPromptOpts
		manager := nativeTestSessionManager("ws-native")
		manager.SendPromptFn = func(
			_ context.Context,
			_ string,
			opts session.SendPromptOpts,
		) (session.SendPromptResult, error) {
			submitted = opts
			return session.SendPromptResult{Status: "accepted", Delivery: store.SessionInputDeliveryDirect}, nil
		}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Config: cfg, Sessions: manager, SessionAttachments: attachmentStore,
			Workspaces: nativeTestWorkspaceServiceWithRootAndAdditionalDirs(
				t,
				workspaceRoot,
				[]string{additionalDir},
			),
		}, nativeApproveAllPolicyInputs())
		input, err := json.Marshal(map[string]any{
			"workspace": "ws-native", "session_id": "sess-native",
			"message_id": "msg-native", "idempotency_key": "idem-native",
			"attachments": []string{path, prefixedPath, additionalPath, stored.ID},
		})
		if err != nil {
			t.Fatalf("json.Marshal(input) error = %v", err)
		}
		if _, err := registry.Call(t.Context(), toolspkg.Scope{Operator: true}, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDSessionPrompt, Input: input,
		}); err != nil {
			t.Fatalf("Registry.Call(session_prompt attachments) error = %v", err)
		}
		if submitted.Message != "" || len(submitted.Attachments) != 4 {
			t.Fatalf("session_prompt opts = %#v, want attachment-only prompt with four refs", submitted)
		}
		if submitted.Attachments[0].Name != "from-path.txt" ||
			submitted.Attachments[1].Name != "att_from-path.txt" ||
			submitted.Attachments[2].Name != "from-additional-dir.txt" ||
			submitted.Attachments[3].ID != stored.ID {
			t.Fatalf("session_prompt attachments = %#v", submitted.Attachments)
		}
	})

	t.Run("Should reject native session prompt attachment paths outside the workspace", func(t *testing.T) {
		t.Parallel()

		cfg := compozyconfig.DefaultWithHome(compozyconfig.HomePaths{})
		workspaceRoot := t.TempDir()
		attachmentRoot := t.TempDir()
		attachmentStore, err := attachmentspkg.OpenFilesystemAttachmentStore(
			t.Context(),
			attachmentspkg.FilesystemStoreConfig{
				Root:      attachmentRoot,
				Retention: attachmentspkg.AttachmentRetention{MaxCount: 20, MaxBytes: 1 << 20, MaxAge: time.Hour},
				Limits: attachmentspkg.StoreLimits{
					MaxFileBytes: cfg.Session.Attachments.MaxFileBytes,
					AllowedMIME:  cfg.Session.Attachments.AllowedMIME,
				},
			},
		)
		if err != nil {
			t.Fatalf("OpenFilesystemAttachmentStore() error = %v", err)
		}
		outsidePath := filepath.Join(t.TempDir(), "operator-secret.txt")
		if err := os.WriteFile(outsidePath, []byte("must not be uploaded"), 0o600); err != nil {
			t.Fatalf("WriteFile(outside attachment) error = %v", err)
		}

		promptCalls := 0
		manager := nativeTestSessionManager("ws-native")
		manager.SendPromptFn = func(
			context.Context,
			string,
			session.SendPromptOpts,
		) (session.SendPromptResult, error) {
			promptCalls++
			return session.SendPromptResult{}, errors.New("SendPrompt() must not run for a rejected attachment path")
		}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Config:             cfg,
			Sessions:           manager,
			SessionAttachments: attachmentStore,
			Workspaces:         nativeTestWorkspaceServiceWithRoot(t, workspaceRoot),
		}, nativeApproveAllPolicyInputs())
		input, err := json.Marshal(map[string]any{
			"workspace": "ws-native", "session_id": "sess-native",
			"message_id": "msg-native-outside", "idempotency_key": "idem-native-outside",
			"attachments": []string{outsidePath},
		})
		if err != nil {
			t.Fatalf("json.Marshal(input) error = %v", err)
		}

		_, err = registry.Call(t.Context(), toolspkg.Scope{Operator: true}, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDSessionPrompt,
			Input:  input,
		})
		requireToolReason(t, err, toolspkg.ErrToolInvalidInput, toolspkg.ReasonSchemaInvalid)
		if promptCalls != 0 {
			t.Fatalf("SendPrompt() calls = %d, want 0", promptCalls)
		}
		_, statErr := os.Stat(filepath.Join(attachmentRoot, "ws-native", "sess-native"))
		if !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("attachment session directory stat error = %v, want %v", statErr, os.ErrNotExist)
		}
	})

	// IT-010: the real native gateway preserves deprecated tools with structured guidance.
	t.Run("Should execute window manager tools through scoped revisioned state", func(t *testing.T) {
		t.Parallel()

		manager, err := windowmanager.NewService(
			windowmanager.NewMemoryRepository(),
			windowmanager.NewMemoryWorkspaceResolver("workspace-a", "workspace-b"),
			nil,
			windowmanager.DefaultConfig(),
		)
		if err != nil {
			t.Fatalf("windowmanager.NewService() error = %v", err)
		}
		t.Cleanup(func() {
			if err := manager.Close(); err != nil {
				t.Errorf("Manager.Close() error = %v", err)
			}
		})

		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Sessions:       nativeTestSessionManager("workspace-a"),
			WindowManagers: staticWindowManagers{manager: manager},
			Workspaces:     nativeTestWorkspaceService(t),
		}, nativeApproveAllPolicyInputs())
		scope := toolspkg.Scope{
			WorkspaceID: "workspace-a",
			SessionID:   "session-a",
			AgentName:   "agent-a",
		}

		createResult, err := registry.Call(t.Context(), scope, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDDesktopCreate,
			Input: json.RawMessage(
				`{"expected_revision":0,"desktop_id":"desktop-build","name":"Build"}`,
			),
		})
		if err != nil {
			t.Fatalf("Registry.Call(desktop_create) error = %v", err)
		}
		var created windowManagerCommandResult
		if err := json.Unmarshal(createResult.Structured, &created); err != nil {
			t.Fatalf("json.Unmarshal(desktop_create) error = %v", err)
		}
		if created.WorkspaceID != "workspace-a" || created.Revision != 1 || !created.Applied {
			t.Fatalf("desktop_create result = %#v, want applied workspace-a revision 1", created)
		}
		got := created.Changes.DesktopIDs
		want := []windowmanager.DesktopID{"desktop-build"}
		if !slices.Equal(got, want) {
			t.Fatalf("desktop_create changed desktops = %v, want %v", got, want)
		}
		if len(created.Diagnostics) != 0 {
			t.Fatalf("desktop_create diagnostics = %v, want none", created.Diagnostics)
		}

		listResult, err := registry.Call(t.Context(), scope, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDDesktopList,
			Input:  json.RawMessage(`{}`),
		})
		if err != nil {
			t.Fatalf("Registry.Call(desktop_list) error = %v", err)
		}
		var listed windowManagerDesktopsResult
		if err := json.Unmarshal(listResult.Structured, &listed); err != nil {
			t.Fatalf("json.Unmarshal(desktop_list) error = %v", err)
		}
		if listed.WorkspaceID != "workspace-a" || listed.Revision != 1 || len(listed.Desktops) != 2 {
			t.Fatalf("desktop_list result = %#v, want two desktops at workspace-a revision 1", listed)
		}

		_, err = registry.Call(t.Context(), scope, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDLayoutArrange,
			Input:  json.RawMessage(`{"expected_revision":1,"resource_id":"missing"}`),
		})
		requireToolReason(t, err, toolspkg.ErrToolNotFound, toolspkg.ReasonToolUnknown)

		previewResult, err := registry.Call(t.Context(), scope, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDLayoutPreview,
			Input: json.RawMessage(
				`{"expected_revision":1,"command_id":"desktop.update","payload":{"desktop_id":"desktop-build","name":"Renamed"}}`,
			),
		})
		if err != nil {
			t.Fatalf("Registry.Call(layout_preview) error = %v", err)
		}
		var previewed windowManagerPreviewResult
		if err := json.Unmarshal(previewResult.Structured, &previewed); err != nil {
			t.Fatalf("json.Unmarshal(layout_preview) error = %v", err)
		}
		if !previewed.Changed || previewed.Revision != 2 ||
			!slices.Equal(previewed.Changes.DesktopIDs, []windowmanager.DesktopID{"desktop-build"}) {
			t.Fatalf("layout_preview result = %#v, want changed revision 2 for desktop-build", previewed)
		}
		persisted, err := manager.Snapshot(t.Context(), "workspace-a")
		if err != nil {
			t.Fatalf("Manager.Snapshot() error = %v", err)
		}
		if persisted.Revision != 1 || persisted.Desktops[1].Name != "Build" {
			t.Fatalf("persisted snapshot = %#v, want unmodified revision 1", persisted)
		}

		_, unknownErr := registry.Call(
			t.Context(),
			scope,
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDWindowOpen,
				Input: json.RawMessage(
					`{"expected_revision":1,"app":"not-a-registered-app","desktop_id":"desktop-build","route":{"pathname":"/unknown","search":{}}}`,
				),
			},
		)
		if unknownErr == nil || !strings.Contains(unknownErr.Error(), "unregistered window app") {
			t.Fatalf("native unknown app rejection=%v", unknownErr)
		}
		afterRejectedOpen, err := manager.Snapshot(t.Context(), "workspace-a")
		if err != nil || !reflect.DeepEqual(afterRejectedOpen, persisted) {
			t.Fatalf("rejected native open changed snapshot: %+v error=%v", afterRejectedOpen, err)
		}

		openResult, err := registry.Call(t.Context(), scope, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDWindowOpen,
			Input: json.RawMessage(
				`{"expected_revision":1,"window_id":"window-tasks","app":"settings",` +
					`"desktop_id":"desktop-build","route":{"pathname":"/settings","search":{}}}`,
			),
		})
		if err != nil {
			t.Fatalf("Registry.Call(window_open) error = %v", err)
		}
		var opened windowManagerCommandResult
		if err := json.Unmarshal(openResult.Structured, &opened); err != nil {
			t.Fatalf("json.Unmarshal(window_open) error = %v", err)
		}
		if !opened.Applied || opened.Revision != 2 {
			t.Fatalf("window_open result = %#v, want applied revision 2", opened)
		}

		navigateResult, err := registry.Call(t.Context(), scope, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDWindowNavigate,
			Input: json.RawMessage(
				`{"expected_revision":2,"window_id":"window-tasks",` +
					`"route":{"pathname":"/tasks/detail","search":{"task_id":"task-123"}}}`,
			),
		})
		if err != nil {
			t.Fatalf("Registry.Call(window_navigate) error = %v", err)
		}
		var navigated windowManagerCommandResult
		if err := json.Unmarshal(navigateResult.Structured, &navigated); err != nil {
			t.Fatalf("json.Unmarshal(window_navigate) error = %v", err)
		}
		if !navigated.Applied || navigated.Revision != 3 {
			t.Fatalf("window_navigate result = %#v, want applied revision 3", navigated)
		}
		persisted, err = manager.Snapshot(t.Context(), "workspace-a")
		if err != nil {
			t.Fatalf("Manager.Snapshot() after navigate error = %v", err)
		}
		route := persisted.Windows["window-tasks"].Route
		if route.Pathname != "/tasks/detail" || string(route.Search["task_id"]) != `"task-123"` {
			t.Fatalf("persisted route = %#v, want task detail", route)
		}

		secondOpen, err := registry.Call(t.Context(), scope, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDWindowOpen,
			Input: json.RawMessage(
				`{"expected_revision":3,"window_id":"window-second","app":"settings",` +
					`"desktop_id":"desktop-build","route":{"pathname":"/settings/second","search":{}}}`,
			),
		})
		if err != nil {
			t.Fatalf("Registry.Call(window_open second) error = %v", err)
		}
		var secondOpened windowManagerCommandResult
		if err := json.Unmarshal(secondOpen.Structured, &secondOpened); err != nil {
			t.Fatalf("json.Unmarshal(window_open second) error = %v", err)
		}
		if !secondOpened.Applied || secondOpened.Revision != 4 {
			t.Fatalf("window_open second result = %#v", secondOpened)
		}

		groupedResult, err := registry.Call(t.Context(), scope, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDWindowMove,
			Input: json.RawMessage(
				`{"expected_revision":4,"target_window_id":"window-tasks",` +
					`"window_id":"window-second","destination_desktop_id":"desktop-build","placement":"tab"}`,
			),
		})
		if err != nil {
			t.Fatalf("Registry.Call(window_move) error = %v", err)
		}
		var grouped windowManagerCommandResult
		if err := json.Unmarshal(groupedResult.Structured, &grouped); err != nil {
			t.Fatalf("json.Unmarshal(window_move) error = %v", err)
		}
		if !grouped.Applied || grouped.Revision != 5 || len(grouped.Changes.TabIDs) != 1 {
			t.Fatalf("window_move result = %#v", grouped)
		}

		mutations := []struct {
			id      toolspkg.ToolID
			input   string
			command windowmanager.CommandID
		}{
			{
				id: toolspkg.ToolIDWindowActivate, command: windowmanager.CommandWindowTabActivate,
				input: `{"expected_revision":5,"window_id":"window-tasks"}`,
			},
			{
				id: toolspkg.ToolIDWindowReorder, command: windowmanager.CommandWindowTabReorder,
				input: `{"expected_revision":6,"window_id":"window-second","index":0}`,
			},
			{
				id: toolspkg.ToolIDWindowPin, command: windowmanager.CommandWindowPin,
				input: `{"expected_revision":7,"window_id":"window-tasks","pinned":true}`,
			},
			{
				id: toolspkg.ToolIDWindowClose, command: windowmanager.CommandWindowClose,
				input: `{"expected_revision":8,"window_id":"window-second"}`,
			},
			{
				id: toolspkg.ToolIDWindowReopen, command: windowmanager.CommandWindowReopen,
				input: `{"expected_revision":9}`,
			},
		}
		for index, mutation := range mutations {
			t.Run(fmt.Sprintf("Should execute %s", mutation.id), func(t *testing.T) {
				result, callErr := registry.Call(t.Context(), scope, toolspkg.CallRequest{
					ToolID: mutation.id,
					Input:  json.RawMessage(mutation.input),
				})
				if callErr != nil {
					t.Fatalf("Registry.Call(%s) error = %v", mutation.id, callErr)
				}
				var decoded windowManagerCommandResult
				if unmarshalErr := json.Unmarshal(result.Structured, &decoded); unmarshalErr != nil {
					t.Fatalf("json.Unmarshal(%s) error = %v", mutation.id, unmarshalErr)
				}
				if !decoded.Applied || decoded.CommandID != mutation.command ||
					decoded.Revision != windowmanager.Revision(6+index) {
					t.Fatalf("%s result = %#v", mutation.id, decoded)
				}
			})
		}
		persisted, err = manager.Snapshot(t.Context(), "workspace-a")
		if err != nil {
			t.Fatalf("Manager.Snapshot() after tab tools error = %v", err)
		}
		// Only the two task windows: no desktop is ever given a New Tab of its own (#1799).
		if persisted.Revision != 10 || len(persisted.Windows) != 2 || !persisted.Desktops[1].Tabs[0].Pinned {
			t.Fatalf("snapshot after tab tools = %#v", persisted)
		}

		_, err = registry.Call(t.Context(), scope, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDWindowNavigate,
			Input: json.RawMessage(
				`{"expected_revision":3,"window_id":"window-tasks",` +
					`"route":{"pathname":"/tasks","search":[]}}`,
			),
		})
		requireToolReason(t, err, toolspkg.ErrToolInvalidInput, toolspkg.ReasonSchemaInvalid)

		_, err = registry.Call(t.Context(), scope, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDDesktopUpdate,
			Input: json.RawMessage(
				`{"expected_revision":0,"desktop_id":"desktop-build","name":"Stale"}`,
			),
		})
		requireToolReason(t, err, toolspkg.ErrToolConflict, toolspkg.ReasonConflictedID)

		_, err = registry.Call(t.Context(), scope, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDDesktopList,
			Input:  json.RawMessage(`{"workspace":"workspace-b"}`),
		})
		requireToolReason(t, err, toolspkg.ErrToolDenied, toolspkg.ReasonWorkspaceAccessDenied)

		_, err = registry.Call(t.Context(), scope, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDDesktopList,
			Input:  json.RawMessage(`{"unknown":true}`),
		})
		requireToolReason(t, err, toolspkg.ErrToolInvalidInput, toolspkg.ReasonSchemaInvalid)
	})

	t.Run("Should expose complete gated native tab tools and extended schemas", func(t *testing.T) {
		t.Parallel()

		manager, err := windowmanager.NewService(
			windowmanager.NewMemoryRepository(),
			windowmanager.NewMemoryWorkspaceResolver("workspace-a"),
			nil,
			windowmanager.DefaultConfig(),
		)
		if err != nil {
			t.Fatalf("windowmanager.NewService() error = %v", err)
		}
		t.Cleanup(func() {
			if closeErr := manager.Close(); closeErr != nil {
				t.Errorf("Manager.Close() error = %v", closeErr)
			}
		})
		scope := toolspkg.Scope{WorkspaceID: "workspace-a", AgentName: "agent-a"}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			WindowManagers: staticWindowManagers{manager: manager},
			Workspaces:     nativeTestWorkspaceService(t),
		}, nativeApproveAllPolicyInputs())
		views, err := registry.List(t.Context(), scope)
		if err != nil {
			t.Fatalf("Registry.List() error = %v", err)
		}
		byID := make(map[toolspkg.ToolID][]toolspkg.ToolView, len(views))
		for _, view := range views {
			byID[view.Descriptor.ID] = append(byID[view.Descriptor.ID], view)
		}
		newIDs := []toolspkg.ToolID{
			toolspkg.ToolIDWindowReorder,
			toolspkg.ToolIDWindowActivate,
			toolspkg.ToolIDWindowPin,
			toolspkg.ToolIDWindowReopen,
		}
		for _, id := range newIDs {
			t.Run(fmt.Sprintf("Should expose the %s descriptor", id), func(t *testing.T) {
				t.Parallel()
				matches := byID[id]
				if len(matches) != 1 {
					t.Fatalf("registry entries for %q = %d, want 1", id, len(matches))
				}
				descriptor := matches[0].Descriptor
				if !slices.Equal(descriptor.Toolsets, []toolspkg.ToolsetID{toolspkg.ToolsetIDWindowManager}) ||
					len(descriptor.InputSchema) == 0 || descriptor.InputSchemaDigest == "" ||
					len(descriptor.OutputSchema) == 0 || descriptor.OutputSchemaDigest == "" ||
					!slices.Contains(descriptor.Backend.RequiresCapabilities, "window_manager.write") {
					t.Fatalf("descriptor %q = %#v", id, descriptor)
				}
			})
		}

		extendedSchemas := []struct {
			id       toolspkg.ToolID
			property string
		}{
			{id: toolspkg.ToolIDWindowOpen, property: "stack_target_window_id"},
			{id: toolspkg.ToolIDWindowOpen, property: "insert_edge"},
			{id: toolspkg.ToolIDWindowNavigate, property: "mode"},
			{id: toolspkg.ToolIDWindowClose, property: "scope"},
		}
		for _, extended := range extendedSchemas {
			id, property := extended.id, extended.property
			t.Run(fmt.Sprintf("Should expose %s on %s", property, id), func(t *testing.T) {
				t.Parallel()
				matches := byID[id]
				if len(matches) != 1 {
					t.Fatalf("registry entries for %q = %d, want 1", id, len(matches))
				}
				var schema struct {
					Properties map[string]json.RawMessage `json:"properties"`
				}
				if err := json.Unmarshal(matches[0].Descriptor.InputSchema, &schema); err != nil {
					t.Fatalf("json.Unmarshal(%s input schema) error = %v", id, err)
				}
				if _, ok := schema.Properties[property]; !ok {
					t.Fatalf("%s input schema missing %q: %s", id, property, matches[0].Descriptor.InputSchema)
				}
			})
		}

		unavailable := newDaemonNativeRegistry(
			t,
			&daemonNativeToolsDeps{},
			nativeApproveAllPolicyInputs(),
		)
		unavailableViews, err := unavailable.List(t.Context(), scope)
		if err != nil {
			t.Fatalf("unavailable Registry.List() error = %v", err)
		}
		for _, id := range newIDs {
			if slices.ContainsFunc(unavailableViews, func(view toolspkg.ToolView) bool {
				return view.Descriptor.ID == id
			}) {
				t.Fatalf("Registry.List() exposed %q without WindowManager+Workspaces", id)
			}
		}
	})

	t.Run("Should reject layout apply fields absent from its descriptor", func(t *testing.T) {
		t.Parallel()
		var input windowManagerLayoutApplyInput
		err := decodeWindowManagerJSON(
			toolspkg.ToolIDLayoutApply,
			json.RawMessage(`{"expected_revision":0,"document":{},"rebase":{}}`),
			&input,
		)
		requireToolReason(t, err, toolspkg.ErrToolInvalidInput, toolspkg.ReasonSchemaInvalid)
	})

	t.Run("Should decode compatible native moves and reject conflicting targets", func(t *testing.T) {
		t.Parallel()
		cases := []struct {
			name, raw string
			invalid   bool
		}{
			{
				name: "Should accept omitted placement",
				raw:  `{"expected_revision":0,"window_id":"window-a","destination_desktop_id":"desktop-b"}`,
			},
			{
				name: "Should decode structural moves for reducer target validation",
				raw:  `{"expected_revision":0,"window_id":"window-a","destination_desktop_id":"desktop-b","move_group":true,"placement":"right"}`,
			},
			{
				name:    "Should reject two target selectors",
				raw:     `{"expected_revision":0,"window_id":"window-a","destination_desktop_id":"desktop-b","target_window_id":"window-b","target_tab_id":"tab-b"}`,
				invalid: true,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				var input windowManagerWindowMoveInput
				if err := decodeWindowManagerJSON(
					toolspkg.ToolIDWindowMove,
					json.RawMessage(tc.raw),
					&input,
				); err != nil {
					t.Fatal(err)
				}
				if err := input.validate(); (err != nil) != tc.invalid {
					t.Fatalf("validate() = %v, invalid=%t", err, tc.invalid)
				}
			})
		}
	})

	t.Run("Should require approval before destructive window manager commands", func(t *testing.T) {
		t.Parallel()

		manager, err := windowmanager.NewService(
			windowmanager.NewMemoryRepository(),
			windowmanager.NewMemoryWorkspaceResolver("workspace-a"),
			nil,
			windowmanager.DefaultConfig(),
		)
		if err != nil {
			t.Fatalf("windowmanager.NewService() error = %v", err)
		}
		t.Cleanup(func() {
			if err := manager.Close(); err != nil {
				t.Errorf("Manager.Close() error = %v", err)
			}
		})

		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			WindowManagers: staticWindowManagers{manager: manager},
			Workspaces:     nativeTestWorkspaceService(t),
		}, toolspkg.PolicyInputs{
			SystemPermissionMode: toolspkg.PermissionModeApproveReads,
			ApprovalAvailable:    false,
		})
		_, err = registry.Call(
			t.Context(),
			toolspkg.Scope{WorkspaceID: "workspace-a", AgentName: "agent-a"},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDDesktopDelete,
				Input: json.RawMessage(
					`{"expected_revision":0,"desktop_id":"desktop-default"}`,
				),
			},
		)
		if !errors.Is(err, toolspkg.ErrToolApprovalRequired) {
			t.Fatalf("Registry.Call(desktop_delete approve-reads) error = %v, want ErrToolApprovalRequired", err)
		}
		snapshot, err := manager.Snapshot(t.Context(), "workspace-a")
		if err != nil {
			t.Fatalf("Manager.Snapshot() error = %v", err)
		}
		if snapshot.Revision != 0 || len(snapshot.Desktops) != 1 {
			t.Fatalf("snapshot after blocked delete = %#v, want untouched initial state", snapshot)
		}
	})

	t.Run("Should page retained tool results only within the caller workspace", func(t *testing.T) {
		t.Parallel()

		store := openDaemonTestToolArtifactStore(t)
		ref, err := store.Put(t.Context(), workspaceaccess.ScopeTarget("workspace-a", ""), []byte("abcdefgh"))
		if err != nil {
			t.Fatalf("Put() error = %v", err)
		}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			ToolArtifacts: store,
		}, nativeApproveAllPolicyInputs())
		result, err := registry.Call(t.Context(), toolspkg.Scope{WorkspaceID: "workspace-a"}, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDToolArtifactRead,
			Input: json.RawMessage(fmt.Sprintf(
				`{"artifact_uri":%q,"offset":2,"limit":3}`,
				ref.URI,
			)),
		})
		if err != nil {
			t.Fatalf("Call(tool artifact read) error = %v", err)
		}
		var page toolspkg.ToolArtifactPage
		if err := json.Unmarshal(result.Structured, &page); err != nil {
			t.Fatalf("json.Unmarshal(page) error = %v", err)
		}
		if page.Offset != 2 || page.Bytes != 3 || page.NextOffset != 5 || page.EOF {
			t.Fatalf("page = %#v, want bounded middle page", page)
		}
		decoded, err := base64.StdEncoding.DecodeString(page.DataBase64)
		if err != nil {
			t.Fatalf("DecodeString() error = %v", err)
		}
		if got, want := string(decoded), "cde"; got != want {
			t.Fatalf("page bytes = %q, want %q", got, want)
		}

		_, err = registry.Call(t.Context(), toolspkg.Scope{WorkspaceID: "workspace-b"}, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDToolArtifactRead,
			Input:  json.RawMessage(fmt.Sprintf(`{"artifact_uri":%q}`, ref.URI)),
		})
		if !errors.Is(err, toolspkg.ErrToolNotFound) {
			t.Fatalf("Call(foreign workspace) error = %v, want indistinguishable not found", err)
		}

		for _, foreign := range []toolspkg.Scope{{}} {
			_, err := registry.Call(t.Context(), foreign, toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDToolArtifactRead,
				Input:  json.RawMessage(fmt.Sprintf(`{"artifact_uri":%q}`, ref.URI)),
			})
			if !errors.Is(err, toolspkg.ErrToolNotFound) {
				t.Fatalf("foreign scope read = %v, want not found", err)
			}
		}

		_, err = registry.Call(t.Context(), toolspkg.Scope{WorkspaceID: "workspace-a"}, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDToolArtifactRead,
			Input:  json.RawMessage(fmt.Sprintf(`{"artifact_uri":%q,"offset":9}`, ref.URI)),
		})
		toolErr, toolErrMatched := errors.AsType[*toolspkg.ToolError](err)
		if !toolErrMatched || toolErr.Code != toolspkg.ErrorCodeInvalidInput {
			t.Fatalf("Call(offset beyond end) error = %v, want invalid input", err)
		}
	})

	t.Run("Should page retained tool results as complete UTF-8 text", func(t *testing.T) {
		t.Parallel()

		store := openDaemonTestToolArtifactStore(t)
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			ToolArtifacts: store,
		}, nativeApproveAllPolicyInputs())
		retain := func(content []byte) string {
			ref, err := store.Put(t.Context(), workspaceaccess.ScopeTarget("workspace-a", ""), content)
			if err != nil {
				t.Fatalf("Put() error = %v", err)
			}
			return ref.URI
		}
		read := func(ctx context.Context, uri string, offset, limit int64, encoding string) (toolspkg.ToolResult, error) {
			return registry.Call(ctx, toolspkg.Scope{WorkspaceID: "workspace-a"}, toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDToolArtifactRead,
				Input: json.RawMessage(fmt.Sprintf(
					`{"artifact_uri":%q,"offset":%d,"limit":%d,"encoding":%q}`, uri, offset, limit, encoding,
				)),
			})
		}

		content := strings.Repeat("plain é 漢 🙂 <b>&\"\\\n\x01", 12)
		contentURI := retain([]byte(content))
		for _, limit := range []int64{1, 7, 64, toolspkg.MaxToolArtifactPageBytes} {
			var joined strings.Builder
			for eof := false; !eof; {
				offset := int64(joined.Len())
				result, err := read(t.Context(), contentURI, offset, limit, "text")
				if err != nil {
					t.Fatalf("Call(limit %d, offset %d) error = %v", limit, offset, err)
				}
				requireNativeStructuredExcludes(t, result, []byte("data_base64"))
				var page struct {
					Offset     int64           `json:"offset"`
					Bytes      int64           `json:"bytes"`
					TotalBytes int64           `json:"total_bytes"`
					Text       json.RawMessage `json:"text"`
					NextOffset int64           `json:"next_offset"`
					EOF        bool            `json:"eof"`
				}
				if err := json.Unmarshal(result.Structured, &page); err != nil {
					t.Fatalf("json.Unmarshal(page) error = %v", err)
				}
				var text string
				if err := json.Unmarshal(page.Text, &text); err != nil {
					t.Fatalf("json.Unmarshal(text) error = %v", err)
				}
				next := offset + int64(len(text))
				if text == "" || page.Offset != offset || page.Bytes != int64(len(text)) || page.NextOffset != next ||
					page.TotalBytes != int64(len(content)) || page.EOF != (next == page.TotalBytes) {
					t.Fatalf("page at offset %d with limit %d = %s", offset, limit, result.Structured)
				}
				// A text page must not need a larger result budget than the base64 page of the same limit.
				encoded, budget := len(page.Text)-len(`""`), base64.StdEncoding.EncodedLen(int(max(limit, 4)))
				if encoded > budget {
					t.Fatalf("text page = %d JSON bytes, want at most %d", encoded, budget)
				}
				joined.WriteString(text)
				eof = page.EOF
			}
			if joined.String() != content {
				t.Fatalf("joined text pages with limit %d = %q, want %q", limit, joined.String(), content)
			}
		}

		end, err := read(t.Context(), contentURI, int64(len(content)), 16, "text")
		if err != nil {
			t.Fatalf("Call(end offset) error = %v", err)
		}
		requireNativeStructuredContains(t, end, []byte(`"text":""`))
		requireNativeStructuredContains(t, end, []byte(`"eof":true`))

		for _, testCase := range []struct {
			name     string
			uri      string
			offset   int64
			encoding string
		}{
			{name: "Should reject binary data", uri: retain([]byte{0xff, 0xd8, 0xff, 0xe0}), encoding: "text"},
			{name: "Should reject an offset inside a character", uri: retain([]byte("é")), offset: 1, encoding: "text"},
			{name: "Should reject an unknown encoding", uri: contentURI, encoding: "hex"},
		} {
			t.Run(testCase.name, func(t *testing.T) {
				t.Parallel()

				_, err := read(t.Context(), testCase.uri, testCase.offset, 16, testCase.encoding)
				toolErr, matched := errors.AsType[*toolspkg.ToolError](err)
				if !matched || toolErr.Code != toolspkg.ErrorCodeInvalidInput {
					t.Fatalf("Call() error = %v, want invalid input", err)
				}
				// The schema check reports the accepted values in the operator cause, not in the message.
				guidance := toolErr.Message
				if toolErr.Operator != nil {
					guidance += " " + toolErr.Operator.Cause
				}
				if !strings.Contains(guidance, "base64") {
					t.Fatalf("Call() guidance = %q, want the base64 encoding", guidance)
				}
			})
		}
	})

	t.Run("Should project clarification after its boot-scoped broker becomes available", func(t *testing.T) {
		t.Parallel()

		var broker toolspkg.ClarifyBroker
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Clarify:  func() toolspkg.ClarifyBroker { return broker },
			Sessions: nativeTestSessionManager("ws-clarify"),
		}, nativeApproveAllPolicyInputs())
		scope := toolspkg.Scope{SessionID: "session-clarify", WorkspaceID: "ws-clarify", AgentName: "general"}

		views, err := registry.List(t.Context(), scope)
		if err != nil {
			t.Fatalf("List(before clarify broker) error = %v", err)
		}
		if slices.ContainsFunc(views, func(view toolspkg.ToolView) bool {
			return view.Descriptor.ID == toolspkg.ToolIDClarify
		}) {
			t.Fatal("List(before clarify broker) exposed compozy__clarify")
		}

		broker = nativeClarifyBrokerStub{}
		views, err = registry.List(t.Context(), scope)
		if err != nil {
			t.Fatalf("List(after clarify broker) error = %v", err)
		}
		if !slices.ContainsFunc(views, func(view toolspkg.ToolView) bool {
			return view.Descriptor.ID == toolspkg.ToolIDClarify
		}) {
			t.Fatal("List(after clarify broker) missing compozy__clarify")
		}

		result, err := registry.Call(t.Context(), scope, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDClarify,
			Input:  json.RawMessage(`{"question":"Deploy?","choices":["Staging","Production"]}`),
		})
		if err != nil {
			t.Fatalf("Call(compozy__clarify) error = %v", err)
		}
		requireNativeStructuredContains(t, result, []byte(`"choice":0`))
	})

	t.Run("Should dispatch skill catalog tools through the real skill registry", func(t *testing.T) {
		t.Parallel()

		skillRegistry := bundledSkills
		homePaths, err := compozyconfig.ResolveHomePathsFrom(filepath.Join(t.TempDir(), compozyconfig.DirName))
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Skills:    skillRegistry,
			HomePaths: homePaths,
		}, nativeApproveAllPolicyInputs())

		listResult, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{ToolID: toolspkg.ToolIDSkillList},
		)
		if err != nil {
			t.Fatalf("Registry.Call(skill_list) error = %v; cause = %v", err, errors.Unwrap(err))
		}
		requireNativeStructuredContains(t, listResult, []byte(`"compozy"`))
		requireNativeStructuredContains(t, listResult, []byte(`"origin":""`))

		searchResult, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSkillSearch,
				Input:  json.RawMessage(`{"query":"sessions"}`),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(skill_search) error = %v", err)
		}
		requireNativeStructuredContains(t, searchResult, []byte(`"compozy"`))
		requireNativeStructuredContains(t, searchResult, []byte(`"origin":""`))

		for _, catalog := range []struct {
			id      toolspkg.ToolID
			compact toolspkg.ToolResult
			input   string
		}{
			{toolspkg.ToolIDSkillList, listResult, `{"result_view":"full"}`},
			{toolspkg.ToolIDSkillSearch, searchResult, `{"query":"sessions","result_view":"full"}`},
		} {
			if bytes.Contains(catalog.compact.Structured, []byte(`"diagnostics"`)) {
				t.Fatalf("%s compact includes healthy diagnostic internals: %s", catalog.id, catalog.compact.Structured)
			}
			full, callErr := registry.Call(t.Context(), toolspkg.Scope{Operator: true}, toolspkg.CallRequest{
				ToolID: catalog.id,
				Input:  json.RawMessage(catalog.input),
			})
			if callErr != nil {
				t.Fatal(callErr)
			}
			requireNativeStructuredContains(t, full, []byte(`"diagnostics"`))
			requireNativeStructuredContains(t, full, []byte(`"verification_status":"passed"`))
		}

		artifactStore := openDaemonTestToolArtifactStore(t)
		workspaceResolver := nativeTestWorkspaceService(t)
		const reducedBudget = 32 << 10
		sessions := &nativeSessionAgentManager{
			StubSessionManager: *nativeTestSessionManager("ws-skills"),
			agent:              testPromptAgent("Read the requested skill resource."),
		}
		boundedRegistry := newDaemonNativeRegistryWithPolicyResolverAndWorkspaceAccess(t, &daemonNativeToolsDeps{
			Skills: skillRegistry, HomePaths: homePaths, ToolArtifacts: artifactStore, Sessions: sessions,
			Workspaces: workspaceResolver, WorkspaceResolver: workspaceResolver,
		}, toolspkg.NewStaticPolicyInputResolver(nativeApproveAllPolicyInputs()), nil,
			toolspkg.WithDefaultMaxResultBytes(reducedBudget),
			toolspkg.WithResultProcessor(toolspkg.NewResultProcessor(reducedBudget, artifactStore)),
		)
		for _, target := range []struct {
			name        string
			registry    *toolspkg.RuntimeRegistry
			scope       toolspkg.Scope
			wantOffload bool
		}{
			{name: "Should read references with the default result budget", registry: registry, scope: toolspkg.Scope{Operator: true}},
			{name: "Should recover references through workspace-scoped result pages", registry: boundedRegistry, scope: toolspkg.Scope{WorkspaceID: "ws-skills", SessionID: "sess-skills", AgentName: "coder"}, wantOffload: true},
		} {
			t.Run(target.name, func(t *testing.T) {
				type resourceExpectation struct {
					path        string
					wantOffload bool
				}
				references := []resourceExpectation{
					{path: "references/loops.md", wantOffload: true},
					{path: "references/configuration.md", wantOffload: true},
					{path: "references/tools-and-skills.md"},
					{path: "references/native-tools.md"},
					{path: "references/runtime-operations.md"},
				}
				for _, reference := range references {
					t.Run("Should read the complete "+reference.path+" resource", func(t *testing.T) {
						resource := reference.path
						input, err := json.Marshal(map[string]string{"name": "compozy", "file": resource})
						if err != nil {
							t.Fatal(err)
						}
						viewResult, err := target.registry.Call(
							t.Context(),
							target.scope,
							toolspkg.CallRequest{
								ToolID: toolspkg.ToolIDSkillView,
								Input:  input,
							},
						)
						if err != nil {
							t.Fatalf("Registry.Call(skill_view) error = %v", err)
						}
						wantTruncated := reference.wantOffload && target.wantOffload
						if viewResult.Truncated != wantTruncated {
							t.Fatalf(
								"skill_view(%s) truncated = %t, want %t",
								resource,
								viewResult.Truncated,
								wantTruncated,
							)
						}
						if viewResult.Truncated {
							viewResult = readNativeRetainedResult(t, target.registry, target.scope, viewResult)
						}
						skill, ok := skillRegistry.Get("compozy")
						if !ok {
							t.Fatal("Registry.Get(compozy) found = false, want true")
						}
						expectedContent, err := skillRegistry.LoadResource(t.Context(), skill, resource)
						if err != nil {
							t.Fatalf("Registry.LoadResource(%s) error = %v", resource, err)
						}
						var viewPayload struct {
							Content string `json:"content"`
						}
						if err := json.Unmarshal(viewResult.Structured, &viewPayload); err != nil {
							t.Fatalf("json.Unmarshal(skill_view) error = %v", err)
						}
						if viewPayload.Content != expectedContent || len(viewResult.Content) != 1 ||
							viewResult.Content[0].Text != "Skill content" {
							t.Fatalf(
								"skill_view(%s) resource mismatch: expected=%d structured=%d text_blocks=%d truncated=%t artifacts=%d redactions=%v",
								resource,
								len(expectedContent),
								len(viewPayload.Content),
								len(viewResult.Content),
								viewResult.Truncated,
								len(viewResult.Artifacts),
								viewResult.Redactions,
							)
						}
						if len(viewResult.Redactions) != 0 {
							t.Fatalf("skill_view(%s) altered verified content: %v", resource, viewResult.Redactions)
						}
						encodedContent, err := json.Marshal(expectedContent)
						if err != nil {
							t.Fatal(err)
						}
						if viewResult.Bytes > int64(len(encodedContent)+(16<<10)) {
							t.Fatalf(
								"skill_view(%s) envelope = %d bytes for %d encoded document bytes",
								resource,
								viewResult.Bytes,
								len(encodedContent),
							)
						}
						t.Logf(
							"%s: full structured bytes=%d, display redactions=%d",
							resource,
							len(viewPayload.Content),
							len(viewResult.Redactions),
						)
						requireNativeStructuredContains(t, viewResult, []byte(`"origin":""`))
						requireNativeStructuredContains(t, viewResult, []byte(`"exposures":[]`))
					})
				}
			})
		}
	})

	t.Run("Should read the outline and each section of a skill resource", func(t *testing.T) {
		t.Parallel()

		homePaths, err := compozyconfig.ResolveHomePathsFrom(filepath.Join(t.TempDir(), compozyconfig.DirName))
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Skills:    bundledSkills,
			HomePaths: homePaths,
		}, nativeApproveAllPolicyInputs())
		const resource = "references/native-tools-subagents.md"
		skill, ok := bundledSkills.Get("compozy")
		if !ok {
			t.Fatal("bundled compozy skill is missing")
		}
		document, err := bundledSkills.LoadResource(t.Context(), skill, resource)
		if err != nil {
			t.Fatal(err)
		}
		view, err := registry.Get(t.Context(), toolspkg.Scope{Operator: true}, toolspkg.ToolIDSkillView)
		if err != nil {
			t.Fatalf("Registry.Get(skill_view) error = %v", err)
		}
		type skillViewPart struct {
			Content *string        `json:"content"`
			Outline []skillHeading `json:"outline"`
		}
		read := func(input map[string]any) skillViewPart {
			t.Helper()
			input["name"], input["file"] = "compozy", resource
			raw, err := json.Marshal(input)
			if err != nil {
				t.Fatal(err)
			}
			result, err := registry.Call(t.Context(), toolspkg.Scope{Operator: true}, toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSkillView, Input: raw,
			})
			if err != nil {
				t.Fatalf("Registry.Call(skill_view, %s) error = %v", raw, err)
			}
			requireNativeOutputSchemaAccepts(t, view.Descriptor, result.Structured)
			var part skillViewPart
			if err := json.Unmarshal(result.Structured, &part); err != nil {
				t.Fatal(err)
			}
			return part
		}

		outline := read(map[string]any{"outline": true})
		if outline.Content != nil {
			t.Fatal("skill_view outline returned the document text")
		}
		if len(outline.Outline) < 2 || outline.Outline[0].Bytes != len(document) {
			t.Fatalf("skill_view outline = %#v, want the title with %d bytes first", outline.Outline, len(document))
		}
		for _, heading := range outline.Outline {
			section := read(map[string]any{"section": strings.ToUpper(heading.Heading)})
			if section.Content == nil || len(*section.Content) != heading.Bytes ||
				!strings.HasPrefix(*section.Content, strings.Repeat("#", heading.Level)+" "+heading.Heading) ||
				!strings.Contains(document, *section.Content) {
				t.Fatalf("skill_view section %q does not match the document", heading.Heading)
			}
		}
	})

	t.Run("Should read a bundled skill resource in a User session without a workspace lookup", func(t *testing.T) {
		t.Parallel()
		skillRegistry := newLoadedNativeSkillRegistry(t)
		skill, ok := skillRegistry.Get("compozy")
		if !ok {
			t.Fatal("bundled compozy skill is missing")
		}
		if err := skillRegistry.ApplyResourceRecords(t.Context(), 1, []resources.Record[skills.SkillResourceSpec]{{
			Kind: skills.SkillResourceKind, ID: "bundled:compozy",
			Scope: resources.ResourceScope{Kind: resources.ResourceScopeKindUser},
			Spec:  skills.SkillToResourceSpec(skill),
		}}); err != nil {
			t.Fatal(err)
		}
		home := testHomePaths(t)
		sessions := &nativeSessionAgentManager{
			StatusFn: func(_ context.Context, id string) (*session.Info, error) {
				return &session.Info{
					ID: id, ProfileID: store.DefaultProfileID, AgentName: "coder",
					State: session.StateActive, EffectivePermissions: string(workspaceaccess.ModeApproveReads),
				}, nil
			},
			agent: testPromptAgent("Read the bundled skill resource."),
		}
		facts, err := newWorkspaceAccessModeSource(sessions)
		if err != nil {
			t.Fatal(err)
		}
		policy, err := workspaceaccess.New(workspaceaccess.Deps{
			Facts: facts, Consent: newWorkspaceAccessConsentCache(),
			Audit: nativeSessionTargetAuditStub{}, Log: slog.New(slog.DiscardHandler),
		})
		if err != nil {
			t.Fatal(err)
		}
		artifactStore := openDaemonTestToolArtifactStore(t)
		registry := newDaemonNativeRegistryWithPolicyResolverAndWorkspaceAccess(
			t,
			&daemonNativeToolsDeps{
				Skills: skillRegistry, HomePaths: home, Sessions: sessions,
				SkillExposures: openDaemonTestGlobalDB(t), ToolArtifacts: artifactStore,
			},
			toolspkg.NewStaticPolicyInputResolver(nativeApproveAllPolicyInputs()),
			policy,
			toolspkg.WithResultProcessor(
				toolspkg.NewResultProcessor(32<<10, artifactStore),
			),
		)
		for _, tc := range []struct{ name, input, resource string }{
			{"Should infer User scope from the session", `{"name":"compozy","file":"references/tools-and-skills.md"}`, "references/tools-and-skills.md"},
			{"Should accept the explicit User selector", `{"name":"compozy","file":"references/tools-and-skills.md","workspace":"@user"}`, "references/tools-and-skills.md"},
			{"Should recover an oversized User resource through artifact pages", `{"name":"compozy","file":"references/loops.md"}`, "references/loops.md"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				input := json.RawMessage(tc.input)
				result, err := registry.Call(t.Context(), toolspkg.Scope{
					SessionID: "sess-user", AgentName: "coder", ProfileID: store.DefaultProfileID,
				}, toolspkg.CallRequest{
					ToolID: toolspkg.ToolIDSkillView,
					Input:  input,
				})
				if err != nil {
					t.Fatalf("Registry.Call(skill_view) error = %v", err)
				}
				if tc.resource == "references/loops.md" && !result.Truncated {
					t.Fatal("large User resource was not offloaded")
				}
				if result.Truncated {
					if len(result.Artifacts) != 1 {
						t.Fatal("large User resource was not offloaded with one artifact")
					}
					artifactURI := result.Artifacts[0].URI
					result = readNativeRetainedResult(
						t,
						registry,
						toolspkg.Scope{SessionID: "sess-user", AgentName: "coder", ProfileID: store.DefaultProfileID},
						result,
					)
					for _, foreign := range []toolspkg.Scope{{WorkspaceID: "workspace-a", ProfileID: store.DefaultProfileID}, {ProfileID: "profile-other"}} {
						_, err := registry.Call(
							t.Context(),
							foreign,
							toolspkg.CallRequest{
								ToolID: toolspkg.ToolIDToolArtifactRead,
								Input:  json.RawMessage(fmt.Sprintf(`{"artifact_uri":%q}`, artifactURI)),
							},
						)
						if !errors.Is(err, toolspkg.ErrToolNotFound) {
							t.Fatalf("foreign artifact read error = %v, want not found", err)
						}
					}
				}
				content, err := skillRegistry.LoadResource(t.Context(), skill, tc.resource)
				if err != nil {
					t.Fatal(err)
				}
				var payload struct {
					Content string `json:"content"`
				}
				if err := json.Unmarshal(result.Structured, &payload); err != nil {
					t.Fatal(err)
				}
				if payload.Content != content {
					t.Fatal("skill_view did not return the complete bundled resource")
				}
				requireNativeStructuredContains(t, result, []byte(`"owner_scope":"user"`))
				requireNativeStructuredContains(t, result, []byte(`"exposures":[]`))
			})
		}
	})

	t.Run("Should classify unavailable agent skill catalogs without backend failures", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name       string
			definition string
			wantCode   toolspkg.ErrorCode
			wantCause  error
			wantReason toolspkg.ReasonCode
		}{
			{name: "Should report a missing authored agent as unavailable", wantCode: toolspkg.ErrorCodeUnavailable, wantCause: skills.ErrAgentNotFound, wantReason: toolspkg.ReasonDependencyMissing},
			{name: "Should report an invalid authored agent as invalid input", definition: "---\nname: [invalid\n---\n", wantCode: toolspkg.ErrorCodeInvalidInput, wantCause: skills.ErrAgentLocalInvalid, wantReason: toolspkg.ReasonSchemaInvalid},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				agentsDir := t.TempDir()
				agentPath := filepath.Join(agentsDir, "fixture-agent", "AGENT.md")
				if tc.definition != "" {
					if err := os.MkdirAll(filepath.Dir(agentPath), 0o755); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(agentPath, []byte(tc.definition), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				skillRegistry := skills.NewRegistry(
					skills.RegistryConfig{BundledFS: skillbundled.FS(), GlobalAgentsDir: agentsDir},
				)
				if err := skillRegistry.LoadAll(t.Context()); err != nil {
					t.Fatal(err)
				}
				manager := &nativeSessionAgentManager{
					StubSessionManager: *nativeTestSessionManager("ws-fixture"),
					agent:              compozyconfig.AgentDef{Name: "fixture-agent", SourcePath: agentPath},
				}
				workspaceResolver := nativeTestWorkspaceService(t)
				workspaceResolver.ResolveForProfileFn = func(context.Context, string, string) (workspacepkg.ResolvedWorkspace, error) {
					resolved := workspacepkg.ResolvedWorkspace{
						ID: "ws-fixture", RootDir: agentsDir,
					}
					if tc.definition != "" {
						if _, err := compozyconfig.LoadAgentDefFile(agentPath); err != nil {
							resolved.AgentDiagnostics = []workspacepkg.AgentDiagnostic{
								{Name: "fixture-agent", Path: agentPath, Message: err.Error()},
							}
						}
					}
					return resolved, nil
				}
				registry := newDaemonNativeRegistry(
					t,
					&daemonNativeToolsDeps{
						Skills:            skillRegistry,
						Sessions:          manager,
						WorkspaceResolver: workspaceResolver,
						Workspaces:        workspaceResolver,
					},
					nativeApproveAllPolicyInputs(),
				)
				_, err := registry.Call(
					t.Context(),
					toolspkg.Scope{
						Operator:    true,
						WorkspaceID: "ws-fixture",
						SessionID:   "sess-fixture",
						AgentName:   "fixture-agent",
					},
					toolspkg.CallRequest{
						ToolID: toolspkg.ToolIDSkillView, Input: json.RawMessage(`{"name":"compozy"}`),
					},
				)
				toolErr, ok := errors.AsType[*toolspkg.ToolError](err)
				if !ok || toolErr.Code != tc.wantCode || !errors.Is(err, tc.wantCause) {
					t.Fatalf("skill_view error = %#v, want %s wrapping %v", err, tc.wantCode, tc.wantCause)
				}
				if !slices.Contains(toolErr.ReasonCodes, tc.wantReason) {
					t.Fatalf("skill_view reasons = %v, want %q", toolErr.ReasonCodes, tc.wantReason)
				}
				if toolErr.Operator == nil || toolErr.Operator.Recovery == "" ||
					slices.Contains(toolErr.ReasonCodes, toolspkg.ReasonBackendUnhealthy) {
					t.Fatalf("skill_view diagnostics = %#v, want actionable non-backend failure", toolErr)
				}
				public, err := json.Marshal(toolErr)
				if err != nil {
					t.Fatal(err)
				}
				if bytes.Contains(public, []byte(agentsDir)) {
					t.Fatalf("skill_view leaked private path: %s", public)
				}
			})
		}
	})

	t.Run("Should keep missing skills distinct from catalog backend failures", func(t *testing.T) {
		t.Parallel()
		sessions := &nativeSessionAgentManager{
			StubSessionManager: *nativeTestSessionManager("ws-fixture"),
			agent:              testPromptAgent("Read fixture skills."),
		}
		workspace := nativeTestWorkspaceService(t)
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Skills: newLoadedNativeSkillRegistry(
				t,
			),
			Sessions:          sessions,
			WorkspaceResolver: workspace,
			Workspaces:        workspace,
		}, nativeApproveAllPolicyInputs())
		_, err := registry.Call(
			t.Context(),
			toolspkg.Scope{
				Operator:    true,
				WorkspaceID: "ws-fixture",
				SessionID:   "sess-fixture",
				AgentName:   sessions.agent.Name,
			},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSkillView, Input: json.RawMessage(`{"name":"missing-fixture"}`),
			},
		)
		if !errors.Is(err, core.ErrSkillNotFound) || !errors.Is(err, toolspkg.ErrToolNotFound) {
			t.Fatalf("skill_view error = %v, want a missing skill with the existing not-found classification", err)
		}
		privateCause := errors.New("private backend path and credential")
		backendErr := skillViewCatalogError(t.Context(), toolspkg.ToolIDSkillView, privateCause)
		requireToolReason(t, backendErr, toolspkg.ErrToolBackendFailed, toolspkg.ReasonBackendUnhealthy)
		toolErr, ok := errors.AsType[*toolspkg.ToolError](backendErr)
		if !ok || toolErr.Operator == nil || !strings.Contains(toolErr.Operator.Cause, "skill_catalog_resolve") ||
			!errors.Is(backendErr, privateCause) {
			t.Fatalf("catalog backend error = %#v", backendErr)
		}
		public, err := json.Marshal(toolErr)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(public, []byte("private")) {
			t.Fatalf("catalog backend leaked private cause: %s", public)
		}
	})

	t.Run("Should report skill backend phase without exposing private backend errors", func(t *testing.T) {
		t.Parallel()
		privateCause := errors.New("private credential and skill contents")
		err := skillViewResourceError(t.Context(), toolspkg.ToolIDSkillView, "private/path.md", privateCause)
		toolErr, ok := errors.AsType[*toolspkg.ToolError](err)
		if !ok || toolErr.Code != toolspkg.ErrorCodeBackendFailed || toolErr.Operator == nil ||
			!errors.Is(err, privateCause) {
			t.Fatalf("skill backend error = %#v", err)
		}
		public, marshalErr := json.Marshal(toolErr)
		if marshalErr != nil {
			t.Fatal(marshalErr)
		}
		if !strings.Contains(toolErr.Operator.Cause, "skill_resource_load") || toolErr.Operator.Recovery == "" ||
			strings.Contains(string(public), "private") {
			t.Fatalf("operator-safe skill diagnostics = %s", public)
		}
	})

	t.Run("Should classify skill resource lookup failures", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			name       string
			input      json.RawMessage
			wantCode   toolspkg.ErrorCode
			wantCause  error
			wantReason toolspkg.ReasonCode
		}{
			{
				name:       "Should report a missing skill resource as not found",
				input:      json.RawMessage(`{"name":"compozy","file":"references/missing.md"}`),
				wantCode:   toolspkg.ErrorCodeNotFound,
				wantCause:  toolspkg.ErrToolNotFound,
				wantReason: toolspkg.ReasonSkillResourceNotFound,
			},
			{
				name:       "Should reject a skill resource path outside its skill",
				input:      json.RawMessage(`{"name":"compozy","file":"../terminal.md"}`),
				wantCode:   toolspkg.ErrorCodeInvalidInput,
				wantCause:  toolspkg.ErrToolInvalidInput,
				wantReason: toolspkg.ReasonSchemaInvalid,
			},
			{
				name:       "Should reject a section that the document does not have",
				input:      json.RawMessage(`{"name":"compozy","section":"No such heading"}`),
				wantCode:   toolspkg.ErrorCodeInvalidInput,
				wantCause:  toolspkg.ErrToolInvalidInput,
				wantReason: toolspkg.ReasonSchemaInvalid,
			},
			{
				name:       "Should reject an outline together with a section",
				input:      json.RawMessage(`{"name":"compozy","section":"Delegation","outline":true}`),
				wantCode:   toolspkg.ErrorCodeInvalidInput,
				wantCause:  toolspkg.ErrToolInvalidInput,
				wantReason: toolspkg.ReasonSchemaInvalid,
			},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()

				homePaths, err := compozyconfig.ResolveHomePathsFrom(
					filepath.Join(t.TempDir(), compozyconfig.DirName),
				)
				if err != nil {
					t.Fatalf("ResolveHomePathsFrom() error = %v", err)
				}
				registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
					Skills:    bundledSkills,
					HomePaths: homePaths,
				}, nativeApproveAllPolicyInputs())
				_, err = registry.Call(
					t.Context(),
					toolspkg.Scope{Operator: true},
					toolspkg.CallRequest{ToolID: toolspkg.ToolIDSkillView, Input: tt.input},
				)
				toolErr, ok := errors.AsType[*toolspkg.ToolError](err)
				if !ok {
					t.Fatalf("Registry.Call(skill_view) error = %v, want *tools.ToolError", err)
				}
				if toolErr.Code != tt.wantCode {
					t.Fatalf("Registry.Call(skill_view) code = %q, want %q", toolErr.Code, tt.wantCode)
				}
				if !errors.Is(err, tt.wantCause) {
					t.Fatalf("Registry.Call(skill_view) error = %v, want cause %v", err, tt.wantCause)
				}
				if tt.wantReason != "" && !slices.Contains(toolErr.ReasonCodes, tt.wantReason) {
					t.Fatalf(
						"Registry.Call(skill_view) reasons = %v, want %q",
						toolErr.ReasonCodes,
						tt.wantReason,
					)
				}
			})
		}
	})

	t.Run("Should classify malformed skill frontmatter as invalid input", func(t *testing.T) {
		t.Parallel()

		skillsRoot := t.TempDir()
		skillDir := filepath.Join(skillsRoot, "semantic-commit")
		if err := os.MkdirAll(skillDir, 0o755); err != nil {
			t.Fatalf("MkdirAll(skill directory) error = %v", err)
		}
		skillPath := filepath.Join(skillDir, "SKILL.md")
		validContent := "---\nname: semantic-commit\ndescription: Records worktree changes.\n---\nBody.\n"
		if err := os.WriteFile(skillPath, []byte(validContent), 0o600); err != nil {
			t.Fatalf("WriteFile(valid skill) error = %v", err)
		}
		skillRegistry := skills.NewRegistry(skills.RegistryConfig{GlobalSkillRoots: []compozyconfig.SkillRootSpec{{
			Dir: skillsRoot, SourceSlug: compozyconfig.SkillSourceCompozy,
			Kind:          compozyconfig.RootKindBuiltin,
			ResourceScope: resources.ResourceScope{Kind: resources.ResourceScopeKindUser},
		}}})
		if err := skillRegistry.LoadAll(t.Context()); err != nil {
			t.Fatalf("LoadAll() error = %v", err)
		}
		malformedContent := "---\nname: semantic-commit\ndescription: Records the worktree: it never edits code.\n---\nBody.\n"
		if err := os.WriteFile(skillPath, []byte(malformedContent), 0o600); err != nil {
			t.Fatalf("WriteFile(malformed skill) error = %v", err)
		}
		homePaths, err := compozyconfig.ResolveHomePathsFrom(filepath.Join(t.TempDir(), compozyconfig.DirName))
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Skills: skillRegistry, HomePaths: homePaths,
		}, nativeApproveAllPolicyInputs())

		_, err = registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSkillView,
				Input:  json.RawMessage(`{"name":"semantic-commit"}`),
			},
		)
		toolErr, ok := errors.AsType[*toolspkg.ToolError](err)
		if !ok {
			t.Fatalf("Registry.Call(skill_view) error = %v, want *tools.ToolError", err)
		}
		if toolErr.Code != toolspkg.ErrorCodeInvalidInput ||
			!errors.Is(err, toolspkg.ErrToolInvalidInput) ||
			!slices.Contains(toolErr.ReasonCodes, toolspkg.ReasonSkillDefinitionInvalid) {
			t.Fatalf("Registry.Call(skill_view) error = %#v, want invalid skill definition", toolErr)
		}
		if toolErr.Operator == nil ||
			!strings.Contains(toolErr.Operator.Cause, skillPath) ||
			!strings.Contains(toolErr.Operator.Cause, "yaml: line 2") ||
			!strings.Contains(toolErr.Operator.Recovery, "Fix the SKILL.md YAML frontmatter") {
			t.Fatalf(
				"Registry.Call(skill_view) operator detail = %#v, want path, YAML line, and recovery",
				toolErr.Operator,
			)
		}
	})

	t.Run("Should classify a malformed skill withheld during discovery", func(t *testing.T) {
		t.Parallel()

		skillsRoot := t.TempDir()
		skillDir := filepath.Join(skillsRoot, "withheld-skill")
		if err := os.MkdirAll(skillDir, 0o755); err != nil {
			t.Fatalf("MkdirAll(skill directory) error = %v", err)
		}
		skillPath := filepath.Join(skillDir, "SKILL.md")
		malformedContent := "---\nname: [withheld-skill\ndescription: Invalid YAML.\n---\nBody.\n"
		if err := os.WriteFile(skillPath, []byte(malformedContent), 0o600); err != nil {
			t.Fatalf("WriteFile(malformed skill) error = %v", err)
		}
		skillRegistry := skills.NewRegistry(skills.RegistryConfig{GlobalSkillRoots: []compozyconfig.SkillRootSpec{{
			Dir: skillsRoot, SourceSlug: compozyconfig.SkillSourceCompozy,
			Kind:          compozyconfig.RootKindBuiltin,
			ResourceScope: resources.ResourceScope{Kind: resources.ResourceScopeKindUser},
		}}})
		if err := skillRegistry.LoadAll(t.Context()); err != nil {
			t.Fatalf("LoadAll() error = %v", err)
		}
		if _, ok := skillRegistry.Get("withheld-skill"); ok {
			t.Fatal("Get(withheld-skill) found = true, want malformed definition withheld")
		}
		homePaths, err := compozyconfig.ResolveHomePathsFrom(filepath.Join(t.TempDir(), compozyconfig.DirName))
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Skills: skillRegistry, HomePaths: homePaths,
		}, nativeApproveAllPolicyInputs())

		_, err = registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSkillView,
				Input:  json.RawMessage(`{"name":"withheld-skill"}`),
			},
		)
		toolErr, ok := errors.AsType[*toolspkg.ToolError](err)
		if !ok {
			t.Fatalf("Registry.Call(skill_view) error = %v, want *tools.ToolError", err)
		}
		if toolErr.Code != toolspkg.ErrorCodeInvalidInput ||
			!errors.Is(err, toolspkg.ErrToolInvalidInput) ||
			!slices.Contains(toolErr.ReasonCodes, toolspkg.ReasonSkillDefinitionInvalid) {
			t.Fatalf("Registry.Call(skill_view) error = %#v, want invalid skill definition", toolErr)
		}
		if toolErr.Operator == nil ||
			!strings.Contains(toolErr.Operator.Cause, skillPath) ||
			!strings.Contains(toolErr.Operator.Cause, "yaml: line ") {
			t.Fatalf(
				"Registry.Call(skill_view) operator detail = %#v, want path and YAML line",
				toolErr.Operator,
			)
		}
	})

	for _, profile := range []struct{ id, name string }{
		{store.DefaultProfileID, "default"}, {"profile-design", "design"},
	} {
		t.Run("Should scope extension agent reads to session profile "+profile.name, func(t *testing.T) {
			t.Parallel()
			catalog := newResourceCatalog(cloneAgentDef)
			catalog.Replace(1, []resources.Record[compozyconfig.AgentDef]{{
				ID:    "design:designer",
				Owner: resources.ResourceOwner{Kind: extensionResourceOwnerKind, ID: "design"},
				Scope: resources.ResourceScope{Kind: resources.ResourceScopeKindProfile, ID: "profile-design"},
				Spec:  compozyconfig.AgentDef{Name: "designer", Prompt: "Design"},
			}, {
				ID:    "design:workspace-designer",
				Owner: resources.ResourceOwner{Kind: extensionResourceOwnerKind, ID: "design"},
				Scope: resources.ResourceScope{Kind: resources.ResourceScopeKindWorkspace, ID: "ws-design"},
				Spec:  compozyconfig.AgentDef{Name: "workspace-designer", Prompt: "Design locally"},
			}})
			resolver := nativeTestWorkspaceService(t)
			resolver.ResolveForProfileFn = func(_ context.Context, ref, name string) (workspacepkg.ResolvedWorkspace, error) {
				if name != profile.name {
					t.Fatalf("resolved profile = %q, want %q", name, profile.name)
				}
				return workspacepkg.ResolvedWorkspace{ID: ref, ProfileID: profile.id, ProfileName: name}, nil
			}

			for _, selection := range []struct {
				name, workspace, input string
				wantWorkspace          bool
			}{
				{"Should use caller workspace", "ws-design", `{}`, true},
				{"Should recover session workspace", "", `{}`, true},
				{"Should preserve explicit user scope", "", `{"workspace":"@user"}`, false},
			} {
				t.Run(selection.name, func(t *testing.T) {
					t.Parallel()
					registry := newDaemonNativeRegistryWithPolicyResolverAndWorkspaceAccess(t, &daemonNativeToolsDeps{
						HomePaths:  apitest.NewTestHomePaths(t),
						Workspaces: resolver, WorkspaceResolver: resolver,
						Sessions: nativeTestSessionManager("ws-design", profile.id),
						Profiles: nativeProfileReaderStub{profiles: []profilepkg.WithCounts{
							{ID: store.DefaultProfileID, Name: "default"}, {ID: "profile-design", Name: "design"},
						}},
						AgentCatalog: agentCatalogDependency(catalog),
					}, toolspkg.NewStaticPolicyInputResolver(nativeApproveAllPolicyInputs()),
						&recordingNativeWorkspaceAccessPolicy{decision: workspaceaccess.Decision{Allowed: true}})
					result, err := registry.Call(t.Context(), toolspkg.Scope{
						SessionID: "sess-design", AgentName: "coder", WorkspaceID: selection.workspace,
					}, toolspkg.CallRequest{ToolID: toolspkg.ToolIDAgentList, Input: json.RawMessage(selection.input)})
					if err != nil {
						t.Fatal(err)
					}
					if profile.name == "design" {
						requireNativeStructuredContains(t, result, []byte(`"name":"designer"`))
					} else {
						requireNativeStructuredExcludes(t, result, []byte(`"name":"designer"`))
					}
					if selection.wantWorkspace {
						requireNativeStructuredContains(t, result, []byte(`"name":"workspace-designer"`))
					} else {
						requireNativeStructuredExcludes(t, result, []byte(`"name":"workspace-designer"`))
					}
				})
			}
		})
	}

	t.Run("Should list workspace agents and redacted global Vault refs", func(t *testing.T) {
		t.Parallel()

		agents := &nativeEntityAgentCatalog{
			global: []core.AgentCatalogEntry{{
				Def: compozyconfig.AgentDef{Name: "global-only"},
			}},
			workspace: []core.AgentCatalogEntry{{
				Def:         compozyconfig.AgentDef{Name: "reviewer"},
				WorkspaceID: "ws-entity",
			}},
		}
		secrets := &nativeEntityVaultService{rows: []vault.Metadata{{
			Ref:     "vault:providers/openai/api_key",
			Kind:    "api_key",
			Present: true,
		}}}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			AgentCatalog:      agents,
			Vault:             secrets,
			Workspaces:        nativeTestWorkspaceService(t),
			WorkspaceResolver: nativeTestWorkspaceService(t),
		}, nativeApproveAllPolicyInputs())

		agentResult, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDAgentList,
				Input:  json.RawMessage(`{"workspace":"ws-entity"}`),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(agent_list) error = %v", err)
		}
		requireNativeStructuredContains(t, agentResult, []byte(`"name":"reviewer"`))
		requireNativeStructuredExcludes(t, agentResult, []byte(`"global-only"`))
		if agents.listedWorkspace != "ws-entity" {
			t.Fatalf("agent catalog workspace = %q, want ws-entity", agents.listedWorkspace)
		}

		vaultResult, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDVaultList,
				Input:  json.RawMessage(`{"prefix":"vault:providers/openai/"}`),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(vault_list) error = %v", err)
		}
		requireNativeStructuredContains(t, vaultResult, []byte(`"ref":"vault:providers/openai/api_key"`))
		requireNativeStructuredExcludes(t, vaultResult, []byte(`"secret_value"`))
		if secrets.prefix != "vault:providers/openai/" {
			t.Fatalf("Vault list prefix = %q, want normalized provider prefix", secrets.prefix)
		}
	})

	t.Run("Should list search and view skills for an extension agent session", func(t *testing.T) {
		t.Parallel()

		const skillContent = "Review changes carefully."
		reviewSkill := &skills.Skill{
			Meta:                   skills.SkillMeta{Name: "cy-create-spec", Description: "Review changes."},
			Source:                 skills.SourceBundled,
			InstalledFromExtension: "spec-cycle",
			FilePath:               "/extensions/spec-cycle/skills/cy-create-spec/SKILL.md",
			Enabled:                true,
		}
		skillRegistry := nativeExtensionAgentSkillsRegistry{
			skills:  []*skills.Skill{reviewSkill},
			content: skillContent,
			nameErr: skills.ErrAgentNotFound,
		}
		manager := &nativeSessionAgentManager{
			StubSessionManager: *nativeTestSessionManager("ws-command"),
			agent: compozyconfig.AgentDef{
				Name:       "reviewer",
				SourcePath: "/extensions/spec-cycle/agents/reviewer/AGENT.md",
			},
		}
		agentResolver := nativeExtensionAgentResolver{agent: manager.agent}
		workspaceResolver := nativeTestWorkspaceService(t)
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Sessions: manager, Workspaces: workspaceResolver, WorkspaceResolver: workspaceResolver,
			Skills: skillRegistry, AgentResolver: agentResolver,
		}, nativeApproveAllPolicyInputs())
		scope := toolspkg.Scope{
			Operator: true, WorkspaceID: "ws-command", SessionID: "sess-command", AgentName: "reviewer",
		}

		listResult, err := registry.Call(t.Context(), scope, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDSkillList,
		})
		if err != nil {
			t.Fatalf("Registry.Call(extension skill_list) error = %v", err)
		}
		requireNativeStructuredContains(t, listResult, []byte(`"cy-create-spec"`))

		searchResult, err := registry.Call(t.Context(), scope, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDSkillSearch,
			Input:  json.RawMessage(`{"query":"review"}`),
		})
		if err != nil {
			t.Fatalf("Registry.Call(extension skill_search) error = %v", err)
		}
		requireNativeStructuredContains(t, searchResult, []byte(`"cy-create-spec"`))

		viewResult, err := registry.Call(t.Context(), scope, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDSkillView,
			Input:  json.RawMessage(`{"name":"cy-create-spec"}`),
		})
		if err != nil {
			t.Fatalf("Registry.Call(extension skill_view) error = %v", err)
		}
		var viewPayload struct {
			Content string `json:"content"`
		}
		if err := json.Unmarshal(viewResult.Structured, &viewPayload); err != nil {
			t.Fatal(err)
		}
		if viewPayload.Content != skillContent {
			t.Fatalf("extension skill_view content = %q, want %q", viewPayload.Content, skillContent)
		}
	})

	t.Run("Should preserve non-not-found session agent skill errors", func(t *testing.T) {
		t.Parallel()

		registryErr := fmt.Errorf("%w: reviewer", skills.ErrAgentLocalInvalid)
		skillRegistry := nativeExtensionAgentSkillsRegistry{
			skills: []*skills.Skill{{
				Meta:    skills.SkillMeta{Name: "cy-create-spec", Description: "Review changes."},
				Enabled: true,
			}},
			nameErr: registryErr,
		}
		manager := &nativeSessionAgentManager{
			StubSessionManager: *nativeTestSessionManager("ws-command"),
			agent: compozyconfig.AgentDef{
				Name:       "reviewer",
				SourcePath: "/extensions/spec-cycle/agents/reviewer/AGENT.md",
			},
		}
		workspaceResolver := nativeTestWorkspaceService(t)
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Sessions: manager, Workspaces: workspaceResolver, WorkspaceResolver: workspaceResolver,
			Skills: skillRegistry, AgentResolver: nativeExtensionAgentResolver{agent: manager.agent},
		}, nativeApproveAllPolicyInputs())

		result, err := registry.Call(t.Context(), toolspkg.Scope{
			Operator: true, WorkspaceID: "ws-command", SessionID: "sess-command", AgentName: "reviewer",
		}, toolspkg.CallRequest{ToolID: toolspkg.ToolIDSkillList})
		if !errors.Is(err, registryErr) {
			t.Fatalf("Registry.Call(extension skill_list) error = %v, want %v", err, registryErr)
		}
		if len(result.Content) != 0 || len(result.Structured) != 0 {
			t.Fatalf("Registry.Call(extension skill_list) result = %#v, want empty result", result)
		}
	})

	t.Run("Should list the same workspace-fenced session command catalog through the native tool", func(t *testing.T) {
		t.Parallel()

		catalog, err := commandpkg.BuildCatalog(
			commandpkg.DefaultBuiltins(),
			nil,
			[]commandpkg.SkillSpec{{
				Name: "review", Description: "Review carefully", Available: true,
				Source: commandpkg.Source{Kind: "workspace", Scope: "workspace"},
			}},
		)
		if err != nil {
			t.Fatalf("BuildCatalog() error = %v", err)
		}
		catalog = commandpkg.SetBuiltinAvailability(
			catalog,
			"worktree",
			false,
			"Wait for the current turn to finish.",
		)
		manager := &nativeSessionCommandManager{
			StubSessionManager: *nativeTestSessionManager("ws-command"),
			catalog:            catalog,
		}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Sessions: manager, Workspaces: nativeTestWorkspaceService(t),
		}, nativeApproveAllPolicyInputs())
		result, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDCommandList,
				Input:  json.RawMessage(`{"workspace":"ws-command","session_id":"sess-command"}`),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(command_list) error = %v", err)
		}
		var payload contract.SessionCommandsResponse
		if err := json.Unmarshal(result.Structured, &payload); err != nil {
			t.Fatalf("json.Unmarshal(command_list) error = %v", err)
		}
		if payload.Revision != catalog.Revision || len(payload.Commands) != 5 ||
			payload.Commands[0].ID != "builtin:btw" || payload.Commands[0].CanonicalToken != "/btw" ||
			payload.Commands[3].CanonicalToken != "/worktree" || payload.Commands[3].Available ||
			payload.Commands[3].UnavailableReason != "Wait for the current turn to finish." ||
			payload.Commands[4].CanonicalToken != "/review" {
			t.Fatalf("command_list payload = %#v", payload)
		}
	})

	t.Run("Should report a missing session command catalog as an unavailable dependency", func(t *testing.T) {
		t.Parallel()

		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Sessions:   nativeTestSessionManager("ws-command"),
			Workspaces: nativeTestWorkspaceService(t),
		}, nativeApproveAllPolicyInputs())
		_, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDCommandList,
				Input:  json.RawMessage(`{"workspace":"ws-command","session_id":"sess-command"}`),
			},
		)
		requireToolReason(
			t,
			err,
			toolspkg.ErrToolUnavailable,
			toolspkg.ReasonDependencyMissing,
		)
	})

	t.Run("Should reject ambiguous skill view targets as invalid input", func(t *testing.T) {
		t.Parallel()

		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Skills: bundledSkills,
		}, nativeApproveAllPolicyInputs())
		_, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSkillView,
				Input:  json.RawMessage(`{"name":"compozy","command_id":"skill:workspace:compozy:sha256:abc"}`),
			},
		)
		requireToolReason(t, err, toolspkg.ErrToolInvalidInput, toolspkg.ReasonSchemaInvalid)
	})

	t.Run("Should reject a missing skill view target as invalid input", func(t *testing.T) {
		t.Parallel()

		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Skills: bundledSkills,
		}, nativeApproveAllPolicyInputs())
		_, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSkillView,
				Input:  json.RawMessage(`{}`),
			},
		)
		requireToolReason(t, err, toolspkg.ErrToolInvalidInput, toolspkg.ReasonSchemaInvalid)
	})

	t.Run("Should require a session-scoped caller for command id skill views", func(t *testing.T) {
		t.Parallel()

		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Skills: bundledSkills,
		}, nativeApproveAllPolicyInputs())
		_, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSkillView,
				Input:  json.RawMessage(`{"command_id":"skill:workspace:review:sha256:abc"}`),
			},
		)
		requireToolReason(t, err, toolspkg.ErrToolInvalidInput, toolspkg.ReasonSchemaInvalid)
	})

	t.Run("Should require a concrete session agent for command id skill views", func(t *testing.T) {
		t.Parallel()

		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Sessions:   nativeTestSessionManager("ws-command"),
			Workspaces: nativeTestWorkspaceService(t),
			Skills:     bundledSkills,
		}, nativeApproveAllPolicyInputs())
		_, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true, WorkspaceID: "ws-command", SessionID: "sess-command"},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSkillView,
				Input:  json.RawMessage(`{"command_id":"skill:workspace:review:sha256:abc"}`),
			},
		)
		requireToolReason(
			t,
			err,
			toolspkg.ErrToolUnavailable,
			toolspkg.ReasonDependencyMissing,
		)
	})

	t.Run("Should reject a command id skill view when the session has no agent snapshot", func(t *testing.T) {
		t.Parallel()

		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Sessions: &nativeSessionAgentManagerWithoutSnapshot{
				StubSessionManager: *nativeTestSessionManager("ws-command"),
			},
			Workspaces: nativeTestWorkspaceService(t),
			Skills:     bundledSkills,
		}, nativeApproveAllPolicyInputs())
		_, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true, WorkspaceID: "ws-command", SessionID: "sess-command"},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSkillView,
				Input:  json.RawMessage(`{"command_id":"skill:workspace:review:sha256:abc"}`),
			},
		)
		requireToolReason(
			t,
			err,
			toolspkg.ErrToolUnavailable,
			toolspkg.ReasonDependencyMissing,
		)
	})

	t.Run("Should require a source-qualified skill registry for command id skill views", func(t *testing.T) {
		t.Parallel()

		manager := &nativeSessionAgentManager{
			StubSessionManager: *nativeTestSessionManager("ws-command"),
			agent:              compozyconfig.AgentDef{Name: "coder"},
		}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Sessions:   manager,
			Workspaces: nativeTestWorkspaceService(t),
			Skills: nativeSkillsWithoutCommandCandidates{
				SkillsRegistry: bundledSkills,
			},
		}, nativeApproveAllPolicyInputs())
		_, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true, WorkspaceID: "ws-command", SessionID: "sess-command"},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSkillView,
				Input:  json.RawMessage(`{"command_id":"skill:workspace:review:sha256:abc"}`),
			},
		)
		requireToolReason(
			t,
			err,
			toolspkg.ErrToolUnavailable,
			toolspkg.ReasonDependencyMissing,
		)
	})

	t.Run("Should read an extension agent session skill by command id without exposing its path", func(t *testing.T) {
		t.Parallel()

		const skillContent = "Review changes carefully."
		reviewSkill := &skills.Skill{
			Meta:                   skills.SkillMeta{Name: "review", Description: "Review changes."},
			Source:                 skills.SourceBundled,
			InstalledFromExtension: "spec-cycle",
			FilePath:               "/extensions/spec-cycle/skills/review/SKILL.md",
		}
		skillRegistry := nativeExtensionAgentSkillsRegistry{
			candidates: []skills.CommandCandidate{{
				Skill: reviewSkill, SourceKind: "extension", SourceID: "spec-cycle", Available: true,
			}},
			content: skillContent,
		}
		workspaces := nativeTestWorkspaceService(t)
		manager := &nativeSessionAgentManager{
			StubSessionManager: *nativeTestSessionManager("ws-command"),
			agent: compozyconfig.AgentDef{
				Name:       "reviewer",
				SourcePath: "/extensions/spec-cycle/agents/reviewer/AGENT.md",
			},
		}
		agentResolver := nativeExtensionAgentResolver{agent: manager.agent}
		info, err := manager.Status(t.Context(), "sess-command")
		if err != nil {
			t.Fatalf("Status() error = %v", err)
		}
		catalog, err := newSessionCommandService(
			skillRegistry,
			func() session.AgentResolver { return agentResolver },
			func() promptSkillsWorkspaceResolver { return workspaces },
			nil,
		).Catalog(t.Context(), info, manager.agent)
		if err != nil {
			t.Fatalf("Catalog() error = %v", err)
		}
		var commandID string
		for _, descriptor := range catalog.Commands {
			if descriptor.Skill != nil {
				commandID = descriptor.ID
				break
			}
		}
		if commandID == "" {
			t.Fatal("Catalog() returned no skill command")
		}

		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Sessions: manager, Workspaces: workspaces, Skills: skillRegistry, AgentResolver: agentResolver,
		}, nativeApproveAllPolicyInputs())
		result, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true, WorkspaceID: "ws-command", SessionID: "sess-command"},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSkillView,
				Input:  json.RawMessage(fmt.Sprintf(`{"command_id":%q}`, commandID)),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(skill_view command_id) error = %v", err)
		}
		if !strings.Contains(string(result.Structured), commandID) || len(result.Content) != 1 ||
			result.Content[0].Text != "Skill content" || strings.Contains(string(result.Structured), reviewSkill.FilePath) {
			t.Fatalf("skill_view command_id result = %#v", result)
		}
		var payload map[string]any
		if err := json.Unmarshal(result.Structured, &payload); err != nil {
			t.Fatalf("json.Unmarshal(skill_view command_id) error = %v", err)
		}
		if payload["content"] != skillContent {
			t.Fatalf("skill_view command_id content = %q, want %q", payload["content"], skillContent)
		}
		viewedSkill, ok := payload["skill"].(map[string]any)
		if !ok {
			t.Fatalf("skill_view command_id skill = %#v, want object", payload["skill"])
		}
		for _, field := range []string{"dir", "path", "file_path", "diagnostics"} {
			if _, exposed := viewedSkill[field]; exposed {
				t.Fatalf("skill_view command_id exposed field %q: %#v", field, viewedSkill)
			}
		}
		if origin, present := viewedSkill["origin"]; !present || origin != "" {
			t.Fatalf("skill_view command_id origin = %#v, want explicit empty origin", origin)
		}
		if exposures, present := viewedSkill["exposures"].([]any); !present || len(exposures) != 0 {
			t.Fatalf("skill_view command_id exposures = %#v, want explicit empty list", viewedSkill["exposures"])
		}
		// Invariant: the command_id result validates against the advertised output schema while
		// keeping the exact source identity under command_source.
		view, err := registry.Get(t.Context(), toolspkg.Scope{Operator: true}, toolspkg.ToolIDSkillView)
		if err != nil {
			t.Fatalf("Registry.Get(skill_view) error = %v", err)
		}
		requireNativeOutputSchemaAccepts(t, view.Descriptor, result.Structured)
		if source := viewedSkill["source"]; source != "bundled" {
			t.Fatalf("skill_view command_id source = %#v, want bundled", source)
		}
		commandSource, ok := viewedSkill["command_source"].(map[string]any)
		if !ok || commandSource["kind"] != "extension" || commandSource["id"] != "spec-cycle" {
			t.Fatalf(
				"skill_view command_id command_source = %#v, want extension spec-cycle",
				viewedSkill["command_source"],
			)
		}
	})

	t.Run("Should report an unknown session skill command id as not found", func(t *testing.T) {
		t.Parallel()

		manager := &nativeSessionAgentManager{
			StubSessionManager: *nativeTestSessionManager("ws-command"),
			agent:              compozyconfig.AgentDef{Name: "coder"},
		}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Sessions:   manager,
			Workspaces: nativeTestWorkspaceService(t),
			Skills:     bundledSkills,
		}, nativeApproveAllPolicyInputs())
		_, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true, WorkspaceID: "ws-command", SessionID: "sess-command"},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSkillView,
				Input:  json.RawMessage(`{"command_id":"skill:workspace:missing:sha256:abc"}`),
			},
		)
		toolErr, ok := errors.AsType[*toolspkg.ToolError](err)
		if !ok || toolErr.Code != toolspkg.ErrorCodeNotFound || !errors.Is(err, core.ErrSkillNotFound) ||
			!strings.Contains(toolErr.PublicMessage, "skill:workspace:missing:sha256:abc") ||
			slices.Contains(toolErr.ReasonCodes, toolspkg.ReasonToolUnknown) {
			t.Fatalf("skill_view error = %+v, want a missing skill identified by command id", err)
		}
	})

	t.Run("Should discover result view contracts through native catalog tools", func(t *testing.T) {
		t.Parallel()
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Sessions: nativeTestSessionManager(""), Skills: bundledSkills,
		}, nativeApproveAllPolicyInputs())
		scope := toolspkg.Scope{Operator: true}
		view, err := registry.Get(t.Context(), scope, toolspkg.ToolIDSessionStatus)
		if err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct {
			id    toolspkg.ToolID
			input string
		}{
			{toolspkg.ToolIDToolInfo, `{"tool_id":"compozy__session_status"}`},
			{toolspkg.ToolIDToolSearch, `{"query":"compozy__session_status","limit":1,"result_view":"full"}`},
		} {
			result, callErr := registry.Call(t.Context(), scope, toolspkg.CallRequest{
				ToolID: tc.id, Input: json.RawMessage(tc.input),
			})
			if callErr != nil {
				t.Fatal(callErr)
			}
			if result.Truncated {
				t.Fatalf("%s result was truncated", tc.id)
			}
			var payload struct {
				Tool  toolspkg.ToolView   `json:"tool"`
				Tools []toolspkg.ToolView `json:"tools"`
			}
			if err := json.Unmarshal(result.Structured, &payload); err != nil {
				t.Fatal(err)
			}
			got := payload.Tool
			if tc.id == toolspkg.ToolIDToolSearch {
				if len(payload.Tools) != 1 {
					t.Fatalf("search returned %d rows, want 1", len(payload.Tools))
				}
				got = payload.Tools[0]
			}
			if got.Descriptor.ID != view.Descriptor.ID || got.Descriptor.ResultViews() == nil {
				t.Fatalf("%s omitted the requested descriptor or views", tc.id)
			}
			contracts := got.Descriptor.ResultViews()
			wantJSON, err := json.Marshal(view.Descriptor.ResultViews())
			if err != nil {
				t.Fatal(err)
			}
			var want toolspkg.ResultViews
			if err := json.Unmarshal(wantJSON, &want); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(contracts.Compact, want.Compact) || !reflect.DeepEqual(contracts.Full, want.Full) {
				t.Fatalf("%s changed result contracts", tc.id)
			}
			if !bytes.Equal(got.Descriptor.OutputSchema, contracts.Compact.Schema) ||
				got.Descriptor.OutputSchemaDigest != contracts.Compact.Digest {
				t.Fatal("default output contract differs from compact")
			}
			t.Logf(
				"%s input=%s structured_bytes=%d result_bytes=%d",
				tc.id,
				tc.input,
				len(result.Structured),
				result.Bytes,
			)
		}
		foundViews, foundSingle := false, false
		totalBytes := 0
		for offset := 0; ; {
			result, callErr := registry.Call(t.Context(), scope, toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDToolList,
				Input:  json.RawMessage(fmt.Sprintf(`{"offset":%d,"limit":100}`, offset)),
			})
			if callErr != nil {
				t.Fatal(callErr)
			}
			if result.Truncated {
				t.Fatal("tool_list page was truncated")
			}
			var page struct {
				Tools []struct {
					Descriptor map[string]json.RawMessage `json:"descriptor"`
				} `json:"tools"`
				NextOffset int  `json:"next_offset"`
				HasMore    bool `json:"has_more"`
			}
			if err := json.Unmarshal(result.Structured, &page); err != nil {
				t.Fatal(err)
			}
			for _, row := range page.Tools {
				switch string(row.Descriptor["id"]) {
				case `"compozy__session_status"`:
					foundViews = true
					if string(row.Descriptor["has_result_views"]) != "true" {
						t.Fatal("tool_list omitted has_result_views for session_status")
					}
				case `"compozy__skill_view"`:
					foundSingle = true
					if _, exists := row.Descriptor["has_result_views"]; exists {
						t.Fatal("tool_list marked a single result tool")
					}
				}
			}
			totalBytes += len(result.Structured)
			t.Logf("compozy__tool_list offset=%d limit=100 rows=%d structured_bytes=%d result_bytes=%d",
				offset, len(page.Tools), len(result.Structured), result.Bytes)
			if !page.HasMore {
				break
			}
			if page.NextOffset <= offset {
				t.Fatal("tool_list did not advance")
			}
			offset = page.NextOffset
		}
		if !foundViews || !foundSingle {
			t.Fatal("tool_list omitted requested catalog rows")
		}
		t.Logf("compozy__tool_list all_pages_structured_bytes=%d", totalBytes)
	})

	t.Run("Should expose bootstrap diagnostics and exclude non-MVP lifecycle tools", func(t *testing.T) {
		t.Parallel()

		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Skills: bundledSkills,
			Loops:  func() core.LoopService { return &nativeLoopServiceStub{} },
		}, nativeApproveAllPolicyInputs())

		listResult := collectNativeToolListPages(
			t,
			registry,
			toolspkg.Scope{Operator: true},
		)
		requireNativeStructuredContains(t, listResult, []byte(`"compozy__loop_executions"`))
		requireNativeStructuredContains(t, listResult, []byte(`"compozy__resources_list"`))
		requireNativeStructuredContains(t, listResult, []byte(`"compozy__mcp_status"`))
		requireNativeStructuredContains(t, listResult, []byte(`"compozy__mcp_auth_status"`))
		requireNativeStructuredExcludes(t, listResult, []byte(`"compozy__task_claim"`))
		requireNativeStructuredExcludes(t, listResult, []byte(`"compozy__skill_install"`))
		requireNativeStructuredExcludes(t, listResult, []byte(`"compozy__mcp_auth_login"`))
		requireNativeStructuredExcludes(t, listResult, []byte(`"compozy__mcp_auth_logout"`))
		requireNativeStructuredContains(t, listResult, []byte(`"input_schema_digest"`))
		requireNativeStructuredExcludes(t, listResult, []byte(`"input_schema":`))
		for _, input := range []json.RawMessage{
			json.RawMessage(`{"limit":101}`),
			json.RawMessage(`{"offset":-1}`),
		} {
			_, callErr := registry.Call(t.Context(), toolspkg.Scope{Operator: true}, toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDToolList,
				Input:  input,
			})
			requireToolReason(t, callErr, toolspkg.ErrToolInvalidInput, toolspkg.ReasonSchemaInvalid)
		}

		searchResult, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDToolSearch,
				Input:  json.RawMessage(`{"query":"execution"}`),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(tool_search) error = %v", err)
		}
		requireNativeStructuredContains(t, searchResult, []byte(`"compozy__loop_executions"`))

		infoResult, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDToolInfo,
				Input:  json.RawMessage(`{"tool_id":"compozy__session_prompt"}`),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(tool_info) error = %v", err)
		}
		requireNativeStructuredContains(t, infoResult, []byte(`"open_world"`))

		_, err = registry.Get(t.Context(), toolspkg.Scope{Operator: true}, "compozy__task_claim")
		if !errors.Is(err, toolspkg.ErrToolNotFound) {
			t.Fatalf("Registry.Get(excluded task claim) error = %v, want ErrToolNotFound", err)
		}
	})

	t.Run("Should dispatch resource native tools through the daemon service", func(t *testing.T) {
		t.Parallel()

		resourceService := &nativeResourceServiceStub{
			records: []resources.RawRecord{{
				Kind:     resources.ResourceKind("tool.mcp_server"),
				ID:       "mcp.github",
				SpecJSON: json.RawMessage(`{"name":"github"}`),
			}},
		}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Resources: resourceService,
		}, nativeApproveAllPolicyInputs())

		resourceResult, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{ToolID: toolspkg.ToolIDResourcesSnapshot},
		)
		if err != nil {
			t.Fatalf("Registry.Call(resources_snapshot) error = %v", err)
		}
		requireNativeStructuredContains(t, resourceResult, []byte(`"mcp.github"`))
	})

	t.Run("Should bind resource native tools to the caller workspace", func(t *testing.T) {
		t.Parallel()

		resourceService := &nativeResourceServiceStub{
			records: []resources.RawRecord{
				{
					Kind:     resources.ResourceKind("tool.mcp_server"),
					ID:       "mcp.ws-1",
					Scope:    resources.ResourceScope{Kind: resources.ResourceScopeKindWorkspace, ID: "ws-1"},
					SpecJSON: json.RawMessage(`{"name":"github"}`),
				},
				{
					Kind:     resources.ResourceKind("tool.mcp_server"),
					ID:       "mcp.ws-2",
					Scope:    resources.ResourceScope{Kind: resources.ResourceScopeKindWorkspace, ID: "ws-2"},
					SpecJSON: json.RawMessage(`{"name":"linear"}`),
				},
			},
		}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Resources:  resourceService,
			Sessions:   nativeTestSessionManager("ws-1"),
			Workspaces: nativeTestWorkspaceService(t),
		}, nativeApproveAllPolicyInputs())
		scope := toolspkg.Scope{SessionID: "sess-1", WorkspaceID: "ws-1", AgentName: "coder"}

		_, err := registry.Call(
			t.Context(),
			scope,
			toolspkg.CallRequest{ToolID: toolspkg.ToolIDResourcesList},
		)
		if err != nil {
			t.Fatalf("Registry.Call(resources_list scoped default) error = %v", err)
		}
		if resourceService.listCalls != 1 ||
			resourceService.lastFilter.Scope == nil ||
			resourceService.lastFilter.Scope.Kind != resources.ResourceScopeKindWorkspace ||
			resourceService.lastFilter.Scope.ID != "ws-1" {
			t.Fatalf(
				"Resource filter = %#v after %d calls, want workspace ws-1",
				resourceService.lastFilter,
				resourceService.listCalls,
			)
		}

		_, err = registry.Call(
			t.Context(),
			scope,
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDResourcesSnapshot,
				Input:  json.RawMessage(`{"scope_kind":"workspace","scope_id":"ws-2"}`),
			},
		)
		requireToolReason(t, err, toolspkg.ErrToolDenied, toolspkg.ReasonScopeMismatch)
		if resourceService.listCalls != 1 {
			t.Fatalf(
				"Resource list calls = %d, want cross-workspace filter rejected before service",
				resourceService.listCalls,
			)
		}

		_, err = registry.Call(
			t.Context(),
			scope,
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDResourcesInfo,
				Input:  json.RawMessage(`{"kind":"tool.mcp_server","id":"mcp.ws-2"}`),
			},
		)
		requireToolReason(t, err, toolspkg.ErrToolDenied, toolspkg.ReasonScopeMismatch)
	})

	t.Run("Should bind shared native workspace resolution to the caller workspace", func(t *testing.T) {
		t.Parallel()

		adapter := &daemonNativeTools{
			deps: &daemonNativeToolsDeps{
				Sessions:   nativeTestSessionManager("ws-1"),
				Workspaces: nativeTestWorkspaceService(t),
			},
		}
		scope := toolspkg.Scope{SessionID: "sess-1", WorkspaceID: "ws-1", AgentName: "coder"}

		resolved, err := adapter.nativeResolvedWorkspace(
			t.Context(),
			toolspkg.ToolIDWorktreeList,
			"",
			scope,
		)
		if err != nil {
			t.Fatalf("nativeResolvedWorkspace(scoped default) error = %v", err)
		}
		if resolved.WorkspaceID != "ws-1" {
			t.Fatalf("Resolved workspace id = %q, want ws-1", resolved.WorkspaceID)
		}

		foreignResolved, err := adapter.nativeResolvedWorkspace(
			t.Context(),
			toolspkg.ToolIDWorktreeList,
			"ws-2",
			scope,
		)
		if err != nil || foreignResolved.WorkspaceID != "ws-2" {
			t.Fatalf(
				"nativeResolvedWorkspace(foreign) = %#v, %v, want registry-seam resolved ws-2",
				foreignResolved,
				err,
			)
		}

		operatorResolved, err := adapter.nativeResolvedWorkspace(
			t.Context(),
			toolspkg.ToolIDWorktreeList,
			"ws-2",
			toolspkg.Scope{Operator: true},
		)
		if err != nil {
			t.Fatalf("nativeResolvedWorkspace(operator) error = %v", err)
		}
		if operatorResolved.WorkspaceID != "ws-2" {
			t.Fatalf("Operator resolved workspace id = %q, want ws-2", operatorResolved.WorkspaceID)
		}

		operatorDefaultResolved, err := adapter.nativeResolvedWorkspace(
			t.Context(),
			toolspkg.ToolIDWorktreeList,
			"",
			toolspkg.Scope{Operator: true, WorkspaceID: "ws-1"},
		)
		if err != nil {
			t.Fatalf("nativeResolvedWorkspace(operator default) error = %v", err)
		}
		if operatorDefaultResolved.WorkspaceID != "ws-1" {
			t.Fatalf(
				"Operator default resolved workspace id = %q, want ws-1",
				operatorDefaultResolved.WorkspaceID,
			)
		}

		filter, err := adapter.hookCatalogFilter(
			t.Context(),
			hooksListInput{},
			scope,
		)
		if err != nil {
			t.Fatalf("hookCatalogFilter(scoped default) error = %v", err)
		}
		if filter.WorkspaceID != "ws-1" || strings.TrimSpace(filter.WorkspaceRoot) == "" {
			t.Fatalf("Hook filter workspace = %#v, want id ws-1 and a canonical root", filter)
		}

		foreignFilter, err := adapter.hookCatalogFilter(
			t.Context(),
			hooksListInput{Workspace: "ws-2"},
			scope,
		)
		if err != nil || foreignFilter.WorkspaceID != "ws-2" {
			t.Fatalf("hookCatalogFilter(foreign) = %#v, %v, want registry-seam resolved ws-2", foreignFilter, err)
		}

		operatorFilter, err := adapter.hookCatalogFilter(
			t.Context(),
			hooksListInput{Workspace: "ws-2"},
			toolspkg.Scope{Operator: true},
		)
		if err != nil {
			t.Fatalf("hookCatalogFilter(operator) error = %v", err)
		}
		if operatorFilter.WorkspaceID != "ws-2" {
			t.Fatalf("Operator hook filter workspace id = %q, want ws-2", operatorFilter.WorkspaceID)
		}

		observer := &nativeObserverStub{}
		registry := newDaemonNativeRegistry(
			t,
			&daemonNativeToolsDeps{
				Observer:   observer,
				Workspaces: nativeTestWorkspaceService(t),
			},
			nativeApproveAllPolicyInputs(),
		)
		_, err = registry.Call(
			t.Context(),
			scope,
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDHooksList,
				Input:  json.RawMessage(`{"workspace":"ws-2"}`),
			},
		)
		requireToolReason(t, err, toolspkg.ErrToolDenied, toolspkg.ReasonWorkspaceAccessDenied)
		_, err = registry.Call(
			t.Context(),
			scope,
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDHooksInfo,
				Input:  json.RawMessage(`{"workspace":"ws-2","name":"hook-a"}`),
			},
		)
		requireToolReason(t, err, toolspkg.ErrToolDenied, toolspkg.ReasonWorkspaceAccessDenied)
		if observer.catalogCall != 0 {
			t.Fatalf("QueryHookCatalog calls = %d, want 0", observer.catalogCall)
		}
	})

	// Invariant: lifecycle binding uses retained registry identity without bypassing access policy.
	t.Run("Should bind missing project lifecycle targets and preserve authorization", func(t *testing.T) {
		t.Parallel()
		for _, id := range []toolspkg.ToolID{toolspkg.ToolIDWorkspaceArchive, toolspkg.ToolIDWorkspaceUnarchive} {
			t.Run("Should bind "+string(id), func(t *testing.T) {
				t.Parallel()
				workspaces := apitest.StubWorkspaceService{
					ResolveFn: func(context.Context, string) (workspacepkg.ResolvedWorkspace, error) {
						return workspacepkg.ResolvedWorkspace{}, workspacepkg.ErrWorkspaceRootMissing
					},
					GetFn: func(_ context.Context, ref string) (workspacepkg.Workspace, error) {
						if ref != "missing-project" && ref != "ws-2" {
							return workspacepkg.Workspace{}, workspacepkg.ErrWorkspaceNotFound
						}
						return workspacepkg.Workspace{ID: "ws-2", RootMissing: true}, nil
					},
				}
				policy := &recordingNativeWorkspaceAccessPolicy{decision: workspaceaccess.Decision{Allowed: false}}
				binder := newNativeWorkspaceInputBinder(workspaces, nativeTestSessionManager("ws-1"), policy, nil)
				descriptor := toolspkg.Descriptor{
					ID: id, Backend: toolspkg.BackendRef{Kind: toolspkg.BackendNativeGo, NativeName: "test"},
					InputSchema: json.RawMessage(`{"type":"object","properties":{"workspace":{"type":"string"}}}`),
				}
				for _, ref := range []string{"missing-project", "ws-2"} {
					input := json.RawMessage(fmt.Sprintf(`{"workspace":%q}`, ref))
					bound, err := binder.BindCallInput(t.Context(), toolspkg.Scope{Operator: true}, descriptor, input)
					if err != nil || string(bound) != `{"workspace":"ws-2"}` {
						t.Fatalf("operator binding = %s, %v", bound, err)
					}
					scope := toolspkg.Scope{SessionID: "sess-1", WorkspaceID: "ws-1", AgentName: "coder"}
					bound, err = binder.BindCallInput(t.Context(), scope, descriptor, input)
					if err != nil {
						t.Fatal(err)
					}
					err = binder.AuthorizeCallInput(t.Context(), scope, descriptor,
						toolspkg.CallRequest{ToolID: id, SessionID: scope.SessionID, Input: bound})
					requireToolReason(t, err, toolspkg.ErrToolDenied, toolspkg.ReasonWorkspaceAccessDenied)
					if policy.last.Target.WorkspaceID != "ws-2" {
						t.Fatalf("authorized target = %#v", policy.last.Target)
					}
				}
				descriptor.ID = toolspkg.ToolIDWorkspaceDescribe
				if _, err := binder.BindCallInput(
					t.Context(),
					toolspkg.Scope{Operator: true},
					descriptor,
					json.RawMessage(
						`{"workspace":"missing-project"}`,
					),
				); !errors.Is(err, workspacepkg.ErrWorkspaceRootMissing) {
					t.Fatalf("runtime binding = %v", err)
				}
			})
		}
	})

	t.Run("Should fail closed for unresolved and global native workspace inputs", func(t *testing.T) {
		t.Parallel()

		descriptor := toolspkg.Descriptor{
			ID:      toolspkg.ToolIDWorkspaceDescribe,
			Backend: toolspkg.BackendRef{Kind: toolspkg.BackendNativeGo, NativeName: "test"},
			InputSchema: json.RawMessage(
				`{"type":"object","properties":{"scope":{"type":"string"},"workspace":{"type":"string"}}}`,
			),
			Toolsets: []toolspkg.ToolsetID{toolspkg.ToolsetIDWorkspace},
		}
		var unavailableBinder *nativeWorkspaceInputBinder
		_, err := unavailableBinder.BindCallInput(
			t.Context(),
			toolspkg.Scope{},
			descriptor,
			json.RawMessage(`{"workspace":"alpha"}`),
		)
		requireToolReason(t, err, toolspkg.ErrToolInvalidInput, toolspkg.ReasonSchemaInvalid)

		binder := newNativeWorkspaceInputBinder(nil, nil, nil, nil)
		descriptor.ID = toolspkg.ToolIDWorkspaceDescribe
		// Binding keeps an aggregate selector. The access policy decides it before the handler runs.
		authorize := func(scope toolspkg.Scope, input json.RawMessage) error {
			bound, err := binder.BindCallInput(t.Context(), scope, descriptor, input)
			if err != nil {
				return err
			}
			return binder.AuthorizeCallInput(t.Context(), scope, descriptor, toolspkg.CallRequest{
				ToolID: descriptor.ID, SessionID: scope.SessionID, Input: bound,
			})
		}
		err = authorize(toolspkg.Scope{}, json.RawMessage(`{"scope":"global"}`))
		requireToolReason(t, err, toolspkg.ErrToolDenied, toolspkg.ReasonWorkspaceAccessDenied)

		for _, test := range []struct {
			name  string
			input json.RawMessage
		}{
			{name: "Should reject inherited global scope", input: json.RawMessage(`{"scope":"global"}`)},
			{
				name:  "Should reject global scope with an explicit home workspace",
				input: json.RawMessage(`{"scope":"global","workspace":"ws-1"}`),
			},
			{
				name:  "Should reject all scope with an explicit home workspace",
				input: json.RawMessage(`{"scope":"all","workspace":"ws-1"}`),
			},
		} {
			t.Run(test.name, func(t *testing.T) {
				t.Parallel()
				err := authorize(
					toolspkg.Scope{SessionID: "sess-1", WorkspaceID: "ws-1", AgentName: "coder"},
					test.input,
				)
				requireToolReason(t, err, toolspkg.ErrToolDenied, toolspkg.ReasonWorkspaceAccessDenied)
			})
		}
	})

	t.Run("Should bind and authorize native workspace inputs through the workspace policy", func(t *testing.T) {
		t.Parallel()

		descriptor := toolspkg.Descriptor{
			ID:      toolspkg.ToolIDWorkspaceDescribe,
			Backend: toolspkg.BackendRef{Kind: toolspkg.BackendNativeGo, NativeName: "test"},
			InputSchema: json.RawMessage(
				`{"type":"object","properties":{"workspace":{"type":"string"}}}`,
			),
			Toolsets: []toolspkg.ToolsetID{toolspkg.ToolsetIDWorkspace},
		}
		scope := toolspkg.Scope{SessionID: "sess-1", WorkspaceID: "ws-1", AgentName: "coder"}
		policy := &recordingNativeWorkspaceAccessPolicy{decision: workspaceaccess.Decision{Allowed: true}}
		binder := newNativeWorkspaceInputBinder(
			nativeTestWorkspaceService(t),
			nativeTestSessionManager("ws-1"),
			policy,
			nil,
		)

		inherited, err := binder.BindCallInput(t.Context(), scope, descriptor, json.RawMessage(`{}`))
		if err != nil {
			t.Fatalf("BindCallInput(inherit) error = %v", err)
		}
		if string(inherited) != `{"workspace":"ws-1"}` {
			t.Fatalf("inherited input = %s, want trusted workspace", inherited)
		}
		foreign, err := binder.BindCallInput(
			t.Context(),
			scope,
			descriptor,
			json.RawMessage(`{"workspace":"ws-2"}`),
		)
		if err != nil {
			t.Fatalf("BindCallInput(foreign) error = %v", err)
		}
		call := toolspkg.CallRequest{ToolID: descriptor.ID, SessionID: "sess-1", Input: foreign}
		if err := binder.AuthorizeCallInput(t.Context(), scope, descriptor, call); err != nil {
			t.Fatalf("AuthorizeCallInput(allow) error = %v", err)
		}
		if policy.calls != 1 || policy.last.Target.WorkspaceID != "ws-2" {
			t.Fatalf("policy calls/request = %d/%#v, want foreign target", policy.calls, policy.last)
		}

		stableWorkspaces := apitest.StubWorkspaceService{ResolveFn: func(
			_ context.Context,
			ref string,
		) (workspacepkg.ResolvedWorkspace, error) {
			switch ref {
			case "ws-home", "home-alias":
				return workspacepkg.ResolvedWorkspace{
					ID:          "registry-home",
					WorkspaceID: "ws-home",
				}, nil
			case "target-alias":
				return workspacepkg.ResolvedWorkspace{
					ID:          "registry-target",
					WorkspaceID: "ws-target",
				}, nil
			default:
				return workspacepkg.ResolvedWorkspace{}, workspacepkg.ErrWorkspaceNotFound
			}
		}}
		stableBinder := newNativeWorkspaceInputBinder(stableWorkspaces, nil, nil, nil)
		stableInput, err := stableBinder.BindCallInput(
			t.Context(),
			toolspkg.Scope{SessionID: "sess-stable", WorkspaceID: "ws-home", AgentName: "coder"},
			descriptor,
			json.RawMessage(`{"workspace":"target-alias"}`),
		)
		if err != nil || string(stableInput) != `{"workspace":"registry-target"}` {
			t.Fatalf("stable workspace input = %s, %v, want registered target id", stableInput, err)
		}

		cache := newWorkspaceAccessConsentCache()
		requester := selectedPermissionRequester(workspaceAccessAllowSessionID)
		consentPolicy := &consentAwareNativeWorkspaceAccessPolicy{cache: cache}
		liveSessions := &apitest.StubSessionManager{StatusFn: func(
			context.Context,
			string,
		) (*session.Info, error) {
			return &session.Info{
				ID:          "sess-1",
				AgentName:   "coder",
				WorkspaceID: "ws-1",
				State:       session.StateActive,
			}, nil
		}}
		promptingBinder := newNativeWorkspaceInputBinder(
			nativeTestWorkspaceService(t),
			liveSessions,
			consentPolicy,
			newWorkspaceAccessPromptBridge(
				func() sessionPermissionRequester { return requester },
				time.Second,
				cache,
				nil,
				nil,
			),
		)
		for attempt := range 2 {
			if err := promptingBinder.AuthorizeCallInput(t.Context(), scope, descriptor, call); err != nil {
				t.Fatalf("AuthorizeCallInput(session consent %d) error = %v", attempt, err)
			}
		}
		if len(requester.requests) != 1 {
			t.Fatalf("permission requests = %d, want one prompt before session consent reuse", len(requester.requests))
		}

		denied := newNativeWorkspaceInputBinder(nil, nil, nil, nil)
		err = denied.AuthorizeCallInput(t.Context(), scope, descriptor, call)
		requireToolReason(t, err, toolspkg.ErrToolDenied, toolspkg.ReasonWorkspaceAccessDenied)

		err = binder.AuthorizeCallInput(t.Context(), toolspkg.Scope{}, descriptor, call)
		requireToolReason(t, err, toolspkg.ErrToolDenied, toolspkg.ReasonWorkspaceAccessDenied)

		statusErr := errors.New("session status unavailable")
		statusFailure := newNativeWorkspaceInputBinder(
			nativeTestWorkspaceService(t),
			&apitest.StubSessionManager{StatusFn: func(context.Context, string) (*session.Info, error) {
				return nil, statusErr
			}},
			policy,
			nil,
		)
		err = statusFailure.AuthorizeCallInput(
			t.Context(),
			scope,
			descriptor,
			toolspkg.CallRequest{
				ToolID:    descriptor.ID,
				SessionID: "sess-1",
				Input:     json.RawMessage(`{"workspace":"ws-1"}`),
			},
		)
		requireToolReason(t, err, toolspkg.ErrToolDenied, toolspkg.ReasonWorkspaceAccessDenied)
		if !errors.Is(err, statusErr) {
			t.Fatalf("AuthorizeCallInput(status failure) error = %v, want preserved status error", err)
		}

		policyErr := errors.New("workspace policy unavailable")
		failingPolicy := &recordingNativeWorkspaceAccessPolicy{err: policyErr}
		policyFailure := newNativeWorkspaceInputBinder(
			nativeTestWorkspaceService(t),
			nativeTestSessionManager("ws-1"),
			failingPolicy,
			nil,
		)
		err = policyFailure.AuthorizeCallInput(t.Context(), scope, descriptor, call)
		requireToolReason(t, err, toolspkg.ErrToolDenied, toolspkg.ReasonWorkspaceAccessDenied)
		if !errors.Is(err, policyErr) {
			t.Fatalf("AuthorizeCallInput(policy failure) error = %v, want preserved policy error", err)
		}

		daemonScope := toolspkg.Scope{
			WorkspaceID: "ws-1",
			AgentName:   loopEffectActorName,
			ActorKind:   string(workspaceaccess.ActorDaemon),
		}
		daemonPolicy := &recordingNativeWorkspaceAccessPolicy{}
		daemonBinder := newNativeWorkspaceInputBinder(
			nativeTestWorkspaceService(t),
			nil,
			daemonPolicy,
			nil,
		)
		daemonSameWorkspaceCall := toolspkg.CallRequest{
			ToolID: descriptor.ID,
			Input:  json.RawMessage(`{"workspace":"ws-1"}`),
		}
		if err := daemonBinder.AuthorizeCallInput(
			t.Context(),
			daemonScope,
			descriptor,
			daemonSameWorkspaceCall,
		); err != nil {
			t.Fatalf("AuthorizeCallInput(daemon same workspace) error = %v", err)
		}
		if daemonPolicy.calls != 0 {
			t.Fatalf("daemon same-workspace policy calls = %d, want zero", daemonPolicy.calls)
		}

		daemonForeignWorkspaceCall := toolspkg.CallRequest{
			ToolID: descriptor.ID,
			Input:  json.RawMessage(`{"workspace":"ws-2"}`),
		}
		err = daemonBinder.AuthorizeCallInput(
			t.Context(),
			daemonScope,
			descriptor,
			daemonForeignWorkspaceCall,
		)
		requireToolReason(t, err, toolspkg.ErrToolDenied, toolspkg.ReasonWorkspaceAccessDenied)
		if daemonPolicy.calls != 1 ||
			daemonPolicy.last.Actor.Kind != workspaceaccess.ActorDaemon ||
			daemonPolicy.last.Actor.WorkspaceID != "ws-1" ||
			daemonPolicy.last.Target.WorkspaceID != "ws-2" {
			t.Fatalf(
				"daemon foreign-workspace policy calls/request = %d/%#v, want daemon ws-1 to ws-2",
				daemonPolicy.calls,
				daemonPolicy.last,
			)
		}

		err = daemonBinder.AuthorizeCallInput(
			t.Context(),
			toolspkg.Scope{
				AgentName: loopEffectActorName,
				ActorKind: string(workspaceaccess.ActorDaemon),
			},
			descriptor,
			daemonSameWorkspaceCall,
		)
		requireToolReason(t, err, toolspkg.ErrToolDenied, toolspkg.ReasonWorkspaceAccessDenied)
		if !strings.Contains(err.Error(), "daemon scope has no workspace id") {
			t.Fatalf("AuthorizeCallInput(daemon missing workspace) error = %v, want missing workspace identity", err)
		}
	})

	t.Run("Should reject foreign workspace inputs for scoped session and skill native tools", func(t *testing.T) {
		t.Parallel()

		manager := &nativeSessionCommandManager{StubSessionManager: *nativeTestSessionManager("ws-1")}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Sessions:   manager,
			Workspaces: nativeTestWorkspaceService(t),
			Skills:     bundledSkills,
		}, nativeApproveAllPolicyInputs())
		scope := toolspkg.Scope{SessionID: "sess-1", WorkspaceID: "ws-1", AgentName: "coder"}

		cases := []struct {
			id    toolspkg.ToolID
			input json.RawMessage
		}{
			{toolspkg.ToolIDSessionList, json.RawMessage("{\"workspace\":\"ws-2\"}")},
			{toolspkg.ToolIDSkillList, json.RawMessage("{\"workspace\":\"ws-2\"}")},
			{toolspkg.ToolIDSkillSearch, json.RawMessage("{\"query\":\"compozy\",\"workspace\":\"ws-2\"}")},
			{toolspkg.ToolIDSkillView, json.RawMessage("{\"name\":\"compozy\",\"workspace\":\"ws-2\"}")},
			{toolspkg.ToolIDCommandList, json.RawMessage("{\"workspace\":\"ws-2\",\"session_id\":\"sess-1\"}")},
		}
		for _, tc := range cases {
			t.Run(tc.id.String(), func(t *testing.T) {
				t.Parallel()

				_, err := registry.Call(
					t.Context(),
					scope,
					toolspkg.CallRequest{ToolID: tc.id, Input: tc.input},
				)
				requireToolReason(t, err, toolspkg.ErrToolDenied, toolspkg.ReasonWorkspaceAccessDenied)
			})
		}
	})

	t.Run("Should keep unavailable read surfaces operator-only with deterministic reasons", func(t *testing.T) {
		t.Parallel()

		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{}, nativeApproveAllPolicyInputs())

		operatorViews, err := registry.List(t.Context(), toolspkg.Scope{Operator: true})
		if err != nil {
			t.Fatalf("Registry.List(operator) error = %v", err)
		}
		requireNativeToolUnavailableReason(t, operatorViews, toolspkg.ToolIDSessionList)
		requireNativeToolUnavailableReason(t, operatorViews, toolspkg.ToolIDSessionCreate)
		requireNativeToolUnavailableReason(t, operatorViews, toolspkg.ToolIDSessionPrompt)
		requireNativeToolUnavailableReason(t, operatorViews, toolspkg.ToolIDSessionInputsList)
		requireNativeToolUnavailableReason(t, operatorViews, toolspkg.ToolIDSessionInputReplace)
		requireNativeToolUnavailableReason(t, operatorViews, toolspkg.ToolIDSessionInputCancel)
		requireNativeToolUnavailableReason(t, operatorViews, toolspkg.ToolIDSessionInputPromote)
		requireNativeToolUnavailableReason(t, operatorViews, toolspkg.ToolIDSessionHealth)
		requireNativeToolUnavailableReason(t, operatorViews, toolspkg.ToolIDAgentHeartbeatStatus)
		requireNativeToolUnavailableReason(t, operatorViews, toolspkg.ToolIDAgentHeartbeatWake)
		requireNativeToolUnavailableReason(t, operatorViews, toolspkg.ToolIDWorkspaceDescribe)
		requireNativeToolUnavailableReason(t, operatorViews, toolspkg.ToolIDProviderModelsList)
		requireNativeToolUnavailableReason(t, operatorViews, toolspkg.ToolIDProviderModelsCurate)
		requireNativeToolUnavailableReason(t, operatorViews, toolspkg.ToolIDListLogs)
		requireNativeToolUnavailableReason(t, operatorViews, toolspkg.ToolIDAutomationJobsList)
		requireNativeToolUnavailableReason(t, operatorViews, toolspkg.ToolIDExtensionsList)
		requireNativeToolUnavailableReason(t, operatorViews, toolspkg.ToolIDResourcesList)
		requireNativeToolUnavailableReason(t, operatorViews, toolspkg.ToolIDMCPStatus)
		requireNativeToolUnavailableReason(t, operatorViews, toolspkg.ToolIDMCPAuthStatus)

		sessionViews, err := registry.List(t.Context(), toolspkg.Scope{SessionID: "sess-1"})
		if err != nil {
			t.Fatalf("Registry.List(session) error = %v", err)
		}
		for _, id := range []toolspkg.ToolID{
			toolspkg.ToolIDSessionList,
			toolspkg.ToolIDSessionCreate,
			toolspkg.ToolIDSessionPrompt,
			toolspkg.ToolIDSessionInputsList,
			toolspkg.ToolIDSessionInputReplace,
			toolspkg.ToolIDSessionInputCancel,
			toolspkg.ToolIDSessionInputPromote,
			toolspkg.ToolIDSessionHealth,
			toolspkg.ToolIDAgentHeartbeatStatus,
			toolspkg.ToolIDAgentHeartbeatWake,
			toolspkg.ToolIDWorkspaceDescribe,
			toolspkg.ToolIDProviderModelsList,
			toolspkg.ToolIDProviderModelsCurate,
			toolspkg.ToolIDListLogs,
			toolspkg.ToolIDAutomationJobsList,
			toolspkg.ToolIDExtensionsList,
			toolspkg.ToolIDMCPAuthStatus,
		} {
			if nativeToolViewByID(sessionViews, id) != nil {
				t.Fatalf("session projection leaked unavailable tool %s", id)
			}
		}
	})

	t.Run("Should require runtime selection capability for runtime mutation tools", func(t *testing.T) {
		t.Parallel()

		managerWithoutRuntimeSelection := struct{ SessionManager }{}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Sessions: managerWithoutRuntimeSelection,
		}, nativeApproveAllPolicyInputs())
		views, err := registry.List(t.Context(), toolspkg.Scope{Operator: true})
		if err != nil {
			t.Fatalf("Registry.List(operator) error = %v", err)
		}
		requireNativeToolAvailable(t, views, toolspkg.ToolIDSessionPrompt)
		requireNativeToolUnavailableReason(t, views, toolspkg.ToolIDSessionRuntimeSet)
		requireNativeToolUnavailableReason(t, views, toolspkg.ToolIDSessionRuntimeClear)
	})

	t.Run("Should mark workspace describe unavailable without hiding lighter workspace reads", func(t *testing.T) {
		t.Parallel()

		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Workspaces: apitest.StubWorkspaceService{},
		}, nativeApproveAllPolicyInputs())

		operatorViews, err := registry.List(t.Context(), toolspkg.Scope{Operator: true})
		if err != nil {
			t.Fatalf("Registry.List(operator) error = %v", err)
		}
		requireNativeToolAvailable(t, operatorViews, toolspkg.ToolIDWorkspaceList)
		requireNativeToolAvailable(t, operatorViews, toolspkg.ToolIDWorkspaceInfo)
		requireNativeToolUnavailableReason(t, operatorViews, toolspkg.ToolIDWorkspaceDescribe)

		sessionViews, err := registry.List(t.Context(), toolspkg.Scope{SessionID: "sess-1"})
		if err != nil {
			t.Fatalf("Registry.List(session) error = %v", err)
		}
		requireNativeViewContains(t, sessionViews, toolspkg.ToolIDWorkspaceList)
		requireNativeViewContains(t, sessionViews, toolspkg.ToolIDWorkspaceInfo)
		requireNativeViewExcludes(t, sessionViews, toolspkg.ToolIDWorkspaceDescribe)
	})

	t.Run("Should reject schema-invalid input for every native built-in before service calls", func(t *testing.T) {
		t.Parallel()

		catalog := &nativeModelCatalogService{}
		settingsService := &nativeProviderModelSettingsService{}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Skills: bundledSkills,

			Automation:   apitest.StubAutomationManager{},
			ModelCatalog: catalog,
			Settings: func() core.SettingsService {
				return settingsService
			},
			MCPAuth: func() toolspkg.MCPAuthStatusProvider {
				return &nativeMCPAuthStatusProvider{}
			},
		}, nativeApproveAllPolicyInputs())

		cases := []struct {
			id    toolspkg.ToolID
			input json.RawMessage
		}{
			{toolspkg.ToolIDToolList, json.RawMessage(`{"limit":"bad"}`)},
			{toolspkg.ToolIDToolSearch, json.RawMessage(`{"query":7}`)},
			{toolspkg.ToolIDToolInfo, json.RawMessage(`{"tool_id":7}`)},
			{toolspkg.ToolIDSkillList, json.RawMessage(`{"limit":"bad"}`)},
			{toolspkg.ToolIDSkillSearch, json.RawMessage(`{"query":7}`)},
			{toolspkg.ToolIDSkillView, json.RawMessage(`{"name":7}`)},

			{toolspkg.ToolIDAutomationJobsList, json.RawMessage(`{"limit":"bad"}`)},
			{toolspkg.ToolIDAutomationJobsGet, json.RawMessage(`{"job_id":7}`)},
			{toolspkg.ToolIDMCPAuthStatus, json.RawMessage(`{"server_name":7}`)},
			{
				toolspkg.ToolIDAutomationJobsCreate,
				json.RawMessage(
					`{"scope":"global","name":"daily","agent_name":"codex","prompt":"run","schedule":"bad"}`,
				),
			},
			{
				toolspkg.ToolIDAutomationTriggersCreate,
				json.RawMessage(
					`{"scope":"global","name":"event","agent_name":"codex","prompt":"run","event":"session.created","filter":"bad"}`,
				),
			},
			{toolspkg.ToolIDAutomationRunsList, json.RawMessage(`{"limit":"bad"}`)},
			{toolspkg.ToolIDAutomationRunsGet, json.RawMessage(`{"run_id":7}`)},
			{toolspkg.ToolIDProviderModelsList, json.RawMessage("{\"provider_id\":7}")},
			{toolspkg.ToolIDProviderModelsRefresh, json.RawMessage("{\"source_id\":7}")},
			{toolspkg.ToolIDProviderModelsStatus, json.RawMessage("{\"provider_id\":7}")},
			{toolspkg.ToolIDProviderModelsCurate, json.RawMessage("{\"provider_id\":7,\"model_id\":true}")},
		}

		for _, tc := range cases {
			t.Run(tc.id.String(), func(t *testing.T) {
				_, err := registry.Call(
					t.Context(),
					toolspkg.Scope{Operator: true},
					toolspkg.CallRequest{ToolID: tc.id, Input: tc.input},
				)
				if !errors.Is(err, toolspkg.ErrToolInvalidInput) {
					t.Fatalf("Registry.Call(%s) error = %v, want ErrToolInvalidInput", tc.id, err)
				}
			})
		}
		if got := catalog.totalCalls(); got != 0 {
			t.Fatalf("model catalog calls = %d, want 0", got)
		}
		if got := settingsService.calls; got != 0 {
			t.Fatalf("provider model curation calls = %d, want 0", got)
		}
	})

	t.Run("Should read provider model catalog tools through the model catalog service boundary", func(t *testing.T) {
		t.Parallel()

		now := time.Date(2026, 5, 12, 9, 0, 0, 0, time.UTC)
		catalog := &nativeModelCatalogService{
			models: []modelcatalog.Model{{
				ProviderID:        "codex",
				ModelID:           "gpt-5.4",
				DisplayName:       "GPT-5.4",
				Available:         new(true),
				AvailabilityState: modelcatalog.AvailabilityStateAvailableLive,
				RefreshedAt:       now,
				Sources: []modelcatalog.SourceRef{{
					SourceID:    modelcatalog.SourceIDConfig,
					SourceKind:  modelcatalog.SourceKindConfig,
					Priority:    modelcatalog.PriorityConfig,
					RefreshedAt: now,
				}},
			}},
			statuses: []modelcatalog.SourceStatus{{
				SourceID:     modelcatalog.SourceIDConfig,
				SourceKind:   modelcatalog.SourceKindConfig,
				ProviderID:   "codex",
				Priority:     modelcatalog.PriorityConfig,
				LastRefresh:  now,
				LastSuccess:  now,
				RefreshState: modelcatalog.RefreshStateSucceeded,
				RowCount:     1,
			}},
		}
		settingsService := &nativeProviderModelSettingsService{
			result: settingspkg.ProviderModelCurationResult{
				Model: modelcatalog.Model{
					ProviderID:             "codex",
					ModelID:                "gpt-5.6-sol",
					Hidden:                 true,
					DefaultReasoningEffort: new(modelcatalog.ReasoningEffortMax),
				},
				DefaultSpeed: speedpkg.SpeedFast,
				Apply: settingspkg.ApplyResult{
					Applied: true,
					Record: settingspkg.ApplyRecord{
						ID:         "cfgapp-native-curate",
						Lifecycle:  lifecycle.Live,
						Generation: 3,
					},
				},
			},
		}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			ModelCatalog: catalog,
			// Production wires the profile store; an unresolvable scope profile is a tool error.
			Profiles: selectionProfileNames{"profile-marketing": "marketing"},
			// Workspace-scoped calls filter with the workspace's effective config.
			WorkspaceResolver: &selectionConfigResolver{
				workspace: compozyconfig.DefaultWithHome(compozyconfig.HomePaths{}),
			},
			Settings: func() core.SettingsService {
				return settingsService
			},
		}, nativeApproveAllPolicyInputs())
		catalogScope := toolspkg.Scope{
			Operator: true, ProfileID: "profile-marketing", WorkspaceID: "ws-marketing",
		}

		listResult, err := registry.Call(
			t.Context(),
			catalogScope,
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDProviderModelsList,
				Input: json.RawMessage(
					`{"provider_id":"codex","source_id":"config","view":"all","include_stale":true}`,
				),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(provider_models_list) error = %v", err)
		}
		requireNativeStructuredContains(t, listResult, []byte(`"provider_id":"codex"`))
		requireNativeStructuredContains(t, listResult, []byte(`"model_id":"gpt-5.4"`))
		if catalog.listCalls != 1 ||
			catalog.lastList.ProviderID != "codex" ||
			catalog.lastList.SourceID != modelcatalog.SourceIDConfig ||
			catalog.lastList.View != modelcatalog.CatalogViewAll ||
			catalog.lastList.Refresh ||
			!catalog.lastList.IncludeStale ||
			catalog.lastList.ExecutionContext.Scope != modelcatalog.ExecutionScopeWorkspace ||
			catalog.lastList.ExecutionContext.ProfileID != "profile-marketing" ||
			catalog.lastList.ExecutionContext.WorkspaceID != "ws-marketing" {
			t.Fatalf("ListModels options = %#v after %d calls", catalog.lastList, catalog.listCalls)
		}

		_, err = registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDProviderModelsList,
				Input:  json.RawMessage(`{"refresh":true}`),
			},
		)
		if !errors.Is(err, toolspkg.ErrToolInvalidInput) {
			t.Fatalf("Registry.Call(provider_models_list refresh) error = %v, want ErrToolInvalidInput", err)
		}
		if catalog.listCalls != 1 {
			t.Fatalf("ListModels calls = %d, want unchanged after refresh input", catalog.listCalls)
		}

		refreshResult, err := registry.Call(
			t.Context(),
			catalogScope,
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDProviderModelsRefresh,
				Input: json.RawMessage(
					`{"provider_id":"codex","source_id":"config","force":true,"request_id":"req-1"}`,
				),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(provider_models_refresh) error = %v", err)
		}
		requireNativeStructuredContains(t, refreshResult, []byte(`"source_id":"config"`))
		if catalog.refreshCalls != 1 ||
			catalog.lastRefresh.ProviderID != "codex" ||
			catalog.lastRefresh.SourceID != modelcatalog.SourceIDConfig ||
			!catalog.lastRefresh.Force ||
			catalog.lastRefresh.RequestID != "req-1" ||
			catalog.lastRefresh.ExecutionContext.Scope != modelcatalog.ExecutionScopeWorkspace ||
			catalog.lastRefresh.ExecutionContext.ProfileID != "profile-marketing" ||
			catalog.lastRefresh.ExecutionContext.WorkspaceID != "ws-marketing" {
			t.Fatalf("Refresh options = %#v after %d calls", catalog.lastRefresh, catalog.refreshCalls)
		}

		statusResult, err := registry.Call(
			t.Context(),
			catalogScope,
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDProviderModelsStatus,
				Input:  json.RawMessage(`{"provider_id":"codex"}`),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(provider_models_status) error = %v", err)
		}
		requireNativeStructuredContains(t, statusResult, []byte(`"refresh_state":"succeeded"`))
		if catalog.statusCalls != 1 || catalog.lastStatus.ProviderID != "codex" ||
			catalog.lastStatus.ExecutionContext.Scope != modelcatalog.ExecutionScopeWorkspace ||
			catalog.lastStatus.ExecutionContext.ProfileID != "profile-marketing" ||
			catalog.lastStatus.ExecutionContext.WorkspaceID != "ws-marketing" {
			t.Fatalf("ListSourceStatus options = %#v after %d calls", catalog.lastStatus, catalog.statusCalls)
		}

		curateResult, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDProviderModelsCurate,
				Input: json.RawMessage(
					`{"provider_id":"codex","model_id":"gpt-5.6-sol","hidden":true,"default_effort":"max","default_speed":"fast"}`,
				),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(provider_models_curate) error = %v", err)
		}
		requireNativeStructuredContains(t, curateResult, []byte(`"model_id":"gpt-5.6-sol"`))
		requireNativeStructuredContains(t, curateResult, []byte(`"hidden":true`))
		requireNativeStructuredContains(t, curateResult, []byte(`"default_speed":"fast"`))
		if settingsService.calls != 1 ||
			settingsService.lastRequest.ProviderID != "codex" ||
			settingsService.lastRequest.ModelID != "gpt-5.6-sol" ||
			settingsService.lastRequest.Hidden == nil ||
			!*settingsService.lastRequest.Hidden ||
			settingsService.lastRequest.DefaultReasoningEffort == nil ||
			*settingsService.lastRequest.DefaultReasoningEffort != "max" ||
			settingsService.lastRequest.DefaultSpeed == nil ||
			*settingsService.lastRequest.DefaultSpeed != speedpkg.SpeedFast {
			t.Fatalf("curation request = %#v after %d calls", settingsService.lastRequest, settingsService.calls)
		}

		_, err = registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDProviderModelsList,
				Input:  json.RawMessage(`{"provider_id":"Bad Provider"}`),
			},
		)
		if !errors.Is(err, toolspkg.ErrToolInvalidInput) {
			t.Fatalf("Registry.Call(provider_models_list invalid provider) error = %v, want ErrToolInvalidInput", err)
		}
		if catalog.listCalls != 1 {
			t.Fatalf("ListModels calls = %d, want unchanged after invalid provider", catalog.listCalls)
		}
		_, err = registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDProviderModelsList,
				Input:  json.RawMessage(`{"view":"recent"}`),
			},
		)
		if !errors.Is(err, toolspkg.ErrToolInvalidInput) {
			t.Fatalf("Registry.Call(provider_models_list invalid view) error = %v, want ErrToolInvalidInput", err)
		}
		if catalog.listCalls != 1 {
			t.Fatalf("ListModels calls = %d, want unchanged after invalid view", catalog.listCalls)
		}
		_, err = registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDProviderModelsRefresh,
				Input:  json.RawMessage(`{"source_id":"bad source"}`),
			},
		)
		if !errors.Is(err, toolspkg.ErrToolInvalidInput) {
			t.Fatalf("Registry.Call(provider_models_refresh invalid source) error = %v, want ErrToolInvalidInput", err)
		}
		if catalog.refreshCalls != 1 {
			t.Fatalf("Refresh calls = %d, want unchanged after invalid source", catalog.refreshCalls)
		}
		_, err = registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDProviderModelsStatus,
				Input:  json.RawMessage(`{"provider_id":"Bad Provider"}`),
			},
		)
		if !errors.Is(err, toolspkg.ErrToolInvalidInput) {
			t.Fatalf("Registry.Call(provider_models_status invalid provider) error = %v, want ErrToolInvalidInput", err)
		}
		if catalog.statusCalls != 1 {
			t.Fatalf("Status calls = %d, want unchanged after invalid provider", catalog.statusCalls)
		}
	})

	t.Run("Should map provider model service failures to native tool errors", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name string
			id   toolspkg.ToolID
			mut  func(*nativeModelCatalogService)
			want toolspkg.ErrorCode
		}{
			{
				name: "list backend failure",
				id:   toolspkg.ToolIDProviderModelsList,
				mut: func(catalog *nativeModelCatalogService) {
					catalog.listErr = errors.New("catalog read failed")
				},
				want: toolspkg.ErrorCodeBackendFailed,
			},
			{
				name: "refresh unavailable",
				id:   toolspkg.ToolIDProviderModelsRefresh,
				mut: func(catalog *nativeModelCatalogService) {
					catalog.refreshErr = modelcatalog.ErrAllSourcesFailed
				},
				want: toolspkg.ErrorCodeUnavailable,
			},
			{
				name: "status backend failure",
				id:   toolspkg.ToolIDProviderModelsStatus,
				mut: func(catalog *nativeModelCatalogService) {
					catalog.statusErr = errors.New("status read failed")
				},
				want: toolspkg.ErrorCodeBackendFailed,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				catalog := &nativeModelCatalogService{}
				tc.mut(catalog)
				registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
					ModelCatalog: catalog,
				}, nativeApproveAllPolicyInputs())
				_, err := registry.Call(
					t.Context(),
					toolspkg.Scope{Operator: true},
					toolspkg.CallRequest{ToolID: tc.id},
				)
				requireToolCode(t, err, tc.want)
			})
		}
	})

	t.Run("Should preserve model_not_found from provider model curation", func(t *testing.T) {
		t.Parallel()

		cause := errors.New("provider model codex/missing was not found")
		item := diagnostics.NewItem(diagnostics.ItemSpec{
			ID:            "provider.models.model_not_found",
			Code:          diagnosticcontract.CodeModelNotFound,
			Category:      diagnosticcontract.CategoryProvider,
			Title:         "Provider model not found",
			Message:       cause.Error(),
			Severity:      diagnosticcontract.SeverityError,
			DataFreshness: diagnosticcontract.FreshnessLive,
		})
		settingsService := &nativeProviderModelSettingsService{
			err: diagnostics.NewStructuredError(item, cause),
		}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			ModelCatalog: &nativeModelCatalogService{},
			Settings: func() core.SettingsService {
				return settingsService
			},
		}, nativeApproveAllPolicyInputs())

		_, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDProviderModelsCurate,
				Input:  json.RawMessage(`{"provider_id":"codex","model_id":"missing"}`),
			},
		)
		requireToolCode(t, err, toolspkg.ErrorCodeModelNotFound)
		if !errors.Is(err, toolspkg.ErrToolInvalidInput) {
			t.Fatalf("Registry.Call(provider_models_curate missing) error = %v, want ErrToolInvalidInput", err)
		}
	})

	t.Run("Should require approval for mutating tools under approve-reads policy", func(t *testing.T) {
		t.Parallel()

		catalog := &nativeModelCatalogService{}
		settingsService := &nativeProviderModelSettingsService{}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			ModelCatalog: catalog,
			Settings: func() core.SettingsService {
				return settingsService
			},
		}, toolspkg.PolicyInputs{
			SystemPermissionMode: toolspkg.PermissionModeApproveReads,
			ApprovalAvailable:    false,
		})

		_, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDProviderModelsRefresh,
				Input:  json.RawMessage(`{"provider_id":"codex"}`),
			},
		)
		if !errors.Is(err, toolspkg.ErrToolApprovalRequired) {
			t.Fatalf(
				"Registry.Call(provider_models_refresh approve-reads) error = %v, want ErrToolApprovalRequired",
				err,
			)
		}
		if catalog.refreshCalls != 0 {
			t.Fatalf("Refresh calls = %d, want 0", catalog.refreshCalls)
		}

		_, err = registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDProviderModelsCurate,
				Input:  json.RawMessage(`{"provider_id":"codex","model_id":"gpt-5.6-sol"}`),
			},
		)
		if !errors.Is(err, toolspkg.ErrToolApprovalRequired) {
			t.Fatalf(
				"Registry.Call(provider_models_curate approve-reads) error = %v, want ErrToolApprovalRequired",
				err,
			)
		}
		if settingsService.calls != 0 {
			t.Fatalf("ApplyProviderModelCuration calls = %d, want 0", settingsService.calls)
		}
	})

	t.Run("Should mutate allowed config paths and reject guarded config paths", func(t *testing.T) {
		t.Parallel()

		homePaths := testHomePaths(t)
		globalTarget, err := compozyconfig.ResolveConfigWriteTarget(homePaths, "", compozyconfig.WriteScopeUser, "")
		if err != nil {
			t.Fatalf("ResolveConfigWriteTarget() error = %v", err)
		}
		if _, err := compozyconfig.EditConfigOverlay(
			homePaths,
			"",
			globalTarget,
			func(editor *compozyconfig.OverlayEditor) error {
				return editor.SetTable([]string{"providers", "codex"}, map[string]any{
					"command":            "codex-acp",
					"auth_login_command": "codex login --token native-login-secret",
				})
			},
		); err != nil {
			t.Fatalf("EditConfigOverlay(provider fixture) error = %v", err)
		}
		settingsService := &nativeConfigSettingsService{
			result: settingspkg.ApplyResult{
				Applied:    true,
				NextAction: lifecycle.NextActionNone,
				Record: settingspkg.ApplyRecord{
					ID:         "cfgapp-native-marketplace",
					ActiveHash: "sha256:active-marketplace",
					Generation: 7,
					Lifecycle:  lifecycle.Live,
					Status:     lifecycle.StatusApplied,
				},
			},
		}
		loopInputWorkspace := t.TempDir()
		loopWorkspaceResolver := loopCatalogWorkspaceResolverForTest(
			t,
			"ws-config",
			loopInputWorkspace,
			time.Date(2026, 8, 19, 0, 0, 0, 0, time.UTC),
		)
		loopDefaultsService := &daemonLoopAPIService{
			homePaths:         homePaths,
			workspaceResolver: loopWorkspaceResolver,
			resolver: looppkg.DefinitionResolverFunc(func(
				context.Context,
				looppkg.WorkspaceID,
				string,
				string,
			) (*looppkg.ResolvedDefinition, error) {
				return &looppkg.ResolvedDefinition{Definition: dsl.Definition{
					Meta: dsl.Meta{Name: "review-and-fix"},
					Inputs: map[string]dsl.Input{
						"auto_commit": {Type: dsl.InputTypeBoolean},
						"runtime":     {Type: dsl.InputTypeRuntime},
					},
				}}, nil
			}),
		}
		var guardedWorkspaceRoot string
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			HomePaths: homePaths,
			Workspaces: apitest.StubWorkspaceService{
				ResolveFn: func(_ context.Context, ref string) (workspacepkg.ResolvedWorkspace, error) {
					switch ref {
					case "ws-config", loopInputWorkspace:
						return workspacepkg.ResolvedWorkspace{
							ID: "ws-config", RootDir: loopInputWorkspace,
							WorkspaceID: "ws-config",
						}, nil
					case "ws-guarded", guardedWorkspaceRoot:
						return workspacepkg.ResolvedWorkspace{
							ID: "ws-guarded", RootDir: guardedWorkspaceRoot,
							WorkspaceID: "ws-guarded",
						}, nil
					default:
						return workspacepkg.ResolvedWorkspace{}, workspacepkg.ErrWorkspaceNotFound
					}
				},
			},
			Settings: func() core.SettingsService {
				return settingsService
			},
			Loops: func() core.LoopService {
				return loopDefaultsService
			},
		}, nativeApproveAllPolicyInputs())

		for _, id := range []toolspkg.ToolID{toolspkg.ToolIDConfigGet, toolspkg.ToolIDConfigSet, toolspkg.ToolIDConfigUnset} {
			t.Run("Should reject removed config path for "+string(id), func(t *testing.T) {
				input := json.RawMessage(`{"path":"agents.stays_on.max_proposals"}`)
				if id == toolspkg.ToolIDConfigSet {
					input = json.RawMessage(`{"path":"agents.stays_on.max_proposals","scope":"user","value":3}`)
				}
				if id == toolspkg.ToolIDConfigUnset {
					input = json.RawMessage(`{"path":"agents.stays_on.max_proposals","scope":"user"}`)
				}
				_, err := registry.Call(
					t.Context(),
					toolspkg.Scope{Operator: true},
					toolspkg.CallRequest{ToolID: id, Input: input},
				)
				if err == nil || !strings.Contains(err.Error(), "agents.always_on.max_proposals") {
					t.Fatalf("%s removed path error = %v", id, err)
				}
			})
		}

		for _, toolID := range []toolspkg.ToolID{
			toolspkg.ToolIDConfigShow,
			toolspkg.ToolIDConfigList,
			toolspkg.ToolIDConfigDiff,
		} {
			result, readErr := registry.Call(
				t.Context(),
				toolspkg.Scope{Operator: true},
				toolspkg.CallRequest{ToolID: toolID, Input: json.RawMessage(`{}`)},
			)
			if readErr != nil {
				t.Fatalf("Registry.Call(%s) error = %v", toolID, readErr)
			}
			requireNativeStructuredExcludes(t, result, []byte("native-login-secret"))
			requireNativeStructuredExcludes(t, result, []byte("codex login --token"))
		}
		loginGetResult, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDConfigGet,
				Input:  json.RawMessage(`{"path":"providers.codex.auth_login_command"}`),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(config_get provider login) error = %v", err)
		}
		requireNativeStructuredContains(t, loginGetResult, []byte(compozyconfig.RedactedValue()))
		requireNativeStructuredContains(t, loginGetResult, []byte(`"redacted":true`))
		requireNativeStructuredExcludes(t, loginGetResult, []byte("native-login-secret"))

		_, err = registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDConfigSet,
				Input:  json.RawMessage(`{"path":"defaults.agent","value":"planner"}`),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(config_set allowed) error = %v", err)
		}
		cfg, err := compozyconfig.LoadForHome(homePaths)
		if err != nil {
			t.Fatalf("LoadForHome() error = %v", err)
		}
		if cfg.Defaults.Agent != "planner" {
			t.Fatalf("Defaults.Agent = %q, want planner", cfg.Defaults.Agent)
		}
		_, err = registry.Call(t.Context(), toolspkg.Scope{Operator: true}, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDConfigSet,
			Input: json.RawMessage(
				`{"path":"providers.codex.session_env","value":{"GH_TOKEN":"env:DECLARED_TOKEN","SSH_AUTH_SOCK":{"ref":"env:SSH_AUTH_SOCK","required":false}}}`,
			),
		})
		if err != nil {
			t.Fatalf("config_set session_env: %v", err)
		}
		cfg, err = compozyconfig.LoadForHome(homePaths)
		if err != nil {
			t.Fatal(err)
		}
		declarations := cfg.Providers["codex"].SessionEnv
		if declarations["SSH_AUTH_SOCK"].Ref != "env:SSH_AUTH_SOCK" {
			t.Fatal("optional socket declaration was not persisted")
		}
		if declarations["GH_TOKEN"].Ref != "env:DECLARED_TOKEN" || !declarations["GH_TOKEN"].Required ||
			declarations["SSH_AUTH_SOCK"].Required {
			t.Fatalf("persisted declarations: %#v", declarations)
		}
		_, err = registry.Call(t.Context(), toolspkg.Scope{Operator: true}, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDConfigSet,
			Input:  json.RawMessage(`{"path":"providers.codex.session_env.GH_TOKEN","value":"private-literal-canary"}`),
		})
		if !errors.Is(err, toolspkg.ErrToolInvalidInput) {
			t.Fatalf("literal declaration error = %v, want invalid input", err)
		}
		if strings.Contains(err.Error(), "private-literal-canary") {
			t.Fatal("literal leaked in diagnostic")
		}

		loopInputPath := "loops.inputs.review-and-fix.auto_commit"
		_, err = registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDConfigSet,
				Input: json.RawMessage(fmt.Sprintf(
					`{"path":%q,"value":false,"scope":"workspace","workspace":%q}`,
					loopInputPath,
					loopInputWorkspace,
				)),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(config_set Loop input default) error = %v", err)
		}
		loopInputResult, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDConfigGet,
				Input: json.RawMessage(fmt.Sprintf(
					`{"path":%q,"workspace":%q}`,
					loopInputPath,
					loopInputWorkspace,
				)),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(config_get Loop input default) error = %v", err)
		}
		requireNativeStructuredContains(t, loopInputResult, []byte(`"value":false`))
		loopRuntimePath := "loops.inputs.review-and-fix.runtime"
		_, err = registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDConfigSet,
				Input: json.RawMessage(fmt.Sprintf(
					`{"path":%q,"value":{"provider":"codex","model":"gpt-5.6","reasoning":"high"},"scope":"workspace","workspace":%q}`,
					loopRuntimePath,
					loopInputWorkspace,
				)),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(config_set Loop runtime input default) error = %v", err)
		}
		loopRuntimeResult, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDConfigGet,
				Input: json.RawMessage(fmt.Sprintf(
					`{"path":%q,"workspace":%q}`,
					loopRuntimePath+".provider",
					loopInputWorkspace,
				)),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(config_get Loop runtime provider default) error = %v", err)
		}
		requireNativeStructuredContains(t, loopRuntimeResult, []byte(`"value":"codex"`))
		loopRuntimeResult, err = registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDConfigGet,
				Input: json.RawMessage(fmt.Sprintf(
					`{"path":%q,"workspace":%q}`,
					loopRuntimePath+".reasoning",
					loopInputWorkspace,
				)),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(config_get Loop runtime reasoning default) error = %v", err)
		}
		requireNativeStructuredContains(t, loopRuntimeResult, []byte(`"value":"high"`))
		unsetLoopInputResult, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDConfigUnset,
				Input: json.RawMessage(fmt.Sprintf(
					`{"path":%q,"scope":"workspace","workspace":%q}`,
					loopInputPath,
					loopInputWorkspace,
				)),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(config_unset Loop input default) error = %v", err)
		}
		requireNativeStructuredContains(t, unsetLoopInputResult, []byte(`"deleted":true`))
		_, err = registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDConfigGet,
				Input: json.RawMessage(fmt.Sprintf(
					`{"path":%q,"workspace":%q}`,
					loopInputPath,
					loopInputWorkspace,
				)),
			},
		)
		requireToolReason(
			t,
			err,
			toolspkg.ErrToolNotFound,
			toolspkg.ReasonConfigPathNotFound,
		)
		if !strings.Contains(err.Error(), fmt.Sprintf("config path %q not found", loopInputPath)) {
			t.Fatalf("config_get missing path error = %v, want path-specific diagnostic", err)
		}

		_, err = registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDConfigSet,
				Input:  json.RawMessage(`{"path":"roles.auto_title.model","value":"claude-haiku-4-5"}`),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(config_set auto-title role model) error = %v", err)
		}
		cfg, err = compozyconfig.LoadForHome(homePaths)
		if err != nil {
			t.Fatalf("LoadForHome(after auto-title role model) error = %v", err)
		}
		if cfg.Roles.AutoTitle.Model != "claude-haiku-4-5" {
			t.Fatalf("Roles.AutoTitle.Model = %q, want claude-haiku-4-5", cfg.Roles.AutoTitle.Model)
		}
		autoTitleRoleResult, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDConfigGet,
				Input:  json.RawMessage(`{"path":"roles.auto_title.model"}`),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(config_get auto-title role model) error = %v", err)
		}
		requireNativeStructuredContains(t, autoTitleRoleResult, []byte(`"claude-haiku-4-5"`))

		rolesTableInput := json.RawMessage(
			`{"path":"roles","value":{"auto_title":{"enabled":true,"fallback_chain":[{"provider":"codex","model":"gpt-5-mini","reasoning_effort":"medium"}]}}}`,
		)
		_, err = registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDConfigSet,
				Input:  rolesTableInput,
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(config_set roles table) error = %v; cause = %v", err, errors.Unwrap(err))
		}
		cfg, err = compozyconfig.LoadForHome(homePaths)
		if err != nil {
			t.Fatalf("LoadForHome(after roles table) error = %v", err)
		}
		if got := cfg.Roles.AutoTitle.FallbackChain; len(got) != 1 ||
			got[0].Provider != "codex" || got[0].Model != "gpt-5-mini" {
			t.Fatalf("Roles.AutoTitle.FallbackChain = %#v, want structured fallback", got)
		}
		autoTitleEnabledResult, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDConfigGet,
				Input:  json.RawMessage(`{"path":"roles.auto_title.enabled"}`),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(config_get auto_title enabled) error = %v", err)
		}
		requireNativeStructuredContains(
			t,
			autoTitleEnabledResult,
			[]byte(`"path":"roles.auto_title.enabled"`),
		)

		goalResult, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDConfigSet,
				Input:  json.RawMessage(`{"path":"goals.context_nudge_ratio","value":0.0}`),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(config_set Goal ratio) error = %v", err)
		}
		cfg, err = compozyconfig.LoadForHome(homePaths)
		if err != nil {
			t.Fatalf("LoadForHome(after Goal ratio) error = %v", err)
		}
		if cfg.Goals.ContextNudgeRatio != 0 {
			t.Fatalf("Goals.ContextNudgeRatio = %v, want explicit zero", cfg.Goals.ContextNudgeRatio)
		}
		requireNativeStructuredContains(t, goalResult, []byte(`"restart-required"`))

		capacityResult, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDConfigSet,
				Input: json.RawMessage(
					`{"path":"loops.max_active_executions_per_workspace","value":8}`,
				),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(config_set loops workspace capacity) error = %v", err)
		}
		cfg, err = compozyconfig.LoadForHome(homePaths)
		if err != nil {
			t.Fatalf("LoadForHome(after loops workspace capacity) error = %v", err)
		}
		if cfg.Loops.ActiveExecutionLimit() != 8 {
			t.Fatalf(
				"Loops.ActiveExecutionLimit() = %d, want 8",
				cfg.Loops.ActiveExecutionLimit(),
			)
		}
		requireNativeStructuredContains(t, capacityResult, []byte(`"restart-required"`))
		requireNativeStructuredContains(t, capacityResult, []byte(`"next_action":"restart-daemon"`))

		marketplaceResult, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDConfigSet,
				Input:  json.RawMessage(`{"path":"marketplace.catalog.timeout","value":"3s"}`),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(config_set Marketplace timeout) error = %v", err)
		}
		cfg, err = compozyconfig.LoadForHome(homePaths)
		if err != nil {
			t.Fatalf("LoadForHome(after Marketplace timeout) error = %v", err)
		}
		if cfg.Marketplace.Catalog.Timeout != "3s" {
			t.Fatalf("Marketplace.Catalog.Timeout = %q, want 3s", cfg.Marketplace.Catalog.Timeout)
		}
		requireNativeStructuredContains(t, marketplaceResult, []byte(`"applied":true`))
		requireNativeStructuredContains(t, marketplaceResult, []byte(`"apply_record_id":"cfgapp-native-marketplace"`))
		requireNativeStructuredContains(t, marketplaceResult, []byte(`"active_generation":7`))
		if settingsService.reloadCalls != 4 {
			t.Fatalf("Settings.Reload calls = %d, want 4", settingsService.reloadCalls)
		}

		guardedWorkspaceRoot = t.TempDir()
		for _, toolID := range []toolspkg.ToolID{toolspkg.ToolIDConfigSet, toolspkg.ToolIDConfigUnset} {
			input := map[string]any{
				"path":      "marketplace.catalog.timeout",
				"scope":     "workspace",
				"workspace": guardedWorkspaceRoot,
			}
			if toolID == toolspkg.ToolIDConfigSet {
				input["value"] = "4s"
			}
			encoded, marshalErr := json.Marshal(input)
			if marshalErr != nil {
				t.Fatalf("json.Marshal(%s input) error = %v", toolID, marshalErr)
			}
			_, err = registry.Call(
				t.Context(),
				toolspkg.Scope{Operator: true},
				toolspkg.CallRequest{ToolID: toolID, Input: encoded},
			)
			requireToolReason(t, err, toolspkg.ErrToolDenied, toolspkg.ReasonConfigScopeNotAllowed)
		}
		workspaceConfig := filepath.Join(guardedWorkspaceRoot, compozyconfig.DirName, compozyconfig.ConfigName)
		if _, statErr := os.Stat(workspaceConfig); !os.IsNotExist(statErr) {
			t.Fatalf("workspace config stat error = %v, want no file", statErr)
		}

		_, err = registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDConfigSet,
				Input:  json.RawMessage(`{"path":"marketplace.catalog.timeout","value":"0s"}`),
			},
		)
		if !errors.Is(err, toolspkg.ErrToolInvalidInput) {
			t.Fatalf("Registry.Call(config_set invalid Marketplace timeout) error = %v, want ErrToolInvalidInput", err)
		}
		cfg, err = compozyconfig.LoadForHome(homePaths)
		if err != nil {
			t.Fatalf("LoadForHome(after invalid Marketplace timeout) error = %v", err)
		}
		if cfg.Marketplace.Catalog.Timeout != "3s" {
			t.Fatalf("Marketplace.Catalog.Timeout after invalid write = %q, want 3s", cfg.Marketplace.Catalog.Timeout)
		}

		unsetResult, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDConfigUnset,
				Input:  json.RawMessage(`{"path":"marketplace.catalog.timeout"}`),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(config_unset Marketplace timeout) error = %v", err)
		}
		requireNativeStructuredContains(t, unsetResult, []byte(`"applied":true`))
		requireNativeStructuredContains(t, unsetResult, []byte(`"apply_record_id":"cfgapp-native-marketplace"`))
		if settingsService.reloadCalls != 5 {
			t.Fatalf("Settings.Reload calls = %d, want 5", settingsService.reloadCalls)
		}

		loginSetResult, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDConfigSet,
				Input: json.RawMessage(
					`{"path":"providers.codex.auth_login_command","value":"codex login --token replacement-secret"}`,
				),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(config_set provider login) error = %v", err)
		}
		requireNativeStructuredContains(t, loginSetResult, []byte(compozyconfig.RedactedValue()))
		requireNativeStructuredContains(t, loginSetResult, []byte(`"redacted":true`))
		requireNativeStructuredExcludes(t, loginSetResult, []byte("replacement-secret"))
		requireNativeStructuredExcludes(t, loginSetResult, []byte("codex login --token"))

		result, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDConfigGet,
				Input:  json.RawMessage(`{"path":"defaults.agent"}`),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(config_get) error = %v", err)
		}
		requireNativeStructuredContains(t, result, []byte(`"planner"`))

		for _, input := range []string{
			`{"scope":"user","path":"browser.stream_max_fps","value":45}`,
			`{"scope":"user","path":"browser.render_density","value":1}`,
		} {
			_, err := registry.Call(t.Context(), toolspkg.Scope{Operator: true}, toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDConfigSet,
				Input:  json.RawMessage(input),
			})
			if err != nil {
				t.Fatalf("config_set(%s) error = %v", input, err)
			}
		}
		cfg, err = compozyconfig.LoadGlobalConfig(homePaths)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Browser.StreamMaxFPS != 45 || cfg.Browser.RenderDensity != 1 {
			t.Fatalf("stored browser settings = %+v", cfg.Browser)
		}

		cases := []struct {
			path   string
			reason toolspkg.ReasonCode
		}{
			{path: "browser.remote.max_fps", reason: toolspkg.ReasonConfigTrustRootForbidden},
			{path: "daemon.socket", reason: toolspkg.ReasonConfigTrustRootForbidden},
			{path: "http.port", reason: toolspkg.ReasonConfigTrustRootForbidden},
			{path: "observability.otel.enabled", reason: toolspkg.ReasonConfigTrustRootForbidden},
			{path: "observability.otel.endpoint", reason: toolspkg.ReasonConfigTrustRootForbidden},
			{path: "providers.claude.credential_slots[0].secret_ref", reason: toolspkg.ReasonConfigSecretPathForbidden},
			{path: "mcp_servers[0].env.TOKEN", reason: toolspkg.ReasonConfigSecretPathForbidden},

			{path: "marketplace.catalog.base_url", reason: toolspkg.ReasonConfigTrustRootForbidden},
			{path: "memory.dream.agent", reason: toolspkg.ReasonConfigPathForbidden},
			{path: "memory.dream.enabled", reason: toolspkg.ReasonConfigPathForbidden},
			{path: "memory.extractor.model", reason: toolspkg.ReasonConfigPathForbidden},
			{path: "memory.extractor.enabled", reason: toolspkg.ReasonConfigPathForbidden},
			{path: "memory.controller.llm.model", reason: toolspkg.ReasonConfigPathForbidden},
			{path: "memory.recall.signals.metrics_enabled", reason: toolspkg.ReasonConfigPathForbidden},
			{path: "session.auto_title_enabled", reason: toolspkg.ReasonConfigPathForbidden},
		}
		for _, tc := range cases {
			t.Run("Should reject "+tc.path, func(t *testing.T) {
				_, err := registry.Call(
					t.Context(),
					toolspkg.Scope{Operator: true},
					toolspkg.CallRequest{
						ToolID: toolspkg.ToolIDConfigSet,
						Input: json.RawMessage(
							fmt.Sprintf(`{"path":%q,"value":"blocked"}`, tc.path),
						),
					},
				)
				requireToolReason(t, err, toolspkg.ErrToolDenied, tc.reason)
			})
		}
	})

	t.Run("Should direct the caller to the operator for both daily notice limit mutations", func(t *testing.T) {
		t.Parallel()
		registry := newDaemonNativeRegistry(
			t,
			&daemonNativeToolsDeps{HomePaths: testHomePaths(t)},
			nativeApproveAllPolicyInputs(),
		)
		for _, req := range []toolspkg.CallRequest{
			{
				ToolID: toolspkg.ToolIDConfigSet,
				Input:  json.RawMessage(`{"path":"agents.always_on.notices_per_day","value":0}`),
			},
			{ToolID: toolspkg.ToolIDConfigUnset, Input: json.RawMessage(`{"path":"agents.always_on.notices_per_day"}`)},
		} {
			_, err := registry.Call(t.Context(), toolspkg.Scope{Operator: true}, req)
			requireToolReason(t, err, toolspkg.ErrToolDenied, toolspkg.ReasonConfigPathForbidden)
			if !strings.Contains(err.Error(), "agents.always_on.notices_per_day") ||
				!strings.Contains(err.Error(), "Ask the operator") {
				t.Fatalf("%s refusal = %v", req.ToolID, err)
			}
		}
	})
	t.Run("Should unset a retired config path in each scope and refuse to set it", func(t *testing.T) {
		t.Parallel()

		const retiredPath = "task.orchestration.max_active_runs_per_workspace"
		homePaths := testHomePaths(t)
		workspaceRoot := t.TempDir()
		workspaceConfig := filepath.Join(workspaceRoot, compozyconfig.DirName, compozyconfig.ConfigName)
		if err := os.MkdirAll(filepath.Dir(workspaceConfig), 0o755); err != nil {
			t.Fatalf("MkdirAll(workspace config) error = %v", err)
		}
		for _, file := range []string{homePaths.ConfigFile, workspaceConfig} {
			content := []byte("[task.orchestration]\nmax_active_runs_per_workspace = 3\n")
			if err := os.WriteFile(file, content, 0o600); err != nil {
				t.Fatalf("WriteFile(retired config) error = %v", err)
			}
		}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			HomePaths: homePaths,
			Workspaces: apitest.StubWorkspaceService{
				ResolveFn: func(context.Context, string) (workspacepkg.ResolvedWorkspace, error) {
					return workspacepkg.ResolvedWorkspace{
						ID: "ws-retired", RootDir: workspaceRoot, WorkspaceID: "ws-retired",
					}, nil
				},
			},
		}, nativeApproveAllPolicyInputs())
		call := func(id toolspkg.ToolID, input map[string]any) (toolspkg.ToolResult, error) {
			encoded, err := json.Marshal(input)
			if err != nil {
				t.Fatalf("json.Marshal(%s input) error = %v", id, err)
			}
			return registry.Call(
				t.Context(),
				toolspkg.Scope{Operator: true},
				toolspkg.CallRequest{ToolID: id, Input: encoded},
			)
		}

		_, err := call(toolspkg.ToolIDConfigSet, map[string]any{"path": retiredPath, "scope": "user", "value": 4})
		requireToolReason(t, err, toolspkg.ErrToolDenied, toolspkg.ReasonConfigPathForbidden)

		for file, input := range map[string]map[string]any{
			homePaths.ConfigFile: {"path": retiredPath, "scope": "user"},
			workspaceConfig:      {"path": retiredPath, "scope": "workspace", "workspace": workspaceRoot},
		} {
			result, err := call(toolspkg.ToolIDConfigUnset, input)
			if err != nil {
				t.Fatalf("Registry.Call(config_unset retired path in %v scope) error = %v", input["scope"], err)
			}
			requireNativeStructuredContains(t, result, []byte(`"deleted":true`))
			content, err := os.ReadFile(file)
			if err != nil {
				t.Fatalf("ReadFile(%v config) error = %v", input["scope"], err)
			}
			if strings.Contains(string(content), "max_active_runs_per_workspace") {
				t.Fatalf("%v config still has the retired key: %s", input["scope"], content)
			}
		}
	})

	for _, path := range []string{"worktrees.clone_checkouts", "worktrees.clone_child_checkouts"} {
		t.Run("Should apply only the live change to "+path, func(t *testing.T) {
			t.Parallel()
			home := testHomePaths(t)
			registry, _, active := newLiveConfig(t, home)
			if !active().Worktrees.CloneCheckouts {
				t.Fatal("expected shared checkouts by default")
			}
			call := func(id toolspkg.ToolID, key string) toolspkg.ToolResult {
				t.Helper()
				input := map[string]any{"path": key}
				if id != toolspkg.ToolIDConfigGet {
					input["scope"] = "user"
				}
				if id == toolspkg.ToolIDConfigSet {
					input["value"] = false
				}
				data, err := json.Marshal(input)
				if err != nil {
					t.Fatal(err)
				}
				result, err := registry.Call(
					t.Context(),
					toolspkg.Scope{Operator: true},
					toolspkg.CallRequest{ToolID: id, Input: data},
				)
				if err != nil {
					t.Fatalf("%s %s: %v", id, key, err)
				}
				requireNativeStructuredContains(t, result, []byte(`"path":"`+key+`"`))
				return result
			}
			set := call(toolspkg.ToolIDConfigSet, path)
			requireNativeStructuredContains(t, set, []byte(`"applied":true`))
			requireNativeStructuredContains(t, set, []byte(`"lifecycle":"live"`))
			if active().Worktrees.CloneCheckouts {
				t.Fatal("set did not disable shared checkouts")
			}
			for _, read := range []string{"worktrees.clone_checkouts", "worktrees.clone_child_checkouts"} {
				result := call(toolspkg.ToolIDConfigGet, read)
				requireNativeStructuredContains(t, result, []byte(`"value":false`))
			}

			// The saved key can predate the command alias.
			if err := os.WriteFile(
				home.ConfigFile,
				[]byte("[worktrees]\nclone_child_checkouts = false\n"),
				0o600,
			); err != nil {
				t.Fatal(err)
			}
			unset := call(toolspkg.ToolIDConfigUnset, path)
			requireNativeStructuredContains(t, unset, []byte(`"applied":true`))
			requireNativeStructuredContains(t, unset, []byte(`"deleted":true`))
			if !active().Worktrees.CloneCheckouts {
				t.Fatal("unset did not restore shared checkouts")
			}
			again := call(toolspkg.ToolIDConfigUnset, path)
			requireNativeStructuredContains(t, again, []byte(`"deleted":false`))

			if err := os.WriteFile(
				home.ConfigFile,
				[]byte("[roles.action_review]\nenabled = false\n"),
				0o600,
			); err != nil {
				t.Fatal(err)
			}
			pending := call(toolspkg.ToolIDConfigSet, path)
			requireNativeStructuredContains(t, pending, []byte(`"applied":false`))
			if cfg := active(); !cfg.Worktrees.CloneCheckouts || !cfg.Roles.ActionReview.Enabled {
				t.Fatal("config set applied a pending change")
			}
			saved, err := compozyconfig.LoadGlobalConfig(home)
			if err != nil || saved.Worktrees.CloneCheckouts || saved.Roles.ActionReview.Enabled {
				t.Fatalf("pending edits did not persist: %v", err)
			}
		})
	}

	t.Run("Should keep unrelated role edits pending after native config writes", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		home := testHomePaths(t)
		registry, svc, active := newLiveConfig(t, home)
		initial := active()
		if !initial.Roles.ActionReview.Enabled {
			t.Fatal("expected action review to start enabled")
		}
		if err := os.WriteFile(home.ConfigFile, []byte("[roles.action_review]\nenabled = false\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		set := toolspkg.CallRequest{ToolID: toolspkg.ToolIDConfigSet,
			Input: json.RawMessage(`{"path":"cases.retention","scope":"user","value":"1000h"}`)}
		unset := toolspkg.CallRequest{ToolID: toolspkg.ToolIDConfigUnset,
			Input: json.RawMessage(`{"path":"cases.retention","scope":"user"}`)}
		for _, req := range []*toolspkg.CallRequest{&set, &unset} {
			result, err := registry.Call(ctx, toolspkg.Scope{Operator: true}, *req)
			if err != nil {
				t.Fatal(err)
			}
			requireNativeStructuredContains(t, result, []byte(`"applied":false`))
			requireNativeStructuredContains(
				t,
				result,
				[]byte(`"next_action":"Ask the operator to run compozy config reload."`),
			)
			want := initial.Cases.Retention
			if req.ToolID == toolspkg.ToolIDConfigSet {
				want = 1000 * time.Hour
			}
			saved, err := compozyconfig.LoadGlobalConfig(home)
			if err != nil || saved.Roles.ActionReview.Enabled || saved.Cases.Retention != want {
				t.Fatalf("missing saved changes after %s: %v", req.ToolID, err)
			}
			if cfg := active(); !cfg.Roles.ActionReview.Enabled || cfg.Cases.Retention != initial.Cases.Retention {
				t.Fatalf("%s applied pending settings", req.ToolID)
			}
		}
		if _, err := svc.Reload(ctx); err != nil || active().Roles.ActionReview.Enabled {
			t.Fatalf("operator reload failed: %v", err)
		}
		result, err := registry.Call(ctx, toolspkg.Scope{Operator: true}, set)
		if err != nil || active().Cases.Retention != 1000*time.Hour {
			t.Fatalf("isolated live write failed: %v", err)
		}
		requireNativeStructuredContains(t, result, []byte(`"applied":true`))
	})

	t.Run("Should let an agent set and unset the case retention", func(t *testing.T) {
		t.Parallel()

		homePaths := testHomePaths(t)
		settingsService := &nativeConfigSettingsService{result: settingspkg.ApplyResult{
			Applied:    true,
			NextAction: lifecycle.NextActionNone,
			Record: settingspkg.ApplyRecord{
				ID: "cfgapp-native-cases", Lifecycle: lifecycle.Live, Status: lifecycle.StatusApplied,
			},
		}}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			HomePaths: homePaths,
			Settings: func() core.SettingsService {
				return settingsService
			},
		}, nativeApproveAllPolicyInputs())
		inherited, err := compozyconfig.LoadForHome(homePaths)
		if err != nil {
			t.Fatalf("LoadForHome() error = %v", err)
		}

		for _, step := range []struct {
			tool  toolspkg.ToolID
			input string
			want  time.Duration
		}{
			{
				tool:  toolspkg.ToolIDConfigSet,
				input: `{"path":"cases.retention","scope":"user","value":"1000h"}`,
				want:  1000 * time.Hour,
			},
			{
				tool:  toolspkg.ToolIDConfigUnset,
				input: `{"path":"cases.retention","scope":"user"}`,
				want:  inherited.Cases.Retention,
			},
		} {
			result, err := registry.Call(
				t.Context(),
				toolspkg.Scope{Operator: true},
				toolspkg.CallRequest{ToolID: step.tool, Input: json.RawMessage(step.input)},
			)
			if err != nil {
				t.Fatalf("Registry.Call(%s cases.retention) error = %v", step.tool, err)
			}
			requireNativeStructuredContains(t, result, []byte(`"applied":true`))
			cfg, err := compozyconfig.LoadForHome(homePaths)
			if err != nil {
				t.Fatalf("LoadForHome(after %s) error = %v", step.tool, err)
			}
			if cfg.Cases.Retention != step.want {
				t.Fatalf("Cases.Retention after %s = %v, want %v", step.tool, cfg.Cases.Retention, step.want)
			}
		}
	})

	t.Run("Should report live config reconciliation failures from the settings apply record", func(t *testing.T) {
		t.Parallel()

		settingsService := &nativeConfigSettingsService{
			result: settingspkg.ApplyResult{
				Applied:    false,
				NextAction: lifecycle.NextActionRetry,
				Record: settingspkg.ApplyRecord{
					ID:        "cfgapp-native-marketplace-failed",
					Lifecycle: lifecycle.Live,
					Status:    lifecycle.StatusFailed,
				},
				PartialFailures: []settingspkg.ApplyFailure{{
					Subsystem: "marketplace",
					Diagnostic: diagnostics.NewItem(diagnostics.ItemSpec{
						ID:            "config.apply.marketplace_sync_failed",
						Code:          diagnosticcontract.CodeConfigPartialFailure,
						Category:      diagnosticcontract.CategoryConfig,
						Title:         "Marketplace sync failed",
						Message:       "test reconciliation failure",
						Severity:      diagnosticcontract.SeverityError,
						DataFreshness: diagnosticcontract.FreshnessLive,
					}),
				}},
			},
		}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			HomePaths: testHomePaths(t),
			Settings: func() core.SettingsService {
				return settingsService
			},
		}, nativeApproveAllPolicyInputs())

		result, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDConfigSet,
				Input:  json.RawMessage(`{"path":"marketplace.catalog.ttl","value":"10m"}`),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(config_set Marketplace TTL) error = %v", err)
		}
		requireNativeStructuredContains(t, result, []byte(`"applied":false`))
		requireNativeStructuredContains(t, result, []byte(`"apply_record_id":"cfgapp-native-marketplace-failed"`))
		requireNativeStructuredContains(t, result, []byte(`"next_action":"retry"`))
		requireNativeStructuredContains(t, result, []byte(`"subsystem":"marketplace"`))
		if settingsService.reloadCalls != 1 {
			t.Fatalf("Settings.Reload calls = %d, want 1", settingsService.reloadCalls)
		}
	})

	t.Run("Should require approval before config writes reach persistence", func(t *testing.T) {
		t.Parallel()

		homePaths := testHomePaths(t)
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			HomePaths: homePaths,
		}, toolspkg.PolicyInputs{
			SystemPermissionMode: toolspkg.PermissionModeApproveReads,
			ApprovalAvailable:    false,
		})

		_, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDConfigSet,
				Input:  json.RawMessage(`{"path":"defaults.agent","value":"planner"}`),
			},
		)
		if !errors.Is(err, toolspkg.ErrToolApprovalRequired) {
			t.Fatalf("Registry.Call(config_set approve-reads) error = %v, want ErrToolApprovalRequired", err)
		}
		cfg, err := compozyconfig.LoadForHome(homePaths)
		if err != nil {
			t.Fatalf("LoadForHome() error = %v", err)
		}
		if cfg.Defaults.Agent == "planner" {
			t.Fatal("Defaults.Agent was mutated before approval")
		}
	})

	t.Run("Should default bound config mutations to the caller workspace", func(t *testing.T) {
		t.Parallel()

		homePaths := testHomePaths(t)
		workspaceRoot := t.TempDir()
		globalTarget, err := compozyconfig.ResolveConfigWriteTarget(
			homePaths,
			"",
			compozyconfig.WriteScopeUser,
			"",
		)
		if err != nil {
			t.Fatalf("ResolveConfigWriteTarget(global) error = %v", err)
		}
		if _, err := compozyconfig.EditConfigOverlay(
			homePaths,
			"",
			globalTarget,
			func(editor *compozyconfig.OverlayEditor) error {
				return editor.SetValue([]string{"defaults", "agent"}, "global-agent")
			},
		); err != nil {
			t.Fatalf("EditConfigOverlay(global fixture) error = %v", err)
		}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			HomePaths: homePaths,
			Sessions:  nativeTestSessionManager("ws-bound"),
			Workspaces: apitest.StubWorkspaceService{
				ResolveFn: func(_ context.Context, ref string) (workspacepkg.ResolvedWorkspace, error) {
					if ref != "ws-bound" {
						return workspacepkg.ResolvedWorkspace{}, workspacepkg.ErrWorkspaceNotFound
					}
					return workspacepkg.ResolvedWorkspace{
						ID:          "ws-bound",
						RootDir:     workspaceRoot,
						WorkspaceID: "ws-bound",
					}, nil
				},
			},
		}, nativeApproveAllPolicyInputs())
		scope := toolspkg.Scope{SessionID: "sess-bound", WorkspaceID: "ws-bound"}

		if _, err := registry.Call(
			t.Context(),
			scope,
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDConfigSet,
				Input:  json.RawMessage(`{"path":"defaults.agent","value":"planner"}`),
			},
		); err != nil {
			t.Fatalf("Registry.Call(bound config_set) error = %v", err)
		}
		globalConfig, err := compozyconfig.LoadForHome(homePaths)
		if err != nil {
			t.Fatalf("LoadForHome(global after set) error = %v", err)
		}
		if globalConfig.Defaults.Agent != "global-agent" {
			t.Fatalf("global Defaults.Agent = %q, want global-agent", globalConfig.Defaults.Agent)
		}
		workspaceConfig, err := compozyconfig.LoadForHome(
			homePaths,
			compozyconfig.WithWorkspaceRoot(workspaceRoot),
		)
		if err != nil {
			t.Fatalf("LoadForHome(workspace after set) error = %v", err)
		}
		if workspaceConfig.Defaults.Agent != "planner" {
			t.Fatalf("workspace Defaults.Agent = %q, want planner", workspaceConfig.Defaults.Agent)
		}

		if _, err := registry.Call(
			t.Context(),
			scope,
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDConfigUnset,
				Input:  json.RawMessage(`{"path":"defaults.agent"}`),
			},
		); err != nil {
			t.Fatalf("Registry.Call(bound config_unset) error = %v", err)
		}
		workspaceConfig, err = compozyconfig.LoadForHome(
			homePaths,
			compozyconfig.WithWorkspaceRoot(workspaceRoot),
		)
		if err != nil {
			t.Fatalf("LoadForHome(workspace after unset) error = %v", err)
		}
		if workspaceConfig.Defaults.Agent != "global-agent" {
			t.Fatalf(
				"workspace Defaults.Agent after unset = %q, want inherited global-agent",
				workspaceConfig.Defaults.Agent,
			)
		}
	})

	t.Run("Should read hook introspection tools through observer without leaking secret fields", func(t *testing.T) {
		t.Parallel()

		stableWorkspaceID := "ws-stable"
		registryWorkspaceID := "ws-registry"
		workspaceRoot := t.TempDir()
		workspaces := apitest.StubWorkspaceService{
			ResolveFn: func(_ context.Context, ref string) (workspacepkg.ResolvedWorkspace, error) {
				if ref != stableWorkspaceID && ref != registryWorkspaceID {
					return workspacepkg.ResolvedWorkspace{}, workspacepkg.ErrWorkspaceNotFound
				}
				return workspacepkg.ResolvedWorkspace{
					ID:          registryWorkspaceID,
					RootDir:     workspaceRoot,
					Name:        "hooks",
					WorkspaceID: stableWorkspaceID,
				}, nil
			},
		}
		observer := &nativeObserverStub{
			catalog: []hookspkg.CatalogEntry{{
				Order:        1,
				Name:         "config-tool",
				Event:        hookspkg.HookToolPreCall,
				Source:       hookspkg.HookSourceConfig,
				Mode:         hookspkg.HookModeSync,
				Required:     true,
				Priority:     500,
				Timeout:      time.Second,
				ExecutorKind: hookspkg.HookExecutorSubprocess,
				Matcher:      hookspkg.HookMatcher{ToolID: "compozy__task_read"},
				Metadata: map[string]string{
					"access_token": "secret-value",
					"visible":      "ok",
				},
			}},
			runs: []hookspkg.HookRunRecord{{
				HookName:      "config-tool",
				Event:         hookspkg.HookToolPreCall,
				Source:        hookspkg.HookSourceConfig,
				Mode:          hookspkg.HookModeSync,
				Duration:      2 * time.Millisecond,
				Outcome:       hookspkg.HookRunOutcomeApplied,
				DispatchDepth: 1,
				PatchApplied:  json.RawMessage(`{"password":"secret-value","visible":"ok"}`),
				Required:      true,
				RecordedAt:    time.Unix(100, 0).UTC(),
			}},
			events: []hookspkg.EventDescriptor{{
				Event:         hookspkg.HookToolPreCall,
				Family:        hookspkg.HookEventFamilyTool,
				SyncEligible:  true,
				PayloadSchema: "ToolPreCallPayload",
				PatchSchema:   "ToolCallPatch",
			}},
		}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Observer:   observer,
			Sessions:   nativeTestSessionManager(registryWorkspaceID),
			Workspaces: workspaces,
		}, nativeApproveAllPolicyInputs())

		listResult, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{ToolID: toolspkg.ToolIDHooksList},
		)
		if err != nil {
			t.Fatalf("Registry.Call(hooks_list) error = %v", err)
		}
		requireNativeStructuredContains(t, listResult, []byte(`"config-tool"`))
		requireNativeStructuredContains(t, listResult, []byte(`"visible":"ok"`))
		requireNativeStructuredExcludes(t, listResult, []byte(`secret-value`))

		infoResult, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDHooksInfo,
				Input:  json.RawMessage(`{"name":"config-tool"}`),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(hooks_info) error = %v", err)
		}
		requireNativeStructuredContains(t, infoResult, []byte(`"config-tool"`))
		requireNativeStructuredExcludes(t, infoResult, []byte(`secret-value`))

		eventsResult, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDHooksEvents,
				Input:  json.RawMessage(`{"family":"tool"}`),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(hooks_events) error = %v", err)
		}
		requireNativeStructuredContains(t, eventsResult, []byte(`"ToolPreCallPayload"`))

		runsResult, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDHooksRuns,
				Input: json.RawMessage(
					`{"workspace":"ws-stable","session_id":"sess-hooks","event":"tool.pre_call","outcome":"applied","last":1}`,
				),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(hooks_runs) error = %v", err)
		}
		requireNativeStructuredContains(t, runsResult, []byte(`"config-tool"`))
		requireNativeStructuredContains(t, runsResult, []byte(`"visible":"ok"`))
		requireNativeStructuredExcludes(t, runsResult, []byte(`secret-value`))
		if observer.catalogCall != 2 {
			t.Fatalf("QueryHookCatalog calls = %d, want 2", observer.catalogCall)
		}
		if got, want := observer.lastHookCatalogFilter.ProfileID, store.DefaultProfileID; got != want {
			t.Fatalf("QueryHookCatalog profile = %q, want %q", got, want)
		}
		if observer.hookRunCalls != 1 || observer.lastHookRunQuery.SessionID != "sess-hooks" {
			t.Fatalf("QueryHookRuns query = %#v after %d calls", observer.lastHookRunQuery, observer.hookRunCalls)
		}

		foreignObserver := &nativeObserverStub{runs: observer.runs}
		foreignRegistry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Observer: foreignObserver,
			Sessions: &apitest.StubSessionManager{
				StatusFn: func(_ context.Context, id string) (*session.Info, error) {
					return &session.Info{ID: strings.TrimSpace(id), WorkspaceID: "ws-other"}, nil
				},
			},
			Workspaces: workspaces,
		}, nativeApproveAllPolicyInputs())
		_, err = foreignRegistry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDHooksRuns,
				Input:  json.RawMessage(`{"workspace":"ws-stable","session_id":"sess-hooks"}`),
			},
		)
		if err == nil {
			t.Fatal("Registry.Call(hooks_runs foreign session) error = nil, want non-nil")
		}
		if foreignObserver.hookRunCalls != 0 {
			t.Fatalf("foreign QueryHookRuns calls = %d, want 0", foreignObserver.hookRunCalls)
		}

		foreignProfileObserver := &nativeObserverStub{runs: observer.runs}
		foreignProfileRegistry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Observer: foreignProfileObserver,
			Sessions: &apitest.StubSessionManager{
				StatusFn: func(_ context.Context, id string) (*session.Info, error) {
					return &session.Info{
						ID: strings.TrimSpace(id), ProfileID: "profile-marketing", WorkspaceID: registryWorkspaceID,
					}, nil
				},
			},
			Workspaces: workspaces,
		}, nativeApproveAllPolicyInputs())
		_, err = foreignProfileRegistry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDHooksRuns,
				Input:  json.RawMessage(`{"workspace":"ws-stable","session_id":"sess-hooks"}`),
			},
		)
		if err == nil {
			t.Fatal("Registry.Call(hooks_runs foreign profile) error = nil, want non-nil")
		}
		if foreignProfileObserver.hookRunCalls != 0 {
			t.Fatalf("foreign profile QueryHookRuns calls = %d, want 0", foreignProfileObserver.hookRunCalls)
		}
	})

	t.Run("Should deny cross workspace native hook mutations", func(t *testing.T) {
		t.Parallel()

		homePaths := testHomePaths(t)
		workspaceARoot := filepath.Join(t.TempDir(), "workspace-a")
		workspaceBRoot := filepath.Join(t.TempDir(), "workspace-b")
		for _, root := range []string{workspaceARoot, workspaceBRoot} {
			if err := os.MkdirAll(root, 0o755); err != nil {
				t.Fatalf("MkdirAll(%q) error = %v", root, err)
			}
		}
		workspaces := apitest.StubWorkspaceService{
			ResolveFn: func(_ context.Context, ref string) (workspacepkg.ResolvedWorkspace, error) {
				switch ref {
				case "ws-a", "stable-a":
					return workspacepkg.ResolvedWorkspace{
						ID: "ws-a", RootDir: workspaceARoot,
					}, nil
				case "ws-b", workspaceBRoot:
					return workspacepkg.ResolvedWorkspace{
						ID: "ws-b", RootDir: workspaceBRoot,
					}, nil
				default:
					return workspacepkg.ResolvedWorkspace{}, workspacepkg.ErrWorkspaceNotFound
				}
			},
		}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			HomePaths:  homePaths,
			Observer:   &nativeObserverStub{},
			Workspaces: workspaces,
		}, nativeApproveAllPolicyInputs())

		_, err := registry.Call(
			t.Context(),
			toolspkg.Scope{SessionID: "sess-a", WorkspaceID: "ws-a", AgentName: "coder"},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDHooksCreate,
				Input: json.RawMessage(
					`{"name":"foreign-hook","scope":"workspace","workspace":` +
						strconv.Quote(workspaceBRoot) +
						`,"event":"tool.pre_call","command":"/bin/echo"}`,
				),
			},
		)
		requireToolReason(t, err, toolspkg.ErrToolDenied, toolspkg.ReasonWorkspaceAccessDenied)
		target, resolveErr := compozyconfig.ResolveConfigWriteTarget(
			homePaths,
			workspaceBRoot,
			compozyconfig.WriteScopeWorkspace,
			"",
		)
		if resolveErr != nil {
			t.Fatalf("ResolveConfigWriteTarget(workspace B) error = %v", resolveErr)
		}
		decls, readErr := compozyconfig.OverlayHookDeclarations(target)
		if readErr != nil {
			t.Fatalf("OverlayHookDeclarations(workspace B) error = %v", readErr)
		}
		if len(decls) != 0 {
			t.Fatalf("workspace B hook declarations = %#v, want no cross-workspace mutation", decls)
		}
	})

	t.Run("Should manage config backed hooks through restart-required lifecycle", func(t *testing.T) {
		t.Parallel()

		homePaths := testHomePaths(t)
		observer := &nativeObserverStub{}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			HomePaths: homePaths,
			Observer:  observer,
		}, nativeApproveAllPolicyInputs())

		createResult, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDHooksCreate,
				Input: json.RawMessage(
					`{"name":"tool-audit","event":"tool.pre_call","command":"/bin/echo","args":["audit"]}`,
				),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(hooks_create) error = %v", err)
		}
		requireNativeStructuredContains(t, createResult, []byte(`"applied":false`))
		requireNativeStructuredContains(t, createResult, []byte(`"lifecycle":"restart-required"`))
		requireNativeStructuredContains(t, createResult, []byte(`"next_action":"restart-daemon"`))
		target, err := compozyconfig.ResolveConfigWriteTarget(homePaths, "", compozyconfig.WriteScopeUser, "")
		if err != nil {
			t.Fatalf("ResolveConfigWriteTarget() error = %v", err)
		}
		decls, err := compozyconfig.OverlayHookDeclarations(target)
		if err != nil {
			t.Fatalf("OverlayHookDeclarations() error = %v", err)
		}
		if len(decls) != 1 || decls[0].Name != "tool-audit" || decls[0].Command != "/bin/echo" {
			t.Fatalf("OverlayHookDeclarations() = %#v, want created hook", decls)
		}

		disableResult, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDHooksDisable,
				Input:  json.RawMessage(`{"name":"tool-audit"}`),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(hooks_disable) error = %v", err)
		}
		requireNativeStructuredContains(t, disableResult, []byte(`"applied":false`))
		requireNativeStructuredContains(t, disableResult, []byte(`"lifecycle":"restart-required"`))
		cfg, err := compozyconfig.LoadForHome(homePaths)
		if err != nil {
			t.Fatalf("LoadForHome() error = %v", err)
		}
		active, err := compozyconfig.HookDeclarations(cfg.Hooks, nil)
		if err != nil {
			t.Fatalf("HookDeclarations(disabled) error = %v", err)
		}
		if len(active) != 0 {
			t.Fatalf("HookDeclarations(disabled) len = %d, want 0", len(active))
		}

		enableResult, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDHooksEnable,
				Input:  json.RawMessage(`{"name":"tool-audit"}`),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(hooks_enable) error = %v", err)
		}
		requireNativeStructuredContains(t, enableResult, []byte(`"applied":false`))
		requireNativeStructuredContains(t, enableResult, []byte(`"next_action":"restart-daemon"`))
		cfg, err = compozyconfig.LoadForHome(homePaths)
		if err != nil {
			t.Fatalf("LoadForHome(enabled) error = %v", err)
		}
		active, err = compozyconfig.HookDeclarations(cfg.Hooks, nil)
		if err != nil {
			t.Fatalf("HookDeclarations(enabled) error = %v", err)
		}
		if len(active) != 1 || active[0].Name != "tool-audit" {
			t.Fatalf("HookDeclarations(enabled) = %#v, want active tool-audit", active)
		}

		updateResult, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDHooksUpdate,
				Input:  json.RawMessage(`{"name":"tool-audit","command":"/usr/bin/env","args":["true"]}`),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(hooks_update) error = %v", err)
		}
		requireNativeStructuredContains(t, updateResult, []byte(`"applied":false`))
		requireNativeStructuredContains(t, updateResult, []byte(`"lifecycle":"restart-required"`))
		decls, err = compozyconfig.OverlayHookDeclarations(target)
		if err != nil {
			t.Fatalf("OverlayHookDeclarations(updated) error = %v", err)
		}
		if len(decls) != 1 || decls[0].Command != "/usr/bin/env" || len(decls[0].Args) != 1 {
			t.Fatalf("OverlayHookDeclarations(updated) = %#v, want updated command", decls)
		}

		deleteResult, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDHooksDelete,
				Input:  json.RawMessage(`{"name":"tool-audit"}`),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(hooks_delete) error = %v", err)
		}
		requireNativeStructuredContains(t, deleteResult, []byte(`"applied":false`))
		requireNativeStructuredContains(t, deleteResult, []byte(`"next_action":"restart-daemon"`))
		decls, err = compozyconfig.OverlayHookDeclarations(target)
		if err != nil {
			t.Fatalf("OverlayHookDeclarations(deleted) error = %v", err)
		}
		if len(decls) != 0 {
			t.Fatalf("OverlayHookDeclarations(deleted) = %#v, want empty", decls)
		}
	})

	t.Run("Should store Loop matchers from the native hook tool", func(t *testing.T) {
		t.Parallel()
		home := testHomePaths(t)
		registry := newDaemonNativeRegistry(
			t,
			&daemonNativeToolsDeps{
				HomePaths:    home,
				Observer:     &nativeObserverStub{},
				HookBindings: &nativeHookBindingsStub{},
			},
			nativeApproveAllPolicyInputs(),
		)
		_, err := registry.Call(t.Context(), toolspkg.Scope{Operator: true}, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDHooksCreate,
			Input: json.RawMessage(
				`{"name":"release-loop","event":"loop.execution.enqueued","command":"/bin/echo","matcher":{"loop_name":"release-*","loop_run_id":"run","node_id":"verify"}}`,
			),
		})
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := compozyconfig.LoadForHome(home)
		if err != nil {
			t.Fatal(err)
		}
		decls, err := compozyconfig.HookDeclarations(cfg.Hooks, nil)
		if err != nil || len(decls) != 1 {
			t.Fatalf("hook declarations=%v, %v", decls, err)
		}
		m := decls[0].Matcher.Autonomy
		if m == nil || m.LoopName != "release-*" || m.LoopRunID != "run" || m.NodeID != "verify" {
			t.Fatalf("loop filters = %+v", m)
		}
	})

	t.Run("Should reject immutable hook sources and secret hook executor inputs", func(t *testing.T) {
		t.Parallel()

		homePaths := testHomePaths(t)
		bindings := &nativeHookBindingsStub{}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			HomePaths: homePaths,
			Observer: &nativeObserverStub{
				catalog: []hookspkg.CatalogEntry{{
					Name:   "native-session",
					Event:  hookspkg.HookSessionPostCreate,
					Source: hookspkg.HookSourceNative,
					Mode:   hookspkg.HookModeAsync,
				}, {
					Name:   "skill-session",
					Event:  hookspkg.HookSessionPostCreate,
					Source: hookspkg.HookSourceSkill,
					Mode:   hookspkg.HookModeAsync,
				}},
			},
			HookBindings: bindings,
		}, nativeApproveAllPolicyInputs())

		_, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDHooksUpdate,
				Input:  json.RawMessage(`{"name":"native-session","command":"/bin/echo"}`),
			},
		)
		requireToolReason(t, err, toolspkg.ErrToolDenied, toolspkg.ReasonHookSourceImmutable)

		_, err = registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDHooksDelete,
				Input:  json.RawMessage(`{"name":"skill-session"}`),
			},
		)
		requireToolReason(t, err, toolspkg.ErrToolDenied, toolspkg.ReasonHookSourceImmutable)

		_, err = registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDHooksCreate,
				Input: json.RawMessage(
					`{"name":"secret-hook","event":"tool.pre_call","command":"/bin/echo","env":{"API_KEY":"secret"}}`,
				),
			},
		)
		requireToolReason(t, err, toolspkg.ErrToolDenied, toolspkg.ReasonHookSecretInputForbidden)
		if bindings.syncCalls != 0 {
			t.Fatalf("HookBindings.Sync calls = %d, want 0 after denied hooks", bindings.syncCalls)
		}
	})

	t.Run("Should require approval before hook mutations reach config writer", func(t *testing.T) {
		t.Parallel()

		homePaths := testHomePaths(t)
		bindings := &nativeHookBindingsStub{}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			HomePaths:    homePaths,
			Observer:     &nativeObserverStub{},
			HookBindings: bindings,
		}, toolspkg.PolicyInputs{
			SystemPermissionMode: toolspkg.PermissionModeApproveReads,
			ApprovalAvailable:    false,
		})

		_, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDHooksCreate,
				Input:  json.RawMessage(`{"name":"blocked","event":"tool.pre_call","command":"/bin/echo"}`),
			},
		)
		if !errors.Is(err, toolspkg.ErrToolApprovalRequired) {
			t.Fatalf("Registry.Call(hooks_create approve-reads) error = %v, want ErrToolApprovalRequired", err)
		}
		if bindings.syncCalls != 0 {
			t.Fatalf("HookBindings.Sync calls = %d, want 0 before approval", bindings.syncCalls)
		}
	})

	t.Run("Should surface the local execution refusal from session acceptance [UT-100]", func(t *testing.T) {
		t.Parallel()
		manager := &nativeSessionPageHealthManager{
			CreateAcceptedFn: func(context.Context, *session.CreateAcceptedOpts) (*session.Info, error) {
				return nil, admission.ErrLocalExecutionDisabled
			},
		}
		workspaces := apitest.StubWorkspaceService{
			ResolveFn: func(context.Context, string) (workspacepkg.ResolvedWorkspace, error) {
				return workspacepkg.ResolvedWorkspace{ID: "ws-local", WorkspaceID: "ws-local"}, nil
			},
		}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Sessions: manager, Workspaces: workspaces,
		}, nativeApproveAllPolicyInputs())
		_, err := registry.Call(t.Context(), toolspkg.Scope{Operator: true}, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDSessionCreate,
			Input:  json.RawMessage(`{"agent":"general","workspace":"ws-local"}`),
		})
		failure, ok := errors.AsType[*toolspkg.ToolError](err)
		if !ok || failure.Code != admission.LocalExecutionDisabledCode || failure.HTTPStatus != http.StatusConflict {
			t.Fatalf("Registry.Call(session_create) = %v, want 409 local_execution_disabled", err)
		}
	})

	t.Run("Should bind agent-created sessions to the caller session profile", func(t *testing.T) {
		t.Parallel()

		const designProfileID = "prof-open-design"
		caller := &session.Info{
			ID:          "sess-design",
			ProfileID:   designProfileID,
			AgentName:   "general",
			WorkspaceID: "ws-1",
			State:       session.StateActive,
		}
		var accepted []session.CreateAcceptedOpts
		manager := &nativeSessionPageHealthManager{
			StatusFn: func(_ context.Context, id string) (*session.Info, error) {
				if id != caller.ID {
					return nil, session.ErrSessionNotFound
				}
				return caller, nil
			},
			CreateAcceptedFn: func(_ context.Context, optsInput *session.CreateAcceptedOpts) (*session.Info, error) {
				opts := *optsInput

				accepted = append(accepted, opts)
				return &session.Info{
					ID:          "sess-child",
					ProfileID:   opts.Session.ProfileID,
					AgentName:   opts.Session.AgentName,
					WorkspaceID: opts.Session.Workspace,
					State:       session.StateActive,
				}, nil
			},
		}
		workspaces := apitest.StubWorkspaceService{
			GetFn: func(context.Context, string) (workspacepkg.Workspace, error) {
				return workspacepkg.Workspace{ID: "ws-1"}, nil
			},
			ResolveFn: func(context.Context, string) (workspacepkg.ResolvedWorkspace, error) {
				return workspacepkg.ResolvedWorkspace{ID: "ws-1", WorkspaceID: "ws-stable"}, nil
			},
		}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Workspaces: workspaces,
			Sessions:   manager,
		}, nativeApproveAllPolicyInputs())

		_, err := registry.Call(t.Context(), toolspkg.Scope{
			SessionID: caller.ID, WorkspaceID: "ws-1", AgentName: "general",
		}, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDSessionCreate,
			Input:  json.RawMessage(`{"agent":"general","name":"delegated","workspace":"ws-stable"}`),
		})
		if err != nil {
			t.Fatalf("Registry.Call(session_create agent) error = %v", err)
		}
		_, err = registry.Call(t.Context(), toolspkg.Scope{Operator: true}, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDSessionCreate,
			Input:  json.RawMessage(`{"agent":"general","workspace":"ws-stable"}`),
		})
		if err != nil {
			t.Fatalf("Registry.Call(session_create operator) error = %v", err)
		}
		if len(accepted) != 2 {
			t.Fatalf("CreateAccepted calls = %d, want 2", len(accepted))
		}
		if got := accepted[0].Session.ProfileID; got != designProfileID {
			t.Fatalf("agent session_create profile = %q, want caller profile %q", got, designProfileID)
		}
		if accepted[0].Session.Lineage == nil || accepted[0].Session.Lineage.ParentSessionID != caller.ID {
			t.Fatalf("agent session_create lineage = %#v, want parent %q", accepted[0].Session.Lineage, caller.ID)
		}
		if got := accepted[1].Session.ProfileID; got != store.DefaultProfileID {
			t.Fatalf("operator session_create profile = %q, want %q", got, store.DefaultProfileID)
		}
	})

	t.Run("Should preserve separate turn and event cursors at the history byte limit", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		info := &session.Info{ID: "sess-large"}
		db, err := sessiondb.OpenSessionDB(
			ctx,
			store.SessionDBOwner{SessionID: info.ID, WorkspaceID: "ws-large"},
			filepath.Join(t.TempDir(), "events.db"),
		)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.WithoutCancel(ctx)); err != nil {
				t.Error(err)
			}
		})
		for _, id := range []string{"first", "second", "second", "third"} {
			if err := db.Record(
				ctx,
				store.SessionEvent{
					TurnID:    id,
					Type:      "agent_message",
					AgentName: "reader",
					Content:   `{"text":"` + strings.Repeat("a", 6000) + `"}`,
				},
			); err != nil {
				t.Fatal(err)
			}
		}
		reader := &nativeSessionPageHealthManager{
			EventsFn: func(ctx context.Context, _ string, q store.EventQuery) ([]store.SessionEvent, error) {
				return db.Query(ctx, q)
			},
		}
		for _, forward := range []bool{true, false} {
			q := store.EventQuery{Forward: forward, Limit: 10}
			rows, page, err := readNativeSessionHistoryPage(ctx, reader, info, 16384, q)
			if err != nil {
				t.Fatal(err)
			}
			if len(rows) != 1 || len(rows[0].Events) != 1 || page.PartialTurn != nil || !page.HasMore ||
				(forward && page.NextAfterSequence != 1) || (!forward && page.NextBeforeSequence != 4) {
				t.Fatalf("first page with forward %v = %+v, %d rows", forward, page, len(rows))
			}
			q.AfterSequence, q.BeforeSequence = page.NextAfterSequence, page.NextBeforeSequence
			rows, page, err = readNativeSessionHistoryPage(ctx, reader, info, 16384, q)
			if err != nil {
				t.Fatal(err)
			}
			if len(rows) != 1 || len(rows[0].Events) != 1 || page.PartialTurn == nil ||
				page.PartialTurn.TurnID != "second" ||
				page.PartialTurn.AfterSequence != 2 ||
				(forward && page.NextAfterSequence != 2) ||
				(!forward && page.NextBeforeSequence != 2) {
				t.Fatalf("large turn with forward %v = %+v, %d rows", forward, page, len(rows))
			}
			rest, _, err := readNativeSessionEventPage(ctx, reader, info.ID, store.EventQuery{
				TurnID: page.PartialTurn.TurnID, AfterSequence: page.PartialTurn.AfterSequence, Forward: true, Limit: 1,
			})
			if err != nil || len(rest) != 1 || rest[0].Sequence != 3 {
				t.Fatalf("remaining events = %d, err = %v", len(rest), err)
			}
		}
		rows, page, err := readNativeSessionHistoryPage(ctx, reader, info, 1024, store.EventQuery{Limit: 1})
		if err != nil || len(rows) != 1 || len(rows[0].Events) != 0 || page.PartialTurn == nil ||
			page.PartialTurn.AfterSequence != 0 || page.PartialTurn.TurnID != "third" || page.NextBeforeSequence != 4 {
			t.Fatalf("oversized event page = %+v, err = %v", page, err)
		}
	})
	t.Run("Should page overlapping turns without scanning unrelated history", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db, err := sessiondb.OpenSessionDB(ctx, store.SessionDBOwner{
			SessionID: "sess-forward", WorkspaceID: "ws-forward",
		}, filepath.Join(t.TempDir(), "events.db"))
		if err != nil {
			t.Fatalf("OpenSessionDB() error = %v", err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.WithoutCancel(ctx)); err != nil {
				t.Errorf("Close() error = %v", err)
			}
		})
		for i := range 300 {
			turnID := fmt.Sprintf("turn-%d", i)
			if i == 299 {
				turnID = "turn-0"
			}
			if err := db.Record(ctx, store.SessionEvent{
				TurnID: turnID, Type: "agent_message", AgentName: "coder", Content: `{"text":"hello"}`,
			}); err != nil {
				t.Fatalf("Record() error = %v", err)
			}
		}
		read := &nativeSessionPageHealthManager{
			EventsFn: func(ctx context.Context, _ string, query store.EventQuery) ([]store.SessionEvent, error) {
				if query.Limit <= 0 {
					t.Fatalf("unbounded query: %#v", query)
				}
				return db.Query(ctx, query)
			},
		}
		first, page, err := readNativeSessionHistoryPage(
			ctx,
			read,
			&session.Info{ID: "sess-forward"},
			0,
			store.EventQuery{
				Forward: true, Limit: 1,
			},
		)
		if err != nil {
			t.Fatalf("read first page: %v", err)
		}
		if len(first) != 1 || first[0].TurnID != "turn-0" || len(first[0].Events) != 2 ||
			first[0].Events[1].Sequence != 300 || !page.HasMore || page.NextAfterSequence != 1 {
			t.Fatalf("first page = %#v, %#v; want complete interleaved turn and its start cursor", first, page)
		}
		next, _, err := readNativeSessionHistoryPage(ctx, read, &session.Info{ID: "sess-forward"}, 0, store.EventQuery{
			Forward: true, AfterSequence: page.NextAfterSequence, Limit: 1,
		})
		if err != nil {
			t.Fatalf("read next page: %v", err)
		}
		if len(next) != 1 || next[0].TurnID != "turn-1" {
			t.Fatalf("next page = %#v; want the overlapping turn", next)
		}
		tail, lastPage, err := readNativeSessionHistoryPage(
			ctx,
			read,
			&session.Info{ID: "sess-forward"},
			0,
			store.EventQuery{
				Forward: true, AfterSequence: 298, Limit: 1,
			},
		)
		if err != nil {
			t.Fatalf("read tail: %v", err)
		}
		if len(tail) != 1 || tail[0].TurnID != "turn-298" || lastPage.HasMore {
			t.Fatalf("tail = %#v, %#v; want to exclude the old turn's late event", tail, lastPage)
		}
		newest, newestPage, err := readNativeSessionHistoryPage(
			ctx,
			read,
			&session.Info{ID: "sess-forward"},
			0,
			store.EventQuery{Limit: 1},
		)
		if err != nil {
			t.Fatalf("read newest: %v", err)
		}
		if len(newest) != 1 || newest[0].TurnID != "turn-298" || newestPage.NextBeforeSequence != 299 {
			t.Fatalf("newest = %#v, %#v; want the newest turn by its true start", newest, newestPage)
		}
		backward, backwardPage, err := readNativeSessionHistoryPage(
			ctx,
			read,
			&session.Info{ID: "sess-forward"},
			0,
			store.EventQuery{
				BeforeSequence: 3, Limit: 1,
			},
		)
		if err != nil {
			t.Fatalf("read backward: %v", err)
		}
		if len(backward) != 1 || backward[0].TurnID != "turn-1" || backwardPage.NextBeforeSequence != 2 {
			t.Fatalf("backward = %#v, %#v; want the newer overlapping turn", backward, backwardPage)
		}
		oldest, oldestPage, err := readNativeSessionHistoryPage(
			ctx,
			read,
			&session.Info{ID: "sess-forward"},
			0,
			store.EventQuery{
				BeforeSequence: backwardPage.NextBeforeSequence, Limit: 1,
			},
		)
		if err != nil {
			t.Fatalf("read oldest: %v", err)
		}
		if len(oldest) != 1 || oldest[0].TurnID != "turn-0" || len(oldest[0].Events) != 2 ||
			oldest[0].Events[1].Sequence != 300 || oldestPage.HasMore {
			t.Fatalf("oldest = %#v, %#v; want the complete turn across the backward cursor", oldest, oldestPage)
		}
	})

	t.Run("Should page native session events and history with bounded defaults", func(t *testing.T) {
		t.Parallel()

		now := time.Date(2026, 10, 19, 12, 0, 0, 0, time.UTC)
		info := &session.Info{
			ID:          "sess-1",
			ProfileID:   store.DefaultProfileID,
			AgentName:   "coder",
			WorkspaceID: "ws-1",
			State:       session.StateActive,
			CreatedAt:   now,
			UpdatedAt:   now,
		}
		stored := make([]store.SessionEvent, 0, 250)
		for sequence := int64(1); sequence <= 250; sequence++ {
			stored = append(stored, store.SessionEvent{
				ID:        fmt.Sprintf("event-%d", sequence),
				SessionID: info.ID,
				Sequence:  sequence,
				TurnID:    fmt.Sprintf("turn-%d", (sequence+4)/5),
				Type:      "agent_message",
				AgentName: "coder",
				Content:   `{"text":"hello"}`,
				Timestamp: now,
			})
		}
		window := func(query store.EventQuery) []store.SessionEvent {
			matched := make([]store.SessionEvent, 0, len(stored))
			for _, event := range stored {
				if (query.TurnID == "" || event.TurnID == query.TurnID) && event.Sequence > query.AfterSequence &&
					(query.BeforeSequence == 0 || event.Sequence < query.BeforeSequence) {
					matched = append(matched, event)
				}
			}
			if query.Limit <= 0 || len(matched) <= query.Limit {
				return matched
			}
			if query.AfterSequence > 0 || query.Forward {
				return matched[:query.Limit]
			}
			return matched[len(matched)-query.Limit:]
		}
		var seenEvents, seenHistory []store.EventQuery
		manager := &nativeSessionPageHealthManager{
			StatusFn: func(_ context.Context, id string) (*session.Info, error) {
				if id != info.ID {
					return nil, session.ErrSessionNotFound
				}
				return info, nil
			},
			EventsFn: func(_ context.Context, _ string, query store.EventQuery) ([]store.SessionEvent, error) {
				seenEvents = append(seenEvents, query)
				return window(query), nil
			},
			HistoryFn: func(_ context.Context, _ string, query store.EventQuery) ([]store.TurnHistory, error) {
				seenHistory = append(seenHistory, query)
				bounded := query
				bounded.Limit = 0
				turns := make([]store.TurnHistory, 0, 50)
				for _, event := range window(bounded) {
					if len(turns) == 0 || turns[len(turns)-1].TurnID != event.TurnID {
						turns = append(turns, store.TurnHistory{TurnID: event.TurnID})
					}
					turns[len(turns)-1].Events = append(turns[len(turns)-1].Events, event)
				}
				if query.Limit > 0 && len(turns) > query.Limit {
					turns = turns[len(turns)-query.Limit:]
				}
				return turns, nil
			},
		}
		workspaces := apitest.StubWorkspaceService{
			GetFn: func(context.Context, string) (workspacepkg.Workspace, error) {
				return workspacepkg.Workspace{ID: "ws-1"}, nil
			},
			ResolveFn: func(context.Context, string) (workspacepkg.ResolvedWorkspace, error) {
				return workspacepkg.ResolvedWorkspace{ID: "ws-1", WorkspaceID: "ws-stable"}, nil
			},
		}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Workspaces: workspaces,
			Sessions:   manager,
		}, nativeApproveAllPolicyInputs())
		type pagedEvents struct {
			Events []struct {
				Sequence int64 `json:"sequence"`
			} `json:"events"`
			History []struct {
				TurnID string `json:"turn_id"`
			} `json:"history"`
			Page nativeSessionPage `json:"page"`
		}
		call := func(t *testing.T, id toolspkg.ToolID, input string) pagedEvents {
			t.Helper()
			result, err := registry.Call(
				t.Context(),
				toolspkg.Scope{Operator: true},
				toolspkg.CallRequest{ToolID: id, Input: json.RawMessage(input)},
			)
			if err != nil {
				t.Fatalf("Registry.Call(%s, %s) error = %v", id, input, err)
			}
			var page pagedEvents
			if err := json.Unmarshal(result.Structured, &page); err != nil {
				t.Fatalf("json.Unmarshal(%s) error = %v", id, err)
			}
			return page
		}

		newest := call(t, toolspkg.ToolIDSessionEvents, `{"workspace":"ws-stable","session_id":"sess-1"}`)
		if len(newest.Events) != nativeSessionEventsDefaultLimit || newest.Events[0].Sequence != 201 ||
			newest.Page != (nativeSessionPage{Limit: 50, HasMore: true, NextBeforeSequence: 201}) {
			t.Fatalf("default events page = %d events from %#v, page %#v; want newest 50 with older cursor",
				len(newest.Events), newest.Events[:1], newest.Page)
		}
		older := call(t, toolspkg.ToolIDSessionEvents,
			`{"workspace":"ws-stable","session_id":"sess-1","before_sequence":201,"limit":250}`)
		if len(older.Events) != 200 || older.Events[0].Sequence != 1 || older.Events[199].Sequence != 200 ||
			older.Page != (nativeSessionPage{Limit: 250}) {
			t.Fatalf(
				"older events page = %d events, page %#v; want the remaining 200 events",
				len(older.Events),
				older.Page,
			)
		}
		forward := call(t, toolspkg.ToolIDSessionEvents,
			`{"workspace":"ws-stable","session_id":"sess-1","after_sequence":0,"limit":5}`)
		if len(forward.Events) != 5 || forward.Events[0].Sequence != 1 ||
			forward.Page != (nativeSessionPage{Limit: 5, HasMore: true, NextAfterSequence: 5}) {
			t.Fatalf("forward events page = %#v, page %#v; want first 5 with next cursor", forward.Events, forward.Page)
		}
		history := call(t, toolspkg.ToolIDSessionHistory, `{"workspace":"ws-stable","session_id":"sess-1"}`)
		if len(history.History) != nativeSessionHistoryDefaultLimit || history.History[0].TurnID != "turn-41" ||
			history.Page != (nativeSessionPage{Limit: 10, HasMore: true, NextBeforeSequence: 201}) {
			t.Fatalf("default history page = %d turns, page %#v; want newest 10 turns with older cursor",
				len(history.History), history.Page)
		}
		forwardHistory := call(t, toolspkg.ToolIDSessionHistory,
			`{"workspace":"ws-stable","session_id":"sess-1","after_sequence":0,"limit":3}`)
		nextHistory := call(t, toolspkg.ToolIDSessionHistory,
			`{"workspace":"ws-stable","session_id":"sess-1","after_sequence":11,"limit":3}`)
		if len(forwardHistory.History) != 3 || forwardHistory.History[0].TurnID != "turn-1" ||
			forwardHistory.Page != (nativeSessionPage{Limit: 3, HasMore: true, NextAfterSequence: 11}) ||
			len(nextHistory.History) != 3 || nextHistory.History[0].TurnID != "turn-4" {
			t.Fatalf("forward history pages = %#v %#v / %#v; want oldest turns with a forward cursor",
				forwardHistory.History, forwardHistory.Page, nextHistory.History)
		}
		gotEventQueries, gotHistoryQueries := seenEvents, seenHistory
		if len(gotEventQueries) < 3 || gotEventQueries[0].Limit != 51 ||
			gotEventQueries[1].BeforeSequence != 201 || gotEventQueries[1].Limit != 251 ||
			!gotEventQueries[2].Forward || gotEventQueries[2].Limit != 6 {
			t.Fatalf(
				"event store queries = %#v, want bounded probes honoring explicit limits and cursors",
				gotEventQueries,
			)
		}
		if len(gotHistoryQueries) != 0 {
			t.Fatalf("history store queries = %#v, want event-based complete-turn paging", gotHistoryQueries)
		}
		for _, query := range gotEventQueries[3:] {
			if query.Limit <= 0 {
				t.Fatalf("history event query = %#v, want bounded reads", query)
			}
		}

		_, err := registry.Call(t.Context(), toolspkg.Scope{Operator: true}, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDSessionEvents,
			Input: json.RawMessage(
				`{"workspace":"ws-stable","session_id":"sess-1","after_sequence":3,"before_sequence":9}`,
			),
		})
		toolErr, toolErrMatched := errors.AsType[*toolspkg.ToolError](err)
		if !toolErrMatched || toolErr.Code != toolspkg.ErrorCodeInvalidInput {
			t.Fatalf("Registry.Call(after+before) error = %v, want invalid input", err)
		}
	})

	t.Run("Should route session tools through the existing session manager boundary", func(t *testing.T) {
		t.Parallel()

		now := time.Date(2026, 4, 29, 12, 0, 0, 0, time.UTC)
		stableWorkspaceID := "ws-stable"
		registryWorkspaceID := "ws-1"
		foreignStableWorkspaceID := "ws-foreign-stable"
		workspaceGetCalls := 0
		workspaceResolveCalls := 0
		var seenListQuery session.ListQuery
		var acceptedCreate session.CreateAcceptedOpts
		createdWorktrees := 0
		var submittedPrompt session.SendPromptOpts
		var submittedRewind session.ConversationRewindOptions
		rewindSubmitCalls := 0
		var submittedContinue session.ContinueSessionOpts
		continueSubmitCalls := 0
		var submittedFork session.ForkSessionOpts
		var selectedRuntime session.RuntimeSelection
		var selectedRuntimeRevision int64
		var clearedRuntimeRevision int64
		var archiveTarget string
		var archiveWithStopTarget string
		var unarchiveTarget string
		var renamedTarget string
		var detachedTarget string
		var renamedName string
		renameCalls := 0
		promptSubmitCalls := 0
		var listedInputSessionID string
		clearInputCalls := 0
		var replacedInput struct {
			sessionID string
			entryID   string
			opts      session.ReplacePendingInputOpts
		}
		var canceledInput struct {
			sessionID string
			entryID   string
		}
		var promotedInput struct {
			sessionID string
			entryID   string
			opts      session.PromotePendingInputOpts
		}
		promptEvents := make(chan acp.AgentEvent)
		promptAccepted := make(chan struct{})
		info := &session.Info{
			ID:                "sess-1",
			ProfileID:         store.DefaultProfileID,
			AgentName:         "coder",
			WorkspaceID:       registryWorkspaceID,
			RuntimeStatus:     session.RuntimeStatusRecovering,
			RuntimeTransition: session.RuntimeTransitionAutomaticRecovery,
			RuntimeGeneration: 2,
			RuntimeRecovery: &store.SessionRuntimeRecovery{
				Attempt:       2,
				MaxAttempts:   3,
				Generation:    3,
				StartedAt:     now.Add(-time.Second),
				LastAttemptAt: now,
			},
			State:     session.StateActive,
			CreatedAt: now,
			UpdatedAt: now,
		}
		workspaces := apitest.StubWorkspaceService{
			GetFn: func(_ context.Context, ref string) (workspacepkg.Workspace, error) {
				workspaceGetCalls++
				switch ref {
				case stableWorkspaceID, registryWorkspaceID:
					return workspacepkg.Workspace{ID: registryWorkspaceID}, nil
				case foreignStableWorkspaceID, "ws-other":
					return workspacepkg.Workspace{ID: "ws-other"}, nil
				default:
					return workspacepkg.Workspace{}, workspacepkg.ErrWorkspaceNotFound
				}
			},
			ResolveFn: func(_ context.Context, ref string) (workspacepkg.ResolvedWorkspace, error) {
				workspaceResolveCalls++
				switch ref {
				case stableWorkspaceID, registryWorkspaceID:
					return workspacepkg.ResolvedWorkspace{
						ID:          registryWorkspaceID,
						WorkspaceID: stableWorkspaceID,
					}, nil
				case foreignStableWorkspaceID, "ws-other":
					return workspacepkg.ResolvedWorkspace{
						ID:          "ws-other",
						WorkspaceID: foreignStableWorkspaceID,
					}, nil
				default:
					return workspacepkg.ResolvedWorkspace{}, workspacepkg.ErrWorkspaceNotFound
				}
			},
		}
		manager := &nativeSessionPageHealthManager{
			CreateAcceptedFn: func(_ context.Context, optsInput *session.CreateAcceptedOpts) (*session.Info, error) {
				opts := *optsInput

				acceptedCreate = opts
				return &session.Info{
					ID:          "sess-created",
					AgentName:   opts.Session.AgentName,
					WorkspaceID: opts.Session.Workspace,
					WorktreeID:  opts.Session.Worktree,
					State:       session.StateActive,
				}, nil
			},
			ListAllFn: func(context.Context) ([]*session.Info, error) {
				return []*session.Info{info}, nil
			},
			ListPageFn: func(_ context.Context, query session.ListQuery) (session.ListPage, error) {
				seenListQuery = query
				return session.ListPage{
					Sessions:   []*session.Info{info},
					NextCursor: "cursor-next",
					HasMore:    true,
					Total:      3,
					Limit:      2,
				}, nil
			},
			StatusFn: func(_ context.Context, id string) (*session.Info, error) {
				if id != "sess-1" {
					return nil, session.ErrSessionNotFound
				}
				return info, nil
			},
			ArchiveFn: func(_ context.Context, workspaceID string, id string) (*session.Info, error) {
				archiveTarget = workspaceID + "/" + id
				archived := *info
				archived.State = session.StateStopped
				archivedAt := now.Add(time.Minute)
				archived.ArchivedAt = &archivedAt
				return &archived, nil
			},
			ArchiveWithStopFn: func(_ context.Context, workspaceID string, id string) (*session.Info, error) {
				archiveWithStopTarget = workspaceID + "/" + id
				archived := *info
				archived.State = session.StateStopped
				archivedAt := now.Add(time.Minute)
				archived.ArchivedAt = &archivedAt
				return &archived, nil
			},
			UnarchiveFn: func(_ context.Context, workspaceID string, id string) (*session.Info, error) {
				unarchiveTarget = workspaceID + "/" + id
				restored := *info
				restored.State = session.StateStopped
				return &restored, nil
			},
			RenameFn: func(_ context.Context, workspaceID string, id string, name string) (*session.Info, error) {
				renameCalls++
				renamedTarget = workspaceID + "/" + id
				renamedName = name
				renamed := *info
				renamed.Name = name
				return &renamed, nil
			},
			DetachSessionFn: func(_ context.Context, workspaceID string, id string) (*session.Info, error) {
				detachedTarget = workspaceID + "/" + id
				detached := *info
				detached.Lineage = &store.SessionLineage{RootSessionID: id}
				return &detached, nil
			},
			SetRuntimeSelectionFn: func(
				_ context.Context,
				id string,
				selection session.RuntimeSelection,
				expectedRevision int64,
			) (*session.Info, error) {
				if id != info.ID {
					return nil, session.ErrSessionNotFound
				}
				selectedRuntime = selection
				selectedRuntimeRevision = expectedRevision
				info.SelectedRuntime = &selection
				info.RuntimeSelectionRevision = expectedRevision + 1
				return info, nil
			},
			ClearRuntimeSelectionFn: func(
				_ context.Context,
				id string,
				expectedRevision int64,
			) (*session.Info, error) {
				if id != info.ID {
					return nil, session.ErrSessionNotFound
				}
				clearedRuntimeRevision = expectedRevision
				info.SelectedRuntime = nil
				info.RuntimeSelectionRevision = expectedRevision + 1
				return info, nil
			},
			SendPromptFn: func(
				_ context.Context,
				id string,
				opts session.SendPromptOpts,
			) (session.SendPromptResult, error) {
				if id != "sess-1" {
					return session.SendPromptResult{}, session.ErrSessionNotFound
				}
				promptSubmitCalls++
				submittedPrompt = opts
				close(promptAccepted)
				return session.SendPromptResult{
					Status:    "accepted",
					Delivery:  store.SessionInputDeliveryDirect,
					NewTurnID: "turn-native",
					Events:    promptEvents,
				}, nil
			},
			ContinueFn: func(
				_ context.Context,
				opts session.ContinueSessionOpts,
			) (session.DeriveResult, error) {
				// The manager owns source ownership: a foreign workspace finds no source.
				if opts.WorkspaceID != info.WorkspaceID {
					return session.DeriveResult{}, session.ErrSessionNotFound
				}
				continueSubmitCalls++
				submittedContinue = opts
				switch opts.IdempotencyKey {
				case "idem-native-postcommit":
					return session.DeriveResult{
						ChildSessionID: "sess-committed", Kind: store.LineageKindContinue,
						SourceSessionID: opts.SourceSessionID,
					}, &acp.FailureError{Kind: store.FailureProviderAuth, Summary: "not authenticated"}
				case "idem-native-child-replaced":
					return session.DeriveResult{
						ChildSessionID: "sess-committed", Kind: store.LineageKindContinue,
						SourceSessionID: opts.SourceSessionID,
					}, &store.SessionReplacedError{SuccessorID: "sess-current"}
				case "idem-native-model":
					modelErr := diagnostics.NewStructuredError(
						diagnostics.NewItem(diagnostics.ItemSpec{
							ID: "provider.negotiation.model_unavailable", Code: contract.CodeModelUnavailable,
							Category: contract.CategoryProvider, Title: "Provider configuration is unavailable",
							Message: `acp: model "gone" is unavailable`, Severity: contract.SeverityError,
							DataFreshness: contract.FreshnessLive,
						}),
						&acp.NegotiationError{
							Code:      contract.CodeModelUnavailable,
							Stage:     "model",
							Requested: "gone",
						},
					)
					// The first message's runtime start refused the model after the commit; the
					// chain carries the agent's stderr, which only the daemon log may show.
					startErr := &acp.AcceptedStartError{
						Cause: fmt.Errorf("%w: stderr=2026/09/29 INFO connection closed", modelErr),
					}
					return session.DeriveResult{
						ChildSessionID: "sess-committed", Kind: store.LineageKindContinue,
						SourceSessionID: opts.SourceSessionID,
					}, fmt.Errorf("session: admit first message of derived session %q: %w", "sess-committed", startErr)
				case "idem-native-activation":
					// Registration committed, then the child's activation failed.
					return session.DeriveResult{
						ChildSessionID: "sess-committed", Kind: store.LineageKindContinue,
						SourceSessionID: opts.SourceSessionID,
					}, errors.New("session: activate: acp: subprocess exited: exit status 1: stderr=panic: boom")
				}
				return session.DeriveResult{
					Child: &session.Info{
						ID: "sess-continued", AgentName: "codex", WorkspaceID: info.WorkspaceID,
						State: session.StateActive, CreatedAt: info.CreatedAt, UpdatedAt: info.UpdatedAt,
					},
					ChildSessionID: "sess-continued", Kind: store.LineageKindContinue,
					SourceSessionID: opts.SourceSessionID, OriginAgentName: info.AgentName,
					Seed: session.DeriveSeedReplay, ReplayMessageCount: 4, ReplayBytes: 512,
					FirstPrompt: store.SessionDerivationFirstPromptAdmitted,
				}, nil
			},
			ForkFn: func(_ context.Context, opts session.ForkSessionOpts) (session.DeriveResult, error) {
				if opts.WorkspaceID != info.WorkspaceID {
					return session.DeriveResult{}, session.ErrSessionNotFound
				}
				submittedFork = opts
				return session.DeriveResult{
					ChildSessionID: "sess-forked", Kind: store.LineageKindFork,
					SourceSessionID: opts.SourceSessionID, OriginAgentName: info.AgentName,
					OriginMessageID: opts.MessageID, ThroughTurnID: "turn-3",
					Seed: session.DeriveSeedReplay, FirstPrompt: store.SessionDerivationFirstPromptStaged,
				}, nil
			},
			RewindFn: func(
				_ context.Context,
				id string,
				opts session.ConversationRewindOptions,
			) (session.ConversationRewindResult, error) {
				if id != info.ID {
					return session.ConversationRewindResult{}, session.ErrSessionNotFound
				}
				rewindSubmitCalls++
				submittedRewind = opts
				return session.ConversationRewindResult{
					Session: &session.Session{
						ID: info.ID, AgentName: info.AgentName, WorkspaceID: info.WorkspaceID,
						State: info.State, CreatedAt: info.CreatedAt, UpdatedAt: info.UpdatedAt,
					},
					TranscriptEpoch: 4,
					TargetMessageID: "msg-native-rewind",
					ArchivedFrom:    18,
					ArchivedThrough: 26,
					ArchivedEvents:  9,
					Generation:      7,
					MaxSequence:     17,
					DraftText:       "try another path",
				}, nil
			},
			ClearPendingInputsFn: func(
				_ context.Context, id string, caller session.PromptCaller, expected ...string,
			) (session.ClearPendingInputsResult, error) {
				if expected != nil {
					t.Fatalf("unexpected clear precondition = %v", expected)
				}
				if id != "sess-1" || caller.Kind != "human" || caller.ID != "operator" {
					t.Fatalf("native clear target/actor = %q, %#v", id, caller)
				}
				clearInputCalls++
				return session.ClearPendingInputsResult{
					ClearedCount: 1, QueueGeneration: 5,
					Inputs: []session.PendingInput{{ID: "input-queued", Status: "canceled"}},
				}, nil
			},
			ListPendingInputsFn: func(_ context.Context, id string) ([]session.PendingInput, error) {
				listedInputSessionID = id
				return []session.PendingInput{{
					ID:              "input-queued",
					SessionID:       id,
					MessageID:       "msg-queued",
					IdempotencyKey:  "idem-queued",
					TargetTurnID:    "turn-active",
					Status:          "queued",
					Mode:            session.BusyInputModeQueue,
					Delivery:        store.SessionInputDeliveryAfterTurn,
					Text:            "queued review",
					QueueGeneration: 4,
					EnqueuedAt:      now,
				}}, nil
			},
			ReplacePendingInputFn: func(
				_ context.Context,
				id string,
				entryID string,
				opts session.ReplacePendingInputOpts,
			) (session.PendingInput, error) {
				replacedInput.sessionID = id
				replacedInput.entryID = entryID
				replacedInput.opts = opts
				return session.PendingInput{
					ID:              entryID,
					SessionID:       id,
					MessageID:       opts.MessageID,
					IdempotencyKey:  opts.IdempotencyKey,
					Status:          "queued",
					Mode:            session.BusyInputModeQueue,
					Delivery:        store.SessionInputDeliveryAfterTurn,
					Text:            opts.Text,
					QueueGeneration: 4,
					EnqueuedAt:      now,
				}, nil
			},
			CancelQueuedFn: func(
				_ context.Context,
				id string,
				entryID string,
			) (session.SendPromptResult, error) {
				canceledInput.sessionID = id
				canceledInput.entryID = entryID
				return session.SendPromptResult{
					Status:          "canceled",
					Mode:            session.BusyInputModeQueue,
					Delivery:        store.SessionInputDeliveryNone,
					QueueEntryID:    entryID,
					QueueGeneration: 4,
				}, nil
			},
			PromotePendingInputFn: func(
				_ context.Context,
				id string,
				entryID string,
				opts session.PromotePendingInputOpts,
			) (session.SendPromptResult, error) {
				promotedInput.sessionID = id
				promotedInput.entryID = entryID
				promotedInput.opts = opts
				return session.SendPromptResult{
					Status:          "steering",
					Mode:            session.BusyInputModeSteer,
					Delivery:        store.SessionInputDeliveryInterruptThenPrompt,
					MessageID:       opts.MessageID,
					IdempotencyKey:  opts.IdempotencyKey,
					QueueEntryID:    entryID,
					QueueGeneration: 4,
				}, nil
			},
			EventsFn: func(_ context.Context, id string, query store.EventQuery) ([]store.SessionEvent, error) {
				exactQueries := []store.EventQuery{
					{Limit: 2, Archive: store.EventArchiveUnarchived},
					{Limit: nativeSessionEventsDefaultLimit, Archive: store.EventArchiveUnarchived},
					{Limit: 1, Forward: true, TurnID: "turn-1", Archive: store.EventArchiveUnarchived},
					{
						Limit:   nativeSessionEventsDefaultLimit,
						Forward: true,
						TurnID:  "turn-1",
						Archive: store.EventArchiveUnarchived,
					},
				}
				matched := slices.ContainsFunc(exactQueries, func(expected store.EventQuery) bool {
					return reflect.DeepEqual(query, expected)
				})
				if id != "sess-1" || !matched {
					t.Fatalf(
						"Events query = %q %#v, want an exact event probe, turn scan, start lookup or hydration query",
						id,
						query,
					)
				}
				return []store.SessionEvent{{
					ID:        "event-1",
					SessionID: id,
					Sequence:  1,
					TurnID:    "turn-1",
					Type:      acp.EventTypeRuntimeRecoveryStarted,
					AgentName: "coder",
					Content:   `{"raw":{"attempt":2,"max_attempts":3,"generation":3}}`,
					Timestamp: now,
				}}, nil
			},
			HistoryFn: func(_ context.Context, id string, query store.EventQuery) ([]store.TurnHistory, error) {
				if id != "sess-1" || query.Limit != 2 {
					t.Fatalf("History query = %q %#v", id, query)
				}
				return []store.TurnHistory{{
					TurnID: "turn-1",
					Events: []store.SessionEvent{{
						ID:        "event-1",
						SessionID: id,
						Sequence:  1,
						TurnID:    "turn-1",
						Type:      "agent_message",
						AgentName: "coder",
						Content:   `{"text":"hello"}`,
						Timestamp: now,
					}},
				}}, nil
			},
			healthByID: map[string]heartbeat.SessionHealth{
				"sess-1": {
					SessionID:   "sess-1",
					WorkspaceID: registryWorkspaceID,
					AgentName:   "coder",
					State:       heartbeat.SessionHealthStateIdle,
					Health:      heartbeat.SessionHealthHealthy,
					Attachable:  true,
					UpdatedAt:   now,
				},
			},
		}
		worktrees := &nativeWorktreeServiceStub{create: func(
			_ context.Context,
			workspaceID string,
			opts worktree.CreateOptions,
		) (*worktree.Worktree, error) {
			createdWorktrees++
			if workspaceID != registryWorkspaceID || opts.Name != "native-feature" ||
				opts.Origin != worktree.OriginManual {
				t.Fatalf("Create() = workspace %q opts %#v", workspaceID, opts)
			}
			return &worktree.Worktree{ID: "wt-created", WorkspaceID: workspaceID}, nil
		}}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Workspaces: workspaces,
			Sessions:   manager,
			Worktrees:  worktrees,
		}, nativeApproveAllPolicyInputs())

		for _, tc := range []struct {
			id    toolspkg.ToolID
			input json.RawMessage
			want  []byte
		}{
			{toolspkg.ToolIDSessionList, nil, []byte(`"sess-1"`)},
			{toolspkg.ToolIDSessionStatus, json.RawMessage(`{"workspace":"ws-stable","session_id":"sess-1","result_view":"full"}`), []byte(`"max_attempts":3`)},
			{toolspkg.ToolIDSessionEvents, json.RawMessage(`{"workspace":"ws-stable","session_id":"sess-1","limit":1}`), []byte(`"runtime_recovery_started"`)},
			{toolspkg.ToolIDSessionEvents, json.RawMessage(`{"workspace":"ws-stable","session_id":"sess-1","limit":1}`), []byte(`"page":{"limit":1,"has_more":false}`)},
			{toolspkg.ToolIDSessionHistory, json.RawMessage(`{"workspace":"ws-stable","session_id":"sess-1","limit":1}`), []byte(`"turn-1"`)},
			{toolspkg.ToolIDSessionHistory, json.RawMessage(`{"workspace":"ws-stable","session_id":"sess-1","limit":1}`), []byte(`"page":{"limit":1,"has_more":false}`)},
			{toolspkg.ToolIDSessionDescribe, json.RawMessage(`{"workspace":"ws-stable","session_id":"sess-1","limit":1}`), []byte(`"history"`)},
		} {
			t.Run(tc.id.String(), func(t *testing.T) {
				result, err := registry.Call(
					t.Context(),
					toolspkg.Scope{Operator: true},
					toolspkg.CallRequest{ToolID: tc.id, Input: tc.input},
				)
				if err != nil {
					t.Fatalf("Registry.Call(%s) error = %v", tc.id, err)
				}
				requireNativeStructuredContains(t, result, tc.want)
			})
		}

		setRuntimeResult, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSessionRuntimeSet,
				Input: json.RawMessage(
					`{"workspace":"ws-stable","session_id":"sess-1","runtime":{"provider":"claude","model":"claude-fable-5","reasoning_effort":"max"}}`,
				),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(session_runtime_set) error = %v", err)
		}
		if selectedRuntime.Provider != "claude" || selectedRuntime.Model != "claude-fable-5" ||
			selectedRuntime.ReasoningEffort != "max" || selectedRuntimeRevision != 0 {
			t.Fatalf("session_runtime_set selection = %#v revision %d", selectedRuntime, selectedRuntimeRevision)
		}
		requireNativeStructuredContains(t, setRuntimeResult, []byte(`"selection_revision":1`))

		clearRuntimeResult, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSessionRuntimeClear,
				Input:  json.RawMessage(`{"workspace":"ws-stable","session_id":"sess-1"}`),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(session_runtime_clear) error = %v", err)
		}
		if clearedRuntimeRevision != 1 {
			t.Fatalf("session_runtime_clear revision = %d, want 1", clearedRuntimeRevision)
		}
		requireNativeStructuredContains(t, clearRuntimeResult, []byte(`"selection_revision":2`))

		createdResult, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSessionCreate,
				Input: json.RawMessage(
					`{"workspace":"ws-stable","agent":"coder","name":"native","worktree":"wt-ready"}`,
				),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(session_create) error = %v", err)
		}
		if acceptedCreate.Session.AgentName != "coder" || acceptedCreate.Session.Name != "native" ||
			acceptedCreate.Session.Workspace != registryWorkspaceID || acceptedCreate.Session.Worktree != "wt-ready" {
			t.Fatalf("session_create opts = %#v", acceptedCreate)
		}
		if acceptedCreate.Session.Lineage != nil {
			t.Fatalf(
				"session_create operator lineage = %#v, want unlinked operator create",
				acceptedCreate.Session.Lineage,
			)
		}
		requireNativeStructuredContains(t, createdResult, []byte(`"sess-created"`))

		materializedResult, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSessionCreate,
				Input: json.RawMessage(
					`{"workspace":"ws-stable","agent":"coder","new_worktree":{"name":"native-feature"}}`,
				),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(session_create new worktree) error = %v", err)
		}
		if createdWorktrees != 1 || acceptedCreate.Session.Worktree != "wt-created" {
			t.Fatalf("session_create new worktree calls = %d opts = %#v", createdWorktrees, acceptedCreate)
		}
		requireNativeStructuredContains(t, materializedResult, []byte(`"worktree_id":"wt-created"`))

		boundCreateResult, err := registry.Call(
			t.Context(),
			toolspkg.Scope{
				ProfileID: store.DefaultProfileID, SessionID: "sess-1",
				WorkspaceID: registryWorkspaceID, AgentName: "coder",
			},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSessionCreate,
				Input:  json.RawMessage(`{"agent":"coder","name":"provenance-peer"}`),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(session_create bound) error = %v", err)
		}
		if acceptedCreate.Session.Lineage == nil ||
			acceptedCreate.Session.Lineage.ParentSessionID != "sess-1" {
			t.Fatalf(
				"session_create bound lineage = %#v, want caller parent sess-1",
				acceptedCreate.Session.Lineage,
			)
		}
		requireNativeStructuredContains(t, boundCreateResult, []byte(`"sess-created"`))

		_, err = registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSessionPrompt,
				Input: json.RawMessage(
					`{"workspace":"ws-stable","session_id":"sess-1","message":"review","message_id":"msg-native-missing-fence","idempotency_key":"idem-native-missing-fence","mode":"steer"}`,
				),
			},
		)
		if err != nil || promptSubmitCalls != 1 || submittedPrompt.ExpectedTurnID != "" {
			t.Fatalf(
				"immediate automatic-fence admission: calls=%d, opts=%#v, error=%v",
				promptSubmitCalls,
				submittedPrompt,
				err,
			)
		}
		if !errors.Is(submittedPrompt.DeliveryContext.Err(), context.Canceled) {
			t.Fatal("immediate acceptance retained an unused event subscription")
		}
		close(promptEvents)
		promptEvents = make(chan acp.AgentEvent)
		promptAccepted = make(chan struct{})

		workspaceCallsBeforeInvalidInput := workspaceGetCalls + workspaceResolveCalls
		inputAdapter := &daemonNativeTools{deps: &daemonNativeToolsDeps{
			Workspaces: workspaces,
			Sessions:   manager,
		}}
		for _, testCase := range []struct {
			name   string
			toolID toolspkg.ToolID
			input  json.RawMessage
			call   toolspkg.NativeToolFunc
		}{
			{
				name:   "replace validates identity before workspace lookup",
				toolID: toolspkg.ToolIDSessionInputReplace,
				input: json.RawMessage(
					`{"workspace":"ws-stable","session_id":"sess-1","queue_entry_id":"input-queued","text":"revised review","message_id":"msg-revised","idempotency_key":" "}`,
				),
				call: inputAdapter.sessionInputReplace,
			},
			{
				name:   "promote validates turn fence before workspace lookup",
				toolID: toolspkg.ToolIDSessionInputPromote,
				input: json.RawMessage(
					`{"workspace":"ws-stable","session_id":"sess-1","queue_entry_id":"input-queued","text":"steer now","message_id":"msg-steer","idempotency_key":"idem-steer","expected_turn_id":" "}`,
				),
				call: inputAdapter.sessionInputPromote,
			},
			{
				name:   "rewind requires every transcript fence before workspace lookup",
				toolID: toolspkg.ToolIDSessionRewind,
				input: json.RawMessage(
					`{"workspace":"ws-stable","session_id":"sess-1","message_id":"msg-rewind",` +
						`"idempotency_key":"idem-rewind","expected_generation":0,"expected_max_sequence":0}`,
				),
				call: inputAdapter.sessionRewind,
			},
			{
				name:   "rewind rejects a negative transcript fence before workspace lookup",
				toolID: toolspkg.ToolIDSessionRewind,
				input: json.RawMessage(
					`{"workspace":"ws-stable","session_id":"sess-1","message_id":"msg-rewind",` +
						`"idempotency_key":"idem-rewind","expected_epoch":0,` +
						`"expected_generation":-1,"expected_max_sequence":0}`,
				),
				call: inputAdapter.sessionRewind,
			},
		} {
			t.Run(testCase.name, func(t *testing.T) {
				_, callErr := testCase.call(
					t.Context(),
					toolspkg.Scope{Operator: true},
					toolspkg.CallRequest{ToolID: testCase.toolID, Input: testCase.input},
				)
				requireToolReason(t, callErr, toolspkg.ErrToolInvalidInput, toolspkg.ReasonSchemaInvalid)
				if got := workspaceGetCalls + workspaceResolveCalls; got != workspaceCallsBeforeInvalidInput {
					t.Fatalf(
						"workspace lookup calls = %d, want %d before local validation",
						got,
						workspaceCallsBeforeInvalidInput,
					)
				}
			})
		}

		type promptCall struct {
			result toolspkg.ToolResult
			err    error
		}
		promptCalls := make(chan promptCall, 1)
		go func() {
			result, callErr := registry.Call(
				t.Context(),
				toolspkg.Scope{Operator: true},
				toolspkg.CallRequest{
					ToolID: toolspkg.ToolIDSessionPrompt,
					Input: json.RawMessage(
						`{"workspace":"ws-stable","session_id":"sess-1","message":"review","message_id":"msg-native","idempotency_key":"idem-native","wait":true,"mode":"steer","expected_turn_id":"  turn-active  ","runtime":{"provider":"codex","model":"gpt-5.6-sol","reasoning_effort":"high","speed":"fast"}}`,
					),
				},
			)
			promptCalls <- promptCall{result: result, err: callErr}
		}()
		select {
		case call := <-promptCalls:
			if call.err != nil {
				t.Fatalf("Registry.Call(session_prompt) error = %v", call.err)
			}
			t.Fatalf("Registry.Call(session_prompt) returned before its live stream closed: %#v", call)
		case <-promptAccepted:
		}
		select {
		case call := <-promptCalls:
			t.Fatalf("Registry.Call(session_prompt) returned before its live stream closed: %#v", call)
		default:
		}
		promptEvents <- acp.AgentEvent{Type: acp.EventTypeDone, TurnID: "turn-native"}
		close(promptEvents)
		promptCallResult := <-promptCalls
		if promptCallResult.err != nil {
			t.Fatalf("Registry.Call(session_prompt) error = %v", promptCallResult.err)
		}
		if submittedPrompt.Message != "review" || submittedPrompt.MessageID != "msg-native" ||
			submittedPrompt.IdempotencyKey != "idem-native" || submittedPrompt.Mode != session.BusyInputModeSteer ||
			submittedPrompt.ExpectedTurnID != "turn-active" || submittedPrompt.Runtime == nil ||
			submittedPrompt.Runtime.Provider != "codex" || submittedPrompt.Runtime.Model != "gpt-5.6-sol" ||
			submittedPrompt.Runtime.ReasoningEffort != "high" || submittedPrompt.Runtime.Speed != "fast" {
			t.Fatalf("session_prompt opts = %#v", submittedPrompt)
		}
		requireNativeStructuredContains(t, promptCallResult.result, []byte(`"delivery":"direct"`))

		promptEvents = make(chan acp.AgentEvent, 1)
		promptEvents <- acp.AgentEvent{
			Type:  acp.EventTypeError,
			Error: "peer disconnected before response",
			Failure: &store.SessionFailure{
				Kind:    store.FailureProcess,
				Summary: "ACP subprocess exited unexpectedly",
			},
		}
		close(promptEvents)
		promptAccepted = make(chan struct{})
		_, err = registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSessionPrompt,
				Input: json.RawMessage(
					`{"workspace":"ws-stable","session_id":"sess-1","message":"continue","message_id":"msg-native-failed","idempotency_key":"idem-native-failed","wait":true}`,
				),
			},
		)
		toolErr, ok := errors.AsType[*toolspkg.ToolError](err)
		if !ok || toolErr.Code != toolspkg.ErrorCodeBackendFailed ||
			!slices.Contains(toolErr.ReasonCodes, toolspkg.ReasonBackendDead) {
			t.Fatalf("Registry.Call(session_prompt) error = %#v, want backend_dead", err)
		}
		if !strings.Contains(toolErr.Message, "runtime process exited") {
			t.Fatalf("Registry.Call(session_prompt) message = %q, want clear process failure", toolErr.Message)
		}

		promptEvents = make(chan acp.AgentEvent, 1)
		promptEvents <- acp.AgentEvent{
			Type: acp.EventTypeAgentMessage,
			Text: "partial before EOF",
		}
		close(promptEvents)
		promptAccepted = make(chan struct{})
		_, err = registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSessionPrompt,
				Input: json.RawMessage(
					`{"workspace":"ws-stable","session_id":"sess-1","message":"retry","message_id":"msg-native-incomplete","idempotency_key":"idem-native-incomplete","wait":true}`,
				),
			},
		)
		toolErr, ok = errors.AsType[*toolspkg.ToolError](err)
		if !ok || toolErr.Code != toolspkg.ErrorCodeBackendFailed ||
			!slices.Contains(toolErr.ReasonCodes, toolspkg.ReasonBackendUnhealthy) {
			t.Fatalf("Registry.Call(session_prompt incomplete) error = %#v, want backend unhealthy", err)
		}
		if !strings.Contains(toolErr.Message, "ended before a terminal event") {
			t.Fatalf(
				"Registry.Call(session_prompt incomplete) message = %q, want explicit EOF failure",
				toolErr.Message,
			)
		}

		// Invariant: the native prompt wait ends when the caller cancels an open stream.
		// Owner: daemon native prompt response. Suite: TestDaemonNativeTools.
		promptEvents = make(chan acp.AgentEvent)
		promptAccepted = make(chan struct{})
		waitCtx, cancelWait := context.WithCancel(t.Context())
		defer cancelWait()
		waitDone := make(chan error, 1)
		var waitWorker sync.WaitGroup
		defer waitWorker.Wait()
		defer close(promptEvents)
		waitWorker.Go(func() {
			_, callErr := registry.Call(
				waitCtx,
				toolspkg.Scope{Operator: true},
				toolspkg.CallRequest{
					ToolID: toolspkg.ToolIDSessionPrompt,
					Input: json.RawMessage(
						`{"workspace":"ws-stable","session_id":"sess-1","message":"wait","message_id":"msg-native-canceled","idempotency_key":"idem-native-canceled","wait":true}`,
					),
				},
			)
			waitDone <- callErr
		})
		select {
		case <-promptAccepted:
		case callErr := <-waitDone:
			t.Fatalf("session_prompt returned before admission: %v", callErr)
		case <-time.After(10 * time.Second):
			t.Fatal("session_prompt did not reach admission")
		}
		cancelWait()
		select {
		case callErr := <-waitDone:
			requireToolCode(t, callErr, toolspkg.ErrorCodeCanceled)
		case <-time.After(10 * time.Second):
			t.Fatal("session_prompt waited for the open stream after cancellation")
		}

		rewindResult, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSessionRewind,
				Input: json.RawMessage(
					`{"workspace":"ws-stable","session_id":"sess-1","message_id":"msg-native-rewind",` +
						`"idempotency_key":"idem-native-rewind","expected_epoch":3,` +
						`"expected_generation":6,"expected_max_sequence":26}`,
				),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(session_rewind) error = %v", err)
		}
		if submittedRewind.MessageID != "msg-native-rewind" ||
			submittedRewind.IdempotencyKey != "idem-native-rewind" ||
			submittedRewind.ExpectedEpoch != 3 || submittedRewind.ExpectedGeneration != 6 ||
			submittedRewind.ExpectedMaxSequence != 26 || submittedRewind.StopIfRunning ||
			submittedRewind.RestoreFiles || submittedRewind.ExpectedTurnID != "" || submittedRewind.ExpectedRestorePlanDigest != "" {
			t.Fatalf("session_rewind opts = %#v", submittedRewind)
		}
		requireNativeStructuredContains(t, rewindResult, []byte(`"draft_text":"try another path"`))
		if rewindSubmitCalls != 1 {
			t.Fatalf("RewindConversation calls = %d, want 1", rewindSubmitCalls)
		}

		// Invariant: native Continue forwards replacement to the daemon. Suite: native tool dispatch.
		continueResult, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSessionContinue,
				Input: json.RawMessage(
					`{"workspace":"ws-stable","session_id":"sess-1","agent":"codex","route":2,` +
						`"message":"carry on","replace_source":true,"idempotency_key":"idem-native-continue"}`,
				),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(session_continue) error = %v", err)
		}
		if submittedContinue.SourceSessionID != "sess-1" || submittedContinue.AgentName != "codex" ||
			!submittedContinue.ReplaceSource || submittedContinue.Route != 2 || submittedContinue.Runtime != nil ||
			submittedContinue.Message != "carry on" || submittedContinue.IdempotencyKey != "idem-native-continue" {
			t.Fatalf("session_continue opts = %#v", submittedContinue)
		}
		requireNativeStructuredContains(t, continueResult, []byte(`"first_prompt":"admitted"`))
		requireNativeStructuredContains(t, continueResult, []byte(`"child_session_id":"sess-continued"`))
		_, err = registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSessionContinue,
				Input: json.RawMessage(
					`{"workspace":"ws-foreign-stable","session_id":"sess-1","agent":"codex",` +
						`"idempotency_key":"idem-foreign-continue"}`,
				),
			},
		)
		requireToolReason(t, err, toolspkg.ErrToolNotFound, toolspkg.ReasonToolUnknown)
		requireNativeDerivePartial(t, err, `"code":"session_not_found"`)
		bootErr := nativeDeriveToolError(toolspkg.ToolIDSessionContinue,
			core.DeriveFailure(admission.ErrStarting, session.DeriveResult{}))
		requireNativeDerivePartial(t, bootErr, `"code":"new_work_admission_unavailable"`)
		requireNativeDerivePartial(t, bootErr, `"retryable":true`)
		requireNativeDeriveMessage(t, bootErr, admission.ErrStarting.Error())
		if continueSubmitCalls != 1 {
			t.Fatalf("ContinueSession calls = %d, want 1 after a foreign-workspace source", continueSubmitCalls)
		}
		_, err = registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSessionContinue,
				Input: json.RawMessage(
					`{"workspace":"ws-stable","session_id":"sess-1","agent":"codex","message":"go",` +
						`"idempotency_key":"idem-native-postcommit"}`,
				),
			},
		)
		requireNativeDerivePartial(t, err, `"child_session_id":"sess-committed"`)
		// Invariant: registry remapping preserves the first derive receipt and the successor.
		_, err = registry.Call(t.Context(), toolspkg.Scope{Operator: true}, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDSessionContinue,
			Input: json.RawMessage(`{"workspace":"ws-stable","session_id":"sess-1","agent":"codex","message":"go",` +
				`"idempotency_key":"idem-native-child-replaced"}`),
		})
		requireNativeDerivePartial(t, err, `"child_session_id":"sess-committed"`)
		requireNativeDerivePartial(t, err, `"successor_session_id":"sess-current"`)
		if refusal, ok := errors.AsType[*toolspkg.ToolError](err); !ok || refusal.PartialResult == nil ||
			!strings.Contains(refusal.PartialResult.Preview, "retry the same idempotency_key") {
			t.Fatalf("native replacement refusal lost retry guidance: %v", err)
		}
		for _, tc := range []struct{ key, want, message string }{
			{
				"idem-native-model", `"code":"model_unavailable"`,
				`Provider configuration is unavailable: acp: model "gone" is unavailable`,
			},
			{"idem-native-activation", `"child_session_id":"sess-committed"`, "The new session couldn't start."},
		} {
			_, err = registry.Call(
				t.Context(),
				toolspkg.Scope{Operator: true},
				toolspkg.CallRequest{
					ToolID: toolspkg.ToolIDSessionContinue,
					Input: json.RawMessage(
						`{"workspace":"ws-stable","session_id":"sess-1","agent":"codex","message":"go",` +
							`"idempotency_key":"` + tc.key + `"}`,
					),
				},
			)
			requireNativeDerivePartial(t, err, tc.want)
			requireNativeDerivePartial(t, err, `"child_session_id":"sess-committed"`)
			requireNativeDeriveMessage(t, err, tc.message)
		}

		forkResult, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSessionFork,
				Input: json.RawMessage(
					`{"workspace":"ws-stable","session_id":"sess-1","message_id":"msg_3",` +
						`"idempotency_key":"idem-native-fork"}`,
				),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(session_fork) error = %v", err)
		}
		if submittedFork.SourceSessionID != "sess-1" || submittedFork.MessageID != "msg_3" ||
			submittedFork.IdempotencyKey != "idem-native-fork" || submittedFork.WorkspaceID == "" {
			t.Fatalf("session_fork opts = %#v", submittedFork)
		}
		requireNativeStructuredContains(t, forkResult, []byte(`"kind":"fork"`))
		requireNativeStructuredContains(t, forkResult, []byte(`"origin_message_id":"msg_3"`))
		_, err = registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSessionFork,
				Input: json.RawMessage(
					`{"workspace":"ws-foreign-stable","session_id":"sess-1","idempotency_key":"idem-foreign-fork"}`,
				),
			},
		)
		requireToolReason(t, err, toolspkg.ErrToolNotFound, toolspkg.ReasonToolUnknown)

		_, err = registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSessionRewind,
				Input: json.RawMessage(
					`{"workspace":"ws-foreign-stable","session_id":"sess-1","message_id":"msg-native-rewind",` +
						`"idempotency_key":"idem-foreign","expected_epoch":3,` +
						`"expected_generation":6,"expected_max_sequence":26}`,
				),
			},
		)
		requireToolReason(t, err, toolspkg.ErrToolDenied, toolspkg.ReasonWorkspaceAccessDenied)
		if rewindSubmitCalls != 1 {
			t.Fatalf("RewindConversation calls = %d after denied workspace, want 1", rewindSubmitCalls)
		}

		clearInputsResult, err := registry.Call(t.Context(), toolspkg.Scope{Operator: true}, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDSessionInputsClear,
			Input:  json.RawMessage(`{"workspace":"ws-stable","session_id":"sess-1"}`),
		})
		if err != nil {
			t.Fatalf("Registry.Call(session_inputs_clear) = %v", err)
		}
		requireNativeStructuredContains(t, clearInputsResult, []byte(`"cleared_count":1`))
		_, err = registry.Call(t.Context(), toolspkg.Scope{Operator: true}, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDSessionInputsClear,
			Input:  json.RawMessage(`{"workspace":"ws-foreign-stable","session_id":"sess-1"}`),
		})
		requireToolReason(t, err, toolspkg.ErrToolDenied, toolspkg.ReasonWorkspaceAccessDenied)
		if clearInputCalls != 1 {
			t.Fatalf("clear dispatch count = %d, want one authorized mutation", clearInputCalls)
		}

		inputsResult, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSessionInputsList,
				Input:  json.RawMessage(`{"workspace":"ws-stable","session_id":"sess-1"}`),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(session_inputs_list) error = %v", err)
		}
		if listedInputSessionID != "sess-1" {
			t.Fatalf("ListPendingInputs session ID = %q, want sess-1", listedInputSessionID)
		}
		var inputsResponse contract.SessionInputListResponse
		if err := json.Unmarshal(inputsResult.Structured, &inputsResponse); err != nil {
			t.Fatalf("json.Unmarshal(session_inputs_list result) error = %v", err)
		}
		if len(inputsResponse.Inputs) != 1 || inputsResponse.Inputs[0].ID != "input-queued" ||
			inputsResponse.Inputs[0].Delivery != contract.PromptDeliveryAfterTurn ||
			inputsResponse.Inputs[0].QueueGeneration != 4 {
			t.Fatalf("session_inputs_list response = %#v, want durable queued input", inputsResponse)
		}

		updatedResult, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSessionInputReplace,
				Input: json.RawMessage(
					`{"workspace":"ws-stable","session_id":"sess-1","queue_entry_id":"input-queued","text":"revised review","message_id":"msg-revised","idempotency_key":"idem-revised"}`,
				),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(session_input_replace) error = %v", err)
		}
		if replacedInput.sessionID != "sess-1" || replacedInput.entryID != "input-queued" ||
			replacedInput.opts.Text != "revised review" || replacedInput.opts.MessageID != "msg-revised" ||
			replacedInput.opts.IdempotencyKey != "idem-revised" {
			t.Fatalf("ReplacePendingInput request = %#v, want durable replacement", replacedInput)
		}
		requireNativeStructuredContains(t, updatedResult, []byte(`"text":"revised review"`))

		canceledResult, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSessionInputCancel,
				Input: json.RawMessage(
					`{"workspace":"ws-stable","session_id":"sess-1","queue_entry_id":"input-queued"}`,
				),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(session_input_cancel) error = %v", err)
		}
		if canceledInput.sessionID != "sess-1" || canceledInput.entryID != "input-queued" {
			t.Fatalf("CancelQueuedPrompt request = %#v, want sess-1/input-queued", canceledInput)
		}
		requireNativeStructuredContains(t, canceledResult, []byte(`"delivery":"none"`))

		promotedResult, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSessionInputPromote,
				Input: json.RawMessage(
					`{"workspace":"ws-stable","session_id":"sess-1","queue_entry_id":"input-queued","text":"steer now","message_id":"msg-steer","idempotency_key":"idem-steer","expected_turn_id":"turn-active"}`,
				),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(session_input_promote) error = %v", err)
		}
		if promotedInput.sessionID != "sess-1" || promotedInput.entryID != "input-queued" ||
			promotedInput.opts.Text != "steer now" || promotedInput.opts.MessageID != "msg-steer" ||
			promotedInput.opts.IdempotencyKey != "idem-steer" || promotedInput.opts.ExpectedTurnID != "turn-active" {
			t.Fatalf("PromotePendingInputToSteer request = %#v, want queue-to-steer promotion", promotedInput)
		}
		requireNativeStructuredContains(t, promotedResult, []byte(`"delivery":"interrupt_then_prompt"`))
		_, err = registry.Call(t.Context(), toolspkg.Scope{Operator: true}, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDSessionInputPromote,
			Input: json.RawMessage(`{"workspace":"ws-stable","session_id":"sess-1",` +
				`"queue_entry_id":"input-queued","text":"steer now",` +
				`"message_id":"msg-auto","idempotency_key":"idem-auto"}`),
		})
		if err != nil || promotedInput.opts.ExpectedTurnID != "" || promotedInput.opts.MessageID != "msg-auto" {
			t.Fatalf("automatic promotion = %#v, error=%v", promotedInput, err)
		}

		listResult, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSessionList,
				Input: json.RawMessage(
					`{"workspace":"ws-stable","worktree":"wt-filtered","state":"active","type":"user","agent":"coder","q":"review",` +
						`"resumable":true,"archive":"only","include_health":true,"sort":"last_activity",` +
						`"cursor":"cursor-prev","limit":2,"board_column":["needs_you"],"children":"exclude"}`,
				),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(session_list page) error = %v; cause=%v", err, errors.Unwrap(err))
		}
		if seenListQuery.ReadScope.ProfileID != store.DefaultProfileID || seenListQuery.ReadScope.AllProfiles ||
			seenListQuery.WorkspaceID == "" || seenListQuery.WorktreeID != "wt-filtered" ||
			seenListQuery.State != "active" ||
			seenListQuery.SessionType != session.SessionTypeUser ||
			seenListQuery.AgentName != "coder" || seenListQuery.Search != "review" ||
			!seenListQuery.Resumable || seenListQuery.Archive != session.ArchiveOnly ||
			seenListQuery.Sort != "last_activity" ||
			seenListQuery.Cursor != "cursor-prev" || seenListQuery.Limit != 2 ||
			!seenListQuery.HideChildren || !slices.Equal(seenListQuery.Columns, []string{"needs_you"}) {
			t.Fatalf("session list query = %#v, want full paged filter parity", seenListQuery)
		}
		var listResponse contract.SessionCatalogResponse
		if err := json.Unmarshal(listResult.Structured, &listResponse); err != nil {
			t.Fatalf("json.Unmarshal(session_list result) error = %v", err)
		}
		if len(listResponse.Sessions) != 1 || listResponse.Page.NextCursor != "cursor-next" ||
			!listResponse.Page.HasMore || listResponse.Page.Total == nil || *listResponse.Page.Total != 3 || listResponse.Page.Limit != 2 {
			t.Fatalf("session_list response = %#v, want truthful page", listResponse)
		}
		if manager.healthCalls != 1 || len(manager.healthInfos) != 1 || manager.healthInfos[0] != info {
			t.Fatalf(
				"SessionHealthForPage() calls/infos = %d/%#v, want one returned-page batch",
				manager.healthCalls,
				manager.healthInfos,
			)
		}
		if health := listResponse.Sessions[0].Health; health == nil ||
			health.State != contract.SessionHealthStateIdle || health.Health != contract.SessionHealthHealthy {
			t.Fatalf("session_list health = %#v, want nested page health", health)
		}

		_, invalidColumnErr := registry.Call(t.Context(), toolspkg.Scope{Operator: true}, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDSessionList,
			Input:  json.RawMessage(`{"workspace":"ws-stable","board_column":["blocked"]}`),
		})
		if !errors.Is(invalidColumnErr, toolspkg.ErrToolInvalidInput) {
			t.Fatalf("invalid board column = %v", invalidColumnErr)
		}

		_, facetErr := registry.Call(t.Context(), toolspkg.Scope{Operator: true}, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDSessionList,
			Input: json.RawMessage(`{"workspace":"ws-stable","kind":["subagent","child"],"kind_match":"is_not",` +
				`"agents":["reviewer"],"agents_match":"is","model":["codex/*"],"model_match":"is_not",` +
				`"include_ancestors":true,"ancestor_scope":"thread"}`),
		})
		facets := seenListQuery.Facets
		if facetErr != nil || facets == nil || !slices.Equal(facets.Kinds, []string{"child", "subagent"}) ||
			!slices.Equal(facets.Agents, []string{"reviewer"}) || !slices.Equal(facets.Models, []string{"codex/*"}) ||
			facets.KindMatch != store.SessionFacetIsNot || facets.ModelMatch != store.SessionFacetIsNot ||
			!seenListQuery.IncludeAncestors || seenListQuery.AncestorScope != session.AncestorScopeThread {
			t.Fatalf("session_list facets = %#v query = %#v error = %v", facets, seenListQuery, facetErr)
		}
		_, conflictErr := registry.Call(t.Context(), toolspkg.Scope{Operator: true}, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDSessionList,
			Input:  json.RawMessage(`{"workspace":"ws-stable","agent":"coder","agents":["reviewer"]}`),
		})
		if !errors.Is(conflictErr, toolspkg.ErrToolInvalidInput) {
			t.Fatalf("conflicting agent selectors = %v", conflictErr)
		}

		t.Run("Should archive a session", func(t *testing.T) {
			result, callErr := registry.Call(
				t.Context(),
				toolspkg.Scope{Operator: true},
				toolspkg.CallRequest{
					ToolID: toolspkg.ToolIDSessionArchive,
					Input:  json.RawMessage(`{"workspace":"ws-stable","session_id":"sess-1"}`),
				},
			)
			if callErr != nil {
				t.Fatalf("Registry.Call(session_archive) error = %v", callErr)
			}
			requireNativeStructuredContains(t, result, []byte(`"archived_at":"`))
		})
		t.Run("Should stop and archive a live session when the input opts in", func(t *testing.T) {
			result, callErr := registry.Call(
				t.Context(),
				toolspkg.Scope{Operator: true},
				toolspkg.CallRequest{
					ToolID: toolspkg.ToolIDSessionArchive,
					Input:  json.RawMessage(`{"workspace":"ws-stable","session_id":"sess-1","stop":true}`),
				},
			)
			if callErr != nil {
				t.Fatalf("Registry.Call(session_archive stop) error = %v", callErr)
			}
			requireNativeStructuredContains(t, result, []byte(`"state":"stopped"`))
			if archiveWithStopTarget != "ws-1/sess-1" {
				t.Fatalf("archive-with-stop target = %q, want ws-1/sess-1", archiveWithStopTarget)
			}
		})
		t.Run("Should unarchive a session", func(t *testing.T) {
			result, callErr := registry.Call(
				t.Context(),
				toolspkg.Scope{Operator: true},
				toolspkg.CallRequest{
					ToolID: toolspkg.ToolIDSessionUnarchive,
					Input:  json.RawMessage(`{"workspace":"ws-stable","session_id":"sess-1"}`),
				},
			)
			if callErr != nil {
				t.Fatalf("Registry.Call(session_unarchive) error = %v", callErr)
			}
			requireNativeStructuredContains(t, result, []byte(`"archived_at":null`))
		})
		t.Run("Should rename a session", func(t *testing.T) {
			result, callErr := registry.Call(
				t.Context(),
				toolspkg.Scope{Operator: true},
				toolspkg.CallRequest{
					ToolID: toolspkg.ToolIDSessionRename,
					Input:  json.RawMessage(`{"workspace":"ws-stable","session_id":"sess-1","name":"Release review"}`),
				},
			)
			if callErr != nil {
				t.Fatalf("Registry.Call(session_rename) error = %v", callErr)
			}
			requireNativeStructuredContains(t, result, []byte(`"name":"Release review"`))

			callsBeforeDeniedRename := renameCalls
			_, callErr = registry.Call(
				t.Context(),
				toolspkg.Scope{Operator: true},
				toolspkg.CallRequest{
					ToolID: toolspkg.ToolIDSessionRename,
					Input: json.RawMessage(
						`{"workspace":"ws-foreign-stable","session_id":"sess-1","name":"Foreign rename"}`,
					),
				},
			)
			requireToolReason(
				t,
				callErr,
				toolspkg.ErrToolDenied,
				toolspkg.ReasonWorkspaceAccessDenied,
			)
			if renameCalls != callsBeforeDeniedRename {
				t.Fatalf(
					"Rename() calls after denied foreign workspace = %d, want %d",
					renameCalls,
					callsBeforeDeniedRename,
				)
			}
		})
		if archiveTarget != "ws-1/sess-1" || unarchiveTarget != "ws-1/sess-1" {
			t.Fatalf("archive targets = %q/%q, want ws-1/sess-1", archiveTarget, unarchiveTarget)
		}
		t.Run("Should make a session top-level and refuse ambiguous reparent input", func(t *testing.T) {
			result, callErr := registry.Call(
				t.Context(),
				toolspkg.Scope{Operator: true},
				toolspkg.CallRequest{
					ToolID: toolspkg.ToolIDSessionReparent,
					Input:  json.RawMessage(`{"workspace":"ws-stable","session_id":"sess-1","top_level":true}`),
				},
			)
			if callErr != nil {
				t.Fatalf("Registry.Call(session_reparent) error = %v", callErr)
			}
			requireNativeStructuredContains(t, result, []byte(`"root_session_id":"sess-1"`))
			if detachedTarget != "ws-1/sess-1" {
				t.Fatalf("detach target = %q, want ws-1/sess-1", detachedTarget)
			}
			for _, input := range []string{
				`{"workspace":"ws-stable","session_id":"sess-1"}`,
				`{"workspace":"ws-stable","session_id":"sess-1","parent_session_id":"sess-2","top_level":true}`,
			} {
				_, callErr = registry.Call(
					t.Context(),
					toolspkg.Scope{Operator: true},
					toolspkg.CallRequest{ToolID: toolspkg.ToolIDSessionReparent, Input: json.RawMessage(input)},
				)
				if !errors.Is(callErr, toolspkg.ErrToolInvalidInput) {
					t.Fatalf("Registry.Call(session_reparent %s) error = %v, want invalid input", input, callErr)
				}
			}
		})

		t.Run("Should preserve reparent refusal codes through the registry", func(t *testing.T) {
			original := manager.DetachSessionFn
			t.Cleanup(func() { manager.DetachSessionFn = original })
			for _, reason := range []session.ReparentRefusal{
				session.ReparentRefusalNotDetachable, session.ReparentRefusalCrossWorkspace,
			} {
				manager.DetachSessionFn = func(context.Context, string, string) (*session.Info, error) {
					return nil, &session.ReparentError{Reason: reason, SessionID: "sess-1", Detail: "refused"}
				}
				_, err := registry.Call(t.Context(), toolspkg.Scope{Operator: true}, toolspkg.CallRequest{
					ToolID: toolspkg.ToolIDSessionReparent,
					Input:  json.RawMessage(`{"workspace":"ws-stable","session_id":"sess-1","top_level":true}`),
				})
				got, ok := errors.AsType[*toolspkg.ToolError](err)
				if !ok || string(got.Code) != "session_reparent_"+string(reason) {
					t.Fatalf("Registry.Call() error = %v, want refusal %s", err, reason)
				}
			}
		})
		t.Run("Should keep taking over a spawned session an operator act", func(t *testing.T) {
			originalStatus, originalDetach := manager.StatusFn, manager.DetachSessionFn
			t.Cleanup(func() { manager.StatusFn, manager.DetachSessionFn = originalStatus, originalDetach })
			manager.StatusFn = func(_ context.Context, id string) (*session.Info, error) {
				target := *info
				target.ID = id
				target.Type = session.SessionTypeSpawned
				return &target, nil
			}
			detached := 0
			manager.DetachSessionFn = func(_ context.Context, _ string, id string) (*session.Info, error) {
				detached++
				target := *info
				target.ID = id
				return &target, nil
			}
			request := toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSessionReparent,
				Input:  json.RawMessage(`{"session_id":"sess-1","top_level":true}`),
			}
			_, err := registry.Call(t.Context(), toolspkg.Scope{SessionID: "sess-agent", WorkspaceID: "ws-1"}, request)
			got, ok := errors.AsType[*toolspkg.ToolError](err)
			if !ok || string(got.Code) != "session_reparent_"+string(session.ReparentRefusalOperatorRequired) ||
				detached != 0 {
				t.Fatalf("agent take-over error = %v detach calls = %d, want operator_required refusal", err, detached)
			}
			if _, err := registry.Call(t.Context(), toolspkg.Scope{Operator: true}, toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSessionReparent,
				Input:  json.RawMessage(`{"workspace":"ws-stable","session_id":"sess-1","top_level":true}`),
			}); err != nil || detached != 1 {
				t.Fatalf("operator take-over error = %v detach calls = %d, want one take-over", err, detached)
			}
		})
		t.Run("Should fence both reparent targets to the effective profile", func(t *testing.T) {
			original := manager.StatusFn
			t.Cleanup(func() { manager.StatusFn = original })
			for _, foreignID := range []string{"sess-1", "sess-parent"} {
				manager.StatusFn = func(_ context.Context, id string) (*session.Info, error) {
					target := *info
					target.ID = id
					if id == foreignID {
						target.ProfileID = "profile-foreign"
					}
					return &target, nil
				}
				_, err := registry.Call(t.Context(), toolspkg.Scope{Operator: true}, toolspkg.CallRequest{
					ToolID: toolspkg.ToolIDSessionReparent,
					Input: json.RawMessage(
						`{"workspace":"ws-stable","session_id":"sess-1","parent_session_id":"sess-parent"}`,
					),
				})
				requireToolReason(t, err, toolspkg.ErrToolDenied, toolspkg.ReasonWorkspaceAccessDenied)
			}
		})
		if renamedTarget != "ws-1/sess-1" || renamedName != "Release review" {
			t.Fatalf("rename request = %q/%q, want ws-1/sess-1 and Release review", renamedTarget, renamedName)
		}

		registryWithoutHealth := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Workspaces: workspaces,
			Sessions:   new(manager.StubSessionManager),
		}, nativeApproveAllPolicyInputs())
		if _, defaultErr := registryWithoutHealth.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{ToolID: toolspkg.ToolIDSessionList},
		); defaultErr != nil {
			t.Fatalf("Registry.Call(session_list without page health) error = %v", defaultErr)
		}
		_, missingHealthErr := registryWithoutHealth.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSessionList,
				Input:  json.RawMessage(`{"include_health":true}`),
			},
		)
		if !errors.Is(missingHealthErr, toolspkg.ErrToolUnavailable) {
			t.Fatalf(
				"Registry.Call(session_list include_health without capability) error = %v, want unavailable",
				missingHealthErr,
			)
		}

		_, err = registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSessionStatus,
				Input:  json.RawMessage(`{"workspace":"ws-foreign-stable","session_id":"sess-1"}`),
			},
		)
		if err == nil {
			t.Fatal("Registry.Call(session_status foreign workspace) error = nil, want ownership rejection")
		}

		_, err = registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSessionInputReplace,
				Input: json.RawMessage(
					`{"workspace":"ws-foreign-stable","session_id":"sess-1","queue_entry_id":"must-not-replace","text":"foreign","message_id":"msg-foreign","idempotency_key":"idem-foreign"}`,
				),
			},
		)
		if err == nil {
			t.Fatal("Registry.Call(session_input_replace foreign workspace) error = nil, want ownership rejection")
		}
		if replacedInput.entryID != "input-queued" {
			t.Fatalf("ReplacePendingInput entry ID = %q after foreign call, want input-queued", replacedInput.entryID)
		}
	})

	t.Run("Should expose authored context tools only through managed services", func(t *testing.T) {
		t.Parallel()

		now := time.Date(2026, 4, 29, 14, 30, 0, 0, time.UTC)
		health := heartbeat.SessionHealth{
			SessionID:           "sess-heartbeat",
			WorkspaceID:         "ws-1",
			AgentName:           "coder",
			State:               heartbeat.SessionHealthStateIdle,
			Health:              heartbeat.SessionHealthHealthy,
			Attachable:          true,
			EligibleForWake:     true,
			IneligibilityReason: "",
			UpdatedAt:           now,
		}
		workspace := apitest.StubWorkspaceService{
			ResolveFn: func(_ context.Context, ref string) (workspacepkg.ResolvedWorkspace, error) {
				if ref != "ws-1" {
					return workspacepkg.ResolvedWorkspace{}, workspacepkg.ErrWorkspaceNotFound
				}
				return workspacepkg.ResolvedWorkspace{
					ID:          "ws-1",
					RootDir:     "/workspace/compozy",
					Name:        "compozy",
					WorkspaceID: "ws-1",
					Config: compozyconfig.Config{
						Agents: compozyconfig.AgentsConfig{Heartbeat: compozyconfig.DefaultHeartbeatConfig()},
					},
					Agents: []compozyconfig.AgentDef{{
						Name:       "coder",
						SourcePath: "/workspace/compozy/.compozy/agents/coder/AGENT.md",
					}},
				}, nil
			},
		}
		status := &nativeHeartbeatStatusStub{
			result: heartbeat.StatusResult{
				AgentName:    "coder",
				Enabled:      true,
				Present:      true,
				Active:       true,
				Valid:        true,
				Digest:       "hb-digest",
				ConfigDigest: "cfg-digest",
				SnapshotID:   "hbs-1",
				Summary:      "check in",
				WakeState: &heartbeat.WakeState{
					WorkspaceID:      "ws-1",
					AgentName:        "coder",
					SessionID:        "sess-heartbeat",
					PolicySnapshotID: "hbs-1",
					LastResult:       heartbeat.WakeResultSkipped,
					LastReason:       heartbeat.WakeReasonQuietWindow,
					UpdatedAt:        now,
				},
				SessionHealth: &health,
			},
		}
		wake := &nativeHeartbeatWakeStub{
			result: heartbeat.WakeDecision{
				WakeEventID:      "hwe-tool",
				Result:           heartbeat.WakeResultSkipped,
				Reason:           heartbeat.WakeReasonSessionUnhealthy,
				PolicySnapshotID: "hbs-1",
				PolicyDigest:     "hb-digest",
				ConfigDigest:     "cfg-digest",
			},
		}
		wakeEvents := nativeHeartbeatWakeEventStub{events: []heartbeat.WakeEvent{{
			ID:               "hwe-history",
			WorkspaceID:      "ws-1",
			AgentName:        "coder",
			SessionID:        "sess-heartbeat",
			PolicySnapshotID: "hbs-1",
			Source:           heartbeat.WakeSourceManual,
			Result:           heartbeat.WakeResultSkipped,
			Reason:           heartbeat.WakeReasonQuietWindow,
			CreatedAt:        now,
			ExpiresAt:        now.Add(time.Hour),
		}}}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Workspaces:        nativeTestWorkspaceService(t),
			WorkspaceResolver: workspace,
			Sessions:          nativeTestSessionManager("ws-1"),
			SessionHealth:     nativeSessionHealthStub{health: health},
			HeartbeatStatus:   status,
			HeartbeatWake:     wake,
			WakeEvents:        wakeEvents,
		}, nativeApproveAllPolicyInputs())

		healthResult, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSessionHealth,
				Input:  json.RawMessage(`{"workspace":"ws-1","session_id":"sess-heartbeat"}`),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(session_health) error = %v", err)
		}
		requireNativeStructuredContains(t, healthResult, []byte(`"eligible_for_wake":true`))

		statusResult, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDAgentHeartbeatStatus,
				Input: json.RawMessage(
					`{"workspace":"ws-1","agent_name":"coder","session_id":"sess-heartbeat","include_session_health":true,"include_recent_wake_events":true}`,
				),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(agent_heartbeat_status) error = %v", err)
		}
		requireNativeStructuredContains(t, statusResult, []byte(`"snapshot_id":"hbs-1"`))
		requireNativeStructuredContains(t, statusResult, []byte(`"wake_events"`))

		for _, test := range []struct{ name, input string }{
			{"Should reject missing health session",
				`{"workspace":"ws-1","agent_name":"coder","include_session_health":true}`},
			{"Should reject blank health session",
				`{"workspace":"ws-1","agent_name":"coder","session_id":"  ","include_session_health":true}`},
		} {
			t.Run(test.name, func(t *testing.T) {
				_, err := registry.Call(t.Context(), toolspkg.Scope{Operator: true}, toolspkg.CallRequest{
					ToolID: toolspkg.ToolIDAgentHeartbeatStatus, Input: json.RawMessage(test.input),
				})
				requireToolCode(t, err, toolspkg.ErrorCodeInvalidInput)
				if !strings.Contains(err.Error(), "session_id") || status.calls != 1 {
					t.Fatalf("missing session reached backend: error=%v calls=%d", err, status.calls)
				}
			})
		}

		wakeResult, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDAgentHeartbeatWake,
				Input: json.RawMessage(
					`{"workspace":"ws-1","agent_name":"coder","session_id":"sess-heartbeat","dry_run":true}`,
				),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(agent_heartbeat_wake) error = %v", err)
		}
		requireNativeStructuredContains(t, wakeResult, []byte(`"wake_event_id":"hwe-tool"`))
		if status.last.Target.AgentPath != "/workspace/compozy/.compozy/agents/coder/AGENT.md" {
			t.Fatalf("heartbeat status target path = %q, want managed agent path", status.last.Target.AgentPath)
		}
		if wake.last.PolicyTarget == nil || wake.last.PolicyTarget.AgentPath != status.last.Target.AgentPath {
			t.Fatalf("wake policy target = %+v, want status target", wake.last.PolicyTarget)
		}
		if wake.last.SessionID != "sess-heartbeat" ||
			wake.last.WorkspaceID != "ws-1" ||
			wake.last.AgentName != "coder" ||
			wake.last.Source != heartbeat.WakeSourceManual {
			t.Fatalf("heartbeat wake request = %#v, want managed manual wake target", wake.last)
		}
		if status.calls != 1 {
			t.Fatalf("heartbeat status calls = %d, want 1 after owned session status", status.calls)
		}
		if wake.calls != 1 {
			t.Fatalf("heartbeat wake calls = %d, want 1 after owned session wake", wake.calls)
		}
		_, err = registry.Call(t.Context(), toolspkg.Scope{Operator: true}, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDAgentHeartbeatWake,
			Input: json.RawMessage(
				`{"workspace":"ws-1","agent_name":"coder","session_id":"sess-heartbeat","source":"unknown"}`,
			),
		})
		if !errors.Is(err, toolspkg.ErrToolInvalidInput) {
			t.Fatalf("invalid source = %v, want input validation error", err)
		}
		sourceErr, ok := errors.AsType[*toolspkg.ToolError](err)
		if !ok || sourceErr.Operator == nil {
			t.Fatalf("invalid source = %v, want structured operator cause", err)
		}
		for _, source := range []string{"timer", "instance_check", "scheduler", "manual", "harness_reentry"} {
			if !strings.Contains(sourceErr.Operator.Cause, source) {
				t.Fatalf("invalid source = %v, missing %s", err, source)
			}
		}
		if wake.calls != 1 {
			t.Fatal("invalid source reached wake backend")
		}

		// The native JSON schema intentionally accepts canonical enum values only.
		for _, source := range []string{"", " manual "} {
			_, err := registry.Call(t.Context(), toolspkg.Scope{Operator: true}, toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDAgentHeartbeatWake,
				Input: json.RawMessage(fmt.Sprintf(
					`{"workspace":"ws-1","agent_name":"coder","session_id":"sess-heartbeat","source":%q}`, source,
				)),
			})
			requireToolCode(t, err, toolspkg.ErrorCodeInvalidInput)
			if wake.calls != 1 {
				t.Fatal("noncanonical source reached wake backend")
			}
		}

		_, err = registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDAgentHeartbeatStatus,
				Input: json.RawMessage(
					[]byte(
						"{\"workspace\":\"ws-foreign\",\"agent_name\":\"coder\",\"session_id\":\"sess-heartbeat\",\"include_session_health\":true}",
					),
				),
			},
		)
		requireToolCode(t, err, toolspkg.ErrorCodeBackendFailed)
		if status.calls != 1 {
			t.Fatalf("heartbeat status calls = %d, want unchanged after foreign workspace rejection", status.calls)
		}

		_, err = registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDAgentHeartbeatWake,
				Input: json.RawMessage(
					[]byte(
						"{\"workspace\":\"ws-foreign\",\"agent_name\":\"coder\",\"session_id\":\"sess-heartbeat\",\"dry_run\":true}",
					),
				),
			},
		)
		requireToolCode(t, err, toolspkg.ErrorCodeBackendFailed)
		if wake.calls != 1 {
			t.Fatalf("heartbeat wake calls = %d, want unchanged after foreign workspace rejection", wake.calls)
		}
	})

	t.Run("Should read workspace tools through the existing workspace service boundary", func(t *testing.T) {
		t.Parallel()

		now := time.Date(2026, 4, 29, 12, 0, 0, 0, time.UTC)
		workspace := workspacepkg.Workspace{
			ID:           "ws-1",
			RootDir:      "/workspace/compozy",
			Name:         "compozy",
			DefaultAgent: "coder",
			CreatedAt:    now,
			UpdatedAt:    now,
		}
		manager := &apitest.StubSessionManager{
			ListAllFn: func(context.Context) ([]*session.Info, error) {
				return []*session.Info{{ID: "sess-1", AgentName: "coder", WorkspaceID: "ws-1"}}, nil
			},
		}
		workspaces := apitest.StubWorkspaceService{
			ListFn: func(context.Context) ([]workspacepkg.Workspace, error) {
				return []workspacepkg.Workspace{workspace}, nil
			},
			GetFn: func(_ context.Context, ref string) (workspacepkg.Workspace, error) {
				if ref != "ws-1" {
					return workspacepkg.Workspace{}, workspacepkg.ErrWorkspaceNotFound
				}
				return workspace, nil
			},
			ResolveFn: func(_ context.Context, ref string) (workspacepkg.ResolvedWorkspace, error) {
				if ref != "ws-1" {
					return workspacepkg.ResolvedWorkspace{}, workspacepkg.ErrWorkspaceNotFound
				}
				return workspacepkg.ResolvedWorkspace{
					Workspace:   workspace,
					WorkspaceID: "ws-1",
					Agents:      []compozyconfig.AgentDef{{Name: "coder", Provider: "codex"}},
					Skills: []workspacepkg.SkillPath{
						{
							Name:   "campaign-brief",
							Dir:    "/workspace/compozy/skills/marketing/brief",
							Source: "workspace",
						},
					},
				}, nil
			},
		}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Sessions:   manager,
			Workspaces: workspaces,
		}, nativeApproveAllPolicyInputs())

		for _, tc := range []struct {
			id    toolspkg.ToolID
			input json.RawMessage
			want  []byte
		}{
			{toolspkg.ToolIDWorkspaceList, nil, []byte(`"workspaces"`)},
			{toolspkg.ToolIDWorkspaceInfo, json.RawMessage(`{"workspace":"ws-1"}`), []byte(`"workspace"`)},
			{
				toolspkg.ToolIDWorkspaceDescribe,
				json.RawMessage(`{"workspace":"ws-1"}`),
				[]byte(`"name":"campaign-brief"`),
			},
		} {
			t.Run(tc.id.String(), func(t *testing.T) {
				result, err := registry.Call(
					t.Context(),
					toolspkg.Scope{Operator: true},
					toolspkg.CallRequest{ToolID: tc.id, Input: tc.input},
				)
				if err != nil {
					t.Fatalf("Registry.Call(%s) error = %v", tc.id, err)
				}
				requireNativeStructuredContains(t, result, tc.want)
			})
		}
	})

	t.Run("Should list the other workspaces a bound session may address", func(t *testing.T) {
		t.Parallel()

		workspaces := apitest.StubWorkspaceService{
			ListFn: func(context.Context) ([]workspacepkg.Workspace, error) {
				return []workspacepkg.Workspace{
					{ID: "ws-a", RootDir: "/workspace/a", Name: "a"},
					{ID: "ws-b", RootDir: "/workspace/b", Name: "b"},
				}, nil
			},
			ResolveFn: func(_ context.Context, ref string) (workspacepkg.ResolvedWorkspace, error) {
				if ref != "stable-a" && ref != "ws-a" {
					return workspacepkg.ResolvedWorkspace{}, workspacepkg.ErrWorkspaceNotFound
				}
				return workspacepkg.ResolvedWorkspace{
					ID: "ws-a", RootDir: "/workspace/a", Name: "a", WorkspaceID: "stable-a",
				}, nil
			},
		}
		for _, tt := range []struct {
			name    string
			allowed bool
		}{
			{name: "approve-all", allowed: true},
			{name: "deny-all", allowed: false},
		} {
			policy := &recordingNativeWorkspaceAccessPolicy{decision: workspaceaccess.Decision{Allowed: tt.allowed}}
			registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
				Sessions: &apitest.StubSessionManager{
					StatusFn: func(_ context.Context, id string) (*session.Info, error) {
						return &session.Info{
							ID: id, ProfileID: store.DefaultProfileID, AgentName: "coder",
							WorkspaceID: "stable-a", State: session.StateActive,
						}, nil
					},
				},
				Workspaces:      workspaces,
				WorkspaceAccess: policy,
			}, nativeApproveAllPolicyInputs())
			result, err := registry.Call(
				t.Context(),
				toolspkg.Scope{SessionID: "sess-a", WorkspaceID: "stable-a", AgentName: "coder"},
				toolspkg.CallRequest{ToolID: toolspkg.ToolIDWorkspaceList, Input: json.RawMessage(`{}`)},
			)
			if err != nil {
				t.Fatalf("%s: Registry.Call(workspace_list) error = %v", tt.name, err)
			}
			requireNativeStructuredContains(t, result, []byte(`"id":"ws-a"`))
			if got := bytes.Contains(result.Structured, []byte(`"id":"ws-b"`)); got != tt.allowed {
				t.Fatalf("%s: workspace_list = %s, want ws-b listed = %t", tt.name, result.Structured, tt.allowed)
			}
			if policy.last.Seam != workspaceaccess.SeamCatalog || policy.last.Target.WorkspaceID != "ws-b" ||
				policy.last.Actor.SessionID != "sess-a" {
				t.Fatalf("%s: access request = %#v, want catalog seam for ws-b", tt.name, policy.last)
			}
		}
	})

	t.Run("Should enforce caller workspace for native workspace projections", func(t *testing.T) {
		t.Parallel()

		var resolveErr error
		workspaces := apitest.StubWorkspaceService{
			ListFn: func(context.Context) ([]workspacepkg.Workspace, error) {
				return []workspacepkg.Workspace{
					{ID: "ws-a", RootDir: "/workspace/a", Name: "a"},
					{ID: "ws-b", RootDir: "/workspace/b", Name: "b"},
				}, nil
			},
			GetFn: func(_ context.Context, ref string) (workspacepkg.Workspace, error) {
				switch ref {
				case "ws-a", "stable-a":
					return workspacepkg.Workspace{ID: "ws-a", RootDir: "/workspace/a", Name: "a"}, nil
				case "ws-b", "stable-b":
					return workspacepkg.Workspace{ID: "ws-b", RootDir: "/workspace/b", Name: "b"}, nil
				default:
					return workspacepkg.Workspace{}, workspacepkg.ErrWorkspaceNotFound
				}
			},
			ResolveFn: func(_ context.Context, ref string) (workspacepkg.ResolvedWorkspace, error) {
				if resolveErr != nil {
					return workspacepkg.ResolvedWorkspace{}, resolveErr
				}
				switch ref {
				case "ws-a", "stable-a":
					return workspacepkg.ResolvedWorkspace{
						ID: "ws-a", RootDir: "/workspace/a", Name: "a",
						WorkspaceID: "stable-a",
					}, nil
				case "ws-b", "stable-b":
					return workspacepkg.ResolvedWorkspace{
						ID: "ws-b", RootDir: "/workspace/b", Name: "b",
						WorkspaceID: "stable-b",
					}, nil
				default:
					return workspacepkg.ResolvedWorkspace{}, workspacepkg.ErrWorkspaceNotFound
				}
			},
		}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Sessions: &apitest.StubSessionManager{
				ListAllFn: func(context.Context) ([]*session.Info, error) { return nil, nil },
				StatusFn: func(_ context.Context, id string) (*session.Info, error) {
					return &session.Info{
						ID:          id,
						ProfileID:   store.DefaultProfileID,
						AgentName:   "coder",
						WorkspaceID: "stable-a",
						State:       session.StateActive,
					}, nil
				},
			},
			Workspaces: workspaces,
		}, nativeApproveAllPolicyInputs())
		scope := toolspkg.Scope{SessionID: "sess-a", WorkspaceID: "stable-a", AgentName: "coder"}

		listResult, err := registry.Call(
			t.Context(),
			scope,
			toolspkg.CallRequest{ToolID: toolspkg.ToolIDWorkspaceList, Input: json.RawMessage(`{}`)},
		)
		if err != nil {
			t.Fatalf("Registry.Call(workspace_list bound) error = %v", err)
		}
		requireNativeStructuredContains(t, listResult, []byte(`"id":"ws-a"`))
		if bytes.Contains(listResult.Structured, []byte(`"id":"ws-b"`)) {
			t.Fatalf(
				"Registry.Call(workspace_list bound) result = %s, want caller workspace only",
				listResult.Structured,
			)
		}

		workspaceResolveErr := errors.New("workspace resolver failed")
		resolveErr = workspaceResolveErr
		_, err = registry.Call(
			t.Context(),
			scope,
			toolspkg.CallRequest{ToolID: toolspkg.ToolIDWorkspaceList, Input: json.RawMessage(`{}`)},
		)
		requireToolReason(t, err, toolspkg.ErrToolInvalidInput, toolspkg.ReasonSchemaInvalid)
		if !errors.Is(err, workspaceResolveErr) {
			t.Fatalf("Registry.Call(workspace_list resolver failure) error = %v, want wrapped resolver error", err)
		}
		resolveErr = nil

		_, err = registry.Call(
			t.Context(),
			scope,
			toolspkg.CallRequest{ToolID: toolspkg.ToolIDWorkspaceInfo, Input: json.RawMessage(`null`)},
		)
		requireToolReason(t, err, toolspkg.ErrToolInvalidInput, toolspkg.ReasonSchemaInvalid)

		result, err := registry.Call(
			t.Context(),
			scope,
			toolspkg.CallRequest{ToolID: toolspkg.ToolIDWorkspaceInfo, Input: json.RawMessage(`{}`)},
		)
		if err != nil {
			t.Fatalf("Registry.Call(workspace_info inferred) error = %v", err)
		}
		requireNativeStructuredContains(t, result, []byte(`"id":"ws-a"`))

		for _, toolID := range []toolspkg.ToolID{
			toolspkg.ToolIDWorkspaceInfo,
			toolspkg.ToolIDWorkspaceDescribe,
		} {
			_, err := registry.Call(
				t.Context(),
				scope,
				toolspkg.CallRequest{
					ToolID: toolID,
					Input:  json.RawMessage(`{"workspace":"ws-b"}`),
				},
			)
			requireToolReason(t, err, toolspkg.ErrToolDenied, toolspkg.ReasonWorkspaceAccessDenied)
		}

		operatorResult, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true, WorkspaceID: "stable-a"},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDWorkspaceInfo,
				Input:  json.RawMessage(`{"workspace":"ws-b"}`),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(workspace_info operator override) error = %v", err)
		}
		requireNativeStructuredContains(t, operatorResult, []byte(`"id":"ws-b"`))
	})

	t.Run("Should read observe tools through the observer without leaking event secrets", func(t *testing.T) {
		t.Parallel()

		rawClaim := "compozy_claim_observe123"
		now := time.Date(2026, 4, 29, 15, 0, 0, 0, time.UTC)
		observer := &nativeObserverStub{
			eventSummaries: []store.EventSummary{
				{
					ID:          "evt-1",
					WorkspaceID: "ws-native",
					SessionID:   "sess-1",
					Type:        "agent_message",
					AgentName:   "coder",
					Summary:     "deploy completed " + rawClaim,
					Timestamp:   now,
				},
				{
					ID:          "evt-2",
					WorkspaceID: "ws-native",
					SessionID:   "sess-2",
					Type:        "agent_message",
					AgentName:   "reviewer",
					Summary:     "review completed",
					Timestamp:   now.Add(time.Second),
				},
			},
			health: observe.Health{
				Status:         "ok",
				ActiveSessions: 1,
				ActiveAgents:   1,
				Retention: observe.RetentionHealth{
					LastSweepError: "sweep failed " + rawClaim,
				},
				Version: "test",
			},
		}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Observer:   observer,
			Sessions:   nativeTestSessionManager("ws-1"),
			Workspaces: nativeTestWorkspaceService(t),
		}, nativeApproveAllPolicyInputs())

		eventsResult, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDListLogs,
				Input:  json.RawMessage(`{"workspace":"ws-native","limit":2}`),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(logs) error = %v", err)
		}
		requireNativeStructuredContains(t, eventsResult, []byte(`"evt-1"`))
		requireNativeStructuredExcludes(t, eventsResult, []byte(rawClaim))

		filteredEventsResult, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDListLogs,
				Input: json.RawMessage(
					`{"workspace":"ws-native","session_id":"sess-2","since":"2026-04-29T15:00:00Z"}`,
				),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(logs filtered) error = %v", err)
		}
		requireNativeStructuredContains(t, filteredEventsResult, []byte(`"evt-2"`))
		requireNativeStructuredExcludes(t, filteredEventsResult, []byte(`"evt-1"`))

		searchResult, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDObserveSearch,
				Input:  json.RawMessage(`{"workspace":"ws-native","query":"deploy","limit":10}`),
			},
		)
		if err != nil {
			t.Fatalf("Registry.Call(observe_search) error = %v", err)
		}
		requireNativeStructuredContains(t, searchResult, []byte(`"evt-1"`))
		requireNativeStructuredExcludes(t, searchResult, []byte(`"evt-2"`))
		requireNativeStructuredExcludes(t, searchResult, []byte(rawClaim))

		metricsResult, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{ToolID: toolspkg.ToolIDObserveMetrics},
		)
		if err != nil {
			t.Fatalf("Registry.Call(observe_metrics) error = %v", err)
		}
		requireNativeStructuredContains(t, metricsResult, []byte(`"active_sessions":1`))
		requireNativeStructuredContains(t, metricsResult, []byte(`compozy_claim_[REDACTED]`))
		requireNativeStructuredExcludes(t, metricsResult, []byte(rawClaim))

		_, err = registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDListLogs,
				Input:  json.RawMessage(`{"since":"not-a-date"}`),
			},
		)
		if !errors.Is(err, toolspkg.ErrToolInvalidInput) {
			t.Fatalf("Registry.Call(logs invalid since) error = %v, want ErrToolInvalidInput", err)
		}
		_, err = registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDObserveSearch,
				Input:  json.RawMessage(`{"workspace":"ws-native","query":""}`),
			},
		)
		if !errors.Is(err, toolspkg.ErrToolInvalidInput) {
			t.Fatalf("Registry.Call(observe_search empty query) error = %v, want ErrToolInvalidInput", err)
		}

		_, err = registry.Call(
			t.Context(),
			toolspkg.Scope{SessionID: "sess-1", WorkspaceID: "ws-native", AgentName: "coder"},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDListLogs,
				Input:  json.RawMessage(`{"workspace":"ws-other"}`),
			},
		)
		requireToolReason(t, err, toolspkg.ErrToolDenied, toolspkg.ReasonWorkspaceAccessDenied)

		_, err = registry.Call(
			t.Context(),
			toolspkg.Scope{SessionID: "sess-1", WorkspaceID: "ws-native", AgentName: "coder"},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDObserveSearch,
				Input:  json.RawMessage(`{"workspace":"ws-other","query":"deploy"}`),
			},
		)
		requireToolReason(t, err, toolspkg.ErrToolDenied, toolspkg.ReasonWorkspaceAccessDenied)
	})
}

type recordingNativeWorkspaceAccessPolicy struct {
	decision workspaceaccess.Decision
	err      error
	calls    int
	last     workspaceaccess.Request
}

func TestNativeComputerForwardingContainment(t *testing.T) {
	t.Parallel()
	t.Run("Should reject an oversized remote tool response", func(t *testing.T) {
		t.Parallel()
		// RC-09. The native forwarding decoder enforces its limit on the entire result envelope.
		id := toolspkg.ToolIDSessionList
		body, err := json.Marshal(contract.ToolInvokeResponse{ToolID: id})
		if err != nil {
			t.Fatal(err)
		}
		remote := computerResultFixture{body: io.MultiReader(bytes.NewReader(body),
			strings.NewReader(strings.Repeat(" ", int(2*compozyconfig.MaxToolsMaxResultBytes))))}
		forwarder := nativeComputerCall{link: remote}
		_, err = forwarder.Send(
			t.Context(),
			toolspkg.CallRequest{ToolID: id, Input: json.RawMessage("{}")},
		)
		if _, tooLarge := errors.AsType[*http.MaxBytesError](err); !tooLarge {
			t.Fatalf("remote tool response error = %v, want a body limit error", err)
		}
	})
	// UT-107. Safety Invariant 11 and Tool forwarding rule 3. A child with a
	// recorded workspace path ceiling cannot use the device's wider authority.
	t.Run("Should deny forwarding outside the source session's workspace paths", func(t *testing.T) {
		t.Parallel()
		info := &session.Info{
			ID: "caller", State: session.StateActive, Lineage: &store.SessionLineage{
				PermissionPolicy: store.FreezePermissionPolicy(store.SessionPermissionPolicy{
					WorkspacePathsMode: store.PermissionInherit, WorkspacePaths: []string{t.TempDir()},
				}),
			},
		}
		info.ProfileID, info.EffectivePermissions = "profile", "approve-all"
		policy := &recordingNativeWorkspaceAccessPolicy{decision: workspaceaccess.Decision{Allowed: true}}
		call := newComputerCallFixture(info, &agentLinkFixture{current: true})
		call.source.binder.workspaceAccess = policy
		req := toolspkg.CallRequest{
			ToolID:          call.descriptor.ID,
			ForwardComputer: "cmp_fixture",
			Input:           json.RawMessage("{}"),
		}
		check := func() error {
			caller, _, err := call.identity(t.Context())
			if err != nil {
				return err
			}
			call.caller = caller
			return call.Authorize(t.Context(), req)
		}
		if err := check(); err != nil {
			t.Fatal(err)
		}
		info.Lineage.ParentSessionID = "parent"
		info.InstanceID = "instance"
		if err := check(); err != nil {
			t.Fatal(err)
		}
		confined := info.Lineage.PermissionPolicy.Thaw()
		confined.WorkspacePathsMode = store.PermissionList
		info.Lineage.PermissionPolicy = store.FreezePermissionPolicy(confined)
		err := check()
		failure, ok := errors.AsType[*toolspkg.ToolError](err)
		if !ok || failure.HTTPStatus != http.StatusForbidden || failure.Code != "tool_forward_denied" ||
			policy.calls != 2 ||
			policy.last.Target.Kind != workspaceaccess.TargetComputer ||
			policy.last.Target.ComputerID != "cmp_fixture" {
			t.Fatalf("confined call=%v policy=%+v", err, policy)
		}
	})
}

type computerResultFixture struct {
	computers.Link
	body io.Reader
}

func (f computerResultFixture) RoundTrip(*http.Request, computers.WaitClass) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(f.body)}, nil
}

type agentLinkFixture struct {
	current  bool
	requests []remotehost.CallerRequest
	waits    []computers.WaitClass
}

func (f *agentLinkFixture) ID() remoteproto.ComputerID   { return "cmp_fixture" }
func (f *agentLinkFixture) Current(context.Context) bool { return f.current }
func (f *agentLinkFixture) Reach(context.Context) (remoteproto.AgentReach, error) {
	return remoteproto.AgentReach{Nonce: "first", Protocol: remoteproto.AgentReachProtocol}, nil
}
func (f *agentLinkFixture) RefreshReach(context.Context) (remoteproto.AgentReach, error) {
	return remoteproto.AgentReach{Nonce: "second", Protocol: remoteproto.AgentReachProtocol}, nil
}

func (f *agentLinkFixture) AgentCallKind(context.Context) (remotehost.CallerKind, error) {
	return remotehost.CallerComputer, nil
}

func (f *agentLinkFixture) SignAgentCall(
	_ context.Context,
	_ remoteproto.ComputerID,
	req remotehost.CallerRequest,
) (string, error) {
	f.requests = append(f.requests, req)
	return "signed", nil
}
func (f *agentLinkFixture) RoundTrip(r *http.Request, wait computers.WaitClass) (*http.Response, error) {
	f.waits = append(f.waits, wait)
	var body map[string]json.RawMessage
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		return nil, err
	}
	signed := f.requests[len(f.requests)-1]
	if !bytes.Equal(body["remote_caller"], signed.RemoteCaller) || !bytes.Equal(body["input"], signed.Input) ||
		string(body["computer_proof"]) != `"signed"` {
		return nil, errors.New("request differs from the signed bytes")
	}
	return &http.Response{
		StatusCode: http.StatusConflict,
		Body:       io.NopCloser(strings.NewReader(`{"code":"remote_caller_stale","error":"stale"}`)),
	}, nil
}

func newComputerCallFixture(info *session.Info, link *agentLinkFixture) *nativeComputerCall {
	sessions := &apitest.StubSessionManager{
		StatusFn: func(context.Context, string) (*session.Info, error) { return info, nil },
		ActivePromptRunFn: func(context.Context, string) (session.PromptRunIdentity, error) {
			return session.PromptRunIdentity{
				SessionID:   info.ID,
				ProfileID:   info.ProfileID,
				WorkspaceID: info.WorkspaceID,
				RunID:       "run",
				Generation:  1,
			}, nil
		},
	}
	source := &nativeComputerForwarder{
		sessions: sessions,
		signer:   link,
		binder:   newNativeWorkspaceInputBinder(nil, sessions, nil, nil),
		callers: &instanceAdmissionInputs{
			caller: agentinstance.Caller{
				SessionID:        info.ID,
				PermissionPolicy: store.SessionPermissionPolicy{WorkspacePathsMode: store.PermissionInherit},
			},
		},
	}
	return &nativeComputerCall{
		source:     source,
		scope:      toolspkg.Scope{SessionID: info.ID, ProfileID: info.ProfileID, WorkspaceID: info.WorkspaceID},
		descriptor: toolspkg.Descriptor{ID: toolspkg.ToolIDSessionWait, ReadOnly: true},
		link:       link,
		reach:      remoteproto.AgentReach{Nonce: "first", Protocol: remoteproto.AgentReachProtocol},
	}
}

func TestHeldNativeActorAfterTurn(t *testing.T) {
	t.Parallel()
	info := &session.Info{
		ID:                "session",
		ProfileID:         "profile",
		WorkspaceID:       "workspace",
		AgentName:         "agent",
		State:             session.StateActive,
		RuntimeGeneration: 7,
	}
	sessions := &apitest.StubSessionManager{
		StatusFn: func(context.Context, string) (*session.Info, error) { return info, nil },
		ActivePromptRunFn: func(context.Context, string) (session.PromptRunIdentity, error) {
			return session.PromptRunIdentity{}, session.ErrPromptNotActive
		},
	}
	n := &daemonNativeTools{deps: &daemonNativeToolsDeps{Sessions: sessions}}
	scope := toolspkg.Scope{
		SessionID:   info.ID,
		ProfileID:   info.ProfileID,
		WorkspaceID: info.WorkspaceID,
		AgentName:   info.AgentName,
		RunID:       "ended",
		Generation:  2,
	}
	req := toolspkg.CallRequest{
		ToolID:        toolspkg.ToolIDTerminalExec,
		SessionID:     info.ID,
		ProfileID:     info.ProfileID,
		WorkspaceID:   info.WorkspaceID,
		AgentName:     info.AgentName,
		RunID:         scope.RunID,
		Generation:    scope.Generation,
		TurnID:        "turn",
		CorrelationID: "apr_1",
	}
	if _, err := n.terminalCaller(t.Context(), scope, req); err == nil {
		t.Fatal("an unapproved terminal call ran without a prompt")
	}
	ctx := withHeldNativeRun(t.Context(), scope, req)
	actor, err := n.terminalCaller(ctx, scope, req)
	if err != nil || actor.RunID != "approval:apr_1" || actor.Generation != info.RuntimeGeneration {
		t.Fatalf("terminal actor=%+v err=%v", actor, err)
	}
	req.ToolID = toolspkg.ToolIDBrowserOpen
	if _, err := n.browserActor(ctx, scope, req); err == nil {
		t.Fatal("terminal approval authorized a browser call")
	}
	ctx = withHeldNativeRun(t.Context(), scope, req)
	browserActor, err := n.browserActor(ctx, scope, req)
	if err != nil || browserActor.RunID != actor.RunID || browserActor.ID != info.ID {
		t.Fatalf("browser actor=%+v err=%v", browserActor, err)
	}
	remote := &nativeComputerCall{
		scope:  scope,
		source: &nativeComputerForwarder{sessions: sessions},
		held:   heldRunFor(ctx, &req),
	}
	run, ok := remote.activeCallerRun(ctx, info)
	if !ok || run.RunID != actor.RunID || run.TurnID != req.TurnID {
		t.Fatalf("forwarded run=%+v ok=%v", run, ok)
	}
	info.ProfileID = "different"
	if _, ok := remote.activeCallerRun(ctx, info); ok {
		t.Fatal("remote call crossed profiles")
	}
	if _, err := n.browserActor(ctx, scope, req); err == nil {
		t.Fatal("browser call crossed profiles")
	}
}

func TestRemoteAgentApprovalLimits(t *testing.T) {
	t.Parallel()
	scope := toolspkg.Scope{Operator: true, RemoteCaller: &toolspkg.RemoteCaller{
		DeviceID: "device", SessionID: "sender", Ceiling: toolspkg.CallerCeiling{Approvals: "once"},
	}}
	t.Run("Should refuse an irreversible command before a target hook [UT-009]", func(t *testing.T) {
		binder := newNativeWorkspaceInputBinder(nil, nil, nil, nil)
		_, err := binder.BindCallInput(t.Context(), scope, terminalToolDescriptor(toolspkg.ToolIDTerminalExec),
			json.RawMessage(`{"workspace":"lab","command":"rm","args":["-rf","/"]}`))
		if !errors.Is(err, toolspkg.ErrToolDenied) {
			t.Fatalf("irreversible command error = %v", err)
		}
	})
	t.Run("Should use the remote actor and limit a session answer to one call [UT-021]", func(t *testing.T) {
		ctx := session.WithToolActor(t.Context(), scope)
		got, err := session.AlwaysOnApprovalDecision(ctx, scope.SenderKey(), "allow-session", nil)
		if err != nil || got != "allow-once" {
			t.Fatalf("decision = %q, error = %v", got, err)
		}
	})
}

type oldTargetFixture struct {
	core.ComputersService
	link oldAgentLink
}
type oldAgentLink struct{ agentLinkFixture }

func (f *oldTargetFixture) Link(context.Context, remoteproto.ComputerID) (computers.Link, error) {
	return &f.link, nil
}
func (f *oldTargetFixture) Get(context.Context, remoteproto.ComputerID) (computers.View, error) {
	return computers.View{ID: f.link.ID(), Name: "Studio"}, nil
}
func (f *oldAgentLink) Reach(context.Context) (remoteproto.AgentReach, error) {
	return remoteproto.AgentReach{}, nil
}

type messageHopSource struct{ core.SessionManager }

func (*messageHopSource) RemoteMessageHop(context.Context, string, *toolspkg.CallRequest) (int, bool, error) {
	return 7, false, nil
}

// UT-008 checks the source boundary with the exact bytes that the link signs.
func TestRemoteMessageSignature(t *testing.T) {
	t.Parallel()
	for _, id := range []toolspkg.ToolID{
		toolspkg.ToolIDSessionPrompt, toolspkg.ToolIDSessionContinue, toolspkg.ToolIDSessionFork,
		toolspkg.ToolIDSessionCreate, toolspkg.ToolIDSessionSpawn, toolspkg.ToolIDSessionSideOpen,
		toolspkg.ToolIDSessionInputReplace, toolspkg.ToolIDSessionInputPromote,
		toolspkg.ToolIDSessionApprove, toolspkg.ToolIDSessionClarifyAnswer,
	} {
		t.Run("Should sign the active hop for "+id.String(), func(t *testing.T) {
			t.Parallel()
			info := &session.Info{
				ID:                   "source",
				State:                session.StateActive,
				ProfileID:            "profile",
				AgentName:            "coder",
				EffectivePermissions: "approve-all",
			}
			link := &agentLinkFixture{current: true}
			call := newComputerCallFixture(info, link)
			call.descriptor = toolspkg.Descriptor{ID: id}
			call.source.sessions = &messageHopSource{call.source.sessions}
			call.source.binder.workspaceAccess = &recordingNativeWorkspaceAccessPolicy{
				decision: workspaceaccess.Decision{Allowed: true},
			}
			var err error
			call.caller, call.owner, err = call.identity(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			req := toolspkg.CallRequest{
				ToolID:          id,
				ForwardComputer: string(link.ID()),
				Input:           json.RawMessage(`{"message":"forward"}`),
			}
			if err := call.Authorize(t.Context(), req); err != nil {
				t.Fatal(err)
			}
			if _, err := call.envelope(t.Context(), req); err != nil || len(link.requests) != 1 {
				t.Fatalf("signatures = %d, %v", len(link.requests), err)
			}
			caller, err := remoteproto.ParseRemoteCaller(link.requests[0].RemoteCaller)
			if err != nil || caller.Hop != 7 {
				t.Fatalf("signed caller = %+v, %v", caller, err)
			}
		})
	}
}

func TestAgentCallFences(t *testing.T) {
	t.Parallel()
	t.Run("Should name the computer that needs an update [UT-007]", func(t *testing.T) {
		t.Parallel()
		target := &oldTargetFixture{}
		source := nativeComputerForwarder{computers: target}
		_, err := source.PrepareComputer(
			t.Context(),
			toolspkg.Scope{SessionID: "sender"},
			toolspkg.Descriptor{ID: toolspkg.ToolIDSessionPrompt},
			toolspkg.CallRequest{ForwardComputer: string(target.link.ID())},
		)
		failure, ok := errors.AsType[*toolspkg.ToolError](err)
		if !ok || failure.Code != "computer_update_required" || !strings.Contains(failure.PublicMessage, "Studio") ||
			strings.Contains(failure.PublicMessage, string(target.link.ID())) {
			t.Fatalf("update error = %v", err)
		}
	})
	for _, tc := range []struct {
		change, direct, ancestor, approval, want string
		depth                                    int
	}{
		{change: "stop"}, {change: "level"}, {change: "link"}, {change: "turn"},
		{change: "nonce", want: remoteproto.CallerApprovalsAny},
		{change: "nonce for always-on main", direct: "main", want: remoteproto.CallerApprovalsNone, depth: 1},
		{change: "nonce for always-on descendant", ancestor: "parent", want: remoteproto.CallerApprovalsNone, depth: 1},
		{
			change: "nonce with workspace approval", ancestor: "parent", approval: "workspace",
			want: remoteproto.CallerApprovalsOnce, depth: 1,
		},
	} {
		t.Run("Should fence a change in "+tc.change+" [UT-007]", func(t *testing.T) {
			t.Parallel()
			info := &session.Info{
				ID: "source", State: session.StateActive, ProfileID: "profile", AgentName: "coder",
				EffectivePermissions: "approve-all", InstanceID: tc.direct, EffectiveSessionApproval: tc.approval,
			}
			link := &agentLinkFixture{current: true}
			call := newComputerCallFixture(info, link)
			call.source.callers = &instanceAdmissionInputs{caller: agentinstance.Caller{
				SessionID: info.ID, InstanceID: tc.ancestor, InstanceDepth: tc.depth,
				PermissionPolicy: store.SessionPermissionPolicy{WorkspacePathsMode: store.PermissionInherit},
			}}
			var err error
			call.caller, call.owner, err = call.identity(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if tc.want != "" {
				requireNonceRetry(t, call, link, info, tc.want, tc.depth)
				return
			}
			change := tc.change
			switch change {
			case "stop":
				info.State = session.StateStopped
			case "level":
				info.EffectivePermissions = "approve-reads"
			case "link":
				link.current = false
			case "turn":
				call.owner.TurnID = "previous"
			}
			_, err = call.Recheck(t.Context())
			failure, ok := errors.AsType[*toolspkg.ToolError](err)
			if !ok || len(link.requests) != 0 ||
				(change == "link" && (failure.Code != "computer_connection_changed" || !failure.Retryable)) {
				t.Fatalf("requests=%d err=%v", len(link.requests), err)
			}
		})
	}
}

func requireNonceRetry(
	t *testing.T,
	call *nativeComputerCall,
	link *agentLinkFixture,
	info *session.Info,
	approvals string,
	depth int,
) {
	t.Helper()
	checked, checkErr := call.Recheck(t.Context())
	if checkErr != nil || sourceComputerLink(checked) != link {
		t.Fatalf("checked link = %v, error = %v", sourceComputerLink(checked), checkErr)
	}
	_, err := call.Send(
		t.Context(),
		toolspkg.CallRequest{ToolID: call.descriptor.ID, Input: json.RawMessage(`{"session_id":"other"}`)},
	)
	if err == nil || len(link.requests) != 2 ||
		!slices.Equal(link.waits, []computers.WaitClass{computers.WaitLong, computers.WaitLong}) {
		t.Fatalf("requests=%d waits=%v err=%v", len(link.requests), link.waits, err)
	}
	for i, nonce := range []string{"first", "second"} {
		caller, err := remoteproto.ParseRemoteCaller(link.requests[i].RemoteCaller)
		if err != nil || caller.Nonce != nonce || caller.SessionID != info.ID ||
			caller.AgentName != info.AgentName ||
			caller.Ceiling.Level != "approve-all" ||
			caller.Ceiling.Approvals != approvals || caller.Ceiling.InstanceDepth != depth {
			t.Fatalf("caller=%+v err=%v", caller, err)
		}
	}
}

func TestNativeAggregateReach(t *testing.T) {
	t.Parallel()
	for _, id := range []toolspkg.ToolID{toolspkg.ToolIDSessionCleanup, toolspkg.ToolIDSessionArchiveStopped, toolspkg.ToolIDWorkspaceFolderCreate} {
		t.Run("Should enforce folder limits at Full access for "+id.String()+" [UT-023]", func(t *testing.T) {
			t.Parallel()
			policy := &store.SessionLineage{}
			stub := apitest.StubSessionManager{StatusFn: func(_ context.Context, id string) (*session.Info, error) {
				return &session.Info{
					ID:                   id,
					WorkspaceID:          "ws-1",
					ProfileID:            store.DefaultProfileID,
					State:                session.StateActive,
					EffectivePermissions: "approve-all",
					Lineage:              policy,
				}, nil
			}}
			var sessions core.SessionManager
			input := `{"all_workspaces":true}`
			switch id {
			case toolspkg.ToolIDSessionCleanup:
				sessions = &nativeCleanupSessions{StubSessionManager: stub}
			case toolspkg.ToolIDSessionArchiveStopped:
				sessions = &nativeArchiveStoppedSessions{StubSessionManager: stub}
				input = `{"all_workspaces":true,"dry_run":true}`
			case toolspkg.ToolIDWorkspaceFolderCreate:
				sessions = &nativeWorkspaceLayoutSessions{StubSessionManager: stub}
				input = `{"name":"Team"}`
			}
			deps := &daemonNativeToolsDeps{
				Sessions:        sessions,
				WorkspaceAccess: testReachPolicy(t, sessions),
				Workspaces:      nativeTestWorkspaceService(t),
			}
			registry := newDaemonNativeRegistry(t, deps, nativeApproveAllPolicyInputs())
			scope := toolspkg.Scope{SessionID: "source", WorkspaceID: "ws-1", ProfileID: store.DefaultProfileID}
			for _, mode := range []store.PermissionIntent{store.PermissionInherit, store.PermissionList} {
				policy.PermissionPolicy = store.FreezePermissionPolicy(
					store.SessionPermissionPolicy{WorkspacePathsMode: mode},
				)
				_, err := registry.Call(
					t.Context(),
					scope,
					toolspkg.CallRequest{ToolID: id, Input: json.RawMessage(input)},
				)
				direct := (&daemonNativeTools{deps: deps}).requireAggregateAccess(t.Context(), id, scope)
				if mode == store.PermissionList {
					requireToolReason(t, err, toolspkg.ErrToolDenied, toolspkg.ReasonWorkspaceAccessDenied)
					requireToolReason(t, direct, toolspkg.ErrToolDenied, toolspkg.ReasonWorkspaceAccessDenied)
				} else if err != nil || direct != nil {
					t.Fatalf("dispatch=%v direct=%v", err, direct)
				}
			}
		})
	}
}

type consentAwareNativeWorkspaceAccessPolicy struct {
	cache workspaceaccess.SessionConsentCache
}

func (p *consentAwareNativeWorkspaceAccessPolicy) Authorize(
	ctx context.Context,
	req workspaceaccess.Request,
) (workspaceaccess.Decision, error) {
	if consent, ok := p.cache.ConsentFor(ctx, req.Actor.SessionID, req.Target.PlaceKey()); ok {
		return workspaceaccess.Decision{
			Allowed: consent == workspaceaccess.ConsentAllow,
			Source:  workspaceaccess.SourceSessionConsent,
		}, nil
	}
	return workspaceaccess.Decision{PromptEligible: true, Source: workspaceaccess.SourceDenied}, nil
}

func (p *recordingNativeWorkspaceAccessPolicy) Authorize(
	_ context.Context,
	req workspaceaccess.Request,
) (workspaceaccess.Decision, error) {
	p.calls++
	p.last = req
	return p.decision, p.err
}

func readNativeRetainedResult(
	t *testing.T,
	registry *toolspkg.RuntimeRegistry,
	scope toolspkg.Scope,
	result toolspkg.ToolResult,
) toolspkg.ToolResult {
	t.Helper()
	if len(result.Artifacts) != 1 {
		t.Fatalf("truncated result has %d artifacts, want one retained envelope", len(result.Artifacts))
	}
	var retained []byte
	for offset := int64(0); ; {
		input, err := json.Marshal(nativeToolArtifactReadInput{
			ArtifactURI: result.Artifacts[0].URI, Offset: offset, Limit: 4096,
		})
		if err != nil {
			t.Fatal(err)
		}
		pageResult, err := registry.Call(t.Context(), scope, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDToolArtifactRead, Input: input,
		})
		if err != nil {
			t.Fatalf("Registry.Call(tool_artifact_read) error = %v", err)
		}
		if pageResult.Truncated {
			t.Fatal("bounded artifact page was truncated")
		}
		var page toolspkg.ToolArtifactPage
		if err := json.Unmarshal(pageResult.Structured, &page); err != nil {
			t.Fatal(err)
		}
		decoded, err := base64.StdEncoding.DecodeString(page.DataBase64)
		if err != nil {
			t.Fatal(err)
		}
		retained = append(retained, decoded...)
		if page.EOF {
			if int64(len(retained)) != page.TotalBytes {
				t.Fatalf("retained bytes = %d, want complete envelope of %d bytes", len(retained), page.TotalBytes)
			}
			break
		}
		if page.NextOffset <= offset {
			t.Fatal("artifact continuation made no progress")
		}
		offset = page.NextOffset
	}
	var full toolspkg.ToolResult
	if err := json.Unmarshal(retained, &full); err != nil {
		t.Fatalf("decode retained result: %v", err)
	}
	return full
}

func openDaemonTestToolArtifactStore(t *testing.T) *toolspkg.FilesystemToolArtifactStore {
	t.Helper()
	store, err := toolspkg.OpenFilesystemToolArtifactStore(
		t.Context(),
		filepath.Join(t.TempDir(), "tool-artifacts"),
		toolspkg.ToolArtifactRetention{MaxCount: 10, MaxBytes: 1 << 20, MaxAge: time.Hour},
	)
	if err != nil {
		t.Fatalf("OpenFilesystemToolArtifactStore() error = %v", err)
	}
	return store
}

func bootSavedCatalogDaemon(t *testing.T, home compozyconfig.HomePaths, cfg *compozyconfig.Config) (*Daemon, func()) {
	t.Helper()
	d := newTestDaemon(t, home, cfg)
	d.newSessionManager = func(context.Context, SessionManagerDeps) (SessionManager, error) { return &fakeSessionManager{}, nil }
	d.newObserver = func(context.Context, RuntimeDeps) (Observer, error) { return &fakeObserver{}, nil }
	d.httpFactory = func(context.Context, RuntimeDeps) (Server, error) { return &fakeServer{name: "http"}, nil }
	d.udsFactory = func(context.Context, RuntimeDeps) (Server, error) { return &fakeServer{name: "uds"}, nil }
	if err := d.boot(t.Context()); err != nil {
		t.Fatal(err)
	}
	closeDaemon := sync.OnceFunc(func() {
		if err := d.Shutdown(context.Background()); err != nil {
			t.Error(err)
		}
	})
	t.Cleanup(closeDaemon)
	return d, closeDaemon
}

func TestDaemonBootToolRegistry(t *testing.T) {
	t.Parallel()
	t.Run("Should discard an interrupted MCP cache and mark only a clean shutdown", func(t *testing.T) {
		t.Parallel()
		home := testHomePaths(t)
		directory := filepath.Join(home.HomeDir, "cache", "mcp-catalogs")
		stale := filepath.Join(directory, "stale.json")
		writeDaemonFile(t, stale, "{}")
		cfg := testConfig(t, home)
		_, closeDaemon := bootSavedCatalogDaemon(t, home, &cfg)
		marker := filepath.Join(directory, "clean")
		for _, path := range []string{stale, marker} {
			if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("unexpected file at boot: %q, %v", path, err)
			}
		}
		closeDaemon()
		if data, err := os.ReadFile(marker); err != nil || len(data) != 0 {
			t.Fatalf("shutdown marker: %v, size %d", err, len(data))
		}
	})

	t.Run("Should retain the early artifact store through boot and both transport handlers", func(t *testing.T) {
		t.Parallel()
		home := testHomePaths(t)
		cfg := testConfig(t, home)
		d := newTestDaemon(t, home, &cfg)
		d.newSessionManager = func(context.Context, SessionManagerDeps) (SessionManager, error) { return &fakeSessionManager{}, nil }
		d.newObserver = func(context.Context, RuntimeDeps) (Observer, error) { return &fakeObserver{}, nil }
		engines := make(map[string]*gin.Engine)
		var artifactStore toolspkg.ToolArtifactStore
		d.httpFactory = func(_ context.Context, deps RuntimeDeps) (Server, error) {
			artifactStore = deps.ToolArtifacts
			engine := gin.New()
			if _, err := httpapi.New(append(httpServerOptions(&deps), httpapi.WithEngine(engine))...); err != nil {
				return nil, err
			}
			engines["HTTP"] = engine
			return &fakeServer{name: "http"}, nil
		}
		d.udsFactory = func(_ context.Context, deps RuntimeDeps) (Server, error) {
			engine := gin.New()
			options := append(
				udsServerOptions(&deps),
				udsapi.WithEngine(engine),
				udsapi.WithSocketPath(shortSocketPath(t)),
			)
			if _, err := udsapi.New(options...); err != nil {
				return nil, err
			}
			engines["UDS"] = engine
			return &fakeServer{name: "uds"}, nil
		}
		if err := d.boot(t.Context()); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := d.Shutdown(context.Background()); err != nil {
				t.Error(err)
			}
		})
		if artifactStore == nil {
			t.Fatal("boot omitted tool artifact store from transport dependencies")
		}
		ref, err := artifactStore.Put(
			t.Context(),
			workspaceaccess.ScopeTarget("", store.DefaultProfileID),
			[]byte("retained result"),
		)
		if err != nil {
			t.Fatal(err)
		}
		id, err := toolspkg.ParseToolArtifactURI(ref.URI)
		if err != nil {
			t.Fatal(err)
		}
		for transport, engine := range engines {
			response := httptest.NewRecorder()
			engine.ServeHTTP(
				response,
				apitest.NewRequest(
					t,
					http.MethodGet,
					"/api/workspaces/@user/tool-artifacts/"+id,
					nil,
				),
			)
			var page toolspkg.ToolArtifactPage
			if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil {
				t.Fatal(err)
			}
			decoded, err := base64.StdEncoding.DecodeString(page.DataBase64)
			if err != nil {
				t.Fatal(err)
			}
			if response.Code != http.StatusOK || string(decoded) != "retained result" || !page.EOF {
				t.Fatalf("%s artifact read = %d/%s", transport, response.Code, response.Body)
			}
		}
	})

	for _, tc := range []struct {
		name        string
		patch       hookspkg.ToolCallPatch
		input       json.RawMessage
		postPreview string
		postResult  json.RawMessage
		postError   string
		wantErr     error
		wantReason  toolspkg.ReasonCode
		wantCalls   int
		wantEvents  []string
	}{
		{
			name:    "Should enforce configured hooks before executing native tools",
			patch:   hookspkg.ToolCallPatch{ControlPatch: hookspkg.ControlPatch{Deny: true}},
			wantErr: toolspkg.ErrToolDenied, wantReason: toolspkg.ReasonHookDenied,
			wantEvents: []string{"pre"},
		},
		{
			name:    "Should prevent a hook from switching the bound native workspace",
			patch:   hookspkg.ToolCallPatch{ToolInput: json.RawMessage(`{"workspace":"ws-editorial"}`)},
			wantErr: toolspkg.ErrToolDenied, wantReason: toolspkg.ReasonHookDenied,
			wantEvents: []string{"pre"},
		},
		{
			name:      "Should allow a hook to retain the same workspace through its alias",
			patch:     hookspkg.ToolCallPatch{ToolInput: json.RawMessage(`{"workspace":"Studio"}`)},
			wantCalls: 1, wantEvents: []string{"pre", "post"},
		},
		{
			name:    "Should validate hook input patches before calling the loop service",
			patch:   hookspkg.ToolCallPatch{ToolInput: json.RawMessage(`{"limit":"bad"}`)},
			wantErr: toolspkg.ErrToolInvalidInput, wantReason: toolspkg.ReasonSchemaInvalid,
			wantEvents: []string{"pre"},
		},
		{
			name:    "Should reject hook changes to native read-only metadata",
			patch:   hookspkg.ToolCallPatch{ReadOnly: new(false)},
			wantErr: toolspkg.ErrToolDenied, wantReason: toolspkg.ReasonHookDenied,
			wantEvents: []string{"pre"},
		},
		{
			name:    "Should reject hook changes to native tool identity",
			patch:   hookspkg.ToolCallPatch{ToolID: new("compozy__workspace_info")},
			wantErr: toolspkg.ErrToolDenied, wantReason: toolspkg.ReasonHookDenied,
			wantEvents: []string{"pre"},
		},
		{
			name:        "Should apply native post-call output annotations",
			postPreview: "Studio task catalog reviewed", wantCalls: 1,
			wantEvents: []string{"pre", "post"},
		},
		{
			name:       "Should apply a canonical native result replacement",
			postResult: json.RawMessage(`{"structured":{"reviewed":true}}`),
			wantCalls:  1, wantEvents: []string{"pre", "post"},
		},
		{
			name:       "Should reject a malformed canonical native result replacement",
			postResult: json.RawMessage(`"invalid envelope"`),
			wantErr:    toolspkg.ErrToolDenied, wantReason: toolspkg.ReasonHookDenied,
			wantCalls: 1, wantEvents: []string{"pre", "post"},
		},
		{
			name:  "Should dispatch native post-error hooks without losing the error code",
			input: json.RawMessage(`{"status":"bogus"}`), postError: "Select a loop run status",
			wantErr: toolspkg.ErrToolInvalidInput, wantReason: toolspkg.ReasonSchemaInvalid,
			wantCalls: 1, wantEvents: []string{"pre", "error"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			homePaths := testHomePaths(t)
			cfg := testConfig(t, homePaths)
			cfg.Permissions.Mode = compozyconfig.PermissionModeApproveAll
			registry := openDaemonTestGlobalDB(t)
			workspace := workspacepkg.Workspace{ID: "ws-studio", Name: "Studio", RootDir: t.TempDir()}
			root, err := filepath.EvalSymlinks(workspace.RootDir)
			if err != nil {
				t.Fatal(err)
			}
			workspace.RootDir = root
			for _, entry := range []workspacepkg.Workspace{
				workspace, {ID: "ws-editorial", Name: "Editorial", RootDir: t.TempDir()},
			} {
				if err := registry.InsertWorkspace(t.Context(), entry); err != nil {
					t.Fatal(err)
				}
			}
			resolver, err := workspacepkg.NewResolver(registry, workspacepkg.WithHomePaths(homePaths))
			if err != nil {
				t.Fatal(err)
			}
			profiles, err := profilepkg.NewManager(profilepkg.WithStore(registry), profilepkg.WithHomePaths(homePaths))
			if err != nil {
				t.Fatal(err)
			}
			var events []string
			executors := map[string]hookspkg.Executor{
				"pre": hookspkg.NewTypedNativeExecutor(func(
					_ context.Context, _ hookspkg.RegisteredHook, payload hookspkg.ToolPreCallPayload,
				) (hookspkg.ToolCallPatch, error) {
					events = append(events, "pre")
					if payload.ToolID != toolspkg.ToolIDLoopRuns.String() || !payload.ReadOnly ||
						payload.WorkspaceID != workspace.ID || payload.Workspace != workspace.RootDir ||
						payload.ProfileID != store.DefaultProfileID || payload.ToolCallID != "call-hook" {
						t.Errorf("pre-call metadata = %#v, want scoped native descriptor", payload)
					}
					return tc.patch, nil
				}),
				"post": hookspkg.NewTypedNativeExecutor(func(
					_ context.Context, _ hookspkg.RegisteredHook, payload hookspkg.ToolPostCallPayload,
				) (hookspkg.ToolResultPatch, error) {
					events = append(events, "post")
					var result toolspkg.ToolResult
					if err := json.Unmarshal(payload.ToolResult, &result); err != nil || len(result.Structured) == 0 {
						t.Errorf("post-call result = %s, %v, want canonical tool result", payload.ToolResult, err)
					}
					if tc.postPreview != "" {
						return hookspkg.ToolResultPatch{Title: new(tc.postPreview)}, nil
					}
					return hookspkg.ToolResultPatch{ToolResult: tc.postResult}, nil
				}),
				"error": hookspkg.NewTypedNativeExecutor(func(
					_ context.Context, _ hookspkg.RegisteredHook, payload hookspkg.ToolPostErrorPayload,
				) (hookspkg.ToolPostErrorPatch, error) {
					events = append(events, "error")
					if payload.Error == "" {
						t.Error("post-error payload lost the task validation failure")
					}
					return hookspkg.ToolPostErrorPatch{Error: new(tc.postError)}, nil
				}),
			}
			var declarations []hookspkg.HookDecl
			for name, event := range map[string]hookspkg.HookEvent{
				"pre": hookspkg.HookToolPreCall, "post": hookspkg.HookToolPostCall, "error": hookspkg.HookToolPostError,
			} {
				declarations = append(declarations, hookspkg.HookDecl{
					Name: name, Event: event, Mode: hookspkg.HookModeSync, ExecutorKind: hookspkg.HookExecutorNative,
					Matcher: hookspkg.HookMatcher{ToolID: toolspkg.ToolIDLoopRuns.String(), WorkspaceID: workspace.ID},
				})
			}
			hooks := hookspkg.NewHooks(hookspkg.WithNativeDeclarations(declarations), hookspkg.WithExecutorResolver(
				func(declaration hookspkg.HookDecl) (hookspkg.Executor, error) {
					return executors[declaration.Name], nil
				},
			))
			t.Cleanup(hooks.Close)
			if err := hooks.Rebuild(t.Context()); err != nil {
				t.Fatal(err)
			}
			calls := 0
			state := &bootState{
				mcpDigestKeys:     vault.NewMCPDigestKeyProvider(t.TempDir()),
				cfg:               cfg,
				registry:          registry,
				workspaceResolver: resolver,
				hooks:             hooks,
				profiles:          profiles,
				deps: RuntimeDeps{Loops: &nativeLoopServiceStub{listLoopRunsFn: func(
					_ context.Context, workspaceID string, query core.LoopRunListQuery,
				) (contract.LoopRunsResponse, error) {
					calls++
					if workspaceID != workspace.ID {
						t.Errorf("handler workspace = %q, want %q", workspaceID, workspace.ID)
					}
					if query.Status == "bogus" {
						return contract.LoopRunsResponse{}, looppkg.ErrValidation
					}
					return contract.LoopRunsResponse{}, nil
				}}},
			}
			cleanup := &bootCleanup{}
			t.Cleanup(func() {
				var cleanupErr error
				cleanup.run(testutil.Context(t), &cleanupErr)
				if cleanupErr != nil {
					t.Errorf("boot cleanup error = %v", cleanupErr)
				}
			})
			daemon := &Daemon{homePaths: homePaths}
			if err := daemon.bootToolRegistry(t.Context(), state, cleanup); err != nil {
				t.Fatal(err)
			}
			input := tc.input
			if len(input) == 0 {
				input = json.RawMessage(`{}`)
			}
			result, err := state.toolRegistry.Call(t.Context(), toolspkg.Scope{
				Operator: true, WorkspaceID: workspace.ID, ProfileID: store.DefaultProfileID,
			}, toolspkg.CallRequest{ToolID: toolspkg.ToolIDLoopRuns, ToolCallID: "call-hook", Input: input})
			if tc.wantErr != nil {
				requireToolReason(t, err, tc.wantErr, tc.wantReason)
			} else if err != nil {
				t.Fatalf("Call() error = %v", err)
			}
			if tc.postPreview != "" && result.Preview != tc.postPreview {
				t.Errorf("result preview = %q, want %q", result.Preview, tc.postPreview)
			}
			if tc.wantErr == nil && len(tc.postResult) > 0 {
				requireNativeStructuredContains(t, result, []byte(`"reviewed":true`))
			}
			if tc.postError != "" && !strings.Contains(err.Error(), tc.postError) {
				t.Errorf("post-error message = %q, want %q", err, tc.postError)
			}
			if calls != tc.wantCalls || !slices.Equal(events, tc.wantEvents) {
				t.Errorf("handler calls/events = %d/%v, want %d/%v", calls, events, tc.wantCalls, tc.wantEvents)
			}
		})
	}

	t.Run("Should bind approvals to the native input dispatched by the booted registry", func(t *testing.T) {
		t.Parallel()

		homePaths := testHomePaths(t)
		cfg := testConfig(t, homePaths)
		cfg.Permissions.Mode = compozyconfig.PermissionModeDenyAll
		workspace := workspacepkg.Workspace{ID: "ws-approval", Name: "Editorial", RootDir: t.TempDir()}
		registry := openDaemonTestGlobalDB(t)
		if err := registry.InsertWorkspace(t.Context(), workspace); err != nil {
			t.Fatal(err)
		}
		profiles, err := profilepkg.NewManager(profilepkg.WithStore(registry), profilepkg.WithHomePaths(homePaths))
		if err != nil {
			t.Fatal(err)
		}
		resolver, err := workspacepkg.NewResolver(
			registry,
			workspacepkg.WithHomePaths(homePaths),
			workspacepkg.WithConfigLoader(func(string) (compozyconfig.Config, error) { return cfg, nil }),
			workspacepkg.WithProfileConfigLoader(
				func(string, string) (compozyconfig.Config, error) { return cfg, nil },
			),
		)
		if err != nil {
			t.Fatal(err)
		}
		state := &bootState{
			mcpDigestKeys:     vault.NewMCPDigestKeyProvider(t.TempDir()),
			cfg:               cfg,
			registry:          registry,
			workspaceResolver: resolver,
			profiles:          profiles,
		}
		if err := registry.RegisterSession(t.Context(), new(store.SessionInfo{
			ID: "sess-approval", AgentName: "general", ProfileID: store.DefaultProfileID, WorkspaceID: workspace.ID,
			State: "active", RuntimeStatus: store.SessionRuntimeUnbound,
		})); err != nil {
			t.Fatal(err)
		}
		state.sessions = &fakeSessionManager{infos: []*session.Info{{
			ID: "sess-approval", ProfileID: store.DefaultProfileID, WorkspaceID: workspace.ID,
			State: session.StateActive,
			Lineage: &store.SessionLineage{PermissionPolicy: store.FreezePermissionPolicy(store.SessionPermissionPolicy{
				ToolsMode: store.PermissionList, Tools: []string{toolspkg.ToolIDWorkspaceInfo.String()},
			})},
		}}}
		daemon := &Daemon{homePaths: homePaths}
		cleanup := &bootCleanup{}
		t.Cleanup(func() {
			var cleanupErr error
			cleanup.run(testutil.Context(t), &cleanupErr)
			if cleanupErr != nil {
				t.Errorf("boot cleanup error = %v", cleanupErr)
			}
		})
		if err := daemon.bootToolRegistry(t.Context(), state, cleanup); err != nil {
			t.Fatalf("bootToolRegistry() error = %v", err)
		}
		resolved, err := resolver.Resolve(t.Context(), workspace.ID)
		if err != nil {
			t.Fatal(err)
		}
		canonical, err := json.Marshal(map[string]string{"workspace": resolved.ID})
		if err != nil {
			t.Fatal(err)
		}
		digest, err := toolspkg.ApprovalInputDigest(canonical, "")
		if err != nil {
			t.Fatal(err)
		}
		alias := json.RawMessage(`{"workspace":"Editorial"}`)
		aliasDigest, err := toolspkg.ApprovalInputDigest(alias, "")
		if err != nil {
			t.Fatal(err)
		}
		pathInput, err := json.Marshal(map[string]string{"workspace": workspace.RootDir})
		if err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct {
			name        string
			input       json.RawMessage
			inputDigest string
			invalid     bool
			agent       bool
		}{
			{name: "Should approve a workspace name", input: json.RawMessage(`{"workspace":"Editorial"}`)},
			{name: "Should approve a workspace path", input: pathInput},
			{name: "Should approve an omitted workspace", input: json.RawMessage(`{}`)},
			{name: "Should approve an absent input"},
			{name: "Should retain digest-only approval", inputDigest: digest},
			{name: "Should approve input with its matching digest", input: canonical, inputDigest: digest},
			{name: "Should validate a submitted alias digest before binding", input: alias, inputDigest: aliasDigest},
			{name: "Should preserve agent access through its workspace name", input: alias, agent: true},
			{name: "Should preserve agent access through its workspace path", input: pathInput, agent: true},
			{name: "Should preserve agent access through its workspace id", input: json.RawMessage(`{"workspace":"ws-approval"}`), agent: true},
			{name: "Should preserve agent access through its inherited workspace", input: json.RawMessage(`{}`), agent: true},
			{
				name:  "Should reject a supplied digest that differs from the submitted input",
				input: json.RawMessage(`{"workspace":"Editorial"}`), inputDigest: digest, invalid: true,
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				scope := toolspkg.Scope{Operator: !tc.agent, WorkspaceID: workspace.ID, SessionID: "sess-approval"}
				grant, err := state.deps.ToolApprovals.CreateToolApproval(
					t.Context(),
					scope,
					toolspkg.ApprovalTokenRequest{
						ToolID: toolspkg.ToolIDWorkspaceInfo, Input: tc.input, InputDigest: tc.inputDigest,
					},
				)
				if tc.invalid {
					if !errors.Is(err, toolspkg.ErrToolInvalidInput) {
						t.Fatalf("CreateToolApproval() error = %v, want ErrToolInvalidInput", err)
					}
					return
				}
				if err != nil {
					t.Fatalf("CreateToolApproval() error = %v", err)
				}
				result, err := state.deps.ToolRegistry.Call(t.Context(), scope, toolspkg.CallRequest{
					ToolID: toolspkg.ToolIDWorkspaceInfo, Input: tc.input, ApprovalToken: grant.ApprovalToken,
				})
				if err != nil {
					t.Fatalf("Call(approved workspace) error = %v, cause = %v", err, errors.Unwrap(err))
				}
				var payload struct {
					Workspace struct {
						ID string `json:"id"`
					} `json:"workspace"`
				}
				if err := json.Unmarshal(result.Structured, &payload); err != nil {
					t.Fatal(err)
				}
				if payload.Workspace.ID != workspace.ID {
					t.Fatalf("workspace ID = %q, want %q", payload.Workspace.ID, workspace.ID)
				}
			})
		}
	})

	t.Run("Should wire the native registry during daemon boot", func(t *testing.T) {
		t.Parallel()

		homePaths := testHomePaths(t)
		cfg := testConfig(t, homePaths)
		skillsRegistry := newLoadedNativeSkillRegistry(t)
		state := &bootState{
			mcpDigestKeys:  vault.NewMCPDigestKeyProvider(t.TempDir()),
			cfg:            cfg,
			registry:       &recordingRegistry{},
			skillsRegistry: skillsRegistry,
			deps: RuntimeDeps{
				SkillsRegistry: skillsRegistry,
				Loops:          &nativeLoopServiceStub{},
			},
		}
		daemon := &Daemon{homePaths: homePaths}

		cleanup := &bootCleanup{}
		if err := daemon.bootToolRegistry(t.Context(), state, cleanup); err != nil {
			t.Fatalf("bootToolRegistry() error = %v", err)
		}
		t.Cleanup(func() {
			var cleanupErr error
			cleanup.run(testutil.Context(t), &cleanupErr)
			if cleanupErr != nil {
				t.Errorf("boot cleanup error = %v", cleanupErr)
			}
		})
		if state.toolRegistry == nil || state.deps.ToolRegistry == nil {
			t.Fatalf(
				"tool registry wiring = state:%#v deps:%#v, want both populated",
				state.toolRegistry,
				state.deps.ToolRegistry,
			)
		}
		view, err := state.deps.ToolRegistry.Get(t.Context(), toolspkg.Scope{Operator: true}, toolspkg.ToolIDLoopDelete)
		if err != nil {
			t.Fatalf("ToolRegistry.Get(loop_delete) error = %v", err)
		}
		if !view.Descriptor.Destructive || view.Descriptor.ReadOnly {
			t.Fatalf("loop_delete risk flags = %#v, want destructive mutating tool", view.Descriptor)
		}
		_, err = state.deps.ToolRegistry.Get(t.Context(), toolspkg.Scope{Operator: true}, "compozy__skill_remove")
		if !errors.Is(err, toolspkg.ErrToolNotFound) {
			t.Fatalf("ToolRegistry.Get(skill_remove) error = %v, want ErrToolNotFound", err)
		}
	})
}

func TestDaemonNativeRuntimePolicyResolver(t *testing.T) {
	t.Parallel()

	// Invariant: an expired projection observation does not poison another reader's workspace policy.
	// Owner: daemon policy read memo; canonical suite: native runtime policy resolver.
	t.Run("Should retry workspace policy after an observation deadline", func(t *testing.T) {
		t.Parallel()
		cfg := testConfig(t, testHomePaths(t))
		resolver, err := newNativeToolPolicyResolver(nativeToolPolicyResolverDeps{
			Config: &cfg,
			WorkspaceResolver: nativeToolPolicyWorkspaceResolverFunc(func(
				ctx context.Context, _, _ string,
			) (workspacepkg.ResolvedAgentConfig, error) {
				return workspacepkg.ResolvedAgentConfig{Config: cfg}, ctx.Err()
			}),
		})
		if err != nil {
			t.Fatal(err)
		}
		tick := resolver.PolicyReadContext(t.Context(), false)
		observation, cancel := context.WithDeadline(tick, time.Time{})
		defer cancel()
		scope := toolspkg.Scope{WorkspaceID: "ws-policy"}
		if _, _, err := resolver.resolveWorkspaceConfig(observation, scope); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expired workspace observation = %v, want deadline exceeded", err)
		}
		if _, resolved, err := resolver.resolveWorkspaceConfig(tick, scope); err != nil || resolved == nil {
			t.Fatalf("same-tick workspace read returned %v", err)
		}
	})

	// Invariant: pending rows with the same ID retain their own authority in one read.
	// Owner: daemon authority; canonical suite: native runtime policy resolver.
	t.Run("Should isolate successive candidate ceilings for the same session ID", func(t *testing.T) {
		t.Parallel()
		cfg := testConfig(t, testHomePaths(t))
		cfg.Tools.Policy.ExternalDefault = "enabled"
		cfg.MCPServers = []compozyconfig.MCPServer{{Name: "alpha", Command: "test"}, {Name: "beta", Command: "test"}}
		resolver, err := newNativeToolPolicyResolver(nativeToolPolicyResolverDeps{Config: &cfg})
		if err != nil {
			t.Fatal(err)
		}
		ctx := resolver.PolicyReadContext(t.Context(), false)
		info := &session.Info{ID: "pending", Type: session.SessionTypeSpawned,
			Lineage: &store.SessionLineage{
				Kind: store.LineageKindSpawn,
				PermissionPolicy: store.FreezePermissionPolicy(
					store.SessionPermissionPolicy{MCPServersMode: store.PermissionList},
				),
			}}
		ctx = session.WithMCPAuthoritySession(ctx, info)
		for _, name := range []string{"alpha", "beta", "alpha"} {
			{
				changedPolicy := info.Lineage.PermissionPolicy.Thaw()
				changedPolicy.MCPServers = []string{name}
				info.Lineage.PermissionPolicy = store.FreezePermissionPolicy(changedPolicy)
			}
			policy, err := resolver.EffectiveMCPAuthority(ctx, info.ID)
			if err != nil || !slices.Equal(policy.MCPServers, []string{name}) {
				t.Fatalf("candidate %s authority = %+v, %v", name, policy, err)
			}
		}
	})

	// Invariant: the production authority resolver reuses shared descriptor listings, never policy answers.
	// Owner: daemon registry composition; canonical suite: native runtime policy resolver.
	t.Run("Should share listings through real dynamic authority resolution", func(t *testing.T) {
		t.Parallel()
		cfg := testConfig(t, testHomePaths(t))
		cfg.Permissions.Mode = compozyconfig.PermissionModeApproveAll
		info := &session.Info{
			ID:        "root",
			Type:      session.SessionTypeUser,
			ProfileID: store.DefaultProfileID,
			Lineage: &store.SessionLineage{
				Kind: store.LineageKindRoot,
				PermissionPolicy: store.FreezePermissionPolicy(store.SessionPermissionPolicy{
					ToolsMode:      store.PermissionInherit,
					MCPServersMode: store.PermissionInherit,
				}),
			},
		}
		resolver, err := newNativeToolPolicyResolver(
			nativeToolPolicyResolverDeps{Config: &cfg, Sessions: &nativeToolPolicySessionStub{info: info}},
		)
		if err != nil {
			t.Fatal(err)
		}
		native, err := newDaemonNativeProvider(&daemonNativeToolsDeps{})
		if err != nil {
			t.Fatal(err)
		}
		provider := &nativePolicyCountingProvider{Provider: native}
		registry, err := toolspkg.NewRegistry(
			toolspkg.WithProviders(provider),
			toolspkg.WithPolicyInputResolver(resolver, toolspkg.ToolsetCatalog{}),
		)
		if err != nil {
			t.Fatal(err)
		}
		resolver.scopeTools = registry.PolicyProjection
		scope := toolspkg.Scope{SessionID: info.ID, ProfileID: info.ProfileID}
		ctx := toolspkg.WithProjectionListings(t.Context(), toolspkg.NewProjectionListings())
		for range 16 {
			if _, ok := registry.ProjectionVisibility(ctx, scope); !ok {
				t.Fatal("visibility is not shareable")
			}
			if _, err := registry.SessionProjection(ctx, scope); err != nil {
				t.Fatal(err)
			}
		}
		if got := provider.calls.Load(); got != 1 {
			t.Fatalf("listings=%d, want one through dynamic authority", got)
		}
		{
			changedPolicy := info.Lineage.PermissionPolicy.Thaw()
			changedPolicy.ToolsMode = store.PermissionList
			changedPolicy.Tools = nil
			info.Lineage.PermissionPolicy = store.FreezePermissionPolicy(changedPolicy)
		}
		inputs, err := resolver.Resolve(ctx, scope)
		if err != nil || len(inputs.Session.Tools) != 0 || !inputs.Session.Enforced {
			t.Fatalf("live restricted policy=%+v, %v", inputs.Session, err)
		}
		fresh := toolspkg.WithProjectionListings(t.Context(), toolspkg.NewProjectionListings())
		if _, ok := registry.ProjectionVisibility(fresh, scope); !ok {
			t.Fatal("fresh visibility is not shareable")
		}
		if got := provider.calls.Load(); got != 2 {
			t.Fatalf("fresh listings=%d, want two", got)
		}
	})

	// Invariant: v0.7.0 non-delegated sessions keep current tools; governed/authored lists stay closed.
	// Owner: daemon authority and effective policy; canonical suite: native runtime policy resolver.
	for _, tc := range []struct {
		name    string
		kind    store.LineageKind
		typ     session.Type
		policy  store.SessionPermissionPolicy
		inherit bool
	}{
		{
			"Should refresh an unflagged legacy root budget",
			store.LineageKindRoot,
			session.SessionTypeUser,
			store.SessionPermissionPolicy{
				Tools: []string{"compozy__session_list"}, MCPServers: []string{"linear"},
			},
			true,
		},
		{
			"Should retain tools for empty user provenance",
			store.LineageKindProvenance,
			session.SessionTypeUser,
			store.SessionPermissionPolicy{},
			true,
		},
		{
			"Should retain tools for empty system provenance",
			store.LineageKindProvenance,
			session.SessionTypeSystem,
			store.SessionPermissionPolicy{},
			true,
		},
		{
			"Should refresh native tools for a legacy fork",
			store.LineageKindFork,
			session.SessionTypeUser,
			store.SessionPermissionPolicy{MaterializedTools: true},
			true,
		},
		{
			"Should refresh native tools for a legacy continue",
			store.LineageKindContinue,
			session.SessionTypeUser,
			store.SessionPermissionPolicy{MaterializedTools: true},
			true,
		},
		{
			"Should refresh native tools for a legacy recovery",
			store.LineageKindRecovery,
			session.SessionTypeSystem,
			store.SessionPermissionPolicy{MaterializedTools: true},
			true,
		},
		{
			"Should retain an empty legacy spawn ceiling",
			store.LineageKindSpawn,
			session.SessionTypeSpawned,
			store.SessionPermissionPolicy{},
			false,
		},
		{
			"Should retain a legacy coordinator ceiling",
			store.LineageKindRoot,
			session.SessionTypeCoordinator,
			store.SessionPermissionPolicy{
				Tools: []string{"compozy__session_list"}, MCPServers: []string{"linear"},
			},
			false,
		},
		{
			"Should retain explicit lists authored at HEAD",
			store.LineageKindRoot,
			session.SessionTypeUser,
			store.SessionPermissionPolicy{
				ToolsMode: store.PermissionList, MCPServersMode: store.PermissionList,
				Tools: []string{"compozy__session_list"}, MCPServers: []string{"linear"},
			},
			false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cfg := testConfig(t, testHomePaths(t))
			cfg.Tools.Policy.ExternalDefault = "enabled"
			cfg.Permissions.Mode = compozyconfig.PermissionModeApproveAll
			cfg.MCPServers = []compozyconfig.MCPServer{
				{Name: "linear", Command: "test"},
				{Name: "sentry", Command: "test"},
			}
			info := &session.Info{
				ID:   "upgraded",
				Type: tc.typ,
				Lineage: &store.SessionLineage{
					Kind:             tc.kind,
					PermissionPolicy: store.FreezePermissionPolicy(tc.policy),
				},
			}
			resolver, err := newNativeToolPolicyResolver(nativeToolPolicyResolverDeps{
				Config: &cfg, Sessions: &nativeToolPolicySessionStub{info: info},
			})
			if err != nil {
				t.Fatal(err)
			}
			views := []toolspkg.ToolView{}
			for _, descriptor := range []toolspkg.Descriptor{
				{
					ID:     "compozy__session_list",
					Source: toolspkg.SourceRef{Kind: toolspkg.SourceBuiltin, Owner: "daemon"},
				},
				{
					ID:     "compozy__mcp_list",
					Source: toolspkg.SourceRef{Kind: toolspkg.SourceBuiltin, Owner: "daemon"},
				},
				{
					ID:     "extension__demo__read",
					Source: toolspkg.SourceRef{Kind: toolspkg.SourceExtension, Owner: "demo"},
				},
				{
					ID: "mcp__linear__read",
					Source: toolspkg.SourceRef{
						Kind: toolspkg.SourceMCP, RawServerName: "linear", RawToolName: "read", Owner: "linear",
					},
				},
				{
					ID: "mcp__sentry__read",
					Source: toolspkg.SourceRef{
						Kind: toolspkg.SourceMCP, RawServerName: "sentry", RawToolName: "read", Owner: "sentry",
					},
				},
			} {
				descriptor.InputSchema = json.RawMessage(`{"type":"object"}`)
				descriptor.Backend = toolspkg.BackendRef{
					Kind: toolspkg.BackendNativeGo, NativeName: descriptor.ID.String(),
				}
				switch descriptor.Source.Kind {
				case toolspkg.SourceExtension:
					descriptor.Backend = toolspkg.BackendRef{
						Kind: toolspkg.BackendExtensionHost, ExtensionID: "demo", Handler: "read",
					}
				case toolspkg.SourceMCP:
					descriptor.Backend = toolspkg.BackendRef{
						Kind: toolspkg.BackendMCP, MCPServer: descriptor.Source.RawServerName, MCPTool: "read",
					}
				}
				descriptor.Visibility = toolspkg.VisibilityModel
				descriptor.Risk = toolspkg.RiskRead
				descriptor.ReadOnly = true
				views = append(views, toolspkg.ToolView{
					Descriptor: descriptor, Decision: toolspkg.EffectiveToolDecision{SourcePolicyResult: "allowed"},
				})
			}
			resolver.scopeTools = func(
				context.Context, toolspkg.Scope, toolspkg.PolicyInputs,
			) ([]toolspkg.ToolView, error) {
				return views, nil
			}
			inputs, err := resolver.Resolve(t.Context(), toolspkg.Scope{SessionID: info.ID})
			if err != nil {
				t.Fatal(err)
			}
			evaluator, err := toolspkg.NewEffectivePolicyEvaluator(inputs, toolspkg.ToolsetCatalog{}, nil)
			if err != nil {
				t.Fatal(err)
			}
			for _, view := range views {
				id := view.Descriptor.ID.String()
				want := tc.inherit || slices.Contains(tc.policy.Tools, id) ||
					view.Descriptor.Source.Kind == toolspkg.SourceMCP &&
						slices.Contains(tc.policy.MCPServers, view.Descriptor.Source.RawServerName)
				decision, err := evaluator.Evaluate(t.Context(), toolspkg.Scope{}, view.Descriptor)
				if err != nil || decision.Callable != want {
					t.Fatalf("tool %s: decision=%+v want callable=%t err=%v", id, decision, want, err)
				}
			}
		})
	}
	// Invariant: effective inherited authority applies agent restrictions before delegation; owner: daemon policy projection.
	t.Run("Should enforce agent tool denials without a configured provider", func(t *testing.T) {
		t.Parallel()
		cfg := testConfig(t, testHomePaths(t))
		cfg.Defaults.Provider = ""
		cfg.Tools.Policy.ExternalDefault = "enabled"
		cfg.Permissions.Mode = compozyconfig.PermissionModeApproveAll
		agent := &nativeToolPolicyAgentResolverStub{
			agent: compozyconfig.AgentDef{
				Name:      "restricted",
				Prompt:    "Restricted test agent",
				DenyTools: []string{"compozy__session_stop", "ext__demo__blocked"},
			},
		}
		resolver, err := newNativeToolPolicyResolver(nativeToolPolicyResolverDeps{Config: &cfg, AgentResolver: agent})
		if err != nil {
			t.Fatal(err)
		}
		resolver.scopeTools = func(ctx context.Context, _ toolspkg.Scope, inputs toolspkg.PolicyInputs) ([]toolspkg.ToolView, error) {
			ids := []toolspkg.ToolID{
				"compozy__session_list",
				"compozy__session_stop",
				"compozy__mcp_list",
				"ext__demo__blocked",
				"ext__demo__allowed",
			}
			evaluator, err := toolspkg.NewEffectivePolicyEvaluator(inputs, toolspkg.ToolsetCatalog{}, ids)
			if err != nil {
				return nil, err
			}
			views := make([]toolspkg.ToolView, 0, len(ids))
			for _, id := range ids {
				source := toolspkg.SourceRef{Kind: toolspkg.SourceBuiltin, Owner: "daemon"}
				backend := toolspkg.BackendRef{Kind: toolspkg.BackendNativeGo, NativeName: id.String()}
				if strings.HasPrefix(id.String(), "ext__") {
					source = toolspkg.SourceRef{Kind: toolspkg.SourceExtension, Owner: "demo"}
				}
				d := toolspkg.Descriptor{
					ID:          id,
					Source:      source,
					Backend:     backend,
					Description: "Read",
					InputSchema: json.RawMessage(`{"type":"object"}`),
					Visibility:  toolspkg.VisibilityModel,
					Risk:        toolspkg.RiskRead,
					ReadOnly:    true,
				}
				decision, err := evaluator.Evaluate(ctx, toolspkg.Scope{}, d)
				if err != nil {
					return nil, err
				}
				views = append(views, toolspkg.ToolView{Descriptor: d, Decision: decision})
			}
			return views, nil
		}
		for _, mode := range []store.PermissionIntent{store.PermissionInherit, store.PermissionList} {
			info := &session.Info{
				ID:        "root",
				Type:      session.SessionTypeUser,
				AgentName: "restricted",
				Lineage: &store.SessionLineage{
					Kind: store.LineageKindRoot,
					PermissionPolicy: store.FreezePermissionPolicy(store.SessionPermissionPolicy{
						ToolsMode:      mode,
						MCPServersMode: store.PermissionInherit,
						Tools:          []string{"compozy__session_list", "compozy__session_stop", "compozy__removed"},
					}),
				},
			}
			got, err := resolver.EffectiveMCPAuthority(session.WithMCPAuthoritySession(t.Context(), info), info.ID)
			if err != nil {
				t.Fatal(err)
			}
			if slices.Contains(got.Tools, "compozy__session_stop") || slices.Contains(got.Tools, "ext__demo__blocked") {
				t.Fatalf("agent deny leaked: %+v", got)
			}
			if slices.Contains(got.Tools, "compozy__mcp_list") != (mode == store.PermissionInherit) {
				t.Fatalf("native root tools=%+v", got)
			}
			if mode == store.PermissionInherit && slices.Contains(got.Tools, "compozy__removed") {
				t.Fatal("removed native tool retained")
			}
			if !slices.Contains(got.Tools, "compozy__session_list") {
				t.Fatal("allowed native tool removed")
			}
			if mode == store.PermissionInherit {
				// A different child agent cannot turn inheritance into a parent-policy bypass.
				agent.agent.DenyTools = nil
				child := &session.Info{
					ID:        "child",
					Type:      session.SessionTypeSpawned,
					AgentName: "restricted",
					Lineage: &store.SessionLineage{
						Kind:            store.LineageKindSpawn,
						ParentSessionID: "root",
						PermissionPolicy: store.FreezePermissionPolicy(store.SessionPermissionPolicy{
							ToolsMode:      store.PermissionInherit,
							MCPServersMode: store.PermissionInherit,
							Tools:          got.Tools,
						}),
					},
				}
				childAuthority, err := resolver.EffectiveMCPAuthority(
					session.WithMCPAuthoritySession(t.Context(), child),
					child.ID,
				)
				if err != nil {
					t.Fatal(err)
				}
				if failure, ok := errors.AsType[*session.SpawnPermissionError](
					session.ValidatePermissionSubset(got, childAuthority),
				); !ok ||
					failure.Value != "ext__demo__blocked" {
					t.Fatalf("an unrestricted child escaped its parent's extension ceiling: %v", failure)
				}
				agent.agent.DenyTools = []string{"compozy__session_stop", "ext__demo__blocked"}
			}
		}
	})
	// Invariant: list decoration resolves admitted names once per scope without rebuilding catalogs; owner: daemon read model.
	t.Run("Should reuse one read scope and isolate authority failures", func(t *testing.T) {
		t.Parallel()
		cfg := testConfig(t, testHomePaths(t))
		cfg.Tools.Policy.ExternalDefault = "enabled"
		cfg.MCPServers = []compozyconfig.MCPServer{{Name: "live", Command: "echo"}}
		calls := map[string]int{}
		resolver, err := newNativeToolPolicyResolver(
			nativeToolPolicyResolverDeps{
				Config: &cfg,
				WorkspaceResolver: nativeToolPolicyWorkspaceResolverFunc(
					func(_ context.Context, workspace, _ string) (workspacepkg.ResolvedAgentConfig, error) {
						calls[workspace]++
						if workspace == "broken" {
							return workspacepkg.ResolvedAgentConfig{}, errors.New("invalid config")
						}
						return workspacepkg.ResolvedAgentConfig{Config: cfg}, nil
					},
				),
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		resolver.scopeTools = func(context.Context, toolspkg.Scope, toolspkg.PolicyInputs) ([]toolspkg.ToolView, error) {
			t.Fatal("session read rebuilt tool projection")
			return nil, nil
		}
		fences := 0
		resolver.readFence = func() sessionMCPReadFence {
			fences++
			return sessionMCPReadFence{}
		}
		ctx := resolver.MCPAuthorityReadContext(t.Context())
		for _, workspace := range []string{"good", "broken", "good", "broken"} {
			info := &session.Info{
				ID:          "read",
				Type:        session.SessionTypeUser,
				WorkspaceID: workspace,
				Lineage: &store.SessionLineage{
					PermissionPolicy: store.FreezePermissionPolicy(
						store.SessionPermissionPolicy{MCPServersMode: store.PermissionInherit},
					),
				},
			}
			got, err := resolver.EffectiveMCPAuthority(session.WithMCPAuthoritySession(ctx, info), info.ID)
			if (err != nil) != (workspace == "broken") {
				t.Fatalf("scope=%s err=%v", workspace, err)
			}
			if workspace == "good" && !slices.Equal(got.MCPServers, []string{"live"}) {
				t.Fatalf("authority=%+v", got)
			}
		}
		if calls["good"] != 1 || calls["broken"] != 1 {
			t.Fatalf("scope resolutions=%v", calls)
		}
		if fences != 1 {
			t.Fatalf("policy reads = %d, want one for the listing", fences)
		}
	})

	// Invariant: live MCP authority uses only the current child row and its own admitted scope.
	// Owner: daemon composition; canonical suite: native runtime policy resolver.
	for _, tc := range []struct {
		name     string
		kind     store.LineageKind
		mode     store.PermissionIntent
		stored   []string
		ancestor *[]string
		want     []string
	}{
		{name: "Should let a fork inherit new scope servers without writes [UT-012]", kind: store.LineageKindFork, mode: store.PermissionInherit, want: []string{"linear", "sentry"}},
		{name: "Should let continue inherit new scope servers without writes [UT-012]", kind: store.LineageKindContinue, mode: store.PermissionInherit, want: []string{"linear", "sentry"}},
		{name: "Should restore a removed named server without widening [UT-015]", kind: store.LineageKindSpawn, mode: store.PermissionList, stored: []string{"linear"}, want: []string{"linear"}},
		{name: "Should resolve a child with an archived parent from its own scope [UT-017]", kind: store.LineageKindSpawn, mode: store.PermissionList, stored: []string{"linear", "other"}, ancestor: new([]string{"linear"}), want: []string{"linear"}},
		{name: "Should retain a list ancestor ceiling after parent deletion [UT-103]", kind: store.LineageKindSpawn, mode: store.PermissionInherit, ancestor: new([]string{"linear"}), want: []string{"linear"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cfg := testConfig(t, testHomePaths(t))
			cfg.Tools.Policy.ExternalDefault = "enabled"
			info := &session.Info{
				ID:          "child",
				Type:        session.SessionTypeUser,
				WorkspaceID: "child-scope",
				ProfileID:   store.DefaultProfileID,
				Lineage: &store.SessionLineage{
					Kind:            tc.kind,
					ParentSessionID: "unreadable-parent",
					RootSessionID:   "deleted-root",
					PermissionPolicy: store.FreezePermissionPolicy(store.SessionPermissionPolicy{
						MCPServersMode:     tc.mode,
						ToolsMode:          store.PermissionList,
						MCPServers:         tc.stored,
						AncestorMCPCeiling: tc.ancestor,
					}),
				},
			}
			before, err := json.Marshal(info.Lineage)
			if err != nil {
				t.Fatal(err)
			}
			resolver, err := newNativeToolPolicyResolver(nativeToolPolicyResolverDeps{
				Config:       &cfg,
				ProfileNames: promptSkillsProfileNameResolver{store.DefaultProfileID: "default"},
				Sessions: mcpAuthoritySessionReaderFunc(func(_ context.Context, id string) (*session.Info, error) {
					if id != info.ID {
						t.Fatalf("ancestor read: %s", id)
					}
					return info, nil
				}),
				WorkspaceResolver: nativeToolPolicyWorkspaceResolverFunc(
					func(_ context.Context, workspace, profile string) (workspacepkg.ResolvedAgentConfig, error) {
						if workspace != "child-scope" || profile != "default" {
							t.Fatalf("foreign scope: %s/%s", profile, workspace)
						}
						return workspacepkg.ResolvedAgentConfig{Config: cfg}, nil
					},
				),
			})
			if err != nil {
				t.Fatal(err)
			}
			// The named server is absent until re-added to this scope.
			initial, err := resolver.EffectiveMCPAuthority(t.Context(), info.ID)
			if err != nil || len(initial.MCPServers) != 0 {
				t.Fatalf("absent server authority=%+v err=%v", initial, err)
			}
			cfg.MCPServers = []compozyconfig.MCPServer{
				{Name: "linear", Command: "test"},
				{Name: "sentry", Command: "test"},
			}
			policy, err := resolver.EffectiveMCPAuthority(t.Context(), info.ID)
			if err != nil || !slices.Equal(policy.MCPServers, tc.want) {
				t.Fatalf("authority=%+v err=%v", policy, err)
			}
			after, err := json.Marshal(info.Lineage)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(after, before) {
				t.Fatal("authority evaluation rewrote lineage")
			}
			inputs, err := resolver.Resolve(t.Context(), toolspkg.Scope{SessionID: info.ID})
			if err != nil || !inputs.Session.MCPByServer || !slices.Equal(inputs.Session.MCPServers, tc.want) {
				t.Fatalf("tool gate bypassed authority: %+v, %v", inputs.Session, err)
			}
		})
	}

	// Invariant: listed MCP tool names cannot exceed the session's effective server set.
	// Owner: daemon authority resolution; canonical suite: native runtime policy resolver.
	t.Run("Should bound named MCP tools without rewriting stored intent", func(t *testing.T) {
		t.Parallel()
		cfg := testConfig(t, testHomePaths(t))
		cfg.Tools.Policy.ExternalDefault = "enabled"
		cfg.MCPServers = []compozyconfig.MCPServer{{Name: "linear", Command: "test"}}
		stored := store.SessionPermissionPolicy{
			MCPServersMode: store.PermissionList, MCPServers: []string{"linear"}, ToolsMode: store.PermissionList,
			Tools: []string{"compozy__session_list", "mcp__linear__read", "mcp__sentry__read"},
		}
		resolver, err := newNativeToolPolicyResolver(nativeToolPolicyResolverDeps{Config: &cfg})
		if err != nil {
			t.Fatal(err)
		}
		resolver.scopeTools = func(context.Context, toolspkg.Scope, toolspkg.PolicyInputs) ([]toolspkg.ToolView, error) {
			views := []toolspkg.ToolView{}
			for _, name := range []string{"linear", "sentry"} {
				views = append(views, toolspkg.ToolView{Descriptor: toolspkg.Descriptor{
					ID:     toolspkg.ToolID("mcp__" + name + "__read"),
					Source: toolspkg.SourceRef{Kind: toolspkg.SourceMCP, RawServerName: name},
				}})
			}
			return views, nil
		}
		ctx := session.WithMCPAuthoritySession(t.Context(), &session.Info{
			ID:   "child",
			Type: session.SessionTypeSpawned,
			Lineage: &store.SessionLineage{
				Kind:             store.LineageKindSpawn,
				PermissionPolicy: store.FreezePermissionPolicy(stored),
			},
		})
		got, err := resolver.EffectiveMCPAuthority(ctx, "child")
		if err != nil || !slices.Equal(got.Tools, []string{"compozy__session_list", "mcp__linear__read"}) {
			t.Fatalf("effective tools=%v err=%v", got.Tools, err)
		}
		if len(stored.Tools) != 3 {
			t.Fatal("stored tool intent mutated")
		}
	})

	// Invariant: User scope also reloads its own current profile configuration.
	// Owner: daemon scope resolution; canonical suite: native runtime policy resolver.
	t.Run("Should resolve live User scope rather than a boot snapshot", func(t *testing.T) {
		t.Parallel()
		cfg := testConfig(t, testHomePaths(t))
		cfg.Tools.Policy.ExternalDefault = "enabled"
		live := cfg
		live.MCPServers = []compozyconfig.MCPServer{{Name: "new-server", Command: "test"}}
		resolver, err := newNativeToolPolicyResolver(nativeToolPolicyResolverDeps{
			Config:       &cfg,
			ProfileNames: promptSkillsProfileNameResolver{store.DefaultProfileID: "default"},
			WorkspaceResolver: nativeToolPolicyWorkspaceResolverFunc(
				func(_ context.Context, workspace, profile string) (workspacepkg.ResolvedAgentConfig, error) {
					if workspace != workspaceaccess.UserSelector || profile != "default" {
						t.Fatalf("foreign scope %s/%s", profile, workspace)
					}
					return workspacepkg.ResolvedAgentConfig{Config: live}, nil
				},
			),
		})
		if err != nil {
			t.Fatal(err)
		}
		ctx := session.WithMCPAuthoritySession(t.Context(), &session.Info{
			ID:        "user",
			ProfileID: store.DefaultProfileID,
			Type:      session.SessionTypeUser,
			Lineage: &store.SessionLineage{
				PermissionPolicy: store.FreezePermissionPolicy(
					store.SessionPermissionPolicy{MCPServersMode: store.PermissionInherit},
				),
			},
		})
		got, err := resolver.EffectiveMCPAuthority(ctx, "user")
		if err != nil || !slices.Equal(got.MCPServers, []string{"new-server"}) {
			t.Fatalf("User authority=%+v err=%v", got, err)
		}
	})

	// Invariant: only inherited tools gain newly admitted extension tools, independent of ancestors.
	// Owner: effective tool authority; canonical suite: native runtime policy resolver (UT-106/108).
	t.Run("Should propagate extension intent to children and legacy instances [UT-106]", func(t *testing.T) {
		t.Parallel()
		cfg := testConfig(t, testHomePaths(t))
		cfg.Tools.Policy.ExternalDefault = "enabled"
		cfg.Permissions.Mode = compozyconfig.PermissionModeApproveAll
		id := toolspkg.ToolID("extension__demo__new_tool")
		descriptor := toolspkg.Descriptor{
			ID: id,
			Backend: toolspkg.BackendRef{
				Kind:        toolspkg.BackendExtensionHost,
				ExtensionID: "demo",
				Handler:     "new_tool",
			},
			InputSchema: json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`),
			Source:      toolspkg.SourceRef{Kind: toolspkg.SourceExtension, Owner: "demo"},
			Visibility:  toolspkg.VisibilityModel,
			ReadOnly:    true,
			Risk:        toolspkg.RiskRead,
		}
		for _, tc := range []struct {
			name    string
			policy  store.SessionPermissionPolicy
			allowed bool
		}{
			{"child", store.SessionPermissionPolicy{ToolsMode: store.PermissionInherit, MCPServersMode: store.PermissionInherit}, true},
			{"legacy depth zero instance", store.DecodeInstanceCeilingIntent(store.SessionPermissionPolicy{}, 0), true},
			{"narrowed grandchild with deleted parent [UT-108]", store.SessionPermissionPolicy{ToolsMode: store.PermissionList, MCPServersMode: store.PermissionInherit, Tools: []string{"compozy__session_list", "compozy__session_spawn"}}, false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				info := &session.Info{
					ID:   "child",
					Type: session.SessionTypeSpawned,
					Lineage: &store.SessionLineage{
						Kind:             store.LineageKindSpawn,
						ParentSessionID:  "deleted",
						PermissionPolicy: store.FreezePermissionPolicy(tc.policy),
					},
				}
				resolver, err := newNativeToolPolicyResolver(
					nativeToolPolicyResolverDeps{Config: &cfg, Sessions: &nativeToolPolicySessionStub{info: info}},
				)
				if err != nil {
					t.Fatal(err)
				}
				enabled := false
				resolver.scopeTools = func(_ context.Context, scope toolspkg.Scope, _ toolspkg.PolicyInputs) ([]toolspkg.ToolView, error) {
					if scope.SessionID != "" {
						t.Fatal("scope tool enumeration included child restriction")
					}
					if !enabled {
						return nil, nil
					}
					return []toolspkg.ToolView{
						{
							Descriptor: descriptor,
							Decision:   toolspkg.EffectiveToolDecision{SourcePolicyResult: "allowed"},
						},
					}, nil
				}
				before, err := resolver.EffectiveMCPAuthority(t.Context(), "child")
				if err != nil || slices.Contains(before.Tools, id.String()) {
					t.Fatalf("unpublished tool: %+v, %v", before, err)
				}
				enabled = true
				policy, err := resolver.EffectiveMCPAuthority(t.Context(), "child")
				if err != nil || slices.Contains(policy.Tools, id.String()) != tc.allowed {
					t.Fatalf("inherited tools=%+v, %v", policy, err)
				}
				inputs, err := resolver.Resolve(t.Context(), toolspkg.Scope{SessionID: "child"})
				if err != nil {
					t.Fatal(err)
				}
				evaluator, err := toolspkg.NewEffectivePolicyEvaluator(
					inputs,
					toolspkg.ToolsetCatalog{},
					[]toolspkg.ToolID{id},
				)
				if err != nil {
					t.Fatal(err)
				}
				decision, err := evaluator.Evaluate(t.Context(), toolspkg.Scope{}, descriptor)
				if err != nil || decision.Callable != tc.allowed {
					t.Fatalf("extension decision=%+v, %v", decision, err)
				}
			})
		}
	})

	// Invariant: resource-backed grant names refresh independently of allocated runtime tool names.
	// Owner: daemon policy inputs; canonical suite: native runtime policy resolver.
	t.Run("Should refresh logical MCP grant names from the current catalog", func(t *testing.T) {
		t.Parallel()
		cfg := testConfig(t, testHomePaths(t))
		cfg.Tools.Policy.ExternalDefault = "enabled"
		catalog := newResourceCatalog(cloneDaemonMCPServer)
		state := &bootState{
			mcpDigestKeys:    vault.NewMCPDigestKeyProvider(t.TempDir()),
			cfg:              cfg,
			mcpServerCatalog: catalog,
		}
		resolver, err := newNativeToolPolicyResolverForBoot(state)
		if err != nil {
			t.Fatal(err)
		}
		id := toolspkg.ToolID("mcp__github_github__search")
		descriptor := toolspkg.Descriptor{
			ID: id, Description: "Search",
			Backend: toolspkg.BackendRef{Kind: toolspkg.BackendMCP, MCPServer: "github.github", MCPTool: "search"},
			Source: toolspkg.SourceRef{Kind: toolspkg.SourceMCP, Owner: "github_github", ResourceID: "extension",
				RawServerName: "github.github", RawToolName: "search"},
			InputSchema: json.RawMessage(`{"type":"object"}`), Visibility: toolspkg.VisibilityModel,
			Risk: toolspkg.RiskRead, ReadOnly: true,
		}
		for index, name := range []string{"github", "renamed"} {
			catalog.Replace(int64(index+1), []resources.Record[compozyconfig.MCPServer]{{
				ID: "extension", Scope: resources.ResourceScope{Kind: resources.ResourceScopeKindUser},
				Spec: compozyconfig.MCPServer{Name: name, RuntimeName: "github.github", Command: "test-mcp"},
			}})
			inputs, err := resolver.Resolve(t.Context(), toolspkg.Scope{Operator: true})
			if err != nil {
				t.Fatal(err)
			}
			inputs.Session = toolspkg.SessionToolPolicy{
				Enforced:   true,
				Tools:      []toolspkg.ToolID{id},
				MCPServers: []string{"github"},
			}
			evaluator, err := toolspkg.NewEffectivePolicyEvaluator(
				inputs,
				toolspkg.ToolsetCatalog{},
				[]toolspkg.ToolID{id},
			)
			if err != nil {
				t.Fatal(err)
			}
			decision, err := evaluator.Evaluate(t.Context(), toolspkg.Scope{}, descriptor)
			if err != nil || decision.Callable != (name == "github") {
				t.Fatalf("logical name %s: %+v, %v", name, decision, err)
			}
		}
	})

	for _, tc := range []struct {
		name        string
		profileID   string
		profileName string
		unavailable bool
	}{
		{name: "Should apply policy for an agent in the default session profile", profileID: store.DefaultProfileID, profileName: "default"},
		{name: "Should apply policy for an agent in a named session profile", profileID: "profile-marketing", profileName: "marketing"},
		{name: "Should reject an agent absent from the session profile", profileID: "profile-sales", profileName: "sales", unavailable: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cfg := testConfig(t, testHomePaths(t))
			workspaces := nativeToolPolicyWorkspaceResolverFunc(func(
				ctx context.Context,
				ref, profileName string,
			) (workspacepkg.ResolvedAgentConfig, error) {
				if err := ctx.Err(); err != nil {
					return workspacepkg.ResolvedAgentConfig{}, err
				}
				if ref != "ws-profile" || profileName != tc.profileName {
					return workspacepkg.ResolvedAgentConfig{}, workspacepkg.ErrWorkspaceNotFound
				}
				if tc.unavailable {
					return workspacepkg.ResolvedAgentConfig{Config: cfg}, nil
				}
				return workspacepkg.ResolvedAgentConfig{Config: cfg, Agents: []compozyconfig.AgentDef{{
					Name: "profile-agent", Provider: "opencode", Prompt: "Work.", Permissions: "deny-all",
				}}}, nil
			})
			resolver, err := newNativeToolPolicyResolver(nativeToolPolicyResolverDeps{
				Config: &cfg, WorkspaceResolver: workspaces,
				ProfileNames: promptSkillsProfileNameResolver{tc.profileID: tc.profileName},
				Sessions: &nativeToolPolicySessionStub{info: &session.Info{
					ID: "sess-profile", ProfileID: tc.profileID,
					WorkspaceID: "ws-profile", AgentName: "profile-agent",
				}},
			})
			if err != nil {
				t.Fatal(err)
			}
			inputs, err := resolver.Resolve(t.Context(), toolspkg.Scope{SessionID: "sess-profile"})
			if tc.unavailable {
				if !errors.Is(err, workspacepkg.ErrAgentNotAvailable) {
					t.Fatalf("Resolve(other profile agent) error = %v, want unavailable", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("Resolve(profile agent) error = %v", err)
			}
			if inputs.SystemPermissionMode != toolspkg.PermissionModeDenyAll {
				t.Fatalf("permission mode = %q, want profile agent deny-all", inputs.SystemPermissionMode)
			}
		})
	}

	t.Run("Should propagate narrow workspace resolution errors", func(t *testing.T) {
		t.Parallel()

		cfg := testConfig(t, testHomePaths(t))
		want := errors.New("narrow workspace resolution failed")
		resolver, err := newNativeToolPolicyResolver(nativeToolPolicyResolverDeps{
			Config: &cfg,
			WorkspaceResolver: nativeToolPolicyWorkspaceResolverFunc(func(
				context.Context,
				string,
				string,
			) (workspacepkg.ResolvedAgentConfig, error) {
				return workspacepkg.ResolvedAgentConfig{}, want
			}),
		})
		if err != nil {
			t.Fatalf("newNativeToolPolicyResolver() error = %v", err)
		}
		_, err = resolver.Resolve(t.Context(), toolspkg.Scope{WorkspaceID: "ws-error"})
		if !errors.Is(err, want) {
			t.Fatalf("Resolve(narrow workspace error) error = %v, want %v", err, want)
		}
	})

	t.Run("Should resolve full default projection and scoped runtime policy inputs", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		homePaths := testHomePaths(t)
		cfg := testConfig(t, homePaths)
		sessions := &nativeToolPolicySessionStub{
			info: &session.Info{
				ID:        "sess-1",
				ProfileID: store.DefaultProfileID,
				AgentName: "coder",
				State:     session.StateActive,
				Lineage:   nativeRootToolLineage(),
			},
		}
		agents := &nativeToolPolicyAgentResolverStub{
			agent: compozyconfig.AgentDef{
				Name:     "coder",
				Provider: "opencode",
				Prompt:   "Use the available tools to help the user.",
			},
		}
		resolver, err := newNativeToolPolicyResolver(nativeToolPolicyResolverDeps{
			Config:            &cfg,
			Sessions:          sessions,
			AgentResolver:     agents,
			ApprovalAvailable: true,
		})
		if err != nil {
			t.Fatalf("newNativeToolPolicyResolver() error = %v", err)
		}
		registry := newDaemonNativeRegistryWithPolicyResolver(t, &daemonNativeToolsDeps{
			Sessions: nativeTestSessionManager(""),
			Skills:   newLoadedNativeSkillRegistry(t),
			Loops:    func() core.LoopService { return &nativeLoopServiceStub{} },
		}, resolver)
		scope := toolspkg.Scope{SessionID: "sess-1"}

		views, err := registry.SessionProjection(ctx, scope)
		if err != nil {
			t.Fatalf("SessionProjection(full default) error = %v", err)
		}
		requireNativeViewContains(t, views, toolspkg.ToolIDToolList)
		requireNativeViewContains(t, views, toolspkg.ToolIDToolInfo)
		requireNativeViewContains(t, views, toolspkg.ToolIDSkillView)
		requireNativeViewContains(t, views, toolspkg.ToolIDLoopStatus)

		_, err = registry.Call(ctx, scope, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDToolInfo,
			Input:  json.RawMessage(`{"tool_id":"compozy__tool_list"}`),
		})
		if err != nil {
			t.Fatalf("Registry.Call(tool_info full default) error = %v", err)
		}

		agents.agent.Toolsets = []string{toolspkg.ToolsetIDLoops.String()}
		views, err = registry.SessionProjection(ctx, scope)
		if err != nil {
			t.Fatalf("SessionProjection(agent narrowed to loops) error = %v", err)
		}
		requireNativeViewContains(t, views, toolspkg.ToolIDLoopStatus)
		requireNativeViewExcludes(t, views, toolspkg.ToolIDToolInfo)
		_, err = registry.Call(ctx, scope, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDToolInfo,
			Input:  json.RawMessage(`{"tool_id":"compozy__tool_list"}`),
		})
		requireToolReason(t, err, toolspkg.ErrToolDenied, toolspkg.ReasonPolicyDenied)

		agents.agent.Toolsets = nil
		sessions.info.Type = session.SessionTypeSpawned
		sessions.info.Lineage = &store.SessionLineage{
			ParentSessionID: "parent-1",
			RootSessionID:   "root-1",
			SpawnDepth:      1,
			PermissionPolicy: store.FreezePermissionPolicy(store.SessionPermissionPolicy{
				Tools: []string{toolspkg.ToolIDToolInfo.String()},
			}),
		}
		views, err = registry.SessionProjection(ctx, scope)
		if err != nil {
			t.Fatalf("SessionProjection(session lineage) error = %v", err)
		}
		requireNativeViewContains(t, views, toolspkg.ToolIDToolInfo)
		requireNativeViewExcludes(t, views, toolspkg.ToolIDToolList)
		_, err = registry.Call(ctx, scope, toolspkg.CallRequest{ToolID: toolspkg.ToolIDToolList})
		requireToolReason(t, err, toolspkg.ErrToolDenied, toolspkg.ReasonSessionDenied)
	})

	t.Run("Should decide native tools at the session's effective level", func(t *testing.T) {
		t.Parallel()
		// #1200: an undeclared always-on agent runs at approve-edits; its native tools
		// must not fall back to the global approve-all while the provider gate defers.
		cfg := testConfig(t, testHomePaths(t))
		cfg.Permissions.Mode = compozyconfig.PermissionModeApproveAll
		for _, tc := range []struct {
			name        string
			sessionType session.Type
			effective   string
			agentErr    error
			want        toolspkg.PermissionMode
		}{
			{
				name: "Should use the always-on default level", sessionType: session.SessionTypeUser,
				effective: string(compozyconfig.PermissionModeApproveEdits), want: toolspkg.PermissionModeApproveEdits,
			},
			{
				name: "Should keep the configured mode without an effective level", sessionType: session.SessionTypeUser,
				want: toolspkg.PermissionModeApproveAll,
			},
			{
				name: "Should use a narrowed delegated level", sessionType: session.SessionTypeSpawned,
				effective: string(compozyconfig.PermissionModeApproveReads), want: toolspkg.PermissionModeApproveReads,
			},
			{
				name: "Should use the effective level when the lineage agent is unavailable", sessionType: session.SessionTypeSpawned,
				effective: string(compozyconfig.PermissionModeApproveReads), agentErr: workspacepkg.ErrAgentNotAvailable,
				want: toolspkg.PermissionModeApproveReads,
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				info := &session.Info{
					ID: "sess-level", ProfileID: store.DefaultProfileID, AgentName: "orchestrator",
					State: session.StateActive, Type: tc.sessionType, EffectivePermissions: tc.effective,
				}
				if tc.sessionType == session.SessionTypeSpawned {
					info.Lineage = &store.SessionLineage{
						ParentSessionID: "parent-1",
						RootSessionID:   "root-1",
						SpawnDepth:      1,
						PermissionPolicy: store.FreezePermissionPolicy(
							store.SessionPermissionPolicy{Tools: []string{"compozy__session_create"}},
						),
					}
				}
				resolver, err := newNativeToolPolicyResolver(nativeToolPolicyResolverDeps{
					Config:   &cfg,
					Sessions: &nativeToolPolicySessionStub{info: info},
					AgentResolver: &nativeToolPolicyAgentResolverStub{err: tc.agentErr, agent: compozyconfig.AgentDef{
						Name: "orchestrator", Provider: "opencode", Prompt: "Coordinate.", Kind: "always_on",
					}},
					ApprovalAvailable: true,
				})
				if err != nil {
					t.Fatal(err)
				}
				inputs, err := resolver.Resolve(t.Context(), toolspkg.Scope{SessionID: "sess-level"})
				if err != nil {
					t.Fatal(err)
				}
				if inputs.SystemPermissionMode != tc.want {
					t.Fatalf("mode = %q, want %q", inputs.SystemPermissionMode, tc.want)
				}
				if tc.want != toolspkg.PermissionModeApproveReads {
					return
				}
				// The lineage-allowed coordination mutation asks below approve-edits.
				for _, descriptor := range builtintools.NativeDescriptors() {
					if descriptor.ID != toolspkg.ToolIDSessionCreate {
						continue
					}
					evaluator, err := toolspkg.NewEffectivePolicyEvaluator(
						inputs, toolspkg.ToolsetCatalog{}, []toolspkg.ToolID{descriptor.ID},
					)
					if err != nil {
						t.Fatal(err)
					}
					decision, err := evaluator.Evaluate(
						t.Context(),
						toolspkg.Scope{SessionID: "sess-level"},
						descriptor,
					)
					if err != nil {
						t.Fatal(err)
					}
					if !decision.ApprovalRequired {
						t.Fatalf("session_create decision = %+v, want approval at approve-reads", decision)
					}
				}
			})
		}
	})

	t.Run("Should not decide a request from an agent shell above the level of its session", func(t *testing.T) {
		t.Parallel()
		cfg := testConfig(t, testHomePaths(t))
		cfg.Permissions.Mode = compozyconfig.PermissionModeApproveAll
		for _, tc := range []struct {
			name  string
			scope toolspkg.Scope
			want  toolspkg.PermissionMode
		}{
			{
				name: "Should lower a call that names no session", scope: toolspkg.Scope{ShellSessionID: "sess-reads"},
				want: toolspkg.PermissionModeApproveReads,
			},
			{
				name:  "Should lower a call that names another session",
				scope: toolspkg.Scope{ShellSessionID: "sess-reads", SessionID: "sess-all"},
				want:  toolspkg.PermissionModeApproveReads,
			},
			{
				name:  "Should never raise the level of the named session",
				scope: toolspkg.Scope{ShellSessionID: "sess-all", SessionID: "sess-reads"},
				want:  toolspkg.PermissionModeApproveReads,
			},
			{
				name:  "Should keep the global level for a session that does not exist",
				scope: toolspkg.Scope{ShellSessionID: "sess-gone"}, want: toolspkg.PermissionModeApproveAll,
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				info := func(id string, level compozyconfig.PermissionMode) *session.Info {
					return &session.Info{
						ID: id, ProfileID: store.DefaultProfileID, AgentName: "coder", State: session.StateActive,
						Type: session.SessionTypeUser, EffectivePermissions: string(level),
					}
				}
				resolver, err := newNativeToolPolicyResolver(nativeToolPolicyResolverDeps{
					Config: &cfg,
					Sessions: &fakeSessionManager{infos: []*session.Info{
						info("sess-reads", compozyconfig.PermissionModeApproveReads),
						info("sess-all", compozyconfig.PermissionModeApproveAll),
					}},
					AgentResolver: &nativeToolPolicyAgentResolverStub{agent: compozyconfig.AgentDef{
						Name: "coder", Provider: "opencode", Prompt: "Write code.",
					}},
				})
				if err != nil {
					t.Fatal(err)
				}
				tc.scope.Operator, tc.scope.AgentShell = true, true
				inputs, err := resolver.Resolve(t.Context(), tc.scope)
				if err != nil {
					t.Fatal(err)
				}
				if inputs.SystemPermissionMode != tc.want {
					t.Fatalf("mode = %q, want %q", inputs.SystemPermissionMode, tc.want)
				}
			})
		}
	})

	t.Run("Should resolve daemon policy without treating its audit label as an authored agent", func(t *testing.T) {
		t.Parallel()

		globalConfig := testConfig(t, testHomePaths(t))
		globalConfig.Permissions.Mode = compozyconfig.PermissionModeDenyAll
		workspaceConfig := globalConfig
		workspaceConfig.Permissions.Mode = compozyconfig.PermissionModeApproveAll
		workspaceConfig.Tools.Policy.ExternalDefault = compozyconfig.ToolsExternalDefaultAsk
		workspaces := nativeToolPolicyWorkspaceResolverFunc(func(
			ctx context.Context,
			ref string,
			_ string,
		) (workspacepkg.ResolvedAgentConfig, error) {
			if err := ctx.Err(); err != nil {
				return workspacepkg.ResolvedAgentConfig{}, err
			}
			if ref != "ws-effect" {
				return workspacepkg.ResolvedAgentConfig{}, workspacepkg.ErrWorkspaceNotFound
			}
			return workspacepkg.ResolvedAgentConfig{
				ID: "ws-effect", RootDir: t.TempDir(),
				WorkspaceID: "ws-effect",
				Config:      workspaceConfig,
			}, nil
		})
		agents := &nativeToolPolicyAgentResolverStub{
			agent: compozyconfig.AgentDef{Name: "authored-agent", Provider: "opencode", Prompt: "Work."},
		}
		resolver, err := newNativeToolPolicyResolver(nativeToolPolicyResolverDeps{
			Config:            &globalConfig,
			WorkspaceResolver: workspaces,
			AgentResolver:     agents,
			ApprovalAvailable: true,
		})
		if err != nil {
			t.Fatalf("newNativeToolPolicyResolver() error = %v", err)
		}

		inputs, err := resolver.Resolve(t.Context(), toolspkg.Scope{
			WorkspaceID: "ws-effect",
			AgentName:   loopEffectActorName,
			ActorKind:   string(workspaceaccess.ActorDaemon),
		})
		if err != nil {
			t.Fatalf("Resolve(daemon policy) error = %v", err)
		}
		if inputs.SystemPermissionMode != toolspkg.PermissionModeApproveAll ||
			inputs.ExternalDefault != toolspkg.ExternalDefaultAsk ||
			!inputs.ApprovalAvailable {
			t.Fatalf("Resolve(daemon policy) inputs = %#v, want workspace policy and approvals", inputs)
		}
		if len(agents.calls) != 0 {
			t.Fatalf("ResolveAgent calls = %#v, want no authored-agent lookup for daemon audit label", agents.calls)
		}
	})

	t.Run("Should reject an unknown audit label for non-daemon callers", func(t *testing.T) {
		t.Parallel()

		cfg := testConfig(t, testHomePaths(t))
		agents := &nativeToolPolicyAgentResolverStub{
			agent: compozyconfig.AgentDef{Name: "authored-agent", Provider: "opencode", Prompt: "Work."},
		}
		resolver, err := newNativeToolPolicyResolver(nativeToolPolicyResolverDeps{
			Config:        &cfg,
			AgentResolver: agents,
		})
		if err != nil {
			t.Fatalf("newNativeToolPolicyResolver() error = %v", err)
		}

		_, err = resolver.Resolve(t.Context(), toolspkg.Scope{
			AgentName: loopEffectActorName,
			ActorKind: string(workspaceaccess.ActorAgentSession),
		})
		if !errors.Is(err, workspacepkg.ErrAgentNotAvailable) {
			t.Fatalf("Resolve(non-daemon unknown agent) error = %v, want ErrAgentNotAvailable", err)
		}
		if !slices.Equal(agents.calls, []string{loopEffectActorName}) {
			t.Fatalf("ResolveAgent calls = %#v, want one lookup for non-daemon caller", agents.calls)
		}
	})

	t.Run("Should trust only development extensions linked to the registered runtime workspace", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		deps, extensionRegistry, _, _ := newNativeExtensionToolDeps(t)
		cfg := testConfig(t, deps.HomePaths)
		const (
			workspaceRegistration = "workspace-registration"
			workspaceIdentity     = "01KYPDEVWORKSPACEIDENTITY01"
			foreignIdentity       = "01KYPFOREIGNIDENTITY00001"
		)
		for _, link := range []extensionpkg.DevLinkRequest{
			{
				Name: "workspace-tool", WorkspaceID: workspaceRegistration,
				OriginPath: t.TempDir(), GenerationHash: strings.Repeat("a", 64),
			},
			{
				Name: "foreign-tool", WorkspaceID: foreignIdentity,
				OriginPath: t.TempDir(), GenerationHash: strings.Repeat("b", 64),
			},
		} {
			if _, err := extensionRegistry.LinkDev(link); err != nil {
				t.Fatalf("LinkDev(%s) error = %v", link.Name, err)
			}
		}
		workspaceRoot := t.TempDir()
		workspaceResolver := nativeToolPolicyWorkspaceResolverFunc(func(
			ctx context.Context,
			ref string,
			_ string,
		) (workspacepkg.ResolvedAgentConfig, error) {
			if err := ctx.Err(); err != nil {
				return workspacepkg.ResolvedAgentConfig{}, err
			}
			if strings.TrimSpace(ref) != workspaceRegistration {
				return workspacepkg.ResolvedAgentConfig{}, workspacepkg.ErrWorkspaceNotFound
			}
			return workspacepkg.ResolvedAgentConfig{
				ID: workspaceRegistration, RootDir: workspaceRoot,
				WorkspaceID: workspaceIdentity,
			}, nil
		})
		resolver, err := newNativeToolPolicyResolver(nativeToolPolicyResolverDeps{
			Config:            &cfg,
			WorkspaceResolver: workspaceResolver,
			ExtensionRegistry: extensionRegistry,
			ApprovalAvailable: true,
		})
		if err != nil {
			t.Fatalf("newNativeToolPolicyResolver() error = %v", err)
		}
		inputs, err := resolver.Resolve(ctx, toolspkg.Scope{WorkspaceID: workspaceRegistration})
		if err != nil {
			t.Fatalf("Resolve() error = %v", err)
		}
		workspaceGrant := toolspkg.SourceGrant{Kind: toolspkg.SourceExtension, Owner: "workspace-tool"}
		foreignGrant := toolspkg.SourceGrant{Kind: toolspkg.SourceExtension, Owner: "foreign-tool"}
		if !sourceGrantExists(inputs.TrustedSources, workspaceGrant) ||
			!sourceGrantExists(inputs.AllowSources, workspaceGrant) {
			t.Fatalf("workspace policy inputs = %#v, want trusted and allowed grant %#v", inputs, workspaceGrant)
		}
		if sourceGrantExists(inputs.TrustedSources, foreignGrant) ||
			sourceGrantExists(inputs.AllowSources, foreignGrant) {
			t.Fatalf("workspace policy inputs = %#v, want no foreign grant %#v", inputs, foreignGrant)
		}
	})

	t.Run("Should return diagnostic status for tools denied by explicit agent policy", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		homePaths := testHomePaths(t)
		cfg := testConfig(t, homePaths)
		sessions := &nativeToolPolicySessionStub{
			info: &session.Info{
				ID:        "sess-catalog",
				ProfileID: store.DefaultProfileID,
				AgentName: "catalog-only",
				State:     session.StateActive,
				Lineage:   nativeRootToolLineage(),
			},
		}
		agents := &nativeToolPolicyAgentResolverStub{
			agent: compozyconfig.AgentDef{
				Name:     "catalog-only",
				Provider: "opencode",
				Prompt:   "Inspect the tool catalog.",
				Toolsets: []string{toolspkg.ToolsetIDCatalog.String()},
			},
		}
		resolver, err := newNativeToolPolicyResolver(nativeToolPolicyResolverDeps{
			Config:            &cfg,
			Sessions:          sessions,
			AgentResolver:     agents,
			ApprovalAvailable: true,
		})
		if err != nil {
			t.Fatalf("newNativeToolPolicyResolver() error = %v", err)
		}
		registry := newDaemonNativeRegistryWithPolicyResolver(t, &daemonNativeToolsDeps{
			Sessions: nativeTestSessionManager(""),
			Skills:   newLoadedNativeSkillRegistry(t),
			Loops:    func() core.LoopService { return &nativeLoopServiceStub{} },
		}, resolver)
		scope := toolspkg.Scope{SessionID: "sess-catalog"}

		views, err := registry.SessionProjection(ctx, scope)
		if err != nil {
			t.Fatalf("SessionProjection(catalog-only) error = %v", err)
		}
		requireNativeViewContains(t, views, toolspkg.ToolIDToolSearch)
		requireNativeViewContains(t, views, toolspkg.ToolIDToolInfo)
		requireNativeViewExcludes(t, views, toolspkg.ToolIDLoopDelete)

		searchResult, err := registry.Call(ctx, scope, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDToolSearch,
			Input:  json.RawMessage(`{"query":"loop delete"}`),
		})
		if err != nil {
			t.Fatalf("Registry.Call(tool_search diagnostic) error = %v", err)
		}
		requireNativeStructuredContains(t, searchResult, []byte(`"compozy__loop_delete"`))
		requireNativeStructuredContains(t, searchResult, []byte(`"callable":false`))
		requireNativeStructuredContains(t, searchResult, []byte(`"policy_denied"`))

		infoResult, err := registry.Call(ctx, scope, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDToolInfo,
			Input:  json.RawMessage(`{"tool_id":"compozy__loop_delete"}`),
		})
		if err != nil {
			t.Fatalf("Registry.Call(tool_info diagnostic) error = %v", err)
		}
		requireNativeStructuredContains(t, infoResult, []byte(`"compozy__loop_delete"`))
		requireNativeStructuredContains(t, infoResult, []byte(`"callable":false`))
		requireNativeStructuredContains(t, infoResult, []byte(`"policy_denied"`))
	})

	t.Run(
		"Should bind coordinator-safe native tools to the caller session and workspace policy",
		func(t *testing.T) {
			t.Parallel()

			ctx := t.Context()
			homePaths := testHomePaths(t)
			cfg := testConfig(t, homePaths)
			root := t.TempDir()

			statusCalls := make([]string, 0, 8)
			type eventRead struct {
				sessionID string
				query     store.EventQuery
			}
			eventCalls := make([]eventRead, 0, 2)
			historyCalls := make([]string, 0, 1)
			sessions := &apitest.StubSessionManager{
				StatusFn: func(ctx context.Context, id string) (*session.Info, error) {
					if err := ctx.Err(); err != nil {
						return nil, err
					}
					statusCalls = append(statusCalls, id)
					switch strings.TrimSpace(id) {
					case "sess-coord":
						return &session.Info{
							ID:          "sess-coord",
							ProfileID:   store.DefaultProfileID,
							AgentName:   "coordinator",
							Type:        session.SessionTypeCoordinator,
							State:       session.StateActive,
							WorkspaceID: "ws-coord",

							Lineage: &store.SessionLineage{
								ParentSessionID: "sess-root",
								RootSessionID:   "sess-root",
								SpawnDepth:      1,
								PermissionPolicy: store.FreezePermissionPolicy(store.SessionPermissionPolicy{
									Tools: []string{
										toolspkg.ToolIDSessionDescribe.String(),
									},
								}),
							},
						}, nil
					case "sess-foreign":
						return &session.Info{
							ID:          "sess-foreign",
							ProfileID:   store.DefaultProfileID,
							AgentName:   "worker",
							State:       session.StateActive,
							WorkspaceID: "ws-foreign",
						}, nil
					default:
						return nil, session.ErrSessionNotFound
					}
				},
				EventsFn: func(ctx context.Context, id string, query store.EventQuery) ([]store.SessionEvent, error) {
					if err := ctx.Err(); err != nil {
						return nil, err
					}
					eventCalls = append(eventCalls, eventRead{sessionID: id, query: query})
					return nil, nil
				},
				HistoryFn: func(ctx context.Context, id string, _ store.EventQuery) ([]store.TurnHistory, error) {
					if err := ctx.Err(); err != nil {
						return nil, err
					}
					historyCalls = append(historyCalls, id)
					return nil, nil
				},
			}
			workspaces := apitest.StubWorkspaceService{
				ResolveFn: func(ctx context.Context, ref string) (workspacepkg.ResolvedWorkspace, error) {
					if err := ctx.Err(); err != nil {
						return workspacepkg.ResolvedWorkspace{}, err
					}
					workspaceID := strings.TrimSpace(ref)
					if workspaceID == "" {
						return workspacepkg.ResolvedWorkspace{}, workspacepkg.ErrWorkspaceNotFound
					}
					return workspacepkg.ResolvedWorkspace{
						ID:          workspaceID,
						RootDir:     root,
						Name:        workspaceID,
						WorkspaceID: workspaceID,
						Config:      cfg,
					}, nil
				},
			}
			policyWorkspaces := nativeToolPolicyWorkspaceResolverFunc(func(
				ctx context.Context,
				ref string,
				profileName string,
			) (workspacepkg.ResolvedAgentConfig, error) {
				resolved, err := workspaces.Resolve(ctx, ref)
				if err != nil {
					return workspacepkg.ResolvedAgentConfig{}, err
				}
				return workspacepkg.ResolvedAgentConfig{
					Workspace:   resolved.Workspace,
					WorkspaceID: resolved.WorkspaceID,
					ProfileName: profileName,
					Config:      resolved.Config,
				}, nil
			})
			resolver, err := newNativeToolPolicyResolver(nativeToolPolicyResolverDeps{
				Config:            &cfg,
				Sessions:          sessions,
				WorkspaceResolver: policyWorkspaces,
				ApprovalAvailable: true,
			})
			if err != nil {
				t.Fatalf("newNativeToolPolicyResolver() error = %v", err)
			}
			registry := newDaemonNativeRegistryWithPolicyResolverAndWorkspaceAccess(
				t,
				&daemonNativeToolsDeps{

					Sessions:   sessions,
					Workspaces: workspaces,
				},
				resolver,
				&recordingNativeWorkspaceAccessPolicy{
					decision: workspaceaccess.Decision{
						Allowed: true,
						Source:  workspaceaccess.SourcePermissionMode,
					},
				},
			)
			scope := toolspkg.Scope{SessionID: "sess-coord"}

			describeResult, err := registry.Call(ctx, scope, toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSessionDescribe,
				Input:  json.RawMessage(`{"workspace":"ws-foreign","session_id":"sess-foreign"}`),
			})
			if err != nil {
				t.Fatalf("Registry.Call(session_describe) error = %v", err)
			}
			requireNativeStructuredContains(t, describeResult, []byte(`"id":"sess-coord"`))
			expectedReads := []eventRead{
				{
					sessionID: "sess-coord",
					query: store.EventQuery{
						Limit: nativeSessionEventsDefaultLimit + 1, Archive: store.EventArchiveUnarchived,
					},
				},
				{
					sessionID: "sess-coord",
					query: store.EventQuery{
						Limit: nativeSessionEventsDefaultLimit, Archive: store.EventArchiveUnarchived,
					},
				},
			}
			if !reflect.DeepEqual(eventCalls, expectedReads) {
				t.Fatalf(
					"Sessions.Events calls = %#v, want exact caller-bound page reads %#v",
					eventCalls,
					expectedReads,
				)
			}
			if len(historyCalls) != 0 {
				t.Fatalf("Sessions.History calls = %#v, want no legacy history reads", historyCalls)
			}
			requireNativeStructuredContains(t, describeResult, []byte(`"events_page":{"limit":50,"has_more":false}`))
			requireNativeStructuredContains(t, describeResult, []byte(`"history_page":{"limit":10,"has_more":false}`))

			if slices.Contains(statusCalls, "sess-foreign") {
				t.Fatalf("Sessions.Status calls = %#v, want caller session only", statusCalls)
			}
		},
	)

	t.Run("Should reject retired toolsets and retain exact agent and lineage restrictions", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		homePaths := testHomePaths(t)
		cfg := testConfig(t, homePaths)
		sessions := &nativeToolPolicySessionStub{
			info: &session.Info{
				ID:        "sess-root",
				AgentName: "coder",
				State:     session.StateActive,
				Lineage:   nativeRootToolLineage(),
			},
		}
		agents := &nativeToolPolicyAgentResolverStub{
			agent: compozyconfig.AgentDef{
				Name:        "coder",
				Provider:    "opencode",
				Prompt:      "Use session tools deliberately.",
				Permissions: string(compozyconfig.PermissionModeApproveAll),
				Toolsets:    []string{toolspkg.ToolsetIDSessions.String(), "compozy__memory"},
				Tools:       []string{"compozy__memory_note"},
			},
		}
		resolver, err := newNativeToolPolicyResolver(nativeToolPolicyResolverDeps{
			Config:            &cfg,
			Sessions:          sessions,
			AgentResolver:     agents,
			ApprovalAvailable: true,
		})
		if err != nil {
			t.Fatalf("newNativeToolPolicyResolver() error = %v", err)
		}
		registry := newDaemonNativeRegistryWithPolicyResolver(t, &daemonNativeToolsDeps{
			Sessions: nativeTestSessionManager(""),
		}, resolver)
		rootScope := toolspkg.Scope{SessionID: "sess-root"}

		if _, err := registry.SessionProjection(ctx, rootScope); err == nil ||
			!strings.Contains(err.Error(), `unknown toolset "compozy__memory"`) {
			t.Fatalf("retired toolset projection error = %v", err)
		}
		agents.agent.Toolsets = []string{toolspkg.ToolsetIDSessions.String()}
		rootViews, err := registry.SessionProjection(ctx, rootScope)
		if err != nil {
			t.Fatalf("SessionProjection(root session) error = %v", err)
		}
		resolvedRoot, err := resolver.Resolve(ctx, rootScope)
		if err != nil || !slices.ContainsFunc(resolvedRoot.Agent.Tools, func(pattern toolspkg.ToolPattern) bool {
			return pattern.String() == "compozy__memory_note"
		}) {
			t.Fatalf("resolved agent policy = %#v, %v; want exact retired atom retained", resolvedRoot.Agent, err)
		}
		requireNativeViewContains(t, rootViews, toolspkg.ToolIDSessionStatus)
		requireNativeViewContains(t, rootViews, toolspkg.ToolIDSessionArchive)
		requireNativeViewContains(t, rootViews, toolspkg.ToolIDSessionList)

		sessions.info.ID = "sess-child"
		sessions.info.Type = session.SessionTypeSpawned
		sessions.info.Lineage = &store.SessionLineage{
			ParentSessionID: "sess-root",
			RootSessionID:   "sess-root",
			SpawnDepth:      1,
			PermissionPolicy: store.FreezePermissionPolicy(store.SessionPermissionPolicy{
				Tools: []string{
					toolspkg.ToolIDSessionStatus.String(),
					"compozy__memory_show",
				},
			}),
		}
		childScope := toolspkg.Scope{SessionID: "sess-child"}
		childViews, err := registry.SessionProjection(ctx, childScope)
		if err != nil {
			t.Fatalf("SessionProjection(child session) error = %v", err)
		}
		resolvedChild, err := resolver.Resolve(ctx, childScope)
		if err != nil || !slices.Contains(resolvedChild.Session.Tools, toolspkg.ToolID("compozy__memory_show")) {
			t.Fatalf("resolved lineage policy = %#v, %v; want exact retired atom retained", resolvedChild.Session, err)
		}
		requireNativeViewContains(t, childViews, toolspkg.ToolIDSessionStatus)
		requireNativeViewExcludes(t, childViews, toolspkg.ToolIDSessionArchive)
		requireNativeViewExcludes(t, childViews, toolspkg.ToolIDSessionList)
	})
}

func newDaemonNativeRegistry(
	t *testing.T,
	deps *daemonNativeToolsDeps,
	policyInputs toolspkg.PolicyInputs,
) *toolspkg.RuntimeRegistry {
	t.Helper()

	return newDaemonNativeRegistryWithPolicyResolver(
		t,
		deps,
		toolspkg.NewStaticPolicyInputResolver(policyInputs),
	)
}

func newDaemonNativeRegistryWithPolicyResolver(
	t *testing.T,
	deps *daemonNativeToolsDeps,
	resolver toolspkg.PolicyInputResolver,
) *toolspkg.RuntimeRegistry {
	t.Helper()
	return newDaemonNativeRegistryWithPolicyResolverAndWorkspaceAccess(t, deps, resolver, nil)
}

func newDaemonNativeRegistryWithPolicyResolverAndWorkspaceAccess(
	t *testing.T,
	deps *daemonNativeToolsDeps,
	resolver toolspkg.PolicyInputResolver,
	workspaceAccess workspaceaccess.Policy,
	options ...toolspkg.RegistryOption,
) *toolspkg.RuntimeRegistry {
	t.Helper()

	if deps == nil {
		deps = &daemonNativeToolsDeps{}
	}
	var registry *toolspkg.RuntimeRegistry
	deps.Registry = func() toolspkg.Registry {
		return registry
	}
	provider, err := newDaemonNativeProvider(deps)
	if err != nil {
		t.Fatalf("newDaemonNativeProvider() error = %v", err)
	}
	toolsets, err := builtintools.ToolsetCatalog()
	if err != nil {
		t.Fatalf("builtin.ToolsetCatalog() error = %v", err)
	}
	if workspaceAccess == nil {
		workspaceAccess = deps.WorkspaceAccess
	}
	workspaceBinder := newNativeWorkspaceInputBinder(
		deps.Workspaces,
		deps.Sessions,
		workspaceAccess,
		deps.WorkspaceAccessPrompter,
	)
	workspaceBinder.nativeApps = deps.NativeApps
	workspaceBinder.profiles = deps.Profiles
	registryOptions := []toolspkg.RegistryOption{
		toolspkg.WithProviders(provider),
		toolspkg.WithPolicyInputResolver(resolver, toolsets),
		toolspkg.WithCallInputBinder(workspaceBinder),
		toolspkg.WithCallInputAuthorizer(workspaceBinder),
		toolspkg.WithDefaultMaxResultBytes(compozyconfig.DefaultToolsMaxResultBytes),
		toolspkg.WithResultProcessor(toolspkg.NewResultProcessor(
			compozyconfig.DefaultToolsMaxResultBytes,
			openDaemonTestToolArtifactStore(t),
		)),
	}
	registry, err = toolspkg.NewRegistry(append(registryOptions, options...)...)
	if err != nil {
		t.Fatalf("NewRegistry() error = %v", err)
	}
	return registry
}

func TestValidateNativeToolBindings(t *testing.T) {
	t.Parallel()

	available := func(context.Context, toolspkg.Scope) toolspkg.Availability {
		return toolspkg.Available()
	}
	call := func(
		context.Context,
		toolspkg.Scope,
		toolspkg.CallRequest,
	) (toolspkg.ToolResult, error) {
		return toolspkg.ToolResult{}, nil
	}
	descriptor := toolspkg.Descriptor{ID: toolspkg.ToolID("compozy__test")}
	validBinding := nativeToolBinding{call: call, availability: &toolspkg.NativeAvailabilityGroup{Check: available}}

	t.Run("Should accept an exact executable binding set", func(t *testing.T) {
		t.Parallel()

		err := validateNativeToolBindings(
			[]toolspkg.Descriptor{descriptor},
			map[toolspkg.ToolID]nativeToolBinding{descriptor.ID: validBinding},
		)
		if err != nil {
			t.Fatalf("validateNativeToolBindings() error = %v", err)
		}
	})

	t.Run("Should reject missing and unreachable bindings", func(t *testing.T) {
		t.Parallel()

		err := validateNativeToolBindings(
			[]toolspkg.Descriptor{descriptor},
			map[toolspkg.ToolID]nativeToolBinding{
				toolspkg.ToolID("compozy__stale"): validBinding,
			},
		)
		if err == nil {
			t.Fatal("validateNativeToolBindings() error = nil, want bijection failure")
		}
		if !strings.Contains(err.Error(), "missing=[compozy__test]") ||
			!strings.Contains(err.Error(), "extra=[compozy__stale]") {
			t.Fatalf("validateNativeToolBindings() error = %v, want missing and extra IDs", err)
		}
	})

	t.Run("Should reject duplicate descriptors", func(t *testing.T) {
		t.Parallel()

		err := validateNativeToolBindings(
			[]toolspkg.Descriptor{descriptor, descriptor},
			map[toolspkg.ToolID]nativeToolBinding{descriptor.ID: validBinding},
		)
		if err == nil {
			t.Fatal("validateNativeToolBindings() error = nil, want duplicate descriptor failure")
		}
		if !strings.Contains(err.Error(), "duplicate_descriptors=[compozy__test]") {
			t.Fatalf("validateNativeToolBindings() error = %v, want duplicate descriptor ID", err)
		}
	})

	t.Run("Should reject non-executable binding functions", func(t *testing.T) {
		t.Parallel()

		err := validateNativeToolBindings(
			[]toolspkg.Descriptor{descriptor},
			map[toolspkg.ToolID]nativeToolBinding{descriptor.ID: {}},
		)
		if err == nil {
			t.Fatal("validateNativeToolBindings() error = nil, want nil function failure")
		}
		if !strings.Contains(err.Error(), "nil_calls=[compozy__test]") ||
			!strings.Contains(err.Error(), "nil_availability=[compozy__test]") {
			t.Fatalf("validateNativeToolBindings() error = %v, want nil function IDs", err)
		}
	})
}

type nativeToolPolicySessionStub struct {
	info *session.Info
	err  error
}

func (s *nativeToolPolicySessionStub) Status(context.Context, string) (*session.Info, error) {
	if s.err != nil {
		return nil, s.err
	}
	return s.info, nil
}

type nativeToolPolicyWorkspaceResolverFunc func(
	context.Context,
	string,
	string,
) (workspacepkg.ResolvedAgentConfig, error)

func (f nativeToolPolicyWorkspaceResolverFunc) ResolveAgentConfig(
	ctx context.Context,
	ref string,
	profileName string,
) (workspacepkg.ResolvedAgentConfig, error) {
	return f(ctx, ref, profileName)
}

type nativeToolPolicyAgentResolverStub struct {
	agent compozyconfig.AgentDef
	err   error
	calls []string
}

func (r *nativeToolPolicyAgentResolverStub) ResolvePolicyAgent(
	_ context.Context,
	name string,
	_ *workspacepkg.ResolvedAgentConfig,
) (compozyconfig.AgentDef, error) {
	r.calls = append(r.calls, name)
	if r.err != nil {
		return compozyconfig.AgentDef{}, r.err
	}
	if name != r.agent.Name {
		return compozyconfig.AgentDef{}, fmt.Errorf("%w: %s", workspacepkg.ErrAgentNotAvailable, name)
	}
	return r.agent, nil
}

func nativeApproveAllPolicyInputs() toolspkg.PolicyInputs {
	return toolspkg.PolicyInputs{
		SystemPermissionMode: toolspkg.PermissionModeApproveAll,
		ApprovalAvailable:    true,
	}
}

type nativeModelCatalogService struct {
	models       []modelcatalog.Model
	statuses     []modelcatalog.SourceStatus
	listCalls    int
	refreshCalls int
	statusCalls  int
	lastList     modelcatalog.ListOptions
	lastRefresh  modelcatalog.RefreshOptions
	lastStatus   modelcatalog.StatusOptions
	listErr      error
	refreshErr   error
	statusErr    error
}

type nativeProviderModelSettingsService struct {
	core.SettingsService
	result      settingspkg.ProviderModelCurationResult
	err         error
	calls       int
	lastRequest settingspkg.ProviderModelCurationRequest
}

type nativeConfigSettingsService struct {
	core.SettingsService
	result      settingspkg.ApplyResult
	err         error
	reloadCalls int
}

func (s *nativeConfigSettingsService) Reload(
	_ context.Context,
) (settingspkg.ApplyResult, error) {
	s.reloadCalls++
	if s.err != nil {
		return settingspkg.ApplyResult{}, s.err
	}
	return s.result, nil
}

func (s *nativeProviderModelSettingsService) ApplyProviderModelCuration(
	_ context.Context,
	req settingspkg.ProviderModelCurationRequest,
) (settingspkg.ProviderModelCurationResult, error) {
	s.calls++
	s.lastRequest = req
	if s.err != nil {
		return settingspkg.ProviderModelCurationResult{}, s.err
	}
	return s.result, nil
}

func (s *nativeModelCatalogService) ListModels(
	_ context.Context,
	opts modelcatalog.ListOptions,
) ([]modelcatalog.Model, error) {
	s.listCalls++
	s.lastList = opts
	if s.listErr != nil {
		return nil, s.listErr
	}
	return append([]modelcatalog.Model(nil), s.models...), nil
}

func (s *nativeModelCatalogService) Refresh(
	_ context.Context,
	opts modelcatalog.RefreshOptions,
) ([]modelcatalog.SourceStatus, error) {
	s.refreshCalls++
	s.lastRefresh = opts
	if s.refreshErr != nil {
		return append([]modelcatalog.SourceStatus(nil), s.statuses...), s.refreshErr
	}
	return append([]modelcatalog.SourceStatus(nil), s.statuses...), nil
}

func (s *nativeModelCatalogService) ListSourceStatus(
	_ context.Context,
	opts modelcatalog.StatusOptions,
) ([]modelcatalog.SourceStatus, error) {
	s.statusCalls++
	s.lastStatus = opts
	if s.statusErr != nil {
		return nil, s.statusErr
	}
	return append([]modelcatalog.SourceStatus(nil), s.statuses...), nil
}

func (s *nativeModelCatalogService) totalCalls() int {
	return s.listCalls + s.refreshCalls + s.statusCalls
}

func TestSkillSectionsIgnoreCodeAndKeepSubsections(t *testing.T) {
	t.Parallel()

	const document = "# Guide\nintro\n" +
		"## Setup\n1. Run this:\n   ```bash\n   echo\n# comment\n## not a heading\n   ```\n### Detail\n#tag is text\n" +
		"## Errors\nfirst\n" +
		"## Usage\ntext\n### Errors\nsecond\n"

	t.Run("Should list only the headings outside fenced code", func(t *testing.T) {
		t.Parallel()

		var got []string
		for _, heading := range skillOutline(document) {
			got = append(got, fmt.Sprintf("%d %s", heading.Level, heading.Heading))
		}
		want := []string{"1 Guide", "2 Setup", "3 Detail", "2 Errors", "2 Usage", "3 Errors"}
		if !slices.Equal(got, want) {
			t.Fatalf("skillOutline() = %q, want %q", got, want)
		}
	})

	for _, tc := range []struct {
		name    string
		heading string
		want    string
	}{
		{
			name:    "Should return a section with its code and subsections",
			heading: "## setup",
			want: "## Setup\n1. Run this:\n   ```bash\n   echo\n# comment\n## not a heading\n   ```\n" +
				"### Detail\n#tag is text\n",
		},
		{
			name:    "Should return each section of a repeated heading",
			heading: "Errors",
			want:    "## Errors\nfirst\n### Errors\nsecond\n",
		},
		{name: "Should not match a comment in fenced code", heading: "not a heading"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, ok := skillSection(document, tc.heading)
			if got != tc.want || ok != (tc.want != "") {
				t.Fatalf("skillSection(%q) = %q, %t, want %q", tc.heading, got, ok, tc.want)
			}
		})
	}
}

func newLoadedNativeSkillRegistry(t *testing.T) *skills.Registry {
	t.Helper()

	registry := skills.NewRegistry(skills.RegistryConfig{BundledFS: skillbundled.FS()})
	if err := registry.LoadAll(t.Context()); err != nil {
		t.Fatalf("LoadAll() error = %v", err)
	}
	return registry
}

func TestNativeSkillsForSessionAgentUsesLiveAuthoredDefinition(t *testing.T) {
	t.Run("Should resolve authored agents by name and preserve package-owned session snapshots", func(t *testing.T) {
		t.Parallel()

		registry := &recordingNativeSessionSkillRegistry{
			Registry: newLoadedNativeSkillRegistry(t),
		}
		manager := &nativeSessionAgentManager{
			agent: compozyconfig.AgentDef{
				Name:       "reviewer",
				SourcePath: "/tmp/.compozy/agents/reviewer/AGENT.md",
			},
		}
		native := &daemonNativeTools{deps: &daemonNativeToolsDeps{
			Skills:   registry,
			Sessions: manager,
		}}
		scope := toolspkg.Scope{SessionID: "sess-authored", AgentName: "reviewer"}
		if _, err := native.skillsFor(t.Context(), scope, ""); err != nil {
			t.Fatalf("skillsFor(authored) error = %v", err)
		}

		manager.agent.SourcePath = ""
		if _, err := native.skillsFor(t.Context(), scope, ""); err != nil {
			t.Fatalf("skillsFor(packaged) error = %v", err)
		}
		if got, want := registry.resolvedNames, []string{"reviewer"}; !slices.Equal(got, want) {
			t.Fatalf("resolved agent names = %#v, want %#v", got, want)
		}
		if got, want := registry.concreteNames, []string{"reviewer"}; !slices.Equal(got, want) {
			t.Fatalf("concrete agent names = %#v, want %#v", got, want)
		}
	})
}

type nativeSessionAgentManager struct {
	apitest.StubSessionManager
	agent compozyconfig.AgentDef
}

type nativeSkillsWithoutCommandCandidates struct {
	core.SkillsRegistry
}

func (r nativeSkillsWithoutCommandCandidates) ForAgentSession(
	ctx context.Context,
	resolved *workspacepkg.ResolvedWorkspace,
	agentName string,
	_ string,
) ([]*skills.Skill, error) {
	return r.ForAgent(ctx, resolved, agentName)
}

func (r nativeSkillsWithoutCommandCandidates) ForAgentDefSession(
	ctx context.Context,
	resolved *workspacepkg.ResolvedWorkspace,
	agent compozyconfig.AgentDef,
	_ string,
) ([]*skills.Skill, error) {
	return r.ForAgent(ctx, resolved, agent.Name)
}

// SessionAgentDefinition reports the manager's fixed stub agent as an always-cached snapshot.
func (m *nativeSessionAgentManager) SessionAgentDefinition(string) (compozyconfig.AgentDef, bool) {
	return compozyconfig.CloneAgentDef(m.agent), true
}

// nativeSessionAgentManagerWithoutSnapshot implements the snapshot reader but
// reports no cached definition, mirroring session.Manager for a live session
// whose agent definition snapshot is empty.
type nativeSessionAgentManagerWithoutSnapshot struct {
	apitest.StubSessionManager
}

func (m *nativeSessionAgentManagerWithoutSnapshot) SessionAgentDefinition(string) (compozyconfig.AgentDef, bool) {
	return compozyconfig.AgentDef{}, false
}

type nativeExtensionAgentSkillsRegistry struct {
	core.SkillsRegistry
	candidates []skills.CommandCandidate
	skills     []*skills.Skill
	content    string
	nameErr    error
}

func (r nativeExtensionAgentSkillsRegistry) ForAgentSession(
	context.Context,
	*workspacepkg.ResolvedWorkspace,
	string,
	string,
) ([]*skills.Skill, error) {
	return nil, r.nameErr
}

func (r nativeExtensionAgentSkillsRegistry) ForAgentDefSession(
	context.Context,
	*workspacepkg.ResolvedWorkspace,
	compozyconfig.AgentDef,
	string,
) ([]*skills.Skill, error) {
	return append([]*skills.Skill(nil), r.skills...), nil
}

func (r nativeExtensionAgentSkillsRegistry) CommandCandidatesForAgentSession(
	context.Context,
	*workspacepkg.ResolvedWorkspace,
	string,
	string,
) ([]skills.CommandCandidate, error) {
	return nil, skills.ErrAgentNotFound
}

func (r nativeExtensionAgentSkillsRegistry) CommandCandidatesForAgentDefSession(
	context.Context,
	*workspacepkg.ResolvedWorkspace,
	compozyconfig.AgentDef,
	string,
) ([]skills.CommandCandidate, error) {
	return append([]skills.CommandCandidate(nil), r.candidates...), nil
}

func (r nativeExtensionAgentSkillsRegistry) LoadContent(context.Context, *skills.Skill) (string, error) {
	return r.content, nil
}

type nativeExtensionAgentResolver struct {
	agent compozyconfig.AgentDef
}

func (r nativeExtensionAgentResolver) ResolveAgent(
	name string,
	_ *workspacepkg.ResolvedWorkspace,
) (compozyconfig.AgentDef, error) {
	if compozyconfig.NormalizeAgentName(name) == compozyconfig.NormalizeAgentName(r.agent.Name) {
		return r.agent, nil
	}
	return compozyconfig.AgentDef{}, workspacepkg.ErrAgentNotAvailable
}

type recordingNativeSessionSkillRegistry struct {
	*skills.Registry
	resolvedNames []string
	concreteNames []string
}

func (r *recordingNativeSessionSkillRegistry) ForAgentSession(
	_ context.Context,
	_ *workspacepkg.ResolvedWorkspace,
	agentName string,
	_ string,
) ([]*skills.Skill, error) {
	r.resolvedNames = append(r.resolvedNames, agentName)
	return nil, nil
}

func (r *recordingNativeSessionSkillRegistry) ForAgentDefSession(
	_ context.Context,
	_ *workspacepkg.ResolvedWorkspace,
	agent compozyconfig.AgentDef,
	_ string,
) ([]*skills.Skill, error) {
	r.concreteNames = append(r.concreteNames, agent.Name)
	return nil, nil
}

func requireNativeStructuredContains(t *testing.T, result toolspkg.ToolResult, needle []byte) {
	t.Helper()

	if !bytes.Contains(result.Structured, needle) {
		t.Fatalf("structured result = %s, want to contain %s", result.Structured, needle)
	}
}

func requireNativeStructuredExcludes(t *testing.T, result toolspkg.ToolResult, needle []byte) {
	t.Helper()

	if bytes.Contains(result.Structured, needle) {
		t.Fatalf("structured result = %s, want to exclude %s", result.Structured, needle)
	}
}

func collectNativeToolListPages(
	t *testing.T,
	registry toolspkg.Registry,
	scope toolspkg.Scope,
) toolspkg.ToolResult {
	t.Helper()

	var tools []json.RawMessage
	for offset := 0; ; {
		result, err := registry.Call(t.Context(), scope, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDToolList,
			Input: json.RawMessage(fmt.Sprintf(
				`{"offset":%d,"limit":%d,"result_view":"full"}`,
				offset,
				maxNativeToolListLimit,
			)),
		})
		if err != nil {
			t.Fatalf("Registry.Call(tool_list offset=%d) error = %v", offset, err)
		}
		if result.Truncated || len(result.Artifacts) != 0 ||
			result.Bytes > compozyconfig.DefaultToolsMaxResultBytes {
			t.Fatalf("Registry.Call(tool_list offset=%d) = %#v, want bounded inline page", offset, result)
		}
		var page struct {
			Tools      []json.RawMessage `json:"tools"`
			Offset     int               `json:"offset"`
			Count      int               `json:"count"`
			Total      int               `json:"total"`
			NextOffset int               `json:"next_offset"`
			HasMore    bool              `json:"has_more"`
		}
		if err := json.Unmarshal(result.Structured, &page); err != nil {
			t.Fatalf("decode tool_list page offset=%d: %v", offset, err)
		}
		if page.Offset != offset || page.Count != len(page.Tools) || page.Total < len(tools)+page.Count {
			t.Fatalf("tool_list page offset=%d = %#v, want consistent bounds", offset, page)
		}
		tools = append(tools, page.Tools...)
		if !page.HasMore {
			if len(tools) != page.Total || page.NextOffset != 0 {
				t.Fatalf("terminal tool_list page = %#v, collected %d tools", page, len(tools))
			}
			break
		}
		if page.NextOffset <= offset {
			t.Fatalf("tool_list next_offset = %d, want greater than %d", page.NextOffset, offset)
		}
		offset = page.NextOffset
	}
	structured, err := json.Marshal(map[string]any{"tools": tools})
	if err != nil {
		t.Fatalf("encode collected tool_list pages: %v", err)
	}
	return toolspkg.ToolResult{Structured: structured}
}

func nativeToolViewByID(views []toolspkg.ToolView, id toolspkg.ToolID) *toolspkg.ToolView {
	for i := range views {
		if views[i].Descriptor.ID == id {
			return &views[i]
		}
	}
	return nil
}

func requireNativeToolAvailable(t *testing.T, views []toolspkg.ToolView, id toolspkg.ToolID) {
	t.Helper()

	view := nativeToolViewByID(views, id)
	if view == nil {
		t.Fatalf("projection does not contain %q: %#v", id, views)
	}
	if !view.Availability.Available {
		t.Fatalf("%s availability = %#v, want available", id, view.Availability)
	}
}

func requireNativeToolUnavailableReason(t *testing.T, views []toolspkg.ToolView, id toolspkg.ToolID) {
	t.Helper()

	view := nativeToolViewByID(views, id)
	if view == nil {
		t.Fatalf("projection does not contain %q: %#v", id, views)
	}
	if view.Availability.Available {
		t.Fatalf("%s availability = %#v, want unavailable", id, view.Availability)
	}
	if len(view.Availability.ReasonCodes) == 0 ||
		!slices.Contains(view.Availability.ReasonCodes, toolspkg.ReasonDependencyMissing) {
		t.Fatalf(
			"%s availability reasons = %#v, want dependency_missing",
			id,
			view.Availability.ReasonCodes,
		)
	}
}

func requireNativeViewContains(t *testing.T, views []toolspkg.ToolView, id toolspkg.ToolID) {
	t.Helper()

	for i := range views {
		if views[i].Descriptor.ID == id {
			return
		}
	}
	t.Fatalf("projection does not contain %q: %#v", id, views)
}

func requireNativeViewExcludes(t *testing.T, views []toolspkg.ToolView, id toolspkg.ToolID) {
	t.Helper()

	for i := range views {
		if views[i].Descriptor.ID == id {
			t.Fatalf("projection contains %q: %#v", id, views)
		}
	}
}

func requireToolReason(t *testing.T, err error, target error, reason toolspkg.ReasonCode) {
	t.Helper()

	if !errors.Is(err, target) {
		t.Fatalf("error = %v, want %v", err, target)
	}
	got, ok := toolspkg.ReasonOf(err)
	if !ok || got != reason {
		t.Fatalf("ReasonOf(error) = %q/%v, want %q", got, ok, reason)
	}
}

func requireToolCode(t *testing.T, err error, want toolspkg.ErrorCode) {
	t.Helper()

	if err == nil {
		t.Fatalf("error = nil, want tool code %s", want)
	}

	toolErr, toolErrMatched := errors.AsType[*toolspkg.ToolError](err)
	if !toolErrMatched {
		t.Fatalf("error = %T %[1]v, want *tools.ToolError", err)
	}
	if toolErr.Code != want {
		t.Fatalf("tool error code = %s, want %s; error=%v", toolErr.Code, want, err)
	}
}

type nativeHookBindingsStub struct {
	syncCalls int
	err       error
}

func (b *nativeHookBindingsStub) Sync(context.Context) error {
	b.syncCalls++
	return b.err
}

type nativeResourceServiceStub struct {
	records    []resources.RawRecord
	listCalls  int
	lastFilter resources.ResourceFilter
}

func (s *nativeResourceServiceStub) List(
	_ context.Context,
	filter resources.ResourceFilter,
) ([]resources.RawRecord, error) {
	s.listCalls++
	s.lastFilter = filter
	results := make([]resources.RawRecord, 0, len(s.records))
	for _, record := range s.records {
		if filter.Kind != "" && record.Kind != filter.Kind {
			continue
		}
		if filter.Scope != nil && record.Scope.Normalize() != filter.Scope.Normalize() {
			continue
		}
		results = append(results, record)
	}
	return results, nil
}

func (s *nativeResourceServiceStub) Get(
	_ context.Context,
	kind resources.ResourceKind,
	id string,
) (resources.RawRecord, error) {
	for _, record := range s.records {
		if record.Kind == kind && record.ID == id {
			return record, nil
		}
	}
	return resources.RawRecord{}, resources.ErrNotFound
}

func (s *nativeResourceServiceStub) Put(
	_ context.Context,
	_ resources.RawDraft,
) (resources.RawRecord, error) {
	return resources.RawRecord{}, errors.New("native resource stub: put should not be called")
}

func (s *nativeResourceServiceStub) Delete(
	_ context.Context,
	_ resources.ResourceKind,
	_ string,
	_ int64,
) error {
	return errors.New("native resource stub: delete should not be called")
}

type nativeObserverStub struct {
	catalog               []hookspkg.CatalogEntry
	catalogCall           int
	lastHookCatalogFilter hookspkg.CatalogFilter
	runs                  []hookspkg.HookRunRecord
	hookRunCalls          int
	lastHookRunQuery      store.HookRunQuery
	events                []hookspkg.EventDescriptor
	eventSummaries        []store.EventSummary
	health                observe.Health
	eventQueryCalls       int
	lastEventQuery        store.EventSummaryQuery
}

func (o *nativeObserverStub) EventSequenceHead(context.Context) (int64, error) {
	return 0, nil
}

func (o *nativeObserverStub) QueryEvents(
	_ context.Context,
	query store.EventSummaryQuery,
) ([]store.EventSummary, error) {
	o.eventQueryCalls++
	o.lastEventQuery = query
	results := make([]store.EventSummary, 0, len(o.eventSummaries))
	for _, event := range o.eventSummaries {
		if query.WorkspaceID != "" && event.WorkspaceID != query.WorkspaceID {
			continue
		}
		if query.SessionID != "" && event.SessionID != query.SessionID {
			continue
		}
		if query.AgentName != "" && event.AgentName != query.AgentName {
			continue
		}
		if query.Type != "" && event.Type != query.Type {
			continue
		}
		if !query.Since.IsZero() && event.Timestamp.Before(query.Since) {
			continue
		}
		results = append(results, event)
	}
	if query.Limit > 0 && query.Limit < len(results) {
		return results[:query.Limit], nil
	}
	return results, nil
}

func (o *nativeObserverStub) QueryHookCatalog(
	_ context.Context,
	filter hookspkg.CatalogFilter,
) ([]hookspkg.CatalogEntry, error) {
	o.catalogCall++
	o.lastHookCatalogFilter = filter
	return append([]hookspkg.CatalogEntry(nil), o.catalog...), nil
}

func (o *nativeObserverStub) QueryHookRuns(
	_ context.Context,
	query store.HookRunQuery,
) ([]hookspkg.HookRunRecord, error) {
	o.hookRunCalls++
	o.lastHookRunQuery = query
	return append([]hookspkg.HookRunRecord(nil), o.runs...), nil
}

func (o *nativeObserverStub) QueryHookEvents(
	context.Context,
	hookspkg.EventFilter,
) ([]hookspkg.EventDescriptor, error) {
	if len(o.events) > 0 {
		return append([]hookspkg.EventDescriptor(nil), o.events...), nil
	}
	return hookspkg.AllEventDescriptors(), nil
}

func (o *nativeObserverStub) QueryTokenStats(
	context.Context,
	store.TokenStatsQuery,
) ([]store.TokenStats, error) {
	return nil, nil
}

func (o *nativeObserverStub) Health(context.Context) (observe.Health, error) {
	return o.health, nil
}

func (o *nativeObserverStub) QueryObserveOverview(
	context.Context,
	observe.OverviewQuery,
) (observe.OverviewView, error) {
	return observe.OverviewView{}, nil
}

type nativeSessionHealthStub struct {
	health heartbeat.SessionHealth
	err    error
}

func (s nativeSessionHealthStub) GetSessionHealth(
	context.Context,
	string,
) (heartbeat.SessionHealth, error) {
	if s.err != nil {
		return heartbeat.SessionHealth{}, s.err
	}
	return s.health, nil
}

type nativeHeartbeatStatusStub struct {
	result heartbeat.StatusResult
	err    error
	calls  int
	last   heartbeat.StatusRequest
}

func (s *nativeHeartbeatStatusStub) Inspect(
	context.Context,
	heartbeat.InspectRequest,
) (heartbeat.InspectResult, error) {
	return heartbeat.InspectResult{}, nil
}

func (s *nativeHeartbeatStatusStub) Status(
	_ context.Context,
	req heartbeat.StatusRequest,
) (heartbeat.StatusResult, error) {
	s.calls++
	s.last = req
	if s.err != nil {
		return heartbeat.StatusResult{}, s.err
	}
	return s.result, nil
}

type nativeHeartbeatWakeStub struct {
	result heartbeat.WakeDecision
	err    error
	calls  int
	last   heartbeat.WakeRequest
}

func (s *nativeHeartbeatWakeStub) Wake(
	_ context.Context,
	req heartbeat.WakeRequest,
) (heartbeat.WakeDecision, error) {
	s.calls++
	s.last = req
	if s.err != nil {
		return heartbeat.WakeDecision{}, s.err
	}
	return s.result, nil
}

type nativeHeartbeatWakeEventStub struct {
	events []heartbeat.WakeEvent
	err    error
}

func (s nativeHeartbeatWakeEventStub) ListHeartbeatWakeEvents(
	context.Context,
	heartbeat.WakeEventListQuery,
) ([]heartbeat.WakeEvent, error) {
	if s.err != nil {
		return nil, s.err
	}
	return append([]heartbeat.WakeEvent(nil), s.events...), nil
}

type nativeEmptyHeartbeatStore struct{}

// FindHeartbeatSnapshotByDigest models a Profile with no stored Heartbeat snapshots.
func (nativeEmptyHeartbeatStore) FindHeartbeatSnapshotByDigest(
	context.Context,
	string,
	string,
	string,
	string,
) (heartbeat.Snapshot, bool, error) {
	return heartbeat.Snapshot{}, false, nil
}

// GetHeartbeatWakeState models a missing wake state in the Profile fixture.
func (nativeEmptyHeartbeatStore) GetHeartbeatWakeState(
	context.Context,
	string,
	string,
	string,
) (heartbeat.WakeState, error) {
	return heartbeat.WakeState{}, heartbeat.ErrWakeStateNotFound
}

// ListHeartbeatWakeState models an empty wake-state catalog in the Profile fixture.
func (nativeEmptyHeartbeatStore) ListHeartbeatWakeState(
	context.Context,
	heartbeat.WakeStateListQuery,
) ([]heartbeat.WakeState, error) {
	return nil, nil
}

// TestDaemonNativeHeartbeatProfileSources verifies native Heartbeat lookup respects default, selected, and unavailable Profile sources.
func TestDaemonNativeHeartbeatProfileSources(t *testing.T) {
	t.Parallel()
	t.Run("Should reject a non-default profile without its reader", func(t *testing.T) {
		t.Parallel()
		resolvedWorkspace := false
		workspace := apitest.StubWorkspaceService{
			ResolveForProfileFn: func(context.Context, string, string) (workspacepkg.ResolvedWorkspace, error) {
				resolvedWorkspace = true
				return workspacepkg.ResolvedWorkspace{}, nil
			},
		}
		status, err := heartbeat.NewManagedHeartbeatStatusService(nativeEmptyHeartbeatStore{})
		if err != nil {
			t.Fatal(err)
		}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Workspaces:        nativeTestWorkspaceServiceWithRoot(t, t.TempDir()),
			HomePaths:         apitest.NewTestHomePaths(t),
			WorkspaceResolver: workspace,
			HeartbeatStatus:   status,
		}, nativeApproveAllPolicyInputs())
		_, err = registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true, ProfileID: "profile-marketing"},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDAgentHeartbeatStatus,
				Input:  json.RawMessage(`{"workspace":"ws-1","agent_name":"coder","include_recent_wake_events":true}`),
			},
		)
		toolErr, ok := errors.AsType[*toolspkg.ToolError](err)
		if !ok || toolErr.Code != toolspkg.ErrorCodeBackendFailed || toolErr.Err == nil ||
			!strings.Contains(toolErr.Err.Error(), "profile reader is required") {
			t.Fatalf("Heartbeat status error = %#v, want missing profile reader", err)
		}

		if resolvedWorkspace {
			t.Fatal("non-default profile fell back to workspace resolution")
		}
	})
	for _, profileName := range []string{"default", "marketing"} {
		t.Run("Should read the caller policy from "+profileName, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			home := apitest.NewTestHomePaths(t)
			cfg := compozyconfig.DefaultWithHome(home)
			db := openDaemonTestGlobalDB(t)
			profiles, err := profilepkg.NewManager(profilepkg.WithStore(db), profilepkg.WithHomePaths(home))
			if err != nil {
				t.Fatal(err)
			}
			marketing, err := profiles.Create(
				t.Context(),
				profilepkg.CreateInput{Name: "marketing", Color: "#E8572A", Icon: "megaphone"},
			)
			if err != nil {
				t.Fatal(err)
			}
			profileIDs := map[string]string{"default": store.DefaultProfileID, "marketing": marketing.ID}
			if err := db.InsertWorkspace(
				t.Context(),
				workspacepkg.Workspace{ID: "ws-1", Name: "native-audit", RootDir: root},
			); err != nil {
				t.Fatal(err)
			}
			now := time.Date(2026, 11, 6, 23, 0, 0, 0, time.UTC)
			for name, id := range profileIDs {
				instance, _, err := db.Instances().AdmitCreate(t.Context(), agentinstance.Instance{
					ProfileID:         id,
					WorkspaceID:       "ws-1",
					AgentName:         "coder",
					PermissionCeiling: "{}",
					CreatedByKind:     "human",
				}, 10)
				if err != nil {
					t.Fatal(err)
				}
				_, err = db.DB().ExecContext(t.Context(), `INSERT INTO agent_heartbeat_wake_events
                    (id,workspace_id,agent_name,source,result,reason,detail,instance_id,created_at,expires_at)
                    VALUES (?, 'ws-1', 'coder', 'instance_check', 'quiet', 'quiet', ?, ?, ?, ?)`,
					name+"-audit", name+"-only", instance.ID, store.FormatTimestamp(now), store.FormatTimestamp(now.Add(time.Hour)))
				if err != nil {
					t.Fatal(err)
				}
			}

			digests := map[string]string{}
			for _, name := range []string{"default", "marketing"} {
				dir := filepath.Join(root, ".compozy", "profiles", name, "agents", "coder")
				if err := os.MkdirAll(dir, 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(
					filepath.Join(dir, "AGENT.md"),
					[]byte("---\nname: coder\nprovider: cursor\n---\nMaintain notes.\n"),
					0o644,
				); err != nil {
					t.Fatal(err)
				}
				body := "---\nversion: 1\nenabled: true\n---\nRead " + name + " notes.\n"
				path := filepath.Join(dir, "HEARTBEAT.md")
				if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
					t.Fatal(err)
				}
				policy, err := heartbeat.Parse(
					t.Context(),
					heartbeat.ParseRequest{
						SourcePath:    path,
						WorkspaceRoot: root,
						Content:       []byte(body),
						Config:        cfg.Agents.Heartbeat,
					},
				)
				if err != nil {
					t.Fatal(err)
				}
				digests[name] = policy.Digest
			}
			resolve := func(_ context.Context, ref, name string) (workspacepkg.ResolvedWorkspace, error) {
				agents, err := compozyconfig.LoadWorkspaceAgentDefs(root, nil, home, name)
				return workspacepkg.ResolvedWorkspace{
					ID: ref, RootDir: root,
					WorkspaceID: ref,
					ProfileID:   profileIDs[name],
					ProfileName: name,
					Config:      cfg,
					Agents:      agents,
				}, err
			}
			workspace := apitest.StubWorkspaceService{
				ResolveFn: func(ctx context.Context, ref string) (workspacepkg.ResolvedWorkspace, error) {
					return resolve(ctx, ref, "")
				},
				ResolveForProfileFn: resolve,
			}
			status, err := heartbeat.NewManagedHeartbeatStatusService(db)
			if err != nil {
				t.Fatal(err)
			}
			registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
				HomePaths:         home,
				Workspaces:        nativeTestWorkspaceServiceWithRoot(t, root),
				WorkspaceResolver: workspace,
				Profiles:          profiles,
				HeartbeatStatus:   status,
				WakeEvents:        db,
			}, nativeApproveAllPolicyInputs())
			result, err := registry.Call(
				t.Context(),
				toolspkg.Scope{Operator: true, ProfileID: profileIDs[profileName]},
				toolspkg.CallRequest{
					ToolID: toolspkg.ToolIDAgentHeartbeatStatus,
					Input: json.RawMessage(
						`{"workspace":"ws-1","agent_name":"coder","include_recent_wake_events":true,"result_view":"full"}`,
					),
				},
			)
			if err != nil {
				t.Fatalf("heartbeat status failed: %v", err)
			}
			requireNativeStructuredContains(t, result, []byte(`"digest":"`+digests[profileName]+`"`))
			var response struct {
				Heartbeat contract.HeartbeatStatusResponse `json:"heartbeat"`
			}
			if err := json.Unmarshal(result.Structured, &response); err != nil {
				t.Fatal(err)
			}
			if len(response.Heartbeat.WakeEvents) != 1 ||
				response.Heartbeat.WakeEvents[0].Detail != profileName+"-only" ||
				response.Heartbeat.WakeEvents[0].Source != contract.HeartbeatWakeSourceInstanceCheck {
				t.Fatalf("profile audit = %+v", response.Heartbeat.WakeEvents)
			}
		})
	}
}

// requireNativeDeriveMessage asserts the calling agent reads the derive failure's user
// message, in the tool error and its structured payload, and never the agent's stderr.
func requireNativeDeriveMessage(t *testing.T, err error, want string) {
	t.Helper()

	toolErr, ok := errors.AsType[*toolspkg.ToolError](err)
	if !ok || toolErr.PartialResult == nil {
		t.Fatalf("derive tool error = %#v, want a tool error with the error payload", err)
	}
	var payload contract.SessionDeriveErrorPayload
	if unmarshalErr := json.Unmarshal(toolErr.PartialResult.Structured, &payload); unmarshalErr != nil {
		t.Fatalf("derive tool partial result = %s: %v", toolErr.PartialResult.Structured, unmarshalErr)
	}
	if toolErr.Message != want || payload.Error != want ||
		strings.Contains(string(toolErr.PartialResult.Structured), "stderr") {
		t.Fatalf("derive tool message = %q payload = %s, want %q without agent stderr",
			toolErr.Message, toolErr.PartialResult.Structured, want)
	}
}

func requireNativeDerivePartial(t *testing.T, err error, want string) {
	t.Helper()

	toolErr, ok := errors.AsType[*toolspkg.ToolError](err)
	if !ok || toolErr.PartialResult == nil {
		t.Fatalf("derive tool error = %#v, want a tool error with the error payload", err)
	}
	if !strings.Contains(string(toolErr.PartialResult.Structured), want) {
		t.Fatalf("derive tool partial result = %s, want %s", toolErr.PartialResult.Structured, want)
	}
}

func isInvalidSubagentRequest(err error) bool {
	detail, ok := errors.AsType[*session.SubagentError](err)
	return ok && detail.Code == "invalid_request" && errors.Is(err, session.ErrSubagentInvalidRequest)
}

// The native binding suite owns caller resolution, request translation, and public error mapping.
func TestNativeSubagentBindings(t *testing.T) {
	t.Run("Should validate and normalize delegation labels", func(t *testing.T) {
		t.Parallel()
		label := func(value string) *string { return &value }
		request, err := (nativeSubagentDelegateInput{Task: "work", Labels: map[string]*string{" team ": label(" runtime ")}}).request(
			session.SubagentCaller{ToolCallID: "call"},
		)
		if err != nil || !reflect.DeepEqual(request.Labels, map[string]string{"team": "runtime"}) {
			t.Fatalf("request = %#v, err = %v", request, err)
		}
		const paddedLabelKey = " a "
		for _, labels := range []map[string]*string{{" ": label("value")}, {"status": label("value")}, {strings.Repeat("k", 33): label("value")}, {"key": label(strings.Repeat("v", 257))}, {paddedLabelKey: label("one"), "a": label("two")}} {
			if _, err := (nativeSubagentDelegateInput{Task: "work", Labels: labels}).request(
				session.SubagentCaller{ToolCallID: "call"},
			); !isInvalidSubagentRequest(err) {
				t.Fatalf("labels %#v error = %v, want invalid_request", labels, err)
			}
		}
		tooMany := make(map[string]*string, 17)
		for i := range 17 {
			tooMany[fmt.Sprintf("key-%d", i)] = label("value")
		}
		if _, err := (nativeSubagentDelegateInput{Task: "work", Labels: tooMany}).request(
			session.SubagentCaller{ToolCallID: "call"},
		); !isInvalidSubagentRequest(err) {
			t.Fatalf("too many labels error = %v, want invalid_request", err)
		}
		if _, err := (nativeSubagentDelegateInput{Task: "work", Labels: map[string]*string{"key": label(strings.Repeat("v", 2049))}}).request(
			session.SubagentCaller{ToolCallID: "call"},
		); !isInvalidSubagentRequest(
			err,
		) {
			t.Fatalf("oversized labels error = %v, want invalid_request", err)
		}
		for _, raw := range []string{`{"task":"work"}`, `{"task":"work","labels":null}`} {
			var input nativeSubagentDelegateInput
			if err := json.Unmarshal([]byte(raw), &input); err != nil || len(input.Labels) != 0 {
				t.Fatalf("decode %s = %#v, %v", raw, input.Labels, err)
			}
		}
		var malformed nativeSubagentDelegateInput
		if err := json.Unmarshal([]byte(`{"task":"work","labels":{"key":null}}`), &malformed); err != nil {
			t.Fatal(err)
		}
		if _, err := malformed.request(session.SubagentCaller{ToolCallID: "call"}); !isInvalidSubagentRequest(err) {
			t.Fatalf("null label value error = %v, want invalid_request", err)
		}
		var schema struct {
			Properties map[string]json.RawMessage `json:"properties"`
		}
		for _, descriptor := range builtintools.NativeDescriptors() {
			if descriptor.ID == toolspkg.ToolIDSubagentDelegate {
				if err := json.Unmarshal(descriptor.InputSchema, &schema); err != nil {
					t.Fatalf("decode delegate input schema: %v", err)
				}
				break
			}
		}
		var labelsSchema struct {
			Type                 string `json:"type"`
			MaxProperties        int    `json:"maxProperties"`
			AdditionalProperties struct {
				Type string `json:"type"`
			} `json:"additionalProperties"`
			Description string `json:"description"`
		}
		if err := json.Unmarshal(schema.Properties["labels"], &labelsSchema); err != nil {
			t.Fatalf("decode labels input schema: %v", err)
		}
		if labelsSchema.Type != "object" || labelsSchema.MaxProperties != 16 ||
			labelsSchema.AdditionalProperties.Type != "string" ||
			!strings.Contains(labelsSchema.Description, "2048 bytes") ||
			!strings.Contains(labelsSchema.Description, "trimmed") ||
			!strings.Contains(labelsSchema.Description, "nonempty and unique") {
			t.Fatalf("labels input schema = %#v", labelsSchema)
		}
		for _, reserved := range []string{
			"subagent_id",
			"parent_session_id",
			"workspace_id",
			"event",
			"timestamp",
			"status",
		} {
			if !strings.Contains(labelsSchema.Description, reserved) {
				t.Fatalf(
					"labels input schema description = %q, missing reserved key %q",
					labelsSchema.Description,
					reserved,
				)
			}
		}
	})
	t.Run("Should carry isolation inputs and expose optional worktree facts", func(t *testing.T) {
		t.Parallel()
		input := nativeSubagentDelegateInput{Task: "work", Isolation: "worktree", BaseRef: "origin/main"}
		req, err := input.request(session.SubagentCaller{ToolCallID: "call"})
		if err != nil || req.Isolation != "worktree" || req.BaseRef != "origin/main" {
			t.Fatal(req, err)
		}
		row := session.Subagent{
			Isolation: "worktree",
			Worktree:  &store.SubagentWorktreeState{ID: "wt", Branch: "run/a"},
		}
		output := subagentPayload(&row)
		if output["isolation"] != "worktree" || output["worktree"] == nil {
			t.Fatal(output)
		}
		row.Isolation = "shared"
		output = subagentPayload(&row)
		if _, ok := output["worktree"]; ok {
			t.Fatal(output)
		}
		if _, ok := output["child_activity"]; ok {
			t.Fatal("unknown child activity was emitted", output)
		}
		row.ChildActivity = store.SubagentChildActivityIdle
		if output = subagentPayload(&row); output["child_activity"] != "idle" {
			t.Fatal(output)
		}
		// The delegate/status tools advertise this payload shape; an emitted field must be declared.
		row.Origin, row.Status = store.SubagentOriginDelegated, store.SubagentStatusCompleted
		row.WorkState, row.Delivery = store.SubagentWorkStateResultAvailable, store.SubagentDeliveryNone
		row.Usage = &store.SubagentUsage{TotalTokens: 900, ToolUses: 4}
		row.Labels = map[string]string{"team": "runtime"}
		encoded, err := json.Marshal(subagentPayload(&row))
		if err != nil {
			t.Fatal(err)
		}
		var emitted struct {
			Usage *struct {
				TotalTokens int64 `json:"total_tokens"`
				ToolUses    int64 `json:"tool_uses"`
			} `json:"usage"`
		}
		if err := json.Unmarshal(encoded, &emitted); err != nil || emitted.Usage == nil ||
			emitted.Usage.TotalTokens != 900 || emitted.Usage.ToolUses != 4 {
			t.Fatalf("usage = %+v, err = %v", emitted.Usage, err)
		}
		if !strings.Contains(string(encoded), `"labels":{"team":"runtime"}`) {
			t.Fatalf("status = %s", encoded)
		}
		// The labeled payload must satisfy the declared output contract too: the
		// schema is closed, so a payload that emits labels the schema does not
		// declare would violate it.
		for _, descriptor := range builtintools.NativeDescriptors() {
			if descriptor.ID == toolspkg.ToolIDSubagentDelegate || descriptor.ID == toolspkg.ToolIDSubagentStatus {
				requireNativeOutputSchemaAccepts(t, descriptor, encoded)
			}
		}
		row.Labels = nil
		if encoded, err = json.Marshal(
			subagentPayload(&row),
		); err != nil ||
			strings.Contains(string(encoded), `"labels"`) {
			t.Fatalf("empty labels status = %s, %v", encoded, err)
		}
		for _, descriptor := range builtintools.NativeDescriptors() {
			if descriptor.ID == toolspkg.ToolIDSubagentDelegate || descriptor.ID == toolspkg.ToolIDSubagentStatus {
				requireNativeOutputSchemaAccepts(t, descriptor, encoded)
			}
		}
	})
	t.Run("Should report exact oversized field errors", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name  string
			input nativeSubagentDelegateInput
			want  string
		}{
			{"task", nativeSubagentDelegateInput{Task: strings.Repeat("界", 120001)}, "task exceeds 120000 characters."},
			{"title", nativeSubagentDelegateInput{Task: "work", Title: strings.Repeat("界", 513)}, "title exceeds 512 characters."},
			{"idempotency_key", nativeSubagentDelegateInput{Task: "work", IdempotencyKey: strings.Repeat("界", 257)}, "idempotency_key exceeds 256 characters."},
			{"prior_subagent_id", nativeSubagentDelegateInput{Task: "work", PriorSubagentID: strings.Repeat("a", 65)}, "prior_subagent_id exceeds 64 characters."},
			{"signal_keys", nativeSubagentDelegateInput{Task: "work", SignalKeys: make([]string, 101)}, "signal_keys exceeds 100 entries."},
			{"signal_key", nativeSubagentDelegateInput{Task: "work", SignalKeys: []string{strings.Repeat("a", 201)}}, "signal_keys entry exceeds 200 characters."},
			{"handoff_objections", nativeSubagentDelegateInput{Task: "work", Handoff: &nativeSubagentHandoffInput{Objections: strings.Repeat("a", 40001)}}, "handoff.objections exceeds 40000 characters."},
			{"handoff_findings", nativeSubagentDelegateInput{Task: "work", Handoff: &nativeSubagentHandoffInput{Findings: strings.Repeat("a", 40001)}}, "handoff.findings exceeds 40000 characters."},
		} {
			t.Run("Should reject oversized "+tc.name, func(t *testing.T) {
				t.Parallel()
				_, err := tc.input.request(session.SubagentCaller{ToolCallID: "call"})
				detail, ok := errors.AsType[*session.SubagentError](err)
				if !ok || detail.Message != tc.want {
					t.Fatalf("error = %v, want %s", err, tc.want)
				}
			})
		}
	})
	t.Run(
		"Should resolve caller and preserve omitted versus empty budgets through registry dispatch",
		func(t *testing.T) {
			t.Parallel()
			fake := &nativeSubagentServiceStub{}
			fake.delegate = func(_ context.Context, req session.SubagentRequest) (session.Subagent, error) {
				if req.Caller.SessionID != "parent" || req.Caller.WorkspaceID != "ws" ||
					req.Caller.AgentName != "caller-agent" ||
					req.Caller.TurnID != "turn" ||
					req.Caller.ToolCallID != "call" {
					t.Fatalf("caller = %#v", req.Caller)
				}
				if req.Mode != "async" || req.Role != "general" || req.Timeout != 10*time.Minute ||
					req.IdempotencyKey != "call" {
					t.Fatalf("defaults = %#v", req)
				}
				if req.Narrowing == nil || req.Narrowing.Tools == nil || len(req.Narrowing.Tools) != 0 ||
					req.Narrowing.Skills != nil {
					t.Fatalf("narrowing = %#v", req.Narrowing)
				}
				return session.Subagent{
					ID:              "sub-1",
					ParentSessionID: "parent",
					ParentTurnID:    "turn",
					ChildSessionID:  new("child"),
					Origin:          "delegated",
					Status:          "running",
					WorkState:       "working",
					Delivery:        "none",
					Title:           req.Title,
					Role:            req.Role,
				}, nil
			}
			sessions := &apitest.StubSessionManager{
				ActivePromptRunFn: func(context.Context, string) (session.PromptRunIdentity, error) {
					return session.PromptRunIdentity{
						SessionID:   "parent",
						WorkspaceID: "ws",
						RunID:       "run",
						Generation:  1,
					}, nil
				},
				StatusFn: func(context.Context, string) (*session.Info, error) {
					return &session.Info{
						ID:          "parent",
						ProfileID:   store.DefaultProfileID,
						WorkspaceID: "ws",
						AgentName:   "caller-agent",
						State:       session.StateActive,
					}, nil
				},
			}
			registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
				Subagents:  func() session.SubagentService { return fake },
				Sessions:   sessions,
				Workspaces: nativeTestWorkspaceService(t),
			}, nativeApproveAllPolicyInputs())
			result, err := registry.Call(
				t.Context(),
				toolspkg.Scope{SessionID: "parent", WorkspaceID: "ws", AgentName: "caller-agent"},
				toolspkg.CallRequest{
					ToolID:     toolspkg.ToolIDSubagentDelegate,
					TurnID:     "turn",
					ToolCallID: "call",
					Input:      json.RawMessage(`{"task":"Review code","tools":[]}`),
				},
			)
			if err != nil {
				t.Fatalf("call failed: %v; cause: %v", err, errors.Unwrap(err))
			}
			requireNativeStructuredContains(t, result, []byte(`"subagent_id":"sub-1"`))
			_, err = registry.Call(
				t.Context(),
				toolspkg.Scope{SessionID: "parent", WorkspaceID: "ws", AgentName: "caller-agent"},
				toolspkg.CallRequest{
					ToolID: toolspkg.ToolIDSubagentDelegate,
					TurnID: "turn",
					Input:  json.RawMessage(`{}`),
				},
			)
			toolErr, ok := errors.AsType[*toolspkg.ToolError](err)
			if !ok || string(toolErr.Code) != "invalid_request" || toolErr.Message != "task is required." {
				t.Fatalf("invalid input = %#v", err)
			}
		},
	)
	t.Run("Should reject every subagent operation outside an active caller turn", func(t *testing.T) {
		t.Parallel()
		n := &daemonNativeTools{deps: &daemonNativeToolsDeps{
			Subagents: func() session.SubagentService { return &nativeSubagentServiceStub{} },
		}}
		for id, binding := range n.subagentToolBindings() {
			input := json.RawMessage(`{}`)
			if id == toolspkg.ToolIDSubagentDelegate {
				input = json.RawMessage(`{"task":"work"}`)
			}
			if id != toolspkg.ToolIDSubagentCapabilities && id != toolspkg.ToolIDSubagentDelegate {
				input = json.RawMessage(`{"subagent_id":"sub"}`)
			}
			result, err := binding.call(t.Context(), toolspkg.Scope{}, toolspkg.CallRequest{ToolID: id, Input: input})
			if err != nil {
				t.Fatal(err)
			}
			requireNativeStructuredContains(t, result, []byte(`"code":"parent_not_active"`))
			requireNativeStructuredContains(
				t,
				result,
				[]byte(`Subagents require an active turn in the calling session.`),
			)
		}
	})
	t.Run("Should route each mutation with the verified actor and workspace", func(t *testing.T) {
		t.Parallel()
		const target = "sub"
		calls := []string{}
		row := session.Subagent{ID: target, WorkspaceID: "ws", ParentSessionID: "parent", Title: "Original"}
		record := func(actor session.SubagentActor, workspace, id, verb string) {
			t.Helper()
			if workspace != "ws" || id != target || (actor.Kind == session.SubagentActorAgent &&
				(actor.Caller == nil || actor.Caller.SessionID != "parent")) {
				t.Fatalf("%s scope = %#v %s/%s", verb, actor, workspace, id)
			}
			calls = append(calls, actor.Kind+" "+verb)
		}
		svc := &nativeSubagentServiceStub{
			get: func(context.Context, string, string) (session.Subagent, error) { return row, nil },
			delete: func(
				_ context.Context, actor session.SubagentActor, workspace, id string, opts session.SubagentDeleteOptions,
			) error {
				record(actor, workspace, id, "delete")
				if !opts.WithChildren {
					t.Fatal("delete did not receive with_children")
				}
				return nil
			},
			archive: func(
				_ context.Context, actor session.SubagentActor, workspace, id string, archived bool,
			) (session.Subagent, error) {
				if archived {
					record(actor, workspace, id, "archive")
					return session.Subagent{}, store.ErrSubagentArchiveRequiresSettled
				}
				record(actor, workspace, id, "unarchive")
				return row, nil
			},
			rename: func(
				_ context.Context, actor session.SubagentActor, workspace, id, title string,
			) (session.Subagent, error) {
				record(actor, workspace, id, "rename")
				out := row
				out.Title = title
				return out, nil
			},
		}
		n := &daemonNativeTools{deps: &daemonNativeToolsDeps{
			Subagents:  func() session.SubagentService { return svc },
			Workspaces: nativeTestWorkspaceService(t),
			Sessions: &apitest.StubSessionManager{
				ActivePromptRunFn: func(context.Context, string) (session.PromptRunIdentity, error) {
					return session.PromptRunIdentity{SessionID: "parent", WorkspaceID: "ws"}, nil
				},
				StatusFn: func(context.Context, string) (*session.Info, error) {
					return &session.Info{ID: "parent", WorkspaceID: "ws", State: session.StateActive}, nil
				},
			},
		}}
		for _, tc := range []struct {
			id          toolspkg.ToolID
			input, want string
			operator    bool
		}{
			{toolspkg.ToolIDSubagentArchive, `{"subagent_id":"sub"}`, `"code":"subagent_archive_requires_settled"`, false},
			{toolspkg.ToolIDSubagentUnarchive, `{"subagent_id":"sub"}`, `"archived_at":null`, false},
			{toolspkg.ToolIDSubagentRename, `{"subagent_id":"sub","title":"New title"}`, `"title":"New title"`, false},
			{toolspkg.ToolIDSubagentDelete, `{"subagent_id":"sub","with_children":true,"processes":"keep"}`, `"deleted":true`, true},
		} {
			scope := toolspkg.Scope{SessionID: "parent", WorkspaceID: "ws", Operator: tc.operator}
			result, err := n.subagentToolBindings()[tc.id].call(
				t.Context(), scope,
				toolspkg.CallRequest{ToolID: tc.id, Input: json.RawMessage(tc.input), TurnID: "turn"},
			)
			if err != nil {
				t.Fatal(err)
			}
			requireNativeStructuredContains(t, result, []byte(tc.want))
		}
		if want := []string{
			"agent archive",
			"agent unarchive",
			"agent rename",
			"operator delete",
		}; !slices.Equal(
			calls,
			want,
		) {
			t.Fatalf("calls = %v, want %v", calls, want)
		}
	})

	t.Run("Should archive and restore subagents from a workspace with a missing root", func(t *testing.T) {
		t.Parallel()
		workspaces := nativeTestWorkspaceService(t)
		workspaces.ResolveFn = func(context.Context, string) (workspacepkg.ResolvedWorkspace, error) {
			return workspacepkg.ResolvedWorkspace{}, workspacepkg.ErrWorkspaceRootMissing
		}
		row := session.Subagent{ID: "sub", WorkspaceID: "ws-1", ParentSessionID: "sess-1"}
		var archiveCalls []bool
		service := &nativeSubagentServiceStub{
			get: func(context.Context, string, string) (session.Subagent, error) { return row, nil },
			archive: func(
				_ context.Context, _ session.SubagentActor, workspace, id string, archived bool,
			) (session.Subagent, error) {
				if workspace != row.WorkspaceID || id != row.ID {
					t.Fatalf("mutation target = %s/%s", workspace, id)
				}
				archiveCalls = append(archiveCalls, archived)
				return row, nil
			},
		}
		n := &daemonNativeTools{deps: &daemonNativeToolsDeps{
			Subagents:  func() session.SubagentService { return service },
			Workspaces: workspaces, Sessions: nativeTestSessionManager("ws-1"),
		}}
		for _, toolID := range []toolspkg.ToolID{toolspkg.ToolIDSubagentArchive, toolspkg.ToolIDSubagentUnarchive} {
			result, err := n.subagentToolBindings()[toolID].call(
				t.Context(), toolspkg.Scope{Operator: true, WorkspaceID: "ws-1"},
				toolspkg.CallRequest{ToolID: toolID, Input: json.RawMessage(`{"subagent_id":"sub"}`)},
			)
			if err != nil {
				t.Fatal(err)
			}
			requireNativeStructuredContains(t, result, []byte(`"subagent_id":"sub"`))
		}
		if !slices.Equal(archiveCalls, []bool{true, false}) {
			t.Fatalf("archive calls = %v", archiveCalls)
		}
	})

	t.Run("Should preserve timeout bounds defaults and runtime overrides", func(t *testing.T) {
		t.Parallel()
		for _, ms := range []int64{-1, 999, 1000, 3600000, 9223372036854775807} {
			input := nativeSubagentDelegateInput{
				Task:      "work",
				Mode:      "wait",
				TimeoutMS: new(ms),
				Target: nativeSubagentTargetInput{
					Provider:        "codex",
					Model:           "gpt",
					ReasoningEffort: "high",
					Speed:           "fast",
				},
			}
			req, err := input.request(session.SubagentCaller{ToolCallID: "call"})
			if err != nil {
				t.Fatal(err)
			}
			if req.Timeout != time.Duration(max(1000, min(3600000, ms)))*time.Millisecond || req.Narrowing != nil ||
				req.Target.Model != "gpt" ||
				req.PermissionMode != "" {
				t.Fatalf("request = %#v", req)
			}
		}
	})
	t.Run("Should map domain failure codes and exact public messages", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			err           error
			code, message string
		}{
			{session.ErrSubagentParentNotActive, "parent_not_active", "Subagents require an active turn in the calling session."},
			{session.ErrSubagentNotFound, "subagent_not_found", "Subagent sub-1 not found."},
			{session.ErrSubagentNotCancelable, "subagent_not_cancelable", "Provider-native subagents cannot be canceled; stop the parent turn instead."},
			{session.ErrSubagentArchiveFollows, "subagent_archive_follows_parent", "Subagent sessions are archived with their parent session."},
			{fmt.Errorf("%w: hook reason", session.ErrSubagentCapabilityDenied), "capability_denied", "hook reason"},
			{&session.SubagentError{Code: "invalid_request", Message: "task is required."}, "invalid_request", "task is required."},
			{&session.SubagentError{Code: "provider_unavailable", Message: "Provider codex is unavailable: Provider is not authenticated."}, "provider_unavailable", "Provider codex is unavailable: Provider is not authenticated."},
			{&session.SubagentError{Code: "model_unavailable", Message: "Model gpt-9 is not available on codex. Available: gpt-6.1-sol, gpt-6.1-mini."}, "model_unavailable", "Model gpt-9 is not available on codex. Available: gpt-6.1-sol, gpt-6.1-mini."},
			{&session.SubagentError{Code: "agent_not_found", Message: "Agent reviewer2 not found."}, "agent_not_found", "Agent reviewer2 not found."},
			{&session.SubagentError{Code: "runtime_unpinned", Message: "agent no-runtime has no pinned provider; set agents.overrides.no-runtime.provider or defaults.provider"}, "runtime_unpinned", "agent no-runtime has no pinned provider; set agents.overrides.no-runtime.provider or defaults.provider"},
			{fmt.Errorf("%w: target.runtime_policy must be \"inherit\" or \"pinned\"", session.ErrSubagentInvalidRequest), "invalid_request", `target.runtime_policy must be "inherit" or "pinned"`},
			{&session.SubagentError{Code: "permission_escalation_denied", Message: "Subagent cannot widen permissions: tool compozy__session_stop is outside the caller's budget."}, "permission_escalation_denied", "Subagent cannot widen permissions: tool compozy__session_stop is outside the caller's budget."},
		} {
			result, err := subagentFailure(fmt.Errorf("wrapped: %w", tc.err), "sub-1")
			if err != nil {
				t.Fatal(err)
			}
			var payload struct {
				Error struct{ Code, Message string }
			}
			if err := json.Unmarshal(result.Structured, &payload); err != nil {
				t.Fatal(err)
			}
			if payload.Error.Code != tc.code || payload.Error.Message != tc.message {
				t.Fatalf("failure = %s", result.Structured)
			}
		}
	})
	t.Run("Should expose capability metadata and route status and cancel to the caller", func(t *testing.T) {
		t.Parallel()
		fake := &nativeSubagentServiceStub{}
		fake.capabilities = func(_ context.Context, c session.SubagentCaller) (session.SubagentCapabilities, error) {
			return session.SubagentCapabilities{
				ParentSessionID: c.SessionID,
				Providers: []session.SubagentProviderOption{
					{
						Provider:        "codex",
						ModelsTotal:     611,
						ModelsTruncated: true,
						CanDelegate:     true,
						Models: []session.SubagentModelOption{
							{ID: "gpt", Label: "GPT", ReasoningEfforts: []string{"high"}, Speeds: []string{"normal"}},
						},
					},
				},
			}, nil
		}
		fake.status = func(_ context.Context, c session.SubagentCaller, id string) (session.Subagent, error) {
			if c.SessionID != "parent" || id != "sub" {
				t.Fatalf("status caller/id = %#v/%s", c, id)
			}
			return session.Subagent{
				ID:              id,
				Status:          "completed",
				Result:          new("answer"),
				ResultTruncated: true,
				Delivery:        "acknowledged",
			}, nil
		}
		fake.cancel = func(_ context.Context, a session.SubagentActor, id, reason string) (session.SubagentCancelOutcome, error) {
			if a.Kind != "agent" || a.Caller == nil || a.Caller.SessionID != "parent" || reason != "done" {
				t.Fatalf("cancel = %#v %q", a, reason)
			}
			return session.SubagentCancelOutcome{ID: id, Status: "cancel_requested"}, nil
		}
		n := &daemonNativeTools{
			deps: &daemonNativeToolsDeps{
				Subagents:  func() session.SubagentService { return fake },
				Workspaces: nativeTestWorkspaceService(t),
				Sessions: &apitest.StubSessionManager{
					ActivePromptRunFn: func(context.Context, string) (session.PromptRunIdentity, error) {
						return session.PromptRunIdentity{
							SessionID:   "parent",
							WorkspaceID: "ws",
							RunID:       "run",
							Generation:  1,
						}, nil
					},
					StatusFn: func(context.Context, string) (*session.Info, error) {
						return &session.Info{ID: "parent", WorkspaceID: "ws", State: session.StateActive}, nil
					},
				},
			},
		}
		for _, tc := range []struct {
			id          toolspkg.ToolID
			input, want string
		}{
			{toolspkg.ToolIDSubagentCapabilities, `{}`, `"reasoning_efforts":["high"]`},
			{toolspkg.ToolIDSubagentStatus, `{"subagent_id":"sub"}`, `"delivery":"acknowledged"`},
			{toolspkg.ToolIDSubagentCancel, `{"subagent_id":"sub","reason":"done"}`, `"status":"cancel_requested"`},
		} {
			result, err := n.subagentToolBindings()[tc.id].call(
				t.Context(),
				toolspkg.Scope{SessionID: "parent", WorkspaceID: "ws"},
				toolspkg.CallRequest{
					ToolID: tc.id, TurnID: "turn", Input: json.RawMessage(tc.input), View: toolspkg.ResultViewFull,
				},
			)
			if err != nil {
				t.Fatal(err)
			}
			requireNativeStructuredContains(t, result, []byte(tc.want))
			if tc.id == toolspkg.ToolIDSubagentCapabilities {
				requireNativeStructuredContains(t, result, []byte(`"models_total":611`))
				requireNativeStructuredContains(t, result, []byte(`"models_truncated":true`))
			}
		}
	})
}

type nativeSubagentServiceStub struct {
	session.SubagentService
	capabilities func(context.Context, session.SubagentCaller) (session.SubagentCapabilities, error)
	delegate     func(context.Context, session.SubagentRequest) (session.Subagent, error)
	status       func(context.Context, session.SubagentCaller, string) (session.Subagent, error)
	cancel       func(context.Context, session.SubagentActor, string, string) (session.SubagentCancelOutcome, error)
	get          func(context.Context, string, string) (session.Subagent, error)
	delete       func(context.Context, session.SubagentActor, string, string, session.SubagentDeleteOptions) error
	archive      func(context.Context, session.SubagentActor, string, string, bool) (session.Subagent, error)
	rename       func(context.Context, session.SubagentActor, string, string, string) (session.Subagent, error)
}

var _ session.SubagentService = (*nativeSubagentServiceStub)(nil)

func (s *nativeSubagentServiceStub) PermissionLimit(
	_ context.Context, parent *session.Info, _ session.SubagentTarget,
) (session.SubagentPermissionLimit, error) {
	return session.SubagentPermissionLimit{Mode: compozyconfig.PermissionMode(parent.EffectivePermissions)}, nil
}

func (s *nativeSubagentServiceStub) Capabilities(
	c context.Context,
	r session.SubagentCaller,
) (session.SubagentCapabilities, error) {
	return s.capabilities(c, r)
}
func (s *nativeSubagentServiceStub) Delegate(c context.Context, r session.SubagentRequest) (session.Subagent, error) {
	return s.delegate(c, r)
}

func (s *nativeSubagentServiceStub) Status(
	c context.Context,
	r session.SubagentCaller,
	id string,
) (session.Subagent, error) {
	return s.status(c, r, id)
}

func (s *nativeSubagentServiceStub) Cancel(
	c context.Context,
	a session.SubagentActor,
	id, reason string,
) (session.SubagentCancelOutcome, error) {
	return s.cancel(c, a, id, reason)
}

func (s *nativeSubagentServiceStub) Get(c context.Context, workspace, id string) (session.Subagent, error) {
	return s.get(c, workspace, id)
}

func (s *nativeSubagentServiceStub) Delete(
	c context.Context, actor session.SubagentActor, workspace, id string, opts session.SubagentDeleteOptions,
) error {
	return s.delete(c, actor, workspace, id, opts)
}

func (s *nativeSubagentServiceStub) SetArchived(
	c context.Context, actor session.SubagentActor, workspace, id string, archive bool,
) (session.Subagent, error) {
	return s.archive(c, actor, workspace, id, archive)
}

func (s *nativeSubagentServiceStub) Rename(
	c context.Context, actor session.SubagentActor, workspace, id, title string,
) (session.Subagent, error) {
	return s.rename(c, actor, workspace, id, title)
}

func TestNativeSubagentPermissionBoundary(t *testing.T) {
	t.Run("Should fail closed for an unknown parent permission mode", func(t *testing.T) {
		t.Parallel()
		n := &daemonNativeTools{deps: &daemonNativeToolsDeps{Sessions: &apitest.StubSessionManager{
			StatusFn: func(context.Context, string) (*session.Info, error) {
				return &session.Info{EffectivePermissions: "unknown"}, nil
			},
		}}}
		err := n.validateSubagentPermissions(
			t.Context(),
			session.SubagentRequest{PermissionMode: compozyconfig.PermissionModeDenyAll},
		)
		detail, ok := errors.AsType[*session.SubagentError](err)
		if !ok || detail.Code != "permission_escalation_denied" {
			t.Fatalf("error = %v", err)
		}
	})
	t.Run("Should reject wider permissions before calling the service", func(t *testing.T) {
		t.Parallel()
		n := &daemonNativeTools{
			deps: &daemonNativeToolsDeps{
				Sessions: &apitest.StubSessionManager{StatusFn: func(context.Context, string) (*session.Info, error) {
					return &session.Info{
						EffectivePermissions: "approve-reads",
						Lineage: &store.SessionLineage{
							PermissionPolicy: store.FreezePermissionPolicy(store.SessionPermissionPolicy{
								Tools:  []string{"compozy__session_history"},
								Skills: []string{"review"},
							}),
						},
					}, nil
				}},
			},
		}
		for _, req := range []session.SubagentRequest{
			{PermissionMode: compozyconfig.PermissionModeApproveAll},
			{Narrowing: &session.SubagentPermissionNarrowing{Tools: []string{"compozy__session_stop"}}},
			{Narrowing: &session.SubagentPermissionNarrowing{MCPServers: []string{"external"}}},
			{Narrowing: &session.SubagentPermissionNarrowing{WorkspacePaths: []string{"/other"}}},
		} {
			err := n.validateSubagentPermissions(t.Context(), req)
			detail, ok := errors.AsType[*session.SubagentError](err)
			if !ok || detail.Code != "permission_escalation_denied" {
				t.Fatalf("permission error = %v", err)
			}
		}
		if err := n.validateSubagentPermissions(
			t.Context(),
			session.SubagentRequest{
				PermissionMode: compozyconfig.PermissionModeDenyAll,
				Narrowing:      &session.SubagentPermissionNarrowing{Tools: []string{}, Skills: []string{"review"}},
			},
		); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("Should compare the requested mode with the child's level in an instance lineage", func(t *testing.T) {
		t.Parallel()
		limiter := &subagentLimitStub{limit: session.SubagentPermissionLimit{
			Mode: compozyconfig.PermissionModeApproveReads, ChildOwnsLevel: true,
		}}
		n := &daemonNativeTools{deps: &daemonNativeToolsDeps{
			Sessions: &apitest.StubSessionManager{
				StatusFn: func(context.Context, string) (*session.Info, error) {
					return &session.Info{EffectivePermissions: "approve-all"}, nil
				},
			},
			Subagents: func() session.SubagentService { return limiter },
		}}
		err := n.validateSubagentPermissions(
			t.Context(), session.SubagentRequest{PermissionMode: compozyconfig.PermissionModeApproveAll},
		)
		detail, ok := errors.AsType[*session.SubagentError](err)
		if !ok || detail.Code != "permission_escalation_denied" {
			t.Fatalf("error = %v", err)
		}
		if err := n.validateSubagentPermissions(
			t.Context(), session.SubagentRequest{PermissionMode: compozyconfig.PermissionModeApproveReads},
		); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("Should reject an idle caller even with a stale turn id", func(t *testing.T) {
		t.Parallel()
		n := &daemonNativeTools{
			deps: &daemonNativeToolsDeps{
				Sessions:   nativeTestSessionManager("ws"),
				Workspaces: nativeTestWorkspaceService(t),
			},
		}
		_, err := n.subagentCaller(
			t.Context(),
			toolspkg.Scope{SessionID: "parent", WorkspaceID: "ws"},
			toolspkg.CallRequest{ToolID: toolspkg.ToolIDSubagentCapabilities, TurnID: "stale"},
		)
		if !errors.Is(err, session.ErrSubagentParentNotActive) {
			t.Fatalf("idle caller = %v", err)
		}
	})
}

func TestNativeSubagentHostedCaller(t *testing.T) {
	for _, tc := range []struct {
		name       string
		run        string
		generation int64
		captured   string
		approved   bool
		wantTurn   string
	}{
		{name: "Should resolve the current turn from the bound hosted run", run: "run", generation: 2, wantTurn: "active-turn"},
		{name: "Should reject a stale hosted run", run: "old-run", generation: 2},
		{name: "Should reject a stale hosted generation", run: "run", generation: 1},
		{name: "Should reject an unbound hosted call"},
		{
			name: "Should reject a captured cancel from a replaced run",
			run:  "old-run", generation: 2, captured: "old-turn",
		},
		{
			name: "Should reject a captured cancel from a stale generation",
			run:  "run", generation: 1, captured: "old-turn",
		},
		{
			name: "Should preserve the held turn for an approved cancel",
			run:  "old-run", generation: 1, captured: "old-turn", approved: true, wantTurn: "old-turn",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			adapter := &daemonNativeTools{deps: &daemonNativeToolsDeps{
				Workspaces: nativeTestWorkspaceService(t),
				Sessions: &apitest.StubSessionManager{
					StatusFn: func(context.Context, string) (*session.Info, error) {
						return &session.Info{
							ID:          "parent",
							ProfileID:   store.DefaultProfileID,
							WorkspaceID: "ws",
							AgentName:   "caller-agent",
							State:       session.StateActive,
							Liveness: &store.SessionLivenessMeta{
								Activity: &store.SessionActivityMeta{TurnID: "active-turn"},
							},
						}, nil
					},
					ActivePromptRunFn: func(context.Context, string) (session.PromptRunIdentity, error) {
						return session.PromptRunIdentity{
							SessionID:   "parent",
							WorkspaceID: "ws",
							RunID:       "run",
							Generation:  2,
						}, nil
					},
				},
			}}
			scope := toolspkg.Scope{
				SessionID:   "parent",
				WorkspaceID: "ws",
				ProfileID:   store.DefaultProfileID,
				AgentName:   "caller-agent",
				RunID:       tc.run,
				Generation:  tc.generation,
			}
			req := toolspkg.CallRequest{ToolID: toolspkg.ToolIDSubagentDelegate, ToolCallID: "hosted-call"}
			if tc.captured != "" {
				req.ToolID = toolspkg.ToolIDSubagentCancel
				req.TurnID = tc.captured
				req.Input = json.RawMessage(`{"subagent_id":"sub"}`)
			}
			if tc.approved {
				req.CorrelationID = "apr_1"
				requireHeldSubagentCancel(t, adapter.deps, scope, &req, tc.wantTurn)
				return
			}
			caller, err := adapter.subagentCaller(t.Context(), scope, req)
			if tc.wantTurn != "" {
				if err != nil || caller.TurnID != tc.wantTurn || caller.ToolCallID != "hosted-call" {
					t.Fatalf("hosted caller = %#v, error = %v", caller, err)
				}
			} else if !errors.Is(err, session.ErrSubagentParentNotActive) {
				t.Fatalf("hosted caller error = %v", err)
			}
		})
	}
}

func requireHeldSubagentCancel(
	t *testing.T,
	deps *daemonNativeToolsDeps,
	scope toolspkg.Scope,
	req *toolspkg.CallRequest,
	wantTurn string,
) {
	t.Helper()
	svc := &nativeSubagentServiceStub{}
	svc.cancel = func(_ context.Context, actor session.SubagentActor, id, _ string) (session.SubagentCancelOutcome, error) {
		if actor.Caller == nil || actor.Caller.TurnID != wantTurn || actor.Caller.ToolCallID != req.ToolCallID {
			t.Fatalf("approved cancel caller = %#v, want held turn %q", actor.Caller, wantTurn)
		}
		return session.SubagentCancelOutcome{ID: id, Status: "cancel_requested"}, nil
	}
	deps.Subagents = func() session.SubagentService { return svc }
	registry := newDaemonNativeRegistryWithPolicyResolverAndWorkspaceAccess(
		t, deps, toolspkg.NewStaticPolicyInputResolver(nativeApproveAllPolicyInputs()), nil,
		toolspkg.WithApprovalBridge(&terminalApprovalCapture{}),
	)
	ctx := withHeldNativeRun(t.Context(), scope, *req)
	result, err := toolspkg.DispatchApproved(ctx, registry, scope, *req,
		func(context.Context, func() error) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	requireNativeStructuredContains(t, result, []byte(`"status":"cancel_requested"`))
}

// originNativeSessionManager models the session manager's message-origin contract: self-target and the
// hop limit refuse, a rate-limited pair refuses with the typed budget error, and an accepted send is
// stamped from the sender's status one hop deeper. The hop model itself is owned by the session suite.
type originNativeSessionManager struct {
	core.SessionManager
	hop         int
	rateLimited bool
}

var _ nativeSessionMessageOriginBuilder = originNativeSessionManager{}

func (m originNativeSessionManager) SessionMessageOrigin(
	ctx context.Context,
	req session.MessageOriginRequest,
) (*acp.PromptOriginMeta, error) {
	switch {
	case req.SenderSessionID == req.TargetSessionID:
		return nil, session.ErrSessionMessageSelfTarget
	case m.hop >= compozyconfig.DefaultSessionMessageHops:
		return nil, session.ErrSessionMessageHopLimit
	case m.rateLimited:
		return nil, &session.MessageRateLimitError{
			TargetSessionID: req.TargetSessionID, Limit: 30, Window: 10 * time.Minute, RetryAfter: time.Minute,
		}
	}
	sender, err := m.Status(ctx, req.SenderSessionID)
	if err != nil {
		return nil, err
	}
	return &acp.PromptOriginMeta{
		Kind: acp.PromptOriginKindSession, SessionID: req.SenderSessionID, WorkspaceID: sender.WorkspaceID,
		AgentName: req.AgentName, TitleAtSend: sender.Name, Hop: m.hop + 1,
		NotifyOnComplete: req.NotifyOnComplete, InReplyTo: req.InReplyTo,
	}, nil
}

type replayNativeSessionManager struct {
	originNativeSessionManager
	admitted bool
	receipt  *acp.PromptOriginMeta
}

var _ nativeSessionReplayReader = replayNativeSessionManager{}

func (m replayNativeSessionManager) PromptAdmissionReplayOrigin(
	context.Context, string, string, string, string,
) (bool, *acp.PromptOriginMeta, error) {
	return m.admitted, acp.ClonePromptOriginMeta(m.receipt), nil
}

// Invariant: a retry of an admitted send reaches its original receipt even when a new send would now be
// refused; only the sender that admitted it may replay. Owner: native session_prompt suite (review: replay).
func TestNativeSessionPromptReplay(t *testing.T) {
	t.Parallel()
	own := &acp.PromptOriginMeta{
		Kind:        acp.PromptOriginKindSession,
		SessionID:   "sender",
		WorkspaceID: "ws-origin",
		Hop:         3,
	}
	other := &acp.PromptOriginMeta{
		Kind:        acp.PromptOriginKindSession,
		SessionID:   "other",
		WorkspaceID: "ws-origin",
		Hop:         3,
	}
	for _, tc := range []struct {
		name     string
		target   string
		hop      int
		admitted bool
		receipt  *acp.PromptOriginMeta
		code     toolspkg.ErrorCode
		wantHop  int
	}{
		{"Should replay a pre-upgrade self-send receipt", "sender", 0, true, nil, "", 0},
		{"Should replay an admitted send after a steer raised the hop", "target", 8, true, own, "", 3},
		{"Should keep refusing a new send at the hop limit", "target", 8, false, nil,
			toolspkg.ErrorCodeSessionMessageHopLimit, 0},
		{"Should not replay another sender's receipt", "target", 8, true, other,
			toolspkg.ErrorCodeSessionMessageHopLimit, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var got *session.SendPromptOpts
			base := nativeTestSessionManager("ws-origin")
			base.StatusFn = func(_ context.Context, id string) (*session.Info, error) {
				return &session.Info{
					ID: id, ProfileID: store.DefaultProfileID, Name: "Sender title", WorkspaceID: "ws-origin",
					AgentName: "coder", State: session.StateActive,
				}, nil
			}
			base.SendPromptFn = func(_ context.Context, _ string, opts session.SendPromptOpts) (session.SendPromptResult, error) {
				got = &opts
				return session.SendPromptResult{Status: "accepted", MessageID: opts.MessageID, Replayed: true}, nil
			}
			registry := newDaemonNativeRegistry(
				t,
				&daemonNativeToolsDeps{
					Sessions: replayNativeSessionManager{
						originNativeSessionManager: originNativeSessionManager{SessionManager: base, hop: tc.hop},
						admitted:                   tc.admitted,
						receipt:                    tc.receipt,
					},
					Workspaces: nativeTestWorkspaceService(t),
				},
				nativeApproveAllPolicyInputs(),
			)
			input, err := json.Marshal(map[string]any{
				"workspace": "ws-origin", "session_id": tc.target, "message": "Q?",
				"message_id": "msg", "idempotency_key": "key",
			})
			if err != nil {
				t.Fatal(err)
			}
			_, err = registry.Call(
				t.Context(),
				toolspkg.Scope{SessionID: "sender", WorkspaceID: "ws-origin", AgentName: "coder"},
				toolspkg.CallRequest{ToolID: toolspkg.ToolIDSessionPrompt, Input: input},
			)
			if tc.code != "" {
				requireToolCode(t, err, tc.code)
				if got != nil {
					t.Fatal("refused send reached admission")
				}
				return
			}
			if err != nil || got == nil {
				t.Fatalf("replay = %v, %v", got, err)
			}
			if tc.receipt == nil {
				if got.Origin != nil {
					t.Fatalf("pre-origin receipt replayed with origin %+v", got.Origin)
				}
				return
			}
			if got.Origin == nil || got.Origin.SessionID != "sender" || got.Origin.Hop != tc.wantHop {
				t.Fatalf("replay origin = %+v, want the frozen receipt origin", got.Origin)
			}
		})
	}
}

// UT-008 UT-009 UT-010 UT-011: trusted scope owns attribution, self-target refusal, and hop limits.
func TestNativeSessionPromptOrigin(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		operator bool
		target   string
		hop      int
		code     toolspkg.ErrorCode
		notify   bool
	}{
		{"Should stamp agent scope and notify", false, "target", 0, "", true},
		{"Should admit the eighth hop", false, "target", 7, "", true},
		{"Should reject the ninth hop", false, "target", 8, toolspkg.ErrorCodeSessionMessageHopLimit, true},
		{"Should reject self targeting", false, "sender", 0, toolspkg.ErrorCodeInvalidRequest, true},
		{"Should leave operator prompts unattributed", true, "target", 0, "", false},
		{"Should refuse operator reply notifications", true, "target", 0, toolspkg.ErrorCodeInvalidRequest, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var got *session.SendPromptOpts
			base := nativeTestSessionManager("ws-origin")
			base.StatusFn = func(_ context.Context, id string) (*session.Info, error) {
				return &session.Info{
					ID:          id,
					ProfileID:   store.DefaultProfileID,
					Name:        "Sender title",
					WorkspaceID: "ws-origin",
					AgentName:   "coder",
					State:       session.StateActive,
				}, nil
			}
			base.SendPromptFn = func(_ context.Context, _ string, opts session.SendPromptOpts) (session.SendPromptResult, error) {
				got = &opts
				return session.SendPromptResult{Status: "accepted", MessageID: opts.MessageID}, nil
			}
			registry := newDaemonNativeRegistry(
				t,
				&daemonNativeToolsDeps{
					Sessions:   originNativeSessionManager{SessionManager: base, hop: tc.hop},
					Workspaces: nativeTestWorkspaceService(t),
				},
				nativeApproveAllPolicyInputs(),
			)
			input, err := json.Marshal(
				map[string]any{
					"workspace":          "ws-origin",
					"session_id":         tc.target,
					"message":            "Q?",
					"message_id":         "msg",
					"idempotency_key":    "key",
					"notify_on_complete": tc.notify,
				},
			)
			if err != nil {
				t.Fatal(err)
			}
			_, err = registry.Call(
				t.Context(),
				toolspkg.Scope{
					SessionID:   "sender",
					WorkspaceID: "ws-origin",
					AgentName:   "coder",
					Operator:    tc.operator,
				},
				toolspkg.CallRequest{ToolID: toolspkg.ToolIDSessionPrompt, Input: input},
			)
			if err != nil {
				t.Logf("native cause: %v", errors.Unwrap(err))
			}
			if tc.code != "" {
				requireToolCode(t, err, tc.code)
				if tc.operator && !strings.Contains(err.Error(), "notify_on_complete requires an agent session") {
					t.Fatal(err)
				}
				if got != nil {
					t.Fatal("rejected message admitted")
				}
				return
			}
			if err != nil || got == nil {
				t.Fatal(got, err)
			}
			if tc.operator {
				if got.Origin != nil {
					t.Fatal(got.Origin)
				}
				return
			}
			if got.Origin == nil || got.Origin.SessionID != "sender" || got.Origin.WorkspaceID != "ws-origin" ||
				got.Origin.TitleAtSend != "Sender title" ||
				got.Origin.AgentName != "coder" ||
				got.Origin.Hop != tc.hop+1 ||
				!got.NotifyOnComplete {
				t.Fatal(got)
			}
		})
	}
}

// Invariant: the native send maps the session message budget to message_rate_limited, carries in_reply_to
// into the stamped origin and supersede into admission, and refuses in_reply_to and supersede from operator scope.
// Owner: native session_prompt suite.
func TestNativeSessionPromptMessageGuards(t *testing.T) {
	t.Parallel()
	// Invariant: the native refusal carries the successor in its serialized error details.
	// Owner: daemon session_prompt boundary. Suite: TestNativeSessionPromptMessageGuards.
	t.Run("Should serialize the current successor when a source refuses new work", func(t *testing.T) {
		t.Parallel()
		base := nativeTestSessionManager("ws-origin")
		base.SendPromptFn = func(context.Context, string, session.SendPromptOpts) (session.SendPromptResult, error) {
			return session.SendPromptResult{}, &store.SessionReplacedError{SuccessorID: "sess-current"}
		}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Sessions: base, Workspaces: nativeTestWorkspaceService(t),
		}, nativeApproveAllPolicyInputs())
		_, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true, WorkspaceID: "ws-origin"},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSessionPrompt,
				Input: json.RawMessage(
					`{"workspace":"ws-origin","session_id":"target","message":"Hello","idempotency_key":"replacement","message_id":"replacement"}`,
				),
			},
		)
		requireToolCode(t, err, "session_replaced")
		body, err := json.Marshal(core.ToolErrorResponseForError(err, 409, false))
		if err != nil {
			t.Fatal(err)
		}
		var response struct {
			Error struct {
				Details map[string]string `json:"details"`
			} `json:"error"`
		}
		if err := json.Unmarshal(
			body,
			&response,
		); err != nil ||
			response.Error.Details["successor_session_id"] != "sess-current" {
			t.Fatalf("native error = %s, %v", body, err)
		}
	})
	for _, tc := range []struct {
		name        string
		operator    bool
		rateLimited bool
		omitReply   bool
		code        toolspkg.ErrorCode
	}{
		{name: "Should refuse an exhausted sender budget with message_rate_limited", rateLimited: true,
			code: toolspkg.ErrorCodeSessionMessageRateLimited},
		{name: "Should carry in_reply_to and supersede through admission"},
		{name: "Should refuse in_reply_to from operator scope", operator: true,
			code: toolspkg.ErrorCodeInvalidRequest},
		{name: "Should refuse supersede from operator scope", operator: true, omitReply: true,
			code: toolspkg.ErrorCodeInvalidRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var got *session.SendPromptOpts
			base := nativeTestSessionManager("ws-origin")
			base.StatusFn = func(_ context.Context, id string) (*session.Info, error) {
				return &session.Info{
					ID: id, ProfileID: store.DefaultProfileID, Name: "Sender title", WorkspaceID: "ws-origin",
					AgentName: "coder", State: session.StateActive,
				}, nil
			}
			base.SendPromptFn = func(_ context.Context, _ string, opts session.SendPromptOpts) (session.SendPromptResult, error) {
				got = &opts
				return session.SendPromptResult{Status: "accepted", MessageID: opts.MessageID}, nil
			}
			registry := newDaemonNativeRegistry(
				t,
				&daemonNativeToolsDeps{
					Sessions: originNativeSessionManager{
						SessionManager: base, hop: 2, rateLimited: tc.rateLimited,
					},
					Workspaces: nativeTestWorkspaceService(t),
				},
				nativeApproveAllPolicyInputs(),
			)
			fields := map[string]any{
				"workspace": "ws-origin", "session_id": "target", "message": "Approved.",
				"message_id": "msg", "idempotency_key": "key", "in_reply_to": "msg-plan", "supersede": true,
			}
			if tc.omitReply {
				delete(fields, "in_reply_to")
			}
			input, err := json.Marshal(fields)
			if err != nil {
				t.Fatal(err)
			}
			_, err = registry.Call(
				t.Context(),
				toolspkg.Scope{
					SessionID: "sender", WorkspaceID: "ws-origin", AgentName: "coder", Operator: tc.operator,
				},
				toolspkg.CallRequest{ToolID: toolspkg.ToolIDSessionPrompt, Input: input},
			)
			if tc.code != "" {
				requireToolCode(t, err, tc.code)
				if got != nil {
					t.Fatal("refused send reached admission")
				}
				return
			}
			if err != nil || got == nil {
				t.Fatalf("send = %v, %v", got, err)
			}
			if got.Origin == nil || got.Origin.InReplyTo != "msg-plan" || got.Origin.Hop != 3 || !got.Supersede {
				t.Fatalf("send opts = %+v origin = %+v, want in_reply_to and supersede carried", got, got.Origin)
			}
		})
	}
}

type nativeLayoutSessions struct {
	apitest.StubSessionManager
	calls []string
	scope store.SessionLayoutScope
}

func (s *nativeLayoutSessions) folders(call string, scope store.SessionLayoutScope) []store.SessionFolder {
	s.calls = append(s.calls, call)
	s.scope = scope
	return []store.SessionFolder{{ID: "sfold-1", Name: "Release", SessionCount: 2}}
}

func (s *nativeLayoutSessions) ListSessionFolders(
	_ context.Context,
	scope store.SessionLayoutScope,
) ([]store.SessionFolder, error) {
	return s.folders("list", scope), nil
}

func (s *nativeLayoutSessions) CreateSessionFolder(
	_ context.Context,
	scope store.SessionLayoutScope,
	name string,
) (store.SessionFolder, error) {
	return s.folders("create "+name, scope)[0], nil
}

func (s *nativeLayoutSessions) RenameSessionFolder(
	_ context.Context,
	scope store.SessionLayoutScope,
	folderID string,
	name string,
) (store.SessionFolder, error) {
	return s.folders("rename "+folderID+" "+name, scope)[0], nil
}

func (s *nativeLayoutSessions) DeleteSessionFolder(
	_ context.Context,
	scope store.SessionLayoutScope,
	folderID string,
) error {
	s.folders("delete "+folderID, scope)
	return nil
}

func (s *nativeLayoutSessions) ReorderSessionFolders(
	_ context.Context,
	scope store.SessionLayoutScope,
	folderIDs []string,
) ([]store.SessionFolder, error) {
	return s.folders("reorder-folders "+strings.Join(folderIDs, ","), scope), nil
}

func (s *nativeLayoutSessions) MoveSession(
	_ context.Context,
	scope store.SessionLayoutScope,
	sessionID string,
	folderID string,
) error {
	s.folders("move "+sessionID+" "+folderID, scope)
	return nil
}

func (s *nativeLayoutSessions) ReorderSessions(
	_ context.Context,
	scope store.SessionLayoutScope,
	folderID string,
	sessionIDs []string,
) error {
	if len(sessionIDs) == 0 {
		return fmt.Errorf("%w: session order is empty", store.ErrSessionLayoutInvalid)
	}
	s.folders("reorder-sessions "+folderID+" "+strings.Join(sessionIDs, ","), scope)
	return nil
}

func (s *nativeLayoutSessions) ReorderPinnedSessions(
	_ context.Context,
	scope store.SessionLayoutScope,
	sessionIDs []string,
) error {
	s.folders("reorder-pinned "+strings.Join(sessionIDs, ","), scope)
	return nil
}

func TestNativeSessionLayoutTools(t *testing.T) {
	t.Parallel()

	t.Run("Should report an unavailable label store as a backend failure", func(t *testing.T) {
		t.Parallel()
		registry := newDaemonNativeRegistry(
			t,
			&daemonNativeToolsDeps{Sessions: &session.Manager{}},
			nativeApproveAllPolicyInputs(),
		)
		_, err := registry.Call(t.Context(), toolspkg.Scope{ProfileID: store.DefaultProfileID}, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDSessionLabelCatalog, Input: json.RawMessage(`{}`),
		})
		if !errors.Is(err, toolspkg.ErrToolUnavailable) ||
			!strings.Contains(err.Error(), "session_labels_unavailable") {
			t.Fatalf("catalog without storage = %v, want unavailable", err)
		}
	})

	t.Run("Should manage folders and manual order in the caller profile and workspace", func(t *testing.T) {
		t.Parallel()
		workspace := workspacepkg.Workspace{ID: "ws-1", RootDir: "/workspace/compozy", Name: "compozy"}
		workspaces := apitest.StubWorkspaceService{
			GetFn: func(_ context.Context, ref string) (workspacepkg.Workspace, error) {
				if ref != "ws-1" {
					return workspacepkg.Workspace{}, workspacepkg.ErrWorkspaceNotFound
				}
				return workspace, nil
			},
			ResolveFn: func(_ context.Context, ref string) (workspacepkg.ResolvedWorkspace, error) {
				if ref != "ws-1" {
					return workspacepkg.ResolvedWorkspace{}, workspacepkg.ErrWorkspaceNotFound
				}
				return workspacepkg.ResolvedWorkspace{Workspace: workspace, WorkspaceID: "ws-1"}, nil
			},
		}
		sessions := &nativeLayoutSessions{}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Sessions:   sessions,
			Workspaces: workspaces,
		}, nativeApproveAllPolicyInputs())

		for _, tc := range []struct {
			id    toolspkg.ToolID
			input string
			want  string
		}{
			{toolspkg.ToolIDSessionFolderCreate, `{"workspace":"ws-1","name":"Release"}`, `"folder":{`},
			{toolspkg.ToolIDSessionFolderRename, `{"workspace":"ws-1","folder_id":"sfold-1","name":"Shipped"}`,
				`"folder":{`},
			{toolspkg.ToolIDSessionFolderReorder, `{"workspace":"ws-1","folder_ids":["sfold-1"]}`, `"folders":[`},
			{toolspkg.ToolIDSessionMove, `{"workspace":"ws-1","session_id":"sess-1","folder_id":"sfold-1"}`,
				`"session_count":2`},
			{toolspkg.ToolIDSessionReorder, `{"workspace":"ws-1","folder_id":"sfold-1","session_ids":["sess-2","sess-1"]}`,
				`"folders":[`},
			{toolspkg.ToolIDSessionFolderDelete, `{"workspace":"ws-1","folder_id":"sfold-1"}`, `"folders":[`},
			{toolspkg.ToolIDSessionFolderList, `{"workspace":"ws-1"}`, `"name":"Release"`},
		} {
			result, err := registry.Call(t.Context(), toolspkg.Scope{Operator: true}, toolspkg.CallRequest{
				ToolID: tc.id, Input: json.RawMessage(tc.input),
			})
			if err != nil {
				t.Fatalf("Registry.Call(%s) error = %v", tc.id, err)
			}
			requireNativeStructuredContains(t, result, []byte(tc.want))
		}
		if sessions.scope.WorkspaceID != "ws-1" || sessions.scope.ProfileID != store.DefaultProfileID {
			t.Fatalf("layout scope = %#v, want ws-1 in the default profile", sessions.scope)
		}
		for _, want := range []string{
			"create Release", "rename sfold-1 Shipped", "reorder-folders sfold-1", "move sess-1 sfold-1",
			"reorder-sessions sfold-1 sess-2,sess-1", "delete sfold-1",
		} {
			if !slices.Contains(sessions.calls, want) {
				t.Fatalf("layout calls = %#v, missing %q", sessions.calls, want)
			}
		}
		callsBefore := len(sessions.calls)
		_, err := registry.Call(t.Context(), toolspkg.Scope{Operator: true}, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDSessionMove,
			Input:  json.RawMessage(`{"workspace":"ws-foreign","session_id":"sess-1"}`),
		})
		if !errors.Is(err, workspacepkg.ErrWorkspaceNotFound) {
			t.Fatalf("session_move into an unknown workspace error = %v, want workspace not found", err)
		}
		if len(sessions.calls) != callsBefore {
			t.Fatalf("layout calls after denied move = %#v, want no new call", sessions.calls[callsBefore:])
		}
		if sessions.scope.WorkspaceID != "ws-1" {
			t.Fatalf("layout scope after denied move = %#v, want no call outside ws-1", sessions.scope)
		}
	})
}

type nativeWorkspaceLayoutSessions struct {
	apitest.StubSessionManager
	calls   []string
	profile string
}

func (s *nativeWorkspaceLayoutSessions) record(call string, profileID string) {
	s.calls = append(s.calls, call)
	s.profile = profileID
}

func (s *nativeWorkspaceLayoutSessions) WorkspaceLayout(
	_ context.Context,
	profileID string,
) (store.WorkspaceLayout, error) {
	s.record("layout", profileID)
	return store.WorkspaceLayout{
		Folders:    []store.WorkspaceFolder{{ID: "wfold-1", Name: "Clients", WorkspaceCount: 1}},
		Placements: []store.WorkspacePlacement{{WorkspaceID: "", Position: 0}},
	}, nil
}

func (s *nativeWorkspaceLayoutSessions) CreateWorkspaceFolder(
	_ context.Context,
	profileID string,
	name string,
) (store.WorkspaceFolder, error) {
	s.record("create "+name, profileID)
	return store.WorkspaceFolder{ID: "wfold-1", Name: name}, nil
}

func (s *nativeWorkspaceLayoutSessions) RenameWorkspaceFolder(
	_ context.Context,
	profileID string,
	folderID string,
	name string,
) (store.WorkspaceFolder, error) {
	s.record("rename "+folderID+" "+name, profileID)
	return store.WorkspaceFolder{ID: folderID, Name: name}, nil
}

func (s *nativeWorkspaceLayoutSessions) DeleteWorkspaceFolder(_ context.Context, profileID string, id string) error {
	s.record("delete "+id, profileID)
	return nil
}

func (s *nativeWorkspaceLayoutSessions) ReorderWorkspaceFolders(
	_ context.Context,
	profileID string,
	ids []string,
) error {
	s.record("reorder-folders "+strings.Join(ids, ","), profileID)
	return nil
}

func (s *nativeWorkspaceLayoutSessions) MoveWorkspace(
	_ context.Context,
	profileID string,
	workspaceID string,
	folderID string,
) error {
	s.record("move "+workspaceID+"|"+folderID, profileID)
	return nil
}

func (s *nativeWorkspaceLayoutSessions) ReorderWorkspaces(
	_ context.Context,
	profileID string,
	folderID string,
	workspaceIDs []string,
) error {
	s.record("reorder "+folderID+" "+strings.Join(workspaceIDs, ","), profileID)
	return nil
}

func TestNativeWorkspaceLayoutTools(t *testing.T) {
	t.Parallel()

	workspace := workspacepkg.Workspace{ID: "ws-1", RootDir: "/workspace/compozy", Name: "compozy"}
	workspaces := apitest.StubWorkspaceService{
		GetFn: func(_ context.Context, ref string) (workspacepkg.Workspace, error) {
			if ref != "ws-1" && ref != "compozy" {
				return workspacepkg.Workspace{}, workspacepkg.ErrWorkspaceNotFound
			}
			return workspace, nil
		},
		ResolveFn: func(_ context.Context, ref string) (workspacepkg.ResolvedWorkspace, error) {
			if ref != "ws-1" && ref != "compozy" {
				return workspacepkg.ResolvedWorkspace{}, workspacepkg.ErrWorkspaceNotFound
			}
			return workspacepkg.ResolvedWorkspace{Workspace: workspace, WorkspaceID: "ws-1"}, nil
		},
	}
	newRegistry := func(t *testing.T, access string) (*nativeWorkspaceLayoutSessions, *toolspkg.RuntimeRegistry) {
		t.Helper()
		sessions := &nativeWorkspaceLayoutSessions{}
		sessions.StatusFn = func(_ context.Context, id string) (*session.Info, error) {
			workspaceID := "ws-1"
			if id == "sess-user" {
				workspaceID = ""
			}
			return &session.Info{
				ID:                       id,
				WorkspaceID:              workspaceID,
				ProfileID:                store.DefaultProfileID,
				State:                    session.StateActive,
				EffectiveWorkspaceAccess: access,
				EffectivePermissions:     "deny-all",
			}, nil
		}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Sessions: sessions, WorkspaceAccess: testReachPolicy(t, sessions),
			Workspaces: workspaces,
		}, nativeApproveAllPolicyInputs())
		return sessions, registry
	}

	t.Run("Should manage the caller profile's workspace layout and resolve workspace references", func(t *testing.T) {
		t.Parallel()
		sessions, registry := newRegistry(t, "")
		for _, tc := range []struct {
			id    toolspkg.ToolID
			input string
			want  string
		}{
			{toolspkg.ToolIDWorkspaceFolderCreate, `{"name":"Clients"}`, `"folder":{`},
			{toolspkg.ToolIDWorkspaceFolderRename, `{"folder_id":"wfold-1","name":"Partners"}`, `"folder":{`},
			{toolspkg.ToolIDWorkspaceFolderReorder, `{"folder_ids":["wfold-1"]}`, `"placements":[`},
			{toolspkg.ToolIDWorkspaceMove, `{"workspace":"compozy","folder_id":"wfold-1"}`, `"workspace_count":1`},
			{toolspkg.ToolIDWorkspaceReorder, `{"workspace_ids":["@user","compozy"]}`, `"workspace_id":"@user"`},
			{toolspkg.ToolIDWorkspaceFolderDelete, `{"folder_id":"wfold-1"}`, `"folders":[`},
			{toolspkg.ToolIDWorkspaceFolderList, `{}`, `"name":"Clients"`},
		} {
			result, err := registry.Call(t.Context(), toolspkg.Scope{Operator: true}, toolspkg.CallRequest{
				ToolID: tc.id, Input: json.RawMessage(tc.input),
			})
			if err != nil {
				t.Fatalf("Registry.Call(%s) error = %v", tc.id, err)
			}
			requireNativeStructuredContains(t, result, []byte(tc.want))
		}
		for _, want := range []string{
			"create Clients", "rename wfold-1 Partners", "reorder-folders wfold-1", "move ws-1|wfold-1",
			"reorder  ,ws-1", "delete wfold-1",
		} {
			if !slices.Contains(sessions.calls, want) {
				t.Fatalf("layout calls = %#v, missing %q", sessions.calls, want)
			}
		}
		if sessions.profile != store.DefaultProfileID {
			t.Fatalf("layout profile = %q, want the default profile", sessions.profile)
		}
	})

	t.Run("Should move the caller's own workspace when workspace is omitted", func(t *testing.T) {
		t.Parallel()
		sessions, registry := newRegistry(t, "")
		_, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true, WorkspaceID: "ws-1"},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDWorkspaceMove,
				Input:  json.RawMessage(`{"folder_id":"wfold-1"}`),
			},
		)
		if err != nil {
			t.Fatalf("workspace_move without workspace error = %v", err)
		}
		if !slices.Contains(sessions.calls, "move ws-1|wfold-1") {
			t.Fatalf("layout calls = %#v, want the caller workspace moved", sessions.calls)
		}
		_, err = registry.Call(t.Context(), toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{ToolID: toolspkg.ToolIDWorkspaceMove, Input: json.RawMessage(`{}`)})
		requireToolCode(t, err, toolspkg.ErrorCodeInvalidInput)
		// A User-scope session has no bound workspace: its own move targets User.
		_, err = registry.Call(t.Context(), toolspkg.Scope{Operator: true, SessionID: "sess-user"},
			toolspkg.CallRequest{ToolID: toolspkg.ToolIDWorkspaceMove, Input: json.RawMessage(`{}`)})
		if err != nil {
			t.Fatalf("workspace_move from a User-scope session error = %v", err)
		}
		if !slices.Contains(sessions.calls, "move |") {
			t.Fatalf("layout calls = %#v, want User moved to the root", sessions.calls)
		}
	})

	t.Run("Should deny an agent session without the unrestricted grant", func(t *testing.T) {
		t.Parallel()
		sessions, registry := newRegistry(t, "")
		_, err := registry.Call(t.Context(), toolspkg.Scope{SessionID: "sess-agent", WorkspaceID: "ws-1"},
			toolspkg.CallRequest{ToolID: toolspkg.ToolIDWorkspaceFolderCreate, Input: json.RawMessage(`{"name":"X"}`)})
		requireToolCode(t, err, toolspkg.ErrorCodeDenied)
		if len(sessions.calls) != 0 {
			t.Fatalf("layout calls after denial = %#v, want none", sessions.calls)
		}
	})

	t.Run("Should allow an agent session with the unrestricted grant", func(t *testing.T) {
		t.Parallel()
		sessions, registry := newRegistry(t, workspaceaccess.Unrestricted)
		_, err := registry.Call(t.Context(), toolspkg.Scope{SessionID: "sess-agent", WorkspaceID: "ws-1"},
			toolspkg.CallRequest{ToolID: toolspkg.ToolIDWorkspaceFolderList, Input: json.RawMessage(`{}`)})
		if err != nil {
			t.Fatalf("workspace_folder_list with the unrestricted grant error = %v", err)
		}
		if !slices.Equal(sessions.calls, []string{"layout"}) {
			t.Fatalf("layout calls = %#v, want one layout read", sessions.calls)
		}
	})
}

// nativeCleanupSessions records the history-cleanup requests the native tool
// hands the session manager.
type nativeCleanupSessions struct {
	apitest.StubSessionManager
	previews []sessioncleanup.Request
	starts   []sessioncleanup.Request
	// run is the profile's current run; stops counts StopHistoryCleanup calls.
	run   *sessioncleanup.Run
	stops int
}

var _ core.SessionHistoryCleanupManager = (*nativeCleanupSessions)(nil)

func (s *nativeCleanupSessions) PreviewHistoryCleanup(
	_ context.Context,
	request sessioncleanup.Request,
) (sessioncleanup.Plan, error) {
	s.previews = append(s.previews, request)
	return sessioncleanup.Plan{}, nil
}

func (s *nativeCleanupSessions) StartHistoryCleanup(
	_ context.Context,
	request sessioncleanup.Request,
) (sessioncleanup.Run, sessioncleanup.Plan, error) {
	s.starts = append(s.starts, request)
	return sessioncleanup.Run{ID: "run-1", State: sessioncleanup.RunRunning}, sessioncleanup.Plan{}, nil
}

func (s *nativeCleanupSessions) HistoryCleanupRun(string) (sessioncleanup.Run, bool, error) {
	if s.run == nil {
		return sessioncleanup.Run{}, false, nil
	}
	return *s.run, true, nil
}

func (s *nativeCleanupSessions) StopHistoryCleanup(
	_ context.Context,
	_ string,
	runID string,
) (sessioncleanup.Run, error) {
	if s.run == nil || s.run.State != sessioncleanup.RunRunning || s.run.ID != runID {
		return sessioncleanup.Run{}, sessioncleanup.ErrNoActiveRun
	}
	s.stops++
	s.run.State = sessioncleanup.RunStopped
	return *s.run, nil
}

// Invariant (#1717): compozy__session_cleanup reaches every workspace only for
// the operator or a session with unrestricted workspace access, and an empty
// request previews Everything archived 7+ days ago in the caller's workspace
// without starting a run. Status and stop reach the profile's run only for a
// caller that could have started it, so a workspace-bound agent never reads or
// stops another project's cleanup. Owner: the daemon native tool's request resolution.
func TestNativeSessionCleanupTool(t *testing.T) {
	t.Parallel()

	agent := toolspkg.Scope{WorkspaceID: "ws-1", SessionID: "sess-agent", AgentName: "coder"}
	newRegistry := func(t *testing.T, access string) (*nativeCleanupSessions, *toolspkg.RuntimeRegistry) {
		t.Helper()
		sessions := &nativeCleanupSessions{}
		sessions.StatusFn = func(_ context.Context, id string) (*session.Info, error) {
			return &session.Info{
				ID: id, ProfileID: store.DefaultProfileID, WorkspaceID: "ws-1", State: session.StateActive,
				EffectiveWorkspaceAccess: access, EffectivePermissions: "deny-all",
			}, nil
		}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Sessions: sessions, WorkspaceAccess: testReachPolicy(t, sessions),
			Workspaces: nativeTestWorkspaceService(t),
		}, nativeApproveAllPolicyInputs())
		return sessions, registry
	}
	call := func(
		t *testing.T,
		registry *toolspkg.RuntimeRegistry,
		scope toolspkg.Scope,
		input string,
	) (toolspkg.ToolResult, error) {
		t.Helper()
		return registry.Call(t.Context(), scope, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDSessionCleanup, Input: json.RawMessage(input),
		})
	}

	t.Run("Should deny all workspaces to an agent session without unrestricted access", func(t *testing.T) {
		t.Parallel()
		sessions, registry := newRegistry(t, "")
		_, err := call(t, registry, agent, `{"all_workspaces":true}`)
		requireToolReason(t, err, toolspkg.ErrToolDenied, toolspkg.ReasonWorkspaceAccessDenied)
		if len(sessions.previews) != 0 || len(sessions.starts) != 0 {
			t.Fatalf(
				"cleanup calls after denial = previews %#v starts %#v, want none",
				sessions.previews,
				sessions.starts,
			)
		}
	})

	for _, tc := range []struct {
		name   string
		access string
		scope  toolspkg.Scope
	}{
		{name: "an unrestricted agent session", access: workspaceaccess.Unrestricted, scope: agent},
		{name: "the operator", scope: toolspkg.Scope{Operator: true}},
	} {
		t.Run("Should reach all workspaces for "+tc.name, func(t *testing.T) {
			t.Parallel()
			sessions, registry := newRegistry(t, tc.access)
			if _, err := call(t, registry, tc.scope, `{"all_workspaces":true}`); err != nil {
				t.Fatalf("session_cleanup all_workspaces error = %v", err)
			}
			if len(sessions.previews) != 1 || !sessions.previews[0].Scope.AllWorkspaces ||
				sessions.previews[0].Scope.WorkspaceID != "" {
				t.Fatalf("previews = %#v, want one across all workspaces", sessions.previews)
			}
			if len(sessions.starts) != 0 {
				t.Fatalf("starts = %#v, want none for a dry run", sessions.starts)
			}
		})
	}

	for _, tc := range []struct {
		name     string
		runScope sessioncleanup.Scope
	}{
		{
			name:     "another workspace",
			runScope: sessioncleanup.Scope{ProfileID: store.DefaultProfileID, WorkspaceID: "ws-2"},
		},
		{
			name:     "every workspace",
			runScope: sessioncleanup.Scope{ProfileID: store.DefaultProfileID, AllWorkspaces: true},
		},
	} {
		name := "Should hide and keep running a cleanup across " + tc.name + " from a workspace-bound agent"
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			sessions, registry := newRegistry(t, "")
			sessions.run = &sessioncleanup.Run{ID: "run-1", Scope: tc.runScope, State: sessioncleanup.RunRunning}
			for _, action := range []string{toolspkg.SessionCleanupActionStatus, toolspkg.SessionCleanupActionStop} {
				_, err := call(t, registry, agent, `{"action":"`+action+`"}`)
				requireToolReason(t, err, toolspkg.ErrToolDenied, toolspkg.ReasonWorkspaceAccessDenied)
			}
			if sessions.stops != 0 || sessions.run.State != sessioncleanup.RunRunning {
				t.Fatalf("stops = %d, run state = %q, want the run left running", sessions.stops, sessions.run.State)
			}
		})
	}

	t.Run("Should read and stop a cleanup in the caller's own workspace", func(t *testing.T) {
		t.Parallel()
		sessions, registry := newRegistry(t, "")
		sessions.run = &sessioncleanup.Run{
			ID:    "run-1",
			Scope: sessioncleanup.Scope{ProfileID: store.DefaultProfileID, WorkspaceID: "ws-1"},
			State: sessioncleanup.RunRunning,
		}
		result, err := call(t, registry, agent, `{"action":"status"}`)
		if err != nil {
			t.Fatalf("session_cleanup status error = %v", err)
		}
		requireNativeStructuredContains(t, result, []byte(`"id":"run-1"`))
		if _, err := call(t, registry, agent, `{"action":"stop"}`); err != nil {
			t.Fatalf("session_cleanup stop error = %v", err)
		}
		if sessions.stops != 1 {
			t.Fatalf("stops = %d, want 1", sessions.stops)
		}
	})

	t.Run("Should preview Everything archived 7+ days ago in the caller's workspace by default", func(t *testing.T) {
		t.Parallel()
		sessions, registry := newRegistry(t, "")
		before := time.Now().UTC()
		result, err := call(t, registry, agent, `{}`)
		after := time.Now().UTC()
		if err != nil {
			t.Fatalf("session_cleanup default error = %v", err)
		}
		requireNativeStructuredContains(t, result, []byte(`"dry_run":true`))
		if len(sessions.starts) != 0 {
			t.Fatalf("starts = %#v, want none for the default dry run", sessions.starts)
		}
		if len(sessions.previews) != 1 {
			t.Fatalf("previews = %#v, want one", sessions.previews)
		}
		request := sessions.previews[0]
		wantScope := sessioncleanup.Scope{ProfileID: store.DefaultProfileID, WorkspaceID: "ws-1"}
		wantSelection := sessioncleanup.Selection{Everything: true, Children: true, Subagents: true}
		if request.Scope != wantScope || request.Selection != wantSelection {
			t.Fatalf("request scope/selection = %+v / %+v, want %+v / %+v",
				request.Scope, request.Selection, wantScope, wantSelection)
		}
		week := 7 * 24 * time.Hour
		if request.ArchivedBefore == nil ||
			request.ArchivedBefore.Before(before.Add(-week)) || request.ArchivedBefore.After(after.Add(-week)) {
			t.Fatalf("ArchivedBefore = %v, want 7 days before the call", request.ArchivedBefore)
		}
	})
}

// Invariant (#1924): compozy__session_archive_stopped defaults to the caller's
// workspace, hands the caller session to the manager so its thread is skipped
// as caller, returns the report as the HTTP response DTO, and reaches every
// workspace only for the operator or a session with unrestricted workspace
// access, as compozy__session_cleanup does. Owner: the daemon native tool binding.
func TestNativeSessionArchiveStoppedTool(t *testing.T) {
	t.Parallel()

	const callerProfileID = "profile-archive-stopped"
	agent := toolspkg.Scope{WorkspaceID: "ws-1", SessionID: "sess-agent", AgentName: "coder"}
	newRegistry := func(t *testing.T, access string) (*nativeArchiveStoppedSessions, *toolspkg.RuntimeRegistry) {
		t.Helper()
		sessions := &nativeArchiveStoppedSessions{}
		sessions.StatusFn = func(_ context.Context, id string) (*session.Info, error) {
			return &session.Info{
				ID: id, ProfileID: callerProfileID, WorkspaceID: "ws-1", State: session.StateActive,
				EffectiveWorkspaceAccess: access, EffectivePermissions: "deny-all",
			}, nil
		}
		workspaces := nativeTestWorkspaceService(t)
		get := workspaces.GetFn
		workspaces.GetFn = func(ctx context.Context, ref string) (workspacepkg.Workspace, error) {
			workspace, err := get(ctx, ref)
			if err == nil && workspace.ID == "ws-closed" {
				archivedAt := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
				workspace.ArchivedAt = &archivedAt
			}
			return workspace, err
		}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Sessions: sessions, WorkspaceAccess: testReachPolicy(t, sessions),
			Workspaces: workspaces,
		}, nativeApproveAllPolicyInputs())
		return sessions, registry
	}
	call := func(
		t *testing.T,
		registry *toolspkg.RuntimeRegistry,
		scope toolspkg.Scope,
		input string,
	) (toolspkg.ToolResult, error) {
		t.Helper()
		return registry.Call(t.Context(), scope, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDSessionArchiveStopped, Input: json.RawMessage(input),
		})
	}

	t.Run("Should archive the caller's workspace and skip the caller's thread", func(t *testing.T) {
		t.Parallel()
		sessions, registry := newRegistry(t, "")
		result, err := call(t, registry, agent, `{"dry_run":true}`)
		if err != nil {
			t.Fatalf("session_archive_stopped error = %v", err)
		}
		want := session.ArchiveStoppedRequest{
			ProfileID: callerProfileID, WorkspaceID: "ws-1", DryRun: true, CallerSessionID: "sess-agent",
		}
		if len(sessions.requests) != 1 || sessions.requests[0] != want {
			t.Fatalf("requests = %+v, want %+v", sessions.requests, want)
		}
		var payload contract.SessionArchiveStoppedResponse
		if err := json.Unmarshal(result.Structured, &payload); err != nil {
			t.Fatalf("json.Unmarshal(structured) error = %v", err)
		}
		if !payload.DryRun || payload.ArchivedThreadCount != 1 || payload.ArchivedSessionCount != 2 ||
			payload.SkipCounts["caller"] != 1 || len(payload.Skipped) != 1 ||
			payload.Skipped[0].RootID != "sess-agent" || payload.Skipped[0].Reason != "caller" {
			t.Fatalf("payload = %+v, want one archived thread and the caller's thread skipped", payload)
		}
		if want := "would archive 1 thread (2 sessions); skipped 1; failed 0"; result.Preview != want {
			t.Fatalf("preview = %q, want %q", result.Preview, want)
		}
	})

	t.Run("Should deny all workspaces to an agent session without unrestricted access", func(t *testing.T) {
		t.Parallel()
		sessions, registry := newRegistry(t, "")
		_, err := call(t, registry, agent, `{"all_workspaces":true,"dry_run":true}`)
		requireToolReason(t, err, toolspkg.ErrToolDenied, toolspkg.ReasonWorkspaceAccessDenied)
		if len(sessions.requests) != 0 {
			t.Fatalf("requests after denial = %+v, want none", sessions.requests)
		}
	})

	t.Run("Should refuse an archived workspace as not found", func(t *testing.T) {
		t.Parallel()
		sessions, registry := newRegistry(t, "")
		_, err := call(t, registry, toolspkg.Scope{Operator: true}, `{"workspace":"ws-closed","dry_run":true}`)
		if !errors.Is(err, toolspkg.ErrToolInvalidInput) || !strings.Contains(err.Error(), "archived") {
			t.Fatalf("session_archive_stopped(archived workspace) error = %v, want an invalid input", err)
		}
		if len(sessions.requests) != 0 {
			t.Fatalf("requests for an archived workspace = %+v, want none", sessions.requests)
		}
	})

	for _, tc := range []struct {
		name   string
		access string
		scope  toolspkg.Scope
	}{
		{name: "an unrestricted agent session", access: workspaceaccess.Unrestricted, scope: agent},
		{name: "the operator", scope: toolspkg.Scope{Operator: true}},
	} {
		t.Run("Should reach all workspaces for "+tc.name, func(t *testing.T) {
			t.Parallel()
			sessions, registry := newRegistry(t, tc.access)
			if _, err := call(t, registry, tc.scope, `{"all_workspaces":true}`); err != nil {
				t.Fatalf("session_archive_stopped all_workspaces error = %v", err)
			}
			if len(sessions.requests) != 1 || !sessions.requests[0].AllWorkspaces ||
				sessions.requests[0].WorkspaceID != "" || sessions.requests[0].DryRun {
				t.Fatalf("requests = %+v, want one archive across all workspaces", sessions.requests)
			}
		})
	}
}

// nativeArchiveStoppedSessions records the Archive stopped requests the native
// tool hands the session manager and skips the caller's thread like it does.
type nativeArchiveStoppedSessions struct {
	apitest.StubSessionManager
	requests []session.ArchiveStoppedRequest
}

var _ core.SessionArchiveStoppedManager = (*nativeArchiveStoppedSessions)(nil)

func (s *nativeArchiveStoppedSessions) ArchiveStopped(
	_ context.Context,
	request session.ArchiveStoppedRequest,
) (session.ArchiveStoppedReport, error) {
	s.requests = append(s.requests, request)
	report := session.ArchiveStoppedReport{
		DryRun: request.DryRun,
		Archived: []session.ArchiveStoppedThread{{
			RootID: "sess-root", WorkspaceID: "ws-1", SessionIDs: []string{"sess-root", "sess-child"},
		}},
		SkipCounts: map[session.ArchiveStoppedSkipReason]int{},
	}
	if request.CallerSessionID != "" {
		report.SkipCounts[session.ArchiveStoppedSkipCaller] = 1
		report.Skipped = []session.ArchiveStoppedSkip{{
			RootID: request.CallerSessionID, WorkspaceID: "ws-1", Reason: session.ArchiveStoppedSkipCaller,
		}}
	}
	return report, nil
}

func TestDaemonNativeSessionSpawnOrchestration(t *testing.T) {
	t.Parallel()

	const workspaceID = "ws-orchestration"
	const callerID = "sess-caller"
	ttl := time.Date(2026, 8, 16, 18, 0, 0, 0, time.UTC)
	newManager := func(spawn func(*session.SpawnOpts) (*session.Session, error)) *nativeOrchestrationSessionManager {
		base := nativeTestSessionManager(workspaceID)
		base.StatusFn = func(_ context.Context, id string) (*session.Info, error) {
			if strings.TrimSpace(id) != callerID {
				return nil, session.ErrSessionNotFound
			}
			return &session.Info{
				ID: callerID, ProfileID: store.DefaultProfileID, AgentName: "creator",
				WorkspaceID: workspaceID, State: session.StateActive,
			}, nil
		}
		return &nativeOrchestrationSessionManager{
			StubSessionManager: *base,
			spawnFn: func(_ context.Context, opts *session.SpawnOpts) (*session.Session, error) {
				return spawn(opts)
			},
		}
	}
	child := func(opts *session.SpawnOpts) *session.Session {
		return &session.Session{
			ID: "sess-child", AgentName: opts.AgentName, WorkspaceID: workspaceID, WorktreeID: opts.IsolatedWorktreeID,
			State: session.StateActive, Type: session.SessionTypeSpawned,
			Lineage: &store.SessionLineage{
				ParentSessionID: callerID,
				RootSessionID:   callerID,
				SpawnDepth:      1,
				SpawnRole:       "worker",
				TTLExpiresAt:    &ttl,
				PermissionPolicy: store.FreezePermissionPolicy(
					store.SessionPermissionPolicy{Tools: []string{"compozy__read"}},
				),
			},
		}
	}
	scope := toolspkg.Scope{WorkspaceID: workspaceID, SessionID: callerID, AgentName: "creator"}

	// Invariant: a selected profile never changes or invalidates the authenticated spawn parent.
	// Owner: native spawn boundary; canonical suite: TestDaemonNativeSessionSpawnOrchestration.
	t.Run("Should resolve the caller parent after a permitted profile selection", func(t *testing.T) {
		t.Parallel()
		manager := newManager(func(opts *session.SpawnOpts) (*session.Session, error) {
			if opts.ParentSessionID != callerID {
				t.Fatalf("parent = %q", opts.ParentSessionID)
			}
			return child(opts), nil
		})
		manager.spawnWsFn = func(context.Context, string, string) (string, error) { return workspaceID, nil }
		n := &daemonNativeTools{
			deps: &daemonNativeToolsDeps{Sessions: manager, Workspaces: nativeTestWorkspaceService(t)},
		}
		selected := scope
		selected.ProfileID = "selected-profile"
		if _, err := n.sessionSpawn(t.Context(), selected, toolspkg.CallRequest{ToolID: toolspkg.ToolIDSessionSpawn,
			Input: json.RawMessage(`{"agent_name":"worker"}`),
		}); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("Should bind a new worktree, inherit permissions, and send the first prompt", func(t *testing.T) {
		t.Parallel()

		var spawnOpts session.SpawnOpts
		var createOpts worktree.CreateOptions
		var promptReq session.SpawnPromptRequest
		manager := newManager(func(opts *session.SpawnOpts) (*session.Session, error) {
			spawnOpts = *opts
			return child(opts), nil
		})
		manager.spawnWsFn = func(_ context.Context, parent string, ref string) (string, error) {
			if parent != callerID || (ref != "" && ref != workspaceID) {
				t.Fatalf("ResolveSpawnWorkspace(%q, %q), want caller and parent workspace", parent, ref)
			}
			return workspaceID, nil
		}
		manager.spawnPromptFn = func(_ context.Context, req session.SpawnPromptRequest) (session.SendPromptResult, error) {
			promptReq = req
			return session.SendPromptResult{
				MessageID: session.SpawnPromptMessageID(req.ChildSessionID), Status: "accepted",
				ReplyWatch: &session.ReplyWatchRef{ID: "rw-1", State: "armed"},
			}, nil
		}
		worktrees := &nativeWorktreeServiceStub{create: func(
			_ context.Context, ws string, opts worktree.CreateOptions,
		) (*worktree.Worktree, error) {
			if ws != workspaceID {
				t.Fatalf("CreateReady() workspace = %q, want %q", ws, workspaceID)
			}
			createOpts = opts
			return &worktree.Worktree{
				ID:          "wt-new",
				Name:        "feature-auth",
				Branch:      "feat/auth",
				Path:        "/wt/feature-auth",
				CreatedHead: "abc123",
			}, nil
		}}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Sessions: manager, Workspaces: nativeTestWorkspaceService(t), Worktrees: worktrees,
		}, nativeApproveAllPolicyInputs())

		result, err := registry.Call(t.Context(), scope, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDSessionSpawn,
			Input: json.RawMessage(
				`{"agent_name":"general","ttl_seconds":600,"inherit_permissions":true,"result_view":"full",` +
					`"skills":[],"toolsets":["compozy__sessions"],` +
					`"new_worktree":{"name":"feature-auth","base_ref":"main","branch":"feat/auth"},` +
					`"prompt":"Implement auth and commit."}`,
			),
		})
		if err != nil {
			t.Fatalf("Registry.Call(session_spawn) error = %v", err)
		}
		if createOpts.Name != "feature-auth" || createOpts.BaseRef != "main" || createOpts.Branch != "feat/auth" ||
			createOpts.Origin != worktree.OriginManual {
			t.Fatalf("CreateReady() opts = %#v", createOpts)
		}
		if spawnOpts.IsolatedWorktreeID != "wt-new" || !spawnOpts.InheritPermissions ||
			!slices.Equal(spawnOpts.Toolsets, []string{"compozy__sessions"}) ||
			spawnOpts.PermissionNarrowing == nil || spawnOpts.PermissionNarrowing.Skills == nil ||
			spawnOpts.PermissionNarrowing.Tools != nil {
			t.Fatalf("Spawn() opts = %#v, want bound worktree, inheritance, and nil-preserving narrowing", spawnOpts)
		}
		if promptReq.ParentSessionID != callerID || promptReq.ChildSessionID != "sess-child" ||
			promptReq.Message != "Implement auth and commit." || promptReq.ParentAgentName != "creator" {
			t.Fatalf("SendSpawnPrompt() request = %#v", promptReq)
		}
		for _, want := range []string{
			`"worktree":{"id":"wt-new","name":"feature-auth","branch":"feat/auth","path":"/wt/feature-auth",` +
				`"base_sha":"abc123","created":true}`,
			`"prompt":{"message_id":"spawn-prompt-sess-child","status":"accepted","reply_watch_id":"rw-1"`,
			`"permissions":{"tools":["compozy__read"],"skills":[],"mcp_servers":[],"workspace_paths":[]}`,
		} {
			requireNativeStructuredContains(t, result, []byte(want))
		}
	})

	t.Run("Should roll back a created worktree when the spawn is refused", func(t *testing.T) {
		t.Parallel()

		removed := ""
		manager := newManager(func(*session.SpawnOpts) (*session.Session, error) {
			return nil, &session.SpawnPermissionError{
				Field: "workspace_paths", Value: "/elsewhere", Rule: session.SpawnPermissionRuleSubset,
			}
		})
		manager.spawnWsFn = func(context.Context, string, string) (string, error) { return workspaceID, nil }
		worktrees := &nativeWorktreeServiceStub{
			create: func(context.Context, string, worktree.CreateOptions) (*worktree.Worktree, error) {
				return &worktree.Worktree{ID: "wt-new", Name: "feature"}, nil
			},
			remove: func(_ context.Context, _ string, id string, force bool) (*worktree.RemovalRefusal, error) {
				if !force {
					t.Fatalf("Remove(%q) force = false, want forced rollback", id)
				}
				removed = id
				return nil, nil
			},
		}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Sessions: manager, Workspaces: nativeTestWorkspaceService(t), Worktrees: worktrees,
		}, nativeApproveAllPolicyInputs())

		_, err := registry.Call(t.Context(), scope, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDSessionSpawn,
			Input: json.RawMessage(`{"agent_name":"general","ttl_seconds":600,` +
				`"workspace_paths":["/elsewhere"],"new_worktree":{}}`),
		})
		if removed != "wt-new" {
			t.Fatalf("rolled back worktree = %q, want wt-new", removed)
		}
		toolErr, ok := errors.AsType[*toolspkg.ToolError](err)
		if !ok || toolErr.Code != toolspkg.ErrorCodeDenied || toolErr.Operator == nil {
			t.Fatalf("Registry.Call(session_spawn) error = %#v, want denied operator failure", err)
		}
		if !strings.Contains(toolErr.Operator.Cause, `workspace_paths value "/elsewhere"`) ||
			!strings.Contains(toolErr.Operator.Cause, session.SpawnPermissionRuleSubset) ||
			!strings.Contains(toolErr.Operator.Recovery, "new_worktree") {
			t.Fatalf("operator failure = %#v, want field, value, rule, and worktree recovery", toolErr.Operator)
		}
		details := core.ToolErrorResponseForError(err, 403, false).Error.Details
		if _, ok := details[contract.ToolOperatorCauseDetailKey]; !ok {
			t.Fatalf("tool error details = %#v, want operator cause", details)
		}
	})

	t.Run("Should bind a worktree of another workspace only after authorizing it", func(t *testing.T) {
		t.Parallel()

		const foreignID = "ws-compozy"
		var spawnOpts session.SpawnOpts
		deny := true
		manager := newManager(func(opts *session.SpawnOpts) (*session.Session, error) {
			spawnOpts = *opts
			return child(opts), nil
		})
		manager.spawnWsFn = func(_ context.Context, parent string, ref string) (string, error) {
			if parent != callerID || ref == "" {
				t.Fatalf("ResolveSpawnWorkspace(%q, %q), want caller and requested workspace", parent, ref)
			}
			if deny {
				return "", fmt.Errorf(
					"%w: child workspace is outside the parent workspace",
					session.ErrSpawnPermissionDenied,
				)
			}
			return foreignID, nil
		}
		resolvedIn := ""
		worktrees := &nativeWorktreeServiceStub{resolve: func(
			_ context.Context, ws string, ref string,
		) (*worktree.Worktree, error) {
			resolvedIn = ws
			return &worktree.Worktree{ID: "wt-foreign", Name: ref, WorkspaceID: ws}, nil
		}}
		registry := newDaemonNativeRegistryWithPolicyResolverAndWorkspaceAccess(t, &daemonNativeToolsDeps{
			Sessions: manager, Workspaces: nativeTestWorkspaceService(t), Worktrees: worktrees,
		}, toolspkg.NewStaticPolicyInputResolver(nativeApproveAllPolicyInputs()),
			&recordingNativeWorkspaceAccessPolicy{decision: workspaceaccess.Decision{Allowed: true}})
		call := func() error {
			_, err := registry.Call(t.Context(), scope, toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSessionSpawn,
				Input: json.RawMessage(`{"agent_name":"general","ttl_seconds":600,"workspace":"` + foreignID +
					`","worktree":"spawn-orchestration"}`),
			})
			return err
		}
		if err := call(); !errors.Is(err, session.ErrSpawnPermissionDenied) || resolvedIn != "" {
			t.Fatalf(
				"denied spawn error = %v, worktree looked up in %q; want denial before any lookup",
				err,
				resolvedIn,
			)
		}
		deny = false
		if err := call(); err != nil {
			t.Fatalf("Registry.Call(session_spawn foreign) error = %v", err)
		}
		if resolvedIn != foreignID || spawnOpts.Workspace != foreignID || spawnOpts.IsolatedWorktreeID != "wt-foreign" {
			t.Fatalf(
				"foreign spawn looked up in %q with opts %#v, want worktree of %q",
				resolvedIn,
				spawnOpts,
				foreignID,
			)
		}
	})

	t.Run("Should report an exhausted spawn budget with its cap and live count", func(t *testing.T) {
		t.Parallel()

		manager := newManager(func(*session.SpawnOpts) (*session.Session, error) {
			return nil, &session.SpawnLimitError{
				Limit: session.SpawnLimitMaxChildren, Max: 5, Live: 5, Scope: callerID,
			}
		})
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Sessions: manager, Workspaces: nativeTestWorkspaceService(t),
		}, nativeApproveAllPolicyInputs())
		_, err := registry.Call(t.Context(), scope, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDSessionSpawn, Input: json.RawMessage(`{"agent_name":"general","ttl_seconds":600}`),
		})
		toolErr, ok := errors.AsType[*toolspkg.ToolError](err)
		if !ok || !slices.Contains(toolErr.ReasonCodes, toolspkg.ReasonSpawnBudgetExhausted) ||
			slices.Contains(toolErr.ReasonCodes, toolspkg.ReasonConflictedID) || toolErr.Operator == nil {
			t.Fatalf("Registry.Call(session_spawn) error = %#v, want spawn_budget_exhausted", err)
		}
		if !strings.Contains(toolErr.Operator.Cause, "max_children 5") ||
			!strings.Contains(toolErr.Operator.Cause, "5 live spawned sessions") {
			t.Fatalf("operator cause = %q, want cap and live count", toolErr.Operator.Cause)
		}
	})

	t.Run("Should report the configured child cap that the spawn engine enforces", func(t *testing.T) {
		t.Parallel()

		manager := newManager(nil)
		manager.StatusFn = func(_ context.Context, id string) (*session.Info, error) {
			return &session.Info{
				ID: id, ProfileID: store.DefaultProfileID, AgentName: "creator",
				WorkspaceID: workspaceID, State: session.StateActive,
				Lineage: &store.SessionLineage{RootSessionID: id},
			}, nil
		}
		var config compozyconfig.Config
		config.Session.Spawn.MaxChildren = 2
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Config: config, Sessions: manager,
			Workspaces: nativeTestWorkspaceServiceWithRootAndIdentity(t, t.TempDir(), workspaceID),
		}, nativeApproveAllPolicyInputs())
		result, err := registry.Call(t.Context(), scope, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDSessionStatus,
			Input:  json.RawMessage(`{"session_id":"` + callerID + `","result_view":"full"}`),
		})
		if err != nil {
			t.Fatalf("Registry.Call(session_status) error = %v", err)
		}
		requireNativeStructuredContains(t, result, []byte(`"spawn_budget":{"max_children":2,`))
	})

	t.Run("Should keep the runtime override rule when a spawn passes model without provider", func(t *testing.T) {
		t.Parallel()

		manager := newManager(func(*session.SpawnOpts) (*session.Session, error) {
			return nil, fmt.Errorf("%w when model is set", session.ErrRuntimeOverrideProviderRequired)
		})
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Sessions: manager, Workspaces: nativeTestWorkspaceService(t),
		}, nativeApproveAllPolicyInputs())
		_, err := registry.Call(t.Context(), scope, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDSessionSpawn,
			Input:  json.RawMessage(`{"agent_name":"general","ttl_seconds":600,"model":"claude-sonnet-5-5"}`),
		})
		toolErr, ok := errors.AsType[*toolspkg.ToolError](err)
		if !ok || toolErr.Code != toolspkg.ErrorCodeInvalidRequest || toolErr.Operator == nil ||
			!strings.Contains(toolErr.Message, "provider is required when model is set") ||
			!strings.Contains(toolErr.Operator.Recovery, "Pass provider") {
			t.Fatalf("Registry.Call(session_spawn) error = %#v, want the runtime override rule and recovery", err)
		}
	})

	t.Run("Should name the rejected runtime field instead of asking for a provider", func(t *testing.T) {
		t.Parallel()

		manager := newManager(func(*session.SpawnOpts) (*session.Session, error) {
			return nil, fmt.Errorf("%w: model \"gpt-test\" is not offered by claude", session.ErrInvalidRuntimeOverride)
		})
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Sessions: manager, Workspaces: nativeTestWorkspaceService(t),
		}, nativeApproveAllPolicyInputs())
		_, err := registry.Call(t.Context(), scope, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDSessionSpawn,
			Input: json.RawMessage(
				`{"agent_name":"general","ttl_seconds":600,"provider":"claude","model":"gpt-test"}`,
			),
		})
		toolErr, ok := errors.AsType[*toolspkg.ToolError](err)
		if !ok || toolErr.Operator == nil || !strings.Contains(toolErr.Message, "is not offered by claude") ||
			strings.Contains(toolErr.Operator.Recovery, "Pass provider") {
			t.Fatalf("Registry.Call(session_spawn) error = %#v, want the model cause without provider advice", err)
		}
	})

	t.Run("Should report a depth refusal with the subagent recovery instead of the child cap", func(t *testing.T) {
		t.Parallel()

		manager := newManager(func(*session.SpawnOpts) (*session.Session, error) {
			return nil, &session.SpawnDepthError{Parent: callerID, ChildDepth: 2, Max: 1}
		})
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Sessions: manager, Workspaces: nativeTestWorkspaceService(t),
		}, nativeApproveAllPolicyInputs())
		_, err := registry.Call(t.Context(), scope, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDSessionSpawn, Input: json.RawMessage(`{"agent_name":"general","ttl_seconds":600}`),
		})
		toolErr, ok := errors.AsType[*toolspkg.ToolError](err)
		if !ok || !slices.Contains(toolErr.ReasonCodes, toolspkg.ReasonSpawnBudgetExhausted) ||
			toolErr.Operator == nil {
			t.Fatalf("Registry.Call(session_spawn) error = %#v, want spawn_budget_exhausted", err)
		}
		if !strings.Contains(toolErr.Operator.Cause, "max_depth 1") ||
			!strings.Contains(toolErr.Operator.Recovery, "compozy__subagent_delegate") ||
			strings.Contains(toolErr.Operator.Recovery, "Stop a live child") {
			t.Fatalf("operator = %#v, want max_depth cause and subagent recovery", toolErr.Operator)
		}
	})

	t.Run("Should keep a live child's worktree and report a failed first prompt", func(t *testing.T) {
		t.Parallel()

		removed := ""
		hookFailure := true
		manager := newManager(func(opts *session.SpawnOpts) (*session.Session, error) {
			if hookFailure {
				return child(opts), errors.New("spawn.created hook failed")
			}
			return child(opts), nil
		})
		manager.spawnWsFn = func(context.Context, string, string) (string, error) { return workspaceID, nil }
		manager.spawnPromptFn = func(context.Context, session.SpawnPromptRequest) (session.SendPromptResult, error) {
			return session.SendPromptResult{}, errors.New("input hook refused the prompt")
		}
		worktrees := &nativeWorktreeServiceStub{
			create: func(context.Context, string, worktree.CreateOptions) (*worktree.Worktree, error) {
				return &worktree.Worktree{ID: "wt-new", Name: "feature"}, nil
			},
			remove: func(_ context.Context, _ string, id string, _ bool) (*worktree.RemovalRefusal, error) {
				removed = id
				return nil, nil
			},
		}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Sessions: manager, Workspaces: nativeTestWorkspaceService(t), Worktrees: worktrees,
		}, nativeApproveAllPolicyInputs())
		call := func() (toolspkg.ToolResult, error) {
			return registry.Call(t.Context(), scope, toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSessionSpawn,
				Input: json.RawMessage(`{"agent_name":"general","ttl_seconds":600,"new_worktree":{},` +
					`"prompt":"Do the task."}`),
			})
		}
		if _, err := call(); err == nil || !strings.Contains(err.Error(), "spawn.created hook failed") ||
			removed != "" {
			t.Fatalf("spawn with live child error = %v removed = %q, want error and kept worktree", err, removed)
		}
		hookFailure = false
		result, err := call()
		if err != nil {
			t.Fatalf("Registry.Call(session_spawn) error = %v, want the child payload with a failed prompt", err)
		}
		requireNativeStructuredContains(t, result, []byte(`"session_id":"sess-child"`))
		requireNativeStructuredContains(t, result, []byte(
			`"prompt":{"message_id":"spawn-prompt-sess-child","status":"failed","error":"input hook refused the prompt"}`,
		))
		if removed != "" {
			t.Fatalf("removed worktree %q after a failed first prompt, want the child's checkout kept", removed)
		}
	})

	t.Run("Should refuse worktree and new_worktree together before spawning", func(t *testing.T) {
		t.Parallel()

		manager := newManager(func(*session.SpawnOpts) (*session.Session, error) {
			t.Fatal("Spawn() called for conflicting worktree selectors")
			return nil, nil
		})
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Sessions: manager, Workspaces: nativeTestWorkspaceService(t), Worktrees: &nativeWorktreeServiceStub{},
		}, nativeApproveAllPolicyInputs())
		_, err := registry.Call(t.Context(), scope, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDSessionSpawn,
			Input: json.RawMessage(`{"agent_name":"general","ttl_seconds":600,"worktree":"wt-a",` +
				`"new_worktree":{"name":"b"}}`),
		})
		requireToolReason(t, err, toolspkg.ErrToolInvalidInput, toolspkg.ReasonSchemaInvalid)
	})
}

func TestDaemonNativeSessionResultsMatchOutputSchemas(t *testing.T) {
	t.Parallel()

	descriptors := make(map[toolspkg.ToolID]toolspkg.Descriptor)
	for _, descriptor := range builtintools.NativeDescriptors() {
		descriptors[descriptor.ID] = descriptor
	}
	// Invariant: native session mutation/read results validate against their advertised output schema.
	startedAt := time.Date(2026, 10, 21, 12, 0, 0, 0, time.UTC)
	nextAttemptAt := startedAt.Add(30 * time.Second)
	createdAt := startedAt.Add(-time.Hour)
	boolValue := true
	withProvider := func(info *session.Info) *session.Info {
		info.Provider = "codex"
		info.Model = "gpt-6"
		info.ReasoningEffort = "high"
		info.Speed = speedpkg.SpeedFast
		info.ACPOptions = []acp.SessionConfigOptionSelection{{ID: "sandbox", BoolValue: &boolValue}}
		info.SelectedRuntime = &session.RuntimeSelection{Provider: "codex", Model: "gpt-6"}
		info.RuntimeSelectionRevision = 2
		return info
	}
	base := func(status session.RuntimeStatus) *session.Info {
		return &session.Info{
			ID:            "sess-1",
			Name:          "worker",
			AgentName:     "codex",
			WorkspaceID:   "ws-1",
			RuntimeStatus: status,
			State:         session.StateActive,
			CreatedAt:     createdAt,
			UpdatedAt:     startedAt,
		}
	}
	recovering := withProvider(base(session.RuntimeStatusRecovering))
	recovering.RuntimeTransition = session.RuntimeTransitionAutomaticRecovery
	recovering.RuntimeGeneration = 3
	recovering.RuntimeRecovery = &store.SessionRuntimeRecovery{
		Attempt:       1,
		MaxAttempts:   3,
		Generation:    4,
		StartedAt:     startedAt,
		LastAttemptAt: startedAt,
		NextAttemptAt: &nextAttemptAt,
		LastError:     "provider exited",
	}
	ready := withProvider(base(session.RuntimeStatusReady))
	ready.RuntimeTransition = session.RuntimeTransitionInitialBind
	ready.RuntimeGeneration = 1
	ready.ACPSessionID = "acp-1"
	ready.ACPCapsKnown = true
	unbound := base(session.RuntimeStatusUnbound)
	unbound.State = session.StateStarting

	const recoveringCase = "Should accept a recovering session with last-known runtime"
	cases := map[string]*session.Info{
		recoveringCase: recovering,
		"Should accept a ready session with effective runtime": ready,
		"Should accept an unbound session before first bind":   unbound,
	}
	toolIDs := []toolspkg.ToolID{
		toolspkg.ToolIDSessionCreate,
		toolspkg.ToolIDSessionStatus,
		toolspkg.ToolIDSessionRename,
		toolspkg.ToolIDSessionArchive,
		toolspkg.ToolIDSessionRuntimeSet,
		toolspkg.ToolIDSessionRuntimeClear,
	}
	for name, info := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			envelope, err := json.Marshal(map[string]any{"session": core.SessionPayloadFromInfo(info, 0)})
			if err != nil {
				t.Fatalf("marshal session envelope error = %v", err)
			}
			if name == recoveringCase && !strings.Contains(string(envelope), `"last_known"`) {
				t.Fatalf("envelope %s, want last_known runtime", envelope)
			}
			for _, toolID := range toolIDs {
				descriptor := descriptors[toolID]
				if views := descriptor.ResultViews(); views != nil {
					descriptor.OutputSchema = views.Full.Schema
				}
				requireNativeOutputSchemaAccepts(t, descriptor, envelope)
			}
		})
	}
}

// Invariant: session_inputs_list and session_inputs_clear results validate for every row shape, including
// a coalesced wake and attachment-only operator input.
func TestDaemonNativeSessionInputResultsMatchOutputSchemas(t *testing.T) {
	t.Parallel()
	descriptors := make(map[toolspkg.ToolID]toolspkg.Descriptor)
	for _, descriptor := range builtintools.NativeDescriptors() {
		descriptors[descriptor.ID] = descriptor
	}
	enqueuedAt := time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC)
	boolValue := true
	inputs := []contract.SessionInputPayload{
		core.SessionInputPayloadFromSession(session.PendingInput{
			ID: "inq-wake", SessionID: "sess-1", OwnerKind: "synthetic", MessageID: "monitor:mon-1",
			Status: "queued", Mode: session.BusyInputModeQueue, Delivery: "after_turn",
			Text: "[COMPOZY MONITOR - NOT USER INPUT]", EnqueuedAt: enqueuedAt, CoalescedWakes: 3,
		}),
		core.SessionInputPayloadFromSession(session.PendingInput{
			ID: "inq-operator", SessionID: "sess-1", Status: "queued", Mode: session.BusyInputModeQueue,
			Delivery: "after_turn", EnqueuedAt: enqueuedAt,
			Runtime: &session.RuntimeSelection{
				Provider:   "codex",
				ACPOptions: []acp.SessionConfigOptionSelection{{ID: "sandbox", BoolValue: &boolValue}},
			},
			Attachments: []session.AttachmentMeta{{ID: "att-1", Name: "a.png", MIMEType: "image/png"}},
		}),
	}
	for name, testCase := range map[string]struct {
		toolID  toolspkg.ToolID
		payload any
	}{
		"Should accept the list with its queue summary": {
			toolspkg.ToolIDSessionInputsList,
			contract.SessionInputListResponse{
				Inputs: inputs, Queue: &contract.SessionQueueSummaryPayload{Entries: 2, Cap: 10},
			},
		},
		"Should accept cleared rows": {
			toolspkg.ToolIDSessionInputsClear,
			map[string]any{"inputs": inputs, "cleared_count": 2, "queue_generation": 1},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			encoded, err := json.Marshal(testCase.payload)
			if err != nil {
				t.Fatal(err)
			}
			requireNativeOutputSchemaAccepts(t, descriptors[testCase.toolID], encoded)
		})
	}
}

func requireNativeOutputSchemaAccepts(t *testing.T, descriptor toolspkg.Descriptor, payload []byte) {
	t.Helper()
	schema, err := jsonschema.UnmarshalJSON(bytes.NewReader(descriptor.OutputSchema))
	if err != nil {
		t.Fatalf("%s output schema parse error = %v", descriptor.ID, err)
	}
	compiler := jsonschema.NewCompiler()
	resource := descriptor.ID.String() + "-output.json"
	if err := compiler.AddResource(resource, schema); err != nil {
		t.Fatalf("%s output schema add error = %v", descriptor.ID, err)
	}
	compiled, err := compiler.Compile(resource)
	if err != nil {
		t.Fatalf("%s output schema compile error = %v", descriptor.ID, err)
	}
	instance, err := jsonschema.UnmarshalJSON(bytes.NewReader(payload))
	if err != nil {
		t.Fatalf("%s payload parse error = %v", descriptor.ID, err)
	}
	if err := compiled.Validate(instance); err != nil {
		t.Fatalf("%s output schema rejected %s: %v", descriptor.ID, payload, err)
	}
}

func TestNativeUserWorkspaceReference(t *testing.T) {
	t.Parallel()
	t.Run("Should parse User before registry lookup and authorize a typed User target", func(t *testing.T) {
		t.Parallel()
		descriptor := toolspkg.Descriptor{
			ID:          toolspkg.ToolIDWorkspaceDescribe,
			Backend:     toolspkg.BackendRef{Kind: toolspkg.BackendNativeGo},
			InputSchema: json.RawMessage(`{"type":"object","properties":{"workspace":{"type":"string"}}}`),
		}
		policy := &recordingNativeWorkspaceAccessPolicy{decision: workspaceaccess.Decision{Allowed: true}}
		sessions := &apitest.StubSessionManager{StatusFn: func(context.Context, string) (*session.Info, error) {
			return &session.Info{ID: "sess-user", ProfileID: "p1", State: session.StateActive}, nil
		}}
		binder := newNativeWorkspaceInputBinder(nil, sessions, policy, nil)
		scope := toolspkg.Scope{SessionID: "sess-user", ProfileID: "p1"}
		input, err := binder.BindCallInput(t.Context(), scope, descriptor, json.RawMessage(`{"workspace":"@user"}`))
		if err != nil {
			t.Fatal(err)
		}
		if string(input) != `{"workspace":"@user"}` {
			t.Fatalf("bound input = %s", input)
		}
		if err := binder.AuthorizeCallInput(
			t.Context(),
			scope,
			descriptor,
			toolspkg.CallRequest{Input: input},
		); err != nil {
			t.Fatal(err)
		}
		if policy.calls != 1 || policy.last.Target != workspaceaccess.ScopeTarget(workspaceaccess.UserSelector, "p1") ||
			policy.last.Actor.WorkspaceID != "" {
			t.Fatalf("User policy request = %#v", policy.last)
		}
	})
}

func TestNativeUserSession(t *testing.T) {
	t.Run("Should accept explicit User creation without project resolution", func(t *testing.T) {
		t.Parallel()
		var accepted *session.CreateAcceptedOpts
		manager := &nativeSessionPageHealthManager{
			CreateAcceptedFn: func(_ context.Context, optsInput *session.CreateAcceptedOpts) (*session.Info, error) {
				opts := *optsInput

				accepted = &opts
				return &session.Info{
					ID:        "session-user",
					ProfileID: opts.Session.ProfileID,
					AgentName: "general",
					State:     session.StateActive,
				}, nil
			},
		}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Workspaces: nativeUserWorkspaceService{
				StubWorkspaceService: apitest.StubWorkspaceService{},
			},
			Sessions: manager,
		}, nativeApproveAllPolicyInputs())
		_, err := registry.Call(t.Context(), toolspkg.Scope{Operator: true}, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDSessionCreate, Input: json.RawMessage(`{"agent":"general","workspace":"@user"}`),
		})
		if err != nil {
			t.Fatal(err)
		}
		if accepted == nil || accepted.Session.Scope != workspacepkg.ScopeUser || accepted.Session.Workspace != "" ||
			accepted.Session.ProfileID != store.DefaultProfileID {
			t.Fatalf("accepted=%+v", accepted)
		}
	})
}

type nativeUserWorkspaceService struct{ apitest.StubWorkspaceService }

func (nativeUserWorkspaceService) ResolveUser(
	_ context.Context,
	profileID string,
) (workspacepkg.ResolvedWorkspace, error) {
	return workspacepkg.ResolvedWorkspace{Scope: workspacepkg.ScopeUser, ProfileID: profileID}, nil
}

func TestNativeWindowGlobalPartition(t *testing.T) {
	t.Run("Should bind operator global before registry resolution and deny agents", func(t *testing.T) {
		t.Parallel()
		fixture := newDaemonWindowManagerFixture(t)
		registry := newDaemonNativeRegistry(
			t,
			&daemonNativeToolsDeps{
				Sessions:       nativeTestSessionManager("workspace-a"),
				WindowManagers: fixture.registry,
				Workspaces:     fixture.resolver,
			},
			nativeApproveAllPolicyInputs(),
		)
		request := toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDWindowOpen,
			Input: json.RawMessage(
				`{"workspace":"global","expected_revision":0,"window_id":"global-window","app":"session","desktop_id":"desktop-default","route":{"pathname":"/sessions","search":{"workspace":"@user"}}}`,
			),
		}
		result, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true, ProfileID: testWindowManagerProfileID},
			request,
		)
		if err != nil {
			t.Fatal(err)
		}
		var opened windowManagerCommandResult
		if err := json.Unmarshal(result.Structured, &opened); err != nil {
			t.Fatal(err)
		}
		if opened.WorkspaceID != windowmanager.GlobalDesktopWorkspaceID || !opened.Applied {
			t.Fatalf("result = %#v", opened)
		}
		_, err = registry.Call(
			t.Context(),
			toolspkg.Scope{
				WorkspaceID: "workspace-a",
				SessionID:   "session-a",
				AgentName:   "agent-a",
				ProfileID:   testWindowManagerProfileID,
			},
			request,
		)
		if !errors.Is(err, toolspkg.ErrToolDenied) {
			t.Fatalf("agent global error = %v", err)
		}
		_, err = registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true, ProfileID: testWindowManagerProfileID},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDWorkspaceDescribe,
				Input:  json.RawMessage(`{"workspace":"global"}`),
			},
		)
		if !errors.Is(err, toolspkg.ErrToolInvalidInput) {
			t.Fatalf("non-WM global error = %v", err)
		}
	})
}

func TestNativeGrantSelection(t *testing.T) {
	t.Parallel()
	t.Run("Should select another profile and retain the authenticated creator ceiling", func(t *testing.T) {
		t.Parallel()
		policy := &recordingNativeWorkspaceAccessPolicy{
			decision: workspaceaccess.Decision{Allowed: true, Source: workspaceaccess.SourceAgentGrant},
		}
		var accepted *session.CreateAcceptedOpts
		manager := &apitest.StubSessionManager{
			StatusFn: func(context.Context, string) (*session.Info, error) {
				return &session.Info{
					ID:                       "creator",
					ProfileID:                "p1",
					AgentName:                "coder",
					State:                    session.StateActive,
					EffectiveWorkspaceAccess: workspaceaccess.Unrestricted,
				}, nil
			},
			CreateAcceptedFn: func(_ context.Context, optsInput *session.CreateAcceptedOpts) (*session.Info, error) {
				opts := *optsInput

				accepted = &opts
				return &session.Info{ID: "child", ProfileID: opts.Session.ProfileID, State: session.StateActive}, nil
			},
		}
		deps := &daemonNativeToolsDeps{
			Sessions:        manager,
			Workspaces:      nativeUserWorkspaceService{},
			WorkspaceAccess: policy,
			Profiles: nativeProfileReaderStub{
				profiles: []profilepkg.WithCounts{
					{ID: "p1", Name: "one", State: profilepkg.StateActive},
					{ID: "p2", Name: "two", State: profilepkg.StateActive},
				},
			},
		}
		registry := newDaemonNativeRegistryWithPolicyResolverAndWorkspaceAccess(
			t,
			deps,
			toolspkg.NewStaticPolicyInputResolver(nativeApproveAllPolicyInputs()),
			policy,
		)
		_, err := registry.Call(
			t.Context(),
			toolspkg.Scope{SessionID: "creator", ProfileID: "p1", AgentName: "coder"},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSessionCreate,
				Input:  json.RawMessage(`{"agent":"general","workspace":"@user","profile":"two"}`),
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		if accepted == nil || accepted.Session.ProfileID != "p2" ||
			accepted.Session.Origin.Kind != workspaceaccess.ActorAgentSession ||
			accepted.Session.Origin.Ceiling != workspaceaccess.Unrestricted {
			t.Fatalf("accepted = %+v", accepted)
		}
		if policy.last.Target.ProfileID != "p2" || policy.last.Target.Kind != workspaceaccess.TargetUser {
			t.Fatalf("profile authorization = %+v", policy.last)
		}
	})
}

// nativeLedgerObserver answers for a ledger of head rows without keeping them. The summary of each row in
// deploys contains the searched text.
type nativeLedgerObserver struct {
	nativeObserverStub
	head    int64
	deploys []int64
	rows    int
}

func (o *nativeLedgerObserver) QueryEvents(
	_ context.Context,
	query store.EventSummaryQuery,
) ([]store.EventSummary, error) {
	first, last := max(query.AfterSequence+1, 1), o.head
	if query.BeforeSequence > 0 {
		last = query.BeforeSequence - 1
	}
	if query.ReadsForward() {
		last = min(last, first+int64(query.Limit)-1)
	} else {
		first = max(first, last-int64(query.Limit)+1)
	}
	events := make([]store.EventSummary, 0, query.Limit)
	for sequence := first; sequence <= last; sequence++ {
		event := store.EventSummary{
			ID: fmt.Sprintf("evt-%d", sequence), Sequence: sequence, Summary: "review",
			Timestamp: time.Unix(sequence, 0).UTC(),
		}
		if slices.Contains(o.deploys, sequence) {
			event.Summary = "deploy completed"
		}
		events = append(events, event)
	}
	o.rows += len(events)
	return events, nil
}

// Invariant: one log tool call reads a bounded part of the ledger, and its cursor reaches every other row.
func TestNativeLogToolsReadBoundedPages(t *testing.T) {
	t.Parallel()

	type logsPage struct {
		Logs          []contract.LogEventPayload `json:"logs"`
		Events        []contract.LogEventPayload `json:"events"`
		Truncated     bool                       `json:"truncated"`
		NextBeforeSeq int64                      `json:"next_before_seq"`
		NextAfterSeq  int64                      `json:"next_after_seq"`
	}
	call := func(t *testing.T, observer *nativeLedgerObserver, toolID toolspkg.ToolID, input string) (logsPage, []string) {
		t.Helper()
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Observer: observer, Sessions: nativeTestSessionManager("ws-1"), Workspaces: nativeUserWorkspaceService{},
		}, nativeApproveAllPolicyInputs())
		result, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true, ProfileID: "profile-user"},
			toolspkg.CallRequest{ToolID: toolID, Input: json.RawMessage(input)},
		)
		if err != nil {
			t.Fatalf("Registry.Call(%s, %s) error = %v", toolID, input, err)
		}
		var page logsPage
		if err := json.Unmarshal(result.Structured, &page); err != nil {
			t.Fatalf("decode %s result: %v", toolID, err)
		}
		ids := []string{}
		for index := range page.Logs {
			ids = append(ids, page.Logs[index].ID)
		}
		for index := range page.Events {
			ids = append(ids, page.Events[index].ID)
		}
		return page, ids
	}

	for _, tc := range []struct {
		name          string
		toolID        toolspkg.ToolID
		input         string
		wantIDs       []string
		wantTruncated bool
		wantBefore    int64
		wantAfter     int64
	}{
		{
			name: "Should list the newest rows", toolID: toolspkg.ToolIDListLogs,
			input:   `{"workspace":"@user","limit":2}`,
			wantIDs: []string{"evt-2599", "evt-2600"}, wantTruncated: true, wantBefore: 2599,
		},
		{
			name: "Should list older rows", toolID: toolspkg.ToolIDListLogs,
			input:   `{"workspace":"@user","limit":2,"before_seq":2599}`,
			wantIDs: []string{"evt-2597", "evt-2598"}, wantTruncated: true, wantBefore: 2597,
		},
		{
			name: "Should list the last page", toolID: toolspkg.ToolIDListLogs,
			input:   `{"workspace":"@user","limit":5,"before_seq":3}`,
			wantIDs: []string{"evt-1", "evt-2"},
		},
		{
			name: "Should find the newest match", toolID: toolspkg.ToolIDObserveSearch,
			input:   `{"workspace":"@user","query":"Deploy","limit":1}`,
			wantIDs: []string{"evt-2500"}, wantTruncated: true, wantBefore: 2500,
		},
		{
			name: "Should return all matches in event order", toolID: toolspkg.ToolIDObserveSearch,
			input:   `{"workspace":"@user","query":"deploy"}`,
			wantIDs: []string{"evt-5", "evt-2500"},
		},
		{
			name: "Should find older matches", toolID: toolspkg.ToolIDObserveSearch,
			input:   `{"workspace":"@user","query":"deploy","before_seq":2500}`,
			wantIDs: []string{"evt-5"},
		},
		{
			name: "Should search forward", toolID: toolspkg.ToolIDObserveSearch,
			input:   `{"workspace":"@user","query":"deploy","after_seq":1,"limit":1}`,
			wantIDs: []string{"evt-5"}, wantTruncated: true, wantAfter: 5,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			observer := &nativeLedgerObserver{head: 2600, deploys: []int64{5, 2500}}
			page, ids := call(t, observer, tc.toolID, tc.input)
			if !slices.Equal(ids, tc.wantIDs) || page.Truncated != tc.wantTruncated ||
				page.NextBeforeSeq != tc.wantBefore || page.NextAfterSeq != tc.wantAfter {
				t.Fatalf("page = %v truncated=%t before=%d after=%d, want %v truncated=%t before=%d after=%d",
					ids, page.Truncated, page.NextBeforeSeq, page.NextAfterSeq,
					tc.wantIDs, tc.wantTruncated, tc.wantBefore, tc.wantAfter)
			}
		})
	}

	t.Run("Should stop a search without matches and continue it from the cursor", func(t *testing.T) {
		t.Parallel()

		observer := &nativeLedgerObserver{head: nativeLogSearchRows + 1500, deploys: []int64{7}}
		page, ids := call(t, observer, toolspkg.ToolIDObserveSearch, `{"workspace":"@user","query":"deploy"}`)
		if len(ids) != 0 || page.Events == nil || !page.Truncated || page.NextBeforeSeq <= 0 {
			t.Fatalf("bounded search = %v, %+v, want an empty truncated page with a cursor", ids, page)
		}
		if observer.rows > nativeLogSearchRows+store.MaxEventSummaryLimit {
			t.Fatalf("one search read %d rows, want at most about %d", observer.rows, nativeLogSearchRows)
		}
		page, ids = call(t, observer, toolspkg.ToolIDObserveSearch,
			fmt.Sprintf(`{"workspace":"@user","query":"deploy","before_seq":%d}`, page.NextBeforeSeq))
		if !slices.Equal(ids, []string{"evt-7"}) || page.Truncated {
			t.Fatalf("continued search = %v truncated=%t, want evt-7 and no more rows", ids, page.Truncated)
		}
	})
}

func TestNativeUserLogSelection(t *testing.T) {
	for _, toolID := range []toolspkg.ToolID{toolspkg.ToolIDListLogs, toolspkg.ToolIDObserveSearch} {
		t.Run(string(toolID), func(t *testing.T) {
			t.Parallel()
			observer := &nativeObserverStub{}
			registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
				Observer: observer, Sessions: nativeTestSessionManager("ws-1"),
				Workspaces: nativeUserWorkspaceService{},
			}, nativeApproveAllPolicyInputs())
			input := json.RawMessage(`{"workspace":"@user"}`)
			if toolID == toolspkg.ToolIDObserveSearch {
				input = json.RawMessage(`{"workspace":"@user","query":"audit"}`)
			}
			_, err := registry.Call(
				t.Context(),
				toolspkg.Scope{Operator: true, ProfileID: "profile-user"},
				toolspkg.CallRequest{
					ToolID: toolID, Input: input,
				},
			)
			if err != nil {
				t.Fatal(err)
			}
			if observer.lastEventQuery.WorkspaceID != workspaceaccess.UserSelector ||
				observer.lastEventQuery.ReadScope.ProfileID != "profile-user" {
				t.Fatalf("User event query lost its workspace or profile filter: %+v", observer.lastEventQuery)
			}
		})
	}
}

func (s nativeProfileReaderStub) ListIdentities(ctx context.Context) ([]profilepkg.Profile, error) {
	items, err := s.List(ctx)
	if err != nil {
		return nil, err
	}
	profiles := make([]profilepkg.Profile, 0, len(items))
	for _, item := range items {
		profiles = append(profiles, item.Profile)
	}
	return profiles, nil
}

func TestNativeSessionMissingWorkspace(t *testing.T) {
	t.Parallel()
	for _, toolID := range []toolspkg.ToolID{toolspkg.ToolIDSessionStatus, toolspkg.ToolIDSessionDescribe} {
		t.Run("Should retain state and diagnostics for "+string(toolID), func(t *testing.T) {
			t.Parallel()
			workspaces := nativeTestWorkspaceService(t)
			workspaces.ResolveFn = func(context.Context, string) (workspacepkg.ResolvedWorkspace, error) {
				return workspacepkg.ResolvedWorkspace{}, workspacepkg.ErrWorkspaceRootMissing
			}
			manager := nativeTestSessionManager("ws-1")
			status := manager.StatusFn
			manager.StatusFn = func(ctx context.Context, id string) (*session.Info, error) {
				info, err := status(ctx, id)
				if info != nil {
					info.RuntimeStatus = session.RuntimeStatusUnbound
				}
				return info, err
			}
			registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
				Workspaces: workspaces, Sessions: manager,
			}, nativeApproveAllPolicyInputs())
			result, err := registry.Call(t.Context(), toolspkg.Scope{Operator: true}, toolspkg.CallRequest{
				ToolID: toolID,
				Input:  json.RawMessage(`{"workspace":"ws-1","session_id":"sess-1","result_view":"full"}`),
			})
			if err != nil {
				t.Fatal(err)
			}
			encoded, err := json.Marshal(result.Structured)
			if err != nil {
				t.Fatal(err)
			}
			var response contract.SessionResponse
			if err := json.Unmarshal(encoded, &response); err != nil {
				t.Fatal(err)
			}
			if response.Session.ID != "sess-1" || len(response.Session.Diagnostics) != 1 ||
				response.Session.Diagnostics[0].Code != "workspace_root_missing" {
				t.Fatalf("session = %#v", response.Session)
			}
			for _, descriptor := range builtintools.NativeDescriptors() {
				if descriptor.ID == toolID {
					descriptor.OutputSchema = descriptor.ResultViews().Full.Schema
					requireNativeOutputSchemaAccepts(t, descriptor, encoded)
				}
			}
			_, err = registry.Call(t.Context(), toolspkg.Scope{Operator: true}, toolspkg.CallRequest{
				ToolID: toolID, Input: json.RawMessage(`{"workspace":"ws-foreign","session_id":"sess-1"}`),
			})
			requireToolCode(t, err, toolspkg.ErrorCodeDenied)
			requireToolReason(t, err, toolspkg.ErrToolDenied, toolspkg.ReasonWorkspaceAccessDenied)
		})
	}
}

func TestNativeArchiveRefusals(t *testing.T) {
	t.Parallel()
	// B-005: implicit archive stops cannot reach the side executing the native call.
	t.Run("Should refuse source archive before implicitly stopping its caller side", func(t *testing.T) {
		t.Parallel()
		for _, stop := range []bool{false, true} {
			mutated := false
			manager := &apitest.StubSessionManager{
				StatusFn: func(_ context.Context, id string) (*session.Info, error) {
					info := &session.Info{
						ID:          id,
						WorkspaceID: "registry-a",
						ProfileID:   store.DefaultProfileID,
						State:       session.StateStopped,
						Type:        session.SessionTypeUser,
					}
					if id == "caller-side" {
						info.State = session.StateActive
						info.Lineage = &store.SessionLineage{ParentSessionID: "source", Kind: store.LineageKindSide}
					}
					return info, nil
				},
				ArchiveFn: func(context.Context, string, string) (*session.Info, error) {
					mutated = true
					return nil, errors.New("unexpected archive")
				},
				ArchiveWithStopFn: func(context.Context, string, string) (*session.Info, error) {
					mutated = true
					return nil, errors.New("unexpected stop")
				},
			}
			registry := newDaemonNativeRegistry(
				t,
				&daemonNativeToolsDeps{Sessions: manager, Workspaces: nativeWorktreeWorkspaceService()},
				nativeApproveAllPolicyInputs(),
			)
			input, _ := json.Marshal(map[string]any{"workspace": "ws-a", "session_id": "source", "stop": stop})
			_, err := registry.Call(
				t.Context(),
				toolspkg.Scope{SessionID: "caller-side", WorkspaceID: "registry-a", ProfileID: store.DefaultProfileID},
				toolspkg.CallRequest{ToolID: toolspkg.ToolIDSessionArchive, Input: input},
			)
			requireToolReason(t, err, toolspkg.ErrToolDenied, toolspkg.ReasonSelfTargetDenied)
			if mutated {
				t.Fatal("archive mutated before refusing its caller")
			}
		}
	})

	for _, tc := range []struct {
		name    string
		cause   error
		code    string
		message string
	}{
		{"Should retain the child archive refusal", session.ErrSubagentArchiveFollows, "subagent_archive_follows_parent", "Subagent sessions are archived with their parent session."},
		{"Should retain a persisted child archive refusal", fmt.Errorf("archive transaction: %w", store.ErrSubagentArchiveFollowsParent), "subagent_archive_follows_parent", "Subagent sessions are archived with their parent session."},
		{"Should explain that a detached session must be stopped", session.ErrSessionArchiveRequiresStopped, "session_archive_requires_stopped", "session: session must be stopped before archiving"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			manager := &apitest.StubSessionManager{
				StatusFn: func(_ context.Context, id string) (*session.Info, error) {
					return &session.Info{ID: id, WorkspaceID: "registry-a", ProfileID: store.DefaultProfileID}, nil
				},
				ArchiveFn: func(context.Context, string, string) (*session.Info, error) { return nil, tc.cause },
			}
			registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
				Sessions: manager, Workspaces: nativeWorktreeWorkspaceService(),
			}, nativeApproveAllPolicyInputs())
			_, err := registry.Call(t.Context(), toolspkg.Scope{Operator: true}, toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSessionArchive,
				Input:  json.RawMessage(`{"workspace":"ws-a","session_id":"sess-refused"}`),
			})
			status := core.StatusForToolError(err)
			payload := core.ToolErrorResponseForError(err, status, false).Error
			if status != http.StatusConflict || string(payload.Code) != tc.code ||
				payload.Message != tc.message {
				t.Fatalf("archive refusal=%#v status=%d, want %s", payload, status, tc.code)
			}
		})
	}
}

// Invariant: native lifecycle policy preserves keep on scan failure, rejects unsupported
// terminate before mutation, and owns bounded cleanup after an accepted lifecycle change.
// Owning layer and canonical suite: daemon native registry, native_tools_test.go.
func TestNativeSessionProcessPolicies(t *testing.T) {
	t.Parallel()
	t.Run("Should audit cleanup after deletion without restoring session history", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openDaemonTestGlobalDB(t)
		ws := workspacepkg.Workspace{ID: "ws-termination", Name: "Cleanup", RootDir: t.TempDir()}
		if err := db.InsertWorkspace(ctx, ws); err != nil {
			t.Fatal(err)
		}
		owner := sessionprocess.Owner{
			SessionID: "session-deleted-process", ProfileID: store.DefaultProfileID, WorkspaceID: ws.ID,
		}
		if err := db.RegisterSession(ctx, &store.SessionInfo{
			ID: owner.SessionID, ProfileID: owner.ProfileID, WorkspaceID: ws.ID,
			AgentName: "general", State: "stopped", RuntimeStatus: store.SessionRuntimeUnbound,
		}); err != nil {
			t.Fatal(err)
		}
		source := sessionProcessSource{state: &bootState{registry: db}}
		process := sessionprocess.Process{Owner: owner, Attribution: "lineage"}
		process.PID, process.StartedAt = 4218, time.Now().UTC()
		query := store.EventSummaryQuery{
			ReadScope: store.ReadScope{ProfileID: owner.ProfileID}, WorkspaceID: ws.ID,
			Type: events.SessionProcessesTerminated, Limit: 10,
		}
		if err := source.RecordTermination(ctx, process, sessionprocess.Result{Outcome: "already_exited"}); err != nil {
			t.Fatal(err)
		}
		before, err := db.ListEventSummaries(ctx, query)
		if err != nil || len(before) != 1 || before[0].SessionID != owner.SessionID {
			t.Fatalf("session audit before deletion = %+v, error = %v", before, err)
		}
		if err := db.DeleteSession(ctx, owner.SessionID); err != nil {
			t.Fatal(err)
		}
		process.PID++
		if err := source.RecordTermination(ctx, process, sessionprocess.Result{
			Outcome: "terminated", Error: "discard diagnostics for " + owner.SessionID,
		}); err != nil {
			t.Fatal(err)
		}
		if err := db.WriteEventSummary(ctx, before[0]); !errors.Is(err, store.ErrSessionTelemetryDeleted) {
			t.Fatalf("late session audit write = %v, want deleted session", err)
		}
		rows, err := db.ListEventSummaries(ctx, query)
		if err != nil || len(rows) != 1 || rows[0].SessionID != "" || rows[0].WorkspaceID != ws.ID ||
			rows[0].ProfileID != owner.ProfileID || rows[0].Outcome != "success" {
			t.Fatalf("workspace audit after deletion = %+v, error = %v", rows, err)
		}
		content := rows[0].ContentValue()
		var audit map[string]any
		if err := json.Unmarshal(content, &audit); err != nil || audit["pid"] != float64(process.PID) ||
			audit["attribution"] != process.Attribution || audit["outcome"] != "terminated" ||
			audit["owner_workspace_id"] != ws.ID || audit["owner_profile_id"] != owner.ProfileID ||
			audit[watchEventsPayloadErrorKey] != nil || bytes.Contains(content, []byte(owner.SessionID)) {
			t.Fatalf("invalid process audit = %s, error = %v", content, err)
		}
		for _, scope := range []store.EventSummaryQuery{
			{ReadScope: query.ReadScope, SessionID: owner.SessionID, Limit: 10},
			{ReadScope: query.ReadScope, WorkspaceID: "another-workspace", Limit: 10},
			{ReadScope: store.ReadScope{ProfileID: "another-profile"}, WorkspaceID: ws.ID, Limit: 10},
		} {
			if other, err := db.ListEventSummaries(ctx, scope); err != nil || len(other) != 0 {
				t.Fatalf("audit outside the owner scope = %+v, error = %v", other, err)
			}
		}
	})
	for _, toolID := range []toolspkg.ToolID{toolspkg.ToolIDSessionStop, toolspkg.ToolIDSessionArchive} {
		t.Run("Should preserve process policy for "+string(toolID), func(t *testing.T) {
			t.Parallel()
			for _, tc := range []struct {
				name        string
				policy      string
				scanFailure bool
				unsupported bool
				cancel      bool
				wait        bool
				async       bool
				timeout     bool
				wrapped     bool
				wantCode    toolspkg.ErrorCode
			}{
				{name: "Should keep omitted policy despite scan failure", scanFailure: true},
				{name: "Should keep explicit policy despite scan failure", policy: "keep", scanFailure: true},
				{name: "Should report terminate scan failure as backend failure", policy: "terminate", scanFailure: true, wantCode: toolspkg.ErrorCodeBackendFailed},
				{name: "Should refuse unsupported termination before mutation", policy: "terminate", unsupported: true, wantCode: toolspkg.ErrorCodeUnavailable},
				{name: "Should finish cleanup after lifecycle cancels the caller", policy: "terminate", cancel: true},
				{name: "Should finish waited stop cleanup after admission cancels the caller", policy: "terminate", cancel: true, wait: true},
				{name: "Should schedule cleanup after an asynchronous stop", policy: "terminate", async: true},
				{name: "Should retain cleanup after a lifecycle deadline", policy: "terminate", timeout: true},
				{name: "Should retain cleanup after a wrapped archive deadline", policy: "terminate", timeout: true, wrapped: true},
				{name: "Should retain cleanup after a waited stop deadline", policy: "terminate", timeout: true, wait: true},
				{name: "Should reject invalid policy before mutation", policy: "invalid", wantCode: toolspkg.ErrorCodeInvalidInput},
			} {
				if (tc.wait || tc.async) && toolID != toolspkg.ToolIDSessionStop {
					continue
				}
				if tc.wrapped && toolID != toolspkg.ToolIDSessionArchive {
					continue
				}
				t.Run(tc.name, func(t *testing.T) {
					t.Parallel()
					ctx, cancel := context.WithCancel(t.Context())
					defer cancel()
					processes := &nativeProcessPolicyService{supported: !tc.unsupported, alive: true}
					if tc.scanFailure {
						processes.refreshErr = errors.New("process table unavailable")
					}
					info := &session.Info{
						ID: "sess-target", WorkspaceID: "ws-1", ProfileID: store.DefaultProfileID,
						State: session.StateActive, Type: session.SessionTypeUser,
					}
					mutated := false
					awaited := false
					commit := func() {
						mutated = true
						if tc.cancel {
							cancel()
						}
					}
					manager := &nativeOrchestrationSessionManager{
						StatusFn: func(context.Context, string) (*session.Info, error) { return info, nil },
						StopWithCauseFn: func(stopCtx context.Context, _ string, _ session.StopCause, _ string) error {
							commit()
							if tc.timeout {
								return context.DeadlineExceeded
							}
							return stopCtx.Err()
						},
						ArchiveWithStopFn: func(archiveCtx context.Context, _ string, _ string) (*session.Info, error) {
							commit()
							if tc.timeout {
								if tc.wrapped {
									return nil, errors.Join(
										session.ErrSessionArchiveStopFailed,
										context.DeadlineExceeded,
									)
								}
								return nil, context.DeadlineExceeded
							}
							return info, archiveCtx.Err()
						},
						requestStopFn: func(context.Context, string, session.StopCause, string) error { commit(); return nil },
						awaitStoppedFn: func(waitCtx context.Context, id string) (session.StopOutcome, error) {
							if tc.timeout && !awaited {
								awaited = true
								return session.StopOutcome{}, context.DeadlineExceeded
							}
							awaited = id == info.ID
							if _, bounded := waitCtx.Deadline(); tc.policy == "terminate" && !bounded {
								t.Error("committed terminate wait has no deadline")
							}
							return session.StopOutcome{Verified: true, FinalState: session.StateStopped}, waitCtx.Err()
						},
					}
					registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
						Sessions: manager, Workspaces: nativeTestWorkspaceService(t),
						Processes: func() core.SessionProcessService { return processes },
					}, nativeApproveAllPolicyInputs())
					input := map[string]any{"session_id": info.ID}
					if tc.policy != "" {
						input["processes"] = tc.policy
					}
					switch toolID {
					case toolspkg.ToolIDSessionArchive:
						input["stop"] = true
					case toolspkg.ToolIDSessionStop:
						input["wait"] = !tc.async
					}
					encoded, err := json.Marshal(input)
					if err != nil {
						t.Fatal(err)
					}
					result, err := registry.Call(
						ctx,
						toolspkg.Scope{Operator: true, WorkspaceID: "ws-1"},
						toolspkg.CallRequest{
							ToolID: toolID, Input: encoded,
						},
					)
					if tc.timeout {
						if err == nil || processes.afterStop == nil || !processes.alive {
							t.Fatalf(
								"deadline error=%v callback=%t alive=%t",
								err,
								processes.afterStop != nil,
								processes.alive,
							)
						}
						awaited = true
						cleanupCtx, cleanupCancel := context.WithTimeout(t.Context(), time.Second)
						defer cleanupCancel()
						if err := processes.afterStop(cleanupCtx); err != nil {
							t.Fatal(err)
						}
						return
					}
					if tc.wantCode != "" {
						if mutated || !processes.alive {
							t.Fatalf("refused policy mutated lifecycle=%t alive=%t", mutated, processes.alive)
						}
						requireToolCode(t, err, tc.wantCode)
						return
					}
					// The registry response remains caller-bound (tools/dispatch.go); only
					// the committed cleanup must survive that caller's cancellation.
					if tc.cancel {
						requireToolCode(t, err, toolspkg.ErrorCodeCanceled)
					} else if err != nil || len(result.Structured) == 0 {
						t.Fatalf("lifecycle result=%s error=%v", result.Structured, err)
					}
					if !mutated {
						t.Fatal("successful preparation did not commit the lifecycle change")
					}
					if tc.async {
						if processes.afterStop == nil || !processes.alive {
							t.Fatal("asynchronous stop must register cleanup before terminating processes")
						}
						cleanupCtx, cleanupCancel := context.WithTimeout(t.Context(), time.Second)
						defer cleanupCancel()
						if err := processes.afterStop(cleanupCtx); err != nil {
							t.Fatal(err)
						}
						if !awaited {
							t.Fatal("registered callback did not await the target session stop")
						}
						return
					}
					if processes.alive != (tc.policy != "terminate") {
						t.Fatalf("policy=%q process alive=%t", tc.policy, processes.alive)
					}
				})
			}
		})
	}

	t.Run("Should clean up the processes of an archived tree in one operation", func(t *testing.T) {
		t.Parallel()
		processes := &nativeProcessPolicyService{supported: true, alive: true}
		tree := &nativeTreeSessions{
			StubSessionManager: nativeTestSessionManager("ws-1"),
			descendants: []*session.Info{
				{ID: "sess-child", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-1"},
			},
		}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Sessions: tree, Workspaces: nativeTestWorkspaceService(t),
			Processes: func() core.SessionProcessService { return processes },
		}, nativeApproveAllPolicyInputs())
		if _, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true, WorkspaceID: "ws-1"},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSessionArchive,
				Input:  json.RawMessage(`{"session_id":"sess-target","with_children":true,"processes":"terminate"}`),
			},
		); err != nil {
			t.Fatal(err)
		}
		if len(processes.operations) != 1 ||
			!slices.Equal(processes.operations[0], []string{"sess-target", "sess-child"}) {
			t.Fatalf("cleanup operations = %v, want one for the root and its child", processes.operations)
		}
	})
}

type nativeProcessPolicyService struct {
	afterStop  func(context.Context) error
	supported  bool
	refreshErr error
	alive      bool
	operations [][]string
}

func (s *nativeProcessPolicyService) Refresh(context.Context) (sessionprocess.Snapshot, error) {
	return sessionprocess.Snapshot{Supported: s.supported}, s.refreshErr
}
func (s *nativeProcessPolicyService) Summary(string) sessionprocess.Summary {
	return sessionprocess.Summary{Supported: s.supported}
}
func (*nativeProcessPolicyService) Acquire() func() { return func() {} }
func (s *nativeProcessPolicyService) AfterStop(_ string, await func(context.Context) error) {
	s.afterStop = await
}
func (*nativeProcessPolicyService) Terminate(
	context.Context,
	string,
	[]sessionprocess.Identity,
	sessionprocess.Scope,
	func(sessionprocess.Owner) bool,
) ([]sessionprocess.Result, error) {
	return nil, errors.New("lifecycle cleanup must stop every member in one operation")
}
func (s *nativeProcessPolicyService) TerminateSessions(
	ctx context.Context,
	ids []string,
	allowed func(sessionprocess.Owner) bool,
) ([]sessionprocess.Result, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if _, bounded := ctx.Deadline(); !bounded {
		return nil, errors.New("cleanup has no deadline")
	}
	for _, id := range ids {
		if !allowed(sessionprocess.Owner{SessionID: id, ProfileID: store.DefaultProfileID, WorkspaceID: "ws-1"}) ||
			allowed(sessionprocess.Owner{SessionID: id, ProfileID: "foreign", WorkspaceID: "ws-1"}) ||
			allowed(sessionprocess.Owner{SessionID: id, ProfileID: store.DefaultProfileID, WorkspaceID: "foreign"}) {
			return nil, errors.New("cleanup escaped the target owner")
		}
	}
	s.operations = append(s.operations, slices.Clone(ids))
	s.alive = false
	return []sessionprocess.Result{{Outcome: "terminated"}}, nil
}

// nativeLaterSessionManager records Move to Later requests on top of the shared session stub.
type nativeLaterSessionManager struct {
	targetReads int
	apitest.StubSessionManager
	pins   []string
	parked []session.LaterRequest
	seen   []string
	err    error
}

func (m *nativeLaterSessionManager) Pin(ctx context.Context, workspace, id string) (*session.Info, error) {
	if m.err != nil {
		return nil, m.err
	}
	m.pins = append(m.pins, "pin "+workspace+"/"+id)
	return m.Status(ctx, id)
}

func (m *nativeLaterSessionManager) Unpin(ctx context.Context, workspace, id string) (*session.Info, error) {
	if m.err != nil {
		return nil, m.err
	}
	m.pins = append(m.pins, "unpin "+workspace+"/"+id)
	return m.Status(ctx, id)
}

func (m *nativeLaterSessionManager) AttentionTargets(
	_ context.Context,
	profile, workspace, root string,
	ids []string,
) ([]store.AttentionTarget, error) {
	m.targetReads++
	wholeWorkspace := workspace == "ws-native" && len(ids) == 0
	selected := workspace == "" && slices.Equal(ids, []string{"sess-parent"})
	if profile != store.DefaultProfileID || root != "" || wholeWorkspace == selected {
		return nil, errors.New("unexpected native batch scope")
	}
	return []store.AttentionTarget{{ID: "sess-parent", ProfileID: profile, WorkspaceID: "ws-native"}}, nil
}

func (m *nativeLaterSessionManager) MarkAttentionSeenWithOptions(
	ctx context.Context,
	id string,
	opts session.AttentionSeenOptions,
) (*session.Info, error) {
	if opts.Result != nil {
		opts.Result.Marked = true
		opts.Result.Acknowledged = opts.AcknowledgeBlockers
	}
	if opts.DryRun {
		return &session.Info{ID: id}, nil
	}
	return m.MarkAttentionSeen(ctx, id)
}

func (m *nativeLaterSessionManager) MarkAttentionSeen(_ context.Context, id string) (*session.Info, error) {
	if m.err != nil {
		return nil, m.err
	}
	m.seen = append(m.seen, id)
	return &session.Info{ID: id, State: session.StateActive}, nil
}

func (m *nativeLaterSessionManager) MoveToLater(
	_ context.Context, _ string, id string, req session.LaterRequest,
) (*session.Info, error) {
	if m.err != nil {
		return nil, m.err
	}
	m.parked = append(m.parked, req)
	return &session.Info{ID: id, State: session.StateStopped}, nil
}

func (m *nativeLaterSessionManager) ResumeFromLater(
	_ context.Context, _ string, id string, _ bool,
) (*session.Info, error) {
	return &session.Info{ID: id, State: session.StateStopped}, nil
}

// Invariant: native reply delivery crosses only the verified peer boundary; all other access stays denied.
// Owner: native session_prompt registry suite; session policy owns durable provenance verification.
type replyAccessNativeSessionManager struct{ originNativeSessionManager }

func (m replyAccessNativeSessionManager) CanReplyToSession(
	_ context.Context,
	sender, target, message string,
) (bool, error) {
	return sender == "sender" && target == "target" && message == "received", nil
}
func TestNativeSessionPromptCrossWorkspaceReply(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, workspace, reply, profile string
		extra                           string
		user                            bool
		allowed                         bool
	}{
		{"Should allow a verified reply with implicit workspace", "", "received", store.DefaultProfileID, "", false, true},
		{"Should allow a verified reply with explicit workspace", "ws-target", "received", store.DefaultProfileID, "", false, true},
		{"Should deny an unsolicited send", "ws-target", "", store.DefaultProfileID, "", false, false},
		{"Should deny a forged reply", "ws-target", "forged", store.DefaultProfileID, "", false, false},
		{"Should deny a foreign profile", "ws-target", "received", "other-profile", "", false, false},
		{"Should reply to User with implicit workspace", "", "received", store.DefaultProfileID, "", true, true},
		{"Should reply to User with explicit workspace", "@user", "received", store.DefaultProfileID, "", true, true},
		{"Should deny reply attachments", "ws-target", "received", store.DefaultProfileID, "attachments", false, false},
		{"Should deny reply runtime override", "ws-target", "received", store.DefaultProfileID, "runtime", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			sent := false
			sentTo := ""
			base := nativeTestSessionManager("ws-origin")
			base.StatusFn = func(_ context.Context, id string) (*session.Info, error) {
				ws, profile := "ws-origin", store.DefaultProfileID
				if id == "target" {
					ws, profile = "ws-target", tc.profile
					if tc.user {
						ws = ""
					}
				}
				return &session.Info{ID: id, WorkspaceID: ws, ProfileID: profile, State: session.StateActive}, nil
			}
			base.SendPromptFn = func(_ context.Context, id string, opts session.SendPromptOpts) (session.SendPromptResult, error) {
				sent = true
				sentTo = id
				return session.SendPromptResult{Status: "accepted", MessageID: opts.MessageID}, nil
			}
			registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
				Sessions:   replyAccessNativeSessionManager{originNativeSessionManager{SessionManager: base}},
				Workspaces: nativeUserWorkspaceService{nativeTestWorkspaceService(t)},
			}, nativeApproveAllPolicyInputs())
			payload := map[string]any{
				"workspace":       tc.workspace,
				"session_id":      "target",
				"message":         "pong",
				"message_id":      "reply",
				"idempotency_key": "reply",
			}
			if tc.reply != "" {
				payload["in_reply_to"] = tc.reply
			}
			if tc.extra == "attachments" {
				payload[tc.extra] = []string{"secret.txt"}
			}
			if tc.extra == "runtime" {
				payload[tc.extra] = map[string]string{"provider": "codex"}
			}
			input, err := json.Marshal(payload)
			if err != nil {
				t.Fatal(err)
			}
			_, err = registry.Call(
				t.Context(),
				toolspkg.Scope{SessionID: "sender", WorkspaceID: "ws-origin", ProfileID: store.DefaultProfileID},
				toolspkg.CallRequest{ToolID: toolspkg.ToolIDSessionPrompt, Input: input},
			)
			if tc.allowed {
				if err != nil || !sent || sentTo != "target" {
					t.Fatalf("reply sent=%v, error=%v", sent, err)
				}
			} else {
				requireToolReason(t, err, toolspkg.ErrToolDenied, toolspkg.ReasonWorkspaceAccessDenied)
				if sent {
					t.Fatal("denied send reached admission")
				}
			}
		})
	}
}

func TestAgentMemoryNativeTools(t *testing.T) {
	t.Run("Should mutate only the calling always-on agent memory through the registry", func(t *testing.T) {
		t.Parallel()
		memory := agentmemory.NewStore(t.TempDir())
		catalog := newResourceCatalog(cloneAgentDef)
		agent := compozyconfig.AgentDef{Name: "coder", Kind: compozyconfig.AgentKindAlwaysOn}
		catalog.Replace(
			1,
			[]resources.Record[compozyconfig.AgentDef]{
				{ID: "coder", Scope: resources.ResourceScope{Kind: resources.ResourceScopeKindUser}, Spec: agent},
			},
		)
		workspace := nativeTestWorkspaceServiceWithRoot(t, t.TempDir())
		workspace.ResolveForProfileFn = func(ctx context.Context, ref, _ string) (workspacepkg.ResolvedWorkspace, error) {
			return workspace.ResolveFn(ctx, ref)
		}
		caller := &instanceAdmissionInputs{
			caller: agentinstance.Caller{
				InstanceID: "instance-memory",
				AgentName:  "coder",
				ProfileID:  store.DefaultProfileID,
			},
		}
		registry := newDaemonNativeRegistry(
			t,
			&daemonNativeToolsDeps{
				AgentMemory:       memory,
				AgentCatalog:      agentCatalogDependency(catalog),
				Sessions:          nativeTestSessionManager("ws-1"),
				Workspaces:        workspace,
				WorkspaceResolver: workspace,
				AgentInstances: func() *core.AgentInstanceAPI {
					return &core.AgentInstanceAPI{Authority: agentinstance.Authority{Callers: caller}}
				},
			},
			nativeApproveAllPolicyInputs(),
		)
		scope := toolspkg.Scope{
			SessionID:   "sess-memory",
			AgentName:   "coder",
			WorkspaceID: "ws-1",
			ProfileID:   store.DefaultProfileID,
		}
		for _, item := range []struct {
			id    toolspkg.ToolID
			input string
		}{
			{toolspkg.ToolIDAgentMemoryAdd, `{"text":"remember previews"}`},
			{toolspkg.ToolIDAgentMemoryReplace, `{"match":"previews","text":"deployments"}`},
			{toolspkg.ToolIDAgentMemoryChanges, `{}`},
			{toolspkg.ToolIDAgentMemorySearch, `{"query":"deployments"}`},
			{toolspkg.ToolIDAgentMemorySearch, `{"document":"current"}`},
			{toolspkg.ToolIDAgentMemoryRemove, `{"match":"deployments"}`},
		} {
			result, err := registry.Call(
				t.Context(),
				scope,
				toolspkg.CallRequest{ToolID: item.id, Input: json.RawMessage(item.input)},
			)
			if err != nil {
				t.Fatal(err)
			}
			if item.id == toolspkg.ToolIDAgentMemorySearch &&
				!strings.Contains(string(result.Structured), "remember deployments") {
				t.Fatalf("search lost note: %s", result.Structured)
			}
			if item.input == `{"document":"current"}` &&
				!strings.Contains(string(result.Structured), `"entry_digest":`) {
				t.Fatalf("missing entry digest: %s", result.Structured)
			}
			if item.id == toolspkg.ToolIDAgentMemoryRemove &&
				!strings.Contains(string(result.Structured), `"removed":1`) {
				t.Fatalf("wrong removal count: %s", result.Structured)
			}
		}
		archived, err := registry.Call(t.Context(), scope, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDAgentMemorySearch, Input: json.RawMessage(`{"document":"archive"}`),
		})
		if err != nil || !strings.Contains(string(archived.Structured), `"results":[]`) {
			t.Fatalf("archive = %s, error = %v", archived.Structured, err)
		}
		doc, err := memory.Read(agentmemory.Key{ProfileID: store.DefaultProfileID, Origin: "user", Agent: "coder"})
		if err != nil {
			t.Fatal(err)
		}
		if doc.Content != "" {
			t.Fatalf("remove left notes: %s", doc.Content)
		}
		memoryKey := agentmemory.Key{ProfileID: store.DefaultProfileID, Origin: "user", Agent: "coder"}
		if _, err := memory.AddRule(memoryKey, "File issues through report-writer"); err != nil {
			t.Fatal(err)
		}
		for _, item := range []struct {
			id    toolspkg.ToolID
			input string
		}{
			{toolspkg.ToolIDAgentMemoryReplace, `{"match":"report-writer","text":"anyone"}`},
			{toolspkg.ToolIDAgentMemoryRemove, `{"match":"File issues"}`},
		} {
			_, err := registry.Call(
				t.Context(),
				scope,
				toolspkg.CallRequest{ToolID: item.id, Input: json.RawMessage(item.input)},
			)
			requireToolCode(t, err, toolspkg.ErrorCodeDenied)
			if toolErr, ok := errors.AsType[*toolspkg.ToolError](err); !ok ||
				!strings.HasPrefix(toolErr.PublicMessage, "agent_memory_rule_protected: operator rules") {
				t.Fatalf("%s rule refusal hides its reason: %v", item.id, err)
			}
		}
		if rules, err := memory.Rules(memoryKey); err != nil || len(rules) != 1 {
			t.Fatalf("operator rule after agent writes = %v, %v", rules, err)
		}
		if _, _, err := memory.Remove(memoryKey, "File issues"); err != nil {
			t.Fatal(err)
		}
		caller.caller.InstanceID = ""
		for _, item := range []struct {
			id    toolspkg.ToolID
			input string
		}{
			{toolspkg.ToolIDAgentMemoryAdd, `{"text":"unauthorized"}`},
			{toolspkg.ToolIDAgentMemoryReplace, `{"match":"note","text":"unauthorized"}`},
			{toolspkg.ToolIDAgentMemoryRemove, `{"match":"note"}`},
			{toolspkg.ToolIDAgentMemorySearch, `{"query":"note"}`},
		} {
			t.Run("Should deny "+string(item.id)+" outside the owning main session", func(t *testing.T) {
				_, err := registry.Call(
					t.Context(),
					scope,
					toolspkg.CallRequest{ToolID: item.id, Input: json.RawMessage(item.input)},
				)
				requireToolCode(t, err, toolspkg.ErrorCodeDenied)
				detail, ok := errors.AsType[*toolspkg.ToolError](err)
				if !ok || !strings.Contains(detail.PublicMessage, "owning always-on-agent main session") ||
					strings.Contains(detail.PublicMessage, "approve-all") {
					t.Fatalf("memory refusal = %v", err)
				}
			})
		}
		caller.caller.InstanceID = "instance-memory"
		if _, err := registry.Call(
			t.Context(),
			scope,
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDAgentMemoryAdd,
				Input:  json.RawMessage(`{"text":"leak","agent":"other"}`),
			},
		); err == nil {
			t.Fatal("accepted target override")
		}
		agent.Kind = compozyconfig.AgentKindOnDemand
		catalog.Replace(
			2,
			[]resources.Record[compozyconfig.AgentDef]{
				{ID: "coder", Scope: resources.ResourceScope{Kind: resources.ResourceScopeKindUser}, Spec: agent},
			},
		)
		if _, err := registry.Call(
			t.Context(),
			scope,
			toolspkg.CallRequest{ToolID: toolspkg.ToolIDAgentMemoryAdd, Input: json.RawMessage(`{"text":"refuse"}`)},
		); err == nil ||
			!strings.Contains(err.Error(), "agent_not_always_on") {
			t.Fatalf("on-demand result: %v", err)
		}
	})
}

func TestNativeSessionPending(t *testing.T) {
	t.Parallel()
	for _, descendants := range []bool{false, true} {
		t.Run(
			fmt.Sprintf("Should preserve pending identity and deadline with descendants %v", descendants),
			func(t *testing.T) {
				t.Parallel()
				manager := nativeTestSessionManager("ws-1")
				deadline := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
				calls := 0
				read := func(_ context.Context, id string, statuses []string) ([]store.PendingInteraction, error) {
					calls++
					if id != "sess-1" || len(statuses) != 0 {
						t.Fatalf("query = %s/%v", id, statuses)
					}
					return []store.PendingInteraction{
						{
							SessionID:         "child",
							InteractionID:     "interaction",
							ProviderRequestID: "request",
							Kind:              "permission",
							Status:            "pending",
							ExpiresAt:         &deadline,
						},
					}, nil
				}
				if descendants {
					manager.Attention.DescendantPendingFn = read
				} else {
					manager.Attention.PendingFn = read
				}
				registry := newDaemonNativeRegistry(
					t,
					&daemonNativeToolsDeps{Workspaces: nativeTestWorkspaceService(t), Sessions: manager},
					nativeApproveAllPolicyInputs(),
				)
				result, err := registry.Call(
					t.Context(),
					toolspkg.Scope{Operator: true},
					toolspkg.CallRequest{
						ToolID: toolspkg.ToolIDSessionPendingInteractions,
						Input: json.RawMessage(
							fmt.Sprintf(`{"workspace":"ws-1","session_id":"sess-1","descendants":%v}`, descendants),
						),
					},
				)
				if err != nil {
					t.Fatal(err)
				}
				var response contract.SessionInteractionsResponse
				if err := json.Unmarshal(result.Structured, &response); err != nil {
					t.Fatal(err)
				}
				if len(response.Interactions) != 1 || response.Interactions[0].SessionID != "child" ||
					response.Interactions[0].ExpiresAt == nil ||
					!response.Interactions[0].ExpiresAt.Equal(deadline) {
					t.Fatalf("response = %#v", response)
				}
				_, err = registry.Call(
					t.Context(),
					toolspkg.Scope{Operator: true},
					toolspkg.CallRequest{
						ToolID: toolspkg.ToolIDSessionPendingInteractions,
						Input:  json.RawMessage(`{"workspace":"ws-foreign","session_id":"sess-1"}`),
					},
				)
				requireToolCode(t, err, toolspkg.ErrorCodeDenied)
				if calls != 1 {
					t.Fatalf("read calls = %d", calls)
				}
			},
		)
	}
}

func TestNativeHiddenTriage(t *testing.T) {
	for _, id := range []toolspkg.ToolID{toolspkg.ToolIDSessionPrompt, toolspkg.ToolIDSessionStop, toolspkg.ToolIDSessionStatus} {
		t.Run("Should refuse triage through "+id.String(), func(t *testing.T) {
			t.Parallel()
			base := nativeTestSessionManager("ws-1")
			base.StatusFn = func(context.Context, string) (*session.Info, error) {
				return &session.Info{
					ID:          "hidden",
					WorkspaceID: "ws-1",
					ProfileID:   store.DefaultProfileID,
					Type:        session.SessionTypeTriage,
					State:       session.StateActive,
				}, nil
			}
			base.StopFn = func(context.Context, string) error { t.Error("public stop reached triage"); return nil }
			base.SendPromptFn = func(context.Context, string, session.SendPromptOpts) (session.SendPromptResult, error) {
				t.Error("public prompt reached triage")
				return session.SendPromptResult{}, nil
			}
			registry := newDaemonNativeRegistry(
				t,
				&daemonNativeToolsDeps{Sessions: base, Workspaces: nativeTestWorkspaceService(t)},
				nativeApproveAllPolicyInputs(),
			)
			input := `{"workspace":"ws-1","session_id":"hidden"}`
			switch id {
			case toolspkg.ToolIDSessionPrompt:
				input = `{"workspace":"ws-1","session_id":"hidden","message":"Run work","message_id":"msg-hidden","idempotency_key":"hidden-key"}`
			case toolspkg.ToolIDSessionStop:
				input = `{"session_id":"hidden","wait":true}`
			}
			_, err := registry.Call(
				t.Context(),
				toolspkg.Scope{Operator: true, WorkspaceID: "ws-1", ProfileID: store.DefaultProfileID},
				toolspkg.CallRequest{ToolID: id, Input: json.RawMessage(input)},
			)
			if !errors.Is(err, session.ErrSessionNotFound) {
				t.Fatalf("triage error=%v", err)
			}
		})
	}
}

// nativeTreeSessions adds the tree operations to the native session stub.
type nativeTreeSessions struct {
	*apitest.StubSessionManager
	calls       []session.ArchiveTreeOptions
	descendants []*session.Info
	err         error
}

func (m *nativeTreeSessions) Descendants(context.Context, string, string) ([]*session.Info, error) {
	return nil, nil
}

func (m *nativeTreeSessions) ArchiveWithChildren(
	_ context.Context, workspaceID, id string, opts session.ArchiveTreeOptions,
) (*session.Tree, error) {
	if m.err != nil {
		return nil, m.err
	}
	m.calls = append(m.calls, opts)
	root := &session.Info{ID: id, ProfileID: store.DefaultProfileID, WorkspaceID: workspaceID}
	return &session.Tree{Root: root, Descendants: m.descendants}, nil
}

func (m *nativeTreeSessions) DeleteWithChildren(context.Context, string, string) ([]string, error) {
	return nil, nil
}

type subagentLimitStub struct {
	session.SubagentService
	limit session.SubagentPermissionLimit
}

func (s *subagentLimitStub) PermissionLimit(
	context.Context, *session.Info, session.SubagentTarget,
) (session.SubagentPermissionLimit, error) {
	return s.limit, nil
}

// The native move-to-profile binding owns the caller fence, the target-profile write
// authorization, and public refusal codes; the session manager owns the move itself.
func TestNativeSessionMoveToProfile(t *testing.T) {
	t.Parallel()

	const targetID = "01PROFILEWORK00000000000000"
	newRegistry := func(
		t *testing.T, decision workspaceaccess.Decision, move func(session.MoveToProfileOpts) error,
	) (*toolspkg.RuntimeRegistry, *recordingNativeWorkspaceAccessPolicy, *[]session.MoveToProfileOpts) {
		t.Helper()
		calls := []session.MoveToProfileOpts{}
		sessions := nativeTestSessionManager("ws-move")
		sessions.MoveToProfileFn = func(
			_ context.Context, opts session.MoveToProfileOpts,
		) (session.MoveToProfileResult, error) {
			calls = append(calls, opts)
			if err := move(opts); err != nil {
				return session.MoveToProfileResult{}, err
			}
			return session.MoveToProfileResult{
				Copy:       &session.Info{ID: "sess-copy", ProfileID: targetID, WorkspaceID: "ws-move"},
				Original:   &session.Info{ID: opts.SessionID, ProfileID: opts.ProfileID, WorkspaceID: "ws-move"},
				WorktreeID: "wt-copy",
				Branch:     "feature/move",
			}, nil
		}
		policy := &recordingNativeWorkspaceAccessPolicy{decision: decision}
		registry := newDaemonNativeRegistryWithPolicyResolverAndWorkspaceAccess(t, &daemonNativeToolsDeps{
			Sessions: sessions, Workspaces: nativeTestWorkspaceService(t), WorkspaceAccess: policy,
			Profiles: nativeProfileReaderStub{profiles: []profilepkg.WithCounts{
				{ID: store.DefaultProfileID, Name: "default", State: profilepkg.StateActive},
				{ID: targetID, Name: "work", State: profilepkg.StateActive},
			}},
		}, toolspkg.NewStaticPolicyInputResolver(nativeApproveAllPolicyInputs()), policy)
		return registry, policy, &calls
	}
	request := func(sessionID string) toolspkg.CallRequest {
		return toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDSessionMoveToProfile,
			Input:  json.RawMessage(`{"session_id":"` + sessionID + `","target_profile":"work"}`),
		}
	}
	agent := toolspkg.Scope{SessionID: "sess-agent", WorkspaceID: "ws-move", AgentName: "coder"}

	t.Run("Should move another session once the policy admits the target-profile write", func(t *testing.T) {
		t.Parallel()
		registry, policy, calls := newRegistry(t, workspaceaccess.Decision{Allowed: true}, func(
			session.MoveToProfileOpts,
		) error {
			return nil
		})
		result, err := registry.Call(t.Context(), agent, request("sess-source"))
		if err != nil {
			t.Fatalf("Registry.Call(session_move_to_profile) error = %v", err)
		}
		var moved struct {
			Session    struct{ ID string }
			Original   struct{ ID string }
			WorktreeID string `json:"worktree_id"`
			Branch     string
		}
		if err := json.Unmarshal(result.Structured, &moved); err != nil {
			t.Fatalf("json.Unmarshal(structured) error = %v", err)
		}
		if moved.Session.ID != "sess-copy" || moved.Original.ID != "sess-source" ||
			moved.WorktreeID != "wt-copy" || moved.Branch != "feature/move" {
			t.Fatalf("move result = %+v, want copy sess-copy of sess-source on wt-copy/feature/move", moved)
		}
		if len(*calls) != 1 || (*calls)[0].TargetProfileID != targetID || (*calls)[0].SessionID != "sess-source" ||
			(*calls)[0].ProfileID != store.DefaultProfileID {
			t.Fatalf("MoveToProfile() calls = %#v, want one move of sess-source to %s", *calls, targetID)
		}
		if policy.calls != 1 || policy.last.Target.ProfileID != targetID || policy.last.ReadOnly {
			t.Fatalf("policy request = %d %#v, want one write to %s", policy.calls, policy.last, targetID)
		}
	})

	t.Run("Should deny the move without permission to write the target profile", func(t *testing.T) {
		t.Parallel()
		registry, _, calls := newRegistry(t, workspaceaccess.Decision{
			Denial: workspaceaccess.DenialModeDenyAll,
		}, func(session.MoveToProfileOpts) error { return nil })
		_, err := registry.Call(t.Context(), agent, request("sess-source"))
		if !errors.Is(err, toolspkg.ErrToolDenied) || len(*calls) != 0 {
			t.Fatalf("denied move error = %v calls = %d, want denied before moving", err, len(*calls))
		}
	})

	t.Run("Should deny a non-operator call without a session", func(t *testing.T) {
		t.Parallel()
		registry, policy, calls := newRegistry(t, workspaceaccess.Decision{Allowed: true}, func(
			session.MoveToProfileOpts,
		) error {
			return nil
		})
		_, err := registry.Call(t.Context(), toolspkg.Scope{WorkspaceID: "ws-move"}, request("sess-source"))
		if !errors.Is(err, toolspkg.ErrToolDenied) || len(*calls) != 0 || policy.calls != 0 {
			t.Fatalf("sessionless move error = %v calls = %d policy = %d, want denied", err, len(*calls), policy.calls)
		}
	})

	t.Run("Should deny the target-profile write of a non-operator scope without a session", func(t *testing.T) {
		t.Parallel()
		policy := &recordingNativeWorkspaceAccessPolicy{decision: workspaceaccess.Decision{Allowed: true}}
		native := &daemonNativeTools{deps: &daemonNativeToolsDeps{WorkspaceAccess: policy}}
		err := native.authorizeNativeProfileMove(
			t.Context(), toolspkg.Scope{WorkspaceID: "ws-move"}, request("sess-source"), "work", targetID,
		)
		if !errors.Is(err, toolspkg.ErrToolDenied) || policy.calls != 0 {
			t.Fatalf(
				"sessionless authorization error = %v policy = %d, want denied before the policy", err, policy.calls,
			)
		}
	})

	t.Run("Should refuse an agent moving its own session", func(t *testing.T) {
		t.Parallel()
		registry, policy, calls := newRegistry(t, workspaceaccess.Decision{Allowed: true}, func(
			session.MoveToProfileOpts,
		) error {
			return nil
		})
		_, err := registry.Call(t.Context(), agent, request(agent.SessionID))
		requireToolReason(t, err, toolspkg.ErrToolDenied, toolspkg.ReasonSelfTargetDenied)
		if len(*calls) != 0 || policy.calls != 0 {
			t.Fatalf("self move calls = %d policy = %d, want none", len(*calls), policy.calls)
		}
	})

	t.Run("Should preserve the refusal code of a move the manager refuses", func(t *testing.T) {
		t.Parallel()
		registry, _, _ := newRegistry(t, workspaceaccess.Decision{Allowed: true}, func(
			session.MoveToProfileOpts,
		) error {
			return &session.ProfileMoveError{
				Reason: session.ProfileMoveRefusalWorktreeDirty, Message: "uncommitted changes",
			}
		})
		operator := toolspkg.Scope{Operator: true, WorkspaceID: "ws-move"}
		_, err := registry.Call(t.Context(), operator, request("sess-source"))
		got, ok := errors.AsType[*toolspkg.ToolError](err)
		if !ok || string(got.Code) != "session_move_to_profile_worktree_dirty" {
			t.Fatalf("refused move error = %v, want session_move_to_profile_worktree_dirty", err)
		}
	})
}

func TestNativeSessionChanges(t *testing.T) {
	t.Run("Should log sanitized failures and keep public errors fixed", func(t *testing.T) {
		t.Parallel()
		var logs bytes.Buffer
		root := "/private/project"
		external := "/outside/private-orderfile"
		cause := fmt.Errorf(
			"%w: git diff at %s orderfile '%s': %w",
			changes.ErrUnavailable,
			root,
			external,
			context.DeadlineExceeded,
		)
		result, err := nativeChangesError(t.Context(), slog.New(slog.NewTextHandler(&logs, nil)), root, cause)
		if err != nil || !bytes.Contains(result.Structured, []byte("changes_unavailable")) ||
			bytes.Contains(result.Structured, []byte("deadline")) {
			t.Fatalf("result=%s err=%v", result.Structured, err)
		}
		if strings.Contains(logs.String(), external) || strings.Contains(logs.String(), root) ||
			!strings.Contains(logs.String(), "deadline exceeded") {
			t.Fatalf("logs=%s", &logs)
		}
	})

	for _, mode := range []string{"once", "continuous", "capped"} {
		continuous := mode == "continuous"
		t.Run(fmt.Sprintf("Should fence changing summary fingerprints mode=%s", mode), func(t *testing.T) {
			t.Parallel()
			root, rootErr := projectfiles.CanonicalRoot(projectfiles.Root{AbsPath: t.TempDir()})
			if rootErr != nil {
				t.Fatal(rootErr)
			}
			for _, args := range [][]string{{"init"}, {"-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "--allow-empty", "-m", "initial"}} {
				cmd := exec.CommandContext(t.Context(), "git", args...)
				cmd.Dir = root.AbsPath
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("%s %v", out, err)
				}
			}
			path := filepath.Join(root.AbsPath, "a.go")
			if err := os.WriteFile(path, []byte("first\n"), 0600); err != nil {
				t.Fatal(err)
			}
			engine := &editingChangesEngine{
				Engine:     changes.NewEngine(),
				t:          t,
				path:       path,
				continuous: continuous,
				capped:     mode == "capped",
			}
			summary, patches, err := readSessionChanges(
				t.Context(),
				engine,
				root,
				changes.Request{Scope: changes.Uncommitted},
				[]string{"a.go"},
			)
			if engine.capped {
				if err != nil || len(patches) != 1 || engine.calls != 1 {
					t.Fatalf("capped patches=%+v calls=%d err=%v", patches, engine.calls, err)
				}
				return
			}
			if engine.calls != 2 {
				t.Fatalf("summary calls=%d err=%v", engine.calls, err)
			}
			if continuous {
				if !errors.Is(err, changes.ErrStale) {
					t.Fatalf("error=%v", err)
				}
			} else if err != nil || len(patches) != 1 || patches[0].Fingerprint != summary.Files[0].Fingerprint {
				t.Fatalf("mixed response: %+v %+v %v", summary, patches, err)
			}
		})
	}

	t.Parallel()
	t.Run("Should return real changes and gate sensitive patches", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		for _, args := range [][]string{{"init"}, {"-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "--allow-empty", "-m", "initial"}} {
			cmd := exec.CommandContext(t.Context(), "git", args...)
			cmd.Dir = root
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("git: %v %s", err, out)
			}
		}
		if err := os.WriteFile(filepath.Join(root, "c.go"), []byte("package changed\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, ".env"), []byte("SECRET=private\n"), 0600); err != nil {
			t.Fatal(err)
		}
		registry := newDaemonNativeRegistry(
			t,
			&daemonNativeToolsDeps{
				Sessions:   nativeTestSessionManager("ws-1"),
				Workspaces: nativeTestWorkspaceServiceWithRootAndIdentity(t, root, "stable-ws-1"),
			},
			nativeApproveAllPolicyInputs(),
		)
		result, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true, ProfileID: store.DefaultProfileID},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSessionChanges,
				Input: json.RawMessage(
					`{"workspace":"ws-1","session_id":"sess-1","scope":"uncommitted","patch_paths":["c.go",".env"]}`,
				),
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		var response struct {
			contract.SessionChangesResponse
			Patches []contract.ChangePatchPayload `json:"patches"`
		}
		if err := json.Unmarshal(result.Structured, &response); err != nil {
			t.Fatal(err)
		}
		if response.Revision == "" || len(response.Patches) != 2 ||
			!strings.Contains(response.Patches[0].Patch, "package changed") ||
			!response.Patches[1].Sensitive ||
			bytes.Contains(result.Structured, []byte("SECRET")) ||
			bytes.Contains(result.Structured, []byte(root)) {
			t.Fatalf("response: %s", result.Structured)
		}
		if response.Root.WorkspaceID != "ws-1" {
			t.Fatalf("root workspace_id=%q want the public registry ID", response.Root.WorkspaceID)
		}
		if err := os.Symlink(filepath.Join(root, ".git", "config"), filepath.Join(root, "protected.txt")); err != nil {
			t.Fatal(err)
		}
		protected, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true, ProfileID: store.DefaultProfileID},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSessionChanges,
				Input: json.RawMessage(
					`{"workspace":"ws-1","session_id":"sess-1","scope":"uncommitted","patch_paths":["protected.txt"]}`,
				),
			},
		)
		if err != nil || !bytes.Contains(protected.Structured, []byte("path_denied")) ||
			bytes.Contains(protected.Structured, []byte(root)) {
			t.Fatalf("protected result %s error %v", protected.Structured, err)
		}
	})
	t.Run("Should classify unknown and user scope sessions", func(t *testing.T) {
		t.Parallel()
		n := &daemonNativeTools{
			deps: &daemonNativeToolsDeps{
				Sessions: &apitest.StubSessionManager{
					StatusFn: func(_ context.Context, id string) (*session.Info, error) {
						if id == "missing" {
							return nil, session.ErrSessionNotFound
						}
						return &session.Info{ID: id, WorkspaceID: "ws-1", ProfileID: store.DefaultProfileID}, nil
					},
				},
				Workspaces: nativeTestWorkspaceService(t),
			},
		}
		result, err := n.sessionChanges(
			t.Context(),
			toolspkg.Scope{WorkspaceID: "ws-1", ProfileID: store.DefaultProfileID},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSessionChanges,
				Input:  json.RawMessage(`{"session_id":"missing"}`),
			},
		)
		if err != nil || !bytes.Contains(result.Structured, []byte("session_not_found")) {
			t.Fatalf("result %s err %v", result.Structured, err)
		}
	})
	t.Run("Should return root unavailable for user scope sessions", func(t *testing.T) {
		t.Parallel()
		service := nativeTestWorkspaceService(t)
		service.ResolveUserFn = func(context.Context, string) (workspacepkg.ResolvedWorkspace, error) {
			return workspacepkg.ResolvedWorkspace{Scope: workspacepkg.ScopeUser}, nil
		}
		n := &daemonNativeTools{
			deps: &daemonNativeToolsDeps{Sessions: nativeTestSessionManager(""), Workspaces: service},
		}
		result, err := n.sessionChanges(
			t.Context(),
			toolspkg.Scope{ProfileID: store.DefaultProfileID},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSessionChanges,
				Input:  json.RawMessage(`{"workspace":"@user","session_id":"sess-user"}`),
			},
		)
		if err != nil || !bytes.Contains(result.Structured, []byte("root_unavailable")) {
			t.Fatalf("result %s err %v", result.Structured, err)
		}
	})
}

type editingChangesEngine struct {
	changes.Engine
	t          *testing.T
	path       string
	calls      int
	continuous bool
	capped     bool
}

func (e *editingChangesEngine) Summary(
	ctx context.Context,
	root projectfiles.Root,
	req changes.Request,
) (changes.Summary, error) {
	e.t.Helper()
	s, err := e.Engine.Summary(ctx, root, req)
	e.calls++
	if e.capped {
		s.Files = nil
		s.Truncated = true
		return s, err
	}
	if e.continuous || e.calls == 1 {
		if err := os.WriteFile(e.path, []byte(fmt.Sprintf("edit %d\n", e.calls)), 0600); err != nil {
			e.t.Fatal(err)
		}
	}
	return s, err
}

func TestNativeResultViewHelper(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		view toolspkg.ResultView
		full func(map[string]any) any
		want string
	}{
		{"Should default an empty view to compact", "", nil, `{"id":"x"}`},
		{"Should project compact", toolspkg.ResultViewCompact, nil, `{"id":"x"}`},
		{"Should return the original full value", toolspkg.ResultViewFull, nil, `{"extra":"detail","id":"x"}`},
		{"Should apply a full wrapper", toolspkg.ResultViewFull, func(p map[string]any) any { return map[string]any{"record": p} }, `{"record":{"extra":"detail","id":"x"}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			views := resultViews[map[string]any]{
				Compact: func(p map[string]any) any { return map[string]any{"id": p["id"]} },
				Full:    tc.full,
				Preview: func(map[string]any) string { return "x" },
			}
			got, err := views.result(tc.view, map[string]any{"id": "x", "extra": "detail"})
			if err != nil {
				t.Fatal(err)
			}
			if string(got.Structured) != tc.want || got.Preview != "x" {
				t.Fatalf("result=%#v", got)
			}
		})
	}
}

type nativeResultViewFixture struct {
	ToolID   toolspkg.ToolID
	Name     string
	Result   func(toolspkg.ResultView) (toolspkg.ToolResult, error)
	MustKeep []string
}

func TestNativeResultViewContracts(t *testing.T) {
	t.Parallel()
	fixtures := map[toolspkg.ToolID][]nativeResultViewFixture{}
	for _, family := range nativeResultViewFixtureFamilies {
		for _, row := range family(t) {
			fixtures[row.ToolID] = append(fixtures[row.ToolID], row)
		}
	}
	for _, descriptor := range builtintools.NativeDescriptors() {
		if descriptor.ResultViews() == nil {
			continue
		}
		t.Run("Should preserve both result contracts for "+descriptor.ID.String(), func(t *testing.T) {
			t.Parallel()
			if err := descriptor.Validate(); err != nil {
				t.Fatal(err)
			}
			rows := fixtures[descriptor.ID]
			if len(rows) == 0 {
				t.Fatalf("missing view fixture for %s", descriptor.ID)
			}
			var compactSchema, fullSchema map[string]any
			if err := json.Unmarshal(descriptor.ResultViews().Compact.Schema, &compactSchema); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(descriptor.ResultViews().Full.Schema, &fullSchema); err != nil {
				t.Fatal(err)
			}
			for _, path := range nativeResultSchemaPaths(compactSchema, nil) {
				if !nativeResultSchemaAcceptsPath(fullSchema, path) {
					t.Fatalf(
						"%s compact schema path %s is not accepted by full",
						descriptor.ID,
						strings.Join(path, "."),
					)
				}
			}
			for _, row := range rows {
				compact, err := row.Result(toolspkg.ResultViewCompact)
				if err != nil {
					t.Fatal(err)
				}
				full, err := row.Result(toolspkg.ResultViewFull)
				if err != nil {
					t.Fatal(err)
				}
				requireNativeOutputSchemaAccepts(t, descriptor, compact.Structured)
				fullDescriptor := descriptor
				fullDescriptor.OutputSchema = descriptor.ResultViews().Full.Schema
				requireNativeOutputSchemaAccepts(t, fullDescriptor, full.Structured)
				var c, f any
				if err := json.Unmarshal(compact.Structured, &c); err != nil {
					t.Fatal(err)
				}
				if err := json.Unmarshal(full.Structured, &f); err != nil {
					t.Fatal(err)
				}
				requireNativeResultProjection(t, "$", c, f)
				for _, path := range row.MustKeep {
					if _, ok := nativeResultAtPath(c, strings.Split(path, ".")); !ok {
						t.Fatalf("%s %s missing must-keep path %s", row.ToolID, row.Name, path)
					}
				}
				if compact.Preview != full.Preview {
					t.Fatal("preview differs by view")
				}
				t.Logf(
					"%s/%s full=%d compact=%d reduction=%.2f%%",
					row.ToolID,
					row.Name,
					len(full.Structured),
					len(compact.Structured),
					100*(1-float64(len(compact.Structured))/float64(len(full.Structured))),
				)
			}
		})
	}
}

func requireNativeResultProjection(t *testing.T, path string, compact, full any) {
	t.Helper()
	switch value := compact.(type) {
	case map[string]any:
		source, ok := full.(map[string]any)
		if !ok {
			t.Fatalf("%s full is not an object", path)
		}
		for key, item := range value {
			original, exists := source[key]
			if !exists {
				t.Fatalf("%s.%s absent from full", path, key)
			}
			requireNativeResultProjection(t, path+"."+key, item, original)
		}
	case []any:
		source, ok := full.([]any)
		if !ok || len(source) != len(value) {
			t.Fatalf("%s array shape changed", path)
		}
		for i, item := range value {
			requireNativeResultProjection(t, fmt.Sprintf("%s.%d", path, i), item, source[i])
		}
	default:
		if !reflect.DeepEqual(compact, full) {
			t.Fatalf("%s compact=%v full=%v", path, compact, full)
		}
	}
}

func nativeResultAtPath(value any, path []string) (any, bool) {
	if len(path) == 0 {
		return value, true
	}
	switch node := value.(type) {
	case map[string]any:
		child, ok := node[path[0]]
		if !ok {
			return nil, false
		}
		return nativeResultAtPath(child, path[1:])
	case []any:
		index, err := strconv.Atoi(path[0])
		if err != nil || index < 0 || index >= len(node) {
			return nil, false
		}
		return nativeResultAtPath(node[index], path[1:])
	default:
		return nil, false
	}
}

func nativeResultSchemaPaths(schema map[string]any, prefix []string) [][]string {
	var paths [][]string
	properties, _ := schema["properties"].(map[string]any)
	for key, value := range properties {
		path := append(slices.Clone(prefix), key)
		paths = append(paths, path)
		child, _ := value.(map[string]any)
		paths = append(paths, nativeResultSchemaPaths(child, path)...)
	}
	if items, ok := schema["items"].(map[string]any); ok {
		paths = append(paths, nativeResultSchemaPaths(items, append(slices.Clone(prefix), "[]"))...)
	}
	for _, key := range []string{"oneOf", "anyOf", "allOf"} {
		if branches, ok := schema[key].([]any); ok {
			for _, branch := range branches {
				node, _ := branch.(map[string]any)
				paths = append(paths, nativeResultSchemaPaths(node, prefix)...)
			}
		}
	}
	return paths
}

func nativeResultSchemaAcceptsPath(schema map[string]any, path []string) bool {
	if len(path) == 0 {
		return true
	}
	for _, key := range []string{"oneOf", "anyOf", "allOf"} {
		if branches, ok := schema[key].([]any); ok {
			for _, branch := range branches {
				node, _ := branch.(map[string]any)
				if nativeResultSchemaAcceptsPath(node, path) {
					return true
				}
			}
		}
	}
	if path[0] == "[]" {
		items, ok := schema["items"].(map[string]any)
		return !ok || nativeResultSchemaAcceptsPath(items, path[1:])
	}
	properties, _ := schema["properties"].(map[string]any)
	if child, ok := properties[path[0]].(map[string]any); ok {
		return nativeResultSchemaAcceptsPath(child, path[1:])
	}
	object := schema["type"] == nil || schema["type"] == "object"
	if types, ok := schema["type"].([]any); ok {
		object = slices.Contains(types, any("object"))
	}
	return object && schema["additionalProperties"] != false
}

var nativeResultViewFixtureFamilies = []func(*testing.T) []nativeResultViewFixture{
	nativeCaseViewFixtures,
	nativeTerminalListViewFixtures,
	nativeResultViewFixturesSession,
	nativeResultViewFixturesSubagent,
	nativeResultViewFixturesAgent,
	nativeResultViewFixturesAutomation,
	nativeResultViewFixturesLoop,
	nativeResultViewFixturesGoal,
	nativeResultViewFixturesWorkspace,
	nativeResultViewFixturesWorktree,
	nativeResultViewFixturesExtensions,
	nativeResultViewFixturesMarketplace,
	nativeResultViewFixturesProvider,
	nativeResultViewFixturesResources,
	nativeResultViewFixturesObserve,
	nativeResultViewFixturesDesktop,
	nativeResultViewFixturesLayout,
	nativeResultViewFixturesTool,
	nativeResultViewFixturesSkill,
	nativeResultViewFixturesCmd,
	nativeResultViewFixturesCommand,
}

func TestNativeSessionResultViews(t *testing.T) {
	t.Parallel()
	for _, bound := range []bool{false, true} {
		t.Run(
			fmt.Sprintf("Should preserve session facts and measure both views when bound is %t", bound),
			func(t *testing.T) {
				t.Parallel()
				now := time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)
				policy := nativeResultViewPermissions()
				info := &session.Info{
					ID:            "sess-view",
					ProfileID:     store.DefaultProfileID,
					AgentName:     "general",
					WorkspaceID:   "ws-view",
					RuntimeStatus: session.RuntimeStatusFailed,
					State:         session.StateStopped,
					CreatedAt:     now,
					UpdatedAt:     now,
					Lineage: &store.SessionLineage{
						ParentSessionID: "sess-parent",
						RootSessionID:   "sess-parent",
						TTLExpiresAt:    &now,
						PermissionPolicy: store.FreezePermissionPolicy(store.SessionPermissionPolicy{
							Tools:          policy.Tools,
							Skills:         policy.Skills,
							MCPServers:     policy.MCPServers,
							WorkspacePaths: policy.WorkspacePaths,
						}),
					},
					StopReason: "failed",
					StopDetail: "provider failed",
					Failure:    &store.SessionFailure{Kind: "runtime", Summary: "provider failed"},
					PendingInteractions: []store.PendingInteraction{
						{
							SessionID:         "sess-view",
							InteractionID:     "int-view",
							Kind:              "permission",
							ProviderRequestID: "req-view",
							Status:            "pending",
							CreatedAt:         now,
						},
					},
				}
				if bound {
					info.RuntimeGeneration = 2
					info.TranscriptEpoch = 1
				}
				created := &session.Info{
					ID:            "sess-created",
					ProfileID:     store.DefaultProfileID,
					AgentName:     "general",
					WorkspaceID:   "ws-view",
					RuntimeStatus: session.RuntimeStatusUnbound,
					State:         session.StateActive,
					CreatedAt:     now,
					UpdatedAt:     now,
				}
				manager := &nativeOrchestrationSessionManager{
					StatusFn: func(_ context.Context, id string) (*session.Info, error) {
						if id == "sess-parent" {
							return &session.Info{
								ID:          id,
								ProfileID:   store.DefaultProfileID,
								AgentName:   "general",
								WorkspaceID: "ws-view",
								State:       session.StateActive,
							}, nil
						}
						if id == "sess-created" {
							return created, nil
						}
						return info, nil
					},
					CreateAcceptedFn: func(context.Context, *session.CreateAcceptedOpts) (*session.Info, error) { return created, nil },
					ArchiveFn: func(context.Context, string, string) (*session.Info, error) {
						archived := *info
						archived.ArchivedAt = &now
						return &archived, nil
					},
					spawnFn: func(context.Context, *session.SpawnOpts) (*session.Session, error) {
						return &session.Session{
							ID:            "sess-child",
							AgentName:     "general",
							WorkspaceID:   "ws-view",
							RuntimeStatus: session.RuntimeStatusUnbound,
							State:         session.StateActive,
							Lineage: &store.SessionLineage{
								SpawnDepth:       1,
								SpawnRole:        "worker",
								TTLExpiresAt:     &now,
								PermissionPolicy: info.Lineage.PermissionPolicy,
							},
						}, nil
					},
				}
				registry := newDaemonNativeRegistry(
					t,
					&daemonNativeToolsDeps{
						Sessions:   manager,
						Workspaces: nativeTestWorkspaceServiceWithRootAndIdentity(t, t.TempDir(), "ws-view"),
					},
					nativeApproveAllPolicyInputs(),
				)
				scope := toolspkg.Scope{
					ProfileID:   store.DefaultProfileID,
					SessionID:   "sess-parent",
					WorkspaceID: "ws-view",
					AgentName:   "general",
				}
				for _, tc := range []struct {
					id    toolspkg.ToolID
					input string
				}{
					{toolspkg.ToolIDSessionStatus, `{"session_id":"sess-view"}`},
					{toolspkg.ToolIDSessionArchive, `{"session_id":"sess-view"}`},
					{toolspkg.ToolIDSessionSpawn, `{"agent_name":"general","ttl_seconds":600}`},
					{toolspkg.ToolIDSessionCreate, `{"agent":"general"}`},
				} {
					compact, err := registry.Call(
						t.Context(),
						scope,
						toolspkg.CallRequest{ToolID: tc.id, Input: json.RawMessage(tc.input)},
					)
					if err != nil {
						t.Fatalf("%s compact: %v", tc.id, err)
					}
					fullInput := strings.TrimSuffix(tc.input, "}") + `,"result_view":"full"}`
					full, err := registry.Call(
						t.Context(),
						scope,
						toolspkg.CallRequest{ToolID: tc.id, Input: json.RawMessage(fullInput)},
					)
					if err != nil {
						t.Fatalf("%s full: %v", tc.id, err)
					}
					descriptor, err := registry.Get(t.Context(), scope, tc.id)
					if err != nil {
						t.Fatal(err)
					}
					requireNativeOutputSchemaAccepts(t, descriptor.Descriptor, compact.Structured)
					var c, f any
					if err := json.Unmarshal(compact.Structured, &c); err != nil {
						t.Fatal(err)
					}
					if err := json.Unmarshal(full.Structured, &f); err != nil {
						t.Fatal(err)
					}
					requireNativeResultProjection(t, "$", c, f)
					reduction := 100 * (1 - float64(len(compact.Structured))/float64(len(full.Structured)))
					t.Logf(
						"IT-003 %s full=%d compact=%d reduction=%.2f%%",
						tc.id,
						len(full.Structured),
						len(compact.Structured),
						reduction,
					)
					if tc.id != toolspkg.ToolIDSessionCreate && reduction < 80 {
						t.Fatalf("%s reduction %.2f%% < 80%%", tc.id, reduction)
					}
					if tc.id == toolspkg.ToolIDSessionStatus {
						previous, err := core.SessionPayloadWithQueue(t.Context(), manager, info, 0)
						if err != nil {
							t.Fatal(err)
						}
						owned, err := core.SessionPayloadsWithProfileOwners(
							t.Context(),
							[]contract.SessionPayload{previous},
							nil,
						)
						if err != nil {
							t.Fatal(err)
						}
						expected, err := structuredResult(map[string]any{"session": owned[0]}, previous.ID)
						if err != nil {
							t.Fatal(err)
						}
						if !bytes.Equal(full.Structured, expected.Structured) {
							t.Fatalf(
								"full view changed previous payload: got %s want %s",
								full.Structured,
								expected.Structured,
							)
						}
						for _, path := range []string{"session.lineage.permission_policy", "session.stop_reason", "session.stop_detail", "session.failure", "session.pending_interactions.0.interaction_id", "session.pending_interactions.0.kind"} {
							value := c
							if strings.Contains(path, "permission_policy") {
								value = f
							}
							if _, ok := nativeResultAtPath(value, strings.Split(path, ".")); !ok {
								t.Fatalf("missing %s", path)
							}
						}
						for _, path := range []string{"session.runtime.generation", "session.transcript_epoch"} {
							for _, value := range []any{c, f} {
								if _, ok := nativeResultAtPath(value, strings.Split(path, ".")); ok != bound {
									t.Fatalf("%s presence=%v bound=%v", path, ok, bound)
								}
							}
						}
					}
					if tc.id == toolspkg.ToolIDSessionCreate {
						for _, path := range []string{"session.runtime.generation", "session.transcript_epoch"} {
							for _, value := range []any{c, f} {
								if _, ok := nativeResultAtPath(value, strings.Split(path, ".")); ok {
									t.Fatalf("new session contains %s", path)
								}
							}
						}
					}
				}
			},
		)
	}
}

func TestToolHookDeniesExternalBackends(t *testing.T) {
	t.Parallel()

	t.Run("Should enforce palette hooks without treating an approval ID as an agent session", func(t *testing.T) {
		t.Parallel()
		scope := cmdPaletteToolScope(cmdPaletteToolExecutionRequest())
		call := toolspkg.CallRequest{
			ToolID: "ext__notes__capture", ToolCallID: "invocation-a", SessionID: scope.SessionID,
			ProfileID: scope.ProfileID, WorkspaceID: scope.WorkspaceID, ActorKind: scope.ActorKind,
			Input: json.RawMessage(`{}`),
		}
		denied := errors.New("palette hook denied the call")
		runner := &nativeToolHookRunner{
			binder: &nativeWorkspaceInputBinder{},
			hooks: &fakeHookRuntime{
				onToolPreCall: func(_ context.Context, payload hookspkg.ToolPreCallPayload) error {
					if payload.SessionID != "" || payload.ProfileID != scope.ProfileID ||
						payload.WorkspaceID != scope.WorkspaceID || payload.ToolCallID != call.ToolCallID {
						t.Errorf("palette hook context = %#v", payload)
					}
					return denied
				},
			},
		}
		descriptor := toolspkg.Descriptor{
			ID: call.ToolID, Backend: toolspkg.BackendRef{Kind: toolspkg.BackendExtensionHost},
		}
		patched, _, err := runner.PreCall(t.Context(), scope, descriptor, call)
		if !errors.Is(err, denied) || patched.SessionID != scope.SessionID {
			t.Fatalf("palette PreCall() session = %q, error = %v", patched.SessionID, err)
		}
		scope.ActorKind = ""
		if _, _, err := runner.PreCall(t.Context(), scope, descriptor, call); err == nil || errors.Is(err, denied) {
			t.Fatalf("PreCall() accepted a palette ID without palette scope, error = %v", err)
		}
	})

	for _, backend := range []toolspkg.BackendKind{toolspkg.BackendMCP, toolspkg.BackendExtensionHost} {
		t.Run(string(backend), func(t *testing.T) {
			t.Parallel()
			denied := errors.New("policy rejected the call")
			call := toolspkg.CallRequest{ToolID: "sample__write", ProfileID: "profile-a", WorkspaceID: "project-a",
				Input: json.RawMessage(`{"key":"value"}`)}
			runner := &nativeToolHookRunner{
				binder: &nativeWorkspaceInputBinder{},
				hooks: &fakeHookRuntime{
					onToolPreCall: func(_ context.Context, payload hookspkg.ToolPreCallPayload) error {
						if payload.ToolID != call.ToolID.String() || payload.ProfileID != call.ProfileID ||
							payload.WorkspaceID != call.WorkspaceID || !bytes.Equal(payload.ToolInput, call.Input) {
							t.Errorf("unexpected hook input: %#v", payload)
						}
						return denied
					},
				},
			}
			descriptor := toolspkg.Descriptor{ID: call.ToolID, Backend: toolspkg.BackendRef{Kind: backend}}
			if _, _, err := runner.PreCall(t.Context(), toolspkg.Scope{}, descriptor, call); !errors.Is(err, denied) {
				t.Fatalf("PreCall() error = %v, want hook denial", err)
			}
		})
	}
}

func TestNativeToolHookRemoteCaller(t *testing.T) {
	t.Parallel()
	t.Run("Should report only the display name and kind for a device", func(t *testing.T) {
		t.Parallel()
		ref := nativeHookToolRef(&toolspkg.Descriptor{}, &toolspkg.CallRequest{}, &toolspkg.RemoteCaller{
			Kind:        "device",
			DisplayName: "Phone",
			SessionID:   "private-session",
			DeviceID:    "private-device",
			AgentName:   "coder",
		})
		if ref.RemoteCaller == nil ||
			*ref.RemoteCaller != (hookspkg.ToolRemoteCaller{Kind: "device", ComputerName: "Phone"}) {
			t.Fatalf("device caller = %+v", ref.RemoteCaller)
		}
	})
	t.Run("Should expose only the verified public origin to target hooks", func(t *testing.T) {
		t.Parallel()
		scope := toolspkg.Scope{Operator: true, RemoteCaller: &toolspkg.RemoteCaller{
			Kind: "computer", ComputerID: "cmp_source", DeviceID: "private-device", DisplayName: "Laptop",
			SessionID: "source", WorkspaceID: "ws", ProfileID: "profile", AgentName: "coder", Title: "Review",
			ReplyRequestID: "private-request", Ceiling: toolspkg.CallerCeiling{Level: "approve-all"},
		}}
		want := map[string]string{
			"kind": "computer", "computer_id": "cmp_source", "computer_name": "Laptop", "session_id": "source",
			"workspace_id": "ws", "profile_id": "profile", "agent_name": "coder", "title": "Review",
		}
		var events []string
		observe := func(event string, payload any) error {
			events = append(events, event)
			data, err := json.Marshal(payload)
			if err != nil {
				return err
			}
			var got struct {
				Caller map[string]string `json:"remote_caller"`
			}
			if err := json.Unmarshal(data, &got); err != nil {
				return err
			}
			if !reflect.DeepEqual(got.Caller, want) {
				t.Errorf("%s origin = %s", event, data)
			}
			return nil
		}
		hooks := &fakeHookRuntime{
			onToolPreCall:   func(_ context.Context, p hookspkg.ToolPreCallPayload) error { return observe("pre", p) },
			onToolPostCall:  func(_ context.Context, p hookspkg.ToolPostCallPayload) error { return observe("post", p) },
			onToolPostError: func(_ context.Context, p hookspkg.ToolPostErrorPayload) error { return observe("error", p) },
		}
		runner := nativeToolHookRunner{hooks: hooks, binder: &nativeWorkspaceInputBinder{}}
		d := toolspkg.Descriptor{
			ID:       toolspkg.ToolIDSessionMessages,
			Backend:  toolspkg.BackendRef{Kind: toolspkg.BackendNativeGo},
			ReadOnly: true,
		}
		req := toolspkg.CallRequest{ToolID: d.ID, Input: json.RawMessage(`{}`)}
		if _, _, err := runner.PreCall(t.Context(), scope, d, req); err != nil {
			t.Fatal(err)
		}
		if _, err := runner.PostCall(t.Context(), scope, d, req, toolspkg.ToolResult{}); err != nil {
			t.Fatal(err)
		}
		if _, err := runner.PostError(t.Context(), scope, d, req, errors.New("failed")); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(events, []string{"pre", "post", "error"}) {
			t.Fatalf("events = %v", events)
		}
	})
}

func TestNativeToolHookResultViews(t *testing.T) {
	t.Parallel()
	for _, view := range []toolspkg.ResultView{"", toolspkg.ResultViewCompact, toolspkg.ResultViewFull} {
		t.Run("Should report the resolved request view "+string(view), func(t *testing.T) {
			t.Parallel()
			descriptor := toolspkg.Descriptor{
				ID: "compozy__hook_views", Backend: toolspkg.BackendRef{Kind: toolspkg.BackendNativeGo}, ReadOnly: true,
			}
			if view != "" {
				descriptor.SetResultViews(&toolspkg.ResultViews{})
			}
			call := toolspkg.CallRequest{
				ToolID:     descriptor.ID,
				ToolCallID: "call-views",
				Input:      json.RawMessage(`{}`),
				View:       view,
				PinnedView: view,
			}
			wantRef := hookspkg.ToolCallRef{
				ToolID: descriptor.ID.String(), ToolCallID: call.ToolCallID, ReadOnly: true,
				HasResultViews: view != "", PinnedResultView: string(view),
			}
			var events []string
			hooks := &fakeHookRuntime{
				onToolPreCall: func(_ context.Context, payload hookspkg.ToolPreCallPayload) error {
					events = append(events, "pre")
					if payload.ToolCallRef != wantRef {
						t.Errorf("pre-call ref=%#v, want %#v", payload.ToolCallRef, wantRef)
					}
					return nil
				},
				onToolPostCall: func(_ context.Context, payload hookspkg.ToolPostCallPayload) error {
					events = append(events, "post")
					if payload.ToolCallRef != wantRef || payload.ResultView != string(view) {
						t.Errorf(
							"post-call ref/view=%#v/%s, want %#v/%s",
							payload.ToolCallRef,
							payload.ResultView,
							wantRef,
							view,
						)
					}
					return nil
				},
				onToolPostError: func(_ context.Context, payload hookspkg.ToolPostErrorPayload) error {
					events = append(events, "error")
					if payload.ToolCallRef != wantRef {
						t.Errorf("post-error ref=%#v, want %#v", payload.ToolCallRef, wantRef)
					}
					return nil
				},
			}
			runner := &nativeToolHookRunner{hooks: hooks, binder: &nativeWorkspaceInputBinder{}}
			if _, _, err := runner.PreCall(t.Context(), toolspkg.Scope{}, descriptor, call); err != nil {
				t.Fatal(err)
			}
			if _, err := runner.PostCall(
				t.Context(),
				toolspkg.Scope{},
				descriptor,
				call,
				toolspkg.ToolResult{},
			); err != nil {
				t.Fatal(err)
			}
			failure := errors.New("handler failed")
			if got, err := runner.PostError(
				t.Context(),
				toolspkg.Scope{},
				descriptor,
				call,
				failure,
			); err != nil ||
				!errors.Is(got, failure) {
				t.Fatalf("PostError=%v, %v", got, err)
			}
			if !slices.Equal(events, []string{"pre", "post", "error"}) {
				t.Fatalf("hook events=%v", events)
			}
		})
	}
}

// UT-032: handler payloads carrying corrected fields satisfy the declared output contract.
func TestNativeCorrectedOutputSchemas(t *testing.T) {
	t.Parallel()
	opened := time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)
	request := contract.LoopRequestPayload{
		WorkspaceID: "ws-a",
		ProfileID:   "profile-a",
		LoopRunID:   "run-a",
		Generation:  1,
		NodeID:      "ask",
		Kind:        "ask",
		State:       "pending",
		Context:     json.RawMessage(`{}`),
		Decisions:   []string{"respond"},
		Agents:      "allow",
		OpenedAt:    opened,
	}
	grant := materializedApprovalGrant(
		"grant-a",
		toolspkg.ApprovalGrantKey{
			ProfileID:   "profile-a",
			WorkspaceID: "ws-a",
			ToolID:      toolspkg.ToolIDLoopRuns,
			AccessScope: "workspace:ws-b",
		},
		toolspkg.ApprovalGrantAllow,
	)
	loopRuns := contract.LoopRunsResponse{
		Runs:       []contract.LoopRunPayload{},
		Aggregates: contract.LoopRunsAggregatePayload{Historical: 1},
	}
	loopStatus := contract.LoopRunResponse{
		Run: contract.LoopRunPayload{ID: "run-a", CompletionState: "complete"},
		Generations: []contract.LoopGenerationPayload{
			{
				Generation:  1,
				Origin:      "initial",
				RouteCauses: []contract.LoopRouteCausePayload{},
				Verdicts: []contract.LoopGateVerdictPayload{
					{
						GateID:         "gate",
						ItemIndex:      2,
						Outcome:        "approved",
						BlockingIssues: []contract.LoopGateBlockingIssuePayload{},
						Criteria:       []contract.LoopGateCriterionDetailPayload{},
					},
				},
				Outputs: []contract.LoopGenerationOutput{
					{NodeID: "agent", Status: "succeeded", SessionID: "sess-a"},
				},
			},
		},
		NodeControls: []contract.LoopNodeControlPayload{},
		Waits:        []contract.LoopNodeWaitPayload{},
		Requests:     []contract.LoopRequestPayload{request},
		Amendments:   []contract.LoopNodeAmendmentPayload{},
	}
	loopNodes := contract.LoopNodeInventoryResponse{Items: []contract.LoopNodeInventoryItem{{
		WorkspaceID: "ws-a", State: contract.LoopNodeInventoryRetrying,
		LoopRunID: "run-a", LoopName: "repair", Generation: 1, NodeID: "agent", StateAt: opened,
		Output: &contract.LoopGenerationOutput{NodeID: "agent", Status: "failed", SessionID: "sess-a"},
	}}}
	loopRequests := contract.LoopRequestsResponse{Items: []contract.LoopRequestPayload{request}}
	inputs := map[toolspkg.ToolID]string{
		toolspkg.ToolIDLoopNodes:         `{"state":"retrying"}`,
		toolspkg.ToolIDLoopRuns:          `{}`,
		toolspkg.ToolIDLoopStatus:        `{"run_id":"run-a"}`,
		toolspkg.ToolIDLoopRequests:      `{}`,
		toolspkg.ToolIDLoopRequest:       `{"run_id":"run-a","generation":1,"node_id":"ask"}`,
		toolspkg.ToolIDCmdPaletteInvoke:  `{"id":"core.test"}`,
		toolspkg.ToolIDToolApprovalsSet:  `{"tool_id":"compozy__loop_runs","decision":"allow","scope":"tool"}`,
		toolspkg.ToolIDToolApprovalsList: `{}`,
	}
	for _, descriptor := range builtintools.NativeDescriptors() {
		rawInput, ok := inputs[descriptor.ID]
		if !ok {
			continue
		}
		t.Run("Should accept returned fields for "+descriptor.ID.String(), func(t *testing.T) {
			t.Parallel()
			service := &nativeLoopServiceStub{
				listLoopNodesFn: func(context.Context, string, core.LoopNodeListQuery) (contract.LoopNodeInventoryResponse, error) {
					return loopNodes, nil
				},
				listLoopRunsFn: func(context.Context, string, core.LoopRunListQuery) (contract.LoopRunsResponse, error) {
					return loopRuns, nil
				},
				getLoopRunFn: func(
					context.Context,
					string,
					string,
					actorpkg.ReadScope,
				) (contract.LoopRunResponse, error) {
					return loopStatus, nil
				},
				listLoopRequestsFn: func(context.Context, string, core.LoopRequestListQuery) (contract.LoopRequestsResponse, error) {
					return loopRequests, nil
				},
				getLoopRequestFn: func(
					context.Context,
					string,
					string,
					int,
					string,
					int,
					actorpkg.ReadScope,
				) (contract.LoopRequestPayload, error) {
					return request, nil
				},
			}
			palette := &nativeCmdPaletteRegistryStub{invokeResult: cmdpalette.InvokeResult{Status: "completed"}}
			registry := newDaemonNativeRegistry(
				t,
				&daemonNativeToolsDeps{
					Sessions:   nativeTestSessionManager("ws-a"),
					Workspaces: &nativeCmdPaletteWorkspaceStub{resolved: map[string]string{"ws-a": "ws-a"}},
					Loops:      func() core.LoopService { return service },
					CmdPalette: func() cmdpalette.Registry { return palette },
					ApprovalGrants: &correctedOutputGrantStore{
						recordingApprovalGrantStore: &recordingApprovalGrantStore{
							grants: []toolspkg.ApprovalGrant{grant},
						},
					},
				},
				nativeApproveAllPolicyInputs(),
			)
			input := json.RawMessage(rawInput)
			if descriptor.ResultViews() != nil {
				var fields map[string]any
				if err := json.Unmarshal(input, &fields); err != nil {
					t.Fatal(err)
				}
				fields[toolspkg.ResultViewInputKey] = "full"
				var err error
				input, err = json.Marshal(fields)
				if err != nil {
					t.Fatal(err)
				}
			}
			result, err := registry.Call(
				t.Context(),
				toolspkg.Scope{
					ProfileID:   store.DefaultProfileID,
					WorkspaceID: "ws-a",
					SessionID:   "sess-a",
					AgentName:   "codex",
				},
				toolspkg.CallRequest{ToolID: descriptor.ID, Input: input},
			)

			if err != nil {
				t.Fatal(err)
			}
			if views := descriptor.ResultViews(); views != nil {
				descriptor.OutputSchema = views.Full.Schema
			}
			requireNativeOutputSchemaAccepts(t, descriptor, result.Structured)
		})
	}
	mutation := contract.LoopMutationResponse{
		OK: true, RunID: "run-a", NodeID: "agent", ItemIndex: new(1), Status: "paused",
		Provenance: &contract.LoopControlProvenancePayload{
			ActorKind: "human", ActorID: "user-a", Reason: "repair", RuleID: "rule-a", RequestedAt: opened,
		},
		Control: &contract.LoopNodeControlPayload{
			LoopRunID: "run-a", NodeID: "agent", Paused: true, Quarantined: true,
			QuarantineEntry: json.RawMessage(`{"failure":"provider unavailable"}`),
			AttentionFlag:   "blocked", AttentionReason: "repair", AttentionProducerNodeID: "producer",
			CancelState: "requested", DeathResumeStreak: 2, Revision: 3, UpdatedAt: opened,
		},
	}
	singleResults := map[toolspkg.ToolID]any{
		toolspkg.ToolIDLoopCancel:      mutation,
		toolspkg.ToolIDLoopNodeCancel:  mutation,
		toolspkg.ToolIDLoopNodePause:   mutation,
		toolspkg.ToolIDLoopNodeRequeue: mutation,
		toolspkg.ToolIDLoopNodeResume:  mutation,
		toolspkg.ToolIDLoopRequest:     request,
		toolspkg.ToolIDLoopRespond: contract.RespondLoopRequestResponse{
			OK: true, RunID: "run-a", NodeID: "ask", Decision: "respond", State: "answered",
			Provenance: contract.LoopRequestProvenance{ActorKind: "human", ActorID: "user-a", AnsweredAt: opened},
		},
		toolspkg.ToolIDLoopRerun: contract.RerunLoopResponse{
			RunID:            "run-a",
			Generation:       2,
			ParentGeneration: 1,
			RerunNodes:       []string{"agent"},
			Carried:          1,
			Replayed:         true,
		},
		toolspkg.ToolIDLoopDiff: contract.LoopDiffResponse{
			Kind: "generation", DefinitionDivergence: true,
			Base:    contract.LoopDiffEndpoint{RunID: "run-a", Generation: 1, Status: "failed", AsOf: true},
			Against: contract.LoopDiffEndpoint{RunID: "run-a", Generation: 2, Status: "done", AsOf: true},
			Inputs: []contract.LoopDiffInputRow{{
				Key: "brief", Base: contract.LoopDiffValue{Inline: json.RawMessage(`"original"`)},
				Against: contract.LoopDiffValue{Size: 20000, Hash: "sha256:changed"},
			}},
			Nodes: []contract.LoopDiffNodeRow{{
				NodeID: "agent", ItemIndex: 1, Change: "changed", Cause: "repair",
				Base:    contract.LoopDiffValue{Inline: json.RawMessage(`{"error":"provider unavailable"}`)},
				Against: contract.LoopDiffValue{Size: 20000, Hash: "sha256:changed"},
			}},
			Terminal: &contract.LoopDiffTerminalRow{Base: "failed", Against: "done"},
		},
	}
	for _, descriptor := range builtintools.NativeDescriptors() {
		payload, ok := singleResults[descriptor.ID]
		if !ok {
			continue
		}
		t.Run("Should retain populated single-result fields for "+descriptor.ID.String(), func(t *testing.T) {
			t.Parallel()
			data, err := json.Marshal(payload)
			if err != nil {
				t.Fatal(err)
			}
			requireNativeOutputSchemaAccepts(t, descriptor, data)
		})
	}
}

type correctedOutputGrantStore struct{ *recordingApprovalGrantStore }

func (s *correctedOutputGrantStore) PutApprovalGrant(
	context.Context,
	toolspkg.ApprovalGrant,
) (toolspkg.ApprovalGrant, error) {
	return s.grants[0], nil
}

type mcpAuthoritySessionReaderFunc func(context.Context, string) (*session.Info, error)

func (f mcpAuthoritySessionReaderFunc) Status(ctx context.Context, id string) (*session.Info, error) {
	return f(ctx, id)
}

func nativeRootToolLineage() *store.SessionLineage {
	var ids []string
	for _, descriptor := range builtintools.NativeDescriptors() {
		ids = append(ids, descriptor.ID.String())
	}
	return &store.SessionLineage{PermissionPolicy: store.FreezePermissionPolicy(store.SessionPermissionPolicy{
		MCPServersMode: store.PermissionInherit, ToolsMode: store.PermissionInherit,
		Tools: ids, MaterializedTools: true,
	})}
}

// nativePolicyCountingProvider models a dynamic listing behind the real authority resolver.
type nativePolicyCountingProvider struct {
	toolspkg.Provider
	calls atomic.Int64
}

func (p *nativePolicyCountingProvider) List(ctx context.Context, scope toolspkg.Scope) ([]toolspkg.Descriptor, error) {
	p.calls.Add(1)
	return p.Provider.List(ctx, scope)
}
func (p *nativePolicyCountingProvider) ProjectionScope(toolspkg.Scope) toolspkg.Scope {
	return toolspkg.Scope{}
}

// UT-016: restore and removed-list are registered under their plural IDs with argument schemas and with
// operator and agent policy assignments, and no tool ID for permanent removal exists.
// Owner: native tool catalog. Canonical suite: TestDaemonNativeExtensionBuiltinTools.
func TestDaemonNativeExtensionBuiltinTools(t *testing.T) {
	t.Parallel()

	descriptorsByID := make(map[toolspkg.ToolID]toolspkg.Descriptor)
	for _, descriptor := range builtintools.NativeDescriptors() {
		descriptorsByID[descriptor.ID] = descriptor
	}
	restoreID := toolspkg.ToolID("compozy__extensions_restore")
	removedListID := toolspkg.ToolID("compozy__extensions_removed_list")

	t.Run("Should register restore and removed-list with their argument schemas", func(t *testing.T) {
		t.Parallel()

		restore, ok := descriptorsByID[restoreID]
		if !ok {
			t.Fatalf("%s is not registered", restoreID)
		}
		var restoreSchema struct {
			Required             []string                   `json:"required"`
			Properties           map[string]json.RawMessage `json:"properties"`
			AdditionalProperties *bool                      `json:"additionalProperties"`
		}
		if err := json.Unmarshal(restore.InputSchema, &restoreSchema); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(restoreSchema.Required, []string{"name"}) || len(restoreSchema.Properties) != 1 ||
			restoreSchema.Properties["name"] == nil ||
			restoreSchema.AdditionalProperties == nil || *restoreSchema.AdditionalProperties {
			t.Fatalf("restore input schema = %s, want exactly {name} required", restore.InputSchema)
		}
		if restore.Risk != toolspkg.RiskMutating || restore.ReadOnly {
			t.Fatalf("restore risk = %q read_only=%v, want mutating write", restore.Risk, restore.ReadOnly)
		}

		removedList, ok := descriptorsByID[removedListID]
		if !ok {
			t.Fatalf("%s is not registered", removedListID)
		}
		var listSchema struct {
			Properties           map[string]json.RawMessage `json:"properties"`
			AdditionalProperties *bool                      `json:"additionalProperties"`
		}
		if err := json.Unmarshal(removedList.InputSchema, &listSchema); err != nil {
			t.Fatal(err)
		}
		if len(listSchema.Properties) != 0 || listSchema.AdditionalProperties == nil ||
			*listSchema.AdditionalProperties {
			t.Fatalf("removed-list input schema = %s, want no arguments", removedList.InputSchema)
		}
		if removedList.Risk != toolspkg.RiskRead || !removedList.ReadOnly {
			t.Fatalf("removed-list risk = %q read_only=%v, want read-only", removedList.Risk, removedList.ReadOnly)
		}
		for _, retired := range []toolspkg.ToolID{
			"compozy__extension_restore", "compozy__extension_removed_list", "compozy__extensions_removed",
		} {
			if _, ok := descriptorsByID[retired]; ok {
				t.Fatalf("retired spelling %s is registered; Q6 a registers no alias", retired)
			}
		}
	})

	t.Run("Should assign the same callable decision to the operator and agent scopes", func(t *testing.T) {
		t.Parallel()

		for _, id := range []toolspkg.ToolID{restoreID, removedListID} {
			descriptor := descriptorsByID[id]
			evaluator, err := toolspkg.NewEffectivePolicyEvaluator(
				nativeApproveAllPolicyInputs(),
				toolspkg.ToolsetCatalog{},
				[]toolspkg.ToolID{id},
			)
			if err != nil {
				t.Fatal(err)
			}
			operator, err := evaluator.Evaluate(t.Context(), toolspkg.Scope{Operator: true}, descriptor)
			if err != nil || !operator.Callable || !operator.VisibleToOperator {
				t.Fatalf("%s operator decision = %+v, %v; want callable", id, operator, err)
			}
			agent, err := evaluator.Evaluate(t.Context(), toolspkg.Scope{
				SessionID: "session-agent", WorkspaceID: "ws-builtin", ProfileID: "profile-builtin",
			}, descriptor)
			if err != nil || !agent.Callable || !agent.VisibleToSession {
				t.Fatalf("%s agent decision = %+v, %v; want callable", id, agent, err)
			}
		}
	})

	t.Run("Should return the removed listing as the CLI payload and list tombstones after removal", func(t *testing.T) {
		t.Parallel()

		deps, extRegistry, _, _ := newNativeExtensionToolDeps(t)
		registry := newDaemonNativeRegistry(t, deps, nativeApproveAllPolicyInputs())

		empty, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{ToolID: removedListID, Input: json.RawMessage(`{}`)},
		)
		if err != nil {
			t.Fatalf("Registry.Call(extensions_removed_list) error = %v", err)
		}
		if string(empty.Structured) != `{"removed":[]}` {
			t.Fatalf("empty removed-list structured = %s, want {\"removed\":[]}", empty.Structured)
		}

		if _, err := extRegistry.Tombstone(t.Context(), "spec-cycle", "operator"); err != nil {
			t.Fatalf("Tombstone() error = %v", err)
		}
		listed, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{ToolID: removedListID, Input: json.RawMessage(`{}`)},
		)
		if err != nil {
			t.Fatalf("Registry.Call(extensions_removed_list) after removal error = %v", err)
		}
		var payload contract.ExtensionRemovedBuiltinsResponse
		if err := json.Unmarshal(listed.Structured, &payload); err != nil {
			t.Fatalf("removed-list structured = %s: %v", listed.Structured, err)
		}
		if len(payload.Removed) != 1 || payload.Removed[0].Name != "spec-cycle" ||
			payload.Removed[0].RemovedBy != "operator" || payload.Removed[0].RemovedAt == "" {
			t.Fatalf("removed-list payload = %#v, want the spec-cycle tombstone", payload)
		}
	})

	t.Run("Should map restore refusals to their domain errors and reject a missing name", func(t *testing.T) {
		t.Parallel()

		deps, _, _, _ := newNativeExtensionToolDeps(t)
		registry := newDaemonNativeRegistry(t, deps, nativeApproveAllPolicyInputs())
		call := func(input string) error {
			_, err := registry.Call(
				t.Context(),
				toolspkg.Scope{Operator: true},
				toolspkg.CallRequest{ToolID: restoreID, Input: json.RawMessage(input)},
			)
			return err
		}

		if err := call(`{"name":"spec-cycle"}`); !errors.Is(err, extensionpkg.ErrExtensionBuiltinNotRemoved) {
			t.Fatalf("restore of a live built-in error = %v, want ErrExtensionBuiltinNotRemoved", err)
		}
		if err := call(`{"name":"no-such-builtin"}`); !errors.Is(err, extensionpkg.ErrExtensionNotFound) {
			t.Fatalf("restore of an unknown name error = %v, want ErrExtensionNotFound", err)
		}
		blankErr := call(`{"name":"   "}`)
		if !errors.Is(blankErr, toolspkg.ErrToolInvalidInput) {
			t.Fatalf("restore with a blank name error = %v, want ErrToolInvalidInput", blankErr)
		}
		toolErr, ok := errors.AsType[*toolspkg.ToolError](blankErr)
		if !ok || toolErr.Code != toolspkg.ErrorCodeInvalidInput ||
			toolErr.Err == nil || !strings.Contains(toolErr.Err.Error(), "name is required") {
			t.Fatalf("restore with a blank name tool error = %#v, want invalid input for name is required", toolErr)
		}
	})

	t.Run("Should publish no tool ID or argument for permanent removal", func(t *testing.T) {
		t.Parallel()

		for id, descriptor := range descriptorsByID {
			if strings.Contains(id.String(), "permanent") ||
				strings.Contains(descriptor.Backend.NativeName, "permanent") {
				t.Fatalf("permanent-removal tool %s is registered; Q5 a keeps it off the agent surface", id)
			}
			if slices.Contains(descriptor.Toolsets, toolspkg.ToolsetIDExtensions) &&
				strings.Contains(string(descriptor.InputSchema), `"permanent"`) {
				t.Fatalf("%s input schema exposes a permanent flag: %s", id, descriptor.InputSchema)
			}
		}
		remove := descriptorsByID["compozy__extensions_remove"]
		if strings.Contains(string(remove.InputSchema), `"permanent"`) {
			t.Fatalf("compozy__extensions_remove exposes permanent: %s", remove.InputSchema)
		}
	})
}

// Run serially because the materialization key includes the process-wide redaction revision.
func TestDaemonHostedMCPAuthoritySharing(t *testing.T) {
	// Invariant: sessions with equal authority enumerate one catalog; a narrower lineage keeps its ceiling.
	// Owner: daemon policy resolver; canonical suite: hosted MCP authority.
	t.Run("Should materialize hosted authority once for equivalent root sessions", func(t *testing.T) {
		cfg := testConfig(t, testHomePaths(t))
		resolver, err := newNativeToolPolicyResolver(nativeToolPolicyResolverDeps{Config: &cfg})
		if err != nil {
			t.Fatal(err)
		}
		provider, err := toolspkg.NewMCPProvider(
			toolspkg.MCPSourceListerFunc(func(context.Context) ([]toolspkg.SourceRef, error) { return nil, nil }),
			&sessionMCPExecutorStub{}, nil, toolspkg.WithMCPBackgroundDiscovery(nil, nil),
		)
		if err != nil {
			t.Fatal(err)
		}
		registry, err := toolspkg.NewRegistry(toolspkg.WithProviders(provider))
		if err != nil {
			t.Fatal(err)
		}
		ctx, cached := registry.HostedProjectionContext(t.Context())
		if !cached {
			t.Fatal("expected hosted catalog context")
		}
		ctx = toolspkg.WithProjectionListings(ctx, toolspkg.NewProjectionListings())
		const toolID toolspkg.ToolID = "compozy__mcp_list"
		var enumerations int
		resolver.scopeTools = func(context.Context, toolspkg.Scope, toolspkg.PolicyInputs) ([]toolspkg.ToolView, error) {
			enumerations++
			return []toolspkg.ToolView{{
				Descriptor: toolspkg.Descriptor{ID: toolID, Source: toolspkg.BuiltinSource()},
			}}, nil
		}
		for i := range 19 {
			mode := store.PermissionInherit
			var want []toolspkg.ToolID
			if i == 18 {
				mode = store.PermissionList
			} else {
				want = []toolspkg.ToolID{toolID}
			}
			info := &session.Info{ID: fmt.Sprintf("hosted-%d", i), Type: session.SessionTypeUser,
				Lineage: &store.SessionLineage{Kind: store.LineageKindRoot,
					PermissionPolicy: store.FreezePermissionPolicy(store.SessionPermissionPolicy{ToolsMode: mode})}}
			var inputs toolspkg.PolicyInputs
			if err := resolver.applyEffectiveSessionToolPolicy(ctx, &inputs, info); err != nil ||
				!slices.Equal(inputs.Session.Tools, want) {
				t.Fatalf("session %d authority = %v, want %v, error %v", i, inputs.Session.Tools, want, err)
			}
		}
		if enumerations != 2 {
			t.Fatalf("authority enumerations = %d, want one per distinct ceiling", enumerations)
		}
	})
}

type sideLifecycleManagerStub struct {
	*apitest.StubSessionManager
}

func (m *sideLifecycleManagerStub) PromoteSide(
	_ context.Context,
	ws, profile, id string,
) (session.PromoteSideResult, error) {
	if id == "restricted" {
		return session.PromoteSideResult{}, &session.ReparentError{
			Reason:    session.ReparentRefusalOperatorRequired,
			SessionID: id,
		}
	}
	return session.PromoteSideResult{
		Session: &session.Info{
			ID:          id,
			WorkspaceID: ws,
			ProfileID:   profile,
			Type:        session.SessionTypeUser,
		},
		FormerParentSessionID: "source",
	}, nil
}

func (m *sideLifecycleManagerStub) DeleteSideFamily(
	_ context.Context,
	ws, profile, parent, id, revision string,
) (session.DeleteSideFamilyResult, error) {
	if ws != "ws-side" || profile != store.DefaultProfileID || parent != "source" {
		return session.DeleteSideFamilyResult{}, session.ErrSessionNotFound
	}
	switch revision {
	case "rolled_back", "rollback_failed", "post_commit_cleanup":
		ids := []string{}
		if revision == "post_commit_cleanup" {
			ids = []string{id, "child"}
		}
		return session.DeleteSideFamilyResult{}, &session.SideDeletePartialError{
			Phase:      revision,
			FailedID:   id,
			DeletedIDs: ids,
		}
	case "stale":
		return session.DeleteSideFamilyResult{}, session.ErrSideFamilyChanged
	}
	return session.DeleteSideFamilyResult{
		DeletedSessionID:      id,
		DeletedSubagentIDs:    []string{"child"},
		DeletedPredecessorIDs: []string{},
	}, nil
}

func sideLifecycleRouters(t *testing.T, manager core.SessionManager, ws apitest.StubWorkspaceService) []http.Handler {
	t.Helper()
	home := testHomePaths(t)
	cfg := testConfig(t, home)
	httpEngine, udsEngine := gin.New(), gin.New()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	if _, err := httpapi.New(
		httpapi.WithEngine(httpEngine),
		httpapi.WithHomePaths(home),
		httpapi.WithConfig(&cfg),
		httpapi.WithHost("127.0.0.1"),
		httpapi.WithPort(2123),
		httpapi.WithLogger(logger),
		httpapi.WithStartedAt(
			time.Now(),
		),
		httpapi.WithSessionManager(manager),
		httpapi.WithObserver(apitest.StubObserver{}),
		httpapi.WithWorkspaceResolver(ws),
	); err != nil {
		t.Fatal(err)
	}
	if _, err := udsapi.New(
		udsapi.WithEngine(udsEngine),
		udsapi.WithHomePaths(home),
		udsapi.WithConfig(&cfg),
		udsapi.WithLogger(logger),
		udsapi.WithSocketPath(shortSocketPath(t)),
		udsapi.WithStartedAt(time.Now()),
		udsapi.WithSessionManager(
			manager,
		),
		udsapi.WithObserver(apitest.StubObserver{}),
		udsapi.WithWorkspaceResolver(ws),
	); err != nil {
		t.Fatal(err)
	}
	return []http.Handler{httpEngine, udsEngine}
}

func TestNativeSessionSideTools(t *testing.T) {
	t.Parallel()
	// UT-016 and IT-007 share a projection and three distinct partial deletion phases.
	t.Run("Should preserve the same side projection and mutation errors across transports", func(t *testing.T) {
		t.Parallel()
		manager := &sideLifecycleManagerStub{StubSessionManager: nativeTestSessionManager("ws-side")}
		manager.StatusFn = func(_ context.Context, id string) (*session.Info, error) {
			info := &session.Info{
				ID:          id,
				WorkspaceID: "ws-side",
				ProfileID:   store.DefaultProfileID,
				Type:        session.SessionTypeUser,
			}
			if id == "caller" {
				info.State, info.AgentName, info.InstanceID = session.StateActive, "coder", "inst-always"
			}
			if id == "foreign" {
				info.ProfileID = "another-profile"
			}
			if id != "source" {
				info.Lineage = &store.SessionLineage{
					Kind:            store.LineageKindSide,
					ParentSessionID: "source",
					RootSessionID:   "source",
					SpawnDepth:      1,
				}
			}
			return info, nil
		}
		manager.ListSidesFn = func(context.Context, string, string, bool) ([]*session.Info, error) {
			return []*session.Info{{ID: "side", Name: "Review", AgentName: "coder", State: session.StateActive,
				SideSubagentSummary: store.SubagentSummary{Live: 1, Attention: 1, Total: 2}, OwnedSubagentCount: 3,
				LastReplyRevision: 7, DeleteFamilyRevision: "rev_family"}}, nil
		}
		ws := nativeTestWorkspaceServiceWithRoot(t, t.TempDir())
		native := &daemonNativeTools{deps: &daemonNativeToolsDeps{Sessions: manager, Workspaces: ws}}
		scope := toolspkg.Scope{Operator: true, WorkspaceID: "ws-side", ProfileID: store.DefaultProfileID}
		request := func(id toolspkg.ToolID, target string) toolspkg.CallRequest {
			return toolspkg.CallRequest{
				ToolID: id,
				Input:  json.RawMessage(fmt.Sprintf(`{"workspace":"ws-side","session_id":%q}`, target)),
			}
		}
		listed, err := native.sessionSideList(t.Context(), scope, request(toolspkg.ToolIDSessionSideList, "source"))
		if err != nil {
			t.Fatal(err)
		}
		var want contract.SessionSidesResponse
		if err := json.Unmarshal(listed.Structured, &want); err != nil || len(want.Sides) != 1 {
			t.Fatalf("native sides = %s, %v", listed.Structured, err)
		}
		item := want.Sides[0]
		if item.SubagentSummary == nil || item.SubagentSummary.Live != 1 || item.SubagentSummary.Attention != 1 ||
			item.OwnedSubagentCount != 3 || item.DeleteFamilyRevision != "rev_family" || item.LastReplyRevision != 7 || item.AgentName != "coder" {
			t.Fatalf("side = %+v", item)
		}
		for _, id := range []toolspkg.ToolID{toolspkg.ToolIDSessionSidePromote, toolspkg.ToolIDSessionSideDelete} {
			call := request(id, "side")
			if id == toolspkg.ToolIDSessionSideDelete {
				call.Input = json.RawMessage(
					`{"workspace":"ws-side","session_id":"side","expected_family_revision":"rev_family"}`,
				)
			}
			result, err := native.sessionSideMutation(t.Context(), scope, call)
			if err != nil {
				t.Fatal(err)
			}
			if id == toolspkg.ToolIDSessionSidePromote {
				requireNativeStructuredContains(t, result, []byte(`"former_parent_session_id":"source"`))
			} else {
				requireNativeStructuredContains(t, result, []byte(`"deleted_subagent_ids":["child"]`))
			}
		}
		deleteCall := request(toolspkg.ToolIDSessionSideDelete, "side")
		if _, err := native.sessionSideMutation(
			t.Context(),
			scope,
			deleteCall,
		); err == nil ||
			!strings.Contains(err.Error(), "expected_family_revision") {
			t.Fatalf("missing reviewed revision = %v", err)
		}
		for _, revision := range []string{"stale", "rolled_back", "rollback_failed", "post_commit_cleanup"} {
			deleteCall.Input = json.RawMessage(
				fmt.Sprintf(`{"workspace":"ws-side","session_id":"side","expected_family_revision":%q}`, revision),
			)
			_, err := native.sessionSideMutation(t.Context(), scope, deleteCall)
			if revision == "stale" {
				if !errors.Is(err, session.ErrSideFamilyChanged) {
					t.Fatalf("drift = %v", err)
				}
				continue
			}
			refusal, ok := errors.AsType[*toolspkg.ToolError](err)
			if !ok || refusal.PartialResult == nil {
				t.Fatalf("missing partial result: %v", err)
			}
			var partial contract.DeleteSideFamilyPartialErrorPayload
			if err := json.Unmarshal(
				refusal.PartialResult.Structured,
				&partial,
			); err != nil || partial.Phase != revision ||
				partial.FailedID != "side" ||
				partial.Code != "session_delete_partial" ||
				(revision == "post_commit_cleanup") != slices.Equal(partial.DeletedIDs, []string{"side", "child"}) {
				t.Fatalf("partial deletion = %+v, %v", partial, err)
			}
		}
		_, err = native.sessionSideMutation(t.Context(), scope, request(toolspkg.ToolIDSessionSidePromote, "foreign"))
		if denial, ok := errors.AsType[*toolspkg.ToolError](
			err,
		); !ok || denial.Code != toolspkg.ErrorCodeDenied ||
			!slices.Contains(denial.ReasonCodes, toolspkg.ReasonWorkspaceAccessDenied) {
			t.Fatalf("foreign profile = %v", err)
		}
		agentScope := toolspkg.Scope{WorkspaceID: "ws-side", ProfileID: store.DefaultProfileID, SessionID: "caller"}
		_, err = native.sessionSideMutation(
			t.Context(),
			agentScope,
			request(toolspkg.ToolIDSessionSidePromote, "restricted"),
		)
		if refusal, ok := errors.AsType[*toolspkg.ToolError](
			err,
		); !ok || refusal.Code != "session_reparent_operator_required" ||
			refusal.HTTPStatus != http.StatusConflict {
			t.Fatalf("agent promotion = %v", err)
		}
		const base = "/api/workspaces/ws-side/sessions/"
		for _, handler := range sideLifecycleRouters(t, manager, ws) {
			call := func(method, path string, status int) []byte {
				t.Helper()
				res := httptest.NewRecorder()
				req := httptest.NewRequestWithContext(t.Context(), method, base+path, nil)
				// The loopback HTTP guard accepts only the bound host. UDS ignores it.
				req.Host = "127.0.0.1:2123"
				if path == "restricted/promote" {
					req.Header.Set(agentidentity.HeaderSessionID, "caller")
					req.Header.Set(agentidentity.HeaderAgent, "coder")
				}
				handler.ServeHTTP(res, req)
				if res.Code != status {
					t.Fatalf("%s %s = %d %s", method, path, res.Code, res.Body)
				}
				return res.Body.Bytes()
			}
			var got contract.SessionSidesResponse
			if err := json.Unmarshal(
				call(http.MethodGet, "source/sides", 200),
				&got,
			); err != nil ||
				!reflect.DeepEqual(got, want) {
				t.Fatalf("projection = %+v, %v", got, err)
			}
			for id, code := range map[string]string{"foreign": "session_not_found", "restricted": "session_reparent_operator_required"} {
				status := http.StatusConflict
				if id == "foreign" {
					status = http.StatusNotFound
				}
				if body := call(http.MethodPost, id+"/promote", status); !bytes.Contains(body, []byte(code)) {
					t.Fatalf("promotion = %s", body)
				}
			}
			path := "source/sides/side?expected_family_revision="
			for _, invalid := range []string{"source/sides/side", path, path + "%20"} {
				body := call(http.MethodDelete, invalid, http.StatusBadRequest)
				if !bytes.Contains(body, []byte("expected_family_revision")) {
					t.Fatalf("missing revision = %s", body)
				}
			}
			if body := call(
				http.MethodDelete,
				path+"stale",
				409,
			); !bytes.Contains(
				body,
				[]byte("session_side_family_changed"),
			) {
				t.Fatalf("stale = %s", body)
			}
			for _, phase := range []string{"rolled_back", "rollback_failed", "post_commit_cleanup"} {
				var partial contract.DeleteSideFamilyPartialErrorPayload
				if err := json.Unmarshal(
					call(http.MethodDelete, path+phase, 500),
					&partial,
				); err != nil || partial.Phase != phase || partial.Code != "session_delete_partial" || partial.FailedID != "side" || partial.DeletedIDs == nil ||
					(len(partial.DeletedIDs) == 0) != (phase != "post_commit_cleanup") {
					t.Fatalf("partial = %+v, %v", partial, err)
				}
			}
			if body := call(
				http.MethodDelete,
				path+"rev_family",
				200,
			); !bytes.Contains(
				body,
				[]byte(`"deleted_session_id":"side"`),
			) {
				t.Fatalf("delete = %s", body)
			}
		}
	})
	t.Run("Should expose side open and complete list results with their source scope", func(t *testing.T) {
		t.Parallel()
		manager := &apitest.StubSessionManager{
			StatusFn: func(_ context.Context, id string) (*session.Info, error) {
				return &session.Info{
					ID:          id,
					WorkspaceID: "ws-side",
					ProfileID:   store.DefaultProfileID,
					Type:        session.SessionTypeUser,
				}, nil
			},
			OpenSideFn: func(_ context.Context, opts session.OpenSideOpts) (session.DeriveResult, error) {
				if opts.SourceSessionID != "source" || opts.Message != "what now?" || opts.WorkspaceID != "ws-side" {
					t.Fatalf("native side opts=%+v", opts)
				}
				return session.DeriveResult{
					Kind:                 store.LineageKindSide,
					ChildSessionID:       "side",
					SourceSessionID:      "source",
					Seed:                 session.DeriveSeedReplay,
					SourceTurnInProgress: true,
				}, nil
			},
			ListSidesFn: func(_ context.Context, workspaceID, id string, archived bool) ([]*session.Info, error) {
				if workspaceID != "ws-side" || id != "source" || archived {
					t.Fatalf("native side list scope=%s/%s/%t", workspaceID, id, archived)
				}
				return []*session.Info{
					{ID: "side", Name: "Current work", State: session.StateActive, PendingClarifyCount: 1},
				}, nil
			},
		}
		registry := newDaemonNativeRegistry(
			t,
			&daemonNativeToolsDeps{Sessions: manager, Workspaces: nativeTestWorkspaceServiceWithRoot(t, t.TempDir())},
			nativeApproveAllPolicyInputs(),
		)
		// UT-035
		opened, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true, WorkspaceID: "ws-side", ProfileID: store.DefaultProfileID},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSessionSideOpen,
				Input: json.RawMessage(
					`{"workspace":"ws-side","session_id":"source","message":"what now?","idempotency_key":"side-native"}`,
				),
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		requireNativeStructuredContains(t, opened, []byte(`"side_session_id":"side"`))
		requireNativeStructuredContains(t, opened, []byte(`"source_turn_in_progress":true`))
		listed, err := registry.Call(
			t.Context(),
			toolspkg.Scope{Operator: true, WorkspaceID: "ws-side", ProfileID: store.DefaultProfileID},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSessionSideList,
				Input:  json.RawMessage(`{"workspace":"ws-side","session_id":"source"}`),
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		requireNativeStructuredContains(t, listed, []byte(`"pending_clarify_count":1`))
	})
	t.Run("Should refuse Goal control before invoking its service on a side", func(t *testing.T) {
		t.Parallel()
		manager := &apitest.StubSessionManager{StatusFn: func(_ context.Context, id string) (*session.Info, error) {
			return &session.Info{
				ID:          id,
				WorkspaceID: "ws-side",
				ProfileID:   store.DefaultProfileID,
				Type:        session.SessionTypeUser,
				Lineage:     &store.SessionLineage{Kind: store.LineageKindSide, ParentSessionID: "source"},
			}, nil
		}}
		native := &daemonNativeTools{deps: &daemonNativeToolsDeps{Sessions: manager}}
		// UT-072
		_, err := native.goalControl(
			t.Context(),
			toolspkg.Scope{SessionID: "caller", WorkspaceID: "ws-side", ProfileID: store.DefaultProfileID},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDGoalControl,
				Input:  json.RawMessage(`{"session_id":"side","operation":"set","objective":"ship it"}`),
			},
		)
		if !errors.Is(err, session.ErrSideGoalUnsupported) {
			t.Fatalf("side Goal control=%v", err)
		}
		payload, marshalErr := json.Marshal(core.ToolErrorResponseForError(err, core.StatusForToolError(err), false))
		if marshalErr != nil || !bytes.Contains(payload, []byte("session_side_goal_unsupported")) {
			t.Fatalf("serialized Goal refusal=%s %v", payload, marshalErr)
		}
		native.deps.Workspaces = nativeTestWorkspaceServiceWithRoot(t, t.TempDir())
		_, err = native.sessionSpawn(
			t.Context(),
			toolspkg.Scope{SessionID: "side", WorkspaceID: "ws-side", ProfileID: store.DefaultProfileID},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSessionSpawn,
				Input:  json.RawMessage(`{"agent_name":"coder","ttl_seconds":60}`),
			},
		)
		payload, marshalErr = json.Marshal(core.ToolErrorResponseForError(err, core.StatusForToolError(err), false))
		if !errors.Is(err, session.ErrSideSpawnUnsupported) || marshalErr != nil ||
			!bytes.Contains(payload, []byte("session_side_spawn_unsupported")) {
			t.Fatalf("serialized spawn refusal=%s %v / %v", payload, marshalErr, err)
		}
	})
}

func TestSideLoopAdmission(t *testing.T) {
	t.Parallel()
	const (
		code    = "session_side_loop_unsupported"
		message = "Start Loops from the main session."
	)
	for _, transport := range []string{"core", "native"} {
		t.Run("Should refuse a side Loop before run creation through "+transport, func(t *testing.T) {
			t.Parallel()
			starts := 0
			manager := &apitest.StubSessionManager{StatusFn: func(_ context.Context, id string) (*session.Info, error) {
				if id != "side" {
					t.Fatalf("Loop caller = %q", id)
				}
				return &session.Info{ID: id, WorkspaceID: "ws-side", ProfileID: store.DefaultProfileID,
					Lineage: &store.SessionLineage{Kind: store.LineageKindSide, ParentSessionID: "source"}}, nil
			}}
			service := &daemonLoopAPIService{
				sessionStatus: manager,
				aggregate: &loopApprovalAggregateStub{startFn: func(
					context.Context, looppkg.WorkspaceID, string, looppkg.Inputs, actorpkg.Context,
				) (*looppkg.Run, error) {
					starts++
					return nil, errors.New("unexpected Loop start")
				}},
			}
			if transport == "native" {
				native := &daemonNativeTools{deps: &daemonNativeToolsDeps{
					Sessions: manager, Loops: func() core.LoopService { return service },
				}}
				_, err := native.loopRun(t.Context(),
					toolspkg.Scope{SessionID: "side", WorkspaceID: "ws-side", ProfileID: store.DefaultProfileID},
					toolspkg.CallRequest{ToolID: toolspkg.ToolIDLoopRun, Input: json.RawMessage(`{"name":"review"}`)},
				)
				status := core.StatusForToolError(err)
				payload := core.ToolErrorResponseForError(err, status, false)
				if !errors.Is(err, session.ErrSideLoopUnsupported) || status != http.StatusConflict ||
					payload.Error.Code != code || payload.Error.Message != message {
					t.Fatalf("native refusal = %d %+v, %v", status, payload, err)
				}
			} else {
				handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{
					TransportName: transport, Loops: service,
					ActorContextResolver: func(*gin.Context, string) (actorpkg.Context, error) {
						return actorpkg.DeriveAgentSessionContext("side", "ws-side")
					},
				})
				router := gin.New()
				router.POST("/workspaces/:workspace_id/loops/:name/run", handlers.RunLoop)
				recorder := httptest.NewRecorder()
				req := httptest.NewRequestWithContext(t.Context(), http.MethodPost,
					"/workspaces/ws-side/loops/review/run", strings.NewReader("{}"))
				req.Header.Set("Content-Type", "application/json")
				router.ServeHTTP(recorder, req)
				var payload contract.ErrorPayload
				apitest.DecodeJSONResponse(t, recorder, &payload)
				if recorder.Code != http.StatusConflict || payload.Code != code || payload.Error != message {
					t.Fatalf("Loop refusal = %d %+v", recorder.Code, payload)
				}
			}
			if starts != 0 {
				t.Fatalf("started %d Loops", starts)
			}
		})
	}
}

func TestNativeSessionToolDisplayPages(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db, err := sessiondb.OpenSessionDB(
		ctx,
		store.SessionDBOwner{SessionID: "sess-tools", WorkspaceID: "ws-stable"},
		filepath.Join(t.TempDir(), "events.db"),
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(context.WithoutCancel(ctx)); err != nil {
			t.Error(err)
		}
	})
	record := func(turn, kind, fields string) {
		t.Helper()
		if err := db.Record(
			ctx,
			store.SessionEvent{
				TurnID:    turn,
				Type:      kind,
				AgentName: "coder",
				Content:   `{"schema":"compozy.session.event.v1","type":"` + kind + `",` + fields + `}`,
			},
		); err != nil {
			t.Fatal(err)
		}
	}
	record("old", "tool_call", `"tool_call_id":"id","tool_name":"Read","tool_input":{"path":"old.txt"}`)
	record("one", "tool_call", `"tool_call_id":"id","tool_name":"Read","tool_input":{"path":"new.txt"}`)
	record("two", "user_message", `"text":"continue"`)
	record("two", "tool_call", `"tool_call_id":"id"`)
	record("two", "tool_result", `"tool_call_id":"id"`)
	manager := nativeTestSessionManager("ws-stable")
	manager.EventsFn = func(ctx context.Context, _ string, q store.EventQuery) ([]store.SessionEvent, error) {
		return db.Query(ctx, q)
	}
	manager.TranscriptPageFn = func(ctx context.Context, _ string, q transcript.PageQuery) (transcript.Page, error) {
		if q.AssignedSequence < 4 || q.Limit != 1 {
			t.Fatalf("lookup before pagination = %+v", q)
		}
		return db.TranscriptPage(ctx, q)
	}
	registry := newDaemonNativeRegistry(
		t,
		&daemonNativeToolsDeps{Sessions: manager, Workspaces: nativeTestWorkspaceService(t)},
		nativeApproveAllPolicyInputs(),
	)
	for _, id := range []toolspkg.ToolID{toolspkg.ToolIDSessionEvents, toolspkg.ToolIDSessionHistory, toolspkg.ToolIDSessionDescribe} {
		result, err := registry.Call(
			ctx,
			toolspkg.Scope{Operator: true},
			toolspkg.CallRequest{
				ToolID: id,
				Input:  json.RawMessage(`{"workspace":"ws-stable","session_id":"sess-tools","limit":1}`),
			},
		)
		if err != nil || !bytes.Contains(result.Structured, []byte(`"tool_target":"new.txt"`)) ||
			bytes.Contains(result.Structured, []byte("old.txt")) {
			t.Fatalf("%s = %s, %v", id, result.Structured, err)
		}
		if id == toolspkg.ToolIDSessionEvents &&
			!bytes.Contains(result.Structured, []byte(`"next_before_sequence":5`)) {
			t.Fatalf("cursor = %s", result.Structured)
		}
	}
	ledger, err := db.Query(ctx, store.EventQuery{Limit: 1})
	if err != nil || len(ledger) != 1 || strings.Contains(ledger[0].Content, "tool_target") {
		t.Fatalf("ledger = %#v, %v", ledger, err)
	}
	record("orphan", "tool_result", `"tool_call_id":"unknown"`)
	result, err := registry.Call(
		ctx,
		toolspkg.Scope{Operator: true},
		toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDSessionEvents,
			Input:  json.RawMessage(`{"workspace":"ws-stable","session_id":"sess-tools","limit":1}`),
		},
	)
	if err != nil || bytes.Contains(result.Structured, []byte("new.txt")) ||
		!bytes.Contains(result.Structured, []byte("unknown")) {
		t.Fatalf("orphan = %s, %v", result.Structured, err)
	}
}

// IT-007 through IT-009 use the daemon's grant store and a synthetic field source.
const (
	probeEnv         = "probe_Fruit-892!"
	probeInput       = "probe_City-615!"
	probePrompt      = "synthetic-credential-fixture"
	probePasswordRef = "op://Agents/Demo/password"
)

type credentialProbe struct {
	root         string
	base         credential.Source
	acquisitions atomic.Int32
}

func (p *credentialProbe) Resolve(_ context.Context, id string) (workspacepkg.ResolvedWorkspace, error) {
	return workspacepkg.ResolvedWorkspace{ID: id, WorkspaceID: id, RootDir: p.root}, nil
}

func (*credentialProbe) Check(context.Context) (credential.SourceInfo, error) {
	return credential.SourceInfo{}, nil
}
func (*credentialProbe) Items(context.Context) ([]credential.Item, error) { return nil, nil }

func (p *credentialProbe) Describe(ctx context.Context, ref credential.Ref) (credential.Field, error) {
	if ref == probePasswordRef && p.base != nil {
		return p.base.Describe(ctx, ref)
	}
	if ref != probePasswordRef && ref != "op://Agents/Demo/key" && ref != "op://Agents/Demo/code" {
		return credential.Field{}, credential.ErrFieldNotFound
	}
	name := strings.TrimPrefix(string(ref), "op://Agents/Demo/")
	return credential.Field{ID: credential.FieldID{VaultID: "agents", ItemID: "demo", FieldID: name},
		Vault: "Agents", Item: "Demo", Label: name, Kind: "concealed"}, nil
}

func (p *credentialProbe) Read(ctx context.Context, id credential.FieldID) (credential.Secret, error) {
	switch id.FieldID {
	case "key":
		return credential.NewSecret(probeEnv), nil
	case "code":
		return credential.NewSecret(probeInput), nil
	case "password":
		if p.base != nil {
			return p.base.Read(ctx, id)
		}
		return credential.NewSecret(probePrompt), nil
	}
	return credential.Secret{}, credential.ErrFieldNotFound
}

type terminalApprovals struct {
	actor       credential.Actor
	authorityID string
	root        string
	engine      *credential.Engine
	caller      credential.Caller
	signer      jose.Signer
	clock       atomic.Int64
	db          *globaldb.GlobalDB
	close       func()
}

func (a *terminalApprovals) now() time.Time { return time.Unix(a.clock.Load(), 0).UTC() }

func newTerminalApprovals(
	t *testing.T,
	home, ws string,
	p *credentialProbe,
	m *terminalpkg.Service,
) *terminalApprovals {
	t.Helper()
	return newDaemonApprovals(t, home, ws, p, &bootState{terminals: m}, nil)
}

func newDaemonApprovals(
	t *testing.T, home, ws string, p *credentialProbe, state *bootState, host mobilePushTransport,
) *terminalApprovals {
	t.Helper()
	ctx := t.Context()
	paths, err := compozyconfig.ResolveHomePathsFrom(home)
	if err != nil {
		t.Fatal(err)
	}
	db, err := openDaemonTestGlobalDBAtPath(ctx, paths.DatabaseFile)
	if err != nil {
		t.Fatal(err)
	}
	a := &terminalApprovals{
		root:   p.root,
		actor:  credential.Actor{DeviceID: "phone", Kind: remoteproto.DeviceKindMobile},
		db:     db,
		caller: credential.Caller{SessionID: "session-a", ProfileID: store.DefaultProfileID, WorkspaceID: ws},
	}
	a.clock.Store(time.Now().Unix())
	state.registry, state.logger = db, discardLogger()
	if host != nil {
		d := &Daemon{now: a.now}
		state.runtimeWorkers.push = d.newMobilePush(state, host, compozyconfig.DefaultRemoteConfig().Push)
	}
	a.close = sync.OnceFunc(func() {
		cleanup := testutil.Context(t)
		if err := shutdownTerminalCredentials(cleanup, state.terminals, state.runtimeWorkers.credentials); err != nil {
			t.Error(err)
		}
		if err := db.Close(cleanup); err != nil {
			t.Error(err)
		}
	})
	t.Cleanup(a.close)
	stamp := store.FormatTimestamp(a.now())
	if _, err := db.DB().
		ExecContext(ctx, "INSERT INTO workspaces(id,root_dir,add_dirs,name,created_at,updated_at) VALUES(?,?,'[]','test',?,?)", ws, p.root, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	if _, err := db.DB().
		ExecContext(ctx, "INSERT INTO sessions(id,profile_id,agent_name,workspace_id,session_type,state,created_at,updated_at) VALUES(?,?,'agent-a',?,'user','active',?,?)", a.caller.SessionID, a.caller.ProfileID, ws, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	_, generation, err := db.CredentialSource(ctx, a.caller.ProfileID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.ChangeCredentialSource(ctx, globaldb.CredentialSourceChange{
		ProfileID:   a.caller.ProfileID,
		Generation:  generation,
		AuthorityID: "authority",
		Source: &globaldb.CredentialSource{
			ProfileID:   a.caller.ProfileID,
			SourceID:    "csr_fixture",
			VaultsJSON:  "[]",
			ConnectedAt: a.now(),
			CheckedAt:   a.now(),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	a.registerPhone(t)
	opts := credential.Options{Store: db, Clock: a.now,
		Authorized: func(_ context.Context, id remoteproto.DeviceID) bool { return id == "phone" },
		Acquire: func(_ context.Context, profile, revision string) (credential.Source, func(), error) {
			p.acquisitions.Add(1)
			if profile != a.caller.ProfileID || revision != "csr_fixture" {
				return nil, nil, credential.ErrSourceChanged
			}
			return p, func() {}, nil
		},
	}
	if err := startCredentialEngine(ctx, state, &bootCleanup{}, opts); err != nil {
		t.Fatal(err)
	}
	a.engine = state.deps.Credentials
	return a
}

func (a *terminalApprovals) registerPhone(t *testing.T) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	options := new(jose.SignerOptions).WithType("compozy-credential-approval+jwt").WithHeader("kid", "key")
	a.signer, err = jose.NewSigner(jose.SigningKey{Algorithm: jose.ES256, Key: key}, options)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.db.CredentialTransaction(t.Context(), a.now, func(tx credential.Transaction, at time.Time) error {
		admission, err := tx.Admission()
		if err != nil {
			return err
		}
		a.authorityID = admission.AuthorityID
		k := credential.Approver{
			Key:        remoteproto.ApprovalKey{KeyID: "key", DeviceID: a.actor.DeviceID, PublicKey: der},
			Name:       "Phone",
			Kind:       remoteproto.DeviceKindMobile,
			State:      credential.ApproverPending,
			Generation: admission.Generation,
			Subject:    []byte("{}"),
			CreatedAt:  at,
			ExpiresAt:  at.Add(time.Minute),
		}
		if err := tx.Register(k); err != nil {
			return err
		}
		return tx.Activate(k, credential.ActorOperator, "")
	}); err != nil {
		t.Fatal(err)
	}
}

func (a *terminalApprovals) request(
	t *testing.T,
	dest credential.Destination,
	fields []credential.FieldBinding,
) credential.Request {
	t.Helper()
	r, err := a.engine.Request(
		t.Context(),
		a.caller,
		credential.RequestInput{SessionID: a.caller.SessionID, Purpose: "terminal test", Fields: fields, Use: dest},
	)
	if err != nil || r.Status != credential.RequestPending || r.RequestID == "" {
		t.Fatalf("request terminal approval: %v", err)
	}
	return r
}

func (a *terminalApprovals) approve(t *testing.T, r credential.Request, scope string) credential.Grant {
	t.Helper()
	var nonce [16]byte
	rand.Read(nonce[:])
	st := remoteproto.CredentialStatement{
		Version:       1,
		Purpose:       "request",
		SubjectID:     r.RequestID,
		SubjectDigest: r.SubjectDigest,
		AuthorityID:   a.authorityID,
		DeviceID:      a.actor.DeviceID,
		KeyID:         "key",
		Scope:         scope,
		IssuedAt:      a.now().Unix(),
		JTI:           base64.RawURLEncoding.EncodeToString(nonce[:]),
	}
	if scope == "session" {
		st.Seconds = 3600
	}
	data, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	signed, err := a.signer.Sign(data)
	if err != nil {
		t.Fatal(err)
	}
	token, err := signed.CompactSerialize()
	if err != nil {
		t.Fatal(err)
	}
	decision, err := a.engine.Approve(
		t.Context(),
		a.actor,
		r.RequestID,
		remoteproto.ApprovalProof{JWS: token},
	)
	if err != nil || decision.Grant == nil {
		t.Fatalf("approve terminal use: %v", err)
	}
	return *decision.Grant
}

func (a *terminalApprovals) history(
	t *testing.T,
	grant credential.Grant,
	state string,
	count int,
) []credential.UseRecord {
	t.Helper()
	if err := a.db.CredentialTransaction(t.Context(), a.now, func(tx credential.Transaction, _ time.Time) error {
		stored, err := tx.Grant(grant.GrantID)
		if err == nil && stored.State != state {
			return fmt.Errorf("grant state = %s, want %s", stored.State, state)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	rows, err := a.engine.History(
		t.Context(),
		credential.Filter{Session: a.caller.SessionID, Profile: a.caller.ProfileID, Limit: 50},
	)
	if err != nil {
		t.Fatal(err)
	}
	rows = slices.DeleteFunc(rows, func(r credential.UseRecord) bool { return r.GrantID != grant.GrantID })
	if len(rows) != count {
		t.Fatalf("use count = %d, want %d", len(rows), count)
	}
	return rows
}

func assertTerminalCredentialAbsent(t testing.TB, name string, b []byte) {
	t.Helper()
	if len(b) == 0 {
		t.Fatalf("no evidence for %s", name)
	}
	for _, v := range []string{probeEnv, probeInput, probePrompt} {
		raw := []byte(v)
		for _, needle := range []string{v, hex.EncodeToString(raw), strings.ToUpper(hex.EncodeToString(raw)), base64.RawStdEncoding.EncodeToString(raw), base64.RawURLEncoding.EncodeToString(raw)} {
			if bytes.Contains(b, []byte(needle)) {
				t.Fatalf("credential in %s", name)
			}
		}
	}
}

type credentialPushSessions struct {
	*fakeSessionManager
	events chan session.CatalogEvent
}

func (s *credentialPushSessions) SubscribeSessionCatalogEvents(
	context.Context, session.CatalogScope,
) (<-chan session.CatalogEvent, func(), error) {
	return s.events, func() {}, nil
}

type credentialPushRelay struct {
	sent chan remoteproto.PushRelayRequest
}

func (*credentialPushRelay) HasPushPhones() bool                        { return true }
func (*credentialPushRelay) Identity() (remoteproto.ComputerID, string) { return "cmp_test", "Studio" }
func (*credentialPushRelay) Recipients(context.Context, time.Time) ([]mobilepush.Recipient, error) {
	return []mobilepush.Recipient{{DeviceID: "phone"}, {DeviceID: "other"}}, nil
}
func (*credentialPushRelay) Phones(context.Context) (map[remoteproto.DeviceID]string, error) {
	return map[remoteproto.DeviceID]string{"phone": "First", "other": "Second"}, nil
}
func (*credentialPushRelay) Outcome(context.Context, string) (remoteproto.PushOutcome, error) {
	return remoteproto.PushOutcome{}, nil
}

func (r *credentialPushRelay) Send(
	ctx context.Context,
	req remoteproto.PushRelayRequest,
) (remoteproto.PushRelayResult, error) {
	select {
	case r.sent <- req:
	case <-ctx.Done():
		return remoteproto.PushRelayResult{}, ctx.Err()
	}
	// Hold the alert until a decision or worker shutdown cancels the relay call.
	if req.Kind == remoteproto.PushKindNeedsYou {
		<-ctx.Done()
		return remoteproto.PushRelayResult{}, ctx.Err()
	}
	return remoteproto.PushRelayResult{}, nil
}

func (r *credentialPushRelay) receive(
	t *testing.T,
	id, kind string,
	device remoteproto.DeviceID,
) remoteproto.PushRelayRequest {
	t.Helper()
	select {
	case got := <-r.sent:
		if got.Kind != kind || got.RequestID != id || len(got.Envelopes) != 1 ||
			got.Envelopes[0].DeviceID != device || (kind == remoteproto.PushKindResolved && !got.Silent) {
			t.Fatalf("unexpected credential notification for %s", id)
		}
		return got
	case <-time.After(5 * time.Second):
		t.Fatalf("missing %s for %s", kind, id)
		return remoteproto.PushRelayRequest{}
	}
}

func startCredentialPushTest(t *testing.T, state *bootState) func() {
	t.Helper()
	if err := startMobilePush(t.Context(), state, &bootCleanup{}); err != nil {
		t.Fatal(err)
	}
	worker := state.runtimeWorkers.pushWorker
	stop := sync.OnceFunc(func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), shutdownWorkersBudget)
		defer cancel()
		if err := stopOwnedWorker(ctx, mobilePushWorkerLabel, worker); err != nil {
			t.Error(err)
		}
	})
	t.Cleanup(stop)
	return stop
}

type reconnectingPushRelay struct {
	credentialPushRelay
	connected bool
}

func (r *reconnectingPushRelay) HasPushPhones() bool {
	previous := r.connected
	r.connected = true
	return previous
}

func TestMobilePushCatalogChanges(t *testing.T) {
	t.Parallel()
	progress := func(id string) session.CatalogEvent {
		return session.CatalogEvent{
			Name: session.CatalogEventNameChanged, Kind: session.CatalogEventUpserted,
			SessionID: id, TurnProgress: true,
		}
	}
	t.Run("Should forward requests but skip turn progress", func(t *testing.T) {
		t.Parallel()
		catalog := &credentialPushSessions{events: make(chan session.CatalogEvent, 3)}
		catalog.events <- progress("tool")
		catalog.events <- progress("progress")
		catalog.events <- session.CatalogEvent{
			Name: session.CatalogEventNameChanged, Kind: session.CatalogEventUpserted, SessionID: "request",
		}
		close(catalog.events)
		changes, err := mobilePushChanges(catalog, &credentialPushRelay{}, nil)(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for id := range changes {
			got = append(got, id)
		}
		if !slices.Equal(got, []string{"request"}) {
			t.Fatalf("mobile push changes = %v, want only the request", got)
		}
	})
	t.Run("Should close the stream for replay when a phone reconnects during progress", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			catalog := &credentialPushSessions{events: make(chan session.CatalogEvent, 2)}
			relay := &reconnectingPushRelay{}
			changes, err := mobilePushChanges(catalog, relay, nil)(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			catalog.events <- progress("disconnected")
			synctest.Wait()
			select {
			case id, open := <-changes:
				t.Fatalf("change = %q, open = %t, want an idle stream while disconnected", id, open)
			default:
			}
			catalog.events <- progress("reconnected")
			synctest.Wait()
			select {
			case id, open := <-changes:
				if open {
					t.Fatalf("unexpected change %q before replay", id)
				}
			default:
				t.Fatal("the stream stayed open after the reconnect event")
			}
		})
	})
}

// UT-011: the daemon couples committed requests to the phone worker and reads the keys again on replay.
func TestDaemonCredentialPush(t *testing.T) {
	t.Parallel()
	setup := func(t *testing.T) (*terminalApprovals, *bootState, *credentialPushRelay, chan session.CatalogEvent) {
		t.Helper()
		events := make(chan session.CatalogEvent, 1)
		state := &bootState{
			sessions: &credentialPushSessions{fakeSessionManager: &fakeSessionManager{}, events: events},
		}
		relay := &credentialPushRelay{sent: make(chan remoteproto.PushRelayRequest, 4)}
		a := newDaemonApprovals(t, t.TempDir(), "ws", &credentialProbe{root: t.TempDir()}, state, relay)
		return a, state, relay, events
	}
	request := func(t *testing.T, a *terminalApprovals, arg string) credential.Request {
		t.Helper()
		dest := credential.Destination{
			Command: &credential.Command{Command: "/bin/true", Cwd: a.root, Args: []string{arg}},
		}
		return a.request(t, dest, []credential.FieldBinding{{Ref: probePasswordRef, Env: "KEY"}})
	}
	t.Run(
		"Should cancel an in-flight push on approval and withdraw a cascaded session on deletion",
		func(t *testing.T) {
			t.Parallel()
			a, state, relay, events := setup(t)
			startCredentialPushTest(t, state)
			first := request(t, a, "first")
			relay.receive(t, first.RequestID, remoteproto.PushKindNeedsYou, "phone")
			a.approve(t, first, credential.ScopeOnce)
			relay.receive(t, first.RequestID, remoteproto.PushKindResolved, "phone")
			second := request(t, a, "second")
			relay.receive(t, second.RequestID, remoteproto.PushKindNeedsYou, "phone")
			if err := a.db.CredentialTransaction(
				t.Context(),
				a.now,
				func(tx credential.Transaction, _ time.Time) error {
					return tx.RemoveKey("key")
				},
			); err != nil {
				t.Fatal(err)
			}
			if err := a.db.DeleteSession(t.Context(), second.SessionID); err != nil {
				t.Fatal(err)
			}
			events <- session.CatalogEvent{
				Name: session.CatalogEventNameChanged, Kind: session.CatalogEventDeleted, SessionID: second.SessionID,
			}
			relay.receive(t, second.RequestID, remoteproto.PushKindResolved, "phone")
		},
	)
	t.Run("Should replay a due reminder with the same identity to the current phone after restart", func(t *testing.T) {
		t.Parallel()
		a, state, relay, _ := setup(t)
		r := request(t, a, "reminder")
		a.clock.Add(int64(30 * time.Minute / time.Second))
		settings := compozyconfig.DefaultRemoteConfig().Push
		settings.QuietHours = ""
		state.runtimeWorkers.push.Apply(settings)
		stop := startCredentialPushTest(t, state)
		first := relay.receive(t, r.RequestID, remoteproto.PushKindNeedsYou, "phone")
		stop()
		if err := a.db.CredentialTransaction(t.Context(), a.now, func(tx credential.Transaction, at time.Time) error {
			key, err := tx.Key("key")
			if err != nil {
				return err
			}
			key.Key = remoteproto.ApprovalKey{KeyID: "other-key", DeviceID: "other", PublicKey: []byte("synthetic")}
			key.CreatedAt, key.ExpiresAt = at, at.Add(time.Minute)
			if err := tx.Register(key); err != nil {
				return err
			}
			if err := tx.Activate(key, "key", "activation"); err != nil {
				return err
			}
			return tx.RemoveKey("key")
		}); err != nil {
			t.Fatal(err)
		}
		d := &Daemon{now: a.now}
		state.runtimeWorkers.push = d.newMobilePush(state, relay, settings)
		startCredentialPushTest(t, state)
		replay := relay.receive(t, r.RequestID, remoteproto.PushKindNeedsYou, "other")
		if first.EventID != mobilepush.EventID("cmp_test", mobilepush.KindNeedsYou, r.RequestID+"#1") ||
			replay.EventID != first.EventID || replay.Seq != first.Seq {
			t.Fatal("restart changed the reminder identity or time")
		}
	})
}

func TestNativeTerminalCredentialDelivery(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("requires a POSIX shell and termios")
	}
	runTerminalCredentialProbe(t, nil)
}

func runTerminalCredentialProbe(t *testing.T, source credential.Source) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	home, root := t.TempDir(), t.TempDir()
	identity, err := workspacepkg.EnsureIdentity(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	ws := identity.WorkspaceID
	pool, err := workspacedb.NewPool(home, func(context.Context, string) (workspacedb.ResolvedRoot, error) {
		return workspacedb.ResolvedRoot{RootDir: root, WorkspaceID: ws}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := pool.Close(ctx); err != nil {
			t.Error(err)
		}
	}()
	logFile, err := os.CreateTemp(home, "terminal-log")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := logFile.Close(); err != nil {
			t.Error(err)
		}
	}()
	logger := slog.New(slog.NewJSONHandler(logFile, nil))
	journal, err := terminaljournal.New(ctx, terminaljournal.Options{Databases: pool, HomeDir: home, Logger: logger})
	if err != nil {
		t.Fatal(err)
	}
	p := &credentialProbe{root: root, base: source}
	processes := toolruntime.NewMemoryStore()
	m, err := terminalpkg.NewManager(
		terminalpkg.WithJournal(journal),
		terminalpkg.WithWorkspaceResolver(p),
		terminalpkg.WithLogger(logger),
		terminalpkg.WithProcessRegistry(toolruntime.NewRegistry(processes)),
		terminalpkg.WithEnvironmentProvider(
			func(context.Context, string, terminalpkg.Actor) (terminalpkg.LaunchEnvironment, error) {
				return terminalpkg.LaunchEnvironment{Values: map[string]string{"KEY": "project-default"}}, nil
			},
		),
	)
	if err != nil {
		t.Fatal(err)
	}
	a := newTerminalApprovals(t, home, ws, p, m)
	defer a.close()
	prompt := make(chan struct{}, 2)
	m.Observe(func(_ context.Context, e terminalpkg.Event) {
		if e.Kind == terminalpkg.EventKindInputRequested && e.Detail != nil && e.Detail.Redacted {
			prompt <- struct{}{}
		}
	})
	hook := observeCredentialInputHook(t, m, logger)
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	scope := toolspkg.Scope{
		WorkspaceID: ws,
		ProfileID:   store.DefaultProfileID,
		SessionID:   "session-a",
		RunID:       "run-a",
		Generation:  4,
		AgentName:   "agent-a",
	}
	readScope := store.ReadScope{ProfileID: scope.ProfileID}
	adapter := &daemonNativeTools{deps: &daemonNativeToolsDeps{
		Terminals: func() terminalpkg.Manager { return m },
		Sessions: &apitest.StubSessionManager{
			StatusFn: func(_ context.Context, id string) (*session.Info, error) {
				return &session.Info{ID: id, AgentName: scope.AgentName, RuntimeGeneration: scope.Generation}, nil
			},
			ActivePromptRunFn: func(_ context.Context, id string) (session.PromptRunIdentity, error) {
				return session.PromptRunIdentity{
					WorkspaceID: ws,
					ProfileID:   scope.ProfileID,
					SessionID:   id,
					RunID:       scope.RunID,
					Generation:  scope.Generation,
				}, nil
			},
		},
	}}
	encode := func(value any) []byte {
		b, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	request := func(id toolspkg.ToolID, input any) toolspkg.CallRequest {
		return toolspkg.CallRequest{
			ToolID:          id,
			SessionID:       scope.SessionID,
			RunID:           scope.RunID,
			AgentName:       scope.AgentName,
			Generation:      scope.Generation,
			Input:           encode(input),
			ApprovalGranted: true,
		}
	}
	bindings := []contract.CredentialBinding{
		{Ref: "op://Agents/Demo/key", Env: "KEY"},
		{Ref: "op://Agents/Demo/code", Stdin: true},
	}
	command := func(script string, visible bool, limit, yield int, fields []contract.CredentialBinding) toolspkg.CallRequest {
		body := map[string]any{
			"command": "/bin/sh",
			"args":    []string{"-c", script},
			"visible": visible,
		}
		if yield > 0 {
			body["yield_ms"] = yield
		}
		if limit > 0 {
			body["output"] = map[string]int{"max_bytes": limit}
		}
		if fields != nil {
			body["credentials"] = fields
		}
		return request(toolspkg.ToolIDTerminalExec, body)
	}
	nullFields := request(
		toolspkg.ToolIDTerminalExec,
		map[string]any{"command": "touch", "args": []string{"started"}, "credentials": nil},
	)
	if _, err := adapter.terminalExec(ctx, scope, nullFields); err == nil {
		t.Fatal("null credential list launched a command")
	}
	denied := command("touch started", false, 0, 0, bindings)
	denied.ApprovalGranted = false
	_, err = adapter.terminalExec(ctx, scope, denied)
	if e, ok := errors.AsType[*toolspkg.ToolError](
		err,
	); !ok || e.Code != toolspkg.ErrorCodeApprovalRequired ||
		p.acquisitions.Load() != 0 {
		t.Fatal("lease before terminal permission")
	}
	denied.ApprovalGranted = true
	if _, err := adapter.terminalExec(ctx, scope, denied); err == nil || p.acquisitions.Load() != 1 {
		t.Fatal("ignored lease refusal")
	}
	bad := command(
		"touch started",
		false,
		0,
		0,
		[]contract.CredentialBinding{{Env: "BROWSER", Ref: "op://Agents/Demo/key"}},
	)
	if _, err := adapter.terminalExec(ctx, scope, bad); err == nil || p.acquisitions.Load() != 1 {
		t.Fatal("accepted BROWSER")
	}
	if _, err := os.Stat(filepath.Join(root, "started")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("a refused command started")
	}
	run := func(req toolspkg.CallRequest) terminalpkg.ExecResult {
		t.Helper()
		result, err := adapter.terminalExec(ctx, scope, req)
		if err != nil {
			t.Fatal(err)
		}
		assertTerminalCredentialAbsent(t, "native tool result", encode(result))
		var out terminalpkg.ExecResult
		if err := json.Unmarshal(result.Structured, &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	before := p.acquisitions.Load()
	plain := run(command("printf '%s' \"$KEY\"", false, 0, 0, nil))
	if plain.Output != "project-default" || plain.ExitCode == nil || *plain.ExitCode != 0 ||
		plain.StillRunning || plain.TerminalID != nil || p.acquisitions.Load() != before {
		t.Fatal("plain execution changed its output or consulted the credential source")
	}
	script := "IFS= read -r value || exit 3; if IFS= read -r more; then exit 4; fi; printf '%s|%s\\n' \"$KEY\" \"$value\""
	dest := credential.Destination{
		Command: &credential.Command{Command: "/bin/sh", Args: []string{"-c", script}, Cwd: root},
	}
	fields := []credential.FieldBinding{
		{Env: "KEY", Ref: credential.Ref(bindings[0].Ref)},
		{Stdin: true, Ref: credential.Ref(bindings[1].Ref)},
	}
	sessionGrant := a.approve(t, a.request(t, dest, fields), "session")
	out := run(command(script, false, 0, 0, bindings))
	if out.ExitCode == nil || *out.ExitCode != 0 || !strings.Contains(out.Output, "[REDACTED]|[REDACTED]") {
		t.Fatal("missing environment, line or EOF")
	}
	early := run(command("exit 7", false, 0, 0, bindings[1:]))
	if early.ExitCode == nil || *early.ExitCode != 7 {
		t.Fatal("stdin changed the exit status")
	}
	spill := run(command(script, false, 8, 0, bindings))
	if spill.Spill == nil {
		t.Fatal("missing output artifact")
	}
	read := func(name string, r io.ReadCloser) {
		b, err := io.ReadAll(r)
		if err := errors.Join(err, r.Close()); err != nil {
			t.Fatal(err)
		}
		assertTerminalCredentialAbsent(t, name, b)
		if !bytes.Contains(b, []byte("[REDACTED]")) {
			t.Fatalf("missing mask in %s", name)
		}
	}
	artifact, err := journal.Artifact(ctx, ws, readScope, spill.Spill.ArtifactID)
	if err != nil {
		t.Fatal(err)
	}
	read("artifact", artifact)
	human := terminalpkg.Actor{Kind: terminalpkg.ActorKindHuman, ID: "operator", ProfileID: scope.ProfileID}
	get := func(out terminalpkg.ExecResult) terminalpkg.Handle {
		if !out.StillRunning || out.TerminalID == nil {
			t.Fatal("command did not yield")
		}
		h, err := m.Handle(ctx, ws, scope.ProfileID, *out.TerminalID)
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	release := func(h terminalpkg.Handle) {
		if err := m.Release(ctx, ws, scope.ProfileID, h.Info().ID, human); err != nil {
			t.Fatal(err)
		}
	}
	// The child starts before the grant receipt and the yield timer. Hold its output until Exec returns.
	if err := exec.CommandContext(ctx, "mkfifo", filepath.Join(root, "after-yield")).Run(); err != nil {
		t.Fatal(err)
	}
	late := get(run(command(": < after-yield && printf '%s\\n' \"$KEY\"", false, 0, 250, bindings[:1])))
	unblock := exec.CommandContext(ctx, "/bin/sh", "-c", ": > after-yield")
	unblock.Dir = root
	if err := unblock.Run(); err != nil {
		t.Fatal(err)
	}
	if _, err := late.Wait(ctx, terminalpkg.WaitCondition{Until: "exit"}); err != nil {
		t.Fatal(err)
	}
	tail, err := late.Screen(ctx, terminalpkg.ReadOptions{View: "tail"})
	if err != nil || !strings.Contains(tail.Content, "[REDACTED]") {
		t.Fatal("filter did not survive the yield")
	}
	assertTerminalCredentialAbsent(t, "late tail", encode(tail))
	release(late)
	idle := get(run(command("exec sleep 60", false, 0, 250, bindings[1:])))
	release(idle)
	for _, use := range a.history(t, sessionGrant, "active", 5) {
		if use.Result != "delivered" || use.TerminalID == "" {
			t.Fatal("missing session delivery")
		}
	}
	h := get(
		run(
			command(
				"stty -echo; printf 'Password: '; IFS= read -r input; stty echo; sleep 0.1; printf '\\n%s\\ncomplete\\n' \"$input\"; read -r end",
				true,
				0,
				250,
				nil,
			),
		),
	)
	select {
	case <-prompt:
	case <-ctx.Done():
		t.Fatal("missing detected prompt")
	}
	attach := func() terminalpkg.Subscription {
		sub, err := h.Attach(ctx, terminalpkg.AttachOptions{Actor: human})
		if err != nil {
			t.Fatal(err)
		}
		return sub
	}
	inspect := func(name string, sub terminalpkg.Subscription) {
		defer func() {
			if err := sub.Close(); err != nil {
				t.Error(err)
			}
		}()
		var b bytes.Buffer
		for !strings.Contains(b.String(), "complete") {
			select {
			case frame, ok := <-sub.Frames():
				if !ok {
					t.Fatal("early stream end")
				}
				b.Write(frame.Payload)
			case <-ctx.Done():
				t.Fatal("missing late output")
			}
		}
		assertTerminalCredentialAbsent(t, name, b.Bytes())
		if !strings.Contains(b.String(), "[REDACTED]") {
			t.Fatalf("missing mask in %s", name)
		}
	}
	live := attach()
	rec, err := h.StartRecording(ctx, human)
	if err != nil {
		t.Fatal(err)
	}
	promptGrant := a.approve(
		t,
		a.request(
			t,
			credential.Destination{TerminalID: string(h.Info().ID)},
			[]credential.FieldBinding{{Ref: probePasswordRef, Prompt: true}},
		),
		"once",
	)
	result, err := adapter.terminalWrite(
		ctx,
		scope,
		request(
			toolspkg.ToolIDTerminalWrite,
			map[string]any{
				"terminal_id": h.Info().ID,
				"credential":  contract.CredentialRef{Ref: probePasswordRef},
			},
		),
	)
	if err != nil {
		t.Fatal(err)
	}
	assertTerminalCredentialAbsent(t, "write result", encode(result))
	if use := a.history(t, promptGrant, "used", 1)[0]; use.Result != "delivered" ||
		use.TerminalID != string(h.Info().ID) {
		t.Fatal("wrong prompt receipt")
	}
	inspect("stream", live)
	inspect("replay", attach())
	var screen *terminalpkg.ReadResult
	testutil.Eventually(t, "terminal emulator to render the response", 5*time.Second, func() bool {
		screen, err = h.Screen(ctx, terminalpkg.ReadOptions{View: "screen"})
		if err != nil {
			t.Fatal(err)
		}
		assertTerminalCredentialAbsent(t, "emulator", encode(screen))
		if screen.Busy || !strings.Contains(screen.Content, "complete") {
			return false
		}
		if !strings.Contains(screen.Content, "[REDACTED]") {
			t.Fatal("missing emulator mask")
		}
		return true
	})
	if _, err := h.StopRecording(ctx, human); err != nil {
		t.Fatal(err)
	}
	select {
	case payload := <-hook:
		assertTerminalCredentialAbsent(t, "input hook", payload)
	case <-ctx.Done():
		t.Fatal("missing input hook")
	}
	release(h)
	_, recording, err := journal.Recording(ctx, ws, readScope, rec.ID)
	if err != nil {
		t.Fatal(err)
	}
	read("recording after removal", recording)
	page, err := journal.Query(ctx, ws, readScope, terminalpkg.Query{Limit: 20})
	if err != nil || len(page.Entries) == 0 {
		t.Fatalf("journal: %v", err)
	}
	assertTerminalCredentialAbsent(t, "journal", encode(page))
	records, err := processes.ListProcessRecords(ctx, toolruntime.ProcessQuery{})
	if err != nil || len(records) < 5 {
		t.Fatalf("process records: %v", err)
	}
	assertTerminalCredentialAbsent(t, "process records", encode(records))
	history, err := a.engine.History(
		ctx,
		credential.Filter{Profile: a.caller.ProfileID, Session: a.caller.SessionID, Limit: 50},
	)
	if err != nil || len(history) != 6 {
		t.Fatalf("credential history after terminal removal: %v", err)
	}
	assertTerminalCredentialAbsent(t, "stored use history", encode(history))
	a.close()
	if err := pool.Close(ctx); err != nil {
		t.Fatal(err)
	}
	if err := filepath.WalkDir(home, func(path string, entry os.DirEntry, err error) error {
		if err != nil || !entry.Type().IsRegular() {
			return err
		}
		b, err := os.ReadFile(path)
		if err == nil && len(b) > 0 {
			assertTerminalCredentialAbsent(t, "retained "+entry.Name()+" after removal", b)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return out.Output + tail.Content + screen.Content
}

func observeCredentialInputHook(t *testing.T, m *terminalpkg.Service, logger *slog.Logger) <-chan []byte {
	t.Helper()
	seen := make(chan []byte, 4)
	decl := hookspkg.HookDecl{
		Name:          "terminal-credential-observer",
		HookPlacement: &hookspkg.HookPlacement{ProfileID: store.DefaultProfileID},
		Event:         hookspkg.HookTerminalInputProvided,
		Mode:          hookspkg.HookModeAsync,
		ExecutorKind:  hookspkg.HookExecutorNative,
	}
	hooks := hookspkg.NewHooks(
		hookspkg.WithNativeDeclarations([]hookspkg.HookDecl{decl}),
		hookspkg.WithExecutorResolver(func(hookspkg.HookDecl) (hookspkg.Executor, error) {
			return hookspkg.NewNativeExecutor(
				func(_ context.Context, _ hookspkg.RegisteredHook, payload []byte) ([]byte, error) {
					seen <- bytes.Clone(payload)
					return []byte("{}"), nil
				},
			), nil
		}),
	)
	t.Cleanup(hooks.Close)
	if err := hooks.Rebuild(t.Context()); err != nil {
		t.Fatal(err)
	}
	attachTerminalHookBridge(m, hooks, logger)
	return seen
}

// UT-006. A source session can have the same ID as a target session.
func TestRemoteSessionAnswers(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, ceiling, decision, want string }{
		{"deny both answers", "none", "allow-always", ""},
		{"deny a missing ceiling", "", "allow-always", ""},
		{"deny an unknown ceiling", "invalid", "allow-always", ""},
		{"narrow persistent approval", "once", "allow-always", "allow-once"},
		{"narrow persistent refusal", "once", "reject-always", "reject-once"},
		{"keep one-time approval", "once", "allow-once", "allow-once"},
		{"keep persistent approval", "any", "allow-always", "allow-always"},
	} {
		t.Run("Should "+tc.name, func(t *testing.T) {
			t.Parallel()
			scope := toolspkg.Scope{Operator: true, RemoteCaller: &toolspkg.RemoteCaller{
				SessionID: "same", ComputerID: "a", Ceiling: toolspkg.CallerCeiling{Approvals: tc.ceiling},
			}}
			sessions := nativeTestSessionManager("ws")
			approved, answered := false, false
			const resolver = "agent_session:cmp:a/same"
			sessions.ApproveFn = func(ctx context.Context, id string, req acp.ApproveRequest) (session.ApprovalResult, error) {
				approved = true
				if id != "same" || req.Decision != tc.want || req.ResolvedBy != resolver ||
					session.ResolvedByFromContext(ctx, "") != resolver {
					t.Fatalf("target=%q approval=%+v", id, req)
				}
				return session.ApprovalResult{Outcome: "applied", Decision: req.Decision}, nil
			}
			broker := nativeOrchestrationClarifyBroker{
				answerFn: func(ctx context.Context, target toolspkg.Scope, _ string, _ toolspkg.ClarifyAnswerRequest) (toolspkg.ClarifyAnswerResult, error) {
					answered = true
					if target.HumanOperator() || target.SessionID != "same" ||
						session.ResolvedByFromContext(ctx, "") != resolver {
						t.Fatalf("answer scope=%+v", target)
					}
					return toolspkg.ClarifyAnswerResult{Outcome: "answered"}, nil
				},
			}
			n := daemonNativeTools{
				deps: &daemonNativeToolsDeps{
					Sessions: sessions,
					Clarify:  func() toolspkg.ClarifyBroker { return broker },
				},
			}
			_, approveErr := n.sessionApprove(t.Context(), scope, toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSessionApprove,
				Input:  []byte(fmt.Sprintf(`{"session_id":"same","request_id":"p","decision":%q}`, tc.decision)),
			})
			_, answerErr := n.sessionClarifyAnswer(t.Context(), scope, toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSessionClarifyAnswer,
				Input:  []byte(`{"session_id":"same","request_id":"q","text":"answer"}`),
			})
			if tc.want == "" {
				if approved || answered || !errors.Is(approveErr, session.ErrApprovalOutsideLineage) ||
					!errors.Is(answerErr, session.ErrApprovalOutsideLineage) {
					t.Fatalf(
						"denied calls: approved=%v answered=%v errors=%v/%v",
						approved,
						answered,
						approveErr,
						answerErr,
					)
				}
			} else if !approved || !answered || approveErr != nil || answerErr != nil {
				t.Fatalf(
					"allowed calls: approved=%v answered=%v errors=%v/%v",
					approved,
					answered,
					approveErr,
					answerErr,
				)
			}
		})
	}
}

func TestRemotePersonDecisions(t *testing.T) {
	t.Parallel()
	for _, person := range []bool{false, true} {
		t.Run(fmt.Sprintf("Should reserve human decisions for a person (person=%t)", person), func(t *testing.T) {
			t.Parallel()
			scope := toolspkg.Scope{Operator: true, ProfileID: "profile"}
			if !person {
				scope.RemoteCaller = &toolspkg.RemoteCaller{
					DeviceID:  "a",
					SessionID: "source",
					Ceiling:   toolspkg.CallerCeiling{Level: "approve-all"},
				}
			}
			n := daemonNativeTools{deps: &daemonNativeToolsDeps{}}
			ctx := t.Context()
			if !person {
				_, err := n.mcpAllow(ctx, scope, toolspkg.CallRequest{ToolID: toolspkg.ToolIDMCPAllow})
				if !errors.Is(err, toolspkg.ErrToolDenied) {
					t.Fatalf("remote MCP approval: %v", err)
				}
			}
			if releaseToolOperator(ctx, scope) != person || nativeHumanOperator(scope) != person {
				t.Fatal("incorrect grant or checkout authority")
			}
			for _, err := range []error{
				checkNativeRecoveryAccess(ctx, scope, toolspkg.ToolIDSessionCheckpointsRecover),
				requireOperatorTakeOver(scope, &session.Info{Type: session.SessionTypeSpawned}),
				authorizeNativeSubagentChildMutation(scope, toolspkg.ToolIDSessionStop, &session.Info{Lineage: &store.SessionLineage{SpawnRole: store.SubagentSpawnRole}}),
				n.authorizeGrantMutation(ctx, scope, toolspkg.ToolIDToolApprovalsSet),
				n.authorizeGrantMutation(ctx, scope, toolspkg.ToolIDToolApprovalsRevoke),
			} {
				if (err == nil) != person {
					t.Fatalf("unexpected authority decision: %v", err)
				}
			}
			for _, input := range []agentCreateInput{
				{WorkspaceAccess: workspaceaccess.Unrestricted},
				{SessionApproval: "workspace"},
				{PermissionRules: []contract.AgentPermissionRulePayload{}},
			} {
				if _, err := n.agentCreateRequest(toolspkg.ToolIDAgentCreate, scope, input); (err == nil) != person {
					t.Fatalf("agent creation input=%+v err=%v", input, err)
				}
			}
			actor, err := n.nativeInstanceActor(ctx, scope)
			if err != nil || actor.Operator != person {
				t.Fatalf("actor=%+v err=%v", actor, err)
			}
			api := &core.AgentInstanceAPI{}
			n.deps.AgentInstances = func() *core.AgentInstanceAPI { return api }
			if (n.seenInstances(scope) != nil) != person {
				t.Fatal("incorrect authority to mark instances seen")
			}
			for _, action := range []string{"away", "mark_seen", nativeInstanceActionClearMain, nativeInstanceActionSkillAutoApprove} {
				err = n.authorizeNativeInstanceAction(
					ctx,
					api,
					scope,
					actor,
					agentinstance.Instance{ProfileID: "profile"},
					nativeInstanceInput{Enabled: new(true)},
					action,
				)
				if (err == nil) != person {
					t.Fatalf("action=%s err=%v", action, err)
				}
			}
			browserActor, err := n.browserActor(ctx, scope, toolspkg.CallRequest{})
			if err != nil || browserActor.IsOperator != person || (browserActor.Kind == browser.ActorHuman) != person {
				t.Fatalf("browser actor=%+v err=%v", browserActor, err)
			}
		})
	}
}

func TestInstanceControlByAgent(t *testing.T) {
	t.Parallel()
	for _, remote := range []bool{false, true} {
		t.Run(fmt.Sprintf("Should control ordinary instances at Full access (remote=%t)", remote), func(t *testing.T) {
			t.Parallel()
			sessions := nativeTestSessionManager("ws")
			sessions.StatusFn = func(_ context.Context, id string) (*session.Info, error) {
				if remote {
					t.Fatalf("foreign actor lookup: %s", id)
				}
				return &session.Info{ID: id, EffectivePermissions: "approve-all"}, nil
			}
			n := daemonNativeTools{deps: &daemonNativeToolsDeps{Sessions: sessions}}
			scope := toolspkg.Scope{SessionID: "source"}
			if remote {
				scope = toolspkg.Scope{
					Operator: true,
					RemoteCaller: &toolspkg.RemoteCaller{
						DeviceID:  "a",
						SessionID: "source",
						Ceiling:   toolspkg.CallerCeiling{Level: "approve-all"},
					},
				}
			}
			actor, err := n.nativeInstanceActor(t.Context(), scope)
			if err != nil || actor.Operator || !actor.InstanceControl ||
				(actor.Kind == workspaceaccess.ActorRemoteAgent) != remote {
				t.Fatalf("actor=%+v err=%v", actor, err)
			}
			authority := agentinstance.Authority{}
			target := agentinstance.Instance{ID: "another", State: "paused", PauseReason: "agent"}
			for _, verb := range []string{
				"list", "reports", "occurrence", "pause", "resume", "unarchive", "archive", "ensure_main",
				"check", "check_dry_run", "checks_on", "checks_off", "skill_auto_approve_off",
			} {
				if err := authority.Authorize(t.Context(), actor, target, verb); err != nil {
					t.Fatalf("%s: %v", verb, err)
				}
			}
			for _, reason := range []string{"manual", "fatigue", "daily_budget", "daily_budget_recovery", "unknown"} {
				target.PauseReason = reason
				for _, verb := range []string{"resume", "unarchive"} {
					if err := authority.Authorize(
						t.Context(),
						actor,
						target,
						verb,
					); !errors.Is(
						err,
						agentinstance.ErrForbidden,
					) {
						t.Fatalf("%s %s: %v", verb, reason, err)
					}
					if err := authority.Authorize(
						t.Context(),
						workspaceaccess.ActorRef{Kind: workspaceaccess.ActorHuman, Operator: true},
						target,
						verb,
					); err != nil {
						t.Fatalf("person %s %s: %v", verb, reason, err)
					}
				}
			}
		})
	}
	t.Run("Should require unrestricted access for a remote deny-all session", func(t *testing.T) {
		t.Parallel()
		n := daemonNativeTools{deps: &daemonNativeToolsDeps{}}
		scope := toolspkg.Scope{Operator: true, RemoteCaller: &toolspkg.RemoteCaller{
			SessionID: "source", DeviceID: "a", Ceiling: toolspkg.CallerCeiling{Level: "deny-all"},
		}}
		if _, err := n.nativeInstanceActor(t.Context(), scope); !errors.Is(err, agentinstance.ErrForbidden) {
			t.Fatalf("missing grant: %v", err)
		}
		scope.RemoteCaller.Ceiling.WorkspaceAccess = workspaceaccess.Unrestricted
		if actor, err := n.nativeInstanceActor(
			t.Context(),
			scope,
		); err != nil || !actor.InstanceControl ||
			actor.Operator {
			t.Fatalf("granted actor=%+v err=%v", actor, err)
		}
	})
	t.Run("Should limit remote creation by depth and the source ceiling", func(t *testing.T) {
		t.Parallel()
		list := []string{"shared", "source"}
		scope := toolspkg.Scope{
			Operator: true,
			RemoteCaller: &toolspkg.RemoteCaller{
				ComputerID: "a",
				SessionID:  "source",
				Ceiling:    toolspkg.CallerCeiling{Level: "approve-reads", Tools: &list},
			},
		}
		n := daemonNativeTools{deps: &daemonNativeToolsDeps{}}
		actor, err := n.nativeInstanceActor(t.Context(), scope)
		if err != nil {
			t.Fatal(err)
		}
		inputs := &instanceAdmissionInputs{
			definition: instanceDefinition{
				Kind:  "always_on",
				Grant: workspaceaccess.Unrestricted,
				Policy: store.SessionPermissionPolicy{
					ToolsMode: store.PermissionList, Tools: []string{"shared", "target"},
				},
			},
		}
		admission := instanceAdmission{definitions: inputs, reach: inputs}
		req := agentinstance.CreateRequest{Actor: actor, Agent: "other", Profile: "profile"}
		instance, err := admission.ResolveCreate(session.WithToolActor(t.Context(), scope), req)
		if err != nil {
			t.Fatal(err)
		}
		var policy store.SessionPermissionPolicy
		if err := json.Unmarshal([]byte(instance.PermissionCeiling), &policy); err != nil {
			t.Fatal(err)
		}
		if instance.CreatedByKind != "remote_agent" || instance.CreatedByID != "cmp:a/source" || instance.Depth != 1 ||
			instance.GrantCeiling != "" ||
			actor.Level != "approve-reads" ||
			policy.ToolsMode != store.PermissionList ||
			!slices.Equal(policy.Tools, []string{"shared"}) {
			t.Fatalf("instance=%+v policy=%+v", instance, policy)
		}
		scope.RemoteCaller.Ceiling.InstanceDepth = 1
		if _, err := admission.ResolveCreate(
			session.WithToolActor(t.Context(), scope),
			req,
		); !errors.Is(
			err,
			agentinstance.ErrDepth,
		) {
			t.Fatalf("second generation: %v", err)
		}
	})
}

// UT-006. An agent can resume its pause. The transaction checks the current reason again.
func TestInstancePauseCommitAuthority(t *testing.T) {
	t.Parallel()
	for _, reason := range []string{
		"agent", "definition_missing", "definition_not_always_on", "manual", "fatigue", "unattended",
		"daily_budget", "daily_budget_recovery", "agent then manual", "manual then agent",
	} {
		t.Run("Should enforce the pause reason at commit for "+reason, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			db := openDaemonTestGlobalDB(t)
			repo := db.Instances()
			instance, _, err := repo.AdmitCreate(ctx, agentinstance.Instance{
				ProfileID: store.DefaultProfileID, AgentName: "coder", CreatedByKind: "human", PermissionCeiling: "{}",
			}, 10)
			if err != nil {
				t.Fatal(err)
			}
			_, err = db.RegisterInstanceSession(ctx, &store.SessionInfo{
				ID:            "main",
				ProfileID:     store.DefaultProfileID,
				AgentName:     "coder",
				State:         "active",
				RuntimeStatus: store.SessionRuntimeUnbound,
				SessionType:   "user",
			}, instance.ID, nil)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = repo.BindMain(ctx, instance.ID, "main"); err != nil {
				t.Fatal(err)
			}
			if first, second, pair := strings.Cut(reason, " then "); pair {
				if _, err := repo.Pause(ctx, instance.ID, first); err != nil {
					t.Fatal(err)
				}
				result, err := repo.Pause(ctx, instance.ID, second)
				if err != nil || result.PauseReason != "manual" || result.Changed != (second == "manual") {
					t.Fatalf("pause %s: result=%+v err=%v", reason, result, err)
				}
				if _, err := repo.Resume(ctx, instance.ID, 10, false); !errors.Is(err, agentinstance.ErrForbidden) {
					t.Fatalf("agent resumed a manual pause: %v", err)
				}
				return
			}
			if reason == "agent" {
				admission := &instanceAdmission{
					definitions: &instanceAdmissionInputs{
						definition: instanceDefinition{Kind: compozyconfig.AgentKindAlwaysOn},
					},
				}
				service, err := agentinstance.NewService(
					agentinstance.WithStore(repo), agentinstance.WithAdmission(admission),
					agentinstance.WithActiveLimit(10), agentinstance.WithMainSessions(instanceMainSessions{}),
				)
				if err != nil {
					t.Fatal(err)
				}
				api := &core.AgentInstanceAPI{Store: repo, Service: service}
				n := daemonNativeTools{
					deps: &daemonNativeToolsDeps{AgentInstances: func() *core.AgentInstanceAPI { return api }},
				}
				scope := toolspkg.Scope{
					Operator: true, ProfileID: store.DefaultProfileID,
					RemoteCaller: &toolspkg.RemoteCaller{
						ComputerID: "c", SessionID: "main", Ceiling: toolspkg.CallerCeiling{Level: "approve-reads"},
					},
				}
				for _, id := range []toolspkg.ToolID{toolspkg.ToolIDAgentInstancePause, toolspkg.ToolIDAgentInstanceResume} {
					_, err := n.agentInstanceCall(
						ctx,
						scope,
						toolspkg.CallRequest{ToolID: id, Input: []byte(fmt.Sprintf(`{"id":%q}`, instance.ID))},
					)
					if err != nil {
						t.Fatalf("%s: %v", id, err)
					}
					got, err := repo.Get(ctx, instance.ID)
					if err != nil {
						t.Fatal(err)
					}
					if id == toolspkg.ToolIDAgentInstancePause &&
						(got.State != "paused" || got.PauseReason != "agent") ||
						id == toolspkg.ToolIDAgentInstanceResume && got.State != "active" {
						t.Fatalf("%s: %+v", id, got)
					}
				}
				return
			}
			if _, err := repo.Pause(ctx, instance.ID, reason); err != nil {
				t.Fatal(err)
			}
			got, err := repo.Resume(ctx, instance.ID, 10, false)
			if reason == "definition_missing" || reason == "definition_not_always_on" {
				if err != nil || got.State != "active" {
					t.Fatalf("ordinary resume=%+v %v", got, err)
				}
				return
			}
			if !errors.Is(err, agentinstance.ErrForbidden) {
				t.Fatalf("protected resume: %v", err)
			}
			if err := db.UpdateSessionState(ctx, store.SessionStateUpdate{
				ID: "main", State: string(session.StateStopped),
			}); err != nil {
				t.Fatal(err)
			}
			if _, err := repo.Archive(ctx, instance.ID); err != nil {
				t.Fatal(err)
			}
			if _, err := repo.Unarchive(ctx, instance.ID, 10, false); !errors.Is(err, agentinstance.ErrForbidden) {
				t.Fatalf("protected unarchive: %v", err)
			}
		})
	}
}

func TestInstanceReachBeforeOwnership(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, profile, workspace string
		allowed                  bool
		want                     error
	}{
		{"keep ownership at home", "home", "one", true, agentinstance.ErrForbidden},
		{"refuse a closed workspace", "home", "two", false, agentinstance.ErrWorkspaceAccessDenied},
		{"control an open workspace", "home", "two", true, nil},
		{"control an open profile", "other", "one", true, nil},
	} {
		t.Run("Should "+tc.name, func(t *testing.T) {
			t.Parallel()
			policy := &recordingNativeWorkspaceAccessPolicy{decision: workspaceaccess.Decision{Allowed: tc.allowed}}
			n := daemonNativeTools{deps: &daemonNativeToolsDeps{WorkspaceAccess: policy}}
			actor := workspaceaccess.ActorRef{
				SessionID:   "caller",
				Kind:        workspaceaccess.ActorAgentSession,
				ProfileID:   "home",
				WorkspaceID: "one",
				Level:       "approve-reads",
			}
			target := agentinstance.Instance{ID: "other", ProfileID: tc.profile, WorkspaceID: tc.workspace}
			err := n.authorizeNativeInstanceAction(
				t.Context(),
				&core.AgentInstanceAPI{},
				toolspkg.Scope{SessionID: "caller", ProfileID: tc.profile},
				actor,
				target,
				nativeInstanceInput{},
				"pause",
			)
			if !errors.Is(err, tc.want) || policy.calls != 1 {
				t.Fatalf("access calls=%d err=%v want=%v", policy.calls, err, tc.want)
			}
		})
	}
}

type messageCatalogManager struct {
	*apitest.StubSessionManager
	receipt   store.SessionMessageReceipt
	workspace string
}

func (m *messageCatalogManager) ListSessionMessageReceipts(
	_ context.Context,
	q store.SessionMessageReceiptQuery,
) ([]store.SessionMessageReceipt, error) {
	validScope := q.AllWorkspaces && m.workspace == ""
	if m.workspace != "" {
		validScope = !q.AllWorkspaces && slices.Equal(q.WorkspaceIDs, []string{m.workspace})
	}
	if !validScope || q.Scope.ProfileID != store.DefaultProfileID || q.Limit != 2 || q.Since.IsZero() {
		return nil, fmt.Errorf("unexpected message query %+v", q)
	}
	return []store.SessionMessageReceipt{m.receipt}, nil
}

// IT-012 shares the native session transport harness.
func TestSessionMessageTransportParity(t *testing.T) {
	t.Parallel()
	manager := &messageCatalogManager{
		StubSessionManager: nativeTestSessionManager("ws-target"),
		receipt: store.SessionMessageReceipt{
			Seq:                 1,
			ItemID:              store.SessionMessageReceiptID("msg:target:original"),
			Kind:                "file",
			CreatedAt:           time.Now().UTC(),
			ReceiverSessionID:   "target",
			ReceiverWorkspaceID: "ws-target",
			SenderKind:          "computer",
			SenderComputerID:    "cmp_other",
			SenderSessionID:     "source",
			SenderKey:           "dev_secret",
		},
	}
	ws := nativeTestWorkspaceServiceWithRoot(t, t.TempDir())
	registry := newDaemonNativeRegistry(
		t,
		&daemonNativeToolsDeps{
			Sessions:   manager,
			Workspaces: ws,
			Config:     compozyconfig.DefaultWithHome(compozyconfig.HomePaths{}),
		},
		toolspkg.DefaultPolicyInputs(),
	)
	result, err := registry.Call(
		t.Context(),
		toolspkg.Scope{Operator: true},
		toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDSessionMessages,
			Input:  json.RawMessage(`{"scope":"all","limit":1}`),
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	var want contract.SessionMessagesResponse
	if err := json.Unmarshal(
		result.Structured,
		&want,
	); err != nil || len(want.Messages) != 1 || want.Messages[0].ID != manager.receipt.ItemID || want.Messages[0].From.SessionID != "source" ||
		bytes.Contains(result.Structured, []byte("dev_secret")) {
		t.Fatalf("native messages = %s, %v", result.Structured, err)
	}
	for _, handler := range sideLifecycleRouters(t, manager, ws) {
		res := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(
			t.Context(),
			http.MethodGet,
			contract.SessionMessagesPath+"?all_workspaces=true&limit=1",
			nil,
		)
		req.Host = "127.0.0.1:2123"
		handler.ServeHTTP(res, req)
		var got contract.SessionMessagesResponse
		if err := json.Unmarshal(
			res.Body.Bytes(),
			&got,
		); err != nil || res.Code != 200 || !reflect.DeepEqual(got, want) ||
			strings.Contains(res.Body.String(), "dev_secret") {
			t.Fatalf("messages = %d %s, %v", res.Code, res.Body, err)
		}
	}
}

type replyDispatchFixture struct {
	*apitest.StubSessionManager
	*agentLinkFixture
	outcome  string
	sequence []string
}

func (f *replyDispatchFixture) BeginRemoteReply(
	_ context.Context,
	route remoteproto.ReplyRoute,
	sender, address, message string,
	hop int,
) (string, error) {
	profile := store.DefaultProfileID
	if f.outcome == "named profile" {
		profile = "profile-2"
	}
	if route.Computer != f.ID() || route.SentAs != remoteproto.ReplyIdentityComputer || sender != "sender" ||
		address != "agent:"+profile+"/workspace/coder" || message != "original" || hop != 4 {
		return "", errors.New("unexpected reply collector identity")
	}
	f.sequence = append(f.sequence, "begin")
	return "request", nil
}

func (f *replyDispatchFixture) BindRemoteReply(_ context.Context, request, watch, target string) error {
	f.sequence = append(f.sequence, "bind "+request+" "+watch+" "+target)
	return nil
}
func (f *replyDispatchFixture) FailRemoteReply(_ context.Context, request string, hop int) error {
	if hop != 4 {
		return errors.New("unexpected refused hop")
	}
	f.sequence = append(f.sequence, "fail "+request)
	return nil
}
func (f *replyDispatchFixture) LostRemoteReply() { f.sequence = append(f.sequence, "lost") }

func (f *replyDispatchFixture) RoundTrip(req *http.Request, wait computers.WaitClass) (*http.Response, error) {
	if req.Method == http.MethodGet && req.URL.Path == "/api/profiles" && wait == computers.WaitQuick {
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`[{"name":"team","id":"profile-2"}]`)),
		}, nil
	}
	f.sequence = append(f.sequence, "send")
	var body contract.ToolInvokeRequest
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		return nil, err
	}
	if wait != computers.WaitPatient || body.RemoteCaller == nil || body.RemoteCaller.ReplyRequestID != "request" ||
		body.RemoteCaller.Hop != 3 || body.ComputerProof != "signed" {
		return nil, errors.New("missing signed collector identity")
	}
	status := http.StatusOK
	data := `{"tool_id":"compozy__session_prompt","result":{"structured":{"prompt":{"reply_watch":{"id":"watch"},"target_session_id":"main"}}}}`
	switch f.outcome {
	case "named profile":
		if !strings.Contains(string(body.Input), `"profile":"profile-2"`) {
			return nil, errors.New("profile was not bound to its ID")
		}
	case "refusal":
		status, data = http.StatusForbidden, `{"code":"denied","error":"refused"}`
	case "lost":
		return nil, io.ErrUnexpectedEOF
	case "lost receipt":
		data = `{"tool_id":"compozy__session_prompt","result":{}}`
	case "nested error":
		status, data = http.StatusConflict, `{"error":{"code":"remote_caller_stale","message":"handler failed"}}`
	case "hop refusal":
		status = http.StatusConflict
		data = `{"error":{"code":"message_hop_limit","message":"Message chain limit reached (3 hops). Ask the operator to continue."}}`
	}
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(data))}, nil
}

func TestDispatchRemoteReply(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		outcome, want string
		failure       bool
	}{
		{"admission", "bind request watch main", false},
		{"named profile", "bind request watch main", false},
		{"refusal", "fail request", true},
		{"nested error", "fail request", true},
		{"hop refusal", "fail request", true},
		{"lost", "lost", true},
		{"lost receipt", "lost", false},
	} {
		t.Run("Should settle one send after "+tc.outcome+" [UT-010]", func(t *testing.T) {
			t.Parallel()
			link := &replyDispatchFixture{
				StubSessionManager: &apitest.StubSessionManager{},
				agentLinkFixture:   &agentLinkFixture{current: true},
				outcome:            tc.outcome,
			}
			call := &nativeComputerCall{
				source: &nativeComputerForwarder{signer: link, sessions: link},
				link:   link,
				name:   "Studio",
				reach: remoteproto.AgentReach{
					Nonce: "nonce",
				},
				caller: &remoteproto.RemoteCaller{SessionID: "sender", ProfileID: "profile", Hop: 3,
					Ceiling: remoteproto.CallerCeiling{Level: "approve-all", Approvals: "any"}},
			}
			input := `{"agent":"coder","workspace":"workspace","message":"hello","message_id":"original","idempotency_key":"key","notify_on_complete":true}`
			if tc.outcome == "named profile" {
				input = `{"profile":"team",` + input[1:]
			}
			result, err := call.Send(
				t.Context(),
				toolspkg.CallRequest{ToolID: toolspkg.ToolIDSessionPrompt, Input: json.RawMessage(input)},
			)
			if (err != nil) != tc.failure || !slices.Equal(link.sequence, []string{"begin", "send", tc.want}) ||
				len(link.requests) != 1 {
				t.Fatalf("sequence=%v signatures=%d err=%v", link.sequence, len(link.requests), err)
			}
			if tc.outcome == "hop refusal" {
				requireToolCode(t, err, toolspkg.ErrorCodeSessionMessageHopLimit)
				status := core.StatusForToolError(err)
				payload := core.ToolErrorResponseForError(err, status, false)
				if status != http.StatusConflict || !strings.Contains(payload.Error.Message, "(3 hops)") {
					t.Fatalf("remote refusal = %d, %+v", status, payload.Error)
				}
			}
			if tc.outcome != "admission" {
				return
			}
			// The call holds only a selector. The result keeps the computer that got the message.
			var receipt struct {
				Prompt struct {
					ComputerID   string `json:"target_computer_id"`
					ComputerName string `json:"target_computer_name"`
					SessionID    string `json:"target_session_id"`
				} `json:"prompt"`
			}
			if err := json.Unmarshal(result.Structured, &receipt); err != nil {
				t.Fatal(err)
			}
			if receipt.Prompt.ComputerID != string(link.ID()) || receipt.Prompt.ComputerName != "Studio" ||
				receipt.Prompt.SessionID != "main" {
				t.Fatalf("receipt = %+v, want the computer that got the message", receipt.Prompt)
			}
		})
	}
}

type monitorLinkFixture struct {
	*agentLinkFixture
	replaced bool
}

func (l *monitorLinkFixture) RoundTrip(req *http.Request, wait computers.WaitClass) (*http.Response, error) {
	l.waits = append(l.waits, wait)
	if req.URL.Path != "/api/remote/monitors/sessions" || req.Method != http.MethodPost {
		return nil, errors.New("unexpected request")
	}
	if l.replaced {
		l.current = false
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Body:       io.NopCloser(strings.NewReader(`{"worker":{"state":"running"}}`)),
	}, nil
}

type monitorApprovalFixture struct {
	*nativeComputerCall
	onQuestion func()
}

func (f monitorApprovalFixture) ResolveComputer(
	context.Context,
	toolspkg.Scope,
	toolspkg.Descriptor,
	toolspkg.CallRequest,
) (remoteproto.ComputerID, error) {
	return f.link.ID(), nil
}

func (f monitorApprovalFixture) PrepareComputer(
	ctx context.Context,
	_ toolspkg.Scope,
	d toolspkg.Descriptor,
	_ toolspkg.CallRequest,
) (toolspkg.ComputerCall, error) {
	f.descriptor = d
	var err error
	f.caller, f.owner, err = f.identity(ctx)
	return f, err
}

func (f monitorApprovalFixture) Authorize(context.Context, toolspkg.CallRequest) error {
	f.onQuestion()
	return nil
}

func TestNativeRemoteMonitorAdmission(t *testing.T) {
	for _, change := range []string{"none", "level", "link", "during read"} {
		t.Run(
			"Should bind monitor admission to the approved level and link with change "+change+" [UT-012]",
			func(t *testing.T) {
				t.Parallel()
				info := &session.Info{
					ID:                   "sess-1",
					State:                session.StateActive,
					WorkspaceID:          "",
					ProfileID:            store.DefaultProfileID,
					AgentName:            "coder",
					EffectivePermissions: "approve-all",
				}
				link := &monitorLinkFixture{
					agentLinkFixture: &agentLinkFixture{current: true},
					replaced:         change == "during read",
				}
				call := newComputerCallFixture(info, link.agentLinkFixture)
				call.link = link
				asked := false
				forwarder := monitorApprovalFixture{call, func() {
					asked = true
					switch change {
					case "level":
						info.EffectivePermissions = "approve-reads"
					case "link":
						link.current = false
					}
				}}
				service, err := monitorpkg.NewService(
					t.Context(),
					nil,
					retryMonitorWaker{},
					monitorpkg.WithRemoteReader(
						remoteMonitorReader{registry: func() *computers.Registry { return nil }},
					),
				)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() {
					if err := service.Shutdown(context.Background()); err != nil {
						t.Error(err)
					}
				})
				registry := newDaemonNativeRegistryWithPolicyResolverAndWorkspaceAccess(t, &daemonNativeToolsDeps{
					Sessions:   nativeTestSessionManager(""),
					Workspaces: &nativeUserWorkspaceService{},
					Monitors:   func() *monitorpkg.Service { return service },
				}, toolspkg.NewStaticPolicyInputResolver(nativeApproveAllPolicyInputs()), nil, toolspkg.WithComputerForwarder(forwarder))
				_, err = registry.Call(
					t.Context(),
					call.scope,
					toolspkg.CallRequest{
						ToolID: toolspkg.ToolIDMonitorCreate,
						Input: json.RawMessage(
							`{"computer":"studio","kind":"session","description":"wait","target_session_ids":["worker"]}`,
						),
					},
				)
				watches := service.List(info.ID)
				if !asked {
					t.Fatalf("missing reach decision: %v", err)
				}
				if change == "none" {
					if err != nil || len(watches) != 1 || watches[0].ComputerID != string(link.ID()) ||
						!slices.Equal(link.waits, []computers.WaitClass{computers.WaitQuick}) {
						t.Fatalf("watches=%+v waits=%v err=%v", watches, link.waits, err)
					}
					return
				}
				if err == nil || len(watches) != 0 || (change != "during read" && len(link.waits) != 0) {
					t.Fatalf("watches=%+v waits=%v err=%v", watches, link.waits, err)
				}
				if change == "level" {
					requireToolCode(t, err, toolspkg.ErrorCodeForwardDenied)
				} else {
					requireToolCode(t, err, "computer_connection_changed")
				}
			},
		)
	}
}

type nativeAppBlockingDriver struct {
	started chan struct{}
	stopped chan struct{}
}

func (d *nativeAppBlockingDriver) Exchange(ctx context.Context, cmd nativeapps.Command) (nativeapps.Result, error) {
	if cmd.Op == "status" {
		return nativeapps.Result{Status: &nativeapps.Status{State: "ready"}}, nil
	}
	close(d.started)
	select {
	case <-ctx.Done():
		return nativeapps.Result{}, ctx.Err()
	case <-d.stopped:
		return nativeapps.Result{}, context.Canceled
	}
}
func (d *nativeAppBlockingDriver) Stop() {
	select {
	case <-d.stopped:
	default:
		close(d.stopped)
	}
}

// IT-026. Neither an approval nor another agent's grant expands the active session's authority.
func TestNativeAppPermissions(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), store.GlobalDatabaseName)
	db, err := openDaemonTestGlobalDBAtPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(ctx); err != nil {
			t.Error(err)
		}
	}()
	cfg := func() nativeapps.Config {
		return nativeapps.Config{Enabled: true, OperatorQuiet: time.Second, ActionTimeout: 5 * time.Second}
	}
	svc := nativeapps.New(db, "darwin", cfg, nil)
	router := gin.New()
	handlers := &core.BaseHandlers{NativeApps: svc}
	core.RegisterNativeAppRoutes(router, handlers, true)
	for _, identity := range []string{agentidentity.HeaderSessionID, agentidentity.HeaderAgent,
		agentidentity.HeaderShellSession, "app", "remote"} {
		for _, method := range []string{http.MethodPut, http.MethodDelete, http.MethodPost} {
			path := "/native-apps/grants"
			if method == http.MethodPost {
				path = "/native-apps/stop"
			}
			req := httptest.NewRequestWithContext(ctx, method, path, nil)
			switch identity {
			case "app":
				req = req.WithContext(core.ContextWithAppToken(ctx, apptoken.Token{ID: "app"}))
			case "remote":
				req = req.WithContext(
					session.WithToolActor(ctx, toolspkg.Scope{RemoteCaller: &toolspkg.RemoteCaller{}}),
				)
			default:
				req.Header.Set(identity, "agent")
			}
			reply := httptest.NewRecorder()
			router.ServeHTTP(reply, req)
			if reply.Code != http.StatusForbidden {
				t.Fatalf("%s with %s returned %d", method, identity, reply.Code)
			}
		}
	}
	const ws = "ws-1"
	if err := db.InsertWorkspace(ctx, workspacepkg.Workspace{ID: ws, Name: "site", RootDir: t.TempDir(),
		CreatedAt: time.Now(), UpdatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	operator := nativeapps.Scope{ProfileID: store.DefaultProfileID, WorkspaceID: ws, AgentName: "coder", Operator: true}
	app := nativeapps.App{AppID: "com.apple.TextEdit", Access: "control"}
	agent := operator
	agent.Operator = false
	agent.SessionID = "sess-1"
	if err := db.RegisterSession(ctx, &store.SessionInfo{
		ID: agent.SessionID, ProfileID: agent.ProfileID, WorkspaceID: ws,
		AgentName: agent.AgentName, State: "active", RuntimeStatus: store.SessionRuntimeUnbound,
	}); err != nil {
		t.Fatal(err)
	}
	if err := svc.Change(ctx, agent, app, false); err == nil {
		t.Fatal("agent granted itself access")
	}
	for _, id := range []string{"com.apple.Terminal", "com.apple.Safari", "com.1password.1password",
		"com.apple.systempreferences", "COM.COMPOZY.OS", "com.googlecode.iterm2", "com.bitwarden.desktop",
		"com.apple.ScriptEditor2", "com.apple.Automator", "com.apple.shortcuts", "com.kagi.kagimacOS",
		"ai.perplexity.comet", "com.operasoftware.OperaGX"} {
		if err := svc.Change(ctx, operator, nativeapps.App{AppID: id, Access: "read"}, false); err == nil {
			t.Fatalf("permitted %s", id)
		}
	}
	sessions := nativeTestSessionManager(ws)
	sessions.ActivePromptRunFn = func(context.Context, string) (session.PromptRunIdentity, error) {
		return session.PromptRunIdentity{
			SessionID:   agent.SessionID,
			ProfileID:   agent.ProfileID,
			WorkspaceID: ws,
			RunID:       "run",
			Generation:  1,
		}, nil
	}
	deps := &daemonNativeToolsDeps{NativeApps: svc, Sessions: sessions, Workspaces: nativeTestWorkspaceService(t)}
	for _, raw := range []string{
		`{"app_id":"com.apple.TextEdit","element_id":"e","text":"é😀","action":"type_text"}`,
		`{"app_id":"com.apple.TextEdit","key":"return","action":"press_key"}`,
		`{"app_id":"com.apple.TextEdit","menu":["File","Save"],"action":"menu"}`,
	} {
		call := toolspkg.CallRequest{ToolID: toolspkg.ToolIDNativeAppAct, Input: json.RawMessage(raw)}
		review, err := call.ReviewInput()
		if err != nil || bytes.Contains(review, []byte("é😀")) ||
			!bytes.Contains(review, []byte("com.apple.TextEdit")) ||
			strings.Contains(raw, "type_text") &&
				(!bytes.Contains(review, []byte(`"character_count":2`)) || !bytes.Contains(review, []byte(`"element_id":"e"`))) ||
			strings.Contains(raw, "return") && !bytes.Contains(review, []byte("return")) ||
			strings.Contains(raw, "Save") && !bytes.Contains(review, []byte("Save")) {
			t.Fatal("wrong approval payload")
		}
		if hook := string(
			nativeHookInput(call),
		); strings.Contains(hook, "é😀") || strings.Contains(hook, "return") ||
			strings.Contains(hook, "Save") {
			t.Fatal("private hook input")
		}
	}
	registry := newDaemonNativeRegistry(t, deps, nativeApproveAllPolicyInputs())
	scope := toolspkg.Scope{
		ProfileID:   agent.ProfileID,
		WorkspaceID: ws,
		AgentName:   agent.AgentName,
		SessionID:   agent.SessionID,
		RunID:       "run",
		Generation:  1,
	}
	call := toolspkg.CallRequest{
		ToolID: toolspkg.ToolIDNativeAppOpen,
		Input:  json.RawMessage(`{"app_id":"com.apple.TextEdit"}`),
	}
	refuse := func() {
		t.Helper()
		_, err := registry.Call(ctx, scope, call)
		requireToolCode(t, err, toolspkg.ErrorCode(nativeapps.NotAllowed))
	}
	refuse()
	remembered, err := (toolspkg.ApprovalGrantSetRequest{ToolID: call.ToolID, AgentName: agent.AgentName,
		Decision: toolspkg.ApprovalGrantAllow, Scope: toolspkg.ApprovalGrantScopeAgent}).BuildGrant(agent.ProfileID, ws)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.PutApprovalGrant(ctx, remembered); err != nil {
		t.Fatal(err)
	}
	call.ApprovalGranted = true
	refuse()
	other := operator
	other.AgentName = "other"
	if err := svc.Change(ctx, other, app, false); err != nil {
		t.Fatal(err)
	}
	refuse()
	app.Access = "read"
	if err := svc.Change(ctx, operator, app, false); err != nil {
		t.Fatal(err)
	}
	refuse()
	app.Access = "control"
	if err := svc.Change(ctx, operator, app, false); err != nil {
		t.Fatal(err)
	}
	t.Run("Should list only the permissions of the selected profile for the operator", func(t *testing.T) {
		profiles, err := profilepkg.NewManager(
			profilepkg.WithStore(db), profilepkg.WithHomePaths(apitest.NewTestHomePaths(t)),
		)
		if err != nil {
			t.Fatal(err)
		}
		separate, err := profiles.Create(ctx, profilepkg.CreateInput{
			Name: "marketing", Color: "#E8572A", Icon: "megaphone",
		})
		if err != nil {
			t.Fatal(err)
		}
		user := operator
		user.WorkspaceID = ""
		if err := svc.Change(ctx, user, app, false); err != nil {
			t.Fatal(err)
		}
		user.ProfileID = separate.ID
		if err := svc.Change(ctx, user, app, false); err != nil {
			t.Fatal(err)
		}
		reply := httptest.NewRecorder()
		router.ServeHTTP(reply, httptest.NewRequestWithContext(ctx, http.MethodGet, "/native-apps/grants", nil))
		var result nativeapps.Result
		if err := json.Unmarshal(reply.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		rows := result.Grants
		if reply.Code != http.StatusOK || len(rows) != 3 ||
			rows[0].AgentName != operator.AgentName || rows[0].WorkspaceID != "" ||
			rows[1].AgentName != operator.AgentName || rows[1].WorkspaceID != ws ||
			rows[2].AgentName != other.AgentName || rows[2].WorkspaceID != ws {
			t.Fatalf("profile permissions = %d, %+v", reply.Code, rows)
		}
		rows, err = svc.Grants(ctx, agent)
		if err != nil || len(rows) != 1 || rows[0].AgentName != agent.AgentName || rows[0].WorkspaceID != ws {
			t.Fatalf("session permissions = %+v, %v", rows, err)
		}
		if _, err := svc.Grants(
			ctx,
			nativeapps.Scope{ProfileID: agent.ProfileID, SessionID: agent.SessionID},
		); err == nil {
			t.Fatal("an unnamed agent could read the permissions of the profile")
		}
	})
	if err := db.Close(ctx); err != nil {
		t.Fatal(err)
	}
	reopened, err := openDaemonTestGlobalDBAtPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	db = reopened
	svc = nativeapps.New(db, "darwin", cfg, nil)
	handlers.NativeApps = svc
	readStatus := func() nativeapps.Status {
		t.Helper()
		reply := httptest.NewRecorder()
		router.ServeHTTP(reply, httptest.NewRequestWithContext(ctx, http.MethodGet, "/native-apps/status", nil))
		var result nativeapps.Result
		if err := json.Unmarshal(
			reply.Body.Bytes(),
			&result,
		); err != nil || reply.Code != http.StatusOK ||
			result.Status == nil {
			t.Fatalf("desktop status = %d, %v", reply.Code, err)
		}
		return *result.Status
	}
	actor, _, _, err := nativeAppRequest(ctx, svc, sessions, scope, toolspkg.CallRequest{
		ToolID: toolspkg.ToolIDNativeAppList, SessionID: scope.SessionID, RunID: scope.RunID,
		Generation: scope.Generation, Input: json.RawMessage(`{}`),
	})
	if err != nil || actor.RunID != scope.RunID {
		t.Fatalf("active run: %v", err)
	}
	driver := &nativeAppBlockingDriver{started: make(chan struct{}), stopped: make(chan struct{})}
	detach := svc.Attach(driver)
	if err := svc.Authorize(ctx, actor, "windows", nativeapps.Input{AppID: app.AppID}); err != nil {
		t.Fatal(err)
	}
	stop := httptest.NewRecorder()
	router.ServeHTTP(stop, httptest.NewRequestWithContext(ctx, http.MethodPost, "/native-apps/stop", nil))
	var result nativeapps.Result
	if err := json.Unmarshal(stop.Body.Bytes(), &result); err != nil ||
		stop.Code != http.StatusOK || result.Effect != "stopped" {
		t.Fatalf("stop = %d, %+v, %v", stop.Code, result, err)
	}
	want := nativeapps.StoppedRun{SessionID: actor.SessionID, WorkspaceID: ws, AgentName: actor.AgentName}
	if status := readStatus(); len(status.Stopped) != 1 || status.Stopped[0] != want || status.Active != nil {
		t.Fatalf("operator stop = %+v", status)
	}
	if err := svc.Authorize(
		ctx,
		actor,
		"open",
		nativeapps.Input{AppID: app.AppID},
	); nativeapps.Failure(
		err,
	).Reason != "stopped_by_person" {
		t.Fatal("Stop did not hold for this run")
	}
	detach()
	if err := db.Close(ctx); err != nil {
		t.Fatal(err)
	}
	reopened, err = openDaemonTestGlobalDBAtPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	db = reopened
	svc = nativeapps.New(db, "darwin", cfg, nil)
	handlers.NativeApps = svc
	driver = &nativeAppBlockingDriver{started: make(chan struct{}), stopped: make(chan struct{})}
	defer svc.Attach(driver)()
	if status := readStatus(); len(status.Stopped) != 1 || status.Stopped[0] != want {
		t.Fatalf("stop after restart = %+v", status)
	}
	for _, run := range []string{"restart-continuation", "monitor", "check", "automatic"} {
		agent.RunID = run
		svc.PromptRunChanged(agent.SessionID, run, true)
		err := svc.Authorize(ctx, agent, nativeapps.OpOpen, nativeapps.Input{AppID: app.AppID})
		if nativeapps.Failure(err).Reason != "stopped_by_person" {
			t.Fatalf("input after %s = %v", run, err)
		}
		svc.PromptRunChanged(agent.SessionID, run, false)
	}
	state := &bootState{nativeApps: svc, actions: &daemonActionGate{}}
	state.operatorMessage(ctx, agent.SessionID)
	agent.RunID = "new-run"
	done := make(chan error, 1)
	go func() { _, err := svc.Execute(ctx, agent, "open", nativeapps.Input{AppID: app.AppID}); done <- err }()
	select {
	case err := <-done:
		t.Fatalf("persisted permission failed: %v", err)
	case <-driver.started:
	case <-time.After(5 * time.Second):
		t.Fatal("input did not start")
	}
	status := readStatus()
	if status.Stopped == nil || len(status.Stopped) != 0 || status.Active == nil || status.Active.Waiting ||
		status.Active.SessionID != agent.SessionID || status.Active.WorkspaceID != ws ||
		status.Active.AgentName != agent.AgentName {
		t.Fatalf("operator activity = %+v", status)
	}
	if err := svc.Change(ctx, operator, app, true); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !nativeapps.Failure(err).EffectMayHaveCommitted {
		t.Fatal(err)
	}
	if err := svc.Authorize(ctx, agent, "open", nativeapps.Input{AppID: app.AppID}); err == nil {
		t.Fatal("revoked access still works")
	}
}
