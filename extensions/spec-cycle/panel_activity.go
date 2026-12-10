package speccycle

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"time"

	"github.com/compozy/compozy/sdk/go/contracts"
	"github.com/compozy/compozy/sdk/go/panel"
)

type activityData struct {
	entries     []contracts.PanelLogEntry
	lanes       []contracts.PanelNode
	spans       []contracts.PanelSpan
	arcs        []contracts.PanelLaneArc
	milestones  []contracts.PanelMilestone
	marks       []contracts.PanelMark
	first, last int64
}

func (m *panelModel) activity(limit int, after int64) (string, []contracts.PanelBlock, bool) {
	var data activityData
	data.addSessions(m.source)
	data.addTransitions(m)
	if data.first == 0 && len(data.entries) == 0 {
		return "There is no run activity to show yet.",
			[]contracts.PanelBlock{panel.Empty(contracts.PanelBlock{Title: "No activity yet"})}, false
	}
	var blocks []contracts.PanelBlock
	if data.first > 0 {
		blocks = append(blocks, data.timeline())
	}
	rows, entries, more := logWindow(data.entries, limit, after)
	blocks = append(blocks, panel.ActivityLog(contracts.PanelBlock{Title: "Activity log", Entries: entries},
		listBlock("Activity log", rows)))
	return "Follow the work across sessions, from dispatch through integration.", blocks, more
}

func (a *activityData) addSessions(source *snapshot) {
	sessions := slices.Collect(maps.Values(source.Sessions))
	slices.SortFunc(sessions, func(a, b sessionFacts) int {
		return cmp.Or(cmp.Compare(a.Role, b.Role), cmp.Compare(a.ID, b.ID))
	})
	lead := source.Sessions[source.Attachment.Session]
	for _, session := range sessions {
		if !session.Available {
			continue
		}
		a.lanes = append(a.lanes, contracts.PanelNode{ID: session.ID, Title: session.Label, SessionID: session.ID})
		a.entries = append(a.entries, activityEntries(session)...)
		times := activitySpans(session)
		for _, span := range times {
			a.observe(span.From)
			a.observe(span.To)
		}
		a.spans = append(a.spans, times...)
		if session.Role != conductorRole && lead.Available && !session.CreatedAt.IsZero() {
			at := session.CreatedAt.UnixMilli()
			a.observe(at)
			a.arcs = append(a.arcs, contracts.PanelLaneArc{
				ID:       "dispatch-" + session.ID,
				FromLane: lead.ID,
				ToLane:   session.ID,
				At:       at,
				Kind:     "handoff",
				Label:    "Dispatched",
			})
		}
	}
}

func (a *activityData) addTransitions(m *panelModel) {
	lead := m.source.Sessions[m.source.Attachment.Session]
	for _, part := range m.parts {
		if part.landed == nil || part.landed.At.IsZero() {
			continue
		}
		at := part.landed.At.UnixMilli()
		id := "landed-" + part.ID
		a.entries = append(a.entries, contracts.PanelLogEntry{
			ID: id, Actor: conductorLabel, Action: "combined", Subject: part.Title, At: &at, Status: done,
		})
		lane := part.session
		if !lane.Available {
			lane = lead
		}
		if lane.Available {
			a.observe(at)
			label := "Landed " + part.Title
			a.milestones = append(a.milestones, contracts.PanelMilestone{ID: id, Lane: lane.ID, At: at, Label: label})
			a.marks = append(a.marks, contracts.PanelMark{ID: id, Lane: lane.ID, At: at, Label: label})
		}
	}
	for i, repair := range m.source.Run.Repairs {
		builder := m.source.Sessions[m.source.Run.Parts[repair.Part].Session]
		at := repair.At.UnixMilli()
		id := fmt.Sprintf("repair-%d", i)
		a.entries = append(a.entries, contracts.PanelLogEntry{
			ID: id, Actor: conductorLabel, Action: "sent back for a fix", Subject: builder.Label,
			At: &at, Detail: repair.Reason, Status: running,
		})
		if lead.Available && builder.Available && builder.ID != lead.ID && len(a.arcs) < 200 {
			a.observe(at)
			a.arcs = append(a.arcs, contracts.PanelLaneArc{
				ID: id, FromLane: lead.ID, ToLane: builder.ID, At: at, Kind: "return",
				Label: "Sent back for a fix", Detail: repair.Reason,
			})
		}
	}
}

