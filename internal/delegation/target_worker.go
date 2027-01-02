package delegation

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/worktree"
)

type Child struct {
	Source, ComputerName, SessionID, MessageID, WorkspaceID, ProfileID, WorktreeID string
	Admission                                                                      *Admission
}
type Result struct {
	release                         func()
	Status, Text, Error, WaitingFor string
	Output                          *output
	Truncated                       bool
}
type Children interface {
	Create(context.Context, *Child) error
	Prompt(context.Context, *Child) error
	Observe(context.Context, string) (Result, error)
	Stop(context.Context, string) error
	Resume(context.Context, string) error
}

func (e *entry) child() *Child {
	return &Child{Source: e.row.SourceComputerID, ComputerName: e.progress.ComputerName, SessionID: e.row.SessionID,
		MessageID: e.progress.MessageID, WorkspaceID: e.row.WorkspaceID, ProfileID: e.progress.ProfileID,
		WorktreeID: e.row.WorktreeID, Admission: &e.admission}
}

func (t *Target) Run(ctx context.Context, logger *slog.Logger) {
	var wg sync.WaitGroup
	defer wg.Wait()
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for ctx.Err() == nil {
		var rows []store.TargetDelegation
		if t.retry.ready("target-list", t.Now()) {
			var err error
			rows, err = t.DB.TargetDelegations(ctx)
			t.retry.record(ctx, logger, "target-list", t.Now(), err)
		}
		for i := range rows {
			r := &rows[i]
			key := r.SourceComputerID + "/" + r.DelegationID
			if !t.retry.ready(key, t.Now()) {
				continue
			}
			if _, busy := t.workers.LoadOrStore(key, true); busy {
				continue
			}
			wg.Go(func() {
				defer t.workers.Delete(key)
				err := t.resumeRow(ctx, key, r)
				t.retry.record(ctx, logger, key, t.Now(), err)
			})
		}
		select {
		case <-ctx.Done():
			return
		case <-t.wake:
		case <-tick.C:
		}
	}
}

func (t *Target) advance(ctx context.Context, source, id string) error {
	for {
		again, err := t.step(ctx, source, id)
		if err != nil || !again {
			return err
		}
	}
}

func (t *Target) step(ctx context.Context, source, id string) (bool, error) {
	key := source + "/" + id
	unlock, err := t.locks.acquire(ctx, key)
	if err != nil {
		return false, err
	}
	e, err := t.load(ctx, source, id)
	defer func() {
		if unlock != nil {
			e.unlock(unlock)
		}
	}()
	if err != nil {
		return false, err
	}
	if e.row.Phase != starting && e.row.Phase != running {
		return false, nil
	}
	last, err := store.ParseTimestamp(e.row.LastSeenAt)
	if err != nil {
		return false, err
	}
	if e.row.CancelRequestedAt != "" || !t.Now().Before(last.Add(24*time.Hour)) {
		return false, t.stopSilent(ctx, e)
	}
	if e.row.Phase == running {
		if t.clearReplacedAccount(e) {
			if err := t.save(ctx, e, running, false); err != nil {
				return false, err
			}
		}
		if err := t.Children.Resume(ctx, e.row.SessionID); err != nil {
			return false, t.childError(ctx, e, err)
		}
		return false, t.observe(ctx, e)
	}
	return t.advanceStart(ctx, key, e, &unlock)
}

func (t *Target) advanceStart(ctx context.Context, key string, e *entry, release *func()) (bool, error) {
	p := &e.progress
	switch {
	case !p.Files:
		if p.Checkout && !p.Installing {
			p.Installing = true
			p.SetupRuns++
			if err := t.save(ctx, e, starting, false); err != nil {
				return false, err
			}
		}
		// Setup runs outside the child lock. A stop can commit while the command runs.
		t.materializing.Store(key, true)
		defer t.materializing.Delete(key)
		(*release)()
		*release = nil
		return t.materialize(ctx, key, e)
	case !p.Checked:
		// Persist the creation boundary so a stop can reconcile a crash in Create.
		p.Checked = true
	case !p.Child:
		if err := t.createChild(ctx, e); err != nil {
			_, limited := errors.AsType[*session.AgentLimitError](err)
			if limited || errors.Is(err, session.ErrAutomaticLimit) || errors.Is(err, session.ErrSlotReservation) {
				if e.state.WaitingFor == "slot" {
					return false, nil
				}
				e.state.WaitingFor = "slot"
				return false, t.save(ctx, e, starting, false)
			}
			return false, t.fail(ctx, e, err)
		}
		p.Child = true
		e.state.SessionID = e.row.SessionID
		e.state.WaitingFor = ""
	case !p.Prompt:
		t.clearReplacedAccount(e)
		if err := t.Children.Prompt(ctx, e.child()); err != nil {
			return false, t.fail(ctx, e, err)
		}
		t.clearReplacedAccount(e)
		p.Prompt = true
		e.state.Status = store.SubagentStatusRunning
		return false, t.save(ctx, e, running, false)
	default:
		return false, errInvalid
	}
	return true, t.save(ctx, e, starting, false)
}

