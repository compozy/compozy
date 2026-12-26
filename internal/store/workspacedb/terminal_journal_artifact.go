package workspacedb

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/compozy/compozy/internal/store/workspacedb/sqlcgen"
)

// InsertTerminalArtifact retains metadata for one command spill artifact.
func (d *DB) InsertTerminalArtifact(ctx context.Context, artifact TerminalArtifactWrite) error {
	err := sqlcgen.New(d.db).InsertTerminalArtifact(ctx, sqlcgen.InsertTerminalArtifactParams{
		ID: artifact.ID, TerminalID: nullableString(artifact.TerminalID), CommandID: artifact.CommandID,
		ProfileID: artifact.ProfileID, Digest: artifact.Digest, Path: artifact.Path,
		Bytes: artifact.Bytes, ExpiresAt: artifact.ExpiresAt,
	})
	if err != nil {
		return fmt.Errorf("store: insert terminal artifact %q: %w", artifact.ID, err)
	}
	return nil
}

// TerminalArtifact returns retained metadata by id.
func (d *DB) TerminalArtifact(ctx context.Context, id string) (TerminalArtifactRecord, error) {
	row, err := sqlcgen.New(d.db).GetTerminalArtifact(ctx, id)
	if err != nil {
		return TerminalArtifactRecord{}, fmt.Errorf("store: get terminal artifact %q: %w", id, err)
	}
	return TerminalArtifactRecord{
		ID: row.ID, TerminalID: stringPointer(row.TerminalID), CommandID: row.CommandID,
		ProfileID: row.ProfileID, Digest: row.Digest, Path: row.Path,
		Bytes: row.Bytes, ExpiresAt: row.ExpiresAt,
	}, nil
}

// TerminalRecording returns retained recording metadata by id.
func (d *DB) TerminalRecording(ctx context.Context, id string) (TerminalRecordingRecord, error) {
	row, err := sqlcgen.New(d.db).GetTerminalRecording(ctx, id)
	if err != nil {
		return TerminalRecordingRecord{}, fmt.Errorf("store: get terminal recording %q: %w", id, err)
	}
	return TerminalRecordingRecord{
		ID: row.ID, TerminalID: row.TerminalID, ProfileID: row.ProfileID,
		Digest: row.Digest, Path: row.Path, StartedAt: row.StartedAt,
		StoppedAt: int64Pointer(row.StoppedAt), Bytes: row.Bytes, ExpiresAt: row.ExpiresAt,
	}, nil
}

// TerminalFileSweep tracks one fixed cutoff across short, independently locked batches.
// Advance past each attempted row. A new sweep retries failures that still exist.
type TerminalFileSweep struct {
	ExpiresAt    int64
	Remove       func(string) error
	AliasPath    func(string) string
	artifacts    terminalFileCursor
	recordings   terminalFileCursor
	firstFailure error
}

type terminalFileCursor struct {
	expiresAt sql.NullInt64
	id        string
}

func (c *terminalFileCursor) advance(expiresAt int64, id string) {
	c.expiresAt = sql.NullInt64{Int64: expiresAt, Valid: true}
	c.id = id
}

func (s *TerminalFileSweep) alias(path string) string {
	if s.AliasPath != nil {
		return s.AliasPath(path)
	}
	return path
}

func (s *TerminalFileSweep) removed(path string) bool {
	if err := s.Remove(path); err != nil {
		if s.firstFailure == nil {
			s.firstFailure = err
		}
		return false
	}
	return true
}

// SweepExpiredTerminalFiles processes at most one page per file kind. The caller releases
// the journal lock between pages. The final page reports the first failed removal.
func (d *DB) SweepExpiredTerminalFiles(ctx context.Context, sweep *TerminalFileSweep) (bool, error) {
	const batchSize = 250
	queries := sqlcgen.New(d.db)
	artifacts, err := queries.ListExpiredTerminalArtifacts(ctx, sqlcgen.ListExpiredTerminalArtifactsParams{
		ExpiresAt: sweep.ExpiresAt, BatchSize: batchSize,
		AfterExpiresAt: sweep.artifacts.expiresAt, AfterID: sweep.artifacts.id,
	})
	if err != nil {
		return false, fmt.Errorf("store: list expired terminal artifacts: %w", err)
	}
	recordings, err := queries.ListExpiredTerminalRecordings(ctx, sqlcgen.ListExpiredTerminalRecordingsParams{
		ExpiresAt: sweep.ExpiresAt, BatchSize: batchSize,
		AfterExpiresAt: sweep.recordings.expiresAt, AfterID: sweep.recordings.id,
	})
	if err != nil {
		return false, fmt.Errorf("store: list expired terminal recordings: %w", err)
	}
	if len(recordings) > 0 {
		// Clear only the selected links, even if another writer changes the eligible rows.
		ids := make([]sql.NullString, len(recordings))
		for i := range recordings {
			ids[i] = nullableString(&recordings[i].ID)
		}
		if err := queries.ClearExpiredTerminalRecordingLinks(ctx, ids); err != nil {
			return false, fmt.Errorf("store: clear expired terminal recording links: %w", err)
		}
	}
	for _, artifact := range artifacts {
		sweep.artifacts.advance(artifact.ExpiresAt, artifact.ID)
		refs, countErr := queries.CountOtherTerminalArtifactPathRefs(
			ctx,
			sqlcgen.CountOtherTerminalArtifactPathRefsParams{
				Path: artifact.Path, AliasPath: sweep.alias(artifact.Path), ID: artifact.ID,
			},
		)
		if countErr != nil {
			return false, fmt.Errorf("store: count terminal artifact path references %q: %w", artifact.ID, countErr)
		}
		if refs == 0 && !sweep.removed(artifact.Path) {
			continue
		}
		if err := queries.DeleteTerminalArtifact(ctx, artifact.ID); err != nil {
			return false, fmt.Errorf("store: delete expired terminal artifact %q: %w", artifact.ID, err)
		}
	}
	for _, recording := range recordings {
		sweep.recordings.advance(recording.ExpiresAt, recording.ID)
		refs, countErr := queries.CountOtherTerminalRecordingPathRefs(
			ctx,
			sqlcgen.CountOtherTerminalRecordingPathRefsParams{
				Path: recording.Path, AliasPath: sweep.alias(recording.Path), ID: recording.ID,
			},
		)
		if countErr != nil {
			return false, fmt.Errorf("store: count terminal recording path references %q: %w", recording.ID, countErr)
		}
		if refs == 0 && !sweep.removed(recording.Path) {
			continue
		}
		if err := queries.DeleteTerminalRecording(ctx, recording.ID); err != nil {
			return false, fmt.Errorf("store: delete expired terminal recording %q: %w", recording.ID, err)
		}
	}
	if len(artifacts) == batchSize || len(recordings) == batchSize {
		return true, nil
	}
	return false, sweep.firstFailure
}

func stringPointer(value sql.NullString) *string {
	if !value.Valid {
		return nil
	}
	return new(value.String)
}

func int64Pointer(value sql.NullInt64) *int64 {
	if !value.Valid {
		return nil
	}
	return new(value.Int64)
}
