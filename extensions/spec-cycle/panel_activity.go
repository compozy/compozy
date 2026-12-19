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
	var liveUntil int64
	if m.delivery.state != deliveryMerged && !m.source.ReadAt.IsZero() {
		liveUntil = m.source.ReadAt.UnixMilli()
	}
	data.addSessions(m, liveUntil)
	data.addTransitions(m)
	var blocks []contracts.PanelBlock
	if now := m.rightNow(); now.Type != "" {
		blocks = append(blocks, now)
	}
	if data.first == 0 && len(data.entries) == 0 && page == nil {
		blocks = append(blocks, panel.Empty(contracts.PanelBlock{Title: m.locale.text("spec_cycle_activity_empty")}))
		return m.locale.text("spec_cycle_activity_empty_hint"), blocks, false
	}
	if data.first > 0 {
		if m.state != failed && liveUntil >= data.first {
			data.last = liveUntil
		}
		blocks = append(blocks, data.timeline(m.source.Attachment.Session, m.locale))
	}
	entries := recentActivity(data.entries, limit)
	var more bool
	if page != nil {
		entries, more = page.entries, page.more
	}
	log := contracts.PanelBlock{
		Title:    m.locale.text("spec_cycle_history"),
		Subtitle: m.locale.text("spec_cycle_history_help"),
		Entries:  entries,
	}
	blocks = append(blocks, panel.ActivityLog(log, m.locale.activityFallback(entries)))
	return m.locale.text("spec_cycle_history_hint"), blocks, more
}

// rightNow lists the parts in progress and the reviewers at work. A live session binds its row.
func (m *panelModel) rightNow() contracts.PanelBlock {
	var rows []contracts.PanelRow
	for _, part := range m.parts {
		if part.status != running && part.status != attention {
			continue
		}
		row := contracts.PanelRow{ID: part.ID, Title: part.Title, Subtitle: m.locale.text("spec_cycle_building_label")}
		switch {
		case part.status == attention:
			row.Subtitle, row.SecondaryState = m.locale.text(
				"spec_cycle_waiting_reply",
			), m.locale.statusLabel(
				attention,
			)
		case part.run.State == partRepairing:
			row.Subtitle = m.locale.text("spec_cycle_fixing_returned")
		case part.run.State == integrating:
			row.Subtitle = m.locale.text("spec_cycle_landing")
		}
		if part.session.Available {
			row.SessionID = part.session.ID
		}
		rows = append(rows, row)
	}
	for i, reviewer := range m.source.Run.Reviewers {
		if reviewer.State == reviewerComplete || reviewer.State == failed {
			continue
		}
		row := contracts.PanelRow{
			ID:       reviewer.Session,
			Title:    m.locale.format("spec_cycle_reviewer_number", map[string]any{paramNumber: i + 1}),
			Subtitle: m.locale.text("spec_cycle_checking_changes"),
		}
		if session := m.source.Sessions[reviewer.Session]; session.Available {
			row.SessionID = session.ID
		}
		rows = append(rows, row)
	}
	if len(rows) == 0 {
		return contracts.PanelBlock{}
	}
	groups := []contracts.PanelRowGroup{{Title: m.locale.text("spec_cycle_right_now"), Count: len(rows), Rows: rows}}
	return panel.List(
		contracts.PanelBlock{
			Title:    m.locale.text("spec_cycle_right_now"),
			Subtitle: m.locale.text("spec_cycle_right_now_help"),
			Groups:   groups,
		},
	)
}

func (a *activityData) addSessions(m *panelModel, liveUntil int64) {
	source := m.source
	sessions := slices.Collect(maps.Values(source.Sessions))
	slices.SortFunc(sessions, func(a, b sessionFacts) int {
		return cmp.Or(cmp.Compare(a.Role, b.Role), cmp.Compare(a.ID, b.ID))
	})
	workingParts := make(map[string]bool)
	for _, part := range m.parts {
		if part.status == running && part.session.Available {
			workingParts[part.session.ID] = true
		}
	}
	lead := source.Sessions[source.Attachment.Session]
	for _, session := range sessions {
		if !session.Available {
			continue
		}
		switch session.Role {
		case conductorRole:
			session.Label = m.locale.text("spec_cycle_conductor_label")
		case reviewerRole:
			session.Label = m.locale.text("spec_cycle_reviewer_label")
		}
		a.lanes = append(a.lanes, contracts.PanelNode{
			ID: session.ID, Title: session.Label, ShortLabel: shortLabel(session.Label), SessionID: session.ID,
		})
		a.entries = append(a.entries, m.locale.activityEntries(&session)...)
		if session.Role == builderRole {
			session.Working = workingParts[session.ID]
		}
		var spans []contracts.PanelSpan
		if session.ID == lead.ID {
			conductorUntil := liveUntil
			if m.state == failed && !session.Working {
				conductorUntil = 0
			}
			spans = m.locale.conductorSpans(session, conductorUntil, source.PR.MergedAt.UnixMilli())
		} else {
			spans = liveSessionSpans(session, liveUntil)
		}
		for _, span := range spans {
			a.observe(span.From)
			a.observe(span.To)
		}
		a.spans = append(a.spans, spans...)
		if session.Role != conductorRole && lead.Available && !session.CreatedAt.IsZero() {
			at := session.CreatedAt.UnixMilli()
			a.observe(at)
			a.arcs = append(a.arcs, contracts.PanelLaneArc{
				ID:       "dispatch-" + session.ID,
				FromLane: lead.ID,
				ToLane:   session.ID,
				At:       at,
				Kind:     "handoff",
				Label:    m.locale.text("spec_cycle_dispatched"),
			})
		}
	}
}

