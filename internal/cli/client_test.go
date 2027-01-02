package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"testing/iotest"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
	automationpkg "github.com/compozy/compozy/internal/automation"

	diagnosticcontract "github.com/compozy/compozy/internal/diagnosticcontract"
	diagnosticspkg "github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/loop/execution"
	mcppkg "github.com/compozy/compozy/internal/mcp"
	toolspkg "github.com/compozy/compozy/internal/tools"
	compozyupdate "github.com/compozy/compozy/internal/update"
	"github.com/compozy/compozy/internal/windowmanager"
)

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func testDaemonHTTPClient(t *testing.T, server *httptest.Server) *daemonClient {
	t.Helper()
	serverURL, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	transport := server.Client().Transport
	return &daemonClient{
		target: LocalClientTarget("/tmp/compozy.sock"),
		httpClient: &http.Client{Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
			request := r.Clone(r.Context())
			request.URL.Scheme, request.URL.Host = serverURL.Scheme, serverURL.Host
			return transport.RoundTrip(request)
		})},
	}
}

type responseBodyProbe struct {
	reader     io.Reader
	closeErr   error
	closeCalls atomic.Int32
}

func (b *responseBodyProbe) Read(buffer []byte) (int, error) {
	return b.reader.Read(buffer)
}

func (b *responseBodyProbe) Close() error {
	b.closeCalls.Add(1)
	return b.closeErr
}

type closeWaitingResponseBody struct {
	io.Reader
	done <-chan struct{}
}

func (b closeWaitingResponseBody) Close() error {
	<-b.done
	return nil
}

type contextBoundReader struct {
	ctx         context.Context
	readStarted chan struct{}
}

func (r *contextBoundReader) Read(_ []byte) (int, error) {
	close(r.readStarted)
	<-r.ctx.Done()
	return 0, r.ctx.Err()
}

type stagedResponseReader struct {
	chunks      [][]byte
	terminalErr error
}

func TestComputerPlacementPreview(t *testing.T) {
	t.Parallel()
	const answer = `{"computer_id":"cmp_one","name":"ctrl-1","workspace_id":"ws-91b2","reason":"local_full",
 "message":"This computer is at its automatic limit (12 of 12 agents).","candidates":[
 {"computer_id":"cmp_one","name":"ctrl-1","preference":50,"agents":{"occupied":3,"limit":8},"state":"selected"},
 {"computer_id":"local","name":"mac-studio","preference":50,
 "agents":{"occupied":12,"limit":12},"state":"automatic_limit_reached"},
 {"computer_id":"cmp_two","name":"macbook","preference":50,"agents":{"occupied":0,"limit":6},"state":"on_battery"},
 {"computer_id":"cmp_three","name":"omarchy","preference":0,"agents":null,"state":"manual_only"}]}`
	client := &daemonClient{
		target: LocalClientTarget("/tmp/compozy.sock"),
		httpClient: &http.Client{Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
			switch r.URL.Path {
			case "/api/profiles":
				return newHTTPResponse(
					http.StatusOK,
					`[{"name":"default","state":"active"},{"name":"dev","state":"active"}]`,
				), nil
			case "/api/profiles/selection":
				return newHTTPResponse(http.StatusOK, "[]"), nil
			case "/api/workspaces/current-project":
				return newHTTPResponse(http.StatusOK, `{"workspace":{"id":"compozy"}}`), nil
			}
			var req contract.ComputerPlacementRequest
			if err := json.NewDecoder(r.Body).
				Decode(&req); err != nil || r.Method != http.MethodPost ||
				r.URL.Path != "/api/computers/placement" {
				t.Errorf("preview request = %v, %v", r, err)
			}
			if req.Workspace == "unknown" {
				if r.URL.Query().Get("profile") != "dev" {
					t.Errorf("profile query = %s", r.URL.RawQuery)
				}
				return newHTTPResponse(
					http.StatusConflict,
					`{"code":"no_eligible_computer","error":"No computer can run this project.","details":{"omarchy":"manual_only"}}`,
				), nil
			}
			if req.Workspace != "compozy" {
				t.Errorf("workspace = %q", req.Workspace)
			}
			return newHTTPResponse(http.StatusOK, answer), nil
		})},
	}
	args := []string{"computer", "placement", "--workspace", "compozy"}
	t.Run("Should infer the preview workspace from the environment [UT-032]", func(t *testing.T) {
		deps := newTestDeps(t, client)
		deps.getenv = func(key string) string {
			if key == workspaceEnvName {
				return "current-project"
			}
			return ""
		}
		out, _, err := executeRootCommand(t, deps, "computer", "placement")
		if err != nil || !strings.Contains(out, "Auto: ctrl-1") {
			t.Fatalf("inferred preview = %q, %v", out, err)
		}
	})
	t.Run("Should print the selected computer and all candidate states [UT-032]", func(t *testing.T) {
		out, _, err := executeRootCommand(t, newTestDeps(t, client), args...)
		want := "Auto: ctrl-1 This computer is at its automatic limit (12 of 12 agents). " +
			"COMPUTER AGENTS PREFERENCE STATE ctrl-1 3/8 Normal Selected mac-studio 12/12 Normal " +
			"Full (this computer) macbook 0/6 Normal On battery omarchy - Manual only Manual only"
		if err != nil || strings.Join(strings.Fields(out), " ") != want {
			t.Fatalf("human preview = %q, %v", out, err)
		}
	})
	t.Run("Should preserve the JSON response [UT-032]", func(t *testing.T) {
		out, _, err := executeRootCommand(t, newTestDeps(t, client), append(args, "-o", "json")...)
		var got, want any
		if err != nil || json.Unmarshal([]byte(out), &got) != nil || json.Unmarshal([]byte(answer), &want) != nil ||
			!reflect.DeepEqual(got, want) {
			t.Fatalf("JSON preview = %s, %v", out, err)
		}
	})
	t.Run("Should exit with code one for an unknown project [UT-032]", func(t *testing.T) {
		var stderr bytes.Buffer
		code := executeContextWithDeps(
			t.Context(),
			newTestDeps(t, client),
			[]string{"computer", "placement", "--workspace", "unknown", "--profile", "dev"},
			io.Discard,
			&stderr,
		)
		if code != 1 || !strings.Contains(stderr.String(), "no_eligible_computer") ||
			!strings.Contains(stderr.String(), "omarchy: manual_only") {
			t.Fatalf("exit %d, %s", code, stderr.String())
		}
	})
}

func TestSessionCreateAutoSelection(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, computers, prefix string
	}{
		{"Should send a replay key to the controller before placement [IT-002]", `{"computers":[]}`, ""},
		{"Should preserve a computer named auto [UT-049]", `{"computers":[{"id":"cmp_one","name":"auto"}]}`, "/c/cmp_one"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var req contract.CreateSessionRequest
			transport := roundTripperFunc(func(r *http.Request) (*http.Response, error) {
				switch r.URL.Path {
				case contract.ComputersPath:
					return newHTTPResponse(http.StatusOK, tc.computers), nil
				case tc.prefix + "/api/profiles":
					return newHTTPResponse(http.StatusOK, `[{"name":"default","state":"active"}]`), nil
				case tc.prefix + "/api/profiles/selection":
					return newHTTPResponse(http.StatusOK, "[]"), nil
				case tc.prefix + "/api/workspaces/project":
					return newHTTPResponse(http.StatusOK, `{"workspace":{"id":"ws-one"}}`), nil
				case tc.prefix + "/api/sessions":
					if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
						return nil, err
					}
					return newHTTPResponse(http.StatusCreated, `{"session":{"id":"sess-one"}}`), nil
				default:
					return nil, fmt.Errorf("unexpected URL %s", r.URL)
				}
			})
			deps := newTestDeps(t, nil)
			deps.newClient = func(target ClientTarget) (DaemonClient, error) {
				return &daemonClient{target: target, httpClient: &http.Client{Transport: transport}}, nil
			}
			out, stderr, err := executeRootCommand(t, deps, "session", "new", "--workspace", "project",
				"--computer", "auto", "--new-worktree=topic", "-o", "json")
			if !json.Valid([]byte(out)) || strings.Contains(out, "v0.10.0") {
				t.Fatalf("session JSON = %q, %v", out, err)
			}
			if tc.prefix == "" && stderr != "" ||
				tc.prefix != "" && (!strings.Contains(stderr, "cmp_one") || !strings.Contains(stderr, "v0.10.0")) {
				t.Fatalf("computer warning = %q", stderr)
			}
			if err != nil || req.Workspace != "ws-one" || req.NewWorktree == nil || req.NewWorktree.Name != "topic" {
				t.Fatalf("session request = %+v, %v", req, err)
			}
			if tc.prefix == "" && (req.Computer != "auto" || req.IdempotencyKey == "") ||
				tc.prefix != "" && req.Computer != "" {
				t.Fatalf("selection = %+v", req)
			}
		})
	}
}

func TestUnixSocketClientCmdPaletteMethods(t *testing.T) {
	t.Parallel()

	newClient := func(handler roundTripperFunc) *daemonClient {
		client := &daemonClient{
			target:     LocalClientTarget("/tmp/compozy.sock"),
			httpClient: &http.Client{Transport: handler},
		}
		client.streamClient = client.httpClient
		return client
	}

	t.Run("Should encode catalog filters", func(t *testing.T) {
		t.Parallel()
		client := newClient(func(request *http.Request) (*http.Response, error) {
			if request.Method != http.MethodGet || request.URL.Path != "/api/cmd-palette/commands" {
				t.Fatalf("request = %s %s", request.Method, request.URL.Path)
			}
			if request.URL.Query().Get("workspace") != "workspace-1" ||
				request.URL.Query().Get("client") != "client-1" {
				t.Fatalf("query = %s", request.URL.RawQuery)
			}
			return newHTTPResponse(http.StatusOK, `{"commands":[],"sources":[],"catalog_revision":"revision-1"}`), nil
		})
		response, err := client.ListCmdPaletteCommands(t.Context(), "workspace-1", "client-1")
		if err != nil {
			t.Fatalf("ListCmdPaletteCommands() error = %v", err)
		}
		if response.CatalogRevision != "revision-1" {
			t.Fatalf("catalog revision = %q, want revision-1", response.CatalogRevision)
		}
	})

	t.Run("Should encode invocation path and body", func(t *testing.T) {
		t.Parallel()
		client := newClient(func(request *http.Request) (*http.Response, error) {
			if request.Method != http.MethodPost ||
				request.URL.EscapedPath() != "/api/cmd-palette/commands/core.sessions%2Fnew/invoke" {
				t.Fatalf("request = %s %s", request.Method, request.URL.EscapedPath())
			}
			var body contract.CmdPaletteInvokeRequest
			if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
				t.Fatalf("decode invocation body error = %v", err)
			}
			if err := request.Body.Close(); err != nil {
				t.Fatalf("close invocation body error = %v", err)
			}
			if body.Workspace != "workspace-1" || body.Client != "client-1" || body.Args["name"] != "demo" {
				t.Fatalf("invocation body = %#v", body)
			}
			return newHTTPResponse(http.StatusOK, `{"status":"completed","result":{"ok":true}}`), nil
		})
		response, err := client.InvokeCmdPaletteCommand(
			t.Context(),
			"core.sessions/new",
			contract.CmdPaletteInvokeRequest{
				Workspace: "workspace-1", Client: "client-1", Args: map[string]any{"name": "demo"},
			},
		)
		if err != nil {
			t.Fatalf("InvokeCmdPaletteCommand() error = %v", err)
		}
		if response.Status != "completed" {
			t.Fatalf("invocation status = %q, want completed", response.Status)
		}
	})

	t.Run("Should preserve structured invocation validation errors", func(t *testing.T) {
		t.Parallel()
		client := newClient(func(*http.Request) (*http.Response, error) {
			return newHTTPResponse(
				http.StatusUnprocessableEntity,
				`{"error":"invalid_arguments","fields":{"title":"required"}}`,
			), nil
		})
		_, err := client.InvokeCmdPaletteCommand(
			t.Context(),
			"ext.notes.capture",
			contract.CmdPaletteInvokeRequest{Workspace: "workspace-1", Args: map[string]any{}},
		)
		_, paletteErrOK := errors.AsType[*cmdPaletteAPIError](err)
		if !paletteErrOK || err.Error() != `invalid arguments — missing required "title"` {
			t.Fatalf("InvokeCmdPaletteCommand() error = %#v", err)
		}
	})

	t.Run("Should use scoped settings for bindings and preserve mutation conflicts", func(t *testing.T) {
		t.Parallel()
		var calls int
		client := newClient(func(request *http.Request) (*http.Response, error) {
			calls++
			if request.URL.Path != "/api/settings/window-manager" ||
				request.URL.Query().Get("scope") != "workspace" ||
				request.URL.Query().Get("workspace_id") != "workspace-1" {
				t.Fatalf("request = %s %s?%s", request.Method, request.URL.Path, request.URL.RawQuery)
			}
			if calls == 1 {
				return newHTTPResponse(
					http.StatusOK,
					`{"config":{"shortcuts":{}},"effective_shortcuts":{},"aliases":{},"commands":[],"extension_defaults":[]}`,
				), nil
			}
			return newHTTPResponse(
				http.StatusConflict,
				`{"error":"shortcut_conflict","owner":"session.new","chord":"meta+KeyN"}`,
			), nil
		})
		if _, err := client.GetCmdPaletteBindings(t.Context(), "workspace-1"); err != nil {
			t.Fatalf("GetCmdPaletteBindings() error = %v", err)
		}
		shortcuts := map[string]windowmanager.ShortcutBinding{"ext.notes.capture": {"meta+KeyN"}}
		_, err := client.UpdateCmdPaletteBindings(
			t.Context(),
			"workspace-1",
			contract.UpdateSettingsWindowManagerRequest{Shortcuts: &shortcuts},
		)
		_, mutationErrOK := errors.AsType[*cmdPaletteMutationAPIError](err)
		if !mutationErrOK || err.Error() !=
			`shortcut conflict — meta+KeyN is used by "session.new". Re-run with --overwrite to take it.` {
			t.Fatalf("UpdateCmdPaletteBindings() error = %#v", err)
		}
	})

	t.Run("Should use idempotent pin paths", func(t *testing.T) {
		t.Parallel()
		var calls int
		client := newClient(func(request *http.Request) (*http.Response, error) {
			calls++
			wantMethod := http.MethodPut
			if calls == 2 {
				wantMethod = http.MethodDelete
			}
			if request.Method != wantMethod ||
				request.URL.EscapedPath() != "/api/cmd-palette/pins/ext.notes%2Fcapture" ||
				request.URL.Query().Get("workspace") != "workspace-1" {
				t.Fatalf(
					"request %d = %s %s?%s",
					calls,
					request.Method,
					request.URL.EscapedPath(),
					request.URL.RawQuery,
				)
			}
			return newHTTPResponse(http.StatusOK, fmt.Sprintf(`{"pinned":%t}`, calls == 1)), nil
		})
		response, err := client.SetCmdPalettePin(t.Context(), "workspace-1", "ext.notes/capture", true)
		if err != nil || !response.Pinned {
			t.Fatalf("SetCmdPalettePin(true) = %#v, %v", response, err)
		}
		response, err = client.SetCmdPalettePin(t.Context(), "workspace-1", "ext.notes/capture", false)
		if err != nil || response.Pinned {
			t.Fatalf("SetCmdPalettePin(false) = %#v, %v", response, err)
		}
	})

	t.Run("Should use approval lifecycle paths", func(t *testing.T) {
		t.Parallel()
		var calls int
		client := newClient(func(request *http.Request) (*http.Response, error) {
			calls++
			wantMethod := http.MethodGet
			wantPath := "/api/tools/approvals/approval-1"
			if calls == 2 {
				wantMethod = http.MethodPost
				wantPath += "/cancel"
			}
			if calls == 3 {
				wantMethod = http.MethodPost
				wantPath += "/resolve"
				var body contract.ResolveToolApprovalRequest
				if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
					t.Fatalf("decode resolution request: %v", err)
				}
				if body.Decision != "approved" {
					t.Fatalf("approval decision = %q, want approved", body.Decision)
				}
			}
			if request.Method != wantMethod || request.URL.Path != wantPath {
				t.Fatalf(
					"request %d = %s %s, want %s %s",
					calls,
					request.Method,
					request.URL.Path,
					wantMethod,
					wantPath,
				)
			}
			return newHTTPResponse(
				http.StatusOK,
				`{"approval_status":"denied","execution_status":"canceled","expires_at":"2026-08-19T12:00:00Z"}`,
			), nil
		})
		if _, err := client.GetPendingToolApproval(t.Context(), "approval-1"); err != nil {
			t.Fatalf("GetPendingToolApproval() error = %v", err)
		}
		if _, err := client.CancelPendingToolApproval(t.Context(), "approval-1"); err != nil {
			t.Fatalf("CancelPendingToolApproval() error = %v", err)
		}
		if _, err := client.ResolvePendingToolApproval(t.Context(), "approval-1",
			contract.ResolveToolApprovalRequest{Decision: "approved"}); err != nil {
			t.Fatalf("ResolvePendingToolApproval() error = %v", err)
		}
	})
}

func TestUnixSocketClientToolApprovalGrantMethods(t *testing.T) {
	t.Parallel()

	profileContext := context.WithValue(
		t.Context(),
		profileReadSelectionContextKey{},
		profileReadSelection{Profile: "marketing"},
	)
	client := &daemonClient{
		target: LocalClientTarget("/tmp/compozy.sock"),
		httpClient: &http.Client{Transport: roundTripperFunc(func(request *http.Request) (*http.Response, error) {
			if request.URL.Query().Get("profile") != "marketing" {
				t.Fatalf("profile query = %q, want marketing", request.URL.Query().Get("profile"))
			}
			switch {
			case request.Method == http.MethodPut && request.URL.Path == "/api/tool-approval-grants":
				return newHTTPResponse(
					http.StatusOK,
					`{"grant":{"id":"grant-1","profile_id":"profile-marketing","workspace_id":"ws-1","tool_id":"compozy__probe","decision":"allow","created_at":"2026-08-19T12:00:00Z","last_used_at":"2026-08-19T12:00:00Z"}}`,
				), nil
			case request.Method == http.MethodGet && request.URL.Path == "/api/tool-approval-grants":
				return newHTTPResponse(http.StatusOK, `{"grants":[],"total":0}`), nil
			case request.Method == http.MethodDelete && request.URL.Path == "/api/tool-approval-grants/grant-1":
				return newHTTPResponse(http.StatusOK, `{}`), nil
			default:
				return newHTTPResponse(http.StatusNotFound, `{"error":"unexpected grant route"}`), nil
			}
		})},
	}
	client.streamClient = client.httpClient

	t.Run("Should stamp selected profile on set", func(t *testing.T) {
		t.Parallel()
		request := ToolApprovalGrantSetRequest{
			ToolID:   toolspkg.ToolID("compozy__probe"),
			Decision: toolspkg.ApprovalGrantAllow,
			Scope:    toolspkg.ApprovalGrantScopeTool,
		}
		if _, err := client.SetToolApprovalGrant(profileContext, "ws-1", request); err != nil {
			t.Fatalf("SetToolApprovalGrant() error = %v", err)
		}
	})
	t.Run("Should stamp selected profile on list", func(t *testing.T) {
		t.Parallel()
		if _, err := client.ListToolApprovalGrants(profileContext, "ws-1"); err != nil {
			t.Fatalf("ListToolApprovalGrants() error = %v", err)
		}
	})
	t.Run("Should stamp selected profile on revoke", func(t *testing.T) {
		t.Parallel()
		if err := client.RevokeToolApprovalGrant(profileContext, "ws-1", "grant-1"); err != nil {
			t.Fatalf("RevokeToolApprovalGrant() error = %v", err)
		}
	})
}

func (r *stagedResponseReader) Read(buffer []byte) (int, error) {
	if len(r.chunks) == 0 {
		if r.terminalErr != nil {
			return 0, r.terminalErr
		}
		return 0, io.EOF
	}
	n := copy(buffer, r.chunks[0])
	r.chunks[0] = r.chunks[0][n:]
	if len(r.chunks[0]) == 0 {
		r.chunks = r.chunks[1:]
	}
	return n, nil
}

func TestUnixSocketClientSessionPromptShouldDecodeStructuredGoalJSON(t *testing.T) {
	t.Parallel()

	newClient := func(
		t *testing.T,
		status int,
		body string,
		observePromptRequest func(*http.Request),
	) *daemonClient {
		t.Helper()
		transport := roundTripperFunc(func(req *http.Request) (*http.Response, error) {
			switch {
			case req.Method == http.MethodGet && req.URL.Path == "/api/sessions/sess-1":
				return newHTTPResponse(
					http.StatusOK,
					`{"session":{"id":"sess-1","workspace_id":"ws-1","state":"active","available_commands":[],"created_at":"2026-07-10T20:00:00Z","updated_at":"2026-07-10T20:00:00Z"}}`,
				), nil
			case req.Method == http.MethodPost &&
				req.URL.Path == "/api/workspaces/ws-1/sessions/sess-1/prompt":
				if observePromptRequest != nil {
					observePromptRequest(req)
				}
				response := newHTTPResponse(status, body)
				response.Header.Set("Content-Type", "application/json")
				return response, nil
			default:
				t.Fatalf("unexpected request = %s %s", req.Method, req.URL.Path)
				return nil, errors.New("unexpected request")
			}
		})
		client := &daemonClient{
			target:     LocalClientTarget("/tmp/compozy.sock"),
			httpClient: &http.Client{Transport: transport},
		}
		client.streamClient = client.httpClient
		return client
	}

	t.Run("Should decode a successful direct Goal result", func(t *testing.T) {
		t.Parallel()

		client := newClient(
			t,
			http.StatusOK,
			`{"prompt":{"status":"accepted","message_id":"msg-goal-status","idempotency_key":"idem-goal-status","replayed":false,"goal":{"outcome":"status","reason_code":null,"snapshot":null,"replaced_run_id":null}}}`,
			nil,
		)
		record, err := client.SendSessionPrompt(t.Context(), "sess-1", SessionPromptRequest{
			Message:        "/goal status",
			MessageID:      "msg-goal-status",
			IdempotencyKey: "idem-goal-status",
		})
		if err != nil {
			t.Fatalf("SendSessionPrompt(Goal status) error = %v", err)
		}
		if record.Goal == nil || record.Goal.Outcome != contract.GoalOutcomeStatus {
			t.Fatalf("SendSessionPrompt(Goal status) = %#v", record)
		}
		if record.Prompt.MessageID != "msg-goal-status" || record.Prompt.IdempotencyKey != "idem-goal-status" {
			t.Fatalf(
				"SendSessionPrompt(Goal status) identity = %q/%q, want msg-goal-status/idem-goal-status",
				record.Prompt.MessageID,
				record.Prompt.IdempotencyKey,
			)
		}
	})

	t.Run("Should surface one direct Goal result through the streaming JSONL seam", func(t *testing.T) {
		t.Parallel()

		var requestBody contract.SendPromptRequest
		client := newClient(
			t,
			http.StatusAccepted,
			`{"prompt":{"status":"accepted","message_id":"msg-goal-start","idempotency_key":"idem-goal-start","replayed":false,"goal":{"outcome":"started","reason_code":null,"snapshot":null,"replaced_run_id":null}}}`,
			func(req *http.Request) {
				body, err := io.ReadAll(req.Body)
				if err != nil {
					t.Fatalf("read streamed prompt request body error = %v", err)
				}
				if err := req.Body.Close(); err != nil {
					t.Fatalf("close streamed prompt request body error = %v", err)
				}
				if err := json.Unmarshal(body, &requestBody); err != nil {
					t.Fatalf("decode streamed prompt request body error = %v", err)
				}
			},
		)
		var events []SSEEvent
		err := client.StreamPromptSession(
			t.Context(),
			"sess-1",
			SessionPromptRequest{
				Message:        "/goal ship",
				MessageID:      "msg-goal-start",
				IdempotencyKey: "idem-goal-start",
				Runtime: &contract.PromptRuntimeSelectionPayload{
					Provider:        "codex",
					Model:           "gpt-5.6-sol",
					ReasoningEffort: contract.ReasoningEffort("high"),
					Speed:           contract.SpeedFast,
				},
			},
			func(event SSEEvent) error {
				events = append(events, event)
				return nil
			},
		)
		if err != nil {
			t.Fatalf("StreamPromptSession(Goal start) error = %v", err)
		}
		if len(events) != 1 || events[0].Event != promptResultEventName {
			t.Fatalf("StreamPromptSession(Goal start) events = %#v", events)
		}
		var result contract.SendPromptResultResponse
		if err := json.Unmarshal(events[0].Data, &result); err != nil {
			t.Fatalf("decode streamed prompt result error = %v", err)
		}
		if result.Prompt.Goal == nil || result.Prompt.Goal.Outcome != contract.GoalOutcomeStarted ||
			result.Prompt.MessageID != "msg-goal-start" || result.Prompt.IdempotencyKey != "idem-goal-start" {
			t.Fatalf("streamed Goal result = %#v", result)
		}
		if requestBody.MessageID != "msg-goal-start" || requestBody.IdempotencyKey != "idem-goal-start" {
			t.Fatalf("streamed prompt request identity = %q/%q", requestBody.MessageID, requestBody.IdempotencyKey)
		}
		if requestBody.Runtime == nil || requestBody.Runtime.Provider != "codex" ||
			requestBody.Runtime.Model != "gpt-5.6-sol" ||
			requestBody.Runtime.ReasoningEffort != contract.ReasoningEffort("high") ||
			requestBody.Runtime.Speed != contract.SpeedFast {
			t.Fatalf("streamed prompt request runtime = %#v", requestBody.Runtime)
		}
	})

	t.Run("Should preserve a structured Goal error body", func(t *testing.T) {
		t.Parallel()

		client := newClient(
			t,
			http.StatusConflict,
			`{"prompt":{"status":"rejected","message_id":"msg-goal-conflict","idempotency_key":"idem-goal-conflict","replayed":false,"goal":{"outcome":"error","reason_code":"goal_replace_required","snapshot":null,"replaced_run_id":null}}}`,
			nil,
		)
		_, err := client.SendSessionPrompt(
			t.Context(),
			"sess-1",
			SessionPromptRequest{
				Message: "/goal ship", MessageID: "msg-goal-conflict", IdempotencyKey: "idem-goal-conflict",
			},
		)

		goalErr, goalErrMatched := errors.AsType[*goalCommandAPIError](err)
		if !goalErrMatched {
			t.Fatalf("SendSessionPrompt(Goal conflict) error = %T %[1]v", err)
		}
		if goalErr.statusCode != http.StatusConflict ||
			goalErr.result.ReasonCode == nil ||
			*goalErr.result.ReasonCode != contract.GoalReasonReplaceRequired {
			t.Fatalf("Goal command error = %#v", goalErr)
		}
	})
}

func TestUnixSocketClientSessionPromptTerminalContract(t *testing.T) {
	t.Parallel()

	t.Run("Should return the raw terminal error with all preceding events", func(t *testing.T) {
		t.Parallel()

		body := strings.Join([]string{
			"event: agent_message",
			`data: {"type":"agent_message","timestamp":"2026-08-05T12:00:00Z","text":"partial before disconnect"}`,
			"",
			"event: error",
			`data: {"type":"error","timestamp":"2026-08-05T12:00:01Z","error":"peer disconnected before response","failure":{"kind":"process_exit","summary":"ACP subprocess exited unexpectedly"}}`,
			"",
		}, "\n")
		client := &daemonClient{
			target: LocalClientTarget("/tmp/compozy.sock"),
			httpClient: &http.Client{Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
				response := newHTTPResponse(http.StatusOK, body)
				response.Header.Set("Content-Type", "text/event-stream")
				response.Request = req
				return response, nil
			})},
		}

		record, err := client.doSessionPrompt(
			t.Context(),
			http.MethodPost,
			"/api/workspaces/ws-1/sessions/sess-1/prompt",
			SessionPromptRequest{Message: "hello"},
		)
		assertErrorContains(t, err, "peer disconnected before response")
		if got, want := len(record.Events), 2; got != want {
			t.Fatalf("doSessionPrompt() events = %d, want %d", got, want)
		}
		if record.Events[0].Text != "partial before disconnect" || record.Events[1].Type != "error" {
			t.Fatalf("doSessionPrompt() events = %#v, want partial chunk then terminal error", record.Events)
		}
	})

	t.Run("Should report an event before the turn ends", func(t *testing.T) {
		t.Parallel()

		seen := make(chan struct{})
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			if _, err := io.WriteString(w, "data: {\"type\":\"agent_message\",\"text\":\"first\"}\n\n"); err != nil {
				t.Errorf("write the first event: %v", err)
			}
			if err := http.NewResponseController(w).Flush(); err != nil {
				t.Errorf("flush the first event: %v", err)
			}
			select {
			case <-seen:
			case <-r.Context().Done():
				return
			}
			if _, err := io.WriteString(w, "data: {\"type\":\"done\"}\n\n"); err != nil {
				t.Errorf("write the last event: %v", err)
			}
		}))
		t.Cleanup(server.Close)

		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		ctx = withSessionPromptObserver(ctx, func(event *AgentEventRecord) error {
			if event.Text == "first" {
				close(seen)
			}
			return nil
		})
		record, err := testDaemonHTTPClient(t, server).doSessionPrompt(
			ctx, http.MethodPost, "/api/workspaces/ws-1/sessions/sess-1/prompt", SessionPromptRequest{Message: "hello"},
		)
		if err != nil || len(record.Events) != 2 {
			t.Fatalf("doSessionPrompt() = %#v, %v, want both events", record.Events, err)
		}
	})

	t.Run("Should forward streamed frames before returning the terminal error", func(t *testing.T) {
		t.Parallel()

		body := strings.Join([]string{
			`data: {"type":"text-delta","id":"turn-1-text","delta":"partial before disconnect"}`,
			"",
			`data: {"type":"error","errorText":"peer disconnected before response"}`,
			"",
			`data: {"type":"finish","finishReason":"error"}`,
			"",
			"data: [DONE]",
			"",
		}, "\n")
		transport := roundTripperFunc(func(req *http.Request) (*http.Response, error) {
			switch {
			case req.Method == http.MethodGet && req.URL.Path == "/api/sessions/sess-1":
				return newHTTPResponse(
					http.StatusOK,
					`{"session":{"id":"sess-1","workspace_id":"ws-1","state":"active","created_at":"2026-08-05T12:00:00Z","updated_at":"2026-08-05T12:00:00Z"}}`,
				), nil
			case req.Method == http.MethodPost &&
				req.URL.Path == "/api/workspaces/ws-1/sessions/sess-1/prompt":
				response := newHTTPResponse(http.StatusOK, body)
				response.Header.Set("Content-Type", "text/event-stream")
				response.Request = req
				return response, nil
			default:
				t.Fatalf("unexpected request = %s %s", req.Method, req.URL.Path)
				return nil, errors.New("unexpected request")
			}
		})
		client := &daemonClient{
			target:     LocalClientTarget("/tmp/compozy.sock"),
			httpClient: &http.Client{Transport: transport},
		}
		client.streamClient = client.httpClient

		var events []SSEEvent
		err := client.StreamPromptSession(
			t.Context(),
			"sess-1",
			SessionPromptRequest{Message: "hello"},
			func(event SSEEvent) error {
				events = append(events, event)
				return nil
			},
		)
		assertErrorContains(t, err, "peer disconnected before response")
		if got, want := len(events), 4; got != want {
			t.Fatalf("StreamPromptSession() forwarded events = %d, want %d", got, want)
		}
		if !strings.Contains(string(events[0].Data), "partial before disconnect") {
			t.Fatalf("StreamPromptSession() first event = %s, want partial chunk", events[0].Data)
		}
	})

	t.Run("Should reject a clean EOF without a terminal event", func(t *testing.T) {
		t.Parallel()

		client := &daemonClient{
			target: LocalClientTarget("/tmp/compozy.sock"),
			httpClient: &http.Client{Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
				response := newHTTPResponse(
					http.StatusOK,
					"event: agent_message\ndata: {\"type\":\"agent_message\",\"timestamp\":\"2026-08-05T12:00:00Z\",\"text\":\"partial\"}\n\n",
				)
				response.Header.Set("Content-Type", "text/event-stream")
				response.Request = req
				return response, nil
			})},
		}

		_, err := client.doSessionPrompt(
			t.Context(),
			http.MethodPost,
			"/api/workspaces/ws-1/sessions/sess-1/prompt",
			SessionPromptRequest{Message: "hello"},
		)
		assertErrorContains(t, err, "ended before a terminal event")
	})

	t.Run("Should preserve malformed streamed JSON as the terminal decode failure", func(t *testing.T) {
		t.Parallel()

		transport := roundTripperFunc(func(req *http.Request) (*http.Response, error) {
			switch {
			case req.Method == http.MethodGet && req.URL.Path == "/api/sessions/sess-1":
				return newHTTPResponse(
					http.StatusOK,
					`{"session":{"id":"sess-1","workspace_id":"ws-1","state":"active","created_at":"2026-08-05T12:00:00Z","updated_at":"2026-08-05T12:00:00Z"}}`,
				), nil
			case req.Method == http.MethodPost &&
				req.URL.Path == "/api/workspaces/ws-1/sessions/sess-1/prompt":
				response := newHTTPResponse(http.StatusOK, "data: {\"type\":\n\n")
				response.Header.Set("Content-Type", "text/event-stream")
				response.Request = req
				return response, nil
			default:
				t.Fatalf("unexpected request = %s %s", req.Method, req.URL.Path)
				return nil, errors.New("unexpected request")
			}
		})
		client := &daemonClient{
			target:     LocalClientTarget("/tmp/compozy.sock"),
			httpClient: &http.Client{Transport: transport},
		}
		client.streamClient = client.httpClient

		err := client.StreamPromptSession(
			t.Context(),
			"sess-1",
			SessionPromptRequest{Message: "hello"},
			func(SSEEvent) error { return nil },
		)
		assertErrorContains(t, err, "decode prompt stream event")
		if _, ok := errors.AsType[*json.SyntaxError](err); !ok {
			t.Fatalf("StreamPromptSession() error = %T %[1]v, want *json.SyntaxError", err)
		}
	})
}

