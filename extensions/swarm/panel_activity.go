package swarm

import (
	"cmp"
	"context"
	"database/sql"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strconv"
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
	at int64
}

type panelMention struct {
	From string `json:"from"`
	To   string `json:"to"`
}

type swarmPanelSelection struct {
	swarmID string
	replay  *panelPlayback
	node    string
	edge    panelMention
	ref     int64
}

func panelActivityTab(
	ctx context.Context, db *swarmStore, r *statusResult, selection swarmPanelSelection,
) (contracts.PanelTab, error) {
	timeline := panel.Timeline(contracts.PanelBlock{ID: activityLanes, Replay: true})
	graph := panel.Graph(contracts.PanelBlock{
		ID: activityGraph, TableLabel: "Who mentioned whom", Text: "Nobody has mentioned anyone yet.",
	})
	lanes, nodes := activityRoster(r, selection.replay)
	timeline.Lanes, graph.Nodes = lanes, nodes
	start, err := time.Parse(time.RFC3339Nano, r.createdAt)
	if err != nil {
		return contracts.PanelTab{}, err
	}
	bounds := contracts.PanelRange{From: start.UnixMilli(), To: start.UnixMilli()}
	timeline.Spans, err = activitySpans(ctx, db, r.SwarmID, lanes, &bounds, selection.replay)
	if err != nil {
		return contracts.PanelTab{}, err
	}
	timeline.Marks, graph.Edges, err = activityMessages(ctx, db, r.SwarmID, lanes, nodes, &bounds, selection.replay)
	if err != nil {
		return contracts.PanelTab{}, err
	}
	bounds.To = max(bounds.To, bounds.From+1)
	if selection.replay != nil {
		bounds = selection.replay.PanelRange
		timeline.Playhead = &selection.replay.at
	}
	timeline.Range = &bounds
	graphBlocks := []contracts.PanelBlock{graph}
	if selection.graphFocused() {
		graphBlocks = append(graphBlocks, panel.Text(contracts.PanelBlock{
			Spans: []contracts.PanelSpan{{Type: "tab", ID: messagesTab, Text: "View matching messages"}},
		}))
	}
	lanesTab := panel.Tab("lanes", "Lanes", activityLaneBlocks(&timeline, nodes)...)
	tabs := panel.Tabs(lanesTab, panel.Tab("graph", "Graph", graphBlocks...))
	tabs.ID = "activity-views-" + r.SwarmID
	return panel.Tab(activityTab, "Activity", tabs), nil
}

func activityLaneBlocks(timeline *contracts.PanelBlock, live []contracts.PanelNode) []contracts.PanelBlock {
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
		Title: fmt.Sprintf("Previous members (%d)", len(retired.Lanes)), Collapsed: true,
		Blocks: []contracts.PanelBlock{retired},
	})}
}

func activityRoster(r *statusResult, replay *panelPlayback) (lanes, nodes []contracts.PanelNode) {
	for _, member := range r.Members {
		if member.State != stateLive && member.State != stateRetired {
			continue
		}
		if replay != nil && member.addStartedMS > replay.at {
			continue
		}
		node := contracts.PanelNode{ID: member.Name, Title: member.Name, SessionID: member.SessionID}
		lanes = append(lanes, node)
		if member.State != stateRetired || r.State == stateFinished {
			nodes = append(nodes, node)
		}
	}
	return lanes, nodes
}

