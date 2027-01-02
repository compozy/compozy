package daemon

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/heartbeat"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

type nativeInstanceInput struct {
	agentinstance.CheckInFilter
	Kind          string                       `json:"kind"`
	Proof         string                       `json:"proof"`
	Peers         bool                         `json:"peers"`
	DryRun        bool                         `json:"dry_run"`
	Mode          string                       `json:"mode"`
	Instruction   *string                      `json:"instruction"`
	RequiredReads []heartbeat.RequiredReadSpec `json:"required_reads"`
	Enabled       *bool                        `json:"enabled"`
	OccurrenceID  string                       `json:"occurrence_id"`
	Days          int                          `json:"days"`
	Agent         string                       `json:"agent"`
	Workspace     string                       `json:"workspace"`
	ID            string                       `json:"id"`
	AllWorkspaces bool                         `json:"all_workspaces"`
	State         string                       `json:"state"`
	Cursor        string                       `json:"cursor"`
	Limit         int                          `json:"limit"`
	Offset        int                          `json:"offset,omitzero"`
}

func (n *daemonNativeTools) agentInstanceBindings() map[toolspkg.ToolID]nativeToolBinding {
	available := n.dependencyAvailability(
		func() bool { return n.deps.AgentInstances != nil && n.deps.AgentInstances() != nil },
	)
	bindings := make(map[toolspkg.ToolID]nativeToolBinding)
	for _, id := range []toolspkg.ToolID{
		toolspkg.ToolIDAgentInstanceMovePropose, toolspkg.ToolIDAgentInstanceMoveStatus,
	} {
		bindings[id] = nativeToolBinding{call: n.nativeAgentMove, availability: available}
	}
	for _, id := range []toolspkg.ToolID{toolspkg.ToolIDOperationList, toolspkg.ToolIDOperationResolve} {
		bindings[id] = nativeToolBinding{call: n.operationCall, availability: available}
	}
	for _, id := range []toolspkg.ToolID{
		toolspkg.ToolIDFollowUpList, toolspkg.ToolIDFollowUpAdd, toolspkg.ToolIDFollowUpUpdate,
	} {
		bindings[id] = nativeToolBinding{call: n.followUpCall, availability: available}
	}
	for _, id := range []toolspkg.ToolID{
		toolspkg.ToolIDAgentInstanceCheck,
		toolspkg.ToolIDAgentInstanceChecks,
		toolspkg.ToolIDAgentInstanceSkillAutoApprove,
		toolspkg.ToolIDAgentInstanceOccurrence,
		toolspkg.ToolIDAgentInstanceCreate,
		toolspkg.ToolIDAgentInstanceList,
		toolspkg.ToolIDAgentInstancePause,
		toolspkg.ToolIDAgentInstanceResume,
		toolspkg.ToolIDAgentInstanceArchive,
		toolspkg.ToolIDAgentInstanceUnarchive,
		toolspkg.ToolIDAgentInstanceEnsureMain,
		toolspkg.ToolIDAgentInstanceClearMain,
		toolspkg.ToolIDAgentInstanceProposalDismiss,
		toolspkg.ToolIDAgentInstanceDecisions,
		toolspkg.ToolIDAgentInstanceAlwaysAsk,
		toolspkg.ToolIDAgentInstanceProposalKinds,
		toolspkg.ToolIDAgentInstanceProposalPick,
		toolspkg.ToolIDAgentInstanceProposalSnooze,
		toolspkg.ToolIDAgentInstanceProposalUnsnooze,
		toolspkg.ToolIDAgentInstanceDayCards,
		toolspkg.ToolIDAgentInstanceGoals,
		toolspkg.ToolIDAgentInstanceReports,
		toolspkg.ToolIDAgentActivity,
		toolspkg.ToolIDAgentDeliveries,
		toolspkg.ToolIDAgentInstanceGet,
		toolspkg.ToolIDAgentInstanceAway,
		toolspkg.ToolIDAgentInstanceSeen,
		toolspkg.ToolIDAgentInstanceCheckIns,
	} {
		bindings[id] = nativeToolBinding{call: n.agentInstanceCall, availability: available}
	}
	return bindings
}

