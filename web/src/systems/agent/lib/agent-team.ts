/** The Agents page's view model: one member per definition, each with the places it works. */
import { addDays, differenceInCalendarDays, parseISO } from "date-fns";

import type {
  AgentAvatarAppearance,
  AgentAvatarState,
  Filter,
  FilterFieldsConfig,
  StatusDotTone,
} from "@compozy/ui";

import type {
  AgentActivityPayload,
  AgentInstancePauseReason,
  AgentInstancePayload,
  AgentPayload,
  AgentTeamItem,
} from "../types";
import { agentAppearanceFromPayload } from "./agent-appearance";
import { formatAgentOwner, isAgentReadOnly } from "./agent-ownership";
import {
  GLOBAL_SCOPE,
  agentInstanceAvatarState,
  agentScopeLabel,
  agentUnattendedSteps,
  type AgentPauseFacts,
} from "./agent-instance";
import { formatRelativeClock } from "./agent-time";

export type AgentTeamFocus = "all" | "needs-you" | "working" | "paused";

export interface AgentTeamPlace {
  instance: AgentInstancePayload;
  /** A workspace id, or `@user`. */
  scope: string;
  label: string;
  state: AgentAvatarState;
  pauseReason?: Exclude<AgentInstancePauseReason, "">;
  now?: string;
}

export interface AgentTeamMember {
  key: string;
  name: string;
  label: string;
  description: string;
  kind: "always_on" | "on_demand";
  provider: string | null;
  appearance: AgentAvatarAppearance;
  agent: AgentPayload;
  places: readonly AgentTeamPlace[];
  /** Scope ids the definition resolves in. */
  scopes: readonly string[];
  /** Separates two definitions that share a name. */
  origin?: string;
  owner?: string;
  invalid: boolean;
  active: number;
  /** Every session it has run; absent when metrics didn't answer. */
  sessions?: number;
  lastActivityAt?: string | null;
}

export const AGENT_STATE_DOT: Partial<Record<AgentAvatarState, StatusDotTone>> = {
  working: "success",
  "needs-you": "attn",
  failed: "destructive",
  paused: "faint",
  idle: "faint",
  starting: "faint",
};

/** Why it stopped, the way you'd say it to a colleague. */
type CountedReason = "" | "fatigue" | "unattended";

const PAUSE_PLAIN: Record<Exclude<AgentInstancePauseReason, CountedReason>, string> = {
  manual: "You paused it.",
  daily_budget:
    "Its daily budget is holding the next automatic turn. Review today's usage and limits.",
  daily_budget_recovery: "Its daily usage ledger could not be verified. It needs your review.",
  definition_not_always_on: "It was changed to on-demand, so it can't be always-on here anymore.",
  definition_missing: "Its setup was deleted, so it can't come back. Its memory is kept.",
};

/** The same reason, short enough for a card. */
const PAUSE_SHORT: Record<Exclude<AgentInstancePauseReason, CountedReason>, string> = {
  manual: "You paused it",
  daily_budget: "Daily budget needs review",
  daily_budget_recovery: "Daily spend record needs review",
  definition_not_always_on: "Now on-demand, so it can't be always-on",
  definition_missing: "Its setup was deleted",
};

export function agentPausePlain(instance: AgentPauseFacts) {
  const reason = instance.pause_reason;
  if (!reason) return "";
  if (reason === "fatigue") {
    return `It stopped itself after ${instance.fatigue_limit} heartbeats in a row went wrong.`;
  }
  if (reason === "unattended") {
    const steps = agentUnattendedSteps(instance);
    return steps ? `It took ${steps} steps without you.` : "It took many steps without you.";
  }
  return PAUSE_PLAIN[reason];
}

export function agentPauseShort(instance: AgentPauseFacts) {
  const reason = instance.pause_reason;
  if (!reason) return "";
  if (reason === "fatigue") return `Stopped after ${instance.fatigue_limit} failed heartbeats`;
  if (reason === "unattended") {
    const steps = agentUnattendedSteps(instance);
    return steps ? `Took ${steps} steps without you` : "Took many steps without you";
  }
  return PAUSE_SHORT[reason];
}

const STATE_ORDER: readonly AgentAvatarState[] = [
  "needs-you",
  "failed",
  "working",
  "paused",
  "starting",
];

/** Where a definition can start: a user-level one anywhere, any other only where it resolves. */
export function agentAddablePlaces<T extends { id: string }>(
  places: readonly T[],
  scopes: readonly string[]
) {
  const resolved = new Set(scopes);
  if (resolved.has(GLOBAL_SCOPE)) return [...places];
  return places.filter(place => resolved.has(place.id));
}

