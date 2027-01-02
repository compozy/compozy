package globaldb

import (
	"context"
	"database/sql"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/instancemove"
	"github.com/compozy/compozy/internal/store"
)

type moveTable struct {
	name, columns, filter string
	merge                 bool
}

// The destination installs trigger resources before it restores the replay queue.
const localDiscardRoute = `(SELECT json_set(json_extract(?9,'$.routing_json'),
 '$.ProfileID',?2,'$.WorkspaceID',?4,
 '$.EndpointSlug',coalesce(json_extract(spec,'$.endpoint_slug'),''),
 '$.WebhookID',coalesce(json_extract(spec,'$.webhook_id'),''))
 FROM (SELECT (SELECT spec_json FROM resource_records WHERE kind='automation.trigger'
 AND id=json_extract(?9,'$.trigger_id') AND json_extract(spec_json,'$.profile_id')=?2
 AND coalesce(json_extract(spec_json,'$.workspace_id'),'')=?4) AS spec))`

const (
	movePicks             = "agent_instance_proposal_picks"
	moveDiscards          = "automation_discarded_events"
	moveDeliveries        = "agent_deliveries"
	moveDeliverySources   = "agent_delivery_sources"
	movePayloadColumn     = "payload"
	moveInstanceIDColumn  = "instance_id"
	moveWorkspaceIDColumn = "workspace_id"
	moveOriginColumn      = "origin"
	moveCasesTable        = "cases"
	moveOwned             = moveInstanceIDColumn + "=?1"
	moveMemory            = "profile_id=?2 AND agent_name=?3 AND origin=?5"
	moveCase              = "case_id IN (SELECT id FROM " + moveCasesTable + " WHERE " + moveOwned + ")"
	moveAttempt           = "attempt_id IN (SELECT id FROM case_attempts WHERE " + moveCase + ")"
	moveReport            = "report_id IN (SELECT id FROM agent_instance_reports WHERE instance_id=?1)"
	moveJob               = "job_id IN (SELECT value FROM json_each(?7))"
	moveTrigger           = "trigger_id IN (SELECT value FROM json_each(?8))"
	moveDelivery          = "profile_id=?2 AND agent_name=?3 AND coalesce(workspace_id,'')=?4"
)

type moveData map[string][]jsontext.Value

type moveScope struct {
	args []any
}

func scopeForMove(x *instancemove.Transfer, endpoint instancemove.Endpoint, state *moveCopyState) (moveScope, error) {
	jobs, err := json.Marshal(state.Jobs)
	if err != nil {
		return moveScope{}, err
	}
	triggers, err := json.Marshal(state.Triggers)
	if err != nil {
		return moveScope{}, err
	}
	cutoff := store.FormatTimestamp(state.At.AddDate(0, 0, -30))
	return moveScope{
		[]any{
			x.InstanceID,
			endpoint.ProfileID,
			x.AgentName,
			endpoint.WorkspaceID,
			state.Origin,
			cutoff,
			string(jobs),
			string(triggers),
		},
	}, nil
}

func (t moveTable) exportFields() string {
	var fields []string
	for col := range strings.SplitSeq(t.columns, ",") {
		expr := col
		if t.name == movePicks && col == "target_session_id" {
			expr = "''"
		}
		if t.name == moveDiscards {
			switch col {
			case movePayloadColumn:
				expr = "hex(payload)"
			case "routing_json":
				expr = "json_remove(routing_json,'$.EndpointSlug','$.WebhookID') || ''"
			}
		}
		fields = append(fields, "'"+col+"',"+expr)
	}
	return strings.Join(fields, ",")
}

