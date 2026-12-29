package swarm

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/sdk/go/contracts"
)

const (
	wakeNoticeInterval       = time.Minute
	maxWakeNoticeItems       = 64
	wakeRefusalHopLimit      = "message_hop_limit"
	wakeNoticeKeyPrefix      = "wake:"
	hopLimitActiveKey        = "hop_limit:active"
	hopLimitNoticeKeyPrefix  = "hop_limit:notice:"
	hopLimitTargetKeyPrefix  = "hop_limit:target:"
	markWakeNoticeBatchedSQL = "UPDATE outbox SET notice_batched = 1 WHERE id = ?"
)

type wakeNotice struct {
	firstID int64
	session string
	message string
}

func sendWakeNotice(ctx context.Context, c call, id string, now time.Time) error {
	if c.db.readOnly || c.host == nil {
		return nil
	}
	var notice wakeNotice
	err := c.db.write(ctx, func(tx *sql.Tx) error {
		var err error
		notice, err = claimWakeNotice(ctx, tx, id, now)
		return err
	})
	if err != nil || notice.firstID == 0 {
		return err
	}
	key := noticeKey(id, notice.firstID)
	noticeCtx, cancel := context.WithTimeout(ctx, wakeHostTimeout)
	defer cancel()
	result, err := c.host.PromptSession(noticeCtx, contracts.SessionsPromptParams{
		WorkspaceID:       c.workspace,
		SessionID:         notice.session,
		Message:           notice.message,
		IdempotencyKey:    key,
		MessageID:         key,
		Wait:              waitForAdmission,
		WhenBusy:          whenBusyQueue,
		RefuseIfStoppedBy: []string{stopActorHuman, callerSession},
	})
	if err != nil {
		return err
	}
	settleCtx, settleCancel := context.WithTimeout(context.WithoutCancel(ctx), wakeHostTimeout)
	defer settleCancel()
	_, err = c.db.ExecContext(settleCtx, `UPDATE provider_notice_batches SET sent = 1, queue_entry_id = NULLIF(?, '')
		WHERE swarm_id = ? AND first_id = ?`, result.QueueEntryID, id, notice.firstID)
	if err != nil {
		return fmt.Errorf("swarm %s: save queue receipt for notice %d: %w", id, notice.firstID, err)
	}
	return nil
}

func claimWakeNotice(ctx context.Context, tx *sql.Tx, id string, now time.Time) (wakeNotice, error) {
	var notice wakeNotice
	at := now.UnixMilli()
	if err := scheduleWakeNotice(ctx, tx, id, at+wakeNoticeInterval.Milliseconds()); err != nil {
		return notice, err
	}
	err := tx.QueryRowContext(ctx, `SELECT lead_session_id FROM swarms WHERE id = ? AND state = 'open'
		AND NOT EXISTS (SELECT 1 FROM provider_notice_batches WHERE swarm_id = ? AND last_attempt_ms > ?)`,
		id, id, at-wakeNoticeInterval.Milliseconds()).Scan(&notice.session)
	if errors.Is(err, sql.ErrNoRows) {
		return wakeNotice{}, nil
	}
	if err != nil {
		return wakeNotice{}, err
	}
	if err := suppressStaleAgyNotice(ctx, tx, id); err != nil {
		return wakeNotice{}, err
	}
	err = tx.QueryRowContext(ctx, `UPDATE provider_notice_batches SET last_attempt_ms = ?
		WHERE swarm_id = ? AND sent = 0 AND NOT EXISTS (
			SELECT 1 FROM provider_notice_events e WHERE e.swarm_id = provider_notice_batches.swarm_id
			AND e.event_key = ? || provider_notice_batches.first_id)
		RETURNING first_id, message`, at, id, agyDiscardedPrefix).
		Scan(&notice.firstID, &notice.message)
	if !errors.Is(err, sql.ErrNoRows) {
		return notice, err
	}
	err = tx.QueryRowContext(ctx, `UPDATE swarms SET wake_notice_due_ms = NULL
		WHERE id = ? AND wake_notice_due_ms <= ? RETURNING lead_session_id`, id, at).Scan(&notice.session)
	if errors.Is(err, sql.ErrNoRows) {
		return wakeNotice{}, nil
	}
	if err != nil {
		return wakeNotice{}, err
	}
	return reserveWakeNotice(ctx, tx, id, notice.session, at)
}

