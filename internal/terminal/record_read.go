package terminal

import (
	"context"
	"errors"
)

func (r Record) owner() *Owner {
	o := &Owner{SessionID: r.SessionID, HomeSessionID: r.HomeSessionID}
	switch r.OwnerKind {
	case sessionOwnerKind:
		o.OpenedBy = ActorKindAgent
	case remoteOwnerKind:
		o.OpenedBy = ActorKindRemoteAgent
		o.senderKey = r.OwnerRef
	default:
		if r.SessionID == "" {
			return nil
		}
		o.OpenedBy = ActorKindHuman
	}
	return o
}

// RunAgainReason keeps the saved terminal and the restart report consistent.
func RunAgainReason(reason string, seqLimit uint64, relaunch string) string {
	if seqLimit >= SequenceLimit {
		return sequenceExhausted
	}
	if relaunch == RelaunchPending || relaunch == RelaunchStarting {
		return "relaunch_active"
	}
	return reason
}

// A reservation advances Run before a process can replace the saved output.
func (r Record) displayRun() int {
	if r.OutputState == "saved" && r.OutputRun > 0 && r.OutputRun < r.Run && r.PID == 0 {
		return r.OutputRun
	}
	return r.Run
}

func (r Record) info() Info {
	output := r.OutputState
	clipped := r.OutputClipped
	if r.OutputRun != r.displayRun() {
		clipped = false
		output = "not_saved"
	}
	if output == "none" {
		output = "off"
	}
	relaunch := RelaunchNone
	if r.Relaunch != nil {
		relaunch = r.Relaunch.State
	}
	reason := RunAgainReason(r.NotRunnableReason, r.SeqLimit, relaunch)
	return Info{
		ID:             r.ID,
		WS:             r.WorkspaceID,
		ProfileID:      r.ProfileID,
		Run:            r.Run,
		Owner:          r.owner(),
		Title:          r.Title,
		Shell:          r.Shell,
		Cwd:            r.Cwd,
		Mode:           r.Mode,
		CreatedAt:      r.StartedAt,
		State:          terminalStateExited,
		Relaunch:       r.Relaunch,
		RestartableSet: r.RestartableSet,
		Restartable:    r.Restartable,
		Ended: &Ended{
			Reason:            string(r.EndReason),
			At:                r.EndedAt,
			Command:           r.Command,
			Output:            output,
			Clipped:           clipped,
			CanRunAgain:       reason == "",
			NotRunnableReason: reason,
		},
	}
}

func (i Info) CanReadRecord(actor Actor) bool {
	if actor.ProfileID != i.ProfileID {
		return false
	}
	if actor.Kind == ActorKindHuman {
		return true
	}
	if actor.Kind == ActorKindRemoteAgent && !actor.RemoteVerified {
		return false
	}
	return actor.IsAgent() && i.Owner != nil && i.Owner.OpenedBy == actor.Kind && i.Owner.BelongsTo(actor)
}

func (m *Service) appendEnded(ctx context.Context, items []Info, scope RecordScope) ([]Info, error) {
	if m.records == nil {
		return items, nil
	}
	rows, err := m.records.ListEndedTerminalRecords(ctx, scope)
	if err != nil {
		return nil, err
	}
	seen := make(map[ID]bool, len(items))
	for _, i := range items {
		seen[i.ID] = true
	}
	for _, r := range rows {
		if !seen[r.ID] {
			items = append(items, r.info())
		}
	}
	return items, nil
}

func (m *Service) lookupRecord(ctx context.Context, ref RunRef, includeActive bool) (Record, error) {
	if m.records == nil || ref.ID == "" || ref.ProfileID == "" {
		return Record{}, recordMissing()
	}
	rows, err := m.records.ListEndedTerminalRecords(
		ctx,
		RecordScope{
			ID:            ref.ID,
			IncludeActive: includeActive,
			WorkspaceID:   terminalWorkspaceID(ref.WorkspaceID),
			ProfileID:     ref.ProfileID,
		},
	)
	if err != nil {
		return Record{}, err
	}
	if len(rows) != 1 {
		return Record{}, recordMissing()
	}
	return rows[0], nil
}

