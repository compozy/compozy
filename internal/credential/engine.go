package credential

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/remoteproto"
)

type Engine struct {
	opts         Options
	notify       chan struct{}
	deliverWakes func(context.Context) error
	mu           sync.Mutex
	challenges   map[string]challenge
	retries      map[string]completion
}

var _ Service = (*Engine)(nil)

func New(opts Options) *Engine {
	if opts.Clock == nil {
		opts.Clock = time.Now
	}
	if opts.Limits == nil {
		opts.Limits = func() (time.Duration, time.Duration) { return 24 * time.Hour, 8 * time.Hour }
	}
	if opts.ComputerName == nil {
		opts.ComputerName = func() string { return LocalDeviceID }
	}
	if opts.HostedName == nil {
		opts.HostedName = func() string { return "" }
	}
	return &Engine{
		opts:       opts,
		notify:     make(chan struct{}, 1),
		challenges: make(map[string]challenge),
		retries:    make(map[string]completion),
	}
}
func newID(prefix string) string {
	var b [16]byte
	rand.Read(b[:])
	return prefix + base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b[:])
}
func (e *Engine) read(ctx context.Context, fn func(Reader, time.Time) error) error {
	return e.opts.Store.CredentialRead(ctx, e.opts.Clock, fn)
}

func (e *Engine) transact(ctx context.Context, fn func(Transaction, time.Time) error) error {
	return e.opts.Store.CredentialTransaction(ctx, e.opts.Clock, fn)
}

func (e *Engine) Publish(ctx context.Context, change Change) {
	if change.Request != nil {
		r := change.Request
		event := "credential.request.decided"
		switch r.Status {
		case RequestPending:
			event = "credential.request.created"
		case RequestExpired:
			event = "credential.request.expired"
		}
		slog.InfoContext(ctx, event, "request_id", r.RequestID, "session_id", r.SessionID, "status", r.Status)
		e.signalWorker()
	}
	if change.Use != nil {
		event := "credential.lease.failed"
		if change.Use.Result == "delivered" {
			event = "credential.lease.delivered"
		}
		slog.InfoContext(ctx, event, "use_id", change.Use.UseID, "error_code", change.Use.ErrorCode)
	}
	if e.opts.AfterCommit != nil {
		e.opts.AfterCommit(ctx, change)
	}
}

func (e *Engine) Sweep(ctx context.Context, boot bool, input string) (time.Time, error) {
	if !boot && input == "" {
		e.retry(ctx)
	}
	var next time.Time
	var due bool
	err := e.read(ctx, func(tx Reader, now time.Time) error {
		var err error
		next, err = tx.NextExpiry()
		if err != nil {
			return err
		}
		switch {
		case input != "":
			rows, err := tx.Open("", input, 0)
			due = len(rows) > 0
			return err
		case !next.IsZero() && !now.Before(next):
			due = true
		case boot:
			due, err = tx.RecoveryDue()
		}
		return err
	})
	if err != nil || !due {
		return next, err
	}
	return e.settleDue(ctx, boot, input)
}

func (e *Engine) settleDue(ctx context.Context, boot bool, input string) (time.Time, error) {
	var next time.Time
	var changes []Change
	err := e.transact(ctx, func(tx Transaction, now time.Time) error {
		if boot {
			if err := tx.Recover(); err != nil {
				return err
			}
		}
		due := now.Unix()
		if boot || input != "" {
			due = 0
		}
		rows, err := tx.Open("", input, due)
		if err != nil {
			return err
		}
		var closed []string
		for _, row := range rows {
			if now.Before(row.ExpiresAt) {
				if row.InputRequestID != "" && (boot || input != "") {
					closed = append(closed, row.RequestID)
				}
				continue
			}
			r, err := tx.Settle(row.RequestID, Decision{Status: RequestExpired, Actor: ActorSystem})
			if err != nil {
				return err
			}
			changes = append(changes, Change{Request: &r})
		}
		if len(closed) > 0 {
			canceled, err := tx.CancelRequests(closed, "prompt_closed")
			if err != nil {
				return err
			}
			changes = append(changes, canceled...)
		}
		next, err = tx.NextExpiry()
		return err
	})
	if err == nil {
		for _, c := range changes {
			e.Publish(ctx, c)
		}
	}
	return next, err
}

// CancelSessionRequests retires pending decisions before the session process exits.
func (e *Engine) CancelSessionRequests(ctx context.Context, id string) error {
	if id == "" {
		return ErrNotFound
	}
	var changes []Change
	err := e.transact(ctx, func(tx Transaction, _ time.Time) error {
		owner, err := tx.Session(id)
		if err != nil || owner.Pending == 0 || owner.Active {
			return err
		}
		rows, err := tx.Requests(
			Filter{Profile: owner.ProfileID, Session: id, Status: RequestPending, Limit: int(owner.Pending)},
			false,
		)
		if err != nil {
			return err
		}
		ids := make([]string, 0, len(rows))
		for _, row := range rows {
			ids = append(ids, row.RequestID)
		}
		changes, err = tx.CancelRequests(ids, "session_ended")
		return err
	})
	if err != nil {
		return err
	}
	for _, change := range changes {
		e.Publish(ctx, change)
	}
	return nil
}

func (e *Engine) PromptClosed(ctx context.Context, input string) error {
	if input == "" {
		return ErrPromptMissing
	}
	_, err := e.Sweep(ctx, false, input)
	return err
}

