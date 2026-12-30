package redact

import (
	"encoding/json"
	"regexp"
	"strings"
)

var (
	mcpTokenLabel = regexp.MustCompile(`(?i)^(?:[a-z0-9_.-]+[_-])?token[ \t]*:[ \t]+[a-z]+$`)
	mcpJWT        = regexp.MustCompile(`\beyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]*`)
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

	// Match complete credentials before an assignment can consume only their first word.
	text := redactProviderCredentials(value)
	rule := ""
	if text != value {
		rule = "provider_token"
		if strings.Contains(value, privateKeyBlockEnd) {
			rule = "private_key"
		}
	}
	if strings.Contains(text, "eyJ") && mcpJWT.MatchString(text) {
		text = mcpJWT.ReplaceAllString(text, Marker)
		rule = "jwt"
	}
	text = redactCanonical(text, replaceMCPAssignments)
	if rule == "" && text != value {
		rule = "credential"
	}
	before := text
	if s.containsEncodingString(text) {
		text = replaceRegisteredSecrets(text, s.getEncodings())
	}
	if s.containsValueString(text) {
		text = replaceRegisteredSecrets(text, s.values)
	}
	if text != before {
		rule = "registered_secret"
	}
	return text, rule
}

func replaceMCPAssignments(value string) string {
	return replaceAtCandidates(value, assignmentPattern, nextAssignmentCandidate, func(match string) string {
		if mcpTokenLabel.MatchString(match) {
			key, _, _ := strings.Cut(match, ":")
			if !hasSensitiveKeyFragment(compactSensitiveKey(strings.TrimSpace(key))) {
				return match
			}
		}
		return redactAssignment(match)
	})
}
