package daemon

import (
	"cmp"
	"context"
	"errors"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

const nativeSubagentIDKey = "subagent_id"

type nativeSubagentMutationInput struct {
	SubagentID   string                        `json:"subagent_id"`
	Workspace    string                        `json:"workspace"`
	Title        string                        `json:"title"`
	WithChildren bool                          `json:"with_children"`
	Processes    contract.SessionProcessPolicy `json:"processes"`
}

func (n *daemonNativeTools) subagentMutation(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input nativeSubagentMutationInput
	if err := decodeNativeInput(req, &input); err != nil {
		return subagentInputFailure(err)
	}
	id := strings.TrimSpace(input.SubagentID)
	if id == "" {
		return subagentInvalidResult("subagent_id is required.")
	}
	service := n.subagentService()
	if service == nil {
		return toolspkg.ToolResult{}, nativeUnavailableError(req.ToolID, "subagent service is unavailable")
	}
	actor, workspace, err := n.subagentMutationScope(ctx, scope, req, &input, service)
	if err != nil {
		return subagentFailure(err, id)
	}
	switch req.ToolID {
	case toolspkg.ToolIDSubagentDelete:
		return n.deleteNativeSubagent(ctx, service, actor, workspace, id, &input)
	case toolspkg.ToolIDSubagentRename:
		row, err := service.Rename(ctx, actor, workspace, id, input.Title)
		return subagentLifecycleResult(&row, id, err)
	case toolspkg.ToolIDSubagentUnarchive, toolspkg.ToolIDSubagentArchive:
		row, err := service.SetArchived(ctx, actor, workspace, id, req.ToolID == toolspkg.ToolIDSubagentArchive)
		return subagentLifecycleResult(&row, id, err)
	default:
		return subagentInvalidResult("Unknown subagent action.")
	}
}

func (n *daemonNativeTools) deleteNativeSubagent(
	ctx context.Context, service session.SubagentService, actor session.SubagentActor,
	workspace, id string, input *nativeSubagentMutationInput,
) (toolspkg.ToolResult, error) {
	policy := input.Processes
	if input.WithChildren || policy != "" {
		if err := n.prepareSessionProcessPolicy(ctx, toolspkg.ToolIDSubagentDelete, policy); err != nil {
			return toolspkg.ToolResult{}, err
		}
	}
	opts := session.SubagentDeleteOptions{WithChildren: input.WithChildren}
	if policy == contract.SessionProcessesTerminate {
		opts.BeforeDelete = func(ctx context.Context, info *session.Info) error {
			return n.finishSessionProcessPolicy(ctx, policy, info)
		}
		opts.ContinueCleanup = func(id string, err error) { n.continueSessionProcessCleanup(id, policy, err) }
	}
	if err := service.Delete(ctx, actor, workspace, id, opts); err != nil {
		return subagentFailure(err, id)
	}
	return structuredResult(map[string]any{nativeSubagentIDKey: id, "deleted": true}, id)
}

func (n *daemonNativeTools) subagentMutationScope(
	ctx context.Context, scope toolspkg.Scope, req toolspkg.CallRequest,
	input *nativeSubagentMutationInput, service session.SubagentService,
) (session.SubagentActor, string, error) {
	if scope.HumanOperator() {
		return n.subagentOperatorScope(ctx, scope, req.ToolID, input, service)
	}
	caller, err := n.subagentCaller(ctx, scope, req)
	if err != nil {
		return session.SubagentActor{}, "", err
	}
	if strings.TrimSpace(input.Workspace) != "" {
		workspace, err := n.nativeWorkspaceID(ctx, req.ToolID, input.Workspace, scope)
		if err != nil {
			return session.SubagentActor{}, "", err
		}
		if workspace != caller.WorkspaceID {
			return session.SubagentActor{}, "", session.ErrSubagentNotFound
		}
	}
	return session.SubagentActor{Kind: session.SubagentActorAgent, ID: caller.SessionID, Caller: &caller},
		caller.WorkspaceID, nil
}

func (n *daemonNativeTools) subagentOperatorScope(
	ctx context.Context, scope toolspkg.Scope, toolID toolspkg.ToolID,
	input *nativeSubagentMutationInput, service session.SubagentService,
) (session.SubagentActor, string, error) {
	workspace, err := n.nativeWorkspaceID(ctx, toolID, input.Workspace, scope)
	if err != nil {
		return session.SubagentActor{}, "", err
	}
	row, err := service.Get(ctx, workspace, strings.TrimSpace(input.SubagentID))
	if err != nil {
		return session.SubagentActor{}, "", err
	}
	parent, err := sessionInWorkspace(ctx, n.deps.Sessions, workspace, row.ParentSessionID)
	if errors.Is(err, session.ErrSessionNotFound) || errors.Is(err, errSessionOutsideWorkspace) {
		return session.SubagentActor{}, "", session.ErrSubagentNotFound
	}
	if err != nil {
		return session.SubagentActor{}, "", err
	}
	if row.WorkspaceID != workspace ||
		cmp.Or(parent.ProfileID, store.DefaultProfileID) != cmp.Or(scope.ProfileID, store.DefaultProfileID) {
		return session.SubagentActor{}, "", session.ErrSubagentNotFound
	}
	return session.SubagentActor{Kind: session.SubagentActorOperator}, workspace, nil
}

func subagentLifecycleResult(row *session.Subagent, id string, err error) (toolspkg.ToolResult, error) {
	if err != nil {
		return subagentFailure(err, id)
	}
	return structuredResult(map[string]any{
		nativeSubagentIDKey: row.ID,
		"child_session_id":  row.ChildSessionID,
		"title":             row.Title,
		"archived_at":       row.ArchivedAt,
	}, row.ID)
}

var subagentMutationConflicts = [...]struct {
	cause error
	code  toolspkg.ErrorCode
}{
	{store.ErrSubagentArchiveRequiresSettled, toolspkg.ErrorCodeSubagentArchiveRequiresSettled},
	{store.ErrSubagentUnarchiveParentArchived, toolspkg.ErrorCodeSubagentUnarchiveParentArchived},
	{store.ErrSubagentNotArchivable, toolspkg.ErrorCodeSubagentNotArchivable},
	{store.ErrSubagentNotRenamable, toolspkg.ErrorCodeSubagentNotRenamable},
	{session.ErrSubagentNotDeletable, toolspkg.ErrorCodeSubagentNotDeletable},
}

func subagentMutationConflict(err error) (toolspkg.ErrorCode, string) {
	for _, conflict := range subagentMutationConflicts {
		if errors.Is(err, conflict.cause) {
			return conflict.code, conflict.cause.Error()
		}
	}
	return "", ""
}
