package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	eventspkg "github.com/compozy/compozy/internal/events"
	extensionpkg "github.com/compozy/compozy/internal/extension"
	"github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
)

const profileLifecycleEventWriteTimeout = 5 * time.Second

type daemonProfileEventRecorder struct {
	writer store.EventSummaryStore
	logger *slog.Logger
	now    func() time.Time
	state  *bootState
}

var _ profile.EventRecorder = (*daemonProfileEventRecorder)(nil)

func (d *Daemon) bootProfiles(
	state *bootState,
	database *globaldb.GlobalDB,
) (*profile.Manager, error) {
	recorder := &daemonProfileEventRecorder{writer: database, logger: state.logger, now: d.now, state: state}
	manager, err := profile.NewManager(
		profile.WithStore(database),
		profile.WithHomePaths(d.homePaths),
		profile.WithClock(d.now),
		profile.WithLogger(state.logger),
		profile.WithEventRecorder(recorder),
		profile.WithPlacementCatalog(
			extensionpkg.NewRegistry(database.DB(), extensionpkg.WithRegistryReadDB(database.ReadDB())),
		),
		profile.WithDesktopPartitionCatalog(profileDesktopPartitions{state: state}),
		profile.WithUserJournalRemover(profileUserJournal{state: state}),
		profile.WithUserToolArtifactRemover(profileUserToolArtifacts{state: state}),
		profile.WithAutomationReconciler(profileAutomationReconciler{state: state}),
	)
	if err != nil {
		return nil, fmt.Errorf("daemon: create profile manager: %w", err)
	}
	return manager, nil
}

// recoverProfiles resumes interrupted lifecycle operations.
//
// It runs after every dependency a journaled step can touch is wired — a delete
// that crashed between apply and finalize still owes a desktop purge, and resuming
// it before the window managers exist would fail the operation instead of
// completing it. Boot still reaches this well before any listener accepts traffic.
func recoverProfiles(ctx context.Context, state *bootState) error {
	if state == nil || state.profiles == nil {
		return nil
	}
	return state.profiles.Recover(ctx)
}

// settleBootRememberedProfile completes the lifecycle operation that reserves the
// installation's remembered profile when the operation only touches the profile
// directory.
//
// The boot reads the remembered profile's config layer before the recovery that resumes
// interrupted operations runs, because that read needs the profile's directory under its
// final name. A rename a previous daemon left between the database update and the
// filesystem move keeps the layer under the previous directory name, so the read would
// load the profile's config from the wrong directory.
//
// An operation that needs the runtime the daemon wires later — a desktop purge, a
// terminal journal sweep, a tool artifact sweep — stays with the recovery that runs
// after those dependencies exist, and an operation that already failed stays for the
// operator to retry.
//
// A settle that fails is reported to the caller instead of being swallowed, and the caller
// decides what to do with it: the boot continues, because the operator's recovery path is
// `compozy profile ops retry`, and that command needs a running daemon.
func settleBootRememberedProfile(ctx context.Context, state *bootState) error {
	if state == nil || state.profiles == nil {
		return nil
	}
	return state.profiles.SettleRememberedProfile(ctx)
}

// profileDesktopPartitions bridges profile deletion to the per-profile window
// managers, which are composed after the profile manager itself.
type profileDesktopPartitions struct {
	state *bootState
}

var _ profile.DesktopPartitionCatalog = profileDesktopPartitions{}

func (p profileDesktopPartitions) CountDesktopPartitions(ctx context.Context, profileID string) (int, error) {
	registry, err := p.registry()
	if err != nil {
		return 0, err
	}
	return registry.CountDesktopPartitions(ctx, profileID)
}

func (p profileDesktopPartitions) PurgeDesktopPartitions(ctx context.Context, profileID string) error {
	registry, err := p.registry()
	if err != nil {
		return err
	}
	return registry.PurgeDesktopPartitions(ctx, profileID)
}

func (p profileDesktopPartitions) registry() (*windowManagerRegistry, error) {
	if p.state == nil || p.state.windowManagers == nil {
		return nil, errors.New("daemon: window managers are unavailable")
	}
	return p.state.windowManagers, nil
}

