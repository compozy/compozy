package speccycle

import (
	"context"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"time"

	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
	"github.com/compozy/compozy/sdk/go/panel"
)

type panelView struct {
	host               hostAPI
	updates            sdk.PanelSession
	workspace, session string
	cancel             context.CancelFunc
	stopped            chan struct{}
	wake               chan struct{}

	mu      sync.Mutex
	hidden  bool
	tree    contracts.Panel
	watched map[string]sessionFacts
	badge   int
}

func (p *provider) openPanel(ctx context.Context, req sdk.PanelOpenRequest) (contracts.Panel, error) {
	session := req.Session
	if session.ID == "" || session.Workspace == "" || session.ProfileID != p.profile ||
		session.Annotation.Namespace != Name || session.Annotation.Kind != conductorRole {
		return contracts.Panel{}, sdk.NewInvalidParamsError("A spec conductor session is required", nil)
	}
	lifetime, cancel := context.WithCancel(context.WithoutCancel(ctx))
	binding, err := p.loadAttachment(session.Workspace, session.ID)
	data := snapshotFromFiles(binding)
	if err != nil {
		data.Partial = []string{"Spec attachment"}
	}
	tree, _ := buildPanel(&data, "", 0)
	view := &panelView{
		host: req.HostAPI, updates: req.Updates, workspace: session.Workspace, session: session.ID,
		cancel: cancel, stopped: make(chan struct{}), wake: make(chan struct{}, 1),
		tree: tree, watched: data.Sessions, badge: -1,
	}
	p.mu.Lock()
	p.views[req.ViewSession] = view
	p.mu.Unlock()
	go p.refreshView(lifetime, view)
	// Catch changes that arrived during the initial read before the view was registered.
	view.schedule()
	return tree, nil
}

func (p *provider) readTool(ctx context.Context, req sdk.ToolRequest[sdk.PanelReadRequest]) (sdk.ToolResult, error) {
	in := req.Input
	if req.TrustedWorkspace == nil || req.TrustedWorkspace.ID == "" || in.SessionID == "" ||
		in.After < 0 || in.Limit < 0 || in.Limit > 200 || !validTab(in.Tab) {
		return sdk.EmptyResult(), sdk.NewInvalidParamsError("Use a conductor session, a known tab, and a valid activity range", nil)
	}
	workspace := req.TrustedWorkspace.ID
	annotation, err := findAnnotation(ctx, req.Host, workspace, in.SessionID)
	if err != nil {
		return sdk.EmptyResult(), err
	}
	if annotation == nil || annotation.Kind != conductorRole {
		return sdk.EmptyResult(), sdk.NewInvalidParamsError("An attached spec conductor session is required", nil)
	}
	data := p.loadSnapshot(ctx, req.Host, workspace, in.SessionID)
	model := derivePanel(&data)
	tree, more := model.tree(in.Tab, in.Limit, in.After)
	return sdk.StructuredResult(contracts.PanelSourceResult{Tree: &tree, More: more})
}

func (p *provider) loadSnapshot(ctx context.Context, host hostAPI, workspace, session string) snapshot {
	binding, err := p.loadAttachment(workspace, session)
	if err != nil {
		return snapshot{Title: panelTitle, Partial: []string{"Spec attachment"}}
	}
	return p.readSnapshot(ctx, host, binding)
}

func (v *panelView) schedule() {
	select {
	case v.wake <- struct{}{}:
	default:
	}
}

func (p *provider) sessionChanged(_ context.Context, _ sdk.ExtensionContext, frame sdk.SessionChangedNotification) error {
	p.mu.Lock()
	views := slices.Collect(maps.Values(p.views))
	p.mu.Unlock()
	for _, view := range views {
		if view.workspace != frame.WorkspaceID {
			continue
		}
		view.mu.Lock()
		_, watched := view.watched[frame.SessionID]
		child := frame.Annotation.Kind == builderRole || frame.Annotation.Kind == reviewerRole
		if !view.hidden && (view.session == frame.SessionID || watched || child) {
			view.schedule()
		}
		view.mu.Unlock()
	}
	return nil
}

func (p *provider) refreshView(ctx context.Context, view *panelView) {
	defer close(view.stopped)
	for {
		select {
		case <-ctx.Done():
			return
		case <-view.wake:
		}
		timer := time.NewTimer(400 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		select {
		case <-view.wake: // Coalesce messages received during the debounce window.
		default:
		}
		view.mu.Lock()
		hidden := view.hidden
		view.mu.Unlock()
		if hidden {
			continue
		}
		data := p.loadSnapshot(ctx, view.host, view.workspace, view.session)
		next, badge := buildPanel(&data, "", 0)
		view.apply(ctx, next, data.Sessions, badge)
	}
}

func (v *panelView) apply(ctx context.Context, next contracts.Panel, watched map[string]sessionFacts, badge int) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.hidden || ctx.Err() != nil {
		return
	}
	v.watched = watched
	ops, err := panel.Diff(v.tree, next)
	if err == nil && len(ops) > 0 {
		err = v.updates.Patch(ops...)
	}
	if err == nil {
		v.tree = next
	} else {
		slog.DebugContext(ctx, "Could not update Spec Cycle panel", "session_id", v.session, "error", err)
	}
	v.publishBadge(ctx, badge)
}

func (v *panelView) publishBadge(ctx context.Context, count int) {
	if v.badge == count {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	params := contracts.PanelsBadgeParams{
		WorkspaceID: v.workspace, SessionID: v.session, Panel: Name, Count: count, Tone: "neutral",
	}
	if count > 0 {
		params.Tone = attention
	}
	if err := v.host.Request(ctx, sdk.HostAPIMethod(contracts.HostAPIMethodPanelsBadge), params, &contracts.EmptyResult{}); err == nil {
		v.badge = count
	}
}

func (p *provider) panelEvent(_ context.Context, event sdk.PanelEvent) error {
	p.mu.Lock()
	view := p.views[event.ViewSession]
	p.mu.Unlock()
	if view == nil {
		return nil
	}
	view.mu.Lock()
	defer view.mu.Unlock()
	switch event.Name {
	case "visibility":
		if len(event.Args) == 1 {
			if visible, ok := event.Args[0].(bool); ok {
				view.hidden = !visible
				if visible {
					view.schedule()
				}
			}
		}
	case "resync":
		return event.Updates.Reset(view.tree)
	}
	return nil
}

func (p *provider) closePanel(_ context.Context, id string) error {
	p.mu.Lock()
	view := p.views[id]
	delete(p.views, id)
	p.mu.Unlock()
	if view != nil {
		view.cancel()
		<-view.stopped
	}
	return nil
}

func (p *provider) closeViews() {
	p.mu.Lock()
	views := p.views
	p.views = make(map[string]*panelView)
	p.mu.Unlock()
	for _, view := range views {
		view.cancel()
	}
	for _, view := range views {
		<-view.stopped
	}
}
