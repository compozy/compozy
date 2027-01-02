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

func (r Record) info() Info {
	output := r.OutputState
	clipped := r.OutputClipped
	if r.OutputRun != r.Run {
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
	if h.record.OutputRun != h.record.Run && (o.Run == 0 || o.Run == h.record.Run) {
		return &ReadResult{Run: h.record.Run, Ended: true, Untrusted: true}, nil
	}
	return h.manager.savedScreen(ctx, h.Info(), o)
}

func (m *Service) savedScreen(ctx context.Context, info Info, o ReadOptions) (*ReadResult, error) {
	ref := info.ref()
	if o.Run != 0 {
		ref.Run = o.Run
	}
	if m.records == nil || (ref.Run != info.Run && ref.Run != info.Run-1) {
		return nil, recordMissing()
	}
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
