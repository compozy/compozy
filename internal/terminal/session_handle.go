package terminal

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	terminalvt "github.com/compozy/compozy/internal/terminal/vt"
)

func (s *session) MonitorCommand() string {
	if s.monitorCommand != "" {
		return s.monitorCommand
	}
	return s.Info().Shell
}

func (s *session) Info() Info {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.infoSnapshotLocked()
}

func (s *session) infoSnapshotLocked() Info {
	info := s.info
	info.Exit = cloneExit(s.info.Exit)
	if s.info.Owner != nil {
		info.Owner = new(*s.info.Owner)
		if info.Owner.Remote != nil {
			info.Owner.Remote = new(*info.Owner.Remote)
		}
	}
	if s.info.Foreground != nil {
		info.Foreground = new(*s.info.Foreground)
	}
	return info
}

func (s *session) Screen(ctx context.Context, options ReadOptions) (*ReadResult, error) {
	if err := requestContextError(ctx, "read"); err != nil {
		return nil, err
	}
	if options.Run != 0 && options.Run != s.info.Run {
		if s.record == nil {
			return nil, recordMissing()
		}
		return s.manager.savedScreen(ctx, s.record.RunRef, s.record.OutputRun, options)
	}
	view := strings.TrimSpace(options.View)
	if view == "" {
		view = terminalViewScreen
	}
	if s.Info().Mode == ModePipe && view == terminalViewScreen {
		mode := s.Info().Mode
		return nil, &Error{
			Code:    ErrorCodeNotInteractive,
			Message: "pipe terminals do not have a screen",
			Mode:    mode,
			Err:     ErrNotInteractive,
		}
	}
	s.touch()
	result, err := s.readView(ctx, view, options)
	if err != nil {
		return nil, err
	}
	result.Run = s.info.Run
	result.InputPending = s.manager.inputs.hasPending(s)
	return result, nil
}

func (s *session) readView(ctx context.Context, view string, options ReadOptions) (*ReadResult, error) {
	switch view {
	case terminalViewScreen:
		snapshot, modes, err := s.readScreen(ctx, options.IncludeModes)
		if err != nil {
			return nil, fmt.Errorf("terminal: read screen: %w", err)
		}
		return &ReadResult{
			ModePreamble: modes, Content: modelFacingText(snapshot.Content),
			Seq: snapshot.Seq, Busy: snapshot.Busy, Untrusted: true,
		}, nil
	case terminalViewTail:
		return s.readTail(options)
	case "lines":
		return s.readLines(ctx, options)
	default:
		return nil, fmt.Errorf("terminal read view must be screen, tail, or lines: %w", ErrUnsupported)
	}
}

func (s *session) readScreen(ctx context.Context, includeModes bool) (terminalvt.Snapshot, string, error) {
	// Only a mode-aware read needs to exclude producers. They use streamMu
	// across both the ring change and the corresponding VT mailbox write.
	if includeModes {
		s.streamMu.Lock()
		defer s.streamMu.Unlock()
	}
	snapshot, err := s.vt.Screen(ctx)
	if err != nil || !includeModes || snapshot.Busy {
		return snapshot, "", err
	}
	return snapshot, resetSequence + s.ring.screenModesAt(snapshot.Seq), nil
}

func (s *session) readTail(options ReadOptions) (*ReadResult, error) {
	var preamble string
	var segments []OutputSegment
	var seq uint64
	truncated := false
	if options.SinceSeq == 0 {
		segments, seq, truncated = s.ring.SnapshotSegments()
	} else {
		replay := s.ring.ReplayFrom(options.SinceSeq)
		preamble, seq, truncated = string(replay.Preamble), replay.Seq, replay.Truncated
		segments = make([]OutputSegment, 0, len(replay.Segments))
		for _, segment := range replay.Segments {
			segments = append(segments, segment.Segment)
		}
	}
	content := modelFacingText(preamble + RenderOutputSegments(segments))
	if options.Grep != "" {
		var err error
		content, err = grepOutput(content, options.Grep)
		if err != nil {
			return nil, err
		}
	}
	if options.MaxBytes > 0 && len(content) > options.MaxBytes {
		content = boundedTail(content, options.MaxBytes)
		truncated = true
	}
	return &ReadResult{
		Content: content, Segments: segments, Seq: seq, Truncated: truncated, Untrusted: true,
	}, nil
}

