package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"syscall"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	compozydaemon "github.com/compozy/compozy/internal/daemon"
	"github.com/compozy/compozy/internal/diagnosticcontract"
	diagnosticspkg "github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/procutil"
	authproviders "github.com/compozy/compozy/internal/providers"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/vault"
	"github.com/compozy/compozy/internal/version"
	"github.com/spf13/cobra"
)

const (
	rootCompozyKey   = "compozy"
	rootVersionKey   = "version"
	cliCodeKey       = "code"
	cliBytesKey      = "bytes"
	cliFieldKey      = "field"
	cliFieldValue    = "Field"
	cliGetKey        = "get"
	cliKeyKey        = "key"
	cliKeyValue      = "Key"
	cliRevisionValue = "Revision"
	cliSnapshotKey   = "snapshot"
)

const (
	outputFlagName = "output"
	jsonFlagName   = "json"
	yesFlagName    = "yes"
	outputFlagArg  = "--" + outputFlagName
	jsonFlagArg    = "--" + jsonFlagName

	defaultPollInterval = 100 * time.Millisecond
	defaultStartTimeout = 15 * time.Second
	defaultStopTimeout  = 15 * time.Second
)

type daemonRunner interface {
	Run(ctx context.Context) error
}

type runtimeContext struct {
	HomePaths compozyconfig.HomePaths
	Config    compozyconfig.Config
	Target    ClientTarget
}

type installWizardRunner func(context.Context, installWizardInput) (installWizardSelection, error)

type mcpServeRunner func(context.Context, mcpServeOptions) error

type commandDeps struct {
	restartMigrationIdleTimeout    time.Duration
	vaultKeyring                   vault.Keyring
	commandContext                 func() context.Context
	computerTarget                 func() (string, bool)
	loadConfig                     func() (compozyconfig.Config, error)
	windowManagerWarning           compozyconfig.LoadOption
	resolveHome                    func() (compozyconfig.HomePaths, error)
	resolveHomeForWorkspace        func(workspaceRoot string) (compozyconfig.HomePaths, error)
	ensureHome                     func(compozyconfig.HomePaths) error
	runInstallWizard               installWizardRunner
	newClient                      func(target ClientTarget) (DaemonClient, error)
	newDaemon                      func() (daemonRunner, error)
	newUserService                 func(compozyconfig.HomePaths, string) (userService, error)
	runRelaunchHelper              func(context.Context, *compozydaemon.RelaunchHelperConfig) error
	readDaemonInfo                 func(path string) (compozydaemon.Info, error)
	signalProcess                  func(pid int, sig syscall.Signal) error
	processAlive                   func(pid int) bool
	inspectProcess                 func(pid int) (procutil.ScannedProcess, error)
	processMatchesStartTime        func(pid int, startedAt time.Time) bool
	processOwnsFileLock            func(pid int, path string) (bool, error)
	inspectDaemonLock              func(path string) (compozydaemon.LockOwner, error)
	executable                     func() (string, error)
	getwd                          func() (string, error)
	getenv                         func(string) string
	lookPath                       func(string) (string, error)
	removeFile                     func(string) error
	openBrowser                    func(context.Context, string) error
	resolveAppInstallation         func(context.Context, compozyconfig.HomePaths) (appInstallation, error)
	callAppControl                 appControlCaller
	now                            func() time.Time
	pollInterval                   time.Duration
	startTimeout                   time.Duration
	stopTimeout                    time.Duration
	spawnDetached                  func(context.Context, compozyconfig.HomePaths) (daemonProcess, error)
	spawnBootstrapRuntime          func(context.Context, compozyconfig.HomePaths, string) (daemonProcess, error)
	probeBootstrapRuntimeVersion   func(context.Context, string) (string, error)
	bootstrapVersionProbeTimeout   time.Duration
	bootstrapVersionProbeWaitDelay time.Duration
	bootstrapAttachTimeout         time.Duration
	newUpdateManager               func(compozyconfig.HomePaths) (updateManager, error)
	runProviderAuthCommand         providerAuthCommandRunner
	runProviderAuthLoginCommand    providerAuthCommandRunner
	resolveProviderAuthCommand     authproviders.ProviderAuthCommandResolver
	runACPProbe                    func(context.Context, acp.SessionInspectionRequest) error
	runACPLogin                    func(context.Context, acp.AuthenticationRequest) error
	acpLoginStderr                 io.Writer
	inputIsTerminal                func(io.Reader) bool
	outputIsTerminal               func(io.Writer) bool
	runMCPServe                    mcpServeRunner
	// defaultLoadConfig and defaultNewClient record that withDefaults supplied these
	// closures, so shell completion can rebuild them with warning output suppressed.
	defaultLoadConfig bool
	defaultNewClient  bool
	homeOverride      string
}

