package session

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/admission"
	"github.com/compozy/compozy/internal/store"
)

type subagentSnapshot struct {
	Held       bool
	Info       *Info
	TurnID     string
	Active     bool
	Delivering bool
	Queued     int
	UserSteer  bool
	CanSteer   bool
}

type subagentRuntime interface {
	Snapshot(context.Context, string) (subagentSnapshot, error)
	Resolve(context.Context, *Info, SubagentTarget) (SubagentTarget, error)
	PermissionLimit(context.Context, *Info, SubagentTarget) (SubagentPermissionLimit, error)
	Capabilities(context.Context, *Info) ([]SubagentAgentOption, []SubagentProviderOption, error)
	Spawn(context.Context, *SpawnOpts) (string, error)
	// Admit sends the first prompt. resume revives a stopped child (recovery
	// only); delegation never resumes one, since only a cancel can stop it.
	Admit(ctx context.Context, row *store.SessionSubagent, text string, resume bool) error
	HasAdmission(context.Context, *store.SessionSubagent) (bool, error)
	ResumeChild(context.Context, *store.SessionSubagent) error
	Stop(context.Context, string) error
	// DeleteSession permanently removes a child session and its persisted history.
	// A session that is already gone is reported as success.
	DeleteSession(context.Context, string) error
	// DeleteLinkedChild also commits the roster removal when the child still exists.
	DeleteLinkedChild(context.Context, subagentChildDelete) (bool, error)
	// TerminationBudget covers every phase of the cooperative stop ladder, so a
	// caller that bounds a stop never fires its deadline before forced termination.
	TerminationBudget() time.Duration
	Result(context.Context, string) (subagentTurnResult, error)
	QueueWake(context.Context, store.SessionSubagentWake, []store.SessionSubagent) (string, error)
	CancelWake(context.Context, store.SessionSubagentWake) error
	WakeInput(context.Context, store.SessionSubagentWake) (store.SessionInputQueueEntry, error)
	WakeTurnCompleted(ctx context.Context, parent, turn string) (bool, error)
	Steer(context.Context, string, string, string, string) (acp.SteerResult, error)
	PublishParent(context.Context, string)
	SettleParent(context.Context, string) error
	// NativeTurnEvents returns at most limit committed events of the given
	// types from one parent turn after the sequence cursor, in sequence order.
	NativeTurnEvents(
		ctx context.Context, parentID, turnID string, types []string, afterSequence int64, limit int,
	) ([]store.SessionEvent, error)
}

// subagentTurnResult is what the child's settling turn left behind: its last
// assistant answer and, when the turn ended in an error, that error's text.
type subagentTurnResult struct {
	Completed bool
	Text      string
	Error     string
}

// SubagentSettledDispatcher observes the one successful terminal transition.
type SubagentSettledDispatcher interface {
	DispatchSubagentSettled(context.Context, *store.SessionSubagent) error
}

type SubagentOption func(*subagentService)

func WithSubagentResultLimit(get func(context.Context, string) (int, error)) SubagentOption {
	return func(s *subagentService) {
		if get != nil {
			s.resultLimit = get
		}
	}
}

func WithSubagentSettledDispatcher(d SubagentSettledDispatcher) SubagentOption {
	return func(s *subagentService) { s.settled = d }
}

// WithSubagentRecoveryRetryDelay overrides the recovery delay; nonpositive values retain the default.
func WithSubagentRecoveryRetryDelay(delay time.Duration) SubagentOption {
	return func(s *subagentService) {
		if delay > 0 {
			s.recoveryRetryDelay = delay
		}
	}
}

// subagentParentLock serializes the writes that settle one parent's subagent
// rows. It is a token channel rather than a mutex so a waiter can honor its
// caller's cancellation instead of blocking until the current holder is done.
type subagentParentLock struct {
	token chan struct{}
	refs  int
}

func newSubagentParentLock() *subagentParentLock {
	lock := &subagentParentLock{token: make(chan struct{}, 1)}
	lock.token <- struct{}{}
	return lock
}

// LockContext takes the lock, honoring the caller's cancellation while it waits.
func (l *subagentParentLock) LockContext(ctx context.Context) error {
	if ctx == nil {
		return errors.New("session: subagent lock context is required")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-l.token:
		if err := ctx.Err(); err != nil {
			l.token <- struct{}{}
			return err
		}
		return nil
	}
}

// Unlock releases the lock.
func (l *subagentParentLock) Unlock() {
	l.token <- struct{}{}
}

type subagentFlight struct {
	done chan struct{}
	err  error
}

