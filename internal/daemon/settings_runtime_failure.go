package daemon

import (
	"github.com/compozy/compozy/internal/diagnosticcontract"
	"github.com/compozy/compozy/internal/diagnostics"
	settingspkg "github.com/compozy/compozy/internal/settings"
)

func configApplyFailure(
	subsystem string,
	summary string,
	err error,
) settingspkg.ApplyFailure {
	return configApplyFailureMessage(subsystem, summary, err.Error())
}

func configApplyFailureMessage(subsystem, summary, message string) settingspkg.ApplyFailure {
	return settingspkg.ApplyFailure{
		Subsystem: subsystem,
		Diagnostic: diagnostics.NewItem(diagnostics.ItemSpec{
			ID:            "config.apply." + subsystem + "_sync_failed",
			Code:          diagnosticcontract.CodeConfigPartialFailure,
			Category:      diagnosticcontract.CategoryConfig,
			Title:         summary,
			Message:       diagnostics.RedactAndBound(message, 1024),
			Severity:      diagnosticcontract.SeverityError,
			DataFreshness: diagnosticcontract.FreshnessLive,
		},
			diagnostics.WithSuggestedCommand("compozy config reload"),
		),
	}
}
