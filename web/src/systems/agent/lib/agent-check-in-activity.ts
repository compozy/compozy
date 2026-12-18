import type { AgentInstanceCheckIn, AgentInstancePayload } from "../types";
import { summarizeToolCalls, toolsStatusLabel } from "./agent-check-in-tool-calls";

export type DayCell = "quiet" | "told" | "failed" | "next" | "later";

export interface PastCheckIn {
  at: string;
  cell: DayCell;
}

export interface RecentCheckIn {
  key: string;
  time: string;
  title: string;
  description?: string;
  told?: boolean;
  failed?: boolean;
  /** The audited calls its tools made, for the tools badge and list. */
  toolCalls?: AgentInstanceCheckIn["tool_calls"];
  /** "Tools off" or "Tools unavailable" when the check-in ran without them. */
  tools?: string;
}

export interface CheckInActivity {
  past: readonly PastCheckIn[];
  recent: readonly RecentCheckIn[];
}

/** Every wake reason and check gate, in plain words. */
const REASON: Record<string, string> = {
  quiet: "Nothing new, so it didn't bother you.",
  digest_empty: "Nothing new, so it didn't bother you.",
  digest_unchanged: "Nothing changed since last time.",
  reported: "It told you in its main chat.",
  wake_sent: "It told you in its main chat.",
  cancelled: "This check was stopped.",
  hook_cancelled: "A hook stopped this check.",
  policy_disabled: "Heartbeat is off in its settings.",
  heartbeat_disabled: "Heartbeat is off in its settings.",
  heartbeat_invalid: "Its heartbeat settings have a mistake.",
  heartbeat_no_policy: "It has no heartbeat settings yet.",
  heartbeat_rate_limited: "It checked in very recently, so it waited.",
  heartbeat_no_eligible_session: "It had no chat to check in from.",
  definition_not_always_on: "This agent is no longer always-on.",
  definition_missing: "This agent's definition is gone.",
  no_slot: "Too many checks were running, so this one waited.",
  duplicate_suppressed: "It already told you this recently.",
  triage_unsupported: "Its model can't run heartbeats.",
  triage_output_invalid: "It gave an answer it couldn't use.",
  triage_timeout: "It ran out of time.",
  triage_interrupted: "It was interrupted partway through.",
  triage_config_unavailable:
    "Its heartbeat model or runtime options were rejected. Check its model settings.",
  triage_failed: "It lost its connection partway through.",
  cooldown_active: "It checked in very recently, so it waited.",
  quiet_window: "It was outside its hours.",
  outside_active_days: "It was outside its active days.",
  daily_budget_paused: "Paused on daily budget, so this check did not run.",
  instance_paused: "This agent is paused.",
  incomplete_read: "Required external reads were incomplete, so no absence claim was made.",
  scheduled_briefing: "Sent a scheduled briefing to its main chat.",
  session_not_found: "Its main chat is gone.",
  session_unhealthy: "Its main chat is having trouble.",
  session_not_attachable: "It couldn't reach its main chat.",
  session_prompt_active: "It was busy in its main chat, so it skipped this one.",
  session_prompt_active_race: "It was busy in its main chat, so it skipped this one.",
  synthetic_prompt_failed: "It couldn't reach its main chat.",
  wake_coalesced: "It joined a check that was already running.",
  source_poll_in_flight: "A check is already running.",
};

export function checkInReason(reason: string | null | undefined) {
  return REASON[reason ?? ""] ?? "It skipped this one.";
}

/** A check-in whose approved writes ran published an activity report, whatever its outcome. */
function changedSomething(checkIn: AgentInstanceCheckIn) {
  const summary = summarizeToolCalls(checkIn.tool_calls ?? []);
  return summary.writes_done + summary.writes_maybe > 0;
}

function isTold(checkIn: AgentInstanceCheckIn) {
  return checkIn.result === "reported" || checkIn.result === "sent" || changedSomething(checkIn);
}

function cellOf(checkIn: AgentInstanceCheckIn): DayCell {
  if (checkIn.result === "failed") return "failed";
  return isTold(checkIn) ? "told" : "quiet";
}

function isToday(at: string, now: Date) {
  const date = new Date(at);
  return (
    date.getFullYear() === now.getFullYear() &&
    date.getMonth() === now.getMonth() &&
    date.getDate() === now.getDate()
  );
}

const CLOCK = new Intl.DateTimeFormat("en-GB", {
  hour: "2-digit",
  minute: "2-digit",
  hourCycle: "h23",
});

export function clockAt(at: string) {
  return CLOCK.format(new Date(at));
}

