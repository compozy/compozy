package daemon

import (
	"context"
	"errors"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

func (n *daemonNativeTools) authorizeNativeInstanceApproval(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
	input nativeInstanceInput,
	action string,
) error {
	if !scope.Operator &&
		(action == "create" || action == "archive" || action == nativeInstanceActionUnarchive ||
			(action == nativeInstanceActionCheck && input.Mode == heartbeat.CheckModeRun)) &&
		!req.ApprovalGranted {
		approved := false
		if n.deps.Sessions != nil {
			info, err := n.deps.Sessions.Status(ctx, scope.SessionID)
			if err != nil {
				return err
			}
			approved = info != nil && info.EffectivePermissions == string(toolspkg.PermissionModeApproveAll)
		}
		if !approved {
			return toolspkg.NewToolError(
				toolspkg.ErrorCodeApprovalRequired,
				req.ToolID,
				"instance operation requires operator approval",
				toolspkg.ErrToolApprovalRequired,
				toolspkg.ReasonApprovalRequired,
			)
		}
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
	return agentInstanceCreateViews.result(req.View, payload)
}

func validateNativeUnarchive(scope toolspkg.Scope, input *nativeInstanceInput) error {
	if scope.AllProfiles || input.AllWorkspaces || input.DryRun || (input.Agent == "" && input.ID == "") {
		return nativeInputError(toolspkg.ToolIDAgentInstanceUnarchive,
			errors.New("specify one agent or instance in one profile and workspace without dry_run"))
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
	if input.Limit == 0 {
		input.Limit = 50
	}
	if input.Limit < 1 || input.Limit > 100 {
		return agentinstance.ListQuery{}, errors.New("limit must be from 1 to 100")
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
		decision, err := n.deps.WorkspaceAccess.Authorize(
			ctx,
			workspaceaccess.Request{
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
	if (action == "away" || action == "mark_seen" || action == nativeInstanceActionClearMain) && !scope.Operator {
		return agentinstance.ErrForbidden
	}
	// Native instance tools bypass UpdateAgentInstance: turning skill auto-approve on is refused to
	// every non-operator scope before the verb mapping and the setter.
	if action == nativeInstanceActionSkillAutoApprove && input.Enabled != nil && *input.Enabled && !scope.Operator {
		return agentinstance.ErrSkillAutoApproveOperatorOnly
	}
	verb, err := nativeInstanceAuthorityVerb(input, action)
	if err != nil {
		return err
	}
	if err := api.Authority.Authorize(ctx, actor, instance, verb); err != nil {
		return err
	}
	if !scope.Operator {
		if n.deps.WorkspaceAccess == nil {
			return agentinstance.ErrWorkspaceAccessDenied
		}
		decision, accessErr := n.deps.WorkspaceAccess.Authorize(
			ctx,
			workspaceaccess.Request{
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
	}
	return nil
}

func nativeInstanceReadOnly(verb, action string) bool {
	return verb == "check_dry_run" || verb == "occurrence" || action == nativeInstanceActionReports ||
		action == nativeInstanceActionGet ||
		action == nativeInstanceActionCheckIns
}

// nativeInstanceAuthorityVerb maps a native instance action to the authority verb it must hold.
func nativeInstanceAuthorityVerb(input nativeInstanceInput, action string) (string, error) {
	switch {
	case action == nativeInstanceActionGet || action == nativeInstanceActionCheckIns:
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
