package speccycle

import (
	"context"
	"errors"
	"log/slog"
	"sync"

	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
	"github.com/compozy/compozy/sdk/go/panel"
)

type runKey struct {
	workspace, session string
}

type panelView struct {
	locale  panelLanguage
	run     *panelRun
	updates sdk.PanelSession

	mu     sync.Mutex
	hidden bool
	closed bool
	tree   contracts.Panel
}

func (p *provider) openPanel(ctx context.Context, req sdk.PanelOpenRequest) (contracts.Panel, error) {
	session := req.Session
	if session.ID == "" || session.Workspace == "" || session.ProfileID != p.profile ||
		session.Annotation.Namespace != Name || session.Annotation.Kind != conductorRole {
		return contracts.Panel{}, sdk.NewInvalidParamsError("A spec conductor session is required", nil)
	}
	locale := panelLanguage(req.Locale())
	tree := panel.New(panel.Empty(contracts.PanelBlock{Title: locale.text("spec_cycle_loading")}))
	key := runKey{session.Workspace, session.ID}

	p.mu.Lock()
	defer p.mu.Unlock()
	if p.runs == nil {
		return contracts.Panel{}, sdk.NewInvalidParamsError("The Spec Cycle panel provider is stopping", nil)
	}
	run := p.runs[key]
	if run == nil {
		lifetime, cancel := context.WithCancel(context.WithoutCancel(ctx))
		run = &panelRun{
			key: key, host: req.HostAPI, cancel: cancel, stopped: make(chan struct{}), wake: make(chan struct{}, 1),
			views: make(map[*panelView]bool), dirty: make(map[string]bool),
		}
		p.runs[key] = run
		go p.refreshRun(lifetime, run)
	}
	view := &panelView{locale: locale, run: run, updates: req.Updates, tree: tree}
	run.views[view] = true
	p.views[req.ViewSession] = view
	run.schedule()
	return tree, nil
}

func (p *provider) readTool(ctx context.Context, req sdk.ToolRequest[sdk.PanelReadRequest]) (sdk.ToolResult, error) {
	in := req.Input
	if req.TrustedWorkspace == nil || req.TrustedWorkspace.ID == "" || in.SessionID == "" ||
		in.After < 0 || in.Limit < 0 || in.Limit > 200 || !validTab(in.Tab) {
		return sdk.EmptyResult(), sdk.NewInvalidParamsError(
			"Use a conductor session, a known tab, and a valid activity range", nil,
		)
	}
	key := runKey{req.TrustedWorkspace.ID, in.SessionID}
	annotation, err := findAnnotation(ctx, req.Host, key.workspace, key.session)
	if err != nil {
		return sdk.EmptyResult(), err
	}
	if annotation == nil || annotation.Kind != conductorRole {
		return sdk.EmptyResult(), sdk.NewInvalidParamsError("An attached spec conductor session is required", nil)
	}
	data := p.loadSnapshot(ctx, req.Host, key, nil)
	model := derivePanel(&data)
	page := &activityPage{}
	if in.Tab == "" || in.Tab == activityTab {
		page, err = p.readActivityPage(ctx, req.Host, &model, in.Limit, in.After)
		if err != nil {
			return sdk.EmptyResult(), err
		}
	}
	tree, more := model.tree(in.Tab, in.Limit, page)
	return sdk.StructuredResult(contracts.PanelSourceResult{Tree: &tree, More: more})
}

func (v *panelView) apply(ctx context.Context, next *contracts.Panel) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.closed || v.hidden || ctx.Err() != nil {
		return true
	}
	ops, err := panel.Diff(v.tree, *next)
	if err == nil && len(ops) > 0 {
		err = v.updates.Patch(ops...)
		if errors.Is(err, sdk.ErrPanelResetRequired) && ctx.Err() == nil {
			err = v.updates.Reset(*next)
		}
	}
	if err == nil {
		v.tree = *next
	} else {
		slog.DebugContext(ctx, "Could not update Spec Cycle panel", "session_id", v.run.key.session, "error", err)
	}
	return err == nil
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
	if view.closed {
		return nil
	}
	switch event.Name {
	case "visibility":
		if len(event.Args) == 1 {
			if visible, ok := event.Args[0].(bool); ok {
				view.hidden = !visible
				p.mu.Lock()
				view.run.views[view] = visible
				view.run.schedule()
				p.mu.Unlock()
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
	if view == nil {
		return nil
	}
	view.mu.Lock()
	view.closed = true
	view.mu.Unlock()

	p.mu.Lock()
	run := view.run
	delete(run.views, view)
	last := len(run.views) == 0
	if last && p.runs[run.key] == run {
		delete(p.runs, run.key)
	}
	run.schedule()
	p.mu.Unlock()
	if last {
		run.cancel()
		<-run.stopped
	}
	return nil
}

func (p *provider) closeViews() {
	p.mu.Lock()
	runs := p.runs
	p.runs = nil
	p.views = nil
	p.mu.Unlock()
	for _, run := range runs {
		run.cancel()
	}
	for _, run := range runs {
		<-run.stopped
	}
}
