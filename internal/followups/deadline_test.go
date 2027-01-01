package followups

import (
	"errors"
	"testing"
	"time"
)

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
