package daemon

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/credential"
	terminalpkg "github.com/compozy/compozy/internal/terminal"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

func (n *daemonNativeTools) terminalExec(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input terminalExecInput
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	manager, actor, workspaceID, err := n.nativeTerminalContext(
		ctx,
		scope,
		req,
		nativeTerminalTarget{workspace: input.Workspace},
	)
	if err != nil {
		return toolspkg.ToolResult{}, terminalToolError(req.ToolID, err)
	}
	if input.Worktree != "" && strings.TrimSpace(input.Worktree) == "" {
		return toolspkg.ToolResult{}, nativeRequiredInputError(req.ToolID, "worktree")
	}
	if scope.RemoteCaller != nil && len(input.Credentials) > 0 {
		return toolspkg.ToolResult{}, terminalToolError(req.ToolID, credential.ErrRemoteUnsupported)
	}
	req.WorkspaceID = workspaceID
	execution := input.execRequest()
	execution.WS, execution.Actor = workspaceID, actor
	if err := execution.ValidateRestartable(); err != nil {
		return toolspkg.ToolResult{}, terminalToolError(req.ToolID, err)
	}
	classification := terminalpkg.ClassifyExec(execution, nil, nil)
	approval, err := n.authorizeNativeTerminalExec(ctx, scope, req, classification)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	execution.Approval = approval
	result, err := manager.Exec(ctx, execution)
	if err != nil {
		return toolspkg.ToolResult{}, terminalToolError(req.ToolID, err)
	}
	return untrustedTerminalResult(struct {
		*terminalpkg.ExecResult
		Run         int    `json:"run"`
		WorkspaceID string `json:"workspace_id"`
	}{result, 1, workspaceID}, terminalExecPreview(result))
}

func (n *daemonNativeTools) terminalOpen(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input terminalOpenInput
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	manager, actor, workspaceID, err := n.nativeTerminalContext(
		ctx,
		scope,
		req,
		nativeTerminalTarget{workspace: input.Workspace},
	)
	if err != nil {
		return toolspkg.ToolResult{}, terminalToolError(req.ToolID, err)
	}
	if input.Worktree != "" && strings.TrimSpace(input.Worktree) == "" {
		return toolspkg.ToolResult{}, nativeRequiredInputError(req.ToolID, "worktree")
	}
	handle, err := manager.Open(ctx, terminalpkg.OpenRequest{
		WS: workspaceID, Worktree: strings.TrimSpace(input.Worktree), Cwd: input.Cwd,
		Shell: input.Shell, Title: input.Title, Cols: input.Cols, Rows: input.Rows, Actor: actor,
	})
	if err != nil {
		return toolspkg.ToolResult{}, terminalToolError(req.ToolID, err)
	}
	return untrustedTerminalResult(
		map[string]any{"terminal_id": handle.Info().ID, "run": max(1, handle.Info().Run)},
		"interactive terminal opened",
	)
}

func terminalExecPreview(result *terminalpkg.ExecResult) string {
	if result != nil && result.StillRunning && result.TerminalID != nil {
		return fmt.Sprintf("terminal command still running in %s", *result.TerminalID)
	}
	if result != nil && result.BackgroundCleanupFailed {
		return "terminal command ended with incomplete background cleanup"
	}
	if result != nil && result.BackgroundProcessesStopped {
		return "terminal command completed and stopped background processes"
	}
	return "terminal command completed"
}

func (n *daemonNativeTools) authorizeNativeTerminalExec(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
	classification terminalpkg.CommandClassification,
) (string, error) {
	if classification.Verdict == terminalpkg.CommandVerdictDenied {
		return "", toolspkg.NewToolError(
			toolspkg.ErrorCodeDenied,
			req.ToolID,
			"irreversible terminal command refused by policy",
			fmt.Errorf("terminal command denied by policy: %w", terminalpkg.ErrPolicyDenied),
			toolspkg.ReasonPolicyDenied,
		)
	}
	if strings.TrimSpace(req.ApprovalLabel) == terminalpkg.ApprovalOnSource &&
		(scope.RemoteCaller == nil || scope.RemoteCaller.VerifiedAt.IsZero()) {
		req.ApprovalGranted = false
		req.ApprovalLabel = ""
	}
	if req.ApprovalGranted {
		if label := strings.TrimSpace(req.ApprovalLabel); label != "" {
			return label, nil
		}
		return toolApprovalApprovedOnceLabel, nil
	}
	if strings.TrimSpace(req.ApprovalToken) != "" {
		return toolApprovalApprovedOnceLabel, nil
	}
	if n != nil && n.deps != nil && n.deps.TerminalExecApprover != nil {
		label, err := n.deps.TerminalExecApprover.ApproveTerminalExec(ctx, scope, req)
		if err != nil {
			if errors.Is(err, errToolApprovalRejected) {
				return "", terminalToolError(req.ToolID, &terminalpkg.Error{
					Code: terminalpkg.ErrorCodeApprovalRejected, Message: "terminal command approval was rejected",
					Err: terminalpkg.ErrApprovalRejected,
				})
			}
			return "", err
		}
		return label, nil
	}
	return "", toolspkg.NewToolError(
		toolspkg.ErrorCodeApprovalRequired,
		req.ToolID,
		"terminal command requires operator approval",
		toolspkg.ErrToolApprovalRequired,
		toolspkg.ReasonApprovalRequired,
	)
}

func (input terminalExecInput) execRequest() terminalpkg.ExecRequest {
	return terminalpkg.ExecRequest{
		Restartable: input.Restartable, Ready: input.Ready,
		Credentials: input.Credentials, Worktree: strings.TrimSpace(input.Worktree),
		Command: input.Command, Args: input.Args, Cwd: input.Cwd, Env: input.Env,
		YieldMs: input.YieldMS, Visible: input.Visible, Output: input.Output,
	}
}
