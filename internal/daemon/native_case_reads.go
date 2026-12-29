package daemon

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/cases"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

type nativeCaseInput struct {
	Query        string   `json:"q"`
	States       []string `json:"state"`
	Sources      []string `json:"source"`
	Agents       []string `json:"agent"`
	WorkspaceIDs []string `json:"workspace_ids"`
	SessionID    string   `json:"session_id"`
	Stage        string   `json:"stage"`
	Since        string   `json:"since"`
	Until        string   `json:"until"`
	CaseID       string   `json:"case_id"`
	StepID       string   `json:"step_id"`
	AttemptID    string   `json:"attempt_id"`
	Kinds        []string `json:"kind"`
	From         string   `json:"from"`
	Cursor       string   `json:"cursor"`
	Limit        int      `json:"limit"`
}

type nativeQuietInput struct {
	InstanceID string `json:"instance_id"`
	Workspace  string `json:"workspace"`
	Since      string `json:"since"`
	Until      string `json:"until"`
	Reason     string `json:"reason"`
}

func nativeCaseLedger(state *bootState) func() cases.Ledger {
	return func() cases.Ledger { return bootCaseLedger(state) }
}

func (n *daemonNativeTools) caseToolBindings() map[toolspkg.ToolID]nativeToolBinding {
	ledger := n.dependencyAvailability(
		func() bool { return n.deps.CaseLedger != nil && n.deps.CaseLedger() != nil },
	)
	instances := n.dependencyAvailability(
		func() bool { return n.deps.AgentInstances != nil && n.deps.AgentInstances() != nil },
	)
	conclude := n.dependencyAvailability(func() bool {
		return n.deps.CaseLedger != nil && n.deps.CaseLedger() != nil &&
			n.deps.Sessions != nil && n.deps.Workspaces != nil
	})
	return map[toolspkg.ToolID]nativeToolBinding{
		toolspkg.ToolIDCaseConclude:               {call: n.caseConclude, availability: conclude},
		toolspkg.ToolIDCaseList:                   {call: n.caseList, availability: ledger},
		toolspkg.ToolIDCaseGet:                    {call: n.caseGet, availability: ledger},
		toolspkg.ToolIDCaseEvents:                 {call: n.caseEvents, availability: ledger},
		toolspkg.ToolIDAgentInstanceQuietCheckIns: {call: n.quietCheckIns, availability: instances},
	}
}

