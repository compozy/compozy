package redact

import (
	"strings"
	"sync"
	"sync/atomic"
)

// Options configures one independent redaction engine.
type Options struct {
	// Disabled turns off additive provider-prefix and entropy heuristics. Exact
	// claim, assignment, reference, and registered-secret protection remains active.
	Disabled bool
}

// Engine applies exact protections and optional conservative heuristics.
type Engine struct {
	heuristicsEnabled bool
}

var (
	processEngine        atomic.Pointer[Engine]
	processSnapshot      sync.Once
	defaultProcessEngine = &Engine{heuristicsEnabled: true}
)

// New constructs an independent redaction engine.
func New(opts Options) *Engine {
	return &Engine{heuristicsEnabled: !opts.Disabled}
}

// ProcessEngine returns the process-wide redaction engine without allocating.
func ProcessEngine() *Engine {
	return processRedactor()
}

// RedactString removes secret material from free text.
func (e *Engine) RedactString(value string) string {
	return e.redactStringWithSnapshot(value, dynamicSecrets.snapshot.Load())
}

func (e *Engine) redactStringWithSnapshot(value string, snapshot *SecretSnapshot) string {
	if value == "" {
		return ""
	}
	redacted := exactRedactStringWithSnapshot(value, snapshot)
	return e.applyAdditiveHeuristics(redacted)
}

func (e *Engine) redactStringWithSecrets(value string, secrets []string) string {
	if value == "" {
		return ""
	}
	redacted := exactRedactStringWithSecrets(value, secrets)
	return e.applyAdditiveHeuristics(redacted)
}

func (e *Engine) applyAdditiveHeuristics(redacted string) string {
	if e == nil || !e.heuristicsEnabled {
		return redacted
	}
	return redactEntropyCandidates(redactProviderCredentials(redacted))
}

func redactProviderCredentials(redacted string) string {
	return replaceProviderCredentials(redacted, nil)
}

func replaceProviderCredentials(redacted string, replaceToken func(string) string) string {
	if strings.Contains(redacted, privateKeyBlockEnd) {
		redacted = privateKeyBlockPattern.ReplaceAllString(redacted, Marker)
	}
	if len(redacted) >= minProviderTokenLength {
		if mask := providerTokenCandidateMask(redacted); mask != 0 {
			for i := range heuristicProviderTokenPatterns {
				pattern := &heuristicProviderTokenPatterns[i]
				if (mask&pattern.kind) == 0 || len(redacted) < pattern.minLen {
					continue
				}
				if !pattern.hasPrefix(redacted) {
					continue
				}
				if replaceToken == nil {
					redacted = pattern.expression.ReplaceAllString(redacted, Marker)
				} else {
					redacted = pattern.expression.ReplaceAllStringFunc(redacted, replaceToken)
				}
			}
		}
	}
	return redacted
}

// SnapshotEnabled freezes the process-wide additive heuristic setting. Later
// calls cannot change it; configuration changes therefore require a restart.
func SnapshotEnabled(enabled bool) {
	processSnapshot.Do(func() {
		processEngine.Store(New(Options{Disabled: !enabled}))
	})
}

// Enabled reports the process-snapshotted additive heuristic setting.
func Enabled() bool {
	return processRedactor().heuristicsEnabled
}

func processRedactor() *Engine {
	if engine := processEngine.Load(); engine != nil {
		return engine
	}
	return defaultProcessEngine
}
