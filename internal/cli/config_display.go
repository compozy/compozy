package cli

import (
	"cmp"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/windowmanager"
	"github.com/spf13/cobra"
)

func loadConfigForDisplay(
	cmd *cobra.Command,
	deps commandDeps,
	workspaceRoot string,
) (compozyconfig.Config, string, error) {
	workspace, resolved, err := resolveContextualConfigWorkspaceRoot(cmd, deps, workspaceRoot)
	if err != nil {
		return compozyconfig.Config{}, "", err
	}
	homeWorkspace := workspace
	if !resolved {
		homeWorkspace, err = currentWorkingDirectory(deps)
		if err != nil {
			return compozyconfig.Config{}, "", err
		}
	}
	homePaths, err := deps.resolveHomeForWorkspace(homeWorkspace)
	if err != nil {
		return compozyconfig.Config{}, "", err
	}
	loadOptions, err := configDisplayCommandLoadOptions(cmd, deps, homePaths, workspace, resolved)
	if err != nil {
		return compozyconfig.Config{}, "", err
	}
	cfg, err := compozyconfig.LoadForHome(homePaths, loadOptions...)
	if err != nil {
		return compozyconfig.Config{}, "", configLoadError(err)
	}
	return cfg, workspace, nil
}

func loadConfigForDisplayScope(
	cmd *cobra.Command,
	deps commandDeps,
	scopeRaw string,
	workspaceRoot string,
) (compozyconfig.Config, error) {
	if strings.TrimSpace(scopeRaw) == "" {
		cfg, _, err := loadConfigForDisplay(cmd, deps, workspaceRoot)
		return cfg, err
	}
	scope, err := parseWriteScope(scopeRaw)
	if err != nil {
		return compozyconfig.Config{}, err
	}
	if scope == compozyconfig.WriteScopeWorkspace {
		workspace, resolveErr := resolveConfigWorkspaceRoot(cmd, deps, workspaceRoot)
		if resolveErr != nil {
			return compozyconfig.Config{}, resolveErr
		}
		cfg, _, loadErr := loadConfigForDisplay(cmd, deps, workspace)
		return cfg, loadErr
	}

	homeWorkspace, err := currentWorkingDirectory(deps)
	if err != nil {
		return compozyconfig.Config{}, err
	}
	if strings.TrimSpace(workspaceRoot) != "" {
		homeWorkspace, err = resolveConfigWorkspaceRoot(cmd, deps, workspaceRoot)
		if err != nil {
			return compozyconfig.Config{}, err
		}
	}
	homePaths, err := deps.resolveHomeForWorkspace(homeWorkspace)
	if err != nil {
		return compozyconfig.Config{}, err
	}
	options := make([]compozyconfig.LoadOption, 0, 1)
	if scope == compozyconfig.WriteScopeProfile {
		profileName, profileErr := resolveConfigWriteProfile(cmd, deps)
		if profileErr != nil {
			return compozyconfig.Config{}, profileErr
		}
		if profileName == "" || profileName == configDefaultKey {
			return compozyconfig.Config{}, cliErrorf(
				"cli: the default profile reads user config; select a non-default profile or use --scope user",
			)
		}
		options = append(options, compozyconfig.WithProfile(profileName))
	}
	options = append(options, deps.windowManagerWarning)
	cfg, err := compozyconfig.LoadForHome(homePaths, options...)
	if err != nil {
		return compozyconfig.Config{}, configLoadError(err)
	}
	return cfg, nil
}

func configDisplayCommandLoadOptions(
	cmd *cobra.Command,
	deps commandDeps,
	homePaths compozyconfig.HomePaths,
	workspace string,
	resolved bool,
) ([]compozyconfig.LoadOption, error) {
	loadOptions, err := configDisplayLoadOptions(homePaths, workspace, resolved, deps.getenv)
	if err != nil {
		return nil, err
	}
	profileName, err := resolveConfigDisplayProfile(cmd, deps)
	if err != nil {
		return nil, err
	}
	if profileName != "" {
		loadOptions = append(loadOptions, compozyconfig.WithProfile(profileName))
	}
	loadOptions = append(loadOptions, deps.windowManagerWarning)
	return loadOptions, nil
}

