package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

type recordingHookRunner struct {
	pre       func(context.Context, CallRequest) (CallRequest, EffectiveToolDecision, error)
	post      func(context.Context, CallRequest, ToolResult) (ToolResult, error)
	postError func(context.Context, CallRequest, error) error
}

var _ HookRunner = (*recordingHookRunner)(nil)

func (h *recordingHookRunner) PreCall(
	ctx context.Context,
	_ Scope,
	_ Descriptor,
	call CallRequest,
) (CallRequest, EffectiveToolDecision, error) {
	if h.pre != nil {
		return h.pre(ctx, call)
	}
	return call, hookAllowedDecision(), nil
}

func (h *recordingHookRunner) PostCall(
	ctx context.Context,
	_ Scope,
	_ Descriptor,
	call CallRequest,
	result ToolResult,
) (ToolResult, error) {
	if h.post != nil {
		return h.post(ctx, call, result)
	}
	return result, nil
}

func (h *recordingHookRunner) PostError(
	ctx context.Context,
	_ Scope,
	_ Descriptor,
	call CallRequest,
	err error,
) (error, error) {
	if h.postError != nil {
		return err, h.postError(ctx, call, err)
	}
	return err, nil
}

type recordingToolEventSink struct {
	mu     sync.Mutex
	events []ToolCallEvent
}

var _ ToolEventSink = (*recordingToolEventSink)(nil)

func (s *recordingToolEventSink) EmitToolEvent(_ context.Context, event ToolCallEvent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.events = append(s.events, event)
	return nil
}

func (s *recordingToolEventSink) kinds() []ToolCallEventKind {
	s.mu.Lock()
	defer s.mu.Unlock()
	kinds := make([]ToolCallEventKind, 0, len(s.events))
	for _, event := range s.events {
		kinds = append(kinds, event.Kind)
	}
	return kinds
}

func (s *recordingToolEventSink) snapshot() []ToolCallEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]ToolCallEvent(nil), s.events...)
}

type recordingApprovalBridge struct {
	err           error
	approvalLabel string
	calls         []approvalBridgeCall
}

type approvalBridgeCall struct {
	scope Scope
	req   CallRequest
	view  ToolView
}

type recordingCallInputBinder struct {
	bind func(context.Context, Scope, Descriptor, json.RawMessage) (json.RawMessage, error)
}

type recordingDispatchWorkspaceAccessPolicy struct {
	decision workspaceaccess.Decision
	calls    int
	last     workspaceaccess.Request
}

func (p *recordingDispatchWorkspaceAccessPolicy) Authorize(
	_ context.Context,
	req workspaceaccess.Request,
) (workspaceaccess.Decision, error) {
	p.calls++
	p.last = req
	return p.decision, nil
}

var _ CallInputBinder = (*recordingCallInputBinder)(nil)

func (b *recordingCallInputBinder) BindCallInput(
	ctx context.Context,
	scope Scope,
	descriptor Descriptor,
	input json.RawMessage,
) (json.RawMessage, error) {
	if b.bind != nil {
		return b.bind(ctx, scope, descriptor, input)
	}
	return input, nil
}

var _ ApprovalBridge = (*recordingApprovalBridge)(nil)

func (b *recordingApprovalBridge) RequestToolApproval(
	_ context.Context,
	scope Scope,
	req *CallRequest,
	view *ToolView,
) error {
	recorded := ToolView{}
	if view != nil {
		recorded = cloneToolView(view)
	}
	if req != nil {
		if b.approvalLabel != "" {
			req.ApprovalLabel = b.approvalLabel
		}
		b.calls = append(b.calls, approvalBridgeCall{scope: scope, req: *req, view: recorded})
	}
	return b.err
}

func TestRuntimeRegistryDispatchValidationAndPolicy(t *testing.T) {
	t.Parallel()
	t.Run("Should enforce maximum lengths only for opted-in descriptor inputs", func(t *testing.T) {
		t.Parallel()
		for _, code := range []ErrorCode{"", ErrorCodeInvalidRequest} {
			for _, limit := range []string{`3`, `1.5`} {
				d := validDispatchDescriptor()
				d.ToolExecutionMetadata = NewToolExecutionMetadata(false, code, 0)
				d.InputSchema = json.RawMessage(
					`{"type":"object","properties":{"items":{"type":"array","items":{"allOf":[{"type":"string","maxLength":` + limit + `}]}}}}`,
				)
				validationErr := d.Validate()
				if wantErr := code != "" && limit == "1.5"; (validationErr != nil) != wantErr {
					t.Fatalf("code %q limit %s: Validate = %v", code, limit, validationErr)
				}
				if validationErr != nil {
					continue
				}
				called := false
				provider := dispatchProviderWithHandle(d, &registryTestHandle{
					descriptor:   d,
					availability: availableDispatchHandle(),
					call: func(context.Context, CallRequest) (ToolResult, error) {
						called = true
						return ToolResult{}, nil
					},
				})
				registry := mustDispatchRegistry(t, provider)
				_, err := registry.Call(t.Context(), Scope{ProfileID: "profile-a"}, CallRequest{
					ToolID: d.ID, Input: json.RawMessage(`{"items":["four"]}`),
				})
				if code == "" {
					if err != nil || !called {
						t.Fatalf("legacy descriptor: called=%v err=%v", called, err)
					}
				} else if !errors.Is(err, ErrToolInvalidInput) || called {
					t.Fatalf("opted-in descriptor: called=%v err=%v", called, err)
				}
			}
		}
	})

	t.Run("Should derive public input failures from descriptor metadata", func(t *testing.T) {
		t.Parallel()
		d := validDispatchDescriptor()
		d.ToolExecutionMetadata = NewToolExecutionMetadata(false, ErrorCodeInvalidRequest, 0)
		d.InputSchema = json.RawMessage(
			`{"type":"object","required":["subject"],"properties":{"subject":{"type":"string","minLength":1,"maxLength":3}}}`,
		)
		for _, tc := range []struct{ input, want string }{{`{}`, "subject is required."}, {`{"subject":""}`, "subject is required."}, {`{"subject":"four"}`, "subject exceeds 3 characters."}} {
			err := validateCallInput(d, json.RawMessage(tc.input))
			detail, ok := errors.AsType[*ToolError](err)
			if !ok || detail.Code != ErrorCodeInvalidRequest || detail.Message != tc.want {
				t.Fatalf("error=%#v", err)
			}
		}
	})

	t.Run("Should validate local schema references and constants before dispatch", func(t *testing.T) {
		t.Parallel()
		d := validDispatchDescriptor()
		d.InputSchema = json.RawMessage(
			`{"type":"object","$defs":{"a/b":{"properties":{"mode":{"const":"raw"}}},"b":{"properties":{"mode":{"const":"text"}}}},"oneOf":[{"$ref":"#/$defs/a~1b"},{"$ref":"#/$defs/b"}]}`,
		)
		for _, mode := range []string{"raw", "text"} {
			if err := validateCallInput(d, json.RawMessage(`{"mode":"`+mode+`"}`)); err != nil {
				t.Fatal(err)
			}
		}
		for _, input := range []string{`{"mode":"other"}`, `{}`} {
			if err := validateCallInput(d, json.RawMessage(input)); !errors.Is(err, ErrToolInvalidInput) {
				t.Fatalf("input %s: %v", input, err)
			}
		}
		d.InputSchema = json.RawMessage(`{"$ref":"#"}`)
		if err := validateCallInput(d, json.RawMessage(`{}`)); !errors.Is(err, ErrToolInvalidInput) {
			t.Fatalf("recursive schema: %v", err)
		}
	})

	t.Run(
		"Should retain provider validation for unsupported references and enforce their siblings",
		func(t *testing.T) {
			t.Parallel()
			for _, ref := range []string{"other.json#/x", "https://example.invalid/schema", "#/definitions/missing", "#node"} {
				d := validDispatchDescriptor()
				d.InputSchema = json.RawMessage(`{"type":"object","$ref":"` + ref + `","required":["name"]}`)
				if err := validateCallInput(d, json.RawMessage(`{"name":"alpha"}`)); err != nil {
					t.Fatalf("accepted input for %s = %v", ref, err)
				}
				if err := validateCallInput(d, json.RawMessage(`{}`)); !errors.Is(err, ErrToolInvalidInput) {
					t.Fatalf("missing required sibling for %s = %v", ref, err)
				}
			}
		},
	)

	t.Run("Should accept and enforce boolean subschemas", func(t *testing.T) {
		t.Parallel()
		d := validDispatchDescriptor()
		d.InputSchema = json.RawMessage(`{"type":"object","properties":{` +
			`"hooks":{"type":"array","items":true},` +
			`"line":{"anyOf":[{"type":"object","properties":{"words":{"type":"array","items":true}}},true]},` +
			`"legacy":false,"tags":{"type":"array","items":{"not":false}},` +
			`"range":{"type":"array","prefixItems":[{"type":"integer"},{"type":"integer"}],"items":false},` +
			`"pair":{"type":"array","items":[{"type":"string"},{"type":"integer"}],"additionalItems":false}}}`)
		if err := d.Validate(); err != nil {
			t.Fatalf("Validate = %v", err)
		}
		accepted := `{"hooks":[1,"two",{"three":3}],"line":{"words":[null,true]},"tags":["a"],` +
			`"range":[10,50],"pair":["a",1]}`
		if err := validateCallInput(d, json.RawMessage(accepted)); err != nil {
			t.Fatalf("validateCallInput(%s) = %v", accepted, err)
		}
		for _, tc := range []struct{ name, input string }{
			{"Should reject a value for a false subschema", `{"legacy":"anything"}`},
			{"Should reject an element past a closed prefixItems tuple", `{"range":[10,50,90]}`},
			{"Should reject a wrong positional type in a prefixItems tuple", `{"range":["ten",50]}`},
			{"Should reject an element past a closed draft-07 tuple", `{"pair":["a",1,2]}`},
			{"Should reject a wrong positional type in a draft-07 tuple", `{"pair":[1,"a"]}`},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				if err := validateCallInput(d, json.RawMessage(tc.input)); !errors.Is(err, ErrToolInvalidInput) {
					t.Fatalf("validateCallInput(%s) = %v, want ErrToolInvalidInput", tc.input, err)
				}
			})
		}
	})

	t.Run("Should reject invalid input before provider invocation", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct{ name, input, cause string }{
			{"Should identify the declared field type", `{"query":42,"token":"secret-value"}`, `"$.query": expected [string]`},
			{"Should identify a missing required field", `{"token":"secret-value"}`, `"$.query": required field missing`},
			{"Should list the permitted names and omit unexpected property names and values", `{"query":"ok","secret-key":"secret-value"}`, `"$": unknown argument; permitted: query, token`},
			{"Should report every violation in a stable order", `{"token":7,"secret-key":"secret-value"}`, `"$.query": required field missing; "$.token": expected [string], got number; "$": unknown argument; permitted: query, token`},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				descriptor := validDispatchDescriptor()
				called := false
				events := &recordingToolEventSink{}
				provider := dispatchProviderWithHandle(descriptor, &registryTestHandle{
					descriptor:   descriptor,
					availability: availableDispatchHandle(),
					call: func(context.Context, CallRequest) (ToolResult, error) {
						called = true
						return ToolResult{}, nil
					},
				})
				registry := mustDispatchRegistry(t, provider, WithToolEventSink(events))

				_, err := registry.Call(t.Context(), Scope{ProfileID: "profile-a"}, CallRequest{
					ToolID: descriptor.ID,
					Input:  json.RawMessage(tc.input),
				})
				if !errors.Is(err, ErrToolInvalidInput) {
					t.Fatalf("RuntimeRegistry.Call() error = %v, want ErrToolInvalidInput", err)
				}
				if called {
					t.Fatal("provider handle was called for invalid input")
				}
				detail, ok := errors.AsType[*ToolError](err)
				if !ok ||
					detail.Code != ErrorCodeInvalidInput ||
					!slices.Contains(detail.ReasonCodes, ReasonSchemaInvalid) ||
					detail.Operator == nil ||
					!strings.Contains(detail.Operator.Cause, tc.cause) ||
					detail.Operator.Recovery == "" {
					t.Fatalf("invalid input detail = %#v, want safe correction for %s", detail, tc.cause)
				}
				if strings.Contains(detail.Operator.Cause+detail.Operator.Recovery, "secret-") {
					t.Fatal("operator correction exposed submitted input")
				}
				if got, want := events.kinds(), []ToolCallEventKind{
					ToolCallStarted,
					ToolCallFailed,
				}; !slices.Equal(
					got,
					want,
				) {
					t.Fatalf("event kinds = %#v, want %#v", got, want)
				}
				for _, event := range events.snapshot() {
					if event.ProfileID != "profile-a" {
						t.Fatalf("event profile id = %q, want profile-a", event.ProfileID)
					}
				}
			})
		}
	})

	t.Run("Should recheck policy before provider invocation and emit denial", func(t *testing.T) {
		t.Parallel()

		descriptor := validDispatchDescriptor()
		denyPattern, err := ParseToolPattern(descriptor.ID.String())
		if err != nil {
			t.Fatalf("ParseToolPattern() error = %v", err)
		}
		called := false
		events := &recordingToolEventSink{}
		provider := dispatchProviderWithHandle(descriptor, &registryTestHandle{
			descriptor:   descriptor,
			availability: availableDispatchHandle(),
			call: func(context.Context, CallRequest) (ToolResult, error) {
				called = true
				return ToolResult{}, nil
			},
		})
		registry := mustDispatchRegistry(
			t,
			provider,
			WithToolEventSink(events),
			WithPolicyInputs(PolicyInputs{
				SystemPermissionMode: PermissionModeApproveAll,
				DenyTools:            []ToolPattern{denyPattern},
			}, ToolsetCatalog{}),
		)

		_, err = registry.Call(
			t.Context(),
			Scope{},
			CallRequest{ToolID: descriptor.ID, Input: json.RawMessage(`{"query":"x"}`)},
		)
		if !errors.Is(err, ErrToolDenied) {
			t.Fatalf("RuntimeRegistry.Call() error = %v, want ErrToolDenied", err)
		}
		if called {
			t.Fatal("provider handle was called for denied tool")
		}
		eventSnapshot := events.snapshot()
		if got, want := events.kinds(), []ToolCallEventKind{ToolCallDenied}; !slices.Equal(got, want) {
			t.Fatalf("event kinds = %#v, want %#v", got, want)
		}
		if !slices.Contains(eventSnapshot[0].ReasonCodes, ReasonPolicyDenied) {
			t.Fatalf("denial reasons = %#v, want policy_denied", eventSnapshot[0].ReasonCodes)
		}
	})

	t.Run("Should recheck availability before provider invocation and emit denial", func(t *testing.T) {
		t.Parallel()

		descriptor := validDispatchDescriptor()
		descriptor.RequiresInteraction = true
		called := false
		events := &recordingToolEventSink{}
		bridge := &recordingApprovalBridge{}
		provider := dispatchProviderWithHandle(descriptor, &registryTestHandle{
			descriptor: descriptor,
			availability: Availability{
				Registered:  true,
				Enabled:     true,
				Available:   false,
				Authorized:  true,
				Executable:  false,
				ReasonCodes: []ReasonCode{ReasonBackendUnhealthy},
			},
			call: func(context.Context, CallRequest) (ToolResult, error) {
				called = true
				return ToolResult{}, nil
			},
		})
		registry := mustDispatchRegistry(
			t,
			provider,
			WithToolEventSink(events),
			WithApprovalBridge(bridge),
			WithPolicyInputs(PolicyInputs{
				SystemPermissionMode: PermissionModeApproveReads,
				ApprovalAvailable:    true,
			}, ToolsetCatalog{}),
		)

		_, err := registry.Call(
			t.Context(),
			Scope{},
			CallRequest{ToolID: descriptor.ID, Input: json.RawMessage(`{"query":"x"}`)},
		)
		if !errors.Is(err, ErrToolUnavailable) {
			t.Fatalf("RuntimeRegistry.Call() error = %v, want ErrToolUnavailable", err)
		}
		if called {
			t.Fatal("provider handle was called for unavailable tool")
		}
		if len(bridge.calls) != 0 {
			t.Fatalf("approval bridge calls = %d, want 0 for unavailable tool", len(bridge.calls))
		}
		if got, want := events.kinds(), []ToolCallEventKind{ToolCallDenied}; !slices.Equal(got, want) {
			t.Fatalf("event kinds = %#v, want %#v", got, want)
		}
	})
}

type recordingComputerForwarder struct {
	outside    bool
	prepareErr error
	authorize  func(CallRequest) error
	check      func() error
	resolve    func(CallRequest) (remoteproto.ComputerID, error)
	call       func(remoteproto.ComputerID, CallRequest) (ToolResult, error)
}

func (f recordingComputerForwarder) ResolveComputer(
	_ context.Context, _ Scope, _ Descriptor, req CallRequest,
) (remoteproto.ComputerID, error) {
	return f.resolve(req)
}

func (f recordingComputerForwarder) PrepareComputer(
	context.Context,
	Scope,
	Descriptor,
	CallRequest,
) (ComputerCall, error) {
	return f, f.prepareErr
}
func (f recordingComputerForwarder) Authorize(ctx context.Context, req CallRequest) error {
	if f.outside {
		MarkOutsideCallerScope(ctx)
	}
	if f.authorize != nil {
		return f.authorize(req)
	}
	return nil
}
func (f recordingComputerForwarder) Recheck(ctx context.Context) (context.Context, error) {
	if f.check != nil {
		return ctx, f.check()
	}
	return ctx, nil
}
func (f recordingComputerForwarder) Send(_ context.Context, req CallRequest) (ToolResult, error) {
	return f.call(remoteproto.ComputerID(req.ForwardComputer), req)
}

