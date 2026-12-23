/** Heartbeats of two always-on agents. Every total comes from the same list, so no count can differ. */
import type {
  Evidence,
  CheckInRow,
  CheckInsRead,
  QuietAgentState,
  QuietCheckGroup,
  QuietRead,
  QuietReason,
  QuietSource,
  SourceFailure,
} from "../model";

export const QUIET_NOW = "2026-12-20T23:55:00Z";

const MINUTE = 60_000;
const DAY = 24 * 60 * MINUTE;

export type QuietPeriod = "today" | "24h" | "7d";

export interface QuietFacts {
  /** A source of Triage failed on this day, from 09:10 to 11:40. */
  failedDay?: string;
  /** Heartbeats before this time have no record of each source. */
  sourcesFrom?: string;
  historyFrom?: string;
  /** Some heartbeats found work and called a model. */
  calledModel?: boolean;
  /** At 12:40 one source failed, another returned an item, and the heartbeat called a model. */
  failedWithModel?: boolean;
  /** Letter Writer is paused now, and Translator has Heartbeat off. */
  paused?: boolean;
}

interface Schedule {
  id: string;
  name: string;
  every: number;
  open: number;
  close: number;
  sources: readonly string[];
}

const TRIAGE: Schedule = {
  id: "inst_demo_triage",
  name: "triage",
  every: 10,
  open: 6,
  close: 22,
  sources: ["Storefront errors", "Platform alarms", "Support inbox"],
};

const LETTERS: Schedule = {
  id: "inst_demo_letters",
  name: "letter-writer",
  every: 60,
  open: 8,
  close: 18,
  sources: ["Accounts receivable"],
};

const TRANSLATOR: Schedule = {
  id: "inst_demo_translator",
  name: "translator",
  every: 60,
  open: 8,
  close: 18,
  sources: [],
};

/** The last heartbeat of Letter Writer when it is paused now. */
const LAST_BEFORE_PAUSE = "2026-12-20T12:00:00Z";

const NOT_RUN: Readonly<Record<string, string>> = {
  "10:20": "session_prompt_active",
  "10:30": "session_prompt_active",
  "14:10": "heartbeat_rate_limited",
};
const MIXED = "12:40";
const WORKED = new Set([MIXED, "15:20", "16:50"]);

interface Check {
  at: string;
  reason: QuietReason | "called_model";
  raw?: string;
  recorded: boolean;
  /** The first source of the agent failed in this heartbeat. */
  failed?: boolean;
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
      return { at, reason: "source_failed", recorded: true, failed: true };
    }
    if (facts.calledModel && WORKED.has(time)) {
      const failed = facts.failedWithModel && time === MIXED;
      return { at, reason: "called_model", recorded, failed };
    }
    const raw = NOT_RUN[time];
    if (raw) return { at, reason: "not_run", raw, recorded: true };
    if (hour >= 8 && hour < 12 && Number(time[3]) % 2 === 0) {
      return { at, reason: "nothing_changed", raw: "digest_unchanged", recorded };
    }
  }
  return { at, reason: "nothing_found", raw: "digest_empty", recorded };
}

/** A source that fails answered in the heartbeat before its first failure. */
const lastSuccess = ({ at, reason }: Check) =>
  reason === "called_model"
    ? new Date(Date.parse(at) - TRIAGE.every * MINUTE).toISOString()
    : `${at.slice(0, 10)}T09:00:00Z`;

function sourcesOf(schedule: Schedule, check: Check): QuietSource[] {
  const { reason } = check;
  if (reason === "not_run" || reason === "outside_active_window") return [];
  return schedule.sources.map((source_id, index) => {
    if (check.failed && index === 0) {
      return {
        source_id,
        items: 0,
        error: { code: "script_exit", detail: "exit 1: connection refused after 30 s" },
        last_success_at: lastSuccess(check),
      };
    }
    // Work comes from the last source, and an unchanged result from the first one.
    if (reason === "called_model") return { source_id, items: index === 2 ? 1 : 0 };
    return { source_id, items: reason === "nothing_changed" && index === 0 ? 2 : 0 };
  });
}

/** "Source failed" first, then the largest group. */
const byUrgency = (a: QuietCheckGroup, b: QuietCheckGroup) =>
  Number(b.reason === "source_failed") - Number(a.reason === "source_failed") || b.count - a.count;

const evidenceOf = (check: Check): Evidence => (check.recorded ? "recorded" : "unknown");

/** The stored code names a group only when the heartbeat did not run. */
const rawOf = (check: Check) => (check.reason === "not_run" ? check.raw : undefined);

function groupsOf(schedule: Schedule, checks: readonly Check[]): QuietCheckGroup[] {
  const groups = new Map<string, Check[]>();
  for (const check of checks) {
    if (check.reason === "called_model") continue;
    const key = [check.reason, evidenceOf(check), rawOf(check) ?? ""].join(":");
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
        raw_reason: rawOf(newest),
        count: items.length,
        first_at: oldest.at,
        last_at: newest.at,
        sources: newest.recorded ? sourcesOf(schedule, newest) : undefined,
        evidence: evidenceOf(newest),
      } satisfies QuietCheckGroup;
    })
    .sort(byUrgency);
}

