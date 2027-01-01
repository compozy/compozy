package session

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/store"
)

// AttentionBlocker names a Needs you source that requires explicit acknowledgement.
type AttentionBlocker string

const (
	AttentionBlockerNone              AttentionBlocker = ""
	AttentionBlockerPendingPermission AttentionBlocker = "pending_permission"
	AttentionBlockerPendingClarify    AttentionBlocker = "pending_clarify"
	AttentionBlockerPendingCredential AttentionBlocker = "pending_credential"
	AttentionBlockerProviderAuth      AttentionBlocker = "provider_auth"
	AttentionBlockerStopUnverified    AttentionBlocker = "stop_unverified"
	AttentionBlockerSupervision       AttentionBlocker = "supervision"
)

var (
	// ErrAttentionRequiresAction rejects marking as seen a session that still waits on the operator.
	ErrAttentionRequiresAction = errors.New("session: attention requires action")
	// ErrAttentionChanged rejects marking as seen after a newer occurrence replaced the one checked.
	ErrAttentionChanged = errors.New("session: attention changed before it was marked as seen")
	// ErrAttentionSeenUnavailable reports a manager without the canonical attention store.
	ErrAttentionSeenUnavailable = errors.New("session: attention store is unavailable")
)

// AttentionRequiresActionError names the source that keeps a session in Needs you.
type AttentionRequiresActionError struct {
	SessionID string
	Blocker   AttentionBlocker
}

func (e *AttentionRequiresActionError) Error() string {
	return fmt.Sprintf("session %s needs you to %s before it can be marked as seen", e.SessionID, e.Blocker.action())
}

func (e *AttentionRequiresActionError) Unwrap() error { return ErrAttentionRequiresAction }

func (blocker AttentionBlocker) action() string {
	switch blocker {
	case AttentionBlockerPendingPermission:
		return "answer its permission request"
	case AttentionBlockerPendingClarify:
		return "answer its question"
	case AttentionBlockerPendingCredential:
		return "resolve its credential request"
	case AttentionBlockerProviderAuth:
		return "sign in to its provider"
	case AttentionBlockerStopUnverified:
		return "stop its agent process"
	case AttentionBlockerSupervision:
		return "resolve the work signal it cannot check"
	default:
		return "act on it"
	}
}

// AttentionBlockerForInfo returns the source that keeps a Needs you session from
// being marked as seen, following CanonicalBadge precedence. A turn that ended
// early, a return from Later, and a stopped session's failure are dismissible.
func AttentionBlockerForInfo(info *Info) AttentionBlocker {
	if info == nil {
		return AttentionBlockerNone
	}
	if info.State != StateStopped && unseenSupervision(info.Supervision) {
		return AttentionBlockerSupervision
	}
	if blocker := instanceAttentionBlocker(info.CatalogInstance); blocker != AttentionBlockerNone {
		return blocker
	}
	return sessionAttentionBlocker(info)
}

func instanceAttentionBlocker(main *store.SessionInstanceSignal) AttentionBlocker {
	if main != nil && main.Column == store.SessionBoardNeedsYou {
		switch main.InteractionKind {
		case store.PendingInteractionKindPermission:
			return AttentionBlockerPendingPermission
		case store.PendingInteractionKindClarify:
			return AttentionBlockerPendingClarify
		case "credential":
			return AttentionBlockerPendingCredential
		}
	}
	return AttentionBlockerNone
}

func sessionAttentionBlocker(info *Info) AttentionBlocker {
	if info.Acknowledged() {
		return AttentionBlockerNone
	}
	if info.State != StateStopped && info.StopVerificationFailed {
		return AttentionBlockerStopUnverified
	}
	stoppedFailure := info.State == StateStopped && terminalFailureKind(info.Failure)
	if stoppedFailure && info.FailureSeenAt != nil {
		// Only credentials can survive the failure as a separate actionable badge.
		if info.PendingCredentialCount > 0 {
			return AttentionBlockerPendingCredential
		}
		return AttentionBlockerNone
	}
	switch {
	case info.PendingPermission || info.PendingPermissionCount > 0:
		return AttentionBlockerPendingPermission
	case info.State != StateStopped && (infoFailureNeedsAuth(info.Failure) || infoProviderAuthRecovery(info)):
		return AttentionBlockerProviderAuth
	case info.PendingClarifyCount > 0:
		return AttentionBlockerPendingClarify
	case stoppedFailure:
		return AttentionBlockerNone
	case info.PendingCredentialCount > 0:
		return AttentionBlockerPendingCredential
	default:
		return AttentionBlockerNone
	}
}

