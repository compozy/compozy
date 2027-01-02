// SPDX-License-Identifier: FSL-1.1-MIT

package push

import (
	"bytes"
	"cmp"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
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
	"strings"
	"sync"
	"time"
)

const (
	fcmEndpoint     = "https://fcm.googleapis.com"
	fcmScope        = "https://www.googleapis.com/auth/firebase.messaging"
	fcmGrantType    = "urn:ietf:params:oauth:grant-type:jwt-bearer"
	fcmTokenRefresh = 5 * time.Minute
	fcmUnregistered = "UNREGISTERED"
)

// FCMConfig holds a Firebase service account JSON key.
type FCMConfig struct {
	Credentials []byte
	// Endpoint and TokenURL override the Google endpoints in tests.
	Endpoint string
	TokenURL string
	Client   *http.Client
	Now      func() time.Time
}

type fcmCredentials struct {
	ProjectID   string `json:"project_id"`
	PrivateKey  string `json:"private_key"`
	ClientEmail string `json:"client_email"`
	TokenURI    string `json:"token_uri"`
}

type FCM struct {
	config      FCMConfig
	credentials fcmCredentials
	key         *rsa.PrivateKey

	mu      sync.Mutex
	token   string
	expires time.Time
}

func NewFCM(config FCMConfig) (*FCM, error) {
	var credentials fcmCredentials
	if err := json.Unmarshal(config.Credentials, &credentials); err != nil {
		return nil, errors.New("push: FCM credentials are not a service account JSON key")
	}
	if credentials.ProjectID == "" || credentials.ClientEmail == "" {
		return nil, errors.New("push: FCM credentials need project_id and client_email")
	}
	block, _ := pem.Decode([]byte(credentials.PrivateKey))
	if block == nil {
		return nil, errors.New("push: FCM private key is not PEM")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, errors.New("push: FCM private key is not PKCS#8")
	}
	key, ok := parsed.(*rsa.PrivateKey)
	if !ok {
		return nil, errors.New("push: FCM private key is not an RSA key")
	}
	config.Endpoint = cmp.Or(config.Endpoint, fcmEndpoint)
	config.TokenURL = cmp.Or(config.TokenURL, credentials.TokenURI, "https://oauth2.googleapis.com/token")
	if config.Now == nil {
		config.Now = time.Now
	}
	if config.Client == nil {
		config.Client = &http.Client{Timeout: sendTimeout}
	}
	return &FCM{config: config, credentials: credentials, key: key}, nil
}

type fcmAndroid struct {
	Priority string `json:"priority"`
	TTL      string `json:"ttl"`
}

type fcmMessage struct {
	Token   string            `json:"token"`
	Data    map[string]string `json:"data"`
	Android fcmAndroid        `json:"android"`
}

// Send posts a data message. The app builds the notification so it can decrypt the preview first.
func (f *FCM) Send(ctx context.Context, message Message) Result {
	// No collapse key: FCM keeps four per device, so an offline phone would lose alerts. The app groups them.
	priority := "HIGH"
	if message.Background() {
		priority = "NORMAL"
	}
	now := f.config.Now()
	seconds := max(0, int64(providerDeadline(now, message.ExpiresAt).Sub(now)/time.Second))
	body, err := json.Marshal(map[string]fcmMessage{"message": {
		Token: message.Token, Data: message.Data(),
		Android: fcmAndroid{Priority: priority, TTL: strconv.FormatInt(seconds, 10) + "s"},
	}})
	if err != nil {
		return Result{Code: "encode_failed"}
	}
	token, err := f.accessToken(ctx)
	if err != nil {
		return Result{Retry: true, Code: "access_token_failed"}
	}
	endpoint := f.config.Endpoint + "/v1/projects/" + url.PathEscape(f.credentials.ProjectID) + "/messages:send"
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return Result{Code: "request_failed"}
	}
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Content-Type", "application/json")
	if message.BeginDispatch != nil {
		if err := message.BeginDispatch(ctx); err != nil {
			return Result{DispatchError: err}
		}
	}
	response, err := f.config.Client.Do(request)
	if err != nil {
		return Result{Retry: true, Code: "network"}
	}
	defer response.Body.Close()
	return f.result(response)
}

