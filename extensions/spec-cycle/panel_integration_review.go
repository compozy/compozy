package speccycle

import (
	"cmp"
	"path/filepath"
	"slices"

	"github.com/compozy/compozy/sdk/go/contracts"
	"github.com/compozy/compozy/sdk/go/panel"
)

const integrationHistoryLabel = "Integration history"

const (
	repairStage = "repair"
)

func (m *panelModel) integration() (string, []contracts.PanelBlock) {
	source := m.source
	if source.Run.Branch == "" {
		return m.locale.text("spec_cycle_integration_branch_later"),
			[]contracts.PanelBlock{
				panel.Empty(contracts.PanelBlock{Title: m.locale.text("spec_cycle_integration_empty")}),
			}
	}
	var commits []contracts.PanelCommit
	var rows []contracts.PanelRow
	for _, part := range m.parts {
		status := part.run.State
		if status != integrating {
			continue
		}
		if len(source.Git.Conflicts) > 0 {
			status = "conflict"
		}
		commits = append(commits, contracts.PanelCommit{
			ID:        part.ID,
			Title:     part.Title,
			Author:    m.locale.text("spec_cycle_conductor_label"),
			Status:    status,
			SourceSHA: part.run.Source,
		})
		rows = append(
			rows,
			contracts.PanelRow{ID: part.ID, Title: part.Title, Subtitle: m.locale.text("spec_cycle_combining")},
		)
	}
	for _, commit := range slices.Backward(source.Git.Landed) {
		if len(commits) == 200 {
			break
		}
		run := source.Run.Parts[commit.ID]
		title := commit.Title
		for _, part := range m.parts {
			if part.ID == commit.ID {
				title = part.Title
				break
			}
		}
		commits = append(commits, contracts.PanelCommit{
			ID:        commit.SHA,
			Title:     title,
			Author:    commit.Author,
			Status:    "landed",
			SHA:       commit.SHA,
			SourceSHA: run.Source,
			At:        new(commit.At.UnixMilli()),
			Trailer:   specSliceTrailer + filepath.Base(source.Attachment.SpecDir) + "/" + commit.ID,
		})
		rows = append(
			rows,
			contracts.PanelRow{ID: commit.SHA, Title: title, Subtitle: m.locale.text("spec_cycle_landed")},
		)
	}
	story := m.locale.text("spec_cycle_landed_sequence")
	var blocks []contracts.PanelBlock
	if m.hasOpenOverlap() {
		story = m.locale.text("spec_cycle_combining_files")
		blocks = append(blocks, m.noticeFor(integrationTab)...)
	}
	if matrix, ok := m.conflictMatrix(); ok {
		blocks = append(blocks, matrix)
	}
	blocks = append(blocks, panel.BranchGraph(contracts.PanelBlock{
		Title:    m.locale.text("spec_cycle_landed_changes"),
		Subtitle: m.locale.text("spec_cycle_landed_help"),
		Branch:   source.Run.Branch,
		Head:     source.Git.Head,
		Commits:  commits,
	}, listBlock(m.locale.text("spec_cycle_integration_history_label"), rows)))
	return story, blocks
}

func (m *panelModel) conflictMatrix() (contracts.PanelBlock, bool) {
	// Only the parts that edit an overlapping file get a column, so the matrix fits a narrow panel.
	var columns []contracts.PanelNode
	columnIDs := make(map[string]bool)
	for _, part := range m.parts {
		if slices.ContainsFunc(m.source.Run.Overlaps, func(row overlap) bool { return row.Part == part.ID }) {
			columns = append(columns, contracts.PanelNode{ID: part.ID, Title: part.Title, Status: part.status})
			columnIDs[part.ID] = true
		}
	}
	var files []contracts.PanelFileEdits
	for _, row := range m.source.Run.Overlaps {
		if !columnIDs[row.Part] {
			columns = append(
				columns,
				contracts.PanelNode{
					ID:    row.Part,
					Title: m.locale.format("spec_cycle_part_number", map[string]any{paramPart: row.Part}),
				},
			)
			columnIDs[row.Part] = true
		}
		i := slices.IndexFunc(files, func(file contracts.PanelFileEdits) bool { return file.Path == row.Path })
		if i < 0 {
			files = append(files, contracts.PanelFileEdits{Path: row.Path})
			i = len(files) - 1
		}
		files[i].Edits = append(files[i].Edits, contracts.PanelFileEdit{
			ColumnID: row.Part, Lines: contracts.PanelRange{From: row.First, To: row.Last},
		})
		if row.State == overlapOpen {
			files[i].Recorded = true
		}
	}
	if len(files) == 0 {
		return contracts.PanelBlock{}, false
	}
	for i := range files {
		if !files[i].Recorded {
			files[i].ResolvedBy = overlapResolver(files[i].Edits)
		}
	}
	var rows []contracts.PanelRow
	for _, file := range files {
		row := contracts.PanelRow{
			ID: file.Path, Title: filepath.Base(file.Path),
			Detail: []contracts.PanelBlock{m.locale.details(textBlock(file.Path))},
		}
		if file.Recorded {
			row.Subtitle = m.locale.text("spec_cycle_overlap_open")
		}
		rows = append(rows, row)
	}
	matrix := contracts.PanelBlock{
		Title:    m.locale.text("spec_cycle_overlap_files"),
		Subtitle: m.locale.text("spec_cycle_overlap_help"),
		Columns:  columns,
		Files:    files,
	}
	return panel.ConflictMatrix(matrix,
		listBlock(m.locale.text("spec_cycle_overlap_changes"), rows)), true
}

