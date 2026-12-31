package providerproxy

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/ctxlock"
)

const (
	management          = "/v8/management/"
	headerAuthorization = "Authorization"
	apiCallPathSuffix   = management + "requests/api-call"
	verifyPathSuffix    = management + "credentials/verify"
)

type credentials struct{ client, management string }

// gate bounds in-flight management requests to at most 2 for one key: one on mu (control calls
// needed by Check/Poll such as /credentials) and one on auxMu (non-control calls: requests/api-call
// and credentials/verify). CLIProxyAPI bans a client address for 30 minutes after 5 failed
// management key attempts, so keeping at most 2 concurrent management requests in flight guarantees
// a single refusal stops all subsequent calls well before the 5-failure ban threshold while ensuring
// slow usage reads or up-to-1-minute verifications never block 3-second Route() health checks.
type gate struct {
	mu      ctxlock.Mutex
	auxMu   ctxlock.Mutex
	stateMu sync.Mutex
	refused map[[32]byte]bool
}

func (g *gate) lockFor(path string) (*ctxlock.Mutex, bool) {
	if path == apiCallPathSuffix || path == verifyPathSuffix {
		return &g.auxMu, false
	}
	return &g.mu, true
}

func (g *gate) isRefused(origin, key string) bool {
	g.stateMu.Lock()
	defer g.stateMu.Unlock()
	return g.refused[refusalDigest(origin, key)]
}

func (g *gate) markRefused(origin, key string) {
	g.stateMu.Lock()
	defer g.stateMu.Unlock()
	if g.refused == nil {
		g.refused = make(map[[32]byte]bool)
	}
	g.refused[refusalDigest(origin, key)] = true
}

func (g *gate) clear(origin, key string) {
	g.stateMu.Lock()
	defer g.stateMu.Unlock()
	delete(g.refused, refusalDigest(origin, key))
}

func (g *gate) clearAll() {
	g.stateMu.Lock()
	defer g.stateMu.Unlock()
	clear(g.refused)
}

type client struct {
	origin         string
	keys           credentials
	gate           *gate
	now            func() time.Time
	requestTimeout time.Duration
	verifyTimeout  time.Duration
	maxBody        int64
}

func (c *client) nowTime() time.Time {
	if c != nil && c.now != nil {
		return c.now().UTC()
	}
	return time.Now().UTC()
}

var transport = &http.Transport{MaxResponseHeaderBytes: 64 << 10, IdleConnTimeout: 30 * time.Second}
var serverVersion = regexp.MustCompile(`^v?[0-9]{1,4}\.[0-9]{1,4}\.[0-9]{1,4}$`)

func refusalDigest(origin, key string) [32]byte {
	return sha256.Sum256([]byte(origin + "\x00" + key))
}

func (c *client) timeoutFor(path string) time.Duration {
	if path == verifyPathSuffix {
		if c.verifyTimeout > 0 {
			return c.verifyTimeout
		}
		return defaultVerifyTimeout
	}
	if c.requestTimeout > 0 {
		return c.requestTimeout
	}
	return defaultRequestTimeout
}

func (c *client) responseLimit() int64 {
	if c.maxBody > 0 {
		return c.maxBody
	}
	return defaultMaxResponseBytes
}

func (c *client) request(ctx context.Context, path string, input, out any) (http.Header, error) {
	if _, ok := config.ProviderProxyOrigin(c.origin); !ok {
		return nil, ProblemForState(ReasonAddressNotAllowed, "")
	}
	admin := strings.HasPrefix(path, management)
	reqCtx, cancel, release, err := c.acquireRequestContext(ctx, path, admin)
	if err != nil {
		return nil, err
	}
	defer cancel()
	defer release()
	key, err := c.selectKey(admin)
	if err != nil {
		return nil, err
	}
	req, err := c.newRequest(reqCtx, path, key, input)
	if err != nil {
		return nil, err
	}
	// RoundTrip never follows a Location header.
	res, err := transport.RoundTrip(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, ProblemForState(StateUnreachable, c.origin)
	}
	defer func() {
		// Response body is already read or abandoned on error; close failure is not actionable.
		_ = res.Body.Close()
	}()
	return c.handleResponse(ctx, path, res, admin, key, out)
}

