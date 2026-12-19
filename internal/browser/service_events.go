package browser

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/browser/driver/headless"
)

type pageEvent struct {
	SessionID, RequestID, FrameID, Type, Message, DefaultPrompt, ErrorText, URL string
	Mode, ResourceType, RedirectedRequestID                                     string
	BackendNodeID                                                               int64
	TargetInfo                                                                  struct{ Type, TargetID string }
	Frame                                                                       struct{ ID, URL, ParentID string }
	Request                                                                     struct{ URL, Method string }
	Response                                                                    struct {
		URL             string
		RemoteIPAddress string
		Status          int
	}
	Args []struct {
		Value       json.RawMessage
		Description string
	}
}

func (t *liveTab) start(ctx context.Context, cfg ServiceConfig) error {
	life, cancel := context.WithCancel(context.WithoutCancel(ctx))
	t.cancel = cancel
	t.watchDone = life.Done()
	t.initMedia(life, cfg)
	events, err := t.driver.SubscribeEvents(life)
	if err != nil {
		return err
	}
	t.workers.Go(func() {
		defer t.watches.lost()
		for {
			select {
			case <-life.Done():
				return
			case e, ok := <-events:
				if !ok {
					cancel()
					return
				}
				t.control.Refs().HandleEvent(e)
				t.loginEvent(e)
				if err := t.handle(life, cfg, e); err != nil {
					cancel()
					return
				}
			}
		}
	})
	return t.guard(ctx, "", targetPage)
}

func (t *liveTab) guard(ctx context.Context, sid, kind string) error {
	call := func(method string, params any) error { return t.driver.Call(ctx, sid, 0, method, params, nil) }
	runtime := t.snapshot().Runtime
	if runtime != RuntimeDesktop {
		patterns := []map[string]string{{"urlPattern": "*", "requestStage": "Request"}}
		if kind == targetPage || kind == targetIFrame {
			patterns = append(patterns, map[string]string{"urlPattern": "*", "requestStage": "Response"})
		}
		if err := call("Fetch.enable", map[string]any{"patterns": patterns, "handleAuthRequests": true}); err != nil {
			return err
		}
		if sid == "" {
			// Page.getFrameTree waits for navigation. Never request it while Fetch holds the response.
			var tree struct {
				FrameTree struct{ Frame struct{ ID string } }
			}
			if err := t.driver.Call(ctx, "", 0, cdpGetFrameTree, nil, &tree); err != nil {
				return err
			}
			t.mu.Lock()
			t.media.mainFrameID = tree.FrameTree.Frame.ID
			t.mu.Unlock()
		}
	}
	if sid != "" {
		if err := call(
			"Target.setAutoAttach",
			map[string]bool{"autoAttach": true, "waitForDebuggerOnStart": true, "flatten": true},
		); err != nil {
			return err
		}
	}
	if sid != "" && kind == targetPage && runtime == RuntimeHeadless {
		t.startPopup(sid)
		return nil
	}
	if kind == targetPage || kind == targetIFrame {
		if err := t.enablePage(ctx, sid); err != nil {
			return err
		}
	}
	if sid != "" {
		return call("Runtime.runIfWaitingForDebugger", nil)
	}
	return nil
}

func (t *liveTab) enablePage(ctx context.Context, sid string) error {
	for _, method := range []string{"Page.enable", "Network.enable", "Runtime.enable"} {
		if err := t.driver.Call(ctx, sid, 0, method, nil, nil); err != nil {
			return err
		}
	}
	return t.driver.Call(ctx, sid, 0, "Page.setInterceptFileChooserDialog", map[string]bool{"enabled": true}, nil)
}

