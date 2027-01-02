//go:build integration

package globaldb

import (
	"context"
	"encoding/json/v2"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/followups"
	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
)

func TestInstanceFollowUps(t *testing.T) {
	t.Run("Should return the edited approval when Add repeats after restart", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db, _, id := instanceEventTestTarget(t)
		path := db.Path()
		service := followups.NewService(db.Instances())
		draft := followups.CreateInput{RequestID: "add-1", InstanceID: id, Title: "Budget",
			Kind: "reply", Expects: "approval", Person: "Ana", Subject: "Budget"}
		first, err := service.Add(ctx, draft)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := service.Update(ctx, followups.UpdateInput{
			InstanceID: id, ID: first.ID, Expects: "item",
		}); err != nil {
			t.Fatal(err)
		}
		if err := db.Close(ctx); err != nil {
			t.Fatal(err)
		}
		reopened := openCurrentSchemaGlobalDBForTest(ctx, t, path)
		service = followups.NewService(reopened.Instances())
		service.Changed = func(context.Context, followups.Item) { t.Fatal("retry published a second change") }
		got, err := service.Add(ctx, draft)
		if err != nil || got.ID != first.ID || got.Expects != "item" {
			t.Fatalf("replay = %+v, %v", got, err)
		}
		draft.Expects = "item"
		if _, err := service.Add(ctx, draft); !errors.Is(err, followups.ErrConflict) {
			t.Fatalf("different draft = %v", err)
		}
	})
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

func TestFollowUpAnswerMigration(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve old waits as replies [IT-001]", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prior, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00295_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := prior.Close(); err != nil {
				t.Error(err)
			}
		})
		ctx := globalMigrationTestContext(t)
		_, err = prior.ExecContext(ctx, `INSERT INTO agent_instances
            (id,profile_id,agent_name,state,created_by_kind,created_by_id,created_at,updated_at)
            VALUES ('inst',?,'assistant','active','human','me','2026-11-01T00:00:00Z','2026-11-01T00:00:00Z')`,
			store.DefaultProfileID)
		if err != nil {
			t.Fatal(err)
		}
		_, err = prior.ExecContext(ctx, `INSERT INTO agent_follow_ups
            (id,instance_id,origin,kind,owner,title,person,subject,evidence_after)
            VALUES ('old','inst','manual','reply','third_party','Plan','Ana','Budget',1234)`)
		if err != nil {
			t.Fatal(err)
		}
		if err := errors.Join(bindGlobalMigrationFixtureTelemetry(ctx, prior, path), prior.Close()); err != nil {
			t.Fatal(err)
		}
		db, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(testutil.Context(t)); err != nil {
				t.Error(err)
			}
		})
		got, err := db.Instances().GetFollowUp(ctx, "old")
		if err != nil || got.Expects != "reply" || got.AnswerAt != nil || got.NameRequiredUntil != nil ||
			got.Person != "Ana" || got.Subject != "Budget" || got.EvidenceAfter == nil || got.EvidenceAfter.UnixMilli() != 1234 {
			t.Fatalf("upgraded wait = %+v, %v", got, err)
		}
		status, err := store.Status(ctx, db.db, MigrationStream())
		if err != nil {
			t.Fatal(err)
		}
		assertCompleteMigrationStream(t, status, MigrationStream())
	})
}

