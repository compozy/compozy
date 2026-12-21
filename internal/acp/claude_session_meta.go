package acp

import (
	"maps"
	"runtime"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/providerexec"
	"github.com/compozy/compozy/internal/shellwait"
	"github.com/compozy/compozy/internal/subprocess"
)

// claudeDaemonOwnedBackgroundTools are Claude Code tools whose completion wakes
// the model through a provider-internal turn that no ACP prompt owns. CompozyOS
// drops that turn, so the model would promise a report that never arrives;
// compozy__monitor_create replaces them with a daemon-owned wake.
var claudeDaemonOwnedBackgroundTools = []string{"Monitor", "ScheduleWakeup", "CronCreate", "CronDelete", "CronList"}

// claudeDaemonOwnedBackgroundEnv disables the remaining out-of-prompt wake
// sources: scheduled prompts and MCP tool calls moved to background tasks.
// Background Agent subagents stay enabled: claude-agent-acp holds the prompt
// open until they settle, so their results reach the owning turn.
var claudeDaemonOwnedBackgroundEnv = map[string]string{
	"CLAUDE_CODE_DISABLE_CRON":                "1",
	"CLAUDE_CODE_DISABLE_MCP_TASK_BACKGROUND": "1",
}

// claudeBackgroundShellDenyReason is the guidance a refused background shell returns.
const claudeBackgroundShellDenyReason = "CompozyOS cannot wake you when a background shell command exits. " +
	"Run it with compozy__terminal_exec and register compozy__monitor_create on the returned terminal_id; " +
	"end your turn only when every remaining step waits on that monitor. " +
	"If you are a provider-native subagent, return pending work and the terminal_id to your parent instead; " +
	"monitors wake the parent session and cannot resume you."

const claudeBackgroundShellDenyOutput = `{"hookSpecificOutput":{"hookEventName":"PreToolUse",` +
	`"permissionDecision":"deny","permissionDecisionReason":"` + claudeBackgroundShellDenyReason + `"}}`

const claudeHookTypeCommand = "command"
const claudeHooksKey = "hooks"

// claudeBackgroundShellMatcher covers both shell tools that accept run_in_background.
const claudeBackgroundShellMatcher = "Bash|PowerShell"

// claudeBackgroundShellDenyHook denies run_in_background on a shell tool, whose
// exit would also wake the model outside any prompt, and points at the
// daemon-owned path. It is a settings hook because Claude Code has no switch for
// background shells alone; the input is the PreToolUse JSON on stdin. Windows
// gets a PowerShell hook so it does not depend on Git Bash.
func claudeBackgroundShellDenyHook(goos string) map[string]any {
	return claudeShellHook(
		goos,
		`grep -Eq '"run_in_background"[[:space:]]*:[[:space:]]*true' && `+
			`printf '%s\n' '`+claudeBackgroundShellDenyOutput+`'; exit 0`,
		`$hookInput = [Console]::In.ReadToEnd(); `+
			`if ($hookInput -match '"run_in_background"\s*:\s*true') { `+
			`Write-Output '`+claudeBackgroundShellDenyOutput+`' }; exit 0`,
	)
}

// claudeShellHook selects the hook body for the platform shell.
func claudeShellHook(goos string, posixCommand string, powerShellCommand string) map[string]any {
	if goos == "windows" {
		return map[string]any{"type": claudeHookTypeCommand, "shell": "powershell", "command": powerShellCommand}
	}
	return map[string]any{"type": claudeHookTypeCommand, "command": posixCommand}
}

// claudeShellWaitHookTimeoutSeconds bounds the guard; a hook that times out
// lets the command run.
const claudeShellWaitHookTimeoutSeconds = 5

// claudeShellWaitDenyHook guards waits before MCP loses the provider-native subagent identity.
func claudeShellWaitDenyHook(goos string) map[string]any {
	verb := "__internal " + shellwait.HookCommandName
	hook := claudeShellHook(
		goos,
		`input=$(cat); case "$input" in *sleep*|*Sleep*|*watch*|*tail*|*compozy__monitor_create*) `+
			`printf '%s' "$input" | "${COMPOZY_BIN:-compozy}" `+verb+` 2>/dev/null;; esac; exit 0`,
		`$hookInput = [Console]::In.ReadToEnd(); `+
			`if ($hookInput -match 'sleep|watch|tail|compozy__monitor_create' -and $env:COMPOZY_BIN) { `+
			`$hookInput | & $env:COMPOZY_BIN `+verb+` }; exit 0`,
	)
	hook["timeout"] = claudeShellWaitHookTimeoutSeconds
	return hook
}

// claudePreToolUseHooks always refuses background shells. The wait guard joins
// only when the session can actually call the tools its redirect names.
func claudePreToolUseHooks(opts StartOpts) []any {
	hooks := []any{claudeBackgroundShellDenyHook(runtime.GOOS)}
	if opts.ShellWaitGuard {
		hooks = append(hooks, claudeShellWaitDenyHook(runtime.GOOS))
	}
	return hooks
}

