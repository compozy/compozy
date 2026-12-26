import { useWindowQuery } from "@/hooks/use-window-query";

import {
  skillContentOptions,
  skillDetailOptions,
  skillShadowsOptions,
  skillsListOptions,
} from "@/systems/skill/lib/query-options";

export function useSkills(workspace: string, enabled = true, profile?: string) {
  return useWindowQuery(skillsListOptions(workspace, enabled, profile));
}

export function useSkill(name: string, workspace: string, profile?: string) {
  return useWindowQuery(skillDetailOptions(name, workspace, profile));
}

export function useSkillContent(
  name: string,
  workspace: string,
  enabled = false,
  profile?: string
) {
  return useWindowQuery(skillContentOptions(name, workspace, enabled, profile));
}

export function useSkillShadows(name: string, workspace: string, profile?: string) {
  return useWindowQuery(skillShadowsOptions(name, workspace, profile));
}
