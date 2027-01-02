package delegation

import (
	"context"
	"errors"
	"io"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/worktree"
)

type Slots interface {
	ReserveSlot(session.SlotRequest, int) (session.SlotGrant, error)
	RestoreSlot(session.SlotGrant) error
	RenewSlot(string, string) (session.SlotGrant, error)
	ReleaseSlot(string, string) error
	TryDelegationSlot(context.Context, string, string, int) (context.Context, func(), error)
}

type locks struct {
	mu   sync.Mutex
	held map[string]chan struct{}
}

func (l *locks) acquire(ctx context.Context, key string) (func(), error) {
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		l.mu.Lock()
		if l.held == nil {
			l.held = make(map[string]chan struct{})
		}
		ch := l.held[key]
		if ch == nil {
			ch = make(chan struct{})
			l.held[key] = ch
			l.mu.Unlock()
			return func() { l.mu.Lock(); delete(l.held, key); close(ch); l.mu.Unlock() }, nil
		}
		l.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-ch:
		}
	}
}

type Target struct {
	RunSpawnHook  func(func(context.Context)) bool
	spawnRuns     sync.Map
	AccountLink   func(context.Context, string) error
	retry         retries
	DB            Journals
	Trees         *worktree.Service
	Slots         Slots
	Children      Children
	Check         Checker
	Home          string
	BundleLimit   int64
	Timeout       time.Duration
	Now           func() time.Time
	locks         locks
	wake          chan struct{}
	workers       sync.Map
	materializing sync.Map
	retryRestore  sync.Map
}
type progress struct {
	AccountGeneration                              int64 `json:",omitzero"`
	PinRoot, PinRepository                         string
	PinsReleased                                   bool
	ComputerName, ProfileID, MessageID, Path       string
	Slot                                           session.SlotGrant
	Limit, SetupRuns                               int
	Installing                                     bool
	Checkout, Setup, Files, Checked, Child, Prompt bool
}
type entry struct {
	spawn       *spawnEvaluation
	afterUnlock func()
	row         store.TargetDelegation
	admission   Admission
	progress    progress
	state       State
	prepared    worktree.SubagentPreparation
	parts       map[string]Part
}

func (e *entry) unlock(release func()) {
	release()
	if e != nil && e.afterUnlock != nil {
		e.afterUnlock()
	}
}

func (t *Target) load(ctx context.Context, source, id string) (*entry, error) {
	row, err := t.DB.TargetDelegation(ctx, source, id)
	if err != nil {
		return nil, err
	}
	e := &entry{row: row, parts: make(map[string]Part)}
	err = errors.Join(decode(row.ManifestJSON, &e.admission), decode(row.RequestJSON, &e.admission),
		decode(row.ProgressJSON, &e.progress), decode(row.StateJSON, &e.state),
		decode(row.PreparedJSON, &e.prepared), decode(row.PartsJSON, &e.parts))
	return e, err
}

func (t *Target) save(ctx context.Context, e *entry, phase string, contact bool) error {
	row := e.row
	row.Phase = phase
	row.UpdatedAt = timestamp(t.Now())
	if contact {
		row.LastSeenAt = row.UpdatedAt
	}
	e.state.Phase = phase
	e.state.Revision = row.Revision
	raw, err := encode(&e.state)
	if err != nil {
		return err
	}
	if raw != row.StateJSON {
		row.Revision++
		e.state.Revision = row.Revision
		raw, err = encode(&e.state)
		if err != nil {
			return err
		}
	}
	row.StateJSON = raw
	row.ProgressJSON, err = encode(&e.progress)
	if err != nil {
		return err
	}
	row.ReservedUntil = store.FormatNullableTimestamp(e.progress.Slot.ExpiresAt)
	if err := t.DB.SaveTargetDelegation(ctx, &e.row, &row); err != nil {
		return err
	}
	e.row = row
	if phase == closed {
		t.spawnRuns.Delete(row.SourceComputerID + "/" + row.DelegationID)
	}
	return nil
}

