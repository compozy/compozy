package session

import (
	"context"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/store"
)

func (c *deliveryChecks) enqueue(
	ctx context.Context,
	main store.DeliveryMain,
	row store.DeliveryCheck,
	previous *store.SessionInputQueueEntry,
) error {
	m := c.manager
	request, _, err := m.originalDeliveryInput(ctx, row.OriginSessionID, row.RequestID)
	if err != nil {
		return err
	}
	opts := SyntheticPromptOpts{
		MessageID: row.CorrectionID(),
		Message: "Check the original request against the evidence. " +
			"Complete missing work within your permissions. " +
			"Report the result and evidence or the obstacle. Original request:\n" +
			diagnostics.RedactAndBound(request, 8192),
		Metadata: acp.PromptSyntheticMeta{
			Kind:            deliveryCorrection,
			Reason:          "missing_evidence",
			OriginSessionID: row.OriginSessionID,
			RequestID:       row.RequestID,
		},
	}
	req, err := m.parseSyntheticPromptRequest(ctx, main.SessionID, opts)
	if err != nil {
		return err
	}
	ctx, release, err := m.guardMove(ctx, req.target, moveMonitorWake)
	if err != nil {
		return err
	}
	defer release()
	if err := m.checkNewWorkAdmission(ctx); err != nil {
		return err
	}
	insert, err := m.prepareReceiptInput(req, opts.MessageID)
	if err != nil {
		return err
	}
	next := row
	next.State, next.CorrectionSessionID, next.CorrectionMessageID = receiptQueued, main.SessionID, opts.MessageID
	saved, err := c.repo.TransitionDelivery(
		ctx,
		store.DeliveryTransition{
			Before:   row,
			After:    next,
			Since:    time.UnixMilli(row.UpdatedAt),
			Input:    &insert,
			Previous: previous,
		},
	)
	if err == nil && saved {
		m.startNextQueuedInputPromptWithContext(ctx, main.SessionID)
	}
	return err
}

func (m *Manager) admitDeliveryCorrection(ctx context.Context, req *promptRequest) error {
	meta := req.meta.Synthetic
	if meta == nil || meta.Kind != deliveryCorrection {
		return nil
	}
	denied := errors.New("session: delivery correction no longer owns the request")
	c := m.deliveryChecks
	if c == nil || !c.Enabled() || req.humanIngress || req.turnSource != TurnSourceSynthetic || req.queueEntryID == "" {
		return denied
	}
	row, err := c.repo.DeliveryCheck(ctx, meta.OriginSessionID, meta.RequestID)
	if err != nil {
		return err
	}
	if !ownsDeliveryCorrection(row, req) {
		return denied
	}
	entry, err := c.repo.DeliveryInput(ctx, row)
	if err != nil {
		return err
	}
	if entry.ID != req.queueEntryID || entry.TurnID != req.turnID ||
		entry.Status != store.SessionInputQueueStatusDispatching {
		return denied
	}
	main, err := c.repo.DeliveryMain(ctx, row.OriginSessionID)
	if err != nil {
		return err
	}
	if !main.Active || main.SessionID != req.target {
		return denied
	}
	saved, err := c.repo.TransitionDelivery(
		ctx,
		store.DeliveryTransition{Before: row, After: row, Since: time.UnixMilli(row.UpdatedAt)},
	)
	if err != nil {
		return err
	}
	if !saved {
		return denied
	}
	return nil
}

func ownsDeliveryCorrection(row store.DeliveryCheck, req *promptRequest) bool {
	return row.State == receiptQueued && row.CorrectionSessionID == req.target &&
		row.CorrectionMessageID == req.messageID && req.messageID == row.CorrectionID()
}
