package heartbeat

import (
	"context"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"

	"github.com/compozy/compozy/internal/workspaceaccess"
)

const (
	CheckModeScheduled    = "check"
	CheckModeReportAlways = "report_always"
)

type ScheduledEvent struct {
	PresentItems                     []agentinstance.DayCardItem
	ActionID                         string
	RequiredReads                    []RequiredReadSpec
	Fact                             AutomationEventFact
	AuthorGrantCeiling, DeliveryMode string
}

type scheduledEvents interface {
	PendingScheduledEvent(context.Context, string, bool, bool, time.Time) (*ScheduledEvent, error)
}

func (s *CheckService) pendingScheduled(
	ctx context.Context,
	id, gate string,
	dryRun bool,
	now time.Time,
) (*ScheduledEvent, error) {
	switch gate {
	case "", string(WakeReasonQuietWindow), string(WakeReasonOutsideActiveDays), string(WakeReasonSessionPromptActive):
	default:
		return nil, nil
	}
	repo, ok := s.store.(scheduledEvents)
	if !ok {
		return nil, nil
	}
	return repo.PendingScheduledEvent(ctx, id, gate != "", dryRun, now)
}

// A scheduled check never polls ambient sources or changes the ambient automation cursor.
func (s *CheckService) checkScheduled(
	ctx context.Context,
	state InstanceWakeState,
	target *CheckTarget,
	event *ScheduledEvent,
	manual, dryRun bool,
) (CheckResult, error) {
	target.Scheduled = event
	target.RequiredReads = event.RequiredReads
	target.Instance.GrantCeiling = workspaceaccess.NarrowGrant(target.Instance.GrantCeiling, event.AuthorGrantCeiling)
	target.Scope.Unrestricted = target.Scope.Unrestricted &&
		target.Instance.GrantCeiling == workspaceaccess.Unrestricted
	if !target.Scope.Unrestricted {
		target.Scope.ReachableWorkspaces = nil
	}
	target.Scope.AutomationCursor = state.AutomationCursor
	target.Scope.InstanceID = state.InstanceID
	source := checkTimerSource
	if manual {
		source = checkManualSource
	}
	if !dryRun {
		reason, err := s.environment.BeforeCheck(ctx, target, source)
		if err != nil {
			return CheckResult{}, s.rescheduleCheckFailure(
				ctx,
				state,
				manual,
				s.config.MinInterval,
				false,
				err,
				PollBatch{},
			)
		}
		if reason != "" {
			return s.skipCollectedTarget(ctx, state, target, manual, false, PollBatch{}, checkHookCancelled)
		}
	}
	digest, err := CollectDigest(
		target.Scope,
		CollectorFacts{AutomationEvents: []AutomationEventFact{event.Fact}},
		[]string{"automation_events"},
		target.Policy.Digest,
		target.Policy.GuidanceMarkdown,
	)
	if err != nil {
		return CheckResult{}, err
	}
	digest.DeliveryMode = event.DeliveryMode
	if len(digest.EventIDs) != 1 {
		return CheckResult{}, errors.New("scheduled event exceeds the check digest limit")
	}
	if dryRun {
		return CheckResult{Gate: "would_run", Digest: &digest}, nil
	}
	now := s.now()
	zone, err := target.Policy.Preferences.dayLocation()
	if err != nil {
		return CheckResult{}, err
	}
	day := now.In(zone).Format(time.DateOnly)
	if event.DeliveryMode == CheckModeReportAlways {
		if reader, ok := s.store.(interface {
			DayCardItems(context.Context, string, string, string) ([]agentinstance.DayCardItem, error)
		}); ok {
			event.PresentItems, err = reader.DayCardItems(ctx, state.InstanceID, day, event.Fact.JobID)
			if err != nil {
				return CheckResult{}, err
			}
		}
	}
	return s.admitCheck(ctx, target, digest, AdmitRequest{
		Day: day, TimeZone: zone.String(), ExpectedDue: state.NextWakeAt, InstanceID: state.InstanceID, Now: now,
		NextWakeAt:  NextCheckTime(now, s.config.MinInterval, state.InstanceID),
		ManualCheck: manual, MaxConcurrent: s.config.MaxConcurrent,
	}, source)
}
