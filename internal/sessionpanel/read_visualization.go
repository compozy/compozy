package sessionpanel

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	protocol "github.com/compozy/compozy/internal/extensionprotocol"
)

func renderVisualization(block *protocol.PanelBlock, line func(string)) bool {
	kind, ok := panelVisualizations[block.Type]
	if !ok {
		return false
	}
	line(block.Summary)
	kind.render(block, line)
	return true
}

func panelFact(line func(string), fields ...string) {
	line(strings.Join(slices.DeleteFunc(fields, func(field string) bool { return field == "" }), " · "))
}

func panelNumber[T int | int64 | float64](value *T, suffix string) string {
	if value == nil {
		return ""
	}
	return fmt.Sprint(*value) + suffix
}

func renderPanelLink(link *protocol.PanelLink, line func(string)) {
	if link != nil {
		panelFact(line, link.Label, link.URL)
	}
}

func renderStageTrack(block *protocol.PanelBlock, line func(string)) {
	labels := make(map[string]string, len(block.Stages))
	for _, stage := range block.Stages {
		labels[stage.ID] = stage.Label
		panelFact(line, stage.Label, stage.Status, stage.Meta, stage.Duration)
		if stage.Progress != nil {
			line(fmt.Sprintf("Progress: %g%%", *stage.Progress*100))
		}
		line(stage.Detail)
	}
	for _, loop := range block.Loops {
		panelFact(line, fmt.Sprintf("%s → %s ×%d", labels[loop.From], labels[loop.To], loop.Count), loop.Label)
		if loop.Failed {
			line("Failed")
		}
		for _, reason := range loop.Reasons {
			line(reason)
		}
	}
}

func renderCriticalPath(block *protocol.PanelBlock, line func(string)) {
	lanes := make(map[string]string, len(block.Lanes))
	for _, lane := range block.Lanes {
		lanes[lane.ID] = lane.Title
		line(lane.Title)
	}
	for _, span := range block.Spans {
		panelFact(line, span.Label, lanes[span.Lane], span.Status, panelNumber(span.DurationMS, " ms"), span.Owner)
		if len(span.Deps) > 0 {
			line("Depends on: " + strings.Join(span.Deps, ", "))
		}
		if span.Rounds != nil {
			line("Rounds: " + panelNumber(span.Rounds, ""))
		}
		line(span.Detail)
	}
}

func renderBudgetMeter(block *protocol.PanelBlock, line func(string)) {
	line(fmt.Sprintf("Total: %s", cmp.Or(block.FormattedTotal, fmt.Sprintf("%g %s", block.Total, block.Unit))))
	if block.Limit != nil {
		line("Limit: " + cmp.Or(block.FormattedLimit, panelNumber(block.Limit, " "+block.Unit)))
	}
	if block.Complete != nil && !*block.Complete {
		line("Partial usage")
		if len(block.MissingSources) > 0 {
			line("Missing sources: " + strings.Join(block.MissingSources, ", "))
		}
	}
	for _, segment := range block.Segments {
		panelFact(line, segment.Label, cmp.Or(segment.Formatted, fmt.Sprintf("%g", segment.Value)), segment.Secondary)
	}
}

func renderDAG(block *protocol.PanelBlock, line func(string)) {
	titles := make(map[string]string, len(block.Nodes))
	for _, node := range block.Nodes {
		titles[node.ID] = node.Title
		panelFact(line, node.Title, node.Group, node.Status, node.Owner, node.SessionID, node.Meta)
		if node.Critical {
			line("Critical path")
		}
		if node.Badge != nil {
			line("Returns: " + panelNumber(node.Badge, ""))
		}
		line(node.Detail)
		renderPanelLink(node.Link, line)
	}
	for _, edge := range block.Edges {
		label := titles[edge.From] + " → " + titles[edge.To]
		if edge.Critical {
			label += " (critical)"
		}
		line(label)
	}
}

func renderActivityLog(block *protocol.PanelBlock, line func(string)) {
	for _, entry := range block.Entries {
		fields := []string{entry.Actor, entry.Action, entry.Subject, entry.After}
		activity := strings.Join(slices.DeleteFunc(fields, func(field string) bool { return field == "" }), " ")
		panelFact(line, activity, cmp.Or(entry.TimeLabel, panelNumber(entry.At, " ms")), entry.Status, entry.Group)
		line(entry.Quote)
		line(entry.Detail)
	}
}

