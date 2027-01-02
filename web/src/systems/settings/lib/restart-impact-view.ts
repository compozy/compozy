import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/restart";

import { isSingular } from "@/lib/plural";

import type {
  RestartAction,
  RestartImpact,
  RestartImpactEffect,
  RestartImpactItem,
  RestartWait,
  ScheduledRestart,
} from "../types";

export const RESTART_EFFECTS: readonly RestartImpactEffect[] = [
  "ends",
  "continues",
  "comes_back",
  "reopens",
];

/** Reasons where an agent works. The rest is a person who types, or a pause of the whole system. */
const NOT_AGENT_REASONS: readonly RestartWait["reason"][] = ["terminal_typing", "drain_active"];

export interface RestartGroupText {
  title: string;
  help: string;
}

export function restartGroupText(
  effect: RestartImpactEffect,
  items: readonly RestartImpactItem[],
  locale: Locale
): RestartGroupText {
  switch (effect) {
    case "ends":
      return {
        title: m.restart_group_ends({}, { locale }),
        help: endsHelp(items, locale),
      };
    case "continues":
      return {
        title: m.restart_group_continues({}, { locale }),
        help: m.restart_group_continues_help({}, { locale }),
      };
    case "comes_back":
      return {
        title: m.restart_group_comes_back({}, { locale }),
        help: m.restart_group_comes_back_help({}, { locale }),
      };
    case "reopens":
      return {
        title: m.restart_group_reopens({}, { locale }),
        help: m.restart_group_reopens_help({}, { locale }),
      };
  }
}

/** A turn that ends needs a click to continue, and the rest of the group has other rules. */
function endsHelp(items: readonly RestartImpactItem[], locale: Locale): string {
  const turnHelp = m.restart_group_ends_turn_help({}, { locale });
  const turns = items.filter(item => item.kind === "turn").length;
  if (turns > 0 && turns === items.length) return turnHelp;
  const help = m.restart_group_ends_help({}, { locale });
  return turns > 0 ? `${help} ${turnHelp}` : help;
}

/** One session keeps one row while its turns follow each other. */
export function restartItemKey(item: RestartImpactItem): string {
  const id = item.kind === "turn" ? (item.session_id ?? item.id) : item.id;
  return `${item.kind}:${id}`;
}

/** The facts that name an item, in the dialog and in the report. */
type NamedRestartItem = Pick<
  RestartImpactItem,
  "kind" | "label" | "session_name" | "workspace_name"
>;

export function restartItemLabel(
  item: Pick<NamedRestartItem, "kind" | "label">,
  locale: Locale
): string {
  if (item.label) return item.label;
  switch (item.kind) {
    case "turn":
      return m.restart_kind_turn({}, { locale });
    case "terminal":
      return m.restart_kind_terminal({}, { locale });
    case "question":
      return m.restart_kind_question({}, { locale });
    case "permission":
      return m.restart_kind_permission({}, { locale });
    case "monitor":
      return m.restart_kind_monitor({}, { locale });
    case "process":
      return m.restart_kind_process({}, { locale });
    case "input":
      return m.restart_kind_input({}, { locale });
    case "subagent":
      return m.restart_kind_subagent({}, { locale });
    case "loop":
      return m.restart_kind_loop({}, { locale });
    case "automation":
      return m.restart_kind_automation({}, { locale });
    default:
      return m.restart_kind_other({}, { locale });
  }
}

/** The session and the project that own an item. A turn is its session, so it names the project. */
export function restartItemPlace(item: Omit<NamedRestartItem, "kind">): string | null {
  const session = item.session_name === item.label ? undefined : item.session_name;
  const parts = [session, item.workspace_name].filter(Boolean);
  return parts.length > 0 ? parts.join(" · ") : null;
}

export function restartWaitKey(wait: RestartWait): string {
  return `${wait.reason}:${wait.session_id ?? ""}:${wait.label}`;
}

/** Two rows with the same text and the same link tell a person nothing more than one. */
export function distinctRestartWaits(waits: readonly RestartWait[]): RestartWait[] {
  return [...new Map(waits.map(wait => [restartWaitKey(wait), wait])).values()];
}

