package tools

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/compozy/compozy/internal/workspaceaccess"
)

func TestEffectivePolicyEvaluator(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	externalRead := mcpDescriptor("mcp__github__search", "github", "search")
	builtinWrite := validDescriptor()
	builtinWrite.ID = "compozy__task_update"
	builtinWrite.ReadOnly = false
	builtinWrite.Risk = RiskMutating

	// Invariant: a Continue that stops the source asks at edit permission levels.
	// Owner: effective policy ceiling. Suite: TestEffectivePolicyEvaluator.
	t.Run("Should approve ordinary Continue and ask before replacing its source", func(t *testing.T) {
		t.Parallel()
		descriptor := validDescriptor()
		descriptor.ID, descriptor.Risk, descriptor.ReadOnly = ToolIDSessionContinue, RiskMutating, false
		for _, mode := range []PermissionMode{PermissionModeApproveEdits, PermissionModeAuto, PermissionModeApproveAll} {
			for _, tc := range []struct{ name, input string }{
				{"Should use ordinary Continue with an omitted flag", `{}`},
				{"Should use ordinary Continue with an explicit false flag", `{"replace_source":false}`},
				{"Should use stop-class approval when replacing the source", `{"replace_source":true}`},
			} {
				t.Run(tc.name+" in "+string(mode), func(t *testing.T) {
					t.Parallel()
					evaluator, err := NewEffectivePolicyEvaluator(PolicyInputs{
						SystemPermissionMode: mode, ApprovalAvailable: true,
					}, ToolsetCatalog{}, []ToolID{descriptor.ID})
					if err != nil {
						t.Fatal(err)
					}
					decision, err := evaluator.EvaluateInput(descriptor, json.RawMessage(tc.input))
					ask := mode != PermissionModeApproveAll && tc.input == `{"replace_source":true}`
					if err != nil || !decision.Callable || decision.ApprovalRequired != ask {
						t.Fatalf(
							"Continue(%s, %s) = %+v, %v, want approval required %t",
							mode,
							tc.input,
							decision,
							err,
							ask,
						)
					}
				})
			}
		}
	})

	t.Run("Should reject invalid descriptors supplied outside the registry index", func(t *testing.T) {
		t.Parallel()

		descriptor := validDescriptor()
		evaluator, err := NewEffectivePolicyEvaluator(
			DefaultPolicyInputs(),
			ToolsetCatalog{},
			[]ToolID{descriptor.ID},
		)
		if err != nil {
			t.Fatalf("NewEffectivePolicyEvaluator() error = %v", err)
		}
		descriptor.InputSchema = []byte("{")
		_, err = evaluator.Evaluate(t.Context(), Scope{}, descriptor)
		requireReason(t, err, ReasonSchemaInvalid)
	})

	t.Run("Should let explicit denies override allows toolsets trusted sources and approve all", func(t *testing.T) {
		t.Parallel()

		allowPattern, err := ParseToolPattern("mcp__github__*")
		if err != nil {
			t.Fatalf("ParseToolPattern(allow) error = %v", err)
		}
		denyPattern, err := ParseToolPattern("mcp__github__search")
		if err != nil {
			t.Fatalf("ParseToolPattern(deny) error = %v", err)
		}
		catalog, err := NewToolsetCatalog(Toolset{ID: "mcp__github_read", Tools: []string{"mcp__github__*"}})
		if err != nil {
			t.Fatalf("NewToolsetCatalog() error = %v", err)
		}
		evaluator, err := NewEffectivePolicyEvaluator(PolicyInputs{
			SystemPermissionMode: PermissionModeApproveAll,
			TrustedSources: []SourceGrant{
				{Kind: SourceMCP, Owner: "github"},
			},
			AllowTools:    []ToolPattern{allowPattern},
			AllowToolsets: []ToolsetID{"mcp__github_read"},
			DenyTools:     []ToolPattern{denyPattern},
		}, catalog, []ToolID{externalRead.ID})
		if err != nil {
			t.Fatalf("NewEffectivePolicyEvaluator() error = %v", err)
		}
		decision, err := evaluator.Evaluate(ctx, Scope{}, externalRead)
		if err != nil {
			t.Fatalf("Evaluate() error = %v", err)
		}
		if decision.Callable || decision.VisibleToSession {
			t.Fatalf("decision = %#v, want denied and hidden", decision)
		}
		if decision.RegistryPolicyResult != policyResultDenied {
			t.Fatalf("RegistryPolicyResult = %q, want %q", decision.RegistryPolicyResult, policyResultDenied)
		}
		requireDecisionReason(t, decision, ReasonPolicyDenied)
	})

	t.Run("Should preserve exact MCP policy matches and recognize encoded IDs in server narrowing", func(t *testing.T) {
		t.Parallel()

		legacy, err := mcpRegistryDescriptor(SourceRef{Owner: "github"}, MCPToolDescriptor{
			RawName: "Search.Tool", InputSchema: json.RawMessage(`{"type":"object"}`),
		})
		if err != nil {
			t.Fatal(err)
		}
		encoded, err := mcpRegistryDescriptor(SourceRef{Owner: "github"}, MCPToolDescriptor{
			RawName: "_search_tool", InputSchema: json.RawMessage(`{"type":"object"}`),
		})
		if err != nil {
			t.Fatal(err)
		}
		patterns, err := ParseToolPatterns([]string{"mcp__github__*", "mcp__github__search_tool"})
		if err != nil {
			t.Fatal(err)
		}
		universe := []ToolID{legacy.ID, encoded.ID}
		inputs := PolicyInputs{
			SystemPermissionMode: PermissionModeApproveAll,
			ExternalDefault:      ExternalDefaultEnabled,
			AllowTools:           patterns[:1],
			DenyTools:            patterns[1:],
		}
		evaluator, err := NewEffectivePolicyEvaluator(inputs, ToolsetCatalog{}, universe)
		if err != nil {
			t.Fatal(err)
		}
		legacyDecision, err := evaluator.Evaluate(ctx, Scope{}, legacy)
		if err != nil {
			t.Fatal(err)
		}
		requireDecisionReason(t, legacyDecision, ReasonPolicyDenied)
		encodedDecision, err := evaluator.Evaluate(ctx, Scope{}, encoded)
		if err != nil || !encodedDecision.Callable {
			t.Fatalf("encoded tool under server wildcard = %+v, %v, want callable", encodedDecision, err)
		}
		legacyPrefix, err := ParseToolPattern("mcp__github__raw_*")
		if err != nil {
			t.Fatal(err)
		}
		if legacyPrefix.Match(encoded.ID) || !legacyPrefix.Match("mcp__github__raw_status") {
			t.Fatal("raw_* must match a legacy tool prefix without covering the encoding segment")
		}
		inputs.DenyTools = nil
		inputs.Session = SessionToolPolicy{
			Enforced: true, MCPByServer: true, MCPServers: []string{"github"}, Tools: []ToolID{encoded.ID},
		}
		evaluator, err = NewEffectivePolicyEvaluator(inputs, ToolsetCatalog{}, universe)
		if err != nil {
			t.Fatal(err)
		}
		legacyDecision, err = evaluator.Evaluate(ctx, Scope{}, legacy)
		if err != nil || legacyDecision.Callable {
			t.Fatalf("legacy tool under encoded-only session grant = %+v, %v, want denied", legacyDecision, err)
		}
		requireDecisionReason(t, legacyDecision, ReasonSessionDenied)
	})

	t.Run("Should report policy denials beside the disabled source when tools are disabled", func(t *testing.T) {
		t.Parallel()

		denyPattern, err := ParseToolPattern("compozy__task_update")
		if err != nil {
			t.Fatalf("ParseToolPattern(deny) error = %v", err)
		}
		for _, tc := range []struct {
			name   string
			inputs PolicyInputs
			want   []ReasonCode
		}{
			{
				name:   "no other restriction",
				inputs: PolicyInputs{ToolsDisabled: true},
				want:   []ReasonCode{ReasonSourceDisabled},
			},
			{
				name:   "operator deny list",
				inputs: PolicyInputs{ToolsDisabled: true, DenyTools: []ToolPattern{denyPattern}},
				want:   []ReasonCode{ReasonSourceDisabled, ReasonPolicyDenied},
			},
			{
				name:   "agent deny list",
				inputs: PolicyInputs{ToolsDisabled: true, Agent: AgentToolPolicy{DenyTools: []ToolPattern{denyPattern}}},
				want:   []ReasonCode{ReasonSourceDisabled, ReasonPolicyDenied},
			},
			{
				name:   "enforced session allowlist",
				inputs: PolicyInputs{ToolsDisabled: true, Session: SessionToolPolicy{Enforced: true}},
				want:   []ReasonCode{ReasonSourceDisabled, ReasonSessionDenied},
			},
		} {
			t.Run("Should report "+tc.name, func(t *testing.T) {
				t.Parallel()

				evaluator, err := NewEffectivePolicyEvaluator(tc.inputs, ToolsetCatalog{}, []ToolID{builtinWrite.ID})
				if err != nil {
					t.Fatalf("NewEffectivePolicyEvaluator() error = %v", err)
				}
				decision, err := evaluator.Evaluate(ctx, Scope{}, builtinWrite)
				if err != nil {
					t.Fatalf("Evaluate() error = %v", err)
				}
				if decision.Callable || decision.VisibleToSession {
					t.Fatalf("decision = %#v, want denied and hidden", decision)
				}
				if decision.RegistryPolicyResult != policyResultDisabled {
					t.Fatalf("RegistryPolicyResult = %q, want %q", decision.RegistryPolicyResult, policyResultDisabled)
				}
				if !slices.Equal(decision.ReasonCodes, tc.want) {
					t.Fatalf("ReasonCodes = %v, want %v", decision.ReasonCodes, tc.want)
				}
			})
		}
	})

	t.Run("Should not approve untrusted external read only tools with approve reads", func(t *testing.T) {
		t.Parallel()

		evaluator, err := NewEffectivePolicyEvaluator(PolicyInputs{
			SystemPermissionMode: PermissionModeApproveReads,
			ExternalDefault:      ExternalDefaultDisabled,
		}, ToolsetCatalog{}, []ToolID{externalRead.ID})
		if err != nil {
			t.Fatalf("NewEffectivePolicyEvaluator() error = %v", err)
		}
		decision, err := evaluator.Evaluate(ctx, Scope{}, externalRead)
		if err != nil {
			t.Fatalf("Evaluate() error = %v", err)
		}
		if decision.Callable {
			t.Fatalf("decision.Callable = true, want false: %#v", decision)
		}
		if decision.SourcePolicyResult != policyResultDenied {
			t.Fatalf("SourcePolicyResult = %q, want %q", decision.SourcePolicyResult, policyResultDenied)
		}
		requireDecisionReason(t, decision, ReasonSourceDisabled)
	})

	t.Run("Should allow trusted external read only sources under approve reads", func(t *testing.T) {
		t.Parallel()

		evaluator, err := NewEffectivePolicyEvaluator(PolicyInputs{
			SystemPermissionMode: PermissionModeApproveReads,
			ExternalDefault:      ExternalDefaultDisabled,
			TrustedSources:       []SourceGrant{{Kind: SourceMCP, Owner: "github"}},
		}, ToolsetCatalog{}, []ToolID{externalRead.ID})
		if err != nil {
			t.Fatalf("NewEffectivePolicyEvaluator() error = %v", err)
		}
		decision, err := evaluator.Evaluate(ctx, Scope{}, externalRead)
		if err != nil {
			t.Fatalf("Evaluate() error = %v", err)
		}
		if !decision.Callable || !decision.VisibleToSession {
			t.Fatalf("decision = %#v, want callable trusted read-only source", decision)
		}
		if decision.SourcePolicyResult != policyResultTrusted {
			t.Fatalf("SourcePolicyResult = %q, want %q", decision.SourcePolicyResult, policyResultTrusted)
		}
	})

	t.Run("Should apply ACP permission mode as ceiling above registry grants", func(t *testing.T) {
		t.Parallel()

		allowPattern, err := ParseToolPattern("compozy__task_update")
		if err != nil {
			t.Fatalf("ParseToolPattern() error = %v", err)
		}
		evaluator, err := NewEffectivePolicyEvaluator(PolicyInputs{
			SystemPermissionMode: PermissionModeApproveReads,
			AllowTools:           []ToolPattern{allowPattern},
		}, ToolsetCatalog{}, []ToolID{builtinWrite.ID})
		if err != nil {
			t.Fatalf("NewEffectivePolicyEvaluator() error = %v", err)
		}
		decision, err := evaluator.Evaluate(ctx, Scope{}, builtinWrite)
		if err != nil {
			t.Fatalf("Evaluate() error = %v", err)
		}
		if decision.Callable || !decision.ApprovalRequired {
			t.Fatalf("decision = %#v, want approval-required denial without approval channel", decision)
		}
		requireDecisionReason(t, decision, ReasonApprovalRequired)
		requireDecisionReason(t, decision, ReasonApprovalUnreachable)
	})

	t.Run("Should not prompt for terminal input under approve reads", func(t *testing.T) {
		t.Parallel()

		terminalWrite := builtinWrite
		terminalWrite.ID = ToolIDTerminalWrite
		terminalWrite.Risk = RiskDestructive
		evaluator, err := NewEffectivePolicyEvaluator(PolicyInputs{
			SystemPermissionMode: PermissionModeApproveReads,
			ApprovalAvailable:    true,
		}, ToolsetCatalog{}, []ToolID{terminalWrite.ID})
		if err != nil {
			t.Fatalf("NewEffectivePolicyEvaluator() error = %v", err)
		}
		decision, err := evaluator.Evaluate(ctx, Scope{}, terminalWrite)
		if err != nil {
			t.Fatalf("Evaluate() error = %v", err)
		}
		if !decision.Callable || decision.ApprovalRequired {
			t.Fatalf("decision = %#v, want direct terminal input", decision)
		}
	})

	t.Run("Should require approval for terminal input under deny all", func(t *testing.T) {
		t.Parallel()

		terminalWrite := builtinWrite
		terminalWrite.ID = ToolIDTerminalWrite
		terminalWrite.Risk = RiskDestructive
		evaluator, err := NewEffectivePolicyEvaluator(PolicyInputs{
			SystemPermissionMode: PermissionModeDenyAll,
			ApprovalAvailable:    true,
		}, ToolsetCatalog{}, []ToolID{terminalWrite.ID})
		if err != nil {
			t.Fatalf("NewEffectivePolicyEvaluator() error = %v", err)
		}
		decision, err := evaluator.Evaluate(ctx, Scope{}, terminalWrite)
		if err != nil {
			t.Fatalf("Evaluate() error = %v", err)
		}
		if !decision.Callable || !decision.ApprovalRequired {
			t.Fatalf("decision = %#v, want approval-gated terminal input", decision)
		}
		requireDecisionReason(t, decision, ReasonApprovalRequired)
	})

	// Invariant: extension runtime names do not replace logical names in session server grants.
	// Owner: effective tool policy; canonical suite: TestEffectivePolicyEvaluator.
	t.Run("Should match logical MCP grants while retaining runtime tool identity", func(t *testing.T) {
		t.Parallel()
		descriptor, err := mcpRegistryDescriptor(
			SourceRef{
				Kind:          SourceMCP,
				Owner:         "github.github",
				RawServerName: "github.github",
				ResourceID:    "extension-github",
			},
			MCPToolDescriptor{RawName: "search", ReadOnly: true, InputSchema: []byte(`{"type":"object"}`)},
		)
		if err != nil {
			t.Fatal(err)
		}
		for _, grant := range []string{"github", "github.github", "other"} {
			evaluator, err := NewEffectivePolicyEvaluator(PolicyInputs{
				SystemPermissionMode: PermissionModeApproveAll,
				ExternalDefault:      ExternalDefaultEnabled,
				MCPResourceNames:     map[string]string{"extension-github": "github"},
				Session: SessionToolPolicy{
					Enforced:   true,
					Tools:      []ToolID{descriptor.ID},
					MCPServers: []string{grant},
				},
			}, ToolsetCatalog{}, []ToolID{descriptor.ID})
			if err != nil {
				t.Fatal(err)
			}
			decision, err := evaluator.Evaluate(ctx, Scope{}, descriptor)
			if err != nil || decision.Callable != (grant == "github") {
				t.Fatalf("grant %s for %s: %+v, %v", grant, descriptor.ID, decision, err)
			}
		}
	})

	// Invariant: a removed catalog resource cannot regain a server grant through its runtime name.
	// Owner: effective tool policy; canonical suite: TestEffectivePolicyEvaluator.
	t.Run("Should reject removed resource identities before runtime fallback", func(t *testing.T) {
		t.Parallel()
		for _, resourceID := range []string{"removed", ""} {
			descriptor := mcpDescriptor("mcp__github__search", "github", "search")
			descriptor.Source.ResourceID = resourceID
			evaluator, err := NewEffectivePolicyEvaluator(PolicyInputs{
				SystemPermissionMode: PermissionModeApproveAll,
				ExternalDefault:      ExternalDefaultEnabled,
				MCPResourceNames:     map[string]string{},
				Session: SessionToolPolicy{
					Enforced:   true,
					Tools:      []ToolID{descriptor.ID},
					MCPServers: []string{"github"},
				},
			}, ToolsetCatalog{}, []ToolID{descriptor.ID})
			if err != nil {
				t.Fatal(err)
			}
			decision, err := evaluator.Evaluate(ctx, Scope{}, descriptor)
			if err != nil || decision.Callable != (resourceID == "") {
				t.Fatalf("resource %q: %+v, %v", resourceID, decision, err)
			}
		}
	})

	t.Run("Should retain concrete MCP tool narrowing inside an allowed server", func(t *testing.T) {
		t.Parallel()
		for _, tool := range []string{"lookup", "delete"} {
			descriptor := validDescriptor()
			descriptor.ID = ToolID("mcp__docs__" + tool)
			descriptor.Source = SourceRef{Kind: SourceMCP, Owner: "docs", RawServerName: "docs", RawToolName: tool}
			evaluator, err := NewEffectivePolicyEvaluator(
				PolicyInputs{
					SystemPermissionMode: PermissionModeApproveAll,
					ExternalDefault:      ExternalDefaultEnabled,
					Session: SessionToolPolicy{
						Enforced:   true,
						Tools:      []ToolID{"mcp__docs__lookup"},
						MCPServers: []string{"docs"},
					},
				},
				ToolsetCatalog{},
				[]ToolID{descriptor.ID},
			)
			if err != nil {
				t.Fatal(err)
			}
			decision, err := evaluator.Evaluate(ctx, Scope{}, descriptor)
			if err != nil {
				t.Fatal(err)
			}
			if decision.Callable != (tool == "lookup") {
				t.Fatalf("concrete narrowing for %s: %+v", tool, decision)
			}
		}
	})

	// Invariant: native-only narrowing preserves admission by effective MCP server (UT-016).
	// Owner: effective policy evaluator; canonical suite: TestEffectivePolicyEvaluator.
	t.Run("Should admit MCP tools under a native-only override with by-server authority [UT-016]", func(t *testing.T) {
		t.Parallel()
		descriptor := validDescriptor()
		descriptor.ID = "mcp__docs__lookup"
		descriptor.Source = SourceRef{Kind: SourceMCP, Owner: "docs", RawServerName: "docs", RawToolName: "lookup"}
		evaluator, err := NewEffectivePolicyEvaluator(PolicyInputs{
			SystemPermissionMode: PermissionModeApproveAll,
			ExternalDefault:      ExternalDefaultEnabled,
			Session: SessionToolPolicy{
				Enforced:    true,
				Tools:       []ToolID{ToolIDSkillView},
				MCPServers:  []string{"docs"},
				MCPByServer: true,
			},
		}, ToolsetCatalog{}, []ToolID{descriptor.ID, ToolIDSkillView})
		if err != nil {
			t.Fatal(err)
		}
		decision, err := evaluator.Evaluate(ctx, Scope{}, descriptor)
		if err != nil {
			t.Fatal(err)
		}
		if !decision.Callable {
			t.Fatalf("by-server admission was lost: %+v", decision)
		}
	})
	t.Run("Should deny MCP tools under a native-only override without by-server authority", func(t *testing.T) {
		t.Parallel()
		descriptor := validDescriptor()
		descriptor.ID = "mcp__docs__lookup"
		descriptor.Source = SourceRef{Kind: SourceMCP, Owner: "docs", RawServerName: "docs", RawToolName: "lookup"}
		evaluator, err := NewEffectivePolicyEvaluator(PolicyInputs{
			SystemPermissionMode: PermissionModeApproveAll,
			ExternalDefault:      ExternalDefaultEnabled,
			Session: SessionToolPolicy{
				Enforced:    true,
				Tools:       []ToolID{ToolIDSkillView},
				MCPServers:  []string{"docs"},
				MCPByServer: false,
			},
		}, ToolsetCatalog{}, []ToolID{descriptor.ID, ToolIDSkillView})
		if err != nil {
			t.Fatal(err)
		}
		decision, err := evaluator.Evaluate(ctx, Scope{}, descriptor)
		if err != nil {
			t.Fatal(err)
		}
		if decision.Callable || !slices.Contains(decision.ReasonCodes, ReasonSessionDenied) {
			t.Fatalf("native-only tool override was widened: %+v", decision)
		}
	})

	t.Run("Should narrow MCP tools by the session server allowlist", func(t *testing.T) {
		t.Parallel()
		descriptor := validDescriptor()
		descriptor.ID = "mcp__docs__lookup"
		descriptor.Source = SourceRef{Kind: SourceMCP, Owner: "docs", RawServerName: "docs", RawToolName: "lookup"}
		for _, servers := range [][]string{nil, {"docs"}, {"other"}} {
			evaluator, err := NewEffectivePolicyEvaluator(PolicyInputs{
				SystemPermissionMode: PermissionModeApproveAll, ExternalDefault: ExternalDefaultEnabled,
				Session: SessionToolPolicy{Enforced: true, MCPServers: servers, MCPByServer: true},
			}, ToolsetCatalog{}, []ToolID{descriptor.ID})
			if err != nil {
				t.Fatal(err)
			}
			decision, err := evaluator.Evaluate(ctx, Scope{}, descriptor)
			if err != nil {
				t.Fatal(err)
			}
			if decision.Callable != (len(servers) > 0 && servers[0] == "docs") {
				t.Fatalf("servers %v: %+v", servers, decision)
			}
		}
	})

	t.Run("Should enforce session lineage concrete atoms independently", func(t *testing.T) {
		t.Parallel()

		evaluator, err := NewEffectivePolicyEvaluator(PolicyInputs{
			SystemPermissionMode: PermissionModeApproveAll,
			Session: SessionToolPolicy{
				Enforced: true,
				Tools:    []ToolID{"compozy__skill_view"},
			},
		}, ToolsetCatalog{}, []ToolID{builtinWrite.ID, "compozy__skill_view"})
		if err != nil {
			t.Fatalf("NewEffectivePolicyEvaluator() error = %v", err)
		}
		decision, err := evaluator.Evaluate(ctx, Scope{}, builtinWrite)
		if err != nil {
			t.Fatalf("Evaluate() error = %v", err)
		}
		if decision.Callable {
			t.Fatalf("decision.Callable = true, want session denial")
		}
		if decision.SessionPolicyResult != policyResultDenied {
			t.Fatalf("SessionPolicyResult = %q, want %q", decision.SessionPolicyResult, policyResultDenied)
		}
		requireDecisionReason(t, decision, ReasonSessionDenied)
	})

	t.Run("Should hide operator only descriptors from session projections", func(t *testing.T) {
		t.Parallel()

		descriptor := validDescriptor()
		descriptor.ID = "compozy__operator_debug"
		descriptor.Visibility = VisibilityOperator
		evaluator, err := NewEffectivePolicyEvaluator(PolicyInputs{
			SystemPermissionMode: PermissionModeApproveAll,
		}, ToolsetCatalog{}, []ToolID{descriptor.ID})
		if err != nil {
			t.Fatalf("NewEffectivePolicyEvaluator() error = %v", err)
		}
		decision, err := evaluator.Evaluate(ctx, Scope{}, descriptor)
		if err != nil {
			t.Fatalf("Evaluate() error = %v", err)
		}
		if decision.Callable || decision.VisibleToSession {
			t.Fatalf("decision = %#v, want hidden from session", decision)
		}
		requireDecisionReason(t, decision, ReasonVisibilityDenied)
	})
}

