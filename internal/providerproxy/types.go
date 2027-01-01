package providerproxy

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/config"
)

type PoolStatus string

const (
	Open      PoolStatus = "open"
	Waiting   PoolStatus = "waiting"
	Unknown   PoolStatus = "unknown"
	NoAccount PoolStatus = "no_account"
)

type Pool struct {
	Status    PoolStatus `json:"state"`
	Total     int        `json:"accounts_total"`
	Available int        `json:"accounts_available"`
	ReopensAt *time.Time `json:"reopens_at"`
}

const (
	ProviderClaude = "claude"
	ProviderCodex  = "codex"
	ProviderAgy    = "agy"
)

const (
	RouteAutomatic           = "automatic"
	RouteDirect              = "direct"
	ActiveRouteProxy         = "proxy"
	ActiveRouteCustomCommand = "custom_command"
)

const (
	apiTypeAnthropic = "anthropic"
	apiTypeOpenAI    = "openai"
	apiTypeAgyBridge = "genai"
)

const (
	// WarningAgyNoModels reports that the proxy has no usable Antigravity models, so agy stays direct.
	WarningAgyNoModels = "agy_no_models"
)

type AccountState string

const (
	AccountStateAvailable   AccountState = "available"
	AccountStateWaiting     AccountState = "waiting"
	AccountStateOff         AccountState = "off"
	AccountStateNeedsSignIn AccountState = "needs_sign_in"
)

type Account struct {
	ID                          string
	Family                      string
	Label                       string `json:"-" yaml:"-" toml:"-"`
	Plan                        string `json:"-" yaml:"-" toml:"-"`
	State                       AccountState
	Blocks                      []Block `json:"-" yaml:"-" toml:"-"`
	AvailableAt                 *time.Time
	authIndex, upstreamID, name string
	project                     string
}

func (a Account) Format(w fmt.State, _ rune) { _, _ = fmt.Fprint(w, a.ID) }
func (a Account) LogValue() slog.Value       { return slog.StringValue(a.ID) }

type Block struct {
	Model   string
	Quota   bool
	RetryAt *time.Time
}

func accountBlockState(blocks []Block, model string, now time.Time) (bool, bool, *time.Time) {
	blocked := false
	nonQuota := false
	unknownRetry := false
	var reopensAt *time.Time
	for _, b := range blocks {
		if b.Model != "" && b.Model != model {
			continue
		}
		if !b.Quota && b.RetryAt != nil && !b.RetryAt.After(now) {
			continue
		}
		blocked = true
		if !b.Quota {
			nonQuota = true
		}
		if b.RetryAt == nil || !b.RetryAt.After(now) {
			unknownRetry = true
			continue
		}
		if reopensAt == nil || b.RetryAt.After(*reopensAt) {
			t := *b.RetryAt
			reopensAt = &t
		}
	}
	if unknownRetry {
		reopensAt = nil
	}
	return blocked, nonQuota, reopensAt
}

func ComputePool(accounts []Account, family, model string, now time.Time) Pool {
	p := Pool{Status: NoAccount}
	mixed := false
	var first *time.Time
	for _, a := range accounts {
		if a.Family != family || a.State == AccountStateOff || a.State == AccountStateNeedsSignIn {
			continue
		}
		p.Total++
		blocked, nonQuota, reopensAt := accountBlockState(a.Blocks, model, now)
		if !blocked {
			p.Available++
			continue
		}
		if nonQuota {
			mixed = true
		}
		if reopensAt != nil && (first == nil || reopensAt.Before(*first)) {
			t := *reopensAt
			first = &t
		}
	}
	switch {
	case p.Available > 0:
		p.Status = Open
	case mixed:
		p.Status = Unknown
	case p.Total > 0:
		p.Status = Waiting
		p.ReopensAt = first
	}
	return p
}

type PoolState struct {
	Pool           Pool
	RouteID        string
	RuntimeRouteID string
	ResumeSessions bool
	Routed         bool
}

type Route struct {
	ID, ACPProviderID, APIType, BaseURL string
	Bridge                              bool `json:"bridge,omitempty"`
	runtimeID                           string
	headers                             map[string]string
	models                              []string
}

func (r Route) Format(w fmt.State, _ rune)   { _, _ = fmt.Fprint(w, r.ID) }
func (r Route) LogValue() slog.Value         { return slog.StringValue(r.ID) }
func (r Route) MarshalJSON() ([]byte, error) { type public Route; return json.Marshal(public(r)) }
func (r Route) Identity() string             { return r.ID }

