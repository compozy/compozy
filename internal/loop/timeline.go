package loop

import (
	"cmp"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

type TimelineTier string

const (
	TimelineNotable  TimelineTier = "notable"
	TimelineActivity TimelineTier = "activity"
	TimelineChatter  TimelineTier = "chatter"
)

type TimelineView string

const (
	TimelineViewNotable TimelineView = "notable"
	TimelineViewAll     TimelineView = "all"
)

var (
	ErrTimelineBranchChanged      = errors.New("timeline_branch_changed")
	ErrInvalidTimelineCursor      = errors.New("invalid_cursor")
	ErrTimelinePositionBeyondHead = errors.New("timeline_position_beyond_head")
)

var timelineTiers = map[RunEventKind]TimelineTier{
	RunEventNodeRunning:          TimelineActivity,
	RunEventNodeSucceeded:        TimelineNotable,
	RunEventNodeFailed:           TimelineNotable,
	RunEventGateVerdict:          TimelineNotable,
	RunEventGenerationStarted:    TimelineNotable,
	RunEventTokenTick:            TimelineChatter,
	RunEventNeedsApproval:        TimelineNotable,
	RunEventStatusChanged:        TimelineNotable,
	RunEventGoalTurnStarted:      TimelineActivity,
	RunEventGoalTurnCompleted:    TimelineActivity,
	RunEventGoalStatusChanged:    TimelineNotable,
	RunEventRuntimeApplied:       TimelineChatter,
	RunEventPredicateDiagnostic:  TimelineChatter,
	RunEventRouteTaken:           TimelineNotable,
	RunEventNodeRetryScheduled:   TimelineNotable,
	RunEventNodePaused:           TimelineNotable,
	RunEventNodeResumed:          TimelineNotable,
	RunEventNodeCanceled:         TimelineNotable,
	RunEventNodeQuarantined:      TimelineNotable,
	RunEventNodeRequeued:         TimelineNotable,
	RunEventNodeWaitStarted:      TimelineActivity,
	RunEventNodeWaitResumed:      TimelineActivity,
	RunEventNodeAttentionFlagged: TimelineNotable,
	RunEventNodeAttentionCleared: TimelineNotable,
	RunEventEffectResults:        TimelineActivity,
	RunEventCustomEvent:          TimelineActivity,
	RunEventDuplicateSuppressed:  TimelineChatter,
	RunEventTargetBreaker:        TimelineNotable,
	RunEventStaleScheduleDropped: TimelineChatter,
	RunEventLateArrival:          TimelineChatter,
	RunEventExecutionCompleted:   TimelineChatter,
	RunEventExecutionFailed:      TimelineChatter,
	RunEventRequestOpened:        TimelineNotable,
	RunEventRequestAnswered:      TimelineNotable,
	RunEventRequestExpired:       TimelineNotable,
	RunEventRequestCanceled:      TimelineNotable,
	RunEventNodeAmended:          TimelineNotable,
	RunEventBranchPruned:         TimelineNotable,
	RunEventRunForked:            TimelineNotable,
}

type TimelineQuery struct {
	View     TimelineView
	Cursor   string
	Limit    int
	AfterSeq int64
}
type TimelineEntry struct {
	Seq        int64        `json:"seq"`
	FirstSeq   int64        `json:"first_seq,omitzero"`
	Kind       RunEventKind `json:"kind"`
	Generation int64        `json:"generation,omitzero"`
	NodeID     NodeID       `json:"node_id,omitempty"`
	Attempt    int          `json:"attempt,omitzero"`
	Title      string       `json:"title"`
	At         time.Time    `json:"at"`
}
type TimelinePage struct {
	RunID      RunID           `json:"run_id"`
	HeadSeq    int64           `json:"head_seq"`
	Entries    []TimelineEntry `json:"entries"`
	NextCursor string          `json:"next_cursor,omitempty"`
}
type timelineCursor struct {
	RunID        RunID        `json:"run_id"`
	View         TimelineView `json:"view"`
	FixedHeadSeq int64        `json:"fixed_head_seq"`
	BeforeSeq    int64        `json:"before_seq"`
}

type timelinePayload struct {
	Generation   int64  `json:"generation"`
	NodeID       NodeID `json:"node_id"`
	Attempt      int    `json:"attempt"`
	GateID       string `json:"gate_id"`
	Status       string `json:"status"`
	Verdict      string `json:"verdict"`
	RelatedRunID string `json:"related_run_id"`
	ForkRunID    string `json:"fork_run_id"`
}

type TimelinePositionError struct {
	Position int64
	Head     int64
}

func (e *TimelinePositionError) Error() string {
	return fmt.Sprintf("position %d is beyond this run's history (head: %d)", e.Position, e.Head)
}

func (e *TimelinePositionError) Unwrap() error {
	return ErrTimelinePositionBeyondHead
}

func TimelineTierFor(kind RunEventKind) (TimelineTier, bool) {
	tier, ok := timelineTiers[kind]
	if !ok {
		return "", false
	}
	switch tier {
	case TimelineNotable, TimelineActivity, TimelineChatter:
		return tier, true
	default:
		return "", false
	}
}

// ProjectTimelineEvent applies the server-owned tier and meaning projection to one live event.
func ProjectTimelineEvent(event RunEvent, view TimelineView) (*TimelineEntry, error) {
	view, err := normalizeTimelineView(view)
	if err != nil {
		return nil, err
	}
	tier, ok := TimelineTierFor(projectedRunEventKind(event.Kind))
	if !ok {
		return nil, fmt.Errorf("%w: unclassified event kind %q", ErrValidation, event.Kind)
	}
	if view == TimelineViewNotable && tier != TimelineNotable {
		return nil, nil
	}
	entry, err := timelineEntry(event)
	if err != nil {
		return nil, err
	}
	return &entry, nil
}

// ProjectTimeline creates a snapshot-fenced newest-first page from durable events.
func ProjectTimeline(runID RunID, events []RunEvent, query TimelineQuery) (TimelinePage, error) {
	head := int64(0)
	for _, event := range events {
		if event.LoopRunID == runID && event.Seq > head {
			head = event.Seq
		}
	}
	return projectTimelineWithHead(runID, head, events, query)
}

func projectTimelineWithHead(runID RunID, head int64, events []RunEvent, query TimelineQuery) (TimelinePage, error) {
	query, err := normalizeTimelineQuery(query)
	if err != nil {
		return TimelinePage{}, err
	}
	if query.AfterSeq > head {
		return TimelinePage{}, &TimelinePositionError{Position: query.AfterSeq, Head: head}
	}
	fixedHead, before := head, head+1
	if query.Cursor != "" {
		cursor, err := decodeTimelineCursor(query.Cursor)
		if err != nil {
			return TimelinePage{}, err
		}
		if cursor.RunID != runID || cursor.View != query.View {
			return TimelinePage{}, fmt.Errorf("%w: cursor belongs to another timeline", ErrTimelineBranchChanged)
		}
		fixedHead, before = cursor.FixedHeadSeq, cursor.BeforeSeq
		if fixedHead > head || before > fixedHead+1 {
			return TimelinePage{}, fmt.Errorf("%w: cursor head is beyond run head %d", ErrInvalidTimelineCursor, head)
		}
	}
	filtered := make([]RunEvent, 0, len(events))
	for _, event := range events {
		tier, ok := TimelineTierFor(projectedRunEventKind(event.Kind))
		if !ok {
			return TimelinePage{}, fmt.Errorf("%w: unclassified event kind %q", ErrValidation, event.Kind)
		}
		if event.LoopRunID != runID || event.Seq > fixedHead || event.Seq >= before || event.Seq <= query.AfterSeq {
			continue
		}
		if query.View == TimelineViewNotable && tier != TimelineNotable {
			continue
		}
		filtered = append(filtered, event)
	}
	slices.SortFunc(filtered, func(a, b RunEvent) int {
		return cmp.Compare(b.Seq, a.Seq)
	})
	entries, err := coalesceTimeline(filtered)
	if err != nil {
		return TimelinePage{}, err
	}
	page := TimelinePage{RunID: runID, HeadSeq: fixedHead, Entries: []TimelineEntry{}}
	if len(entries) > query.Limit {
		page.Entries = entries[:query.Limit]
		cursor := timelineCursor{
			RunID: runID, View: query.View, FixedHeadSeq: fixedHead,
			BeforeSeq: page.Entries[len(page.Entries)-1].FirstSeq,
		}
		encoded, err := encodeTimelineCursor(cursor)
		if err != nil {
			return TimelinePage{}, err
		}
		page.NextCursor = encoded
	} else {
		page.Entries = entries
	}
	return page, nil
}

func normalizeTimelineQuery(query TimelineQuery) (TimelineQuery, error) {
	view, err := normalizeTimelineView(query.View)
	if err != nil {
		return TimelineQuery{}, err
	}
	query.View = view
	if query.Limit == 0 {
		query.Limit = 50
	}
	if query.Limit < 1 || query.Limit > 500 {
		return TimelineQuery{}, fmt.Errorf("%w: timeline limit must be between 1 and 500", ErrValidation)
	}
	if query.AfterSeq < 0 {
		return TimelineQuery{}, fmt.Errorf("%w: timeline position must not be negative", ErrValidation)
	}
	return query, nil
}

func normalizeTimelineView(view TimelineView) (TimelineView, error) {
	if view == "" {
		return TimelineViewNotable, nil
	}
	if view != TimelineViewNotable && view != TimelineViewAll {
		return "", fmt.Errorf("%w: invalid timeline view %q", ErrValidation, view)
	}
	return view, nil
}

func coalesceTimeline(events []RunEvent) ([]TimelineEntry, error) {
	out := []TimelineEntry{}
	for _, event := range events {
		entry, err := timelineEntry(event)
		if err != nil {
			return nil, err
		}
		if len(out) > 0 && heartbeatKind(entry.Kind) && out[len(out)-1].Kind == entry.Kind {
			previous := &out[len(out)-1]
			if previous.FirstSeq == 0 {
				previous.FirstSeq = previous.Seq
			}
			if entry.Seq < previous.FirstSeq {
				previous.FirstSeq = entry.Seq
			}
			continue
		}
		out = append(out, entry)
	}
	return out, nil
}

func heartbeatKind(kind RunEventKind) bool {
	return kind == RunEventTokenTick || kind == RunEventRuntimeApplied || kind == RunEventPredicateDiagnostic
}

func timelineEntry(event RunEvent) (TimelineEntry, error) {
	var payload timelinePayload
	if len(event.Payload) > 0 {
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return TimelineEntry{}, fmt.Errorf("decode timeline event %d payload: %w", event.Seq, err)
		}
	}
	kind := projectedRunEventKind(event.Kind)
	title, err := timelineTitle(kind, payload)
	if err != nil {
		return TimelineEntry{}, err
	}
	return TimelineEntry{
		Seq: event.Seq, FirstSeq: event.Seq, Kind: kind,
		Generation: payload.Generation, NodeID: payload.NodeID, Attempt: payload.Attempt,
		Title: title, At: event.At.UTC(),
	}, nil
}

