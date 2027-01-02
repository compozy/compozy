package daemon

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/compozy/compozy/internal/apptoken"
	"github.com/compozy/compozy/internal/browser"
	looppkg "github.com/compozy/compozy/internal/loop"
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
	if info.Lineage.RemoteSubagentRoot(info.ID) {
		journal, ok := d.state.registry.(interface {
			HasLiveTargetDelegation(context.Context, string) (bool, error)
		})
		if !ok {
			return browser.SessionFact{}, errors.New("browser: delegation store unavailable")
		}
		live, err := journal.HasLiveTargetDelegation(ctx, info.ID)
		if err != nil {
			return browser.SessionFact{}, err
		}
		fact.Finished = !live && !info.Prompting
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
	home, err := d.home(ctx, scope, id)
	if err != nil || home == nil {
		return browser.SessionFact{}, err
	}
	return d.fact(ctx, home)
}

// home returns the topmost ancestor in the scope, or nil when the session itself is outside it. An
// error with a session means that the read failed above that session.
func (d browserSessionDirectory) home(
	ctx context.Context,
	scope browser.SessionScope,
	id string,
) (*session.Info, error) {
	seen := make(map[string]bool)
	var home *session.Info
	for id != "" {
		if seen[id] {
			return home, fmt.Errorf("browser: cyclic session lineage at %q", id)
		}
		seen[id] = true
		info, err := d.read(ctx, id)
		if home != nil && errors.Is(err, browser.ErrSessionUnknown) {
			break
		}
		if err != nil {
			return home, err
		}
		if browserSessionScope(info.ProfileID, info.WorkspaceID) != scope {
			break
		}
		home = info
		id = store.HierarchyParentSessionID(info.Lineage)
	}
	return home, nil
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

// CreatorLabels resolves only the groups on the requested page.
func (d browserSessionDirectory) CreatorLabels(
	ctx context.Context,
	scope browser.SessionScope,
	keys []string,
) (map[string]string, error) {
	workspace, err := normalizeLoopWorkspaceID(scope.WorkspaceID)
	if err != nil {
		return nil, err
	}
	labels := make(map[string]string, len(keys))
	runs, hasRuns := d.state.registry.(extensionLoopRunReader)
	apps := make(map[string]bool)
	var result error
	for _, key := range keys {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		kind, id, ok := strings.Cut(key, ":")
		if !ok || id == "" {
			continue
		}
		switch kind {
		case string(extensionResourceOwnerKind):
			// The Host API uses the authenticated extension name as its actor ID.
			labels[key] = id
		case "app":
			apps[id] = true
		case "loop":
			if !hasRuns {
				continue
			}
			run, err := runs.GetLoopRun(ctx, workspace, looppkg.RunID(id))
			switch {
			case errors.Is(err, looppkg.ErrRunNotFound):
				continue
			case err != nil:
				result = errors.Join(result, err)
			case run.ProfileID == scope.ProfileID && run.WorkspaceID == workspace:
				labels[key] = run.LoopName
			}
		}
	}
	if len(apps) > 0 && d.state.deps.AppTokens != nil {
		tokens, err := d.state.deps.AppTokens.ListAppTokens(ctx, apptoken.StateActive)
		if err != nil {
			return labels, errors.Join(result, err)
		}
		for _, token := range tokens {
			if apps[token.ID] {
				labels["app:"+token.ID] = token.Name
			}
		}
	}
	return labels, result
}

// Session mutations publish while holding lineage locks. The Browser worker reads after publication.
type browserSessionChanges struct {
	mu      sync.Mutex
	pending map[browser.SessionScope]browserSessionBatch
	fence   func(browser.SessionScope)
	wake    chan struct{}
}

type browserSessionBatch struct {
	lifecycleID string
	renamed     map[string]bool
}

func (q *browserSessionChanges) enqueue(scope browser.SessionScope, id string) {
	q.enqueueChange(scope, id, false)
}

func (q *browserSessionChanges) enqueueChange(scope browser.SessionScope, id string, rename bool) {
	if id == "" || scope.ProfileID == "" || q.wake == nil {
		return
	}
	if !rename && q.fence != nil {
		q.fence(scope)
	}
	q.mu.Lock()
	first := q.pending == nil
	if first {
		q.pending = make(map[browser.SessionScope]browserSessionBatch)
	}
	batch := q.pending[scope]
	if rename {
		if batch.renamed == nil {
			batch.renamed = make(map[string]bool)
		}
		batch.renamed[id] = true
	} else {
		batch.lifecycleID = id
	}
	q.pending[scope] = batch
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
		(event.Kind != session.CatalogEventUpserted || event.ActivityOnly || event.ExecutionLocationChanged) {
		return
	}
	scope := browserSessionScope(event.ProfileID, event.WorkspaceID)
	q.enqueueChange(
		scope,
		cmp.Or(event.SideSessionID, event.SessionID),
		event.Kind == session.CatalogEventUpserted && event.NameChanged,
	)
}

func (q *browserSessionChanges) drain(ctx context.Context, manager browser.SessionEvents) error {
	q.mu.Lock()
	batch := q.pending
	q.pending = nil
	q.mu.Unlock()
	var result error
	for scope, changes := range batch {
		if err := ctx.Err(); err != nil {
			return errors.Join(result, err)
		}
		// A lineage refresh already publishes all listed tabs in this scope.
		if changes.lifecycleID == "" {
			manager.SessionNamesChanged(ctx, scope, changes.renamed)
		} else if err := manager.SessionChanged(ctx, scope, changes.lifecycleID); err != nil {
			result = errors.Join(result, fmt.Errorf("browser: reconcile session %q: %w", changes.lifecycleID, err))
		}
	}
	return result
}
