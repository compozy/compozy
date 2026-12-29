package session

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/backgroundmodel"
	"github.com/compozy/compozy/internal/store"
)

type deliveryStore interface {
	DeliveryMain(context.Context, string) (store.DeliveryMain, error)
	DeliveryCheck(context.Context, string, string) (store.DeliveryCheck, error)
	DeliveryInput(context.Context, store.DeliveryCheck) (store.SessionInputQueueEntry, error)
	PendingDeliveryChecks(context.Context, time.Time) ([]store.DeliveryCheck, error)
	TransitionDelivery(context.Context, store.DeliveryTransition) (bool, error)
}

type DeliveryCheckOptions struct {
	Runner  backgroundmodel.Runner
	Enabled func() bool
	Timeout func() time.Duration
	Publish func(context.Context, store.DeliveryMain, PromptRunIdentity, store.DeliveryCheck) error
}

type deliveryChecks struct {
	DeliveryCheckOptions
	manager *Manager
	repo    deliveryStore
	running sync.Map
}

func (m *Manager) EnableDeliveryChecks(opts DeliveryCheckOptions) {
	repo, ok := m.inputQueueStore.(deliveryStore)
	if !ok {
		return
	}
	checks := &deliveryChecks{DeliveryCheckOptions: opts, repo: repo, manager: m}
	m.deliveryChecks = checks
	m.AddTurnEndNotifier(func(_ context.Context, identity PromptRunIdentity) {
		blocked := m.RepeatBlocked(identity.SessionID, identity.TurnID)
		if !blocked && !checks.Enabled() {
			return
		}
		checks.launch(identity, blocked, false)
	})
}

func (c *deliveryChecks) launch(identity PromptRunIdentity, blocked, recovery bool) {
	key := [2]string{identity.SessionID, identity.TurnID}
	if _, busy := c.running.LoadOrStore(key, true); busy {
		return
	}
	c.manager.startTrackedPromptTask(func() {
		defer c.running.Delete(key)
		ctx := c.manager.lifecycleCtx
		if err := c.check(ctx, identity, blocked, recovery); err != nil {
			c.manager.logger.WarnContext(
				ctx,
				"Cannot check delivery",
				"session_id",
				identity.SessionID,
				"turn_id",
				identity.TurnID,
				"error",
				err,
			)
		}
	})
}

func (c *deliveryChecks) check(ctx context.Context, id PromptRunIdentity, blocked, recovery bool) error {
	main, err := c.repo.DeliveryMain(ctx, id.SessionID)
	if err != nil || main.InstanceID == "" || (!recovery && main.SessionID != id.SessionID) {
		return err
	}
	m := c.manager
	r, err := m.deliveryRequest(ctx, id.SessionID, id.TurnID)
	if err != nil || r.id == "" {
		return err
	}
	if id.SessionID != r.origin {
		owner, err := c.repo.DeliveryMain(ctx, r.origin)
		if err != nil || owner.InstanceID != main.InstanceID {
			return err
		}
	}
	old, err := c.repo.DeliveryCheck(ctx, r.origin, r.id)
	if err != nil {
		return err
	}
	if old.State != "" {
		switch {
		case old.CheckedTurnID == id.TurnID:
			if old.State != "checking" || !recovery {
				return nil
			}
		case r.correction:
			if old.State != "queued" || old.CorrectionSessionID != id.SessionID {
				return nil
			}
		case r.approval:
			if old.State != "waiting" && old.State != "needs_you" {
				return nil
			}
		default:
			return nil
		}
	} else if r.correction {
		return nil
	}
	result, err := m.TurnResult(ctx, id.SessionID, id.TurnID)
	if err != nil {
		return err
	}
	if !blocked && result.Outcome != store.ReplyOutcomeCompleted {
		if !r.correction || result.Outcome == "" {
			return nil
		}
		blocked = true
	}
	e, err := m.deliveryEvidence(ctx, id, r.text, result.Text)
	if err != nil {
		return err
	}
	if !blocked && !e.eligible() {
		if !r.correction {
			return nil
		}
		blocked = true
	}
	current := old
	if old.State != "checking" {
		current.OriginSessionID, current.RequestID, current.CheckedTurnID = r.origin, r.id, id.TurnID
		current.State = "checking"
		current.UpdatedAt = m.now().UnixMilli()
		if id.SessionID != r.origin {
			current.CorrectionSessionID = id.SessionID
		}
		saved, err := c.repo.TransitionDelivery(
			ctx,
			store.DeliveryTransition{Before: old, After: current, Since: r.since},
		)
		if err != nil || !saved {
			return err
		}
	}
	state := "blocked"
	if !blocked {
		e.operator = r.operator
		state = c.judge(ctx, main.InstanceID, e)
	}
	if !blocked && !c.Enabled() {
		state = "unchecked"
	}
	if state == "continue" {
		if current.CorrectionMessageID != "" || r.correction {
			state = "blocked"
		} else {
			state = "due"
		}
	}
	next := current
	next.State, next.UpdatedAt = state, m.now().UnixMilli()
	saved, err := c.repo.TransitionDelivery(ctx, store.DeliveryTransition{Before: current, After: next, Since: r.since})
	if err != nil || !saved {
		return err
	}
	if state == "due" {
		return c.reconcile(ctx, next)
	}
	return c.Publish(ctx, main, id, next)
}

