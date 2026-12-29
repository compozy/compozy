package swarm

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"time"

	"github.com/compozy/compozy/sdk/go/contracts"
	"github.com/compozy/compozy/sdk/go/panel"
)

// The blocks of a member view.
const (
	roleBrief    = "brief"
	roleMessages = "messages"
	roleImages   = "images"
	roleResult   = "result"
	roleSessions = "sessions"

	memberBlockPrefix = "member-"
)

// The limits of a member view, for the encoded JSON of a block or an item. A cut text has its own part.
const (
	memberTextBytes = 4 << 10
	// memberTextEnvelope is the space of the other fields of the brief and the result.
	memberTextEnvelope = 512
	memberMessageBytes = 1 << 10
	memberMessages     = 10
	memberNeeds        = 20
	// memberHistoryBytes holds the messages with their references, images and receipts.
	memberHistoryBytes = 48 << 10
)

// memberPart answers the view of one member. Ref: member:<swarm>:<name>. It has one page.
func memberPart(ctx context.Context, c call, req *panelPartRequest) (contracts.PanelPart, error) {
	if len(req.args) != 1 {
		return contracts.PanelPart{}, unknownPart()
	}
	r := &req.status
	index := slices.IndexFunc(r.Members, func(m memberSummary) bool { return m.Name == req.args[0] })
	if index < 0 || !rosterVisible(r.Members[index]) {
		return contracts.PanelPart{}, unknownPart()
	}
	if req.cursor != "" {
		return contracts.PanelPart{}, wrongPartCursor()
	}
	m := r.Members[index]
	roster := &panelRoster{statusResult: *r, catalog: req.catalog, usage: req.usage, selected: m.Name}
	roster.loadWorktree(ctx, c)
	blocks := []contracts.PanelBlock{roster.memberRow(m)}
	if r.State != stateFinished && m.State == stateLive && m.pending > 0 && !m.attentionAcknowledged {
		blocks = append(blocks, panel.Attention(contracts.PanelBlock{
			ID:       memberBlockPrefix + "attention",
			Title:    r.locale.text("swarm_needs_you"),
			Sessions: []string{m.SessionID},
		}))
	}
	if rows := memberNeedRows(r, &m); len(rows) > 0 {
		needs := needsBlock(rows, r.locale)
		needs.ID = memberBlockPrefix + roleNeeds
		blocks = append(blocks, needs)
	}
	result, err := memberText(ctx, c.db, r, m.reportSeq, partSourceMessage, strconv.FormatInt(m.reportSeq, 10))
	if err != nil {
		return contracts.PanelPart{}, err
	}
	brief, err := memberText(ctx, c.db, r, m.briefSeq, partSourceBrief, m.Name)
	if err != nil {
		return contracts.PanelPart{}, err
	}
	if m.reportSeq > 0 {
		result.ID, result.Role, result.Title = memberBlockPrefix+roleResult, roleResult, r.locale.text("swarm_result")
		blocks = append(blocks, result)
	}
	if m.briefSeq > 0 {
		brief.ID, brief.Role, brief.Title = memberBlockPrefix+roleBrief, roleBrief, r.locale.text("swarm_instructions")
		blocks = append(blocks, brief)
	}
	blocks, err = withEarlierSessions(ctx, c, roster, &m, blocks)
	if err != nil {
		return contracts.PanelPart{}, err
	}
	blocks, err = withMemberMessages(ctx, c.db, r, m.Name, blocks)
	if err != nil {
		return contracts.PanelPart{}, err
	}
	blocks, err = withMemberImages(ctx, c.db, r, m.Name, blocks, req.budget-partEnvelope)
	return contracts.PanelPart{Blocks: blocks}, err
}

func (r *panelRoster) memberRow(m memberSummary) contracts.PanelBlock {
	owner := teamGroup("", r.locale.text("swarm_ungrouped"))
	if index := slices.IndexFunc(r.Groups, func(g group) bool { return g.Name == m.Group }); index >= 0 {
		owner = plannedGroup(r.Groups[index])
	}
	if m.Kind == roleLead {
		owner = teamGroup(roleLead, r.locale.text("swarm_lead"))
	}
	row := r.teamRow(m)
	row.Detail = r.facts(m)
	r.addControls(&row, m)
	owner.Count, owner.Rows = 1, []contracts.PanelRow{row}
	return panel.List(contracts.PanelBlock{
		ID: "member", Role: roleMember, Groups: []contracts.PanelRowGroup{owner}, Roster: true,
	})
}

// memberNeedRows returns the items of the operator list that name the session of the member.
func memberNeedRows(r *statusResult, m *memberSummary) []contracts.PanelRow {
	if r.State == stateFinished || m.SessionID == "" {
		return nil
	}
	rows := slices.DeleteFunc(needRows(r), func(row contracts.PanelRow) bool { return row.SessionID != m.SessionID })
	return rows[:min(len(rows), memberNeeds)]
}

// memberText cuts a message for the member view. The rest is the text part with the given source.
func memberText(
	ctx context.Context, q rowQuery, r *statusResult, seq int64, source, id string,
) (contracts.PanelBlock, error) {
	if seq == 0 {
		return contracts.PanelBlock{}, nil
	}
	text, _, err := messageText(ctx, q, r, seq)
	if err != nil {
		return contracts.PanelBlock{}, err
	}
	short, next, err := textChunk(text, "", memberTextBytes-memberTextEnvelope)
	block := contracts.PanelBlock{Text: short}
	if next != "" {
		block.Truncated, block.Part = true, panelPartRef(partKindText, r.SwarmID, source, id)
	}
	return panel.Text(block), err
}