func (n *daemonNativeTools) agentInstanceCall(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (result toolspkg.ToolResult, callErr error) {
	if verb, ok := strings.CutPrefix(
		req.ToolID.String(),
		"compozy__agent_instance_proposal_",
	); ok &&
		req.ToolID != toolspkg.ToolIDAgentInstanceProposalKinds {
		return n.nativeProposal(ctx, scope, req, verb)
	}
	var input nativeInstanceInput
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	api := n.deps.AgentInstances()
	if api == nil {
		return toolspkg.ToolResult{}, errors.New("agent instances unavailable")
	}
	defer func() {
		callErr = nativeInstanceError(req.ToolID, callErr, api.MaxActiveInstances)
	}()
	actor, err := n.nativeInstanceActor(ctx, scope)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	if req.ToolID == toolspkg.ToolIDAgentInstanceList {
		scope.AgentName = ""
	}
	if err := input.applyScope(scope, req.ToolID); err != nil {
		return toolspkg.ToolResult{}, err
	}
	switch req.ToolID {
	case toolspkg.ToolIDAgentActivity, toolspkg.ToolIDAgentDeliveries:
		return n.nativeAgentActivity(ctx, scope, req, input, actor)
	}
	action := strings.TrimPrefix(req.ToolID.String(), "compozy__agent_instance_")
	if err := input.prepareInstanceAction(actor, req, action); err != nil {
		return toolspkg.ToolResult{}, err
	}
	if action == "create" {
		return n.createNativeInstance(ctx, api, scope, req, input, actor)
	}
	query, err := n.nativeInstanceQuery(ctx, scope, &input, actor, action)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	if action == nativeListAction {
		return n.listNativeInstances(ctx, api, input, actor, query, req.View)
	}
	instance, err := nativeInstanceTarget(ctx, api, actor, input.ID, query)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	if err := n.authorizeNativeInstanceAction(ctx, api, scope, actor, instance, input, action); err != nil {
		return toolspkg.ToolResult{}, err
	}
	actor.InstanceControl = agentinstance.ControlsInReach(actor, instance.WorkspaceID, instance.ProfileID)
	if err := authorizeNativeInstanceApproval(actor, req, input, action); err != nil {
		return toolspkg.ToolResult{}, err
	}
	if action == "ensure_main" && input.DryRun {
		return toolspkg.ToolResult{}, nativeInputError(req.ToolID,
			errors.New("ensure_main does not support dry_run; use agent_instance_get to inspect the instance"))
	}
	if action == nativeInstanceActionGoals {
		return n.nativeInstanceGoals(ctx, instance.ID, input.Limit, input.Offset)
	}
	if action == nativeInstanceActionClearMain {
		return n.clearNativeInstanceMain(ctx, api, req, instance, input)
	}
	return executeNativeInstanceAction(ctx, api, actor, instance, input, action, req.View)
}

func (n *daemonNativeTools) nativeInstanceGoals(
	ctx context.Context,
	id string,
	limit, offset int,
) (toolspkg.ToolResult, error) {
	reader, ok := n.loopService().(core.InstanceGoalReader)
	if !ok {
		return toolspkg.ToolResult{}, errors.New("the Goal service is unavailable")
	}
	page, err := core.InstanceGoalPage(ctx, reader, id, limit, offset)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	return structuredResult(page, "Instance Goals")
}

func (input *nativeInstanceInput) applyScope(scope toolspkg.Scope, id toolspkg.ToolID) error {
	if input.Peers && id != toolspkg.ToolIDAgentInstanceList {
		return nativeInputError(id, errors.New("peers requires instance list"))
	}
	if input.Agent == "" && !input.Peers {
		input.Agent = scope.AgentName
	}
	if input.Workspace == "" && !input.Peers {
		input.Workspace = scope.WorkspaceID
	}
	return nil
}

func nativeInstanceAway(ctx context.Context, api *core.AgentInstanceAPI, id string) (toolspkg.ToolResult, error) {
	result, err := api.Away(ctx, id)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	return structuredResult(result, "Instance away")
}

func nativeInstanceCheckIns(
	ctx context.Context,
	api *core.AgentInstanceAPI,
	id string,
	input nativeInstanceInput,
) (toolspkg.ToolResult, error) {
	if err := input.Normalize(); err != nil {
		return toolspkg.ToolResult{}, err
	}
	result, err := api.CheckIns(ctx, id, input.Cursor, input.Limit, input.CheckInFilter)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	return structuredResult(result, "Instance check-ins")
}

func executeNativeInstanceAction(
	ctx context.Context,
	api *core.AgentInstanceAPI,
	actor workspaceaccess.ActorRef,
	instance agentinstance.Instance,
	input nativeInstanceInput,
	action string,
	view toolspkg.ResultView,
) (toolspkg.ToolResult, error) {
	var err error
	switch action {
	case nativeInstanceActionCheck:
		return nativeInstanceCheck(ctx, api, instance.ID, input, actor.Operator)
	case "checks":
		if api.CheckSettings == nil {
			return toolspkg.ToolResult{}, errors.New("instance check settings unavailable")
		}
		instance, err = api.CheckSettings.SetChecks(ctx, instance.ID, *input.Enabled)
	case nativeInstanceActionSkillAutoApprove:
		// The on-guard already ran in authorizeNativeInstanceAction, before the verb mapping.
		instance, err = api.SetSkillAutoApprove(ctx, instance.ID, *input.Enabled)
	case "occurrence":
		return nativeInstanceOccurrence(ctx, api, instance.ID, input)
	case nativeInstanceActionGet:
	case "away":
		return nativeInstanceAway(ctx, api, instance.ID)
	case "mark_seen":
		return nativeInstanceMarkSeen(ctx, api, instance.ID)
	case nativeInstanceActionDayCards:
		cards, err := api.DayCards(ctx, instance.ID, input.Limit)
		if err != nil {
			return toolspkg.ToolResult{}, err
		}
		return structuredResult(cards, "Instance day cards")
	case nativeInstanceActionCheckIns:
		return nativeInstanceCheckIns(ctx, api, instance.ID, input)
	case "pause":
		instance, err = api.Service.Pause(ctx, instance.ID, agentinstance.PauseReason(actor))
	case "resume":
		instance, err = api.Service.Resume(ctx, instance.ID, actor)
	case nativeInstanceActionUnarchive:
		instance, err = api.Service.Unarchive(ctx, instance.ID, actor)
	case nativeInstanceActionArchive:
		err = api.Service.Archive(ctx, instance.ID)
	case "ensure_main":
		instance, err = api.Service.EnsureMain(ctx, instance.ID)
	default:
		return nativeInstanceReportAction(ctx, api, instance.ID, input, action)
	}
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	payload, err := api.Payload(ctx, instance)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	return agentInstanceRecordViews.result(view, &payload)
}

func nativeInstanceReportAction(
	ctx context.Context, api *core.AgentInstanceAPI, id string, input nativeInstanceInput, action string,
) (toolspkg.ToolResult, error) {
	switch action {
	case nativeInstanceActionDecisions:
		result, readErr := api.Decisions(ctx, id, input.Since, input.Cursor, input.Limit, false)
		if readErr != nil {
			return toolspkg.ToolResult{}, readErr
		}
		return structuredResult(result, "Action decisions")
	case nativeInstanceActionAlwaysAsk:
		result, readErr := api.AlwaysAsk(ctx, id)
		if readErr != nil {
			return toolspkg.ToolResult{}, readErr
		}
		return structuredResult(result, "Always-ask rules")
	case nativeInstanceActionProposalKinds:
		result, readErr := api.ProposalKinds(ctx, id)
		if readErr != nil {
			return toolspkg.ToolResult{}, readErr
		}
		return structuredResult(result, "Proposal kinds")
	case nativeInstanceActionReports:
		return nativeInstanceReports(ctx, api, id, input)
	default:
		return toolspkg.ToolResult{}, errors.New("unsupported instance operation")
	}
}

func nativeInstanceReports(
	ctx context.Context,
	api *core.AgentInstanceAPI,
	id string,
	input nativeInstanceInput,
) (toolspkg.ToolResult, error) {
	switch input.State {
	case "", hookAgentEventsPendingKey, "reserved", "delivered", "indeterminate":
	default:
		return toolspkg.ToolResult{}, errors.New("invalid report state")
	}
	query := agentinstance.ReportQuery{InstanceID: id, State: input.State, Limit: input.Limit}
	if input.Cursor != "" {
		raw, err := base64.RawURLEncoding.DecodeString(input.Cursor)
		if err != nil {
			return toolspkg.ToolResult{}, err
		}
		parts := strings.Split(string(raw), "\n")
		if len(parts) != 4 || parts[0] != id || parts[3] != input.State {
			return toolspkg.ToolResult{}, errors.New("invalid report cursor")
		}
		query.AfterCreatedAt, err = time.Parse(time.RFC3339Nano, parts[1])
		if err != nil {
			return toolspkg.ToolResult{}, err
		}
		query.AfterID = parts[2]
	}
	result, err := api.ReportsPage(ctx, query)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}

	return structuredResult(result, "Instance reports")
}