func (m *panelModel) review() (string, []contracts.PanelBlock) {
	if len(m.source.Run.Reviewers) == 0 {
		return m.locale.text("spec_cycle_review_after_combining"),
			[]contracts.PanelBlock{panel.Empty(contracts.PanelBlock{Title: m.locale.text("spec_cycle_review_empty")})}
	}
	var actors []contracts.PanelActor
	var findings []contracts.PanelFinding
	var rows []contracts.PanelRow
	activeRepair := false
	openBlockers := false
	for i, reviewer := range m.source.Run.Reviewers {
		session := m.source.Sessions[reviewer.Session]
		actor := contracts.PanelActor{
			ID:     reviewer.Session,
			Name:   m.locale.format("spec_cycle_reviewer_number", map[string]any{paramNumber: i + 1}),
			Status: running,
		}
		switch reviewer.State {
		case failed:
			actor.Status = failed
		case reviewerComplete:
			actor.Status = done
		}
		if session.Available {
			actor.SessionID = session.ID
		}
		for _, item := range m.source.Findings {
			finding := item.value
			if finding.ActorID != actor.ID {
				continue
			}
			actor.Total++
			if finding.Disposition == findingVerified || finding.Disposition == findingFixed {
				actor.Done++
			}
			activeRepair = activeRepair || finding.Disposition == findingSentBack
			openBlockers = openBlockers || isOpenBlocker(finding)
			findings = append(findings, finding)
			rows = append(rows, contracts.PanelRow{
				ID: finding.ID, Title: finding.Title, Subtitle: m.locale.findingLabel(finding.Disposition),
			})
		}
		actors = append(actors, actor)
	}
	blocks := []contracts.PanelBlock{m.reviewTrack(actors, activeRepair, openBlockers || m.source.FindingsIncomplete)}
	story := m.locale.text("spec_cycle_checking_issues")
	if m.source.FindingsIncomplete {
		story = m.locale.text("spec_cycle_findings_incomplete")
	} else if !slices.ContainsFunc(actors, func(a contracts.PanelActor) bool { return a.Status != done }) {
		story = m.locale.text("spec_cycle_no_blockers")
	}
	if openBlockers {
		story = m.locale.text("spec_cycle_resolving_findings")
		blocks = append(blocks, m.noticeFor(reviewTab)...)
	}
	rich := panel.Findings(
		contracts.PanelBlock{
			Title:    m.locale.text("spec_cycle_reviewers_findings"),
			Subtitle: m.locale.text("spec_cycle_findings_help"),
			Actors:   actors,
			Findings: findings,
		},
		listBlock(m.locale.text("spec_cycle_findings"), rows),
	)
	if len(findings) == 0 && !slices.ContainsFunc(m.source.Run.Reviewers, func(r reviewerRun) bool {
		return m.source.ReviewerHasFile[r.Session]
	}) {
		rich.Summary = m.locale.text("spec_cycle_findings_empty")
	}
	return story, append(blocks, rich)
}

func (m *panelModel) reviewTrack(actors []contracts.PanelActor, activeRepair, openBlockers bool) contracts.PanelBlock {
	var reasons []string
	for _, repair := range m.source.Run.Repairs {
		if repair.From == reviewTab {
			reasons = append(reasons, repair.Reason)
		}
	}
	reviewStatus := done
	if slices.ContainsFunc(actors, func(a contracts.PanelActor) bool { return a.Status != done }) {
		reviewStatus = running
	}
	repairStatus, repairMeta := queued, ""
	switch {
	case activeRepair:
		repairStatus = running
	case len(reasons) > 0 && !openBlockers:
		repairStatus = done
	case reviewStatus == done && !openBlockers:
		repairMeta = m.locale.statusLabel(checkSkipped)
	}
	var loops []contracts.PanelLoop
	if len(reasons) > 0 {
		loops = []contracts.PanelLoop{
			{
				ID:      "review-repair",
				From:    reviewTab,
				To:      repairStage,
				Count:   len(reasons),
				Label:   m.locale.text("spec_cycle_fixes"),
				Reasons: reasons,
			},
		}
	}
	progress := contracts.PanelBlock{
		Title:    m.locale.text("spec_cycle_review_cycle"),
		Subtitle: m.locale.text("spec_cycle_review_cycle_help"),
		Stages: []contracts.PanelStage{
			{ID: reviewTab, Label: m.locale.text("spec_cycle_review_label"), Status: reviewStatus},
			{ID: repairStage, Label: m.locale.text("spec_cycle_repair_label"), Status: repairStatus, Meta: repairMeta},
		},
		Loops: loops,
	}
	return panel.StageTrack(progress, listBlock(m.locale.text("spec_cycle_review_repair"), []contracts.PanelRow{
		{ID: reviewTab, Title: m.locale.text("spec_cycle_review_label"), Subtitle: m.locale.statusLabel(reviewStatus)},
		{
			ID:       repairStage,
			Title:    m.locale.text("spec_cycle_repair_label"),
			Subtitle: cmp.Or(repairMeta, m.locale.statusLabel(repairStatus)),
		},
	}))
}

// overlapResolver returns the last part whose edit overlaps an edit of another
// part. An edit outside every overlap cannot settle the conflict. Without an
// overlap, the last recorded part stays the resolver.
func overlapResolver(edits []contracts.PanelFileEdit) string {
	for _, edit := range slices.Backward(edits) {
		if slices.ContainsFunc(edits, func(other contracts.PanelFileEdit) bool {
			return other.ColumnID != edit.ColumnID &&
				other.Lines.From <= edit.Lines.To && edit.Lines.From <= other.Lines.To
		}) {
			return edit.ColumnID
		}
	}
	if len(edits) == 0 {
		return ""
	}
	return edits[len(edits)-1].ColumnID
}
