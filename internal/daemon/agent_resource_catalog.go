package daemon

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/resources"
	"github.com/compozy/compozy/internal/session"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

var _ core.AgentCatalog = (*resourceAgentCatalog)(nil)

func (c *resourceAgentCatalog) ListAgents(ctx context.Context) ([]core.AgentCatalogEntry, error) {
	if ctx == nil {
		return nil, errors.New("daemon: list agent catalog context is required")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if c == nil || c.catalog == nil {
		return nil, nil
	}
	return c.agentEntriesForWorkspace(nil), nil
}

func (c *resourceAgentCatalog) ListAgentsForWorkspace(
	ctx context.Context,
	resolved *workspacepkg.ResolvedWorkspace,
) ([]core.AgentCatalogEntry, error) {
	if ctx == nil {
		return nil, errors.New("daemon: list workspace agent catalog context is required")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if resolved == nil {
		return nil, errors.New("daemon: resolved workspace is required to list agent catalog")
	}
	if c == nil || c.catalog == nil {
		return nil, nil
	}
	return c.agentEntriesForWorkspace(resolved), nil
}

func (c *resourceAgentCatalog) GetAgent(ctx context.Context, name string) (core.AgentCatalogEntry, error) {
	if ctx == nil {
		return core.AgentCatalogEntry{}, errors.New("daemon: get agent catalog context is required")
	}
	if err := ctx.Err(); err != nil {
		return core.AgentCatalogEntry{}, err
	}
	target := strings.TrimSpace(name)
	if target == "" {
		return core.AgentCatalogEntry{}, errors.New("agent name is required")
	}
	lens := agentCatalogLensFor(nil)
	record, ok := c.lookupAgentRecord(target, lens)
	if !ok {
		return core.AgentCatalogEntry{}, fmt.Errorf("%w: %s", os.ErrNotExist, target)
	}
	return lens.catalogEntry(&record, nil), nil
}

func (l agentCatalogLens) catalogEntry(
	record *resources.Record[compozyconfig.AgentDef], userSources map[string]bool,
) core.AgentCatalogEntry {
	workspaceID, workspaceScoped := l.entryScope(record.Scope)
	origin := contract.AgentOriginGlobal
	if workspaceScoped {
		origin = contract.AgentOriginWorkspace
	}
	return core.AgentCatalogEntry{
		MemoryOrigin: l.memoryOrigin(record, userSources), Def: record.Spec,
		Origin: origin, WorkspaceID: workspaceID,
		PackageOwned: record.Owner.Kind.Normalize() == extensionResourceOwnerKind,
	}
}

func (c *resourceAgentCatalog) agentEntriesForWorkspace(
	resolved *workspacepkg.ResolvedWorkspace,
) []core.AgentCatalogEntry {
	if c == nil || c.catalog == nil {
		return nil
	}
	lens := agentCatalogLensFor(resolved)
	c.catalog.mu.RLock()
	defer c.catalog.mu.RUnlock()
	records := c.catalog.records
	type candidate struct {
		index int
		rank  int
	}
	// Compare source keys only for visible definitions with equal precedence.
	winners := make(map[string]candidate)
	for index := range records {
		record := &records[index]
		rank, visible := lens.rank(record.Scope)
		if !visible {
			continue
		}
		name := strings.TrimSpace(record.Spec.Name)
		if name == "" {
			continue
		}
		if current, ok := winners[name]; ok && (current.rank > rank ||
			current.rank == rank && agentRecordSortKey(records[current.index]) >= agentRecordSortKey(*record)) {
			continue
		}
		winners[name] = candidate{index: index, rank: rank}
	}
	var sources map[string]bool
	if lens.workspaceID != "" {
		sources = lens.userAgentSources(records)
	}
	names := make([]string, 0, len(winners))
	for name := range winners {
		names = append(names, name)
	}
	slices.Sort(names)
	entries := make([]core.AgentCatalogEntry, 0, len(names))
	for _, name := range names {
		record := c.catalog.cloneRecord(records[winners[name].index])
		entries = append(entries, lens.catalogEntry(&record, sources))
	}
	return entries
}

var _ session.AgentCatalogResolver = (*resourceAgentCatalog)(nil)

// ListAgentDefinitions enumerates scoped agents with the same catalog precedence as target resolution.
func (c *resourceAgentCatalog) ListAgentDefinitions(
	resolved *workspacepkg.ResolvedWorkspace,
) []compozyconfig.AgentDef {
	merged := make(map[string]compozyconfig.AgentDef)
	if resolved != nil {
		for _, agent := range resolved.Agents {
			merged[agent.Name] = cloneAgentDef(agent)
		}
	}
	entries := c.agentEntriesForWorkspace(resolved)
	for i := range entries {
		entry := &entries[i]
		merged[entry.Def.Name] = entry.Def
	}
	agents := make([]compozyconfig.AgentDef, 0, len(merged))
	for _, agent := range merged {
		agents = append(agents, agent)
	}
	slices.SortFunc(agents, func(a, b compozyconfig.AgentDef) int { return strings.Compare(a.Name, b.Name) })
	return agents
}