func TestUnixSocketClientSessionInputMethods(t *testing.T) {
	t.Parallel()

	client := &daemonClient{
		target: LocalClientTarget("/tmp/compozy.sock"),
		httpClient: &http.Client{Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
			switch {
			case req.Method == http.MethodGet && req.URL.Path == "/api/sessions/sess-1":
				return newHTTPResponse(
					http.StatusOK,
					`{"session":{"id":"sess-1","workspace_id":"ws-1","state":"active","available_commands":[],"created_at":"2026-07-10T20:00:00Z","updated_at":"2026-07-10T20:00:00Z"}}`,
				), nil
			case req.Method == http.MethodGet && req.URL.Path == "/api/workspaces/ws-1/sessions/sess-1/prompt/queue":
				return newHTTPResponse(
					http.StatusOK,
					`{"inputs":[{"id":"queue-1","session_id":"sess-1","status":"queued","mode":"queue","delivery":"after_turn","text":"Run the test.","queue_generation":2,"enqueued_at":"2026-07-10T20:00:00Z"}]}`,
				), nil
			case req.Method == http.MethodPut && req.URL.Path == "/api/workspaces/ws-1/sessions/sess-1/prompt/queue/queue-1":
				var body contract.ReplaceSessionInputRequest
				if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
					return nil, fmt.Errorf("decode replace input request: %w", err)
				}
				if err := req.Body.Close(); err != nil {
					return nil, fmt.Errorf("close replace input request: %w", err)
				}
				if body.Text != "Run the focused test." || body.MessageID != "msg-1" ||
					body.IdempotencyKey != "idem-1" {
					return nil, fmt.Errorf("replace input request = %#v", body)
				}
				return newHTTPResponse(
					http.StatusOK,
					`{"input":{"id":"queue-1","session_id":"sess-1","message_id":"msg-1","idempotency_key":"idem-1","status":"queued","mode":"queue","delivery":"after_turn","text":"Run the focused test.","queue_generation":3,"enqueued_at":"2026-07-10T20:00:00Z"}}`,
				), nil
			case req.Method == http.MethodPost && req.URL.Path == "/api/workspaces/ws-1/sessions/sess-1/steer":
				var body contract.SteerPromptRequest
				if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
					return nil, fmt.Errorf("decode steer prompt request: %w", err)
				}
				if err := req.Body.Close(); err != nil {
					return nil, fmt.Errorf("close steer prompt request: %w", err)
				}
				if body.Text != "Prefer the smaller patch." || body.MessageID != "msg-2" ||
					body.IdempotencyKey != "idem-2" || body.ExpectedTurnID != "turn-1" {
					return nil, fmt.Errorf("steer prompt request = %#v", body)
				}
				return newHTTPResponse(
					http.StatusAccepted,
					`{"prompt":{"status":"steering","mode":"steer","delivery":"interrupt_then_prompt","message_id":"msg-2","idempotency_key":"idem-2","replayed":false,"queue_entry_id":"queue-1"}}`,
				), nil
			case req.Method == http.MethodPost && req.URL.Path == "/api/workspaces/ws-1/sessions/sess-1/prompt/queue/queue-1/steer":
				var body contract.PromoteSessionInputRequest
				if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
					return nil, fmt.Errorf("decode promote input request: %w", err)
				}
				if err := req.Body.Close(); err != nil {
					return nil, fmt.Errorf("close promote input request: %w", err)
				}
				if body.Text != "Prefer the smaller patch." || body.MessageID != "msg-2" ||
					body.IdempotencyKey != "idem-2" || body.ExpectedTurnID != "turn-1" {
					return nil, fmt.Errorf("promote input request = %#v", body)
				}
				return newHTTPResponse(
					http.StatusAccepted,
					`{"prompt":{"status":"steering","mode":"steer","delivery":"interrupt_then_prompt","message_id":"msg-2","idempotency_key":"idem-2","replayed":false,"queue_entry_id":"queue-1"}}`,
				), nil
			case req.Method == http.MethodDelete && req.URL.Path == "/api/workspaces/ws-1/sessions/sess-1/prompt/queue/queue-1":
				return newHTTPResponse(
					http.StatusAccepted,
					`{"prompt":{"status":"canceled","delivery":"none","message_id":"msg-2","idempotency_key":"idem-2","replayed":false,"queue_entry_id":"queue-1"}}`,
				), nil
			case req.Method == http.MethodDelete && req.URL.Path == "/api/workspaces/ws-1/sessions/sess-1/prompt/queue":
				return newHTTPResponse(http.StatusOK,
					`{"inputs":[{"id":"queue-1","status":"canceled"}],"cleared_count":1,"queue_generation":3}`), nil
			default:
				return nil, fmt.Errorf("unexpected request = %s %s", req.Method, req.URL.Path)
			}
		})},
	}
	client.streamClient = client.httpClient

	t.Run("Should list pending input in workspace session scope", func(t *testing.T) {
		t.Parallel()

		inputs, err := client.ListSessionInputs(t.Context(), "sess-1")
		if err != nil {
			t.Fatalf("ListSessionInputs() error = %v", err)
		}
		if len(inputs.Inputs) != 1 || inputs.Inputs[0].ID != "queue-1" || inputs.Inputs[0].QueueGeneration != 2 {
			t.Fatalf("ListSessionInputs() = %#v", inputs)
		}
	})
	t.Run("Should clear pending input in workspace session scope", func(t *testing.T) {
		t.Parallel()
		result, err := client.ClearSessionInputs(t.Context(), "sess-1")
		if err != nil || result.ClearedCount != 1 || result.QueueGeneration != 3 ||
			len(result.Inputs) != 1 || result.Inputs[0].Status != contract.SessionInputCanceled {
			t.Fatalf("ClearSessionInputs() = %#v, %v", result, err)
		}
	})

	t.Run("Should replace queued input in workspace session scope", func(t *testing.T) {
		t.Parallel()

		input, err := client.ReplaceSessionInput(t.Context(), "sess-1", "queue-1", ReplaceSessionInputRequest{
			Text: "Run the focused test.", MessageID: "msg-1", IdempotencyKey: "idem-1",
		})
		if err != nil {
			t.Fatalf("ReplaceSessionInput() error = %v", err)
		}
		if input.ID != "queue-1" || input.Text != "Run the focused test." || input.QueueGeneration != 3 {
			t.Fatalf("ReplaceSessionInput() = %#v", input)
		}
	})

	t.Run("Should send direct steering with its active turn fence", func(t *testing.T) {
		t.Parallel()

		record, err := client.SteerSessionPrompt(t.Context(), "sess-1", contract.SteerPromptRequest{
			Text: "Prefer the smaller patch.", MessageID: "msg-2", IdempotencyKey: "idem-2", ExpectedTurnID: "turn-1",
		})
		if err != nil {
			t.Fatalf("SteerSessionPrompt() error = %v", err)
		}
		if record.Prompt.Status != "steering" ||
			record.Prompt.Delivery != contract.PromptDeliveryInterruptThenPrompt ||
			record.Prompt.QueueEntryID != "queue-1" {
			t.Fatalf("SteerSessionPrompt() = %#v", record)
		}
	})

	t.Run("Should promote queued input with its active turn fence", func(t *testing.T) {
		t.Parallel()

		record, err := client.PromoteSessionInput(t.Context(), "sess-1", "queue-1", PromoteSessionInputRequest{
			Text: "Prefer the smaller patch.", MessageID: "msg-2", IdempotencyKey: "idem-2", ExpectedTurnID: "turn-1",
		})
		if err != nil {
			t.Fatalf("PromoteSessionInput() error = %v", err)
		}
		if record.Prompt.Status != "steering" ||
			record.Prompt.Delivery != contract.PromptDeliveryInterruptThenPrompt ||
			record.Prompt.QueueEntryID != "queue-1" {
			t.Fatalf("PromoteSessionInput() = %#v", record)
		}
	})

	t.Run("Should cancel queued input in workspace session scope", func(t *testing.T) {
		t.Parallel()

		record, err := client.CancelSessionInput(t.Context(), "sess-1", "queue-1")
		if err != nil {
			t.Fatalf("CancelSessionInput() error = %v", err)
		}
		if record.Prompt.Status != "canceled" || record.Prompt.QueueEntryID != "queue-1" {
			t.Fatalf("CancelSessionInput() = %#v", record)
		}
	})
}

func TestUnixSocketClientAgentDefinitionMethods(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		wantMethod string
		wantPath   string
		wantQuery  string
		wantBody   any
		response   string
		run        func(t *testing.T, client *daemonClient)
	}{
		{
			name:       "Should create an agent through the daemon",
			wantMethod: http.MethodPost,
			wantPath:   "/api/agents",
			wantBody: contract.CreateAgentRequest{
				Scope:     contract.AgentCreateScopeWorkspace,
				Workspace: "ws-1",
				Agent: contract.CreateAgentPayload{
					Name: "coder", Provider: "fake", Prompt: "Code.",
				},
			},
			response: `{"agent":{"name":"coder","provider":"fake","origin":"global","definition_digest":"digest-1","prompt":"Code."}}`,
			run: func(t *testing.T, client *daemonClient) {
				t.Helper()
				agent, err := client.CreateAgent(t.Context(), contract.CreateAgentRequest{
					Scope:     contract.AgentCreateScopeWorkspace,
					Workspace: "ws-1",
					Agent:     contract.CreateAgentPayload{Name: "coder", Provider: "fake", Prompt: "Code."},
				})
				if err != nil || agent.DefinitionDigest != "digest-1" {
					t.Fatalf("CreateAgent() = %#v, %v", agent, err)
				}
			},
		},
		{
			name:       "Should update an agent with a digest request",
			wantMethod: http.MethodPut,
			wantPath:   "/api/agents/coder",
			wantBody: contract.UpdateAgentRequest{
				Workspace:      "ws-1",
				ExpectedDigest: "digest-1",
				Agent: contract.CreateAgentPayload{
					Name: "coder", Provider: "fake", Prompt: "Review.",
				},
			},
			response: `{"agent":{"name":"coder","provider":"fake","origin":"global","definition_digest":"digest-2","prompt":"Review."}}`,
			run: func(t *testing.T, client *daemonClient) {
				t.Helper()
				agent, err := client.UpdateAgent(t.Context(), "coder", contract.UpdateAgentRequest{
					Workspace:      "ws-1",
					ExpectedDigest: "digest-1",
					Agent:          contract.CreateAgentPayload{Name: "coder", Provider: "fake", Prompt: "Review."},
				})
				if err != nil || agent.DefinitionDigest != "digest-2" {
					t.Fatalf("UpdateAgent() = %#v, %v", agent, err)
				}
			},
		},
		{
			name:       "Should delete an agent in workspace scope",
			wantMethod: http.MethodDelete,
			wantPath:   "/api/agents/coder",
			wantQuery:  "workspace=ws-1",
			response:   `{"name":"coder","origin":"workspace","unshadowed_origin":"global"}`,
			run: func(t *testing.T, client *daemonClient) {
				t.Helper()
				result, err := client.DeleteAgent(t.Context(), "coder", "ws-1")
				if err != nil || result.UnshadowedOrigin != contract.AgentOriginGlobal {
					t.Fatalf("DeleteAgent() = %#v, %v", result, err)
				}
			},
		},
		{
			name:       "Should duplicate an agent server side",
			wantMethod: http.MethodPost,
			wantPath:   "/api/agents/coder/duplicate",
			wantBody: contract.DuplicateAgentRequest{
				Name:      "reviewer",
				Scope:     contract.AgentCreateScopeWorkspace,
				Workspace: "ws-1",
				Overrides: &contract.DuplicateAgentOverrides{
					Model:  "gpt-5",
					Prompt: "Review.",
				},
			},
			response: `{"agent":{"name":"reviewer","provider":"fake","origin":"global","definition_digest":"digest-copy","prompt":"Review."}}`,
			run: func(t *testing.T, client *daemonClient) {
				t.Helper()
				agent, err := client.DuplicateAgent(t.Context(), "coder", contract.DuplicateAgentRequest{
					Name:      "reviewer",
					Scope:     contract.AgentCreateScopeWorkspace,
					Workspace: "ws-1",
					Overrides: &contract.DuplicateAgentOverrides{Model: "gpt-5", Prompt: "Review."},
				})
				if err != nil || agent.Name != "reviewer" {
					t.Fatalf("DuplicateAgent() = %#v, %v", agent, err)
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			client := &daemonClient{
				target: LocalClientTarget("/tmp/compozy.sock"),
				httpClient: &http.Client{Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
					if req.Method != tt.wantMethod || req.URL.Path != tt.wantPath || req.URL.RawQuery != tt.wantQuery {
						t.Fatalf(
							"request = %s %s?%s, want %s %s?%s",
							req.Method,
							req.URL.Path,
							req.URL.RawQuery,
							tt.wantMethod,
							tt.wantPath,
							tt.wantQuery,
						)
					}
					if tt.wantBody != nil {
						var gotBody any
						if err := json.NewDecoder(req.Body).Decode(&gotBody); err != nil {
							t.Fatalf("decode request body: %v", err)
						}
						wantJSON, err := json.Marshal(tt.wantBody)
						if err != nil {
							t.Fatalf("marshal expected request body: %v", err)
						}
						var wantBody any
						if err := json.Unmarshal(wantJSON, &wantBody); err != nil {
							t.Fatalf("decode expected request body: %v", err)
						}
						if !reflect.DeepEqual(gotBody, wantBody) {
							t.Fatalf("request body = %#v, want %#v", gotBody, wantBody)
						}
					}
					return newHTTPResponse(http.StatusOK, tt.response), nil
				})},
			}
			tt.run(t, client)
		})
	}
}

func TestUnixSocketClientAgentMeSendsIdentityHeaders(t *testing.T) {
	t.Parallel()

	t.Run("Should send identity headers", func(t *testing.T) {
		t.Parallel()

		client := &daemonClient{
			target: LocalClientTarget("/tmp/compozy.sock"),
			httpClient: &http.Client{
				Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
					if req.Method != http.MethodGet || req.URL.Path != "/api/agent/me" {
						t.Fatalf("request = %s %s, want GET /api/agent/me", req.Method, req.URL.Path)
					}
					if got := req.Header.Get(agentidentity.HeaderSessionID); got != "sess-1" {
						t.Fatalf("%s = %q, want sess-1", agentidentity.HeaderSessionID, got)
					}
					if got := req.Header.Get(agentidentity.HeaderAgent); got != "coder" {
						t.Fatalf("%s = %q, want coder", agentidentity.HeaderAgent, got)
					}
					return newHTTPResponse(
						http.StatusOK,
						`{"me":{"self":{"session_id":"sess-1","agent_name":"coder","provider":"test"},`+
							`"workspace":{"id":"ws-1"},"session":{"id":"sess-1","agent_name":"coder",`+
							`"state":"active","created_at":"2026-04-03T12:00:00Z",`+
							`"updated_at":"2026-04-03T12:00:00Z"},"capabilities":[],`+
							`"active_execution_leases":[]}}`,
					), nil
				}),
			},
		}

		me, err := client.AgentMe(t.Context(), agentidentity.Credentials{
			SessionID: "sess-1",
			AgentName: "coder",
		})
		if err != nil {
			t.Fatalf("AgentMe() error = %v", err)
		}
		if me.Self.SessionID != "sess-1" || me.Self.AgentName != "coder" {
			t.Fatalf("AgentMe() = %#v, want validated response", me.Self)
		}
	})
}

func TestUnixSocketClientAgentNotifySendsIdentityAndDecodesOutcome(t *testing.T) {
	t.Parallel()

	credentials := agentidentity.Credentials{SessionID: "sess-1", AgentName: "coder"}
	client := &daemonClient{
		target: LocalClientTarget("/tmp/compozy.sock"),
		httpClient: &http.Client{Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
			assertAgentRequestHeaders(t, req, credentials)
			if req.Method != http.MethodPost || req.URL.Path != "/api/agent/notify" {
				t.Fatalf("request = %s %s, want POST /api/agent/notify", req.Method, req.URL.Path)
			}
			var request AgentNotifyRequest
			if err := json.NewDecoder(req.Body).Decode(&request); err != nil {
				t.Fatalf("decode notify body: %v", err)
			}
			if request.Title != "Done" || request.Body != "No blockers" {
				t.Fatalf("notify request = %#v, want title and body", request)
			}
			return newHTTPResponse(http.StatusOK, `{"outcome":"rate-limited","retry_after_ms":875}`), nil
		})},
	}

	result, err := client.AgentNotify(t.Context(), AgentNotifyRequest{
		Title: "Done", Body: "No blockers",
	}, credentials)
	if err != nil {
		t.Fatalf("AgentNotify() error = %v", err)
	}
	if result.Outcome != "rate-limited" || result.RetryAfterMS != 875 {
		t.Fatalf("AgentNotify() = %#v, want rate-limited/875ms", result)
	}
}

// The coordinator's generation reaches the restart route. Ordinary CLI restarts omit it.
func TestUnixSocketClientRequestsSettingsRestart(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, generation string }{
		{"Should omit the restart generation for an ordinary request", ""},
		{"Should pass the update executor generation", "update-executor"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			client := &daemonClient{
				target: LocalClientTarget("/tmp/compozy.sock"),
				httpClient: &http.Client{Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
					if req.Method != http.MethodPost || req.URL.Path != "/api/settings/actions/restart" ||
						req.Header.Get(compozyupdate.RestartExecutorHeader) != tc.generation {
						t.Fatalf("unexpected restart request: %s %s", req.Method, req.URL.Path)
					}
					return newHTTPResponse(
						http.StatusAccepted,
						`{"operation_id":"restart-id","status":"stopping"}`,
					), nil
				})},
			}
			ctx := t.Context()
			if tc.generation != "" {
				ctx = compozyupdate.WithRestartExecutor(ctx, tc.generation)
			}
			got, err := client.TriggerSettingsRestart(ctx)
			if err != nil || got.OperationID != "restart-id" {
				t.Fatalf("TriggerSettingsRestart() = %#v, %v, want accepted restart", got, err)
			}
		})
	}
}

func TestUnixSocketClientUpdateSettingsAttentionRoundTripsContract(t *testing.T) {
	t.Parallel()

	mutedWorkspaces := []string{"ws_0123456789abcdef"}
	want := UpdateSettingsAttentionRequest{Config: contract.UpdateSettingsAttentionPayload{
		Toasts: false, Sound: false, System: true,
		MutedWorkspaces: &mutedWorkspaces,
	}}
	client := &daemonClient{
		target: LocalClientTarget("/tmp/compozy.sock"),
		httpClient: &http.Client{Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
			if req.Method != http.MethodPatch || req.URL.Path != "/api/settings/attention" {
				t.Fatalf("request = %s %s, want PATCH /api/settings/attention", req.Method, req.URL.Path)
			}
			var got UpdateSettingsAttentionRequest
			if err := json.NewDecoder(req.Body).Decode(&got); err != nil {
				t.Fatalf("decode attention body: %v", err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("attention request = %#v, want %#v", got, want)
			}
			return newHTTPResponse(
				http.StatusOK,
				`{"section":"attention","scope":"global","applied":true,"lifecycle":"live","next_action":"none"}`,
			), nil
		})},
	}

	result, err := client.UpdateSettingsAttention(t.Context(), want)
	if err != nil {
		t.Fatalf("UpdateSettingsAttention() error = %v", err)
	}
	if string(result.Section) != string(contract.SettingsSectionAttention) || !result.Applied {
		t.Fatalf("UpdateSettingsAttention() = %#v, want applied attention", result)
	}
}

func TestUnixSocketClientUpdateSettingsProviderUsageSendsCollectionProfile(t *testing.T) {
	t.Parallel()

	want := UpdateSettingsProviderUsageRequest{Config: contract.SettingsProviderUsagePayload{
		Enabled: true, RefreshInterval: "5m0s",
		Providers: map[string]contract.SettingsProviderUsageProviderPayload{
			"claude": {KeychainAccess: new(true)},
		},
	}}
	for _, tc := range []struct {
		profile string
		query   string
	}{
		{profile: "work", query: "collection_profile=work"},
		{profile: "", query: ""},
	} {
		client := &daemonClient{
			target: LocalClientTarget("/tmp/compozy.sock"),
			httpClient: &http.Client{Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
				if req.Method != http.MethodPatch || req.URL.Path != "/api/settings/provider-usage" {
					t.Fatalf("request = %s %s, want PATCH /api/settings/provider-usage", req.Method, req.URL.Path)
				}
				if req.URL.RawQuery != tc.query {
					t.Fatalf("query = %q, want %q", req.URL.RawQuery, tc.query)
				}
				var got UpdateSettingsProviderUsageRequest
				if err := json.NewDecoder(req.Body).Decode(&got); err != nil {
					t.Fatalf("decode provider usage body: %v", err)
				}
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("provider usage request = %#v, want %#v", got, want)
				}
				return newHTTPResponse(
					http.StatusOK,
					`{"section":"provider-usage","scope":"user","applied":true,"lifecycle":"live","next_action":"none"}`,
				), nil
			})},
		}
		if _, err := client.UpdateSettingsProviderUsage(t.Context(), want, tc.profile); err != nil {
			t.Fatalf("UpdateSettingsProviderUsage(%q) error = %v", tc.profile, err)
		}
	}
}

func TestUnixSocketClientUpdateSettingsShellRoundTripsContract(t *testing.T) {
	t.Parallel()

	want := UpdateSettingsShellRequest{Config: contract.SettingsShellPayload{
		Sessions: contract.SettingsShellSessionsPayload{Sort: "attention", Scope: "all-workspaces"},
	}}
	client := &daemonClient{
		target: LocalClientTarget("/tmp/compozy.sock"),
		httpClient: &http.Client{Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
			if req.Method != http.MethodPatch || req.URL.Path != "/api/settings/shell" {
				t.Fatalf("request = %s %s, want PATCH /api/settings/shell", req.Method, req.URL.Path)
			}
			var got UpdateSettingsShellRequest
			if err := json.NewDecoder(req.Body).Decode(&got); err != nil {
				t.Fatalf("decode shell body: %v", err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("shell request = %#v, want %#v", got, want)
			}
			return newHTTPResponse(
				http.StatusOK,
				`{"section":"shell","scope":"global","applied":true,"lifecycle":"live","next_action":"none"}`,
			), nil
		})},
	}

	result, err := client.UpdateSettingsShell(t.Context(), want)
	if err != nil {
		t.Fatalf("UpdateSettingsShell() error = %v", err)
	}
	if string(result.Section) != string(contract.SettingsSectionShell) || !result.Applied {
		t.Fatalf("UpdateSettingsShell() = %#v, want applied shell", result)
	}
}

func TestUnixSocketClientSessionAttentionReadsUseCanonicalRoutes(t *testing.T) {
	t.Parallel()

	client := &daemonClient{
		target: LocalClientTarget("/tmp/compozy.sock"),
		httpClient: &http.Client{Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
			switch {
			case req.Method == http.MethodGet && req.URL.Path == "/api/sessions/attention-summary":
				return newHTTPResponse(http.StatusOK, `{"needs_you":2,"finished":1,"by_workspace":[]}`), nil
			case req.Method == http.MethodGet && req.URL.Path == "/api/sessions/sess-1":
				return newHTTPResponse(
					http.StatusOK,
					`{"session":{"id":"sess-1","workspace_id":"ws-1","state":"active","created_at":"2026-08-16T12:00:00Z","updated_at":"2026-08-16T12:00:00Z"}}`,
				), nil
			case req.Method == http.MethodGet &&
				req.URL.Path == "/api/workspaces/ws-1/sessions/sess-1/interactions":
				got := req.URL.Query()["status"]
				want := []string{"pending", "orphaned"}
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("interaction statuses = %#v, want %#v", got, want)
				}
				return newHTTPResponse(http.StatusOK, `{"interactions":[]}`), nil
			default:
				t.Fatalf("unexpected request = %s %s?%s", req.Method, req.URL.Path, req.URL.RawQuery)
				return nil, errors.New("unexpected request")
			}
		})},
	}

	summary, err := client.GetSessionAttentionSummary(t.Context())
	if err != nil {
		t.Fatalf("GetSessionAttentionSummary() error = %v", err)
	}
	if summary.NeedsYou != 2 || summary.Finished != 1 {
		t.Fatalf("GetSessionAttentionSummary() = %#v, want 2/1", summary)
	}
	interactions, err := client.ListSessionInteractions(
		t.Context(), "sess-1", []string{" pending ", "", "orphaned"},
	)
	if err != nil {
		t.Fatalf("ListSessionInteractions() error = %v", err)
	}
	if len(interactions.Interactions) != 0 {
		t.Fatalf("ListSessionInteractions() = %#v, want empty list", interactions)
	}
}

func TestUnixSocketClientLoopCatalog(t *testing.T) {
	t.Parallel()

	t.Run("Should serialize every bounded catalog query field", func(t *testing.T) {
		t.Parallel()

		client := &daemonClient{
			target: LocalClientTarget("/tmp/compozy.sock"),
			httpClient: &http.Client{
				Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
					if req.Method != http.MethodGet || req.URL.Path != "/api/workspaces/ws-1/loops" {
						t.Fatalf("request = %s %s, want GET Loop catalog", req.Method, req.URL.Path)
					}
					want := map[string]string{
						"q":        "release plan",
						"kind":     "workspace",
						"category": "delivery",
						"status":   "running",
						"sort":     "name",
						"cursor":   "next/+=?",
						"limit":    "17",
					}
					for name, value := range want {
						if got := req.URL.Query().Get(name); got != value {
							t.Fatalf("query %s = %q, want %q", name, got, value)
						}
					}
					return newHTTPResponse(
						http.StatusOK,
						`{"loops":[],"facets":{"kinds":{},"categories":{},"statuses":{}},"page":{"has_more":false,"total":0,"limit":17}}`,
					), nil
				}),
			},
		}

		response, err := client.ListLoops(t.Context(), "ws-1", LoopListQuery{
			Search:   "release plan",
			Kind:     "workspace",
			Category: "delivery",
			Status:   "running",
			Sort:     "name",
			Cursor:   "next/+=?",
			Limit:    17,
		})
		if err != nil {
			t.Fatalf("ListLoops() error = %v", err)
		}
		if response.Page.Total != 0 || response.Page.Limit != 17 || response.Loops == nil {
			t.Fatalf("ListLoops() = %#v, want explicit empty counted page", response)
		}
	})
}

func TestUnixSocketClientLoopMutationsSendIdentityHeaders(t *testing.T) {
	t.Parallel()

	credentials := agentidentity.Credentials{
		SessionID: "sess-author",
		AgentName: "coder",
	}
	client := &daemonClient{
		target: LocalClientTarget("/tmp/compozy.sock"),
		httpClient: &http.Client{
			Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
				assertAgentRequestHeaders(t, req, credentials)
				switch {
				case req.Method == http.MethodPost && req.URL.Path == "/api/workspaces/ws-1/loops/release/run":
					if got := req.URL.Query().Get("dry"); got != "true" {
						t.Fatalf("run dry query = %q, want true", got)
					}
					return newHTTPResponse(
						http.StatusOK,
						`{"dry_run":{"loop_name":"release","resolved_inputs":{},"generation":1,"nodes":[],"contract":{},"effective_config":{}}}`,
					), nil
				case req.Method == http.MethodPost && req.URL.Path == "/api/workspaces/ws-1/loop-runs/run-1/approve":
					var payload contract.ApproveLoopRunRequest
					if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
						t.Fatalf("json.Decode(approve body) error = %v", err)
					}
					if payload.GateID != "human" || payload.Decision != contract.LoopGateDecisionApprove {
						t.Fatalf("approve body = %#v, want human/approve", payload)
					}
					return newHTTPResponse(http.StatusOK, `{"ok":true}`), nil
				default:
					t.Fatalf("unexpected request = %s %s", req.Method, req.URL.Path)
					return nil, nil
				}
			}),
		},
	}

	t.Run("Should send identity when starting a Loop run", func(t *testing.T) {
		t.Parallel()

		response, err := client.RunLoop(
			t.Context(),
			"ws-1",
			"release",
			contract.RunLoopRequest{Inputs: map[string]any{"target": "prod"}},
			true,
			credentials,
		)
		if err != nil {
			t.Fatalf("RunLoop() error = %v", err)
		}
		if response.DryRun == nil || response.DryRun.LoopName != "release" {
			t.Fatalf("RunLoop() = %#v, want release dry run", response)
		}
	})

	t.Run("Should send identity when approving a Loop gate", func(t *testing.T) {
		t.Parallel()

		err := client.ApproveLoopRun(
			t.Context(),
			"ws-1",
			"run-1",
			contract.ApproveLoopRunRequest{GateID: "human", Decision: contract.LoopGateDecisionApprove},
			credentials,
		)
		if err != nil {
			t.Fatalf("ApproveLoopRun() error = %v", err)
		}
	})
}

func TestUnixSocketClientErrorsRedactSensitiveMaterial(t *testing.T) {
	t.Parallel()

	t.Run("Should redact claim tokens from API errors", func(t *testing.T) {
		t.Parallel()

		rawToken := "compozy_claim_CLIENTERRORTOKEN123"
		client := &daemonClient{
			target: LocalClientTarget("/tmp/compozy.sock"),
			httpClient: &http.Client{
				Transport: roundTripperFunc(func(*http.Request) (*http.Response, error) {
					return newHTTPResponse(
						http.StatusConflict,
						`{"error":"invalid claim token: `+rawToken+`"}`,
					), nil
				}),
			},
		}
		_, err := client.GetLoopExecution(t.Context(), "ws-1", "run-1", "exec-1")
		if err == nil {
			t.Fatal("GetLoopExecution() error = nil, want redacted API error")
		}
		if strings.Contains(err.Error(), rawToken) || !strings.Contains(err.Error(), "compozy_claim_[REDACTED]") {
			t.Fatalf("error = %q, want redacted claim token", err.Error())
		}
	})

	t.Run("Should redact MCP OAuth and secret binding material from API errors", func(t *testing.T) {
		t.Parallel()

		err := readAPIErrorBody(
			http.StatusInternalServerError,
			"500 Internal Server Error",
			[]byte(
				`{"error":"mcp_auth_token=raw-mcp access_token=raw-access authorization_code=raw-code code_verifier=raw-verifier secret_binding=raw-binding compozy_claim_CLIENTERRORTOKEN456"}`,
			),
		)
		if err == nil {
			t.Fatal("readAPIErrorBody() error = nil, want redacted API error")
		}
		for _, leaked := range []string{
			"raw-mcp",
			"raw-access",
			"raw-code",
			"raw-verifier",
			"raw-binding",
			"compozy_claim_CLIENTERRORTOKEN456",
		} {
			if strings.Contains(err.Error(), leaked) {
				t.Fatalf("readAPIErrorBody() error = %q leaked %q", err.Error(), leaked)
			}
		}
		if !strings.Contains(err.Error(), "[REDACTED]") {
			t.Fatalf("readAPIErrorBody() error = %q, want redacted markers", err.Error())
		}
	})

	t.Run("Should redact structured tool API errors", func(t *testing.T) {
		t.Parallel()

		err := readAPIErrorBody(
			http.StatusBadGateway,
			"502 Bad Gateway",
			[]byte(`{"error":{"code":"backend_failed","message":"pkce_verifier=raw-pkce refresh_token=raw-refresh"}}`),
		)
		if err == nil {
			t.Fatal("readAPIErrorBody(tool error) error = nil, want redacted tool API error")
		}
		if strings.Contains(err.Error(), "raw-pkce") || strings.Contains(err.Error(), "raw-refresh") {
			t.Fatalf("readAPIErrorBody(tool error) error = %q, want sensitive values redacted", err.Error())
		}
	})

	t.Run("Should preserve actionable diagnostics from shared API errors", func(t *testing.T) {
		t.Parallel()

		err := readAPIErrorBody(
			http.StatusUnprocessableEntity,
			"422 Unprocessable Entity",
			[]byte(
				`{"error":"provider model not found","diagnostic":{"id":"provider.models.model_not_found","code":"model_not_found","category":"provider","title":"Provider model not found","message":"Choose a current model.","severity":"error","freshness":"live"}}`,
			),
		)
		if err == nil {
			t.Fatal("readAPIErrorBody(diagnostic) error = nil")
		}
		item, ok := diagnosticspkg.ItemFromError(err)
		if !ok || item.Code != contract.CodeModelNotFound {
			t.Fatalf("diagnostic = %#v, %v; want model_not_found", item, ok)
		}
	})

	t.Run("Should preserve the extension operation error envelope", func(t *testing.T) {
		t.Parallel()

		err := readAPIErrorBody(
			http.StatusConflict,
			"409 Conflict",
			[]byte(
				`{"error":"agent conflict","code":"extension_agent_conflict","agents":["writer"],"diagnostic":{"id":"extension.agent_conflict","code":"extension_agent_conflict","category":"extension","title":"Extension agents conflict","message":"The writer agent already exists.","severity":"error","freshness":"live","suggested_command":"compozy extension inventory alpha"}}`,
			),
		)

		operationErr, operationErrMatched := errors.AsType[*extensionOperationAPIError](err)
		if !operationErrMatched {
			t.Fatalf("readAPIErrorBody() error = %T %v, want extensionOperationAPIError", err, err)
		}
		payload := operationErr.extensionOperationErrorPayload()
		if payload.Code != diagnosticcontract.CodeExtensionAgentConflict ||
			!reflect.DeepEqual(payload.Agents, []string{"writer"}) {
			t.Fatalf("extension operation payload = %#v", payload)
		}
		item, ok := diagnosticspkg.ItemFromError(err)
		if !ok || item.SuggestedCommand !=
			"compozy extension inventory alpha" {
			t.Fatalf("diagnostic = %#v, %v", item, ok)
		}
	})
}