func (c *client) acquireRequestContext(
	ctx context.Context,
	path string,
	admin bool,
) (context.Context, context.CancelFunc, func(), error) {
	noop := func() {}
	if !admin {
		reqCtx, cancel := context.WithTimeout(ctx, c.timeoutFor(path))
		return reqCtx, cancel, noop, nil
	}
	lock, controlPath := c.gate.lockFor(path)
	if controlPath {
		// Control path wait shares the request deadline so Route() stays bounded.
		reqCtx, cancel := context.WithTimeout(ctx, c.timeoutFor(path))
		if err := lock.LockContext(reqCtx); err != nil {
			cancel()
			if ctx.Err() != nil {
				return nil, noop, noop, ctx.Err()
			}
			return nil, noop, noop, ProblemForState(StateUnreachable, c.origin)
		}
		return reqCtx, cancel, lock.Unlock, nil
	}
	// Non-control wait (usage / verify) is bounded by the caller context; the per-request HTTP
	// timeout starts only after acquiring the lock so a slow verify does not fail a queued usage
	// read before it even sends its request.
	if err := lock.LockContext(ctx); err != nil {
		return nil, noop, noop, ctx.Err()
	}
	reqCtx, cancel := context.WithTimeout(ctx, c.timeoutFor(path))
	return reqCtx, cancel, lock.Unlock, nil
}

func (c *client) selectKey(admin bool) (string, error) {
	if admin {
		key := c.keys.management
		if key == "" {
			return "", ProblemForState(ReasonManagementKeyMissing, "")
		}
		if c.gate.isRefused(c.origin, key) {
			return "", ProblemForState(StateManagementKeyRefused, "")
		}
		return key, nil
	}
	if c.keys.client == "" {
		return "", ProblemForState(StateClientKeyRefused, "")
	}
	return c.keys.client, nil
}

func (c *client) newRequest(
	reqCtx context.Context,
	path, key string,
	input any,
) (*http.Request, error) {
	method := http.MethodGet
	var body io.Reader
	if input != nil {
		data, err := json.Marshal(input)
		if err != nil {
			return nil, ProblemForState(StateUnreachable, c.origin)
		}
		body = bytes.NewReader(data)
		method = http.MethodPost
	}
	req, err := http.NewRequestWithContext(reqCtx, method, c.origin+path, body)
	if err != nil || req.URL.Scheme+"://"+req.URL.Host != c.origin {
		return nil, ProblemForState(ReasonAddressNotAllowed, "")
	}
	req.Header.Set(headerAuthorization, "Bearer "+key)
	if input != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return req, nil
}

func (c *client) handleResponse(
	ctx context.Context,
	path string,
	res *http.Response,
	admin bool,
	key string,
	out any,
) (http.Header, error) {
	if path == verifyPathSuffix && res.StatusCode != http.StatusOK {
		return nil, c.classifyVerifyError(ctx, res, key)
	}
	switch res.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		if admin {
			c.gate.markRefused(c.origin, key)
			return nil, ProblemForState(StateManagementKeyRefused, "")
		}
		return nil, ProblemForState(StateClientKeyRefused, "")
	case http.StatusNotFound, http.StatusMethodNotAllowed:
		if admin {
			return nil, ProblemForState(StateUpdateRequired, "")
		}
	}
	if res.StatusCode != http.StatusOK {
		return nil, ProblemForState(StateUnreachable, c.origin)
	}
	limit := c.responseLimit()
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, ProblemForState(StateUnreachable, c.origin)
	}
	if int64(len(data)) > limit || json.Unmarshal(data, out) != nil {
		return nil, ProblemForState(StateUnreachable, c.origin)
	}
	return res.Header, nil
}

