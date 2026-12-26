package daemon

import (
	"github.com/compozy/compozy/internal/retry"

	"context"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/loop/dsl"
	monitorpkg "github.com/compozy/compozy/internal/monitor"
	"github.com/compozy/compozy/internal/session"
	terminalpkg "github.com/compozy/compozy/internal/terminal"
	"github.com/compozy/compozy/internal/worktree"
)

const (
	monitorWaitReasonExit                = "exit"
	monitorWaitReasonMatch               = "match"
	monitorWaitReasonTimerElapsed        = "timer_elapsed"
	monitorWaitReasonConditionMet        = "condition_met"
	monitorWaitReasonTerminalUnavailable = "terminal_unavailable"
	monitorWaitReasonForgeUnavailable    = "forge_unavailable"
	monitorWaitReasonTimerInvalid        = "timer_invalid"

	monitorWaitPullRequestPoll = time.Minute
	monitorWaitSessionSweep    = 30 * time.Second
	monitorWaitForgeOutage     = 15 * time.Minute
)

// terminalMonitorWaiter observes one integrated terminal through the same Wait
// path `compozy__terminal_wait` uses.
type terminalMonitorWaiter struct {
	manager func() terminalpkg.Manager
}

func (w terminalMonitorWaiter) Wait(
	ctx context.Context,
	target monitorWaitTarget,
) (monitorWaitOutcome, error) {
	manager := w.manager()
	if manager == nil {
		return failedMonitorWaitOutcome(dsl.MonitorKindTerminal, monitorWaitReasonTerminalUnavailable), nil
	}
	spec := target.Spec
	terminalID := strings.TrimSpace(spec.TerminalID)
	handle, err := manager.Handle(ctx, target.WorkspaceID, target.ProfileID, terminalpkg.ID(terminalID))
	if err != nil {
		return failedMonitorWaitOutcome(dsl.MonitorKindTerminal, monitorWaitReasonTerminalUnavailable), nil
	}
	until := strings.TrimSpace(spec.Until)
	if until == "" {
		until = dsl.MonitorUntilExit
	}
	result, err := handle.Wait(ctx, terminalpkg.WaitCondition{
		Until: until, Pattern: spec.Pattern,
	})
	if err != nil {
		if ctx.Err() != nil {
			return monitorWaitOutcome{}, ctx.Err()
		}
		return failedMonitorWaitOutcome(dsl.MonitorKindTerminal, monitorWaitReasonTerminalUnavailable), nil
	}
	if result == nil {
		return failedMonitorWaitOutcome(dsl.MonitorKindTerminal, monitorWaitReasonTerminalUnavailable), nil
	}
	reason := result.Reason
	if reason != monitorWaitReasonExit && reason != monitorWaitReasonMatch {
		// A stalled or timed-out read is not a terminal settle; fail closed instead.
		return failedMonitorWaitOutcome(dsl.MonitorKindTerminal, monitorWaitReasonTerminalUnavailable), nil
	}
	return monitorWaitOutcome{
		Kind: dsl.MonitorKindTerminal, Status: monitorWaitStatusSettled, Reason: reason,
		Terminal: &monitorTerminalOutcome{
			TerminalID: terminalID, ExitCode: result.ExitCode, Screen: result.Screen,
			Untrusted: true,
		},
	}, nil
}

// timerMonitorWaiter settles once its delay elapses. The node expiry still owns
// the shorter deadline and routes it before this timer can fire.
type timerMonitorWaiter struct{}

func (w timerMonitorWaiter) Wait(
	ctx context.Context,
	target monitorWaitTarget,
) (monitorWaitOutcome, error) {
	delay, err := time.ParseDuration(strings.TrimSpace(target.Spec.Delay))
	if err != nil || delay <= 0 {
		return failedMonitorWaitOutcome(dsl.MonitorKindTimer, monitorWaitReasonTimerInvalid), nil
	}
	remaining := delay
	if !target.CreatedAt.IsZero() {
		remaining = time.Until(target.CreatedAt.UTC().Add(delay))
	}
	if err := retry.WaitWallClock(ctx, remaining); err != nil {
		return monitorWaitOutcome{}, err
	}
	return monitorWaitOutcome{
		Kind: dsl.MonitorKindTimer, Status: monitorWaitStatusSettled,
		Reason: monitorWaitReasonTimerElapsed,
		Timer:  &monitorTimerOutcome{DelayMS: delay.Milliseconds()},
	}, nil
}

// sessionMonitorWaiter follows the sessions named by the rendered targets.
type sessionMonitorWaiter struct {
	targets func() monitorpkg.SessionTargets
}

func (w sessionMonitorWaiter) Wait(
	ctx context.Context,
	target monitorWaitTarget,
) (monitorWaitOutcome, error) {
	source := w.targets()
	if source == nil {
		return failedMonitorWaitOutcome(dsl.MonitorKindSession, monitorWaitReasonUnavailable), nil
	}
	spec := monitorpkg.Spec{
		Kind: monitorpkg.KindSession, WorkspaceID: target.WorkspaceID, ProfileID: target.ProfileID,
		SessionID: "loop:" + target.RunID, Targets: append([]string(nil), target.Spec.Targets...),
		Until: strings.TrimSpace(target.Spec.Until), States: append([]string(nil), target.Spec.States...),
	}
	if spec.Until == "" {
		spec.Until = monitorpkg.UntilAll
	}
	if len(spec.States) == 0 {
		spec.States = monitorpkg.DefaultTargetStates()
	}
	changes, stop, err := source.TargetChanges(ctx, spec)
	if err != nil {
		changes = nil
		stop = func() {}
	}
	defer stop()
	ticker := time.NewTicker(monitorWaitSessionSweep)
	defer ticker.Stop()
	for {
		statuses := source.ReadTargets(ctx, spec)
		marked, satisfied := monitorpkg.EvaluateTargets(spec, statuses)
		if satisfied {
			return monitorWaitOutcome{
				Kind: dsl.MonitorKindSession, Status: monitorWaitStatusSettled,
				Reason:  monitorWaitReasonConditionMet,
				Session: monitorSessionResult(spec, marked),
			}, nil
		}
		select {
		case <-ctx.Done():
			return monitorWaitOutcome{}, ctx.Err()
		case _, open := <-changes:
			if !open {
				// A closed signal stays ready forever; drop it and let the sweep drive reads.
				changes = nil
			}
		case <-ticker.C:
		}
	}
}

