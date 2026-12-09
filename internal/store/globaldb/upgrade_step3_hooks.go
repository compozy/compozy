package globaldb

import (
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/frontmatter"
)

type upgradeWorkspaceRootSpec struct {
	RootDir string
	AddDirs []string
}

type upgradeHookDeclEntry struct {
	Event   string `yaml:"event"   toml:"event"`
	Enabled *bool  `yaml:"enabled" toml:"enabled"`
}

// detectRetiredPreClaimHooks scans saved config.toml and AGENT.md files read-only across all hook
// catalog roots (global, profile, workspace, workspace-profile, and additional dirs) using proper
// TOML and YAML/TOML frontmatter parsing so Markdown body prose never produces false positives.
// It returns the total count of enabled task.run.pre_claim declarations and deduplicated source paths.
func detectRetiredPreClaimHooks(homeDir string, workspaces []upgradeWorkspaceRootSpec) (int, []string) {
	candidates := collectPreClaimHookCandidatePaths(homeDir, workspaces)
	seen := make(map[string]bool, len(candidates))
	matches := make([]string, 0)
	totalCount := 0
	for _, candidate := range candidates {
		clean := filepath.Clean(candidate)
		if seen[clean] {
			continue
		}
		seen[clean] = true
		// #nosec G304 -- candidate paths are derived from operator homeDir and registered workspace roots.
		data, err := os.ReadFile(clean)
		if err != nil {
			continue
		}
		if declCount := countRetiredPreClaimHookDeclarations(clean, data); declCount > 0 {
			totalCount += declCount
			matches = append(matches, clean)
		}
	}
	slices.Sort(matches)
	return totalCount, matches
}

func collectPreClaimHookCandidatePaths(homeDir string, workspaces []upgradeWorkspaceRootSpec) []string {
	homePaths := resolvePreClaimHomePaths(homeDir)
	profileNames := discoverProfileDirNames(homePaths.ProfilesDir)
	candidates := make([]string, 0, 8+len(workspaces)*4)
	agentDirs := make([]string, 0, 4+len(workspaces)*4)
	if homePaths.HomeDir != "" {
		candidates = append(candidates, filepath.Join(homePaths.HomeDir, compozyconfig.ConfigName))
		for _, profileName := range profileNames {
			candidates = append(
				candidates,
				filepath.Join(homePaths.ProfilesDir, profileName, compozyconfig.ConfigName),
			)
		}
		agentDirs = appendDiscoveryAgentDirs(agentDirs, "", nil, homePaths, profileNames)
	}
	for _, ws := range workspaces {
		candidates, agentDirs = appendWorkspaceHookCandidates(candidates, agentDirs, ws, homePaths, profileNames)
	}
	seenDirs := make(map[string]bool, len(agentDirs))
	for _, dir := range agentDirs {
		cleanDir := filepath.Clean(dir)
		if cleanDir == "" || cleanDir == "." || seenDirs[cleanDir] {
			continue
		}
		seenDirs[cleanDir] = true
		candidates = append(candidates, walkAgentMarkdownFiles(cleanDir)...)
	}
	return candidates
}

func resolvePreClaimHomePaths(homeDir string) compozyconfig.HomePaths {
	trimmed := strings.TrimSpace(homeDir)
	if trimmed == "" {
		return compozyconfig.HomePaths{}
	}
	if resolved, err := compozyconfig.ResolveHomePathsFrom(trimmed); err == nil {
		return resolved
	}
	return compozyconfig.HomePaths{
		HomeDir:     trimmed,
		ProfilesDir: filepath.Join(trimmed, compozyconfig.ProfilesDirName),
	}
}

