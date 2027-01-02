package session

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/sessiondb"
)

// CheckpointResumeFilter applies to one boot. A zero value permits all sessions.
type CheckpointResumeFilter struct {
	roots       map[string]bool
	sessions    map[string]bool
	moved       map[string]bool // Sealed copies. They continue on another computer, never here.
	lookup      func(context.Context, string) (string, error)
	settled     func(string) bool // Nil examines every session for an interruption.
	delegated   *restartJobs      // Collected before the resume pool starts.
	unrecovered *sync.Map         // Session IDs shared by the resume workers and the boot owner.
}

// NewCheckpointResumeFilter blocks the specified sessions while their recovery is pending.
func NewCheckpointResumeFilter(ids ...string) *CheckpointResumeFilter {
	f := &CheckpointResumeFilter{sessions: make(map[string]bool, len(ids)), unrecovered: new(sync.Map)}
	for _, id := range ids {
		f.sessions[id] = true
	}
	return f
}

// ResumePending distinguishes a stopped session that missed recovery from a terminal destination.
func (f CheckpointResumeFilter) ResumePending(id string) bool {
	if f.sessions[id] {
		return true
	}
	if f.unrecovered == nil {
		return false
	}
	_, pending := f.unrecovered.Load(id)
	return pending
}

func (f CheckpointResumeFilter) markUnrecovered(id string) {
	if f.unrecovered != nil {
		f.unrecovered.Store(id, true)
	}
}

// WithSettledRestarts skips the interruption reads of each session that settled proves to hold no
// interrupted turn that waits for recovery.
func (f CheckpointResumeFilter) WithSettledRestarts(settled func(sessionID string) bool) CheckpointResumeFilter {
	f.settled = settled
	return f
}

// restartSettled reports proof that the session has no interrupted turn to continue.
func (f CheckpointResumeFilter) restartSettled(id string) bool {
	return f.settled != nil && f.settled(id)
}

// withholdMove blocks only the session when a move refused the visit. The move journal owns that
// state, so it says nothing about the recovery of other sessions in the same checkout.
func (f *CheckpointResumeFilter) withholdMove(id string, err error) bool {
	_, moved := errors.AsType[*ErrSessionMoved](err)
	if !moved && !errors.Is(err, ErrSessionMoveInProgress) {
		return false
	}
	f.sessions[id] = true
	if moved {
		if f.moved == nil {
			f.moved = make(map[string]bool)
		}
		f.moved[id] = true
	}
	return true
}

// WithContext applies the same boot admission decision to delegated recovery and parent wakes.
func (f CheckpointResumeFilter) WithContext(ctx context.Context) context.Context {
	return context.WithValue(ctx, checkpointResumeFilterKey{}, f)
}

func (f *CheckpointResumeFilter) blockCheckout(root, sessionID string) {
	// Periodic garbage collection has no restart admission to filter.
	if f == nil {
		return
	}
	if !filepath.IsAbs(root) {
		// A damaged path must not silently admit its session.
		if f.sessions == nil {
			f.sessions = make(map[string]bool)
		}
		f.sessions[sessionID] = true
		return
	}
	if f.roots == nil {
		f.roots = make(map[string]bool)
	}
	f.roots[root] = true
}

func (f *CheckpointResumeFilter) blocks(ctx context.Context, id string) bool {
	if f.sessions[id] {
		return true
	}
	if len(f.roots) == 0 {
		return false
	}
	if f.lookup == nil {
		return true
	}
	root, err := f.lookup(ctx, id)
	if err != nil {
		// Only this session lacks proof of isolation.
		return true
	}
	return f.blocksRoot(root)
}

func (f *CheckpointResumeFilter) blocksRoot(root string) bool {
	for other := range f.roots {
		if CheckoutPathsOverlap(root, other) {
			return true
		}
	}
	return false
}

// A worker in another checkout can depend on a parent outside the restart plan.
func (m *Manager) restartAncestorBlocked(ctx context.Context, lineage *store.SessionLineage) bool {
	filter, ok := ctx.Value(checkpointResumeFilterKey{}).(CheckpointResumeFilter)
	if !ok || (len(filter.sessions) == 0 && len(filter.roots) == 0) {
		return false
	}
	seen := make(map[string]bool)
	for lineage != nil {
		id := strings.TrimSpace(lineage.ParentSessionID)
		if id == "" || seen[id] {
			break
		}
		if filter.blocks(ctx, id) {
			return true
		}
		seen[id] = true
		meta, err := m.readSessionMetaReadOnly(ctx, id)
		if err != nil {
			// An unreadable lineage cannot prove that the stop is permanent.
			return !errors.Is(err, ErrSessionNotFound)
		}
		lineage = meta.Lineage
	}
	return false
}

func (m *Manager) sessionCheckoutRoot(ctx context.Context, id string) (string, error) {
	meta, err := m.readSessionMetaReadOnly(ctx, id)
	if err != nil {
		return "", err
	}
	return checkoutPath(meta.CWDValue())
}

func knownRecoveryRoot(root string) bool {
	return filepath.IsAbs(root) && filepath.Clean(root) == root && !strings.ContainsRune(root, 0)
}

func (f *CheckpointResumeFilter) scopeDecodeFailure(err error) bool {
	partial, ok := errors.AsType[*store.CheckoutRecoveryDecodeError](err)
	if !ok || len(partial.Roots) == 0 {
		return false
	}
	for _, root := range partial.Roots {
		if !knownRecoveryRoot(root) {
			return false
		}
		f.blockCheckout(root, "")
	}
	return true
}

