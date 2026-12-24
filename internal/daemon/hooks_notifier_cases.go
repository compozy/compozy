package daemon

import (
	"context"
	"time"

	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
)

type caseTrackingWriter interface {
	CaseTurnOpen(context.Context, string, string) (bool, error)
	RecordCaseTurnEnd(context.Context, string, string, string, string, time.Time) error
	RecordCaseActivity(context.Context, string, *store.SessionLivenessMeta, time.Time) error
	RecordCaseRefusal(context.Context, store.CaseRefusal) error
}

var _ session.CaseTrackingNotifier = (*hooksNotifier)(nil)

// CaseTurnOpen answers true on a read failure, so that the turn end is still attempted.
func (n *hooksNotifier) CaseTurnOpen(ctx context.Context, sessionID, turnID string) bool {
	if n.caseWriter == nil {
		return false
	}
	open, err := n.caseWriter.CaseTurnOpen(ctx, sessionID, turnID)
	if err != nil {
		n.logger.WarnContext(ctx, "case turn lookup failed", "error", err)
		return true
	}
	return open
}

func (n *hooksNotifier) OnCaseTurnEnded(ctx context.Context, sessionID, turnID, outcome, detail string, at time.Time) {
	if n.caseWriter == nil {
		return
	}
	if err := n.caseWriter.RecordCaseTurnEnd(ctx, sessionID, turnID, outcome, detail, at); err != nil {
		n.logger.WarnContext(ctx, "case turn end failed", "error", err)
	}
}

func (n *hooksNotifier) OnCaseActivity(
	ctx context.Context,
	sessionID string,
	liveness *store.SessionLivenessMeta,
	at time.Time,
) {
	if n.caseWriter == nil {
		return
	}
	if err := n.caseWriter.RecordCaseActivity(ctx, sessionID, liveness, at); err != nil {
		n.logger.WarnContext(ctx, "case activity failed", "error", err)
	}
}

func (n *hooksNotifier) OnCaseHandoffRefused(ctx context.Context, refusal store.CaseRefusal) {
	if n.caseWriter == nil {
		return
	}
	if err := n.caseWriter.RecordCaseRefusal(ctx, refusal); err != nil {
		n.logger.WarnContext(ctx, "case refusal failed", "error", err)
	}
}
