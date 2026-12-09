package providerusage

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	stdjson "encoding/json"
	"encoding/json/v2"
	"errors"
	"math"
	"net/http"
	"os"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/zalando/go-keyring"
)

const (
	agyProviderID = "agy"
	agyLabel      = "Antigravity"
	// The Antigravity CLI uses these go-keyring service and account identifiers.
	agyKeychainService = "gemini"
	agyKeychainAccount = "antigravity"
	agyKeyringPrefix   = "go-keyring-base64:"
	linuxPlatform      = "linux"
	windowsPlatform    = "windows"
	// The Code Assist backend serves quota only to Antigravity clients; the suffix names this reader.
	agyUserAgent = "antigravity compozy-provider-usage"
	// The Antigravity CLI meters its models on the daily Code Assist backend; the production
	// host answers the same calls with a separate, untouched quota and model catalog.
	agyBaseURL = "https://daily-cloudcode-pa.googleapis.com"
)

type AgyOption func(*AgyCollector)

// AgyCollector reads the Antigravity CLI quota summary with the CLI's stored login.
// It never refreshes or writes that login: an expired token waits for the CLI to renew it.
type AgyCollector struct {
	collectorHTTP
	keychain KeychainReader
	platform string
}

var _ Collector = (*AgyCollector)(nil)

func NewAgyCollector(options []CollectorOption, agyOptions ...AgyOption) *AgyCollector {
	c := &AgyCollector{
		collectorHTTP: newCollectorHTTP(agyBaseURL, options),
		keychain:      defaultAgyKeychain(),
		platform:      runtime.GOOS,
	}
	for _, option := range agyOptions {
		option(c)
	}
	return c
}

func WithAgyKeychain(reader KeychainReader) AgyOption {
	return func(c *AgyCollector) {
		if reader != nil {
			c.keychain = reader
		}
	}
}

// WithAgyPlatform overrides the host platform for collectors with an injected Keychain reader.
func WithAgyPlatform(platform string) AgyOption {
	return func(c *AgyCollector) { c.platform = platform }
}

func (*AgyCollector) ProviderID() string { return agyProviderID }

type agyCredential struct{ token, email string }

func (c agyCredential) identity() CredentialIdentity {
	return NewCredentialIdentity(SourceKindOAuthHTTP, []byte(c.token), c.email)
}

// credential reads the daemon user's login because aliases cannot select another account.
func (c *AgyCollector) credential(ctx context.Context, t Target, intent Intent) (agyCredential, error) {
	if t.ProviderID != agyProviderID {
		usage := NewUsageError(ErrorCodeNoCollector, t.ProviderID)
		usage.Message = "Usage is available only for the agy provider, not its aliases"
		return agyCredential{}, usage
	}
	if !slices.Contains([]string{keychainPlatform, linuxPlatform, windowsPlatform}, c.platform) {
		usage := NewUsageError(ErrorCodeNoCollector, agyProviderID)
		usage.Message = "Antigravity usage requires macOS, Linux, or Windows"
		return agyCredential{}, usage
	}
	if t.Route.NativeCommand == "" {
		usage := NewUsageError(ErrorCodeNoCollector, agyProviderID)
		usage.Message = "Install the Antigravity CLI (agy) on the daemon host to read usage"
		return agyCredential{}, usage
	}
	if !t.Route.KeychainAccess {
		usage := NewUsageError(ErrorCodeKeychainConsentRequired, agyProviderID)
		if c.platform != keychainPlatform {
			usage.Message = "Needs credential access"
		}
		return agyCredential{}, usage
	}
	data, err := c.keychain.Read(ctx, agyKeychainService, agyKeychainAccount, intent == IntentExplicit)
	defer clear(data)
	if err != nil {
		return agyCredential{}, agyKeychainError(c.platform, err)
	}
	return parseAgyCredential(data, c.now())
}

func agyKeychainError(platform string, err error) *UsageError {
	switch {
	case errors.Is(err, os.ErrNotExist), errors.Is(err, keyring.ErrNotFound):
		return NewUsageError(ErrorCodeAuthMissing, agyProviderID)
	case platform == keychainPlatform && errors.Is(err, os.ErrPermission):
		return NewUsageError(ErrorCodeKeychainDenied, agyProviderID)
	case platform == linuxPlatform && errors.Is(err, context.DeadlineExceeded):
		usage := NewUsageError(ErrorCodeKeychainReadTimeout, agyProviderID)
		usage.Message = "System keyring read timed out. Check the Secret Service on the daemon host and refresh."
		return usage
	}
	if usage, ok := errors.AsType[*UsageError](err); ok && usage.Code == ErrorCodeKeychainReadTimeout {
		return usage
	}
	usage := NewUsageError(ErrorCodeProviderUnavailable, agyProviderID)
	switch platform {
	case linuxPlatform:
		usage.Message = "Antigravity cannot read the system keyring. Check D-Bus and Secret Service on the daemon host."
		if errors.Is(err, os.ErrPermission) {
			usage.Message = "Unlock the system keyring and allow reads on the daemon host, then retry."
		}
	case windowsPlatform:
		usage.Message = "Antigravity cannot read Windows Credential Manager. Check access on the daemon host."
	}
	return usage
}