func TestUnixSocketClientToolMethods(t *testing.T) {
	t.Parallel()

	client := &daemonClient{
		target: LocalClientTarget("/tmp/compozy.sock"),
		httpClient: &http.Client{
			Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
				switch {
				case req.Method == http.MethodGet && req.URL.Path == "/api/tools":
					if req.URL.Query().Get("workspace_id") != "ws-1" ||
						req.URL.Query().Get("session_id") != "sess-1" ||
						req.URL.Query().Get("agent_name") != "coder" {
						t.Fatalf("tool list query = %s, want scoped query", req.URL.RawQuery)
					}
					return newHTTPResponse(http.StatusOK, string(mustJSON(t, sampleToolsResponse()))), nil
				case req.Method == http.MethodPost && req.URL.Path == "/api/tools/search":
					var request ToolSearchRequest
					if err := json.NewDecoder(req.Body).Decode(&request); err != nil {
						t.Fatalf("decode search body: %v", err)
					}
					if request.Query != "skill" || request.Limit != 2 || request.WorkspaceID != "ws-1" {
						t.Fatalf("tool search request = %#v, want scoped search", request)
					}
					return newHTTPResponse(http.StatusOK, string(mustJSON(t, sampleToolsResponse()))), nil
				case req.Method == http.MethodGet && req.URL.Path == "/api/tools/compozy__skill_view":
					if req.URL.Query().Get("workspace_id") != "ws-1" {
						t.Fatalf("tool info query = %s, want workspace_id=ws-1", req.URL.RawQuery)
					}
					return newHTTPResponse(
						http.StatusOK,
						string(mustJSON(t, ToolResponseRecord{Tool: sampleToolsResponse().Tools[0]})),
					), nil
				case req.Method == http.MethodPost && req.URL.Path == "/api/tools/compozy__tool_info/invoke":
					var request ToolInvokeRequest
					if err := json.NewDecoder(req.Body).Decode(&request); err != nil {
						t.Fatalf("decode invoke body: %v", err)
					}
					if string(request.Input) != `{"tool_id":"compozy__skill_view"}` ||
						request.SessionID != "sess-1" ||
						len(request.SensitiveInputFields) != 1 ||
						request.SensitiveInputFields[0] != "token" {
						t.Fatalf("invoke request = %#v, want scoped tool input", request)
					}
					response := sampleInvokeResponse()
					response.Result.Preview = "token=compozy_claim_secret"
					response.Result.Structured = json.RawMessage(
						`{"access_token":"super-secret","completion_tokens":9}`,
					)
					return newHTTPResponse(http.StatusOK, string(mustJSON(t, response))), nil
				case req.Method == http.MethodGet && req.URL.Path == "/api/toolsets":
					if req.URL.Query().Get("agent_name") != "coder" {
						t.Fatalf("toolsets query = %s, want agent_name=coder", req.URL.RawQuery)
					}
					return newHTTPResponse(http.StatusOK, string(mustJSON(t, sampleToolsetsResponse()))), nil
				case req.Method == http.MethodGet && req.URL.Path == "/api/toolsets/compozy__catalog":
					if req.URL.Query().Get("session_id") != "sess-1" {
						t.Fatalf("toolset info query = %s, want session_id=sess-1", req.URL.RawQuery)
					}
					return newHTTPResponse(
						http.StatusOK,
						string(mustJSON(t, ToolsetResponseRecord{Toolset: sampleToolsetsResponse().Toolsets[0]})),
					), nil
				default:
					t.Fatalf("unexpected request = %s %s", req.Method, req.URL.Path)
					return nil, nil
				}
			}),
		},
	}

	t.Run("Should list tools", func(t *testing.T) {
		t.Parallel()

		response, err := client.ListTools(t.Context(), ToolQuery{
			WorkspaceID: "ws-1",
			SessionID:   "sess-1",
			AgentName:   "coder",
		})
		if err != nil {
			t.Fatalf("ListTools() error = %v", err)
		}
		if len(response.Tools) != 2 {
			t.Fatalf("ListTools() count = %d, want 2", len(response.Tools))
		}
	})

	t.Run("Should search tools", func(t *testing.T) {
		t.Parallel()

		response, err := client.SearchTools(t.Context(), ToolSearchRequest{
			Query:       " skill ",
			Limit:       2,
			WorkspaceID: " ws-1 ",
		})
		if err != nil {
			t.Fatalf("SearchTools() error = %v", err)
		}
		if len(response.Tools) != 2 {
			t.Fatalf("SearchTools() count = %d, want 2", len(response.Tools))
		}
	})

	t.Run("Should get tool info", func(t *testing.T) {
		t.Parallel()

		response, err := client.GetTool(t.Context(), toolspkg.ToolIDSkillView.String(), ToolQuery{
			WorkspaceID: "ws-1",
		})
		if err != nil {
			t.Fatalf("GetTool() error = %v", err)
		}
		if response.Tool.Descriptor.ToolID != toolspkg.ToolIDSkillView {
			t.Fatalf("GetTool() id = %q, want %q", response.Tool.Descriptor.ToolID, toolspkg.ToolIDSkillView)
		}
	})

	t.Run("Should invoke tool", func(t *testing.T) {
		t.Parallel()

		response, err := client.InvokeTool(t.Context(), toolspkg.ToolIDToolInfo.String(), ToolInvokeRequest{
			SessionID:            " sess-1 ",
			Input:                json.RawMessage(`{"tool_id":"compozy__skill_view"}`),
			SensitiveInputFields: []string{" token "},
		})
		if err != nil {
			t.Fatalf("InvokeTool() error = %v", err)
		}
		if response.ToolID != toolspkg.ToolIDToolInfo {
			t.Fatalf("InvokeTool() id = %q, want %q", response.ToolID, toolspkg.ToolIDToolInfo)
		}
		encoded := string(mustJSON(t, response))
		if strings.Contains(encoded, "compozy_claim_secret") || strings.Contains(encoded, "super-secret") {
			t.Fatalf("InvokeTool() leaked sensitive result fields: %s", encoded)
		}
		if !strings.Contains(encoded, "completion_tokens") {
			t.Fatalf("InvokeTool() response = %s, want benign token metrics preserved", encoded)
		}
	})

	t.Run("Should decode approval-required invoke response as an error", func(t *testing.T) {
		t.Parallel()

		approvalClient := &daemonClient{
			target: LocalClientTarget("/tmp/compozy.sock"),
			httpClient: &http.Client{Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
				if req.Method != http.MethodPost || req.URL.Path != "/api/tools/compozy__workspace_info/invoke" {
					t.Fatalf("unexpected request = %s %s", req.Method, req.URL.Path)
				}
				return newHTTPResponse(
					http.StatusAccepted,
					`{"error":{"code":"tool_approval_required","message":"tool approval required","tool_id":"compozy__workspace_info","reason_codes":["approval_token_missing","approval_required"],"layer":"approval"}}`,
				), nil
			})},
		}

		_, err := approvalClient.InvokeTool(
			t.Context(),
			toolspkg.ToolIDWorkspaceInfo.String(),
			ToolInvokeRequest{SessionID: "sess-deny", Input: json.RawMessage(`{"workspace":"qa-secondary"}`)},
		)
		if err == nil {
			t.Fatal("InvokeTool() error = nil, want approval-required error")
		}
		apiErr, ok := errors.AsType[*toolAPIError](err)
		if !ok {
			t.Fatalf("InvokeTool() error = %T, want *toolAPIError", err)
		}
		response := apiErr.Response()
		if response.Error.Code != toolspkg.ErrorCodeApprovalRequired ||
			response.Error.ToolID != toolspkg.ToolIDWorkspaceInfo ||
			!slices.Contains(response.Error.ReasonCodes, toolspkg.ReasonApprovalTokenMissing) {
			t.Fatalf("InvokeTool() error response = %#v, want preserved approval payload", response)
		}
	})

	t.Run("Should list toolsets", func(t *testing.T) {
		t.Parallel()

		response, err := client.ListToolsets(t.Context(), ToolQuery{AgentName: "coder"})
		if err != nil {
			t.Fatalf("ListToolsets() error = %v", err)
		}
		if len(response.Toolsets) != 2 {
			t.Fatalf("ListToolsets() count = %d, want 2", len(response.Toolsets))
		}
	})

	t.Run("Should get toolset", func(t *testing.T) {
		t.Parallel()

		response, err := client.GetToolset(t.Context(), toolspkg.ToolsetIDCatalog.String(), ToolQuery{
			SessionID: "sess-1",
		})
		if err != nil {
			t.Fatalf("GetToolset() error = %v", err)
		}
		if response.Toolset.ID != toolspkg.ToolsetIDCatalog {
			t.Fatalf("GetToolset() id = %q, want %q", response.Toolset.ID, toolspkg.ToolsetIDCatalog)
		}
	})
}

func TestNearestCLIWorkspaceRoute(t *testing.T) {
	t.Parallel()

	t.Run("Should choose the nearest registered enclosing root", func(t *testing.T) {
		t.Parallel()

		root := t.TempDir()
		parent := filepath.Join(root, "alpha")
		nested := filepath.Join(parent, "nested")
		target := filepath.Join(nested, "src")
		for _, path := range []string{target, filepath.Join(root, "alpha-2")} {
			if err := os.MkdirAll(path, 0o755); err != nil {
				t.Fatalf("MkdirAll(%q) error = %v", path, err)
			}
		}
		ref, err := nearestCLIWorkspaceRoute(
			target,
			[]WorkspaceRecord{
				{ID: "ws-parent", RootDir: parent},
				{ID: "ws-nested", RootDir: nested},
				{ID: "ws-prefix", RootDir: filepath.Join(root, "alpha-2")},
			},
		)
		if err != nil {
			t.Fatalf("nearestCLIWorkspaceRoute() error = %v", err)
		}
		if ref != "ws-nested" {
			t.Fatalf("nearestCLIWorkspaceRoute() = %q, want %q", ref, "ws-nested")
		}
	})

	t.Run("Should reject path prefix collisions", func(t *testing.T) {
		t.Parallel()

		root := t.TempDir()
		registered := filepath.Join(root, "alpha")
		target := filepath.Join(root, "alpha-2", "src")
		for _, path := range []string{registered, target} {
			if err := os.MkdirAll(path, 0o755); err != nil {
				t.Fatalf("MkdirAll(%q) error = %v", path, err)
			}
		}
		_, err := nearestCLIWorkspaceRoute(
			target,
			[]WorkspaceRecord{{ID: "ws-alpha", RootDir: registered}},
		)
		canonicalTarget, canonicalErr := canonicalCLIWorkspacePath(target)
		if canonicalErr != nil {
			t.Fatalf("canonicalCLIWorkspacePath(%q) error = %v", target, canonicalErr)
		}
		pathErr, pathErrMatched := errors.AsType[*workspacePathNotRegisteredError](err)
		if !pathErrMatched || pathErr.path != canonicalTarget {
			t.Fatalf("nearestCLIWorkspaceRoute() error = %v, want unregistered path error for %q", err, target)
		}
	})

	t.Run("Should reject a nonexistent nested path", func(t *testing.T) {
		t.Parallel()

		root := t.TempDir()
		target := filepath.Join(root, "missing")
		_, err := nearestCLIWorkspaceRoute(
			target,
			[]WorkspaceRecord{{ID: "ws-alpha", RootDir: root}},
		)
		if err == nil || !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("nearestCLIWorkspaceRoute() error = %v, want os.ErrNotExist", err)
		}
	})
}

func TestUnixSocketClientToolMethodsReturnStructuredErrors(t *testing.T) {
	t.Parallel()

	client := &daemonClient{
		target: LocalClientTarget("/tmp/compozy.sock"),
		httpClient: &http.Client{
			Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
				switch {
				case strings.HasPrefix(req.URL.Path, "/api/tools"),
					strings.HasPrefix(req.URL.Path, "/api/toolsets"):
					return newHTTPResponse(
						http.StatusUnprocessableEntity,
						`{"error":{"code":"tool_unavailable","message":"tool token=super-secret unavailable","tool_id":"compozy__skill_view","reason_codes":["backend_unhealthy"],"layer":"registry","details":{"secret":"super-secret"}}}`,
					), nil
				default:
					t.Fatalf("unexpected request = %s %s", req.Method, req.URL.Path)
					return nil, nil
				}
			}),
		},
	}

	testCases := []struct {
		name string
		run  func(context.Context) error
	}{
		{
			name: "Should return list tools error",
			run: func(ctx context.Context) error {
				_, err := client.ListTools(ctx, ToolQuery{})
				return err
			},
		},
		{
			name: "Should return search tools error",
			run: func(ctx context.Context) error {
				_, err := client.SearchTools(ctx, ToolSearchRequest{Query: "skill"})
				return err
			},
		},
		{
			name: "Should return get tool error",
			run: func(ctx context.Context) error {
				_, err := client.GetTool(ctx, toolspkg.ToolIDSkillView.String(), ToolQuery{})
				return err
			},
		},
		{
			name: "Should return invoke tool error",
			run: func(ctx context.Context) error {
				_, err := client.InvokeTool(ctx, toolspkg.ToolIDToolInfo.String(), ToolInvokeRequest{})
				return err
			},
		},
		{
			name: "Should return list toolsets error",
			run: func(ctx context.Context) error {
				_, err := client.ListToolsets(ctx, ToolQuery{})
				return err
			},
		},
		{
			name: "Should return get toolset error",
			run: func(ctx context.Context) error {
				_, err := client.GetToolset(ctx, toolspkg.ToolsetIDCatalog.String(), ToolQuery{})
				return err
			},
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			err := tc.run(t.Context())

			toolErr, toolErrMatched := errors.AsType[*toolAPIError](err)
			if !toolErrMatched {
				t.Fatalf("tool client error = %T %[1]v, want toolAPIError", err)
			}
			if strings.Contains(toolErr.Error(), "super-secret") {
				t.Fatalf("tool client error leaked secret: %v", toolErr)
			}
			response := toolErr.Response()
			if response.Error.Code != toolspkg.ErrorCodeUnavailable ||
				len(response.Error.Details) > 0 ||
				response.Error.ReasonCodes[0] != toolspkg.ReasonBackendUnhealthy {
				t.Fatalf("tool client error response = %#v, want sanitized unavailable error", response.Error)
			}
		})
	}
}

func TestUnixSocketClientHostedMCPMethods(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve the inner input schema in the hosted UDS client [UT-055]", func(t *testing.T) {
		t.Parallel()
		client := &daemonClient{
			target:               LocalClientTarget("/tmp/compozy.sock"),
			hostedMCPCallTimeout: time.Second,
			streamClient: &http.Client{Transport: roundTripperFunc(func(*http.Request) (*http.Response, error) {
				return newHTTPResponse(
					http.StatusBadRequest,
					`{"error":{"code":"tool_invalid_input","tool_id":"mcp__fixture__echo","message":"invalid tool request","reason_codes":["schema_invalid"],"input_schema":{"type":"object"}}}`,
				), nil
			})},
		}
		_, err := client.CallHostedMCP(
			t.Context(),
			mcppkg.HostedCallRequest{
				BindID:   "bind",
				ToolName: "compozy__tool_call",
				Input:    []byte(`{"tool_id":"mcp__fixture__echo"}`),
			},
		)
		failure, ok := errors.AsType[*toolAPIError](err)
		if !ok || string(failure.Response().Error.InputSchema) != `{"type":"object"}` {
			t.Fatalf("schema error = %v", err)
		}
	})

	t.Run("Should send the installed projection digest for a list refresh", func(t *testing.T) {
		t.Parallel()
		client := &daemonClient{target: LocalClientTarget("/tmp/compozy.sock"), httpClient: &http.Client{
			Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
				query := req.URL.Query()
				if req.URL.Path != "/api/internal/hosted-mcp/projection" || query.Get("bind_id") != "bind-current" ||
					query.Get("installed_digest") != "current" || query.Has("stream_snapshot") {
					t.Fatalf("unexpected projection request: %s", req.URL)
				}
				return newHTTPResponse(http.StatusOK, `{"digest":"current"}`), nil
			}),
		}}
		response, err := client.RefreshHostedMCPProjection(t.Context(), "bind-current", "current")
		if err != nil || response.Digest != "current" || response.Tools != nil {
			t.Fatalf("refresh=%+v, %v", response, err)
		}
	})

	t.Run("Should fetch a complete large catalog after a projection notification", func(t *testing.T) {
		t.Parallel()
		projection := mcppkg.HostedProjectionResponse{
			Digest: "current",
			Tools: []toolspkg.ToolView{{Descriptor: toolspkg.Descriptor{
				ID: "mcp__large__echo", Description: strings.Repeat("x", 2*1024*1024),
			}}},
		}
		payload, err := json.Marshal(projection)
		if err != nil {
			t.Fatal(err)
		}
		// The unary budget does not apply to a catalog read of an open stream.
		unary := &http.Client{Transport: roundTripperFunc(func(*http.Request) (*http.Response, error) {
			return nil, context.DeadlineExceeded
		})}
		target := LocalClientTarget("/tmp/compozy.sock")
		client := &daemonClient{target: target, httpClient: unary, streamClient: &http.Client{
			Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
				switch req.URL.Path {
				case "/api/internal/hosted-mcp/projection/stream":
					if req.URL.Query().Get("notifications_only") != "true" ||
						req.URL.Query().Get("bind_id") != "bind-large" {
						t.Fatalf("stream query = %s", req.URL.RawQuery)
					}
					return newHTTPResponse(
						http.StatusOK,
						"event: projection_changed\ndata: {\"digest\":\"older\"}\n\n",
					), nil
				case "/api/internal/hosted-mcp/projection":
					if req.URL.Query().Get("bind_id") != "bind-large" ||
						req.URL.Query().Get("stream_snapshot") != "true" {
						t.Fatalf("projection query = %s", req.URL.RawQuery)
					}
					return newHTTPResponse(http.StatusOK, string(payload)), nil
				default:
					t.Fatalf("unexpected path: %s", req.URL.Path)
					return nil, nil
				}
			}),
		}}
		var received []mcppkg.HostedProjectionResponse
		if err := client.StreamHostedMCPProjection(
			t.Context(),
			"bind-large",
			"before",
			func(snapshot mcppkg.HostedProjectionResponse) error {
				received = append(received, snapshot)
				return nil
			},
		); err != nil {
			t.Fatal(err)
		}
		if len(received) != 1 {
			t.Fatal("projection notification did not deliver the complete current catalog")
		}
		encoded, err := json.Marshal(received[0])
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(encoded, payload) {
			t.Fatalf("catalog changed in transit: received %d bytes, want %d", len(encoded), len(payload))
		}
	})

	t.Run("Should exercise hosted MCP client methods", func(t *testing.T) {
		t.Parallel()

		client := &daemonClient{
			hostedMCPCallTimeout: hostedMCPLongestFiniteWait + defaultUnixSocketClientTimeout,
			target:               LocalClientTarget("/tmp/compozy.sock"),
			httpClient: &http.Client{
				Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
					switch {
					case req.Method == http.MethodPost && req.URL.Path == "/api/internal/hosted-mcp/bind":
						var request mcppkg.HostedBindRequest
						if err := json.NewDecoder(req.Body).Decode(&request); err != nil {
							t.Fatalf("decode bind body: %v", err)
						}
						if request.SessionID != "sess-1" || request.Nonce != "nonce-test" {
							t.Fatalf("bind request = %#v, want session and nonce", request)
						}
						return newHTTPResponse(
							http.StatusOK,
							`{"bind_id":"bind-1","scope":{"session_id":"sess-1","workspace_id":"ws-1","agent_name":"coder"},"tools":[],"digest":"digest-1"}`,
						), nil
					case req.Method == http.MethodGet && req.URL.Path == "/api/internal/hosted-mcp/projection":
						if req.URL.Query().Get("bind_id") != "bind-1" {
							t.Fatalf("projection query = %s, want bind_id", req.URL.RawQuery)
						}
						return newHTTPResponse(http.StatusOK, `{"tools":[],"digest":"digest-2"}`), nil
					case req.Method == http.MethodGet && req.URL.Path == "/api/internal/hosted-mcp/projection/stream":
						if req.URL.Query().Get("bind_id") != "bind-1" ||
							req.URL.Query().Get("last_digest") != "digest-1" {
							t.Fatalf("projection stream query = %s, want bind_id and last_digest", req.URL.RawQuery)
						}
						return newHTTPResponse(
							http.StatusOK,
							"event: ignored\n"+
								"data: {}\n\n"+
								"event: projection\n"+
								"data: {\"tools\":[],\"digest\":\"digest-3\"}\n\n",
						), nil
					case req.Method == http.MethodPost && req.URL.Path == "/api/internal/hosted-mcp/tools/call":
						var request mcppkg.HostedCallRequest
						if err := json.NewDecoder(req.Body).Decode(&request); err != nil {
							t.Fatalf("decode hosted call body: %v", err)
						}
						if request.BindID != "bind-1" ||
							request.ToolName != "skill_view" ||
							string(request.Input) != `{"ok":true}` {
							t.Fatalf("hosted call request = %#v, want bound tool call", request)
						}
						return newHTTPResponse(
							http.StatusOK,
							`{"result":{"structured":{"ok":true},"preview":"ok","bytes":2,"duration_ms":1}}`,
						), nil
					case req.Method == http.MethodPost && req.URL.Path == "/api/internal/hosted-mcp/release":
						var request mcppkg.HostedReleaseRequest
						if err := json.NewDecoder(req.Body).Decode(&request); err != nil {
							t.Fatalf("decode release body: %v", err)
						}
						if request.BindID != "bind-1" {
							t.Fatalf("release request = %#v, want bind-1", request)
						}
						return newHTTPResponse(http.StatusNoContent, ""), nil
					default:
						t.Fatalf("unexpected request = %s %s", req.Method, req.URL.Path)
						return nil, nil
					}
				}),
			},
		}

		bind, err := client.BindHostedMCP(t.Context(), mcppkg.HostedBindRequest{
			SessionID: "sess-1",
			Nonce:     "nonce-test",
		})
		if err != nil {
			t.Fatalf("BindHostedMCP() error = %v", err)
		}
		if bind.BindID != "bind-1" || bind.Scope.SessionID != "sess-1" || bind.Digest != "digest-1" {
			t.Fatalf("BindHostedMCP() = %#v, want bind response", bind)
		}

		projection, err := client.HostedMCPProjection(t.Context(), " bind-1 ")
		if err != nil {
			t.Fatalf("HostedMCPProjection() error = %v", err)
		}
		if projection.Digest != "digest-2" {
			t.Fatalf("HostedMCPProjection() digest = %q, want digest-2", projection.Digest)
		}

		var streamedDigest string
		err = client.StreamHostedMCPProjection(
			t.Context(),
			" bind-1 ",
			" digest-1 ",
			func(snapshot mcppkg.HostedProjectionResponse) error {
				streamedDigest = snapshot.Digest
				return nil
			},
		)
		if err != nil {
			t.Fatalf("StreamHostedMCPProjection() error = %v", err)
		}
		if streamedDigest != "digest-3" {
			t.Fatalf("streamed digest = %q, want digest-3", streamedDigest)
		}

		call, err := client.CallHostedMCP(t.Context(), mcppkg.HostedCallRequest{
			BindID:   "bind-1",
			ToolName: "skill_view",
			Input:    json.RawMessage(`{"ok":true}`),
		})
		if err != nil {
			t.Fatalf("CallHostedMCP() error = %v", err)
		}
		if compactJSON(call.Result.Structured) != `{"ok":true}` {
			t.Fatalf("CallHostedMCP() structured = %s, want ok", call.Result.Structured)
		}

		if err := client.ReleaseHostedMCP(
			t.Context(),
			mcppkg.HostedReleaseRequest{BindID: "bind-1"},
		); err != nil {
			t.Fatalf("ReleaseHostedMCP() error = %v", err)
		}
	})

	t.Run("Should keep hosted tool calls on the long-lived client", func(t *testing.T) {
		t.Parallel()

		synctest.Test(t, func(t *testing.T) {
			const allowance = 2 * time.Minute
			daemon, err := newClientWithTimeout(LocalClientTarget("/tmp/compozy.sock"), allowance)
			if err != nil {
				t.Fatal(err)
			}
			client, ok := daemon.(*daemonClient)
			if !ok {
				t.Fatalf("daemon client = %T, want *daemonClient", daemon)
			}
			client.httpClient.Transport = roundTripperFunc(func(*http.Request) (*http.Response, error) {
				t.Fatal("CallHostedMCP() used the bounded JSON client")
				return nil, nil
			})
			client.streamClient.Transport = roundTripperFunc(func(req *http.Request) (*http.Response, error) {
				timer := time.NewTimer(hostedMCPLongestFiniteWait + allowance/2)
				defer timer.Stop()
				select {
				case <-req.Context().Done():
					return nil, req.Context().Err()
				case <-timer.C:
					return newHTTPResponse(
						http.StatusOK,
						`{"result":{"structured":{"ok":true},"preview":"ok","bytes":2,"duration_ms":1}}`,
					), nil
				}
			})

			call, err := client.CallHostedMCP(t.Context(), mcppkg.HostedCallRequest{
				BindID: "bind-1", ToolName: toolspkg.ToolIDClarify.String(),
			})
			if err != nil {
				t.Fatalf("CallHostedMCP() error = %v", err)
			}
			if compactJSON(call.Result.Structured) != `{"ok":true}` {
				t.Fatalf("CallHostedMCP() structured = %s, want ok", call.Result.Structured)
			}
		})
	})

	t.Run("Should wait for a bind that is slower than a unary request", func(t *testing.T) {
		t.Parallel()

		synctest.Test(t, func(t *testing.T) {
			daemon, err := NewClient(LocalClientTarget("/tmp/compozy.sock"))
			if err != nil {
				t.Fatal(err)
			}
			client, ok := daemon.(*daemonClient)
			if !ok {
				t.Fatalf("daemon client = %T, want *daemonClient", daemon)
			}
			transport := roundTripperFunc(func(req *http.Request) (*http.Response, error) {
				select {
				case <-req.Context().Done():
					return nil, req.Context().Err()
				case <-time.After(2 * defaultUnixSocketClientTimeout):
					return newHTTPResponse(http.StatusOK, `{"bind_id":"bind-slow"}`), nil
				}
			})
			client.httpClient.Transport = transport
			client.streamClient.Transport = transport

			bind, err := client.BindHostedMCP(
				t.Context(),
				mcppkg.HostedBindRequest{SessionID: "sess-1", Nonce: "nonce"},
			)
			if err != nil || bind.BindID != "bind-slow" {
				t.Fatalf("BindHostedMCP() = %#v, %v, want the slow bind", bind, err)
			}
		})
	})

	for _, tc := range []struct {
		name    string
		timeout time.Duration
		want    error
	}{
		{"Should preserve cancellation without a caller deadline", 0, context.Canceled},
		{"Should preserve a caller deadline shorter than the fallback", time.Second, context.DeadlineExceeded},
		{"Should preserve a caller deadline longer than the fallback", time.Hour, context.DeadlineExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				parent, cancelParent := context.WithCancel(t.Context())
				defer cancelParent()
				ctx := parent
				if tc.timeout > 0 {
					var cancelDeadline context.CancelFunc
					ctx, cancelDeadline = context.WithTimeout(parent, tc.timeout)
					defer cancelDeadline()
				}
				client := &daemonClient{
					target:               LocalClientTarget("/tmp/compozy.sock"),
					hostedMCPCallTimeout: time.Minute,
					streamClient: &http.Client{
						Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
							if want, hasDeadline := ctx.Deadline(); hasDeadline {
								if got, ok := req.Context().Deadline(); !ok || !got.Equal(want) {
									t.Errorf("request deadline = %v (set %v), want %v", got, ok, want)
								}
							} else {
								cancelParent()
							}
							<-req.Context().Done()
							return nil, req.Context().Err()
						}),
					},
				}
				started := time.Now()
				_, err := client.CallHostedMCP(ctx, mcppkg.HostedCallRequest{BindID: "bind-1"})
				if !errors.Is(err, tc.want) {
					t.Errorf("CallHostedMCP() = %v, want %v", err, tc.want)
				}
				if elapsed := time.Since(started); elapsed != tc.timeout {
					t.Errorf("CallHostedMCP() returned after %s, want %s", elapsed, tc.timeout)
				}
			})
		})
	}

	t.Run("Should preserve a decoded daemon rejection when the fallback expires during cleanup", func(t *testing.T) {
		t.Parallel()

		synctest.Test(t, func(t *testing.T) {
			transport := roundTripperFunc(func(req *http.Request) (*http.Response, error) {
				response := newHTTPResponse(http.StatusForbidden, `{"error":{
					"code":"tool_denied","tool_id":"compozy__skill_view","message":"denied by fixture policy"
				}}`)
				response.Body = closeWaitingResponseBody{Reader: response.Body, done: req.Context().Done()}
				return response, nil
			})
			client := &daemonClient{
				target:               LocalClientTarget("/tmp/compozy.sock"),
				hostedMCPCallTimeout: time.Second,
				streamClient:         &http.Client{Transport: transport},
			}
			_, err := client.CallHostedMCP(t.Context(), mcppkg.HostedCallRequest{BindID: "bind-1"})
			toolErr, ok := errors.AsType[*toolAPIError](err)
			if !ok || toolErr.Response().Error.Code != toolspkg.ErrorCodeDenied {
				t.Fatalf("CallHostedMCP() error = %v, want structured tool denial", err)
			}
		})
	})

	t.Run("Should expire a silent hosted call after the last progress response", func(t *testing.T) {
		t.Parallel()

		synctest.Test(t, func(t *testing.T) {
			const timeout = time.Second
			client := &daemonClient{
				target:               LocalClientTarget("/tmp/compozy.sock"),
				hostedMCPCallTimeout: timeout,
				streamClient: &http.Client{Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
					trace := httptrace.ContextClientTrace(req.Context())
					if trace == nil || trace.Got1xxResponse == nil {
						t.Fatal("hosted request did not handle wait progress")
					}
					for range 3 {
						<-time.After(timeout / 2)
						if err := trace.Got1xxResponse(http.StatusProcessing, nil); err != nil {
							return nil, err
						}
					}
					<-req.Context().Done()
					return nil, req.Context().Err()
				})},
			}
			started := time.Now()
			_, err := client.CallHostedMCP(t.Context(), mcppkg.HostedCallRequest{BindID: "bind-1"})
			if !errors.Is(err, context.DeadlineExceeded) || time.Since(started) != 5*timeout/2 {
				t.Fatalf(
					"CallHostedMCP() = %v after %v, want timeout one budget after the last pulse",
					err,
					time.Since(started),
				)
			}
		})
	})

	for _, testCase := range []struct {
		code string
		want error
	}{
		{"hosted_mcp_bind_not_found", mcppkg.ErrHostedBindNotFound},
		{"hosted_mcp_bind_required", mcppkg.ErrHostedBindRequired},
	} {
		t.Run("Should preserve retired bind identity for "+testCase.code, func(t *testing.T) {
			t.Parallel()
			client := &daemonClient{target: LocalClientTarget("/tmp/compozy.sock"), httpClient: &http.Client{
				Transport: roundTripperFunc(func(*http.Request) (*http.Response, error) {
					return newHTTPResponse(http.StatusNotFound, `{"error":"`+testCase.code+`: bind is gone"}`), nil
				}),
			}}
			if err := client.StreamHostedMCPProjection(t.Context(), "bind-1", "", nil); !errors.Is(err, testCase.want) {
				t.Fatalf("stream error = %v, want %v", err, testCase.want)
			}
		})
	}

	t.Run("Should redact hosted MCP stream errors", func(t *testing.T) {
		t.Parallel()

		client := &daemonClient{
			target: LocalClientTarget("/tmp/compozy.sock"),
			httpClient: &http.Client{
				Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
					if req.Method != http.MethodGet || req.URL.Path != "/api/internal/hosted-mcp/projection/stream" {
						t.Fatalf("request = %s %s, want hosted MCP stream", req.Method, req.URL.Path)
					}
					return newHTTPResponse(
						http.StatusOK,
						"event: error\n"+
							"data: {\"error\":\"bind failed for compozy_claim_secret\"}\n\n",
					), nil
				}),
			},
		}
		err := client.StreamHostedMCPProjection(t.Context(), "bind-1", "", nil)
		if err == nil {
			t.Fatal("StreamHostedMCPProjection(error event) error = nil, want redacted error")
		}
		if strings.Contains(err.Error(), "compozy_claim_secret") || !strings.Contains(err.Error(), "[REDACTED]") {
			t.Fatalf("StreamHostedMCPProjection(error event) error = %q, want redacted claim token", err.Error())
		}
	})
}

func TestUnixSocketClientStreamsSessionEvents(t *testing.T) {
	t.Parallel()

	t.Run("Should stream session events", func(t *testing.T) {
		t.Parallel()

		client := &daemonClient{
			target: LocalClientTarget("/tmp/compozy.sock"),
			httpClient: &http.Client{
				Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
					if req.Method == http.MethodGet && req.URL.Path == "/api/sessions/sess-1" {
						return newHTTPResponse(
							http.StatusOK,
							`{"session":{"id":"sess-1","agent_name":"coder","workspace_id":"ws-1","workspace_path":"/tmp","state":"active","created_at":"2026-04-03T12:00:00Z","updated_at":"2026-04-03T12:00:00Z"}}`,
						), nil
					}
					if req.Method != http.MethodGet || req.URL.Path != "/api/workspaces/ws-1/sessions/sess-1/stream" {
						t.Fatalf("request = %s %s, want GET session stream", req.Method, req.URL.Path)
					}
					if req.Header.Get("Last-Event-ID") != "evt-0" {
						t.Fatalf("Last-Event-ID = %q, want evt-0", req.Header.Get("Last-Event-ID"))
					}
					if req.URL.Query().Get("type") != "tool_call" ||
						req.URL.Query().Get("agent_name") != "coder" ||
						req.URL.Query().Get("limit") != "2" ||
						req.URL.Query().Get("frames") != contract.SessionStreamFrameRaw {
						t.Fatalf("stream query = %s, want filters", req.URL.RawQuery)
					}
					return newHTTPResponse(
						http.StatusOK,
						"id: evt-1\n"+
							"event: tool_call\n"+
							`data: {"id":"evt-1","session_id":"sess-1","sequence":1,"type":"tool_call","agent_name":"coder","timestamp":"2026-04-03T12:00:00Z"}`+
							"\n\n",
					), nil
				}),
			},
		}

		var events []SSEEvent
		err := client.StreamSessionEvents(
			t.Context(),
			" sess-1 ",
			SessionEventQuery{Type: "tool_call", AgentName: "coder", Last: 2},
			"evt-0",
			func(event SSEEvent) error {
				events = append(events, event)
				return nil
			},
		)
		if err != nil {
			t.Fatalf("StreamSessionEvents() error = %v", err)
		}
		if len(events) != 1 || events[0].ID != "evt-1" || events[0].Event != "tool_call" {
			t.Fatalf("events = %#v, want one tool_call event", events)
		}
	})
}

