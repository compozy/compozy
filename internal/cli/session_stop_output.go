package cli

import "strconv"

func sessionStopBundle(result SessionStopRecord) outputBundle {
	keys := []string{
		automationSessionIDKey,
		cliOutputStateKey,
		"verified",
		"escalated",
		"stop_cause",
		"phase",
		"stopped_after",
		"attention",
	}
	values := []string{
		result.SessionID,
		string(result.State),
		strconv.FormatBool(result.Verified),
		strconv.FormatBool(result.Escalated),
		result.StopCause,
		string(result.Phase),
		result.StoppedAfter,
		result.Attention,
	}
	return outputBundle{
		jsonValue: result,
		human: func() (string, error) {
			return renderHumanSection("Session Stop", []keyValue{
				{Label: agentKernelSessionValue, Value: result.SessionID},
				{Label: authoredContextStateValue, Value: humanSessionState(string(result.State))},
				{Label: "Verified", Value: humanBool(result.Verified)},
				{Label: "Escalated", Value: humanBool(result.Escalated)},
				{Label: "Cause", Value: stringOrDash(humanLabel(result.StopCause))},
				{Label: "Phase", Value: stringOrDash(humanLabel(string(result.Phase)))},
				{Label: "Elapsed", Value: stringOrDash(humanDuration(result.StoppedAfter))},
				{Label: "Attention", Value: stringOrDash(humanLabel(result.Attention))},
			}), nil
		},
		toon: func() (string, error) { return renderToonObject("session_stop", keys, values), nil },
	}
}
