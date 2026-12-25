package daemon

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	core "github.com/compozy/compozy/internal/api/core"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/deadentity"
	mcppkg "github.com/compozy/compozy/internal/mcp"
	mcpauth "github.com/compozy/compozy/internal/mcp/auth"

	settingspkg "github.com/compozy/compozy/internal/settings"
	compozyupdate "github.com/compozy/compozy/internal/update"
)

// settingsSessionCounter counts the stored sessions without a read of their rows.
type settingsSessionCounter interface {
	CountSessions(ctx context.Context) (int64, error)
}

type settingsRuntimeSurface struct {
	mcpStatusCache    settingsMCPStatusCache
	digestKey         []byte
	state             *bootState
	config            compozyconfig.Config
	startedAt         time.Time
	sessions          SessionManager
	sessionCatalog    settingsSessionCounter
	observer          Observer
	automation        automationRuntime
	mcpAuthStore      mcpauth.TokenStore
	mcpAuthManager    *mcpauth.Manager
	mcpAuthGeneration *mcpauth.MutationGeneration
	mcpStatusTimeout  time.Duration
	mcpStatusMaxAge   time.Duration
	mcpHealthRegistry *mcppkg.RuntimeHealthRegistry
	mcpStdioPool      *mcppkg.StdioSessionPool
	mcpHealthKey      func(context.Context, mcpauth.Target) (mcppkg.RuntimeHealthKey, error)
	secretResolver    mcpauth.SecretRefResolver
	secretRefs        interface {
		ResolveRef(context.Context, string) (string, error)
	}
	lookupSecret func(string) string
	extensions   interface {
		List(context.Context) ([]contract.ExtensionPayload, error)
	}
	extensionRuntime func() extensionRuntime
	deadEntities     *deadentity.Service
	now              func() time.Time
	pid              func() int
	info             func() Info
}

var _ settingspkg.GeneralRuntimeProvider = (*settingsRuntimeSurface)(nil)
var _ settingspkg.AutomationRuntimeProvider = (*settingsRuntimeSurface)(nil)
var _ settingspkg.ObservabilityRuntimeProvider = (*settingsRuntimeSurface)(nil)
var _ settingspkg.ExtensionStatusProvider = (*settingsRuntimeSurface)(nil)
var _ settingspkg.TransportParityProvider = (*settingsRuntimeSurface)(nil)
var _ settingspkg.MCPAuthRuntimeProvider = (*settingsRuntimeSurface)(nil)
var _ settingspkg.MCPRuntimeProvider = (*settingsRuntimeSurface)(nil)

func newSettingsRuntimeSurface(d *Daemon, state *bootState) (*settingsRuntimeSurface, error) {
	if state == nil {
		return &settingsRuntimeSurface{}, nil
	}

	if state.mcpDigestKeys == nil {
		return nil, errors.New("daemon: MCP digest key provider is required")
	}
	digestKey, err := state.mcpDigestKeys.Key()
	if err != nil {
		return nil, err
	}
	if len(digestKey) == 0 {
		return nil, errors.New("daemon: MCP digest key is required")
	}
	now, pid, info := settingsRuntimeFunctions(d)
	mcpAuthStore, mcpAuthRegistrations, secretResolver, secretRefs := settingsMCPAuthDependencies(state)
	mcpAuthManager, err := newSettingsMCPAuthManagerWithAuthorization(
		mcpAuthStore,
		&daemonMCPAuthNotifier{
			writer: state.registry,
			logger: state.logger,
			now:    now,
		},
		mcpAuthRegistrations,
		secretResolver,
		state.cfg.MCP.OAuth,
		func(ctx context.Context, cfg mcpauth.ServerConfig) error {
			return authorizeMCPAuthNetwork(ctx, state, cfg)
		},
		state.mcpAuthGeneration,
	)
	if err != nil {
		return nil, err
	}
	lookupSecret := os.Getenv
	if d != nil && d.getenv != nil {
		lookupSecret = d.getenv
	}

	surface := &settingsRuntimeSurface{
		digestKey:         digestKey,
		state:             state,
		config:            state.cfg,
		startedAt:         state.startedAt,
		sessions:          state.sessions,
		observer:          state.observer,
		automation:        state.automation,
		mcpHealthRegistry: state.mcpRuntimeHealth,
		mcpStdioPool:      state.mcpStdioPool,
		mcpStatusTimeout:  state.cfg.MCP.StatusProbeTimeout,
		mcpHealthKey: func(ctx context.Context, target mcpauth.Target) (mcppkg.RuntimeHealthKey, error) {
			return extensionMCPHealthKeyForTarget(ctx, state, target)
		},
		mcpAuthStore:      mcpAuthStore,
		mcpAuthManager:    mcpAuthManager,
		mcpAuthGeneration: state.mcpAuthGeneration,
		secretResolver:    secretResolver,
		secretRefs:        secretRefs,
		lookupSecret:      lookupSecret,
		extensions:        state.deps.Extensions,
		extensionRuntime:  state.currentExtensionRuntime,
		deadEntities:      state.deadEntities,
		now:               now,
		pid:               pid,
		info:              info,
	}
	if catalog, ok := state.registry.(settingsSessionCounter); ok {
		surface.sessionCatalog = catalog
	}
	return surface, nil
}

