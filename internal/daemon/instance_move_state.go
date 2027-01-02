package daemon

import (
	"context"
	"crypto/sha256"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"path"

	"github.com/compozy/compozy/internal/agentmemory"
	"github.com/compozy/compozy/internal/automation"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/instancemove"
	"github.com/compozy/compozy/internal/monitor"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/workspaceaccess"
	"github.com/compozy/compozy/internal/worktree"
)

type instanceMoveState struct {
	state *bootState
	repo  *globaldb.InstanceRepo
}

type instanceMoveAssets struct {
	Files        map[string][]byte
	Notes        agentmemory.MoveNotes
	Definitions  automation.MoveDefinitions
	PullRequests []globaldb.MovePullRequest
}

func newInstanceMoveState(state *bootState, db *globaldb.GlobalDB) instancemove.State {
	return &instanceMoveState{state: state, repo: db.Instances()}
}

func (s *instanceMoveState) Preflight(ctx context.Context, x *instancemove.Transfer) (instancemove.Plan, error) {
	res, err := s.repo.MoveResources(ctx, x)
	if err != nil {
		return instancemove.Plan{}, err
	}
	plan, err := s.repo.MovePlan(ctx, x, &res)
	if err != nil {
		return plan, err
	}
	def, err := s.definition(ctx, x, x.Source)
	if err != nil {
		return plan, err
	}
	if def.files == nil {
		return plan, moveBlocked()
	}
	plan.Definition, err = definitionDigest(def.files)
	if err != nil {
		return plan, err
	}
	if err := s.describeMove(ctx, x, &def, &res, &plan); err != nil {
		return plan, err
	}
	err = s.checkMoveCheckouts(ctx, x.InstanceID, &plan)
	return plan, err
}

func (s *instanceMoveState) checkMoveCheckouts(ctx context.Context, id string, plan *instancemove.Plan) error {
	checkouts, err := s.repo.MoveCheckouts(ctx, id)
	if err != nil {
		return err
	}
	for _, checkout := range checkouts {
		status, err := s.moveCheckoutStatus(ctx, checkout)
		if checkout.WorktreeID == "" && errors.Is(err, worktree.ErrWorkspaceNotGitBacked) {
			continue
		}
		if err != nil {
			return err
		}
		if status.ReadError != "" || status.DirtyFiles == nil {
			return moveBlocked()
		}
		add := func(code string, count *int) {
			if count != nil && *count > 0 {
				plan.Blockers = append(plan.Blockers, instancemove.Item{
					Code: code, Count: int64(*count), SessionID: checkout.SessionID, ResourceID: checkout.WorktreeID})
			}
		}
		add("uncommitted_work", status.DirtyFiles)
		if status.HasUpstream != nil && *status.HasUpstream {
			add("unpushed_work", status.Ahead)
		} else {
			add("unpushed_work", status.AheadOfBase)
		}
	}
	return nil
}

func (s *instanceMoveState) moveCheckoutStatus(
	ctx context.Context, checkout globaldb.MoveCheckout,
) (*worktree.Status, error) {
	if s.state.worktrees == nil {
		return nil, moveBlocked()
	}
	if checkout.WorktreeID != "" {
		return s.state.worktrees.Status(ctx, checkout.WorkspaceID, checkout.WorktreeID, true)
	}
	project, err := s.state.workspaceResolver.ResolveRegistration(ctx, checkout.WorkspaceID)
	if err != nil {
		return nil, err
	}
	// Each registered project gets an identity file, which Git reports as untracked until it is ignored.
	identity := path.Join(config.DirName, workspace.IdentityFileName)
	return s.state.worktrees.ProjectMoveStatus(ctx, project.RootDir, identity)
}

func (s *instanceMoveState) Admit(
	ctx context.Context,
	x *instancemove.Transfer,
	source instancemove.Definition,
) (instancemove.Plan, error) {
	plan, err := s.repo.AdmitMove(ctx, x)
	if err != nil {
		return plan, err
	}
	target, err := s.definition(ctx, x, x.Target)
	if err != nil {
		return plan, err
	}
	plan.Blockers = append(plan.Blockers, target.conflicts(source)...)
	metadata := s.moveVaultMetadata(x.Target)
	plan.Missing = missingMoveAccess(ctx, x.Target, &source, metadata, s.state.mcpAuthStatus)
	return plan, nil
}

func (s *instanceMoveState) Freeze(ctx context.Context, x *instancemove.Transfer) (instancemove.Snapshot, error) {
	var snap instancemove.Snapshot
	def, err := s.definition(ctx, x, x.Source)
	if err != nil {
		return snap, err
	}
	sessions, ok := s.state.sessions.(*session.Manager)
	if !ok || def.files == nil {
		return snap, moveBlocked()
	}
	snap, err = s.repo.FreezeMove(ctx, x, def.key.Origin)
	if err != nil {
		return snap, err
	}
	instance, err := s.repo.Get(ctx, x.InstanceID)
	if err != nil {
		return snap, err
	}
	main := instance.MainSessionID
	if main != "" && s.state.sessionMonitors != nil {
		s.state.sessionMonitors.SuspendSession(main)
	}
	if err := cancelInstanceCheck(ctx, s.state, x.InstanceID); err != nil {
		return snap, err
	}
	if main != "" {
		err = sessions.StopInstanceTurn(ctx, main)
	}
	return snap, err
}

