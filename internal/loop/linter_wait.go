package loop

import (
	"regexp"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/loop/dsl"
	"github.com/compozy/compozy/internal/retired"
)

func (c *lintContext) lintWait(node dsl.Node) {
	var params dsl.WaitParams
	if err := node.Params.Decode(&params); err != nil {
		c.add(node.ID, CodeWaitShapeInvalid, "wait params are invalid: %v", err)
		return
	}
	if len(params.Extra) > 0 {
		c.add(node.ID, CodeWaitShapeInvalid, "wait params contain unsupported fields")
	}
	discriminators := 0
	if strings.TrimSpace(params.For) != "" {
		discriminators++
		c.lintLifecycleDuration(node.ID, "wait.for", params.For)
	}
	if strings.TrimSpace(params.Until) != "" {
		discriminators++
	}
	if params.Event != nil {
		discriminators++
		kind := hooks.HookEvent(strings.TrimSpace(params.Event.Kind))
		if kind == "" {
			c.add(node.ID, CodeWaitShapeInvalid, "wait event kind is required")
		} else if entry, ok := retired.Lookup(retired.WatchEvent, string(kind)); ok {
			c.add(
				node.ID,
				CodeWatchEventRetired,
				"%s",
				retiredWatchEventLintMessage("wait event kind", string(kind), entry),
			)
		} else if kind.Validate() != nil {
			c.add(
				node.ID,
				CodeWatchEventsKindUnknown,
				"wait event kind %q is not in the hook catalog",
				params.Event.Kind,
			)
		} else if _, ok := SupportedWatchEvents()[kind]; !ok {
			c.add(
				node.ID,
				CodeWatchEventsKindUnsupported,
				"wait event kind %q is not supported; supported kinds: %s",
				kind,
				strings.Join(sortedSupportedWatchEventKinds(), ", "),
			)
		}
	}
	if params.Monitor != nil {
		discriminators++
		c.lintWaitMonitor(node, params.Monitor)
	}
	if discriminators != 1 {
		c.add(node.ID, CodeWaitShapeInvalid, "wait params must declare exactly one of for, until, event, or monitor")
	}
	if params.AheadArrival != "" && !dsl.IsKnownWaitAheadArrival(params.AheadArrival) {
		c.add(node.ID, CodeWaitShapeInvalid, "wait ahead_arrival %q is not in the closed enum", params.AheadArrival)
	}
	if params.Monitor != nil && params.Expires == nil {
		c.add(node.ID, CodeWaitShapeInvalid, "wait monitor requires expires.after")
	}
	if params.Expires == nil {
		return
	}
	c.lintWaitExpiry(node, params.Expires, "wait")
}

func (c *lintContext) lintWaitMonitor(node dsl.Node, monitor *dsl.MonitorWait) {
	kind := strings.TrimSpace(monitor.Kind)
	if kind == "" {
		c.add(node.ID, CodeWaitShapeInvalid, "wait monitor kind is required")
		return
	}
	if !dsl.IsKnownMonitorKind(kind) {
		c.add(
			node.ID,
			CodeWaitShapeInvalid,
			"wait monitor kind %q must be terminal, timer, pull_request, or session",
			monitor.Kind,
		)
		return
	}
	switch kind {
	case dsl.MonitorKindTerminal:
		c.lintTerminalMonitorWait(node, monitor)
	case dsl.MonitorKindTimer:
		c.lintTimerMonitorWait(node, monitor)
	case dsl.MonitorKindPullRequest:
		c.lintPullRequestMonitorWait(node, monitor)
	case dsl.MonitorKindSession:
		c.lintSessionMonitorWait(node, monitor)
	}
}

func (c *lintContext) lintTerminalMonitorWait(node dsl.Node, monitor *dsl.MonitorWait) {
	if strings.TrimSpace(monitor.TerminalID) == "" {
		c.add(node.ID, CodeWaitShapeInvalid, "terminal monitor requires terminal_id")
	}
	until := strings.TrimSpace(monitor.Until)
	if until == "" {
		until = dsl.MonitorUntilExit
	}
	switch until {
	case dsl.MonitorUntilExit:
		if strings.TrimSpace(monitor.Pattern) != "" {
			c.add(node.ID, CodeWaitShapeInvalid, "terminal monitor pattern requires until=match")
		}
	case dsl.MonitorUntilMatch:
		pattern := strings.TrimSpace(monitor.Pattern)
		if pattern == "" {
			c.add(node.ID, CodeWaitShapeInvalid, "terminal monitor until=match requires pattern")
		} else if !isTemplated(pattern) {
			if _, err := regexp.Compile(pattern); err != nil {
				c.add(node.ID, CodeWaitShapeInvalid, "terminal monitor pattern is not a valid regular expression")
			}
		}
	default:
		c.add(node.ID, CodeWaitShapeInvalid, "terminal monitor until must be exit or match")
	}
	c.rejectMonitorFields(node, "terminal",
		monitor.Delay != "", monitor.Branch != "", monitor.Head != "",
		len(monitor.Targets) > 0, len(monitor.States) > 0)
}

