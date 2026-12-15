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
// A scope that carries no configuration layer of its own inherits the shared base, so the
// answer is true there: an absent layer never turns skills off for the installation.
func profileSkillsEnabled(resolved *workspacepkg.ResolvedWorkspace) bool {
	if resolved == nil {
		return true
	}
	skills := resolved.Config.Skills
	if !skills.SkillsLoaded() {
		return true
	}
	return skills.Enabled
}

// applyProfileSkillsScope marks every skill disabled for the scopes whose own configuration
// layer turned skills off.
//
// The disabled state is what the catalog and the command projections read, so the scope keeps
// its skills listed as disabled instead of losing them: an operator still sees what exists,
// and the scopes of every other profile keep their skills enabled.
func applyProfileSkillsScope(skills []*Skill, resolved *workspacepkg.ResolvedWorkspace) []*Skill {
	if !profileSkillsEnabled(resolved) {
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
