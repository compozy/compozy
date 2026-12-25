// Suite: retained tool identity
// Invariant: presentation can improve without weakening audit, lifecycle or workspace facts.
// Boundary IN: retained ACP fields and structured outcomes.
// Boundary OUT: descriptor lookup and transcript projection.
package toolmeta_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/toolmeta"
	"github.com/compozy/compozy/internal/tools"
)

func TestInferCanonicalIdentity(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		provider, name, kind, input, id, target string
		rank                                    uint8
	}{
		{"claude", "Read", "read", `{"file_path":"/work/src/a.go"}`, "Read", "src/a.go", 4},
		{"agy", "File a", "read", `{"Path":"a"}`, "Read", "a", 3},
		{"agy", "File b", "read", `{"AbsolutePath":"/work/b"}`, "Read", "b", 3},
		{"gemini", "write_file", "edit", `{"filePath":"b"}`, "Write", "b", 4},
		{"opencode", "Edit", "edit", `{"TargetFile":"c"}`, "Edit", "c", 4},
		{"pi", "delete", "delete", `{"path":"d"}`, "Delete", "d", 4},
		{"codex", "Move files", "move", `{"source":"src","destination":"dst"}`, "Move", "src → dst", 3},
		{"codex", "Move files", "move", `{"DestinationPath":"dst"}`, "Move", "dst", 3},
		{"pi", "grep", "search", `{"pattern":"needle"}`, "Grep", "needle", 4},
		{"agy", "Looking for text", "search", `{"Query":"text"}`, "Grep", "text", 3},
		{"gemini", "web_fetch", "fetch", `{"url":"https://a:b@site.org/a?token=s#x"}`, "WebFetch", "https://site.org/a", 4},
		{"claude", "Bash", "execute", `{"command":"echo ok"}`, "Bash", "echo ok", 4},
		{"agy", "Bash", "execute", `{"CommandLine":"python3 -c \"\nprint(1)\""}`, "Bash", `python3 -c "…"`, 4},
		{"codex", "exec_command", "execute", `{"cmd":"pwd"}`, "Bash", "pwd", 4},
	} {
		t.Run("Should normalize "+tc.provider+" "+tc.name, func(t *testing.T) {
			t.Parallel()
			got := toolmeta.InferCanonicalIdentity(
				toolmeta.IdentityInput{
					ToolName:           tc.name,
					ToolKind:           tc.kind,
					RawInput:           json.RawMessage(tc.input),
					WorkspaceRoot:      "/work",
					KnownWorkspaceRoot: true,
				},
			)
			if got.CanonicalToolID != tc.id || got.Target != tc.target || got.Strength != tc.rank ||
				got.ToolKind != tc.kind {
				t.Fatalf("identity = %+v, want %s %q rank %d", got, tc.id, tc.target, tc.rank)
			}
		})
	}
}

func TestRegistryIdentity(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"ext__github__list", "compozy__tool_search", "mcp__github__list"} {
		if got := toolmeta.ResolveRegistryToolID(toolmeta.ToolIdentity{CanonicalToolID: name}); got != name {
			t.Errorf("registry ID = %q, want %q", got, name)
		}
	}
	for _, tool := range []string{"List.All", "list-issues", "issues:list", "state__updated", "123", "raw?", "🔭", "K", strings.Repeat("a", 65)} {
		want, err := tools.Canonicalize("my-Server", tool)
		got := toolmeta.ResolveRegistryToolID(toolmeta.ToolIdentity{MCPServer: "my-Server", MCPTool: tool})
		if got != want.String() || strings.Contains(got, ":") || err == nil && tools.ToolID(got).Validate() != nil {
			t.Errorf("registry ID for %q = %q, want %q (%v)", tool, got, want, err)
		}
	}
	for _, name := range []string{"src/app.ts", "../fixtures", "file:/tmp", "server/tool/more", "compozy__bad:tool"} {
		if id, ok := toolmeta.ParsePresentationTitle(name); ok {
			t.Errorf("parsed %q as %+v", name, id)
		}
	}
	for _, name := range []string{"server:tool", "server/tool"} {
		id := toolmeta.InferCanonicalIdentity(toolmeta.IdentityInput{ToolName: name})
		if id.CanonicalToolID != "mcp__server__tool" || id.Strength != 2 {
			t.Errorf("pair %q: %+v", name, id)
		}
		if id := toolmeta.InferCanonicalIdentity(
			toolmeta.IdentityInput{ToolName: name, ToolKind: "read"},
		); id.Category == toolmeta.CategoryMCP {
			t.Errorf("split read path %q", name)
		}
	}
	const prose = "MCP Tool compozy__tool_search"
	if id, ok := toolmeta.ParsePresentationTitle(
		prose,
	); !ok || id.Strength != 1 || id.CanonicalToolID != "compozy__tool_search" ||
		toolmeta.NormalizeHostedToolName(prose) != prose {
		t.Fatalf("presentation changed dispatch: %+v", id)
	}
}