func timelineTitle(kind RunEventKind, payload timelinePayload) (string, error) {
	if title, ok := timelineNodeTitle(kind, payload); ok {
		return title, nil
	}
	if title, ok := timelineApprovalTitle(kind, payload); ok {
		return title, nil
	}
	if title, ok := timelineRunLifecycleTitle(kind, payload); ok {
		return title, nil
	}
	if title, ok := timelineStaticRunTitle(kind); ok {
		return title, nil
	}
	if title, ok := timelineAgentActivityTitle(kind); ok {
		return title, nil
	}
	if title, ok := timelineSystemActivityTitle(kind); ok {
		return title, nil
	}
	if title, ok := timelineRequestTitle(kind); ok {
		return title, nil
	}
	return "", fmt.Errorf("%w: event kind %q has no timeline title", ErrValidation, kind)
}

func timelineNodeTitle(kind RunEventKind, payload timelinePayload) (string, bool) {
	switch kind {
	case RunEventNodeRunning, RunEventNodeSucceeded, RunEventNodeFailed, RunEventNodePaused,
		RunEventNodeResumed, RunEventNodeCanceled, RunEventNodeQuarantined,
		RunEventNodeRequeued:
		state := strings.TrimPrefix(string(kind), "node_")
		if payload.NodeID != "" {
			return fmt.Sprintf("Step %s %s", payload.NodeID, strings.ReplaceAll(state, "_", " ")), true
		}
		return "A step changed state", true
	case RunEventNodeRetryScheduled:
		if payload.NodeID != "" {
			return fmt.Sprintf("Step %s will retry", payload.NodeID), true
		}
		return "A step will retry", true
	case RunEventNodeWaitStarted:
		return "A step started waiting", true
	case RunEventNodeWaitResumed:
		return "A waiting step resumed", true
	case RunEventNodeAttentionFlagged:
		return "A step needs attention", true
	case RunEventNodeAttentionCleared:
		return "A step no longer needs attention", true
	case RunEventNodeAmended:
		return "A step result was amended", true
	default:
		return "", false
	}
}

