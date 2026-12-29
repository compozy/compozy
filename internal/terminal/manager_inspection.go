package terminal

import (
	"context"
	"strings"
)

// ApprovalInspection identifies a policy decision that needs a second check at launch.
const ApprovalInspection = "inspection"

// ClassifyExec preserves the irreversible command policy before the inspection catalog.
// Only the terminal service supplies settings after it resolves the workspace.
func ClassifyExec(request ExecRequest, settings *Settings) CommandClassification {
	argv := append([]string{strings.TrimSpace(request.Command)}, request.Args...)
	classification := ClassifyArgv(argv, nil)
	if classification.Reason != commandReasonApprovalRequired || settings == nil || request.Cwd == "" ||
		len(request.Env) != 0 || len(request.Credentials) != 0 {
		return classification
	}
	if ok, _ := ClassifyInspectionArgv(argv, request.Cwd, []string{request.Cwd}, settings.Inspection); ok {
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
	cwd, err := m.CredentialCwd(ctx, request.WS, request.Worktree, request.Cwd, request.Actor)
	if err != nil {
		return false
	}
	settings, err := m.settings(ctx, request.WS, request.Actor.ProfileID)
	if err != nil {
		return false
	}
	request.Cwd = cwd
	return ClassifyExec(request, &settings).Reason == ApprovalInspection
}

func terminalApprovalLabel(value string) string {
	switch strings.TrimSpace(value) {
	case ApprovalInspection:
		return "allowlisted"
	case "approved_once", "approved_always", "allowlisted", ApprovalOnSource:
		return strings.TrimSpace(value)
	default:
		return "none"
	}
}
