package daemon

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/instancemove"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/vault"
)

const (
	moveCheckOnTarget = "check_on_target"
	moveMCPLogins     = "mcp_logins"
)

func (s *instanceMoveState) describeMove(ctx context.Context, x *instancemove.Transfer, d *moveDefinition,
	res *globaldb.MoveResources, plan *instancemove.Plan) error {
	if s.state.agentMemory == nil || d.agent == nil {
		return moveBlocked()
	}
	active, err := s.state.agentMemory.Read(d.key)
	if err != nil {
		return err
	}
	archive, err := s.state.agentMemory.Archive(d.key)
	if err != nil {
		return err
	}
	if n := len(active.Entries) + len(archive.Entries); n > 0 {
		plan.Moves = append(plan.Moves, instancemove.Item{Code: "memory", Count: int64(n)})
	}
	s.moveAccessNames(ctx, x.Source, d.agent, res, plan)
	if s.state.toolRegistry != nil {
		scope := tools.Scope{
			AgentName:   x.AgentName,
			SessionID:   res.Main,
			ProfileID:   x.Source.ProfileID,
			WorkspaceID: x.Source.WorkspaceID,
		}
		view, err := s.state.toolRegistry.Get(ctx, scope, tools.ToolIDBrowserOpen)
		if err == nil && view.Availability.Enabled && view.Availability.Authorized {
			plan.Missing = append(plan.Missing, instancemove.Item{Code: "browser_logins", Detail: moveCheckOnTarget})
		}
	}
	return nil
}

func moveMCPSource(e instancemove.Endpoint, name string) tools.SourceRef {
	return tools.SourceRef{
		ProfileID:     e.ProfileID,
		WorkspaceID:   e.WorkspaceID,
		Kind:          tools.SourceMCP,
		Owner:         name,
		RawServerName: name,
	}
}

// Inspect only reference fields. Commands, headers, input values and environment values stay local.
func (s *instanceMoveState) moveAccessNames(ctx context.Context, e instancemove.Endpoint, agent *config.AgentDef,
	res *globaldb.MoveResources, plan *instancemove.Plan) {
	def := &plan.Definition
	names := map[string]bool{}
	add := func(ref string) {
		ref = vault.NormalizeRef(ref)
		if vault.ValidateSecretRef(ref) == nil {
			names[strings.TrimPrefix(ref, "vault:")] = true
		}
	}
	for _, binding := range agent.SessionEnv {
		add(binding.Ref)
	}
	for i := range agent.FallbackChain {
		for _, binding := range agent.FallbackChain[i].SessionEnv {
			add(binding.Ref)
		}
	}
	for i := range agent.Hooks {
		for _, ref := range agent.Hooks[i].SecretEnv {
			add(ref)
		}
	}
	for _, ref := range res.VaultRefs {
		add(ref)
	}
	servers, complete := s.moveMCPServers(ctx, agent, res)
	if !complete {
		plan.Missing = append(plan.Missing, instancemove.Item{Code: moveMCPLogins, Detail: moveCheckOnTarget})
	}
	for _, name := range slices.Sorted(maps.Keys(servers)) {
		server := servers[name]
		source := moveMCPSource(e, name)
		if server.Reference {
			resolved, err := resolveDaemonMCPServer(ctx, s.state, source, "")
			if err == nil {
				server = resolved.Server
			}
		}
		if server.IsDisabled() {
			continue
		}
		for _, ref := range server.SecretEnv {
			add(ref)
		}
		for _, ref := range server.SecretHeaders {
			add(ref)
		}
		for _, input := range server.InputValues {
			add(input.SecretRef)
		}
		add(server.Auth.ClientSecretRef)
		if server.Auth.Enabled() || moveHasSignIn(ctx, s.state.mcpAuthStatus, source) {
			def.MCPLogins = append(def.MCPLogins, name)
		}
	}
	def.VaultNames = slices.Sorted(maps.Keys(names))
}

// Keep explicit declarations when a tool or a session grant names the same server.
func (s *instanceMoveState) moveMCPServers(ctx context.Context, agent *config.AgentDef,
	res *globaldb.MoveResources) (map[string]config.MCPServer, bool) {
	servers := map[string]config.MCPServer{}
	for i := range agent.MCPServers {
		server := &agent.MCPServers[i]
		servers[server.Name] = *server
	}
	addReference := func(name string) {
		if _, exists := servers[name]; !exists && name != "" {
			servers[name] = config.MCPServer{Name: name, Reference: true}
		}
	}
	for _, id := range append(slices.Clone(agent.Tools), res.CheckTools...) {
		if prefix, ok := strings.CutSuffix(id, "*"); ok {
			id = prefix + "x"
		}
		name, err := tools.MCPToolOwner(tools.ToolID(id))
		if err == nil {
			addReference(name)
		}
	}
	if res.Main == "" {
		return servers, true
	}
	authority, ok := s.state.sessions.(session.MCPAuthorityResolver)
	if !ok {
		return servers, false
	}
	policy, err := authority.EffectiveMCPAuthority(ctx, res.Main)
	if err != nil {
		return servers, false
	}
	for _, name := range policy.MCPServers {
		addReference(name)
	}
	return servers, true
}

func moveHasSignIn(ctx context.Context, auth tools.MCPAuthStatusProvider, source tools.SourceRef) bool {
	if auth == nil {
		return false
	}
	status, err := auth.Status(ctx, source, "")
	return err == nil && (status.TokenPresent || status.Status != "" && status.Status != "unconfigured")
}

type moveMetadata func(context.Context, string) (vault.Metadata, error)

func (s *instanceMoveState) moveVaultMetadata(e instancemove.Endpoint) moveMetadata {
	if s.state.providerVault == nil {
		return nil
	}
	return func(ctx context.Context, ref string) (vault.Metadata, error) {
		if strings.HasPrefix(ref, vault.ProfileSecretRefPrefix) {
			if s.state.profiles == nil {
				return vault.Metadata{}, moveBlocked()
			}
			name, err := s.state.profiles.ProfileName(ctx, e.ProfileID)
			if err != nil {
				return vault.Metadata{}, err
			}
			if err := vault.ValidateProfileSecretRefAccess(ref, name); err != nil {
				return vault.Metadata{}, err
			}
		}
		return s.state.providerVault.GetMetadata(ctx, ref)
	}
}

func missingMoveAccess(ctx context.Context, e instancemove.Endpoint, def *instancemove.Definition,
	metadata moveMetadata, auth tools.MCPAuthStatusProvider) []instancemove.Item {
	var missing []instancemove.Item
	for _, name := range def.VaultNames {
		ref := "vault:" + name
		item := instancemove.Item{Code: "vault", Name: name, Detail: moveCheckOnTarget}
		if metadata != nil && vault.ValidateSecretRef(ref) == nil {
			meta, err := metadata(ctx, ref)
			if err == nil && meta.Present {
				continue
			}
			if err == nil || errors.Is(err, vault.ErrSecretNotFound) {
				item.Detail = ""
			}
		}
		missing = append(missing, item)
	}
	for _, name := range def.MCPLogins {
		item := instancemove.Item{Code: moveMCPLogins, Name: name, Detail: moveCheckOnTarget}
		if auth != nil {
			status, err := auth.Status(ctx, moveMCPSource(e, name), "")
			if err == nil && status.Status == "authenticated" && !status.Disabled {
				continue
			}
			if err == nil && status.Status != "" {
				item.Detail = ""
			}
		}
		missing = append(missing, item)
	}
	return missing
}