func appendWorkspaceHookCandidates(
	candidates, agentDirs []string,
	ws upgradeWorkspaceRootSpec,
	homePaths compozyconfig.HomePaths,
	globalProfiles []string,
) ([]string, []string) {
	wsRoot := strings.TrimSpace(ws.RootDir)
	if wsRoot == "" {
		return candidates, agentDirs
	}
	candidates = append(candidates, filepath.Join(wsRoot, compozyconfig.DirName, compozyconfig.ConfigName))
	for _, addDir := range ws.AddDirs {
		if trimmed := strings.TrimSpace(addDir); trimmed != "" {
			candidates = append(candidates, filepath.Join(trimmed, compozyconfig.DirName, compozyconfig.ConfigName))
		}
	}
	wsProfiles := mergeUniqueStrings(
		globalProfiles,
		discoverProfileDirNames(filepath.Join(wsRoot, compozyconfig.DirName, compozyconfig.ProfilesDirName)),
	)
	for _, profileName := range wsProfiles {
		candidates = append(
			candidates,
			filepath.Join(
				wsRoot, compozyconfig.DirName, compozyconfig.ProfilesDirName,
				profileName, compozyconfig.ConfigName,
			),
		)
	}
	agentDirs = appendDiscoveryAgentDirs(agentDirs, wsRoot, ws.AddDirs, homePaths, wsProfiles)
	return candidates, agentDirs
}

func appendDiscoveryAgentDirs(
	agentDirs []string,
	wsRoot string,
	addDirs []string,
	homePaths compozyconfig.HomePaths,
	profiles []string,
) []string {
	for _, root := range compozyconfig.WorkspaceDiscoveryRoots(wsRoot, addDirs, homePaths, "") {
		agentDirs = append(agentDirs, root.AgentsDir())
	}
	for _, profileName := range profiles {
		for _, root := range compozyconfig.WorkspaceDiscoveryRoots(wsRoot, addDirs, homePaths, profileName) {
			agentDirs = append(agentDirs, root.AgentsDir())
		}
	}
	return agentDirs
}

func discoverProfileDirNames(profilesDir string) []string {
	if strings.TrimSpace(profilesDir) == "" {
		return nil
	}
	entries, err := os.ReadDir(profilesDir)
	if err != nil {
		return nil
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() && strings.TrimSpace(entry.Name()) != "" {
			names = append(names, entry.Name())
		}
	}
	return names
}

func mergeUniqueStrings(a, b []string) []string {
	seen := make(map[string]bool, len(a)+len(b))
	out := make([]string, 0, len(a)+len(b))
	for _, item := range a {
		if !seen[item] {
			seen[item] = true
			out = append(out, item)
		}
	}
	for _, item := range b {
		if !seen[item] {
			seen[item] = true
			out = append(out, item)
		}
	}
	return out
}

func walkAgentMarkdownFiles(root string) []string {
	var found []string
	if err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if !entry.IsDir() && strings.EqualFold(entry.Name(), "AGENT.md") {
			found = append(found, path)
		}
		return nil
	}); err != nil && !errors.Is(err, os.ErrNotExist) {
		slog.Warn("globaldb: scan agents directory for retired pre_claim hooks", "path", root, "error", err)
	}
	return found
}

func countRetiredPreClaimHookDeclarations(path string, data []byte) int {
	if strings.EqualFold(filepath.Base(path), "AGENT.md") {
		return countAgentFrontmatterRetiredPreClaimHooks(data)
	}
	return countConfigTOMLRetiredPreClaimHooks(data)
}

func countConfigTOMLRetiredPreClaimHooks(data []byte) int {
	var doc struct {
		Hooks struct {
			Declarations []upgradeHookDeclEntry `toml:"declarations"`
		} `toml:"hooks"`
	}
	if _, err := toml.Decode(string(data), &doc); err != nil {
		return 0
	}
	return countRetiredPreClaimHookDecls(doc.Hooks.Declarations)
}

func countAgentFrontmatterRetiredPreClaimHooks(data []byte) int {
	parts, err := frontmatter.Split(data)
	if err != nil {
		return 0
	}
	var doc struct {
		Hooks []upgradeHookDeclEntry `yaml:"hooks" toml:"hooks"`
	}
	if err := frontmatter.UnmarshalMetadata(parts.Metadata, &doc); err == nil {
		return countRetiredPreClaimHookDecls(doc.Hooks)
	}
	var tomlDoc struct {
		Hooks []upgradeHookDeclEntry `toml:"hooks"`
	}
	if _, err := toml.Decode(string(parts.Metadata), &tomlDoc); err != nil {
		return 0
	}
	return countRetiredPreClaimHookDecls(tomlDoc.Hooks)
}

func countRetiredPreClaimHookDecls(decls []upgradeHookDeclEntry) int {
	count := 0
	for _, decl := range decls {
		if decl.Enabled != nil && !*decl.Enabled {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(decl.Event), upgradeRetiredPreClaimEvent) {
			count++
		}
	}
	return count
}