// Invariant: the log list hides the bounded pages of the daemon. It returns the rows and the order of one
// complete read.
func TestUnixSocketClientListLogsReadsAllPages(t *testing.T) {
	t.Parallel()

	const retained = 2350
	start := time.Date(2026, 4, 3, 12, 0, 0, 0, time.UTC)
	ledger := make([]store.EventSummary, 0, retained)
	for index := range retained {
		ledger = append(ledger, store.EventSummary{
			ID:        fmt.Sprintf("sum-%d", index+1),
			Sequence:  int64(index + 1),
			Timestamp: start.Add(time.Duration(index) * time.Second),
		})
	}
	// These rows arrived early with a late event time, so the arrival order is not the event-time order.
	ledger[900].Timestamp = start.Add(24 * time.Hour)
	ledger[10].Timestamp = start.Add(24 * time.Hour)

	byEventTime := func(rows []store.EventSummary) []store.EventSummary {
		return slices.SortedStableFunc(slices.Values(rows), func(a, b store.EventSummary) int {
			return a.Timestamp.Compare(b.Timestamp)
		})
	}
	read := func(_ context.Context, query store.EventSummaryQuery) ([]store.EventSummary, error) {
		if query.ReadsForward() {
			first := int(query.AfterSequence)
			return ledger[first:min(first+query.Limit, retained)], nil
		}
		last := retained
		if query.BeforeSequence > 0 {
			last = int(query.BeforeSequence) - 1
		}
		return byEventTime(ledger[max(0, last-query.Limit):last]), nil
	}
	parameter := func(t *testing.T, values url.Values, name string) int64 {
		t.Helper()
		if !values.Has(name) {
			return 0
		}
		value, err := strconv.ParseInt(values.Get(name), 10, 64)
		if err != nil {
			t.Fatalf("query %s = %q: %v", name, values.Get(name), err)
		}
		return value
	}
	newClient := func(t *testing.T, requests *[]url.Values) *daemonClient {
		t.Helper()
		return &daemonClient{
			target: LocalClientTarget("/tmp/compozy.sock"),
			httpClient: &http.Client{Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
				values := req.URL.Query()
				*requests = append(*requests, values)
				page, err := store.ReadEventSummaryPage(req.Context(), store.EventSummaryQuery{
					AfterSequence:  parameter(t, values, "after_seq"),
					BeforeSequence: parameter(t, values, "before_seq"),
					Limit:          int(parameter(t, values, "limit")),
				}, read)
				if err != nil {
					return nil, err
				}
				response := contract.LogsListResponse{
					Truncated:     page.Truncated,
					NextBeforeSeq: page.NextBeforeSequence,
					NextAfterSeq:  page.NextAfterSequence,
				}
				for _, event := range page.Events {
					response.Events = append(
						response.Events, contract.LogEventPayload{ID: event.ID, Timestamp: event.Timestamp},
					)
				}
				body, err := json.Marshal(response)
				if err != nil {
					return nil, err
				}
				return newHTTPResponse(http.StatusOK, string(body)), nil
			})},
		}
	}

	for _, tc := range []struct {
		name  string
		query LogsListQuery
		want  []store.EventSummary
	}{
		{name: "Should return all rows without a limit", want: byEventTime(ledger)},
		{
			name: "Should return the newest rows across pages", query: LogsListQuery{Last: 1500},
			want: byEventTime(ledger[retained-1500:]),
		},
		{
			name: "Should return all rows after a sequence", query: LogsListQuery{AfterSequence: 100},
			want: ledger[100:],
		},
		{
			name: "Should return the first rows after a sequence", query: LogsListQuery{AfterSequence: 100, Last: 1200},
			want: ledger[100:1300],
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var requests []url.Values
			events, err := newClient(t, &requests).ListLogs(t.Context(), tc.query)
			if err != nil {
				t.Fatalf("ListLogs() error = %v", err)
			}
			got := make([]string, 0, len(events))
			for index := range events {
				got = append(got, events[index].ID)
			}
			want := make([]string, 0, len(tc.want))
			for index := range tc.want {
				want = append(want, tc.want[index].ID)
			}
			if !slices.Equal(got, want) {
				t.Fatalf("ListLogs() returned %d rows in another order or set, want %d rows", len(got), len(want))
			}
			// A daemon of an earlier release returns the complete result only when the request has no limit.
			if requests[0].Has("limit") != (tc.query.Last > 0) {
				t.Fatalf("first request = %v, want the limit of the caller", requests[0])
			}
		})
	}

	t.Run("Should refuse a page cursor that does not move", func(t *testing.T) {
		t.Parallel()

		var requests int
		client := &daemonClient{
			target: LocalClientTarget("/tmp/compozy.sock"),
			httpClient: &http.Client{Transport: roundTripperFunc(func(*http.Request) (*http.Response, error) {
				requests++
				if requests > 2 {
					return nil, errors.New("the client read the same page again")
				}
				return newHTTPResponse(http.StatusOK, `{"events":[],"truncated":true,"next_before_seq":7}`), nil
			})},
		}
		_, err := client.ListLogs(t.Context(), LogsListQuery{})
		if err == nil || !strings.Contains(err.Error(), "without a new cursor") {
			t.Fatalf("ListLogs() error = %v, want a refused cursor", err)
		}
	})
}

func TestUnixSocketClientAgentContextAndSpawnMethods(t *testing.T) {
	t.Parallel()

	t.Run("Should get agent context and spawn child sessions", func(t *testing.T) {
		t.Parallel()

		credentials := agentidentity.Credentials{
			SessionID: "sess-1",
			AgentName: "coder",
		}
		client := &daemonClient{
			target: LocalClientTarget("/tmp/compozy.sock"),
			httpClient: &http.Client{
				Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
					assertAgentRequestHeaders(t, req, credentials)
					switch {
					case req.Method == http.MethodGet && req.URL.Path == "/api/agent/context":
						return newHTTPResponse(
							http.StatusOK,
							`{"context":{"self":{"session_id":"sess-1","agent_name":"coder","provider":"test"},"workspace":{"id":"ws-1"},"session":{"id":"sess-1","agent_name":"coder","workspace_id":"ws-1","workspace_path":"/tmp","state":"active","created_at":"2026-04-03T12:00:00Z","updated_at":"2026-04-03T12:00:00Z"}}}`,
						), nil
					case req.Method == http.MethodPost && req.URL.Path == "/api/agent/spawn":
						var request AgentSpawnRequest
						if err := json.NewDecoder(req.Body).Decode(&request); err != nil {
							t.Fatalf("decode spawn body: %v", err)
						}
						if request.AgentName != "worker" || request.SpawnRole != "reviewer" {
							t.Fatalf("spawn request = %#v, want worker reviewer", request)
						}
						return newHTTPResponse(
							http.StatusCreated,
							`{"spawn":{"session":{"id":"sess-child","agent_name":"worker","workspace_id":"ws-1","workspace_path":"/tmp","state":"active","created_at":"2026-04-03T12:00:00Z","updated_at":"2026-04-03T12:00:00Z"},"lineage":{"parent_session_id":"sess-1","root_session_id":"sess-1","depth":1},"permissions":{}}}`,
						), nil
					default:
						t.Fatalf("unexpected request = %s %s", req.Method, req.URL.Path)
						return nil, nil
					}
				}),
			},
		}

		contextRecord, err := client.AgentContext(t.Context(), credentials)
		if err != nil {
			t.Fatalf("AgentContext() error = %v", err)
		}
		if contextRecord.Self.SessionID != "sess-1" || contextRecord.Workspace.ID != "ws-1" {
			t.Fatalf("AgentContext() = %#v, want caller context", contextRecord)
		}

		spawn, err := client.AgentSpawn(t.Context(), AgentSpawnRequest{
			AgentName: "worker",
			SpawnRole: "reviewer",
		}, credentials)
		if err != nil {
			t.Fatalf("AgentSpawn() error = %v", err)
		}
		if spawn.Session.ID != "sess-child" || spawn.Session.AgentName != "worker" {
			t.Fatalf("AgentSpawn() = %#v, want child session", spawn.Session)
		}
	})
}

func assertAgentRequestHeaders(t *testing.T, req *http.Request, credentials agentidentity.Credentials) {
	t.Helper()

	if got := req.Header.Get(agentidentity.HeaderSessionID); got != credentials.SessionID {
		t.Fatalf("%s = %q, want %q", agentidentity.HeaderSessionID, got, credentials.SessionID)
	}
	if got := req.Header.Get(agentidentity.HeaderAgent); got != credentials.AgentName {
		t.Fatalf("%s = %q, want %q", agentidentity.HeaderAgent, got, credentials.AgentName)
	}
}

func TestUnixSocketClientSessionAttachmentUpload(t *testing.T) {
	t.Parallel()

	t.Run("Should upload the file as a real session multipart attachment", func(t *testing.T) {
		t.Parallel()

		filePath := filepath.Join(t.TempDir(), "frame.png")
		fileBytes := []byte("exact attachment bytes")
		if err := os.WriteFile(filePath, fileBytes, 0o600); err != nil {
			t.Fatalf("os.WriteFile() error = %v", err)
		}

		var preflightCalls int
		var uploadCalls int
		client := &daemonClient{
			target: LocalClientTarget("/tmp/compozy.sock"),
			httpClient: &http.Client{
				Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
					switch {
					case req.Method == http.MethodGet && req.URL.Path == "/api/sessions/sess-1":
						preflightCalls++
						return newHTTPResponse(
							http.StatusOK,
							`{"session":{"id":"sess-1","workspace_id":"ws-1","state":"active","created_at":"2026-04-03T12:00:00Z","updated_at":"2026-04-03T12:00:00Z"}}`,
						), nil
					case req.Method == http.MethodPost && req.URL.Path == "/api/workspaces/ws-1/sessions/sess-1/attachments":
						uploadCalls++
						rawBody, err := io.ReadAll(req.Body)
						if err != nil {
							t.Fatalf("io.ReadAll(upload body) error = %v", err)
						}
						if req.ContentLength != int64(len(rawBody)) {
							t.Fatalf("ContentLength = %d, want %d", req.ContentLength, len(rawBody))
						}
						if got := req.Header.Get("Expect"); got != "100-continue" {
							t.Fatalf("Expect = %q, want 100-continue", got)
						}
						req.Body = io.NopCloser(bytes.NewReader(rawBody))
						reader, err := req.MultipartReader()
						if err != nil {
							t.Fatalf("Request.MultipartReader() error = %v", err)
						}
						part, err := reader.NextPart()
						if err != nil {
							t.Fatalf("multipart NextPart() error = %v", err)
						}
						if got := part.FormName(); got != "file" {
							t.Fatalf("multipart field = %q, want file", got)
						}
						if got := part.FileName(); got != "frame.png" {
							t.Fatalf("multipart filename = %q, want frame.png", got)
						}
						gotBytes, err := io.ReadAll(part)
						if err != nil {
							t.Fatalf("io.ReadAll(multipart file) error = %v", err)
						}
						if !bytes.Equal(gotBytes, fileBytes) {
							t.Fatalf("multipart bytes = %q, want %q", gotBytes, fileBytes)
						}
						if _, err := reader.NextPart(); !errors.Is(err, io.EOF) {
							t.Fatalf("multipart trailing part error = %v, want io.EOF", err)
						}
						return newHTTPResponse(
							http.StatusCreated,
							`{"attachment":{"id":"att-1","name":"frame.png","mime_type":"image/png","bytes":22,"sha256":"sha256:abc","kind":"image","width":4,"height":3,"created_at":"2026-04-03T12:00:00Z"}}`,
						), nil
					default:
						t.Fatalf("unexpected request = %s %s", req.Method, req.URL.Path)
						return nil, nil
					}
				}),
			},
		}

		record, err := client.UploadSessionAttachment(t.Context(), "sess-1", filePath)
		if err != nil {
			t.Fatalf("UploadSessionAttachment() error = %v", err)
		}
		if preflightCalls != 1 || uploadCalls != 1 {
			t.Fatalf("request counts = preflight:%d upload:%d, want 1 each", preflightCalls, uploadCalls)
		}
		if record.ID != "att-1" || record.Name != "frame.png" || record.MIMEType != "image/png" ||
			record.SHA256 != "sha256:abc" || record.Kind != contract.PromptAttachmentKindImage {
			t.Fatalf("attachment record = %#v, want uploaded attachment metadata", record)
		}
		if got := fmt.Sprint(record.Bytes); got != "22" {
			t.Fatalf("attachment bytes = %s, want 22", got)
		}
	})

	t.Run("Should stop the multipart producer when transport fails before reading", func(t *testing.T) {
		t.Parallel()

		filePath := filepath.Join(t.TempDir(), "large-frame.png")
		if err := os.WriteFile(filePath, bytes.Repeat([]byte("x"), 1<<20), 0o600); err != nil {
			t.Fatalf("os.WriteFile() error = %v", err)
		}
		transportErr := errors.New("injected upload transport failure")
		var multipartBody *sessionAttachmentMultipartBody
		client := &daemonClient{
			target: LocalClientTarget("/tmp/compozy.sock"),
			httpClient: &http.Client{Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
				if req.Method == http.MethodGet {
					return newHTTPResponse(
						http.StatusOK,
						`{"session":{"id":"sess-1","workspace_id":"ws-1","state":"active","created_at":"2026-04-03T12:00:00Z","updated_at":"2026-04-03T12:00:00Z"}}`,
					), nil
				}
				var ok bool
				multipartBody, ok = req.Body.(*sessionAttachmentMultipartBody)
				if !ok {
					t.Fatalf("upload request body = %T, want *sessionAttachmentMultipartBody", req.Body)
				}
				return nil, transportErr
			})},
		}

		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		_, err := client.UploadSessionAttachment(ctx, "sess-1", filePath)
		if !errors.Is(err, transportErr) {
			t.Fatalf("UploadSessionAttachment() error = %v, want transport failure", err)
		}
		if multipartBody == nil {
			t.Fatal("upload transport did not receive the multipart body")
		}
		select {
		case _, open := <-multipartBody.done:
			if open {
				t.Fatal("multipart producer completion was not joined")
			}
		case <-time.After(time.Second):
			t.Fatal("timed out waiting for multipart producer completion")
		}
	})

	t.Run("Should preserve the daemon rejection when it stops reading the upload early", func(t *testing.T) {
		t.Parallel()

		filePath := filepath.Join(t.TempDir(), "oversize-frame.png")
		if err := os.WriteFile(filePath, bytes.Repeat([]byte("x"), 1<<20), 0o600); err != nil {
			t.Fatalf("os.WriteFile() error = %v", err)
		}
		client := &daemonClient{
			target: LocalClientTarget("/tmp/compozy.sock"),
			httpClient: &http.Client{Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
				if req.Method == http.MethodGet {
					return newHTTPResponse(
						http.StatusOK,
						`{"session":{"id":"sess-1","workspace_id":"ws-1","state":"active","created_at":"2026-04-03T12:00:00Z","updated_at":"2026-04-03T12:00:00Z"}}`,
					), nil
				}
				if err := req.Body.Close(); err != nil && !errors.Is(err, io.ErrClosedPipe) {
					t.Fatalf("request body Close() error = %v", err)
				}
				return newHTTPResponse(
					http.StatusRequestEntityTooLarge,
					`{"error":"session attachment exceeds maximum file size of 10485760 bytes"}`,
				), nil
			})},
		}

		_, err := client.UploadSessionAttachment(t.Context(), "sess-1", filePath)
		if err == nil || !strings.Contains(err.Error(), "exceeds maximum file size") {
			t.Fatalf("UploadSessionAttachment() error = %v, want daemon size rejection", err)
		}
		if strings.Contains(err.Error(), "closed pipe") {
			t.Fatalf("UploadSessionAttachment() error = %v, want no expected pipe interruption", err)
		}
	})

	t.Run("Should drain an upload response when multipart cleanup fails", func(t *testing.T) {
		t.Parallel()

		requestErr := errors.New("upload request failed")
		bodyErr := errors.New("multipart cleanup failed")
		reader := &stagedResponseReader{chunks: [][]byte{[]byte("cleanup response")}}
		responseBody := &responseBodyProbe{reader: reader}
		response := newHTTPResponse(http.StatusCreated, "")
		response.Body = responseBody

		err := cleanupSessionAttachmentUpload("unread-frame.png", requestErr, bodyErr, response)
		if !errors.Is(err, requestErr) || !errors.Is(err, bodyErr) {
			t.Fatalf("cleanupSessionAttachmentUpload() error = %v, want request and cleanup errors", err)
		}
		if got := len(reader.chunks); got != 0 {
			t.Fatalf("cleanup response chunks = %d, want 0", got)
		}
		if got, want := responseBody.closeCalls.Load(), int32(1); got != want {
			t.Fatalf("cleanup response Close() calls = %d, want %d", got, want)
		}
	})

	t.Run("Should reject a missing file without sending an upload", func(t *testing.T) {
		t.Parallel()

		client := &daemonClient{
			target: LocalClientTarget("/tmp/compozy.sock"),
			httpClient: &http.Client{
				Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
					if req.Method != http.MethodGet || req.URL.Path != "/api/sessions/sess-1" {
						t.Fatalf("unexpected upload request = %s %s", req.Method, req.URL.Path)
					}
					return newHTTPResponse(
						http.StatusOK,
						`{"session":{"id":"sess-1","workspace_id":"ws-1","state":"active","created_at":"2026-04-03T12:00:00Z","updated_at":"2026-04-03T12:00:00Z"}}`,
					), nil
				}),
			},
		}

		_, err := client.UploadSessionAttachment(
			t.Context(),
			"sess-1",
			filepath.Join(t.TempDir(), "missing.png"),
		)
		if err == nil || !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("UploadSessionAttachment() error = %v, want os.ErrNotExist", err)
		}
	})
}

func TestSessionPullRequestClient(t *testing.T) {
	t.Parallel()
	t.Run("Should refresh through the canonical by-id HTTP route", func(t *testing.T) {
		t.Parallel()
		mux := http.NewServeMux()
		mux.HandleFunc("POST /api/sessions/{id}/pull-request/refresh", func(w http.ResponseWriter, r *http.Request) {
			if r.PathValue("id") != "sess-1" {
				t.Errorf("session id = %q", r.PathValue("id"))
			}
			w.Header().Set("Content-Type", "application/json")
			if _, err := io.WriteString(
				w,
				`{"session_id":"sess-1","branch":"topic","pull_request":{"number":43}}`,
			); err != nil {
				t.Error(err)
			}
		})
		server := httptest.NewServer(mux)
		t.Cleanup(server.Close)
		client := testDaemonHTTPClient(t, server)
		result, err := client.RefreshSessionPullRequest(t.Context(), "sess-1")
		if err != nil || result.Branch != "topic" || result.PullRequest == nil || result.PullRequest.Number != 43 {
			t.Fatalf("refresh = %#v, %v", result, err)
		}
	})
}