func (input nativeInstanceInput) checkOptions() (heartbeat.CheckRequest, error) {
	req := contract.AgentInstanceCheckRequest{
		DryRun:        input.DryRun,
		Mode:          input.Mode,
		Instruction:   input.Instruction,
		RequiredReads: input.RequiredReads,
	}
	return req.Options()
}

func nativeInstanceCheck(
	ctx context.Context,
	api *core.AgentInstanceAPI,
	id string,
	input nativeInstanceInput, operator bool,
) (toolspkg.ToolResult, error) {
	if api.Checks == nil {
		return toolspkg.ToolResult{}, errors.New("instance checks unavailable")
	}
	options, err := input.checkOptions()
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	options.InstanceID, options.CallerIsOp = id, operator
	result, err := api.Checks.CheckWithOptions(ctx, options)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	response := core.AgentInstanceCheckResponse(result)
	return structuredResult(response, "Instance check")
}

func nativeInstanceOccurrence(
	ctx context.Context,
	api *core.AgentInstanceAPI,
	id string,
	input nativeInstanceInput,
) (toolspkg.ToolResult, error) {
	reader, ok := api.Store.(core.AgentInstanceOccurrenceReader)
	if !ok {
		return toolspkg.ToolResult{}, errors.New("instance occurrences unavailable")
	}
	if strings.TrimSpace(input.OccurrenceID) == "" {
		return toolspkg.ToolResult{}, errors.New("occurrence_id is required")
	}
	result, err := reader.Occurrence(ctx, id, input.OccurrenceID)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	return structuredResult(
		core.AgentInstanceOccurrenceResponse(result),
		"Instance occurrence",
	)
}

