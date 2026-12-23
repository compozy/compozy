package terminal

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	terminalpty "github.com/compozy/compozy/internal/terminal/pty"
)

const (
	hiddenPromptQuiet   = 500 * time.Millisecond
	hiddenPromptSamples = 2
	// hiddenPromptPatience is how long a hidden prompt waits for a busy emulator. The operator must
	// see the request even when the daemon cannot read its text.
	hiddenPromptPatience  = 6
	visiblePromptQuiet    = 1500 * time.Millisecond
	boundPromptQuiet      = 30 * time.Second
	cursorLineReadTimeout = 250 * time.Millisecond
	maxPromptExcerptRunes = 200
	// etxInput is Ctrl-C. In canonical mode the terminal turns it into an interrupt.
	etxInput = 0x03
)

// errPromptNotAdmitted reports that a prompt has an open request, or that the program printed
// nothing since the last answer.
var errPromptNotAdmitted = errors.New("terminal: detected prompt is not admitted")

// errPromptEnded reports that the program behind a request no longer waits for its answer.
var errPromptEnded = errors.New("terminal: the prompt ended before its answer")

// visiblePrompt matches the end of the cursor line. Trailing punctuation belongs to the prompts
// themselves, for example "(yes/no/[fingerprint])?" and "Press any key to continue . . .".
var visiblePrompt = regexp.MustCompile(`(?i)(?:` +
	`(?:\[y/n\]|\(y/n\)|\[yes/no\]|\(yes/no\)|\(yes/no/\[fingerprint\]\))[ ?:]*` +
	`|\b(?:password|passphrase|username)\b.*:` +
	`|\bpress (?:enter|return|any key) to continue[ .…]*` +
	`)$`)

// inputWatch belongs to the watcher goroutine.
type inputWatch struct {
	request       *pendingInput
	hiddenSamples int
	lineKnown     bool
	lineOutputs   uint64
	line          string
	lineMatches   bool
}

// promptFacts is one locked read of the state that decides whether a program waits.
type promptFacts struct {
	outputs uint64
	floor   uint64
	quiet   time.Duration
	bound   bool
}

type detectedPrompt struct {
	excerpt string
	hidden  bool
	outputs uint64
	// group is the foreground process group that asked.
	group int
}

func (s *session) promptFacts() promptFacts {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return promptFacts{
		outputs: s.outputs, floor: s.inputFloor,
		quiet: s.manager.now().Sub(s.outputAt), bound: s.info.BoundRun != nil,
	}
}

// detectInput asks the operator when a program of an agent terminal waits for input that no
// agent asked for. It retracts the request when the program stops waiting.
func (s *session) detectInput(ctx context.Context, state terminalpty.TerminalState) {
	if s.origin.Kind != ActorKindAgent || !state.LineModeKnown {
		return
	}
	watch := &s.watch.input
	facts := s.promptFacts()
	if watch.request != nil {
		if !s.manager.inputs.open(watch.request) {
			// An answer, a rejection or an agent request ended it.
			watch.request, watch.hiddenSamples = nil, 0
			return
		}
		if !s.promptRemains(ctx, state, facts) {
			s.manager.inputs.supersede(watch.request, s.watchActor())
			watch.request, watch.hiddenSamples = nil, 0
		}
		return
	}
	if !s.programReads(state) || facts.outputs < facts.floor {
		watch.hiddenSamples = 0
		return
	}
	if state.Echo {
		watch.hiddenSamples = 0
		s.detectVisiblePrompt(ctx, state, facts)
		return
	}
	if facts.quiet < hiddenPromptQuiet {
		watch.hiddenSamples = 0
		return
	}
	watch.hiddenSamples = min(watch.hiddenSamples+1, hiddenPromptPatience)
	if watch.hiddenSamples < hiddenPromptSamples ||
		!s.readPromptLine(ctx, facts) && watch.hiddenSamples < hiddenPromptPatience {
		return
	}
	s.raiseDetectedInput(ctx, detectedPrompt{
		excerpt: watch.line, hidden: true, outputs: facts.outputs, group: state.ForegroundGroup,
	})
}

// programReads reports whether a program, and not the line editor of the shell, reads whole lines.
func (s *session) programReads(state terminalpty.TerminalState) bool {
	return state.Canonical && (s.runsCommand || state.Foreground)
}

func (s *session) detectVisiblePrompt(ctx context.Context, state terminalpty.TerminalState, facts promptFacts) {
	required := visiblePromptQuiet
	if facts.bound {
		// The agent can still answer its own command during the run.
		required = boundPromptQuiet
	}
	if facts.quiet < required || !s.readPromptLine(ctx, facts) || !s.watch.input.lineMatches {
		return
	}
	s.raiseDetectedInput(ctx, detectedPrompt{
		excerpt: s.watch.input.line, outputs: facts.outputs, group: state.ForegroundGroup,
	})
}