func (t *Target) createChild(ctx context.Context, e *entry) error {
	p := &e.progress
	child := e.child()
	e.state.AccountLabel = ""
	if reader, ok := t.Children.(interface {
		Exists(context.Context, *Child) (bool, error)
	}); ok {
		exists, err := reader.Exists(ctx, child)
		if err != nil {
			return err
		}
		if exists {
			return t.release(e)
		}
	}
	check, err := t.check(ctx, &e.admission, p.Path)
	if err != nil {
		return err
	}
	if check.ProfileID != p.ProfileID || check.WorkspaceID != e.row.WorkspaceID {
		return errDenied
	}
	p.Limit = check.Limit
	e.state.AbsentSkills, e.state.AbsentMCPServers = check.AbsentSkills, check.AbsentMCPServers
	if e.admission.Request.Choice == Automatic {
		slot, err := t.Slots.ReserveSlot(session.SlotRequest{Owner: "computer:" + e.row.SourceComputerID,
			RequestID: e.row.DelegationID, Attempt: e.admission.Request.Attempt}, p.Limit)
		if err != nil {
			return err
		}
		p.Slot = slot
	}
	admitted, release, err := t.Slots.TryDelegationSlot(ctx, p.Slot.Owner, p.Slot.ID, p.Limit)
	if err != nil {
		return err
	}
	defer release()
	p.Slot = session.SlotGrant{}
	return t.launchChild(admitted, e, child, check.AccountLabel)
}

func (t *Target) launchChild(ctx context.Context, e *entry, child *Child, label string) error {
	p := &e.progress
	before := t.generation(child)
	if err := t.Children.Create(ctx, child); err != nil {
		return err
	}
	if generation := t.generation(child); before == 0 && generation > 0 && label != "" {
		after, err := t.check(ctx, &e.admission, p.Path)
		if err == nil && after.ProfileID == p.ProfileID && after.WorkspaceID == e.row.WorkspaceID &&
			after.AccountLabel == label && t.generation(child) == generation {
			e.state.AccountLabel = label
			p.AccountGeneration = generation
		}
	}
	return nil
}

func (t *Target) generation(child *Child) int64 {
	if reader, ok := t.Children.(interface{ RuntimeGeneration(*Child) int64 }); ok {
		return reader.RuntimeGeneration(child)
	}
	return 0
}

func (t *Target) clearReplacedAccount(e *entry) bool {
	if e.state.AccountLabel == "" {
		return false
	}
	if e.progress.AccountGeneration > 0 && t.generation(e.child()) == e.progress.AccountGeneration {
		return false
	}
	e.state.AccountLabel = ""
	return true
}

func (t *Target) materialize(ctx context.Context, key string, e *entry) (bool, error) {
	p := &e.progress
	err := t.withRenewal(ctx, e, func() error {
		switch {
		case !p.Checkout:
			return t.checkout(ctx, e)
		case !p.Setup:
			if err := t.Trees.RunDelegationSetup(ctx, e.row.WorkspaceID, e.row.WorktreeID,
				e.admission.Grant.Level == config.PermissionModeApproveAll, &e.admission.Request.Pack); err != nil {
				return err
			}
			p.Setup = true
		default:
			pack := e.admission.Request.Pack
			pack.Path = filepath.Join(t.directory(e), filesPart)
			if err := t.Trees.InstallFiles(ctx, p.Path, pack); err != nil {
				return err
			}
			p.Files = true
			p.Installing = false
		}
		return nil
	})
	unlock, lockErr := t.locks.acquire(ctx, key)
	if lockErr != nil {
		return false, lockErr
	}
	defer unlock()
	current, readErr := t.load(ctx, e.row.SourceComputerID, e.row.DelegationID)
	if readErr != nil {
		return false, readErr
	}
	if current.row.CancelRequestedAt != "" || current.row.Phase != starting {
		return false, t.rollback(ctx, e)
	}
	current.progress = *p
	if err != nil {
		return false, t.fail(ctx, current, err)
	}
	return true, t.save(ctx, current, starting, false)
}

