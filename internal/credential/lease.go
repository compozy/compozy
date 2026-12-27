package credential

import (
	"context"
	"encoding/json/v2"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/compozy/compozy/internal/redact"
)

type completion struct {
	published *atomic.Bool
	record    UseRecord
	receipt   Receipt
}
type lease struct {
	published         atomic.Bool
	mu                sync.Mutex
	engine            *Engine
	record            UseRecord
	profile, revision string
	source            Source
	release           func()
	values            []BoundSecret
	codes             []int
	from, to          time.Time
	done              bool
}

func (e *Engine) Lease(ctx context.Context, u Use) (Lease, error) {
	u, err := NormalizeUse(u)
	if err != nil {
		return nil, err
	}
	digest, err := u.Digest()
	if err != nil {
		return nil, err
	}
	dest, err := json.Marshal(destination(u, Prompt{}), json.Deterministic(true))
	if err != nil {
		return nil, err
	}
	l := &lease{engine: e, values: make([]BoundSecret, len(u.Bindings))}
	err = e.transact(ctx, func(tx Transaction, now time.Time) error {
		s, err := tx.Session(u.SessionID)
		if err != nil || s.Ended {
			return ErrApprovalRequired
		}
		grants, err := tx.Active(s.SessionID, s.ProfileID)
		if err != nil {
			return err
		}
		g, fields, err := selectGrant(grants, u, digest)
		if err != nil {
			return err
		}
		l.profile = s.ProfileID
		l.revision, err = tx.SourceID(s.ProfileID)
		if err != nil {
			return err
		}
		if u.SourceID != "" && u.SourceID != l.revision {
			return ErrSourceChanged
		}
		l.record = UseRecord{
			UseID:       newID("cus_"),
			ProfileID:   s.ProfileID,
			WorkspaceID: s.WorkspaceID,
			Scope:       g.Scope,
			GrantID:     g.GrantID,
			SessionID:   s.SessionID,
			Fields:      fields,
			Destination: redact.String(string(dest)),
			Result:      UseReading,
			UsedAt:      now,
		}
		return tx.Claim(g, l.record)
	})
	if err != nil {
		return nil, err
	}
	readCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if e.opts.Acquire == nil {
		return nil, l.fail(ctx, ErrSourceMissing)
	}
	l.source, l.release, err = e.opts.Acquire(readCtx, l.profile, l.revision)
	if err != nil {
		return nil, l.fail(ctx, err)
	}
	for i, b := range u.Bindings {
		l.values[i].Binding = b
		if l.record.Fields[i].Kind == "one_time_code" {
			l.codes = append(l.codes, i)
			continue
		}
		if err := l.read(readCtx, i); err != nil {
			return nil, l.fail(ctx, err)
		}
	}
	if err := l.readCodes(readCtx); err != nil {
		return nil, l.fail(ctx, err)
	}
	if err := readCtx.Err(); err != nil {
		return nil, l.fail(ctx, err)
	}
	return l, nil
}

func (l *lease) read(ctx context.Context, i int) error {
	value, err := l.source.Read(ctx, l.values[i].Binding.Field)
	if err != nil {
		return err
	}
	if len(value.Reveal()) > 8192 {
		return ErrValueTooLarge
	}
	l.values[i].Value = value
	return nil
}
func (l *lease) readCodes(ctx context.Context) error {
	l.from = l.engine.opts.Clock()
	for _, i := range l.codes {
		if err := l.read(ctx, i); err != nil {
			return err
		}
	}
	l.to = l.engine.opts.Clock()
	return nil
}
func (l *lease) Values() []BoundSecret {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.values)
}
func (l *lease) UseID() string { return l.record.UseID }
func (l *lease) fresh(now time.Time) bool {
	if len(l.codes) == 0 {
		return true
	}
	start := now.Truncate(30 * time.Second)
	return l.from.Truncate(30*time.Second).Equal(start) && l.to.Truncate(30*time.Second).Equal(start) &&
		start.Add(30*time.Second).Sub(now) >= 5*time.Second
}

var errRefresh = errors.New("refresh one-time codes")