// caseRead decodes one case read and resolves what its caller may see, as the case routes do.
func (n *daemonNativeTools) caseRead(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (*cases.Service, *nativeCaseInput, cases.AccessFilter, error) {
	input := &nativeCaseInput{}
	if err := decodeNativeInput(req, input); err != nil {
		return nil, nil, cases.AccessFilter{}, err
	}
	readScope, err := n.nativeProfileReadScope(ctx, scope)
	if err != nil {
		return nil, nil, cases.AccessFilter{}, err
	}
	access := cases.AccessFilter{
		ProfileID: readScope.ProfileID, AllProfiles: readScope.AllProfiles, AllWorkspaces: true,
	}
	if !scope.Operator {
		access, err = core.AgentCaseAccess(
			ctx, n.deps.WorkspaceAccess, n.deps.Workspaces, nativeCaseActor(scope), access,
		)
		if err != nil {
			return nil, nil, cases.AccessFilter{}, err
		}
		if access.AllWorkspaces || len(access.WorkspaceIDs) > 1 {
			toolspkg.MarkOutsideCallerScope(ctx)
		}
	}
	return cases.NewService(n.deps.CaseLedger()), input, access, nil
}

func nativeCaseActor(scope toolspkg.Scope) workspaceaccess.ActorRef {
	actor := workspaceaccess.ActorRef{
		Kind:        workspaceaccess.ActorAgentSession,
		SessionID:   scope.SessionID,
		WorkspaceID: scope.WorkspaceID,
		AgentName:   scope.AgentName,
		Operator:    scope.HumanOperator(),
	}
	if remote := scope.RemoteCaller; remote != nil {
		actor.Kind, actor.SessionID, actor.AgentName = workspaceaccess.ActorRemoteAgent, remote.SenderKey(), remote.AgentName
	} else if actor.Operator {
		actor.Kind = workspaceaccess.ActorHuman
	}
	return actor
}

func (n *daemonNativeTools) caseList(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	service, input, access, err := n.caseRead(ctx, scope, req)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	query := cases.Query{
		Search: input.Query, States: input.States, Sources: input.Sources, Agents: input.Agents,
		WorkspaceIDs: input.WorkspaceIDs, SessionID: input.SessionID, Stage: input.Stage,
		Cursor: input.Cursor, Limit: input.Limit,
	}
	for _, field := range []struct {
		name, raw string
		target    *time.Time
	}{{daemonSinceKey, input.Since, &query.Since}, {"until", input.Until, &query.Until}} {
		if field.raw == "" {
			continue
		}
		if *field.target, err = time.Parse(time.RFC3339Nano, field.raw); err != nil {
			return toolspkg.ToolResult{}, nativeCaseError(req.ToolID, &cases.FilterError{Field: field.name})
		}
	}
	page, err := service.List(ctx, query, access)
	if err != nil {
		return toolspkg.ToolResult{}, nativeCaseError(req.ToolID, err)
	}
	return untrustedCaseResult(caseListViews.result(req.View, page))
}

func (n *daemonNativeTools) caseGet(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	service, input, access, err := n.caseRead(ctx, scope, req)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	if input.StepID != "" {
		page, err := service.Attempts(ctx, input.CaseID, cases.AttemptsQuery{
			StepID: input.StepID, AttemptID: input.AttemptID, Cursor: input.Cursor, Limit: input.Limit,
		}, access)
		if err != nil {
			return toolspkg.ToolResult{}, nativeCaseError(req.ToolID, err)
		}
		return untrustedCaseResult(caseAttemptsViews.result(req.View, page))
	}
	if input.Cursor != "" {
		return toolspkg.ToolResult{}, nativeCaseError(req.ToolID, &cases.FilterError{Field: "cursor"})
	}
	value, err := service.Get(ctx, input.CaseID, access, input.AttemptID)
	if err != nil {
		return toolspkg.ToolResult{}, nativeCaseError(req.ToolID, err)
	}
	return untrustedCaseResult(caseDetailViews.result(req.View, value))
}

func (n *daemonNativeTools) caseEvents(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	service, input, access, err := n.caseRead(ctx, scope, req)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	page, err := service.Events(ctx, input.CaseID, cases.EventsQuery{
		Kinds: input.Kinds, From: input.From, Cursor: input.Cursor, Limit: input.Limit,
	}, access)
	if err != nil {
		return toolspkg.ToolResult{}, nativeCaseError(req.ToolID, err)
	}
	return untrustedCaseResult(caseEventsViews.result(req.View, page))
}

// quietCheckIns runs the quiet read of the HTTP route with the same dependencies.
func (n *daemonNativeTools) quietCheckIns(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input nativeQuietInput
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	filter := agentinstance.CheckInFilter{QuietReason: input.Reason, Since: input.Since, Until: input.Until}
	if err := filter.Normalize(); err != nil {
		return toolspkg.ToolResult{}, nativeInputError(req.ToolID, err)
	}
	readScope, err := n.nativeProfileReadScope(ctx, scope)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	api := n.deps.AgentInstances()
	reader := &core.BaseHandlers{
		AgentInstances:  api,
		WorkspaceAccess: n.deps.WorkspaceAccess,
		Workspaces:      n.deps.Workspaces,
		HeartbeatStatus: n.deps.HeartbeatStatus,
		AgentCatalog:    n.deps.AgentCatalog,
	}
	workspaceID, err := reader.QuietWorkspaceID(ctx, input.Workspace)
	if err != nil {
		return toolspkg.ToolResult{}, nativeInputError(req.ToolID, err)
	}
	actor, err := n.nativeInstanceActor(ctx, scope)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	result, err := reader.ReadQuietCheckIns(ctx, actor, agentinstance.ListQuery{
		ProfileID: readScope.ProfileID, AllProfiles: readScope.AllProfiles,
		WorkspaceID: workspaceID, AllWorkspaces: input.Workspace == "",
	}, input.InstanceID, filter)
	if err != nil {
		return toolspkg.ToolResult{}, nativeInstanceError(req.ToolID, err, api.MaxActiveInstances)
	}
	text := fmt.Sprintf("%d quiet groups", len(result.Groups))
	if len(result.Agents) == 0 {
		// An empty answer must not read as a quiet period.
		text = "No always-on agent that you can read. This says nothing about its heartbeats."
	}
	return untrustedCaseResult(structuredResult(result, text))
}

// untrustedCaseResult marks a result that carries text of sources and agents.
func untrustedCaseResult(result toolspkg.ToolResult, err error) (toolspkg.ToolResult, error) {
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	result.Trust = toolspkg.ResultTrustUntrustedModel
	return result, nil
}

// nativeCaseError gives the typed codes of the case routes. A denied case is cases.ErrNotFound already.
func nativeCaseError(id toolspkg.ToolID, err error) error {
	var sentinel error
	var status int
	var message string
	switch {
	case errors.Is(err, cases.ErrNotFound):
		sentinel, status, message = cases.ErrNotFound, http.StatusNotFound, cases.ErrorText(cases.ErrNotFound.Error())
	case errors.Is(err, cases.ErrCursorInvalid):
		sentinel, status = cases.ErrCursorInvalid, http.StatusUnprocessableEntity
		message = cases.ErrorText(cases.ErrCursorInvalid.Error())
	case errors.Is(err, cases.ErrFilterInvalid):
		sentinel, status, message = cases.ErrFilterInvalid, http.StatusUnprocessableEntity, err.Error()
	case errors.Is(err, cases.ErrUnavailable):
		sentinel, status = cases.ErrUnavailable, http.StatusServiceUnavailable
		message = cases.ErrorText(cases.ErrUnavailable.Error())
	default:
		return err
	}
	failure := toolspkg.NewToolError(toolspkg.ErrorCode(sentinel.Error()), id, message, err)
	failure.HTTPStatus, failure.PublicMessage = status, message
	return failure
}
