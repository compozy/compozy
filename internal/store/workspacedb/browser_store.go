package workspacedb

import (
	"context"
	"database/sql"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/workspacedb/sqlcgen"
)

// BrowserTab contains the fields needed to persist and restore a tab.
type BrowserTab struct {
	UpdatedAt                                              int64
	Background                                             bool
	LastURLFailed                                          bool
	RequestedRuntime                                       string
	Zoom                                                   float64
	ColorScheme                                            string
	ID, ProfileID, BrowserProfile                          string
	CreatorKind, CreatorID, OwnerSessionID, OwnerLoopRunID string
	Autonomous, VaultTainted, Closed                       bool
	TaintedSecretRefsJSON, LastURL, Title, ViewportJSON    string
}

func browserTab(row sqlcgen.BrowserTab) BrowserTab {
	// Rows from before the origin contract have no background marker.
	if !row.Background.Valid {
		row.CreatorKind = "human"
	}
	return BrowserTab{
		UpdatedAt:             row.UpdatedAt,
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
		Zoom:                  row.Zoom,
		ColorScheme:           row.ColorScheme,
	}
}

// SaveBrowserTab commits the tab and its recent URL together. Updates preserve the creator and Vault binding.
func (d *DB) SaveBrowserTab(ctx context.Context, tab BrowserTab, create bool) error {
	if tab.Zoom == 0 {
		tab.Zoom = 1
	}
	if tab.ColorScheme == "" {
		tab.ColorScheme = "system"
	}
	now := time.Now().UnixMilli()
	failed := sql.NullInt64{Int64: boolInteger(tab.LastURLFailed), Valid: true}
	return store.ExecuteWrite(ctx, d.db, func(ctx context.Context, tx *store.WriteTx) error {
		q := sqlcgen.New(tx)
		if create {
			err := q.InsertBrowserTab(ctx, sqlcgen.InsertBrowserTabParams{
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
				ViewportJson:          tab.ViewportJSON,
				Zoom:                  tab.Zoom,
				ColorScheme:           tab.ColorScheme,
				CreatedAt:             now,
				UpdatedAt:             now,
			})
			if err != nil {
				return err
			}
		} else {
			n, err := q.UpdateBrowserTab(ctx, sqlcgen.UpdateBrowserTabParams{
				ID:            tab.ID,
				ProfileID:     tab.ProfileID,
				LastUrl:       tab.LastURL,
				LastUrlFailed: failed,
				Title:         tab.Title,
				ViewportJson:  tab.ViewportJSON,
				Zoom:          tab.Zoom,
				ColorScheme:   tab.ColorScheme,
				UpdatedAt:     now,
			})
			if err != nil {
				return err
			}
			if n != 1 {
				return sql.ErrNoRows
			}
		}
		if tab.LastURL == "about:blank" {
			return nil
		}
		return q.UpsertBrowserRecentURL(ctx, sqlcgen.UpsertBrowserRecentURLParams{
			ProfileID: tab.ProfileID, Url: tab.LastURL, Title: tab.Title, VisitedAt: now,
		})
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
	n, err := sqlcgen.New(d.db).TaintBrowserTab(ctx, sqlcgen.TaintBrowserTabParams{
		ID: id, ProfileID: profile, TaintedSecretRefsJson: refs, UpdatedAt: time.Now().UnixMilli(),
	})
	return n == 1, err
}

func (d *DB) CloseBrowserTab(ctx context.Context, profile, id string) error {
	_, err := sqlcgen.New(d.db).CloseBrowserTab(ctx, sqlcgen.CloseBrowserTabParams{
		ProfileID: profile, ID: id, ClosedAt: sql.NullInt64{Valid: true, Int64: time.Now().UnixMilli()},
	})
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
