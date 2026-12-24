package session

import (
	"context"
	"fmt"
	"slices"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

const (
	// replayCopyPage is the number of events in each read of older tool outputs.
	replayCopyPage = 64
	// replayQuoteGrowth is the largest growth of a message when slash commands are quoted: a
	// one-byte slash becomes a slash and a three-byte word joiner.
	replayQuoteGrowth = 4
)

// keepsReplacedToolResult reports whether the final bound can keep a message whose output was
// replaced with a duplicate marker. Only that marker shows the number of older copies.
func keepsReplacedToolResult(messages, pruned []transcript.Message, budget replayBudget) bool {
	replaced := transcript.ReplacedToolResults(messages)
	if len(replaced) == 0 {
		return false
	}
	return slices.Max(replaced) >= oldestKeepableMessage(pruned, budget)
}

// oldestKeepableMessage returns a lower limit for the first message that the final bound keeps. A
// message that the message cap can change can shrink to its identity, so it counts as empty.
func oldestKeepableMessage(messages []transcript.Message, budget replayBudget) int {
	empty := replayMessageBytes(transcript.Message{})
	free := budget.MaxBytes
	for index, message := range slices.Backward(messages) {
		size := replayMessageBytes(message)
		if size > budget.MaxMessageBytes/replayQuoteGrowth {
			size = empty
		}
		if free -= size; free < 0 {
			return index + 1
		}
	}
	return 0
}

// countToolResultCopies reads the payloads of older in pages, and then applies the complete tail.
func countToolResultCopies(
	ctx context.Context, recorder EventReadCloser, copies *transcript.ToolResultCopies,
	older, tail []store.SessionEvent,
) error {
	for page := range slices.Chunk(older, replayCopyPage) {
		if !slices.ContainsFunc(page, func(event store.SessionEvent) bool {
			return event.Type == acp.EventTypeToolCall || event.Type == acp.EventTypeToolResult
		}) {
			continue
		}
		// This read has no type filter on purpose. With one, SQLite selects the type index and visits
		// every tool event of the ledger for each page.
		rows, err := recorder.Query(ctx, store.EventQuery{
			Archive: store.EventArchiveUnarchived, Forward: true,
			AfterSequence: page[0].Sequence - 1, BeforeSequence: page[len(page)-1].Sequence + 1,
		})
		if err != nil {
			return fmt.Errorf("session: read older tool outputs: %w", err)
		}
		if err := copies.Add(ctx, rows); err != nil {
			return err
		}
	}
	return copies.Add(ctx, tail)
}
