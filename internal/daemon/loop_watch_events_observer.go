package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	actorpkg "github.com/compozy/compozy/internal/actor"
	eventspkg "github.com/compozy/compozy/internal/events"
	hookspkg "github.com/compozy/compozy/internal/hooks"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/store"
)

const (
	loopWatchEventsMatchedEvent      = "loop.watch_events.matched"
	loopWatchEventsWakeEnqueuedEvent = "loop.watch_events.wake_enqueued"
	loopWatchEventsWakeErrorEvent    = "loop.watch_events.wake_error"

	loopWatchEventsObserverSessionID = "loop-watch-events-observer"
	loopWatchEventsObserverActorID   = "loop-watch-events-observer"
	loopWatchEventsDaemonAgentName   = "daemon"
	loopWatchEventsDoorbellReason    = "watch_events_doorbell"

	loopWatchEventsContentLoopNameField  = "loop_name"
	loopWatchEventsContentLoopRunIDField = daemonLoopRunIDKey
	// #nosec G101 -- event-summary field name, not credential material.
	loopWatchEventsContentIdempotencyField = "idempotency_key"
	loopWatchEventsContentWorkspaceIDField = daemonWorkspaceIDKey
	loopWatchEventsContentWakeRunIDField   = "wake_run_id"
	loopWatchEventsContentEventRunIDField  = "event_run_id"
	// #nosec G101 -- event-summary field name, not credential material.
	loopWatchEventsContentEventExecutionIDField = "event_execution_id"
	loopWatchEventsContentHookEventField        = daemonHookEventKey
	loopWatchEventsContentAddedField            = "added"
)

type loopWatchEventsStore interface {
	ListParkedWatchEventSubscriptions(
		context.Context,
		looppkg.ParkedWatchEventScanCursor,
		int,
	) ([]looppkg.ParkedWatchEventSubscription, error)
	ListParkedWatchEventSubscriptionsForLoopRun(
		context.Context,
		string,
	) ([]looppkg.ParkedWatchEventSubscription, error)
	EnqueueLoopCoordinatorWake(
		context.Context,
		string,
		string,
		actorpkg.Origin,
		time.Time,
	) (execution.Execution, bool, error)
	WriteEventSummary(context.Context, store.EventSummary) error
}

type loopWaitEventStore interface {
	ListParkedLoopWaitEventSubscriptions(context.Context) ([]looppkg.ParkedWatchEventSubscription, error)
	ListParkedLoopWaitEventSubscriptionsForLoopRun(
		context.Context,
		string,
	) ([]looppkg.ParkedWatchEventSubscription, error)
	ListParkedLoopEventWaitsPage(
		context.Context,
		int64,
		int,
	) ([]looppkg.ParkedWatchEventSubscription, int64, error)
	ResumeWait(context.Context, looppkg.WaitResumeMutation) (looppkg.WaitResumeResult, error)
}

type loopWatchEventsObserver struct {
	store    loopWatchEventsStore
	waits    parkedEventWaitMatcher
	backstop loopCoordinatorBackstopRunner
	actor    actorpkg.Context
	now      func() time.Time
	compiler watchEventsDoorbellMatcher

	mu        sync.RWMutex
	byKind    map[hookspkg.HookEvent][]looppkg.ParkedWatchEventSubscription
	byLoopRun map[string]map[hookspkg.HookEvent]struct{}

	waitPositions parkedEventWaitPositions
	waitScan      parkedEventWaitScan
}

var _ loopTerminalObserver = (*loopWatchEventsObserver)(nil)
var _ loopNodeTerminalObserver = (*loopWatchEventsObserver)(nil)
var _ automationRunWatchObserver = (*loopWatchEventsObserver)(nil)
var _ eventRecordWatchObserver = (*loopWatchEventsObserver)(nil)

