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
	"github.com/compozy/compozy/internal/store"
)

type scheduledRequests struct {
	mobilepush.ReminderStore
	rows   []store.RequestReminder
	events []mobilepush.Event
	fail   bool
	reads  int
	now    time.Time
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
	q.now = w.Now
	limits := [3]int64{w.Now.Unix(), w.FirstLimit, w.SecondLimit}
	return slices.DeleteFunc(slices.Clone(q.rows), func(r store.RequestReminder) bool {
		return r.EventID == "" && r.DueAt.Unix() > limits[r.Step]
	}), nil
}

func (q *scheduledRequests) ClaimReminders(
	_ context.Context,
	event string,
	rows []store.RequestReminder,
) (bool, error) {
	for i, r := range q.rows {
		for _, claim := range rows {
			if r.Step == claim.Step && r.RequestID == claim.RequestID {
				if q.rows[i].EventID == "" {
					q.rows[i].ClaimedAt = q.now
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