// promptRemains reports whether the program that asked still waits for the same kind of input.
func (s *session) promptRemains(ctx context.Context, state terminalpty.TerminalState, facts promptFacts) bool {
	watch := &s.watch.input
	if !s.stillAsks(watch.request, state) {
		return false
	}
	return watch.request.projection.Redacted || !s.readPromptLine(ctx, facts) || watch.lineMatches
}

// stillAsks reports whether the program behind a detected request still reads the same kind of line.
func (s *session) stillAsks(pending *pendingInput, state terminalpty.TerminalState) bool {
	return s.programReads(state) && pending.group == state.ForegroundGroup &&
		pending.projection.Redacted != state.Echo
}

// admitAnswer is the last check before the bytes of an answer. The program can end between two
// ticks of the watcher, and the answer would then reach the shell as a command. The caller holds
// inputMu. Lock order: session.inputMu, then inputs.mu.
func (s *session) admitAnswer(pending *pendingInput) error {
	if pending.projection.Source != InputSourceDetected {
		return nil
	}
	if s.manager.inputs.withdrawn(pending) {
		return errPromptEnded
	}
	reader, ok := s.proc.(terminalStateReader)
	if !ok {
		return errPromptEnded
	}
	state, err := reader.TerminalState()
	if err != nil {
		return fmt.Errorf("terminal: read the prompt before the answer: %w", err)
	}
	if !s.stillAsks(pending, state) {
		return errPromptEnded
	}
	return nil
}

// returnRequest ends a delivery that sent no byte. The request opens again, except when its prompt
// is gone.
func (s *session) returnRequest(pending *pendingInput, cause error) error {
	ended := errors.Is(cause, errPromptEnded)
	if ended {
		s.manager.inputs.supersede(pending, s.watchActor())
	}
	s.manager.inputs.release(pending)
	if !ended {
		return cause
	}
	if _, err := s.manager.inputs.inspect(s, pending.projection.ID); err != nil {
		return err
	}
	return cause
}

// readPromptLine refreshes the cursor line. It reads the emulator again only after new output, so
// a quiet server costs nothing. It returns false when the emulator has no current screen.
func (s *session) readPromptLine(ctx context.Context, facts promptFacts) bool {
	watch := &s.watch.input
	if watch.lineKnown && watch.lineOutputs == facts.outputs {
		return true
	}
	readCtx, cancel := context.WithTimeout(ctx, cursorLineReadTimeout)
	defer cancel()
	snapshot, err := s.vt.CursorLine(readCtx)
	if err != nil || snapshot.Busy || snapshot.Ended {
		watch.lineKnown, watch.line, watch.lineMatches = false, "", false
		return false
	}
	line := strings.TrimSpace(snapshot.Content)
	watch.line, watch.lineMatches = promptExcerpt(line), visiblePrompt.MatchString(line)
	// The emulator applies output asynchronously. Keep the line only after the output settled.
	watch.lineKnown, watch.lineOutputs = facts.quiet >= hiddenPromptQuiet, facts.outputs
	return true
}

// promptExcerpt keeps the end of the line, because the question is there.
func promptExcerpt(line string) string {
	runes := []rune(strings.TrimSpace(modelFacingText(line)))
	if len(runes) > maxPromptExcerptRunes {
		runes = runes[len(runes)-maxPromptExcerptRunes:]
	}
	return string(runes)
}

func (s *session) watchActor() Actor {
	actor := Actor{Kind: ActorKindSystem, ID: activityWatchActorID, ProfileID: s.info.ProfileID}
	if owner := s.Info().Owner; owner != nil {
		actor.SessionID = owner.SessionID
	}
	return actor
}

// raiseDetectedInput has no waiting caller. The result channel of the request has a buffer, so
// its resolution never blocks and no goroutine stays behind.
func (s *session) raiseDetectedInput(ctx context.Context, prompt detectedPrompt) {
	actor := s.watchActor()
	pending, err := s.manager.inputs.createDetected(s, prompt, actor, func() (InputRequestID, error) {
		return newInputRequestID(s.manager.entropy)
	})
	if err != nil {
		if !errors.Is(err, errPromptNotAdmitted) && !errors.Is(err, ErrExited) {
			s.manager.logger.Debug("terminal: detected input request", "terminal_id", s.info.ID, "error", err)
		}
		return
	}
	s.watch.input.request = pending
	s.wakeWaiters()
	eventCtx, cancel := context.WithTimeout(ctx, inputEventDeliveryTimeout)
	defer cancel()
	s.manager.events.Notify(eventCtx, Event{
		Kind: EventKindInputRequested, WorkspaceID: pending.projection.WorkspaceID,
		ProfileID: pending.projection.ProfileID, ProfileName: s.profileName,
		TerminalID: pending.projection.TerminalID, Actor: actor,
		Detail: &EventDetail{RequestID: pending.projection.ID, Redacted: prompt.hidden}, At: s.manager.now(),
	})
}

func (s *session) wakeWaiters() {
	s.mu.Lock()
	s.bumpRevisionLocked()
	s.mu.Unlock()
}

