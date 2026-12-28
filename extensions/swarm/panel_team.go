package swarm

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"time"

	"github.com/compozy/compozy/sdk/go/contracts"
	"github.com/compozy/compozy/sdk/go/panel"
)

// The team presentation finds a block by its role. Each role uses a v1 block type, so an older host still draws it.
const (
	roleTasks   = "tasks"
	roleTeam    = "team"
	roleTiles   = "tiles"
	roleSummary = "summary"
	roleLeft    = "left"
	roleKept    = "kept"
	roleLimits  = "limits"
	// The header has these two blocks.
	roleUsage    = "usage"
	roleDelivery = "delivery"

	overviewTokens = "overview-tokens"
)

// Status words of a row in the team presentation. internal/extensionprotocol has the contract text.
const (
	memberNeedsYou = "needs_you"
	memberFailed   = "failed"
	memberWorking  = "working"
	memberWaiting  = "waiting"
	memberIdle     = "idle"
	memberReady    = "ready"
	memberFinished = "finished"
	memberClosed   = "closed"
	// memberRestarting is not a word of the contract, so a host shows the secondary state.
	memberRestarting = "restarting"
)

// panelTextLimit is the longest text of a list. A reader gets the rest as a part.
const panelTextLimit = 8 << 10

// leftDetailShare is the part of a tree for the details of the open items together. The longest links, titles
// and actions of a result use most of a headless tree.
const leftDetailShare = 14

func (r *panelRoster) overview(
	attention swarmAttention, captures *contracts.PanelBlock, byteBudget int,
) []contracts.PanelBlock {
	blocks := panelOverview(&r.statusResult, attention)
	if r.State == stateFinished {
		blocks = append(blocks, r.resultBlocks(byteBudget)...)
	}
	var images int64
	if captures.Window != nil {
		images = captures.Window.Total
		blocks = append(blocks, *captures)
	}
	blocks = append(blocks, taskProgress(&r.statusResult))
	blocks = append(blocks, r.overviewTeam()...)
	if tiles := r.overviewTiles(images); len(tiles) > 0 {
		blocks = append(blocks, panel.MetricGrid(contracts.PanelBlock{
			ID: "overview-tiles", Role: roleTiles, Metrics: tiles,
		}))
	}
	if r.State != stateFinished && r.finalSummary == "" {
		blocks = append(blocks, limitsPanelForm(&r.statusResult))
	}
	return blocks
}

func taskProgress(r *statusResult) contracts.PanelBlock {
	block := contracts.PanelBlock{
		ID: "overview-tasks", Role: roleTasks, Title: r.locale.text("swarm_tasks"), Total: float64(r.Assignments.Total),
	}
	if r.Assignments.Total == 0 {
		block.Label = r.locale.text("swarm_preparing_assignments")
		if r.State == stateFinished {
			block.Label = r.locale.text("swarm_no_assignments")
		}
		return panel.Progress(block)
	}
	counts := r.Assignments
	block.Label = r.locale.format(
		"swarm_finished_count",
		map[string]any{"finished": counts.Finished, "total": counts.Total},
	)
	block.Segments = []contracts.PanelSegment{
		{
			ID: string(taskFinished), Value: float64(counts.Finished), Tone: panelToneSuccess,
			Label: r.locale.text("swarm_finished"),
		},
		{
			ID: string(taskOpen), Value: float64(counts.Total - counts.Finished - counts.Closed), Tone: panelToneIdle,
			Label: r.locale.text("swarm_task_open"),
		},
		{
			ID: string(taskClosed), Value: float64(counts.Closed), Tone: panelToneNeutral,
			Label: r.locale.text("swarm_task_closed"),
		},
	}
	return panel.Progress(block)
}

func (r *panelRoster) overviewTeam() []contracts.PanelBlock {
	groups := r.planGroups(func(m memberSummary) (contracts.PanelRow, bool) {
		row := r.teamRow(m)
		if m.Assignment != nil && m.Assignment.State != taskOpen && row.Status != memberRestarting {
			row.SecondaryState = r.taskWord(m.Assignment.State)
		}
		return row, true
	})
	var blocks []contracts.PanelBlock
	for i, window := range rowWindows(groups) {
		id := "overview-team"
		if i > 0 {
			id += "-" + strconv.Itoa(i)
		}
		blocks = append(blocks, panel.List(contracts.PanelBlock{ID: id, Role: roleTeam, Groups: window}))
	}
	return blocks
}