func timelineApprovalTitle(kind RunEventKind, payload timelinePayload) (string, bool) {
	switch kind {
	case RunEventNeedsApproval:
		if payload.GateID != "" {
			return fmt.Sprintf("Approval %q is waiting", payload.GateID), true
		}
		return "An approval is waiting", true
	case RunEventGateVerdict:
		if payload.GateID != "" {
			return fmt.Sprintf("Approval %q: %s", payload.GateID, strings.TrimSpace(payload.Verdict)), true
		}
		return "An approval was decided", true
	default:
		return "", false
	}
}

func timelineRunLifecycleTitle(kind RunEventKind, payload timelinePayload) (string, bool) {
	switch kind {
	case RunEventStatusChanged:
		if payload.Status != "" {
			return "Run is now " + payload.Status, true
		}
		return "Run status changed", true
	case RunEventGenerationStarted:
		if payload.Generation > 0 {
			return fmt.Sprintf("Round %d started", payload.Generation), true
		}
		return "A new round started", true
	case RunEventRunForked:
		related := payload.RelatedRunID
		if related == "" {
			related = payload.ForkRunID
		}
		if related != "" {
			return fmt.Sprintf("Run forked to %s", related), true
		}
		return "A forked run started", true
	default:
		return "", false
	}
}

func timelineStaticRunTitle(kind RunEventKind) (string, bool) {
	switch kind {
	case RunEventRouteTaken:
		return "The run chose a route", true
	case RunEventEffectResults:
		return "Run effects finished", true
	case RunEventBranchPruned:
		return "An unused branch was skipped", true
	default:
		return "", false
	}
}

