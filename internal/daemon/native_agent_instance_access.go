package daemon

import (
	"context"
	"errors"
	"math"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

func (n *daemonNativeTools) nativeInstanceActor(
	ctx context.Context,
	scope toolspkg.Scope,
) (workspaceaccess.ActorRef, error) {
	actor := nativeCaseActor(scope)
	if remote := scope.RemoteCaller; remote != nil {
		if !scope.Operator || remote.SessionID == "" || (remote.DeviceID == "" && remote.ComputerID == "") {
			return workspaceaccess.ActorRef{}, agentinstance.ErrForbidden
		}
		actor.Level, actor.WorkspaceAccess = remote.Ceiling.Level, remote.Ceiling.WorkspaceAccess
		actor.ProfileID, actor.WorkspaceID = remote.ProfileID, remote.WorkspaceID
		// The source authorized this call before it sent the verified caller.
		actor.InstanceControl = agentinstance.CanLeavePlace(actor)
		if !actor.InstanceControl {
			return workspaceaccess.ActorRef{}, agentinstance.ErrForbidden
		}
	} else if !actor.Operator && actor.SessionID != "" && n.deps.Sessions != nil {
		info, err := n.deps.Sessions.Status(ctx, actor.SessionID)
		if err != nil {
			return workspaceaccess.ActorRef{}, err
		}
		if info == nil {
			return workspaceaccess.ActorRef{}, agentinstance.ErrForbidden
		}
		actor.ProfileID, actor.WorkspaceID = info.ProfileID, info.WorkspaceID
		actor.Level, actor.WorkspaceAccess = info.EffectivePermissions, info.EffectiveWorkspaceAccess
		actor.InstanceControl = actor.Level == string(toolspkg.PermissionModeApproveAll)
	}
	return actor, nil
}

func authorizeNativeInstanceApproval(
	actor workspaceaccess.ActorRef, req toolspkg.CallRequest, input nativeInstanceInput, action string,
) error {
	if !actor.Operator && !actor.InstanceControl && !req.ApprovalGranted &&
		(action == "create" || action == nativeInstanceActionArchive || action == nativeInstanceActionUnarchive ||
			(action == nativeInstanceActionCheck && input.Mode == heartbeat.CheckModeRun)) {
		return toolspkg.NewToolError(
			toolspkg.ErrorCodeApprovalRequired,
			req.ToolID,
			"instance operation requires operator approval",
			toolspkg.ErrToolApprovalRequired,
			toolspkg.ReasonApprovalRequired,
		)
	}
	return nil
}

func (n *daemonNativeTools) createNativeInstance(
	ctx context.Context,
	api *core.AgentInstanceAPI,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
	input nativeInstanceInput,
	actor workspaceaccess.ActorRef,
) (toolspkg.ToolResult, error) {
	target, err := n.nativeResolvedWorkspace(ctx, req.ToolID, input.Workspace, scope)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	workspaceID, err := nativeResolvedRegistryWorkspaceID(&target)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	actor.InstanceControl = agentinstance.ControlsInReach(actor, workspaceID, scope.ProfileID)
	if err := authorizeNativeInstanceApproval(actor, req, input, "create"); err != nil {
		return toolspkg.ToolResult{}, err
	}
	if scope.RemoteCaller != nil {
		ctx = session.WithToolActor(ctx, scope)
	}
	instance, created, err := api.Service.Create(
		ctx,
		agentinstance.CreateRequest{
			Agent:     input.Agent,
			Workspace: workspaceID,
			Profile:   scope.ProfileID,
			Actor:     actor,
		},
	)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	payload, err := api.Payload(ctx, instance)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	payload.Created = created
	return agentInstanceCreateViews.result(req.View, &payload)
}

func validateNativeUnarchive(scope toolspkg.Scope, input *nativeInstanceInput) error {
	if scope.AllProfiles || input.AllWorkspaces || input.DryRun || (input.Agent == "" && input.ID == "") {
		return nativeInputError(toolspkg.ToolIDAgentInstanceUnarchive,
			errors.New("specify one agent or instance in one profile and workspace without dry_run"))
	}
	return nil
}

func normalizeNativeInstanceLimit(input *nativeInstanceInput, action string) error {
	if action == nativeInstanceActionDayCards {
		if input.Limit == 0 {
			input.Limit = agentinstance.DefaultDayCardLimit
		}
		if input.Limit < 1 || input.Limit > agentinstance.MaxDayCardLimit {
			return errors.New("the day card limit must be from 1 to 90")
		}
	}
	if input.Limit == 0 {
		input.Limit = 50
	}
	if input.Limit < 1 || input.Limit > 100 {
		return errors.New("limit must be from 1 to 100")
	}
	if action == nativeInstanceActionGoals && (input.Offset < 0 || input.Offset > math.MaxInt-input.Limit) {
		return errors.New("invalid Goal offset")
	}
	return nil
}

func (n *daemonNativeTools) nativeInstanceQuery(
	ctx context.Context,
	scope toolspkg.Scope,
	input *nativeInstanceInput,
	actor workspaceaccess.ActorRef,
	action string,
) (agentinstance.ListQuery, error) {
	if action == nativeInstanceActionUnarchive {
		if err := validateNativeUnarchive(scope, input); err != nil {
			return agentinstance.ListQuery{}, err
		}
	}
	if err := normalizeNativeInstanceLimit(input, action); err != nil {
		return agentinstance.ListQuery{}, err
	}
	// The profile selection already resolved and authorized the lens into the scope.
	readScope := store.ReadScope{ProfileID: scope.ProfileID}
	if scope.AllProfiles {
		readScope = store.ReadScope{AllProfiles: true}
	}
	workspaceID := scope.WorkspaceID
	if input.Workspace == workspaceaccess.UserSelector {
		workspaceID = ""
	} else if input.Workspace != "" {
		if n.deps.WorkspaceResolver == nil {
			return agentinstance.ListQuery{}, errors.New("daemon: workspace resolver is unavailable")
		}
		resolved, err := n.deps.WorkspaceResolver.Resolve(ctx, input.Workspace)
		if err != nil {
			return agentinstance.ListQuery{}, err
		}
		workspaceID = resolved.ID
	}
	if input.AllWorkspaces && !input.Peers && !scope.Operator {
		decision, err := workspaceaccess.AuthorizeForCall(ctx, n.deps.WorkspaceAccess,
			&workspaceaccess.Request{
				Actor: actor,
				Target: workspaceaccess.TargetRef{
					Kind: workspaceaccess.TargetAggregate, Surface: "agent instances",
					ProfileID: readScope.ProfileID, AllProfiles: readScope.AllProfiles,
				},
				ReadOnly: true,
				Seam:     workspaceaccess.SeamCatalog,
			},
		)
		if err != nil {
			return agentinstance.ListQuery{}, err
		}
		if !decision.Allowed {
			return agentinstance.ListQuery{}, agentinstance.ErrForbidden
		}
		markNativeCrossing(ctx, decision)
	}
	query := agentinstance.ListQuery{
		AgentName:     input.Agent,
		ProfileID:     readScope.ProfileID,
		AllProfiles:   readScope.AllProfiles,
		WorkspaceID:   workspaceID,
		AllWorkspaces: input.AllWorkspaces,
		Limit:         input.Limit,
	}
	if action == nativeListAction {
		query.AfterID = input.Cursor
		query.State = input.State
		query.IncludeArchived = !input.Peers && input.State == nativeInstanceStateArchived
	}
	if action == nativeInstanceActionUnarchive {
		query.IncludeArchived = true
		query.State = nativeInstanceStateArchived
	}
	return query, nil
}

func (n *daemonNativeTools) authorizeNativeInstanceAction(
	ctx context.Context,
	api *core.AgentInstanceAPI,
	scope toolspkg.Scope,
	actor workspaceaccess.ActorRef,
	instance agentinstance.Instance,
	input nativeInstanceInput,
	action string,
) error {
	// The all-profiles lens reaches reads only; the selection guard refuses it on writes.
	if !scope.AllProfiles && instance.ProfileID != scope.ProfileID {
		return agentinstance.ErrNotFound
	}
	if (action == "away" || action == "mark_seen" || action == nativeInstanceActionClearMain) &&
		!scope.HumanOperator() {
		return agentinstance.ErrForbidden
	}
	// Native instance tools bypass UpdateAgentInstance: turning skill auto-approve on is refused to
	// every non-operator scope before the verb mapping and the setter.
	if action == nativeInstanceActionSkillAutoApprove && input.Enabled != nil && *input.Enabled &&
		!scope.HumanOperator() {
		return agentinstance.ErrSkillAutoApproveOperatorOnly
	}
	verb, err := nativeInstanceAuthorityVerb(input, action)
	if err != nil {
		return err
	}
	if !scope.Operator {
		if n.deps.WorkspaceAccess == nil {
			return agentinstance.ErrForbidden
		}
		decision, accessErr := workspaceaccess.AuthorizeForCall(ctx, n.deps.WorkspaceAccess,
			&workspaceaccess.Request{
				Actor:    actor,
				Target:   workspaceaccess.ScopeTarget(instance.WorkspaceID, instance.ProfileID),
				ReadOnly: nativeInstanceReadOnly(verb, action),
				Seam:     workspaceaccess.SeamTool,
			},
		)
		if accessErr != nil {
			return accessErr
		}
		if !decision.Allowed {
			return agentinstance.ErrWorkspaceAccessDenied
		}
		markNativeCrossing(ctx, decision)
		actor.InstanceControl = agentinstance.ControlsInReach(actor, instance.WorkspaceID, instance.ProfileID)
	}
	return api.Authority.Authorize(ctx, actor, instance, verb)
}

func nativeInstanceReadOnly(verb, action string) bool {
	return verb == "check_dry_run" || verb == "occurrence" || action == nativeInstanceActionReports ||
		action == nativeInstanceActionGet || action == nativeInstanceActionProposalKinds ||
		action == nativeInstanceActionDecisions || action == nativeInstanceActionAlwaysAsk ||
		action == nativeInstanceActionGoals || action == nativeInstanceActionDayCards ||
		action == nativeInstanceActionCheckIns
}

// nativeInstanceAuthorityVerb maps a native instance action to the authority verb it must hold.
func nativeInstanceAuthorityVerb(input nativeInstanceInput, action string) (string, error) {
	switch {
	case action == nativeInstanceActionGet || action == nativeInstanceActionProposalKinds ||
		action == nativeInstanceActionDecisions || action == nativeInstanceActionAlwaysAsk ||
		action == nativeInstanceActionGoals || action == nativeInstanceActionDayCards ||
		action == nativeInstanceActionCheckIns:
		return nativeInstanceActionReports, nil
	case action == "checks":
		if input.Enabled == nil {
			return "", errors.New("enabled is required")
		}
		if *input.Enabled {
			return "checks_on", nil
		}
		return "checks_off", nil
	case action == nativeInstanceActionSkillAutoApprove:
		if input.Enabled == nil {
			return "", errors.New("enabled is required")
		}
		if *input.Enabled {
			return action, nil // operator only: no agent verb turns it on
		}
		return "skill_auto_approve_off", nil
	case action == nativeInstanceActionCheck &&
		(input.Mode == heartbeat.CheckModeDryRun || input.Mode == heartbeat.CheckModeReadPreview):
		return "check_dry_run", nil
	default:
		return action, nil
	}
}

func nativeInstanceList(
	ctx context.Context,
	api *core.AgentInstanceAPI,
	actor workspaceaccess.ActorRef,
	query agentinstance.ListQuery,
	view toolspkg.ResultView,
) (toolspkg.ToolResult, error) {
	result, err := api.ListPage(ctx, query, actor)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}

	return agentInstanceListViews.result(view, result)
}

