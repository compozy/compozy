package swarm

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"strconv"
	"strings"

	"github.com/compozy/compozy/sdk/go/contracts"
)

type needOccurrence struct {
	Key        string `json:"key"`
	Occurrence string `json:"occurrence"`
}

type dismissNeedInput struct {
	controlInput
	needOccurrence
}

func loadDismissals(ctx context.Context, tx *sql.Tx, r *statusResult) (err error) {
	rows, err := tx.QueryContext(ctx, "SELECT need_key, occurrence FROM need_dismissals WHERE swarm_id = ?", r.SwarmID)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	r.dismissed = make(map[needOccurrence]bool)
	for rows.Next() {
		var need needOccurrence
		if err := rows.Scan(&need.Key, &need.Occurrence); err != nil {
			return err
		}
		r.dismissed[need] = true
	}
	return rows.Err()
}

// Message keys include their sequence. Stops and pauses reuse keys across turns and epochs.
// Keep the action identity independent of language, labels and the time of the last refresh.
func (r *statusResult) occurrence(row *contracts.PanelRow) needOccurrence {
	source := row.Since
	switch {
	case row.Code == needStopped:
		for i := range r.Members {
			m := &r.Members[i]
			if m.SessionID == row.SessionID {
				turn := firstNonempty(m.turnID, m.LastTurnAt)
				source = generationPrefix(m.Restarts) + strconv.FormatInt(m.stopSeq, 10) + "/" + turn
				break
			}
		}
	case strings.HasPrefix(row.ID, "pause-"):
		source = strconv.FormatInt(r.epoch, 10)
	}
	digest := sha256.Sum256([]byte(r.SwarmID + "\x00" + row.ID + "\x00" + source))
	return needOccurrence{Key: row.ID, Occurrence: base64.RawURLEncoding.EncodeToString(digest[:16])}
}

func needRows(r *statusResult) []contracts.PanelRow {
	rows := openNeeds(r)
	visible := rows[:0]
	for i := range rows {
		row := &rows[i]
		need := r.occurrence(row)
		if r.dismissed[need] {
			continue
		}
		if !r.ReadOnly && r.State != stateFinished {
			action := swarmAction(r, "dismiss_need", r.locale.text("swarm_dismiss"))
			action.ID += "-" + need.Occurrence
			action.Input["key"] = panelJSON(need.Key)
			action.Input["occurrence"] = panelJSON(need.Occurrence)
			row.Actions = append(row.Actions, action)
		}
		visible = append(visible, *row)
	}
	return visible
}

func dismissNeed(ctx context.Context, c call, in dismissNeedInput) (needOccurrence, error) {
	a, err := c.actor(ctx)
	if err != nil {
		return needOccurrence{}, err
	}
	if a.role != roleOperator {
		return needOccurrence{}, forbidden("the operator")
	}
	id, err := resolveSwarm(a, in.SwarmID)
	if err != nil {
		return needOccurrence{}, err
	}
	source, err := newPanelRefresh().loadSource(ctx, c, id)
	if err != nil {
		return needOccurrence{}, err
	}
	r := &source.status
	if r.State != stateOpen && r.State != statePaused {
		return needOccurrence{}, invalidState(r.State)
	}
	if r.dismissed[in.needOccurrence] {
		return in.needOccurrence, nil
	}
	rows := openNeeds(r)
	for i := range rows {
		if r.occurrence(&rows[i]) != in.needOccurrence {
			continue
		}
		err = c.db.write(ctx, func(tx *sql.Tx) error {
			if err := requireMutableSwarm(ctx, tx, id); err != nil {
				return err
			}
			_, err := tx.ExecContext(ctx, `INSERT INTO need_dismissals (swarm_id,need_key,occurrence)
				VALUES (?,?,?) ON CONFLICT DO NOTHING`, id, in.Key, in.Occurrence)
			return err
		})
		return in.needOccurrence, err
	}
	return needOccurrence{}, invalid("occurrence", "select a current alert in the Swarm panel")
}
