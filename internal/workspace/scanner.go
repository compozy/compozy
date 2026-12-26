package workspace

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/filesnap"
	"github.com/compozy/compozy/internal/fileutil"
)

const (
	agentDefinitionFile = "AGENT.md"
	skillDefinitionFile = "SKILL.md"
)

type workspaceScan struct {
	skillSources        map[string]workspaceSkillScan
	snapshots           map[string]filesnap.Snapshot
	agents              []agentCandidate
	skills              []skillCandidate
	profileDeclarations []ProfileDeclaration
}

type agentCandidate struct {
	path   string
	source compozyconfig.WorkspaceDiscoverySource
}

type skillCandidate struct {
	name      string
	dir       string
	source    string
	rootOrder int
	layer     compozyconfig.WorkspaceDiscoverySource
}

type workspaceSkillRoot struct {
	spec   compozyconfig.SkillRootSpec
	source string
	layer  compozyconfig.WorkspaceDiscoverySource
}

// scanWorkspace captures agent and skill dependencies while preserving configured root precedence and trust.
func (r *Resolver) scanWorkspace(
	ctx context.Context,
	ws Workspace,
	profileName string,
	skillsConfig *compozyconfig.SkillsConfig,
) (workspaceScan, error) {
	scan, err := r.scanAgentConfig(ctx, ws, profileName)
	if err != nil {
		return workspaceScan{}, err
	}
	scan.skillSources = make(map[string]workspaceSkillScan)

	discoveryRoots := compozyconfig.WorkspaceDiscoveryRoots(
		ws.RootDir,
		ws.AdditionalDirs,
		r.homePaths,
		profileName,
	)
	globalSkills, err := compozyconfig.LoadSkillsForHome(r.homePaths)
	if err != nil {
		return workspaceScan{}, fmt.Errorf("workspace: load user skill sources: %w", err)
	}
	skillRoots := make([]workspaceSkillRoot, 0)
	seenSkillRoots := make(map[string]struct{})
	for _, root := range discoveryRoots {
		if err := checkContext(ctx); err != nil {
			return workspaceScan{}, err
		}

		rootSkillsConfig := skillsConfig
		if root.Source == compozyconfig.WorkspaceDiscoverySourceGlobal {
			rootSkillsConfig = &globalSkills
		}
		for _, skillRoot := range root.SkillsDirs(rootSkillsConfig) {
			identity := canonicalWorkspaceSkillRoot(skillRoot.Dir)
			if _, exists := seenSkillRoots[identity]; exists {
				continue
			}
			seenSkillRoots[identity] = struct{}{}
			source := skillRoot.SourceSlug
			if skillRoot.Kind == compozyconfig.RootKindBuiltin {
				source = string(root.Source)
			}
			owned := workspaceSkillRoot{spec: skillRoot, source: source}
			if source != string(root.Source) {
				owned.layer = root.Source
			}
			skillRoots = append(skillRoots, owned)
		}
	}
	trustedSkillRoots := make([]string, 0, len(skillRoots))
	for _, root := range skillRoots {
		trustedSkillRoots = append(trustedSkillRoots, root.spec.Dir)
	}
	sourcesKey := workspaceProfileCacheKey(ws.ID, profileName)
	previousSources := r.skillSources(sourcesKey)
	for order, root := range skillRoots {
		if err := scan.scanSkillSource(
			ctx, root, order, trustedSkillRoots, previousSources[root.spec.Dir],
		); err != nil {
			return workspaceScan{}, err
		}
	}
	r.storeSkillSources(sourcesKey, scan.skillSources)
	return scan, nil
}

func (r *Resolver) scanWorkspaceDependencies(
	ws Workspace,
	profileName string,
	snapshots map[string]filesnap.Snapshot,
) ([]ProfileDeclaration, error) {
	if err := r.snapshotConfigDependencies(ws, profileName, snapshots); err != nil {
		return nil, err
	}
	if ws.RootDir == "" {
		return nil, nil
	}
	return scanWorkspaceProfileDeclarations(ws.RootDir, snapshots)
}

