package providerusage

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode"

	"github.com/compozy/compozy/internal/config"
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
	RetryAfter *time.Time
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
// for background recovery checks (ADR-006).
//
// For Claude and Codex, recovery checks account-level windows (ignoring WindowKindModel for account
// blocks) and the top-level Codex limit flag, requiring at least one measured account window while
// ignoring unmeasured (nil UsedPercent) windows. When the account has only model-scoped quota
// blocks, matching model windows (via proxy_blocks.go matching) must also remain below 100 percent
// and unblocked.
//
// Antigravity exposes model-scoped quota windows only (no account-level window), so at least one
// window must be measured and no measured window may be at 100 percent.
func ProxyQuotaAvailable(
	family string,
	statusCode int,
	body, agyModelsBody []byte,
	blocks []ProxyAccountBlock,
) bool {
	if statusCode != http.StatusOK {
		return false
	}
	var (
		snapshot      Snapshot
		blocked       bool
		blockedModels map[string]bool
		err           error
	)
	switch family {
	case claudeProviderID:
		snapshot, err = decodeClaudeUsage(body)
	case codexProviderID:
		snapshot, blocked, blockedModels, err = decodeCodexHTTPWithMode(body, true)
	case agyProviderID:
		snapshot, err = decodeProxyAgyUsage(body, agyModelsBody)
	default:
		return false
	}
	if err != nil || blocked {
		return false
	}
	if family == agyProviderID {
		// Agy exposes model windows only; require at least one measured window and none at 100%.
		return hasMeasuredWindowBelowLimit(snapshot.Windows, false)
	}
	if !hasMeasuredWindowBelowLimit(snapshot.Windows, true) {
		return false
	}
	if modelBlocks, ok := modelOnlyQuotaBlocks(blocks); ok {
		return !matchingModelBlocked(snapshot.Windows, blockedModels, modelBlocks)
	}
	return true
}

func hasMeasuredWindowBelowLimit(windows []Window, accountOnly bool) bool {
	measured := 0
	for _, w := range windows {
		if accountOnly && w.Kind == WindowKindModel {
			continue
		}
		if w.UsedPercent == nil {
			continue
		}
		measured++
		if *w.UsedPercent >= 100 {
			return false
		}
	}
	return measured > 0
}

func modelOnlyQuotaBlocks(blocks []ProxyAccountBlock) ([]string, bool) {
	var models []string
	for _, b := range blocks {
		if !b.Quota {
			continue
		}
		if b.Model == "" {
			return nil, false
		}
		models = append(models, b.Model)
	}
	return models, len(models) > 0
}

func matchingModelBlocked(windows []Window, blockedModels map[string]bool, blockModels []string) bool {
	for _, model := range blockModels {
		if slug := modelSlug(model); slug != "" && blockedModels[slug] {
			return true
		}
		for _, w := range windows {
			if !windowMatchesModelBlock(w, model) {
				continue
			}
			if w.UsedPercent != nil && *w.UsedPercent >= 100 {
				return true
			}
		}
	}
	return false
}

func decodeProxyAgySummary(summaryBody []byte) ([]Window, error) {
	if len(summaryBody) == 0 {
		return nil, nil
	}
	var summary agyQuotaSummary
	if err := json.Unmarshal(summaryBody, &summary); err != nil {
		return nil, NewUsageError(ErrorCodeParseError, agyLabel)
	}
	return summary.windows()
}

func decodeProxyAgyModels(modelsBody []byte) ([]Window, error) {
	if len(modelsBody) == 0 {
		return nil, nil
	}
	var available agyAvailableModelsResponse
	if err := json.Unmarshal(modelsBody, &available); err != nil {
		return nil, NewUsageError(ErrorCodeParseError, agyLabel)
	}
	return available.geminiWindows()
}

func finalizeProxyAgySnapshot(summaryWindows, geminiWindows []Window, summaryErr, modelsErr error) (Snapshot, error) {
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

func decodeProxyAgyUsage(summaryBody, modelsBody []byte) (Snapshot, error) {
	summaryWindows, summaryErr := decodeProxyAgySummary(summaryBody)
	geminiWindows, modelsErr := decodeProxyAgyModels(modelsBody)
	if modelsErr != nil {
		return Snapshot{}, modelsErr
	}
	return finalizeProxyAgySnapshot(summaryWindows, geminiWindows, summaryErr, modelsErr)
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

func classifyProxyStatusCode(statusCode int, retryAfter *time.Time, providerName string) *UsageError {
	switch statusCode {
	case http.StatusTooManyRequests:
		if retryAfter != nil {
			return RateLimited(providerName, *retryAfter)
		}
		return NewUsageError(ErrorCodeProviderRateLimited, providerName)
	case http.StatusUnauthorized:
		return NewUsageError(ErrorCodeAuthExpired, providerName)
	case http.StatusForbidden:
		return NewUsageError(ErrorCodeAuthScope, providerName)
	default:
		return NewUsageError(ErrorCodeProviderUnavailable, providerName)
	}
}

const maxProxyLimitLabelLen = 64

func applyProxyPlan(entry *proxyAccountCache, account *Account) {
	if account == nil {
		return
	}
	raw := strings.TrimSpace(account.Plan)
	if raw == "" {
		return
	}
	if config.IsSafeProviderProxyPlan(raw) {
		entry.plan = raw
		return
	}
	entry.plan = ""
}

func proxyCodexLimitLabel(raw string) (slug, label string, ok bool) {
	if strings.Contains(raw, "@") {
		return "", "", false
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", "", false
	}
	slug = modelSlug(trimmed)
	if slug == "" || len(slug) > maxProxyLimitLabelLen {
		return "", "", false
	}
	if isSafeProxyLimitLabel(trimmed) {
		return slug, trimmed, true
	}
	if isSafeProxyLimitLabel(slug) {
		return slug, slug, true
	}
	return "", "", false
}

func isSafeProxyLimitLabel(s string) bool {
	if s == "" || len(s) > maxProxyLimitLabelLen || strings.Contains(s, "@") {
		return false
	}
	for _, r := range s {
		if !unicode.IsPrint(r) {
			return false
		}
	}
	return true
}
