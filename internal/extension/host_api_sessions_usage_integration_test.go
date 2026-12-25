//go:build integration

package extensionpkg

import (
	"reflect"
	"strconv"
	"testing"
	"time"

	extensioncontract "github.com/compozy/compozy/internal/extension/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
)

const usageSummaryHostMethod = string(extensioncontract.HostAPIMethodSessionsUsageSummary)

func TestHostAPIIntegrationSessionsUsageSummary(t *testing.T) {
	t.Parallel()

	t.Run("Should include archived usage and preserve the single-session result [IT-015]", func(t *testing.T) {
		t.Parallel()
		env := newChildHostAPITestEnv(t, nil)
		env.grant(childTestExtension, []string{
			"sessions/children/create", "sessions/annotate", "sessions/usage", usageSummaryHostMethod,
		}, nil)
		parent := childHostTestParent(t, env, store.DefaultProfileID)
		params := childHostTestParams(t, env, parent)
		leadAnnotation := params.Annotation
		leadAnnotation.Kind, leadAnnotation.Name = "lead", "lead"
		mustAnnotateHostTestSession(t, env, parent, extensioncontract.SessionsAnnotateParams{
			InvocationID: params.InvocationID, Annotation: &leadAnnotation,
		})
		used := mustCreateHostTestChild(t, env, t.Context(), params).SessionID
		params.Annotation.Name = "unreported"
		missing := mustCreateHostTestChild(t, env, t.Context(), params).SessionID
		params.Annotation.Key = "other-group"
		mustCreateHostTestChild(t, env, t.Context(), params)
		recordHostUsage(t, env, used, 42)
		recordHostUsage(t, env, parent, 17)
		if _, err := env.sessions.ArchiveWithStop(t.Context(), env.workspaceID, used); err != nil {
			t.Fatal(err)
		}

		query := extensioncontract.SessionsUsageSummaryParams{
			WorkspaceID: env.workspaceID,
			Annotation:  extensioncontract.SessionAnnotationFilter{Namespace: childTestExtension, Key: "group"},
		}
		summary := hostUsageSummary(t, env, query)
		rows := make(map[string]extensioncontract.SessionUsage, len(summary.Sessions))
		for _, row := range summary.Sessions {
			rows[row.SessionID] = row.Usage
		}
		if summary.Complete || len(summary.Sessions) != 3 || len(rows) != 3 {
			t.Fatalf("partial summary = %#v", summary)
		}
		if usage, ok := rows[missing]; !ok || usage.TotalTokens != nil || usage.TurnCount != 0 {
			t.Fatalf("unreported session usage = %#v, present = %v", usage, ok)
		}
		if tokens := rows[parent].TotalTokens; tokens == nil || *tokens != 17 {
			t.Fatalf("lead tokens = %v", tokens)
		}
		single, err := callChildHost(t, env, t.Context(), childTestExtension, "sessions/usage",
			extensioncontract.SessionTargetParams{WorkspaceID: env.workspaceID, SessionID: used})
		if err != nil {
			t.Fatal(err)
		}
		var legacy extensioncontract.SessionUsage
		decodeResult(t, single, &legacy)
		if !reflect.DeepEqual(rows[used], legacy) || legacy.TotalTokens == nil || *legacy.TotalTokens != 42 ||
			legacy.TurnCount != 1 || legacy.TotalCost == nil || legacy.CostCurrency != "USD" {
			t.Fatalf("archived aggregate = %#v, legacy = %#v", rows[used], legacy)
		}
		recordHostUsage(t, env, missing, 0)
		if result := hostUsageSummary(t, env, query); !result.Complete {
			t.Fatalf("reported zero tokens should count as present: %#v", result)
		}
	})

	t.Run("Should return the tokens of each turn that has a receipt [IT-020]", func(t *testing.T) {
		t.Parallel()
		env := newChildHostAPITestEnv(t, nil)
		env.grant(childTestExtension, []string{"sessions/children/create", usageSummaryHostMethod}, nil)
		parent := childHostTestParent(t, env, store.DefaultProfileID)
		params := childHostTestParams(t, env, parent)
		member := mustCreateHostTestChild(t, env, t.Context(), params).SessionID
		foreign := insertUsageAnnotation(
			t, env, store.DefaultProfileID, env.addForeignWorkspace(t).ID, childTestExtension)
		recordHostTurnUsage(t, env, member, "one", 12)
		recordHostTurnUsage(t, env, member, "two", 30)
		recordHostTurnUsage(t, env, member, "zero", 0)
		recordHostTurnUsage(t, env, foreign, "one", 99)

		query := extensioncontract.SessionsUsageSummaryParams{
			WorkspaceID: env.workspaceID,
			Annotation:  extensioncontract.SessionAnnotationFilter{Namespace: childTestExtension, Key: "group"},
			Turns: []extensioncontract.SessionUsageTurns{
				{SessionID: member, TurnIDs: []string{"one", "two", "zero", "without-receipt"}},
				{SessionID: foreign, TurnIDs: []string{"one"}},
			},
		}
		result := hostUsageSummary(t, env, query)
		got := make(map[string]int64)
		for _, turn := range result.Turns {
			if turn.SessionID != member {
				t.Fatalf("a session of another workspace has a turn: %#v", turn)
			}
			got[turn.TurnID] = turn.TotalTokens
		}
		if want := map[string]int64{"one": 12, "two": 30, "zero": 0}; !reflect.DeepEqual(got, want) {
			t.Fatalf("turn tokens = %v, want %v", got, want)
		}
		if len(result.Sessions) != 1 || result.Sessions[0].Usage.TotalTokens == nil ||
			*result.Sessions[0].Usage.TotalTokens != 42 {
			t.Fatalf("the turns changed the session summary: %#v", result.Sessions)
		}
		query.Turns = []extensioncontract.SessionUsageTurns{{SessionID: member, TurnIDs: make([]string, 201)}}
		for i := range query.Turns[0].TurnIDs {
			query.Turns[0].TurnIDs[i] = strconv.Itoa(i)
		}
		_, err := callChildHost(t, env, t.Context(), childTestExtension, usageSummaryHostMethod, query)
		assertRPCErrorCode(t, err, HostAPIInvalidParamsCode)
	})

	t.Run("Should isolate annotation reads by extension, profile, and workspace [IT-015]", func(t *testing.T) {
		t.Parallel()
		env := newChildHostAPITestEnv(t, nil)
		env.grant(childTestExtension, []string{usageSummaryHostMethod}, nil)
		env.grant("other-provider", []string{usageSummaryHostMethod}, nil)
		namespace := childTestExtension
		foreign := env.addForeignWorkspace(t)
		insertUsageAnnotation(t, env, env.marketingID, env.workspaceID, namespace)
		insertUsageAnnotation(t, env, store.DefaultProfileID, foreign.ID, namespace)
		insertUsageAnnotation(t, env, store.DefaultProfileID, env.workspaceID, "other-provider")

		query := extensioncontract.SessionsUsageSummaryParams{
			WorkspaceID: env.workspaceID,
			Annotation:  extensioncontract.SessionAnnotationFilter{Namespace: namespace, Key: "group"},
		}
		if result := hostUsageSummary(t, env, query); !result.Complete || result.Sessions == nil ||
			len(result.Sessions) != 0 {
			t.Fatalf("empty scoped summary = %#v", result)
		}
		_, err := callChildHost(t, env, t.Context(), "other-provider", usageSummaryHostMethod, query)
		assertChildHostCode(t, err, "capability_denied")
		query.WorkspaceID = foreign.ID
		bound := withHostAPIInstanceKey(
			t.Context(),
			ProfileInstanceKey(namespace, store.DefaultProfileID, env.workspaceID),
		)
		_, err = callChildHost(t, env, bound, namespace, usageSummaryHostMethod, query)
		assertRPCErrorCode(t, err, HostAPIInvalidParamsCode)
		query.WorkspaceID, query.Annotation.Key = env.workspaceID, ""
		_, err = callChildHost(t, env, t.Context(), namespace, usageSummaryHostMethod, query)
		assertRPCErrorCode(t, err, HostAPIInvalidParamsCode)
	})
}

