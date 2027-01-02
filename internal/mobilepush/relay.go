package mobilepush

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/remoteproto"
)

const (
	codeCloudUnreachable = "cloud_unreachable"
	codeSendFailed       = "push_send_failed"
	codeInvalidRequest   = "invalid_request"
)

var errNoRecipients = errors.New("mobilepush: no phone receives this event")

// RelayError is a refused or failed relay call. Status 0 means that no response arrived.
type RelayError struct {
	Status int
	Code   string
	Err    error
}

func (e *RelayError) Error() string {
	if e.Code != "" {
		return "mobilepush: relay: " + e.Code
	}
	return "mobilepush: relay status " + strconv.Itoa(e.Status)
}

func (e *RelayError) Unwrap() error { return e.Err }

func (e *RelayError) temporary() bool {
	return e.Status == 0 || e.Status == http.StatusTooManyRequests || e.Status >= http.StatusInternalServerError
}

// retryable keeps an event after a temporary relay failure or a local read that can succeed later. Only an
// answer that refuses the request itself is final.
func retryable(err error) bool {
	if failure, ok := errors.AsType[*RelayError](err); ok {
		return failure.temporary()
	}
	return true
}

// describe maps a failure to the public status error. It never includes the error text, which can name a
// request.
func describe(err error) remoteproto.PushError {
	failure, ok := errors.AsType[*RelayError](err)
	switch {
	case ok && failure.temporary():
		return remoteproto.PushError{Code: codeCloudUnreachable, Message: "Can't reach Compozy Cloud. Retrying."}
	case ok && failure.Status == http.StatusBadRequest && failure.Code == codeInvalidRequest:
		return remoteproto.PushError{
			Code:    failure.Code,
			Message: "Compozy Cloud rejected the notification format. Check that the Cloud relay supports expires_at.",
		}
	case ok && failure.Code != "":
		return remoteproto.PushError{Code: failure.Code, Message: "Compozy Cloud refused the notification."}
	default:
		return remoteproto.PushError{Code: codeSendFailed, Message: "The notification could not be sent."}
	}
}

// send stamps the event with the current computer identity, seals it per phone, and relays it.
func (e *Emitter) send(
	ctx context.Context, event Event, preview string,
) (Event, remoteproto.PushRelayResult, error) {
	computer, name := e.eligibility.Identity()
	if event.durable && event.ComputerID != computer {
		return event, remoteproto.PushRelayResult{}, ErrRouteOff
	}
	event = event.stamp(computer)
	if computer == "" {
		return event, remoteproto.PushRelayResult{}, ErrRouteOff
	}
	recipients, err := e.recipients(ctx, event)
	if err != nil {
		return event, remoteproto.PushRelayResult{}, err
	}
	if len(recipients) == 0 {
		return event, remoteproto.PushRelayResult{}, errNoRecipients
	}
	sealed, err := envelopes(event, name, preview, recipients)
	if err != nil {
		return event, remoteproto.PushRelayResult{}, err
	}
	result, err := e.relayAll(ctx, event, sealed)
	return event, result, err
}

func (e *Emitter) recipients(ctx context.Context, event Event) ([]Recipient, error) {
	if event.noticeRecipients != nil {
		phones, err := e.eligibility.Recipients(ctx, e.now())
		if err != nil {
			return nil, err
		}
		return slices.DeleteFunc(slices.Clone(phones), func(phone Recipient) bool {
			return event.noticeRecipients[string(phone.DeviceID)] <= 0
		}), nil
	}
	if !event.credential {
		return e.eligibility.Recipients(ctx, e.now())
	}
	if e.credentials == nil {
		return nil, ErrAccessUnconfirmed
	}
	if event.Kind == KindResolved {
		phones, err := e.eligibility.Phones(ctx)
		if err != nil {
			return nil, err
		}
		ids, err := e.credentials.store.CredentialPushPhones(ctx, event.RequestID, e.now(), true)
		if err != nil {
			return nil, err
		}
		var recipients []Recipient
		for _, id := range ids {
			device := remoteproto.DeviceID(id)
			if _, linked := phones[device]; linked {
				recipients = append(recipients, Recipient{DeviceID: device})
			}
		}
		return recipients, nil
	}
	admitted, err := e.eligibility.Recipients(ctx, e.now())
	if err != nil {
		return nil, err
	}
	ids, err := e.credentials.store.CredentialPushPhones(
		ctx,
		event.RequestID,
		e.now(),
		false,
	)
	if err != nil {
		return nil, err
	}
	for _, member := range event.ReminderMembers {
		if member.RequestID == event.RequestID {
			continue
		}
		allowed, readErr := e.credentials.store.CredentialPushPhones(ctx, member.RequestID, e.now(), false)
		if readErr != nil {
			return nil, readErr
		}
		// A decision or key change can invalidate one member after the claim.
		// Re-read the group instead of retiring the other requests with it.
		if len(ids) != len(allowed) || slices.ContainsFunc(ids, func(id string) bool {
			return !slices.Contains(allowed, id)
		}) {
			return nil, ErrAccessUnconfirmed
		}
	}
	var recipients []Recipient
	for _, phone := range admitted {
		if slices.Contains(ids, string(phone.DeviceID)) {
			recipients = append(recipients, phone)
		}
	}
	return recipients, nil
}

