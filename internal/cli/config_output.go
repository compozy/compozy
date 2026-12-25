package cli

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
)

func configShowBundle(record configShowRecord, entries []configEntry) outputBundle {
	return outputBundle{
		jsonValue: record,
		human: func() (string, error) {
			return renderConfigEntries("Config", entries), nil
		},
		toon: func() (string, error) {
			return renderConfigEntriesToon(configConfigKey, entries), nil
		},
	}
}

func configListBundle(record configListRecord) outputBundle {
	return outputBundle{
		jsonValue: record,
		human: func() (string, error) {
			return renderConfigEntries("Config", record.Entries), nil
		},
		toon: func() (string, error) {
			return renderConfigEntriesToon(configConfigKey, record.Entries), nil
		},
	}
}

func configValueBundle(record configValueRecord) outputBundle {
	return outputBundle{
		jsonValue: record,
		human: func() (string, error) {
			return fmt.Sprintf("%s: %s", record.Path, formatConfigValue(record.Value)), nil
		},
		toon: func() (string, error) {
			return renderToonObject("config_value", []string{configPathKey, hooksValueKey, configRedactedKey}, []string{
				record.Path,
				formatConfigValue(record.Value),
				strconv.FormatBool(record.Redacted),
			}), nil
		},
	}
}

// configWarningsKey names the additive config set warnings column.
const configWarningsKey = "warnings"

func configSetBundle(record configSetRecord) outputBundle {
	return outputBundle{
		jsonValue: record,
		human: func() (string, error) {
			rows := []keyValue{
				{Label: configPathValue, Value: stringOrDash(record.Path)},
				{Label: configValueValue, Value: configSetHumanValue(record)},
				{Label: configScopeValue, Value: stringOrDash(humanLabel(record.Scope))},
				{Label: configTargetValue, Value: stringOrDash(record.Target)},
				{Label: configRedactedValue, Value: humanBool(record.Redacted)},
				{Label: cliLifecycleValue, Value: stringOrDash(configApplyText(record.Lifecycle))},
				{Label: cliAppliedValue, Value: humanBool(record.Applied)},
				{Label: cliNextActionValue, Value: stringOrDash(configActionText(record.NextAction))},
				{Label: "Apply Record", Value: stringOrDash(record.ApplyRecordID)},
				{Label: cliActiveGenerationValue, Value: strconv.FormatInt(record.ActiveGeneration, 10)},
				{Label: "Restart Required", Value: humanBool(record.RestartRequired)},
				{Label: "Restart Scope", Value: stringOrDash(configApplyText(record.RestartScope))},
				{Label: configStatusValue, Value: stringOrDash(configApplyText(record.Status))},
				{Label: "Winning Layer", Value: stringOrDash(humanLabel(record.WinningLayer))},
			}
			if len(record.Warnings) > 0 {
				rows = append(rows, keyValue{Label: "Warnings", Value: configWarningsText(record.Warnings)})
			}
			return renderHumanSection("Config", rows), nil
		},
		toon: func() (string, error) {
			return renderToonObject("config_set", []string{
				configPathKey,
				hooksValueKey,
				configScopeKey,
				configTargetKey,
				configRedactedKey,
				cliLifecycleKey,
				cliAppliedKey,
				cliNextActionKey,
				cliApplyRecordIDKey,
				cliActiveGenerationKey,
				"restart_required",
				"restart_scope",
				configStatusKey,
				"winning_layer",
				configWarningsKey,
			}, []string{
				record.Path,
				formatConfigValue(record.Value),
				record.Scope,
				record.Target,
				strconv.FormatBool(record.Redacted),
				record.Lifecycle,
				strconv.FormatBool(record.Applied),
				record.NextAction,
				record.ApplyRecordID,
				strconv.FormatInt(record.ActiveGeneration, 10),
				strconv.FormatBool(record.RestartRequired),
				record.RestartScope,
				record.Status,
				record.WinningLayer,
				strings.Join(record.Warnings, "; "),
			}), nil
		},
	}
}

// The edit and reload commands use the value column to report an operation.
func configSetHumanValue(record configSetRecord) string {
	value := formatConfigValue(record.Value)
	if record.Path == "" && value == "edited" ||
		record.Target == configDaemonKey && record.Path == "config.toml" && value == configReloadCommandName {
		return configApplyText(value)
	}
	return value
}

func configApplyText(value string) string {
	return humanState("settings_apply.", value)
}

func configActionText(value string) string {
	if layer, ok := strings.CutPrefix(value, "saved but not applied — "); ok && usePortuguese() {
		if name, found := strings.CutSuffix(layer, " wins"); found {
			return fmt.Sprintf(humanLabel("saved but not applied — %s wins"), humanLabel(name))
		}
	}
	return configApplyText(value)
}