// planGroups lists the lead, the groups in the order of the plan, and the members without a group.
// A member without a row of its own is in the row of another member.
func (r *panelRoster) planGroups(row func(memberSummary) (contracts.PanelRow, bool)) []contracts.PanelRowGroup {
	groups := []contracts.PanelRowGroup{teamGroup(roleLead, r.locale.text("swarm_lead"))}
	for _, g := range r.Groups {
		groups = append(groups, plannedGroup(g))
	}
	groups = append(groups, teamGroup("", r.locale.text("swarm_ungrouped")))
	last := len(groups) - 1
	for _, m := range r.Members {
		if !rosterVisible(m) {
			continue
		}
		index := slices.IndexFunc(r.Groups, func(g group) bool { return g.Name == m.Group }) + 1
		switch {
		case m.Kind == roleLead:
			index = 0
		case index == 0:
			index = last
		}
		if entry, own := row(m); own {
			groups[index].Rows = append(groups[index].Rows, entry)
			groups[index].Count += 1 + len(entry.Children)
		}
	}
	groups = slices.DeleteFunc(groups, func(g contracts.PanelRowGroup) bool { return len(g.Rows) == 0 && g.ID == "" })
	for i := range groups {
		groups[i].Collapsed = i > 0 && r.Assignments.Total >= assignmentFoldThreshold
	}
	return groups
}

func teamGroup(id, title string) contracts.PanelRowGroup {
	return contracts.PanelRowGroup{ID: id, Title: title, Rows: []contracts.PanelRow{}}
}

func plannedGroup(g group) contracts.PanelRowGroup {
	row := teamGroup(g.Name, g.Title)
	row.Kind = g.Kind
	return row
}

func (r *panelRoster) taskWord(state taskStatus) string {
	if state == taskClosed {
		return r.locale.text("swarm_task_closed")
	}
	return r.locale.text("swarm_finished")
}

// teamRow holds the facts of a member that Overview and Members share.
func (r *panelRoster) teamRow(m memberSummary) contracts.PanelRow {
	row := contracts.PanelRow{
		ID: m.Name, Title: m.Name, SessionID: m.SessionID, SecondaryState: r.secondaryState(m),
		Status: r.memberStatus(m), Group: m.Group, Since: m.LastTurnAt, Headline: messageLine(m.lastMessage),
		Tokens: r.memberTokens(&m), Part: panelPartRef(partKindMember, r.SwarmID, m.Name),
	}
	if m.Assignment != nil {
		row.Subtitle = m.Assignment.Title
		row.Headline = firstNonempty(m.Assignment.Headline, row.Headline)
	}
	if m.Kind == roleHelper {
		row.Parent = m.AddedBy
	}
	if runtime := cmp.Or(m.Runtime, effectiveSelection(r.catalog[m.SessionID].Runtime)); runtime != nil {
		row.Model = runtime.Model
	}
	switch row.Status {
	case memberWaiting:
		row.Since, row.WaitingFor = m.blockedAt, m.BlockedOn
	case memberFinished, memberClosed:
		if m.retiredAt != nil {
			row.Since, row.Code = *m.retiredAt, laneLeft
		}
	case memberFailed:
		row.Cause = panelCause(&m)
	}
	return row
}

// panelCause tells the reader why a member stopped.
func panelCause(m *memberSummary) *contracts.PanelCause {
	if m.Cause == nil {
		return &contracts.PanelCause{Code: causeUnknown, Detail: m.causeDetail}
	}
	cause := &contracts.PanelCause{Code: m.Cause.Code, Detail: m.causeDetail}
	if m.Cause.Until != nil {
		cause.Until = m.Cause.Until.Format(time.RFC3339)
	}
	return cause
}

// seenAfterEnd reports an ended member whose alert the operator already closed.
func (m *memberSummary) seenAfterEnd() bool {
	return m.attentionSeen && (m.Activity == activityFailed || m.Activity == activityStopped)
}

func (r *panelRoster) restarting(m memberSummary) bool {
	return m.Restarting && m.State == stateLive && r.State != stateFinished
}

func (r *panelRoster) memberStatus(m memberSummary) string {
	reported := m.Assignment != nil && m.Assignment.State == taskFinished
	switch {
	case r.restarting(m):
		return memberRestarting
	case r.State == stateFinished || r.retired(m):
		if reported || m.Kind == roleLead && r.State == stateFinished {
			return memberFinished
		}
		return memberClosed
	case m.attentionAcknowledged:
		return memberWaiting
	case m.seenAfterEnd():
		return memberIdle
	case m.pending > 0 || m.Activity == "needs_operator":
		return memberNeedsYou
	case m.Activity == activityFailed, rateLimitedMember(m),
		m.Activity == activityStopped && (m.OperatorStopped || !reported && m.Cause.stoppedByCaller()):
		return memberFailed
	case m.Activity == activityWorking, m.Activity == stateStarting:
		return memberWorking
	case len(m.BlockedOn) > 0:
		return memberWaiting
	case reported:
		return memberFinished
	case m.LastTurnAt == "":
		return memberReady
	default:
		return memberIdle
	}
}