func newLoopWatchEventsObserver(
	store loopWatchEventsStore,
	waits parkedEventWaitMatcher,
	backstop loopCoordinatorBackstopRunner,
	now func() time.Time,
) (*loopWatchEventsObserver, error) {
	if store == nil {
		return nil, fmt.Errorf("daemon: loop watch-events observer requires store")
	}
	if waits == nil {
		return nil, fmt.Errorf("daemon: loop watch-events observer requires an event wait matcher")
	}
	if backstop == nil {
		return nil, fmt.Errorf("daemon: loop watch-events observer requires coordinator backstop")
	}
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	actor, err := actorpkg.DeriveDaemonContext(loopWatchEventsObserverActorID, "loop.watch_events")
	if err != nil {
		return nil, fmt.Errorf("daemon: derive loop watch-events actor: %w", err)
	}
	compiler, err := newWatchEventsDoorbellCompiler()
	if err != nil {
		return nil, err
	}
	return &loopWatchEventsObserver{
		store:     store,
		waits:     waits,
		backstop:  backstop,
		actor:     actor,
		now:       now,
		compiler:  compiler,
		byKind:    map[hookspkg.HookEvent][]looppkg.ParkedWatchEventSubscription{},
		byLoopRun: map[string]map[hookspkg.HookEvent]struct{}{},
	}, nil
}

func (o *loopWatchEventsObserver) OnLoopTerminal(ctx context.Context, payload hookspkg.LoopTerminalPayload) error {
	err := o.matchAndWake(ctx, watchEventsLoopTerminalEvent(&payload, o.now))
	o.removeLoopRun(payload.LoopRunID)
	return err
}

func (o *loopWatchEventsObserver) OnLoopNodeTerminal(
	ctx context.Context,
	payload hookspkg.LoopNodeTerminalPayload,
) error {
	return o.matchAndWake(ctx, watchEventsLoopNodeTerminalEvent(&payload, o.now))
}

func (o *loopWatchEventsObserver) OnAutomationRunCompleted(
	ctx context.Context,
	payload hookspkg.AutomationRunCompletedPayload,
) error {
	return o.matchAndWake(ctx, watchEventsAutomationRunCompletedEvent(&payload, o.now))
}

func (o *loopWatchEventsObserver) OnAutomationRunFailed(
	ctx context.Context,
	payload hookspkg.AutomationRunFailedPayload,
) error {
	return o.matchAndWake(ctx, watchEventsAutomationRunFailedEvent(&payload, o.now))
}

func (o *loopWatchEventsObserver) OnEventPostRecord(
	ctx context.Context,
	payload hookspkg.EventPostRecordPayload,
) error {
	return o.matchAndWake(ctx, watchEventsEventPostRecordEvent(&payload, o.now))
}

func (o *loopWatchEventsObserver) matchAndWake(ctx context.Context, event looppkg.WatchEvent) error {
	subscriptions := o.subscriptionsForKind(hookspkg.HookEvent(strings.TrimSpace(event.Kind)))
	if len(subscriptions) == 0 {
		return nil
	}
	var errs []error
	for idx := range subscriptions {
		subscription := &subscriptions[idx]
		if !watchEventsScopeMayMatch(subscription, &event) ||
			!o.subscriptionMatchesEvent(subscription, &event) {
			continue
		}
		if subscription.Wait != nil {
			errs = append(errs, o.resumeParkedEventWait(ctx, subscription))
			continue
		}
		if err := o.writeObserverEvent(
			ctx,
			loopWatchEventsMatchedEvent,
			subscription,
			&event,
			"",
			false,
			nil,
		); err != nil {
			errs = append(errs, err)
		}
		wake, added, err := o.store.EnqueueLoopCoordinatorWake(
			ctx,
			subscription.LoopRunID,
			loopWatchEventsWakeKey(subscription.LoopRunID, subscription.NodeID),
			o.actor.Origin,
			o.now().UTC(),
		)
		if err := normalizeLoopWakeError(err); err != nil {
			if writeErr := o.writeObserverEvent(
				ctx,
				loopWatchEventsWakeErrorEvent,
				subscription,
				&event,
				"",
				false,
				err,
			); writeErr != nil {
				err = errors.Join(err, writeErr)
			}
			errs = append(errs, err)
			continue
		}
		if err := o.writeObserverEvent(
			ctx,
			loopWatchEventsWakeEnqueuedEvent,
			subscription,
			&event,
			wake.ID,
			added,
			nil,
		); err != nil {
			errs = append(errs, err)
		}
		if added {
			errs = append(errs, o.startLoopCoordinatorBackstop(ctx))
		}
	}
	return errors.Join(errs...)
}

