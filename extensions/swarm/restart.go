package swarm

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

const (
	restartReserved = iota + 1
	restartCreated
	restartStopping
	restartSwitched
	restartClosed
)
const (
	restartRunning = "running"
	restartFailed  = "failed"
	restartDone    = "done"
)

const restartTimeout = 2 * time.Minute
const restartAuthority = "the lead for a member, or the member that added this helper"

var errRestartDeadline = errors.New("swarm: restart time limit reached")

type restartInput struct {
	Name       string                                   `json:"name"`
	Brief      string                                   `json:"brief"`
	Assignment string                                   `json:"assignment,omitempty"`
	Runtime    *contracts.PromptRuntimeSelectionPayload `json:"runtime,omitempty"`
	RequestID  string                                   `json:"request_id"`
}

type restartResult struct {
	Name              string           `json:"name"`
	SessionID         string           `json:"session_id"`
	PreviousSessionID string           `json:"previous_session_id"`
	Restarts          int              `json:"restarts"`
	BriefSeq          int              `json:"brief_seq"`
	MessageSent       bool             `json:"message_sent"`
	Worktree          *restartWorktree `json:"worktree,omitempty"`
	Next              string           `json:"next"`
	Warnings          []string         `json:"warnings,omitempty"`
}

type restartWorktree struct {
	Path         string `json:"path"`
	Branch       string `json:"branch"`
	ChangedFiles int    `json:"changed_files"`
}

func (p *provider) restart(ctx context.Context, c call, in restartInput) (restartResult, error) {
	ctx, cancel := context.WithTimeoutCause(ctx, restartTimeout, errRestartDeadline)
	defer cancel()
	result, err := restartMember(ctx, c, in)
	if errors.Is(err, context.DeadlineExceeded) {
		return restartResult{}, failure(
			"restart_timeout",
			"CompozyOS did not finish the restart in 2m0s. Call ext__swarm__restart again with the same request_id.",
			nil,
		)
	}
	return result, err
}

func restartMember(ctx context.Context, c call, in restartInput) (restartResult, error) {
	a, err := c.actor(ctx)
	if err != nil {
		return restartResult{}, err
	}
	if (a.role != roleLead && a.role != roleMember) || a.memberState != stateLive {
		return restartResult{}, forbidden(restartAuthority)
	}
	if err := validateRestart(in); err != nil {
		return restartResult{}, err
	}
	key := a.addKey(in.RequestID)
	unlock, err := lockRestartTarget(ctx, c, a, in.Name, key)
	if err != nil {
		return restartResult{}, err
	}
	defer unlock()
	r, err := loadRestart(ctx, c.db, a.swarmID, a.name, key)
	fresh := errors.Is(err, sql.ErrNoRows)
	if fresh {
		r, err = reserveRestart(ctx, c, a, in)
	}
	if err != nil {
		return restartResult{}, err
	}
	switch r.state {
	case restartDone:
		return r.restartResult, nil
	case restartFailed:
		return restartResult{}, r.interrupted()
	}
	if r.step < restartStopping {
		if err := prepareRestart(ctx, c, &r, fresh); err != nil {
			return restartResult{}, err
		}
	}
	if err := closePreviousSession(ctx, c, &r); err != nil {
		return restartResult{}, err
	}
	invocation := ""
	if fresh {
		invocation = c.invocation
	}
	if err := deliverRestart(ctx, c, &r, invocation); err != nil {
		return restartResult{}, err
	}
	return r.restartResult, nil
}

func validateRestart(in restartInput) error {
	if err := requireRequestID(in.RequestID); err != nil {
		return err
	}
	if !validName(in.Name) {
		return invalid(fieldName, "use a live member or helper name")
	}
	if strings.TrimSpace(in.Brief) == "" {
		return invalid("brief", "provide an assignment brief")
	}
	if len(in.Brief) > maxBrief {
		return tooLarge("brief", "bytes", maxBrief, len(in.Brief))
	}
	if in.Runtime != nil && strings.TrimSpace(in.Runtime.Provider) == "" {
		return invalid("runtime.provider", "provide a runtime provider")
	}
	return nil
}

