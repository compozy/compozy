import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent";
import type { AgentAvatarAppearance, AgentAvatarState } from "@compozy/ui";

import { formatRelativeClock } from "./agent-time";
import type {
  AgentAppearancePayload,
  AgentInstancePauseReason,
  AgentInstancePayload,
} from "../types";

export const GLOBAL_SCOPE = "@user";

/** What the daemon resolves for an agent that saved no appearance. */
const DERIVED_APPEARANCE_COLOR = "#7c5cff";

export function agentScopeLabel(scope: string, locale: Locale = getLocale()) {
  return scope === GLOBAL_SCOPE ? m.agent_user({}, { locale }) : scope;
}

type CountedReason = "" | "fatigue" | "unattended";

const PAUSE_COPY = (
  locale: Locale
): Record<Exclude<AgentInstancePauseReason, CountedReason>, string> => ({
  get manual() {
    return m.agent_paused_by_you({}, { locale });
  },
  get daily_budget() {
    return m.agent_paused_by_its_daily_budget_review_todays_usage({}, { locale });
  },
  get daily_budget_recovery() {
    return m.agent_paused_because_todays_usage_ledger_could_not_be({}, { locale });
  },
  get definition_not_always_on() {
    return m.agent_paused_because_this_agent_is_no_longer_always({}, { locale });
  },
  get definition_missing() {
    return m.agent_paused_because_this_agents_definition_is_gone_its({}, { locale });
  },
});

export type AgentPauseFacts = Pick<
  AgentInstancePayload,
  "pause_reason" | "fatigue_limit" | "unattended_turn_limit" | "unattended_turns"
>;

/** The steps the brake counted: the limit the daemon applied, else the count it reached. */
export function agentUnattendedSteps({
  unattended_turn_limit: limit,
  unattended_turns: turns,
}: AgentPauseFacts) {
  return limit || turns || 0;
}

/** Standing check-in consent that waits for the operator; empty once approved or not needed. */
export function agentAuthorityCopy(
  instance: { authority_status?: string },
  locale: Locale = getLocale()
) {
  return instance.authority_status === "unapproved"
    ? m.agent_check_in_changes_need_your_approval({}, { locale })
    : "";
}

/** Why it's paused, with the limit the daemon applied. Empty when it isn't paused. */
export function agentPauseCopy(instance: AgentPauseFacts, locale: Locale = getLocale()) {
  const reason = instance.pause_reason;
  if (!reason) return "";
  if (reason === "fatigue")
    return m.agent_paused_after_fatigue_limit_failed_checks_in_a(
      {
        fatigue_limit: instance.fatigue_limit,
      },
      { locale }
    );
  if (reason === "unattended") {
    const steps = agentUnattendedSteps(instance);
    return steps
      ? m.agent_paused_after_steps_steps_without_you({ steps }, { locale })
      : m.agent_paused_after_many_steps_without_you({}, { locale });
  }
  return PAUSE_COPY(locale)[reason];
}

const WAKE_KIND = (locale: Locale): Record<string, string> => ({
  get check() {
    return m.agent_its_next_heartbeat({}, { locale });
  },
  get timer() {
    return m.agent_a_timer_it_set({}, { locale });
  },
  get terminal() {
    return m.agent_a_terminal_its_watching({}, { locale });
  },
  get pull_request() {
    return m.agent_a_pull_request_its_watching({}, { locale });
  },
  get session() {
    return m.agent_a_conversation_its_waiting_on({}, { locale });
  },
});

/** What wakes it next and when, as one line; null when nothing is scheduled. */
export function agentNextWakeLine(
  instance: Pick<AgentInstancePayload, "next_wake">,
  now = Date.now(),
  locale: Locale = getLocale()
) {
  const wake = instance.next_wake;
  if (!wake) return null;
  const what =
    wake.description.trim() ||
    WAKE_KIND(locale)[wake.kind] ||
    m.agent_something_its_waiting_on({}, { locale });
  const when = formatRelativeClock(wake.at, now, locale);
  return when ? `${what}, ${when}` : what;
}

/**
 * The always-on instance whose current main is this session, if any. The daemon's
 * `main_session_id` pointer is the always-on main flag; agent names never decide it.
 */
export function alwaysOnMainInstance(
  instances: readonly AgentInstancePayload[],
  sessionId: string
): AgentInstancePayload | undefined {
  if (!sessionId) return undefined;
  return instances.find(instance => instance.main_session_id === sessionId);
}

