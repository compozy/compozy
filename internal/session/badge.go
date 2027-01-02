package session

import (
	"strings"
	"time"

	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/store"
)

// Badge is the canonical user-facing session status token.
type Badge string

const (
	BadgeRunning         Badge = "running"
	BadgeIdle            Badge = "idle"
	BadgeUnhealthy       Badge = "unhealthy"
	BadgeHung            Badge = "hung"
	BadgeWaitingForAuth  Badge = "waiting-for-auth"
	BadgeWaitingForInput Badge = "waiting-for-input"
	BadgeDone            Badge = "done"
	BadgeStopped         Badge = "stopped"
	BadgeFailed          Badge = "failed"
	BadgeUnknown         Badge = "unknown"
	BadgeNeedsAttention  Badge = "needs-attention"
)

// BadgeInputs are the runtime-truth fields used to compute a session badge.
type BadgeInputs struct {
	Restart                  *RestartStatus
	SuppressRestartAttention bool
	BlockersAcknowledged     bool
	State                    State
	StopVerificationFailed   bool
	SupervisionAttention     bool
	HealthState              heartbeat.SessionHealthState
	Health                   heartbeat.SessionHealthStatus
	Failure                  *store.SessionFailure
	PendingAuth              bool
	PendingCredential        bool
	PendingClarify           bool
	ActivePrompt             bool
	Stalled                  bool
	Waiting                  bool
	// WaitingForQuota marks a provider quota wait, the only wait that outlives the stop of its session.
	WaitingForQuota bool
	// EndedEarly marks a settled turn that failed, or that stopped without delivering or open work.
	EndedEarly bool
	// ReturnedFromLater marks a stopped session the daemon brought back from Later.
	ReturnedFromLater bool
	// FailureSeen marks a stopped session's failure the operator marked as seen.
	FailureSeen         bool
	Unseen              bool
	IneligibilityReason string
}

// CanonicalBadge collapses runtime state, health, and failure classification into
// the stable badge vocabulary used by API, CLI, and web clients.
func CanonicalBadge(input BadgeInputs) Badge {
	if input.BlockersAcknowledged {
		input.PendingAuth = false
		input.PendingCredential = false
		input.PendingClarify = false
		input.StopVerificationFailed = false
	}
	if (input.StopVerificationFailed || input.SupervisionAttention) && input.State != StateStopped {
		return BadgeNeedsAttention
	}
	terminal := input.State == StateStopped ||
		(input.State == "" && input.HealthState == heartbeat.SessionHealthStateStopped)
	if terminal && terminalFailureKind(input.Failure) {
		return seenFailureBadge(input)
	}
	if terminal && input.WaitingForQuota {
		return stoppedBadge(input)
	}
	if badge := interruptionBadge(input); badge != "" {
		return badge
	}
	if badge, ok := pendingBlockerBadge(input); ok {
		return badge
	}
	if terminal {
		return stoppedBadge(input)
	}
	if input.Stalled {
		return BadgeHung
	}
	if badge, ok := degradedHealthBadge(input); ok {
		return badge
	}
	if runningBadgeInput(input) {
		return BadgeRunning
	}
	return settledBadge(input)
}

func pendingBlockerBadge(input BadgeInputs) (Badge, bool) {
	if input.PendingCredential || input.PendingAuth ||
		(!input.BlockersAcknowledged && failureKindIsAuth(input.Failure)) {
		return BadgeWaitingForAuth, true
	}
	if input.PendingClarify {
		return BadgeWaitingForInput, true
	}
	return "", false
}

func stoppedBadge(input BadgeInputs) Badge {
	switch {
	case input.ReturnedFromLater:
		return BadgeNeedsAttention
	case input.WaitingForQuota:
		return BadgeWaiting
	case input.Restart != nil:
		if input.Unseen {
			return BadgeDone
		}
		return BadgeIdle
	default:
		return BadgeStopped
	}
}

// An unseen failure takes precedence over a request that survived a crash.
func seenFailureBadge(input BadgeInputs) Badge {
	switch {
	case !input.FailureSeen:
		return BadgeFailed
	case input.PendingCredential:
		return BadgeWaitingForAuth
	case input.ReturnedFromLater:
		return BadgeNeedsAttention
	default:
		return BadgeStopped
	}
}