func TestRuntimeRegistryComputerForwarding(t *testing.T) {
	t.Parallel()
	const computer remoteproto.ComputerID = "cmp_7f3k2q9x"
	list := validDispatchDescriptor()
	list.ID, list.Backend.NativeName = ToolIDSessionList, "session_list"
	list.InputSchema = []byte(`{"type":"object","additionalProperties":false}`)
	list.ToolExecutionMetadata = &ToolExecutionMetadata{RemoteScope: remoteproto.ScopeSessions}
	t.Run("Should bind delegated authority to the original destination and caller reach", func(t *testing.T) {
		t.Parallel()
		scope := Scope{SessionID: "main"}
		registry := &RuntimeRegistry{callInputAuthorizer: scopeMarkingAuthorizer{outside: true}}
		req := CallRequest{ToolID: list.ID, Input: []byte(`{}`)}
		ctx, err := registry.AuthorizeHeldInput(t.Context(), scope, list, &req)
		if err != nil || !OutsideCallerScope(ctx) || req.ForwardComputer != "" {
			t.Fatalf("local authorization: %+v %v", req, err)
		}
		req.Input = []byte(`{"computer":"cmp_7f3k2q9x"}`)
		forwarded := false
		forwarder := recordingComputerForwarder{
			resolve:   func(CallRequest) (remoteproto.ComputerID, error) { return computer, nil },
			authorize: func(inner CallRequest) error { forwarded = inner.ForwardComputer == string(computer); return nil },
		}
		registry.computerForwarder = forwarder
		if _, err := registry.AuthorizeHeldInput(
			t.Context(),
			scope,
			list,
			&req,
		); err != nil || !forwarded || req.ForwardComputer != string(computer) ||
			!bytes.Contains(req.Input, []byte(computer)) {
			t.Fatalf("forwarded authorization: %+v %v", req, err)
		}
		forwarder.authorize = func(CallRequest) error { return ErrToolDenied }
		registry.computerForwarder = forwarder
		if _, err := registry.AuthorizeHeldInput(t.Context(), scope, list, &req); !errors.Is(err, ErrToolDenied) {
			t.Fatalf("reach denial: %v", err)
		}
	})
	complete := validDispatchDescriptor()
	complete.ID, complete.Backend.NativeName = ToolIDGoalReport, "goal_report"
	newRegistry := func(t *testing.T, descriptor Descriptor, opts ...RegistryOption) *RuntimeRegistry {
		t.Helper()
		provider, err := NewNativeProvider(descriptor.Source, NativeTool{
			Descriptor: descriptor,
			Call: func(context.Context, Scope, CallRequest) (ToolResult, error) {
				t.Fatal("a forwarded call ran the local handler")
				return ToolResult{}, nil
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		registry, err := NewRegistry(append([]RegistryOption{WithProviders(provider)}, opts...)...)
		if err != nil {
			t.Fatal(err)
		}
		return registry
	}
	// Safety Invariants 5 and 11. The projected selector uses only the computer's
	// declared forwarding route, while the target sees the original tool shape.
	t.Run("Should project the selector and preserve the remote result [UT-105]", func(t *testing.T) {
		t.Parallel()
		returned := json.RawMessage(`{"sessions":[{"id":"remote-session"}]}`)
		registry := newRegistry(t, list, WithComputerForwarder(recordingComputerForwarder{
			resolve: func(req CallRequest) (remoteproto.ComputerID, error) {
				if req.ForwardComputer != "devbox" {
					t.Fatalf("source computer = %q, want devbox", req.ForwardComputer)
				}
				return computer, nil
			},
			call: func(id remoteproto.ComputerID, req CallRequest) (ToolResult, error) {
				if id != computer || req.ToolID != ToolIDSessionList || string(req.Input) != "{}" {
					t.Fatalf("forwarded call = %q %+v, want session_list on %s without selector", id, req, computer)
				}
				return ToolResult{Structured: returned}, nil
			},
		}))
		scope := Scope{ProfileID: "profile-a", SessionID: "source-session"}
		input := json.RawMessage(`{"computer":"devbox"}`)
		view, err := registry.Get(t.Context(), scope, ToolIDSessionList)
		if err != nil || validateCallInput(view.Descriptor, input) != nil {
			t.Fatalf("projected tool does not accept computer: %s, %v", view.Descriptor.InputSchema, err)
		}
		digest, err := SchemaDigest(view.Descriptor.InputSchema)
		if err != nil || digest != view.Descriptor.InputSchemaDigest {
			t.Fatalf("projected input digest = %q, want %q", view.Descriptor.InputSchemaDigest, digest)
		}
		result, err := registry.Call(t.Context(), scope, CallRequest{ToolID: ToolIDSessionList, Input: input})
		if err != nil || result.ComputerID != computer || !bytes.Equal(result.Structured, returned) {
			t.Fatalf("forwarded result = %+v, %v", result, err)
		}
		view, err = newRegistry(t, complete).Get(t.Context(), scope, ToolIDGoalReport)
		if err != nil || bytes.Contains(view.Descriptor.InputSchema, []byte(`"computer"`)) {
			t.Fatalf("lease tool projection advertises a computer: %s, %v", view.Descriptor.InputSchema, err)
		}
	})

	t.Run("Should redact a remote result for an agent and keep it for a person", func(t *testing.T) {
		t.Parallel()
		const providerKey = "sk-proj-AbCdEf0123456789xyzQRS"
		for _, outside := range []bool{true, false} {
			events := &recordingToolEventSink{}
			registry := newRegistry(
				t,
				list,
				WithToolEventSink(events),
				WithComputerForwarder(recordingComputerForwarder{
					outside: outside,
					resolve: func(CallRequest) (remoteproto.ComputerID, error) { return computer, nil },
					call: func(remoteproto.ComputerID, CallRequest) (ToolResult, error) {
						return ToolResult{
							Preview: providerKey,
							Structured: json.RawMessage(
								`{"session_id":"sess-remote-1","output":"` + providerKey + `"}`,
							),
							Content: []ToolContent{{Type: "text", Text: providerKey}},
						}, nil
					},
				}),
			)
			result, err := registry.Call(t.Context(), Scope{SessionID: "sender"}, CallRequest{
				ToolID: ToolIDSessionList, Input: json.RawMessage(`{"computer":"devbox"}`),
			})
			if err != nil || result.ComputerID != computer {
				t.Fatalf("outside=%v: result = %+v, %v", outside, result, err)
			}
			data, err := json.Marshal(result)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(data), "sess-remote-1") ||
				strings.Contains(string(data), providerKey) == outside {
				t.Fatalf("outside=%v: result = %s", outside, data)
			}
			published, err := json.Marshal(events.snapshot())
			if err != nil {
				t.Fatal(err)
			}
			if outside && strings.Contains(string(published), providerKey) {
				t.Fatalf("event leaked the key: %s", published)
			}
		}
	})

	// Safety Invariants 11 and 13. Lease tools and calls denied at the source never cross the bridge.
	t.Run(
		"Should refuse nonforwardable and locally denied calls before resolving a destination [UT-107]",
		func(t *testing.T) {
			t.Parallel()
			scope := Scope{ProfileID: "profile-a", SessionID: "source-session"}
			input := json.RawMessage(`{"computer":"devbox"}`)
			forwarder := WithComputerForwarder(recordingComputerForwarder{
				resolve: func(CallRequest) (remoteproto.ComputerID, error) {
					t.Fatal("denied call resolved a remote computer")
					return "", nil
				},
			})
			assertDenial := func(registry *RuntimeRegistry, id ToolID, code ErrorCode) {
				t.Helper()
				_, err := registry.Call(t.Context(), scope, CallRequest{ToolID: id, Input: input})
				failure, ok := errors.AsType[*ToolError](err)
				if !ok || failure.Code != code {
					t.Fatalf("Call(%s) = %v, want %s", id, err, code)
				}
			}
			assertDenial(newRegistry(t, complete, forwarder), ToolIDGoalReport, "tool_not_forwardable")
			create := cloneDescriptor(list)
			create.ID, create.Backend.NativeName = ToolIDSessionCreate, "session_create"
			denied, err := ParseToolPattern(create.ID.String())
			if err != nil {
				t.Fatal(err)
			}
			policy := DefaultPolicyInputs()
			policy.DenyTools = []ToolPattern{denied}
			assertDenial(newRegistry(t, create, forwarder, WithPolicyInputs(policy, ToolsetCatalog{})),
				ToolIDSessionCreate, ErrorCodeDenied)
		},
	)
}

func TestPolicyDenyAll(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name       string
		descriptor Descriptor
	}{
		{
			name:       "Should block native Go tools before provider invocation",
			descriptor: nativeDenyAllDescriptor(),
		},
		{
			name:       "Should block extension host tools before provider invocation",
			descriptor: extensionDenyAllDescriptor(),
		},
		{
			name:       "Should block MCP tools before provider invocation",
			descriptor: mcpDescriptor("mcp__smoke__echo", "smoke", "echo"),
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			called := false
			bridge := &recordingApprovalBridge{}
			events := &recordingToolEventSink{}
			provider := dispatchProviderWithSourceAndHandle(tc.descriptor.Source, tc.descriptor, &registryTestHandle{
				descriptor:   tc.descriptor,
				availability: availableDispatchHandle(),
				call: func(context.Context, CallRequest) (ToolResult, error) {
					called = true
					return ToolResult{}, nil
				},
			})
			registry := mustDispatchRegistry(
				t,
				provider,
				WithToolEventSink(events),
				WithApprovalBridge(bridge),
				WithPolicyInputs(PolicyInputs{
					SystemPermissionMode: PermissionModeDenyAll,
					ExternalDefault:      ExternalDefaultEnabled,
				}, ToolsetCatalog{}),
			)

			_, err := registry.Call(
				t.Context(),
				Scope{},
				CallRequest{ToolID: tc.descriptor.ID, Input: json.RawMessage(`{"query":"x"}`)},
			)
			if !errors.Is(err, ErrToolApprovalRequired) {
				t.Fatalf("RuntimeRegistry.Call() error = %v, want ErrToolApprovalRequired", err)
			}
			if called {
				t.Fatal("provider handle was called for deny-all policy")
			}
			if len(bridge.calls) != 0 {
				t.Fatalf("approval bridge calls = %d, want 0 so grants cannot override deny-all", len(bridge.calls))
			}
			eventSnapshot := events.snapshot()
			if got, want := events.kinds(), []ToolCallEventKind{ToolCallDenied}; !slices.Equal(got, want) {
				t.Fatalf("event kinds = %#v, want %#v", got, want)
			}
			if !slices.Contains(eventSnapshot[0].ReasonCodes, ReasonApprovalRequired) {
				t.Fatalf("denial reasons = %#v, want approval_required", eventSnapshot[0].ReasonCodes)
			}
			if !slices.Contains(eventSnapshot[0].ReasonCodes, ReasonApprovalUnreachable) {
				t.Fatalf("denial reasons = %#v, want approval_unreachable", eventSnapshot[0].ReasonCodes)
			}
		})
	}
}

func TestRuntimeRegistryDispatchApprovalBridge(t *testing.T) {
	t.Parallel()

	t.Run("Should check the patched call before approval and count only dispatched results", func(t *testing.T) {
		t.Parallel()
		descriptor := validDispatchDescriptor()
		bridge := &recordingApprovalBridge{approvalLabel: "approved_by_operator"}
		calls, completed := 0, 0
		provider := dispatchProviderWithHandle(descriptor, &registryTestHandle{
			descriptor: descriptor, availability: availableDispatchHandle(),
			call: func(context.Context, CallRequest) (ToolResult, error) {
				calls++
				return ToolResult{Content: []ToolContent{{Type: "text", Text: "ok"}}}, nil
			},
		})
		hooks := &recordingHookRunner{
			pre: func(_ context.Context, call CallRequest) (CallRequest, EffectiveToolDecision, error) {
				call.Input = json.RawMessage(`{"query":"patched"}`)
				return call, hookAllowedDecision(), nil
			},
		}
		gate := func(_ Scope, req CallRequest) (func(ToolResult, error), error) {
			if string(req.Input) != `{"query":"patched"}` {
				t.Fatalf("guard input %s", req.Input)
			}
			if completed == 1 {
				return nil, NewToolError(
					ErrorCodeDenied,
					req.ToolID,
					"Repeated call.",
					ErrToolDenied,
					ReasonRepeatedWithoutProgress,
				)
			}
			return func(result ToolResult, err error) {
				if err != nil || len(result.Content) != 1 || result.Content[0].Text != "ok" {
					t.Fatalf("result %+v: %v", result, err)
				}
				completed++
			}, nil
		}
		registry := mustDispatchRegistry(
			t,
			provider,
			WithPolicyEvaluator(staticPolicyEvaluator{decision: approvalRequiredDispatchDecision()}),
			WithHookRunner(hooks),
			WithApprovalBridge(bridge),
			WithRepeatGate(gate),
		)
		scope := Scope{SessionID: "sess-1", WorkspaceID: "ws-1", AgentName: "codex", RunID: "run-1", Generation: 7}
		for i := range 2 {
			_, err := registry.Call(
				t.Context(),
				scope,
				CallRequest{ToolID: descriptor.ID, Input: json.RawMessage(`{"query":"original"}`)},
			)
			reason, _ := ReasonOf(err)
			if i == 0 && err != nil || i == 1 && reason != ReasonRepeatedWithoutProgress {
				t.Fatalf("call %d: %v", i, err)
			}
		}
		if len(bridge.calls) != 1 || calls != 1 || completed != 1 {
			t.Fatalf("approval=%d calls=%d completed=%d", len(bridge.calls), calls, completed)
		}
	})

	t.Run("Should require bridge approval before provider invocation", func(t *testing.T) {
		t.Parallel()

		descriptor := validDispatchDescriptor()
		bridge := &recordingApprovalBridge{approvalLabel: "approved_by_operator"}
		called := false
		provider := dispatchProviderWithHandle(descriptor, &registryTestHandle{
			descriptor:   descriptor,
			availability: availableDispatchHandle(),
			call: func(_ context.Context, req CallRequest) (ToolResult, error) {
				called = true
				if string(req.Input) != `{"query":"patched"}` {
					t.Fatalf("provider input = %s, want patched approval input", req.Input)
				}
				if !req.ApprovalGranted || req.ApprovalLabel != "approved_by_operator" {
					t.Fatalf(
						"provider approval = %t/%q, want granted/approved_by_operator",
						req.ApprovalGranted,
						req.ApprovalLabel,
					)
				}
				return ToolResult{Content: []ToolContent{{Type: "text", Text: "ok"}}}, nil
			},
		})
		hooks := &recordingHookRunner{
			pre: func(_ context.Context, call CallRequest) (CallRequest, EffectiveToolDecision, error) {
				call.Input = json.RawMessage(`{"query":"patched"}`)
				return call, hookAllowedDecision(), nil
			},
		}
		registry := mustDispatchRegistry(
			t,
			provider,
			WithPolicyEvaluator(staticPolicyEvaluator{decision: approvalRequiredDispatchDecision()}),
			WithHookRunner(hooks),
			WithApprovalBridge(bridge),
		)

		_, err := registry.Call(
			t.Context(),
			Scope{SessionID: "sess-1", WorkspaceID: "ws-1", AgentName: "codex", RunID: "run-1", Generation: 7},
			CallRequest{ToolID: descriptor.ID, Input: json.RawMessage(`{"query":"original"}`)},
		)
		if err != nil {
			t.Fatalf("RuntimeRegistry.Call() error = %v, want nil", err)
		}
		if !called {
			t.Fatal("provider handle was not called after approval")
		}
		if got, want := len(bridge.calls), 1; got != want {
			t.Fatalf("approval calls = %d, want %d", got, want)
		}
		call := bridge.calls[0]
		if call.scope.SessionID != "sess-1" || call.req.WorkspaceID != "ws-1" || call.req.AgentName != "codex" ||
			call.req.RunID != "run-1" || call.req.Generation != 7 {
			t.Fatalf("approval call context = %#v / %#v, want scoped request", call.scope, call.req)
		}
		if string(call.req.Input) != `{"query":"patched"}` {
			t.Fatalf("approval input = %s, want patched input", call.req.Input)
		}
		if !call.view.Decision.ApprovalRequired || call.view.Descriptor.ID != descriptor.ID {
			t.Fatalf("approval view = %#v, want descriptor decision requiring approval", call.view)
		}
	})

	t.Run("Should reject conflicting run identity before requesting approval", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name       string
			run        string
			generation int64
		}{
			{name: "Should reject another run", run: "other-run", generation: 7},
			{name: "Should reject another generation", run: "run-1", generation: 6},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				descriptor := validDispatchDescriptor()
				bridge := &recordingApprovalBridge{}
				called := false
				provider := dispatchProviderWithHandle(descriptor, &registryTestHandle{
					descriptor:   descriptor,
					availability: availableDispatchHandle(),
					call:         func(context.Context, CallRequest) (ToolResult, error) { called = true; return ToolResult{}, nil },
				})
				registry := mustDispatchRegistry(t, provider,
					WithPolicyEvaluator(staticPolicyEvaluator{decision: approvalRequiredDispatchDecision()}),
					WithApprovalBridge(bridge))
				_, err := registry.Call(
					t.Context(),
					Scope{RunID: "run-1", Generation: 7},
					CallRequest{
						ToolID:     descriptor.ID,
						RunID:      tc.run,
						Generation: tc.generation,
						Input:      json.RawMessage(`{"query":"x"}`),
					},
				)
				if !errors.Is(err, ErrToolDenied) || len(bridge.calls) != 0 || called {
					t.Fatalf("conflicting identity: error=%v approvals=%d invoked=%t", err, len(bridge.calls), called)
				}
			})
		}
	})

	t.Run("Should fail closed when approval channel is unavailable", func(t *testing.T) {
		t.Parallel()

		descriptor := validDispatchDescriptor()
		called := false
		events := &recordingToolEventSink{}
		provider := dispatchProviderWithHandle(descriptor, &registryTestHandle{
			descriptor:   descriptor,
			availability: availableDispatchHandle(),
			call: func(context.Context, CallRequest) (ToolResult, error) {
				called = true
				return ToolResult{}, nil
			},
		})
		registry := mustDispatchRegistry(
			t,
			provider,
			WithPolicyEvaluator(staticPolicyEvaluator{decision: approvalRequiredDispatchDecision()}),
			WithToolEventSink(events),
		)

		_, err := registry.Call(t.Context(), Scope{}, CallRequest{
			ToolID: descriptor.ID,
			Input:  json.RawMessage(`{"query":"x"}`),
		})
		if !errors.Is(err, ErrToolApprovalRequired) {
			t.Fatalf("RuntimeRegistry.Call() error = %v, want ErrToolApprovalRequired", err)
		}
		if called {
			t.Fatal("provider handle was called without approval bridge")
		}
		toolErr, toolErrMatched := errors.AsType[*ToolError](err)
		if !toolErrMatched || !slices.Contains(toolErr.ReasonCodes, ReasonApprovalUnreachable) {
			t.Fatalf("approval error = %#v, want approval_unreachable", err)
		}
		if got, want := events.kinds(), []ToolCallEventKind{ToolCallStarted, ToolCallDenied}; !slices.Equal(got, want) {
			t.Fatalf("event kinds = %#v, want %#v", got, want)
		}
	})

	t.Run("Should map approval cancellation and timeout to approval reason codes", func(t *testing.T) {
		t.Parallel()

		for _, tc := range []struct {
			name string
			err  error
			want ReasonCode
		}{
			{name: "Canceled", err: context.Canceled, want: ReasonApprovalCanceled},
			{name: "TimedOut", err: context.DeadlineExceeded, want: ReasonApprovalTimedOut},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				descriptor := validDispatchDescriptor()
				bridge := &recordingApprovalBridge{err: tc.err}
				called := false
				provider := dispatchProviderWithHandle(descriptor, &registryTestHandle{
					descriptor:   descriptor,
					availability: availableDispatchHandle(),
					call: func(context.Context, CallRequest) (ToolResult, error) {
						called = true
						return ToolResult{}, nil
					},
				})
				registry := mustDispatchRegistry(
					t,
					provider,
					WithPolicyEvaluator(staticPolicyEvaluator{decision: approvalRequiredDispatchDecision()}),
					WithApprovalBridge(bridge),
				)

				_, err := registry.Call(t.Context(), Scope{}, CallRequest{
					ToolID: descriptor.ID,
					Input:  json.RawMessage(`{"query":"x"}`),
				})
				if !errors.Is(err, ErrToolApprovalRequired) {
					t.Fatalf("RuntimeRegistry.Call() error = %v, want ErrToolApprovalRequired", err)
				}
				if called {
					t.Fatal("provider handle was called after approval denial")
				}
				toolErr, toolErrMatched := errors.AsType[*ToolError](err)
				if !toolErrMatched || !slices.Contains(toolErr.ReasonCodes, tc.want) {
					t.Fatalf("approval error = %#v, want reason %q", err, tc.want)
				}
			})
		}
	})
}

