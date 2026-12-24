package swarm

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
	"github.com/compozy/compozy/sdk/go/panel"
)

const (
	membersTab  = "members"
	membersList = "swarm-members"
)

const (
	rosterLead = iota
	rosterNeedsYou
	rosterFailed
	rosterWorking
	rosterWaiting
	rosterStandingBy
	rosterPrevious
)

type panelRoster struct {
	statusResult
	catalog  map[string]contracts.AnnotatedSessionSummary
	usage    map[string]contracts.SessionUsage
	selected string
	worktree *contracts.WorktreesGetResult
	recent   []rosterMessage
}

func (r *panelRoster) tab() contracts.PanelTab {
	groups := []contracts.PanelRowGroup{
		{Title: r.locale.text("swarm_lead")},
		{Title: r.locale.text("swarm_needs_you")},
		{Title: r.locale.text("swarm_failed")},
		{Title: r.locale.text("swarm_working")},
		{Title: r.locale.text("swarm_waiting")},
		{Title: r.locale.text("swarm_standing_by")},
		{Title: r.locale.text("swarm_previous_members"), Collapsed: true},
	}
	helpers, nested := r.nestedHelpers()
	for _, m := range r.Members {
		if !rosterVisible(m) || nested[m.Name] {
			continue
		}
		bucket := r.group(m)
		group := &groups[bucket]
		row := r.row(m, helpers[m.Name])
		if m.Kind == roleHelper && m.AddedBy != "" && bucket != rosterPrevious {
			row.SecondaryState = strings.TrimPrefix(
				row.SecondaryState+r.locale.format("swarm_helper_of", map[string]any{paramMember: m.AddedBy}),
				" · ",
			)
		}
		for _, helper := range helpers[m.Name] {
			row.Children = append(row.Children, r.row(helper, nil))
		}
		group.Count += 1 + len(row.Children)
		group.Rows = append(group.Rows, row)
	}
	for i := rosterNeedsYou; i < rosterPrevious; i++ {
		slices.SortFunc(groups[i].Rows, func(a, b contracts.PanelRow) int { return cmp.Compare(a.Title, b.Title) })
	}
	hasLead := groups[rosterLead].Count > 0
	groups = slices.DeleteFunc(groups, func(group contracts.PanelRowGroup) bool { return group.Count == 0 })
	blocks := rosterBlocks(groups)
	if hasLead && len(groups) == 1 {
		blocks = append(blocks, panel.Empty(contracts.PanelBlock{
			Text: r.locale.text("swarm_members_empty"),
			Hint: r.locale.text("swarm_members_hint"),
		}))
	}
	if waits, ok := waitsBlock(&r.statusResult, membersTab+"-"+waitsMap); ok {
		blocks = append(blocks, waits)
	}
	if run, ok := runBlock(&r.statusResult, membersTab+"-"+runTimeline); ok {
		blocks = append(blocks, run)
	}
	return panel.Tab(membersTab, r.locale.text("swarm_members"), blocks...)
}

func rosterBlocks(groups []contracts.PanelRowGroup) []contracts.PanelBlock {
	var blocks []contracts.PanelBlock
	for i, window := range rowWindows(groups) {
		blocks = append(blocks, rosterList(window, i))
	}
	return blocks
}

// rowWindows splits the groups because one list block holds at most panelFeedLimit rows.
func rowWindows(groups []contracts.PanelRowGroup) (windows [][]contracts.PanelRowGroup) {
	var packed []contracts.PanelRowGroup
	count := 0
	for _, group := range groups {
		part := group
		part.Count, part.Rows = 0, []contracts.PanelRow{}
		packed = append(packed, part)
		for _, row := range group.Rows {
			size := 1 + len(row.Children)
			if count+size > panelFeedLimit {
				if len(packed[len(packed)-1].Rows) == 0 {
					packed = packed[:len(packed)-1]
				}
				windows = append(windows, packed)
				packed, count = []contracts.PanelRowGroup{part}, 0
			}
			window := &packed[len(packed)-1]
			window.Count += size
			window.Rows = append(window.Rows, row)
			count += size
		}
	}
	if len(packed) != 0 {
		windows = append(windows, packed)
	}
	return windows
}

func rosterList(groups []contracts.PanelRowGroup, index int) contracts.PanelBlock {
	id := membersList
	if index > 0 {
		id = fmt.Sprintf("%s-%d", id, index)
	}
	return panel.List(contracts.PanelBlock{ID: id, Role: roleTeam, Groups: groups, Roster: true})
}

