package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"unsafe"

	"github.com/compozy/compozy/internal/remoteproto"
)

type testProvider struct {
	source SourceRef
}

var _ Provider = testProvider{}

func (p testProvider) ID() SourceRef {
	return p.source
}

func (p testProvider) List(_ context.Context, _ Scope) ([]Descriptor, error) {
	return nil, nil
}

func (p testProvider) Resolve(_ context.Context, _ Scope, _ ToolID) (Handle, bool, error) {
	return nil, false, nil
}

type testHandle struct {
	descriptor Descriptor
}

var _ Handle = testHandle{}

func (h testHandle) Descriptor() Descriptor {
	return h.descriptor
}

func (h testHandle) Availability(_ context.Context, _ Scope) Availability {
	return Availability{
		Registered: true,
		Enabled:    true,
		Available:  true,
		Authorized: true,
		Executable: true,
	}
}

func (h testHandle) Call(_ context.Context, _ CallRequest) (ToolResult, error) {
	return ToolResult{Content: []ToolContent{{Type: "text", Text: "ok"}}}, nil
}

func validDescriptor() Descriptor {
	return Descriptor{
		ID:               "compozy__skill_view",
		ToolPresentation: NewToolPresentation("Skill View", "", ""),
		Description:      "View one skill",
		InputSchema:      json.RawMessage(`{"type":"object"}`),
		OutputSchema:     json.RawMessage(`{"type":"object"}`),
		Backend: BackendRef{
			Kind:       BackendNativeGo,
			NativeName: "skill_view",
		},
		Source: SourceRef{
			Kind:  SourceBuiltin,
			Owner: "daemon",
		},
		Visibility:            VisibilityModel,
		Risk:                  RiskRead,
		ReadOnly:              true,
		ConcurrencySafe:       true,
		ToolExecutionMetadata: NewToolExecutionMetadata(false, "", 1024),
		Toolsets:              []ToolsetID{"compozy__bootstrap"},
		Tags:                  []string{"skills"},
		SearchHints:           []string{"skill body"},
	}
}

func requireReason(t *testing.T, err error, want ReasonCode) {
	t.Helper()

	if err == nil {
		t.Fatalf("error = nil, want reason %q", want)
	}
	got, ok := ReasonOf(err)
	if !ok {
		t.Fatalf("ReasonOf(%v) ok = false, want true", err)
	}
	if got != want {
		t.Fatalf("ReasonOf(%v) = %q, want %q", err, got, want)
	}
}

func TestToolIDValidation(t *testing.T) {
	t.Parallel()

	valid := []ToolID{
		"compozy__skill_view",
		"mcp__github__create_issue",
		"ext__linear__search",
		"a__b2_c3",
	}
	for _, id := range valid {
		t.Run("Should accept "+id.String(), func(t *testing.T) {
			t.Parallel()

			if err := id.Validate(); err != nil {
				t.Fatalf("ToolID(%q).Validate() error = %v", id, err)
			}
		})
	}

	tooLong := ToolID("compozy__" + strings.Repeat("a", 60))
	invalid := []struct {
		name   string
		id     ToolID
		reason ReasonCode
	}{
		{name: "Should reject empty ids", id: "", reason: ReasonIDEmpty},
		{name: "Should reject dotted ids", id: "compozy.skill_view", reason: ReasonIDInvalidFormat},
		{name: "Should reject hyphenated ids", id: "compozy__skill-view", reason: ReasonIDInvalidFormat},
		{name: "Should reject uppercase ids", id: "compozy__Skill_view", reason: ReasonIDInvalidFormat},
		{name: "Should reject empty segments", id: "compozy__", reason: ReasonIDEmptySegment},
		{name: "Should reject reserved separator ambiguity", id: "compozy___skill", reason: ReasonIDReservedConflict},
		{name: "Should reject over length ids", id: tooLong, reason: ReasonIDTooLong},
	}
	for _, tt := range invalid {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			requireReason(t, tt.id.Validate(), tt.reason)
		})
	}
}

