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
)

type credentials struct{ client, management string }
type gate struct {
	mu      ctxlock.Mutex
	usageMu ctxlock.Mutex
	stateMu sync.Mutex
	refused map[[32]byte]bool
}

func (g *gate) lockFor(path string) *ctxlock.Mutex {
	if path == apiCallPathSuffix {
		return &g.usageMu
	}
	return &g.mu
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
	if path == management+"credentials/verify" {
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
	reqCtx, cancel := context.WithTimeout(ctx, c.timeoutFor(path))
	defer cancel()
	admin := strings.HasPrefix(path, management)
	if admin {
		// Serialize control and usage management paths separately so slow usage reads never block
		// route health checks while both paths share refusal suppression and stay bounded.
		lock := c.gate.lockFor(path)
		if err := lock.LockContext(reqCtx); err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, ProblemForState(StateUnreachable, c.origin)
		}
		defer lock.Unlock()
	}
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

func (c *client) selectKey(admin bool) (string, error) {
	if admin {
		key := c.keys.management
		if key == "" || c.gate.isRefused(c.origin, key) {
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
	switch res.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		if admin {
			c.gate.markRefused(c.origin, key)
			return nil, ProblemForState(StateManagementKeyRefused, "")
		}
		return nil, ProblemForState(StateClientKeyRefused, "")
	case http.StatusNotFound:
		if admin {
			if path == management+"credentials/verify" {
				return nil, c.classifyVerifyNotFound(ctx, res.Body)
			}
			return nil, ProblemForState(StateUpdateRequired, "")
		}
	case http.StatusMethodNotAllowed:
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

// classifyVerifyNotFound separates a deleted credential 404 ({"error":"auth file not found"} in
// CLIProxyAPI internal/api/handlers/management/auth_files_v8.go:608-612) and upstream verify 404
// ({"status":"error","verified":false} at lines 627-638) from a missing verify endpoint.
func (c *client) classifyVerifyNotFound(ctx context.Context, body io.Reader) error {
	limit := c.responseLimit()
	data, err := io.ReadAll(io.LimitReader(body, limit+1))
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return ProblemForState(StateUnreachable, c.origin)
	}
	if int64(len(data)) <= limit && len(bytes.TrimSpace(data)) > 0 {
		var payload struct {
			Error    string `json:"error"`
			Status   string `json:"status"`
			Verified *bool  `json:"verified"`
		}
		if json.Unmarshal(data, &payload) == nil {
			if strings.EqualFold(strings.TrimSpace(payload.Error), "auth file not found") {
				return ProblemForState(ReasonAccountNotFound, "")
			}
			if (payload.Verified != nil && !*payload.Verified) ||
				strings.EqualFold(strings.TrimSpace(payload.Status), "error") {
				return ProblemForState(StateUnreachable, c.origin)
			}
		}
	}
	return ProblemForState(StateUpdateRequired, "")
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
	_, err := c.request(ctx, management+"credentials/verify", payload, &result)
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
