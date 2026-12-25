package daemon

import "github.com/compozy/compozy/internal/skills"

// profileSkillHookAllowed applies the marketplace restriction to a skill in the folder of a profile. The
// registry keeps the marketplace record of a skill only in the personal skill folder, so a copy in a profile
// looks like a skill that the operator wrote. The record beside the skill decides here.
func profileSkillHookAllowed(skill *skills.Skill, allowedMarketplaceHooks map[string]struct{}) bool {
	if skill == nil {
		return false
	}
	if len(skill.Hooks) == 0 {
		return true
	}
	installed, err := skills.HasSidecar(skill.Dir)
	if err != nil {
		return false
	}
	if !installed {
		return true
	}
	provenance, err := skills.ReadSidecar(skill.Dir)
	if err != nil || !marketplaceHookConsented(provenance, allowedMarketplaceHooks) {
		return false
	}
	return skills.VerifyHash(skill.Dir, provenance) == nil
}
