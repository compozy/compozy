package swarm

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

const (
	addTimeout      = 2 * time.Minute
	checkoutOwn     = "own"
	checkoutShared  = "shared"
	addStepReserved = 0
	addStepCreating = 1
	addStepRecorded = 2
	addStepBriefed  = 3
	addStepLive     = 4
	addStepRetired  = 5
)

type addInput struct {
	Name       string                                   `json:"name"`
	Group      string                                   `json:"group,omitempty"`
	Assignment string                                   `json:"assignment"`
	Brief      string                                   `json:"brief"`
	Workspace  string                                   `json:"workspace"`
	Runtime    *contracts.PromptRuntimeSelectionPayload `json:"runtime,omitempty"`
	Agent      string                                   `json:"agent,omitempty"`
	RequestID  string                                   `json:"request_id"`
}

type addResult struct {
	Name        string                              `json:"name"`
	SessionID   string                              `json:"session_id"`
	BriefSeq    int                                 `json:"brief_seq"`
	Worktree    *contracts.SessionChildWorktreeInfo `json:"worktree,omitempty"`
	Uncommitted int                                 `json:"uncommitted_in_caller"`
	Grant       string                              `json:"grant"`
	Next        string                              `json:"next,omitempty"`
	Warnings    []string                            `json:"warnings,omitempty"`
}

type addIntent struct {
	addResult
	actor       actor
	input       addInput
	epoch       int
	state       string
	step        int
	failureCode string
	worktreeID  string
	branch      string
	runtime     *contracts.PromptRuntimeSelectionPayload
}

func (p *provider) add(ctx context.Context, c call, in addInput) (addResult, error) {
	if c.caller.Kind != callerSession || c.caller.SessionID == "" {
		return addResult{}, forbidden("a swarm lead or member")
	}
	if err := requireRequestID(in.RequestID); err != nil {
		return addResult{}, err
	}
	var warnings []string
	in.Assignment, warnings = shortenAssignment(in.Assignment)
	addCtx, cancel := context.WithTimeout(ctx, addTimeout)
	defer cancel()
	result, err := p.addMember(addCtx, c, in)
	if err != nil {
		return addResult{}, interruptedAdd(ctx, in.Name, err)
	}
	result.Warnings = warnings
	return result, nil
}

func (p *provider) addMember(ctx context.Context, c call, in addInput) (addResult, error) {
	a, err := c.actor(ctx)
	if err != nil {
		return addResult{}, err
	}
	if a.role == roleMember {
		if err := checkRestartConflict(ctx, c.db, a.swarmID, a.name); err != nil {
			return addResult{}, err
		}
	}
	in.RequestID = a.addKey(in.RequestID)
	unlock, err := p.intents.lock(ctx, addLockKey(c, c.caller.SessionID, in.RequestID))
	if err != nil {
		return addResult{}, fmt.Errorf("reserve Swarm add request: %w", err)
	}
	defer unlock()
	var intent addIntent
	err = c.db.write(ctx, func(tx *sql.Tx) error {
		var err error
		intent, err = reserveAdd(ctx, tx, c.caller.SessionID, in)
		return err
	})
	if err != nil {
		return addResult{}, err
	}
	switch intent.state {
	case stateLive:
		return intent.result(true), nil
	case stateAddFailed:
		return addResult{}, addFailure(intent.failureCode)
	case stateRetired:
		if intent.step == addStepRetired {
			return addResult{}, invalidState(stateRetired)
		}
	}

	return runAdd(ctx, c, &intent)
}

func addLockKey(c call, sessionID, key string) string {
	return "add\x00" + c.workspace + "\x00" + sessionID + "\x00" + key
}

