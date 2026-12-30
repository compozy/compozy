package agybridge

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"unicode"
)

func parseModelActionPath(path string) (model, action string, ok bool) {
	rest, found := strings.CutPrefix(path, modelsActionPrefix)
	if !found || rest == "" {
		return "", "", false
	}
	model, action, found = strings.Cut(rest, ":")
	if !found {
		return "", "", false
	}
	switch action {
	case "generateContent", "streamGenerateContent", "countTokens":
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

func buildUpstreamActionURL(baseURL, model, action string, incoming url.Values) string {
	target := strings.TrimRight(strings.TrimSpace(baseURL), "/") +
		modelsActionPrefix + url.PathEscape(model) + ":" + action
	if alt := strings.TrimSpace(incoming.Get("alt")); alt != "" {
		q := url.Values{}
		q.Set("alt", alt)
		target += "?" + q.Encode()
	}
	return target
}

func copyResponseHeaders(dst, src http.Header) {
	for _, key := range []string{"Content-Type", "Retry-After", "X-Request-Id"} {
		if value := src.Get(key); value != "" {
			dst.Set(key, value)
		}
	}
}

func streamResponseBody(w http.ResponseWriter, src io.Reader) {
	flusher, canFlush := w.(http.Flusher)
	buf := make([]byte, streamCopyBufferSize)
	for {
		n, readErr := src.Read(buf)
		if n > 0 {
			if _, writeErr := w.Write(buf[:n]); writeErr != nil {
				return
			}
			if canFlush {
				flusher.Flush()
			}
		}
		if readErr != nil {
			return
		}
	}
}

func writeGenAIError(w http.ResponseWriter, status int, grpcStatus, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]any{
			"code":    status,
			"message": message,
			"status":  grpcStatus,
		},
	})
}
