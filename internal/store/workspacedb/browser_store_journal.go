package workspacedb

import (
	"context"
	"database/sql"

	"github.com/compozy/compozy/internal/store/workspacedb/sqlcgen"
)

type BrowserJournalEntry struct {
	ID, ProfileID, TabID, ActorID, ActorKind             string
	SessionID, LoopRunID, Kind, URL, Summary, ArtifactID string
	CreatedAt, DurationMS                                int64
	TabTitle, ActorLabel, Outcome, ErrorCode, DetailJSON string
}

func (d *DB) InsertBrowserJournalEntry(ctx context.Context, e BrowserJournalEntry) error {
	n, err := sqlcgen.New(d.db).InsertBrowserJournalEntry(ctx, sqlcgen.InsertBrowserJournalEntryParams{
		ID:         e.ID,
		ProfileID:  e.ProfileID,
		TabID:      e.TabID,
		ActorID:    e.ActorID,
		ActorKind:  e.ActorKind,
		SessionID:  browserOptionalString(e.SessionID),
		LoopRunID:  browserOptionalString(e.LoopRunID),
		Kind:       e.Kind,
		Url:        e.URL,
		Summary:    e.Summary,
		ArtifactID: browserOptionalString(e.ArtifactID),
		CreatedAt:  e.CreatedAt,
		TabTitle:   browserOptionalString(e.TabTitle),
		ActorLabel: browserOptionalString(e.ActorLabel),
		Outcome:    browserOptionalString(e.Outcome),
		ErrorCode:  browserOptionalString(e.ErrorCode),
		DetailJson: browserOptionalString(e.DetailJSON),
		DurationMs: e.DurationMS,
	})
	if err == nil && n != 1 {
		return sql.ErrNoRows
	}
	return err
}

func DeleteBrowserJournalEntry(ctx context.Context, tx *sql.Tx, profile, id string) error {
	_, err := sqlcgen.New(tx).
		DeleteBrowserJournalEntry(ctx, sqlcgen.DeleteBrowserJournalEntryParams{ProfileID: profile, ID: id})
	return err
}

// DeleteBrowserJournalArtifact returns the file to remove after the caller commits the prune transaction.
func DeleteBrowserJournalArtifact(ctx context.Context, tx *sql.Tx, profile, id string) (string, error) {
	q := sqlcgen.New(tx)
	row, err := q.GetBrowserArtifact(ctx, sqlcgen.GetBrowserArtifactParams{ProfileID: profile, ID: id})
	if err != nil {
		return "", err
	}
	n, err := q.DeleteBrowserArtifact(ctx, sqlcgen.DeleteBrowserArtifactParams{ProfileID: profile, ID: id})
	if err != nil || n != 1 {
		return "", err
	}
	return row.Path, nil
}

func PruneClosedBrowserTabs(ctx context.Context, tx *sql.Tx, profile string, cutoff int64) error {
	q := sqlcgen.New(tx)
	_, err := q.PruneClosedBrowserTabs(ctx, sqlcgen.PruneClosedBrowserTabsParams{
		ProfileID: profile, Cutoff: cutoff,
	})
	if err != nil {
		return err
	}
	return q.PruneUnusedBrowserTabGroups(ctx, profile)
}

type BrowserVisit struct {
	URL, Title string
	VisitedAt  int64
}

func (d *DB) ListCommittedBrowserVisits(ctx context.Context, profile string) ([]BrowserVisit, error) {
	rows, err := sqlcgen.New(d.db).ListCommittedBrowserVisits(ctx, profile)
	if err != nil {
		return nil, err
	}
	visits := make([]BrowserVisit, 0, len(rows))
	for _, row := range rows {
		visits = append(visits, BrowserVisit{URL: row.Url, Title: row.Title, VisitedAt: row.VisitedAt})
	}
	return visits, nil
}