func hostUsageSummary(
	t *testing.T, env *hostAPITestEnv, query extensioncontract.SessionsUsageSummaryParams,
) extensioncontract.SessionsUsageSummaryResult {
	t.Helper()
	result, err := callChildHost(t, env, t.Context(), childTestExtension, usageSummaryHostMethod, query)
	if err != nil {
		t.Fatal(err)
	}
	var summary extensioncontract.SessionsUsageSummaryResult
	decodeResult(t, result, &summary)
	return summary
}

func recordHostUsage(t *testing.T, env *hostAPITestEnv, id string, tokens int64) {
	t.Helper()
	err := env.registry.UpdateTokenStats(t.Context(), store.TokenStatsUpdate{
		SessionID: id, AgentName: "coder", TotalTokens: &tokens, Turns: 1,
		CostAmount: new(0.02), CostCurrency: new("USD"),
		CostStatus: store.TokenCostStatusActual, CostSource: store.TokenCostSourceAgentReported,
	})
	if err != nil {
		t.Fatal(err)
	}
}

func recordHostTurnUsage(t *testing.T, env *hostAPITestEnv, id, turn string, tokens int64) {
	t.Helper()
	now := time.Now()
	recorded, err := env.registry.RecordTokenUsageOnce(t.Context(), store.TokenStatsUpdate{
		SessionID: id, TurnID: turn, AgentName: "coder", TotalTokens: &tokens, Turns: 1,
		CostStatus: "unknown", CostSource: "none", UpdatedAt: now,
	}, store.TokenUsageDailyUpdate{
		ProfileID: store.DefaultProfileID, Day: store.LocalDay(now), AgentName: "coder", TotalTokens: &tokens, Turns: 1,
		CostStatus: "unknown", CostSource: "none", UpdatedAt: now,
	})
	if err != nil || !recorded {
		t.Fatalf("record usage of turn %q = %v, %v", turn, recorded, err)
	}
}

func insertUsageAnnotation(t *testing.T, env *hostAPITestEnv, profile, workspace, namespace string) string {
	t.Helper()
	sess, err := env.sessions.CreateAccepted(t.Context(), &session.CreateAcceptedOpts{Session: session.CreateOpts{
		ProfileID: profile, Workspace: workspace, AgentName: "coder", Type: session.SessionTypeUser,
	}})
	if err != nil {
		t.Fatal(err)
	}
	err = env.registry.CompareAndSetSessionAnnotation(t.Context(), store.SessionAnnotationUpdate{
		SessionID: sess.ID, WorkspaceID: workspace, ProfileID: profile,
		Namespace:  namespace,
		Annotation: &store.SessionAnnotation{Namespace: namespace, Key: "group", Kind: "member", Name: "one"},
	})
	if err != nil {
		t.Fatal(err)
	}
	return sess.ID
}
