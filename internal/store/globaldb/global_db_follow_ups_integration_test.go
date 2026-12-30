//go:build integration

package globaldb

import (
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/followups"
	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/store"
)

func TestInstanceFollowUps(t *testing.T) {
	for _, scenario := range []string{"sent", "absent", "unverified", "error", "dismissed", "snoozed", "manual"} {
		t.Run("Should settle the deadline once for "+scenario+" [IT-009]", func(t *testing.T) {
			ctx := t.Context()
			db := openTestGlobalDB(t)
			workspace, main := registerHeartbeatWorkspaceAndSession(t, db, "followups", "sess-followups")
			repo := db.Instances()
			instance, err := repo.Adopt(
				ctx,
				agentinstance.Instance{
					ProfileID:         store.DefaultProfileID,
					AgentName:         "coder",
					WorkspaceID:       workspace,
					PermissionCeiling: "{}",
					CreatedByKind:     "human",
				},
				main,
				10,
			)
			if err != nil {
				t.Fatal(err)
			}
			records := followups.NewService(repo)
			quote := "I will send the proposal to Ana tomorrow at 9"
			turn := followups.Turn{
				At:        time.Now().UTC(),
				Operator:  quote + ". I will call Pedro.",
				SessionID: main,
				TurnID:    "turn",
			}
			c := followups.Candidate{
				Speaker:       "person",
				Owner:         "person",
				Title:         "Send proposal",
				Kind:          "commitment",
				Person:        "Ana",
				Subject:       "proposal",
				SourceTool:    "mcp__mail__read",
				SourceAccount: "work",
				Quote:         quote,
				DateQuote:     "tomorrow at 9",
			}
			item, err := records.Accept(ctx, instance.ID, turn, c)
			if err != nil {
				t.Fatal(err)
			}
			if scenario == "dismissed" {
				item, err = records.Update(
					ctx,
					followups.UpdateInput{ID: item.ID, InstanceID: instance.ID, State: "dismissed"},
				)
				if err != nil {
					t.Fatal(err)
				}
			}
			replay, err := records.Accept(ctx, instance.ID, turn, c)
			if err != nil || replay.ID != item.ID || replay.State != item.State {
				t.Fatalf("replay=%+v err=%v", replay, err)
			}
			c.Quote += "."
			overlap, err := records.Accept(ctx, instance.ID, turn, c)
			if err != nil || overlap.ID != item.ID || overlap.State != item.State || overlap.Quote != quote {
				t.Fatalf("changed quote boundary: %+v, %v", overlap, err)
			}
			if scenario == "dismissed" {
				c.Quote, c.DateQuote, c.Title, c.Person = "I will call Pedro.", "", "Call Pedro", "Pedro"
				second, err := records.Accept(ctx, instance.ID, turn, c)
				if err != nil || second.ID == item.ID || second.State != "open" {
					t.Fatalf("distinct promise: %+v, %v", second, err)
				}
				return
			}
			now := *item.DueAt
			if item.EvidenceAfter == nil || item.EvidenceAfter.UnixMilli() != turn.At.UnixMilli() {
				t.Fatalf("conversation evidence boundary = %v, want %v", item.EvidenceAfter, turn.At)
			}
			if scenario == "manual" {
				created := now.Add(-time.Hour)
				records.Now = func() time.Time { return created }
				item, err = records.Add(
					ctx,
					followups.CreateInput{InstanceID: instance.ID, Title: "Call Ana", DueAt: &now},
				)
				if err != nil || item.Quote != "" || item.Bound() || item.EvidenceAfter == nil ||
					!item.EvidenceAfter.Equal(created) {
					t.Fatalf("manual=%+v err=%v", item, err)
				}
			}
			digest, err := heartbeat.CollectDigest(
				heartbeat.CollectorScope{InstanceID: instance.ID, Now: now},
				heartbeat.CollectorFacts{FollowUps: []followups.Item{item}},
				nil,
				"",
				"",
			)
			if err != nil || len(digest.FollowUps) != 1 || len(digest.Items) != 1 || digest.Items[0].Key != item.Key() {
				t.Fatalf("digest=%+v err=%v", digest, err)
			}
			check := followups.Check{Item: digest.FollowUps[0]}
			state, reason, wantReports := "open", "", 0
			switch scenario {
			case "sent":
				check.Messages = []followups.Proof{
					{ID: "sent", Timestamp: now, Account: "work", Person: "Ana", Subject: "proposal", Sent: true},
				}
				state = "done"
			case "unverified":
				reason, wantReports = followups.UnverifiedRead, 1
				check.Error = reason
			case "error":
				reason = "tool_error"
				check.Error = reason
			case "absent", "manual":
				wantReports = 1
			case "snoozed":
				later := now.Add(time.Hour)
				if _, err := records.Update(
					ctx,
					followups.UpdateInput{ID: item.ID, InstanceID: instance.ID, State: "snoozed", SnoozedUntil: &later},
				); err != nil {
					t.Fatal(err)
				}
				state = "snoozed"
			}
			for _, occ := range []string{"first", "racing"} {
				admitted, err := repo.Admit(
					ctx,
					heartbeat.AdmitRequest{
						InstanceID:    instance.ID,
						OccurrenceID:  occ,
						Now:           now,
						ManualCheck:   true,
						MaxConcurrent: 2,
					},
				)
				if err != nil || !admitted {
					t.Fatalf("admit=%t err=%v", admitted, err)
				}
				_, err = repo.Finish(
					ctx,
					&heartbeat.FinishRequest{
						InstanceID:   instance.ID,
						OccurrenceID: occ,
						Source:       instanceManualCheckSource,
						Now:          now,
						ExpiresAt:    now.Add(time.Hour),
						Result:       "quiet",
						Reason:       "quiet",
						FollowUps:    []followups.Check{check},
					},
				)
				if err != nil {
					t.Fatal(err)
				}
			}
			saved, err := records.GetByID(ctx, item.ID)
			if err != nil || saved.State != state || saved.LastCheckError != reason ||
				saved.NudgedGeneration != int64(wantReports) {
				t.Fatalf("saved=%+v err=%v", saved, err)
			}
			reports, err := db.InstanceReports().RecentReports(ctx, instance.ID, 10)
			if err != nil || len(reports) != wantReports {
				t.Fatalf("reports=%+v err=%v", reports, err)
			}
		})
	}
}