func (t *Target) Handle(
	ctx context.Context,
	caller remotehost.VerifiedCaller,
	op string,
	c *Call,
	body io.Reader,
) (Answer, error) {
	source := string(caller.ComputerID)
	if caller.Kind != remotehost.CallerComputer || !validID.MatchString(source) {
		return Answer{}, errDenied
	}
	if op == follow {
		return t.follow(ctx, source, c.Cursors)
	}
	if !validID.MatchString(c.ID) {
		return Answer{}, errInvalid
	}
	unlock, err := t.locks.acquire(ctx, source+"/"+c.ID)
	if err != nil {
		return Answer{}, err
	}
	e, err := t.load(ctx, source, c.ID)
	defer func() {
		if unlock != nil {
			e.unlock(unlock)
		}
	}()
	if errors.Is(err, store.ErrDelegationNotFound) {
		switch op {
		case admit:
			return t.admit(ctx, source, caller.DisplayName, c)
		case cancelOp:
			return t.tombstone(ctx, source, c.ID)
		}
	}
	if err != nil {
		return Answer{}, err
	}
	answer, err := t.handleExisting(ctx, e, op, c, body)
	if e.spawn == nil {
		return answer, err
	}
	e.unlock(unlock)
	unlock = nil
	return e.spawn.wait(ctx)
}

// The caller holds the lock for this computer and delegation.
func (t *Target) handleExisting(ctx context.Context, e *entry, op string, c *Call, body io.Reader) (Answer, error) {
	if op == exportOp || op == closeOp {
		return t.returnOp(ctx, e, op, c)
	}
	if op == cancelOp {
		return t.stop(ctx, e)
	}
	// A timeout stops an accepted child but does not invalidate its result.
	if op == start && e.row.RequestJSON != "" {
		if e.row.Phase == closed {
			return Answer{State: &e.state}, nil
		}
		return Answer{State: &e.state}, t.save(ctx, e, e.row.Phase, true)
	}
	if op == start && e.state.Failure != nil && e.state.Failure.Code == spawnHookDenied {
		return Answer{Refusal: spawnHookDenied}, nil
	}
	if e.row.CancelRequestedAt != "" || e.row.Phase == closed {
		return Answer{}, errCanceled
	}
	switch op {
	case admit:
		if c.Admission == nil {
			return Answer{}, errInvalid
		}
		d, err := c.Admission.digest()
		if err != nil || d != e.row.RequestDigest {
			return Answer{}, errInvalid
		}
	case prepare:
		return t.prepare(ctx, e)
	case payload:
		return t.payload(ctx, e, c.Part, body)
	case start:
		return t.start(ctx, e, c.Grant)
	default:
		return Answer{}, errInvalid
	}
	return Answer{State: &e.state}, t.save(ctx, e, e.row.Phase, true)
}

func (t *Target) check(ctx context.Context, a *Admission, path string) (Check, error) {
	if !a.Grant.valid() {
		return Check{}, errDenied
	}
	result, err := t.Check(ctx, a, path)
	if err != nil {
		return Check{}, err
	}
	if result.Setup && a.Grant.Level != config.PermissionModeApproveAll {
		return Check{}, errDenied
	}
	if result.WorkspaceID == "" || result.ProfileID == "" {
		return Check{}, errDenied
	}
	return result, nil
}

func (t *Target) admit(ctx context.Context, source, name string, c *Call) (Answer, error) {
	a := c.Admission
	if a == nil || a.Request.Pack.Path != "" || a.Request.Task == "" || a.Request.Head == "" ||
		a.Request.Head != a.Request.Pack.Commit ||
		a.Request.Attempt < 0 ||
		a.Request.RepositoryKey == "" {
		return Answer{}, errInvalid
	}
	if _, err := worktree.PackSize(&a.Request.Pack); err != nil {
		return Answer{}, err
	}
	check, err := t.check(ctx, a, "")
	if err != nil {
		return Answer{}, err
	}
	d, err := a.digest()
	if err != nil {
		return Answer{}, err
	}
	raw, err := encode(a)
	if err != nil {
		return Answer{}, err
	}
	now := timestamp(t.Now())
	suffix := digest([]byte(source + "/" + c.ID))[:24]
	e := entry{
		row: store.TargetDelegation{SourceComputerID: source, DelegationID: c.ID, Phase: reserved, RequestDigest: d,
			WorkspaceID: check.WorkspaceID, ManifestJSON: raw, SessionID: "sess-" + suffix, WorktreeID: "wt-" + suffix,
			LastSeenAt: now, CreatedAt: now, UpdatedAt: now, Revision: 1},
		progress: progress{
			ComputerName: name,
			ProfileID:    check.ProfileID,
			MessageID:    "sub-" + suffix,
			Limit:        check.Limit,
		},
		state: State{
			ID:          c.ID,
			WorkspaceID: check.WorkspaceID,
			Phase:       reserved,
			Revision:    1,
		},
	}
	switch a.Request.Choice {
	case Automatic:
		e.progress.Slot, err = t.Slots.ReserveSlot(
			session.SlotRequest{Owner: "computer:" + source, RequestID: c.ID, Attempt: a.Request.Attempt},
			check.Limit,
		)
		if err != nil {
			return Answer{}, err
		}
		e.row.ReservedUntil = timestamp(e.progress.Slot.ExpiresAt)
	case Named, AllFull:
	default:
		return Answer{}, errInvalid
	}
	e.row.ProgressJSON, err = encode(&e.progress)
	if err == nil {
		e.row.StateJSON, err = encode(&e.state)
	}
	if err == nil {
		err = t.DB.InsertTargetDelegation(ctx, &e.row)
	}
	if err != nil {
		return Answer{}, errors.Join(err, t.release(&e))
	}
	return Answer{State: &e.state}, nil
}

