package builtin

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"go/constant"
	"go/types"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/nativeapps"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	terminalpkg "github.com/compozy/compozy/internal/terminal"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/windowmanager"
	"github.com/santhosh-tekuri/jsonschema/v6"
	jsonschemakind "github.com/santhosh-tekuri/jsonschema/v6/kind"
	"golang.org/x/tools/go/packages"
)

func TestBuiltinNativeDescriptors(t *testing.T) {
	t.Parallel()

	nativeDescriptors := NativeDescriptors()
	descriptors := descriptorMap(nativeDescriptors)
	t.Run("Should advertise a transport without a result schema [UT-053]", func(t *testing.T) {
		t.Parallel()
		d := descriptors[toolspkg.ToolIDToolCall]
		if !d.OpenWorld || d.ReadOnly || d.Destructive || d.Risk != toolspkg.RiskOpenWorld ||
			d.RequiresStructuredResult() ||
			!slices.Contains(d.Toolsets, toolspkg.ToolsetIDBootstrap) ||
			!slices.Contains(d.Toolsets, toolspkg.ToolsetIDCatalog) {
			t.Fatalf("router descriptor = %+v", d)
		}
	})

	t.Run("Should advertise enums without empty strings", func(t *testing.T) {
		t.Parallel()
		for _, descriptor := range nativeDescriptors {
			assertNoEmptySchemaEnum(t, descriptor.ID, "input", descriptor.InputSchema)
			assertNoEmptySchemaEnum(t, descriptor.ID, "output", descriptor.OutputSchema)
			if views := descriptor.ResultViews(); views != nil {
				assertNoEmptySchemaEnum(t, descriptor.ID, "full output", views.Full.Schema)
			}
		}
	})

	t.Run("Should keep retired native tool IDs reserved", func(t *testing.T) {
		t.Parallel()
		for _, id := range toolspkg.RetiredMemoryToolIDs {
			if _, registered := descriptors[id]; registered {
				t.Fatalf("retired tool %s is registered", id)
			}
		}
	})

	t.Run("Should return independently owned terminal descriptors matching the catalog", func(t *testing.T) {
		t.Parallel()

		for _, expected := range nativeDescriptors {
			if !slices.Contains(expected.Toolsets, toolspkg.ToolsetIDTerminal) {
				continue
			}
			t.Run("Should preserve "+string(expected.ID), func(t *testing.T) {
				t.Parallel()

				got, ok := TerminalDescriptor(expected.ID)
				if !ok || !reflect.DeepEqual(got, expected) {
					t.Fatalf(
						"TerminalDescriptor(%q) = %#v, %v, want catalog descriptor %#v",
						expected.ID,
						got,
						ok,
						expected,
					)
				}
				got.InputSchema[0] = '['
				got.OutputSchema[0] = '['
				got.Toolsets[0] = "mutated"
				got.Tags[0] = "mutated"
				got.SearchHints[0] = "mutated"
				got.Backend.RequiresCapabilities[0] = "mutated"
				got.DisplayTitle = "mutated"
				again, ok := TerminalDescriptor(expected.ID)
				if !ok || !reflect.DeepEqual(again, expected) {
					t.Fatalf("TerminalDescriptor(%q) retained caller mutations: %#v", expected.ID, again)
				}
			})
		}
	})

	t.Run("Should decline non-terminal descriptor IDs", func(t *testing.T) {
		t.Parallel()

		for _, id := range []toolspkg.ToolID{toolspkg.ToolIDToolList, "compozy__unknown", ""} {
			if descriptor, ok := TerminalDescriptor(id); ok || !reflect.DeepEqual(descriptor, toolspkg.Descriptor{}) {
				t.Fatalf("TerminalDescriptor(%q) = %#v, %v, want no descriptor", id, descriptor, ok)
			}
		}
	})

	t.Run("Should accept ultra through every runtime input boundary", func(t *testing.T) {
		t.Parallel()
		cases := []struct {
			id    toolspkg.ToolID
			input string
		}{
			{
				toolspkg.ToolIDSessionPrompt,
				`{"session_id":"s","message_id":"m","idempotency_key":"k","message":"work","runtime":{"provider":"codex","reasoning_effort":"ultra"}}`,
			},
			{
				toolspkg.ToolIDSessionRuntimeSet,
				`{"session_id":"s","runtime":{"provider":"codex","reasoning_effort":"ultra"}}`,
			},
			{
				toolspkg.ToolIDGoalControl,
				`{"session_id":"s","operation":"set","objective":"work","runtime":{"provider":"codex","reasoning_effort":"ultra"}}`,
			},
			{
				toolspkg.ToolIDAgentCreate,
				`{"scope":"workspace","name":"coder","prompt":"work","provider":"codex","reasoning_effort":"ultra","fallback_chain":[{"provider":"codex","model":"model","reasoning_effort":"ultra"}]}`,
			},
			{
				toolspkg.ToolIDProviderModelsCurate,
				`{"provider_id":"codex","model_id":"model","default_effort":"ultra"}`,
			},
			{
				toolspkg.ToolIDLoopRun,
				`{"name":"work","config_overrides":{"runtime_rules":[{"match":{"type":"implementation"},"runtime":{"provider":"codex","reasoning":"ultra"}}]}}`,
			},
		}
		for _, tc := range cases {
			t.Run("Should accept ultra for "+string(tc.id), func(t *testing.T) {
				descriptor := descriptors[tc.id]
				schema := compileNativeSchema(t, descriptor, descriptor.InputSchema, "input")
				var input any
				if err := json.Unmarshal([]byte(tc.input), &input); err != nil {
					t.Fatal(err)
				}
				if err := schema.Validate(input); err != nil {
					t.Fatalf("%s rejects ultra: %v", tc.id, err)
				}
			})
		}
	})

	t.Run("Should accept browser monitor conditions and report browser monitors", func(t *testing.T) {
		t.Parallel()
		create := descriptors[toolspkg.ToolIDMonitorCreate]
		schema := compileNativeSchema(t, create, create.InputSchema, "input")
		for _, condition := range []string{
			`"until":"http_error","status_min":500`,
			`"until":"console_error"`,
			`"until":"url_match","pattern":"checkout"`,
			`"until":"text_match","pattern":"Success"`,
		} {
			input := `{"kind":"browser","description":"Watch checkout","tab_id":"brw_123",` + condition + `}`
			value, err := jsonschema.UnmarshalJSON(strings.NewReader(input))
			if err != nil {
				t.Fatal(err)
			}
			if err := schema.Validate(value); err != nil {
				t.Fatalf("Rejected browser condition %s: %v", condition, err)
			}
		}
		const item = `{"monitor_id":"mon-0123456789ab","session_id":"sess-1","kind":"browser",` +
			`"description":"Watch checkout","tab_id":"brw_123","until":"http_error","status_min":500,` +
			`"status":"active","created_at":"2026-01-01T00:00:00Z","deadline_at":"2026-01-01T00:30:00Z"}`
		assertNativeOutputSchemaAccepts(t, create, `{"monitor":`+item+`}`)
		assertNativeOutputSchemaAccepts(t, descriptors[toolspkg.ToolIDMonitorList], `{"monitors":[`+item+`]}`)
	})

	t.Run("Should distinguish held actions from live permission requests", func(t *testing.T) {
		t.Parallel()
		d := descriptors[toolspkg.ToolIDSessionApprove]
		schema := compileNativeSchema(t, d, d.InputSchema, "input")
		for input, valid := range map[string]bool{
			`{"request_id":"live","session_id":"child","decision":"allow-session"}`: true,
			`{"request_id":"live","session_id":"child","decision":"allow-always"}`:  true,
			`{"request_id":"live","session_id":"child","decision":"reject-always"}`: true,
			`{"session_id":"child","decision":"allow-once"}`:                        false,
			`{"approval_id":"held","decision":"allow-session"}`:                     false,
			`{"approval_id":"held"}`:                                                                   false,
			`{"approval_id":"","decision":"allow-once"}`:                                               false,
			`{"approval_id":"held","decision":"allow-once"}`:                                           true,
			`{"approval_id":"held","session_id":"child","decision":"reject-once"}`:                     true,
			`{"approval_id":"held","decision":"allow-always"}`:                                         false,
			`{"approval_id":"held","decision":"reject-always"}`:                                        false,
			`{"approval_id":"held","request_id":"live","session_id":"child","decision":"reject-once"}`: false,
			`{"approval_id":"held","request_id":"live","decision":"reject-once"}`:                      false,
			`{"request_id":"live","decision":"allow-once"}`:                                            false,
		} {
			value, err := jsonschema.UnmarshalJSON(strings.NewReader(input))
			if err != nil {
				t.Fatal(err)
			}
			if err := schema.Validate(value); (err == nil) != valid {
				t.Errorf("input %s valid=%t, error=%v", input, valid, err)
			}
		}
		assertNativeOutputSchemaAccepts(t, d, `{"approval_id":"held","decision":"allow-once","outcome":"applied"}`)
		assertNativeOutputSchemaAccepts(t, d, `{"request_id":"live","decision":"allow-session","outcome":"applied"}`)
	})

	t.Run("Should enforce the session list facet input contract", func(t *testing.T) {
		t.Parallel()
		descriptor := descriptors[toolspkg.ToolIDSessionList]
		schema := compileNativeSchema(t, descriptor, descriptor.InputSchema, "input")
		for _, tc := range []struct {
			name, input string
			matchesKind func(jsonschema.ErrorKind) bool
		}{
			{"Should accept the legacy agent selector", `{"agent":"reviewer"}`, nil},
			{"Should accept repeatable agents", `{"agents":["reviewer","coder"]}`, nil},
			{"Should reject both agent selectors", `{"agent":"","agents":["reviewer"]}`, validationErrorKindIsNot},
			{"Should accept exact and provider-wide models", `{"model":["codex/*","claude/opus","openrouter/vendor/model"]}`, nil},
			{"Should reject a bare provider", `{"model":["codex"]}`, validationErrorKindIsPattern},
			{"Should reject a partial model wildcard", `{"model":["codex/gpt-*"]}`, validationErrorKindIsPattern},
			{
				"Should reject the aggregate project match parameter",
				`{"workspace":"ws-a","workspace_match":"is_not"}`,
				validationErrorKindIsAdditionalProperties,
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				var input any
				if err := json.Unmarshal([]byte(tc.input), &input); err != nil {
					t.Fatal(err)
				}
				err := schema.Validate(input)
				if tc.matchesKind == nil {
					if err != nil {
						t.Fatalf("Validate(%s) = %v, want nil", tc.input, err)
					}
					return
				}
				validationErr, ok := errors.AsType[*jsonschema.ValidationError](err)
				if !ok || !validationErrorContainsKind(validationErr, tc.matchesKind) {
					t.Fatalf("Validate(%s) = %v, want the expected schema violation", tc.input, err)
				}
			})
		}
	})

	t.Run("Should expose exactly the MVP native tool scope", func(t *testing.T) {
		t.Parallel()

		descriptors := nativeDescriptors
		got := make(map[toolspkg.ToolID]toolspkg.Descriptor, len(descriptors))
		for _, descriptor := range descriptors {
			if err := descriptor.Validate(); err != nil {
				t.Fatalf("descriptor %q Validate() error = %v", descriptor.ID, err)
			}
			got[descriptor.ID] = descriptor
		}

		expectations := nativeDescriptorExpectations()
		if gotLen, wantLen := len(got), len(expectations); gotLen != wantLen {
			t.Fatalf("len(NativeDescriptors()) = %d, want %d", gotLen, wantLen)
		}
		for _, expectation := range expectations {
			id := expectation.id
			descriptor, ok := got[id]
			if !ok {
				t.Fatalf("descriptor %q missing from MVP native scope", id)
			}
			if descriptor.Backend.Kind != toolspkg.BackendNativeGo {
				t.Fatalf("%s backend kind = %q, want native_go", id, descriptor.Backend.Kind)
			}
			if descriptor.Backend.NativeName == "" {
				t.Fatalf("%s backend native name is empty", id)
			}
			if descriptor.Source != Source() {
				t.Fatalf("%s source = %#v, want builtin source", id, descriptor.Source)
			}
			if descriptor.Visibility != toolspkg.VisibilityModel {
				t.Fatalf("%s visibility = %q, want model", id, descriptor.Visibility)
			}
		}

		excluded := []toolspkg.ToolID{
			"compozy__skill_install",
			"compozy__skill_update",
			"compozy__skill_remove",
			"compozy__task_claim",
			"compozy__task_release",
			"compozy__task_complete",
			"compozy__task_fail",
			"compozy__task_run_start",
			"compozy__task_run_cancel",
			"compozy__mcp_auth_login",
			"compozy__mcp_auth_logout",
		}
		for _, id := range excluded {
			if _, ok := got[id]; ok {
				t.Fatalf("descriptor %q is registered but must be excluded from MVP native scope", id)
			}
		}
	})

	t.Run("Should expose provider-compatible top-level input schemas", func(t *testing.T) {
		t.Parallel()

		for _, descriptor := range nativeDescriptors {
			var schema map[string]json.RawMessage
			if err := json.Unmarshal(descriptor.InputSchema, &schema); err != nil {
				t.Fatalf("%s input schema unmarshal error = %v", descriptor.ID, err)
			}
			for _, forbidden := range []string{"oneOf", "anyOf", "allOf"} {
				if _, ok := schema[forbidden]; ok {
					t.Fatalf(
						"%s input schema has top-level %s, want provider-compatible object schema",
						descriptor.ID,
						forbidden,
					)
				}
			}
		}
	})

	t.Run("Should keep terminal open optional and require one non-empty terminal write", func(t *testing.T) {
		t.Parallel()

		var openSchema struct {
			Required []string `json:"required"`
		}
		if err := json.Unmarshal(descriptors[toolspkg.ToolIDTerminalOpen].InputSchema, &openSchema); err != nil {
			t.Fatalf("terminal_open input schema unmarshal error = %v", err)
		}
		if len(openSchema.Required) != 0 {
			t.Fatalf("terminal_open required = %v, want none", openSchema.Required)
		}

		var writeSchema struct {
			Required   []string `json:"required"`
			Properties map[string]struct {
				MinLength uint64   `json:"minLength"`
				Required  []string `json:"required"`
			} `json:"properties"`
		}
		if err := json.Unmarshal(descriptors[toolspkg.ToolIDTerminalWrite].InputSchema, &writeSchema); err != nil {
			t.Fatalf("terminal_write input schema unmarshal error = %v", err)
		}
		if !slices.Equal(writeSchema.Required, []string{"terminal_id"}) ||
			writeSchema.Properties["data"].MinLength != 1 ||
			!slices.Equal(writeSchema.Properties["credential"].Required, []string{"ref"}) {
			t.Fatalf("terminal_write schema = %+v", writeSchema)
		}
		write := descriptors[toolspkg.ToolIDTerminalWrite]
		validator := compileNativeSchema(t, write, write.InputSchema, "input")
		for input, valid := range map[string]bool{
			`{"terminal_id":"term-000000000001","data":"ls"}`:                              true,
			`{"terminal_id":"term-000000000001","credential":{"ref":"op://test/login/x"}}`: true,
			`{"terminal_id":"term-000000000001"}`:                                          false,
			`{"terminal_id":"term-000000000001","data":""}`:                                false,
		} {
			value, err := jsonschema.UnmarshalJSON(strings.NewReader(input))
			if err != nil {
				t.Fatal(err)
			}
			if err := validator.Validate(value); (err == nil) != valid {
				t.Errorf("terminal_write input %s valid = %t, want %t", input, err == nil, valid)
			}
		}
	})

	t.Run("Should accept optional cleanup outcomes and reject invalid flags in terminal exits", func(t *testing.T) {
		t.Parallel()
		for _, outcome := range []struct {
			name    string
			field   string
			stopped bool
			failed  bool
		}{
			{name: "without a background process"},
			{name: "after successful cleanup", field: "background_processes_stopped", stopped: true},
			{name: "after failed cleanup", field: "background_cleanup_failed", failed: true},
		} {
			exit := &terminalpkg.Exit{
				Cause: "exited", Code: new(0), BackgroundProcessesStopped: outcome.stopped,
				BackgroundCleanupFailed: outcome.failed,
			}
			info := contract.TerminalInfoPayloadFromDomain(
				terminalpkg.Info{Mode: terminalpkg.ModePipe, Exit: exit},
				"work",
			)
			for id, payload := range map[toolspkg.ToolID]any{
				toolspkg.ToolIDTerminalClose: map[string]any{"exit": exit},
				toolspkg.ToolIDTerminalList: map[string]any{
					"terminals": []contract.TerminalInfoPayload{info},
					"omitted":   map[string]int{"scope": 0, "state": 0, "limit": 0},
				},
				toolspkg.ToolIDTerminalExec: terminalpkg.ExecResult{
					Untrusted: true, BackgroundCleanupFailed: outcome.failed, BackgroundProcessesStopped: outcome.stopped,
				},
				toolspkg.ToolIDTerminalWait: terminalpkg.WaitResult{
					Reason: "exit", Untrusted: true, BackgroundCleanupFailed: outcome.failed, BackgroundProcessesStopped: outcome.stopped,
				},
			} {
				t.Run("Should validate "+id.String()+" "+outcome.name, func(t *testing.T) {
					t.Parallel()
					body, err := json.Marshal(payload)
					if err != nil {
						t.Fatal(err)
					}
					descriptor := descriptors[id]
					if id == toolspkg.ToolIDTerminalList {
						descriptor.OutputSchema = descriptor.ResultViews().Full.Schema
					}
					assertNativeOutputSchemaAccepts(t, descriptor, string(body))
					if outcome.field != "" {
						bad := strings.Replace(string(body), outcome.field+`":true`, outcome.field+`":"yes"`, 1)
						assertNativeOutputSchemaRejects(t, descriptor, bad, validationErrorKindIsType)
					}
				})
			}
		}
	})

	t.Run("Should limit compact terminal exits to the exit code", func(t *testing.T) {
		t.Parallel()
		descriptor := descriptors[toolspkg.ToolIDTerminalList]
		const body = `{"terminals":[{"id":"one","cwd":"/","mode":"pipe","state":"exited","exit":{"code":0}}],` +
			`"omitted":{"scope":0,"state":0,"limit":0}}`
		assertNativeOutputSchemaAccepts(t, descriptor, body)
		for _, flag := range []string{"background_processes_stopped", "background_cleanup_failed"} {
			bad := strings.Replace(body, `"code":0`, `"code":0,"`+flag+`":true`, 1)
			assertNativeOutputSchemaRejects(t, descriptor, bad, validationErrorKindIsAdditionalProperties)
		}
	})

	t.Run("Should constrain terminal read cursors to exact decimal uint64", func(t *testing.T) {
		t.Parallel()

		descriptor := descriptors[toolspkg.ToolIDTerminalRead]
		var input nativeObjectSchema
		if err := json.Unmarshal(descriptor.InputSchema, &input); err != nil {
			t.Fatalf("terminal_read input schema unmarshal error = %v", err)
		}
		var since nativeObjectSchema
		if err := json.Unmarshal(input.Properties["since_seq"], &since); err != nil {
			t.Fatalf("terminal_read since_seq schema unmarshal error = %v", err)
		}
		if since.Pattern != terminalpkg.DecimalUint64Pattern ||
			since.MaxLength != int(terminalpkg.DecimalUint64MaxLength) {
			t.Fatalf("terminal_read since_seq schema = pattern %q maxLength %d", since.Pattern, since.MaxLength)
		}
	})

	t.Run("Should describe the complete nullable Goal control output contract", func(t *testing.T) {
		t.Parallel()

		descriptor := descriptors[toolspkg.ToolIDGoalControl]
		descriptor.OutputSchema = descriptor.ResultViews().Full.Schema
		var output struct {
			Required             []string                   `json:"required"`
			AdditionalProperties bool                       `json:"additionalProperties"`
			Properties           map[string]json.RawMessage `json:"properties"`
		}
		if err := json.Unmarshal(descriptor.OutputSchema, &output); err != nil {
			t.Fatalf("Goal control output schema unmarshal error = %v", err)
		}
		if !slices.Equal(output.Required, []string{"outcome", "reason_code", "snapshot", "replaced_run_id"}) ||
			output.AdditionalProperties {
			t.Fatalf("Goal control output envelope = %#v, want closed required envelope", output)
		}
		compiled := compileNativeSchema(t, descriptor, descriptor.OutputSchema, "output")
		if err := compiled.Validate(map[string]any{
			"outcome": "status", "reason_code": nil, "replaced_run_id": nil,
			"snapshot": map[string]any{
				"run_id":            "run",
				"node_id":           "goal",
				"objective":         "wait",
				"origin_session_id": "parent",
				"bound_session_id":  "parent",
				"goal_session_id":   "linked",
				"instance_id":       "assistant",
				"worktree_id":       "wt",
				"branch":            "goal/billing",
				"link_state":        "active",
				"shared_folder":     false,
				"status":            "waiting",
				"run_status":        "running",
				"cause":             nil,
				"turns_used":        1,
				"turn_limit":        8,
				"live":              true,
				"contract_summary":  "",
				"last_verdict":      nil,
				"context": map[string]any{
					"state":       "unknown",
					"used":        nil,
					"size":        nil,
					"ratio":       nil,
					"nudge_ratio": 0.7,
					"reported_at": nil,
				},
			},
		}); err != nil {
			t.Fatalf("strict waiting Goal output = %v", err)
		}
		var snapshot struct {
			Type       []string                   `json:"type"`
			Required   []string                   `json:"required"`
			Properties map[string]json.RawMessage `json:"properties"`
		}
		if err := json.Unmarshal(output.Properties["snapshot"], &snapshot); err != nil {
			t.Fatalf("Goal control snapshot schema unmarshal error = %v", err)
		}
		if !slices.Equal(snapshot.Type, []string{"object", "null"}) ||
			!slices.Equal(snapshot.Required, []string{
				"run_id", "node_id", "objective", "origin_session_id", "bound_session_id",
				"status", "run_status", "cause", "turns_used", "turn_limit", "live",
				"contract_summary", "last_verdict", "context",
			}) {
			t.Fatalf("Goal control snapshot schema = %#v, want complete nullable snapshot", snapshot)
		}
		for _, field := range []string{"reason_code", "snapshot", "replaced_run_id"} {
			if _, ok := output.Properties[field]; !ok {
				t.Fatalf("Goal control output schema omits %q", field)
			}
		}
		for _, field := range []string{
			"run_id", "node_id", "objective", "origin_session_id", "bound_session_id", "status",
			"run_status", "cause", "turns_used", "turn_limit", "live", "contract_summary",
			"last_verdict", "context",
		} {
			if _, ok := snapshot.Properties[field]; !ok {
				t.Fatalf("Goal control snapshot schema omits %q", field)
			}
		}
	})

	t.Run("Should expose the closed Loop environment on create configure and run", func(t *testing.T) {
		t.Parallel()

		configure := decodeNativeObjectSchema(t, descriptors[toolspkg.ToolIDLoopConfigure], "config")
		assertNativeLoopEnvironmentSchema(t, toolspkg.ToolIDLoopConfigure.String(), configure.Properties["environment"])
		run := decodeNativeObjectSchema(t, descriptors[toolspkg.ToolIDLoopRun], "config_overrides")
		assertNativeLoopEnvironmentSchema(t, toolspkg.ToolIDLoopRun.String(), run.Properties["environment"])

		definition := decodeNativeObjectSchema(t, descriptors[toolspkg.ToolIDLoopCreate], "definition")
		graph := decodeRawNativeObjectSchema(
			t,
			toolspkg.ToolIDLoopCreate.String()+" graph",
			definition.Properties["graph"],
		)
		nodes := decodeRawNativeObjectSchema(t, toolspkg.ToolIDLoopCreate.String()+" nodes", graph.Properties["nodes"])
		node := decodeRawNativeObjectSchema(t, toolspkg.ToolIDLoopCreate.String()+" node", nodes.Items)
		params := decodeRawNativeObjectSchema(
			t,
			toolspkg.ToolIDLoopCreate.String()+" params",
			node.Properties["params"],
		)
		assertNativeLoopEnvironmentSchema(t, toolspkg.ToolIDLoopCreate.String(), params.Properties["environment"])
		if _, ok := params.Properties["cwd"]; ok {
			t.Fatal("compozy__loop_create params schema exposes retired cwd")
		}
	})

	t.Run("Should expose exact Loop runtime rule contracts", func(t *testing.T) {
		t.Parallel()

		configure := decodeNativeObjectSchema(t, descriptors[toolspkg.ToolIDLoopConfigure], "config")
		assertNativeLoopRuntimeRulesSchema(
			t,
			descriptors[toolspkg.ToolIDLoopConfigure],
			configure.Properties["runtime_rules"],
		)
		run := decodeNativeObjectSchema(t, descriptors[toolspkg.ToolIDLoopRun], "config_overrides")
		assertNativeLoopRuntimeRulesSchema(
			t,
			descriptors[toolspkg.ToolIDLoopRun],
			run.Properties["runtime_rules"],
		)
	})

	t.Run("Should expose closed session mutation contracts", func(t *testing.T) {
		t.Parallel()

		assertSessionCreateMutationSchema(t, descriptors[toolspkg.ToolIDSessionCreate])
		assertSessionRenameMutationSchema(t, descriptors[toolspkg.ToolIDSessionRename])
		assertSessionReparentMutationSchema(t, descriptors[toolspkg.ToolIDSessionReparent])
		t.Run("Should validate the session archive schema", func(t *testing.T) {
			t.Parallel()
			// Archive alone carries the stop-first opt-in for live sessions.
			assertSessionTargetMutationSchema(
				t,
				descriptors[toolspkg.ToolIDSessionArchive],
				[]string{"processes", "profile", "result_view", "session_id", "stop", "with_children", "workspace"},
			)
		})
		t.Run("Should validate the session unarchive schema", func(t *testing.T) {
			t.Parallel()
			assertSessionTargetMutationSchema(
				t,
				descriptors[toolspkg.ToolIDSessionUnarchive],
				[]string{"profile", "result_view", "session_id", "workspace"},
			)
		})
		assertSessionPromptMutationSchema(t, descriptors[toolspkg.ToolIDSessionPrompt])
		assertSessionClarifyAnswerSchema(t, descriptors[toolspkg.ToolIDSessionClarifyAnswer])
		assertSessionRuntimeMutationSchemas(t, descriptors)
		assertSessionInputSchemas(t, descriptors)
	})

	t.Run("Should tell agents when to omit in_reply_to AM-22", func(t *testing.T) {
		t.Parallel()
		d := descriptors[toolspkg.ToolIDSessionPrompt]
		input := decodeRawNativeObjectSchema(t, "prompt input", d.InputSchema)
		var reply struct {
			Description string `json:"description"`
		}
		if err := json.Unmarshal(input.Properties["in_reply_to"], &reply); err != nil {
			t.Fatal(err)
		}
		const instruction = "If the header has no message ID, omit in_reply_to."
		for _, description := range []string{d.Description, reply.Description} {
			if !strings.Contains(description, instruction) {
				t.Errorf("missing %q in %q", instruction, description)
			}
		}
	})

	t.Run("Should allow a display origin without reply routing in search matches", func(t *testing.T) {
		t.Parallel()
		search := descriptors[toolspkg.ToolIDSessionSearch]
		const match = `{"matches":[{"sequence":1,"turn_id":"turn","role":"user","snippet":"hello"`
		const end = `}],"truncated":false}`
		assertNativeOutputSchemaAccepts(t, search, match+end)
		assertNativeOutputSchemaAccepts(
			t,
			search,
			match+`,"origin":{"kind":"session","session_id":"peer","title_at_send":"Child"}`+end,
		)
		assertNativeOutputSchemaRejects(
			t,
			search,
			match+`,"origin":{"kind":"session","in_reply_to":"old"}`+end,
			validationErrorKindIsAdditionalProperties,
		)
	})

	t.Run("Should validate the serialized origins in input and event results", func(t *testing.T) {
		t.Parallel()
		assertPromptOriginOutputSchemas(t, descriptors)
	})

	t.Run("Should describe canonical agent name constraints on native inputs", func(t *testing.T) {
		t.Parallel()

		for _, testCase := range []struct {
			id       toolspkg.ToolID
			property string
			pattern  string
		}{
			{
				id:       toolspkg.ToolIDAgentCreate,
				property: "name",
				pattern:  compozyconfig.AgentNamePattern,
			},
			{
				id:       toolspkg.ToolIDSessionCreate,
				property: "agent",
				pattern:  compozyconfig.AgentNamePattern,
			},
			{
				id:       toolspkg.ToolIDAutomationJobsCreate,
				property: "agent_name",
				pattern:  compozyconfig.OptionalAgentNamePattern,
			},
			{
				id:       toolspkg.ToolIDAutomationTriggersCreate,
				property: "agent_name",
				pattern:  compozyconfig.OptionalAgentNamePattern,
			},
		} {
			t.Run("Should describe "+testCase.id.String()+" "+testCase.property, func(t *testing.T) {
				t.Parallel()

				var input nativeObjectSchema
				descriptor := descriptors[testCase.id]
				if err := json.Unmarshal(descriptor.InputSchema, &input); err != nil {
					t.Fatalf("%s input schema unmarshal error = %v", descriptor.ID, err)
				}
				if !slices.Contains(input.Required, testCase.property) {
					t.Fatalf(
						"%s input required = %#v, want %q retained",
						descriptor.ID,
						input.Required,
						testCase.property,
					)
				}
				assertNativeAgentNameInputSchema(
					t,
					descriptor.ID.String(),
					input.Properties[testCase.property],
					testCase.pattern,
				)
			})
		}
	})

	t.Run("Should expose typed authored agent runtime defaults", func(t *testing.T) {
		t.Parallel()

		descriptor := descriptors[toolspkg.ToolIDAgentCreate]
		var topLevel nativeObjectSchema
		if err := json.Unmarshal(descriptor.InputSchema, &topLevel); err != nil {
			t.Fatalf("%s input schema unmarshal error = %v", descriptor.ID, err)
		}
		var input nativeObjectSchema
		if err := json.Unmarshal(topLevel.Properties["acp_options"], &input); err != nil {
			t.Fatalf("%s acp_options schema unmarshal error = %v", descriptor.ID, err)
		}
		if input.Type != "array" {
			t.Fatalf("%s acp_options type = %q, want array", descriptor.ID, input.Type)
		}
		var option nativeObjectSchema
		if err := json.Unmarshal(input.Items, &option); err != nil {
			t.Fatalf("%s acp_options item schema unmarshal error = %v", descriptor.ID, err)
		}
		assertACPOptionSelectionInputSchema(t, descriptor.ID.String()+" acp_options item", option)
		var speedField nativeObjectSchema
		if err := json.Unmarshal(topLevel.Properties["speed"], &speedField); err != nil {
			t.Fatalf("%s speed schema unmarshal error = %v", descriptor.ID, err)
		}
		if speedField.Type != "string" || !slices.Equal(speedField.Enum, []string{"normal", "fast"}) {
			t.Fatalf("%s speed schema = %#v, want normal/fast string enum", descriptor.ID, speedField)
		}
		compiled := compileNativeSchema(t, descriptor, descriptor.InputSchema, "input")
		for _, testCase := range []struct {
			name    string
			payload string
			valid   bool
		}{
			{
				name: "Should accept select and boolean ACP option values",
				payload: `{"scope":"global","name":"coder","prompt":"Code.","speed":"fast",` +
					`"acp_options":[{"id":"context","value_id":"1m"},{"id":"thinking","bool_value":true}]}`,
				valid: true,
			},
			{
				name: "Should reject an ACP option without a typed value",
				payload: `{"scope":"global","name":"coder","prompt":"Code.",` +
					`"acp_options":[{"id":"thinking"}]}`,
			},
			{
				name: "Should reject an ACP option with both typed values",
				payload: `{"scope":"global","name":"coder","prompt":"Code.",` +
					`"acp_options":[{"id":"thinking","value_id":"high","bool_value":true}]}`,
			},
			{
				name:    "Should reject an unsupported speed",
				payload: `{"scope":"global","name":"coder","prompt":"Code.","speed":"turbo"}`,
			},
			{
				name: "Should accept an ordered fallback chain with a route command",
				payload: `{"scope":"global","name":"reviewer","prompt":"Review.","fallback_chain":[` +
					`{"provider":"claude","model":"opus-4-8",` +
					`"command":"CLAUDE_CONFIG_DIR=/Users/ada/.claude-work claude --acp"},` +
					`{"provider":"cursor","model":"grok-4.6","reasoning_effort":"high"}]}`,
				valid: true,
			},
			{
				name: "Should reject a fallback route without a model",
				payload: `{"scope":"global","name":"reviewer","prompt":"Review.",` +
					`"fallback_chain":[{"provider":"claude"}]}`,
			},
			{
				name: "Should reject an unknown fallback route key",
				payload: `{"scope":"global","name":"reviewer","prompt":"Review.",` +
					`"fallback_chain":[{"provider":"claude","model":"opus-4-8","comand":"claude"}]}`,
			},
		} {
			t.Run(testCase.name, func(t *testing.T) {
				t.Parallel()

				instance, err := jsonschema.UnmarshalJSON(strings.NewReader(testCase.payload))
				if err != nil {
					t.Fatalf("%s payload parse error = %v", descriptor.ID, err)
				}
				err = compiled.Validate(instance)
				if testCase.valid && err != nil {
					t.Fatalf("%s input schema rejected valid payload: %v", descriptor.ID, err)
				}
				if !testCase.valid && err == nil {
					t.Fatalf("%s input schema accepted forbidden payload", descriptor.ID)
				}
			})
		}
	})

	t.Run("Should describe recurring schedule catch up fields for automation mutations", func(t *testing.T) {
		t.Parallel()

		type schemaField struct {
			Type                 string                 `json:"type"`
			Enum                 []string               `json:"enum"`
			Minimum              *int                   `json:"minimum"`
			Properties           map[string]schemaField `json:"properties"`
			AdditionalProperties *bool                  `json:"additionalProperties"`
		}
		for _, id := range []toolspkg.ToolID{
			toolspkg.ToolIDAutomationJobsCreate,
			toolspkg.ToolIDAutomationJobsUpdate,
		} {
			var schema schemaField
			if err := json.Unmarshal(descriptors[id].InputSchema, &schema); err != nil {
				t.Fatalf("%s input schema unmarshal error = %v", id, err)
			}
			schedule := schema.Properties["schedule"]
			policy := schedule.Properties["catch_up_policy"]
			wantPolicy := []string{"skip_missed", "coalesce", "replay", "run_once_on_catchup"}
			if !slices.Equal(policy.Enum, wantPolicy) {
				t.Fatalf("%s catch_up_policy enum = %#v, want %#v", id, policy.Enum, wantPolicy)
			}
			grace := schedule.Properties["misfire_grace_seconds"]
			if grace.Minimum == nil || *grace.Minimum != 0 {
				t.Fatalf("%s misfire_grace_seconds minimum = %#v, want 0", id, grace.Minimum)
			}
			if schedule.AdditionalProperties == nil || *schedule.AdditionalProperties {
				t.Fatalf("%s schedule additionalProperties = %#v, want false", id, schedule.AdditionalProperties)
			}
		}
	})

	t.Run("Should keep provider model refresh out of the read-only list schema", func(t *testing.T) {
		t.Parallel()

		descriptor := descriptors[toolspkg.ToolIDProviderModelsList]
		var schema struct {
			Properties map[string]json.RawMessage `json:"properties"`
		}
		if err := json.Unmarshal(descriptor.InputSchema, &schema); err != nil {
			t.Fatalf("provider_models_list input schema unmarshal error = %v", err)
		}
		if _, ok := schema.Properties["refresh"]; ok {
			t.Fatalf("provider_models_list input schema exposes refresh: %s", string(descriptor.InputSchema))
		}
		if _, ok := schema.Properties["view"]; !ok {
			t.Fatalf("provider_models_list input schema omits view: %s", string(descriptor.InputSchema))
		}

		curate := descriptors[toolspkg.ToolIDProviderModelsCurate]
		var curateSchema struct {
			Required   []string                   `json:"required"`
			Properties map[string]json.RawMessage `json:"properties"`
		}
		if err := json.Unmarshal(curate.InputSchema, &curateSchema); err != nil {
			t.Fatalf("provider_models_curate input schema unmarshal error = %v", err)
		}
		if !slices.Contains(curateSchema.Required, "provider_id") ||
			!slices.Contains(curateSchema.Required, "model_id") ||
			curateSchema.Properties["default_effort"] == nil ||
			curateSchema.Properties["default_speed"] == nil {
			t.Fatalf(
				"provider_models_curate schema = %#v, want required identity, default_effort, and default_speed",
				curateSchema,
			)
		}
	})

	t.Run("Should expose agent and Vault discovery as read-only catalog tools", func(t *testing.T) {
		t.Parallel()

		for _, id := range []toolspkg.ToolID{
			toolspkg.ToolIDAgentList,
			toolspkg.ToolIDVaultList,
		} {
			descriptor, ok := descriptors[id]
			if !ok {
				t.Fatalf("descriptor %s is missing", id)
			}
			if descriptor.Risk != toolspkg.RiskRead || !descriptor.ReadOnly || descriptor.Destructive {
				t.Fatalf("descriptor %s risk = %#v, want read-only", id, descriptor)
			}
			if !slices.Contains(descriptor.Toolsets, toolspkg.ToolsetIDCatalog) {
				t.Fatalf("descriptor %s toolsets = %#v, want catalog", id, descriptor.Toolsets)
			}
		}
	})

	t.Run("Should derive descriptor presence and risk from one expectation table", func(t *testing.T) {
		t.Parallel()

		expectations := nativeDescriptorExpectations()
		if got, want := len(descriptors), len(expectations); got != want {
			t.Fatalf("descriptor count = %d, want %d", got, want)
		}
		for _, expectation := range expectations {
			descriptor, ok := descriptors[expectation.id]
			if !ok {
				t.Fatalf("descriptor %q missing from native scope", expectation.id)
			}
			requireDescriptorRisk(
				t,
				descriptor,
				expectation.risk,
				expectation.readOnly,
				expectation.destructive,
				expectation.openWorld,
			)
		}

		sessionList := descriptors[toolspkg.ToolIDSessionList]
		if !strings.Contains(string(sessionList.InputSchema), `"cursor"`) ||
			!strings.Contains(string(sessionList.InputSchema), `"include_health"`) ||
			!strings.Contains(string(sessionList.InputSchema), `"archive"`) ||
			!strings.Contains(string(sessionList.InputSchema), `"type"`) ||
			!strings.Contains(string(sessionList.InputSchema), `"last_activity"`) ||
			!strings.Contains(string(sessionList.OutputSchema), `"page"`) ||
			!strings.Contains(string(sessionList.OutputSchema), `"next_cursor"`) {
			t.Fatalf(
				"session list schemas = input %s output %s, want paged filters and continuation",
				sessionList.InputSchema,
				sessionList.OutputSchema,
			)
		}
		if strings.Contains(string(sessionList.InputSchema), `"dream"`) {
			t.Fatalf("session list input schema exposes internal dream type: %s", sessionList.InputSchema)
		}

		sessionStatus := string(descriptors[toolspkg.ToolIDSessionStatus].ResultViews().Full.Schema)
		for _, requiredRecoveryContract := range []string{
			`"recovering"`,
			`"automatic_recovery"`,
			`"generation"`,
			`"recovery"`,
			`"max_attempts"`,
		} {
			if !strings.Contains(sessionStatus, requiredRecoveryContract) {
				t.Fatalf(
					"session status output schema omits %s: %s",
					requiredRecoveryContract,
					sessionStatus,
				)
			}
		}
		sessionEvents := string(descriptors[toolspkg.ToolIDSessionEvents].OutputSchema)
		for _, eventType := range []string{
			"runtime_recovery_started",
			"runtime_recovery_succeeded",
			"runtime_recovery_exhausted",
		} {
			if !strings.Contains(sessionEvents, eventType) {
				t.Fatalf("session events output schema omits %q: %s", eventType, sessionEvents)
			}
		}

		if got, want := descriptors[toolspkg.ToolIDToolArtifactRead].ExecutionMetadata().MaxResultBytes,
			toolArtifactReadMaxResultBytes; got != want {
			t.Fatalf("tool artifact read max result bytes = %d, want %d", got, want)
		}
		publish := descriptors[toolspkg.ToolIDExtensionsPublish]
		if !publish.RequiresInteraction {
			t.Fatal("extensions_publish RequiresInteraction = false, want true")
		}
		for _, forbidden := range []string{"credential", "secret", "token"} {
			if strings.Contains(strings.ToLower(string(publish.InputSchema)), forbidden) {
				t.Fatalf("extensions_publish schema contains forbidden credential field %q", forbidden)
			}
		}
	})

	t.Run("Should accept bounded execution inputs and exact read payloads", func(t *testing.T) {
		t.Parallel()
		for _, testCase := range []struct {
			id     toolspkg.ToolID
			inputs []string
			output any
		}{
			{
				id: toolspkg.ToolIDLoopExecutions,
				inputs: []string{
					`{}`,
					`{"run_id":"run-a","node_id":"build","kind":["worker","goal_segment"],` +
						`"status":"failed","cursor":"next","limit":200}`,
				},
				output: execution.List{
					Executions: []execution.Record{{ID: "exec-a", Kind: execution.KindWorker, Status: execution.StatusCompleted}},
					Page:       execution.Page{Total: 1, Limit: 50},
				},
			},
			{
				id: toolspkg.ToolIDLoopExecutionResult,
				inputs: []string{
					`{"run_id":"run-a","execution_id":"exec-a"}`,
					`{"run_id":"run-a","execution_id":"exec-a","offset":65536,"limit":65536}`,
				},
				output: execution.ResultPage{DataBase64: "YQ==", NextOffset: 1, EOF: true, TotalBytes: 1},
			},
			{
				id: toolspkg.ToolIDLoopExecutionResult,
				inputs: []string{
					`{"run_id":"run-a","execution_id":"exec-a","encoding":"text"}`,
				},
				output: map[string]any{"text": "a", "offset": 0, "next_offset": 1, "eof": true, "total_bytes": 1},
			},
		} {
			descriptor := descriptors[testCase.id]
			if !descriptor.ReadOnly || descriptor.Risk != toolspkg.RiskRead {
				t.Fatalf("execution descriptor = %#v", descriptor)
			}
			inputSchema := compileNativeSchema(t, descriptor, descriptor.InputSchema, "input")
			for _, input := range testCase.inputs {
				value, err := jsonschema.UnmarshalJSON(strings.NewReader(input))
				if err != nil {
					t.Fatalf("decode input: %v", err)
				}
				if err := inputSchema.Validate(value); err != nil {
					t.Fatalf("%s input %s: %v", testCase.id, input, err)
				}
			}
			output, err := json.Marshal(testCase.output)
			if err != nil {
				t.Fatalf("encode read payload: %v", err)
			}
			assertNativeOutputSchemaAccepts(t, descriptor, string(output))
		}
	})
	t.Run("Should expose the closed clarification contract without approval recursion", func(t *testing.T) {
		t.Parallel()

		descriptor := descriptors[toolspkg.ToolIDClarify]
		if descriptor.RequiresInteraction {
			t.Fatal("clarify RequiresInteraction = true, want false")
		}
		var input struct {
			AdditionalProperties bool `json:"additionalProperties"`
			Properties           map[string]struct {
				Type     string `json:"type"`
				MaxItems int    `json:"maxItems"`
				Default  *bool  `json:"default"`
			} `json:"properties"`
		}
		if err := json.Unmarshal(descriptor.InputSchema, &input); err != nil {
			t.Fatalf("clarify input schema unmarshal error = %v", err)
		}
		if input.AdditionalProperties {
			t.Fatal("clarification input must reject unknown fields")
		}
		schema := compileNativeSchema(t, descriptor, descriptor.InputSchema, "input")
		assertClarifySchemaCases(t, schema, []clarifySchemaCase{
			{"Should accept a single question", `{"question":"Where?"}`, nil},
			{
				"Should accept optional questions with descriptions",
				`{"mode":"nonblocking","questions":[{"question":"When?","description":"Choose a date"}]}`,
				nil,
			},
			{"Should reject a missing question", `{}`, validationErrorKindIsNot},
			{"Should reject an empty questionnaire", `{"questions":[]}`, validationErrorKindIsMinItems},
			{
				"Should reject a single question alongside a form",
				`{"question":"A","questions":[{"question":"B"}]}`,
				validationErrorKindIsNot,
			},
			{
				"Should reject unknown item fields",
				`{"questions":[{"question":"A","extra":true}]}`,
				validationErrorKindIsAdditionalProperties,
			},
			{"Should reject unknown modes", `{"mode":"maybe","question":"A"}`, validationErrorKindIsEnum},
		})
		if got, want := input.Properties["choices"].MaxItems, toolspkg.MaxClarifyChoices; got != want {
			t.Fatalf("clarify choices maxItems = %d, want %d", got, want)
		}
		if got := input.Properties["questions"].MaxItems; got != toolspkg.MaxClarifyQuestions {
			t.Fatalf("question count = %d, want %d", got, toolspkg.MaxClarifyQuestions)
		}
		assertNativeOutputSchemaAccepts(
			t,
			descriptor,
			`{"choice":null,"choice_indices":[],"text":"","fallback":false,"answers":[{"choice":0,"choice_indices":[],"text":""},{"choice":null,"choice_indices":[],"text":"yes"}]}`,
		)
		assertNativeOutputSchemaAccepts(
			t,
			descriptor,
			`{"choice":null,"choice_indices":[],"text":"","fallback":false,"pending":true,"pending_request_id":"one"}`,
		)
		assertNativeOutputSchemaAccepts(
			t,
			descriptor,
			`{"choice":null,"choice_indices":[],"text":"","fallback":false,"canceled":true}`,
		)
		multiple := input.Properties["multiple"]
		if multiple.Type != "boolean" || multiple.Default == nil || *multiple.Default {
			t.Fatalf("clarify multiple schema = %#v, want a boolean defaulting to false", multiple)
		}
		assertNativeOutputSchemaAccepts(
			t,
			descriptor,
			`{"choice":null,"choice_indices":[0,2],"text":"","fallback":false}`,
		)
	})

	t.Run("Should accept profile-owned tool approval output contracts", func(t *testing.T) {
		t.Parallel()

		set := descriptors[toolspkg.ToolIDToolApprovalsSet]
		set.OutputSchema = set.ResultViews().Full.Schema
		list := descriptors[toolspkg.ToolIDToolApprovalsList]
		list.OutputSchema = list.ResultViews().Full.Schema
		grant := `{
			"id":"grant-1",
			"profile_id":"01JPROFILEMARKETING0000000",
			"profile_name":"marketing",
			"profile_color":"#E8572A",
			"profile_icon":"briefcase",
			"profile_archived":false,
			"workspace_id":"ws-1",
			"agent_name":"codex",
			"tool_id":"compozy__approval_probe",
			"decision":"allow",
			"created_at":"2026-08-23T12:00:00Z",
			"last_used_at":"2026-08-23T12:00:00Z"
		}`
		assertNativeOutputSchemaAccepts(
			t,
			set,
			`{"grant":`+grant+`}`,
		)
		assertNativeOutputSchemaAccepts(
			t,
			list,
			`{"grants":[`+grant+`],"total":1}`,
		)
	})

	t.Run("Should require a bounded lesson and evidence on skill proposals [UT-007]", func(t *testing.T) {
		t.Parallel()

		// Invariant: the propose schema requires the lesson and 1-20 evidence sessions and bounds confidence.
		propose := descriptors[toolspkg.ToolIDAgentSkillPropose]
		input := compileNativeSchema(t, propose, propose.InputSchema, "input")
		evidence := func(count int) string {
			ids := make([]string, count)
			for i := range ids {
				ids[i] = fmt.Sprintf(`"sess-%d"`, i)
			}
			return "[" + strings.Join(ids, ",") + "]"
		}
		payload := func(lesson, ids string) string {
			return `{"name":"release-checklist","description":"Use before tagging.","body":"Check the changelog.",` +
				`"lesson":` + lesson + `,"evidence_session_ids":` + ids + `}`
		}
		lesson := `{"cue":"Tagging","lesson":"Check the changelog.","evidence":"sess-0 failed."}`
		for _, testCase := range []struct {
			name         string
			payload      string
			valid        bool
			matchesKind  func(jsonschema.ErrorKind) bool
			expectedKind string
		}{
			{name: "Should accept 20 evidence sessions", payload: payload(lesson, evidence(20)), valid: true},
			{
				name:    "Should accept a high confidence lesson",
				payload: payload(`{"cue":"Tagging","lesson":"Check.","evidence":"Failed.","confidence":"high"}`, evidence(1)),
				valid:   true,
			},
			{
				name:         "Should reject 21 evidence sessions",
				payload:      payload(lesson, evidence(21)),
				matchesKind:  validationErrorKindIsMaxItems,
				expectedKind: "maxItems",
			},
			{
				name:         "Should reject an empty evidence list",
				payload:      payload(lesson, evidence(0)),
				matchesKind:  validationErrorKindIsMinItems,
				expectedKind: "minItems",
			},
			{
				name:         "Should reject a confidence outside the enum",
				payload:      payload(`{"cue":"Tagging","lesson":"Check.","evidence":"Failed.","confidence":"certain"}`, evidence(1)),
				matchesKind:  validationErrorKindIsEnum,
				expectedKind: "enum",
			},
			{
				name:         "Should reject a proposal without a lesson",
				payload:      `{"name":"release-checklist","description":"d","body":"b","evidence_session_ids":["sess-0"]}`,
				matchesKind:  validationErrorKindIsRequired,
				expectedKind: "required",
			},
		} {
			t.Run(testCase.name, func(t *testing.T) {
				t.Parallel()
				instance, err := jsonschema.UnmarshalJSON(strings.NewReader(testCase.payload))
				if err != nil {
					t.Fatal(err)
				}
				err = input.Validate(instance)
				if testCase.valid {
					if err != nil {
						t.Fatalf("agent_skill_propose schema rejected %s: %v", testCase.payload, err)
					}
					return
				}
				validationErr, ok := errors.AsType[*jsonschema.ValidationError](err)
				if !ok {
					t.Fatalf("agent_skill_propose validation error = %T %v, want *jsonschema.ValidationError", err, err)
				}
				if !validationErrorContainsKind(validationErr, testCase.matchesKind) {
					t.Fatalf(
						"agent_skill_propose validation cause = %#v, want %s",
						validationErr,
						testCase.expectedKind,
					)
				}
			})
		}
	})

	t.Run("Should advertise spawn worktree, inheritance, and first prompt contracts", func(t *testing.T) {
		t.Parallel()

		// Invariant: session_spawn accepts the orchestration inputs it handles and its results validate.
		spawn := descriptors[toolspkg.ToolIDSessionSpawn]
		input := compileNativeSchema(t, spawn, spawn.InputSchema, "input")
		for _, payload := range []string{
			`{"agent_name":"general","ttl_seconds":60,"inherit_permissions":true,"toolsets":["compozy__sessions"],` +
				`"new_worktree":{"name":"auth","base_ref":"main","branch":"feat/auth"},"prompt":"Do the task."}`,
			`{"agent_name":"general","ttl_seconds":60,"worktree":"wt-ready"}`,
		} {
			instance, err := jsonschema.UnmarshalJSON(strings.NewReader(payload))
			if err != nil {
				t.Fatal(err)
			}
			if err := input.Validate(instance); err != nil {
				t.Fatalf("session_spawn input schema rejected %s: %v", payload, err)
			}
		}
		conflicting, err := jsonschema.UnmarshalJSON(strings.NewReader(
			`{"agent_name":"general","ttl_seconds":60,"worktree":"wt-ready","new_worktree":{}}`,
		))
		if err != nil {
			t.Fatal(err)
		}
		if err := input.Validate(conflicting); err == nil {
			t.Fatal("session_spawn input schema accepted worktree with new_worktree")
		}
		spawn.OutputSchema = spawn.ResultViews().Full.Schema
		assertNativeOutputSchemaAccepts(t, spawn, `{
			"session_id":"sess-child","spawn_role":"worker","spawn_depth":1,"ttl_expires_at":"2026-10-21T12:00:00Z",
			"permissions":{"tools":["compozy__read"],"skills":[],"mcp_servers":[],"workspace_paths":[]},
			"worktree":{"id":"wt-1","name":"auth","branch":"feat/auth","path":"/wt/auth","base_sha":"abc","created":true},
			"prompt":{"message_id":"spawn-prompt-sess-child","status":"accepted","reply_watch_id":"rw-1","reply_watch_state":"armed"}
		}`)
		output := decodeRawNativeObjectSchema(t, "session_spawn output", spawn.OutputSchema)
		for property, payload := range map[string]reflect.Type{
			"permissions": reflect.TypeFor[contract.SpawnPermissionPolicyPayload](),
			"worktree":    reflect.TypeFor[contract.SpawnWorktreePayload](),
			"prompt":      reflect.TypeFor[contract.SpawnPromptPayload](),
		} {
			assertSchemaDeclaresPayload(t, "session_spawn output "+property, output.Properties[property], payload)
		}
	})

	t.Run("Should validate exact Loop lifecycle output schemas", func(t *testing.T) {
		t.Parallel()

		status := descriptors[toolspkg.ToolIDLoopStatus]
		status.OutputSchema = status.ResultViews().Full.Schema
		runs := descriptors[toolspkg.ToolIDLoopRuns]
		runs.OutputSchema = runs.ResultViews().Full.Schema
		var runsInput struct {
			Properties map[string]struct {
				Type        string `json:"type"`
				Description string `json:"description"`
			} `json:"properties"`
		}
		if err := json.Unmarshal(runs.InputSchema, &runsInput); err != nil {
			t.Fatalf("loop_runs input schema unmarshal error = %v", err)
		}
		inputCursor, ok := runsInput.Properties["cursor"]
		if !ok {
			t.Fatalf("loop_runs input schema = %s, want cursor property", runs.InputSchema)
		}
		if got, want := inputCursor.Type, "string"; got != want {
			t.Fatalf("loop_runs input cursor type = %q, want %q", got, want)
		}
		var runsOutput struct {
			Properties map[string]struct {
				Type        string `json:"type"`
				Description string `json:"description"`
			} `json:"properties"`
		}
		if err := json.Unmarshal(runs.OutputSchema, &runsOutput); err != nil {
			t.Fatalf("loop_runs output schema unmarshal error = %v", err)
		}
		outputCursor, ok := runsOutput.Properties["next_cursor"]
		if !ok {
			t.Fatalf("loop_runs output schema = %s, want next_cursor property", runs.OutputSchema)
		}
		if got, want := outputCursor.Type, "string"; got != want {
			t.Fatalf("loop_runs output next_cursor type = %q, want %q", got, want)
		}
		cancel := descriptors[toolspkg.ToolIDLoopCancel]
		nodes := descriptors[toolspkg.ToolIDLoopNodes]
		nodes.OutputSchema = nodes.ResultViews().Full.Schema
		requests := descriptors[toolspkg.ToolIDLoopRequests]
		requests.OutputSchema = requests.ResultViews().Full.Schema
		request := descriptors[toolspkg.ToolIDLoopRequest]
		respond := descriptors[toolspkg.ToolIDLoopRespond]
		amend := descriptors[toolspkg.ToolIDLoopNodeAmend]
		amend.OutputSchema = amend.ResultViews().Full.Schema
		diff := descriptors[toolspkg.ToolIDLoopDiff]
		rerun := descriptors[toolspkg.ToolIDLoopRerun]
		fork := descriptors[toolspkg.ToolIDLoopFork]
		fork.OutputSchema = fork.ResultViews().Full.Schema
		assertNativeOutputSchemaAccepts(t, status, `{
			"run":{"id":"run-1","completion_state":"partial","best_generation":2,"best_score":0.91},
			"materialized_contract":{"goal":"Ship weather-app","definition_of_done":"All tasks complete"},
			"effective_config":{"sources":{"reattempt_strategy":"run"}},
			"node_controls":[],
			"waits":[],
			"requests":[],
			"amendments":[],
			"generations":[{
				"generation":2,"parent_generation":1,"origin":"gate_revise",
				"route_causes":[{"node_id":"quality","item_index":0,"route":"revise","cause":"gate","at":"2026-08-02T18:00:00Z"}],
				"verdicts":[{"gate_id":"quality","outcome":"rejected","score":0.7,"route_cause_rank":0}],
				"outputs":[{
					"node_id":"draft","status":"failed","attempt":3,
					"next_attempt_at":"2026-08-02T18:00:00Z",
					"failure_class":"transient","disposition":"retry"
				}]
			}]
		}`)
		assertNativeOutputSchemaAccepts(t, runs, `{
			"runs":[{"id":"run-1","completion_state":"complete","best_generation":2,"best_score":0.91}],
			"aggregates":{"total":1,"live":0,"terminal":1,"succeeded":1,"failed":0},
			"next_cursor":"cursor-2"
		}`)
		assertNativeOutputSchemaRejects(t, runs, `{
			"runs":[{"id":"run-1","completion_state":"complete","generations":[]}],
			"aggregates":{"total":1,"live":0,"terminal":1,"succeeded":1,"failed":0}
		}`)
		assertNativeOutputSchemaRejects(t, status, `{
			"run":{},
			"generations":[]
		}`)
		assertNativeOutputSchemaRejects(t, runs, `{
			"runs":[{"best_generation":2}],
			"aggregates":{"total":1,"live":0,"terminal":1,"succeeded":1,"failed":0}
		}`)
		assertNativeOutputSchemaAccepts(t, cancel, `{
			"ok":true,
			"run_id":"run-1",
			"status":"canceled",
			"provenance":{
				"actor_kind":"cli",
				"actor_id":"operator-1",
				"reason":"operator request",
				"requested_at":"2026-08-02T18:00:00Z"
			}
		}`)
		assertNativeOutputSchemaAccepts(t, nodes, `{
			"items":[{
				"state":"waiting",
				"loop_run_id":"run-1",
				"loop_name":"review",
				"generation":2,
				"node_id":"approval",
				"item_index":0,
				"state_at":"2026-08-02T18:00:00Z",
				"wait":{"kind":"human"}
			}],
			"next_cursor":"cursor-2"
		}`)
		requestPayload := `{
			"loop_run_id":"run-1","loop_name":"review","generation":2,"node_id":"approval","item_index":0,
			"kind":"review","state":"pending","prompt":"Approve?","context":{"tag":"v1"},
			"decisions":["approve","reject"],"agents":"deny","opened_at":"2026-08-02T18:00:00Z"
		}`
		assertNativeOutputSchemaAccepts(t, request, requestPayload)
		requestsPayload := `{"items":[` + requestPayload +
			`],"aggregates":{"pending":1},"next_cursor":""}`
		assertNativeOutputSchemaAccepts(t, requests, requestsPayload)
		assertNativeOutputSchemaAccepts(t, respond, `{
			"ok":true,"run_id":"run-1","node_id":"approval","decision":"approve","state":"answered",
			"provenance":{"actor_kind":"operator","actor_id":"user-1","answered_at":"2026-08-02T18:01:00Z"}
		}`)
		assertNativeOutputSchemaAccepts(t, amend, `{
			"ok":true,"amendment":{"loop_run_id":"run-1","generation":2,"node_id":"draft","item_index":0,
			"amendment_seq":1,"amended":{"text":"fixed"},"actor_kind":"operator","actor_id":"user-1",
			"created_at":"2026-08-02T18:02:00Z"}
		}`)
		assertNativeOutputSchemaAccepts(t, diff, `{
			"kind":"generation","base":{"run_id":"run-1","generation":1,"status":"done"},
			"against":{"run_id":"run-1","generation":2,"status":"done"},
			"inputs":[{"key":"target","base":{"inline":"a"},"against":{"inline":"b"}}],
			"nodes":[{"node_id":"draft","change":"changed","base":{"hash":"a"},"against":{"hash":"b"}}]
		}`)
		assertNativeOutputSchemaAccepts(t, rerun, `{
			"run_id":"run-1","generation":3,"parent_generation":2,"rerun_nodes":["draft"],"carried":2,"replayed":false
		}`)
		assertNativeOutputSchemaAccepts(t, fork, `{
			"run":{"id":"run-2","workspace_id":"ws-1","loop_name":"review","status":"running","completion_state":"complete","generation":1},
			"replayed":false
		}`)
		if _, exists := descriptors[toolspkg.ToolID("compozy__loop_stop")]; exists {
			t.Fatal("deleted compozy__loop_stop descriptor is still registered")
		}
		for _, descriptor := range []toolspkg.Descriptor{status, runs} {
			if strings.Contains(string(descriptor.OutputSchema), "confidence") {
				t.Fatalf(
					"%s output schema contains deleted confidence field: %s",
					descriptor.ID,
					descriptor.OutputSchema,
				)
			}
		}
	})

	t.Run("Should publish closed extension inspection schemas", func(t *testing.T) {
		t.Parallel()

		inventory := descriptors[toolspkg.ToolIDExtensionsInventory]
		logs := descriptors[toolspkg.ToolIDExtensionsLogs]
		assertNativeOutputSchemaAccepts(t, logs, `{
			"stream_epoch":"epoch-a",
			"logs":[{
				"sequence":1,"timestamp":"2026-08-12T10:00:00Z","message":"ready",
				"generation_hash":"generation-a","stream_epoch":"epoch-a"
			}]
		}`)
		assertNativeOutputSchemaRejects(t, logs, `{
			"logs":[{
				"sequence":1,"timestamp":"2026-08-12T10:00:00Z","message":"ready",
				"stream_epoch":"epoch-a"
			}]
		}`)
		assertNativeOutputSchemaAccepts(t, inventory, `{
			"extension":"kit","format":"agent-plugin","enabled":true,
			"items":[{"kind":"skill","id":"review","name":"Review","live":true}]
		}`)
		assertNativeOutputSchemaRejects(t, inventory, `{
			"extension":"kit","enabled":true,
			"items":[{"kind":"skill","id":"review","name":"Review","live":true,"extra":1}]
		}`)
	})

	t.Run("Should publish native schema digests and capability roster", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			id         toolspkg.ToolID
			capability string
		}{
			{id: toolspkg.ToolIDResourcesList, capability: "resources.read"},
			{id: toolspkg.ToolIDResourcesSnapshot, capability: "resources.read"},
			{id: toolspkg.ToolIDProviderModelsCurate, capability: "providers.models.write"},
			{id: toolspkg.ToolIDTerminalExec, capability: terminalExecCapability},
			{id: toolspkg.ToolIDTerminalOpen, capability: terminalExecCapability},
			{id: toolspkg.ToolIDTerminalWrite, capability: terminalExecCapability},
			{id: toolspkg.ToolIDTerminalRead, capability: terminalObserveCapability},
			{id: toolspkg.ToolIDTerminalWait, capability: terminalObserveCapability},
			{id: toolspkg.ToolIDTerminalSignal, capability: terminalExecCapability},
			{id: toolspkg.ToolIDTerminalClose, capability: terminalExecCapability},
			{id: toolspkg.ToolIDTerminalList, capability: terminalObserveCapability},
			{id: toolspkg.ToolIDTerminalRequestInput, capability: terminalExecCapability},
		}
		for _, tc := range cases {
			descriptor, ok := descriptors[tc.id]
			if !ok {
				t.Fatalf("descriptor %q missing", tc.id)
			}
			withDigests, err := toolspkg.DescriptorWithSchemaDigests(descriptor)
			if err != nil {
				t.Fatalf("DescriptorWithSchemaDigests(%s) error = %v", tc.id, err)
			}
			if strings.TrimSpace(withDigests.InputSchemaDigest) == "" {
				t.Fatalf("%s input schema digest is empty", tc.id)
			}
			if !slices.Contains(withDigests.Backend.RequiresCapabilities, tc.capability) {
				t.Fatalf(
					"%s capabilities = %#v, want %q",
					tc.id,
					withDigests.Backend.RequiresCapabilities,
					tc.capability,
				)
			}
		}
		lifecycleIDs := []toolspkg.ToolID{
			toolspkg.ToolIDLoopCancel,
			toolspkg.ToolIDLoopNodes,
			toolspkg.ToolIDLoopNodePause,
			toolspkg.ToolIDLoopNodeResume,
			toolspkg.ToolIDLoopNodeCancel,
			toolspkg.ToolIDLoopNodeRequeue,
		}
		for _, id := range lifecycleIDs {
			descriptor, ok := descriptors[id]
			if !ok {
				t.Fatalf("descriptor %q missing", id)
			}
			withDigests, err := toolspkg.DescriptorWithSchemaDigests(descriptor)
			if err != nil {
				t.Fatalf("DescriptorWithSchemaDigests(%s) error = %v", id, err)
			}
			if strings.TrimSpace(withDigests.InputSchemaDigest) == "" ||
				strings.TrimSpace(withDigests.OutputSchemaDigest) == "" {
				t.Fatalf("%s lifecycle schema digests are incomplete", id)
			}
			if len(withDigests.Backend.RequiresCapabilities) != 0 {
				t.Fatalf(
					"%s capabilities = %#v, want no new capability gate",
					id,
					withDigests.Backend.RequiresCapabilities,
				)
			}
		}
	})

	t.Run("Should publish the closed window manager contract with risk and capability gates", func(t *testing.T) {
		t.Parallel()

		type expectation struct {
			risk        toolspkg.RiskClass
			readOnly    bool
			destructive bool
			capability  string
		}
		expectations := map[toolspkg.ToolID]expectation{
			toolspkg.ToolIDDesktopList:    {toolspkg.RiskRead, true, false, windowManagerReadCapability},
			toolspkg.ToolIDDesktopCreate:  {toolspkg.RiskMutating, false, false, windowManagerWriteCapability},
			toolspkg.ToolIDDesktopUpdate:  {toolspkg.RiskMutating, false, false, windowManagerWriteCapability},
			toolspkg.ToolIDDesktopReorder: {toolspkg.RiskMutating, false, false, windowManagerWriteCapability},
			toolspkg.ToolIDDesktopSwitch:  {toolspkg.RiskMutating, false, false, windowManagerWriteCapability},
			toolspkg.ToolIDDesktopDelete:  {toolspkg.RiskDestructive, false, true, windowManagerWriteCapability},
			toolspkg.ToolIDDesktopClients: {toolspkg.RiskRead, true, false, windowManagerReadCapability},
			toolspkg.ToolIDWindowList:     {toolspkg.RiskRead, true, false, windowManagerReadCapability},
			toolspkg.ToolIDWindowOpen:     {toolspkg.RiskMutating, false, false, windowManagerWriteCapability},
			toolspkg.ToolIDWindowNavigate: {toolspkg.RiskMutating, false, false, windowManagerWriteCapability},
			toolspkg.ToolIDWindowClose:    {toolspkg.RiskDestructive, false, true, windowManagerWriteCapability},
			toolspkg.ToolIDWindowReorder:  {toolspkg.RiskMutating, false, false, windowManagerWriteCapability},
			toolspkg.ToolIDWindowActivate: {toolspkg.RiskMutating, false, false, windowManagerWriteCapability},
			toolspkg.ToolIDWindowPin:      {toolspkg.RiskMutating, false, false, windowManagerWriteCapability},
			toolspkg.ToolIDWindowReopen:   {toolspkg.RiskMutating, false, false, windowManagerWriteCapability},
			toolspkg.ToolIDWindowFocus:    {toolspkg.RiskMutating, false, false, windowManagerWriteCapability},
			toolspkg.ToolIDWindowMove:     {toolspkg.RiskMutating, false, false, windowManagerWriteCapability},
			toolspkg.ToolIDWindowSwap:     {toolspkg.RiskMutating, false, false, windowManagerWriteCapability},
			toolspkg.ToolIDLayoutGet:      {toolspkg.RiskRead, true, false, windowManagerReadCapability},
			toolspkg.ToolIDLayoutPreview:  {toolspkg.RiskRead, true, false, windowManagerReadCapability},
			toolspkg.ToolIDLayoutArrange:  {toolspkg.RiskMutating, false, false, windowManagerWriteCapability},
			toolspkg.ToolIDLayoutResize:   {toolspkg.RiskMutating, false, false, windowManagerWriteCapability},
			toolspkg.ToolIDLayoutBalance:  {toolspkg.RiskMutating, false, false, windowManagerWriteCapability},
			toolspkg.ToolIDLayoutUndo:     {toolspkg.RiskMutating, false, false, windowManagerWriteCapability},
			toolspkg.ToolIDLayoutRedo:     {toolspkg.RiskMutating, false, false, windowManagerWriteCapability},
			toolspkg.ToolIDLayoutExport:   {toolspkg.RiskRead, true, false, windowManagerReadCapability},
			toolspkg.ToolIDLayoutValidate: {toolspkg.RiskRead, true, false, windowManagerReadCapability},
			toolspkg.ToolIDLayoutApply:    {toolspkg.RiskDestructive, false, true, windowManagerWriteCapability},
		}
		for _, id := range windowManagerExpectedToolIDs() {
			descriptor, ok := descriptors[id]
			if !ok {
				t.Fatalf("window-manager descriptor %q missing", id)
			}
			var inputSchema struct {
				AdditionalProperties *bool `json:"additionalProperties"`
			}
			if err := json.Unmarshal(descriptor.InputSchema, &inputSchema); err != nil {
				t.Fatalf("%s input schema unmarshal error = %v", id, err)
			}
			if inputSchema.AdditionalProperties == nil || *inputSchema.AdditionalProperties {
				t.Fatalf(
					"%s input schema additionalProperties = %#v, want explicit false",
					id,
					inputSchema.AdditionalProperties,
				)
			}
			want, ok := expectations[id]
			if !ok {
				t.Fatalf("window-manager descriptor %q has no independent contract expectation", id)
			}
			requireDescriptorRisk(t, descriptor, want.risk, want.readOnly, want.destructive, false)
			if !slices.Equal(descriptor.Backend.RequiresCapabilities, []string{want.capability}) {
				t.Fatalf(
					"%s capabilities = %#v, want [%q]",
					id,
					descriptor.Backend.RequiresCapabilities,
					want.capability,
				)
			}
			if !bytes.Contains(descriptor.OutputSchema, []byte(`"revision"`)) {
				t.Fatalf("%s output schema omits revision: %s", id, descriptor.OutputSchema)
			}
		}

		assertWindowManagerMoveSchema(t, descriptors[toolspkg.ToolIDWindowMove].InputSchema)
		assertWindowManagerPreviewSchema(t, descriptors[toolspkg.ToolIDLayoutPreview].InputSchema)
		assertWindowManagerResultSchemas(
			t,
			descriptors[toolspkg.ToolIDDesktopCreate].OutputSchema,
			descriptors[toolspkg.ToolIDLayoutPreview].ResultViews().Full.Schema,
		)
		assertWindowManagerLayoutDocumentSchemas(
			t,
			descriptors[toolspkg.ToolIDLayoutValidate].InputSchema,
			descriptors[toolspkg.ToolIDLayoutApply].InputSchema,
		)
	})

	t.Run("Should return cloned descriptors", func(t *testing.T) {
		t.Parallel()

		first := NativeDescriptors()
		first[0].ID = "compozy__mutated"
		first[0].InputSchema[0] = '['

		second := NativeDescriptors()
		if second[0].ID == "compozy__mutated" {
			t.Fatal("NativeDescriptors() reused descriptor slice")
		}
		if len(second[0].InputSchema) == 0 || second[0].InputSchema[0] == '[' {
			t.Fatal("NativeDescriptors() reused input schema bytes")
		}
	})
}

