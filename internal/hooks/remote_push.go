package hooks

import (
	"context"
	"strings"
)

const (
	HookRemotePushSent   HookEvent = "remote.push.sent"
	HookRemotePushFailed HookEvent = "remote.push.failed"

	HookEventFamilyRemote HookEventFamily = "remote"
)

func remotePushHookEventDefinitions() []hookEventDefinition {
	return []hookEventDefinition{
		{event: HookRemotePushSent, family: HookEventFamilyRemote},
		{event: HookRemotePushFailed, family: HookEventFamilyRemote},
	}
}

func remotePushHookEventDescriptors() map[HookEvent]EventDescriptor {
	out := make(map[HookEvent]EventDescriptor, 2)
	for _, def := range remotePushHookEventDefinitions() {
		out[def.event] = EventDescriptor{
			Event: def.event, Family: def.family, SyncEligible: false,
			PayloadSchema: "RemotePushPayload", PatchSchema: "RemotePushObservationPatch",
		}
	}
	return out
}

// RemotePushPayload reports one phone notification relay. It never carries session or request text.
type RemotePushPayload struct {
	PayloadBase
	EventID     string `json:"event_id"`
	Kind        string `json:"kind"`
	ProfileID   string `json:"profile_id,omitempty"`
	SessionID   string `json:"session_id"`
	DeviceCount int    `json:"device_count"`
	State       string `json:"state"`
	Reason      string `json:"reason,omitempty"`
}

// HookProfileID returns the owner of the session used to isolate profile-scoped declarations.
func (p RemotePushPayload) HookProfileID() string { return strings.TrimSpace(p.ProfileID) }

type RemotePushObservationPatch struct{}

func matchRemotePush(HookMatcher, RemotePushPayload) bool {
	return true
}

func (h *Hooks) dispatchRemotePush(
	ctx context.Context, event HookEvent, payload RemotePushPayload,
) (RemotePushPayload, error) {
	payload.Event = event
	return h.executeDispatch(ctx, event, payload, dispatchConfig[RemotePushPayload, RemotePushObservationPatch]{
		match: matchRemotePush,
		apply: applyNoop[RemotePushPayload, RemotePushObservationPatch],
	})
}

// DispatchRemotePushSent fires after the cloud stores the notification for at least one phone.
func (h *Hooks) DispatchRemotePushSent(ctx context.Context, payload RemotePushPayload) (RemotePushPayload, error) {
	return h.dispatchRemotePush(ctx, HookRemotePushSent, payload)
}

// DispatchRemotePushFailed fires when the computer stops retrying a notification.
func (h *Hooks) DispatchRemotePushFailed(ctx context.Context, payload RemotePushPayload) (RemotePushPayload, error) {
	return h.dispatchRemotePush(ctx, HookRemotePushFailed, payload)
}
