// Package driver defines the common event delivery policy for browser drivers.
package driver

import "log/slog"

// Keep capacity for guard decisions, input fences and document changes.
// Network start and completion events must stay paired.
func DiscardTelemetry(method string, queued, capacity int) bool {
	if queued < capacity/2 {
		return false
	}
	switch method {
	case "Runtime.exceptionThrown",
		"Log.entryAdded",
		"Runtime.consoleAPICalled",
		"Network.dataReceived",
		"Network.requestWillBeSentExtraInfo",
		"Network.responseReceivedExtraInfo",
		"Page.lifecycleEvent",
		"Network.resourceChangedPriority":
		return true
	}
	return false
}

// Log the first drop and each doubling so a congested subscriber cannot flood the log.
func LogTelemetryDrop(runtime string, total uint64) {
	if total != 0 && total&(total-1) == 0 {
		slog.Debug("Dropped browser telemetry.", "runtime", runtime, "dropped_telemetry", total)
	}
}
