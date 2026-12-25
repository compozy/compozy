package browser

import (
	"encoding/base64"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
)

// RedactedValues is shared by tabs in one browser profile. Register values
// before driver dispatch. Reads also scrub entries recorded before registration.
type RedactedValues struct {
	mu       sync.RWMutex
	values   []string
	replacer *strings.Replacer
}

func (r *RedactedValues) Register(secret string) {
	if secret == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	variants := []string{secret, url.QueryEscape(secret), url.PathEscape(secret)}
	for _, enc := range []*base64.Encoding{
		base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding,
	} {
		variants = append(variants, enc.EncodeToString([]byte(secret)))
	}
	for _, v := range variants {
		if !slices.Contains(r.values, v) {
			r.values = append(r.values, v)
		}
	}
	slices.SortFunc(r.values, func(a, b string) int { return len(b) - len(a) })
	pairs := make([]string, 0, len(r.values)*2)
	for _, v := range r.values {
		pairs = append(pairs, v, redacted)
	}
	r.replacer = strings.NewReplacer(pairs...)
}

var (
	dataURI     = regexp.MustCompile(`(?i)\bdata:[^\s"'<>()]*`)
	credentials = regexp.MustCompile(
		`(?i)\b(?:bearer|basic)\s+[^\s,;"]+|(?:authorization|(?:set-)?cookie)\s*:\s*[^\r\n]+`,
	)
	sensitive = regexp.MustCompile(
		`(?i)(\b(?:[\w-]*(?:token|password|secret|api[-_]?key|session[-_]?id|signature)|` +
			`passwd|key|code|auth|cookie|authorization)["']?\s*[:=]\s*)(?:"[^"]*"|'[^']*'|[^&\s,;#]+)`,
	)
	userInfo = regexp.MustCompile(`(?i)(https?://)[^/\s@]+@`)
)

const redacted = "[redacted]"

func (r *RedactedValues) Scrub(s string) string {
	if s == "" {
		return ""
	}
	if r != nil {
		r.mu.RLock()
		replacer := r.replacer
		r.mu.RUnlock()
		if replacer != nil {
			s = replacer.Replace(s)
		}
	}
	s = dataURI.ReplaceAllString(s, redacted)
	s = credentials.ReplaceAllString(s, redacted)
	s = userInfo.ReplaceAllString(s, "${1}"+redacted+"@")
	return sensitive.ReplaceAllString(s, "${1}"+redacted)
}
