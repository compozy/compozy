package cli

import (
	"fmt"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	automationpkg "github.com/compozy/compozy/internal/automation"
)

const (
	lastRunLabel        = "Last Run"
	lastRunStatusKey    = "last_run_status"
	lastRunStartedAtKey = "last_run_started_at"
)

func formatAutomationLastRun(run *contract.AutomationLastRunPayload, now func() time.Time) string {
	if run == nil {
		return "—"
	}
	status := string(run.Status)
	if run.Status == automationpkg.RunCancelled && run.SkipReason != "" {
		status = cliSkippedKey
		if run.SkipReason == automationpkg.SchedulerSkipReasonGraceExceeded {
			status = "missed"
		}
	}
	status = humanAutomationValue(status)
	if run.StartedAt == nil {
		return status
	}
	return fmt.Sprintf(humanLabel("%s %s ago"), status, formatAge(now, *run.StartedAt))
}

func automationLastRunStatus(run *contract.AutomationLastRunPayload) string {
	if run == nil {
		return ""
	}
	return string(run.Status)
}

func automationLastRunStartedAt(run *contract.AutomationLastRunPayload) string {
	if run == nil {
		return ""
	}
	return formatOptionalTime(run.StartedAt)
}
