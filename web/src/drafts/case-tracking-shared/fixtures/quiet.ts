/** Heartbeats of two always-on agents. Every total comes from the same list, so no count can differ. */
import type { QuietCheckGroup, QuietReason, QuietSource } from "../model";

export const QUIET_NOW = "2026-12-20T23:55:00Z";

const MINUTE = 60_000;
const DAY = 24 * 60 * MINUTE;

export type QuietPeriod = "today" | "24h" | "7d";

export interface QuietGroup extends QuietCheckGroup {
  /** Newest first. */
  times: readonly string[];
}

export interface QuietAgent {
  id: string;
  name: string;
  label: string;
  hours: { from: string; to: string };
  /** The agent did not check anything in the period, and the reason is its own setting. */
  standing?: "paused" | "off";
  groups: readonly QuietGroup[];
}

export interface QuietRead {
  agents: readonly QuietAgent[];
  recorded_total: number;
  called_model_total: number;
  /** Set when the period starts before the oldest record. */
  history_from?: string;
}

export interface QuietFacts {
  /** A source of Triage failed on this day, from 09:10 to 11:40. */
  failedDay?: string;
  /** Heartbeats before this time have no record of each source. */
  sourcesFrom?: string;
  historyFrom?: string;
  /** Some heartbeats found work and called a model. */
  calledModel?: boolean;
  paused?: boolean;
}

interface Schedule {
  id: string;
  name: string;
  label: string;
  every: number;
  open: number;
  close: number;
  sources: readonly string[];
}

const TRIAGE: Schedule = {
  id: "inst_demo_triage",
  name: "triage",
  label: "Triage",
  every: 10,
  open: 6,
  close: 22,
  sources: ["Storefront errors", "Platform alarms", "Support inbox"],
};

const LETTERS: Schedule = {
  id: "inst_demo_letters",
  name: "letter-writer",
  label: "Letter Writer",
  every: 60,
  open: 8,
  close: 18,
  sources: ["Accounts receivable"],
};

const NOT_RUN: Readonly<Record<string, string>> = {
  "10:20": "session_prompt_active",
  "10:30": "session_prompt_active",
  "14:10": "heartbeat_rate_limited",
};
const WORKED = new Set(["12:40", "15:20", "16:50"]);

interface Check {
  at: string;
  reason: QuietReason | "called_model";
  raw?: string;
  recorded: boolean;
}

function classify(schedule: Schedule, at: string, facts: QuietFacts): Check {
  const time = at.slice(11, 16);
  const hour = Number(time.slice(0, 2));
  const recorded = !facts.sourcesFrom || at >= facts.sourcesFrom;
  if (hour < schedule.open || hour >= schedule.close) {
    return { at, reason: "outside_active_window", raw: "quiet_window", recorded: true };
  }
  if (schedule === TRIAGE) {
    if (at.startsWith(facts.failedDay ?? "never") && time >= "09:10" && time <= "11:40") {
      return { at, reason: "source_failed", recorded: true };
    }
    if (facts.calledModel && WORKED.has(time)) return { at, reason: "called_model", recorded };
    const raw = NOT_RUN[time];
    if (raw) return { at, reason: "not_run", raw, recorded: true };
    if (hour >= 8 && hour < 12 && Number(time[3]) % 2 === 0) {
      return { at, reason: "nothing_changed", raw: "digest_unchanged", recorded };
    }
  }
  return { at, reason: "nothing_found", raw: "digest_empty", recorded };
}

function sourcesOf(schedule: Schedule, reason: QuietReason, at: string): QuietSource[] {
  if (reason === "not_run" || reason === "outside_active_window") return [];
  return schedule.sources.map((source_id, index) => {
    if (reason === "source_failed" && index === 0) {
      return {
        source_id,
        items: 0,
        error: { code: "script_exit", detail: "exit 1: connection refused after 30 s" },
        last_success_at: `${at.slice(0, 10)}T09:00:00Z`,
      };
    }
    return { source_id, items: reason === "nothing_changed" && index === 0 ? 2 : 0 };
  });
}

/** "Source failed" first, then the largest group. */
const byUrgency = (a: QuietGroup, b: QuietGroup) =>
  Number(b.reason === "source_failed") - Number(a.reason === "source_failed") || b.count - a.count;

function groupsOf(schedule: Schedule, checks: readonly Check[]): QuietGroup[] {
  const groups = new Map<string, Check[]>();
  for (const check of checks) {
    if (check.reason === "called_model") continue;
    const key = check.recorded ? `${check.reason}:${check.raw ?? ""}` : "not_recorded";
    const group = groups.get(key);
    if (group) group.push(check);
    else groups.set(key, [check]);
  }
  return [...groups]
    .flatMap(([key, items]) => {
      const newest = items[0];
      const oldest = items.at(-1);
      if (!newest || !oldest || newest.reason === "called_model") return [];
      return {
        id: `${schedule.id}:${key}`,
        agent_instance_id: schedule.id,
        agent_name: schedule.name,
        reason: newest.reason,
        raw_reason: newest.raw,
        count: items.length,
        first_at: oldest.at,
        last_at: newest.at,
        sources: newest.recorded ? sourcesOf(schedule, newest.reason, newest.at) : undefined,
        evidence: newest.recorded ? "recorded" : "unknown",
        times: items.map(item => item.at),
      } satisfies QuietGroup;
    })
    .sort(byUrgency);
}

function startOf(period: QuietPeriod, facts: QuietFacts): number {
  const now = Date.parse(QUIET_NOW);
  const start = {
    today: Date.parse(`${QUIET_NOW.slice(0, 10)}T00:00:00Z`),
    "24h": now - DAY,
    "7d": now - 7 * DAY,
  }[period];
  return Math.max(start, facts.historyFrom ? Date.parse(facts.historyFrom) : 0);
}

function checksOf(schedule: Schedule, start: number, facts: QuietFacts): Check[] {
  const step = schedule.every * MINUTE;
  const newest = Math.floor(Date.parse(QUIET_NOW) / step) * step;
  const length = Math.max(0, Math.floor((newest - start) / step) + 1);
  return Array.from({ length }, (_, index) =>
    classify(schedule, new Date(newest - index * step).toISOString(), facts)
  );
}

export function readQuiet(period: QuietPeriod, facts: QuietFacts): QuietRead {
  const start = startOf(period, facts);
  const off = facts.paused === true;
  const reads = [TRIAGE, LETTERS].map(schedule => ({
    schedule,
    checks: off && schedule === LETTERS ? [] : checksOf(schedule, start, facts),
  }));
  const all = reads.flatMap(read => read.checks);
  const agents: QuietAgent[] = reads.map(({ schedule, checks }) => ({
    id: schedule.id,
    name: schedule.name,
    label: schedule.label,
    hours: { from: clockOf(schedule.open), to: clockOf(schedule.close) },
    standing: off && schedule === LETTERS ? "paused" : undefined,
    groups: groupsOf(schedule, checks),
  }));
  if (off) {
    agents.push({
      id: "inst_demo_translator",
      name: "translator",
      label: "Translator",
      hours: { from: "08:00", to: "18:00" },
      standing: "off",
      groups: [],
    });
  }
  return {
    agents,
    recorded_total: all.length,
    called_model_total: all.filter(check => check.reason === "called_model").length,
    history_from: period === "7d" ? facts.historyFrom : undefined,
  };
}

const clockOf = (hour: number) => `${String(hour).padStart(2, "0")}:00`;
