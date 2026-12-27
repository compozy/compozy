package daemon

import (
	"log/slog"
	"slices"
	"strings"
	"sync"

	compozyconfig "github.com/compozy/compozy/internal/config"
	hookspkg "github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/skills"
	"github.com/compozy/compozy/internal/store"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

// skillHookGate selects the skills whose hooks can run. It warns once for each skill definition that
// declares a hook and has no permission to run it.
type skillHookGate struct {
	mu      sync.Mutex
	logger  *slog.Logger
	allowed map[string]struct{}
	warned  map[string]struct{}
}

func newSkillHookGate(allowedMarketplaceHooks []string, logger *slog.Logger) *skillHookGate {
	return &skillHookGate{
		logger:  logger,
		allowed: marketplaceHookAllowlist(allowedMarketplaceHooks),
		warned:  make(map[string]struct{}),
	}
}

func (g *skillHookGate) allowedSkills(active []*skills.Skill, cfg *compozyconfig.Config) []*skills.Skill {
	allowed := make([]*skills.Skill, 0, len(active))
	for _, skill := range active {
		if skill == nil || len(skill.Hooks) == 0 {
			continue
		}
		switch skill.Source {
		case skills.SourceWorkspace, skills.SourceWorkspaceProfile, skills.SourceAdditional:
			filtered := *skill
			filtered.Hooks = cfg.ApprovedProjectHooks(skill.FilePath, skill.Hooks)
			skill = &filtered
			if len(skill.Hooks) == 0 {
				g.warnBlocked(skill)
				continue
			}
		}
		if !marketplaceHookAllowed(skill, g.allowed) {
			g.warnBlocked(skill)
			continue
		}
		allowed = append(allowed, skill)
	}
	return allowed
}

func (g *skillHookGate) warnBlocked(skill *skills.Skill) {
	source := skills.SkillSourceName(skill.Source)
	key := source + "\x00" + skill.Meta.Name + "\x00" + skill.FilePath
	g.mu.Lock()
	_, warned := g.warned[key]
	g.warned[key] = struct{}{}
	g.mu.Unlock()
	if warned || g.logger == nil {
		return
	}
	g.logger.Warn(
		"daemon: blocked skill hook",
		"skill_name", skill.Meta.Name,
		bootSourceKey, source,
		"path", skill.FilePath,
		"hook_count", len(skill.Hooks),
	)
}

// profileSkillHooks limits the hooks of a profile skill to the sessions of that profile.
func profileSkillHooks(skill *skills.Skill, resolved *workspacepkg.ResolvedWorkspace) []hookspkg.HookDecl {
	if skill.Source != skills.SourceProfile && skill.Source != skills.SourceWorkspaceProfile {
		return skill.Hooks
	}
	profileID := strings.TrimSpace(resolved.ProfileID)
	if profileID == "" {
		profileID = store.DefaultProfileID
	}
	decls := make([]hookspkg.HookDecl, 0, len(skill.Hooks))
	for _, decl := range skill.Hooks {
		decls = append(decls, decl.WithPlacement(profileID, decl.PlacementWorkspaces()))
	}
	return decls
}

func marketplaceHookAllowlist(values []string) map[string]struct{} {
	allowed := make(map[string]struct{}, len(values))
	for _, value := range values {
		trimmed := strings.TrimSpace(value)
		if trimmed == "" {
			continue
		}
		allowed[trimmed] = struct{}{}
	}

	return allowed
}

func marketplaceHookAllowed(skill *skills.Skill, allowedMarketplaceHooks map[string]struct{}) bool {
	if skill == nil {
		return false
	}

	switch skill.Source {
	case skills.SourceBundled, skills.SourceUser, skills.SourceAdditional, skills.SourceWorkspace:
		return true
	case skills.SourceProfile, skills.SourceWorkspaceProfile:
		return profileSkillHookAllowed(skill, allowedMarketplaceHooks)
	case skills.SourceMarketplace:
		return marketplaceHookConsented(skill.Provenance, allowedMarketplaceHooks)
	default:
		return false
	}
}

func marketplaceHookConsented(provenance *skills.Provenance, allowedMarketplaceHooks map[string]struct{}) bool {
	return slices.ContainsFunc(marketplaceHookConsentKeys(provenance), func(key string) bool {
		_, ok := allowedMarketplaceHooks[key]
		return ok
	})
}

func marketplaceHookConsentKeys(provenance *skills.Provenance) []string {
	if provenance == nil {
		return nil
	}

	keys := make([]string, 0, 3)
	if slug := strings.TrimSpace(provenance.Slug); slug != "" {
		keys = append(keys, slug)
		if registry := strings.TrimSpace(provenance.Registry); registry != "" {
			keys = append(keys, registry+":"+slug)
		}
	}
	if hash := strings.TrimSpace(provenance.Hash); hash != "" {
		keys = append(keys, hash)
	}

	return keys
}
