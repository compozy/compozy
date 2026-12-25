package config

import (
	"encoding/json"

	"fmt"
	"math"

	"strconv"
	"strings"

	hookspkg "github.com/compozy/compozy/internal/hooks"
)

const maxExactConfigFloatInteger = float64(1 << 53)

func coerceConfigBool(value any) (bool, error) {
	switch typed := value.(type) {
	case bool:
		return typed, nil
	case string:
		parsed, err := strconv.ParseBool(strings.TrimSpace(typed))
		if err != nil {
			return false, fmt.Errorf("config: parse bool value %q: %w", typed, err)
		}
		return parsed, nil
	default:
		return false, fmt.Errorf("config: expected bool value, got %T", value)
	}
}

func coerceConfigInt(value any) (int, error) {
	int64Value, err := coerceConfigInt64(value)
	if err != nil {
		return 0, err
	}
	converted := int(int64Value)
	if int64(converted) != int64Value {
		return 0, fmt.Errorf("config: integer value %d overflows int", int64Value)
	}
	return converted, nil
}

func coerceConfigInt64(value any) (int64, error) {
	switch typed := value.(type) {
	case int:
		return int64(typed), nil
	case int8:
		return int64(typed), nil
	case int16:
		return int64(typed), nil
	case int32:
		return int64(typed), nil
	case int64:
		return typed, nil
	case float64:
		if math.Trunc(typed) != typed {
			return 0, fmt.Errorf("config: expected integer value, got %v", typed)
		}
		return int64(typed), nil
	case string:
		parsed, err := strconv.ParseInt(strings.TrimSpace(typed), 10, 64)
		if err != nil {
			return 0, fmt.Errorf("config: parse integer value %q: %w", typed, err)
		}
		return parsed, nil
	default:
		return 0, fmt.Errorf("config: expected integer value, got %T", value)
	}
}

func coerceConfigUint64(value any) (uint64, error) {
	if unsigned, ok := configUnsignedInteger(value); ok {
		return unsigned, nil
	}
	if signed, ok := configSignedInteger(value); ok {
		if signed < 0 {
			return 0, fmt.Errorf("config: unsigned integer value must be non-negative: %d", signed)
		}
		return uint64(signed), nil
	}
	switch typed := value.(type) {
	case float64:
		if math.IsNaN(typed) || math.IsInf(typed, 0) || typed < 0 || math.Trunc(typed) != typed ||
			typed > maxExactConfigFloatInteger {
			return 0, fmt.Errorf("config: expected unsigned integer value, got %v", typed)
		}
		return uint64(typed), nil
	case string:
		parsed, err := strconv.ParseUint(strings.TrimSpace(typed), 10, 64)
		if err != nil {
			return 0, fmt.Errorf("config: parse unsigned integer value %q: %w", typed, err)
		}
		return parsed, nil
	default:
		return 0, fmt.Errorf("config: expected unsigned integer value, got %T", value)
	}
}

func configUnsignedInteger(value any) (uint64, bool) {
	switch typed := value.(type) {
	case uint:
		return uint64(typed), true
	case uint8:
		return uint64(typed), true
	case uint16:
		return uint64(typed), true
	case uint32:
		return uint64(typed), true
	case uint64:
		return typed, true
	default:
		return 0, false
	}
}

func configSignedInteger(value any) (int64, bool) {
	switch typed := value.(type) {
	case int:
		return int64(typed), true
	case int8:
		return int64(typed), true
	case int16:
		return int64(typed), true
	case int32:
		return int64(typed), true
	case int64:
		return typed, true
	default:
		return 0, false
	}
}

func coerceConfigFloat(value any) (float64, error) {
	switch typed := value.(type) {
	case float32:
		return float64(typed), nil
	case float64:
		return typed, nil
	case int:
		return float64(typed), nil
	case int64:
		return float64(typed), nil
	case string:
		parsed, err := strconv.ParseFloat(strings.TrimSpace(typed), 64)
		if err != nil {
			return 0, fmt.Errorf("config: parse float value %q: %w", typed, err)
		}
		return parsed, nil
	default:
		return 0, fmt.Errorf("config: expected float value, got %T", value)
	}
}

