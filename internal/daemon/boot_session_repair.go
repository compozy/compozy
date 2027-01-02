package daemon

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"

	"github.com/compozy/compozy/internal/observe"

	"github.com/compozy/compozy/internal/session"

	"github.com/compozy/compozy/internal/skills"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"

	"github.com/compozy/compozy/internal/toolruntime"

	"github.com/compozy/compozy/internal/vault"
)

// Increase bootSessionCheckVersion when the repair checks or their results change.
// bootSessionRepair installs lifecycle handlers before replaying pending stops and repairing history.
// A failure of one session holds that session back. Only a failure that the sessions share, such as the
// global database or the storage of the sessions, stops the start.
func (d *Daemon) bootSessionRepair(ctx context.Context, state *bootState) error {
	if state == nil {
		return errors.New("daemon: boot session repair state is required")
	}
	if state.sessions == nil {
		return errors.New("daemon: boot session repair requires session manager")
	}
	// Stop receipts may still own Goal cancellation. Install its handler before
	// recovery; server preparation refreshes late-bound runtime dependencies later.
	if err := d.prepareServerDependencies(ctx, state); err != nil {
		return err
	}
	if err := d.installBootSupervisedWorkRecovery(state); err != nil {
		return err
	}
	if err := recoverBootPendingStops(ctx, state); err != nil {
		return err
	}
	infos, err := state.sessions.ListAll(ctx)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return fmt.Errorf("daemon: boot session repair canceled: %w", ctxErr)
		}
		return fmt.Errorf("daemon: boot session inventory recovery failed: %w", err)
	}
	// Proofs from the previous boot let unchanged sessions skip their database open and repair pass.
	watermarks := loadBootSessionWatermarks(d.homePaths, state.logger)
	state.sessionWatermarks = watermarks
	defer watermarks.save(state.logger)
	report := d.migrationProgressReporter()
	infos, err = upgradeBootSessionDatabases(ctx, state, infos, report, watermarks)
	if err != nil {
		return err
	}
	if manager, ok := state.sessions.(*session.Manager); ok {
		if err := manager.RecoverRestartNotes(ctx, state.sessionProcesses); err != nil {
			return fmt.Errorf("daemon: recover restart notes: %w", err)
		}
	}
	reapBootVerdictSessions(ctx, state.sessions, state.logger, state.withoutHeldSessions(infos))
	unsettled := bootUnsettledSessions(state.withoutHeldSessions(infos), watermarks)
	if err := captureBootRestartInterruptions(ctx, state, unsettled, report); err != nil {
		return err
	}
	if err := d.checkBootSessionStorage(state); err != nil {
		return err
	}
	recoverBootStaleInputDispatches(ctx, state)
	if err := recoverBootPendingInteractions(ctx, state, state.withoutHeldSessions(infos)); err != nil {
		return err
	}
	if err := captureBootRestartProcesses(ctx, state); err != nil {
		return err
	}
	if err := reconcileBootDerivedSessionEvents(ctx, state, state.withoutHeldSessions(infos)); err != nil {
		return err
	}
	unsettled = state.withoutHeldSessions(unsettled)
	if err := repairBootSessionHistories(ctx, state, unsettled, watermarks, report); err != nil {
		return err
	}
	return recoverBootSessionHealth(ctx, state)
}

func captureBootRestartProcesses(ctx context.Context, state *bootState) error {
	db, ok := state.registry.(*globaldb.GlobalDB)
	if !ok || state.restartID == "" {
		return nil
	}
	processes := make(map[string][]int)
	if state.sessionProcesses != nil {
		for id, alive := range state.sessionProcesses.SurvivingProcesses(state.restartBootAt) {
			for _, p := range alive {
				processes[id] = append(processes[id], p.PID)
			}
		}
	}
	if err := db.CaptureRestartSessionItems(ctx, state.restartID, state.restartBootAt, processes); err != nil {
		return fmt.Errorf("daemon: capture restart items: %w", err)
	}
	return nil
}

func logBootSessionRepair(state *bootState, result *session.RepairResult) {
	if result == nil {
		return
	}
	errorIssues := repairIssueCount(result, session.RepairSeverityError)
	if len(result.Actions) == 0 && errorIssues == 0 {
		return
	}
	state.logger.Info(
		"daemon: boot session repair complete",
		"session_id", result.SessionID,
		"persisted", result.Persisted,
		"actions", len(result.Actions),
		"issues", len(result.Issues),
		"error_issues", errorIssues,
	)
}

