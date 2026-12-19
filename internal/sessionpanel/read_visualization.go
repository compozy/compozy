package sessionpanel

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	protocol "github.com/compozy/compozy/internal/extensionprotocol"
)

func (f TextFormat) renderVisualization(block *protocol.PanelBlock, line func(string)) bool {
	kind, ok := panelVisualizations[block.Type]
	if !ok {
		return false
	}
	line(block.Summary)
	kind.render(f, block, line)
	return true
}

func panelFact(line func(string), fields ...string) {
	line(strings.Join(slices.DeleteFunc(fields, func(field string) bool { return field == "" }), " · "))
}

func panelNumber[T int | int64 | float64](f TextFormat, value *T, suffix string) string {
	if value == nil {
		return ""
	}
	return f.number(*value) + suffix
}

func (f TextFormat) changeCount(value *int, one, many string) string {
	if value == nil {
		return ""
	}
	if f.Quantity != nil {
		return f.Quantity(int64(*value), one, many)
	}
	return fmt.Sprintf(many, f.number(*value))
}

func renderPanelLink(link *protocol.PanelLink, line func(string)) {
	if link != nil {
		panelFact(line, link.Label, link.URL)
	}
}

func (f TextFormat) renderStageTrack(block *protocol.PanelBlock, line func(string)) {
	labels := make(map[string]string, len(block.Stages))
	for _, stage := range block.Stages {
		labels[stage.ID] = stage.Label
		panelFact(line, stage.Label, f.label(stage.Status), stage.Meta, stage.Duration)
		if stage.Progress != nil {
			line(fmt.Sprintf(f.label("Progress: %s%%"), f.number(*stage.Progress*100)))
		}
		line(stage.Detail)
	}
	for _, loop := range block.Loops {
		panelFact(
			line,
			fmt.Sprintf("%s → %s ×%s", labels[loop.From], labels[loop.To], f.number(loop.Count)),
			loop.Label,
		)
		if loop.Failed {
			line(f.label("Failed"))
		}
		for _, reason := range loop.Reasons {
			line(reason)
		}
	}
}

func (f TextFormat) renderCriticalPath(block *protocol.PanelBlock, line func(string)) {
	lanes := make(map[string]string, len(block.Lanes))
	for _, lane := range block.Lanes {
		lanes[lane.ID] = lane.Title
		line(lane.Title)
	}
	for _, span := range block.Spans {
		panelFact(
			line,
			span.Label,
			lanes[span.Lane],
			f.label(span.Status),
			panelNumber(f, span.DurationMS, " ms"),
			span.Owner,
		)
		if len(span.Deps) > 0 {
			line(f.label("Depends on: ") + strings.Join(span.Deps, ", "))
		}
		if span.Rounds != nil {
			line(f.label("Rounds: ") + panelNumber(f, span.Rounds, ""))
		}
		line(span.Detail)
	}
}

func (f TextFormat) renderBudgetMeter(block *protocol.PanelBlock, line func(string)) {
	line(fmt.Sprintf(f.label("Total: %s"), cmp.Or(block.FormattedTotal, f.number(block.Total)+" "+block.Unit)))
	if block.Limit != nil {
		line(f.label("Limit: ") + cmp.Or(block.FormattedLimit, panelNumber(f, block.Limit, " "+block.Unit)))
	}
	if block.Complete != nil && !*block.Complete {
		line(f.label("Partial usage"))
		if len(block.MissingSources) > 0 {
			line(f.label("Missing sources: ") + strings.Join(block.MissingSources, ", "))
		}
	}
	for _, segment := range block.Segments {
		panelFact(line, segment.Label, cmp.Or(segment.Formatted, f.number(segment.Value)), segment.Secondary)
	}
}

func (f TextFormat) renderDAG(block *protocol.PanelBlock, line func(string)) {
	titles := make(map[string]string, len(block.Nodes))
	for _, node := range block.Nodes {
		titles[node.ID] = node.Title
		panelFact(line, node.Title, node.Group, f.label(node.Status), node.Owner, node.SessionID, node.Meta)
		if node.Critical {
			line(f.label("Critical path"))
		}
		if node.Badge != nil {
			line(f.label("Returns: ") + panelNumber(f, node.Badge, ""))
		}
		line(node.Detail)
		renderPanelLink(node.Link, line)
	}
	for _, edge := range block.Edges {
		label := titles[edge.From] + " → " + titles[edge.To]
		if edge.Critical {
			label += f.label(" (critical)")
		}
		line(label)
	}
}

func (f TextFormat) renderActivityLog(block *protocol.PanelBlock, line func(string)) {
	for _, entry := range block.Entries {
		fields := []string{entry.Actor, entry.Action, entry.Subject, entry.After}
		activity := strings.Join(slices.DeleteFunc(fields, func(field string) bool { return field == "" }), " ")
		panelFact(
			line,
			activity,
			cmp.Or(entry.TimeLabel, panelNumber(f, entry.At, " ms")),
			f.label(entry.Status),
			entry.Group,
		)
		line(entry.Quote)
		line(entry.Detail)
	}
}

