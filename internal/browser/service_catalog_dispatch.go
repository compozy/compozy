package browser

import "context"

const (
	opBulkClose    = "bulk-close"
	opReopen       = "reopen"
	opReopenLatest = "reopen-latest"
	opUpdate       = "update"
)

func pendingOperation() error {
	return failure(ErrorCodeNotImplemented, "This browser operation is not implemented.")
}

func (m *Manager) executeCatalog(ctx context.Context, a Actor, op, id string, raw []byte) (any, error) {
	if op == "catalog-stream" {
		var r CatalogRequest
		if err := decodeInput(raw, &r); err != nil {
			return nil, err
		}
		return m.CatalogStream(ctx, a, r)
	}
	if err := m.authorize(ctx, a); err != nil {
		return nil, err
	}
	switch op {
	case opClose:
		return m.executeCloseSelection(ctx, a, id, raw)
	case opBulkClose:
		var r BulkCloseRequest
		if err := decodeInput(raw, &r); err != nil {
			return nil, err
		}
		return m.BulkClose(ctx, a, r)
	case opReopen, opReopenLatest:
		var r ReopenRequest
		if err := decodeInput(raw, &r); err != nil {
			return nil, err
		}
		if (op == opReopen) != (id != "") || (id == "") != (r.SessionID != nil) {
			return nil, invalidAction()
		}
		return m.Reopen(ctx, a, id, r)
	case opUpdate:
		var r UpdateTabRequest
		if err := decodeInput(raw, &r); err != nil {
			return nil, err
		}
		return m.UpdateTab(ctx, a, id, r)
	case "login-list":
		var r LoginListRequest
		if err := decodeInput(raw, &r); err != nil {
			return nil, err
		}
		return m.ListPendingLogins(ctx, a, r)
	default:
		return nil, invalidAction()
	}
}

func (m *Manager) executeCloseSelection(ctx context.Context, a Actor, id string, raw []byte) (any, error) {
	var r struct {
		Life *int64 `json:"life,omitempty"`
		Mine bool   `json:"mine,omitempty"`
	}
	if err := decodeInput(raw, &r); err != nil {
		return nil, err
	}
	if (id != "") == r.Mine || r.Mine && r.Life != nil {
		return nil, failure(ErrorCodeInvalidRequest, "Provide exactly one of tab_id or mine.")
	}
	if r.Mine {
		return m.BulkClose(ctx, a, BulkCloseRequest{Mine: true})
	}
	if r.Life != nil {
		if *r.Life < 1 {
			return nil, invalidAction()
		}
		return m.CloseLife(ctx, a, id, *r.Life)
	}
	err := m.Close(ctx, a, id)
	return CloseResult{TabID: id, Closed: err == nil}, err
}
