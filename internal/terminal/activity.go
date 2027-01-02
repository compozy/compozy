package terminal

import (
	"bytes"
	"context"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/redact"
	terminalpty "github.com/compozy/compozy/internal/terminal/pty"
)

type ActivityState string
type ActivityReason string

const (
	ActivityIdle    ActivityState = "idle"
	ActivityBusy    ActivityState = "busy"
	ActivityUnknown ActivityState = "unknown"

	ReasonForeground   ActivityReason = "foreground_process"
	ReasonSubprocess   ActivityReason = "subprocess"
	ReasonCommand      ActivityReason = "shell_command"
	ReasonPendingInput ActivityReason = "pending_input"
	ReasonRecording    ActivityReason = "recording"
	ReasonUnverified   ActivityReason = "unverified"
)

type Activity struct {
	State    ActivityState
	Reasons  []ActivityReason
	Revision string
	Cwd      string
	Command  string
}

// Protected by session.mu. Display traffic and cursor movement cannot prove
// that a shell has returned to its prompt.
type shellActivity struct {
	integrated      bool
	command         bool
	commandName     string
	prompt          bool
	prompts         uint64
	awaitingPrompt  bool
	verifyInput     bool
	resizing        int
	cwd             string
	revision        uint64
	writing         bool
	closingRevision string
}

var simpleCommandPath = regexp.MustCompile(`^[-a-zA-Z0-9_./+]+$`)

// Activity is a display projection. Never copy arguments, assignments, shell
// expressions or the underlying command string into a long-lived snapshot.
func activityCommandName(command string) string {
	word := strings.TrimLeft(command, " \t")
	if i := strings.IndexAny(word, " \t"); i >= 0 {
		word = word[:i]
	}
	if !simpleCommandPath.MatchString(word) || strings.HasSuffix(word, "/") {
		return ""
	}
	name := path.Base(word)
	if name == "." || name == ".." || len(name) > 48 || redact.String(name) != name {
		return ""
	}
	return strings.Clone(name)
}

func (s *session) observeActivity(facts []MarkerFacts) []MarkerFacts {
	s.mu.Lock()
	defer s.mu.Unlock()
	journal := facts[:0]
	for _, fact := range facts {
		if fact.Kind != "P" {
			journal = append(journal, fact)
		}
		if !s.activity.integrated {
			continue
		}
		s.activity.revision++
		s.activity.prompt = false
		if fact.Kind == "P" {
			// A primary prompt reconciles a whole command, including continuation
			// lines and interactive input. Startup cannot acknowledge pretyped data.
			s.activity.prompts++
			if s.activity.prompts > 1 {
				s.activity.awaitingPrompt = false
			}
			s.activity.prompt = !s.activity.awaitingPrompt
		}
		s.activity.command = fact.Kind == "S"
		s.activity.commandName = ""
		if s.activity.command {
			s.activity.commandName = activityCommandName(fact.Command)
		}
		if fact.Cwd != "" {
			s.activity.cwd = fact.Cwd
		}
	}
	return journal
}

func (s *session) beginActivityWrite() (uint64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.exit != nil {
		return 0, newTerminalError(ErrorCodeExited, errorMessageExited, ErrExited)
	}
	s.activity.closingRevision = ""
	s.activity.writing = true
	s.activity.revision++
	return s.activity.prompts, nil
}

// A second line might be another command, a continuation, or input to a
// foreground program. Never infer a number of future prompts from the bytes.
func submissionShape(input []byte) (submitted, multiple bool) {
	for len(input) > 0 {
		n := bytes.IndexAny(input, "\x1b\r\n")
		if n < 0 {
			break
		}
		c := input[n]
		input = input[n+1:]
		if c == '\x1b' {
			if rest, ok := bytes.CutPrefix(input, []byte("[200~")); ok {
				if _, tail, closed := bytes.Cut(rest, []byte("\x1b[201~")); closed {
					input = tail
				}
			}
			continue
		}
		if submitted {
			return true, true
		}
		submitted = true
		if c == '\r' && len(input) > 0 && input[0] == '\n' {
			input = input[1:]
		}
	}
	return submitted, false
}

