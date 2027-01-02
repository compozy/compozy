package session

import (
	"context"
	"errors"
	"fmt"

	"github.com/compozy/compozy/internal/store"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

type acceptedSessionStart struct {
	spec    *sessionStartSpec
	runtime sessionStartRuntime
	session *Session
	storage sessionStartStorage
	run     *sessionStartRun
	proc    *AgentProcess
	// processStopPending retains the owned call result; each attempt cancels its cleanup context.
	processStopPending <-chan error
	async              bool
	persistFailure     bool
	// cleanupPending transfers start-run completion to recorder cleanup.
	cleanupPending bool
	// recorderClosing distinguishes joining Close from retrying an unfinished write.
	recorderClosing bool
	// shutdownInterrupted keeps the start failure in the run result across settlement retries.
	shutdownInterrupted bool
	retainedFailure     *failedStartRetention
	catalogRowCreated   bool
}

// acceptSessionStart resolves routing before persistence so invalid configuration cannot create sessions.
func (m *Manager) acceptSessionStart(
	acceptCtx context.Context,
	runBaseCtx context.Context,
	spec *sessionStartSpec,
) (_ *acceptedSessionStart, err error) {
	if acceptCtx == nil || runBaseCtx == nil {
		return nil, errors.New("session: accept start contexts are required")
	}
	if spec == nil {
		return nil, errors.New("session: start spec is required")
	}

	runtime, err := m.resolveAcceptedStartRuntime(acceptCtx, spec)
	if err != nil {
		return nil, err
	}
	releaseCheckout, err := m.enterCheckout(acceptCtx, spec.cwd)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			releaseCheckout()
		}
	}()
	return m.acceptReservedSessionStart(acceptCtx, runBaseCtx, spec, &runtime, releaseCheckout)
}

func (m *Manager) acceptReservedSessionStart(
	acceptCtx, runBaseCtx context.Context,
	spec *sessionStartSpec,
	runtime *sessionStartRuntime,
	releaseCheckout func(),
) (_ *acceptedSessionStart, err error) {
	releaseLifecycle, err := m.reserveStartLifecycle(acceptCtx, spec.sessionID, spec.workspace.ID)
	if err != nil {
		return nil, fmt.Errorf("session: reserve %s session %q: %w", spec.startAction, spec.sessionID, err)
	}
	defer releaseLifecycle()
	if spec.worktreeID != "" && m.worktreeDeliveryFences[spec.workspace.ID+"\x00"+spec.worktreeID] {
		m.releaseReservation(spec.sessionID)
		return nil, fmt.Errorf("%w: worktree delivery is in progress", ErrValidation)
	}
	defer func() {
		if err != nil {
			m.releaseReservation(spec.sessionID)
		}
	}()

	if err := m.refreshAcceptedStartAuthority(acceptCtx, spec, runtime); err != nil {
		return nil, err
	}

	createCatalogRow, err := m.acceptedStartCreatesCatalogRow(acceptCtx, spec)
	if err != nil {
		return nil, err
	}
	storage, err := m.prepareSessionStartStorage(spec)
	if err != nil {
		return nil, fmt.Errorf("session: prepare %s storage for %q: %w", spec.startAction, spec.sessionID, err)
	}
	run, err := m.newSessionStartRun(runBaseCtx, spec.sessionID)
	if err != nil {
		cleanupErr := m.cleanupFailedStart(storage.createdDir, storage.recorder, nil)
		return nil, errors.Join(err, cleanupErr)
	}
	defer func() {
		if err == nil {
			return
		}
		m.finishSessionStartRun(spec.sessionID, run, err)
	}()
	if err := m.revalidateSpawnedLineageForStart(acceptCtx, spec); err != nil {
		cleanupErr := m.cleanupFailedStart(storage.createdDir, storage.recorder, nil)
		return nil, errors.Join(err, cleanupErr)
	}

	spec.resolveDefinitionPermissionPolicy(runtime.agentDef)
	session := spec.newStartingSession(runtime.agent, runtime.agentDef, storage, m.now())
	session.followUpMode = m.busyInputDefaultMode
	session.steerBoundaryTimeout = m.busyInput.SteerBoundaryTimeout
	session.pendingDeriveReceipt = cloneDerivationReceipt(spec.deriveReceipt)
	if err := m.registerSlot(acceptCtx, session); err != nil {
		cleanupErr := m.cleanupFailedStart(storage.createdDir, storage.recorder, nil)
		return nil, errors.Join(err, cleanupErr)
	}
	if err := m.persistAcceptedStart(acceptCtx, spec, session); err != nil {
		m.remove(session.ID)
		cleanupErr := m.cleanupFailedStart(storage.createdDir, storage.recorder, nil)
		return nil, errors.Join(
			fmt.Errorf("session: persist accepted start for %q: %w", spec.sessionID, err),
			cleanupErr,
		)
	}

	m.recordInitialCheckout(acceptCtx, spec, session)
	run.releaseCheckout = releaseCheckout
	return &acceptedSessionStart{
		spec: spec, runtime: *runtime, session: session, storage: storage, run: run,
		catalogRowCreated: createCatalogRow,
	}, nil
}

