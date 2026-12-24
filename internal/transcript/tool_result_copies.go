package transcript

import (
	"context"
	"crypto/sha256"
	"strconv"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
)

// ToolResultDigest identifies one tool output for duplicate detection.
type ToolResultDigest [sha256.Size]byte

// ToolResultCopies counts tool outputs in events that arrive in pages. It keeps digests and not
// outputs, so the size of the ledger does not set its memory use.
type ToolResultCopies struct {
	counts map[ToolResultDigest]int
	calls  map[string]*toolResultCopy
}

type toolResultCopy struct {
	name   string
	failed bool
	size   int
	body   ToolResultDigest
}

// NewToolResultCopies counts the results in complete, and selects the calls whose results Add counts.
// The selected messages need only their identity.
func NewToolResultCopies(complete, selected []Message) *ToolResultCopies {
	copies := &ToolResultCopies{counts: make(map[ToolResultDigest]int), calls: make(map[string]*toolResultCopy)}
	for i := range complete {
		if digest, ok := toolResultDigest(&complete[i]); ok {
			copies.counts[digest]++
		}
	}
	for i := range selected {
		if selected[i].Role == RoleToolResult {
			copies.calls[selected[i].ID] = &toolResultCopy{}
		}
	}
	return copies
}

// Add applies events in sequence order. A later result of a call replaces its output, as in Assemble.
func (c *ToolResultCopies) Add(ctx context.Context, events []store.SessionEvent) error {
	for i := range events {
		if err := ctx.Err(); err != nil {
			return err
		}
		if events[i].Type != acp.EventTypeToolCall && events[i].Type != acp.EventTypeToolResult {
			continue
		}
		parsed := parseEvent(events[i])
		if parsed.Type != acp.EventTypeToolResult {
			continue
		}
		call, ok := c.calls[toolLifecycleKey(parsed)]
		if !ok {
			continue
		}
		call.name = firstNonEmpty(call.name, parsed.ToolName)
		call.failed = call.failed || parsed.ToolError
		call.size = toolResultSize(parsed.ToolResult)
		call.body = toolResultBodyDigest(parsed.ToolResult)
	}
	return nil
}

// Counts returns the number of copies of each output that Prune can replace.
func (c *ToolResultCopies) Counts() map[ToolResultDigest]int {
	for _, call := range c.calls {
		if call.size >= minPrunableResultBytes {
			c.counts[combineToolResultDigest(call.name, call.failed, call.body)]++
		}
	}
	c.calls = nil
	return c.counts
}

// ReplacedToolResults returns the index of each message whose output Prune replaces with a
// reference to a newer copy.
func ReplacedToolResults(messages []Message) []int {
	var replaced []int
	for _, indices := range duplicateToolResults(messages) {
		replaced = append(replaced, indices[:len(indices)-1]...)
	}
	return replaced
}

// duplicateToolResults groups the messages that have the same output, in message order.
func duplicateToolResults(messages []Message) map[ToolResultDigest][]int {
	groups := make(map[ToolResultDigest][]int)
	for i := range messages {
		if digest, ok := toolResultDigest(&messages[i]); ok {
			groups[digest] = append(groups[digest], i)
		}
	}
	for digest, indices := range groups {
		if len(indices) < 2 {
			delete(groups, digest)
		}
	}
	return groups
}

func toolResultDigest(message *Message) (ToolResultDigest, bool) {
	if message.Role != RoleToolResult || toolResultSize(message.ToolResult) < minPrunableResultBytes {
		return ToolResultDigest{}, false
	}
	return combineToolResultDigest(
		message.ToolName, message.ToolError, toolResultBodyDigest(message.ToolResult),
	), true
}

func combineToolResultDigest(name string, failed bool, body ToolResultDigest) ToolResultDigest {
	return sha256.Sum256([]byte(strconv.Quote(name) + "\x00" + strconv.FormatBool(failed) + "\x00" + string(body[:])))
}
