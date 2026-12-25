package mobilepush

import (
	"context"

	"github.com/compozy/compozy/internal/remoteproto"
)

// Status reports the push settings, the phones that this computer notifies now, and the last send.
func (e *Emitter) Status(ctx context.Context) remoteproto.PushStatus {
	e.mu.Lock()
	status := remoteproto.PushStatus{
		Enabled: e.config.Enabled, Preview: e.config.Preview,
		LastStage: e.last.stage, LastPlatform: e.last.platform,
	}
	for _, item := range e.pending {
		// An event that waits for the route or the access confirmation is not a failed send.
		if item.failure != "" {
			status.Backlog++
		}
	}
	if !e.last.at.IsZero() {
		status.LastEventAt = new(e.last.at)
	}
	if e.lastError != nil {
		status.LastError = new(*e.lastError)
	}
	e.mu.Unlock()

	// Without a route, a confirmed access, or a readable approval no phone is notified, which is what zero says.
	recipients, err := e.eligibility.Recipients(ctx, e.now())
	if err != nil {
		return status
	}
	status.Recipients = len(recipients)
	for _, recipient := range recipients {
		if recipient.PushKey == nil {
			status.Unattested++
		}
	}
	return status
}