func TestFollowUpAnswerSettlement(t *testing.T) {
	t.Parallel()
	for _, action := range []string{"dismissed", "reply", "done", "named"} {
		t.Run("Should preserve the naming rule after "+action+" and restart [IT-001]", func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			path := filepath.Join(t.TempDir(), GlobalDatabaseName)
			copyCurrentSchemaGlobalDBSeed(t, path)
			db := openCurrentSchemaGlobalDBForTest(ctx, t, path)
			workspace, main := registerHeartbeatWorkspaceAndSession(t, db, "answers", "sess-answers")
			repo := db.Instances()
			instance, err := repo.Adopt(ctx, agentinstance.Instance{
				ProfileID: store.DefaultProfileID, AgentName: "coder", WorkspaceID: workspace,
				PermissionCeiling: "{}", CreatedByKind: "human",
			}, main, 10)
			if err != nil {
				t.Fatal(err)
			}
			now := time.Now().UTC().Truncate(time.Millisecond)
			records := followups.NewService(repo)
			records.Now = func() time.Time { return now }
			add := func(name, expects string) followups.Item {
				t.Helper()
				item, err := records.Add(ctx, followups.CreateInput{
					InstanceID: instance.ID, Title: name, Kind: "reply", Owner: "third_party", Expects: expects,
					Person: "Ana", Subject: name, SourceTool: "mail", SourceAccount: "work", SourceRef: "thread",
				})
				if err != nil {
					t.Fatal(err)
				}
				return item
			}
			first, second := add("Budget", "approval"), add("Contract", "reply")
			now = now.Add(time.Minute)
			old := now
			finish := func(occ string, item followups.Item, text string, at time.Time) []followups.Item {
				t.Helper()
				admitted, err := repo.Admit(ctx, heartbeat.AdmitRequest{
					InstanceID: instance.ID, OccurrenceID: occ, Now: now, ManualCheck: true, MaxConcurrent: 2,
				})
				if err != nil || !admitted {
					t.Fatalf("admit %s: %t, %v", occ, admitted, err)
				}
				raw, err := json.Marshal(text)
				if err != nil {
					t.Fatal(err)
				}
				proof := followups.Proof{ID: occ, Timestamp: at, Text: raw, Account: "work",
					Person: "Ana", ThreadID: "thread", Received: true}
				result, err := repo.Finish(ctx, &heartbeat.FinishRequest{
					InstanceID: instance.ID, OccurrenceID: occ, Source: instanceManualCheckSource,
					Now: now, ExpiresAt: now.Add(time.Hour), Result: "quiet", Reason: "quiet",
					FollowUps: []followups.Check{{Item: item, Messages: []followups.Proof{proof}}},
				})
				if err != nil {
					t.Fatal(err)
				}
				return result.FollowUps
			}
			update := followups.UpdateInput{ID: second.ID, InstanceID: instance.ID, Expects: "approval"}
			approval, err := records.Update(ctx, update)
			if err != nil {
				t.Fatal(err)
			}
			if got := finish("stale", second, "Recebi", old); len(got) != 0 {
				t.Fatal(got)
			}
			update.Expects, update.Agent, update.ClearDue = "reply", true, true
			if _, err := records.Update(ctx, update); !errors.Is(err, followups.ErrNeedsPerson) {
				t.Fatal(err)
			}
			now = now.Add(time.Minute)
			if action == "named" {
				got := finish("named", first, "Budget approved", now)
				if len(got) != 1 || got[0].State != "done" {
					t.Fatal(got)
				}
			} else {
				edit := followups.UpdateInput{ID: first.ID, InstanceID: instance.ID, State: action}
				if action == "reply" {
					edit.State, edit.Expects = "", "reply"
				}
				if _, err := records.Update(ctx, edit); err != nil {
					t.Fatal(err)
				}
			}
			changed := finish("ambiguous", approval, "Approved", old)
			if len(changed) != 1 || changed[0].State != "open" || changed[0].AnswerVerdict != "unclear" ||
				changed[0].AnswerText != "Approved" || changed[0].NameRequiredUntil == nil ||
				!changed[0].NameRequiredUntil.Equal(now) {
				t.Fatal(changed)
			}
			if err := db.Close(ctx); err != nil {
				t.Fatal(err)
			}
			reopened := openCurrentSchemaGlobalDBForTest(ctx, t, path)
			repo = reopened.Instances()
			saved, err := repo.GetFollowUp(ctx, second.ID)
			if err != nil || saved.AnswerChanged(changed[0]) || saved.NameRequiredUntil == nil {
				t.Fatalf("reopened = %+v, %v", saved, err)
			}
			now = now.AddDate(0, 0, 91)
			changed = finish("replay", saved, "Approved", old)
			if len(changed) != 1 || changed[0].State != "open" {
				t.Fatal(changed)
			}
			if action != "reply" {
				if _, err := repo.GetFollowUp(ctx, first.ID); !errors.Is(err, followups.ErrNotFound) {
					t.Fatal(err)
				}
			}
			changed = finish("fresh", changed[0], "Aprovado", now)
			if len(changed) != 1 || changed[0].State != "done" || changed[0].AnswerMessageID != "fresh" ||
				changed[0].AnswerVerdict != "accepted" || changed[0].AnswerText != "Aprovado" {
				t.Fatal(changed)
			}
			saved, err = repo.GetFollowUp(ctx, second.ID)
			if err != nil || saved.AnswerChanged(changed[0]) || saved.State != "done" {
				t.Fatalf("committed = %+v, %v", saved, err)
			}
		})
	}
}
