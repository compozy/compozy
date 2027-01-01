package terminal

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"time"

	"github.com/compozy/compozy/internal/redact"

	terminalvt "github.com/compozy/compozy/internal/terminal/vt"
	terminalwire "github.com/compozy/compozy/internal/terminal/wire"
)

const outputReadBytes = 32 * 1024

func (s *session) readOutput() {
	reads := make(chan outputRead, 1)
	go readProcessOutput(s.ctx, s.proc.Reader(), reads)
	coalescer := newOutputCoalescer(s.acceptOutput)
	var deadline <-chan time.Time
	var timer *time.Timer
	answersDeviceQueries := s.Info().Mode == ModePTY
	for {
		select {
		case read := <-reads:
			if answersDeviceQueries {
				s.answerHeadlessDeviceQuery(read.data)
			}
			filtered := s.filter.Filter(read.data)
			if read.err != nil {
				final := s.filter.Flush()
				filtered.DisplayBytes = append(filtered.DisplayBytes, final.DisplayBytes...)
				filtered.MarkerFacts = append(filtered.MarkerFacts, final.MarkerFacts...)
			}
			if secrets := s.secrets.Load(); secrets != nil {
				for i := range filtered.MarkerFacts {
					fact := &filtered.MarkerFacts[i]
					fact.Command = secrets.field(fact.Command)
					fact.Cwd = secrets.field(fact.Cwd)
				}
				var held bool
				filtered.DisplayBytes, held = secrets.filter(filtered.DisplayBytes, read.err != nil)
				if held && deadline == nil {
					if timer == nil {
						timer = time.NewTimer(credentialHold)
					} else {
						timer.Reset(credentialHold)
					}
					deadline = timer.C
				} else if !held && deadline != nil {
					timer.Stop()
					deadline = nil
				}
			}
			if len(filtered.MarkerFacts) > 0 {
				s.consumeMarkerFacts(filtered.MarkerFacts)
			}
			if len(read.data) > 0 && len(filtered.DisplayBytes) == 0 {
				s.acceptFilteredOutput()
			}
			coalescer.Push(filtered.DisplayBytes)
			if read.err != nil {
				coalescer.Flush()
				if !errors.Is(read.err, io.EOF) && !errors.Is(read.err, io.ErrClosedPipe) {
					s.manager.logger.Debug("terminal: output reader ended", "terminal_id", s.info.ID, "error", read.err)
				}
				s.markReaderEnded()
				return
			}
		case <-deadline:
			deadline = nil
			data, _ := s.secrets.Load().filter(nil, true)
			coalescer.Push(data)
			coalescer.Flush()
		case <-coalescer.Ready():
			coalescer.Flush()
		}
	}
}

func (s *session) consumeMarkerFacts(facts []MarkerFacts) {
	facts = s.observeActivity(facts)
	if len(facts) == 0 {
		return
	}
	s.markerMu.Lock()
	defer s.markerMu.Unlock()
	if err := s.manager.journal.ConsumeMarkerFacts(s.ctx, s.Info(), facts); err != nil {
		s.audit.SetBlocked(true)
		s.manager.logger.Error(
			"terminal: consume authenticated marker facts",
			"terminal_id", s.info.ID,
			"error", err,
		)
	}
}

type outputRead struct {
	data []byte
	err  error
}

func readProcessOutput(ctx context.Context, reader io.Reader, output chan<- outputRead) {
	buffer := make([]byte, outputReadBytes)
	for {
		if err := ctx.Err(); err != nil {
			output <- outputRead{err: err}
			return
		}
		count, err := reader.Read(buffer)
		read := outputRead{err: err}
		if count > 0 {
			read.data = append([]byte(nil), buffer[:count]...)
		}
		output <- read
		if err != nil {
			return
		}
	}
}

// acceptOutput borrows input: every retaining consumer copies it before the call returns.
func (s *session) acceptOutput(input []byte) {
	if len(input) == 0 {
		return
	}
	s.streamMu.Lock()
	defer s.streamMu.Unlock()
	if !s.reserveOutput(uint64(len(input))) {
		return
	}
	if s.captureOutput {
		s.captureMu.Lock()
		s.appendCaptureLocked(input)
		s.captureMu.Unlock()
	}
	s.appendRecording(input)
	s.manager.observeJournalOutput(s.Info(), input)
	s.mu.Lock()
	s.ring.SetModePreamble(input)
	start, end := s.ring.Append(input)
	s.lastActivity = s.manager.now()
	s.outputAt = s.lastActivity
	s.outputs++
	s.bumpRevisionLocked()
	subscribers := make([]*subscription, 0, len(s.subscribers))
	for _, subscriber := range s.subscribers {
		subscribers = append(subscribers, subscriber)
	}
	s.mu.Unlock()
	s.feedEmulator(input, end)
	// Each subscriber queue clones the payload that it retains.
	frame := Frame{Op: terminalwire.ServerOpOutput, Seq: start, Payload: input}
	for _, subscriber := range subscribers {
		subscriber.deliver(frame, end)
	}
}