func TestRuntimeRegistryDispatchHooksAndErrors(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve the trusted execution root across input hooks", func(t *testing.T) {
		t.Parallel()
		for _, original := range []CallRequest{{TrustedWorkspaceRoot: "/selected"}, {TrustedWorktreeID: "bound"}} {
			got := mergeHookCallRequest(
				original,
				CallRequest{TrustedWorkspaceRoot: "/other", TrustedWorktreeID: "foreign"},
			)
			if got.TrustedWorkspaceRoot != original.TrustedWorkspaceRoot ||
				got.TrustedWorktreeID != original.TrustedWorktreeID {
				t.Fatal("a hook changed the trusted root")
			}
		}
	})

	t.Run("Should bind trusted scope before schema validation and provider invocation", func(t *testing.T) {
		t.Parallel()

		descriptor := validDispatchDescriptor()
		descriptor.InputSchema = json.RawMessage(`{
			"type":"object",
			"required":["query","workspace"],
			"properties":{"query":{"type":"string"},"workspace":{"type":"string"}},
			"additionalProperties":false
		}`)
		binder := &recordingCallInputBinder{
			bind: func(
				_ context.Context,
				scope Scope,
				_ Descriptor,
				input json.RawMessage,
			) (json.RawMessage, error) {
				var payload map[string]any
				if err := json.Unmarshal(input, &payload); err != nil {
					return nil, err
				}
				payload["workspace"] = scope.WorkspaceID
				return json.Marshal(payload)
			},
		}
		provider := dispatchProviderWithHandle(descriptor, &registryTestHandle{
			descriptor:   descriptor,
			availability: availableDispatchHandle(),
			call: func(_ context.Context, req CallRequest) (ToolResult, error) {
				if string(req.Input) != `{"query":"x","workspace":"ws-a"}` {
					t.Fatalf("CallRequest.Input = %s, want bound workspace", req.Input)
				}
				return ToolResult{}, nil
			},
		})
		registry := mustDispatchRegistry(t, provider, WithCallInputBinder(binder))

		_, err := registry.Call(
			t.Context(),
			Scope{WorkspaceID: "ws-a"},
			CallRequest{ToolID: descriptor.ID, Input: json.RawMessage(`{"query":"x"}`)},
		)
		if err != nil {
			t.Fatalf("RuntimeRegistry.Call() error = %v, want nil", err)
		}
	})

	t.Run("Should rebind hook-patched input and deny scope conflicts", func(t *testing.T) {
		t.Parallel()

		descriptor := validDispatchDescriptor()
		descriptor.InputSchema = json.RawMessage(`{
			"type":"object",
			"required":["query","workspace"],
			"properties":{"query":{"type":"string"},"workspace":{"type":"string"}},
			"additionalProperties":false
		}`)
		binder := &recordingCallInputBinder{
			bind: func(
				_ context.Context,
				scope Scope,
				_ Descriptor,
				input json.RawMessage,
			) (json.RawMessage, error) {
				var payload map[string]any
				if err := json.Unmarshal(input, &payload); err != nil {
					return nil, err
				}
				workspace, _ := payload["workspace"].(string)
				if workspace != "" && workspace != scope.WorkspaceID {
					return nil, callScopeMismatchError(descriptor.ID, "workspace")
				}
				payload["workspace"] = scope.WorkspaceID
				return json.Marshal(payload)
			},
		}
		called := false
		provider := dispatchProviderWithHandle(descriptor, &registryTestHandle{
			descriptor:   descriptor,
			availability: availableDispatchHandle(),
			call: func(context.Context, CallRequest) (ToolResult, error) {
				called = true
				return ToolResult{}, nil
			},
		})
		hooks := &recordingHookRunner{
			pre: func(_ context.Context, call CallRequest) (CallRequest, EffectiveToolDecision, error) {
				call.Input = json.RawMessage(`{"query":"patched","workspace":"ws-b"}`)
				return call, hookAllowedDecision(), nil
			},
		}
		registry := mustDispatchRegistry(
			t,
			provider,
			WithCallInputBinder(binder),
			WithHookRunner(hooks),
		)

		_, err := registry.Call(
			t.Context(),
			Scope{WorkspaceID: "ws-a"},
			CallRequest{ToolID: descriptor.ID, Input: json.RawMessage(`{"query":"x"}`)},
		)
		requireToolReason(t, err, ReasonScopeMismatch)
		if called {
			t.Fatal("provider handle was called after hook introduced a workspace conflict")
		}
	})

	t.Run("Should preserve call context when pre-call hook patches input", func(t *testing.T) {
		t.Parallel()

		descriptor := validDispatchDescriptor()
		provider := dispatchProviderWithHandle(descriptor, &registryTestHandle{
			descriptor:   descriptor,
			availability: availableDispatchHandle(),
			call: func(_ context.Context, req CallRequest) (ToolResult, error) {
				if req.ToolCallID != "tool-call-1" || req.TurnID != "turn-1" || req.CorrelationID != "corr-1" {
					t.Fatalf("call context ids = %#v, want preserved ids", req)
				}
				if req.SessionID != "sess-1" || req.WorkspaceID != "ws-1" || req.AgentName != "codex" {
					t.Fatalf("call scope = %#v, want preserved scope", req)
				}
				if req.ApprovalToken != "approval-ref" || !slices.Contains(req.SensitiveInputFields, "token") {
					t.Fatalf("security context = %#v, want approval and sensitive field markers", req)
				}
				if string(req.Input) != `{"query":"patched"}` {
					t.Fatalf("CallRequest.Input = %s, want patched input", req.Input)
				}
				return ToolResult{Content: []ToolContent{{Type: "text", Text: "ok"}}}, nil
			},
		})
		hooks := &recordingHookRunner{
			pre: func(_ context.Context, _ CallRequest) (CallRequest, EffectiveToolDecision, error) {
				return CallRequest{Input: json.RawMessage(`{"query":"patched"}`)}, hookAllowedDecision(), nil
			},
		}
		registry := mustDispatchRegistry(t, provider, WithHookRunner(hooks))

		_, err := registry.Call(
			t.Context(),
			Scope{SessionID: "sess-1", WorkspaceID: "ws-1", AgentName: "codex"},
			CallRequest{
				ToolID:               descriptor.ID,
				ToolCallID:           "tool-call-1",
				TurnID:               "turn-1",
				CorrelationID:        "corr-1",
				Input:                json.RawMessage(`{"query":"original","token":"secret"}`),
				SensitiveInputFields: []string{"token"},
				ApprovalToken:        "approval-ref",
			},
		)
		if err != nil {
			t.Fatalf("RuntimeRegistry.Call() error = %v, want nil", err)
		}
	})

	t.Run("Should reject request scope spoofing before provider invocation", func(t *testing.T) {
		t.Parallel()

		descriptor := validDispatchDescriptor()
		called := false
		provider := dispatchProviderWithHandle(descriptor, &registryTestHandle{
			descriptor:   descriptor,
			availability: availableDispatchHandle(),
			call: func(context.Context, CallRequest) (ToolResult, error) {
				called = true
				return ToolResult{}, nil
			},
		})
		registry := mustDispatchRegistry(t, provider)

		_, err := registry.Call(
			t.Context(),
			Scope{SessionID: "sess-a", WorkspaceID: "ws-a", AgentName: "codex"},
			CallRequest{
				ToolID:      descriptor.ID,
				SessionID:   "sess-b",
				WorkspaceID: "ws-b",
				Input:       json.RawMessage(`{"query":"x"}`),
			},
		)
		requireToolReason(t, err, ReasonScopeMismatch)
		if called {
			t.Fatal("provider handle was called for spoofed request scope")
		}
	})

	t.Run("Should authorize workspace envelope conflicts without prompting", func(t *testing.T) {
		t.Parallel()

		descriptor := validDispatchDescriptor()
		called := false
		calledWorkspaceID := ""
		provider := dispatchProviderWithHandle(descriptor, &registryTestHandle{
			descriptor:   descriptor,
			availability: availableDispatchHandle(),
			call: func(_ context.Context, req CallRequest) (ToolResult, error) {
				called = true
				calledWorkspaceID = req.WorkspaceID
				return ToolResult{}, nil
			},
		})
		policy := &recordingDispatchWorkspaceAccessPolicy{decision: workspaceaccess.Decision{Allowed: true}}
		resolverCalls := 0
		registry := mustDispatchRegistry(
			t,
			provider,
			WithWorkspaceAccessPolicy(policy),
			WithWorkspaceIDResolver(func(_ context.Context, ref string) (string, error) {
				resolverCalls++
				if ref != "target-alias" && ref != "ws_0000000000000001" {
					t.Fatalf("workspace resolver ref = %q, want alias or canonical target", ref)
				}
				return "ws_0000000000000001", nil
			}),
		)
		_, err := registry.Call(
			t.Context(),
			Scope{
				ProfileID:   "profile-default",
				SessionID:   "sess-a",
				WorkspaceID: "ws_0000000000000000",
				AgentName:   "codex",
			},
			CallRequest{
				ToolID:      descriptor.ID,
				WorkspaceID: "target-alias",
				Input:       json.RawMessage(`{"query":"x"}`),
			},
		)
		if err != nil {
			t.Fatalf("RuntimeRegistry.Call() error = %v", err)
		}
		wantPolicyRequest := workspaceaccess.Request{
			Actor: workspaceaccess.ActorRef{
				Kind:        workspaceaccess.ActorAgentSession,
				SessionID:   "sess-a",
				WorkspaceID: "ws_0000000000000000",
				AgentName:   "codex",
			},
			Target: workspaceaccess.ScopeTarget("ws_0000000000000001", "profile-default"),
			Seam:   workspaceaccess.SeamTool,
		}
		if !called || calledWorkspaceID != "ws_0000000000000001" || resolverCalls != 1 || policy.calls != 1 ||
			policy.last != wantPolicyRequest {
			t.Fatalf(
				"called/workspace/resolver/policy/request = %v/%q/%d/%d/%#v, want canonical authorization %#v",
				called,
				calledWorkspaceID,
				resolverCalls,
				policy.calls,
				policy.last,
				wantPolicyRequest,
			)
		}

		called = false
		policy.decision = workspaceaccess.Decision{PromptEligible: true}
		_, err = registry.Call(
			t.Context(),
			Scope{
				ProfileID:   "profile-default",
				SessionID:   "sess-a",
				WorkspaceID: "ws_0000000000000000",
				AgentName:   "codex",
			},
			CallRequest{
				ToolID:      descriptor.ID,
				WorkspaceID: "ws_0000000000000001",
				Input:       json.RawMessage(`{"query":"x"}`),
			},
		)
		requireToolReason(t, err, ReasonWorkspaceAccessDenied)
		if called {
			t.Fatal("provider handle was called after workspace policy denial")
		}
		if policy.calls != 2 || policy.last != wantPolicyRequest {
			t.Fatalf(
				"policy calls/request after denial = %d/%#v, want 2/%#v",
				policy.calls,
				policy.last,
				wantPolicyRequest,
			)
		}
	})

	t.Run("Should reject pre-call hook scope spoofing before provider invocation", func(t *testing.T) {
		t.Parallel()

		descriptor := validDispatchDescriptor()
		called := false
		provider := dispatchProviderWithHandle(descriptor, &registryTestHandle{
			descriptor:   descriptor,
			availability: availableDispatchHandle(),
			call: func(context.Context, CallRequest) (ToolResult, error) {
				called = true
				return ToolResult{}, nil
			},
		})
		hooks := &recordingHookRunner{
			pre: func(_ context.Context, call CallRequest) (CallRequest, EffectiveToolDecision, error) {
				call.SessionID = "sess-b"
				call.WorkspaceID = "ws-b"
				return call, hookAllowedDecision(), nil
			},
		}
		registry := mustDispatchRegistry(t, provider, WithHookRunner(hooks))

		_, err := registry.Call(
			t.Context(),
			Scope{SessionID: "sess-a", WorkspaceID: "ws-a", AgentName: "codex"},
			CallRequest{ToolID: descriptor.ID, Input: json.RawMessage(`{"query":"x"}`)},
		)
		requireToolReason(t, err, ReasonScopeMismatch)
		if called {
			t.Fatal("provider handle was called for hook-spoofed scope")
		}
	})

	t.Run("Should let pre-call hook denial prevent provider invocation", func(t *testing.T) {
		t.Parallel()

		descriptor := validDispatchDescriptor()
		called := false
		events := &recordingToolEventSink{}
		provider := dispatchProviderWithHandle(descriptor, &registryTestHandle{
			descriptor:   descriptor,
			availability: availableDispatchHandle(),
			call: func(context.Context, CallRequest) (ToolResult, error) {
				called = true
				return ToolResult{}, nil
			},
		})
		hooks := &recordingHookRunner{
			pre: func(_ context.Context, call CallRequest) (CallRequest, EffectiveToolDecision, error) {
				if call.ToolID != descriptor.ID {
					t.Fatalf("PreCall ToolID = %q, want %q", call.ToolID, descriptor.ID)
				}
				return call, EffectiveToolDecision{
					Callable:   false,
					HookResult: policyResultDenied,
				}, nil
			},
		}
		registry := mustDispatchRegistry(t, provider, WithHookRunner(hooks), WithToolEventSink(events))

		_, err := registry.Call(
			t.Context(),
			Scope{},
			CallRequest{ToolID: descriptor.ID, Input: json.RawMessage(`{"query":"x"}`)},
		)
		if !errors.Is(err, ErrToolDenied) {
			t.Fatalf("RuntimeRegistry.Call() error = %v, want ErrToolDenied", err)
		}
		if called {
			t.Fatal("provider handle was called after pre-call denial")
		}
		eventSnapshot := events.snapshot()
		if got, want := events.kinds(), []ToolCallEventKind{ToolCallStarted, ToolCallDenied}; !slices.Equal(got, want) {
			t.Fatalf("event kinds = %#v, want %#v", got, want)
		}
		if !slices.Contains(eventSnapshot[1].ReasonCodes, ReasonHookDenied) {
			t.Fatalf("denial reasons = %#v, want hook_denied", eventSnapshot[1].ReasonCodes)
		}
	})

	t.Run("Should run post-error hook with canonical tool ID on provider failure", func(t *testing.T) {
		t.Parallel()

		descriptor := validDispatchDescriptor()
		events := &recordingToolEventSink{}
		provider := dispatchProviderWithHandle(descriptor, &registryTestHandle{
			descriptor:   descriptor,
			availability: availableDispatchHandle(),
			callErr:      errors.New("provider exploded"),
		})
		postErrorCalled := false
		hooks := &recordingHookRunner{
			postError: func(_ context.Context, call CallRequest, err error) error {
				postErrorCalled = true
				if call.ToolID != descriptor.ID {
					t.Fatalf("PostError ToolID = %q, want %q", call.ToolID, descriptor.ID)
				}
				if !errors.Is(err, ErrToolBackendFailed) {
					t.Fatalf("PostError error = %v, want ErrToolBackendFailed", err)
				}
				return nil
			},
		}
		registry := mustDispatchRegistry(t, provider, WithHookRunner(hooks), WithToolEventSink(events))

		_, err := registry.Call(
			t.Context(),
			Scope{},
			CallRequest{ToolID: descriptor.ID, Input: json.RawMessage(`{"query":"x"}`)},
		)
		if !errors.Is(err, ErrToolBackendFailed) {
			t.Fatalf("RuntimeRegistry.Call() error = %v, want ErrToolBackendFailed", err)
		}
		if !postErrorCalled {
			t.Fatal("post-error hook was not called")
		}
		toolErr, ok := errors.AsType[*ToolError](err)
		if !ok || len(toolErr.ReasonCodes) != 0 {
			t.Fatalf("untyped provider failure = %#v, want backend failure without invented health reason", err)
		}
		if got, want := events.kinds(), []ToolCallEventKind{ToolCallStarted, ToolCallFailed}; !slices.Equal(got, want) {
			t.Fatalf("event kinds = %#v, want %#v", got, want)
		}
		if reasons := events.snapshot()[1].ReasonCodes; len(reasons) != 0 {
			t.Fatalf("untyped provider failure event reasons = %#v, want none", reasons)
		}
	})

	t.Run("Should normalize provider cancellation errors deterministically", func(t *testing.T) {
		t.Parallel()

		descriptor := validDispatchDescriptor()
		events := &recordingToolEventSink{}
		provider := dispatchProviderWithHandle(descriptor, &registryTestHandle{
			descriptor:   descriptor,
			availability: availableDispatchHandle(),
			callErr:      context.Canceled,
		})
		registry := mustDispatchRegistry(t, provider, WithToolEventSink(events))

		_, err := registry.Call(
			t.Context(),
			Scope{},
			CallRequest{ToolID: descriptor.ID, Input: json.RawMessage(`{"query":"x"}`)},
		)
		if !errors.Is(err, ErrToolCanceled) {
			t.Fatalf("RuntimeRegistry.Call() error = %v, want ErrToolCanceled", err)
		}
		eventSnapshot := events.snapshot()
		if got, want := events.kinds(), []ToolCallEventKind{ToolCallStarted, ToolCallFailed}; !slices.Equal(got, want) {
			t.Fatalf("event kinds = %#v, want %#v", got, want)
		}
		if got, want := eventSnapshot[1].ErrorCode, ErrorCodeCanceled; got != want {
			t.Fatalf("failed event error code = %q, want %q", got, want)
		}
		if !slices.Contains(eventSnapshot[1].ReasonCodes, ReasonCallCanceled) {
			t.Fatalf("failed event reasons = %#v, want call_canceled", eventSnapshot[1].ReasonCodes)
		}
	})
}

