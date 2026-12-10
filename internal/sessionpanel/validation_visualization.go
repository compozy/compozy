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
	validate func(*protocol.PanelBlock) error
	render   func(*protocol.PanelBlock, func(string))
}

var panelVisualizations = map[string]panelVisualization{
	"stage_track":     {validateStageTrack, renderStageTrack},
	"critical_path":   {validateCriticalPath, renderCriticalPath},
	"budget_meter":    {validateBudgetMeter, renderBudgetMeter},
	"dag":             {validateDAG, renderDAG},
	"activity_log":    {validateActivityLog, renderActivityLog},
	"lanes":           {validateLanes, renderLanes},
	"branch_graph":    {validateBranchGraph, renderBranchGraph},
	"conflict_matrix": {validateConflictMatrix, renderConflictMatrix},
	"findings":        {validateFindings, renderFindings},
	checksBlockType:   {validateChecks, renderChecks},
	"run_transit":     {validateRunTransit, renderRunTransit},
}

func validateVisualizationBlock(block *protocol.PanelBlock, path string) error {
	kind, ok := panelVisualizations[block.Type]
	if !ok {
		return nil
	}
	if block.Fallback == nil || !slices.Contains(legacyBlockTypes, block.Fallback.Type) {
		return fmt.Errorf("%s.fallback: %s requires a fallback to an existing v1 block", path, block.Type)
	}
	if err := kind.validate(block); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

// panelIDs checks the item window and supplies the IDs used to validate cross-references.
func panelIDs[T any](items []T, field string, idOf func(T) string) (map[string]struct{}, error) {
	if len(items) > panelItemLimit {
		return nil, fmt.Errorf("%s: exceeds %d items", field, panelItemLimit)
	}
	ids := make(map[string]struct{}, len(items))
	for i, item := range items {
		id := idOf(item)
		if _, exists := ids[id]; id == "" || exists {
			return nil, fmt.Errorf("%s[%d]: requires a unique id", field, i)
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

func validateStageTrack(block *protocol.PanelBlock) error {
	stages, err := panelIDs(block.Stages, "stages", func(s protocol.PanelStage) string { return s.ID })
	if err != nil {
		return err
	}
	if len(stages) == 0 {
		return fmt.Errorf("stages: at least one stage is required")
	}
	for i, stage := range block.Stages {
		if stage.Label == "" || !slices.Contains([]string{statusQueued, statusRunning, statusAttention, statusDone, statusFailed}, stage.Status) {
			return fmt.Errorf("stages[%d]: requires label and valid status", i)
		}
		if stage.Progress != nil && !unitProgress(stage.Progress) {
			return fmt.Errorf("stages[%d].progress: expected a fraction from 0 to 1", i)
		}
	}
	if _, err := panelIDs(block.Loops, "loops", func(l protocol.PanelLoop) string { return l.ID }); err != nil {
		return err
	}
	for i, loop := range block.Loops {
		if loop.Count < 1 || !hasPanelID(stages, loop.From) || !hasPanelID(stages, loop.To) {
			return fmt.Errorf("loops[%d]: requires known stages and a positive count", i)
		}
		if len(loop.Reasons) > panelItemLimit {
			return fmt.Errorf("loops[%d].reasons: exceeds %d items", i, panelItemLimit)
		}
	}
	return nil
}

func panelNodeIDs(nodes []protocol.PanelNode, field string) (map[string]struct{}, error) {
	ids, err := panelIDs(nodes, field, func(n protocol.PanelNode) string { return n.ID })
	if err != nil {
		return nil, err
	}
	for i, node := range nodes {
		if node.Title == "" {
			return nil, fmt.Errorf("%s[%d].title: required", field, i)
		}
	}
	return ids, nil
}

func validGraphStatus(status string) bool {
	return slices.Contains([]string{statusQueued, statusWaiting, statusRunning, statusAttention, statusDone, statusFailed}, status)
}

func validateCriticalPath(block *protocol.PanelBlock) error {
	lanes, err := panelNodeIDs(block.Lanes, "lanes")
	if err != nil {
		return err
	}
	spans, err := panelIDs(block.Spans, "spans", func(s protocol.PanelSpan) string { return s.ID })
	if err != nil {
		return err
	}
	edges := make(map[string][]string, len(spans))
	for i, span := range block.Spans {
		if span.Label == "" || !validGraphStatus(span.Status) || !hasPanelID(lanes, span.Lane) {
			return fmt.Errorf("spans[%d]: requires label, valid status and a known lane", i)
		}
		if span.DurationMS != nil && *span.DurationMS < 0 {
			return fmt.Errorf("spans[%d].duration_ms: expected a non-negative duration", i)
		}
		if len(span.Deps) > panelItemLimit {
			return fmt.Errorf("spans[%d].deps: exceeds %d items", i, panelItemLimit)
		}
		for _, dep := range span.Deps {
			if !hasPanelID(spans, dep) {
				return fmt.Errorf("spans[%d].deps: unknown span %q", i, dep)
			}
			edges[dep] = append(edges[dep], span.ID)
		}
	}
	return validateAcyclicGraph(spans, edges)
}

func validateDAG(block *protocol.PanelBlock) error {
	nodes, err := panelNodeIDs(block.Nodes, "nodes")
	if err != nil {
		return err
	}
	for i, node := range block.Nodes {
		if !validGraphStatus(node.Status) {
			return fmt.Errorf("nodes[%d].status: invalid", i)
		}
		if err := validatePanelLink(node.Link); err != nil {
			return fmt.Errorf("nodes[%d].link: %w", i, err)
		}
	}
	if len(block.Edges) > panelItemLimit {
		return fmt.Errorf("edges: exceeds %d items", panelItemLimit)
	}
	edges := make(map[string][]string, len(nodes))
	for i, edge := range block.Edges {
		if !hasPanelID(nodes, edge.From) || !hasPanelID(nodes, edge.To) {
			return fmt.Errorf("edges[%d]: expected known nodes", i)
		}
		edges[edge.From] = append(edges[edge.From], edge.To)
	}
	return validateAcyclicGraph(nodes, edges)
}

func validateAcyclicGraph(nodes map[string]struct{}, edges map[string][]string) error {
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
		return fmt.Errorf("dependencies: cycle detected")
	}
	return nil
}

func validateBudgetMeter(block *protocol.PanelBlock) error {
	if block.Unit == "" || block.Complete == nil || block.Total < 0 {
		return fmt.Errorf("requires unit, complete and a non-negative total")
	}
	if block.Limit != nil && *block.Limit <= 0 {
		return fmt.Errorf("limit: expected a positive limit")
	}
	if len(block.MissingSources) > panelItemLimit {
		return fmt.Errorf("missing_sources: exceeds %d items", panelItemLimit)
	}
	if _, err := panelIDs(block.Segments, "segments", func(s protocol.PanelSegment) string { return s.ID }); err != nil {
		return err
	}
	for i, segment := range block.Segments {
		if segment.Label == "" || segment.Value < 0 {
			return fmt.Errorf("segments[%d]: requires label and a non-negative value", i)
		}
	}
	return nil
}

func validateActivityLog(block *protocol.PanelBlock) error {
	if _, err := panelIDs(block.Entries, "entries", func(e protocol.PanelLogEntry) string { return e.ID }); err != nil {
		return err
	}
	for i, entry := range block.Entries {
		if entry.Action == "" {
			return fmt.Errorf("entries[%d].action: required", i)
		}
		if entry.Status != "" &&
			!slices.Contains([]string{statusDone, statusRunning, statusAttention, statusFailed}, entry.Status) {
			return fmt.Errorf("entries[%d].status: invalid", i)
		}
		if len(entry.Merges) > panelItemLimit {
			return fmt.Errorf("entries[%d].merges: exceeds %d items", i, panelItemLimit)
		}
	}
	return nil
}

func validateLanes(block *protocol.PanelBlock) error {
	lanes, err := panelNodeIDs(block.Lanes, "lanes")
	if err != nil {
		return err
	}
	if block.Range == nil || block.Range.From >= block.Range.To {
		return fmt.Errorf("range: requires ascending epoch millisecond bounds")
	}
	if len(block.Spans) > panelItemLimit || len(block.Marks) > panelItemLimit {
		return fmt.Errorf("spans or marks: exceeds %d items", panelItemLimit)
	}
	for i, span := range block.Spans {
		if !hasPanelID(lanes, span.Lane) || (span.To != 0 && span.To < span.From) {
			return fmt.Errorf("spans[%d]: requires a known lane and ordered bounds", i)
		}
	}
	for i, mark := range block.Marks {
		if !hasPanelID(lanes, mark.Lane) || (mark.Label == "" && mark.Ref == "") {
			return fmt.Errorf("marks[%d]: requires a known lane and label or ref", i)
		}
	}
	return validateLaneConnectors(block, lanes)
}

func validateLaneConnectors(block *protocol.PanelBlock, lanes map[string]struct{}) error {
	if _, err := panelIDs(block.Arcs, "arcs", func(a protocol.PanelLaneArc) string { return a.ID }); err != nil {
		return err
	}
	for i, arc := range block.Arcs {
		if !hasPanelID(lanes, arc.FromLane) || !hasPanelID(lanes, arc.ToLane) ||
			(arc.Kind != "handoff" && arc.Kind != "return") {
			return fmt.Errorf("arcs[%d]: requires known lanes and a handoff or return kind", i)
		}
	}
	if _, err := panelIDs(block.Milestones, "milestones", func(m protocol.PanelMilestone) string { return m.ID }); err != nil {
		return err
	}
	for i, mark := range block.Milestones {
		if !hasPanelID(lanes, mark.Lane) || mark.Label == "" {
			return fmt.Errorf("milestones[%d]: requires a known lane and label", i)
		}
	}
	return nil
}

func validateBranchGraph(block *protocol.PanelBlock) error {
	if block.Branch == "" {
		return fmt.Errorf("branch: required")
	}
	if _, err := panelIDs(block.Commits, "commits", func(c protocol.PanelCommit) string { return c.ID }); err != nil {
		return err
	}
	for i, commit := range block.Commits {
		if commit.Title == "" || commit.Author == "" ||
			!slices.Contains([]string{"landed", "integrating", "conflict", statusFailed}, commit.Status) {
			return fmt.Errorf("commits[%d]: requires title, author and valid status", i)
		}
	}
	return nil
}

func validateConflictMatrix(block *protocol.PanelBlock) error {
	columns, err := panelNodeIDs(block.Columns, "columns")
	if err != nil {
		return err
	}
	if _, err := panelIDs(block.Files, "files", func(f protocol.PanelFileEdits) string { return f.Path }); err != nil {
		return err
	}
	for i, file := range block.Files {
		if err := validateConflictFile(file, columns); err != nil {
			return fmt.Errorf("files[%d]: %w", i, err)
		}
	}
	return nil
}

func validateConflictFile(file protocol.PanelFileEdits, columns map[string]struct{}) error {
	if len(file.Edits) > panelItemLimit {
		return fmt.Errorf("edits: exceeds %d items", panelItemLimit)
	}
	if len(file.Edits) == 0 {
		return fmt.Errorf("edits: at least one edit is required")
	}
	if file.ResolvedBy != "" && !slices.ContainsFunc(file.Edits, func(edit protocol.PanelFileEdit) bool {
		return edit.ColumnID == file.ResolvedBy
	}) {
		return fmt.Errorf("resolved_by: expected a column that edited the file")
	}
	for i, edit := range file.Edits {
		if !hasPanelID(columns, edit.ColumnID) || edit.Lines.From < 1 || edit.Lines.To < edit.Lines.From {
			return fmt.Errorf("edits[%d]: requires a known column and ordered positive line numbers", i)
		}
	}
	return nil
}

func validateFindings(block *protocol.PanelBlock) error {
	actors, err := panelIDs(block.Actors, "actors", func(a protocol.PanelActor) string { return a.ID })
	if err != nil {
		return err
	}
	for i, actor := range block.Actors {
		if actor.Name == "" || actor.Done < 0 || actor.Total < actor.Done ||
			!slices.Contains([]string{statusRunning, statusDone, statusFailed}, actor.Status) {
			return fmt.Errorf("actors[%d]: requires name, valid progress and status", i)
		}
	}
	if _, err := panelIDs(block.Findings, "findings", func(f protocol.PanelFinding) string { return f.ID }); err != nil {
		return err
	}
	for i, finding := range block.Findings {
		if finding.Title == "" || !hasPanelID(actors, finding.ActorID) ||
			!slices.Contains([]string{"blocker", "nit", "deferred"}, finding.Severity) ||
			!slices.Contains([]string{"open", "sent_back", "fixed", "verified"}, finding.Disposition) {
			return fmt.Errorf("findings[%d]: requires title, a known actor, valid severity and disposition", i)
		}
	}
	return nil
}

func validateChecks(block *protocol.PanelBlock) error {
	if _, err := panelIDs(block.Items, "items", func(item protocol.PanelItem) string { return item.ID }); err != nil {
		return err
	}
	if block.TotalDurationMS != nil && *block.TotalDurationMS < 0 {
		return fmt.Errorf("total_duration_ms: expected a non-negative duration")
	}
	for i, item := range block.Items {
		if item.Label == "" || !slices.Contains([]string{"pending", statusRunning, "passed", statusFailed, "skipped"}, item.Status) {
			return fmt.Errorf("items[%d]: requires label and valid status", i)
		}
		if (item.StartMS != nil && *item.StartMS < 0) || (item.DurationMS != nil && *item.DurationMS < 0) {
			return fmt.Errorf("items[%d]: expected a non-negative start_ms and duration_ms", i)
		}
	}
	return nil
}

func validateRunTransit(block *protocol.PanelBlock) error {
	if block.From == nil || block.From.Code == "" || block.To == nil || block.To.Code == "" {
		return fmt.Errorf("from and to: both endpoints require a code")
	}
	if !unitProgress(block.Progress) {
		return fmt.Errorf("progress: expected a fraction from 0 to 1")
	}
	if !slices.Contains([]string{statusWaiting, statusRunning, statusDone, statusFailed}, block.Status) {
		return fmt.Errorf("status: invalid")
	}
	if err := validatePanelLink(block.Link); err != nil {
		return fmt.Errorf("link: %w", err)
	}
	return nil
}

func validatePanelLink(link *protocol.PanelLink) error {
	if link == nil {
		return nil
	}
	// Strip neither whitespace nor control characters: browser URL parsing normalizes them.
	if link.Label == "" || strings.ContainsAny(link.URL, "\\\t\r\n") || strings.TrimSpace(link.URL) != link.URL {
		return fmt.Errorf("expected a label and a same-origin path or HTTPS URL")
	}
	target, err := url.Parse(link.URL)
	if err == nil && target.Scheme == "https" && target.Hostname() != "" && target.User == nil {
		return nil
	}
	if err == nil && !target.IsAbs() && target.Host == "" &&
		strings.HasPrefix(link.URL, "/") && !strings.HasPrefix(link.URL, "//") {
		return nil
	}
	return fmt.Errorf("expected a label and a same-origin path or HTTPS URL")
}
