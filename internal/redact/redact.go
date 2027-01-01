// Package redact provides the process-wide canonical secret redactor.
package redact

import (
	"strings"

	actorpkg "github.com/compozy/compozy/internal/actor"
)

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
		case inline && i > 0 && isShellCommandFlag(args[i-1]) && containsSensitiveAssignmentStem(arg):
			result[i] = String(maskShellAssignments(arg))
		case inline && (isFlag || assignmentKeyStart(name, 0, len(name)) == 0) && IsSensitiveKey(name):
			// The whole inline value is secret, even when it holds spaces or commas.
			key, _, _ := strings.Cut(arg, "=")
			result[i] = String(key) + "=" + Marker
		default:
			result[i] = String(arg)
		}
		sensitive = !sensitive && isFlag && !strings.ContainsAny(flag, "= \t\r\n") && IsSensitiveKey(flag)
	}
	return result
}

func exactRedactString(value string) string {
	return exactRedactStringWithSnapshot(value, dynamicSecrets.snapshot.Load())
}

func exactRedactStringWithSnapshot(value string, snapshot *SecretSnapshot) string {
	redacted := exactRedactStringCanonical(value)
	if snapshot == nil || len(snapshot.values) == 0 || !snapshot.containsValueString(redacted) {
		return redacted
	}
	return replaceRegisteredSecrets(redacted, snapshot.values)
}

func exactRedactStringWithSecrets(value string, secrets []string) string {
	redacted := exactRedactStringCanonical(value)
	if len(secrets) == 0 {
		return redacted
	}
	return replaceRegisteredSecrets(redacted, secrets)
}

func exactRedactStringCanonical(value string) string {
	return redactCanonical(value, replaceAssignments)
}

func redactCanonical(value string, assignments func(string) string) string {
	if value == "" {
		return ""
	}
	// One byte scan collects every required literal/delimiter trigger for all canonical rules.
	mask := scanExactStringTriggers(value)
	if mask == 0 {
		return value
	}
	redacted := value
	hasColonOrEqual := (mask & (exactTriggerColon | exactTriggerEqual)) != 0
	if hasColonOrEqual && containsASCIIFold(redacted, "authorization") {
		redacted = authorizationHeaderPattern.ReplaceAllStringFunc(redacted, redactAuthorizationHeader)
	}
	if (mask&exactTriggerSpace) != 0 && containsASCIIFold(redacted, "bearer") {
		redacted = bearerTokenPattern.ReplaceAllString(redacted, "Bearer "+Marker)
	}
	if (mask & exactTriggerUnderscore) != 0 {
		if containsASCIIFold(redacted, "compozy_claim_") {
			redacted = actorpkg.RedactClaimTokens(redacted)
		}
		if containsASCIIFold(redacted, "cpz_gw") {
			redacted = gatewaySecretPattern.ReplaceAllString(redacted, "${1}"+Marker)
		}
	}
	redacted = redactCanonicalStructuredTokens(redacted, mask, hasColonOrEqual, assignments)
	return redacted
}

func redactCanonicalStructuredTokens(
	redacted string, mask uint8, hasColonOrEqual bool, assignments func(string) string,
) string {
	if (mask&(exactTriggerColon|exactTriggerSlash|exactTriggerAt)) ==
		(exactTriggerColon|exactTriggerSlash|exactTriggerAt) &&
		strings.Contains(redacted, "://") {
		redacted = urlUserinfoPattern.ReplaceAllString(redacted, "${1}"+Marker+"@")
	}
	if hasColonOrEqual && containsSensitiveAssignmentStem(redacted) {
		if (mask & exactTriggerQuote) != 0 {
			redacted = replaceQuotedAssignments(redacted)
		}
		redacted = assignments(redacted)
	}
	if (mask&(exactTriggerDash|exactTriggerSpace)) == (exactTriggerDash|exactTriggerSpace) &&
		strings.Contains(redacted, "--") &&
		containsSensitiveAssignmentStem(redacted) {
		redacted = shellFlagPattern.ReplaceAllStringFunc(redacted, redactShellFlag)
	}
	if (mask&exactTriggerColon) != 0 &&
		(containsASCIIFold(redacted, "env:") || containsASCIIFold(redacted, "vault:")) {
		redacted = secretReferencePattern.ReplaceAllString(redacted, Marker)
	}
	return redacted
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

// ClaimTokens removes raw execution-claim bearer tokens without applying other redaction rules.
func ClaimTokens(value string) string {
	return actorpkg.RedactClaimTokens(value)
}

// ContainsRawClaimToken reports whether value contains a concrete execution-claim bearer token.
func ContainsRawClaimToken(value string) bool {
	return actorpkg.ContainsRawClaimToken(value)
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