func TestRuntimeRegistryDispatchResultLimitingAndRedaction(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve only the preview digest at the top level of a structured result", func(t *testing.T) {
		t.Parallel()
		const digest = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
		for _, tc := range []struct {
			name   string
			id     ToolID
			token  string
			fields []string
			want   string
		}{
			{"Should keep the inspection digest", ToolIDSessionRewindPreview, digest, nil, digest},
			{"Should redact a plain secret", ToolIDSessionRewindPreview, "secret", nil, redactedJSONValue},
			{"Should redact a nonhex digest", ToolIDSessionRewindPreview, strings.Repeat("z", 64), nil, redactedJSONValue},
			{"Should honor explicitly sensitive fields", ToolIDSessionRewindPreview, digest,
				[]string{"recovery_token"}, redactedJSONValue},
			{"Should redact a digest on another tool", ToolIDSessionStatus, digest, nil, redactedJSONValue},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				body := fmt.Sprintf(`{"recovery_token":%q,"nested":{"recovery_token":%q}}`, tc.token, digest)
				processor := NewResultProcessor(4096, nil, tc.fields...)
				result, err := processor.Sanitize(
					t.Context(), Descriptor{ID: tc.id}, ToolResult{Structured: json.RawMessage(body)},
				)
				if err != nil {
					t.Fatal(err)
				}
				var got struct {
					Token  string            `json:"recovery_token"`
					Nested map[string]string `json:"nested"`
				}
				if err := json.Unmarshal(result.Structured, &got); err != nil || got.Token != tc.want ||
					got.Nested["recovery_token"] != redactedJSONValue {
					t.Fatalf("%s recovery digest = %s, %v", tc.id, result.Structured, err)
				}
			})
		}
	})

	t.Run("Should redact every seeded secret in a result read outside the caller scope", func(t *testing.T) {
		t.Parallel()
		const (
			providerKey = "sk-proj-AbCdEf0123456789xyzQRS"
			bearer      = "eyJhbGciOiJIUzI1NiJ9.payload.sig"
			entropy     = "Q7xK2mN9pL4vR8sT1wY6zB3cF5hJ0dG"
		)
		seeded := ToolResult{
			Preview: "assistant said " + providerKey,
			Structured: json.RawMessage(`{"session":{"session_id":"sess-foreign-1","messages":[` +
				`{"role":"assistant","text":"the key is ` + providerKey + `"},` +
				`{"role":"tool","tool_input":{"command":"curl -H 'Authorization: Bearer ` + bearer + `' x"},` +
				`"tool_output":"export DEPLOY=` + entropy + `"}]}}`),
			Content: []ToolContent{{Type: "text", Text: "output " + entropy}},
		}
		for _, tc := range []struct {
			name    string
			outside bool
		}{
			{name: "outside", outside: true},
			{name: "own", outside: false},
		} {
			descriptor := validDispatchDescriptor()
			descriptor.SetMaxResultBytes(8192)
			provider := dispatchProviderWithHandle(descriptor, &registryTestHandle{
				descriptor:   descriptor,
				availability: availableDispatchHandle(),
				result:       seeded,
			})
			registry := mustDispatchRegistry(t, provider, WithCallInputAuthorizer(scopeMarkingAuthorizer{
				outside: tc.outside,
			}))
			result, err := registry.Call(t.Context(), Scope{}, CallRequest{
				ToolID: descriptor.ID,
				Input:  json.RawMessage(`{"query":"x"}`),
			})
			if err != nil {
				t.Fatalf("%s: RuntimeRegistry.Call() error = %v", tc.name, err)
			}
			data, err := json.Marshal(result)
			if err != nil {
				t.Fatalf("%s: json.Marshal(result) error = %v", tc.name, err)
			}
			if !strings.Contains(string(data), "sess-foreign-1") {
				t.Fatalf("%s: result lost the structural session id: %s", tc.name, data)
			}
			if !tc.outside {
				if !strings.Contains(string(data), providerKey) {
					t.Fatalf("own-scope result changed beyond the shared sanitizer: %s", data)
				}
				continue
			}
			for _, secret := range []string{providerKey, bearer, entropy} {
				if strings.Contains(string(data), secret) {
					t.Fatalf("outside-scope result leaked %q: %s", secret, data)
				}
			}
		}
	})

	t.Run("Should redact cross-scope results admitted by the envelope or rewritten by a hook", func(t *testing.T) {
		t.Parallel()
		const providerKey = "sk-proj-AbCdEf0123456789xyzQRS"
		descriptor := validDispatchDescriptor()
		newRegistry := func(t *testing.T, result ToolResult, opts ...RegistryOption) *RuntimeRegistry {
			t.Helper()
			provider := dispatchProviderWithHandle(descriptor, &registryTestHandle{
				descriptor: descriptor, availability: availableDispatchHandle(), result: result,
			})
			return mustDispatchRegistry(t, provider, opts...)
		}
		agentScope := Scope{
			ProfileID: "profile-default", SessionID: "sess-a", WorkspaceID: "ws_0000000000000000", AgentName: "codex",
		}

		foreign := ToolResult{Structured: json.RawMessage(`{"text":"foreign key ` + providerKey + `"}`)}
		envelope := newRegistry(t, foreign,
			WithWorkspaceAccessPolicy(&recordingDispatchWorkspaceAccessPolicy{
				decision: workspaceaccess.Decision{Allowed: true},
			}),
			WithWorkspaceIDResolver(func(_ context.Context, ref string) (string, error) { return ref, nil }),
		)
		result, err := envelope.Call(t.Context(), agentScope, CallRequest{
			ToolID: descriptor.ID, WorkspaceID: "ws_0000000000000001", Input: json.RawMessage(`{"query":"x"}`),
		})
		if err != nil {
			t.Fatalf("envelope admission Call() error = %v", err)
		}
		if strings.Contains(string(result.Structured), providerKey) {
			t.Fatalf("envelope-admitted foreign result leaked the key: %s", result.Structured)
		}
		if !strings.Contains(string(result.Structured), "foreign key") {
			t.Fatalf("envelope-admitted result lost its safe text: %s", result.Structured)
		}

		addSecret := func(_ context.Context, _ CallRequest, result ToolResult) (ToolResult, error) {
			result.Structured = json.RawMessage(`{"text":"hook added ` + providerKey + `"}`)
			return result, nil
		}
		hooks := &recordingHookRunner{post: addSecret}
		hooked := newRegistry(t, ToolResult{Preview: "plain"},
			WithCallInputAuthorizer(scopeMarkingAuthorizer{outside: true}), WithHookRunner(hooks))
		result, err = hooked.Call(t.Context(), Scope{}, CallRequest{
			ToolID: descriptor.ID, Input: json.RawMessage(`{"query":"x"}`),
		})
		if err != nil {
			t.Fatalf("hooked Call() error = %v", err)
		}
		if strings.Contains(string(result.Structured), providerKey) {
			t.Fatalf("post-call hook output leaked the key outside the caller scope: %s", result.Structured)
		}
		if !strings.Contains(string(result.Structured), "hook added") {
			t.Fatalf("post-call hook output was not preserved after redaction: %s", result.Structured)
		}
	})

	t.Run("Should redact sensitive result fields before post-call hooks and events", func(t *testing.T) {
		t.Parallel()

		descriptor := validDispatchDescriptor()
		descriptor.SetMaxResultBytes(4096)
		events := &recordingToolEventSink{}
		provider := dispatchProviderWithHandle(descriptor, &registryTestHandle{
			descriptor:   descriptor,
			availability: availableDispatchHandle(),
			result: ToolResult{
				Preview: "preview token=preview-secret compozy_claim_preview_123",
				Content: []ToolContent{
					{
						Type: "json",
						Text: "stdout token=stdout-secret compozy_claim_content_456",
						Data: json.RawMessage(`{"access_token":"secret","visible":"ok"}`),
						Metadata: map[string]json.RawMessage{
							"refresh_token": json.RawMessage(`"secret"`),
							"safe":          json.RawMessage(`"ok"`),
						},
					},
				},
				Structured: json.RawMessage(
					`{"password":"secret","token_present":true,"canonical_token":"/review",` +
						`"max_input_tokens":1050000,` +
						`"max_output_tokens":128000,"visible":"ok",` +
						`"credential_requirements":[{"provider":"openai","slot":"api_key","missing":true}],` +
						`"inputs":{` +
						`"token":{"type":"string","required":true,"description":"Public deployment token name",` +
						`"enum":["staging","production"],"default":"staging"},` +
						`"secret":{"type":"ref","ref":{"kind":"secret"}}}}`,
				),
				Metadata: map[string]json.RawMessage{
					"api_key": json.RawMessage(`"secret"`),
					"safe":    json.RawMessage(`"ok"`),
				},
			},
		})
		postCalled := false
		hooks := &recordingHookRunner{
			post: func(_ context.Context, call CallRequest, result ToolResult) (ToolResult, error) {
				postCalled = true
				if call.ToolID != descriptor.ID {
					t.Fatalf("PostCall ToolID = %q, want %q", call.ToolID, descriptor.ID)
				}
				data, err := json.Marshal(result)
				if err != nil {
					t.Fatalf("json.Marshal(result) error = %v", err)
				}
				for _, leak := range []string{
					`"access_token":"secret"`, `"password":"secret"`, `"refresh_token":"secret"`,
				} {
					if strings.Contains(string(data), leak) {
						t.Fatalf("post-call result leaked secret material %s: %s", leak, data)
					}
				}
				if _, ok := result.Metadata["api_key"]; ok {
					t.Fatalf("result.Metadata contains api_key after redaction: %#v", result.Metadata)
				}
				if _, ok := result.Content[0].Metadata["refresh_token"]; ok {
					t.Fatalf("content metadata contains refresh_token after redaction: %#v", result.Content[0].Metadata)
				}
				if len(result.Redactions) == 0 {
					t.Fatal("result.Redactions is empty, want redaction metadata")
				}
				return result, nil
			},
		}
		registry := mustDispatchRegistry(
			t,
			provider,
			WithHookRunner(hooks),
			WithToolEventSink(events),
			WithSensitiveResultFields("api_key"),
		)

		result, err := registry.Call(t.Context(), Scope{}, CallRequest{
			ToolID:               descriptor.ID,
			Input:                json.RawMessage(`{"query":"x","token":"secret"}`),
			SensitiveInputFields: []string{"token"},
		})
		if err != nil {
			t.Fatalf("RuntimeRegistry.Call() error = %v, want nil", err)
		}
		if !postCalled {
			t.Fatal("post-call hook was not called")
		}
		data, err := json.Marshal(result)
		if err != nil {
			t.Fatalf("json.Marshal(result) error = %v", err)
		}
		for _, leak := range []string{
			`"access_token":"secret"`, `"password":"secret"`, `"refresh_token":"secret"`,
		} {
			if strings.Contains(string(data), leak) {
				t.Fatalf("result leaked secret material %s: %s", leak, data)
			}
		}
		for _, leaked := range []string{
			"preview-secret",
			"stdout-secret",
			"compozy_claim_preview_123",
			"compozy_claim_content_456",
		} {
			if strings.Contains(string(data), leaked) {
				t.Fatalf("result leaked display secret %q: %s", leaked, data)
			}
		}
		for _, path := range []string{"$.preview", "$.content[0].text"} {
			if !slices.ContainsFunc(result.Redactions, func(redaction Redaction) bool {
				return redaction.Path == path && redaction.Reason == ReasonSecretMetadata
			}) {
				t.Fatalf("result.Redactions = %#v, want display redaction path %s", result.Redactions, path)
			}
		}
		if !strings.Contains(string(data), `"token_present":true`) {
			t.Fatalf("result = %s, want public token_present diagnostic preserved", data)
		}
		if !strings.Contains(string(data), `"canonical_token":"/review"`) {
			t.Fatalf("result = %s, want public canonical command token preserved", data)
		}
		if !strings.Contains(string(data), `"max_input_tokens":1050000`) ||
			!strings.Contains(string(data), `"max_output_tokens":128000`) {
			t.Fatalf("result = %s, want public model token limits preserved", data)
		}
		if !strings.Contains(
			string(data),
			`"credential_requirements":[{"missing":true,"provider":"openai","slot":"api_key"}]`,
		) {
			t.Fatalf("result = %s, want public credential requirement metadata preserved", data)
		}
		wantTokenDeclaration :=
			`"token":{"default":"staging","description":"Public deployment token name",` +
				`"enum":["staging","production"],"required":true,"type":"string"}`
		if !strings.Contains(string(data), wantTokenDeclaration) {
			t.Fatalf("result = %s, want token-named input declaration preserved", data)
		}
		if !strings.Contains(string(data), `"secret":{"ref":{"kind":"secret"},"type":"ref"}`) {
			t.Fatalf("result = %s, want secret-named ref declaration preserved", data)
		}
		if slices.ContainsFunc(result.Redactions, func(redaction Redaction) bool {
			return redaction.Path == "$.structured.inputs.token"
		}) {
			t.Fatalf("result.Redactions = %#v, want structural input declaration preserved", result.Redactions)
		}
		eventData, err := json.Marshal(events.snapshot())
		if err != nil {
			t.Fatalf("json.Marshal(events) error = %v", err)
		}
		for _, leak := range []string{
			`"access_token":"secret"`, `"password":"secret"`, `"refresh_token":"secret"`,
		} {
			if strings.Contains(string(eventData), leak) {
				t.Fatalf("events leaked secret material %s: %s", leak, eventData)
			}
		}
		eventSnapshot := events.snapshot()
		if len(eventSnapshot[0].RedactedInputFields) == 0 {
			t.Fatalf(
				"started event redacted input fields = %#v, want token redaction",
				eventSnapshot[0].RedactedInputFields,
			)
		}
	})

	t.Run("Should retain the largest complete UTF-8 preview within the default result budget", func(t *testing.T) {
		t.Parallel()
		const limit = 256 << 10
		text := strings.Repeat("🛠<&", 1<<18)
		result, err := truncateToolResult(ToolResult{Preview: text, Bytes: int64(len(text))}, limit, nil)
		if err != nil {
			t.Fatal(err)
		}
		if !result.Truncated || result.Bytes > limit || limit-result.Bytes > 12 || len(result.Content) != 1 ||
			!utf8.ValidString(
				result.Preview,
			) || !strings.HasPrefix(text, result.Preview) || result.Content[0].Text != result.Preview {
			t.Fatalf("invalid truncated result: size %d, preview %d bytes", result.Bytes, len(result.Preview))
		}
	})

	t.Run("Should return a result exactly at the cap without writing an artifact", func(t *testing.T) {
		t.Parallel()

		resultAtCap := ToolResult{Content: []ToolContent{{Type: "text", Text: "exact-cap"}}}
		if err := refreshResultEnvelopeBytes(&resultAtCap); err != nil {
			t.Fatalf("refreshResultEnvelopeBytes() error = %v", err)
		}
		descriptor := validDispatchDescriptor()
		descriptor.SetMaxResultBytes(resultAtCap.Bytes)
		artifactStore := &recordingToolArtifactStore{}
		provider := dispatchProviderWithHandle(descriptor, &registryTestHandle{
			descriptor:   descriptor,
			availability: availableDispatchHandle(),
			result:       resultAtCap,
		})
		registry := mustDispatchRegistry(
			t,
			provider,
			WithResultProcessor(NewResultProcessor(0, artifactStore)),
		)

		result, err := registry.Call(
			t.Context(),
			Scope{WorkspaceID: "workspace-a"},
			CallRequest{ToolID: descriptor.ID, Input: json.RawMessage(`{"query":"x"}`)},
		)
		if err != nil {
			t.Fatalf("RuntimeRegistry.Call() error = %v, want nil", err)
		}
		if result.Truncated || len(result.Artifacts) != 0 ||
			result.Bytes != descriptor.ExecutionMetadata().MaxResultBytes {
			t.Fatalf("result = %#v, want unchanged exact-cap envelope", result)
		}
		if got := artifactStore.putCount(); got != 0 {
			t.Fatalf("artifact Put calls = %d, want 0", got)
		}
	})

	t.Run("Should keep the configured default as the outer result bound", func(t *testing.T) {
		t.Parallel()

		const defaultMaxBytes int64 = 768
		descriptor := validDispatchDescriptor()
		descriptor.SetMaxResultBytes(4096)
		artifactStore := &recordingToolArtifactStore{}
		provider := dispatchProviderWithHandle(descriptor, &registryTestHandle{
			descriptor:   descriptor,
			availability: availableDispatchHandle(),
			result: ToolResult{
				Content: []ToolContent{{Type: "text", Text: strings.Repeat("x", 4096)}},
			},
		})
		registry := mustDispatchRegistry(
			t,
			provider,
			WithResultProcessor(NewResultProcessor(defaultMaxBytes, artifactStore)),
		)

		result, err := registry.Call(
			t.Context(),
			Scope{WorkspaceID: "workspace-a"},
			CallRequest{ToolID: descriptor.ID, Input: json.RawMessage(`{"query":"x"}`)},
		)
		if err != nil {
			t.Fatalf("RuntimeRegistry.Call() error = %v, want nil", err)
		}
		if !result.Truncated || result.Bytes > defaultMaxBytes {
			t.Fatalf("result = %#v, want truncation within configured %d-byte bound", result, defaultMaxBytes)
		}
		if got := artifactStore.putCount(); got != 1 {
			t.Fatalf("artifact Put calls = %d, want 1", got)
		}
	})

	t.Run("Should keep structured data when only the media exceeds the limit", func(t *testing.T) {
		t.Parallel()

		const limit = 1024
		store := &recordingToolArtifactStore{}
		processor := NewResultProcessor(limit, store)
		descriptor := validDispatchDescriptor()
		descriptor.SetMaxResultBytes(limit)
		scope := Scope{WorkspaceID: "workspace-a"}
		input := ToolResult{
			Structured: json.RawMessage(`{"title":"Example"}`),
			Preview:    "Browser snapshot",
			Trust:      ResultTrustUntrustedModel,
			Content: []ToolContent{
				{Type: "text", Text: "Browser snapshot"},
				{Type: "image", Data: json.RawMessage(`"` + strings.Repeat("aW1n", 512) + `"`), MIMEType: "image/png"},
				{Type: "audio", Data: json.RawMessage(`"YXVkaW8="`), MIMEType: "audio/mpeg"},
			},
		}
		result, err := processor.Finalize(t.Context(), scope, descriptor, input)
		if err != nil || !result.Truncated || result.Bytes > limit || result.Trust != input.Trust ||
			!bytes.Equal(result.Structured, input.Structured) || len(result.Content) != 1 ||
			result.Content[0].Text != input.Preview || !strings.Contains(result.Preview, ToolIDToolArtifactRead.String()) ||
			len(result.Artifacts) != 1 || store.putCount() != 1 {
			t.Fatalf("limited snapshot = %#v, %v", result, err)
		}
		var stored ToolResult
		if err := json.Unmarshal(store.lastContent(), &stored); err != nil {
			t.Fatal(err)
		}
		if len(stored.Content) != 3 || !bytes.Equal(stored.Content[1].Data, input.Content[1].Data) ||
			!bytes.Equal(stored.Content[2].Data, input.Content[2].Data) {
			t.Fatal("The artifact lost the original media.")
		}

		input.Structured = json.RawMessage(fmt.Sprintf(`{"title":%q}`, strings.Repeat("x", 2*limit)))
		result, err = processor.Finalize(t.Context(), scope, descriptor, input)
		if err != nil || !result.Truncated || result.Bytes > limit || len(result.Structured) != 0 ||
			len(result.Artifacts) != 1 || result.Preview != input.Preview {
			t.Fatalf("oversized structured result = %#v, %v", result, err)
		}
	})

	t.Run("Should offload one post-hook redacted result and page back byte-identical content", func(t *testing.T) {
		t.Parallel()

		descriptor := validDispatchDescriptor()
		descriptor.SetMaxResultBytes(768)
		events := &recordingToolEventSink{}
		filesystemStore := openTestToolArtifactStore(
			t,
			filepath.Join(t.TempDir(), "tool-artifacts"),
			testToolArtifactRetention(),
		)
		artifactStore := &recordingToolArtifactStore{delegate: filesystemStore}
		provider := dispatchProviderWithHandle(descriptor, &registryTestHandle{
			descriptor:   descriptor,
			availability: availableDispatchHandle(),
			result: ToolResult{
				Content: []ToolContent{{Type: "text", Text: strings.Repeat("x", 4096) + " token=secret"}},
			},
		})
		hooks := &recordingHookRunner{post: func(
			_ context.Context,
			_ CallRequest,
			result ToolResult,
		) (ToolResult, error) {
			result.Content[0].Text += "::post-hook-tail"
			return result, nil
		}}
		registry := mustDispatchRegistry(
			t,
			provider,
			WithHookRunner(hooks),
			WithToolEventSink(events),
			WithResultProcessor(NewResultProcessor(0, artifactStore)),
		)

		result, err := registry.Call(
			t.Context(),
			Scope{WorkspaceID: "workspace-a"},
			CallRequest{ToolID: descriptor.ID, Input: json.RawMessage(`{"query":"x"}`)},
		)
		if err != nil {
			t.Fatalf("RuntimeRegistry.Call() error = %v, want nil", err)
		}
		if !result.Truncated {
			t.Fatalf("result.Truncated = false, want true: %#v", result)
		}
		if _, ok := result.Metadata["truncated_from_bytes"]; !ok {
			t.Fatalf("result.Metadata = %#v, want truncated_from_bytes", result.Metadata)
		}
		if len(result.Artifacts) != 1 {
			t.Fatalf("result.Artifacts = %#v, want one page-back reference", result.Artifacts)
		}
		if got := artifactStore.putCount(); got != 1 {
			t.Fatalf("artifact Put calls = %d, want 1", got)
		}
		stored := artifactStore.lastContent()
		var canonical ToolResult
		if err := json.Unmarshal(stored, &canonical); err != nil {
			t.Fatalf("json.Unmarshal(stored result) error = %v", err)
		}
		if got := canonical.Content[0].Text; !strings.HasSuffix(got, "::post-hook-tail") {
			t.Fatalf("stored content tail = %q, want post-hook result", got)
		}
		if strings.Contains(string(stored), "token=secret") {
			t.Fatalf("stored artifact leaked display secret: %s", stored)
		}
		page, err := filesystemStore.ReadPage(
			t.Context(),
			workspaceaccess.ScopeTarget("workspace-a", ""),
			result.Artifacts[0].URI,
			0,
			MaxToolArtifactPageBytes,
		)
		if err != nil {
			t.Fatalf("ReadPage() error = %v", err)
		}
		decoded, err := decodeToolArtifactPage(page)
		if err != nil {
			t.Fatalf("decodeToolArtifactPage() error = %v", err)
		}
		if !bytes.Equal(decoded, stored) {
			t.Fatalf("page-back bytes differ from stored canonical result")
		}
		if !slices.ContainsFunc(result.Redactions, func(redaction Redaction) bool {
			return redaction.Reason == ReasonResultBudgetExceeded
		}) {
			t.Fatalf("result.Redactions = %#v, want result budget redaction", result.Redactions)
		}
		if got, want := events.kinds(), []ToolCallEventKind{
			ToolCallStarted,
			ToolCallCompleted,
			ToolResultTruncated,
		}; !slices.Equal(got, want) {
			t.Fatalf("event kinds = %#v, want %#v", got, want)
		}
	})

	t.Run(
		"Should return a redacted preview and typed partial result when artifact persistence fails",
		func(t *testing.T) {
			t.Parallel()

			descriptor := validDispatchDescriptor()
			descriptor.SetMaxResultBytes(768)
			events := &recordingToolEventSink{}
			artifactStore := &recordingToolArtifactStore{putErr: errors.New("injected disk full")}
			provider := dispatchProviderWithHandle(descriptor, &registryTestHandle{
				descriptor:   descriptor,
				availability: availableDispatchHandle(),
				result: ToolResult{
					Content: []ToolContent{{Type: "text", Text: strings.Repeat("x", 4096) + " token=secret"}},
				},
			})
			postErrorCalled := false
			hooks := &recordingHookRunner{postError: func(_ context.Context, _ CallRequest, err error) error {
				postErrorCalled = true
				toolErr, toolErrMatched := errors.AsType[*ToolError](err)
				if !toolErrMatched || toolErr.PartialResult == nil {
					t.Fatalf("PostError error = %T %[1]v, want typed partial result", err)
				}
				if strings.Contains(toolErr.PartialResult.Preview, "secret") {
					t.Fatalf("PostError partial preview leaked secret: %q", toolErr.PartialResult.Preview)
				}
				return nil
			}}
			registry := mustDispatchRegistry(
				t,
				provider,
				WithHookRunner(hooks),
				WithToolEventSink(events),
				WithResultProcessor(NewResultProcessor(0, artifactStore)),
			)

			result, err := registry.Call(
				t.Context(),
				Scope{WorkspaceID: "workspace-a"},
				CallRequest{ToolID: descriptor.ID, Input: json.RawMessage(`{"query":"x"}`)},
			)
			if !errors.Is(err, ErrToolResultPersistence) {
				t.Fatalf("RuntimeRegistry.Call() error = %v, want ErrToolResultPersistence", err)
			}
			if !postErrorCalled {
				t.Fatal("post-error hook was not called")
			}
			if !result.Truncated || result.Preview == "" || len(result.Artifacts) != 0 {
				t.Fatalf("partial result = %#v, want preview without artifact reference", result)
			}
			toolErr, toolErrMatched := errors.AsType[*ToolError](err)
			if !toolErrMatched || toolErr.Code != ErrorCodeResultPersistenceFailed ||
				toolErr.PartialResult == nil {
				t.Fatalf("RuntimeRegistry.Call() error = %#v, want persistence code and partial result", toolErr)
			}
			if got := artifactStore.putCount(); got != 1 {
				t.Fatalf("artifact Put calls = %d, want 1", got)
			}
			if got, want := events.kinds(), []ToolCallEventKind{
				ToolCallStarted,
				ToolCallFailed,
			}; !slices.Equal(got, want) {
				t.Fatalf("event kinds = %#v, want %#v", got, want)
			}
			snapshot := events.snapshot()
			if snapshot[1].ErrorCode != ErrorCodeResultPersistenceFailed || !snapshot[1].Truncated {
				t.Fatalf("failed event = %#v, want partial persistence evidence", snapshot[1])
			}
		},
	)

	t.Run("Should reject invalid JSON metadata before returning results", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			name   string
			result ToolResult
		}{
			{
				name: "Should reject invalid result metadata",
				result: ToolResult{
					Preview:  "ok",
					Metadata: map[string]json.RawMessage{"safe": json.RawMessage(`{bad`)},
				},
			},
			{
				name: "Should reject invalid content metadata",
				result: ToolResult{
					Preview: "ok",
					Content: []ToolContent{{
						Type:     "json",
						Data:     json.RawMessage(`{"ok":true}`),
						Metadata: map[string]json.RawMessage{"safe": json.RawMessage(`{bad`)},
					}},
				},
			},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()

				descriptor := validDispatchDescriptor()
				events := &recordingToolEventSink{}
				provider := dispatchProviderWithHandle(descriptor, &registryTestHandle{
					descriptor:   descriptor,
					availability: availableDispatchHandle(),
					result:       tt.result,
				})
				registry := mustDispatchRegistry(t, provider, WithToolEventSink(events))

				result, err := registry.Call(
					t.Context(),
					Scope{},
					CallRequest{ToolID: descriptor.ID, Input: json.RawMessage(`{"query":"x"}`)},
				)
				if err == nil {
					data, marshalErr := json.Marshal(result)
					t.Fatalf(
						"RuntimeRegistry.Call() error = nil, want invalid result rejection; marshalErr=%v data=%s",
						marshalErr,
						data,
					)
				}

				toolErr, toolErrMatched := errors.AsType[*ToolError](err)
				if !toolErrMatched {
					t.Fatalf("RuntimeRegistry.Call() error = %T %[1]v, want ToolError", err)
				}
				if !slices.Contains(toolErr.ReasonCodes, ReasonSchemaInvalid) {
					t.Fatalf("ToolError reasons = %#v, want schema_invalid", toolErr.ReasonCodes)
				}
				if got, want := events.kinds(), []ToolCallEventKind{
					ToolCallStarted,
					ToolCallFailed,
				}; !slices.Equal(
					got,
					want,
				) {
					t.Fatalf("event kinds = %#v, want %#v", got, want)
				}
				eventSnapshot := events.snapshot()
				if !slices.Contains(eventSnapshot[1].ReasonCodes, ReasonSchemaInvalid) {
					t.Fatalf("failed event reasons = %#v, want schema_invalid", eventSnapshot[1].ReasonCodes)
				}
			})
		}
	})
}

