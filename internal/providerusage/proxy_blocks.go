package providerusage

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"strings"
	"time"
)

type proxyBlockOverlay struct {
	applied bool
	unknown bool
	latest  *time.Time
}

func (o *proxyBlockOverlay) add(retryAt *time.Time, now time.Time) {
	o.applied = true
	if retryAt == nil || !retryAt.After(now) {
		o.unknown = true
		o.latest = nil
		return
	}
	if o.unknown {
		return
	}
	if o.latest == nil || retryAt.After(*o.latest) {
		o.latest = clonePointer(retryAt)
	}
}

func applyProxyBlocks(windows []Window, blocks []ProxyAccountBlock, now time.Time) []Window {
	if len(windows) == 0 || len(blocks) == 0 {
		return windows
	}
	overlays := make([]proxyBlockOverlay, len(windows))
	primaryIdx := primaryWindowIndex(windows)
	for _, block := range blocks {
		if !block.Quota {
			continue
		}
		if block.Model == "" {
			if primaryIdx >= 0 {
				overlays[primaryIdx].add(block.RetryAt, now)
			}
			continue
		}
		for i := range windows {
			if windowMatchesModelBlock(windows[i], block.Model) {
				overlays[i].add(block.RetryAt, now)
			}
		}
	}
	for i := range windows {
		if i >= len(overlays) || !overlays[i].applied {
			continue
		}
		ov := overlays[i]
		if windows[i].UsedPercent != nil && *windows[i].UsedPercent >= 100 {
			ov.add(windows[i].ResetsAt, now)
		}
		windows[i].UsedPercent = new(100.0)
		if ov.unknown {
			windows[i].ResetsAt = nil
		} else {
			windows[i].ResetsAt = clonePointer(ov.latest)
		}
	}
	return windows
}

// quotaRefusal is the part of a usage response that says "no" without a number: the provider
// refuses requests of the account, or of one model, also when each window has quota left.
type quotaRefusal struct {
	account bool
	models  map[string]bool
}

// applyQuotaRefusal shows a refusal as a quota block. A window that is already at its limit
// explains the refusal and keeps its reset time. The response gives no return time for the others.
func applyQuotaRefusal(windows []Window, refusal quotaRefusal, now time.Time) []Window {
	var blocks []ProxyAccountBlock
	if refusal.account && !hasExhaustedWindow(windows, func(w Window) bool { return w.Kind != WindowKindModel }) {
		blocks = append(blocks, ProxyAccountBlock{Quota: true})
	}
	for model := range refusal.models {
		if !hasExhaustedWindow(windows, func(w Window) bool { return windowMatchesModelBlock(w, model) }) {
			blocks = append(blocks, ProxyAccountBlock{Model: model, Quota: true})
		}
	}
	return applyProxyBlocks(windows, blocks, now)
}

func hasExhaustedWindow(windows []Window, match func(Window) bool) bool {
	return slices.ContainsFunc(windows, func(w Window) bool {
		return w.UsedPercent != nil && *w.UsedPercent >= 100 && match(w)
	})
}

func windowMatchesModelBlock(w Window, blockModel string) bool {
	slug := modelSlug(blockModel)
	if slug == "" {
		return false
	}
	id := windowModelIdentity(w)
	if id == "" {
		return false
	}
	if id == slug {
		return true
	}
	if isClaudeModelWindow(w) {
		return slugHasSegment(slug, id)
	}
	return false
}

func isClaudeModelWindow(w Window) bool {
	return w.ID == "weekly_opus" || w.ID == "model:sonnet:weekly"
}

func slugHasSegment(slug, segment string) bool {
	for part := range strings.SplitSeq(slug, "-") {
		if part == segment {
			return true
		}
	}
	return false
}

