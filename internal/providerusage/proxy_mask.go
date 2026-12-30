package providerusage

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// ProxySource supplies provider-proxy state and account usage reads without coupling
// providerusage to the providerproxy package.
type ProxySource interface {
	Status() ProxyStatus
	Pool(providerID, model string) (ProxyPool, bool)
	Accounts(providerID string) []ProxyAccount
	ReadUsage(ctx context.Context, account ProxyAccount) (ProxyUpstreamResponse, error)
}

// ProxyAgyModelsSource is an optional extension for fetching Antigravity per-model quota windows.
type ProxyAgyModelsSource interface {
	ReadAgyModels(ctx context.Context, account ProxyAccount) (ProxyUpstreamResponse, error)
}

type ProxyStatus struct {
	Enabled          bool
	BaseURL          string
	State            string
	HasManagementKey bool
	ErrorCode        string
	ErrorMessage     string
	ErrorAction      string
}

type ProxyPool struct {
	State     PoolState
	Total     int
	Available int
	ReopensAt *time.Time
}

type ProxyAccount struct {
	ID          string
	Family      string
	Label       string
	Plan        string
	State       PoolAccountState
	Blocks      []ProxyAccountBlock
	AvailableAt *time.Time
}

type ProxyAccountBlock struct {
	Model   string
	Quota   bool
	RetryAt *time.Time
}

type ProxyUpstreamResponse struct {
	StatusCode int
	Body       []byte
}

type ProxyCollectorOptions struct {
	Source          ProxySource
	Now             func() time.Time
	RefreshInterval time.Duration
}

const maskedAccountPlaceholder = "***"

// MaskAccountLabel masks an account email or display label for default responses.
// Email labels preserve at most two leading runes and the top-level domain (e.g. pe***@***.com).
func MaskAccountLabel(label string) string {
	trimmed := strings.TrimSpace(label)
	if trimmed == "" {
		return ""
	}
	if local, domain, ok := strings.Cut(trimmed, "@"); ok && local != "" && domain != "" &&
		!strings.ContainsAny(trimmed, " \t\r\n") {
		maskedLocal := maskLabelPrefix(local)
		maskedDomain := maskedAccountPlaceholder
		if dot := strings.LastIndex(domain, "."); dot > 0 && dot < len(domain)-1 {
			maskedDomain += domain[dot:]
		}
		return maskedLocal + "@" + maskedDomain
	}
	return maskLabelPrefix(trimmed)
}

// MaskAccountEmail masks labels that contain an email address while preserving non-email display names.
func MaskAccountEmail(label string) string {
	if strings.Contains(label, "@") {
		return MaskAccountLabel(label)
	}
	return label
}

func maskLabelPrefix(value string) string {
	runes := []rune(value)
	switch {
	case len(runes) > 2:
		return string(runes[:2]) + maskedAccountPlaceholder
	case len(runes) == 2:
		return string(runes[:1]) + maskedAccountPlaceholder
	default:
		return maskedAccountPlaceholder
	}
}

// ProxyQuotaAvailable reports whether a proxy-collected upstream usage response shows open quota
// with no exhausted window. Intended for background recovery checks (ADR-006).
func ProxyQuotaAvailable(family string, statusCode int, body, agyModelsBody []byte) bool {
	if statusCode != http.StatusOK {
		return false
	}
	var (
		snapshot Snapshot
		blocked  bool
		err      error
	)
	switch family {
	case claudeProviderID:
		snapshot, err = decodeClaudeUsage(body)
	case codexProviderID:
		snapshot, blocked, err = decodeCodexHTTPWithLimitFlag(body)
	case agyProviderID:
		snapshot, err = decodeProxyAgyUsage(body, agyModelsBody)
	default:
		return false
	}
	if err != nil || blocked {
		return false
	}
	measured := false
	for _, w := range snapshot.Windows {
		if w.UsedPercent == nil {
			continue
		}
		measured = true
		if *w.UsedPercent >= 100 {
			return false
		}
	}
	return measured
}

func decodeProxyAgyUsage(summaryBody, modelsBody []byte) (Snapshot, error) {
	var summary agyQuotaSummary
	var summaryWindows []Window
	var summaryErr error
	if len(summaryBody) > 0 {
		if err := json.Unmarshal(summaryBody, &summary); err != nil {
			summaryErr = NewUsageError(ErrorCodeParseError, agyLabel)
		} else {
			summaryWindows, summaryErr = summary.windows()
		}
	}
	var geminiWindows []Window
	var modelsErr error
	if len(modelsBody) > 0 {
		var available agyAvailableModelsResponse
		if err := json.Unmarshal(modelsBody, &available); err != nil {
			modelsErr = NewUsageError(ErrorCodeParseError, agyLabel)
		} else {
			geminiWindows, modelsErr = available.geminiWindows()
		}
	}
	windows := mergeAgyWindows(summaryWindows, geminiWindows)
	if len(windows) == 0 {
		return Snapshot{}, cmp.Or(summaryErr, modelsErr, error(NewUsageError(ErrorCodeParseError, agyLabel)))
	}
	for i := range windows {
		if windows[i].UsedPercent != nil && *windows[i].UsedPercent == 0 {
			windows[i].ResetsAt = nil
		}
	}
	return Snapshot{
		Windows:   windows,
		Balances:  []Balance{},
		SpendCaps: []SpendCap{},
	}, nil
}

