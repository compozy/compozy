// Package driver defines the common event delivery policy for browser drivers.
package driver

import "log/slog"

// DefaultEventCapacity holds one burst while the worker handles earlier requests.
const DefaultEventCapacity = 256

// EventCapacity reserves room for both telemetry and required page events.
func EventCapacity(configured int) int {
	if configured < 2 {
		return DefaultEventCapacity
	}
	return configured
}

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
