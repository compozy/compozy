package globaldb

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/actor"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/dsl"
	"github.com/compozy/compozy/internal/store"
)

type loopRunScanner interface {
	Scan(dest ...any) error
}

type loopRunScanValues struct {
	run                 looppkg.Run
	goalLinkID          string
	goalRequestKey      string
	goalObjectiveDigest string
	grantCeiling        string
	runID               string
	workspaceID         string
	status              string
	reattempt           string
	budgetOnExceeded    string
	createdAtRaw        string
	startedAtRaw        string
	lastProgressAtRaw   string
	completedAtRaw      sql.NullString
	activeHumanRaw      string
	startMetadataRaw    string
	parentID            sql.NullString
	pauseRequested      int
	pauseReason         sql.NullString
	controlActorKind    sql.NullString
	controlActorID      sql.NullString
	controlRequested    sql.NullString
	inputsRaw           string
	startedByKind       string
	startedByRef        string
	startedOriginKind   string
	startedOriginRef    string
	originKind          string
	originSessionID     sql.NullString
	originProfileRef    sql.NullString
	originPolicy        sql.NullString
	originCreation      sql.NullString

	bestGeneration  sql.NullInt64
	bestScore       sql.NullFloat64
	completionState string
	forkedFromRunID sql.NullString
	forkedFromGen   sql.NullInt64
}

func scanLoopRun(row loopRunScanner) (looppkg.Run, error) {
	var values loopRunScanValues
	if err := values.scan(row); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return looppkg.Run{}, looppkg.ErrRunNotFound
		}
		return looppkg.Run{}, fmt.Errorf("store: scan loop run: %w", err)
	}
	return values.toRun()
}

func (v *loopRunScanValues) scan(row loopRunScanner) error {
	return row.Scan(
		&v.goalLinkID,
		&v.goalRequestKey,
		&v.goalObjectiveDigest,
		&v.grantCeiling,
		&v.runID,
		&v.run.ProfileID,
		&v.workspaceID,
		&v.run.LoopName,
		&v.status,
		&v.run.Historical,
		&v.run.Generation,
		&v.reattempt,
		&v.createdAtRaw,
		&v.startedAtRaw,
		&v.lastProgressAtRaw,
		&v.completedAtRaw,
		&v.run.DefinitionVersion,
		&v.run.DefinitionDigest,
		&v.run.ActiveGateID,
		&v.activeHumanRaw,
		&v.run.BudgetApprovalSeq,
		&v.startMetadataRaw,
		&v.run.BudgetTokens,
		&v.run.BudgetWallSec,
		&v.budgetOnExceeded,
		&v.run.TokensUsed,
		&v.parentID,
		&v.pauseRequested,
		&v.pauseReason,
		&v.controlActorKind,
		&v.controlActorID,
		&v.controlRequested,
		&v.inputsRaw,
		&v.run.IterationCap,
		&v.startedByKind,
		&v.startedByRef,
		&v.startedOriginKind,
		&v.startedOriginRef,
		&v.run.GoalContextNudgeRatio,
		&v.originKind,
		&v.originSessionID,
		&v.originProfileRef,
		&v.originPolicy,
		&v.originCreation,
		&v.bestGeneration,
		&v.bestScore,
		&v.completionState,
		&v.forkedFromRunID,
		&v.forkedFromGen,
	)
}

