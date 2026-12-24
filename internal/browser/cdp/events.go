package cdp

import "context"

const ScreencastFrameEvent = "Page.screencastFrame"

type eventFilter struct {
	session, method string
	latest          bool
}

// SubscribeLatest keeps only the newest event of one session and method.
func (c *Client) SubscribeLatest(ctx context.Context, sessionID, method string) (<-chan Event, error) {
	return c.subscribe(ctx, eventFilter{session: sessionID, method: method, latest: true}, 1)
}

// SubscribeEvents fails closed on overflow. Dropping a paused target can bypass a guard.
func (c *Client) SubscribeEvents(ctx context.Context) (<-chan Event, error) {
	return c.subscribe(ctx, eventFilter{}, 256)
}

func (c *Client) subscribe(ctx context.Context, filter eventFilter, size int) (<-chan Event, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err != nil {
		return nil, c.err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	ch := make(chan Event, size)
	c.subscribers[ch] = filter
	context.AfterFunc(ctx, func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		if _, ok := c.subscribers[ch]; ok {
			delete(c.subscribers, ch)
			close(ch)
		}
	})
	return ch, nil
}

// EventOrder reports the last event received across both subscription types.
func (c *Client) EventOrder() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.eventOrder
}

// A picture never consumes a slot reserved for ordered target and guard events.
// The read loop is the sole sender. Cancellation closes channels under the same lock.
func (c *Client) publishLocked(e Event) error {
	c.eventOrder++
	e.Order = c.eventOrder
	for ch, filter := range c.subscribers {
		if filter.latest {
			if filter.session != e.SessionID || filter.method != e.Method {
				continue
			}
			select {
			case <-ch:
			default:
			}
			ch <- e
			continue
		}
		if e.Method == ScreencastFrameEvent {
			continue
		}
		select {
		case ch <- e:
		default:
			return ErrEventOverflow
		}
	}
	return nil
}
