package browser

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"time"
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
					t.failEventWorker(life)
					return
				}
				t.control.Refs().HandleEvent(e)
				t.loginEvent(e)
				if err := t.handle(life, cfg, e); err != nil {
					t.failEventWorker(life)
					return
				}
			}
		}
	})
	return t.guard(ctx, "", targetPage)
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

// The manager owns cleanup because stopping the driver joins this worker.
func (t *liveTab) failEventWorker(life context.Context) {
	m := t.manager
	if life.Err() != nil || m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	defer t.cancel()
	if m.closed || m.tabs[t.id] != t || !t.ready {
		return
	}
	m.cleanup.Go(func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(life), 10*time.Second)
		defer cancel()
		var err error
		if t.snapshot().Runtime == RuntimeDesktop {
			err = m.desktopDetached(ctx, t)
		} else {
			err = m.closeTab(ctx, t, CloseCrashed)
		}
		if err != nil {
			slog.WarnContext(ctx, "Cannot retire the failed browser tab.", fieldTabID, t.id, "error", err)
		}
	})
}
