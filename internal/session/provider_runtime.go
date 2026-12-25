package session

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/modelcatalog"
	"github.com/compozy/compozy/internal/providerenv"
	authproviders "github.com/compozy/compozy/internal/providers"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/subprocess"
	"github.com/compozy/compozy/internal/vault"
)

const (
	providerRuntimeAPIKeyKey = "api_key"
)

type envProviderSecretResolver struct {
	lookupEnv func(string) (string, bool)
}

const (
	runtimeProviderAnthropic = "anthropic"
	runtimeProviderClaude    = "claude"
	runtimeProviderCodex     = "codex"
)

func (r envProviderSecretResolver) ResolveRef(ctx context.Context, ref string) (string, error) {
	if ctx == nil {
		return "", errors.New("session: provider secret context is required")
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	normalized := vault.NormalizeRef(ref)
	if !vault.IsEnvRef(normalized) {
		return "", fmt.Errorf("%w: %s", vault.ErrUnsupportedSecretRef, normalized)
	}
	if r.lookupEnv == nil {
		return "", errors.New("session: provider env lookup is not configured")
	}
	envName, err := vault.EnvNameFromRef(normalized)
	if err != nil {
		return "", err
	}
	value, ok := r.lookupEnv(envName)
	if !ok || strings.TrimSpace(value) == "" {
		return "", fmt.Errorf("%w: env:%s", vault.ErrMissingSecret, envName)
	}
	return value, nil
}

func (m *Manager) prepareProviderForStart(
	ctx context.Context,
	session *Session,
	resolved compozyconfig.ResolvedAgent,
	opts acp.StartOpts,
) (acp.StartOpts, error) {
	opts, secretBindings, err := m.prepareProviderStartPolicies(ctx, resolved, opts)
	if err != nil {
		return acp.StartOpts{}, err
	}
	if session != nil {
		session.addProviderSecretRedactions(secretBindings.redactionCleanups)
	}
	if resolved.Harness == compozyconfig.ProviderHarnessPiACP &&
		resolved.AuthMode == compozyconfig.ProviderAuthModeBoundSecret {
		runtimeDir, err := m.materializePiRuntime(session, resolved, secretBindings.injectedTargetEnvs)
		if err != nil {
			return acp.StartOpts{}, err
		}
		opts.Env = setSessionStartEnvValue(opts.Env, "PI_CODING_AGENT_DIR", runtimeDir)
	}
	return opts, nil
}

// prepareProviderStartPolicies resolves launch isolation and authentication before setting provider environment.
func (m *Manager) prepareProviderStartPolicies(
	ctx context.Context,
	resolved compozyconfig.ResolvedAgent,
	opts acp.StartOpts,
) (acp.StartOpts, providerSecretBindings, error) {
	command, err := resolved.SessionEnv.LaunchCommand(opts.Command)
	if err != nil {
		return acp.StartOpts{}, providerSecretBindings{}, err
	}
	opts.Command = command
	providerConfig := providerConfigFromResolvedAgent(resolved)
	// Vertex references were pinned before session affinity was checked.
	if !resolved.Vertex.EffectiveEnabled() {
		providerConfig, err = authproviders.ProfileProviderConfig(
			ctx,
			resolved.Provider,
			resolved.ProfileName,
			providerConfig,
			providerSecretMetadataResolver{resolver: m.providerSecrets},
		)
		if err != nil {
			return acp.StartOpts{}, providerSecretBindings{}, err
		}
	}
	resolved.CredentialSlots = providerConfig.CredentialSlots
	resolved.Vertex = providerConfig.Vertex
	opts.Env = setProviderStartEnv(opts.Env, resolved, providerConfig, opts.PreferredModel)

	if resolved.HomePolicy == compozyconfig.ProviderHomePolicyIsolated {
		opts.Env, err = providerenv.ApplyHomePolicy(
			m.homePaths,
			strings.TrimSpace(resolved.Provider),
			resolved.HomePolicy,
			opts.Env,
		)
		if err != nil {
			return acp.StartOpts{}, providerSecretBindings{}, fmt.Errorf("session: apply provider home policy: %w", err)
		}
	}
	if resolved.Harness == compozyconfig.ProviderHarnessPiACP &&
		resolved.AuthMode == compozyconfig.ProviderAuthModeNativeCLI {
		opts.Env, err = providerenv.ApplyPiAgentDirPolicy(
			m.homePaths,
			strings.TrimSpace(resolved.Provider),
			resolved.HomePolicy,
			opts.Env,
		)
		if err != nil {
			return acp.StartOpts{}, providerSecretBindings{}, fmt.Errorf(
				"session: apply pi auth directory policy: %w",
				err,
			)
		}
	}
	secretBindings, err := m.injectProviderSecrets(ctx, resolved, opts.Env)
	if err != nil {
		return acp.StartOpts{}, providerSecretBindings{}, err
	}
	if providerConfig.VertexEnabled() {
		providerConfig.Command = opts.Command
		providerConfig.SessionEnv = resolved.SessionEnv
	}
	opts.Env = secretBindings.env
	opts.ProviderName = strings.TrimSpace(resolved.Provider)
	opts.ProviderConfig = &providerConfig
	return opts, secretBindings, nil
}

// Hooks can change the working directory and command after credentials are injected.
func (m *Manager) finalizeVertexLaunch(ctx context.Context, session *Session, opts *acp.StartOpts) error {
	if opts.ProviderConfig == nil || !opts.ProviderConfig.VertexEnabled() {
		return nil
	}
	provider := *opts.ProviderConfig
	if opts.Command != provider.Command {
		command, err := provider.SessionEnv.LaunchCommand(opts.Command)
		if err != nil {
			return fmt.Errorf("session: parse post-hook Vertex command: %w", err)
		}
		if err := provider.ValidateVertexCommand(opts.ProviderName, command); err != nil {
			return err
		}
		opts.Command = command
		provider.Command = command
	}
	bindings := providerSecretBindings{env: opts.Env}
	if err := m.finalizeVertexEnvironment(ctx, &bindings, opts.ProviderName, provider, opts.Cwd); err != nil {
		runProviderSecretRedactions(bindings.redactionCleanups)
		return err
	}
	opts.Env = bindings.env
	opts.ProviderConfig = &provider
	session.addProviderSecretRedactions(bindings.redactionCleanups)
	return nil
}

// setProviderStartEnv seeds logical session metadata and the independently validated native transport.
func setProviderStartEnv(
	env []string,
	resolved compozyconfig.ResolvedAgent,
	provider compozyconfig.ProviderConfig,
	preferredModel string,
) []string {
	env = setSessionStartEnvValue(env, "COMPOZY_PROVIDER", strings.TrimSpace(resolved.Provider))
	env = setSessionStartEnvValue(env, "COMPOZY_PROVIDER_HARNESS", string(resolved.Harness))
	env = setSessionStartEnvValue(env, "COMPOZY_PROVIDER_AUTH_MODE", string(resolved.AuthMode))
	env = setSessionStartEnvValue(env, "COMPOZY_PROVIDER_ENV_POLICY", string(resolved.EnvPolicy))
	env = setSessionStartEnvValue(env, "COMPOZY_PROVIDER_HOME_POLICY", string(resolved.HomePolicy))
	env = setSessionStartEnvValue(env, "COMPOZY_MODEL", strings.TrimSpace(resolved.Model))
	env = providerenv.ApplyVertexEnv(resolved.Provider, provider, env)
	return setProviderModelEnv(env, resolved, preferredModel)
}

// providerProbeEnvForStart scopes startup probes to the launch environment and refreshes stale auth refusals.
func providerProbeEnvForStart(
	m *Manager,
	session *Session,
	resolved compozyconfig.ResolvedAgent,
	env []string,
	cwd string,
) authproviders.ProbeEnv {
	probe := authproviders.ProbeEnv{
		VertexEnvPrepared: true,
		ProviderName:      strings.TrimSpace(resolved.Provider),
		HomePaths:         m.homePaths,
		PreStartScope:     providerPreStartScopeForSession(session, env),
		LookupEnv:         providerLookupEnv(env),
		Vault:             providerSecretMetadataResolver{resolver: m.providerSecrets},
		CommandEnv:        slices.Clone(env),
		CommandDir:        cwd,
	}
	if session != nil {
		info := session.Info()
		probe.BypassCache = info.Failure != nil && info.Failure.Kind == store.FailureProviderAuth ||
			info.RuntimeRecovery != nil
	}
	probe.LookPath = providerLookPath(probe.CommandEnv, probe.CommandDir)
	probe.ResolveCommand = authproviders.DefaultProviderAuthCommandResolver
	probe.RunCommand = authproviders.DefaultProviderAuthCommandRunner
	return probe
}

func (m *Manager) finalizeProviderProbeEnvForStart(
	session *Session,
	resolved compozyconfig.ResolvedAgent,
	opts acp.StartOpts,
) acp.StartOpts {
	if m == nil || opts.ProviderConfig == nil || strings.TrimSpace(opts.ProviderName) == "" {
		return opts
	}
	next := opts
	providerConfig := *opts.ProviderConfig
	providerConfig.Command = next.Command
	providerConfig.CommandIsBuiltin = resolved.CommandIsBuiltin
	next.ProviderConfig = &providerConfig
	probeEnv := providerProbeEnvForStart(m, session, resolved, next.Env, next.Cwd)
	next.ProviderAuthEnv = &probeEnv
	return next
}

func providerPreStartScopeForSession(
	session *Session,
	env []string,
) authproviders.PreStartScope {
	if session == nil {
		return authproviders.PreStartScope{}
	}
	info := session.Info()
	if info == nil {
		return authproviders.PreStartScope{}
	}
	scope := authproviders.PreStartScope{
		WorkspaceID:  strings.TrimSpace(info.WorkspaceID),
		ProfileID:    strings.TrimSpace(info.ProfileID),
		HomeIdentity: providerHomeIdentity(env),
	}
	return scope
}

func providerHomeIdentity(env []string) string {
	lookupEnv := providerLookupEnv(env)
	for _, key := range []string{"HOME", "USERPROFILE"} {
		if value, ok := lookupEnv(key); ok && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func providerLookupEnv(env []string) func(string) (string, bool) {
	return subprocess.LookupEnvFunc(env)
}

func (m *Manager) subagentProbeEnv(
	ctx context.Context, name string, scope subagentProviderScope, provider compozyconfig.ProviderConfig,
) (compozyconfig.ProviderConfig, authproviders.ProbeEnv, error) {
	env := authproviders.ProbeEnv{ProviderName: name, HomePaths: m.homePaths}
	if provider.VertexEnabled() {
		_, root, err := m.resolveSessionWorktree(ctx, scope.catalog.WorkspaceID, scope.worktreeID)
		if err != nil {
			return provider, env, fmt.Errorf("session: resolve subagent checkout: %w", err)
		}
		if root == "" {
			root = scope.cwd
		}
		metadata := providerSecretMetadataResolver{resolver: m.providerSecrets}
		provider, err = authproviders.ProfileProviderConfig(ctx, name, scope.profileName, provider, metadata)
		if err != nil {
			return provider, env, fmt.Errorf("session: resolve subagent Vertex profile: %w", err)
		}
		env, err = authproviders.DaemonProbeEnv(ctx, &authproviders.DaemonProbeEnvOptions{
			HomePaths:  m.homePaths,
			CommandDir: root,
			Vault:      metadata,
		}, name, provider)
		if err != nil {
			return provider, env, fmt.Errorf("session: prepare subagent Vertex probe: %w", err)
		}
	}
	return provider, env, nil
}

type subagentProviderScope struct {
	profileName string
	cwd         string
	worktreeID  string
	isolated    bool
	catalog     modelcatalog.CatalogExecutionContext
}

func subagentScope(parent *Info, profileName, workspaceRoot string, isolated bool) subagentProviderScope {
	return subagentProviderScope{
		profileName: profileName, cwd: workspaceRoot, worktreeID: parent.WorktreeID, isolated: isolated,
		catalog: modelCatalogExecutionContext(parent.ProfileID, parent.WorkspaceID),
	}
}

func unavailableSubagentOption(
	ctx context.Context, option SubagentProviderOption, err error,
) (SubagentProviderOption, error) {
	if ctx.Err() != nil {
		return option, ctx.Err()
	}
	option.CanDelegate = false
	option.Constraints = append(option.Constraints, diagnostics.RedactAndBound(err.Error(), 512))
	return option, nil
}
