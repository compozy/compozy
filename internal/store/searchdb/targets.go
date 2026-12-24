package searchdb

import (
	"context"
	"database/sql"
)

// usedInPeriod reads the uses only when the last one is after the period, because each target keeps
// the time of its last use.
const usedInPeriod = `t.last_at >= ? AND (t.last_at < ? OR EXISTS (
	SELECT 1 FROM tool_target_uses AS u WHERE u.target_id = t.id AND u.used_at >= ? AND u.used_at < ?
))`

const fromPhraseTargets = `
FROM tool_targets_fts CROSS JOIN tool_targets AS t ON t.id = tool_targets_fts.rowid
WHERE tool_targets_fts MATCH ? AND t.kind = ? AND t.session_id IN (SELECT value FROM json_each(?))
	AND ` + usedInPeriod

// A change comes before a read, so that the limit never cuts a change to keep a read.
const selectPhraseTargets = `SELECT t.id` + fromPhraseTargets + `
ORDER BY t.action NOT IN ('read', 'execute') DESC, t.last_at DESC, t.id DESC
LIMIT ?`

const selectPhraseTargetSessions = `SELECT DISTINCT t.session_id` + fromPhraseTargets

// The unary plus keeps the index on session_id out, so the time index supplies the order and the
// read stops at the limit.
const selectNewestTargets = `SELECT t.id
FROM tool_targets AS t
WHERE t.kind = ? AND +t.session_id IN (SELECT value FROM json_each(?))
	AND ` + usedInPeriod + `
ORDER BY t.last_at DESC, t.id DESC
LIMIT ?`

const selectPickedTargets = `SELECT t.id, t.session_id, t.kind, t.action, t.target,
	SUM(u.uses), MAX(u.sequence), MAX(u.used_at)
FROM json_each(?) AS pick
CROSS JOIN tool_targets AS t ON t.id = pick.value
CROSS JOIN tool_target_uses AS u ON u.target_id = t.id
WHERE u.used_at >= ? AND u.used_at < ?
GROUP BY t.id`

// TargetQuery selects the files or the commands that a search must read.
type TargetQuery struct {
	// SessionIDs are the only sessions that can give a target or use a part of the limit.
	SessionIDs []string
	Kind       TargetKind
	// Phrases are match keys of three or more characters. A target must have one of them. Without a
	// phrase, the query selects the newest targets.
	Phrases []string
	Period  Period
	Limit   int
}

// FoundTarget is one file or command with its uses in the period of the query.
type FoundTarget struct {
	ID        int64
	SessionID string
	ToolTarget
}

// SearchTargets visits the candidates in no special order. It reports true when it left some out.
func (s *Store) SearchTargets(
	ctx context.Context, query TargetQuery, visit func(*FoundTarget),
) (more bool, err error) {
	if len(query.SessionIDs) == 0 {
		return false, nil
	}
	args, err := query.operands()
	if err != nil {
		return false, err
	}
	statement := selectNewestTargets
	if len(query.Phrases) > 0 {
		statement = selectPhraseTargets
	}
	err = s.snapshot(ctx, func(tx *sql.Tx) error {
		picked, left, err := pick(ctx, tx, statement, args, query.Limit)
		if err != nil {
			return err
		}
		more = left
		from, before := query.Period.bounds()
		// dynamic-sql: the statement shares its shape and its reader with the full-text reads.
		return readRows(ctx, tx, selectPickedTargets, []any{picked, from, before}, func(rows *sql.Rows) error {
			var found FoundTarget
			if err := rows.Scan(
				&found.ID, &found.SessionID, &found.Kind, &found.Action, &found.Target,
				&found.Uses, &found.LastSequence, &found.LastAt,
			); err != nil {
				return err
			}
			visit(&found)
			return nil
		})
	})
	return more && err == nil, err
}

// TargetSessions returns every session with a matching target. It needs a phrase and ignores the
// limit, because a session that is left out here gives no result at all.
func (s *Store) TargetSessions(ctx context.Context, query TargetQuery) (map[string]struct{}, error) {
	sessions := make(map[string]struct{})
	if len(query.SessionIDs) == 0 || len(query.Phrases) == 0 {
		return sessions, nil
	}
	args, err := query.operands()
	if err != nil {
		return nil, err
	}
	// dynamic-sql: sqlc cannot parse the MATCH operand of a table that it knows as a virtual table.
	err = readRows(ctx, s.readDB, selectPhraseTargetSessions, args, func(rows *sql.Rows) error {
		var id string
		if err := rows.Scan(&id); err != nil {
			return err
		}
		sessions[id] = struct{}{}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return sessions, nil
}

// operands gives the values of the phrase statements, and of the newest statement without a phrase.
func (q *TargetQuery) operands() ([]any, error) {
	permitted, err := jsonList(q.SessionIDs)
	if err != nil {
		return nil, err
	}
	from, before := q.Period.bounds()
	args := []any{string(q.Kind), permitted, from, before, from, before}
	if len(q.Phrases) > 0 {
		args = append([]any{matchExpression(q.Phrases, " OR ")}, args...)
	}
	return args, nil
}
