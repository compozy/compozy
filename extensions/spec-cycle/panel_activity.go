package speccycle

import (
	"cmp"
	"fmt"
	"maps"
	"slices"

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

func (m *panelModel) activity(limit int, page *activityPage) (string, []contracts.PanelBlock, bool) {
	var data activityData
	data.addSessions(m.source)
	data.addTransitions(m)
	var blocks []contracts.PanelBlock
	if now := m.rightNow(); now.Type != "" {
		blocks = append(blocks, now)
	}
	if data.first == 0 && len(data.entries) == 0 && page == nil {
		blocks = append(blocks, panel.Empty(contracts.PanelBlock{Title: "No activity yet"}))
		return "There is no run activity to show yet.", blocks, false
	}
	if data.first > 0 {
		blocks = append(blocks, data.timeline())
	}
	entries := recentActivity(data.entries, limit)
	var more bool
	if page != nil {
		entries, more = page.entries, page.more
	}
	log := contracts.PanelBlock{Title: "History", Subtitle: historyHelp, Entries: entries}
	blocks = append(blocks, panel.ActivityLog(log, activityFallback(entries)))
	return "Follow the work across sessions, from dispatch through integration.", blocks, more
}

// rightNow lists the parts in progress and the reviewers at work. A live session binds its row.
func (m *panelModel) rightNow() contracts.PanelBlock {
	var rows []contracts.PanelRow
	for _, part := range m.parts {
		if part.status != running && part.status != attention {
			continue
		}
		row := contracts.PanelRow{ID: part.ID, Title: part.Title, Subtitle: "Building"}
		switch {
		case part.status == attention:
			row.Subtitle, row.SecondaryState = "Waiting for your reply", statusLabel(attention)
		case part.run.State == "repairing":
			row.Subtitle = "Fixing what was sent back"
		case part.run.State == integrating:
			row.Subtitle = "Landing on the shared branch"
		}
		if part.session.Available {
			row.SessionID = part.session.ID
		}
		rows = append(rows, row)
	}
	for i, reviewer := range m.source.Run.Reviewers {
		if reviewer.State == "complete" || reviewer.State == failed {
			continue
		}
		row := contracts.PanelRow{ID: reviewer.Session, Title: fmt.Sprintf("Reviewer %d", i+1),
			Subtitle: "Checking the combined changes"}
		if session := m.source.Sessions[reviewer.Session]; session.Available {
			row.SessionID = session.ID
		}
		rows = append(rows, row)
	}
	if len(rows) == 0 {
		return contracts.PanelBlock{}
	}
	groups := []contracts.PanelRowGroup{{Title: "Right now", Count: len(rows), Rows: rows}}
	return panel.List(contracts.PanelBlock{Title: "Right now", Subtitle: rightNowHelp, Groups: groups})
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
		a.entries = append(a.entries, activityEntries(&session)...)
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
		id := "landed-" + part.landed.SHA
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
		Title: "Timeline", Subtitle: timelineHelp, Lanes: a.lanes, Spans: spans[:min(len(spans), 120)],
		Range: bounds, Marks: a.marks, Replay: true,
	}
	rich := base
	rich.Arcs, rich.Milestones = a.arcs, a.milestones
	return panel.Lanes(rich, panel.Timeline(base))
}

func activitySpans(session sessionFacts) []contracts.PanelSpan {
	var spans []contracts.PanelSpan
	var start, last int64
	for _, event := range session.Events {
		at := event.Timestamp.UnixMilli()
		if at <= 0 {
			continue
		}
		last = max(last, at)
		if event.Type == eventStart {
			start = at
			continue
		}
		if start == 0 || at < start {
			continue
		}
		if tone := outcomeTone(event.Type); tone != "" {
			spans = append(spans, activitySpan(&session, start, at, tone))
			start = 0
		}
	}
	if start > 0 && session.Working {
		spans = append(spans, activitySpan(&session, start, last, running))
	}
	return spans
}

func activitySpan(session *sessionFacts, from, to int64, tone string) contracts.PanelSpan {
	return contracts.PanelSpan{
		Lane: session.ID, From: from, To: to, Label: session.Label, Detail: session.Model, Tone: tone,
	}
}

func outcomeTone(event string) string {
	switch event {
	case eventDone, eventQuiesced:
		return done
	case eventError:
		return failed
	case eventStop:
		return stoppedTone
	default:
		return ""
	}
}

func activityEntries(session *sessionFacts) []contracts.PanelLogEntry {
	var entries []contracts.PanelLogEntry
	for i := range session.Events {
		if entry, ok := activityEntry(session, &session.Events[i]); ok {
			entries = append(entries, entry)
		}
	}
	return entries
}

func activityEntry(session *sessionFacts, event *contracts.SessionEvent) (contracts.PanelLogEntry, bool) {
	if event.Timestamp.IsZero() {
		return contracts.PanelLogEntry{}, false
	}
	entry := contracts.PanelLogEntry{
		ID: fmt.Sprintf("%s/%020d", session.ID, event.Sequence), Actor: session.Label,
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
		return contracts.PanelLogEntry{}, false
	}
	return entry, true
}

const (
	maxPanelWindow = 120
	stoppedTone    = "stopped"
)

func activityLimit(limit int) int {
	return min(cmp.Or(limit, 60), maxPanelWindow)
}

func compareActivity(a, b contracts.PanelLogEntry) int {
	return cmp.Or(cmp.Compare(*a.At, *b.At), cmp.Compare(a.ID, b.ID))
}

func recentActivity(entries []contracts.PanelLogEntry, limit int) []contracts.PanelLogEntry {
	slices.SortFunc(entries, compareActivity)
	return entries[max(0, len(entries)-activityLimit(limit)):]
}

func activityFallback(entries []contracts.PanelLogEntry) contracts.PanelBlock {
	rows := make([]contracts.PanelRow, 0, len(entries))
	for _, entry := range entries {
		rows = append(rows, contracts.PanelRow{ID: entry.ID, Title: entry.Actor + " " + entry.Action,
			Subtitle: entry.Subject})
	}
	return listBlock("Activity log", rows)
}
