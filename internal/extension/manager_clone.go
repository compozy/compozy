package extensionpkg

import (
	"encoding/json"
	"maps"
	"slices"

	diagnosticcontract "github.com/compozy/compozy/internal/diagnosticcontract"
	"github.com/compozy/compozy/internal/diagnostics"
	hookspkg "github.com/compozy/compozy/internal/hooks"

	skillspkg "github.com/compozy/compozy/internal/skills"
	"github.com/compozy/compozy/internal/subprocess"
)

func sortedKeys[T any](items map[string]T) []string {
	keys := slices.AppendSeq(make([]string, 0, len(items)), maps.Keys(items))
	slices.Sort(keys)
	return keys
}

func cloneHookDecl(src hookspkg.HookDecl) hookspkg.HookDecl {
	cloned := src
	cloned.HookPlacement = src.ClonePlacement()
	cloned.Args = slices.Clone(src.Args)
	cloned.Env = cloneStringMap(src.Env)
	cloned.SecretEnv = cloneStringMap(src.SecretEnv)
	cloned.Metadata = cloneStringMap(src.Metadata)
	cloned.Matcher = cloneHookMatcher(src.Matcher)
	return cloned
}

func cloneHookMatcher(src hookspkg.HookMatcher) hookspkg.HookMatcher {
	cloned := src
	if src.CompactionMatcher != nil {
		cloned.CompactionMatcher = new(*src.CompactionMatcher)
	}
	if src.Autonomy != nil {
		cloned.Autonomy = new(*src.Autonomy)
	}
	if src.ToolReadOnly != nil {
		cloned.ToolReadOnly = new(*src.ToolReadOnly)
	}
	return cloned
}

func cloneStringMap(src map[string]string) map[string]string {
	if len(src) == 0 {
		return nil
	}
	return maps.Clone(src)
}

func cloneExtensionInfo(info *ExtensionInfo) ExtensionInfo {
	cloned := *info
	cloned.Capabilities = normalizeCapabilitiesConfig(info.Capabilities)
	cloned.Permissions = normalizePermissionsConfig(info.Permissions)
	cloned.IngestDiagnostics = cloneDiagnosticItems(info.IngestDiagnostics)
	return cloned
}

func cloneManifest(src *Manifest) *Manifest {
	if src == nil {
		return nil
	}

	cloned := *src
	cloned.Inputs = cloneManifestInputs(src.Inputs)
	cloned.DeclaredRequiresEnv = append([]string(nil), src.DeclaredRequiresEnv...)
	cloned.IngestDiagnostics = cloneDiagnosticItems(src.IngestDiagnostics)
	cloned.Resources = normalizeResourcesConfig(src.Resources)
	cloned.Capabilities = normalizeCapabilitiesConfig(src.Capabilities)
	cloned.Permissions = normalizePermissionsConfig(src.Permissions)
	cloned.Subprocess = normalizeSubprocessConfig(src.Subprocess)
	cloned.Profiles = normalizeManifestProfiles(src.Profiles)
	return &cloned
}

func cloneDiagnosticItems(src []diagnosticcontract.DiagnosticItem) []diagnosticcontract.DiagnosticItem {
	if len(src) == 0 {
		return nil
	}
	cloned := make([]diagnosticcontract.DiagnosticItem, len(src))
	for index := range src {
		cloned[index] = src[index]
		cloned[index].Evidence = diagnostics.RedactEvidence(src[index].Evidence)
	}
	return cloned
}

func cloneSkillSnapshot(skill *skillspkg.Skill) *skillspkg.Skill {
	if skill == nil {
		return nil
	}

	clone := *skill
	clone.Meta = cloneSkillMeta(skill.Meta)
	clone.MCPServers = cloneSkillMCPServers(skill.MCPServers)
	if len(skill.Hooks) > 0 {
		clone.Hooks = make([]hookspkg.HookDecl, 0, len(skill.Hooks))
		for _, decl := range skill.Hooks {
			clone.Hooks = append(clone.Hooks, cloneHookDecl(decl))
		}
	}
	clone.Provenance = cloneSkillProvenance(skill.Provenance)
	return &clone
}

func cloneSkillMeta(meta skillspkg.SkillMeta) skillspkg.SkillMeta {
	cloned := meta
	cloned.Metadata = cloneSkillMetadataMap(meta.Metadata)
	return cloned
}

func cloneSkillMetadataMap(metadata map[string]any) map[string]any {
	if metadata == nil {
		return nil
	}

	cloned := make(map[string]any, len(metadata))
	for key, value := range metadata {
		cloned[key] = cloneSkillMetadataValue(value)
	}
	return cloned
}

func cloneSkillMetadataValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		return cloneSkillMetadataMap(typed)
	case []any:
		cloned := make([]any, len(typed))
		for index := range typed {
			cloned[index] = cloneSkillMetadataValue(typed[index])
		}
		return cloned
	default:
		return typed
	}
}

func cloneSkillMCPServers(src []skillspkg.MCPServerDecl) []skillspkg.MCPServerDecl {
	if src == nil {
		return nil
	}

	cloned := make([]skillspkg.MCPServerDecl, len(src))
	for index, decl := range src {
		cloned[index] = skillspkg.MCPServerDecl{
			Name:      decl.Name,
			Command:   decl.Command,
			Args:      slices.Clone(decl.Args),
			Env:       cloneStringMap(decl.Env),
			SecretEnv: cloneStringMap(decl.SecretEnv),
			CWD:       decl.CWD, HomePolicy: decl.HomePolicy, ToolTimeout: decl.ToolTimeout,
		}
	}
	return cloned
}

func cloneSkillProvenance(src *skillspkg.Provenance) *skillspkg.Provenance {
	if src == nil {
		return nil
	}
	return new(*src)
}

func cloneInitializeResponse(src *subprocess.InitializeResponse) *subprocess.InitializeResponse {
	if src == nil {
		return nil
	}

	cloned := *src
	cloned.ImplementedMethods = slices.Clone(src.ImplementedMethods)
	cloned.SupportedHookEvents = slices.Clone(src.SupportedHookEvents)
	cloned.WatchSourceKinds = slices.Clone(src.WatchSourceKinds)
	cloned.HeartbeatSourceKinds = slices.Clone(src.HeartbeatSourceKinds)
	for i := range cloned.HeartbeatSourceKinds {
		cloned.HeartbeatSourceKinds[i].ParamsSchema = cloneRawMessage(src.HeartbeatSourceKinds[i].ParamsSchema)
	}
	cloned.AcceptedCapabilities.Provides = slices.Clone(src.AcceptedCapabilities.Provides)
	cloned.AcceptedCapabilities.Permissions = slices.Clone(src.AcceptedCapabilities.Permissions)
	return &cloned
}

func cloneRawMessage(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return nil
	}
	return append(json.RawMessage(nil), raw...)
}
