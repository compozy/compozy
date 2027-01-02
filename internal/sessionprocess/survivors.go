package sessionprocess

import (
	"fmt"
	"time"
)

// Survivor identifies a process across scans without retaining its command or environment.
type Survivor struct {
	PID         int       `json:"pid"`
	StartedAt   time.Time `json:"started_at"`
	KernelToken string    `json:"kernel_token"`
	TerminalRun string    `json:"terminal_run,omitempty"`
}

func (id Survivor) Matches(p *Process) bool {
	return p != nil && id.PID > 1 && id.PID == p.PID && !id.StartedAt.IsZero() &&
		id.StartedAt.Equal(p.StartedAt) && id.KernelToken != "" && id.KernelToken == p.KernelToken &&
		p.TerminalRun == id.TerminalRun && !p.Zombie && !p.AttributionUnreadable
}

// The initial full scan has already checked ownership. Never infer a terminal run from its marker alone.
func (s *Service) SurvivingProcesses(before time.Time) map[string][]Survivor {
	s.mu.RLock()
	defer s.mu.RUnlock()
	result := make(map[string][]Survivor)
	for i := range s.snapshot.Processes {
		p := &s.snapshot.Processes[i]
		o, ok := s.observations[identity(p.ScannedProcess)]
		if !ok || o.Owner.SessionID == "" || p.Kind != kindBackground || !p.StartedAt.Before(before) {
			continue
		}
		id := Survivor{PID: o.PID, StartedAt: o.StartedAt, KernelToken: o.KernelToken}
		if o.TerminalID != "" {
			id.TerminalRun = fmt.Sprintf("%s:%d", o.TerminalID, o.TerminalRun)
		}
		if id.Matches(p) {
			result[o.Owner.SessionID] = append(result[o.Owner.SessionID], id)
		}
	}
	return result
}

// A PID that started after this report cannot supply a historical command.
func (s *Service) SurvivorCommand(owner Owner, pid int, before time.Time) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for i := range s.snapshot.Processes {
		p := &s.snapshot.Processes[i]
		if p.PID != pid || !p.StartedAt.Before(before) || p.Owner.SessionID != owner.SessionID ||
			p.Owner.WorkspaceID != owner.WorkspaceID ||
			p.Owner.ProfileID != owner.ProfileID {
			continue
		}
		o, ok := s.observations[identity(p.ScannedProcess)]
		if !ok || o.Owner.SessionID != owner.SessionID {
			return ""
		}
		id := Survivor{PID: o.PID, StartedAt: o.StartedAt, KernelToken: o.KernelToken}
		if o.TerminalID != "" {
			id.TerminalRun = fmt.Sprintf("%s:%d", o.TerminalID, o.TerminalRun)
		}
		if id.Matches(p) {
			return p.Command
		}
	}
	return ""
}