func resolveConfigDisplayProfile(cmd *cobra.Command, deps commandDeps) (string, error) {
	client, err := clientFromDeps(deps)
	if err != nil {
		if configWorksOffline(err) {
			return offlineConfigProfile(cmd, deps)
		}
		return configDefaultKey, nil
	}
	profiles, ok := client.(profileResolutionClient)
	if !ok {
		return configDefaultKey, nil
	}
	resolution, err := resolveCommandProfile(cmd.Context(), cmd, deps, profiles, client)
	if err != nil {
		if configWorksOffline(err) {
			return offlineConfigProfile(cmd, deps)
		}
		return "", err
	}
	return strings.TrimSpace(resolution.Profile.Name), nil
}

func configDisplayLoadOptions(
	homePaths compozyconfig.HomePaths,
	workspace string,
	resolved bool,
	getenv func(string) string,
) ([]compozyconfig.LoadOption, error) {
	if !resolved {
		return nil, nil
	}
	options := []compozyconfig.LoadOption{compozyconfig.WithWorkspaceRoot(workspace)}
	operatorHome, err := compozyconfig.ResolveOperatorHomeDirWithLookup(
		homePaths,
		func(key string) (string, bool) {
			if getenv == nil {
				return "", false
			}
			value := getenv(key)
			return value, strings.TrimSpace(value) != ""
		},
	)
	if err != nil {
		return nil, wrapCLIError("cli: resolve operator home for config display", err)
	}
	workspacePath, err := comparableConfigDisplayPath(workspace)
	if err != nil {
		return nil, err
	}
	operatorPath, err := comparableConfigDisplayPath(operatorHome)
	if err != nil {
		return nil, err
	}
	if workspacePath == operatorPath {
		options = append(options, compozyconfig.WithoutWorkspaceOverlayFiles())
	}
	return options, nil
}