func TestDescriptorValidation(t *testing.T) {
	t.Parallel()

	t.Run("Should accept valid native descriptors", func(t *testing.T) {
		t.Parallel()

		if err := validDescriptor().Validate(); err != nil {
			t.Fatalf("Descriptor.Validate() error = %v", err)
		}
	})

	tests := []struct {
		name   string
		mutate func(*Descriptor)
		reason ReasonCode
	}{
		{
			name: "Should reject source execution with a remote scope",
			mutate: func(d *Descriptor) {
				d.ComputerMode = ComputerModeSource
				d.RemoteScope = remoteproto.ScopeSessions
			},
			reason: ReasonPolicyDenied,
		},
		{
			name: "Should reject source execution for extensions",
			mutate: func(d *Descriptor) {
				d.ComputerMode = ComputerModeSource
				d.Source = SourceRef{Kind: SourceExtension, Owner: "linear"}
			},
			reason: ReasonPolicyDenied,
		},
		{
			name: "Should reject an unknown computer mode",
			mutate: func(d *Descriptor) {
				d.ComputerMode = "unknown"
			},
			reason: ReasonPolicyDenied,
		},
		{
			name: "Should reject non object input schemas",
			mutate: func(d *Descriptor) {
				d.InputSchema = json.RawMessage(`[]`)
			},
			reason: ReasonSchemaInvalid,
		},
		{
			name: "Should reject unsupported string schema type names",
			mutate: func(d *Descriptor) {
				d.InputSchema = json.RawMessage(`{
					"type":"object",
					"properties":{"query":{"type":"strng"}}
				}`)
			},
			reason: ReasonSchemaInvalid,
		},
		{
			name: "Should reject unsupported array schema type names",
			mutate: func(d *Descriptor) {
				d.InputSchema = json.RawMessage(`{
					"type":"object",
					"properties":{"query":{"type":["string","strng"]}}
				}`)
			},
			reason: ReasonSchemaInvalid,
		},
		{
			name: "Should reject missing extension handlers",
			mutate: func(d *Descriptor) {
				d.Backend = BackendRef{Kind: BackendExtensionHost, ExtensionID: "linear"}
				d.Source = SourceRef{Kind: SourceExtension, Owner: "linear"}
			},
			reason: ReasonHandlerMissing,
		},
		{
			name: "Should reject missing mcp raw provenance",
			mutate: func(d *Descriptor) {
				d.ID = "mcp__github__create_issue"
				d.Backend = BackendRef{Kind: BackendMCP, MCPServer: "github", MCPTool: "create_issue"}
				d.Source = SourceRef{Kind: SourceMCP, Owner: "github"}
			},
			reason: ReasonMCPUnreachable,
		},
		{
			name: "Should reject read only destructive descriptors",
			mutate: func(d *Descriptor) {
				d.Destructive = true
			},
			reason: ReasonPolicyDenied,
		},
		{
			name: "Should reject unsupported backend descriptors",
			mutate: func(d *Descriptor) {
				d.Backend = BackendRef{Kind: "unsupported"}
			},
			reason: ReasonBackendNotExecutable,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			descriptor := validDescriptor()
			tt.mutate(&descriptor)
			requireReason(t, descriptor.Validate(), tt.reason)
		})
	}
}

func TestShouldValidateIdentifierHelpers(t *testing.T) {
	t.Parallel()

	t.Run("Should expose tool id namespace and segments", func(t *testing.T) {
		t.Parallel()

		id := ToolID("mcp__github__create_issue")
		segments, err := id.Segments()
		if err != nil {
			t.Fatalf("ToolID.Segments() error = %v", err)
		}
		if got, want := strings.Join(segments, ","), "mcp,github,create_issue"; got != want {
			t.Fatalf("ToolID.Segments() = %s, want %s", got, want)
		}
		namespace, err := id.Namespace()
		if err != nil {
			t.Fatalf("ToolID.Namespace() error = %v", err)
		}
		if got, want := namespace, "mcp"; got != want {
			t.Fatalf("ToolID.Namespace() = %q, want %q", got, want)
		}
	})

	t.Run("Should marshal and unmarshal validated ids", func(t *testing.T) {
		t.Parallel()

		encoded, err := ToolID("compozy__skill_view").MarshalText()
		if err != nil {
			t.Fatalf("ToolID.MarshalText() error = %v", err)
		}
		if got, want := string(encoded), "compozy__skill_view"; got != want {
			t.Fatalf("ToolID.MarshalText() = %q, want %q", got, want)
		}
		var decoded ToolID
		if err := decoded.UnmarshalText([]byte(" compozy__skill_view ")); err != nil {
			t.Fatalf("ToolID.UnmarshalText() error = %v", err)
		}
		if decoded != "compozy__skill_view" {
			t.Fatalf("decoded ToolID = %q, want compozy__skill_view", decoded)
		}
		requireReason(t, decoded.UnmarshalText([]byte("Bad")), ReasonIDInvalidFormat)
	})

	t.Run("Should marshal and unmarshal validated toolsets", func(t *testing.T) {
		t.Parallel()

		encoded, err := ToolsetID("compozy__core").MarshalText()
		if err != nil {
			t.Fatalf("ToolsetID.MarshalText() error = %v", err)
		}
		if got, want := string(encoded), "compozy__core"; got != want {
			t.Fatalf("ToolsetID.MarshalText() = %q, want %q", got, want)
		}
		var decoded ToolsetID
		if err := decoded.UnmarshalText([]byte(" compozy__core ")); err != nil {
			t.Fatalf("ToolsetID.UnmarshalText() error = %v", err)
		}
		if decoded.String() != "compozy__core" {
			t.Fatalf("decoded ToolsetID = %q, want compozy__core", decoded)
		}
		requireReason(t, decoded.UnmarshalText([]byte("compozy.core")), ReasonIDInvalidFormat)
	})

	t.Run("Should canonicalize raw external segments", func(t *testing.T) {
		t.Parallel()

		segment, err := CanonicalIDSegment(" GitHub Create Issue! ")
		if err != nil {
			t.Fatalf("CanonicalIDSegment() error = %v", err)
		}
		if got, want := segment, "github_create_issue"; got != want {
			t.Fatalf("CanonicalIDSegment() = %q, want %q", got, want)
		}
		requireReason(t, fmtErrorFromCanonicalSegment("123"), ReasonIDInvalidFormat)
		requireReason(t, fmtErrorFromCanonicalSegment(""), ReasonIDEmpty)
	})

	t.Run("Should build canonical tool ids without truncation", func(t *testing.T) {
		t.Parallel()

		id, err := CanonicalToolID("mcp", "GitHub", "Create Issue")
		if err != nil {
			t.Fatalf("CanonicalToolID() error = %v", err)
		}
		if got, want := id, ToolID("mcp__github__create_issue"); got != want {
			t.Fatalf("CanonicalToolID() = %q, want %q", got, want)
		}
		_, err = CanonicalToolID("mcp", strings.Repeat("a", 62))
		requireReason(t, err, ReasonIDTooLong)
	})

	t.Run("Should validate json object schemas", func(t *testing.T) {
		t.Parallel()

		if err := ValidateJSONObject("schema", nil, false); err != nil {
			t.Fatalf("ValidateJSONObject(optional nil) error = %v", err)
		}
		if err := ValidateJSONObject("schema", json.RawMessage(`{"type":"object"}`), true); err != nil {
			t.Fatalf("ValidateJSONObject(object) error = %v", err)
		}
		requireReason(t, ValidateJSONObject("schema", nil, true), ReasonSchemaInvalid)
		requireReason(t, ValidateJSONObject("schema", json.RawMessage(`null`), true), ReasonSchemaInvalid)
		requireReason(t, ValidateJSONObject("schema", json.RawMessage(`[]`), true), ReasonSchemaInvalid)
	})
}

