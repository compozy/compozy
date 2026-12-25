package core

import (
	"fmt"

	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/diagnostics"
)

const loopExecutionHealthDiagnosticID = "doctor.loop_executions.health"

func loopExecutionDiagnosticItem(status contract.LoopExecutionHealthPayload) contract.DiagnosticItem {
	if len(status.StuckExecutions) > 0 {
		return diagnostics.NewItem(diagnostics.ItemSpec{
			ID:            loopExecutionHealthDiagnosticID,
			Code:          contract.CodeTaskRunStuck,
			Category:      contract.CategoryTask,
			Title:         "Loop executions are stuck",
			Message:       "One or more Loop executions exceeded the configured health threshold.",
			Severity:      contract.SeverityWarn,
			DataFreshness: contract.FreshnessLive,
		},
			diagnostics.WithEvidence(map[string]any{"stuck_executions": len(status.StuckExecutions)}),
		)
	}
	if status.ActiveOrphanExecutions > 0 {
		return diagnostics.NewItem(diagnostics.ItemSpec{
			ID:            loopExecutionHealthDiagnosticID,
			Code:          contract.CodeTaskRunOrphan,
			Category:      contract.CategoryTask,
			Title:         "Loop executions are orphaned",
			Message:       "One or more active Loop executions no longer have a valid owner.",
			Severity:      contract.SeverityWarn,
			DataFreshness: contract.FreshnessLive,
		},
			diagnostics.WithEvidence(map[string]any{"active_orphan_executions": status.ActiveOrphanExecutions}),
		)
	}
	return diagnostics.NewItem(diagnostics.ItemSpec{
		ID:            loopExecutionHealthDiagnosticID,
		Code:          contract.CodeSchedulerReady,
		Category:      contract.CategoryTask,
		Title:         "Loop execution health is ready",
		Message:       "Loop execution queue health has no stuck or orphaned active executions.",
		Severity:      contract.SeverityOK,
		DataFreshness: contract.FreshnessLive,
	},
		diagnostics.WithEvidence(map[string]any{"queue_depth": status.QueueDepthTotal}),
	)
}

func providerDiagnosticItem(status *contract.ProviderStatusPayload) contract.DiagnosticItem {
	severity, code := providerDiagnosticSeverityAndCode(status.State)
	message := strings.TrimSpace(status.Message)
	switch {
	case message == "":
		message = fmt.Sprintf("Provider %q auth state is %q.", status.Name, status.State)
	case severity != contract.SeverityOK:
		message = fmt.Sprintf("Provider %q: %s", status.Name, message)
	}
	title, command := "Provider auth is ready", ""
	if severity != contract.SeverityOK {
		title, command = "Provider auth needs attention", "compozy provider auth status "+status.Name
		if status.Login.RecommendedAction == contract.ProviderRecommendedActionLogin {
			command = "compozy provider auth login " + status.Name
		}
		switch {
		case status.Unverified:
			severity, title = contract.SeverityInfo, "Sign-in not checked"
		case !status.InUse:
			severity, title = contract.SeverityInfo, unusedProviderTitle(status.State)
		}
	}
	return diagnostics.NewItem(diagnostics.ItemSpec{
		ID:            "doctor.provider." + status.Name,
		Code:          code,
		Category:      contract.CategoryProvider,
		Title:         title,
		Message:       message,
		Severity:      severity,
		DataFreshness: contract.FreshnessLive,
	},
		diagnostics.WithEvidence(map[string]any{
			"provider":           status.Name,
			"state":              status.State,
			"mode":               status.Mode,
			"in_use":             status.InUse,
			"unverified":         status.Unverified,
			"recommended_action": status.Login.RecommendedAction,
		}),
		diagnostics.WithSuggestedCommand(command),
	)
}

func unusedProviderTitle(state string) string {
	switch strings.TrimSpace(state) {
	case contract.ProviderAuthStateMissingCLI,
		contract.ProviderAuthStateMissingCredential,
		contract.ProviderAuthStateNeedsLogin:
		return "Not set up"
	default:
		return "Not ready, and not in use"
	}
}

func providerDiagnosticSeverityAndCode(state string) (string, string) {
	switch strings.TrimSpace(state) {
	case contract.ProviderAuthStateAuthenticated, contract.ProviderAuthStateNone:
		return contract.SeverityOK, contract.CodeProviderAuthenticated
	case contract.ProviderAuthStateNeedsLogin:
		return contract.SeverityWarn, contract.CodeProviderNotAuthenticated
	case contract.ProviderAuthStateMissingCLI:
		return contract.SeverityError, contract.CodeProviderCLIMissing
	case contract.ProviderAuthStateMissingCredential:
		return contract.SeverityError, contract.CodeProviderCredentialUnresolved
	case contract.ProviderAuthStatePermissionDenied:
		return contract.SeverityError, contract.CodeProviderPermissionDenied
	case contract.ProviderAuthStateRateLimited:
		return contract.SeverityWarn, contract.CodeProviderRateLimited
	case contract.ProviderAuthStateTransient:
		return contract.SeverityWarn, contract.CodeProviderTransientFailure
	default:
		return contract.SeverityWarn, contract.CodeProviderClassificationUnknown
	}
}
