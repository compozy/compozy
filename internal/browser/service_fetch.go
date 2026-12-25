package browser

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/compozy/compozy/internal/browser/cdp"
	"github.com/compozy/compozy/internal/browser/driver/headless"
)

// guard prepares the main page, which has an empty session ID, or a popup before its first request.
func (t *liveTab) guard(ctx context.Context, sid, kind string) error {
	if t.snapshot().Runtime != RuntimeDesktop {
		if err := t.guardRequests(ctx, sid, kind); err != nil {
			return err
		}
		if sid == "" {
			// Page.getFrameTree waits for navigation. Never request it while Fetch holds the response.
			var tree mainFrameTree
			if err := t.driver.Call(ctx, "", 0, cdpGetFrameTree, nil, &tree); err != nil {
				return err
			}
			t.mu.Lock()
			t.media.mainFrameID = tree.FrameTree.Frame.ID
			t.nav.reload.current.loader = tree.FrameTree.Frame.LoaderID
			t.mu.Unlock()
		}
	}
	if sid == "" {
		if err := t.enablePage(ctx, ""); err != nil {
			return err
		}
		if t.snapshot().Runtime == RuntimeDesktop {
			if err := t.attachDesktopFrames(ctx, ""); err != nil {
				// The page stays usable. The snapshot names each frame that it cannot read.
				slog.WarnContext(ctx, "Cannot attach the frames of the browser page.", fieldTabID, t.id,
					"error", pageFailure(err))
			}
		}
		return nil
	}
	if err := t.attachChildren(ctx, sid); err != nil {
		return err
	}
	t.startPopup(sid)
	return nil
}

func (t *liveTab) guardRequests(ctx context.Context, sid, kind string) error {
	patterns := headless.FetchRequestPatterns()
	if kind == targetPage || kind == targetIFrame {
		patterns = append(
			patterns,
			map[string]string{"urlPattern": "*", "requestStage": "Response", "resourceType": resourceDocument},
		)
	}
	return t.driver.Call(ctx, sid, 0, "Fetch.enable",
		map[string]any{"patterns": patterns, "handleAuthRequests": true}, nil)
}

func (t *liveTab) attachChildren(ctx context.Context, sid string) error {
	return t.driver.Call(ctx, sid, 0, "Target.setAutoAttach",
		map[string]bool{"autoAttach": true, "waitForDebuggerOnStart": true, "flatten": true}, nil)
}

func (t *liveTab) resumeTarget(ctx context.Context, sid string) error {
	return t.driver.Call(ctx, sid, 0, "Runtime.runIfWaitingForDebugger", nil, nil)
}

// A child can stall in its own renderer. The timeout ends only the guard of that child.
const childGuardTimeout = 30 * time.Second

// attachChild registers a frame before its first event and guards the child outside the event worker.
// The worker must continue to answer the paused requests of the page.
func (t *liveTab) attachChild(life context.Context, parent string, p pageEvent) {
	if t.snapshot().Runtime == RuntimeDesktop {
		t.attachDesktopFrame(life, parent, p)
		return
	}
	sid, kind := p.SessionID, p.TargetInfo.Type
	if kind == targetIFrame {
		t.mu.Lock()
		t.registerFrameLocked(parent, p)
		t.mu.Unlock()
	}
	t.workers.Go(func() {
		ctx, cancel := context.WithTimeout(life, childGuardTimeout)
		defer cancel()
		err := t.guardChild(ctx, sid, kind)
		if err == nil || life.Err() != nil || errors.Is(err, cdp.ErrTargetDetached) {
			return
		}
		// Chromium keeps a child without a complete guard paused, so it cannot send a request.
		slog.WarnContext(life, "Cannot guard a browser child target. It stays paused.", fieldTabID, t.id,
			"target_type", kind, "error", pageFailure(err))
	})
}

func (t *liveTab) registerFrameLocked(parent string, p pageEvent) {
	t.frames[p.SessionID] = p.TargetInfo.TargetID
	if t.frameParents == nil {
		t.frameParents = make(map[string]string)
	}
	t.frameParents[p.SessionID] = parent
}

// guardChild selects the commands that this type of target offers.
func (t *liveTab) guardChild(ctx context.Context, sid, kind string) error {
	// The frame that owns a dedicated worker or a worklet holds the requests of that child.
	inherits := kind == "worker" || kind == "worklet"
	if !inherits {
		if err := t.guardRequests(ctx, sid, kind); err != nil {
			return err
		}
	}
	// A worker that does not offer this command cannot attach a child of its own.
	if err := t.attachChildren(ctx, sid); err != nil && (kind == targetIFrame || !cdp.IsMethodNotFound(err)) {
		return err
	}
	if kind == targetIFrame {
		// These domains only observe the frame. The guard is complete without them.
		if err := t.observeFrame(ctx, sid); err != nil {
			return err
		}
	}
	return t.resumeTarget(ctx, sid)
}

func (t *liveTab) observeFrame(ctx context.Context, sid string) error {
	work, cancel := context.WithTimeout(ctx, childGuardTimeout/2)
	defer cancel()
	err := t.enablePage(work, sid)
	if err == nil {
		t.emulateFrame(work, sid, frameEmulation{})
	}
	if err == nil || ctx.Err() != nil || errors.Is(err, cdp.ErrTargetDetached) {
		return err
	}
	slog.WarnContext(ctx, "Cannot observe a browser frame.", fieldTabID, t.id, "error", pageFailure(err))
	return nil
}