// admitDetectedInput compares the prompt with the output counter under the registry lock. An
// answer that landed after the sample raised the floor, so its prompt cannot open a request.
// Lock order: inputs.mu, then session.mu.
func (s *session) admitDetectedInput(outputs uint64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.exit != nil {
		return newTerminalError(ErrorCodeExited, errorMessageExited, ErrExited)
	}
	if s.outputs != outputs || s.outputs < s.inputFloor {
		return errPromptNotAdmitted
	}
	s.activity.closingRevision = ""
	s.activity.revision++
	return nil
}

// requireNewOutput stops detection until the program prints again. Call it before the delivery of
// an answer, so a quick second prompt counts as new output.
func (s *session) requireNewOutput() {
	s.mu.Lock()
	s.inputFloor = s.outputs + 1
	s.mu.Unlock()
}

// allowPresentPrompt undoes requireNewOutput when no byte of the answer reached the program.
func (s *session) allowPresentPrompt() {
	s.mu.Lock()
	s.inputFloor = 0
	s.mu.Unlock()
}

// createDetected opens at most one request, and only while the terminal has no other request.
func (r *inputRegistry) createDetected(
	session *session,
	prompt detectedPrompt,
	requester Actor,
	generateID func() (InputRequestID, error),
) (*pendingInput, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	info := session.Info()
	scopeCount := 0
	for _, candidate := range r.pending {
		if candidate.session == session {
			return nil, errPromptNotAdmitted
		}
		if candidate.projection.ProfileID == info.ProfileID && candidate.projection.WorkspaceID == info.WS {
			scopeCount++
		}
	}
	if scopeCount >= maxInputRequestsPerScope {
		return nil, scopeInputLimitError(scopeCount)
	}
	id, err := generateID()
	if err != nil {
		return nil, err
	}
	pending := newPendingInput(
		session, info, id, InputRequest{PromptExcerpt: prompt.excerpt}, prompt.hidden, requester, InputSourceDetected,
	)
	pending.group = prompt.group
	if err := session.admitDetectedInput(prompt.outputs); err != nil {
		return nil, err
	}
	r.pending[id] = pending
	return pending, nil
}

// open reports whether the request still waits for an answer.
func (r *inputRegistry) open(pending *pendingInput) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.pending[pending.projection.ID] == pending
}

// withdrawn reports whether the request ended while its answer waited for delivery.
func (r *inputRegistry) withdrawn(pending *pendingInput) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return pending.terminalResolution != nil
}

// hasPending reports whether the terminal waits for an answer to any request.
func (r *inputRegistry) hasPending(session *session) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, pending := range r.pending {
		if pending.session == session {
			return true
		}
	}
	return false
}

func (r *inputRegistry) detectedLocked(session *session) *pendingInput {
	for _, pending := range r.pending {
		if pending.session == session && pending.projection.Source == InputSourceDetected {
			return pending
		}
	}
	return nil
}

// reportedPrompt returns the detected request that an earlier wait already returned for.
func (r *inputRegistry) reportedPrompt(session *session) *pendingInput {
	r.mu.Lock()
	defer r.mu.Unlock()
	if pending := r.detectedLocked(session); pending != nil && pending.reported {
		return pending
	}
	return nil
}

// reportPrompt marks a detected request that this wait did not know. A second wait on the same
// request then blocks, so an agent that waits again does not spin.
func (r *inputRegistry) reportPrompt(session *session, known *pendingInput) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	pending := r.detectedLocked(session)
	if pending == nil || pending == known {
		return false
	}
	pending.reported = true
	return true
}

// supersede ends one request that nobody answered. A delivery in progress keeps the right to
// resolve the request first.
func (r *inputRegistry) supersede(pending *pendingInput, actor Actor) {
	resolution := inputTerminalResolution{outcome: InputResolutionOutcomeSuperseded, actor: actor}
	r.mu.Lock()
	if r.pending[pending.projection.ID] != pending {
		r.mu.Unlock()
		return
	}
	if pending.resolving {
		if pending.terminalResolution == nil {
			pending.terminalResolution = &resolution
		}
		r.mu.Unlock()
		return
	}
	resolved := r.resolveLocked(
		pending, InputOutcome{Outcome: resolution.outcome, Redacted: pending.projection.Redacted}, actor, "",
	)
	r.mu.Unlock()
	r.finishTerminalResolution(resolved, resolution)
}

// interruptPrompt sends Ctrl-C to the program behind a detected request. A failed delivery opens
// the request again.
func (s *session) interruptPrompt(ctx context.Context, actor Actor, pending *pendingInput) error {
	state, err := s.deliverInput(ctx, actor, inputSubmission{
		content: []byte{etxInput}, admit: func() error { return s.admitAnswer(pending) },
	})
	if err != nil && state.BytesDelivered == 0 {
		s.allowPresentPrompt()
		return s.returnRequest(pending, err)
	}
	return nil
}