func (f TextFormat) renderLanes(block *protocol.PanelBlock, line func(string)) {
	lanes := make(map[string]string, len(block.Lanes))
	for _, lane := range block.Lanes {
		lanes[lane.ID] = lane.Title
		panelFact(line, lane.Title, lane.Subtitle, lane.SessionID)
	}
	if block.Range != nil {
		line(fmt.Sprintf(f.label("Range: %s–%s ms since epoch"), f.number(block.Range.From), f.number(block.Range.To)))
	}
	if block.Playhead != nil {
		line(f.label("Playhead: ") + panelNumber(f, block.Playhead, f.label(" ms since epoch")))
	}
	for _, span := range block.Spans {
		timing := fmt.Sprintf("%s–%s ms", f.number(span.From), f.number(cmp.Or(span.To, span.From)))
		panelFact(line, lanes[span.Lane], cmp.Or(span.Label, span.Text), span.Tone, timing, span.Detail)
	}
	for _, mark := range block.Marks {
		panelFact(line, lanes[mark.Lane], cmp.Or(mark.Label, mark.Ref), f.number(mark.At)+" ms", mark.Tone)
	}
	for _, mark := range block.Milestones {
		panelFact(line, lanes[mark.Lane], mark.Label, f.number(mark.At)+" ms", mark.Code)
	}
	for _, arc := range block.Arcs {
		panelFact(
			line,
			lanes[arc.FromLane]+" → "+lanes[arc.ToLane],
			f.label(arc.Kind),
			arc.Label,
			f.number(arc.At)+" ms",
		)
		line(arc.Detail)
	}
}

func (f TextFormat) renderBranchGraph(block *protocol.PanelBlock, line func(string)) {
	line(block.Branch)
	if block.Head != "" {
		line("HEAD: " + block.Head)
	}
	for _, commit := range block.Commits {
		panelFact(line, commit.Title, commit.Author, f.label(commit.Status), commit.Tag,
			cmp.Or(commit.TimeLabel, panelNumber(f, commit.At, " ms")))
		panelFact(line, commit.SourceBranch, commit.SourceSHA, commit.SHA, commit.Trailer)
		panelFact(
			line,
			f.changeCount(commit.Files, "1 file", "%s files"),
			f.changeCount(commit.Added, "1 added", "%s added"),
			f.changeCount(
				commit.Removed,
				"1 removed",
				"%s removed",
			),
			f.changeCount(commit.ConflictCount, "1 conflict", "%s conflicts"),
		)
		line(commit.ConflictSummary)
		line(commit.Body)
	}
}

func (f TextFormat) renderConflictMatrix(block *protocol.PanelBlock, line func(string)) {
	columns := make(map[string]string, len(block.Columns))
	for _, column := range block.Columns {
		columns[column.ID] = column.Title
		panelFact(line, column.Title, column.Subtitle, column.Status)
	}
	for _, file := range block.Files {
		line(file.Path)
		if file.Recorded {
			line(f.label("Open overlap"))
		}
		for _, edit := range file.Edits {
			panelFact(
				line,
				columns[edit.ColumnID],
				fmt.Sprintf(f.label("lines %s–%s"), f.number(edit.Lines.From), f.number(edit.Lines.To)),
				edit.Summary,
			)
		}
		if file.ResolvedBy != "" {
			line(f.label("Resolved by: ") + columns[file.ResolvedBy])
		}
	}
}

func (f TextFormat) renderFindings(block *protocol.PanelBlock, line func(string)) {
	actors := make(map[string]string, len(block.Actors))
	for _, actor := range block.Actors {
		actors[actor.ID] = actor.Name
		panelFact(
			line,
			actor.Name,
			actor.Role,
			actor.Step,
			f.number(actor.Done)+"/"+f.number(actor.Total),
			f.label(actor.Status),
		)
	}
	for _, finding := range block.Findings {
		panelFact(
			line,
			finding.Title,
			actors[finding.ActorID],
			f.label(finding.Severity),
			f.label(finding.Disposition),
			finding.TimeLabel,
		)
		line(finding.Summary)
		line(finding.RepairStatus)
		panelFact(line, finding.Location, finding.Ref, finding.OverlapKey)
		line(finding.Evidence)
	}
}

func (f TextFormat) renderChecks(block *protocol.PanelBlock, line func(string)) {
	if block.TotalDurationMS != nil {
		line(f.label("Total duration: ") + panelNumber(f, block.TotalDurationMS, " ms"))
	}
	for _, check := range block.Items {
		panelFact(
			line,
			check.Label,
			f.label(check.Status),
			cmp.Or(check.Duration, panelNumber(f, check.DurationMS, " ms")),
		)
		if check.StartMS != nil {
			line(f.label("Start offset: ") + panelNumber(f, check.StartMS, " ms"))
		}
		line(check.Detail)
		line(check.RepairNote)
		line(check.Excerpt)
	}
}

func (f TextFormat) renderRunTransit(block *protocol.PanelBlock, line func(string)) {
	if block.From != nil && block.To != nil {
		panelFact(line, block.From.Code+" → "+block.To.Code, block.From.Label, block.To.Label)
	}
	if block.Progress != nil {
		line(fmt.Sprintf(f.label("Progress: %s%%"), f.number(*block.Progress*100)))
	}
	panelFact(line, f.label(block.Status), block.Badge, block.Meta)
	renderPanelLink(block.Link, line)
}
