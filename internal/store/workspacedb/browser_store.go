package workspacedb

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/workspacedb/sqlcgen"
)

// BrowserTab contains the fields needed to persist and restore a tab.
type BrowserTab struct {
	// Only the transaction that closed the tab sets CloseApplied.
	CloseApplied                                           bool
	AnchorSessionID, OpenerTabID, FaviconURL, CloseReason  string
	HomeSessionID                                          sql.NullString
	ClosedAt, ShelvedAt                                    sql.NullInt64
	Position, Revision, Life                               int64
	Pinned, Muted                                          bool
	Group                                                  BrowserTabGroup
	CreatedAt, UpdatedAt                                   int64
	Background                                             bool
	LastURLFailed                                          bool
	RequestedRuntime                                       string
	Zoom                                                   float64
	ColorScheme                                            string
	ID, ProfileID, BrowserProfile                          string
	CreatorKind, CreatorID, OwnerSessionID, OwnerLoopRunID string
	Autonomous, VaultTainted, Closed                       bool
	PositionJSON                                           string
	TaintedSecretRefsJSON, LastURL, Title, ViewportJSON    string
}

func browserTab(row sqlcgen.BrowserTab) BrowserTab {
	// Rows from before the origin contract have no background marker.
	if !row.Background.Valid {
		row.CreatorKind = "human"
	}
	return BrowserTab{
		AnchorSessionID:       row.AnchorSessionID,
		HomeSessionID:         row.HomeSessionID,
		OpenerTabID:           row.OpenerTabID.String,
		ClosedAt:              row.ClosedAt,
		ShelvedAt:             row.ShelvedAt,
		CloseReason:           row.CloseReason,
		Revision:              row.Revision,
		Life:                  row.Life,
		Position:              row.Position,
		Pinned:                row.Pinned != 0,
		Muted:                 row.Muted != 0,
		FaviconURL:            row.FaviconUrl,
		UpdatedAt:             row.UpdatedAt,
		CreatedAt:             row.CreatedAt,
		Background:            row.Background.Valid && row.Background.Int64 != 0,
		ID:                    row.ID,
		ProfileID:             row.ProfileID,
		BrowserProfile:        row.BrowserProfile,
		CreatorKind:           row.CreatorKind,
		CreatorID:             row.CreatorID,
		OwnerSessionID:        row.OwnerSessionID,
		OwnerLoopRunID:        row.OwnerLoopRunID,
		Autonomous:            row.Autonomous != 0,
		VaultTainted:          row.VaultTainted != 0,
		Closed:                row.ClosedAt.Valid,
		TaintedSecretRefsJSON: row.TaintedSecretRefsJson,
		LastURL:               row.LastUrl,
		LastURLFailed:         row.LastUrlFailed.Valid && row.LastUrlFailed.Int64 != 0,
		RequestedRuntime:      row.RequestedRuntime.String,
		Title:                 row.Title,
		ViewportJSON:          row.ViewportJson,
		PositionJSON:          row.PositionJson,
		Zoom:                  row.Zoom,
		ColorScheme:           row.ColorScheme,
	}
}

