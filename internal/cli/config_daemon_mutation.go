package cli

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/spf13/cobra"
)

const configStringSliceExpected = "cli: config set %q expects a string slice payload, got %T"

func maybeApplyConfigSetViaDaemon(
	cmd *cobra.Command,
	deps commandDeps,
	target compozyconfig.WriteTarget,
	workspaceRef string,
	path []string,
	value any,
	redacted bool,
) (*configSetRecord, error) {
	if !supportsDaemonManagedConfigSet(path, target) {
		return nil, nil
	}

	client, running, err := daemonClientIfRunning(cmd.Context(), deps)
	if err != nil {
		return nil, wrapCLIError("cli: inspect daemon reachability for config set", err)
	}
	if !running {
		return nil, nil
	}

	cmd.SetContext(withClientAgentShell(cmd.Context(), deps))
	var result SettingsMutationRecord
	switch {
	case isSkillSourceMutation(path):
		result, err = applyDaemonSkillSourceValue(cmd, deps, client, target, workspaceRef, path, value)
		if _, notLoaded := errors.AsType[*configNotLoadedError](err); notLoaded {
			// The same local write as below can correct a rejected skill source.
			deps.warnConfigNotLoaded(err)
			return nil, nil
		}
	case path[0] == compozyconfig.ProviderUsageConfigKey:
		result, err = applyDaemonProviderUsageValue(cmd, deps, client, path, value)
	case isProviderAdaptersMutation(path):
		result, err = applyDaemonProviderAdaptersValue(cmd.Context(), client, path, value)
	default:
		cfg, loadErr := deps.loadConfig()
		if loadErr != nil {
			// The daemon also needs a valid configuration. A local write can correct the rejected value.
			deps.warnConfigNotLoaded(loadErr)
			return nil, nil
		}
		result, err = applyDaemonManagedConfigValue(cmd.Context(), client, &cfg, path, value)
	}
	if err != nil {
		return nil, wrapCLIError("cli: apply %q via daemon settings surface", err, strings.Join(path, "."))
	}

	outputValue := value
	if redacted {
		outputValue = compozyconfig.RedactedValue()
	}
	return &configSetRecord{
		Path:             strings.Join(path, "."),
		Value:            outputValue,
		Scope:            string(target.Scope()),
		Target:           target.Path(),
		Redacted:         redacted,
		Lifecycle:        string(result.Lifecycle),
		ApplyRecordID:    result.ApplyRecordID,
		Applied:          result.Applied,
		ActiveGeneration: result.ActiveGeneration,
		ActiveConfigHash: result.ActiveConfigHash,
		NextAction:       string(result.NextAction),
		RestartRequired:  result.RestartRequired,
		RestartScope:     result.RestartScope,
	}, nil
}

func isSkillSourceMutation(path []string) bool {
	return len(path) == 2 && path[0] == configSkillsKey &&
		(path[1] == skillSourcesField || path[1] == skillCustomSourcesField)
}

