package browser

import (
	"context"

	"github.com/compozy/compozy/internal/browser/driver/headless"
)

func (t *liveTab) guard(ctx context.Context, sid, kind string) error {
	call := func(method string, params any) error { return t.driver.Call(ctx, sid, 0, method, params, nil) }
	runtime := t.snapshot().Runtime
	if runtime != RuntimeDesktop {
		patterns := headless.FetchRequestPatterns()
		if kind == targetPage || kind == targetIFrame {
			patterns = append(
				patterns,
				map[string]string{"urlPattern": "*", "requestStage": "Response", "resourceType": resourceDocument},
			)
		}
		if err := call("Fetch.enable", map[string]any{"patterns": patterns, "handleAuthRequests": true}); err != nil {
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
