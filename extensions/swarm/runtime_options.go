package swarm

import "time"

// runtimeOptions tune the provider's internal work budgets. They are independent
// of the operator's persisted Swarm settings.
type runtimeOptions struct {
	captureRollbackTimeout time.Duration
	retentionBatch         int
	assetDeleteBatch       int
	usageBackfillBatch     int
	historyTimeout         time.Duration
	olderTurnsTimeout      time.Duration
	usageSaveTimeout       time.Duration
	panelUpdateTimeout     time.Duration
	stopWorkers            int
	stopTimeout            time.Duration
	wakeBatch              time.Duration
	frameDebounce          time.Duration
	panelFrameBytes        int
	panelLiveBytes         int
	panelReadBytes         int
	panelHistoryPage       int
	host                   hostPacingOptions
}

func defaultRuntimeOptions() runtimeOptions {
	return runtimeOptions{
		captureRollbackTimeout: 5 * time.Second,
		historyTimeout:         4 * time.Second,
		olderTurnsTimeout:      4 * time.Second,
		usageSaveTimeout:       time.Second,
		panelUpdateTimeout:     time.Second,
		retentionBatch:         16, assetDeleteBatch: 256, usageBackfillBatch: 8,
		stopWorkers: 8, stopTimeout: 25 * time.Second,
		wakeBatch: 30 * time.Second, frameDebounce: 200 * time.Millisecond,
		panelFrameBytes: panelFrameBudget, panelLiveBytes: panelLiveTreeBudget,
		panelReadBytes: panelReadTreeBudget, panelHistoryPage: panelHistoryPageSize,
		host: defaultHostPacing(),
	}
}

func (o runtimeOptions) resolved() runtimeOptions {
	defaults := defaultRuntimeOptions()
	o.captureRollbackTimeout = positiveOption(o.captureRollbackTimeout, defaults.captureRollbackTimeout)
	o.retentionBatch = positiveOption(o.retentionBatch, defaults.retentionBatch)
	o.assetDeleteBatch = positiveOption(o.assetDeleteBatch, defaults.assetDeleteBatch)
	o.usageBackfillBatch = positiveOption(o.usageBackfillBatch, defaults.usageBackfillBatch)
	o.historyTimeout = positiveOption(o.historyTimeout, defaults.historyTimeout)
	o.olderTurnsTimeout = positiveOption(o.olderTurnsTimeout, defaults.olderTurnsTimeout)
	o.usageSaveTimeout = positiveOption(o.usageSaveTimeout, defaults.usageSaveTimeout)
	o.panelUpdateTimeout = positiveOption(o.panelUpdateTimeout, defaults.panelUpdateTimeout)
	o.stopWorkers = positiveOption(o.stopWorkers, defaults.stopWorkers)
	o.stopTimeout = positiveOption(o.stopTimeout, defaults.stopTimeout)
	o.wakeBatch = positiveOption(o.wakeBatch, defaults.wakeBatch)
	o.frameDebounce = positiveOption(o.frameDebounce, defaults.frameDebounce)
	o.panelFrameBytes = min(panelFrameBudget, max(panelFeedBytes+1024,
		positiveOption(o.panelFrameBytes, defaults.panelFrameBytes)))
	o.panelLiveBytes = min(o.panelFrameBytes-panelFeedBytes, positiveOption(o.panelLiveBytes, defaults.panelLiveBytes))
	o.panelReadBytes = min(panelFrameBudget, max(1024, positiveOption(o.panelReadBytes, defaults.panelReadBytes)))
	o.panelHistoryPage = positiveOption(o.panelHistoryPage, defaults.panelHistoryPage)
	o.host = o.host.resolved()
	return o
}

func positiveOption[T ~int | ~int64](value, fallback T) T {
	if value <= 0 {
		return fallback
	}
	return value
}

func (db *swarmStore) limits() runtimeOptions {
	if db == nil || db.options == nil {
		return defaultRuntimeOptions()
	}
	return *db.options
}

func (s *stores) limits() runtimeOptions {
	if s == nil || s.options == nil {
		return defaultRuntimeOptions()
	}
	return *s.options
}