// NewRootCommand constructs the CompozyOS v1 CLI command tree.
func NewRootCommand() *cobra.Command {
	return newRootCommand(commandDeps{})
}

func newRootCommand(deps commandDeps) *cobra.Command {
	cmd := &cobra.Command{
		Use:     rootCompozyKey,
		Version: version.Current().Version,
		Short:   "CompozyOS — the autonomous control plane for your agents",
		Example: `  # Start the daemon and create a session in the current workspace
  compozy daemon start
  compozy session new --agent general

  # Print machine-readable output for automation
  compozy session list -o json`,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
	deps.windowManagerWarning = windowManagerWarningOutput(cmd)
	deps = deps.withDefaults()
	cmd.SetVersionTemplate("compozy {{.Version}}\n")
	cmd.InitDefaultVersionFlag()
	if deps.commandContext == nil {
		deps.commandContext = cmd.Context
	}
	configureRootFlags(cmd)
	configureRootComputerFlag(cmd, &deps)
	registerRootCommands(cmd, deps)
	registerRemovedGatewayCommands(cmd)
	configureAccountGate(cmd, deps)
	configureProfileIndependentCompletionCommands(cmd)
	configureDynamicCompletions(cmd, deps)
	configureLocalizedHelp(cmd)

	return cmd
}

func configureRootFlags(cmd *cobra.Command) {
	cmd.PersistentFlags().
		StringP(outputFlagName, "o", string(OutputHuman), "Output format: human, json, jsonl, or toon")
	cmd.PersistentFlags().Bool(jsonFlagName, false, "Emit JSON output")
	configureRootProfileFlag(cmd)
}

func newVersionCommand() *cobra.Command {
	return &cobra.Command{
		Use:   rootVersionKey,
		Short: "Print the CompozyOS version",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return writeCommandOutput(cmd, outputBundle{
				jsonValue: struct {
					version.Info
					RemoteProtocol remoteproto.ProtocolRange `json:"remote_protocol"`
				}{Info: version.Current(), RemoteProtocol: remoteproto.CurrentProtocol},
				human: func() (string, error) {
					return fmt.Sprintf("compozy %s", version.Current().Version), nil
				},
				toon: func() (string, error) {
					info := version.Current()
					return renderToonObject(rootVersionKey, []string{rootVersionKey, "commit", "build_date"}, []string{
						info.Version,
						info.Commit,
						info.BuildDate,
					}), nil
				},
			})
		},
	}
}

func ExecuteContext(ctx context.Context, args []string, stdout io.Writer, stderr io.Writer) int {
	return executeContextWithDeps(ctx, commandDeps{}, args, stdout, stderr)
}

// ExecuteContextInHome runs the CLI command tree against an explicit CompozyOS home
// directory without mutating process-wide COMPOZY_HOME.
func ExecuteContextInHome(
	ctx context.Context,
	home string,
	args []string,
	stdout io.Writer,
	stderr io.Writer,
) int {
	return executeContextWithDeps(ctx, commandDeps{homeOverride: home}, args, stdout, stderr)
}

func executeContextWithDeps(
	ctx context.Context,
	deps commandDeps,
	args []string,
	stdout io.Writer,
	stderr io.Writer,
) int {
	cmd := newRootCommand(deps)
	cmd.SetArgs(args)
	cmd.SetOut(stdout)
	cmd.SetErr(stderr)

	if err := cmd.ExecuteContext(ctx); err != nil {
		return writeExecutionError(stderr, args, err)
	}
	return 0
}