func TestPolicyParsingValidationAndApprovalBranches(t *testing.T) {
	t.Parallel()

	t.Run("Should default to ACP approve reads ceiling", func(t *testing.T) {
		t.Parallel()

		mutating := validDescriptor()
		mutating.ID = "compozy__task_update"
		mutating.ReadOnly = false
		mutating.Risk = RiskMutating
		evaluator, err := NewEffectivePolicyEvaluator(DefaultPolicyInputs(), ToolsetCatalog{}, []ToolID{mutating.ID})
		if err != nil {
			t.Fatalf("NewEffectivePolicyEvaluator() error = %v", err)
		}
		decision, err := evaluator.Evaluate(t.Context(), Scope{}, mutating)
		if err != nil {
			t.Fatalf("Evaluate() error = %v", err)
		}
		if decision.SystemPermissionMode != string(PermissionModeApproveReads) {
			t.Fatalf("SystemPermissionMode = %q, want approve-reads", decision.SystemPermissionMode)
		}
		if decision.Callable || !decision.ApprovalRequired {
			t.Fatalf("decision = %#v, want default approve-reads ceiling to require approval", decision)
		}
	})

	t.Run("Should parse source grants and reject unsupported grant kinds", func(t *testing.T) {
		t.Parallel()

		grant, err := ParseSourceGrant("mcp:github")
		if err != nil {
			t.Fatalf("ParseSourceGrant() error = %v", err)
		}
		if !grant.Match(SourceRef{Kind: SourceMCP, Owner: "github"}) {
			t.Fatalf("SourceGrant.Match() = false, want true")
		}
		requireReason(t, SourceGrant{Kind: SourceBuiltin, Owner: "daemon"}.Validate("grant"), ReasonSourceDisabled)
		_, err = ParseSourceGrant("builtin:daemon")
		requireReason(t, err, ReasonSourceDisabled)
		_, err = ParseSourceGrant("mcp")
		requireReason(t, err, ReasonSourceDisabled)
	})

	t.Run("Should keep approval-required tools callable when approval channel exists", func(t *testing.T) {
		t.Parallel()

		mutating := validDescriptor()
		mutating.ID = "compozy__task_update"
		mutating.ReadOnly = false
		mutating.Risk = RiskMutating
		evaluator, err := NewEffectivePolicyEvaluator(PolicyInputs{
			SystemPermissionMode: PermissionModeDenyAll,
			ApprovalAvailable:    true,
		}, ToolsetCatalog{}, []ToolID{mutating.ID})
		if err != nil {
			t.Fatalf("NewEffectivePolicyEvaluator() error = %v", err)
		}
		decision, err := evaluator.Evaluate(t.Context(), Scope{}, mutating)
		if err != nil {
			t.Fatalf("Evaluate() error = %v", err)
		}
		if !decision.Callable || !decision.ApprovalRequired {
			t.Fatalf("decision = %#v, want callable with approval required", decision)
		}
	})

	t.Run("Should reject invalid policy modes and external defaults", func(t *testing.T) {
		t.Parallel()

		_, err := NewEffectivePolicyEvaluator(PolicyInputs{
			SystemPermissionMode: PermissionMode("maybe"),
		}, ToolsetCatalog{}, nil)
		requireReason(t, err, ReasonPolicyDenied)
		_, err = NewEffectivePolicyEvaluator(PolicyInputs{
			ExternalDefault: ExternalDefault("maybe"),
		}, ToolsetCatalog{}, nil)
		requireReason(t, err, ReasonSourceDisabled)
	})
}