func (s *session) endActivityWrite(before uint64, delivered []byte) {
	submitted, multiple := submissionShape(delivered)
	s.mu.Lock()
	defer s.mu.Unlock()
	a := &s.activity
	a.writing = false
	a.revision++
	if !submitted {
		return
	}
	// The reader can publish a prompt before Write returns. Such a prompt
	// needs the same non-consuming input check as a multiline submission.
	a.verifyInput = a.verifyInput || multiple || !a.prompt || a.prompts != before
	if a.prompts <= max(before, 1) {
		a.awaitingPrompt = true
		a.prompt = false
	}
}

// The caller owns the registry or recording lock until it publishes the mutation.
func (s *session) admitActivityStart() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.exit != nil {
		return newTerminalError(ErrorCodeExited, errorMessageExited, ErrExited)
	}
	s.activity.closingRevision = ""
	s.activity.revision++
	return nil
}

func (m *Service) Activity(ctx context.Context, workspaceID, profileID string, id ID) (Activity, error) {
	if err := requestContextError(ctx, "activity"); err != nil {
		return Activity{}, err
	}
	target, err := m.lookup(terminalKey{workspaceID: workspaceID, profileID: profileID, id: id})
	if err != nil {
		return Activity{}, err
	}
	return target.inspectActivity(ctx, "")
}

type processInspector interface {
	ProcessActivity(context.Context) terminalpty.ProcessActivity
}

type promptInputInspector interface {
	PromptInputDrained(context.Context) bool
}

func (s *session) probeProcesses(ctx context.Context, verifyInput bool) terminalpty.ProcessActivity {
	probe, ok := s.proc.(processInspector)
	if !ok {
		return terminalpty.ProcessActivity{}
	}
	probeCtx, cancel := context.WithTimeout(ctx, s.manager.activityProbeTimeout)
	defer cancel()
	result := probe.ProcessActivity(probeCtx)
	if verifyInput && result.Verified && !result.Foreground && !result.Subprocess {
		input, ok := s.proc.(promptInputInspector)
		result.Verified = ok && input.PromptInputDrained(probeCtx)
	}
	if probeCtx.Err() != nil {
		return terminalpty.ProcessActivity{}
	}
	return result
}

// A nonempty revision requests admission for an idle-only close. Never hold
// locks during a kernel scan. Check the revision again under all mutation gates.
func (s *session) inspectActivity(ctx context.Context, expected string) (Activity, error) {
	s.mu.RLock()
	before := s.activity.revision
	verifyInput := s.activity.prompt && s.activity.verifyInput
	s.mu.RUnlock()
	processes := s.probeProcesses(ctx, verifyInput)

	inputs := s.manager.inputs
	inputs.mu.Lock()
	defer inputs.mu.Unlock()
	s.recordingMu.Lock()
	defer s.recordingMu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return Activity{}, err
	}
	var pending bool
	for _, request := range inputs.pending {
		if request.session == s {
			pending = true
			break
		}
	}
	result := s.activitySnapshotLocked(before, pending, processes)
	if verifyInput && result.State == ActivityIdle {
		s.activity.verifyInput = false
	}
	if expected != "" && s.exit == nil {
		if result.State != ActivityIdle || result.Revision != expected {
			return Activity{}, ErrActivityChanged
		}
		s.activity.closingRevision = expected
	}
	return result, nil
}

