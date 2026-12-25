package cli

import (
	"strconv"
	"strings"
	"time"
)

func runtimeRestartRows(rows []keyValue, status *DaemonStatus) []keyValue {
	info := status.RuntimeRestart
	if info == nil {
		return rows
	}
	step := humanLabel("Reinstall the runtime before you restart the daemon.")
	if info.ReplacementAvailable {
		step = "compozy daemon restart"
		if info.InstalledVersion != "" {
			step = info.InstalledVersion + " · " + step
		}
	}
	return append(rows, keyValue{Label: "Restart needed", Value: step})
}

func runtimeRestartFields(labels, values []string, status *DaemonStatus) ([]string, []string) {
	if info := status.RuntimeRestart; info != nil {
		labels = append(labels, "restart_needed", "replacement_available", "installed_version")
		values = append(values, "true", strconv.FormatBool(info.ReplacementAvailable), info.InstalledVersion)
	}
	return labels, values
}

func daemonStatusBundle(status DaemonStatus, now func() time.Time) outputBundle {
	return outputBundle{
		jsonValue: status,
		human: func() (string, error) {
			rows := []keyValue{
				{Label: daemonStatusValue, Value: stringOrDash(humanRuntimeState(status.Status))},
				{Label: cliPIDValue, Value: intOrDash(status.PID)},
				{Label: daemonStartedValue, Value: stringOrDash(humanTime(status.StartedAt))},
				{Label: cliUptimeValue, Value: stringOrDash(formatAge(now, status.StartedAt))},
				{Label: "Socket", Value: stringOrDash(status.Socket)},
				{
					Label: "HTTP",
					Value: stringOrDash(strings.TrimSpace(status.HTTPHost) + ":" + intOrDash(status.HTTPPort)),
				},
				{Label: "Active Sessions", Value: OutputHuman.count(status.ActiveSessions)},
				{Label: "Total Sessions", Value: OutputHuman.count(status.TotalSessions)},
				{Label: versionValue, Value: stringOrDash(status.Version)},
			}
			if status.KeepAwakeActive != nil {
				rows = append(rows, keyValue{Label: "Keep Awake Active", Value: humanBool(*status.KeepAwakeActive)})
			}
			return renderHumanSection("Daemon", runtimeRestartRows(rows, &status)), nil
		},
		toon: func() (string, error) {
			labels := []string{
				daemonStatusKey,
				cliPIDKey,
				daemonStartedAtKey,
				"uptime",
				"socket",
				"http_host",
				"http_port",
				"active_sessions",
				"total_sessions",
				versionKey,
			}
			values := []string{
				status.Status,
				strconv.Itoa(status.PID),
				formatTime(status.StartedAt),
				formatAge(now, status.StartedAt),
				status.Socket,
				status.HTTPHost,
				strconv.Itoa(status.HTTPPort),
				strconv.Itoa(status.ActiveSessions),
				strconv.Itoa(status.TotalSessions),
				status.Version,
			}

			if status.KeepAwakeActive != nil {
				labels = append(labels, "keep_awake_active")
				values = append(values, strconv.FormatBool(*status.KeepAwakeActive))
			}
			labels, values = runtimeRestartFields(labels, values, &status)
			return renderToonObject(daemonDaemonKey, labels, values), nil
		},
	}
}
