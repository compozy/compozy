package daemon

import "github.com/compozy/compozy/internal/session"

// Recovery must classify interrupted dispatches before any wake can enter a session.
func (s *bootState) enableApprovalWakes() {
	if s.resumeApprovals != nil {
		s.resumeApprovals()
	}
	s.approvalWakesEnabled.Store(true)
	s.notifyApprovalWake()
}

func (s *bootState) notifyApprovalWake() {
	if !s.approvalWakesEnabled.Load() {
		return
	}
	if manager, ok := s.sessions.(*session.Manager); ok {
		manager.NotifyApprovalWake()
	}
}
