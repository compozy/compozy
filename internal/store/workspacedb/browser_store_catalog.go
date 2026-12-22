package workspacedb

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/workspacedb/sqlcgen"
)

var ErrBrowserRevision = errors.New("browser: the tab changed")

type BrowserTabGroup struct {
	HomeSessionID, CreatorKey string
	Color, Seq                int64
}

func browserRevisionResult(count int64, err error) error {
	if err != nil {
		return err
	}
	if count != 1 {
		return ErrBrowserRevision
	}
	return nil
}

func (d *DB) writeOpenBrowserTab(ctx context.Context, profile, id string,
	write func(context.Context, *sqlcgen.Queries, BrowserTab) error) error {
	return store.ExecuteWrite(ctx, d.db, func(ctx context.Context, tx *store.WriteTx) error {
		q := sqlcgen.New(tx)
		r, err := q.GetBrowserTab(ctx, sqlcgen.GetBrowserTabParams{ProfileID: profile, ID: id})
		if err != nil {
			return err
		}
		if r.ClosedAt.Valid || r.ShelvedAt.Valid {
			return sql.ErrNoRows
		}
		return write(ctx, q, browserTab(r))
	})
}

// CloseBrowserTabLife reads the current revision under the SQLite write lock.
// A zero life selects the current tab. A different life returns the row unchanged.
func (d *DB) CloseBrowserTabLife(
	ctx context.Context,
	profile, id string,
	life int64,
	reason string,
) (BrowserTab, error) {
	return d.closeBrowserTab(ctx, profile, id, life, reason, nil)
}

// CloseOpeningBrowserTab commits both the first row and its close when the driver is still attaching.
func (d *DB) CloseOpeningBrowserTab(ctx context.Context, tab BrowserTab, reason string) (BrowserTab, error) {
	return d.closeBrowserTab(ctx, tab.ProfileID, tab.ID, tab.Life, reason, &tab)
}

func (d *DB) closeBrowserTab(
	ctx context.Context,
	profile, id string,
	life int64,
	reason string,
	opening *BrowserTab,
) (BrowserTab, error) {
	var result BrowserTab
	err := store.ExecuteWrite(ctx, d.db, func(ctx context.Context, tx *store.WriteTx) error {
		q := sqlcgen.New(tx)
		current, err := q.GetBrowserTab(ctx, sqlcgen.GetBrowserTabParams{ProfileID: profile, ID: id})
		if errors.Is(err, sql.ErrNoRows) && opening != nil {
			if err := insertBrowserTab(ctx, q, *opening, max(time.Now().UnixMilli(), opening.CreatedAt)); err != nil {
				return err
			}
			current, err = q.GetBrowserTab(ctx, sqlcgen.GetBrowserTabParams{ProfileID: profile, ID: id})
		}
		if err != nil {
			return err
		}
		result = browserTab(current)
		if result.Closed || life != 0 && life != current.Life {
			return nil
		}
		now := sql.NullInt64{Int64: time.Now().UnixMilli(), Valid: true}
		err = browserRevisionResult(q.CloseBrowserTab(ctx, sqlcgen.CloseBrowserTabParams{
			ProfileID: profile, ID: id, Revision: current.Revision, ClosedAt: now, CloseReason: reason,
		}))
		if err != nil {
			return err
		}
		if _, err = q.CloseBrowserLoginsForTab(ctx, sqlcgen.CloseBrowserLoginsForTabParams{
			ProfileID: profile, TabID: id, ResolvedAt: now, CloseReason: reason,
		}); err != nil {
			return err
		}
		result.Closed, result.CloseApplied = true, true
		result.ClosedAt, result.UpdatedAt, result.CloseReason = now, now.Int64, reason
		result.Revision++
		result.Life++
		return nil
	})
	return result, err
}