// nativeInstanceMarkSeen delegates acknowledgement to the shared operator API.
func nativeInstanceMarkSeen(ctx context.Context, api *core.AgentInstanceAPI, id string) (toolspkg.ToolResult, error) {
	at, err := api.MarkSeen(ctx, id, time.Now())
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	return structuredResult(contract.AgentInstanceSeenResponse{LastSeenAt: at}, "Instance marked seen")
}

const (
	nativeInstanceStateArchived       = "archived"
	nativeInstanceActionArchive       = "archive"
	nativeInstanceActionUnarchive     = "unarchive"
	nativeInstanceActionCheck         = "check"
	nativeInstanceActionGet           = "get"
	nativeInstanceActionGoals         = "goals"
	nativeInstanceActionDayCards      = "day_cards"
	nativeInstanceActionCheckIns      = "check_ins"
	nativeInstanceActionDecisions     = "decisions"
	nativeInstanceActionAlwaysAsk     = "always_ask"
	nativeInstanceActionProposalKinds = "proposal_kinds"
	nativeInstanceActionReports       = "reports"
	// nativeInstanceActionSkillAutoApprove is compozy__agent_instance_skill_auto_approve.
	nativeInstanceActionSkillAutoApprove = "skill_auto_approve"
)

func (n *daemonNativeTools) listNativeInstances(ctx context.Context, api *core.AgentInstanceAPI,
	input nativeInstanceInput, actor workspaceaccess.ActorRef,
	query agentinstance.ListQuery, view toolspkg.ResultView) (toolspkg.ToolResult, error) {
	if input.Peers {
		query.AllWorkspaces = input.AllWorkspaces || input.Workspace == ""
		page, err := api.PeersPage(ctx, query, actor, n.deps.WorkspaceAccess, "")
		if err != nil {
			return toolspkg.ToolResult{}, err
		}
		return agentInstancePeersViews.result(view, page)
	}
	return nativeInstanceList(ctx, api, actor, query, view)
}

func nativeInstanceError(id toolspkg.ToolID, err error, maxActive int) error {
	for _, domain := range []error{
		agentinstance.ErrConflict,
		agentinstance.ErrInstanceMoving,
		agentinstance.ErrInstanceMoved,
	} {
		if !errors.Is(err, domain) {
			continue
		}
		message := agentinstance.ErrorMessage(err, maxActive)
		conflict := toolspkg.NewToolError(toolspkg.ErrorCode(domain.Error()), id, message, err)
		conflict.HTTPStatus, conflict.PublicMessage = 409, message
		conflict.Retryable = errors.Is(err, agentinstance.ErrInstanceMoving)
		return conflict
	}
	if errors.Is(err, agentinstance.ErrNotFound) {
		return toolspkg.NewToolError(toolspkg.ErrorCodeAgentInstanceNotFound, id,
			"This agent instance was not found in the selected scope.", err)
	}
	if errors.Is(err, agentinstance.ErrSkillAutoApproveOperatorOnly) {
		// The domain code travels in its own field with the HTTP route's status and human message.
		code := agentinstance.ErrSkillAutoApproveOperatorOnly.Error()
		toolErr := toolspkg.NewToolError(toolspkg.ErrorCode(code), id, agentinstance.ErrorMessage(err, maxActive), err)
		toolErr.HTTPStatus = 403
		toolErr.PublicMessage = toolErr.Message
		return toolErr
	}
	if message := agentinstance.ErrorMessage(err, maxActive); message != "" {
		return fmt.Errorf("%w: %s", err, message)
	}
	return err
}

func (input *nativeInstanceInput) prepareInstanceAction(
	actor workspaceaccess.ActorRef, req toolspkg.CallRequest, action string,
) error {
	if action == nativeInstanceActionCheck {
		options, err := input.checkOptions()
		if err != nil {
			return nativeInputError(req.ToolID, err)
		}
		input.Mode = options.Mode
	}
	// Without a resolved home profile, the caller cannot claim access to another place.
	if actor.ProfileID == "" {
		return authorizeNativeInstanceApproval(actor, req, *input, action)
	}
	return nil
}
