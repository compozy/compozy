package swarm

import (
	"context"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"

	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
	"github.com/compozy/compozy/sdk/go/panel"
)

const (
	panelEventRange  = "range"
	panelEventFocus  = "focus"
	panelEventFilter = "filter"
	// panelEventTabSelect selects the visible Swarm panel tab.
	panelEventTabSelect = "tab.select"
)

const panelHistoryFilter = "history"

type swarmPanelView struct {
	mu         sync.Mutex
	scope      call
	input      panelReadInput
	tree       contracts.Panel
	updates    sdk.PanelSession
	hidden     bool
	needsReset bool
	tabSeq     int64
	memberSeq  int64
	detailSeq  int64
	partSeq    int64
	// questions are the open questions of the last frame.
	questions []feedQuestion
}

func (p *provider) panelHandlers() sdk.PanelHandlers {
	return sdk.PanelHandlers{Open: p.openPanel, Event: p.panelEvent, Parts: p.panelPartEvent, Close: p.closePanel}
}

func (p *provider) openPanel(ctx context.Context, req sdk.PanelOpenRequest) (contracts.Panel, error) {
	session := req.Session
	if session.ID == "" || session.Workspace == "" || session.ProfileID != p.stores.profile ||
		session.Annotation.Namespace != Name {
		return contracts.Panel{}, forbidden("a daemon-authenticated swarm session")
	}
	db, err := p.stores.open(ctx, session.Workspace)
	if err != nil {
		return contracts.Panel{}, err
	}
	c := call{db: db, host: pacedHost{sessionHost: req.HostAPI, budget: &db.hostBudget}, workspace: session.Workspace}
	return p.openScopedPanel(ctx, c, req)
}

func (p *provider) openScopedPanel(ctx context.Context, c call, req sdk.PanelOpenRequest) (contracts.Panel, error) {
	if c.db.readOnly {
		return readOnlyPanel(req.Session.Annotation.Key, panelLanguage(req.Locale())), nil
	}
	view := &swarmPanelView{
		scope: c,
		input: panelReadInput{
			locale:    panelLanguage(req.Locale()),
			SessionID: req.Session.ID,
			Tab:       overviewTab,
			live:      true,
		},
		updates: req.Updates,
	}
	tree, page, err := renderSwarmPanel(ctx, c, view.input)
	if err == nil {
		view.tree, view.questions = tree, page.questions
		view.input = view.input.forSwarm(tree.Header.ID)
		p.panelViews.Store(req.ViewSession, view)
		p.markWorkspaceActive(c.workspace)
	}
	return tree, err
}

func (p *provider) panelEvent(ctx context.Context, event sdk.PanelEvent) error {
	view, found, err := p.panelView(event.ViewSession)
	if !found || err != nil {
		return err
	}
	view.mu.Lock()
	defer view.mu.Unlock()
	previous := view.input.selection.swarmID
	err = view.handleEvent(ctx, event)
	// Older clients omit swarm_id, so fence delayed callbacks when an event changes the Swarm.
	if err == nil && view.input.selection.swarmID != previous {
		view.fenceSelection(event.Seq)
	}
	return err
}

// fenceSelection drops the earlier callbacks that select a member or a part, because their Swarm is not open.
func (v *swarmPanelView) fenceSelection(seq int64) {
	v.memberSeq, v.detailSeq, v.partSeq = max(v.memberSeq, seq), max(v.detailSeq, seq), max(v.partSeq, seq)
}

// panelView does not find a view that closed before its last callbacks.
func (p *provider) panelView(id string) (view *swarmPanelView, found bool, err error) {
	value, found := p.panelViews.Load(id)
	if !found {
		return nil, false, nil
	}
	view, ok := value.(*swarmPanelView)
	if !ok {
		return nil, false, errors.New("swarm: invalid registered panel view")
	}
	return view, true, nil
}

func (v *swarmPanelView) handleEvent(ctx context.Context, event sdk.PanelEvent) error {
	switch event.Name {
	case panelEventFilter, panelEventRange, "search", panelEventFocus:
		if event.Name == panelEventFilter && len(event.Args) == 2 && event.Args[0] == panelHistoryFilter {
			return v.selectHistory(ctx, event)
		}
		return v.blockEvent(ctx, event)
	case "resync":
		v.needsReset = true
		return v.updateInput(ctx, v.input, event.Updates)
	case "visibility":
		if len(event.Args) == 1 {
			visible, ok := event.Args[0].(bool)
			v.hidden = ok && !visible
		}
	case panelEventTabSelect:
		return v.selectTab(ctx, event)
	}
	return nil
}

type panelBlockEvent struct {
	Block   string  `json:"block"`
	SwarmID *string `json:"swarm_id"`

	First       int64    `json:"first"`
	Last        int64    `json:"last"`
	Filters     []string `json:"filters"`
	Query       *string  `json:"query"`
	ReadThrough int64    `json:"read_through"`
	Newest      bool     `json:"newest"`
	Citation    bool     `json:"citation"`
	Member      *string  `json:"member"`

	Node string        `json:"node"`
	Edge *panelMention `json:"edge"`
	Ref  string        `json:"ref"`
}

