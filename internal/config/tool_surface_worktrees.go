package config

func worktreeToolSurfaceMutableConfigKinds() map[string]ValueKind {
	return map[string]ValueKind{
		worktreeCloneCheckoutsPath:  ConfigValueBool,
		worktreeTeardownCommandPath: ConfigValueString,
		worktreeTeardownTimeoutPath: ConfigValueDuration,
		worktreeRootConfigPath:      ConfigValueString,
		worktreeNamespaceConfigPath: ConfigValueString,
		worktreeCopyListConfigPath:  ConfigValueStringSlice,
		worktreeSetupCommandPath:    ConfigValueString,
		worktreeSetupTimeoutPath:    ConfigValueDuration,
		worktreeCheckoutTimeoutPath: ConfigValueDuration,
		worktreeDiscoveryTTLPath:    ConfigValueDuration,
	}
}

// CanonicalToolConfigPath translates the command alias. Remove in v0.10.0.
func CanonicalToolConfigPath(path []string) []string {
	if len(path) == 2 && path[0] == worktreesConfigKey && path[1] == releasedWorktreeCloneKey {
		return []string{worktreesConfigKey, worktreeCloneKey}
	}
	return path
}

// WarnDeprecatedToolConfigPath shares the process warning with the saved file loader. Remove in v0.10.0.
func WarnDeprecatedToolConfigPath(path string) {
	if path == releasedWorktreeClonePath {
		warnReleasedWorktreeCloneKey()
	}
}

func addWorktreeCloneCompatibilityView(cfg *Config, values map[string]any) {
	if worktrees, ok := values[worktreesConfigKey].(map[string]any); ok {
		worktrees[releasedWorktreeCloneKey] = cfg.Worktrees.CloneCheckouts
	}
}