// snapshotConfigDependencies records every file the configuration loader reads for the workspace and profile.
func (r *Resolver) snapshotConfigDependencies(
	ws Workspace,
	profileName string,
	snapshots map[string]filesnap.Snapshot,
) error {
	if err := ValidatePersonalProfileRoot(
		ws.RootDir,
		r.homePaths.HomeDir,
		r.homePaths.ProfilesDir,
		profileName,
	); err != nil {
		return err
	}
	if err := addSnapshotIfExists(r.homePaths.ConfigFile, snapshots); err != nil {
		return fmt.Errorf("workspace: snapshot global config %q: %w", r.homePaths.ConfigFile, err)
	}
	globalMCP := filepath.Join(r.homePaths.HomeDir, compozyconfig.MCPJSONName)
	if err := addSnapshotIfExists(globalMCP, snapshots); err != nil {
		return fmt.Errorf("workspace: snapshot global MCP JSON %q: %w", r.homePaths.HomeDir, err)
	}
	if ws.RootDir == "" {
		if profileName != "" {
			for _, name := range []string{compozyconfig.ConfigName, compozyconfig.MCPJSONName} {
				if err := addSnapshotIfExists(
					filepath.Join(r.homePaths.ProfilesDir, profileName, name),
					snapshots,
				); err != nil {
					return err
				}
			}
		}
		return nil
	}
	workspaceConfig := filepath.Join(ws.RootDir, compozyconfig.DirName, compozyconfig.ConfigName)
	if err := addSnapshotIfExists(workspaceConfig, snapshots); err != nil {
		return fmt.Errorf("workspace: snapshot workspace config %q: %w", ws.RootDir, err)
	}
	if err := addDependencySnapshot(compozyconfig.WorkspaceDotEnvFile(ws.RootDir), snapshots); err != nil {
		return fmt.Errorf("workspace: snapshot workspace dotenv %q: %w", ws.RootDir, err)
	}
	workspaceMCP := filepath.Join(ws.RootDir, compozyconfig.DirName, compozyconfig.MCPJSONName)
	if err := addSnapshotIfExists(workspaceMCP, snapshots); err != nil {
		return fmt.Errorf("workspace: snapshot workspace MCP JSON %q: %w", ws.RootDir, err)
	}
	return r.addProfileDependencySnapshots(ws.RootDir, profileName, snapshots)
}

func (r *Resolver) addProfileDependencySnapshots(
	workspaceRoot string,
	profileName string,
	snapshots map[string]filesnap.Snapshot,
) error {
	trimmedProfile := strings.TrimSpace(profileName)
	if trimmedProfile == "" {
		return nil
	}
	profileRoot := filepath.Join(r.homePaths.ProfilesDir, trimmedProfile)
	workspaceProfileRoot := filepath.Join(
		workspaceRoot, compozyconfig.DirName, compozyconfig.ProfilesDirName, trimmedProfile,
	)
	for _, path := range []string{
		filepath.Join(profileRoot, compozyconfig.ConfigName),
		filepath.Join(profileRoot, compozyconfig.MCPJSONName),
		filepath.Join(workspaceProfileRoot, compozyconfig.ConfigName),
		filepath.Join(workspaceProfileRoot, compozyconfig.MCPJSONName),
	} {
		if err := addSnapshotIfExists(path, snapshots); err != nil {
			return fmt.Errorf("workspace: snapshot profile config dependency %q: %w", path, err)
		}
	}
	return nil
}

func canonicalWorkspaceSkillRoot(path string) string {
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) && filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	canonical, err := filepath.EvalSymlinks(path)
	if err == nil {
		return filepath.Clean(canonical)
	}
	absolute, absErr := filepath.Abs(path)
	if absErr == nil {
		return filepath.Clean(absolute)
	}
	return filepath.Clean(path)
}

// ValidatePersonalProfileRoot prevents personal resource layers from aliasing workspace data.
func ValidatePersonalProfileRoot(workspaceRoot, homeRoot, profilesRoot, profileName string) error {
	return NewProfileRootValidator(homeRoot, profilesRoot).Validate(workspaceRoot, profileName)
}

// ProfileRootValidator checks many workspace and profile pairs while it resolves each root once.
// Use one validator for one pass, because a later symlink change must be resolved again.
type ProfileRootValidator struct {
	homeRoot, profilesRoot string
	canonical              map[string]string
}

// NewProfileRootValidator returns a validator for one pass over the given home.
func NewProfileRootValidator(homeRoot, profilesRoot string) *ProfileRootValidator {
	return &ProfileRootValidator{homeRoot: homeRoot, profilesRoot: profilesRoot, canonical: make(map[string]string)}
}