func requireDecisionReason(t *testing.T, decision EffectiveToolDecision, want ReasonCode) {
	t.Helper()

	if slices.Contains(decision.ReasonCodes, want) {
		return
	}
	t.Fatalf("decision reasons = %#v, want %q", decision.ReasonCodes, want)
}

func TestAgentMemoryPermissionCeiling(t *testing.T) {
	for _, mode := range []PermissionMode{PermissionModeApproveReads, PermissionModeDenyAll} {
		t.Run("Should retain "+string(mode)+" authority for own memory writes", func(t *testing.T) {
			t.Parallel()
			for _, id := range []ToolID{ToolIDAgentMemoryAdd, ToolIDAgentMemoryReplace, ToolIDAgentMemoryRemove} {
				descriptor := validDescriptor()
				descriptor.ID = id
				descriptor.ReadOnly = false
				descriptor.Risk = RiskMutating
				inputs := DefaultPolicyInputs()
				inputs.SystemPermissionMode = mode
				evaluator, err := NewEffectivePolicyEvaluator(inputs, ToolsetCatalog{}, []ToolID{id})
				if err != nil {
					t.Fatal(err)
				}
				decision, err := evaluator.Evaluate(t.Context(), Scope{}, descriptor)
				if err != nil {
					t.Fatal(err)
				}
				if mode == PermissionModeApproveReads && (!decision.Callable || decision.ApprovalRequired) {
					t.Fatalf("unexpected approval: %+v", decision)
				}
				if mode == PermissionModeDenyAll && !decision.ApprovalRequired {
					t.Fatalf("deny-all bypassed: %+v", decision)
				}
			}
		})
	}
}