// SaveBrowserTab commits the workspace tab. Updates preserve the creator and Vault binding.
func (d *DB) SaveBrowserTab(ctx context.Context, tab BrowserTab, create bool) error {
	if tab.PositionJSON == "" {
		tab.PositionJSON = "{}"
	}
	if tab.Zoom == 0 {
		tab.Zoom = 1
	}
	if tab.ColorScheme == "" {
		tab.ColorScheme = "system"
	}
	// Order same-millisecond tab creation after the latest committed clear or switch.
	now := max(time.Now().UnixMilli(), tab.CreatedAt)
	failed := sql.NullInt64{Int64: boolInteger(tab.LastURLFailed), Valid: true}
	return store.ExecuteWrite(ctx, d.db, func(ctx context.Context, tx *store.WriteTx) error {
		q := sqlcgen.New(tx)
		if create {
			return insertBrowserTab(ctx, q, tab, now)
		}
		current, err := q.GetBrowserTab(ctx, sqlcgen.GetBrowserTabParams{ProfileID: tab.ProfileID, ID: tab.ID})
		if err != nil {
			return err
		}
		if current.ClosedAt.Valid || current.ShelvedAt.Valid || tab.Life != 0 && current.Life != tab.Life {
			return sql.ErrNoRows
		}
		if tab.Revision != 0 && current.Revision != tab.Revision {
			return ErrBrowserRevision
		}
		n, err := q.UpdateBrowserTab(ctx, sqlcgen.UpdateBrowserTabParams{
			Revision: current.Revision, FaviconUrl: tab.FaviconURL,
			ID:            tab.ID,
			ProfileID:     tab.ProfileID,
			LastUrl:       tab.LastURL,
			LastUrlFailed: failed,
			Title:         tab.Title,
			PositionJson:  tab.PositionJSON,
			ViewportJson:  tab.ViewportJSON,
			Zoom:          tab.Zoom,
			ColorScheme:   tab.ColorScheme,
			UpdatedAt:     now,
		})
		return browserRevisionResult(n, err)
	})
}

func insertBrowserTab(ctx context.Context, q *sqlcgen.Queries, tab BrowserTab, now int64) error {
	failed := sql.NullInt64{Int64: boolInteger(tab.LastURLFailed), Valid: true}
	if tab.PositionJSON == "" {
		tab.PositionJSON = "{}"
	}
	if err := putBrowserGroup(ctx, q, tab); err != nil {
		return err
	}
	return q.InsertBrowserTab(ctx, sqlcgen.InsertBrowserTabParams{
		AnchorSessionID:       tab.AnchorSessionID,
		HomeSessionID:         tab.HomeSessionID,
		OpenerTabID:           browserOptionalString(tab.OpenerTabID),
		Position:              tab.Position,
		Pinned:                boolInteger(tab.Pinned),
		Muted:                 boolInteger(tab.Muted),
		FaviconUrl:            tab.FaviconURL,
		ShelvedAt:             tab.ShelvedAt,
		ID:                    tab.ID,
		ProfileID:             tab.ProfileID,
		BrowserProfile:        tab.BrowserProfile,
		CreatorKind:           tab.CreatorKind,
		CreatorID:             tab.CreatorID,
		OwnerSessionID:        tab.OwnerSessionID,
		OwnerLoopRunID:        tab.OwnerLoopRunID,
		Autonomous:            boolInteger(tab.Autonomous),
		Background:            sql.NullInt64{Int64: boolInteger(tab.Background), Valid: true},
		VaultTainted:          boolInteger(tab.VaultTainted),
		TaintedSecretRefsJson: tab.TaintedSecretRefsJSON,
		LastUrl:               tab.LastURL,
		LastUrlFailed:         failed,
		RequestedRuntime:      sql.NullString{String: tab.RequestedRuntime, Valid: tab.RequestedRuntime != ""},
		Title:                 tab.Title,
		PositionJson:          tab.PositionJSON,
		ViewportJson:          tab.ViewportJSON,
		Zoom:                  tab.Zoom,
		ColorScheme:           tab.ColorScheme,
		CreatedAt:             now,
		UpdatedAt:             now,
	})
}

func (d *DB) GetBrowserTab(ctx context.Context, profile, id string) (BrowserTab, error) {
	row, err := sqlcgen.New(d.db).GetBrowserTab(ctx, sqlcgen.GetBrowserTabParams{ProfileID: profile, ID: id})
	return browserTab(row), err
}

func (d *DB) ListOpenBrowserTabs(ctx context.Context, profile string) ([]BrowserTab, error) {
	rows, err := sqlcgen.New(d.db).ListOpenBrowserTabs(ctx, profile)
	if err != nil {
		return nil, err
	}
	tabs := make([]BrowserTab, len(rows))
	for i, row := range rows {
		tabs[i] = browserTab(row)
	}
	return tabs, nil
}

