package terminal

import (
	"context"
	"strings"
)

// ApprovalInspection identifies a policy decision that needs a second check at launch.
const ApprovalInspection = "inspection"

// ClassifyExec preserves the irreversible command policy before the inspection catalog.
// Only the terminal service supplies roots after it resolves the workspace.
func ClassifyExec(request ExecRequest, roots []string, patterns [][]string) CommandClassification {
	argv := append([]string{strings.TrimSpace(request.Command)}, request.Args...)
	classification := ClassifyArgv(argv, nil)
	if classification.Reason != commandReasonApprovalRequired || len(roots) == 0 || request.Cwd == "" ||
		len(request.Env) != 0 || len(request.Credentials) != 0 {
		return classification
	}
	if ok, _ := ClassifyInspectionArgv(argv, request.Cwd, roots, patterns); ok {
		classification.Verdict = CommandVerdictAllowlisted
		classification.Reason = ApprovalInspection
	}
	return classification
}

// InspectExec uses the same bound worktree and profile as the terminal launch.
func (m *Service) InspectExec(ctx context.Context, request ExecRequest) bool {
	if m == nil || m.workspaces == nil || request.Actor.Kind != ActorKindAgent {
		return false
	}
	cwd, workspaceID, roots, release, err := m.resolveOpenWorkspace(
		ctx, request.WS, strings.TrimSpace(request.Worktree), request.Cwd, request.Actor.ProfileID, &request.Actor,
	)
	if err != nil {
		return false
	}
	defer releaseWorktreeNow(release)
	settings, err := m.settings(ctx, workspaceID, request.Actor.ProfileID)
	if err != nil {
		return false
	}
	request.Cwd = cwd
	return ClassifyExec(request, roots, settings.Inspection).Reason == ApprovalInspection
}

func terminalApprovalLabel(value string) string {
	switch strings.TrimSpace(value) {
	case ApprovalInspection:
		return string(CommandVerdictAllowlisted)
	case "approved_once", "approved_always", string(CommandVerdictAllowlisted), ApprovalOnSource:
		return strings.TrimSpace(value)
	default:
		return "none"
	}
}

// ExecScope returns the active directories for policy checks. Exec resolves them again before launch.
func (m *Service) ExecScope(ctx context.Context, request ExecRequest) (string, []string) {
	if m == nil || m.workspaces == nil || request.Actor.Kind != ActorKindAgent {
		return "", nil
	}
	cwd, _, roots, release, err := m.resolveOpenWorkspace(
		ctx,
		request.WS,
		strings.TrimSpace(request.Worktree),
		request.Cwd,
		request.Actor.ProfileID,
		&request.Actor,
	)
	if err != nil {
		return "", nil
	}
	releaseWorktreeNow(release)
	return cwd, roots
}
