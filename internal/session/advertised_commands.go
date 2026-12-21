package session

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

func (s *Session) replaceAdvertisedCommands(commands []store.SessionAdvertisedCommand, observedAt time.Time) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.AdvertisedCommands = store.CloneSessionAdvertisedCommands(commands)
	s.advertisedCommandsGen++
	if !observedAt.IsZero() && observedAt.After(s.UpdatedAt) {
		s.UpdatedAt = observedAt.UTC()
	}
	s.mu.Unlock()
}

// advertisedCommandsView is the read-only copy that every Info of one command set shares.
type advertisedCommandsView struct {
	source   []store.SessionAdvertisedCommand
	commands []store.SessionAdvertisedCommand
}

// advertisedCommandsViewLocked returns a copy of the current commands that callers must not change.
// Updates replace the whole set, so the copy stays valid while the session holds the same set.
// The view keeps its source reachable, which makes the address comparison exact.
func (s *Session) advertisedCommandsViewLocked() []store.SessionAdvertisedCommand {
	source := s.AdvertisedCommands
	if len(source) == 0 {
		return []store.SessionAdvertisedCommand{}
	}
	if view := s.commandsView.Load(); view != nil && len(view.source) == len(source) && &view.source[0] == &source[0] {
		return view.commands
	}
	commands := store.CloneSessionAdvertisedCommands(source)
	commands = commands[:len(commands):len(commands)]
	s.commandsView.Store(&advertisedCommandsView{source: source, commands: commands})
	return commands
}

func (m *Manager) persistAdvertisedCommandsFromEvent(
	_ context.Context,
	session *Session,
	event acp.AgentEvent,
) error {
	if event.Type != acp.EventTypeAvailableCommands {
		return nil
	}
	proc := session.processHandle()
	if proc == nil || (event.SessionID != "" && event.SessionID != proc.SessionID) {
		return nil
	}
	if proc.commandsSnapshotFn == nil {
		return m.applyAdvertisedCommands(session, proc, event.AvailableCommandSet().Values(), store.WriteSessionMeta)
	}
	return m.applyLatestAdvertisedCommands(session, proc)
}

func (m *Manager) restoreAdvertisedCommands(ctx context.Context, session *Session) error {
	if session == nil {
		return nil
	}
	recorder := session.recorderHandle()
	if recorder == nil {
		return nil
	}
	events, err := recorder.Query(ctx, store.EventQuery{Type: acp.EventTypeAvailableCommands, Limit: 1})
	if err != nil {
		return fmt.Errorf("session: restore advertised commands: %w", err)
	}
	if len(events) == 0 {
		return nil
	}
	event, err := transcript.UnmarshalAgentEvent(events[len(events)-1].Content)
	if err != nil {
		return fmt.Errorf("session: decode advertised command replacement set: %w", err)
	}
	if event.Type != acp.EventTypeAvailableCommands {
		return fmt.Errorf("session: advertised command event type changed to %q", event.Type)
	}
	session.replaceAdvertisedCommands(
		normalizeAdvertisedCommands(event.AvailableCommandSet().Values()),
		events[len(events)-1].Timestamp,
	)
	return nil
}

func normalizeAdvertisedCommands(commands []store.SessionAdvertisedCommand) []store.SessionAdvertisedCommand {
	result := make([]store.SessionAdvertisedCommand, 0, len(commands))
	seen := make(map[string]struct{}, len(commands))
	for _, command := range commands {
		name := strings.TrimSpace(command.Name)
		if name == "" {
			continue
		}
		if _, exists := seen[name]; exists {
			continue
		}
		seen[name] = struct{}{}
		next := store.SessionAdvertisedCommand{
			Name:        name,
			Description: strings.TrimSpace(command.Description),
		}
		if command.Input != nil {
			next.Input = &store.SessionAdvertisedCommandInput{Hint: strings.TrimSpace(command.Input.Hint)}
		}
		result = append(result, next)
	}
	return result
}