func TestShouldValidateDescriptorAndRefBranches(t *testing.T) {
	t.Parallel()

	t.Run("Should encode a tool batch exactly as the individual descriptors appear on the wire", func(t *testing.T) {
		t.Parallel()

		read := validDescriptor()
		read.Description = "Search <items> & notes\u2028"
		read.InputSchema = json.RawMessage(`{ "type": "object", "description": "x < y & z" }`)
		write := validDescriptor()
		write.ID = ToolIDNotify
		write.ReadOnly = false
		write.Risk = RiskMutating
		write.ToolPresentation = nil
		write.ToolExecutionMetadata = nil
		batch := []ToolView{
			{Descriptor: read, Availability: Availability{Enabled: true, Executable: true}},
			{Descriptor: write, Decision: EffectiveToolDecision{ApprovalRequired: true, HookResult: "check"}},
		}
		for _, views := range [][]ToolView{nil, {}, batch} {
			want, err := json.Marshal(views)
			if err != nil {
				t.Fatal(err)
			}
			got, err := MarshalToolViews(views)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, want) {
				t.Fatalf("batch JSON = %s, want %s", got, want)
			}
		}
		batch[1].Descriptor.OutputSchema = json.RawMessage(`{`)
		if _, err := MarshalToolViews(batch); err == nil {
			t.Fatal("invalid output schema in the second tool must fail the entire batch")
		}
	})

	t.Run(
		"Should preserve optional execution metadata across wire round trips and isolated copies",
		func(t *testing.T) {
			t.Parallel()
			if size := unsafe.Sizeof(Descriptor{}); size >= 512 {
				t.Fatalf("Descriptor size = %d, must remain below the 512-byte lint threshold", size)
			}
			t.Logf(
				"Descriptor size = %d bytes; Tool size = %d bytes",
				unsafe.Sizeof(Descriptor{}),
				unsafe.Sizeof(Tool{}),
			)
			if unsafe.Sizeof(Tool{}) >= 512 {
				t.Fatal("Tool exceeds the by-value copy budget")
			}
			views := &ResultViews{
				Compact: ResultViewContract{
					Schema: json.RawMessage(`{"type":"object","additionalProperties":false}`),
				},
				Full: ResultViewContract{Schema: json.RawMessage(`{"type":"object"}`)},
			}
			d := validDescriptor()
			d.SetResultViews(views)
			views.Full.Schema[0] = '!'
			if d.ResultViews().Full.Schema[0] != '{' {
				t.Fatal("setter leaked mutable views")
			}
			if (Descriptor{}).ResultViews() != nil || (Tool{}).ResultViews() != nil {
				t.Fatal("zero metadata has views")
			}
			for _, metadata := range []*ToolExecutionMetadata{nil, {RemoteScope: remoteproto.ScopeTerminal},
				NewToolExecutionMetadata(true, ErrorCodeInvalidRequest, 4096),
				{Editable: []EditableField{{Path: "/memo", Label: "Memo", Kind: "text"}}, IdempotencyKey: "/request_id"},
				NewToolExecutionMetadata(false, "", 0, &ResultViews{Compact: ResultViewContract{Schema: json.RawMessage(`{"type":"object","additionalProperties":false}`)}, Full: ResultViewContract{Schema: json.RawMessage(`{"type":"object"}`)}})} {
				descriptor := validDescriptor()
				descriptor.ToolExecutionMetadata = metadata
				want := descriptor.ExecutionMetadata()
				wire, err := json.Marshal(descriptor)
				if err != nil {
					t.Fatal(err)
				}
				var object map[string]json.RawMessage
				if err := json.Unmarshal(wire, &object); err != nil {
					t.Fatal(err)
				}
				_, hasEditable := object["editable"]
				_, hasKey := object["idempotency_key"]
				if hasEditable != (len(want.Editable) > 0) || hasKey != (want.IdempotencyKey != "") {
					t.Fatalf("top-level approval fields: %s", wire)
				}
				_, hasViews := object["output_views"]
				if hasViews != (want.OutputViews != nil) {
					t.Fatalf("top-level views presence: %s", wire)
				}
				_, hasScope := object["remote_scope"]
				if hasScope != (want.RemoteScope != "") {
					t.Fatalf("top-level remote scope presence: %s", wire)
				}
				if _, nested := object["ToolExecutionMetadata"]; nested {
					t.Fatal("metadata must remain flat")
				}
				var cold Tool
				if err := json.Unmarshal(wire, &cold); err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(cold.ExecutionMetadata(), want) {
					t.Fatalf("flat wire metadata lost: %s", wire)
				}
				var decoded Descriptor
				if err := json.Unmarshal(wire, &decoded); err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(decoded.ExecutionMetadata(), want) {
					t.Fatal(decoded.ExecutionMetadata())
				}
				safe := descriptor.ExecutionMetadata()
				if len(safe.Editable) > 0 {
					safe.Editable[0].Label = "changed"
					if !reflect.DeepEqual(descriptor.ExecutionMetadata(), want) {
						t.Fatal("accessor leaked editable fields")
					}
				}
				safeViews := descriptor.ResultViews()
				coldViews := cold.ResultViews()
				if safe.OutputViews != nil {
					safe.OutputViews.Full.Schema[0] = '!'
					safeViews.Full.Schema[0] = '!'
					coldViews.Full.Schema[0] = '!'
					if !reflect.DeepEqual(descriptor.ExecutionMetadata(), want) ||
						!reflect.DeepEqual(cold.ExecutionMetadata(), want) {
						t.Fatal("accessor leaked mutable views")
					}
				}
				for _, copied := range []Descriptor{cloneDescriptor(descriptor), descriptor.Tool().Descriptor(), cold.Descriptor()} {
					if !reflect.DeepEqual(copied.ExecutionMetadata(), want) {
						t.Fatal(copied.ExecutionMetadata())
					}
					if copied.ToolExecutionMetadata != nil {
						copied.RemoteScope = ""
						copied.InputErrorCode = "changed"
						copied.Idempotent = false
						copied.IdempotencyKey = "/other"
						if len(copied.Editable) > 0 {
							copied.Editable[0].Label = "changed"
						}
						if copied.OutputViews != nil {
							copied.OutputViews.Full.Schema[0] = '!'
						}
						if !reflect.DeepEqual(descriptor.ExecutionMetadata(), want) {
							t.Fatal("execution metadata shared across copies")
						}
					}
				}
			}
		},
	)

	t.Run("Should convert descriptors to cold tools with cloned schemas", func(t *testing.T) {
		t.Parallel()

		descriptor := validDescriptor()
		descriptor.ToolPresentation = NewToolPresentation(descriptor.DisplayTitle, "Reading", "arg:name")
		sourcePresentation := descriptor.ToolPresentation
		cold := descriptor.Tool()
		if err := cold.Validate(); err != nil {
			t.Fatalf("Tool.Validate() error = %v", err)
		}
		descriptor.InputSchema[0] = '['
		sourcePresentation.FriendlyVerb = "Changed"
		if got, want := string(cold.InputSchema), `{"type":"object"}`; got != want {
			t.Fatalf("cold.InputSchema = %s, want %s", got, want)
		}
		coldPresentation := cold.Presentation()
		if got, want := coldPresentation.FriendlyVerb, "Reading"; got != want {
			t.Fatalf("cold presentation friendly verb = %q, want %q", got, want)
		}
		roundTrip := cold.Descriptor()
		if got, want := roundTrip.Source.Kind.String(), "builtin"; got != want {
			t.Fatalf("SourceKind.String() = %q, want %q", got, want)
		}
		roundTripPresentation := roundTrip.Presentation()
		if got, want := roundTripPresentation.FriendlyVerb, "Reading"; got != want {
			t.Fatalf("round-trip friendly verb = %q, want %q", got, want)
		}
		if got, want := roundTripPresentation.Preview, "arg:name"; got != want {
			t.Fatalf("round-trip preview = %q, want %q", got, want)
		}
		if got := (Descriptor{}).Presentation(); got != (ToolPresentation{}) {
			t.Fatalf("zero descriptor presentation = %#v, want zero value", got)
		}
	})

	tests := []struct {
		name   string
		mutate func(*Descriptor)
		reason ReasonCode
	}{
		{
			name: "Should reject missing native handler names",
			mutate: func(d *Descriptor) {
				d.Backend = BackendRef{Kind: BackendNativeGo}
			},
			reason: ReasonDependencyMissing,
		},
		{
			name: "Should reject missing extension ids",
			mutate: func(d *Descriptor) {
				d.Backend = BackendRef{Kind: BackendExtensionHost, Handler: "lookup"}
				d.Source = SourceRef{Kind: SourceExtension, Owner: "linear"}
			},
			reason: ReasonExtensionInactive,
		},
		{
			name: "Should reject missing mcp servers",
			mutate: func(d *Descriptor) {
				d.ID = "mcp__github__create_issue"
				d.Backend = BackendRef{Kind: BackendMCP, MCPTool: "create_issue"}
				d.Source = SourceRef{
					Kind:          SourceMCP,
					Owner:         "github",
					RawServerName: "github",
					RawToolName:   "create_issue",
				}
			},
			reason: ReasonMCPUnreachable,
		},
		{
			name: "Should reject missing mcp tool names",
			mutate: func(d *Descriptor) {
				d.ID = "mcp__github__create_issue"
				d.Backend = BackendRef{Kind: BackendMCP, MCPServer: "github"}
				d.Source = SourceRef{
					Kind:          SourceMCP,
					Owner:         "github",
					RawServerName: "github",
					RawToolName:   "create_issue",
				}
			},
			reason: ReasonDependencyMissing,
		},
		{
			name: "Should reject missing source owners",
			mutate: func(d *Descriptor) {
				d.Source = SourceRef{Kind: SourceBuiltin}
			},
			reason: ReasonSourceDisabled,
		},
		{
			name: "Should reject unsupported visibility values",
			mutate: func(d *Descriptor) {
				d.Visibility = Visibility("public")
			},
			reason: ReasonPolicyDenied,
		},
		{
			name: "Should reject unsupported risk values",
			mutate: func(d *Descriptor) {
				d.Risk = RiskClass("unknown")
			},
			reason: ReasonPolicyDenied,
		},
		{
			name: "Should reject negative result budgets",
			mutate: func(d *Descriptor) {
				d.SetMaxResultBytes(-1)
			},
			reason: ReasonResultBudgetExceeded,
		},
		{
			name: "Should reject non object output schemas",
			mutate: func(d *Descriptor) {
				d.OutputSchema = json.RawMessage(`[]`)
			},
			reason: ReasonSchemaInvalid,
		},
		{
			name: "Should wrap invalid toolset ids with their field",
			mutate: func(d *Descriptor) {
				d.Toolsets = []ToolsetID{"compozy.bad"}
			},
			reason: ReasonIDInvalidFormat,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			descriptor := validDescriptor()
			tt.mutate(&descriptor)
			requireReason(t, descriptor.Validate(), tt.reason)
		})
	}
}

