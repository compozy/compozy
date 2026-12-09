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
}

type promptChunkPending struct {
	events     []acp.AgentEvent
	totalBytes int
}

func (c *promptChunkCoalescer) hasPending() bool {
	return c != nil && c.pending != nil
}

func (c *promptChunkCoalescer) redactReply(event acp.AgentEvent) acp.AgentEvent {
	switch event.Type {
	case acp.EventTypeAgentMessage:
		if event.ParentToolCallID() != "" {
			c.finishReply()
			return event
		}
		c.replyAt = event.Timestamp
		if text := c.replyRedaction.Append(event.Text); text != event.Text {
			event.Text = text
			event.Raw = nil
		}
	case acp.EventTypeUsage, acp.EventTypeRuntimeProgress, acp.EventTypeRuntimeWarning,
		acp.EventTypeNativeTask, acp.EventTypeAvailableCommands:
		// Observations can arrive between chunks of the same reply.
	default:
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
	if c.pending == nil {
		c.pending = &promptChunkPending{
			events:     []acp.AgentEvent{event},
			totalBytes: len(event.Text),
		}
		return true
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
