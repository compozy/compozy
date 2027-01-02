package mobilepush

import (
	"cmp"
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/store"
)

// NoticeStore owns claims and the atomic replacement of old notices by a summary.
type NoticeStore interface {
	NoticeCandidates(context.Context) ([]store.NoticePush, error)
	ClaimNotices(context.Context, []store.NoticePush, string, time.Time) (bool, error)
	FinishNotices(context.Context, []store.NoticePush, string, *store.NoticePush, time.Time) error
}

func (e *Emitter) cancelPendingNotices(ctx context.Context, now time.Time, reason string) error {
	if e.notices == nil {
		return nil
	}
	rows, err := e.notices.NoticeCandidates(ctx)
	if err != nil || len(rows) == 0 {
		return err
	}
	return e.notices.FinishNotices(ctx, rows, reason, nil, now)
}

type noticeSweep struct {
	emitter  *Emitter
	now      time.Time
	computer remoteproto.ComputerID
	phones   []Recipient
	quiet    bool
	send     func(context.Context, Event) error
}

func (e *Emitter) sendNotices(ctx context.Context, now time.Time, computer remoteproto.ComputerID,
	cfg config.RemotePushConfig, send func(context.Context, Event) error) error {
	if e.notices == nil {
		return nil
	}
	if !cfg.Notices {
		return e.cancelPendingNotices(ctx, now, "disabled")
	}
	rows, err := e.notices.NoticeCandidates(ctx)
	if err != nil || len(rows) == 0 {
		return err
	}
	schedule, err := newReminderSchedule(now, cfg)
	if err != nil {
		return err
	}
	read, stop := context.WithTimeout(ctx, sendTimeout)
	phones, err := e.eligibility.Recipients(read, now)
	stop()
	if err != nil {
		return err
	}
	if len(phones) == 0 {
		return e.notices.FinishNotices(ctx, rows, "no_phone", nil, now)
	}
	pass := noticeSweep{emitter: e, now: now, computer: computer, phones: phones, quiet: schedule.quiet, send: send}
	return pass.dispatch(ctx, rows)
}

type noticeGroup struct {
	session, collapse, claim string
	summary                  bool
}

func (p *noticeSweep) eligible(ctx context.Context, rows []store.NoticePush) ([]store.NoticePush, error) {
	var pending, expired, muted []store.NoticePush
	for i := range rows {
		r := &rows[i]
		switch {
		case r.ProfileID != store.DefaultProfileID:
			continue
		case r.Muted:
			muted = append(muted, *r)
		case r.EventID != "" && p.now.Sub(r.ClaimedAt) >= remoteproto.PushNoticeRetention:
			expired = append(expired, *r)
		case r.SessionID != "" && (!p.quiet || r.Urgent):
			pending = append(pending, *r)
		}
	}
	if len(muted) > 0 {
		if err := p.emitter.notices.FinishNotices(ctx, muted, "muted", nil, p.now); err != nil {
			return nil, err
		}
	}
	if len(expired) > 0 {
		if err := p.emitter.notices.FinishNotices(ctx, expired, "receipt_expired", nil, p.now); err != nil {
			return nil, err
		}
	}
	return pending, nil
}

