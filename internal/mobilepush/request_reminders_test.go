package mobilepush_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/mobilepush"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/store"
)

type scheduledRequests struct {
	mobilepush.ReminderStore
	rows   []store.RequestReminder
	events []mobilepush.Event
	fail   bool
	reads  int
}

func (*scheduledRequests) PruneReminderHistory(context.Context, time.Time) error { return nil }

func (q *scheduledRequests) open(id string, at time.Time) {
	member := store.ReminderMember{
		Kind: "question", ProfileID: store.DefaultProfileID, SessionID: pushSession, RequestID: id,
	}
	for step, delay := range []time.Duration{0, 15 * time.Minute, 4 * time.Hour} {
		q.rows = append(q.rows, store.RequestReminder{
			ReminderMember: member,
			DueAt:          at.Add(delay),
			Step:           step,
		})
	}
}

func (q *scheduledRequests) ReminderCandidates(
	_ context.Context,
	w store.ReminderWindow,
) ([]store.RequestReminder, error) {
	q.reads++
	limits := [3]int64{w.Now.Unix(), w.FirstLimit, w.SecondLimit}
	return slices.DeleteFunc(slices.Clone(q.rows), func(r store.RequestReminder) bool {
		return r.EventID == "" && r.DueAt.Unix() > limits[r.Step]
	}), nil
}

func (q *scheduledRequests) ClaimReminders(
	_ context.Context,
	event string,
	rows []store.RequestReminder,
	at time.Time,
) (bool, error) {
	for i, r := range q.rows {
		for _, claim := range rows {
			if r.Step == claim.Step && r.RequestID == claim.RequestID {
				if q.rows[i].EventID == "" {
					q.rows[i].ClaimedAt = at
				}
				q.rows[i].EventID = event
				q.rows[i].Silent = claim.Silent
			}
		}
	}
	return true, nil
}

func (q *scheduledRequests) SkipReminders(_ context.Context, rows []store.RequestReminder) error {
	q.rows = slices.DeleteFunc(q.rows, func(r store.RequestReminder) bool {
		return slices.ContainsFunc(
			rows,
			func(skip store.RequestReminder) bool { return r.Step == skip.Step && r.RequestID == skip.RequestID },
		)
	})
	return nil
}

func (q *scheduledRequests) ConfirmReminder(_ context.Context, event string) error {
	q.rows = slices.DeleteFunc(q.rows, func(r store.RequestReminder) bool { return r.EventID == event })
	return nil
}

func (q *scheduledRequests) sweep(t *testing.T, now time.Time, cfg config.RemotePushConfig, want int) {
	t.Helper()
	err := mobilepush.SendReminders(
		t.Context(),
		q,
		now,
		pushComputer,
		cfg,
		func(_ context.Context, e mobilepush.Event) error {
			q.events = append(q.events, e)
			if q.fail {
				return errors.New("lost relay response")
			}
			return nil
		},
	)
	if (err != nil) != q.fail || len(q.events) != want {
		t.Fatalf("at %v got %d events, want %d, error %v", now, len(q.events), want, err)
	}
}