type subagentService struct {
	worktrees          SubagentWorktrees
	caseLine           func(context.Context, *store.SessionSubagent) string
	store              store.SubagentStore
	runtime            subagentRuntime
	workAdmission      admission.Checker
	ctx                context.Context
	now                func() time.Time
	newID              IDGenerator
	launch             func(func())
	logger             *slog.Logger
	resultLimit        func(context.Context, string) (int, error)
	recoveryRetryDelay time.Duration
	settled            SubagentSettledDispatcher
	mu                 sync.Mutex
	parents            map[string]*subagentParentLock
	flights            map[string]*subagentFlight
	subscribers        map[string]map[*subagentSubscription]struct{}
	progress           map[string]*subagentProgress
	nativeMisses       map[string]bool
	nativeKnown        map[string]map[string]nativeCall
	nativeQueued       map[string]map[string][]NativeSubagentEvent
	steerTurns         map[string]string
	wakeRetries        map[string]bool
	// wakeFailures counts the consecutive failed deliveries of a parent.
	wakeFailures map[string]int
	// awaitingFacts holds canceled isolated rows whose subagent.settled hook waits for the final Git and PR
	// snapshot, which is observed outside the parent lock once the child stops.
	awaitingFacts sync.Map
	// deletingChildren holds child sessions whose deletion owns their settlement, so the
	// OnChildSettled callback that a delete triggers never finalizes or hooks the row it removes.
	deletingChildrenMu sync.Mutex
	deletingChildren   map[string]int
	deletingDeliveries map[string]int
}

var _ SubagentService = (*subagentService)(nil)
var _ SubagentUpdateSubscriber = (*subagentService)(nil)

func NewSubagentService(db store.SubagentStore, manager *Manager, opts ...SubagentOption) (SubagentService, error) {
	if db == nil || manager == nil {
		return nil, errors.New("session: subagent store and manager are required")
	}
	s := &subagentService{
		store: db, runtime: managerSubagentRuntime{manager}, ctx: manager.fallbackLifecycleContext(),
		workAdmission: manager.workAdmission,
		now:           manager.now, newID: newULIDGenerator("wake"), launch: manager.startTrackedPromptTask,
		logger: manager.logger, resultLimit: func(context.Context, string) (int, error) { return 60000, nil },
		recoveryRetryDelay: defaultSubagentRecoveryRetryDelay,
		parents:            make(map[string]*subagentParentLock), flights: make(map[string]*subagentFlight),
		subscribers: make(map[string]map[*subagentSubscription]struct{}), progress: make(map[string]*subagentProgress),
	}
	if s.logger == nil {
		s.logger = slog.Default()
	}
	for _, opt := range opts {
		opt(s)
	}
	return s, nil
}

