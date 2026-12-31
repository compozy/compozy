package agybridge

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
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

var redactedPlaceholder = []byte(redactedString)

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
	if !matchesTrustedOrigin(target, origin) {
		return nil, ErrRouteUnavailable
	}
	return target, nil
}

func copyRedactedResponseHeaders(dst, src http.Header, secret string) {
	for _, key := range []string{headerContentType, "Retry-After", "X-Request-Id"} {
		if value := src.Get(key); value != "" {
			if secret != "" {
				value = strings.ReplaceAll(value, secret, redactedString)
			}
			dst.Set(key, value)
		}
	}
}

type responseEncoding uint8

const (
	responseEncodingIdentity responseEncoding = iota
	responseEncodingGzip
	responseEncodingUnsupported
)

func classifyResponseEncoding(h http.Header) responseEncoding {
	values := h.Values(headerContentEncoding)
	if len(values) == 0 || (len(values) == 1 && strings.TrimSpace(values[0]) == "") {
		return responseEncodingIdentity
	}
	var tokens []string
	for _, raw := range values {
		for part := range strings.SplitSeq(raw, ",") {
			token := strings.ToLower(strings.TrimSpace(part))
			if token == "" {
				return responseEncodingUnsupported
			}
			tokens = append(tokens, token)
		}
	}
	if len(tokens) != 1 {
		return responseEncodingUnsupported
	}
	switch tokens[0] {
	case encodingIdentity:
		return responseEncodingIdentity
	case encodingGzip:
		return responseEncodingGzip
	default:
		return responseEncodingUnsupported
	}
}

func (b *Bridge) openDecodedResponseBody(
	w http.ResponseWriter,
	resp *http.Response,
) (io.Reader, func(), bool, bool) {
	switch classifyResponseEncoding(resp.Header) {
	case responseEncodingIdentity:
		return resp.Body, func() {}, false, true
	case responseEncodingGzip:
		gz, err := gzip.NewReader(resp.Body)
		if err != nil {
			b.logger.Debug("agybridge: invalid gzip upstream response", "status", resp.StatusCode, logKeyError, err)
			b.writeGenAIError(
				w,
				http.StatusBadGateway,
				errCodeUnavailable,
				"The provider proxy returned an invalid compressed response.",
			)
			return nil, nil, false, false
		}
		cleanup := func() {
			if closeErr := gz.Close(); closeErr != nil {
				b.logger.Debug("agybridge: close gzip response reader", logKeyError, closeErr)
			}
		}
		return gz, cleanup, true, true
	default:
		b.logger.Debug("agybridge: unsupported upstream content encoding", "status", resp.StatusCode)
		b.writeGenAIError(
			w,
			http.StatusBadGateway,
			errCodeUnavailable,
			"The provider proxy returned an unsupported content encoding.",
		)
		return nil, nil, false, false
	}
}

// streamRedactedResponseBody streams src to w while scrubbing any occurrence of secret (including
// across chunk boundaries) without buffering safe SSE chunks until EOF.
// It returns a non-nil error only when reading src fails with a non-EOF error.
func streamRedactedResponseBody(w http.ResponseWriter, src io.Reader, secret string) error {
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
				if !errors.Is(readErr, io.EOF) {
					if hold := matchingSecretPrefixLen(combined, secretBytes); hold > 0 {
						split := len(combined) - hold
						pending = append([]byte(nil), combined[split:]...)
						combined = combined[:split]
					}
				}
			}
			if !writeChunk(combined) {
				return nil
			}
		}
		if readErr != nil {
			if !errors.Is(readErr, io.EOF) {
				return readErr
			}
			if len(pending) > 0 {
				if len(secretBytes) > 0 {
					pending = bytes.ReplaceAll(pending, secretBytes, redactedPlaceholder)
				}
				if !writeChunk(pending) {
					return nil
				}
			}
			return nil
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

func (b *Bridge) readRequestBody(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	if r.ContentLength > b.maxBodyBytes {
		b.writeGenAIError(
			w,
			http.StatusRequestEntityTooLarge,
			errCodeInvalidArgument,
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
				errCodeInvalidArgument,
				"Request body exceeds the 128 MiB limit.",
			)
			return nil, false
		}
		b.writeGenAIError(w, http.StatusBadRequest, errCodeInvalidArgument, "Failed to read request body.")
		return nil, false
	}
	return body, true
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
		b.writeGenAIError(w, http.StatusBadGateway, errCodeUnavailable, msgInvalidProxyAddress)
		return
	}

	reqCtx, cleanup := requestContextWithBinding(r.Context(), binding.ctx)
	defer cleanup()

	upReq, err := http.NewRequestWithContext(reqCtx, http.MethodPost, targetURL.String(), bytes.NewReader(body))
	if err != nil || !matchesTrustedOrigin(upReq.URL, binding.origin) {
		b.writeGenAIError(w, http.StatusBadGateway, errCodeUnavailable, msgInvalidProxyAddress)
		return
	}
	upReq.Header.Set(headerAuthorization, bearerPrefix+binding.clientKey)
	upReq.Header.Set(headerAcceptEncoding, encodingIdentity)
	if contentType := strings.TrimSpace(r.Header.Get(headerContentType)); contentType != "" {
		upReq.Header.Set(headerContentType, contentType)
	} else {
		upReq.Header.Set(headerContentType, contentTypeJSON)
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
		if binding.ctx != nil && binding.ctx.Err() != nil {
			b.writeGenAIError(w, http.StatusUnauthorized, errCodeUnauthenticated, "Bridge token was revoked.")
			return
		}
		b.writeGenAIError(w, http.StatusBadGateway, errCodeUnavailable, "The provider proxy does not answer.")
		return
	}
	defer func() {
		if closeErr := resp.Body.Close(); closeErr != nil {
			b.logger.Debug("agybridge: close upstream response body", logKeyError, closeErr)
		}
	}()

	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		b.writeGenAIError(w, http.StatusBadGateway, errCodeUnavailable, "The provider proxy redirected the request.")
		return
	}
	bodySrc, closeBodySrc, _, ok := b.openDecodedResponseBody(w, resp)
	if !ok {
		return
	}
	defer closeBodySrc()
	copyRedactedResponseHeaders(w.Header(), resp.Header, binding.clientKey)
	w.WriteHeader(resp.StatusCode)
	if streamErr := streamRedactedResponseBody(w, bodySrc, binding.clientKey); streamErr != nil {
		b.logger.Debug("agybridge: stream upstream response body", "status", resp.StatusCode, logKeyError, streamErr)
	}
}