func (t *liveTab) handle(ctx context.Context, cfg ServiceConfig, e CDPEvent) error {
	if handled, err := t.mediaEvent(ctx, e); handled {
		return err
	}
	var p pageEvent
	switch e.Method {
	case cdpFetchRequestPaused,
		"Target.attachedToTarget",
		cdpTargetDetachedFromTarget,
		cdpPageFrameNavigated,
		cdpPageNavigatedWithinDocument,
		"Runtime.consoleAPICalled",
		"Network.requestWillBeSent",
		cdpNetworkResponseReceived,
		cdpNetworkLoadingFailed,
		"Network.loadingFinished":
	default:
		return nil
	}
	if len(e.Params) > 0 {
		if err := json.Unmarshal(e.Params, &p); err != nil {
			return err
		}
	}
	return t.handlePageEvent(ctx, cfg, e, p)
}

func (t *liveTab) checkNavigation(ctx context.Context, cfg ServiceConfig, req NavigationRequest) error {
	req.TabID = t.id
	req.Actor = t.owner
	// The desktop relay can request a guard before the tab has a controller.
	ready := true
	if m := t.manager; m != nil {
		m.mu.Lock()
		ready = t.ready
		m.mu.Unlock()
	}
	if ready {
		t.mu.Lock()
		req.FromURL = t.info.URL
		t.mu.Unlock()
		c := t.control
		c.mu.Lock()
		if c.state.Owner != Unclaimed {
			req.Actor = c.owner
		}
		c.mu.Unlock()
	}
	if err := cfg.Guard.Check(ctx, req, cfg.Hooks); err != nil || cfg.PreNavigate == nil {
		return err
	}
	t.mu.Lock()
	tainted := t.info.VaultTainted
	t.mu.Unlock()
	return cfg.PreNavigate(ctx, req, tainted)
}

func (t *liveTab) handlePageEvent(ctx context.Context, cfg ServiceConfig, e CDPEvent, p pageEvent) error {
	sid := e.SessionID
	ctx, stop := context.WithTimeout(ctx, 32*time.Second)
	defer stop()
	switch e.Method {
	case cdpFetchRequestPaused:
		req := NavigationRequest{
			URL:          p.Request.URL,
			ResourceType: p.ResourceType,
			TopLevel:     p.ResourceType == resourceDocument,
			IsRedirect:   p.RedirectedRequestID != "",
		}
		method := "Fetch.continueRequest"
		args := map[string]string{fieldRequestID: p.RequestID}
		if err := t.checkNavigation(ctx, cfg, req); err != nil {
			t.mu.Lock()
			t.blocked++
			t.mu.Unlock()
			method = "Fetch.failRequest"
			args["errorReason"] = "BlockedByClient"
		}
		return t.driver.Call(ctx, sid, 0, method, args, nil)
	case cdpNetworkResponseReceived:
		if err := cfg.Guard.checkResponse(ctx, p.Response.URL, p.Response.RemoteIPAddress); err != nil {
			t.mu.Lock()
			t.blocked++
			delete(t.requests, sid+"/"+p.RequestID)
			t.mu.Unlock()
			return t.driver.Call(ctx, sid, 0, "Page.stopLoading", nil, nil)
		}
	case "Target.attachedToTarget":
		if p.TargetInfo.Type == targetIFrame {
			t.mu.Lock()
			t.frames[p.SessionID] = p.TargetInfo.TargetID
			t.mu.Unlock()
		}
		return t.guard(ctx, p.SessionID, p.TargetInfo.Type)
	case "Runtime.consoleAPICalled":
		if p.Type == eventError {
			t.observe("console_error", "", 0)
		}
		parts := make([]string, 0, len(p.Args))
		for _, arg := range p.Args {
			text := arg.Description
			if len(arg.Value) > 0 {
				if err := json.Unmarshal(arg.Value, &text); err != nil {
					text = string(arg.Value)
				}
			}
			parts = append(parts, text)
		}
		return t.logs.Append(LogEntry{Kind: logConsole, Level: p.Type, Text: strings.Join(parts, " ")})
	}
	t.observePageEvent(e, p)
	return t.updatePageEvent(e, p)
}

func (t *liveTab) observePageEvent(e CDPEvent, p pageEvent) {
	sid := e.SessionID
	switch e.Method {
	case cdpPageFrameNavigated:
		if sid == "" && p.Frame.ParentID == "" {
			t.observe("url_match", p.Frame.URL, 0)
		}
	case cdpPageNavigatedWithinDocument:
		if sid == "" {
			t.observe("url_match", p.URL, 0)
		}
	case cdpNetworkResponseReceived:
		if p.Response.Status >= 400 {
			t.observe("http_error", "", p.Response.Status)
		}
	}
}

