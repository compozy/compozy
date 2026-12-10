package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

// SchedulerPauseState captures the singleton scheduler pause row persisted in scheduler_pause.
type SchedulerPauseState struct {
	Paused    bool
	PausedBy  string
	PausedAt  time.Time
	Reason    string
	UpdatedAt time.Time
}

// GetSchedulerPause returns the singleton scheduler pause state.
func (g *SchedulerRepo) GetSchedulerPause(ctx context.Context) (SchedulerPauseState, error) {
	if err := g.checkReady(ctx, "get scheduler pause state"); err != nil {
		return SchedulerPauseState{}, err
	}
	row, err := g.readQueries.GetSchedulerPause(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return SchedulerPauseState{}, nil
	}
	if err != nil {
		return SchedulerPauseState{}, fmt.Errorf("store: get scheduler pause state: %w", err)
	}
	return schedulerPauseStateFromSQLC(row), nil
}

// SetSchedulerPaused marks the scheduler-wide pause singleton as paused.
func (g *SchedulerRepo) SetSchedulerPaused(
	ctx context.Context,
	actor string,
	reason string,
) (SchedulerPauseState, error) {
	if err := g.checkReady(ctx, "pause scheduler"); err != nil {
		return SchedulerPauseState{}, err
	}
	now := g.now().UTC()
	if err := g.executeWriteQuery(
		ctx,
		"globaldb.SetSchedulerPaused",
		func(ctx context.Context, queries *sqlcgen.Queries) error {
			return queries.SetSchedulerPaused(ctx, sqlcgen.SetSchedulerPausedParams{
				PausedBy:  strings.TrimSpace(actor),
				PausedAt:  sql.NullString{String: store.FormatTimestamp(now), Valid: true},
				Reason:    strings.TrimSpace(reason),
				UpdatedAt: store.FormatTimestamp(now),
			})
		},
	); err != nil {
		return SchedulerPauseState{}, fmt.Errorf("store: pause scheduler: %w", err)
	}
	return g.GetSchedulerPause(ctx)
}

// SetSchedulerResumed clears the scheduler-wide pause singleton.
func (g *SchedulerRepo) SetSchedulerResumed(ctx context.Context) (SchedulerPauseState, error) {
	if err := g.checkReady(ctx, "resume scheduler"); err != nil {
		return SchedulerPauseState{}, err
	}
	now := g.now().UTC()
	if err := g.executeWriteQuery(
		ctx,
		"globaldb.SetSchedulerResumed",
		func(ctx context.Context, queries *sqlcgen.Queries) error {
			return queries.SetSchedulerResumed(ctx, store.FormatTimestamp(now))
		},
	); err != nil {
		return SchedulerPauseState{}, fmt.Errorf("store: resume scheduler: %w", err)
	}
	return g.GetSchedulerPause(ctx)
}

func schedulerPauseStateFromSQLC(row sqlcgen.GetSchedulerPauseRow) SchedulerPauseState {
	state := SchedulerPauseState{
		Paused:   row.Paused != 0,
		PausedBy: strings.TrimSpace(row.PausedBy),
		Reason:   strings.TrimSpace(row.Reason),
	}
	// paused_at and updated_at are observability fields; `paused` is the authoritative
	// signal. A non-canonical timestamp (e.g. a SQLite CURRENT_TIMESTAMP default) must
	// never disable the scheduler control plane, so both are parsed best-effort.
	if row.PausedAt.Valid {
		if pausedAt, parseErr := store.ParseNullableTimestamp(row.PausedAt.String); parseErr == nil &&
			pausedAt != nil {
			state.PausedAt = *pausedAt
		}
	}
	if updatedAt, parseErr := store.ParseTimestamp(row.UpdatedAt); parseErr == nil {
		state.UpdatedAt = updatedAt
	}
	return state
}
