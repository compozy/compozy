package followups

import (
	"encoding/json/v2"
	"errors"
	"strings"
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
			if got, nudge := (&Check{Item: i, Messages: []Proof{old}}).Settle(
				now,
				nil,
			); got.State != stateOpen ||
				!nudge {
				t.Fatal(got)
			}
			if got, nudge := (&Check{Item: i, Messages: []Proof{old, proof}}).Settle(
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
			if got, nudge := (&Check{Item: i, Messages: []Proof{p}}).Settle(now, nil); got.State != "open" || !nudge {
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
			got, nudge := (&Check{Item: item, Messages: []Proof{sent}}).Settle(now, open)
			if got.State != stateOpen || !nudge {
				t.Fatalf("unrelated message closed %s: %+v", item.ID, got)
			}
		}
		sent.Attachments = []byte(`[{"filename":"contract.pdf"}]`)
		if got, nudge := (&Check{Item: contract, Messages: []Proof{sent}}).Settle(now, open); nudge ||
			got.ClosedReason != "message:m" {
			t.Fatal(got)
		}
		review := contract
		review.Title = "Review the contract"
		for _, item := range []Item{proposal, review} {
			if got, nudge := (&Check{Item: item, Messages: []Proof{sent}}).Settle(now, open); !nudge ||
				got.State != stateOpen {
				t.Fatal(got)
			}
		}
		other := contract
		other.ID, other.State, other.Subject = "c", stateSnoozed, "Contract.pdf"
		got, nudge := (&Check{Item: contract, Messages: []Proof{sent}}).Settle(now, []Item{contract, other})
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
		item, first := (&Check{Item: i}).Settle(now, nil)
		if !first {
			t.Fatal("missing first nudge")
		}
		if _, again := (&Check{Item: item}).Settle(now, nil); again {
			t.Fatal("duplicate nudge")
		}
		later := now.Add(time.Hour)
		snoozed, err := item.Change(UpdateInput{State: "snoozed", SnoozedUntil: &later}, now)
		if err != nil || snoozed.Due(now) {
			t.Fatal(err)
		}
		if got, nudge := (&Check{Item: snoozed, Messages: []Proof{proof}}).Settle(
			later,
			nil,
		); got.ClosedReason != "message:m" ||
			nudge {
			t.Fatal(got)
		}
		if got, nudge := (&Check{Item: item, Error: "tool_error"}).Settle(
			later,
			nil,
		); got.LastCheckError != "tool_error" ||
			nudge {
			t.Fatal(got)
		}
		next, err := item.Change(UpdateInput{DueAt: &later}, now)
		if err != nil {
			t.Fatal(err)
		}
		if got, nudge := (&Check{Item: next}).Settle(later, nil); !nudge || got.NudgedGeneration != 2 {
			t.Fatal(got)
		}
		for _, state := range []string{"dismissed", "done"} {
			_, err := i.Change(UpdateInput{State: state, Agent: true}, now)
			if !errors.Is(err, ErrForbidden) {
				t.Fatal(err)
			}
			if errors.Is(err, ErrEvidenceRequired) != (state == "done") {
				t.Fatalf("change to %s: %v", state, err)
			}
		}
	})
}

