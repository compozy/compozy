package followups

import (
	"errors"
	"testing"
	"time"
)

func TestAccept(t *testing.T) {
	t.Parallel()
	for _, zone := range []string{"America/Sao_Paulo", "Asia/Tokyo"} {
		t.Run("Should preserve the local deadline in "+zone+" [UT-010]", func(t *testing.T) {
			loc, err := time.LoadLocation(zone)
			if err != nil {
				t.Fatal(err)
			}
			now := time.Date(2026, 12, 30, 23, 30, 0, 0, loc)
			for _, date := range []string{"tomorrow", "tomorrow at 9"} {
				quote := "I will send the proposal to Ana " + date
				turn := Turn{At: now, SessionID: "s", TurnID: "t", Operator: quote}
				c := Candidate{
					Kind:      "commitment",
					Owner:     "person",
					Speaker:   "person",
					Quote:     quote,
					Title:     "Send proposal",
					DateQuote: date,
				}
				i, err := accept("i", turn, c)
				hour := 0
				if date != "tomorrow" {
					hour = 9
				}
				if err != nil || i.DueAt == nil || !i.DueAt.Equal(time.Date(2026, 12, 31, hour, 0, 0, 0, loc)) ||
					i.DueDateOnly != (hour == 0) ||
					i.Timezone != zone ||
					i.SourceTurnID != "t" {
					t.Fatalf("item=%+v err=%v", i, err)
				}
			}
		})
	}
	t.Run("Should reject fabricated and indirect statements [UT-010]", func(t *testing.T) {
		for _, tc := range []struct{ text, quote, date string }{
			{"I will email Ana", "I will call Ana", ""},
			{"Ana said: I will call Ana", "I will call Ana", ""},
			{"Maybe I should call Ana one day", "Maybe I should call Ana one day", ""},
			{"I will call Ana tomorrow", "I will call Ana tomorrow", "Friday"},
			{"I will call Ana tomorrow at 9", "I will call Ana tomorrow at 9", "tomorrow"},
			{"I will call Ana 2025-03-12", "I will call Ana 2025-03-12", "2025-03-12"},
		} {
			_, err := accept(
				"i",
				Turn{SessionID: "s", TurnID: "t", Operator: tc.text, At: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)},
				Candidate{
					Title:     "Call",
					Speaker:   "person",
					Owner:     "person",
					Kind:      "commitment",
					Quote:     tc.quote,
					DateQuote: tc.date,
				},
			)
			if err == nil {
				t.Errorf("accepted %q", tc.text)
			}
		}
	})
}

func TestFollowUpEvidence(t *testing.T) {
	t.Parallel()
	now := time.Now()
	i := Item{
		ID:                 "a",
		EvidenceAfter:      new(now.Add(-time.Hour)),
		InstanceID:         "i",
		Kind:               "reply",
		State:              "open",
		SourceTool:         "mcp__mail__read",
		SourceAccount:      "work",
		SourceRef:          "thread",
		Person:             "Bruno Silva",
		Subject:            "Contract",
		DeadlineGeneration: 1,
		DueAt:              &now,
	}
	proof := Proof{
		ID:        "m",
		Timestamp: now,
		Account:   "work",
		Person:    "Bruno Silva",
		Subject:   "Contract",
		ThreadID:  "thread",
		Received:  true,
	}
	t.Run("Should close only with a message after the promise [UT-011]", func(t *testing.T) {
		for _, at := range []time.Time{{}, i.EvidenceAfter.Add(-time.Hour), *i.EvidenceAfter} {
			old := proof
			old.ID, old.Timestamp = "previous", at
			if got, nudge := (Check{Item: i, Messages: []Proof{old}}).Settle(
				now,
				nil,
			); got.State != stateOpen ||
				!nudge {
				t.Fatal(got)
			}
			if got, nudge := (Check{Item: i, Messages: []Proof{old, proof}}).Settle(
				now,
				nil,
			); got.ClosedReason != "message:m" ||
				nudge {
				t.Fatal(got)
			}
		}
	})
	t.Run("Should require the exact account, person and thread [UT-011]", func(t *testing.T) {
		for _, modify := range []func(*Proof){func(p *Proof) { p.Person = "Bruno Alves" }, func(p *Proof) { p.ThreadID = "other" }, func(p *Proof) { p.Account = "personal" }, func(p *Proof) { p.Received = false }} {
			p := proof
			modify(&p)
			if got, nudge := (Check{Item: i, Messages: []Proof{p}}).Settle(now, nil); got.State != "open" || !nudge {
				t.Fatal(got)
			}
		}
	})
	t.Run("Should require one exact subject without a thread [UT-011]", func(t *testing.T) {
		item := i
		item.SourceRef = ""
		other := item
		other.ID = "b"
		p := proof
		p.Subject = "Lunch"
		for _, c := range []Check{{Item: item, Messages: []Proof{proof}}, {Item: item, Messages: []Proof{p}}} {
			open := []Item{item}
			if c.Messages[0].Subject == i.Subject {
				open = append(open, other)
			}
			if got, _ := c.Settle(now, open); got.State != "open" {
				t.Fatal(got)
			}
		}
	})
	t.Run("Should verify a snoozed item before another nudge [UT-011]", func(t *testing.T) {
		item, first := (Check{Item: i}).Settle(now, nil)
		if !first {
			t.Fatal("missing first nudge")
		}
		if _, again := (Check{Item: item}).Settle(now, nil); again {
			t.Fatal("duplicate nudge")
		}
		later := now.Add(time.Hour)
		snoozed, err := change(item, UpdateInput{State: "snoozed", SnoozedUntil: &later}, now)
		if err != nil || snoozed.Due(now) {
			t.Fatal(err)
		}
		if got, nudge := (Check{Item: snoozed, Messages: []Proof{proof}}).Settle(
			later,
			nil,
		); got.ClosedReason != "message:m" ||
			nudge {
			t.Fatal(got)
		}
		if got, nudge := (Check{Item: item, Error: "tool_error"}).Settle(
			later,
			nil,
		); got.LastCheckError != "tool_error" ||
			nudge {
			t.Fatal(got)
		}
		next, err := change(item, UpdateInput{DueAt: &later}, now)
		if err != nil {
			t.Fatal(err)
		}
		if got, nudge := (Check{Item: next}).Settle(later, nil); !nudge || got.NudgedGeneration != 2 {
			t.Fatal(got)
		}
		for _, state := range []string{"dismissed", "done"} {
			if _, err := change(i, UpdateInput{State: state, Agent: true}, now); !errors.Is(err, ErrForbidden) {
				t.Fatal(err)
			}
		}
	})
}
