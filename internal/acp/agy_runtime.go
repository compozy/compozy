package acp

import (
	"errors"
	"fmt"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
)

// providerAgy is the canonical Antigravity provider id.
const providerAgy = "agy"

// agyDisabledTools lists Antigravity built-in tools a CompozyOS session turns off.
// run_workflow writes its own skill file (skills/system/run-workflow/SKILL.md) into the
// session workspace, and CompozyOS owns orchestration through its native tools.
var agyDisabledTools = []string{"run_workflow"}

// agyVerdictOnlyDisabledTools turns off every Antigravity built-in tool for zero-tool
// verdict-only heartbeat triage (when check_in_tools is disabled and no MCP servers are
// attached), so native agy cannot execute unmediated host tools during triage.
var agyVerdictOnlyDisabledTools = []string{
	"run_workflow",
	"run_command",
	"manage_task",
	"write_file",
	"edit_file",
	"write_to_file",
	"replace_file_content",
	"multi_replace_file_content",
	"read_file",
	"view_file",
	"list_dir",
	"find_by_name",
	"grep_search",
	"send_message",
	"schedule",
	"invoke_subagent",
	"define_subagent",
	"manage_subagents",
	"swarm",
	"ask_question",
	"search_web",
	"update_steps",
	"list_resources",
	"read_resource",
}

// isNativeAgyVerdictOnlyTriage reports whether opts describes a zero-tool triage session
// running on the native Antigravity CLI, where disabling every built-in tool and omitting
// MCP servers enforces verdict-only execution without provider-side permission requests.
func isNativeAgyVerdictOnlyTriage(opts StartOpts) bool {
	return opts.ExecutionPolicyValue() == ExecutionPolicyTriage &&
		!opts.CheckInTools &&
		len(opts.MCPServers) == 0 &&
		compozyconfig.IsNativeAgyACPCommand(startCommand(opts))
}

// ErrNativeAgyToolPolicyUnsupported identifies a host policy the native CLI cannot enforce.
var ErrNativeAgyToolPolicyUnsupported = errors.New("acp: native Antigravity tool policy unsupported")

// sessionSetupMeta returns the provider-private `_meta` for session/new and session/load.
func sessionSetupMeta(opts StartOpts) any {
	if meta := claudeCodeSessionMeta(opts); meta != nil {
		return meta
	}
	return agySessionMeta(opts)
}

// agySessionMeta returns Antigravity's session `_meta` for an AGY route; ACP agents
// ignore `_meta` keys they do not own, so other runtimes never read it.
func agySessionMeta(opts StartOpts) any {
	if compozyconfig.CanonicalProviderName(opts.ProviderName) != providerAgy &&
		!compozyconfig.IsNativeAgyACPCommand(startCommand(opts)) {
		return nil
	}
	disabled := agyDisabledTools
	if isNativeAgyVerdictOnlyTriage(opts) {
		disabled = agyVerdictOnlyDisabledTools
	}
	return map[string]any{
		"antigravity": map[string]any{
			"disabledTools": append([]string(nil), disabled...),
		},
	}
}

// validateNativeAgyToolPolicy refuses host policies the native Antigravity CLI cannot
// enforce: it executes its own tools without host permission requests, so it can neither
// ask for nor honor an approval or denial. Approve-all without deny rules keeps the runtime
// usable; allow rules are accepted there because they never narrow what runs. Promptless
// inspection, authentication, and zero-tool verdict-only triage stay allowed.
func validateNativeAgyToolPolicy(opts StartOpts) error {
	if opts.Inspection || !compozyconfig.IsNativeAgyACPCommand(startCommand(opts)) {
		return nil
	}
	if isNativeAgyVerdictOnlyTriage(opts) {
		return nil
	}
	permissions := opts.Permissions
	if permissions == "" {
		permissions = compozyconfig.PermissionModeApproveReads
	}
	if permissions != compozyconfig.PermissionModeApproveAll {
		return fmt.Errorf(
			"%w: the native Antigravity CLI executes its own tools without host permission requests, "+
				"so %q permissions cannot be enforced before a tool runs; "+
				"an operator must select approve-all or a host-mediated Antigravity ACP command",
			ErrNativeAgyToolPolicyUnsupported,
			permissions,
		)
	}
	for i, rule := range opts.PermissionRulesValue() {
		if strings.TrimSpace(rule.Decision) == permissionRuleDecisionDeny {
			return fmt.Errorf(
				"%w: the native Antigravity CLI executes its own tools without host permission requests, "+
					"so permission_rules[%d] deny cannot be enforced; "+
					"an operator must remove the deny rule or select a host-mediated Antigravity ACP command",
				ErrNativeAgyToolPolicyUnsupported,
				i,
			)
		}
	}
	return nil
}

// startCommand returns the launch command, falling back to the provider's configured command.
func startCommand(opts StartOpts) string {
	command := strings.TrimSpace(opts.Command)
	if command == "" && opts.ProviderConfig != nil {
		command = strings.TrimSpace(opts.ProviderConfig.Command)
	}
	return command
}
