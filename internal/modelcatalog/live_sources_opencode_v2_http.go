package modelcatalog

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const openCodeV2PluginPollInterval = 50 * time.Millisecond

// redactedError exposes only a redacted message while preserving Unwrap for errors.Is/errors.AsType.
type redactedError struct {
	message string
	cause   error
}

func (e *redactedError) Error() string { return e.message }
func (e *redactedError) Unwrap() error { return e.cause }

func openCodeV2RedactedError(prefix string, err error, password string, env []string) error {
	return &redactedError{
		message: fmt.Sprintf("%s: %s", prefix, openCodeV2RedactDetail(firstNonEmptyLine(err.Error()), password, env)),
		cause:   err,
	}
}

func openCodeV2WaitForPlugins(
	ctx context.Context,
	client *http.Client,
	baseURL string,
	cwd string,
	password string,
	env []string,
	timeout time.Duration,
	pollInterval time.Duration,
) error {
	if pollInterval <= 0 {
		pollInterval = openCodeV2PluginPollInterval
	}
	endpoint := openCodeV2Endpoint(baseURL, "/api/plugin", cwd)
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	for {
		status, body, err := openCodeV2HTTPGet(ctx, client, endpoint, password)
		if ctxErr := openCodeV2ContextError(ctx, timeout); ctxErr != nil {
			return ctxErr
		}
		if err != nil {
			return openCodeV2RedactedError(
				"model catalog: OpenCode v2 plugin readiness check failed",
				err, password, env,
			)
		}
		switch status {
		case http.StatusOK:
			ready, parseErr := openCodeV2PluginReady(body)
			if parseErr != nil {
				return openCodeV2RedactedError(
					"model catalog: OpenCode v2 plugin readiness check failed",
					parseErr, password, env,
				)
			}
			if ready {
				return nil
			}
		case http.StatusNotFound:
			return nil
		default:
			return fmt.Errorf(
				"model catalog: OpenCode v2 plugin readiness check failed: HTTP %d",
				status,
			)
		}
		select {
		case <-ctx.Done():
			return openCodeV2ContextError(ctx, timeout)
		case <-ticker.C:
		}
	}
}

func openCodeV2FetchModel(
	ctx context.Context,
	client *http.Client,
	baseURL string,
	cwd string,
	password string,
	env []string,
	timeout time.Duration,
) (string, error) {
	endpoint := openCodeV2Endpoint(baseURL, "/api/model", cwd)
	status, body, err := openCodeV2HTTPGet(ctx, client, endpoint, password)
	if ctxErr := openCodeV2ContextError(ctx, timeout); ctxErr != nil {
		return "", ctxErr
	}
	if err != nil {
		return "", openCodeV2RedactedError("model catalog: OpenCode v2 model request failed", err, password, env)
	}
	if status != http.StatusOK {
		return "", fmt.Errorf("model catalog: OpenCode v2 model request failed: HTTP %d", status)
	}
	return string(body), nil
}

func openCodeV2HTTPGet(
	ctx context.Context,
	client *http.Client,
	endpoint string,
	password string,
) (status int, body []byte, err error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, http.NoBody)
	if err != nil {
		return 0, nil, err
	}
	request.SetBasicAuth(openCodeV2ServerUsername, password)
	response, err := client.Do(request)
	if err != nil {
		return 0, nil, err
	}
	defer func() {
		err = errors.Join(err, response.Body.Close())
	}()
	if response.StatusCode != http.StatusOK {
		return response.StatusCode, nil, nil
	}
	payload, readErr := io.ReadAll(io.LimitReader(response.Body, int64(maxLiveDiscoveryPayloadSize)+1))
	if readErr != nil {
		return response.StatusCode, nil, readErr
	}
	if len(payload) > maxLiveDiscoveryPayloadSize {
		return response.StatusCode, nil, fmt.Errorf("response body exceeds %d bytes", maxLiveDiscoveryPayloadSize)
	}
	return response.StatusCode, payload, nil
}

func openCodeV2HTTPClient(timeout time.Duration) (*http.Client, *http.Transport) {
	transport := &http.Transport{Proxy: nil}
	if base, ok := http.DefaultTransport.(*http.Transport); ok {
		transport = base.Clone()
		transport.Proxy = nil
	}
	return &http.Client{
		Transport: transport,
		Timeout:   timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}, transport
}

func openCodeV2Endpoint(baseURL string, path string, cwd string) string {
	query := url.Values{"location[directory]": []string{cwd}}
	return baseURL + path + "?" + query.Encode()
}

func openCodeV2PluginReady(payload []byte) (bool, error) {
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(payload, &envelope); err != nil {
		return false, fmt.Errorf("malformed readiness response: %w", err)
	}
	data, ok := envelope["data"]
	if !ok {
		return false, errors.New("malformed readiness response: missing data")
	}
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return false, nil
	}
	var entries []json.RawMessage
	if err := json.Unmarshal(trimmed, &entries); err != nil {
		return false, fmt.Errorf("malformed readiness response: %w", err)
	}
	return len(entries) > 0, nil
}

func openCodeV2ParseHandshakeLine(line []byte) (string, bool, bool) {
	trimmed := bytes.TrimSpace(line)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return "", false, false
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &object); err != nil {
		return "", false, false
	}
	rawURL, ok := object["url"]
	if !ok {
		return "", false, false
	}
	var urlText string
	if err := json.Unmarshal(rawURL, &urlText); err != nil || urlText == "" {
		return "", false, false
	}
	baseURL, valid := openCodeV2ValidateURL(urlText)
	return baseURL, valid, true
}

func openCodeV2ValidateURL(raw string) (string, bool) {
	if strings.ContainsAny(raw, "?#") {
		return "", false
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "http" || parsed.Opaque != "" || parsed.User != nil {
		return "", false
	}
	if !openCodeV2HasEmptyPathAndQuery(parsed) {
		return "", false
	}
	if !isOpenCodeV2LoopbackHost(parsed.Hostname()) || !isOpenCodeV2Port(parsed.Port()) {
		return "", false
	}
	return parsed.Scheme + "://" + parsed.Host, true
}

func openCodeV2HasEmptyPathAndQuery(parsed *url.URL) bool {
	if parsed.Host == "" || parsed.RawQuery != "" || parsed.ForceQuery ||
		parsed.Fragment != "" || parsed.RawFragment != "" {
		return false
	}
	if parsed.Path != "" && parsed.Path != "/" {
		return false
	}
	return parsed.RawPath == "" || parsed.RawPath == "/"
}

func isOpenCodeV2LoopbackHost(host string) bool {
	switch strings.ToLower(host) {
	case "127.0.0.1", "::1", "localhost":
		return true
	default:
		return false
	}
}

func isOpenCodeV2Port(portText string) bool {
	if portText == "" || strings.Trim(portText, "0123456789") != "" {
		return false
	}
	port, err := strconv.Atoi(portText)
	return err == nil && port >= 1 && port <= 65535
}