// RuntimeIdentity returns the in-memory route identity that advances on origin or client-key change.
func (r Route) RuntimeIdentity() string { return r.runtimeID }

// Models returns a copy of the provider models captured with this route under the same lock.
func (r Route) Models() []string { return slices.Clone(r.models) }

// ClientKey returns the proxy client key carried by this route without exposing it in logs or JSON.
func (r Route) ClientKey() string {
	if auth := strings.TrimSpace(r.headers["Authorization"]); auth != "" {
		if token, ok := strings.CutPrefix(auth, "Bearer "); ok {
			return strings.TrimSpace(token)
		}
	}
	return strings.TrimSpace(r.headers["X-Api-Key"])
}

type Status struct {
	Enabled          bool             `json:"enabled"`
	Kind             string           `json:"kind"`
	BaseURL          string           `json:"base_url,omitempty"`
	State            string           `json:"state"`
	Version          string           `json:"version"`
	CheckedAt        *time.Time       `json:"checked_at"`
	HasClientKey     bool             `json:"has_client_key"`
	HasManagementKey bool             `json:"has_management_key"`
	Recheck          RecheckStatus    `json:"recheck"`
	ResumeSessions   bool             `json:"resume_sessions"`
	Warnings         []string         `json:"warnings"`
	Providers        []ProviderStatus `json:"providers"`
	Error            *Problem         `json:"error"`
}

const (
	RecheckReasonEndpointUnavailable  = "verify_endpoint_unavailable"
	RecheckReasonManagementKeyMissing = "management_key_missing"
	RecheckReasonManagementKeyRefused = "management_key_refused"
)

type RecheckStatus struct {
	Enabled   bool   `json:"enabled"`
	Available bool   `json:"available"`
	Reason    string `json:"reason,omitempty"`
}

type ProviderStatus struct {
	ProviderID      string `json:"provider_id"`
	Route           string `json:"route"`
	ActiveRoute     string `json:"active_route"`
	Pool            Pool   `json:"pool"`
	CommandOverride bool   `json:"command_override"`
}

const (
	StateOff                  = "off"
	StateChecking             = "checking"
	StateConnected            = "connected"
	StateUnreachable          = "unreachable"
	StateClientKeyRefused     = "client_key_refused"
	StateManagementKeyRefused = "management_key_refused"
	StateUpdateRequired       = "update_required"
)

const (
	ReasonAddressNotAllowed                  = "address_not_allowed"
	ReasonPrivateHTTPAcknowledgementRequired = "private_http_acknowledgement_required"
	ReasonManagementKeyMissing               = "management_key_missing"
	ReasonOperatorOnly                       = "operator_only"
	ReasonProviderUnsupported                = "provider_unsupported"
	ReasonAccountNotFound                    = "account_not_found"
	ReasonAccountRecheckIneligible           = "account_recheck_ineligible"
)

const (
	ProblemCodeAddressNotAllowed                  = "provider_proxy_address_not_allowed"
	ProblemCodePrivateHTTPAcknowledgementRequired = "provider_proxy_private_http_acknowledgement_required"
	ProblemCodeClientKeyRefused                   = "provider_proxy_client_key_refused"
	ProblemCodeManagementKeyMissing               = "provider_proxy_management_key_missing"
	ProblemCodeManagementKeyRefused               = "provider_proxy_management_key_refused"
	ProblemCodeUpdateRequired                     = "provider_proxy_update_required"
	ProblemCodeOperatorOnly                       = "provider_proxy_operator_only"
	ProblemCodeProviderUnsupported                = "provider_proxy_provider_unsupported"
	ProblemCodeAccountNotFound                    = "provider_proxy_account_not_found"
	ProblemCodeAccountRecheckIneligible           = "provider_proxy_account_recheck_ineligible"
	ProblemCodeNoAccount                          = "provider_proxy_no_account"
	ProblemCodeUnreachable                        = "provider_proxy_unreachable"
)

type Problem struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Action  string `json:"action"`
}

func (p Problem) Error() string { return p.Message }