func (b *Bridge) writeGenAIError(w http.ResponseWriter, status int, grpcStatus, message string) {
	w.Header().Set(headerContentType, contentTypeJSON)
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(map[string]any{
		logKeyError: map[string]any{
			"code":    status,
			"message": message,
			"status":  grpcStatus,
		},
	}); err != nil && b != nil && b.logger != nil {
		b.logger.Debug("agybridge: write error response", "status", status, logKeyError, err)
	}
}

func (b *Bridge) resolveModelsForBinding(ctx context.Context, binding tokenBinding) []string {
	if b.models != nil && binding.routeID != "" {
		if models, ok := b.models(ctx, binding.routeID); ok && len(models) > 0 {
			return models
		}
		return binding.models
	}
	if b.models == nil && b.upstream != nil {
		if up, err := b.upstream(ctx); err == nil && sameBoundRoute(binding, up) && len(up.Models) > 0 {
			return up.Models
		}
	}
	return binding.models
}

func sameBoundRoute(binding tokenBinding, up Upstream) bool {
	if strings.TrimSpace(up.BaseURL) != binding.baseURL || strings.TrimSpace(up.ClientKey) != binding.clientKey {
		return false
	}
	if binding.routeID != "" && strings.TrimSpace(up.RouteID) != binding.routeID {
		return false
	}
	return true
}

func (b *Bridge) handleListModels(w http.ResponseWriter, r *http.Request, binding tokenBinding) {
	models := b.resolveModelsForBinding(r.Context(), binding)
	payload, err := genAIModelsPayload(AdvertisedModels(models))
	if err != nil {
		b.writeGenAIError(w, http.StatusInternalServerError, "INTERNAL", "Failed to encode model list.")
		return
	}
	w.Header().Set(headerContentType, contentTypeJSON)
	w.WriteHeader(http.StatusOK)
	if _, writeErr := w.Write(payload); writeErr != nil {
		b.logger.Debug("agybridge: write model list response", logKeyError, writeErr)
	}
}

func (b *Bridge) handleModelAction(
	w http.ResponseWriter,
	r *http.Request,
	binding tokenBinding,
	requestedModel string,
	action string,
) {
	body, ok := b.readRequestBody(w, r)
	if !ok {
		return
	}
	if !binding.origin.valid() || binding.clientKey == "" {
		b.writeGenAIError(w, http.StatusBadGateway, errCodeUnavailable, "The provider proxy route is unavailable.")
		return
	}

	thinkingLevel := ""
	if action != actionCountTokens {
		thinkingLevel = extractThinkingLevel(body)
	}
	availableModels := b.resolveModelsForBinding(r.Context(), binding)
	targetModel, err := ResolveModel(requestedModel, thinkingLevel, availableModels)
	if err != nil {
		msg := fmt.Sprintf("Model %q is not available in the provider proxy.", requestedModel)
		if norm := normalizeThinkingLevel(thinkingLevel); norm != "" {
			msg = fmt.Sprintf(
				"Model %q with thinking level %q is not available in the provider proxy.",
				requestedModel,
				norm,
			)
		}
		b.writeGenAIError(w, http.StatusNotFound, errCodeNotFound, msg)
		return
	}

	b.forwardModelAction(w, r, binding, targetModel, action, body)
}
