package daemon

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/automation"
	"github.com/compozy/compozy/internal/automation/model"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

type automationActRuntime struct {
	*session.Manager
	beforeTurn  func(context.Context, string) error
	instances   *globaldb.InstanceRepo
	definitions instanceDefinitions
	policies    heartbeat.PolicyResolver
	now         func() time.Time
	childTTL    time.Duration
}

var _ automation.ActRuntime = (*automationActRuntime)(nil)

func (d *Daemon) bindActRuntime(state *bootState, runtime automationRuntime) {
	manager, ok := runtime.(*automation.Manager)
	if !ok {
		return
	}
	sessions, ok := state.sessions.(*session.Manager)
	if !ok {
		return
	}
	provider, ok := state.registry.(instanceRepositoryProvider)
	if !ok {
		return
	}
	definitions := d.bootInstanceDefinitions(state, sessions)
	catalog := agentCatalogDependency(
		state.agentCatalog,
		agentSidecarCatalogs{soul: state.soulCatalog, heartbeat: state.heartbeatCatalog},
	)
	manager.BindActRuntime(&automationActRuntime{
		beforeTurn: state.beforeMovedTurn,
		Manager:    sessions, instances: provider.Instances(), definitions: definitions, policies: catalog,
		now: d.now, childTTL: max(state.cfg.Agents.AlwaysOn.ApprovalTimeout,
			state.cfg.Agents.AlwaysOn.HoldTimeout+30*time.Minute),
	})
	sessions.SetAutomationActAdmission(manager.AdmitActTurn)
	sessions.SetActTurnSettled(func(ctx context.Context, identity session.PromptRunIdentity, refusal string) {
		var err error
		if refusal != "" {
			err = manager.FailActInput(ctx, identity, refusal)
		} else {
			err = manager.SettleActTurn(ctx, identity)
		}
		if err != nil {
			state.logger.ErrorContext(
				ctx,
				"automation: settle Act turn",
				"session_id",
				identity.SessionID,
				"turn_id",
				identity.TurnID,
				"error",
				err,
			)
		}
	})
}

func (r *automationActRuntime) target(ctx context.Context, job automation.Job) (*session.Info, error) {
	if model.IsJobExpired(job, r.now()) {
		return nil, automation.ErrJobExpired
	}
	instance, err := r.instances.AutomationTarget(ctx, job)
	if err != nil {
		return nil, err
	}
	if instance.OwnerGeneration > 1 && r.beforeTurn != nil {
		if err := r.beforeTurn(ctx, instance.ID); err != nil {
			return nil, err
		}
	}
	if instance.State == instanceStatePaused {
		return nil, fmt.Errorf("%w: %s", agentinstance.ErrPaused, instance.PauseReason)
	}
	if instance.State != instanceStateActive || instance.MainSessionID == "" {
		return nil, agentinstance.ErrStarting
	}
	target := heartbeat.CheckTarget{Instance: instance}
	if err := resolveInstanceCheckPolicy(ctx, r.definitions, r.policies, &target); err != nil {
		return nil, err
	}
	if target.Gate != "" {
		return nil, fmt.Errorf("%w: %s", agentinstance.ErrForbidden, target.Gate)
	}
	if job.RespectsQuietWindow() {
		allowed, reason, err := target.Policy.Preferences.AllowsAtDetailed(r.now())
		if err != nil {
			return nil, err
		}
		if !allowed {
			return nil, fmt.Errorf("%w: %s", automation.ErrActQuietWindow, reason)
		}
	}
	info, err := r.Status(ctx, instance.MainSessionID)
	if err != nil {
		return nil, err
	}
	if info == nil || info.ProfileID != job.ProfileID || info.WorkspaceID != job.WorkspaceID ||
		info.AgentName != job.AgentName {
		return nil, agentinstance.ErrScopeMismatch
	}
	return info, nil
}

func actSelfAuthored(job automation.Job, main *session.Info) bool {
	author := job.AuthorInstanceID()
	return job.AuthoredBy == daemonAgentField && author != "" && author == main.InstanceID
}

func actChildLimits(job automation.Job, main *session.Info) (*store.CreatorLimits, error) {
	if job.AuthoredBy == "operator" || actSelfAuthored(job, main) {
		return nil, nil
	}
	level := config.PermissionMode(job.AuthorLevel)
	current := config.PermissionMode(main.EffectivePermissions)
	if job.AuthoredBy == "package" || job.AuthoredBy == "config" {
		level = current
	}
	if level.Rank() < 0 || current.Rank() < 0 {
		return nil, agentinstance.ErrForbidden
	}
	grant := workspaceaccess.NarrowGrant(main.EffectiveWorkspaceAccess, job.GrantCeiling)
	if level.Rank() >= current.Rank() && grant == main.EffectiveWorkspaceAccess {
		return nil, nil
	}
	if current.Rank() < level.Rank() {
		level = current
	}
	return &store.CreatorLimits{Level: string(level), WorkspaceAccess: grant, PathsMode: store.PermissionInherit}, nil
}

