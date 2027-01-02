package terminal

import (
	"context"
	"strings"

	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/redact"
)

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
		ID:          run.commandID,
		ProfileID:   info.ProfileID,
		ProfileName: run.item.profileName,
		Actor:       request.Actor,
		Command: redact.String(
			strings.Join(diagnostics.RedactArgs(argv), " "),
		),
		ArgvDigest:  &digest,
		Cwd:         info.Cwd,
		StartedAt:   run.startedAt,
		DurationMs:  &duration,
		ExitCause:   info.Exit.Cause,
		ExitCode:    info.Exit.Code,
		ExitSignal:  info.Exit.Signal,
		DetectedBy:  "exact",
		Approval:    approval,
		OutputBytes: outputBytes,
		Truncated:   captureTruncated,
		OutputTail:  OutputTailFromBytes(content),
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
