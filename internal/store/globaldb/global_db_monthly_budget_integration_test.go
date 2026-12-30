//go:build integration

package globaldb

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/store"
)

func TestMonthlyAdmissionIntegration(t *testing.T) {
	for _, tc := range []struct {
		name                           string
		shared, peer, foreign, blocked bool
	}{
		{name: "Should wait for earlier uncertain spend on the same agent", blocked: true},
		{name: "Should ignore peer history with an individual limit", peer: true},
		{name: "Should wait for uncertain spend from a peer that shares the limit", peer: true, shared: true, blocked: true},
		{name: "Should isolate shared limits by profile", peer: true, shared: true, foreign: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			path := t.TempDir() + "/" + GlobalDatabaseName
			copyCurrentSchemaGlobalDBSeed(t, path)
			now := time.Date(2026, 5, 1, 12, 0, 0, 0, time.Local)
			db, err := OpenGlobalDB(ctx, path, WithClock(func() time.Time { return now }))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := db.Close(context.WithoutCancel(ctx)); err != nil {
					t.Error(err)
				}
			})
			setupDailyBudgetBellFixture(t, db, now)
			const id = "receipt-bell"
			profile := store.DefaultProfileID
			if err := db.Instances().SetDailyBudgetLimits(ctx, id, agentinstance.DailyBudgetLimits{}); err != nil {
				t.Fatal(err)
			}
			limits := agentinstance.MonthlyBudgetLimits{Tokens: 100}
			scope := id
			if tc.shared {
				scope = agentinstance.GlobalBudgetScope
				err = db.SetGlobalMonthlyBudget(ctx, limits)
			} else {
				err = db.Instances().SetMonthlyBudget(ctx, profile, id, limits)
			}
			if err != nil {
				t.Fatal(err)
			}
			owner := id
			if tc.peer {
				owner = monthlyHistoryPeer(t, db, now, tc.foreign)
			}
			const missingOwner = `INSERT INTO agent_instance_daily_budget_uncertain_days
 (instance_id, day, source_session_id, recorded_at) VALUES (?, ?, 'missing-parent', ?)`
			if _, err := db.DB().
				ExecContext(ctx, missingOwner, owner, store.LocalDay(now), store.FormatTimestamp(now)); err != nil {
				t.Fatal(err)
			}
			admit := func(want bool) {
				t.Helper()
				allowed, trip, err := db.AdmitDailyBudgetTurn(ctx, "receipt-bell-main")
				if err != nil || allowed != want || trip != nil {
					t.Fatalf("admission on %v=%v trip=%v err=%v", now, allowed, trip, err)
				}
			}
			if tc.peer {
				admit(!tc.blocked)
			}
			now = now.AddDate(0, 0, 1)
			admit(!tc.blocked)
			const pause = `INSERT INTO monthly_budget_state(profile_id,scope,month,paused_at) VALUES(?,?,?,?)`
			if _, err := db.DB().
				ExecContext(ctx, pause, profile, scope, agentinstance.BudgetMonth(now), now.UnixMicro()); err != nil {
				t.Fatal(err)
			}
			err = db.Instances().ResumeMonthlyBudget(ctx, profile, scope)
			if tc.blocked && !errors.Is(err, agentinstance.ErrBudgetHistoryUncertain) || !tc.blocked && err != nil {
				t.Fatalf("resume=%v", err)
			}
			now = now.AddDate(0, 1, 0)
			if tc.blocked {
				admit(false)
				if err := db.Instances().ResumeMonthlyBudget(ctx, profile, scope); err != nil {
					t.Fatal(err)
				}
			}
			admit(true)
		})
	}

	t.Run("Should reject monthly limits on uncertain history", func(t *testing.T) {
		ctx := t.Context()
		path := t.TempDir() + "/" + GlobalDatabaseName
		copyCurrentSchemaGlobalDBSeed(t, path)
		now := time.Date(2026, 3, 6, 12, 0, 0, 0, time.Local)
		db, err := OpenGlobalDB(ctx, path, WithClock(func() time.Time { return now }))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		setupDailyBudgetBellFixture(t, db, now)
		const id = "receipt-bell"
		if err := db.Instances().SetDailyBudgetLimits(ctx, id, agentinstance.DailyBudgetLimits{}); err != nil {
			t.Fatal(err)
		}
		if err := db.MarkUncertainDailyBudgetDay(ctx, id, "receipt-bell-main", now); err != nil {
			t.Fatal(err)
		}
		limits := agentinstance.MonthlyBudgetLimits{Tokens: 100}
		if err := db.Instances().
			SetMonthlyBudget(ctx, store.DefaultProfileID, id, limits); !errors.Is(
			err,
			agentinstance.ErrBudgetHistoryUncertain,
		) {
			t.Fatalf("local cap error=%v", err)
		}
		if err := db.SetGlobalMonthlyBudget(ctx, limits); !errors.Is(err, agentinstance.ErrBudgetHistoryUncertain) {
			t.Fatalf("global cap error=%v", err)
		}
		if enabled, err := db.Instances().HasMonthlyLimits(ctx, id); err != nil || enabled {
			t.Fatalf("limits=%v error=%v", enabled, err)
		}
		now = now.AddDate(0, 1, 0)
		if err := db.SetGlobalMonthlyBudget(ctx, limits); err != nil {
			t.Fatal(err)
		}
	})
	for _, scope := range []string{"receipt-bell", agentinstance.GlobalBudgetScope} {
		t.Run("Should persist the "+scope+" monthly warning and pause over restarts [IT-012]", func(t *testing.T) {
			ctx := t.Context()
			path := t.TempDir() + "/" + GlobalDatabaseName
			copyCurrentSchemaGlobalDBSeed(t, path)
			now := time.Date(2026, 3, 1, 9, 0, 0, 0, time.Local)
			open := func() *GlobalDB {
				db, err := OpenGlobalDB(ctx, path, WithClock(func() time.Time { return now }))
				if err != nil {
					t.Fatal(err)
				}
				return db
			}
			db := open()
			t.Cleanup(func() {
				if err := db.Close(context.Background()); err != nil {
					t.Error(err)
				}
			})
			setupDailyBudgetBellFixture(t, db, now)
			const id = "receipt-bell"
			const sessionID = "receipt-bell-main"
			profile := store.DefaultProfileID
			if err := db.Instances().SetDailyBudgetLimits(ctx, id, agentinstance.DailyBudgetLimits{}); err != nil {
				t.Fatal(err)
			}
			local, global := int64(100), int64(200)
			if scope == agentinstance.GlobalBudgetScope {
				local, global = 0, 100
			}
			if err := db.Instances().
				SetMonthlyBudget(ctx, profile, id, agentinstance.MonthlyBudgetLimits{Tokens: local}); err != nil {
				t.Fatal(err)
			}
			publish := func() {
				limits := agentinstance.MonthlyBudgetLimits{Tokens: global}
				if global > 0 {
					// Unpriced receipts count against tokens but cannot exhaust the monthly USD limit.
					limits.USD = 1
				}
				if err := db.SetGlobalMonthlyBudget(ctx, limits); err != nil {
					t.Fatal(err)
				}
			}
			publish()
			if guarded, err := db.DailyBudgetSessionHasEnforcement(ctx, sessionID); err != nil || !guarded {
				t.Fatalf("monthly guard=%v err=%v", guarded, err)
			}
			sessions, err := db.ListDailyBudgetReconcileSessions(ctx, "")
			if err != nil || len(sessions) != 1 || sessions[0].ID != sessionID {
				t.Fatalf("recovery sessions=%v err=%v", sessions, err)
			}
			receipt := func(index int, tokens int64) {
				stats := store.TokenStatsUpdate{
					SessionID:   sessionID,
					TurnID:      "monthly-" + strconv.Itoa(index),
					AgentName:   "writer",
					TotalTokens: &tokens,
					CostStatus:  "unknown",
					CostSource:  "none",
					Turns:       1,
					UpdatedAt:   now,
				}
				daily := store.TokenUsageDailyUpdate{
					ProfileID:   profile,
					Day:         store.LocalDay(now),
					AgentName:   "writer",
					TotalTokens: &tokens,
					CostStatus:  "unknown",
					CostSource:  "none",
					Turns:       1,
					UpdatedAt:   now,
				}
				if accepted, err := db.RecordTokenUsageOnce(ctx, stats, daily); err != nil || !accepted {
					t.Fatalf("receipt accepted=%v err=%v", accepted, err)
				}
			}
			admit := func(want bool) {
				t.Helper()
				allowed, trip, err := db.AdmitDailyBudgetTurn(ctx, sessionID)
				if err != nil || allowed != want || trip != nil {
					t.Fatalf("allowed=%v trip=%v err=%v", allowed, trip, err)
				}
			}
			for n, tokens := range []int64{79, 1, 20} {
				now = now.AddDate(0, 0, 4)
				receipt(n, tokens)
				if n > 0 {
					if err := db.Close(ctx); err != nil {
						t.Fatal(err)
					}
					db = open()
					publish()
				}
				admit(n != 2)
				status, err := db.Instances().MonthlyBudget(ctx, profile, scope)
				if err != nil || status.Notified != (n > 0) || status.Paused != (n == 2) || !status.HasUnpricedUsage ||
					status.UsedTokens != []int64{79, 80, 100}[n] {
					t.Fatalf("status=%+v err=%v", status, err)
				}
				var notices int
				if err := db.DB().
					QueryRowContext(ctx, "SELECT count(*) FROM operator_notice_outbox WHERE action='review_monthly_budget'").
					Scan(&notices); err != nil ||
					notices != min(n, 1) {
					t.Fatalf("notices=%d err=%v", notices, err)
				}
			}
			for _, req := range []store.SessionInputQueueInsert{
				{ID: "agent", SessionID: sessionID, Text: "Automated", OriginClass: store.SessionInputOriginClassHuman, QueueCap: 4, Now: now},
				{ID: "operator", SessionID: sessionID, Text: "Review", OriginClass: store.SessionInputOriginClassHuman, HumanIngress: true, QueueCap: 4, Now: now.Add(time.Minute)},
			} {
				if _, _, err := db.EnqueueSessionInput(ctx, req); err != nil {
					t.Fatal(err)
				}
			}
			if entry, ok, err := db.ClaimNextSessionInput(
				ctx,
				sessionID,
				now.Add(time.Minute),
			); err != nil || !ok ||
				entry.ID != "operator" {
				t.Fatalf("operator claim=%s ok=%v err=%v", entry.ID, ok, err)
			}
			receipt(3, 2)
			if status, err := db.Instances().
				MonthlyBudget(ctx, profile, scope); err != nil || status.UsedTokens != 102 ||
				!status.Paused {
				t.Fatalf("operator cost=%+v err=%v", status, err)
			}
			setLimit := func(tokens int64) {
				t.Helper()
				if scope == agentinstance.GlobalBudgetScope {
					global = tokens
					publish()
					return
				}
				limits := agentinstance.MonthlyBudgetLimits{Tokens: tokens}
				if err := db.Instances().SetMonthlyBudget(ctx, profile, id, limits); err != nil {
					t.Fatal(err)
				}
			}
			resume := func() {
				t.Helper()
				if err := db.Instances().ResumeMonthlyBudget(ctx, profile, scope); err != nil {
					t.Fatal(err)
				}
				admit(true)
			}
			setLimit(110)
			admit(false)
			resume()
			status, err := db.Instances().MonthlyBudget(ctx, profile, scope)
			if err != nil || status.Paused || !status.Resumed || status.UsedTokens != 102 {
				t.Fatalf("resume below raised limit: %+v, error %v", status, err)
			}
			receipt(4, 8)
			admit(false)
			status, err = db.Instances().MonthlyBudget(ctx, profile, scope)
			if err != nil || !status.Paused || status.Resumed || status.UsedTokens != 110 {
				t.Fatalf("second crossing: %+v, error %v", status, err)
			}
			resume()
			setLimit(110)
			receipt(5, 1)
			admit(true)
			setLimit(120)
			receipt(6, 9)
			admit(false)
			var notices int
			if err := db.DB().QueryRowContext(ctx,
				"SELECT count(*) FROM operator_notice_outbox WHERE action='review_monthly_budget'",
			).Scan(&notices); err != nil || notices != 1 {
				t.Fatalf("monthly notices after limit changes = %d, error %v", notices, err)
			}
			if scope == agentinstance.GlobalBudgetScope {
				if err := db.Instances().ResumeMonthlyBudget(ctx, profile, id); err != nil {
					t.Fatal(err)
				}
				setLimit(200)
				admit(true)
				if shared, err := db.Instances().MonthlyBudget(ctx, profile, scope); err != nil || !shared.Paused {
					t.Fatalf("global pause after raising the limit = %+v, error %v", shared, err)
				}
				if localStatus, err := db.Instances().
					MonthlyBudget(ctx, profile, id); err != nil ||
					!localStatus.Resumed {
					t.Fatalf("individual exception after raising the limit = %+v, error %v", localStatus, err)
				}
				setLimit(120)
				admit(false)
				if err := db.Instances().ResumeMonthlyBudget(ctx, profile, id); err != nil {
					t.Fatal(err)
				}
				global = 0
				publish()
				admit(true)
				if shared, err := db.Instances().MonthlyBudget(ctx, profile, scope); err != nil || !shared.Paused {
					t.Fatalf("global pause after disabling the limit = %+v, error %v", shared, err)
				}
				setLimit(120)
				admit(false)
				global = 0
				publish()
				admit(false)
				if err := db.Instances().ResumeMonthlyBudget(ctx, profile, id); err != nil {
					t.Fatal(err)
				}
				admit(true)
				for _, tokens := range []int64{200, 0} {
					limits := agentinstance.MonthlyBudgetLimits{Tokens: tokens}
					if err := db.Instances().SetMonthlyBudget(ctx, profile, id, limits); err != nil {
						t.Fatal(err)
					}
					admit(true)
				}
				if _, err := db.DB().
					ExecContext(ctx, "UPDATE agent_instances SET main_session_id=NULL WHERE id=?", id); err != nil {
					t.Fatal(err)
				}
				global = 119
				publish()
				if _, err := db.DB().
					ExecContext(ctx, "UPDATE agent_instances SET main_session_id=? WHERE id=?", sessionID, id); err != nil {
					t.Fatal(err)
				}
				admit(false)
				if globalStatus, err := db.Instances().
					MonthlyBudget(ctx, profile, scope); err != nil ||
					!globalStatus.Paused {
					t.Fatalf("global=%+v err=%v", globalStatus, err)
				}
			}
			now = now.AddDate(0, 1, 0)
			admit(false)
			if err := db.Instances().ResumeMonthlyBudget(ctx, profile, scope); err != nil {
				t.Fatal(err)
			}
			admit(true)

			if current, err := db.Instances().
				MonthlyBudget(ctx, profile, scope); err != nil || current.Paused || current.Resumed ||
				current.UsedTokens != 0 {
				t.Fatalf("new month=%+v error=%v", current, err)
			}

			// In the new month, the same receipt reaches 80% of both limits.
			limits := agentinstance.MonthlyBudgetLimits{Tokens: 100}
			if err := db.Instances().SetMonthlyBudget(ctx, profile, id, limits); err != nil {
				t.Fatal(err)
			}
			global = limits.Tokens
			publish()
			receipt(7, 80)
			receipt(8, 1)
			admit(true)
			for _, resource := range []string{"agent_instance", "profile"} {
				if err := db.DB().QueryRowContext(ctx,
					`SELECT count(*) FROM operator_notice_outbox
					WHERE action='review_monthly_budget' AND created_at>=? AND resource=?`,
					store.FormatTimestamp(now), resource,
				).Scan(&notices); err != nil || notices != 1 {
					t.Fatalf("monthly notices for %s = %d, error %v", resource, notices, err)
				}
			}
		})
	}
}

func monthlyHistoryPeer(t *testing.T, db *GlobalDB, now time.Time, foreign bool) string {
	t.Helper()
	ctx := t.Context()
	profile := store.DefaultProfileID
	if foreign {
		profile = "00000000000000000000000001"
		if _, err := db.DB().ExecContext(ctx, `INSERT INTO profiles (id,name,color,icon,state,created_at)
 VALUES (?, 'other-budget-profile', '#E8572A', 'circle', 'active', ?)`, profile, store.FormatTimestamp(now)); err != nil {
			t.Fatal(err)
		}
	}
	peer, _, err := db.Instances().
		AdmitCreate(ctx, agentinstance.Instance{ProfileID: profile, AgentName: "peer", CreatedByKind: "human", PermissionCeiling: "{}"}, 10)
	if err != nil {
		t.Fatal(err)
	}
	return peer.ID
}
