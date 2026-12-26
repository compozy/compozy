package github

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/diagnostics"
	extensioncontract "github.com/compozy/compozy/internal/extension/contract"
)

const (
	githubAPIRoot       = "https://api.github.com"
	githubRequestLimit  = 10 * time.Second
	githubResponseLimit = 1 << 20
	// githubValidationLimit bounds the reason that a refused request adds to an error message.
	githubValidationLimit = 512
)

type githubClient struct {
	baseURL string
	client  *http.Client
	logger  *slog.Logger
}

type githubAPIError struct {
	retryAfter *time.Time
	cause      string
	detail     string
	status     int
}

func (e *githubAPIError) Error() string {
	message := fmt.Sprintf("github forge: request failed with status %d", e.status)
	if e.detail != "" {
		message += ": " + e.detail
	}
	return message
}

func newGitHubClient() githubClient {
	return githubClient{
		baseURL: githubAPIRoot,
		client: &http.Client{
			Timeout:       githubRequestLimit,
			CheckRedirect: followRepositoryRedirect,
		},
	}
}

// Only a read may follow a repository rename. The first URL is rooted at the API origin.
func followRepositoryRedirect(next *http.Request, via []*http.Request) error {
	if len(via) == 0 || len(via) > 3 || via[0].Method != http.MethodGet || next.Method != http.MethodGet ||
		next.URL.User != nil || !strings.EqualFold(next.URL.Scheme, via[0].URL.Scheme) ||
		!strings.EqualFold(next.URL.Host, via[0].URL.Host) {
		return errors.New("github forge: refused repository redirect")
	}
	return nil
}

func (c githubClient) request(
	ctx context.Context,
	method string,
	path string,
	token string,
	requestBody any,
	responseBody any,
) error {
	return c.requestWithHeaders(ctx, method, path, token, requestBody, responseBody, nil)
}

func (c githubClient) requestWithHeaders(
	ctx context.Context, method, path, token string, requestBody, responseBody any, headers *http.Header,
) (resultErr error) {
	var body io.Reader
	if requestBody != nil {
		encoded, err := json.Marshal(requestBody)
		if err != nil {
			return fmt.Errorf("github forge: encode request: %w", err)
		}
		body = bytes.NewReader(encoded)
	}
	request, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.baseURL, "/")+path, body)
	if err != nil {
		return fmt.Errorf("github forge: build request: %w", err)
	}
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	request.Header.Set("User-Agent", "compozy-forge-github")
	if requestBody != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	var status int
	var header http.Header
	var payload []byte
	defer func() { c.logCall(ctx, method, path, status, header, payload, resultErr) }()
	response, err := c.client.Do(request)
	if err != nil {
		return fmt.Errorf("github forge: send request: %w", err)
	}
	status, header = response.StatusCode, response.Header
	defer func() {
		if _, drainErr := io.CopyN(io.Discard, response.Body, 4096); drainErr != nil && !errors.Is(drainErr, io.EOF) {
			slog.DebugContext(ctx, "forge.response_drain", "failed", true)
		}
		if closeErr := response.Body.Close(); closeErr != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("github forge: close response: %w", closeErr))
		}
	}()
	if headers != nil {
		*headers = response.Header.Clone()
	}
	limited := io.LimitReader(response.Body, githubResponseLimit+1)
	payload, err = io.ReadAll(limited)
	if err != nil {
		return fmt.Errorf("github forge: read response: %w", err)
	}
	if len(payload) > githubResponseLimit {
		return errors.New("github forge: response exceeds size limit")
	}
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return classifyGitHubResponse(response.StatusCode, response.Header, payload, time.Now())
	}
	if responseBody == nil || len(payload) == 0 {
		return nil
	}
	if err := json.Unmarshal(payload, responseBody); err != nil {
		return fmt.Errorf("github forge: decode response: %w", err)
	}
	return nil
}