func TestToolArgumentWrappers(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ input, id string }{
		{`{"ServerName":"compozy-hosted-tools","ToolName":"compozy__tool_search","Arguments":{"query":"a"}}`, "compozy__tool_search"},
		{`{"server":"compozy-hosted-tools","tool":"ext__foo__lookup","arguments":{"query":"a"}}`, "ext__foo__lookup"},
		{`{"server":"github","tool":"lookup","arguments":{"query":"a"}}`, "mcp__github__lookup"},
	} {
		raw := json.RawMessage(tc.input)
		id := toolmeta.InferCanonicalIdentity(toolmeta.IdentityInput{ToolKind: "read", RawInput: raw})
		key, args := toolmeta.UnwrapToolArguments(id, raw)
		if key != tc.id || id.Category != toolmeta.CategoryMCP || id.Strength != 4 || string(args) != `{"query":"a"}` ||
			string(raw) != tc.input {
			t.Fatalf("identity=%+v args=%s outer=%s", id, args, raw)
		}
	}
	hosted := toolmeta.InferCanonicalIdentity(
		toolmeta.IdentityInput{ToolName: "mcp__compozy-hosted-tools__compozy__notify"},
	)
	raw := json.RawMessage(`{"ServerName":"compozy-hosted-tools","Arguments":{"title":"notice"}}`)
	if key, got := toolmeta.UnwrapToolArguments(
		hosted,
		raw,
	); key != "compozy__notify" ||
		string(got) != `{"title":"notice"}` {
		t.Fatalf("server-qualified AGY input: %q %s", key, got)
	}
	id := toolmeta.InferCanonicalIdentity(
		toolmeta.IdentityInput{
			ProviderToolName: "mcp__github__lookup",
			MCPServer:        "github",
			RawInput:         json.RawMessage(`{"server":"wrong","tool":"x"}`),
		},
	)
	if id.CanonicalToolID != "mcp__github__lookup" {
		t.Fatal(id)
	}
	for _, input := range []string{`{"server":"github","tool":"lookup"}`, `{"server":"github","arguments":{}}`, `{"server":"other","tool":"lookup","arguments":{}}`, `{"server":"github","tool":"lookup","arguments":null}`, `{"arguments":{}}`} {
		if _, got := toolmeta.UnwrapToolArguments(id, json.RawMessage(input)); string(got) != input {
			t.Fatalf("unwrapped %s as %s", input, got)
		}
	}
}

func TestMergeToolIdentity(t *testing.T) {
	t.Parallel()
	prev := toolmeta.InferCanonicalIdentity(toolmeta.IdentityInput{Title: "File a"})
	next := toolmeta.InferCanonicalIdentity(
		toolmeta.IdentityInput{ToolKind: "read", RawInput: json.RawMessage(`{"Path":"a"}`), IsResult: true},
	)
	if got := toolmeta.MergeIdentity(
		prev,
		next,
	); prev.Strength != 1 || got.Strength != 3 || got.Target != "a" ||
		got.Outcome != "completed" {
		t.Fatal(got)
	}
	strong := toolmeta.ToolIdentity{Strength: 4, Target: "a", CanonicalToolID: "Read", Visibility: "internal"}
	for _, weak := range []toolmeta.ToolIdentity{{}, {Strength: 2, CanonicalToolID: "Bash"}, {Strength: 4, Target: "b", ToolKind: "read"}} {
		got := toolmeta.MergeIdentity(strong, weak)
		if got.Target != "a" || got.CanonicalToolID != "Read" || got.ToolKind != weak.ToolKind {
			t.Fatal(got)
		}
	}
	result := toolmeta.InferCanonicalIdentity(
		toolmeta.IdentityInput{ToolName: "Command exited with code 1", ToolError: true},
	)
	if got := toolmeta.MergeIdentity(
		strong,
		result,
	); result.Strength != 1 || got.Strength != 4 || got.Visibility != "visible" || got.Outcome != "failed" ||
		got.Target != "a" {
		t.Fatal(got)
	}
	for _, outcome := range []toolmeta.ToolOutcome{"declined", "timed_out", "canceled"} {
		got := toolmeta.MergeIdentity(strong, toolmeta.ToolIdentity{Outcome: outcome})
		if got.Outcome != outcome || outcome != "canceled" && got.Visibility != "visible" ||
			toolmeta.MergeIdentity(got, result).Outcome != outcome {
			t.Fatal(got)
		}
	}
}