func (r *restartIntent) interrupted() error {
	return failure("restart_interrupted", "Swarm canceled this restart before it replaced the session. "+r.Name+
		" keeps its present session. Use a new request_id.", details{fieldName: r.Name})
}

func (r *restartIntent) checkoutError(reason string) error {
	return failure(
		"checkout_unavailable",
		fmt.Sprintf(
			"CompozyOS cannot use the working copy of %s: %s. %s keeps its present session.",
			r.Name,
			strings.TrimSuffix(reason, "."),
			r.Name,
		),
		details{fieldReason: reason},
	)
}

func (r *restartIntent) checkCheckout(ctx context.Context, c call, m lifecycleMember) error {
	catalog, err := annotatedSessions(ctx, c, r.swarmID)
	if err != nil {
		return err
	}
	old := catalog[r.PreviousSessionID]
	if old.ID == "" || old.Archived || old.WorktreeID != m.worktreeID {
		return r.checkoutError("the session no longer uses the recorded checkout")
	}
	if r.step == restartCreated {
		child := catalog[r.SessionID]
		if child.ID == "" || child.Archived || child.WorktreeID != m.worktreeID {
			return r.checkoutError("the new session is unavailable or uses another checkout")
		}
	}
	r.input.Interrupted = old.Activity == activityWorking || old.Turn != nil && old.Turn.State == turnStateRunning
	if r.runtime == nil {
		var recorded *contracts.PromptRuntimeSelectionPayload
		if err := json.Unmarshal([]byte(m.runtimeJSON), &recorded); err != nil {
			return err
		}
		// The session controls can change the runtime after Swarm recorded it, so the session has priority.
		r.runtime = cmp.Or(old.Runtime.Selected, old.Runtime.Requested, recorded, effectiveSelection(old.Runtime))
		if r.runtime == nil {
			return invalid(fieldRuntime, "the member has no resolved runtime; specify a runtime explicitly")
		}
	}
	if m.workspaceMode == checkoutShared {
		return r.checkSharedCheckout(ctx, c, m, old, catalog[m.landedIn])
	}
	return r.checkOwnCheckout(ctx, c, m)
}

func (r *restartIntent) checkSharedCheckout(
	ctx context.Context, c call, m lifecycleMember, old, parent contracts.AnnotatedSessionSummary,
) error {
	landing, err := landingForChild(ctx, c.db, r.swarmID, r.caller)
	if err != nil {
		return err
	}
	if landing != "" {
		if old.WorktreeID != landing || old.Workspace != m.path {
			return r.checkoutError("the member no longer uses the landing checkout")
		}
		return nil
	}
	if parent.ID == "" || parent.WorktreeID != old.WorktreeID || parent.Workspace != old.Workspace {
		return r.checkoutError("the parent uses another checkout")
	}
	return nil
}

func (r *restartIntent) checkOwnCheckout(ctx context.Context, c call, m lifecycleMember) error {
	var facts contracts.WorktreesGetResult
	err := c.host.Request(
		ctx,
		sdk.HostAPIMethodWorktreesGet,
		contracts.WorktreesGetParams{WorkspaceID: c.workspace, WorktreeID: m.worktreeID},
		&facts,
	)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return r.checkoutError("the host cannot read the checkout")
	}
	if facts.ID != m.worktreeID || facts.Path != m.path || facts.Path == "" ||
		r.Worktree != nil && r.Worktree.Path != facts.Path {
		return r.checkoutError("the checkout path changed")
	}
	if r.step == restartReserved {
		r.Worktree = &restartWorktree{Path: facts.Path, Branch: facts.Branch, ChangedFiles: facts.ChangedFiles}
	}
	return nil
}