func TestAvailabilityValidation(t *testing.T) {
	t.Parallel()

	t.Run("Should accept executable availability", func(t *testing.T) {
		t.Parallel()

		availability := Availability{
			Registered: true,
			Enabled:    true,
			Available:  true,
			Authorized: true,
			Executable: true,
		}
		if err := availability.Validate(); err != nil {
			t.Fatalf("Availability.Validate() error = %v", err)
		}
	})

	t.Run("Should reject conflicted availability without conflict reason", func(t *testing.T) {
		t.Parallel()

		requireReason(t, Availability{Conflicted: true}.Validate(), ReasonConflictedID)
	})

	t.Run("Should reject executable unavailable state", func(t *testing.T) {
		t.Parallel()

		requireReason(t, Availability{Executable: true}.Validate(), ReasonBackendNotExecutable)
	})

	t.Run("Should reject available state without prerequisites", func(t *testing.T) {
		t.Parallel()

		requireReason(t, Availability{Available: true}.Validate(), ReasonBackendUnhealthy)
	})

	t.Run("Should reject unknown reason codes", func(t *testing.T) {
		t.Parallel()

		availability := Availability{ReasonCodes: []ReasonCode{"future_reason"}}
		requireReason(t, availability.Validate(), ReasonPolicyDenied)
	})

	t.Run("Should accept conflicted state with deterministic conflict reason", func(t *testing.T) {
		t.Parallel()

		availability := Availability{
			Conflicted:  true,
			ReasonCodes: []ReasonCode{ReasonConflictedSanitizedName},
		}
		if err := availability.Validate(); err != nil {
			t.Fatalf("Availability.Validate() error = %v", err)
		}
	})
}