/** Every recorded heartbeat counts, whatever it did next. The groups never do this sum (BR-11). */
function failuresOf(schedule: Schedule, checks: readonly Check[]): SourceFailure[] {
  const failures = new Map<string, SourceFailure>();
  // Newest first, so the first failure of a source is its latest one.
  for (const check of checks) {
    for (const { source_id, error, last_success_at } of sourcesOf(schedule, check)) {
      if (!error || !check.recorded) continue;
      const called = check.reason === "called_model" ? 1 : 0;
      const known = failures.get(source_id);
      failures.set(source_id, {
        agent_instance_id: schedule.id,
        agent_name: schedule.name,
        source_id,
        last_at: check.at,
        error,
        last_success_at,
        ...known,
        first_at: check.at,
        count: (known?.count ?? 0) + 1,
        called_model_count: (known?.called_model_count ?? 0) + called,
      });
    }
  }
  return [...failures.values()];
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
  if (schedule === TRANSLATOR) return [];
  const step = schedule.every * MINUTE;
  const end = facts.paused && schedule === LETTERS ? LAST_BEFORE_PAUSE : QUIET_NOW;
  const newest = Math.floor(Date.parse(end) / step) * step;
  const length = Math.max(0, Math.floor((newest - start) / step) + 1);
  return Array.from({ length }, (_, index) =>
    classify(schedule, new Date(newest - index * step).toISOString(), facts)
  );
}

const clockOf = (hour: number) => `${String(hour).padStart(2, "0")}:00`;

function agentOf(schedule: Schedule, facts: QuietFacts): QuietAgentState {
  return {
    agent_instance_id: schedule.id,
    agent_name: schedule.name,
    state: facts.paused && schedule === LETTERS ? "paused" : "active",
    checks_enabled: schedule !== TRANSLATOR,
    active_hours: [
      { start: clockOf(schedule.open), end: clockOf(schedule.close), timezone: "UTC" },
    ],
  };
}

export function readQuiet(period: QuietPeriod, facts: QuietFacts): QuietRead {
  const start = startOf(period, facts);
  const schedules = facts.paused ? [TRIAGE, LETTERS, TRANSLATOR] : [TRIAGE, LETTERS];
  const reads = schedules.map(schedule => ({
    schedule,
    checks: checksOf(schedule, start, facts),
  }));
  const all = reads.flatMap(read => read.checks);
  return {
    groups: reads.flatMap(({ schedule, checks }) => groupsOf(schedule, checks)),
    source_failures: reads.flatMap(({ schedule, checks }) => failuresOf(schedule, checks)),
    agents: schedules.map(schedule => agentOf(schedule, facts)),
    recorded_total: all.length,
    called_model_total: all.filter(check => check.reason === "called_model").length,
    unknown_total: all.filter(check => !check.recorded).length,
    history_from: period === "7d" ? facts.historyFrom : undefined,
  };
}

/** The period of the quiet read. A group opens with it, not with its own first and last time. */
export const periodRange = (period: QuietPeriod, facts: QuietFacts) => ({
  since: new Date(startOf(period, facts)).toISOString(),
  until: QUIET_NOW,
});

/** Filters of the check-ins read: the fields that make a group, or a source that failed, and the period. */
export interface CheckInsFilter {
  agent_instance_id: string;
  quiet_reason?: QuietReason;
  raw_reason?: string;
  evidence?: Evidence;
  failed_source?: string;
  /** Inclusive. */
  since: string;
  /** Exclusive. */
  until: string;
  cursor?: string;
  limit: number;
}

/** The heartbeats that match in pages, newest first. */
export function readCheckIns(filter: CheckInsFilter, facts: QuietFacts): CheckInsRead {
  const schedule = [TRIAGE, LETTERS].find(item => item.id === filter.agent_instance_id);
  if (!schedule) return { check_ins: [] };
  const rows = checksOf(schedule, Date.parse(filter.since), facts).flatMap(
    (check): CheckInRow[] => {
      const { quiet_reason, raw_reason, evidence, failed_source } = filter;
      const sources = check.recorded ? sourcesOf(schedule, check) : undefined;
      if (quiet_reason && check.reason !== quiet_reason) return [];
      if (raw_reason && check.raw !== raw_reason) return [];
      if (evidence && evidenceOf(check) !== evidence) return [];
      if (failed_source && !sources?.some(item => item.source_id === failed_source && item.error)) {
        return [];
      }
      if (check.at >= filter.until) return [];
      return [
        {
          id: `${schedule.id}:${check.at}`,
          created_at: check.at,
          reason: check.raw,
          quiet_reason: check.reason === "called_model" ? undefined : check.reason,
          called_model: check.reason === "called_model",
          evidence: evidenceOf(check),
          sources,
        },
      ];
    }
  );
  const from = Number(filter.cursor ?? 0);
  const end = from + filter.limit;
  return {
    check_ins: rows.slice(from, end),
    next_cursor: end < rows.length ? String(end) : undefined,
  };
}