func (p *noticeSweep) dispatch(ctx context.Context, rows []store.NoticePush) error {
	pending, err := p.eligible(ctx, rows)
	if err != nil {
		return err
	}
	groups := make(map[noticeGroup]int)
	var batches [][]store.NoticePush
	overdue := make(map[string]bool)
	for i := range pending {
		r := &pending[i]
		if r.Kind != store.NoticePushSummary && p.now.Sub(r.CreatedAt) >= reminderRetryWindow {
			overdue[r.SessionID] = true
		}
	}
	for i := range pending {
		r := &pending[i]
		key := noticeGroup{session: r.SessionID, collapse: r.CollapseID, claim: r.EventID}
		switch {
		case r.Kind == store.NoticePushSummary:
			key.claim = r.ID
		case overdue[r.SessionID]:
			key = noticeGroup{session: r.SessionID, summary: true}
		}
		index, ok := groups[key]
		if !ok {
			index = len(batches)
			groups[key] = index
			batches = append(batches, nil)
		}
		batches[index] = append(batches[index], *r)
	}
	var failures []error
	for _, batch := range batches {
		if err := ctx.Err(); err != nil {
			return err
		}
		if overdue[batch[0].SessionID] && batch[0].Kind != store.NoticePushSummary {
			if err := p.summarize(ctx, batch); err != nil {
				failures = append(failures, err)
			}
		} else if err := p.deliver(ctx, batch); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

// Reconcile each event once. An absent receipt or a drop before delivery is the only safe reason to count it.
func (p *noticeSweep) missing(ctx context.Context, rows []store.NoticePush) (map[string]int, error) {
	known := make(map[string]map[remoteproto.DeviceID]bool)
	counts := make(map[string]int)
	for i := range rows {
		eventID := rows[i].EventID
		if eventID != "" && known[eventID] == nil {
			call, stop := context.WithTimeout(ctx, sendTimeout)
			outcome, err := p.emitter.relay.Outcome(call, eventID)
			stop()
			if err != nil {
				return nil, err
			}
			if outcome.EventID != eventID {
				return nil, errIncompleteReceipt
			}
			known[eventID] = make(map[remoteproto.DeviceID]bool)
			for _, result := range outcome.Results {
				known[eventID][result.DeviceID] = result.State != remoteproto.PushStateDropped ||
					result.Reason == remoteproto.PushReasonDeliveryUnknown
			}
		}
		for _, phone := range p.phones {
			if !known[eventID][phone.DeviceID] {
				counts[string(phone.DeviceID)]++
			}
		}
	}
	return counts, nil
}

func (p *noticeSweep) summarize(ctx context.Context, rows []store.NoticePush) error {
	counts, err := p.missing(ctx, rows)
	if err != nil {
		return err
	}
	if len(counts) == 0 {
		return p.emitter.notices.FinishNotices(ctx, rows, "already_delivered", nil, p.now)
	}
	id, err := store.NewID("")
	if err != nil {
		return err
	}
	first := &rows[0]
	summary := store.NoticePush{
		ID: "summary:" + id, Kind: store.NoticePushSummary, ProfileID: first.ProfileID, InstanceID: first.InstanceID,
		SessionID: first.SessionID, WorkspaceID: first.WorkspaceID, CollapseID: first.SessionID,
		CreatedAt: p.now, Recipients: counts, Urgent: first.Urgent,
	}
	for i := range rows {
		summary.Urgent = summary.Urgent && rows[i].Urgent
	}
	if err := p.emitter.notices.FinishNotices(ctx, rows, "summarized", &summary, p.now); err != nil {
		return err
	}
	return p.deliver(ctx, []store.NoticePush{summary})
}

func (p *noticeSweep) deliver(ctx context.Context, rows []store.NoticePush) error {
	r := &rows[0]
	eventID := cmp.Or(r.EventID, EventID(p.computer, KindNotice, r.ID))
	claimed, err := p.emitter.notices.ClaimNotices(ctx, rows, eventID, p.now)
	if err != nil || !claimed {
		return err
	}
	for i := range rows {
		rows[i].EventID = eventID
	}
	at := r.ClaimedAt
	if at.IsZero() {
		at = p.now
	}
	event := Event{
		Kind: KindNotice, NoticeID: r.ID, EventID: eventID, ComputerID: p.computer,
		SessionID: r.SessionID, ProfileID: r.ProfileID, WorkspaceID: r.WorkspaceID,
		GroupKey: GroupKey(p.computer, "notice:"+r.CollapseID), Seq: at.UnixMilli(),
		Title: truncate(r.Title, BodyMaxBytes), Body: truncate(r.Body, BodyMaxBytes),
		ExpiresAt: p.now.Add(remoteproto.PushDeliveryLifetime), noticeRecipients: r.Recipients,
	}
	if len(rows) > 1 {
		event.NoticeCount = len(rows)
		event.Title += " (" + strconv.Itoa(len(rows)) + ")"
		event.Body = ""
	}
	reason := ""
	if err := p.send(ctx, event); err != nil {
		switch {
		case errors.Is(err, errNoRecipients):
			reason = "no_phone"
		case retryable(err):
			return err
		default:
			reason = describe(err).Code
			p.emitter.reportFailure(ctx, event, reason)
		}
	}
	return p.emitter.notices.FinishNotices(ctx, rows, reason, nil, p.now)
}
