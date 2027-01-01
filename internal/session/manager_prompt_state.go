package session

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
)

type promptTurnDispatchState struct {
	checkpoint           *turnCheckpoint
	reportMessageIDs     []string
	reportBlock          string
	restartNotesAttached bool
	restartNoteBlock     string
	session              *Session
	turnID               string
	runID                string
	loopRunID            string
	generation           int64
	turnSource           TurnSource
	inputClass           string
	userMessage          string
	messageSeq           int
	turnEnded            bool
	// stopReason is the provider stop reason of the turn's terminal done event.
	stopReason acp.PromptStopReason
	// failed records that the turn's terminal event was an error.
	failed                bool
	quotaWait             *store.SessionInputQuotaWait
	quotaInput            *quotaTurnInputSnapshot
	quotaRefusal          *quotaRefusalPlan
	quotaWaitEntered      bool
	quotaWaitExhausted    bool
	quotaProgressObserved bool
	// providerWorkReceived records work output on arrival, also when a stopped session discards the event.
	providerWorkReceived bool
	openMessage          *promptMessageDispatchState
	managed              *managedInputExecution
	recovery             *promptRecoveryState
	costBaselines        map[string]float64
	turnTrace            *promptTurnTrace
	// detachExternalSink, when set, releases an adapter-owned external-turn ACP
	// sink during pump finalization BEFORE the session turn slot is cleared and
	// queued input is admitted. It is idempotent; the post-pump finish call is
	// only a backstop (#2220).
	detachExternalSink func()
	// abandonEventSink releases the ACP ingest forwarder once the pump has
	// stopped consuming the event stream, for both ordinary and external turns.
	// It only frees a goroutine blocked on a full channel; normal completion has
	// already drained the terminal event by the time the pump exits.
	abandonEventSink func()
	// releaseProviderProxyActive decrements active routed-turn tracking on exit.
	releaseProviderProxyActive func()
}

type promptRecoveryState struct {
	authReady       chan struct{}
	executionCtx    context.Context
	request         acp.PromptRequest
	originalMessage string
	budgets         map[store.SessionRuntimeRecoveryReason]*promptRecoveryBudget
	// workObserved records that the provider already produced output or tool work this turn.
	workObserved bool
}

// promptRecoveryBudget tracks one failure class so each keeps its own bounded schedule.
type promptRecoveryBudget struct {
	attempts          int
	startedAt         time.Time
	expiresAt         time.Time
	exhaustedRecorded bool
}

func (r *promptRecoveryState) budget(reason store.SessionRuntimeRecoveryReason) *promptRecoveryBudget {
	if r.budgets == nil {
		r.budgets = make(map[store.SessionRuntimeRecoveryReason]*promptRecoveryBudget, 2)
	}
	budget := r.budgets[reason]
	if budget == nil {
		budget = &promptRecoveryBudget{}
		r.budgets[reason] = budget
	}
	return budget
}

func (r *promptRecoveryState) observeDelivered(eventType string) {
	if r != nil && isProviderWorkEvent(eventType) {
		r.workObserved = true
	}
}

func isProviderWorkEvent(eventType string) bool {
	switch eventType {
	case acp.EventTypeAgentMessage, acp.EventTypeThought, acp.EventTypePlan, acp.EventTypeToolCall,
		acp.EventTypeToolResult, acp.EventTypePermission, acp.EventTypeClarify:
		return true
	default:
		return false
	}
}

// didProviderWork reports whether the provider started to work on the message of this turn.
func (s *promptTurnDispatchState) didProviderWork() bool {
	return s != nil && (s.quotaProgressObserved || s.providerWorkReceived ||
		(s.recovery != nil && s.recovery.workObserved))
}

type promptMessageDispatchState struct {
	id      string
	role    string
	text    strings.Builder
	lastRaw json.RawMessage
}

// clearPromptState releases matching turn ownership without erasing a newer turn or runtime capabilities.
func clearPromptState(session *Session, turnID string) bool {
	if session == nil {
		return false
	}
	session.mu.Lock()
	defer session.mu.Unlock()
	wasPrompting := session.isPromptingLocked()
	released := session.clearPromptStateLocked(turnID)
	if released {
		session.publishPromptOwnershipEdgeLocked(wasPrompting)
	}
	return released
}

func (session *Session) clearPromptStateLocked(turnID string) bool {
	// A late completion must not clear a newer prompt's ownership or draft metadata.
	if turnID != "" && session.currentTurnID != turnID {
		return false
	}
	if session.currentPromptCancelTurn == turnID {
		session.currentPromptCancelTurn = ""
	}
	if session.currentTurnID != "" {
		session.lastReleasedTurnID = session.currentTurnID
	}
	session.currentTurnID = ""
	session.repeat.reset("")
	session.creatorSteerTurnID = ""
	session.creatorSteerInputs = nil
	session.currentPromptRecovery = nil
	session.openToolCalls = nil
	session.routedCalls = routedCallIdentities{}
	session.hasBoundarySteer = false
	session.currentTurnSource = ""
	session.currentPromptMessage = ""
	session.currentPromptDelivery = PromptDeliveryNormal
	session.currentPromptMeta = acp.PromptMeta{}
	session.currentTurnHop.clear()
	session.currentSkillInvocations = nil
	session.currentPromptCancel = nil
	session.promptCancelRequested = false
	if session.currentPromptDone != nil {
		close(session.currentPromptDone)
		session.currentPromptDone = nil
	}
	return true
}

// initPromptTurnReport seeds recovery and the message IDs a turn reports, including batched inputs.
func initPromptTurnReport(turnState *promptTurnDispatchState, messageID string, dispatchInput preparedPromptInput) {
	turnState.recovery = &promptRecoveryState{originalMessage: dispatchInput.message}
	turnState.reportMessageIDs = []string{messageID}
	for i := range dispatchInput.batched {
		turnState.reportMessageIDs = append(turnState.reportMessageIDs, dispatchInput.batched[i].request.messageID)
	}
}