func (d *DB) TaintBrowserTab(ctx context.Context, profile, id, refs string) (bool, error) {
	err := d.writeOpenBrowserTab(ctx, profile, id, func(ctx context.Context, q *sqlcgen.Queries, tab BrowserTab) error {
		return browserRevisionResult(q.TaintBrowserTab(ctx, sqlcgen.TaintBrowserTabParams{
			ID:                    id,
			ProfileID:             profile,
			Revision:              tab.Revision,
			TaintedSecretRefsJson: refs,
			UpdatedAt:             time.Now().UnixMilli(),
		}))
	})
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

func (d *DB) CloseBrowserTab(ctx context.Context, profile, id string) error {
	_, err := d.CloseBrowserTabLife(ctx, profile, id, 0, "")
	return err
}

type BrowserArtifact struct {
	ID, ProfileID, TabID, Kind, Path, Filename, MIMEType, Digest string
	Bytes, CreatedAt, ExpiresAt                                  int64
	DismissedAt                                                  sql.NullInt64
}

func browserArtifact(row sqlcgen.BrowserArtifact) BrowserArtifact {
	return BrowserArtifact{
		ID:          row.ID,
		ProfileID:   row.ProfileID,
		TabID:       row.TabID.String,
		Kind:        row.Kind,
		Path:        row.Path,
		Filename:    row.Filename,
		MIMEType:    row.MimeType,
		Digest:      row.Digest,
		Bytes:       row.Bytes,
		CreatedAt:   row.CreatedAt,
		ExpiresAt:   row.ExpiresAt,
		DismissedAt: row.DismissedAt,
	}
}

func (d *DB) InsertBrowserArtifact(ctx context.Context, row BrowserArtifact) error {
	return sqlcgen.New(d.db).InsertBrowserArtifact(ctx, sqlcgen.InsertBrowserArtifactParams{
		ID:        row.ID,
		ProfileID: row.ProfileID,
		TabID:     browserOptionalString(row.TabID),
		Kind:      row.Kind,
		Path:      row.Path,
		Filename:  row.Filename,
		MimeType:  row.MIMEType,
		Digest:    row.Digest,
		Bytes:     row.Bytes,
		CreatedAt: row.CreatedAt,
		ExpiresAt: row.ExpiresAt,
	})
}

func (d *DB) GetBrowserArtifact(ctx context.Context, profile, id string) (BrowserArtifact, error) {
	row, err := sqlcgen.New(d.db).GetBrowserArtifact(ctx, sqlcgen.GetBrowserArtifactParams{ProfileID: profile, ID: id})
	return browserArtifact(row), err
}

func (d *DB) ListBrowserArtifacts(ctx context.Context, profile string, limit int64) ([]BrowserArtifact, error) {
	rows, err := sqlcgen.New(d.db).
		ListBrowserArtifacts(ctx, sqlcgen.ListBrowserArtifactsParams{ProfileID: profile, PageSize: limit})
	if err != nil {
		return nil, err
	}
	artifacts := make([]BrowserArtifact, len(rows))
	for i, row := range rows {
		artifacts[i] = browserArtifact(row)
	}
	return artifacts, nil
}

// A stale notice has the same result as a repeated dismissal.
func (d *DB) DismissBrowserDownload(ctx context.Context, profile, tab, id string) error {
	_, err := sqlcgen.New(d.db).DismissBrowserDownload(ctx, sqlcgen.DismissBrowserDownloadParams{
		ProfileID: profile,
		TabID:     browserOptionalString(tab),
		ID:        id,
		NowMs:     sql.NullInt64{Int64: time.Now().UnixMilli(), Valid: true},
	})
	return err
}

func (d *DB) DeleteBrowserArtifact(ctx context.Context, profile, id string) error {
	_, err := sqlcgen.New(d.db).
		DeleteBrowserArtifact(ctx, sqlcgen.DeleteBrowserArtifactParams{ProfileID: profile, ID: id})
	return err
}

func browserOptionalString(value string) sql.NullString {
	return sql.NullString{String: value, Valid: value != ""}
}