func TestTriageToolPolicy(t *testing.T) {
	t.Run("Should deny mutations external tools and terminal reads without approvals", func(t *testing.T) {
		t.Parallel()
		read := validDescriptor()
		write := read
		write.ID = "compozy__task_update"
		write.ReadOnly = false
		write.Risk = RiskMutating
		message := write
		message.ID = ToolIDSessionPrompt
		terminal := read
		terminal.ID = "compozy__terminal_read"
		external := mcpDescriptor("mcp__github__search", "github", "search")
		inputs := DefaultPolicyInputs()
		inputs.CheckIn = &CheckInPolicy{Disabled: true}
		inputs.SystemPermissionMode = PermissionModeApproveAll
		inputs.ApprovalAvailable = true
		evaluator, err := NewEffectivePolicyEvaluator(
			inputs,
			ToolsetCatalog{},
			[]ToolID{read.ID, write.ID, message.ID, terminal.ID, external.ID},
		)
		if err != nil {
			t.Fatal(err)
		}
		for _, descriptor := range []Descriptor{write, message, terminal, external} {
			decision, err := evaluator.Evaluate(t.Context(), Scope{}, descriptor)
			if err != nil {
				t.Fatal(err)
			}
			if decision.Callable || decision.ApprovalRequired {
				t.Fatalf("unsafe decision %s: %+v", descriptor.ID, decision)
			}
		}
		decision, err := evaluator.Evaluate(t.Context(), Scope{}, read)
		if err != nil {
			t.Fatal(err)
		}
		if !decision.Callable {
			t.Fatalf("read denied: %+v", decision)
		}
	})
}