func (d *Daemon) settingsInfoSnapshot() Info {
	if d == nil {
		return Info{}
	}

	d.mu.Lock()
	defer d.mu.Unlock()
	return d.info
}

func (s *settingsRuntimeSurface) GeneralRuntimeStatus(
	ctx context.Context,
) (settingspkg.DaemonRuntimeStatus, error) {
	status := settingspkg.DaemonRuntimeStatus{
		Available: s.sessions != nil && s.observer != nil,
		Status:    daemonRuntimeStatusRunning,
		Socket:    strings.TrimSpace(s.config.Daemon.Socket),
		HTTPHost:  strings.TrimSpace(s.config.HTTP.Host),
		HTTPPort:  s.config.HTTP.Port,
	}

	info := s.currentInfo()
	if info.PID > 0 {
		status.PID = info.PID
	} else if s.pid != nil {
		status.PID = s.pid()
	}
	if !info.StartedAt.IsZero() {
		status.StartedAt = info.StartedAt
	} else {
		status.StartedAt = s.startedAt
	}
	if info.Port > 0 {
		status.HTTPPort = info.Port
	}

	if !status.Available {
		return status, nil
	}

	summary, err := s.observer.RuntimeSummary(ctx)
	if err != nil {
		return settingspkg.DaemonRuntimeStatus{}, fmt.Errorf("daemon: settings general runtime summary: %w", err)
	}
	totalSessions, err := s.totalSessions(ctx)
	if err != nil {
		return settingspkg.DaemonRuntimeStatus{}, fmt.Errorf("daemon: settings general runtime sessions: %w", err)
	}

	status.UptimeSeconds = summary.UptimeSeconds
	status.ActiveSessions = summary.ActiveSessions
	status.ActiveAgents = summary.ActiveAgents
	status.TotalSessions = totalSessions
	status.Version = strings.TrimSpace(summary.Version)
	return status, nil
}

// totalSessions counts the catalog rows. The status summary and ListAll read the metadata of every
// stored session, which costs seconds on a large catalog.
func (s *settingsRuntimeSurface) totalSessions(ctx context.Context) (int, error) {
	if s.sessionCatalog != nil {
		count, err := s.sessionCatalog.CountSessions(ctx)
		return int(count), err
	}
	sessions, err := s.sessions.ListAll(ctx)
	return len(sessions), err
}

func (s *settingsRuntimeSurface) AutomationRuntimeStatus(
	ctx context.Context,
) (settingspkg.AutomationRuntimeStatus, error) {
	status := settingspkg.AutomationRuntimeStatus{Available: s.automation != nil}
	if s.automation == nil {
		return status, nil
	}

	managerStatus, err := s.automation.Status(ctx)
	if err != nil {
		return settingspkg.AutomationRuntimeStatus{}, fmt.Errorf("daemon: settings automation runtime: %w", err)
	}

	status.Running = managerStatus.Running
	status.SchedulerRunning = managerStatus.SchedulerRunning
	status.JobTotal = managerStatus.Jobs.Total
	status.JobEnabled = managerStatus.Jobs.Enabled
	status.TriggerTotal = managerStatus.Triggers.Total
	status.TriggerEnabled = managerStatus.Triggers.Enabled
	status.NextFire = managerStatus.NextFire
	if !managerStatus.LastSync.SyncedAt.IsZero() {
		status.LastSyncedAt = &managerStatus.LastSync.SyncedAt
	}
	return status, nil
}

func (s *settingsRuntimeSurface) ObservabilityRuntimeStatus(
	ctx context.Context,
) (settingspkg.ObservabilityRuntimeStatus, error) {
	status := settingspkg.ObservabilityRuntimeStatus{Available: s.observer != nil}
	if s.observer == nil {
		return status, nil
	}

	health, err := s.observer.Health(ctx)
	if err != nil {
		return settingspkg.ObservabilityRuntimeStatus{}, fmt.Errorf("daemon: settings observability runtime: %w", err)
	}

	status.Status = strings.TrimSpace(health.Status)
	status.GlobalDBSizeBytes = health.GlobalDBSizeBytes
	status.SessionDBSizeBytes = health.SessionDBSizeBytes
	status.ActiveSessions = health.ActiveSessions
	status.ActiveAgents = health.ActiveAgents
	status.UptimeSeconds = health.UptimeSeconds
	return status, nil
}