// classifyGitHubResponse separates rate limits from other refusals. GitHub answers both primary and
// secondary limits with 403 or 429; a 403 is a rate limit only when its headers or message say so,
// so a permission refusal is not mistaken for one.
func classifyGitHubResponse(status int, header http.Header, payload []byte, now time.Time) error {
	failure := &githubAPIError{status: status}
	switch {
	case status == http.StatusUnauthorized:
		failure.cause = extensioncontract.ForgeCauseCredentialExpired
	case status == http.StatusTooManyRequests ||
		(status == http.StatusForbidden && githubRateLimitSignalled(header, payload)):
		failure.cause = extensioncontract.ForgeCauseRateLimited
		failure.retryAfter = githubRetryAfter(header, now)
	case status == http.StatusForbidden && strings.TrimSpace(header.Get("X-GitHub-SSO")) != "":
		failure.cause = extensioncontract.ForgeCauseSSORequired
	case status == http.StatusForbidden:
		failure.cause = extensioncontract.ForgeCauseAccessDenied
	case status == http.StatusNotFound:
		failure.cause = extensioncontract.ForgeCauseRepositoryNotFound
	case status == http.StatusUnprocessableEntity:
		failure.detail = githubValidationDetail(payload)
	}
	return failure
}

// githubValidationDetail returns why GitHub refused a request as invalid. An entry of errors is a
// sentence, an object with a message, or an object with only a field and a code.
func githubValidationDetail(payload []byte) string {
	var refusal struct {
		Message string            `json:"message"`
		Errors  []json.RawMessage `json:"errors"`
	}
	if err := json.Unmarshal(payload, &refusal); err != nil {
		return ""
	}
	reasons := []string{refusal.Message}
	for _, raw := range refusal.Errors {
		var entry struct {
			Field   string `json:"field"`
			Code    string `json:"code"`
			Message string `json:"message"`
		}
		var sentence string
		if err := json.Unmarshal(raw, &sentence); err != nil {
			if err := json.Unmarshal(raw, &entry); err != nil {
				continue
			}
			sentence = cmp.Or(entry.Message, strings.TrimSpace(entry.Field+" "+entry.Code))
		}
		reasons = append(reasons, sentence)
	}
	reasons = slices.DeleteFunc(reasons, func(reason string) bool { return strings.TrimSpace(reason) == "" })
	return diagnostics.RedactAndBound(strings.Join(reasons, "; "), githubValidationLimit)
}

func githubRateLimitSignalled(header http.Header, payload []byte) bool {
	return strings.TrimSpace(header.Get("X-RateLimit-Remaining")) == "0" ||
		strings.TrimSpace(header.Get("Retry-After")) != "" ||
		strings.Contains(strings.ToLower(string(payload)), "rate limit")
}

// githubRetryAfter returns when GitHub accepts requests again. Retry-After, which secondary limits send,
// applies; while the primary quota is exhausted the later of it and X-RateLimit-Reset wins, so a short
// Retry-After never reopens reads early. A secondary limit with quota left uses only Retry-After, and nil
// leaves the wait to the daemon's one-minute fallback, as GitHub advises.
func githubRetryAfter(header http.Header, now time.Time) *time.Time {
	var retryAt *time.Time
	if value := strings.TrimSpace(header.Get("Retry-After")); value != "" {
		if seconds, err := strconv.Atoi(value); err == nil && seconds >= 0 {
			retryAt = new(now.Add(time.Duration(seconds) * time.Second).UTC())
		} else if at, err := http.ParseTime(value); err == nil {
			retryAt = new(at.UTC())
		}
	}
	remaining := strings.TrimSpace(header.Get("X-RateLimit-Remaining"))
	reset, err := strconv.ParseInt(header.Get("X-RateLimit-Reset"), 10, 64)
	if err != nil || reset <= 0 || (remaining != "" && remaining != "0") {
		return retryAt
	}
	resetAt := time.Unix(reset, 0).UTC()
	if retryAt == nil || resetAt.After(*retryAt) {
		return &resetAt
	}
	return retryAt
}

func repositoryAPIPath(repo repository, suffix string) string {
	return "/repos/" + url.PathEscape(repo.owner) + "/" + url.PathEscape(repo.name) + suffix
}

func pullListPath(repo repository, branch, state string) string {
	head := branch
	if !strings.Contains(head, ":") {
		head = repo.owner + ":" + branch
	}
	query := url.Values{
		"head":     []string{head},
		"state":    []string{state},
		"per_page": []string{strconv.Itoa(100)},
	}
	return repositoryAPIPath(repo, "/pulls?") + query.Encode()
}

func matchesHeadRepository(repo repository, branch, fullName string) bool {
	owner, _, qualified := strings.Cut(branch, ":")
	if !qualified {
		return strings.EqualFold(fullName, repo.owner+"/"+repo.name)
	}
	headOwner, _, valid := strings.Cut(fullName, "/")
	return valid && strings.EqualFold(headOwner, owner)
}

func pullHeadBranch(selector string) string {
	if _, branch, qualified := strings.Cut(selector, ":"); qualified {
		return branch
	}
	return selector
}
