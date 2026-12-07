// Package redact provides the process-wide canonical secret redactor.
package redact

import "strings"

// Marker is the canonical replacement for secret material in public text.
const Marker = "[REDACTED]"

const protectedMarker = "__COMPOZY_REDACTED"

// String removes canonical, heuristic, and runtime-registered secret shapes from text.
func String(value string) string {
	return processRedactor().RedactString(value)
}

// Args redacts argument values while preserving sensitive flag context and argument boundaries.
func Args(args []string) []string {
	if args == nil {
		return nil
	}
	result := make([]string, len(args))
	sensitive := false
	for i, arg := range args {
		flag, isFlag := strings.CutPrefix(arg, "--")
		name, _, inline := strings.Cut(flag, "=")
		switch {
		case sensitive:
			result[i] = Marker
		case isFlag && inline && IsSensitiveKey(name):
			// The whole inline value is secret, even when it holds spaces or commas.
			result[i] = "--" + name + "=" + Marker
		default:
			result[i] = String(arg)
		}
		sensitive = !sensitive && isFlag && !strings.ContainsAny(flag, "= \t\r\n") && IsSensitiveKey(flag)
	}
	return result
}

func exactRedactString(value string) string {
	return exactRedactStringWithSecrets(value, dynamicSecrets.valuesSnapshot())
}

func exactRedactStringWithSecrets(value string, secrets []string) string {
	if value == "" {
		return ""
	}

	// Each guard is a required literal or delimiter in the expression it protects.
	redacted := value
	hasColonOrEqual := strings.ContainsAny(redacted, ":=")
	if hasColonOrEqual && containsASCIIFold(redacted, "authorization") {
		redacted = authorizationHeaderPattern.ReplaceAllStringFunc(redacted, redactAuthorizationHeader)
	}
	if containsASCIIFold(redacted, "bearer") && strings.ContainsAny(redacted, " \t\n\f\r") {
		redacted = bearerTokenPattern.ReplaceAllString(redacted, "Bearer "+Marker)
	}
	if strings.IndexByte(redacted, '_') >= 0 {
		if containsASCIIFold(redacted, "compozy_claim_") {
			redacted = ClaimTokens(redacted)
		}
		if containsASCIIFold(redacted, "cpz_gw") {
			redacted = gatewaySecretPattern.ReplaceAllString(redacted, "${1}"+Marker)
		}
	}
	if strings.Contains(redacted, "://") {
		redacted = urlUserinfoPattern.ReplaceAllString(redacted, "${1}"+Marker+"@")
	}
	if hasColonOrEqual {
		if strings.ContainsAny(redacted, `"'`) {
			redacted = quotedAssignmentPattern.ReplaceAllStringFunc(redacted, redactQuotedAssignment)
		}
		redacted = assignmentPattern.ReplaceAllStringFunc(redacted, redactAssignment)
	}
	if strings.Contains(redacted, "--") {
		redacted = shellFlagPattern.ReplaceAllStringFunc(redacted, redactShellFlag)
	}
	if strings.IndexByte(redacted, ':') >= 0 &&
		(containsASCIIFold(redacted, "env:") || containsASCIIFold(redacted, "vault:")) {
		redacted = secretReferencePattern.ReplaceAllString(redacted, Marker)
	}
	return replaceRegisteredSecrets(redacted, secrets)
}

// containsASCIIFold reports whether value contains the lowercase ASCII substring lowerSub,
// comparing ASCII letters case-insensitively without allocating.
func containsASCIIFold(value string, lowerSub string) bool {
	n := len(lowerSub)
	if n == 0 {
		return true
	}
	if len(value) < n {
		return false
	}
	firstLower := lowerSub[0]
	firstUpper := firstLower
	if firstLower >= 'a' && firstLower <= 'z' {
		firstUpper = firstLower - ('a' - 'A')
	}
	limit := len(value) - n
	for i := 0; i <= limit; i++ {
		c := value[i]
		if c != firstLower && c != firstUpper {
			continue
		}
		matched := true
		for j := 1; j < n; j++ {
			vc := value[i+j]
			if vc >= 'A' && vc <= 'Z' {
				vc += 'a' - 'A'
			}
			if vc != lowerSub[j] {
				matched = false
				break
			}
		}
		if matched {
			return true
		}
	}
	return false
}