func TestRequestReminderSchedule(t *testing.T) {
	start := time.Date(2026, time.January, 12, 10, 0, 0, 0, time.UTC)
	cfg := config.DefaultRemoteConfig().Push
	cfg.Enabled = true
	cfg.QuietHours = ""
	t.Run("Should count the retry window from the first attempt after sleep", func(t *testing.T) {
		wake := start.Add(28 * time.Hour)
		for _, delay := range []time.Duration{time.Second, 20 * time.Hour} {
			q := &scheduledRequests{fail: true}
			q.open("delayed", start)
			q.sweep(t, wake, cfg, 1)
			q.fail = delay > time.Second
			q.sweep(t, wake.Add(delay), cfg, 2)
			if q.events[0].Attempt != 2 || q.events[0].EventID == "" || q.events[0].EventID != q.events[1].EventID {
				t.Fatalf("retry changed the event: %+v", q.events)
			}
			q.fail = false
			q.sweep(t, wake.Add(24*time.Hour), cfg, 2)
		}
	})
	t.Run("first notice uses the request title", func(t *testing.T) {
		q := new(scheduledRequests)
		q.open("one", start)
		q.rows[0].RequestTitle = "Which branch?"
		q.sweep(t, start, cfg, 1)
		if q.events[0].Body != "Which branch?" {
			t.Fatalf("first alert body = %q", q.events[0].Body)
		}
	})
	t.Run("Should transfer a shared link silently and keep a new reminder audible", func(t *testing.T) {
		q := new(scheduledRequests)
		q.open("transfer", start)
		q.open("new", start)
		q.rows[1].Silent = true
		q.sweep(t, start.Add(15*time.Minute), cfg, 2)
		if q.events[0].RequestID != "new" || q.events[0].Silent ||
			q.events[1].RequestID != "transfer" || !q.events[1].Silent {
			t.Fatalf("mixed transfer and new reminder = %+v", q.events)
		}
	})
	t.Run("quiet hours release mixed steps together", func(t *testing.T) {
		q := new(scheduledRequests)
		quiet := cfg
		quiet.QuietHours = "22:00-08:00"
		morning := start.Add(-2 * time.Hour)
		for i, at := range []time.Time{morning.Add(-9 * time.Hour), morning.Add(-7 * time.Hour), morning.Add(-2 * time.Hour)} {
			q.open([]string{"one", "two", "three"}[i], at)
			q.sweep(t, at, quiet, i+1)
		}
		q.sweep(t, morning.Add(-time.Minute), quiet, 3)
		q.sweep(t, morning, quiet, 4)
		e := q.events[3]
		if len(e.ReminderMembers) != 3 || !strings.HasSuffix(e.Title, " (3)") {
			t.Fatalf("group at quiet hours end = %+v", e)
		}
		q.sweep(t, morning.Add(time.Minute), quiet, 4)
	})
	t.Run("a lost initial receipt cannot suppress the next reminder", func(t *testing.T) {
		q := new(scheduledRequests)
		q.open("one", start)
		q.fail = true
		q.sweep(t, start, cfg, 1)
		q.fail = false
		q.sweep(t, start.Add(15*time.Minute), cfg, 2)
		if q.events[1].Attempt != 1 || len(q.rows) != 1 || q.rows[0].Step != 2 {
			t.Fatalf("remaining reminders = %+v, alerts = %+v", q.rows, q.events)
		}
	})
	t.Run("a withdrawal stops before the relay forgets the event", func(t *testing.T) {
		q := new(scheduledRequests)
		q.open("one", start)
		q.rows = q.rows[:1]
		q.rows[0].Kind = "approval_resolved"
		q.fail = true
		q.sweep(t, start, cfg, 1)
		q.fail = false
		q.sweep(t, start.Add(24*time.Hour), cfg, 1)
		if len(q.rows) != 0 {
			t.Fatal("expired withdrawal remains in the queue")
		}
	})
	t.Run("two deadlines from creation", func(t *testing.T) {
		q := new(scheduledRequests)
		q.open("one", start)
		q.sweep(t, start, cfg, 1)
		q.sweep(t, start.Add(15*time.Minute-time.Second), cfg, 1)
		q.sweep(t, start.Add(15*time.Minute), cfg, 2)
		q.sweep(t, start.Add(4*time.Hour), cfg, 3)
		q.sweep(t, start.Add(10*time.Hour), cfg, 3)
		for i, e := range q.events {
			if e.Attempt != i || e.Kind != mobilepush.KindNeedsYou || i > 0 && q.events[i-1].EventID == e.EventID {
				t.Fatalf("step %d: %+v", i, e)
			}
		}
	})
	t.Run("group survives a lost receipt", func(t *testing.T) {
		q := new(scheduledRequests)
		q.open("one", start)
		q.open("two", start.Add(5*time.Minute))
		q.sweep(t, start.Add(5*time.Minute), cfg, 2)
		q.sweep(t, start.Add(15*time.Minute), cfg, 2)
		q.fail = true
		q.sweep(t, start.Add(20*time.Minute), cfg, 3)
		q.fail = false
		q.sweep(t, start.Add(21*time.Minute), cfg, 4)
		if len(q.events[2].ReminderMembers) != 2 || q.events[2].EventID != q.events[3].EventID {
			t.Fatalf("retry changed the group: %+v", q.events)
		}
		q.sweep(t, start.Add(22*time.Minute), cfg, 4)
	})
	t.Run("push off and sleep", func(t *testing.T) {
		q := new(scheduledRequests)
		q.open("one", start)
		disabled := cfg
		disabled.Enabled = false
		q.sweep(t, start, disabled, 0)
		if len(q.rows) != 3 {
			t.Fatal("disabled push consumed a request")
		}
		q.sweep(t, start.Add(10*time.Hour), cfg, 1)
		q.sweep(t, start.Add(11*time.Hour), cfg, 1)
		if q.events[0].Attempt != 2 {
			t.Fatal("expected only the latest reminder")
		}
	})
	t.Run("live delay change", func(t *testing.T) {
		q := new(scheduledRequests)
		q.open("one", start)
		q.sweep(t, start, cfg, 1)
		changed := cfg
		changed.ReminderDelays = []string{"7m"}
		q.sweep(t, start.Add(7*time.Minute), changed, 2)
		q.sweep(t, start.Add(5*time.Hour), changed, 2)
	})
}

