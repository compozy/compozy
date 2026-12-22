package headless

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/browser/cdp"
)

type pageClaims struct {
	mu      sync.Mutex
	created map[string]bool
}

func (p *process) createPage(ctx context.Context, params map[string]any) (string, error) {
	// The pipe can deliver the attachment before the create reply. Only the
	// process observer waits for this lock. The CDP reader delivers both.
	p.pages.mu.Lock()
	defer p.pages.mu.Unlock()
	var result struct {
		ID string `json:"targetId"`
	}
	if err := p.client.Call(ctx, "", 0, "Target.createTarget", params, &result); err != nil {
		return "", err
	}
	if result.ID == "" {
		return "", errors.New("missing Chromium page target")
	}
	if p.pages.created == nil {
		p.pages.created = make(map[string]bool)
	}
	p.pages.created[result.ID] = true
	return result.ID, nil
}

func (c *pageClaims) take(id string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	created := c.created[id]
	delete(c.created, id)
	return created
}

func (p *process) closeTarget(ctx context.Context, target string) error {
	return p.client.Call(ctx, "", 0, "Target.closeTarget", map[string]string{"targetId": target}, nil)
}

// Each driver receives its own CDP events. Only the process can reject a
// target that belongs to none of them. Never infer ownership from the profile.
func (p *process) watchPages(ctx context.Context) error {
	events, err := p.client.SubscribeEvents(ctx)
	if err != nil {
		return err
	}
	p.workers.Go(func() { p.observePages(ctx, events) })
	return nil
}

func (p *process) observePages(ctx context.Context, events <-chan cdp.Event) {
	owned := make(map[string]string)
	slots := make(chan struct{}, 4)
	disposition := "unknown"
	for event := range events {
		if event.Method == "Page.frameRequestedNavigation" {
			// TargetInfo omits disposition. This hint is for diagnostics only.
			var nav struct{ Disposition string }
			if json.Unmarshal(event.Params, &nav) == nil &&
				(nav.Disposition == "newTab" || nav.Disposition == "newWindow") {
				disposition = nav.Disposition
			}
			continue
		}
		if a, unclaimed := p.pages.observe(owned, event); unclaimed {
			hint := disposition
			disposition = "unknown"
			slots <- struct{}{}
			p.workers.Go(func() {
				defer func() { <-slots }()
				p.closeUnclaimedPage(ctx, a, hint)
			})
		}
	}
}

func (c *pageClaims) observe(owned map[string]string, event cdp.Event) (attachment, bool) {
	var a attachment
	if event.Method != targetAttachedEvent && event.Method != targetDetachedEvent {
		return a, false
	}
	if json.Unmarshal(event.Params, &a) != nil || a.Session == "" {
		return a, false
	}
	if event.Method == targetDetachedEvent {
		delete(owned, a.Session)
		return a, false
	}
	if event.SessionID != "" {
		if _, known := owned[event.SessionID]; known {
			owned[a.Session] = a.Target.ID
		}
		return a, false
	}
	if c.take(a.Target.ID) || hasOpener(owned, a.Target.Opener) {
		owned[a.Session] = a.Target.ID
		return a, false
	}
	return a, a.Target.Type == "page" && a.Target.ID != ""
}

func hasOpener(owned map[string]string, id string) bool {
	for _, target := range owned {
		if id != "" && id == target {
			return true
		}
	}
	return false
}

func (p *process) closeUnclaimedPage(ctx context.Context, a attachment, disposition string) {
	slog.DebugContext(ctx, "Closing an unclaimed browser target.",
		"type", a.Target.Type, "has_opener", a.Target.Opener != "", "disposition", disposition)
	release := false
	if a.Waiting {
		guard, cancel := context.WithTimeout(ctx, 3*time.Second)
		release = BlockPageExecution(guard, p.client, a.Session) == nil
		cancel()
	}
	closeCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if err := p.closeTarget(closeCtx, a.Target.ID); err != nil {
		if !errors.Is(err, cdp.ErrDisconnected) {
			slog.WarnContext(ctx, "Cannot close an unclaimed browser target.")
		}
		return
	}
	// Chromium can defer the unload until the debugger releases the renderer.
	// A detach can also remove the session before the reply arrives.
	if release {
		err := p.client.Call(closeCtx, a.Session, 0, "Runtime.runIfWaitingForDebugger", nil, nil)
		if err != nil && !errors.Is(err, cdp.ErrDisconnected) && closeCtx.Err() == nil {
			slog.DebugContext(ctx, "The closing browser target did not acknowledge the debugger release.")
		}
	}
}

// FetchRequestPatterns holds each request before Chromium sends it.
func FetchRequestPatterns() []map[string]string {
	return []map[string]string{{"urlPattern": "*", "requestStage": "Request"}}
}

type pageCaller interface {
	Call(context.Context, string, uint64, string, any, any) error
}

// BlockPageExecution isolates a rejected page before its final debugger release.
func BlockPageExecution(ctx context.Context, page pageCaller, sid string) error {
	if err := page.Call(
		ctx,
		sid,
		0,
		"Fetch.enable",
		map[string]any{"patterns": FetchRequestPatterns()},
		nil,
	); err != nil {
		return err
	}
	return page.Call(ctx, sid, 0, "Emulation.setScriptExecutionDisabled", map[string]bool{"value": true}, nil)
}
