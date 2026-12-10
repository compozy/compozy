package speccycle

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/compozy/compozy/sdk/go/contracts"
	"github.com/compozy/compozy/sdk/go/panel"
)

const integrationHistoryLabel = "Integration history"

const (
	repairStage = "repair"
	repairLabel = "Repair"
)

func (m *panelModel) integration() (string, []contracts.PanelBlock) {
	source := m.source
	if source.Run.Branch == "" {
		return "The integration branch will appear when the conductor starts combining parts.",
			[]contracts.PanelBlock{panel.Empty(contracts.PanelBlock{Title: "Integration hasn’t started"})}
	}
	var commits []contracts.PanelCommit
	var rows []contracts.PanelRow
	for _, commit := range source.Git.Landed {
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
		rows = append(rows, contracts.PanelRow{ID: commit.SHA, Title: title, Subtitle: "Landed"})
	}
	for _, part := range m.parts {
		status := part.run.State
		if status != integrating || part.landed != nil {
			continue
		}
		if len(source.Git.Conflicts) > 0 {
			status = "conflict"
		}
		commits = append(commits, contracts.PanelCommit{
			ID: part.ID, Title: part.Title, Author: conductorLabel, Status: status, SourceSHA: part.run.Source,
		})
		rows = append(rows, contracts.PanelRow{ID: part.ID, Title: part.Title, Subtitle: "Combining"})
	}
	if len(commits) > 200 {
		commits, rows = commits[len(commits)-200:], rows[len(rows)-200:]
	}
	story := "See which parts landed on the integration branch and in what order."
	blocks := []contracts.PanelBlock{
		panel.BranchGraph(contracts.PanelBlock{
			Title: integrationHistoryLabel, Branch: source.Run.Branch, Head: source.Git.Head, Commits: commits,
		}, listBlock(integrationHistoryLabel, rows)),
	}
	if len(source.Git.Conflicts) > 0 {
		story = "The conductor is combining changes that touch the same files."
		info := details(textBlock(strings.Join(source.Git.Conflicts, ", ")))
		blocks = append(
			blocks,
			panel.Section(
				contracts.PanelBlock{
					Title:    conductorNoticeTitle,
					Subtitle: "Resolving file overlaps",
					Blocks:   []contracts.PanelBlock{info},
				},
			),
		)
	}
	if matrix, ok := m.conflictMatrix(); ok {
		blocks = append(blocks, matrix)
	}
	return story, blocks
}

func (m *panelModel) conflictMatrix() (contracts.PanelBlock, bool) {
	var columns []contracts.PanelNode
	for _, part := range m.parts {
		columns = append(columns, contracts.PanelNode{ID: part.ID, Title: part.Title, Status: part.status})
	}
	var files []contracts.PanelFileEdits
	for _, row := range m.source.Run.Overlaps {
		if !slices.ContainsFunc(columns, func(col contracts.PanelNode) bool { return col.ID == row.Part }) {
			continue
		}
		i := slices.IndexFunc(files, func(file contracts.PanelFileEdits) bool { return file.Path == row.Path })
		if i < 0 {
			files = append(files, contracts.PanelFileEdits{Path: row.Path})
			i = len(files) - 1
		}
		files[i].Edits = append(files[i].Edits, contracts.PanelFileEdit{
			ColumnID: row.Part, Lines: contracts.PanelRange{From: row.First, To: row.Last},
		})
		if row.State == "resolved" {
			files[i].ResolvedBy = row.Part
		}
	}
	if len(files) == 0 {
		return contracts.PanelBlock{}, false
	}
	var rows []contracts.PanelRow
	for _, file := range files {
		rows = append(
			rows,
			contracts.PanelRow{
				ID:     file.Path,
				Title:  filepath.Base(file.Path),
				Detail: []contracts.PanelBlock{details(textBlock(file.Path))},
			},
		)
	}
	return panel.ConflictMatrix(contracts.PanelBlock{Title: "Overlapping changes", Columns: columns, Files: files},
		listBlock("Overlapping changes", rows)), true
}

func (m *panelModel) review() (string, []contracts.PanelBlock) {
	if len(m.source.Run.Reviewers) == 0 {
		return "Review starts after the parts are combined.",
			[]contracts.PanelBlock{panel.Empty(contracts.PanelBlock{Title: "Review hasn’t started"})}
	}
	var actors []contracts.PanelActor
	var findings []contracts.PanelFinding
	var rows []contracts.PanelRow
	activeRepair := false
	openBlockers := false
	for i, reviewer := range m.source.Run.Reviewers {
		session := m.source.Sessions[reviewer.Session]
		actor := contracts.PanelActor{ID: reviewer.Session, Name: fmt.Sprintf("Reviewer %d", i+1), Status: running}
		switch reviewer.State {
		case failed:
			actor.Status = failed
		case "complete":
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
				ID: finding.ID, Title: finding.Title, Subtitle: strings.ReplaceAll(finding.Disposition, "_", " "),
			})
		}
		actors = append(actors, actor)
	}
	blocks := []contracts.PanelBlock{m.reviewTrack(actors, activeRepair, openBlockers)}
	story := "See what reviewers checked and where they found the same issue."
	if openBlockers {
		story = "The conductor is handling the findings that need a fix."
		blocks = append(blocks, panel.Section(contracts.PanelBlock{
			Title: conductorNoticeTitle, Subtitle: "Review found work to fix",
		}))
	}
	rich := panel.Findings(
		contracts.PanelBlock{Title: "Findings", Actors: actors, Findings: findings},
		listBlock("Findings", rows),
	)
	if len(findings) == 0 && !slices.ContainsFunc(m.source.Run.Reviewers, func(r reviewerRun) bool {
		return m.source.ReviewerHasFile[r.Session]
	}) {
		rich.Summary = "Findings will appear when the reviewers record them."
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
	repairStatus := queued
	if activeRepair {
		repairStatus = running
	} else if len(reasons) > 0 && !openBlockers {
		repairStatus = done
	}
	var loops []contracts.PanelLoop
	if len(reasons) > 0 {
		loops = []contracts.PanelLoop{
			{
				ID:      "review-repair",
				From:    reviewTab,
				To:      repairStage,
				Count:   len(reasons),
				Label:   "Fixes",
				Reasons: reasons,
			},
		}
	}
	progress := contracts.PanelBlock{Title: "Review and repair", Stages: []contracts.PanelStage{
		{ID: reviewTab, Label: reviewLabel, Status: reviewStatus},
		{ID: repairStage, Label: repairLabel, Status: repairStatus},
	}, Loops: loops}
	return panel.StageTrack(progress, listBlock("Review and repair", []contracts.PanelRow{
		{ID: reviewTab, Title: reviewLabel, Subtitle: statusLabel(reviewStatus)},
		{ID: repairStage, Title: repairLabel, Subtitle: statusLabel(repairStatus)},
	}))
}
