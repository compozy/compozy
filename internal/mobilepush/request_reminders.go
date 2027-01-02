package mobilepush

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/store"
)

// ReminderStore makes the entire group recoverable with one relay identity.
type ReminderStore interface {
	ReminderCandidates(context.Context, store.ReminderWindow) ([]store.RequestReminder, error)
	ClaimReminders(context.Context, string, []store.RequestReminder, time.Time) (bool, error)
	ConfirmReminder(context.Context, string) error
	SkipReminders(context.Context, []store.RequestReminder) error
	PruneReminderHistory(context.Context, time.Time) error
}

const reminderCredential = "credential"
const reminderGroupWindow = 5 * time.Minute

// Stop retries before the relay forgets a receipt that the daemon did not receive.
const reminderRetryWindow = 23 * time.Hour

type reminderSchedule struct {
	now     time.Time
	offsets [3]time.Duration
	steps   int
	quiet   bool
}

func newReminderSchedule(now time.Time, cfg config.RemotePushConfig) (reminderSchedule, error) {
	schedule := reminderSchedule{now: now, steps: len(cfg.ReminderDelays)}
	defaults := [3]time.Duration{0, 15 * time.Minute, 4 * time.Hour}
	if schedule.steps > 2 {
		return schedule, errors.New("mobilepush: at most two reminders are supported")
	}
	for i, raw := range cfg.ReminderDelays {
		delay, err := time.ParseDuration(raw)
		if err != nil {
			return schedule, err
		}
		schedule.offsets[i+1] = delay - defaults[i+1]
	}
	if cfg.QuietHours != "" {
		// Compare local clock minutes on every sweep. Adding 24 hours would drift at a DST transition.
		start, end, _ := strings.Cut(cfg.QuietHours, "-")
		clock := now.Format("15:04")
		schedule.quiet = clock >= start && clock < end
		if start > end {
			schedule.quiet = clock >= start || clock < end
		}
	}
	return schedule, nil
}

func (s reminderSchedule) window() store.ReminderWindow {
	limit := func(step int) int64 {
		if step > s.steps || s.quiet {
			return -1
		}
		return s.now.Add(reminderGroupWindow - s.offsets[step]).Unix()
	}
	return store.ReminderWindow{Now: s.now, FirstLimit: limit(1), SecondLimit: limit(2)}
}

// SendReminders runs one sweep. The caller supplies the operator's local clock.
// A temporary failure leaves the event in sending for a retry with the same ID.
func SendReminders(ctx context.Context, db ReminderStore, now time.Time, computer remoteproto.ComputerID,
	cfg config.RemotePushConfig, send func(context.Context, Event) error) error {
	return new(reminderSweep).send(ctx, db, now, computer, cfg, send)
}

type reminderSweep struct {
	pendingRequest bool
	stampFirst     func(*Event, time.Time)
	watched        func(string) bool
	next           time.Time
}

func (pass *reminderSweep) wakeAt(deadline time.Time) {
	if deadline.Before(pass.next) {
		pass.next = deadline
	}
}