var (
	errCheckpointEnumeration = errors.New("session: checkpoint recovery could not enumerate all checkouts")
	errCheckpointWriterLive  = errors.New("session: checkpoint recovery waits for an unverified checkout writer")
)

// RecoverCheckpointRewinds returns nil if recovery cannot identify all affected checkouts.
// A partial recovery returns both its errors and the filter for the remaining boot work.
// rewindClear reports a session whose current files are proven to hold no pending rewind, so its
// database stays closed. It runs under the session's guards. Nil reads every database.
func (m *Manager) RecoverCheckpointRewinds(
	ctx context.Context, rewindClear func(sessionID string) bool,
) (*CheckpointResumeFilter, error) {
	blocked := NewCheckpointResumeFilter()
	blocked.lookup = m.sessionCheckoutRoot
	blocked.delegated = new(restartJobs)
	if m.checkpoints == nil {
		return blocked, nil
	}
	var rows []store.CheckoutRecovery
	var failures []error
	if repo := m.checkpoints.recovery; repo != nil {
		var err error
		rows, err = repo.PendingCheckoutRecoveries(ctx)
		if err != nil {
			if !blocked.scopeDecodeFailure(err) {
				return nil, err
			}
			failures = append(failures, err)
		}
		for i := range rows {
			if !knownRecoveryRoot(rows[i].CheckoutRoot) {
				return nil, ErrRewindRecoveryIncomplete
			}
		}
	}
	// A crash leaves the writers of interrupted turns open. An unverified writer only
	// withholds the restore recovery of its checkout. It does not hold other sessions there.
	writers := &CheckpointResumeFilter{lookup: m.sessionCheckoutRoot}
	if err := m.reconcileCheckoutWriters(ctx, writers); err != nil {
		if errors.Is(err, errCheckpointEnumeration) {
			return nil, errors.Join(err, errors.Join(failures...))
		}
		failures = append(failures, err)
	}
	for _, row := range rows {
		if row.Phase == checkoutRecoveryIncomplete || blocked.blocksRoot(row.CheckoutRoot) ||
			writers.blocksRoot(row.CheckoutRoot) {
			blocked.blockCheckout(row.CheckoutRoot, row.SessionID)
			continue
		}
		if err := m.reconcileCheckout(ctx, row); err != nil {
			blocked.blockCheckout(row.CheckoutRoot, row.SessionID)
			failures = append(failures, err)
		}
	}
	// Include cleanup attempts for pins released by this reconciliation.
	if err := m.retryRecoveryPins(ctx); err != nil {
		failures = append(failures, err)
	}
	err := m.visitCheckpointSessions(ctx, blocked, func(ctx context.Context, id string) error {
		if rewindClear != nil && rewindClear(id) {
			return nil
		}
		return m.recoverSessionRewind(ctx, id, writers)
	})
	if errors.Is(err, errCheckpointEnumeration) {
		return nil, errors.Join(err, errors.Join(failures...))
	}
	return blocked, errors.Join(err, errors.Join(failures...))
}

func (m *Manager) recoverSessionRewind(ctx context.Context, id string, writers *CheckpointResumeFilter) error {
	receipt, pending, err := queryPendingRewind(ctx, id, m.openBootRewindRecorder)
	if errors.Is(err, store.ErrSchemaBehind) {
		receipt, pending, err = m.pendingRewindBeforeUpgrade(ctx, id)
	}
	if err != nil || !pending {
		return err
	}
	if writers.blocks(ctx, id) {
		return errCheckpointWriterLive
	}
	_, err = m.reconcileRewindReceipt(ctx, id, receipt)
	return err
}

func (m *Manager) openBootRewindRecorder(ctx context.Context, id string) (EventReadCloser, func() error, error) {
	if m.queryStoreRuntime == nil {
		return m.openQueryRecorderOnce(ctx, id)
	}
	// The shared pool repairs transcript projections. A receipt read needs no projection
	// and must not leave an unchecked projection in that pool for subsequent user reads.
	return m.openQueryRecorderWith(ctx, id, func(
		ctx context.Context, owner store.SessionDBOwner, path string,
	) (EventReadCloser, error) {
		return sessiondb.OpenSessionDBReadOnly(ctx, owner, path)
	})
}

func (m *Manager) pendingRewindBeforeUpgrade(
	ctx context.Context, id string,
) (receipt store.ConversationRewindResult, found bool, retErr error) {
	// Resolve the owner again after the first handle closes. The move and conversation
	// guards still cover this session, and the guarded open verifies the file identity.
	target, err := m.resolveRecorderOpenTarget(ctx, id, true)
	if errors.Is(err, ErrSessionNotFound) {
		return receipt, false, nil
	}
	if err != nil {
		return receipt, false, err
	}
	if stored := target.stored; stored != nil {
		pending, err := sessiondb.NeedsRewindRecovery(ctx, stored.owner, stored.dbPath)
		if err != nil || !pending {
			return receipt, false, err
		}
	}
	return m.pendingRewind(ctx, id)
}

type checkpointResumeFilterKey struct{}

// restartFilter returns the boot filter of ctx. The zero value permits all sessions.
func restartFilter(ctx context.Context) CheckpointResumeFilter {
	filter, ok := ctx.Value(checkpointResumeFilterKey{}).(CheckpointResumeFilter)
	if !ok {
		return CheckpointResumeFilter{}
	}
	return filter
}

// RestartResumeBlocked checks the boot filter for delegated children and parent wakes.
func RestartResumeBlocked(ctx context.Context, id string) bool {
	filter := restartFilter(ctx)
	return filter.blocks(ctx, id)
}
