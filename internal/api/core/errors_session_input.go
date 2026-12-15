package core

import (
	"errors"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/store"
)

func enrichSessionInputError(payload *contract.ErrorPayload, err error) {
	switch {
	case errors.Is(err, store.ErrSessionInputProtected):
		payload.Code = "input_protected"
	case errors.Is(err, store.ErrSessionInputHeld):
		payload.Code = "input_held"
	}
	if full, ok := errors.AsType[*store.SessionInputQueueFullError](err); ok {
		item := diagnostics.NewItem(diagnostics.ItemSpec{
			ID: "session.queue.full", Code: contract.CodeSessionQueueFull, Category: contract.CategorySession,
			Title: "Session queue is full", Message: payload.Error,
			Severity: contract.SeverityError, DataFreshness: contract.FreshnessLive,
		}, diagnostics.WithEvidence(map[string]any{"queue_cap": full.Cap, "queue_count": full.Count}))
		payload.Diagnostic = &item
	}
	if entry, ok := errors.AsType[*store.SessionInputNotQueuedError](err); ok {
		switch entry.Status {
		case store.SessionInputQueueStatusDispatching, store.SessionInputQueueStatusSent:
			payload.Code = "entry_dispatching"
			payload.Details = map[string]string{"entry_id": entry.EntryID, "text": diagnostics.Redact(entry.Text)}
		case store.SessionInputQueueStatusCanceled, store.SessionInputQueueStatusFailed:
			payload.Code = "entry_terminal"
		}
	}
}
