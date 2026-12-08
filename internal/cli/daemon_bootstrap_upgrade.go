package cli

import (
	"errors"
	"path/filepath"
	"strings"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
)

const (
	bootstrapPhaseUpgrade bootstrapPhase = "upgrade"

	bootstrapProbeUpgradeFailed    bootstrapProbeClass = "database-upgrade-failed"
	bootstrapProbeUpgradeDiskSpace bootstrapProbeClass = "database-upgrade-disk-space"
	bootstrapProbeDatabaseInUse    bootstrapProbeClass = "database-in-use"

	bootstrapUpgradeMessage = "Upgrading CompozyOS data."
)

// probeBootstrapUpgradePending is overridden in tests to simulate pending copy-then-swap upgrades.
var probeBootstrapUpgradePending = globaldb.UpgradeGatePending

// bootstrapUpgradeError carries typed copy-then-swap upgrade failure details for Desktop S11.
type bootstrapUpgradeError struct {
	Code          string `json:"code"`
	RequiredBytes int64  `json:"required_bytes,omitzero"`
	Path          string `json:"path,omitempty"`
	Step          string `json:"step,omitempty"`
}

type bootstrapUpgradeFailure struct {
	bootstrapUpgradeError
	cause error
}

func (e *bootstrapUpgradeFailure) Error() string {
	if e.cause != nil {
		return e.cause.Error()
	}
	return "cli: CompozyOS database upgrade failed: " + e.Code
}

func (e *bootstrapUpgradeFailure) Unwrap() error { return e.cause }

func bootstrapUpgradeStatusPath(homePaths compozyconfig.HomePaths) string {
	if path := strings.TrimSpace(homePaths.UpgradeStatusFile); path != "" {
		return path
	}
	if dir := strings.TrimSpace(homePaths.UpgradeDir); dir != "" {
		return filepath.Join(dir, "status.json")
	}
	if home := strings.TrimSpace(homePaths.HomeDir); home != "" {
		return filepath.Join(home, "upgrade", "status.json")
	}
	return ""
}

func readBootstrapUpgradeFailure(homePaths compozyconfig.HomePaths, cause error) *bootstrapUpgradeFailure {
	if existing, ok := errors.AsType[*bootstrapUpgradeFailure](cause); ok {
		return existing
	}
	status, found, err := globaldb.ReadUpgradeStatus(bootstrapUpgradeStatusPath(homePaths))
	if err != nil || !found || status.State != globaldb.UpgradeStatusStateFailed {
		return nil
	}
	code := strings.TrimSpace(status.Code)
	if code == "" {
		return nil
	}
	return &bootstrapUpgradeFailure{
		bootstrapUpgradeError: bootstrapUpgradeError{
			Code:          code,
			RequiredBytes: status.RequiredBytes,
			Path:          strings.TrimSpace(status.Path),
			Step:          strings.TrimSpace(status.Step),
		},
		cause: cause,
	}
}

func bootstrapUpgradeProbeClass(code string) bootstrapProbeClass {
	switch code {
	case store.SQLiteUpgradeDiskSpace:
		return bootstrapProbeUpgradeDiskSpace
	case store.SQLiteUpgradeInUse:
		return bootstrapProbeDatabaseInUse
	default:
		return bootstrapProbeUpgradeFailed
	}
}

func (e *bootstrapExecution) upgradePending() bool {
	if strings.TrimSpace(e.homePaths.DatabaseFile) == "" {
		return false
	}
	pending, _, err := probeBootstrapUpgradePending(e.cmd.Context(), e.homePaths.DatabaseFile)
	return err == nil && pending
}

func (e *bootstrapExecution) emitProactiveUpgrade(resolution bootstrapResolution) error {
	if !e.upgradePending() {
		return nil
	}
	return writeBootstrapEvent(e.cmd, bootstrapEvent{
		Type:       bootstrapEventType,
		Phase:      bootstrapPhaseUpgrade,
		Status:     bootstrapStatusStarted,
		Resolution: resolution,
		Message:    bootstrapUpgradeMessage,
	})
}

func (e *bootstrapExecution) isActiveUpgrade(ownerPID int) bool {
	status, found, err := globaldb.ReadUpgradeStatus(bootstrapUpgradeStatusPath(e.homePaths))
	if err == nil && found {
		switch status.State {
		case globaldb.UpgradeStatusStateRunning:
			if status.PID > 0 {
				return e.deps.processAlive(status.PID)
			}
			if ownerPID > 0 {
				return e.deps.processAlive(ownerPID)
			}
			return true
		case globaldb.UpgradeStatusStateFailed:
			return false
		}
	}
	if ownerPID > 0 && e.deps.processAlive(ownerPID) && e.upgradePending() {
		return true
	}
	return false
}

func (e *bootstrapExecution) retryStartEvent(
	resolution bootstrapResolution,
	attempt int,
	delay time.Duration,
	startErr error,
) bootstrapEvent {
	if upgradeErr := readBootstrapUpgradeFailure(e.homePaths, startErr); upgradeErr != nil &&
		upgradeErr.Code == store.SQLiteUpgradeInUse {
		return bootstrapEvent{
			Type:           bootstrapEventType,
			Phase:          bootstrapPhaseStart,
			Status:         bootstrapStatusRetrying,
			Resolution:     resolution,
			Attempt:        attempt,
			BackoffMS:      delay.Milliseconds(),
			Classification: bootstrapProbeDatabaseInUse,
			Upgrade:        &bootstrapUpgradeError{Code: store.SQLiteUpgradeInUse},
			Message:        "Another CompozyOS process is using your data; retrying with bounded backoff.",
		}
	}
	return bootstrapEvent{
		Type:           bootstrapEventType,
		Phase:          bootstrapPhaseStart,
		Status:         bootstrapStatusRetrying,
		Resolution:     resolution,
		Attempt:        attempt,
		BackoffMS:      delay.Milliseconds(),
		Classification: bootstrapProbeListeningUnhealthy,
		Message:        "The runtime did not become ready; retrying with bounded backoff.",
	}
}

func (e *bootstrapExecution) exhaustedStartFailure(
	runtimePath string,
	lastErr error,
) (bootstrapProbeClass, error) {
	enriched := enrichBootstrapStartFailure(e.homePaths, runtimePath, bootstrapMaximumAttempts, lastErr)
	if upgradeErr := readBootstrapUpgradeFailure(e.homePaths, enriched); upgradeErr != nil {
		return bootstrapUpgradeProbeClass(upgradeErr.Code), upgradeErr
	}
	return bootstrapProbeListeningUnhealthy, enriched
}
