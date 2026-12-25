package auth

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/redact"
)

// maxOAuthErrorCodeLength caps the provider-controlled code before it reaches logs or status.
const maxOAuthErrorCodeLength = 64

// WithAmbiguousRejectionLimit sets how many consecutive limit-eligible rejections end a grant;
// nonpositive values keep ambiguousRejectionAttempts.
func WithAmbiguousRejectionLimit(limit int) ServiceOption {
	return func(s *Service) {
		if limit > 0 {
			s.rejectionLimit = limit
		}
	}
}

// ambiguousRejectionAttempts bounds consecutive 4xx rejections whose code is neither a known grant
// rejection nor transient. Exponential backoff spreads these attempts over roughly two minutes, so a
// short provider glitch still recovers while a grant the provider ended stops retrying. Any other
// outcome in between restarts the count.
const ambiguousRejectionAttempts = 8

// refreshAttempt numbers one renewal and carries the consecutive limit-eligible rejections before it.
type refreshAttempt struct {
	number          int
	priorRejections int
}

// rejectionsAfter counts consecutive limit-eligible rejections including err; any other outcome resets it.
func (a refreshAttempt) rejectionsAfter(err error) int {
	if limitedRejection(err) {
		return a.priorRejections + 1
	}
	return 0
}

// limitedRejection reports an HTTP 4xx answer (other than 408 and 429) carrying an OAuth error code that
// neither ends the grant at once nor names a transient condition. Only these answers count toward
// ambiguousRejectionAttempts. A 4xx without a code, such as an HTML page from a proxy or captive
// portal, never ends the grant.
func limitedRejection(err error) bool {
	endpoint, ok := errors.AsType[*tokenEndpointError](err)
	if !ok || endpoint.code == "" || endpoint.status < 400 || endpoint.status >= 500 || endpoint.status == 408 ||
		endpoint.status == 429 {
		return false
	}
	return !grantEndingCode(endpoint.cause) && !transientCode(endpoint.cause)
}

// grantEndingCode reports OAuth codes that end the grant on the first rejection.
func grantEndingCode(cause string) bool {
	switch cause {
	case "invalid_grant", "revoked", "invalid_client", "unauthorized_client":
		return true
	default:
		return false
	}
}

// transientCode reports OAuth codes that name a temporary provider condition.
func transientCode(cause string) bool {
	return cause == "temporarily_unavailable" || cause == "server_error"
}

// RefreshFailure is the redacted record of the latest failed renewal for one credential target.
type RefreshFailure struct {
	// Class is the bounded failure class also logged as cause_class.
	Class string `json:"class"`
	// HTTPStatus is the response status of the token or metadata endpoint when the endpoint answered.
	HTTPStatus int `json:"http_status,omitempty"`
	// OAuthError is the provider's sanitized OAuth error code, including codes outside RFC 6749.
	OAuthError string `json:"oauth_error,omitempty"`
	// GrantRejected reports that the provider ended the grant, so only a new sign-in restores access.
	GrantRejected bool `json:"grant_rejected"`
	// Attempts counts consecutive failed renewals of the current grant.
	Attempts   int       `json:"attempts"`
	OccurredAt time.Time `json:"occurred_at"`
	// definition is the server definition fingerprint the failure belongs to; empty means unbound.
	definition string
}

// bindDefinition ties a failure to the definition it was observed under, so an edited endpoint
// never inherits another endpoint's rejection.
func bindDefinition(cfg ServerConfig, failure *RefreshFailure) *RefreshFailure {
	// An unfingerprintable definition leaves the failure unbound, which keeps it visible.
	if fingerprint, err := ServerDefinitionFingerprint(cfg); err == nil {
		failure.definition = fingerprint
	}
	return failure
}

// failureForDefinition drops a recorded failure that belongs to a different server definition.
func failureForDefinition(cfg ServerConfig, failure *RefreshFailure) *RefreshFailure {
	if failure == nil || failure.definition == "" {
		return failure
	}
	if current, err := ServerDefinitionFingerprint(cfg); err == nil && current != failure.definition {
		return nil
	}
	return failure
}

// Reason renders the status and code without provider-supplied descriptions.
func (f RefreshFailure) Reason() string {
	code := firstNonEmpty(f.OAuthError, f.Class)
	if f.HTTPStatus == 0 {
		return code
	}
	return "HTTP " + strconv.Itoa(f.HTTPStatus) + " " + code
}

func (f *RefreshFailure) clone() *RefreshFailure {
	if f == nil {
		return nil
	}
	copied := *f
	return &copied
}

func newRefreshFailure(err error, attempts int, rejected bool, at time.Time) *RefreshFailure {
	failure := &RefreshFailure{
		Class: refreshFailureClass(err), GrantRejected: rejected, Attempts: attempts, OccurredAt: at.UTC(),
	}
	if endpoint, ok := errors.AsType[*tokenEndpointError](err); ok {
		failure.HTTPStatus, failure.OAuthError = endpoint.status, endpoint.code
	}
	if discovery, ok := errors.AsType[*discoveryError](err); ok {
		failure.HTTPStatus = discovery.status
	}
	return failure
}