func TestToolResultValidation(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve safe content metadata", func(t *testing.T) {
		t.Parallel()

		result := ToolResult{
			Content: []ToolContent{{
				Type:     "text",
				Text:     "hello",
				Metadata: map[string]json.RawMessage{"format": json.RawMessage(`"plain"`)},
			}},
			Metadata: map[string]json.RawMessage{"source": json.RawMessage(`"unit"`)},
			Bytes:    5,
		}
		if err := result.Validate(64); err != nil {
			t.Fatalf("ToolResult.Validate() error = %v", err)
		}
		if got := string(result.Content[0].Metadata["format"]); got != `"plain"` {
			t.Fatalf("content metadata was not preserved: %s", got)
		}
	})

	t.Run("Should require truncation for oversized results", func(t *testing.T) {
		t.Parallel()

		requireReason(t, ToolResult{Bytes: 65}.Validate(64), ReasonResultBudgetExceeded)
	})

	t.Run("Should accept truncated oversized results", func(t *testing.T) {
		t.Parallel()

		if err := (ToolResult{Bytes: 65, Truncated: true}).Validate(64); err != nil {
			t.Fatalf("ToolResult.Validate() error = %v", err)
		}
	})

	t.Run("Should reject secret metadata keys", func(t *testing.T) {
		t.Parallel()

		for _, key := range []string{"access_token", "PKCE", "Bearer"} {
			result := ToolResult{
				Metadata: map[string]json.RawMessage{key: json.RawMessage(`"secret"`)},
			}
			requireReason(t, result.Validate(64), ReasonSecretMetadata)
		}
	})

	resultTests := []struct {
		name   string
		result ToolResult
		reason ReasonCode
	}{
		{name: "Should reject negative byte counts", result: ToolResult{Bytes: -1}, reason: ReasonResultBudgetExceeded},
		{name: "Should reject negative durations", result: ToolResult{DurationMS: -1}, reason: ReasonBackendUnhealthy},
		{
			name:   "Should reject content without types",
			result: ToolResult{Content: []ToolContent{{Text: "missing type"}}},
			reason: ReasonSchemaInvalid,
		},
		{
			name:   "Should reject invalid structured JSON",
			result: ToolResult{Structured: json.RawMessage(`{bad`)},
			reason: ReasonSchemaInvalid,
		},
		{
			name: "Should reject invalid content data JSON",
			result: ToolResult{
				Content: []ToolContent{{Type: "json", Data: json.RawMessage(`{bad`)}},
			},
			reason: ReasonSchemaInvalid,
		},
		{
			name:   "Should reject invalid result metadata JSON",
			result: ToolResult{Metadata: map[string]json.RawMessage{"safe": json.RawMessage(`{bad`)}},
			reason: ReasonSchemaInvalid,
		},
		{
			name: "Should reject invalid content metadata JSON",
			result: ToolResult{
				Content: []ToolContent{{
					Type:     "text",
					Metadata: map[string]json.RawMessage{"safe": json.RawMessage(`{bad`)},
				}},
			},
			reason: ReasonSchemaInvalid,
		},
		{
			name: "Should reject secret content metadata",
			result: ToolResult{
				Content: []ToolContent{
					{Type: "text", Metadata: map[string]json.RawMessage{"refresh-token": json.RawMessage(`"secret"`)}},
				},
			},
			reason: ReasonSecretMetadata,
		},
		{
			name:   "Should reject negative artifact bytes",
			result: ToolResult{Artifacts: []ArtifactRef{{URI: "file://artifact", Bytes: -1}}},
			reason: ReasonResultBudgetExceeded,
		},
		{
			name:   "Should reject redactions without paths",
			result: ToolResult{Redactions: []Redaction{{Reason: ReasonSecretMetadata}}},
			reason: ReasonSecretMetadata,
		},
		{
			name:   "Should reject unsupported redaction reasons",
			result: ToolResult{Redactions: []Redaction{{Path: "$.token", Reason: "future_reason"}}},
			reason: ReasonPolicyDenied,
		},
	}
	for _, tt := range resultTests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			requireReason(t, tt.result.Validate(64), tt.reason)
		})
	}
}

