package swarm

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/compozy/compozy/sdk/go/contracts"
	"github.com/compozy/compozy/sdk/go/panel"
)

const (
	activityTab   = "activity"
	activityLanes = "activity-lanes"
	activityGraph = "activity-graph"
)

type panelPlayback struct {
	contracts.PanelRange
	at     int64
	window contracts.PanelRange
}

type panelMention struct {
	From string `json:"from"`
	To   string `json:"to"`
}

type swarmPanelSelection struct {
	swarmID                                     string
	member                                      string
	replay                                      *panelPlayback
	node                                        string
	edge                                        panelMention
	ref                                         int64
	activityWindow, progressWindow, graphWindow contracts.PanelRange
}

func panelActivityTab(
	ctx context.Context, db *swarmStore, r *statusResult, selection swarmPanelSelection,
) (contracts.PanelTab, error) {
	timeline := panel.Timeline(contracts.PanelBlock{ID: activityLanes, Replay: true})
	graph := panel.Graph(contracts.PanelBlock{
		ID:         activityGraph,
		TableLabel: r.locale.Text("Who mentioned whom", "Quem mencionou quem"),
		Text:       r.locale.Text("Nobody has mentioned anyone yet.", "Ainda não há menções."),
	})
	if err := populateActivityTimeline(ctx, db, r, &timeline, selection); err != nil {
		return contracts.PanelTab{}, err
	}
	lanes, nodes, err := activityRoster(r, selection.replay, activityParticipants(&timeline))
	if err != nil {
		return contracts.PanelTab{}, err
	}
	timeline.Lanes, graph.Nodes = lanes, nodes
	laneNames := activityNames(lanes)
	timeline.Spans = slices.DeleteFunc(timeline.Spans, func(span contracts.PanelSpan) bool {
		_, known := laneNames[span.Lane]
		return !known
	})
	timeline.Marks = slices.DeleteFunc(timeline.Marks, func(mark contracts.PanelMark) bool {
		_, known := laneNames[mark.Lane]
		return !known
	})
	graph.Edges, graph.Window, err = activityGraphEdges(ctx, db, r.SwarmID, nodes, selection)
	if err != nil {
		return contracts.PanelTab{}, err
	}
	if err := attachActivityMessages(ctx, db, r.SwarmID, &graph, selection, r.locale); err != nil {
		return contracts.PanelTab{}, err
	}
	lanesTab := panel.Tab("lanes", r.locale.Text("Lanes", "Raias"), activityLaneBlocks(&timeline, nodes, r.locale)...)
	tabs := panel.Tabs(lanesTab, panel.Tab("graph", r.locale.Text("Graph", "Grafo"), graph))
	tabs.ID = "activity-views-" + r.SwarmID
	tabs.Label = r.locale.Text("Activity view", "Visualização da atividade")
	return panel.Tab(activityTab, r.locale.Text("Activity", "Atividade"), tabs), nil
}

func activityLaneBlocks(
	timeline *contracts.PanelBlock,
	live []contracts.PanelNode,
	locale panelLanguage,
) []contracts.PanelBlock {
	if len(timeline.Lanes) == len(live) {
		return []contracts.PanelBlock{*timeline}
	}
	retired := panel.Timeline(contracts.PanelBlock{Range: timeline.Range, Playhead: timeline.Playhead})
	names := activityNames(live)
	for _, lane := range timeline.Lanes {
		if _, ok := names[lane.ID]; !ok {
			retired.Lanes = append(retired.Lanes, lane)
		}
	}
	spans, marks := timeline.Spans, timeline.Marks
	timeline.Lanes, timeline.Spans, timeline.Marks = live, nil, nil
	for i := range spans {
		span := spans[i]
		if _, ok := names[span.Lane]; ok {
			timeline.Spans = append(timeline.Spans, span)
		} else {
			retired.Spans = append(retired.Spans, span)
		}
	}
	for _, mark := range marks {
		if _, ok := names[mark.Lane]; ok {
			timeline.Marks = append(timeline.Marks, mark)
		} else {
			retired.Marks = append(retired.Marks, mark)
		}
	}
	return []contracts.PanelBlock{*timeline, panel.Section(contracts.PanelBlock{
		Title: locale.Sprintf(
			locale.Text("Previous members (%d)", "Membros anteriores (%d)"),
			len(retired.Lanes),
		),
		Collapsed: true,
		Blocks:    []contracts.PanelBlock{retired},
	})}
}

