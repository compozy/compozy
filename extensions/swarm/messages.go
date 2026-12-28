package swarm

import (
	"context"
	"database/sql"
	"log/slog"
	"strings"
	"time"
)

const (
	fieldSummary = "summary"
	system       = "system"
	fieldText    = "text"

	fieldKind     = "kind"
	fieldHeadline = "headline"
	fieldReplyTo  = "reply_to"
	fieldVia      = "via"
	fieldAsMember = "as_member"
)

const (
	maxMessageBytes = 32 * 1024
	kindNote        = "note"
	kindBlocked     = "blocked"
	kindError       = "error"
	kindDone        = "done"
	kindQuestion    = "question"
	kindDecision    = "decision"
	kindHandoff     = "handoff"
	kindBrief       = "brief"
	viaPanel        = "panel"
	doneNextHint    = "End your turn now. Wait for new instructions. Do not poll the feed."
)

type postInput struct {
	Text          string         `json:"text"`
	Kind          string         `json:"kind,omitempty"`
	Captures      []captureInput `json:"captures,omitempty"`
	RequestID     string         `json:"request_id"`
	SwarmID       string         `json:"swarm_id,omitempty"`
	Headline      string         `json:"headline,omitempty"`
	ReplyTo       *int           `json:"reply_to,omitempty"`
	Via           string         `json:"via,omitempty"`
	AsMember      bool           `json:"as_member,omitempty"`
	ignoredFields bool
}

type doneInput struct {
	Summary   string         `json:"summary"`
	Captures  []captureInput `json:"captures,omitempty"`
	RequestID string         `json:"request_id"`
	Headline  string         `json:"headline,omitempty"`
}

type postResult struct {
	Seq      int           `json:"seq"`
	Woken    []string      `json:"woken"`
	NotWoken []wakeOutcome `json:"not_woken"`
	Warnings []string      `json:"warnings"`
	// UnreadMentions lists messages that address the caller and that it has not read.
	UnreadMentions []int `json:"unread_mentions,omitempty"`
}

type doneResult struct {
	Seq        int    `json:"seq"`
	Assignment string `json:"assignment"`
	worktreeReport
	Woken          []string      `json:"woken"`
	NotWoken       []wakeOutcome `json:"not_woken,omitempty"`
	Next           string        `json:"next,omitempty"`
	Warnings       []string      `json:"warnings,omitempty"`
	UnreadMentions []int         `json:"unread_mentions,omitempty"`
}

type worktreeReport struct {
	Branch      string `json:"branch,omitempty"`
	Ahead       *int   `json:"ahead,omitempty"`
	Uncommitted *int   `json:"uncommitted,omitempty"`
}

type wakeOutcome struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

type postReceipt struct {
	Seq      int            `json:"seq"`
	Targets  []postTarget   `json:"targets"`
	Warnings []string       `json:"warnings"`
	Worktree worktreeReport `json:"worktree"`
	// ReportedBy is "operator" when a human caller filed the report for the author.
	ReportedBy string `json:"reported_by,omitempty"`
	created    bool
}

type postTarget struct {
	wakeOutcome
	WakeID int64 `json:"wake_id,omitzero"`
}

func post(ctx context.Context, c call, in postInput) (postResult, error) {
	kind := firstNonempty(in.Kind, kindNote)
	if err := validatePost(c, in, kind); err != nil {
		return postResult{}, err
	}
	if in.RequestID == "" && c.caller.Kind == callerHuman && c.subject != "" && c.invocation != "" {
		in.RequestID = c.invocation
	}
	draft := messageDraft{
		body: in.Text, kind: kind, requestID: in.RequestID, captures: in.Captures,
		headline: in.Headline, via: in.Via, asMember: in.AsMember,
	}
	if in.ReplyTo != nil {
		draft.replyTo = *in.ReplyTo
	}
	result, _, err := sendMessage(ctx, c, in.SwarmID, draft, time.Now())
	if err == nil {
		result.Warnings = captureCompatibilityWarnings(result.Warnings, in.Captures)
		if in.ignoredFields {
			result.Warnings = append(
				result.Warnings,
				"Unknown post fields are ignored and will be rejected from v0.9.0.",
			)
		}
	}
	return result, err
}

func validatePost(c call, in postInput, kind string) error {
	switch kind {
	case kindNote, kindBlocked, kindError, kindQuestion, kindDecision, kindHandoff:
	default:
		return invalid(fieldKind, "use note, blocked, error, question, decision, or handoff")
	}
	switch {
	case in.ReplyTo != nil && *in.ReplyTo < 1:
		return invalid(fieldReplyTo, "use the number of an earlier message")
	case in.Via != "" && in.Via != viaPanel:
		return invalid(fieldVia, "use panel")
	case in.Via != "" && c.caller.Kind != callerHuman:
		return invalid(fieldVia, "Only the operator can use this field")
	case in.AsMember && c.caller.Kind != callerHuman:
		return invalid(fieldAsMember, "Only the operator can use this field")
	}
	return nil
}

func done(ctx context.Context, c call, in doneInput) (doneResult, error) {
	result, worktree, err := sendMessage(ctx, c, "", messageDraft{
		body: in.Summary, kind: kindDone, requestID: in.RequestID, captures: in.Captures, headline: in.Headline,
	}, time.Now())
	if err != nil {
		return doneResult{}, err
	}
	next := doneNextHint
	if len(result.UnreadMentions) > 0 {
		next = "Unread messages address you. Call ext__swarm__read before you end your turn. " +
			"If they change your result, finish that work and report again."
	}
	return doneResult{
		UnreadMentions: result.UnreadMentions,
		Seq:            result.Seq, Assignment: stateFinished, worktreeReport: worktree,
		Woken: result.Woken, NotWoken: result.NotWoken, Next: next,
		Warnings: captureCompatibilityWarnings(result.Warnings, in.Captures),
	}, nil
}