func (r *daemonProfileEventRecorder) RecordProfileEvent(event profile.Event) {
	if r == nil {
		return
	}
	r.archiveTerminalProfile(event)
	if r.state != nil && r.state.providerUsage != nil {
		r.state.providerUsage.requestProfileSync(event)
	}
	if r.writer == nil {
		return
	}
	payload, err := json.Marshal(event)
	if err != nil {
		r.warn(event, "marshal", err)
		return
	}
	writeCtx, cancel := context.WithTimeout(context.Background(), profileLifecycleEventWriteTimeout)
	defer cancel()
	if err := r.writer.WriteEventSummary(writeCtx, daemonEventSummary(store.EventSummary{
		ProfileID: profileEventSummaryOwnerID(event),
		Type:      event.Name,
		Outcome:   string(eventspkg.OutcomeFor(event.Name)),
		Summary:   event.Name,
		Timestamp: r.timestamp(),
	}, payload)); err != nil {
		r.warn(event, "write", err)
		return
	}
	r.republishProfileResources(event)
}

// republishProfileResources publishes the skills first, because the hooks of a skill come from them.
func (r *daemonProfileEventRecorder) republishProfileResources(event profile.Event) {
	if r == nil || r.state == nil || (r.state.agentSkillResources == nil && r.state.hookBindings == nil) {
		return
	}
	if r.state.workspaceResolver != nil {
		r.state.workspaceResolver.InvalidateAll()
	}
	if r.state.agentSkillResources != nil {
		r.republish(event, "skill_resources", func(ctx context.Context) error {
			return syncSkillResources(ctx, r.state.agentSkillResources)
		})
	}
	if r.state.hookBindings != nil {
		r.republish(event, "hook_bindings", r.state.hookBindings.Sync)
	}
}

func (r *daemonProfileEventRecorder) republish(
	event profile.Event,
	operation string,
	sync func(context.Context) error,
) {
	ctx, cancel := context.WithTimeout(context.Background(), profileLifecycleEventWriteTimeout)
	defer cancel()
	if err := sync(ctx); err != nil {
		r.warn(event, operation, err)
	}
}

func (r *daemonProfileEventRecorder) archiveTerminalProfile(event profile.Event) {
	if event.Name != eventspkg.ProfileArchived || r.state == nil || r.state.terminals == nil {
		return
	}
	if err := r.state.terminals.ArchiveProfile(context.Background(), event.ProfileID); err != nil {
		r.warn(event, "archive terminals", err)
	}
}

func profileEventSummaryOwnerID(event profile.Event) string {
	// Lifecycle audits retain their subject even when it cannot own new writes.
	if event.ProfileState == profile.StateArchived {
		return store.DefaultProfileID
	}
	switch event.Name {
	case eventspkg.ProfileArchived, eventspkg.ProfileDeleted,
		eventspkg.ProfileLifecycleOpFailed, eventspkg.ProfileLifecycleOpRecovered:
		return store.DefaultProfileID
	default:
		return event.ProfileID
	}
}

func (r *daemonProfileEventRecorder) timestamp() time.Time {
	if r != nil && r.now != nil {
		return r.now().UTC()
	}
	return time.Now().UTC()
}

func (r *daemonProfileEventRecorder) warn(event profile.Event, operation string, err error) {
	if r.logger == nil {
		return
	}
	r.logger.Warn(
		"profile lifecycle event recording failed",
		"event", event.Name,
		"operation_id", event.OperationID,
		"operation", operation,
		"error", err,
	)
}

type profileAutomationReconciler struct {
	state *bootState
}

var _ profile.AutomationReconciler = profileAutomationReconciler{}

func (r profileAutomationReconciler) ReconcileProfileAutomations(ctx context.Context, profileID string) error {
	// Boot recovery precedes automation startup, which reads the committed pause state.
	if r.state == nil || r.state.automation == nil {
		return nil
	}
	reconciler, ok := r.state.automation.(profile.AutomationReconciler)
	if !ok {
		return errors.New("daemon: automation runtime cannot reconcile profile state")
	}
	return reconciler.ReconcileProfileAutomations(ctx, profileID)
}
