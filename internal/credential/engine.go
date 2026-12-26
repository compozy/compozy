package credential

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"errors"
	"log/slog"
	"sync"
	"time"
)

type Engine struct {
	opts       Options
	notify     chan struct{}
	mu         sync.Mutex
	challenges map[string]challenge
	retries    map[string]completion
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
		opts.ComputerName = func() string { return "local" }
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
func (e *Engine) transact(ctx context.Context, fn func(Transaction, time.Time) error) error {
	return e.opts.Store.CredentialTransaction(ctx, e.opts.Clock, fn)
}

func (e *Engine) Publish(ctx context.Context, change Change) {
	if change.Request != nil {
		r := change.Request
		event := "credential.request.decided"
		if r.Status == "pending" {
			event = "credential.request.created"
		} else if r.Status == "expired" {
			event = "credential.request.expired"
		}
		slog.InfoContext(ctx, event, "request_id", r.RequestID, "session_id", r.SessionID, "status", r.Status)
		select {
		case e.notify <- struct{}{}:
		default:
		}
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
		for _, row := range rows {
			d := Decision{Status: "expired", Actor: "system"}
			if row.InputRequestID != "" && (boot || input != "") {
				d.Status = "canceled"
				d.Reason = "prompt_closed"
			} else if now.Before(row.ExpiresAt) {
				continue
			}
			r, err := tx.Settle(row.RequestID, d)
			if err != nil {
				return err
			}
			changes = append(changes, Change{Request: &r})
		}
		if err := tx.Maintain(); err != nil {
			return err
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
func (e *Engine) PromptClosed(ctx context.Context, input string) error {
	if input == "" {
		return ErrPromptMissing
	}
	_, err := e.Sweep(ctx, false, input)
	return err
}

// Run is owned and joined by the daemon. Boot recovery must finish before it accepts leases.
func (e *Engine) Run(ctx context.Context) {
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		case <-e.notify:
		}
		next, err := e.Sweep(ctx, false, "")
		delay := 30 * time.Second
		if err != nil {
			if !errors.Is(err, context.Canceled) {
				slog.ErrorContext(ctx, "credential worker failed")
			}
		} else if !next.IsZero() {
			delay = min(delay, next.Sub(e.opts.Clock()))
		}
		timer.Reset(delay)
	}
}
func (e *Engine) Read(ctx context.Context, id string, caller Caller) (Request, error) {
	var row Request
	var changed bool
	err := e.transact(ctx, func(tx Transaction, now time.Time) error {
		var err error
		row, err = tx.Request(id)
		if err != nil {
			return err
		}
		if !visible(row, caller) {
			return ErrNotFound
		}
		if row.Status == "pending" && !now.Before(row.ExpiresAt) {
			row, err = tx.Settle(id, Decision{Status: "expired", Actor: "system"})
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
		f.Status = "pending"
	}
	if _, err = e.Sweep(ctx, false, ""); err != nil {
		return
	}
	err = e.transact(ctx, func(tx Transaction, _ time.Time) error {
		rows, err = tx.Requests(f, false)
		if err == nil && f.Cursor == "" {
			recent, err = tx.Requests(f, true)
		}
		return err
	})
	return
}
func (e *Engine) Grants(ctx context.Context, f Filter) (rows []Grant, err error) {
	err = e.transact(ctx, func(tx Transaction, _ time.Time) error { rows, err = tx.Grants(f); return err })
	return
}
func (e *Engine) History(ctx context.Context, f Filter) (rows []UseRecord, err error) {
	err = e.transact(ctx, func(tx Transaction, _ time.Time) error { rows, err = tx.Uses(f); return err })
	return
}
func (e *Engine) LookupKey(ctx context.Context, id string) (key Approver, err error) {
	err = e.transact(ctx, func(tx Transaction, _ time.Time) error { key, err = tx.Key(id); return err })
	return
}
