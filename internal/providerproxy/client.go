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
)

const management = "/v8/management/"
const maxBody = 4 << 20

type credentials struct{ client, management string }
type gate struct {
	mu      sync.Mutex
	refused map[[32]byte]bool
}

type client struct {
	origin string
	keys   credentials
	gate   *gate
}

var transport = &http.Transport{MaxResponseHeaderBytes: 64 << 10, IdleConnTimeout: 30 * time.Second}
var serverVersion = regexp.MustCompile(`^v?[0-9]{1,4}\.[0-9]{1,4}\.[0-9]{1,4}$`)

func (c *client) request(ctx context.Context, path string, input, out any) (http.Header, error) {
	if _, ok := config.ProviderProxyOrigin(c.origin); !ok {
		return nil, ProblemForState(ReasonAddressNotAllowed, "")
	}
	key := c.keys.client
	admin := strings.HasPrefix(path, management)
	if admin {
		// Serialize admission through response headers. A queued caller observes any refusal.
		c.gate.mu.Lock()
		defer c.gate.mu.Unlock()
		key = c.keys.management
		if key == "" || c.gate.refused[sha256.Sum256([]byte(key))] {
			return nil, ProblemForState(StateManagementKeyRefused, "")
		}
	} else if key == "" {
		return nil, ProblemForState(StateClientKeyRefused, "")
	}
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
	timeout := 5 * time.Second
	if path == management+"credentials/verify" {
		timeout = time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, c.origin+path, body)
	if err != nil || req.URL.Scheme+"://"+req.URL.Host != c.origin {
		return nil, ProblemForState(ReasonAddressNotAllowed, "")
	}
	req.Header.Set("Authorization", "Bearer "+key)
	if input != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	// RoundTrip never follows a Location header.
	res, err := transport.RoundTrip(req)
	if err != nil {
		return nil, ProblemForState(StateUnreachable, c.origin)
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case 401, 403:
		if admin {
			if c.gate.refused == nil {
				c.gate.refused = make(map[[32]byte]bool)
			}
			c.gate.refused[sha256.Sum256([]byte(key))] = true
			return nil, ProblemForState(StateManagementKeyRefused, "")
		}
		return nil, ProblemForState(StateClientKeyRefused, "")
	case 404, 405:
		if admin {
			return nil, ProblemForState(StateUpdateRequired, "")
		}
	}
	if res.StatusCode != 200 {
		return nil, ProblemForState(StateUnreachable, c.origin)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxBody+1))
	if err != nil || len(data) > maxBody || json.Unmarshal(data, out) != nil {
		return nil, ProblemForState(StateUnreachable, c.origin)
	}
	return res.Header, nil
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
		n, _ := strconv.Atoi(major)
		if n < 8 {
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
	var result struct{ Success *bool }
	_, err := c.request(ctx, management+"credentials/verify", map[string]string{"name": a.name}, &result)
	if err == nil && result.Success != nil && !*result.Success {
		return ProblemForState(StateUnreachable, c.origin)
	}
	return err
}

func (c *client) ReadUsage(ctx context.Context, a Account) (UpstreamResponse, error) {
	return c.usage(ctx, a, false)
}

func (c *client) usage(ctx context.Context, a Account, models bool) (UpstreamResponse, error) {
	header := map[string]string{"Authorization": "Bearer $TOKEN$"}
	method, url, data := "GET", "", ""
	switch a.Family {
	case "claude":
		url = "https://api.anthropic.com/api/oauth/usage"
		header["anthropic-beta"] = "oauth-2025-04-20"
	case "codex":
		url = "https://chatgpt.com/backend-api/wham/usage"
		if a.upstreamID != "" {
			header["Chatgpt-Account-Id"] = a.upstreamID
		}
	case "agy":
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
		StatusCode int    `json:"status_code"`
		Body       string `json:"body"`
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
	if strings.Contains(result.Body, c.keys.client) || strings.Contains(result.Body, c.keys.management) {
		return UpstreamResponse{}, ProblemForState(StateUnreachable, c.origin)
	}
	return UpstreamResponse{StatusCode: result.StatusCode, Body: result.Body}, nil
}

// ReadAgyModels gets the model windows separately from the account quota summary.
func (s *Service) ReadAgyModels(ctx context.Context, a Account) (UpstreamResponse, error) {
	cl, current, err := s.account(a.ID)
	if err != nil {
		return UpstreamResponse{}, err
	}
	if current.Family != "agy" {
		return UpstreamResponse{}, ProblemForState(ReasonProviderUnsupported, "")
	}
	return cl.usage(ctx, current, true)
}
