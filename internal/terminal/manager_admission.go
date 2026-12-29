package terminal

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
)

const (
	limitScopeWorkspace = "workspace"
	limitScopeDaemon    = "daemon"

	// execCeilingFactor multiplies the daemon limit into the ceiling for hidden commands. It stops a
	// runaway caller, while normal background work stays far below it.
	execCeilingFactor = 4
)

// reserveAdmission holds one terminal slot until the caller inserts the terminal or gives up.
func (m *Service) reserveAdmission(ctx context.Context, request OpenRequest, settings Settings) (func(), error) {
	if err := requestContextError(ctx, "reserve admission"); err != nil {
		return nil, err
	}
	scope := terminalScope{workspaceID: request.WS, profileID: request.Actor.ProfileID}
	m.mu.Lock()
	if err := m.admissionClosedLocked(request.WS); err != nil {
		m.mu.Unlock()
		return nil, err
	}
	workspaceCount, daemonCount := m.liveCountsLocked(scope)
	workspaceCount += m.pendingByScope[scope]
	daemonCount += m.pendingDaemon
	if workspaceCount >= settings.MaxPerWorkspace {
		workspaceIDs, _ := m.liveTerminalsLocked(scope)
		m.mu.Unlock()
		m.rejectAtLimit(ctx, request, limitScopeWorkspace, workspaceCount, settings.MaxPerWorkspace)
		return nil, limitError(workspaceCount, settings.MaxPerWorkspace, workspaceIDs)
	}
	if daemonCount >= settings.MaxPerDaemon {
		_, daemonIDs := m.liveTerminalsLocked(scope)
		m.mu.Unlock()
		m.rejectAtLimit(ctx, request, limitScopeDaemon, daemonCount, settings.MaxPerDaemon)
		return nil, limitError(daemonCount, settings.MaxPerDaemon, daemonIDs)
	}
	m.pendingByScope[scope]++
	m.pendingDaemon++
	m.mu.Unlock()
	return sync.OnceFunc(func() {
		m.mu.Lock()
		m.pendingByScope[scope]--
		if m.pendingByScope[scope] == 0 {
			delete(m.pendingByScope, scope)
		}
		m.pendingDaemon--
		m.mu.Unlock()
	}), nil
}

// admitExec applies the limits before the process of a command starts. A limit refuses new work and
// never stops running work, so a refusal always means that nothing ran.
func (m *Service) admitExec(ctx context.Context, request ExecRequest, settings Settings) (func(), error) {
	admission := OpenRequest{WS: request.WS, Actor: request.Actor}
	reserve := m.reserveHiddenExec
	if request.publishOnStart() {
		reserve = m.reserveAdmission
	}
	release, err := reserve(ctx, admission, settings)
	if limit, ok := errors.AsType[*Error](err); ok && limit.Code == ErrorCodeLimitReached {
		limit.Message = "the command did not start: " + limit.Message
	}
	return release, err
}

// reserveHiddenExec admits a command that has no terminal yet. Most commands end before they need
// one, so only the ceiling for running commands applies. The caller releases the reservation when the
// command ends or gets its terminal.
func (m *Service) reserveHiddenExec(ctx context.Context, request OpenRequest, settings Settings) (func(), error) {
	if err := requestContextError(ctx, "reserve command"); err != nil {
		return nil, err
	}
	m.mu.Lock()
	if err := m.admissionClosedLocked(request.WS); err != nil {
		m.mu.Unlock()
		return nil, err
	}
	_, running := m.liveCountsLocked(terminalScope{})
	running += m.pendingDaemon + m.pendingExecs
	if running/execCeilingFactor >= settings.MaxPerDaemon {
		m.mu.Unlock()
		ceiling := settings.MaxPerDaemon * execCeilingFactor
		m.rejectAtLimit(ctx, request, limitScopeDaemon, running, ceiling)
		return nil, &Error{
			Code:    ErrorCodeLimitReached,
			Message: fmt.Sprintf("running command limit reached (%d/%d)", running, ceiling),
			Current: running, Max: ceiling, Err: ErrLimitReached,
		}
	}
	m.pendingExecs++
	m.mu.Unlock()
	return sync.OnceFunc(func() {
		m.mu.Lock()
		m.pendingExecs--
		m.mu.Unlock()
	}), nil
}

func (m *Service) admissionClosedLocked(workspaceID string) error {
	if m.closing {
		return fmt.Errorf("%s: %w", errorMessageShuttingDown, ErrShuttingDown)
	}
	if _, sealed := m.sealedWorkspaces[workspaceID]; sealed {
		return fmt.Errorf("terminal workspace is sealed: %w", ErrServiceUnavailable)
	}
	return nil
}

// Only a refusal needs sorted terminal IDs.
func (m *Service) liveCountsLocked(scope terminalScope) (workspace, daemon int) {
	for key, item := range m.terminals {
		if !item.exited() {
			daemon++
			if key.workspaceID == scope.workspaceID && key.profileID == scope.profileID {
				workspace++
			}
		}
	}
	return workspace, daemon
}

// liveTerminalsLocked returns the sorted IDs of the terminals that still run, for one scope and for
// the daemon. The caller holds mu.
func (m *Service) liveTerminalsLocked(scope terminalScope) (workspaceIDs, daemonIDs []string) {
	for key, item := range m.terminals {
		if item.exited() {
			continue
		}
		daemonIDs = append(daemonIDs, string(key.id))
		if key.workspaceID == scope.workspaceID && key.profileID == scope.profileID {
			workspaceIDs = append(workspaceIDs, string(key.id))
		}
	}
	slices.Sort(workspaceIDs)
	slices.Sort(daemonIDs)
	return workspaceIDs, daemonIDs
}

// logExecOverLimit writes one line when a running command takes the live count above a limit. The
// next terminal that somebody opens is refused, and this line tells why.
func (m *Service) logExecOverLimit(info *Info, settings Settings) {
	m.mu.RLock()
	workspace, daemon := m.liveCountsLocked(terminalScope{workspaceID: info.WS, profileID: info.ProfileID})
	m.mu.RUnlock()
	limit, current, maximum := limitScopeWorkspace, workspace, settings.MaxPerWorkspace
	if current != maximum+1 {
		limit, current, maximum = limitScopeDaemon, daemon, settings.MaxPerDaemon
	}
	if current != maximum+1 {
		return
	}
	m.logger.Info("terminal: background command passed the terminal limit",
		"limit", limit, "current", current, "max", maximum,
		"workspace_id", info.WS, "profile_id", info.ProfileID, "terminal_id", info.ID)
}

func (m *Service) rejectAtLimit(
	ctx context.Context,
	request OpenRequest,
	limit string,
	current, maximum int,
) {
	m.logger.Warn("terminal: limit reached; start refused",
		"limit", limit, "current", current, "max", maximum,
		"workspace_id", request.WS, "profile_id", request.Actor.ProfileID, "session_id", request.Actor.SessionID)
	m.events.Notify(ctx, Event{
		Kind: EventKindLimitRejected, WorkspaceID: request.WS, ProfileID: request.Actor.ProfileID,
		Actor: request.Actor, Detail: &EventDetail{Limit: limit, Current: current, Max: maximum}, At: m.now(),
	})
}

func limitError(current, maximum int, ids []string) error {
	return &Error{
		Code: ErrorCodeLimitReached,
		Message: fmt.Sprintf(
			"terminal limit reached (%d/%d); existing terminals: %s",
			current,
			maximum,
			strings.Join(ids, ", "),
		),
		Current: current,
		Max:     maximum,
		Err:     ErrLimitReached,
	}
}