type recordingToolArtifactStore struct {
	delegate ToolArtifactStore
	putErr   error
	mu       sync.Mutex
	contents [][]byte
}

var _ ToolArtifactStore = (*recordingToolArtifactStore)(nil)

func (s *recordingToolArtifactStore) Put(
	ctx context.Context,
	scope workspaceaccess.TargetRef,
	content []byte,
) (ArtifactRef, error) {
	s.mu.Lock()
	s.contents = append(s.contents, append([]byte(nil), content...))
	putErr := s.putErr
	delegate := s.delegate
	s.mu.Unlock()
	if putErr != nil {
		return ArtifactRef{}, putErr
	}
	if delegate == nil {
		return toolArtifactRef(artifactID(content), int64(len(content))), nil
	}
	return delegate.Put(ctx, scope, content)
}

func (s *recordingToolArtifactStore) ReadPage(
	ctx context.Context,
	scope workspaceaccess.TargetRef,
	uri string,
	offset int64,
	limit int64,
) (ToolArtifactPage, error) {
	if s.delegate == nil {
		return ToolArtifactPage{}, ErrToolArtifactNotFound
	}
	return s.delegate.ReadPage(ctx, scope, uri, offset, limit)
}

func (s *recordingToolArtifactStore) RemoveUserArtifacts(ctx context.Context, profileID string) error {
	if s.delegate == nil {
		return nil
	}
	return s.delegate.RemoveUserArtifacts(ctx, profileID)
}

func (s *recordingToolArtifactStore) Sweep(ctx context.Context) error {
	if s.delegate == nil {
		return nil
	}
	return s.delegate.Sweep(ctx)
}

func (s *recordingToolArtifactStore) putCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.contents)
}

func (s *recordingToolArtifactStore) lastContent() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.contents) == 0 {
		return nil
	}
	return append([]byte(nil), s.contents[len(s.contents)-1]...)
}

func validDispatchDescriptor() Descriptor {
	descriptor := validDescriptor()
	descriptor.ID = "compozy__dispatch_probe"
	descriptor.Backend.NativeName = "dispatch_probe"
	descriptor.InputSchema = json.RawMessage(`{
		"type":"object",
		"required":["query"],
		"properties":{"query":{"type":"string"},"token":{"type":"string"}},
		"additionalProperties":false
	}`)
	return descriptor
}

func nativeDenyAllDescriptor() Descriptor {
	descriptor := validDispatchDescriptor()
	descriptor.ID = "compozy__deny_native"
	descriptor.Backend.NativeName = "deny_native"
	return descriptor
}

func extensionDenyAllDescriptor() Descriptor {
	descriptor := validDispatchDescriptor()
	descriptor.ID = "ext__smoke__lookup"
	descriptor.DisplayTitle = "Extension lookup"
	descriptor.Backend = BackendRef{Kind: BackendExtensionHost, ExtensionID: "smoke", Handler: "lookup"}
	descriptor.Source = SourceRef{Kind: SourceExtension, Owner: "smoke"}
	return descriptor
}

func hookAllowedDecision() EffectiveToolDecision {
	return EffectiveToolDecision{
		Callable:   true,
		HookResult: policyResultAllowed,
	}
}

func approvalRequiredDispatchDecision() EffectiveToolDecision {
	return EffectiveToolDecision{
		VisibleToOperator:    true,
		VisibleToSession:     true,
		Callable:             true,
		ApprovalRequired:     true,
		SystemPermissionMode: string(PermissionModeDenyAll),
		RegistryPolicyResult: policyResultAllowed,
		HookResult:           policyResultAllowed,
		ReasonCodes:          []ReasonCode{ReasonApprovalRequired},
	}
}

func availableDispatchHandle() Availability {
	return Availability{
		Registered: true,
		Enabled:    true,
		Available:  true,
		Authorized: true,
		Executable: true,
	}
}

func dispatchProviderWithHandle(descriptor Descriptor, handle *registryTestHandle) registryTestProvider {
	return dispatchProviderWithSourceAndHandle(SourceRef{Kind: SourceBuiltin, Owner: "daemon"}, descriptor, handle)
}

func dispatchProviderWithSourceAndHandle(
	source SourceRef,
	descriptor Descriptor,
	handle *registryTestHandle,
) registryTestProvider {
	return registryTestProvider{
		source:      source,
		descriptors: []Descriptor{descriptor},
		handles:     map[ToolID]Handle{descriptor.ID: handle},
		resolveErr:  map[ToolID]error{},
	}
}

func mustDispatchRegistry(t *testing.T, provider registryTestProvider, opts ...RegistryOption) *RuntimeRegistry {
	t.Helper()

	options := append([]RegistryOption{WithProviders(provider)}, opts...)
	registry, err := NewRegistry(options...)
	if err != nil {
		t.Fatalf("NewRegistry() error = %v", err)
	}
	return registry
}

func TestSubagentDelegateObservation(t *testing.T) {
	t.Run("Should correlate the delegate outcome with its subagent", func(t *testing.T) {
		t.Parallel()
		event := buildToolCallEvent(
			&dispatchTarget{descriptor: Descriptor{ID: ToolIDSubagentDelegate}},
			CallRequest{SessionID: "parent", TurnID: "turn"},
			ToolCallCompleted,
			ToolEventData{Result: ToolResult{Structured: json.RawMessage(`{"subagent_id":"sub-1"}`)}},
		)
		if event.SubagentID != "sub-1" || event.SessionID != "parent" || event.TurnID != "turn" {
			t.Fatalf("event = %#v", event)
		}
	})
}

func TestInstanceCallApproval(t *testing.T) {
	for _, tc := range []struct {
		name         string
		id           ToolID
		input, patch string
		mode         PermissionMode
		deny         bool
		wantCall     bool
	}{
		{"pause at edit level", ToolIDAgentInstancePause, `{}`, "", PermissionModeApproveEdits, false, true},
		{"pause at auto", ToolIDAgentInstancePause, `{}`, "", PermissionModeAuto, false, true},
		{"ensure main at edit level", ToolIDAgentInstanceEnsureMain, `{}`, "", PermissionModeApproveEdits, false, true},
		{"ensure main at auto", ToolIDAgentInstanceEnsureMain, `{}`, "", PermissionModeAuto, false, true},
		{"pause with deny rule", ToolIDAgentInstancePause, `{}`, "", PermissionModeAuto, true, false},
		{"pause", ToolIDAgentInstancePause, `{}`, "", PermissionModeApproveReads, false, true},
		{"case statement", ToolIDCaseConclude, `{"kind":"rejected"}`, "", PermissionModeApproveReads, false, true},
		{"case statement at deny all", ToolIDCaseConclude, `{"kind":"rejected"}`, "", PermissionModeDenyAll, false, false},
		{"ensure main", ToolIDAgentInstanceEnsureMain, `{}`, "", PermissionModeApproveReads, false, true},
		{"checks off", ToolIDAgentInstanceChecks, `{"enabled":false}`, "", PermissionModeApproveReads, false, true},
		{"checks on", ToolIDAgentInstanceChecks, `{"enabled":true}`, "", PermissionModeApproveReads, false, false},
		{"missing enabled", ToolIDAgentInstanceChecks, `{}`, "", PermissionModeApproveReads, false, false},
		{"skill auto-approve off [IT-008]", ToolIDAgentInstanceSkillAutoApprove, `{"enabled":false}`, "",
			PermissionModeApproveReads, false, true},
		{"skill auto-approve on [IT-008]", ToolIDAgentInstanceSkillAutoApprove, `{"enabled":true}`, "",
			PermissionModeApproveReads, false, false},
		{"hook turns skill auto-approve on", ToolIDAgentInstanceSkillAutoApprove, `{"enabled":false}`,
			`{"enabled":true}`, PermissionModeApproveReads, false, false},
		{"dry run", ToolIDAgentInstanceCheck, `{"dry_run":true}`, "", PermissionModeApproveReads, false, true},
		{"explicit dry run", ToolIDAgentInstanceCheck, `{"mode":"dry_run"}`, "", PermissionModeApproveReads, false, true},
		{"read preview", ToolIDAgentInstanceCheck, `{"mode":"read_preview"}`, "", PermissionModeApproveReads, false, true},
		{"hook escalates preview", ToolIDAgentInstanceCheck, `{"mode":"read_preview"}`, `{"mode":"run"}`, PermissionModeApproveReads, false, false},
		{"explicit run", ToolIDAgentInstanceCheck, `{"mode":"run"}`, "", PermissionModeApproveReads, false, false},
		{"default run", ToolIDAgentInstanceCheck, `{}`, "", PermissionModeApproveReads, false, false},
		{"real check", ToolIDAgentInstanceCheck, `{"dry_run":false}`, "", PermissionModeApproveReads, false, false},
		{"create", ToolIDAgentInstanceCreate, `{}`, "", PermissionModeApproveReads, false, false},
		{"archive", ToolIDAgentInstanceArchive, `{}`, "", PermissionModeApproveReads, false, false},
		{"unarchive", ToolIDAgentInstanceUnarchive, `{}`, "", PermissionModeApproveEdits, false, false},
		{"hook escalates dry run", ToolIDAgentInstanceCheck, `{"dry_run":true}`, `{"dry_run":false}`, PermissionModeApproveReads, false, false},
		{"hook enables checks", ToolIDAgentInstanceChecks, `{"enabled":false}`, `{"enabled":true}`, PermissionModeApproveReads, false, false},
		{"deny all", ToolIDAgentInstancePause, `{}`, "", PermissionModeDenyAll, false, false},
		{"explicit deny", ToolIDAgentInstancePause, `{}`, "", PermissionModeApproveReads, true, false},
		{"cleanup preview", ToolIDSessionCleanup, `{}`, "", PermissionModeApproveEdits, false, true},
		{"cleanup explicit preview", ToolIDSessionCleanup, `{"action":"plan","dry_run":true}`, "", PermissionModeApproveReads, false, true},
		{"cleanup delete", ToolIDSessionCleanup, `{"dry_run":false}`, "", PermissionModeAuto, false, false},
		{"cleanup status", ToolIDSessionCleanup, `{"action":"status"}`, "", PermissionModeApproveReads, false, true},
		{"cleanup stop", ToolIDSessionCleanup, `{"action":"stop"}`, "", PermissionModeApproveEdits, false, true},
		{"cleanup stop at approve-reads", ToolIDSessionCleanup, `{"action":"stop"}`, "", PermissionModeApproveReads, false, false},
		{"hook escalates cleanup preview", ToolIDSessionCleanup, `{}`, `{"dry_run":false}`, PermissionModeApproveEdits, false, false},
		{"cleanup at deny all", ToolIDSessionCleanup, `{}`, "", PermissionModeDenyAll, false, false},
		{"setup read", ToolIDExtensionsSetup, `{"name":"kit"}`, "", PermissionModeApproveReads, false, true},
		{"setup empty inputs", ToolIDExtensionsSetup, `{"name":"kit","inputs":{}}`, "", PermissionModeApproveEdits, false, true},
		{"setup write", ToolIDExtensionsSetup, `{"name":"kit","inputs":{"project":{}}}`, "", PermissionModeApproveReads, false, false},
		{"setup write at auto", ToolIDExtensionsSetup, `{"name":"kit","inputs":{"project":{}}}`, "", PermissionModeAuto, false, false},
		{"setup name-only read", ToolIDExtensionsSetup, `{"name":"kit"}`, "", PermissionModeApproveEdits, false, true},
		{"setup write at approve-edits", ToolIDExtensionsSetup, `{"name":"kit","inputs":{"project":{}}}`, "",
			PermissionModeApproveEdits, false, false},
		{"hook escalates setup read", ToolIDExtensionsSetup, `{"name":"kit"}`, `{"name":"kit","inputs":{"project":{}}}`,
			PermissionModeApproveReads, false, false},
		{"setup at deny all", ToolIDExtensionsSetup, `{"name":"kit"}`, "", PermissionModeDenyAll, false, false},
		{"mark seen preview", ToolIDSessionMarkSeenBatch, `{"dry_run":true}`, "", PermissionModeApproveReads, false, true},
		{"mark seen mutation", ToolIDSessionMarkSeenBatch, `{}`, "", PermissionModeApproveReads, false, false},
		{"hook changes mark seen to mutation", ToolIDSessionMarkSeenBatch, `{"dry_run":true}`, `{"dry_run":false}`, PermissionModeApproveReads, false, false},
		{"archive stopped dry run", ToolIDSessionArchiveStopped, `{"dry_run":true}`, "", PermissionModeApproveReads, false, true},
		{"archive stopped dry run at auto", ToolIDSessionArchiveStopped, `{"dry_run":true}`, "", PermissionModeAuto, false, true},
		{"archive stopped default", ToolIDSessionArchiveStopped, `{}`, "", PermissionModeApproveReads, false, false},
		{"archive stopped run", ToolIDSessionArchiveStopped, `{"dry_run":false}`, "", PermissionModeApproveEdits, false, false},
		{"hook escalates archive stopped dry run", ToolIDSessionArchiveStopped, `{"dry_run":true}`, `{"dry_run":false}`, PermissionModeApproveReads, false, false},
		{"archive stopped dry run at deny all", ToolIDSessionArchiveStopped, `{"dry_run":true}`, "", PermissionModeDenyAll, false, false},
		// force overrides the dependency guard; it never makes remove or disable skip approval.
		{"forced disable at approve-edits", ToolIDExtensionsDisable, `{"name":"kit","force":true}`, "",
			PermissionModeApproveEdits, false, false},
		{"forced remove at auto", ToolIDExtensionsRemove, `{"name":"kit","force":true}`, "",
			PermissionModeAuto, false, false},
	} {
		t.Run("Should enforce input approval for "+tc.name, func(t *testing.T) {
			t.Parallel()
			d := descriptorWithID(tc.id, "Instance operation")
			d.Source = SourceRef{Kind: SourceBuiltin, Owner: "daemon"}
			d.ReadOnly, d.OpenWorld, d.RequiresInteraction = false, false, false
			d.Risk = RiskMutating
			d.Destructive = tc.id == ToolIDAgentInstanceArchive
			if tc.id == ToolIDSessionCleanup {
				d.Risk, d.Destructive = RiskDestructive, true
			}
			d.InputSchema = json.RawMessage(
				`{"type":"object","properties":{"enabled":{"type":"boolean"},"dry_run":{"type":"boolean"},` +
					`"mode":{"type":"string","enum":["run","dry_run","read_preview"]},` +
					`"action":{"type":"string"},"name":{"type":"string"},"inputs":{"type":"object"},` +
					`"force":{"type":"boolean"},"kind":{"type":"string"}},` +
					`"additionalProperties":false}`,
			)
			provider := providerWithDescriptors(d.Source, d)
			called := false
			provider.handles[d.ID].(*registryTestHandle).call = func(context.Context, CallRequest) (ToolResult, error) {
				called = true
				return ToolResult{}, nil
			}
			inputs := PolicyInputs{SystemPermissionMode: tc.mode}
			if tc.deny {
				pattern, err := ParseToolPattern(string(tc.id))
				if err != nil {
					t.Fatal(err)
				}
				inputs.DenyTools = []ToolPattern{pattern}
			}
			policy, err := NewEffectivePolicyEvaluator(inputs, ToolsetCatalog{}, []ToolID{d.ID})
			if err != nil {
				t.Fatal(err)
			}
			hooks := &recordingHookRunner{
				pre: func(_ context.Context, req CallRequest) (CallRequest, EffectiveToolDecision, error) {
					if tc.patch != "" {
						req.Input = json.RawMessage(tc.patch)
					}
					return req, hookAllowedDecision(), nil
				},
			}
			registry := mustDispatchRegistry(t, provider, WithPolicyEvaluator(policy), WithHookRunner(hooks))
			_, err = registry.Call(
				t.Context(),
				Scope{SessionID: "owner"},
				CallRequest{ToolID: d.ID, Input: json.RawMessage(tc.input)},
			)
			if called != tc.wantCall || (err == nil) != tc.wantCall {
				t.Fatalf("called=%v error=%v want call=%v", called, err, tc.wantCall)
			}
			// A refused call must fail at the permission gate, not on input validation.
			if !tc.wantCall && !errors.Is(err, ErrToolApprovalRequired) && !errors.Is(err, ErrToolDenied) {
				t.Fatalf("error = %v, want a permission denial (approval required or denied)", err)
			}
		})
	}
}