func TestUnixSocketClientMethods(t *testing.T) {
	const drainOwner = "update-owner"
	t.Parallel()

	workspacePathRoot := t.TempDir()
	client := &daemonClient{
		target: LocalClientTarget("/tmp/compozy.sock"),
		httpClient: &http.Client{
			Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
				switch {
				case req.Method == http.MethodGet && req.URL.Path == "/api/sessions/sess-1":
					return newHTTPResponse(
						http.StatusOK,
						`{"session":{"id":"sess-1","agent_name":"coder","workspace_id":"ws-1","workspace_path":"/tmp","state":"active","created_at":"2026-04-03T12:00:00Z","updated_at":"2026-04-03T12:00:00Z"}}`,
					), nil
				case req.Method == http.MethodGet && req.URL.Path == "/api/sessions":
					if got := req.URL.Query().Get("workspace"); got != "" && got != "ws-1" {
						t.Fatalf("session workspace query = %q, want empty or ws-1", got)
					}
					return newHTTPResponse(
						http.StatusOK,
						`{"sessions":[{"id":"sess-1","agent_name":"coder","workspace_id":"ws-1","workspace_path":"/tmp","state":"active","created_at":"2026-04-03T12:00:00Z","updated_at":"2026-04-03T12:00:00Z"}],"page":{"next_cursor":"cursor-next","has_more":true,"total":3,"limit":1}}`,
					), nil
				case req.Method == http.MethodPost && req.URL.Path == "/api/sessions":
					body, err := io.ReadAll(req.Body)
					if err != nil {
						t.Fatalf("io.ReadAll(session create body) error = %v", err)
					}
					if !strings.Contains(string(body), `"agent_name":"coder"`) {
						t.Fatalf("session create body = %s, want agent_name", body)
					}
					return newHTTPResponse(
						http.StatusCreated,
						`{"session":{"id":"sess-new","agent_name":"coder","workspace_id":"ws-1","workspace_path":"/tmp","state":"active","created_at":"2026-04-03T12:00:00Z","updated_at":"2026-04-03T12:00:00Z"}}`,
					), nil
				case req.Method == http.MethodGet && req.URL.Path == "/api/workspaces/ws-1/sessions/sess-1":
					return newHTTPResponse(
						http.StatusOK,
						`{"session":{"id":"sess-1","agent_name":"coder","workspace_id":"ws-1","workspace_path":"/tmp","state":"active","created_at":"2026-04-03T12:00:00Z","updated_at":"2026-04-03T12:00:00Z"}}`,
					), nil
				case req.Method == http.MethodGet && req.URL.Path == "/api/workspaces/ws-1/sessions/sess-1/commands":
					return newHTTPResponse(
						http.StatusOK,
						`{"commands":[{"id":"builtin:goal","canonical_token":"/goal","display_name":"/goal","description":"Goal","lane":"builtin","source":{"kind":"builtin","scope":"session"},"placements":["standalone"]}],"revision":"rev-commands"}`,
					), nil
				case req.Method == http.MethodPost && req.URL.Path == "/api/workspaces/ws-1/sessions/sess-1/stop":
					var input contract.StopSessionRequest
					if err := json.NewDecoder(req.Body).Decode(&input); err != nil || input.Wait == nil || *input.Wait {
						t.Fatalf("stop request = %#v, %v", input, err)
					}
					return newHTTPResponse(
						http.StatusAccepted,
						`{"session_id":"sess-1","status":"stopping","state":"stopping","verified":false,"escalated":false}`,
					), nil
				case req.Method == http.MethodPost && req.URL.Path == "/api/workspaces/ws-1/sessions/sess-1/archive":
					// The default archive sends no stop query; only the opt-in does.
					if stop, present := req.URL.Query()["stop"]; present && (len(stop) != 1 || stop[0] != "true") {
						t.Fatalf("archive stop query = %#v, want absent or true", stop)
					}
					return newHTTPResponse(
						http.StatusOK,
						`{"session":{"id":"sess-1","agent_name":"coder","workspace_id":"ws-1","state":"stopped","archived_at":"2026-04-03T12:01:00Z","created_at":"2026-04-03T12:00:00Z","updated_at":"2026-04-03T12:01:00Z"}}`,
					), nil
				case req.Method == http.MethodPost && req.URL.Path == "/api/workspaces/ws-1/sessions/sess-1/unarchive":
					return newHTTPResponse(
						http.StatusOK,
						`{"session":{"id":"sess-1","agent_name":"coder","workspace_id":"ws-1","state":"stopped","archived_at":null,"created_at":"2026-04-03T12:00:00Z","updated_at":"2026-04-03T12:02:00Z"}}`,
					), nil
				case req.Method == http.MethodPatch && req.URL.Path == "/api/workspaces/ws-1/sessions/sess-1":
					var body RenameSessionRequest
					if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
						t.Fatalf("decode session rename request error = %v", err)
					}
					if body.Name != "Checkout retries" {
						t.Fatalf("session rename name = %q", body.Name)
					}
					return newHTTPResponse(
						http.StatusOK,
						`{"session":{"id":"sess-1","name":"Checkout retries","agent_name":"coder","workspace_id":"ws-1","state":"stopped","archived_at":null,"created_at":"2026-04-03T12:00:00Z","updated_at":"2026-04-03T12:03:00Z"}}`,
					), nil
				case req.Method == http.MethodPut && req.URL.Path == "/api/workspaces/ws-1/sessions/sess-1/parent":
					var body SetSessionParentRequest
					if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
						t.Fatalf("decode session parent request error = %v", err)
					}
					if body.ParentSessionID != "sess-parent" {
						t.Fatalf("session parent id = %q", body.ParentSessionID)
					}
					return newHTTPResponse(
						http.StatusOK,
						`{"session":{"id":"sess-1","agent_name":"coder","workspace_id":"ws-1","state":"stopped","lineage":{"parent_session_id":"sess-parent","root_session_id":"sess-parent","spawn_depth":1,"kind":"provenance"},"created_at":"2026-04-03T12:00:00Z","updated_at":"2026-04-03T12:04:00Z"}}`,
					), nil
				case req.Method == http.MethodDelete && req.URL.Path == "/api/workspaces/ws-1/sessions/sess-1/parent":
					return newHTTPResponse(
						http.StatusOK,
						`{"session":{"id":"sess-1","agent_name":"coder","workspace_id":"ws-1","state":"stopped","lineage":{"root_session_id":"sess-1","spawn_depth":0},"created_at":"2026-04-03T12:00:00Z","updated_at":"2026-04-03T12:05:00Z"}}`,
					), nil
				case req.Method == http.MethodPost && req.URL.Path == "/api/workspaces/ws-1/sessions/sess-1/attach":
					return newHTTPResponse(
						http.StatusOK,
						`{"session":{"id":"sess-1","agent_name":"coder","workspace_id":"ws-1","workspace_path":"/tmp","state":"active","created_at":"2026-04-03T12:00:00Z","updated_at":"2026-04-03T12:00:00Z"}}`,
					), nil
				case req.Method == http.MethodPost && req.URL.Path == "/api/workspaces/ws-1/sessions/sess-1/repair":
					if got := req.URL.Query().Get("dry_run"); got != "true" {
						t.Fatalf("repair dry_run query = %q, want true", got)
					}
					if got := req.URL.Query().Get("force"); got != "true" {
						t.Fatalf("repair force query = %q, want true", got)
					}
					return newHTTPResponse(
						http.StatusOK,
						`{"repair":{"session_id":"sess-1","persisted":false,"issues":[],"actions":[{"code":"append_terminal_error","turn_id":"turn-1","persisted":false}]}}`,
					), nil
				case req.Method == http.MethodPost && req.URL.Path == "/api/workspaces/ws-1/sessions/sess-1/prompt":
					body, err := io.ReadAll(req.Body)
					if err != nil {
						t.Fatalf("io.ReadAll(prompt body) error = %v", err)
					}
					if got := req.URL.Query().Get("format"); got != "raw" {
						t.Fatalf("prompt format query = %q, want raw", got)
					}
					if !strings.Contains(string(body), `"message":"hello"`) {
						t.Fatalf("prompt body = %s, want message", body)
					}
					resp := newHTTPResponse(http.StatusOK, strings.Join([]string{
						"id: 1",
						"event: agent_message",
						`data: {"session_id":"sess-1","turn_id":"turn-1","type":"agent_message","timestamp":"2026-04-03T12:00:00Z","text":"hello back"}`,
						"",
						"id: 2",
						"event: done",
						`data: {"session_id":"sess-1","turn_id":"turn-1","type":"done","timestamp":"2026-04-03T12:00:01Z"}`,
						"",
					}, "\n"))
					resp.Header.Set("Content-Type", "text/event-stream")
					return resp, nil
				case req.Method == http.MethodGet && req.URL.Path == "/api/workspaces/ws-1/sessions/sess-1/events":
					if got := req.URL.Query().Get("type"); got != "tool_call" {
						t.Fatalf("session events type query = %q, want %q", got, "tool_call")
					}
					return newHTTPResponse(
						http.StatusOK,
						`{"events":[{"id":"evt-1","session_id":"sess-1","sequence":1,"turn_id":"turn-1","type":"tool_call","agent_name":"coder","timestamp":"2026-04-03T12:00:00Z"}]}`,
					), nil
				case req.Method == http.MethodGet && req.URL.Path == "/api/workspaces/ws-1/sessions/sess-1/history":
					if got := req.URL.Query().Get("limit"); got != "2" {
						t.Fatalf("history limit query = %q, want %q", got, "2")
					}
					return newHTTPResponse(
						http.StatusOK,
						`{"history":[{"turn_id":"turn-1","events":[{"id":"evt-1","session_id":"sess-1","sequence":1,"turn_id":"turn-1","type":"agent_message","agent_name":"coder","content":{"text":"hi"},"timestamp":"2026-04-03T12:00:00Z"}]}]}`,
					), nil
				case req.Method == http.MethodPost && req.URL.Path == "/api/workspaces":
					body, err := io.ReadAll(req.Body)
					if err != nil {
						t.Fatalf("io.ReadAll(workspace create body) error = %v", err)
					}
					if !strings.Contains(string(body), `"root_dir":"/workspace/project"`) {
						t.Fatalf("workspace create body = %s, want root_dir", body)
					}
					return newHTTPResponse(
						http.StatusCreated,
						`{"workspace":{"id":"ws-1","root_dir":"/workspace/project","name":"alpha","created_at":"2026-04-03T12:00:00Z","updated_at":"2026-04-03T12:00:00Z"}}`,
					), nil
				case req.Method == http.MethodGet && req.URL.Path == "/api/workspaces":
					return newHTTPResponse(
						http.StatusOK,
						fmt.Sprintf(
							`{"workspaces":[{"id":"ws-1","root_dir":%q,"name":"alpha","created_at":"2026-04-03T12:00:00Z","updated_at":"2026-04-03T12:00:00Z"}]}`,
							workspacePathRoot,
						),
					), nil
				case req.Method == http.MethodGet && req.URL.Path == "/api/workspaces/alpha":
					return newHTTPResponse(
						http.StatusOK,
						`{"workspace":{"id":"ws-1","root_dir":"/workspace/project","name":"alpha","created_at":"2026-04-03T12:00:00Z","updated_at":"2026-04-03T12:00:00Z"},"sessions":[{"id":"sess-1","agent_name":"coder","workspace_id":"ws-1","workspace_path":"/workspace/project","state":"active","created_at":"2026-04-03T12:00:00Z","updated_at":"2026-04-03T12:00:00Z"}],"agents":[{"name":"coder","provider":"fake","prompt":"hi"}],"skills":[{"name":"review","dir":"/workspace/project/.compozy/skills/review","source":"workspace"}]}`,
					), nil
				case req.Method == http.MethodGet && req.URL.Path == "/api/workspaces/ws-1":
					return newHTTPResponse(
						http.StatusOK,
						`{"workspace":{"id":"ws-1","root_dir":"/workspace/project","name":"alpha","created_at":"2026-04-03T12:00:00Z","updated_at":"2026-04-03T12:00:00Z"},"sessions":[{"id":"sess-1","agent_name":"coder","workspace_id":"ws-1","workspace_path":"/workspace/project","state":"active","created_at":"2026-04-03T12:00:00Z","updated_at":"2026-04-03T12:00:00Z"}],"agents":[{"name":"coder","provider":"fake","prompt":"hi"}],"skills":[{"name":"review","dir":"/workspace/project/.compozy/skills/review","source":"workspace"}]}`,
					), nil
				case req.Method == http.MethodPatch && req.URL.Path == "/api/workspaces/ws-1":
					body, err := io.ReadAll(req.Body)
					if err != nil {
						t.Fatalf("io.ReadAll(workspace update body) error = %v", err)
					}
					if !strings.Contains(string(body), `"name":"beta"`) {
						t.Fatalf("workspace update body = %s, want name", body)
					}
					return newHTTPResponse(
						http.StatusOK,
						`{"workspace":{"id":"ws-1","root_dir":"/workspace/project","name":"beta","created_at":"2026-04-03T12:00:00Z","updated_at":"2026-04-03T12:05:00Z"}}`,
					), nil
				case req.Method == http.MethodDelete && req.URL.Path == "/api/workspaces/ws-1":
					return newHTTPResponse(http.StatusNoContent, ``), nil
				case req.Method == http.MethodGet && req.URL.Path == "/api/agents":
					if got := req.URL.Query().Get("workspace"); got != "alpha" {
						t.Fatalf("agent list workspace query = %q, want %q", got, "alpha")
					}
					return newHTTPResponse(
						http.StatusOK,
						`{"agents":[{"name":"coder","provider":"fake","prompt":"You are coder."}]}`,
					), nil
				case req.Method == http.MethodGet && req.URL.Path == "/api/agents/coder":
					if got := req.URL.Query().Get("workspace"); got != "alpha" {
						t.Fatalf("agent info workspace query = %q, want %q", got, "alpha")
					}
					return newHTTPResponse(
						http.StatusOK,
						`{"agent":{"name":"coder","provider":"fake","prompt":"You are coder."}}`,
					), nil
				case req.Method == http.MethodGet && req.URL.Path == "/api/skills":
					if got := req.URL.Query().Get("workspace"); got != "alpha" {
						t.Fatalf("skill list workspace query = %q, want %q", got, "alpha")
					}
					return newHTTPResponse(
						http.StatusOK,
						`{"skills":[{"name":"review","description":"Review helper","source":"workspace","enabled":true,"dir":"/workspace/project/.compozy/skills/review"}]}`,
					), nil
				case req.Method == http.MethodGet && req.URL.Path == "/api/skills/review":
					if got := req.URL.Query().Get("workspace_id"); got != "alpha" {
						t.Fatalf("skill info workspace_id query = %q, want %q", got, "alpha")
					}
					return newHTTPResponse(
						http.StatusOK,
						`{"skill":{"name":"review","description":"Review helper","version":"1.0.0","source":"workspace","enabled":true,"dir":"/workspace/project/.compozy/skills/review","metadata":{"area":"qa"}}}`,
					), nil
				case req.Method == http.MethodGet && req.URL.Path == "/api/skills/review/content":
					if got := req.URL.Query().Get("workspace"); got != "alpha" {
						t.Fatalf("skill content workspace query = %q, want %q", got, "alpha")
					}
					return newHTTPResponse(http.StatusOK, `{"content":"# Review\n\nUse this skill."}`), nil
				case req.Method == http.MethodGet && req.URL.Path == "/api/skills/review/shadows":
					if got := req.URL.Query().Get("workspace"); got != "alpha" {
						t.Fatalf("skill shadows workspace query = %q, want %q", got, "alpha")
					}
					return newHTTPResponse(
						http.StatusOK,
						`{"name":"review","winner":{"path":"/workspace/project/.compozy/skills/review/SKILL.md","tier":"workspace","resolved_to_winner":true,"detected_at":"2026-04-03T12:00:00Z"},"shadows":[{"path":"/workspace/project/.compozy/skills/review/SKILL.md","tier":"workspace","resolved_to_winner":true,"detected_at":"2026-04-03T12:00:00Z"}]}`,
					), nil
				case req.Method == http.MethodGet && req.URL.Path == "/api/hooks/catalog":
					if got := req.URL.Query().Get("workspace"); got != "alpha" {
						t.Fatalf("hook catalog workspace query = %q, want %q", got, "alpha")
					}
					if got := req.URL.Query().Get("agent"); got != "coder" {
						t.Fatalf("hook catalog agent query = %q, want %q", got, "coder")
					}
					if got := req.URL.Query().Get("event"); got != "tool.pre_call" {
						t.Fatalf("hook catalog event query = %q, want %q", got, "tool.pre_call")
					}
					if got := req.URL.Query().Get("source"); got != "config" {
						t.Fatalf("hook catalog source query = %q, want %q", got, "config")
					}
					if got := req.URL.Query().Get("mode"); got != "sync" {
						t.Fatalf("hook catalog mode query = %q, want %q", got, "sync")
					}
					return newHTTPResponse(
						http.StatusOK,
						`{"hooks":[{"order":1,"name":"permission-guard","event":"tool.pre_call","source":"config","mode":"sync","priority":10,"executor_kind":"subprocess"}]}`,
					), nil
				case req.Method == http.MethodGet && req.URL.Path == "/api/workspaces/ws-1/hooks/runs":
					if got := req.URL.Query().Get("session"); got != "sess-1" {
						t.Fatalf("hook runs session query = %q, want %q", got, "sess-1")
					}
					if got := req.URL.Query().Get("event"); got != "permission.request" {
						t.Fatalf("hook runs event query = %q, want %q", got, "permission.request")
					}
					if got := req.URL.Query().Get("outcome"); got != "failed" {
						t.Fatalf("hook runs outcome query = %q, want %q", got, "failed")
					}
					if got := req.URL.Query().Get("since"); got != "2026-04-03T11:00:00Z" {
						t.Fatalf("hook runs since query = %q, want %q", got, "2026-04-03T11:00:00Z")
					}
					if got := req.URL.Query().Get("last"); got != "2" {
						t.Fatalf("hook runs last query = %q, want %q", got, "2")
					}
					return newHTTPResponse(
						http.StatusOK,
						`{"runs":[{"hook_name":"permission-guard","event":"permission.request","source":"config","mode":"sync","duration_ms":12,"outcome":"failed","error":"boom","recorded_at":"2026-04-03T12:00:00Z"}]}`,
					), nil
				case req.Method == http.MethodGet && req.URL.Path == "/api/hooks/events":
					if got := req.URL.Query().Get("family"); got != "tool" {
						t.Fatalf("hook events family query = %q, want %q", got, "tool")
					}
					if got := req.URL.Query().Get("sync_only"); got != "true" {
						t.Fatalf("hook events sync_only query = %q, want %q", got, "true")
					}
					return newHTTPResponse(
						http.StatusOK,
						`{"events":[{"event":"tool.pre_call","family":"tool","sync_eligible":true,"payload_schema":"ToolPreCallPayload","patch_schema":"ToolCallPatch"}]}`,
					), nil
				case req.Method == http.MethodGet && req.URL.Path == "/api/logs":
					if got := req.URL.Query().Get("workspace_id"); got != "ws-1" {
						t.Fatalf("logs workspace_id query = %q, want %q", got, "ws-1")
					}
					if got := req.URL.Query().Get("session_id"); got != "sess-1" {
						t.Fatalf("logs session_id query = %q, want %q", got, "sess-1")
					}
					return newHTTPResponse(
						http.StatusOK,
						`{"events":[{"id":"sum-1","session_id":"sess-1","type":"agent_message","agent_name":"coder","timestamp":"2026-04-03T12:00:00Z"}]}`,
					), nil
				case req.Method == http.MethodGet && req.URL.Path == "/api/logs/stream":
					if got := req.URL.Query().Get("workspace_id"); got != "ws-1" {
						t.Fatalf("logs stream workspace_id query = %q, want %q", got, "ws-1")
					}
					if got := req.Header.Get("Last-Event-ID"); got != "cursor-1" {
						t.Fatalf("Last-Event-ID = %q, want %q", got, "cursor-1")
					}
					return newHTTPResponse(http.StatusOK, strings.Join([]string{
						"id: 2026-04-03T12:00:00Z|sum-1",
						"event: agent_message",
						`data: {"id":"sum-1","session_id":"sess-1","type":"agent_message","agent_name":"coder","timestamp":"2026-04-03T12:00:00Z"}`,
						"",
					}, "\n")), nil
				case req.Method == http.MethodGet && req.URL.Path == "/api/status":
					return newHTTPResponse(
						http.StatusOK,
						`{"schema_version":"2026-10-07","generated_at":"2026-04-03T12:00:00Z","daemon":{"status":"running","pid":10,"started_at":"2026-04-03T12:00:00Z","socket":"/tmp/compozy.sock","http_host":"localhost","http_port":2123,"active_sessions":1,"total_sessions":1,"version":"dev"},"health":{"status":"ok","uptime_seconds":10,"active_sessions":1,"active_agents":1,"global_db_size_bytes":100,"session_db_size_bytes":200,"version":"dev"}}`,
					), nil
				case req.Method == http.MethodGet && req.URL.Path == "/api/drain":
					return newHTTPResponse(http.StatusOK, `{"state":"draining","safe_to_stop":true}`), nil
				case req.Method == http.MethodPost && req.URL.Path == "/api/drain":
					if got := req.Header.Get(contract.DrainOwnerHeader); got != drainOwner {
						t.Fatalf("drain owner = %q, want %q", got, drainOwner)
					}
					return newHTTPResponse(http.StatusOK, `{"state":"draining"}`), nil
				case req.Method == http.MethodPost && req.URL.Path == "/api/undrain":
					if got := req.Header.Get(contract.DrainOwnerHeader); got != drainOwner {
						t.Fatalf("undrain owner = %q, want %q", got, drainOwner)
					}
					return newHTTPResponse(http.StatusOK, `{"state":"active"}`), nil
				case req.Method == http.MethodGet && req.URL.Path == "/api/doctor":
					if got := req.URL.Query()["only"]; len(got) != 1 || got[0] != "provider" {
						t.Fatalf("doctor only query = %#v, want provider", got)
					}
					if got := req.URL.Query()["exclude"]; len(got) != 1 || got[0] != "terminal" {
						t.Fatalf("doctor exclude query = %#v, want terminal", got)
					}
					if got := req.URL.Query().Get("quiet"); got != "true" {
						t.Fatalf("doctor quiet query = %q, want true", got)
					}
					return newHTTPResponse(
						http.StatusOK,
						`{"schema_version":"2026-10-07","generated_at":"2026-04-03T12:00:00Z","duration_ms":1,"status":"ok","summary":{"total":0,"counts_by_severity":{}},"items":[]}`,
					), nil
				default:
					return newHTTPResponse(http.StatusNotFound, `{"error":"missing"}`), nil
				}
			}),
		},
	}

	ctx := t.Context()

	status, err := client.DaemonStatus(ctx)
	if err != nil || status.Status != "running" {
		t.Fatalf("DaemonStatus() = %#v, %v", status, err)
	}
	drainStatus, err := client.Drain(ctx, drainOwner)
	if err != nil || drainStatus.State != contract.DrainStateDraining {
		t.Fatalf("Drain() = %#v, %v", drainStatus, err)
	}
	readout, err := client.GetDrainStatus(ctx)
	if err != nil || readout.State != contract.DrainStateDraining || !readout.SafeToStop {
		t.Fatalf("GetDrainStatus() = %#v, %v, want safe draining status", readout, err)
	}
	activeStatus, err := client.Undrain(ctx, drainOwner)
	if err != nil || activeStatus.State != contract.DrainStateActive {
		t.Fatalf("Undrain() = %#v, %v", activeStatus, err)
	}

	sessions, err := client.ListSessions(ctx, SessionListQuery{Workspace: "ws-1"})
	if err != nil || len(sessions.Sessions) != 1 {
		t.Fatalf("ListSessions() = %#v, %v", sessions, err)
	}
	if sessions.Page.NextCursor != "cursor-next" || !sessions.Page.HasMore ||
		sessions.Page.Total != 3 || sessions.Page.Limit != 1 {
		t.Fatalf("ListSessions().Page = %#v, want decoded continuation metadata", sessions.Page)
	}

	createdSession, err := client.CreateSession(ctx, CreateSessionRequest{
		AgentName: "coder",
		Workspace: "ws-1",
	})
	if err != nil || createdSession.ID != "sess-new" {
		t.Fatalf("CreateSession() = %#v, %v", createdSession, err)
	}

	sessionInfo, err := client.GetSession(ctx, "sess-1")
	if err != nil || sessionInfo.ID != "sess-1" {
		t.Fatalf("GetSession() = %#v, %v", sessionInfo, err)
	}

	commands, err := client.ListSessionCommands(ctx, "sess-1")
	if err != nil || commands.Revision != "rev-commands" || len(commands.Commands) != 1 ||
		commands.Commands[0].CanonicalToken != "/goal" {
		t.Fatalf("ListSessionCommands() = %#v, %v", commands, err)
	}

	if result, err := client.StopSession(
		ctx,
		"sess-1",
		false,
		false,
		"",
	); err != nil ||
		result.State != session.StateStopping {
		t.Fatalf("StopSession() = %#v, %v", result, err)
	}
	t.Run("Should rename a session through the workspace route", func(t *testing.T) {
		t.Parallel()

		renamed, renameErr := client.RenameSession(
			ctx,
			"sess-1",
			RenameSessionRequest{Name: "Checkout retries"},
		)
		if renameErr != nil || renamed.Name != "Checkout retries" {
			t.Fatalf("RenameSession() = %#v, %v", renamed, renameErr)
		}
	})
	t.Run("Should set and clear a session parent through the workspace route", func(t *testing.T) {
		t.Parallel()

		adopted, adoptErr := client.SetSessionParent(
			ctx, "sess-1", SetSessionParentRequest{ParentSessionID: "sess-parent"},
		)
		if adoptErr != nil || adopted.Lineage == nil || adopted.Lineage.ParentSessionID != "sess-parent" {
			t.Fatalf("SetSessionParent() = %#v, %v", adopted, adoptErr)
		}
		detached, detachErr := client.ClearSessionParent(ctx, "sess-1")
		if detachErr != nil || detached.Lineage == nil || detached.Lineage.ParentSessionID != "" {
			t.Fatalf("ClearSessionParent() = %#v, %v", detached, detachErr)
		}
	})
	t.Run("Should archive and unarchive a session through the workspace routes", func(t *testing.T) {
		t.Parallel()

		archived, archiveErr := client.ArchiveSession(ctx, "sess-1", false, false, "")
		if archiveErr != nil || archived.ArchivedAt == nil {
			t.Fatalf("ArchiveSession() = %#v, %v, want archived session", archived, archiveErr)
		}
		stopped, stopArchiveErr := client.ArchiveSession(ctx, "sess-1", true, false, "")
		if stopArchiveErr != nil || stopped.ArchivedAt == nil {
			t.Fatalf("ArchiveSession(stop) = %#v, %v, want archived session", stopped, stopArchiveErr)
		}
		restored, unarchiveErr := client.UnarchiveSession(ctx, "sess-1")
		if unarchiveErr != nil || restored.ArchivedAt != nil {
			t.Fatalf("UnarchiveSession() = %#v, %v, want restored session", restored, unarchiveErr)
		}
	})

	resumed, err := client.ResumeSession(ctx, "sess-1")
	if err != nil || resumed.ID != "sess-1" {
		t.Fatalf("ResumeSession() = %#v, %v", resumed, err)
	}

	promptEvents, err := client.PromptSession(ctx, "sess-1", "hello")
	if err != nil || len(promptEvents) != 2 || promptEvents[0].Text != "hello back" ||
		promptEvents[1].Type != "done" {
		t.Fatalf("PromptSession() = %#v, %v", promptEvents, err)
	}

	sessionEvents, err := client.SessionEvents(ctx, "sess-1", SessionEventQuery{Type: "tool_call"})
	if err != nil || len(sessionEvents) != 1 || sessionEvents[0].Type != "tool_call" {
		t.Fatalf("SessionEvents() = %#v, %v", sessionEvents, err)
	}

	history, err := client.SessionHistory(ctx, "sess-1", SessionEventQuery{Last: 2})
	if err != nil || len(history) != 1 {
		t.Fatalf("SessionHistory() = %#v, %v", history, err)
	}

	agents, err := client.ListAgents(ctx, AgentQuery{Workspace: "alpha"})
	if err != nil || len(agents) != 1 {
		t.Fatalf("ListAgents() = %#v, %v", agents, err)
	}

	agent, err := client.GetAgent(ctx, "coder", AgentQuery{Workspace: "alpha"})
	if err != nil || agent.Name != "coder" {
		t.Fatalf("GetAgent() = %#v, %v", agent, err)
	}

	skills, err := client.ListSkills(ctx, SkillQuery{Workspace: "alpha"})
	if err != nil || len(skills) != 1 {
		t.Fatalf("ListSkills() = %#v, %v", skills, err)
	}

	skill, err := client.GetSkill(ctx, "review", SkillQuery{Workspace: "alpha"})
	if err != nil || skill.Name != "review" {
		t.Fatalf("GetSkill() = %#v, %v", skill, err)
	}

	content, err := client.GetSkillContent(ctx, "review", SkillQuery{Workspace: "alpha"})
	if err != nil || !strings.Contains(content, "Use this skill.") {
		t.Fatalf("GetSkillContent() = %q, %v", content, err)
	}

	shadows, err := client.GetSkillShadows(ctx, "review", SkillQuery{Workspace: "alpha"})
	if err != nil || shadows.Winner.Tier != "workspace" {
		t.Fatalf("GetSkillShadows() = %#v, %v", shadows, err)
	}

	hookCatalog, err := client.HookCatalog(ctx, HookCatalogQuery{
		Workspace: "alpha",
		Agent:     "coder",
		Event:     "tool.pre_call",
		Source:    "config",
		Mode:      "sync",
	})
	if err != nil || len(hookCatalog) != 1 || hookCatalog[0].ExecutorKind != "subprocess" {
		t.Fatalf("HookCatalog() = %#v, %v", hookCatalog, err)
	}

	hookRuns, err := client.HookRuns(ctx, "ws-1", HookRunsQuery{
		Session: "sess-1",
		Event:   "permission.request",
		Outcome: "failed",
		Since:   "2026-04-03T11:00:00Z",
		Last:    2,
	})
	if err != nil || len(hookRuns) != 1 || hookRuns[0].Outcome != "failed" {
		t.Fatalf("HookRuns() = %#v, %v", hookRuns, err)
	}

	hookEvents, err := client.HookEvents(ctx, HookEventsQuery{
		Family:   "tool",
		SyncOnly: true,
	})
	if err != nil || len(hookEvents) != 1 || hookEvents[0].Family != "tool" {
		t.Fatalf("HookEvents() = %#v, %v", hookEvents, err)
	}

	createdWorkspace, err := client.CreateWorkspace(ctx, WorkspaceCreateRequest{RootDir: "/workspace/project"})
	if err != nil || createdWorkspace.ID != "ws-1" {
		t.Fatalf("CreateWorkspace() = %#v, %v", createdWorkspace, err)
	}

	workspaces, err := client.ListWorkspaces(ctx)
	if err != nil || len(workspaces) != 1 {
		t.Fatalf("ListWorkspaces() = %#v, %v", workspaces, err)
	}

	workspaceDetail, err := client.GetWorkspace(ctx, "alpha")
	if err != nil || workspaceDetail.Workspace.ID != "ws-1" || len(workspaceDetail.Skills) != 1 {
		t.Fatalf("GetWorkspace() = %#v, %v", workspaceDetail, err)
	}

	workspaceDetailByPath, err := client.GetWorkspace(ctx, workspacePathRoot)
	if err != nil || workspaceDetailByPath.Workspace.ID != "ws-1" || len(workspaceDetailByPath.Skills) != 1 {
		t.Fatalf("GetWorkspace(path) = %#v, %v", workspaceDetailByPath, err)
	}

	updatedWorkspace, err := client.UpdateWorkspace(ctx, "ws-1", WorkspaceUpdateRequest{Name: new("beta")})
	if err != nil || updatedWorkspace.Name != "beta" {
		t.Fatalf("UpdateWorkspace() = %#v, %v", updatedWorkspace, err)
	}

	if err := client.DeleteWorkspace(ctx, "ws-1"); err != nil {
		t.Fatalf("DeleteWorkspace() error = %v", err)
	}

	events, err := client.ListLogs(ctx, LogsListQuery{WorkspaceRef: "ws-1", SessionID: "sess-1"})
	if err != nil || len(events) != 1 {
		t.Fatalf("ListLogs() = %#v, %v", events, err)
	}

	var streamed []SSEEvent
	if err := client.StreamLogs(
		ctx,
		LogsListQuery{WorkspaceRef: "ws-1"},
		"cursor-1",
		func(event SSEEvent) error {
			streamed = append(streamed, event)
			return nil
		},
	); err != nil {
		t.Fatalf("StreamLogs() error = %v", err)
	}
	if len(streamed) != 1 || streamed[0].Event != "agent_message" {
		t.Fatalf("streamed = %#v, want one event", streamed)
	}

	runtimeStatus, err := client.Status(ctx)
	if err != nil || runtimeStatus.Health.Status != "ok" {
		t.Fatalf("Status() = %#v, %v", runtimeStatus, err)
	}

	doctor, err := client.Doctor(ctx, DoctorQuery{
		Only:    []string{"provider"},
		Exclude: []string{"terminal"},
		Quiet:   true,
	})
	if err != nil || doctor.Status != "ok" {
		t.Fatalf("Doctor() = %#v, %v", doctor, err)
	}
}

func TestSessionWorkspaceRefUsesDirectLookup(t *testing.T) {
	t.Parallel()

	for _, workspaceID := range []string{"ws-target", ""} {
		t.Run("Should read retained history for owner "+workspaceID, func(t *testing.T) {
			t.Parallel()
			for _, method := range []string{
				"transcript", "transcript/search", "transcript/outline", "trace", "status", "events", "history", "stream",
			} {
				t.Run("Should load "+method, func(t *testing.T) {
					t.Parallel()
					base := "/api/sessions/sess-target"
					if workspaceID != "" {
						base = "/api/workspaces/" + workspaceID + "/sessions/sess-target"
					}
					var paths []string
					client := &daemonClient{
						target: LocalClientTarget("/tmp/compozy.sock"),
						httpClient: &http.Client{
							Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
								paths = append(paths, req.URL.Path)
								if req.Method != http.MethodGet {
									t.Fatalf("history request method = %s, want GET", req.Method)
								}
								if req.URL.Path == "/api/sessions/sess-target" {
									return newHTTPResponse(http.StatusOK, fmt.Sprintf(
										`{"session":{"id":"sess-target","workspace_id":%q,"state":"stopped"}}`,
										workspaceID,
									)), nil
								}
								if req.URL.Path != base+"/"+method {
									t.Fatalf("history path = %s, want %s/%s", req.URL.Path, base, method)
								}
								if method == "transcript/search" {
									if req.URL.Query().Get("q") != "retained" || req.URL.Query().Get("limit") != "50" {
										t.Fatalf("search query = %s", req.URL.RawQuery)
									}
								}
								return newHTTPResponse(
									http.StatusOK,
									`{"entries":[],"matches":[],"truncated":false}`,
								), nil
							}),
						},
					}
					var err error
					switch method {
					case "transcript":
						_, err = client.GetSessionTranscript(t.Context(), "sess-target")
					case "transcript/search":
						_, err = client.SearchSessionTranscript(
							t.Context(),
							"sess-target",
							transcript.SearchQuery{Query: "retained", Limit: 50},
						)
					case "transcript/outline":
						_, err = client.GetSessionOutline(t.Context(), "sess-target")
					case "trace":
						_, err = client.GetSessionTrace(t.Context(), "sess-target", transcript.TraceQuery{})
					case "status":
						_, err = client.GetSessionStatus(t.Context(), "sess-target")
					case "events":
						_, err = client.SessionEvents(t.Context(), "sess-target", SessionEventQuery{})
					case "history":
						_, err = client.SessionHistory(t.Context(), "sess-target", SessionEventQuery{})
					case "stream":
						err = client.StreamSessionEvents(
							t.Context(),
							"sess-target",
							SessionEventQuery{},
							"",
							func(SSEEvent) error {
								return nil
							},
						)
					}
					if err != nil || len(paths) != 2 {
						t.Fatalf("read %s: paths=%v error=%v", method, paths, err)
					}
				})
			}
		})
	}

	t.Run("Should name the scope of a search across sessions", func(t *testing.T) {
		t.Parallel()

		for workspace, want := range map[string]string{
			"":          "all_workspaces=true&limit=20&q=flaky",
			"ws-target": "limit=20&q=flaky&workspace_id=ws-target",
		} {
			var got string
			client := &daemonClient{
				target: LocalClientTarget("/tmp/compozy.sock"),
				httpClient: &http.Client{Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
					got = req.URL.Path + "?" + req.URL.RawQuery
					return newHTTPResponse(http.StatusOK, `{"sessions":[],"messages":[],"targets":[]}`), nil
				})},
			}
			if _, err := client.SearchSessions(
				t.Context(), SessionSearchAllQuery{Text: "flaky", Workspace: workspace, Limit: 20},
			); err != nil {
				t.Fatalf("SearchSessions(%q) error = %v", workspace, err)
			}
			if want = "/api/sessions/search?" + want; got != want {
				t.Fatalf("SearchSessions(%q) request = %q, want %q", workspace, got, want)
			}
		}
	})

	t.Run("Should never scan the paged session catalog", func(t *testing.T) {
		t.Parallel()

		var paths []string
		client := &daemonClient{
			target: LocalClientTarget("/tmp/compozy.sock"),
			httpClient: &http.Client{Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
				paths = append(paths, req.URL.Path)
				if req.URL.Path != "/api/sessions/sess-target" {
					t.Fatalf("request path = %q, want direct session lookup", req.URL.Path)
				}
				return newHTTPResponse(
					http.StatusOK,
					`{"session":{"id":"sess-target","workspace_id":"ws-target","state":"active","created_at":"2026-04-03T12:00:00Z","updated_at":"2026-04-03T12:00:00Z"}}`,
				), nil
			})},
		}
		workspaceID, err := client.sessionWorkspaceRef(t.Context(), "sess-target")
		if err != nil {
			t.Fatalf("sessionWorkspaceRef() error = %v", err)
		}
		if workspaceID != "ws-target" {
			t.Fatalf("sessionWorkspaceRef() = %q, want ws-target", workspaceID)
		}
		if len(paths) != 1 || paths[0] == "/api/sessions" {
			t.Fatalf("sessionWorkspaceRef() paths = %#v, want one by-id request and no catalog scan", paths)
		}
	})

	t.Run("Should address a session without a project through the User reference", func(t *testing.T) {
		t.Parallel()

		client := &daemonClient{
			target: LocalClientTarget("/tmp/compozy.sock"),
			httpClient: &http.Client{Transport: roundTripperFunc(func(*http.Request) (*http.Response, error) {
				return newHTTPResponse(
					http.StatusOK,
					`{"session":{"id":"sess-user","scope":"user","state":"active","created_at":"2026-04-03T12:00:00Z","updated_at":"2026-04-03T12:00:00Z"}}`,
				), nil
			})},
		}
		path, err := client.sessionScopedPath(t.Context(), "sess-user", "/prompt")
		if err != nil {
			t.Fatalf("sessionScopedPath() error = %v", err)
		}
		if path != "/api/workspaces/@user/sessions/sess-user/prompt" {
			t.Fatalf("sessionScopedPath() = %q, want the @user workspace route", path)
		}
	})
}

func TestUnixSocketClientRepairSession(t *testing.T) {
	t.Parallel()

	t.Run("Should repair session with dry run and force", func(t *testing.T) {
		t.Parallel()

		client := &daemonClient{
			target: LocalClientTarget("/tmp/compozy.sock"),
			httpClient: &http.Client{
				Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
					if req.Method == http.MethodGet && req.URL.Path == "/api/sessions/sess-1" {
						return newHTTPResponse(
							http.StatusOK,
							`{"session":{"id":"sess-1","agent_name":"coder","workspace_id":"ws-1","workspace_path":"/tmp","state":"stopped","created_at":"2026-04-03T12:00:00Z","updated_at":"2026-04-03T12:00:00Z"}}`,
						), nil
					}
					if req.Method != http.MethodPost || req.URL.Path != "/api/workspaces/ws-1/sessions/sess-1/repair" {
						return newHTTPResponse(http.StatusNotFound, `{"error":"missing"}`), nil
					}
					if got := req.URL.Query().Get("dry_run"); got != "true" {
						t.Fatalf("repair dry_run query = %q, want true", got)
					}
					if got := req.URL.Query().Get("force"); got != "true" {
						t.Fatalf("repair force query = %q, want true", got)
					}
					return newHTTPResponse(
						http.StatusOK,
						`{"repair":{"session_id":"sess-1","persisted":false,"issues":[],"actions":[{"code":"append_terminal_error","turn_id":"turn-1","persisted":false}]}}`,
					), nil
				}),
			},
		}

		repaired, err := client.RepairSession(
			t.Context(),
			"sess-1",
			SessionRepairQuery{DryRun: true, Force: true},
		)
		if err != nil || repaired.SessionID != "sess-1" || len(repaired.Actions) != 1 {
			t.Fatalf("RepairSession() = %#v, %v", repaired, err)
		}
	})
}

// Invariant: worktree cleanup sends delete_branch only on opt-in and decodes the
// branch outcome; plain cleanup keeps the 204 shape. Owning layer: CLI client.
func TestUnixSocketClientWorktreeCleanup(t *testing.T) {
	t.Parallel()

	newClient := func(t *testing.T, wantPath string, wantQuery url.Values, status int, body string) *daemonClient {
		t.Helper()
		return &daemonClient{
			target: LocalClientTarget("/tmp/compozy.sock"),
			httpClient: &http.Client{
				Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
					if req.URL.Path != wantPath {
						t.Fatalf("cleanup path = %q, want %q", req.URL.Path, wantPath)
					}
					if got := req.URL.Query(); !reflect.DeepEqual(got, wantQuery) {
						t.Fatalf("cleanup query = %#v, want %#v", got, wantQuery)
					}
					return newHTTPResponse(status, body), nil
				}),
			},
		}
	}

	// Invariant: the batch gets one configured timeout per target without changing
	// the shared client. Owner: CLI HTTP client; canonical suite: worktree cleanup.
	t.Run("Should allow batch removal to outlive the shared client timeout", func(t *testing.T) {
		t.Parallel()
		const timeout = time.Second
		arrived := make(chan struct{}, 1)
		release := make(chan struct{}, 1)
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost || r.URL.Path != "/api/workspaces/ws-1/worktrees/remove" {
				t.Errorf("batch request = %s %s", r.Method, r.URL.Path)
			}
			var request contract.RemoveWorktreesRequest
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Error(err)
				return
			}
			if len(request.Targets) != 2 || request.Targets[0].Ref != "one" || request.Targets[1].Ref != "two" {
				t.Errorf("targets = %#v", request.Targets)
			}
			arrived <- struct{}{}
			select {
			case <-release:
				if _, err := io.WriteString(
					w,
					`{"dry_run":false,"results":[{"target":{"ref":"one"},"state":"removed"},{"target":{"ref":"two"},"state":"removed"}]}`,
				); err != nil {
					t.Error(err)
				}
			case <-r.Context().Done():
				t.Error("batch canceled before its handler was released")
			}
		}))
		defer server.Close()
		defer close(release)
		client := testDaemonHTTPClient(t, server)
		transport := client.httpClient
		base := transport.Transport
		transport.Transport = roundTripperFunc(func(r *http.Request) (*http.Response, error) {
			deadline, ok := r.Context().Deadline()
			remaining := time.Until(deadline)
			if !ok || remaining <= timeout || remaining > 2*timeout {
				t.Errorf("batch deadline budget = %s, want (%s, %s]", remaining, timeout, 2*timeout)
			}
			return base.RoundTrip(r)
		})
		transport.Timeout = timeout
		type outcome struct {
			response contract.RemoveWorktreesResponse
			err      error
		}
		completed := make(chan outcome, 1)
		go func() {
			response, err := client.RemoveWorktrees(t.Context(), "ws-1", contract.RemoveWorktreesRequest{
				Targets: []contract.WorktreeRemovalTarget{{Ref: "one"}, {Ref: "two"}},
			})
			completed <- outcome{response, err}
		}()
		select {
		case <-arrived:
		case result := <-completed:
			t.Fatalf("batch ended before handler arrival: %v", result.err)
		case <-t.Context().Done():
			t.Fatal(t.Context().Err())
		}
		release <- struct{}{}
		result := <-completed
		if result.err != nil || len(result.response.Results) != 2 || result.response.Results[1].State != "removed" {
			t.Fatalf("batch response = %#v, %v", result.response, result.err)
		}
		if transport.Timeout != timeout {
			t.Fatal("shared client timeout changed")
		}
	})

	t.Run("Should cancel a stalled batch at its multiplied deadline", func(t *testing.T) {
		t.Parallel()
		server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			if _, err := io.Copy(io.Discard, r.Body); err != nil {
				return
			}
			<-r.Context().Done()
		}))
		defer server.Close()
		client := testDaemonHTTPClient(t, server)
		client.httpClient.Timeout = time.Millisecond
		_, err := client.RemoveWorktrees(t.Context(), "ws-1", contract.RemoveWorktreesRequest{
			Targets: []contract.WorktreeRemovalTarget{{Ref: "one"}, {Ref: "two"}},
		})
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("batch error = %v, want deadline exceeded", err)
		}
	})

	t.Run("Should keep plain removal on the no-content contract", func(t *testing.T) {
		t.Parallel()
		client := newClient(t, "/api/workspaces/ws-1/worktrees/wt-1", url.Values{}, http.StatusNoContent, "")
		branch, err := client.RemoveWorktree(t.Context(), "ws-1", "wt-1", WorktreeCleanupOptions{})
		if err != nil || branch != nil {
			t.Fatalf("RemoveWorktree() = %#v, %v, want no branch outcome", branch, err)
		}
	})

	t.Run("Should send the dismissal opt-in and decode the branch outcome", func(t *testing.T) {
		t.Parallel()
		client := newClient(t, "/api/workspaces/ws-1/worktrees/wt-1/dismiss",
			url.Values{"delete_branch": {"true"}, "force": {"true"}}, http.StatusOK,
			`{"branch":{"name":"fix/a","deleted":true}}`)
		branch, err := client.DismissWorktree(
			t.Context(), "ws-1", "wt-1", WorktreeCleanupOptions{Force: true, DeleteBranch: true},
		)
		if err != nil || branch == nil || branch.Name != "fix/a" || !branch.Deleted {
			t.Fatalf("DismissWorktree() = %#v, %v, want deleted fix/a", branch, err)
		}
	})
}

