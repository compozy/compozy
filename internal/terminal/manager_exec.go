package terminal

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/compozy/compozy/internal/credential"
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/redact"
	terminalpty "github.com/compozy/compozy/internal/terminal/pty"
)

const (
	ApprovalOnSource = "approved_on_source"
	defaultExecYield = 10 * time.Second
	minimumExecYield = 250 * time.Millisecond
	maximumExecYield = 30 * time.Second
	execCaptureLimit = 4 << 20
	// The exec caller and the journal row each read the capture once.
	execCaptureReaders = 2
)

// Remote commands need a catalog entry even when a pipe exits before the first yield.
func (r ExecRequest) publishOnStart() bool {
	return r.Visible || r.Actor.Kind == ActorKindRemoteAgent
}

type execRun struct {
	item             *session
	key              terminalKey
	commandID        string
	startedAt        time.Time
	journaled        chan error
	journalFinished  chan struct{}
	lifecycleStarted bool
	registered       atomic.Bool
	decision         chan struct{}
	decideOnce       sync.Once
	releaseOnce      sync.Once
	captureReaders   atomic.Int32
	producer         *workspaceProducer
	releaseCommandID func()
}

func (m *Service) Exec(ctx context.Context, request ExecRequest) (*ExecResult, error) {
	if ctx == nil {
		return nil, errors.New("terminal: exec context is required")
	}
	argv := append([]string{strings.TrimSpace(request.Command)}, request.Args...)
	if argv[0] == "" {
		return nil, errors.New("terminal: exec command is required")
	}
	yield, err := execYieldDuration(request.YieldMs)
	if err != nil {
		return nil, err
	}
	if err := m.commandPace.wait(ctx, request.Actor); err != nil {
		return nil, err
	}
	cwd, workspaceID, roots, releaseWorktree, err := m.resolveOpenWorkspace(
		ctx, request.WS, strings.TrimSpace(request.Worktree), request.Cwd, request.Actor.ProfileID, &request.Actor,
	)
	if err != nil {
		return nil, err
	}
	defer func() { releaseWorktreeNow(releaseWorktree) }()
	request.WS, request.Cwd = workspaceID, cwd
	producer, err := m.beginWorkspaceProducer(workspaceID)
	if err != nil {
		return nil, err
	}
	defer func() {
		if producer != nil {
			producer.Release()
		}
	}()
	if err := m.admit(ctx, workspaceID, request.Actor); err != nil {
		return nil, err
	}
	settings, err := m.execSettings(ctx, &request)
	if err != nil {
		return nil, err
	}
	request, err = m.authorizeExec(ctx, request, roots, settings.Inspection)
	if err != nil {
		return nil, err
	}
	ctx, releaseMove, err := m.guardSessionWrite(ctx, request.Actor.SessionID)
	if err != nil {
		return nil, err
	}
	releaseMove = sync.OnceFunc(releaseMove)
	defer releaseMove()
	releaseAdmission, err := m.admitExec(ctx, request, settings)
	if err != nil {
		return nil, err
	}
	defer releaseAdmission()
	lease := releaseWorktree
	releaseWorktree = nil
	run, err := m.startExec(ctx, request, settings, argv, lease)
	if err != nil {
		return nil, err
	}
	run.producer, producer = producer, nil
	defer run.releaseUnpublishedEnvironment()
	if request.publishOnStart() {
		if err := m.publishExec(ctx, run, request); err != nil {
			run.producer.Release()
			run.producer = nil
			return nil, cleanupExecRun(ctx, run, err)
		}
		run.settlePublication()
		// The terminal now holds the slot. A hidden command keeps its reservation until Exec returns.
		releaseAdmission()
	} else {
		m.trackUnpublishedExec(run)
	}
	m.startExecLifecycle(run, request, argv)
	releaseMove()
	return m.awaitExecResult(ctx, run, request, yield)
}