func scheduleWakeNotice(ctx context.Context, tx *sql.Tx, id string, due int64) error {
	_, err := tx.ExecContext(ctx, `UPDATE swarms SET wake_notice_due_ms = ?
		WHERE id = ? AND state = 'open' AND wake_notice_due_ms IS NULL AND (
			EXISTS (SELECT 1 FROM provider_notice_events WHERE swarm_id = ? AND batched = 0) OR
			EXISTS (SELECT 1 FROM outbox WHERE swarm_id = ? AND notice_batched = 0
				AND reason IN ('mention','report') AND state IN ('lost','refused')
				AND NOT (state = 'refused' AND COALESCE(last_error, '') = ?
					AND EXISTS (SELECT 1 FROM provider_notice_events WHERE swarm_id = ? AND event_key = ?))))`,
		due, id, id, id, wakeRefusalHopLimit, id, hopLimitActiveKey)
	return err
}

func reserveWakeNotice(ctx context.Context, tx *sql.Tx, id, lead string, at int64) (wakeNotice, error) {
	if err := dropObsoleteSilence(ctx, tx, id, time.UnixMilli(at)); err != nil {
		return wakeNotice{}, err
	}
	events, err := batchNoticeEvents(ctx, tx, id)
	if err != nil || len(events) == 0 {
		return wakeNotice{}, err
	}
	notice := wakeNotice{session: lead, message: formatNoticeBatch(id, events)}
	err = tx.QueryRowContext(ctx, `INSERT INTO provider_notice_batches (swarm_id, first_id, message, last_attempt_ms)
		SELECT ?, COALESCE(MAX(first_id), 0) + 1, ?, ? FROM provider_notice_batches WHERE swarm_id = ?
		RETURNING first_id`, id, notice.message, at, id).Scan(&notice.firstID)
	if err != nil {
		return wakeNotice{}, fmt.Errorf("swarm %s: reserve lead notice batch: %w", id, err)
	}
	if strings.HasPrefix(events[0].key, agyPlanNoticePrefix) {
		// The batch owns the immutable message now. Keep its ID on the scope marker.
		if _, err := tx.ExecContext(ctx, `UPDATE provider_notice_events SET message = ?
			WHERE swarm_id = ? AND event_key = ?`, notice.firstID, id, events[0].key); err != nil {
			return wakeNotice{}, fmt.Errorf("swarm %s: link Antigravity notice to batch: %w", id, err)
		}
	}
	return notice, nil
}

func batchNoticeEvents(ctx context.Context, tx *sql.Tx, id string) ([]noticeEvent, error) {
	// Retry cleanup with the notice batch. A notice failure must not undo a retirement.
	if _, err := tx.ExecContext(ctx, `DELETE FROM provider_notice_events
		WHERE swarm_id = ? AND batched = 0 AND event_key GLOB 'unconfirmed:*'
			AND NOT EXISTS (SELECT 1 FROM outbox o WHERE o.swarm_id = provider_notice_events.swarm_id
				AND o.state = 'sending' AND 'unconfirmed:' || o.idempotency_key = provider_notice_events.event_key)`,
		id); err != nil {
		return nil, fmt.Errorf("swarm %s: clear obsolete wake notices: %w", id, err)
	}
	if err := queueUnreadReportNotice(ctx, tx, id); err != nil {
		return nil, err
	}
	if err := foldUnbatchedHopLimitWakes(ctx, tx, id); err != nil {
		return nil, err
	}
	_, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO provider_notice_events (swarm_id, event_key, message)
		SELECT swarm_id, 'wake:' || id, 'Wake to ' || target_name || ': ' || COALESCE(last_error, state)
		FROM outbox WHERE swarm_id = ? AND notice_batched = 0 AND reason IN ('mention','report')
		AND state IN ('lost','refused') AND NOT (state = 'refused' AND COALESCE(last_error, '') = ?)
		ORDER BY id LIMIT ?`, id, wakeRefusalHopLimit, maxWakeNoticeItems)
	if err != nil {
		return nil, fmt.Errorf("swarm %s: stage wake failures for notice: %w", id, err)
	}
	events, err := pendingNoticeEvents(ctx, tx, id)
	if err != nil || len(events) == 0 {
		return nil, err
	}
	// Isolate a turn-scoped check so its expiry cannot discard another notice.
	for i, event := range events {
		if strings.HasPrefix(event.key, agyPlanNoticePrefix) {
			events = events[:max(1, i)]
			break
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE provider_notice_events SET batched = 1
		WHERE swarm_id = ? AND batched = 0 AND rowid <= ?`, id, events[len(events)-1].rowID); err != nil {
		return nil, fmt.Errorf("swarm %s: mark notice events batched: %w", id, err)
	}
	for _, event := range events {
		if wakeID, ok := strings.CutPrefix(event.key, wakeNoticeKeyPrefix); ok {
			if _, err := tx.ExecContext(ctx, markWakeNoticeBatchedSQL, wakeID); err != nil {
				return nil, fmt.Errorf("swarm %s: mark wake %s batched: %w", id, wakeID, err)
			}
		}
	}
	return events, nil
}

