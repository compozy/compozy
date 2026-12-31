package agybridge

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"unicode"

	"github.com/compozy/compozy/internal/config"
)

const (
	actionGenerateContent       = "generateContent"
	actionStreamGenerateContent = "streamGenerateContent"
	actionCountTokens           = "countTokens"
)

var redactedPlaceholder = []byte("[redacted]")

type upstreamOrigin struct {
	scheme string
	host   string
}

func (o upstreamOrigin) valid() bool {
	if o.scheme == "" || o.host == "" {
		return false
	}
	_, ok := config.ProviderProxyOrigin(o.scheme + "://" + o.host)
	return ok
}

func parseTrustedUpstreamOrigin(raw string) (upstreamOrigin, bool) {
	trimmed := strings.TrimSpace(raw)
	if _, ok := config.ProviderProxyOrigin(trimmed); !ok {
		return upstreamOrigin{}, false
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" ||
		parsed.User != nil || parsed.Path != "" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return upstreamOrigin{}, false
	}
	return upstreamOrigin{
		scheme: parsed.Scheme,
		host:   parsed.Host,
	}, true
}

func parseModelActionPath(path string) (model, action string, ok bool) {
	rest, found := strings.CutPrefix(path, modelsActionPrefix)
	if !found || rest == "" {
		return "", "", false
	}
	model, rawAction, found := strings.Cut(rest, ":")
	if !found {
		return "", "", false
	}
	switch rawAction {
	case actionGenerateContent:
		action = actionGenerateContent
	case actionStreamGenerateContent:
		action = actionStreamGenerateContent
	case actionCountTokens:
		action = actionCountTokens
	default:
		return "", "", false
	}
	if !isSafeModelPathSegment(model) {
		return "", "", false
	}
	return model, action, true
}

func isSafeModelPathSegment(model string) bool {
	if model == "" || len(model) > 200 || model == "." || model == ".." || strings.Contains(model, "..") {
		return false
	}
	for _, r := range model {
		if unicode.IsControl(r) || r == '/' || r == '\\' || r == '?' || r == '#' || r == '%' || r == ':' {
			return false
		}
	}
	return true
}

func allowedUpstreamQuery(incoming url.Values) string {
	switch strings.TrimSpace(incoming.Get("alt")) {
	case "sse":
		return "alt=sse"
	case "json":
		return "alt=json"
	default:
		return ""
	}
}

func buildUpstreamActionURL(
	origin upstreamOrigin,
	model string,
	action string,
	rawQuery string,
) (*url.URL, error) {
	if !origin.valid() || !isSafeModelPathSegment(model) {
		return nil, ErrRouteUnavailable
	}
	var canonicalAction string
	switch action {
	case actionGenerateContent:
		canonicalAction = actionGenerateContent
	case actionStreamGenerateContent:
		canonicalAction = actionStreamGenerateContent
	case actionCountTokens:
		canonicalAction = actionCountTokens
	default:
		return nil, ErrRouteUnavailable
	}
	escapedModel := url.PathEscape(model)
	path := modelsActionPrefix + model + ":" + canonicalAction
	rawPath := ""
	if escapedModel != model {
		rawPath = modelsActionPrefix + escapedModel + ":" + canonicalAction
	}
	target := &url.URL{
		Scheme:   origin.scheme,
		Host:     origin.host,
		Path:     path,
		RawPath:  rawPath,
		RawQuery: rawQuery,
	}
	if target.Scheme != origin.scheme || target.Host != origin.host ||
		target.User != nil || target.Opaque != "" || target.Fragment != "" {
		return nil, ErrRouteUnavailable
	}
	return target, nil
}

func copyRedactedResponseHeaders(dst, src http.Header, secret string) {
	for _, key := range []string{"Content-Type", "Retry-After", "X-Request-Id"} {
		if value := src.Get(key); value != "" {
			if secret != "" {
				value = strings.ReplaceAll(value, secret, "[redacted]")
			}
			dst.Set(key, value)
		}
	}
}