// AttentionDismissible allows a mark without the explicit blocker option.
func AttentionDismissible(info *Info) bool {
	return info != nil && ClassForBadge(BadgeForInfo(info)) == AttentionNeedsYou &&
		AttentionBlockerForInfo(info) == AttentionBlockerNone
}

func unseenSupervision(s *SupervisionState) bool {
	return supervisionNeedsAttention(s) && !s.acknowledged
}

// AttentionAcknowledgeable indicates a blocker that the caller can explicitly acknowledge.
func AttentionAcknowledgeable(info *Info) bool {
	return AttentionBlockerForInfo(info) != AttentionBlockerNone &&
		ClassForBadge(BadgeForInfo(info)) == AttentionNeedsYou
}

func pendingBlocker(info *Info) bool {
	return info.PendingCredentialCount > 0 || info.PendingPermissionCount > 0 || info.PendingPermission ||
		info.PendingClarifyCount > 0 ||
		(info.State != StateStopped && (info.StopVerificationFailed || infoProviderAuthRecovery(info) ||
			infoFailureNeedsAuth(info.Failure)))
}

// AttentionAcknowledged reports an outstanding blocker whose current alert is silent.
func AttentionAcknowledged(info *Info) bool {
	if info == nil || AttentionBlockerForInfo(info) != AttentionBlockerNone {
		return false
	}
	return info.Acknowledged() &&
		(pendingBlocker(info) || info.Restart != nil && info.Restart.State == RestartStateInterrupted) ||
		(info.State != StateStopped && supervisionNeedsAttention(info.Supervision) && info.Supervision.acknowledged)
}

type AttentionSeenResult struct {
	Marked, Acknowledged bool
}

type AttentionSeenOptions struct {
	// CheckMain verifies aggregated instance blockers before any session write.
	CheckMain           func(*Info) error
	Result              *AttentionSeenResult
	AcknowledgeBlockers bool
	DryRun              bool
	Expected            *store.AttentionTarget
}

// MarkAttentionSeen clears the current Needs you or failed delegation occurrence
// for the operator. A session without an alert is returned unchanged. A session
// that waits on an answer, a sign-in, or a stop is refused with its blocker. The
// write is fenced on the checked occurrence, so a newer one is refused with
// ErrAttentionChanged instead of being cleared unseen. The next occurrence of any
// source raises Needs you again, and creators are not woken.
func (m *Manager) MarkAttentionSeen(ctx context.Context, sessionID string) (*Info, error) {
	return m.MarkAttentionSeenWithOptions(ctx, sessionID, AttentionSeenOptions{})
}

// MarkAttentionSeenWithOptions can preview or acknowledge the exact occurrence in a batch.
func (m *Manager) MarkAttentionSeenWithOptions(
	ctx context.Context,
	sessionID string,
	opts AttentionSeenOptions,
) (*Info, error) {
	if m == nil || m.attentionStore == nil {
		return nil, ErrAttentionSeenUnavailable
	}
	target := strings.TrimSpace(sessionID)
	read := m.Status
	if opts.DryRun || opts.Expected != nil {
		read = m.StoredStatus
	}
	before, err := read(ctx, target)
	if err != nil {
		return nil, err
	}
	// The canonical projection is the occurrence the decision and the write both fence on.
	observed, err := m.attentionStore.GetSessionAttention(ctx, target)
	if err != nil {
		return nil, fmt.Errorf("session: read %q attention: %w", target, err)
	}
	if err := opts.checkOccurrence(before, observed); err != nil {
		return nil, err
	}
	needsYou := ClassForBadge(BadgeForInfo(before)) == AttentionNeedsYou
	if !needsYou && !observed.DelegationFailureUnseen {
		return before, nil
	}
	blocker := AttentionBlockerForInfo(before)
	if needsYou && blocker != AttentionBlockerNone && !opts.AcknowledgeBlockers {
		return nil, &AttentionRequiresActionError{SessionID: target, Blocker: blocker}
	}
	fence := observed.Fence()
	fence.Owner = opts.Expected
	fence.AcknowledgeBlockers = needsYou && opts.acknowledgeOccurrence(before, blocker)
	if opts.Result != nil {
		opts.Result.Marked = true
		opts.Result.Acknowledged = fence.AcknowledgeBlockers
	}
	if opts.DryRun {
		return before, nil
	}
	return m.dismissAttention(ctx, before, fence, read)
}

