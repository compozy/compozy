package skills

import (
	"slices"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
)

func (r *Registry) applyDisabled(skill *Skill, disabledSkills []string) {
	if skill == nil {
		return
	}

	for _, disabled := range disabledSkills {
		if strings.TrimSpace(disabled) == skill.Meta.Name {
			skill.Enabled = false
			return
		}
	}
}

func addDisabledSkill(disabled []string, name string) []string {
	for _, existing := range disabled {
		if strings.TrimSpace(existing) == name {
			return disabled
		}
	}
	return append(disabled, name)
}

func removeDisabledSkill(disabled []string, name string) []string {
	if len(disabled) == 0 {
		return nil
	}

	filtered := make([]string, 0, len(disabled))
	for _, existing := range disabled {
		if strings.TrimSpace(existing) == name {
			continue
		}
		filtered = append(filtered, existing)
	}
	if len(filtered) == 0 {
		return nil
	}
	return filtered
}

func setDisabledSkill(disabled []string, name string, enabled bool) []string {
	if enabled {
		return removeDisabledSkill(disabled, name)
	}
	return addDisabledSkill(disabled, name)
}

func (r *Registry) globalDisabledSkillsSnapshot() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()

	return slices.Clone(r.cfg.DisabledSkills)
}

// InstalledGlobalPolicy returns the profile-free base the last committed generation installed: the
// disabled-skill list and the global skill roots it published. A caller that owns the global base
// compares it against this snapshot to decide whether the registry still carries that base. The
// in-memory skill toggle does not write it, so a runtime toggle cannot make it drift.
func (r *Registry) InstalledGlobalPolicy() (disabledSkills []string, roots []compozyconfig.SkillRootSpec) {
	if r == nil {
		return nil, nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()

	installedDisabled := slices.Clone(r.appliedBase.DisabledSkills)
	installedRoots := append([]compozyconfig.SkillRootSpec(nil), r.appliedBase.GlobalSkillRoots...)
	return installedDisabled, installedRoots
}
