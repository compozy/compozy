package tools

import (
	"log/slog"
	"slices"
	"strings"
	"sync"

	"github.com/compozy/compozy/internal/retired"
)

// RetiredMemoryToolIDs are tombstones and must never be reused.
var RetiredMemoryToolIDs = []ToolID{
	"compozy__memory_admin_history",
	"compozy__memory_daily_list",
	"compozy__memory_decisions_list",
	"compozy__memory_decisions_revert",
	"compozy__memory_decisions_show",
	"compozy__memory_dream_list",
	"compozy__memory_dream_retry",
	"compozy__memory_dream_show",
	"compozy__memory_dream_status",
	"compozy__memory_dream_trigger",
	"compozy__memory_extractor_drain",
	"compozy__memory_extractor_failures",
	"compozy__memory_extractor_retry",
	"compozy__memory_extractor_status",
	"compozy__memory_health",
	"compozy__memory_list",
	"compozy__memory_note",
	"compozy__memory_promote",
	"compozy__memory_propose",
	"compozy__memory_provider_disable",
	"compozy__memory_provider_enable",
	"compozy__memory_provider_get",
	"compozy__memory_provider_list",
	"compozy__memory_provider_select",
	"compozy__memory_recall_trace",
	"compozy__memory_reindex",
	"compozy__memory_reload",
	"compozy__memory_reset",
	"compozy__memory_scope_show",
	"compozy__memory_search",
	"compozy__memory_session_ledger",
	"compozy__memory_session_replay",
	"compozy__memory_sessions_prune",
	"compozy__memory_sessions_repair",
	"compozy__memory_show",
}

// RetiredMemoryToolsetIDs are tombstones and must never be reused.
var RetiredMemoryToolsetIDs = []ToolsetID{"compozy__memory", "compozy__memory_admin"}

// ToolPolicy retains authored references until boundary validation resolves them.
type ToolPolicy struct {
	Tools     []string
	Toolsets  []string
	DenyTools []string
}

// IsRetiredToolID reports whether id is a permanently recognized retired tool tombstone.
func IsRetiredToolID(id ToolID) bool {
	return isRetiredPolicyTool(id)
}

// IsRetiredToolsetID reports whether id is a permanently recognized retired toolset tombstone.
func IsRetiredToolsetID(id ToolsetID) bool {
	return isRetiredPolicyToolset(id)
}

// DropRetiredToolReferences ignores only explicitly retired references without mutating the input.
func DropRetiredToolReferences(policy ToolPolicy) (filtered ToolPolicy, dropped []string) {
	filter := func(values []string, toolsets bool) []string {
		if values == nil {
			return nil
		}
		result := make([]string, 0, len(values))
		for _, raw := range values {
			id := strings.TrimSpace(raw)
			removed := isRetiredPolicyTool(ToolID(id))
			if toolsets {
				removed = isRetiredPolicyToolset(ToolsetID(id))
			}
			if removed {
				if !slices.Contains(dropped, id) {
					dropped = append(dropped, id)
				}
				continue
			}
			result = append(result, raw)
		}
		return result
	}
	filtered.Toolsets = filter(policy.Toolsets, true)
	filtered.Tools = filter(policy.Tools, false)
	filtered.DenyTools = filter(policy.DenyTools, false)
	return filtered, dropped
}

var retiredToolPolicyWarnings sync.Map

// WarnRetiredToolReferences reports retired tool/toolset references once per owner per process.
func WarnRetiredToolReferences(owner string, dropped []string) {
	if len(dropped) == 0 {
		return
	}
	key := strings.TrimSpace(owner)
	if _, loaded := retiredToolPolicyWarnings.LoadOrStore(key, struct{}{}); loaded {
		return
	}
	slog.Warn(
		"retired.reference_ignored",
		"owner", key,
		"surface", string(retired.Tool),
		"ids", dropped,
	)
}

// dropRetiredPolicyInputs strips retired tools/toolsets that are not present in the live
// universe or toolset catalog, preserving Agent.Enforced so retired-only policies never widen.
func dropRetiredPolicyInputs(
	inputs PolicyInputs,
	toolsets ToolsetCatalog,
	normalizedUniverse []ToolID,
) (PolicyInputs, []string) {
	var dropped []string
	recordDropped := func(id string) {
		if id != "" && !slices.Contains(dropped, id) {
			dropped = append(dropped, id)
		}
	}
	shouldDropTool := func(id ToolID) bool {
		if !isRetiredPolicyTool(id) {
			return false
		}
		// Auto-activating Phase-1 seam: keep live Task tools until Phase 4 removes them from the universe.
		return !slices.Contains(normalizedUniverse, id)
	}
	shouldDropToolset := func(id ToolsetID) bool {
		if !isRetiredPolicyToolset(id) {
			return false
		}
		// Auto-activating Phase-1 seam: keep live Task toolsets until Phase 4 removes them from the catalog.
		_, live := toolsets.Get(id)
		return !live
	}
	filterPatterns := func(values []ToolPattern) []ToolPattern {
		var out []ToolPattern
		for i, pattern := range values {
			id, exact := pattern.exactID()
			if exact && shouldDropTool(id) {
				recordDropped(string(id))
				if out == nil {
					out = make([]ToolPattern, 0, len(values)-1)
					out = append(out, values[:i]...)
				}
				continue
			}
			if out != nil {
				out = append(out, pattern)
			}
		}
		if out == nil {
			return values
		}
		return out
	}
	filterToolsets := func(values []ToolsetID) []ToolsetID {
		var out []ToolsetID
		for i, id := range values {
			if shouldDropToolset(id) {
				recordDropped(string(id))
				if out == nil {
					out = make([]ToolsetID, 0, len(values)-1)
					out = append(out, values[:i]...)
				}
				continue
			}
			if out != nil {
				out = append(out, id)
			}
		}
		if out == nil {
			return values
		}
		return out
	}
	filterToolIDs := func(values []ToolID) []ToolID {
		var out []ToolID
		for i, id := range values {
			if shouldDropTool(id) {
				recordDropped(string(id))
				if out == nil {
					out = make([]ToolID, 0, len(values)-1)
					out = append(out, values[:i]...)
				}
				continue
			}
			if out != nil {
				out = append(out, id)
			}
		}
		if out == nil {
			return values
		}
		return out
	}
	inputs.AllowTools = filterPatterns(inputs.AllowTools)
	inputs.DenyTools = filterPatterns(inputs.DenyTools)
	inputs.AllowToolsets = filterToolsets(inputs.AllowToolsets)
	inputs.Agent.Enforced = inputs.Agent.Enforced || len(inputs.Agent.Tools) > 0 || len(inputs.Agent.Toolsets) > 0
	inputs.Agent.Tools = filterPatterns(inputs.Agent.Tools)
	inputs.Agent.DenyTools = filterPatterns(inputs.Agent.DenyTools)
	inputs.Agent.Toolsets = filterToolsets(inputs.Agent.Toolsets)
	inputs.Session.Tools = filterToolIDs(inputs.Session.Tools)
	return inputs, dropped
}

func isRetiredPolicyTool(id ToolID) bool {
	_, removed := retired.Lookup(retired.Tool, string(id))
	return removed
}

func isRetiredPolicyToolset(id ToolsetID) bool {
	_, removed := retired.Lookup(retired.Toolset, string(id))
	return removed
}