// Validate refuses a personal profile root that resolves inside the registered workspace.
func (v *ProfileRootValidator) Validate(workspaceRoot, profileName string) error {
	trimmedName := strings.TrimSpace(profileName)
	if trimmedName == "" || strings.TrimSpace(workspaceRoot) == "" {
		return nil
	}
	personalRoot := filepath.Join(v.profilesRoot, trimmedName)
	canonicalWorkspaceRoot, err := v.canonicalize(workspaceRoot)
	if err != nil {
		return fmt.Errorf("workspace: canonicalize workspace root: %w", err)
	}
	canonicalHomeRoot, err := v.canonicalize(v.homeRoot)
	if err != nil {
		return fmt.Errorf("workspace: canonicalize home root: %w", err)
	}
	if canonicalWorkspaceRoot == canonicalHomeRoot {
		return nil
	}
	canonicalPersonalRoot, err := v.canonicalize(personalRoot)
	if err != nil {
		return fmt.Errorf("workspace: canonicalize personal profile root: %w", err)
	}
	contained, err := fileutil.PathWithinRoot(canonicalWorkspaceRoot, canonicalPersonalRoot)
	if err != nil {
		return fmt.Errorf("workspace: compare personal profile root with workspace: %w", err)
	}
	if contained {
		return fmt.Errorf(
			"workspace: personal profile resource root %q cannot be inside registered workspace %q",
			personalRoot,
			workspaceRoot,
		)
	}
	return nil
}

func (v *ProfileRootValidator) canonicalize(path string) (string, error) {
	if canonical, ok := v.canonical[path]; ok {
		return canonical, nil
	}
	canonical, err := fileutil.CanonicalPathWithExistingPrefix(path)
	if err != nil {
		return "", err
	}
	v.canonical[path] = canonical
	return canonical, nil
}

func scanAgentSource(
	root compozyconfig.WorkspaceDiscoveryRoot,
	snapshots map[string]filesnap.Snapshot,
	dst *[]agentCandidate,
) error {
	agentsDir := root.AgentsDir()
	if err := addSnapshotIfExists(agentsDir, snapshots); err != nil {
		return fmt.Errorf("workspace: snapshot agents directory %q: %w", agentsDir, err)
	}

	entries, err := os.ReadDir(agentsDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("workspace: read agents directory %q: %w", agentsDir, err)
	}

	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}

		agentDir := filepath.Join(agentsDir, entry.Name())
		agentPath := filepath.Join(agentsDir, entry.Name(), agentDefinitionFile)
		if err := addSnapshotIfExists(filepath.Join(agentDir, compozyconfig.MCPJSONName), snapshots); err != nil {
			return fmt.Errorf("workspace: snapshot agent MCP sidecar %q: %w", agentDir, err)
		}
		if err := addSnapshotIfExists(agentPath, snapshots); err != nil {
			return fmt.Errorf("workspace: snapshot agent definition %q: %w", agentPath, err)
		}
		if _, ok := snapshots[agentPath]; !ok {
			snapshots[agentPath] = filesnap.Snapshot{Size: -1}
			continue
		}
		if compozyconfig.IsReservedAgentName(entry.Name()) {
			*dst = append(*dst, agentCandidate{path: agentPath, source: root.Source})
			continue
		}
		if err := scanAgentCapabilityCatalog(agentDir, snapshots); err != nil {
			return err
		}

		*dst = append(*dst, agentCandidate{
			path:   agentPath,
			source: root.Source,
		})
	}

	return nil
}

func scanAgentCapabilityCatalog(agentDir string, snapshots map[string]filesnap.Snapshot) error {
	paths, err := compozyconfig.AgentCapabilityCatalogDependencyPaths(agentDir)
	if err != nil {
		return fmt.Errorf("workspace: enumerate agent capability catalog %q: %w", agentDir, err)
	}
	for _, path := range paths {
		if err := addDependencySnapshot(path, snapshots); err != nil {
			return fmt.Errorf("workspace: snapshot agent capability catalog %q: %w", path, err)
		}
	}
	return nil
}