func configWarningsText(warnings []string) string {
	if !usePortuguese() {
		return strings.Join(warnings, "; ")
	}
	localized := make([]string, 0, len(warnings))
	for _, warning := range warnings {
		if cause, ok := strings.CutPrefix(warning, "configuration changes were not applied live: "); ok {
			const message = "configuration changes were not applied live: %s"
			warning = fmt.Sprintf(humanLabel(message), cause)
		} else if warning == compozyconfig.ShellScopeDeprecationWarning {
			warning = humanLabel(warning)
		}
		localized = append(localized, warning)
	}
	return strings.Join(localized, "; ")
}

func configUnsetBundle(record configUnsetRecord) outputBundle {
	return outputBundle{
		jsonValue: record,
		human: func() (string, error) {
			rows := []keyValue{
				{Label: configPathValue, Value: stringOrDash(record.Path)},
				{Label: configScopeValue, Value: stringOrDash(humanLabel(record.Scope))},
				{Label: configTargetValue, Value: stringOrDash(record.Target)},
				{Label: "Deleted", Value: humanBool(record.Deleted)},
				{Label: cliLifecycleValue, Value: stringOrDash(configApplyText(record.Lifecycle))},
				{Label: cliAppliedValue, Value: humanBool(record.Applied)},
				{Label: cliNextActionValue, Value: stringOrDash(configActionText(record.NextAction))},
				{Label: "Restart Required", Value: humanBool(record.RestartRequired)},
				{Label: "Restart Scope", Value: stringOrDash(configApplyText(record.RestartScope))},
			}
			return renderHumanSection("Config", rows), nil
		},
		toon: func() (string, error) {
			return renderToonObject("config_unset", []string{
				configPathKey,
				configScopeKey,
				configTargetKey,
				cliDeletedKey,
				cliLifecycleKey,
				cliAppliedKey,
				cliNextActionKey,
				"restart_required",
				"restart_scope",
			}, []string{
				record.Path,
				record.Scope,
				record.Target,
				strconv.FormatBool(record.Deleted),
				record.Lifecycle,
				strconv.FormatBool(record.Applied),
				record.NextAction,
				strconv.FormatBool(record.RestartRequired),
				record.RestartScope,
			}), nil
		},
	}
}

func configApplyHistoryBundle(record SettingsApplyHistoryRecord) outputBundle {
	return outputBundle{
		jsonValue: record,
		human: func() (string, error) {
			rows := make([][]string, 0, len(record.Entries))
			for _, entry := range record.Entries {
				rows = append(rows, []string{
					entry.ID,
					configApplyText(string(entry.Status)),
					configApplyText(string(entry.Lifecycle)),
					strconv.FormatInt(entry.Generation, 10),
					entry.Actor,
					configActionText(string(entry.NextAction)),
					humanTimestamp(entry.UpdatedAt),
				})
			}
			return renderHumanTable("Config Apply History", []string{
				"ID",
				configStatusValue,
				cliLifecycleValue,
				cliGenerationValue,
				"Actor",
				cliNextActionValue,
				"Updated",
			}, rows), nil
		},
		toon: func() (string, error) {
			data, err := json.Marshal(record)
			if err != nil {
				return "", fmt.Errorf("cli: marshal config apply-history toon payload: %w", err)
			}
			return renderToonObject("config_apply_history", []string{"entries"}, []string{string(data)}), nil
		},
	}
}

func configPathBundle(record configPathRecord) outputBundle {
	return outputBundle{
		jsonValue: record,
		human: func() (string, error) {
			rows := []keyValue{
				{Label: "Home", Value: stringOrDash(record.HomeDir)},
				{Label: "User Config", Value: stringOrDash(record.GlobalConfig)},
				{Label: "User MCP JSON", Value: stringOrDash(record.GlobalMCPJSON)},
				{Label: configScopeValue, Value: stringOrDash(humanLabel(record.Scope))},
				{Label: "Selected Config Target", Value: stringOrDash(record.SelectedConfigTarget)},
				{Label: configManagedValue, Value: humanBool(record.Managed)},
				{Label: configManagerValue, Value: stringOrDash(record.Manager)},
			}
			if record.WorkspaceRoot != "" {
				rows = append(rows,
					keyValue{Label: configWorkspaceValue, Value: record.WorkspaceRoot},
					keyValue{Label: "Workspace Config", Value: record.WorkspaceConfig},
					keyValue{Label: "Workspace MCP JSON", Value: record.WorkspaceMCPJSON},
				)
			}
			return renderHumanSection("Config Paths", rows), nil
		},
		toon: func() (string, error) {
			return renderToonObject(
				"config_paths",
				[]string{
					"home_dir",
					"global_config",
					"global_mcp_json",
					configScopeKey,
					configWorkspaceRootKey,
					"selected_config_target",
					configManagedKey,
					configManagerKey,
				},
				[]string{
					record.HomeDir,
					record.GlobalConfig,
					record.GlobalMCPJSON,
					record.Scope,
					record.WorkspaceRoot,
					record.SelectedConfigTarget,
					strconv.FormatBool(record.Managed),
					record.Manager,
				},
			), nil
		},
	}
}

