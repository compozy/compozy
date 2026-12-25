package config

import (
	"log/slog"
	"slices"
	"strings"
	"sync"

	burnttoml "github.com/BurntSushi/toml"
)

const (
	agentLimitKey             = "limits.max_concurrent_agents"
	providersReloadTimeoutKey = "daemon.reload_timeouts.providers"
	mcpReloadTimeoutKey       = "daemon.reload_timeouts.mcp"
	sessionTimeoutKey         = "session.limits.timeout"
	activeSessionOnlyKey      = "agents.heartbeat.active_session_only"
	transcriptsEnabledKey     = "observability.transcripts.enabled"
	transcriptSegmentBytesKey = "observability.transcripts.segment_bytes"
	transcriptSessionBytesKey = "observability.transcripts.max_bytes_per_session"

	inertKeyRemovalRelease = "v0.10.0"

	inertReloadTimeoutAdvice = "remove the key; CompozyOS sets no time budget for a config reload"
	inertTranscriptAdvice    = "remove the key; CompozyOS always saves the full transcript of a session"
)

// inertConfigKeys names each released key that no runtime code reads, with the advice for its
// user. The loader accepts these keys for one release. A documented key has a runtime reader or an
// entry here. Remove the keys, this table and its helpers in v0.10.0.
var inertConfigKeys = map[string]string{
	providersReloadTimeoutKey: inertReloadTimeoutAdvice,
	mcpReloadTimeoutKey:       inertReloadTimeoutAdvice,
	sessionTimeoutKey:         "use session.supervision.idle_release_after",
	activeSessionOnlyKey:      "remove the key; a wake always needs an active session that accepts it",
	transcriptsEnabledKey:     inertTranscriptAdvice,
	transcriptSegmentBytesKey: inertTranscriptAdvice,
	transcriptSessionBytesKey: inertTranscriptAdvice,
}

// Config reloads are frequent, so each inert key warns once per process.
var warnedInertConfigKeys sync.Map

// applyInertKey keeps the value of an inert key for the readers of the config document. It warns
// only when the value differs from the built-in one, because a settings save can write the latter.
func applyInertKey[T comparable](dst, value *T, builtIn T, key string) {
	if value == nil {
		return
	}
	*dst = *value
	if *value == builtIn {
		return
	}
	if _, warned := warnedInertConfigKeys.LoadOrStore(key, struct{}{}); warned {
		return
	}
	slog.Warn(
		"config.inert_key", "key", key,
		"reason", "deprecated and has no effect", "advice", inertConfigKeys[key], "removed_in", inertKeyRemovalRelease,
	)
}

const (
	// writtenAgentLimit is the value that earlier releases wrote on each save of the general settings.
	writtenAgentLimit   = 20
	writtenDefaultsNote = "# Inactive: a settings save wrote this value and it had no effect: "
)

var reloadTimeoutsTableBytes = []byte("reload_timeouts")

// archiveWrittenGeneralDefaults comments out the values that a general settings save wrote for each
// home, before limits.max_concurrent_agents had an effect. Without it, every such home would get a
// limit that its user did not select. Both reload timeouts identify the save. Their removal lets a
// later explicit limit of the same value apply. Remove this shim in v0.10.0.
func archiveWrittenGeneralDefaults(contents []byte) ([]byte, []string) {
	if !bytesContainsAny(contents, reloadTimeoutsTableBytes) {
		return contents, nil
	}
	document, err := parseOverlayDocument(contents)
	if err != nil {
		return contents, nil
	}
	providers := document.findKeyValue(strings.Split(providersReloadTimeoutKey, "."))
	mcp := document.findKeyValue(strings.Split(mcpReloadTimeoutKey, "."))
	if providers == nil || mcp == nil {
		return contents, nil
	}
	var values struct {
		Limits LimitsConfig `toml:"limits"`
	}
	if _, err := burnttoml.Decode(string(contents), &values); err != nil {
		return contents, nil
	}
	keys := []string{providersReloadTimeoutKey, mcpReloadTimeoutKey}
	offsets := []int{rangeStart(providers.raw), rangeStart(mcp.raw)}
	limit := document.findKeyValue(strings.Split(agentLimitKey, "."))
	if limit != nil && values.Limits.MaxConcurrentAgents == writtenAgentLimit {
		keys = append(keys, agentLimitKey)
		offsets = append(offsets, rangeStart(limit.raw))
	}
	slices.Sort(offsets)
	rendered := contents
	for _, offset := range slices.Backward(offsets) {
		rendered = replaceOffsets(rendered, offset, offset, []byte(writtenDefaultsNote))
	}
	return rendered, keys
}