func (v *swarmPanelView) blockEvent(ctx context.Context, event sdk.PanelEvent) error {
	if len(event.Args) != 1 || v.tree.Header == nil {
		return nil
	}
	wire, err := jsonv2.Marshal(event.Args[0])
	if err != nil {
		return err
	}
	var args panelBlockEvent
	if err := jsonv2.Unmarshal(wire, &args); err != nil {
		return nil
	}
	// Block IDs are reused when the same session follows a different Swarm.
	if args.SwarmID != nil && *args.SwarmID != v.tree.Header.ID {
		return nil
	}
	switch event.Name {
	case panelEventRange:
		if args.Block == progressCaptures {
			return v.historyRange(ctx, event.Updates, args)
		}
	case panelEventFocus:
		switch {
		case isRosterBlock(args.Block):
			return v.focusMember(ctx, event, args.Member)
		case args.Block == activityGraph || args.Block == progressCaptures:
			return v.focusSwarmPanel(ctx, event, args)
		}
	}
	if args.Block == messagesFeed {
		return v.feedEvent(ctx, event, args)
	}
	return nil
}

// selectTab opens a tab. A second argument {ref, swarm_id} opens the page of one message, so a jump
// from another tab is one event. Two events have no safe order: the daemon runs them at the same time.
func (v *swarmPanelView) selectTab(ctx context.Context, event sdk.PanelEvent) error {
	if len(event.Args) == 0 || event.Seq <= v.tabSeq {
		return nil
	}
	tab, ok := event.Args[0].(string)
	if !ok {
		return nil
	}
	// Record even an unknown tab before an earlier callback can acquire the view lock.
	v.tabSeq = event.Seq
	if !slices.Contains([]string{overviewTab, activityTab, messagesTab, membersTab}, tab) {
		return nil
	}
	message := v.tabMessage(event.Args[1:])
	switch {
	case tab != messagesTab:
		v.input.selection.ref = 0
	case message > 0:
		v.input.selection.clearMessageFocus()
		v.input.selection.ref, v.input.messages = message, messagesFrom(message)
	case v.input.Tab != messagesTab:
		v.input.messages = panelMessageQuery{}
	}
	// Keep the latest tab for refresh even if rendering or publishing fails.
	v.input.Tab = tab
	return v.updateInput(ctx, v.input, event.Updates)
}

// tabMessage gives the message of a tab selection, or 0 without a message of the published Swarm.
func (v *swarmPanelView) tabMessage(args []any) int64 {
	if len(args) != 1 || v.tree.Header == nil {
		return 0
	}
	wire, err := jsonv2.Marshal(args[0])
	if err != nil {
		return 0
	}
	var target panelBlockEvent
	if err := jsonv2.Unmarshal(wire, &target); err != nil ||
		target.SwarmID != nil && *target.SwarmID != v.tree.Header.ID {
		return 0
	}
	return messageRef(target.Ref)
}

func (v *swarmPanelView) selectHistory(ctx context.Context, event sdk.PanelEvent) error {
	if len(event.Args) != 2 || event.Args[0] != panelHistoryFilter {
		return nil
	}
	id, ok := event.Args[1].(string)
	if !ok || id == "" {
		return invalid("swarm_id", "select a swarm from the history menu")
	}
	input := v.input
	if id == panelHistoryOlder || id == panelHistoryNewer {
		header := v.tree.Header
		if header == nil ||
			!slices.ContainsFunc(header.Filters, func(filter contracts.PanelFilter) bool { return filter.ID == id }) {
			return nil
		}
		if id == panelHistoryOlder {
			input.historyOffset += v.scope.db.limits().panelHistoryPage
		} else {
			input.historyOffset = max(0, input.historyOffset-v.scope.db.limits().panelHistoryPage)
		}
		return v.updateInput(ctx, input, event.Updates)
	}
	input.SwarmID = id
	input.selection = swarmPanelSelection{}
	input.messages = panelMessageQuery{}
	// The first option follows the session's latest swarm as new swarms start.
	if header := v.tree.Header; input.historyOffset == 0 && header != nil && len(header.Filters) > 0 &&
		header.Filters[0].ID == id {
		input.SwarmID = ""
	}
	if err := v.updateInput(ctx, input, event.Updates); err != nil {
		return err
	}
	// Explicit history selection also clears focus and parts when the same Swarm is reselected.
	v.fenceSelection(event.Seq)
	return nil
}

func (p *provider) closePanel(_ context.Context, id string) error {
	p.panelViews.Delete(id)
	return nil
}

func (v *swarmPanelView) updateInput(ctx context.Context, input panelReadInput, updates sdk.PanelSession) error {
	next, page, err := renderSwarmPanel(ctx, v.scope, input)
	if err != nil {
		return err
	}
	v.questions = page.questions
	return v.publishInput(ctx, input, next, updates)
}

