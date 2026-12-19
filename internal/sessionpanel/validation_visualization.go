package sessionpanel

import (
	"fmt"
	"net/url"
	"slices"
	"strings"

	protocol "github.com/compozy/compozy/internal/extensionprotocol"
)

const (
	panelItemLimit  = 200
	checksBlockType = "checks"

	statusQueued    = "queued"
	statusRunning   = "running"
	statusWaiting   = "waiting"
	statusAttention = "attention"
	statusDone      = "done"
	statusFailed    = "failed"
)

type panelVisualization struct {
	validate func(*protocol.PanelBlock, string) error
	render   func(TextFormat, *protocol.PanelBlock, func(string))
}

var panelVisualizations = map[string]panelVisualization{
	"stage_track":     {validateStageTrack, TextFormat.renderStageTrack},
	"critical_path":   {validateCriticalPath, TextFormat.renderCriticalPath},
	"budget_meter":    {validateBudgetMeter, TextFormat.renderBudgetMeter},
	"dag":             {validateDAG, TextFormat.renderDAG},
	"activity_log":    {validateActivityLog, TextFormat.renderActivityLog},
	"lanes":           {validateLanes, TextFormat.renderLanes},
	"branch_graph":    {validateBranchGraph, TextFormat.renderBranchGraph},
	"conflict_matrix": {validateConflictMatrix, TextFormat.renderConflictMatrix},
	"findings":        {validateFindings, TextFormat.renderFindings},
	checksBlockType:   {validateChecks, TextFormat.renderChecks},
	"run_transit":     {validateRunTransit, TextFormat.renderRunTransit},
}

func validateVisualizationBlock(block *protocol.PanelBlock, path string) error {
	kind, ok := panelVisualizations[block.Type]
	if !ok {
		return nil
	}
	if block.Fallback == nil || !slices.Contains(legacyBlockTypes, block.Fallback.Type) {
		return fmt.Errorf("%s.fallback: %s requires a fallback to an existing v1 block", path, block.Type)
	}
	return kind.validate(block, path)
}

// panelIDs checks the item window and supplies the IDs used to validate cross-references.
func panelIDs[T any](items []T, path string, idOf func(T) string) (map[string]struct{}, error) {
	if len(items) > panelItemLimit {
		return nil, fmt.Errorf("%s: exceeds %d items", path, panelItemLimit)
	}
	ids := make(map[string]struct{}, len(items))
	for i, item := range items {
		id := idOf(item)
		if _, exists := ids[id]; id == "" || exists {
			return nil, fmt.Errorf("%s[%d]: requires a unique id", path, i)
		}
		ids[id] = struct{}{}
	}
	return ids, nil
}

func hasPanelID(ids map[string]struct{}, id string) bool {
	_, ok := ids[id]
	return ok
}

func unitProgress(progress *float64) bool {
	return progress != nil && *progress >= 0 && *progress <= 1
}

func validateStageTrack(block *protocol.PanelBlock, path string) error {
	stages, err := panelIDs(block.Stages, path+".stages", func(s protocol.PanelStage) string { return s.ID })
	if err != nil {
		return err
	}
	if len(stages) == 0 {
		return fmt.Errorf("%s.stages: at least one stage is required", path)
	}
	for i, stage := range block.Stages {
		if stage.Label == "" ||
			!slices.Contains(
				[]string{statusQueued, statusRunning, statusAttention, statusDone, statusFailed},
				stage.Status,
			) {
			return fmt.Errorf("%s.stages[%d]: requires label and valid status", path, i)
		}
		if stage.Progress != nil && !unitProgress(stage.Progress) {
			return fmt.Errorf("%s.stages[%d].progress: expected a fraction from 0 to 1", path, i)
		}
	}
	if _, err := panelIDs(block.Loops, path+".loops", func(l protocol.PanelLoop) string { return l.ID }); err != nil {
		return err
	}
	for i, loop := range block.Loops {
		if loop.Count < 1 || !hasPanelID(stages, loop.From) || !hasPanelID(stages, loop.To) {
			return fmt.Errorf("%s.loops[%d]: requires known stages and a positive count", path, i)
		}
		if len(loop.Reasons) > panelItemLimit {
			return fmt.Errorf("%s.loops[%d].reasons: exceeds %d items", path, i, panelItemLimit)
		}
	}
	return nil
}

func panelNodeIDs(nodes []protocol.PanelNode, path string) (map[string]struct{}, error) {
	ids, err := panelIDs(nodes, path, func(n protocol.PanelNode) string { return n.ID })
	if err != nil {
		return nil, err
	}
	for i, node := range nodes {
		if node.Title == "" {
			return nil, fmt.Errorf("%s[%d].title: required", path, i)
		}
	}
	return ids, nil
}