// Before the stop decision every failure leaves the old session in place.
func prepareRestart(ctx context.Context, c call, r *restartIntent, fresh bool) error {
	before, cancel := context.WithDeadline(ctx, time.UnixMilli(r.started).Add(restartTimeout))
	defer cancel()
	err := r.checkFence(before, c.db)
	if err == nil && r.step == restartReserved {
		err = createRestartChild(before, c, r)
	}
	// A replayed creation receipt describes the original checkout, even if the child moved.
	if err == nil && !fresh {
		var m lifecycleMember
		m, err = readLifecycleMember(before, c.db, r.swarmID, r.Name)
		if err == nil {
			err = r.checkCheckout(before, c, m)
		}
	}
	if err == nil {
		err = c.db.write(before, func(tx *sql.Tx) error {
			if err := r.checkFence(before, tx); err != nil {
				return err
			}
			var step int
			return tx.QueryRowContext(
				before,
				"UPDATE member_restarts SET step=3 WHERE id=? AND step=2 AND state='running' RETURNING step",
				r.id,
			).Scan(&step)
		})
	}
	if err != nil {
		// Only a disconnected caller needs the lead notice. A local timeout still returns an error to the caller.
		r.background = ctx.Err() != nil && !errors.Is(context.Cause(ctx), errRestartDeadline)
		cleanup, stop := context.WithTimeout(context.WithoutCancel(ctx), wakeHostTimeout)
		defer stop()
		return errors.Join(err, cancelRestart(cleanup, c, r, restartChildren{}))
	}
	r.step = restartStopping
	return nil
}

func (r *restartIntent) childParams(ctx context.Context, c call) (contracts.SessionsChildCreateParams, error) {
	params := contracts.SessionsChildCreateParams{
		InvocationID:  c.invocation,
		Agent:         r.agent,
		Name:          r.Name,
		Runtime:       r.runtime,
		GrantOwnTools: true,
		Annotation: contracts.SessionAnnotationPayload{
			Namespace: Name,
			Key:       r.swarmID,
			Kind:      roleMember,
			Name:      r.child,
			Fold:      true,
		},
	}
	if r.Worktree != nil {
		params.WorktreeID = r.worktreeID
	} else {
		landing, err := landingForChild(ctx, c.db, r.swarmID, r.caller)
		if err != nil {
			return params, err
		}
		params.LandingWorktreeID = landing
	}
	return params, nil
}

func createRestartChild(ctx context.Context, c call, r *restartIntent) error {
	params, err := r.childParams(ctx, c)
	if err != nil {
		return err
	}
	child, err := c.host.CreateChildSession(ctx, params)
	if err != nil {
		code, _ := hostError(err)
		if refusal := instanceRefusal(code, err); refusal != nil {
			r.noChild = true
			return refusal
		}
		switch code {
		case codeRuntimeUnavailable:
			r.noChild = true
			return failure(
				code,
				"The requested member runtime is unavailable. "+r.Name+" keeps its present session.",
				nil,
			)
		case "checkout_unavailable", codeWorktreeNotFound:
			r.noChild = true
			var data struct {
				Reason string `json:"reason"`
			}
			if rpc, ok := errors.AsType[*sdk.RPCError](
				err,
			); ok && json.Unmarshal(rpc.Data, &data) == nil &&
				data.Reason != "" {
				return r.checkoutError(data.Reason)
			}
			return r.checkoutError(code)
		}
		return err
	}
	if child.SessionID == "" || child.SessionID == r.PreviousSessionID {
		return r.checkoutError("the host did not return a new child")
	}
	r.SessionID = child.SessionID
	if child.Worktree == nil && r.worktreeID != "" ||
		child.Worktree != nil && child.Worktree.ID != r.worktreeID {
		return r.checkoutError("the child uses another checkout")
	}
	if r.Worktree != nil {
		if child.Worktree == nil {
			return r.checkoutError("the child has no checkout")
		}
		if child.Worktree.Path != r.path {
			return r.checkoutError("the child uses another checkout")
		}
		r.Worktree.Branch = child.Worktree.Branch
	}
	checkout, err := json.Marshal(r.Worktree)
	if err != nil {
		return err
	}
	_, err = c.db.ExecContext(
		ctx,
		`UPDATE member_restarts SET session_id = ?, checkout_json = ?, step = 2 WHERE id = ?`,
		r.SessionID,
		string(checkout),
		r.id,
	)
	if err == nil {
		r.step = restartCreated
	}
	return err
}

