package tools

// RepeatGate checks the final input before approval and observes only dispatched results.
type RepeatGate func(Scope, CallRequest) (func(ToolResult, error), error)

func WithRepeatGate(gate RepeatGate) RegistryOption {
	return func(r *RuntimeRegistry) { r.repeatGate = gate }
}