func runAdd(ctx context.Context, c call, m *addIntent) (addResult, error) {
	if m.SessionID == "" {
		if err := provisionChild(ctx, c, m); err != nil {
			return addResult{}, repairFencedAdd(ctx, c, m, err)
		}
	}
	unlock, err := c.db.lockLifecycle(ctx, m.actor.swarmID)
	if err != nil {
		return addResult{}, err
	}
	defer unlock()
	if err := prepareFirstPrompt(ctx, c, m); err != nil {
		return addResult{}, repairFencedAdd(ctx, c, m, err)
	}
	if err := sendFirstPrompt(ctx, c, m); err != nil {
		return addResult{}, repairFencedAdd(ctx, c, m, err)
	}
	err = c.db.write(ctx, func(tx *sql.Tx) error {
		if err := checkAddFence(ctx, tx, m); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE members SET state = 'live', add_step = ?
			WHERE swarm_id = ? AND name = ?`, addStepLive, m.actor.swarmID, m.Name)
		return err
	})
	if err != nil {
		return addResult{}, repairFencedAdd(ctx, c, m, err)
	}
	return m.result(false), nil
}

func (m *addIntent) result(replay bool) addResult {
	res := m.addResult
	res.Next = addNextHint(m.actor, m.Name, m.BriefSeq, replay)
	return res
}

func addNextHint(a actor, name string, briefSeq int, replay bool) string {
	if a.role == roleMember {
		if replay {
			return fmt.Sprintf(
				"Helper %s already exists from brief #%d. "+
					"Call ext__swarm__read to check its existing reports before you wait for another. "+
					"Land its work in your working copy. Retire %s before you call ext__swarm__done.",
				name, briefSeq, name,
			)
		}
		return fmt.Sprintf(
			"Swarm recorded brief #%d and admitted the first prompt for helper %s. "+
				"Tell @%s to mention @%s only in a report that you must act on. "+
				"Its done, blocked, and error reports also wake the lead. "+
				"Land its work in your working copy. Retire %s before you call ext__swarm__done.",
			briefSeq, name, name, a.name, name,
		)
	}
	if replay {
		return fmt.Sprintf(
			"Member %s already exists from brief #%d. "+
				"Call ext__swarm__read to check its existing reports before you wait for another.",
			name, briefSeq,
		)
	}
	return fmt.Sprintf(
		"Swarm recorded brief #%d and admitted the first prompt for %s. "+
			"Add any other members, then end your turn and wait for its report. Do not poll.",
		briefSeq, name,
	)
}

func provisionChild(ctx context.Context, c call, m *addIntent) error {
	// A reserved add may have created a child before its reply was lost. Replay the
	// stored creation intent before attempting fence compensation in that case.
	if m.step == addStepReserved {
		if err := prepareChildRuntime(ctx, c, m); err != nil {
			return err
		}
	}
	landing, err := landingForChild(ctx, c.db, m.actor.swarmID, m.actor.name)
	if err != nil {
		return err
	}
	params := contracts.SessionsChildCreateParams{
		LandingWorktreeID: landing,
		InvocationID:      c.invocation, Agent: m.input.Agent, Name: m.Name, Runtime: m.runtime, GrantOwnTools: true,
		Annotation: contracts.SessionAnnotationPayload{
			Namespace: Name, Key: m.actor.swarmID, Kind: roleMember, Name: m.Name, Fold: true,
		},
	}
	if m.input.Workspace == checkoutOwn {
		params.Worktree = &contracts.SessionChildWorktree{
			ID:     m.worktreeID,
			Name:   "swarm-" + m.actor.swarmID[3:] + "-" + m.Name,
			Branch: m.branch,
			Base:   "caller_head",
		}
	}
	result, err := c.host.CreateChildSession(ctx, params)
	if err != nil {
		return settleChildError(ctx, c, m, err)
	}
	m.SessionID, m.Worktree = result.SessionID, result.Worktree
	m.Uncommitted, m.Grant = result.UncommittedInCaller, firstNonempty(result.Grant, "skipped")
	return recordChild(ctx, c, m)
}

func prepareChildRuntime(ctx context.Context, c call, m *addIntent) error {
	if err := checkAddFence(ctx, c.db, m); err != nil {
		return err
	}
	runtime := m.input.Runtime
	if runtime == nil {
		var session contracts.SessionStatus
		err := c.host.Request(ctx, sdk.HostAPIMethodSessionsStatus, target(c, c.caller.SessionID), &session)
		if err != nil {
			return err
		}
		runtime = memberSelection(&session)
		if runtime == nil {
			return invalid(fieldRuntime, "the caller has no resolved runtime; specify a runtime explicitly")
		}
	}
	m.runtime = runtime
	return journalChildAttempt(ctx, c.db, m)
}

func effectiveSelection(selection contracts.SessionRuntimePayload) *contracts.PromptRuntimeSelectionPayload {
	if runtime := selection.Effective; runtime != nil {
		return &contracts.PromptRuntimeSelectionPayload{
			Provider: runtime.Provider, Model: runtime.Model, ReasoningEffort: runtime.ReasoningEffort,
			Speed: runtime.Speed, ACPOptions: runtime.ACPOptions,
		}
	}
	if selection.Selected != nil {
		return selection.Selected
	}
	return selection.Requested
}

func settleChildError(ctx context.Context, c call, m *addIntent, err error) error {
	code, _ := hostError(err)
	rpc, isRPC := errors.AsType[*sdk.RPCError](err)
	refusal := instanceRefusal(code, err)
	switch {
	case code == "invocation_not_found" || !isRPC:
		return err
	case refusal != nil || code == codeRuntimeUnavailable || code == codeParentPolicyRestricted ||
		code == "workspace_not_git_backed" || rpc.Code == -32602:
		if code == "" {
			code = "child_create_failed"
		}
		_, cleanupErr := c.db.ExecContext(ctx, `UPDATE members SET state = 'add_failed', last_provider_error = ?
			WHERE swarm_id = ? AND name = ? AND state = 'adding'`, code, m.actor.swarmID, m.Name)
		if refusal != nil {
			return errors.Join(refusal, cleanupErr)
		}
		return errors.Join(addFailure(code), cleanupErr)
	default:
		return err
	}
}

func addFailure(code string) error {
	if refusal := instanceRefusal(code, nil); refusal != nil {
		return refusal
	}
	switch code {
	case codeRuntimeUnavailable:
		return failure(code, "The requested member runtime is unavailable.", nil)
	case "workspace_not_git_backed":
		return failure(
			code,
			"This workspace is not Git-backed. Use workspace mode shared.",
			details{"workspace": checkoutShared},
		)
	case codeParentPolicyRestricted:
		return failure(code, "Add members from a session without a parent tool restriction.", nil)
	case codeAddInterrupted:
		return failure(code, "Recovery stopped this add before the member started. "+
			"Add the member again with a new name and a new request_id.", nil)
	default:
		return failure(firstNonempty(code, "child_create_failed"), "CompozyOS could not create the member.",
			details{fieldReason: code})
	}
}

func repairFencedAdd(ctx context.Context, c call, m *addIntent, err error) error {
	if domainError(err) != codeSwarmState {
		return err
	}
	if m.SessionID == "" {
		return errors.Join(err, retireAdd(ctx, c.db, m))
	}
	member, lookupErr := readLifecycleMember(ctx, c.db, m.actor.swarmID, m.Name)
	if lookupErr != nil {
		return errors.Join(err, lookupErr)
	}
	_, cleanupErr := retireMember(ctx, c, m.actor.swarmID, member, "")
	return errors.Join(err, cleanupErr)
}

func target(c call, sessionID string) contracts.SessionTargetParams {
	return contracts.SessionTargetParams{WorkspaceID: c.workspace, SessionID: sessionID}
}