func TestCoordinationPermissionLevels(t *testing.T) {
	t.Parallel()
	t.Run("Should require approval before deleting a side family even with approve-all", func(t *testing.T) {
		t.Parallel()
		d := validDescriptor()
		d.ID, d.ReadOnly, d.Risk, d.Destructive = ToolIDSessionSideDelete, false, RiskDestructive, true
		inputs := DefaultPolicyInputs()
		inputs.SystemPermissionMode, inputs.ApprovalAvailable = PermissionModeApproveAll, true
		e, err := NewEffectivePolicyEvaluator(inputs, ToolsetCatalog{}, []ToolID{d.ID})
		if err != nil {
			t.Fatal(err)
		}
		decision, err := e.Evaluate(t.Context(), Scope{}, d)
		if err != nil {
			t.Fatal(err)
		}
		requireDecisionReason(t, decision, ReasonApprovalRequired)
	})
	for _, mode := range []PermissionMode{PermissionModeApproveEdits, PermissionModeAuto} {
		t.Run("Should restrict coordination approvals at "+string(mode), func(t *testing.T) {
			t.Parallel()
			for _, lineage := range []bool{false, true} {
				for _, id := range []ToolID{ToolIDMonitorCreate, ToolIDMonitorCancel, ToolIDSubagentDelegate,
					ToolIDSubagentCancel, ToolIDSessionSpawn, ToolIDSessionPrompt, ToolIDGoalControl,
					ToolIDNotify, "compozy__agent_skill_propose", ToolIDSessionApprove,
					ToolIDSessionClarifyAnswer, ToolIDTerminalExec} {
					d := validDescriptor()
					d.ID = id
					d.ReadOnly = false
					d.Risk = RiskMutating
					e, err := NewEffectivePolicyEvaluator(PolicyInputs{
						SystemPermissionMode: mode, AlwaysOnLineage: lineage, ApprovalAvailable: true,
					}, ToolsetCatalog{}, []ToolID{id})
					if err != nil {
						t.Fatal(err)
					}
					got, err := e.Evaluate(t.Context(), Scope{}, d)
					if err != nil {
						t.Fatal(err)
					}
					wantApproval := id == ToolIDTerminalExec ||
						(!lineage && (id == ToolIDSessionApprove || id == ToolIDSessionClarifyAnswer))
					if !got.Callable || got.ApprovalRequired != wantApproval {
						t.Fatalf("mode=%s lineage=%v id=%s decision=%+v", mode, lineage, id, got)
					}
				}
			}
		})
		t.Run("Should decide builtin tools by declared risk at "+string(mode), func(t *testing.T) {
			t.Parallel()
			mutating := func(id ToolID) Descriptor {
				d := validDescriptor()
				d.ID, d.ReadOnly, d.Risk = id, false, RiskMutating
				return d
			}
			destructive := mutating("compozy__worktree_remove")
			destructive.Risk, destructive.Destructive = RiskDestructive, true
			openWorld := mutating("compozy__provider_usage_refresh")
			openWorld.OpenWorld = true
			external := mcpDescriptor("mcp__github__create_issue", "github", "create_issue")
			external.ReadOnly, external.Risk = false, RiskMutating
			cases := []struct {
				descriptor   Descriptor
				wantApproval bool
			}{
				{mutating("compozy__session_create"), false},
				{mutating("compozy__worktree_create"), false},
				{mutating("compozy__session_worktree_bind"), false},
				{mutating("compozy__session_rename"), false},
				{mutating("compozy__session_link"), false},
				{mutating("compozy__task_update"), false},
				{destructive, true},
				{openWorld, true},
				{external, true},
				{mutating(ToolIDTerminalWrite), true},
				{mutating(ToolIDConfigSet), true},
				{mutating("compozy__hooks_create"), true},
				{mutating("compozy__extensions_install"), true},
				{mutating(ToolIDAgentCreate), true},
				{mutating(ToolIDSessionReparent), true},
				{mutating(ToolIDSessionArchive), true},
				{mutating(ToolIDLoopApprove), true},
				{mutating("compozy__loop_create"), true},
				{mutating("compozy__loop_run"), true},
				{mutating("compozy__automation_jobs_create"), true},
			}
			for _, tc := range cases {
				e, err := NewEffectivePolicyEvaluator(PolicyInputs{
					SystemPermissionMode: mode, AlwaysOnLineage: true, ApprovalAvailable: true,
					ExternalDefault: ExternalDefaultEnabled,
				}, ToolsetCatalog{}, []ToolID{tc.descriptor.ID})
				if err != nil {
					t.Fatal(err)
				}
				got, err := e.Evaluate(t.Context(), Scope{}, tc.descriptor)
				if err != nil {
					t.Fatal(err)
				}
				if !got.Callable || got.ApprovalRequired != tc.wantApproval {
					t.Fatalf("mode=%s id=%s decision=%+v", mode, tc.descriptor.ID, got)
				}
			}
		})
	}
}