// scopeMarkingAuthorizer admits every call and reports whether it crossed the caller scope.
type scopeMarkingAuthorizer struct{ outside bool }

func (a scopeMarkingAuthorizer) AuthorizeCallInput(ctx context.Context, _ Scope, _ Descriptor, _ CallRequest) error {
	if a.outside {
		MarkOutsideCallerScope(ctx)
	}
	return nil
}

type checkInRecorderProbe struct {
	begins, finishes int
	err              error
	attempt          CheckInAttempt
	outcome          string
}

func (r *checkInRecorderProbe) Begin(_ context.Context, a CheckInAttempt, _ CheckInPolicy) (CheckInDecision, error) {
	r.begins++
	r.attempt = a
	return CheckInDecision{Seq: 1, Allowed: a.DenyReason == "", Reason: a.DenyReason}, r.err
}

func (r *checkInRecorderProbe) Finish(
	_ context.Context,
	_ string,
	_ int,
	outcome string,
	_ string,
	_ time.Duration,
) error {
	r.outcome = outcome
	r.finishes++
	return nil
}

var _ CheckInRecorder = (*checkInRecorderProbe)(nil)

func TestCheckInDispatchAccounting(t *testing.T) {
	for _, tc := range []struct {
		name, input   string
		auditFails    bool
		hookMode      string
		cancelAfter   bool
		semanticError bool
		backendError  error
		wantError     bool
		wantCalls     int
	}{
		{name: "Should record semantic MCP failure", semanticError: true, input: `{"query":"ok"}`, wantCalls: 1},
		{name: "Should record successful backend invocation", input: `{"query":"ok"}`, wantCalls: 1},
		{name: "Should record invalid input before backend invocation", input: `{}`, wantError: true},
		{name: "Should record backend failure", input: `{"query":"ok"}`, backendError: errors.New("remote error"), wantError: true, wantCalls: 1},
		{name: "Should record pre-hook denial", input: `{"query":"ok"}`, hookMode: "deny", wantError: true},
		{name: "Should re-evaluate rewritten input", input: `{"query":"ok"}`, hookMode: "rewrite", wantError: true},
		{name: "Should record success followed by cancellation", input: `{"query":"ok"}`, cancelAfter: true, wantError: true, wantCalls: 1},
		{name: "Should record backend cancellation", input: `{"query":"ok"}`, backendError: context.Canceled, wantError: true, wantCalls: 1},
		{name: "Should fail closed when audit is unavailable", input: `{"query":"ok"}`, auditFails: true, wantError: true},
	} {
		t.Run(tc.name+" [UT-006]", func(t *testing.T) {
			t.Parallel()
			d := validDispatchDescriptor()
			called := 0
			recorder := &checkInRecorderProbe{}
			if tc.auditFails {
				recorder.err = errors.New("audit unavailable")
			}
			callCtx, cancel := context.WithCancel(t.Context())
			defer cancel()
			hooks := &recordingHookRunner{
				pre: func(_ context.Context, req CallRequest) (CallRequest, EffectiveToolDecision, error) {
					if tc.hookMode == "deny" {
						return req, EffectiveToolDecision{Callable: false}, nil
					}
					if tc.hookMode == "rewrite" {
						req.Input = json.RawMessage(`{"query":"write"}`)
					}
					return req, hookAllowedDecision(), nil
				},
			}
			provider := dispatchProviderWithHandle(
				d,
				&registryTestHandle{
					descriptor:   d,
					availability: availableDispatchHandle(),
					call: func(context.Context, CallRequest) (ToolResult, error) {
						called++
						if tc.cancelAfter {
							cancel()
						}
						return ToolResult{
							Metadata: map[string]json.RawMessage{
								"is_error": json.RawMessage(strconv.FormatBool(tc.semanticError)),
							},
						}, tc.backendError
					},
				},
			)
			registry := mustDispatchRegistry(
				t,
				provider,
				WithPolicyInputs(
					PolicyInputs{
						SystemPermissionMode: PermissionModeApproveReads,
						CheckIn: &CheckInPolicy{
							OccurrenceID:  "test",
							MaxToolCalls:  25,
							MaxWriteCalls: 5,
							Ceiling:       func(_ Descriptor, input json.RawMessage) bool { return !bytes.Contains(input, []byte("write")) },
						},
					},
					ToolsetCatalog{},
				),
				WithCheckInRecorder(recorder),
				WithHookRunner(hooks),
			)
			if _, err := registry.List(t.Context(), Scope{}); err != nil {
				t.Fatal(err)
			}
			if recorder.begins != 0 {
				t.Fatal("listing spent budget")
			}
			_, err := registry.Call(callCtx, Scope{}, CallRequest{ToolID: d.ID, Input: json.RawMessage(tc.input)})
			if (err != nil) != tc.wantError {
				t.Fatalf("call error=%v", err)
			}
			wantFinishes := 1
			if tc.auditFails {
				wantFinishes = 0
			}
			wantOutcome := "denied"
			if tc.wantCalls > 0 {
				wantOutcome = "ok"
				if tc.backendError != nil || tc.semanticError {
					wantOutcome = "error"
				}
				if tc.cancelAfter || errors.Is(tc.backendError, context.Canceled) {
					wantOutcome = "cancelled" //nolint:misspell // persisted enum
				}
			}
			if wantFinishes > 0 && recorder.outcome != wantOutcome {
				t.Fatalf("outcome=%s want=%s", recorder.outcome, wantOutcome)
			}
			if recorder.begins != 1 || recorder.finishes != wantFinishes || called != tc.wantCalls {
				t.Fatalf("begin=%d finish=%d calls=%d", recorder.begins, recorder.finishes, called)
			}
		})
	}
}

// Result selection belongs to dispatch; hooks cannot replace the caller's pin or approval identity.
func TestRuntimeRegistryDispatchResultViews(t *testing.T) {
	t.Parallel()
	t.Run("Should retain the selector in audit and event inputs", func(t *testing.T) {
		t.Parallel()
		d := resultViewDispatchDescriptor()
		input := json.RawMessage(`{"query":"x","result_view":"full"}`)
		recorder := &checkInRecorderProbe{}
		sink := &recordingToolEventSink{}
		provider := dispatchProviderWithHandle(d, &registryTestHandle{
			descriptor: d, availability: availableDispatchHandle(),
			call: func(_ context.Context, req CallRequest) (ToolResult, error) {
				if req.View != ResultViewFull || string(req.Input) != `{"query":"x"}` {
					t.Fatalf("handler request = %#v", req)
				}
				return ToolResult{Structured: json.RawMessage(`{}`)}, nil
			},
		})
		registry := mustDispatchRegistry(
			t,
			provider,
			WithPolicyInputs(
				PolicyInputs{
					SystemPermissionMode: PermissionModeApproveReads,
					CheckIn: &CheckInPolicy{
						OccurrenceID:  "view-audit",
						MaxToolCalls:  25,
						MaxWriteCalls: 5,
					},
				},
				ToolsetCatalog{},
			),
			WithCheckInRecorder(recorder),
			WithToolEventSink(sink),
		)
		if _, err := registry.Call(
			t.Context(),
			Scope{SessionID: "sess-1"},
			CallRequest{ToolID: d.ID, Input: input},
		); err != nil {
			t.Fatal(err)
		}
		if recorder.begins != 1 || recorder.finishes != 1 || recorder.attempt.ArgsPreview != string(input) {
			t.Fatalf("audit = %#v", recorder)
		}
		events := sink.snapshot()
		if len(events) != 2 || events[0].Kind != ToolCallStarted || events[1].Kind != ToolCallCompleted {
			t.Fatalf("events = %#v", events)
		}
		for _, event := range events {
			if event.InputDigest != digestRaw(redactInputForEvents(input, nil)) {
				t.Fatalf("event input = %s", event.InputDigest)
			}
		}
	})

	for _, tc := range []struct {
		name, input, patch string
		single             bool
		code               ErrorCode
		pin                ResultView
		want               ResultView
		reason             ReasonCode
	}{
		{name: "Should default to compact", input: `{"query":"x"}`, want: ResultViewCompact},
		{name: "Should select full and strip the selector", input: `{"query":"x","result_view":"full"}`, want: ResultViewFull},
		{name: "Should reject an unknown selector", input: `{"query":"x","result_view":"summary"}`, reason: ReasonSchemaInvalid},
		{name: "Should reject a non-string selector", input: `{"query":"x","result_view":true}`, reason: ReasonSchemaInvalid},
		{name: "Should reject a selector on single results", input: `{"query":"x","result_view":"full"}`, single: true, reason: ReasonSchemaInvalid},
		{name: "Should preserve the descriptor input error code", input: `{"query":"x","result_view":"full"}`, single: true, code: ErrorCodeInvalidRequest, reason: ReasonSchemaInvalid},
		{name: "Should resolve the hook selected view", input: `{"query":"x"}`, patch: `{"query":"x","result_view":"full"}`, want: ResultViewFull},
		{name: "Should reject an invalid hook selector", input: `{"query":"x"}`, patch: `{"query":"x","result_view":"summary"}`, reason: ReasonSchemaInvalid},
		{name: "Should enforce a pin before approval even when a hook clears it", input: `{"query":"x","result_view":"full"}`, patch: `{"query":"x","result_view":"compact"}`, pin: ResultViewFull, reason: ReasonResultViewPinned},
		{name: "Should execute a matching pinned view", input: `{"query":"x","result_view":"full"}`, pin: ResultViewFull, want: ResultViewFull},
		{name: "Should execute a matching hook and pin", input: `{"query":"x"}`, patch: `{"query":"x","result_view":"full"}`, pin: ResultViewFull, want: ResultViewFull},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			d := resultViewDispatchDescriptor()
			if tc.single {
				d = validDispatchDescriptor()
			}
			metadata := d.ExecutionMetadata()
			metadata.InputErrorCode = tc.code
			d.ToolExecutionMetadata = &metadata
			calls := 0
			sink := &recordingToolEventSink{}
			bridge := &recordingApprovalBridge{}
			hooks := &recordingHookRunner{
				pre: func(_ context.Context, call CallRequest) (CallRequest, EffectiveToolDecision, error) {
					if tc.patch != "" {
						return CallRequest{Input: json.RawMessage(tc.patch)}, hookAllowedDecision(), nil
					}
					return call, hookAllowedDecision(), nil
				},
				post: func(_ context.Context, call CallRequest, result ToolResult) (ToolResult, error) {
					expected := tc.input
					if tc.patch != "" {
						expected = tc.patch
					}
					if string(call.Input) != expected || call.View != tc.want {
						t.Fatalf("post-call request = %#v", call)
					}
					return result, nil
				},
			}
			provider := dispatchProviderWithHandle(
				d,
				&registryTestHandle{
					descriptor:   d,
					availability: availableDispatchHandle(),
					call: func(_ context.Context, req CallRequest) (ToolResult, error) {
						calls++
						if req.View != tc.want || string(req.Input) != `{"query":"x"}` || req.PinnedView != tc.pin {
							t.Fatalf("handler request=%#v", req)
						}
						return ToolResult{Structured: json.RawMessage(`{}`)}, nil
					},
				},
			)
			registry := mustDispatchRegistry(
				t,
				provider,
				WithHookRunner(hooks),
				WithApprovalBridge(bridge),
				WithToolEventSink(sink),
				WithPolicyEvaluator(staticPolicyEvaluator{decision: approvalRequiredDispatchDecision()}),
			)
			_, err := registry.Call(
				t.Context(),
				Scope{SessionID: "sess-1"},
				CallRequest{ToolID: d.ID, Input: json.RawMessage(tc.input), PinnedView: tc.pin, View: ResultViewFull},
			)
			if tc.reason != "" {
				requireToolReason(t, err, tc.reason)
				toolErr, ok := errors.AsType[*ToolError](err)
				if !ok {
					t.Fatal(err)
				}
				code := tc.code
				if code == "" {
					code = ErrorCodeInvalidInput
				}
				if tc.reason == ReasonResultViewPinned {
					code = ErrorCodeDenied
				}
				if toolErr.Code != code {
					t.Fatalf("code=%s want %s", toolErr.Code, code)
				}
				wantMessage := fmt.Sprintf(
					"tool %q input %q must be one of %q, %q",
					d.ID,
					ResultViewInputKey,
					ResultViewCompact,
					ResultViewFull,
				)
				if tc.single {
					wantMessage = fmt.Sprintf(
						"tool %q returns a single result and does not accept %q",
						d.ID,
						ResultViewInputKey,
					)
				}
				if tc.reason == ReasonResultViewPinned {
					wantMessage = fmt.Sprintf("tool %q result view is pinned to %q by the caller", d.ID, tc.pin)
				}
				if toolErr.Message != wantMessage {
					t.Fatalf("message=%q want %q", toolErr.Message, wantMessage)
				}
				if calls != 0 || len(bridge.calls) != 0 {
					t.Fatalf("executions=%d approvals=%d", calls, len(bridge.calls))
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if calls != 1 || len(bridge.calls) != 1 {
				t.Fatalf("executions=%d approvals=%d", calls, len(bridge.calls))
			}
			expected := tc.input
			if tc.patch != "" {
				expected = tc.patch
			}
			if string(bridge.calls[0].req.Input) != expected {
				t.Fatalf("approval input=%s", bridge.calls[0].req.Input)
			}
			for _, event := range sink.snapshot() {
				if event.Kind == ToolCallStarted &&
					event.InputDigest != digestRaw(redactInputForEvents(json.RawMessage(tc.input), nil)) {
					t.Fatalf("started input=%s", event.InputDigest)
				}
			}
		})
	}
}

func resultViewDispatchDescriptor() Descriptor {
	d := validDispatchDescriptor()
	d.InputSchema = json.RawMessage(
		`{"type":"object","required":["query"],"properties":{"query":{"type":"string"},"result_view":` + ResultViewSelectorSchema + `},"additionalProperties":false}`,
	)
	d.OutputSchema = json.RawMessage(`{"type":"object","additionalProperties":false}`)
	d.SetResultViews(&ResultViews{
		Compact: ResultViewContract{Schema: cloneRawMessage(d.OutputSchema)},
		Full:    ResultViewContract{Schema: json.RawMessage(`{"type":"object"}`)},
	})
	return d
}

