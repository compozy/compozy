package toolmeta_test

import (
	"testing"

	"github.com/compozy/compozy/internal/toolmeta"
)

func TestResolveHostedToolName(t *testing.T) {
	t.Parallel()
	live := toolmeta.NewHostedServerSet([]toolmeta.HostedServerRef{
		{ServerName: toolmeta.HostedServerName, Transport: "stdio"},
		{
			ServerName: "branas_dashboard",
			WireMap:    map[string]string{"crm_list_deals": "mcp__branas_dashboard__crm_list_deals"},
		},
		{
			ServerName: "github_compozy", SourceKey: "github",
			WireMap: map[string]string{"create_issue": "mcp__github__create_issue"},
		},
		{ServerName: "srv", WireMap: map[string]string{"raw__xmzxw6": "mcp__srv__raw__xmzxw6"}},
	})
	var history toolmeta.HostedServerSet
	t.Run("Should resolve builtin names in live events and history", func(t *testing.T) {
		t.Parallel()
		for name, want := range map[string]string{
			"mcp__compozy-hosted-tools__compozy__skill_view":                   "compozy__skill_view",
			"mcp.compozy-hosted-tools.compozy__skill_view":                     "compozy__skill_view",
			"compozy-hosted-tools.compozy__skill_view":                         "compozy__skill_view",
			"mcp_compozy-hosted-tools_compozy__tool_search":                    "compozy__tool_search",
			"Run mcp_compozy-hosted-tools_compozy__tool_search?":               "compozy__tool_search",
			"compozy-hosted-tools-compozy__workspace_info":                     "compozy__workspace_info",
			"mcp__compozy-hosted-tools__mcp__branas_dashboard__crm_list_deals": "mcp__branas_dashboard__crm_list_deals",
		} {
			for _, set := range []toolmeta.HostedServerSet{history, live} {
				if got, ok := toolmeta.ResolveHostedToolName(name, set); !ok || got != want {
					t.Errorf("resolve %q = %q, %t, want %q", name, got, ok, want)
				}
			}
		}
	})
	t.Run("Should accept the Codex display alias only in history", func(t *testing.T) {
		t.Parallel()
		const name = "mcp__compozy_hosted_tools__compozy__skill_view"
		if got, ok := toolmeta.ResolveHostedToolName(name, history); !ok || got != "compozy__skill_view" {
			t.Fatalf("history = %q, %t", got, ok)
		}
		if _, ok := toolmeta.ResolveHostedToolName(name, live); ok {
			t.Fatal("live set accepted a display alias")
		}
	})
	t.Run("Should resolve operator names only through the allocated server map", func(t *testing.T) {
		t.Parallel()
		for name, want := range map[string]string{
			"mcp__branas_dashboard__crm_list_deals": "mcp__branas_dashboard__crm_list_deals",
			"mcp__github_compozy__create_issue":     "mcp__github__create_issue",
			"mcp__srv__raw__xmzxw6":                 "mcp__srv__raw__xmzxw6",
			"mcp__github__create_issue":             "",
			"mcp__srv__stale":                       "",
			"mcp__srv__":                            "",
			"mcp__srv":                              "",
			"compozy_nonce_1":                       "",
			"Run mcp__github_compozy__create_issue": "",
		} {
			if got, ok := toolmeta.ResolveHostedToolName(name, live); got != want || ok != (want != "") {
				t.Errorf("resolve %q = %q, %t, want %q", name, got, ok, want)
			}
			if _, ok := toolmeta.ResolveHostedToolName(name, history); ok {
				t.Errorf("history inferred an operator mapping for %q", name)
			}
		}
	})
}

func TestHostedServerSet(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve duplicate wire names and late events across launch generations", func(t *testing.T) {
		t.Parallel()
		refs := []toolmeta.HostedServerRef{
			{ServerName: "github_compozy", Transport: "http", SourceKey: "github", WireMap: map[string]string{
				"list": "mcp__github__list", "create_issue": "mcp__github__create_issue",
			}},
			{ServerName: "heygen", WireMap: map[string]string{"list": "mcp__heygen__list"}},
		}
		old := toolmeta.NewHostedServerSet(refs)
		refs[0].WireMap["create_issue"] = "mcp__github_compozy__create_issue"
		next := toolmeta.NewHostedServerSet(refs)
		ref, ok := old.Lookup("github_compozy")
		if !ok || ref.SourceKey != "github" || ref.Transport != "http" {
			t.Fatalf("unexpected server reference %#v", ref)
		}
		delete(ref.WireMap, "create_issue")
		const name = "mcp__github_compozy__create_issue"
		if id, ok := toolmeta.ResolveHostedToolName(name, next); !ok || id != name {
			t.Fatalf("new generation = %q, %t", id, ok)
		}
		if id, ok := toolmeta.ResolveHostedToolName(name, old); !ok || id != "mcp__github__create_issue" {
			t.Fatalf("old generation = %q, %t", id, ok)
		}
		for server, want := range map[string]string{"github_compozy": "mcp__github__list", "heygen": "mcp__heygen__list"} {
			if id, ok := old.ResolveWire(server, "list"); !ok || id != want {
				t.Errorf("resolve %s/list = %q, %t", server, id, ok)
			}
		}
	})
}