func TestCheckInPolicy(t *testing.T) {
	t.Run("Should pass cancellation to unattended evaluation and fail closed without a main", func(t *testing.T) {
		t.Parallel()
		d := validDescriptor()
		d.ID = ToolIDNotify
		d.ReadOnly = false
		d.Risk = RiskMutating
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		p := CheckInPolicy{
			AllowWrites:    []string{string(d.ID)},
			RunsUnattended: func(ctx context.Context, _ Descriptor, _ json.RawMessage) bool { return ctx.Err() == nil },
		}
		if reason := p.denial(ctx, d, nil); reason != ReasonCheckInWriteNeedsApproval {
			t.Fatalf("canceled approval lookup: %s", reason)
		}
		p.NoMainSession = true
		if reason := p.denial(t.Context(), validDescriptor(), nil); reason != ReasonCheckInNoMainSession {
			t.Fatalf("missing main read: %s", reason)
		}
		p.NoMainSession = false
		p.RunsUnattended = nil
		d.ID = ToolIDSessionPrompt
		if reason := p.denial(t.Context(), d, nil); reason != ReasonCheckInToolNotWritable {
			t.Fatalf("writable set order: %s", reason)
		}
	})

	t.Run("Should classify access and bound opt-in writes without approval [UT-001 UT-003 UT-004]", func(t *testing.T) {
		t.Parallel()
		read := validDescriptor()
		if AccessOf(read) != AccessRead {
			t.Fatal("read descriptor classified write")
		}
		for _, mutate := range []func(*Descriptor){func(d *Descriptor) { d.Destructive = true }, func(d *Descriptor) { d.OpenWorld = true }, func(d *Descriptor) { d.RequiresInteraction = true }, func(d *Descriptor) { d.Risk = RiskMutating }, func(d *Descriptor) { d.ReadOnly = false }} {
			d := read
			mutate(&d)
			if AccessOf(d) != AccessWrite {
				t.Fatalf("unsafe read: %+v", d)
			}
		}
		write := mcpDescriptor("mcp__linear__comment", "linear", "comment")
		write.ReadOnly = false
		write.OpenWorld = true
		write.Risk = RiskOpenWorld
		native := read
		native.ID = ToolIDSessionPrompt
		native.ReadOnly = false
		native.Risk = RiskMutating
		for _, tc := range []struct {
			name       string
			d          Descriptor
			selectors  []string
			unattended bool
			reason     ReasonCode
		}{
			{"Should allow a read", read, nil, false, ""},
			{"Should deny clarify even classified read", func() Descriptor { d := read; d.ID = ToolIDClarify; return d }(), nil, true, ReasonCheckInToolNotWritable},
			{"Should deny an unlisted write", write, nil, true, "check_in_write_not_allowed"},
			{"Should allow an exact write", write, []string{string(write.ID)}, true, ""},
			{"Should allow a server selector", write, []string{"mcp__linear__*"}, true, ""},
			{"Should reject a different server", write, []string{"mcp__linear_extra__*"}, true, "check_in_write_not_allowed"},
			{"Should refuse approvals", write, []string{string(write.ID)}, false, "check_in_write_needs_approval"},
			{"Should deny native coordination", native, []string{string(native.ID)}, true, "check_in_tool_not_writable"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				p := CheckInPolicy{
					AllowWrites:    tc.selectors,
					RunsUnattended: func(context.Context, Descriptor, json.RawMessage) bool { return tc.unattended },
				}
				if reason := p.denial(t.Context(), tc.d, nil); reason != tc.reason {
					t.Fatalf("reason=%s want=%s", reason, tc.reason)
				}
			})
		}
	})
}