// overviewTiles has a metric only for a value that exists. A token limit shows before the first token report.
func (r *panelRoster) overviewTiles(images int64) []contracts.PanelMetric {
	var tiles []contracts.PanelMetric
	waiting := 0
	for i := range r.Members {
		if m := &r.Members[i]; m.Kind != roleLead && rosterVisible(*m) && r.memberStatus(*m) == memberWaiting {
			waiting++
		}
	}
	if waiting > 0 {
		tile := panelMetric(r.locale.text("swarm_time_waiting"), waiting)
		tile.ID = "waiting"
		tiles = append(tiles, tile)
	}
	if work := r.run.Split.Work; work > 0 {
		tile := panelMetric(r.locale.text("swarm_work_time"), work)
		tile.ID, tile.Hint = "work_time", durationText(work)
		tiles = append(tiles, tile)
	}
	if r.Usage.TotalTokens > 0 || r.Limits.SpendTokens != nil {
		tile := panelMetric(r.locale.text("swarm_tokens_label"), r.Usage.TotalTokens)
		tile.ID = "tokens"
		tiles = append(tiles, tile)
	}
	if images > 0 {
		tile := panelMetric(r.locale.text("swarm_images"), images)
		tile.ID = "images"
		tiles = append(tiles, tile)
	}
	return tiles
}

// overviewBlocks reads the images, and the tokens of each member when the run has ended.
func (r *panelRoster) overviewBlocks(
	ctx context.Context, db *swarmStore, in *panelReadInput, attention swarmAttention, byteBudget int,
) ([]contracts.PanelBlock, error) {
	captures, err := panelCaptures(ctx, db, r.SwarmID, in.selection.progressWindow, r.locale)
	if err != nil {
		return nil, err
	}
	blocks := r.overview(attention, &captures, byteBudget)
	if r.State != stateFinished {
		return blocks, nil
	}
	tokens, ok, err := r.tokensBlock(ctx, db, activityBudgetsOf(byteBudget).tokens)
	if err != nil {
		return nil, err
	}
	if ok {
		// Activity shows the same list with its own ID.
		tokens.ID = overviewTokens
		blocks = append(blocks, tokens)
	}
	return blocks, nil
}

func (r *statusResult) resultBlocks(byteBudget int) []contracts.PanelBlock {
	var blocks []contracts.PanelBlock
	if r.Result != nil && len(r.Result.Left) > 0 {
		blocks = append(blocks, leftBlock(r, byteBudget/leftDetailShare/len(r.Result.Left)))
	}
	if r.finalSummary != "" {
		summary := contracts.PanelBlock{
			ID: "result-summary", Role: roleSummary, Title: r.locale.text("swarm_full_summary"),
			Text: encodedPrefix(r.finalSummary, panelTextLimit),
		}
		if len(summary.Text) < len(r.finalSummary) {
			summary.Truncated, summary.Part = true, panelPartRef(partKindText, r.SwarmID, partSourceSummary)
		}
		blocks = append(blocks, panel.Text(summary))
	}
	if len(r.KeptWorktrees) > 0 {
		blocks = append(blocks, keptBlock(r))
	}
	return blocks
}

// leftBlock cuts each detail to detailLimit bytes of encoded JSON. The part has the full detail.
func leftBlock(r *statusResult, detailLimit int) contracts.PanelBlock {
	rows := make([]contracts.PanelRow, 0, len(r.Result.Left))
	for _, item := range r.Result.Left {
		label := "swarm_mark_handled"
		if item.Handled {
			label = "swarm_mark_open"
		}
		id := strconv.Itoa(item.ID)
		mark := swarmAction(r, "mark_handled", r.locale.text(label))
		mark.ID += "-" + id
		mark.Input[fieldItem], mark.Input["handled"] = panelJSON(item.ID), panelJSON(!item.Handled)
		row := contracts.PanelRow{
			ID: "left-" + id, Title: item.Title, Subtitle: encodedPrefix(item.Detail, detailLimit),
			Handled: item.Handled, Actions: []contracts.PanelAction{mark},
		}
		if len(row.Subtitle) < len(item.Detail) {
			row.Part = panelPartRef(partKindText, r.SwarmID, partSourceLeft, id)
		}
		rows = append(rows, row)
	}
	return panel.List(contracts.PanelBlock{ID: "result-left", Role: roleLeft, Groups: []contracts.PanelRowGroup{{
		Title: r.locale.text("swarm_left"), Count: len(rows), Rows: rows,
	}}})
}

func keptBlock(r *statusResult) contracts.PanelBlock {
	rows := make([]contracts.PanelRow, 0, len(r.KeptWorktrees))
	for _, kept := range r.KeptWorktrees {
		rows = append(rows, contracts.PanelRow{
			ID: "kept-" + kept.Name, Title: kept.Name, Subtitle: r.locale.text(keptReasonText(kept.Reason)),
			Headline: kept.Path,
		})
	}
	return panel.List(contracts.PanelBlock{ID: "result-kept", Role: roleKept, Groups: []contracts.PanelRowGroup{{
		Title: r.locale.text("swarm_kept"), Count: len(rows), Rows: rows,
	}}})
}

func keptReasonText(reason string) string {
	switch reason {
	case worktreeUnmerged:
		return "swarm_kept_unmerged"
	case worktreeDirty:
		return "swarm_kept_dirty"
	case worktreeUnpushed:
		return "swarm_kept_unpushed"
	case worktreeActive, worktreeBound:
		return "swarm_kept_in_use"
	default:
		return "swarm_kept_unchecked"
	}
}