// recoverBootPendingInteractions expires the decisions that the restart made void. A session whose
// decision cannot expire is held back with that decision still open.
func recoverBootPendingInteractions(ctx context.Context, state *bootState, infos []*session.Info) error {
	recoverer, ok := state.sessions.(sessionRestartInteractionExpirer)
	if !ok {
		return nil
	}
	startedAt := time.Now()
	waiting, err := bootSessionsWithOpenInteractions(ctx, state, infos)
	if err != nil {
		return err
	}
	expired := 0
	for _, info := range waiting {
		if info == nil || strings.TrimSpace(info.ID) == "" {
			continue
		}
		recovered, err := recoverer.ExpireRestartInteractions(ctx, info.ID)
		expired += recovered
		if err != nil {
			if canceled := bootPassCanceled(ctx, err); canceled != nil {
				return fmt.Errorf("daemon: pending interaction recovery canceled: %w", canceled)
			}
			// Every session keeps its decisions in the global database, so its storage failure is shared.
			if store.IsStorageUnavailable(err) && !store.IsSQLiteBusy(err) {
				return fmt.Errorf("daemon: expire pending interactions for %s: %w", info.ID, err)
			}
			state.holdSession(ctx, bootStepInteraction,
				session.NewRecoveryFailure(info.ID, info.WorkspaceID, err))
			continue
		}
		if recovered > 0 {
			state.logger.Info(
				"daemon: pending interaction recovery complete",
				"session_id", info.ID,
				"expired", recovered,
			)
		}
	}
	state.logger.InfoContext(ctx, "daemon: boot interaction recovery complete",
		"inspected_sessions", len(waiting),
		"expired_interactions", expired,
		"duration_ms", time.Since(startedAt).Milliseconds(),
	)
	return nil
}

// bootSessionsWithOpenInteractions keeps the sessions that have a decision to expire. One catalog
// query finds them, so the pass costs nothing for the other retained sessions.
func bootSessionsWithOpenInteractions(
	ctx context.Context, state *bootState, infos []*session.Info,
) ([]*session.Info, error) {
	catalog, ok := state.registry.(sessionOpenInteractionCatalog)
	if !ok {
		return infos, nil
	}
	ids, err := catalog.ListSessionsWithOpenInteractions(ctx)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, fmt.Errorf("daemon: pending interaction recovery canceled: %w", ctxErr)
		}
		return nil, fmt.Errorf("daemon: find pending interactions: %w", err)
	}
	undecided := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		undecided[id] = struct{}{}
	}
	waiting := make([]*session.Info, 0, len(ids))
	for _, info := range infos {
		if info == nil {
			continue
		}
		if _, waits := undecided[info.ID]; waits {
			waiting = append(waiting, info)
		}
	}
	return waiting, nil
}

// reconcileBootDerivedSessionEvents re-emits session.derived lost to a crash between a
// derived child's commit and its ledger write (ADR-007). Ledger failures are logged. An event that
// is older than the retention is not lost, so it stays removed.
func reconcileBootDerivedSessionEvents(ctx context.Context, state *bootState, infos []*session.Info) error {
	reconciler, ok := state.sessions.(sessionDerivedEventReconciler)
	if !ok {
		return nil
	}
	startedAt := time.Now()
	retention := observe.RetentionConfigFromObservability(state.currentConfig().Observability)
	emitted, err := reconciler.ReconcileDerivedSessionEvents(ctx, infos, retention.Cutoff(startedAt))
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return fmt.Errorf("daemon: derived session event reconciliation canceled: %w", ctxErr)
		}
		state.logger.Warn("daemon: derived session event reconciliation failed", "error", err)
	}
	state.logger.InfoContext(ctx, "daemon: derived session event reconciliation complete",
		"emitted_events", emitted,
		"duration_ms", time.Since(startedAt).Milliseconds(),
	)
	return nil
}

// recoverBootStaleInputDispatches settles queue leases from the previous
// process before any session claims input. A row that cannot settle stays
// visible as dispatching; it must not block boot.
func recoverBootStaleInputDispatches(ctx context.Context, state *bootState) {
	recoverer, ok := state.sessions.(sessionStaleInputDispatchRecoverer)
	if !ok {
		return
	}
	if _, err := recoverer.RecoverStaleInputDispatches(ctx); err != nil {
		state.logger.Warn("daemon: stale input dispatch recovery incomplete", "error", err)
	}
}

func recoverBootSessionHealth(ctx context.Context, state *bootState) error {
	recoverer, ok := state.sessions.(sessionHealthRecoverer)
	if !ok {
		return nil
	}
	startedAt := time.Now()
	result, err := recoverer.RecoverSessionHealth(ctx)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return fmt.Errorf("daemon: session health recovery canceled: %w", ctxErr)
		}
		state.logger.Warn("daemon: session health recovery failed", "error", err)
		return nil
	}
	state.logger.InfoContext(ctx, "daemon: session health recovery complete",
		"refreshed_active", result.RefreshedActive,
		"recomputed", result.Recomputed,
		"marked_stale", result.MarkedStale,
		"duration_ms", time.Since(startedAt).Milliseconds(),
	)
	return nil
}

type sessionHealthRecoverer interface {
	RecoverSessionHealth(ctx context.Context) (session.HealthRecoveryResult, error)
}

type sessionDerivedEventReconciler interface {
	ReconcileDerivedSessionEvents(ctx context.Context, infos []*session.Info, retainedSince time.Time) (int, error)
}