func parseAgyCredential(data []byte, now time.Time) (agyCredential, error) {
	payload := bytes.TrimSpace(data)
	if encoded, ok := bytes.CutPrefix(payload, []byte(agyKeyringPrefix)); ok {
		decoded := make([]byte, base64.StdEncoding.DecodedLen(len(encoded)))
		n, err := base64.StdEncoding.Decode(decoded, encoded)
		defer clear(decoded)
		if err != nil {
			return agyCredential{}, NewUsageError(ErrorCodeParseError, agyProviderID)
		}
		payload = decoded[:n]
	}
	var stored struct {
		Token struct {
			Access string `json:"access_token"`
			Expiry string `json:"expiry"`
		} `json:"token"`
		Email string `json:"id_token_email"`
	}
	if err := json.Unmarshal(payload, &stored); err != nil {
		return agyCredential{}, NewUsageError(ErrorCodeParseError, agyProviderID)
	}
	if stored.Token.Access == "" {
		return agyCredential{}, NewUsageError(ErrorCodeAuthMissing, agyProviderID)
	}
	if expiry, err := time.Parse(time.RFC3339Nano, stored.Token.Expiry); err != nil ||
		expiredCollectorToken(expiry.Unix(), now) {
		return agyCredential{}, NewUsageError(ErrorCodeAuthExpired, agyProviderID)
	}
	return agyCredential{token: stored.Token.Access, email: stored.Email}, nil
}

func (c *AgyCollector) Identity(ctx context.Context, t Target, intent Intent) (CredentialIdentity, error) {
	value, err := c.credential(ctx, t, intent)
	if err != nil {
		return CredentialIdentity{}, err
	}
	return value.identity(), nil
}

func (c *AgyCollector) post(ctx context.Context, path, token, body string, out any) error {
	headers := bearerHeaders(token)
	headers.Set("User-Agent", agyUserAgent)
	data, err := c.client().Do(ctx, http.MethodPost, path, headers, strings.NewReader(body), agyProviderID)
	if err != nil {
		return err
	}
	return decodeCollectorJSON(data, out, agyLabel)
}

func (c *AgyCollector) Collect(
	ctx context.Context,
	t Target,
	intent Intent,
	cred CredentialIdentity,
) (Snapshot, error) {
	value, err := c.credential(ctx, t, intent)
	if err != nil {
		return Snapshot{}, err
	}
	if !value.identity().Same(cred) {
		return Snapshot{}, NewUsageError(ErrorCodeAuthMissing, agyProviderID)
	}
	snapshot := c.snapshot(t, Source{Kind: SourceKindOAuthHTTP, Label: "Antigravity CLI OAuth"})
	plan, project := c.assist(ctx, value.token)
	snapshot.Account = &Account{Label: value.email, Plan: plan}
	var summary agyQuotaSummary
	summaryErr := c.post(ctx, "/v1internal:retrieveUserQuotaSummary", value.token, "{}", &summary)
	var summaryWindows []Window
	if summaryErr == nil {
		summaryWindows, summaryErr = summary.windows()
	} else if usageErr, ok := errors.AsType[*UsageError](summaryErr); ok &&
		usageErr.Code == ErrorCodeProviderRateLimited {
		snapshot.Status, snapshot.Error, snapshot.MeasuredAt = usageErr.Status(), usageErr, nil
		return snapshot, usageErr
	}
	geminiCtx, cancelGemini := optionalAgyLookupContext(ctx, len(summaryWindows) > 0)
	defer cancelGemini()
	geminiWindows, geminiErr := c.geminiWindows(geminiCtx, value.token, project)
	windows := mergeAgyWindows(summaryWindows, geminiWindows)
	if len(windows) == 0 {
		// The account and plan stay as fenced partial data; no quota was measured.
		err = cmp.Or(summaryErr, geminiErr, error(NewUsageError(ErrorCodeParseError, agyLabel)))
		usage := AsUsageError(err, agyLabel)
		if usage.Code == ErrorCodeAuthScope {
			usage = NewUsageError(ErrorCodeProviderUnavailable, agyLabel)
		}
		snapshot.Status, snapshot.Error, snapshot.MeasuredAt = usage.Status(), usage, nil
		return snapshot, usage
	}
	for index := range windows {
		if windows[index].UsedPercent != nil && *windows[index].UsedPercent == 0 {
			windows[index].ResetsAt = nil
		}
	}
	snapshot.Windows = windows
	snapshot.Confidence = ConfidencePercentOnly
	return snapshot, nil
}