func TestProviderAndHandleValidation(t *testing.T) {
	t.Parallel()

	validSource := SourceRef{Kind: SourceBuiltin, Owner: "daemon"}

	t.Run("Should accept complete providers and handles", func(t *testing.T) {
		t.Parallel()

		if err := ValidateProvider(testProvider{source: validSource}); err != nil {
			t.Fatalf("ValidateProvider() error = %v", err)
		}
		if err := ValidateHandle(testHandle{descriptor: validDescriptor()}); err != nil {
			t.Fatalf("ValidateHandle() error = %v", err)
		}
	})

	t.Run("Should reject nil providers", func(t *testing.T) {
		t.Parallel()

		requireReason(t, ValidateProvider(nil), ReasonDependencyMissing)
	})

	t.Run("Should reject typed nil providers", func(t *testing.T) {
		t.Parallel()

		var provider *testProvider
		requireReason(t, ValidateProvider(provider), ReasonDependencyMissing)
	})

	t.Run("Should reject incomplete providers", func(t *testing.T) {
		t.Parallel()

		requireReason(t, ValidateProvider(testProvider{}), ReasonSourceDisabled)
	})

	t.Run("Should reject nil handles", func(t *testing.T) {
		t.Parallel()

		requireReason(t, ValidateHandle(nil), ReasonBackendNotExecutable)
	})

	t.Run("Should reject typed nil handles", func(t *testing.T) {
		t.Parallel()

		var handle *testHandle
		requireReason(t, ValidateHandle(handle), ReasonBackendNotExecutable)
	})

	t.Run("Should reject incomplete handles", func(t *testing.T) {
		t.Parallel()

		requireReason(t, ValidateHandle(testHandle{}), ReasonIDEmpty)
	})
}