func (v *swarmPanelView) publishInput(
	ctx context.Context, input panelReadInput, next contracts.Panel, updates sdk.PanelSession,
) error {
	if err := v.patchTree(ctx, next, updates); err != nil {
		return err
	}
	v.input = input.forSwarm(v.tree.Header.ID)
	return nil
}

func (v *swarmPanelView) patchTree(ctx context.Context, next contracts.Panel, updates sdk.PanelSession) error {
	if v.needsReset {
		return v.resetTree(ctx, next, updates)
	}
	ops, err := panel.Diff(v.tree, next)
	if err != nil || len(ops) == 0 {
		return err
	}
	return v.sendPatch(ctx, ops, next, updates)
}

// answerPart publishes the tree that answers a part request. The reader waits for a frame with the sequence
// of its request, so a repeated request gets the complete tree when nothing changed.
func (v *swarmPanelView) answerPart(
	ctx context.Context, input panelReadInput, next contracts.Panel, updates sdk.PanelSession,
) error {
	ops, err := panel.Diff(v.tree, next)
	if err != nil {
		return err
	}
	if v.needsReset || len(ops) == 0 {
		err = v.resetTree(ctx, next, updates)
	} else {
		err = v.sendPatch(ctx, ops, next, updates)
	}
	if err != nil {
		return err
	}
	v.input = input.forSwarm(v.tree.Header.ID)
	return nil
}

func (v *swarmPanelView) sendPatch(
	ctx context.Context, ops []contracts.PatchOp, next contracts.Panel, updates sdk.PanelSession,
) error {
	fits, err := panelFitsBudget(ops, v.scope.db.limits().panelFrameBytes)
	if err != nil {
		return err
	}
	if !fits {
		return v.resetTree(ctx, next, updates)
	}
	if err := retryPanelUpdate(
		ctx,
		v.scope.db.limits(),
		func(ctx context.Context) error { return sdk.WithPanelUpdateContext(ctx, updates).Patch(ops...) },
	); err != nil {
		v.needsReset = true
		return err
	}
	v.tree = next
	return nil
}

func (v *swarmPanelView) resetTree(ctx context.Context, next contracts.Panel, updates sdk.PanelSession) error {
	if err := retryPanelUpdate(
		ctx,
		v.scope.db.limits(),
		func(ctx context.Context) error { return sdk.WithPanelUpdateContext(ctx, updates).Reset(next) },
	); err != nil {
		v.needsReset = true
		return fmt.Errorf("reset Swarm panel tree: %w", err)
	}
	v.tree = next
	v.needsReset = false
	return nil
}

func (p *provider) refreshPanelViews(
	ctx context.Context,
	workspace string,
	catalogs swarmCatalogs,
) {
	refresh := newPanelRefresh()
	refresh.catalogs = catalogs
	refresh.background = true
	p.panelViews.Range(func(_, value any) bool {
		view, ok := value.(*swarmPanelView)
		if !ok {
			slog.ErrorContext(ctx, "Invalid registered swarm panel view")
			return ctx.Err() == nil
		}
		if view.scope.workspace != workspace {
			return ctx.Err() == nil
		}
		view.mu.Lock()
		defer view.mu.Unlock()
		if !view.hidden && ctx.Err() == nil {
			scope := view.scope
			if host, ok := scope.host.(pacedHost); ok {
				host.background = true
				scope.host = host
			}
			next, page, err := refresh.render(ctx, scope, view.input, scope.db.limits().panelLiveBytes)
			if err == nil {
				view.questions = page.questions
				err = view.publishInput(ctx, view.input, next, view.updates)
			}
			if err != nil {
				slog.WarnContext(ctx, "Could not update Swarm panel", "session_id", view.input.SessionID, "error", err)
			}
		}
		return ctx.Err() == nil
	})
}

func (p *provider) queuePanelRefresh(workspace string) {
	p.background.refresh(workspace, "")
}

// queueCallerPanelRefresh limits the refresh to the swarm of a participant session.
func (p *provider) queueCallerPanelRefresh(workspace string, caller sdk.ToolCaller) {
	session := ""
	if caller.Kind == callerSession {
		session = caller.SessionID
	}
	p.background.refresh(workspace, session)
}

func (p *provider) hasOpenPanelView(workspace string) bool {
	found := false
	p.panelViews.Range(func(_, value any) bool {
		if view, ok := value.(*swarmPanelView); ok && view.scope.workspace == workspace {
			found = true
			return false
		}
		return true
	})
	return found
}

func retryPanelUpdate(ctx context.Context, limits runtimeOptions, publish func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(ctx, limits.panelUpdateTimeout)
	defer cancel()
	for attempt := 1; ; attempt++ {
		err := publish(ctx)
		delay, refused := hostBackpressure(err)
		if !refused || attempt == limits.host.attempts {
			return err
		}
		if waitErr := waitForHostBudget(ctx, delay); waitErr != nil {
			return errors.Join(err, waitErr)
		}
	}
}
