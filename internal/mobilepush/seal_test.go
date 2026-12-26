package mobilepush_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/json/v2"
	"errors"
	"os"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/go-jose/go-jose/v4"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/mobilepush"
	"github.com/compozy/compozy/internal/remoteproto"
)

func newPhoneKey(t *testing.T) (*ecdsa.PrivateKey, remoteproto.PushKey) {
	t.Helper()
	private, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	public, err := private.PublicKey.ECDH()
	if err != nil {
		t.Fatal(err)
	}
	key, err := remoteproto.NewPushKey(public)
	if err != nil {
		t.Fatal(err)
	}
	return private, key
}

// openJWE decrypts the way a phone does and returns the header key ID with the plaintext.
func openJWE(t *testing.T, sealed string, private *ecdsa.PrivateKey) (string, []byte, error) {
	t.Helper()
	object, err := jose.ParseEncrypted(
		sealed, []jose.KeyAlgorithm{jose.ECDH_ES}, []jose.ContentEncryption{jose.A256GCM},
	)
	if err != nil {
		t.Fatalf("parse JWE: %v", err)
	}
	plaintext, err := object.Decrypt(private)
	return object.Header.KeyID, plaintext, err
}

// Invariant: only the phone that owns the push key reads the notification text.
// Owning layer: mobilepush.Seal.
//
// This test is not parallel, so it ends before the synctest bubbles of the parallel tests start.
// go-jose keeps a global encoder cache with a sync.WaitGroup. If a bubble fills the cache while
// this test reads it, the wait outside the bubble panics.
func TestSeal(t *testing.T) {
	payload := remoteproto.PushPayload{V: 1, Title: "Studio · Fix login", Body: `Run "make" <now>`, TS: 1797078000}

	t.Run("Should round trip the exact payload under the key thumbprint", func(t *testing.T) {
		t.Parallel()
		// UT-075.
		private, key := newPhoneKey(t)
		sealed, err := mobilepush.Seal(key, payload)
		if err != nil {
			t.Fatal(err)
		}
		kid, plaintext, err := openJWE(t, sealed, private)
		if err != nil {
			t.Fatal(err)
		}
		want, err := key.Thumbprint()
		if err != nil || kid != want {
			t.Fatalf("kid = %q, want %q (%v)", kid, want, err)
		}
		if got := string(plaintext); got !=
			`{"v":1,"title":"Studio · Fix login","body":"Run \"make\" <now>","ts":1797078000}` {
			t.Fatalf("plaintext = %s", got)
		}
	})

	t.Run("Should agree with the envelope that the phone suites open", func(t *testing.T) {
		t.Parallel()
		// The Swift and Kotlin harnesses in sdk/mobilebridge/interop read the same file.
		data, err := os.ReadFile("testdata/push-envelope.json")
		if err != nil {
			t.Fatal(err)
		}
		var vector struct {
			PrivateJWK jose.JSONWebKey `json:"private_jwk"`
			Envelope   string          `json:"envelope"`
			Title      string          `json:"title"`
			Body       string          `json:"body"`
		}
		if err := json.Unmarshal(data, &vector); err != nil {
			t.Fatal(err)
		}
		private, ok := vector.PrivateJWK.Key.(*ecdsa.PrivateKey)
		if !ok {
			t.Fatalf("private_jwk holds a %T", vector.PrivateJWK.Key)
		}
		_, plaintext, err := openJWE(t, vector.Envelope, private)
		if err != nil {
			t.Fatal(err)
		}
		var got remoteproto.PushPayload
		if err := json.Unmarshal(plaintext, &got); err != nil {
			t.Fatal(err)
		}
		want := remoteproto.PushPayload{V: 1, Title: vector.Title, Body: vector.Body, TS: payload.TS}
		if got != want {
			t.Fatalf("payload = %+v, want %+v", got, want)
		}
	})

	t.Run("Should stay closed to the key of another phone", func(t *testing.T) {
		t.Parallel()
		// UT-076.
		_, key := newPhoneKey(t)
		other, _ := newPhoneKey(t)
		sealed, err := mobilepush.Seal(key, payload)
		if err != nil {
			t.Fatal(err)
		}
		if _, plaintext, err := openJWE(t, sealed, other); err == nil {
			t.Fatalf("another phone decrypted %d bytes", len(plaintext))
		}
	})
}

