package globaldb

import (
	"context"
	"strings"

	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

type loopConfigPatchFlags struct {
	HumanGate        bool
	Reattempt        bool
	EnabledChecks    bool
	IterationCap     bool
	BudgetTokens     bool
	BudgetWallSec    bool
	BudgetOnExceeded bool
	NoProgressWindow bool
	FanOutWidth      bool
	GateMaxRevisions bool
	RuntimeDefaults  bool
	RuntimeRules     bool
	Environment      bool
}

func loopConfigPatchFlagsForStore(original looppkg.LoopConfig, normalized looppkg.LoopConfig) loopConfigPatchFlags {
	return loopConfigPatchFlags{
		HumanGate:        normalized.HumanGateEnabled != nil || original.Cleared["human_gate_enabled"],
		Reattempt:        normalized.ReattemptStrategy != nil || original.Cleared["reattempt_strategy"],
		EnabledChecks:    len(original.EnabledChecks) > 0 || original.Cleared["enabled_checks_json"],
		IterationCap:     normalized.IterationCap != nil || original.Cleared["iteration_cap"],
		BudgetTokens:     normalized.BudgetTokens != nil || original.Cleared["budget_tokens"],
		BudgetWallSec:    normalized.BudgetWallSec != nil || original.Cleared["budget_wall_sec"],
		BudgetOnExceeded: normalized.BudgetOnExceeded != nil || original.Cleared["budget_on_exceeded"],
		NoProgressWindow: normalized.NoProgressWindow != nil || original.Cleared["no_progress_window"],
		FanOutWidth:      normalized.FanOutWidth != nil || original.Cleared["fan_out_width"],
		GateMaxRevisions: normalized.GateMaxRevisions != nil || original.Cleared["gate_max_revisions"],
		RuntimeDefaults:  normalized.RuntimeDefaults != nil || original.Cleared["runtime_defaults"],
		RuntimeRules:     original.RuntimeRules != nil || original.Cleared["runtime_rules"],
		Environment:      normalized.Environment != nil || original.Cleared["environment"],
	}
}

func upsertLoopConfigWithExecutor(
	ctx context.Context,
	exec globalSQLExecutor,
	workspaceID string,
	profileID string,
	loopName string,
	original looppkg.LoopConfig,
	normalized looppkg.LoopConfig,
) error {
	runtimeDefaultsJSON, err := nullableLoopConfigJSON(normalized.RuntimeDefaults)
	if err != nil {
		return err
	}
	var runtimeRulesValue any
	if normalized.RuntimeRules != nil {
		runtimeRulesValue = normalized.RuntimeRules
	}
	runtimeRulesJSON, err := nullableLoopConfigJSON(runtimeRulesValue)
	if err != nil {
		return err
	}
	environmentJSON, err := nullableLoopConfigJSON(normalized.Environment)
	if err != nil {
		return err
	}
	insert := sqlcgen.InsertLoopConfigIfMissingParams{
		ProfileID:           strings.TrimSpace(profileID),
		WorkspaceID:         workspaceID,
		LoopName:            loopName,
		HumanGateEnabled:    int64(boolPtrToInt(normalized.HumanGateEnabled)),
		ReattemptStrategy:   nullStringPtr(normalized.ReattemptStrategy),
		EnabledChecksJson:   enabledChecksForStore(normalized.EnabledChecks),
		IterationCap:        nullIntPtr(normalized.IterationCap),
		BudgetTokens:        nullIntPtr(normalized.BudgetTokens),
		BudgetWallSec:       nullIntPtr(normalized.BudgetWallSec),
		BudgetOnExceeded:    nullStringPtr(normalized.BudgetOnExceeded),
		NoProgressWindow:    nullIntPtr(normalized.NoProgressWindow),
		FanOutWidth:         nullIntPtr(normalized.FanOutWidth),
		GateMaxRevisions:    nullIntPtr(normalized.GateMaxRevisions),
		RuntimeDefaultsJson: runtimeDefaultsJSON,
		RuntimeRulesJson:    runtimeRulesJSON,
		EnvironmentJson:     environmentJSON,
	}
	queries := sqlcgen.New(exec)
	if err := queries.InsertLoopConfigIfMissing(ctx, insert); err != nil {
		return err
	}
	return queries.PatchLoopConfig(ctx, loopConfigPatchParams(
		insert,
		loopConfigPatchFlagsForStore(original, normalized),
	))
}
