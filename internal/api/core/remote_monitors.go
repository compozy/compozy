package core

import (
	"context"
	"encoding/json/v2"
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/compozy/compozy/internal/monitor"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/terminal"
)

// These batch reads are private to the device tunnel. Each route requires its own scope.
const (
	MonitorSessionsPath  = "/remote/monitors/sessions"
	MonitorTerminalsPath = "/remote/monitors/terminals"
)

func monitorBatch[T any](c *gin.Context, limit int) []T {
	ctx := c.Request.Context()
	_, remote := remotehost.PrincipalFromContext(ctx)
	if _, app := AppTokenFromContext(ctx); app || !remote {
		RespondRemoteError(c, remotehost.ErrCallerInvalid)
		return nil
	}
	var items []T
	if err := json.UnmarshalRead(
		c.Request.Body,
		&items,
		json.RejectUnknownMembers(true),
	); err != nil || len(items) == 0 ||
		len(items) > limit {
		c.AbortWithStatus(http.StatusBadRequest)
		return nil
	}
	return items
}

func (h *BaseHandlers) RemoteMonitorSessions(c *gin.Context) {
	ids := monitorBatch[string](c, monitor.MaxActiveTotal*monitor.MaxSessionTargets)
	if ids == nil {
		return
	}
	if h.Sessions == nil {
		RespondRemoteError(c, remotehost.ErrCallerUnavailable)
		return
	}
	ctx := c.Request.Context()
	states := make(map[string]monitor.SessionState, len(ids))
	for _, id := range ids {
		if ctx.Err() != nil {
			return
		}
		status := readMonitorTarget(ctx, h.Sessions, id, monitor.Spec{}, true)
		states[id] = monitor.SessionState{
			State:           status.State,
			TurnFailed:      status.TurnFailed,
			SettledRevision: status.SettledRevision,
		}
	}
	c.JSON(http.StatusOK, states)
}

type monitorTerminals interface {
	terminalDestinationResolver
	PollMonitor(context.Context, terminal.Destination, terminal.ID, int, string) (*terminal.WaitResult, error)
}

func (h *BaseHandlers) RemoteMonitorTerminals(c *gin.Context) {
	targets := monitorBatch[monitor.TerminalCondition](c, monitor.MaxActiveTotal)
	if targets == nil {
		return
	}
	manager, ok := h.Terminal.(monitorTerminals)
	if !ok {
		RespondRemoteError(c, remotehost.ErrCallerUnavailable)
		return
	}
	ctx := c.Request.Context()
	states := make([]monitor.TerminalState, len(targets))
	for i, target := range targets {
		if ctx.Err() != nil {
			return
		}
		if target.ID == "" || len([]rune(target.Pattern)) > monitor.MaxPatternRunes {
			c.AbortWithStatus(http.StatusBadRequest)
			return
		}
		states[i] = readTerminalState(ctx, manager, target)
	}
	c.JSON(http.StatusOK, states)
}

func readTerminalState(
	ctx context.Context,
	manager monitorTerminals,
	target monitor.TerminalCondition,
) monitor.TerminalState {
	id := terminal.ID(target.ID)
	owner, found := manager.TerminalDestination(id)
	if !found ||
		(target.ProfileID != "" && (target.ProfileID != owner.ProfileID || target.WorkspaceID != owner.WorkspaceID)) {
		return monitor.TerminalState{Reason: monitor.ReasonTerminalFailed}
	}
	result, err := manager.PollMonitor(ctx, owner, id, target.Run, target.Pattern)
	if typed, ok := errors.AsType[*terminal.Error](err); ok && typed.Code == terminal.ErrorCodeRunChanged {
		return monitor.TerminalState{Reason: string(typed.Code)}
	}
	if errors.Is(err, terminal.ErrNotFound) || errors.Is(err, terminal.ErrExpired) {
		return monitor.TerminalState{Reason: monitor.ReasonTerminalFailed}
	}
	if err != nil || result == nil {
		return monitor.TerminalState{Reason: monitor.TargetStateUnknown}
	}
	const tailBytes = 4 << 10
	output := result.Screen[max(0, len(result.Screen)-tailBytes):]
	return monitor.TerminalState{
		WorkspaceID: owner.WorkspaceID, ProfileID: owner.ProfileID,
		Reason:   result.Reason,
		ExitCode: result.ExitCode,
		Output:   strings.ToValidUTF8(output, "�"),
	}
}
