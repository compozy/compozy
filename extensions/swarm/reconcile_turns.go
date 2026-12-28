package swarm

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

const turnEventPageSize = 16

func catchUpTurnSpans(
	ctx context.Context, c call, id string, m memberCheck, turn *contracts.ExtensionSessionTurn,
) error {
	if turn == nil {
		return nil
	}
	var covered bool
	err := c.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM turn_spans
		WHERE swarm_id = ? AND member_name = ? AND turn_id = ?
			AND started_at IS NOT NULL AND (? = 'running' OR ended_at IS NOT NULL))`,
		id, m.name, turn.ID, turn.State).Scan(&covered)
	if err != nil || covered {
		return err
	}
	return readTurnPages(ctx, c, id, m)
}

// repairPreviousTurns runs even after finish. Close the query before calling the host or writing a page.
func repairPreviousTurns(ctx context.Context, c call, id string) error {
	rows, err := c.db.QueryContext(ctx, `SELECT member_name, previous_session_id FROM member_restarts
		WHERE swarm_id = ? AND step >= 4 AND events_read = 0 ORDER BY id`, id)
	if err != nil {
		return err
	}
	var previous []memberCheck
	for rows.Next() {
		var m memberCheck
		if err := rows.Scan(&m.name, &m.sessionID); err != nil {
			return errors.Join(err, rows.Close())
		}
		previous = append(previous, m)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	for _, m := range previous {
		err = errors.Join(err, readTurnPages(ctx, c, id, m))
	}
	return err
}

func readTurnPages(ctx context.Context, c call, id string, m memberCheck) error {
	return readSessionTurns(ctx, c, id, m, false)
}

func readSessionTurns(ctx context.Context, c call, id string, m memberCheck, drain bool) error {
	var cursor int64
	var previous, archived bool
	err := c.db.QueryRowContext(ctx, `SELECT events_cursor, 0, 0 FROM members
		WHERE swarm_id = ?1 AND name = ?2 AND session_id = ?3
		UNION ALL SELECT events_cursor, 1, step >= 5 FROM member_restarts
		WHERE swarm_id = ?1 AND member_name = ?2 AND previous_session_id = ?3 AND step >= 4 AND events_read = 0`,
		id, m.name, m.sessionID).Scan(&cursor, &previous, &archived)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	params := contracts.SessionEventsParams{
		WorkspaceID: c.workspace, SessionID: m.sessionID, Offset: cursor,
		Limit: turnEventPageSize, Forward: true, TopLevelOnly: true,
		Types: []string{
			sdk.SessionEventUserMessage, sdk.SessionEventSyntheticReentry, sdk.SessionEventDone, sdk.SessionEventError,
		},
	}
	// Bound each background pass. After a stop, read through the last event before the switch.
	for page := 0; drain || page < 4; page++ {
		var events []contracts.SessionEvent
		err := c.host.Request(ctx, sdk.HostAPIMethodSessionsEvents, params, &events)
		if err != nil {
			if !previous && isMissingWakeSession(err) {
				return nil
			}
			if !isSessionNotFound(err) {
				return err
			}
			events = nil
		}
		if len(events) > 0 {
			if err := storeTurnEventPage(ctx, c.db, id, m, params.Offset, events); err != nil {
				return err
			}
			params.Offset = events[len(events)-1].Sequence
		}
		if len(events) == params.Limit {
			continue
		}
		// An earlier session can start another turn until its archive. Only a later read completes its history.
		if !archived {
			return nil
		}
		_, err = c.db.ExecContext(ctx, `UPDATE member_restarts SET events_read = 1
			WHERE swarm_id = ? AND member_name = ? AND previous_session_id = ?`,
			id, m.name, m.sessionID)
		return err
	}
	return nil
}

func storeTurnEventPage(
	ctx context.Context, db *swarmStore, id string, m memberCheck, cursor int64, events []contracts.SessionEvent,
) error {
	return db.write(ctx, func(tx *sql.Tx) error {
		for _, event := range events {
			if event.Sequence <= cursor {
				return fmt.Errorf("swarm events cursor did not advance past %d", cursor)
			}
			cursor = event.Sequence
		}
		// The switch can commit while the host reads a page. Find the owner again in this transaction.
		result, err := tx.ExecContext(ctx, `UPDATE members SET events_cursor = MAX(events_cursor, ?)
			WHERE swarm_id = ? AND name = ? AND session_id = ?`, cursor, id, m.name, m.sessionID)
		if err != nil {
			return err
		}
		current, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if current == 0 {
			result, err = tx.ExecContext(ctx, `UPDATE member_restarts SET events_cursor = MAX(events_cursor, ?)
				WHERE swarm_id = ? AND member_name = ? AND previous_session_id = ? AND step >= 4 AND events_read = 0`,
				cursor, id, m.name, m.sessionID)
			if err != nil {
				return err
			}
			if n, err := result.RowsAffected(); err != nil || n == 0 {
				return err
			}
		}
		for _, event := range events {
			if err := storeTurnEvent(ctx, tx, id, m.name, event); err != nil {
				return err
			}
		}
		return nil
	})
}

func storeTurnEvent(ctx context.Context, tx *sql.Tx, id, name string, event contracts.SessionEvent) error {
	if event.TurnID == "" {
		return nil
	}
	at := event.Timestamp.UTC().Format(time.RFC3339Nano)
	switch event.Type {
	case sdk.SessionEventUserMessage, sdk.SessionEventSyntheticReentry:
		messageID := turnEventString(event.Data, "message_id")
		notice := name == roleLead && strings.HasPrefix(messageID, "swarm:"+id+":wake-notice:")
		_, err := tx.ExecContext(
			ctx,
			`INSERT INTO turn_spans (swarm_id, member_name, turn_id, started_at, provider_notice)
			VALUES (?, ?, ?, ?, ?) ON CONFLICT (swarm_id, member_name, turn_id)
			DO UPDATE SET started_at = COALESCE(turn_spans.started_at, excluded.started_at),
				provider_notice = MAX(turn_spans.provider_notice, excluded.provider_notice)`,
			id,
			name,
			event.TurnID,
			at,
			notice,
		)
		if err == nil && notice {
			_, err = tx.ExecContext(ctx, `UPDATE provider_notice_batches SET queue_entry_id = NULL
				WHERE swarm_id = ? AND queue_entry_id IS NOT NULL
				AND 'swarm:' || swarm_id || ':wake-notice:' || first_id = ?`, id, messageID)
			if err != nil {
				return fmt.Errorf("swarm %s: clear notice receipt for turn %s: %w", id, event.TurnID, err)
			}
		}
		if err == nil && !notice {
			_, err = tx.ExecContext(ctx, `UPDATE swarms SET quiet_since_ms = NULL,
				last_stall_notice_at = NULL WHERE id = ? AND quiet_since_ms <= ?`, id, event.Timestamp.UnixMilli())
		}
		return err
	case sdk.SessionEventDone, sdk.SessionEventError:
		reason := turnEventString(event.Data, "prompt_stop_reason")
		_, err := tx.ExecContext(ctx, `INSERT INTO turn_spans
			(swarm_id, member_name, turn_id, ended_at, end_reason, provider_error)
			VALUES (?, ?, ?, ?, ?, NULLIF(?, '')) ON CONFLICT (swarm_id, member_name, turn_id)
			DO UPDATE SET ended_at = excluded.ended_at, end_reason = excluded.end_reason,
				provider_error = excluded.provider_error`,
			id, name, event.TurnID, at, firstNonempty(reason, event.Type), turnProviderError(event.Data))
		if err == nil && event.Type == sdk.SessionEventError && name != roleLead {
			err = reportRateLimit(ctx, tx, id, name, event)
		}
		return err
	default:
		return nil
	}
}

var retryDelay = regexp.MustCompile(`(?i)\bretry[- ]after[: ]+([0-9.hms]+)\b`)

// Only the typed failure and a validated duration may cross into a lead notice.
func reportRateLimit(ctx context.Context, tx *sql.Tx, id, name string, event contracts.SessionEvent) error {
	if turnProviderError(event.Data) != providerRateLimited {
		return nil
	}
	message := name + " reached the provider rate limit."
	if delay := rateLimitDelay(event); delay > 0 {
		message += " The provider requested a retry after " + delay.String() + "."
	}
	// The event cursor can advance beyond the latest catalog snapshot. Keep
	// the safe summary on its turn until both sources identify the same turn.
	_, err := tx.ExecContext(ctx, `UPDATE turn_spans SET rate_limit = ?
		WHERE swarm_id = ? AND member_name = ? AND turn_id = ?`, message, id, name, event.TurnID)
	if err != nil {
		return fmt.Errorf("swarm %s: retain rate limit for member %s turn %s: %w", id, name, event.TurnID, err)
	}
	return publishCurrentRateLimit(ctx, tx, id, name)
}

// rateLimitDelay counts from the event to the reset time that the host reports. A host that does not
// report the time still sends the text of the provider.
func rateLimitDelay(event contracts.SessionEvent) time.Duration {
	if fields, ok := event.Data.(map[string]any); ok {
		retryAt := turnEventString(fields["provider_error"], "retry_at")
		if at, err := time.Parse(time.RFC3339, retryAt); err == nil {
			return at.Sub(event.Timestamp).Round(time.Second)
		}
	}
	parts := retryDelay.FindStringSubmatch(turnEventString(event.Data, "error"))
	if len(parts) != 2 {
		return 0
	}
	delay, err := time.ParseDuration(parts[1])
	if err != nil {
		return 0
	}
	return delay
}

func publishCurrentRateLimit(ctx context.Context, tx *sql.Tx, id, name string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO provider_notice_events (swarm_id, event_key, message)
		SELECT m.swarm_id, 'rate-limit:' || m.name || ':' || m.latest_turn_id, t.rate_limit
		FROM members m JOIN turn_spans t ON t.swarm_id = m.swarm_id AND t.member_name = m.name
			AND t.turn_id = m.latest_turn_id
		WHERE m.swarm_id = ? AND m.name = ? AND m.state = 'live' AND t.rate_limit IS NOT NULL
		ON CONFLICT (swarm_id, event_key) DO NOTHING`, id, name)
	if err != nil {
		return fmt.Errorf("swarm %s: publish rate limit for member %s: %w", id, name, err)
	}
	return nil
}

// turnProviderError returns the typed code of a provider failure, never its text.
func turnProviderError(data any) string {
	fields, ok := data.(map[string]any)
	if !ok {
		return ""
	}
	return turnEventString(fields["provider_error"], "code")
}

func turnEventString(data any, key string) string {
	fields, ok := data.(map[string]any)
	if !ok {
		return ""
	}
	if value, ok := fields[key].(string); ok {
		return value
	}
	return ""
}