func (v *loopRunScanValues) toRun() (looppkg.Run, error) {
	run := v.run
	if v.grantCeiling != "" {
		run.SetGrantCeiling(v.grantCeiling)
	}
	run.ID = looppkg.RunID(v.runID)
	run.WorkspaceID = looppkg.WorkspaceID(v.workspaceID)
	run.Status = looppkg.Status(v.status)
	if !run.Status.Valid() {
		return looppkg.Run{}, fmt.Errorf(
			"%w: loop run %q status is invalid: %q",
			looppkg.ErrValidation,
			run.ID,
			v.status,
		)
	}
	completionState := looppkg.CompletionState(strings.TrimSpace(v.completionState))
	if !completionState.Valid() {
		return looppkg.Run{}, fmt.Errorf("%w: loop run %q completion state is invalid: %q",
			looppkg.ErrValidation, run.ID, v.completionState)
	}
	run.SetCompletionState(completionState)
	run.ReattemptStrategy = looppkg.ReattemptStrategy(v.reattempt)
	run.BudgetOnExceeded = dsl.BudgetExceeded(v.budgetOnExceeded)
	if err := applyLoopRunScanTimestamps(
		&run, v.createdAtRaw, v.startedAtRaw, v.lastProgressAtRaw, v.completedAtRaw,
	); err != nil {
		return looppkg.Run{}, err
	}
	if v.parentID.Valid {
		run.ParentLoopRunID = looppkg.RunID(v.parentID.String)
	}
	run.PauseRequested = v.pauseRequested != 0
	if v.pauseReason.Valid {
		run.SetPauseReason(strings.TrimSpace(v.pauseReason.String))
	}
	if err := applyLoopRunControlScan(&run, v); err != nil {
		return looppkg.Run{}, err
	}
	if err := applyLoopRunPayloadScan(&run, v); err != nil {
		return looppkg.Run{}, err
	}
	return run, nil
}

func applyLoopRunPayloadScan(run *looppkg.Run, v *loopRunScanValues) error {
	run.StartedBy = actor.Identity{
		Kind: actor.Kind(strings.TrimSpace(v.startedByKind)),
		Ref:  strings.TrimSpace(v.startedByRef),
	}
	run.StartedOrigin = actor.Origin{
		Kind: actor.OriginKind(strings.TrimSpace(v.startedOriginKind)),
		Ref:  strings.TrimSpace(v.startedOriginRef),
	}
	origin := looppkg.RunOrigin{
		GoalLinkID:          v.goalLinkID,
		GoalRequestKey:      v.goalRequestKey,
		GoalObjectiveDigest: v.goalObjectiveDigest,
		Kind:                looppkg.RunOriginKind(strings.TrimSpace(v.originKind)),
		SessionID:           strings.TrimSpace(v.originSessionID.String),
		CreationProfileRef:  strings.TrimSpace(v.originProfileRef.String),
		PolicySpecDigest:    strings.TrimSpace(v.originPolicy.String),
		CreationDigest:      strings.TrimSpace(v.originCreation.String),
	}.Normalize()
	if err := origin.Validate(); err != nil {
		return err
	}
	run.Origin = &origin
	if err := json.Unmarshal([]byte(v.inputsRaw), &run.Inputs); err != nil {
		return fmt.Errorf("store: decode loop run inputs: %w", err)
	}
	if run.Inputs == nil {
		run.Inputs = map[string]any{}
	}
	activeHumanCriteria := json.RawMessage(v.activeHumanRaw)
	if len(activeHumanCriteria) == 0 {
		activeHumanCriteria = json.RawMessage(`[]`)
	}
	if !json.Valid(activeHumanCriteria) {
		return fmt.Errorf("store: decode loop run active human criteria: %w", looppkg.ErrValidation)
	}
	run.SetActiveHumanCriteria(activeHumanCriteria)
	if err := json.Unmarshal([]byte(v.startMetadataRaw), &run.StartMetadata); err != nil {
		return fmt.Errorf("store: decode loop run start metadata: %w", err)
	}
	if run.StartMetadata == nil {
		run.StartMetadata = map[string]any{}
	}
	if err := applyLoopRunBest(run, v.bestGeneration, v.bestScore); err != nil {
		return err
	}
	if v.forkedFromRunID.Valid != v.forkedFromGen.Valid {
		return fmt.Errorf("%w: loop run %q fork lineage is incomplete", looppkg.ErrValidation, run.ID)
	}
	if v.forkedFromRunID.Valid {
		run.SetForkedFrom(&looppkg.ForkRef{
			RunID:      looppkg.RunID(strings.TrimSpace(v.forkedFromRunID.String)),
			Generation: v.forkedFromGen.Int64,
		})
	}
	return nil
}

