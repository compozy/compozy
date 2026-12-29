package swarm

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"math"
	"slices"
	"strings"

	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
	"github.com/compozy/compozy/sdk/go/panel"
)

const (
	swarmTitle           = "Swarm"
	panelToneAttention   = "attention"
	overviewTab          = "overview"
	panelHistoryPageSize = 24
	panelHistoryOlder    = "history:older"
	panelHistoryNewer    = "history:newer"
)

type panelReadInput struct {
	locale panelLanguage
	sdk.PanelReadRequest
	SwarmID       string `json:"swarm_id,omitempty"`
	messages      panelMessageQuery
	selection     swarmPanelSelection
	historyOffset int
	// live is true for an open view. It gets only the content that the operator sees.
	live bool
}

// shows is true when the answer needs the blocks of a tab. An open member view covers all tabs.
func (in *panelReadInput) shows(tab string) bool {
	return !in.live || in.selection.detail.ref == "" && in.Tab == tab
}

// The empty SwarmID follows the latest Swarm, but a view's filters always belong to the displayed one.
func (in panelReadInput) forSwarm(id string) panelReadInput {
	if in.selection.swarmID == id {
		// A capture jump changes tabs only if its Swarm is still current when rendered.
		if in.selection.ref > 0 {
			in.Tab = messagesTab
		}
		return in
	}
	if in.selection.swarmID != "" {
		in.messages = panelMessageQuery{}
	}
	in.selection = swarmPanelSelection{swarmID: id}
	return in
}

func swarmPanelManifest() contracts.SessionPanelManifest {
	return contracts.SessionPanelManifest{
		ID: Name, Kind: "blocks", Title: swarmTitle, Icon: "network", DefaultSize: "45%", Program: true,
		Source: contracts.PanelSource{Tool: "ext__swarm__panel_read"},
		Activation: &contracts.PanelActivation{
			Annotation: contracts.PanelAnnotationMatch{Namespace: Name, Kinds: []string{roleLead, roleMember}},
		},
	}
}

func panelRead(ctx context.Context, c call, input panelReadInput) (contracts.PanelSourceResult, error) {
	if strings.TrimSpace(input.SessionID) == "" {
		return contracts.PanelSourceResult{}, invalid("session_id", "select a lead or member session")
	}
	if err := input.selectPart(); err != nil {
		return contracts.PanelSourceResult{}, err
	}
	if input.After < 0 || input.Limit < 0 || input.Limit > panelFeedLimit {
		return contracts.PanelSourceResult{}, invalid("range", "use a nonnegative cursor and a limit up to 200")
	}
	if c.db.readOnly {
		id, err := selectPanelSwarm(ctx, c.db, input.SessionID, input.SwarmID)
		if err != nil {
			slog.WarnContext(ctx, "Could not select Swarm history from the read-only store", "error", err)
			id = input.SwarmID
		}
		return contracts.PanelSourceResult{Tree: new(readOnlyPanel(id, input.locale))}, nil
	}
	if err := authorizePanelRead(ctx, c, &input); err != nil {
		return contracts.PanelSourceResult{}, err
	}
	if input.Part != "" {
		return readPanelPart(ctx, c, input)
	}
	if input.Tab == messagesTab && input.After < math.MaxInt64 {
		input.messages = panelMessageQuery{
			first: input.After + 1, limit: cmp.Or(input.Limit, 50), flat: true,
		}
	}
	tree, page, err := newPanelRefresh().render(ctx, c, input, c.db.limits().panelReadBytes)
	return contracts.PanelSourceResult{Tree: &tree, More: page.more && messagesBlock(tree) != nil}, err
}

func readOnlyPanel(id string, locale panelLanguage) contracts.Panel {
	state := readOnlySwarmStatus(id)
	state.locale = locale
	return panel.New(panelHeader(&state, 0, nil), panel.Text(contracts.PanelBlock{Text: readOnlyPanelText(locale)}))
}

func authorizePanelRead(ctx context.Context, c call, in *panelReadInput) error {
	switch c.caller.Kind {
	case callerHuman:
		return nil
	case callerSession:
		a, err := c.actor(ctx)
		if err != nil {
			return err
		}
		if a.hasRoster() {
			if a.role == roleLead && in.SessionID == c.caller.SessionID {
				return nil
			}
			in.SwarmID, err = resolveSwarm(a, in.SwarmID)
			return err
		}
	case callerDaemon:
		if c.sessionID == in.SessionID {
			return nil
		}
	}
	if in.SwarmID == "" {
		return invalid("swarm_id", "provide the swarm ID for the selected session")
	}
	return nil
}

func renderSwarmPanel(ctx context.Context, c call, in panelReadInput) (contracts.Panel, panelMessagePage, error) {
	return newPanelRefresh().render(ctx, c, in, c.db.limits().panelLiveBytes)
}