func trimPartialLeadingRune[T []byte | string](content T) T {
	for len(content) > 0 && !validUTF8LeadingByte(content[0]) {
		content = content[1:]
	}
	return content
}

func validUTF8LeadingByte(value byte) bool {
	return value < utf8.RuneSelf || value >= 0xC2 && value <= 0xF4
}

func boundedTail(content string, maxBytes int) string {
	return strings.Clone(trimPartialLeadingRune(content[len(content)-maxBytes:]))
}

func (s *session) lineSnapshot(ctx context.Context) (string, uint64, error) {
	s.mu.RLock()
	mode, cols, rows := s.info.Mode, s.cols, s.rows
	s.mu.RUnlock()
	if mode != ModePTY {
		segments, seq, _ := s.ring.SnapshotSegments()
		return RenderOutputSegments(segments), seq, nil
	}
	data, seq := s.ring.Snapshot()
	content, err := terminalvt.RenderLines(ctx, data, int(cols), int(rows))
	if err != nil {
		return "", 0, fmt.Errorf("terminal: read rendered lines: %w", err)
	}
	return content, seq, nil
}

func (s *session) readLines(ctx context.Context, options ReadOptions) (*ReadResult, error) {
	content, seq, err := s.lineSnapshot(ctx)
	if err != nil {
		return nil, err
	}
	// Filtering precedes slicing because a control sequence or secret may span lines.
	content = modelFacingText(content)
	selected := outputLineRange(content, options.FromLine, options.ToLine)
	if options.Grep != "" {
		selected, err = grepOutput(selected, options.Grep)
		if err != nil {
			return nil, err
		}
	}
	truncated := options.MaxBytes > 0 && len(selected) > options.MaxBytes
	if truncated {
		selected = boundedTail(selected, options.MaxBytes)
	} else if options.Grep == "" && len(selected) < len(content) {
		// A short result must not pin the whole scrollback.
		selected = strings.Clone(selected)
	}
	return &ReadResult{Content: selected, Seq: seq, Truncated: truncated, Untrusted: true}, nil
}

// A nonpositive end includes the final (possibly empty) line in this half-open range.
func outputLineRange(text string, from, to int) string {
	from = max(0, from)
	if to > 0 && from >= to {
		return ""
	}
	for range from {
		_, rest, ok := strings.Cut(text, "\n")
		if !ok {
			return ""
		}
		text = rest
	}
	if to <= 0 {
		return text
	}
	offset := 0
	for range to - from {
		newline := strings.IndexByte(text[offset:], '\n')
		if newline < 0 {
			return text
		}
		offset += newline + 1
	}
	return text[:offset-1]
}

func (s *session) runtimeRecovered(previous, current Actor) bool {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	s.mu.Lock()
	bound := s.info.BoundRun
	if bound == nil || bound.SessionID != previous.SessionID || bound.RunID != previous.RunID ||
		bound.Generation != previous.Generation || current.Generation <= previous.Generation {
		s.mu.Unlock()
		return false
	}
	s.info.BoundRun = &PromptRunRef{
		SessionID: current.SessionID, RunID: current.RunID, Generation: current.Generation,
	}
	s.mu.Unlock()
	return true
}

// bindRun ties the terminal to the run that uses it. The run that opened the terminal ends with its
// turn, but the same session can use the terminal again in a later turn. The idle rule must also
// wait for that turn.
func (s *session) bindRun(actor Actor) {
	if !validRunActor(actor) || actor.SessionID != s.origin.SessionID {
		return
	}
	run := actorRun(actor)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.exit == nil && s.info.BoundRun == nil && run != s.endedRun {
		s.info.BoundRun = &run
	}
}

func actorRun(actor Actor) PromptRunRef {
	return PromptRunRef{SessionID: actor.SessionID, RunID: actor.RunID, Generation: actor.Generation}
}

func (s *session) runEnded(actor Actor) bool {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	run := actorRun(actor)
	s.mu.Lock()
	if run.SessionID == s.origin.SessionID {
		s.endedRun = run
	}
	if bound := s.info.BoundRun; bound == nil || *bound != run {
		s.mu.Unlock()
		return false
	}
	s.info.BoundRun = nil
	s.runEndedAt = s.manager.now()
	s.mu.Unlock()
	s.supersedeInputRequests(s.ctx, actor)
	return true
}