// ProblemForState maps an internal proxy state or request failure reason to a public problem.
func ProblemForState(state, address string) *Problem {
	p := &Problem{}
	switch state {
	case ReasonAddressNotAllowed:
		p.Code = ProblemCodeAddressNotAllowed
		p.Message = "Use https, or http to an address on this computer or your private network."
		p.Action = "Correct the address."
	case ReasonPrivateHTTPAcknowledgementRequired:
		p.Code = ProblemCodePrivateHTTPAcknowledgementRequired
		p.Message = "Confirm that this private network HTTP address sends credentials without encryption before connecting."
		p.Action = "Confirm private HTTP and try again."
	case StateClientKeyRefused:
		p.Code = ProblemCodeClientKeyRefused
		p.Message = "The provider proxy refused the client key."
		p.Action = "Run compozy provider proxy connect with a valid key."
	case ReasonManagementKeyMissing:
		p.Code = ProblemCodeManagementKeyMissing
		p.Message = "The provider proxy has no management key."
		p.Action = "Add the management key to test accounts and see limits."
	case StateManagementKeyRefused:
		p.Code = ProblemCodeManagementKeyRefused
		p.Message = "The provider proxy refused the management key. CompozyOS will not try again until you change it."
		p.Action = "Enter the key again."
	case StateUpdateRequired:
		p.Code = ProblemCodeUpdateRequired
		p.Message = "This CLIProxyAPI version has no v8 management API."
		p.Action = "Update CLIProxyAPI."
	case ReasonOperatorOnly:
		p.Code = ProblemCodeOperatorOnly
		p.Message = "Only the operator can change the provider proxy."
		p.Action = "Ask the operator."
	case ReasonProviderUnsupported:
		p.Code = ProblemCodeProviderUnsupported
		p.Message = "This provider cannot use the provider proxy."
		p.Action = "Remove it from provider_proxy.providers."
	case ReasonAccountNotFound:
		p.Code = ProblemCodeAccountNotFound
		p.Message = "The provider proxy account was not found."
		p.Action = "Run compozy provider usage to list accounts."
	case ReasonAccountRecheckIneligible:
		p.Code = ProblemCodeAccountRecheckIneligible
		p.Message = "This account is disabled or needs sign-in."
		p.Action = "Enable the account or sign in to it in CLIProxyAPI."
	default:
		p.Code = ProblemCodeUnreachable
		p.Message = "The provider proxy does not answer."
		if _, valid := config.ProviderProxyOrigin(address); valid {
			p.Message = "The provider proxy at " + address + " does not answer."
		}
		p.Action = "Start the proxy, or run compozy provider proxy off."
	}
	return p
}

func stateForProblem(p *Problem) string {
	if p == nil {
		return StateUnreachable
	}
	switch p.Code {
	case ProblemCodeClientKeyRefused:
		return StateClientKeyRefused
	case ProblemCodeManagementKeyMissing:
		return ReasonManagementKeyMissing
	case ProblemCodeManagementKeyRefused:
		return StateManagementKeyRefused
	case ProblemCodeUpdateRequired:
		return StateUpdateRequired
	case ProblemCodeAddressNotAllowed:
		return ReasonAddressNotAllowed
	case ProblemCodePrivateHTTPAcknowledgementRequired:
		return ReasonPrivateHTTPAcknowledgementRequired
	case ProblemCodeOperatorOnly:
		return ReasonOperatorOnly
	case ProblemCodeProviderUnsupported:
		return ReasonProviderUnsupported
	case ProblemCodeAccountNotFound:
		return ReasonAccountNotFound
	case ProblemCodeAccountRecheckIneligible:
		return ReasonAccountRecheckIneligible
	default:
		return StateUnreachable
	}
}

type ServerInfo struct {
	Version  string
	Recheck  bool
	Owners   map[string]string
	Accounts []Account
}

type UpstreamResponse struct {
	StatusCode int        `json:"status_code"`
	Body       string     `json:"-"           yaml:"-" toml:"-"`
	RetryAfter *time.Time `json:"-"           yaml:"-" toml:"-"`
}

func (u UpstreamResponse) LogValue() slog.Value       { return slog.IntValue(u.StatusCode) }
func (u UpstreamResponse) Format(w fmt.State, _ rune) { _, _ = fmt.Fprint(w, u.StatusCode) }

type Client interface {
	Check(context.Context) (ServerInfo, error)
	Accounts(context.Context) ([]Account, error)
	ModelOwners(context.Context) (map[string]string, error)
	ReadUsage(context.Context, Account) (UpstreamResponse, error)
	Verify(context.Context, Account) error
}
