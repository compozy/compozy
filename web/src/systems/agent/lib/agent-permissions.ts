import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent_editors";
import { Eye, Lock, PencilLine, ShieldCheck, Zap } from "@compozy/ui/icons";
import type { ComponentType } from "react";

import type { AgentPayload, CreateAgentParams } from "../types";

/** The five stored permission levels, in order of how much an agent may do unasked. */
export type AgentPermissionLevel = NonNullable<CreateAgentParams["agent"]["permissions"]>;

export interface AgentPermissionLevelOption {
  value: AgentPermissionLevel;
  label: string;
  description: string;
  icon: ComponentType<{ className?: string; size?: number }>;
}

/** One plain-language vocabulary for the five levels, shared by agents and Settings. */
const PERMISSION_LEVELS = [
  {
    value: "deny-all",
    label: m.agent_editors_ask_before_every_action,
    description: m.agent_editors_every_action_waits_for_your_approval,
    reach: m.agent_editors_reach_never,
    icon: Lock,
  },
  {
    value: "approve-reads",
    label: m.agent_editors_ask_before_changes,
    description: m.agent_editors_reading_is_automatic_changes_and_commands_still_ask,
    reach: m.agent_editors_reach_asks,
    icon: Eye,
  },
  {
    value: "approve-edits",
    label: m.agent_editors_accept_edits,
    description: m.agent_editors_edits_files_and_runs_its_own_coordination_commands,
    reach: m.agent_editors_reach_asks,
    icon: PencilLine,
  },
  {
    value: "auto",
    label: m.agent_editors_auto_review,
    description: m.agent_editors_the_providers_ai_reviewer_approves_routine_work_and,
    reach: m.agent_editors_reach_asks,
    icon: ShieldCheck,
  },
  {
    value: "approve-all",
    label: m.agent_editors_full_access,
    description: m.agent_editors_for_agents_you_trust,
    reach: m.agent_editors_reach_everywhere,
    icon: Zap,
  },
] as const;

/**
 * What an agent can reach at a level. The wider-access grant changes only the lower levels,
 * because Full access has no limit to remove. Null for a level that this version doesn't know.
 */
export function agentReachText(
  level: string | null | undefined,
  widerAccess: boolean,
  locale: Locale
): string | null {
  const known = PERMISSION_LEVELS.find(option => option.value === level?.trim());
  if (!known) return null;
  return widerAccess && known.value !== "approve-all"
    ? m.agent_editors_reach_wider({}, { locale })
    : known.reach({}, { locale });
}

/** `widerAccess` is the `workspace_access: unrestricted` grant of the agent. */
export function agentPermissionLevels(
  locale: Locale,
  {
    widerAccess = false,
    alwaysOn = false,
    noModel = false,
  }: {
    widerAccess?: boolean;
    alwaysOn?: boolean;
    noModel?: boolean;
  } = {}
): AgentPermissionLevelOption[] {
  return PERMISSION_LEVELS.map(({ value, icon, label, description }) => {
    const automaticReview = alwaysOn && value === "auto";
    const details = [
      agentReachText(value, widerAccess, locale),
      automaticReview ? m.agent_editors_policy_review({}, { locale }) : description({}, { locale }),
      automaticReview && noModel && m.agent_editors_policy_wait({}, { locale }),
    ];
    return {
      value,
      icon,
      label: label({}, { locale }),
      description: details.filter(Boolean).join(" "),
    };
  });
}

export const NEW_ALWAYS_ON_PERMISSION: AgentPermissionLevel = "auto";

/** What an always-on agent with no `permissions` runs at. */
export const ALWAYS_ON_DEFAULT_PERMISSION: AgentPermissionLevel = "approve-edits";

/** On-demand agents can leave the level to Settings by omitting `permissions`. */
export const followSettingsLabel = m.agent_editors_follow_settings;

const LEVEL_VALUES = new Set<string>(PERMISSION_LEVELS.map(level => level.value));

export function isAgentPermissionLevel(
  value: string | null | undefined
): value is AgentPermissionLevel {
  return Boolean(value && LEVEL_VALUES.has(value));
}

export function permissionLevelOption(
  value: string | null | undefined,
  locale: Locale
): AgentPermissionLevelOption | undefined {
  return agentPermissionLevels(locale).find(level => level.value === value?.trim());
}

/** Plain label for a stored permission value; unknown modes print as-is. */
export function permissionLabel(value: string | null | undefined, locale: Locale): string {
  const trimmed = value?.trim() ?? "";
  return permissionLevelOption(trimmed, locale)?.label ?? trimmed;
}

/** The level an agent effectively asks at, and whether it came from a default. */
export function agentPermissionSummary(
  agent: Pick<AgentPayload, "kind" | "permissions">,
  locale: Locale
): string {
  const stored = agent.permissions?.trim() ?? "";
  if (stored) return permissionLabel(stored, locale);
  return agent.kind === "always_on"
    ? permissionLabel(ALWAYS_ON_DEFAULT_PERMISSION, locale)
    : followSettingsLabel({}, { locale });
}

/** Why another page can't save until a level is picked on Permissions. */
export function permissionsBlockedMessage(
  legacy: string | null | undefined,
  locale: Locale = getLocale()
): string {
  const stored = legacy?.trim() ?? "";
  return stored
    ? m.agent_editors_its_permission_level_stored_isnt_one_compozyos_knows({ stored }, { locale })
    : m.agent_editors_this_agent_has_no_permission_level_yet_pick({}, { locale });
}