// cancelRestart requires both locks. A failed archive remains eligible for repair.
func cancelRestart(ctx context.Context, c call, r *restartIntent, children restartChildren) error {
	var changed bool
	err := c.db.write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(
			ctx,
			`UPDATE member_restarts SET state = 'failed', failure_code = 'restart_interrupted',
			child_archived = ?, session_id = NULLIF(?, ''), prompt_text = NULL WHERE id = ? AND state = 'running' AND step<3`,
			r.noChild,
			r.SessionID,
			r.id,
		)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil || n == 0 {
			return err
		}
		changed = true
		if r.background {
			return restartNotice(ctx, tx, r, false)
		}
		return nil
	})
	if err != nil || !changed {
		return err
	}
	slog.WarnContext(ctx, "swarm member restart canceled", "swarm_id", r.swarmID, "member", r.Name, "step", r.step)
	if r.noChild {
		return nil
	}
	return archiveRestartChild(ctx, c, r, children)
}

func archiveRestartChild(ctx context.Context, c call, r *restartIntent, children restartChildren) error {
	if r.SessionID == "" {
		if children.byName == nil {
			children = listRestartChildren(ctx, c, r.swarmID)
		}
		if children.err != nil {
			return children.err
		}
		r.SessionID = children.byName[r.child]
		if r.SessionID != "" {
			if _, err := c.db.ExecContext(ctx, `UPDATE member_restarts SET session_id=?, child_archived=0
				WHERE id=? AND state='failed'`, r.SessionID, r.id); err != nil {
				return err
			}
		}
	}
	var reason string
	if r.SessionID != "" {
		if r.SessionID == r.PreviousSessionID {
			return errors.New("swarm: the previous session cannot be the replacement")
		}
		var err error
		reason, _, err = archiveRestartSession(ctx, c, r.SessionID)
		if err != nil && !isMissingWakeSession(err) {
			return err
		}
	}
	return c.db.write(ctx, func(tx *sql.Tx) error {
		if err := keepRestartCheckout(ctx, tx, r, reason); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE member_restarts SET child_archived=1, session_id=NULLIF(?, ''),
			cleanup_reason=NULLIF(?, '') WHERE id=? AND state='failed'`, r.SessionID, reason, r.id)
		return err
	})
}

// closePreviousSession resumes from the durable stop decision. The caller holds both locks.
func closePreviousSession(ctx context.Context, c call, r *restartIntent) error {
	if r.step == restartStopping {
		if err := withdrawRestartWakes(ctx, c, r); err != nil {
			return err
		}
		var reply struct{}
		err := c.host.Request(ctx, sdk.HostAPIMethodSessionsStop, target(c, r.PreviousSessionID), &reply)
		if err != nil && !isMissingWakeSession(err) {
			return err
		}
		m := memberCheck{name: r.Name, sessionID: r.PreviousSessionID}
		if err := readSessionTurns(ctx, c, r.swarmID, m, true); err != nil {
			return err
		}
		baseline, err := readUsageBaseline(ctx, c, r.SessionID)
		if err != nil && !isMissingWakeSession(err) {
			return err
		}
		if err := switchRestart(ctx, c.db, r, baseline); err != nil {
			return err
		}
		r.step = restartSwitched
	}
	if r.step != restartSwitched {
		return nil
	}
	reason, archivedAt, err := archiveRestartSession(ctx, c, r.PreviousSessionID)
	if err != nil && !isMissingWakeSession(err) {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return failure("restart_incomplete", "Swarm could not close the earlier session of "+r.Name+
			". The new session waits. Call ext__swarm__restart again with the same request_id.", details{fieldName: r.Name})
	}
	if err := recordRestartArchive(ctx, c.db, r, reason, archivedAt); err != nil {
		return err
	}
	r.step, r.cleanup = restartClosed, reason
	return nil
}