func TestUnixSocketClientExtensionMethods(t *testing.T) {
	t.Parallel()

	newClient := func(t *testing.T) *daemonClient {
		t.Helper()

		return &daemonClient{
			target: LocalClientTarget("/tmp/compozy.sock"),
			httpClient: &http.Client{
				Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
					switch {
					case req.Method == http.MethodGet && req.URL.Path == "/api/extensions" &&
						req.URL.Query().Get(extensionWorkspaceQueryKey) == "ws-alpha":
						return newHTTPResponse(
							http.StatusOK,
							`{"extensions":[{"name":"ext-dev","workspace_id":"ws-alpha","version":"0.1.0","type":"resource","source":"workspace","enabled":true,"state":"active","dev":true,"daemon_running":true}]}`,
						), nil
					case req.Method == http.MethodGet && req.URL.Path == "/api/extensions":
						return newHTTPResponse(
							http.StatusOK,
							`{"extensions":[{"name":"ext-a","version":"0.1.0","type":"resource","source":"user","enabled":true,"state":"active","daemon_running":true}]}`,
						), nil
					case req.Method == http.MethodPost && req.URL.Path == "/api/extensions":
						body, err := io.ReadAll(req.Body)
						if err != nil {
							t.Fatalf("io.ReadAll(extension install body) error = %v", err)
						}
						var input contract.InstallExtensionRequest
						if err := json.Unmarshal(body, &input); err != nil {
							t.Fatalf("json.Unmarshal(extension install body) error = %v", err)
						}
						if input.Source != contract.InstallExtensionSourceLocalPath || input.Ref != "/tmp/ext-a" {
							t.Fatalf("extension install body = %#v, want local_path ref", input)
						}
						return newHTTPResponse(
							http.StatusCreated,
							`{"extension":{"name":"ext-a","version":"0.1.0","type":"resource","source":"user","enabled":true,"state":"active","daemon_running":true}}`,
						), nil
					case req.Method == http.MethodPost && req.URL.Path == "/api/extensions/preview-install":
						var input contract.InstallExtensionRequest
						if err := json.NewDecoder(req.Body).Decode(&input); err != nil {
							t.Fatalf("decode extension install preview request error = %v", err)
						}
						if input.Source != contract.InstallExtensionSourceLocalPath || input.Ref != "/tmp/ext-preview" {
							t.Fatalf("extension install preview body = %#v, want local_path ref", input)
						}
						return newHTTPResponse(
							http.StatusOK,
							`{"name":"ext-preview","declared_profiles":[{"name":"default","create":false}],"placements":[]}`,
						), nil
					case req.Method == http.MethodPost && req.URL.Path == "/api/extensions/ext-a/enable":
						body, err := io.ReadAll(req.Body)
						if err != nil {
							t.Fatalf("io.ReadAll(extension enable body) error = %v", err)
						}
						var input contract.EnableExtensionRequest
						if err := json.Unmarshal(body, &input); err != nil {
							t.Fatalf("json.Unmarshal(extension enable body) error = %v", err)
						}
						return newHTTPResponse(
							http.StatusOK,
							`{"extension":{"name":"ext-a","version":"0.1.0","type":"resource","source":"user","enabled":true,"state":"active","daemon_running":true},"automation_started":["ext-a/daily"]}`,
						), nil
					case req.Method == http.MethodPost && req.URL.Path == "/api/extensions/ext-a/disable":
						return newHTTPResponse(
							http.StatusOK,
							`{"extension":{"name":"ext-a","version":"0.1.0","type":"resource","source":"user","enabled":false,"state":"disabled","daemon_running":true}}`,
						), nil
					case req.Method == http.MethodPut && req.URL.Path == "/api/extensions/ext-a/enablement":
						var input contract.SetExtensionEnablementRequest
						if err := json.NewDecoder(req.Body).Decode(&input); err != nil {
							t.Fatalf("decode extension enablement request error = %v", err)
						}
						if input.Profile != "work" || !input.Enabled {
							t.Fatalf("extension enablement body = %#v, want work enabled", input)
						}
						return newHTTPResponse(http.StatusOK, `{"profile":"work","enabled":true}`), nil
					case req.Method == http.MethodGet && req.URL.Path == "/api/extensions/ext-a/inventory":
						return newHTTPResponse(
							http.StatusOK,
							`{"extension":"ext-a","enabled":true,"items":[{"kind":"agent","id":"agent/ext-a/writer","name":"writer","live":true}]}`,
						), nil
					case req.Method == http.MethodGet && req.URL.Path == "/api/extensions/ext-a/preview":
						return newHTTPResponse(
							http.StatusOK,
							`{"extension":"ext-a","changes":[],"agent_conflicts":[],"missing_env":["API_KEY"],"automation_starting":["ext-a/daily"]}`,
						), nil
					case req.Method == http.MethodGet && req.URL.Path == "/api/extensions/ext-a/secrets" &&
						req.URL.Query().Get(workspaceFlagName) == "ws-alpha":
						return newHTTPResponse(
							http.StatusOK,
							`{"declared_env":["API_KEY"],"bound_env_keys":["OLD_KEY"],"bindings":[{"env_name":"OLD_KEY","stale":true}]}`,
						), nil
					case req.Method == http.MethodPut && req.URL.Path == "/api/extensions/ext-a/secrets" &&
						req.URL.Query().Get(workspaceFlagName) == "ws-alpha":
						var input contract.SetExtensionSecretsRequest
						if err := json.NewDecoder(req.Body).Decode(&input); err != nil {
							t.Fatalf("decode extension secrets request error = %v", err)
						}
						if len(input.Bindings) != 1 || input.Bindings[0].EnvName != "API_KEY" ||
							input.Bindings[0].Value == nil || *input.Bindings[0].Value != "planted-value" ||
							input.Bindings[0].MCPServer != "deployment-api" ||
							input.Bindings[0].HeaderName != "X-Deployment-Key" {
							t.Fatalf("extension secrets input = %#v, want API_KEY value", input)
						}
						return newHTTPResponse(
							http.StatusOK,
							`{"declared_env":["API_KEY"],"bound_env_keys":["API_KEY"],"bindings":[{"env_name":"API_KEY","stale":false}]}`,
						), nil
					case req.Method == http.MethodDelete && req.URL.Path == "/api/extensions/ext-a/secrets/API_KEY" &&
						req.URL.Query().Get(workspaceFlagName) == "ws-alpha":
						return newHTTPResponse(http.StatusNoContent, ""), nil
					case req.Method == http.MethodGet && req.URL.Path == "/api/extensions/ext-a":
						if got := req.URL.Query().Get(extensionWorkspaceQueryKey); got != "" {
							t.Fatalf("global extension status workspace query = %q, want empty", got)
						}
						return newHTTPResponse(
							http.StatusOK,
							`{"extension":{"name":"ext-a","version":"0.1.0","type":"resource","source":"user","enabled":true,"state":"active","daemon_running":true}}`,
						), nil
					case req.Method == http.MethodGet && req.URL.Path == "/api/extensions/ext-dev" &&
						req.URL.Query().Get(extensionWorkspaceQueryKey) == "ws-alpha":
						return newHTTPResponse(
							http.StatusOK,
							`{"extension":{"name":"ext-dev","workspace_id":"ws-alpha","version":"0.1.0","type":"resource","source":"workspace","enabled":true,"state":"active","dev":true,"daemon_running":true}}`,
						), nil
					default:
						return newHTTPResponse(http.StatusNotFound, `{"error":"missing"}`), nil
					}
				}),
			},
		}
	}

	t.Run("Should list global extensions", func(t *testing.T) {
		t.Parallel()

		listed, err := newClient(t).ListExtensions(t.Context())
		if err != nil || len(listed) != 1 || listed[0].Name != "ext-a" {
			t.Fatalf("ListExtensions() = %#v, %v", listed, err)
		}
	})

	t.Run("Should list workspace-scoped extensions", func(t *testing.T) {
		t.Parallel()

		listed, err := newClient(t).ListExtensionsScoped(t.Context(), " ws-alpha ")
		if err != nil || len(listed) != 1 || listed[0].Name != "ext-dev" || !listed[0].Dev {
			t.Fatalf("ListExtensionsScoped() = %#v, %v", listed, err)
		}
	})

	t.Run("Should install an extension", func(t *testing.T) {
		t.Parallel()

		installed, err := newClient(t).InstallExtension(t.Context(), InstallExtensionRequest{
			Source: contract.InstallExtensionSourceLocalPath,
			Ref:    "/tmp/ext-a",
		})
		if err != nil || installed.Name != "ext-a" {
			t.Fatalf("InstallExtension() = %#v, %v", installed, err)
		}
	})

	t.Run("Should preview extension installation", func(t *testing.T) {
		t.Parallel()

		preview, err := newClient(t).PreviewExtensionInstall(t.Context(), InstallExtensionRequest{
			Source: contract.InstallExtensionSourceLocalPath,
			Ref:    "/tmp/ext-preview",
		})
		if err != nil || preview.Name != "ext-preview" || len(preview.DeclaredProfiles) != 1 ||
			preview.DeclaredProfiles[0].Name != "default" {
			t.Fatalf("PreviewExtensionInstall() = %#v, %v", preview, err)
		}
	})

	for _, tc := range []struct {
		name string
		call func(context.Context, *daemonClient) error
	}{
		{"an extension preview", func(ctx context.Context, client *daemonClient) error {
			_, err := client.PreviewExtensionInstall(ctx, InstallExtensionRequest{})
			return err
		}},
		{"an extension install", func(ctx context.Context, client *daemonClient) error {
			_, err := client.InstallExtension(ctx, InstallExtensionRequest{})
			return err
		}},
		{"an extension update", func(ctx context.Context, client *daemonClient) error {
			_, err := client.UpdateExtension(ctx, "ext-a", UpdateExtensionRequest{})
			return err
		}},
		{"an update of all extensions", func(ctx context.Context, client *daemonClient) error {
			_, err := client.UpdateExtensions(ctx, UpdateExtensionsRequest{})
			return err
		}},
		{"a new marketplace source", func(ctx context.Context, client *daemonClient) error {
			_, err := client.AddMarketplaceSource(ctx, contract.AddMarketplaceSourceRequest{})
			return err
		}},
		{"an enabled marketplace source", func(ctx context.Context, client *daemonClient) error {
			_, err := client.UpdateMarketplaceSource(ctx, "team", contract.UpdateMarketplaceSourceRequest{})
			return err
		}},
		{"a refresh of one marketplace source", func(ctx context.Context, client *daemonClient) error {
			_, err := client.RefreshMarketplaceSource(ctx, "team")
			return err
		}},
		{"a refresh of the marketplace", func(ctx context.Context, client *daemonClient) error {
			_, err := client.RefreshMarketplace(ctx)
			return err
		}},
	} {
		t.Run("Should wait for the slow download of "+tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				transport := roundTripperFunc(func(req *http.Request) (*http.Response, error) {
					select {
					case <-time.After(10 * time.Minute):
						return newHTTPResponse(http.StatusOK, `{}`), nil
					case <-req.Context().Done():
						return nil, req.Context().Err()
					}
				})
				client := &daemonClient{
					target:       LocalClientTarget("/tmp/compozy.sock"),
					httpClient:   &http.Client{Transport: transport, Timeout: defaultUnixSocketClientTimeout},
					streamClient: &http.Client{Transport: transport},
				}
				if err := tc.call(t.Context(), client); err != nil {
					t.Fatalf("request with a slow download = %v, want the answer of the daemon", err)
				}
			})
		})
	}

	t.Run("Should wait for a move to another profile that copies many files", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			transport := roundTripperFunc(func(req *http.Request) (*http.Response, error) {
				if req.Method == http.MethodGet {
					return newHTTPResponse(http.StatusOK, `{}`), nil
				}
				select {
				case <-time.After(10 * time.Minute):
					return newHTTPResponse(http.StatusOK, `{}`), nil
				case <-req.Context().Done():
					return nil, req.Context().Err()
				}
			})
			client := &daemonClient{
				target:       LocalClientTarget("/tmp/compozy.sock"),
				httpClient:   &http.Client{Transport: transport, Timeout: defaultUnixSocketClientTimeout},
				streamClient: &http.Client{Transport: transport},
			}
			if _, err := client.MoveSessionToProfile(t.Context(), "sess-a", MoveSessionToProfileRequest{}); err != nil {
				t.Fatalf("MoveSessionToProfile() error = %v, want the answer of the daemon", err)
			}
		})
	})

	t.Run("Should enable an extension", func(t *testing.T) {
		t.Parallel()

		enabled, err := newClient(t).EnableExtension(
			t.Context(),
			" ext-a ",
			EnableExtensionRequest{},
		)
		if err != nil || !enabled.Extension.Enabled || len(enabled.AutomationStarted) != 1 ||
			enabled.AutomationStarted[0] != "ext-a/daily" {
			t.Fatalf("EnableExtension() = %#v, %v", enabled, err)
		}
	})

	t.Run("Should disable an extension", func(t *testing.T) {
		t.Parallel()

		disabled, err := newClient(t).DisableExtension(t.Context(), " ext-a ")
		if err != nil || disabled.Enabled {
			t.Fatalf("DisableExtension() = %#v, %v", disabled, err)
		}
	})

	t.Run("Should set extension profile enablement", func(t *testing.T) {
		t.Parallel()

		enablement, err := newClient(t).SetExtensionEnablement(t.Context(), " ext-a ", " work ", true)
		if err != nil || enablement.Profile != "work" || !enablement.Enabled {
			t.Fatalf("SetExtensionEnablement() = %#v, %v", enablement, err)
		}
	})

	t.Run("Should read the extension inventory payload", func(t *testing.T) {
		t.Parallel()

		inventory, err := newClient(t).ExtensionInventory(t.Context(), " ext-a ")
		if err != nil || len(inventory.Items) != 1 || inventory.Items[0].Name != "writer" || !inventory.Items[0].Live {
			t.Fatalf("ExtensionInventory() = %#v, %v", inventory, err)
		}
	})

	t.Run("Should read the extension enable preview payload", func(t *testing.T) {
		t.Parallel()

		preview, err := newClient(t).PreviewExtensionEnable(t.Context(), " ext-a ")
		if err != nil || !reflect.DeepEqual(preview.AutomationStarting, []string{"ext-a/daily"}) {
			t.Fatalf("PreviewExtensionEnable() = %#v, %v", preview, err)
		}
	})

	t.Run("Should manage workspace-scoped secret bindings without exposing values", func(t *testing.T) {
		t.Parallel()

		client := newClient(t)
		listed, err := client.ListExtensionSecrets(t.Context(), " ext-a ", " ws-alpha ")
		if err != nil || len(listed.Bindings) != 1 || !listed.Bindings[0].Stale ||
			listed.Bindings[0].EnvName != "OLD_KEY" {
			t.Fatalf("ListExtensionSecrets() = %#v, %v", listed, err)
		}
		value := "planted-value"
		updated, err := client.SetExtensionSecrets(
			t.Context(),
			" ext-a ",
			" ws-alpha ",
			SetExtensionSecretsRequest{Bindings: []contract.ExtensionSecretBindingInput{
				{
					EnvName: "API_KEY", Value: &value,
					MCPServer: "deployment-api", HeaderName: "X-Deployment-Key",
				},
			}},
		)
		if err != nil || !reflect.DeepEqual(updated.BoundEnvKeys, []string{"API_KEY"}) {
			t.Fatalf("SetExtensionSecrets() = %#v, %v", updated, err)
		}
		encoded, err := json.Marshal(updated)
		if err != nil {
			t.Fatalf("json.Marshal(updated) error = %v", err)
		}
		if strings.Contains(string(encoded), value) {
			t.Fatalf("secret response leaked value: %s", encoded)
		}
		if err := client.DeleteExtensionSecret(t.Context(), " ext-a ", " ws-alpha ", " API_KEY "); err != nil {
			t.Fatalf("DeleteExtensionSecret() error = %v", err)
		}
	})

	t.Run("Should read global extension status", func(t *testing.T) {
		t.Parallel()

		status, err := newClient(t).ExtensionStatus(t.Context(), "ext-a")
		if err != nil || status.State != "active" {
			t.Fatalf("ExtensionStatus() = %#v, %v", status, err)
		}
	})

	t.Run("Should read workspace-scoped extension status", func(t *testing.T) {
		t.Parallel()

		status, err := newClient(t).ExtensionStatusScoped(t.Context(), " ws-alpha ", " ext-dev ")
		if err != nil || status.Name != "ext-dev" || !status.Dev {
			t.Fatalf("ExtensionStatusScoped() = %#v, %v", status, err)
		}
	})
}

func TestUnixSocketClientAutomationMethods(t *testing.T) {
	t.Parallel()

	startedAt := time.Date(2026, 4, 11, 12, 0, 0, 0, time.UTC)
	endedAt := startedAt.Add(2 * time.Minute)

	client := &daemonClient{
		target: LocalClientTarget("/tmp/compozy.sock"),
		httpClient: &http.Client{
			Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
				switch {
				case req.Method == http.MethodGet &&
					req.URL.Path == "/api/workspaces/ws-alpha/automation/suggestions":
					if got := req.URL.Query().Get("status"); got != "pending" {
						t.Fatalf("suggestion status query = %q, want pending", got)
					}
					body := mustJSON(t, contract.AutomationSuggestionsResponse{
						Suggestions: []contract.AutomationSuggestionPayload{sampleAutomationSuggestionRecord()},
					})
					return newHTTPResponse(http.StatusOK, string(body)), nil
				case req.Method == http.MethodPost &&
					req.URL.Path == "/api/workspaces/ws-alpha/automation/suggestions/suggestion-1/accept":
					accepted := sampleAutomationSuggestionRecord()
					accepted.Status = automationpkg.SuggestionStatusAccepted
					body := mustJSON(t, contract.AutomationSuggestionAcceptanceResponse{
						Suggestion: accepted,
						Job:        accepted.Payload,
					})
					return newHTTPResponse(http.StatusOK, string(body)), nil
				case req.Method == http.MethodPost &&
					req.URL.Path == "/api/workspaces/ws-alpha/automation/suggestions/suggestion-1/dismiss":
					dismissed := sampleAutomationSuggestionRecord()
					dismissed.Status = automationpkg.SuggestionStatusDismissed
					body := mustJSON(t, contract.AutomationSuggestionResponse{Suggestion: dismissed})
					return newHTTPResponse(http.StatusOK, string(body)), nil
				case req.Method == http.MethodGet && req.URL.Path == "/api/automation/jobs":
					if got := req.URL.Query().Get("scope"); got != "workspace" {
						t.Fatalf("job scope query = %q, want %q", got, "workspace")
					}
					if got := req.URL.Query().Get("workspace_id"); got != "ws-alpha" {
						t.Fatalf("job workspace_id query = %q, want %q", got, "ws-alpha")
					}
					if got := req.URL.Query().Get("source"); got != "package" {
						t.Fatalf("job source query = %q, want %q", got, "package")
					}
					if got := req.URL.Query().Get("enabled"); got != "false" {
						t.Fatalf("job enabled query = %q, want %q", got, "false")
					}
					if got := req.URL.Query().Get("target"); got != "loop" {
						t.Fatalf("target query = %q, want loop", got)
					}
					if got := req.URL.Query().Get("loop"); got != "triage" {
						t.Fatalf("job loop query = %q, want %q", got, "triage")
					}
					if got := req.URL.Query().Get("q"); got != "digest" {
						t.Fatalf("job q query = %q, want %q", got, "digest")
					}
					if got := req.URL.Query().Get("cursor"); got != "job-cursor" {
						t.Fatalf("job cursor query = %q, want %q", got, "job-cursor")
					}
					if got := req.URL.Query().Get("limit"); got != "3" {
						t.Fatalf("job limit query = %q, want %q", got, "3")
					}
					return newHTTPResponse(
						http.StatusOK,
						`{"jobs":[{"id":"job-1","scope":"workspace","workspace_id":"ws-alpha","name":"nightly","agent_name":"coder","prompt":"review repo","schedule":{"mode":"every","interval":"1h"},"enabled":true,"retry":{"strategy":"none"},"fire_limit":{"max":12,"window":"1h"},"source":"dynamic","created_at":"2026-04-11T12:00:00Z","updated_at":"2026-04-11T12:00:00Z"}],"page":{"next_cursor":"job-next","has_more":true,"total":4,"limit":3}}`,
					), nil
				case req.Method == http.MethodPost && req.URL.Path == "/api/automation/jobs":
					body, err := io.ReadAll(req.Body)
					if err != nil {
						t.Fatalf("io.ReadAll(job create body) error = %v", err)
					}
					if !strings.Contains(string(body), `"workspace_id":"ws-alpha"`) ||
						!strings.Contains(string(body), `"mode":"every"`) {
						t.Fatalf("job create body = %s, want workspace_id and schedule", body)
					}
					return newHTTPResponse(
						http.StatusCreated,
						`{"job":{"id":"job-created","scope":"workspace","workspace_id":"ws-alpha","name":"nightly","agent_name":"coder","prompt":"review repo","schedule":{"mode":"every","interval":"1h"},"enabled":true,"retry":{"strategy":"none"},"fire_limit":{"max":12,"window":"1h"},"source":"dynamic","created_at":"2026-04-11T12:00:00Z","updated_at":"2026-04-11T12:00:00Z"}}`,
					), nil
				case req.Method == http.MethodGet && req.URL.Path == "/api/automation/jobs/job-created":
					return newHTTPResponse(
						http.StatusOK,
						`{"job":{"id":"job-created","scope":"workspace","workspace_id":"ws-alpha","name":"nightly","agent_name":"coder","prompt":"review repo","schedule":{"mode":"every","interval":"1h"},"enabled":true,"retry":{"strategy":"none"},"fire_limit":{"max":12,"window":"1h"},"source":"dynamic","created_at":"2026-04-11T12:00:00Z","updated_at":"2026-04-11T12:00:00Z","next_run":"2026-04-11T13:00:00Z"}}`,
					), nil
				case req.Method == http.MethodPatch && req.URL.Path == "/api/automation/jobs/job-created":
					body, err := io.ReadAll(req.Body)
					if err != nil {
						t.Fatalf("io.ReadAll(job update body) error = %v", err)
					}
					if !strings.Contains(string(body), `"enabled":false`) ||
						!strings.Contains(string(body), `"prompt":"review now"`) {
						t.Fatalf("job update body = %s, want enabled and prompt", body)
					}
					return newHTTPResponse(
						http.StatusOK,
						`{"job":{"id":"job-created","scope":"workspace","workspace_id":"ws-alpha","name":"nightly","agent_name":"coder","prompt":"review now","schedule":{"mode":"every","interval":"1h"},"enabled":false,"retry":{"strategy":"none"},"fire_limit":{"max":12,"window":"1h"},"source":"dynamic","created_at":"2026-04-11T12:00:00Z","updated_at":"2026-04-11T12:05:00Z"}}`,
					), nil
				case req.Method == http.MethodDelete && req.URL.Path == "/api/automation/jobs/job-created":
					return newHTTPResponse(http.StatusNoContent, ``), nil
				case req.Method == http.MethodPost && req.URL.Path == "/api/automation/jobs/job-created/trigger":
					return newHTTPResponse(
						http.StatusOK,
						`{"run":{"id":"run-job","job_id":"job-created","session_id":"sess-job","status":"completed","attempt":1,"started_at":"2026-04-11T12:00:00Z","ended_at":"2026-04-11T12:02:00Z"}}`,
					), nil
				case req.Method == http.MethodGet && req.URL.Path == "/api/automation/jobs/job-created/runs":
					if got := req.URL.Query().Get("status"); got != "completed" {
						t.Fatalf("job runs status query = %q, want %q", got, "completed")
					}
					if got := req.URL.Query().Get("since"); got != "2026-04-11T11:00:00Z" {
						t.Fatalf("job runs since query = %q, want %q", got, "2026-04-11T11:00:00Z")
					}
					if got := req.URL.Query().Get("until"); got != "2026-04-11T13:00:00Z" {
						t.Fatalf("job runs until query = %q, want %q", got, "2026-04-11T13:00:00Z")
					}
					if got := req.URL.Query().Get("limit"); got != "2" {
						t.Fatalf("job runs limit query = %q, want %q", got, "2")
					}
					return newHTTPResponse(
						http.StatusOK,
						`{"runs":[{"id":"run-job","job_id":"job-created","session_id":"sess-job","status":"completed","attempt":1,"started_at":"2026-04-11T12:00:00Z","ended_at":"2026-04-11T12:02:00Z"}]}`,
					), nil
				case req.Method == http.MethodGet && req.URL.Path == "/api/automation/triggers":
					if got := req.URL.Query().Get("scope"); got != "workspace" {
						t.Fatalf("trigger scope query = %q, want %q", got, "workspace")
					}
					if got := req.URL.Query().Get("workspace_id"); got != "ws-alpha" {
						t.Fatalf("trigger workspace_id query = %q, want %q", got, "ws-alpha")
					}
					if got := req.URL.Query().Get("event"); got != "webhook" {
						t.Fatalf("trigger event query = %q, want %q", got, "webhook")
					}
					if got := req.URL.Query().Get("source"); got != "package" {
						t.Fatalf("trigger source query = %q, want %q", got, "package")
					}
					if got := req.URL.Query().Get("enabled"); got != "true" {
						t.Fatalf("trigger enabled query = %q, want %q", got, "true")
					}
					if got := req.URL.Query().Get("target"); got != "loop" {
						t.Fatalf("target query = %q, want loop", got)
					}
					if got := req.URL.Query().Get("loop"); got != "triage" {
						t.Fatalf("trigger loop query = %q, want %q", got, "triage")
					}
					if got := req.URL.Query().Get("q"); got != "review" {
						t.Fatalf("trigger q query = %q, want %q", got, "review")
					}
					if got := req.URL.Query().Get("cursor"); got != "trigger-cursor" {
						t.Fatalf("trigger cursor query = %q, want %q", got, "trigger-cursor")
					}
					if got := req.URL.Query().Get("limit"); got != "2" {
						t.Fatalf("trigger limit query = %q, want %q", got, "2")
					}
					return newHTTPResponse(
						http.StatusOK,
						`{"triggers":[{"id":"trg-1","scope":"workspace","workspace_id":"ws-alpha","name":"deploy-review","agent_name":"coder","prompt":"review {{ index .Data \"payload\" }}","event":"webhook","filter":{"data.branch":"main"},"enabled":true,"retry":{"strategy":"none"},"fire_limit":{"max":12,"window":"1h"},"source":"dynamic","webhook_id":"wbh_123","endpoint_slug":"deploy-review","created_at":"2026-04-11T12:00:00Z","updated_at":"2026-04-11T12:00:00Z"}],"page":{"next_cursor":"trigger-next","has_more":true,"total":3,"limit":2}}`,
					), nil
				case req.Method == http.MethodPost && req.URL.Path == "/api/automation/triggers":
					body, err := io.ReadAll(req.Body)
					if err != nil {
						t.Fatalf("io.ReadAll(trigger create body) error = %v", err)
					}
					if !strings.Contains(string(body), `"event":"webhook"`) ||
						!strings.Contains(string(body), `"data.branch":"main"`) {
						t.Fatalf("trigger create body = %s, want event and filter", body)
					}
					return newHTTPResponse(
						http.StatusCreated,
						`{"trigger":{"id":"trg-created","scope":"workspace","workspace_id":"ws-alpha","name":"deploy-review","agent_name":"coder","prompt":"review {{ index .Data \"payload\" }}","event":"webhook","filter":{"data.branch":"main"},"enabled":true,"retry":{"strategy":"none"},"fire_limit":{"max":12,"window":"1h"},"source":"dynamic","webhook_id":"wbh_123","endpoint_slug":"deploy-review","created_at":"2026-04-11T12:00:00Z","updated_at":"2026-04-11T12:00:00Z"}}`,
					), nil
				case req.Method == http.MethodGet && req.URL.Path == "/api/automation/triggers/trg-created":
					return newHTTPResponse(
						http.StatusOK,
						`{"trigger":{"id":"trg-created","scope":"workspace","workspace_id":"ws-alpha","name":"deploy-review","agent_name":"coder","prompt":"review {{ index .Data \"payload\" }}","event":"webhook","filter":{"data.branch":"main"},"enabled":true,"retry":{"strategy":"none"},"fire_limit":{"max":12,"window":"1h"},"source":"dynamic","webhook_id":"wbh_123","endpoint_slug":"deploy-review","created_at":"2026-04-11T12:00:00Z","updated_at":"2026-04-11T12:00:00Z"}}`,
					), nil
				case req.Method == http.MethodPatch && req.URL.Path == "/api/automation/triggers/trg-created":
					body, err := io.ReadAll(req.Body)
					if err != nil {
						t.Fatalf("io.ReadAll(trigger update body) error = %v", err)
					}
					if !strings.Contains(string(body), `"prompt":"inspect {{ index .Data \"payload\" }}"`) ||
						!strings.Contains(string(body), `"enabled":false`) {
						t.Fatalf("trigger update body = %s, want prompt and enabled", body)
					}
					return newHTTPResponse(
						http.StatusOK,
						`{"trigger":{"id":"trg-created","scope":"workspace","workspace_id":"ws-alpha","name":"deploy-review","agent_name":"coder","prompt":"inspect {{ index .Data \"payload\" }}","event":"webhook","filter":{"data.branch":"main"},"enabled":false,"retry":{"strategy":"none"},"fire_limit":{"max":12,"window":"1h"},"source":"dynamic","webhook_id":"wbh_123","endpoint_slug":"deploy-review","created_at":"2026-04-11T12:00:00Z","updated_at":"2026-04-11T12:05:00Z"}}`,
					), nil
				case req.Method == http.MethodDelete && req.URL.Path == "/api/automation/triggers/trg-created":
					return newHTTPResponse(http.StatusNoContent, ``), nil
				case req.Method == http.MethodGet && req.URL.Path == "/api/automation/triggers/trg-created/runs":
					if got := req.URL.Query().Get("status"); got != "completed" {
						t.Fatalf("trigger runs status query = %q, want %q", got, "completed")
					}
					if got := req.URL.Query().Get("limit"); got != "1" {
						t.Fatalf("trigger runs limit query = %q, want %q", got, "1")
					}
					return newHTTPResponse(
						http.StatusOK,
						`{"runs":[{"id":"run-trigger","trigger_id":"trg-created","session_id":"sess-trigger","status":"completed","attempt":1,"started_at":"2026-04-11T12:00:00Z","ended_at":"2026-04-11T12:02:00Z"}]}`,
					), nil
				case req.Method == http.MethodGet && req.URL.Path == "/api/automation/runs":
					if got := req.URL.Query().Get("job_id"); got != "job-created" {
						t.Fatalf("runs job_id query = %q, want %q", got, "job-created")
					}
					if got := req.URL.Query().Get("trigger_id"); got != "trg-created" {
						t.Fatalf("runs trigger_id query = %q, want %q", got, "trg-created")
					}
					if got := req.URL.Query().Get("status"); got != "completed" {
						t.Fatalf("runs status query = %q, want %q", got, "completed")
					}
					if got := req.URL.Query().Get("since"); got != "2026-04-11T12:00:00Z" {
						t.Fatalf("runs since query = %q, want %q", got, "2026-04-11T12:00:00Z")
					}
					if got := req.URL.Query().Get("until"); got != "2026-04-11T13:00:00Z" {
						t.Fatalf("runs until query = %q, want %q", got, "2026-04-11T13:00:00Z")
					}
					if got := req.URL.Query().Get("limit"); got != "5" {
						t.Fatalf("runs limit query = %q, want %q", got, "5")
					}
					return newHTTPResponse(
						http.StatusOK,
						`{"runs":[{"id":"run-shared","job_id":"job-created","trigger_id":"trg-created","session_id":"sess-shared","status":"completed","attempt":1,"started_at":"2026-04-11T12:00:00Z","ended_at":"2026-04-11T12:02:00Z"}]}`,
					), nil
				case req.Method == http.MethodGet && req.URL.Path == "/api/automation/runs/run-shared":
					return newHTTPResponse(
						http.StatusOK,
						`{"run":{"id":"run-shared","job_id":"job-created","trigger_id":"trg-created","session_id":"sess-shared","status":"completed","attempt":1,"started_at":"2026-04-11T12:00:00Z","ended_at":"2026-04-11T12:02:00Z"}}`,
					), nil
				default:
					return newHTTPResponse(http.StatusNotFound, `{"error":"missing"}`), nil
				}
			}),
		},
	}

	ctx := t.Context()

	t.Run("Should preserve workspace suggestion routes", func(t *testing.T) {
		suggestions, err := client.ListAutomationSuggestions(
			ctx,
			"ws-alpha",
			automationpkg.SuggestionStatusPending,
		)
		if err != nil || len(suggestions.Suggestions) != 1 || suggestions.Suggestions[0].ID != "suggestion-1" {
			t.Fatalf("ListAutomationSuggestions() = %#v, %v", suggestions, err)
		}

		accepted, err := client.AcceptAutomationSuggestion(ctx, "ws-alpha", "suggestion-1", nil)
		if err != nil || accepted.Suggestion.Status != automationpkg.SuggestionStatusAccepted ||
			accepted.Job.ID != "job-1" {
			t.Fatalf("AcceptAutomationSuggestion() = %#v, %v", accepted, err)
		}

		dismissed, err := client.DismissAutomationSuggestion(ctx, "ws-alpha", "suggestion-1")
		if err != nil || dismissed.Suggestion.Status != automationpkg.SuggestionStatusDismissed {
			t.Fatalf("DismissAutomationSuggestion() = %#v, %v", dismissed, err)
		}
	})

	t.Run("Should list automation jobs", func(t *testing.T) {
		jobs, err := client.ListAutomationJobs(ctx, AutomationJobQuery{
			Scope:       automationpkg.AutomationScopeWorkspace,
			WorkspaceID: "ws-alpha",
			Source:      automationpkg.JobSourcePackage,
			Enabled:     new(false),
			LoopName:    "triage",
			Target:      "loop",
			Search:      "digest",
			Cursor:      "job-cursor",
			Limit:       3,
		})
		if err != nil || len(jobs.Jobs) != 1 || jobs.Jobs[0].ID != "job-1" || jobs.Page.Total != 4 {
			t.Fatalf("ListAutomationJobs() = %#v, %v", jobs, err)
		}
	})

	t.Run("Should create automation jobs", func(t *testing.T) {
		createdJob, err := client.CreateAutomationJob(ctx, AutomationJobCreateRequest{
			Scope:       automationpkg.AutomationScopeWorkspace,
			WorkspaceID: "ws-alpha",
			Name:        "nightly",
			AgentName:   "coder",
			Prompt:      "review repo",
			Schedule: automationpkg.ScheduleSpec{
				Mode:     automationpkg.ScheduleModeEvery,
				Interval: "1h",
			},
		})
		if err != nil || createdJob.ID != "job-created" {
			t.Fatalf("CreateAutomationJob() = %#v, %v", createdJob, err)
		}
	})

	t.Run("Should get automation jobs", func(t *testing.T) {
		job, err := client.GetAutomationJob(ctx, "job-created")
		if err != nil || job.NextRun == nil {
			t.Fatalf("GetAutomationJob() = %#v, %v", job, err)
		}
	})

	t.Run("Should update automation jobs", func(t *testing.T) {
		updatedJob, err := client.UpdateAutomationJob(ctx, "job-created", AutomationJobUpdateRequest{
			Prompt:  new("review now"),
			Enabled: new(false),
		})
		if err != nil || updatedJob.Enabled {
			t.Fatalf("UpdateAutomationJob() = %#v, %v", updatedJob, err)
		}
	})

	t.Run("Should trigger automation jobs", func(t *testing.T) {
		triggeredRun, err := client.TriggerAutomationJob(ctx, "job-created")
		if err != nil || triggeredRun.ID != "run-job" {
			t.Fatalf("TriggerAutomationJob() = %#v, %v", triggeredRun, err)
		}
	})

	t.Run("Should list automation job runs", func(t *testing.T) {
		jobRuns, err := client.AutomationJobRuns(ctx, "job-created", AutomationRunQuery{
			Status: automationpkg.RunCompleted,
			Since:  startedAt.Add(-time.Hour),
			Until:  startedAt.Add(time.Hour),
			Limit:  2,
		})
		if err != nil || len(jobRuns.Runs) != 1 || jobRuns.Runs[0].JobID != "job-created" {
			t.Fatalf("AutomationJobRuns() = %#v, %v", jobRuns, err)
		}
	})

	t.Run("Should delete automation jobs", func(t *testing.T) {
		if err := client.DeleteAutomationJob(ctx, "job-created"); err != nil {
			t.Fatalf("DeleteAutomationJob() error = %v", err)
		}
	})

	t.Run("Should list automation triggers", func(t *testing.T) {
		triggers, err := client.ListAutomationTriggers(ctx, AutomationTriggerQuery{
			Scope:       automationpkg.AutomationScopeWorkspace,
			WorkspaceID: "ws-alpha",
			Event:       "webhook",
			Source:      automationpkg.JobSourcePackage,
			Enabled:     new(true),
			LoopName:    "triage",
			Target:      "loop",
			Search:      "review",
			Cursor:      "trigger-cursor",
			Limit:       2,
		})
		if err != nil || len(triggers.Triggers) != 1 || triggers.Triggers[0].ID != "trg-1" || triggers.Page.Total != 3 {
			t.Fatalf("ListAutomationTriggers() = %#v, %v", triggers, err)
		}
	})

	t.Run("Should create automation triggers", func(t *testing.T) {
		createdTrigger, err := client.CreateAutomationTrigger(ctx, AutomationTriggerCreateRequest{
			Scope:              automationpkg.AutomationScopeWorkspace,
			WorkspaceID:        "ws-alpha",
			Name:               "deploy-review",
			AgentName:          "coder",
			Prompt:             `review {{ index .Data "payload" }}`,
			Event:              "webhook",
			Filter:             map[string]string{"data.branch": "main"},
			EndpointSlug:       "deploy-review",
			WebhookSecretValue: "shared-secret",
		})
		if err != nil || createdTrigger.ID != "trg-created" {
			t.Fatalf("CreateAutomationTrigger() = %#v, %v", createdTrigger, err)
		}
	})

	t.Run("Should get automation triggers", func(t *testing.T) {
		trigger, err := client.GetAutomationTrigger(ctx, "trg-created")
		if err != nil || trigger.WebhookID != "wbh_123" {
			t.Fatalf("GetAutomationTrigger() = %#v, %v", trigger, err)
		}
	})

	t.Run("Should update automation triggers", func(t *testing.T) {
		updatedTrigger, err := client.UpdateAutomationTrigger(ctx, "trg-created", AutomationTriggerUpdateRequest{
			Prompt:  new(`inspect {{ index .Data "payload" }}`),
			Enabled: new(false),
		})
		if err != nil || updatedTrigger.Enabled {
			t.Fatalf("UpdateAutomationTrigger() = %#v, %v", updatedTrigger, err)
		}
	})

	t.Run("Should list automation trigger runs", func(t *testing.T) {
		triggerRuns, err := client.AutomationTriggerRuns(ctx, "trg-created", AutomationRunQuery{
			Status: automationpkg.RunCompleted,
			Limit:  1,
		})
		if err != nil || len(triggerRuns.Runs) != 1 || triggerRuns.Runs[0].TriggerID != "trg-created" {
			t.Fatalf("AutomationTriggerRuns() = %#v, %v", triggerRuns, err)
		}
	})

	t.Run("Should delete automation triggers", func(t *testing.T) {
		if err := client.DeleteAutomationTrigger(ctx, "trg-created"); err != nil {
			t.Fatalf("DeleteAutomationTrigger() error = %v", err)
		}
	})

	t.Run("Should list automation runs", func(t *testing.T) {
		runs, err := client.ListAutomationRuns(ctx, AutomationRunQuery{
			JobID:     "job-created",
			TriggerID: "trg-created",
			Status:    automationpkg.RunCompleted,
			Since:     startedAt,
			Until:     startedAt.Add(time.Hour),
			Limit:     5,
		})
		if err != nil || len(runs.Runs) != 1 || runs.Runs[0].ID != "run-shared" {
			t.Fatalf("ListAutomationRuns() = %#v, %v", runs, err)
		}
	})

	t.Run("Should get automation runs", func(t *testing.T) {
		run, err := client.GetAutomationRun(ctx, "run-shared")
		if err != nil || run.EndedAt == nil || !run.EndedAt.Equal(endedAt) {
			t.Fatalf("GetAutomationRun() = %#v, %v", run, err)
		}
	})
}

