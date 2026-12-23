package terminal

import (
	"context"
	"time"

	terminalpty "github.com/compozy/compozy/internal/terminal/pty"
)

const (
	activityWatchPeriod  = 500 * time.Millisecond
	activityWatchActorID = "terminal-watch"
)

// terminalStateReader is the cheap read that the watcher repeats. A platform without it gets no
// foreground program and no detected input.
type terminalStateReader interface {
	TerminalState() (terminalpty.TerminalState, error)
}

// activityWatch is what the watcher remembers about one terminal. Only the watcher goroutine
// reads or writes it, so it needs no lock.
type activityWatch struct {
	foreground bool
	group      int
	settled    bool
	command    string
	input      inputWatch
}

// watcher owns the only loop that reads live terminals. Observers of its events run on this
// goroutine with the loop context, so shutdown also cancels a delivery.
func (m *Service) watcher(ctx context.Context, done chan<- struct{}, period time.Duration) {
	defer close(done)
	ticker := time.NewTicker(period)
	defer ticker.Stop()
	var items []*session
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			items = m.watchTerminals(ctx, items)
		}
	}
}

// watchTerminals reads each live PTY once. It reuses the given slice and returns it empty.
func (m *Service) watchTerminals(ctx context.Context, items []*session) []*session {
	items = items[:0]
	m.mu.RLock()
	for _, item := range m.terminals {
		if item.watched.Load() {
			items = append(items, item)
		}
	}
	m.mu.RUnlock()
	for _, item := range items {
		if ctx.Err() != nil {
			break
		}
		item.watchActivity(ctx)
	}
	clear(items)
	return items[:0]
}

func (s *session) watchActivity(ctx context.Context) {
	reader, ok := s.proc.(terminalStateReader)
	if !ok || s.exited() {
		return
	}
	state, err := reader.TerminalState()
	if err != nil {
		// A failed read keeps the last value. It never means idle.
		s.watch.input.hiddenSamples = 0
		return
	}
	s.observeForeground(ctx, state)
	s.detectInput(ctx, state)
}

// observeForeground looks up a program name only when the foreground group changes. The first
// sample can hit the fork before the exec, so an unnamed program gets one more lookup.
func (s *session) observeForeground(ctx context.Context, state terminalpty.TerminalState) {
	if s.runsCommand {
		// The command itself holds the terminal from its start to its exit.
		return
	}
	watch := &s.watch
	if !state.Foreground {
		if watch.foreground {
			watch.foreground, watch.group, watch.settled, watch.command = false, 0, false, ""
			s.publishForeground(ctx, nil)
		}
		return
	}
	first := !watch.foreground || watch.group != state.ForegroundGroup
	if first {
		watch.foreground, watch.group, watch.settled = true, state.ForegroundGroup, false
	}
	if watch.settled && (state.ForegroundGroup > 0 || s.markerCommand() == watch.command) {
		return
	}
	program, named := s.foregroundProgram(state.ForegroundGroup)
	if first && !named {
		return
	}
	watch.settled, watch.command = true, program.Command
	s.publishForeground(ctx, &program)
}

// foregroundProgram names the leader of a process group. The command that the shell reported is
// the fallback when the kernel gives no name, or still gives the name of the shell.
func (s *session) foregroundProgram(group int) (Foreground, bool) {
	program := Foreground{StartedAt: s.manager.now()}
	if group > 0 {
		if row, err := s.manager.inspectProcess(group); err == nil {
			program.Command = activityCommandName(row.KernelName)
			if !row.StartedAt.IsZero() {
				program.StartedAt = row.StartedAt.UTC()
			}
		}
	}
	if program.Command != "" && program.Command != activityCommandName(s.info.Shell) {
		return program, true
	}
	if reported := s.markerCommand(); reported != "" {
		program.Command = reported
	}
	return program, false
}

func (s *session) markerCommand() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.activity.commandName
}

// publishForeground stores the program and sends one event. Lock order: eventMu, then mu.
// eventMu stays held during the delivery, so no activity event can follow the closed event.
func (s *session) publishForeground(ctx context.Context, next *Foreground) {
	s.eventMu.Lock()
	defer s.eventMu.Unlock()
	s.mu.Lock()
	if s.exit != nil || (next == nil && s.info.Foreground == nil) {
		s.mu.Unlock()
		return
	}
	s.info.Foreground = next
	info := s.infoSnapshotLocked()
	s.mu.Unlock()
	s.manager.events.Notify(ctx, Event{
		Kind: EventKindActivityChanged, WorkspaceID: info.WS, ProfileID: info.ProfileID,
		ProfileName: s.profileName, TerminalID: info.ID,
		Actor: Actor{Kind: ActorKindSystem, ID: activityWatchActorID, ProfileID: info.ProfileID},
		Info:  &info, At: s.manager.now(),
	})
}

// commandForeground is the program of a terminal that runs a command instead of a shell.
func commandForeground(command string, startedAt time.Time) *Foreground {
	return &Foreground{Command: activityCommandName(command), StartedAt: startedAt}
}
