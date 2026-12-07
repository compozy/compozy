package redact

import (
	"regexp"
	"strings"
)

const sensitiveAssignmentKeyPattern = `[A-Za-z0-9_.-]*(?:` +
	`api[_-]?key|token|secret|password|credential|private[_-]?key|authorization|` +
	`oauth[_-]?code|code[_-]?verifier|pkce[_-]?verifier|secret[_-]?(?:binding|ref)` +
	`)[A-Za-z0-9_.-]*`

var (
	sensitiveKeyCompactor      = strings.NewReplacer("_", "", "-", "", ".", "")
	authorizationHeaderPattern = regexp.MustCompile(
		`(?i)\b((?:proxy[-_])?authorization)\b(\s*[=:]\s*)([^\r\n,;]+)`,
	)
	bearerTokenPattern      = regexp.MustCompile(`(?i)\bBearer\s+[A-Za-z0-9._~+/=-]+`)
	claimTokenPattern       = regexp.MustCompile(`(?i)compozy_claim_[A-Za-z0-9_-]+`)
	gatewaySecretPattern    = regexp.MustCompile(`(?i)\b(cpz_gw[dpt]_)[A-Za-z0-9_-]{20,}`)
	urlUserinfoPattern      = regexp.MustCompile(`(?i)(://)[^/@\s:]+:[^/@\s]+@`)
	quotedAssignmentPattern = regexp.MustCompile(
		`(?i)(["'])(` + sensitiveAssignmentKeyPattern + `)(["'])(\s*:\s*)(["'])(?:\\.|[^\\])*?(["'])`,
	)
	assignmentPattern = regexp.MustCompile(
		`(?i)\b(` + sensitiveAssignmentKeyPattern + `)(\s*[:=]\s*)("[^"]*"|'[^']*'|[^\s,;]+)`,
	)
	shellFlagPattern = regexp.MustCompile(
		`(?i)(--)(` + sensitiveAssignmentKeyPattern + `)(\s+)("[^"]*"|'[^']*'|[^\s,;]+)`,
	)
	secretReferencePattern = regexp.MustCompile(
		`(?i)\b(?:env:[A-Za-z_][A-Za-z0-9_]*|vault:(?://)?[A-Za-z0-9_./-]+)`,
	)
)

type providerTokenSpec struct {
	pattern  string
	prefixes []string
	minLen   int
	kind     uint8
}

const (
	providerKindUnderscore uint8 = 1 << iota
	providerKindDash
	providerKindDot
	providerKindUpper
)