func activityRoster(
	r *statusResult, replay *panelPlayback, seen map[string]struct{},
) (lanes, nodes []contracts.PanelNode, err error) {
	for _, member := range r.Members {
		if member.State != stateLive && member.State != stateRetiring && member.State != stateRetired {
			continue
		}
		if replay != nil && member.addStartedMS > replay.at {
			continue
		}
		retired, err := retiredDuringActivity(member, replay)
		if err != nil {
			return nil, nil, err
		}
		_, inWindow := seen[member.Name]
		if retired && !inWindow {
			continue
		}
		node := contracts.PanelNode{ID: member.Name, Title: member.Name, SessionID: member.SessionID}
		lanes = append(lanes, node)
		if !retired || (replay == nil && r.State == stateFinished) {
			nodes = append(nodes, node)
		}
	}
	return lanes, nodes, nil
}

func retiredDuringActivity(member memberSummary, replay *panelPlayback) (bool, error) {
	if member.State != stateRetired {
		return false, nil
	}
	if replay == nil || member.retiredAt == nil {
		return true, nil
	}
	retired, err := time.Parse(time.RFC3339Nano, *member.retiredAt)
	return retired.UnixMilli() <= replay.at, err
}

func activityParticipants(timeline *contracts.PanelBlock) map[string]struct{} {
	names := make(map[string]struct{})
	for _, span := range timeline.Spans {
		names[span.Lane] = struct{}{}
	}
	for _, mark := range timeline.Marks {
		names[mark.Lane] = struct{}{}
	}
	return names
}

func populateActivityTimeline(
	ctx context.Context, db *swarmStore, r *statusResult, timeline *contracts.PanelBlock, selection swarmPanelSelection,
) (err error) {
	start, err := time.Parse(time.RFC3339Nano, r.createdAt)
	if err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return fmt.Errorf("begin Swarm timeline read: %w", err)
	}
	defer func() {
		if closeErr := tx.Rollback(); closeErr != nil && !errors.Is(closeErr, sql.ErrTxDone) {
			err = errors.Join(err, closeErr)
		}
	}()
	var total int64
	err = tx.QueryRowContext(ctx, `SELECT COALESCE(SUM(items), 0) FROM panel_activity_checkpoints WHERE swarm_id = ?`,
		r.SwarmID).Scan(&total)
	if err != nil {
		return fmt.Errorf("count Swarm timeline entries: %w", err)
	}
	bounds := contracts.PanelRange{From: start.UnixMilli(), To: start.UnixMilli()}
	window := selection.activityWindow
	if selection.replay != nil {
		window = selection.replay.window
	}
	timeline.Window = historyWindow(total, window, activityWindowSize)
	if timeline.Window != nil {
		bounds, err = loadActivityWindow(ctx, tx, r.SwarmID, timeline, bounds, selection.replay)
		if err != nil {
			return err
		}
	}
	bounds.To = max(bounds.To, bounds.From+1)
	if selection.replay != nil {
		bounds = selection.replay.PanelRange
		timeline.Playhead = &selection.replay.at
	}
	timeline.Range = &bounds
	return nil
}

