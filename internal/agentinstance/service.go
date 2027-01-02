package agentinstance

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/hooks"

	"github.com/compozy/compozy/internal/workspaceaccess"
)

type ListQuery struct {
	ProfileID, WorkspaceID, AfterID string
	AgentName, State                string
	AllWorkspaces                   bool
	// AllProfiles reads the owner-labeled aggregate; ProfileID is then empty.
	AllProfiles bool
	// IncludeArchived also returns archived instances; skill install recovery uses it to reach target
	// roots whose last live instance was archived.
	IncludeArchived bool
	Limit           int
}

type InstanceStore interface {
	Get(context.Context, string) (Instance, error)
	PublishMissingMain(context.Context, string, string) (Instance, error)
	ReconciliationPage(context.Context, string, int) ([]Instance, error)
	Adopt(context.Context, Instance, string, int) (Instance, error)
	AdmitCreate(context.Context, Instance, int) (Instance, bool, error)
	BindMain(context.Context, string, string) (Instance, error)
	DeleteUnstarted(context.Context, string) error
	Pause(context.Context, string, string) (PauseResult, error)
	Resume(context.Context, string, int, bool) (Instance, error)
	Archive(context.Context, string) (Instance, error)
	Unarchive(context.Context, string, int, bool) (Instance, error)
	List(context.Context, ListQuery) ([]Instance, error)
}

type PauseResult struct {
	Instance
	Changed bool
}

type CreateRequest struct {
	Agent, Workspace, Profile string
	Actor                     workspaceaccess.ActorRef
}

// Admission resolves authenticated lineage, definition and intersected permissions at the daemon boundary.
type Admission interface {
	ResolveCreate(context.Context, CreateRequest) (Instance, error)
	ValidateResume(context.Context, Instance) error
	ResolveAdopt(context.Context, AdoptRequest) (Instance, error)
}

type StartMainSession struct{ Instance Instance }

type MainSessionStarter interface {
	Start(context.Context, StartMainSession) (string, error)
	Stop(context.Context, string) error
	CheckMain(context.Context, string) error
}

type Service struct {
	stateEffects func(context.Context, Instance) error
	withResume   func(context.Context, string, func(context.Context) error) error
	reconcileMu  sync.Mutex
	rotator      MainSessionRotator
	changed      func(Instance)
	hooks        LifecycleHooks
	store        InstanceStore
	admission    Admission
	starter      MainSessionStarter
	limit        int
	now          func() time.Time
}

type Option func(*Service)

func WithStore(store InstanceStore) Option     { return func(s *Service) { s.store = store } }
func WithAdmission(admission Admission) Option { return func(s *Service) { s.admission = admission } }

// WithResumeCommit lets the daemon serialize the durable resume with receipt recovery.
func WithResumeCommit(commit func(context.Context, string, func(context.Context) error) error) Option {
	return func(s *Service) { s.withResume = commit }
}
func WithMainSessions(starter MainSessionStarter) Option {
	return func(s *Service) { s.starter = starter }
}
func WithActiveLimit(limit int) Option { return func(s *Service) { s.limit = limit } }
func NewService(options ...Option) (*Service, error) {
	s := &Service{now: time.Now}
	for _, option := range options {
		option(s)
	}
	if s.store == nil || s.admission == nil || s.starter == nil || s.limit <= 0 {
		return nil, errors.New("agentinstance: store, admission, main sessions and positive limit are required")
	}
	return s, nil
}

func (s *Service) Create(ctx context.Context, req CreateRequest) (Instance, bool, error) {
	s.reconcileMu.Lock()
	defer s.reconcileMu.Unlock()
	input, err := s.admission.ResolveCreate(ctx, req)
	if err != nil {
		return Instance{}, false, err
	}
	instance, created, err := s.store.AdmitCreate(ctx, input, s.limit)
	if err == nil && !created {
		err = MoveError(instance.PauseReason, instance.MovedToComputerID)
	}
	if err != nil || !created {
		return instance, false, err
	}
	sessionID, err := s.starter.Start(ctx, StartMainSession{Instance: instance})
	if err != nil {
		if sessionID == "" {
			err = errors.Join(err, s.deleteUnstarted(ctx, instance.ID))
		}
		return instance, true, err
	}
	if sessionID == "" {
		return instance, true, errors.Join(
			errors.New("agentinstance: main session starter returned an empty session id"),
			s.deleteUnstarted(ctx, instance.ID),
		)
	}
	instance, err = s.store.BindMain(ctx, instance.ID, sessionID)
	if err == nil {
		s.notifyLifecycle(ctx, hooks.HookAgentInstanceCreated, instance)
	}
	return instance, true, err
}

func (s *Service) deleteUnstarted(ctx context.Context, id string) error {
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	return s.store.DeleteUnstarted(cleanupCtx, id)
}

