package terminal

import (
	"context"
	"errors"
	"fmt"

	"github.com/compozy/compozy/internal/credential"
	"github.com/compozy/compozy/internal/subprocess"
	terminalpty "github.com/compozy/compozy/internal/terminal/pty"
)

type terminalLaunch struct {
	previous    *Record
	worktree    string
	spec        ProcSpec
	info        Info
	origin      Actor
	settings    Settings
	nonce       string
	titlePinned bool
	startLabel  string
	// consumerOwned marks a terminal that its opener releases.
	consumerOwned bool
	// worktreeRelease ends the worktree usage lease; the launch owns it once called.
	worktreeRelease func()
}

// launchTerminal starts an owned terminal with workspace settings and actor-bound process identity.
func (m *Service) launchTerminal(
	ctx context.Context,
	launch *terminalLaunch,
) (*session, terminalKey, error) {
	request := launchRequest{Argv: launch.spec.Argv, Env: launch.spec.Env, Shell: !launch.consumerOwned}
	release, err := m.prepareEnvironment(ctx, launch.info.WS, launch.origin, launch.settings, &launch.spec)
	if err != nil {
		releaseWorktreeNow(launch.worktreeRelease)
		return nil, terminalKey{}, err
	}
	transferred := false
	defer func() {
		if !transferred {
			release()
		}
	}()
	record, err := m.reserveRecord(ctx, &launch.info, launch.previous, launch.worktree, request, launch.spec)
	if err != nil {
		releaseWorktreeNow(launch.worktreeRelease)
		return nil, terminalKey{}, err
	}
	markTerminalRun(&launch.spec, launch.info.ID, launch.info.Run)
	proc, err := m.startTerminalProcess(ctx, launch.origin, launch.spec)
	if err != nil {
		m.failRecord(ctx, record, startedBeforeFailure(err))
		releaseWorktreeNow(launch.worktreeRelease)
		return nil, terminalKey{}, fmt.Errorf("terminal: start %s: %w", launch.startLabel, err)
	}
	defer func() {
		if !transferred {
			m.failRecord(ctx, record, true)
		}
	}()
	profileName := m.eventProfileName(ctx, launch.info.ProfileID)
	item := newSession(
		ctx,
		m,
		proc,
		launch.info,
		record,
		launch.origin,
		launch.settings,
		launch.nonce,
		profileName,
		launch.spec.Cols,
		launch.spec.Rows,
		launch.titlePinned,
	)
	item.activity.integrated = launch.spec.ShellIntegration
	item.consumerOwned = launch.consumerOwned
	processRecord, err := m.processRegistration(ctx, item, launch.spec)
	if err != nil {
		cleanupErr := cleanupUnregisteredProcess(ctx, proc)
		m.releaseWorktreeAfterExit(proc, launch.worktreeRelease)
		return nil, terminalKey{}, errors.Join(err, cleanupErr)
	}
	item.environmentRelease = release
	item.worktreeRelease = launch.worktreeRelease
	key := terminalKey{
		workspaceID: launch.info.WS,
		profileID:   launch.info.ProfileID,
		id:          launch.info.ID,
	}
	item.activateRecord(ctx)
	if err := m.insert(key, item); err != nil {
		cleanupErr := cleanupRegisteredProcess(ctx, proc, processRecord, err)
		m.releaseWorktreeAfterExit(proc, launch.worktreeRelease)
		return nil, terminalKey{}, cleanupErr
	}
	transferred = true
	return item, key, nil
}

func startedBeforeFailure(err error) bool {
	fact, ok := errors.AsType[*terminalpty.StartError](err)
	return ok && fact.Started
}

// startTerminalProcess keeps open and exec launches on the same actor-bound priority policy.
func (m *Service) startTerminalProcess(ctx context.Context, actor Actor, spec ProcSpec) (Proc, error) {
	if m.stopping.Load() {
		return nil, ErrShuttingDown
	}
	spec.Logger = m.logger
	if actor.IsAgent() {
		spec.Niceness = m.agentNiceness
	}
	proc, err := m.pty.Start(ctx, spec)
	if err != nil {
		return nil, err
	}
	if actor.IsAgent() {
		subprocess.ApplyLaunchNiceness(m.logger, proc.ProcessGroupID(), m.agentNiceness)
	}
	return proc, nil
}

func (m *Service) startExecProcess(
	ctx context.Context,
	request *ExecRequest,
	info *Info,
	spec *ProcSpec,
) (Proc, *credentialDelivery, error) {
	delivery, err := m.prepareCredentials(ctx, *request, info.ID, spec)
	if err != nil {
		return nil, nil, err
	}
	if delivery != nil && delivery.request.Err() != nil {
		delivery.finish(ctx, m, "terminal_start_canceled")
		delivery.filter.close()
		return nil, nil, delivery.request.Err()
	}
	markTerminalRun(spec, info.ID, info.Run)
	proc, err := m.startTerminalProcess(ctx, request.Actor, *spec)
	if err != nil {
		if delivery != nil {
			delivery.startFailure(ctx, m, err)
		}
		return nil, nil, fmt.Errorf("terminal: start exec %q: %w", info.Shell, err)
	}
	if delivery != nil {
		delivery.receipt.Outcome = credential.Delivered
	}
	return proc, delivery, nil
}

func (m *Service) registerExec(ctx context.Context, item *session, spec ProcSpec, delivery *credentialDelivery) error {
	_, err := m.processRegistration(ctx, item, spec)
	if err != nil {
		cleanupErr := cleanupUnregisteredProcess(ctx, item.proc)
		item.cancel()
		if item.vt != nil {
			cleanupErr = errors.Join(cleanupErr, item.vt.Close())
		}
		if delivery != nil {
			delivery.finish(ctx, m, "terminal_registration_failed")
			delivery.filter.close()
		}
		return errors.Join(err, cleanupErr)
	}
	if delivery != nil {
		if spec.CredentialStdin {
			// Start consumes the grant. Keep the writer in the drain for a possible late error.
			m.mu.Lock()
			m.retainCredentialUseLocked()
			m.mu.Unlock()
			item.stdin = delivery
		}
		delivery.finish(ctx, m, "")
	}
	return nil
}