func (locale panelLanguage) conductorSpans(session sessionFacts, liveUntil, mergedAt int64) []contracts.PanelSpan {
	start := session.CreatedAt.UnixMilli()
	if start <= 0 {
		if i := slices.IndexFunc(session.Events, func(event contracts.SessionEvent) bool {
			return event.Type == eventStart && event.Timestamp.UnixMilli() > 0
		}); i >= 0 {
			start = session.Events[i].Timestamp.UnixMilli()
		}
	}
	end, tone := liveUntil, running
	if mergedAt > 0 {
		end, tone = mergedAt, done
	}
	if start <= 0 || end <= start {
		return liveSessionSpans(session, 0)
	}
	span := activitySpan(&session, start, end, tone)
	span.Label = locale.text("spec_cycle_orchestrating")
	return []contracts.PanelSpan{span}
}

func liveSessionSpans(session sessionFacts, liveUntil int64) []contracts.PanelSpan {
	session.Working = session.Working && liveUntil > 0
	spans := activitySpans(session)
	if !session.Working {
		return spans
	}
	start := session.CreatedAt.UnixMilli()
	if last := len(spans) - 1; last >= 0 {
		if spans[last].Tone == running {
			start = spans[last].From
			spans = spans[:last]
		} else {
			start = max(start, spans[last].To)
		}
	}
	if start > 0 && liveUntil > start {
		spans = append(spans, activitySpan(&session, start, liveUntil, running))
	}
	return spans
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
			ID:      id,
			Actor:   m.locale.text("spec_cycle_conductor_label"),
			Action:  m.locale.text("spec_cycle_combined_action"),
			Subject: part.Title,
			At:      &at,
			Status:  done,
		})
		lane := part.session
		if !lane.Available {
			lane = lead
		}
		if lane.Available {
			a.observe(at)
			label := m.locale.format("spec_cycle_landed_part", map[string]any{paramPart: part.Title})
			a.milestones = append(a.milestones, contracts.PanelMilestone{ID: id, Lane: lane.ID, At: at, Label: label})
			a.marks = append(a.marks, contracts.PanelMark{ID: id, Lane: lane.ID, At: at, Label: label})
		}
	}
	for i, repair := range m.source.Run.Repairs {
		builder := m.source.Sessions[m.source.Run.Parts[repair.Part].Session]
		at := repair.At.UnixMilli()
		id := fmt.Sprintf("repair-%d", i)
		a.entries = append(a.entries, contracts.PanelLogEntry{
			ID:      id,
			Actor:   m.locale.text("spec_cycle_conductor_label"),
			Action:  m.locale.text("spec_cycle_returned_action"),
			Subject: builder.Label,
			At:      &at,
			Detail:  repair.Reason,
			Status:  running,
		})
		if lead.Available && builder.Available && builder.ID != lead.ID && len(a.arcs) < 200 {
			a.observe(at)
			a.arcs = append(a.arcs, contracts.PanelLaneArc{
				ID: id, FromLane: lead.ID, ToLane: builder.ID, At: at, Kind: "return",
				Label: m.locale.text("spec_cycle_returned_for_fix"), Detail: repair.Reason,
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

func (a *activityData) timeline(conductor string, locale panelLanguage) contracts.PanelBlock {
	spans := a.spans
	priority := func(span contracts.PanelSpan) int {
		switch {
		case span.Lane == conductor:
			return 2
		case span.Tone == running:
			return 1
		default:
			return 0
		}
	}
	slices.SortFunc(spans, func(a, b contracts.PanelSpan) int {
		return cmp.Or(cmp.Compare(priority(b), priority(a)), cmp.Compare(b.From, a.From))
	})
	bounds := &contracts.PanelRange{From: a.first, To: max(a.first+1, a.last)}
	base := contracts.PanelBlock{
		Title:    locale.text("spec_cycle_timeline"),
		Subtitle: locale.text("spec_cycle_timeline_help"),
		Lanes:    a.lanes,
		Spans:    spans[:min(len(spans), 120)],
		Range:    bounds,
		Marks:    a.marks,
		Replay:   true,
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

func (locale panelLanguage) activityEntries(session *sessionFacts) []contracts.PanelLogEntry {
	var entries []contracts.PanelLogEntry
	for i := range session.Events {
		if entry, ok := locale.activityEntry(session, &session.Events[i]); ok {
			entries = append(entries, entry)
		}
	}
	return entries
}

func (locale panelLanguage) activityEntry(
	session *sessionFacts,
	event *contracts.SessionEvent,
) (contracts.PanelLogEntry, bool) {
	if event.Timestamp.IsZero() {
		return contracts.PanelLogEntry{}, false
	}
	entry := contracts.PanelLogEntry{
		ID: fmt.Sprintf("%s/%020d", session.ID, event.Sequence), Actor: session.Label,
		At: new(event.Timestamp.UnixMilli()), Group: session.Role, Thread: session.ID,
	}
	switch event.Type {
	case eventStart:
		entry.Action, entry.Status = locale.text("spec_cycle_started_work"), running
	case eventDone:
		entry.Action, entry.Status = locale.text("spec_cycle_finished_turn"), done
	case eventError:
		entry.Action, entry.Status = locale.text("spec_cycle_session_error"), failed
	case eventStop:
		entry.Action = locale.text("spec_cycle_stopped_action")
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

func (locale panelLanguage) activityFallback(entries []contracts.PanelLogEntry) contracts.PanelBlock {
	rows := make([]contracts.PanelRow, 0, len(entries))
	for _, entry := range entries {
		rows = append(rows, contracts.PanelRow{
			ID: entry.ID, Title: entry.Actor + " " + entry.Action,
			Subtitle: entry.Subject,
		})
	}
	return listBlock(locale.text("spec_cycle_activity_log"), rows)
}