func TestExpectedAnswer(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	item := Item{ID: "first", InstanceID: "instance", Kind: kindReply, State: stateOpen, Expects: Approval,
		SourceTool: "read", SourceAccount: "work", SourceRef: "thread", Person: "Ana", Subject: "Budget",
		EvidenceAfter: new(at.Add(-time.Hour)), DueAt: &at, DeadlineGeneration: 1}
	proof := func(t *testing.T, id, text string) Proof {
		t.Helper()
		raw, err := json.Marshal(text)
		if err != nil {
			t.Fatal(err)
		}
		return Proof{
			ID:        id,
			Timestamp: at,
			Account:   "work",
			Person:    "Ana",
			ThreadID:  "thread",
			Received:  true,
			Text:      raw,
		}
	}
	for _, tc := range []struct{ text, verdict string }{
		{"Got it", unclear}, {"Recebi", unclear}, {"Not approved", refused}, {"Não aprovado", refused},
		{"Approved?", unclear}, {"Approved if the price is lower", unclear}, {"Aprovado se mudar", unclear},
		{"> Approved", unclear}, {"“Approved”", unclear}, {"On Tuesday Ana wrote:\nApproved", unclear},
		{"Approved, thanks", accepted}, {"Aprovado", accepted}, {"Olá, aprovado! Obrigada.", accepted},
		{"Budget: approved", accepted}, {"Aprovado\n> Não aprovado", accepted},
		{"", unclear}, {"Approved" + strings.Repeat(" ", 8192), unclear},
	} {
		t.Run("Should classify "+tc.text[:min(len(tc.text), 40)]+" [UT-001]", func(t *testing.T) {
			t.Parallel()
			p := proof(t, "msg", tc.text)
			got, nudge := (&Check{Item: item, Messages: []Proof{p}}).Settle(at, nil)
			if got.AnswerVerdict != tc.verdict || got.AnswerMessageID != "msg" || len(got.AnswerText) > 500 ||
				(got.State == stateDone) != (tc.verdict == accepted) || nudge == (tc.verdict == accepted) {
				t.Fatal(got)
			}
		})
	}
	t.Run("Should ignore future, forwarded and incomplete approvals [UT-001]", func(t *testing.T) {
		t.Parallel()
		for _, alter := range []func(*Proof){
			func(p *Proof) { p.Timestamp = at.Add(time.Second) },
			func(p *Proof) { p.Subject = "Fwd: Budget" },
			func(p *Proof) { p.Subject = "Enc: Orçamento" },
			func(p *Proof) { p.Truncated = []byte("true") },
		} {
			p := proof(t, "x", "Approved")
			alter(&p)
			if got, nudge := (&Check{Item: item, Messages: []Proof{p}}).Settle(
				at,
				nil,
			); got.State != stateOpen ||
				!nudge {
				t.Fatal(got)
			}
		}
	})
	t.Run("Should redact and bound the saved answer [UT-001]", func(t *testing.T) {
		t.Parallel()
		secret := "private-example-key"
		text := "Authorization: Bearer " + secret + "\n" + strings.Repeat("á", 500)
		got, _ := (&Check{Item: item, Messages: []Proof{proof(t, "x", text)}}).Settle(at, nil)
		if strings.Contains(got.AnswerText, secret) || got.AnswerText == "" || len(got.AnswerText) > 500 {
			t.Fatal(got.AnswerText)
		}
	})
	t.Run("Should keep the last decision in message order [UT-001]", func(t *testing.T) {
		t.Parallel()
		yes, no, ack := proof(t, "a", "Approved"), proof(t, "b", "I withdraw my approval"), proof(t, "c", "Recebi")
		got, _ := (&Check{Item: item, Messages: []Proof{no, yes, yes}}).Settle(at, nil)
		if got.State != stateOpen || got.AnswerVerdict != refused || got.AnswerMessageID != "b" {
			t.Fatal(got)
		}
		yes.Timestamp = at.Add(time.Minute)
		ack.Timestamp = at.Add(2 * time.Minute)
		got, _ = (&Check{Item: item, Messages: []Proof{ack, yes, no}}).Settle(ack.Timestamp, nil)
		if got.State != stateDone || got.AnswerMessageID != "a" {
			t.Fatal(got)
		}
	})
	t.Run("Should honor withdrawals outside quotations after approval [UT-001]", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct{ approval, reply string }{
			{"Approved.", "I withdraw my approval. Can we discuss this?"},
			{"Aprovado.", "Retiro minha aprovação. Podemos conversar?"},
			{"Approved.", "I said “approved”. I withdraw my approval."},
			{"Aprovado.", "Retiro minha aprovação.\n> Aprovado"},
			{"Approved.", "Wait…stop?"},
			{"Approved.", "I withdraw my approval. See \"the note"},
		} {
			yes, no := proof(t, "first", tc.approval), proof(t, "last", tc.reply)
			no.Timestamp = at.Add(time.Minute)
			got, _ := (&Check{Item: item, Messages: []Proof{no, yes}}).Settle(no.Timestamp, nil)
			if got.State != stateOpen || got.AnswerVerdict != refused || got.AnswerMessageID != no.ID {
				t.Fatalf("%q: %+v", tc.reply, got)
			}
		}
	})
	t.Run("Should ignore quoted withdrawals and stop on incomplete withdrawals [UT-001]", func(t *testing.T) {
		t.Parallel()
		yes := proof(t, "a", "Approved.")
		for _, text := range []string{
			`They wrote "I withdraw my approval."`, "‘Not approved’", "'I withdraw my approval'",
			"Recebi «Retiro minha aprovação»", "Thanks\n> I withdraw my approval", "On Monday Ana wrote:\nStop",
		} {
			got, _ := (&Check{Item: item, Messages: []Proof{yes, proof(t, "b", text)}}).Settle(at, nil)
			if got.State != stateDone || got.AnswerMessageID != yes.ID {
				t.Fatalf("%q: %+v", text, got)
			}
		}
		partial := proof(t, "b", "I withdraw my approval")
		partial.Truncated = []byte("true")
		for _, no := range []Proof{partial, proof(t, "b", strings.Repeat(" ", 8192)+"Stop")} {
			got, _ := (&Check{Item: item, Messages: []Proof{yes, no}}).Settle(at, nil)
			if got.State != stateOpen || got.AnswerVerdict != unclear || got.AnswerMessageID != no.ID {
				t.Fatal(got)
			}
		}
	})
	t.Run("Should separate a unique subject from the approval or withdrawal [UT-001]", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct{ subject, text, verdict string }{
			{"Go/No-Go", "Go/No-Go: approved.", accepted},
			{"Go/No-Go", "I approve the Go/No-Go.", accepted},
			{"Go/No-Go", "Go/No-Go: not approved.", refused},
			{"Go/No-Go", "Go/No-Go: I withdraw my approval. Can we talk?", refused},
			{"Go/No-Go", "Go/No-Go: approved?", unclear},
			{"Sim/Não", "Sim/Não: aprovado.", accepted},
			{"Sim/Não", "Aprovo o Sim/Não.", accepted},
			{"Sim/Não", "Sim/Não: não aprovado.", refused},
			{"Not", "Not approved.", refused},
			{"Não", "Não aprovado.", refused},
		} {
			wait := item
			wait.Subject, wait.NameRequiredUntil = tc.subject, &at
			reply := proof(t, "x", tc.text)
			got, _ := (&Check{Item: wait, Messages: []Proof{reply}}).Settle(at, nil)
			if got.AnswerVerdict != tc.verdict || (got.State == stateDone) != (tc.verdict == accepted) {
				t.Fatalf("%q: %+v", tc.text, got)
			}
			peer := wait
			peer.ID = "other"
			got, _ = (&Check{Item: wait, Messages: []Proof{reply}}).Settle(at, []Item{wait, peer})
			if got.State != stateOpen {
				t.Fatalf("ambiguous subject %q: %+v", tc.text, got)
			}
		}
	})
	t.Run("Should require a unique name while approvals overlap [UT-001]", func(t *testing.T) {
		t.Parallel()
		other := item
		other.ID, other.Subject, other.State = "second", "Contract", stateSnoozed
		for _, tc := range []struct {
			text string
			done bool
		}{
			{"Approved", false}, {"Contract approved", false}, {"Budget approved", true},
		} {
			got, _ := (&Check{Item: item, Messages: []Proof{proof(t, "x", tc.text)}}).Settle(at, []Item{item, other})
			if (got.State == stateDone) != tc.done {
				t.Fatal(got)
			}
		}
		named := proof(t, "a", "Budget approved")
		otherRefusal := proof(t, "b", "Contract not approved")
		separate, _ := (&Check{Item: item, Messages: []Proof{named, otherRefusal}}).Settle(at, []Item{item, other})
		if separate.State != stateDone || separate.AnswerMessageID != "a" {
			t.Fatal(separate)
		}
		protected := item
		protected.NameRequiredUntil = &at
		p := proof(t, "x", "Approved")
		got, _ := (&Check{Item: protected, Messages: []Proof{p}}).Settle(at, nil)
		if got.State != stateOpen {
			t.Fatal(got)
		}
		p.ID, p.Timestamp = "y", at.Add(time.Second)
		got, _ = (&Check{Item: got, Messages: []Proof{p}}).Settle(p.Timestamp, nil)
		if got.State != stateDone {
			t.Fatal(got)
		}
	})
	t.Run("Should match replies and the expected attachment [UT-001]", func(t *testing.T) {
		t.Parallel()
		c := Check{Item: item, Messages: []Proof{proof(t, "reply", "Recebi")}}
		c.Item.Expects = kindReply
		if got, _ := c.Settle(at, nil); got.State != stateDone {
			t.Fatal(got)
		}
		c.Item.Expects = ExpectedItem
		c.Messages[0].Attachments = []byte(`[{"filename":"invoice.pdf"}]`)
		if got, _ := c.Settle(at, nil); got.State != stateOpen {
			t.Fatal(got)
		}
		c.Messages[0].Attachments = []byte(`[{"filename":"budget.pdf"}]`)
		if got, _ := c.Settle(at, nil); got.State != stateDone {
			t.Fatal(got)
		}
	})
	t.Run("Should default unrecognized extraction values to reply [UT-001]", func(t *testing.T) {
		t.Parallel()
		turn := Turn{SessionID: "s", TurnID: "t", At: at, Operator: "I am waiting for Ana to approve the budget."}
		for _, tc := range []struct{ input, want string }{{"", kindReply}, {"unknown", kindReply}, {Approval, Approval}} {
			c := Candidate{Title: "Budget", Quote: turn.Operator, Kind: kindReply, Person: "Ana", Subject: "Budget",
				Expects: tc.input, Owner: "third_party", Speaker: ownerPerson}
			got, err := accept("instance", turn, c)
			if err != nil || got.Expects != tc.want {
				t.Fatalf("%+v: %v", got, err)
			}
		}
	})
	t.Run("Should keep an incomplete source as a reminder [UT-001]", func(t *testing.T) {
		t.Parallel()
		for _, mutate := range []func(*Item){
			func(i *Item) { i.Person = " " }, func(i *Item) { i.SourceAccount = "" },
			func(i *Item) { i.SourceRef, i.Subject = "", "" },
		} {
			reminder := item
			mutate(&reminder)
			got, nudge := (&Check{Item: reminder, Messages: []Proof{proof(t, "x", "Approved")}}).Settle(at, nil)
			if got.State != stateOpen || !nudge || got.Bound() {
				t.Fatal(got)
			}
		}
	})
	t.Run("Should reserve closure and weaker rules for a person [UT-001]", func(t *testing.T) {
		t.Parallel()
		for _, input := range []UpdateInput{
			{State: stateDone, Evidence: "approved"}, {State: stateDismissed}, {Expects: kindReply},
			{Expects: ExpectedItem, DueAt: &at}, {Expects: kindReply, ClearDue: true},
		} {
			if _, err := item.Change(input, at); err != nil {
				t.Fatal(err)
			}
			input.Agent = true
			for _, state := range []string{stateOpen, stateSnoozed} {
				wait := item
				wait.State = state
				if _, err := wait.Change(input, at); !errors.Is(err, ErrNeedsPerson) {
					t.Fatal(err)
				}
			}
		}
	})
}