type tokenEndpointError struct {
	status int
	cause  string
	// code is the sanitized provider code; empty when absent or withheld as possible secret material.
	code string
}

func (e *tokenEndpointError) Error() string {
	return fmt.Sprintf("mcp auth: token endpoint rejected request with HTTP %d (%s)",
		e.status, firstNonEmpty(e.code, e.cause))
}

// newTokenEndpointError keeps unknown codes visible while withholding any code that echoes request secrets.
func newTokenEndpointError(status int, code string, request url.Values, clientSecret string) error {
	if strings.TrimSpace(code) == "" {
		return &tokenEndpointError{status: status, cause: "invalid_response"}
	}
	display := sanitizeOAuthErrorCode(code, request, clientSecret)
	cause := "token_endpoint"
	// Classify on the exact provider code: display normalization must not turn "invalid grant" into a
	// grant-ending invalid_grant.
	if display != "" {
		switch raw := strings.TrimSpace(code); raw {
		case "invalid_grant", "revoked", "invalid_client", "unauthorized_client", "invalid_request", "invalid_scope",
			"unsupported_grant_type", "temporarily_unavailable", "server_error":
			cause = raw
		}
	}
	return &tokenEndpointError{status: status, cause: cause, code: display}
}

// secretFormFields are the token request fields that carry credential material.
var secretFormFields = []string{"refresh_token", "code", "code_verifier", "client_secret", "client_assertion"}

func sanitizeOAuthErrorCode(code string, request url.Values, clientSecret string) string {
	code = strings.TrimSpace(code)
	if code == "" || redact.ContainsRegisteredSecret(code) || echoesSecret(code, clientSecret) {
		return ""
	}
	// Only credential-bearing fields count; public values such as grant_type=refresh_token would
	// otherwise withhold legitimate codes like invalid_refresh_token.
	for _, field := range secretFormFields {
		for _, value := range request[field] {
			if echoesSecret(code, value) {
				return ""
			}
		}
	}
	var out strings.Builder
	for _, r := range code {
		if out.Len() >= maxOAuthErrorCodeLength {
			break
		}
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '-', r == '.':
			out.WriteRune(r)
		default:
			out.WriteByte('_')
		}
	}
	return out.String()
}

// echoesSecret checks only credential values, so any non-empty echo is withheld whatever its length.
func echoesSecret(code string, secret string) bool {
	secret = strings.TrimSpace(secret)
	return secret != "" && strings.Contains(code, secret)
}

// definitiveRefreshFailure reports a rejection that retries cannot repair. Known grant rejections end
// the grant at once; other non-transient 4xx answers end it after ambiguousRejectionAttempts consecutive
// ones. 5xx, 408, 429, transient OAuth codes, non-4xx answers, network failures and timeouts stay
// retryable.
func definitiveRefreshFailure(err error, rejections int, limit int) bool {
	endpoint, ok := errors.AsType[*tokenEndpointError](err)
	if !ok || endpoint.status < 400 || endpoint.status >= 500 || endpoint.status == 429 || endpoint.status == 408 {
		return false
	}
	switch {
	case grantEndingCode(endpoint.cause):
		return true
	case transientCode(endpoint.cause):
		return false
	default:
		return limitedRejection(err) && rejections >= limit
	}
}

func refreshFailureClass(err error) string {
	if endpoint, ok := errors.AsType[*tokenEndpointError](err); ok {
		return endpoint.cause
	}
	if discovery, ok := errors.AsType[*discoveryError](err); ok {
		return discovery.class
	}
	switch {
	case errors.Is(err, context.Canceled):
		return failureClassCanceled
	case errors.Is(err, context.DeadlineExceeded):
		return failureClassTimeout
	case errors.Is(err, ErrTokenMutationStale):
		return "superseded"
	case errors.Is(err, ErrTokenBindingInvalid):
		return "binding_invalid"
	default:
		if _, ok := errors.AsType[net.Error](err); ok {
			return failureClassNetwork
		}
		return "refresh_unavailable"
	}
}

// withRefreshFailure attaches the latest failed renewal and states the action it requires.
func withRefreshFailure(status Status, failure *RefreshFailure) Status {
	if failure == nil {
		return status
	}
	status.LastRefreshFailure = failure
	switch {
	case failure.GrantRejected && !status.TokenPresent &&
		(status.Status == StatusNeedsLogin || status.Status == StatusUnconfigured):
		// An implicit remote without a stored registration reads unconfigured once its grant is gone;
		// the recorded rejection proves it needs a new sign-in.
		status.Status, status.AuthType = StatusNeedsLogin, firstNonEmpty(status.AuthType, authTypeOAuth)
		status.Diagnostic = "the provider ended this sign-in (" + failure.Reason() + "); sign in again"
	case status.Status == StatusExpired && status.Refreshable:
		status.Diagnostic = "renewal failed (" + failure.Reason() + "); retrying"
	}
	return status
}

// RefreshFailureReason renders the redacted status and code of a renewal error for operator diagnostics.
func RefreshFailureReason(err error) string {
	if err == nil {
		return ""
	}
	if discovery, ok := errors.AsType[*discoveryError](err); ok {
		return discovery.reason()
	}
	return newRefreshFailure(err, 0, false, time.Time{}).Reason()
}