func TestToolErrorReasonExtraction(t *testing.T) {
	t.Parallel()

	t.Run("Should extract reasons from tool errors", func(t *testing.T) {
		t.Parallel()

		cause := errors.New("permission source")
		err := NewToolError(
			ErrorCodeDenied,
			"compozy__session_prompt",
			"denied",
			cause,
			ReasonPolicyDenied,
			ReasonSessionDenied,
		)
		if !errors.Is(err, cause) {
			t.Fatalf("errors.Is(ToolError, cause) = false, want true")
		}
		if got, want := err.Error(), "denied"; got != want {
			t.Fatalf("ToolError.Error() = %q, want %q", got, want)
		}
		requireReason(t, err, ReasonPolicyDenied)
	})

	t.Run("Should fall back to wrapped cause and code messages", func(t *testing.T) {
		t.Parallel()

		cause := errors.New("backend down")
		withCause := NewToolError(ErrorCodeBackendFailed, "compozy__skill_view", "", cause)
		if got, want := withCause.Error(), "backend down"; got != want {
			t.Fatalf("ToolError.Error() = %q, want %q", got, want)
		}
		codeOnly := NewToolError(ErrorCodeNotFound, "compozy__skill_view", "", nil)
		if got, want := codeOnly.Error(), string(ErrorCodeNotFound); got != want {
			t.Fatalf("ToolError.Error() = %q, want %q", got, want)
		}
	})

	t.Run("Should format nil and validation errors deterministically", func(t *testing.T) {
		t.Parallel()

		var nilToolErr *ToolError
		if got, want := nilToolErr.Error(), nilErrorText; got != want {
			t.Fatalf("nil ToolError.Error() = %q, want %q", got, want)
		}
		if unwrapped := nilToolErr.Unwrap(); unwrapped != nil {
			t.Fatalf("nil ToolError.Unwrap() = %v, want nil", unwrapped)
		}
		var nilValidation *ValidationError
		if got, want := nilValidation.Error(), nilErrorText; got != want {
			t.Fatalf("nil ValidationError.Error() = %q, want %q", got, want)
		}
		err := NewValidationError("tool_id", ReasonIDInvalidFormat, "bad format")
		if got, want := err.Error(), "tools: validation failed: tool_id: id_invalid_format: bad format"; got != want {
			t.Fatalf("ValidationError.Error() = %q, want %q", got, want)
		}
	})

	t.Run("Should report no reason for generic errors", func(t *testing.T) {
		t.Parallel()

		if reason, ok := ReasonOf(errors.New("plain")); ok || reason != "" {
			t.Fatalf("ReasonOf(generic) = %q, %v; want empty false", reason, ok)
		}
	})
}

func TestSourceKindJSON(t *testing.T) {
	t.Parallel()

	t.Run("Should encode and decode source aliases as strings", func(t *testing.T) {
		t.Parallel()

		data, err := json.Marshal(ToolSourceExtension)
		if err != nil {
			t.Fatalf("json.Marshal(ToolSourceExtension) error = %v", err)
		}
		if got, want := string(data), `"extension"`; got != want {
			t.Fatalf("json.Marshal(ToolSourceExtension) = %s, want %s", got, want)
		}

		var decoded ToolSource
		if err := json.Unmarshal(data, &decoded); err != nil {
			t.Fatalf("json.Unmarshal(ToolSource) error = %v", err)
		}
		if decoded != ToolSourceExtension {
			t.Fatalf("decoded ToolSource = %s, want %s", decoded, ToolSourceExtension)
		}
	})
}

func fmtErrorFromCanonicalSegment(raw string) error {
	_, err := CanonicalIDSegment(raw)
	return err
}

