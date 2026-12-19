package cli

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
)

func overviewTestPayload() contract.ObserveOverviewPayload {
	cost := 1.25
	return contract.ObserveOverviewPayload{
		SchemaVersion: contract.ObserveOverviewSchemaVersion,
		GeneratedAt:   time.Date(2026, 7, 23, 12, 0, 0, 0, time.UTC),
		Attention: contract.OverviewAttentionPayload{
			Total:  3,
			ByKind: map[string]int{"approval": 1, "needs_input": 1, "failure": 1},
			Items:  []contract.OverviewAttentionItemPayload{},
		},
		Today: contract.OverviewTodayPayload{RunsCompleted: 5, RunsFailed: 1, SessionsFinished: 3},
		Outcomes: contract.OverviewOutcomesPayload{
			WindowDays: 14, Completed: 118, Failed: 7, Canceled: 4, SuccessPct: 91.5,
		},
		Usage: contract.OverviewUsagePayload{
			WindowDays:    30,
			RetentionDays: 7,
			Truncated:     true,
			TotalTokens:   1_400_000,
			EstimatedCost: &cost,
			CostCurrency:  "USD",
			CostStatus:    "estimated",
		},
		Pulse: contract.OverviewPulsePayload{
			WindowDays: 14,
			Busiest:    &contract.OverviewPulseBucketPayload{Weekday: 2, Hour: 14, Events: 42},
			LongestSession: &contract.OverviewLongestSessionPayload{
				SessionID:       "sess-long",
				AgentName:       "writer",
				DurationSeconds: 8040,
				Date:            "2026-07-22",
			},
		},
		System: contract.OverviewSystemPayload{HookRunsToday: 24, HookFailuresToday: 0, RetentionDays: 7},
	}
}

func TestObserveLanguage(t *testing.T) {
	t.Run("Should format times, costs and plural counts without changing the overview payload", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		overview := overviewTestPayload()
		overview.System.HookRunsToday = 1
		overview.System.HookFailuresToday = 1
		overview.Usage.RetentionDays = 1
		overview.Pulse.LongestSession.AgentName = "waiting"
		text := renderObserveOverviewHuman(&overview)
		for _, want := range []string{
			"Resultados · últimos 14 dias", "1.400.000", "1,25 USD (estimado)", "limitada a 1 dia",
			"ter. 14:00 · 42 eventos", "waiting · 2h 14m · 22/07/2026", "1 execução · 1 falha",
		} {
			if !strings.Contains(text, want) {
				t.Fatalf("missing %q in %q", want, text)
			}
		}
		if overview.Pulse.LongestSession.Date != "2026-07-22" || overview.Usage.CostStatus != "estimated" {
			t.Fatalf("modified overview = %+v", overview)
		}
		overview.Pulse = contract.OverviewPulsePayload{WindowDays: 1}
		if got := renderObserveOverviewHuman(&overview); !strings.Contains(got, "nenhum evento no período") {
			t.Fatalf("empty pulse = %q", got)
		}
	})
	t.Run("Should keep permission decisions and ISO dates in TOON", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		item := contract.PermissionDailyRollupPayload{
			Day:       "2026-04-03",
			AgentName: "waiting",
			Decision:  "deny",
			Count:     1234,
		}
		if got := strings.Join(OutputHuman.permissionRollupRow(item), "|"); got != "03/04/2026|waiting|negar|1.234" {
			t.Fatalf("human = %q", got)
		}
		if got := strings.Join(OutputToon.permissionRollupRow(item), "|"); got != "2026-04-03|waiting|deny|1234" {
			t.Fatalf("TOON = %q", got)
		}
	})
}