// feedEmulator writes complete runes to the screen of a PTY. The emulator copies its input.
func (s *session) feedEmulator(input []byte, end uint64) {
	if s.vt == nil {
		return
	}
	if len(s.vtCarry) > 0 {
		input = slices.Concat(s.vtCarry, input)
	}
	complete, carry := splitCompleteUTF8(input)
	s.vtCarry = append(s.vtCarry[:0], carry...)
	completeEnd := end - uint64(len(carry))
	if _, err := s.vt.WriteAt(complete, completeEnd); err != nil && !errors.Is(err, terminalvt.ErrClosed) {
		s.manager.logger.Warn("terminal: feed emulator", "terminal_id", s.info.ID, "error", err)
	}
}

func (s *session) acceptRedactedInput(characters int) {
	s.streamMu.Lock()
	defer s.streamMu.Unlock()
	if !s.reserveOutput(1) {
		return
	}
	marker := RedactedInputMarker(characters)
	rendered := []byte(RenderOutputSegment(marker))
	s.appendRecordingMarker(marker)
	s.mu.Lock()
	start, end := s.ring.AppendRedactedInput(marker.Characters)
	s.lastActivity = s.manager.now()
	s.bumpRevisionLocked()
	subscribers := make([]*subscription, 0, len(s.subscribers))
	for _, subscriber := range s.subscribers {
		subscribers = append(subscribers, subscriber)
	}
	s.mu.Unlock()
	if s.vt != nil {
		if _, err := s.vt.WriteAt(rendered, end); err != nil && !errors.Is(err, terminalvt.ErrClosed) {
			s.manager.logger.Warn("terminal: feed redacted marker to emulator", "terminal_id", s.info.ID, "error", err)
		}
	}
	payload, err := json.Marshal(redactedInputFramePayload{
		Seq: terminalSequenceString(start), Characters: marker.Characters,
	})
	if err != nil {
		s.manager.logger.Error("terminal: encode redacted input frame", "terminal_id", s.info.ID, "error", err)
		return
	}
	frame := Frame{Op: terminalwire.ServerOpRedactedInput, Seq: start, Payload: payload}
	for _, subscriber := range subscribers {
		subscriber.deliver(frame, end)
	}
}

func (s *session) acceptFilteredOutput() {
	s.manager.observeJournalOutput(s.Info(), nil)
	s.mu.Lock()
	s.lastActivity = s.manager.now()
	s.outputAt = s.lastActivity
	s.bumpRevisionLocked()
	s.mu.Unlock()
}

func (s *session) programTitleChanged(title string) {
	title = redact.String(title)
	if secrets := s.secrets.Load(); secrets != nil {
		title = secrets.field(title)
	}
	if title == "" {
		return
	}
	// Lock order: eventMu, then mu. See publishForeground.
	s.eventMu.Lock()
	defer s.eventMu.Unlock()
	s.mu.Lock()
	if s.titlePinned || s.info.Title == title {
		s.mu.Unlock()
		return
	}
	s.info.Title = title
	info := s.infoSnapshotLocked()
	subscribers := make([]*subscription, 0, len(s.subscribers))
	for _, subscriber := range s.subscribers {
		subscribers = append(subscribers, subscriber)
	}
	s.mu.Unlock()
	payload, err := json.Marshal(map[string]string{"title": title})
	if err != nil {
		s.manager.logger.Warn("terminal: encode title frame", "terminal_id", info.ID, "error", err)
		return
	}
	for _, subscriber := range subscribers {
		subscriber.deliver(Frame{Op: terminalwire.ServerOpTitle, Payload: payload}, 0)
	}
	s.manager.events.Notify(s.ctx, Event{
		Kind: EventKindTitleChanged, WorkspaceID: info.WS, ProfileID: info.ProfileID,
		ProfileName: s.profileName,
		TerminalID:  info.ID, Actor: Actor{Kind: ActorKindSystem, ID: "terminal-program", ProfileID: info.ProfileID},
		Info: &info, Detail: &EventDetail{Title: title}, At: s.manager.now(),
	})
}