func TestReminderQuietHours(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.DefaultRemoteConfig().Push
	cfg.Enabled = true
	cfg.QuietHours = "22:00-08:00"
	for _, night := range []time.Time{
		time.Date(2026, time.March, 7, 23, 55, 0, 0, loc),
		time.Date(2026, time.October, 31, 23, 55, 0, 0, loc),
	} {
		q := new(scheduledRequests)
		q.open("one", night)
		q.sweep(t, night, cfg, 1)
		morning := time.Date(night.Year(), night.Month(), night.Day()+1, 8, 0, 0, 0, loc)
		q.sweep(t, night.Add(15*time.Minute), cfg, 1)
		q.sweep(t, morning.Add(-time.Minute), cfg, 1)
		q.sweep(t, morning, cfg, 2)
		q.sweep(t, morning.Add(time.Minute), cfg, 2)
	}
}

// The store survives a new emitter. The relay records attempts, including a lost reply.
type noticeQueue struct {
	pending         []store.NoticePush
	stopBeforeClaim bool
	reasons         map[string]string
}

func (q *noticeQueue) add(id string, at time.Time) {
	q.pending = append(q.pending, store.NoticePush{ID: id, Kind: "direct", SessionID: pushSession,
		CollapseID: pushSession, ProfileID: store.DefaultProfileID, CreatedAt: at, Title: "Review"})
}

func (q *noticeQueue) NoticeCandidates(context.Context) ([]store.NoticePush, error) {
	return slices.Clone(q.pending), nil
}

func (q *noticeQueue) ClaimNotices(_ context.Context, rows []store.NoticePush, id string, at time.Time) (bool, error) {
	if q.stopBeforeClaim {
		return false, context.Canceled
	}
	for i := range q.pending {
		r := &q.pending[i]
		if slices.ContainsFunc(rows, func(row store.NoticePush) bool { return row.ID == r.ID }) && r.EventID == "" {
			r.EventID = id
			r.ClaimedAt = at
		}
	}
	return true, nil
}

func (q *noticeQueue) FinishNotices(_ context.Context, rows []store.NoticePush, reason string,
	summary *store.NoticePush, _ time.Time) error {
	if q.reasons == nil {
		q.reasons = make(map[string]string)
	}
	for i := range rows {
		q.reasons[rows[i].ID] = reason
	}
	q.pending = slices.DeleteFunc(q.pending, func(r store.NoticePush) bool { _, done := q.reasons[r.ID]; return done })
	if summary != nil {
		q.pending = append(q.pending, *summary)
	}
	return nil
}

