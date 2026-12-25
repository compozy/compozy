package daemon

import (
	"context"

	"slices"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	extensionpkg "github.com/compozy/compozy/internal/extension"

	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/resources"

	skillspkg "github.com/compozy/compozy/internal/skills"
	"github.com/compozy/compozy/internal/soul"
)

func appendAgentResources(
	desired *agentSkillDeclarations,
	scope resources.ResourceScope,
	sourcePrefix string,
	agents []compozyconfig.AgentDef,
) {
	if desired == nil {
		return
	}
	for _, agent := range agents {
		name := strings.TrimSpace(agent.Name)
		if name == "" {
			continue
		}
		desired.agents = append(desired.agents, agentPublicationInput{
			sourceKey: sourcePrefix + "/agent/" + name,
			scope:     scope,
			spec:      cloneAgentDef(agent),
		})
		for _, server := range agent.MCPServers {
			serverName := strings.TrimSpace(server.Name)
			if serverName == "" || server.Reference {
				continue
			}
			desired.mcpServers = append(desired.mcpServers, mcpServerPublicationInput{
				sourceKey: sourcePrefix + "/agent/" + name + mcpServerSourceKeySeparator + serverName,
				scope:     scope,
				spec:      cloneDaemonMCPServer(server),
			})
		}
	}
}

func appendExtensionAgentResources(
	desired *agentSkillDeclarations,
	scope resources.ResourceScope,
	extensionName string,
	agents []extensionpkg.StaticAgent,
) {
	if desired == nil {
		return
	}
	owner := extensionOwner(extensionName)
	for index := range agents {
		staticAgent := &agents[index]
		name := strings.TrimSpace(staticAgent.Agent.Name)
		if name == "" {
			continue
		}
		agentSourceKey := "extension/" + strings.TrimSpace(extensionName) + "/agent/" + name
		desired.agents = append(desired.agents, agentPublicationInput{
			sourceKey: agentSourceKey,
			scope:     scope,
			owner:     owner,
			spec:      cloneAgentDef(staticAgent.Agent),
		})
		for _, server := range staticAgent.Agent.MCPServers {
			serverName := strings.TrimSpace(server.Name)
			if serverName == "" || server.Reference {
				continue
			}
			desired.mcpServers = append(desired.mcpServers, mcpServerPublicationInput{
				sourceKey: agentSourceKey + mcpServerSourceKeySeparator + serverName,
				scope:     scope,
				owner:     owner,
				spec:      cloneDaemonMCPServer(server),
			})
		}
		if staticAgent.Soul != nil {
			desired.souls = append(desired.souls, soulPublicationInput{
				sourceKey:      agentSourceKey + "/soul",
				agentSourceKey: agentSourceKey,
				scope:          scope,
				owner:          owner,
				agentName:      name,
				sourcePath:     staticAgent.Soul.SourcePath,
				body:           staticAgent.Soul.Body,
			})
		}
		if staticAgent.Heartbeat != nil {
			desired.heartbeats = append(desired.heartbeats, heartbeatPublicationInput{
				sourceKey:      agentSourceKey + "/heartbeat",
				agentSourceKey: agentSourceKey,
				scope:          scope,
				owner:          owner,
				agentName:      name,
				sourcePath:     staticAgent.Heartbeat.SourcePath,
				body:           staticAgent.Heartbeat.Body,
			})
		}
	}
}

type skillPublicationSource struct {
	prefix string
	owner  *resources.ResourceOwner
}

func appendSkillResources(
	desired *agentSkillDeclarations,
	scope resources.ResourceScope,
	source skillPublicationSource,
	skills []*skillspkg.Skill,
) {
	if desired == nil {
		return
	}
	winnerIndexes := make(map[string]int, len(skills))
	for index, skill := range skills {
		if skill == nil {
			continue
		}
		name := strings.TrimSpace(skill.Meta.Name)
		if name != "" {
			winnerIndexes[name] = index
		}
	}
	for index, skill := range skills {
		if skill == nil {
			continue
		}
		name := strings.TrimSpace(skill.Meta.Name)
		if name == "" {
			continue
		}
		identity := name
		if rootID := strings.TrimSpace(skill.RootID); rootID != "" {
			identity += "/root/" + rootID
		}
		desired.skills = append(desired.skills, skillPublicationInput{
			sourceKey: source.prefix + "/skill/" + identity,
			scope:     scope,
			owner:     source.owner,
			spec:      skillspkg.SkillToResourceSpec(skill),
		})
		if winnerIndexes[name] != index || !skillspkg.SkillMCPAllowed(skill) {
			continue
		}
		for _, server := range skill.MCPServers {
			serverName := strings.TrimSpace(server.Name)
			if serverName == "" {
				continue
			}
			desired.mcpServers = append(desired.mcpServers, mcpServerPublicationInput{
				sourceKey: source.prefix + "/skill/" + identity + mcpServerSourceKeySeparator + serverName,
				scope:     scope,
				owner:     source.owner,
				spec:      skillMCPServerWithSource(server, skill.FilePath),
			})
		}
	}
}

