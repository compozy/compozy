package providerexec

import (
	"fmt"
	"path"
	"slices"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/subprocess"
)

// StrategyKind identifies how a provider command reaches its ACP runtime.
type StrategyKind string

const (
	// StrategyDirectACP launches a CLI that speaks ACP itself.
	StrategyDirectACP StrategyKind = "direct_acp"
	// StrategyNativeCLIBridge launches an ACP adapter that wraps another installed CLI.
	StrategyNativeCLIBridge StrategyKind = "native_cli_bridge"
	// StrategyHarnessAdapter launches a shared harness configured for a downstream API provider.
	StrategyHarnessAdapter StrategyKind = "harness_adapter"

	nativeCLIClaudeCommand = "claude"
	nativeCLICodexCommand  = "codex"
)

// NativeCLI identifies the installed CLI consumed by an ACP bridge.
type NativeCLI struct {
	Command      string
	BridgeEnvKey string
}

// Strategy describes the provider-neutral execution plan for one effective provider command.
type Strategy struct {
	Kind      StrategyKind
	NativeCLI NativeCLI
}

type bridgeSpec struct {
	adapterToken string
	nativeCLI    NativeCLI
}

var bridgeRegistry = []bridgeSpec{
	{
		adapterToken: "@agentclientprotocol/claude-agent-acp",
		nativeCLI:    NativeCLI{Command: nativeCLIClaudeCommand, BridgeEnvKey: "CLAUDE_CODE_EXECUTABLE"},
	},
	{
		adapterToken: "@agentclientprotocol/codex-acp",
		nativeCLI:    NativeCLI{Command: nativeCLICodexCommand, BridgeEnvKey: "CODEX_PATH"},
	},
}

// StrategyFor classifies the effective provider command without coupling execution to a provider ID.
func StrategyFor(provider compozyconfig.ProviderConfig) Strategy {
	if nativeCLI, ok := nativeCLIBridgeForCommand(provider.Command); ok {
		return Strategy{Kind: StrategyNativeCLIBridge, NativeCLI: nativeCLI}
	}
	if provider.EffectiveHarness() == compozyconfig.ProviderHarnessPiACP {
		return Strategy{Kind: StrategyHarnessAdapter}
	}
	return Strategy{Kind: StrategyDirectACP}
}

// ResolveNativeCLI resolves a bridge's native CLI against the exact launch environment.
func ResolveNativeCLI(strategy Strategy, env []string, cwd string) (string, error) {
	if strategy.Kind != StrategyNativeCLIBridge {
		return "", nil
	}
	executable, err := subprocess.ResolveExecutable(
		strategy.NativeCLI.Command,
		slices.Clone(env),
		cwd,
	)
	if err != nil {
		return "", fmt.Errorf(
			"provider executable: resolve bridge native CLI %q: %w",
			strategy.NativeCLI.Command,
			err,
		)
	}
	return executable, nil
}

func nativeCLIBridgeForCommand(command string) (NativeCLI, bool) {
	args, err := compozyconfig.SplitCommand(strings.TrimSpace(command))
	if err != nil {
		return NativeCLI{}, false
	}
	for _, arg := range args {
		if cli, ok := bridgePackage(arg); ok {
			return cli, true
		}
	}
	return NativeCLI{}, false
}

// IsNativeBridgePackage reports whether npm is installing a supported bridge package.
func IsNativeBridgePackage(spec string) bool {
	_, ok := bridgePackage(spec)
	return ok
}

func bridgePackage(spec string) (NativeCLI, bool) {
	token := normalizedAdapterToken(spec)
	for _, bridge := range bridgeRegistry {
		if token == bridge.adapterToken {
			return bridge.nativeCLI, true
		}
	}
	return NativeCLI{}, false
}

func normalizedAdapterToken(value string) string {
	token := strings.ToLower(strings.TrimSpace(value))
	if !strings.HasPrefix(token, "@") {
		return token
	}
	packageName, _, found := strings.CutLast(token, "@")
	packageSeparator := strings.Index(token, "/")
	if found && len(packageName) > packageSeparator {
		return packageName
	}
	return token
}

// claudeAgentBridgeExecutable is the bin name claude-agent-acp publishes.
const claudeAgentBridgeExecutable = "claude-agent-acp"

// codexAgentBridgeExecutable is the bin name codex-acp publishes.
const codexAgentBridgeExecutable = "codex-acp"

// IsClaudeAgentBridge reports whether command launches the claude-agent-acp
// bridge, through its package token (npx/bunx) or its published executable.
func IsClaudeAgentBridge(command string) bool {
	return isAgentBridge(command, nativeCLIClaudeCommand, claudeAgentBridgeExecutable)
}

// IsCodexAgentBridge reports whether command launches the codex-acp bridge,
// through its package token (npx/bunx) or its published executable.
func IsCodexAgentBridge(command string) bool {
	return isAgentBridge(command, nativeCLICodexCommand, codexAgentBridgeExecutable)
}

func isAgentBridge(command string, nativeCommand string, executable string) bool {
	if nativeCLI, ok := nativeCLIBridgeForCommand(command); ok {
		return nativeCLI.Command == nativeCommand
	}
	parsed, err := compozyconfig.ParseLaunchCommand(strings.TrimSpace(command))
	if err != nil {
		return false
	}
	return bridgeExecutable(parsed, executable)
}

// IsDirectAgentBridge restricts automatic HTTP credentials to known entry points.
// A package argument alone cannot establish how a custom launcher routes HTTP.
func IsDirectAgentBridge(command string) bool {
	return directBridgeCommand(command) != ""
}

// IsDirectClaudeAgentBridge requires the Claude adapter in the launch position.
func IsDirectClaudeAgentBridge(command string) bool {
	// The metadata writer must also identify Claude when arguments name another bridge.
	return directBridgeCommand(command) == nativeCLIClaudeCommand && IsClaudeAgentBridge(command)
}

func directBridgeCommand(command string) string {
	parsed, err := compozyconfig.ParseLaunchCommand(command)
	if err != nil {
		return ""
	}
	switch bridgeProgram(parsed.Executable) {
	case "npx", "bunx":
		args := parsed.Args
		if len(args) > 0 && (args[0] == "-y" || args[0] == "--yes") {
			args = args[1:]
		}
		if len(args) == 0 {
			return ""
		}
		cli, _ := bridgePackage(args[0])
		return cli.Command
	default:
		if bridgeExecutable(parsed, claudeAgentBridgeExecutable) {
			return nativeCLIClaudeCommand
		}
		if bridgeExecutable(parsed, codexAgentBridgeExecutable) {
			return nativeCLICodexCommand
		}
	}
	return ""
}

func bridgeProgram(executable string) string {
	name := strings.ToLower(path.Base(strings.ReplaceAll(executable, `\`, "/")))
	return strings.TrimSuffix(strings.TrimSuffix(name, ".cmd"), ".exe")
}

func bridgeExecutable(parsed compozyconfig.LaunchCommand, executable string) bool {
	name := bridgeProgram(parsed.Executable)
	if name == "node" && len(parsed.Args) > 0 {
		// Both packages publish dist/index.js. Only the entry point in the
		// script position identifies the adapter. An argument cannot opt in.
		script := path.Clean(strings.ReplaceAll(parsed.Args[0], `\`, "/"))
		return strings.HasSuffix("/"+script, "/@agentclientprotocol/"+executable+"/dist/index.js")
	}
	return name == executable
}
