package browser

import (
	"context"
	"errors"
	"strings"
)

const browserCloseFailed = "browser_failed"

func (m *Manager) BulkClose(ctx context.Context, a Actor, r BulkCloseRequest) (BulkCloseResult, error) {
	out := BulkCloseResult{Closed: []string{}, Failed: []CloseFailure{}}
	if err := m.authorize(ctx, a); err != nil {
		return out, err
	}
	selected, err := m.closeSelection(ctx, a, r)
	if err != nil {
		return out, err
	}
	for _, tab := range selected {
		result, err := m.closeLife(ctx, a, tab.TabID, tab.Life, r.SessionID, closeBatch)
		switch {
		case err != nil && !errors.Is(err, errCloseUnrecorded):
			failed := CloseFailure{
				TabID:   tab.TabID,
				Code:    browserCloseFailed,
				Message: "The daemon could not store the close. Try again.",
			}
			if e, ok := errors.AsType[*Error](err); ok {
				failed.Code, failed.Message, failed.Reason = e.Code, e.Message, string(e.Reason)
			}
			out.Failed = append(out.Failed, failed)
		case !result.Closed:
			out.Failed = append(out.Failed, CloseFailure{
				TabID: tab.TabID, Code: ErrorCodeTabNotFound, Reason: "reopened",
				Message: "This tab reopened after you selected it. Read the list again.",
			})
		default:
			out.Closed = append(out.Closed, tab.TabID)
		}
	}
	return out, nil
}

func (m *Manager) closeSelection(ctx context.Context, a Actor, r BulkCloseRequest) ([]TabLife, error) {
	selectors := 0
	for _, present := range []bool{r.Mine, r.Tabs != nil, r.TabIDs != nil, r.SessionID != nil} {
		if present {
			selectors++
		}
	}
	if selectors != 1 || r.Group != "" && (r.SessionID == nil || strings.TrimSpace(r.Group) == "") {
		return nil, invalidAction()
	}
	if r.Tabs != nil || r.TabIDs != nil {
		return explicitCloseSelection(r)
	}
	if r.SessionID != nil && *r.SessionID != "" {
		if m.cfg.Sessions == nil {
			return nil, invalidAction()
		}
		home, err := m.cfg.Sessions.Home(
			ctx,
			SessionScope{ProfileID: a.ProfileID, WorkspaceID: a.WorkspaceID},
			*r.SessionID,
		)
		if errors.Is(err, ErrSessionUnknown) || err == nil && (home.ID != *r.SessionID || home.Archived) {
			return nil, invalidAction()
		}
		if err != nil {
			return nil, err
		}
	}
	return m.selectedLives(ctx, a, r)
}

func (m *Manager) selectedLives(ctx context.Context, a Actor, r BulkCloseRequest) ([]TabLife, error) {
	// Freeze the lifetimes in the exact home. List would follow a new parent.
	if err := m.lockIndexed(ctx, a); err != nil {
		return nil, err
	}
	defer m.mu.Unlock()
	if m.removing[a.WorkspaceID] != "" {
		return nil, denied()
	}
	req := ListRequest{Mine: r.Mine || a.Kind == ActorApp, Group: r.Group, SessionID: r.SessionID}
	var selected []TabLife
	for _, id := range m.listedTabsLocked(a, req.SessionID) {
		tab := m.listedTabLocked(ctx, a, id)
		if matchesTab(a, req, &tab) {
			selected = append(selected, TabLife{TabID: id, Life: tab.Life})
		}
	}
	return selected, ctx.Err()
}

func explicitCloseSelection(r BulkCloseRequest) ([]TabLife, error) {
	items := r.Tabs
	for _, id := range r.TabIDs {
		items = append(items, TabLife{TabID: id})
	}
	if len(items) == 0 {
		return nil, invalidAction()
	}
	seen := make(map[string]bool, len(items))
	for _, tab := range items {
		if strings.TrimSpace(tab.TabID) == "" || seen[tab.TabID] || r.Tabs != nil && tab.Life < 1 {
			return nil, invalidAction()
		}
		seen[tab.TabID] = true
	}
	return items, nil
}
