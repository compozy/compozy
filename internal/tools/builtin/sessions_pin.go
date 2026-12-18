package builtin

import toolspkg "github.com/compozy/compozy/internal/tools"

func sessionPinDescriptor(pin bool) toolspkg.Descriptor {
	id, name, title := toolspkg.ToolIDSessionPin, "session_pin", "Pin Session"
	description := "Pin a session or an always-on main session. An existing pin keeps its position."
	if !pin {
		id, name, title = toolspkg.ToolIDSessionUnpin, "session_unpin", "Unpin Session"
		description = "Remove a session pin. The session keeps its folder and manual position."
	}
	descriptor := nativeDescriptor(
		id,
		name,
		title,
		description+" Use workspace @user for User scope. "+
			"A rotated session returns session_superseded with current_main_session_id.",
		scopedSessionInputSchema,
		toolspkg.RiskMutating,
		false,
		false,
		false,
		[]toolspkg.ToolsetID{
			toolspkg.ToolsetIDSessions,
		},
		[]string{sessionsSessionsKey, "pinned"},
		[]string{title, "session list"},
	)
	return withResultViews(descriptor, sessionRecordCompactOutputSchema, sessionStatusOutputSchema)
}