/** A check-in that used tools, ran without them, or failed read verification keeps its own row. */
function toolFacts(checkIn: AgentInstanceCheckIn) {
  const calls = checkIn.tool_calls ?? [];
  const tools = toolsStatusLabel(checkIn.tools_status);
  const incomplete =
    checkIn.read_status === "incomplete_read" || (checkIn.unsatisfied_reads?.length ?? 0) > 0;
  return {
    ...(calls.length > 0 ? { toolCalls: calls } : {}),
    ...(tools ? { tools } : {}),
    ...(incomplete ? { incomplete: true } : {}),
  };
}

function single(checkIn: AgentInstanceCheckIn): RecentCheckIn {
  const { incomplete, ...facts } = toolFacts(checkIn);
  const base = {
    key: checkIn.id,
    time: clockAt(checkIn.created_at),
    ...facts,
  };
  const sentence = checkInReason(checkIn.reason);
  if (checkIn.result === "failed" || incomplete) {
    // A configuration diagnostic leads with the advice; the provider's detail follows it.
    const description =
      checkIn.reason === "triage_config_unavailable" && checkIn.detail
        ? `${sentence} ${checkIn.detail}`
        : checkIn.detail || sentence;
    const title =
      incomplete || checkIn.reason === "incomplete_read" ? "Incomplete read" : "Couldn't finish";
    return { ...base, title, description, failed: true };
  }
  if (checkIn.reason === "scheduled_briefing") {
    return { ...base, title: "Briefing sent", description: checkIn.detail || sentence, told: true };
  }
  if (isTold(checkIn)) {
    const description =
      checkIn.detail || (changedSomething(checkIn) ? "It told you what it changed." : undefined);
    return { ...base, title: "Told you something", description, told: true };
  }
  const title = checkIn.result === "skipped" ? "Skipped" : "All quiet";
  return { ...base, title, description: checkIn.detail || sentence };
}

function quietRun(run: readonly AgentInstanceCheckIn[]): RecentCheckIn {
  const newest = run[0]!;
  const oldest = run[run.length - 1]!;
  return {
    key: newest.id,
    time: `${clockAt(oldest.created_at)} to ${clockAt(newest.created_at)}`,
    title: `${run.length} quiet heartbeats`,
  };
}

/** Today, oldest first for the strip and newest first with quiet runs folded for the list. */
export function checkInActivity(
  checkIns: readonly AgentInstanceCheckIn[],
  now: Date
): CheckInActivity {
  const today = checkIns
    .filter(item => isToday(item.created_at, now))
    .sort((a, b) => b.created_at.localeCompare(a.created_at));
  const recent: RecentCheckIn[] = [];
  let run: AgentInstanceCheckIn[] = [];
  const flush = () => {
    if (run.length === 1) recent.push(single(run[0]!));
    if (run.length > 1) recent.push(quietRun(run));
    run = [];
  };
  for (const item of today) {
    if (cellOf(item) === "quiet" && Object.keys(toolFacts(item)).length === 0) {
      run.push(item);
      continue;
    }
    flush();
    recent.push(single(item));
  }
  flush();
  return {
    past: [...today].reverse().map(item => ({ at: item.created_at, cell: cellOf(item) })),
    recent,
  };
}

/** How the chosen project stands, in the order the page has to say it. */
export type CheckInStanding = "running" | "paused" | "failed" | "slowed" | "off";

const SLOWED_RATIO = 1.5;

/** The real gap after a quiet streak, when the daemon has stretched the schedule. */
export function slowedMinutes(instance: AgentInstancePayload, intervalMinutes: number) {
  if (!instance.quiet_streak || !instance.last_wake_at || !instance.next_wake_at) return null;
  const gap =
    (new Date(instance.next_wake_at).getTime() - new Date(instance.last_wake_at).getTime()) /
    60_000;
  return gap >= intervalMinutes * SLOWED_RATIO ? Math.round(gap) : null;
}

export function checkInStanding(
  instance: AgentInstancePayload,
  intervalMinutes: number
): CheckInStanding {
  if (instance.state === "paused") {
    return instance.pause_reason === "fatigue" ? "failed" : "paused";
  }
  // An instance from before checks existed has no flag, and stays off until it's turned on.
  if (!instance.checks_enabled) return "off";
  return slowedMinutes(instance, intervalMinutes) === null ? "running" : "slowed";
}

export function gapLabel(minutes: number) {
  if (minutes < 60) return `${minutes} minutes`;
  const hours = Math.round(minutes / 60);
  return hours === 1 ? "hour" : `${hours} hours`;
}
