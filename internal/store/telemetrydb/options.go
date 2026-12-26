package telemetrydb

// OpenOption configures telemetry storage maintenance.
type OpenOption func(*openConfig)

type openConfig struct {
	cleanupBatchSize int64
	upgradeProgress  func(done bool)
}

// WithCleanupBatchSize overrides the 256-row default; nonpositive values are ignored.
func WithCleanupBatchSize(size int64) OpenOption {
	return func(config *openConfig) {
		if size > 0 {
			config.cleanupBatchSize = size
		}
	}
}

// WithUpgradeProgress reports an existing ledger upgrade, including an index rebuild or first vacuum.
func WithUpgradeProgress(report func(done bool)) OpenOption {
	return func(config *openConfig) { config.upgradeProgress = report }
}
