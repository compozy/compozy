package skills

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"sync"
)

// maxStaticWarnings bounds the warning identities that one registry keeps.
const maxStaticWarnings = 1024

// staticWarnings lowers a skill warning that the registry already logged. Each load pass finds the same static
// warning again, and only the first line needs attention.
type staticWarnings struct {
	mu   sync.Mutex
	seen map[string]struct{}
}

func (w *staticWarnings) level(first slog.Level, identity ...string) slog.Level {
	key := strings.Join(identity, "\x00")
	w.mu.Lock()
	defer w.mu.Unlock()
	if _, repeated := w.seen[key]; repeated {
		return slog.LevelDebug
	}
	if w.seen == nil || len(w.seen) >= maxStaticWarnings {
		w.seen = make(map[string]struct{})
	}
	w.seen[key] = struct{}{}
	return first
}

func (r *Registry) logWorkspaceSkillOverrides(
	globalSkills map[string]*Skill,
	workspaceSkills map[string]*Skill,
	workspaceID string,
) {
	if len(globalSkills) == 0 || len(workspaceSkills) == 0 {
		return
	}

	names := make([]string, 0, len(workspaceSkills))
	for name, skill := range workspaceSkills {
		if skill == nil {
			continue
		}
		if globalSkills[name] != nil {
			names = append(names, name)
		}
	}
	slices.Sort(names)

	for _, name := range names {
		r.logSkillOverride(globalSkills[name], workspaceSkills[name], workspaceID)
	}
}

func (r *Registry) logSkillOverride(existing *Skill, skill *Skill, workspaceID string) {
	if r == nil || r.logger == nil || existing == nil || skill == nil {
		return
	}

	oldSource, newSource := skillSourceName(existing.Source), skillSourceName(skill.Source)
	trimmedWorkspaceID := strings.TrimSpace(workspaceID)
	attrs := []any{
		"name", skill.Meta.Name,
		"old_source", oldSource,
		"new_source", newSource,
		"old_path", existing.FilePath,
		"new_path", skill.FilePath,
	}
	if trimmedWorkspaceID != "" {
		attrs = append(attrs, "workspace_id", trimmedWorkspaceID)
	}

	level := r.staticWarnings.level(slog.LevelWarn, "override",
		skill.Meta.Name, oldSource, newSource, existing.FilePath, skill.FilePath, trimmedWorkspaceID)
	r.logger.Log(context.Background(), level, "skills: overriding skill", attrs...)
}

func (r *Registry) overlaySkill(dst map[string]*Skill, skill *Skill) {
	if existing, ok := dst[skill.Meta.Name]; ok {
		r.logSkillOverride(existing, skill, "")
		skill.Diagnostics.ShadowedDefinitions = append(
			cloneSkillDefinitionRefs(skill.Diagnostics.ShadowedDefinitions),
			shadowDefinitionRefsForWinner(existing, r.now())...,
		)
	}

	dst[skill.Meta.Name] = skill
}

func appendSkillDiagnostic(dst *[]SkillDiagnostic, diagnostic SkillDiagnostic) {
	if dst == nil {
		return
	}
	*dst = append(*dst, cloneDiagnostic(diagnostic))
}

func (r *Registry) logVerificationWarnings(skill *Skill, warnings []Warning) {
	source := skillSourceName(skill.Source)
	for _, warning := range warnings {
		first := slog.LevelWarn
		if warning.Severity == SeverityInfo {
			first = slog.LevelInfo
		}
		severity := warningSeverityName(warning.Severity)
		level := r.staticWarnings.level(first, "verification",
			skill.Meta.Name, source, skill.FilePath, severity, warning.Pattern, warning.Message)
		r.logger.Log(
			context.Background(),
			level,
			"skills: verification warning",
			"name", skill.Meta.Name,
			"source", source,
			"path", skill.FilePath,
			"severity", severity,
			"pattern", warning.Pattern,
			"message", warning.Message,
		)
	}
}
