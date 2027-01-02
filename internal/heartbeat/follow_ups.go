package heartbeat

import (
	"context"
	"encoding/json/v2"
	"sync"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/followups"
	"github.com/compozy/compozy/internal/telemetry"
	"github.com/compozy/compozy/internal/tools"
	"go.opentelemetry.io/otel/metric"
)

type FollowUpToolCatalog interface {
	List(context.Context, tools.Scope) ([]tools.ToolView, error)
}

// FollowUpReads lives only while the check owns its child session.
type FollowUpReads struct {
	Rules       []RequiredReadSpec
	mu          sync.Mutex
	messages    map[int64][]followups.Proof
	unavailable map[string]string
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

// Bind against the current main session before exposing read arguments to the check.
func (r *FollowUpReads) bind(ctx context.Context, catalog FollowUpToolCatalog, instance *agentinstance.Instance) {
	if len(r.Rules) == 0 {
		return
	}
	var views []tools.ToolView
	var err error
	if catalog != nil {
		views, err = catalog.List(ctx, tools.Scope{
			ProfileID: instance.ProfileID, WorkspaceID: instance.WorkspaceID,
			SessionID: instance.MainSessionID, AgentName: instance.AgentName,
		})
	}
	r.unavailable = make(map[string]string)
	compatible := r.Rules[:0]
	for _, rule := range r.Rules {
		switch {
		case err != nil:
			r.unavailable[rule.ID] = "tool_error"
		case supportsFollowUpRead(views, rule):
			compatible = append(compatible, rule)
		default:
			r.unavailable[rule.ID] = followups.UnverifiedRead
		}
	}
	r.Rules = compatible
}

func supportsFollowUpRead(views []tools.ToolView, rule RequiredReadSpec) bool {
	for index := range views {
		d := &views[index].Descriptor
		if !rule.MatchesTool(string(d.ID)) || tools.AccessOf(*d) != tools.AccessRead {
			continue
		}
		var schema struct {
			Properties map[string]struct {
				Type string `json:"type"`
			} `json:"properties"`
		}
		if json.Unmarshal(d.InputSchema, &schema) != nil {
			return false
		}
		for key := range rule.ExpectedArgs {
			if schema.Properties[key].Type != "string" {
				return false
			}
		}
		return true
	}
	return false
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
) *followups.Check {
	c := &followups.Check{Item: i}
	if !i.Bound() {
		return c
	}
	if reason := r.unavailable[i.Key()]; reason != "" {
		c.Error = reason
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
		c.Error = followups.UnverifiedRead
		for _, call := range calls {
			if unsatisfiedReason(rule, []agentinstance.CheckInToolCall{call}, evidence) != "" {
				continue
			}
			if messages, ok := r.messages[call.Seq]; ok && validProofs(i, messages) {
				c.Messages = append(c.Messages, messages...)
				c.Error = ""
			}
		}
	}
	return c
}

func validProofs(i followups.Item, messages []followups.Proof) bool {
	if i.EvidenceAfter == nil || i.Person == "" {
		return false
	}
	for _, p := range messages {
		if p.ID == "" || len(p.ID) > 512 || p.Account == "" || p.Person == "" ||
			p.Timestamp.IsZero() || p.Sent == p.Received ||
			i.SourceRef != "" && p.ThreadID == "" || i.SourceRef == "" && p.Subject == "" {
			return false
		}
	}
	return true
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
		checks = append(checks, *target.FollowUpReads.check(i, calls, out.ReadEvidence))
	}
	return checks
}

// Count new answers only after commit. A repeated read or a status change is not another answer.
func recordFollowUpAnswers(ctx context.Context, checks []followups.Check, changed []followups.Item) {
	if len(changed) == 0 {
		return
	}
	counter, err := telemetry.Meter(telemetry.ScopeObserve).Int64Counter(telemetry.MetricFollowUpAnswers)
	if err != nil || !counter.Enabled(ctx) {
		return
	}
	previous := make(map[string]string, len(checks))
	for index := range checks {
		item := &checks[index].Item
		previous[item.ID] = item.AnswerMessageID
	}
	for _, item := range changed {
		if item.AnswerMessageID != "" && item.AnswerMessageID != previous[item.ID] {
			counter.Add(ctx, 1, metric.WithAttributes(telemetry.AttrOutcome.String(item.AnswerVerdict)))
		}
	}
}