func (m *Manager) acceptedStartCreatesCatalogRow(ctx context.Context, spec *sessionStartSpec) (bool, error) {
	if m.sessionCatalog == nil || spec.startAction != sessionStartActionCreate || spec.deriveReceipt != nil {
		return false, nil
	}
	_, err := m.sessionCatalog.SessionInstanceID(ctx, spec.sessionID)
	if errors.Is(err, store.ErrSessionNotFound) {
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("session: check catalog ownership for start %q: %w", spec.sessionID, err)
	}
	return false, nil
}

// resolveAcceptedStartRuntime resolves and validates the start's runtime and pins its
// creation identity before anything is persisted.
func (m *Manager) resolveAcceptedStartRuntime(
	acceptCtx context.Context,
	spec *sessionStartSpec,
) (sessionStartRuntime, error) {
	runtime, err := m.resolveSessionStartRuntime(acceptCtx, spec, true)
	if err != nil {
		spec.startLogger(m).Warn(
			"session.start.runtime_prepare_failed",
			"phase", spec.startAction,
			"error", err,
		)
		return sessionStartRuntime{}, fmt.Errorf(
			"session: resolve %s runtime for %q: %w", spec.startAction, spec.sessionID, err,
		)
	}
	if !spec.deferRuntimeValidation {
		if err := m.validateExplicitStartModel(acceptCtx, &runtime, spec); err != nil {
			return sessionStartRuntime{}, err
		}
	}
	if spec.creationIdentityPinned || spec.workspace.Scope == workspacepkg.ScopeUser {
		if err := prepareStartCreationIdentityIfEnabled(spec, runtime.agent); err != nil {
			return sessionStartRuntime{}, fmt.Errorf(
				"session: prepare creation identity for %q: %w",
				spec.sessionID,
				err,
			)
		}
	}
	return runtime, nil
}

// persistAcceptedStart writes the accepted start. A derived child only writes its meta
// here: its catalog row is committed later together with its derive receipt, so
// nothing publishes the child before that transaction.
func (m *Manager) persistAcceptedStart(ctx context.Context, spec *sessionStartSpec, session *Session) error {
	if spec.instanceID != "" && spec.sessionType != SessionTypeTriage {
		return m.persistInstanceAcceptedStart(ctx, spec.instanceID, session)
	}
	if spec.deriveReceipt != nil {
		return m.persistSessionMetadataOnly(session)
	}
	if spec.startAction == sessionStartActionCreate {
		if err := m.registerChildSettleWake(ctx, session.Info()); err != nil {
			return err
		}
	}
	if spec.annotation != nil {
		session.persistMu.Lock()
		defer session.persistMu.Unlock()
		return m.persistSessionLifecycleStateWithAnnotation(
			ctx, session, true, spec.annotation, spec.annotationIntent, spec.childToolGrant,
		)
	}
	return m.persistSessionLifecycleState(ctx, session, true)
}

func (m *Manager) refreshAcceptedStartAuthority(
	acceptCtx context.Context,
	spec *sessionStartSpec,
	runtime *sessionStartRuntime,
) error {
	if err := m.refreshStartLineage(acceptCtx, spec); err != nil {
		return err
	}
	if err := m.applyInstanceCeiling(acceptCtx, spec, &runtime.agent); err != nil {
		return err
	}
	if err := m.applyCreatorLimits(spec, &runtime.agent); err != nil {
		return err
	}
	if spec.creator.Limits != nil {
		if err := validateCreatorLaunch(
			spec,
			spec.permissions,
			spec.cwd,
			spec.executionAdditionalDirs(acceptCtx),
		); err != nil {
			return err
		}
	}
	// The launch checks the paths again after the hooks. This check refuses a create before it leaves
	// a failed session behind.
	if spec.instancePermissionCeiling != nil && spec.startAction == sessionStartActionCreate {
		if err := validateInstancePaths(
			*spec.instancePermissionCeiling, spec.cwd, spec.executionAdditionalDirs(acceptCtx),
		); err != nil {
			return err
		}
	}
	// Refresh reads persisted lineage on resume; materialize afterwards so legacy
	// derived sessions are repaired without treating computed grants as create input.
	if err := spec.materializeRootDelegationPolicy(
		runtime.agentDef,
		runtime.agent,
		m.toolsetCatalog,
		m.toolUniverse,
	); err != nil {
		return fmt.Errorf("session: materialize delegation tools for %q: %w", spec.sessionID, err)
	}
	return nil
}