func TestResultViewDescriptorContract(t *testing.T) {
	t.Parallel()
	t.Run("Should round trip and isolate both view schemas and digests", func(t *testing.T) {
		t.Parallel()
		d := resultViewDispatchDescriptor()
		normalized, err := DescriptorWithSchemaDigests(d)
		if err != nil {
			t.Fatal(err)
		}
		fullDigest, err := SchemaDigest(d.OutputViews.Full.Schema)
		if err != nil {
			t.Fatal(err)
		}
		if normalized.OutputViews.Full.Digest != fullDigest ||
			normalized.OutputViews.Compact.Digest != normalized.OutputSchemaDigest {
			t.Fatalf("digests=%#v", normalized.OutputViews)
		}
		round := normalized.Tool().Descriptor()
		if !reflect.DeepEqual(round.OutputViews, normalized.OutputViews) {
			t.Fatalf("round trip=%#v", round.OutputViews)
		}
		cloned := cloneDescriptor(round)
		cloned.OutputViews.Full.Schema[0] = '!'
		if normalized.OutputViews.Full.Schema[0] != '{' || round.OutputViews.Full.Schema[0] != '{' {
			t.Fatal("schema aliases clone")
		}
		for _, view := range []*ResultViewContract{&round.OutputViews.Compact, &round.OutputViews.Full} {
			original := view.Digest
			view.Digest = "wrong"
			if _, err := DescriptorWithSchemaDigests(round); err == nil {
				t.Fatal("mismatched digest accepted")
			}
			view.Digest = original
		}
	})
	for _, tc := range []struct {
		name   string
		mutate func(*Descriptor)
	}{
		{"Should reject an open compact root", func(d *Descriptor) {
			d.OutputViews.Compact.Schema = json.RawMessage(`{"type":"object"}`)
			d.OutputSchema = d.OutputViews.Compact.Schema
		}},
		{"Should reject an open nested compact object", func(d *Descriptor) {
			d.OutputViews.Compact.Schema = json.RawMessage(`{"type":"object","properties":{"nested":{"type":"object"}},"additionalProperties":false}`)
			d.OutputSchema = d.OutputViews.Compact.Schema
		}},
		{"Should reject a mismatched default schema", func(d *Descriptor) { d.OutputSchema = json.RawMessage(`{"type":"object"}`) }},
		{"Should reject views on a non-native backend", func(d *Descriptor) {
			other := extensionDenyAllDescriptor()
			d.ID = other.ID
			d.Backend = other.Backend
			d.Source = other.Source
		}},
		{"Should reject views without the selector", func(d *Descriptor) { d.InputSchema = validDispatchDescriptor().InputSchema }},
		{"Should reject a selector without views", func(d *Descriptor) { d.OutputViews = nil }},
		{"Should reject a required selector", func(d *Descriptor) {
			d.InputSchema = json.RawMessage(`{"type":"object","required":["result_view"],"properties":{"result_view":` + ResultViewSelectorSchema + `}}`)
		}},
		{"Should reject an annotated selector", func(d *Descriptor) {
			d.InputSchema = json.RawMessage(`{"type":"object","properties":{"result_view":{"type":"string","enum":["compact","full"],"description":"extra"}}}`)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			d := resultViewDispatchDescriptor()
			tc.mutate(&d)
			if err := d.Validate(); err == nil {
				t.Fatal("invalid descriptor accepted")
			}
		})
	}
	// Invariant: compact views stay closed through tuple items; a false subschema admits no open object.
	for _, tc := range []struct{ name, pair, wantPath string }{
		{
			"Should reject an open object inside a draft-07 tuple",
			`{"type":"array","items":[{"type":"object"}]}`, ".properties.pair.items[0]",
		},
		{
			"Should reject an open object in tuple additionalItems",
			`{"type":"array","items":[],"additionalItems":{"type":"object"}}`, ".properties.pair.additionalItems",
		},
		{
			"Should reject a true subschema inside a draft-07 tuple",
			`{"type":"array","items":[true]}`, ".properties.pair.items[0]",
		},
		{
			"Should allow closed objects inside a draft-07 tuple",
			`{"type":"array","items":[{"type":"object","additionalProperties":false}]}`, "",
		},
		{"Should allow a false subschema inside a draft-07 tuple", `{"type":"array","items":[false]}`, ""},
		{"Should reject boolean true array items", `{"type":"array","items":true}`, ".properties.pair.items"},
		{
			"Should reject boolean true tuple additionalItems",
			`{"type":"array","items":[],"additionalItems":true}`, ".properties.pair.additionalItems",
		},
		{"Should allow boolean false array items", `{"type":"array","items":false}`, ""},
		{
			"Should ignore additionalItems beside a single items schema",
			`{"type":"array","items":{"type":"string"},"additionalItems":true}`, "",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			d := resultViewDispatchDescriptor()
			d.OutputViews.Compact.Schema = json.RawMessage(
				`{"type":"object","additionalProperties":false,"properties":{"pair":` + tc.pair + `}}`,
			)
			d.OutputSchema = d.OutputViews.Compact.Schema
			err := d.Validate()
			if tc.wantPath == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), "compact objects must be closed") ||
				!strings.Contains(err.Error(), "output_views.compact.schema"+tc.wantPath) {
				t.Fatalf("Validate() = %v, want the closure error at %s", err, tc.wantPath)
			}
		})
	}
	t.Run("Should allow explicitly free-form content maps", func(t *testing.T) {
		t.Parallel()
		d := resultViewDispatchDescriptor()
		d.OutputViews.Compact.Schema = json.RawMessage(`{"type":"object","x-compozy-free-form":true}`)
		d.OutputSchema = d.OutputViews.Compact.Schema
		if err := d.Validate(); err != nil {
			t.Fatal(err)
		}
	})
}

func TestApprovalOperationInput(t *testing.T) {
	t.Parallel()
	for _, input := range []string{
		`{"result_view":"full","z":1e2,"a":{"result_view":"keep"}}`,
		`{"z":1e2,"result_view":"compact","a":{"result_view":"keep"}}`,
		`{"z":1e2,"a":{"result_view":"keep"},"result_view":"full"}`,
		`{"z":1e2,"result_view":"full","a":{"result_view":"keep"},"result_view":"compact"}`,
	} {
		t.Run("Should preserve operation bytes for "+input, func(t *testing.T) {
			t.Parallel()
			d := resultViewDispatchDescriptor()
			want := `{"z":1e2,"a":{"result_view":"keep"}}`
			if got := ApprovalOperationInput(d, json.RawMessage(input)); string(got) != want {
				t.Fatalf("got=%s want=%s", got, want)
			}
			d.Backend.Kind = BackendMCP
			if got := ApprovalOperationInput(d, json.RawMessage(input)); string(got) != input {
				t.Fatalf("non-native input=%s", got)
			}
		})
	}
}
