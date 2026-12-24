package desktoprelay

import (
	"context"
	"encoding/json"

	"github.com/compozy/compozy/internal/browser"
)

const authRequestID = "requestId"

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
	raw, err := json.Marshal(map[string]any{authRequestID: e.RequestID, "request": map[string]string{"url": e.URL}})
	if err == nil {
		err = d.publishEventLocked(&Envelope{Type: envelopeCDPEvent, Method: "Fetch.authRequired", Params: raw})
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
	id, idOK := fields[authRequestID].(string)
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

// The reader orders expiry and document replacement with new challenges.
// The tab sees those changes in the same order as the original prompt.
func (d *Driver) receiveEventLocked(ctx context.Context, e *Envelope) error {
	var cancelID string
	switch {
	case e.Type == HTTPAuthEnd:
		if !d.relay.supports(CapabilityHTTPAuth) || e.RequestID == "" {
			d.relay.mu.Unlock()
			return denied()
		}
		if d.auth != e.RequestID {
			d.relay.mu.Unlock()
			return ErrStaleGuest
		}
		raw, err := json.Marshal(map[string]string{authRequestID: d.auth})
		if err != nil {
			d.relay.mu.Unlock()
			return err
		}
		d.auth = ""
		e = &Envelope{Method: browser.DesktopAuthEnded, Params: raw}
	case e.Method == "Fetch.authRequired" || e.Method == browser.DesktopAuthEnded:
		// Only the negotiated native frames can start or end a challenge.
		d.relay.mu.Unlock()
		return ErrStaleGuest
	case d.mainDocumentChangedLocked(e):
		cancelID, d.auth = d.auth, ""
	}
	err := d.publishEventLocked(e)
	detached := d.detached
	d.relay.mu.Unlock()
	if detached {
		return d.send(ctx, &Envelope{Type: envelopeRelease})
	}
	if cancelID != "" {
		return d.send(ctx, &Envelope{Type: HTTPAuthResponse, RequestID: cancelID, Accept: new(false)})
	}
	return err
}

func (d *Driver) mainDocumentChangedLocked(e *Envelope) bool {
	if e.Method != "Page.frameNavigated" || e.SessionID != "" {
		return false
	}
	var event struct {
		Frame *struct{ ParentID, LoaderID string }
	}
	if json.Unmarshal(e.Params, &event) != nil || event.Frame == nil || event.Frame.ParentID != "" {
		return false
	}
	loader := event.Frame.LoaderID
	changed := loader == "" || loader != d.documentLoader
	d.documentLoader = loader
	return changed
}