func (m *Service) awaitExecResult(
	ctx context.Context,
	run *execRun,
	request ExecRequest,
	yield time.Duration,
) (*ExecResult, error) {
	timer := time.NewTimer(yield)
	defer timer.Stop()
	defer run.finishCaptureRead()
	select {
	case <-run.item.done:
		run.settlePublication()
		if journalErr := <-run.journaled; journalErr != nil {
			return nil, journalErr
		}
		result, resultErr := m.execResult(ctx, run, request)
		if !request.publishOnStart() {
			if closeErr := run.item.proc.Close(); closeErr != nil {
				resultErr = errors.Join(resultErr, fmt.Errorf("terminal: close completed exec: %w", closeErr))
			}
		}
		return result, resultErr
	case <-timer.C:
		if !request.publishOnStart() {
			if err := m.publishExec(ctx, run, request); err != nil {
				run.settlePublication()
				return nil, cleanupExecRun(ctx, run, err)
			}
		}
		run.settlePublication()
		return &ExecResult{
			StillRunning: true, InputPending: m.inputs.hasPending(run.item), TerminalID: new(run.item.Info().ID),
			Untrusted: true, CommandID: run.commandID,
		}, nil
	case <-ctx.Done():
		run.settlePublication()
		// The target owns a published remote terminal even if the sender disconnects before yield.
		if request.Actor.Kind == ActorKindRemoteAgent {
			return nil, context.Cause(ctx)
		}
		return nil, cleanupExecRun(ctx, run, context.Cause(ctx))
	}
}

func (m *Service) startExecLifecycle(run *execRun, request ExecRequest, argv []string) {
	run.lifecycleStarted = true
	if request.publishOnStart() {
		run.producer.MarkRegistered()
		run.item.beforeExitPublish = func(ctx context.Context, info Info) error {
			defer close(run.journalFinished)
			err := m.recordExecRow(ctx, run, request, argv, info)
			run.journaled <- err
			return err
		}
	} else {
		go m.recordExecAfterExit(run, request, argv)
	}
	run.item.start()
}

func (m *Service) authorizeExec(
	ctx context.Context, request ExecRequest, roots []string, patterns [][]string,
) (ExecRequest, error) {
	if !request.Actor.IsAgent() {
		return request, nil
	}
	classification := ClassifyExec(request, roots, patterns)
	if classification.Verdict == CommandVerdictDenied {
		return ExecRequest{}, fmt.Errorf(
			"terminal command is blocked by the irreversible-operation policy: %w",
			ErrPolicyDenied,
		)
	}
	switch strings.TrimSpace(request.Approval) {
	case ApprovalInspection:
		if classification.Reason == ApprovalInspection {
			return request, nil
		}
		request.Approval = ""
	case "approved_once", "approved_always", string(CommandVerdictAllowlisted):
		return request, nil
	case ApprovalOnSource:
		if request.Actor.Kind == ActorKindRemoteAgent && request.Actor.SenderKey != "" {
			return request, nil
		}
		request.Approval = ""
	}
	if m.execApprovals == nil {
		return ExecRequest{}, fmt.Errorf("agent terminal execution requires approval: %w", ErrApprovalRequired)
	}
	approval, err := m.execApprovals.AuthorizeTerminalExec(ctx, request, classification)
	if err != nil {
		return ExecRequest{}, err
	}
	request.Approval = strings.TrimSpace(approval)
	if request.Approval == "" || request.Approval == ApprovalInspection && classification.Reason != ApprovalInspection {
		return ExecRequest{}, fmt.Errorf("agent terminal execution requires approval: %w", ErrApprovalRequired)
	}
	return request, nil
}

func execYieldDuration(value int) (time.Duration, error) {
	if value == 0 {
		return defaultExecYield, nil
	}
	duration := time.Duration(value) * time.Millisecond
	if err := ValidateExecYieldDuration(duration); err != nil {
		return 0, err
	}
	return duration, nil
}

// ValidateExecYieldDuration enforces the public terminal exec yield range.
func ValidateExecYieldDuration(duration time.Duration) error {
	if duration < minimumExecYield || duration > maximumExecYield {
		return &Error{
			Code:    ErrorCodeTimeoutOutOfRange,
			Message: "terminal exec yield_ms must be between 250 and 30000",
			Err:     ErrUnsupported,
		}
	}
	return nil
}

// execSettings resolves the policy and the capabilities that apply to one command.
func (m *Service) execSettings(ctx context.Context, request *ExecRequest) (Settings, error) {
	capabilities, err := m.Capabilities(ctx, request.WS)
	if err != nil {
		return Settings{}, err
	}
	request.Capabilities = capabilities
	settings, err := m.settings(ctx, request.WS, request.Actor.ProfileID)
	if err != nil {
		return Settings{}, fmt.Errorf("terminal: resolve exec settings: %w", err)
	}
	return settings, validateSettings(settings)
}

