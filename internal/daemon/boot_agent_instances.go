package daemon

import (
	"context"
	"errors"
	"fmt"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/agentmemory"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/backgroundmodel"
	"github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
)

const (
	instanceStateActive = "active"
	instanceStatePaused = "paused"
)

type instanceRepositoryProvider interface {
	SetUnattendedTurnLimit(int64) error
	Instances() *globaldb.InstanceRepo
	InstanceReports() *globaldb.InstanceReportRepo
	SkillReviews() *globaldb.SkillReviewRepo
}

func (d *Daemon) bootAgentInstances(ctx context.Context, state *bootState) error {
	manager, ok := state.sessions.(*session.Manager)
	if !ok {
		return nil
	}
	provider, ok := state.registry.(instanceRepositoryProvider)
	if !ok {
		return errors.New("daemon: instance repositories unavailable")
	}
	if err := d.configureInstanceLimits(ctx, state, provider); err != nil {
		return err
	}
	repo := provider.Instances()
	manager.SetInstanceCeilingReader(instanceCeilingReader(repo))
	definitions := d.bootInstanceDefinitions(state, manager)
	prepare := backgroundModelPreparation(state, definitions, provider)
	state.backgroundModel = backgroundmodel.New(prepare)
	service, err := d.newInstanceService(state, manager, provider, repo, definitions)
	if err != nil {
		return fmt.Errorf("daemon: create instance service: %w", err)
	}
	manager.SetInstancePauseHandler(service.AfterPause)
	state.agentInstances = &core.AgentInstanceAPI{
		Diagnostics: core.InstanceDiagnostics{
			MonthlyBudgetPending: func() bool { return state.pendingMonthlyBudget.Load() != nil },
			ReviewerLevel: func(ctx context.Context, id string) (string, error) {
				info, err := manager.StoredStatusWithoutInstance(ctx, id)
				if err != nil {
					return "", err
				}
				return info.EffectivePermissions, nil
			},
			ReviewerReady: func(ctx context.Context, instance agentinstance.Instance) bool {
				req := backgroundmodel.Request{Role: backgroundmodel.RoleActionReview, InstanceID: instance.ID}
				if _, ok := manager.Get(instance.MainSessionID); ok {
					req.SessionID = instance.MainSessionID
				}
				return reviewerAvailable(ctx, prepare, req)
			},
			MemoryKey: func(ctx context.Context, instance agentinstance.Instance) (agentmemory.Key, error) {
				return instanceMemoryKey(ctx, state, definitions, instance)
			},
		},
		Operations:            operationStore(state),
		RoutineModel:          routineModelReader(definitions, state.deps.ModelCatalog),
		FollowUps:             newFollowUpService(state, repo),
		Clock:                 d.now,
		WithDailyBudgetUpdate: instanceBudgetUpdateCommit(state),
		AfterSeen:             instanceSeenPublisher(manager),
		AfterMonthlyResume:    monthlyResumeEffects(state, repo, manager),
		AfterDisposition:      func(instance agentinstance.Instance) { publishProposalChange(manager, instance) },
		QueueCap:              state.cfg.Session.BusyInput.QueueCap,
		AfterPicks:            instancePickEffects(state, repo, manager, definitions),
		ReadPeer:              definitions.instancePeer,
		ReadCatalog:           repo.InstanceCatalog,
		Metrics:               repo.Metrics,
		Service:               service, Store: repo, Reports: provider.InstanceReports(),
		WakeState: repo.WakeState, CountActive: repo.CountActive,
		HeldWakes: repo.HeldWakes, UnattendedTurnLimit: state.cfg.Agents.AlwaysOn.UnattendedTurnLimit,
		MaxActiveInstances: state.cfg.Agents.AlwaysOn.MaxActiveInstances,
		FatigueLimit:       state.cfg.Agents.Heartbeat.FatigueLimit,
		ReadPayload: func(ctx context.Context, instance agentinstance.Instance) (contract.AgentInstancePayload, error) {
			return definitions.instancePayload(ctx, instance, repo)
		},
		Authority: agentinstance.Authority{Callers: repo, Access: state.accessPolicy},
		Profiles:  instanceProfileOwners(state.profiles),
	}
	d.bindDeliveryChecks(state, manager, provider)
	d.bindInstanceSkillReviews(state, provider, definitions)
	// Interrupted skill installs are recovered from disk before any API route serves.
	reconcileSkillInstalls(ctx, state, definitions)
	state.deps.AgentInstances = state.agentInstances
	return nil
}

