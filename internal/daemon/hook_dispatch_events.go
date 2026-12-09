package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	eventspkg "github.com/compozy/compozy/internal/events"
	hookspkg "github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/store"
)

type hookEventSummaryWriter interface {
	WriteEventSummary(context.Context, store.EventSummary) error
}

type globalHookDispatchEventEmitter struct {
	summaries         hookEventSummaryWriter
	profileForSession func(context.Context, string) (string, error)
}

var _ hookspkg.DispatchEventEmitter = globalHookDispatchEventEmitter{}

func (notifier *hooksNotifier) withGlobalHookDispatchEventEmitter[P any](
	ctx context.Context,
	payload P,
) context.Context {
	if ctx == nil || notifier == nil {
		return ctx
	}
	if hookspkg.DispatchEventEmitterFromContext(ctx) != nil {
		return ctx
	}
	if !supportsGlobalHookDispatchEvents(payload) {
		return ctx
	}

	summaries := notifier.hookEventSummaries()
	if summaries == nil {
		return ctx
	}
	var profileForSession func(context.Context, string) (string, error)
	if notifier.hasSessionProfileResolver() {
		profileForSession = notifier.sessionProfile
	}
	return hookspkg.WithDispatchEventEmitter(ctx, globalHookDispatchEventEmitter{
		summaries: summaries, profileForSession: profileForSession,
	})
}

func supportsGlobalHookDispatchEvents(payload any) bool {
	switch payload.(type) {
	case hookspkg.LoopExecutionEnqueuedPayload,
		hookspkg.LoopExecutionPreClaimPayload,
		hookspkg.LoopExecutionClaimedPayload,
		hookspkg.LoopExecutionLeaseExtendedPayload,
		hookspkg.LoopExecutionLeaseExpiredPayload,
		hookspkg.LoopExecutionLeaseRecoveredPayload,
		hookspkg.LoopExecutionReleasedPayload,
		hookspkg.LoopExecutionTerminalPayload:
		return true
	default:
		return false
	}
}

func globalHookDispatchCorrelation(payload any) hookspkg.DispatchCorrelation {
	switch typed := payload.(type) {
	case hookspkg.LoopExecutionEnqueuedPayload:
		return correlationFromLoopExecutionClaimContext(typed.LoopExecutionClaimContext, "")
	case hookspkg.LoopExecutionPreClaimPayload:
		return correlationFromLoopExecutionClaimContext(typed.LoopExecutionClaimContext, "")
	case hookspkg.LoopExecutionClaimedPayload:
		return correlationFromLoopExecutionClaimContext(typed.LoopExecutionClaimContext, "")
	case hookspkg.LoopExecutionLeaseExtendedPayload:
		return hookspkg.DispatchCorrelation{
			RunID: strings.TrimSpace(typed.ExecutionID),
		}
	case hookspkg.LoopExecutionLeaseExpiredPayload:
		return correlationFromLoopExecutionClaimContext(typed.LoopExecutionClaimContext, typed.Reason)
	case hookspkg.LoopExecutionLeaseRecoveredPayload:
		return correlationFromLoopExecutionClaimContext(typed.LoopExecutionClaimContext, typed.RecoveryReason)
	case hookspkg.LoopExecutionReleasedPayload:
		return correlationFromLoopExecutionClaimContext(typed.LoopExecutionClaimContext, typed.Reason)
	case hookspkg.LoopExecutionTerminalPayload:
		return hookspkg.DispatchCorrelation{
			RunID:     strings.TrimSpace(typed.ExecutionID),
			ActorKind: strings.TrimSpace(typed.ActorKind),
			ActorID:   strings.TrimSpace(typed.ActorID),
		}
	default:
		return hookspkg.CorrelationFromPayload(payload)
	}
}

func correlationFromLoopExecutionClaimContext(
	ctx hookspkg.LoopExecutionClaimContext,
	releaseReason string,
) hookspkg.DispatchCorrelation {
	return hookspkg.DispatchCorrelation{
		RunID:         strings.TrimSpace(ctx.ExecutionID),
		ActorKind:     strings.TrimSpace(ctx.ActorKind),
		ActorID:       strings.TrimSpace(ctx.ActorID),
		ReleaseReason: strings.TrimSpace(releaseReason),
	}
}

