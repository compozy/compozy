package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/fileutil"
)

// AgentDefProblem is one agent definition that does not load.
type AgentDefProblem struct {
	Name string
	Path string
	Err  error
}

// LoadWorkspaceAgentDefs loads workspace-visible agents using project-profile,
// project, additional, profile, then global precedence. One invalid definition fails the load.
func LoadWorkspaceAgentDefs(
	rootDir string,
	additionalDirs []string,
	homePaths HomePaths,
	profileName string,
) ([]AgentDef, error) {
	agents, problems, err := DiscoverWorkspaceAgentDefs(rootDir, additionalDirs, homePaths, profileName)
	if err != nil {
		return nil, err
	}
	if len(problems) > 0 {
		return nil, problems[0].Err
	}
	return agents, nil
}

// DiscoverWorkspaceAgentDefs loads the valid agents with the precedence of LoadWorkspaceAgentDefs.
// It lists each invalid definition as a problem. An unreadable agents directory is an error,
// because the agents in it are then unknown.
func DiscoverWorkspaceAgentDefs(
	rootDir string,
	additionalDirs []string,
	homePaths HomePaths,
	profileName string,
) ([]AgentDef, []AgentDefProblem, error) {
	profileName = strings.TrimSpace(profileName)
	if profileName != "" {
		if err := ValidateResourceProfileName(profileName); err != nil {
			return nil, nil, err
		}
	}
	roots := WorkspaceDiscoveryRoots(rootDir, additionalDirs, homePaths, profileName)
	if len(roots) == 0 {
		return nil, nil, nil
	}

	agents := make([]AgentDef, 0)
	var problems []AgentDefProblem
	seen := make(map[string]int)
	for _, root := range roots {
		loaded, invalid, err := loadAgentDefsFromRoot(root)
		if err != nil {
			return nil, nil, err
		}
		problems = append(problems, invalid...)
		for _, agent := range loaded {
			agent.SourceLayer = AgentLayerName(root.Source)
			if winnerIndex, ok := seen[agent.Name]; ok {
				agents[winnerIndex].ShadowedDefinitions = append(
					agents[winnerIndex].ShadowedDefinitions,
					AgentDefinitionRef{Layer: agent.SourceLayer, Path: agent.SourcePath},
				)
				continue
			}
			seen[agent.Name] = len(agents)
			agents = append(agents, agent)
		}
	}

	return agents, problems, nil
}

func loadAgentDefsFromRoot(root WorkspaceDiscoveryRoot) (agents []AgentDef, problems []AgentDefProblem, err error) {
	dirPath := root.AgentsDir()
	directory, err := fileutil.OpenDirectory(dirPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil, nil
		}
		return nil, nil, fmt.Errorf("read agents directory %q: %w", dirPath, err)
	}
	defer func() {
		if closeErr := directory.Close(); closeErr != nil {
			agents, problems = nil, nil
			err = errors.Join(err, fmt.Errorf("close agents directory %q: %w", dirPath, closeErr))
		}
	}()

	names, err := directory.ReadDir()
	if err != nil {
		return nil, nil, fmt.Errorf("read agents directory %q: %w", dirPath, err)
	}
	slices.Sort(names)

	agents = make([]AgentDef, 0, len(names))
	for _, name := range names {
		if IsReservedAgentName(name) {
			continue
		}
		agentPath := filepath.Join(dirPath, name, agentDefName)
		agent, found, loadErr := loadNamedAgentDef(directory, name, agentPath)
		if loadErr != nil {
			problems = append(problems, AgentDefProblem{
				Name: NormalizeAgentName(name), Path: agentPath, Err: loadErr,
			})
			continue
		}
		if found {
			agents = append(agents, agent)
		}
	}

	return agents, problems, nil
}

func loadNamedAgentDef(
	agentsDirectory *fileutil.Directory,
	name string,
	agentPath string,
) (agent AgentDef, found bool, err error) {
	agentDirectory, err := agentsDirectory.OpenDirectory(name)
	if errors.Is(err, fileutil.ErrNotDirectory) || errors.Is(err, os.ErrNotExist) {
		return AgentDef{}, false, nil
	}
	if err != nil {
		return AgentDef{}, false, fmt.Errorf("open agent directory %q: %w", filepath.Dir(agentPath), err)
	}
	defer func() {
		if closeErr := agentDirectory.Close(); closeErr != nil {
			agent, found = AgentDef{}, false
			err = errors.Join(err, fmt.Errorf("close agent directory %q: %w", filepath.Dir(agentPath), closeErr))
		}
	}()

	agent, err = loadAgentDefFromDirectory(agentDirectory, agentDefName, agentPath)
	if errors.Is(err, os.ErrNotExist) {
		return AgentDef{}, false, nil
	}
	if err != nil {
		return AgentDef{}, false, err
	}
	if target := NormalizeAgentName(name); agent.Name != target {
		return AgentDef{}, false, fmt.Errorf(
			"agent file %q defines name %q, expected %q", agentPath, agent.Name, target,
		)
	}
	return agent, true, nil
}
