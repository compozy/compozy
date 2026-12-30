package redact

import (
	"encoding/json"
	"regexp"
	"strings"
)

var (
	// Only these documentation labels can introduce a short word or acronym.
	mcpTokenLabel = regexp.MustCompile(
		`^(?i:(?:element[_-])?token)[ \t]*:[ \t]+(?:[A-Za-z][a-z]{0,15}|[A-Z]{2,6})[.)]?$`,
	)
	// Some providers also use their key prefix for tool and schema names. Accept lowercase
	// words and separate version numbers, but keep opaque, mixed-case and long segments masked.
	mcpProviderName = regexp.MustCompile(
		`^(?:(?:fal|exa|hf|am|npm|r8|mem0|retaindb|ntn)_|(?:pypi|fc|tvly|pplx)-)[a-z]{1,16}(?:[_-](?:[a-z]{1,16}|v?[0-9]{1,2}))*$`,
	)
	mcpJWT         = regexp.MustCompile(`\beyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]*\.[A-Za-z0-9_-]*(?:\.[A-Za-z0-9_-]+){0,2}`)
	mcpSendGridKey = regexp.MustCompile(`\bSG\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]+`)
)

// NewMCPMetadataCorpusBuilder applies the same rules to cached and freshly listed tools.
func NewMCPMetadataCorpusBuilder() BinaryCorpusBuilder {
	return BinaryCorpusBuilder{mcpMetadata: true}
}

// MCPMetadataJSON protects schema keys and string values.
func (s *SecretSnapshot) MCPMetadataJSON(raw json.RawMessage) (json.RawMessage, error) {
	return exactJSON(raw, s.MCPMetadataString)
}

// MCPMetadataRule returns only the class of the first match, never the matched value.
func (s *SecretSnapshot) MCPMetadataRule(raw json.RawMessage) (string, error) {
	var rule string
	_, err := scanBinaryJSON(raw, func(value string) bool {
		_, rule = s.mcpMetadata(value)
		return rule != ""
	})
	return rule, err
}

// MCPMetadataString is for MCP tool declarations only. Tool results use the strict assignment rules.
func (s *SecretSnapshot) MCPMetadataString(value string) string {
	text, _ := s.mcpMetadata(value)
	return text
}

func (s *SecretSnapshot) mcpMetadata(value string) (string, string) {
	if value == "" {
		return "", ""
	}
	if s != nil && len(s.values) != 0 && len(value) >= s.minValueLen && s.matchesDecodedSecret(value) {
		return Marker, "registered_secret"
	}

	registered := s.maskMCPRegistrations(value)
	if registered == value {
		return maskMCPCredentials(value)
	}
	// Either rule can consume part of the other match. Hide the field if the two orders disagree.
	masked, _ := maskMCPCredentials(registered)
	credentials, _ := maskMCPCredentials(value)
	if credentials != value && s.maskMCPRegistrations(credentials) != masked {
		return Marker, "registered_secret"
	}
	return masked, "registered_secret"
}

func (s *SecretSnapshot) maskMCPRegistrations(text string) string {
	if s.containsEncodingString(text) {
		text = replaceRegisteredSecrets(text, s.getEncodings())
	}
	if s.containsValueString(text) {
		text = replaceRegisteredSecrets(text, s.values)
	}
	return text
}

func maskMCPCredentials(value string) (string, string) {
	// The MCP boundary protects complete credentials even when additive log heuristics are disabled.
	text := value
	rule := ""
	if strings.Contains(text, "eyJ") && mcpJWT.MatchString(text) {
		text = mcpJWT.ReplaceAllString(text, Marker)
		rule = "jwt"
	}
	if strings.Contains(text, "SG.") {
		text = mcpSendGridKey.ReplaceAllString(text, Marker)
	}
	text = replaceProviderCredentials(text, func(token string) string {
		if mcpProviderName.MatchString(token) {
			return token
		}
		return Marker
	})
	if rule == "" && text != value {
		rule = "provider_token"
		if strings.Contains(value, privateKeyBlockEnd) {
			rule = "private_key"
		}
	}
	text = redactCanonical(text, replaceMCPAssignments)
	if rule == "" && text != value {
		rule = "credential"
	}
	return text, rule
}

func replaceMCPAssignments(value string) string {
	unsafeLabel := false
	text := replaceAtCandidates(value, assignmentPattern, nextAssignmentCandidate, func(match string) string {
		if !mcpTokenLabel.MatchString(match) {
			return redactAssignment(match)
		}
		// A label must not consume the key of a second assignment or an authentication scheme.
		_, word, _ := strings.Cut(match, ":")
		word = strings.Trim(word, " .)\t")
		if isSensitiveAssignmentKey(word) || strings.EqualFold(word, "Basic") {
			unsafeLabel = true
		}
		return match
	})
	if unsafeLabel {
		return Marker
	}
	return text
}
