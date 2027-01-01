package swarm

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

const (
	fieldRuntime     = "runtime"
	fieldLiveMembers = "live_members"
	fieldHelpers     = "helpers"
	fieldSpendTokens = "spend_tokens"
	liveMembersLabel = "Live members"
)

type limitsInput struct {
	controlInput
	LiveMembers *int            `json:"live_members,omitempty"`
	SpendTokens json.RawMessage `json:"spend_tokens,omitempty"`
	Helpers     *bool           `json:"helpers,omitempty"`
}

type limitsResult struct {
	Limits limits `json:"limits"`
}

func changeLimits(ctx context.Context, c call, in limitsInput) (limitsResult, error) {
	a, err := controlActor(ctx, c, in.controlInput, false)
	if err != nil {
		return limitsResult{}, err
	}
	release, err := c.db.controls.lock(ctx, a.swarmID)
	if err != nil {
		return limitsResult{}, err
	}
	defer release()
	unlock, err := c.db.lockLifecycle(ctx, a.swarmID)
	if err != nil {
		return limitsResult{}, err
	}
	defer unlock()
	var result limitsResult
	err = c.db.write(ctx, func(tx *sql.Tx) error {
		if err := requireMutableSwarm(ctx, tx, a.swarmID); err != nil {
			return err
		}
		return applyLimits(ctx, tx, a.swarmID, in, &result.Limits)
	})
	if err == nil && len(in.SpendTokens) != 0 && result.Limits.SpendTokens != nil {
		if checkErr := checkSpendLimit(ctx, c, a.swarmID, nil); checkErr != nil {
			slog.WarnContext(
				ctx,
				"Could not check the updated swarm spend limit",
				"swarm_id",
				a.swarmID,
				"error",
				checkErr,
			)
		}
	}
	return result, err
}

func applyLimits(ctx context.Context, tx *sql.Tx, id string, in limitsInput, result *limits) error {
	var instance bool
	err := tx.QueryRowContext(ctx, `SELECT limit_live_members, limit_spend_tokens, helpers_enabled,instance_led FROM swarms
		WHERE id = ?`, id).
		Scan(&result.LiveMembers, &result.SpendTokens, &result.Helpers, &instance)
	if err != nil {
		return err
	}
	if instance {
		if in.Helpers != nil && *in.Helpers {
			return instanceRefusal(codeChildDepth, nil)
		}
		if len(in.SpendTokens) != 0 && string(in.SpendTokens) != "null" {
			return invalidLimit("Spend limit", fieldSpendTokens, "the limits of the agent apply to this Swarm")
		}
	}
	previous := *result
	if in.LiveMembers != nil {
		if err := validateLiveLimit(ctx, tx, id, *in.LiveMembers); err != nil {
			return err
		}
		result.LiveMembers = *in.LiveMembers
	}
	if len(in.SpendTokens) != 0 {
		var spendTokens *int64
		if err := json.Unmarshal(in.SpendTokens, &spendTokens); err != nil ||
			(spendTokens != nil && *spendTokens <= 0) {
			return invalidLimit("Spend limit", fieldSpendTokens, "use a whole number of 1 or more, or clear the limit")
		}
		result.SpendTokens = spendTokens
	}
	if in.Helpers != nil {
		result.Helpers = *in.Helpers
	}
	if previous.LiveMembers == result.LiveMembers && previous.Helpers == result.Helpers &&
		sameSpendLimit(previous.SpendTokens, result.SpendTokens) {
		return nil
	}
	_, err = tx.ExecContext(ctx, `UPDATE swarms SET limit_live_members = ?, limit_spend_tokens = ?,
		helpers_enabled = ? WHERE id = ?`, result.LiveMembers, result.SpendTokens, result.Helpers, id)
	if err != nil {
		return err
	}
	return appendSystemMessage(ctx, tx, id, "Swarm limits updated.")
}

func sameSpendLimit(left, right *int64) bool {
	return left == right || (left != nil && right != nil && *left == *right)
}

// invalidLimit names the limit as the form does, because the panel shows this message to a person.
// The details keep the field ID for agents.
func invalidLimit(label, field, reason string) error {
	return failure("invalid_input", label+": "+reason+".", details{"field": field, fieldReason: reason})
}

