package browser

import (
	"context"
	"errors"
)

// ListPendingLogins groups requests by the requester's current home. The page can
// belong to a different Browser. A read never restores or takes control of it.
func (m *Manager) ListPendingLogins(ctx context.Context, a Actor, req LoginListRequest) (LoginPage, error) {
	if err := m.authorize(ctx, a); err != nil {
		return LoginPage{}, err
	}
	switch a.Kind {
	case ActorHuman:
		// The remote host enforces browser.read before it dispatches this route.
		if !a.IsOperator && (m.cfg.Runtime.Remote == nil || !m.cfg.Runtime.Remote(ctx)) {
			return LoginPage{}, denied()
		}
	case ActorAgent, ActorExtension:
	default:
		return LoginPage{}, denied()
	}
	receipts, facts, err := m.pendingLoginsForHome(ctx, a, req.SessionID)
	if err != nil {
		return LoginPage{}, err
	}
	page, err := m.pendingLoginPage(ctx, a, req, receipts, facts)
	if err != nil {
		return LoginPage{}, err
	}
	requests := make([]*LoginRequestRecord, len(page.Requests))
	for i := range page.Requests {
		requests[i] = &page.Requests[i].LoginRequestRecord
	}
	// The page lock is free here, because this reads the store.
	if err := m.setLoginImports(ctx, a, requests...); err != nil {
		return LoginPage{}, err
	}
	return page, ctx.Err()
}

func (m *Manager) pendingLoginPage(
	ctx context.Context,
	a Actor,
	req LoginListRequest,
	receipts []LoginReceipt,
	facts map[string]SessionFact,
) (LoginPage, error) {
	if err := m.lockIndexed(ctx, a); err != nil {
		return LoginPage{}, err
	}
	defer m.mu.Unlock()
	if m.closed || m.removing[a.WorkspaceID] != "" {
		return LoginPage{}, denied()
	}
	page := LoginPage{Requests: make([]PendingLogin, 0, len(receipts))}
	for _, r := range receipts {
		fact := facts[r.SessionID]
		if r.SessionID != "" && m.cfg.Sessions != nil && fact.ID != r.SessionID {
			continue
		}
		t := m.tabs[r.TabID]
		if t == nil || !t.same(a) || !t.ready || t.closing {
			continue
		}
		v := t.viewLocked(ctx, a)
		if v.Control.LoginReqID != r.ID {
			continue
		}
		v.WorkspaceID = a.WorkspaceID
		page.Requests = append(page.Requests, PendingLogin{
			LoginRequestRecord: r.LoginRequestRecord,
			Agent:              AgentRef{SessionID: r.SessionID, Label: fact.Name},
			HomeSessionID:      req.SessionID, Tab: v,
		})
	}
	return page, nil
}

// Resolve requester identities before taking the page lock. The session manager
// can publish a Browser event during a lineage change.
func (m *Manager) pendingLoginsForHome(
	ctx context.Context,
	a Actor,
	homeID string,
) ([]LoginReceipt, map[string]SessionFact, error) {
	db, _, err := m.storage(ctx, a)
	if err != nil {
		return nil, nil, err
	}
	rows, err := db.ListPendingBrowserLogins(ctx, a.ProfileID)
	if err != nil {
		return nil, nil, err
	}
	scope := actorScope(a)
	receipts := make([]LoginReceipt, 0, len(rows))
	ids := make([]string, 0, len(rows))
	homes := make(map[string]string)
	for _, row := range rows {
		if row.ProfileID != a.ProfileID {
			return nil, nil, denied()
		}
		r := storedLogin(a.WorkspaceID, row)
		if a.Kind != ActorHuman && r.Requester.OwnerKey() != a.OwnerKey() {
			continue
		}
		home, known := homes[r.SessionID]
		if !known && r.SessionID != "" {
			fact, err := m.resolveHome(ctx, scope, r.SessionID)
			if errors.Is(err, ErrSessionUnknown) {
				continue
			}
			if err != nil {
				return nil, nil, err
			}
			home = fact.ID
			homes[r.SessionID] = home
			if home == homeID {
				ids = append(ids, r.SessionID)
			}
		}
		if home == homeID {
			receipts = append(receipts, r)
		}
	}
	if m.cfg.Sessions == nil || len(ids) == 0 {
		return receipts, nil, nil
	}
	facts, err := m.cfg.Sessions.Describe(ctx, scope, ids)
	return receipts, facts, err
}
