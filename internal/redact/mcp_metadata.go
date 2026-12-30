package redact

import (
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"regexp"
	"strings"
)

const (
	mcpRegisteredSecretRule = "registered_secret"
	mcpNameWord             = `(?:[a-z]{1,16}|[a-z]{1,7}[0-9]{1,2}[a-z]{1,7})`
)

var (
	// Only these documentation labels can introduce a short word or acronym.
	mcpTokenLabel = regexp.MustCompile(
		`^(?i:(?:element[_-])?token)[ \t]*:[ \t]+(?:[A-Za-z][a-z]{0,15}|[A-Z]{2,6})\)?[.!?]?$`,
	)
	// Some providers also use their key prefix for tool and schema names. Accept lowercase
	// words and short version numbers, but keep opaque, mixed-case and long segments masked.
	mcpProviderName = regexp.MustCompile(
		`^(?:(?:fal|exa|hf|am|npm|r8|mem0|retaindb|ntn)_|(?:pypi|fc|tvly|pplx)-)` +
			mcpNameWord + `(?:[_-](?:` + mcpNameWord + `|v?[0-9]{1,2}))*$`,
	)
	mcpSurrogateKey = regexp.MustCompile(`^sk_(?:[a-z]{1,16}_)+(?:id|key)$`)
	mcpJWT          = regexp.MustCompile(`\beyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]*\.[A-Za-z0-9_-]*(?:\.[A-Za-z0-9_-]+){0,2}`)
	mcpSendGridKey  = regexp.MustCompile(`\bSG\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]+`)
)

// NewMCPMetadataCorpusBuilder applies the same rules to cached and freshly listed tools.
func NewMCPMetadataCorpusBuilder() BinaryCorpusBuilder {
	return BinaryCorpusBuilder{mcpMetadata: true}
}

// ErrMCPProviderSchemaKey prevents a provider match from renaming a tool argument.
var ErrMCPProviderSchemaKey = errors.New("a schema key matches a provider credential")

// MCPMetadataJSON protects schema keys and string values.
func (s *SecretSnapshot) MCPMetadataJSON(raw json.RawMessage) (json.RawMessage, error) {
	return exactJSON(raw, s.MCPMetadataString, func(key string) error {
		// Preserve the strict path for registered secrets, including its collision errors.
		if s.ExactBinaryString(key) == key {
			return ErrMCPProviderSchemaKey
		}
		return nil
	})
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
		return Marker, mcpRegisteredSecretRule
	}

	registered := s.maskMCPRegistrations(value)
	if registered == value {
		return maskMCPCredentials(value)
	}
	// Either rule can consume part of the other match. Hide the field if the two orders disagree.
	masked, _ := maskMCPCredentials(registered)
	credentials, _ := maskMCPCredentials(value)
	if credentials != value && s.maskMCPRegistrations(credentials) != masked {
		return Marker, mcpRegisteredSecretRule
	}
	return masked, mcpRegisteredSecretRule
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
	pointerKeys := mcpPointerKeys(value)
	text = replaceProviderCredentials(text, func(token string) string {
		if mcpProviderName.MatchString(token) || pointerKeys[token] || (value == token && isMCPSurrogateKey(token)) {
			return token
		}
		return Marker
	})
	if rule == "" && text != value {
		rule = "provider_token"
		if strings.Contains(value, privateKeyBlockEnd) && privateKeyBlockPattern.MatchString(value) {
			rule = "private_key"
		}
	}
	text = redactCanonical(text, replaceMCPAssignments)
	if rule == "" && text != value {
		rule = "credential"
	}
	return text, rule
}

// A warehouse column and the pointers to it must share one name. Never exempt a Stripe key.
func isMCPSurrogateKey(token string) bool {
	return mcpSurrogateKey.MatchString(token) && !strings.HasPrefix(token, "sk_live_") &&
		!strings.HasPrefix(token, "sk_test_")
}

// Decode each pointer once, even when it contains many provider-shaped segments.
func mcpPointerKeys(value string) map[string]bool {
	pointer := jsontext.Pointer(strings.TrimPrefix(value, "#"))
	if !strings.HasPrefix(string(pointer), "/") || !strings.Contains(value, "/sk_") || !pointer.IsValid() {
		return nil
	}
	keys := make(map[string]bool)
	for segment := range pointer.Tokens() {
		if isMCPSurrogateKey(segment) {
			keys[segment] = true
		}
	}
	return keys
}

func replaceMCPAssignments(value string) string {
	unsafeLabel := false
	text := replaceAtCandidates(value, assignmentPattern, nextAssignmentCandidate, func(match string) string {
		if !mcpTokenLabel.MatchString(match) {
			return redactAssignment(match)
		}
		// A label must not consume the key of a second assignment or an authentication scheme.
		_, word, _ := strings.Cut(match, ":")
		word = strings.Trim(word, " .!?)\t")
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
