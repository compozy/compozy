package settings

import (
	"reflect"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
)

func diffRolesSettings(current *compozyconfig.RolesConfig, desired *compozyconfig.RolesConfig) []string {
	return diffRoleSettings(compozyconfig.RoleAutoTitle, current.AutoTitle, desired.AutoTitle)
}

func diffRoleSettings(
	role compozyconfig.RoleName,
	current compozyconfig.RoleConfig,
	desired compozyconfig.RoleConfig,
) []string {
	prefix := "roles." + string(role) + "."
	changed := make([]string, 0, 6)
	if current.Enabled != desired.Enabled {
		changed = append(changed, prefix+"enabled")
	}
	if current.Agent != desired.Agent {
		changed = append(changed, prefix+"agent")
	}
	if current.Provider != desired.Provider {
		changed = append(changed, prefix+"provider")
	}
	if current.Model != desired.Model {
		changed = append(changed, prefix+"model")
	}
	if current.ReasoningEffort != desired.ReasoningEffort {
		changed = append(changed, prefix+"reasoning_effort")
	}
	if current.Speed != desired.Speed {
		changed = append(changed, prefix+"speed")
	}
	if !roleACPOptionsEqual(current.ACPOptions, desired.ACPOptions) {
		changed = append(changed, prefix+"acp_options")
	}
	if !roleFallbacksEqual(current.FallbackChain, desired.FallbackChain) {
		changed = append(changed, prefix+"fallback_chain")
	}
	return changed
}

func applyRolesSettings(editor *compozyconfig.OverlayEditor, roles *compozyconfig.RolesConfig) error {
	return editor.SetTable([]string{"roles", string(compozyconfig.RoleAutoTitle)}, roleTable(roles.AutoTitle))
}

func roleTable(role compozyconfig.RoleConfig) map[string]any {
	return map[string]any{
		sectionsEnabledKey:         role.Enabled,
		string(ScopeAgent):         role.Agent,
		sectionsProviderKey:        role.Provider,
		sectionsModelKey:           role.Model,
		sectionsReasoningEffortKey: role.ReasoningEffort,
		sectionsSpeedKey:           string(role.Speed),
		sectionsACPOptionsKey:      roleACPOptionTables(role.ACPOptions),
		sectionsFallbackChainKey:   roleFallbackTables(role.FallbackChain),
	}
}

func roleFallbackTables(fallbacks []compozyconfig.RoleFallback) []map[string]any {
	tables := make([]map[string]any, 0, len(fallbacks))
	for _, fallback := range fallbacks {
		table := map[string]any{
			sectionsProviderKey:        fallback.Provider,
			sectionsModelKey:           fallback.Model,
			sectionsReasoningEffortKey: fallback.ReasoningEffort,
			sectionsSpeedKey:           string(fallback.Speed),
			sectionsACPOptionsKey:      roleACPOptionTables(fallback.ACPOptions),
		}
		// An empty command inherits, so it is omitted rather than persisted as "".
		if command := strings.TrimSpace(fallback.Command); command != "" {
			table["command"] = command
		}
		if fallback.SessionEnv != nil {
			table["session_env"] = sessionEnvSettingsMap(fallback.SessionEnv)
		}
		tables = append(tables, table)
	}
	return tables
}

func roleACPOptionTables(options []compozyconfig.ACPOptionSelection) []map[string]any {
	tables := make([]map[string]any, 0, len(options))
	for _, option := range options {
		table := map[string]any{"id": option.ID}
		if option.ValueID != "" {
			table["value_id"] = option.ValueID
		}
		if option.BoolValue != nil {
			table["bool_value"] = *option.BoolValue
		}
		tables = append(tables, table)
	}
	return tables
}

func roleACPOptionsEqual(left, right []compozyconfig.ACPOptionSelection) bool {
	return nilEmptyRoleSliceEqual(left, right)
}

func roleFallbacksEqual(left, right []compozyconfig.RoleFallback) bool {
	return nilEmptyRoleSliceEqual(left, right)
}

func nilEmptyRoleSliceEqual[T any](left, right []T) bool {
	if len(left) == 0 && len(right) == 0 {
		return true
	}
	return reflect.DeepEqual(left, right)
}
