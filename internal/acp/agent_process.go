package acp

import (
	"context"
	"crypto/sha256"
	"fmt"
	"log/slog"
	"os/exec"
	"sync"
	"sync/atomic"
	"time"

	acpsdk "github.com/coder/acp-go-sdk"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/mcpbridge"
	speedpkg "github.com/compozy/compozy/internal/speed"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/subprocess"
	"github.com/compozy/compozy/internal/toolruntime"
)

// AgentProcess represents one running ACP-backed agent subprocess.
type AgentProcess struct {
	discardedProbe   *agyProbeFiles
	modeProviderName string
	executionPolicy  string
	firstTask        *FirstTaskScope
	PID              int
	AgentName        string
	Command          string
	Args             []string
	Cwd              string
	SessionID        string
	StartedAt        time.Time
	KernelToken      string

	capsMu          sync.RWMutex
	caps            Caps
	configRevision  uint64
	configChanged   chan struct{}
	runtimeConfigMu sync.Mutex
	managed         *subprocess.Process
	handle          Handle
	toolHostMu      sync.Mutex
	toolHost        ToolHost
	toolGateway     ToolExecutionGateway
	cmd             *exec.Cmd
	conn            *acpsdk.Connection
	stderr          *lockedBuffer
	processCtx      context.Context
	cancelProcess   context.CancelFunc
	permissions     permissionPolicy
	terminals       *terminalManager
	terminalCore    TerminalHost
	terminalScope   LocalTerminalScope
	processRegistry *toolruntime.Registry
	processRecord   *toolruntime.Handle

	// sessionMCP is the session/new and session/load MCP payload; mcpBridges
	// are the loopback HTTP bridges this process owns until it exits.
	sessionMCPMu     sync.Mutex
	sessionMCP       []acpsdk.McpServer
	hostedIdentity   hostedToolIdentity
	mcpBridges       []*mcpbridge.Bridge
	mcpBridgesClosed bool

	terminalProcessMu sync.Mutex
	terminalProcesses map[string]*toolruntime.Handle
	toolPrecheckMu    sync.Mutex
	toolPrechecks     []providerNativeToolPrecheck

	waitMu        sync.RWMutex
	waitErr       error
	done          chan struct{}
	stopRequested bool
	stopMu        sync.RWMutex

	permissionDenials *PermissionDenials
	reviewerMode      string
	// Set during startup and immutable after Start returns.
	unadvertisedStartupMode string
	providerName            string
	modelFilterProvider     string
	providerAuthMode        compozyconfig.ProviderAuthMode
	providerRouteActive     bool
	modelOwners             map[string]string
	providerRouteMu         sync.RWMutex
	providerRouteID         string
	providerRouteSecrets    []string
	providerRouteRelease    func()
	providerRouteReleased   bool
	providerFailureMu       sync.Mutex
	providerFailures        map[string]ProviderErrorDiagnostic

	logger       *slog.Logger
	compactionMu sync.Mutex
	compactions  map[string]*compactionState
	// compactionTerminalOrder lists retained terminal compactions oldest first;
	// retiredCompactions keeps only the ids of evicted ones so late updates drop.
	compactionTerminalOrder []string
	retiredCompactions      map[string]struct{}
	unknownUpdates          map[string]struct{}
	usageRangeWarning       sync.Once
	triagePolicyErr         error // Protected by promptMu; a mode violation permanently fences new prompts.
	promptMu                sync.RWMutex
	activePrompt            *activePromptState
	threadUnused            bool                // session/new made the thread and no prompt began. Protected by promptMu.
	asyncResume             *asyncResumeHandoff // Protected by promptMu.
	sessionStateTail        <-chan struct{}     // Last ordered session update. Protected by promptMu.

	pendingPermissionMu    sync.Mutex
	pendingPermissions     map[string]*pendingPermission
	permissionRequestSeq   uint64
	permissionTimeout      time.Duration
	actionGate             ProviderActionGate
	contentObserver        ToolContentObserver
	permissionWaitResolver PermissionWaitResolver
	permissionEventHandler func(AgentEvent, bool)
	sessionStateHandler    atomic.Pointer[func(*AgentProcess)]
	idleUpdatesDropped     atomic.Uint64
	elicitationAsker       ElicitationAsker
	// asyncElicitationResolved is invoked after an async codex clarify answer
	// is accepted, before the elicitation response is returned. It receives
	// this process so the session layer can open the resumed turn's event
	// sink. Nil keeps the legacy behavior where the resumed turn has no
	// host-owned sink (compozy/compozy#2170).
	asyncElicitationResolved func(context.Context, *AgentProcess, string) error
	hostedApprovals          hostedApprovals
	hostedAnnounced          hostedAnnouncements
	compozySessionID         string
	controlTimeout           time.Duration

	systemPromptMu       sync.Mutex
	systemPrompt         string
	systemPromptSent     bool
	deliveredSections    map[string][sha256.Size]byte
	systemPromptDelivery SystemPromptDeliveryMode
	startupManifest      StartupManifest
	promptCacheControl   *promptCacheControl

	childTasksMu      sync.Mutex
	childTasks        map[*processChildTask]struct{}
	childTasksClosing bool

	// sessionRoutes routes inbound ACP traffic by session id; forkMu serializes
	// session/fork calls so at most one fork capture is open (ADR-003).
	sessionRoutes sessionRouter
	forkMu        sync.Mutex

	// claudeTasks correlates Claude SDK task messages to native Agent/Task calls.
	claudeTasks claudeTaskTracker
}