func replaceRegisteredSecrets(value string, secrets []string) string {
	for _, secret := range secrets {
		value = replaceSecretOutsideMarkers(value, secret)
	}
	return value
}

func replaceSecretOutsideMarkers(value string, secret string) string {
	if value == "" || secret == "" || !strings.Contains(value, secret) {
		return value
	}

	markerRanges := redactionMarkerRanges(value)
	var result strings.Builder
	writeFrom := 0
	searchFrom := 0
	for searchFrom <= len(value)-len(secret) {
		relativeIndex := strings.Index(value[searchFrom:], secret)
		if relativeIndex < 0 {
			break
		}
		secretStart := searchFrom + relativeIndex
		secretEnd := secretStart + len(secret)
		if rangeInsideRedactionMarker(secretStart, secretEnd, markerRanges) {
			searchFrom = secretStart + 1
			continue
		}
		result.WriteString(value[writeFrom:secretStart])
		result.WriteString(Marker)
		writeFrom = secretEnd
		searchFrom = secretEnd
	}
	if writeFrom == 0 {
		return value
	}
	result.WriteString(value[writeFrom:])
	return result.String()
}

type redactionMarkerRange struct {
	start int
	end   int
}

func redactionMarkerRanges(value string) []redactionMarkerRange {
	ranges := make([]redactionMarkerRange, 0)
	for offset := 0; offset < len(value); {
		relativeIndex := strings.Index(value[offset:], Marker)
		if relativeIndex < 0 {
			break
		}
		start := offset + relativeIndex
		end := start + len(Marker)
		ranges = append(ranges, redactionMarkerRange{start: start, end: end})
		offset = end
	}
	return ranges
}

func rangeInsideRedactionMarker(start int, end int, ranges []redactionMarkerRange) bool {
	for _, markerRange := range ranges {
		if start >= markerRange.start && end <= markerRange.end {
			return true
		}
		if markerRange.start > start {
			return false
		}
	}
	return false
}

// ClaimTokens removes raw task-claim bearer tokens without applying other redaction rules.
func ClaimTokens(value string) string {
	if !containsASCIIFold(value, "compozy_claim_") {
		return value
	}
	return claimTokenPattern.ReplaceAllString(value, "compozy_claim_"+Marker)
}

// ContainsRawClaimToken reports whether value contains a concrete task-claim bearer token.
func ContainsRawClaimToken(value string) bool {
	for _, token := range claimTokenPattern.FindAllString(strings.TrimSpace(value), -1) {
		if !strings.EqualFold(token, "compozy_claim_token") {
			return true
		}
	}
	return false
}

func redactShellFlag(match string) string {
	parts := shellFlagPattern.FindStringSubmatch(match)
	if len(parts) != 5 || !IsSensitiveKey(parts[2]) || alreadyRedacted(parts[4]) {
		return match
	}
	return parts[1] + parts[2] + parts[3] + Marker
}

func redactAuthorizationHeader(match string) string {
	parts := authorizationHeaderPattern.FindStringSubmatch(match)
	if len(parts) != 4 || alreadyRedacted(parts[3]) {
		return match
	}
	return parts[1] + parts[2] + Marker
}

func redactQuotedAssignment(match string) string {
	parts := quotedAssignmentPattern.FindStringSubmatch(match)
	if len(parts) != 7 || !IsSensitiveKey(parts[2]) || alreadyRedacted(parts[5]) {
		return match
	}
	return parts[1] + parts[2] + parts[3] + parts[4] + parts[5] + Marker + parts[6]
}

func redactAssignment(match string) string {
	parts := assignmentPattern.FindStringSubmatch(match)
	if len(parts) != 4 || !IsSensitiveKey(parts[1]) || alreadyRedacted(parts[3]) {
		return match
	}
	value := parts[3]
	if len(value) >= 2 && ((value[0] == '"' && value[len(value)-1] == '"') ||
		(value[0] == '\'' && value[len(value)-1] == '\'')) {
		return parts[1] + parts[2] + value[:1] + Marker + value[len(value)-1:]
	}
	return parts[1] + parts[2] + Marker
}

func alreadyRedacted(value string) bool {
	return strings.Contains(value, Marker) || strings.Contains(value, protectedMarker)
}