// Invariant (UT-035/038/094): ask remains per-call for consented external sources,
// dynamic tools never become enabled, and a session ceiling excludes MCP approval mutations.
// Owner: tool policy; canonical suite: TestMCPConsentPolicy.
func TestMCPConsentPolicy(t *testing.T) {
	t.Parallel()
	for _, external := range []ExternalDefault{ExternalDefaultDisabled, ExternalDefaultAsk, ExternalDefaultEnabled} {
		t.Run(string(external), func(t *testing.T) {
			t.Parallel()
			descriptor := mcpDescriptor("mcp__remote__read", "remote", "read")
			inputs := DefaultPolicyInputs()
			inputs.SystemPermissionMode = PermissionModeApproveAll
			inputs.ExternalDefault = external
			inputs.ApprovalAvailable = true
			inputs.AllowSources = []SourceGrant{{Kind: SourceMCP, Owner: "remote"}}
			evaluator, err := NewEffectivePolicyEvaluator(inputs, ToolsetCatalog{}, []ToolID{descriptor.ID})
			if err != nil {
				t.Fatal(err)
			}
			decision, err := evaluator.Evaluate(t.Context(), Scope{}, descriptor)
			if err != nil {
				t.Fatal(err)
			}
			if external == ExternalDefaultAsk {
				requireDecisionReason(t, decision, ReasonApprovalRequired)
			} else if !decision.Callable {
				t.Fatalf("consented source denied: %+v", decision)
			}
			descriptor.Source.Kind = SourceDynamic
			decision, err = evaluator.Evaluate(t.Context(), Scope{}, descriptor)
			if err != nil {
				t.Fatal(err)
			}
			if decision.Callable {
				t.Fatal("dynamic source became callable")
			}
			requireDecisionReason(t, decision, ReasonSourceDisabled)
		})
	}
	descriptor := validDescriptor()
	descriptor.ID = ToolIDMCPAllow
	inputs := DefaultPolicyInputs()
	inputs.SystemPermissionMode = PermissionModeApproveAll
	inputs.Session = SessionToolPolicy{Enforced: true, Tools: []ToolID{"compozy__mcp_list"}}
	evaluator, err := NewEffectivePolicyEvaluator(
		inputs,
		ToolsetCatalog{},
		[]ToolID{descriptor.ID, "compozy__mcp_list"},
	)
	if err != nil {
		t.Fatal(err)
	}
	decision, err := evaluator.Evaluate(t.Context(), Scope{}, descriptor)
	if err != nil {
		t.Fatal(err)
	}
	if decision.Callable {
		t.Fatal("restricted session can mutate MCP approvals")
	}
	requireDecisionReason(t, decision, ReasonSessionDenied)
}

// Invariant [UT-024]: a session grant crosses only its own publisher's agent allow-list check.
// Owner and suite: the effective tool policy evaluator.
func TestSessionToolGrantPolicy(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve restrictions independent of the agent allow list", func(t *testing.T) {
		t.Parallel()
		deny, err := ParseToolPattern("ext__swarm__start")
		if err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct {
			name     string
			change   func(*PolicyInputs, *Descriptor)
			callable bool
			approval bool
		}{
			{name: "same publisher", callable: true},
			{name: "session ceiling", change: func(i *PolicyInputs, _ *Descriptor) { i.Session.Enforced = true }},
			{name: "instance ceiling", change: func(i *PolicyInputs, _ *Descriptor) {
				i.Session.Enforced, i.AlwaysOnLineage = true, true
			}},
			{name: "agent deny", change: func(i *PolicyInputs, _ *Descriptor) {
				i.Agent.DenyTools = []ToolPattern{deny}
			}},
			{name: "registry deny", change: func(i *PolicyInputs, _ *Descriptor) { i.DenyTools = []ToolPattern{deny} }},
			{name: "operator visibility", change: func(_ *PolicyInputs, d *Descriptor) {
				d.Visibility = VisibilityOperator
			}},
			{name: "another publisher", change: func(i *PolicyInputs, _ *Descriptor) {
				i.SessionToolGrants[0].Publisher = "other"
			}},
			{name: "no active grant", change: func(i *PolicyInputs, _ *Descriptor) { i.SessionToolGrants = nil }},
			{name: "source policy", change: func(i *PolicyInputs, _ *Descriptor) {
				i.ExternalDefault = ExternalDefaultDisabled
			}},
			{name: "approval", callable: true, approval: true, change: func(i *PolicyInputs, _ *Descriptor) {
				i.ExternalDefault = ExternalDefaultAsk
			}},
		} {
			t.Run("Should evaluate "+tc.name, func(t *testing.T) {
				t.Parallel()
				descriptor := validDescriptor()
				descriptor.ID = "ext__swarm__start"
				descriptor.Source = SourceRef{Kind: SourceExtension, Owner: "swarm", RawToolName: "start"}
				descriptor.Backend = BackendRef{Kind: BackendExtensionHost, ExtensionID: "swarm", Handler: "start"}
				inputs := PolicyInputs{
					SystemPermissionMode: PermissionModeApproveAll, ApprovalAvailable: true,
					ExternalDefault: ExternalDefaultEnabled, Agent: AgentToolPolicy{Enforced: true},
					SessionToolGrants: []SessionToolGrant{{Publisher: "swarm", Pattern: "ext__swarm__*"}},
				}
				if tc.change != nil {
					tc.change(&inputs, &descriptor)
				}
				evaluator, err := NewEffectivePolicyEvaluator(inputs, ToolsetCatalog{}, []ToolID{descriptor.ID})
				if err != nil {
					t.Fatal(err)
				}
				decision, err := evaluator.Evaluate(t.Context(), Scope{}, descriptor)
				if err != nil || decision.Callable != tc.callable || decision.ApprovalRequired != tc.approval {
					t.Fatalf("decision = %+v, %v; want callable %t, approval %t",
						decision, err, tc.callable, tc.approval)
				}
			})
		}
	})
}