func assertACPOptionSelectionInputSchema(t *testing.T, owner string, schema nativeObjectSchema) {
	t.Helper()

	if len(schema.OneOf) != 2 {
		t.Fatalf("%s oneOf branches = %d, want 2", owner, len(schema.OneOf))
	}
	wantValueFields := [][]string{{"id", "value_id"}, {"bool_value", "id"}}
	for index, rawBranch := range schema.OneOf {
		var branch nativeObjectSchema
		if err := json.Unmarshal(rawBranch, &branch); err != nil {
			t.Fatalf("%s oneOf[%d] schema unmarshal error = %v", owner, index, err)
		}
		assertClosedObjectSchema(t, fmt.Sprintf("%s oneOf[%d]", owner, index), branch, wantValueFields[index])
		if !slices.Contains(branch.Required, "id") || len(branch.Required) != 2 {
			t.Fatalf("%s oneOf[%d] required = %#v, want id plus one typed value", owner, index, branch.Required)
		}
		var idField nativeObjectSchema
		if err := json.Unmarshal(branch.Properties["id"], &idField); err != nil {
			t.Fatalf("%s oneOf[%d].id schema unmarshal error = %v", owner, index, err)
		}
		if idField.Type != "string" || idField.MinLength != 1 {
			t.Fatalf("%s oneOf[%d].id schema = %#v, want non-empty string", owner, index, idField)
		}
	}
	var selectBranch nativeObjectSchema
	if err := json.Unmarshal(schema.OneOf[0], &selectBranch); err != nil {
		t.Fatalf("%s select branch unmarshal error = %v", owner, err)
	}
	var valueField nativeObjectSchema
	if err := json.Unmarshal(selectBranch.Properties["value_id"], &valueField); err != nil {
		t.Fatalf("%s value_id schema unmarshal error = %v", owner, err)
	}
	if valueField.Type != "string" || valueField.MinLength != 1 {
		t.Fatalf("%s value_id schema = %#v, want non-empty string", owner, valueField)
	}
	var booleanBranch nativeObjectSchema
	if err := json.Unmarshal(schema.OneOf[1], &booleanBranch); err != nil {
		t.Fatalf("%s boolean branch unmarshal error = %v", owner, err)
	}
	var boolField nativeObjectSchema
	if err := json.Unmarshal(booleanBranch.Properties["bool_value"], &boolField); err != nil {
		t.Fatalf("%s bool_value schema unmarshal error = %v", owner, err)
	}
	if boolField.Type != "boolean" {
		t.Fatalf("%s bool_value type = %q, want boolean", owner, boolField.Type)
	}
}