func configValidateBundle(record configValidateRecord) outputBundle {
	return outputBundle{
		jsonValue: record,
		human: func() (string, error) {
			rows := []keyValue{
				{Label: configStatusValue, Value: stringOrDash(configApplyText(record.Status))},
				{Label: configScopeValue, Value: stringOrDash(humanLabel(record.Scope))},
				{Label: configWorkspaceValue, Value: stringOrDash(record.WorkspaceRoot)},
				{Label: "Config File", Value: stringOrDash(record.ConfigFile)},
				{Label: configRedactedValue, Value: humanBool(record.Redacted)},
			}
			if record.DotEnv != nil {
				rows = append(rows,
					keyValue{Label: ".env Path", Value: stringOrDash(record.DotEnv.Path)},
					keyValue{Label: ".env Status", Value: stringOrDash(humanState("dot_env.", record.DotEnv.Status))},
					keyValue{Label: ".env Repaired", Value: humanBool(record.DotEnv.Repaired)},
				)
				if len(record.DotEnv.Diagnostics) > 0 {
					rows = append(rows, keyValue{
						Label: ".env Diagnostics",
						Value: strings.Join(dotEnvDiagnosticSummaries(record.DotEnv.Diagnostics), "; "),
					})
				}
			}
			return renderHumanSection("Config Validation", rows), nil
		},
		toon: func() (string, error) {
			fields := []string{
				configStatusKey,
				configScopeKey,
				configWorkspaceRootKey,
				"config_file",
				configRedactedKey,
			}
			values := []string{
				record.Status,
				record.Scope,
				record.WorkspaceRoot,
				record.ConfigFile,
				strconv.FormatBool(record.Redacted),
			}
			if record.DotEnv != nil {
				fields = append(fields, "dot_env_status", "dot_env_repaired")
				values = append(values, record.DotEnv.Status, strconv.FormatBool(record.DotEnv.Repaired))
			}
			if len(record.Warnings) > 0 {
				fields = append(fields, configWarningsKey)
				values = append(values, strings.Join(record.Warnings, "; "))
			}
			return renderToonObject("config_validation", fields, values), nil
		},
	}
}

func dotEnvDiagnosticSummaries(diagnostics []compozyconfig.DotEnvDiagnostic) []string {
	summaries := make([]string, 0, len(diagnostics))
	for _, diagnostic := range diagnostics {
		location := ""
		if diagnostic.Line > 0 {
			location = fmt.Sprintf(humanLabel("line %d"), diagnostic.Line)
		}
		if diagnostic.Key != "" {
			if location != "" {
				location += " "
			}
			location += diagnostic.Key
		}
		if location == "" {
			location = humanLabel(cliFileKey)
		}
		summaries = append(summaries, location+": "+humanLabel(diagnostic.Message))
	}
	return summaries
}

func renderConfigEntries(title string, entries []configEntry) string {
	return renderHumanTable(
		title,
		[]string{configPathValue, configValueValue, configRedactedValue},
		configEntryRows(entries),
	)
}

func configEntryRows(entries []configEntry) [][]string {
	rows := make([][]string, 0, len(entries))
	for _, entry := range entries {
		rows = append(rows, []string{
			entry.Path,
			formatConfigValue(entry.Value),
			humanBool(entry.Redacted),
		})
	}
	return rows
}

func renderConfigEntriesToon(name string, entries []configEntry) string {
	rows := make([][]string, 0, len(entries))
	for _, entry := range entries {
		rows = append(rows, []string{entry.Path, formatConfigValue(entry.Value), strconv.FormatBool(entry.Redacted)})
	}
	return renderToonArray(name, []string{configPathKey, hooksValueKey, configRedactedKey}, rows)
}

func formatConfigValue(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	case bool:
		return strconv.FormatBool(typed)
	case int:
		return strconv.Itoa(typed)
	case int64:
		return strconv.FormatInt(typed, 10)
	case uint64:
		return strconv.FormatUint(typed, 10)
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	default:
		payload, err := json.Marshal(typed)
		if err != nil {
			return fmt.Sprint(typed)
		}
		return compactJSON(payload)
	}
}
