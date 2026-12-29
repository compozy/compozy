package session

import (
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/redact"
)

const (
	promptChunkCoalesceInterval = 25 * time.Millisecond
	promptChunkCoalesceMaxBytes = 256 * 1024
	promptEventBatchMaxEvents   = 64
)

type promptChunkCoalescer struct {
	pending        *promptChunkPending
	replyRedaction redact.RegisteredTextStream
	replyAt        time.Time
	lastText       time.Time
}

type promptChunkPending struct {
	events     []acp.AgentEvent
	totalBytes int
	deadline   time.Time
	leading    bool
	timer      *time.Timer
}

func (c *promptChunkCoalescer) hasPending() bool {
	return c != nil && c.pending != nil
}

func (c *promptChunkCoalescer) redactReply(event acp.AgentEvent) acp.AgentEvent {
	deltaType, endsMessage := promptMessageEvent(event.Type)
	switch {
	case deltaType == hookMessageDeltaTypeText:
		if event.ParentToolCallID() != "" {
			c.finishReply()
			return event
		}
		c.replyAt = event.Timestamp
		if text := c.replyRedaction.Append(event.Text); text != event.Text {
			event.Text = text
			event.Raw = nil
		}
	case endsMessage || deltaType == hookMessageDeltaTypeThought:
		c.finishReply()
	}
	return event
}

func (c *promptChunkCoalescer) finishReply() {
	if text := c.replyRedaction.Finish(); text != "" {
		c.append(acp.AgentEvent{Type: acp.EventTypeAgentMessage, Text: text, Timestamp: c.replyAt}, false)
	}
}

func (c *promptChunkCoalescer) append(event acp.AgentEvent, runtimeEvent bool) bool {
	if c == nil || runtimeEvent || event.Type == acp.EventTypeCompaction ||
		isPromptTerminalEvent(event.Type) || isPromptAttentionEvent(event.Type) {
		return false
	}
	now := time.Now()
	if c.pending == nil {
		c.pending = &promptChunkPending{deadline: now.Add(promptChunkCoalesceInterval)}
	}
	if event.Text != "" && (event.Type == acp.EventTypeAgentMessage || event.Type == acp.EventTypeThought) {
		if c.lastText.IsZero() || now.Sub(c.lastText) >= promptChunkCoalesceInterval {
			c.pending.leading = true
		}
		c.lastText = now
	}
	c.pending.events = append(c.pending.events, event)
	c.pending.totalBytes += len(event.Text)
	return true
}

func isPromptAttentionEvent(eventType string) bool {
	switch eventType {
	case acp.EventTypePermission, acp.EventTypeClarify:
		return true
	default:
		return false
	}
}

func (c *promptChunkCoalescer) take() ([]acp.AgentEvent, bool) {
	if c == nil || c.pending == nil {
		return nil, false
	}
	pending := c.pending
	if pending.timer != nil {
		pending.timer.Stop()
	}
	c.pending = nil
	return pending.events, true
}

func (c *promptChunkCoalescer) shouldFlush() bool {
	if c == nil || c.pending == nil {
		return false
	}
	return len(c.pending.events) >= promptEventBatchMaxEvents ||
		c.pending.totalBytes >= promptChunkCoalesceMaxBytes
}

// wait preserves a fixed deadline for the batch. At the leading edge, take
// already buffered chunks together but never wait for the next source event.
func (p *promptChunkPending) wait(buffered int) (due <-chan time.Time, flush bool) {
	if p == nil {
		return nil, false
	}
	remaining := time.Until(p.deadline)
	if remaining <= 0 || p.leading && buffered == 0 {
		return nil, true
	}
	if p.leading {
		return nil, false
	}
	if p.timer == nil {
		p.timer = time.NewTimer(remaining)
	}
	return p.timer.C, false
}