func (d *Daemon) configureInstanceLimits(
	ctx context.Context,
	state *bootState,
	provider instanceRepositoryProvider,
) error {
	if err := provider.SetUnattendedTurnLimit(state.cfg.Agents.AlwaysOn.UnattendedTurnLimit); err != nil {
		return err
	}
	if global, ok := state.registry.(interface {
		SetGlobalMonthlyBudget(context.Context, agentinstance.MonthlyBudgetLimits) error
	}); ok {
		cfg := state.currentConfig().Agents.AlwaysOn
		limits := agentinstance.MonthlyBudgetLimits{Tokens: cfg.MonthlyTokenLimit, USD: cfg.MonthlyUSDLimit}
		month := agentinstance.BudgetMonth(d.currentTime())
		if err := global.SetGlobalMonthlyBudget(ctx, limits); err != nil {
			if errors.Is(err, agentinstance.ErrBudgetHistoryUncertain) {
				state.pendingMonthlyBudget.Store(&deferredMonthlyLimit{month: month, limits: limits})
				state.logger.WarnContext(
					ctx,
					"Usage history is incomplete. The daemon kept the previous shared monthly limits.",
				)
				return nil
			}
			return err
		}
	}
	return nil
}

func (d *Daemon) newInstanceService(
	state *bootState, manager *session.Manager, provider instanceRepositoryProvider,
	repo *globaldb.InstanceRepo, definitions instanceDefinitions,
) (*agentinstance.Service, error) {
	admission := instanceServiceAdmission(definitions, repo, manager, state)
	mainSessions := instanceMainSessions{sessions: manager, attempts: repo, workAdmission: &d.admission}
	return agentinstance.NewService(
		agentinstance.WithStore(repo),
		agentinstance.WithAdmission(admission),
		agentinstance.WithResumeCommit(instanceBudgetResumeCommit(state, repo)),
		agentinstance.WithMainSessionRotator(&instanceMainRotator{
			sessions:   manager,
			store:      repo,
			monitors:   state.sessionMonitors,
			starter:    mainSessions,
			reports:    provider.InstanceReports(),
			now:        d.now,
			retryDelay: state.cfg.Agents.Heartbeat.DefaultInterval,
			changed: func(instance agentinstance.Instance) {
				manager.RecoverDeliveryChecks()
				state.notifyApprovalWake()
				state.standingContext.forgetRosters()
				manager.PublishInstanceCatalogChanged(instance.ProfileID, instance.WorkspaceID, instance.ID)
			},
		}),
		agentinstance.WithMainSessions(mainSessions),
		agentinstance.WithActiveLimit(state.cfg.Agents.AlwaysOn.MaxActiveInstances),
		agentinstance.WithClock(d.now),
		agentinstance.WithInstanceChanged(func(instance agentinstance.Instance) {
			manager.RecoverDeliveryChecks()
			state.notifyApprovalWake()
			state.standingContext.forgetRosters()
			manager.PublishInstanceMainChanged(instance.ProfileID, instance.WorkspaceID, instance.MainSessionID)
			manager.PublishInstanceCatalogChanged(instance.ProfileID, instance.WorkspaceID, instance.ID)
		}),
		agentinstance.WithLifecycleHooks(newInstanceLifecycleHooks(state.hookDispatcher, definitions)),
		agentinstance.WithStateEffects(instanceStateEffects(state, repo)),
	)
}

