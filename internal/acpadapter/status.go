package acpadapter

import "time"

// State is the public condition of one adapter.
type State string

const (
	StateNotInstalled    State = "not_installed"
	StateCurrent         State = "current"
	StateUpdateAvailable State = "update_available"
	StateInstalling      State = "installing"
	StateFailed          State = "failed"
	StateBlocked         State = "blocked"
)

// Status is a point-in-time view of one adapter.
type Status struct {
	Package     string
	State       State
	Installed   string
	Previous    string
	Available   string
	Baseline    string
	AutoUpdate  bool
	Held        bool
	LastCheckAt time.Time
	LastError   *Failure
	CanUpdate   bool
	CanRollBack bool
}

// Status reads the state of one adapter without a process or a network request.
func (m *Manager) Status(id string) (Status, bool) {
	u := m.units[id]
	if u == nil {
		return Status{}, false
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	status := Status{
		Package: u.adapter.Package, Installed: u.rec.Active, Previous: u.rec.Previous, Available: u.rec.Available,
		Baseline: u.adapter.Baseline, AutoUpdate: m.autoUpdate.Load(), Held: u.rec.Rejected != "",
		LastCheckAt: u.rec.LastCheckAt,
	}
	if u.rec.LastError != nil {
		failure := *u.rec.LastError
		status.LastError = &failure
	}
	idle := u.run == nil
	if status.Available == "" && status.Installed != "" && newer(status.Baseline, status.Installed) &&
		u.rec.allowed(status.Baseline) {
		if _, blocked := u.rec.Blocked[status.Baseline]; !blocked {
			status.Available = status.Baseline
		}
	}
	status.CanUpdate = idle && (status.Installed == "" || status.Available != "")
	if idle && status.Previous != "" {
		_, err := u.receipt(status.Previous)
		status.CanRollBack = err == nil
	}
	status.State = u.stateLocked(status)
	return status, true
}

func (u *unit) stateLocked(status Status) State {
	failed := status.LastError != nil &&
		(status.LastError.Version == "" || status.LastError.Version != status.Installed || status.Installed == "")
	switch {
	case u.run != nil && u.run.installing:
		return StateInstalling
	case failed:
		if _, blocked := u.rec.Blocked[status.LastError.Version]; blocked {
			return StateBlocked
		}
		return StateFailed
	case status.Installed == "":
		return StateNotInstalled
	case status.Available != "":
		return StateUpdateAvailable
	}
	return StateCurrent
}