func windowModelIdentity(w Window) string {
	if w.Kind != WindowKindModel {
		return ""
	}
	if rest, ok := strings.CutPrefix(w.ID, "model:"); ok {
		model, _, _ := strings.Cut(rest, ":")
		return modelSlug(model)
	}
	if w.ID == claudeWeeklyOpusWindowID {
		return "opus"
	}
	return modelSlug(w.ID)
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

func exhaustedAvailableAt(windows []Window, now time.Time) *time.Time {
	return exhaustedAvailableAtWithBlocks(windows, nil, now)
}

func exhaustedAvailableAtWithBlocks(
	windows []Window,
	blocks []ProxyAccountBlock,
	now time.Time,
) *time.Time {
	accountWide, hasAccountWide, accountWideUnknown := exhaustedAccountWideReset(windows, now)
	for _, block := range blocks {
		if !block.Quota || block.Model != "" {
			continue
		}
		hasAccountWide = true
		if block.RetryAt == nil || !block.RetryAt.After(now) {
			accountWideUnknown = true
			continue
		}
		if accountWide == nil || block.RetryAt.After(*accountWide) {
			accountWide = clonePointer(block.RetryAt)
		}
	}
	modelReset, allModelsExhausted := exhaustedModelReset(windows, now)
	if !hasAccountWide {
		if allModelsExhausted {
			return modelReset
		}
		return nil
	}
	if accountWideUnknown {
		return nil
	}
	if allModelsExhausted {
		if modelReset == nil {
			return nil
		}
		if modelReset.After(*accountWide) {
			return modelReset
		}
	}
	return accountWide
}

func exhaustedAccountWideReset(windows []Window, now time.Time) (*time.Time, bool, bool) {
	var (
		hasAny  bool
		unknown bool
		latest  *time.Time
	)
	for i := range windows {
		w := windows[i]
		if w.Kind == WindowKindModel || w.UsedPercent == nil || *w.UsedPercent < 100 {
			continue
		}
		hasAny = true
		if w.ResetsAt == nil || !w.ResetsAt.After(now) {
			unknown = true
			continue
		}
		if latest == nil || w.ResetsAt.After(*latest) {
			latest = clonePointer(w.ResetsAt)
		}
	}
	return latest, hasAny, unknown
}

func exhaustedModelReset(windows []Window, now time.Time) (*time.Time, bool) {
	var (
		count    int
		earliest *time.Time
	)
	for i := range windows {
		w := windows[i]
		if w.Kind != WindowKindModel {
			continue
		}
		count++
		if w.UsedPercent == nil || *w.UsedPercent < 100 {
			return nil, false
		}
		if w.ResetsAt != nil && w.ResetsAt.After(now) && (earliest == nil || w.ResetsAt.Before(*earliest)) {
			earliest = clonePointer(w.ResetsAt)
		}
	}
	return earliest, count > 0
}

type proxyReadResult struct {
	snapshot     Snapshot
	refusal      quotaRefusal
	usageErr     *UsageError
	rateLimitErr *UsageError
}

type proxyAgySummaryRead struct {
	hasBody      bool
	windows      []Window
	err          *UsageError
	rateLimitErr *UsageError
}

type proxyAgyModelsRead struct {
	hasBody      bool
	windows      []Window
	decodeErr    error
	fallbackErr  *UsageError
	rateLimitErr *UsageError
}

func (c *ProxyCollector) readAgyAccountUsage(
	ctx context.Context, t Target, account ProxyAccount,
) proxyReadResult {
	summary := c.readProxyAgySummary(ctx, t, account)
	if summary.rateLimitErr != nil {
		return proxyReadResult{usageErr: summary.rateLimitErr, rateLimitErr: summary.rateLimitErr}
	}
	models := c.readProxyAgyModels(ctx, t, account, len(summary.windows) > 0)
	if len(summary.windows) > 0 || len(models.windows) > 0 {
		snap, decodeErr := finalizeProxyAgySnapshot(summary.windows, models.windows, nil, nil)
		if decodeErr == nil {
			return proxyReadResult{snapshot: snap, rateLimitErr: models.rateLimitErr}
		}
	}
	if models.rateLimitErr != nil {
		return proxyReadResult{usageErr: models.rateLimitErr, rateLimitErr: models.rateLimitErr}
	}
	if summary.hasBody || models.hasBody {
		var parseErr *UsageError
		if models.decodeErr != nil {
			parseErr = AsUsageError(models.decodeErr, t.ProviderName)
		}
		return proxyReadResult{
			usageErr: cmp.Or(summary.err, parseErr, NewUsageError(ErrorCodeParseError, t.ProviderName)),
		}
	}
	finalErr := cmp.Or(summary.err, models.fallbackErr, NewUsageError(ErrorCodeProviderUnavailable, t.ProviderName))
	return proxyReadResult{usageErr: finalErr}
}

func (c *ProxyCollector) readProxyAgySummary(
	ctx context.Context, t Target, account ProxyAccount,
) proxyAgySummaryRead {
	var out proxyAgySummaryRead
	resp, err := c.source.ReadUsage(ctx, account)
	switch {
	case err != nil:
		usageErr := AsUsageError(err, t.ProviderName)
		if usageErr.Code == ErrorCodeProviderRateLimited {
			out.rateLimitErr = usageErr
			return out
		}
		out.err = usageErr
	case resp.StatusCode == http.StatusTooManyRequests:
		out.rateLimitErr = classifyProxyStatusCode(resp.StatusCode, resp.RetryAfter, t.ProviderName)
	case resp.StatusCode != http.StatusOK:
		out.err = classifyProxyStatusCode(resp.StatusCode, resp.RetryAfter, t.ProviderName)
	case len(resp.Body) > 0:
		out.hasBody = true
		var decodeErr error
		out.windows, decodeErr = decodeProxyAgySummary(resp.Body)
		if decodeErr != nil {
			out.err = AsUsageError(decodeErr, t.ProviderName)
		}
	}
	return out
}

func (c *ProxyCollector) readProxyAgyModels(
	ctx context.Context, t Target, account ProxyAccount, hasSummary bool,
) proxyAgyModelsRead {
	var out proxyAgyModelsRead
	modelsSrc, ok := c.source.(ProxyAgyModelsSource)
	if !ok {
		return out
	}
	modelsCtx, cancel := optionalAgyLookupContext(ctx, hasSummary)
	modelsResp, modelsCallErr := modelsSrc.ReadAgyModels(modelsCtx, account)
	cancel()
	switch {
	case modelsCallErr == nil && modelsResp.StatusCode == http.StatusOK:
		if len(modelsResp.Body) > 0 {
			out.hasBody = true
			out.windows, out.decodeErr = decodeProxyAgyModels(modelsResp.Body)
		}
	case modelsCallErr != nil:
		out.fallbackErr = AsUsageError(modelsCallErr, t.ProviderName)
		if out.fallbackErr.Code == ErrorCodeProviderRateLimited {
			out.rateLimitErr = out.fallbackErr
		}
	case modelsResp.StatusCode != http.StatusOK:
		out.fallbackErr = classifyProxyStatusCode(modelsResp.StatusCode, modelsResp.RetryAfter, t.ProviderName)
		if modelsResp.StatusCode == http.StatusTooManyRequests {
			out.rateLimitErr = out.fallbackErr
		}
	}
	return out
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
