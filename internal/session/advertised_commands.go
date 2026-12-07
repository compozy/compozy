package session

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
)

func (s *Session) replaceAdvertisedCommands(commands []store.SessionAdvertisedCommand, observedAt time.Time) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.AdvertisedCommands = store.CloneSessionAdvertisedCommands(commands)
	if !observedAt.IsZero() && observedAt.After(s.UpdatedAt) {
		s.UpdatedAt = observedAt.UTC()
	}
	s.mu.Unlock()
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
	return m.applyLatestAdvertisedCommands(session, proc)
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
	return func(source *acp.AgentProcess) {
		m.startTrackedPromptTask(func() {
			proc := target.processHandle()
			if proc == nil || proc.native != source {
				return
			}
			if err := m.applyLatestAdvertisedCommands(target, proc); err != nil {
				m.sessionLogger(target).Error("session: apply advertised commands failed", "error", err)
			}
		})
	}
}

func (m *Manager) applyLatestAdvertisedCommands(target *Session, proc *AgentProcess) error {
	target.persistMu.Lock()
	defer target.persistMu.Unlock()
	target.mu.Lock()
	defer target.mu.Unlock()
	if target.process != proc {
		return nil
	}
	commands, exists := proc.LatestAdvertisedCommands()
	if !exists {
		return nil
	}
	commands = normalizeAdvertisedCommands(commands)
	if slices.EqualFunc(commands, target.AdvertisedCommands, store.SessionAdvertisedCommandsEqual) {
		return nil
	}
	for _, command := range commands {
		if err := command.Validate(); err != nil {
			return err
		}
	}
	previous := target.AdvertisedCommands
	target.AdvertisedCommands = commands
	meta := target.metaLocked()
	if err := store.WriteSessionMeta(target.metaPath, &meta); err != nil {
		target.AdvertisedCommands = previous
		return fmt.Errorf("session: persist advertised commands: %w", err)
	}
	m.publishSessionCatalogEvent(sessionCatalogEventFromInfo(CatalogEventUpserted, target.infoLocked()))
	return nil
}