func (s *instanceMoveState) Release(ctx context.Context, x *instancemove.Transfer, _ instancemove.Snapshot) error {
	if err := s.repo.ReleaseMove(ctx, x); err != nil {
		return err
	}
	return s.resume(ctx, x, nil)
}

func (s *instanceMoveState) Export(
	ctx context.Context,
	x *instancemove.Transfer,
	snap instancemove.Snapshot,
) (instancemove.Payload, error) {
	var empty instancemove.Payload
	var plan instancemove.Plan
	if err := s.checkMoveCheckouts(ctx, x.InstanceID, &plan); err != nil {
		return empty, err
	}
	if len(plan.Blockers) > 0 {
		return empty, moveBlocked()
	}
	res, err := globaldb.FrozenMoveResources(snap)
	if err != nil {
		return empty, err
	}
	def, err := s.definition(ctx, x, x.Source)
	if err != nil {
		return empty, err
	}
	sessions, ok := s.state.sessions.(*session.Manager)
	if !ok || s.state.agentMemory == nil || def.files == nil {
		return empty, moveBlocked()
	}
	a := instanceMoveAssets{Files: def.files}
	a.Notes, err = s.state.agentMemory.MoveNotes(def.key)
	if err != nil {
		return empty, err
	}
	a.PullRequests, err = s.repo.MovePullRequests(ctx, res.Main)
	if err != nil {
		return empty, err
	}
	if len(res.Jobs)+len(res.Triggers) > 0 {
		manager, ok := s.state.automation.(*automation.Manager)
		if !ok {
			return empty, moveBlocked()
		}
		a.Definitions, err = manager.ExportMoveDefinitions(ctx, res.Jobs, res.Triggers, res.Enabled)
		if err != nil {
			return empty, err
		}
	}
	raw, err := json.Marshal(&a, json.Deterministic(true))
	if err != nil {
		return empty, err
	}
	return s.repo.ExportMove(ctx, x, snap, raw, sessions.InstanceInputStarted)
}

func (s *instanceMoveState) Import(
	ctx context.Context,
	x *instancemove.Transfer,
	p instancemove.Payload,
) (instancemove.Snapshot, error) {
	return s.repo.ImportMove(ctx, x, p, func(raw jsontext.Value, jobs, triggers []string) error {
		var a instanceMoveAssets
		if err := json.Unmarshal(raw, &a, json.RejectUnknownMembers(true)); err != nil {
			return err
		}
		d, err := s.definition(ctx, x, x.Target)
		if err != nil {
			return err
		}
		if err := d.validate(a.Files); err != nil {
			return err
		}
		if err := a.Definitions.ValidateMove(x, jobs, triggers); err != nil {
			return err
		}
		previous, err := s.repo.PreviousMoveResources(ctx, x)
		if err != nil {
			return err
		}
		if len(jobs)+len(triggers)+len(previous) > 0 {
			manager, ok := s.state.automation.(*automation.Manager)
			if !ok {
				return moveBlocked()
			}
			return manager.AdmitMoveDefinitions(ctx, x, &a.Definitions, previous)
		}
		return nil
	})
}

func (s *instanceMoveState) RemoveImport(ctx context.Context, x *instancemove.Transfer) error {
	return s.repo.RemoveMoveImport(ctx, x)
}

func (s *instanceMoveState) Archive(ctx context.Context, x *instancemove.Transfer) error {
	if err := s.repo.ArchiveMove(ctx, x); err != nil {
		return err
	}
	instance, err := s.repo.Get(ctx, x.InstanceID)
	if err != nil {
		return err
	}
	if instance.MainSessionID != "" && s.state.sessionMonitors != nil {
		s.state.sessionMonitors.SuspendSession(instance.MainSessionID)
	}
	return cancelInstanceCheck(ctx, s.state, x.InstanceID)
}

func (s *instanceMoveState) Complete(ctx context.Context, x *instancemove.Transfer) error {
	instance, err := s.repo.Get(ctx, x.InstanceID)
	if err != nil {
		return err
	}
	if instance.ArchivedAt == nil || instance.MainSessionID == "" {
		return nil
	}
	m, ok := s.state.sessions.(*session.Manager)
	if !ok {
		return moveBlocked()
	}
	err = instanceMainSessions{sessions: m}.Stop(ctx, instance.MainSessionID)
	if errors.Is(err, session.ErrSessionNotFound) {
		return nil
	}
	return err
}