func validGraphStatus(status string) bool {
	return slices.Contains(
		[]string{statusQueued, statusWaiting, statusRunning, statusAttention, statusDone, statusFailed},
		status,
	)
}

func validateCriticalPath(block *protocol.PanelBlock, path string) error {
	lanes, err := panelNodeIDs(block.Lanes, path+".lanes")
	if err != nil {
		return err
	}
	spans, err := panelIDs(block.Spans, path+".spans", func(s protocol.PanelSpan) string { return s.ID })
	if err != nil {
		return err
	}
	edges := make(map[string][]string, len(spans))
	for i, span := range block.Spans {
		if span.Label == "" || !validGraphStatus(span.Status) || !hasPanelID(lanes, span.Lane) {
			return fmt.Errorf("%s.spans[%d]: requires label, valid status and a known lane", path, i)
		}
		if span.DurationMS != nil && *span.DurationMS < 0 {
			return fmt.Errorf("%s.spans[%d].duration_ms: expected a non-negative duration", path, i)
		}
		if len(span.Deps) > panelItemLimit {
			return fmt.Errorf("%s.spans[%d].deps: exceeds %d items", path, i, panelItemLimit)
		}
		for _, dep := range span.Deps {
			if !hasPanelID(spans, dep) {
				return fmt.Errorf("%s.spans[%d].deps: unknown span %q", path, i, dep)
			}
			edges[dep] = append(edges[dep], span.ID)
		}
	}
	return validateAcyclicGraph(spans, edges, path+".spans")
}

func validateDAG(block *protocol.PanelBlock, path string) error {
	nodes, err := panelNodeIDs(block.Nodes, path+".nodes")
	if err != nil {
		return err
	}
	for i, node := range block.Nodes {
		if !validGraphStatus(node.Status) {
			return fmt.Errorf("%s.nodes[%d].status: invalid", path, i)
		}
	}
	if len(block.Edges) > panelItemLimit {
		return fmt.Errorf("%s.edges: exceeds %d items", path, panelItemLimit)
	}
	edges := make(map[string][]string, len(nodes))
	for i, edge := range block.Edges {
		if !hasPanelID(nodes, edge.From) || !hasPanelID(nodes, edge.To) {
			return fmt.Errorf("%s.edges[%d]: expected known nodes", path, i)
		}
		edges[edge.From] = append(edges[edge.From], edge.To)
	}
	return validateAcyclicGraph(nodes, edges, path+".edges")
}

func validateAcyclicGraph(nodes map[string]struct{}, edges map[string][]string, path string) error {
	incoming := make(map[string]int, len(nodes))
	for _, successors := range edges {
		for _, to := range successors {
			incoming[to]++
		}
	}
	queue := make([]string, 0, len(nodes))
	for id := range nodes {
		if incoming[id] == 0 {
			queue = append(queue, id)
		}
	}
	for i := 0; i < len(queue); i++ {
		for _, to := range edges[queue[i]] {
			incoming[to]--
			if incoming[to] == 0 {
				queue = append(queue, to)
			}
		}
	}
	if len(queue) != len(nodes) {
		return fmt.Errorf("%s: cycle detected", path)
	}
	return nil
}

func validateBudgetMeter(block *protocol.PanelBlock, path string) error {
	if block.Unit == "" {
		return fmt.Errorf("%s.unit: required", path)
	}
	if block.Complete == nil {
		return fmt.Errorf("%s.complete: required", path)
	}
	if block.Total < 0 {
		return fmt.Errorf("%s.total: expected a non-negative total", path)
	}
	if block.Limit != nil && *block.Limit <= 0 {
		return fmt.Errorf("%s.limit: expected a positive limit", path)
	}
	if len(block.MissingSources) > panelItemLimit {
		return fmt.Errorf("%s.missing_sources: exceeds %d items", path, panelItemLimit)
	}
	if _, err := panelIDs(
		block.Segments,
		path+".segments",
		func(s protocol.PanelSegment) string { return s.ID },
	); err != nil {
		return err
	}
	for i, segment := range block.Segments {
		if segment.Label == "" || segment.Value < 0 {
			return fmt.Errorf("%s.segments[%d]: requires label and a non-negative value", path, i)
		}
	}
	return nil
}

func validateActivityLog(block *protocol.PanelBlock, path string) error {
	if _, err := panelIDs(
		block.Entries,
		path+".entries",
		func(e protocol.PanelLogEntry) string { return e.ID },
	); err != nil {
		return err
	}
	for i, entry := range block.Entries {
		if entry.Action == "" {
			return fmt.Errorf("%s.entries[%d].action: required", path, i)
		}
		if entry.Status != "" &&
			!slices.Contains([]string{statusDone, statusRunning, statusAttention, statusFailed}, entry.Status) {
			return fmt.Errorf("%s.entries[%d].status: invalid", path, i)
		}
		if len(entry.Merges) > panelItemLimit {
			return fmt.Errorf("%s.entries[%d].merges: exceeds %d items", path, i, panelItemLimit)
		}
	}
	return nil
}