// dynamic-sql: only the local move inventory supplies identifiers, columns and ownership predicates.
func (s moveScope) exportRows(
	ctx context.Context, db globalSQLExecutor, limit int64, queue *moveQueue,
) (moveData, error) {
	data := moveData{}
	for _, t := range portableTables {
		args := s.args
		if t.name == movePicks {
			var pending []string
			for i := range queue.Inputs {
				if queue.Inputs[i].Pick != nil {
					pending = append(pending, queue.Inputs[i].ID)
				}
			}
			ids, err := json.Marshal(pending)
			if err != nil {
				return nil, err
			}
			args = append(args, string(ids))
			t.filter += " AND (queue_entry_id IS NULL OR queue_entry_id NOT IN (SELECT value FROM json_each(?9)))"
		}
		query := "SELECT json_object(" + t.exportFields() + ") FROM " + t.name +
			" WHERE ?8 IS NOT NULL AND (" + t.filter + ") ORDER BY rowid"
		rows, err := db.QueryContext(ctx, query, args...)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", t.name, err)
		}
		for rows.Next() {
			var raw []byte
			if err := rows.Scan(&raw); err != nil {
				return nil, errors.Join(err, rows.Close())
			}
			limit -= int64(len(raw))
			if limit < 0 {
				return nil, errors.Join(errMoveSize, rows.Close())
			}
			data[t.name] = append(data[t.name], jsontext.Value(raw))
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			return nil, err
		}
	}
	return data, nil
}

var errMoveSize = errors.New("the agent exceeds the move size limit")
var errMoveScope = errors.New("the state does not belong to this agent")

// dynamic-sql: the same predicates isolate both replacement and insertion on a return trip.
func (s moveScope) importRows(ctx context.Context, tx globalSQLExecutor, data moveData) error {
	for _, t := range slices.Backward(portableTables) {
		if t.merge {
			continue
		}
		query := "DELETE FROM " + t.name + " WHERE ?8 IS NOT NULL AND (" + t.filter + ")"
		if _, err := tx.ExecContext(ctx, query, s.args...); err != nil {
			return fmt.Errorf("replace %s: %w", t.name, err)
		}
	}
	for _, t := range portableTables {
		if len(data[t.name]) == 0 {
			continue
		}
		if err := s.insertRows(ctx, tx, t, data[t.name]); err != nil {
			return fmt.Errorf("copy %s: %w", t.name, err)
		}
	}
	return nil
}

func (s moveScope) insertRows(ctx context.Context, tx globalSQLExecutor, t moveTable, rows []jsontext.Value) error {
	var values []string
	for col := range strings.SplitSeq(t.columns, ",") {
		values = append(values, moveColumnValue(&t, col))
	}
	// dynamic-sql: bind each value from the payload. Never interpret a payload key as an identifier.
	query := "INSERT INTO " + t.name + " (" + t.columns + ") VALUES (" + strings.Join(values, ",") + ")"
	if t.merge {
		query += " ON CONFLICT DO NOTHING"
	}
	query += " RETURNING rowid"
	for _, row := range rows {
		var id int64
		err := tx.QueryRowContext(ctx, query, append(s.args, string(row))...).Scan(&id)
		if t.merge && errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		if t.name == moveDeliveries {
			continue
		}
		var ok bool
		check := "SELECT EXISTS(SELECT 1 FROM " + t.name + " WHERE rowid=?9 AND (" + t.filter + "))"
		if err := tx.QueryRowContext(ctx, check, append(s.args, id)...).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return errMoveScope
		}
	}
	return nil
}

// moveColumnValue keeps the identity and the place of the destination, and reads the other values from the payload.
func moveColumnValue(t *moveTable, col string) string {
	expr := "json_extract(?9,'$." + col + "')"
	switch col {
	case "attempt":
		// Earlier exports of automation receipts predate attempt tracking.
		expr = "coalesce(" + expr + ",1)"
	case moveInstanceIDColumn:
		expr = "?1"
	case "profile_id":
		expr = "?2"
	case moveOriginColumn:
		if t.filter == moveMemory {
			expr = "?5"
		}
	case moveWorkspaceIDColumn:
		expr = "?4"
		if t.name == moveDeliverySources {
			expr = "nullif(?4,'')"
		}
	case "target_session_id":
		if t.name == movePicks {
			expr = "''"
		}
	case "routing_json":
		expr = localDiscardRoute
	case movePayloadColumn:
		if t.name == moveDiscards {
			expr = "unhex(" + expr + ")"
		}
	}
	return expr
}
