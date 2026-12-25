package swarm

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/compozy/compozy/sdk/go/contracts"
	"github.com/compozy/compozy/sdk/go/panel"
)

const (
	// tokensUnassigned is the part of a member total that no turn reported.
	tokensUnassigned = "unassigned"
	tokensUnreported = "unreported"
	tokenRowLimit    = 200
)

type modelTokens struct {
	model  string
	tokens int64
}

// memberTurnTokens has an entry for each member with a turn, also when no turn has a report.
func memberTurnTokens(ctx context.Context, q feedQuery, id string) (turns map[string][]modelTokens, err error) {
	rows, err := q.QueryContext(ctx, `SELECT member_name, COALESCE(model, ''), SUM(total_tokens) FROM turn_spans
		WHERE swarm_id = ? GROUP BY 1, 2 ORDER BY 1, 2`, id)
	if err != nil {
		return nil, fmt.Errorf("swarm %s: read the tokens of the turns: %w", id, err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	turns = make(map[string][]modelTokens)
	for rows.Next() {
		var member, model string
		var tokens *int64
		if err := rows.Scan(&member, &model, &tokens); err != nil {
			return nil, fmt.Errorf("swarm %s: decode the tokens of the turns: %w", id, err)
		}
		models := turns[member]
		if tokens != nil {
			models = append(models, modelTokens{model: model, tokens: *tokens})
		}
		turns[member] = models
	}
	return turns, rows.Err()
}

// tokensBlock has one row for each member and model, from the largest number. A member that worked without
// a report has a row without a number, because zero is a report.
func (r *panelRoster) tokensBlock(
	ctx context.Context, q feedQuery, limit int,
) (block contracts.PanelBlock, ok bool, err error) {
	turns, err := memberTurnTokens(ctx, q, r.SwarmID)
	if err != nil {
		return block, false, err
	}
	var rows []contracts.PanelRow
	for i := range r.Members {
		if rosterVisible(r.Members[i]) {
			models, worked := turns[r.Members[i].Name]
			rows = append(rows, r.tokenRows(&r.Members[i], models, worked)...)
		}
	}
	if len(rows) == 0 {
		return block, false, nil
	}
	slices.SortStableFunc(rows, func(a, b contracts.PanelRow) int {
		switch {
		case a.Tokens == nil && b.Tokens == nil:
			return 0
		case a.Tokens == nil:
			return 1
		case b.Tokens == nil:
			return -1
		default:
			return cmp.Compare(*b.Tokens, *a.Tokens)
		}
	})
	block = contracts.PanelBlock{ID: activityTokens, Role: roleTokens}
	total, size := len(rows), partEnvelope
	for i := range rows {
		more, err := encodedSize(rows[i])
		if err != nil {
			return block, false, err
		}
		size += more
		if i > 0 && (i == tokenRowLimit || size > limit) {
			rows, block.Truncated = rows[:i], true
			break
		}
	}
	block.Groups = []contracts.PanelRowGroup{{Title: r.locale.text("swarm_tokens_label"), Count: total, Rows: rows}}
	return panel.List(block), true, nil
}

func (r *panelRoster) tokenRows(m *memberSummary, models []modelTokens, worked bool) []contracts.PanelRow {
	row := func(id, model, subtitle string) contracts.PanelRow {
		return contracts.PanelRow{
			ID: m.Name + ":" + id, Title: m.Name, Subtitle: subtitle, SessionID: m.SessionID,
			Group: m.Group, Status: r.memberStatus(*m), Model: model,
			// Activity sends no roster, so this row opens a member that joined after the last roster.
			Part: panelPartRef(partKindMember, r.SwarmID, m.Name),
		}
	}
	var rows []contracts.PanelRow
	var assigned int64
	for _, use := range models {
		next := row(use.model, use.model, cmp.Or(use.model, r.locale.text("swarm_unknown_model")))
		next.Tokens = new(use.tokens)
		assigned += use.tokens
		rows = append(rows, next)
	}
	switch total := r.usage[m.SessionID].TotalTokens; {
	case total != nil && (*total > assigned || len(rows) == 0):
		next := row(tokensUnassigned, "", r.locale.text("swarm_tokens_unassigned"))
		next.Code, next.Tokens = tokensUnassigned, new(max(0, *total-assigned))
		rows = append(rows, next)
	case total == nil && len(rows) == 0 && worked:
		next := row(tokensUnreported, "", r.locale.text("swarm_tokens_unreported"))
		next.Code = tokensUnreported
		rows = append(rows, next)
	}
	return rows
}
