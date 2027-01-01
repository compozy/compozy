package session

import (
	"cmp"
	"context"
	"errors"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/backgroundmodel"
	"github.com/compozy/compozy/internal/store"
)

const (
	deliveryChecking  = "checking"
	deliveryUnchecked = "unchecked"
	deliveryBlocked   = "blocked"
	deliveryWaiting   = "waiting"
	deliveryDone      = "done"
)

type deliveryStore interface {
	DeliveryMain(context.Context, string) (store.DeliveryMain, error)
	DeliveryCheck(context.Context, string, string) (store.DeliveryCheck, error)
	DeliveryInput(context.Context, store.DeliveryCheck) (store.SessionInputQueueEntry, error)
	PendingDeliveryChecks(context.Context, time.Time) ([]store.DeliveryCheck, error)
	MarkDeliveryPublished(context.Context, store.DeliveryCheck, time.Time) error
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
	manager    *Manager
	repo       deliveryStore
	running    sync.Map
	publishing sync.Map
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
	if !r.canCheck(old, id, recovery) {
		return nil
	}
	return c.evaluate(ctx, id, main, r, old, blocked)
}

func (r deliveryRequest) canCheck(old store.DeliveryCheck, id PromptRunIdentity, recovery bool) bool {
	switch {
	case old.State == "":
		return !r.correction
	case old.CheckedTurnID == id.TurnID:
		return old.State == deliveryChecking && recovery
	case r.correction:
		return old.State == receiptQueued && old.CorrectionSessionID == id.SessionID
	case r.approval:
		return old.State == deliveryWaiting || old.State == "needs_you"
	default:
		return false
	}
}

func (c *deliveryChecks) evaluate(
	ctx context.Context, id PromptRunIdentity, main store.DeliveryMain,
	r deliveryRequest, old store.DeliveryCheck, blocked bool,
) error {
	m := c.manager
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
	if old.State != deliveryChecking {
		current.OriginSessionID, current.RequestID, current.CheckedTurnID = r.origin, r.id, id.TurnID
		current.State = deliveryChecking
		current.PublishedAt = 0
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
	next := current
	next.State = deliveryBlocked
	if !blocked {
		e.operator = r.operator
		verdict := c.outcome(ctx, main.InstanceID, e, current, r.correction)
		// A budget hold precedes execution. Resume or restart retries the saved check.
		if verdict.State == deliveryChecking {
			return nil
		}
		next.State = verdict.State
		next.Gap, next.NextAction, next.EvidenceJSON = verdict.Gap, verdict.NextAction, verdict.EvidenceJSON
	}
	next.UpdatedAt = m.now().UnixMilli()
	saved, err := c.repo.TransitionDelivery(ctx, store.DeliveryTransition{Before: current, After: next, Since: r.since})
	if err != nil || !saved {
		return err
	}
	if next.State == receiptDue {
		return c.reconcile(ctx, next)
	}
	return c.publishVerdict(ctx, main, id, next)
}

func (c *deliveryChecks) outcome(
	ctx context.Context, instanceID string, e deliveryEvidence, current store.DeliveryCheck, correction bool,
) deliveryVerdict {
	e.PreviousGap = current.Gap
	verdict := c.judge(ctx, instanceID, e)
	if !c.Enabled() {
		return deliveryVerdict{State: deliveryUnchecked}
	}
	if verdict.State == "continue" {
		verdict.State = receiptDue
		if current.CorrectionMessageID != "" || correction {
			verdict.State = deliveryBlocked
		}
	}
	if verdict.Gap == "" && current.Gap != "" && verdict.State != deliveryDone && verdict.State != deliveryUnchecked {
		verdict.Gap = current.Gap
		verdict.NextAction = cmp.Or(verdict.NextAction, current.NextAction)
		verdict.EvidenceJSON = cmp.Or(verdict.EvidenceJSON, current.EvidenceJSON)
	}
	return verdict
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
	if row.State == deliveryChecking {
		return c.recoverChecking(ctx, main, id, row)
	}
	if row.State != receiptDue && row.State != receiptQueued {
		return c.publishVerdict(ctx, main, id, row)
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
	if status == receiptDone {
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
	if main.ActChild {
		ended, resumeErr := c.prepareDeliveryChild(ctx, main, true)
		if resumeErr != nil {
			return resumeErr
		}
		if ended {
			return c.blockEndedChild(ctx, main, id, row, &entry)
		}
	}
	if status == receiptQueued &&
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

// A recovery can race with the initial publication or another recovery.
func (c *deliveryChecks) publishVerdict(
	ctx context.Context,
	main store.DeliveryMain,
	id PromptRunIdentity,
	row store.DeliveryCheck,
) error {
	if _, busy := c.publishing.LoadOrStore(row, true); busy {
		return nil
	}
	defer c.publishing.Delete(row)
	current, err := c.repo.DeliveryCheck(ctx, row.OriginSessionID, row.RequestID)
	if err != nil || current != row || current.PublishedAt != 0 {
		return err
	}
	if err := c.Publish(ctx, main, id, row); err != nil {
		return err
	}
	return c.repo.MarkDeliveryPublished(ctx, row, c.manager.now())
}