func (c *lintContext) lintTimerMonitorWait(node dsl.Node, monitor *dsl.MonitorWait) {
	delay := strings.TrimSpace(monitor.Delay)
	if delay == "" {
		c.add(node.ID, CodeWaitShapeInvalid, "timer monitor requires delay")
	} else if !isTemplated(delay) {
		c.lintLifecycleDuration(node.ID, "wait.monitor.delay", delay)
	}
	c.rejectMonitorFields(node, "timer",
		monitor.TerminalID != "", strings.TrimSpace(monitor.Until) != "", strings.TrimSpace(monitor.Pattern) != "",
		monitor.Branch != "", monitor.Head != "", len(monitor.Targets) > 0, len(monitor.States) > 0)
}

func (c *lintContext) lintPullRequestMonitorWait(node dsl.Node, monitor *dsl.MonitorWait) {
	until := strings.TrimSpace(monitor.Until)
	if until == "" {
		until = dsl.MonitorPRChecksSettled
	}
	if !dsl.IsKnownPullRequestUntil(until) {
		c.add(
			node.ID,
			CodeWaitShapeInvalid,
			"pull_request monitor until must be checks_settled, review_settled, ready_to_merge, merged, or closed",
		)
	}
	head := strings.TrimSpace(monitor.Head)
	if head != "" && !isTemplated(head) && !monitorHeadPattern.MatchString(head) {
		c.add(
			node.ID,
			CodeWaitShapeInvalid,
			"pull_request monitor head must be a commit id of 7 to 64 hexadecimal characters",
		)
	}
	c.rejectMonitorFields(node, "pull_request",
		monitor.TerminalID != "", strings.TrimSpace(monitor.Pattern) != "", monitor.Delay != "",
		len(monitor.Targets) > 0, len(monitor.States) > 0)
}

func (c *lintContext) lintSessionMonitorWait(node dsl.Node, monitor *dsl.MonitorWait) {
	targets := nonEmptyTrimmed(monitor.Targets)
	if len(targets) == 0 {
		c.add(node.ID, CodeWaitShapeInvalid, "session monitor requires targets")
	} else if len(targets) > maxMonitorSessionTargets && !anyTemplated(targets) {
		c.add(node.ID, CodeWaitShapeInvalid, "session monitor targets must contain at most 32 sessions")
	}
	until := strings.TrimSpace(monitor.Until)
	if until == "" {
		until = dsl.MonitorUntilAll
	}
	if !dsl.IsKnownSessionUntil(until) {
		c.add(node.ID, CodeWaitShapeInvalid, "session monitor until must be any or all")
	}
	for _, state := range monitor.States {
		if !dsl.IsKnownMonitorTargetState(strings.TrimSpace(state)) {
			c.add(node.ID, CodeWaitShapeInvalid, "session monitor state %q is not selectable", state)
		}
	}
	c.rejectMonitorFields(node, "session",
		monitor.TerminalID != "", strings.TrimSpace(monitor.Pattern) != "", monitor.Delay != "",
		monitor.Branch != "", monitor.Head != "")
}

// rejectMonitorFields reports a field that belongs to another monitor kind, keeping one
// kind's shape from silently accepting another kind's leftovers.
func (c *lintContext) rejectMonitorFields(node dsl.Node, kind string, rejected ...bool) {
	for _, present := range rejected {
		if present {
			c.add(node.ID, CodeWaitShapeInvalid, "%s monitor accepts only its own fields", kind)
			return
		}
	}
}

func nonEmptyTrimmed(values []string) []string {
	result := make([]string, 0, len(values))
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			result = append(result, trimmed)
		}
	}
	return result
}

func anyTemplated(values []string) bool {
	return slices.ContainsFunc(values, isTemplated)
}

func isTemplated(value string) bool {
	return strings.Contains(value, "{{")
}

func (c *lintContext) lintGateExpiry(node dsl.Node) {
	if node.Expires == nil {
		return
	}
	c.lintWaitExpiry(node, node.Expires, "gate")
}

func (c *lintContext) lintWaitExpiry(node dsl.Node, expiry *dsl.WaitExpiry, owner string) {
	if expiry == nil {
		return
	}
	if strings.TrimSpace(expiry.After) == "" {
		c.add(node.ID, CodeWaitShapeInvalid, "%s expires.after is required", owner)
	} else {
		c.lintLifecycleDuration(node.ID, owner+".expires.after", expiry.After)
	}
	if len(expiry.Extra) > 0 {
		c.add(node.ID, CodeWaitShapeInvalid, "%s expires contains unsupported fields", owner)
	}
	c.lintEffectLists(node.ID, [][]dsl.EffectSpec{expiry.Escalate})
	if expiry.Route != "" && !containsNodeID(c.adjacency[node.ID], expiry.Route) {
		c.add(
			node.ID,
			CodeErrorRouteBackward,
			"%s expires.route %q must be a direct forward edge",
			owner,
			expiry.Route,
		)
	}
	if len(expiry.Escalate) == 0 && expiry.Route == "" {
		c.warn(node.ID, CodeWaitExpiryWithoutPath, "%s expiry has neither escalate effects nor route", owner)
	}
}