func queueProviderNotice(ctx context.Context, tx *sql.Tx, id, key, message string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO provider_notice_events (swarm_id, event_key, message)
		VALUES (?, ?, ?) ON CONFLICT (swarm_id, event_key) DO NOTHING`, id, key, message)
	return err
}

func hopLimitNoticeEventKey(wakeID int64) string {
	return hopLimitNoticeKeyPrefix + strconv.FormatInt(wakeID, 10)
}

func hopLimitTargetEventKey(target string) string {
	return hopLimitTargetKeyPrefix + target
}

func hopLimitNoticeMessage(target string) string {
	return fmt.Sprintf(
		"Wake to %s: %s (message chain limit reached). If action is still needed, ask the operator "+
			"to send a prompt or steer to reset the hop budget.",
		target, wakeRefusalHopLimit,
	)
}

func recordHopLimitNotice(ctx context.Context, tx *sql.Tx, w wake) error {
	if _, err := tx.ExecContext(ctx, markWakeNoticeBatchedSQL, w.id); err != nil {
		return fmt.Errorf("swarm %s: mark hop-limit wake %d batched: %w", w.swarmID, w.id, err)
	}
	if err := foldUnbatchedHopLimitWakes(ctx, tx, w.swarmID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO provider_notice_events (swarm_id, event_key, message, batched)
		VALUES (?, ?, ?, 1)
		ON CONFLICT (swarm_id, event_key) DO UPDATE SET message = CASE
			WHEN message = '' OR CAST(excluded.message AS INTEGER) > CAST(message AS INTEGER) THEN excluded.message
			ELSE message
		END`,
		w.swarmID, hopLimitTargetEventKey(w.target), strconv.FormatInt(w.id, 10)); err != nil {
		return fmt.Errorf("swarm %s: record hop-limit target %q for wake %d: %w", w.swarmID, w.target, w.id, err)
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO provider_notice_events (swarm_id, event_key, message, batched)
		VALUES (?, ?, ?, 1) ON CONFLICT (swarm_id, event_key) DO NOTHING`,
		w.swarmID, hopLimitActiveKey, strconv.FormatInt(w.id, 10))
	if err != nil {
		return fmt.Errorf("swarm %s: open hop-limit episode for wake %d: %w", w.swarmID, w.id, err)
	}
	opened, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("swarm %s: inspect hop-limit episode for wake %d: %w", w.swarmID, w.id, err)
	}
	if opened == 0 {
		return dropUnbatchedWakeNotice(ctx, tx, w.swarmID, w.id)
	}
	return stageHopLimitNoticeEvent(ctx, tx, w)
}

func stageHopLimitNoticeEvent(ctx context.Context, tx *sql.Tx, w wake) error {
	msg := hopLimitNoticeMessage(w.target)
	res, err := tx.ExecContext(ctx, `UPDATE provider_notice_events
		SET message = ?
		WHERE swarm_id = ? AND event_key = ? AND batched = 0`,
		msg, w.swarmID, wakeNoticeKeyPrefix+strconv.FormatInt(w.id, 10))
	if err != nil {
		return fmt.Errorf("swarm %s: update staged hop-limit notice for wake %d: %w", w.swarmID, w.id, err)
	}
	updated, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("swarm %s: inspect staged hop-limit notice for wake %d: %w", w.swarmID, w.id, err)
	}
	if updated > 0 {
		return nil
	}
	if err := queueProviderNotice(ctx, tx, w.swarmID, hopLimitNoticeEventKey(w.id), msg); err != nil {
		return fmt.Errorf("swarm %s: queue hop-limit notice for wake %d: %w", w.swarmID, w.id, err)
	}
	return nil
}

func dropUnbatchedWakeNotice(ctx context.Context, tx *sql.Tx, swarmID string, wakeID int64) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM provider_notice_events
		WHERE swarm_id = ? AND event_key = ? AND batched = 0`,
		swarmID, wakeNoticeKeyPrefix+strconv.FormatInt(wakeID, 10)); err != nil {
		return fmt.Errorf("swarm %s: drop duplicate staged notice for wake %d: %w", swarmID, wakeID, err)
	}
	return nil
}

