/** What the Lanes view draws, read from one case. Every time is a stored one: nothing is estimated. */
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/cases";
import type { LaneChartArc, LaneChartFold, LaneChartSpan, LaneChartSpanTone } from "@compozy/ui";

import { attemptStatusOf, evidenceOf, type AttemptStatus, type Case, type Step } from "../types";
import { clock, clockWithSeconds, day, duration } from "./format";
import {
  agentText,
  attemptDuration,
  attemptLabel,
  attemptTime,
  attemptTitle,
  eventLabel,
  gapLabel,
  type CountedStatus,
} from "./labels";
import { allRows, markOf, startEvidence, type GroupRow } from "./selectors";

export interface AgentLane {
  id: string;
  /** The id in the open groups. It is the group of the path, so a change of view keeps it open. */
  group: string;
  /** Every step of one agent in one role. An earlier period has steps of its own. */
  steps: readonly Step[];
  /** The loaded attempts, in order of start. */
  rows: readonly GroupRow[];
  /** Every attempt, also the ones that are not loaded. */
  total: number;
}

const laneIdOf = (step: Step) => `lane-${step.agent_name ?? step.id}/${step.role ?? ""}`;

function firstStart({ steps, rows }: Pick<AgentLane, "steps" | "rows">): string {
  const times = [
    ...steps.flatMap(step => (step.first_started_at ? [step.first_started_at] : [])),
    ...rows.flatMap(row => (row.attempt.started_at ? [row.attempt.started_at] : [])),
  ];
  return times.reduce((low, at) => (low && Date.parse(low) <= Date.parse(at) ? low : at), "");
}

/** One lane for each agent and role, in order of first work. */
export function agentLanes(data: Case): AgentLane[] {
  const steps = new Map<string, Step[]>();
  for (const step of data.steps) {
    if (step.kind !== "agent") continue;
    const id = laneIdOf(step);
    steps.set(id, [...(steps.get(id) ?? []), step]);
  }
  const rows = allRows(data);
  const lanes = [...steps].map(([id, own]): AgentLane => ({
    id,
    group: own.find(step => step.on_main_path)?.id ?? id,
    steps: own,
    rows: rows.filter(row => laneIdOf(row.step) === id && row.step.kind === "agent"),
    total: own.reduce((sum, step) => sum + step.attempts_total, 0),
  }));
  const rank = (lane: AgentLane) => Date.parse(firstStart(lane)) || Number.MAX_SAFE_INTEGER;
  return lanes.sort((a, b) => rank(a) - rank(b));
}

/** The lane that draws one attempt: its own sub-lane when the agent has several. */
export const rowLaneId = (lane: AgentLane, attemptId: string) =>
  lane.total > 1 ? attemptId : lane.id;

/** The five ticks of the axis stay on different seconds. */
const SHORTEST_RANGE_MS = 10_000;

/** From the first stored time to the end. A closed case ends at `closed_at`; an open one is at now. */
export function laneRange(data: Case, now: number): { from: string; to: string } {
  const rows = allRows(data);
  const stored = [
    data.opened_at,
    ...data.steps.map(step => step.first_started_at),
    ...rows.map(row => row.attempt.started_at),
    ...data.origin.signals.map(signal => signal.first_seen_at),
  ];
  const ended = [
    data.closed_at,
    data.outcome?.at,
    ...rows.flatMap(row => [row.attempt.started_at, row.attempt.ended_at]),
  ];
  const times = (values: readonly (string | undefined)[]) =>
    values.flatMap(value => (value ? [Date.parse(value)] : []));
  const from = Math.min(...times(stored));
  const to = Math.max(from + SHORTEST_RANGE_MS, ...times(ended), data.closed_at ? from : now);
  return { from: new Date(from).toISOString(), to: new Date(to).toISOString() };
}

const LIVE: readonly AttemptStatus[] = ["queued", "running", "waiting", "stalled"];

const TONE: Partial<Record<CountedStatus, LaneChartSpanTone>> = {
  needs_you: "attention",
  failed: "failed",
  stalled: "failed",
  queued: "running",
  running: "running",
  waiting: "waiting",
  unknown: "waiting",
};

/** A bar reaches now only while its status is live. A later resume ends the stall before it. */
function openAttempts(rows: readonly GroupRow[]): ReadonlySet<string> {
  const resumed = new Set(
    rows.flatMap(({ attempt }) =>
      attempt.relation?.kind === "resumed" ? [attempt.relation.to] : []
    )
  );
  return new Set(
    rows.flatMap(({ attempt }) =>
      !attempt.ended_at &&
      !resumed.has(attempt.id) &&
      LIVE.includes(attemptStatusOf(attempt.status))
        ? [attempt.id]
        : []
    )
  );
}

export function laneSpans(lanes: readonly AgentLane[], locale: Locale): LaneChartSpan[] {
  const open = openAttempts(lanes.flatMap(lane => lane.rows));
  return lanes.flatMap(lane =>
    lane.rows.flatMap(({ step, attempt }): LaneChartSpan[] => {
      const from = attempt.started_at;
      if (!from) return [];
      const mark = markOf(attempt);
      const status = attemptLabel(attempt, locale);
      const title = attemptTitle(attempt, locale);
      const time = open.has(attempt.id)
        ? m.cases_time_live({ from: clock(from, locale) }, { locale })
        : (attemptTime(attempt, locale) ?? "");
      return [
        {
          id: attempt.id,
          lane: rowLaneId(lane, attempt.id),
          from,
          to: attempt.ended_at ?? from,
          open: open.has(attempt.id),
          endUnknown: !attempt.ended_at && !open.has(attempt.id),
          tone: TONE[mark] ?? "done",
          label: mark === "completed" ? (attemptDuration(attempt, locale) ?? status) : status,
          note: `${title} · ${time}`,
          ariaLabel: m.cases_bar_name(
            { agent: agentText(step, locale), title, status, time },
            { locale }
          ),
          attributes: {
            "data-attempt": attempt.id,
            "data-nav": attempt.id,
            "data-nav-group": lane.id,
          },
        },
      ];
    })
  );
}