var heuristicProviderTokenPatterns = compileProviderTokenPatterns([]providerTokenSpec{
	{pattern: `sk-[A-Za-z0-9_-]{10,}`, prefixes: []string{"sk-"}, minLen: 13, kind: providerKindDash},
	{
		pattern:  `github_pat_[A-Za-z0-9_]{10,}`,
		prefixes: []string{"github_pat_"},
		minLen:   21,
		kind:     providerKindUnderscore,
	},
	{
		pattern:  `gh[pousr]_[A-Za-z0-9]{10,}`,
		prefixes: []string{"ghp_", "gho_", "ghu_", "ghs_", "ghr_"},
		minLen:   14,
		kind:     providerKindUnderscore,
	},
	{
		pattern:  `xox[baprs]-[A-Za-z0-9-]{10,}`,
		prefixes: []string{"xoxb-", "xoxa-", "xoxp-", "xoxr-", "xoxs-"},
		minLen:   15,
		kind:     providerKindDash,
	},
	{pattern: `xapp-[A-Za-z0-9-]{10,}`, prefixes: []string{"xapp-"}, minLen: 15, kind: providerKindDash},
	{pattern: `AIza[A-Za-z0-9_-]{30,}`, prefixes: []string{"AIza"}, minLen: 34, kind: providerKindUpper},
	{pattern: `pplx-[A-Za-z0-9]{10,}`, prefixes: []string{"pplx-"}, minLen: 15, kind: providerKindDash},
	{pattern: `fal_[A-Za-z0-9_-]{10,}`, prefixes: []string{"fal_"}, minLen: 14, kind: providerKindUnderscore},
	{pattern: `fc-[A-Za-z0-9]{10,}`, prefixes: []string{"fc-"}, minLen: 13, kind: providerKindDash},
	{pattern: `bb_live_[A-Za-z0-9_-]{10,}`, prefixes: []string{"bb_live_"}, minLen: 18, kind: providerKindUnderscore},
	{pattern: `gAAAA[A-Za-z0-9_=-]{20,}`, prefixes: []string{"gAAAA"}, minLen: 25, kind: providerKindUpper},
	{pattern: `AKIA[A-Z0-9]{16}`, prefixes: []string{"AKIA"}, minLen: 20, kind: providerKindUpper},
	{
		pattern:  `(?:sk|rk)_(?:live|test)_[A-Za-z0-9]{10,}`,
		prefixes: []string{"sk_live_", "sk_test_", "rk_live_", "rk_test_"},
		minLen:   18,
		kind:     providerKindUnderscore,
	},
	{pattern: `SG\.[A-Za-z0-9_-]{10,}`, prefixes: []string{"SG."}, minLen: 13, kind: providerKindDot},
	{pattern: `hf_[A-Za-z0-9]{10,}`, prefixes: []string{"hf_"}, minLen: 13, kind: providerKindUnderscore},
	{pattern: `r8_[A-Za-z0-9]{10,}`, prefixes: []string{"r8_"}, minLen: 13, kind: providerKindUnderscore},
	{pattern: `npm_[A-Za-z0-9]{10,}`, prefixes: []string{"npm_"}, minLen: 14, kind: providerKindUnderscore},
	{pattern: `pypi-[A-Za-z0-9_-]{10,}`, prefixes: []string{"pypi-"}, minLen: 15, kind: providerKindDash},
	{
		pattern:  `do[po]_v1_[A-Za-z0-9]{10,}`,
		prefixes: []string{"dop_v1_", "doo_v1_"},
		minLen:   17,
		kind:     providerKindUnderscore,
	},
	{pattern: `am_[A-Za-z0-9_-]{10,}`, prefixes: []string{"am_"}, minLen: 13, kind: providerKindUnderscore},
	{pattern: `sk_[A-Za-z0-9_]{10,}`, prefixes: []string{"sk_"}, minLen: 13, kind: providerKindUnderscore},
	{pattern: `tvly-[A-Za-z0-9]{10,}`, prefixes: []string{"tvly-"}, minLen: 15, kind: providerKindDash},
	{pattern: `exa_[A-Za-z0-9]{10,}`, prefixes: []string{"exa_"}, minLen: 14, kind: providerKindUnderscore},
	{pattern: `gsk_[A-Za-z0-9]{10,}`, prefixes: []string{"gsk_"}, minLen: 14, kind: providerKindUnderscore},
	{pattern: `syt_[A-Za-z0-9]{10,}`, prefixes: []string{"syt_"}, minLen: 14, kind: providerKindUnderscore},
	{pattern: `retaindb_[A-Za-z0-9]{10,}`, prefixes: []string{"retaindb_"}, minLen: 19, kind: providerKindUnderscore},
	{pattern: `hsk-[A-Za-z0-9]{10,}`, prefixes: []string{"hsk-"}, minLen: 14, kind: providerKindDash},
	{pattern: `mem0_[A-Za-z0-9]{10,}`, prefixes: []string{"mem0_"}, minLen: 15, kind: providerKindUnderscore},
	{pattern: `brv_[A-Za-z0-9]{10,}`, prefixes: []string{"brv_"}, minLen: 14, kind: providerKindUnderscore},
	{pattern: `xai-[A-Za-z0-9]{30,}`, prefixes: []string{"xai-"}, minLen: 34, kind: providerKindDash},
	{pattern: `ntn_[A-Za-z0-9]{10,}`, prefixes: []string{"ntn_"}, minLen: 14, kind: providerKindUnderscore},
	{pattern: `fw-[A-Za-z0-9]{30,}`, prefixes: []string{"fw-"}, minLen: 33, kind: providerKindDash},
	{pattern: `fw_[A-Za-z0-9]{30,}`, prefixes: []string{"fw_"}, minLen: 33, kind: providerKindUnderscore},
	{pattern: `fpk_[A-Za-z0-9]{30,}`, prefixes: []string{"fpk_"}, minLen: 34, kind: providerKindUnderscore},
})