type pendingPermission struct {
	requestID          string
	turnID             string
	response           chan permissionDecision
	supportedDecisions map[permissionDecision]struct{}
	resolvedBy         string
	resolver           *store.InteractionResolver
	expiresAt          time.Time
}

// Done returns a channel that closes when the subprocess exits.
func (p *AgentProcess) Done() <-chan struct{} {
	return p.done
}

// Wait blocks until the subprocess exits and returns its final error state.
func (p *AgentProcess) Wait() error {
	<-p.Done()
	p.waitMu.RLock()
	defer p.waitMu.RUnlock()
	return p.waitErr
}

// Stderr returns the captured subprocess output without session MCP credentials.
func (p *AgentProcess) Stderr() string {
	var output string
	switch {
	case p.handle != nil:
		output = p.handle.Stderr()
	case p.managed != nil:
		output = p.managed.Stderr()
	case p.stderr != nil:
		output = p.stderr.String()
	}
	return p.redactProviderRouteSecrets(p.redactSessionMCPSecrets(output))
}

// ProviderRouteIdentity returns the opaque identity of the active provider proxy route, or empty for direct.
func (p *AgentProcess) ProviderRouteIdentity() string {
	if p == nil {
		return ""
	}
	p.providerRouteMu.RLock()
	defer p.providerRouteMu.RUnlock()
	return p.providerRouteID
}

func (p *AgentProcess) setProviderRouteIdentity(id string) {
	if p == nil {
		return
	}
	p.providerRouteMu.Lock()
	p.providerRouteID = id
	p.providerRouteMu.Unlock()
}

func (p *AgentProcess) setProviderRouteSecrets(secrets []string) {
	if p == nil || len(secrets) == 0 {
		return
	}
	p.providerRouteMu.Lock()
	combined := make([]string, 0, len(p.providerRouteSecrets)+len(secrets))
	combined = append(combined, p.providerRouteSecrets...)
	combined = append(combined, secrets...)
	p.providerRouteSecrets = compactProviderRouteSecrets(combined)
	p.providerRouteMu.Unlock()
}

func (p *AgentProcess) setProviderRouteRelease(release func()) bool {
	if p == nil || release == nil {
		return true
	}
	p.providerRouteMu.Lock()
	if p.providerRouteReleased {
		p.providerRouteMu.Unlock()
		release()
		return false
	}
	prev := p.providerRouteRelease
	p.providerRouteRelease = release
	p.providerRouteMu.Unlock()
	if prev != nil {
		prev()
	}
	return true
}

func (p *AgentProcess) releaseProviderRoute() {
	if p == nil {
		return
	}
	p.providerRouteMu.Lock()
	p.providerRouteReleased = true
	release := p.providerRouteRelease
	p.providerRouteRelease = nil
	p.providerRouteMu.Unlock()
	if release != nil {
		release()
	}
}

func (p *AgentProcess) hasProviderRouteSecrets() bool {
	if p == nil {
		return false
	}
	p.providerRouteMu.RLock()
	defer p.providerRouteMu.RUnlock()
	return len(p.providerRouteSecrets) > 0
}

func (p *AgentProcess) redactProviderRouteSecrets(text string) string {
	if p == nil || text == "" {
		return text
	}
	p.providerRouteMu.RLock()
	secrets := p.providerRouteSecrets
	p.providerRouteMu.RUnlock()
	return scrubProviderRouteText(text, secrets)
}

// ExitStatus returns the OS exit facts exposed by the underlying process handle.
func (p *AgentProcess) ExitStatus() (subprocess.ExitStatus, bool) {
	if p == nil {
		return subprocess.ExitStatus{}, false
	}
	if provider, ok := p.handle.(interface {
		ExitStatus() (subprocess.ExitStatus, bool)
	}); ok {
		return provider.ExitStatus()
	}
	if p.managed != nil {
		return p.managed.ExitStatus()
	}
	if p.cmd != nil {
		return subprocess.ExitStatusFromProcessState(p.cmd.ProcessState)
	}
	return subprocess.ExitStatus{}, false
}

