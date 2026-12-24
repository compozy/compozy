package browser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/browser/cdp"
)

const targetAttached = "Target.attachedToTarget"

type pageEvent struct {
	LoaderID                                                                    string
	SessionID, RequestID, FrameID, Type, Message, DefaultPrompt, ErrorText, URL string
	Mode, ResourceType, RedirectedRequestID                                     string
	BackendNodeID                                                               int64
	WaitingForDebugger                                                          bool
	TargetInfo                                                                  struct {
		Type, TargetID, OpenerID, URL string
		CanAccessOpener               bool
	}
	Frame    struct{ ID, URL, ParentID, LoaderID string }
	Request  struct{ URL, Method string }
	Response struct {
		URL             string
		RemoteIPAddress string
		Status          int
	}
}

func (t *liveTab) start(ctx context.Context, cfg *ServiceConfig) error {
	if err := t.startWorkers(ctx, cfg); err != nil {
		return err
	}
	return t.guard(ctx, "", targetPage)
}

func (t *liveTab) startWorkers(ctx context.Context, cfg *ServiceConfig) error {
	life, cancel := context.WithCancel(context.WithoutCancel(ctx))
	t.cancel = cancel
	t.watchDone = life.Done()
	t.initHistory()
	t.initMedia(life, cfg)
	source, err := t.driver.SubscribeEvents(life)
	if err != nil {
		return err
	}
	events := make(chan CDPEvent)
	t.workers.Go(func() { t.queueEvents(life, source, events) })
	t.nav.refresh = make(chan struct{}, 1)
	t.iconRequests = make(chan iconRequest, 1)
	t.pointers = make(chan PointerEvent, 8)
	t.workers.Go(func() { t.sendPointers(life) })
	t.workers.Go(func() { t.watchIcons(life) })
	t.workers.Go(func() { t.watchMetadata(life) })
	t.workers.Go(func() {
		defer t.watches.lost()
		for {
			select {
			case <-life.Done():
				return
			case e, ok := <-events:
				if !ok {
					if life.Err() == nil {
						reason := "driver event stream closed"
						if _, popup := t.driver.(*popupPage); popup {
							reason = "popup event queue overflow"
						}
						slog.WarnContext(life, "The browser event stream stopped.", fieldTabID, t.id, "error", reason)
					}
					t.failEventWorker(life)
					return
				}
				if t.routePopup(e) {
					continue
				}
				t.control.Refs().HandleEvent(e)
				t.loginEvent(e)
				if err := t.handle(life, cfg, e); err != nil {
					if t.canceledFetch(e.Method, err) {
						continue
					}
					if life.Err() == nil {
						slog.WarnContext(life, "Cannot process the browser event.", fieldTabID, t.id,
							"method", e.Method, "error", pageFailure(err))
					}
					t.failEventWorker(life)
					return
				}
			}
		}
	})
	return nil
}

// A navigation can cancel a paused request. An unpublished page must still pass its first guard.
func (t *liveTab) canceledFetch(method string, err error) bool {
	if method != cdpFetchRequestPaused || !cdp.IsCanceledFetchReply(err) || t.manager == nil {
		return false
	}
	t.manager.mu.Lock()
	defer t.manager.mu.Unlock()
	return t.ready && t.manager.tabs[t.id] == t
}

// The daemon reads request metadata only. By default, each renderer also keeps up to 100 MB of
// response bodies for Network.getResponseBody, which has no caller here.
var networkMetadataOnly = map[string]int{
	"maxTotalBufferSize": 0, "maxResourceBufferSize": 0, "maxPostDataSize": 0,
}