// startExec reserves command ownership and starts an exec process with the validated actor environment.
func (m *Service) startExec(
	ctx context.Context,
	request ExecRequest,
	settings Settings,
	argv []string,
	releaseWorktree func(),
) (*execRun, error) {
	var startedProc Proc
	defer func() { m.releaseWorktreeAfterExit(startedProc, releaseWorktree) }()
	id, err := newTerminalID(m.entropy)
	if err != nil {
		return nil, err
	}
	commandID, err := m.journal.ReserveCommandID(ctx, JournalWorkspaceID(request.WS, request.Actor.ProfileID))
	if err != nil {
		return nil, fmt.Errorf("terminal: reserve exec command id: %w", err)
	}
	releaseCommandID := true
	defer func() {
		if releaseCommandID {
			m.journal.ReleaseCommandID(JournalWorkspaceID(request.WS, request.Actor.ProfileID), commandID)
		}
	}()
	spec, mode, err := m.execProcessSpec(request, argv)
	if err != nil {
		return nil, err
	}
	release, err := m.prepareEnvironment(ctx, request.WS, request.Actor, settings, &spec)
	if err != nil {
		return nil, err
	}
	transferred := false
	defer func() {
		if !transferred {
			release()
		}
	}()
	if request.Approval == ApprovalInspection {
		ApplyInspectionEnvironment(&spec)
	}
	delivery, err := m.prepareCredentials(ctx, request, id, &spec)
	if err != nil {
		return nil, err
	}
	if delivery != nil && delivery.request.Err() != nil {
		delivery.finish(ctx, m, "terminal_start_canceled")
		delivery.filter.close()
		return nil, delivery.request.Err()
	}
	proc, err := m.startTerminalProcess(ctx, request.Actor, spec)
	if err != nil {
		if delivery != nil {
			delivery.startFailure(ctx, m, err)
		}
		return nil, fmt.Errorf("terminal: start exec %q: %w", argv[0], err)
	}
	startedProc = proc
	if delivery != nil {
		delivery.receipt.Outcome = credential.Delivered
		request.Cwd = spec.Cwd
	}
	info := m.execInfo(id, mode, request, argv)
	profileName := m.eventProfileName(ctx, request.Actor.ProfileID)
	item := newSession(ctx, m, proc, info, request.Actor, settings, spec.MarkerNonce, profileName, 80, 24, true)
	if delivery != nil {
		item.secrets.Store(delivery.filter)
	}
	item.captureOutput = true
	item.runsCommand = true
	item.monitorCommand = strings.Join(diagnostics.RedactArgs(argv), " ")
	item.activity.command = true
	item.environmentRelease = release
	if err := m.registerExec(ctx, item, spec, delivery); err != nil {
		return nil, err
	}
	item.worktreeRelease = releaseWorktree
	releaseWorktree = nil
	releaseCommandID = false
	transferred = true
	return m.newExecRun(item, commandID), nil
}

func (m *Service) newExecRun(item *session, commandID string) *execRun {
	info := item.info
	run := &execRun{
		journalFinished: make(chan struct{}),
		item:            item, key: terminalKey{workspaceID: info.WS, profileID: info.ProfileID, id: info.ID},
		commandID: commandID, startedAt: m.now(), journaled: make(chan error, 1), decision: make(chan struct{}),
		releaseCommandID: func() {
			m.journal.ReleaseCommandID(JournalWorkspaceID(info.WS, info.ProfileID), commandID)
		},
	}
	run.captureReaders.Store(execCaptureReaders)
	return run
}

// finishCaptureRead drops the captured bytes after the caller and the journal row have both
// read them. A published terminal outlives its command and would retain them until the reaper.
func (r *execRun) finishCaptureRead() {
	if r.captureReaders.Add(-1) == 0 {
		r.item.releaseCapture()
	}
}

func (m *Service) execProcessSpec(request ExecRequest, argv []string) (ProcSpec, Mode, error) {
	nonce, err := newMarkerNonce(m.entropy)
	if err != nil {
		return ProcSpec{}, "", err
	}
	mode, ptyMode, err := execModes(request.Visible, request.Capabilities)
	if err != nil {
		return ProcSpec{}, "", err
	}
	return ProcSpec{
		Argv: argv, Cwd: request.Cwd, Env: request.Env,
		Cols: 80, Rows: 24, Mode: ptyMode, MarkerNonce: nonce,
	}, mode, nil
}

