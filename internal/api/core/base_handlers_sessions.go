package core

// applySessionServices connects the services that read or control sessions beside the session manager.
func (h *BaseHandlers) applySessionServices(cfg *BaseHandlerConfig) {
	h.Subagents = cfg.Subagents
	h.SessionMonitors = cfg.SessionMonitors
	h.SessionProcesses = cfg.SessionProcesses
	h.SessionComponents = cfg.SessionComponents
	h.SessionSearchIndex = cfg.SessionSearchIndex
	h.SessionPanels = cfg.SessionPanels
	h.SessionChanges = cfg.SessionChanges
}
