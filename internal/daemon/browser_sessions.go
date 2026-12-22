package daemon

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

type browserSessionDirectory struct{ state *bootState }

var _ browser.SessionDirectory = browserSessionDirectory{}

func browserSessionScope(profileID, workspaceID string) browser.SessionScope {
	return browser.SessionScope{ProfileID: profileID, WorkspaceID: cmp.Or(workspaceID, workspaceaccess.UserSelector)}
}

func (d browserSessionDirectory) read(ctx context.Context, id string) (*session.Info, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if d.state.sessions == nil {
		return nil, errors.New("browser: session manager unavailable")
	}
	info, err := storedSessionStatus(ctx, d.state.sessions, id)
	if errors.Is(err, session.ErrSessionNotFound) && d.state.registry != nil {
		// Missing or inconsistent metadata can also produce ErrSessionNotFound.
		_, catalogErr := d.state.registry.SessionInstanceID(ctx, id)
		if errors.Is(catalogErr, store.ErrSessionNotFound) {
			return nil, browser.ErrSessionUnknown
		}
		if catalogErr != nil {
			return nil, catalogErr
		}
	}
	if err != nil {
		return nil, err
	}
	if info == nil || info.ID != id || info.ProfileID == "" {
		return nil, errors.New("browser: incomplete session identity")
	}
	return info, nil
}

func (d browserSessionDirectory) fact(ctx context.Context, info *session.Info) (browser.SessionFact, error) {
	fact := browser.SessionFact{
		ID: info.ID, Name: cmp.Or(info.Name, info.AgentName),
		Archived: info.ArchivedAt != nil, Finished: info.State == session.StateStopped,
	}
	if info.Lineage == nil || info.Lineage.SpawnRole != store.SubagentSpawnRole {
		return fact, nil
	}
	repo, ok := d.state.registry.(interface {
		GetSubagentByChild(context.Context, string) (store.SessionSubagent, error)
	})
	if !ok {
		return browser.SessionFact{}, errors.New("browser: subagent store unavailable")
	}
	child, err := repo.GetSubagentByChild(ctx, info.ID)
	if err != nil {
		return browser.SessionFact{}, err
	}
	fact.Finished = store.IsSubagentStatusTerminal(child.Status) && !info.Prompting
	return fact, nil
}

func (d browserSessionDirectory) Home(
	ctx context.Context,
	scope browser.SessionScope,
	id string,
) (browser.SessionFact, error) {
	seen := make(map[string]bool)
	var home *session.Info
	for id != "" {
		if seen[id] {
			return browser.SessionFact{}, fmt.Errorf("browser: cyclic session lineage at %q", id)
		}
		seen[id] = true
		info, err := d.read(ctx, id)
		if home != nil && errors.Is(err, browser.ErrSessionUnknown) {
			break
		}
		if err != nil {
			return browser.SessionFact{}, err
		}
		if browserSessionScope(info.ProfileID, info.WorkspaceID) != scope {
			break
		}
		home = info
		id = store.HierarchyParentSessionID(info.Lineage)
	}
	if home == nil {
		return browser.SessionFact{}, nil
	}
	return d.fact(ctx, home)
}

func (d browserSessionDirectory) Describe(
	ctx context.Context,
	scope browser.SessionScope,
	ids []string,
) (map[string]browser.SessionFact, error) {
	out := make(map[string]browser.SessionFact, len(ids))
	for _, id := range ids {
		if _, known := out[id]; id == "" || known {
			continue
		}
		info, err := d.read(ctx, id)
		if errors.Is(err, browser.ErrSessionUnknown) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if browserSessionScope(info.ProfileID, info.WorkspaceID) != scope {
			out[id] = browser.SessionFact{}
			continue
		}
		fact, err := d.fact(ctx, info)
		if err != nil {
			return nil, err
		}
		out[id] = fact
	}
	return out, nil
}

// Session mutations publish while holding lineage locks. The Browser worker reads after publication.
type browserSessionChanges struct {
	mu      sync.Mutex
	pending map[browser.SessionScope]string
	fence   func(browser.SessionScope)
	wake    chan struct{}
}

func (q *browserSessionChanges) enqueue(scope browser.SessionScope, id string) {
	if id == "" || scope.ProfileID == "" || q.wake == nil {
		return
	}
	if q.fence != nil {
		q.fence(scope)
	}
	q.mu.Lock()
	first := q.pending == nil
	if first {
		q.pending = make(map[browser.SessionScope]string)
	}
	q.pending[scope] = id
	q.mu.Unlock()
	if !first {
		return
	}
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

func (q *browserSessionChanges) observe(event session.CatalogEvent) {
	if event.Kind != session.CatalogEventDeleted &&
		(event.Kind != session.CatalogEventUpserted || event.ActivityOnly || event.NameChanged || event.ExecutionLocationChanged) {
		return
	}
	q.enqueue(browserSessionScope(event.ProfileID, event.WorkspaceID), cmp.Or(event.SideSessionID, event.SessionID))
}

func (q *browserSessionChanges) drain(ctx context.Context, manager browser.SessionEvents) error {
	q.mu.Lock()
	batch := q.pending
	q.pending = nil
	q.mu.Unlock()
	var result error
	for scope, id := range batch {
		if err := ctx.Err(); err != nil {
			return errors.Join(result, err)
		}
		if err := manager.SessionChanged(ctx, scope, id); err != nil {
			result = errors.Join(result, fmt.Errorf("browser: reconcile session %q: %w", id, err))
		}
	}
	return result
}