func (q *noticeQueue) restart(f *pushFixture, now time.Time) *mobilepush.Emitter {
	if f.reminders == nil {
		f.reminders = &scheduledRequests{}
	}
	return mobilepush.NewEmitter(mobilepush.Options{
		Reminders: f.reminders, Notices: q, Eligibility: f.phones, Relay: f.relay, Config: f.settings,
		Now: func() time.Time { return now }, Watched: f.watched,
	})
}

func TestNoticeDelivery(t *testing.T) { // UT-023
	t.Parallel()
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	t.Run("Should send a question first and combine notices after a restart", func(t *testing.T) {
		t.Parallel()
		f := newPushFixture()
		requests := &scheduledRequests{}
		requests.open(pushRequest, now)
		f.reminders = requests
		q := new(noticeQueue)
		q.add("a", now)
		q.add("b", now)
		if err := q.restart(f, now).DispatchReminders(t.Context()); err != nil {
			t.Fatal(err)
		}
		if err := q.restart(f, now).DispatchReminders(t.Context()); err != nil {
			t.Fatal(err)
		}
		sent := f.relay.requests()
		if len(sent) != 2 || sent[0].Kind != "needs_you" || sent[1].Kind != "notice" || sent[1].RequestID != "" ||
			sent[1].EventID != wantEventID("notice", "a") || sent[1].SessionID != pushSession || len(q.pending) != 0 {
			t.Fatalf("delivery = %+v, pending = %+v", sent, q.pending)
		}
	})
	t.Run("Should retry the same claim even when a session stays on screen", func(t *testing.T) {
		t.Parallel()
		f := newPushFixture()
		f.watched = func(string) bool { return true }
		q := new(noticeQueue)
		q.add("a", now)
		f.relay.fail(context.DeadlineExceeded)
		if err := q.restart(f, now).DispatchReminders(t.Context()); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal(err)
		}
		if len(q.pending) != 1 || q.pending[0].EventID != wantEventID("notice", "a") {
			t.Fatal(q.pending)
		}
		f.relay.fail(nil)
		if err := q.restart(f, now.Add(time.Minute)).DispatchReminders(t.Context()); err != nil {
			t.Fatal(err)
		}
		sent := f.relay.requests()
		if len(sent) != 2 || sent[0].EventID != sent[1].EventID || len(q.pending) != 0 {
			t.Fatal(sent, q.pending)
		}
	})
	t.Run("Should delay ordinary notices and send an urgent notice during quiet hours", func(t *testing.T) {
		t.Parallel()
		f := newPushFixture()
		q := new(noticeQueue)
		at := now.Add(11 * time.Hour)
		q.add("ordinary", at)
		q.add("urgent", at)
		q.pending[1].Urgent = true
		if err := q.restart(f, at).DispatchReminders(t.Context()); err != nil {
			t.Fatal(err)
		}
		sent := f.relay.requests()
		if len(sent) != 1 || sent[0].EventID != wantEventID("notice", "urgent") || len(q.pending) != 1 {
			t.Fatal(sent, q.pending)
		}
		if err := q.restart(f, at.Add(10*time.Hour)).DispatchReminders(t.Context()); err != nil {
			t.Fatal(err)
		}
		if len(f.relay.requests()) != 2 || len(q.pending) != 0 {
			t.Fatal(q.pending)
		}
	})
	for _, reason := range []string{"disabled", "no_phone", "muted", "receipt_expired"} {
		t.Run("Should cancel a notice for "+reason, func(t *testing.T) {
			t.Parallel()
			f := newPushFixture()
			q := new(noticeQueue)
			q.add("a", now)
			switch reason {
			case "disabled":
				f.settings.Notices = false
			case "no_phone":
				f.phones.recipients = nil
			case "muted":
				q.pending[0].Muted = true
			case "receipt_expired":
				q.pending[0].EventID = "lost"
				q.pending[0].ClaimedAt = now.Add(-31 * 24 * time.Hour)
			}
			if err := q.restart(f, now).DispatchReminders(t.Context()); err != nil {
				t.Fatal(err)
			}
			if len(f.relay.requests()) != 0 || q.reasons["a"] != reason {
				t.Fatal(q.reasons)
			}
		})
	}
	t.Run("Should save only missing phones and retry the same summary after a lost answer", func(t *testing.T) {
		t.Parallel()
		f := newPushFixture()
		f.phones.recipients = append(f.phones.recipients, mobilepush.Recipient{DeviceID: "other"})
		f.phones.recipients = append(f.phones.recipients, mobilepush.Recipient{DeviceID: "uncertain"})
		q := new(noticeQueue)
		q.add("a", now)
		q.add("b", now)
		f.relay.fail(context.DeadlineExceeded)
		if err := q.restart(f, now).DispatchReminders(t.Context()); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal(err)
		}
		f.relay.outcomes = []remoteproto.PushDeviceOutcome{
			{DeviceID: "dev_phone", State: remoteproto.PushStateProviderAccepted},
			{DeviceID: "other", State: remoteproto.PushStateDropped, Reason: remoteproto.PushReasonExpired},
			{DeviceID: "uncertain", State: remoteproto.PushStateDropped, Reason: remoteproto.PushReasonDeliveryUnknown},
		}
		later := now.Add(25 * time.Hour)
		q.stopBeforeClaim = true
		if err := q.restart(f, later).DispatchReminders(t.Context()); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		if len(q.pending) != 1 || q.pending[0].Kind != "summary" || len(q.pending[0].Recipients) != 1 ||
			q.pending[0].Recipients["other"] != 2 || q.pending[0].EventID != "" {
			t.Fatal(q.pending)
		}
		q.stopBeforeClaim = false
		if err := q.restart(f, later).DispatchReminders(t.Context()); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal(err)
		}
		f.relay.fail(nil)
		if err := q.restart(f, later.Add(time.Minute)).DispatchReminders(t.Context()); err != nil {
			t.Fatal(err)
		}
		sent := f.relay.requests()
		if len(sent) != 3 || sent[1].EventID == sent[0].EventID || sent[1].EventID != sent[2].EventID ||
			len(sent[2].Envelopes) != 1 || sent[2].Envelopes[0].DeviceID != "other" || len(q.pending) != 0 {
			t.Fatal(sent)
		}
	})
	t.Run("Should count unclaimed and unknown notices once per session", func(t *testing.T) {
		t.Parallel()
		f := newPushFixture()
		q := new(noticeQueue)
		q.add("before-send", now)
		q.pending[0].EventID = "claimed"
		q.pending[0].ClaimedAt = now
		q.add("unclaimed", now)
		q.add("another", now)
		q.pending[2].SessionID = "second"
		q.stopBeforeClaim = true
		later := now.Add(25 * time.Hour)
		if err := q.restart(f, later).DispatchReminders(t.Context()); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		if len(q.pending) != 2 || q.pending[0].Recipients["dev_phone"] != 2 ||
			q.pending[1].Recipients["dev_phone"] != 1 {
			t.Fatal(q.pending)
		}
		q.stopBeforeClaim = false
		if err := q.restart(f, later).DispatchReminders(t.Context()); err != nil {
			t.Fatal(err)
		}
		if sent := f.relay.requests(); len(sent) != 2 || sent[0].SessionID == sent[1].SessionID {
			t.Fatal(sent)
		}
	})
	t.Run("Should send a later revision of a seen card", func(t *testing.T) {
		t.Parallel()
		f := newPushFixture()
		q := new(noticeQueue)
		q.add("card:r:1", now)
		q.pending[0].Kind, q.pending[0].CollapseID = "card", "card:r"
		if err := q.FinishNotices(t.Context(), slices.Clone(q.pending), "seen", nil, now); err != nil {
			t.Fatal(err)
		}
		q.add("card:r:2", now)
		q.pending[0].Kind, q.pending[0].CollapseID = "card", "card:r"
		if err := q.restart(f, now).DispatchReminders(t.Context()); err != nil {
			t.Fatal(err)
		}
		sent := f.relay.requests()
		if len(sent) != 1 || sent[0].EventID != wantEventID("notice", "card:r:2") ||
			sent[0].GroupKey != mobilepush.GroupKey(pushComputer, "notice:card:r") {
			t.Fatal(sent)
		}
	})
}