// streamRedactedResponseBody streams src to w while scrubbing any occurrence of secret (including
// across chunk boundaries) without buffering safe SSE chunks until EOF.
func streamRedactedResponseBody(w http.ResponseWriter, src io.Reader, secret string) {
	flusher, canFlush := w.(http.Flusher)
	secretBytes := []byte(secret)
	buf := make([]byte, streamCopyBufferSize)
	var pending []byte

	writeChunk := func(data []byte) bool {
		if len(data) == 0 {
			return true
		}
		if _, err := w.Write(data); err != nil {
			return false
		}
		if canFlush {
			flusher.Flush()
		}
		return true
	}

	for {
		n, readErr := src.Read(buf)
		if n > 0 {
			combined := make([]byte, 0, len(pending)+n)
			combined = append(combined, pending...)
			combined = append(combined, buf[:n]...)
			pending = nil

			if len(secretBytes) > 0 {
				combined = bytes.ReplaceAll(combined, secretBytes, redactedPlaceholder)
				if readErr == nil {
					if hold := matchingSecretPrefixLen(combined, secretBytes); hold > 0 {
						split := len(combined) - hold
						pending = append([]byte(nil), combined[split:]...)
						combined = combined[:split]
					}
				}
			}
			if !writeChunk(combined) {
				return
			}
		}
		if readErr != nil {
			if len(pending) > 0 {
				if len(secretBytes) > 0 {
					pending = bytes.ReplaceAll(pending, secretBytes, redactedPlaceholder)
				}
				_ = writeChunk(pending)
			}
			return
		}
	}
}

func matchingSecretPrefixLen(data, secret []byte) int {
	maxLen := min(len(data), len(secret)-1)
	for n := maxLen; n > 0; n-- {
		if bytes.Equal(data[len(data)-n:], secret[:n]) {
			return n
		}
	}
	return 0
}

func (b *Bridge) readActionRequestBody(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	if r.ContentLength > b.maxBodyBytes {
		b.writeGenAIError(
			w,
			http.StatusRequestEntityTooLarge,
			"INVALID_ARGUMENT",
			"Request body exceeds the 128 MiB limit.",
		)
		return nil, false
	}
	limited := http.MaxBytesReader(w, r.Body, b.maxBodyBytes)
	body, err := io.ReadAll(limited)
	if err != nil {
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			b.writeGenAIError(
				w,
				http.StatusRequestEntityTooLarge,
				"INVALID_ARGUMENT",
				"Request body exceeds the 128 MiB limit.",
			)
			return nil, false
		}
		b.writeGenAIError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "Failed to read request body.")
		return nil, false
	}
	return body, true
}

func extractRequestToken(r *http.Request) string {
	if auth := strings.TrimSpace(r.Header.Get("Authorization")); auth != "" {
		scheme, token, ok := strings.Cut(auth, " ")
		if ok && strings.EqualFold(strings.TrimSpace(scheme), "Bearer") {
			return strings.TrimSpace(token)
		}
	}
	return strings.TrimSpace(r.Header.Get("x-goog-api-key"))
}

func (b *Bridge) forwardModelAction(
	w http.ResponseWriter,
	r *http.Request,
	binding tokenBinding,
	targetModel string,
	action string,
	body []byte,
) {
	targetURL, err := buildUpstreamActionURL(binding.origin, targetModel, action, allowedUpstreamQuery(r.URL.Query()))
	if err != nil {
		b.writeGenAIError(w, http.StatusBadGateway, "UNAVAILABLE", "The provider proxy address is invalid.")
		return
	}
	upReq, err := http.NewRequestWithContext(r.Context(), http.MethodPost, targetURL.String(), bytes.NewReader(body))
	if err != nil || upReq.URL.Scheme != binding.origin.scheme || upReq.URL.Host != binding.origin.host ||
		upReq.URL.User != nil || upReq.URL.Opaque != "" || upReq.URL.Fragment != "" {
		b.writeGenAIError(w, http.StatusBadGateway, "UNAVAILABLE", "The provider proxy address is invalid.")
		return
	}
	upReq.Header.Set("Authorization", "Bearer "+binding.clientKey)
	if contentType := strings.TrimSpace(r.Header.Get("Content-Type")); contentType != "" {
		upReq.Header.Set("Content-Type", contentType)
	} else {
		upReq.Header.Set("Content-Type", "application/json")
	}
	if accept := strings.TrimSpace(r.Header.Get("Accept")); accept != "" {
		upReq.Header.Set("Accept", accept)
	}

	// RoundTrip never follows Location redirects.
	resp, err := b.transport.RoundTrip(upReq)
	if err != nil {
		if r.Context().Err() != nil {
			return
		}
		b.writeGenAIError(w, http.StatusBadGateway, "UNAVAILABLE", "The provider proxy does not answer.")
		return
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		b.writeGenAIError(w, http.StatusBadGateway, "UNAVAILABLE", "The provider proxy redirected the request.")
		return
	}
	copyRedactedResponseHeaders(w.Header(), resp.Header, binding.clientKey)
	w.WriteHeader(resp.StatusCode)
	streamRedactedResponseBody(w, resp.Body, binding.clientKey)
}

func (b *Bridge) writeGenAIError(w http.ResponseWriter, status int, grpcStatus, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]any{
			"code":    status,
			"message": message,
			"status":  grpcStatus,
		},
	}); err != nil && b != nil && b.logger != nil {
		b.logger.Debug("agybridge: write error response", "status", status, "error", err)
	}
}