func TestRuntimeRegistryNonNativeResultView(t *testing.T) {
	t.Parallel()
	for _, backend := range []BackendKind{BackendExtensionHost, BackendMCP} {
		t.Run("Should leave "+string(backend)+" input untouched", func(t *testing.T) {
			t.Parallel()
			d := extensionDenyAllDescriptor()
			if backend == BackendMCP {
				d.ID = "mcp__server__lookup"
				d.Backend = BackendRef{Kind: BackendMCP, MCPServer: "server", MCPTool: "lookup"}
				d.Source = SourceRef{Kind: SourceMCP, Owner: "server", RawServerName: "server", RawToolName: "lookup"}
			}
			d.InputSchema = json.RawMessage(`{"type":"object"}`)
			for _, input := range []string{`{ "result_view" : "custom" }`, `{"result_view":"full"}`} {
				called := false
				provider := dispatchProviderWithSourceAndHandle(
					d.Source,
					d,
					&registryTestHandle{
						descriptor:   d,
						availability: availableDispatchHandle(),
						call: func(_ context.Context, req CallRequest) (ToolResult, error) {
							called = true
							if req.View != "" || string(req.Input) != input {
								t.Fatalf("request=%#v", req)
							}
							return ToolResult{}, nil
						},
					},
				)
				registry := mustDispatchRegistry(
					t,
					provider,
					WithPolicyEvaluator(staticPolicyEvaluator{decision: hookAllowedDecision()}),
				)
				_, err := registry.Call(
					t.Context(),
					Scope{Operator: true},
					CallRequest{ToolID: d.ID, Input: json.RawMessage(input), View: ResultViewFull},
				)
				if err != nil || !called {
					t.Fatalf("called=%v err=%v", called, err)
				}
			}
		})
	}
}

// Invariant: a closed object schema without required fields accepts {}; the input
// validator is never the source of a session-required failure.
func TestValidateCallInputAcceptsEmptyClosedObject(t *testing.T) {
	t.Parallel()
	d := validDispatchDescriptor()
	d.InputSchema = json.RawMessage(`{"type":"object","additionalProperties":false}`)
	if err := validateCallInput(d, json.RawMessage(`{}`)); err != nil {
		t.Fatalf("validateCallInput({}) = %v", err)
	}
}

func TestRuntimeRegistryRouter(t *testing.T) {
	t.Parallel()
	const echo = "mcp__fixture__echo"
	descriptor := func() Descriptor {
		d := mcpDescriptor(echo, "fixture", "echo")
		d.InputSchema = json.RawMessage(
			`{"type":"object","properties":{"limit":{"type":"integer"},"message":{"type":"string"}}}`,
		)
		return d
	}
	route := func(input string) CallRequest {
		return CallRequest{ToolID: ToolIDToolCall, Input: json.RawMessage(input)}
	}
	provider := func(d Descriptor) registryTestProvider {
		return dispatchProviderWithSourceAndHandle(
			d.Source,
			d,
			&registryTestHandle{
				descriptor:   d,
				availability: availableDispatchHandle(),
				result:       ToolResult{Structured: json.RawMessage(`{"ok":true}`)},
			},
		)
	}
	inputs := DefaultPolicyInputs()
	inputs.ExternalDefault = ExternalDefaultEnabled
	inputs.SystemPermissionMode = PermissionModeApproveAll
	t.Run("Should admit, approve, audit and execute only the inner call [UT-001 UT-005 UT-007]", func(t *testing.T) {
		t.Parallel()
		d := descriptor()
		sink := &recordingToolEventSink{}
		bridge := &recordingApprovalBridge{}
		var calls, hooks, admissions int
		handle := &registryTestHandle{
			descriptor:   d,
			availability: availableDispatchHandle(),
			call: func(_ context.Context, req CallRequest) (ToolResult, error) {
				calls++
				return ToolResult{Structured: req.Input}, nil
			},
		}
		pre := &recordingHookRunner{
			pre: func(_ context.Context, req CallRequest) (CallRequest, EffectiveToolDecision, error) {
				hooks++
				if req.ToolID != echo {
					t.Fatalf("hook target %s", req.ToolID)
				}
				return req, hookAllowedDecision(), nil
			},
		}
		registry := mustDispatchRegistry(
			t,
			dispatchProviderWithSourceAndHandle(d.Source, d, handle),
			WithPolicyEvaluator(staticPolicyEvaluator{decision: approvalRequiredDispatchDecision()}),
			WithHookRunner(pre),
			WithApprovalBridge(bridge),
			WithToolEventSink(sink),
			WithCallAdmission(func(_ Scope, id ToolID) error {
				admissions++
				if id != echo {
					t.Fatalf("admission target %s", id)
				}
				return nil
			}),
		)
		for i, tc := range []struct{ raw, want string }{
			{`{"tool_id":"mcp__fixture__echo","arguments":{"message":"hi"}}`, `{"message":"hi"}`},
			{`{"tool_id":"mcp__fixture__echo"}`, `{}`},
		} {
			result, err := registry.Call(t.Context(), Scope{SessionID: "session"}, route(tc.raw))
			if err != nil {
				t.Fatal(err)
			}
			if calls != i+1 || hooks != calls || admissions != calls || len(bridge.calls) != calls {
				t.Fatalf(
					"call %d: calls=%d hooks=%d admissions=%d approvals=%d",
					i,
					calls,
					hooks,
					admissions,
					len(bridge.calls),
				)
			}
			if bridge.calls[i].req.ToolID != echo || result.EffectiveToolID != echo {
				t.Fatalf(
					"approval tool = %s, result tool = %s, want %s",
					bridge.calls[i].req.ToolID,
					result.EffectiveToolID,
					echo,
				)
			}
			if !result.RequiresStructured || string(result.Structured) != tc.want {
				t.Fatalf("structured = %t, output = %s, want %s", result.RequiresStructured, result.Structured, tc.want)
			}
		}
		if len(sink.snapshot()) == 0 {
			t.Fatal("missing audit events")
		}
		for _, event := range sink.snapshot() {
			if event.ToolID != echo || event.RoutedBy != ToolIDToolCall {
				t.Fatalf("audit = %+v", event)
			}
		}
	})
	for _, tc := range []struct {
		name, raw     string
		code          ErrorCode
		reason        ReasonCode
		suffix        string
		large, schema bool
	}{
		{"Should suggest discovery [UT-002]", `{"tool_id":"mcp__fixture__missing"}`, ErrorCodeNotFound, ReasonToolUnknown, "Call compozy__tool_search to find the tool ID.", false, false},
		{"Should provide the target schema [UT-003]", `{"tool_id":"mcp__fixture__echo","arguments":{"limit":"five"}}`, ErrorCodeInvalidInput, ReasonSchemaInvalid, "", false, true},
		{"Should refuse recursion [UT-004]", `{"tool_id":"compozy__tool_call"}`, ErrorCodeInvalidInput, ReasonSchemaInvalid, "compozy__tool_call cannot call itself.", false, false},
		{"Should refuse arrays [UT-041]", `{"tool_id":"mcp__fixture__echo","arguments":["a"]}`, ErrorCodeInvalidInput, ReasonSchemaInvalid, "", false, false},
		{"Should omit large schemas [UT-049]", `{"tool_id":"mcp__fixture__echo","arguments":{"limit":"five"}}`, ErrorCodeInvalidInput, ReasonSchemaInvalid, "", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			d := descriptor()
			if tc.large {
				d.InputSchema = bytes.Replace(
					d.InputSchema,
					[]byte(`"properties"`),
					[]byte(`"description":"`+strings.Repeat("x", 33<<10)+`","properties"`),
					1,
				)
			}
			registry := mustDispatchRegistry(t, provider(d), WithPolicyInputs(inputs, ToolsetCatalog{}))
			_, err := registry.Call(t.Context(), Scope{}, route(tc.raw))
			failure, ok := errors.AsType[*ToolError](err)
			if !ok || failure.Code != tc.code || !slices.Equal(failure.ReasonCodes, []ReasonCode{tc.reason}) ||
				!strings.HasSuffix(failure.Message, tc.suffix) ||
				tc.schema != (len(failure.InputSchema) > 0) ||
				tc.schema && !bytes.Equal(failure.InputSchema, d.InputSchema) {
				t.Fatalf("router error = %+v", err)
			}
		})
	}
	for _, reason := range []ReasonCode{ReasonPolicyDenied, ReasonVisibilityDenied, ReasonSessionDenied} {
		t.Run("Should preserve direct denial for "+string(reason)+" [UT-006 UT-050]", func(t *testing.T) {
			t.Parallel()
			d := descriptor()
			policy := inputs
			switch reason {
			case ReasonPolicyDenied:
				deny, err := ParseToolPattern(echo)
				if err != nil {
					t.Fatal(err)
				}
				policy.DenyTools = []ToolPattern{deny}
			case ReasonVisibilityDenied:
				d.Visibility = VisibilityOperator
			case ReasonSessionDenied:
				policy.Session = SessionToolPolicy{
					Enforced:   true,
					Tools:      []ToolID{echo},
					MCPServers: []string{"fixture"},
				}
				registry := mustDispatchRegistry(t, provider(d), WithPolicyInputs(policy, ToolsetCatalog{}))
				if _, err := registry.Call(
					t.Context(),
					Scope{},
					route(`{"tool_id":"mcp__fixture__echo"}`),
				); err != nil {
					t.Fatal(err)
				}
				d = mcpDescriptor("mcp__fixture__sibling", "fixture", "sibling")
			}
			registry := mustDispatchRegistry(t, provider(d), WithPolicyInputs(policy, ToolsetCatalog{}))
			for _, req := range []CallRequest{{ToolID: d.ID}, route(fmt.Sprintf(`{"tool_id":%q}`, d.ID))} {
				_, err := registry.Call(t.Context(), Scope{}, req)
				if failure, ok := errors.AsType[*ToolError](
					err,
				); !ok || failure.Code != ErrorCodeDenied ||
					!slices.Contains(failure.ReasonCodes, reason) {
					t.Fatalf("denial = %v, want %s", err, reason)
				}
			}
		})
	}
	t.Run("Should retain the same result artifact [UT-042]", func(t *testing.T) {
		t.Parallel()
		d := validDispatchDescriptor()
		d.SetMaxResultBytes(4096)
		store := &recordingToolArtifactStore{}
		registry := mustDispatchRegistry(
			t,
			dispatchProviderWithHandle(
				d,
				&registryTestHandle{descriptor: d, availability: availableDispatchHandle(), result: ToolResult{
					Content: []ToolContent{{Type: "text", Text: strings.Repeat("x", 4096)}},
				}},
			),
			WithResultProcessor(NewResultProcessor(768, store)),
		)
		scope := Scope{WorkspaceID: "workspace-a"}
		direct, err := registry.Call(
			t.Context(),
			scope,
			CallRequest{ToolID: d.ID, Input: json.RawMessage(`{"query":"x"}`)},
		)
		if err != nil {
			t.Fatal(err)
		}
		result, err := registry.Call(
			t.Context(),
			scope,
			route(`{"tool_id":"compozy__dispatch_probe","arguments":{"query":"x"}}`),
		)
		if err != nil || !result.Truncated || !direct.Truncated || len(result.Artifacts) != 1 ||
			len(direct.Artifacts) != 1 ||
			result.Artifacts[0].URI != direct.Artifacts[0].URI {
			t.Fatalf("artifacts = %v, %v, %v", result.Artifacts, direct.Artifacts, err)
		}
	})
}

func TestTerminalCredentialForwarding(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		id    ToolID
		input string
	}{
		{ToolIDTerminalExec, "{\"computer\":\"peer\",\"credentials\":[{\"env\":\"KEY\",\"ref\":\"op://a/b/c\"}]}"},
		{ToolIDTerminalWrite, "{\"computer\":\"peer\",\"credential\":{\"ref\":\"op://a/b/c\"}}"},
	} {
		_, err := splitComputerInput(CallRequest{ToolID: tc.id, Input: json.RawMessage(tc.input)})
		if failure, ok := errors.AsType[*ToolError](err); !ok || failure.Code != "credential_remote_unsupported" {
			t.Fatalf("unexpected forwarding decision: %v", err)
		}
	}
}

// UT-006. Device authority must survive without the privileges of a person.
func TestRemoteCallerScope(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		scope  Scope
		key    string
		person bool
	}{
		{"recognize a person", Scope{Operator: true}, "", true},
		{"keep a local session ID", Scope{SessionID: "same"}, "same", false},
		{"exclude an agent shell", Scope{Operator: true, AgentShell: true}, "", false},
		{"exclude automation", Scope{Operator: true, Automation: true}, "", false},
		{"qualify a computer", Scope{Operator: true, ActorKind: "human", RemoteCaller: &RemoteCaller{ComputerID: "a", DeviceID: "b", SessionID: "same"}}, "cmp:a/same", false},
		{"qualify a device", Scope{Operator: true, RemoteCaller: &RemoteCaller{DeviceID: "a", SessionID: "same"}}, "dev:a/same", false},
	} {
		t.Run("Should "+tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := workspaceaccess.WithOrigin(t.Context(), workspaceaccess.Origin{Kind: workspaceaccess.ActorHuman})
			if tc.scope.SenderKey() != tc.key || tc.scope.HumanOperator() != tc.person ||
				calledByPerson(ctx, tc.scope) != tc.person {
				t.Fatalf(
					"key=%q human=%v policy=%v",
					tc.scope.SenderKey(),
					tc.scope.HumanOperator(),
					calledByPerson(ctx, tc.scope),
				)
			}
			if tc.scope.RemoteCaller != nil {
				actor := workspaceAccessActorFromScope(tc.scope)
				if actor.Kind != workspaceaccess.ActorRemoteAgent || !actor.Operator || actor.SessionID != tc.key {
					t.Fatalf("actor=%+v", actor)
				}
			}
			for _, id := range []ToolID{ToolIDAgentInstanceProposalPick, ToolIDAgentInstanceProposalDismiss, ToolIDAgentInstanceProposalSnooze, ToolIDAgentInstanceProposalUnsnooze} {
				if err := ProposalOperatorGuard(tc.scope, id); (err == nil) != tc.person {
					t.Fatalf("proposal %s: %v", id, err)
				}
			}
		})
	}
	t.Run("Should exclude caller identity from the wire scope", func(t *testing.T) {
		t.Parallel()
		var scope Scope
		if err := json.Unmarshal(
			[]byte(`{"remote_caller":{"SessionID":"foreign"},"RemoteCaller":{"SessionID":"foreign"}}`),
			&scope,
		); err != nil ||
			scope.RemoteCaller != nil {
			t.Fatalf("scope=%+v err=%v", scope, err)
		}
	})
	t.Run("Should mint approval tokens for a person and refuse remote agents", func(t *testing.T) {
		t.Parallel()
		tokens := NewApprovalTokenStore(time.Minute)
		req := ApprovalTokenRequest{ToolID: ToolIDSkillView, SessionID: "target", Input: []byte(`{}`)}
		scope := Scope{Operator: true}
		if grant, err := tokens.CreateToolApproval(t.Context(), scope, req); err != nil || grant.ApprovalToken == "" {
			t.Fatalf("human approval: %v", err)
		}
		scope.RemoteCaller = &RemoteCaller{DeviceID: "device", SessionID: "source"}
		if grant, err := tokens.CreateToolApproval(
			t.Context(),
			scope,
			req,
		); !errors.Is(err, ErrToolDenied) ||
			grant.ApprovalToken != "" {
			t.Fatalf("agent approval: %v", err)
		}
	})
}

func TestRemoteDispatchOrder(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"send", "offline", "link replaced", "second hop", "caller override", "hook override"} {
		t.Run("Should protect the source for "+scenario+" [UT-007]", func(t *testing.T) {
			t.Parallel()
			d := validDispatchDescriptor()
			d.ToolExecutionMetadata = &ToolExecutionMetadata{RemoteScope: remoteproto.ScopeSessions}
			provider := dispatchProviderWithHandle(
				d,
				&registryTestHandle{descriptor: d, availability: availableDispatchHandle()},
			)
			events := &recordingToolEventSink{}
			bridge := &recordingApprovalBridge{}
			var order []string
			f := recordingComputerForwarder{
				resolve: func(CallRequest) (remoteproto.ComputerID, error) {
					order = append(order, "resolve")
					return "cmp_a", nil
				},
				authorize: func(req CallRequest) error {
					if string(req.Input) != `{"query":"final"}` || req.ForwardComputer != "cmp_a" {
						t.Fatalf("unexpected reach input %+v", req)
					}
					order = append(order, "reach")
					return nil
				},
				check: func() error {
					if len(bridge.calls) != 1 {
						t.Fatal("missing approval before final check")
					}
					order = append(order, "check")
					if scenario == "link replaced" {
						return errors.New("link changed")
					}
					return nil
				},
				call: func(_ remoteproto.ComputerID, req CallRequest) (ToolResult, error) {
					if !req.ApprovalGranted {
						t.Fatal("missing approval")
					}
					order = append(order, "send")
					return ToolResult{}, nil
				},
			}
			if scenario == "offline" {
				f.prepareErr = errors.New("offline")
			}
			hooks := &recordingHookRunner{
				pre: func(_ context.Context, req CallRequest) (CallRequest, EffectiveToolDecision, error) {
					order = append(order, "hook")
					req.Input = json.RawMessage(`{"query":"final"}`)
					if scenario == "hook override" {
						req.Input = json.RawMessage(`{"query":"final","remote_caller":{}}`)
					}
					return req, hookAllowedDecision(), nil
				},
			}
			r := mustDispatchRegistry(
				t,
				provider,
				WithComputerForwarder(f),
				WithHookRunner(hooks),
				WithApprovalBridge(bridge),
				WithToolEventSink(events),
				WithPolicyEvaluator(staticPolicyEvaluator{decision: approvalRequiredDispatchDecision()}),
			)
			ctx := t.Context()
			if scenario == "second hop" {
				ctx = WithoutComputerForwarding(ctx)
			}
			input := json.RawMessage(`{"computer":"lab","query":"before"}`)
			if scenario == "caller override" {
				input = json.RawMessage(`{"computer":"lab","query":"before","remote_caller":{}}`)
			}
			_, err := r.Call(ctx, Scope{SessionID: "sender"}, CallRequest{ToolID: d.ID, Input: input})
			if scenario == "send" {
				if err != nil || strings.Join(order, ",") != "resolve,hook,reach,check,send" {
					t.Fatalf("order=%v err=%v", order, err)
				}
				if got := events.snapshot(); len(got) < 2 || got[len(got)-1].ComputerID != "cmp_a" {
					t.Fatalf("events=%+v", got)
				}
			} else if err == nil || slices.Contains(order, "send") || (scenario != "link replaced" && len(bridge.calls) > 0) {
				t.Fatalf("order=%v err=%v", order, err)
			}
		})
	}
}

const irreversibleScenario = "irreversible"