func findActivityBuckets(ctx context.Context, db *sql.Tx, id string, first, last int64) (
	start, end, offset int64, err error,
) {
	var firstWeek, lastWeek, beforeWeek int64
	err = db.QueryRowContext(ctx, `WITH checkpoints AS (
		SELECT week, items, SUM(items) OVER (ORDER BY week) AS total
		FROM panel_activity_checkpoints WHERE swarm_id = ?1 AND items > 0
	)
	SELECT MIN(week) FILTER (WHERE total >= ?2), MIN(week) FILTER (WHERE total >= ?3),
		MAX(total-items) FILTER (WHERE total >= ?2 AND total-items < ?2) FROM checkpoints`,
		id, first, last).Scan(&firstWeek, &lastWeek, &beforeWeek)
	if err != nil {
		return 0, 0, 0, fmt.Errorf("seek Swarm timeline checkpoint: %w", err)
	}
	err = db.QueryRowContext(ctx, `WITH buckets AS (
		SELECT bucket, items, ?4 + SUM(items) OVER (ORDER BY bucket) AS total
		FROM panel_activity_counts WHERE swarm_id = ?1 AND bucket >= ?5 AND bucket < ?6 AND items > 0
	)
	SELECT MIN(bucket) FILTER (WHERE total >= ?2), MIN(bucket) FILTER (WHERE total >= ?3),
		MAX(total-items) FILTER (WHERE total >= ?2 AND total-items < ?2) FROM buckets`,
		id, first, last, beforeWeek, firstWeek*10080, (lastWeek+1)*10080).Scan(&start, &end, &offset)
	if err != nil {
		return 0, 0, 0, fmt.Errorf("seek Swarm timeline minute: %w", err)
	}
	return start, end, first - offset - 1, nil
}