// settledBadge orders the badges of a session with no turn in flight: open work
// first, then a failed turn or an early stop that needs the operator, then unseen and seen results.
func settledBadge(input BadgeInputs) Badge {
	if idleEligibleBadgeInput(input) && input.Waiting {
		return BadgeWaiting
	}
	if input.State == StateActive && input.EndedEarly {
		return BadgeNeedsAttention
	}
	if idleEligibleBadgeInput(input) && input.Unseen {
		return BadgeDone
	}
	if idleEligibleBadgeInput(input) {
		return BadgeIdle
	}
	return BadgeUnknown
}

func degradedHealthBadge(input BadgeInputs) (Badge, bool) {
	if input.IneligibilityReason == string(heartbeat.SessionHealthReasonHung) ||
		input.Health == heartbeat.SessionHealthDead ||
		input.Health == heartbeat.SessionHealthStale {
		return BadgeHung, true
	}
	if input.IneligibilityReason == string(heartbeat.SessionHealthReasonUnhealthy) ||
		input.Health == heartbeat.SessionHealthDegraded {
		return BadgeUnhealthy, true
	}
	return BadgeUnknown, false
}

func terminalFailureKind(failure *store.SessionFailure) bool {
	if failure == nil {
		return false
	}
	kind := store.FailureKind(strings.TrimSpace(string(failure.Kind)))
	return kind != "" && kind != store.FailureCanceled
}

// BadgeForInfo computes a badge from the session manager/catalog snapshot.
func BadgeForInfo(info *Info) Badge {
	return badgeForInfo(info, false)
}

func badgeForInfo(info *Info, promptInFlight bool) Badge {
	if info == nil {
		return BadgeUnknown
	}
	if info.CatalogInstance != nil {
		if promptInFlight && catalogInstanceColumn(info) != BoardNeedsYou {
			return BadgeRunning
		}
		return catalogInstanceBadge(info)
	}
	return CanonicalBadge(BadgeInputs{
		Restart:                  restartForInfo(info),
		SuppressRestartAttention: info.ArchivedAt != nil || info.Later != nil,
		BlockersAcknowledged:     info.Acknowledged(),
		State:                    info.State,
		StopVerificationFailed:   info.StopVerificationFailed,
		SupervisionAttention:     unseenSupervision(info.Supervision),
		Failure:                  info.Failure,
		PendingCredential:        info.PendingCredentialCount > 0,
		PendingAuth: info.PendingPermission || info.PendingPermissionCount > 0 ||
			infoFailureNeedsAuth(info.Failure) || infoProviderAuthRecovery(info),
		PendingClarify:    info.PendingClarifyCount > 0,
		Stalled:           infoHasDetectedStall(info),
		Waiting:           waitingFromInfo(info),
		WaitingForQuota:   waitingForQuota(info),
		EndedEarly:        strings.TrimSpace(info.EndedEarlyTurnID) != "",
		ReturnedFromLater: info.LaterReturnedAt != nil,
		FailureSeen:       info.FailureSeenAt != nil,
		Unseen:            info.LastSettledRevision > info.LastSeenRevision,
		ActivePrompt: promptInFlight || info.Liveness != nil &&
			info.Liveness.Activity != nil &&
			strings.TrimSpace(info.Liveness.Activity.TurnID) != "",
	})
}