type earlierSession struct {
	id      string
	endedAt time.Time
}

// withEarlierSessions adds the sessions that a restart replaced, from the newest. The count keeps the deleted
// sessions. Without a catalog, a row cannot open its session, because that session can be deleted.
func withEarlierSessions(
	ctx context.Context, c call, r *panelRoster, m *memberSummary, blocks []contracts.PanelBlock,
) ([]contracts.PanelBlock, error) {
	if m.Restarts == 0 {
		return blocks, nil
	}
	sessions, err := readEarlierSessions(ctx, c.db, r.SwarmID, m.Name)
	if err != nil {
		return nil, err
	}
	catalog := r.catalog
	if r.State == stateFinished {
		// The panel source of a finished swarm has no catalog.
		catalog, err = annotatedSessions(ctx, c, r.SwarmID)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil {
			slog.WarnContext(ctx, "Could not read the earlier sessions of a Swarm member",
				"swarm_id", r.SwarmID, "member", m.Name, "error", err)
		}
	}
	rows := make([]contracts.PanelRow, 0, len(sessions))
	for _, session := range sessions {
		row := contracts.PanelRow{
			ID:       session.id,
			Title:    r.locale.dateTime(session.endedAt),
			Subtitle: r.locale.text("swarm_usage_unavailable"),
			Since:    session.endedAt.Format(time.RFC3339Nano),
			Tokens:   r.usage[session.id].TotalTokens,
		}
		if row.Tokens != nil {
			row.Subtitle = r.locale.tokens(*row.Tokens)
		}
		if catalog != nil {
			if _, exists := catalog[session.id]; !exists {
				continue
			}
			row.SessionID = session.id
		}
		rows = append(rows, row)
	}
	return append(blocks, panel.List(contracts.PanelBlock{
		ID: memberBlockPrefix + roleSessions, Role: roleSessions, Title: r.locale.text("swarm_earlier_sessions"),
		Text:   r.locale.format("swarm_restart_count", map[string]any{paramCount: m.Restarts}),
		Groups: []contracts.PanelRowGroup{{Count: m.Restarts, Rows: rows}},
	})), nil
}

func readEarlierSessions(ctx context.Context, q feedQuery, id, member string) (sessions []earlierSession, err error) {
	rows, err := q.QueryContext(ctx, `SELECT previous_session_id, left_at FROM member_restarts
		WHERE swarm_id = ? AND member_name = ? AND step >= 4 ORDER BY id DESC`, id, member)
	if err != nil {
		return nil, fmt.Errorf("swarm %s: read the earlier sessions of %s: %w", id, member, err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var session earlierSession
		var ended string
		if err := rows.Scan(&session.id, &ended); err != nil {
			return nil, fmt.Errorf("swarm %s: decode an earlier session of %s: %w", id, member, err)
		}
		if session.endedAt, err = time.Parse(time.RFC3339Nano, ended); err != nil {
			return nil, fmt.Errorf("swarm %s: decode the end of session %s: %w", id, session.id, err)
		}
		sessions = append(sessions, session)
	}
	return sessions, rows.Err()
}

// withMemberMessages adds the last messages that the member sent.
func withMemberMessages(
	ctx context.Context, db *swarmStore, r *statusResult, name string, blocks []contracts.PanelBlock,
) ([]contracts.PanelBlock, error) {
	page, err := readPanelMessages(ctx, db, r.SwarmID, panelMessageQuery{
		locale:    r.locale,
		filters:   []string{memberFilterPrefix + name},
		limit:     memberMessages,
		flat:      true,
		authored:  true,
		itemLimit: memberMessageBytes,
		budget:    memberHistoryBytes,
		questions: r.questions,
	})
	if err != nil {
		return nil, err
	}
	if len(page.items) > 0 {
		feed := panel.Feed(memberBlockPrefix+roleMessages, page.window, page.items...)
		feed.Role, feed.Title = roleMessages, r.locale.text("swarm_last_messages")
		blocks = append(blocks, feed)
	}
	return blocks, nil
}

// withMemberImages adds the newest images of the member that fit in the budget with the other blocks.
// Each series keeps its first image.
func withMemberImages(
	ctx context.Context, db *swarmStore, r *statusResult, name string, blocks []contracts.PanelBlock, budget int,
) ([]contracts.PanelBlock, error) {
	var total int64
	err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM captures WHERE swarm_id = ? AND author_name = ?",
		r.SwarmID, name).Scan(&total)
	if err != nil || total == 0 {
		return blocks, err
	}
	for size := int64(progressWindowSize); size > 0; size /= 2 {
		window := historyWindow(total, contracts.PanelRange{}, size)
		series, err := panelCaptureSeries(ctx, db, r.SwarmID, name, window, true)
		if err != nil {
			return nil, err
		}
		withImages := append(slices.Clip(blocks), panel.MediaStrip(contracts.PanelBlock{
			ID: memberBlockPrefix + roleImages, Role: roleImages, Title: r.locale.text("swarm_images"), Series: series,
		}))
		if fits, err := panelFitsBudget(withImages, budget); fits || err != nil {
			return withImages, err
		}
	}
	return blocks, nil
}
