package mobilepush

import (
	"context"
	"crypto/rand"
	"errors"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/store"
)

const (
	testSessionID    = "test"
	testTitle        = "Test notification"
	testWait         = 10 * time.Second
	testPollInterval = 500 * time.Millisecond
)

// Error is a test push failure with the public code and message of every surface.
type Error struct {
	Status  int
	Code    string
	Message string
}

func (e *Error) Error() string { return e.Message }

var (
	ErrNoRecipients = &Error{
		http.StatusConflict, "push_no_recipients", "No phones receive notifications from this computer.",
	}
	ErrDisabled = &Error{
		http.StatusConflict, "push_disabled",
		"Push notifications are off. Run `compozy config set remote.push.enabled true`.",
	}
	ErrPushRouteOff = &Error{
		http.StatusConflict, "push_route_off",
		"Hosted route is off. Run `compozy remote cloud-route enable`.",
	}
	ErrDeviceNotFound = &Error{
		http.StatusNotFound, "device_not_found", "This computer does not know a phone with this ID.",
	}
	ErrCloudUnreachable = &Error{
		http.StatusBadGateway, codeCloudUnreachable, "Can't reach Compozy Cloud. Try again.",
	}
)

// SendTest sends a test event to one phone, or to every eligible phone when device is empty. It waits up to
// 10 seconds for the push service result of each phone.
func (e *Emitter) SendTest(ctx context.Context, device remoteproto.DeviceID) (remoteproto.PushTestResult, error) {
	e.mu.Lock()
	settings := e.config
	e.mu.Unlock()
	if !settings.Enabled {
		return remoteproto.PushTestResult{}, ErrDisabled
	}
	computer, name := e.eligibility.Identity()
	if computer == "" {
		return remoteproto.PushTestResult{}, ErrPushRouteOff
	}
	recipients, err := e.eligibility.Recipients(ctx, e.now())
	if errors.Is(err, ErrRouteOff) {
		return remoteproto.PushTestResult{}, ErrPushRouteOff
	}
	if err != nil {
		return remoteproto.PushTestResult{}, err
	}
	phones, err := e.eligibility.Phones(ctx)
	if err != nil {
		return remoteproto.PushTestResult{}, err
	}
	event := Event{
		Kind: KindTest, ProfileID: store.DefaultProfileID, SessionID: testSessionID, TurnID: rand.Text(),
		Title: testTitle, Seq: e.now().UnixMilli(),
	}.stamp(computer)
	if device != "" {
		recipients = slices.DeleteFunc(recipients, func(item Recipient) bool { return item.DeviceID != device })
		if len(recipients) == 0 {
			return notEligible(event, device, phones)
		}
	}
	if len(recipients) == 0 {
		return remoteproto.PushTestResult{}, ErrNoRecipients
	}

	waitCtx, cancel := context.WithTimeout(ctx, testWait)
	defer cancel()
	sealed, err := envelopes(event, name, settings.Preview, recipients)
	if err != nil {
		return remoteproto.PushTestResult{}, err
	}
	accepted, err := e.relayAll(waitCtx, event, sealed)
	if err != nil {
		return remoteproto.PushTestResult{}, e.testFailure(ctx, err)
	}
	var hooks sync.WaitGroup
	defer hooks.Wait()
	if observation, stored := e.recordSent(event, accepted); stored {
		hooks.Go(func() { e.observe(ctx, observation) })
	}
	outcomes := e.awaitOutcomes(waitCtx, event.EventID, accepted)
	if err := ctx.Err(); err != nil {
		return remoteproto.PushTestResult{}, err
	}
	e.recordOutcome(event.EventID, outcomes)
	return testResult(event.EventID, settings.Preview, recipients, phones, outcomes), nil
}

func notEligible(
	event Event, device remoteproto.DeviceID, phones map[remoteproto.DeviceID]string,
) (remoteproto.PushTestResult, error) {
	name, known := phones[device]
	if !known {
		return remoteproto.PushTestResult{}, ErrDeviceNotFound
	}
	return remoteproto.PushTestResult{EventID: event.EventID, Results: []remoteproto.PushTestOutcome{{
		DeviceID: device, Name: name, Stage: remoteproto.PushStateDropped, Reason: remoteproto.PushReasonNotEligible,
	}}}, nil
}

func (e *Emitter) testFailure(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return ErrCloudUnreachable
	}
	if failure, ok := errors.AsType[*RelayError](err); ok {
		if failure.temporary() {
			return ErrCloudUnreachable
		}
		if failure.Err != nil {
			return failure.Err
		}
	}
	return err
}

// awaitOutcomes polls until every phone has a final state or the wait ends. A phone without a result
// keeps the state of the relay answer.
func (e *Emitter) awaitOutcomes(
	ctx context.Context, eventID string, accepted remoteproto.PushRelayResult,
) []remoteproto.PushDeviceOutcome {
	outcomes := make([]remoteproto.PushDeviceOutcome, 0, len(accepted.Results))
	for _, result := range accepted.Results {
		outcomes = append(outcomes, remoteproto.PushDeviceOutcome{
			DeviceID: result.DeviceID, State: result.State, Reason: result.Reason,
		})
	}
	waiting := func() bool {
		return slices.ContainsFunc(outcomes, func(item remoteproto.PushDeviceOutcome) bool {
			return item.State == remoteproto.PushStateQueued
		})
	}
	ticker := time.NewTicker(testPollInterval)
	defer ticker.Stop()
	for waiting() {
		select {
		case <-ctx.Done():
			return outcomes
		case <-ticker.C:
		}
		current, err := e.relay.Outcome(ctx, eventID)
		if err != nil {
			continue
		}
		for _, result := range current.Results {
			index := slices.IndexFunc(outcomes, func(item remoteproto.PushDeviceOutcome) bool {
				return item.DeviceID == result.DeviceID
			})
			if index >= 0 {
				outcomes[index] = result
			}
		}
	}
	return outcomes
}

func testResult(
	eventID, preview string, recipients []Recipient, phones map[remoteproto.DeviceID]string,
	outcomes []remoteproto.PushDeviceOutcome,
) remoteproto.PushTestResult {
	result := remoteproto.PushTestResult{
		EventID: eventID,
		Results: make([]remoteproto.PushTestOutcome, 0, len(outcomes)),
	}
	for _, outcome := range outcomes {
		item := remoteproto.PushTestOutcome{
			DeviceID: outcome.DeviceID, Name: phones[outcome.DeviceID], Stage: outcome.State, Reason: outcome.Reason,
			ProviderCode: outcome.ProviderCode, Platform: outcome.Platform, Preview: remoteproto.PushPreviewEncrypted,
		}
		attested := slices.ContainsFunc(recipients, func(recipient Recipient) bool {
			return recipient.DeviceID == outcome.DeviceID && recipient.PushKey != nil
		})
		switch {
		case preview == config.PushPreviewNone:
			item.Preview, item.PreviewReason = remoteproto.PushPreviewGeneric, remoteproto.PushPreviewReasonNone
		case !attested:
			item.Preview, item.PreviewReason = remoteproto.PushPreviewGeneric, remoteproto.PushPreviewReasonNoKey
		}
		result.Results = append(result.Results, item)
	}
	return result
}
