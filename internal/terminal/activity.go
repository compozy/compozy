package terminal

import (
	"bytes"
	"context"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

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
	integrated  bool
	command     bool
	commandName string
	prompt      bool
	seenPrompt  bool
	submitted   uint64
	resizing    int
	cwd         string
	revision    uint64
	writing     bool
	closing     bool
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
			// The startup prompt does not consume a line typed before the shell was ready.
			if s.activity.seenPrompt && s.activity.submitted > 0 {
				s.activity.submitted--
			}
			s.activity.seenPrompt = true
			s.activity.prompt = s.activity.submitted == 0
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

func (s *session) beginActivityWrite(input []byte, private bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.activity.closing || s.exit != nil {
		return newTerminalError(ErrorCodeExited, errorMessageExited, ErrExited)
	}
	s.activity.writing = true
	s.activity.revision++
	if lines := submittedLines(input); lines > 0 && !private {
		s.activity.prompt = false
		s.activity.submitted += lines
	}
	return nil
}

// Count command submissions, not wrapped paste contents or cursor and focus reports.
func submittedLines(input []byte) uint64 {
	var lines uint64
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
		lines++
		if c == '\r' && len(input) > 0 && input[0] == '\n' {
			input = input[1:]
		}
	}
	return lines
}

func (s *session) endActivityWrite() {
	s.mu.Lock()
	s.activity.writing = false
	s.mu.Unlock()
}

// The caller owns the registry or recording lock until it publishes the mutation.
func (s *session) admitActivityStart() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.activity.closing || s.exit != nil {
		return newTerminalError(ErrorCodeExited, errorMessageExited, ErrExited)
	}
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

func (s *session) probeProcesses(ctx context.Context) terminalpty.ProcessActivity {
	probe, ok := s.proc.(processInspector)
	if !ok {
		return terminalpty.ProcessActivity{}
	}
	probeCtx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	result := probe.ProcessActivity(probeCtx)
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
	s.mu.RUnlock()
	processes := s.probeProcesses(ctx)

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
	if expected != "" && s.exit == nil {
		if result.State != ActivityIdle || result.Revision != expected {
			return Activity{}, ErrActivityChanged
		}
		s.activity.closing = true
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
	case !activity.prompt || !processes.Verified || activity.writing || activity.closing || activity.resizing > 0 ||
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
	HangupIfIdle(context.Context, func() bool) (bool, error)
}

// Keep the admission fence across the final PTY probe and hangup without holding global locks.
func (s *session) closeAdmittedPrompt(ctx context.Context, actor Actor, revision string) (*Exit, error) {
	if exit := s.Info().Exit; exit != nil {
		return exit, s.awaitRemoval(ctx)
	}
	var admitted bool
	defer func() {
		s.mu.Lock()
		s.activity.closing = false
		s.activity.revision++
		if s.exit == nil && admitted {
			s.closeActor = Actor{}
			s.closeReason = ""
		}
		s.mu.Unlock()
	}()
	proc, ok := s.proc.(idleCloser)
	if !ok {
		return nil, ErrActivityChanged
	}
	probeCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	closed, err := proc.HangupIfIdle(probeCtx, func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.exit != nil || s.reaping || s.closeReason != "" || !s.activity.closing ||
			s.activityRevisionLocked() != revision || probeCtx.Err() != nil {
			return false
		}
		s.closeReason, s.closeActor = "operator_close", actor
		admitted = true
		return true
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
	s.checkpointInterrupt(ctx, "operator_close")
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
	if err := target.authorizeClose(actor); err != nil {
		return nil, err
	}
	if _, err := target.inspectActivity(ctx, revision); err != nil {
		return nil, err
	}
	return target.closeAdmittedPrompt(ctx, actor, revision)
}
