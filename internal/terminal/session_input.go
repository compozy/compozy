package terminal

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"
	"unicode/utf8"

	terminalpty "github.com/compozy/compozy/internal/terminal/pty"
)

type PartialWriteError struct {
	Delivered int
	Err       error
}

func (e *PartialWriteError) Error() string {
	return fmt.Sprintf("terminal input stopped after %d bytes: %v", e.Delivered, e.Err)
}

func (e *PartialWriteError) Unwrap() error { return e.Err }

func (s *session) Write(ctx context.Context, actor Actor, input []byte) error {
	_, err := s.deliverInput(ctx, actor, inputSubmission{content: input})
	return err
}

type inputSubmission struct {
	content []byte
	// redact demands a terminal without echo.
	redact bool
	// characters is the length that the journal states for a hidden answer.
	characters *int
	newline    bool
	// admit runs right before the write, while no other submission can reach the process. An error
	// stops the delivery without a byte.
	admit func() error
}

type inputDeliveryState struct {
	BytesDelivered      int
	CharactersDelivered int
	Complete            bool
	Content             []byte
}

type inputVisibilityProc interface {
	InputVisible() (bool, error)
	InputEchoEnabled() (bool, error)
	WriteRedacted([]byte) (terminalpty.RedactedWriteResult, error)
}

func requireInputVisibilityProc(proc Proc) (inputVisibilityProc, error) {
	visibilityProc, ok := proc.(inputVisibilityProc)
	if !ok {
		return nil, fmt.Errorf("terminal input requires an echo-aware PTY: %w", ErrInteractive)
	}
	return visibilityProc, nil
}

func (s *session) deliverInput(
	ctx context.Context,
	actor Actor,
	submission inputSubmission,
) (inputDeliveryState, error) {
	if err := requestContextError(ctx, "write"); err != nil {
		return inputDeliveryState{}, err
	}
	if err := s.authorizeProfile(actor); err != nil {
		return inputDeliveryState{}, err
	}
	_, releaseMove, err := s.manager.guardSessionWrite(ctx, s.origin.SessionID)
	if err != nil {
		return inputDeliveryState{}, err
	}
	defer releaseMove()
	if s.Info().Mode != ModePTY {
		return inputDeliveryState{}, &Error{
			Code: ErrorCodeNotInteractive, Message: errorMessageNotInteractive, Err: ErrNotInteractive,
		}
	}
	if err := s.runningGate(); err != nil {
		return inputDeliveryState{}, err
	}
	s.bindRun(actor)
	// A submission stays intact across filtering, audit reservation, PTY delivery,
	// and journal commit. Separate actors may submit concurrently; arrival order
	// decides which complete submission reaches the process first.
	s.inputMu.Lock()
	defer s.inputMu.Unlock()
	filtered := s.filter.FilterInput(submission.content)
	contentBytes := len(filtered)
	if submission.newline &&
		(len(filtered) == 0 || (filtered[len(filtered)-1] != '\n' && filtered[len(filtered)-1] != '\r')) {
		filtered = append(filtered, '\n')
	}
	info := s.Info()
	writer, redacted, err := s.inputWriter(submission.redact)
	if err != nil {
		return inputDeliveryState{}, err
	}
	if submission.admit != nil {
		if err := submission.admit(); err != nil {
			return inputDeliveryState{}, err
		}
	}
	auditInput := JournalInput{Content: filtered}
	if redacted {
		characters := utf8.RuneCount(filtered)
		if submission.characters != nil {
			characters = max(*submission.characters, 0)
		}
		auditInput = JournalInput{Redacted: true, Characters: characters}
	}
	reservation, err := s.reserveInputDelivery(info, auditInput)
	if err != nil {
		return inputDeliveryState{}, err
	}
	before, err := s.beginActivityWrite()
	if err != nil {
		reservation.Release()
		return inputDeliveryState{}, err
	}
	s.manager.recordOperatorInput(actor.Kind, len(filtered))
	deliveryErr := writeAllInput(filtered, writer)
	s.noteOperatorInput(actor.Kind, len(filtered), deliveryErr)
	state, err := s.commitInputDelivery(actor, filtered, contentBytes, auditInput, reservation, deliveryErr)
	var delivered []byte
	if !redacted {
		delivered = filtered[:state.BytesDelivered]
	}
	s.endActivityWrite(before, delivered)
	if err != nil {
		return state, err
	}
	return state, deliveryErr
}

// Publish typing before the PTY can block. Concurrent terminals can publish out of order.
func (m *Service) recordOperatorInput(kind ActorKind, n int) {
	if kind != ActorKindHuman || n == 0 {
		return
	}
	at := m.now().UnixNano()
	for prev := m.lastOperatorInput.Load(); at > prev; prev = m.lastOperatorInput.Load() {
		if m.lastOperatorInput.CompareAndSwap(prev, at) {
			return
		}
	}
}