func (e globalHookDispatchEventEmitter) EmitHookDispatchEvent(
	ctx context.Context,
	payload any,
	hook hookspkg.RegisteredHook,
	phase hookspkg.DispatchPhase,
	outcome hookspkg.HookRunOutcome,
	err error,
	_ int,
	timestamp time.Time,
) {
	if e.summaries == nil {
		return
	}

	sessionCtx := hookspkg.SessionContextFromPayload(payload)
	correlation := globalHookDispatchCorrelation(payload)
	eventCorrelation := store.EventCorrelation{
		TaskID:               correlation.TaskID,
		RunID:                correlation.RunID,
		WorkflowID:           correlation.WorkflowID,
		CoordinatorSessionID: correlation.CoordinatorSessionID,
		HookEvent:            hook.Event.String(),
		HookName:             strings.TrimSpace(hook.Name),
		ActorKind:            correlation.ActorKind,
		ActorID:              correlation.ActorID,
		ReleaseReason:        correlation.ReleaseReason,
	}.Normalize()

	content, marshalErr := json.Marshal(globalHookDispatchContent{
		HookEvent: hook.Event.String(),
		HookName:  strings.TrimSpace(hook.Name),
		Phase:     string(phase),
		Outcome:   strings.TrimSpace(string(outcome)),
		Decision:  strings.TrimSpace(string(outcome)),
		Error:     hookDispatchErrorString(err),
	})
	if marshalErr != nil {
		return
	}

	if timestamp.IsZero() {
		timestamp = time.Now().UTC()
	}
	profileID := store.DefaultProfileID
	if sessionID := strings.TrimSpace(sessionCtx.SessionID); sessionID != "" && e.profileForSession != nil {
		resolved, resolveErr := e.profileForSession(ctx, sessionID)
		if resolveErr != nil || strings.TrimSpace(resolved) == "" {
			return
		}
		profileID = strings.TrimSpace(resolved)
	}

	if writeErr := e.summaries.WriteEventSummary(ctx, daemonEventSummary(store.EventSummary{
		ProfileID:        profileID,
		SessionID:        strings.TrimSpace(sessionCtx.SessionID),
		Type:             hookDispatchEventType(phase),
		AgentName:        strings.TrimSpace(sessionCtx.AgentName),
		EventCorrelation: eventCorrelation,
		Summary:          globalHookDispatchSummary(hook, phase, outcome),
		Timestamp:        timestamp.UTC(),
	}, content)); writeErr != nil {
		return
	}
}

func hookDispatchEventType(phase hookspkg.DispatchPhase) string {
	switch phase {
	case hookspkg.DispatchPhaseStart:
		return eventspkg.HookDispatchStart
	case hookspkg.DispatchPhaseComplete:
		return eventspkg.HookDispatchComplete
	default:
		return "hook.dispatch." + string(phase)
	}
}

type globalHookDispatchContent struct {
	HookEvent string `json:"hook_event"`
	HookName  string `json:"hook_name"`
	Phase     string `json:"phase"`
	Outcome   string `json:"outcome,omitempty"`
	Decision  string `json:"decision,omitempty"`
	Error     string `json:"error,omitempty"`
}

func globalHookDispatchSummary(
	hook hookspkg.RegisteredHook,
	phase hookspkg.DispatchPhase,
	outcome hookspkg.HookRunOutcome,
) string {
	if phase == hookspkg.DispatchPhaseComplete && strings.TrimSpace(string(outcome)) != "" {
		return fmt.Sprintf(
			"%s %s %s",
			hook.Event.String(),
			strings.TrimSpace(hook.Name),
			strings.TrimSpace(string(outcome)),
		)
	}
	return fmt.Sprintf("%s %s %s", hook.Event.String(), strings.TrimSpace(hook.Name), string(phase))
}

func hookDispatchErrorString(err error) string {
	if err == nil {
		return ""
	}
	return strings.TrimSpace(err.Error())
}