type activeHopLimitEpisode struct {
	open    bool
	wakeID  int64
	targets map[string]int64
}

func loadActiveHopLimitEpisode(ctx context.Context, tx *sql.Tx, id string) (activeHopLimitEpisode, error) {
	rows, err := tx.QueryContext(ctx, `SELECT event_key, message FROM provider_notice_events
		WHERE swarm_id = ? AND (event_key = ? OR substr(event_key, 1, ?) = ?)`,
		id, hopLimitActiveKey, len(hopLimitTargetKeyPrefix), hopLimitTargetKeyPrefix)
	if err != nil {
		return activeHopLimitEpisode{}, fmt.Errorf("swarm %s: load active hop-limit episode: %w", id, err)
	}
	episode := activeHopLimitEpisode{targets: make(map[string]int64)}
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			return activeHopLimitEpisode{}, fmt.Errorf(
				"swarm %s: scan active hop-limit episode: %w", id, errors.Join(err, rows.Close()),
			)
		}
		if key == hopLimitActiveKey {
			episode.open = true
			if parsed, err := strconv.ParseInt(value, 10, 64); err == nil {
				episode.wakeID = parsed
			}
			continue
		}
		if target, ok := strings.CutPrefix(key, hopLimitTargetKeyPrefix); ok {
			var refusedID int64
			if parsed, err := strconv.ParseInt(value, 10, 64); err == nil {
				refusedID = parsed
			}
			episode.targets[target] = max(episode.targets[target], refusedID)
		}
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return activeHopLimitEpisode{}, fmt.Errorf("swarm %s: read active hop-limit episode: %w", id, err)
	}
	return episode, nil
}

type legacyHopTimelineRow struct {
	id            int64
	target        string
	state         string
	lastError     string
	noticeBatched bool
}

type foldedHopLimitState struct {
	episode        activeHopLimitEpisode
	episodeOpeners []wake
	suppressedIDs  []int64
}

func foldUnbatchedHopLimitWakes(ctx context.Context, tx *sql.Tx, id string) error {
	var minID sql.NullInt64
	err := tx.QueryRowContext(ctx, `SELECT MIN(id) FROM outbox
		WHERE swarm_id = ? AND notice_batched = 0 AND reason IN ('mention','report')
		AND state = 'refused' AND last_error = ?`, id, wakeRefusalHopLimit).Scan(&minID)
	if err != nil {
		return fmt.Errorf("swarm %s: check unbatched hop-limit wakes: %w", id, err)
	}
	if !minID.Valid {
		return nil
	}
	episode, err := loadActiveHopLimitEpisode(ctx, tx, id)
	if err != nil {
		return err
	}
	timeline, err := loadLegacyHopTimeline(ctx, tx, id, minID.Int64)
	if err != nil {
		return err
	}
	folded := foldedHopLimitState{episode: episode}
	for _, row := range timeline {
		if row.state == wakeRefused && row.lastError == wakeRefusalHopLimit && !row.noticeBatched {
			if !folded.episode.open {
				folded.episode.open = true
				folded.episode.wakeID = row.id
				folded.episodeOpeners = append(folded.episodeOpeners, wake{id: row.id, swarmID: id, target: row.target})
			} else {
				folded.suppressedIDs = append(folded.suppressedIDs, row.id)
			}
			folded.episode.targets[row.target] = max(folded.episode.targets[row.target], row.id)
			continue
		}
		if folded.episode.open {
			if refusedID, ok := folded.episode.targets[row.target]; ok && (refusedID == 0 || row.id > refusedID) {
				folded.episode.open = false
				folded.episode.wakeID = 0
				clear(folded.episode.targets)
			}
		}
	}
	return applyFoldedHopLimitState(ctx, tx, id, folded)
}