func TestObserveOverviewCommand(t *testing.T) {
	t.Parallel()

	t.Run("Should reject an explicit zero usage window before reading the overview", func(t *testing.T) {
		t.Parallel()
		called := false
		client := &stubClient{
			observeOverviewFn: func(context.Context, ObserveOverviewQuery) (contract.ObserveOverviewResponse, error) {
				called = true
				return contract.ObserveOverviewResponse{Overview: overviewTestPayload()}, nil
			},
		}
		stdout, _, err := executeRootCommand(t, newWorkspaceTestDeps(t, client),
			"observe", "overview", "--usage-window=0", "-o", "json")
		if err == nil || !strings.Contains(err.Error(), "--usage-window must be 7, 30, or 90") {
			t.Fatalf("explicit zero error = %v, output = %q", err, stdout)
		}
		if called {
			t.Fatal("invalid usage window reached the overview client")
		}
	})

	t.Run("Should return the raw overview payload for json output", func(t *testing.T) {
		t.Parallel()

		var captured ObserveOverviewQuery
		client := &stubClient{
			observeOverviewFn: func(_ context.Context, query ObserveOverviewQuery) (contract.ObserveOverviewResponse, error) {
				captured = query
				return contract.ObserveOverviewResponse{Overview: overviewTestPayload()}, nil
			},
		}
		deps := newWorkspaceTestDeps(t, client)

		stdout, _, err := executeRootCommand(
			t, deps,
			"observe", "overview", "-o", "json", "--workspace", "launch-hq", "--usage-window", "7",
		)
		if err != nil {
			t.Fatalf("executeRootCommand() error = %v", err)
		}

		if captured.Workspace != "launch-hq" || captured.UsageWindowDays != 7 {
			t.Fatalf("client query = %+v, want workspace and usage window forwarded", captured)
		}

		var decoded contract.ObserveOverviewPayload
		if err := json.Unmarshal([]byte(stdout), &decoded); err != nil {
			t.Fatalf("json.Unmarshal() error = %v", err)
		}
		if decoded.SchemaVersion != contract.ObserveOverviewSchemaVersion {
			t.Fatalf("schema_version = %q, want %q", decoded.SchemaVersion, contract.ObserveOverviewSchemaVersion)
		}
		if decoded.Attention.Total != 3 {
			t.Fatalf("decoded = %+v, want stubbed counters", decoded)
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal([]byte(stdout), &fields); err != nil {
			t.Fatalf("json.Unmarshal(fields) error = %v", err)
		}
		if _, found := fields["resolution_source"]; found {
			t.Fatalf("json output contains resolution_source, want raw overview payload: %s", stdout)
		}
	})

	t.Run("Should render human sections with truthful counters", func(t *testing.T) {
		t.Parallel()

		client := &stubClient{
			observeOverviewFn: func(context.Context, ObserveOverviewQuery) (contract.ObserveOverviewResponse, error) {
				return contract.ObserveOverviewResponse{Overview: overviewTestPayload()}, nil
			},
		}
		deps := newWorkspaceTestDeps(t, client)

		stdout, _, err := executeRootCommand(t, deps, "observe", "overview")
		if err != nil {
			t.Fatalf("executeRootCommand() error = %v", err)
		}

		for _, expected := range []string{
			"Needs you",
			"approvals",
			"runs completed",
			"Tue 14:00 · 42 events",
			"writer · 2h 14m · 2026-07-22",
			"bounded to 7 days",
			"24 runs · 0 failed",
		} {
			if !strings.Contains(stdout, expected) {
				t.Fatalf("human output missing %q in:\n%s", expected, stdout)
			}
		}
	})

	t.Run("Should emit one jsonl line per overview section", func(t *testing.T) {
		t.Parallel()

		client := &stubClient{
			observeOverviewFn: func(context.Context, ObserveOverviewQuery) (contract.ObserveOverviewResponse, error) {
				return contract.ObserveOverviewResponse{Overview: overviewTestPayload()}, nil
			},
		}
		deps := newWorkspaceTestDeps(t, client)

		stdout, _, err := executeRootCommand(t, deps, "observe", "overview", "-o", "jsonl")
		if err != nil {
			t.Fatalf("executeRootCommand() error = %v", err)
		}

		lines := strings.Split(strings.TrimSpace(stdout), "\n")
		if len(lines) != 8 {
			t.Fatalf("jsonl lines = %d, want meta + 7 sections:\n%s", len(lines), stdout)
		}
		var meta map[string]any
		if err := json.Unmarshal([]byte(lines[0]), &meta); err != nil {
			t.Fatalf("json.Unmarshal(meta line) error = %v", err)
		}
		if meta["section"] != "meta" || meta["schema_version"] != contract.ObserveOverviewSchemaVersion {
			t.Fatalf("meta line = %v, want section meta with schema_version", meta)
		}
		var first map[string]any
		if err := json.Unmarshal([]byte(lines[1]), &first); err != nil {
			t.Fatalf("json.Unmarshal(first section) error = %v", err)
		}
		if first["section"] != "attention" {
			t.Fatalf("first section = %v, want attention", first["section"])
		}
	})
}

func TestObserveActivityCommand(t *testing.T) {
	t.Parallel()
	t.Run("Should forward filters and preserve daily totals", func(t *testing.T) {
		t.Parallel()
		client := &stubClient{
			permissionRollupFn: func(_ context.Context, q PermissionRollupQuery) (contract.PermissionRollupResponse, error) {
				if q.Days != 7 || q.Agent != "coder" || !q.Unattended {
					t.Fatalf("query = %#v", q)
				}
				return contract.PermissionRollupResponse{
					Rollups: []contract.PermissionDailyRollupPayload{
						{Day: "2026-01-01", AgentName: "coder", Decision: "deny", Count: 3},
					},
				}, nil
			},
		}
		stdout, _, err := executeRootCommand(
			t,
			newWorkspaceTestDeps(t, client),
			"observe",
			"activity",
			"--days=7",
			"--agent=coder",
			"--unattended",
			"-o",
			"json",
		)
		if err != nil {
			t.Fatal(err)
		}
		var response contract.PermissionRollupResponse
		if err := json.Unmarshal([]byte(stdout), &response); err != nil {
			t.Fatal(err)
		}
		if len(response.Rollups) != 1 || response.Rollups[0].Count != 3 {
			t.Fatalf("response = %#v", response)
		}
	})
	for _, days := range []string{"0", "91", "-1"} {
		t.Run("Should reject invalid days "+days, func(t *testing.T) {
			t.Parallel()
			client := &stubClient{
				permissionRollupFn: func(context.Context, PermissionRollupQuery) (contract.PermissionRollupResponse, error) {
					t.Fatal("invalid request reached daemon")
					return contract.PermissionRollupResponse{}, nil
				},
			}
			_, _, err := executeRootCommand(t, newWorkspaceTestDeps(t, client), "observe", "activity", "--days="+days)
			if err == nil || !strings.Contains(err.Error(), "--days") {
				t.Fatalf("error = %v", err)
			}
		})
	}
}