func recordMissing() error {
	return newTerminalError(ErrorCodeNotFound, errorMessageNotFound, ErrNotFound)
}
func recordExited() error { return newTerminalError(ErrorCodeExited, errorMessageExited, ErrExited) }

type endedHandle struct {
	manager *Service
	record  Record
}

func (m *Service) endedHandle(ctx context.Context, ref RunRef) (Handle, error) {
	r, err := m.lookupRecord(ctx, ref, false)
	if err != nil {
		return nil, err
	}
	return &endedHandle{manager: m, record: r}, nil
}

func (h *endedHandle) Info() Info          { return h.record.info() }
func (h *endedHandle) MarkerNonce() string { return "" }
func (h *endedHandle) Screen(ctx context.Context, o ReadOptions) (*ReadResult, error) {
	r := h.record
	if o.Run == 0 {
		o.Run = r.displayRun()
	}
	if r.PID != 0 && r.OutputRun != r.Run && o.Run != r.Run {
		return nil, recordMissing()
	}
	return h.manager.savedScreen(ctx, r.RunRef, r.OutputRun, o)
}

func (m *Service) savedScreen(ctx context.Context, ref RunRef, outputRun int, o ReadOptions) (*ReadResult, error) {
	if m.records == nil || o.Run < 1 || o.Run > ref.Run || o.Run < outputRun || (outputRun == 0 && o.Run != ref.Run) {
		return nil, recordMissing()
	}
	// Each intervening reservation failed before the process started.
	if o.Run != outputRun {
		return &ReadResult{Run: o.Run, Ended: true, Untrusted: true}, nil
	}
	ref.Run = o.Run
	tail, err := m.records.ReadTerminalOutput(ctx, ref)
	if errors.Is(err, ErrNotFound) {
		return nil, recordMissing()
	}
	if err != nil {
		return nil, err
	}
	content := string(stripCSI(filterOutputControls(tail.Bytes, true)))
	if o.SinceSeq != 0 && o.SinceSeq >= tail.Seq {
		content = ""
	}
	if o.Grep != "" {
		content, err = grepOutput(content, o.Grep)
		if err != nil {
			return nil, err
		}
	}
	if o.MaxBytes > 0 && len(content) > o.MaxBytes {
		content = boundedTail(content, o.MaxBytes)
		tail.Clipped = true
	}
	return &ReadResult{
		Run:       ref.Run,
		Ended:     true,
		Content:   content,
		Untrusted: true,
		Truncated: tail.Clipped,
		Seq:       tail.Seq,
	}, nil
}

func (h *endedHandle) Attach(context.Context, AttachOptions) (Subscription, error) {
	return nil, recordExited()
}
func (h *endedHandle) Write(context.Context, Actor, []byte) error { return recordExited() }
func (h *endedHandle) Wait(context.Context, WaitCondition) (*WaitResult, error) {
	return nil, recordExited()
}
func (h *endedHandle) Signal(context.Context, Actor, Signal) error { return recordExited() }
func (h *endedHandle) StartRecording(context.Context, Actor) (RecordingRef, error) {
	return RecordingRef{}, recordExited()
}
func (h *endedHandle) StopRecording(context.Context, Actor) (RecordingRef, error) {
	return RecordingRef{}, recordExited()
}
func (h *endedHandle) RequestInput(context.Context, Actor, InputRequest) (*InputOutcome, error) {
	return nil, recordExited()
}
func (h *endedHandle) AnswerInput(context.Context, Actor, InputRequestID, InputAnswer) (*InputOutcome, error) {
	return nil, recordExited()
}
func (h *endedHandle) RejectInput(context.Context, Actor, InputRequestID, string) error {
	return recordExited()
}
func (h *endedHandle) PendingInput(InputRequestID) (*PendingInputRequest, error) {
	return nil, recordExited()
}