func applyDaemonSkillSourceValue(
	cmd *cobra.Command,
	deps commandDeps,
	client DaemonClient,
	target compozyconfig.WriteTarget,
	workspaceRef string,
	path []string,
	value any,
) (SettingsMutationRecord, error) {
	values, ok := value.([]string)
	if !ok {
		return SettingsMutationRecord{}, cliErrorf(configStringSliceExpected,
			strings.Join(path, "."), value,
		)
	}
	if target.Scope() == compozyconfig.WriteScopeWorkspace || target.Scope() == compozyconfig.WriteScopeProfile {
		query := settingsSkillsScopeQuery{Scope: contract.SettingsScopeWorkspace}
		if target.Scope() == compozyconfig.WriteScopeProfile {
			profileName, err := resolveConfigWriteProfile(cmd, deps)
			if err != nil {
				return SettingsMutationRecord{}, err
			}
			query = settingsSkillsScopeQuery{Scope: contract.SettingsScopeProfile, Profile: profileName}
		} else {
			resolution, err := resolveCommandWorkspace(
				cmd.Context(), cmd, deps, client, workspaceResolutionRequest{FlagRef: workspaceRef},
			)
			if err != nil {
				return SettingsMutationRecord{}, err
			}
			query.WorkspaceID = resolution.ID
		}
		override := contract.SettingsSkillsOverridePayload{}
		optional := contract.OptionalStringList{Present: true, Value: append([]string{}, values...)}
		if path[1] == skillSourcesField {
			override.Sources = optional
		} else {
			override.CustomSources = optional
		}
		return updateSettingsSkillsAtScope(
			cmd.Context(),
			client,
			query,
			UpdateSettingsSkillsRequest{Override: &override},
		)
	}

	scope := contract.SettingsScopeUser
	scopeRaw := string(compozyconfig.WriteScopeUser)
	query := settingsSkillsScopeQuery{Scope: scope}
	cfg, err := loadConfigForDisplayScope(cmd, deps, scopeRaw, workspaceRef)
	if err != nil {
		return SettingsMutationRecord{}, wrapCLIError("cli: load current skill source config", err)
	}
	if path[1] == skillSourcesField {
		cfg.Skills.Sources = append([]string{}, values...)
	} else {
		cfg.Skills.CustomSources = append([]string{}, values...)
	}
	if err := cfg.Skills.ValidateForScope(target.Scope()); err != nil {
		return SettingsMutationRecord{}, err
	}
	request := UpdateSettingsSkillsRequest{Config: settingsSkillsPayloadFromConfig(cfg.Skills)}
	if target.Scope() == compozyconfig.WriteScopeUser {
		return client.UpdateSettingsSkills(cmd.Context(), request)
	}
	return updateSettingsSkillsAtScope(cmd.Context(), client, query, request)
}

func updateSettingsSkillsAtScope(
	ctx context.Context,
	client DaemonClient,
	query settingsSkillsScopeQuery,
	request UpdateSettingsSkillsRequest,
) (SettingsMutationRecord, error) {
	scoped, ok := client.(scopedSettingsSkillsClient)
	if !ok {
		return SettingsMutationRecord{}, cliErrorf("cli: daemon client does not support scoped skills settings")
	}
	return scoped.UpdateSettingsSkillsAtScope(ctx, query, request)
}

func maybeUnsetWorkspaceSkillSourceViaDaemon(
	cmd *cobra.Command,
	deps commandDeps,
	target compozyconfig.WriteTarget,
	workspaceRef string,
	path []string,
) (*configUnsetRecord, error) {
	if (target.Scope() != compozyconfig.WriteScopeWorkspace &&
		target.Scope() != compozyconfig.WriteScopeProfile) || !isSkillSourceMutation(path) {
		return nil, nil
	}
	client, running, err := daemonClientIfRunning(cmd.Context(), deps)
	if err != nil {
		return nil, wrapCLIError("cli: inspect daemon reachability for config unset", err)
	}
	if !running {
		return nil, nil
	}
	query := settingsSkillsScopeQuery{Scope: contract.SettingsScopeWorkspace}
	if target.Scope() == compozyconfig.WriteScopeProfile {
		profileName, resolveErr := resolveConfigWriteProfile(cmd, deps)
		if resolveErr != nil {
			return nil, resolveErr
		}
		query = settingsSkillsScopeQuery{Scope: contract.SettingsScopeProfile, Profile: profileName}
	} else {
		resolution, resolveErr := resolveCommandWorkspace(
			cmd.Context(), cmd, deps, client, workspaceResolutionRequest{FlagRef: workspaceRef},
		)
		if resolveErr != nil {
			return nil, resolveErr
		}
		query.WorkspaceID = resolution.ID
	}
	override := contract.SettingsSkillsOverridePayload{}
	optional := contract.OptionalStringList{Present: true, Null: true}
	if path[1] == skillSourcesField {
		override.Sources = optional
	} else {
		override.CustomSources = optional
	}
	result, err := updateSettingsSkillsAtScope(
		cmd.Context(),
		client,
		query,
		UpdateSettingsSkillsRequest{Override: &override},
	)
	if err != nil {
		return nil, wrapCLIError("cli: unset %q via daemon settings surface", err, strings.Join(path, "."))
	}
	return &configUnsetRecord{
		Path:             strings.Join(path, "."),
		Scope:            string(target.Scope()),
		Target:           target.Path(),
		Deleted:          true,
		Lifecycle:        string(result.Lifecycle),
		ApplyRecordID:    result.ApplyRecordID,
		Applied:          result.Applied,
		ActiveGeneration: result.ActiveGeneration,
		ActiveConfigHash: result.ActiveConfigHash,
		NextAction: string(
			result.NextAction,
		),
		RestartRequired: result.RestartRequired,
		RestartScope:    result.RestartScope,
	}, nil
}