// relayAll splits a large recipient list. A retry repeats every part, and the cloud drops the repeats.
func (e *Emitter) relayAll(
	ctx context.Context, event Event, envelopes []remoteproto.PushEnvelope,
) (remoteproto.PushRelayResult, error) {
	var combined remoteproto.PushRelayResult
	for part := range slices.Chunk(envelopes, remoteproto.PushMaxEnvelopes) {
		if err := ctx.Err(); err != nil {
			return combined, err
		}
		if event.credential && !e.now().Before(event.deadline()) {
			return combined, context.DeadlineExceeded
		}
		result, err := e.relay.Send(ctx, remoteproto.PushRelayRequest{
			EventID: event.EventID, Kind: string(event.Kind), SessionID: event.SessionID,
			WorkspaceID: event.WorkspaceID, RequestID: event.RequestID, GroupKey: event.GroupKey,
			Seq: event.Seq, Silent: event.Silent, Envelopes: part, ExpiresAt: event.ExpiresAt,
		})
		if err != nil {
			return combined, err
		}
		if event.durable && !confirmed(part, result) {
			return combined, errIncompleteReceipt
		}
		combined.Results = append(combined.Results, result.Results...)
	}
	return combined, nil
}

// envelopes builds one entry per phone: sealed text, a generic fallback, or nothing for a resolved event.
func envelopes(
	event Event, computer, preview string, recipients []Recipient,
) ([]remoteproto.PushEnvelope, error) {
	payload := plaintext(event, computer, preview)
	out := make([]remoteproto.PushEnvelope, 0, len(recipients))
	for _, recipient := range recipients {
		envelope := remoteproto.PushEnvelope{DeviceID: recipient.DeviceID}
		switch {
		case event.Kind == KindResolved:
		case preview == config.PushPreviewNone:
			envelope.Fallback = remoteproto.PushFallbackAnonymous
		case recipient.PushKey == nil:
			envelope.Fallback = remoteproto.PushFallbackNamed
		default:
			if event.noticeRecipients != nil {
				payload.Count = event.noticeRecipients[string(recipient.DeviceID)]
				payload.Title = computer + " (" + strconv.Itoa(payload.Count) + ")"
			}
			jwe, err := sealWithin(*recipient.PushKey, payload, remoteproto.PushMaxJWEBytes)
			if err != nil {
				return nil, err
			}
			envelope.JWE = jwe
		}
		out = append(out, envelope)
	}
	return out, nil
}

// plaintext is the text one phone decrypts. The title preview keeps the request out of it. For an empty
// body, the phone shows the words of the event kind in its own language.
func plaintext(event Event, computer, preview string) remoteproto.PushPayload {
	payload := remoteproto.PushPayload{
		V: remoteproto.PushPayloadVersion, Title: computer + " · " + event.Title, Body: event.Body,
		TS: event.Seq / 1000, NoticeID: event.NoticeID, Count: event.NoticeCount,
	}
	if preview == config.PushPreviewTitle {
		payload.Body = ""
	}
	return payload
}

// sealWithin shortens the body until the JWE fits. JSON escapes can expand a short body several times.
func sealWithin(key remoteproto.PushKey, payload remoteproto.PushPayload, limit int) (string, error) {
	for {
		jwe, err := Seal(key, payload)
		if err != nil || len(jwe) <= limit {
			return jwe, err
		}
		switch {
		case payload.Body != "":
			payload.Body = truncate(payload.Body, len(payload.Body)/2)
		case payload.Title != "":
			payload.Title = truncate(payload.Title, len(payload.Title)/2)
		default:
			return "", errors.New("mobilepush: sealed payload is too large")
		}
	}
}