// releaseRun ends the bound run of a session that ended. A run whose provider failed never reports
// its own end.
func (s *session) releaseRun() {
	info := s.Info()
	if bound := info.BoundRun; bound != nil {
		s.runEnded(Actor{
			Kind: ActorKindAgent, ID: "runtime", ProfileID: info.ProfileID,
			SessionID: bound.SessionID, RunID: bound.RunID, Generation: bound.Generation,
		})
	}
}

func (s *session) Signal(ctx context.Context, actor Actor, signal Signal) error {
	if err := requestContextError(ctx, "signal"); err != nil {
		return err
	}
	if err := s.authorizeProfile(actor); err != nil {
		return err
	}
	if err := s.runningGate(); err != nil {
		return err
	}
	if err := s.proc.Kill(terminalSignal(signal)); err != nil {
		return fmt.Errorf("terminal: signal %q: %w", s.Info().ID, err)
	}
	return nil
}

func (s *session) authorizeClose(actor Actor) error {
	return s.authorizeProfile(actor)
}

func (s *session) authorizeProfile(actor Actor) error {
	info := s.Info()
	remoteMismatch := (actor.Kind == ActorKindRemoteAgent || s.origin.Kind == ActorKindRemoteAgent) &&
		actor.IsAgent() && !sameActor(s.origin, actor)
	if actor.ProfileID != info.ProfileID || remoteMismatch {
		return &Error{Code: ErrorCodeNotFound, Message: errorMessageNotFound, Err: ErrNotFound}
	}
	if actor.Kind == ActorKindAgent && info.BoundRun != nil && actor.SessionID == info.BoundRun.SessionID &&
		actor.RunID == info.BoundRun.RunID && actor.Generation != info.BoundRun.Generation {
		return &Error{
			Code:    ErrorCodeGenerationFenced,
			Message: errorMessageGenerationFenced,
			Err:     ErrGenerationFenced,
		}
	}
	return nil
}

func (s *session) StartRecording(ctx context.Context, actor Actor) (RecordingRef, error) {
	if err := requestContextError(ctx, "start recording"); err != nil {
		return RecordingRef{}, err
	}
	if err := s.authorizeProfile(actor); err != nil {
		return RecordingRef{}, err
	}
	return s.startRecording(ctx, actor)
}

func (s *session) StopRecording(ctx context.Context, actor Actor) (RecordingRef, error) {
	if err := requestContextError(ctx, "stop recording"); err != nil {
		return RecordingRef{}, err
	}
	if err := s.authorizeProfile(actor); err != nil {
		return RecordingRef{}, err
	}
	return s.stopRecording(ctx, actor, "manual")
}

func isRecordingNotActive(err error) bool {
	terminalErr, ok := errors.AsType[*Error](err)
	return ok && terminalErr.Code == "recording_not_active"
}

func (s *session) runningGate() error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.exit == nil && !s.reaping {
		return nil
	}
	if s.reaping {
		return &Error{Code: ErrorCodeExpired, Message: errorMessageExpired, Err: ErrExpired}
	}
	return &Error{Code: ErrorCodeExited, Message: errorMessageExited, Err: ErrExited}
}

func (s *session) touch() {
	s.mu.Lock()
	s.lastActivity = s.manager.now()
	s.mu.Unlock()
}

func (s *session) exited() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.exit != nil
}

func (s *session) detachedSince() (bool, time.Time) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.subscribers) == 0, s.lastActivity
}

func (s *session) claimDetachedReap(now time.Time, ttl time.Duration) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.exit != nil || s.reaping || len(s.subscribers) != 0 || now.Sub(s.lastActivity) < ttl {
		return false
	}
	s.reaping = true
	return true
}

func (s *session) cancelDetachedReap() {
	s.mu.Lock()
	s.reaping = false
	s.mu.Unlock()
}

func (s *session) exitAt() (time.Time, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.exit == nil {
		return time.Time{}, false
	}
	return s.exit.At, true
}

var _ Handle = (*session)(nil)
