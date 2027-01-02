package settings

import (
	"slices"
	"strings"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
)

// Use the same changed keys for lifecycle classification and the overlay write.
type optionalSettings struct {
	paths  []string
	values []any
}

func (s *optionalSettings) set[T bool | int | string | time.Duration](path string, current, desired *T) {
	if desired == nil || *current == *desired {
		return
	}
	*current = *desired
	value := any(*desired)
	if d, ok := value.(time.Duration); ok {
		value = d.String()
	}
	s.paths = append(s.paths, path)
	s.values = append(s.values, value)
}

func (s optionalSettings) hasLiveFields() bool {
	return slices.ContainsFunc(s.paths, func(path string) bool {
		return isLiveConfigPath(strings.Split(path, "."))
	})
}

func (s optionalSettings) apply(editor *compozyconfig.OverlayEditor) error {
	for i, path := range s.paths {
		if err := editor.SetValue(strings.Split(path, "."), s.values[i]); err != nil {
			return err
		}
	}
	return nil
}

func (req *SectionUpdateRequest) generalChanges(cfg *compozyconfig.Config) (optionalSettings, error) {
	desired := req.General
	var changes optionalSettings
	session := cfg.Session
	apps := cfg.NativeApps
	fallback := &session.ProviderFallback
	changes.set("session.provider_fallback.on_limit", &fallback.OnLimit, desired.ProviderFallbackOnLimit)
	changes.set("session.provider_fallback.min_wait", &fallback.MinWait, desired.ProviderFallbackMinWait)
	changes.set("native_apps.enabled", &apps.Enabled, desired.NativeAppsEnabled)
	changes.set("native_apps.operator_quiet", &apps.OperatorQuiet, desired.NativeAppsOperatorQuiet)
	changes.set("native_apps.action_timeout", &apps.ActionTimeout, desired.NativeAppsActionTimeout)
	// Older clients echo the complete General config, including read-only desktop fields.
	if !req.CanChangeNativeApps && apps != cfg.NativeApps {
		return optionalSettings{}, ErrNativeAppsForbidden
	}
	if err := session.Validate(); err != nil {
		return optionalSettings{}, validationError(err)
	}
	if err := apps.Validate(); err != nil {
		return optionalSettings{}, validationError(err)
	}
	return changes, nil
}

func (desired *AutomationSettings) precheckChanges(checks compozyconfig.AutomationPrechecks) (optionalSettings, error) {
	var changes optionalSettings
	changes.set("automation.prechecks.enabled", &checks.Enabled, desired.PrechecksEnabled)
	changes.set("automation.prechecks.timeout", &checks.Timeout, desired.PrechecksTimeout)
	changes.set("automation.prechecks.max_concurrent", &checks.MaxConcurrent, desired.PrechecksMaxConcurrent)
	changes.set("automation.prechecks.min_interval", &checks.MinInterval, desired.PrechecksMinInterval)
	changes.set("automation.prechecks.failure_threshold", &checks.FailureThreshold, desired.PrechecksFailureThreshold)
	if err := checks.Validate(); err != nil {
		return optionalSettings{}, validationError(err)
	}
	return changes, nil
}