var _ sessionDerivedEventReconciler = (*session.Manager)(nil)

type sessionPendingStopRecoverer interface {
	RecoverPendingStops(context.Context) error
}

type sessionStaleInputDispatchRecoverer interface {
	RecoverStaleInputDispatches(context.Context) (int, error)
}

var _ sessionStaleInputDispatchRecoverer = (*session.Manager)(nil)

type sessionRestartInteractionExpirer interface {
	ExpireRestartInteractions(ctx context.Context, sessionID string) (int, error)
}

type sessionOpenInteractionCatalog interface {
	ListSessionsWithOpenInteractions(ctx context.Context) ([]string, error)
}

var _ sessionOpenInteractionCatalog = (*globaldb.GlobalDB)(nil)

func bootShouldRepairSession(info *session.Info) bool {
	if info == nil || strings.TrimSpace(info.ID) == "" {
		return false
	}
	if info.State != session.StateStopped {
		return false
	}
	switch info.StopReason {
	case store.StopAgentCrashed, store.StopError, store.StopShutdown:
		return true
	default:
		return false
	}
}

func repairIssueCount(result *session.RepairResult, severity string) int {
	if result == nil {
		return 0
	}
	count := 0
	for _, issue := range result.Issues {
		if strings.TrimSpace(issue.Severity) == severity {
			count++
		}
	}
	return count
}

func sessionInputQueueStoreDependency(registry Registry) store.SessionInputQueueStore {
	queueStore, ok := registry.(store.SessionInputQueueStore)
	if !ok {
		return nil
	}
	return queueStore
}

func sessionPromptAdmissionStoreDependency(registry Registry) store.SessionPromptAdmissionStore {
	admissionStore, ok := registry.(store.SessionPromptAdmissionStore)
	if !ok {
		return nil
	}
	return admissionStore
}

func (d *Daemon) buildProviderVault(state *bootState) (*vault.Service, error) {
	if state == nil || state.registry == nil {
		return nil, errors.New("daemon: provider vault registry is required")
	}
	vaultStore, ok := state.registry.(vault.Store)
	if !ok {
		if state.logger != nil {
			state.logger.Warn(
				"daemon.provider_vault.disabled",
				"reason",
				"registry_missing_vault_store",
				"registry_type",
				fmt.Sprintf("%T", state.registry),
			)
		}
		return nil, nil
	}
	lookupEnv := func(key string) (string, bool) {
		value := d.getenv(key)
		return value, strings.TrimSpace(value) != ""
	}
	service, err := vault.NewService(
		vaultStore,
		compozyconfig.NewVaultKeyProvider(d.homePaths.HomeDir, lookupEnv),
		vault.WithLookupEnv(lookupEnv),
		vault.WithNow(d.now),
	)
	if err != nil {
		return nil, fmt.Errorf("daemon: create provider vault: %w", err)
	}
	return service, nil
}

func sessionProviderVaultDependency(service *vault.Service) session.ProviderSecretResolver {
	if service == nil {
		return nil
	}
	return service
}

func (d *Daemon) bootProcessRegistry(ctx context.Context, state *bootState) error {
	if state == nil {
		return errors.New("daemon: process registry state is required")
	}
	var store toolruntime.Store
	if processStore, ok := state.registry.(toolruntime.Store); ok {
		store = processStore
	}
	state.processRegistry = toolruntime.NewRegistry(
		store,
		toolruntime.WithLogger(state.logger),
		toolruntime.WithDaemonPID(d.pid()),
		toolruntime.WithNow(d.now),
	)
	report, err := state.processRegistry.ReconcileBoot(ctx)
	if err != nil {
		return fmt.Errorf("daemon: reconcile tool process registry: %w", err)
	}
	if report.Checked > 0 && state.logger != nil {
		state.logger.Info(
			"daemon: reconciled tool process registry",
			"checked", report.Checked,
			"interrupted", report.Interrupted,
			"stale", report.Stale,
		)
	}
	return nil
}

func (d *Daemon) sessionNotifier(state *bootState) session.Notifier {
	if state == nil {
		return nil
	}

	return state.notifier
}

func skillRegistryDependency(registry *skills.Registry) session.SkillRegistry {
	if registry == nil {
		return nil
	}
	return registry
}

func mcpResolverDependency(resolver *skills.MCPResolver) session.MCPResolver {
	if resolver == nil {
		return nil
	}
	return resolver
}

func bootSessionNeedsRepair(ctx context.Context, sessions SessionManager, info *session.Info) (bool, error) {
	if !bootShouldRepairSession(info) {
		return false, nil
	}
	if info.StopReason != store.StopShutdown {
		return true, nil
	}
	reader, ok := sessions.(interface {
		HasPendingRestart(context.Context, string) (bool, error)
	})
	if !ok {
		return false, nil
	}
	return reader.HasPendingRestart(ctx, info.ID)
}