func (t *Target) checkout(ctx context.Context, e *entry) error {
	r, p := &e.row, &e.progress
	ws, err := t.Trees.DelegationWorkspace(ctx, r.WorkspaceID, p.ProfileID)
	if err != nil {
		return err
	}
	item, err := t.Trees.Resolve(ctx, r.WorkspaceID, r.WorktreeID)
	if err == nil && (item.RunID != p.MessageID || item.ID != r.WorktreeID) {
		return errInvalid
	}
	if err == nil && item.PendingPhase != worktree.PhaseCopy {
		if err := t.rollback(ctx, e); err != nil {
			return err
		}
		err = worktree.ErrNotFound
	}
	if errors.Is(err, worktree.ErrNotFound) {
		item, err = t.Trees.CreateSubagentWorktree(ctx, r.WorkspaceID, e.admission.Request.Head,
			worktree.CreateOptions{ID: r.WorktreeID, ProfileID: p.ProfileID, Name: p.MessageID,
				Branch: e.admission.Request.Branch, Origin: worktree.OriginPerRun, RunID: p.MessageID,
				RunNamespace: ws.Worktrees.RunBranchNamespace})
	}
	if err != nil {
		return err
	}
	p.Path = item.Path
	p.Checkout = true
	return nil
}
func (t *Target) rollback(ctx context.Context, e *entry) error {
	err := t.Trees.RollbackRunMaterialization(ctx, e.row.WorkspaceID, e.row.WorktreeID, e.progress.MessageID)
	if errors.Is(err, worktree.ErrNotFound) {
		return nil
	}
	return err
}

func (t *Target) fail(ctx context.Context, e *entry, cause error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err := t.release(e); err != nil {
		return err
	}
	if e.progress.Child {
		if err := t.Children.Stop(ctx, e.row.SessionID); err != nil {
			return err
		}
	} else if e.progress.Checkout {
		if err := t.rollback(ctx, e); err != nil {
			return errors.Join(cause, err)
		}
	}
	answer := refusal(cause)
	if answer.Refusal == "" {
		answer.Refusal = failedDelegation
	}
	reason := failure{code: answer.Refusal, name: answer.Name}
	if file, ok := errors.AsType[*worktree.FileError](cause); ok && reason.code == pathConflict {
		reason.name, reason.files = file.Path, e.admission.Request.Pack.Files
	}
	e.state.Failure = reason.payload()
	return t.freeze(ctx, e, Result{Status: store.SubagentStatusFailed})
}
func (t *Target) observe(ctx context.Context, e *entry) error {
	result, err := t.Children.Observe(ctx, e.row.SessionID)
	if err != nil {
		return t.childError(ctx, e, err)
	}
	if store.IsSubagentStatusTerminal(result.Status) {
		return t.freeze(ctx, e, result)
	}
	if !t.clearReplacedAccount(e) && result.WaitingFor == e.state.WaitingFor && result.Status == e.state.Status {
		return nil
	}
	e.state.WaitingFor, e.state.Status = result.WaitingFor, result.Status
	return t.save(ctx, e, running, false)
}

func (t *Target) freeze(ctx context.Context, e *entry, result Result) error {
	if e.row.ResultJSON != "" {
		return nil
	}
	t.clearReplacedAccount(e)
	if e.progress.Child && e.progress.Path != "" && t.Trees != nil {
		result.Output = t.capture(ctx, e)
	}
	if len(result.Text) > maxFacts/8 {
		result.Text, result.Truncated = session.LimitSubagentResult(result.Text, maxFacts/8)
	}
	raw, err := encode(&result)
	if err != nil {
		return fmt.Errorf("delegation: encode result: %w", err)
	}
	e.row.ResultJSON = raw
	e.state.Status, e.state.Error, e.state.WaitingFor = result.Status, result.Error, ""
	if err := t.save(ctx, e, settled, false); err != nil {
		return err
	}
	e.afterUnlock = result.release
	return nil
}

func (t *Target) resumeRow(ctx context.Context, key string, r *store.TargetDelegation) error {
	if _, restore := t.retryRestore.Load(key); restore {
		if err := t.retryRow(ctx, r); err != nil {
			return err
		}
		t.retryRestore.Delete(key)
		return nil
	}
	switch r.Phase {
	case received, reserved:
		return t.expire(ctx, r)
	case starting, running:
		return t.advance(ctx, r.SourceComputerID, r.DelegationID)
	}
	return nil
}