// classifyVerifyError classifies non-200 responses from POST /v8/management/credentials/verify.
// In CLIProxyAPI (internal/api/handlers/management/auth_files_v8.go:608-639), the handler only
// writes a JSON boolean "verified" (or 404 {"error":"auth file not found"}) after authenticating
// the management key. Any 401/403 without a boolean "verified" field (including empty, invalid,
// or oversized bodies) fails closed and marks the management key refused (invariant 4).
func (c *client) classifyVerifyError(ctx context.Context, res *http.Response, key string) error {
	limit := c.responseLimit()
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden {
			c.gate.markRefused(c.origin, key)
			return ProblemForState(StateManagementKeyRefused, "")
		}
		return ProblemForState(StateUnreachable, c.origin)
	}
	var payload struct {
		Error    string `json:"error"`
		Verified *bool  `json:"verified"`
	}
	hasPayload := int64(len(data)) <= limit &&
		len(bytes.TrimSpace(data)) > 0 &&
		json.Unmarshal(data, &payload) == nil
	if hasPayload && payload.Verified != nil {
		return ProblemForState(StateUnreachable, c.origin)
	}
	switch res.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		c.gate.markRefused(c.origin, key)
		return ProblemForState(StateManagementKeyRefused, "")
	case http.StatusNotFound:
		if hasPayload && strings.EqualFold(strings.TrimSpace(payload.Error), "auth file not found") {
			return ProblemForState(ReasonAccountNotFound, "")
		}
		return ProblemForState(StateUpdateRequired, "")
	case http.StatusMethodNotAllowed:
		return ProblemForState(StateUpdateRequired, "")
	default:
		return ProblemForState(StateUnreachable, c.origin)
	}
}

func (c *client) clean(s string, n int) string {
	if len(s) > n || strings.IndexFunc(s, unicode.IsControl) >= 0 ||
		c.keys.client != "" && strings.Contains(s, c.keys.client) ||
		c.keys.management != "" && strings.Contains(s, c.keys.management) {
		return ""
	}
	return s
}

func (c *client) models(ctx context.Context) (map[string]string, http.Header, error) {
	var result struct {
		Data []struct {
			ID    string
			Owner string `json:"owned_by"`
		}
	}
	h, err := c.request(ctx, "/v1/models", nil, &result)
	if err != nil {
		return nil, nil, err
	}
	if result.Data == nil {
		return nil, nil, ProblemForState(StateUnreachable, c.origin)
	}
	owners := map[string]string{}
	for _, m := range result.Data {
		if id := c.clean(m.ID, 200); id != "" {
			owners[id] = c.clean(m.Owner, 64)
		}
	}
	return owners, h, nil
}

func (c *client) ModelOwners(ctx context.Context) (map[string]string, error) {
	m, _, err := c.models(ctx)
	return m, err
}

func (c *client) Check(ctx context.Context) (ServerInfo, error) {
	owners, h, err := c.models(ctx)
	if err != nil {
		return ServerInfo{}, err
	}
	info := ServerInfo{Owners: owners}
	if c.keys.management != "" {
		info.Accounts, h, err = c.accounts(ctx)
		if err != nil {
			if isManagementKeyRefused(err) {
				return info, err
			}
			return ServerInfo{}, err
		}
		info.Recheck = true
	}
	if v := c.clean(h.Get("X-CPA-VERSION"), 24); serverVersion.MatchString(v) {
		info.Version = v
		major, _, _ := strings.Cut(strings.TrimPrefix(v, "v"), ".")
		n, err := strconv.Atoi(major)
		if err != nil || n < 8 {
			return ServerInfo{}, ProblemForState(StateUpdateRequired, "")
		}
	}
	return info, nil
}

func (c *client) Accounts(ctx context.Context) ([]Account, error) {
	a, _, err := c.accounts(ctx)
	return a, err
}