func renderLanes(block *protocol.PanelBlock, line func(string)) {
	lanes := make(map[string]string, len(block.Lanes))
	for _, lane := range block.Lanes {
		lanes[lane.ID] = lane.Title
		panelFact(line, lane.Title, lane.Subtitle, lane.SessionID)
	}
	if block.Range != nil {
		line(fmt.Sprintf("Range: %d–%d ms since epoch", block.Range.From, block.Range.To))
	}
	if block.Playhead != nil {
		line("Playhead: " + panelNumber(block.Playhead, " ms since epoch"))
	}
	for _, span := range block.Spans {
		timing := fmt.Sprintf("%d–%d ms", span.From, cmp.Or(span.To, span.From))
		panelFact(line, lanes[span.Lane], cmp.Or(span.Label, span.Text), span.Tone, timing, span.Detail)
	}
	for _, mark := range block.Marks {
		panelFact(line, lanes[mark.Lane], cmp.Or(mark.Label, mark.Ref), fmt.Sprintf("%d ms", mark.At), mark.Tone)
	}
	for _, mark := range block.Milestones {
		panelFact(line, lanes[mark.Lane], mark.Label, fmt.Sprintf("%d ms", mark.At), mark.Code)
	}
	for _, arc := range block.Arcs {
		panelFact(line, lanes[arc.FromLane]+" → "+lanes[arc.ToLane], arc.Kind, arc.Label, fmt.Sprintf("%d ms", arc.At))
		line(arc.Detail)
	}
}

func renderBranchGraph(block *protocol.PanelBlock, line func(string)) {
	line(block.Branch)
	if block.Head != "" {
		line("HEAD: " + block.Head)
	}
	for _, commit := range block.Commits {
		panelFact(line, commit.Title, commit.Author, commit.Status, commit.Tag,
			cmp.Or(commit.TimeLabel, panelNumber(commit.At, " ms")))
		panelFact(line, commit.SourceBranch, commit.SourceSHA, commit.SHA, commit.Trailer)
		panelFact(line, panelNumber(commit.Files, " files"), panelNumber(commit.Added, " added"),
			panelNumber(commit.Removed, " removed"), panelNumber(commit.ConflictCount, " conflicts"))
		line(commit.ConflictSummary)
		line(commit.Body)
	}
}

func renderConflictMatrix(block *protocol.PanelBlock, line func(string)) {
	columns := make(map[string]string, len(block.Columns))
	for _, column := range block.Columns {
		columns[column.ID] = column.Title
		panelFact(line, column.Title, column.Subtitle, column.Status)
	}
	for _, file := range block.Files {
		line(file.Path)
		if file.Recorded {
			line("Open overlap")
		}
		for _, edit := range file.Edits {
			panelFact(
				line,
				columns[edit.ColumnID],
				fmt.Sprintf("lines %d–%d", edit.Lines.From, edit.Lines.To),
				edit.Summary,
			)
		}
		if file.ResolvedBy != "" {
			line("Resolved by: " + columns[file.ResolvedBy])
		}
	}
}

func renderFindings(block *protocol.PanelBlock, line func(string)) {
	actors := make(map[string]string, len(block.Actors))
	for _, actor := range block.Actors {
		actors[actor.ID] = actor.Name
		panelFact(line, actor.Name, actor.Role, actor.Step, fmt.Sprintf("%d/%d", actor.Done, actor.Total), actor.Status)
	}
	for _, finding := range block.Findings {
		panelFact(
			line,
			finding.Title,
			actors[finding.ActorID],
			finding.Severity,
			finding.Disposition,
			finding.TimeLabel,
		)
		line(finding.Summary)
		line(finding.RepairStatus)
		panelFact(line, finding.Location, finding.Ref, finding.OverlapKey)
		line(finding.Evidence)
	}
}

func renderChecks(block *protocol.PanelBlock, line func(string)) {
	if block.TotalDurationMS != nil {
		line("Total duration: " + panelNumber(block.TotalDurationMS, " ms"))
	}
	for _, check := range block.Items {
		panelFact(line, check.Label, check.Status, cmp.Or(check.Duration, panelNumber(check.DurationMS, " ms")))
		if check.StartMS != nil {
			line("Start offset: " + panelNumber(check.StartMS, " ms"))
		}
		line(check.Detail)
		line(check.RepairNote)
		line(check.Excerpt)
	}
}

func renderRunTransit(block *protocol.PanelBlock, line func(string)) {
	if block.From != nil && block.To != nil {
		panelFact(line, block.From.Code+" → "+block.To.Code, block.From.Label, block.To.Label)
	}
	if block.Progress != nil {
		line(fmt.Sprintf("Progress: %g%%", *block.Progress*100))
	}
	panelFact(line, block.Status, block.Badge, block.Meta)
	renderPanelLink(block.Link, line)
}
