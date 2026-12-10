package config

import (
	"bytes"
	"fmt"
	"log/slog"
	"strings"
	"sync"

	"github.com/BurntSushi/toml"
	"github.com/compozy/compozy/internal/retired"
	"github.com/goccy/go-yaml"
)

var warnedRetiredAgentHooks sync.Map

// Restored by #1618: v0.6.1 removed the compaction matcher shim while v0.6.0 homes still carried
// those values. Task/Coordinator hook recognition is permanent under ADR-005 and never rewrites
// AGENT.md files.
//
// ignoreRetiredAgentHookMatchers drops retired compaction matcher keys from persisted AGENT.md
// hooks in memory, warns once for retired Task/Coordinator hook events or matchers, and never
// rewrites the file.
func ignoreRetiredAgentHookMatchers(data []byte) ([]byte, error) {
	var document map[string]any
	yamlFormat := yaml.Unmarshal(data, &document) == nil
	if !yamlFormat {
		if _, err := toml.Decode(string(data), &document); err != nil {
			return data, nil
		}
	}
	var entries []map[string]any
	switch hooks := document["hooks"].(type) {
	case []any:
		for _, hook := range hooks {
			if entry, ok := hook.(map[string]any); ok {
				entries = append(entries, entry)
			}
		}
	case []map[string]any:
		entries = hooks
	}
	var dropped []string
	var retiredRefs []string
	for index, entry := range entries {
		if event, ok := entry["event"].(string); ok && retired.IsRetired(retired.HookEvent, event) {
			retiredRefs = append(retiredRefs, fmt.Sprintf("hooks[%d].event=%s", index, strings.TrimSpace(event)))
		}
		matcher, ok := entry["matcher"].(map[string]any)
		if !ok {
			continue
		}
		for _, key := range []string{"compaction_reason", "compaction_strategy"} {
			if _, exists := matcher[key]; exists {
				delete(matcher, key)
				dropped = append(dropped, fmt.Sprintf("hooks[%d].matcher.%s", index, key))
			}
		}
		for _, key := range []string{"task_id", "run_id", "workflow_id", "coordinator_session_id", "autonomy"} {
			if _, exists := matcher[key]; exists && retired.IsRetired(retired.HookMatcher, key) {
				retiredRefs = append(retiredRefs, fmt.Sprintf("hooks[%d].matcher.%s", index, key))
			}
		}
	}
	warnRetiredAgentHookRefs(document["name"], retiredRefs)
	if len(dropped) == 0 {
		return data, nil
	}
	var sanitized []byte
	if yamlFormat {
		var err error
		sanitized, err = yaml.Marshal(document)
		if err != nil {
			return nil, fmt.Errorf("encode agent frontmatter: %w", err)
		}
	} else {
		var buffer bytes.Buffer
		if err := toml.NewEncoder(&buffer).Encode(document); err != nil {
			return nil, fmt.Errorf("encode agent frontmatter: %w", err)
		}
		sanitized = buffer.Bytes()
	}
	slog.Warn("agent.retired_entries_ignored", "agent", document["name"], "entries", dropped)
	return sanitized, nil
}

func warnRetiredAgentHookRefs(agentName any, refs []string) {
	if len(refs) == 0 {
		return
	}
	owner := fmt.Sprintf("agent:%v", agentName)
	key := owner + "\x00" + strings.Join(refs, ",")
	if _, loaded := warnedRetiredAgentHooks.LoadOrStore(key, struct{}{}); loaded {
		return
	}
	slog.Warn(
		"retired.reference_ignored",
		"owner", owner,
		"surface", string(retired.HookEvent),
		"entries", refs,
	)
}