/** Keeps a link in the instance's own scope, whatever window it opens from. */
export function agentInstanceBinding(
  instance: Pick<AgentInstancePayload, "workspace_id" | "profile_name">
) {
  return {
    workspace: instance.workspace_id || GLOBAL_SCOPE,
    ...(instance.profile_name ? { profile: instance.profile_name } : {}),
  };
}

/** Paused by the brake, so Resume is the operator's to give. */
export function agentInstancePausedUnattended(
  instance: Pick<AgentInstancePayload, "state" | "pause_reason"> | undefined
) {
  return instance?.state === "paused" && instance.pause_reason === "unattended";
}

/** Its definition was deleted, so it has no agent page to open; only its session and Archive remain. */
export function agentInstanceDefinitionGone(instance: Pick<AgentInstancePayload, "pause_reason">) {
  return instance.pause_reason === "definition_missing";
}

/** These reasons resume only once the definition is back, so Resume stays disabled. */
export function agentInstanceResumeBlocked(instance: AgentInstancePayload) {
  return (
    instance.pause_reason === "definition_missing" ||
    instance.pause_reason === "definition_not_always_on"
  );
}

/**
 * The avatar's state. Attention leads, because a paused agent can still hold a failure report.
 * `waiting` means it's waiting on the operator, so it reads the same as needs-you.
 */
export function agentInstanceAvatarState(instance: AgentInstancePayload): AgentAvatarState {
  if (instance.needs_attention) return "needs-you";
  if (instance.state === "paused") return "paused";
  if (instance.state === "starting") return "starting";
  switch (instance.activity) {
    case "working":
      return "working";
    case "waiting":
      return "needs-you";
    case "failed":
      return "failed";
    case "idle":
      return "idle";
    default:
      return "unknown";
  }
}

const URGENCY: Record<AgentAvatarState, number> = {
  "needs-you": 0,
  failed: 1,
  working: 2,
  starting: 3,
  idle: 4,
  unknown: 5,
  paused: 6,
};

/** Anyone who needs the operator leads the row; ties keep the daemon's order. */
export function agentInstancesByUrgency(instances: readonly AgentInstancePayload[]) {
  return [...instances].sort(
    (a, b) => URGENCY[agentInstanceAvatarState(a)] - URGENCY[agentInstanceAvatarState(b)]
  );
}

/** Whether an instance holds a slot of `max_active_instances`. */
export function agentInstanceHoldsSlot(instance: Pick<AgentInstancePayload, "state">) {
  return instance.state === "active" || instance.state === "starting";
}

/** The destination profile's slots, as the daemon counts them. */
export interface AgentInstanceCapacity {
  limit: number;
  active: number;
  reached: boolean;
}

/** Nothing is blocked until the daemon has said so; its 429 stays the authority. */
export function agentInstanceCapacity(
  count: { limit: number; active: number } | undefined
): AgentInstanceCapacity {
  const { limit, active } = count ?? { limit: 0, active: 0 };
  return { limit, active, reached: limit > 0 && active >= limit };
}

export function agentLimitLine(
  { active, limit }: AgentInstanceCapacity,
  locale: Locale = getLocale()
) {
  return m.agent_active_of_limit_always_on_agents_are_active({ active, limit }, { locale });
}

/**
 * The wire block as `AgentAvatar` reads it. An agent that saved no appearance resolves to the
 * daemon's one fallback color; dropping it lets the seed pick the hue, so unsaved agents differ.
 */
export function agentAvatarAppearance(
  appearance: AgentAppearancePayload | null | undefined,
  name: string
): AgentAvatarAppearance {
  const color = appearance?.color;
  // Only `none` changes the mark; any other value keeps the plate.
  const background = appearance?.background === "none" ? { background: "none" as const } : {};
  if (appearance?.avatar === "icon" && appearance.icon) {
    return { avatar: "icon", icon: appearance.icon, color, ...background };
  }
  if (appearance?.avatar === "emoji" && appearance.emoji) {
    return { avatar: "emoji", emoji: appearance.emoji, color, ...background };
  }
  const seed = appearance?.seed || name;
  const derived = seed === name && color === DERIVED_APPEARANCE_COLOR;
  return {
    avatar: "generated",
    seed,
    generation: appearance?.generation,
    ...(color && !derived ? { color } : {}),
  };
}