// optionalAgyLookupContext leaves headroom on the owning collection budget when a valid
// summary already exists, so a slow optional Gemini lookup never prevents summary publication.
func optionalAgyLookupContext(ctx context.Context, hasSummary bool) (context.Context, context.CancelFunc) {
	if !hasSummary {
		return ctx, func() {}
	}
	return withOptionalLookupBudget(ctx)
}

// assist is display/context metadata: a failed lookup leaves plan and project empty while
// the quota endpoints decide status.
func (c *AgyCollector) assist(ctx context.Context, token string) (string, string) {
	var assist struct {
		Project stdjson.RawMessage `json:"cloudaicompanionProject"`
		Current *struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"currentTier"`
		Paid *struct {
			Name string `json:"name"`
		} `json:"paidTier"`
	}
	body := `{"metadata":{"ideType":"ANTIGRAVITY","pluginType":"GEMINI"}}`
	if c.post(ctx, "/v1internal:loadCodeAssist", token, body, &assist) != nil {
		return "", ""
	}
	plan := ""
	if assist.Paid != nil && assist.Paid.Name != "" {
		plan = assist.Paid.Name
	} else if assist.Current != nil {
		plan = cmp.Or(assist.Current.Name, assist.Current.ID)
	}
	project, projectErr := geminiProject(assist.Project)
	if projectErr != nil {
		project = ""
	}
	return plan, strings.TrimSpace(project)
}

type agyAvailableModel struct {
	DisplayName   string `json:"displayName"`
	ModelProvider string `json:"modelProvider"`
	Disabled      bool   `json:"disabled"`
	IsInternal    bool   `json:"isInternal"`
	QuotaInfo     *struct {
		Remaining *float64 `json:"remainingFraction"`
		Reset     string   `json:"resetTime"`
	} `json:"quotaInfo"`
}

type agyAvailableModelsResponse struct {
	Models map[string]agyAvailableModel `json:"models"`
}

func (resp agyAvailableModelsResponse) geminiWindows() ([]Window, error) {
	windows := map[string]Window{}
	sawMalformed := false
	for modelID, model := range resp.Models {
		if model.Disabled || model.IsInternal || !isAgyGeminiModel(modelID, model) {
			continue
		}
		if model.QuotaInfo == nil {
			continue
		}
		fraction, ok := agyRemainingFraction(model.QuotaInfo.Remaining, model.QuotaInfo.Reset)
		if !ok {
			continue
		}
		remaining := *fraction
		if !validCollectorPercent(remaining) || remaining > 1 {
			sawMalformed = true
			continue
		}
		slug := strings.Trim(collectorModelSlug.ReplaceAllString(strings.ToLower(modelID), "-"), "-")
		if slug == "" {
			continue
		}
		percent := math.Round((1-remaining)*10000) / 100
		id := "model:" + slug
		label := cmp.Or(strings.TrimSpace(model.DisplayName), strings.TrimSpace(modelID))
		if previous, exists := windows[id]; !exists || percent > *previous.UsedPercent {
			windows[id] = Window{
				ID:          id,
				Label:       label,
				Kind:        WindowKindModel,
				UsedPercent: &percent,
				ResetsAt:    collectorReset(model.QuotaInfo.Reset),
			}
		}
	}
	if len(windows) == 0 {
		if sawMalformed {
			return nil, NewUsageError(ErrorCodeParseError, agyLabel)
		}
		return nil, nil
	}
	result := make([]Window, 0, len(windows))
	for _, w := range windows {
		result = append(result, w)
	}
	sortAgyWindows(result)
	return result, nil
}

func isAgyGeminiModel(modelID string, model agyAvailableModel) bool {
	if strings.Contains(strings.ToUpper(model.ModelProvider), "GOOGLE") {
		return true
	}
	if strings.Contains(strings.ToLower(modelID), "gemini") {
		return true
	}
	return strings.Contains(strings.ToLower(model.DisplayName), "gemini")
}

// geminiWindows reads Gemini quota windows from Antigravity's Code Assist endpoints.
// fetchAvailableModels supplies per-model quotaInfo (including display names); when it
// returns no Gemini windows and loadCodeAssist provided a project, retrieveUserQuota
// supplies the fallback per-model buckets.
func (c *AgyCollector) geminiWindows(ctx context.Context, token, project string) ([]Window, error) {
	body := "{}"
	if project != "" {
		encoded, err := json.Marshal(struct {
			Project string `json:"project"`
		}{Project: project})
		if err != nil {
			return nil, NewUsageError(ErrorCodeParseError, agyLabel)
		}
		body = string(encoded)
	}
	var available agyAvailableModelsResponse
	modelsErr := c.post(ctx, "/v1internal:fetchAvailableModels", token, body, &available)
	if modelsErr == nil {
		windows, parseErr := available.geminiWindows()
		if len(windows) > 0 {
			return windows, nil
		}
		if parseErr != nil {
			modelsErr = parseErr
		}
	}
	if project == "" {
		return nil, modelsErr
	}
	var quota geminiQuota
	quotaErr := c.post(ctx, "/v1internal:retrieveUserQuota", token, body, &quota)
	if quotaErr != nil {
		return nil, cmp.Or(modelsErr, quotaErr)
	}
	windows, err := quota.windows()
	if err != nil {
		return nil, err
	}
	return windows, nil
}

func mergeAgyWindows(summaryWindows, geminiWindows []Window) []Window {
	if len(summaryWindows) == 0 && len(geminiWindows) == 0 {
		return nil
	}
	merged := make([]Window, 0, len(summaryWindows)+len(geminiWindows))
	seen := make(map[string]struct{}, len(summaryWindows)+len(geminiWindows))
	for _, list := range [][]Window{summaryWindows, geminiWindows} {
		for _, w := range list {
			if _, exists := seen[w.ID]; exists {
				continue
			}
			seen[w.ID] = struct{}{}
			merged = append(merged, w)
		}
	}
	sortAgyWindows(merged)
	return merged
}

type agyQuotaBucket struct {
	ID        string   `json:"bucketId"`
	Name      string   `json:"displayName"`
	Window    string   `json:"window"`
	Remaining *float64 `json:"remainingFraction"`
	Disabled  bool     `json:"disabled"`
	Reset     string   `json:"resetTime"`
}

type agyQuotaSummary struct {
	Buckets []agyQuotaBucket `json:"buckets"`
	Groups  []struct {
		Name    string           `json:"displayName"`
		Buckets []agyQuotaBucket `json:"buckets"`
	} `json:"groups"`
}

// windows maps each enabled bucket to one window; grouped buckets carry their group's name.
func (summary agyQuotaSummary) windows() ([]Window, error) {
	var result []Window
	seen := map[string]struct{}{}
	add := func(group string, bucket agyQuotaBucket) error {
		if bucket.Disabled {
			return nil
		}
		window, err := agyWindow(group, bucket)
		if err != nil {
			return err
		}
		if _, duplicate := seen[window.ID]; duplicate {
			return NewUsageError(ErrorCodeParseError, agyLabel)
		}
		seen[window.ID] = struct{}{}
		result = append(result, window)
		return nil
	}
	for _, bucket := range summary.Buckets {
		if err := add("", bucket); err != nil {
			return nil, err
		}
	}
	for _, group := range summary.Groups {
		for _, bucket := range group.Buckets {
			if err := add(group.Name, bucket); err != nil {
				return nil, err
			}
		}
	}
	if len(result) == 0 {
		return nil, NewUsageError(ErrorCodeParseError, agyLabel)
	}
	sortAgyWindows(result)
	return result, nil
}

func agyWindow(group string, bucket agyQuotaBucket) (Window, error) {
	slug := strings.Trim(collectorModelSlug.ReplaceAllString(strings.ToLower(bucket.ID), "-"), "-")
	if slug == "" {
		return Window{}, NewUsageError(ErrorCodeParseError, agyLabel)
	}
	// Known durations use the shared Session/Daily/Weekly labels; others keep the provider's name.
	window := Window{Kind: WindowKindOther, Label: cmp.Or(bucket.Name, bucket.ID)}
	if seconds, ok := agyWindowSeconds[strings.ToLower(bucket.Window)]; ok {
		window = collectorWindow(seconds)
	}
	window.ID = "bucket:" + slug
	window.ResetsAt = collectorReset(bucket.Reset)
	if group != "" {
		window.Label = group + " · " + window.Label
	}
	remaining, ok := agyRemainingFraction(bucket.Remaining, bucket.Reset)
	if !ok || !validCollectorPercent(*remaining) || *remaining > 1 {
		return Window{}, NewUsageError(ErrorCodeParseError, agyLabel)
	}
	window.UsedPercent = new((1 - *remaining) * 100)
	return window, nil
}

// agyRemainingFraction reads a quota fraction from proto3 JSON, which omits a zero
// remainingFraction: an exhausted quota arrives with only its resetTime. A quota with
// neither field carries no measurement.
func agyRemainingFraction(remaining *float64, reset string) (*float64, bool) {
	if remaining != nil {
		return remaining, true
	}
	if strings.TrimSpace(reset) == "" {
		return nil, false
	}
	return new(0.0), true
}

var agyWindowSeconds = map[string]int64{
	"5h":                     18000,
	string(WindowKindDaily):  86400,
	"1d":                     86400,
	string(WindowKindWeekly): 604800,
	"7d":                     604800,
}