func (m *Manager) RecoverDeliveryChecks() {
	c := m.deliveryChecks
	if c == nil || !c.Enabled() {
		return
	}
	m.startTrackedPromptTask(func() {
		ctx := m.lifecycleCtx
		rows, err := c.repo.PendingDeliveryChecks(ctx, m.now())
		if err != nil {
			m.logger.WarnContext(ctx, "Cannot read pending delivery checks", "error", err)
			return
		}
		for _, row := range rows {
			if err := c.reconcile(ctx, row); err != nil {
				m.logger.WarnContext(
					ctx,
					"Cannot recover delivery check",
					"session_id",
					row.OriginSessionID,
					"error",
					err,
				)
			}
		}
	})
}

func (c *deliveryChecks) reconcile(ctx context.Context, row store.DeliveryCheck) error {
	main, err := c.repo.DeliveryMain(ctx, row.OriginSessionID)
	if err != nil || !main.Active {
		return err
	}
	source := row.OriginSessionID
	if row.CorrectionSessionID != "" {
		source = row.CorrectionSessionID
	}
	id := PromptRunIdentity{
		SessionID:   source,
		TurnID:      row.CheckedTurnID,
		ProfileID:   main.ProfileID,
		WorkspaceID: main.WorkspaceID,
	}
	if row.State == "checking" {
		c.launch(id, false, true)
		return nil
	}
	entry, err := c.repo.DeliveryInput(ctx, row)
	if err != nil {
		return err
	}
	m := c.manager
	status, err := m.syntheticReceiptState(ctx, &entry)
	if err != nil {
		return err
	}
	if status == "done" {
		id.SessionID, id.TurnID = entry.SessionID, entry.TurnID
		interrupted, err := m.restartEventExists(ctx, id.SessionID, id.TurnID, restartInterruptedEvent)
		if err != nil {
			return err
		}
		if interrupted {
			id.TurnID = "turn-" + restartEventID(id.TurnID, "continue")
		}
		c.launch(id, false, true)
		return nil
	}
	if status == "queued" &&
		(entry.SessionID == main.SessionID || entry.Status == store.SessionInputQueueStatusDispatching) {
		if entry.Status == store.SessionInputQueueStatusQueued {
			m.startNextQueuedInputPromptWithContext(ctx, entry.SessionID)
		}
		return nil
	}
	if m.inputQueue == nil {
		return errors.New("session: delivery correction requires the input queue")
	}
	return c.enqueue(ctx, main, row, &entry)
}
