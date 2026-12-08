package globaldb

import (
	"strings"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
)

// OpenOption configures optional GlobalDB composition dependencies.
type OpenOption func(*openConfig)

type openConfig struct {
	healthFlushInterval      time.Duration
	readStatementCacheLimit  int
	openSessionEventMetadata store.SessionEventMetadataOpener
	operatorHomeDir          string
	migrationProgress        MigrationProgressFunc
	now                      func() time.Time
	allowCopyUpgrade         bool
	upgradeHomePaths         compozyconfig.HomePaths
	upgradeTargetVersion     int64
	upgradeBusyTimeout       time.Duration
	upgradeHooks             *UpgradeGateHooks
}

// WithSessionEventMetadataOpener supplies the per-session replay reader used by watch-events.
func WithSessionEventMetadataOpener(opener store.SessionEventMetadataOpener) OpenOption {
	return func(config *openConfig) {
		config.openSessionEventMetadata = opener
	}
}

// WithOperatorHomeDir supplies the canonical operator home to workspace-removal migrations.
func WithOperatorHomeDir(operatorHomeDir string) OpenOption {
	return func(config *openConfig) {
		config.operatorHomeDir = strings.TrimSpace(operatorHomeDir)
	}
}

// WithMigrationProgress observes data-volume-dependent migrations while the database opens.
func WithMigrationProgress(report MigrationProgressFunc) OpenOption {
	return func(config *openConfig) {
		config.migrationProgress = report
	}
}

// WithHealthFlushInterval controls health write-behind latency; nonpositive values use the default.
func WithHealthFlushInterval(interval time.Duration) OpenOption {
	return func(config *openConfig) {
		if interval > 0 {
			config.healthFlushInterval = interval
		}
	}
}

// WithReadStatementCacheLimit bounds the dynamic read shapes kept prepared; zero disables reuse.
func WithReadStatementCacheLimit(limit int) OpenOption {
	return func(config *openConfig) {
		if limit >= 0 {
			config.readStatementCacheLimit = limit
		}
	}
}

// WithClock replaces the wall clock repositories stamp records with. Fixture writers such as
// the demo seed use it to place records on a reproducible timeline; the daemon keeps the default.
func WithClock(now func() time.Time) OpenOption {
	return func(config *openConfig) {
		config.now = now
	}
}

// WithDaemonUpgradeAuthority authorizes the daemon opener to execute the copy-then-swap SQLite
// upgrade gate using homePaths for upgrade staging, backups, and status reporting.
func WithDaemonUpgradeAuthority(homePaths compozyconfig.HomePaths) OpenOption {
	return func(config *openConfig) {
		config.allowCopyUpgrade = true
		config.upgradeHomePaths = homePaths
	}
}

func withUpgradeTargetVersion(version int64) OpenOption {
	return func(config *openConfig) {
		config.upgradeTargetVersion = version
	}
}

func withUpgradeHooks(hooks UpgradeGateHooks) OpenOption {
	return func(config *openConfig) {
		config.upgradeHooks = &hooks
	}
}

func withUpgradeBusyTimeout(timeout time.Duration) OpenOption {
	return func(config *openConfig) {
		config.upgradeBusyTimeout = timeout
	}
}

func (c openConfig) effectiveUpgradeTargetVersion() int64 {
	if c.upgradeTargetVersion > 0 {
		return c.upgradeTargetVersion
	}
	return loopSubstrateMigrationVersion
}

func (c openConfig) effectiveUpgradeBusyTimeout() time.Duration {
	if c.upgradeBusyTimeout > 0 {
		return c.upgradeBusyTimeout
	}
	return defaultUpgradeSourceBusyTimeout
}

func (c openConfig) effectiveUpgradeHooks() UpgradeGateHooks {
	if c.upgradeHooks != nil {
		return *c.upgradeHooks
	}
	return defaultUpgradeGateHooks()
}

func newOpenConfig(options []OpenOption) openConfig {
	config := openConfig{
		healthFlushInterval:     500 * time.Millisecond,
		readStatementCacheLimit: defaultReadStatementCacheLimit,
	}
	for _, option := range options {
		if option != nil {
			option(&config)
		}
	}
	return config
}