func (f *FCM) result(response *http.Response) Result {
	body := io.LimitReader(response.Body, maxProviderBody)
	if response.StatusCode == http.StatusOK {
		var accepted struct {
			Name string `json:"name"`
		}
		if err := json.UnmarshalRead(body, &accepted); err != nil {
			// The message is accepted. Only its name for the logs is missing.
			return Result{Accepted: true}
		}
		return Result{Accepted: true, Code: accepted.Name[strings.LastIndex(accepted.Name, "/")+1:]}
	}
	code := cmp.Or(fcmFailureCode(body), strconv.Itoa(response.StatusCode))
	switch {
	case code == fcmUnregistered:
		// A plain 404 or a sender mismatch is a project configuration error, not a dead token.
		return Result{Unregistered: true, Code: code}
	case response.StatusCode == http.StatusUnauthorized:
		f.resetToken()
		return Result{Retry: true, Code: code}
	case response.StatusCode == http.StatusTooManyRequests, response.StatusCode >= http.StatusInternalServerError:
		return Result{Retry: true, Code: code}
	default:
		return Result{Code: code}
	}
}

// fcmFailureCode returns the error code of a refused message. It is empty when the answer cannot be read, and
// the status code alone decides the result.
func fcmFailureCode(body io.Reader) string {
	var failure struct {
		Error struct {
			Status  string `json:"status"`
			Details []struct {
				ErrorCode string `json:"errorCode"`
			} `json:"details"`
		} `json:"error"`
	}
	if err := json.UnmarshalRead(body, &failure); err != nil {
		return ""
	}
	code := failure.Error.Status
	for _, detail := range failure.Error.Details {
		code = cmp.Or(detail.ErrorCode, code)
	}
	return code
}

// accessToken exchanges a signed service-account assertion for an OAuth access token (RFC 7523).
func (f *FCM) accessToken(ctx context.Context) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	now := f.config.Now()
	if f.token != "" && now.Before(f.expires.Add(-fcmTokenRefresh)) {
		return f.token, nil
	}
	assertion, err := f.assertion(now)
	if err != nil {
		return "", err
	}
	form := url.Values{"grant_type": {fcmGrantType}, "assertion": {assertion}}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, f.config.TokenURL,
		strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	response, err := f.config.Client.Do(request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(response.Body, maxProviderBody))
	if err != nil {
		return "", err
	}
	if response.StatusCode != http.StatusOK {
		return "", errors.New("push: FCM token exchange status " + strconv.Itoa(response.StatusCode))
	}
	var granted struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int64  `json:"expires_in"`
	}
	if err := json.Unmarshal(raw, &granted); err != nil || granted.AccessToken == "" {
		return "", errors.New("push: FCM token exchange returned no access token")
	}
	f.token = granted.AccessToken
	f.expires = now.Add(time.Duration(granted.ExpiresIn) * time.Second)
	return f.token, nil
}

func (f *FCM) assertion(now time.Time) (string, error) {
	header, err := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT"})
	if err != nil {
		return "", err
	}
	claims, err := json.Marshal(map[string]any{
		"iss": f.credentials.ClientEmail, "scope": fcmScope, "aud": f.config.TokenURL,
		"iat": now.Unix(), "exp": now.Add(time.Hour).Unix(),
	})
	if err != nil {
		return "", err
	}
	input := base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(claims)
	digest := sha256.Sum256([]byte(input))
	signature, err := rsa.SignPKCS1v15(rand.Reader, f.key, crypto.SHA256, digest[:])
	if err != nil {
		return "", err
	}
	return input + "." + base64.RawURLEncoding.EncodeToString(signature), nil
}

func (f *FCM) resetToken() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.token = ""
}
