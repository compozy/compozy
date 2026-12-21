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

	"github.com/compozy/compozy/internal/redact"
	terminalpty "github.com/compozy/compozy/internal/terminal/pty"
	"github.com/compozy/compozy/internal/toolruntime"
)

const (
	defaultExecYield = 10 * time.Second
	minimumExecYield = 250 * time.Millisecond
	maximumExecYield = 30 * time.Second
	execCaptureLimit = 4 << 20
	// The exec caller and the journal row each read the capture once.
	execCaptureReaders = 2
)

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
	cwd, workspaceID, releaseWorktree, err := m.resolveOpenWorkspace(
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
	request, err = m.authorizeExec(ctx, request, argv)
	if err != nil {
		return nil, err
	}
	ctx, releaseMove, err := m.guardSessionWrite(ctx, request.Actor.SessionID)
	if err != nil {
		return nil, err
	}
	releaseMove = sync.OnceFunc(releaseMove)
	defer releaseMove()
	lease := releaseWorktree
	releaseWorktree = nil
	run, err := m.startExec(ctx, request, argv, lease)
	if err != nil {
		return nil, err
	}
	run.producer, producer = producer, nil
	defer run.releaseUnpublishedEnvironment()
	if request.Visible {
		if err := m.publishExec(ctx, run, request); err != nil {
			run.producer.Release()
			run.producer = nil
			return nil, cleanupExecRun(ctx, run, err)
		}
		run.settlePublication()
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
		if !request.Visible {
			if closeErr := run.item.proc.Close(); closeErr != nil {
				resultErr = errors.Join(resultErr, fmt.Errorf("terminal: close completed exec: %w", closeErr))
			}
		}
		return result, resultErr
	case <-timer.C:
		if !request.Visible {
			if err := m.publishExec(ctx, run, request); err != nil {
				run.settlePublication()
				return nil, cleanupExecRun(ctx, run, err)
			}
		}
		run.settlePublication()
		return &ExecResult{
			StillRunning: true, TerminalID: new(run.item.Info().ID),
			Untrusted: true, CommandID: run.commandID,
		}, nil
	case <-ctx.Done():
		run.settlePublication()
		return nil, cleanupExecRun(ctx, run, context.Cause(ctx))
	}
}

