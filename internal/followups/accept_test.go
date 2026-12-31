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
	t.Run("Should source a person quote from the turn that recorded it after a quota replay", func(t *testing.T) {
		const request, reply = "I will send the invoice tomorrow.", "I will check the contract tomorrow."
		turn := Turn{
			SessionID: "s", TurnID: "replay", InputTurnID: "refused", At: time.Now(), Operator: request, Reply: reply,
		}
		for _, tc := range []struct{ speaker, quote, want string }{
			{ownerPerson, request, "refused"},
			{"agent", reply, "replay"},
		} {
			item, err := accept("i", turn, Candidate{
				Title: "Task", Speaker: tc.speaker, Owner: tc.speaker, Kind: kindCommitment, Quote: tc.quote,
			})
			if err != nil || item.SourceTurnID != tc.want {
				t.Fatalf("item of %s = %+v, %v; want source turn %q", tc.speaker, item, err, tc.want)
			}
		}
	})
	t.Run("Should retain direct commitments and expected replies in both languages [UT-010]", func(t *testing.T) {
		for _, tc := range []struct{ prefix, quote, person string }{
			{"", "I'm going to send the invoice tomorrow.", ""},
			{"", "Te mando o contrato amanhã.", ""},
			{"", "Envio o relatório na sexta.", ""},
			{"", "Bruno will send the contract by Friday.", "Bruno"},
			{"", "Bruno vai mandar o contrato.", "Bruno"},
			{"", "I will fix \x60parser.go\x60 tomorrow.", ""},
			{"", "I will send the \"Q3 report\" tomorrow.", ""},
			{"Two things: ", "I will send the invoice tomorrow.", ""},
		} {
			turn := Turn{SessionID: "s", TurnID: "t", At: time.Now(), Operator: tc.prefix + tc.quote}
			c := Candidate{
				Title:   "Task",
				Speaker: ownerPerson,
				Owner:   ownerPerson,
				Kind:    kindCommitment,
				Quote:   tc.quote,
			}
			if tc.person != "" {
				c.Person, c.Subject, c.Kind, c.Owner = tc.person, "contract", kindReply, "third_party"
			}
			item, err := accept("i", turn, c)
			if err != nil || item.SourceAnchor == "" || item.Quote != tc.quote {
				t.Fatalf("direct statement %q: item=%+v err=%v", tc.quote, item, err)
			}
		}
	})
	t.Run("Should preserve the original person, agent and third-party examples [UT-010]", func(t *testing.T) {
		for _, tc := range []struct{ speaker, quote, date, task string }{
			{ownerPerson, "I will send the invoice tomorrow.", "tomorrow", "Send the invoice"},
			{ownerPerson, "Vou revisar o contrato amanhã.", "amanhã", "Revisar o contrato"},
			{ownerPerson, "I am waiting for Otto to approve the design.", "", "Approve the design"},
			{"agent", "I will publish the dashboard tomorrow.", "tomorrow", "Publish the dashboard"},
		} {
			turn := Turn{SessionID: "s", TurnID: "t", At: time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)}
			if tc.speaker == "agent" {
				turn.Reply = tc.quote
			} else {
				turn.Operator = tc.quote
			}
			c := Candidate{
				Owner:     tc.speaker,
				Speaker:   tc.speaker,
				Quote:     tc.quote,
				DateQuote: tc.date,
				Title:     tc.task,
				Kind:      kindCommitment,
			}
			if tc.date == "" {
				c.Kind, c.Owner, c.Person, c.Subject = kindReply, "third_party", "Otto", "design"
			}
			item, err := accept("i", turn, c)
			if err != nil || item.Owner != c.Owner || item.Quote != tc.quote || item.Person != c.Person ||
				(item.DueAt != nil) != (tc.date != "") {
				t.Fatalf("statement %q: item=%+v err=%v", tc.quote, item, err)
			}
		}
	})
	t.Run("Should reject fabricated and indirect statements [UT-010]", func(t *testing.T) {
		for _, tc := range []struct{ text, quote, date string }{
			{"I will email Ana", "I will call Ana", ""},
			{"\x60\x60\x60\nI will call Ana\n\x60\x60\x60", "I will call Ana", ""},
			{"> I will call Ana", "I will call Ana", ""},
			{"“I will call Ana”", "I will call Ana", ""},
			{"I will not call Ana", "I will not call Ana", ""},
			{"Ana said: I will call Ana", "I will call Ana", ""},
			{"In the email I will call Ana", "I will call Ana", ""},
			{"If approved I will call Ana", "I will call Ana", ""},
			{"Vou ligar se ele aceitar", "Vou ligar se ele aceitar", ""},
			{"I will call Ana February 30", "I will call Ana February 30", "February 30"},
			{"Vou ligar dia 31 de abril", "Vou ligar dia 31 de abril", "dia 31 de abril"},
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
	t.Run("Should prove each promise in a shared thread separately [UT-011]", func(t *testing.T) {
		contract := i
		contract.Kind, contract.Title = kindCommitment, "Send the contract"
		proposal := contract
		proposal.ID, proposal.Title, proposal.Subject = "b", "Send the proposal", "Proposal"
		sent := proof
		sent.Sent, sent.Received = true, false
		open := []Item{contract, proposal}
		for _, item := range open {
			got, nudge := (Check{Item: item, Messages: []Proof{sent}}).Settle(now, open)
			if got.State != stateOpen || !nudge {
				t.Fatalf("unrelated message closed %s: %+v", item.ID, got)
			}
		}
		sent.Attachments = []byte(`[{"filename":"contract.pdf"}]`)
		if got, nudge := (Check{Item: contract, Messages: []Proof{sent}}).Settle(now, open); nudge ||
			got.ClosedReason != "message:m" {
			t.Fatal(got)
		}
		review := contract
		review.Title = "Review the contract"
		for _, item := range []Item{proposal, review} {
			if got, nudge := (Check{Item: item, Messages: []Proof{sent}}).Settle(now, open); !nudge ||
				got.State != stateOpen {
				t.Fatal(got)
			}
		}
		other := contract
		other.ID, other.State, other.Subject = "c", stateSnoozed, "Contract.pdf"
		got, nudge := (Check{Item: contract, Messages: []Proof{sent}}).Settle(now, []Item{contract, other})
		if got.State != stateOpen || !nudge {
			t.Fatalf("ambiguous attachment: %+v", got)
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
			_, err := change(i, UpdateInput{State: state, Agent: true}, now)
			if !errors.Is(err, ErrForbidden) {
				t.Fatal(err)
			}
			if errors.Is(err, ErrEvidenceRequired) != (state == "done") {
				t.Fatalf("change to %s: %v", state, err)
			}
		}
	})
}

func TestFollowUpCalendar(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 30, 23, 30, 0, 0, time.UTC)
	for _, tc := range []struct {
		quote, literal, expected string
		dateOnly                 bool
	}{
		{"I will review on Friday 3 PRs", "on Friday", "2027-01-01T00:00:00Z", true},
		{"Vou enviar amanhã 2 relatórios", "amanhã", "2026-12-31T00:00:00Z", true},
		{"Vou ligar na sexta-feira", "na sexta-feira", "2027-01-01T00:00:00Z", true},
		{"I will call this Friday", "this Friday", "2027-01-01T00:00:00Z", true},
		{"I will call Jan 5", "Jan 5", "2027-01-05T00:00:00Z", true},
		{"I will call 5 January", "5 January", "2027-01-05T00:00:00Z", true},
		{"I will call in 3 days", "in 3 days", "2027-01-02T00:00:00Z", true},
		{"Vou ligar daqui a 2 dias", "daqui a 2 dias", "2027-01-01T00:00:00Z", true},
		{"I will call by Friday at noon", "by Friday at noon", "2027-01-01T12:00:00Z", false},
		{"I will send it on January 5", "on January 5", "2027-01-05T00:00:00Z", true},
		{"Vou enviar dia 5 de janeiro", "dia 5 de janeiro", "2027-01-05T00:00:00Z", true},
		{"Vou enviar 05/01 às 14h30", "05/01 às 14h30", "2027-01-05T14:30:00Z", false},
		{"I will call 05/01", "05/01", "2027-05-01T00:00:00Z", true},
		{"I will call next Friday", "next Friday", "2027-01-01T00:00:00Z", true},
		{"Vou enviar na terca-feira", "terca-feira", "2027-01-05T00:00:00Z", true},
		{"Vou enviar no sabado", "sabado", "2027-01-02T00:00:00Z", true},
		{"Vou enviar na próxima sexta-feira", "próxima sexta-feira", "2027-01-01T00:00:00Z", true},
		{"I will call tomorrow morning", "tomorrow morning", "2026-12-31T00:00:00Z", true},
		{"Vou ligar amanhã de manhã", "amanhã de manhã", "2026-12-31T00:00:00Z", true},
		{"I will call in two hours", "in two hours", "2026-12-31T01:30:00Z", false},
		{"Vou enviar amanhã para ver se ele aceita", "amanhã", "2026-12-31T00:00:00Z", true},
		{"I will call Ana tomorrow to ask if she agrees", "tomorrow", "2026-12-31T00:00:00Z", true},
		{"I will answer tomorrow", "tomorrow", "2026-12-31T00:00:00Z", true},
		{"I will call in the next 5 days", "next 5", "", false},
		{"I will call after the meeting", "after the meeting", "", false},
	} {
		t.Run("Should retain the quoted promise "+tc.quote+" [UT-010]", func(t *testing.T) {
			turn := Turn{SessionID: "s", TurnID: "t", At: now, Operator: "About the email, " + tc.quote}
			candidate := Candidate{Quote: tc.quote, Title: "Call", Kind: kindCommitment, Owner: ownerPerson,
				Speaker: ownerPerson, DateQuote: tc.literal}
			item, err := accept("i", turn, candidate)
			if err != nil || item.Quote != tc.quote || item.DueDateOnly != tc.dateOnly {
				t.Fatalf("item=%+v err=%v", item, err)
			}
			got := ""
			if item.DueAt != nil {
				got = item.DueAt.Format(time.RFC3339)
			}
			if got != tc.expected {
				t.Fatalf("got deadline %q, want %q", got, tc.expected)
			}
		})
	}
}

func TestFollowUpLocalDeadline(t *testing.T) {
	for _, zone := range []string{"Asia/Tokyo", "America/Sao_Paulo"} {
		t.Run("Should distinguish this Friday from next Friday in "+zone+" [UT-010]", func(t *testing.T) {
			loc, err := time.LoadLocation(zone)
			if err != nil {
				t.Fatal(err)
			}
			morning := time.Date(2027, time.January, 1, 8, 0, 0, 0, loc)
			for _, tc := range []struct {
				literal   string
				day, hour int
				dateOnly  bool
			}{
				{"this Friday at 5pm", 1, 17, false},
				{"this Friday", 1, 0, true},
				{"next Friday at 5pm", 8, 17, false},
				{"next Friday", 8, 0, true},
			} {
				quote := "I will call Ana " + tc.literal
				turn := Turn{SessionID: "s", TurnID: "t", At: morning, Operator: quote}
				candidate := Candidate{Quote: quote, Title: "Call Ana", Kind: kindCommitment,
					Owner: ownerPerson, Speaker: ownerPerson, DateQuote: tc.literal}
				item, err := accept("i", turn, candidate)
				want := time.Date(2027, time.January, tc.day, tc.hour, 0, 0, 0, loc)
				if err != nil || item.DueAt == nil || !item.DueAt.Equal(want) || item.DueDateOnly != tc.dateOnly {
					t.Fatalf("%s: item=%+v err=%v, want %v", tc.literal, item, err, want)
				}
			}
			quote := "I will call Ana this Friday at 7am"
			_, err = accept("i", Turn{SessionID: "s", TurnID: "t", At: morning, Operator: quote},
				Candidate{Quote: quote, Title: "Call Ana", Kind: kindCommitment,
					Owner: ownerPerson, Speaker: ownerPerson, DateQuote: "this Friday at 7am"})
			if !errors.Is(err, ErrInvalid) {
				t.Fatalf("past deadline: %v", err)
			}
		})
	}
	t.Run("Should name the host zone after queue recovery [UT-010]", func(t *testing.T) {
		t.Setenv("TZ", "America/Sao_Paulo")
		at := time.UnixMilli(time.Date(2026, 12, 31, 2, 30, 0, 0, time.UTC).UnixMilli()).In(time.FixedZone("Local", 0))
		quote := "Vou enviar amanhã às 9"
		item, err := accept(
			"i",
			Turn{SessionID: "s", TurnID: "t", At: at, Operator: quote},
			Candidate{
				Quote:     quote,
				Title:     "Send",
				Kind:      kindCommitment,
				Owner:     ownerPerson,
				Speaker:   ownerPerson,
				DateQuote: "amanhã às 9",
			},
		)
		if err != nil || item.Timezone != "America/Sao_Paulo" || item.DueAt == nil ||
			!item.DueAt.Equal(time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)) {
			t.Fatalf("item=%+v err=%v", item, err)
		}
	})
	t.Run("Should wait until the local date ends for an expected reply [UT-011]", func(t *testing.T) {
		loc, err := time.LoadLocation("America/New_York")
		if err != nil {
			t.Fatal(err)
		}
		for _, date := range []time.Time{
			time.Date(2026, 3, 8, 0, 0, 0, 0, loc),
			time.Date(2026, 11, 1, 0, 0, 0, 0, loc),
		} {
			item := Item{
				State:              stateOpen,
				Kind:               kindReply,
				Timezone:           loc.String(),
				DueAt:              new(date.UTC()),
				DueDateOnly:        true,
				DeadlineGeneration: 1,
			}
			next := date.AddDate(0, 0, 1).UTC()
			if item.Due(next.Add(-time.Millisecond)) || !item.Due(next) {
				t.Fatalf("incorrect deadline for %v", date)
			}
			item.DueDateOnly = false
			if !item.Due(date) {
				t.Fatal("explicit midnight was deferred")
			}
		}
	})
}