func validateLanes(block *protocol.PanelBlock, path string) error {
	lanes, err := panelNodeIDs(block.Lanes, path+".lanes")
	if err != nil {
		return err
	}
	if bounds := block.Range; bounds == nil || bounds.From >= bounds.To ||
		!validTimelineTimestamp(bounds.From) || !validTimelineTimestamp(bounds.To) {
		return fmt.Errorf("%s.range: requires ascending epoch millisecond bounds", path)
	}
	if len(block.Spans) > panelItemLimit {
		return fmt.Errorf("%s.spans: exceeds %d items", path, panelItemLimit)
	}
	if len(block.Marks) > panelItemLimit {
		return fmt.Errorf("%s.marks: exceeds %d items", path, panelItemLimit)
	}
	if err := validateLaneSpans(block.Spans, lanes, path); err != nil {
		return err
	}
	for i, mark := range block.Marks {
		if !hasPanelID(lanes, mark.Lane) || (mark.Label == "" && mark.Ref == "") {
			return fmt.Errorf("%s.marks[%d]: requires a known lane and label or ref", path, i)
		}
	}
	return validateLaneConnectors(block, lanes, path)
}

func validTimelineTimestamp(ms int64) bool {
	const maxDateMillis = 8_640_000_000_000_000
	return ms >= -maxDateMillis && ms <= maxDateMillis
}

func validateLaneSpans(spans []protocol.PanelSpan, lanes map[string]struct{}, path string) error {
	ids := make(map[string]bool, len(spans))
	for i := range spans {
		span := &spans[i]
		if !hasPanelID(lanes, span.Lane) || (span.To != 0 && span.To < span.From) ||
			!validTimelineTimestamp(span.From) || !validTimelineTimestamp(span.To) {
			return fmt.Errorf("%s.spans[%d]: requires a known lane and ordered epoch millisecond bounds", path, i)
		}
		if span.ID != "" {
			if ids[span.ID] {
				return fmt.Errorf("%s.spans[%d].id: duplicate %q", path, i, span.ID)
			}
			ids[span.ID] = true
		}
	}
	return nil
}

func validateLaneConnectors(block *protocol.PanelBlock, lanes map[string]struct{}, path string) error {
	if _, err := panelIDs(block.Arcs, path+".arcs", func(a protocol.PanelLaneArc) string { return a.ID }); err != nil {
		return err
	}
	for i, arc := range block.Arcs {
		if !validTimelineTimestamp(arc.At) {
			return fmt.Errorf("%s.arcs[%d].at: invalid epoch milliseconds", path, i)
		}
		if !hasPanelID(lanes, arc.FromLane) || !hasPanelID(lanes, arc.ToLane) ||
			(arc.Kind != "handoff" && arc.Kind != "return") {
			return fmt.Errorf("%s.arcs[%d]: requires known lanes and a handoff or return kind", path, i)
		}
	}
	if _, err := panelIDs(
		block.Milestones,
		path+".milestones",
		func(m protocol.PanelMilestone) string { return m.ID },
	); err != nil {
		return err
	}
	for i, mark := range block.Milestones {
		if !validTimelineTimestamp(mark.At) {
			return fmt.Errorf("%s.milestones[%d].at: invalid epoch milliseconds", path, i)
		}
		if !hasPanelID(lanes, mark.Lane) || mark.Label == "" {
			return fmt.Errorf("%s.milestones[%d]: requires a known lane and label", path, i)
		}
	}
	return nil
}

func validateBranchGraph(block *protocol.PanelBlock, path string) error {
	if block.Branch == "" {
		return fmt.Errorf("%s.branch: required", path)
	}
	if _, err := panelIDs(
		block.Commits,
		path+".commits",
		func(c protocol.PanelCommit) string { return c.ID },
	); err != nil {
		return err
	}
	for i, commit := range block.Commits {
		if commit.Title == "" || commit.Author == "" ||
			!slices.Contains([]string{"landed", "integrating", "conflict", statusFailed}, commit.Status) {
			return fmt.Errorf("%s.commits[%d]: requires title, author and valid status", path, i)
		}
	}
	return nil
}

func validateConflictMatrix(block *protocol.PanelBlock, path string) error {
	columns, err := panelNodeIDs(block.Columns, path+".columns")
	if err != nil {
		return err
	}
	if _, err := panelIDs(
		block.Files,
		path+".files",
		func(f protocol.PanelFileEdits) string { return f.Path },
	); err != nil {
		return err
	}
	for i, file := range block.Files {
		if err := validateConflictFile(file, columns, fmt.Sprintf("%s.files[%d]", path, i)); err != nil {
			return err
		}
	}
	return nil
}