func (r *panelRoster) nestedHelpers() (map[string][]memberSummary, map[string]bool) {
	members := make(map[string]memberSummary, len(r.Members))
	for _, m := range r.Members {
		members[m.Name] = m
	}
	helpers := make(map[string][]memberSummary)
	nested := make(map[string]bool)
	for _, m := range r.Members {
		if !rosterVisible(m) || m.Kind != roleHelper || len(helpers[m.AddedBy]) >= panelFeedLimit-1 {
			continue
		}
		parent := members[m.AddedBy]
		if parent.Kind == roleMember && rosterVisible(parent) && r.group(parent) == r.group(m) {
			helpers[parent.Name] = append(helpers[parent.Name], m)
			nested[m.Name] = true
		}
	}
	return helpers, nested
}

func rosterVisible(m memberSummary) bool {
	return m.State != stateAdding && m.State != stateAddFailed
}

func (r *panelRoster) retired(m memberSummary) bool {
	_, exists := r.catalog[m.SessionID]
	return m.State == stateRetired || !exists && r.State != stateFinished
}

func (r *panelRoster) group(m memberSummary) int {
	switch {
	case m.Kind == roleLead:
		return rosterLead
	case r.retired(m):
		return rosterPrevious
	case m.pending > 0 || m.Activity == "needs_operator":
		return rosterNeedsYou
	case rateLimitedMember(m):
		return rosterStandingBy
	case m.Activity == activityFailed:
		return rosterFailed
	case m.Activity == activityWorking || m.Activity == "starting":
		return rosterWorking
	case len(m.BlockedOn) > 0:
		return rosterWaiting
	default:
		return rosterStandingBy
	}
}

func rateLimitedMember(m memberSummary) bool {
	return strings.HasPrefix(m.ProviderError, providerRateLimited)
}

func (r *panelRoster) row(m memberSummary, helpers []memberSummary) contracts.PanelRow {
	row := r.teamRow(m)
	row.Detail = r.detail(m, helpers)
	r.addControls(&row, m)
	return row
}

// addControls gives a row the message field and the actions of a member that can still work.
func (r *panelRoster) addControls(row *contracts.PanelRow, m memberSummary) {
	if r.State == stateFinished || m.State != stateLive || r.retired(m) || r.catalog[m.SessionID].Archived {
		return
	}
	row.Detail = append(row.Detail, messageComposer(&r.statusResult, m.Name, nil))
	if m.Kind != roleLead {
		row.Actions = r.actions(m)
		row.Detail = append(row.Detail, r.runtimeForm(m))
	}
}

func messageLine(text string) string {
	first, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	return strings.TrimSpace(first)
}

func (r *panelRoster) secondaryState(m memberSummary) string {
	switch {
	case r.retired(m):
		return r.locale.text("swarm_retired")
	case rateLimitedMember(m):
		return r.locale.text("swarm_rate_limited")
	case len(m.BlockedOn) > 0:
		return r.locale.format("swarm_waiting_for", map[string]any{"members": strings.Join(m.BlockedOn, ", ")})
	case m.Activity == activityStopped && m.OperatorStopped:
		return r.locale.text("swarm_standing_by")
	default:
		return ""
	}
}

func (r *panelRoster) detail(m memberSummary, helpers []memberSummary) []contracts.PanelBlock {
	blocks := r.facts(m)
	if m.Name == r.selected && len(r.recent) > 0 {
		return appendRosterMessages(blocks, r.recent, r.locale)
	}
	return appendMemberMessages(blocks, m, helpers, r.locale)
}

// facts has the brief link, the working copy and the tokens of a member.
func (r *panelRoster) facts(m memberSummary) []contracts.PanelBlock {
	var spans []contracts.PanelSpan
	if m.briefSeq != 0 {
		spans = append(
			spans,
			messageTabLink(
				m.briefSeq,
				r.locale.format("swarm_brief", map[string]any{"number": fmt.Sprint(m.briefSeq)}),
			),
		)
	}
	if branch := r.branch(m); branch != "" {
		if len(spans) > 0 {
			spans = append(spans, contracts.PanelSpan{Type: panelText, Text: " · "})
		}
		spans = append(spans, contracts.PanelSpan{Type: "code", Text: branch})
	}
	if m.Name == r.selected && r.worktree != nil {
		spans = append(spans, worktreeCounts(r.worktree.Ahead, r.worktree.ChangedFiles, r.locale))
	} else if m.reportedAhead != nil && m.Uncommitted != nil {
		spans = append(spans, worktreeCounts(*m.reportedAhead, *m.Uncommitted, r.locale))
	}
	blocks := []contracts.PanelBlock{}
	if len(spans) > 0 {
		blocks = append(blocks, panel.Text(contracts.PanelBlock{Spans: spans}))
	}
	usage := r.locale.text("swarm_usage_unavailable")
	if tokens := r.usage[m.SessionID].TotalTokens; tokens != nil {
		usage = r.locale.tokens(*tokens)
	}
	return append(blocks, panel.Text(contracts.PanelBlock{Text: usage}))
}

