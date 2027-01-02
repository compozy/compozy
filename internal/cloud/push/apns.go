// SPDX-License-Identifier: FSL-1.1-MIT

package push

import (
	"bytes"
	"cmp"
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json/v2"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/remoteproto"
)

const (
	apnsProduction = "https://api.push.apple.com"
	apnsSandbox    = "https://api.sandbox.push.apple.com"
	// Apple accepts a provider token for one hour and rejects a refresh more often than every 20 minutes.
	apnsTokenLifetime = 50 * time.Minute
	maxProviderBody   = 64 << 10
	maxCollapseID     = 64

	apnsUnregistered = "Unregistered"
	apnsBadToken     = "BadDeviceToken"
	// apnsGone is the code of a 410 answer without a reason.
	apnsGone = "410"
)

// APNsConfig holds the token-based APNs credentials (a .p8 key).
type APNsConfig struct {
	KeyPEM []byte
	KeyID  string
	TeamID string
	// Topic is the iOS bundle ID.
	Topic string
	// Production and Sandbox override the Apple endpoints in tests.
	Production string
	Sandbox    string
	Client     *http.Client
	Now        func() time.Time
}

type APNs struct {
	config APNsConfig
	key    *ecdsa.PrivateKey

	mu       sync.Mutex
	token    string
	issuedAt time.Time
}

func NewAPNs(config APNsConfig) (*APNs, error) {
	if config.KeyID == "" || config.TeamID == "" || config.Topic == "" {
		return nil, errors.New("push: APNs key ID, team ID, and topic are required")
	}
	block, _ := pem.Decode(config.KeyPEM)
	if block == nil {
		return nil, errors.New("push: APNs key is not PEM")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, errors.New("push: APNs key is not PKCS#8")
	}
	key, ok := parsed.(*ecdsa.PrivateKey)
	if !ok {
		return nil, errors.New("push: APNs key is not an EC key")
	}
	config.Production = cmp.Or(config.Production, apnsProduction)
	config.Sandbox = cmp.Or(config.Sandbox, apnsSandbox)
	if config.Now == nil {
		config.Now = time.Now
	}
	if config.Client == nil {
		config.Client = &http.Client{Timeout: sendTimeout}
	}
	return &APNs{config: config, key: key}, nil
}

// apnsTitleKey starts the keys of the titles in the iOS app (mobile/modules/compozy-bridge/plugin/alertText.js).
const apnsTitleKey = "mobile_notifications_alert_"

// apnsAlert names a title in the app, so iOS shows it in the language of the phone.
type apnsAlert struct {
	TitleKey  string   `json:"title-loc-key"`
	TitleArgs []string `json:"title-loc-args,omitempty"`
}

// genericAlert is the visible text without a decrypted preview (Business Rule 30).
func genericAlert(message Message) *apnsAlert {
	if message.Computer == "" {
		return &apnsAlert{TitleKey: apnsTitleKey + message.Kind + "_anonymous"}
	}
	return &apnsAlert{TitleKey: apnsTitleKey + message.Kind, TitleArgs: []string{message.Computer}}
}

type apnsAPS struct {
	Alert            *apnsAlert `json:"alert,omitempty"`
	MutableContent   int        `json:"mutable-content,omitempty"`
	ContentAvailable int        `json:"content-available,omitempty"`
	ThreadID         string     `json:"thread-id,omitempty"`
	Sound            string     `json:"sound,omitempty"`
	Interruption     string     `json:"interruption-level,omitempty"`
}

type apnsPayload struct {
	APS     apnsAPS           `json:"aps"`
	Compozy map[string]string `json:"compozy"`
}

func (a *APNs) Send(ctx context.Context, message Message) Result {
	payload := apnsPayload{Compozy: message.Data()}
	pushType, priority := "alert", "10"
	if message.Background() {
		payload.APS.ContentAvailable = 1
		pushType, priority = "background", "5"
	} else {
		// The notification service extension replaces the generic title with the decrypted preview.
		payload.APS = apnsAPS{
			Alert: genericAlert(message), MutableContent: 1,
			ThreadID: message.GroupKey, Sound: "default",
		}
		if message.Silent {
			payload.APS.Sound, payload.APS.Interruption = "", "passive"
		}
		delete(payload.Compozy, "computer")
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return Result{Code: "encode_failed"}
	}
	token, err := a.providerToken()
	if err != nil {
		return Result{Code: "provider_token_failed"}
	}
	endpoint := a.config.Production
	if message.Environment == remoteproto.PushEnvironmentSandbox {
		endpoint = a.config.Sandbox
	}
	request, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		endpoint+"/3/device/"+url.PathEscape(message.Token),
		bytes.NewReader(body),
	)
	if err != nil {
		return Result{Code: "request_failed"}
	}
	request.Header.Set("Authorization", "bearer "+token)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("apns-topic", a.config.Topic)
	request.Header.Set("apns-push-type", pushType)
	request.Header.Set("apns-priority", priority)
	request.Header.Set(
		"apns-expiration",
		strconv.FormatInt(providerDeadline(a.config.Now(), message.ExpiresAt).Unix(), 10),
	)
	if message.GroupKey != "" && len(message.GroupKey) <= maxCollapseID && !message.Background() {
		request.Header.Set("apns-collapse-id", message.GroupKey)
	}
	if message.BeginDispatch != nil {
		if err := message.BeginDispatch(ctx); err != nil {
			return Result{DispatchError: err}
		}
	}
	response, err := a.config.Client.Do(request)
	if err != nil {
		return Result{Retry: true, Code: "network"}
	}
	defer response.Body.Close()
	return a.result(response)
}

func (a *APNs) result(response *http.Response) Result {
	if response.StatusCode == http.StatusOK {
		return Result{Accepted: true, Code: response.Header.Get("apns-id")}
	}
	var failure struct {
		Reason string `json:"reason"`
	}
	if err := json.UnmarshalRead(io.LimitReader(response.Body, maxProviderBody), &failure); err != nil {
		// The status code alone decides the result of an answer that cannot be read.
		failure.Reason = ""
	}
	code := cmp.Or(failure.Reason, strconv.Itoa(response.StatusCode))
	switch {
	case response.StatusCode == http.StatusGone, failure.Reason == apnsBadToken,
		failure.Reason == apnsUnregistered:
		return Result{Unregistered: true, Code: code}
	case failure.Reason == "ExpiredProviderToken":
		a.resetToken()
		return Result{Retry: true, Code: code}
	case response.StatusCode == http.StatusTooManyRequests, response.StatusCode >= http.StatusInternalServerError:
		return Result{Retry: true, Code: code}
	default:
		return Result{Code: code}
	}
}

func (a *APNs) providerToken() (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.config.Now()
	if a.token != "" && now.Sub(a.issuedAt) < apnsTokenLifetime {
		return a.token, nil
	}
	header, err := json.Marshal(map[string]string{"alg": "ES256", "kid": a.config.KeyID})
	if err != nil {
		return "", err
	}
	claims, err := json.Marshal(map[string]any{"iss": a.config.TeamID, "iat": now.Unix()})
	if err != nil {
		return "", err
	}
	input := base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(claims)
	digest := sha256.Sum256([]byte(input))
	r, s, err := ecdsa.Sign(rand.Reader, a.key, digest[:])
	if err != nil {
		return "", err
	}
	signature := make([]byte, 64)
	r.FillBytes(signature[:32])
	s.FillBytes(signature[32:])
	a.token = input + "." + base64.RawURLEncoding.EncodeToString(signature)
	a.issuedAt = now
	return a.token, nil
}

func (a *APNs) resetToken() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.token = ""
}
