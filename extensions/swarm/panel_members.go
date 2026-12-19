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
		{Title: r.locale.Text("Lead", "Líder")},
		{Title: r.locale.Text("Needs you", "Requer sua atenção")},
		{Title: r.locale.Text("Failed", "Falha")},
		{Title: r.locale.Text("Working", "Em atividade")},
		{Title: r.locale.Text("Waiting", "Aguardando")},
		{Title: r.locale.Text("Standing by", "Em espera")},
		{Title: r.locale.Text("Previous members", "Membros anteriores"), Collapsed: true},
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
				row.SecondaryState+r.locale.Text(" · helper of ", " · ajudante de ")+m.AddedBy,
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
			Text: r.locale.Text(
				"No members yet",
				"Nenhum membro ainda",
			),
			Hint: r.locale.Text(
				"The lead will add members as soon as it divides the objective.",
				"O líder adicionará membros assim que dividir o objetivo.",
			),
		}))
	}
	return panel.Tab(membersTab, r.locale.Text("Members", "Membros"), blocks...)
}

func rosterBlocks(groups []contracts.PanelRowGroup) []contracts.PanelBlock {
	var blocks []contracts.PanelBlock
	var packed []contracts.PanelRowGroup
	count := 0
	for _, group := range groups {
		for _, row := range group.Rows {
			size := 1 + len(row.Children)
			if count+size > panelFeedLimit {
				blocks = append(blocks, rosterList(packed, len(blocks)))
				packed, count = nil, 0
			}
			if len(packed) == 0 || packed[len(packed)-1].Title != group.Title {
				packed = append(packed, contracts.PanelRowGroup{Title: group.Title, Collapsed: group.Collapsed})
			}
			window := &packed[len(packed)-1]
			window.Count += size
			window.Rows = append(window.Rows, row)
			count += size
		}
	}
	if len(packed) != 0 {
		blocks = append(blocks, rosterList(packed, len(blocks)))
	}
	return blocks
}

func rosterList(groups []contracts.PanelRowGroup, index int) contracts.PanelBlock {
	id := membersList
	if index > 0 {
		id = fmt.Sprintf("%s-%d", id, index)
	}
	return panel.List(contracts.PanelBlock{ID: id, Groups: groups, Roster: true})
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
	return strings.HasPrefix(m.providerError, "provider_rate_limited")
}

func (r *panelRoster) row(m memberSummary, helpers []memberSummary) contracts.PanelRow {
	row := contracts.PanelRow{
		ID: m.Name, Title: m.Name, SessionID: m.SessionID, SecondaryState: r.secondaryState(m),
	}
	if m.Assignment != nil {
		row.Subtitle = m.Assignment.Title
	}
	if m.lastMessage != "" {
		row.Subtitle = strings.Join(slices.DeleteFunc([]string{row.Subtitle, messageLine(m.lastMessage)},
			func(s string) bool { return s == "" }), " · ")
	}
	row.Detail = r.detail(m, helpers)
	session := r.catalog[m.SessionID]
	if r.State != stateFinished && m.State == stateLive && !r.retired(m) && !session.Archived {
		row.Detail = append(row.Detail, messageComposer(r.statusResult, m.Name, nil))
		if m.Kind != roleLead {
			row.Actions = r.actions(m)
			row.Detail = append(row.Detail, r.runtimeForm(m))
		}
	}
	return row
}

func messageLine(text string) string {
	first, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	return strings.TrimSpace(first)
}

func (r *panelRoster) secondaryState(m memberSummary) string {
	switch {
	case r.retired(m):
		return r.locale.Text("Retired", "Removido")
	case rateLimitedMember(m):
		return r.locale.Text("Rate limited", "Limite de solicitações atingido")
	case len(m.BlockedOn) > 0:
		return r.locale.Text("Waiting on ", "Aguardando ") + strings.Join(m.BlockedOn, ", ")
	case m.Activity == activityStopped && m.OperatorStopped:
		return r.locale.Text("Standing by", "Em espera")
	default:
		return ""
	}
}

func (r *panelRoster) detail(m memberSummary, helpers []memberSummary) []contracts.PanelBlock {
	var spans []contracts.PanelSpan
	if m.briefSeq != 0 {
		spans = append(spans, messageTabLink(m.briefSeq, fmt.Sprintf("Brief #%d", m.briefSeq)))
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
	usage := r.locale.Text("Usage unavailable", "Uso indisponível")
	if tokens := r.usage[m.SessionID].TotalTokens; tokens != nil {
		usage = panel.FormatCount(string(r.locale), *tokens) + " tokens"
	}
	blocks = append(blocks, panel.Text(contracts.PanelBlock{Text: usage}))
	if m.Name == r.selected && len(r.recent) > 0 {
		return appendRosterMessages(blocks, r.recent, r.locale)
	}
	return appendMemberMessages(blocks, m, helpers, r.locale)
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
		Text: fmt.Sprintf(
			locale.Text(" · %d ahead · %d uncommitted", " · %d à frente · %d sem commit"),
			ahead,
			uncommitted,
		),
	}
}

func appendMemberMessages(
	blocks []contracts.PanelBlock, m memberSummary, helpers []memberSummary, locale panelLanguage,
) []contracts.PanelBlock {
	var messages []rosterMessage
	for _, author := range append([]memberSummary{m}, helpers...) {
		if author.lastMessageSeq != 0 {
			messages = append(messages, rosterMessage{author.lastMessageSeq, author.Name, author.lastMessage})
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
		panel.Section(contracts.PanelBlock{Title: locale.Text("Last messages", "Últimas mensagens"), Blocks: children}),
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
		stop := r.action(m.Name, "stop_member", r.locale.Text("Stop turn", "Interromper turno"))
		stop.Confirm = &contracts.PanelConfirmation{
			Title: fmt.Sprintf(r.locale.Text("Stop %s's turn?", "Interromper o turno de %s?"), m.Name),
			Body: m.Name + r.locale.Text(
				" stops what it is doing and stands by. It stays in the swarm.",
				" para e fica em espera. O membro continua no swarm.",
			),
			ActionLabel: stop.Label,
		}
		actions = append(actions, stop)
	}
	retire := r.action(m.Name, "retire", r.locale.Text("Retire", "Remover"))
	retire.Tone = panelToneDestructive
	retire.Confirm = &contracts.PanelConfirmation{
		Title: r.locale.Text("Retire ", "Remover ") + m.Name + "?",
		Body: m.Name + r.locale.Text(
			" stops and leaves the swarm. Its session stays in your history and its name stays taken.",
			" para e sai do swarm. A sessão permanece no histórico e o nome continua reservado.",
		),
		ActionLabel: retire.Label,
	}
	return append(actions, retire)
}

func (r *panelRoster) action(name, tool, label string) contracts.PanelAction {
	action := swarmAction(r.statusResult, tool, label)
	action.ID += "-" + name
	action.Input["name"] = panelJSON(name)
	return action
}

func (r *panelRoster) runtimeForm(m memberSummary) contracts.PanelBlock {
	action := r.action(m.Name, "set_runtime", r.locale.Text("Save model", "Salvar modelo"))
	action.Fields = []string{fieldRuntime}
	field := contracts.PanelField{
		ID:       fieldRuntime,
		Label:    r.locale.Text("Model", "Modelo"),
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
		ID: action.ID, Title: r.locale.Text("Change model", "Alterar modelo"), Fields: []contracts.PanelField{field},
		Submit: &contracts.PanelSubmit{Action: action},
	})
}