func (e *Engine) maintain(ctx context.Context) error {
	var due bool
	err := e.read(ctx, func(tx Reader, _ time.Time) error {
		var err error
		due, err = tx.MaintenanceDue()
		return err
	})
	if err != nil || !due {
		return err
	}
	return e.transact(ctx, func(tx Transaction, _ time.Time) error { return tx.Maintain() })
}

// EnableWakes schedules the first delivery only after the daemon has recovered sessions.
func (e *Engine) EnableWakes(deliver func(context.Context) error) {
	e.mu.Lock()
	e.deliverWakes = deliver
	e.mu.Unlock()
	e.signalWorker()
}

func (e *Engine) signalWorker() {
	select {
	case e.notify <- struct{}{}:
	default:
	}
}

// Session recovery can wait for a provider. Keep it off the expiry and receipt retry path.
func (e *Engine) runWakes(ctx context.Context, ready <-chan struct{}) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-ready:
		}
		if ctx.Err() != nil {
			return
		}
		e.mu.Lock()
		deliver := e.deliverWakes
		e.mu.Unlock()
		if deliver != nil && ctx.Err() == nil {
			if wakeErr := deliver(ctx); wakeErr != nil && ctx.Err() == nil {
				slog.ErrorContext(ctx, "credential wake delivery failed", "error", wakeErr)
			}
		}
	}
}

// Run joins its single delivery worker before the daemon's bounded worker group completes.
func (e *Engine) Run(ctx context.Context) {
	ready := make(chan struct{}, 1)
	var delivery sync.WaitGroup
	delivery.Go(func() { e.runWakes(ctx, ready) })
	defer delivery.Wait()

	var maintenanceAt time.Time
	const interval = 30 * time.Second
	timer := time.NewTimer(interval)
	defer timer.Stop()
	e.signalWorker()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		case <-e.notify:
		}
		next, err := e.Sweep(ctx, false, "")
		now := e.opts.Clock()
		if !now.Before(maintenanceAt) {
			maintenanceAt = now.Add(time.Hour)
			err = errors.Join(err, e.maintain(ctx))
		}
		delay := interval
		if err != nil {
			if !errors.Is(err, context.Canceled) {
				slog.ErrorContext(ctx, "credential worker failed")
			}
		} else if !next.IsZero() {
			delay = min(delay, next.Sub(e.opts.Clock()))
		}
		timer.Reset(delay)
		// Each pass reads all due rows. One queued pass covers any number of commits.
		select {
		case ready <- struct{}{}:
		default:
		}
	}
}
func (e *Engine) Read(ctx context.Context, id string, caller Caller) (Request, error) {
	var row Request
	var due bool
	load := func(tx Reader, now time.Time) error {
		r, err := tx.Request(id)
		if err != nil {
			return err
		}
		if !visible(r, caller) {
			return ErrNotFound
		}
		row = r
		due = r.Status == RequestPending && !now.Before(r.ExpiresAt)
		return nil
	}
	err := e.read(ctx, load)
	if err != nil || !due {
		return row, err
	}
	var changed bool
	err = e.transact(ctx, func(tx Transaction, now time.Time) error {
		if err := load(tx, now); err != nil {
			return err
		}
		if due {
			row, err = tx.Settle(id, Decision{Status: RequestExpired, Actor: ActorSystem})
			changed = err == nil
		}
		return err
	})
	if changed && err == nil {
		e.Publish(ctx, Change{Request: &row})
	}
	return row, err
}
func visible(r Request, c Caller) bool {
	return (c.SessionID == "" || r.SessionID == c.SessionID) && (c.ProfileID == "" || r.ProfileID == c.ProfileID) &&
		(c.WorkspaceID == "" || r.WorkspaceID == c.WorkspaceID)
}
func (e *Engine) List(ctx context.Context, f Filter) (rows, recent []Request, err error) {
	if f.Status == "" {
		f.Status = RequestPending
	}
	page := func(tx Reader, _ time.Time) error {
		var err error
		rows, err = tx.Requests(f, false)
		if err == nil && f.Cursor == "" {
			recent, err = tx.Requests(f, true)
		}
		return err
	}
	var due bool
	err = e.read(ctx, func(tx Reader, now time.Time) error {
		next, err := tx.NextExpiry()
		if err != nil {
			return err
		}
		due = !next.IsZero() && !now.Before(next)
		if due {
			return nil
		}
		return page(tx, now)
	})
	if err == nil && due {
		if _, err = e.settleDue(ctx, false, ""); err == nil {
			err = e.read(ctx, page)
		}
	}
	return
}
func (e *Engine) Grants(ctx context.Context, f Filter) (rows []Grant, err error) {
	err = e.read(ctx, func(tx Reader, _ time.Time) error { rows, err = tx.Grants(f); return err })
	return
}
func (e *Engine) History(ctx context.Context, f Filter) (rows []UseRecord, err error) {
	err = e.read(ctx, func(tx Reader, _ time.Time) error { rows, err = tx.Uses(f); return err })
	return
}
func (e *Engine) LookupKey(ctx context.Context, id string) (key Approver, err error) {
	err = e.read(ctx, func(tx Reader, _ time.Time) error { key, err = tx.Key(id); return err })
	return
}

// DeviceName returns the name that a device gave with its approval key, or an empty string.
func (e *Engine) DeviceName(ctx context.Context, id remoteproto.DeviceID) (name string, err error) {
	err = e.read(ctx, func(tx Reader, _ time.Time) error {
		keys, err := tx.Keys()
		for _, k := range keys {
			if k.Key.DeviceID == id {
				name = k.Name
			}
		}
		return err
	})
	return
}
