package agybridge

import (
	"bytes"
	"context"
	"crypto/subtle"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

const (
	pathV1Messages            = "/v1/messages"
	pathV1MessagesCountTokens = "/v1/messages/count_tokens" // #nosec G101 -- public API path.
	pathV1Responses           = "/v1/responses"
	pathV1ResponsesCompact    = "/v1/responses/compact"
	pathV1Models              = "/v1/models"

	headerAuthorization      = "Authorization"
	headerXAPIKey            = "X-Api-Key"      // #nosec G101 -- public header name.
	headerXGoogAPIKey        = "X-Goog-Api-Key" // #nosec G101 -- public header name.
	headerProxyAuthorization = "Proxy-Authorization"
	headerAcceptEncoding     = "Accept-Encoding"
	headerContentType        = "Content-Type"
	headerContentEncoding    = "Content-Encoding"
	headerContentLength      = "Content-Length"
	encodingIdentity         = "identity"
	encodingGzip             = "gzip"
	bearerPrefix             = "Bearer "
	contentTypeJSON          = "application/json"
	redactedString           = "[redacted]"

	errCodeUnauthenticated = "UNAUTHENTICATED"
	errCodeNotFound        = "NOT_FOUND"
	errCodeUnavailable     = "UNAVAILABLE"
	errCodeInvalidArgument = "INVALID_ARGUMENT"
	msgInvalidProxyAddress = "The provider proxy address is invalid."
	logKeyError            = "error"
)

type routeKind uint8

const (
	routeDisallowed routeKind = iota
	routePassthrough
	routeAgyModels
	routeAgyAction
)

type bridgeRoute struct {
	kind          routeKind
	canonicalPath string
	families      []string
	model         string
	action        string
}

func (r bridgeRoute) allowsFamily(family string) bool {
	return slices.Contains(r.families, family)
}

func classifyBridgeRoute(method, path string) bridgeRoute {
	switch path {
	case pathV1Messages:
		if method == http.MethodPost {
			return bridgeRoute{kind: routePassthrough, canonicalPath: pathV1Messages, families: []string{FamilyClaude}}
		}
	case pathV1MessagesCountTokens:
		if method == http.MethodPost {
			return bridgeRoute{
				kind:          routePassthrough,
				canonicalPath: pathV1MessagesCountTokens,
				families:      []string{FamilyClaude},
			}
		}
	case pathV1Responses:
		if method == http.MethodPost {
			return bridgeRoute{kind: routePassthrough, canonicalPath: pathV1Responses, families: []string{FamilyCodex}}
		}
	case pathV1ResponsesCompact:
		if method == http.MethodPost {
			return bridgeRoute{
				kind:          routePassthrough,
				canonicalPath: pathV1ResponsesCompact,
				families:      []string{FamilyCodex},
			}
		}
	case pathV1Models:
		if method == http.MethodGet {
			return bridgeRoute{
				kind:          routePassthrough,
				canonicalPath: pathV1Models,
				families:      []string{FamilyClaude, FamilyCodex},
			}
		}
	case modelsListPath:
		if method == http.MethodGet {
			return bridgeRoute{kind: routeAgyModels, canonicalPath: modelsListPath, families: []string{FamilyAgy}}
		}
	default:
		if method == http.MethodPost {
			if model, action, ok := parseModelActionPath(path); ok {
				return bridgeRoute{
					kind:     routeAgyAction,
					families: []string{FamilyAgy},
					model:    model,
					action:   action,
				}
			}
		}
	}
	return bridgeRoute{kind: routeDisallowed}
}

type parsedCredentials struct {
	xAPIKey     string
	hasAuth     bool
	bearerToken string
	googKey     string
}

func extractCredentials(h http.Header) (parsedCredentials, bool) {
	xAPIKeys := nonEmptyHeaderValues(h, headerXAPIKey)
	auths := nonEmptyHeaderValues(h, headerAuthorization)
	googKeys := nonEmptyHeaderValues(h, headerXGoogAPIKey)
	if len(xAPIKeys) > 1 || len(auths) > 1 || len(googKeys) > 1 {
		return parsedCredentials{}, false
	}
	var creds parsedCredentials
	if len(xAPIKeys) == 1 {
		creds.xAPIKey = xAPIKeys[0]
	}
	if len(googKeys) == 1 {
		creds.googKey = googKeys[0]
	}
	if len(auths) == 1 {
		creds.hasAuth = true
		if scheme, tok, ok := strings.Cut(auths[0], " "); ok && strings.EqualFold(strings.TrimSpace(scheme), "Bearer") {
			creds.bearerToken = strings.TrimSpace(tok)
		}
	}
	// Reject ambiguous combinations across credential headers.
	if creds.googKey != "" && (creds.xAPIKey != "" || creds.hasAuth) {
		return parsedCredentials{}, false
	}
	return creds, true
}

func nonEmptyHeaderValues(h http.Header, name string) []string {
	raw := h.Values(name)
	if len(raw) == 0 {
		return nil
	}
	out := make([]string, 0, len(raw))
	for _, value := range raw {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func (b *Bridge) authenticateRequest(r *http.Request) (tokenBinding, bool) {
	creds, ok := extractCredentials(r.Header)
	if !ok {
		return tokenBinding{}, false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed || len(b.tokens) == 0 {
		return tokenBinding{}, false
	}

	var matched *tokenBinding
	switch {
	case creds.xAPIKey != "":
		// Claude Code presents its process token in X-Api-Key and may carry a non-token
		// placeholder in Authorization (ADR-003). Reject if Authorization also holds a live token.
		if creds.bearerToken != "" && b.lookupTokenLocked(creds.bearerToken) != nil {
			return tokenBinding{}, false
		}
		candidate := b.lookupTokenLocked(creds.xAPIKey)
		if candidate == nil || candidate.family != FamilyClaude {
			return tokenBinding{}, false
		}
		matched = candidate
	case creds.googKey != "":
		candidate := b.lookupTokenLocked(creds.googKey)
		if candidate == nil || candidate.family != FamilyAgy {
			return tokenBinding{}, false
		}
		matched = candidate
	case creds.bearerToken != "":
		candidate := b.lookupTokenLocked(creds.bearerToken)
		if candidate == nil || (candidate.family != FamilyCodex && candidate.family != FamilyAgy) {
			return tokenBinding{}, false
		}
		matched = candidate
	default:
		return tokenBinding{}, false
	}

	return cloneTokenBinding(matched), true
}

func (b *Bridge) lookupTokenLocked(presented string) *tokenBinding {
	if presented == "" {
		return nil
	}
	presentedBytes := []byte(presented)
	var matched *tokenBinding
	for active, binding := range b.tokens {
		if len(active) == len(presentedBytes) && subtle.ConstantTimeCompare([]byte(active), presentedBytes) == 1 {
			matched = binding
		}
	}
	return matched
}

func cloneTokenBinding(src *tokenBinding) tokenBinding {
	return tokenBinding{
		family:    src.family,
		routeID:   src.routeID,
		baseURL:   src.baseURL,
		origin:    src.origin,
		clientKey: src.clientKey,
		models:    slices.Clone(src.models),
		ctx:       src.ctx,
	}
}

func requestContextWithBinding(reqCtx, bindingCtx context.Context) (context.Context, func()) {
	ctx, cancel := context.WithCancel(reqCtx)
	if bindingCtx == nil {
		return ctx, cancel
	}
	stop := context.AfterFunc(bindingCtx, cancel)
	return ctx, func() {
		stop()
		cancel()
	}
}

func (b *Bridge) handlePassthrough(
	w http.ResponseWriter,
	r *http.Request,
	binding tokenBinding,
	canonicalPath string,
) {
	if !binding.origin.valid() || binding.clientKey == "" {
		b.writeGenAIError(w, http.StatusBadGateway, errCodeUnavailable, "The provider proxy route is unavailable.")
		return
	}
	var bodyReader io.Reader = http.NoBody
	if r.Method != http.MethodGet {
		body, ok := b.readRequestBody(w, r, binding)
		if !ok {
			return
		}
		bodyReader = bytes.NewReader(body)
	}
	targetURL, err := buildPassthroughUpstreamURL(binding.origin, canonicalPath, r.URL.RawQuery)
	if err != nil {
		b.writeGenAIError(w, http.StatusBadGateway, errCodeUnavailable, msgInvalidProxyAddress)
		return
	}

	reqCtx, cleanup := requestContextWithBinding(r.Context(), binding.ctx)
	defer cleanup()

	// #nosec G704 -- the origin is the configured proxy address, and the path comes from a fixed allowlist.
	upReq, err := http.NewRequestWithContext(reqCtx, r.Method, targetURL.String(), bodyReader)
	if err != nil || !matchesTrustedOrigin(upReq.URL, binding.origin) {
		b.writeGenAIError(w, http.StatusBadGateway, errCodeUnavailable, msgInvalidProxyAddress)
		return
	}
	copyPassthroughRequestHeaders(upReq.Header, r.Header, binding.family, binding.clientKey)

	// RoundTrip never follows Location redirects.
	resp, err := b.transport.RoundTrip(upReq)
	if err != nil {
		if r.Context().Err() != nil {
			// A return without a status sends an empty 200 to a client that still reads.
			panic(http.ErrAbortHandler)
		}
		if binding.ctx != nil && binding.ctx.Err() != nil {
			b.writeGenAIError(w, http.StatusUnauthorized, errCodeUnauthenticated, msgBridgeTokenRevoked)
			return
		}
		b.writeGenAIError(w, http.StatusBadGateway, errCodeUnavailable, "The provider proxy does not answer.")
		return
	}
	defer func() {
		if closeErr := resp.Body.Close(); closeErr != nil {
			b.logger.Debug("agybridge: close passthrough response body", logKeyError, closeErr)
		}
	}()

	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		b.writeGenAIError(w, http.StatusBadGateway, errCodeUnavailable, "The provider proxy redirected the request.")
		return
	}
	bodySrc, closeBodySrc, decodedGzip, ok := b.openDecodedResponseBody(w, resp)
	if !ok {
		return
	}
	defer closeBodySrc()
	copyPassthroughResponseHeaders(w.Header(), resp.Header, binding.clientKey, decodedGzip)
	w.WriteHeader(resp.StatusCode)
	if streamErr := streamRedactedResponseBody(w, bodySrc, binding.clientKey); streamErr != nil {
		b.abortIncompleteResponse(resp.StatusCode, streamErr)
	}
}

func buildPassthroughUpstreamURL(origin upstreamOrigin, canonicalPath, rawQuery string) (*url.URL, error) {
	if !origin.valid() {
		return nil, ErrRouteUnavailable
	}
	var allowedPath string
	switch canonicalPath {
	case pathV1Messages:
		allowedPath = pathV1Messages
	case pathV1MessagesCountTokens:
		allowedPath = pathV1MessagesCountTokens
	case pathV1Responses:
		allowedPath = pathV1Responses
	case pathV1ResponsesCompact:
		allowedPath = pathV1ResponsesCompact
	case pathV1Models:
		allowedPath = pathV1Models
	default:
		return nil, ErrRouteUnavailable
	}
	cleanQuery, ok := sanitizePassthroughQuery(rawQuery)
	if !ok {
		return nil, ErrRouteUnavailable
	}
	target := &url.URL{
		Scheme:   origin.scheme,
		Host:     origin.host,
		Path:     allowedPath,
		RawQuery: cleanQuery,
	}
	if !matchesTrustedOrigin(target, origin) {
		return nil, ErrRouteUnavailable
	}
	return target, nil
}

func sanitizePassthroughQuery(rawQuery string) (string, bool) {
	for i := range len(rawQuery) {
		c := rawQuery[i]
		if c < 0x20 || c == 0x7f || c == '#' {
			return "", false
		}
	}
	return rawQuery, true
}

func matchesTrustedOrigin(u *url.URL, origin upstreamOrigin) bool {
	return u != nil &&
		u.Scheme == origin.scheme &&
		u.Host == origin.host &&
		u.User == nil &&
		u.Opaque == "" &&
		u.Fragment == ""
}

func hopByHopHeaderSet(h http.Header) map[string]struct{} {
	drop := map[string]struct{}{
		"Connection":          {},
		"Keep-Alive":          {},
		"Proxy-Authenticate":  {},
		"Proxy-Authorization": {},
		"Te":                  {},
		"Trailers":            {},
		"Transfer-Encoding":   {},
		"Upgrade":             {},
	}
	for _, value := range h.Values("Connection") {
		for token := range strings.SplitSeq(value, ",") {
			if name := strings.TrimSpace(token); name != "" {
				drop[http.CanonicalHeaderKey(name)] = struct{}{}
			}
		}
	}
	return drop
}

func copyPassthroughRequestHeaders(dst, src http.Header, family, clientKey string) {
	drop := hopByHopHeaderSet(src)
	drop[headerAuthorization] = struct{}{}
	drop[headerXAPIKey] = struct{}{}
	drop[headerXGoogAPIKey] = struct{}{}
	drop[headerProxyAuthorization] = struct{}{}
	drop[headerAcceptEncoding] = struct{}{}
	drop["Host"] = struct{}{}
	drop[headerContentLength] = struct{}{}

	for key, values := range src {
		canonical := http.CanonicalHeaderKey(key)
		if _, skip := drop[canonical]; skip {
			continue
		}
		for _, value := range values {
			dst.Add(canonical, value)
		}
	}
	dst.Set(headerAcceptEncoding, encodingIdentity)
	switch family {
	case FamilyClaude:
		dst.Set(headerXAPIKey, clientKey)
	case FamilyCodex:
		dst.Set(headerAuthorization, bearerPrefix+clientKey)
	}
}

func copyPassthroughResponseHeaders(dst, src http.Header, secret string, stripContentEncoding bool) {
	drop := hopByHopHeaderSet(src)
	drop[headerContentLength] = struct{}{}
	if stripContentEncoding {
		drop[headerContentEncoding] = struct{}{}
	}
	for key, values := range src {
		canonical := http.CanonicalHeaderKey(key)
		if _, skip := drop[canonical]; skip {
			continue
		}
		for _, value := range values {
			if secret != "" {
				value = strings.ReplaceAll(value, secret, redactedString)
			}
			dst.Add(canonical, value)
		}
	}
}