func (r *automationActRuntime) SelectActSession(
	ctx context.Context,
	job automation.Job,
	runID string,
) (string, string, error) {
	main, err := r.target(ctx, job)
	if err != nil {
		return "", "", err
	}
	if err := r.CheckInstanceBudget(ctx, main.ID); err != nil {
		return "", "", err
	}
	limits, err := actChildLimits(job, main)
	if err != nil {
		return "", "", err
	}
	if limits == nil {
		return main.ID, main.ID, nil
	}
	if main.State == session.StateStopped {
		if _, err := r.Resume(ctx, main.ID); err != nil {
			return "", "", err
		}
	}
	child, err := r.Spawn(ctx, &session.SpawnOpts{
		ParentSessionID: main.ID, AgentName: job.AgentName, Name: job.Name,
		Permissions: config.PermissionMode(limits.Level), CreatorLimits: limits, InheritPermissions: true,
		IdempotencyKey: "job:" + runID, TTL: r.childTTL, NotifyCreator: true, NotifyCreatorSet: true,
	})
	if err != nil {
		return "", "", err
	}
	return child.ID, main.ID, nil
}

func (r *automationActRuntime) AdmitAct(ctx context.Context, job automation.Job, run automation.Run) error {
	main, err := r.target(ctx, job)
	if err != nil {
		return err
	}
	if main.ID != run.Metadata["act_main_session"] {
		return agentinstance.ErrScopeMismatch
	}
	limits, err := actChildLimits(job, main)
	if err != nil {
		return err
	}
	if run.SessionID == main.ID {
		if limits != nil {
			return agentinstance.ErrForbidden
		}
		return nil
	}
	child, err := r.Status(ctx, run.SessionID)
	if err != nil {
		return err
	}
	if child == nil || child.ProfileID != job.ProfileID || child.WorkspaceID != main.WorkspaceID ||
		child.Lineage == nil || child.Lineage.ParentSessionID != main.ID {
		return agentinstance.ErrScopeMismatch
	}
	level := config.PermissionMode(child.EffectivePermissions)
	if level.Rank() < 0 || level.Rank() > config.PermissionMode(main.EffectivePermissions).Rank() ||
		(job.AuthoredBy == daemonAgentField && level.Rank() > config.PermissionMode(job.AuthorLevel).Rank()) ||
		workspaceaccess.NarrowGrant(main.EffectiveWorkspaceAccess, job.GrantCeiling) != child.EffectiveWorkspaceAccess {
		return agentinstance.ErrForbidden
	}
	return nil
}

func (r *automationActRuntime) EndAct(ctx context.Context, run automation.Run) error {
	mainID, ok := run.Metadata["act_main_session"].(string)
	if !ok || mainID == "" || run.SessionID == mainID {
		return nil
	}
	return r.stopIdleChild(ctx, run)
}

func (r *automationActRuntime) stopIdleChild(ctx context.Context, run automation.Run) error {
	if r.IsPrompting(run.SessionID) || r.CheckingActDelivery(run.SessionID) {
		return nil
	}
	waiting, err := r.instances.PendingActChildWork(ctx, run.SessionID)
	if err != nil || waiting {
		return err
	}
	cause := session.CauseCompleted
	if run.Status != automation.RunCompleted {
		cause = session.CauseFailed
	}
	err = r.RequestStopWithCause(session.WithAutomationStopActor(ctx), run.SessionID, cause, run.Error)
	if errors.Is(err, session.ErrSessionNotFound) || errors.Is(err, store.ErrSessionNotFound) {
		return nil
	}
	return err
}

// Act retries share the checkpoint barrier with approval wakes, including deferred sign-in.
func (s *bootState) recoverActRuns(ctx context.Context) error {
	if !s.approvalWakesEnabled.Load() {
		return nil
	}
	if sessions, ok := s.sessions.(*session.Manager); ok {
		sessions.RetryDeferredActs()
	}
	if recovery, ok := s.automation.(interface{ RecoverActRuns(context.Context) error }); ok {
		return errors.Join(recovery.RecoverActRuns(ctx), s.closeIdleActChildren(ctx))
	}
	return nil
}

func (s *bootState) closeIdleActChildren(ctx context.Context) error {
	sessions, ok := s.sessions.(*session.Manager)
	if !ok {
		return nil
	}
	provider, ok := s.registry.(instanceRepositoryProvider)
	if !ok {
		return nil
	}
	runtime := automationActRuntime{Manager: sessions, instances: provider.Instances()}
	children, err := runtime.instances.FinishedActChildren(ctx)
	if err != nil {
		return err
	}
	var failures []error
	for _, child := range children {
		if err := runtime.stopIdleChild(ctx, child); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}
