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

var heuristicProviderTokenPatterns = compileProviderTokenPatterns([]string{
	`sk-[A-Za-z0-9_-]{10,}`,
	`github_pat_[A-Za-z0-9_]{10,}`,
	`gh[pousr]_[A-Za-z0-9]{10,}`,
	`xox[baprs]-[A-Za-z0-9-]{10,}`,
	`xapp-[A-Za-z0-9-]{10,}`,
	`AIza[A-Za-z0-9_-]{30,}`,
	`pplx-[A-Za-z0-9]{10,}`,
	`fal_[A-Za-z0-9_-]{10,}`,
	`fc-[A-Za-z0-9]{10,}`,
	`bb_live_[A-Za-z0-9_-]{10,}`,
	`gAAAA[A-Za-z0-9_=-]{20,}`,
	`AKIA[A-Z0-9]{16}`,
	`(?:sk|rk)_(?:live|test)_[A-Za-z0-9]{10,}`,
	`SG\.[A-Za-z0-9_-]{10,}`,
	`hf_[A-Za-z0-9]{10,}`,
	`r8_[A-Za-z0-9]{10,}`,
	`npm_[A-Za-z0-9]{10,}`,
	`pypi-[A-Za-z0-9_-]{10,}`,
	`do[po]_v1_[A-Za-z0-9]{10,}`,
	`am_[A-Za-z0-9_-]{10,}`,
	`sk_[A-Za-z0-9_]{10,}`,
	`tvly-[A-Za-z0-9]{10,}`,
	`exa_[A-Za-z0-9]{10,}`,
	`gsk_[A-Za-z0-9]{10,}`,
	`syt_[A-Za-z0-9]{10,}`,
	`retaindb_[A-Za-z0-9]{10,}`,
	`hsk-[A-Za-z0-9]{10,}`,
	`mem0_[A-Za-z0-9]{10,}`,
	`brv_[A-Za-z0-9]{10,}`,
	`xai-[A-Za-z0-9]{30,}`,
	`ntn_[A-Za-z0-9]{10,}`,
	`fw-[A-Za-z0-9]{30,}`,
	`fw_[A-Za-z0-9]{30,}`,
	`fpk_[A-Za-z0-9]{30,}`,
})

type providerTokenPattern struct {
	expression *regexp.Regexp
	prefix     string
}

func compileProviderTokenPatterns(patterns []string) []providerTokenPattern {
	compiled := make([]providerTokenPattern, 0, len(patterns))
	for _, pattern := range patterns {
		// Derive the required literal before adding the word-boundary assertion,
		// which would prevent LiteralPrefix from finding it. An empty prefix
		// remains valid and simply leaves that expression's scan unconditional.
		prefix, _ := regexp.MustCompile(pattern).LiteralPrefix()
		compiled = append(compiled, providerTokenPattern{
			expression: regexp.MustCompile(`\b(?:` + pattern + `)`),
			prefix:     prefix,
		})
	}
	return compiled
}

// IsSensitiveKey reports whether a field name belongs to the shared secret taxonomy.
func IsSensitiveKey(key string) bool {
	compact := sensitiveKeyCompactor.Replace(strings.ToLower(strings.Trim(strings.TrimSpace(key), `"'`)))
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
	for _, fragment := range []string{
		"apikey", "authtoken", "oauthtoken", "accesstoken", "refreshtoken", "idtoken",
		"mcpauthtoken", "claimtoken", "leasetoken", "bottoken", "oauthcode", "authorizationcode",
		"oauthclientsecret", "clientsecret", "webhooksecret", "codeverifier", "pkceverifier", "pkce",
		"bearer", "secretbinding", "secretref", "password", "credential", "privatekey", "authorization",
	} {
		if strings.Contains(compact, fragment) {
			return true
		}
	}
	return strings.HasSuffix(compact, "token") || strings.HasSuffix(compact, "secret")
}