func (o *loopWatchEventsObserver) resumeEventWait(
	ctx context.Context,
	subscription *looppkg.ParkedWatchEventSubscription,
	event *looppkg.WatchEvent,
) error {
	store, ok := o.store.(loopWaitEventStore)
	if !ok || subscription == nil || subscription.Wait == nil || event == nil {
		return errors.New("daemon: loop watch-events store must support event wait admission")
	}
	payload, err := json.Marshal(event.EventMap())
	if err != nil {
		return fmt.Errorf("daemon: marshal Loop event wait payload: %w", err)
	}
	result, err := store.ResumeWait(ctx, looppkg.WaitResumeMutation{
		WorkspaceID: looppkg.WorkspaceID(subscription.WorkspaceID),
		RunID:       looppkg.RunID(subscription.LoopRunID), Generation: subscription.Generation,
		NodeID: looppkg.NodeID(subscription.NodeID), ItemIndex: subscription.Wait.ItemIndex,
		Payload: payload, ClaimedByKind: loopEventIdentity,
		ClaimedByID:       fmt.Sprintf("%s:%d", strings.TrimSpace(event.Stream), event.Seq),
		AdmissionAttempts: subscription.Wait.AdmissionAttempts, RequestedAt: o.now().UTC(),
	})
	if errors.Is(err, looppkg.ErrTransitionConflict) || errors.Is(err, looppkg.ErrInvalidTransition) {
		return o.refreshLoopRun(ctx, subscription.LoopRunID)
	}
	if err != nil {
		return err
	}
	if err := o.refreshLoopRun(ctx, subscription.LoopRunID); err != nil {
		return err
	}
	if result.Won {
		return o.startLoopCoordinatorBackstop(ctx)
	}
	return nil
}

func (o *loopWatchEventsObserver) subscriptionMatchesEvent(
	subscription *looppkg.ParkedWatchEventSubscription,
	event *looppkg.WatchEvent,
) bool {
	if subscription == nil || event == nil {
		return false
	}
	// A hook event of the Loop and automation streams has no ledger sequence. For a wait it is only
	// the signal to read the ledger.
	cursor, found := subscription.Cursors[strings.TrimSpace(event.Stream)]
	if subscription.Wait != nil && found && event.Seq > 0 && event.Seq <= cursor {
		return false
	}
	for _, ref := range subscription.Subscriptions {
		if strings.TrimSpace(ref.Kind) != strings.TrimSpace(event.Kind) {
			continue
		}
		if o.compiler.Match(ref.Filter, subscription.Inputs, *event) {
			return true
		}
	}
	return false
}

