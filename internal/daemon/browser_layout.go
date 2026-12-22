package daemon

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"

	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/store/workspacedb"
	"github.com/compozy/compozy/internal/windowmanager"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

type browserLayoutSource func(context.Context, string, string) (*browserLayoutIndex, error)

type browserLayoutIndex struct {
	tabs       map[string]windowmanager.BrowserHome
	next       map[string]string
	unresolved map[string]bool
	closed     func(string) (bool, error)
}

type browserLayoutLookup struct {
	ctx     context.Context
	profile string
	read    browserLayoutSource
	indexes map[string]*browserLayoutIndex
	pending map[string]bool
}

var _ windowmanager.BrowserHomeLookup = (*browserLayoutLookup)(nil)

func (l *browserLayoutLookup) LookupBrowserHome(
	workspace, computer, tab, sessionID string,
) (windowmanager.BrowserHome, bool) {
	if computer != "" {
		// Boot cannot wait for a remote computer. Keep its saved view.
		return windowmanager.BrowserHome{SessionID: sessionID, Restorable: true}, true
	}
	if l.ctx.Err() != nil {
		return windowmanager.BrowserHome{}, false
	}
	index, known := l.indexes[workspace]
	if !known && l.read != nil {
		var err error
		index, err = l.read(l.ctx, l.profile, workspace)
		if err != nil {
			slog.WarnContext(
				l.ctx,
				"Cannot read Browser layout",
				"workspace_id",
				workspace,
				"profile_id",
				l.profile,
				"error",
				err,
			)
			index = nil
		}
		l.indexes[workspace] = index
	}
	if index == nil || index.unresolved[tab] {
		return windowmanager.BrowserHome{}, false
	}
	home, found := index.tabs[tab]
	if !found {
		if l.pending[tab] {
			return windowmanager.BrowserHome{}, false
		}
		home.SessionID = sessionID
	} else {
		delete(l.pending, tab)
	}
	if sessionID != "" && index.closed != nil {
		closed, err := index.closed(sessionID)
		if err != nil {
			return windowmanager.BrowserHome{}, false
		}
		home.SessionClosed = closed
	}
	home.NextTabID = index.next[sessionID]
	return home, true
}

func (s *bootState) browserLayoutIndex(ctx context.Context, profile, workspace string) (*browserLayoutIndex, error) {
	return s.readBrowserLayoutIndex(ctx, browser.SessionScope{ProfileID: profile, WorkspaceID: workspace}, nil)
}

func (s *bootState) readBrowserLayoutIndex(
	ctx context.Context,
	scope browser.SessionScope,
	unresolved map[string]bool,
) (*browserLayoutIndex, error) {
	profile, workspace := scope.ProfileID, scope.WorkspaceID
	if s.browser == nil || s.browser.db == nil ||
		(workspace != workspaceaccess.UserSelector && !workspacepkg.IsWorkspaceIdentifier(workspace)) {
		return nil, nil
	}
	live := s.browser.BrowserLayoutTabs(scope)
	db, err := s.browser.db.Open(ctx, browser.WorkspaceStorageID(profile, workspace))
	if err != nil {
		return nil, err
	}
	rows, err := db.ListBrowserTabs(ctx, profile)
	if err != nil {
		return nil, err
	}
	groups, err := db.ListBrowserTabGroups(ctx, profile)
	if err != nil {
		return nil, err
	}
	index := newBrowserLayoutIndex(rows, groups, live, unresolved)
	index.closed = browserSessionClosed(ctx, browserSessionDirectory{s}, scope)
	return index, nil
}

func browserSessionClosed(
	ctx context.Context,
	directory browserSessionDirectory,
	scope browser.SessionScope,
) func(string) (bool, error) {
	return func(id string) (bool, error) {
		info, err := directory.read(ctx, id)
		if errors.Is(err, browser.ErrSessionUnknown) {
			return true, nil
		}
		if err != nil {
			return false, err
		}
		if browserSessionScope(info.ProfileID, info.WorkspaceID) != scope {
			return true, nil
		}
		return info.ArchivedAt != nil, nil
	}
}

func newBrowserLayoutIndex(
	rows []workspacedb.BrowserTab,
	groups []workspacedb.BrowserTabGroup,
	live map[string]*browser.TabSnapshot,
	unresolved map[string]bool,
) *browserLayoutIndex {
	if unresolved == nil {
		unresolved = make(map[string]bool)
	}
	index := &browserLayoutIndex{
		tabs:       make(map[string]windowmanager.BrowserHome),
		next:       make(map[string]string),
		unresolved: unresolved,
	}
	order := make(map[[2]string]int64, len(groups))
	for _, g := range groups {
		order[[2]string{g.HomeSessionID, g.CreatorKey}] = g.Seq
	}
	type entry struct {
		id              string
		pinned          bool
		group, position int64
	}
	var listed []entry
	for _, row := range rows {
		if index.unresolved[row.ID] || !row.HomeSessionID.Valid {
			index.unresolved[row.ID] = true
			continue
		}
		home := row.HomeSessionID.String
		open := !row.Closed && !row.ShelvedAt.Valid
		index.tabs[row.ID] = windowmanager.BrowserHome{
			SessionID:    home,
			LastActivity: time.UnixMilli(row.UpdatedAt),
			Restorable:   open,
		}
		if open {
			key := browser.LayoutGroup(row)
			listed = append(listed, entry{row.ID, row.Pinned, order[[2]string{home, key}], row.Position})
		}
	}
	for id, tab := range live {
		if _, stored := index.tabs[id]; stored || index.unresolved[id] {
			continue
		}
		index.tabs[id] = windowmanager.BrowserHome{
			SessionID:    tab.HomeSessionID,
			LastActivity: tab.LastActivityAt,
			Restorable:   true,
		}
		listed = append(listed, entry{id, tab.Pinned, int64(tab.Group.Order), tab.Position})
	}
	slices.SortFunc(listed, func(a, b entry) int {
		if a.pinned != b.pinned {
			if a.pinned {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(a.group, b.group), cmp.Compare(a.position, b.position), cmp.Compare(a.id, b.id))
	})
	for _, e := range listed {
		home := index.tabs[e.id].SessionID
		if index.next[home] == "" {
			index.next[home] = e.id
		}
	}
	return index
}