func (m *Manager) SetSubagentService(s SubagentService) { m.mu.Lock(); m.subagents = s; m.mu.Unlock() }
func (m *Manager) subagentService() SubagentService {
	if m == nil {
		return nil
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.subagents
}

func (s *subagentService) lock(parent string) func() {
	unlock, err := s.lockContext(context.Background(), parent)
	if err != nil {
		// A background context never cancels, so the acquisition cannot fail.
		return func() {}
	}
	return unlock
}

// lockContext takes the per-parent finalization lock, honoring the caller's
// cancellation while it waits. A caller that gives up releases its reference so
// the lock map does not keep a parent alive.
func (s *subagentService) lockContext(ctx context.Context, parent string) (func(), error) {
	if ctx == nil {
		return nil, errors.New("session: subagent lock context is required")
	}
	s.mu.Lock()
	lock := s.parents[parent]
	if lock == nil {
		lock = newSubagentParentLock()
		s.parents[parent] = lock
	}
	lock.refs++
	s.mu.Unlock()
	if err := lock.LockContext(ctx); err != nil {
		s.releaseSubagentParentRef(parent, lock)
		return nil, err
	}
	return func() {
		lock.Unlock()
		s.releaseSubagentParentRef(parent, lock)
	}, nil
}

// releaseSubagentParentRef drops one reference to a parent's lock and forgets the
// lock once no caller holds or awaits it.
func (s *subagentService) releaseSubagentParentRef(parent string, lock *subagentParentLock) {
	s.mu.Lock()
	defer s.mu.Unlock()
	lock.refs--
	if lock.refs == 0 && s.parents[parent] == lock {
		delete(s.parents, parent)
	}
}

func (s *subagentService) caller(ctx context.Context, caller SubagentCaller) (subagentSnapshot, error) {
	snap, err := s.runtime.Snapshot(ctx, caller.SessionID)
	if err != nil {
		return subagentSnapshot{}, err
	}
	if snap.Info == nil || snap.Info.WorkspaceID != caller.WorkspaceID || !snap.Active ||
		snap.Info.State != StateActive ||
		snap.TurnID != caller.TurnID ||
		caller.TurnID == "" {
		return subagentSnapshot{}, ErrSubagentParentNotActive
	}
	return snap, nil
}

// callerSession checks that an agent caller's session exists in its workspace.
func (s *subagentService) callerSession(ctx context.Context, caller SubagentCaller) error {
	snap, err := s.runtime.Snapshot(ctx, caller.SessionID)
	if err != nil {
		return err
	}
	if snap.Info == nil || snap.Info.WorkspaceID != caller.WorkspaceID {
		return ErrSubagentNotFound
	}
	return nil
}

func (s *subagentService) Capabilities(ctx context.Context, caller SubagentCaller) (SubagentCapabilities, error) {
	snap, err := s.caller(ctx, caller)
	if err != nil {
		return SubagentCapabilities{}, err
	}
	agents, providers, err := s.runtime.Capabilities(ctx, snap.Info)
	if err != nil {
		return SubagentCapabilities{}, err
	}
	summaries, err := s.store.Summaries(ctx, []string{caller.SessionID})
	if err != nil {
		return SubagentCapabilities{}, err
	}
	depth, err := s.depth(ctx, caller.SessionID)
	if err != nil {
		return SubagentCapabilities{}, err
	}
	return SubagentCapabilities{
		ParentSessionID: caller.SessionID,
		Inherited:       subagentInherited(snap.Info),
		PermissionMode:  permissionMode(snap.Info),
		Depth:           depth,
		Live:            summaries[caller.SessionID].Live,
		Agents:          agents,
		Providers:       providers,
	}, nil
}

func (s *subagentService) depth(ctx context.Context, parent string) (int, error) {
	row, err := s.store.GetSubagentByChild(ctx, parent)
	if errors.Is(err, store.ErrSubagentNotFound) {
		return 0, nil
	}
	return row.Depth, err
}

func (s *subagentService) Get(ctx context.Context, workspace, id string) (Subagent, error) {
	row, err := s.store.GetSubagent(ctx, workspace, id)
	if errors.Is(err, store.ErrSubagentNotFound) {
		return Subagent{}, ErrSubagentNotFound
	}
	if err != nil {
		return Subagent{}, err
	}
	result := presentSubagent(&row)
	if row.ChildSessionID == nil || store.IsSubagentStatusTerminal(row.Status) {
		result.SubagentChildFields, err = s.readSubagentChildFields(ctx, &row)
		if err != nil {
			return Subagent{}, err
		}
	} else {
		snapshot, readErr := s.runtime.Snapshot(ctx, *row.ChildSessionID)
		if readErr != nil && !errors.Is(readErr, ErrSessionNotFound) {
			return Subagent{}, readErr
		}
		result.SubagentChildFields = subagentChildFields(&row, snapshot.Info)
		if snapshot.Held {
			result.Delivery = "held"
		}
	}
	return result, nil
}
func (s *subagentService) List(ctx context.Context, q store.SubagentListQuery) (store.SubagentPage, error) {
	page, err := s.store.ListSubagents(ctx, q)
	if err != nil {
		return page, err
	}
	err = s.enrichSubagentPageAttention(ctx, &page)
	return page, err
}

func (s *subagentService) enrichSubagentPageAttention(ctx context.Context, page *store.SubagentPage) error {
	reader, ok := s.runtime.(interface {
		subagentChildInfos(context.Context, []string) (map[string]*Info, error)
	})
	if !ok {
		return nil
	}
	ids := make([]string, 0, len(page.Items))
	for i := range page.Items {
		row := &page.Items[i]
		if row.Origin == store.SubagentOriginDelegated && row.ChildSessionID != nil {
			ids = append(ids, *row.ChildSessionID)
		}
	}
	infos, err := reader.subagentChildInfos(ctx, ids)
	if err != nil {
		return err
	}
	if page.ChildFields == nil {
		page.ChildFields = make(map[string]store.SubagentChildFields)
	}
	for i := range page.Items {
		row := &page.Items[i]
		if row.ChildSessionID != nil {
			snapshot := subagentChildFields(row, infos[*row.ChildSessionID])
			fields := page.ChildFields[row.ID]
			fields.AttentionDismissible = snapshot.AttentionDismissible
			fields.AttentionAcknowledged = snapshot.AttentionAcknowledged
			fields.AttentionAcknowledgeable = snapshot.AttentionAcknowledgeable
			fields.FailureSeen = snapshot.FailureSeen
			page.ChildFields[row.ID] = fields
		}
	}
	return nil
}

func (s *subagentService) Summaries(ctx context.Context, ids []string) (map[string]store.SubagentSummary, error) {
	if reader, ok := s.store.(interface {
		VisibleSubagentSummaries(context.Context, []string) (map[string]store.SubagentSummary, error)
	}); ok {
		return reader.VisibleSubagentSummaries(ctx, ids)
	}
	return s.store.Summaries(ctx, ids)
}

func (s *subagentService) logError(ctx context.Context, operation string, err error) {
	if err != nil {
		s.logger.ErrorContext(ctx, "subagent."+operation, "error", err)
	}
}
