package config

type configOverlay struct {
	UserScope struct {
		WorkDir *string `toml:"work_dir"`
	} `toml:"user_scope"`
	ProviderUsage *providerUsageOverlay      `toml:"provider_usage"`
	Vault         *VaultConfig               `toml:"vault"`
	Subagents     subagentsOverlay           `toml:"subagents"`
	Daemon        daemonOverlay              `toml:"daemon"`
	HTTP          httpOverlay                `toml:"http"`
	App           appOverlay                 `toml:"app"`
	Shell         *shellOverlay              `toml:"shell"`
	Desktop       *desktopOverlay            `toml:"desktop"`
	Attention     attentionOverlay           `toml:"attention"`
	WindowManager windowManagerOverlay       `toml:"window_manager"`
	Terminal      terminalOverlay            `toml:"terminal"`
	CmdPalette    cmdPaletteOverlay          `toml:"cmd_palette"`
	Defaults      defaultsOverlay            `toml:"defaults"`
	Agents        agentsOverlay              `toml:"agents"`
	Limits        limitsOverlay              `toml:"limits"`
	Session       sessionOverlay             `toml:"session"`
	Permissions   permissionsOverlay         `toml:"permissions"`
	MCP           mcpOverlay                 `toml:"mcp"`
	MCPServers    []mcpServerOverlay         `toml:"mcp_servers"`
	Providers     map[string]providerOverlay `toml:"providers"`
	ModelCatalog  modelCatalogOverlay        `toml:"model_catalog"`
	Marketplace   *marketplaceRuntimeOverlay `toml:"marketplace"`
	Client        clientOverlay              `toml:"client"`
	Observability observabilityOverlay       `toml:"observability"`
	Log           logOverlay                 `toml:"log"`
	Redact        redactOverlay              `toml:"redact"`
	Roles         rolesOverlay               `toml:"roles"`
	Skills        skillsOverlay              `toml:"skills"`
	Extensions    extensionsOverlay          `toml:"extensions"`
	Tools         toolsOverlay               `toml:"tools"`
	Automation    automationOverlay          `toml:"automation"`
	Loops         loopsOverlay               `toml:"loops"`
	Goals         goalsOverlay               `toml:"goals"`
	Task          taskOverlay                `toml:"task"`
	Hooks         hooksOverlay               `toml:"hooks"`
	Remote        remoteOverlay              `toml:"remote"`
	Computers     computersOverlay           `toml:"computers"`
	Autonomy      autonomyOverlay            `toml:"autonomy"`
	Worktrees     worktreesOverlay           `toml:"worktrees"`

	legacyMaxActiveRunsPerWorkspace *int
}

func (o *configOverlay) Apply(dst *Config) error {
	if o.UserScope.WorkDir != nil {
		dst.UserScope.WorkDir = *o.UserScope.WorkDir
	}
	if o.ProviderUsage != nil {
		if err := o.ProviderUsage.Apply(&dst.ProviderUsage); err != nil {
			return err
		}
	}
	if o.Vault != nil {
		dst.Vault = *o.Vault
	}
	o.Subagents.Apply(&dst.Subagents)
	o.Daemon.Apply(&dst.Daemon)
	o.HTTP.Apply(&dst.HTTP)
	o.App.Apply(&dst.App)
	if o.Shell != nil {
		o.Shell.Apply(&dst.Shell)
	}
	if o.Desktop != nil {
		o.Desktop.Apply(&dst.Desktop)
	}
	o.Attention.Apply(&dst.Attention)
	o.WindowManager.Apply(&dst.WindowManager)
	o.Terminal.Apply(&dst.Terminal)
	o.CmdPalette.Apply(&dst.CmdPalette)
	o.Defaults.Apply(&dst.Defaults)
	o.Agents.Apply(&dst.Agents)
	o.Limits.Apply(&dst.Limits)
	o.Session.Apply(&dst.Session)
	o.Permissions.Apply(&dst.Permissions)
	o.MCP.Apply(&dst.MCP)
	if len(o.MCPServers) > 0 {
		dst.MCPServers = applyMCPServerOverlays(dst.MCPServers, o.MCPServers)
	}
	applyProviderOverlays(dst, o.Providers)
	o.ModelCatalog.Apply(&dst.ModelCatalog)
	if o.Marketplace != nil {
		o.Marketplace.Apply(&dst.Marketplace)
	}
	o.Client.Apply(&dst.Client)
	o.Observability.Apply(&dst.Observability)
	o.Log.Apply(&dst.Log)
	o.Redact.Apply(&dst.Redact)
	o.Roles.Apply(&dst.Roles)
	o.Skills.Apply(&dst.Skills)
	o.Extensions.Apply(&dst.Extensions)
	o.Tools.Apply(&dst.Tools)
	if err := o.Automation.Apply(&dst.Automation); err != nil {
		return err
	}
	loops := o.Loops
	if loops.MaxActiveExecutionsPerWorkspace == nil {
		if legacyCap := o.effectiveLegacyMaxActiveRuns(); legacyCap != nil {
			loops.MaxActiveExecutionsPerWorkspace = new(*legacyCap)
		}
	}
	loops.Apply(&dst.Loops)
	o.Goals.Apply(&dst.Goals)
	o.Task.Apply(&dst.Task)
	o.Remote.Apply(&dst.Remote)
	o.Computers.apply(&dst.Computers)
	o.Autonomy.Apply(&dst.Autonomy)
	o.Worktrees.Apply(&dst.Worktrees)
	return o.Hooks.Apply(&dst.Hooks)
}

func (o *configOverlay) effectiveLegacyMaxActiveRuns() *int {
	if o.Task.Orchestration.MaxActiveRunsPerWorkspace != nil {
		return o.Task.Orchestration.MaxActiveRunsPerWorkspace
	}
	return o.legacyMaxActiveRunsPerWorkspace
}