func loadActivityWindow(
	ctx context.Context, db *sql.Tx, id string, block *contracts.PanelBlock,
	bounds contracts.PanelRange, replay *panelPlayback,
) (_ contracts.PanelRange, err error) {
	window := block.Window
	firstBucket, lastBucket, offset, err := findActivityBuckets(ctx, db, id, window.First, window.Last)
	if err != nil {
		return bounds, err
	}
	const timelineRows = `SELECT lane, ref, started, ended, reason, is_mark FROM (
		SELECT t.member_name AS lane, t.turn_id AS ref, t.started_at AS started,
			COALESCE(t.ended_at, m.retired_at, s.finished_at) AS ended, COALESCE(t.end_reason, '') AS reason,
			0 AS is_mark, julianday(t.started_at) AS at, 0 AS message_seq
		FROM turn_spans t JOIN members m ON m.swarm_id = t.swarm_id AND m.name = t.member_name
		JOIN swarms s ON s.id = t.swarm_id WHERE t.swarm_id = ?1 AND t.started_at IS NOT NULL
			AND julianday(t.started_at) >= julianday(?2, 'unixepoch') AND julianday(t.started_at) < julianday(?3, 'unixepoch')
		UNION ALL
		SELECT author_name, CAST(seq AS TEXT), time, time, '', 1, julianday(time), seq FROM messages
		WHERE swarm_id = ?1 AND author_kind IN ('lead', 'member', 'helper')
			AND julianday(time) >= julianday(?2, 'unixepoch') AND julianday(time) < julianday(?3, 'unixepoch')
		) ORDER BY at, is_mark, message_seq, lane, ref LIMIT ?4 OFFSET ?5`
	rows, err := db.QueryContext(
		ctx,
		timelineRows,
		id,
		firstBucket*60,
		(lastBucket+1)*60,
		window.Last-window.First+1,
		offset,
	)
	if err != nil {
		return bounds, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	now := time.Now().UnixMilli()
	if window.HasEarlier {
		bounds.From = math.MaxInt64
	}
	for rows.Next() {
		span, mark, err := scanActivityRow(rows, now)
		if err != nil {
			return bounds, err
		}
		bounds.From, bounds.To = min(bounds.From, span.From), max(bounds.To, span.To)
		if replay != nil && span.From > replay.at {
			continue
		}
		if mark {
			block.Marks = append(block.Marks, contracts.PanelMark{Lane: span.Lane, At: span.From, Ref: span.ID})
			continue
		}
		if replay != nil && span.To > replay.at {
			span.To, span.Tone = replay.at, activityWorking
		}
		block.Spans = append(block.Spans, span)
	}
	if bounds.From == math.MaxInt64 {
		bounds.From = bounds.To
	}
	return bounds, rows.Err()
}

func scanActivityRow(rows *sql.Rows, now int64) (contracts.PanelSpan, bool, error) {
	var span contracts.PanelSpan
	var from, reason string
	var to sql.NullString
	var mark bool
	if err := rows.Scan(&span.Lane, &span.ID, &from, &to, &reason, &mark); err != nil {
		return span, mark, err
	}
	span, err := activitySpan(span, from, to, reason, now)
	return span, mark, err
}

func activitySpan(span contracts.PanelSpan, from string, to sql.NullString, reason string, now int64) (
	contracts.PanelSpan, error,
) {
	start, err := time.Parse(time.RFC3339Nano, from)
	if err != nil {
		return span, err
	}
	span.From, span.To, span.Tone = start.UnixMilli(), max(start.UnixMilli(), now), activityWorking
	if to.Valid {
		end, err := time.Parse(time.RFC3339Nano, to.String)
		if err != nil {
			return span, err
		}
		span.To, span.Tone = max(span.From, end.UnixMilli()), kindDone
		if reason == kindError {
			span.Tone = "failed"
		}
	}
	return span, nil
}

func activityNames(nodes []contracts.PanelNode) map[string]struct{} {
	names := make(map[string]struct{}, len(nodes))
	for _, node := range nodes {
		names[node.ID] = struct{}{}
	}
	return names
}

const activityEdgesQuery = `WITH nodes AS (SELECT value AS name FROM json_each(?)), edges AS (
	SELECT m.author_name AS sender, mentions.value AS recipient, COUNT(*) AS weight
	FROM messages m JOIN nodes sender ON sender.name = m.author_name
	JOIN json_each(m.mentions_json) mentions JOIN nodes recipient ON recipient.name = mentions.value
	WHERE m.swarm_id = ? AND (? IS NULL OR julianday(m.time) <= julianday(?))
	GROUP BY m.author_name, mentions.value)`

func activityGraphEdges(
	ctx context.Context, db *swarmStore, id string, nodes []contracts.PanelNode, selection swarmPanelSelection,
) (edges []contracts.PanelEdge, window *contracts.PanelWindow, err error) {
	names := make([]string, 0, len(nodes))
	for _, node := range nodes {
		names = append(names, node.ID)
	}
	encoded, err := json.Marshal(names)
	if err != nil {
		return nil, nil, err
	}
	var through *string
	if selection.replay != nil {
		through = new(time.UnixMilli(selection.replay.at).UTC().Format(time.RFC3339Nano))
	}
	args := []any{string(encoded), id, through, through}
	var total int64
	if err := db.QueryRowContext(ctx, activityEdgesQuery+" SELECT COUNT(*) FROM edges", args...).
		Scan(&total); err != nil {
		return nil, nil, err
	}
	requested := selection.graphWindow
	if requested.From == 0 {
		requested = contracts.PanelRange{From: 1, To: graphWindowSize}
	}
	window = historyWindow(total, requested, graphWindowSize)
	if window == nil {
		return nil, nil, nil
	}
	rows, err := db.QueryContext(ctx, activityEdgesQuery+`
		SELECT sender, recipient, weight FROM edges ORDER BY sender, recipient LIMIT ? OFFSET ?`,
		append(args, window.Last-window.First+1, window.First-1)...)
	if err != nil {
		return nil, nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var edge contracts.PanelEdge
		if err := rows.Scan(&edge.From, &edge.To, &edge.Weight); err != nil {
			return nil, nil, err
		}
		edges = append(edges, edge)
	}
	return edges, window, rows.Err()
}
