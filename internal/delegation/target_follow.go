package delegation

import (
	"context"
	"errors"
	"os"
	"time"

	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/worktree"
)

func (t *Target) follow(ctx context.Context, source string, cursors map[string]int64) (Answer, error) {
	if len(cursors) == 0 || len(cursors) > 256 {
		return Answer{}, errInvalid
	}
	wait := time.NewTimer(25 * time.Second)
	defer wait.Stop()
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	first := true
	for {
		var answer Answer
		for id, revision := range cursors {
			if revision < 0 || !validID.MatchString(id) {
				return Answer{}, errInvalid
			}
			state, err := t.current(ctx, source, id, first)
			if errors.Is(err, store.ErrDelegationNotFound) {
				answer.Changes = append(answer.Changes, State{ID: id, Phase: "missing"})
				continue
			}
			if err != nil {
				return Answer{}, err
			}
			if state.Revision > revision {
				answer.Changes = append(answer.Changes, state)
			}
		}
		if len(answer.Changes) > 0 {
			return answer, nil
		}
		first = false
		select {
		case <-ctx.Done():
			return Answer{}, ctx.Err()
		case <-wait.C:
			return answer, nil
		case <-tick.C:
		}
	}
}

func (t *Target) current(ctx context.Context, source, id string, contact bool) (State, error) {
	if contact {
		if err := t.DB.TouchTargetDelegation(ctx, source, id, timestamp(t.Now())); err != nil {
			return State{}, err
		}
	}
	row, err := t.DB.TargetDelegation(ctx, source, id)
	if err != nil {
		return State{}, err
	}
	var state State
	err = decode(row.StateJSON, &state)
	return state, err
}

func (t *Target) tombstone(ctx context.Context, source, id string) (Answer, error) {
	now := timestamp(t.Now())
	state := State{ID: id, Phase: closed, Revision: 1, Status: store.SubagentStatusCanceled}
	raw, err := encode(&state)
	if err != nil {
		return Answer{}, err
	}
	row := store.TargetDelegation{SourceComputerID: source, DelegationID: id, Phase: closed, StateJSON: raw,
		Revision: 1, CancelRequestedAt: now, LastSeenAt: now, CreatedAt: now, UpdatedAt: now}
	return Answer{State: &state}, t.DB.InsertTargetDelegation(ctx, &row)
}

func (t *Target) stop(ctx context.Context, e *entry) (Answer, error) {
	return t.requestStop(ctx, e, t.DB.SaveTargetDelegation)
}

// Follow can refresh contact without the worker lock or a revision change.
func (t *Target) stopSilent(ctx context.Context, e *entry) error {
	_, err := t.requestStop(ctx, e, t.DB.CancelSilentTargetDelegation)
	if !errors.Is(err, store.ErrDelegationConflict) {
		return err
	}
	current, readErr := t.DB.TargetDelegation(ctx, e.row.SourceComputerID, e.row.DelegationID)
	if readErr != nil {
		return readErr
	}
	if current.CancelRequestedAt == "" && current.LastSeenAt != e.row.LastSeenAt {
		return nil
	}
	return err
}

func (t *Target) requestStop(ctx context.Context, e *entry,
	save func(context.Context, *store.TargetDelegation, *store.TargetDelegation) error) (Answer, error) {
	if e.row.Phase == closed || e.row.Phase == settled {
		return Answer{State: &e.state}, nil
	}
	if e.row.CancelRequestedAt == "" {
		row := e.row
		row.CancelRequestedAt = timestamp(t.Now())
		row.UpdatedAt = row.CancelRequestedAt
		if err := save(ctx, &e.row, &row); err != nil {
			return Answer{}, err
		}
		e.row = row
	}
	if err := t.release(e); err != nil {
		return Answer{}, err
	}
	if e.row.Phase == reserved || e.row.Phase == received {
		if err := t.removeParts(ctx, e); err != nil {
			return Answer{}, err
		}
		e.state.Status = store.SubagentStatusCanceled
		return Answer{State: &e.state}, t.save(ctx, e, closed, false)
	}
	return t.stopStartingChild(ctx, e)
}

func (t *Target) stopStartingChild(ctx context.Context, e *entry) (Answer, error) {
	if e.row.Phase == starting && !e.progress.Child && e.progress.Checked {
		if reader, ok := t.Children.(interface {
			Exists(context.Context, *Child) (bool, error)
		}); ok {
			exists, err := reader.Exists(ctx, e.child())
			if err != nil {
				return Answer{}, err
			}
			e.progress.Child = exists
		}
	}
	if e.row.Phase == starting && !e.progress.Child && !e.progress.Prompt {
		if _, active := t.materializing.Load(e.row.SourceComputerID + "/" + e.row.DelegationID); active {
			return Answer{State: &e.state}, nil
		}
		if e.progress.Checkout || t.Trees != nil {
			if err := t.rollback(ctx, e); err != nil {
				return Answer{}, err
			}
		}
		if err := t.removeParts(ctx, e); err != nil {
			return Answer{}, err
		}
		return Answer{State: &e.state}, t.freeze(ctx, e, Result{Status: store.SubagentStatusCanceled})
	}
	return t.stopCreatedChild(ctx, e)
}

func (t *Target) stopCreatedChild(ctx context.Context, e *entry) (Answer, error) {
	if e.progress.Prompt {
		result, err := t.Children.Observe(ctx, e.row.SessionID)
		if errors.Is(err, session.ErrSessionNotFound) {
			return Answer{State: &e.state}, t.childError(ctx, e, err)
		}
		if err != nil {
			return Answer{}, err
		}
		if store.IsSubagentStatusTerminal(result.Status) {
			return Answer{State: &e.state}, t.freeze(ctx, e, result)
		}
	}
	if err := t.Children.Stop(ctx, e.row.SessionID); err != nil {
		return Answer{}, err
	}
	return Answer{State: &e.state}, t.freeze(ctx, e, Result{Status: store.SubagentStatusCanceled})
}

func (t *Target) removeParts(ctx context.Context, e *entry) error {
	var err error
	if e.progress.MessageID != "" && t.Trees != nil && !e.progress.PinsReleased &&
		(e.progress.PinRoot != "" || e.progress.Child || e.prepared.NeedsBundle || len(e.prepared.KnownCommits) > 0) {
		err = t.dropPins(ctx, e)
	}
	return errors.Join(err, os.RemoveAll(t.directory(e)))
}

func (t *Target) dropPins(ctx context.Context, e *entry) error {
	root := e.progress.PinRoot
	if root == "" {
		ws, err := t.Trees.DelegationWorkspace(ctx, e.row.WorkspaceID, e.progress.ProfileID)
		if errors.Is(err, workspace.ErrWorkspaceNotFound) || errors.Is(err, workspace.ErrWorkspaceRootMissing) ||
			errors.Is(err, os.ErrNotExist) {
			e.progress.PinsReleased = true
			return nil
		}
		if err != nil {
			return err
		}
		root = ws.Root
	}
	if want := e.progress.PinRepository; want != "" {
		actual, err := t.Trees.PinRepositoryIdentity(ctx, root)
		switch {
		case errors.Is(err, os.ErrNotExist),
			errors.Is(err, worktree.ErrWorkspaceNotGitBacked),
			err == nil && actual != want:
			e.progress.PinsReleased = true
			return nil
		case err != nil:
			return errMissing
		}
	}
	if err := dropProjectPins(ctx, t.Trees, root, e.progress.MessageID); err != nil {
		return errMissing
	}
	e.progress.PinsReleased = true
	return nil
}
