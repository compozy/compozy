package acp

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"time"

	acpsdk "github.com/coder/acp-go-sdk"

	terminalpkg "github.com/compozy/compozy/internal/terminal"
	"github.com/compozy/compozy/internal/toolruntime"
)

const (
	clientAgentWaitingKey = "agent_waiting"
	clientDefaultKey      = "default"
)

const (
	defaultStopTimeout          = 5 * time.Second
	defaultStopDrainTimeout     = 3 * time.Second
	defaultControlTimeout       = 30 * time.Second
	defaultStartAttempts        = 2
	defaultPromptBufSize        = 128
	defaultPromptDrain          = 50 * time.Millisecond
	defaultPermissionWait       = 5 * time.Minute
	defaultProcessRecordTimeout = time.Second
	defaultClientName           = "compozy"
)

// defaultModelCatalogBudget bounds how long a model pin waits for a catalog that the
// provider publishes only after session/new: opencode announces the builtin catalog
// there and the full catalog seconds later via config_option_update.
const defaultModelCatalogBudget = 15 * time.Second

var (
	// ErrAgentDoesNotSupportSession reports that resume was requested for an ACP agent without session/load support.
	ErrAgentDoesNotSupportSession = errors.New("acp: agent does not support session/load")
	// ErrLoadSessionFailed reports that ACP session/load failed during resume.
	ErrLoadSessionFailed = errors.New("acp: load session failed")
	// ErrLoadSessionTimeout reports that ACP session/load or session/resume timed out
	// while the caller's context was still live.
	ErrLoadSessionTimeout = errors.New("acp: load session timed out")
	// ErrStartCleanupFailed reports that the process of a failed start did not stop.
	ErrStartCleanupFailed = errors.New("acp: stop failed while cleaning up failed start")
	// errModelConfigOptionRequired reports that a requested model needs an advertised ACP model option.
	errModelConfigOptionRequired = errors.New("acp: model config option required")
	// errModelConfigOptionReadOnly reports that model discovery has no writable
	// mutation in the active ACP protocol.
	errModelConfigOptionReadOnly = errors.New(
		"acp: model discovery is read-only; session/set_model is unavailable in the active ACP protocol",
	)
	// errConfigOptionUnconfirmed reports that the provider answered without applying the requested value.
	errConfigOptionUnconfirmed = errors.New("acp: provider did not confirm the requested value")
	// errProcessConnectionUninitialized reports that the driver received a process without an ACP connection.
	errProcessConnectionUninitialized = errors.New("acp: process connection is not initialized")
	// errProcessLifecycleUninitialized reports that the driver received a process without a managed lifecycle.
	errProcessLifecycleUninitialized = errors.New("acp: process lifecycle is not initialized")
	// errProcessExited reports that the process no longer accepts owned child work.
	errProcessExited = errors.New("acp: process has exited")
)

const requestErrorResourceNotFoundCode = -32002

// Option customizes the ACP driver.
type Option func(*Driver)

// Driver launches ACP agent subprocesses and brokers JSON-RPC traffic.
type Driver struct {
	logger                 *slog.Logger
	stopTimeout            time.Duration
	controlTimeout         time.Duration
	startAttempts          int
	promptBufferCap        int
	promptDrainWait        time.Duration
	permissionWait         time.Duration
	actionGate             ProviderActionGate
	contentObserver        ToolContentObserver
	permissionWaitResolver PermissionWaitResolver
	processRecordTimeout   time.Duration
	configSettleBudget     time.Duration
	modelCatalogBudget     time.Duration
	launcher               Launcher
	toolHost               ToolHost
	processRegistry        *toolruntime.Registry
	terminals              TerminalHost
	providerPreStarter     ProviderPreStarter
	agentNiceness          int
}

// WithLogger directs driver diagnostics to the provided logger.
func WithLogger(logger *slog.Logger) Option {
	return func(driver *Driver) {
		driver.logger = logger
	}
}

// WithStopTimeout overrides how long Stop waits before escalating to SIGKILL.
func WithStopTimeout(timeout time.Duration) Option {
	return func(driver *Driver) {
		driver.stopTimeout = timeout
	}
}

// WithAgentNiceness lowers the CPU priority of locally launched agent process
// groups; zero keeps the daemon's priority. It applies to the default local launcher.
func WithAgentNiceness(niceness int) Option {
	return func(driver *Driver) {
		driver.agentNiceness = niceness
	}
}

// WithControlTimeout bounds each non-prompt ACP request; nonpositive values use method-specific defaults.
func WithControlTimeout(timeout time.Duration) Option {
	return func(driver *Driver) { driver.controlTimeout = timeout }
}

// WithStartAttempts sets the fresh-process ceiling for timed-out session/new; nonpositive values use two.
func WithStartAttempts(attempts int) Option {
	return func(driver *Driver) { driver.startAttempts = attempts }
}

// WithPromptBufferSize overrides the per-prompt event buffer size.
func WithPromptBufferSize(size int) Option {
	return func(driver *Driver) {
		driver.promptBufferCap = size
	}
}

// WithPromptDrainWait overrides how long Prompt waits for trailing asynchronous updates.
func WithPromptDrainWait(wait time.Duration) Option {
	return func(driver *Driver) {
		driver.promptDrainWait = wait
	}
}