func writeExecutionError(stderr io.Writer, args []string, err error) int {
	exitCode := cliExitCodeForError(err)
	if errors.Is(err, errLaunchdKeepAlive) {
		return exitCode
	}
	if payload, ok := marshalStructuredExecutionError(args, err); ok {
		if _, writeErr := stderr.Write(payload); writeErr == nil {
			if len(payload) == 0 || payload[len(payload)-1] != '\n' {
				if _, newlineErr := fmt.Fprintln(stderr); newlineErr != nil {
					return exitCode
				}
			}
			return exitCode
		}
	}

	if rendered, ok := renderHumanExecutionError(err); ok {
		if _, writeErr := fmt.Fprintln(stderr, rendered); writeErr != nil {
			return exitCode
		}
		return exitCode
	}
	if _, writeErr := fmt.Fprintf(stderr, "%s%v\n", humanLabel(humanErrorPrefix), err); writeErr != nil {
		return exitCode
	}
	return exitCode
}

func renderHumanExecutionError(err error) (string, bool) {
	if removed, ok := errors.AsType[removedGatewayError](err); ok {
		return removed.Error(), true
	}
	if usage, ok := errors.AsType[*cliUsageError](err); ok && usePortuguese() && usage.Error() == err.Error() {
		if message, found := portugueseOutput()[usage.message]; found {
			return humanLabel(humanErrorPrefix) + message, true
		}
	}
	if usePortuguese() {
		for _, promptErr := range []error{errExtensionInputPromptAborted, errExtensionDependenciesDeclined} {
			if errors.Is(err, promptErr) && err.Error() == promptErr.Error() {
				return humanLabel(humanErrorPrefix) + humanLabel(promptErr.Error()), true
			}
		}
	}
	renderers := []func(error) (string, bool){
		renderComputerExecutionError,
		renderAccountExecutionError,
		renderAppTokenExecutionError,
		renderSkillExposureExecutionError,
		renderSkillSourceExecutionError,
		renderProfileExecutionError,
		renderTerminalExecutionError,
		renderSessionExecutionError,
		renderSessionPanelExecutionError,
		renderHeartbeatExecutionError,
		renderToolApprovalExecutionError,
		renderCmdPaletteExecutionError,
		renderUpdateExecutionError,
		renderLocalDatabaseExecutionError,
		renderExtensionInputExecutionError,
		renderExtensionAPIExecutionError,
		renderCLIContextError,
	}
	for _, render := range renderers {
		if rendered, ok := render(err); ok {
			return rendered, true
		}
	}
	return renderHumanDiagnosticError(err)
}

func renderHumanDiagnosticError(err error) (string, bool) {
	item, ok := diagnosticspkg.ItemFromError(err)
	if !ok {
		return "", false
	}
	if item.ID == "agentidentity."+item.Code {
		item.Title = humanLabel(item.Title)
		item.Message = humanLabel(item.Message)
		item.SuggestedCommand = humanLabel(item.SuggestedCommand)
	}

	if item.Category == diagnosticcontract.CategoryExtension {
		item.Title = OutputHuman.extensionErrorText(item.Title)
		item.Message = OutputHuman.extensionErrorText(item.Message)
	}

	title := strings.TrimSpace(item.Title)
	if title == "" {
		title = diagnosticspkg.Redact(err.Error())
	}
	lines := []string{humanLabel(humanErrorPrefix) + title}
	if detail := strings.TrimSpace(item.Message); detail != "" && detail != title {
		lines = append(lines, "  "+detail)
	}
	if command := strings.TrimSpace(item.SuggestedCommand); command != "" {
		lines = append(lines, humanLabel("try: ")+command)
	}
	return strings.Join(lines, "\n"), true
}

func marshalWorktreeRemovalExecutionError(
	args []string,
	payload contract.WorktreeRemovalRefusalPayload,
) ([]byte, bool) {
	switch requestedOutputFormat(args) {
	case OutputJSON:
		encoded, err := json.Marshal(payload)
		return encoded, err == nil
	case OutputJSONL:
		encoded, err := json.Marshal(payload)
		return append(encoded, '\n'), err == nil
	case OutputToon:
		return []byte(renderToonObject(
			"worktree_removal_refusal",
			[]string{
				cliCodeKey,
				"changed_files",
				cliInsertionsKey,
				cliDeletionsKey,
				"unpushed_commits",
				"exists_on_remote",
				"leftover_files",
				"downgrade",
			},
			[]string{
				payload.Code,
				fmt.Sprintf("%d", payload.Risk.ChangedFiles),
				fmt.Sprintf("%d", payload.Risk.Insertions),
				fmt.Sprintf("%d", payload.Risk.Deletions),
				fmt.Sprintf("%d", payload.Risk.UnpushedCommits),
				fmt.Sprintf("%t", payload.Risk.ExistsOnRemote),
				fmt.Sprintf("%d", payload.Risk.LeftoverFiles),
				fmt.Sprintf("%t", payload.Downgrade),
			},
		)), true
	default:
		return nil, false
	}
}