func TestReadAPIErrorAndHelpers(t *testing.T) {
	t.Parallel()

	resp := newHTTPResponse(http.StatusBadRequest, `{"error":"boom"}`)
	defer func() {
		if closeErr := resp.Body.Close(); closeErr != nil {
			t.Errorf("response body Close() error = %v", closeErr)
		}
	}()
	err := readAPIError(resp)
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("readAPIError() = %v, want boom", err)
	}

	toolResp := newHTTPResponse(
		http.StatusAccepted,
		`{"error":{"code":"tool_approval_required","message":"tool approval token=super-secret is required","tool_id":"compozy__skill_view","reason_codes":["approval_token_missing"],"layer":"approval","details":{"approval_token":"approval-token-secret"}}}`,
	)
	defer func() {
		if closeErr := toolResp.Body.Close(); closeErr != nil {
			t.Errorf("tool response body Close() error = %v", closeErr)
		}
	}()
	err = readAPIError(toolResp)

	toolErr, toolErrMatched := errors.AsType[*toolAPIError](err)
	if !toolErrMatched {
		t.Fatalf("readAPIError(tool) = %T %[1]v, want toolAPIError", err)
	}
	toolPayload := toolErr.Response()
	if toolPayload.Error.Code != toolspkg.ErrorCodeApprovalRequired ||
		len(toolPayload.Error.ReasonCodes) != 1 ||
		toolPayload.Error.ReasonCodes[0] != toolspkg.ReasonApprovalTokenMissing {
		t.Fatalf("tool error payload = %#v, want approval required", toolPayload.Error)
	}
	if strings.Contains(toolErr.Error(), "super-secret") ||
		strings.Contains(string(mustJSON(t, toolPayload)), "approval-token-secret") {
		t.Fatalf("tool error leaked sensitive material: error=%q payload=%s", toolErr.Error(), mustJSON(t, toolPayload))
	}

	if got := sessionEventValues(SessionEventQuery{
		Type:          "agent_message",
		AgentName:     "coder",
		TurnID:        "turn-1",
		Since:         fixedTestNow,
		Last:          3,
		AfterSequence: 9,
	}); got.Get("after_sequence") != "9" || got.Get("limit") != "3" {
		t.Fatalf("sessionEventValues() = %v, want limit/after_sequence", got)
	}

	t.Run("Should serialize every session list page filter", func(t *testing.T) {
		t.Parallel()

		if got := sessionListValues(SessionListQuery{
			Workspace:     "ws-1",
			State:         "active",
			Type:          "user",
			Agent:         "coder",
			Parent:        "sess-parent",
			Root:          "sess-root",
			Query:         "needle",
			Resumable:     true,
			Archive:       "only",
			IncludeHealth: true,
			Sort:          "last_activity",
			Cursor:        "cursor-1",
			Limit:         2,
		}); got.Get("workspace_id") != "ws-1" || got.Get("state") != "active" || got.Get("type") != "user" ||
			got.Get("all_workspaces") != "" ||
			got.Get("agent") != "coder" ||
			got.Get("parent") != "sess-parent" || got.Get("root") != "sess-root" ||
			got.Get("q") != "needle" || got.Get("resumable") != "true" || got.Get("archive") != "only" ||
			got.Get("sort") != "last_activity" ||
			got.Get("include_health") != "true" || got.Get("cursor") != "cursor-1" || got.Get("limit") != "2" {
			t.Fatalf("sessionListValues() = %v, want all page filters", got)
		}
	})

	t.Run("Should request all workspaces when no workspace filter is selected", func(t *testing.T) {
		t.Parallel()

		got := sessionListValues(SessionListQuery{})
		if got.Get("all_workspaces") != "true" || got.Get("workspace_id") != "" {
			t.Fatalf("sessionListValues() = %v, want all_workspaces=true", got)
		}
	})

	if got := logsListValues(LogsListQuery{
		SessionID: "sess-1",
		AgentName: "coder",
		Type:      "done",
		Since:     fixedTestNow,
		Last:      2,
	}); got.Get("session_id") != "sess-1" || got.Get("limit") != "2" {
		t.Fatalf("logsListValues() = %v, want session_id/limit", got)
	}

	if got := hookCatalogValues(HookCatalogQuery{
		Workspace: "alpha",
		Agent:     "coder",
		Event:     "tool.pre_call",
		Source:    "config",
		Mode:      "sync",
	}); got.Get("workspace") != "alpha" || got.Get("source") != "config" || got.Get("mode") != "sync" {
		t.Fatalf("hookCatalogValues() = %v, want all hook catalog filters", got)
	}

	if got := hookRunsValues(HookRunsQuery{
		Session: "sess-1",
		Event:   "permission.request",
		Outcome: "failed",
		Since:   "2026-04-03T11:00:00Z",
		Last:    2,
	}); got.Get("outcome") != "failed" || got.Get("last") != "2" || got.Get("since") != "2026-04-03T11:00:00Z" {
		t.Fatalf("hookRunsValues() = %v, want all hook runs filters", got)
	}

	if got := hookEventsValues(
		HookEventsQuery{Family: "tool", SyncOnly: true},
	); got.Get("family") != "tool" ||
		got.Get("sync_only") != "true" {
		t.Fatalf("hookEventsValues() = %v, want family/sync_only", got)
	}

	if got := automationJobValues(AutomationJobQuery{
		Scope:       automationpkg.AutomationScopeWorkspace,
		WorkspaceID: "ws-alpha",
		Source:      automationpkg.JobSourceDynamic,
		Search:      "digest",
		Cursor:      "job-cursor",
		Limit:       3,
	}); got.Get("scope") != "workspace" || got.Get("workspace_id") != "ws-alpha" || got.Get("source") != "dynamic" || got.Get("q") != "digest" || got.Get("cursor") != "job-cursor" || got.Get("limit") != "3" {
		t.Fatalf("automationJobValues() = %v, want all job filters", got)
	}

	if got := automationTriggerValues(AutomationTriggerQuery{
		Scope:       automationpkg.AutomationScopeWorkspace,
		WorkspaceID: "ws-alpha",
		Event:       "webhook",
		Source:      automationpkg.JobSourceDynamic,
		Search:      "review",
		Cursor:      "trigger-cursor",
		Limit:       2,
	}); got.Get("scope") != "workspace" || got.Get("workspace_id") != "ws-alpha" || got.Get("event") != "webhook" || got.Get("source") != "dynamic" || got.Get("q") != "review" || got.Get("cursor") != "trigger-cursor" || got.Get("limit") != "2" {
		t.Fatalf("automationTriggerValues() = %v, want all trigger filters", got)
	}

	if got := automationRunValues(AutomationRunQuery{
		JobID:     "job-1",
		TriggerID: "trg-1",
		Status:    automationpkg.RunCompleted,
		Since:     fixedTestNow,
		Until:     fixedTestNow.Add(time.Hour),
		Limit:     4,
	}); got.Get("job_id") != "job-1" || got.Get("trigger_id") != "trg-1" || got.Get("status") != "completed" || got.Get("limit") != "4" {
		t.Fatalf("automationRunValues() = %v, want all run filters", got)
	}

	plain := newHTTPResponse(http.StatusInternalServerError, "plain failure")
	defer func() {
		if closeErr := plain.Body.Close(); closeErr != nil {
			t.Errorf("plain response body Close() error = %v", closeErr)
		}
	}()
	if err := readAPIError(plain); err == nil || !strings.Contains(err.Error(), "plain failure") {
		t.Fatalf("readAPIError(plain) = %v, want plain failure", err)
	}

	large := newHTTPResponse(http.StatusInternalServerError, strings.Repeat("x", 2<<20))
	defer func() {
		if closeErr := large.Body.Close(); closeErr != nil {
			t.Errorf("large response body Close() error = %v", closeErr)
		}
	}()
	if err := readAPIError(large); err == nil {
		t.Fatal("readAPIError(large) error = nil, want non-nil")
	} else if len(err.Error()) > (1<<20)+128 {
		t.Fatalf("readAPIError(large) len = %d, want capped body size", len(err.Error()))
	}
}

func TestDecodeSSEContract(t *testing.T) {
	t.Parallel()

	t.Run("Should stop after ErrStop", func(t *testing.T) {
		t.Parallel()

		body := strings.Join([]string{
			"id: 1",
			"event: done",
			`data: {"ok":true}`,
			"",
			"id: 2",
			"event: later",
			`data: {"ok":false}`,
			"",
		}, "\n")

		count := 0
		err := decodeSSE(t.Context(), strings.NewReader(body), func(event SSEEvent) error {
			count++
			if event.Event == "done" {
				return errStopSSE
			}
			return nil
		})
		if err != nil {
			t.Fatalf("decodeSSE() error = %v", err)
		}
		if count != 1 {
			t.Fatalf("decodeSSE() count = %d, want 1", count)
		}
	})

	t.Run("Should reject nil arguments", func(t *testing.T) {
		t.Parallel()

		testCases := []struct {
			name    string
			ctx     context.Context
			body    io.Reader
			handler SSEHandler
			wantErr string
		}{
			{
				name:    "Should reject a nil context",
				ctx:     nil,
				body:    strings.NewReader("event: ping\n\n"),
				handler: func(SSEEvent) error { return nil },
				wantErr: "sse: context is required",
			},
			{
				name:    "Should reject a nil reader",
				ctx:     t.Context(),
				body:    nil,
				handler: func(SSEEvent) error { return nil },
				wantErr: "sse: body is required",
			},
			{
				name:    "Should reject a nil handler",
				ctx:     t.Context(),
				body:    strings.NewReader("event: ping\n\n"),
				handler: nil,
				wantErr: "sse: handler is required",
			},
		}

		for _, tt := range testCases {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()

				err := decodeSSE(tt.ctx, tt.body, tt.handler)
				if err == nil || err.Error() != tt.wantErr {
					t.Fatalf("decodeSSE() error = %v, want %q", err, tt.wantErr)
				}
			})
		}
	})

	t.Run("Should preserve handler error identity", func(t *testing.T) {
		t.Parallel()

		wantErr := errors.New("boom")
		body := strings.Join([]string{
			"id: 1",
			"event: done",
			`data: {"ok":true}`,
			"",
		}, "\n")

		err := decodeSSE(t.Context(), strings.NewReader(body), func(SSEEvent) error {
			return wantErr
		})
		if !errors.Is(err, wantErr) {
			t.Fatalf("decodeSSE() error = %v, want %v", err, wantErr)
		}
	})

	t.Run("Should preserve multiline data", func(t *testing.T) {
		t.Parallel()

		body := strings.Join([]string{
			"id: 1",
			"event: message",
			`data: {"first":true}`,
			`data: {"second":true}`,
			"",
		}, "\n")

		var seen SSEEvent
		err := decodeSSE(t.Context(), strings.NewReader(body), func(event SSEEvent) error {
			seen = event
			return nil
		})
		if err != nil {
			t.Fatalf("decodeSSE() error = %v", err)
		}
		if got, want := string(seen.Data), "{\"first\":true}\n{\"second\":true}"; got != want {
			t.Fatalf("decodeSSE() data = %q, want %q", got, want)
		}
	})
}

func newHTTPResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Status:     http.StatusText(status),
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    &http.Request{Method: http.MethodGet},
	}
}

func nilContext() context.Context {
	return nil
}

func TestNewClientRequiresSocket(t *testing.T) {
	t.Parallel()

	if _, err := NewClient(LocalClientTarget("")); err == nil {
		t.Fatal("NewClient(\"\") error = nil, want non-nil")
	}
}

func TestNewClientConfiguresTimeouts(t *testing.T) {
	t.Parallel()

	client, err := NewClient(LocalClientTarget("/tmp/compozy.sock"))
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	udsClient, ok := client.(*daemonClient)
	if !ok {
		t.Fatalf("NewClient() = %T, want *daemonClient", client)
	}
	if udsClient.httpClient == nil {
		t.Fatal("httpClient = nil, want timeout-bound client")
	}
	if udsClient.httpClient.Timeout != defaultUnixSocketClientTimeout {
		t.Fatalf("httpClient timeout = %v, want %v", udsClient.httpClient.Timeout, defaultUnixSocketClientTimeout)
	}
	if udsClient.streamClient == nil {
		t.Fatal("streamClient = nil, want dedicated streaming client")
	}
	if udsClient.streamClient.Timeout != 0 {
		t.Fatalf("streamClient timeout = %v, want no client-level timeout", udsClient.streamClient.Timeout)
	}
}

// TestUnixSocketClientSessionWaitLifetime verifies requested session waits outlive the ordinary transport deadline.
func TestUnixSocketClientSessionWaitLifetime(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve a server wait beyond the ordinary request timeout", func(t *testing.T) {
		t.Parallel()

		transport := roundTripperFunc(func(req *http.Request) (*http.Response, error) {
			if req.Method != http.MethodPost || req.URL.Path != "/api/workspaces/ws-1/sessions/sess-1/wait" {
				t.Fatalf("request = %s %s, want scoped session wait", req.Method, req.URL.Path)
			}
			var request SessionWaitRequest
			if err := json.NewDecoder(req.Body).Decode(&request); err != nil {
				t.Fatalf("decode wait: %v", err)
			}
			if request.TimeoutMS != 50 {
				t.Fatalf("timeout = %d, want 50", request.TimeoutMS)
			}
			timer := time.NewTimer(50 * time.Millisecond)
			defer timer.Stop()
			select {
			case <-req.Context().Done():
				return nil, req.Context().Err()
			case <-timer.C:
				return newHTTPResponse(
					http.StatusOK,
					`{"session_id":"sess-1","outcome":"timeout","state":"running","waited_ms":50,"resume_id":"wait-1"}`,
				), nil
			}
		})
		client := &daemonClient{
			target:       LocalClientTarget("/tmp/compozy.sock"),
			httpClient:   &http.Client{Transport: transport, Timeout: time.Millisecond},
			streamClient: &http.Client{Transport: transport},
		}
		result, err := client.WaitSession(t.Context(), "ws-1", "sess-1", SessionWaitRequest{TimeoutMS: 50})
		if err != nil {
			t.Fatalf("WaitSession() error = %v, want server timeout outcome", err)
		}
		if result.Outcome != "timeout" || result.WaitedMS != 50 || result.ResumeID != "wait-1" {
			t.Fatalf("WaitSession() = %#v, want resumable server timeout", result)
		}
	})

	t.Run("Should release the wait when its caller cancels", func(t *testing.T) {
		t.Parallel()

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		transport := roundTripperFunc(func(req *http.Request) (*http.Response, error) {
			cancel()
			<-req.Context().Done()
			return nil, req.Context().Err()
		})
		client := &daemonClient{
			target:       LocalClientTarget("/tmp/compozy.sock"),
			httpClient:   &http.Client{Transport: transport},
			streamClient: &http.Client{Transport: transport},
		}
		_, err := client.WaitSession(ctx, "ws-1", "sess-1", SessionWaitRequest{TimeoutMS: 50})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("WaitSession() error = %v, want caller cancellation", err)
		}
	})

	t.Run("Should wait for a file restore that is slower than a unary request", func(t *testing.T) {
		t.Parallel()

		synctest.Test(t, func(t *testing.T) {
			daemon, err := NewClient(LocalClientTarget("/tmp/compozy.sock"))
			if err != nil {
				t.Fatal(err)
			}
			client, ok := daemon.(*daemonClient)
			if !ok {
				t.Fatalf("daemon client = %T, want *daemonClient", daemon)
			}
			transport := roundTripperFunc(func(req *http.Request) (*http.Response, error) {
				if req.Method == http.MethodGet {
					return newHTTPResponse(
						http.StatusOK,
						`{"session":{"id":"sess-1","workspace_id":"ws-1"}}`,
					), nil
				}
				select {
				case <-req.Context().Done():
					return nil, req.Context().Err()
				case <-time.After(2 * defaultUnixSocketClientTimeout):
					return newHTTPResponse(http.StatusOK, `{"rewind":{"files_restored":true}}`), nil
				}
			})
			client.httpClient.Transport = transport
			client.streamClient.Transport = transport

			result, err := client.RewindSession(t.Context(), "sess-1", SessionRewindRequest{RestoreFiles: true})
			if err != nil || !result.Rewind.FilesRestored {
				t.Fatalf("RewindSession() = %#v, %v, want the slow restore", result.Rewind, err)
			}
		})
	})
}

func TestDoRequestSetsHeaders(t *testing.T) {
	t.Parallel()

	client := &daemonClient{
		target: LocalClientTarget("/tmp/compozy.sock"),
		httpClient: &http.Client{
			Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
				if got := req.Header.Get("User-Agent"); got != defaultUserAgentName {
					t.Fatalf("User-Agent = %q, want %q", got, defaultUserAgentName)
				}
				if got := req.Header.Get("Last-Event-ID"); got != "cursor-9" {
					t.Fatalf("Last-Event-ID = %q, want %q", got, "cursor-9")
				}
				if got := req.URL.Query().Get("since"); got == "" {
					t.Fatal("expected encoded query string")
				}
				return newHTTPResponse(http.StatusOK, `{"events":[]}`), nil
			}),
		},
	}

	err := client.doSSE(
		t.Context(),
		"/api/logs/stream",
		logsListValues(LogsListQuery{Since: time.Now().UTC()}),
		"cursor-9",
		func(SSEEvent) error {
			return nil
		},
	)
	if err != nil {
		t.Fatalf("doSSE() error = %v", err)
	}
}

func TestDoSSEStreamEvents(t *testing.T) {
	t.Parallel()

	stream := func(t *testing.T, body string, handler SSEHandler) error {
		t.Helper()
		client := &daemonClient{
			target: LocalClientTarget("/tmp/compozy.sock"),
			httpClient: &http.Client{Transport: roundTripperFunc(func(*http.Request) (*http.Response, error) {
				return newHTTPResponse(http.StatusOK, body), nil
			})},
		}
		return client.doSSE(t.Context(), "/api/logs/stream", nil, "", handler)
	}

	t.Run("Should fail when the daemon ends the stream with an error", func(t *testing.T) {
		t.Parallel()

		var seen []string
		body := "id: 1\nevent: done\ndata: {}\n\nevent: error\ndata: {\"error\":\"log store is closed\"}\n\n"
		err := stream(t, body, func(event SSEEvent) error {
			seen = append(seen, event.Event)
			return nil
		})
		if err == nil || err.Error() != "log store is closed" {
			t.Fatalf("doSSE() error = %v, want the error of the daemon", err)
		}
		if got := cliExitCodeForError(err); got != agentidentity.ExitUnavailable {
			t.Fatalf("exit code = %d, want %d", got, agentidentity.ExitUnavailable)
		}
		if !slices.Equal(seen, []string{"done"}) {
			t.Fatalf("handled events = %q, want only done", seen)
		}
	})

	t.Run("Should deliver a session event with the name error", func(t *testing.T) {
		t.Parallel()

		var seen SSEEvent
		err := stream(t, "id: 7\nevent: error\ndata: {\"type\":\"error\"}\n\n", func(event SSEEvent) error {
			seen = event
			return nil
		})
		if err != nil || seen.ID != "7" {
			t.Fatalf("doSSE() = %#v, %v, want event 7", seen, err)
		}
	})

	t.Run("Should deliver a tool result larger than one mebibyte", func(t *testing.T) {
		t.Parallel()

		const size = 3 << 20
		delivered := 0
		err := stream(t, "id: 1\ndata: "+strings.Repeat("r", size)+"\n\n", func(event SSEEvent) error {
			delivered = len(event.Data)
			return nil
		})
		if err != nil || delivered != size {
			t.Fatalf("doSSE() delivered %d bytes and %v, want %d", delivered, err, size)
		}
	})
}

func TestClientCallersShouldOwnResponseBodies(t *testing.T) {
	t.Parallel()

	t.Run("Should drain bounded trailing JSON bytes before closing the response", func(t *testing.T) {
		t.Parallel()

		reader := &stagedResponseReader{chunks: [][]byte{
			[]byte(`{"status":"ok"}`),
			[]byte(" \n\t"),
		}}
		body := &responseBodyProbe{reader: reader}
		client := &daemonClient{
			target: LocalClientTarget("/tmp/compozy.sock"),
			httpClient: &http.Client{
				Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
					response := newHTTPResponse(http.StatusOK, "")
					response.Body = body
					response.Request = req
					return response, nil
				}),
			},
		}

		var decoded map[string]string
		if err := client.doJSON(t.Context(), http.MethodGet, "/api/test", nil, nil, &decoded); err != nil {
			t.Fatalf("doJSON() error = %v", err)
		}
		if got, want := decoded["status"], "ok"; got != want {
			t.Fatalf("doJSON() status = %q, want %q", got, want)
		}
		if got := len(reader.chunks); got != 0 {
			t.Fatalf("trailing response chunks = %d, want 0", got)
		}
		if got, want := body.closeCalls.Load(), int32(1); got != want {
			t.Fatalf("response body Close() calls = %d, want %d", got, want)
		}
	})

	t.Run("Should stop best-effort drain at the response cleanup limit", func(t *testing.T) {
		t.Parallel()

		body := strings.NewReader(strings.Repeat("x", int(responseBodyDrainLimit*2)))
		if err := drainResponseBody(http.MethodGet, "/api/test", body); err != nil {
			t.Fatalf("drainResponseBody() error = %v", err)
		}
		if got, want := body.Len(), int(responseBodyDrainLimit); got != want {
			t.Fatalf("drainResponseBody() remaining bytes = %d, want %d", got, want)
		}
	})

	t.Run("Should preserve a trailing drain error after successful JSON decoding", func(t *testing.T) {
		t.Parallel()

		drainErr := errors.New("drain trailing response bytes")
		body := &responseBodyProbe{reader: &stagedResponseReader{
			chunks:      [][]byte{[]byte(`{"status":"ok"}`)},
			terminalErr: drainErr,
		}}
		client := &daemonClient{
			target: LocalClientTarget("/tmp/compozy.sock"),
			httpClient: &http.Client{
				Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
					response := newHTTPResponse(http.StatusOK, "")
					response.Body = body
					response.Request = req
					return response, nil
				}),
			},
		}

		var decoded map[string]string
		err := client.doJSON(t.Context(), http.MethodGet, "/api/test", nil, nil, &decoded)
		if !errors.Is(err, drainErr) {
			t.Fatalf("doJSON() error = %v, want drain error %v", err, drainErr)
		}
		if got, want := decoded["status"], "ok"; got != want {
			t.Fatalf("doJSON() status = %q, want %q", got, want)
		}
		if got, want := body.closeCalls.Load(), int32(1); got != want {
			t.Fatalf("response body Close() calls = %d, want %d", got, want)
		}
	})

	t.Run("Should reject an oversized session prompt body after a bounded drain", func(t *testing.T) {
		t.Parallel()

		body := strings.NewReader(strings.Repeat(
			"x",
			sessionPromptBodyLimit+1+int(responseBodyDrainLimit)+1,
		))
		_, err := readSessionPromptBody(body)
		if !errors.Is(err, errSessionPromptBodyTooLarge) {
			t.Fatalf("readSessionPromptBody() error = %v, want size limit error", err)
		}
		if got, want := body.Len(), 1; got != want {
			t.Fatalf("readSessionPromptBody() remaining bytes = %d, want %d", got, want)
		}
	})

	t.Run("Should preserve ValidateLoop read and response close errors", func(t *testing.T) {
		t.Parallel()

		readErr := errors.New("read loop validation response")
		closeErr := errors.New("close loop validation response")
		body := &responseBodyProbe{
			reader:   iotest.ErrReader(readErr),
			closeErr: closeErr,
		}
		client := &daemonClient{
			target: LocalClientTarget("/tmp/compozy.sock"),
			httpClient: &http.Client{
				Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
					response := newHTTPResponse(http.StatusOK, "")
					response.Body = body
					response.Request = req
					return response, nil
				}),
			},
		}

		_, err := client.ValidateLoop(
			t.Context(),
			"workspace-1",
			"loop-1",
			contract.ValidateLoopRequest{},
		)
		if !errors.Is(err, readErr) {
			t.Fatalf("ValidateLoop() error = %v, want read error %v", err, readErr)
		}
		if !errors.Is(err, closeErr) {
			t.Fatalf("ValidateLoop() error = %v, want close error %v", err, closeErr)
		}
		if got, want := body.closeCalls.Load(), int32(1); got != want {
			t.Fatalf("response body Close() calls = %d, want %d", got, want)
		}
	})

	t.Run("Should close doSSE response once after context cancellation and preserve close error", func(t *testing.T) {
		t.Parallel()

		ctx, cancel := context.WithCancel(t.Context())
		readStarted := make(chan struct{})
		closeErr := errors.New("close doSSE response")
		var body *responseBodyProbe
		client := &daemonClient{
			target: LocalClientTarget("/tmp/compozy.sock"),
			httpClient: &http.Client{
				Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
					body = &responseBodyProbe{
						reader: &contextBoundReader{
							ctx:         req.Context(),
							readStarted: readStarted,
						},
						closeErr: closeErr,
					}
					response := newHTTPResponse(http.StatusOK, "")
					response.Header.Set("Content-Type", "text/event-stream")
					response.Body = body
					response.Request = req
					return response, nil
				}),
			},
		}

		errCh := make(chan error, 1)
		go func() {
			errCh <- client.doSSE(ctx, "/api/logs/stream", nil, "", func(SSEEvent) error {
				return nil
			})
		}()

		<-readStarted
		cancel()
		err := <-errCh
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("doSSE() error = %v, want context.Canceled", err)
		}
		if !errors.Is(err, closeErr) {
			t.Fatalf("doSSE() error = %v, want close error %v", err, closeErr)
		}
		if got, want := body.closeCalls.Load(), int32(1); got != want {
			t.Fatalf("response body Close() calls = %d, want %d", got, want)
		}
	})

	t.Run("Should close doSessionPrompt SSE response once and preserve close error", func(t *testing.T) {
		t.Parallel()

		closeErr := errors.New("close prompt response")
		body := &responseBodyProbe{
			reader:   strings.NewReader("event: prompt_result\ndata: {}\n\n"),
			closeErr: closeErr,
		}
		client := &daemonClient{
			target: LocalClientTarget("/tmp/compozy.sock"),
			httpClient: &http.Client{
				Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
					response := newHTTPResponse(http.StatusOK, "")
					response.Header.Set("Content-Type", "text/event-stream")
					response.Body = body
					response.Request = req
					return response, nil
				}),
			},
		}

		_, err := client.doSessionPrompt(
			t.Context(),
			http.MethodPost,
			"/api/workspaces/ws-1/sessions/sess-1/prompt",
			SessionPromptRequest{Message: "hello"},
		)
		if !errors.Is(err, closeErr) {
			t.Fatalf("doSessionPrompt() error = %v, want close error %v", err, closeErr)
		}
		if got, want := body.closeCalls.Load(), int32(1); got != want {
			t.Fatalf("response body Close() calls = %d, want %d", got, want)
		}
	})

	t.Run("Should close StreamPromptSession SSE response once and preserve close error", func(t *testing.T) {
		t.Parallel()

		closeErr := errors.New("close streamed prompt response")
		body := &responseBodyProbe{
			reader:   strings.NewReader("event: agent_message\ndata: {}\n\n"),
			closeErr: closeErr,
		}
		transport := roundTripperFunc(func(req *http.Request) (*http.Response, error) {
			switch {
			case req.Method == http.MethodGet && req.URL.Path == "/api/sessions/sess-1":
				return newHTTPResponse(
					http.StatusOK,
					`{"session":{"id":"sess-1","workspace_id":"ws-1","state":"active","available_commands":[],"created_at":"2026-07-10T20:00:00Z","updated_at":"2026-07-10T20:00:00Z"}}`,
				), nil
			case req.Method == http.MethodPost &&
				req.URL.Path == "/api/workspaces/ws-1/sessions/sess-1/prompt":
				response := newHTTPResponse(http.StatusOK, "")
				response.Header.Set("Content-Type", "text/event-stream")
				response.Body = body
				response.Request = req
				return response, nil
			default:
				t.Fatalf("unexpected request = %s %s", req.Method, req.URL.Path)
				return nil, errors.New("unexpected request")
			}
		})
		client := &daemonClient{
			target:     LocalClientTarget("/tmp/compozy.sock"),
			httpClient: &http.Client{Transport: transport},
		}
		client.streamClient = client.httpClient

		err := client.StreamPromptSession(
			t.Context(),
			"sess-1",
			SessionPromptRequest{Message: "hello"},
			func(SSEEvent) error { return nil },
		)
		if !errors.Is(err, closeErr) {
			t.Fatalf("StreamPromptSession() error = %v, want close error %v", err, closeErr)
		}
		if got, want := body.closeCalls.Load(), int32(1); got != want {
			t.Fatalf("response body Close() calls = %d, want %d", got, want)
		}
	})
}

func TestDoRequestRejectsNilContext(t *testing.T) {
	t.Parallel()

	client := &daemonClient{
		target:     LocalClientTarget("/tmp/compozy.sock"),
		httpClient: &http.Client{},
	}

	response, err := client.doRequest(nilContext(), http.MethodGet, "/api/status", nil)
	if response != nil {
		defer func() {
			if closeErr := response.Body.Close(); closeErr != nil {
				t.Errorf("response body Close() error = %v", closeErr)
			}
		}()
	}
	if err == nil {
		t.Fatal("doRequest(nil) error = nil, want non-nil")
	}
}

func TestSharedContractJSONParity(t *testing.T) {
	t.Parallel()

	t.Run("Should decode shared session capabilities", func(t *testing.T) {
		t.Parallel()

		sessionResponse := `{"sessions":[{"id":"sess-1","name":"demo","agent_name":"coder","workspace_id":"ws-1","workspace_path":"/workspace/project","state":"active","runtime":{"acp_caps":{"supports_load_session":true,"supported_modes":["chat"]}},"created_at":"2026-04-03T12:00:00Z","updated_at":"2026-04-03T12:00:00Z"}]}`
		var cliSessions struct {
			Sessions []SessionRecord `json:"sessions"`
		}
		if err := json.Unmarshal([]byte(sessionResponse), &cliSessions); err != nil {
			t.Fatalf("json.Unmarshal(cli session response) error = %v", err)
		}
		if len(cliSessions.Sessions) != 1 || cliSessions.Sessions[0].Runtime.ACPCaps == nil ||
			!cliSessions.Sessions[0].Runtime.ACPCaps.SupportsLoadSession {
			t.Fatalf("cli session decode = %#v, want decoded shared contract payload", cliSessions)
		}
	})
}