func (t *liveTab) enablePage(ctx context.Context, sid string) error {
	for _, domain := range []struct {
		method string
		params any
	}{{"Page.enable", nil}, {"Network.enable", networkMetadataOnly}, {"Runtime.enable", nil}, {"Log.enable", nil}} {
		if err := t.driver.Call(ctx, sid, 0, domain.method, domain.params, nil); err != nil {
			return err
		}
	}
	if sid == "" {
		if t.snapshot().Runtime == RuntimeHeadless {
			// Chromium refuses the certificate override until its Security domain is enabled.
			for _, setup := range []struct {
				method string
				params any
			}{
				{"Page.setLifecycleEventsEnabled", map[string]bool{fieldEnabled: true}},
				{"Security.enable", nil},
				{"Security.setOverrideCertificateErrors", map[string]bool{"override": true}},
			} {
				if err := t.driver.Call(ctx, sid, 0, setup.method, setup.params, nil); err != nil {
					return err
				}
			}
		}
		if err := t.installPageEvents(ctx); err != nil {
			return err
		}
	}
	return t.driver.Call(ctx, sid, 0, "Page.setInterceptFileChooserDialog", map[string]bool{fieldEnabled: true}, nil)
}

func (t *liveTab) handle(ctx context.Context, cfg *ServiceConfig, e CDPEvent) error {
	switch e.Method {
	case "Page.lifecycleEvent":
		return t.lifecycleEvent(e)
	case "Security.certificateError":
		return t.certificateEvent(ctx, e)
	case "Runtime.exceptionThrown", "Log.entryAdded", "Runtime.consoleAPICalled":
		return t.consoleEvent(e)
	case "Page.windowOpen", "Page.frameRequestedNavigation":
		t.handleWindowRequest(e)
		return nil
	case contextCreated, contextDestroyed, contextsCleared, pageBindingCalled:
		t.pageEvent(e)
		return nil
	}
	if e.Method == cdpPageNavigatedWithinDocument {
		var frame struct{ FrameID string }
		if err := json.Unmarshal(e.Params, &frame); err != nil {
			return err
		}
		t.mu.Lock()
		isMain := e.SessionID == "" && frame.FrameID != "" && frame.FrameID == t.media.mainFrameID
		t.mu.Unlock()
		if !isMain {
			t.control.invalidateFrameInput(e, pageEvent{FrameID: frame.FrameID})
			return nil
		}
	}
	if handled, err := t.mediaEvent(ctx, e); handled {
		return err
	}
	var p pageEvent
	switch e.Method {
	case frameLoading, frameStopped, cdpFetchRequestPaused,
		targetAttached,
		cdpTargetDetachedFromTarget,
		cdpPageFrameNavigated,
		cdpPageNavigatedWithinDocument,
		cdpNetworkRequestWillBeSent,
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
	if e.Method == frameLoading || e.Method == frameStopped {
		t.mu.Lock()
		root := e.SessionID == "" && p.FrameID != "" && p.FrameID == t.media.mainFrameID
		t.mu.Unlock()
		if !root {
			return nil
		}
	}
	return t.handlePageEvent(ctx, cfg, e, p)
}

func (t *liveTab) handlePageEvent(ctx context.Context, cfg *ServiceConfig, e CDPEvent, p pageEvent) error {
	sid := e.SessionID
	ctx, stop := context.WithTimeout(ctx, 32*time.Second)
	defer stop()
	switch e.Method {
	case cdpFetchRequestPaused:
		return t.continueRequest(ctx, cfg, sid, p)
	case cdpNetworkResponseReceived:
		if err := cfg.Guard.checkResponse(ctx, p.Response.URL, p.Response.RemoteIPAddress); err != nil {
			t.mu.Lock()
			t.blocked++
			delete(t.requests, t.requestKeyLocked(e, p.RequestID))
			t.mu.Unlock()
			return t.withActivePage(ctx, 0, retrySameTab, func(work context.Context) error {
				return t.driver.Call(work, sid, 0, "Page.stopLoading", nil, nil)
			})
		}
	case targetAttached:
		if p.TargetInfo.Type == targetPage && p.SessionID != "" && t.snapshot().Runtime == RuntimeHeadless {
			return t.attachPopup(ctx, p)
		}
		if p.TargetInfo.Type == targetIFrame {
			t.mu.Lock()
			t.frames[p.SessionID] = p.TargetInfo.TargetID
			if t.frameParents == nil {
				t.frameParents = make(map[string]string)
			}
			t.frameParents[p.SessionID] = sid
			t.mu.Unlock()
		}
		return t.guard(ctx, p.SessionID, p.TargetInfo.Type)
	}
	t.observePageEvent(e, p)
	return t.updatePageEvent(e, p)
}

func (t *liveTab) continueRequest(ctx context.Context, cfg *ServiceConfig, sid string, p pageEvent) error {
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
		main := req.TopLevel && sid == "" && p.FrameID != "" && p.FrameID == t.media.mainFrameID
		if main {
			t.blockDocumentLocked(req.URL)
		}
		t.mu.Unlock()
		if main {
			t.notifyNavigation()
		}
		method = cdpFailRequest
		args["errorReason"] = "BlockedByClient"
	}
	err := t.driver.Call(ctx, sid, 0, method, args, nil)
	if err == nil && method != cdpFailRequest && req.TopLevel && sid == "" {
		t.releaseGuardedOpen(p.FrameID)
	}
	if method == cdpFailRequest && req.TopLevel && sid == "" && t.snapshot().OpenerTabID != "" {
		t.retirePopupAt(CloseBlocked, req.URL)
	}
	return err
}

