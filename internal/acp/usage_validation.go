package acp

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"math"

	acpsdk "github.com/coder/acp-go-sdk"
	"github.com/compozy/compozy/internal/redact"
)

func decodeUsageMeta(raw json.RawMessage) map[string]any {
	var meta map[string]any
	if err := json.Unmarshal(redact.ClaimTokensJSON(raw), &meta); err != nil {
		return nil
	}
	return meta
}

func validateContextNumbers(usage TokenUsage) (TokenUsage, []string) {
	var dropped []string
	for _, field := range []struct {
		name    string
		value   **int64
		minimum int64
	}{
		{"used", &usage.ContextUsed, 0},
		{"size", &usage.ContextSize, 1},
		{"input_tokens", &usage.InputTokens, 0},
		{"output_tokens", &usage.OutputTokens, 0},
		{"total_tokens", &usage.TotalTokens, 0},
		{"thought_tokens", &usage.ThoughtTokens, 0},
		{"cache_read_tokens", &usage.CacheReadTokens, 0},
		{"cache_write_tokens", &usage.CacheWriteTokens, 0},
	} {
		if *field.value != nil && **field.value < field.minimum {
			*field.value = nil
			dropped = append(dropped, field.name)
		}
	}
	return usage, dropped
}

func (p *AgentProcess) validatedUsage(usage TokenUsage) TokenUsage {
	validated, dropped := validateContextNumbers(usage)
	if len(dropped) > 0 {
		p.usageRangeWarning.Do(func() {
			p.usageLogger().
				Warn("acp: dropped out-of-range context number", "session_id", p.SessionID, "fields", dropped)
		})
	}
	return validated
}

func (p *AgentProcess) usageLogger() *slog.Logger {
	if p.logger != nil {
		return p.logger
	}
	return slog.Default()
}

// IsTokenUsageSnapshot identifies a full-turn count on both live and recorded events.
func (e AgentEvent) IsTokenUsageSnapshot() bool {
	if e.Type != EventTypeUsage || e.Usage == nil || len(e.Raw) == 0 {
		return false
	}
	var envelope wireSessionUpdateEnvelope
	return json.Unmarshal(e.Raw, &envelope) == nil && envelope.SessionUpdate == sessionUpdateTokenUsage
}

// Each token_usage accounts for new model calls. A usage_update can include a session total,
// which must never be added to this turn. Older prompt responses still replace reported totals.
func (p *AgentProcess) handleModelUsage(active *activePromptState, update *boundSessionUpdate) error {
	notification, err := update.decode()
	if err != nil {
		return err
	}
	call := notification.Update.TokenUsage
	if call == nil || active == nil {
		return nil
	}
	usage, err := active.addModelUsage(call.Usage)
	if err != nil {
		return err
	}
	return p.emitSessionStateEvent(active, update.kind, AgentEvent{
		Type: EventTypeUsage, SessionID: string(notification.SessionId), TurnID: active.id(),
		Timestamp: usage.Timestamp, Usage: &usage, Raw: redact.ClaimTokensJSON(update.raw.Update),
	})
}

func (a *activePromptState) addModelUsage(call acpsdk.Usage) (TokenUsage, error) {
	a.usageMu.Lock()
	defer a.usageMu.Unlock()
	next := a.usage
	first := next.TotalTokens == nil
	for _, field := range []struct {
		total **int64
		delta *uint64
	}{
		{&next.TotalTokens, &call.TotalTokens},
		{&next.InputTokens, call.InputTokens},
		{&next.OutputTokens, call.OutputTokens},
		{&next.ThoughtTokens, call.ThoughtTokens},
		{&next.CacheReadTokens, call.CachedReadTokens},
		{&next.CacheWriteTokens, call.CachedWriteTokens},
	} {
		// An incomplete breakdown cannot describe the full turn.
		if field.delta == nil || (!first && *field.total == nil) {
			*field.total = nil
			continue
		}
		var prior int64
		if *field.total != nil {
			prior = **field.total
		}
		delta := *field.delta
		if delta > math.MaxInt64 || prior > math.MaxInt64-int64(delta) {
			return TokenUsage{}, fmt.Errorf("acp: the token count exceeds the range for turn %q", a.turnID)
		}
		*field.total = new(prior + int64(delta))
	}
	next.TurnID, next.Timestamp = a.turnID, timeNowUTC()
	a.usage = next
	return next, nil
}