// HealthState returns the latest managed subprocess health snapshot.
func (p *AgentProcess) HealthState() subprocess.HealthState {
	if p == nil || p.managed == nil {
		return subprocess.HealthState{}
	}
	return p.managed.HealthState()
}

// CapsSnapshot returns the latest ACP capability/config snapshot.
func (p *AgentProcess) CapsSnapshot() Caps {
	if p == nil {
		return Caps{}
	}
	p.capsMu.RLock()
	defer p.capsMu.RUnlock()
	caps := CloneCaps(p.caps)
	caps.PermissionModeDegraded = p.permissionModeDegraded(caps)
	return caps
}

// PermissionModeDegraded reads the permission capability without cloning ACP options.
func (p *AgentProcess) PermissionModeDegraded() bool {
	p.capsMu.RLock()
	defer p.capsMu.RUnlock()
	return p.permissionModeDegraded(p.caps)
}

// notifyConfigChangedLocked wakes every configuration waiter after a revision bump.
// Callers hold capsMu.
func (p *AgentProcess) notifyConfigChangedLocked() {
	if p.configChanged != nil {
		close(p.configChanged)
	}
	p.configChanged = make(chan struct{})
}

// configRevisionAndChange returns the current revision and a channel closed by the
// next bump, so a caller can wait without polling.
func (p *AgentProcess) configRevisionAndChange() (uint64, <-chan struct{}) {
	p.capsMu.Lock()
	defer p.capsMu.Unlock()
	if p.configChanged == nil {
		p.configChanged = make(chan struct{})
	}
	return p.configRevision, p.configChanged
}

func (p *AgentProcess) setCaps(caps Caps) {
	if p == nil {
		return
	}
	p.capsMu.Lock()
	defer p.capsMu.Unlock()
	cloned := CloneCaps(caps)
	if p.providerRouteActive {
		cloned.ConfigOptions = filterRoutedCodexConfigOptions(
			cloned.ConfigOptions,
			p.modelFilterProvider,
			p.modelOwners,
		)
	}
	p.caps = cloned
	p.configRevision++
	p.notifyConfigChangedLocked()
}

func (p *AgentProcess) setConfigOptions(options []SessionConfigOption) {
	if p == nil {
		return
	}
	p.capsMu.Lock()
	defer p.capsMu.Unlock()
	p.setConfigOptionsLocked(options)
}

func (p *AgentProcess) setConfigOptionsLocked(options []SessionConfigOption) {
	p.configRevision++
	p.notifyConfigChangedLocked()
	if p.providerRouteActive {
		options = filterRoutedCodexConfigOptions(options, p.modelFilterProvider, p.modelOwners)
	}
	p.caps.ConfigOptions = preserveSyntheticModelConfigOption(p.caps.ConfigOptions, options)
	if resolution := p.caps.SpeedResolution; resolution != nil {
		p.caps.SpeedResolution = ResolveCurrentSpeed(resolution.Requested, p.caps.ConfigOptions)
	}
}

func (p *AgentProcess) setSpeedResolution(resolution *speedpkg.Resolution) {
	if p == nil {
		return
	}
	p.capsMu.Lock()
	defer p.capsMu.Unlock()
	p.caps.SpeedResolution = speedpkg.CloneResolution(resolution)
	if resolution != nil && resolution.Status == speedpkg.ResolutionApplied {
		p.caps.SpeedResolution = ResolveCurrentSpeed(resolution.Requested, p.caps.ConfigOptions)
	}
}

// ToolHost returns the local tool host used by this process.
func (p *AgentProcess) ToolHost() ToolHost {
	if p == nil {
		return nil
	}
	p.toolHostMu.Lock()
	defer p.toolHostMu.Unlock()
	return p.toolHost
}

func (p *AgentProcess) setWaitError(err error) {
	p.waitMu.Lock()
	defer p.waitMu.Unlock()
	p.waitErr = err
}

func (p *AgentProcess) stopWasRequested() bool {
	p.stopMu.RLock()
	defer p.stopMu.RUnlock()
	return p.stopRequested
}

func (p *AgentProcess) markStopRequested() {
	p.stopMu.Lock()
	defer p.stopMu.Unlock()
	p.stopRequested = true
}

func (p *AgentProcess) checkpointProcessOwner(ctx context.Context) error {
	if p == nil || p.processRecord == nil {
		return nil
	}
	if err := p.processRecord.Checkpoint(ctx, toolruntime.ProcessCheckpoint{
		Owner: &toolruntime.ProcessOwner{
			SessionID: p.SessionID,
		},
	}); err != nil {
		return fmt.Errorf("acp: checkpoint process owner: %w", err)
	}
	return nil
}