func activitySpans(
	ctx context.Context, db *swarmStore, id string, lanes []contracts.PanelNode,
	bounds *contracts.PanelRange, replay *panelPlayback,
) (spans []contracts.PanelSpan, err error) {
	rows, err := db.QueryContext(ctx, `SELECT t.member_name, t.turn_id, t.started_at,
		COALESCE(t.ended_at, m.retired_at, s.finished_at), COALESCE(t.end_reason, '')
		FROM turn_spans t JOIN members m ON m.swarm_id = t.swarm_id AND m.name = t.member_name
		JOIN swarms s ON s.id = t.swarm_id
		WHERE t.swarm_id = ? AND t.started_at IS NOT NULL ORDER BY julianday(t.started_at), t.member_name, t.turn_id`, id)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	laneNames, now := activityNames(lanes), time.Now().UnixMilli()
	for rows.Next() {
		var span contracts.PanelSpan
		var from, reason string
		var to sql.NullString
		if err := rows.Scan(&span.Lane, &span.ID, &from, &to, &reason); err != nil {
			return nil, err
		}
		if _, ok := laneNames[span.Lane]; !ok {
			continue
		}
		span, err = activitySpan(span, from, to, reason, now)
		if err != nil {
			return nil, err
		}
		bounds.From, bounds.To = min(bounds.From, span.From), max(bounds.To, span.To)
		if replay != nil {
			if span.From > replay.at {
				continue
			}
			if span.To > replay.at {
				span.To, span.Tone = replay.at, "working"
			}
		}
		spans = append(spans, span)
	}
	return spans, rows.Err()
}

func activitySpan(span contracts.PanelSpan, from string, to sql.NullString, reason string, now int64) (
	contracts.PanelSpan, error,
) {
	start, err := time.Parse(time.RFC3339Nano, from)
	if err != nil {
		return span, err
	}
	span.From, span.To, span.Tone = start.UnixMilli(), max(start.UnixMilli(), now), "working"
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

func activityMessages(
	ctx context.Context, db *swarmStore, id string, lanes, nodes []contracts.PanelNode,
	bounds *contracts.PanelRange, replay *panelPlayback,
) (marks []contracts.PanelMark, edges []contracts.PanelEdge, err error) {
	rows, err := db.QueryContext(ctx, `SELECT seq, time, author_name, mentions_json
		FROM messages WHERE swarm_id = ? ORDER BY seq`, id)
	if err != nil {
		return nil, nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	laneNames, nodeNames := activityNames(lanes), activityNames(nodes)
	weights := make(map[panelMention]float64)
	for rows.Next() {
		mark, mentions, err := scanActivityMessage(rows)
		if err != nil {
			return nil, nil, err
		}
		bounds.From, bounds.To = min(bounds.From, mark.At), max(bounds.To, mark.At)
		if replay != nil && mark.At > replay.at {
			continue
		}
		if _, ok := laneNames[mark.Lane]; ok {
			marks = append(marks, mark)
		}
		countActivityMentions(weights, nodeNames, mark.Lane, mentions)
	}
	return marks, activityEdges(weights), rows.Err()
}

func scanActivityMessage(rows *sql.Rows) (contracts.PanelMark, []string, error) {
	var mark contracts.PanelMark
	var seq int64
	var stamp string
	var encoded []byte
	if err := rows.Scan(&seq, &stamp, &mark.Lane, &encoded); err != nil {
		return mark, nil, err
	}
	at, err := time.Parse(time.RFC3339Nano, stamp)
	if err != nil {
		return mark, nil, err
	}
	mark.At, mark.Ref = at.UnixMilli(), strconv.FormatInt(seq, 10)
	var mentions []string
	err = jsonv2.Unmarshal(encoded, &mentions)
	return mark, mentions, err
}

func countActivityMentions(
	weights map[panelMention]float64,
	nodes map[string]struct{},
	from string,
	mentions []string,
) {
	if _, ok := nodes[from]; !ok {
		return
	}
	for _, to := range mentions {
		if _, ok := nodes[to]; ok {
			weights[panelMention{From: from, To: to}]++
		}
	}
}

func activityEdges(weights map[panelMention]float64) []contracts.PanelEdge {
	edges := make([]contracts.PanelEdge, 0, len(weights))
	for pair, weight := range weights {
		edges = append(edges, contracts.PanelEdge{From: pair.From, To: pair.To, Weight: weight})
	}
	slices.SortFunc(edges, func(a, b contracts.PanelEdge) int {
		return cmp.Or(cmp.Compare(a.From, b.From), cmp.Compare(a.To, b.To))
	})
	return edges
}