func (t *liveTab) observePageEvent(e CDPEvent, p pageEvent) {
	sid := e.SessionID
	switch e.Method {
	case cdpPageFrameNavigated:
		if sid == "" && p.Frame.ParentID == "" {
			if t.logs != nil {
				t.logs.newDocument()
			}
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

type pendingRequest struct {
	LogEntry
	documentFrame string
}

// Chromium can start a frame document in the parent session and finish it in
// the new renderer. Other requests with the same ID belong to their own session.
func (t *liveTab) requestKeyLocked(e CDPEvent, id string) string {
	key := e.SessionID + "/" + id
	if e.SessionID == "" || id == "" || e.Method == cdpNetworkRequestWillBeSent {
		return key
	}
	if _, ok := t.requests[key]; ok {
		return key
	}
	parent, attached := t.frameParents[e.SessionID]
	frame := t.frames[e.SessionID]
	if attached && frame != "" {
		parentKey := parent + "/" + id
		if t.requests[parentKey].documentFrame == frame {
			return parentKey
		}
	}
	return key
}

func (t *liveTab) startRequestLocked(sid, key string, p pageEvent) {
	t.networkAt = time.Now()
	var entry pendingRequest
	entry.Kind = logNetwork
	entry.Method = p.Request.Method
	entry.URL = p.Request.URL
	entry.Timestamp = t.networkAt
	if p.Type == resourceDocument && p.FrameID != "" {
		entry.documentFrame = p.FrameID
		if sid == "" && p.FrameID == t.media.mainFrameID {
			if t.info.Runtime == RuntimeHeadless {
				t.nav.reload.request(p.LoaderID, p.Request.Method)
			}
			t.nav.loader = p.LoaderID
			if n := t.nav.attempt; n != nil && n.revision == t.info.NavigationID && !n.committed {
				n.loader = p.LoaderID
			}
			t.nav.documentRequest = key
		}
	}
	t.requests[key] = entry
}

func (t *liveTab) detachFrameLocked(sid string) {
	frame := t.frames[sid]
	parent, attached := t.frameParents[sid]
	delete(t.frames, sid)
	delete(t.frameParents, sid)
	for id, request := range t.requests {
		document := attached && frame != "" && request.documentFrame == frame && strings.HasPrefix(id, parent+"/")
		if document || strings.HasPrefix(id, sid+"/") {
			delete(t.requests, id)
			t.networkAt = time.Now()
		}
	}
}

func (p pageEvent) restoredMainFrame(e CDPEvent) bool {
	return e.SessionID == "" && p.Frame.ParentID == "" && p.Type == cacheRestore
}

func (t *liveTab) updatePageEvent(e CDPEvent, p pageEvent) error {
	sid := e.SessionID
	t.mu.Lock()
	key := t.requestKeyLocked(e, p.RequestID)
	switch e.Method {
	case cdpPageFrameNavigated:
		// A cached document can return without firstPaint or frameStoppedLoading.
		if p.restoredMainFrame(e) {
			defer t.finishUnpainted()
		}
		defer t.notifyNavigation()
	case frameLoading, cdpPageNavigatedWithinDocument:
		defer t.notifyNavigation()
	case frameStopped:
		if t.pendingFrameStopLocked() {
			t.mu.Unlock()
			return nil
		}
		defer t.finishUnpainted()
		defer t.notifyNavigation()
		t.info.Loading = false
	case cdpNetworkLoadingFailed:
		if key == t.nav.documentRequest {
			defer t.notifyNavigation()
			// Chromium can abort a document request when it becomes a download.
			t.info.Loading = false
		}
	}
	defer t.mu.Unlock()
	switch e.Method {
	case cdpTargetDetachedFromTarget:
		t.detachFrameLocked(p.SessionID)
	case frameLoading:
		t.startFrameLocked()
	case frameStopped:
		t.nav.awaitingStart = false
		t.queueMetadata()
	case cdpPageFrameNavigated, cdpPageNavigatedWithinDocument:
		t.trackNavigationLocked(e, p)
	case cdpNetworkRequestWillBeSent:
		t.startRequestLocked(sid, key, p)
	case cdpNetworkResponseReceived:
		t.receiveResponseLocked(sid, key, p)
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
		t.finishRequestLocked(key, entry.LogEntry)
		return t.logs.Append(entry.LogEntry)
	}
	return nil
}

func (t *liveTab) receiveResponseLocked(sid, key string, p pageEvent) {
	entry := t.requests[key]
	entry.Kind = logNetwork
	entry.Status = p.Response.Status
	entry.URL = p.Response.URL
	if p.Type == resourceDocument && p.FrameID != "" {
		entry.documentFrame = p.FrameID
	}
	t.requests[key] = entry
	if sid == "" && p.Type == resourceDocument && key == t.nav.documentRequest {
		if entry.Status == 204 {
			t.settleLocked(p.LoaderID, true)
		}
		t.status = entry.Status
	}
}

// Page errors can include URLs and script output. Log only known codes,
// transport errors and command names, even for wrapped errors.
func pageFailure(err error) string {
	if cmd, ok := errors.AsType[*cdp.CommandError](err); ok {
		return cmd.Error()
	}
	for _, known := range []error{
		cdp.ErrDisconnected, cdp.ErrEventOverflow, cdp.ErrFrameTooLarge,
		context.Canceled, context.DeadlineExceeded, os.ErrClosed,
	} {
		if errors.Is(err, known) {
			return known.Error()
		}
	}
	if e, ok := errors.AsType[*Error](driverError(err)); ok {
		return string(e.Code)
	}
	return fmt.Sprintf("%T", err)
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
	if m.closed || m.tabs[t.id] != t || !t.ready || m.stoppingLocked(t) {
		// Open and runtime switches check driverStopped before publishing the tab.
		return
	}
	m.retireFailedTabLocked(life, t)
}

// Reserve the failed tab before the worker exits. Cleanup can wait for the profile lease.
func (m *Manager) retireFailedTabLocked(life context.Context, t *liveTab) {
	t.ready = false
	m.cleanup.Go(func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(life), 10*time.Second)
		defer cancel()
		m.mu.Lock()
		if m.tabs[t.id] != t {
			m.mu.Unlock()
			return
		}
		var err error
		if t.snapshot().Runtime == RuntimeDesktop {
			err = m.desktopDetachedLocked(ctx, t)
		} else {
			err = m.closeTabLocked(ctx, t, CloseCrashed)
		}
		if err != nil {
			slog.WarnContext(ctx, "Cannot retire the failed browser tab.", fieldTabID, t.id, "error", err)
		}
	})
}
