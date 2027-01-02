// SPDX-License-Identifier: FSL-1.1-MIT

package push

import (
	"context"
	"strconv"
	"time"

	"github.com/compozy/compozy/internal/remoteproto"
)

// Message is one provider request.
type Message struct {
	DeviceID    remoteproto.DeviceID
	ExpiresAt   time.Time
	Token       string
	Environment string
	Kind        string
	EventID     string
	SessionID   string
	WorkspaceID string
	RequestID   string
	ComputerID  remoteproto.ComputerID
	GroupKey    string
	Seq         int64
	Silent      bool
	JWE         string
	// Computer names the computer in the generic title. It is empty when the title must not show a name.
	// The phone selects the words of the title in its own language and then decrypts the preview.
	Computer string
	// BeginDispatch records the notice attempt after preparation and before the HTTP request.
	BeginDispatch func(context.Context) error
}

// Old clients omit the delivery deadline. Keep their ten-minute delivery window.
func providerDeadline(now, requested time.Time) time.Time {
	if requested.IsZero() {
		return now.Add(OutboxLifetime)
	}
	maximum := now.Add(remoteproto.PushDeliveryLifetime)
	if requested.After(maximum) {
		return maximum
	}
	return requested
}

// Background reports a message that carries no visible alert (a resolved event).
func (m Message) Background() bool {
	return m.Kind == remoteproto.PushKindResolved
}

// Data returns the clear routing fields and the computer name. They never hold session content.
func (m Message) Data() map[string]string {
	data := map[string]string{
		"event_id": m.EventID, "kind": m.Kind, "session_id": m.SessionID, "workspace_id": m.WorkspaceID,
		"computer_id": string(m.ComputerID), "group_key": m.GroupKey, "seq": strconv.FormatInt(m.Seq, 10),
	}
	if m.DeviceID != "" {
		data["device_id"] = string(m.DeviceID)
	}
	if m.RequestID != "" {
		data["request_id"] = m.RequestID
	}
	if m.JWE != "" {
		data["jwe"] = m.JWE
	}
	if m.Silent {
		data["silent"] = "1"
	}
	if m.Computer != "" && !m.Background() {
		data["computer"] = m.Computer
	}
	return data
}

// Result is the provider answer for one message.
type Result struct {
	// DispatchError prevents a worker from sending or finishing a notice after it loses the claim.
	DispatchError error
	Accepted      bool
	// Retry marks a temporary failure (429, 5xx, network) that the outbox retries with backoff.
	Retry bool
	// Unregistered marks a token the provider no longer knows; the registration is deleted.
	Unregistered bool
	Code         string
}

// Sender delivers one message to APNs or FCM.
type Sender interface {
	Send(ctx context.Context, message Message) Result
}