func sendMessage(
	ctx context.Context, c call, requested string, draft messageDraft, now time.Time,
) (postResult, worktreeReport, error) {
	if err := validateMessage(draft); err != nil {
		return postResult{}, worktreeReport{}, err
	}
	a, err := messageActor(ctx, c)
	if err == nil && (draft.kind == kindDone || draft.asMember) && a.role == roleOperator {
		a, err = selectedReporter(ctx, c, a)
		if err == nil && draft.asMember && a.role == roleOperator {
			err = invalid(fieldAsMember, "Select a member session")
		}
	}
	if err != nil {
		return postResult{}, worktreeReport{}, err
	}
	if err := authorizeMessage(a, draft.kind); err != nil {
		return postResult{}, worktreeReport{}, err
	}
	a.swarmID, err = resolveSwarm(a, requested)
	if err != nil {
		return postResult{}, worktreeReport{}, err
	}
	draft.author, draft.role = a.name, a.role
	worktree, err := prepareReport(ctx, c, a, &draft)
	if err != nil {
		return postResult{}, worktreeReport{}, err
	}
	return dispatchMessage(ctx, c, a, draft, worktree, now)
}

func messageActor(ctx context.Context, c call) (actor, error) {
	a, err := c.actor(ctx)
	if err != nil || a.memberState != stateAdding {
		return a, err
	}
	// The first turn can call a tool before the add handler records admission.
	unlock, err := c.db.lockLifecycle(ctx, a.swarmID)
	if err != nil {
		return a, err
	}
	defer unlock()
	return c.actor(ctx)
}

// Only a member can finish an assignment. A report from the CLI for a selected member
// session belongs to that member, and so does a post with as_member.
func selectedReporter(ctx context.Context, c call, operator actor) (actor, error) {
	member, err := lookupSession(ctx, c.db, c.subject)
	if err != nil || (member.role != roleMember && member.role != roleHelper) {
		return operator, err
	}
	member.selectedByOperator = true
	return member, nil
}

func prepareReport(ctx context.Context, c call, a actor, draft *messageDraft) (worktreeReport, error) {
	if draft.kind == kindDone {
		draft.requestID = generationPrefix(a.restarts) + "done:" + draft.requestID
		if _, found, err := lookupPost(ctx, c.db, a.swarmID, *draft); err != nil || found {
			return worktreeReport{}, err
		}
		return readWorktreeReport(ctx, c, a)
	}
	draft.requestID = generationPrefix(a.restarts) + "post:" + draft.requestID
	return worktreeReport{}, nil
}

func dispatchMessage(
	ctx context.Context, c call, a actor, draft messageDraft, worktree worktreeReport, now time.Time,
) (postResult, worktreeReport, error) {
	captures, releaseCaptures, err := prepareCaptures(ctx, c, a, draft)
	if err != nil {
		return postResult{}, worktreeReport{}, err
	}
	unlock, err := c.db.lockLifecycle(ctx, a.swarmID)
	if err != nil {
		if releaseCaptures != nil {
			releaseCaptures(false)
		}
		return postResult{}, worktreeReport{}, err
	}
	defer unlock()
	var receipt postReceipt
	var reserved []int64
	err = c.db.write(ctx, func(tx *sql.Tx) error {
		var err error
		if err := a.checkSession(ctx, tx); err != nil {
			return err
		}
		receipt, reserved, err = recordPost(ctx, tx, a, draft, captures, worktree, now)
		return err
	})
	if releaseCaptures != nil {
		releaseCaptures(err == nil && receipt.created)
	}
	if err != nil {
		return postResult{}, worktreeReport{}, err
	}
	deliveryCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), c.db.limits().wakeBatch)
	defer cancel()
	for _, id := range reserved {
		if deliveryCtx.Err() != nil {
			break
		}
		if err := deliverWake(deliveryCtx, c, id, promptPending); err != nil {
			slog.WarnContext(ctx, "Swarm wake dispatch interrupted", "wake_id", id, "error", err)
		}
	}
	if err := sendWakeNotice(deliveryCtx, c, a.swarmID, now); err != nil {
		slog.WarnContext(ctx, "Swarm lead notice interrupted", "swarm_id", a.swarmID, "error", err)
	}
	result, err := readPostOutcome(ctx, c.db, receipt)
	if err == nil {
		result.UnreadMentions, err = unreadMentions(ctx, c.db, a)
	}
	return result, receipt.Worktree, err
}

func validateMessage(draft messageDraft) error {
	field := fieldText
	if draft.kind == kindDone {
		field = fieldSummary
	}
	switch {
	case strings.TrimSpace(draft.body) == "":
		return invalid(field, "provide a message")
	case len(draft.body) > maxMessageBytes:
		return tooLarge(field, "bytes", maxMessageBytes, len(draft.body))
	}
	if err := validateHeadline(draft.headline); err != nil {
		return err
	}
	return requireRequestID(draft.requestID)
}

func authorizeMessage(a actor, kind string) error {
	if a.role == roleReader || (kind == kindDone && (a.role == roleLead || a.role == roleOperator)) {
		required := "a swarm participant or the operator"
		if kind == kindDone {
			required = "a member or helper (the lead can use ext__swarm__finish)"
		}
		return forbidden(required)
	}
	if a.role != roleOperator && a.memberState != stateLive {
		return failure("not_a_participant", "This action requires a live swarm participant.", nil)
	}
	return nil
}
