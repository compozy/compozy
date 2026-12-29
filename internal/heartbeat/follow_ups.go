package heartbeat

import (
	"context"
	"encoding/json/v2"
	"sync"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/followups"
	"github.com/compozy/compozy/internal/tools"
)

// FollowUpReads lives only while the check owns its child session.
type FollowUpReads struct {
	Rules    []RequiredReadSpec
	mu       sync.Mutex
	messages map[int64][]followups.Proof
}

func newFollowUpReads(items []followups.Item) *FollowUpReads {
	r := &FollowUpReads{messages: map[int64][]followups.Proof{}}
	for _, i := range items {
		if !i.Bound() {
			continue
		}
		args := map[string]string{"account": i.SourceAccount}
		if i.SourceRef != "" {
			args["thread_id"] = i.SourceRef
		} else {
			args["subject"] = i.Subject
		}
		r.Rules = append(r.Rules, RequiredReadSpec{ID: i.Key(), Tool: i.SourceTool, ExpectedArgs: args})
	}
	return r
}
func (r *FollowUpReads) Observe(seq int, result tools.ToolResult) {
	if result.Truncated {
		return
	}
	data := result.Structured
	if len(data) == 0 && len(result.Content) == 1 {
		data = []byte(result.Content[0].Text)
	}
	var envelope struct {
		Messages []followups.Proof `json:"messages"`
		Items    []followups.Proof `json:"items"`
	}
	if json.Unmarshal(data, &envelope) != nil {
		return
	}
	messages := envelope.Messages
	if messages == nil {
		messages = envelope.Items
	}
	if messages == nil {
		var p followups.Proof
		if json.Unmarshal(data, &p) != nil || p.ID == "" {
			return
		}
		messages = []followups.Proof{p}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.messages[int64(seq)] = messages
}

func (r *FollowUpReads) check(
	i followups.Item,
	calls []agentinstance.CheckInToolCall,
	evidence []ReadEvidence,
) followups.Check {
	c := followups.Check{Item: i}
	if !i.Bound() {
		return c
	}
	c.Error = "missing_call"
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, rule := range r.Rules {
		if rule.ID != i.Key() {
			continue
		}
		c.Error = unsatisfiedReason(rule, calls, evidence)
		if c.Error != "" {
			return c
		}
		c.Error = "unverified_read"
		for _, call := range calls {
			if unsatisfiedReason(rule, []agentinstance.CheckInToolCall{call}, evidence) != "" {
				continue
			}
			if messages, ok := r.messages[call.Seq]; ok {
				c.Messages = append(c.Messages, messages...)
				c.Error = ""
			}
		}
	}
	return c
}

func (s *CheckService) followUpChecks(
	ctx context.Context,
	target *CheckTarget,
	occurrence string,
	items []followups.Item,
	out TriageOutcome,
) []followups.Check {
	if target.Preview || len(items) == 0 {
		return nil
	}
	var calls []agentinstance.CheckInToolCall
	if reader, ok := s.store.(callReader); ok && len(target.FollowUpReads.Rules) > 0 {
		rows, err := reader.CheckInToolCalls(ctx, target.Instance.ID, occurrence)
		if err == nil {
			calls = rows
		}
	}
	checks := make([]followups.Check, 0, len(items))
	for _, i := range items {
		checks = append(checks, target.FollowUpReads.check(i, calls, out.ReadEvidence))
	}
	return checks
}

// AfterTurn joins background work to the check service's shutdown lifetime.
func (s *CheckService) AfterTurn(run func(context.Context)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.closed {
		s.wg.Go(func() { run(s.ctx) })
	}
}