export function restartWaitReasonText(reason: RestartWait["reason"], locale: Locale): string {
  switch (reason) {
    case "running_turn":
      return m.restart_reason_running_turn({}, { locale });
    case "running_subagent":
      return m.restart_reason_running_subagent({}, { locale });
    case "loop_claim":
      return m.restart_reason_loop_claim({}, { locale });
    case "queued_input":
      return m.restart_reason_queued_input({}, { locale });
    case "automation_run":
      return m.restart_reason_automation_run({}, { locale });
    case "continuation":
      return m.restart_reason_continuation({}, { locale });
    case "terminal_typing":
      return m.restart_reason_terminal_typing({}, { locale });
    case "drain_active":
      return m.restart_reason_drain_active({}, { locale });
  }
}

export function restartWaitLabel(wait: RestartWait, locale: Locale): string {
  if (wait.reason === "drain_active") return m.restart_drain_label({}, { locale });
  if (wait.label) return wait.label;
  switch (wait.reason) {
    case "running_subagent":
      return m.restart_kind_subagent({}, { locale });
    case "loop_claim":
      return m.restart_kind_loop({}, { locale });
    case "automation_run":
      return m.restart_kind_automation({}, { locale });
    case "terminal_typing":
      return m.restart_kind_terminal({}, { locale });
    default:
      return m.restart_kind_turn({}, { locale });
  }
}

/** Agents that **When idle** waits for. Several reasons of one session are one agent. */
export function workingAgentCount(waits: readonly RestartWait[]): number {
  const agents = waits.filter(wait => !NOT_AGENT_REASONS.includes(wait.reason));
  return new Set(agents.map(wait => wait.session_id ?? restartWaitKey(wait))).size;
}

/** True when a restart changes nothing for anybody, so waiting has no use. */
export function isQuietImpact(impact: RestartImpact): boolean {
  return impact.items.length === 0 && impact.hidden.items === 0 && impact.waits_for.length === 0;
}

export function restartImpactSummary(
  impact: RestartImpact,
  action: RestartAction,
  locale: Locale
): string {
  if (isQuietImpact(impact)) return m.restart_quiet({}, { locale });
  const agents = workingAgentCount(impact.waits_for);
  if (agents > 0) {
    const values = { count: agents.toLocaleString(locale) };
    return isSingular(agents, locale)
      ? m.restart_agents_working_one(values, { locale })
      : m.restart_agents_working_other(values, { locale });
  }
  // A person who types, a pause or the work of another profile still holds it, so it would not
  // start at once.
  if (impact.waits_for.length > 0 || impact.hidden.items > 0) {
    return m.restart_back_soon({}, { locale });
  }
  return action === "update"
    ? m.restart_update_starts_at_once({}, { locale })
    : m.restart_restart_starts_at_once({}, { locale });
}

/** How many items of a group the answer counts but does not list. */
export function unlistedItemCount(impact: RestartImpact, effect: RestartImpactEffect): number {
  const listed = impact.items.filter(item => item.effect === effect).length;
  return Math.max(0, impact.counts[effect] - listed);
}

export function restartWaitControlLabel(schedule: ScheduledRestart, locale: Locale): string {
  return schedule.action === "update"
    ? m.restart_updates_when_idle({}, { locale })
    : m.restart_restarts_when_idle({}, { locale });
}

/** What stopped a scheduled restart. An unknown code gets the general text. */
export function restartFailureText(failure: string | undefined, locale: Locale): string {
  switch (failure) {
    case "preflight_failed":
      return m.restart_failed_preflight({}, { locale });
    case "restart_failed":
      return m.restart_failed_restart({}, { locale });
    case "update_failed":
      return m.restart_failed_update({}, { locale });
    default:
      return m.restart_failed_help({}, { locale });
  }
}

/** How long the schedule had waited when it asked, in full hours after the first one. */
export function restartWaitDuration(
  { requested_at: requestedAt, ask_at: askedAt }: ScheduledRestart,
  locale: Locale
): string {
  const waited = Date.parse(askedAt) - Date.parse(requestedAt);
  // The worker asks some seconds after the full hour, or just before it.
  const minutes = Math.max(1, Math.round(waited / 60_000));
  const hours = Math.floor(minutes / 60);
  const unit = hours > 0 ? "hour" : "minute";
  return new Intl.NumberFormat(locale, { style: "unit", unit, unitDisplay: "long" }).format(
    hours > 0 ? hours : minutes
  );
}