// Invariant: only a proven person can call a tool with operator visibility, and no session can list it.
// Owner and suite: the effective tool policy evaluator.
func TestOperatorVisibilityPolicy(t *testing.T) {
	t.Parallel()

	descriptor := validDescriptor()
	descriptor.Visibility = VisibilityOperator
	inputs := DefaultPolicyInputs()
	inputs.SystemPermissionMode = PermissionModeApproveAll
	operator := func(kind string) Scope { return Scope{Operator: true, ActorKind: kind} }
	for _, tc := range []struct {
		name     string
		scope    Scope
		origin   workspaceaccess.ActorKind
		internal bool
		callable bool
	}{
		{name: "allow a person from a panel", scope: operator("human"), callable: true},
		{
			name: "allow a person from a request", scope: operator(""),
			origin: workspaceaccess.ActorHuman, callable: true,
		},
		{name: "deny a caller without a kind", scope: operator("")},
		{name: "deny a person without the operator scope", scope: Scope{ActorKind: "human"}},
		{name: "deny a session with a human origin", scope: Scope{}, origin: workspaceaccess.ActorHuman},
		{name: "deny an agent request", scope: operator(""), origin: workspaceaccess.ActorAgentSession},
		{name: "deny an app request", scope: operator(""), origin: workspaceaccess.ActorApp},
		{name: "deny the daemon", scope: operator("daemon")},
		{name: "deny an automation", scope: operator("automation")},
		{name: "deny an extension", scope: operator("extension")},
		{name: "deny the command palette", scope: operator("cmd_palette")},
		{
			name: "prefer the scope kind to the request origin", scope: operator("cmd_palette"),
			origin: workspaceaccess.ActorHuman,
		},
		{
			name:  "deny a person kind from the shell of an agent",
			scope: Scope{Operator: true, AgentShell: true, ActorKind: "human"},
		},
		{
			name: "deny a human request from the shell of an agent", scope: Scope{Operator: true, AgentShell: true},
			origin: workspaceaccess.ActorHuman,
		},
		{name: "deny a person on an internal tool", scope: operator("human"), internal: true},
	} {
		t.Run("Should "+tc.name, func(t *testing.T) {
			t.Parallel()
			tool := descriptor
			if tc.internal {
				tool.Visibility = VisibilityInternal
			}
			evaluator, err := NewEffectivePolicyEvaluator(inputs, ToolsetCatalog{}, []ToolID{tool.ID})
			if err != nil {
				t.Fatal(err)
			}
			ctx := t.Context()
			if tc.origin != "" {
				ctx = workspaceaccess.WithOrigin(ctx, workspaceaccess.Origin{Kind: tc.origin})
			}
			decision, err := evaluator.Evaluate(ctx, tc.scope, tool)
			if err != nil || decision.Callable != tc.callable || decision.VisibleToSession {
				t.Fatalf("decision = %+v, %v; want callable %t and hidden", decision, err, tc.callable)
			}
			if !tc.callable {
				requireDecisionReason(t, decision, ReasonVisibilityDenied)
			}
		})
	}

	t.Run("Should keep the other limits for a person", func(t *testing.T) {
		t.Parallel()
		limited := inputs
		pattern, err := ParseToolPattern(descriptor.ID.String())
		if err != nil {
			t.Fatal(err)
		}
		limited.DenyTools = []ToolPattern{pattern}
		evaluator, err := NewEffectivePolicyEvaluator(limited, ToolsetCatalog{}, []ToolID{descriptor.ID})
		if err != nil {
			t.Fatal(err)
		}
		decision, err := evaluator.Evaluate(t.Context(), operator("human"), descriptor)
		if err != nil || decision.Callable {
			t.Fatalf("decision = %+v, %v; want a registry denial", decision, err)
		}
	})

	t.Run("Should not give the decision for a person to the next caller", func(t *testing.T) {
		t.Parallel()
		registry, err := NewRegistry(
			WithProviders(providerWithDescriptors(descriptor.Source, descriptor)),
			WithPolicyInputs(inputs, ToolsetCatalog{}),
		)
		if err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct {
			scope    Scope
			callable bool
		}{
			{scope: operator("human"), callable: true},
			{scope: operator("daemon")},
			{scope: operator("human"), callable: true},
		} {
			views, err := registry.PolicyProjection(t.Context(), tc.scope, inputs)
			if err != nil || len(views) != 1 || views[0].Decision.Callable != tc.callable {
				t.Fatalf("projection for %q = %+v, %v; want callable %t", tc.scope.ActorKind, views, err, tc.callable)
			}
		}
		listed, err := registry.SessionProjection(t.Context(), Scope{SessionID: "sess-1"})
		if err != nil || len(listed) != 0 {
			t.Fatalf("session tools = %+v, %v; want none", listed, err)
		}
	})
}

func TestOptionalWildcardPolicyPatternsAllowEmptyUniverseMatches(t *testing.T) {
	t.Parallel()

	allowPatterns, err := ParseToolPatterns([]string{"compozy__skill_view", "mcp__github__*"})
	if err != nil {
		t.Fatalf("ParseToolPatterns() error = %v", err)
	}
	inputs := DefaultPolicyInputs()
	inputs.SystemPermissionMode = PermissionModeApproveAll
	inputs.AllowTools = allowPatterns
	inputs.Agent = AgentToolPolicy{Enforced: true, Tools: allowPatterns}

	descriptor := validDescriptor()
	descriptor.ID = "compozy__skill_view"

	evaluator, err := NewEffectivePolicyEvaluator(inputs, ToolsetCatalog{}, []ToolID{descriptor.ID})
	if err != nil {
		t.Fatalf("NewEffectivePolicyEvaluator() error = %v, want nil when wildcard matches zero tools", err)
	}
	decision, err := evaluator.Evaluate(t.Context(), Scope{}, descriptor)
	if err != nil {
		t.Fatalf("Evaluate() error = %v", err)
	}
	if !decision.Callable {
		t.Fatalf("Evaluate() decision = %+v, want callable native tool", decision)
	}
}