func (d *Daemon) bootInstanceDefinitions(state *bootState, manager *session.Manager) instanceDefinitions {
	catalog := agentCatalogDependency(state.agentCatalog, agentSidecarCatalogs{
		soul: state.soulCatalog, heartbeat: state.heartbeatCatalog,
	})
	return instanceDefinitions{
		sourceDeclarations: &instanceSourceDeclarations{},
		monitors:           state.sessionMonitors,
		workspaces:         state.workspaceResolver,
		profiles:           state.profiles,
		agents:             catalog,
		sessions:           manager,
		mainRecoveryReady:  func() bool { return d.readiness.snapshot().phase == contract.DaemonReadinessReady },
		scriptsEnabled:     state.cfg.Agents.Heartbeat.Sources.ScriptsEnabled,
	}
}

func instanceBudgetResumeCommit(state *bootState, repo interface {
	DailyBudgetLimits(context.Context, string) (agentinstance.DailyBudgetLimits, error)
	HasMonthlyLimits(context.Context, string) (bool, error)
}) func(context.Context, string, func(context.Context) error) error {
	return func(ctx context.Context, instanceID string, commit func(context.Context) error) error {
		resume := func(ctx context.Context) error {
			if err := reconcileInstanceBudgetBeforeResume(ctx, instanceID, repo, state.observer); err != nil {
				return err
			}
			return commit(ctx)
		}
		if fenced, ok := state.observer.(interface {
			WithDailyBudgetMutation(context.Context, func(context.Context) error) error
		}); ok {
			return fenced.WithDailyBudgetMutation(ctx, resume)
		}
		return resume(ctx)
	}
}

func instanceBudgetUpdateCommit(
	state *bootState,
) func(context.Context, string, bool, func(context.Context) error) error {
	return func(ctx context.Context, instanceID string, configured bool, commit func(context.Context) error) error {
		guarded, ok := state.observer.(interface {
			WithDailyBudgetUpdate(context.Context, string, func(context.Context) error) error
			WithDailyBudgetMutation(context.Context, func(context.Context) error) error
		})
		if !ok {
			return errors.New("daemon: instance budget recovery unavailable")
		}
		if !configured {
			return guarded.WithDailyBudgetMutation(ctx, commit)
		}
		return guarded.WithDailyBudgetUpdate(ctx, instanceID, commit)
	}
}

// Resume must not turn an opt-in safety feature into a requirement for old
// unbudgeted sessions to have readable history. Only configured limits need
// their current-day Done events recovered before the operator's state change.
func reconcileInstanceBudgetBeforeResume(
	ctx context.Context, instanceID string,
	reader interface {
		DailyBudgetLimits(context.Context, string) (agentinstance.DailyBudgetLimits, error)
		HasMonthlyLimits(context.Context, string) (bool, error)
	},
	observer any,
) error {
	limits, err := reader.DailyBudgetLimits(ctx, instanceID)
	if err != nil {
		return fmt.Errorf("daemon: read limits before instance resume: %w", err)
	}
	if limits.Tokens == nil && limits.USD == nil {
		monthly, err := reader.HasMonthlyLimits(ctx, instanceID)
		if err != nil || !monthly {
			return err
		}
	}
	if reconciler, ok := observer.(interface {
		ReconcileDailyBudgetInstance(context.Context, string) error
	}); ok {
		return reconciler.ReconcileDailyBudgetInstance(ctx, instanceID)
	}
	return errors.New("daemon: instance budget resume recovery unavailable")
}

func reconcileBootInstances(ctx context.Context, state *bootState) error {
	if state.agentInstances == nil {
		return nil
	}
	service := state.agentInstances.Service
	bindInstanceCatalogReconciliation(ctx, state, service.Reconcile)
	if err := service.Reconcile(ctx); err != nil {
		state.logger.ErrorContext(ctx, "daemon: reconcile instances at startup", "error", err)
	}
	return publishInstanceReports(ctx, state, "daemon: publish instance reports at startup")
}

// publishInstanceReports sweeps pending reports and logs publication failures; the instance
// maintenance worker retries them, so only cancellation reaches the caller.
func publishInstanceReports(ctx context.Context, state *bootState, message string) error {
	err := sweepInstanceReports(ctx, state)
	if err == nil {
		return nil
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return errors.Join(ctxErr, err)
	}
	state.logger.ErrorContext(ctx, message, "error", err)
	return nil
}