func validateLiveLimit(ctx context.Context, tx *sql.Tx, id string, limit int) error {
	if limit < 1 || limit > maxLiveMembers {
		return invalidLimit(liveMembersLabel, fieldLiveMembers, "use a whole number from 1 to 64")
	}
	var occupied int
	err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM members
		WHERE swarm_id = ? AND kind <> 'lead' AND state IN ('adding', 'live')`, id).Scan(&occupied)
	if err != nil {
		return err
	}
	if limit < occupied {
		return invalidLimit(liveMembersLabel, fieldLiveMembers,
			fmt.Sprintf("use at least %d for the current roster and pending adds", occupied))
	}
	return nil
}

type runtimeInput struct {
	memberInput
	Runtime contracts.SessionRuntimeSelectionPayload `json:"runtime"`
}

type runtimeResult struct {
	Name      string                                  `json:"name"`
	Runtime   contracts.PromptRuntimeSelectionPayload `json:"runtime"`
	Effective string                                  `json:"effective"`
}

func setRuntime(ctx context.Context, c call, in runtimeInput) (runtimeResult, error) {
	a, err := controlActor(ctx, c, in.controlInput, true)
	if err != nil {
		return runtimeResult{}, err
	}
	if strings.TrimSpace(in.Runtime.Provider) == "" {
		return runtimeResult{}, invalid("runtime.provider", "provide a runtime provider")
	}
	unlock, err := lockRestartTarget(ctx, c, a, in.Name, "")
	if err != nil {
		return runtimeResult{}, err
	}
	defer unlock()
	m, err := liveControlTarget(ctx, c.db, a, in.Name)
	if err != nil {
		return runtimeResult{}, err
	}
	if c.db.readOnly {
		return runtimeResult{}, invalidState("read_only")
	}
	return updateMemberRuntime(ctx, c, a.swarmID, m, in.Runtime)
}

func updateMemberRuntime(
	ctx context.Context, c call, id string, m lifecycleMember, runtime contracts.SessionRuntimeSelectionPayload,
) (runtimeResult, error) {
	var before, after contracts.SessionStatus
	if err := c.host.Request(ctx, sdk.HostAPIMethodSessionsStatus, target(c, m.sessionID), &before); err != nil {
		return runtimeResult{}, err
	}
	var previous *contracts.PromptRuntimeSelectionPayload
	if err := json.Unmarshal([]byte(m.runtimeJSON), &previous); err != nil {
		return runtimeResult{}, err
	}
	if previous == nil {
		previous = before.Runtime.Selected
		if previous == nil {
			previous = effectiveSelection(before.Runtime)
		}
	}
	params := contracts.SessionRuntimeSetParams{
		WorkspaceID: c.workspace, SessionID: m.sessionID, Runtime: runtime,
		ExpectedRevision: &before.Runtime.SelectionRevision,
	}
	method := sdk.HostAPIMethod(contracts.HostAPIMethodSessionsRuntimeSet)
	if err := c.host.Request(ctx, method, params, &after); err != nil {
		return runtimeResult{}, runtimeChangeError(err)
	}
	if after.Runtime.Selected == nil {
		return runtimeResult{}, errors.New("swarm: the daemon did not return the saved runtime selection")
	}
	next := *after.Runtime.Selected
	result := runtimeResult{Name: m.name, Runtime: next, Effective: "next_turn"}
	err := recordRuntimeChange(ctx, c.db, id, m.name, previous, next)
	return result, err
}

func runtimeChangeError(err error) error {
	if isMissingWakeSession(err) {
		return invalidState(stateRetired)
	}
	if _, ok := errors.AsType[*sdk.RPCError](err); !ok {
		return err
	}
	return failure(codeRuntimeUnavailable, "The daemon rejected the requested member runtime.", nil)
}

func recordRuntimeChange(
	ctx context.Context, db *swarmStore, id, name string,
	previous *contracts.PromptRuntimeSelectionPayload, next contracts.PromptRuntimeSelectionPayload,
) error {
	raw, err := json.Marshal(next)
	if err != nil {
		return err
	}
	return db.write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(
			ctx,
			"UPDATE members SET runtime_json = ? WHERE swarm_id = ? AND name = ?",
			raw,
			id,
			name,
		)
		if err != nil {
			return err
		}
		return appendSystemMessage(ctx, tx, id, fmt.Sprintf("Runtime for %s changed from %s to %s.",
			name, runtimeLabel(previous), runtimeLabel(&next)))
	})
}

func runtimeLabel(runtime *contracts.PromptRuntimeSelectionPayload) string {
	if runtime == nil {
		return "the default runtime"
	}
	label := runtime.Provider
	if runtime.Model != "" {
		label += "/" + runtime.Model
	}
	if runtime.ReasoningEffort != "" {
		label += " (" + string(runtime.ReasoningEffort) + ")"
	}
	return label
}
