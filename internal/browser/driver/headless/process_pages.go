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

// Chromium can send the attachment before or after the create reply. Match
// both by target ID, even when multiple drivers create pages concurrently.
type pageClaims struct {
	mu       sync.Mutex
	creating int
	pending  map[string]*pageClaim
}

type pageClaim struct {
	ready   chan struct{}
	session string
	created bool
}

func (c *pageClaims) begin() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pending == nil {
		c.pending = make(map[string]*pageClaim)
	}
	c.creating++
}

func (c *pageClaims) finish(id string) *pageClaim {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.creating--
	var claim *pageClaim
	if id != "" {
		claim = c.pending[id]
		if claim == nil {
			claim = &pageClaim{ready: make(chan struct{}), created: true}
			c.pending[id] = claim
		} else {
			claim.created = true
			delete(c.pending, id)
			close(claim.ready)
		}
	}
	if c.creating == 0 {
		// Any remaining early attachments have no matching create reply.
		for target, other := range c.pending {
			if !other.created {
				delete(c.pending, target)
				close(other.ready)
			}
		}
	}
	return claim
}

func (c *pageClaims) attach(id, session string) *pageClaim {
	c.mu.Lock()
	defer c.mu.Unlock()
	if claim := c.pending[id]; claim != nil {
		if claim.created {
			claim.session = session
			delete(c.pending, id)
			close(claim.ready)
		}
		return claim
	}
	if c.creating == 0 {
		return nil
	}
	claim := &pageClaim{ready: make(chan struct{}), session: session}
	c.pending[id] = claim
	return claim
}

func (p *process) createPage(ctx context.Context, params map[string]any) (string, string, error) {
	p.pages.begin()
	var result struct {
		ID string `json:"targetId"`
	}
	if err := p.client.Call(ctx, "", 0, "Target.createTarget", params, &result); err != nil {
		p.pages.finish("")
		return "", "", err
	}
	claim := p.pages.finish(result.ID)
	if claim == nil {
		return "", "", errors.New("missing Chromium page target")
	}
	select {
	case <-claim.ready:
		return result.ID, claim.session, nil
	case <-p.client.Done():
		return result.ID, "", cdp.ErrDisconnected
	case <-ctx.Done():
		p.pages.mu.Lock()
		delete(p.pages.pending, result.ID)
		p.pages.mu.Unlock()
		return result.ID, "", ctx.Err()
	}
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

type pageEvent struct {
	attachment
	claim               *pageClaim
	parent, disposition string
	detached            bool
}

type pageQueue struct {
	pending     []pageEvent
	disposition string
}

func (q *pageQueue) receive(claims *pageClaims, event cdp.Event) {
	switch event.Method {
	case "Page.frameRequestedNavigation":
		// TargetInfo omits disposition. This hint is for diagnostics only.
		var nav struct{ Disposition string }
		if json.Unmarshal(event.Params, &nav) == nil &&
			(nav.Disposition == "newTab" || nav.Disposition == "newWindow") {
			q.disposition = nav.Disposition
		}
	case targetAttachedEvent, targetDetachedEvent:
		item := pageEvent{parent: event.SessionID, detached: event.Method == targetDetachedEvent}
		if json.Unmarshal(event.Params, &item.attachment) != nil || item.Session == "" {
			return
		}
		if !item.detached && item.parent == "" {
			item.disposition, q.disposition = q.disposition, "unknown"
			item.claim = claims.attach(item.Target.ID, item.Session)
		}
		q.pending = append(q.pending, item)
	}
}

// A slow CDP command must never stop the process subscriber. Keep only target
// metadata in pipe order, so an opener always precedes its child.
func (p *process) observePages(ctx context.Context, events <-chan cdp.Event) {
	queue := make(chan pageEvent)
	p.workers.Go(func() { p.assignPages(ctx, queue) })
	defer close(queue)
	q := pageQueue{disposition: "unknown"}
	for events != nil || len(q.pending) != 0 {
		var send chan<- pageEvent
		var next pageEvent
		if len(q.pending) != 0 {
			send, next = queue, q.pending[0]
		}
		select {
		case send <- next:
			q.pending[0] = pageEvent{}
			q.pending = q.pending[1:]
		case event, ok := <-events:
			if !ok {
				events = nil
				continue
			}
			q.receive(&p.pages, event)
		}
	}
}

func (p *process) assignPages(ctx context.Context, queue <-chan pageEvent) {
	owned := make(map[string]string)
	slots := make(chan struct{}, 4)
	for item := range queue {
		if item.detached {
			delete(owned, item.Session)
			continue
		}
		if item.parent != "" {
			if _, known := owned[item.parent]; known {
				owned[item.Session] = item.Target.ID
			}
			continue
		}
		if item.claim != nil {
			<-item.claim.ready
		}
		if item.claim != nil && item.claim.created || hasOpener(owned, item.Target.Opener) {
			owned[item.Session] = item.Target.ID
			continue
		}
		if item.Target.Type == "page" && item.Target.ID != "" {
			slots <- struct{}{}
			p.workers.Go(func() {
				defer func() { <-slots }()
				p.closeUnclaimedPage(ctx, item.attachment, item.disposition)
			})
		}
	}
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