func (t *liveTab) updatePageEvent(e CDPEvent, p pageEvent) error {
	sid := e.SessionID
	t.mu.Lock()
	defer t.mu.Unlock()
	key := sid + "/" + p.RequestID
	switch e.Method {
	case cdpTargetDetachedFromTarget:
		delete(t.frames, p.SessionID)
		for id := range t.requests {
			if strings.HasPrefix(id, p.SessionID+"/") {
				delete(t.requests, id)
				t.networkAt = time.Now()
			}
		}
	case cdpPageFrameNavigated:
		if p.Frame.ParentID == "" && sid == "" {
			t.info.URL = t.values.Scrub(p.Frame.URL)
			t.media.mainFrameID = p.Frame.ID
			t.media.capturedLoaderID = ""
			t.info.PendingFileChoosers = []FileChooser{}
			t.info.PendingDialog = nil
		}
	case cdpPageNavigatedWithinDocument:
		if sid == "" {
			t.info.URL = t.values.Scrub(p.URL)
		}
	case "Network.requestWillBeSent":
		t.networkAt = time.Now()
		t.requests[key] = LogEntry{
			Kind:      logNetwork,
			Method:    p.Request.Method,
			URL:       p.Request.URL,
			Timestamp: t.networkAt,
		}
	case cdpNetworkResponseReceived:
		entry := t.requests[key]
		entry.Kind = logNetwork
		entry.Status = p.Response.Status
		entry.URL = p.Response.URL
		t.requests[key] = entry
		if sid == "" && p.Type == resourceDocument {
			t.status = entry.Status
		}
	case cdpNetworkLoadingFailed, "Network.loadingFinished":
		t.networkAt = time.Now()
		entry, ok := t.requests[key]
		if !ok {
			return nil
		}
		delete(t.requests, key)
		entry.DurationMS = t.networkAt.Sub(entry.Timestamp).Milliseconds()
		entry.Failed = e.Method == cdpNetworkLoadingFailed || entry.Status >= 400
		entry.ErrorText = p.ErrorText
		return t.logs.Append(entry)
	}
	return nil
}

func (t *liveTab) blockedCount() uint64 { t.mu.Lock(); defer t.mu.Unlock(); return t.blocked }

func (t *liveTab) read(ctx context.Context, expression string, out any) error {
	var reply evaluateReply
	err := t.driver.Call(
		ctx,
		"",
		0,
		cdpEvaluate,
		map[string]any{fieldExpression: expression, fieldReturnByValue: true, fieldSilent: true},
		&reply,
	)
	if err != nil {
		return err
	}
	if reply.ExceptionDetails != nil {
		return invalidAction()
	}
	return json.Unmarshal(reply.Result.Value, out)
}