// claudeCodeSessionMeta returns the claude-agent-acp `_meta.claudeCode` for
// session/new, session/load, and session/resume, or nil for every other
// provider command. Besides the options, it asks the adapter to forward only
// the four SDK task lifecycle messages that settle native Agent/Task rows.
func claudeCodeSessionMeta(opts StartOpts) any {
	if !providerexec.IsClaudeAgentBridge(opts.Command) {
		return nil
	}
	if opts.InputOnly {
		return claudeCodeInputOnlySessionMeta(opts)
	}
	env := make(map[string]string, len(claudeDaemonOwnedBackgroundEnv))
	maps.Copy(env, claudeDaemonOwnedBackgroundEnv)
	if perSourceSession(opts) {
		const key = "ENABLE_TOOL_SEARCH"
		_, declared := opts.ProviderConfig.SessionEnv[key]
		if _, supplied := subprocess.LookupEnv(opts.Env, key); !declared && !supplied {
			env[key] = "true"
		}
	}
	claudeStartupModelEnv(opts, env)
	if opts.ProviderConfig != nil && opts.ProviderConfig.AutoCompactWindow != nil {
		env["CLAUDE_CODE_AUTO_COMPACT_WINDOW"] = strconv.Itoa(*opts.ProviderConfig.AutoCompactWindow)
	}
	options := map[string]any{
		"disallowedTools": append([]string(nil), claudeDaemonOwnedBackgroundTools...),
		"env":             env,
		"settings": map[string]any{claudeHooksKey: map[string]any{"PreToolUse": []any{
			map[string]any{"matcher": claudeBackgroundShellMatcher, claudeHooksKey: claudePreToolUseHooks(opts)},
			map[string]any{
				"matcher":      "(^|.*__)compozy__monitor_create$",
				claudeHooksKey: []any{claudeShellWaitDenyHook(runtime.GOOS)},
			},
		}}},
	}
	meta := map[string]any{
		"claudeCode": map[string]any{
			"emitRawSDKMessages": claudeTaskRawSDKFilters(),
			"options":            options,
		},
	}
	if opts.LeanEnvironment {
		env["CLAUDE_CODE_DISABLE_AUTO_MEMORY"] = "1"
	}
	if opts.LeanEnvironment || opts.IsolateProviderMCP {
		env["ENABLE_CLAUDEAI_MCP_SERVERS"] = "false"
		if !opts.ManagedProviderMCP {
			options["strictMcpConfig"] = true
		}
	}
	return meta
}

// claudeInputOnlySystemPrompt replaces the Claude Code preset, which describes
// tools an input-only child does not have. Compozy still delivers the agent and
// role guidance in the first prompt.
const claudeInputOnlySystemPrompt = "You are a text-only assistant with no tools. " +
	"Follow the instructions in the user message and reply with plain text only."

// claudeInputOnlyEnv turns off the startup context Claude Code loads outside
// settings: auto-memory, CLAUDE.md instruction files, and claude.ai MCP connectors.
var claudeInputOnlyEnv = map[string]string{
	"CLAUDE_CODE_DISABLE_AUTO_MEMORY": "1",
	"CLAUDE_CODE_DISABLE_CLAUDE_MDS":  "1",
	"ENABLE_CLAUDEAI_MCP_SERVERS":     "false",
}

// claudeCodeInputOnlySessionMeta launches a daemon-owned input-only child (the
// automatic title pass) without the operator's Claude Code environment: no
// built-in tools, no MCP servers beyond the empty session/new list, no plugins,
// skills, or settings hooks. Measured on a loaded host, this cuts session/new
// from 5-9s to about 1s and the prompt from about 45k to under 1k tokens.
func claudeCodeInputOnlySessionMeta(opts StartOpts) any {
	env := make(map[string]string, len(claudeInputOnlyEnv))
	maps.Copy(env, claudeInputOnlyEnv)
	claudeStartupModelEnv(opts, env)
	if opts.ProviderConfig != nil && opts.ProviderConfig.AutoCompactWindow != nil {
		env["CLAUDE_CODE_AUTO_COMPACT_WINDOW"] = strconv.Itoa(*opts.ProviderConfig.AutoCompactWindow)
	}
	options := map[string]any{
		"tools": []string{}, "plugins": []any{}, "skills": []string{},
		"env": env, "settings": map[string]any{"disableAllHooks": true},
	}
	if !opts.ManagedProviderMCP {
		options["strictMcpConfig"] = true
	}
	return map[string]any{
		"systemPrompt": claudeInputOnlySystemPrompt,
		"claudeCode": map[string]any{
			"options": options,
		},
	}
}

// claudeStartupModelEnv registers the exact pin with Claude's startup picker.
// supportedModels can lag a newly released model even with a valid login. This
// SDK option adds one selectable ID without changing aliases or settings; normal
// ACP negotiation still requires the provider to advertise and confirm that ID.
func claudeStartupModelEnv(opts StartOpts, env map[string]string) {
	model := strings.TrimSpace(opts.PreferredModel)
	if opts.Inspection ||
		opts.RuntimeStrategy != RuntimeApplicationSessionConfig || !strings.HasPrefix(model, "claude-") {
		return
	}
	env["ANTHROPIC_CUSTOM_MODEL_OPTION"] = model
}
