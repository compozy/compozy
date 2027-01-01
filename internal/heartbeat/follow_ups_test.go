package heartbeat

import (
	"context"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/followups"
	"github.com/compozy/compozy/internal/tools"
)

type followUpCatalog []tools.ToolView

func (c followUpCatalog) List(context.Context, tools.Scope) ([]tools.ToolView, error) { return c, nil }

func TestFollowUpReads(t *testing.T) {
	t.Parallel()
	t.Run("Should require the exact successful gateway call and complete evidence [UT-011]", func(t *testing.T) {
		now := time.Date(2026, 12, 29, 16, 0, 0, 0, time.UTC)
		item := followups.Item{
			ID:                 "i",
			EvidenceAfter:      new(now.Add(-time.Hour)),
			Kind:               "reply",
			State:              "open",
			SourceAccount:      "work",
			SourceRef:          "thread",
			SourceTool:         "mcp__mail__read",
			Person:             "Bruno",
			DueAt:              &now,
			DeadlineGeneration: 1,
		}
		reads := newFollowUpReads([]followups.Item{item})
		if len(reads.Rules) != 1 || reads.Rules[0].ExpectedArgs["thread_id"] != "thread" ||
			reads.Rules[0].ExpectedArgs["account"] != "work" {
			t.Fatal(reads.Rules)
		}
		// The mail connector fixture exposes threadId without an account argument.
		catalog := followUpCatalog{{Descriptor: tools.Descriptor{
			ID: tools.ToolID(item.SourceTool), ReadOnly: true, Risk: tools.RiskRead,
			InputSchema: []byte(`{"type":"object","properties":{"threadId":{"type":"string"}}}`),
		}}}
		unsupported := newFollowUpReads([]followups.Item{item})
		unsupported.bind(t.Context(), catalog, &agentinstance.Instance{})
		check := unsupported.check(item, nil, nil)
		if got, nudge := check.Settle(now, nil); len(unsupported.Rules) != 0 ||
			got.LastCheckError != followups.UnverifiedRead || !nudge || got.State != "open" {
			t.Fatalf("unsupported connector: %+v, nudge=%t", got, nudge)
		}
		catalog[0].Descriptor.InputSchema = []byte(
			`{"type":"object","properties":{"thread_id":{"type":"string"},"account":{"type":"string"}}}`,
		)
		reads.bind(t.Context(), catalog, &agentinstance.Instance{})
		calls := []agentinstance.CheckInToolCall{
			{
				Seq:            1,
				ToolID:         item.SourceTool,
				MatchedReadIDs: []string{item.Key()},
				Access:         "read",
				Decision:       "allowed",
				Outcome:        "ok",
			},
		}
		evidence := []ReadEvidence{
			{
				CallSeq:     1,
				ReadID:      item.Key(),
				ToolID:      item.SourceTool,
				Complete:    true,
				ResourceRef: "thread",
				Summary:     "One reply",
			},
		}
		result := tools.ToolResult{
			Structured: []byte(
				`{"messages":[{"id":"proof","timestamp":"2026-12-29T15:30:00Z","account":"work",` +
					`"thread_id":"thread","person":"Bruno","received":true,"attachments":["unrelated.png"]}]}`,
			),
		}
		reads.Observe(2, result)
		if c := reads.check(item, calls, evidence); c.Error != "unverified_read" {
			t.Fatal(c)
		}
		reads.Observe(1, tools.ToolResult{Structured: []byte(`{"messages":[{"id":"old","from":"Bruno"}]}`)})
		if c := reads.check(item, calls, evidence); c.Error != followups.UnverifiedRead {
			t.Fatal(c)
		}
		reads.Observe(1, result)
		if got, nudge := reads.check(item, calls, evidence).
			Settle(now, nil); nudge ||
			got.ClosedReason != "message:proof" {
			t.Fatal(got)
		}
		promise := item
		promise.Kind, promise.Title, promise.Subject = "commitment", "Enviar o contrato", "Contrato"
		const sent = `{"id":"sent","timestamp":"2026-12-29T15:30:00Z","account":"work",` +
			`"thread_id":"thread","person":"Bruno","sent":true,"subject":"Contrato",`
		reads.Observe(1, tools.ToolResult{Structured: []byte(sent + `"body":"Thanks!"}`)})
		if got, nudge := reads.check(promise, calls, evidence).Settle(now, nil); !nudge || got.State != "open" {
			t.Fatal(got)
		}
		reads.Observe(1, tools.ToolResult{Structured: []byte(sent + `"attachments":[{"filename":"contrato.pdf"}]}`)})
		if got, nudge := reads.check(promise, calls, evidence).Settle(now, nil); nudge ||
			got.ClosedReason != "message:sent" {
			t.Fatal(got)
		}
		t.Run("Should preserve malformed text and still send the nudge [UT-002]", func(t *testing.T) {
			t.Parallel()
			approval := item
			approval.Expects = followups.Approval
			const base = `{"id":"reply","timestamp":"2026-12-29T15:30:00Z","account":"work",` +
				`"thread_id":"thread","person":"Bruno","received":true,"snippet":"Approved"`
			local := newFollowUpReads([]followups.Item{approval})
			verified := []agentinstance.CheckInToolCall{{
				Seq: 1, ToolID: approval.SourceTool, MatchedReadIDs: []string{approval.Key()},
				Access: "read", Decision: "allowed", Outcome: "ok",
			}}
			for _, extra := range []string{`,"text":42`, `,"text":{"value":"Approved"}`, `,"body":false`, ""} {
				local.Observe(1, tools.ToolResult{Structured: []byte(`{"messages":[` + base + extra + `}]}`)})
				got, nudge := local.check(approval, verified, evidence).Settle(now, nil)
				if !nudge || got.SourceFailed() || got.State != "open" || got.AnswerMessageID != "reply" ||
					got.LastCheckError != followups.AnswerUnreadable || got.AnswerText != "" {
					t.Fatal(got)
				}
			}
			local.Observe(1, tools.ToolResult{Structured: []byte(base + `,"text":123,"body":"Aprovado"}`)})
			if got, nudge := local.check(approval, verified, evidence).Settle(now, nil); nudge || got.State != "done" {
				t.Fatal(got)
			}
		})
		calls[0].Outcome = "error"
		if c := reads.check(item, calls, evidence); c.Error != "tool_error" {
			t.Fatal(c)
		}
	})
}
