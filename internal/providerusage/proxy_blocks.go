package providerusage

import (
	"cmp"
	"context"
	"net/http"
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
		slug := modelSlug(block.Model)
		if slug == "" {
			continue
		}
		for i := range windows {
			if windowModelIdentity(windows[i]) == slug {
				overlays[i].add(block.RetryAt, now)
			}
		}
	}
	for i, ov := range overlays {
		if !ov.applied {
			continue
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

func windowModelIdentity(w Window) string {
	if w.Kind != WindowKindModel {
		return ""
	}
	if rest, ok := strings.CutPrefix(w.ID, "model:"); ok {
		model, _, _ := strings.Cut(rest, ":")
		return modelSlug(model)
	}
	if w.ID == "weekly_opus" {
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
	accountWide, hasAccountWide, accountWideUnknown := exhaustedAccountWideReset(windows, now)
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

func (c *ProxyCollector) readAgyAccountUsage(
	ctx context.Context, t Target, account ProxyAccount,
) (Snapshot, *UsageError, bool) {
	var (
		summaryBody []byte
		summaryErr  *UsageError
	)
	resp, err := c.source.ReadUsage(ctx, account)
	switch {
	case err != nil:
		usageErr := AsUsageError(err, t.ProviderName)
		if usageErr.Code == ErrorCodeProviderRateLimited {
			return Snapshot{}, usageErr, true
		}
		summaryErr = usageErr
	case resp.StatusCode == http.StatusTooManyRequests:
		return Snapshot{}, classifyProxyStatusCode(resp.StatusCode, t.ProviderName), true
	case resp.StatusCode != http.StatusOK:
		summaryErr = classifyProxyStatusCode(resp.StatusCode, t.ProviderName)
	default:
		summaryBody = resp.Body
	}

	var (
		modelsBody        []byte
		fallbackErr       *UsageError
		modelsRateLimited bool
	)
	if modelsSrc, ok := c.source.(ProxyAgyModelsSource); ok {
		modelsCtx, cancel := optionalAgyLookupContext(ctx, len(summaryBody) > 0)
		modelsResp, modelsErr := modelsSrc.ReadAgyModels(modelsCtx, account)
		cancel()
		switch {
		case modelsErr == nil && modelsResp.StatusCode == http.StatusOK:
			modelsBody = modelsResp.Body
		case modelsErr != nil:
			fallbackErr = AsUsageError(modelsErr, t.ProviderName)
			modelsRateLimited = len(summaryBody) == 0 && fallbackErr.Code == ErrorCodeProviderRateLimited
		case modelsResp.StatusCode != http.StatusOK:
			fallbackErr = classifyProxyStatusCode(modelsResp.StatusCode, t.ProviderName)
			modelsRateLimited = len(summaryBody) == 0 && modelsResp.StatusCode == http.StatusTooManyRequests
		}
	}

	if len(summaryBody) > 0 || len(modelsBody) > 0 {
		snap, decodeErr := decodeProxyAgyUsage(summaryBody, modelsBody)
		if decodeErr == nil {
			return snap, nil, false
		}
		return Snapshot{}, cmp.Or(summaryErr, AsUsageError(decodeErr, t.ProviderName)), false
	}
	if modelsRateLimited && summaryErr == nil {
		return Snapshot{}, fallbackErr, true
	}
	finalErr := cmp.Or(summaryErr, fallbackErr, NewUsageError(ErrorCodeProviderUnavailable, t.ProviderName))
	return Snapshot{}, finalErr, finalErr.Code == ErrorCodeProviderRateLimited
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
