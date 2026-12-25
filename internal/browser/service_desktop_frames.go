package browser

import (
	"context"
	"log/slog"
)

// Electron runs a frame of another site in its own process, and only a debugger session of that
// frame can read it. The desktop app checks each request itself, so the frame never waits for the
// daemon: a paused frame would stop the page of the operator.
func (t *liveTab) attachDesktopFrames(ctx context.Context, sid string) error {
	return t.driver.Call(ctx, sid, 0, "Target.setAutoAttach", map[string]any{
		"autoAttach": true, "waitForDebuggerOnStart": false, "flatten": true,
		"filter": []map[string]string{{fieldType: targetIFrame}},
	}, nil)
}

// attachDesktopFrame registers a frame that already has its document.
func (t *liveTab) attachDesktopFrame(life context.Context, parent string, p pageEvent) {
	if p.TargetInfo.Type != targetIFrame || p.SessionID == "" || p.TargetInfo.TargetID == "" {
		return
	}
	t.mu.Lock()
	// The debugger can lose the end of an old session when DevTools takes it.
	for old, frame := range t.frames {
		if frame == p.TargetInfo.TargetID {
			t.detachFrameLocked(old)
		}
	}
	t.registerFrameLocked(parent, p)
	// Only the new session gets the end of the document request, and it reports no network activity.
	t.endFrameDocumentLocked(parent, p.TargetInfo.TargetID)
	t.mu.Unlock()
	t.workers.Go(func() {
		ctx, cancel := context.WithTimeout(life, childGuardTimeout)
		defer cancel()
		if err := t.observeDesktopFrame(ctx, p.SessionID); err != nil {
			// The frame can go away at any time. The snapshot names a frame that it cannot read.
			slog.DebugContext(life, "Cannot observe a browser frame.", fieldTabID, t.id, "error", pageFailure(err))
		}
	})
}

// observeDesktopFrame leaves out the network and console domains. The connection to the app carries
// the events of all its pages, and the events of advertisement frames would fill its queue.
func (t *liveTab) observeDesktopFrame(ctx context.Context, sid string) error {
	if err := t.attachDesktopFrames(ctx, sid); err != nil {
		return err
	}
	if err := t.driver.Call(ctx, sid, 0, "Page.enable", nil, nil); err != nil {
		return err
	}
	return t.interceptFileChooser(ctx, sid)
}

// forgetFrames removes the sessions that end when DevTools takes the debugger. The app attaches the
// frames again after DevTools closes.
func (t *liveTab) forgetFrames() {
	t.mu.Lock()
	defer t.mu.Unlock()
	for sid := range t.frameParents {
		t.detachFrameLocked(sid)
	}
}