func nativeInstanceTarget(
	ctx context.Context,
	api *core.AgentInstanceAPI,
	actor workspaceaccess.ActorRef,
	id string,
	query agentinstance.ListQuery,
) (agentinstance.Instance, error) {
	if id != "" {
		target, err := api.Store.Get(ctx, id)
		if err == nil && query.IncludeArchived && target.WorkspaceID != query.WorkspaceID {
			return agentinstance.Instance{}, agentinstance.ErrNotFound
		}
		return target, err
	}
	var match agentinstance.Instance
	for {
		rows, err := api.Store.List(ctx, query)
		if err != nil {
			return agentinstance.Instance{}, err
		}
		for _, row := range rows {
			if err := api.Authority.Authorize(ctx, actor, row, nativeListAction); err != nil {
				if errors.Is(err, agentinstance.ErrForbidden) {
					continue
				}
				return agentinstance.Instance{}, err
			}
			if !query.IncludeArchived {
				return row, nil
			}
			if match.ID != "" {
				return agentinstance.Instance{}, nativeInputError(
					toolspkg.ToolIDAgentInstanceUnarchive,
					errors.New("multiple archives match. Specify an instance ID"),
				)
			}
			match = row
		}
		if len(rows) != query.Limit {
			if match.ID != "" {
				return match, nil
			}
			if query.IncludeArchived {
				query.IncludeArchived = false
				query.State, query.AfterID = "", ""
				continue
			}
			return agentinstance.Instance{}, agentinstance.ErrNotFound
		}
		query.AfterID = rows[len(rows)-1].ID
	}
}