func TestPermissionAndHostedOutcomes(t *testing.T) {
	t.Parallel()
	for _, actor := range []string{"user", "operator", "policy", "rule"} {
		for _, decision := range []string{"reject-once", "reject-always"} {
			if got := toolmeta.PermissionOutcome(decision, actor, ""); got != "declined" {
				t.Errorf("%s %s = %q", actor, decision, got)
			}
		}
	}
	for _, tc := range []struct {
		decision, actor, prior string
		want                   toolmeta.ToolOutcome
	}{
		{"canceled", "timeout", "", "timed_out"}, {"canceled", "system", "", "canceled"}, {"reject-once", "repeat_denied", "timeout", "timed_out"},
		{"reject-once", "repeat_denied", "user", "declined"}, {"allow-once", "rule", "", ""}, {"reject-once", "unknown", "", ""},
	} {
		if got := toolmeta.PermissionOutcome(tc.decision, tc.actor, tc.prior); got != tc.want {
			t.Errorf("%+v = %q", tc, got)
		}
	}
	for _, tc := range []struct {
		codes string
		want  toolmeta.ToolOutcome
	}{
		{`"policy_denied","approval_canceled","approval_timed_out"`, "timed_out"},
		{`"approval_canceled","hook_denied"`, "canceled"}, {`"approval_unreachable","visibility_denied"`, "declined"},
		{`"approval_required"`, "failed"}, {`"approval_required","approval_unreachable"`, "failed"},
	} {
		raw := fmt.Sprintf(
			`{"rawOutput":{"structuredContent":{"error":{"code":"approval_required","reason_codes":[%s]}}}}`,
			tc.codes,
		)
		if got := toolmeta.ExtractHostedResultOutcome(json.RawMessage(raw), false); got != tc.want {
			t.Errorf("%s: %s", raw, got)
		}
	}
	for _, code := range []string{"policy_denied", "approval_self_denied", "self_target_denied", "session_denied", "workspace_access_denied", "hook_denied", "visibility_denied"} {
		if got := toolmeta.ExtractHostedResultOutcome(
			json.RawMessage(fmt.Sprintf(`{"error":{"code":%q}}`, code)),
			true,
		); got != "declined" {
			t.Errorf("%s: %s", code, got)
		}
	}
}

func TestSchemaReadVisibility(t *testing.T) {
	t.Parallel()
	const cache = "/home/u/.local/share/agy-acp-quotio/v1/mcp/tools/foo.json"
	for _, tc := range []struct {
		root, target string
		known        bool
		outcome      toolmeta.ToolOutcome
		want         toolmeta.ToolVisibility
	}{
		{"/home/u/work", cache, true, "", "internal"},
		{"/home/u/work", "../.compozy/cache/mcp/tools/foo.json", true, "completed", "internal"},
		{"/home/u", cache, true, "", "visible"},
		{"/home/u", "nested/../.local/share/agy-1/mcp/tools/foo.json", true, "", "visible"},
		{"/home/u/work", "fixtures/mcp/compozy-hosted-tools/custom.json", true, "", "visible"},
		{"/home/u/work", cache, false, "", "visible"}, {"", cache, true, "", "visible"},
		{"/home/u/work", cache, true, "failed", "visible"},
	} {
		if got := toolmeta.ClassifyInternalSchemaRead(
			"read",
			tc.outcome,
			tc.target,
			tc.root,
			tc.known,
		); got != tc.want {
			t.Errorf("%+v: %s", tc, got)
		}
	}
}

func TestRouterIdentity(t *testing.T) {
	t.Parallel()
	t.Run("Should share canonical input with provider wrappers [UT-059]", func(t *testing.T) {
		t.Parallel()
		raw := json.RawMessage(`{"tool_id":"mcp__fixture__echo","arguments":{"limit":5}}`)
		call, ok, err := toolmeta.ParseRouterCall(toolmeta.RouterToolID, raw)
		if err != nil || !ok || call.InnerToolID != "mcp__fixture__echo" || string(call.Arguments) != `{"limit":5}` {
			t.Fatalf("parse = %+v, %v", call, err)
		}
		for _, tc := range []struct{ name, input string }{
			{"canonical arguments", string(raw)},
			{"a Codex wrapper", `{"server":"compozy-hosted-tools","tool":"compozy__tool_call","arguments":` + string(raw) + "}"},
			{"an AGY wrapper", `{"ServerName":"compozy-hosted-tools","ToolName":"compozy__tool_call","Arguments":` + string(raw) + "}"},
		} {
			t.Run("Should unwrap "+tc.name, func(t *testing.T) {
				t.Parallel()
				id, args := toolmeta.UnwrapToolArguments(
					toolmeta.ToolIdentity{CanonicalToolID: toolmeta.RouterToolID},
					[]byte(tc.input),
				)
				if id != call.InnerToolID || string(args) != string(call.Arguments) {
					t.Fatalf("unwrap = %s %s", id, args)
				}
			})
		}
	})
	for _, tc := range []struct{ name, input, reason string }{
		{"a missing ID", `{}`, "canonical tool ID"},
		{"recursion", `{"tool_id":"compozy__tool_call"}`, "cannot call itself"},
		{"null arguments", `{"tool_id":"compozy__skill_view","arguments":null}`, "arguments must be a JSON object"},
		{"array arguments", `{"tool_id":"compozy__skill_view","arguments":[]}`, "arguments must be a JSON object"},
		{"extra fields", `{"tool_id":"compozy__skill_view","session_id":"override"}`, "accepts only tool_id and arguments"},
	} {
		t.Run("Should reject "+tc.name+" [UT-059]", func(t *testing.T) {
			t.Parallel()
			_, ok, err := toolmeta.ParseRouterCall(toolmeta.RouterToolID, []byte(tc.input))
			if !ok || err == nil || !strings.Contains(err.Error(), tc.reason) {
				t.Fatalf("parse = %t, %v, want router error containing %q", ok, err, tc.reason)
			}
		})
	}
}