// ResolveCompactionCommand selects the native compaction command, preferring compact.
func ResolveCompactionCommand(commands []store.SessionAdvertisedCommand) (string, bool) {
	compress := false
	for _, command := range commands {
		switch command.Name {
		case "compact":
			return "compact", true
		case "compress":
			compress = true
		}
	}
	if compress {
		return "compress", true
	}
	return "", false
}

func (p *AgentProcess) LatestAdvertisedCommands() ([]store.SessionAdvertisedCommand, bool) {
	if p == nil || p.commandsSnapshotFn == nil {
		return nil, false
	}
	return p.commandsSnapshotFn()
}

func (m *Manager) sessionStateHandler(target *Session) func(*acp.AgentProcess) {
	// Notifications request a fresh read of the current process, never authority for their source.
	return func(_ *acp.AgentProcess) {
		for {
			state := target.commandsApplyState.Load()
			if !target.commandsApplyState.CompareAndSwap(state, 3) {
				continue
			}
			if state == 0 {
				m.startTrackedPromptTask(func() { m.drainAdvertisedCommands(target) })
			}
			return
		}
	}
}

func (m *Manager) drainAdvertisedCommands(target *Session) {
	for {
		target.commandsApplyState.Store(1)
		if proc := target.processHandle(); proc != nil {
			if err := m.applyLatestAdvertisedCommands(target, proc); err != nil {
				m.sessionLogger(target).Error("session: apply advertised commands failed", "error", err)
			}
		}
		if target.commandsApplyState.CompareAndSwap(1, 0) {
			return
		}
	}
}

func (m *Manager) applyLatestAdvertisedCommands(target *Session, proc *AgentProcess) error {
	if proc == nil || proc.commandsSnapshotFn == nil {
		return nil
	}
	return m.applyAdvertisedCommands(target, proc, nil, store.WriteSessionMeta)
}

func (m *Manager) applyAdvertisedCommands(
	target *Session, proc *AgentProcess, commands []store.SessionAdvertisedCommand,
	write func(string, *store.SessionMeta) error,
) error {
	target.persistMu.Lock()
	defer target.persistMu.Unlock()
	target.mu.Lock()
	if target.process != proc {
		target.mu.Unlock()
		return nil
	}
	if proc.commandsSnapshotFn != nil {
		var exists bool
		commands, exists = proc.LatestAdvertisedCommands()
		if !exists {
			target.mu.Unlock()
			return nil
		}
	}
	commands = normalizeAdvertisedCommands(commands)
	if !target.commandsWriteFailed &&
		slices.EqualFunc(commands, target.AdvertisedCommands, store.SessionAdvertisedCommandsEqual) {
		target.mu.Unlock()
		return nil
	}
	for _, command := range commands {
		if err := command.Validate(); err != nil {
			target.mu.Unlock()
			return err
		}
	}
	previous := target.AdvertisedCommands
	meta, path := target.metaLocked(), target.metaPath
	meta.SetAdvertisedCommands(commands)
	target.mu.Unlock()
	err := write(path, &meta)
	target.mu.Lock()
	defer target.mu.Unlock()
	// A list installed during the write is newer than the captured one, so it stays and the next
	// apply writes again.
	superseded := !slices.EqualFunc(target.AdvertisedCommands, previous, store.SessionAdvertisedCommandsEqual)
	target.commandsWriteFailed = err != nil || superseded
	if target.process == proc && !superseded &&
		!slices.EqualFunc(previous, commands, store.SessionAdvertisedCommandsEqual) {
		target.AdvertisedCommands = commands
		target.advertisedCommandsGen++
		m.publishSessionCatalogEvent(sessionCatalogEventFromInfo(CatalogEventUpserted, target.infoSummaryLocked()))
	}
	if err != nil {
		return fmt.Errorf("session: persist advertised commands: %w", err)
	}
	return nil
}

// attachCommandsHandlerLocked closes the gap between launch announcements and the bind snapshot.
func (s *Session) attachCommandsHandlerLocked() {
	if s.process == nil {
		return
	}
	if native, ok := s.process.native.(*acp.AgentProcess); ok && native != nil {
		native.SetSessionStateHandler(s.commandsHandler)
	}
}