func proxyBaseSnapshot(t Target) Snapshot {
	return Snapshot{
		ProviderID:   t.ProviderID,
		ProviderName: t.ProviderName,
		Status:       StatusOK,
		Source:       &Source{Kind: SourceKindProviderProxy, Label: providerProxySourceLabel},
		Accounts:     []PoolAccount{},
		Windows:      []Window{},
		Balances:     []Balance{},
		SpendCaps:    []SpendCap{},
	}
}

func proxyConnectionKey(status ProxyStatus) string {
	return status.BaseURL + "\x00" + fmt.Sprint(status.HasManagementKey)
}

func proxyStatusError(status ProxyStatus) *UsageError {
	switch status.State {
	case "connected":
		if !status.HasManagementKey {
			return &UsageError{
				Code:    ErrorCodeProviderProxyManagementKeyMissing,
				Message: "Add the management key to read account usage.",
				Action:  string(ActionConfigure),
			}
		}
		return nil
	case "checking":
		return &UsageError{
			Code:    ErrorCodeProviderProxyChecking,
			Message: "Checking the provider proxy.",
			Action:  string(ActionRetry),
		}
	case "client_key_refused":
		return &UsageError{
			Code:    ErrorCodeProviderProxyClientKeyRefused,
			Message: "The provider proxy refused the client key.",
			Action:  string(ActionConfigure),
		}
	case "management_key_refused":
		return &UsageError{
			Code: ErrorCodeProviderProxyManagementKeyRefused,
			Message: "The provider proxy refused the management key. " +
				"CompozyOS will not try again until you change it.",
			Action: string(ActionConfigure),
		}
	case "update_required":
		return &UsageError{
			Code:    ErrorCodeProviderProxyUpdateRequired,
			Message: "This CLIProxyAPI version has no v8 management API.",
			Action:  string(ActionConfigure),
		}
	case "address_not_allowed":
		return proxyAddressNotAllowedError()
	default:
		if status.ErrorCode == string(ErrorCodeProviderProxyAddressNotAllowed) {
			return proxyAddressNotAllowedError()
		}
		return &UsageError{
			Code:    ErrorCodeProviderProxyUnreachable,
			Message: "The provider proxy does not answer.",
			Action:  string(ActionRetry),
		}
	}
}

func proxyAddressNotAllowedError() *UsageError {
	return &UsageError{
		Code:    ErrorCodeProviderProxyAddressNotAllowed,
		Message: "Use https, or http to an address on this computer or your private network.",
		Action:  string(ActionConfigure),
	}
}

func classifyProxyStatusCode(statusCode int, providerName string) *UsageError {
	switch statusCode {
	case http.StatusTooManyRequests:
		return NewUsageError(ErrorCodeProviderRateLimited, providerName)
	case http.StatusUnauthorized:
		return NewUsageError(ErrorCodeAuthExpired, providerName)
	case http.StatusForbidden:
		return NewUsageError(ErrorCodeAuthScope, providerName)
	default:
		return NewUsageError(ErrorCodeProviderUnavailable, providerName)
	}
}

func applyProxyBlocks(windows []Window, blocks []ProxyAccountBlock, now time.Time) []Window {
	if len(windows) == 0 || len(blocks) == 0 {
		return windows
	}
	for _, block := range blocks {
		if !block.Quota {
			continue
		}
		if block.RetryAt != nil && !block.RetryAt.After(now) {
			continue
		}
		if block.Model == "" {
			idx := primaryWindowIndex(windows)
			if idx >= 0 {
				windows[idx].UsedPercent = new(100.0)
				if block.RetryAt != nil {
					windows[idx].ResetsAt = clonePointer(block.RetryAt)
				}
			}
			continue
		}
		slug := modelSlug(block.Model)
		if slug == "" {
			continue
		}
		for i := range windows {
			if windows[i].Kind != WindowKindModel {
				continue
			}
			if strings.Contains(windows[i].ID, slug) || strings.Contains(modelSlug(windows[i].Label), slug) {
				windows[i].UsedPercent = new(100.0)
				if block.RetryAt != nil {
					windows[i].ResetsAt = clonePointer(block.RetryAt)
				}
			}
		}
	}
	return windows
}

func primaryWindowIndex(windows []Window) int {
	for i := range windows {
		if windows[i].Kind == WindowKindSession {
			return i
		}
	}
	for i := range windows {
		if windows[i].Kind != WindowKindModel {
			return i
		}
	}
	if len(windows) > 0 {
		return 0
	}
	return -1
}

func earliestExhaustedReset(windows []Window, now time.Time) *time.Time {
	var earliest *time.Time
	for i := range windows {
		w := windows[i]
		if w.UsedPercent == nil || *w.UsedPercent < 100 || w.ResetsAt == nil || !w.ResetsAt.After(now) {
			continue
		}
		if earliest == nil || w.ResetsAt.Before(*earliest) {
			earliest = clonePointer(w.ResetsAt)
		}
	}
	return earliest
}

func earliestWaitingAvailable(accounts []PoolAccount, now time.Time) *time.Time {
	var earliest *time.Time
	for i := range accounts {
		if accounts[i].State != PoolAccountWaiting || accounts[i].AvailableAt == nil ||
			!accounts[i].AvailableAt.After(now) {
			continue
		}
		if earliest == nil || accounts[i].AvailableAt.Before(*earliest) {
			earliest = clonePointer(accounts[i].AvailableAt)
		}
	}
	return earliest
}