func coerceConfigStringSlice(value any) ([]string, error) {
	switch typed := value.(type) {
	case []string:
		return append([]string(nil), typed...), nil
	case []any:
		values := make([]string, 0, len(typed))
		for idx, item := range typed {
			text, ok := item.(string)
			if !ok {
				return nil, fmt.Errorf("config: string array item %d has type %T", idx, item)
			}
			values = append(values, text)
		}
		return values, nil
	case string:
		trimmed := strings.TrimSpace(typed)
		if trimmed == "" {
			return []string{}, nil
		}
		if strings.HasPrefix(trimmed, "[") {
			var values []string
			if err := json.Unmarshal([]byte(trimmed), &values); err != nil {
				return nil, fmt.Errorf("config: parse string array %q: %w", typed, err)
			}
			return values, nil
		}
		parts := strings.Split(trimmed, ",")
		values := make([]string, 0, len(parts))
		for _, part := range parts {
			if item := strings.TrimSpace(part); item != "" {
				values = append(values, item)
			}
		}
		return values, nil
	default:
		return nil, fmt.Errorf("config: expected string array value, got %T", value)
	}
}

// HookMatcherOverlayValues converts a hook matcher to TOML overlay values.
func HookMatcherOverlayValues(matcher hookspkg.HookMatcher) map[string]any {
	values := map[string]any{}
	setOverlayString(values, "agent_name", matcher.AgentName)
	setOverlayString(values, "agent_type", matcher.AgentType)
	setOverlayString(values, "workspace_id", matcher.WorkspaceID)
	setOverlayString(values, "workspace_root", matcher.WorkspaceRoot)
	setOverlayString(values, "session_type", matcher.SessionType)
	setOverlayString(values, "input_class", matcher.InputClass)
	setOverlayString(values, "acp_event_type", matcher.ACPEventType)
	setOverlayString(values, "turn_id", matcher.TurnID)
	setOverlayString(values, "tool_id", matcher.ToolID)
	setOverlayString(values, "tool_name", matcher.ToolName)
	setOverlayString(values, "decision_class", matcher.DecisionClass)
	setOverlayString(values, "message_role", matcher.MessageRole)
	setOverlayString(values, "message_delta_type", matcher.MessageDeltaType)
	if matcher.CompactionMatcher != nil {
		setOverlayString(values, "compaction_trigger", matcher.Trigger)
	}
	if matcher.ToolReadOnly != nil {
		values["tool_read_only"] = *matcher.ToolReadOnly
	}
	if autonomy := autonomyMatcherOverlayValues(matcher.Autonomy); len(autonomy) > 0 {
		values["autonomy"] = autonomy
	}
	return values
}

func autonomyMatcherOverlayValues(matcher *hookspkg.AutonomyMatcher) map[string]any {
	values := map[string]any{}
	if matcher == nil {
		return values
	}
	setOverlayString(values, "task_id", matcher.TaskID)
	setOverlayString(values, "run_id", matcher.RunID)
	setOverlayString(values, "loop_run_id", matcher.LoopRunID)
	setOverlayString(values, "loop_name", matcher.LoopName)
	setOverlayString(values, "node_id", matcher.NodeID)
	setOverlayString(values, "workflow_id", matcher.WorkflowID)
	setOverlayString(values, "coordinator_session_id", matcher.CoordinatorSessionID)
	setOverlayString(values, "parent_session_id", matcher.ParentSessionID)
	setOverlayString(values, "root_session_id", matcher.RootSessionID)
	setOverlayString(values, "child_session_id", matcher.ChildSessionID)
	setOverlayString(values, "spawn_role", matcher.SpawnRole)
	setOverlayString(values, "release_reason", matcher.ReleaseReason)
	return values
}

func setOverlayString(values map[string]any, key string, value string) {
	if trimmed := strings.TrimSpace(value); trimmed != "" {
		values[key] = trimmed
	}
}
