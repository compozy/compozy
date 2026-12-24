package desktoprelay

import (
	"context"
	"encoding/json"

	"github.com/compozy/compozy/internal/browser"
)

// Adapt the native challenge to the existing page dialog state machine.
// Only the answer on this transport can contain credentials.
func (d *Driver) receiveAuthLocked(ctx context.Context, e *Envelope) error {
	r := d.relay
	if !r.supports(CapabilityHTTPAuth) || e.RequestID == "" || e.URL == "" {
		r.mu.Unlock()
		return denied()
	}
	if d.auth == e.RequestID {
		r.mu.Unlock()
		return nil
	}
	if d.auth != "" || len(d.events) == 0 {
		r.mu.Unlock()
		return d.send(ctx, &Envelope{Type: HTTPAuthResponse, RequestID: e.RequestID, Accept: new(false)})
	}
	d.auth = e.RequestID
	raw, err := json.Marshal(map[string]any{"requestId": e.RequestID, "request": map[string]string{"url": e.URL}})
	if err == nil {
		err = d.handleLocked(&Envelope{Type: envelopeCDPEvent, Method: "Fetch.authRequired", Params: raw})
	}
	detached := d.detached
	r.mu.Unlock()
	if detached {
		return d.send(ctx, &Envelope{Type: envelopeRelease})
	}
	return err
}

func (d *Driver) answerAuth(ctx context.Context, epoch uint64, params any) error {
	fields, ok := params.(map[string]any)
	if !ok || !d.relay.supports(CapabilityHTTPAuth) {
		return denied()
	}
	id, idOK := fields["requestId"].(string)
	response, ok := fields["authChallengeResponse"].(map[string]string)
	if !idOK || id == "" || !ok {
		return denied()
	}
	d.relay.mu.Lock()
	if d.auth != id || d.detached || epoch != 0 && (d.epoch != epoch || d.fence != nil) {
		d.relay.mu.Unlock()
		return reject(browser.ErrorCodeStaleRef)
	}
	d.auth = ""
	d.relay.mu.Unlock()
	accept := response["response"] == "ProvideCredentials"
	frame := Envelope{Type: HTTPAuthResponse, RequestID: id, Accept: &accept}
	if accept {
		frame.Username = response["username"]
		frame.Password = response["password"]
	}
	return d.send(ctx, &frame)
}
