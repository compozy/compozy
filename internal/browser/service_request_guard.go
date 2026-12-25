package browser

import (
	"context"
	"log/slog"
	"time"
)

const (
	requestTimeout        = 32 * time.Second
	resourceChecksPerTab  = 8
	waitingResourceChecks = 256
)

func (p pageEvent) navigationRequest() NavigationRequest {
	return NavigationRequest{
		URL:          p.Request.URL,
		ResourceType: p.ResourceType,
		TopLevel:     p.ResourceType == resourceDocument,
		IsRedirect:   p.RedirectedRequestID != "",
	}
}

// startResourceCheck lets a hook check an image, a script or another resource beside the event worker. One page
// can load hundreds of them, and a hook can start a process for each one. Documents stay in the event worker.
// The result is false when the event worker must check the request, so its queue keeps the limit of the tab.
func (t *liveTab) startResourceCheck(life context.Context, cfg *ServiceConfig, e CDPEvent, p pageEvent) bool {
	if p.ResourceType == resourceDocument || cfg.PreNavigate == nil || cfg.Runtime.Policy == nil {
		return false
	}
	// The page can navigate before the check starts, and the hook must receive the address that sent the request.
	req := t.describeNavigation(p.navigationRequest())
	if _, hook := cfg.Runtime.Policy(req.Actor.ProfileID, req.Actor.WorkspaceID); hook.Name == "" {
		return false
	}
	if t.resourceChecks == nil {
		checks := make(chan func(), waitingResourceChecks)
		for range resourceChecksPerTab {
			t.workers.Go(func() { runResourceChecks(life, checks) })
		}
		t.resourceChecks = checks
	}
	select {
	case t.resourceChecks <- func() {
		ctx, stop := context.WithTimeout(life, requestTimeout)
		defer stop()
		if err := t.answerRequest(ctx, cfg, e.SessionID, p, req); err != nil {
			t.continuesAfter(life, e, err)
		}
	}:
		return true
	default:
		return false
	}
}

func runResourceChecks(life context.Context, checks <-chan func()) {
	for {
		select {
		case <-life.Done():
			return
		case check := <-checks:
			check()
		}
	}
}

// continuesAfter ends the tab after an event error that its page cannot survive.
func (t *liveTab) continuesAfter(life context.Context, e CDPEvent, err error) bool {
	if t.survives(life, e, err) {
		return true
	}
	cause := pageFailure(err)
	if life.Err() == nil {
		slog.WarnContext(
			life,
			"Cannot process the browser event.",
			fieldTabID,
			t.id,
			"method",
			e.Method,
			"error",
			cause,
		)
	}
	t.failEventWorker(life, cause)
	return false
}

func (t *liveTab) continueRequest(ctx context.Context, cfg *ServiceConfig, sid string, p pageEvent) error {
	return t.answerRequest(ctx, cfg, sid, p, t.describeNavigation(p.navigationRequest()))
}

func (t *liveTab) answerRequest(
	ctx context.Context,
	cfg *ServiceConfig,
	sid string,
	p pageEvent,
	req NavigationRequest,
) error {
	method := "Fetch.continueRequest"
	args := map[string]string{fieldRequestID: p.RequestID}
	denied := false
	if err := t.decideNavigation(ctx, cfg, req); err != nil {
		t.mu.Lock()
		t.refused++
		denied = t.mainDocumentLocked(sid, p.ResourceType, p.FrameID)
		main := denied && p.FrameID != ""
		if denied {
			t.blocked++
		}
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
	if denied && t.snapshot().OpenerTabID != "" {
		t.retirePopupAt(CloseBlocked, req.URL)
	}
	return err
}