func (refresh *panelRefresh) render(
	ctx context.Context, c call, in panelReadInput, byteBudget int,
) (contracts.Panel, panelMessagePage, error) {
	source, history, err := refresh.base(ctx, c, in.SessionID, in.SwarmID, in.historyOffset, in.locale)
	if err != nil {
		return contracts.Panel{}, panelMessagePage{}, err
	}
	r := source.status
	r.locale = in.locale
	id := r.SwarmID
	attention := operatorAttention(&r)
	in = in.forSwarm(id)
	selection := in.selection
	page, err := in.readMessages(ctx, c.db, &r)
	if err != nil {
		return contracts.Panel{}, page, err
	}
	roster := &panelRoster{statusResult: r, catalog: source.catalog, usage: source.usage, selected: selection.member}
	if selection.member != "" && in.shows(membersTab) {
		roster.recent, err = readRosterMessages(ctx, c.db, id, selection.member)
		if err != nil {
			return contracts.Panel{}, page, err
		}
		roster.loadWorktree(ctx, c)
	}
	tabs, err := swarmPanelTabs(ctx, c.db, &in, attention, page, roster, byteBudget)
	if err != nil {
		return contracts.Panel{}, page, err
	}
	tree := panel.New(panelHeader(&r, attention.count, history), panel.Tabs(tabs...))
	tree.Presentation = contracts.PanelPresentationTeam
	if !in.live && in.Tab == progressTab {
		tree.Warnings = []string{r.locale.text("swarm_progress_warning")}
	}
	if selection.ref > 0 && slices.ContainsFunc(page.items, func(item contracts.PanelItem) bool {
		return item.Number != nil && *item.Number == selection.ref
	}) {
		tree.Focus = &contracts.PanelFocus{Tab: messagesTab, Ref: selection.ref}
	}
	var open contracts.Panel
	source.status = r
	if err := selection.showParts(ctx, c, &open, &source); err != nil {
		return contracts.Panel{}, page, err
	}
	used, err := panelDetailBytes(open.Detail)
	if err != nil {
		return contracts.Panel{}, page, err
	}
	tree, err = limitSwarmPanel(tree, byteBudget-used, cmp.Or(in.Tab, overviewTab), in.locale)
	tree.Detail, tree.Part = open.Detail, open.Part
	return tree, page, err
}

// readMessages reads the page of a tab that shows. The badge of a deferred tab needs only the counts.
func (in *panelReadInput) readMessages(
	ctx context.Context, db *swarmStore, r *statusResult,
) (page panelMessagePage, err error) {
	if in.shows(messagesTab) {
		query := in.selection.messageQuery(in.messages, in.locale)
		query.questions = r.questions
		page, err = readPanelMessages(ctx, db, r.SwarmID, query)
	} else {
		err = readPanelUnread(ctx, db, r.SwarmID, &page)
	}
	page.questions = r.questions
	return page, err
}

func swarmPanelTabs(
	ctx context.Context, db *swarmStore, in *panelReadInput, attention swarmAttention, page panelMessagePage,
	roster *panelRoster, byteBudget int,
) ([]contracts.PanelTab, error) {
	r := &roster.statusResult
	overview := panel.Tab(overviewTab, r.locale.text("swarm_overview"))
	if attention.count > 0 {
		overview.Badge = &attention.count
	}
	activity := panel.Tab(activityTab, r.locale.text("swarm_activity"))
	messages, members := panelMessages(r, page), panel.Tab(membersTab, r.locale.text("swarm_members"))
	if in.shows(overviewTab) {
		blocks, err := roster.overviewBlocks(ctx, db, in, attention, byteBudget)
		if err != nil {
			return nil, err
		}
		overview.Blocks = blocks
	}
	if in.shows(activityTab) {
		tab, err := panelActivityTab(ctx, db, roster, in.selection, activityBudgetsOf(byteBudget))
		if err != nil {
			return nil, err
		}
		activity = tab
	}
	if in.shows(membersTab) {
		members.Blocks = roster.memberBlocks()
	}
	tabs := []contracts.PanelTab{overview, activity, messages, members}
	for i := range tabs {
		if !in.shows(tabs[i].ID) {
			tabs[i].Blocks, tabs[i].Deferred = []contracts.PanelBlock{}, true
		}
	}
	if in.live || in.Tab != progressTab {
		return tabs, nil
	}
	progress, err := panelProgressTab(ctx, db, r.SwarmID, in.selection.progressWindow, r.locale)
	return append(tabs, progress), err
}

func selectPanelSwarm(ctx context.Context, db *swarmStore, sessionID, requested string) (string, error) {
	var id string
	err := db.QueryRowContext(ctx, `SELECT s.id FROM swarms s
		JOIN member_sessions m ON m.swarm_id = s.id
		WHERE m.session_id = ? AND s.state <> 'starting' AND (? = '' OR s.id = ?)
		ORDER BY s.state = 'open' DESC, s.state = 'paused' DESC, s.created_at DESC, s.rowid DESC LIMIT 1`,
		sessionID, requested, requested).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", swarmNotFound()
	}
	return id, err
}

func panelHistory(
	ctx context.Context,
	db *swarmStore,
	sessionID string,
	offset int,
	locale panelLanguage,
) (options []contracts.PanelFilter, err error) {
	pageSize := db.limits().panelHistoryPage
	rows, err := db.QueryContext(ctx, `SELECT id, title, COALESCE(finished_at, '') FROM swarms
		WHERE lead_session_id = ? AND state <> 'starting'
		ORDER BY state = 'open' DESC, state = 'paused' DESC, created_at DESC, rowid DESC LIMIT ? OFFSET ?`,
		sessionID, pageSize+1, offset)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	if offset > 0 {
		options = append(
			options,
			contracts.PanelFilter{ID: panelHistoryNewer, Label: locale.text("swarm_newer_swarms")},
		)
	}
	var count int
	for rows.Next() {
		if count == pageSize {
			options = append(
				options,
				contracts.PanelFilter{ID: panelHistoryOlder, Label: locale.text("swarm_older_swarms")},
			)
			break
		}
		var option contracts.PanelFilter
		var finished string
		if err := rows.Scan(&option.ID, &option.Label, &finished); err != nil {
			return nil, err
		}
		if len(finished) >= len("2006-01-02") {
			date := finished[:len("2006-01-02")]
			if locale == "pt-BR" {
				date = date[8:] + "/" + date[5:7] + "/" + date[:4]
			}
			option.Label += " · " + date
		}
		options = append(options, option)
		count++
	}
	if offset == 0 && len(options) < 2 {
		options = nil
	}
	return options, rows.Err()
}
