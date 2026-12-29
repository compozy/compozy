package main

import (
	"context"
	"encoding/json"
	"fmt"

	acpsdk "github.com/coder/acp-go-sdk"
	"github.com/compozy/compozy/internal/testutil/acpmock"
)

func promptResponseUsage(turn acpmock.TurnFixture) *acpsdk.Usage {
	if turn.Usage == nil {
		return nil
	}
	totalTokens := turn.Usage.InputTokens + turn.Usage.OutputTokens
	if turn.Usage.TotalTokens != nil {
		totalTokens = *turn.Usage.TotalTokens
	}
	// TurnUsage.Validate rejects negative counts and overflow before the driver starts.
	if totalTokens < 0 {
		return nil
	}
	count := func(n *int) *uint64 {
		if n == nil {
			return nil
		}
		value := *n
		if value < 0 {
			return nil
		}
		return new(uint64(value))
	}
	return &acpsdk.Usage{
		CachedReadTokens:  count(turn.Usage.CacheReadTokens),
		CachedWriteTokens: count(turn.Usage.CacheWriteTokens),
		InputTokens:       count(&turn.Usage.InputTokens),
		OutputTokens:      count(&turn.Usage.OutputTokens),
		TotalTokens:       uint64(totalTokens),
	}
}

// Send the malformed fixture through the fault injector. The typed SDK cannot encode negative counts.
func (a *mockAgent) sendInvalidUsage(ctx context.Context, sessionID string, usage acpmock.UsageUpdate) error {
	update := map[string]any{"sessionUpdate": "usage_update", "used": usage.Used, "size": usage.Size}
	if len(usage.Meta) > 0 {
		update["_meta"] = usage.Meta
	}
	frame, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"method":  acpsdk.ClientMethodSessionUpdate,
		"params":  map[string]any{"sessionId": sessionID, "update": update},
	})
	if err != nil {
		return fmt.Errorf("encode invalid usage update: %w", err)
	}
	if err := a.performDriverControl(ctx, acpmock.DriverControlStep{
		Action: acpmock.DriverControlWriteRawJSONRPC, RawJSONRPC: string(frame),
	}); err != nil {
		return fmt.Errorf("send invalid usage update: %w", err)
	}
	return nil
}