func comparableConfigDisplayPath(path string) (string, error) {
	abs, err := filepath.Abs(filepath.Clean(path))
	if err != nil {
		return "", wrapCLIError("cli: resolve config display path %q", err, path)
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err == nil {
		return filepath.Clean(resolved), nil
	}
	return filepath.Clean(abs), nil
}

func configWriteTarget(
	cmd *cobra.Command,
	deps commandDeps,
	scopeRaw string,
	workspaceRoot string,
) (compozyconfig.HomePaths, compozyconfig.WriteTarget, string, string, error) {
	scope, profileName, err := resolveConfigWriteScopeAndProfile(cmd, deps, scopeRaw)
	if err != nil {
		return compozyconfig.HomePaths{}, compozyconfig.WriteTarget{}, "", "", err
	}
	workspace, err := resolveConfigWriteWorkspace(cmd, deps, scope, scopeRaw, workspaceRoot)
	if err != nil {
		return compozyconfig.HomePaths{}, compozyconfig.WriteTarget{}, "", "", err
	}
	homePaths, err := deps.resolveHomeForWorkspace(workspace)
	if err != nil {
		return compozyconfig.HomePaths{}, compozyconfig.WriteTarget{}, "", "", err
	}
	writeWorkspace := ""
	if scope == compozyconfig.WriteScopeWorkspace {
		writeWorkspace = workspace
	}
	target, err := compozyconfig.ResolveConfigWriteTarget(homePaths, writeWorkspace, scope, profileName)
	if err != nil {
		return compozyconfig.HomePaths{}, compozyconfig.WriteTarget{}, "", "", err
	}
	return homePaths, target, workspace, profileName, nil
}

func resolveConfigWriteScopeAndProfile(
	cmd *cobra.Command,
	deps commandDeps,
	scopeRaw string,
) (compozyconfig.WriteScope, string, error) {
	requestedScope := strings.TrimSpace(scopeRaw)
	profileName := configDefaultKey
	var err error
	if requestedScope == "" {
		profileName, err = resolveConfigWriteProfile(cmd, deps)
		if err != nil {
			return "", "", err
		}
		requestedScope = string(compozyconfig.WriteScopeProfile)
		if profileName == "" || profileName == configDefaultKey {
			requestedScope = string(compozyconfig.WriteScopeUser)
		}
	}
	scope, err := parseWriteScope(requestedScope)
	if err != nil {
		return "", "", err
	}
	// The workspace path is shared by all profiles. Only writes need the profile for approval.
	if scope == compozyconfig.WriteScopeWorkspace && cmd.Name() != configPathKey {
		profileName, err = resolveConfigWriteProfile(cmd, deps)
		return scope, profileName, err
	}
	if scope != compozyconfig.WriteScopeProfile {
		return scope, profileName, nil
	}
	profileName, err = resolveConfigWriteProfile(cmd, deps)
	if err != nil {
		return "", "", err
	}
	if profileName == "" || profileName == configDefaultKey {
		return "", "", cliErrorf(
			"cli: the default profile writes user config; select a non-default profile or use --scope user",
		)
	}
	return scope, profileName, nil
}

func resolveConfigWriteWorkspace(
	cmd *cobra.Command,
	deps commandDeps,
	scope compozyconfig.WriteScope,
	scopeRaw string,
	workspaceRoot string,
) (string, error) {
	if scope == compozyconfig.WriteScopeWorkspace {
		return resolveConfigWorkspaceRoot(cmd, deps, workspaceRoot)
	}
	if scope == compozyconfig.WriteScopeUser && strings.TrimSpace(scopeRaw) != "" {
		if strings.TrimSpace(workspaceRoot) != "" {
			return resolveConfigWorkspaceRoot(cmd, deps, workspaceRoot)
		}
		return currentWorkingDirectory(deps)
	}
	workspace, resolved, err := resolveContextualConfigWorkspaceRoot(cmd, deps, workspaceRoot)
	if err != nil || resolved {
		return workspace, err
	}
	return currentWorkingDirectory(deps)
}

func resolveConfigWriteProfile(cmd *cobra.Command, deps commandDeps) (string, error) {
	client, err := clientFromDeps(deps)
	if err != nil {
		if configWorksOffline(err) {
			return offlineConfigProfile(cmd, deps)
		}
		return "", err
	}
	profiles, ok := client.(profileResolutionClient)
	if !ok {
		flag, flagErr := commandProfileFlag(cmd)
		if flagErr != nil {
			return "", flagErr
		}
		if strings.TrimSpace(flag) != "" || strings.TrimSpace(deps.getenv(profileEnvName)) != "" {
			return "", newProfileSelectionError(
				"profile_unavailable", "profile client is unavailable", "start the daemon and retry",
			)
		}
		return configDefaultKey, nil
	}
	resolution, err := resolveCommandProfile(cmd.Context(), cmd, deps, profiles, client)
	if err != nil {
		if configWorksOffline(err) {
			return offlineConfigProfile(cmd, deps)
		}
		return "", err
	}
	return resolution.Profile.Name, nil
}

func parseWriteScope(raw string) (compozyconfig.WriteScope, error) {
	scope := cmp.Or(compozyconfig.WriteScope(strings.ToLower(strings.TrimSpace(raw))), compozyconfig.WriteScopeUser)
	if err := scope.Validate(); err != nil {
		return "", cliErrorf("config: invalid write scope %q", scope)
	}
	return scope, nil
}

func resolveConfigWorkspaceRoot(cmd *cobra.Command, deps commandDeps, raw string) (string, error) {
	root, err := resolveCommandWorkspaceRoot(cmd, deps, raw)
	if err == nil || !configWorksOffline(err) {
		return root, err
	}
	offline, resolved, offlineErr := offlineConfigWorkspace(deps, raw, err)
	if offlineErr != nil {
		return "", offlineErr
	}
	if !resolved {
		return "", err
	}
	return offline, nil
}

func resolveContextualConfigWorkspaceRoot(
	cmd *cobra.Command,
	deps commandDeps,
	raw string,
) (string, bool, error) {
	client, err := clientFromDeps(deps)
	if err != nil {
		if configWorksOffline(err) {
			return offlineConfigWorkspace(deps, raw, err)
		}
		return "", false, err
	}
	resolution, ok, err := resolveContextualCommandWorkspace(
		cmd.Context(),
		cmd,
		deps,
		client,
		raw,
	)
	if err != nil && configWorksOffline(err) {
		return offlineConfigWorkspace(deps, raw, err)
	}
	if err != nil || !ok {
		return "", ok, err
	}
	if resolution.Root == "" {
		return "", false, cliErrorf("cli: resolved workspace %q has no root directory", resolution.ID)
	}
	return resolution.Root, true, nil
}

func scopeForWorkspace(workspaceRoot string) string {
	if strings.TrimSpace(workspaceRoot) == "" {
		return string(compozyconfig.WriteScopeUser)
	}
	return string(compozyconfig.WriteScopeWorkspace)
}

func redactedConfigMap(cfg *compozyconfig.Config) map[string]any {
	return compozyconfig.RedactedConfigMap(cfg)
}

func flattenConfigEntries(configMap map[string]any) []configEntry {
	return compozyconfig.FlattenConfigEntries(configMap)
}

func configValueAtPath(configMap map[string]any, path string) (any, bool) {
	parts := strings.Split(strings.TrimSpace(path), ".")
	if len(parts) == 0 || parts[0] == "" {
		return nil, false
	}
	var current any = configMap
	for _, part := range parts {
		object, ok := current.(map[string]any)
		if !ok {
			return nil, false
		}
		current, ok = object[part]
		if !ok {
			return nil, false
		}
	}
	return current, true
}

func configValueContainsRedaction(value any) bool {
	switch typed := value.(type) {
	case string:
		return typed == compozyconfig.RedactedValue()
	case []any:
		return slices.ContainsFunc(typed, configValueContainsRedaction)
	case map[string]any:
		for _, item := range typed {
			if configValueContainsRedaction(item) {
				return true
			}
		}
	}
	return false
}

// projectHomeWarning reports a COMPOZY_HOME that only a project .env file sets. The config commands still
// follow it for one release, but the daemon and each other command ignore that file. Removal: v0.9.0.
func projectHomeWarning(cmd *cobra.Command, deps commandDeps) func(string) (compozyconfig.HomePaths, error) {
	warned := false
	return func(workspaceRoot string) (compozyconfig.HomePaths, error) {
		selected, err := deps.resolveHomeForWorkspace(workspaceRoot)
		if err != nil || warned {
			return selected, err
		}
		active, err := deps.resolveHome()
		if err != nil {
			return compozyconfig.HomePaths{}, err
		}
		if selected.HomeDir != active.HomeDir {
			warned = true
			cmd.PrintErrf(
				commandLabel(cmd, "warning: %s sets COMPOZY_HOME to %s, but the daemon uses %s. "+
					"Set COMPOZY_HOME in your shell before v0.9.0.\n"),
				compozyconfig.WorkspaceDotEnvFile(workspaceRoot), selected.HomeDir, active.HomeDir,
			)
		}
		return selected, nil
	}
}

func windowManagerWarningOutput(cmd *cobra.Command) compozyconfig.LoadOption {
	seen := make(map[string]bool)
	return compozyconfig.WithWindowManagerWarning(func(key string, translated bool) {
		if seen[key] {
			return
		}
		seen[key] = true
		warnRetiredWindowManagerConfig(cmd, key, translated)
	})
}

func warnRetiredWindowManagerConfig(cmd *cobra.Command, key string, translated bool) {
	warning := windowmanager.RetiredConfigWarning(key, translated)
	if localizedCommand(cmd) {
		if translated {
			warning = humanLabel(warning)
		} else {
			const message = "warning: window_manager.%s is retired. Remove it from your settings."
			warning = fmt.Sprintf(humanLabel(message), key)
		}
	}
	cmd.PrintErrln(warning)
}