func timelineAgentActivityTitle(kind RunEventKind) (string, bool) {
	switch kind {
	case RunEventTokenTick:
		return "Token usage increased", true
	case RunEventGoalTurnStarted:
		return "A goal turn started", true
	case RunEventGoalTurnCompleted:
		return "A goal turn finished", true
	case RunEventGoalStatusChanged:
		return "The goal changed state", true
	case RunEventRuntimeApplied:
		return "Runtime settings were applied", true
	case RunEventPredicateDiagnostic:
		return "A route condition was evaluated", true
	default:
		return "", false
	}
}

func timelineSystemActivityTitle(kind RunEventKind) (string, bool) {
	switch kind {
	case RunEventCustomEvent:
		return "Loop activity was recorded", true
	case RunEventDuplicateSuppressed:
		return "A duplicate update was ignored", true
	case RunEventTargetBreaker:
		return "A target safety limit changed", true
	case RunEventStaleScheduleDropped:
		return "A stale schedule was ignored", true
	case RunEventLateArrival:
		return "A late result arrived", true
	case RunEventExecutionCompleted:
		return "An execution completed", true
	case RunEventExecutionFailed:
		return "An execution failed", true
	default:
		return "", false
	}
}

func timelineRequestTitle(kind RunEventKind) (string, bool) {
	switch kind {
	case RunEventRequestOpened:
		return "A request is waiting", true
	case RunEventRequestAnswered:
		return "A request was answered", true
	case RunEventRequestExpired:
		return "A request expired", true
	case RunEventRequestCanceled:
		return "A request was canceled", true
	default:
		return "", false
	}
}

func encodeTimelineCursor(cursor timelineCursor) (string, error) {
	raw, err := json.Marshal(cursor)
	if err != nil {
		return "", fmt.Errorf("encode timeline cursor: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

func decodeTimelineCursor(value string) (timelineCursor, error) {
	raw, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		return timelineCursor{}, fmt.Errorf("%w: malformed timeline cursor", ErrInvalidTimelineCursor)
	}
	var cursor timelineCursor
	if err := json.Unmarshal(raw, &cursor); err != nil || cursor.RunID == "" ||
		cursor.FixedHeadSeq < 0 || cursor.BeforeSeq < 1 {
		return timelineCursor{}, fmt.Errorf("%w: malformed timeline cursor", ErrInvalidTimelineCursor)
	}
	return cursor, nil
}
