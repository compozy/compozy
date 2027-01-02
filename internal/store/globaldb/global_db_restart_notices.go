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

type restartNoticeCounts struct {
	counts store.RestartCounts
	paused bool
}

// The decision and the outbox mutation share the settlement transaction.
// A retry after a committed write sees no undecided profile for this restart.
func decideRestartNotices(
	ctx context.Context,
	exec globalSQLExecutor,
	restart sqlcgen.LatestRestartDecisionRow,
	at, ready time.Time,
) error {
	id := restart.ID
	q := sqlcgen.New(exec)
	profiles, err := q.RestartDecisionProfiles(ctx, id)
	if err != nil || len(profiles) == 0 {
		return err
	}
	rows, err := readRestartEntries(ctx, q, id, true)
	if err != nil {
		return err
	}
	counts, totals, hasItems := countRestartNotices(id, profiles, rows)
	for p, c := range counts {
		decision := sqlcgen.RecordRestartDecisionParams{ProfileID: p, RestartID: id}
		if c.counts.NeedsYou > 0 || c.counts.Pending > 0 {
			for i := range rows {
				if rows[i].ProfileID == p && rows[i].RestartID != id {
					c.counts.NeedsYou++
				}
			}
			decision.NoticeID, err = writeRestartNotice(ctx, q, p, id, at, c)
			if err != nil {
				return err
			}
		}
		if err := q.RecordRestartDecision(ctx, decision); err != nil {
			return err
		}
	}
	// The first pass commits a decision for every profile, including the permanent default profile.
	// New profiles and late results can change the report but must not repeat this observation.
	if restart.Decided == 0 && (hasItems || restart.Kind != "system" || restart.Cause != "") {
		if tx, ok := exec.(*outboxSignalExecutor); ok {
			tx.restart = &RestartSettlement{
				ID: id, Kind: restart.Kind, Counts: totals, LiveTerminals: restart.LiveTerminals,
				At: at, ReadyAt: ready,
			}
		}
	}
	return nil
}

func countRestartNotices(
	id string,
	profiles []string,
	rows []ReportEntry,
) (map[string]*restartNoticeCounts, store.RestartCounts, bool) {
	counts := make(map[string]*restartNoticeCounts, len(profiles))
	for _, p := range profiles {
		counts[p] = &restartNoticeCounts{}
	}
	var totals store.RestartCounts
	hasItems := false
	for i := range rows {
		row := &rows[i]
		if row.RestartID != id {
			continue
		}
		hasItems = true
		if row.Kind == "process" {
			continue
		}
		totals.AddOutcome(row.Outcome, 1)
		if c := counts[row.ProfileID]; c != nil {
			c.counts.AddOutcome(row.Outcome, 1)
			c.paused = c.paused || row.Reason == "crash_loop"
		}
	}
	return counts, totals, hasItems
}

// RestartSettlement describes the committed aggregate before any late results.
type RestartSettlement struct {
	ID, Kind      string
	Counts        store.RestartCounts
	LiveTerminals int64
	At, ReadyAt   time.Time
}

func (g *SessionRepo) SetRestartSettlementSignal(signal func(context.Context, RestartSettlement)) {
	h := g.outboxSignals
	h.mu.Lock()
	defer h.mu.Unlock()
	h.restartSettled = signal
}

func (h *outboxSignalHub) publishRestartSettlement(ctx context.Context, result RestartSettlement) {
	h.mu.RLock()
	signal := h.restartSettled
	h.mu.RUnlock()
	if signal != nil {
		signal(ctx, result)
	}
}

func writeRestartNotice(
	ctx context.Context,
	q *sqlcgen.Queries,
	profile, id string,
	at time.Time,
	summary *restartNoticeCounts,
) (string, error) {
	stamp := store.FormatTimestamp(at)
	prior, err := q.LastRestartNotice(
		ctx,
		sqlcgen.LastRestartNoticeParams{ProfileID: profile, Cutoff: store.FormatTimestamp(at.Add(-30 * time.Minute))},
	)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	action, title := "restart_report", "Restart report"
	if summary.paused {
		action, title = "restart_paused", "Automatic continuation paused"
	}
	c := summary.counts
	var parts []string
	for _, value := range []struct {
		label string
		total int64
	}{
		{"Needs you", c.NeedsYou}, {"Continued", c.Continued}, {"Relaunched", c.Relaunched},
		{"Reopened", c.Reopened}, {"Ended", c.Ended}, {"Pending", c.Pending},
	} {
		if value.total > 0 {
			parts = append(parts, fmt.Sprintf("%s: %d.", value.label, value.total))
		}
	}
	body := strings.Join(parts, " ")
	if prior != "" {
		return prior, q.UpdateRestartNotice(
			ctx,
			sqlcgen.UpdateRestartNoticeParams{
				ID:        prior,
				ProfileID: profile,
				Resource:  id,
				Action:    action,
				Title:     title,
				Body:      body,
				CreatedAt: stamp,
			},
		)
	}
	noticeID := "onot-" + id + "-" + profile //nolint:misspell // Existing notice ID prefix.
	return noticeID, q.InsertOperatorNotice(
		ctx,
		sqlcgen.InsertOperatorNoticeParams{
			ID:        noticeID,
			ProfileID: profile,
			Kind:      "warning",
			Action:    action,
			Resource:  id,
			Title:     title,
			Body:      body,
			CreatedAt: stamp,
		},
	)
}

// Complete an interrupted transaction before the next boot supersedes its report.
func (g *SessionRepo) RecoverRestartDecision(ctx context.Context, at time.Time) error {
	row, err := g.readQueries.LatestRestartDecision(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil || row.ReadyAt == "" {
		return err
	}
	return g.SettleRestart(ctx, row.ID, at)
}