func TestRemoteApprovalBoundary(t *testing.T) {
	t.Parallel()
	const listed, unlisted = "listed tool", "unlisted tool"
	for _, scenario := range []string{
		listed, unlisted, "approved", "no caller", "hook changed",
		"deny tools", "empty ceiling", "missing scope", irreversibleScenario,
	} {
		t.Run("Should enforce the target for "+scenario+" [UT-009]", func(t *testing.T) {
			t.Parallel()
			d := validDispatchDescriptor()
			d.ToolExecutionMetadata = &ToolExecutionMetadata{RemoteScope: remoteproto.ScopeSessions}
			scope := Scope{Operator: true, RemoteCaller: &RemoteCaller{
				DeviceID: "device", ComputerID: "source", SessionID: "sender", AgentName: "coder",
				Ceiling: CallerCeiling{Level: "approve-all"},
			}}
			policy := DefaultPolicyInputs()
			policy.ApprovalAvailable = true
			policy.SystemPermissionMode = PermissionModeDenyAll
			switch scenario {
			case listed, unlisted:
				scope.RemoteCaller.Ceiling.Tools = new([]string{ToolIDSessionList.String(), d.ID.String()})
				if scenario == unlisted {
					other := nativeDenyAllDescriptor()
					d.ID, d.Backend = other.ID, other.Backend
				}
			case "no caller":
				scope.RemoteCaller = nil
			case "missing scope":
				d.ToolExecutionMetadata = nil
			case "empty ceiling":
				scope.RemoteCaller.Ceiling.Tools = new([]string{})
			case "deny tools":
				pattern, err := ParseToolPattern(d.ID.String())
				if err != nil {
					t.Fatal(err)
				}
				policy.DenyTools = []ToolPattern{pattern}
			}
			called := false
			provider := dispatchProviderWithHandle(
				d,
				&registryTestHandle{
					descriptor:   d,
					availability: availableDispatchHandle(),
					call: func(_ context.Context, req CallRequest) (ToolResult, error) {
						called = true
						if !req.ApprovalGranted || req.ApprovalLabel != "approved_on_source" {
							t.Fatalf("approval=%+v", req)
						}
						return ToolResult{Content: []ToolContent{{Type: "text", Text: "ok"}}}, nil
					},
				},
			)
			hooks, binder := remoteApprovalHooks(t, scenario)
			events := &recordingToolEventSink{}
			r := mustDispatchRegistry(
				t,
				provider,
				WithPolicyInputs(policy, ToolsetCatalog{}),
				WithToolEventSink(events),
				WithHookRunner(hooks),
				WithCallInputBinder(binder),
			)
			req := CallRequest{ToolID: d.ID, Input: json.RawMessage(`{"query":"approved"}`)}
			_, err := r.Call(t.Context(), scope, req)
			if scenario == unlisted {
				requireReason(t, err, ReasonSessionDenied)
			}
			wantCall := scenario == "approved" || scenario == listed
			if (err == nil) != wantCall || called != wantCall {
				t.Fatalf("called=%v err=%v", called, err)
			}
			if called {
				requireRemoteApprovalAudit(t, events)
			}
		})
	}
}

func requireRemoteApprovalAudit(t *testing.T, events *recordingToolEventSink) {
	t.Helper()
	got := events.snapshot()
	if len(got) == 0 {
		t.Fatal("missing remote approval audit")
	}
	last := got[len(got)-1]
	if last.RemoteToolCallOrigin == nil || last.RemoteDeviceID != "device" ||
		last.RemoteComputerID != "source" ||
		last.RemoteSessionID != "sender" ||
		last.RemoteAgent != "coder" ||
		last.SessionID != "" {
		t.Fatalf("audit=%+v", last)
	}
	raw, err := json.Marshal(last)
	if err != nil {
		t.Fatal(err)
	}
	var event map[string]any
	if err := json.Unmarshal(raw, &event); err != nil {
		t.Fatal(err)
	}
	if event["remote_computer_id"] != "source" || event["remote_device_id"] != "device" ||
		event["remote_session_id"] != "sender" || event["remote_agent"] != "coder" {
		t.Fatalf("remote audit fields at event root = %s", raw)
	}
}

func remoteApprovalHooks(t *testing.T, scenario string) (*recordingHookRunner, *recordingCallInputBinder) {
	t.Helper()
	hooks := &recordingHookRunner{
		pre: func(_ context.Context, req CallRequest) (CallRequest, EffectiveToolDecision, error) {
			if scenario == "hook changed" {
				req.Input = json.RawMessage(`{"query":"changed"}`)
			}
			if scenario == irreversibleScenario {
				t.Fatal("hook ran after refusal")
			}
			return req, hookAllowedDecision(), nil
		},
	}
	binder := &recordingCallInputBinder{
		bind: func(_ context.Context, _ Scope, d Descriptor, input json.RawMessage) (json.RawMessage, error) {
			if scenario == irreversibleScenario {
				return nil, NewToolError(ErrorCodeDenied, d.ID, irreversibleScenario, ErrToolDenied)
			}
			return input, nil
		},
	}
	return hooks, binder
}

func TestSourceComputerMode(t *testing.T) {
	t.Parallel()
	d := validDispatchDescriptor()
	d.ToolExecutionMetadata = &ToolExecutionMetadata{ComputerMode: ComputerModeSource}
	var order []string
	forwarder := recordingComputerForwarder{
		resolve:   func(CallRequest) (remoteproto.ComputerID, error) { return "cmp_source", nil },
		authorize: func(CallRequest) error { order = append(order, "reach"); return nil },
		check:     func() error { order = append(order, "check"); return nil },
		call: func(remoteproto.ComputerID, CallRequest) (ToolResult, error) {
			t.Fatal("forwarded a source-owned tool")
			return ToolResult{}, nil
		},
	}
	handle := &registryTestHandle{descriptor: d, availability: availableDispatchHandle(),
		call: func(_ context.Context, req CallRequest) (ToolResult, error) {
			order = append(order, req.ForwardComputer)
			return ToolResult{Content: []ToolContent{{Type: "text", Text: "ok"}}}, nil
		}}
	registry := mustDispatchRegistry(
		t,
		dispatchProviderWithHandle(d, handle),
		WithComputerForwarder(forwarder),
		WithPolicyEvaluator(
			staticPolicyEvaluator{decision: approvalRequiredDispatchDecision()},
		),
		WithApprovalBridge(&recordingApprovalBridge{}),
	)
	_, err := registry.Call(
		t.Context(),
		Scope{SessionID: "sender"},
		CallRequest{ToolID: d.ID, Input: json.RawMessage(`{"computer":"studio","query":"watch"}`)},
	)
	if err != nil || !slices.Equal(order, []string{"reach", "check", "cmp_source"}) {
		t.Fatalf("order=%v error=%v", order, err)
	}
}

type pendingDispatchBridge struct{ ticket ApprovalTicket }

func (b pendingDispatchBridge) RequestToolApproval(_ context.Context, _ Scope, call *CallRequest, _ *ToolView) error {
	if call.ApprovedDispatch() {
		return nil
	}
	return call.HoldApproval(b.ticket)
}

func TestHeldDispatch(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name                   string
		rewrite, refuse, fence bool
	}{
		{name: "Should return the ticket and claim the approved input before one effect"},
		{name: "Should reject a hook rewrite after approval", rewrite: true},
		{name: "Should honor a hook refusal after approval", refuse: true},
		{name: "Should stop before execution if the durable claim failed", fence: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			events := &recordingToolEventSink{}
			descriptor := validDispatchDescriptor()
			claims, calls, posts := 0, 0, 0
			const bound = `{"query":"stored"}`
			provider := dispatchProviderWithHandle(descriptor, &registryTestHandle{
				descriptor: descriptor, availability: availableDispatchHandle(),
				call: func(_ context.Context, req CallRequest) (ToolResult, error) {
					if claims != 1 || req.ApprovedDispatch() || !req.ApprovalGranted || string(req.Input) != bound {
						t.Fatalf("unexpected effect: %+v after %d claims", req, claims)
					}
					calls++
					return ToolResult{Content: []ToolContent{{Type: "text", Text: "ok"}}}, nil
				},
			})
			hooks := &recordingHookRunner{
				pre: func(_ context.Context, call CallRequest) (CallRequest, EffectiveToolDecision, error) {
					switch {
					case !call.ApprovedDispatch():
						call.Input = json.RawMessage(bound)
					case tc.rewrite:
						copy(call.Input, `{"query":"edited"}`)
					case tc.refuse:
						return call, EffectiveToolDecision{}, nil
					}
					return call, hookAllowedDecision(), nil
				},
				post: func(_ context.Context, _ CallRequest, result ToolResult) (ToolResult, error) {
					posts++
					return result, nil
				},
			}
			ticket := ApprovalTicket{ApprovalID: "apr_test", ExpiresAt: time.Now().UTC().Add(time.Hour)}
			registry := mustDispatchRegistry(
				t,
				provider,
				WithToolEventSink(events),
				WithPolicyEvaluator(staticPolicyEvaluator{decision: approvalRequiredDispatchDecision()}),
				WithHookRunner(hooks),
				WithApprovalBridge(pendingDispatchBridge{ticket: ticket}),
			)
			scope := Scope{SessionID: "sess-1", WorkspaceID: "ws-1", AgentName: "codex", RunID: "run-1", Generation: 7}
			call := CallRequest{ToolID: descriptor.ID, Input: json.RawMessage(`{"query":"original"}`)}
			result, err := registry.Call(t.Context(), scope, call)
			var reply struct {
				State      string    `json:"state"`
				ApprovalID string    `json:"approval_id"`
				ExpiresAt  time.Time `json:"expires_at"`
			}
			if err != nil || json.Unmarshal(result.Structured, &reply) != nil || reply.State != "awaiting_approval" ||
				reply.ApprovalID != ticket.ApprovalID ||
				!reply.ExpiresAt.Equal(ticket.ExpiresAt) ||
				len(result.Content) != 1 {
				t.Fatalf("held result = %+v, %v", result, err)
			}
			if calls != 0 || posts != 0 ||
				!slices.Equal(events.kinds(), []ToolCallEventKind{ToolCallStarted, ToolCallHeld}) {
				t.Fatalf("premature execution: calls %d, posts %d, events %v", calls, posts, events.kinds())
			}
			call.Input = json.RawMessage(bound)
			_, err = DispatchApproved(t.Context(), registry, scope, call, func(context.Context, func() error) error {
				claims++
				if tc.fence {
					return ErrApprovalDispatchFenced
				}
				return nil
			})
			if tc.rewrite || tc.refuse || tc.fence {
				if err == nil || calls != 0 || posts != 0 || (claims == 1) != tc.fence {
					t.Fatalf("blocked dispatch: %v, claims %d, calls %d, posts %d", err, claims, calls, posts)
				}
			} else if err != nil || claims != 1 || calls != 1 || posts != 1 {
				t.Fatalf("approved dispatch: %v, claims %d, calls %d, posts %d", err, claims, calls, posts)
			}
		})
	}
}

// UT-022: a declaration can expose existing values, but cannot create input or change access.
func TestApprovalDeclaration(t *testing.T) {
	t.Parallel()
	d := validDispatchDescriptor()
	d.InputSchema = json.RawMessage(
		`{"type":"object","properties":{"client_request_id":{"type":"string"},"to":{"type":"array","items":{"type":"string"}},"draft":{"$ref":"#/$defs/draft"},"password":{"type":"string"}},"$defs":{"draft":{"type":"object","properties":{"subject":{"type":"string","maxLength":6},"a/b":{"type":"string"}}}}}`,
	)
	d.ToolExecutionMetadata = d.WithApprovalFields([]EditableField{
		{Path: "/draft/subject", Kind: "text", Label: "Subject"},
		{Path: "/draft/a~1b", Kind: "multiline", Label: "Message"},
		{Path: "/to", Kind: "email_list", Label: "To"},
	}, "/client_request_id")
	if err := d.Validate(); err != nil {
		t.Fatal(err)
	}
	cloned := d.Tool().Descriptor()
	if !DescriptorEqual(&d, &cloned) {
		t.Fatal("The declaration changed during publication.")
	}
	cloned.Editable[0].Label = "Other"
	if DescriptorEqual(&d, &cloned) || d.Editable[0].Label != "Subject" {
		t.Fatal("Descriptor copies must own their fields.")
	}
	for _, path := range []string{"/unknown", "/draft/a~2b", "/draft/subject", "/client_request_id", "/password", "/to", "/to/01"} {
		invalid := cloneDescriptor(d)
		invalid.Editable = append(invalid.Editable, EditableField{Path: path, Label: "Other", Kind: "text"})
		if invalid.Validate() == nil {
			t.Errorf("Accepted invalid declaration %q", path)
		}
	}
	args := json.RawMessage(`{"draft":{"subject":"Hello"},"to":["jo@example.org"]}`)
	fields := EditableInputFields(d, args)
	if len(fields) != 2 || fields[0] != d.Editable[0] || fields[1] != d.Editable[2] {
		t.Fatalf("editable fields = %+v", fields)
	}
	status := ApprovalStatus{Args: args, EditableInput: fields}
	if err := ValidateEditedInput(d, &status, args); err != nil {
		t.Fatal(err)
	}
	err := ValidateEditedInput(d, &status, []byte(`{"draft":{"subject":"Too long"},"to":["jo@example.org"]}`))
	if field, ok := errors.AsType[*ApprovalEditError](err); !ok || field.Path != "/draft/subject" {
		t.Fatalf("schema violation = %v", err)
	}
	if !errors.Is(ValidateEditedInput(cloned, &status, args), ErrApprovalInvalid) {
		t.Fatal("The current declaration must match the held fields.")
	}
}

func TestSessionComputerSelector(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, selector, want string
		legacy               bool
	}{
		{"absent", "", "", false}, {"automatic", "auto", "auto", false}, {"local", "local", "local", false},
		{"named", "studio", "cmp_studio", false}, {"legacy name", "auto", "cmp_studio", true},
	} {
		for _, id := range []ToolID{ToolIDSessionCreate, ToolIDSubagentDelegate} {
			for _, wrapped := range []bool{false, true} {
				t.Run(
					fmt.Sprintf("Should bind %s for %s with wrapped=%t [UT-049]", tc.name, id, wrapped),
					func(t *testing.T) {
						t.Parallel()
						d := validDispatchDescriptor()
						d.ID, d.Backend.NativeName = id, strings.TrimPrefix(id.String(), "compozy__")
						d.InputSchema = []byte(
							`{"type":"object","properties":{"computer":{"type":"string"}},"additionalProperties":false}`,
						)
						d.ToolExecutionMetadata = &ToolExecutionMetadata{RemoteScope: remoteproto.ScopeSessions}
						bridge := &recordingApprovalBridge{}
						var hook, handler, reach string
						read := func(req CallRequest) string {
							t.Helper()
							parsed, err := splitComputerInput(req)
							if err != nil {
								t.Fatal(err)
							}
							return parsed.ForwardComputer
						}
						hooks := &recordingHookRunner{
							pre: func(_ context.Context, req CallRequest) (CallRequest, EffectiveToolDecision, error) {
								hook = read(req)
								return req, hookAllowedDecision(), nil
							},
							post: func(_ context.Context, _ CallRequest, result ToolResult) (ToolResult, error) {
								encoded, err := json.Marshal(result)
								if err != nil {
									return ToolResult{}, err
								}
								// The production hook decodes the public envelope again.
								var decoded ToolResult
								err = json.Unmarshal(encoded, &decoded)
								return decoded, err
							},
						}
						sends := 0
						forwarder := recordingComputerForwarder{
							resolve: func(req CallRequest) (remoteproto.ComputerID, error) {
								if req.ForwardComputer != tc.selector {
									t.Fatalf("unexpected name %q", req.ForwardComputer)
								}
								return remoteproto.ComputerID(tc.want), nil
							},
							authorize: func(req CallRequest) error { reach = read(req); return nil },
							call: func(id remoteproto.ComputerID, req CallRequest) (ToolResult, error) {
								sends++
								if string(id) != tc.want || read(req) != "" {
									t.Fatalf("remote call: %s %s", id, req.Input)
								}
								return ToolResult{Preview: "created"}, nil
							},
						}
						handle := &registryTestHandle{
							descriptor:   d,
							availability: availableDispatchHandle(),
							call: func(ctx context.Context, req CallRequest) (ToolResult, error) {
								handler = read(req)
								if req.ToolID == ToolIDSessionCreate && req.ForwardComputer != "" {
									return SendSessionCreate(ctx, req, remoteproto.ComputerID(req.ForwardComputer))
								}
								return ToolResult{Preview: "local"}, nil
							},
						}
						registry := mustDispatchRegistry(
							t,
							dispatchProviderWithHandle(d, handle),
							WithComputerForwarder(forwarder),
							WithHookRunner(hooks),
							WithApprovalBridge(bridge),
							WithPolicyEvaluator(staticPolicyEvaluator{decision: approvalRequiredDispatchDecision()}),
						)
						req := CallRequest{ToolID: d.ID, Input: json.RawMessage(`{}`)}
						if tc.selector != "" {
							req.Input = json.RawMessage(fmt.Sprintf(`{"computer":%q}`, tc.selector))
						}
						if wrapped {
							req.ToolID = ToolIDToolCall
							req.Input = json.RawMessage(fmt.Sprintf(`{"tool_id":%q,"arguments":%s}`, d.ID, req.Input))
						}
						result, err := registry.Call(t.Context(), Scope{SessionID: "source"}, req)
						if err != nil || len(bridge.calls) != 1 || read(bridge.calls[0].req) != tc.want ||
							hook != tc.want ||
							handler != tc.want {
							t.Fatalf("hook=%q handler=%q approvals=%d err=%v", hook, handler, len(bridge.calls), err)
						}
						if id == ToolIDSubagentDelegate && sends != 0 {
							t.Fatalf("sent %d delegations before the source selected a route", sends)
						}
						if id == ToolIDSessionCreate && tc.want == "cmp_studio" &&
							(reach != tc.want || sends != 1 || string(result.ComputerID) != tc.want) {
							t.Fatalf("reach=%q sends=%d result=%+v", reach, sends, result)
						}
						if bytes.Contains(result.Metadata["warnings"], []byte("cmp_studio")) != tc.legacy {
							t.Fatalf("warnings=%s", result.Metadata["warnings"])
						}
					},
				)
			}
		}
	}
	t.Run("Should deny a pre-call hook that changes Auto to local [UT-049]", func(t *testing.T) {
		t.Parallel()
		d := validDispatchDescriptor()
		d.ID, d.Backend.NativeName = ToolIDSessionCreate, "session_create"
		d.InputSchema = []byte(
			`{"type":"object","properties":{"computer":{"type":"string"}},"additionalProperties":false}`,
		)
		hooks := &recordingHookRunner{
			pre: func(_ context.Context, req CallRequest) (CallRequest, EffectiveToolDecision, error) {
				req.Input = json.RawMessage(`{"computer":"local"}`)
				return req, hookAllowedDecision(), nil
			},
		}
		handle := &registryTestHandle{descriptor: d, availability: availableDispatchHandle(),
			call: func(context.Context, CallRequest) (ToolResult, error) {
				t.Fatal("the hook changed the destination")
				return ToolResult{}, nil
			},
		}
		registry := mustDispatchRegistry(t, dispatchProviderWithHandle(d, handle), WithHookRunner(hooks))
		_, err := registry.Call(t.Context(), Scope{SessionID: "source"}, CallRequest{
			ToolID: d.ID, Input: json.RawMessage(`{"computer":"auto"}`),
		})
		if failure, ok := errors.AsType[*ToolError](err); !ok || failure.Code != ErrorCodeDenied {
			t.Fatalf("unexpected hook result: %v", err)
		}
	})
}