// UT-047: daemon errors retain the documented subagent codes at the CLI boundary.
func TestSubagentClientRequests(t *testing.T) {
	t.Parallel()
	t.Run("Should resolve a subagent ID without a workspace or registered cwd", func(t *testing.T) {
		t.Parallel()
		client := &daemonClient{
			target: LocalClientTarget("/tmp/compozy.sock"),
			httpClient: &http.Client{Transport: roundTripperFunc(func(request *http.Request) (*http.Response, error) {
				switch request.URL.Path {
				case "/api/workspaces":
					return newHTTPResponse(200, `{"workspaces":[{"id":"other"},{"id":"owner"}]}`), nil
				case "/api/workspaces/other/subagents/sub-1":
					return newHTTPResponse(404, `{"code":"subagent_not_found"}`), nil
				case "/api/workspaces/owner/subagents/sub-1":
					return newHTTPResponse(200, `{"subagent_id":"sub-1","workspace_id":"owner"}`), nil
				default:
					t.Fatalf("unexpected request: %s", request.URL)
					return nil, nil
				}
			})},
		}
		row, err := client.GetSubagent(t.Context(), "", "sub-1")
		if err != nil || row.WorkspaceID != "owner" {
			t.Fatalf("row=%#v error=%v", row, err)
		}
	})
	// Invariant: list/show/cancel API errors preserve the released exit code and a single message.
	// Owner: CLI client error translation; canonical suite: TestSubagentClientRequests.
	for _, operation := range []string{"list", "show", "cancel"} {
		for _, status := range []int{http.StatusBadRequest, http.StatusNotFound, http.StatusConflict} {
			t.Run(fmt.Sprintf("Should preserve exit one for %s status %d", operation, status), func(t *testing.T) {
				t.Parallel()
				client := &daemonClient{
					target: LocalClientTarget("/tmp/compozy.sock"),
					httpClient: &http.Client{
						Transport: roundTripperFunc(func(request *http.Request) (*http.Response, error) {
							if request.URL.Path == "/api/sessions/parent" {
								return newHTTPResponse(
									200,
									`{"session":{"id":"parent","workspace_id":"ws"}}`,
								), nil
							}
							return newHTTPResponse(
								status,
								`{"code":"subagent_error","error":"request refused"}`,
							), nil
						}),
					},
				}
				var err error
				switch operation {
				case "list":
					_, err = client.ListSessionSubagents(t.Context(), "parent", SubagentListQuery{})
				case "show":
					_, err = client.GetSubagent(t.Context(), "ws", "missing")
				case "cancel":
					_, err = client.CancelSubagent(t.Context(), "ws", "missing", "")
				}
				want := "subagent_error: request refused"
				if status == http.StatusNotFound {
					want = "subagent_not_found: subagent missing not found"
					if operation == "list" {
						want = "session_not_found: Session parent not found."
					}
				}
				if err == nil || err.Error() != want || cliExitCodeForError(err) != 1 {
					t.Fatalf("error = %v, exit = %d; want %q, exit 1", err, cliExitCodeForError(err), want)
				}
			})
		}
	}
	t.Run("Should encode list filters and preserve the page envelope", func(t *testing.T) {
		t.Parallel()
		client := &daemonClient{
			target: LocalClientTarget("/tmp/compozy.sock"),
			httpClient: &http.Client{Transport: roundTripperFunc(func(request *http.Request) (*http.Response, error) {
				if request.URL.Path == "/api/sessions/parent" {
					return newHTTPResponse(200, `{"session":{"id":"parent","workspace_id":"ws"}}`), nil
				}
				if request.URL.Path != "/api/workspaces/ws/sessions/parent/subagents" ||
					request.URL.Query().Get("origin") != "delegated" ||
					request.URL.Query().Get("status") != "running,completed" ||
					request.URL.Query().Get("limit") != "20" ||
					request.URL.Query().Get("cursor") != "opaque" {
					t.Fatalf("request=%s", request.URL)
				}
				return newHTTPResponse(200, `{"subagents":[],"next_cursor":"next"}`), nil
			})},
		}
		page, err := client.ListSessionSubagents(
			t.Context(),
			"parent",
			SubagentListQuery{Origin: "delegated", Status: "running,completed", Limit: 20, Cursor: "opaque"},
		)
		if err != nil || page.NextCursor == nil || *page.NextCursor != "next" || page.Subagents == nil {
			t.Fatalf("page=%+v error=%v", page, err)
		}
	})
	t.Run("Should preserve cancellation reason and accepted status", func(t *testing.T) {
		t.Parallel()
		client := &daemonClient{
			target: LocalClientTarget("/tmp/compozy.sock"),
			httpClient: &http.Client{Transport: roundTripperFunc(func(request *http.Request) (*http.Response, error) {
				if request.Method != "POST" || request.URL.Path != "/api/workspaces/ws/subagents/sub-1/cancel" {
					t.Fatalf("request=%s %s", request.Method, request.URL)
				}
				var body contract.SubagentCancelRequest
				if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
					t.Fatal(err)
				}
				if body.Reason != "Direction abandoned." {
					t.Fatalf("reason=%q", body.Reason)
				}
				return newHTTPResponse(202, `{"subagent_id":"sub-1","status":"cancel_requested"}`), nil
			})},
		}
		result, err := client.CancelSubagent(t.Context(), "ws", "sub-1", "Direction abandoned.")
		if err != nil || result.Status != "cancel_requested" {
			t.Fatalf("result=%+v error=%v", result, err)
		}
	})
	t.Run("Should send delete options and accept an empty response body", func(t *testing.T) {
		t.Parallel()
		client := &daemonClient{
			target: LocalClientTarget("/tmp/compozy.sock"),
			httpClient: &http.Client{Transport: roundTripperFunc(func(request *http.Request) (*http.Response, error) {
				if request.Method != "DELETE" || request.URL.Path != "/api/workspaces/ws/subagents/sub-1" ||
					request.URL.Query().
						Get("with_children") !=
						"true" || request.URL.Query().Get("processes") != "terminate" {
					t.Fatalf("request=%s %s", request.Method, request.URL)
				}
				return newHTTPResponse(204, ""), nil
			})},
		}
		if err := client.DeleteSubagent(
			t.Context(),
			"ws",
			"sub-1",
			true,
			contract.SessionProcessesTerminate,
		); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("Should map a deleted-row refusal to its documented code", func(t *testing.T) {
		t.Parallel()
		client := &daemonClient{
			target: LocalClientTarget("/tmp/compozy.sock"),
			httpClient: &http.Client{Transport: roundTripperFunc(func(*http.Request) (*http.Response, error) {
				return newHTTPResponse(409, `{"code":"subagent_not_deletable","error":"native"}`), nil
			})},
		}
		err := client.DeleteSubagent(t.Context(), "ws", "native", false, "")
		apiErr, ok := errors.AsType[*daemonAPIError](err)
		if !ok || apiErr.statusCode != 409 || apiErr.payload.Code != "subagent_not_deletable" {
			t.Fatalf("error=%v", err)
		}
	})
	t.Run("Should preserve the typed rename refusal", func(t *testing.T) {
		t.Parallel()
		client := &daemonClient{
			target: LocalClientTarget("/tmp/compozy.sock"),
			httpClient: &http.Client{Transport: roundTripperFunc(func(*http.Request) (*http.Response, error) {
				return newHTTPResponse(409, `{"code":"subagent_not_renamable","error":"native"}`), nil
			})},
		}
		_, err := client.RenameSubagent(t.Context(), "ws", "native", "Review")
		apiErr, ok := errors.AsType[*daemonAPIError](err)
		if !ok || apiErr.statusCode != 409 || apiErr.payload.Code != "subagent_not_renamable" {
			t.Fatalf("error = %v", err)
		}
	})
	for _, kind := range []string{"session", "subagent"} {
		t.Run("Should map unknown "+kind+" to the documented code", func(t *testing.T) {
			t.Parallel()
			client := &daemonClient{
				target: LocalClientTarget("/tmp/compozy.sock"),
				httpClient: &http.Client{Transport: roundTripperFunc(func(*http.Request) (*http.Response, error) {
					return newHTTPResponse(404, `{"error":"not found"}`), nil
				})},
			}
			var err error
			if kind == "session" {
				_, err = client.ListSessionSubagents(t.Context(), "missing", SubagentListQuery{})
			} else {
				_, err = client.GetSubagent(t.Context(), "ws", "missing")
			}
			if err == nil || !strings.HasPrefix(err.Error(), kind+"_not_found:") {
				t.Fatalf("error=%v", err)
			}
		})
	}
}

// Invariant: lifecycle process choices preserve omission and reach the owning wire field.
// Owning layer/canonical suite: UnixSocketClient methods; mutation behavior belongs to the API suite.
func TestUnixSocketClientSessionProcessPolicy(t *testing.T) {
	t.Parallel()
	for _, policy := range []contract.SessionProcessPolicy{"", "keep", "terminate"} {
		for _, choice := range []struct {
			operation string
			flag      bool
		}{
			{"stop", false}, {"stop", true}, {"archive", false}, {"archive", true}, {"delete", false},
		} {
			operation := choice.operation
			t.Run("Should encode "+operation+" with process policy "+string(policy), func(t *testing.T) {
				t.Parallel()
				mutated := false
				client := &daemonClient{target: LocalClientTarget("/tmp/compozy.sock")}
				client.httpClient = &http.Client{
					Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
						if req.Method == http.MethodGet {
							return newHTTPResponse(
								http.StatusOK,
								`{"session":{"id":"sess-1","workspace_id":"ws-1"}}`,
							), nil
						}
						mutated = true
						path, method := "/api/workspaces/ws-1/sessions/sess-1/"+operation, http.MethodPost
						if operation == "delete" {
							path, method = "/api/workspaces/ws-1/sessions/sess-1", http.MethodDelete
						}
						if req.URL.Path != path || req.Method != method {
							t.Fatalf("unexpected mutation: %s %s", req.Method, req.URL)
						}
						if operation == "stop" {
							var body map[string]any
							if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
								t.Fatal(err)
							}
							actual, present := body["processes"]
							if present != (policy != "") || (present && actual != string(policy)) {
								t.Fatalf("stop process policy: %#v", body)
							}
							if included, present := body["include_children"]; present != choice.flag ||
								present && included != true {
								t.Fatalf("stop children option: %#v", body)
							}
							if body["wait"] != choice.flag || req.URL.Query().Has("processes") {
								t.Fatalf("stop request: %#v %s", body, req.URL)
							}
						} else {
							query := req.URL.Query()
							if query.Has("processes") != (policy != "") || query.Get("processes") != string(policy) {
								t.Fatalf("policy query: %s", req.URL)
							}
							if operation == "archive" && (query.Get("stop") == "true") != choice.flag {
								t.Fatalf("archive stop query: %s", req.URL)
							}
							wantChildren := choice.flag
							if operation == "archive" {
								wantChildren = !choice.flag
							}
							if operation != "stop" && (query.Get("with_children") == "true") != wantChildren {
								t.Fatalf("with_children query: %s", req.URL)
							}
							if operation != "stop" && !wantChildren && query.Has("with_children") {
								t.Fatalf("with_children query without the opt-in: %s", req.URL)
							}
						}
						if operation == "delete" {
							return newHTTPResponse(http.StatusNoContent, ""), nil
						}
						return newHTTPResponse(http.StatusOK, `{"session":{"id":"sess-1"}}`), nil
					}),
				}
				var err error
				switch operation {
				case "stop":
					_, err = client.StopSession(t.Context(), "sess-1", choice.flag, choice.flag, policy)
				case "archive":
					_, err = client.ArchiveSession(t.Context(), "sess-1", choice.flag, !choice.flag, policy)
				case "delete":
					err = client.DeleteSession(t.Context(), "sess-1", choice.flag, policy)
				}
				if err != nil || !mutated {
					t.Fatalf("mutation: performed=%t error=%v", mutated, err)
				}
			})
		}
	}
}

func TestPermissionRollupClient(t *testing.T) {
	t.Parallel()
	t.Run("Should send canonical rollup filters and decode totals", func(t *testing.T) {
		t.Parallel()
		client := &daemonClient{
			target: LocalClientTarget("/tmp/compozy.sock"),
			httpClient: &http.Client{Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
				if req.Method != http.MethodGet || req.URL.Path != "/api/permissions/rollup" ||
					req.URL.Query().Get("days") != "7" ||
					req.URL.Query().Get("agent") != "coder" ||
					req.URL.Query().Get("unattended") != "true" {
					t.Fatalf("request = %s %s", req.Method, req.URL)
				}
				return newHTTPResponse(
					http.StatusOK,
					`{"since":"2026-01-01T00:00:00Z","until":"2026-01-07T12:00:00Z","rollups":[{"day":"2026-01-01","agent_name":"coder","decision":"deny","count":3}]}`,
				), nil
			})},
		}
		response, err := client.PermissionRollup(
			t.Context(),
			PermissionRollupQuery{Days: 7, Agent: " coder ", Unattended: true},
		)
		if err != nil || len(response.Rollups) != 1 || response.Rollups[0].Count != 3 {
			t.Fatalf("response = %#v, %v", response, err)
		}
	})
}

func TestDaemonProfileClient(t *testing.T) {
	t.Parallel()
	t.Run("Should stream profile bytes with the bounded duration and preserve API errors", func(t *testing.T) {
		t.Parallel()
		client := &daemonClient{target: LocalClientTarget("/tmp/compozy.sock"), httpClient: &http.Client{
			Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
				if req.URL.Path != "/api/daemon/profile/cpu" || req.URL.Query().Get("seconds") != "120" {
					t.Errorf("request=%s", req.URL)
				}
				return newHTTPResponse(http.StatusOK, "profile"), nil
			}),
		}}
		var data bytes.Buffer
		if err := client.CaptureDaemonProfile(t.Context(), "cpu", 120, &data); err != nil {
			t.Fatal(err)
		}
		if data.String() != "profile" {
			t.Fatalf("payload=%q", data.String())
		}
		client.httpClient.Transport = roundTripperFunc(func(_ *http.Request) (*http.Response, error) {
			return newHTTPResponse(http.StatusConflict, `{"error":"capture already active","code":"profile_busy"}`), nil
		})
		if err := client.CaptureDaemonProfile(
			t.Context(),
			"cpu",
			1,
			&data,
		); err == nil ||
			!strings.Contains(err.Error(), "capture already active") {
			t.Fatalf("error=%v", err)
		}
	})
	t.Run("Should refuse profiling a remote computer before making a request", func(t *testing.T) {
		t.Parallel()
		client := &daemonClient{target: ClientTarget{kind: clientTargetLocal, computerID: "cmp_test"}}
		if err := client.CaptureDaemonProfile(
			t.Context(),
			"heap",
			30,
			io.Discard,
		); err == nil ||
			!strings.Contains(err.Error(), "local Unix socket") {
			t.Fatalf("error=%v", err)
		}
	})
}

func TestTriggerAutomationJobWaitBudget(t *testing.T) {
	t.Parallel()
	// Invariant: explicit waits retain configured transport overhead and batch removals budget each target.
	// Owner: CLI HTTP client; canonical suite: wait-budget tests in client_test.go.
	t.Run("Should honor configured overhead without mutating the shared client", func(t *testing.T) {
		t.Parallel()
		const overhead = 2 * time.Minute
		want := overhead + time.Second
		transport := &http.Client{
			Timeout: overhead,
			Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
				deadline, ok := r.Context().Deadline()
				if !ok || time.Until(deadline) > want || time.Until(deadline) < want-time.Second {
					t.Errorf("request budget=%s want=%s", time.Until(deadline), want)
				}
				body := `{"run":{"id":"run","status":"completed"}}`
				if strings.HasSuffix(r.URL.Path, "/remove") {
					body = `{"results":[]}`
				}
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     make(http.Header),
					Body:       io.NopCloser(strings.NewReader(body)),
				}, nil
			}),
		}
		client := &daemonClient{
			httpClient: transport,
			target:     LocalClientTarget("/tmp/compozy.sock"),
		}
		if _, err := client.TriggerAutomationJob(t.Context(), "job", time.Second); err != nil {
			t.Fatal(err)
		}
		want = overhead * 2
		if _, err := client.RemoveWorktrees(
			t.Context(),
			"workspace",
			contract.RemoveWorktreesRequest{Targets: []contract.WorktreeRemovalTarget{{Ref: "a"}, {Ref: "b"}}},
		); err != nil {
			t.Fatal(err)
		}
		if transport.Timeout != overhead {
			t.Fatal("shared client timeout changed")
		}
	})

	t.Run("Should let an explicit wait outlive the ordinary client timeout", func(t *testing.T) {
		t.Parallel()
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("wait") != "true" || r.URL.Query().Get("timeout") != "1s" {
				t.Errorf("trigger query = %s", r.URL.RawQuery)
			}
			timer := time.NewTimer(50 * time.Millisecond)
			defer timer.Stop()
			select {
			case <-timer.C:
				if _, err := io.WriteString(w, `{"run":{"id":"run-long","status":"completed"}}`); err != nil {
					t.Error(err)
				}
			case <-r.Context().Done():
				t.Error("client canceled the explicit wait at its ordinary timeout")
			}
		}))
		defer server.Close()
		client := testDaemonHTTPClient(t, server)
		transport := client.httpClient
		transport.Timeout = time.Millisecond
		run, err := client.TriggerAutomationJob(t.Context(), "job-1", time.Second)
		if err != nil || run.ID != "run-long" || run.Status != automationpkg.RunCompleted {
			t.Fatalf("trigger = %#v, %v", run, err)
		}
		if transport.Timeout != time.Millisecond {
			t.Fatal("shared client timeout changed")
		}
	})
}

func TestClientRequestWaitBudget(t *testing.T) {
	t.Parallel()
	// Invariant: the answer limit starts after the longest work that the request can cause.
	// Owner: CLI HTTP client.
	const answerLimit = time.Minute
	waitMS := (30 * time.Second).Milliseconds()
	for _, item := range []struct {
		name      string
		wait      time.Duration
		unlimited bool
		call      func(context.Context, *daemonClient) error
	}{
		{
			name: "Should add the requested yield of a terminal command",
			wait: 30 * time.Second,
			call: func(ctx context.Context, client *daemonClient) error {
				_, err := client.ExecTerminal(ctx, "ws-a", TerminalExecRequest{Command: "true", YieldMs: int(waitMS)})
				return err
			},
		},
		{
			name: "Should add the default yield of a terminal command",
			wait: 10 * time.Second,
			call: func(ctx context.Context, client *daemonClient) error {
				_, err := client.ExecTerminal(ctx, "ws-a", TerminalExecRequest{Command: "true"})
				return err
			},
		},
		{
			name: "Should add the wait of a usage refresh",
			wait: 30 * time.Second,
			call: func(ctx context.Context, client *daemonClient) error {
				_, err := client.RefreshProviderUsage(ctx, contract.ProviderUsageRefreshRequest{WaitMS: &waitMS})
				return err
			},
		},
		{
			name: "Should add the longest approval and answer of a tool",
			wait: hostedMCPLongestFiniteWait,
			call: func(ctx context.Context, client *daemonClient) error {
				_, err := client.InvokeTool(ctx, toolspkg.ToolIDToolInfo.String(), ToolInvokeRequest{})
				return err
			},
		},
		{
			name:      "Should not limit the download of an extension install",
			unlimited: true,
			call: func(ctx context.Context, client *daemonClient) error {
				_, err := client.InstallExtension(ctx, InstallExtensionRequest{})
				return err
			},
		},
		{
			name:      "Should not limit the download of an extension update",
			unlimited: true,
			call: func(ctx context.Context, client *daemonClient) error {
				_, err := client.UpdateExtensions(ctx, UpdateExtensionsRequest{})
				return err
			},
		},
	} {
		t.Run(item.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				errSent := errors.New("request sent")
				var budget time.Duration
				var limited bool
				transport := roundTripperFunc(func(r *http.Request) (*http.Response, error) {
					var deadline time.Time
					deadline, limited = r.Context().Deadline()
					budget = time.Until(deadline)
					return nil, errSent
				})
				client := &daemonClient{
					target:       LocalClientTarget("/tmp/compozy.sock"),
					httpClient:   &http.Client{Transport: transport, Timeout: answerLimit},
					streamClient: &http.Client{Transport: transport},
				}
				if err := item.call(t.Context(), client); !errors.Is(err, errSent) {
					t.Fatalf("request error = %v, want %v", err, errSent)
				}
				if limited == item.unlimited || (limited && budget != item.wait+answerLimit) {
					t.Fatalf("request budget = %s, limited = %t, want %s", budget, limited, item.wait+answerLimit)
				}
				if client.httpClient.Timeout != answerLimit {
					t.Fatal("shared client timeout changed")
				}
			})
		})
	}
}

func TestUnixSocketClientLoopExecutionAndBulkNodeMethods(t *testing.T) {
	t.Parallel()

	client := &daemonClient{
		target: LocalClientTarget("/tmp/compozy.sock"),
		httpClient: &http.Client{
			Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
				switch {
				case req.Method == http.MethodGet && req.URL.Path == "/api/loop-executions":
					if req.URL.Query().Get("workspace_id") != "ws-1" || req.URL.Query().Get("limit") != "10" {
						t.Fatalf("list query = %s", req.URL.RawQuery)
					}
					return newHTTPResponse(http.StatusOK, string(mustJSON(t, contract.LoopExecutionsResponse{
						Executions: []execution.Record{{ID: "exec-1", LoopRunID: "run-1", Kind: execution.KindWorker}},
					}))), nil
				case req.Method == http.MethodGet &&
					req.URL.Path == "/api/workspaces/ws-1/loop-runs/run-1/executions/exec-1":
					return newHTTPResponse(http.StatusOK, string(mustJSON(t, contract.LoopExecutionResponse{
						ID: "exec-1", LoopRunID: "run-1", Status: execution.StatusCompleted,
					}))), nil
				case req.Method == http.MethodGet &&
					req.URL.Path == "/api/workspaces/ws-1/loop-runs/run-1/executions/exec-1/result":
					if req.URL.Query().Get("offset") != "0" || req.URL.Query().Get("limit") != "64" {
						t.Fatalf("result query = %s", req.URL.RawQuery)
					}
					return newHTTPResponse(http.StatusOK, string(mustJSON(t, contract.LoopExecutionResultResponse{
						DataBase64: "b2s=",
						Offset:     0,
						NextOffset: 2,
						TotalBytes: 2,
						EOF:        true,
					}))), nil
				case req.Method == http.MethodGet &&
					req.URL.Path == "/api/workspaces/ws-1/loop-runs/run-1/executions/missing":
					return newHTTPResponse(
						http.StatusNotFound,
						`{"code":"loop_execution_not_found","message":"execution missing"}`,
					), nil
				case req.Method == http.MethodPost &&
					req.URL.Path == "/api/workspaces/ws-1/loop-runs/run-1/nodes/requeue":
					var body contract.LoopBulkNodeReasonRequest
					if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
						t.Fatalf("decode bulk requeue: %v", err)
					}
					if body.Reason != "retired_task_gate" || body.Limit != 5 {
						t.Fatalf("bulk requeue body = %#v", body)
					}
					return newHTTPResponse(http.StatusOK, string(mustJSON(t, contract.LoopBulkNodeResponse{
						Action:    "requeue",
						Reason:    body.Reason,
						Succeeded: 1,
					}))), nil
				case req.Method == http.MethodPost &&
					req.URL.Path == "/api/workspaces/ws-1/loop-runs/run-1/nodes/cancel":
					return newHTTPResponse(http.StatusOK, string(mustJSON(t, contract.LoopBulkNodeResponse{
						Action:    "cancel",
						Reason:    "retired_task_gate",
						Succeeded: 1,
					}))), nil
				case req.Method == http.MethodPost &&
					req.URL.Path == "/api/workspaces/ws-1/loop-runs/run-1/nodes/amend":
					var body contract.LoopBulkNodeAmendRequest
					if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
						t.Fatalf("decode bulk amend: %v", err)
					}
					if body.Reason != "retired_watch_event" || len(body.Events) != 1 {
						t.Fatalf("bulk amend body = %#v", body)
					}
					return newHTTPResponse(http.StatusOK, string(mustJSON(t, contract.LoopBulkNodeResponse{
						Action:    "amend",
						Reason:    body.Reason,
						Succeeded: 2,
					}))), nil
				default:
					t.Fatalf("unexpected request %s %s", req.Method, req.URL.Path)
					return nil, nil
				}
			}),
		},
	}

	listed, err := client.ListLoopExecutions(t.Context(), "ws-1", LoopExecutionsQuery{Limit: 10})
	if err != nil || len(listed.Executions) != 1 || listed.Executions[0].ID != "exec-1" {
		t.Fatalf("ListLoopExecutions() = %#v, %v", listed, err)
	}
	detail, err := client.GetLoopExecution(t.Context(), "ws-1", "run-1", "exec-1")
	if err != nil || detail.Status != execution.StatusCompleted {
		t.Fatalf("GetLoopExecution() = %#v, %v", detail, err)
	}
	page, err := client.ReadLoopExecutionResult(t.Context(), "ws-1", "run-1", "exec-1", 0, 64)
	if err != nil || !page.EOF || page.DataBase64 != "b2s=" {
		t.Fatalf("ReadLoopExecutionResult() = %#v, %v", page, err)
	}
	_, err = client.GetLoopExecution(t.Context(), "ws-1", "run-1", "missing")
	apiErr, ok := errors.AsType[*daemonAPIError](err)
	if !ok || apiErr.payload.Code != loopExecutionNotFoundCode {
		t.Fatalf("GetLoopExecution(missing) err = %T %v, want loop_execution_not_found", err, err)
	}

	requeued, err := client.BulkRequeueLoopNodes(
		t.Context(), "ws-1", "run-1",
		contract.LoopBulkNodeReasonRequest{Reason: "retired_task_gate", Limit: 5},
		agentidentity.Credentials{},
	)
	if err != nil || requeued.Succeeded != 1 {
		t.Fatalf("BulkRequeueLoopNodes() = %#v, %v", requeued, err)
	}
	canceled, err := client.BulkCancelLoopNodes(
		t.Context(), "ws-1", "run-1",
		contract.LoopBulkNodeReasonRequest{Reason: "retired_task_gate"},
		agentidentity.Credentials{},
	)
	if err != nil || canceled.Succeeded != 1 {
		t.Fatalf("BulkCancelLoopNodes() = %#v, %v", canceled, err)
	}
	amended, err := client.BulkAmendLoopNodes(
		t.Context(), "ws-1", "run-1",
		contract.LoopBulkNodeAmendRequest{
			Reason: "retired_watch_event",
			Events: []contract.LoopWatchEventOverride{{Kind: "loop.execution.completed"}},
		},
		agentidentity.Credentials{},
	)
	if err != nil || amended.Succeeded != 2 {
		t.Fatalf("BulkAmendLoopNodes() = %#v, %v", amended, err)
	}
}

func TestDaemonTransportLanguage(t *testing.T) {
	t.Run("Should keep the HTTP method, path and decoder cause", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		var result map[string]any
		err := decodeJSONResponseBody(http.MethodGet, "/api/active", strings.NewReader("{"), &result)
		assertErrorContains(t, err, "decode GET /api/active response")
		got, ok := renderHumanExecutionError(err)
		if !ok || !errors.Is(err, io.ErrUnexpectedEOF) ||
			!strings.Contains(got, "falha ao decodificar a resposta de GET /api/active") {
			t.Fatalf("human response = %q", got)
		}
	})

	t.Run("Should keep the required path field name", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		_, err := requirePathValue("session_id", " ")
		assertErrorContains(t, err, "session_id is required")
		got, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, "informe session_id") {
			t.Fatalf("human request = %q", got)
		}
	})
}

func TestAgentClientLanguage(t *testing.T) {
	t.Run("Should retain the recovery command when the agent list cannot reach the daemon", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		client := &daemonClient{
			target: LocalClientTarget("/tmp/active.sock"),
			httpClient: &http.Client{Transport: roundTripperFunc(func(*http.Request) (*http.Response, error) {
				return nil, os.ErrNotExist
			})},
		}
		_, err := client.ListAgents(t.Context(), AgentQuery{})
		assertErrorContains(t, err, "cli: list agents: Daemon unavailable")
		got, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, "Daemon indisponível") || !strings.Contains(got, "compozy daemon start") ||
			!strings.Contains(got, "GET /api/agents") {
			t.Fatalf("agent list = %q", got)
		}
	})

	t.Run("Should keep the role name and original parser cause", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		client := &daemonClient{
			httpClient: &http.Client{Transport: roundTripperFunc(func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("{"))}, nil
			})},
		}
		_, err := client.GetRole(t.Context(), "active", RoleQuery{})
		assertErrorContains(t, err, "cli: get role: cli: decode GET /api/roles/active response")
		got, ok := renderHumanExecutionError(err)
		if !ok || !errors.Is(err, io.ErrUnexpectedEOF) ||
			!strings.Contains(
				got,
				"falha ao consultar a função: cli: falha ao decodificar a resposta de GET /api/roles/active",
			) {
			t.Fatalf("role error = %q", got)
		}
	})
}

func TestSubagentLookupLanguage(t *testing.T) {
	for _, item := range []struct {
		name       string
		list       bool
		english    string
		translated string
	}{
		{"Should keep the parent ID", true, "session_not_found: Session active not found.",
			"session_not_found: sessão active não encontrada."},
		{"Should keep the subagent ID", false, "subagent_not_found: subagent active not found",
			"subagent_not_found: subagente active não encontrado"},
	} {
		t.Run(item.name, func(t *testing.T) {
			t.Setenv("COMPOZY_LANG", cliPortuguese)
			client := &daemonClient{
				target: LocalClientTarget("/tmp/compozy.sock"),
				httpClient: &http.Client{Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
					if req.URL.Path == "/api/sessions/active" {
						return newHTTPResponse(200, "{\"session\":{\"id\":\"active\",\"workspace_id\":\"ws\"}}"), nil
					}
					return newHTTPResponse(404, "{\"code\":\"subagent_error\",\"error\":\"request refused\"}"), nil
				})},
			}
			var err error
			if item.list {
				_, err = client.ListSessionSubagents(t.Context(), "active", SubagentListQuery{})
			} else {
				_, err = client.GetSubagent(t.Context(), "ws", "active")
			}
			if err == nil || err.Error() != item.english || cliExitCodeForError(err) != 1 {
				t.Fatalf("subagent lookup error = %v", err)
			}
			got, ok := renderHumanExecutionError(err)
			if !ok || !strings.HasSuffix(got, item.translated) {
				t.Fatalf("human lookup error = %q", got)
			}
		})
	}
}

func TestSupportDownloadLanguage(t *testing.T) {
	t.Run("Should explain a missing destination before sending the request", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		client := &daemonClient{}
		err := client.DownloadSupportBundle(t.Context(), "active", nil)
		assertErrorContains(t, err, "support bundle download writer is required")
		got, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, "informe o destino para salvar o pacote de suporte") {
			t.Fatalf("missing destination = %q", got)
		}
	})

	t.Run("Should preserve both body errors and close the response once", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		body := &responseBodyProbe{reader: iotest.ErrReader(io.ErrUnexpectedEOF), closeErr: io.ErrClosedPipe}
		client := &daemonClient{httpClient: &http.Client{
			Transport: roundTripperFunc(func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: http.StatusOK, Body: body}, nil
			}),
		}}
		err := client.DownloadSupportBundle(t.Context(), "active", io.Discard)
		if !errors.Is(err, io.ErrUnexpectedEOF) || !errors.Is(err, io.ErrClosedPipe) || body.closeCalls.Load() != 1 {
			t.Fatalf("download error = %v, closes = %d", err, body.closeCalls.Load())
		}
		got, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, "falha ao baixar o pacote de suporte") ||
			!strings.Contains(got, "falha ao fechar a resposta do download do pacote de suporte") {
			t.Fatalf("human download error = %q", got)
		}
	})
}

func TestComputerAddProject(t *testing.T) {
	t.Parallel()
	const fields = `{"computer_id":"cmp_two","name":"ctrl-2","workspace_id":"ws_remote","path":"/code/compozy",`
	const success = fields + `"preference":0,"created":true,` +
		`"missing":[{"state":"provider_unavailable","name":"claude"}]}`
	const older = fields + `"preference":50,"created":null,"missing":null}`
	const scopeMessage = "This device cannot add projects on ctrl-2: settings:write is missing."
	const gitMessage = "ctrl-2 could not clone compozy: access denied."
	t.Run("Should add the project of the current directory [UT-039]", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		client := computerProjectFixtureClient(t, http.StatusCreated, success)
		transport := client.httpClient.Transport
		client.httpClient.Transport = roundTripperFunc(func(r *http.Request) (*http.Response, error) {
			switch r.URL.Path {
			case "/api/workspaces":
				return newHTTPResponse(200, fmt.Sprintf(`{"workspaces":[{"id":"ws_local","root_dir":%q}]}`, dir)), nil
			case "/api/workspaces/ws_local":
				return newHTTPResponse(200, `{"workspace":{"id":"ws_local","name":"compozy"}}`), nil
			default:
				return transport.RoundTrip(r)
			}
		})
		deps := newTestDeps(t, client)
		deps.getwd = func() (string, error) { return dir, nil }
		out, _, err := executeRootCommand(t, deps, "computer", "add-project", "ctrl-2")
		if err != nil || !strings.Contains(out, "Added compozy to ctrl-2") {
			t.Fatalf("inferred project = %q, %v", out, err)
		}
	})
	args := []string{"computer", "add-project", "ctrl-2", "--workspace", "compozy"}
	for _, tc := range []struct {
		name       string
		status     int
		body, want string
	}{
		{"Should describe missing sign-in and Manual only [UT-039]", 201, success,
			"Added compozy to ctrl-2 at /code/compozy.\n" +
				"Still missing: claude is not signed in on ctrl-2.\n" +
				"ctrl-2 is set to Manual only. Auto does not use it."},
		{"Should describe an existing project [UT-039]", 200,
			strings.Replace(success, `"created":true`, `"created":false`, 1),
			"ctrl-2 already has compozy at /code/compozy."},
		{"Should preserve unknown fields on an older target [UT-039]", 200, older,
			"compozy is on ctrl-2 at /code/compozy. Update CompozyOS on ctrl-2 to see what is missing."},
		{"Should report a missing permission [UT-039]", 403,
			`{"code":"remote_scope_denied","error":"` + scopeMessage + `"}`, scopeMessage},
		{"Should report a clone error [UT-039]", 502,
			`{"code":"move_clone_failed","error":"` + gitMessage + `"}`, gitMessage},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			client := computerProjectFixtureClient(t, tc.status, tc.body)
			var out, stderr bytes.Buffer
			code := executeContextWithDeps(t.Context(), newTestDeps(t, client), args, &out, &stderr)
			if tc.status >= 400 {
				if code != 1 || !strings.Contains(stderr.String(), tc.want) {
					t.Fatalf("exit %d, stderr %s", code, &stderr)
				}
				return
			}
			if code != 0 || !strings.Contains(out.String(), tc.want) {
				t.Fatalf("exit %d, stdout %s, stderr %s", code, &out, &stderr)
			}
			raw, _, err := executeRootCommand(t, newTestDeps(t, client), append(args, "-o", "json")...)
			var got, want map[string]any
			if err != nil || json.Unmarshal([]byte(raw), &got) != nil || json.Unmarshal([]byte(tc.body), &want) != nil {
				t.Fatalf("JSON = %s, %v", raw, err)
			}
			want["resolution_source"] = workspaceResolutionFlag
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("JSON = %s, want %v", raw, want)
			}
		})
	}
}

func computerProjectFixtureClient(t *testing.T, status int, body string) *daemonClient {
	t.Helper()
	return &daemonClient{
		target: LocalClientTarget("/tmp/compozy.sock"),
		httpClient: &http.Client{
			Timeout: 30 * time.Second,
			Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
				switch r.URL.Path {
				case "/api/workspaces/compozy":
					return newHTTPResponse(200, `{"workspace":{"id":"ws_local","name":"compozy"}}`), nil
				case contract.ComputersPath:
					return newHTTPResponse(200, `{"computers":[{"id":"cmp_two","name":"ctrl-2"}]}`), nil
				case "/api/computers/cmp_two/projects":
					var req contract.AddComputerProjectRequest
					deadline, ok := r.Context().Deadline()
					if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&req) != nil ||
						req.WorkspaceID != "ws_local" ||
						!ok ||
						time.Until(deadline) < 40*time.Second {
						t.Errorf("unexpected project request %v, deadline %v", req, deadline)
					}
					return newHTTPResponse(status, body), nil
				default:
					return nil, fmt.Errorf("unexpected request %s", r.URL.Path)
				}
			}),
		},
	}
}