func mcpServerFromSkillDecl(decl skillspkg.MCPServerDecl) compozyconfig.MCPServer {
	return compozyconfig.MCPServer{
		Disabled: decl.Disabled,
		Name:     strings.TrimSpace(decl.Name),
		Command:  strings.TrimSpace(decl.Command),
		Args:     slices.Clone(decl.Args),
		Env:      cloneStringMap(decl.Env),
		CWD:      strings.TrimSpace(decl.CWD), HomePolicy: decl.HomePolicy,
		ToolTimeout: strings.TrimSpace(decl.ToolTimeout),
	}
}

func validateAndEncodeAgent(
	ctx context.Context,
	codec resources.KindCodec[compozyconfig.AgentDef],
	scope resources.ResourceScope,
	spec compozyconfig.AgentDef,
) (compozyconfig.AgentDef, []byte, error) {
	encoded, err := codec.Encode(spec)
	if err != nil {
		return compozyconfig.AgentDef{}, nil, err
	}
	validated, err := codec.DecodeAndValidate(ctx, scope.Normalize(), encoded)
	if err != nil {
		return compozyconfig.AgentDef{}, nil, err
	}
	canonical, err := codec.Encode(validated)
	if err != nil {
		return compozyconfig.AgentDef{}, nil, err
	}
	return validated, canonical, nil
}

func validateAndEncodeSkill(
	ctx context.Context,
	codec resources.KindCodec[skillspkg.SkillResourceSpec],
	scope resources.ResourceScope,
	spec skillspkg.SkillResourceSpec,
) (skillspkg.SkillResourceSpec, []byte, error) {
	encoded, err := codec.Encode(spec)
	if err != nil {
		return skillspkg.SkillResourceSpec{}, nil, err
	}
	validated, err := codec.DecodeAndValidate(ctx, scope.Normalize(), encoded)
	if err != nil {
		return skillspkg.SkillResourceSpec{}, nil, err
	}
	canonical, err := codec.Encode(validated)
	if err != nil {
		return skillspkg.SkillResourceSpec{}, nil, err
	}
	return validated, canonical, nil
}

func cloneAgentDef(agent compozyconfig.AgentDef) compozyconfig.AgentDef {
	return compozyconfig.CloneAgentDef(agent)
}

func cloneSoulResourceSpec(spec soul.ResourceSpec) soul.ResourceSpec {
	return soul.ResourceSpec{
		AgentName:       strings.TrimSpace(spec.AgentName),
		AgentResourceID: strings.TrimSpace(spec.AgentResourceID),
		SourcePath:      strings.TrimSpace(spec.SourcePath),
		Body:            spec.Body,
	}
}

func cloneHeartbeatResourceSpec(spec heartbeat.ResourceSpec) heartbeat.ResourceSpec {
	return heartbeat.ResourceSpec{
		AgentName:       strings.TrimSpace(spec.AgentName),
		AgentResourceID: strings.TrimSpace(spec.AgentResourceID),
		SourcePath:      strings.TrimSpace(spec.SourcePath),
		Body:            spec.Body,
	}
}

func cloneSkillResourceSpec(src skillspkg.SkillResourceSpec) skillspkg.SkillResourceSpec {
	skill, err := skillspkg.SkillFromResourceSpec(src)
	if err != nil {
		return src
	}
	return skillspkg.SkillToResourceSpec(skill)
}

func agentRecordSortKey(record resources.Record[compozyconfig.AgentDef]) string {
	return string(record.Scope.Kind.Normalize()) + "\x00" +
		strings.TrimSpace(record.Scope.ID) + "\x00" +
		string(record.Source.Kind.Normalize()) + "\x00" +
		strings.TrimSpace(record.Source.ID) + "\x00" +
		strings.TrimSpace(record.ID)
}

func sidecarRecordSortKey[T any](record resources.Record[T]) string {
	return string(record.Scope.Kind.Normalize()) + "\x00" +
		strings.TrimSpace(record.Scope.ID) + "\x00" +
		string(record.Owner.Kind.Normalize()) + "\x00" +
		strings.TrimSpace(record.Owner.ID) + "\x00" +
		strings.TrimSpace(record.ID)
}

func skillMCPServerWithSource(decl skillspkg.MCPServerDecl, path string) compozyconfig.MCPServer {
	server := mcpServerFromSkillDecl(decl)
	server.DefinitionSource = path
	return server
}