func (s *settingsRuntimeSurface) InstalledExtensions(
	ctx context.Context,
) ([]settingspkg.InstalledExtension, error) {
	if s.extensions == nil {
		return nil, nil
	}

	items, err := s.extensions.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("daemon: list installed extensions for settings: %w", err)
	}

	installed := make([]settingspkg.InstalledExtension, 0, len(items))
	for index := range items {
		item := &items[index]
		installed = append(installed, settingspkg.InstalledExtension{
			Name:          strings.TrimSpace(item.Name),
			Version:       strings.TrimSpace(item.Version),
			Enabled:       item.Enabled,
			State:         strings.TrimSpace(item.State),
			Health:        strings.TrimSpace(item.Health),
			HealthMessage: strings.TrimSpace(item.HealthMessage),
			LastError:     strings.TrimSpace(item.LastError),
			RequiresEnv:   append([]string(nil), item.RequiresEnv...),
			MissingEnv:    append([]string(nil), item.MissingEnv...),
		})
	}
	if err := s.attachExtensionPaletteSettings(installed); err != nil {
		return nil, err
	}
	return installed, nil
}

func (s *settingsRuntimeSurface) TransportParityStatus(
	context.Context,
) (settingspkg.TransportParityStatus, error) {
	httpMutationsAllowed := settingsHTTPMutationsAllowed(s.config.HTTP.Host)
	return settingspkg.TransportParityStatus{
		Known:          true,
		SettingsHTTP:   httpMutationsAllowed,
		SettingsUDS:    true,
		ExtensionsHTTP: httpMutationsAllowed,
		ExtensionsUDS:  true,
	}, nil
}

func settingsHTTPMutationsAllowed(host string) bool {
	normalized := strings.Trim(strings.TrimSpace(host), "[]")
	if strings.EqualFold(normalized, "localhost") {
		return true
	}
	ip := net.ParseIP(normalized)
	return ip != nil && ip.IsLoopback()
}

func (s *settingsRuntimeSurface) currentInfo() Info {
	if s == nil || s.info == nil {
		return Info{}
	}
	return s.info()
}

type settingsRestartController struct {
	daemon *Daemon
}

var _ core.SettingsRestartController = settingsRestartController{}

func (c settingsRestartController) RequestRestart(ctx context.Context) (core.SettingsRestartOperation, error) {
	if c.daemon == nil {
		return core.SettingsRestartOperation{}, errors.New("daemon: settings restart controller is required")
	}

	operation, err := c.daemon.RequestRestart(ctx)
	if err != nil {
		if errors.Is(err, compozyupdate.ErrOperationBlocked) {
			return core.SettingsRestartOperation{}, core.NewSettingsConflictError(
				errors.New("wait for the active update to complete before restarting the daemon"),
			)
		}
		if errors.Is(err, ErrRestartPreflightFailed) || errors.Is(err, ErrRestartInProgress) ||
			errors.Is(err, compozyupdate.ErrExecutorFenced) {
			// The request conflicts with the installed runtime's state, and the reason must reach the caller.
			return core.SettingsRestartOperation{}, core.NewSettingsConflictError(err)
		}
		return core.SettingsRestartOperation{}, err
	}
	return settingsRestartOperationFromDaemon(operation), nil
}

func (c settingsRestartController) GetRestartOperation(
	ctx context.Context,
	operationID string,
) (core.SettingsRestartOperation, error) {
	if c.daemon == nil {
		return core.SettingsRestartOperation{}, errors.New("daemon: settings restart controller is required")
	}

	operation, err := c.daemon.GetRestartOperation(ctx, operationID)
	if err != nil {
		if errors.Is(err, ErrRestartOperationNotFound) {
			return core.SettingsRestartOperation{}, core.NewSettingsNotFoundError(err)
		}
		return core.SettingsRestartOperation{}, err
	}
	return settingsRestartOperationFromDaemon(operation), nil
}

func settingsRestartOperationFromDaemon(operation RestartOperation) core.SettingsRestartOperation {
	return core.SettingsRestartOperation{
		OperationID:        strings.TrimSpace(operation.OperationID),
		Status:             strings.TrimSpace(string(operation.Status)),
		OldPID:             operation.OldPID,
		OldStartedAt:       operation.OldStartedAt,
		OldSocketPath:      strings.TrimSpace(operation.OldSocketPath),
		NewPID:             operation.NewPID,
		ActiveSessionCount: operation.ActiveSessionCount,
		FailureReason:      strings.TrimSpace(operation.FailureReason),
		StartedAt:          operation.StartedAt,
		UpdatedAt:          operation.UpdatedAt,
		CompletedAt:        operation.CompletedAt,
		Progress:           settingsRestartProgressFromDaemon(operation.Progress),
	}
}

func settingsRestartProgressFromDaemon(progress *RestartProgress) *core.SettingsRestartProgress {
	if progress == nil {
		return nil
	}
	return &core.SettingsRestartProgress{
		Phase:     progress.Phase,
		Stage:     progress.Stage,
		Completed: progress.Completed,
		Total:     progress.Total,
		UpdatedAt: progress.UpdatedAt,
	}
}