func applyDaemonManagedConfigValue(
	ctx context.Context,
	client DaemonClient,
	cfg *compozyconfig.Config,
	path []string,
	value any,
) (SettingsMutationRecord, error) {
	switch path[0] {
	case configSkillsKey:
		values, ok := value.([]string)
		if !ok {
			return SettingsMutationRecord{}, cliErrorf(configStringSliceExpected,
				strings.Join(path, "."),
				value,
			)
		}
		switch path[1] {
		case skillSourcesField:
			cfg.Skills.Sources = append([]string(nil), values...)
		case "custom_sources":
			cfg.Skills.CustomSources = append([]string(nil), values...)
		case agentDisabledSkillsKey:
			cfg.Skills.DisabledSkills = append([]string(nil), values...)
		default:
			return SettingsMutationRecord{}, cliErrorf("cli: config set %q is not daemon-managed",
				strings.Join(path, "."),
			)
		}
		if err := cfg.Skills.ValidateForScope(compozyconfig.WriteScopeUser); err != nil {
			return SettingsMutationRecord{}, err
		}
		return client.UpdateSettingsSkills(ctx, UpdateSettingsSkillsRequest{
			Config: settingsSkillsPayloadFromConfig(cfg.Skills),
		})
	case configAttentionKey:
		if applyErr := applyAttentionConfigValue(&cfg.Attention, path, value); applyErr != nil {
			return SettingsMutationRecord{}, applyErr
		}
		return client.UpdateSettingsAttention(ctx, UpdateSettingsAttentionRequest{
			Config: settingsAttentionPayloadFromConfig(cfg.Attention),
		})
	case configShellKey:
		if applyErr := applyShellConfigValue(&cfg.Shell, path, value); applyErr != nil {
			return SettingsMutationRecord{}, applyErr
		}
		return client.UpdateSettingsShell(ctx, UpdateSettingsShellRequest{
			Config: settingsShellUpdatePayload(cfg.Shell, path),
		})
	default:
		return SettingsMutationRecord{}, cliErrorf("cli: config set %q is not daemon-managed",
			strings.Join(path, "."),
		)
	}
}

func maybeReloadConfigAfterLocalWrite(
	ctx context.Context,
	deps commandDeps,
	target compozyconfig.WriteTarget,
	record configSetRecord,
) (*configSetRecord, error) {
	if target.Scope() != compozyconfig.WriteScopeUser {
		return nil, nil
	}
	client, running, err := daemonClientIfRunning(ctx, deps)
	if err != nil {
		return nil, wrapCLIError("cli: inspect daemon reachability for config reload", err)
	}
	if !running {
		return nil, nil
	}
	// A local write must not activate unrelated operator-only edits.
	if agentIdentityEnvironmentPresent(deps) {
		if record.Applied {
			record.Applied = false
			record.NextAction = "Ask the operator to run compozy config reload."
		}
		return &record, nil
	}
	result, err := client.ReloadSettings(ctx)
	if err != nil {
		return nil, wrapCLIError("cli: reload config via daemon settings surface", err)
	}
	// The reload also applies other live edits. They do not make a key active that waits for a restart.
	keyWaitsForRestart := record.RestartRequired && result.RestartRequired
	// Another key waits for the restart, and this live key already has its value.
	otherKeyWaits := !record.RestartRequired && result.RestartRequired && !result.Applied
	keepRecord := keyWaitsForRestart || otherKeyWaits
	if !keepRecord {
		record.Lifecycle = string(result.Lifecycle)
	}
	record.ApplyRecordID = result.ApplyRecordID
	record.ActiveGeneration = result.ActiveGeneration
	record.ActiveConfigHash = result.ActiveConfigHash
	if record.Status != configStatusOverridden && !otherKeyWaits {
		record.Applied = result.Applied && !keyWaitsForRestart
		record.NextAction = string(result.NextAction)
	}
	record.RestartRequired = result.RestartRequired
	record.RestartScope = result.RestartScope
	record.Warnings = append([]string(nil), result.Warnings...)
	return &record, nil
}