/** The state that speaks for an agent across all the places it works. */
export function agentOverallState(
  member: Pick<AgentTeamMember, "active" | "kind" | "places">
): AgentAvatarState {
  if (member.kind === "on_demand" && member.places.length === 0) {
    return member.active > 0 ? "working" : "idle";
  }
  const states = member.places.map(place => place.state);
  return STATE_ORDER.find(state => states.includes(state)) ?? "idle";
}

export function agentPlaceFromInstance(
  instance: AgentInstancePayload,
  names: ReadonlyMap<string, string>
): AgentTeamPlace {
  const scope = instance.workspace_id || GLOBAL_SCOPE;
  return {
    instance,
    scope,
    label:
      scope === GLOBAL_SCOPE ? "Global" : (names.get(scope) ?? agentScopeLabel(instance.scope)),
    state: agentInstanceAvatarState(instance),
    ...(instance.pause_reason ? { pauseReason: instance.pause_reason } : {}),
    ...(instance.now ? { now: instance.now } : {}),
  };
}

function memberFromItem(
  item: AgentTeamItem,
  places: readonly AgentTeamPlace[],
  names: ReadonlyMap<string, string>,
  shared: boolean
): AgentTeamMember {
  const agent = item.agent;
  const firstScope = item.scopes[0];
  return {
    key: `${item.name}\u0000${item.definition_digest}`,
    name: item.name,
    label: item.label,
    description: agent.description ?? "",
    kind: item.kind === "always_on" ? "always_on" : "on_demand",
    provider: agent.provider || null,
    appearance: agentAppearanceFromPayload(agent.resolved_appearance, item.name),
    agent,
    places,
    scopes: item.scopes,
    ...(shared && firstScope
      ? { origin: firstScope === GLOBAL_SCOPE ? "Global" : (names.get(firstScope) ?? firstScope) }
      : {}),
    ...(isAgentReadOnly(agent) ? { owner: formatAgentOwner(agent) } : {}),
    invalid: (agent.diagnostics?.length ?? 0) > 0,
    active: item.active,
    ...(item.sessions
      ? { sessions: item.sessions.total, lastActivityAt: item.sessions.last_activity_at }
      : {}),
  };
}

/**
 * Joins the grouped catalog with live instances. Same slug, different digest: separate cards.
 * An instance no definition here claims (its setup was deleted, or none resolves where it works) has no page
 * to open, so it stays off the team; the sidebar keeps it reachable to archive.
 */
export function buildAgentTeam(input: {
  items: readonly AgentTeamItem[];
  instances: readonly AgentInstancePayload[];
  workspaces: readonly { id: string; name: string }[];
}): AgentTeamMember[] {
  const names = new Map(input.workspaces.map(workspace => [workspace.id, workspace.name]));
  const definitions = new Map<string, number>();
  for (const item of input.items) {
    definitions.set(item.name, (definitions.get(item.name) ?? 0) + 1);
  }
  // A user-level definition resolves in every project, so it claims a project's instance too,
  // unless a definition of the same name resolves there itself.
  const claims = (item: AgentTeamItem, scope: string) =>
    item.scopes.includes(scope) ||
    (item.scopes.includes(GLOBAL_SCOPE) &&
      !input.items.some(other => other.name === item.name && other.scopes.includes(scope)));
  return input.items.map(item => {
    const shared = (definitions.get(item.name) ?? 0) > 1;
    const own = input.instances.filter(
      instance =>
        instance.agent_name === item.name && claims(item, instance.workspace_id || GLOBAL_SCOPE)
    );
    const places = own.map(instance => agentPlaceFromInstance(instance, names));
    return memberFromItem(item, places, names, shared);
  });
}

const ATTENTION: Partial<Record<AgentAvatarState, number>> = {
  "needs-you": 0,
  failed: 1,
  working: 2,
  paused: 3,
};

/** People who need you come first, then whoever is busy. */
export function agentsByAttention(left: AgentTeamMember, right: AgentTeamMember) {
  return (
    (ATTENTION[agentOverallState(left)] ?? 4) - (ATTENTION[agentOverallState(right)] ?? 4) ||
    left.label.localeCompare(right.label)
  );
}

/** A definition that stopped being always-on keeps its section while it has places to explain. */
export function agentAlwaysOn(member: AgentTeamMember) {
  return member.kind === "always_on" || member.places.length > 0;
}

export function matchesAgentFocus(member: AgentTeamMember, focus: AgentTeamFocus) {
  return focus === "all" || agentOverallState(member) === focus;
}

function matchesQuery(member: AgentTeamMember, query: string, names: ReadonlyMap<string, string>) {
  const needle = query.trim().toLowerCase();
  if (!needle) return true;
  const places = member.places.map(place => place.label);
  const scopes = member.scopes.map(scope => names.get(scope) ?? scope);
  return [member.label, member.name, member.description, ...places, ...scopes].some(text =>
    text.toLowerCase().includes(needle)
  );
}

function worksIn(member: AgentTeamMember, project: string) {
  return member.scopes.includes(project) || member.places.some(place => place.scope === project);
}