// Pause persists the winning pause reason before applying its runtime effects.
func (s *Service) Pause(ctx context.Context, id, reason string) (Instance, error) {
	switch reason {
	case pauseReasonAgent,
		pauseReasonManual,
		"fatigue",
		"unattended",
		pauseReasonDefinitionNotAlwaysOn,
		pauseReasonDefinitionMissing:
	default:
		return Instance{}, errors.New("agentinstance: invalid pause reason")
	}
	result, err := s.store.Pause(ctx, id, reason)
	if err == nil && result.Changed {
		err = s.ApplyPause(ctx, result.Instance)
	}
	return result.Instance, err
}

func (s *Service) Resume(ctx context.Context, id string, actor workspaceaccess.ActorRef) (Instance, error) {
	instance, err := s.store.Get(ctx, id)
	if err != nil {
		return Instance{}, err
	}
	if err := MoveError(instance.PauseReason, instance.MovedToComputerID); err != nil {
		return Instance{}, err
	}
	if err := s.admission.ValidateResume(ctx, instance); err != nil {
		return Instance{}, err
	}
	if instance.State == instanceStatePaused && !humanOperator(actor) && OperatorOnlyResume(instance.PauseReason) {
		return Instance{}, ErrForbidden
	}
	var resumed Instance
	commit := func(ctx context.Context) error {
		var err error
		resumed, err = s.store.Resume(ctx, id, s.limit, humanOperator(actor))
		return err
	}
	err = s.commitActivation(ctx, id, commit)
	if err == nil && instance.State != resumed.State {
		s.notifyLifecycle(ctx, hooks.HookAgentInstanceResumed, resumed)
	}
	if err == nil {
		err = s.reconcileEffects(ctx, id)
	}
	return resumed, err
}

func (s *Service) commitActivation(ctx context.Context, id string, commit func(context.Context) error) error {
	if s.withResume != nil {
		return s.withResume(ctx, id, commit)
	}
	return commit(ctx)
}

// Unarchive reactivates the instance without starting a new main or restoring its pin.
func (s *Service) Unarchive(ctx context.Context, id string, actor workspaceaccess.ActorRef) (Instance, error) {
	s.reconcileMu.Lock()
	defer s.reconcileMu.Unlock()
	instance, err := s.store.Get(ctx, id)
	if err == nil {
		err = MoveError(instance.PauseReason, instance.MovedToComputerID)
	}
	if err != nil || instance.ArchivedAt == nil {
		return instance, err
	}
	if err := s.admission.ValidateResume(ctx, instance); err != nil {
		return Instance{}, err
	}
	var restored Instance
	err = s.commitActivation(ctx, id, func(ctx context.Context) error {
		var err error
		restored, err = s.store.Unarchive(ctx, id, s.limit, humanOperator(actor))
		return err
	})
	if err != nil {
		return Instance{}, err
	}
	if s.changed != nil {
		s.changed(restored)
	}
	return restored, s.reconcileEffects(ctx, id)
}

func (s *Service) Archive(ctx context.Context, id string) error {
	s.reconcileMu.Lock()
	defer s.reconcileMu.Unlock()
	before, err := s.store.Get(ctx, id)
	if err != nil {
		return err
	}
	if err := MoveError(before.PauseReason, before.MovedToComputerID); err != nil {
		return err
	}
	sessionID := before.MainSessionID
	if sessionID == "" {
		if recovery, ok := s.starter.(ReconciliationSessions); ok {
			outcome, err := recovery.StartOutcome(ctx, before)
			if err != nil {
				return err
			}
			sessionID = outcome.SessionID
		}
	}
	if sessionID != "" {
		if err := s.starter.Stop(ctx, sessionID); err != nil {
			return err
		}
	}
	instance, err := s.store.Archive(ctx, id)
	if err != nil {
		return err
	}
	if before.ArchivedAt == nil {
		s.notifyLifecycle(ctx, hooks.HookAgentInstanceArchived, instance)
	}
	return s.reconcileEffects(ctx, id)
}
func (s *Service) List(ctx context.Context, q ListQuery) ([]Instance, error) {
	return s.store.List(ctx, q)
}

type AdoptRequest struct {
	CreateRequest
	SessionID string
}

func (s *Service) Adopt(ctx context.Context, req AdoptRequest) (Instance, error) {
	if !humanOperator(req.Actor) {
		return Instance{}, ErrForbidden
	}
	input, err := s.admission.ResolveAdopt(ctx, req)
	if err != nil {
		return Instance{}, err
	}
	instance, err := s.store.Adopt(ctx, input, req.SessionID, s.limit)
	if err == nil {
		s.notifyLifecycle(ctx, hooks.HookAgentInstanceAdopted, instance)
	}
	return instance, err
}

func WithClock(now func() time.Time) Option {
	return func(s *Service) {
		if now != nil {
			s.now = now
		}
	}
}

func WithInstanceChanged(changed func(Instance)) Option {
	return func(s *Service) { s.changed = changed }
}