func (m *Service) execInfo(id ID, mode Mode, request ExecRequest, argv []string) Info {
	createdAt := m.now()
	return boundInfo(Info{
		ID: id, WS: request.WS, ProfileID: request.Actor.ProfileID,
		Title: SanitizeTitle(strings.Join(argv, " ")),
		Shell: argv[0], Cwd: request.Cwd, Mode: mode, State: terminalStateRunning,
		Foreground:   commandForeground(argv[0], createdAt),
		Capabilities: request.Capabilities, CreatedAt: createdAt,
	}, request.Actor)
}

func execModes(visible bool, capabilities Capabilities) (Mode, terminalpty.Mode, error) {
	if !visible {
		return ModePipe, terminalpty.ModePipe, nil
	}
	if !capabilities.Interactive {
		return "", "", &Error{
			Code:     ErrorCodeInteractiveUnavailable,
			Message:  "interactive terminals are unavailable in this workspace",
			Platform: runtime.GOOS, Err: ErrInteractive,
		}
	}
	return ModePTY, terminalpty.ModePTY, nil
}

// publishExec gives a running command its terminal. The limits applied before the start, so only a
// canceled caller, a closed workspace, or a daemon shutdown can refuse it.
func (m *Service) publishExec(ctx context.Context, run *execRun, request ExecRequest) error {
	if err := requestContextError(ctx, "publish exec"); err != nil {
		return err
	}
	// Only a published command has a catalog row, so a short hidden command skips the lineage read.
	owner := m.agentOwner(ctx, run.key.workspaceID, request.Actor)
	run.item.mu.Lock()
	run.item.info.Owner = owner
	run.item.mu.Unlock()
	if err := m.insert(run.key, run.item); err != nil {
		return err
	}
	m.registerJournalTerminal(run.item)
	run.registered.Store(true)
	m.untrackUnpublishedExec(run)
	info := run.item.Info()
	if !request.publishOnStart() {
		m.logExecOverLimit(&info, run.item.settings(ctx))
	}
	m.events.Notify(ctx, Event{
		Kind: EventKindOpened, WorkspaceID: info.WS, ProfileID: info.ProfileID, ProfileName: run.item.profileName,
		TerminalID: info.ID, Actor: request.Actor, Info: &info,
		Detail: &EventDetail{Mode: info.Mode, Cwd: info.Cwd, Title: info.Title}, At: m.now(),
	})
	// A pipe has no terminal state to read.
	run.item.watched.Store(info.Mode == ModePTY)
	return nil
}

func (m *Service) recordExecAfterExit(run *execRun, request ExecRequest, argv []string) {
	defer close(run.journalFinished)
	<-run.item.done
	<-run.decision
	ctx, cancel := boundedCleanupContext(run.item.ctx, defaultJournalShutdownTimeout)
	defer cancel()
	run.journaled <- m.recordExecRow(ctx, run, request, argv, run.item.Info())
}

func (m *Service) recordExecRow(
	ctx context.Context,
	run *execRun,
	request ExecRequest,
	argv []string,
	info Info,
) error {
	defer m.untrackUnpublishedExec(run)
	defer run.producer.Release()
	defer run.releaseCommandIdentity()
	duration := m.now().Sub(run.startedAt).Milliseconds()
	digest := argvDigest(argv)
	approval := terminalApprovalLabel(request.Approval)
	if request.Actor.Kind == ActorKindHuman {
		approval = "human"
	}
	content, captureTruncated, outputBytes := run.item.capturedOutput()
	run.finishCaptureRead()
	row := CommandRow{
		ID: run.commandID, ProfileID: info.ProfileID, ProfileName: run.item.profileName, Actor: request.Actor,
		Command: redact.String(strings.Join(argv, " ")), ArgvDigest: &digest, Cwd: info.Cwd, StartedAt: run.startedAt,
		DurationMs: &duration, ExitCause: info.Exit.Cause, ExitCode: info.Exit.Code, ExitSignal: info.Exit.Signal,
		DetectedBy: "exact", Approval: approval, OutputBytes: outputBytes, Truncated: captureTruncated,
		OutputTail: OutputTailFromBytes(content),
	}
	if run.registered.Load() {
		id := info.ID
		row.TerminalID = &id
	}
	return m.journal.RecordQueued(ctx, info, row)
}

func (r *execRun) settlePublication() {
	r.decideOnce.Do(func() { close(r.decision) })
}

func (r *execRun) releaseCommandIdentity() {
	if r == nil || r.releaseCommandID == nil {
		return
	}
	r.releaseOnce.Do(r.releaseCommandID)
}