func (c *client) Verify(ctx context.Context, a Account) error {
	payload := map[string]string{"name": a.name}
	if model := singleQuotaBlockModel(a.Blocks); model != "" {
		payload["model"] = model
	}
	var result struct {
		Success  *bool `json:"success"`
		Verified *bool `json:"verified"`
	}
	_, err := c.request(ctx, verifyPathSuffix, payload, &result)
	if err == nil && ((result.Success != nil && !*result.Success) || (result.Verified != nil && !*result.Verified)) {
		return ProblemForState(StateUnreachable, c.origin)
	}
	return err
}

func singleQuotaBlockModel(blocks []Block) string {
	var model string
	for _, b := range blocks {
		if !b.Quota {
			continue
		}
		if b.Model == "" {
			return ""
		}
		if model != "" && model != b.Model {
			return ""
		}
		model = b.Model
	}
	return model
}

func (c *client) ReadUsage(ctx context.Context, a Account) (UpstreamResponse, error) {
	return c.usage(ctx, a, false)
}

func (c *client) usage(ctx context.Context, a Account, models bool) (UpstreamResponse, error) {
	header := map[string]string{headerAuthorization: "Bearer $TOKEN$"}
	method, url, data := "GET", "", ""
	switch a.Family {
	case ProviderClaude:
		url = "https://api.anthropic.com/api/oauth/usage"
		header["anthropic-beta"] = "oauth-2025-04-20"
	case ProviderCodex:
		url = "https://chatgpt.com/backend-api/wham/usage"
		if a.upstreamID != "" {
			header["Chatgpt-Account-Id"] = a.upstreamID
		}
	case ProviderAgy:
		method = "POST"
		url = "https://daily-cloudcode-pa.googleapis.com/v1internal:retrieveUserQuotaSummary"
		if models {
			url = "https://daily-cloudcode-pa.googleapis.com/v1internal:fetchAvailableModels"
		}
		header["User-Agent"] = "antigravity compozy-provider-usage"
		data = "{}"
		header["Content-Type"] = "application/json"
	default:
		return UpstreamResponse{}, ProblemForState(ReasonProviderUnsupported, "")
	}
	var result struct {
		StatusCode int         `json:"status_code"`
		Header     http.Header `json:"header"`
		Body       string      `json:"body"`
	}
	_, err := c.request(
		ctx,
		management+"requests/api-call",
		map[string]any{"auth_index": a.authIndex, "method": method, "url": url, "header": header, "data": data},
		&result,
	)
	if err != nil {
		return UpstreamResponse{}, err
	}
	if c.keys.client != "" && strings.Contains(result.Body, c.keys.client) ||
		c.keys.management != "" && strings.Contains(result.Body, c.keys.management) {
		return UpstreamResponse{}, ProblemForState(StateUnreachable, c.origin)
	}
	var retryAfter *time.Time
	if result.StatusCode == http.StatusTooManyRequests {
		retryAfter = parseRetryAfterHeader(headerValueFold(result.Header, "Retry-After"), c.nowTime())
	}
	return UpstreamResponse{StatusCode: result.StatusCode, Body: result.Body, RetryAfter: retryAfter}, nil
}

func headerValueFold(h http.Header, name string) string {
	for k, vals := range h {
		if strings.EqualFold(k, name) && len(vals) > 0 {
			return strings.TrimSpace(vals[0])
		}
	}
	return ""
}

func parseRetryAfterHeader(value string, now time.Time) *time.Time {
	if value == "" {
		return nil
	}
	if seconds, err := strconv.ParseInt(value, 10, 64); err == nil && seconds >= 0 {
		seconds = min(seconds, int64(defaultUsageRateLimitCap/time.Second))
		t := now.Add(time.Duration(seconds) * time.Second)
		return &t
	}
	if date, err := http.ParseTime(value); err == nil && !date.Before(now) {
		delay := min(date.Sub(now), defaultUsageRateLimitCap)
		t := now.Add(delay)
		return &t
	}
	return nil
}