func validateConflictFile(file protocol.PanelFileEdits, columns map[string]struct{}, path string) error {
	if len(file.Edits) > panelItemLimit {
		return fmt.Errorf("%s.edits: exceeds %d items", path, panelItemLimit)
	}
	if len(file.Edits) == 0 {
		return fmt.Errorf("%s.edits: at least one edit is required", path)
	}
	if file.ResolvedBy != "" && !slices.ContainsFunc(file.Edits, func(edit protocol.PanelFileEdit) bool {
		return edit.ColumnID == file.ResolvedBy
	}) {
		return fmt.Errorf("%s.resolved_by: expected a column that edited the file", path)
	}
	for i, edit := range file.Edits {
		if !hasPanelID(columns, edit.ColumnID) || edit.Lines.From < 1 || edit.Lines.To < edit.Lines.From {
			return fmt.Errorf("%s.edits[%d]: requires a known column and ordered positive line numbers", path, i)
		}
	}
	return nil
}

func validateFindings(block *protocol.PanelBlock, path string) error {
	actors, err := panelIDs(block.Actors, path+".actors", func(a protocol.PanelActor) string { return a.ID })
	if err != nil {
		return err
	}
	for i, actor := range block.Actors {
		if actor.Name == "" || actor.Done < 0 || actor.Total < actor.Done ||
			!slices.Contains([]string{statusRunning, statusDone, statusFailed}, actor.Status) {
			return fmt.Errorf("%s.actors[%d]: requires name, valid progress and status", path, i)
		}
	}
	if _, err := panelIDs(
		block.Findings,
		path+".findings",
		func(f protocol.PanelFinding) string { return f.ID },
	); err != nil {
		return err
	}
	for i, finding := range block.Findings {
		if finding.Title == "" || !hasPanelID(actors, finding.ActorID) ||
			!slices.Contains([]string{"blocker", "nit", "deferred"}, finding.Severity) ||
			!slices.Contains([]string{"open", "sent_back", "fixed", "verified"}, finding.Disposition) {
			return fmt.Errorf("%s.findings[%d]: requires title, a known actor, valid severity and disposition", path, i)
		}
	}
	return nil
}

func validateChecks(block *protocol.PanelBlock, path string) error {
	if _, err := panelIDs(
		block.Items,
		path+".items",
		func(item protocol.PanelItem) string { return item.ID },
	); err != nil {
		return err
	}
	if block.TotalDurationMS != nil && *block.TotalDurationMS < 0 {
		return fmt.Errorf("%s.total_duration_ms: expected a non-negative duration", path)
	}
	for i, item := range block.Items {
		if item.Label == "" ||
			!slices.Contains([]string{"pending", statusRunning, "passed", statusFailed, "skipped"}, item.Status) {
			return fmt.Errorf("%s.items[%d]: requires label and valid status", path, i)
		}
		if (item.StartMS != nil && *item.StartMS < 0) || (item.DurationMS != nil && *item.DurationMS < 0) {
			return fmt.Errorf("%s.items[%d]: expected a non-negative start_ms and duration_ms", path, i)
		}
	}
	return nil
}

func validateRunTransit(block *protocol.PanelBlock, path string) error {
	if block.From == nil || block.From.Code == "" {
		return fmt.Errorf("%s.from: requires a code", path)
	}
	if block.To == nil || block.To.Code == "" {
		return fmt.Errorf("%s.to: requires a code", path)
	}
	if !unitProgress(block.Progress) {
		return fmt.Errorf("%s.progress: expected a fraction from 0 to 1", path)
	}
	if !slices.Contains([]string{statusWaiting, statusRunning, statusDone, statusFailed}, block.Status) {
		return fmt.Errorf("%s.status: invalid", path)
	}
	if !validPanelLink(block.Link) {
		return fmt.Errorf("%s.link: %s", path, panelLinkRequirement)
	}
	return nil
}

const panelLinkRequirement = "expected a label and a same-origin path or HTTPS URL"

func validPanelLink(link *protocol.PanelLink) bool {
	if link == nil {
		return true
	}
	// Strip neither whitespace nor control characters: browser URL parsing normalizes them.
	if link.Label == "" || strings.ContainsAny(link.URL, "\\\t\r\n") || strings.TrimSpace(link.URL) != link.URL {
		return false
	}
	target, err := url.Parse(link.URL)
	if err != nil {
		return false
	}
	if target.Scheme == "https" && target.Hostname() != "" && target.User == nil {
		return true
	}
	return !target.IsAbs() && target.Host == "" &&
		strings.HasPrefix(link.URL, "/") && !strings.HasPrefix(link.URL, "//")
}