function matchesChip(member: AgentTeamMember, chip: Filter<string>) {
  const value = chip.values[0];
  if (!value) return true;
  if (chip.field === "project") return worksIn(member, value);
  if (chip.field === "model") return member.provider === value;
  if (chip.field === "owner") return value === "extension" ? !!member.owner : !member.owner;
  return true;
}

export function matchesAgentFilters(
  member: AgentTeamMember,
  query: string,
  chips: readonly Filter<string>[],
  workspaces: readonly { id: string; name: string }[]
) {
  const names = new Map(workspaces.map(workspace => [workspace.id, workspace.name]));
  return matchesQuery(member, query, names) && chips.every(chip => matchesChip(member, chip));
}

export function buildAgentTeamFilterFields(
  workspaces: readonly { id: string; name: string }[],
  providers: readonly { id: string; name: string }[]
): FilterFieldsConfig<string> {
  return [
    {
      key: "project",
      label: "Where it works",
      type: "select",
      options: [
        { value: GLOBAL_SCOPE, label: "Global" },
        ...workspaces.map(workspace => ({ value: workspace.id, label: workspace.name })),
      ],
    },
    {
      key: "model",
      label: "Model",
      type: "select",
      options: providers.map(provider => ({ value: provider.id, label: provider.name })),
    },
    {
      key: "owner",
      label: "Made by",
      type: "select",
      options: [
        { value: "you", label: "You" },
        { value: "extension", label: "An extension" },
      ],
    },
  ];
}

/** What an always-on teammate is up to, in one plain sentence, with the tone of its dot. */
export function agentNowLine(member: AgentTeamMember, lastCheckIn: string | null) {
  const running = member.places.filter(place => place.instance.state !== "paused");
  const live = running.find(place => place.state === "needs-you" || place.state === "working");
  if (live) {
    return { text: `${live.now ?? "Working"} in ${live.label}`, tone: live.state };
  }
  const paused = member.places.find(place => place.instance.state === "paused");
  if (paused) {
    return {
      text: agentPauseShort(paused.instance) || "Paused",
      tone: "paused" as const,
    };
  }
  if (member.places.length === 0) {
    return { text: "Waiting to be added to a project", tone: "idle" as const };
  }
  return {
    text: lastCheckIn ? `Resting. Last heartbeat ${lastCheckIn}` : "Resting",
    tone: "idle" as const,
  };
}

/** An on-demand agent's footer: running now, else when it last ran, then how much it has. */
export function agentUsageLine(
  member: Pick<AgentTeamMember, "active" | "lastActivityAt" | "sessions">,
  now = Date.now()
) {
  const last = formatRelativeClock(member.lastActivityAt, now);
  const state =
    member.active > 0
      ? `${member.active} running now`
      : member.sessions === 0
        ? "Never used"
        : last
          ? `Last used ${last}`
          : "Starts when you ask";
  if (!member.sessions) return state;
  return `${state} · ${member.sessions} ${member.sessions === 1 ? "session" : "sessions"}`;
}

export const PULSE_DAYS = 14;

// The daemon returns sparse local dates without the window bounds. Use one calendar for
// the whole grid and shift the browser's date only as far as needed to fit the returned days.
export function agentPulseEnd(
  series: Iterable<AgentActivityPayload["reports_by_day"]>,
  today = new Date()
) {
  let first: string | undefined;
  let last: string | undefined;
  for (const days of series) {
    for (const { day } of days) {
      if (!first || day < first) first = day;
      if (!last || day > last) last = day;
    }
  }
  if (!first || !last) return today;

  const newest = parseISO(last);
  const latestEnd = addDays(parseISO(first), PULSE_DAYS - 1);
  // If batches straddle midnight, keep the newer window.
  if (newest > today || newest > latestEnd) return newest;
  return today > latestEnd ? latestEnd : today;
}

/** Rows show all activity. The card chart and count both exclude quiet checks. */
export function agentPulse(
  activity:
    | (Pick<AgentActivityPayload, "reports_by_day"> & Partial<AgentActivityPayload>)
    | null
    | undefined,
  windowEnd: Date
) {
  if (!activity) return null;
  const days = activity.reports_by_day.slice(-PULSE_DAYS);
  const values = days.map(day => day.quiet + day.told + day.needed_you);
  // The daemon groups by local calendar date and omits days without events.
  const dailyReports = Array.from({ length: PULSE_DAYS }, () => 0);
  for (const day of days) {
    const index = PULSE_DAYS - 1 - differenceInCalendarDays(windowEnd, parseISO(day.day));
    if (index >= 0 && index < PULSE_DAYS) {
      dailyReports[index] = day.told + day.needed_you;
    }
  }
  const reports = dailyReports.reduce((total, count) => total + count, 0);
  return { values, dailyReports, reports };
}