func bindInstanceCatalogReconciliation(ctx context.Context, state *bootState, reconcile func(context.Context) error) {
	if state.agentCatalog != nil {
		state.agentCatalog.setOnChange(func() {
			if state.toolProjectionEpoch != nil {
				state.toolProjectionEpoch.Advance()
			}
			if err := reconcile(ctx); err != nil {
				state.logger.ErrorContext(ctx, "daemon: reconcile instances after agent catalog change", "error", err)
			}
			if checks := state.currentProactiveChecks(); checks != nil {
				if err := checks.RecoverConfiguration(ctx, nil); err != nil {
					state.logger.ErrorContext(ctx, "daemon: recover checks after agent catalog change", "error", err)
				}
			}
		})
	}
}

func cancelInstanceCheck(ctx context.Context, state *bootState, id string) error {
	checks := state.currentProactiveChecks()
	if checks == nil {
		return nil
	}
	return checks.CancelInstance(ctx, id)
}

func instanceStateEffects(
	state *bootState,
	repo *globaldb.InstanceRepo,
) func(context.Context, agentinstance.Instance) error {
	return func(ctx context.Context, instance agentinstance.Instance) error {
		err := reconcileInstanceState(ctx, state, repo, instance)
		if instance.State == instanceStatePaused {
			return errors.Join(err, publishInstanceReports(ctx, state, "daemon: publish instance reports after pause"))
		}
		return err
	}
}

// instanceProfileOwners keeps an unwired profile manager a nil reader, so payloads fall back to
// the default owner label instead of calling through a nil manager.
func instanceProfileOwners(profiles *profile.Manager) core.ProfileOwnerReader {
	if profiles == nil {
		return nil
	}
	return profiles
}

func instancePickEffects(state *bootState, repo *globaldb.InstanceRepo, manager *session.Manager,
	definitions instanceDefinitions) func(context.Context, string, []agentinstance.Pick) error {
	return func(ctx context.Context, id string, picks []agentinstance.Pick) error {
		instance, err := repo.Get(ctx, id)
		if err != nil {
			return err
		}
		publishProposalChange(manager, instance)
		var failures []error
		for _, pick := range picks {
			state.logger.InfoContext(
				ctx,
				"agent.instance.pick",
				"instance_id",
				instance.ID,
				"report_id",
				pick.ReportID,
				"proposal_index",
				pick.ProposalIndex,
				"actor",
				pick.Actor,
			)
			if err := manager.ReleaseInstanceInputs(ctx, pick.TargetSession); err != nil {
				failures = append(failures, err)
			}
			_, err := newInstanceLifecycleHooks(
				state.hookDispatcher,
				definitions,
			).DispatchAgentInstance(ctx, proposalPickHook(instance, pick))
			if err != nil {
				failures = append(failures, err)
			}
		}
		return errors.Join(failures...)
	}
}

func instanceServiceAdmission(definitions instanceDefinitions, repo *globaldb.InstanceRepo,
	manager *session.Manager, state *bootState) *instanceAdmission {
	admission := &instanceAdmission{
		definitions: definitions,
		authority:   manager,
		callers:     repo,
		sessions:    instanceSessionReader{sessions: manager},
		reach:       instanceWorkspaceReach{policy: state.accessPolicy},
	}
	return admission
}

// instanceSeenPublisher refreshes acknowledged sessions before publishing the instance catalog change.
func instanceSeenPublisher(
	manager *session.Manager,
) func(context.Context, agentinstance.Instance, []store.SessionAttentionCommit) {
	return func(_ context.Context, instance agentinstance.Instance, commits []store.SessionAttentionCommit) {
		manager.PublishPendingInteractionCommits(commits, func() {
			manager.PublishInstanceCatalogChanged(instance.ProfileID, instance.WorkspaceID, instance.ID)
		})
	}
}