// LastOperatorInputAt includes writes in progress across all terminals.
func (m *Service) LastOperatorInputAt() time.Time {
	if at := m.lastOperatorInput.Load(); at != 0 {
		return time.Unix(0, at).UTC()
	}
	return time.Time{}
}

func (s *session) noteOperatorInput(kind ActorKind, n int, err error) {
	if kind != ActorKindHuman || err != nil || n == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.info.LastOperatorInputAt = s.manager.now()
}

func (s *session) reserveInputDelivery(info Info, input JournalInput) (JournalInputReservation, error) {
	s.markerMu.Lock()
	defer s.markerMu.Unlock()
	if s.audit.Blocked() {
		return nil, &Error{
			Code:    ErrorCodeJournalUnavailable,
			Message: "terminal input is blocked while journal delivery is unavailable",
			Err:     ErrJournalUnavailable,
		}
	}
	reservation, admitted := s.manager.reserveJournalInput(info, input)
	if !admitted {
		return nil, &Error{
			Code:    ErrorCodeJournalUnavailable,
			Message: "terminal input is blocked while the journal lane is full",
			Err:     ErrJournalUnavailable,
		}
	}
	return reservation, nil
}

func (s *session) commitInputDelivery(
	actor Actor,
	filtered []byte,
	contentBytes int,
	auditInput JournalInput,
	reservation JournalInputReservation,
	deliveryErr error,
) (inputDeliveryState, error) {
	delivered := len(filtered)
	if deliveryErr != nil {
		partial, ok := errors.AsType[*PartialWriteError](deliveryErr)
		if !ok || partial.Delivered <= 0 {
			reservation.Release()
			return inputDeliveryState{}, deliveryErr
		}
		delivered = min(partial.Delivered, len(filtered))
	}
	deliveredInput := auditInput
	characters := 0
	if auditInput.Redacted {
		characters = deliveredRedactedCharacters(filtered, delivered, auditInput.Characters)
		deliveredInput.Characters = characters
	} else {
		deliveredInput.Content = append([]byte(nil), filtered[:delivered]...)
	}
	reservation.Commit(actor, deliveredInput)
	if auditInput.Redacted {
		s.acceptRedactedInput(characters)
	}
	state := inputDeliveryState{
		BytesDelivered: delivered, CharactersDelivered: characters, Complete: deliveryErr == nil,
		Content: append([]byte(nil), filtered[:min(delivered, contentBytes)]...),
	}
	return state, nil
}

func deliveredRedactedCharacters(input []byte, delivered, fullCharacters int) int {
	if delivered >= len(input) {
		return max(fullCharacters, 0)
	}
	prefix := input[:max(min(delivered, len(input)), 0)]
	return min(utf8.RuneCount(trimPartialTrailingRune(prefix)), max(fullCharacters, 0))
}

func writeAllInput(input []byte, write func([]byte) (int, error)) error {
	delivered := 0
	for delivered < len(input) {
		written, err := write(input[delivered:])
		delivered += written
		if err != nil {
			return &PartialWriteError{Delivered: delivered, Err: fmt.Errorf("terminal: write input: %w", err)}
		}
		if written == 0 {
			return &PartialWriteError{Delivered: delivered, Err: io.ErrNoProgress}
		}
	}
	return nil
}

func (s *session) inputWriter(
	clientRedact bool,
) (func([]byte) (int, error), bool, error) {
	visibilityProc, ok := s.proc.(inputVisibilityProc)
	if clientRedact {
		var err error
		visibilityProc, err = requireInputVisibilityProc(s.proc)
		if err != nil {
			return nil, false, err
		}
		echoEnabled, err := visibilityProc.InputEchoEnabled()
		if err != nil {
			return nil, false, err
		}
		if echoEnabled {
			return nil, false, inputRequiresHiddenError(nil)
		}
		return redactedInputWriter(visibilityProc), true, nil
	}
	if ok {
		inputVisible, err := visibilityProc.InputVisible()
		if err != nil {
			return nil, false, err
		}
		if !inputVisible {
			return redactedInputWriter(visibilityProc), true, nil
		}
	}
	return s.proc.Write, false, nil
}

func redactedInputWriter(proc inputVisibilityProc) func([]byte) (int, error) {
	return func(input []byte) (int, error) {
		result, err := proc.WriteRedacted(input)
		if errors.Is(err, terminalpty.ErrInputVisible) {
			return result.BytesDelivered, inputRequiresHiddenError(err)
		}
		return result.BytesDelivered, err
	}
}