func loadAgents(ctx context.Context, candidates []agentCandidate) ([]compozyconfig.AgentDef, []AgentDiagnostic, error) {
	if len(candidates) == 0 {
		return nil, nil, nil
	}

	agents := make([]compozyconfig.AgentDef, 0, len(candidates))
	diagnostics := make([]AgentDiagnostic, 0)
	seen := make(map[string]int, len(candidates))

	for _, candidate := range candidates {
		if err := checkContext(ctx); err != nil {
			return nil, nil, err
		}

		candidateName := filepath.Base(filepath.Dir(candidate.path))
		if compozyconfig.IsReservedAgentName(candidateName) {
			diagnostics = append(diagnostics, reservedAgentDiagnostic(candidate.path, candidateName))
			continue
		}

		agent, err := compozyconfig.LoadAgentDefFile(candidate.path)
		if err != nil {
			diagnostics = append(diagnostics, agentDiagnosticFromError(candidate.path, err))
			continue
		}
		if compozyconfig.IsReservedAgentName(agent.Name) {
			diagnostics = append(diagnostics, reservedAgentDiagnostic(candidate.path, agent.Name))
			continue
		}
		agent.SourceLayer = compozyconfig.AgentLayerName(candidate.source)

		if winnerIndex, ok := seen[agent.Name]; ok {
			agents[winnerIndex].ShadowedDefinitions = append(
				agents[winnerIndex].ShadowedDefinitions,
				compozyconfig.AgentDefinitionRef{Layer: agent.SourceLayer, Path: agent.SourcePath},
			)
			continue
		}

		seen[agent.Name] = len(agents)
		agents = append(agents, agent)
	}

	return agents, diagnostics, nil
}

const reservedAgentDiagnosticKind = "agent.name_reserved"

func reservedAgentDiagnostic(path string, name string) AgentDiagnostic {
	return AgentDiagnostic{
		Name:      name,
		Path:      filepath.Clean(path),
		ErrorKind: reservedAgentDiagnosticKind,
		Message:   fmt.Sprintf("workspace: skipped reserved agent %q definition %q", name, path),
	}
}

func agentDiagnosticFromError(path string, err error) AgentDiagnostic {
	return AgentDiagnostic{
		Name:      filepath.Base(filepath.Dir(path)),
		Path:      filepath.Clean(path),
		ErrorKind: agentDiagnosticKind(err),
		Message:   err.Error(),
	}
}

func agentDiagnosticKind(err error) string {
	switch {
	case errors.Is(err, compozyconfig.ErrMissingAgentFrontmatter):
		return "frontmatter.missing"
	case errors.Is(err, compozyconfig.ErrUnterminatedAgentFrontmatter):
		return "frontmatter.unterminated"
	case errors.Is(err, compozyconfig.ErrBOMAgentFrontmatter):
		return "frontmatter.bom"
	case errors.Is(err, compozyconfig.ErrInvalidAgentFrontmatterKey):
		return "frontmatter.invalid_key"
	default:
		return "frontmatter.invalid"
	}
}

func mergeSkillPaths(candidates []skillCandidate) []SkillPath {
	if len(candidates) == 0 {
		return nil
	}

	skills := make([]SkillPath, 0, len(candidates))
	type winner struct {
		index     int
		rootOrder int
	}
	winners := make(map[string]winner, len(candidates))

	for _, candidate := range candidates {
		current, exists := winners[candidate.name]
		if exists && current.rootOrder != candidate.rootOrder {
			continue
		}

		resolved := SkillPath{
			Name:   candidate.name,
			Dir:    candidate.dir,
			Source: candidate.source,
			layer:  candidate.layer,
		}
		if exists {
			skills[current.index] = resolved
			continue
		}

		winners[candidate.name] = winner{index: len(skills), rootOrder: candidate.rootOrder}
		skills = append(skills, resolved)
	}

	return skills
}

func addSnapshotIfExists(path string, snapshots map[string]filesnap.Snapshot) error {
	if strings.TrimSpace(path) == "" {
		return nil
	}

	snapshot, err := filesnap.FromPath(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}

	snapshots[path] = snapshot
	return nil
}

func addDependencySnapshot(path string, snapshots map[string]filesnap.Snapshot) error {
	normalized := strings.TrimSpace(path)
	if normalized == "" {
		return nil
	}

	snapshot, err := filesnap.FromPath(normalized)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			snapshots[normalized] = filesnap.Snapshot{Size: -1}
			return nil
		}
		return err
	}

	snapshots[normalized] = snapshot
	return nil
}