func supportsDaemonManagedConfigSet(path []string, target compozyconfig.WriteTarget) bool {
	if len(path) == 2 && path[0] == configSkillsKey {
		switch path[1] {
		case skillSourcesField, skillCustomSourcesField:
			return true
		case agentDisabledSkillsKey:
			return target.Scope() == compozyconfig.WriteScopeUser
		}
	}
	if target.Scope() != compozyconfig.WriteScopeUser {
		return false
	}
	return len(path) >= 2 &&
		(path[0] == configAttentionKey || path[0] == configShellKey ||
			path[0] == compozyconfig.ProviderUsageConfigKey || isProviderAdaptersMutation(path))
}

func settingsSkillsPayloadFromConfig(cfg compozyconfig.SkillsConfig) contract.SettingsSkillsConfigPayload {
	return contract.SettingsSkillsConfigPayload{
		Enabled:                 cfg.Enabled,
		Sources:                 append([]string(nil), cfg.Sources...),
		CustomSources:           append([]string(nil), cfg.CustomSources...),
		DisabledSkills:          append([]string(nil), cfg.DisabledSkills...),
		PollInterval:            cfg.PollInterval.String(),
		AllowedMarketplaceHooks: append([]string(nil), cfg.AllowedMarketplaceHooks...),
	}
}

func configUnsetMutationPath(raw string) ([]string, error) {
	segments, err := parseDottedConfigPath(raw)
	if err != nil {
		return nil, err
	}
	if compozyconfig.IsRetiredConfigPath(segments) {
		return segments, nil
	}
	path, _, _, err := configMutationPath(raw)
	return path, err
}

func configMutationPath(raw string) ([]string, configSetValueKind, bool, error) {
	segments, err := parseDottedConfigPath(raw)
	if err != nil {
		return nil, configSetString, false, err
	}
	if len(segments) > 3 && segments[0] == configWindowManagerKey &&
		(segments[1] == configWindowManagerShortcutsKey ||
			segments[1] == configWindowManagerGlobalShortcutsKey) {
		segments = []string{segments[0], segments[1], strings.Join(segments[2:], ".")}
	}
	if len(segments) > 4 && segments[0] == "marketplace" && segments[1] == "plugin_sources" &&
		segments[len(segments)-1] == configEnabledKey {
		segments = []string{segments[0], segments[1], strings.Join(segments[2:len(segments)-1], "."), configEnabledKey}
	}
	segments = compozyconfig.CanonicalToolConfigPath(segments)
	kind, redacted, err := classifyConfigMutationPath(segments)
	if err != nil {
		return nil, configSetString, false, err
	}
	return segments, kind, redacted, nil
}

func parseDottedConfigPath(raw string) ([]string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, cliErrorf("cli: config path is required")
	}
	if strings.ContainsAny(trimmed, "[]") {
		return nil, cliErrorf("cli: config set does not support array paths: %q", trimmed)
	}
	for part := range strings.SplitSeq(trimmed, ".") {
		if strings.TrimSpace(part) == "" {
			return nil, cliErrorf("cli: config path %q contains an empty segment", trimmed)
		}
	}
	path, err := compozyconfig.ParseDottedConfigPath(trimmed)
	if err != nil {
		const removed = "removed config key %q: use %q"
		var key, replacement string
		if _, scanErr := fmt.Sscanf(err.Error(), removed, &key, &replacement); scanErr == nil &&
			fmt.Sprintf(removed, key, replacement) == err.Error() {
			return nil, cliErrorf(removed, key, replacement)
		}
	}
	return path, err
}