// The caller holds the session, input and recording locks for one consistent snapshot.
func (s *session) activitySnapshotLocked(before uint64, pending bool, processes terminalpty.ProcessActivity) Activity {
	activity := s.activity
	result := Activity{
		State: ActivityIdle, Reasons: []ActivityReason{},
		Revision: s.activityRevisionLocked(),
		Cwd:      activity.cwd,
		Command:  activity.commandName,
	}
	if pending {
		result.Reasons = append(result.Reasons, ReasonPendingInput)
	}
	if s.recording != nil || s.failedRecording != nil {
		result.Reasons = append(result.Reasons, ReasonRecording)
	}
	if processes.Foreground {
		result.Reasons = append(result.Reasons, ReasonForeground)
		if name := activityCommandName(processes.ForegroundName); name != "" {
			result.Command = name
		}
	} else if processes.Subprocess {
		result.Reasons = append(result.Reasons, ReasonSubprocess)
	}
	if activity.command || s.info.Mode == ModePipe {
		result.Reasons = append(result.Reasons, ReasonCommand)
	}
	if s.exit != nil {
		result.Command = ""
	}
	switch {
	case len(result.Reasons) > 0:
		result.State = ActivityBusy
	case !activity.prompt || !processes.Verified || activity.writing || activity.closingRevision != "" ||
		activity.resizing > 0 || s.closeReason != "" ||
		before != activity.revision || s.reaping || s.exit != nil:
		result.State = ActivityUnknown
		result.Reasons = append(result.Reasons, ReasonUnverified)
	}
	return result
}

func (s *session) activityRevisionLocked() string {
	return strconv.FormatInt(s.info.CreatedAt.UnixNano(), 36) + "." + strconv.FormatUint(s.activity.revision, 36)
}

type idleCloser interface {
	HangupIfIdle(context.Context, terminalpty.HangupAdmission) (bool, error)
}

// The PTY owns signalMu before entering this callback. Explicit close releases
// session.mu before taking signalMu. No process scan or exit wait holds session.mu.
func (s *session) sendIdleHangup(
	ctx context.Context, request idleClose, revision string, send func() error,
) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.exit != nil || s.reaping || s.closeReason != "" || s.activity.writing || s.activity.resizing > 0 ||
		s.activity.closingRevision != revision || s.activityRevisionLocked() != revision || ctx.Err() != nil ||
		request.unattended && !s.unattendedLocked() {
		return false, nil
	}
	if err := send(); err != nil {
		return false, err
	}
	// The signal belongs to this caller even if the request expires before exit.
	s.closeReason, s.closeActor = request.reason, request.actor
	return true, nil
}

func (s *session) closeAdmittedPrompt(ctx context.Context, request idleClose, revision string) (*Exit, error) {
	if exit := s.Info().Exit; exit != nil {
		return exit, s.awaitRemoval(ctx)
	}
	defer func() {
		s.mu.Lock()
		// A writer can supersede this probe and another caller can acquire a new one.
		if s.activity.closingRevision == revision {
			s.activity.closingRevision = ""
			s.activity.revision++
		}
		s.mu.Unlock()
	}()
	proc, ok := s.proc.(idleCloser)
	if !ok {
		return nil, ErrActivityChanged
	}
	probeCtx, cancel := context.WithTimeout(ctx, s.manager.closeProbeTimeout)
	defer cancel()
	closed, err := proc.HangupIfIdle(probeCtx, func(send func() error) (bool, error) {
		return s.sendIdleHangup(probeCtx, request, revision, send)
	})
	if ctx.Err() != nil {
		return nil, context.Cause(ctx)
	}
	if err != nil {
		return nil, err
	}
	if !closed {
		return nil, ErrActivityChanged
	}
	s.checkpointInterrupt(ctx, request.reason)
	if err := s.awaitRemoval(ctx); err != nil {
		return nil, err
	}
	return s.Info().Exit, nil
}

// CloseIfIdle binds the last activity read to the same session that receives the signal.
func (m *Service) CloseIfIdle(
	ctx context.Context, workspaceID string, id ID, actor Actor, signal Signal, revision string,
) (*Exit, error) {
	if err := requestContextError(ctx, "close"); err != nil {
		return nil, err
	}
	if revision == "" || signal != SignalHUP {
		return nil, ErrActivityChanged
	}
	target, err := m.lookup(terminalKey{workspaceID: workspaceID, profileID: actor.ProfileID, id: id})
	if err != nil {
		return nil, err
	}
	if err := target.Info().CheckRun(actor.TerminalRun); err != nil {
		return nil, err
	}
	if err := target.authorizeClose(actor); err != nil {
		return nil, err
	}
	if _, err := target.inspectActivity(ctx, revision); err != nil {
		return nil, err
	}
	return target.closeAdmittedPrompt(ctx, idleClose{reason: closeReasonOperator, actor: actor}, revision)
}