func (m *Service) startExecLifecycle(run *execRun, request ExecRequest, argv []string) {
	run.lifecycleStarted = true
	if request.Visible {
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

func (m *Service) authorizeExec(ctx context.Context, request ExecRequest, argv []string) (ExecRequest, error) {
	if request.Actor.Kind != ActorKindAgent {
		return request, nil
	}
	classification := ClassifyArgv(argv, nil)
	if classification.Verdict == CommandVerdictDenied {
		return ExecRequest{}, fmt.Errorf(
			"terminal command is blocked by the irreversible-operation policy: %w",
			ErrPolicyDenied,
		)
	}
	switch strings.TrimSpace(request.Approval) {
	case "approved_once", "approved_always", "allowlisted":
		return request, nil
	}
	if m.execApprovals == nil {
		return ExecRequest{}, fmt.Errorf("agent terminal execution requires approval: %w", ErrApprovalRequired)
	}
	approval, err := m.execApprovals.AuthorizeTerminalExec(ctx, request, classification)
	if err != nil {
		return ExecRequest{}, err
	}
	request.Approval = strings.TrimSpace(approval)
	if request.Approval == "" {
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

// startExec reserves command ownership and starts an exec process with the validated actor environment.
func (m *Service) startExec(
	ctx context.Context,
	request ExecRequest,
	argv []string,
	releaseWorktree func(),
) (*execRun, error) {
	var startedProc Proc
	defer func() { m.releaseWorktreeAfterExit(startedProc, releaseWorktree) }()
	workspaceID := request.WS
	var err error
	request.Capabilities, err = m.Capabilities(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	settings, err := m.settings(ctx, workspaceID, request.Actor.ProfileID)
	if err != nil {
		return nil, fmt.Errorf("terminal: resolve exec settings: %w", err)
	}
	if err := validateSettings(settings); err != nil {
		return nil, err
	}
	id, err := newTerminalID(m.entropy)
	if err != nil {
		return nil, err
	}
	commandID, err := m.journal.ReserveCommandID(ctx, JournalWorkspaceID(workspaceID, request.Actor.ProfileID))
	if err != nil {
		return nil, fmt.Errorf("terminal: reserve exec command id: %w", err)
	}
	releaseCommandID := true
	defer func() {
		if releaseCommandID {
			m.journal.ReleaseCommandID(JournalWorkspaceID(workspaceID, request.Actor.ProfileID), commandID)
		}
	}()
	nonce, err := newMarkerNonce(m.entropy)
	if err != nil {
		return nil, err
	}
	spec, mode, err := execProcessSpec(request, argv, nonce)
	if err != nil {
		return nil, err
	}
	release, err := m.prepareEnvironment(ctx, workspaceID, request.Actor, settings, &spec)
	if err != nil {
		return nil, err
	}
	transferred := false
	defer func() {
		if !transferred {
			release()
		}
	}()
	proc, err := m.startTerminalProcess(ctx, request.Actor, spec)
	if err != nil {
		return nil, fmt.Errorf("terminal: start exec %q: %w", argv[0], err)
	}
	startedProc = proc
	info := m.execInfo(id, mode, request, argv)
	profileName := m.eventProfileName(ctx, request.Actor.ProfileID)
	item := newSession(ctx, m, proc, info, request.Actor, settings, nonce, profileName, 80, 24, true)
	item.captureOutput = true
	item.activity.command = true
	item.environmentRelease = release
	processRecord, err := m.processRegistration(ctx, item, spec)
	if err != nil {
		return nil, errors.Join(err, cleanupUnregisteredProcess(ctx, proc))
	}
	item.processRecord = processRecord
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

func execProcessSpec(request ExecRequest, argv []string, nonce string) (ProcSpec, Mode, error) {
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
	return boundInfo(Info{
		ID: id, WS: request.WS, ProfileID: request.Actor.ProfileID,
		Title: SanitizeTitle(strings.Join(argv, " ")),
		Shell: argv[0], Cwd: request.Cwd, Mode: mode, State: terminalStateRunning,
		Capabilities: request.Capabilities, CreatedAt: m.now(),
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

func (m *Service) publishExec(ctx context.Context, run *execRun, request ExecRequest) error {
	settings := run.item.settings(ctx)
	release, err := m.reserveAdmission(ctx, OpenRequest{WS: run.key.workspaceID, Actor: request.Actor}, settings)
	if err != nil {
		return err
	}
	defer release()
	if err := m.insert(run.key, run.item); err != nil {
		return err
	}
	m.registerJournalTerminal(run.item)
	run.registered.Store(true)
	m.untrackUnpublishedExec(run)
	info := run.item.Info()
	m.events.Notify(ctx, Event{
		Kind: EventKindOpened, WorkspaceID: info.WS, ProfileID: info.ProfileID, ProfileName: run.item.profileName,
		TerminalID: info.ID, Actor: request.Actor, Info: &info,
		Detail: &EventDetail{Mode: info.Mode, Cwd: info.Cwd, Title: info.Title}, At: m.now(),
	})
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

func terminalApprovalLabel(value string) string {
	switch strings.TrimSpace(value) {
	case "approved_once", "approved_always", "allowlisted":
		return strings.TrimSpace(value)
	default:
		return "none"
	}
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

func (m *Service) execResult(ctx context.Context, run *execRun, request ExecRequest) (*ExecResult, error) {
	info := run.item.Info()
	content, captureTruncated, _ := run.item.capturedOutput()
	output, truncated, err := shapeOutput(modelFacingOutput(content), request.Output)
	if err != nil {
		return nil, err
	}
	result := &ExecResult{
		ExitCode: info.Exit.Code, Signal: info.Exit.Signal, Output: output,
		Truncated: truncated || captureTruncated, Untrusted: true,
		DurationMs: m.now().Sub(run.startedAt).Milliseconds(), CommandID: run.commandID,
	}
	if run.registered.Load() {
		id := info.ID
		result.TerminalID = &id
	}
	if truncated || captureTruncated {
		spillCtx, cancelSpill := boundedCleanupContext(ctx, defaultJournalShutdownTimeout)
		spill, err := m.journal.WriteArtifact(
			spillCtx,
			info.WS,
			info.ProfileID,
			run.commandID,
			result.TerminalID,
			content,
			m.now().Add(infoSettingsRetention(run.item)),
		)
		cancelSpill()
		if err != nil {
			return nil, fmt.Errorf("terminal: preserve exec spill: %w", err)
		}
		result.Spill = &spill
	}
	return result, nil
}

func infoSettingsRetention(item *session) time.Duration {
	item.mu.RLock()
	defer item.mu.RUnlock()
	return time.Duration(item.policy.RecordingRetentionDays) * 24 * time.Hour
}

func cleanupExecRun(ctx context.Context, run *execRun, cause error) error {
	if run == nil {
		return cause
	}
	run.releaseCommandIdentity()
	item := run.item
	if item == nil {
		return cause
	}
	cleanupCtx, cancelCleanup := boundedCleanupContext(ctx, processCleanupTimeout)
	cleanupErr := cleanupProcess(cleanupCtx, item.proc)
	if !run.lifecycleStarted {
		item.manager.releaseWorktreeAfterExit(item.proc, item.worktreeRelease)
	}
	cancelCleanup()
	var completeErr error
	if item.processRecord != nil {
		completeCtx, cancelComplete := boundedCleanupContext(ctx, processCleanupTimeout)
		completeErr = item.processRecord.Complete(
			completeCtx,
			toolruntime.ProcessCompletion{Err: cause, Error: "terminal exec rollback"},
		)
		cancelComplete()
	}
	return errors.Join(cause, cleanupErr, completeErr)
}
