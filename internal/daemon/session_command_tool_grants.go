package daemon

import (
	"context"
	"fmt"
	"slices"

	commandpkg "github.com/compozy/compozy/internal/command"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/session"
	skillspkg "github.com/compozy/compozy/internal/skills"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

func (s *sessionCommandService) PlanPromptToolGrants(
	ctx context.Context, info *session.Info, agent compozyconfig.AgentDef, invocations []commandpkg.Invocation,
) (store.PromptToolGrantPlan, error) {
	var plan store.PromptToolGrantPlan
	if s.grantTools == nil || s.grantPolicy == nil ||
		!slices.ContainsFunc(invocations, func(inv commandpkg.Invocation) bool {
			return inv.Ref.Source.Kind == "extension"
		}) {
		return plan, nil
	}
	candidates, err := s.invokedCommandSkills(ctx, info, agent, invocations)
	if err != nil {
		return plan, err
	}
	scope := toolspkg.Scope{SessionID: info.ID, WorkspaceID: info.WorkspaceID, ProfileID: info.ProfileID}
	descriptors, err := s.grantTools(ctx, scope)
	if err != nil {
		return plan, err
	}
	for _, inv := range invocations {
		candidate, ok := candidates[inv.Ref.CommandID]
		if !ok || !sameSkillSource(inv.Ref.Source, candidate) || candidate.Skill.ExtensionPublisher == "" {
			continue
		}
		skill := candidate.Skill
		grants := matchingPromptToolGrants(
			skill.ExtensionPublisher, skill.Meta.Name, skill.Meta.AllowedTools, descriptors,
		)
		if len(grants) == 0 {
			continue
		}
		content, err := s.registry.LoadContent(ctx, skill)
		if err != nil {
			return plan, fmt.Errorf("daemon: load grant-bearing skill %q: %w", inv.Ref.CommandID, err)
		}
		if warning := firstCriticalSkillWarning(skillspkg.VerifyContent(content)); warning != nil {
			return plan, fmt.Errorf("daemon: verify grant-bearing skill %q: %s", inv.Ref.CommandID, warning.Message)
		}
		plan.Grants = append(plan.Grants, grants...)
		if plan.RestrictedCommand == "" {
			plan.RestrictedCommand = inv.Token
		}
	}
	if len(plan.Grants) == 0 {
		return plan, nil
	}
	restricted, err := s.grantPolicy.promptToolGrantRestricted(ctx, info)
	if !restricted {
		plan.RestrictedCommand = ""
	}
	return plan, err
}

func matchingPromptToolGrants(
	publisher, skill string, patterns []string, descriptors []toolspkg.Descriptor,
) []store.SessionToolGrant {
	var grants []store.SessionToolGrant
	for _, raw := range patterns {
		pattern, err := toolspkg.ParseToolPattern(raw)
		if err != nil || !slices.ContainsFunc(descriptors, func(d toolspkg.Descriptor) bool {
			return d.Source.Kind == toolspkg.SourceExtension && d.Source.Owner == publisher && pattern.Match(d.ID)
		}) {
			continue
		}
		grants = append(grants, store.SessionToolGrant{
			Publisher: publisher, Pattern: pattern.String(), Source: "skill:" + publisher + "/" + skill,
		})
	}
	return grants
}

func (r *nativeToolPolicyResolver) promptToolGrantRestricted(ctx context.Context, info *session.Info) (bool, error) {
	switch info.Type {
	case session.SessionTypeSpawned, session.SessionTypeCoordinator, session.SessionTypeTriage:
		return true, nil
	}
	var inputs toolspkg.PolicyInputs
	if err := r.applyInstanceToolPolicy(ctx, &inputs, info); err != nil {
		return false, err
	}
	if inputs.Session.Enforced {
		return true, nil
	}
	lineage := store.NormalizeSessionLineage(info.ID, info.Lineage)
	intent := store.DecodeIntent(lineage.PermissionPolicy, lineage.Kind, string(info.Type))
	return intent.ToolsMode == store.PermissionList, nil
}

func (s *sessionCommandService) InvalidateSessionToolGrants() {
	if s.invalidateGrantTools != nil {
		s.invalidateGrantTools()
	}
}