// Invariant: the preview setting and a missing attestation decide what text leaves the computer.
// Owning layer: mobilepush Emitter envelopes.
func TestEmitterPreview(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name, preview, body, fallback string
		unattested                    bool
	}{
		{name: "Should seal the request in the full preview", preview: config.PushPreviewFull, body: secretCommand},
		{name: "Should seal only the session title in the title preview", preview: config.PushPreviewTitle},
		{name: "Should send an anonymous fallback without a preview", preview: config.PushPreviewNone,
			fallback: "anonymous"},
		{name: "Should send a named fallback to a phone without an attestation", preview: config.PushPreviewFull,
			fallback: "named", unattested: true},
		{name: "Should hide the computer name from every phone without a preview", preview: config.PushPreviewNone,
			fallback: "anonymous", unattested: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			// UT-071.
			private, key := newPhoneKey(t)
			synctest.Test(t, func(t *testing.T) {
				f := newPushFixture()
				f.settings.Preview = tt.preview
				if !tt.unattested {
					f.phones.recipients[0].PushKey = &key
				}
				emitter, _ := f.run(t)
				created := time.Now()
				f.state.ask(pushSession, pushRequest, created)
				f.commit(pushSession)

				sent := f.relay.requests()
				if len(sent) != 1 || len(sent[0].Envelopes) != 1 {
					t.Fatalf("relay requests = %+v, want one envelope", sent)
				}
				status := emitter.Status(t.Context())
				if status.Recipients != 1 || (status.Unattested == 1) != tt.unattested || status.Preview != tt.preview {
					t.Fatalf("status = %+v", status)
				}
				envelope := sent[0].Envelopes[0]
				if envelope.Fallback != tt.fallback || (envelope.JWE == "") != (tt.fallback != "") {
					t.Fatalf("envelope fallback = %q, sealed = %t", envelope.Fallback, envelope.JWE != "")
				}
				if tt.fallback != "" {
					return
				}
				_, plaintext, err := openJWE(t, envelope.JWE, private)
				if err != nil {
					t.Fatal(err)
				}
				var got remoteproto.PushPayload
				if err := json.Unmarshal(plaintext, &got); err != nil {
					t.Fatal(err)
				}
				want := remoteproto.PushPayload{
					V: 1, Title: "Studio · Fix login", Body: tt.body, TS: created.Unix(),
				}
				if got != want {
					t.Fatalf("payload = %+v, want %+v", got, want)
				}
			})
		})
	}

	t.Run("Should seal only the computer name and the same credential request ID for both alerts", func(t *testing.T) {
		t.Parallel()
		private, key := newPhoneKey(t)
		synctest.Test(t, func(t *testing.T) {
			f := newPushFixture()
			f.settings.Preview = config.PushPreviewFull
			f.phones.recipients[0].PushKey = &key
			f.credentialRequest(time.Now())
			f.run(t)
			time.Sleep(30 * time.Minute)
			synctest.Wait()
			sent := f.relay.requests()
			if len(sent) != 2 {
				t.Fatalf("received %d alerts, want 2", len(sent))
			}
			for _, request := range sent {
				if len(request.Envelopes) != 1 {
					t.Fatalf("recipients = %d", len(request.Envelopes))
				}
				_, plain, err := openJWE(t, request.Envelopes[0].JWE, private)
				if err != nil {
					t.Fatal(err)
				}
				var got remoteproto.PushPayload
				if err := json.Unmarshal(plain, &got); err != nil {
					t.Fatal(err)
				}
				want := remoteproto.PushPayload{
					V:     remoteproto.PushPayloadVersion,
					Title: "Studio",
					Body:  credentialCard,
					TS:    request.Seq / 1000,
				}
				if got != want || request.RequestID != credentialCard {
					t.Fatal("unexpected credential preview or routing ID")
				}
			}
		})
	})

	t.Run("Should keep the sealed text under the relay limit", func(t *testing.T) {
		t.Parallel()
		private, key := newPhoneKey(t)
		synctest.Test(t, func(t *testing.T) {
			f := newPushFixture()
			f.phones.recipients[0].PushKey = &key
			f.run(t)
			f.state.ask(pushSession, pushRequest, time.Now())
			// A control character expands six times in JSON.
			f.state.interactions[0].Title = strings.Repeat("\x01", 4000)
			f.commit(pushSession)
			sent := f.relay.requests()
			if len(sent) != 1 || len(sent[0].Envelopes[0].JWE) > remoteproto.PushMaxJWEBytes {
				t.Fatalf(
					"relay requests = %d, want one JWE of at most %d bytes",
					len(sent),
					remoteproto.PushMaxJWEBytes,
				)
			}
			if _, _, err := openJWE(t, sent[0].Envelopes[0].JWE, private); err != nil {
				t.Fatal(err)
			}
		})
	})
}