func (d *DB) ReopenBrowserTab(ctx context.Context, tab BrowserTab, peers []BrowserTab) error {
	return store.ExecuteWrite(ctx, d.db, func(ctx context.Context, tx *store.WriteTx) error {
		q := sqlcgen.New(tx)
		if err := putBrowserGroup(ctx, q, tab); err != nil {
			return err
		}
		err := browserRevisionResult(q.ReopenBrowserTab(ctx, sqlcgen.ReopenBrowserTabParams{
			ProfileID: tab.ProfileID, ID: tab.ID, Revision: tab.Revision, UpdatedAt: time.Now().UnixMilli(),
		}))
		if err != nil {
			return err
		}
		for _, peer := range peers {
			if peer.ProfileID != tab.ProfileID || peer.HomeSessionID.String != tab.HomeSessionID.String ||
				peer.Closed || peer.ShelvedAt.Valid {
				return ErrBrowserRevision
			}
			if err := updateBrowserPlacement(ctx, q, peer); err != nil {
				return err
			}
		}
		return nil
	})
}

func updateBrowserPlacement(ctx context.Context, q *sqlcgen.Queries, tab BrowserTab) error {
	return browserRevisionResult(q.UpdateBrowserTabPlacement(ctx, sqlcgen.UpdateBrowserTabPlacementParams{
		ProfileID: tab.ProfileID, ID: tab.ID, Revision: tab.Revision, AnchorSessionID: tab.AnchorSessionID,
		HomeSessionID: tab.HomeSessionID, Position: tab.Position, Muted: boolInteger(tab.Muted),
		Pinned: boolInteger(tab.Pinned), ShelvedAt: tab.ShelvedAt,
	}))
}

func putBrowserGroup(ctx context.Context, q *sqlcgen.Queries, tab BrowserTab) error {
	g := tab.Group
	if g.CreatorKey == "" {
		return nil
	}
	if !tab.HomeSessionID.Valid || tab.HomeSessionID.String != g.HomeSessionID {
		return ErrBrowserRevision
	}
	return q.PutBrowserTabGroup(ctx, sqlcgen.PutBrowserTabGroupParams{
		ProfileID: tab.ProfileID, HomeSessionID: g.HomeSessionID, CreatorKey: g.CreatorKey, Color: g.Color, Seq: g.Seq,
	})
}

// SaveBrowserPlacements commits a move or reorder and its group assignments together.
// Supply Group only when a tab changes home or receives a new group assignment.
func (d *DB) SaveBrowserPlacements(ctx context.Context, profile string, tabs []BrowserTab) error {
	return store.ExecuteWrite(ctx, d.db, func(ctx context.Context, tx *store.WriteTx) error {
		q := sqlcgen.New(tx)
		groupsChanged := false
		for _, tab := range tabs {
			if tab.ProfileID != profile {
				return sql.ErrNoRows
			}
			if tab.Group.CreatorKey != "" {
				if err := putBrowserGroup(ctx, q, tab); err != nil {
					return err
				}
				groupsChanged = true
			}
			if err := updateBrowserPlacement(ctx, q, tab); err != nil {
				return err
			}
		}
		if groupsChanged {
			return q.PruneUnusedBrowserTabGroups(ctx, profile)
		}
		return nil
	})
}

func (d *DB) ListBrowserTabs(ctx context.Context, profile string) ([]BrowserTab, error) {
	rows, err := sqlcgen.New(d.db).ListBrowserTabs(ctx, profile)
	if err != nil {
		return nil, err
	}
	out := make([]BrowserTab, len(rows))
	for i, r := range rows {
		out[i] = browserTab(r)
	}
	return out, nil
}

func (d *DB) ListBrowserTabGroups(ctx context.Context, profile string) ([]BrowserTabGroup, error) {
	rows, err := sqlcgen.New(d.db).ListBrowserTabGroups(ctx, profile)
	if err != nil {
		return nil, err
	}
	out := make([]BrowserTabGroup, len(rows))
	for i, r := range rows {
		out[i] = BrowserTabGroup{r.HomeSessionID, r.CreatorKey, r.Color, r.Seq}
	}
	return out, nil
}

func (d *DB) ListPendingBrowserLogins(ctx context.Context, profile string) ([]BrowserLoginRequest, error) {
	rows, err := sqlcgen.New(d.db).ListPendingBrowserLogins(ctx, profile)
	if err != nil {
		return nil, err
	}
	out := make([]BrowserLoginRequest, len(rows))
	for i, r := range rows {
		out[i] = browserLogin(r)
	}
	return out, nil
}
