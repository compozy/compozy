package skills

import (
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

// profileSkillsEnabled reports whether the scope's own configuration layer enables skills.
//
// The shared registry outlives one profile: it serves every workspace and session, whatever
// profile they belong to. So the registry itself is created from the profile-free base, and a
// profile's `skills.enabled = false` reaches only the scopes resolved under that profile. This
// keeps one profile from stripping the skills of every other profile.
//
// A scope that carries no configuration layer of its own inherits the installation-wide switch
// the profile-free base declares: an absent layer never turns skills off on its own, but it also
// never turns them on against the installation's choice. The switch therefore keeps its effect
// even when another scope enabled skills and the registry exists for it.
func (r *Registry) profileSkillsEnabled(resolved *workspacepkg.ResolvedWorkspace) bool {
	if resolved == nil {
		return r.globalSkillsEnabled()
	}
	skills := resolved.Config.Skills
	if !skills.SkillsLoaded() {
		return r.globalSkillsEnabled()
	}
	return skills.Enabled
}

// globalSkillsEnabled reports the installation-wide skills switch the registry was built with.
// A registry that was not told the choice keeps the skills a scope without its own layer had
// before, so an absent switch never turns skills off.
func (r *Registry) globalSkillsEnabled() bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.cfg.SkillsEnabled == nil {
		return true
	}
	return *r.cfg.SkillsEnabled
}

// applyProfileSkillsScope marks every skill disabled for the scopes whose own configuration
// layer turned skills off.
//
// The disabled state is what the catalog and the command projections read, so the scope keeps
// its skills listed as disabled instead of losing them: an operator still sees what exists,
// and the scopes of every other profile keep their skills enabled.
func (r *Registry) applyProfileSkillsScope(
	skills []*Skill,
	resolved *workspacepkg.ResolvedWorkspace,
) []*Skill {
	if !r.profileSkillsEnabled(resolved) {
		applyDisabledSkillList(skills, allSkillNames(skills))
	}
	return skills
}

// allSkillNames returns the names of every skill in the list, so a scope that turned skills off
// can disable all of them at once.
func allSkillNames(skills []*Skill) []string {
	names := make([]string, 0, len(skills))
	for _, skill := range skills {
		if skill == nil {
			continue
		}
		name := skill.Meta.Name
		if name == "" {
			continue
		}
		names = append(names, name)
	}
	return names
}
