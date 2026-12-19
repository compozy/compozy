import { formatUsd } from "./agent-daily-budget";
import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent";
/** What the agent's home derives from its definition, its places and its activity. */
import type { AgentAvatarState } from "@compozy/ui";

import { formatRelativeClock } from "./agent-time";
import { agentPauseShort, type AgentTeamPlace } from "./agent-team";
import type { AgentActivityPayload, AgentPayload } from "../types";

export const AGENT_PROFILE_PANELS = ["tools"] as const;
export type AgentProfilePanel = (typeof AGENT_PROFILE_PANELS)[number];

export const AGENT_EDITOR_PAGES = [
  "what-it-does",
  "check-ins",
  "memory",
  "where",
  "permissions",
] as const;
export type AgentEditorPage = (typeof AGENT_EDITOR_PAGES)[number];

export function agentCanResume(reason: AgentTeamPlace["pauseReason"]) {
  return reason !== "definition_missing" && reason !== "definition_not_always_on";
}

/** The freshest heartbeat across places, in plain words. */
export function agentLastCheckIn(places: readonly AgentTeamPlace[], now = Date.now()) {
  const stamps = places.flatMap(place => {
    const at = Date.parse(place.instance.last_wake_at);
    return Number.isNaN(at) ? [] : [at];
  });
  if (stamps.length === 0) return null;
  return formatRelativeClock(new Date(Math.max(...stamps)).toISOString(), now);
}

export function agentHeadline(input: {
  alwaysOn: boolean;
  active: number;
  places: readonly AgentTeamPlace[];
  state: AgentAvatarState;
}) {
  const { alwaysOn, active, places, state } = input;
  if (!alwaysOn)
    return state === "working"
      ? m.agent_active_running_now({ active })
      : m.agent_starts_when_you_ask();
  if (places.length === 0) return m.agent_waiting_for_its_first_project();
  const place = places.find(entry => entry.state === state);
  const where = place?.label ?? "";
  if (place?.instance.state === "paused" && state === "needs-you") {
    return m.agent_needs_you_in_where({ where });
  }
  if (state === "needs-you")
    return m.agent_value_in_where({ value: String(place?.now ?? m.agent_needs_you()), where });
  if (state === "working")
    return m.agent_value_in_where({ value: String(place?.now ?? m.agent_working()), where });
  if (state === "paused") {
    const stopped = places.filter(entry => entry.state === "paused");
    return stopped.length > 1
      ? m.agent_paused_in_length_projects({ length: stopped.length })
      : m.agent_paused_in_where({ where });
  }
  return (places.length === 1 ? m.agent_resting_projects_one : m.agent_resting_projects_many)({
    count: places.length.toLocaleString(getLocale()),
  });
}

const PLACE_ATTENTION: Partial<Record<AgentAvatarState, number>> = {
  "needs-you": 0,
  failed: 1,
  working: 2,
  paused: 3,
};

export function agentPlacesByAttention(places: readonly AgentTeamPlace[]) {
  return [...places].sort(
    (left, right) => (PLACE_ATTENTION[left.state] ?? 4) - (PLACE_ATTENTION[right.state] ?? 4)
  );
}

export function agentPlaceStatus(place: AgentTeamPlace) {
  if (place.pauseReason) return agentPauseShort(place.instance);
  if (place.instance.state === "paused") return m.agent_you_paused_it();
  if (place.now) return place.now;
  return place.state === "working" ? m.agent_working() : m.agent_resting_until_its_next_heartbeat();
}

export function agentPlaceTimes(place: AgentTeamPlace, now = Date.now()) {
  const last = formatRelativeClock(place.instance.last_wake_at, now);
  if (place.instance.state === "paused")
    return m.agent_last_checked_in_value({ value: String(last ?? m.agent_never()) });
  const next = formatRelativeClock(place.instance.next_wake_at, now);
  return `${last ? m.agent_checked_in_last({ last }) : m.agent_no_heartbeats_yet()}${next ? m.agent_next_next({ next }) : ""}`;
}

function dayLabel(day: string) {
  const date = new Date(`${day}T00:00:00Z`);
  if (Number.isNaN(date.getTime())) return day;
  return date.toLocaleDateString(getLocale(), { day: "numeric", month: "short", timeZone: "UTC" });
}

export interface AgentActivityView {
  days: { date: string; quiet: number; reported: number; needed: number }[];
  reports: number;
  perDay: number;
  empty: boolean;
}

export function agentActivityView(
  activity: AgentActivityPayload,
  window: number
): AgentActivityView {
  const rows = activity.reports_by_day.slice(-window);
  const days = rows.map(row => ({
    date: dayLabel(row.day),
    quiet: row.quiet,
    reported: row.told,
    needed: row.needed_you,
  }));
  const reports = rows.reduce((total, row) => total + row.told + row.needed_you, 0);
  const checks = rows.reduce((total, row) => total + row.quiet, 0);
  return {
    days,
    reports,
    perDay: rows.length > 0 ? Math.round(reports / rows.length) : 0,
    empty: reports + checks === 0,
  };
}

function compactCount(tokens: number) {
  const locale = getLocale();
  if (locale !== "en")
    return tokens.toLocaleString(locale, { notation: "compact", maximumFractionDigits: 1 });
  if (tokens >= 1_000_000) return `${(tokens / 1_000_000).toFixed(1)}M`;
  if (tokens >= 1_000) return `${Math.round(tokens / 1_000)}K`;
  return String(tokens);
}

function compactTokens(tokens: number) {
  return m.agent_compact_count_tokens({ compact_count: String(compactCount(tokens)) });
}

/**
 * Usage the daemon couldn't price reads in tokens. A zero estimate doesn't prove a plan: no
 * billing basis is on the wire, so it says only that no price is available, never "≈ $0.00".
 */
export function agentCostView(activity: AgentActivityPayload) {
  const rows = activity.cost_by_project;
  const usd = rows.reduce((total, row) => total + row.usd_estimate, 0);
  const tokens = rows.reduce((total, row) => total + row.tokens, 0);
  const unpriced = usd === 0 && tokens > 0;
  const total = unpriced ? tokens : usd;
  return {
    cost: unpriced ? compactTokens(tokens) : `≈ ${formatUsd(usd)}`,
    tokens: compactTokens(tokens),
    note: unpriced
      ? m.agent_no_price_available()
      : m.agent_compact_tokens_estimated({ compact_tokens: String(compactTokens(tokens)) }),
    projects: rows.map(row => {
      const amount = unpriced ? row.tokens : row.usd_estimate;
      return {
        id: row.workspace_id || row.scope,
        label: row.scope === "@user" ? m.agent_user() : row.scope,
        value: total > 0 ? amount / total : 0,
        // The headline says tokens; the narrow value column holds the count alone.
        formattedValue: unpriced ? compactCount(row.tokens) : formatUsd(row.usd_estimate),
      };
    }),
  };
}

export function agentToolsSummary(agent: Pick<AgentPayload, "tools" | "toolsets">) {
  const count = (agent.tools?.length ?? 0) + (agent.toolsets?.length ?? 0);
  if (count === 0) return m.agent_everything_its_allowed();
  return (count === 1 ? m.agent_tools_count_one : m.agent_tools_count_many)({
    count: count.toLocaleString(getLocale()),
  });
}

/** The first line of what it does, for the setup list. */
export function agentBehaviorSummary(agent: Pick<AgentPayload, "prompt">) {
  return (
    agent.prompt
      .split("\n")
      .find(line => line.trim() !== "")
      ?.trim() ?? m.agent_nothing_written_yet()
  );
}