// Invariant: a test push reports the real stage of each phone, and names the reason when it cannot start.
// Owning layer: mobilepush Emitter.SendTest.
func TestSendTest(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name   string
		device remoteproto.DeviceID
		change func(f *pushFixture)
		code   string
	}{
		{name: "Should refuse without a recipient", code: "push_no_recipients",
			change: func(f *pushFixture) { f.phones.recipients = nil }},
		{name: "Should refuse while push is off", code: "push_disabled",
			change: func(f *pushFixture) { f.settings.Enabled = false }},
		{name: "Should refuse while the phone route is off", code: "push_route_off",
			change: func(f *pushFixture) { f.phones.refuse(mobilepush.ErrRouteOff) }},
		{name: "Should refuse a phone it does not know", device: "dev_unknown", code: "device_not_found"},
		{name: "Should report an unreachable cloud", code: "cloud_unreachable", change: func(f *pushFixture) {
			f.relay.fail(&mobilepush.RelayError{Status: 503})
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			// UT-078.
			f := newPushFixture()
			if tt.change != nil {
				tt.change(f)
			}
			_, err := f.emitter().SendTest(t.Context(), tt.device)
			if failure, ok := errors.AsType[*mobilepush.Error](err); !ok || failure.Code != tt.code {
				t.Fatalf("SendTest() error = %v, want code %s", err, tt.code)
			}
		})
	}

	t.Run("Should report queued when no result arrives in 10 seconds", func(t *testing.T) {
		t.Parallel()
		// UT-078.
		synctest.Test(t, func(t *testing.T) {
			f := newPushFixture()
			f.phones.names = map[remoteproto.DeviceID]string{"dev_phone": "Work phone"}
			f.relay.outcomes = []remoteproto.PushDeviceOutcome{
				{DeviceID: "dev_phone", State: "queued", Platform: "apns"},
			}
			start := time.Now()
			result, err := f.emitter().SendTest(t.Context(), "")
			if err != nil {
				t.Fatal(err)
			}
			if waited := time.Since(start); waited != 10*time.Second {
				t.Fatalf("SendTest waited %v, want 10s", waited)
			}
			want := remoteproto.PushTestOutcome{
				DeviceID: "dev_phone", Name: "Work phone", Stage: "queued", Platform: "apns",
				Preview: "generic", PreviewReason: "no_attestation",
			}
			if len(result.Results) != 1 || result.Results[0] != want || result.Accepted() != 0 {
				t.Fatalf("results = %+v, want %+v", result.Results, want)
			}
		})
	})

	t.Run("Should return the final stages and keep the best one for status", func(t *testing.T) {
		t.Parallel()
		_, key := newPhoneKey(t)
		synctest.Test(t, func(t *testing.T) {
			f := newPushFixture()
			f.phones.recipients = []mobilepush.Recipient{
				{DeviceID: "dev_ios", PushKey: &key},
				{DeviceID: "dev_android"},
			}
			f.relay.outcomes = []remoteproto.PushDeviceOutcome{
				{DeviceID: "dev_ios", State: "provider_accepted", Platform: "apns"},
				{DeviceID: "dev_android", State: "provider_rejected", ProviderCode: "UNREGISTERED", Platform: "fcm"},
			}
			emitter := f.emitter()
			start := time.Now()
			result, err := emitter.SendTest(t.Context(), "")
			if err != nil {
				t.Fatal(err)
			}
			if waited := time.Since(start); waited >= 10*time.Second {
				t.Fatalf("SendTest waited %v after every phone had a result", waited)
			}
			if result.Accepted() != 1 || result.Results[0].Preview != "encrypted" ||
				result.Results[1].ProviderCode != "UNREGISTERED" || result.Results[1].Preview != "generic" {
				t.Fatalf("results = %+v", result.Results)
			}
			sent := f.relay.requests()
			if len(sent) != 1 || sent[0].Kind != "test" || sent[0].SessionID != "test" ||
				sent[0].EventID != result.EventID {
				t.Fatalf("relay requests = %+v", sent)
			}
			if status := emitter.Status(t.Context()); status.LastStage != "provider_accepted" ||
				status.LastPlatform != "apns" || status.LastEventAt == nil {
				t.Fatalf("status = %+v", status)
			}
		})
	})

	t.Run("Should drop a known phone that the computer does not admit now", func(t *testing.T) {
		t.Parallel()
		f := newPushFixture()
		f.phones.names = map[remoteproto.DeviceID]string{"dev_old": "Old phone"}
		result, err := f.emitter().SendTest(t.Context(), "dev_old")
		if err != nil {
			t.Fatal(err)
		}
		if len(result.Results) != 1 || result.Results[0].Stage != "dropped" ||
			result.Results[0].Reason != "not_eligible" || result.Results[0].Name != "Old phone" ||
			len(f.relay.requests()) != 0 {
			t.Fatalf("results = %+v, relay requests = %d", result.Results, len(f.relay.requests()))
		}
	})
}