func applyLoopRunScanTimestamps(
	run *looppkg.Run,
	createdAtRaw string,
	startedAtRaw string,
	lastProgressAtRaw string,
	completedAtRaw sql.NullString,
) error {
	createdAt, err := parseLoopRunTimestamp(createdAtRaw)
	if err != nil {
		return fmt.Errorf("store: parse loop run created_at: %w", err)
	}
	run.CreatedAt = createdAt
	startedAt, err := parseLoopRunTimestamp(startedAtRaw)
	if err != nil {
		return fmt.Errorf("store: parse loop run started_at: %w", err)
	}
	run.StartedAt = startedAt
	lastProgressAt, err := parseLoopRunTimestamp(lastProgressAtRaw)
	if err != nil {
		return fmt.Errorf("store: parse loop run last_progress_at: %w", err)
	}
	run.LastProgressAt = lastProgressAt
	if completedAtRaw.Valid {
		completedAt, err := parseLoopRunTimestamp(completedAtRaw.String)
		if err != nil {
			return fmt.Errorf("store: parse loop run completed_at: %w", err)
		}
		run.CompletedAt = new(completedAt)
	}
	return nil
}

type loopConfigScanValues struct {
	humanGateEnabled    int
	reattempt           sql.NullString
	enabledChecks       string
	iterationCap        sql.NullInt64
	budgetTokens        sql.NullInt64
	budgetWallSec       sql.NullInt64
	budgetOnExceeded    sql.NullString
	noProgressWindow    sql.NullInt64
	fanOutWidth         sql.NullInt64
	gateMaxRevisions    sql.NullInt64
	runtimeDefaultsJSON sql.NullString
	runtimeRulesJSON    sql.NullString
	environmentJSON     sql.NullString
}

func (v loopConfigScanValues) toConfig() (looppkg.LoopConfig, error) {
	cfg := looppkg.LoopConfig{
		HumanGateEnabled: new(v.humanGateEnabled != 0),
		EnabledChecks:    json.RawMessage(v.enabledChecks),
	}
	if v.reattempt.Valid {
		cfg.ReattemptStrategy = new(looppkg.ReattemptStrategy(v.reattempt.String))
	}
	if v.iterationCap.Valid {
		cfg.IterationCap = new(int(v.iterationCap.Int64))
	}
	if v.budgetTokens.Valid {
		cfg.BudgetTokens = new(int(v.budgetTokens.Int64))
	}
	if v.budgetWallSec.Valid {
		cfg.BudgetWallSec = new(int(v.budgetWallSec.Int64))
	}
	if v.budgetOnExceeded.Valid {
		cfg.BudgetOnExceeded = new(dsl.BudgetExceeded(v.budgetOnExceeded.String))
	}
	if v.noProgressWindow.Valid {
		cfg.NoProgressWindow = new(int(v.noProgressWindow.Int64))
	}
	if v.fanOutWidth.Valid {
		cfg.FanOutWidth = new(int(v.fanOutWidth.Int64))
	}
	if v.gateMaxRevisions.Valid {
		cfg.GateMaxRevisions = new(int(v.gateMaxRevisions.Int64))
	}
	if v.runtimeDefaultsJSON.Valid {
		var defaults looppkg.RuntimeDefaults
		if err := json.Unmarshal([]byte(v.runtimeDefaultsJSON.String), &defaults); err != nil {
			return looppkg.LoopConfig{}, fmt.Errorf("store: decode loop runtime defaults: %w", err)
		}
		cfg.RuntimeDefaults = &defaults
	}
	if v.runtimeRulesJSON.Valid {
		var rules []looppkg.RuntimeRule
		if err := json.Unmarshal([]byte(v.runtimeRulesJSON.String), &rules); err != nil {
			return looppkg.LoopConfig{}, fmt.Errorf("store: decode loop runtime rules: %w", err)
		}
		cfg.RuntimeRules = rules
	}
	if v.environmentJSON.Valid {
		var environment dsl.EnvironmentSpec
		if err := json.Unmarshal([]byte(v.environmentJSON.String), &environment); err != nil {
			return looppkg.LoopConfig{}, fmt.Errorf("store: decode loop environment: %w", err)
		}
		cfg.Environment = &environment
	}
	return cfg, nil
}

func parseLoopRunTimestamp(value string) (time.Time, error) {
	parsed, err := store.ParseTimestamp(value)
	if err == nil {
		return parsed, nil
	}
	rfc3339, parseErr := time.Parse(time.RFC3339Nano, strings.TrimSpace(value))
	if parseErr != nil {
		return time.Time{}, err
	}
	return rfc3339.UTC(), nil
}