func marshalExtensionOperationExecutionError(
	args []string,
	payload contract.ExtensionOperationErrorPayload,
) ([]byte, bool) {
	switch requestedOutputFormat(args) {
	case OutputJSON:
		encoded, err := json.Marshal(payload)
		return encoded, err == nil
	case OutputJSONL:
		encoded, err := json.Marshal(struct {
			Type  string                                  `json:"type"`
			Error contract.ExtensionOperationErrorPayload `json:"error"`
		}{Type: clientErrorKey, Error: payload})
		return append(encoded, '\n'), err == nil
	case OutputToon:
		return []byte(renderToonObject(
			"error",
			[]string{cliCodeKey, cliAgentsKey, "env_name", "declared_env", clientMessageKey},
			[]string{
				payload.Code,
				strings.Join(payload.Agents, "|"),
				payload.EnvName,
				strings.Join(payload.DeclaredEnv, "|"),
				payload.Error,
			},
		)), true
	default:
		return nil, false
	}
}

func marshalWindowManagerExecutionError(
	args []string,
	payload contract.WindowManagerErrorPayload,
) ([]byte, bool) {
	switch requestedOutputFormat(args) {
	case OutputJSON:
		encoded, err := json.Marshal(payload)
		return encoded, err == nil
	case OutputJSONL:
		encoded, err := json.Marshal(payload)
		return append(encoded, '\n'), err == nil
	case OutputToon:
		currentRevision := ""
		if payload.CurrentRevision != nil {
			currentRevision = fmt.Sprintf("%d", *payload.CurrentRevision)
		}
		return []byte(renderToonObject(
			"error",
			[]string{cliCodeKey, automationWorkspaceIDKey, "current_revision", clientMessageKey},
			[]string{string(payload.Code), string(payload.WorkspaceID), currentRevision, payload.Error},
		)), true
	default:
		return nil, false
	}
}

func marshalDaemonAPIExecutionError(args []string, payload contract.ErrorPayload) ([]byte, bool) {
	switch requestedOutputFormat(args) {
	case OutputJSON:
		encoded, err := json.Marshal(payload)
		return encoded, err == nil
	case OutputJSONL:
		encoded, err := json.Marshal(struct {
			Type  string                `json:"type"`
			Error contract.ErrorPayload `json:"error"`
		}{Type: automationErrorKey, Error: payload})
		return append(encoded, '\n'), err == nil
	case OutputToon:
		message := payload.Error + checkpointErrorHint(payload)
		return []byte(renderToonObject("error", []string{clientMessageKey}, []string{message})), true
	default:
		return nil, false
	}
}

func marshalDiagnosticExecutionError(args []string, err error) ([]byte, bool) {
	item, ok := diagnosticspkg.ItemFromError(err)
	// Terminal's public contract requires JSON even for Cobra validation errors,
	// which do not carry a diagnostic item. Keep every other command's existing
	// human/JSONL error contract unchanged.
	if !ok && (requestedOutputFormat(args) != OutputJSON || len(args) == 0 || args[0] != terminalCommandKey) {
		return nil, false
	}
	if encoded, terminalError := marshalTerminalDiagnosticExecutionError(args, err); terminalError {
		return encoded, true
	}
	payload := contract.ErrorPayload{Error: diagnosticspkg.Redact(err.Error())}
	if ok {
		payload.Diagnostic = &item
	}
	switch requestedOutputFormat(args) {
	case OutputJSON:
		encoded, marshalErr := json.Marshal(payload)
		if marshalErr != nil {
			return nil, false
		}
		return encoded, true
	case OutputJSONL:
		encoded, marshalErr := json.Marshal(struct {
			Type  string                `json:"type"`
			Error contract.ErrorPayload `json:"error"`
		}{
			Type:  clientErrorKey,
			Error: payload,
		})
		if marshalErr != nil {
			return nil, false
		}
		return append(encoded, '\n'), true
	default:
		return nil, false
	}
}