func (opts AttentionSeenOptions) acknowledgeOccurrence(info *Info, blocker AttentionBlocker) bool {
	if info.Restart != nil && info.Restart.State == RestartStateInterrupted && blocker == AttentionBlockerNone {
		return true
	}
	return opts.AcknowledgeBlockers && (pendingBlocker(info) ||
		(info.State != StateStopped && unseenSupervision(info.Supervision)))
}

func (opts AttentionSeenOptions) checkOccurrence(before *Info, observed store.SessionAttention) error {
	if before.BlockerRevision != 0 && before.BlockerRevision != observed.BlockerRevision {
		return ErrAttentionChanged
	}
	if expected := opts.Expected; expected != nil &&
		(expected.ProfileID != before.ProfileID || expected.WorkspaceID != before.WorkspaceID ||
			expected.AttentionRevision != observed.AttentionRevision || expected.BlockerRevision != observed.BlockerRevision ||
			(before.Supervision != nil && before.Supervision.generation > expected.SupervisionCutoff)) {
		return ErrAttentionChanged
	}
	applyAttentionToInfo(before, observed)
	if opts.CheckMain != nil && before.InstanceID != "" {
		return opts.CheckMain(before)
	}
	return nil
}

func (m *Manager) dismissAttention(
	ctx context.Context,
	before *Info,
	fence store.SessionAttentionFence,
	read func(context.Context, string) (*Info, error),
) (*Info, error) {
	target := before.ID
	ackSupervision := before.State != StateStopped && unseenSupervision(before.Supervision)
	active, live := m.Get(target)
	if ackSupervision {
		if !live {
			return nil, ErrAttentionChanged
		}
		active.supervisionInspectMu.Lock()
		defer active.supervisionInspectMu.Unlock()
		current := active.Info()
		if !unseenSupervision(current.Supervision) ||
			before.Supervision.generation != current.Supervision.generation {
			return nil, ErrAttentionChanged
		}
	}
	unlock, err := m.lockAttentionCommit(ctx, target)
	if err != nil {
		return nil, err
	}
	defer unlock()
	commit, err := m.commitAttentionLocked(target, func() (store.SessionAttentionCommit, error) {
		return m.attentionStore.DismissSessionAttention(ctx, target, fence, m.now().UTC())
	})
	if errors.Is(err, store.ErrSessionAttentionChanged) {
		return nil, fmt.Errorf("%w: %s", ErrAttentionChanged, target)
	}
	if err != nil {
		return nil, fmt.Errorf("session: mark %q attention seen: %w", target, err)
	}
	if ackSupervision {
		active.mu.Lock()
		active.supervisionState = CloneSupervisionState(active.supervisionState)
		active.supervisionState.acknowledged = true
		active.mu.Unlock()
	}
	return m.publishAttentionDismissal(ctx, before, fence, commit, read)
}

// The caller holds the attention commit token until the final snapshot and publication.
func (m *Manager) publishAttentionDismissal(
	ctx context.Context,
	before *Info,
	fence store.SessionAttentionFence,
	commit store.SessionAttentionCommit,
	read func(context.Context, string) (*Info, error),
) (*Info, error) {
	target := before.ID
	if commit.Outcome != store.SessionAttentionOutcomeUnchanged {
		m.attentionCommitMu.Lock()
		if m.attentionPublished == nil {
			m.attentionPublished = make(map[string]store.SessionAttention)
		}
		if previous, published := m.attentionPublished[target]; published {
			if !fence.AcknowledgeBlockers {
				applyAttentionToInfo(before, previous)
			}
		} else {
			// Reserve before the final snapshot so removal can invalidate the baseline.
			m.attentionPublished[target] = commit.Before
		}
		m.attentionCommitMu.Unlock()
	}
	after, statusErr := read(ctx, target)
	if statusErr != nil {
		// A response read failure must not discard an already committed clearing edge.
		after = new(*before)
		if before.State != StateStopped && unseenSupervision(before.Supervision) {
			after.Supervision = CloneSupervisionState(before.Supervision)
			after.Supervision.acknowledged = true
		}
		applyAttentionToInfo(after, commit.After)
		after.LaterReturnedAt = cloneTimePointer(commit.After.LaterReturnedAt)
	}
	if commit.Outcome != store.SessionAttentionOutcomeUnchanged {
		// Captured snapshots preserve Later's origin without another fallible read or a creator wake.
		m.publishAttentionEdge(ctx, before, after, commit.Before.DelegationFailureUnseen)
		m.sessionLogger(nil).InfoContext(ctx, "session.attention.seen", "session_id", target,
			"from", BadgeForInfo(before), "to", BadgeForInfo(after))
	}
	if statusErr != nil {
		return nil, statusErr
	}
	return after, nil
}
