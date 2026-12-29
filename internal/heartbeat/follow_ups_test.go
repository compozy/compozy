package heartbeat

import (
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/followups"
	"github.com/compozy/compozy/internal/tools"
)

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
				`{"messages":[{"id":"proof","timestamp":"2026-12-29T15:30:00Z","account":"work","thread_id":"thread","person":"Bruno","received":true}]}`,
			),
		}
		reads.Observe(2, result)
		if c := reads.check(item, calls, evidence); c.Error != "unverified_read" {
			t.Fatal(c)
		}
		reads.Observe(1, result)
		if got, nudge := reads.check(item, calls, evidence).
			Settle(now, nil); nudge ||
			got.ClosedReason != "message:proof" {
			t.Fatal(got)
		}
		calls[0].Outcome = "error"
		if c := reads.check(item, calls, evidence); c.Error != "tool_error" {
			t.Fatal(c)
		}
	})
}
