package situation

import (
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
)

func (s *Service) provenance() contract.AgentContextProvenancePayload {
	return contract.AgentContextProvenancePayload{
		GeneratedAt: s.now().UTC(),
		Source:      ProvenanceSource,
	}
}

// clock reports the user's zone and local time; an unloadable zone falls back to UTC.
func (s *Service) clock() *contract.AgentClockPayload {
	if s == nil || s.timezone == nil {
		return nil
	}
	name := strings.TrimSpace(s.timezone())
	location, err := time.LoadLocation(name)
	if name == "" || err != nil {
		name, location = "UTC", time.UTC
	}
	now := s.now().In(location)
	return &contract.AgentClockPayload{
		Timezone:  name,
		UTCOffset: now.Format("-07:00"),
		Now:       now.Format(time.RFC3339),
	}
}

func (s *Service) limit() int {
	if s == nil || s.sectionLimit <= 0 {
		return DefaultSectionLimit
	}
	return s.sectionLimit
}

func (s *Service) workspaceResolverValue() WorkspaceResolver {
	if s == nil {
		return nil
	}
	if s.workspaceResolverFunc != nil {
		return s.workspaceResolverFunc()
	}
	return s.workspaceResolver
}

func (s *Service) agentResolverValue() AgentResolver {
	if s == nil {
		return nil
	}
	if s.agentResolverFunc != nil {
		return s.agentResolverFunc()
	}
	return s.agentResolver
}

func (s *Service) skillRegistryValue() SkillRegistry {
	if s == nil {
		return nil
	}
	if s.skillRegistryFunc != nil {
		return s.skillRegistryFunc()
	}
	return s.skillRegistry
}

func (s *Service) executionStoreValue() ExecutionStore {
	if s == nil {
		return nil
	}
	if s.executionStoreFunc != nil {
		return s.executionStoreFunc()
	}
	return s.executionStore
}

func (s *Service) soulSnapshotsValue() SoulSnapshotStore {
	if s == nil {
		return nil
	}
	if s.soulSnapshotsFunc != nil {
		return s.soulSnapshotsFunc()
	}
	return s.soulSnapshots
}

func (s *Service) spawnAllowanceValue() SpawnAllowanceResolver {
	if s == nil {
		return nil
	}
	if s.spawnAllowanceFunc != nil {
		return s.spawnAllowanceFunc()
	}
	return s.spawnAllowance
}
