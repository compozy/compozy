// Package driver defines the common event delivery policy for browser drivers.
package driver

// Keep capacity for guard decisions, input fences and document changes.
// Network start and completion events must stay paired.
func DiscardTelemetry(method string, queued, capacity int) bool {
	if queued < capacity/2 {
		return false
	}
	switch method {
	case "Runtime.consoleAPICalled", "Network.dataReceived", "Network.requestWillBeSentExtraInfo",
		"Network.responseReceivedExtraInfo", "Page.lifecycleEvent", "Network.resourceChangedPriority":
		return true
	}
	return false
}
