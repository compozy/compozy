// Package cloudclient implements the daemon's typed Compozy Cloud protocol.
package cloudclient

import (
	"bytes"
	"cmp"
	"context"
	"crypto"
	"crypto/ed25519"
	"encoding/json/v2"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/version"
)

const (
	productionURL  = "https://cloud.compozy.com"
	requestTimeout = 10 * time.Second
	maxBody        = 4 << 20
)

type Failure struct {
	OwnerComputerID       remoteproto.ComputerID
	OwnerComputerName     string
	Status                int
	Code, Message, Reason string
	RetryAt               time.Time
}

func (e *Failure) Error() string { return e.Code }

func (e *Failure) Temporary() bool {
	return e.Status == http.StatusTooManyRequests || e.Status >= http.StatusInternalServerError
}

func FailureCode(err error) string {
	if failure, ok := errors.AsType[*Failure](err); ok {
		return failure.Code
	}
	return "account_operation_failed"
}

func RetryDelay(now time.Time, err error) time.Duration {
	if failure, ok := errors.AsType[*Failure](err); ok {
		return max(0, failure.RetryAt.Sub(now))
	}
	return 0
}

type Credentials struct {
	Key         crypto.Signer
	AccessToken string
}

type Option func(*Client)

func WithClock(now func() time.Time) Option { return func(c *Client) { c.now = now } }

// WithBaseURL overrides the Compozy Cloud origin for this client without reading COMPOZY_CLOUD_URL.
func WithBaseURL(raw string) Option { return func(c *Client) { c.baseRaw = raw } }

type Client struct {
	base    *url.URL
	baseRaw string
	http    *http.Client
	now     func() time.Time
	backoff requestBackoff
}

func New(opts ...Option) (*Client, error) {
	return newClient(version.SignInRequired == "true", opts...)
}

func newClient(signInRequired bool, opts ...Option) (*Client, error) {
	transport, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return nil, errors.New("default HTTP transport has an unexpected type")
	}
	transport = transport.Clone()
	transport.Proxy = http.ProxyFromEnvironment
	transport.ResponseHeaderTimeout = hostedTunnelRequestTimeout
	client := &Client{
		now: time.Now,
		http: &http.Client{
			Transport:     transport,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
	for _, opt := range opts {
		opt(client)
	}
	raw := productionURL
	if override := strings.TrimSpace(client.baseRaw); override != "" {
		raw = override
	} else if !signInRequired {
		raw = cmp.Or(strings.TrimSpace(os.Getenv("COMPOZY_CLOUD_URL")), raw)
	}
	base, err := url.Parse(raw)
	if err != nil || base.Hostname() == "" || base.User != nil || base.RawQuery != "" || base.ForceQuery ||
		base.Fragment != "" || (base.Path != "" && base.Path != "/") ||
		(base.Scheme != "https" && base.Scheme != "http") {
		return nil, errors.New("COMPOZY_CLOUD_URL must be an HTTP or HTTPS origin")
	}
	client.base = base
	return client, nil
}

func (c *Client) json(
	ctx context.Context, method, path string, input, output any, token string, key crypto.Signer, bindToken bool,
) error {
	request, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	response, err := c.open(request, method, path, input, token, key, bindToken, "application/json")
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
			return unavailable()
		}
		return err
	}
	defer response.Body.Close()
	defer drain(request, response.Body)
	if output != nil {
		if err := json.UnmarshalRead(io.LimitReader(response.Body, maxBody), output); err != nil {
			return unavailable()
		}
	}
	return nil
}

func (c *Client) open(
	ctx context.Context, method, path string, input any, token string, key crypto.Signer, bindToken bool, accept string,
	computerKey ...ed25519.PrivateKey,
) (*http.Response, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	group := groupOf(path)
	if failure := c.backoff.active(group, c.now()); failure != nil {
		return nil, failure
	}
	var body io.Reader
	var payload []byte
	if input != nil {
		var err error
		payload, err = json.Marshal(input)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(payload)
	}
	target := strings.TrimRight(c.base.String(), "/") + path
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return nil, unavailable()
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("X-Compozy-Version", version.Current().Version)
	req.Header.Set("X-Compozy-Platform", runtime.GOOS)
	if input != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if key != nil {
		var credential string
		if bindToken {
			credential = token
		}
		proof, err := remoteproto.BuildDPoP(key, method, target, credential, c.now())
		if err != nil {
			return nil, err
		}
		req.Header.Set("DPoP", proof)
		req.Header.Set("Authorization", "DPoP "+token)
	} else if path == remoteproto.AccountTokenExchangePath {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if len(computerKey) > 0 && len(computerKey[0]) > 0 {
		proof, err := remoteproto.SignComputerProof(computerKey[0], method, target, payload, c.now())
		if err != nil {
			return nil, err
		}
		req.Header.Set(remoteproto.ComputerProofHeader, proof)
	}
	// #nosec G704 -- the configured cloud origin is fixed before constructing typed paths.
	response, err := c.http.Do(req)
	if err != nil {
		return nil, cmp.Or(ctx.Err(), error(unavailable()))
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		defer response.Body.Close()
		defer drain(ctx, response.Body)
		return nil, c.readFailure(group, response)
	}
	return response, nil
}

func (c *Client) readFailure(group endpointGroup, response *http.Response) *Failure {
	var wire struct {
		Code    string `json:"code"`
		Error   string `json:"error"`
		Reason  string `json:"reason"`
		Details struct {
			ID   remoteproto.ComputerID `json:"computer_id"`
			Name string                 `json:"computer_name"`
		} `json:"details"`
	}
	status := response.StatusCode
	var failure *Failure
	switch {
	case status == http.StatusTooManyRequests:
		failure = &Failure{Status: status, Code: "rate_limited", Message: "Too many requests. Try again shortly."}
	case status >= http.StatusInternalServerError || status < 400:
		failure = unavailable()
	case json.UnmarshalRead(io.LimitReader(response.Body, maxBody), &wire) == nil && wire.Code != "":
		return &Failure{Status: status, Code: wire.Code, Message: wire.Error, Reason: wire.Reason,
			OwnerComputerID: wire.Details.ID, OwnerComputerName: wire.Details.Name}
	default:
		return &Failure{Status: status, Code: "cloud_request_failed", Message: "Compozy Cloud rejected the request."}
	}
	failure.RetryAt = retryAt(c.now(), response.Header.Get("Retry-After"))
	if !failure.RetryAt.IsZero() {
		c.backoff.extend(group, failure)
	}
	return failure
}

// retryAt omits the monotonic reading of now, because that clock stops while the computer sleeps.
func retryAt(now time.Time, value string) time.Time {
	now = now.Round(0)
	if seconds, err := strconv.ParseInt(value, 10, 32); err == nil && seconds >= 0 {
		return now.Add(time.Duration(seconds) * time.Second)
	}
	if then, err := http.ParseTime(value); err == nil {
		return then
	}
	return time.Time{}
}

func unavailable() *Failure {
	return &Failure{Status: http.StatusServiceUnavailable, Code: "account_cloud_unreachable",
		Message: "Can't reach Compozy Cloud. Local work is unaffected."}
}

func drain(ctx context.Context, body io.Reader) {
	if _, err := io.Copy(io.Discard, io.LimitReader(body, maxBody)); err != nil {
		slog.DebugContext(ctx, "Cloud response drain interrupted")
	}
}