func monitorSessionResult(
	spec monitorpkg.Spec,
	targets []monitorpkg.TargetStatus,
) *monitorSessionOutcome {
	result := &monitorSessionOutcome{
		Until: spec.Until, States: append([]string(nil), spec.States...),
		Targets: make([]monitorSessionTarget, 0, len(targets)),
	}
	for _, target := range targets {
		result.Targets = append(result.Targets, monitorSessionTarget{
			SessionID: target.SessionID, State: target.State, Matched: target.Matched,
		})
	}
	return result
}

// monitorPullRequestReader resolves the watched branch and reads its cached forge
// facts through the daemon's shared pull request service.
type monitorPullRequestReader interface {
	Branch(context.Context, string, string) (string, error)
	// Read asks the forge again when the cached facts are from before the given time.
	Read(context.Context, string, string, string, time.Time) (worktree.PullRequestEntry, error)
}

// pullRequestMonitorWaiter settles on the predicate selected by until. Stale or
// failed reads never settle; a persistent outage fails closed.
type pullRequestMonitorWaiter struct {
	reader func() monitorPullRequestReader
	now    func() time.Time
	poll   time.Duration
}

func (w pullRequestMonitorWaiter) Wait(
	ctx context.Context,
	target monitorWaitTarget,
) (monitorWaitOutcome, error) {
	reader := w.reader()
	if reader == nil {
		return failedMonitorWaitOutcome(dsl.MonitorKindPullRequest, monitorWaitReasonForgeUnavailable), nil
	}
	now := w.now
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	branch := strings.TrimSpace(target.Spec.Branch)
	if branch == "" {
		resolved, err := reader.Branch(ctx, target.WorkspaceID, target.ProfileID)
		if err != nil || strings.TrimSpace(resolved) == "" {
			return failedMonitorWaitOutcome(
				dsl.MonitorKindPullRequest, monitorWaitReasonForgeUnavailable,
			), nil
		}
		branch = resolved
	}
	until := strings.TrimSpace(target.Spec.Until)
	if until == "" {
		until = dsl.MonitorPRChecksSettled
	}
	gate := pullRequestSettleGate{
		until: until, head: strings.TrimSpace(target.Spec.Head), since: target.CreatedAt,
	}
	var failingSince time.Time
	poll := w.poll
	if poll <= 0 {
		poll = monitorWaitPullRequestPoll
	}
	ticker := time.NewTicker(poll)
	defer ticker.Stop()
	for {
		entry, err := reader.Read(ctx, target.WorkspaceID, target.ProfileID, branch, target.CreatedAt)
		view := sessionPullRequestView(entry)
		payload := core.SessionPullRequestPayloadFor(view)
		if ctx.Err() != nil {
			return monitorWaitOutcome{}, ctx.Err()
		}
		usable := err == nil && view.Lookup.State == session.LookupOK && !view.Lookup.Stale
		if !usable {
			if failingSince.IsZero() {
				failingSince = now()
			}
			if now().Sub(failingSince) >= monitorWaitForgeOutage {
				return failedMonitorWaitOutcome(
					dsl.MonitorKindPullRequest, monitorWaitReasonForgeUnavailable,
				), nil
			}
		} else {
			// A confirmed absence is a healthy observation: the PR may still be created.
			failingSince = time.Time{}
			if payload != nil && gate.settled(view.Lookup.ObservedAt, payload) {
				return monitorWaitOutcome{
					Kind: dsl.MonitorKindPullRequest, Status: monitorWaitStatusSettled,
					Reason: until, PullRequest: payload,
				}, nil
			}
		}
		select {
		case <-ctx.Done():
			return monitorWaitOutcome{}, ctx.Err()
		case <-ticker.C:
		}
	}
}

// monitorPullRequestSettled is the settle predicate over the stable wire payload.
func monitorPullRequestSettled(
	until string,
	payload *contract.SessionPullRequestPayload,
) bool {
	if payload == nil {
		return false
	}
	switch until {
	case dsl.MonitorPRChecksSettled:
		return payload.Checks.Pending == 0 && payload.Checks.State != session.ChecksUnknown
	case dsl.MonitorPRReviewSettled:
		switch payload.ReviewDecision {
		case session.ReviewApproved, session.ReviewChangesRequested, session.ReviewNone:
			return true
		default:
			return false
		}
	case dsl.MonitorPRReadyToMerge:
		return payload.ReadyToMerge
	case dsl.MonitorPRMerged:
		return payload.State == session.PullRequestMerged
	case dsl.MonitorPRClosed:
		return payload.State == session.PullRequestClosed || payload.State == session.PullRequestMerged
	default:
		return false
	}
}