func (l *lease) gate(ctx context.Context) error {
	return l.engine.transact(ctx, func(tx Transaction, now time.Time) error {
		g, err := tx.Grant(l.record.GrantID)
		if err != nil {
			return err
		}
		rev, err := tx.SourceID(l.profile)
		if err != nil || rev != l.revision {
			return ErrSourceChanged
		}
		if !now.Before(g.ExpiresAt) ||
			(g.Scope == ScopeOnce && (g.State != GrantClaimed || g.ClaimedUseID != l.record.UseID)) ||
			(g.Scope == ScopeSession && g.State != GrantActive) {
			return ErrApprovalRequired
		}
		s, err := tx.Session(l.record.SessionID)
		if err != nil || s.Ended || s.ProfileID != l.profile {
			return ErrApprovalRequired
		}
		if !l.fresh(now) {
			return errRefresh
		}
		return tx.Start(l.record.UseID)
	})
}
func (l *lease) Start(ctx context.Context) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.done || l.record.Result != UseReading {
		return ErrApprovalRequired
	}
	refresh, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	for attempt := 0; attempt <= 2; attempt++ {
		if l.fresh(l.engine.opts.Clock()) {
			err := l.gate(refresh)
			if err == nil {
				l.record.Result = UseStarting
				l.closeSource()
				return nil
			}
			if !errors.Is(err, errRefresh) {
				return l.fail(ctx, err)
			}
		}
		if attempt == 2 {
			break
		}
		now := l.engine.opts.Clock()
		if left := now.Truncate(30 * time.Second).Add(30 * time.Second).Sub(now); left < 5*time.Second {
			select {
			case <-refresh.Done():
				return l.fail(ctx, ErrSourceUnavailable)
			case <-time.After(left):
			}
		}
		if err := l.readCodes(refresh); err != nil {
			return l.fail(ctx, err)
		}
	}
	return l.fail(ctx, ErrSourceUnavailable)
}
func (l *lease) closeSource() {
	if l.release != nil {
		l.release()
		l.release = nil
		l.source = nil
	}
}
func (l *lease) fail(ctx context.Context, err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		err = ErrSourceUnavailable
	}
	return errors.Join(err, l.finish(ctx, Receipt{Outcome: NotStarted, ErrorCode: ErrorCode(err)}))
}
func (l *lease) Finish(ctx context.Context, r Receipt) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.done {
		return nil
	}
	if l.record.Result == UseReading {
		r.Outcome = NotStarted
	}
	return l.finish(ctx, r)
}
func (l *lease) finish(ctx context.Context, r Receipt) error {
	l.done = true
	l.closeSource()
	clear(l.values)
	if r.Outcome != NotStarted && r.Outcome != Delivered {
		r.Outcome = Unknown
	}
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	c := completion{record: l.record, receipt: r, published: &l.published}
	err := l.engine.complete(cleanup, c)
	if err != nil {
		l.engine.queueRetry(c)
	}
	return err
}
func (e *Engine) complete(ctx context.Context, c completion) error {
	err := e.transact(
		ctx,
		func(tx Transaction, _ time.Time) error { return tx.Finish(c.record.UseID, c.record.Result, c.receipt) },
	)
	// The receipt and a later stdin annotation can each reach storage first. Publish one use.
	if err == nil && c.published.CompareAndSwap(false, true) {
		c.record.Result, c.record.TerminalID, c.record.ErrorCode = string(
			c.receipt.Outcome,
		), c.receipt.TerminalID, c.receipt.ErrorCode
		e.Publish(ctx, Change{Use: &c.record})
	}
	return err
}

// A late stdin error takes precedence even when two sweeps return in reverse order.
func (e *Engine) queueRetry(c completion) {
	e.mu.Lock()
	defer e.mu.Unlock()
	id := c.record.UseID
	if _, queued := e.retries[id]; !queued || c.receipt.ErrorCode == StdinIncompleteCode {
		e.retries[id] = c
	}
}

func (e *Engine) retry(ctx context.Context) {
	e.mu.Lock()
	pending := e.retries
	e.retries = make(map[string]completion)
	e.mu.Unlock()
	for _, c := range pending {
		if err := e.complete(ctx, c); err != nil && !errors.Is(err, ErrNotFound) {
			e.queueRetry(c)
		}
	}
}
