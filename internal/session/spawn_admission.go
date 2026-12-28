package session

import (
	"context"
	"errors"
	"sync"

	"github.com/compozy/compozy/internal/store"
)

var errAdmittedSpawnsPending = errors.New("session: admitted spawn or worker recovery is pending")

// admittedSpawn is a child that passed the limits. It is registered as starting, and its provider did
// not start yet. For a repeated request it holds the child that already exists.
type admittedSpawn struct {
	start         *acceptedSessionStart
	parent        *Info
	parentPolicy  store.SessionPermissionPolicy
	childPolicy   store.SessionPermissionPolicy
	existing      *Session
	existingStart *sessionStartRun
}

// admitSpawn checks the limits and registers the child as one step under spawnMu. A registered child
// counts against every limit and is visible to a parent stop, a tree delete and a Later move, so the
// provider start runs after this step and does not hold back other spawns.
func (m *Manager) admitSpawn(ctx context.Context, opts *SpawnOpts) (admittedSpawn, error) {
	unlock, err := m.lockSpawnAdmission(ctx)
	if err != nil {
		return admittedSpawn{}, err
	}
	defer unlock()

	admitCtx := ctx
	if opts != nil && (opts.SpawnRole == store.SubagentSpawnRole || opts.SpawnRole == SpawnRoleAutoTitle) {
		locked, release, err := m.lockConversationOperations(ctx, []string{opts.ParentSessionID})
		if err != nil {
			return admittedSpawn{}, err
		}
		defer release()
		admitCtx = locked
	}

	// Keep the original generation across the pre-create hooks. A resume
	// with the same ID does not authorize the old parent's spawn.
	var owner *Session
	if opts != nil {
		owner, _ = m.Get(opts.ParentSessionID)
	}
	normalized, parent, lineage, parentPolicy, childPolicy, err := m.prepareSpawnWithPolicies(admitCtx, opts)
	if err != nil {
		return admittedSpawn{}, err
	}
	desiredID := ""
	if normalized.SpawnRole == store.SubagentSpawnRole && normalized.IdempotencyKey != "" {
		desiredID = subagentChildSessionID(parent.ID, normalized.IdempotencyKey)
		if existing, ok := m.Get(desiredID); ok {
			return admittedSpawn{existing: existing, existingStart: m.sessionStartRun(desiredID)}, nil
		}
	}

	if err := m.checkSessionCreationAdmission(admitCtx); err != nil {
		return admittedSpawn{}, err
	}
	spec, err := m.prepareCreateStart(admitCtx, spawnCreateOptions(parent, &normalized, lineage, desiredID))
	if err != nil {
		return admittedSpawn{}, err
	}
	parentStopped := func() bool {
		return lineage.AutoStopOnParent && owner != nil && owner.currentState() != StateActive
	}
	if parentStopped() {
		return admittedSpawn{}, spawnValidation("parent stopped during spawn admission")
	}
	// The start outlives the parent conversation lock, so its context must not claim that lock.
	start, err := m.acceptSessionStart(admitCtx, ctx, &spec)
	if err != nil {
		return admittedSpawn{}, err
	}
	// Registration precedes this read. Either the stop scan sees the child
	// or the canceled start follows the existing failed-launch cleanup path.
	if parentStopped() {
		start.spec.discardStartFailure = true
		start.run.cancel(spawnValidation("parent stopped during spawn admission"))
	}
	return admittedSpawn{start: start, parent: parent, parentPolicy: parentPolicy, childPolicy: childPolicy}, nil
}

func (m *Manager) lockSpawnAdmission(ctx context.Context) (func(), error) {
	owners, ok := ctx.Value(conversationOperationOwnersContextKey{}).(conversationOperationOwners)
	if ok && len(owners) > 0 {
		return nil, ErrPromptInProgress
	}
	if err := m.spawnMu.LockContext(ctx); err != nil {
		return nil, err
	}
	return m.spawnMu.Unlock, nil
}

type spawnAdmissionReleaseContextKey struct{}

// lockSpawnResumeAdmission holds spawn admission from the limit check of a resumed child until its start
// is accepted. The start releases it through the returned context. The caller releases it for a resume
// that ends earlier.
func (m *Manager) lockSpawnResumeAdmission(ctx context.Context) (context.Context, func(), error) {
	unlock, err := m.lockSpawnAdmission(ctx)
	if err != nil {
		return nil, nil, err
	}
	release := sync.OnceFunc(unlock)
	return context.WithValue(ctx, spawnAdmissionReleaseContextKey{}, release), release, nil
}

// releaseSpawnResumeAdmission lets the next spawn or resume continue. An accepted start is registered,
// so it counts against every limit.
func releaseSpawnResumeAdmission(ctx context.Context) {
	if release, ok := ctx.Value(spawnAdmissionReleaseContextKey{}).(func()); ok {
		release()
	}
}

func (m *Manager) checkAdmittedSpawns(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !m.spawnMu.TryLock() {
		return errAdmittedSpawnsPending
	}
	m.spawnMu.Unlock()
	return ctx.Err()
}

func (m *Manager) waitForAdmittedSpawnsContext(ctx context.Context) error {
	unlock, err := m.lockSpawnAdmission(ctx)
	if err != nil {
		return err
	}
	unlock()
	return ctx.Err()
}