type nativeDescriptorExpectation struct {
	id          toolspkg.ToolID
	risk        toolspkg.RiskClass
	readOnly    bool
	destructive bool
	openWorld   bool
}

func nativeDescriptorExpectations() []nativeDescriptorExpectation {
	return []nativeDescriptorExpectation{
		{id: toolspkg.ToolIDCredentialCancel, risk: toolspkg.RiskMutating},
		{id: toolspkg.ToolIDCredentialList, risk: toolspkg.RiskRead, readOnly: true},
		{id: toolspkg.ToolIDCredentialRequest, risk: toolspkg.RiskMutating},
		{id: toolspkg.ToolIDCredentialStatus, risk: toolspkg.RiskRead, readOnly: true},
		{id: toolspkg.ToolIDNativeAppStatus, risk: toolspkg.RiskRead, readOnly: true},
		{id: toolspkg.ToolIDNativeAppList, risk: toolspkg.RiskRead, readOnly: true},
		{id: toolspkg.ToolIDNativeAppWindows, risk: toolspkg.RiskRead, readOnly: true},
		{id: toolspkg.ToolIDNativeAppSnapshot, risk: toolspkg.RiskRead, readOnly: true},
		{id: toolspkg.ToolIDNativeAppOpen, risk: toolspkg.RiskOpenWorld, openWorld: true},
		{id: toolspkg.ToolIDNativeAppAct, risk: toolspkg.RiskOpenWorld, openWorld: true},
		{id: toolspkg.ToolIDBrowserAct, risk: toolspkg.RiskOpenWorld, openWorld: true},
		{id: toolspkg.ToolIDBrowserClose, risk: toolspkg.RiskMutating},
		{id: toolspkg.ToolIDBrowserReopen, risk: toolspkg.RiskMutating},
		{id: toolspkg.ToolIDBrowserControl, risk: toolspkg.RiskMutating},
		{id: toolspkg.ToolIDBrowserEvaluate, risk: toolspkg.RiskOpenWorld, openWorld: true},
		{id: toolspkg.ToolIDBrowserGet, risk: toolspkg.RiskRead, readOnly: true},
		{id: toolspkg.ToolIDBrowserJournal, risk: toolspkg.RiskRead, readOnly: true},
		{id: toolspkg.ToolIDBrowserList, risk: toolspkg.RiskRead, readOnly: true},
		{id: toolspkg.ToolIDBrowserLogs, risk: toolspkg.RiskRead, readOnly: true},
		{id: toolspkg.ToolIDBrowserNavigate, risk: toolspkg.RiskOpenWorld, openWorld: true},
		{id: toolspkg.ToolIDBrowserOpen, risk: toolspkg.RiskMutating},
		{id: toolspkg.ToolIDBrowserProfiles, risk: toolspkg.RiskRead, readOnly: true},
		{id: toolspkg.ToolIDBrowserRequestLogin, risk: toolspkg.RiskMutating},
		{id: toolspkg.ToolIDBrowserSaveScreenshot, risk: toolspkg.RiskMutating},
		{id: toolspkg.ToolIDBrowserSnapshot, risk: toolspkg.RiskRead, readOnly: true},
		{id: toolspkg.ToolIDBrowserStatus, risk: toolspkg.RiskRead, readOnly: true},
		{id: toolspkg.ToolIDBrowserWait, risk: toolspkg.RiskRead, readOnly: true},
		{id: toolspkg.ToolIDSessionComputerMoveStart, risk: toolspkg.RiskDestructive, destructive: true},
		{id: toolspkg.ToolIDSessionComputerMoveStatus, risk: toolspkg.RiskRead, readOnly: true},
		{id: toolspkg.ToolIDSessionComputerMoveCancel, risk: toolspkg.RiskMutating},
		{id: toolspkg.ToolIDSessionComputerMoveConfirm, risk: toolspkg.RiskDestructive, destructive: true},
		{id: toolspkg.ToolIDSessionComputerMovePropose, risk: toolspkg.RiskMutating},
		{id: toolspkg.ToolIDSessionComputerMoveReleaseCheckout, risk: toolspkg.RiskDestructive, destructive: true},
		{id: toolspkg.ToolIDSessionPanelList, risk: toolspkg.RiskRead, readOnly: true},
		{id: toolspkg.ToolIDSessionPanelRead, risk: toolspkg.RiskRead, readOnly: true},
		{id: toolspkg.ToolIDSessionSideOpen, risk: toolspkg.RiskMutating},
		{id: toolspkg.ToolIDSessionSidePromote, risk: toolspkg.RiskMutating},
		{id: toolspkg.ToolIDSessionSideDelete, risk: toolspkg.RiskDestructive, destructive: true},
		{id: toolspkg.ToolIDSessionSideList, risk: toolspkg.RiskRead, readOnly: true},
		{id: toolspkg.ToolIDMCPList, risk: toolspkg.RiskRead, readOnly: true},
		{id: toolspkg.ToolIDMCPImport, risk: toolspkg.RiskMutating},
		{id: toolspkg.ToolIDSessionChanges, risk: toolspkg.RiskRead, readOnly: true},
		{id: toolspkg.ToolIDAgentDraftInstructions, risk: toolspkg.RiskMutating},
		{id: toolspkg.ToolIDSessionPendingInteractions, risk: toolspkg.RiskRead, readOnly: true},
		{id: toolspkg.ToolIDAgentInstanceArchive, risk: toolspkg.RiskMutating, destructive: true},
		{id: toolspkg.ToolIDAgentInstanceUnarchive, risk: toolspkg.RiskMutating},
		{id: toolspkg.ToolIDAgentInstanceCheck, risk: toolspkg.RiskMutating},
		{id: toolspkg.ToolIDAgentInstanceChecks, risk: toolspkg.RiskMutating},
		{id: toolspkg.ToolIDAgentInstanceSkillAutoApprove, risk: toolspkg.RiskMutating},
		{id: toolspkg.ToolIDAgentInstanceOccurrence, risk: toolspkg.RiskRead, readOnly: true},
		{id: toolspkg.ToolIDAgentInstanceCreate, risk: toolspkg.RiskMutating},
		{id: toolspkg.ToolIDAgentInstanceEnsureMain, risk: toolspkg.RiskMutating},
		{id: toolspkg.ToolIDAgentInstanceClearMain, risk: toolspkg.RiskMutating, destructive: true},
		{id: toolspkg.ToolIDAgentInstanceList, risk: toolspkg.RiskRead, readOnly: true},
		{id: toolspkg.ToolIDAgentInstancePause, risk: toolspkg.RiskMutating},
		{id: toolspkg.ToolIDAgentInstanceDecisions, risk: toolspkg.RiskRead, readOnly: true},
		{id: toolspkg.ToolIDAgentInstanceAlwaysAsk, risk: toolspkg.RiskRead, readOnly: true},
		{id: toolspkg.ToolIDAgentInstanceProposalKinds, risk: toolspkg.RiskRead, readOnly: true},
		{id: toolspkg.ToolIDOperationList, risk: toolspkg.RiskRead, readOnly: true},
		{id: toolspkg.ToolIDOperationResolve, risk: toolspkg.RiskMutating},
		{id: toolspkg.ToolIDFollowUpList, risk: toolspkg.RiskRead, readOnly: true},
		{id: toolspkg.ToolIDFollowUpAdd, risk: toolspkg.RiskMutating},
		{id: toolspkg.ToolIDFollowUpUpdate, risk: toolspkg.RiskMutating},
		{id: toolspkg.ToolIDAgentInstanceMovePropose, risk: toolspkg.RiskRead, readOnly: true},
		{id: toolspkg.ToolIDAgentInstanceMoveStatus, risk: toolspkg.RiskRead, readOnly: true},
		{id: toolspkg.ToolIDAgentInstanceDayCards, risk: toolspkg.RiskRead, readOnly: true},
		{id: toolspkg.ToolIDAgentInstanceGoals, risk: toolspkg.RiskRead, readOnly: true},
		{id: toolspkg.ToolIDAgentInstanceReports, risk: toolspkg.RiskRead, readOnly: true},
		{id: toolspkg.ToolIDAgentSkillPropose, risk: toolspkg.RiskMutating},
		{id: toolspkg.ToolIDAgentSkillReviews, risk: toolspkg.RiskRead, readOnly: true},
		{id: toolspkg.ToolIDAgentActivity, risk: toolspkg.RiskRead, readOnly: true},
		{id: toolspkg.ToolIDAgentDeliveries, risk: toolspkg.RiskRead, readOnly: true},
		{id: toolspkg.ToolIDAgentInstanceGet, risk: toolspkg.RiskRead, readOnly: true},
		{id: toolspkg.ToolIDAgentInstanceAway, risk: toolspkg.RiskRead, readOnly: true},
		{id: toolspkg.ToolIDAgentInstanceCheckIns, risk: toolspkg.RiskRead, readOnly: true},
		{id: toolspkg.ToolIDAgentInstanceQuietCheckIns, risk: toolspkg.RiskRead, readOnly: true},
		{id: toolspkg.ToolIDCaseList, risk: toolspkg.RiskRead, readOnly: true},
		{id: toolspkg.ToolIDCaseGet, risk: toolspkg.RiskRead, readOnly: true},
		{id: toolspkg.ToolIDCaseEvents, risk: toolspkg.RiskRead, readOnly: true},
		{id: toolspkg.ToolIDAgentInstanceProposalDismiss, risk: toolspkg.RiskMutating},
		{id: toolspkg.ToolIDAgentInstanceProposalPick, risk: toolspkg.RiskMutating},
		{id: toolspkg.ToolIDAgentInstanceProposalSnooze, risk: toolspkg.RiskMutating},
		{id: toolspkg.ToolIDAgentInstanceProposalUnsnooze, risk: toolspkg.RiskMutating},
		{id: toolspkg.ToolIDAgentInstanceSeen, risk: toolspkg.RiskMutating},
		{id: toolspkg.ToolIDAgentInstanceResume, risk: toolspkg.RiskMutating},

		{id: toolspkg.ToolIDCaseConclude, risk: toolspkg.RiskMutating},
		{id: toolspkg.ToolIDAgentMemoryAdd, risk: toolspkg.RiskMutating},
		{id: toolspkg.ToolIDAgentMemoryReplace, risk: toolspkg.RiskMutating},
		{id: toolspkg.ToolIDAgentMemoryRemove, risk: toolspkg.RiskMutating},
		{id: toolspkg.ToolIDAgentMemoryChanges, risk: toolspkg.RiskRead, readOnly: true},
		{id: toolspkg.ToolIDAgentMemorySearch, risk: toolspkg.RiskRead, readOnly: true},
		{id: toolspkg.ToolIDProviderAdapterStatus, risk: toolspkg.RiskRead, readOnly: true},
		{id: toolspkg.ToolIDProviderAdapterManage, risk: toolspkg.RiskMutating, openWorld: true},
		{id: toolspkg.ToolIDProviderProxyStatus, risk: toolspkg.RiskRead, readOnly: true},
		{id: toolspkg.ToolIDProviderUsageList, risk: toolspkg.RiskRead, readOnly: true},
		{id: toolspkg.ToolIDProviderUsageRefresh, risk: toolspkg.RiskMutating, openWorld: true},
		{id: toolspkg.ToolIDSubagentCapabilities, risk: toolspkg.RiskRead, readOnly: true},
		{id: toolspkg.ToolIDSubagentDelegate, risk: toolspkg.RiskDestructive, destructive: true, openWorld: true},
		{id: toolspkg.ToolIDSubagentStatus, risk: toolspkg.RiskMutating},
		{id: toolspkg.ToolIDSubagentCancel, risk: toolspkg.RiskDestructive, destructive: true},
		{id: toolspkg.ToolIDSubagentDelete, risk: toolspkg.RiskDestructive, destructive: true},
		{id: toolspkg.ToolIDSubagentArchive, risk: toolspkg.RiskMutating},
		{id: toolspkg.ToolIDSubagentUnarchive, risk: toolspkg.RiskMutating},
		{id: toolspkg.ToolIDSubagentRename, risk: toolspkg.RiskMutating},
		{id: "compozy__agent_create", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__agent_heartbeat_sources", risk: toolspkg.RiskRead, readOnly: true},
		{id: "compozy__agent_heartbeat_status", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__agent_heartbeat_wake", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__agent_list", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__automation_discarded_events", risk: toolspkg.RiskRead, readOnly: true},
		{id: "compozy__automation_precheck_test", risk: toolspkg.RiskRead, readOnly: true},
		{id: "compozy__automation_trigger_templates", risk: toolspkg.RiskRead, readOnly: true},
		{id: "compozy__automation_jobs_create", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__automation_jobs_delete", risk: toolspkg.RiskDestructive,
			readOnly: false, destructive: true, openWorld: false},
		{id: "compozy__automation_jobs_disable", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__automation_jobs_enable", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__automation_jobs_get", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__automation_jobs_history", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__automation_jobs_list", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__automation_jobs_trigger", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__automation_jobs_update", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__automation_runs_cancel", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__automation_runs_get", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__automation_runs_list", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__automation_suggestions_accept", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__automation_suggestions_dismiss", risk: toolspkg.RiskDestructive,
			readOnly: false, destructive: true, openWorld: false},
		{id: "compozy__automation_suggestions_list", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__automation_triggers_create", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__automation_triggers_delete", risk: toolspkg.RiskDestructive,
			readOnly: false, destructive: true, openWorld: false},
		{id: "compozy__automation_triggers_disable", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__automation_triggers_enable", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__automation_triggers_get", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__automation_triggers_history", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__automation_triggers_list", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__automation_triggers_update", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__clarify", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__cmd_palette_invoke", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__cmd_palette_list", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__command_list", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__config_diff", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__config_get", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__config_list", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__config_path", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__config_set", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__config_show", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__config_unset", risk: toolspkg.RiskDestructive,
			readOnly: false, destructive: true, openWorld: false},
		{id: "compozy__desktop_clients", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__desktop_create", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__desktop_delete", risk: toolspkg.RiskDestructive,
			readOnly: false, destructive: true, openWorld: false},
		{id: "compozy__desktop_list", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__desktop_reorder", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__desktop_switch", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__desktop_update", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__extensions_build", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__extensions_dev", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__extensions_disable", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__extensions_enable", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__extensions_setup", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__extensions_info", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__extensions_init", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__extensions_install", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__extensions_inventory", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__extensions_list", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__extensions_logs", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__extensions_provenance", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__extensions_publish", risk: toolspkg.RiskOpenWorld,
			readOnly: false, destructive: false, openWorld: true},
		{id: "compozy__extensions_reload", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__extensions_remove", risk: toolspkg.RiskDestructive,
			readOnly: false, destructive: true, openWorld: false},
		{id: "compozy__extensions_removed_list", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__extensions_restore", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__extensions_search", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__extensions_update", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__extensions_validate", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__goal_control", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__goal_get", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__goal_report", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__hooks_create", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__hooks_delete", risk: toolspkg.RiskDestructive,
			readOnly: false, destructive: true, openWorld: false},
		{id: "compozy__hooks_disable", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__hooks_enable", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__hooks_events", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__hooks_info", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__hooks_list", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__hooks_runs", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__hooks_update", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__layout_apply", risk: toolspkg.RiskDestructive,
			readOnly: false, destructive: true, openWorld: false},
		{id: "compozy__layout_arrange", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__layout_balance", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__layout_export", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__layout_get", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__layout_preview", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__layout_redo", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__layout_resize", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__layout_undo", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__layout_validate", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__logs", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__loop_approve", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__loop_diff", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__loop_fork", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__loop_request", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__loop_requests", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__loop_respond", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__loop_cancel", risk: toolspkg.RiskDestructive,
			readOnly: false, destructive: true, openWorld: false},
		{id: "compozy__loop_configure", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__loop_create", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__loop_delete", risk: toolspkg.RiskDestructive,
			readOnly: false, destructive: true, openWorld: false},
		{id: "compozy__loop_executions", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__loop_execution_result", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__loop_nodes_requeue", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__loop_nodes_cancel", risk: toolspkg.RiskDestructive,
			readOnly: false, destructive: true, openWorld: false},
		{id: "compozy__loop_nodes_amend", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__loop_inspect", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__loop_list", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__loop_node_cancel", risk: toolspkg.RiskDestructive,
			readOnly: false, destructive: true, openWorld: false},
		{id: "compozy__loop_node_amend", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__loop_node_pause", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__loop_node_requeue", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__loop_node_resume", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__loop_nodes", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__loop_pause", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__loop_resume", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__loop_rerun", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__loop_run", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__loop_runs", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__loop_status", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__loop_turns", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__loop_validate", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{
			id:          "compozy__marketplace_categories",
			risk:        toolspkg.RiskRead,
			readOnly:    true,
			destructive: false,
			openWorld:   false,
		},
		{id: "compozy__marketplace_search", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__marketplace_sources", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__mcp_auth_status", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__session_mcp_list", risk: toolspkg.RiskRead, readOnly: true},
		{id: "compozy__mcp_allow", risk: toolspkg.RiskMutating, readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__mcp_status", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__monitor_cancel", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__monitor_create", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: toolspkg.ToolIDSessionProcessesList, risk: toolspkg.RiskRead, readOnly: true},
		{id: toolspkg.ToolIDSessionProcessesTerminate, risk: toolspkg.RiskDestructive, destructive: true},
		{id: "compozy__monitor_list", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__notify", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__observe_metrics", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__observe_search", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__provider_models_curate", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__provider_models_list", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__provider_models_refresh", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__provider_models_status", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__profile_current", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__profile_list", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: toolspkg.ToolIDRemoteStatus, risk: toolspkg.RiskRead, readOnly: true},
		{id: toolspkg.ToolIDRemotePushTest, risk: toolspkg.RiskOpenWorld, openWorld: true},
		{id: toolspkg.ToolIDComputerSetupCancel, risk: toolspkg.RiskDestructive, destructive: true},
		{id: toolspkg.ToolIDComputerList, risk: toolspkg.RiskRead, readOnly: true},
		{id: toolspkg.ToolIDComputerStatus, risk: toolspkg.RiskRead, readOnly: true},
		{id: toolspkg.ToolIDComputerAdd, risk: toolspkg.RiskOpenWorld, openWorld: true},
		{id: toolspkg.ToolIDComputerRemove, risk: toolspkg.RiskDestructive, destructive: true},
		{id: toolspkg.ToolIDComputerRename, risk: toolspkg.RiskOpenWorld, openWorld: true},
		{id: toolspkg.ToolIDComputerSetupStatus, risk: toolspkg.RiskRead, readOnly: true},
		{id: toolspkg.ToolIDComputerSetupAnswer, risk: toolspkg.RiskOpenWorld, openWorld: true},
		{id: toolspkg.ToolIDAccountStatus, risk: toolspkg.RiskRead, readOnly: true},
		{id: toolspkg.ToolIDAccountDeviceList, risk: toolspkg.RiskRead, readOnly: true},
		{id: toolspkg.ToolIDAccountDeviceRename, risk: toolspkg.RiskOpenWorld, openWorld: true},
		{id: "compozy__resources_info", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__resources_list", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__resources_snapshot", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__session_create", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__session_archive", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__approval_list", risk: toolspkg.RiskRead, readOnly: true},
		{id: "compozy__approval_cancel", risk: toolspkg.RiskMutating},
		{id: "compozy__session_approve", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__session_clarify_answer", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__session_describe", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__session_events", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__session_health", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__session_history", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__session_input_cancel", risk: toolspkg.RiskDestructive,
			readOnly: false, destructive: true, openWorld: false},
		{id: "compozy__session_input_promote", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__session_input_replace", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__session_inputs_clear", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__session_inputs_list", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: toolspkg.ToolIDSessionMessages, risk: toolspkg.RiskRead, readOnly: true},
		{id: "compozy__session_list", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__session_label_catalog", risk: toolspkg.RiskRead, readOnly: true},
		{id: "compozy__session_labels_get", risk: toolspkg.RiskRead, readOnly: true},
		{id: "compozy__session_label_manage", risk: toolspkg.RiskMutating},
		{id: "compozy__session_labels_update", risk: toolspkg.RiskMutating},
		{id: "compozy__session_folder_list", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__session_folder_create", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__session_folder_rename", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__session_folder_delete", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__session_folder_reorder", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__session_move", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__session_reorder", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__session_rename", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__session_reparent", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__session_move_to_profile", risk: toolspkg.RiskDestructive,
			readOnly: false, destructive: true, openWorld: false},
		{id: "compozy__session_outline", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__session_trace", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__session_search", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__session_search_all", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__session_prompt", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__session_compact", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__session_prompt_cancel", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__session_continue", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__session_link", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__session_unlink", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__session_worktree_bind", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__session_worktree_unbind", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__session_fork", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__session_checkpoints", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__session_checkpoints_recover", risk: toolspkg.RiskDestructive,
			readOnly: false, destructive: true, openWorld: false},
		{id: "compozy__session_rewind_preview", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__session_rewind", risk: toolspkg.RiskDestructive,
			readOnly: false, destructive: true, openWorld: false},
		{id: "compozy__session_runtime_clear", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__session_runtime_set", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__session_status", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__session_spawn", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__session_stop", risk: toolspkg.RiskDestructive,
			readOnly: false, destructive: true, openWorld: false},
		{id: toolspkg.ToolIDSessionToolGrantList, risk: toolspkg.RiskRead, readOnly: true},
		{id: toolspkg.ToolIDSessionToolGrantRevoke, risk: toolspkg.RiskMutating},
		{id: "compozy__session_unarchive", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__session_archive_stopped", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__session_cleanup", risk: toolspkg.RiskDestructive,
			readOnly: false, destructive: true, openWorld: false},
		{id: "compozy__session_later", risk: toolspkg.RiskDestructive,
			readOnly: false, destructive: true, openWorld: false},
		{id: "compozy__session_resume_later", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: toolspkg.ToolIDSessionMarkSeenBatch, risk: toolspkg.RiskMutating},
		{id: "compozy__session_mark_seen", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: toolspkg.ToolIDSessionPin, risk: toolspkg.RiskMutating},
		{id: toolspkg.ToolIDSessionUnpin, risk: toolspkg.RiskMutating},
		{id: "compozy__session_wait", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__skill_list", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__skill_search", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__skill_view", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__terminal_close", risk: toolspkg.RiskDestructive,
			readOnly: false, destructive: true, openWorld: true},
		{id: "compozy__terminal_exec", risk: toolspkg.RiskDestructive,
			readOnly: false, destructive: true, openWorld: true},
		{id: "compozy__terminal_list", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__terminal_open", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: true},
		{id: "compozy__terminal_read", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__terminal_request_input", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__terminal_signal", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: true},
		{id: "compozy__terminal_wait", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__terminal_write", risk: toolspkg.RiskDestructive,
			readOnly: false, destructive: true, openWorld: true},
		{id: "compozy__tool_approvals_list", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__tool_approvals_revoke", risk: toolspkg.RiskDestructive,
			readOnly: false, destructive: true, openWorld: false},
		{id: "compozy__tool_approvals_set", risk: toolspkg.RiskDestructive,
			readOnly: false, destructive: true, openWorld: false},
		{id: "compozy__tool_artifact_read", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__tool_call", risk: toolspkg.RiskOpenWorld, openWorld: true},
		{id: "compozy__tool_info", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__tool_list", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__tool_search", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__window_activate", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__window_close", risk: toolspkg.RiskDestructive,
			readOnly: false, destructive: true, openWorld: false},
		{id: "compozy__window_focus", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__vault_list", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__window_list", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__window_move", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__window_navigate", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__window_open", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__window_pin", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__window_reopen", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__window_reorder", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__window_swap", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__worktree_create", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__worktree_inspect", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__worktree_list", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__worktree_remove", risk: toolspkg.RiskDestructive,
			readOnly: false, destructive: true, openWorld: false},
		{id: "compozy__workspace_describe", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__workspace_info", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__workspace_archive", risk: toolspkg.RiskMutating},
		{id: "compozy__workspace_unarchive", risk: toolspkg.RiskMutating},
		{id: "compozy__workspace_folder_list", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
		{id: "compozy__workspace_folder_create", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__workspace_folder_rename", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__workspace_folder_delete", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__workspace_folder_reorder", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__workspace_move", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__workspace_reorder", risk: toolspkg.RiskMutating,
			readOnly: false, destructive: false, openWorld: false},
		{id: "compozy__workspace_list", risk: toolspkg.RiskRead,
			readOnly: true, destructive: false, openWorld: false},
	}
}

func assertNativeOutputSchemaAccepts(t *testing.T, descriptor toolspkg.Descriptor, payload string) {
	t.Helper()
	compiled := compileNativeSchema(t, descriptor, descriptor.OutputSchema, "output")
	instance, err := jsonschema.UnmarshalJSON(strings.NewReader(payload))
	if err != nil {
		t.Fatalf("%s valid output parse error = %v", descriptor.ID, err)
	}
	if err := compiled.Validate(instance); err != nil {
		t.Fatalf("%s output schema rejected %s: %v", descriptor.ID, payload, err)
	}
}

func assertNativeOutputSchemaRejects(
	t *testing.T, descriptor toolspkg.Descriptor, payload string, expected ...func(jsonschema.ErrorKind) bool,
) {
	t.Helper()
	compiled := compileNativeSchema(t, descriptor, descriptor.OutputSchema, "output")
	instance, err := jsonschema.UnmarshalJSON(strings.NewReader(payload))
	if err != nil {
		t.Fatalf("%s invalid output parse error = %v", descriptor.ID, err)
	}
	err = compiled.Validate(instance)
	validationErr, ok := errors.AsType[*jsonschema.ValidationError](err)
	if !ok {
		t.Fatalf("%s output schema error for %s = %v, want a validation error", descriptor.ID, payload, err)
	}
	for _, matches := range expected {
		if !validationErrorContainsKind(validationErr, matches) {
			t.Fatalf("%s output schema returned an unexpected error for %s: %v", descriptor.ID, payload, err)
		}
	}
}

func compileNativeSchema(
	t *testing.T,
	descriptor toolspkg.Descriptor,
	schema json.RawMessage,
	schemaKind string,
) *jsonschema.Schema {
	t.Helper()
	schemaValue, err := jsonschema.UnmarshalJSON(bytes.NewReader(schema))
	if err != nil {
		t.Fatalf("%s %s schema parse error = %v", descriptor.ID, schemaKind, err)
	}
	compiler := jsonschema.NewCompiler()
	resource := descriptor.ID.String() + "-" + schemaKind + ".json"
	if err := compiler.AddResource(resource, schemaValue); err != nil {
		t.Fatalf("%s %s schema add error = %v", descriptor.ID, schemaKind, err)
	}
	compiled, err := compiler.Compile(resource)
	if err != nil {
		t.Fatalf("%s %s schema compile error = %v", descriptor.ID, schemaKind, err)
	}
	return compiled
}

type nativeObjectSchema struct {
	Type                 string                     `json:"type"`
	Properties           map[string]json.RawMessage `json:"properties"`
	Required             []string                   `json:"required"`
	Enum                 []string                   `json:"enum"`
	OneOf                []json.RawMessage          `json:"oneOf"`
	Pattern              string                     `json:"pattern"`
	Minimum              *float64                   `json:"minimum"`
	MinLength            int                        `json:"minLength"`
	MaxLength            int                        `json:"maxLength"`
	Items                json.RawMessage            `json:"items"`
	AdditionalProperties *bool                      `json:"additionalProperties"`
}

func assertNativeAgentNameInputSchema(
	t *testing.T,
	owner string,
	raw json.RawMessage,
	pattern string,
) {
	t.Helper()

	var schema nativeObjectSchema
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatalf("%s agent name schema unmarshal error = %v", owner, err)
	}
	if schema.Type != "string" {
		t.Fatalf("%s agent name type = %q, want string", owner, schema.Type)
	}
	if schema.Pattern != pattern {
		t.Fatalf("%s agent name pattern = %q, want %q", owner, schema.Pattern, pattern)
	}
	if schema.MaxLength != compozyconfig.AgentNameMaxLength {
		t.Fatalf(
			"%s agent name maxLength = %d, want %d",
			owner,
			schema.MaxLength,
			compozyconfig.AgentNameMaxLength,
		)
	}
}

func assertSessionCreateMutationSchema(t *testing.T, descriptor toolspkg.Descriptor) {
	t.Helper()
	var input nativeObjectSchema
	if err := json.Unmarshal(descriptor.InputSchema, &input); err != nil {
		t.Fatalf("%s input schema unmarshal error = %v", descriptor.ID, err)
	}
	assertClosedObjectSchema(t, descriptor.ID.String()+" input", input, []string{
		"agent", "name", "new_worktree", "profile", "result_view", "workspace", "worktree",
	})
	var newWorktree nativeObjectSchema
	if err := json.Unmarshal(input.Properties["new_worktree"], &newWorktree); err != nil {
		t.Fatalf("%s new_worktree schema unmarshal error = %v", descriptor.ID, err)
	}
	assertClosedObjectSchema(t, descriptor.ID.String()+" new_worktree", newWorktree, []string{"name"})
	assertSessionMutationEnvelopeSchema(t, descriptor.ID.String()+" output", descriptor.OutputSchema, "session")
}

func assertSessionTargetMutationSchema(t *testing.T, descriptor toolspkg.Descriptor, properties []string) {
	t.Helper()
	var input nativeObjectSchema
	if err := json.Unmarshal(descriptor.InputSchema, &input); err != nil {
		t.Fatalf("%s input schema unmarshal error = %v", descriptor.ID, err)
	}
	assertClosedObjectSchema(t, descriptor.ID.String()+" input", input, properties)
	if !slices.Equal(input.Required, []string{"session_id"}) {
		t.Fatalf("%s input required = %#v, want [session_id]", descriptor.ID, input.Required)
	}
	assertSessionMutationEnvelopeSchema(t, descriptor.ID.String()+" output", descriptor.OutputSchema, "session")
	var output nativeObjectSchema
	if err := json.Unmarshal(descriptor.OutputSchema, &output); err != nil {
		t.Fatalf("%s output schema unmarshal error = %v", descriptor.ID, err)
	}
	var sessionSchema nativeObjectSchema
	if err := json.Unmarshal(output.Properties["session"], &sessionSchema); err != nil {
		t.Fatalf("%s session output schema unmarshal error = %v", descriptor.ID, err)
	}
	if _, ok := sessionSchema.Properties["archived_at"]; !ok {
		t.Fatalf("%s session output schema omits archived_at", descriptor.ID)
	}
}

func assertSessionRenameMutationSchema(t *testing.T, descriptor toolspkg.Descriptor) {
	t.Helper()
	var input nativeObjectSchema
	if err := json.Unmarshal(descriptor.InputSchema, &input); err != nil {
		t.Fatalf("%s input schema unmarshal error = %v", descriptor.ID, err)
	}
	assertClosedObjectSchema(
		t,
		descriptor.ID.String()+" input",
		input,
		[]string{"name", "profile", "result_view", "session_id", "workspace"},
	)
	if !slices.Equal(input.Required, []string{"session_id", "name"}) {
		t.Fatalf("%s input required = %#v, want [session_id name]", descriptor.ID, input.Required)
	}
	var name nativeObjectSchema
	if err := json.Unmarshal(input.Properties["name"], &name); err != nil {
		t.Fatalf("%s name schema unmarshal error = %v", descriptor.ID, err)
	}
	if name.Type != "string" || name.MinLength != 1 || name.MaxLength != session.SessionNameMaxRunes {
		t.Fatalf("%s name schema = %#v, want 1..%d characters", descriptor.ID, name, session.SessionNameMaxRunes)
	}
	assertSessionMutationEnvelopeSchema(t, descriptor.ID.String()+" output", descriptor.OutputSchema, "session")
}

func assertSessionReparentMutationSchema(t *testing.T, descriptor toolspkg.Descriptor) {
	t.Helper()
	var input nativeObjectSchema
	if err := json.Unmarshal(descriptor.InputSchema, &input); err != nil {
		t.Fatalf("%s input schema unmarshal error = %v", descriptor.ID, err)
	}
	assertClosedObjectSchema(
		t,
		descriptor.ID.String()+" input",
		input,
		[]string{"parent_session_id", "profile", "result_view", "session_id", "top_level", "workspace"},
	)
	if !slices.Equal(input.Required, []string{"session_id"}) {
		t.Fatalf("%s input required = %#v, want [session_id]", descriptor.ID, input.Required)
	}
	assertSessionMutationEnvelopeSchema(t, descriptor.ID.String()+" output", descriptor.OutputSchema, "session")
}

func assertSessionPromptMutationSchema(t *testing.T, descriptor toolspkg.Descriptor) {
	t.Helper()
	output := decodeRawNativeObjectSchema(t, "prompt output", descriptor.OutputSchema)
	payload := decodeRawNativeObjectSchema(t, "prompt payload", output.Properties["prompt"])
	assertSteerDeliverySchema(t, "prompt output", payload.Properties["steer_delivery"])
	var input nativeObjectSchema
	if err := json.Unmarshal(descriptor.InputSchema, &input); err != nil {
		t.Fatalf("%s input schema unmarshal error = %v", descriptor.ID, err)
	}
	assertClosedObjectSchema(
		t,
		descriptor.ID.String()+" input",
		input,
		[]string{
			"agent",
			"attachments",
			"expected_turn_id",
			"idempotency_key",
			"in_reply_to",
			"message",
			"message_id",
			"mode",
			"notify_on_complete",
			"profile",
			"runtime",
			"session_id",
			"supersede",
			"wait",
			"workspace",
		},
	)
	if !slices.Equal(input.Required, []string{
		"message_id", "idempotency_key",
	}) {
		t.Fatalf(
			"%s input required = %#v, want message_id/idempotency_key",
			descriptor.ID,
			input.Required,
		)
	}
	var runtime nativeObjectSchema
	if err := json.Unmarshal(input.Properties["runtime"], &runtime); err != nil {
		t.Fatalf("%s runtime schema unmarshal error = %v", descriptor.ID, err)
	}
	assertClosedObjectSchema(t, descriptor.ID.String()+" runtime", runtime, []string{
		"model", "provider", "reasoning_effort", "speed",
	})
	if !slices.Equal(runtime.Required, []string{"provider"}) {
		t.Fatalf("%s runtime required = %#v, want [provider]", descriptor.ID, runtime.Required)
	}
	assertStringEnumSchema(
		t,
		descriptor.ID.String()+" mode",
		input.Properties["mode"],
		[]string{"queue", "interrupt", "steer"},
	)
	var expectedTurn nativeObjectSchema
	if err := json.Unmarshal(input.Properties["expected_turn_id"], &expectedTurn); err != nil {
		t.Fatalf("%s expected_turn_id schema unmarshal error = %v", descriptor.ID, err)
	}
	if expectedTurn.Type != "string" || expectedTurn.MinLength != 1 {
		t.Fatalf("%s expected_turn_id schema = %#v, want non-empty string", descriptor.ID, expectedTurn)
	}
	compiled := compileNativeSchema(t, descriptor, descriptor.InputSchema, "input")
	for _, tc := range []struct {
		name         string
		payload      string
		valid        bool
		matchesKind  func(jsonschema.ErrorKind) bool
		expectedKind string
	}{
		{
			name:    "Should accept a text prompt",
			payload: `{"session_id":"s","message_id":"m","idempotency_key":"k","message":"hello"}`,
			valid:   true,
		},
		{
			name:    "Should accept a notification request",
			payload: `{"session_id":"s","message_id":"m","idempotency_key":"k","message":"hello","notify_on_complete":true}`,
			valid:   true,
		},
		{
			name:         "Should reject a non-boolean notification request",
			payload:      `{"session_id":"s","message_id":"m","idempotency_key":"k","message":"hello","notify_on_complete":"true"}`,
			matchesKind:  validationErrorKindIsType,
			expectedKind: "type",
		},
		{
			name:    "Should accept an attachment-only prompt",
			payload: `{"session_id":"s","message_id":"m","idempotency_key":"k","attachments":["att"]}`,
			valid:   true,
		},
		{
			name:         "Should reject missing prompt content",
			payload:      `{"session_id":"s","message_id":"m","idempotency_key":"k"}`,
			matchesKind:  validationErrorKindIsNot,
			expectedKind: "not",
		},
		{
			name:         "Should reject an empty message",
			payload:      `{"session_id":"s","message_id":"m","idempotency_key":"k","message":""}`,
			matchesKind:  validationErrorKindIsNot,
			expectedKind: "not",
		},
		{
			name:         "Should reject empty attachments",
			payload:      `{"session_id":"s","message_id":"m","idempotency_key":"k","attachments":[]}`,
			matchesKind:  validationErrorKindIsNot,
			expectedKind: "not",
		},
		{
			name:         "Should reject an attachment with an empty ID",
			payload:      `{"session_id":"s","message_id":"m","idempotency_key":"k","attachments":[""]}`,
			matchesKind:  validationErrorKindIsMinLength,
			expectedKind: "minLength",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			instance, err := jsonschema.UnmarshalJSON(strings.NewReader(tc.payload))
			if err != nil {
				t.Fatalf("%s payload parse error = %v", descriptor.ID, err)
			}
			err = compiled.Validate(instance)
			if tc.valid {
				if err != nil {
					t.Fatalf("%s input schema rejected payload: %v", descriptor.ID, err)
				}
				return
			}
			if err == nil {
				t.Fatalf("%s input schema accepted rejected payload", descriptor.ID)
			}
			validationErr, ok := errors.AsType[*jsonschema.ValidationError](err)
			if !ok {
				t.Fatalf("%s validation error = %T, want *jsonschema.ValidationError", descriptor.ID, err)
			}
			if !validationErrorContainsKind(validationErr, tc.matchesKind) {
				t.Fatalf("%s validation cause = %#v, want %s", descriptor.ID, validationErr, tc.expectedKind)
			}
		})
	}
	assertSessionPromptMutationOutputSchema(
		t,
		descriptor.ID.String()+" output",
		descriptor.OutputSchema,
		"prompt",
		"retry",
	)
}

type clarifySchemaCase struct {
	name, payload string
	matchesKind   func(jsonschema.ErrorKind) bool
}

func assertClarifySchemaCases(t *testing.T, schema *jsonschema.Schema, cases []clarifySchemaCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			instance, err := jsonschema.UnmarshalJSON(strings.NewReader(tc.payload))
			if err != nil {
				t.Fatalf("parse clarification fixture: %v", err)
			}
			err = schema.Validate(instance)
			if tc.matchesKind == nil {
				if err != nil {
					t.Fatalf("schema rejected valid payload: %v", err)
				}
				return
			}
			validationErr, ok := errors.AsType[*jsonschema.ValidationError](err)
			if !ok || !validationErrorContainsKind(validationErr, tc.matchesKind) {
				t.Fatalf("unexpected validation result for %s: %v", tc.payload, err)
			}
		})
	}
}

func assertSessionClarifyAnswerSchema(t *testing.T, descriptor toolspkg.Descriptor) {
	t.Helper()
	compiled := compileNativeSchema(t, descriptor, descriptor.InputSchema, "input")
	assertClarifySchemaCases(t, compiled, []clarifySchemaCase{
		{"Should accept cancellation", `{"session_id":"s","request_id":"r","cancel":true}`, nil},
		{
			"Should accept ordered answers",
			`{"session_id":"s","request_id":"r","answers":[{"choice_index":0},{"text":"second"}]}`,
			nil,
		},
		{"Should accept a one-item form", `{"session_id":"s","request_id":"r","answers":[{"text":"x"}]}`, nil},
		{
			"Should reject cancellation with answers",
			`{"session_id":"s","request_id":"r","cancel":true,"answers":[{"text":"x"}]}`,
			validationErrorKindIsNot,
		},
		{
			"Should reject ambiguous batch items",
			`{"session_id":"s","request_id":"r","answers":[{"choice_index":0,"text":"x"}]}`,
			validationErrorKindIsOneOf,
		},
		{
			"Should reject empty batches",
			`{"session_id":"s","request_id":"r","answers":[]}`,
			validationErrorKindIsMinItems,
		},
		{
			"Should reject false cancellation",
			`{"session_id":"s","request_id":"r","cancel":false}`,
			validationErrorKindIsConst,
		},
		{"Should accept one choice", `{"session_id":"sess-1","request_id":"clr-1","choice":1}`, nil},
		{"Should accept one text answer", `{"session_id":"sess-1","request_id":"clr-1","text":"Use staging"}`, nil},
		{"Should reject a missing answer", `{"session_id":"sess-1","request_id":"clr-1"}`, validationErrorKindIsNot},
		{
			"Should reject choice and text together",
			`{"session_id":"sess-1","request_id":"clr-1","choice":1,"text":"Use staging"}`,
			validationErrorKindIsNot,
		},
	})
}

func validationErrorKindIsConst(errorKind jsonschema.ErrorKind) bool {
	_, ok := errorKind.(*jsonschemakind.Const)
	return ok
}

func validationErrorContainsKind(
	err *jsonschema.ValidationError,
	matches func(jsonschema.ErrorKind) bool,
) bool {
	if matches(err.ErrorKind) {
		return true
	}
	return slices.ContainsFunc(err.Causes, func(cause *jsonschema.ValidationError) bool {
		return validationErrorContainsKind(cause, matches)
	})
}

func validationErrorKindIsType(errorKind jsonschema.ErrorKind) bool {
	_, ok := errorKind.(*jsonschemakind.Type)
	return ok
}

func validationErrorKindIsNot(errorKind jsonschema.ErrorKind) bool {
	_, ok := errorKind.(*jsonschemakind.Not)
	return ok
}

func validationErrorKindIsMaxItems(errorKind jsonschema.ErrorKind) bool {
	_, ok := errorKind.(*jsonschemakind.MaxItems)
	return ok
}

func validationErrorKindIsMinItems(errorKind jsonschema.ErrorKind) bool {
	_, ok := errorKind.(*jsonschemakind.MinItems)
	return ok
}

func validationErrorKindIsEnum(errorKind jsonschema.ErrorKind) bool {
	_, ok := errorKind.(*jsonschemakind.Enum)
	return ok
}

func validationErrorKindIsRequired(errorKind jsonschema.ErrorKind) bool {
	_, ok := errorKind.(*jsonschemakind.Required)
	return ok
}

func validationErrorKindIsMinLength(errorKind jsonschema.ErrorKind) bool {
	_, ok := errorKind.(*jsonschemakind.MinLength)
	return ok
}

func validationErrorKindIsPattern(errorKind jsonschema.ErrorKind) bool {
	_, ok := errorKind.(*jsonschemakind.Pattern)
	return ok
}

func validationErrorKindIsOneOf(errorKind jsonschema.ErrorKind) bool {
	_, ok := errorKind.(*jsonschemakind.OneOf)
	return ok
}

func validationErrorKindIsAnyOf(errorKind jsonschema.ErrorKind) bool {
	_, ok := errorKind.(*jsonschemakind.AnyOf)
	return ok
}

func validationErrorKindIsAdditionalProperties(errorKind jsonschema.ErrorKind) bool {
	_, ok := errorKind.(*jsonschemakind.AdditionalProperties)
	return ok
}

func assertSessionRuntimeMutationSchemas(
	t *testing.T,
	descriptors map[toolspkg.ToolID]toolspkg.Descriptor,
) {
	t.Helper()
	for _, id := range []toolspkg.ToolID{
		toolspkg.ToolIDSessionRuntimeSet,
		toolspkg.ToolIDSessionRuntimeClear,
	} {
		descriptor := descriptors[id]
		var input nativeObjectSchema
		if err := json.Unmarshal(descriptor.InputSchema, &input); err != nil {
			t.Fatalf("%s input schema unmarshal error = %v", id, err)
		}
		wantFields := []string{"expected_revision", "profile", "result_view", "session_id", "workspace"}
		if id == toolspkg.ToolIDSessionRuntimeSet {
			wantFields = append(wantFields, "runtime")
		}
		slices.Sort(wantFields)
		assertClosedObjectSchema(t, id.String()+" input", input, wantFields)
		if !slices.Contains(input.Required, "session_id") ||
			(id == toolspkg.ToolIDSessionRuntimeSet && !slices.Contains(input.Required, "runtime")) {
			t.Fatalf("%s required = %#v, want session_id and set runtime", id, input.Required)
		}
		assertSessionMutationEnvelopeSchema(t, id.String()+" output", descriptor.OutputSchema, "session")
	}
}

func assertSessionPromptMutationOutputSchema(t *testing.T, owner string, raw json.RawMessage, wantKeys ...string) {
	t.Helper()
	var envelope nativeObjectSchema
	if err := json.Unmarshal(raw, &envelope); err != nil {
		t.Fatalf("%s schema unmarshal error = %v", owner, err)
	}
	assertClosedObjectSchema(t, owner, envelope, wantKeys)
	var prompt nativeObjectSchema
	if err := json.Unmarshal(envelope.Properties["prompt"], &prompt); err != nil {
		t.Fatalf("%s prompt schema unmarshal error = %v", owner, err)
	}
	if prompt.Type != "object" {
		t.Fatalf("%s prompt schema = %#v, want object", owner, prompt)
	}
	assertSchemaDeclaresPayload(
		t,
		owner+" prompt",
		envelope.Properties["prompt"],
		reflect.TypeFor[contract.SendPromptResultPayload](),
	)
	if !slices.Equal(prompt.Required, []string{"status", "delivery", "message_id", "idempotency_key", "replayed"}) {
		t.Fatalf(
			"%s prompt required = %#v, want status/delivery/message_id/idempotency_key/replayed",
			owner,
			prompt.Required,
		)
	}
	// The public receipt can observe any persisted watch state, including a fast reply or replay.
	var watch nativeObjectSchema
	if err := json.Unmarshal(prompt.Properties["reply_watch"], &watch); err != nil {
		t.Fatal(err)
	}
	assertStringEnumSchema(
		t,
		owner+" prompt.reply_watch.state",
		watch.Properties["state"],
		[]string{"armed", "fired", "delivered", "abandoned"},
	)

	for _, field := range []string{"message_id", "idempotency_key"} {
		var identity nativeObjectSchema
		if err := json.Unmarshal(prompt.Properties[field], &identity); err != nil {
			t.Fatalf("%s prompt.%s schema unmarshal error = %v", owner, field, err)
		}
		if identity.Type != "string" || identity.MinLength != 0 {
			t.Fatalf(
				"%s prompt.%s schema = %#v, want string without a minLength constraint",
				owner,
				field,
				identity,
			)
		}
	}
}

func assertSessionInputSchemas(t *testing.T, descriptors map[toolspkg.ToolID]toolspkg.Descriptor) {
	t.Helper()
	assertSessionInputsListSchema(t, descriptors[toolspkg.ToolIDSessionInputsList])
	assertSessionInputReplaceSchema(t, descriptors[toolspkg.ToolIDSessionInputReplace])
	assertSessionInputCancelSchema(t, descriptors[toolspkg.ToolIDSessionInputCancel])
	assertSessionInputPromoteSchema(t, descriptors[toolspkg.ToolIDSessionInputPromote])
}

func assertSessionInputsListSchema(t *testing.T, descriptor toolspkg.Descriptor) {
	t.Helper()
	var input nativeObjectSchema
	if err := json.Unmarshal(descriptor.InputSchema, &input); err != nil {
		t.Fatalf("%s input schema unmarshal error = %v", descriptor.ID, err)
	}
	assertClosedObjectSchema(
		t,
		descriptor.ID.String()+" input",
		input,
		[]string{"all_profiles", "profile", "session_id", "workspace"},
	)
	if !slices.Equal(input.Required, []string{"session_id"}) {
		t.Fatalf("%s input required = %#v, want [session_id]", descriptor.ID, input.Required)
	}
	var output nativeObjectSchema
	if err := json.Unmarshal(descriptor.OutputSchema, &output); err != nil {
		t.Fatalf("%s output schema unmarshal error = %v", descriptor.ID, err)
	}
	assertClosedObjectSchema(t, descriptor.ID.String()+" output", output, []string{"inputs", "queue"})
	var inputs nativeObjectSchema
	if err := json.Unmarshal(output.Properties["inputs"], &inputs); err != nil {
		t.Fatalf("%s outputs schema unmarshal error = %v", descriptor.ID, err)
	}
	if inputs.Type != "array" {
		t.Fatalf("%s outputs schema = %#v, want array", descriptor.ID, inputs)
	}
	assertSessionInputPayloadSchema(t, descriptor.ID.String()+" output input", inputs.Items)
}

func assertSessionInputReplaceSchema(t *testing.T, descriptor toolspkg.Descriptor) {
	t.Helper()
	assertSessionInputMutationSchema(t, descriptor, []string{
		"idempotency_key", "message_id", "profile", "queue_entry_id", "session_id", "text", "workspace",
	}, []string{"session_id", "queue_entry_id", "text", "message_id", "idempotency_key"}, false)
	assertSessionInputOutputSchema(t, descriptor.ID.String()+" output", descriptor.OutputSchema)
}

func assertSessionInputCancelSchema(t *testing.T, descriptor toolspkg.Descriptor) {
	t.Helper()
	var input nativeObjectSchema
	if err := json.Unmarshal(descriptor.InputSchema, &input); err != nil {
		t.Fatalf("%s input schema unmarshal error = %v", descriptor.ID, err)
	}
	assertClosedObjectSchema(
		t,
		descriptor.ID.String()+" input",
		input,
		[]string{"profile", "queue_entry_id", "session_id", "workspace"},
	)
	if !slices.Equal(input.Required, []string{"session_id", "queue_entry_id"}) {
		t.Fatalf("%s input required = %#v, want [session_id queue_entry_id]", descriptor.ID, input.Required)
	}
	assertSessionPromptMutationOutputSchema(t, descriptor.ID.String()+" output", descriptor.OutputSchema, "prompt")
}

func assertSessionInputPromoteSchema(t *testing.T, descriptor toolspkg.Descriptor) {
	t.Helper()
	assertSessionInputMutationSchema(t, descriptor, []string{
		"expected_turn_id",
		"idempotency_key",
		"message_id",
		"profile",
		"queue_entry_id",
		"session_id",
		"text",
		"workspace",
	}, []string{
		"session_id", "queue_entry_id", "text", "message_id", "idempotency_key",
	}, true)
	assertSessionPromptMutationOutputSchema(t, descriptor.ID.String()+" output", descriptor.OutputSchema, "prompt")
}

func assertSessionInputMutationSchema(
	t *testing.T,
	descriptor toolspkg.Descriptor,
	wantProperties []string,
	wantRequired []string,
	requiresExpectedTurn bool,
) {
	t.Helper()
	var input nativeObjectSchema
	if err := json.Unmarshal(descriptor.InputSchema, &input); err != nil {
		t.Fatalf("%s input schema unmarshal error = %v", descriptor.ID, err)
	}
	assertClosedObjectSchema(t, descriptor.ID.String()+" input", input, wantProperties)
	if !slices.Equal(input.Required, wantRequired) {
		t.Fatalf("%s input required = %#v, want %#v", descriptor.ID, input.Required, wantRequired)
	}
	for _, field := range []string{"session_id", "queue_entry_id", "text", "message_id", "idempotency_key"} {
		var property nativeObjectSchema
		if err := json.Unmarshal(input.Properties[field], &property); err != nil {
			t.Fatalf("%s %s schema unmarshal error = %v", descriptor.ID, field, err)
		}
		if property.Type != "string" || property.MinLength != 1 {
			t.Fatalf("%s %s schema = %#v, want non-empty string", descriptor.ID, field, property)
		}
	}
	if requiresExpectedTurn {
		var expectedTurn nativeObjectSchema
		if err := json.Unmarshal(input.Properties["expected_turn_id"], &expectedTurn); err != nil {
			t.Fatalf("%s expected_turn_id schema unmarshal error = %v", descriptor.ID, err)
		}
		if expectedTurn.Type != "string" || expectedTurn.MinLength != 1 {
			t.Fatalf("%s expected_turn_id schema = %#v, want non-empty string", descriptor.ID, expectedTurn)
		}
	}
}

func assertSessionInputOutputSchema(t *testing.T, owner string, raw json.RawMessage) {
	t.Helper()
	var envelope nativeObjectSchema
	if err := json.Unmarshal(raw, &envelope); err != nil {
		t.Fatalf("%s schema unmarshal error = %v", owner, err)
	}
	assertClosedObjectSchema(t, owner, envelope, []string{"input"})
	assertSessionInputPayloadSchema(t, owner+" input", envelope.Properties["input"])
}

func assertSessionInputPayloadSchema(t *testing.T, owner string, raw json.RawMessage) {
	t.Helper()
	input := decodeRawNativeObjectSchema(t, owner, raw)
	assertSchemaDeclaresPayload(t, owner, raw, reflect.TypeFor[contract.SessionInputPayload]())
	assertSteerDeliverySchema(t, owner, input.Properties["steer_delivery"])
	if !slices.Equal(input.Required, []string{
		"id", "session_id", "status", "mode", "delivery", "text", "queue_generation", "enqueued_at",
	}) {
		t.Fatalf("%s required = %#v, want durable session input fields", owner, input.Required)
	}
}

func assertSessionMutationEnvelopeSchema(
	t *testing.T,
	owner string,
	raw json.RawMessage,
	key string,
) {
	t.Helper()
	var envelope nativeObjectSchema
	if err := json.Unmarshal(raw, &envelope); err != nil {
		t.Fatalf("%s schema unmarshal error = %v", owner, err)
	}
	assertClosedObjectSchema(t, owner, envelope, []string{key})
	var payload nativeObjectSchema
	if err := json.Unmarshal(envelope.Properties[key], &payload); err != nil {
		t.Fatalf("%s payload schema unmarshal error = %v", owner, err)
	}
	if payload.Type != "object" {
		t.Fatalf("%s payload = %#v, want object", owner, payload)
	}
}

func assertSteerDeliverySchema(t *testing.T, owner string, raw json.RawMessage) {
	t.Helper()
	var schema struct {
		Enum []string `json:"enum"`
	}
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(schema.Enum, store.SteerDeliveryModeValues()) {
		t.Fatalf("%s steering deliveries=%v", owner, schema.Enum)
	}
}

func assertNoEmptySchemaEnum(t *testing.T, id toolspkg.ToolID, direction string, raw json.RawMessage) {
	t.Helper()
	if len(raw) == 0 {
		return
	}
	schema, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("%s %s schema: %v", id, direction, err)
	}
	if hasEmptySchemaEnum(schema) {
		t.Errorf("%s %s schema has an enum containing an empty string", id, direction)
	}
}

func hasEmptySchemaEnum(value any) bool {
	switch node := value.(type) {
	case map[string]any:
		if enum, ok := node["enum"].([]any); ok && slices.Contains(enum, any("")) {
			return true
		}
		for _, child := range node {
			if hasEmptySchemaEnum(child) {
				return true
			}
		}
	case []any:
		return slices.ContainsFunc(node, hasEmptySchemaEnum)
	}
	return false
}

func assertWindowManagerMoveSchema(t *testing.T, raw json.RawMessage) {
	t.Helper()
	schemaValue, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("window move schema parse error = %v", err)
	}
	compiler := jsonschema.NewCompiler()
	if err := compiler.AddResource("window_move.json", schemaValue); err != nil {
		t.Fatalf("window move schema add error = %v", err)
	}
	compiled, err := compiler.Compile("window_move.json")
	if err != nil {
		t.Fatalf("window move schema compile error = %v", err)
	}

	cases := []struct {
		name    string
		payload string
		valid   bool
	}{
		{
			name: "Should accept structural placement",
			payload: `{"expected_revision":1,"window_id":"window-a",` +
				`"destination_desktop_id":"desktop-b","placement":"right"}`,
			valid: true,
		},
		{
			name: "Should accept exclusive group relocation",
			payload: `{"expected_revision":1,"window_id":"window-a",` +
				`"destination_desktop_id":"desktop-b","move_group":true}`,
			valid: true,
		},
		{
			name: "Should accept omitted placement as a tab",
			payload: `{"expected_revision":1,"window_id":"window-a",` +
				`"destination_desktop_id":"desktop-b"}`,
			valid: true,
		},
		{
			name: "Should reject an empty placement",
			payload: `{"expected_revision":1,"window_id":"window-a",` +
				`"destination_desktop_id":"desktop-b","placement":""}`,
		},
		{
			name: "Should accept structural group relocation onto a target",
			payload: `{"expected_revision":1,"window_id":"window-a",` +
				`"destination_desktop_id":"desktop-b","move_group":true,` +
				`"target_window_id":"window-b","placement":"right"}`,
			valid: true,
		},
		{
			name: "Should reject a floating rectangle",
			payload: `{"expected_revision":1,"window_id":"window-a",` +
				`"destination_desktop_id":"desktop-b","move_group":true,` +
				`"floating_rect":{"x":0,"y":0,"width":0.5,"height":0.5}}`,
		},
		{
			name: "Should reject a floating rectangle on group relocation",
			payload: `{"expected_revision":1,"window_id":"window-a",` +
				`"destination_desktop_id":"desktop-b","move_group":true,` +
				`"target_window_id":"window-b",` +
				`"floating_rect":{"x":0,"y":0,"width":0.5,"height":0.5}}`,
		},
		{
			name:    "Should reject an unknown placement",
			payload: `{"expected_revision":1,"window_id":"window-a","destination_desktop_id":"desktop-b","placement":"unknown"}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			instance, err := jsonschema.UnmarshalJSON(strings.NewReader(tc.payload))
			if err != nil {
				t.Fatalf("window move instance parse error = %v", err)
			}
			err = compiled.Validate(instance)
			if tc.valid && err != nil {
				t.Fatalf("window move schema rejected %s: %v", tc.payload, err)
			}
			if !tc.valid && err == nil {
				t.Fatalf("window move schema accepted invalid payload %s", tc.payload)
			}
		})
	}
}

func assertWindowManagerPreviewSchema(t *testing.T, raw json.RawMessage) {
	t.Helper()
	schemaValue, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("layout preview schema parse error = %v", err)
	}
	compiler := jsonschema.NewCompiler()
	if err := compiler.AddResource("layout_preview.json", schemaValue); err != nil {
		t.Fatalf("layout preview schema add error = %v", err)
	}
	compiled, err := compiler.Compile("layout_preview.json")
	if err != nil {
		t.Fatalf("layout preview schema compile error = %v", err)
	}

	cases := []struct {
		name      string
		commandID string
		clientID  string
		valid     bool
	}{
		{name: "Should accept a durable command without a client", commandID: "desktop.update", valid: true},
		{
			name:      "Should accept a client-local desktop switch with a client",
			commandID: "desktop.switch",
			clientID:  "client-a",
			valid:     true,
		},
		{name: "Should reject a client-local desktop switch without a client", commandID: "desktop.switch"},
		{name: "Should reject a client-local window focus without a client", commandID: "window.focus"},
		{name: "Should reject a retired window zoom", commandID: "window.zoom", valid: false},
		{name: "Should reject retired window stack group", commandID: "window.stack.group", valid: false},
		{name: "Should reject retired window stack reorder", commandID: "window.stack.reorder", valid: false},
		{name: "Should reject retired window stack activation", commandID: "window.stack.set_active", valid: false},
		{name: "Should accept window pin", commandID: "window.pin", valid: true},
		{name: "Should accept window reopen", commandID: "window.reopen", valid: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			payload := map[string]any{
				"expected_revision": 1,
				"command_id":        tc.commandID,
				"payload":           map[string]any{},
			}
			if tc.clientID != "" {
				payload["client_id"] = tc.clientID
			}
			rawPayload, err := json.Marshal(payload)
			if err != nil {
				t.Fatalf("json.Marshal(layout preview input) error = %v", err)
			}
			instance, err := jsonschema.UnmarshalJSON(bytes.NewReader(rawPayload))
			if err != nil {
				t.Fatalf("layout preview instance parse error = %v", err)
			}
			err = compiled.Validate(instance)
			if tc.valid && err != nil {
				t.Fatalf("layout preview schema rejected %s: %v", rawPayload, err)
			}
			if !tc.valid && err == nil {
				t.Fatalf("layout preview schema accepted invalid payload %s", rawPayload)
			}
		})
	}
}

func assertWindowManagerResultSchemas(t *testing.T, commandRaw, previewRaw json.RawMessage) {
	t.Helper()
	type resultSchema struct {
		Properties map[string]json.RawMessage `json:"properties"`
		Required   []string                   `json:"required"`
	}
	var command resultSchema
	if err := json.Unmarshal(commandRaw, &command); err != nil {
		t.Fatalf("window manager command output schema unmarshal error = %v", err)
	}
	assertSchemaFields(t, "window manager command output", command, []string{
		"applied",
		"changes",
		"client",
		"command_id",
		"diagnostics",
		"rebased_from",
		"revision",
		"workspace_id",
	}, []string{"applied", "changes", "command_id", "diagnostics", "revision", "workspace_id"})
	assertWindowManagerChangesSchema(t, "window manager command output", command.Properties["changes"])

	var preview resultSchema
	if err := json.Unmarshal(previewRaw, &preview); err != nil {
		t.Fatalf("window manager preview output schema unmarshal error = %v", err)
	}
	assertSchemaFields(t, "window manager preview output", preview, []string{
		"changed",
		"changes",
		"client",
		"command_id",
		"diagnostics",
		"revision",
		"snapshot",
		"workspace_id",
	}, []string{"changed", "changes", "command_id", "diagnostics", "revision", "snapshot", "workspace_id"})
	assertWindowManagerChangesSchema(t, "window manager preview output", preview.Properties["changes"])
}

func assertWindowManagerChangesSchema(t *testing.T, owner string, raw json.RawMessage) {
	t.Helper()
	var changes struct {
		Properties map[string]json.RawMessage `json:"properties"`
		Required   []string                   `json:"required"`
	}
	if err := json.Unmarshal(raw, &changes); err != nil {
		t.Fatalf("%s changes schema unmarshal error = %v", owner, err)
	}
	assertSchemaFields(t, owner+" changes", changes, []string{
		"client_ids",
		"desktop_ids",
		"node_ids",
		"tab_ids",
		"tab_split",
		"tab_unsplit",
		"window_ids",
	}, nil)
}

func assertWindowManagerLayoutDocumentSchemas(t *testing.T, schemas ...json.RawMessage) {
	t.Helper()
	for _, raw := range schemas {
		var input struct {
			Properties map[string]json.RawMessage `json:"properties"`
		}
		if err := json.Unmarshal(raw, &input); err != nil {
			t.Fatalf("window manager layout input schema unmarshal error = %v", err)
		}
		var document struct {
			Properties map[string]json.RawMessage `json:"properties"`
		}
		if err := json.Unmarshal(input.Properties["document"], &document); err != nil {
			t.Fatalf("window manager layout document schema unmarshal error = %v", err)
		}
		var version struct {
			Enum []int `json:"enum"`
		}
		if err := json.Unmarshal(document.Properties["version"], &version); err != nil {
			t.Fatalf("window manager layout version schema unmarshal error = %v", err)
		}
		if !slices.Equal(version.Enum, []int{4, 5, int(windowmanager.SnapshotVersion)}) {
			t.Fatalf("window manager layout versions = %v, want 4, 5, 6", version.Enum)
		}
	}
}

func assertSchemaFields(
	t *testing.T,
	owner string,
	schema struct {
		Properties map[string]json.RawMessage `json:"properties"`
		Required   []string                   `json:"required"`
	},
	wantProperties []string,
	wantRequired []string,
) {
	t.Helper()
	properties := slices.Sorted(maps.Keys(schema.Properties))
	slices.Sort(schema.Required)
	if !slices.Equal(properties, wantProperties) {
		t.Fatalf("%s properties = %#v, want %#v", owner, properties, wantProperties)
	}
	if !slices.Equal(schema.Required, wantRequired) {
		t.Fatalf("%s required = %#v, want %#v", owner, schema.Required, wantRequired)
	}
}

func assertClosedObjectSchema(t *testing.T, owner string, schema nativeObjectSchema, wantKeys []string) {
	t.Helper()
	if schema.Type != "object" || schema.AdditionalProperties == nil || *schema.AdditionalProperties {
		t.Fatalf("%s = %#v, want closed object", owner, schema)
	}
	gotKeys := slices.Sorted(maps.Keys(schema.Properties))
	if !slices.Equal(gotKeys, wantKeys) {
		t.Fatalf("%s properties = %#v, want %#v", owner, gotKeys, wantKeys)
	}
}

func decodeNativeObjectSchema(
	t *testing.T,
	descriptor toolspkg.Descriptor,
	property string,
) nativeObjectSchema {
	t.Helper()
	var input nativeObjectSchema
	if err := json.Unmarshal(descriptor.InputSchema, &input); err != nil {
		t.Fatalf("%s input schema unmarshal error = %v", descriptor.ID, err)
	}
	raw, ok := input.Properties[property]
	if !ok {
		t.Fatalf("%s input schema omits %s", descriptor.ID, property)
	}
	return decodeRawNativeObjectSchema(t, descriptor.ID.String()+" "+property, raw)
}

func decodeRawNativeObjectSchema(t *testing.T, owner string, raw json.RawMessage) nativeObjectSchema {
	t.Helper()
	var schema nativeObjectSchema
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatalf("%s schema unmarshal error = %v", owner, err)
	}
	return schema
}

func assertNativeLoopEnvironmentSchema(t *testing.T, owner string, raw json.RawMessage) {
	t.Helper()
	environment := decodeRawNativeObjectSchema(t, owner+" environment", raw)
	assertClosedObjectSchema(
		t,
		owner+" environment",
		environment,
		[]string{"directory", "mode", "worktree_ref"},
	)
	if !slices.Equal(environment.Required, []string{"mode"}) {
		t.Fatalf("%s environment required = %#v, want mode", owner, environment.Required)
	}
	assertStringEnumSchema(
		t,
		owner+" environment.mode",
		environment.Properties["mode"],
		[]string{"root", "worktree", "per_run", "directory"},
	)
}

func assertNativeLoopRuntimeRulesSchema(
	t *testing.T,
	descriptor toolspkg.Descriptor,
	raw json.RawMessage,
) {
	t.Helper()
	compiled := compileNativeSchema(t, descriptor, raw, "runtime_rules")
	for _, testCase := range []struct {
		name         string
		payload      string
		valid        bool
		matchesKind  func(jsonschema.ErrorKind) bool
		expectedKind string
	}{
		{
			name:    "Should accept an exact ID rule",
			payload: `[{"match":{"id":"task_01"},"runtime":{"provider":"codex"}}]`,
			valid:   true,
		},
		{
			name:    "Should accept a type rule",
			payload: `[{"match":{"type":"frontend"},"runtime":{"model":"gpt-5.6-sol"}}]`,
			valid:   true,
		},
		{
			name:    "Should accept a complexity rule",
			payload: `[{"match":{"complexity":"high"},"runtime":{"reasoning":"high"}}]`,
			valid:   true,
		},
		{
			name: "Should accept a type and complexity rule with every runtime field",
			payload: `[{"match":{"type":"frontend","complexity":"high"},` +
				`"runtime":{"provider":"codex","model":"gpt-5.6-sol",` +
				`"reasoning":"high","speed":"fast"}}]`,
			valid: true,
		},
		{
			name:         "Should reject an empty matcher",
			payload:      `[{"match":{},"runtime":{"provider":"codex"}}]`,
			matchesKind:  validationErrorKindIsOneOf,
			expectedKind: "oneOf",
		},
		{
			name:         "Should reject an ID and type collision",
			payload:      `[{"match":{"id":"task_01","type":"frontend"},"runtime":{"provider":"codex"}}]`,
			matchesKind:  validationErrorKindIsOneOf,
			expectedKind: "oneOf",
		},
		{
			name:         "Should reject an ID and complexity collision",
			payload:      `[{"match":{"id":"task_01","complexity":"high"},"runtime":{"provider":"codex"}}]`,
			matchesKind:  validationErrorKindIsOneOf,
			expectedKind: "oneOf",
		},
		{
			name: "Should reject all matcher fields together",
			payload: `[{"match":{"id":"task_01","type":"frontend","complexity":"high"},` +
				`"runtime":{"provider":"codex"}}]`,
			matchesKind:  validationErrorKindIsOneOf,
			expectedKind: "oneOf",
		},
		{
			name:         "Should reject an empty runtime",
			payload:      `[{"match":{"type":"frontend"},"runtime":{}}]`,
			matchesKind:  validationErrorKindIsAnyOf,
			expectedKind: "anyOf",
		},
		{
			name:         "Should reject unknown matcher fields",
			payload:      `[{"match":{"domain":"frontend"},"runtime":{"provider":"codex"}}]`,
			matchesKind:  validationErrorKindIsAdditionalProperties,
			expectedKind: "additionalProperties",
		},
		{
			name:         "Should reject unknown runtime fields",
			payload:      `[{"match":{"type":"frontend"},"runtime":{"effort":"high"}}]`,
			matchesKind:  validationErrorKindIsAdditionalProperties,
			expectedKind: "additionalProperties",
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			instance, err := jsonschema.UnmarshalJSON(strings.NewReader(testCase.payload))
			if err != nil {
				t.Fatalf("%s runtime_rules payload parse error = %v", descriptor.ID, err)
			}
			err = compiled.Validate(instance)
			if testCase.valid {
				if err != nil {
					t.Fatalf("%s runtime_rules schema rejected %s: %v", descriptor.ID, testCase.payload, err)
				}
				return
			}
			if err == nil {
				t.Fatalf("%s runtime_rules schema accepted invalid payload %s", descriptor.ID, testCase.payload)
			}
			validationErr, ok := errors.AsType[*jsonschema.ValidationError](err)
			if !ok {
				t.Fatalf("%s validation error = %T, want *jsonschema.ValidationError", descriptor.ID, err)
			}
			if !validationErrorContainsKind(validationErr, testCase.matchesKind) {
				t.Fatalf(
					"%s validation cause = %#v, want %s",
					descriptor.ID,
					validationErr,
					testCase.expectedKind,
				)
			}
		})
	}
}

func assertStringEnumSchema(t *testing.T, owner string, raw json.RawMessage, want []string) {
	t.Helper()
	var schema nativeObjectSchema
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatalf("%s schema unmarshal error = %v", owner, err)
	}
	if schema.Type != "string" || !slices.Equal(schema.Enum, want) {
		t.Fatalf("%s schema = %#v, want string enum %#v", owner, schema, want)
	}
}

// assertSchemaDeclaresPayload fails when a Go payload type can emit JSON its declared output
// schema rejects. MCP clients validate structured results against the advertised schema, so a
// field or enum value added to the payload type must reach the schema in the same change.
func assertSchemaDeclaresPayload(t *testing.T, owner string, raw json.RawMessage, typ reflect.Type) {
	t.Helper()
	var schema map[string]any
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatalf("%s schema unmarshal error = %v", owner, err)
	}
	assertSchemaNodeDeclaresType(t, owner, schema, typ)
}

func assertSchemaNodeDeclaresType(t *testing.T, owner string, schema map[string]any, typ reflect.Type) {
	t.Helper()
	for typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}
	if typ.Implements(reflect.TypeFor[json.Marshaler]()) ||
		reflect.PointerTo(typ).Implements(reflect.TypeFor[json.Marshaler]()) {
		return
	}
	switch typ.Kind() {
	case reflect.Struct:
		properties, _ := schema["properties"].(map[string]any)
		closed := schema["additionalProperties"] == false
		fields := payloadJSONFields(typ)
		for name, field := range fields {
			child, declared := properties[name].(map[string]any)
			if !declared {
				if closed {
					t.Errorf("%s: %s emits %q, which the closed schema does not declare", owner, typ, name)
				}
				continue
			}
			assertSchemaNodeDeclaresType(t, owner+"."+name, child, field.Type)
		}
		required, _ := schema["required"].([]any)
		for _, value := range required {
			name, _ := value.(string)
			field, ok := fields[name]
			switch {
			case !ok:
				t.Errorf("%s: schema requires %q, which %s never emits", owner, name, typ)
			case field.optional:
				t.Errorf("%s: schema requires %q, which %s omits when empty", owner, name, typ)
			}
		}
	case reflect.Slice, reflect.Array:
		if items, ok := schema["items"].(map[string]any); ok {
			assertSchemaNodeDeclaresType(t, owner+"[]", items, typ.Elem())
		}
	case reflect.String:
		if typ.PkgPath() == "" {
			return
		}
		values := namedStringConstants(t, typ)
		if len(values) == 0 {
			return
		}
		// A named string type with constants is a closed vocabulary: the schema enum must list
		// exactly those values, neither dropping one nor allowing one the daemon never emits.
		enum, _ := schema["enum"].([]any)
		declared := make([]string, 0, len(enum))
		for _, value := range enum {
			text, _ := value.(string)
			declared = append(declared, text)
		}
		slices.Sort(declared)
		if !slices.Equal(declared, values) {
			t.Errorf("%s: schema enum %v, want exactly the %s values %v", owner, declared, typ, values)
		}
	default:
	}
}

type payloadJSONField struct {
	Type     reflect.Type
	optional bool
}

func payloadJSONFields(typ reflect.Type) map[string]payloadJSONField {
	fields := make(map[string]payloadJSONField, typ.NumField())
	for field := range typ.Fields() {
		if !field.IsExported() {
			continue
		}
		tag := field.Tag.Get("json")
		if tag == "-" {
			continue
		}
		name, options, _ := strings.Cut(tag, ",")
		if field.Anonymous && name == "" {
			embedded := field.Type
			if embedded.Kind() == reflect.Pointer {
				embedded = embedded.Elem()
			}
			maps.Copy(fields, payloadJSONFields(embedded))
			continue
		}
		if name == "" {
			name = field.Name
		}
		optional := slices.ContainsFunc(strings.Split(options, ","), func(option string) bool {
			return option == "omitempty" || option == "omitzero"
		})
		fields[name] = payloadJSONField{Type: field.Type, optional: optional}
	}
	return fields
}

// namedStringConstants returns the string constants the type checker assigns to a named type,
// so a new constant reaches the enum check without a hand-maintained list, whatever its form.
func namedStringConstants(t *testing.T, typ reflect.Type) []string {
	t.Helper()
	return packageStringConstants(t, typ.PkgPath(), typ.Name())
}

var typeCheckedPackages sync.Map // package path -> *types.Package

func packageStringConstants(t *testing.T, pkgPath string, typeName string) []string {
	t.Helper()
	scope := typeCheckedPackage(t, pkgPath).Scope()
	values := make([]string, 0)
	for _, name := range scope.Names() {
		value, ok := scope.Lookup(name).(*types.Const)
		if !ok || value.Val().Kind() != constant.String {
			continue
		}
		named, ok := types.Unalias(value.Type()).(*types.Named)
		if !ok || named.Obj().Pkg() == nil || named.Obj().Pkg().Path() != pkgPath || named.Obj().Name() != typeName {
			continue
		}
		values = append(values, constant.StringVal(value.Val()))
	}
	slices.Sort(values)
	return slices.Compact(values)
}

func typeCheckedPackage(t *testing.T, pkgPath string) *types.Package {
	t.Helper()
	if cached, ok := typeCheckedPackages.Load(pkgPath); ok {
		return cached.(*types.Package)
	}
	loaded, err := packages.Load(&packages.Config{Mode: packages.NeedName | packages.NeedTypes}, pkgPath)
	if err != nil {
		t.Fatalf("load %s: %v", pkgPath, err)
	}
	if len(loaded) != 1 || len(loaded[0].Errors) > 0 || loaded[0].Types == nil {
		t.Fatalf("load %s: %d packages, errors %v", pkgPath, len(loaded), packages.PrintErrors(loaded))
	}
	cached, _ := typeCheckedPackages.LoadOrStore(pkgPath, loaded[0].Types)
	return cached.(*types.Package)
}

func TestPackageStringConstants(t *testing.T) {
	t.Parallel()

	t.Run("Should read every constant form the type checker assigns to a named string type", func(t *testing.T) {
		t.Parallel()
		got := packageStringConstants(
			t,
			"github.com/compozy/compozy/internal/tools/builtin/testdata/driftconst",
			"Kind",
		)
		want := []string{"alias-typed", "converted", "explicit", "joined"}
		if !slices.Equal(got, want) {
			t.Fatalf("Kind constants = %v, want %v", got, want)
		}
	})
}

func TestTerminalDescriptorsShouldKeepObserveOnlyAgentsReadOnly(t *testing.T) { // IT-026
	t.Parallel()

	descriptors := descriptorMap(terminalDescriptors())
	readIDs := []toolspkg.ToolID{
		toolspkg.ToolIDTerminalList,
		toolspkg.ToolIDTerminalRead,
		toolspkg.ToolIDTerminalWait,
	}
	patterns := make([]toolspkg.ToolPattern, 0, len(readIDs))
	for _, id := range readIDs {
		pattern, err := toolspkg.ParseToolPattern(id.String())
		if err != nil {
			t.Fatalf("ParseToolPattern(%s) error = %v", id, err)
		}
		patterns = append(patterns, pattern)
	}
	universe := make([]toolspkg.ToolID, 0, len(descriptors))
	for id := range descriptors {
		universe = append(universe, id)
	}
	evaluator, err := toolspkg.NewEffectivePolicyEvaluator(toolspkg.PolicyInputs{
		SystemPermissionMode: toolspkg.PermissionModeApproveAll,
		Agent:                toolspkg.AgentToolPolicy{Tools: patterns},
	}, toolspkg.ToolsetCatalog{}, universe)
	if err != nil {
		t.Fatalf("NewEffectivePolicyEvaluator() error = %v", err)
	}

	for _, id := range readIDs {
		descriptor := descriptors[id]
		if !slices.Equal(descriptor.Backend.RequiresCapabilities, []string{terminalObserveCapability}) {
			t.Fatalf(
				"%s capabilities = %#v, want [%q]",
				id,
				descriptor.Backend.RequiresCapabilities,
				terminalObserveCapability,
			)
		}
		decision, evaluateErr := evaluator.Evaluate(t.Context(), toolspkg.Scope{}, descriptor)
		if evaluateErr != nil {
			t.Fatalf("Evaluate(%s) error = %v", id, evaluateErr)
		}
		if !decision.Callable {
			t.Fatalf("Evaluate(%s).Callable = false, want observe-only access: %#v", id, decision)
		}
	}

	execDescriptor := descriptors[toolspkg.ToolIDTerminalExec]
	if !slices.Equal(execDescriptor.Backend.RequiresCapabilities, []string{terminalExecCapability}) {
		t.Fatalf(
			"%s capabilities = %#v, want [%q]",
			toolspkg.ToolIDTerminalExec,
			execDescriptor.Backend.RequiresCapabilities,
			terminalExecCapability,
		)
	}
	decision, err := evaluator.Evaluate(t.Context(), toolspkg.Scope{}, execDescriptor)
	if err != nil {
		t.Fatalf("Evaluate(%s) error = %v", toolspkg.ToolIDTerminalExec, err)
	}
	if decision.Callable || !slices.Contains(decision.ReasonCodes, toolspkg.ReasonPolicyDenied) {
		t.Fatalf("Evaluate(%s) decision = %#v, want policy denial", toolspkg.ToolIDTerminalExec, decision)
	}
}

func TestBuiltinNativeWorkspaceInputContract(t *testing.T) {
	t.Parallel()

	for _, descriptor := range NativeDescriptors() {
		t.Run("Should preserve the canonical workspace input contract for "+descriptor.ID.String(), func(t *testing.T) {
			t.Parallel()

			assertNativeWorkspaceInputSchema(t, descriptor.ID.String(), descriptor.InputSchema)
		})
	}
}

func assertNativeWorkspaceInputSchema(t *testing.T, owner string, raw json.RawMessage) {
	t.Helper()

	trimmed := bytes.TrimSpace(raw)
	if bytes.Equal(trimmed, []byte("true")) || bytes.Equal(trimmed, []byte("false")) {
		return
	}
	var schema struct {
		Required   []string                   `json:"required"`
		Properties map[string]json.RawMessage `json:"properties"`
		AllOf      []json.RawMessage          `json:"allOf"`
		AnyOf      []json.RawMessage          `json:"anyOf"`
		OneOf      []json.RawMessage          `json:"oneOf"`
		Items      json.RawMessage            `json:"items"`
	}
	if err := json.Unmarshal(trimmed, &schema); err != nil {
		t.Fatalf("json.Unmarshal(%s schema) error = %v", owner, err)
	}
	for _, legacy := range []string{"workspace_id", "workspace_root"} {
		if _, ok := schema.Properties[legacy]; ok && !nativeWorkspaceContractFieldAllowed(owner, legacy) {
			t.Fatalf("%s properties include legacy workspace field %q", owner, legacy)
		}
	}
	if slices.Contains(schema.Required, "workspace") {
		t.Fatalf("%s requires workspace even though dispatch can bind caller scope", owner)
	}
	for name, property := range schema.Properties {
		assertNativeWorkspaceInputSchema(t, owner+"."+name, property)
	}
	for keyword, branches := range map[string][]json.RawMessage{
		"allOf": schema.AllOf,
		"anyOf": schema.AnyOf,
		"oneOf": schema.OneOf,
	} {
		for index, branch := range branches {
			assertNativeWorkspaceInputSchema(t, fmt.Sprintf("%s.%s[%d]", owner, keyword, index), branch)
		}
	}
	if len(bytes.TrimSpace(schema.Items)) > 0 {
		assertNativeWorkspaceInputSchema(t, owner+".items", schema.Items)
	}
}

func nativeWorkspaceContractFieldAllowed(owner string, field string) bool {
	if field != "workspace_id" {
		return false
	}
	switch owner {
	case "compozy__layout_apply.document",
		"compozy__layout_validate.document":
		return true
	default:
		return false
	}
}

func TestBuiltinToolsetCatalog(t *testing.T) {
	t.Parallel()

	t.Run("Should expand built-in toolsets into canonical MVP tools", func(t *testing.T) {
		t.Parallel()

		descriptors := NativeDescriptors()
		universe := make([]toolspkg.ToolID, 0, len(descriptors))
		for _, descriptor := range descriptors {
			universe = append(universe, descriptor.ID)
		}
		catalog, err := ToolsetCatalog()
		if err != nil {
			t.Fatalf("ToolsetCatalog() error = %v", err)
		}

		bootstrap, err := catalog.Expand(toolspkg.ToolsetIDBootstrap, universe)
		if err != nil {
			t.Fatalf("Expand(bootstrap) error = %v", err)
		}
		if want := []toolspkg.ToolID{
			toolspkg.ToolIDToolArtifactRead,
			toolspkg.ToolIDToolCall,
			toolspkg.ToolIDToolInfo,
			toolspkg.ToolIDToolList,
			toolspkg.ToolIDToolSearch,
		}; !slices.Equal(
			bootstrap,
			want,
		) {
			t.Fatalf("bootstrap expansion = %#v, want %#v", bootstrap, want)
		}

		artifacts, err := catalog.Expand(toolspkg.ToolsetIDToolArtifacts, universe)
		if err != nil {
			t.Fatalf("Expand(tool artifacts) error = %v", err)
		}
		if want := []toolspkg.ToolID{toolspkg.ToolIDToolArtifactRead}; !slices.Equal(artifacts, want) {
			t.Fatalf("tool artifact expansion = %#v, want %#v", artifacts, want)
		}

		approvals, err := catalog.Expand(toolspkg.ToolsetIDToolApprovals, universe)
		if err != nil {
			t.Fatalf("Expand(tool approvals) error = %v", err)
		}
		if want := []toolspkg.ToolID{
			toolspkg.ToolIDToolApprovalsList,
			toolspkg.ToolIDToolApprovalsRevoke,
			toolspkg.ToolIDToolApprovalsSet,
		}; !slices.Equal(approvals, want) {
			t.Fatalf("tool approval expansion = %#v, want %#v", approvals, want)
		}

		clarify, err := catalog.Expand(toolspkg.ToolsetIDClarify, universe)
		if err != nil {
			t.Fatalf("Expand(clarify) error = %v", err)
		}
		if want := []toolspkg.ToolID{toolspkg.ToolIDClarify}; !slices.Equal(clarify, want) {
			t.Fatalf("clarify expansion = %#v, want %#v", clarify, want)
		}

		sessions, err := catalog.Expand(toolspkg.ToolsetIDSessions, universe)
		if err != nil {
			t.Fatalf("Expand(sessions) error = %v", err)
		}
		if !slices.Contains(sessions, toolspkg.ToolIDSessionList) ||
			!slices.Contains(sessions, toolspkg.ToolIDSessionSearchAll) ||
			!slices.Contains(sessions, toolspkg.ToolIDSessionArchive) ||
			!slices.Contains(sessions, toolspkg.ToolIDSessionUnarchive) ||
			!slices.Contains(sessions, toolspkg.ToolIDSessionPin) ||
			!slices.Contains(sessions, toolspkg.ToolIDSessionUnpin) ||
			!slices.Contains(sessions, toolspkg.ToolIDSessionRename) ||
			!slices.Contains(sessions, toolspkg.ToolIDSessionReparent) ||
			!slices.Contains(sessions, toolspkg.ToolIDSessionCreate) ||
			!slices.Contains(sessions, toolspkg.ToolIDSessionPrompt) ||
			!slices.Contains(sessions, toolspkg.ToolIDSessionCheckpoints) ||
			!slices.Contains(sessions, toolspkg.ToolIDSessionCheckpointsRecover) ||
			!slices.Contains(sessions, toolspkg.ToolIDSessionRewindPreview) ||
			!slices.Contains(sessions, toolspkg.ToolIDSessionRewind) ||
			!slices.Contains(sessions, toolspkg.ToolIDSessionContinue) ||
			!slices.Contains(sessions, toolspkg.ToolIDSessionFork) ||
			!slices.Contains(sessions, toolspkg.ToolIDSessionInputsList) ||
			!slices.Contains(sessions, toolspkg.ToolIDSessionInputReplace) ||
			!slices.Contains(sessions, toolspkg.ToolIDSessionInputCancel) ||
			!slices.Contains(sessions, toolspkg.ToolIDSessionInputPromote) ||
			!slices.Contains(sessions, toolspkg.ToolIDSessionDescribe) ||
			!slices.Contains(sessions, toolspkg.ToolIDSessionHealth) ||
			!slices.Contains(sessions, toolspkg.ToolIDNotify) ||
			!slices.Contains(sessions, toolspkg.ToolIDSessionWait) ||
			!slices.Contains(sessions, toolspkg.ToolIDMonitorCreate) ||
			!slices.Contains(sessions, toolspkg.ToolIDMonitorList) ||
			!slices.Contains(sessions, toolspkg.ToolIDMonitorCancel) ||
			!slices.Contains(sessions, toolspkg.ToolIDSessionSpawn) ||
			!slices.Contains(sessions, toolspkg.ToolIDSessionStop) ||
			!slices.Contains(sessions, toolspkg.ToolIDApprovalList) ||
			!slices.Contains(sessions, toolspkg.ToolIDApprovalCancel) ||
			!slices.Contains(sessions, toolspkg.ToolIDSessionApprove) ||
			!slices.Contains(sessions, toolspkg.ToolIDSessionClarifyAnswer) ||
			!slices.Contains(sessions, toolspkg.ToolIDSessionPromptCancel) {
			t.Fatalf("sessions toolset expansion = %#v, want session read and mutation tools", sessions)
		}

		agents, err := catalog.Expand(toolspkg.ToolsetIDAgents, universe)
		if err != nil || !slices.Contains(agents, toolspkg.ToolIDAgentInstanceUnarchive) {
			t.Fatalf("agents expansion = %v, %v", agents, err)
		}

		authoredContext, err := catalog.Expand(toolspkg.ToolsetIDAuthoredContext, universe)
		if err != nil {
			t.Fatalf("Expand(authored_context) error = %v", err)
		}
		if want := []toolspkg.ToolID{
			toolspkg.ToolIDAgentActivity,
			toolspkg.ToolIDAgentDeliveries,
			toolspkg.ToolIDAgentHeartbeatSources,
			toolspkg.ToolIDAgentHeartbeatStatus,
			toolspkg.ToolIDAgentHeartbeatWake,
			toolspkg.ToolIDAgentInstanceAlwaysAsk,
			toolspkg.ToolIDAgentInstanceArchive,
			toolspkg.ToolIDAgentInstanceAway,
			toolspkg.ToolIDAgentInstanceCheck,
			toolspkg.ToolIDAgentInstanceCheckIns,
			toolspkg.ToolIDAgentInstanceChecks,
			toolspkg.ToolIDAgentInstanceClearMain,
			toolspkg.ToolIDAgentInstanceCreate,
			toolspkg.ToolIDAgentInstanceDayCards,
			toolspkg.ToolIDAgentInstanceDecisions,
			toolspkg.ToolIDAgentInstanceEnsureMain,
			toolspkg.ToolIDAgentInstanceGet,
			toolspkg.ToolIDAgentInstanceGoals,
			toolspkg.ToolIDAgentInstanceList,
			toolspkg.ToolIDAgentInstanceMovePropose,
			toolspkg.ToolIDAgentInstanceMoveStatus,
			toolspkg.ToolIDAgentInstanceSeen,
			toolspkg.ToolIDAgentInstanceOccurrence,
			toolspkg.ToolIDAgentInstancePause,
			toolspkg.ToolIDAgentInstanceProposalDismiss,
			toolspkg.ToolIDAgentInstanceProposalKinds,
			toolspkg.ToolIDAgentInstanceProposalPick,
			toolspkg.ToolIDAgentInstanceProposalSnooze,
			toolspkg.ToolIDAgentInstanceProposalUnsnooze,
			toolspkg.ToolIDAgentInstanceQuietCheckIns,
			toolspkg.ToolIDAgentInstanceReports,
			toolspkg.ToolIDAgentInstanceResume,
			toolspkg.ToolIDAgentInstanceSkillAutoApprove,
			toolspkg.ToolIDAgentInstanceUnarchive,
			toolspkg.ToolIDCaseConclude,
			toolspkg.ToolIDCaseEvents,
			toolspkg.ToolIDCaseGet,
			toolspkg.ToolIDCaseList,
			toolspkg.ToolIDFollowUpAdd, toolspkg.ToolIDFollowUpList, toolspkg.ToolIDFollowUpUpdate,
			toolspkg.ToolIDOperationList, toolspkg.ToolIDOperationResolve,
			toolspkg.ToolIDSessionHealth,
		}; !slices.Equal(authoredContext, want) {
			t.Fatalf("authored context expansion = %#v, want %#v", authoredContext, want)
		}

		workspace, err := catalog.Expand(toolspkg.ToolsetIDWorkspace, universe)
		if err != nil {
			t.Fatalf("Expand(workspace) error = %v", err)
		}
		if !slices.Contains(workspace, toolspkg.ToolIDWorkspaceList) ||
			!slices.Contains(workspace, toolspkg.ToolIDAgentList) ||
			!slices.Contains(workspace, toolspkg.ToolIDWorkspaceDescribe) ||
			!slices.Contains(workspace, toolspkg.ToolIDAgentCreate) ||
			slices.Contains(workspace, toolspkg.ToolID("compozy__workspace_remove")) {
			t.Fatalf("workspace toolset expansion = %#v, want workspace read + agent authoring tools", workspace)
		}

		providerModels, err := catalog.Expand(toolspkg.ToolsetIDProviderModels, universe)
		if err != nil {
			t.Fatalf("Expand(provider_models) error = %v", err)
		}
		if want := []toolspkg.ToolID{
			toolspkg.ToolIDProviderModelsCurate,
			toolspkg.ToolIDProviderModelsList,
			toolspkg.ToolIDProviderModelsRefresh,
			toolspkg.ToolIDProviderModelsStatus,
		}; !slices.Equal(providerModels, want) {
			t.Fatalf("provider models expansion = %#v, want %#v", providerModels, want)
		}

		observe, err := catalog.Expand(toolspkg.ToolsetIDObserve, universe)
		if err != nil {
			t.Fatalf("Expand(observe) error = %v", err)
		}
		if !slices.Contains(observe, toolspkg.ToolIDListLogs) ||
			!slices.Contains(observe, toolspkg.ToolIDObserveMetrics) ||
			slices.Contains(observe, toolspkg.ToolID("compozy__observe_delete")) {
			t.Fatalf("observe toolset expansion = %#v, want read-only observe tools", observe)
		}

		config, err := catalog.Expand(toolspkg.ToolsetIDConfig, universe)
		if err != nil {
			t.Fatalf("Expand(config) error = %v", err)
		}
		if !slices.Contains(config, toolspkg.ToolIDConfigSet) ||
			!slices.Contains(config, toolspkg.ToolIDConfigUnset) {
			t.Fatalf("config toolset expansion = %#v, want mutable config tools", config)
		}

		hooks, err := catalog.Expand(toolspkg.ToolsetIDHooks, universe)
		if err != nil {
			t.Fatalf("Expand(hooks) error = %v", err)
		}
		if !slices.Contains(hooks, toolspkg.ToolIDHooksCreate) ||
			!slices.Contains(hooks, toolspkg.ToolIDHooksDisable) {
			t.Fatalf("hooks toolset expansion = %#v, want mutable hook tools", hooks)
		}

		automation, err := catalog.Expand(toolspkg.ToolsetIDAutomation, universe)
		if err != nil {
			t.Fatalf("Expand(automation) error = %v", err)
		}
		if !slices.Contains(automation, toolspkg.ToolIDAutomationJobsCreate) ||
			!slices.Contains(automation, toolspkg.ToolIDAutomationRunsGet) ||
			slices.Contains(automation, toolspkg.ToolID("compozy__automation_webhook_secret_set")) {
			t.Fatalf("automation toolset expansion = %#v, want bounded automation tools", automation)
		}

		loops, err := catalog.Expand(toolspkg.ToolsetIDLoops, universe)
		if err != nil {
			t.Fatalf("Expand(loops) error = %v", err)
		}
		if !slices.Contains(loops, toolspkg.ToolIDLoopRun) ||
			!slices.Contains(loops, toolspkg.ToolIDLoopApprove) ||
			!slices.Contains(loops, toolspkg.ToolIDGoalControl) ||
			!slices.Contains(loops, toolspkg.ToolIDGoalGet) ||
			!slices.Contains(loops, toolspkg.ToolIDGoalReport) ||
			!slices.Contains(loops, toolspkg.ToolIDLoopTurns) ||
			slices.Contains(loops, toolspkg.ToolID("compozy__loop_edit")) {
			t.Fatalf("loops toolset expansion = %#v, want bounded loop tools without edit", loops)
		}

		extensions, err := catalog.Expand(toolspkg.ToolsetIDExtensions, universe)
		if err != nil {
			t.Fatalf("Expand(extensions) error = %v", err)
		}
		if !slices.Contains(extensions, toolspkg.ToolIDExtensionsInstall) ||
			!slices.Contains(extensions, toolspkg.ToolIDExtensionsRemove) ||
			slices.Contains(extensions, toolspkg.ToolID("compozy__extensions_trust_root_set")) {
			t.Fatalf("extensions toolset expansion = %#v, want bounded extension lifecycle tools", extensions)
		}

		marketplace, err := catalog.Expand(toolspkg.ToolsetIDMarketplace, universe)
		if err != nil {
			t.Fatalf("Expand(marketplace) error = %v", err)
		}
		if !slices.Equal(
			marketplace,
			[]toolspkg.ToolID{
				toolspkg.ToolIDMarketplaceCategories,
				toolspkg.ToolIDMarketplaceSearch,
				toolspkg.ToolIDMarketplaceSources,
			},
		) {
			t.Fatalf("marketplace toolset expansion = %#v, want marketplace search and sources", marketplace)
		}

		resourceTools, err := catalog.Expand(toolspkg.ToolsetIDResources, universe)
		if err != nil {
			t.Fatalf("Expand(resources) error = %v", err)
		}
		if !slices.Contains(resourceTools, toolspkg.ToolIDResourcesList) ||
			!slices.Contains(resourceTools, toolspkg.ToolIDResourcesSnapshot) ||
			slices.Contains(resourceTools, toolspkg.ToolID("compozy__resource_list")) {
			t.Fatalf("resources toolset expansion = %#v, want plural desired-state resource tools", resourceTools)
		}

		terminalTools, err := catalog.Expand(toolspkg.ToolsetIDTerminal, universe)
		if err != nil {
			t.Fatalf("Expand(terminal) error = %v", err)
		}
		if want := []toolspkg.ToolID{
			toolspkg.ToolIDTerminalClose,
			toolspkg.ToolIDTerminalExec,
			toolspkg.ToolIDTerminalList,
			toolspkg.ToolIDTerminalOpen,
			toolspkg.ToolIDTerminalRead,
			toolspkg.ToolIDTerminalRequestInput,
			toolspkg.ToolIDTerminalSignal,
			toolspkg.ToolIDTerminalWait,
			toolspkg.ToolIDTerminalWrite,
		}; !slices.Equal(terminalTools, want) {
			t.Fatalf("terminal expansion = %#v, want %#v", terminalTools, want)
		}

		windowManagerTools, err := catalog.Expand(toolspkg.ToolsetIDWindowManager, universe)
		if err != nil {
			t.Fatalf("Expand(window_manager) error = %v", err)
		}
		if want := windowManagerExpectedToolIDs(); !slices.Equal(windowManagerTools, want) {
			t.Fatalf("window-manager expansion = %#v, want %#v", windowManagerTools, want)
		}

		mcp, err := catalog.Expand(toolspkg.ToolsetIDMCP, universe)
		if err != nil {
			t.Fatalf("Expand(mcp) error = %v", err)
		}
		if want := []toolspkg.ToolID{
			toolspkg.ToolIDMCPAllow,
			toolspkg.ToolIDMCPImport,
			toolspkg.ToolIDMCPList,
			toolspkg.ToolIDMCPStatus,
		}; !slices.Equal(
			mcp,
			want,
		) {
			t.Fatalf("mcp expansion = %#v, want %#v", mcp, want)
		}

		mcpAuth, err := catalog.Expand(toolspkg.ToolsetIDMCPAuth, universe)
		if err != nil {
			t.Fatalf("Expand(mcp_auth) error = %v", err)
		}
		if want := []toolspkg.ToolID{toolspkg.ToolIDMCPAuthStatus}; !slices.Equal(mcpAuth, want) {
			t.Fatalf("mcp auth expansion = %#v, want %#v", mcpAuth, want)
		}
	})
}

func descriptorMap(descriptors []toolspkg.Descriptor) map[toolspkg.ToolID]toolspkg.Descriptor {
	values := make(map[toolspkg.ToolID]toolspkg.Descriptor, len(descriptors))
	for _, descriptor := range descriptors {
		values[descriptor.ID] = descriptor
	}
	return values
}

func windowManagerExpectedToolIDs() []toolspkg.ToolID {
	return []toolspkg.ToolID{
		toolspkg.ToolIDDesktopClients,
		toolspkg.ToolIDDesktopCreate,
		toolspkg.ToolIDDesktopDelete,
		toolspkg.ToolIDDesktopList,
		toolspkg.ToolIDDesktopReorder,
		toolspkg.ToolIDDesktopSwitch,
		toolspkg.ToolIDDesktopUpdate,
		toolspkg.ToolIDLayoutApply,
		toolspkg.ToolIDLayoutArrange,
		toolspkg.ToolIDLayoutBalance,
		toolspkg.ToolIDLayoutExport,
		toolspkg.ToolIDLayoutGet,
		toolspkg.ToolIDLayoutPreview,
		toolspkg.ToolIDLayoutRedo,
		toolspkg.ToolIDLayoutResize,
		toolspkg.ToolIDLayoutUndo,
		toolspkg.ToolIDLayoutValidate,
		toolspkg.ToolIDWindowActivate,
		toolspkg.ToolIDWindowClose,
		toolspkg.ToolIDWindowFocus,
		toolspkg.ToolIDWindowList,
		toolspkg.ToolIDWindowMove,
		toolspkg.ToolIDWindowNavigate,
		toolspkg.ToolIDWindowOpen,
		toolspkg.ToolIDWindowPin,
		toolspkg.ToolIDWindowReopen,
		toolspkg.ToolIDWindowReorder,
		toolspkg.ToolIDWindowSwap,
	}
}

func requireDescriptorRisk(
	t *testing.T,
	descriptor toolspkg.Descriptor,
	risk toolspkg.RiskClass,
	readOnly bool,
	destructive bool,
	openWorld bool,
) {
	t.Helper()

	if descriptor.Risk != risk ||
		descriptor.ReadOnly != readOnly ||
		descriptor.Destructive != destructive ||
		descriptor.OpenWorld != openWorld {
		t.Fatalf(
			"%s risk flags = (%s, read=%v, destructive=%v, open_world=%v), want (%s, read=%v, destructive=%v, open_world=%v)",
			descriptor.ID,
			descriptor.Risk,
			descriptor.ReadOnly,
			descriptor.Destructive,
			descriptor.OpenWorld,
			risk,
			readOnly,
			destructive,
			openWorld,
		)
	}
}

// UT-045: the native descriptor boundary enforces the public delegation input contract.
func TestSessionWorkLinkDescriptorSchemas(t *testing.T) {
	t.Parallel()
	// Invariant: both tools need a branch, a positive PR number, and no unknown properties.
	for _, id := range []toolspkg.ToolID{toolspkg.ToolIDSessionLink, toolspkg.ToolIDSessionUnlink} {
		t.Run("Should enforce the link input for "+string(id), func(t *testing.T) {
			t.Parallel()
			d := descriptorMap(NativeDescriptors())[id]
			schema := compileNativeSchema(t, d, d.InputSchema, "input")
			if err := schema.Validate(map[string]any{"branch": "topic", "pr_number": 7}); err != nil {
				t.Fatal(err)
			}
			for _, tc := range []struct {
				input map[string]any
				want  string
			}{
				{map[string]any{}, "branch"},
				{map[string]any{"branch": ""}, "minLength"},
				{map[string]any{"branch": "topic", "pr_number": 0}, "minimum"},
				{map[string]any{"branch": "topic", "extra": true}, "extra"},
			} {
				err := schema.Validate(tc.input)
				if err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Fatalf("Validate(%#v) error = %v, want %q", tc.input, err, tc.want)
				}
			}
		})
	}
}

func TestSubagentDescriptorSchemas(t *testing.T) {
	t.Run("Should retain public validation and idempotency metadata through descriptor conversion", func(t *testing.T) {
		t.Parallel()
		for _, descriptor := range subagentDescriptors() {
			want := descriptor.ID == toolspkg.ToolIDSubagentCapabilities ||
				descriptor.ID == toolspkg.ToolIDSubagentStatus
			got := descriptor.Tool().Descriptor()
			metadata := got.ExecutionMetadata()
			if metadata.InputErrorCode != toolspkg.ErrorCodeInvalidRequest || metadata.Idempotent != want {
				t.Fatalf("descriptor=%#v", got)
			}
		}
	})
	t.Run("Should enforce required task and closed enums", func(t *testing.T) {
		t.Parallel()
		d := descriptorMap(NativeDescriptors())[toolspkg.ToolIDSubagentDelegate]
		schema := compileNativeSchema(t, d, d.InputSchema, "input")
		for _, input := range []map[string]any{
			{}, {"task": ""}, {"task": "work", "mode": "poll"}, {"task": "work", "role": "owner"}, {"task": "work", "permission_mode": "admin"},
			{"task": "work", "target": map[string]any{"runtime_policy": "explicit"}},
			{"task": "work", "target": map[string]any{"unknown_field": true}},
		} {
			if err := schema.Validate(input); err == nil {
				t.Fatalf("accepted %#v", input)
			}
		}
		for _, policy := range []string{"inherit", "pinned"} {
			if err := schema.Validate(map[string]any{
				"task":   "work",
				"target": map[string]any{"agent": "reviewer", "runtime_policy": policy},
			}); err != nil {
				t.Fatalf("rejected runtime_policy=%s: %v", policy, err)
			}
		}
		for _, mode := range []string{"async", "wait"} {
			for _, role := range []string{"general", "implementation", "research", "review", "design", "test"} {
				for _, permission := range []string{"inherit", "deny-all", "approve-reads", "approve-edits", "auto", "approve-all"} {
					if err := schema.Validate(
						map[string]any{"task": "work", "mode": mode, "role": role, "permission_mode": permission},
					); err != nil {
						t.Fatal(err)
					}
				}
			}
		}
	})
}

// Invariant (#1200): at approve-edits and auto the exact set of builtin mutations
// that run without asking is a security boundary. A new builtin tool must be
// added here deliberately; owner: builtin catalog risk + native permission ceiling.
func TestBuiltinEditLevelAutoApprovals(t *testing.T) {
	t.Parallel()
	t.Run("Should run only the pinned coordination mutations unasked at approve-edits", func(t *testing.T) {
		t.Parallel()
		want := []string{
			"compozy__agent_draft_instructions",
			"compozy__agent_heartbeat_wake",
			"compozy__agent_instance_check",
			"compozy__agent_instance_checks",
			"compozy__agent_instance_ensure_main",
			"compozy__agent_instance_mark_seen",
			"compozy__agent_instance_pause",
			"compozy__agent_instance_skill_auto_approve",
			"compozy__agent_memory_add",
			"compozy__agent_memory_remove",
			"compozy__agent_memory_replace",
			"compozy__agent_skill_propose",
			"compozy__approval_cancel",
			"compozy__browser_close",
			"compozy__browser_control",
			"compozy__browser_reopen",
			"compozy__browser_request_login",
			"compozy__browser_save_screenshot",
			"compozy__case_conclude",
			"compozy__credential_cancel",
			"compozy__credential_request", // Only a person on an approval device can answer it.
			"compozy__desktop_create",
			"compozy__desktop_reorder",
			"compozy__desktop_switch",
			"compozy__desktop_update",
			"compozy__follow_up_add",
			"compozy__follow_up_update",
			"compozy__goal_control",
			"compozy__goal_report",
			"compozy__layout_arrange",
			"compozy__layout_balance",
			"compozy__layout_redo",
			"compozy__layout_resize",
			"compozy__layout_undo",
			"compozy__monitor_cancel",
			"compozy__monitor_create",
			"compozy__notify",
			"compozy__operation_resolve",
			"compozy__session_compact",
			"compozy__session_computer_move_propose",
			"compozy__session_continue",
			"compozy__session_create",
			"compozy__session_folder_create",
			"compozy__session_folder_delete",
			"compozy__session_folder_rename",
			"compozy__session_folder_reorder",
			"compozy__session_fork",
			"compozy__session_input_promote",
			"compozy__session_input_replace",
			"compozy__session_inputs_clear",
			"compozy__session_label_manage",
			"compozy__session_labels_update",
			"compozy__session_link",
			"compozy__session_mark_seen",
			"compozy__session_mark_seen_batch",
			"compozy__session_move",
			"compozy__session_pin",
			"compozy__session_prompt",
			"compozy__session_prompt_cancel",
			"compozy__session_rename",
			"compozy__session_reorder",
			"compozy__session_resume_later",
			"compozy__session_runtime_clear",
			"compozy__session_runtime_set",
			"compozy__session_side_open",
			"compozy__session_side_promote",
			"compozy__session_spawn",
			"compozy__session_unarchive",
			"compozy__session_unlink",
			"compozy__session_unpin",
			"compozy__session_worktree_bind",
			"compozy__session_worktree_unbind",
			"compozy__subagent_cancel",
			"compozy__subagent_delegate",
			"compozy__subagent_rename",
			"compozy__subagent_status",
			"compozy__subagent_unarchive",
			"compozy__terminal_request_input",
			"compozy__tool_call", // Only the target can execute. Its own approval policy still applies.
			"compozy__window_activate",
			"compozy__window_focus",
			"compozy__window_move",
			"compozy__window_navigate",
			"compozy__window_open",
			"compozy__window_pin",
			"compozy__window_reopen",
			"compozy__window_reorder",
			"compozy__window_swap",
			"compozy__workspace_folder_create",
			"compozy__workspace_folder_delete",
			"compozy__workspace_folder_rename",
			"compozy__workspace_folder_reorder",
			"compozy__workspace_move",
			"compozy__workspace_reorder",
			"compozy__workspace_unarchive",
			"compozy__worktree_create",
		}
		descriptors := NativeDescriptors()
		ids := make([]toolspkg.ToolID, 0, len(descriptors))
		for _, descriptor := range descriptors {
			ids = append(ids, descriptor.ID)
		}
		evaluator, err := toolspkg.NewEffectivePolicyEvaluator(toolspkg.PolicyInputs{
			SystemPermissionMode: toolspkg.PermissionModeApproveEdits, ApprovalAvailable: true,
		}, toolspkg.ToolsetCatalog{}, ids)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		var inspections []toolspkg.ToolID
		for _, descriptor := range descriptors {
			if descriptor.Risk == toolspkg.RiskRead {
				continue
			}
			decision, err := evaluator.Evaluate(t.Context(), toolspkg.Scope{}, descriptor)
			if err != nil {
				t.Fatal(err)
			}
			view := toolspkg.ToolView{Descriptor: descriptor, Decision: decision}
			if view.AllowsInspection(t.Context()) {
				inspections = append(inspections, descriptor.ID)
			}
			if decision.Callable && !decision.ApprovalRequired {
				got = append(got, descriptor.ID.String())
			}
		}
		// The daemon checks the bound URL or command before it permits an inspection.
		slices.Sort(inspections)
		wantInspections := []toolspkg.ToolID{
			toolspkg.ToolIDBrowserNavigate,
			toolspkg.ToolIDBrowserOpen,
			toolspkg.ToolIDTerminalExec,
		}
		if !slices.Equal(inspections, wantInspections) {
			t.Fatalf("inspection candidates = %v, want %v", inspections, wantInspections)
		}
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Fatalf("unasked builtin mutations at approve-edits changed:\ngot  %v\nwant %v", got, want)
		}
	})
	// Invariant: agents cannot grant source consent without operator approval in any mode.
	// Owner: native tool policy; canonical suite: builtin permission approvals.
	for _, mode := range []toolspkg.PermissionMode{
		toolspkg.PermissionModeDenyAll, toolspkg.PermissionModeApproveReads,
		toolspkg.PermissionModeApproveEdits, toolspkg.PermissionModeAuto, toolspkg.PermissionModeApproveAll,
	} {
		t.Run("Should require MCP consent approval at "+string(mode), func(t *testing.T) {
			t.Parallel()
			for _, available := range []bool{true, false} {
				evaluator, err := toolspkg.NewEffectivePolicyEvaluator(toolspkg.PolicyInputs{
					SystemPermissionMode: mode, ApprovalAvailable: available,
				}, toolspkg.ToolsetCatalog{}, []toolspkg.ToolID{toolspkg.ToolIDMCPAllow})
				if err != nil {
					t.Fatal(err)
				}
				for _, descriptor := range NativeDescriptors() {
					if descriptor.ID != toolspkg.ToolIDMCPAllow {
						continue
					}
					decision, err := evaluator.Evaluate(t.Context(), toolspkg.Scope{}, descriptor)
					if err != nil {
						t.Fatal(err)
					}
					if !decision.ApprovalRequired || decision.Callable != available {
						t.Fatalf("MCP consent decision with approval available=%v: %+v", available, decision)
					}
				}
			}
		})
	}
}

// TestAgentKindToolText verifies canonical kind enums and current descriptor text.
func TestAgentKindToolText(t *testing.T) {
	t.Run("Should enforce the current input contract", func(t *testing.T) {
		t.Parallel()

		for _, descriptor := range NativeDescriptors() {
			if descriptor.ID != toolspkg.ToolIDAgentCreate {
				text := descriptor.Description + string(descriptor.InputSchema) + string(descriptor.OutputSchema)
				if strings.Contains(strings.ToLower(text), "stays-on") || strings.Contains(text, "stays_on") ||
					strings.Contains(strings.ToLower(text), "stays on") {
					t.Fatalf("%s descriptor names the retired kind: %s", descriptor.ID, text)
				}
				continue
			}
			var schema struct {
				Properties map[string]struct {
					Enum        []string `json:"enum"`
					Description string   `json:"description"`
				} `json:"properties"`
			}
			if err := json.Unmarshal(descriptor.InputSchema, &schema); err != nil {
				t.Fatal(err)
			}
			kind := schema.Properties["kind"]
			if !slices.Equal(kind.Enum, []string{"on_demand", "always_on"}) ||
				!strings.Contains(kind.Description, "fixed at creation") {
				t.Fatalf("agent_create kind = %+v, want the two canonical kinds and identity description", kind)
			}
		}
	})
}

func TestCheckInWritableInventory(t *testing.T) {
	t.Run("Should confine native check-in writes to operator notifications [UT-005]", func(t *testing.T) {
		t.Parallel()
		classified := map[toolspkg.ToolID]bool{
			toolspkg.ToolIDFollowUpAdd:                        false,
			toolspkg.ToolIDFollowUpUpdate:                     false,
			toolspkg.ToolIDOperationResolve:                   false,
			toolspkg.ToolIDMCPAllow:                           false,
			toolspkg.ToolIDMCPImport:                          false,
			"compozy__agent_create":                           false,
			"compozy__case_conclude":                          false,
			"compozy__agent_draft_instructions":               false,
			"compozy__agent_heartbeat_wake":                   false,
			"compozy__agent_instance_archive":                 false,
			"compozy__agent_instance_unarchive":               false,
			"compozy__agent_instance_check":                   false,
			"compozy__agent_instance_skill_auto_approve":      false,
			"compozy__agent_instance_checks":                  false,
			"compozy__agent_instance_clear_main":              false,
			"compozy__agent_instance_create":                  false,
			"compozy__agent_instance_ensure_main":             false,
			"compozy__agent_instance_mark_seen":               false,
			"compozy__agent_instance_proposal_dismiss":        false,
			"compozy__agent_instance_proposal_pick":           false,
			"compozy__agent_instance_proposal_snooze":         false,
			"compozy__agent_instance_proposal_unsnooze":       false,
			"compozy__agent_instance_pause":                   false,
			"compozy__agent_instance_resume":                  false,
			"compozy__agent_memory_add":                       false,
			"compozy__agent_memory_remove":                    false,
			"compozy__agent_memory_replace":                   false,
			"compozy__agent_skill_propose":                    false,
			"compozy__automation_jobs_create":                 false,
			"compozy__automation_jobs_delete":                 false,
			"compozy__automation_jobs_disable":                false,
			"compozy__automation_jobs_enable":                 false,
			"compozy__automation_jobs_trigger":                false,
			"compozy__automation_jobs_update":                 false,
			"compozy__automation_runs_cancel":                 false,
			"compozy__automation_suggestions_accept":          false,
			"compozy__automation_suggestions_dismiss":         false,
			"compozy__automation_triggers_create":             false,
			"compozy__automation_triggers_delete":             false,
			"compozy__automation_triggers_disable":            false,
			"compozy__automation_triggers_enable":             false,
			"compozy__automation_triggers_update":             false,
			"compozy__native_app_act":                         false,
			"compozy__native_app_open":                        false,
			"compozy__browser_act":                            false,
			"compozy__browser_close":                          false,
			"compozy__browser_reopen":                         false,
			"compozy__browser_control":                        false,
			"compozy__browser_evaluate":                       false,
			"compozy__browser_navigate":                       false,
			"compozy__browser_open":                           false,
			"compozy__browser_request_login":                  false,
			"compozy__browser_save_screenshot":                false,
			"compozy__cmd_palette_invoke":                     false,
			"compozy__computer_add":                           false,
			"compozy__computer_remove":                        false,
			"compozy__computer_rename":                        false,
			"compozy__account_device_rename":                  false,
			"compozy__computer_setup_answer":                  false,
			"compozy__computer_setup_cancel":                  false,
			"compozy__remote_push_test":                       false,
			"compozy__config_set":                             false,
			"compozy__config_unset":                           false,
			"compozy__credential_cancel":                      false,
			"compozy__credential_request":                     false,
			"compozy__desktop_create":                         false,
			"compozy__desktop_delete":                         false,
			"compozy__desktop_reorder":                        false,
			"compozy__desktop_switch":                         false,
			"compozy__desktop_update":                         false,
			"compozy__extensions_build":                       false,
			"compozy__extensions_dev":                         false,
			"compozy__extensions_disable":                     false,
			"compozy__extensions_enable":                      false,
			"compozy__extensions_init":                        false,
			"compozy__extensions_install":                     false,
			"compozy__extensions_publish":                     false,
			"compozy__extensions_reload":                      false,
			"compozy__extensions_remove":                      false,
			"compozy__extensions_restore":                     false,
			"compozy__extensions_setup":                       false,
			"compozy__extensions_update":                      false,
			"compozy__goal_control":                           false,
			"compozy__goal_report":                            false,
			"compozy__hooks_create":                           false,
			"compozy__hooks_delete":                           false,
			"compozy__hooks_disable":                          false,
			"compozy__hooks_enable":                           false,
			"compozy__hooks_update":                           false,
			"compozy__layout_apply":                           false,
			"compozy__layout_arrange":                         false,
			"compozy__layout_balance":                         false,
			"compozy__layout_redo":                            false,
			"compozy__layout_resize":                          false,
			"compozy__layout_undo":                            false,
			"compozy__loop_approve":                           false,
			"compozy__loop_cancel":                            false,
			"compozy__loop_configure":                         false,
			"compozy__loop_create":                            false,
			"compozy__loop_delete":                            false,
			"compozy__loop_fork":                              false,
			"compozy__loop_node_amend":                        false,
			"compozy__loop_node_cancel":                       false,
			"compozy__loop_node_pause":                        false,
			"compozy__loop_node_requeue":                      false,
			"compozy__loop_node_resume":                       false,
			"compozy__loop_nodes_amend":                       false,
			"compozy__loop_nodes_cancel":                      false,
			"compozy__loop_nodes_requeue":                     false,
			"compozy__loop_pause":                             false,
			"compozy__loop_rerun":                             false,
			"compozy__loop_respond":                           false,
			"compozy__loop_resume":                            false,
			"compozy__loop_run":                               false,
			"compozy__monitor_cancel":                         false,
			"compozy__monitor_create":                         false,
			"compozy__notify":                                 true,
			"compozy__provider_adapter_manage":                false,
			"compozy__provider_models_curate":                 false,
			"compozy__provider_models_refresh":                false,
			"compozy__provider_usage_refresh":                 false,
			"compozy__approval_cancel":                        false,
			"compozy__session_approve":                        false,
			"compozy__session_archive":                        false,
			"compozy__session_clarify_answer":                 false,
			"compozy__session_archive_stopped":                false,
			"compozy__session_cleanup":                        false,
			"compozy__session_checkpoints_recover":            false,
			"compozy__session_compact":                        false,
			"compozy__session_computer_move_cancel":           false,
			"compozy__session_computer_move_confirm":          false,
			"compozy__session_computer_move_propose":          false,
			"compozy__session_computer_move_release_checkout": false,
			"compozy__session_computer_move_start":            false,
			"compozy__session_continue":                       false,
			"compozy__session_create":                         false,
			"compozy__session_label_manage":                   false,
			"compozy__session_labels_update":                  false,
			"compozy__session_folder_create":                  false,
			"compozy__session_folder_delete":                  false,
			"compozy__session_folder_rename":                  false,
			"compozy__session_folder_reorder":                 false,
			"compozy__session_fork":                           false,
			"compozy__session_side_open":                      false,
			"compozy__session_side_promote":                   false,
			"compozy__session_side_delete":                    false,
			"compozy__session_input_cancel":                   false,
			"compozy__session_input_promote":                  false,
			"compozy__session_input_replace":                  false,
			"compozy__session_inputs_clear":                   false,
			"compozy__session_later":                          false,
			"compozy__session_link":                           false,
			"compozy__session_mark_seen_batch":                false,
			"compozy__session_mark_seen":                      false,
			"compozy__session_move":                           false,
			"compozy__session_pin":                            false,
			"compozy__session_move_to_profile":                false,
			"compozy__session_processes_terminate":            false,
			"compozy__session_prompt":                         false,
			"compozy__session_prompt_cancel":                  false,
			"compozy__session_rename":                         false,
			"compozy__session_reorder":                        false,
			"compozy__session_reparent":                       false,
			"compozy__session_resume_later":                   false,
			"compozy__session_rewind":                         false,
			"compozy__session_runtime_clear":                  false,
			"compozy__session_runtime_set":                    false,
			"compozy__session_spawn":                          false,
			"compozy__session_stop":                           false,
			toolspkg.ToolIDSessionToolGrantRevoke:             false,
			"compozy__session_unarchive":                      false,
			"compozy__session_unlink":                         false,
			"compozy__session_unpin":                          false,
			"compozy__session_worktree_bind":                  false,
			"compozy__session_worktree_unbind":                false,
			"compozy__subagent_cancel":                        false,
			"compozy__subagent_delegate":                      false,
			"compozy__subagent_status":                        false,
			"compozy__subagent_archive":                       false,
			"compozy__subagent_unarchive":                     false,
			"compozy__subagent_rename":                        false,
			"compozy__subagent_delete":                        false,
			"compozy__terminal_close":                         false,
			"compozy__terminal_exec":                          false,
			"compozy__terminal_open":                          false,
			"compozy__terminal_request_input":                 false,
			"compozy__terminal_signal":                        false,
			"compozy__terminal_write":                         false,
			"compozy__tool_approvals_revoke":                  false,
			"compozy__tool_approvals_set":                     false,
			toolspkg.ToolIDToolCall:                           false, // The target determines whether a check-in can write.
			"compozy__window_activate":                        false,
			"compozy__window_close":                           false,
			"compozy__window_focus":                           false,
			"compozy__window_move":                            false,
			"compozy__window_navigate":                        false,
			"compozy__window_open":                            false,
			"compozy__window_pin":                             false,
			"compozy__window_reopen":                          false,
			"compozy__window_reorder":                         false,
			"compozy__window_swap":                            false,
			"compozy__workspace_archive":                      false,
			"compozy__workspace_folder_create":                false,
			"compozy__workspace_folder_delete":                false,
			"compozy__workspace_folder_rename":                false,
			"compozy__workspace_folder_reorder":               false,
			"compozy__workspace_move":                         false,
			"compozy__workspace_reorder":                      false,
			"compozy__workspace_unarchive":                    false,
			"compozy__worktree_create":                        false,
			"compozy__worktree_remove":                        false,
		}

		found := false
		for _, descriptor := range NativeDescriptors() {
			if toolspkg.AccessOf(descriptor) == toolspkg.AccessRead {
				if descriptor.RequiresInteraction || descriptor.ID == toolspkg.ToolIDClarify {
					evaluator, err := toolspkg.NewEffectivePolicyEvaluator(
						toolspkg.PolicyInputs{CheckIn: &toolspkg.CheckInPolicy{}},
						toolspkg.ToolsetCatalog{},
						[]toolspkg.ToolID{descriptor.ID},
					)
					if err != nil {
						t.Fatal(err)
					}
					decision, err := evaluator.Evaluate(t.Context(), toolspkg.Scope{}, descriptor)
					if err != nil || decision.Callable {
						t.Fatalf("interaction tool allowed: %s %v", descriptor.ID, err)
					}
				}
				continue
			}
			expected, known := classified[descriptor.ID]
			if !known {
				t.Fatalf("classify new native write %s for check-ins", descriptor.ID)
			}
			writable := toolspkg.IsCheckInWritable(descriptor.ID)
			if writable != expected {
				t.Fatalf("unexpected writable native tool: %s", descriptor.ID)
			}
			found = found || writable
		}
		if !found {
			t.Fatal("notification write missing")
		}
	})
}

func TestResultViewDeclaration(t *testing.T) {
	t.Parallel()
	for _, input := range []string{emptyInputSchema, `{"type":"object","properties":{"id":{"type":"string"}},"additionalProperties":false}`} {
		t.Run("Should inject the optional selector into "+input, func(t *testing.T) {
			t.Parallel()
			d := sessionEventsDescriptor()
			d.InputSchema = json.RawMessage(input)
			original := cloneDescriptor(d)
			compact := `{"type":"object","additionalProperties":false}`
			result := withResultViews(d, compact, string(d.OutputSchema))
			if string(result.OutputSchema) != compact ||
				string(result.ResultViews().Full.Schema) != string(original.OutputSchema) {
				t.Fatal("output contracts changed")
			}
			if !strings.HasSuffix(result.Description, resultViewDescription) {
				t.Fatal("missing discovery sentence")
			}
			var schema struct {
				Properties map[string]json.RawMessage `json:"properties"`
				Required   []string                   `json:"required"`
			}
			if err := json.Unmarshal(result.InputSchema, &schema); err != nil {
				t.Fatal(err)
			}
			if string(schema.Properties[toolspkg.ResultViewInputKey]) != toolspkg.ResultViewSelectorSchema {
				t.Fatalf("selector=%s", schema.Properties[toolspkg.ResultViewInputKey])
			}
			if slices.Contains(schema.Required, toolspkg.ResultViewInputKey) {
				t.Fatal("selector is required")
			}
			if err := result.Validate(); err != nil {
				t.Fatal(err)
			}
			result.InputSchema = original.InputSchema
			result.OutputSchema = original.OutputSchema
			result.SetResultViews(nil)
			result.ToolExecutionMetadata = original.ToolExecutionMetadata
			result.Description = original.Description
			if !reflect.DeepEqual(result, original) {
				t.Fatal("unrelated descriptor metadata changed")
			}
		})
	}
}

func TestSingleResultContracts(t *testing.T) {
	t.Parallel()
	descriptors := map[toolspkg.ToolID]toolspkg.Descriptor{}
	for _, d := range NativeDescriptors() {
		descriptors[d.ID] = d
	}
	for _, family := range singleResultFamilies {
		for id, reason := range family {
			t.Run("Should retain the single result contract of "+id.String(), func(t *testing.T) {
				t.Parallel()
				d, exists := descriptors[id]
				if !exists {
					t.Fatal("unknown single-result tool")
				}
				got, ok := SingleResultReasonFor(id)
				if !ok || got != reason {
					t.Fatal("reason lookup mismatch")
				}
				if !slices.Contains(
					[]SingleResultReason{SingleResultContent, SingleResultMinimal, SingleResultCallerBounded},
					reason,
				) {
					t.Fatal("invalid reason")
				}
				if d.ResultViews() != nil {
					t.Fatal("single-result tool has views")
				}
				if err := d.Validate(); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}

// UT-014: every native tool has exactly one result contract.
func TestNativeResultClassification(t *testing.T) {
	t.Parallel()
	for _, d := range NativeDescriptors() {
		t.Run("Should classify "+d.ID.String()+" exactly once", func(t *testing.T) {
			t.Parallel()
			_, single := SingleResultReasonFor(d.ID)
			if (d.ResultViews() != nil) == single {
				t.Fatalf("%s must have views or a single-result reason, exclusively", d.ID)
			}
		})
	}
}

func TestBrowserCatalog(t *testing.T) {
	t.Parallel()
	t.Run("Should advertise all Browser tools and the list filters", func(t *testing.T) {
		t.Parallel()
		descriptors := browserDescriptors()
		if len(descriptors) != 17 {
			t.Fatalf("Browser tool count = %d, want 17", len(descriptors))
		}
		for _, d := range descriptors {
			if d.ID != toolspkg.ToolIDBrowserList {
				continue
			}
			var schema struct {
				Properties map[string]json.RawMessage `json:"properties"`
			}
			if err := json.Unmarshal(d.InputSchema, &schema); err != nil {
				t.Fatal(err)
			}
			for _, name := range []string{"mine", "session_id", "creator_session_id", "group", "closed", "state"} {
				if schema.Properties[name] == nil {
					t.Fatalf("Missing browser_list filter %s", name)
				}
			}
			return
		}
		t.Fatal("Missing browser_list")
	})
}

// UT-015: the generated product catalog describes the live contracts.
func TestNativeResultCatalog(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("testdata/native-tool-catalog.json")
	if err != nil {
		t.Fatal(err)
	}
	var entries []struct {
		ID       toolspkg.ToolID    `json:"tool_id"`
		Contract string             `json:"result_contract"`
		Reason   SingleResultReason `json:"single_result_reason"`
		Compact  string             `json:"compact_output_schema_digest"`
		Full     string             `json:"full_output_schema_digest"`
	}
	if err := json.Unmarshal(data, &entries); err != nil {
		t.Fatal(err)
	}
	descriptors := NativeDescriptors()
	if len(entries) != len(descriptors) {
		t.Fatalf("catalog=%d descriptors=%d", len(entries), len(descriptors))
	}
	byID := make(map[toolspkg.ToolID]int, len(entries))
	for i, e := range entries {
		if _, exists := byID[e.ID]; exists {
			t.Fatalf("duplicate catalog entry %s", e.ID)
		}
		byID[e.ID] = i
	}
	for _, descriptor := range descriptors {
		t.Run("Should publish the result contract of "+descriptor.ID.String(), func(t *testing.T) {
			t.Parallel()
			d, err := toolspkg.DescriptorWithSchemaDigests(descriptor)
			if err != nil {
				t.Fatal(err)
			}
			i, exists := byID[d.ID]
			if !exists {
				t.Fatalf("missing catalog entry %s", d.ID)
			}
			entry := entries[i]
			if views := d.ResultViews(); views != nil {
				if entry.Contract != "compact_full" || entry.Reason != "" || entry.Compact != views.Compact.Digest ||
					entry.Full != views.Full.Digest {
					t.Fatalf("catalog contract differs for %s", d.ID)
				}
			} else {
				reason, ok := SingleResultReasonFor(d.ID)
				if !ok || entry.Contract != "single" || entry.Reason != reason || entry.Compact != "" ||
					entry.Full != "" {
					t.Fatalf("catalog single result differs for %s", d.ID)
				}
			}
		})
	}
}

// UT-093 and UT-097. Status and checkout release can be forwarded.
func TestComputerMoveToolScopes(t *testing.T) {
	t.Run("Should forward computer move status and release", func(t *testing.T) {
		t.Parallel()
		for _, id := range []toolspkg.ToolID{
			toolspkg.ToolIDSessionComputerMoveStart, toolspkg.ToolIDSessionComputerMoveCancel,
			toolspkg.ToolIDSessionComputerMovePropose, toolspkg.ToolIDSessionComputerMoveConfirm,
		} {
			if _, ok := RemoteToolScope(id.String()); ok {
				t.Errorf("computer move tool %s is forwardable", id)
			}
		}
		if scope, ok := RemoteToolScope(
			toolspkg.ToolIDSessionComputerMoveStatus.String(),
		); !ok ||
			string(scope) != "sessions:operate" {
			t.Fatalf("status tool scope = %q, %t", scope, ok)
		}
		if scope, ok := RemoteToolScope(
			toolspkg.ToolIDSessionComputerMoveReleaseCheckout.String(),
		); !ok ||
			string(scope) != "sessions:operate" {
			t.Fatalf("release tool scope = %q, %t", scope, ok)
		}
		for _, d := range NativeDescriptors() {
			if d.ID == toolspkg.ToolIDSessionComputerMoveReleaseCheckout &&
				(d.Risk != toolspkg.RiskDestructive || !d.Destructive) {
				t.Fatalf("release tool must require destructive approval: %+v", d)
			}
			if d.ID == toolspkg.ToolIDSessionComputerMoveStatus && d.Risk != toolspkg.RiskRead {
				t.Fatalf("status tool risk = %q", d.Risk)
			}
		}
	})
}

// UT-026. No desktop operation has a linked computer route.
func TestNativeAppAvailability(t *testing.T) {
	t.Parallel()
	cfg := compozyconfig.DefaultWithHome(compozyconfig.HomePaths{}).NativeApps
	if cfg.Enabled {
		t.Fatal("Desktop apps must start disabled.")
	}
	for _, d := range nativeAppDescriptors() {
		if _, ok := RemoteToolScope(d.ID.String()); ok || d.ExecutionMetadata().RemoteScope != "" {
			t.Fatal(d.ID)
		}
	}
	for _, tc := range []struct {
		state                   string
		enabled, legacy, remote bool
	}{
		{"off", false, false, false}, {"desktop_app_required", true, false, false},
		{"desktop_app_update_required", true, true, false}, {"remote_session", true, true, true},
	} {
		t.Run("Should report "+tc.state, func(t *testing.T) {
			t.Parallel()
			svc := nativeapps.New(
				nil,
				"darwin",
				func() nativeapps.Config { return nativeapps.Config{Enabled: tc.enabled} },
				func(string, string) bool { return tc.legacy },
			)
			a := nativeapps.Scope{Remote: tc.remote}
			if got := svc.Status(t.Context(), a); got.State != tc.state {
				t.Fatalf("status = %+v", got)
			}
			if tc.remote {
				if err := svc.Authorize(t.Context(), a, "status", nativeapps.Input{}); err == nil {
					t.Fatal("remote session accepted")
				}
			}
		})
	}
}