func loadLegacyHopTimeline(ctx context.Context, tx *sql.Tx, id string, minID int64) ([]legacyHopTimelineRow, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id, target_name, state, COALESCE(last_error, ''), notice_batched
		FROM outbox
		WHERE swarm_id = ? AND reason IN ('mention','report') AND id >= ?
		AND (
			(notice_batched = 0 AND state = 'refused' AND last_error = ?)
			OR state = 'admitted'
			OR (state = 'consumed' AND COALESCE(turn_id, '') <> '' AND COALESCE(last_error, '') = '')
		)
		ORDER BY id`, id, minID, wakeRefusalHopLimit)
	if err != nil {
		return nil, fmt.Errorf("swarm %s: query legacy hop-limit timeline: %w", id, err)
	}
	var timeline []legacyHopTimelineRow
	for rows.Next() {
		var row legacyHopTimelineRow
		if err := rows.Scan(&row.id, &row.target, &row.state, &row.lastError, &row.noticeBatched); err != nil {
			return nil, fmt.Errorf("swarm %s: scan legacy hop-limit timeline: %w", id, errors.Join(err, rows.Close()))
		}
		timeline = append(timeline, row)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, fmt.Errorf("swarm %s: read legacy hop-limit timeline: %w", id, err)
	}
	return timeline, nil
}

func applyFoldedHopLimitState(
	ctx context.Context, tx *sql.Tx, id string, folded foldedHopLimitState,
) error {
	for _, w := range folded.episodeOpeners {
		if _, err := tx.ExecContext(ctx, markWakeNoticeBatchedSQL, w.id); err != nil {
			return fmt.Errorf("swarm %s: mark folded hop-limit wake %d batched: %w", id, w.id, err)
		}
		if err := stageHopLimitNoticeEvent(ctx, tx, w); err != nil {
			return err
		}
	}
	for _, wakeID := range folded.suppressedIDs {
		if _, err := tx.ExecContext(ctx, markWakeNoticeBatchedSQL, wakeID); err != nil {
			return fmt.Errorf("swarm %s: mark suppressed hop-limit wake %d batched: %w", id, wakeID, err)
		}
		if err := dropUnbatchedWakeNotice(ctx, tx, id, wakeID); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM provider_notice_events
		WHERE swarm_id = ? AND (event_key = ? OR substr(event_key, 1, ?) = ?)`,
		id, hopLimitActiveKey, len(hopLimitTargetKeyPrefix), hopLimitTargetKeyPrefix); err != nil {
		return fmt.Errorf("swarm %s: sync folded hop-limit episode state: %w", id, err)
	}
	if !folded.episode.open {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO provider_notice_events (swarm_id, event_key, message, batched)
		VALUES (?, ?, ?, 1)`, id, hopLimitActiveKey, strconv.FormatInt(folded.episode.wakeID, 10)); err != nil {
		return fmt.Errorf("swarm %s: restore active hop-limit episode: %w", id, err)
	}
	for target, refusedID := range folded.episode.targets {
		if _, err := tx.ExecContext(ctx, `INSERT INTO provider_notice_events (swarm_id, event_key, message, batched)
			VALUES (?, ?, ?, 1)`, id, hopLimitTargetEventKey(target), strconv.FormatInt(refusedID, 10)); err != nil {
			return fmt.Errorf("swarm %s: restore hop-limit target %q: %w", id, target, err)
		}
	}
	return nil
}

func clearHopLimitNoticeOnRecovery(ctx context.Context, tx *sql.Tx, w wake) error {
	if err := foldUnbatchedHopLimitWakes(ctx, tx, w.swarmID); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx,
		`DELETE FROM provider_notice_events
		WHERE swarm_id = ? AND event_key = ?
			AND (message = '' OR CAST(message AS INTEGER) < ?)`,
		w.swarmID, hopLimitTargetEventKey(w.target), w.id)
	if err != nil {
		return fmt.Errorf("swarm %s: clear hop-limit target %q after wake %d: %w", w.swarmID, w.target, w.id, err)
	}
	cleared, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("swarm %s: inspect hop-limit target clear after wake %d: %w", w.swarmID, w.id, err)
	}
	if cleared == 0 {
		return nil
	}
	_, err = tx.ExecContext(ctx, `DELETE FROM provider_notice_events
		WHERE swarm_id = ? AND (event_key = ? OR substr(event_key, 1, ?) = ?)`,
		w.swarmID, hopLimitActiveKey, len(hopLimitTargetKeyPrefix), hopLimitTargetKeyPrefix)
	if err != nil {
		return fmt.Errorf("swarm %s: clear hop-limit episode after wake %d: %w", w.swarmID, w.id, err)
	}
	return nil
}