func (pass *reminderSweep) send(ctx context.Context, db ReminderStore, now time.Time, computer remoteproto.ComputerID,
	cfg config.RemotePushConfig, send func(context.Context, Event) error) error {
	if db == nil || !cfg.Enabled || computer == "" {
		return nil
	}
	schedule, err := newReminderSchedule(now, cfg)
	if err != nil {
		return err
	}
	rows, err := db.ReminderCandidates(ctx, schedule.window())
	if err != nil {
		return err
	}
	batches, skip := schedule.plan(rows, pass)
	if len(skip) > 0 {
		if err := db.SkipReminders(ctx, skip); err != nil {
			return err
		}
	}
	var failures []error
	for _, batch := range batches {
		if err := ctx.Err(); err != nil {
			return err
		}
		event := reminderEvent(batch, computer, now)
		pass.stampNotice(&batch[0], &event, now)
		claimed, err := db.ClaimReminders(ctx, event.EventID, batch, now)
		if err != nil {
			failures = append(failures, err)
			continue
		}
		if !claimed {
			pass.pendingRequest = true
			pass.wakeAt(now.Add(time.Second))
			continue
		}
		if err := send(ctx, event); err != nil {
			if errors.Is(err, errNoRecipients) || !retryable(err) {
				// A terminal refusal is not a receipt. Retire this step without marking it sent.
				for i := range batch {
					batch[i].EventID = event.EventID
				}
				if skipErr := db.SkipReminders(ctx, batch); skipErr != nil {
					failures = append(failures, skipErr)
				}
				continue
			}
			failures = append(failures, err)
			continue
		}
		if err := db.ConfirmReminder(ctx, event.EventID); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

// Only a new first notice enters the session alert window. Retries use the
// decision saved with their event ID, even after the emitter restarts.
func (pass *reminderSweep) stampNotice(row *store.RequestReminder, event *Event, now time.Time) {
	if pass.stampFirst != nil && firstSessionNotice(row) {
		pass.stampFirst(event, now)
		row.Silent = event.Silent
	}
}

type reminderIdentity struct{ kind, id string }
type reminderGroup struct {
	silent     bool
	profile    string
	credential bool
}

// Keep the first alert within the replay window. A retry must also end
// before the relay expires its deduplication receipt.
func (s reminderSchedule) expiredAlert(row *store.RequestReminder) bool {
	age := s.now.Sub(row.DueAt)
	if row.Step == 0 && !strings.HasSuffix(row.Kind, "_resolved") {
		return age >= ReplayWindow
	}
	// Older claims have no timestamp. Keep their original retry limit.
	if !row.ClaimedAt.IsZero() {
		age = s.now.Sub(row.ClaimedAt)
	}
	return row.EventID != "" && age > reminderRetryWindow
}

func firstSessionNotice(row *store.RequestReminder) bool {
	return row.Step == 0 && row.EventID == "" && (row.Kind == "approval" || row.Kind == "question")
}

func (pass *reminderSweep) deferWatched(now time.Time, row *store.RequestReminder) bool {
	if !firstSessionNotice(row) || pass.watched == nil {
		return false
	}
	deadline := row.DueAt.Add(watchedDelay)
	if !now.Before(deadline) || !pass.watched(row.SessionID) {
		return false
	}
	pass.pendingRequest = true
	pass.wakeAt(deadline)
	return true
}

// Prefer a committed retry. Otherwise only the latest overdue step survives sleep.
func (s reminderSchedule) plan(
	rows []store.RequestReminder,
	pass *reminderSweep,
) ([][]store.RequestReminder, []store.RequestReminder) {
	chosen := make(map[reminderIdentity]store.RequestReminder)
	var skip, future []store.RequestReminder
	for _, row := range rows {
		if row.Step > 0 && (s.quiet || row.Step > s.steps) {
			continue
		}
		row.DueAt = row.DueAt.Add(s.offsets[row.Step])
		if s.expiredAlert(&row) {
			skip = append(skip, row)
			continue
		}
		if pass.deferWatched(s.now, &row) {
			continue
		}
		if row.EventID == "" && row.DueAt.After(s.now) {
			pass.wakeAt(row.DueAt)
			future = append(future, row)
			continue
		}
		key := reminderIdentity{row.Kind, row.RequestID}
		prev, ok := chosen[key]
		if !ok {
			chosen[key] = row
			continue
		}
		if prev.EventID != "" {
			// Keep later steps available if the committed attempt fails permanently.
			pass.wakeAt(s.now.Add(time.Second))
			continue
		}
		if row.EventID == "" && prev.Step > row.Step {
			skip = append(skip, row)
		} else {
			skip = append(skip, prev)
			chosen[key] = row
		}
	}
	candidates := slices.DeleteFunc(future, func(r store.RequestReminder) bool {
		_, pending := chosen[reminderIdentity{r.Kind, r.RequestID}]
		return pending
	})
	for _, row := range chosen {
		candidates = append(candidates, row)
	}
	slices.SortFunc(candidates, func(a, b store.RequestReminder) int {
		return cmp.Or(
			a.DueAt.Compare(b.DueAt),
			strings.Compare(a.Kind, b.Kind),
			strings.Compare(a.RequestID, b.RequestID),
		)
	})
	return s.group(candidates), skip
}

func (s reminderSchedule) group(candidates []store.RequestReminder) [][]store.RequestReminder {
	groups := make(map[reminderGroup]int)
	retries := make(map[string]int)
	var batches [][]store.RequestReminder
	for _, row := range candidates {
		if row.EventID != "" {
			if i, ok := retries[row.EventID]; ok {
				batches[i] = append(batches[i], row)
				continue
			}
			retries[row.EventID] = len(batches)
		} else if row.Step != 0 {
			// A credential only goes to phones with a credential key.
			key := reminderGroup{profile: row.ProfileID, credential: row.Kind == reminderCredential, silent: row.Silent}
			if i, ok := groups[key]; ok &&
				(!row.DueAt.After(s.now) || row.DueAt.Sub(batches[i][0].DueAt) <= reminderGroupWindow) {
				batches[i] = append(batches[i], row)
				continue
			}
			groups[key] = len(batches)
		}
		batches = append(batches, []store.RequestReminder{row})
	}
	// Wait for the last member's deadline. No reminder is sent early.
	return slices.DeleteFunc(batches, func(rows []store.RequestReminder) bool {
		return rows[0].EventID == "" && rows[len(rows)-1].DueAt.After(s.now)
	})
}

func reminderEvent(batch []store.RequestReminder, computer remoteproto.ComputerID, now time.Time) Event {
	due := batch[len(batch)-1].DueAt
	// Live delay changes can reorder a mixed-step retry. Keep its original link.
	for i := range batch {
		if batch[i].DeliveryRequestID == batch[i].RequestID {
			batch[0], batch[i] = batch[i], batch[0]
			break
		}
	}
	first := batch[0]
	if first.Kind == reminderCredential {
		// Keep the original deadline on retries. Renew only a reminder, never the first alert.
		if age := now.Sub(due); age >= 0 {
			now = due.Add(age / ReplayWindow * ReplayWindow)
		}
	}
	event := Event{
		ComputerID:  computer,
		Silent:      first.Silent,
		GroupKey:    GroupKey(computer, first.SessionID),
		Kind:        KindNeedsYou,
		ProfileID:   first.ProfileID,
		SessionID:   first.SessionID,
		WorkspaceID: first.WorkspaceID,
		RequestID:   first.RequestID,
		Attempt:     first.Step,
		credential:  first.Kind == reminderCredential,
		Seq:         now.UnixMilli(),
		Title:       sessionTitle(first.SessionName, first.AgentName),
		ExpiresAt:   now.Add(remoteproto.PushDeliveryLifetime),
	}
	if len(batch) > 1 {
		event.Title += " (" + strconv.Itoa(len(batch)) + ")"
	} else if first.Step == 0 && !event.credential {
		event.Body = truncate(first.RequestTitle, BodyMaxBytes)
	}
	sourceID := first.RequestID
	if strings.HasSuffix(first.Kind, "_resolved") {
		event.Kind, event.Silent, event.Title = KindResolved, true, ""
	} else if first.Step > 0 {
		sourceID += "#" + strconv.Itoa(first.Step)
	}
	event.EventID = cmp.Or(first.EventID, EventID(computer, event.Kind, sourceID))
	for _, row := range batch {
		member := row.ReminderMember
		member.Kind = strings.TrimSuffix(member.Kind, "_resolved")
		event.ReminderMembers = append(event.ReminderMembers, member)
	}
	return event
}