// WithPermissionTimeout overrides how long an interactive permission request waits for approval.
func WithPermissionTimeout(timeout time.Duration) Option {
	return func(driver *Driver) {
		driver.permissionWait = timeout
	}
}

// WithLauncher overrides the process launcher used by default for new ACP sessions.
func WithLauncher(launcher Launcher) Option {
	return func(driver *Driver) {
		driver.launcher = launcher
	}
}

// WithToolHost overrides the local tool host used by default for new ACP sessions.
func WithToolHost(toolHost ToolHost) Option {
	return func(driver *Driver) {
		driver.toolHost = toolHost
	}
}

// WithProcessRegistry injects shared tool process tracking and scoped interrupts.
func WithProcessRegistry(registry *toolruntime.Registry) Option {
	return func(driver *Driver) {
		driver.processRegistry = registry
	}
}

// WithTerminalManager injects the daemon-owned terminal core for local ACP commands.
func WithTerminalManager(manager TerminalHost) Option {
	return func(driver *Driver) {
		driver.terminals = manager
	}
}

// TerminalHost is the narrow terminal core consumed by ACP's three terminal methods.
type TerminalHost interface {
	OpenPipe(context.Context, terminalpkg.PipeRequest) (terminalpkg.Handle, error)
	Handle(context.Context, string, string, terminalpkg.ID) (terminalpkg.Handle, error)
	Release(context.Context, string, string, terminalpkg.ID, terminalpkg.Actor) error
}

// WithProcessRecordTimeout bounds process registry writes during ACP interruption and exit.
// Initial registration uses the startup context, like the rest of process initialization.
func WithProcessRecordTimeout(timeout time.Duration) Option {
	return func(driver *Driver) {
		driver.processRecordTimeout = timeout
	}
}

// WithProviderPreStarter injects the daemon-owned provider auth probe boundary.
func WithProviderPreStarter(starter ProviderPreStarter) Option {
	return func(driver *Driver) {
		driver.providerPreStarter = starter
	}
}

// New constructs an ACP driver with sensible defaults.
func New(opts ...Option) *Driver {
	driver := &Driver{
		logger:               slog.Default(),
		stopTimeout:          defaultStopTimeout,
		startAttempts:        defaultStartAttempts,
		promptBufferCap:      defaultPromptBufSize,
		promptDrainWait:      defaultPromptDrain,
		permissionWait:       defaultPermissionWait,
		processRecordTimeout: defaultProcessRecordTimeout,
		configSettleBudget:   defaultConfigSettleBudget,
		modelCatalogBudget:   defaultModelCatalogBudget,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(driver)
		}
	}
	if driver.logger == nil {
		driver.logger = slog.Default()
	}
	if driver.stopTimeout <= 0 {
		driver.stopTimeout = defaultStopTimeout
	}
	if driver.startAttempts <= 0 {
		driver.startAttempts = defaultStartAttempts
	}
	if driver.promptBufferCap <= 0 {
		driver.promptBufferCap = defaultPromptBufSize
	}
	if driver.promptDrainWait <= 0 {
		driver.promptDrainWait = defaultPromptDrain
	}
	if driver.permissionWait <= 0 {
		driver.permissionWait = defaultPermissionWait
	}
	if driver.processRecordTimeout <= 0 {
		driver.processRecordTimeout = defaultProcessRecordTimeout
	}
	if driver.modelCatalogBudget <= 0 {
		driver.modelCatalogBudget = defaultModelCatalogBudget
	}
	if driver.launcher == nil {
		driver.launcher = newLocalLauncher(driver.logger, driver.stopTimeout, driver.agentNiceness)
	}
	return driver
}

func (d *Driver) cleanupFailedStart(process *AgentProcess, startErr error) error {
	if startErr == nil || process == nil {
		return startErr
	}
	process.releaseProviderRoute()
	stopErr := d.Stop(context.Background(), process)
	startErr = attachStderr(startErr, process.Stderr())
	if stopErr != nil {
		return errors.Join(startErr, fmt.Errorf("%w: %w", ErrStartCleanupFailed, stopErr))
	}
	return startErr
}

// survivingProcess returns the process of a failed start that still runs after its cleanup. The caller
// keeps it to verify the exit.
func survivingProcess(process *AgentProcess, startErr error) *AgentProcess {
	if process == nil || process.done == nil || !errors.Is(startErr, ErrStartCleanupFailed) {
		return nil
	}
	select {
	case <-process.Done():
		return nil
	default:
		return process
	}
}

// IsLoadSessionResourceMissing reports whether a resume failed because the
// upstream ACP implementation no longer knows the referenced session id.
func IsLoadSessionResourceMissing(err error) bool {
	return errors.Is(err, ErrLoadSessionFailed) && requestErrorIndicatesMissingSession(err)
}

func requestErrorIndicatesMissingSession(err error) bool {
	reqErr, ok := errors.AsType[*acpsdk.RequestError](err)
	if !ok || reqErr == nil {
		return false
	}

	return reqErr.Code == requestErrorResourceNotFoundCode && requestErrorIndicatesSessionLoss(reqErr) ||
		requestErrorIndicatesMissingThread(reqErr)
}