func (t *Target) release(e *entry) error {
	slot := e.progress.Slot
	if slot.ID == "" {
		return nil
	}
	err := t.Slots.ReleaseSlot(slot.Owner, slot.ID)
	if errors.Is(err, session.ErrSlotReservation) {
		err = nil
	}
	if err == nil {
		e.progress.Slot = session.SlotGrant{}
	}
	return err
}

func (t *Target) prepare(ctx context.Context, e *entry) (Answer, error) {
	if e.row.PreparedJSON == "" {
		ws, err := t.Trees.DelegationWorkspace(ctx, e.row.WorkspaceID, e.progress.ProfileID)
		if err != nil {
			return Answer{}, err
		}
		identity, err := t.Trees.PinRepositoryIdentity(ctx, ws.Root)
		if err != nil {
			return Answer{}, errInvalid
		}
		if e.progress.PinRoot == "" {
			e.progress.PinRoot = ws.Root
			e.progress.PinRepository = identity
			if err := t.save(ctx, e, e.row.Phase, false); err != nil {
				return Answer{}, err
			}
		} else if e.progress.PinRoot != ws.Root || e.progress.PinRepository != identity {
			return Answer{}, errInvalid
		}
		req := &e.admission.Request
		err = t.withRenewal(ctx, e, func() error {
			prepared, err := t.Trees.PrepareSubagent(ctx, ws, e.progress.MessageID, req.Head, req.Candidates)
			e.prepared = prepared
			return err
		})
		if err != nil {
			return Answer{}, err
		}
		e.row.PreparedJSON, err = encode(&e.prepared)
		if err != nil {
			return Answer{}, err
		}
	}
	return Answer{Prepared: &e.prepared}, t.save(ctx, e, e.row.Phase, true)
}

func (t *Target) start(ctx context.Context, e *entry, g *Grant) (Answer, error) {
	if g == nil || e.row.PreparedJSON == "" || e.prepared.NeedsBundle && e.parts[bundlePart].Digest == "" ||
		len(e.admission.Request.Pack.Files) > 0 && e.parts[filesPart].Digest == "" {
		return Answer{}, errMissing
	}
	key := e.row.SourceComputerID + "/" + e.row.DelegationID
	if pending, ok := t.spawnRuns.Load(key); ok {
		run, ok := pending.(*spawnEvaluation)
		if !ok {
			return Answer{}, errInvalid
		}
		return t.joinSpawn(ctx, e, run)
	}
	if err := e.admission.Grant.narrow(g); err != nil {
		return Answer{}, err
	}
	check, err := t.check(ctx, &e.admission, "")
	if err != nil {
		return Answer{}, err
	}
	if check.WorkspaceID != e.row.WorkspaceID || check.ProfileID != e.progress.ProfileID {
		return Answer{}, errDenied
	}
	e.progress.Limit = check.Limit
	if policy, ok := t.Children.(spawnPolicy); ok {
		var root string
		if t.Trees != nil {
			ws, err := t.Trees.DelegationWorkspace(ctx, e.row.WorkspaceID, e.progress.ProfileID)
			if err != nil {
				return Answer{}, err
			}
			root = ws.Root
		}
		return t.beginSpawn(e, key, policy, root)
	}
	return t.acceptStart(ctx, e)
}

func (t *Target) acceptStart(ctx context.Context, e *entry) (Answer, error) {
	var err error
	e.row.RequestJSON, err = encode(&e.admission)
	if err != nil {
		return Answer{}, err
	}
	if err := t.save(ctx, e, starting, true); err != nil {
		return Answer{}, err
	}
	t.signal()
	return Answer{State: &e.state}, nil
}

func (t *Target) signal() {
	select {
	case t.wake <- struct{}{}:
	default:
	}
}