/** A recovered stall leaves its mark on the lane, at the time it was detected. */
export function stallMarks(data: Case, lanes: readonly AgentLane[], locale: Locale) {
  return data.events.flatMap(event => {
    if (event.kind !== "stalled" || !event.at || !event.attempt_id) return [];
    const lane = lanes.find(item => item.rows.some(row => row.attempt.id === event.attempt_id));
    if (!lane) return [];
    return [
      {
        id: event.id,
        lane: rowLaneId(lane, event.attempt_id),
        at: event.at,
        label: eventLabel(event.kind, locale),
        tone: "attention" as const,
      },
    ];
  });
}

/** Each wait for the operator that is over leaves a mark where it began, with its length. */
export function waitMarks(lanes: readonly AgentLane[], locale: Locale) {
  return lanes.flatMap(lane =>
    lane.rows.flatMap(({ attempt }) =>
      (attempt.waits ?? []).map((wait, index) => {
        const length = Date.parse(wait.ended_at) - Date.parse(wait.started_at);
        return {
          id: `wait-${attempt.id}-${index}`,
          attemptId: attempt.id,
          lane: rowLaneId(lane, attempt.id),
          at: wait.started_at,
          label: m.cases_waited_for_you({ duration: duration(length, locale) }, { locale }),
          tone: "attention" as const,
        };
      })
    )
  );
}

const LINE = { recorded: "solid", derived: "dashed", unknown: "dotted" } as const;

/** The lane of a link end: the sub-lane of an attempt, or the lane of a step. */
function endOf(data: Case, lanes: readonly AgentLane[], end: string) {
  for (const lane of lanes) {
    if (lane.rows.some(row => row.attempt.id === end)) {
      return { lane: rowLaneId(lane, end), agent: lane.id };
    }
    if (lane.steps.some(step => step.id === end)) return { lane: lane.id, agent: lane.id };
  }
  const point = data.steps.find(
    step =>
      step.kind !== "agent" && (step.id === end || step.attempts.some(item => item.id === end))
  );
  return point ? { lane: point.id, agent: point.id } : null;
}

/** Hand-overs between lanes, by evidence. A link inside one lane is the lane itself. */
export function laneArcs(data: Case, lanes: readonly AgentLane[], locale: Locale): LaneChartArc[] {
  const path = new Set(data.main_path);
  const joined = data.links.flatMap((link): LaneChartArc[] => {
    const evidence = evidenceOf(link.evidence);
    // A message from outside the case has no lane, and an unknown link is not a connection.
    if (!link.at || link.sender || evidence === "unknown") return [];
    const from = endOf(data, lanes, link.from);
    const to = endOf(data, lanes, link.to);
    if (!from || !to || from.agent === to.agent) return [];
    const returned = link.kind === "returned";
    if (returned && !path.has(link.to) && !path.has(to.agent)) return [];
    return [
      {
        id: link.id,
        fromLane: from.lane,
        toLane: to.lane,
        at: link.at,
        kind: returned ? "return" : "handoff",
        line: LINE[evidence],
      },
    ];
  });
  const loose = lanes.flatMap(lane =>
    lane.rows.flatMap((row): LaneChartArc[] => {
      const { attempt, step } = row;
      if (!attempt.started_at || startEvidence(data, attempt) !== "unknown") return [];
      const gap = { id: attempt.id, kind: "link_missing" };
      return [
        {
          id: `loose-${attempt.id}`,
          toLane: rowLaneId(lane, attempt.id),
          at: attempt.started_at,
          line: "dotted",
          label: gapLabel(gap, agentText(step, locale), locale),
        },
      ];
    })
  );
  return [...joined, ...loose];
}

/** The folded bands come from the server. One whose records are not complete claims no length. */
export function laneFolds(
  data: Case,
  range: { from: string; to: string },
  locale: Locale
): LaneChartFold[] {
  return (data.idle ?? []).flatMap((stretch): LaneChartFold[] => {
    const from = Math.max(Date.parse(stretch.from), Date.parse(range.from));
    const to = Math.min(Date.parse(stretch.to ?? range.to), Date.parse(range.to));
    if (!(to > from)) return [];
    return [
      {
        id: stretch.from,
        from: new Date(from).toISOString(),
        to: new Date(to).toISOString(),
        uncertain: !stretch.complete,
        label: stretch.complete
          ? m.cases_idle_complete({ duration: duration(to - from, locale) }, { locale })
          : m.cases_idle_open({}, { locale }),
      },
    ];
  });
}

/** Under this range two ticks can fall in the same minute, so the axis shows seconds. */
const SECONDS_BELOW_MS = 5 * 60_000;

/** Axis times name the day when the case runs over more than one. */
export function laneTick(range: { from: string; to: string }, locale: Locale) {
  const days = day(range.from, locale) !== day(range.to, locale);
  const short = Date.parse(range.to) - Date.parse(range.from) < SECONDS_BELOW_MS;
  return (ms: number) => {
    const iso = new Date(ms).toISOString();
    if (days) return `${day(iso, locale)}, ${clock(iso, locale)}`;
    return short ? clockWithSeconds(iso, locale) : clock(iso, locale);
  };
}
