package actor

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"
)

const (
	claimTokenRandomBytes = 32
	claimTokenHashPrefix  = "sha256:"
)

var claimTokenPattern = regexp.MustCompile(`(?i)compozy_claim_[A-Za-z0-9_-]+`)

// NewClaimToken generates one raw bearer token for a successful claim response.
func NewClaimToken() (string, error) {
	random := make([]byte, claimTokenRandomBytes)
	if _, err := rand.Read(random); err != nil {
		return "", fmt.Errorf("actor: generate claim token: %w", err)
	}
	return "compozy_claim_" + base64.RawURLEncoding.EncodeToString(random), nil
}

// RedactClaimTokens replaces raw claim bearer tokens in free-form strings.
func RedactClaimTokens(value string) string {
	if !hasClaimPrefixFold(value) {
		return value
	}
	return claimTokenPattern.ReplaceAllString(value, "compozy_claim_[REDACTED]")
}

// ClaimTokenHash returns the canonical hash persisted for one raw claim token.
func ClaimTokenHash(rawToken string) (string, error) {
	token := strings.TrimSpace(rawToken)
	if token == "" {
		return "", fmt.Errorf("%w: claim_token is required", ErrValidation)
	}
	sum := sha256.Sum256([]byte(token))
	return claimTokenHashPrefix + hex.EncodeToString(sum[:]), nil
}

// VerifyClaimToken reports whether rawToken hashes to the persisted canonical hash.
func VerifyClaimToken(rawToken string, persistedHash string) bool {
	token := strings.TrimSpace(rawToken)
	hash := canonicalClaimTokenHash(persistedHash)
	if token == "" || hash == "" {
		return false
	}
	sum := sha256.Sum256([]byte(token))
	computed := hex.EncodeToString(sum[:])
	return subtle.ConstantTimeCompare([]byte(computed), []byte(hash)) == 1
}

func canonicalClaimTokenHash(value string) string {
	hash := strings.TrimSpace(value)
	hash = strings.TrimPrefix(hash, claimTokenHashPrefix)
	if !IsCanonicalClaimTokenHash(hash) {
		return ""
	}
	return hash
}

// IsCanonicalClaimTokenHash validates a canonical SHA-256 lease fence.
func IsCanonicalClaimTokenHash(value string) bool {
	hash := strings.TrimSpace(value)
	hash = strings.TrimPrefix(hash, claimTokenHashPrefix)
	if len(hash) != 64 {
		return false
	}
	for _, r := range hash {
		if (r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') {
			continue
		}
		return false
	}
	return true
}

// ContainsRawClaimToken reports whether value contains a concrete execution-claim bearer token.
func ContainsRawClaimToken(value string) bool {
	if !hasClaimPrefixFold(value) {
		return false
	}
	for _, token := range claimTokenPattern.FindAllString(strings.TrimSpace(value), -1) {
		if !strings.EqualFold(token, "compozy_claim_token") {
			return true
		}
	}
	return false
}

type redactedClaimTokenError struct {
	message string
	cause   error
}

func (e *redactedClaimTokenError) Error() string {
	if e == nil {
		return ""
	}
	return e.message
}

func (e *redactedClaimTokenError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.cause
}

// RedactClaimTokenError wraps err when its text contains a raw claim token so public errors stay safe
// while preserving sentinel unwrapping.
func RedactClaimTokenError(err error) error {
	if err == nil {
		return nil
	}
	original := err.Error()
	redacted := RedactClaimTokens(original)
	if redacted == original {
		return err
	}
	return &redactedClaimTokenError{message: redacted, cause: err}
}

func hasClaimPrefixFold(value string) bool {
	const prefix = "compozy_claim_"
	if len(value) < len(prefix) {
		return false
	}
	limit := len(value) - len(prefix)
	for i := 0; i <= limit; i++ {
		if value[i] != 'c' && value[i] != 'C' {
			continue
		}
		if strings.EqualFold(value[i:i+len(prefix)], prefix) {
			return true
		}
	}
	return false
}