func (a *activityData) observe(at int64) {
	if at <= 0 {
		return
	}
	if a.first == 0 || at < a.first {
		a.first = at
	}
	a.last = max(a.last, at)
}

func (a *activityData) timeline() contracts.PanelBlock {
	spans := a.spans
	slices.SortFunc(spans, func(a, b contracts.PanelSpan) int { return cmp.Compare(b.From, a.From) })
	bounds := &contracts.PanelRange{From: a.first, To: max(a.first+1, a.last)}
	base := contracts.PanelBlock{
		Title: "Session activity", Lanes: a.lanes, Spans: spans[:min(len(spans), 120)],
		Range: bounds, Marks: a.marks, Replay: true,
	}
	rich := base
	rich.Arcs, rich.Milestones = a.arcs, a.milestones
	return panel.Lanes(rich, panel.Timeline(base))
}

func activitySpans(session sessionFacts) []contracts.PanelSpan {
	var spans []contracts.PanelSpan
	var start int64
	for _, event := range session.Events {
		at := event.Timestamp.UnixMilli()
		if at <= 0 {
			continue
		}
		if event.Type == eventStart {
			start = at
			continue
		}
		if start == 0 || at < start {
			continue
		}
		if event.Type == eventDone || event.Type == eventError || event.Type == eventQuiesced ||
			event.Type == eventStop {
			spans = append(
				spans,
				contracts.PanelSpan{Lane: session.ID, From: start, To: at, Label: session.Label, Detail: session.Model},
			)
			start = 0
		}
	}
	if start > 0 && session.Working {
		spans = append(spans, contracts.PanelSpan{
			Lane:   session.ID,
			From:   start,
			To:     max(start, time.Now().UnixMilli()),
			Label:  session.Label,
			Detail: session.Model,
		})
	}
	return spans
}

func activityEntries(session sessionFacts) []contracts.PanelLogEntry {
	var entries []contracts.PanelLogEntry
	for _, event := range session.Events {
		if event.Timestamp.IsZero() {
			continue
		}
		entry := contracts.PanelLogEntry{
			ID: session.ID + "/" + strconv.FormatInt(event.Sequence, 10), Actor: session.Label,
			At: new(event.Timestamp.UnixMilli()), Group: session.Role, Thread: session.ID,
		}
		switch event.Type {
		case eventStart:
			entry.Action, entry.Status = "started work", running
		case eventDone:
			entry.Action, entry.Status = "finished a turn", done
		case eventError:
			entry.Action, entry.Status = "hit a session error", failed
		case eventStop:
			entry.Action = "stopped"
		default:
			continue
		}
		entries = append(entries, entry)
	}
	return entries
}

func logWindow(
	entries []contracts.PanelLogEntry,
	limit int,
	after int64,
) ([]contracts.PanelRow, []contracts.PanelLogEntry, bool) {
	entries = slices.DeleteFunc(entries, func(entry contracts.PanelLogEntry) bool { return *entry.At <= after })
	slices.SortFunc(entries, func(a, b contracts.PanelLogEntry) int {
		if after > 0 {
			return cmp.Or(cmp.Compare(*a.At, *b.At), cmp.Compare(a.ID, b.ID))
		}
		return cmp.Or(cmp.Compare(*b.At, *a.At), cmp.Compare(a.ID, b.ID))
	})
	window := min(cmp.Or(limit, 60), 120)
	more := len(entries) > window
	entries = entries[:min(len(entries), window)]
	var rows []contracts.PanelRow
	for _, entry := range entries {
		rows = append(
			rows,
			contracts.PanelRow{ID: entry.ID, Title: entry.Actor + " " + entry.Action, Subtitle: entry.Subject},
		)
	}
	return rows, entries, more
}
