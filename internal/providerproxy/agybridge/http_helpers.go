package agybridge

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"unicode"
)

var redactedPlaceholder = []byte("[redacted]")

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