const minProviderTokenLength = 13

type providerTokenPattern struct {
	expression *regexp.Regexp
	prefixes   []string
	minLen     int
	kind       uint8
}

func compileProviderTokenPatterns(specs []providerTokenSpec) []providerTokenPattern {
	compiled := make([]providerTokenPattern, 0, len(specs))
	for _, spec := range specs {
		compiled = append(compiled, providerTokenPattern{
			expression: regexp.MustCompile(`\b(?:` + spec.pattern + `)`),
			prefixes:   spec.prefixes,
			minLen:     spec.minLen,
			kind:       spec.kind,
		})
	}
	return compiled
}

func providerTokenCandidateMask(value string) uint8 {
	var mask uint8
	for i := 0; i < len(value); i++ {
		switch value[i] {
		case '_':
			mask |= providerKindUnderscore
		case '-':
			mask |= providerKindDash
		case '.':
			mask |= providerKindDot
		case 'A':
			mask |= providerKindUpper
		}
		if mask == providerKindUnderscore|providerKindDash|providerKindDot|providerKindUpper {
			break
		}
	}
	return mask
}

func (p providerTokenPattern) hasPrefix(value string) bool {
	for _, prefix := range p.prefixes {
		if strings.Contains(value, prefix) {
			return true
		}
	}
	return false
}

var sensitiveKeyFragments = [...]string{
	"apikey", "authtoken", "oauthtoken", "accesstoken", "refreshtoken", "idtoken",
	"mcpauthtoken", "claimtoken", "leasetoken", "bottoken", "oauthcode", "authorizationcode",
	"oauthclientsecret", "clientsecret", "webhooksecret", "codeverifier", "pkceverifier", "pkce",
	"bearer", "secretbinding", "secretref", "password", "credential", "privatekey", "authorization",
}

// IsSensitiveKey reports whether a field name belongs to the shared secret taxonomy.
func IsSensitiveKey(key string) bool {
	trimmed := strings.Trim(strings.TrimSpace(key), `"'`)
	if trimmed == "" {
		return false
	}
	compact := compactSensitiveKey(trimmed)
	if compact == "" {
		return false
	}
	switch compact {
	case "tokenpresent", "maxinputtokens", "maxoutputtokens", "credentialrequirements":
		return false
	}
	if strings.HasSuffix(compact, "hash") || strings.HasSuffix(compact, "digest") ||
		strings.HasSuffix(compact, "fingerprint") {
		return false
	}

	// Removing separators from both sides covers the underscored and compact spellings.
	for _, fragment := range sensitiveKeyFragments {
		if strings.Contains(compact, fragment) {
			return true
		}
	}
	return strings.HasSuffix(compact, "token") || strings.HasSuffix(compact, "secret")
}

func compactSensitiveKey(value string) string {
	// Zero-allocation fast path for ASCII field keys up to 64 bytes.
	if len(value) <= 64 {
		var buf [64]byte
		n := 0
		ascii := true
		needsCopy := false
		for i := 0; i < len(value); i++ {
			c := value[i]
			if c >= 0x80 {
				ascii = false
				break
			}
			if c == '_' || c == '-' || c == '.' {
				needsCopy = true
				continue
			}
			if c >= 'A' && c <= 'Z' {
				c += 'a' - 'A'
				needsCopy = true
			}
			buf[n] = c
			n++
		}
		if ascii {
			if !needsCopy {
				return value
			}
			return string(buf[:n])
		}
	}
	return sensitiveKeyCompactor.Replace(strings.ToLower(value))
}