func (o *loopWatchEventsObserver) writeObserverEvent(
	ctx context.Context,
	eventType string,
	subscription *looppkg.ParkedWatchEventSubscription,
	event *looppkg.WatchEvent,
	wakeExecutionID string,
	added bool,
	cause error,
) error {
	wakeKey := loopWatchEventsWakeKey(subscription.LoopRunID, subscription.NodeID)
	content, err := json.Marshal(map[string]any{
		loopWatchEventsContentLoopRunIDField:        strings.TrimSpace(subscription.LoopRunID),
		loopWatchEventsContentLoopNameField:         strings.TrimSpace(subscription.LoopName),
		watchEventsPayloadNodeIDKey:                 strings.TrimSpace(subscription.NodeID),
		loopWatchEventsContentWorkspaceIDField:      strings.TrimSpace(subscription.WorkspaceID),
		loopWatchEventsContentHookEventField:        strings.TrimSpace(event.Kind),
		loopWatchEventsContentEventExecutionIDField: strings.TrimSpace(event.ExecutionID),
		loopWatchEventsContentEventRunIDField:       strings.TrimSpace(event.RunID),
		loopWatchEventsContentWakeRunIDField:        strings.TrimSpace(wakeExecutionID),
		loopWatchEventsContentIdempotencyField:      wakeKey,
		loopWatchEventsContentAddedField:            added,
		watchEventsPayloadErrorKey:                  loopWatchEventsErrorString(cause),
	})
	if err != nil {
		return fmt.Errorf("daemon: marshal loop watch-events observer event: %w", err)
	}
	return o.store.WriteEventSummary(ctx, daemonEventSummary(store.EventSummary{
		ProfileID:            strings.TrimSpace(subscription.ProfileID),
		SessionID:            loopWatchEventsObserverSessionID,
		WorkspaceID:          strings.TrimSpace(subscription.WorkspaceID),
		Type:                 eventType,
		AgentName:            loopWatchEventsDaemonAgentName,
		Outcome:              loopWatchEventsOutcome(eventType),
		RunID:                firstNonEmptyWatchEventsValue(wakeExecutionID, event.ExecutionID, event.RunID),
		CoordinatorSessionID: strings.TrimSpace(event.SessionID),
		SchedulerReason:      loopWatchEventsDoorbellReason,
		HookEvent:            strings.TrimSpace(event.Kind),
		ActorKind:            string(actorpkg.KindDaemon),
		ActorID:              loopWatchEventsObserverActorID,
		Summary:              loopWatchEventsSummary(eventType, event, subscription),
		Timestamp:            o.now().UTC(),
	}, content))
}

func (o *loopWatchEventsObserver) startLoopCoordinatorBackstop(ctx context.Context) error {
	_, err := o.backstop.RunLoopCoordinatorBackstop(ctx, o.now().UTC(), o.actor)
	return err
}

func loopWatchEventsWakeKey(loopRunID string, nodeID string) string {
	return fmt.Sprintf(
		"loop.coordinator.watch_events.%s.%s",
		strings.TrimSpace(loopRunID),
		strings.TrimSpace(nodeID),
	)
}

// watchEventsScopeMayMatch admits an event only from the subscription's own scope. An empty
// workspace is the User scope of one profile, so User subscriptions also require the event's
// profile (USW BR-8); an event without a profile never reaches a User subscription.
func watchEventsScopeMayMatch(
	subscription *looppkg.ParkedWatchEventSubscription,
	event *looppkg.WatchEvent,
) bool {
	if subscription == nil || event == nil {
		return false
	}
	workspaceID := strings.TrimSpace(subscription.WorkspaceID)
	if workspaceID != strings.TrimSpace(event.WorkspaceID) {
		return false
	}
	if workspaceID != "" {
		return true
	}
	profileID := strings.TrimSpace(subscription.ProfileID)
	return profileID != "" && profileID == strings.TrimSpace(event.ProfileID)
}

func loopWatchEventsOutcome(eventType string) string {
	if eventType == loopWatchEventsWakeErrorEvent {
		return string(eventspkg.OutcomeFailure)
	}
	return string(eventspkg.OutcomeInfo)
}

func loopWatchEventsSummary(
	eventType string,
	event *looppkg.WatchEvent,
	subscription *looppkg.ParkedWatchEventSubscription,
) string {
	switch eventType {
	case loopWatchEventsMatchedEvent:
		return "watch-events matched " + strings.TrimSpace(
			event.Kind,
		) + " for " + strings.TrimSpace(
			subscription.NodeID,
		)
	case loopWatchEventsWakeErrorEvent:
		return "watch-events wake failed for " + strings.TrimSpace(subscription.NodeID)
	default:
		return "watch-events wake enqueued for " + strings.TrimSpace(subscription.NodeID)
	}
}

func firstNonEmptyWatchEventsValue(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func loopWatchEventsErrorString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