func (r *panelRoster) branch(m memberSummary) string {
	if m.Name == r.selected && r.worktree != nil {
		return cmp.Or(r.worktree.Branch, m.branch)
	}
	return m.branch
}

func worktreeCounts(ahead, uncommitted int, locale panelLanguage) contracts.PanelSpan {
	return contracts.PanelSpan{
		Type: panelText,
		Text: locale.format("swarm_worktree_counts", map[string]any{"ahead": ahead, "uncommitted": uncommitted}),
	}
}

func appendMemberMessages(
	blocks []contracts.PanelBlock, m memberSummary, helpers []memberSummary, locale panelLanguage,
) []contracts.PanelBlock {
	var messages []rosterMessage
	for _, author := range append([]memberSummary{m}, helpers...) {
		if author.LastMessageSeq != 0 {
			messages = append(messages, rosterMessage{author.LastMessageSeq, author.Name, author.lastMessage})
		}
	}
	return appendRosterMessages(blocks, messages, locale)
}

func appendRosterMessages(
	blocks []contracts.PanelBlock,
	messages []rosterMessage,
	locale panelLanguage,
) []contracts.PanelBlock {
	if len(messages) == 0 {
		return blocks
	}
	children := make([]contracts.PanelBlock, 0, len(messages))
	for _, message := range messages {
		children = append(children, panel.Text(contracts.PanelBlock{Spans: []contracts.PanelSpan{
			messageLink(message.seq),
			{Type: panelText, Text: " " + message.author + " · " + messageLine(message.text)},
		}}))
	}
	return append(
		blocks,
		panel.Section(contracts.PanelBlock{Title: locale.text("swarm_last_messages"), Blocks: children}),
	)
}

func (r *panelRoster) loadWorktree(ctx context.Context, c call) {
	for _, m := range r.Members {
		if m.Name != r.selected || m.worktreeID == "" {
			continue
		}
		var data contracts.WorktreesGetResult
		err := c.host.Request(ctx, sdk.HostAPIMethodWorktreesGet, contracts.WorktreesGetParams{
			WorkspaceID: c.workspace, WorktreeID: m.worktreeID,
		}, &data)
		if err == nil {
			r.worktree = &data
		}
		return
	}
}

func (r *panelRoster) actions(m memberSummary) []contracts.PanelAction {
	var actions []contracts.PanelAction
	session := r.catalog[m.SessionID]
	if session.Activity == activityWorking || session.Turn != nil && session.Turn.State == turnStateRunning {
		stop := r.action(m.Name, "stop_member", r.locale.text("swarm_stop_turn"))
		stop.Confirm = &contracts.PanelConfirmation{
			Title:       r.locale.format("swarm_stop_turn_title", map[string]any{paramMember: m.Name}),
			Body:        r.locale.format("swarm_stop_turn_body", map[string]any{paramMember: m.Name}),
			ActionLabel: stop.Label,
		}
		actions = append(actions, stop)
	}
	retire := r.action(m.Name, "retire", r.locale.text("swarm_retire"))
	retire.Tone = panelToneDestructive
	retire.Confirm = &contracts.PanelConfirmation{
		Title:       r.locale.format("swarm_retire_title", map[string]any{paramMember: m.Name}),
		Body:        r.locale.format("swarm_retire_body", map[string]any{paramMember: m.Name}),
		ActionLabel: retire.Label,
	}
	return append(actions, retire)
}

func (r *panelRoster) action(name, tool, label string) contracts.PanelAction {
	action := swarmAction(&r.statusResult, tool, label)
	action.ID += "-" + name
	action.Input[fieldName] = panelJSON(name)
	return action
}

func (r *panelRoster) runtimeForm(m memberSummary) contracts.PanelBlock {
	action := r.action(m.Name, "set_runtime", r.locale.text("swarm_save_model"))
	action.Fields = []string{fieldRuntime}
	field := contracts.PanelField{
		ID:       fieldRuntime,
		Label:    r.locale.text("swarm_model"),
		Type:     "runtime",
		Required: true,
	}
	session := r.catalog[m.SessionID]
	if runtime := cmp.Or(m.Runtime, session.Runtime.Selected, effectiveSelection(session.Runtime)); runtime != nil {
		field.Default = panelJSON(contracts.SessionRuntimeSelectionPayload{
			Provider: runtime.Provider, Model: runtime.Model, ReasoningEffort: runtime.ReasoningEffort,
		})
	}
	return panel.Form(contracts.PanelBlock{
		ID: action.ID, Title: r.locale.text("swarm_change_model"), Fields: []contracts.PanelField{field},
		Submit: &contracts.PanelSubmit{Action: action},
	})
}
