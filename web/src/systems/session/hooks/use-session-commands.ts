import { getLocale, type Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/session_actions";
import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { useQuery } from "@tanstack/react-query";

import type { SessionCommandPayload } from "../types";
import { sessionCommandsOptions } from "../lib/query-options";

export type SessionCommandMenuLane = "builtin" | "agent" | "skill";

export interface SessionCommandMenuItem {
  id: string;
  token: string;
  label: string;
  description?: string;
  lane: SessionCommandMenuLane;
  /** Daemon-reported source tier, surfaced for skill rows. */
  scope?: string;
  /**
   * Which folder convention contributed this skill, straight from the daemon
   * catalog. Empty for CompozyOS-native skills, which carry no label.
   */
  origin?: string;
  /**
   * Daemon availability for this session's current state. An unavailable command
   * stays listed and inert — hiding it would erase the reason it cannot run.
   */
  available: boolean;
  /** The daemon owns availability. Unknown explanations stay verbatim. */
  unavailableReason?: string;
}

export interface SessionCommandMenuSection {
  id: string;
  label: string;
  commands: readonly SessionCommandMenuItem[];
}

export interface SessionCommandMenuCatalog {
  standaloneSections: readonly SessionCommandMenuSection[];
  inlineSkills: readonly SessionCommandMenuItem[];
}

/**
 * Built-in and agent display names humanize to Title Case. Skill rows use their
 * canonical token so a namespaced collision stays distinguishable from its bare winner.
 */
function humanizeCommandLabel(displayName: string, lane: SessionCommandMenuLane): string {
  const bare = displayName.startsWith("/") ? displayName.slice(1) : displayName;
  if (lane === "skill") return bare;
  return bare
    .split(/[-_]/u)
    .map(part => (part.length > 0 ? part.charAt(0).toLocaleUpperCase() + part.slice(1) : part))
    .join(" ");
}

function commandMenuLane(lane: string): SessionCommandMenuLane | null {
  return lane === "builtin" || lane === "agent" || lane === "skill" ? lane : null;
}

// Match only built-in copy from the daemon catalog. Preserve custom and future descriptors.
const builtinCopy = [
  m.session_actions_question_hint,
  m.session_actions_goal_hint,
  m.session_actions_side_description,
  m.session_actions_goal_description,
  m.session_actions_worktree_description,
  m.session_actions_wait_turn,
  m.session_actions_resume_before_fork,
  m.session_actions_nested_side,
  m.session_actions_main_goal,
  m.session_actions_main_worktree,
];

function localizedBuiltin(command: SessionCommandPayload, locale: Locale): SessionCommandPayload {
  if (locale === "en" || command.lane !== "builtin") return command;
  function translate(text: string) {
    const match = builtinCopy.find(message => message({}, { locale: "en" }) === text);
    return match ? match({}, { locale }) : text;
  }
  return {
    ...command,
    ...(command.description ? { description: translate(command.description) } : {}),
    ...(command.input_hint ? { input_hint: translate(command.input_hint) } : {}),
    ...(command.unavailable_reason
      ? { unavailable_reason: translate(command.unavailable_reason) }
      : {}),
  };
}

function commandMenuItem(
  command: SessionCommandPayload,
  lane: SessionCommandMenuLane,
  locale: Locale
): SessionCommandMenuItem {
  const scope = command.source?.scope;
  const origin = command.source?.origin?.trim();
  const reason = command.unavailable_reason?.trim();
  const labelSource = lane === "skill" ? command.canonical_token : command.display_name;
  const builtinLabels = {
    "/goal": m.session_actions_goal_label,
    "/btw": m.session_actions_btw_label,
    "/side": m.session_actions_side_label,
  };
  const builtin =
    lane === "builtin" && Object.hasOwn(builtinLabels, labelSource)
      ? builtinLabels[labelSource as keyof typeof builtinLabels]
      : undefined;
  return {
    id: command.id,
    token: command.canonical_token,
    label: builtin ? builtin({}, { locale }) : humanizeCommandLabel(labelSource, lane),
    lane,
    available: command.available,
    ...(command.description ? { description: command.description } : {}),
    ...(scope ? { scope } : {}),
    ...(origin ? { origin } : {}),
    ...(reason ? { unavailableReason: reason } : {}),
  };
}

/** Finds one command by its canonical token ("/worktree") across every lane. */
export function findSessionCommand(
  catalog: SessionCommandMenuCatalog | undefined,
  token: string
): SessionCommandMenuItem | undefined {
  if (!catalog) return undefined;
  for (const section of catalog.standaloneSections) {
    const found = section.commands.find(command => command.token === token);
    if (found) return found;
  }
  return catalog.inlineSkills.find(command => command.token === token);
}

/** Projects the public daemon catalog into the assistant-ui menu contract without local policy. */
export function sessionCommandMenuCatalog(
  commands: readonly SessionCommandPayload[],
  locale = getLocale()
): SessionCommandMenuCatalog {
  const commandSections = [
    { id: "builtin", label: m.session_actions_built_in({}, { locale }) },
    { id: "agent", label: m.session_actions_agent({}, { locale }) },
    { id: "skill", label: m.session_actions_skills({}, { locale }) },
  ] as const;
  const standaloneByLane: Record<(typeof commandSections)[number]["id"], SessionCommandMenuItem[]> =
    {
      builtin: [],
      agent: [],
      skill: [],
    };
  const inlineSkills: SessionCommandMenuItem[] = [];

  for (const command of commands) {
    const lane = commandMenuLane(command.lane);
    if (lane === null) continue;
    const isStandalone = command.placements.includes("standalone");
    const isInlineSkill = lane === "skill" && command.placements.includes("inline");
    if (!isStandalone && !isInlineSkill) continue;

    const item = commandMenuItem(localizedBuiltin(command, locale), lane, locale);
    if (isStandalone) {
      standaloneByLane[lane].push(item);
    }
    if (isInlineSkill) {
      inlineSkills.push(item);
    }
  }

  const standaloneSections: SessionCommandMenuSection[] = [];
  for (const section of commandSections) {
    const sectionCommands = standaloneByLane[section.id];
    if (sectionCommands.length > 0) {
      standaloneSections.push({ ...section, commands: sectionCommands });
    }
  }
  return { standaloneSections, inlineSkills };
}

export function useSessionCommands(
  workspaceId: string,
  sessionId: string,
  options: { enabled?: boolean } = {}
) {
  const locale = useLocale();
  const query = useQuery({
    ...sessionCommandsOptions(workspaceId, sessionId, options.enabled, useCurrentComputerId()),
    select: response => sessionCommandMenuCatalog(response.commands, locale),
  });
  return {
    ...query,
    catalog: query.data,
  };
}

/** The command catalog, for surfaces that need lane, availability, and revision. */
export function useSessionCommandCatalog(
  workspaceId: string,
  sessionId: string,
  options: { enabled?: boolean } = {}
) {
  const locale = useLocale();
  return useQuery({
    ...sessionCommandsOptions(workspaceId, sessionId, options.enabled, useCurrentComputerId()),
    select: response =>
      locale === "en"
        ? response
        : {
            ...response,
            commands: response.commands.map(command => localizedBuiltin(command, locale)),
          },
  });
}
