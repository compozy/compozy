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
		s.activity.prompt = fact.Kind == "P"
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

func (s *session) beginActivityWrite(input []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.activity.closing || s.exit != nil {
		return newTerminalError(ErrorCodeExited, errorMessageExited, ErrExited)
	}
	s.activity.writing = true
	s.activity.revision++
	// A submitted line can start a builtin before the reader sees its marker.
	// Do not infer an unfinished command from typed text or terminal replies.
	if bytes.ContainsAny(input, "\r\n") {
		s.activity.prompt = false
	}
	return nil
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
		s.activity.revision++
	}
	return result, nil
}

// The caller holds the session, input and recording locks for one consistent snapshot.
func (s *session) activitySnapshotLocked(before uint64, pending bool, processes terminalpty.ProcessActivity) Activity {
	activity := s.activity
	result := Activity{
		State: ActivityIdle, Reasons: []ActivityReason{},
		Revision: strconv.FormatInt(s.info.CreatedAt.UnixNano(), 36) + "." + strconv.FormatUint(activity.revision, 36),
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
	case !activity.prompt || !processes.Verified || activity.writing || activity.closing ||
		before != activity.revision || s.reaping || s.exit != nil:
		result.State = ActivityUnknown
		result.Reasons = append(result.Reasons, ReasonUnverified)
	}
	return result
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
	defer func() {
		target.mu.Lock()
		target.activity.closing = false
		target.mu.Unlock()
	}()
	return target.close(ctx, signal, "operator_close", actor)
}