func (t *liveTab) metadata(ctx context.Context) (SnapshotPage, error) {
	var state struct{ Title, URL, Text string }
	if err := t.read(
		ctx,
		"({title:document.title,url:location.href,text:document.body?.innerText?.slice(0,32768)||''})",
		&state,
	); err != nil {
		return SnapshotPage{}, err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.info.Title = t.values.Scrub(state.Title)
	t.info.URL = t.values.Scrub(state.URL)
	return SnapshotPage{
		TabID:       t.id,
		URL:         t.info.URL,
		Title:       t.info.Title,
		Viewport:    t.info.Viewport,
		VisibleText: t.values.Scrub(state.Text),
	}, nil
}

func (t *liveTab) navigate(
	ctx context.Context,
	epoch uint64,
	r NavigateRequest,
	guard NavGuard,
) (NavigateResult, error) {
	result := NavigateResult{TabID: t.id}
	if r.TimeoutMS < 0 {
		return result, invalidAction()
	}
	if r.TimeoutMS == 0 {
		r.TimeoutMS = 30000
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(min(r.TimeoutMS, 120000))*time.Millisecond)
	defer cancel()
	before := t.blockedCount()
	var err error
	switch {
	case r.Reload && r.URL == "" && r.Direction == "":
		err = t.driver.Call(ctx, "", epoch, "Page.reload", nil, nil)
	case (r.Direction == "back" || r.Direction == "forward") && r.URL == "" && !r.Reload:
		entryID, historyErr := t.historyEntry(ctx, epoch, r.Direction, guard)
		if historyErr != nil {
			return result, historyErr
		}
		err = t.driver.Call(
			ctx,
			"",
			epoch,
			"Page.navigateToHistoryEntry",
			map[string]int{"entryId": entryID},
			nil,
		)
	case r.URL != "" && !r.Reload && r.Direction == "":
		if err := guard.CheckURL(ctx, r.URL, true); err != nil {
			return result, err
		}
		if page, ok := t.driver.(*headlessPage); ok {
			err = page.Navigate(ctx, "", epoch, r.URL)
			// A captured document ends with a 204. Only its own loader can report this expected abort.
			if abort, ok := errors.AsType[*headless.NavigationAborted](err); ok && abort.LoaderID != "" {
				t.mu.Lock()
				if abort.LoaderID == t.media.capturedLoaderID {
					err = nil
				}
				t.mu.Unlock()
			}
		} else {
			err = t.driver.Call(ctx, "", epoch, "Page.navigate", map[string]string{"url": r.URL}, nil)
		}
	default:
		return result, invalidAction()
	}
	return t.navigationResult(ctx, r, result, before, err)
}

func (t *liveTab) navigationResult(
	ctx context.Context,
	r NavigateRequest,
	result NavigateResult,
	before uint64,
	err error,
) (NavigateResult, error) {
	if before != t.blockedCount() {
		return result, navigationBlocked()
	}
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
			return result, driverError(err)
		}
		result.LoadError = "Chromium could not load the page."
		result.URL = t.values.Scrub(r.URL)
		t.mu.Lock()
		t.info.URL = result.URL
		t.mu.Unlock()
		return result, nil
	}
	if r.Readiness != readinessNone {
		if err := t.until(ctx, func() (bool, error) {
			var state string
			if err := t.read(ctx, "document.readyState", &state); err != nil {
				return false, err
			}
			return (state == "complete" || state == "interactive" && r.Readiness == "domcontentloaded") &&
				(r.Readiness != "network_idle" || t.idle()), nil
		}); err != nil {
			return result, err
		}
	}
	page, err := t.metadata(ctx)
	if err != nil {
		return result, err
	}
	result.Title = page.Title
	result.URL = page.URL
	t.mu.Lock()
	result.HTTPStatus = t.status
	t.mu.Unlock()
	return result, nil
}

func (m *Manager) Navigate(ctx context.Context, a Actor, id string, r NavigateRequest) (out NavigateResult, err error) {
	t, err := m.lookup(ctx, a, id)
	if err != nil {
		return out, err
	}
	err = t.control.Mutate(ctx, a, func(ctx context.Context, epoch uint64) error {
		var err error
		out, err = t.navigate(ctx, epoch, r, m.cfg.Guard)
		if err != nil {
			return err
		}
		return m.persist(ctx, t, false)
	})
	return out, err
}

func (t *liveTab) historyEntry(ctx context.Context, epoch uint64, direction string, guard NavGuard) (int, error) {
	var h struct {
		CurrentIndex int
		Entries      []struct {
			ID  int
			URL string
		}
	}
	if err := t.driver.Call(ctx, "", epoch, "Page.getNavigationHistory", nil, &h); err != nil {
		return 0, err
	}
	index := h.CurrentIndex - 1
	if direction == "forward" {
		index += 2
	}
	if index < 0 || index >= len(h.Entries) {
		return 0, invalidAction()
	}
	if err := guard.CheckURL(ctx, h.Entries[index].URL, true); err != nil {
		return 0, err
	}
	return h.Entries[index].ID, nil
}