// AttachableForInfo computes whether a session snapshot is eligible for an
// explicit attach without consulting UI state or spawning a new runtime.
func AttachableForInfo(info *Info, now time.Time) bool {
	if info == nil || info.State != StateActive {
		return false
	}
	switch BadgeForInfo(info) {
	case BadgeHung, BadgeFailed, BadgeStopped, BadgeUnknown:
		return false
	}
	if info.Failure != nil && strings.TrimSpace(string(info.Failure.Kind)) != "" {
		return false
	}
	if infoHasDetectedStall(info) {
		return false
	}
	if strings.TrimSpace(info.AttachedTo) == "" || info.AttachExpiresAt == nil {
		return true
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	return !info.AttachExpiresAt.After(now.UTC())
}

func infoHasDetectedStall(info *Info) bool {
	return info != nil &&
		info.Liveness != nil &&
		strings.TrimSpace(info.Liveness.StallState) == store.SessionStallStateDetected
}

// BadgeForHealth computes a badge from an explicit health row, preserving
// session/failure precedence from the base session info when supplied.
func BadgeForHealth(info *Info, health heartbeat.SessionHealth) Badge {
	if info != nil && info.CatalogInstance != nil {
		return catalogInstanceBadge(info)
	}
	health = health.Normalize()
	state := State("")
	failure := (*store.SessionFailure)(nil)
	if info != nil {
		state = info.State
		failure = info.Failure
	}
	pendingPermission := info != nil && info.PendingPermission
	pendingPermissionCount := info != nil && info.PendingPermissionCount > 0
	pendingClarify := info != nil && info.PendingClarifyCount > 0
	unseen := info != nil && info.LastSettledRevision > info.LastSeenRevision
	return CanonicalBadge(BadgeInputs{
		Restart:                  restartForInfo(info),
		SuppressRestartAttention: suppressRestartAttention(info),
		BlockersAcknowledged:     info != nil && info.Acknowledged(),
		State:                    state,
		StopVerificationFailed:   info != nil && info.StopVerificationFailed,
		SupervisionAttention:     info != nil && unseenSupervision(info.Supervision),
		HealthState:              health.State,
		Health:                   health.Health,
		Failure:                  failure,
		PendingCredential:        info != nil && info.PendingCredentialCount > 0,
		PendingAuth: pendingPermission || pendingPermissionCount || infoFailureNeedsAuth(failure) ||
			infoProviderAuthRecovery(info),
		PendingClarify:      pendingClarify,
		ActivePrompt:        health.ActivePrompt,
		Unseen:              unseen,
		Waiting:             waitingFromInfo(info),
		WaitingForQuota:     waitingForQuota(info),
		EndedEarly:          info != nil && strings.TrimSpace(info.EndedEarlyTurnID) != "",
		ReturnedFromLater:   info != nil && info.LaterReturnedAt != nil,
		FailureSeen:         info != nil && info.FailureSeenAt != nil,
		IneligibilityReason: health.IneligibilityReason,
	})
}

func idleEligibleBadgeInput(input BadgeInputs) bool {
	return input.State == StateActive || input.HealthState == heartbeat.SessionHealthStateIdle ||
		input.HealthState == heartbeat.SessionHealthStateDetached
}

func failureKindIsAuth(failure *store.SessionFailure) bool {
	if failure == nil {
		return false
	}
	kind := store.FailureKind(strings.TrimSpace(string(failure.Kind)))
	return kind == store.FailureProviderAuth || kind == store.FailurePermission
}

func infoFailureNeedsAuth(failure *store.SessionFailure) bool {
	return failureKindIsAuth(failure)
}

func runningBadgeInput(input BadgeInputs) bool {
	return input.State == StateStarting || input.State == StateStopping || input.ActivePrompt ||
		input.HealthState == heartbeat.SessionHealthStatePrompting
}

func infoProviderAuthRecovery(info *Info) bool {
	return info != nil && info.State != StateStopped && info.RuntimeRecovery != nil &&
		info.RuntimeRecovery.Reason == store.SessionRuntimeRecoveryProviderAuth
}

func waitingForQuota(info *Info) bool {
	return info != nil && (info.QuotaWait.IsActiveWait() || info.QuotaWait == nil && info.catalogQuotaWait)
}

func interruptionBadge(input BadgeInputs) Badge {
	if input.Restart != nil && !input.WaitingForQuota {
		switch input.Restart.phase {
		case store.InterruptionAsking:
			if !input.SuppressRestartAttention && !input.BlockersAcknowledged {
				return BadgeWaitingForInput
			}
			return BadgeIdle
		case store.InterruptionUnchecked:
			return BadgeIdle
		}
		switch input.Restart.State {
		case RestartStateContinuing:
			return BadgeWaiting
		case RestartStateInterrupted:
			if !input.BlockersAcknowledged && !input.SuppressRestartAttention {
				return BadgeNeedsAttention
			}
			return BadgeIdle
		}
	}
	return ""
}

func suppressRestartAttention(info *Info) bool {
	return info != nil && (info.ArchivedAt != nil || info.Later != nil)
}