func (s *instanceMoveState) Activate(ctx context.Context, x *instancemove.Transfer, snap instancemove.Snapshot) error {
	start, err := s.repo.MoveStart(ctx, x, snap)
	if err != nil {
		return err
	}
	var a instanceMoveAssets
	if len(start.Assets) > 0 {
		if err := json.Unmarshal(start.Assets, &a); err != nil {
			return err
		}
	}
	if !start.AlreadyActive {
		if err := s.activate(ctx, x, snap, &start, &a); err != nil {
			return err
		}
	}
	return s.resume(ctx, x, a.PullRequests)
}

func (s *instanceMoveState) activate(ctx context.Context, x *instancemove.Transfer, snap instancemove.Snapshot,
	start *globaldb.MoveStart, a *instanceMoveAssets) error {
	d, err := s.definition(ctx, x, x.Target)
	if err != nil {
		return err
	}
	var revisions map[string]string
	if !start.Restore {
		if s.state.agentMemory == nil || s.state.agentSkillResources == nil {
			return moveBlocked()
		}
		if err := d.install(a.Files); err != nil {
			return err
		}
		if err := s.state.agentSkillResources.Sync(ctx); err != nil {
			return err
		}
		if err := s.state.agentMemory.MergeMoveNotes(d.key, a.Notes); err != nil {
			return err
		}
		previous, err := s.repo.PreviousMoveResources(ctx, x)
		if err != nil {
			return err
		}
		if len(a.Definitions.Jobs)+len(a.Definitions.Triggers)+len(previous) > 0 {
			manager, ok := s.state.automation.(*automation.Manager)
			if !ok {
				return moveBlocked()
			}
			revisions, err = manager.ImportMoveDefinitions(ctx, x, &a.Definitions, previous)
			if err != nil {
				return err
			}
		}
	}
	var main, binding string
	if start.Start || len(a.PullRequests) > 0 {
		main, binding, err = s.moveMain(ctx, x)
		if err != nil {
			return err
		}
	}
	return s.repo.ActivateMove(ctx, x, snap, main, binding, d.key.Origin, revisions)
}

func (s *instanceMoveState) moveMain(ctx context.Context, x *instancemove.Transfer) (string, string, error) {
	m, ok := s.state.sessions.(*session.Manager)
	if !ok {
		return "", "", moveBlocked()
	}
	instance, err := s.repo.Get(ctx, x.InstanceID)
	if err != nil {
		return "", "", err
	}
	hash := sha256.Sum256(fmt.Appendf(nil, "%s/%d", x.MoveID, x.Generation))
	id := fmt.Sprintf("sess-%x", hash[:8])
	existing, err := m.StoredStatus(ctx, id)
	switch {
	case err == nil:
		if existing.InstanceID != instance.ID || existing.ProfileID != x.Target.ProfileID {
			return "", "", moveBlocked()
		}
	case errors.Is(err, session.ErrSessionNotFound):
		opts := session.CreateOpts{
			DesiredSessionID: id,
			InstanceID:       x.InstanceID,
			ProfileID:        x.Target.ProfileID,
			AgentName:        x.AgentName,
			Workspace:        x.Target.WorkspaceID,
			Type:             session.SessionTypeUser,
			Origin: workspaceaccess.Origin{
				Kind:    workspaceaccess.ActorDaemon,
				ID:      x.InstanceID,
				Ceiling: instance.GrantCeiling,
			},
			PromptOverlay: "This agent moved to this computer. Read its memory and open reports. Continue only pending work. " +
				"Check uncertain actions before you repeat a write.",
		}
		if x.Target.WorkspaceID == "" {
			opts.Scope = workspace.ScopeUser
		}
		if _, err := m.CreateAccepted(ctx, &session.CreateAcceptedOpts{Session: opts}); err != nil {
			return "", "", err
		}
	default:
		return "", "", err
	}
	binding, err := m.MonitorOwnerBinding(ctx, id)
	return id, binding, err
}

func (s *instanceMoveState) resume(
	ctx context.Context,
	x *instancemove.Transfer,
	watches []globaldb.MovePullRequest,
) error {
	instance, err := s.repo.Get(ctx, x.InstanceID)
	if err != nil {
		return err
	}
	if instance.ArchivedAt != nil || instance.PauseReason == "moving" || instance.PauseReason == "arriving" {
		return nil
	}
	if m, ok := s.state.automation.(*automation.Manager); ok {
		if err := m.ReconcileProfileAutomations(ctx, instance.ProfileID); err != nil {
			return err
		}
	}
	if svc := s.state.sessionMonitors; svc != nil && instance.MainSessionID != "" {
		if err := svc.ResumeMovedSession(ctx, instance.MainSessionID); err != nil {
			return err
		}
		for _, w := range watches {
			spec := monitor.Spec{
				SessionID:   instance.MainSessionID,
				WorkspaceID: instance.WorkspaceID,
				ProfileID:   instance.ProfileID,
				Kind:        monitor.KindPullRequest,
				Branch:      w.Branch,
				Description: w.Description,
			}
			if err := svc.RecreateMovedPullRequest(ctx, spec, w.Repository, w.Number); err != nil {
				return err
			}
		}
	}
	return releaseInstanceInputs(ctx, s.state, s.repo, instance)
}
