/** The names of the lanes: the origin, each agent with its attempts, and the result. */
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/cases";
import type { LaneChartLane, LaneChartMark } from "@compozy/ui";

import { rowLaneId, type AgentLane } from "../lib/case-lanes";
import { list, number, plural } from "../lib/format";
import {
  agentText,
  attemptsLabel,
  attemptTime,
  attemptTitle,
  outcomeCount,
  outcomeLabel,
  stepLabel,
} from "../lib/labels";
import { OutcomeCounts } from "../lib/outcome-counts";
import { outcomeOf } from "../lib/outcomes";
import { badOutcomes, outcomesOf, type GroupRow } from "../lib/selectors";
import type { Case, Step } from "../types";
import { StepFace } from "./step-face";

const FACE = 22;

/** How the attempts of the agent relate, from the totals of its steps. */
function attemptsText(lane: AgentLane, locale: Locale) {
  const counts: Record<string, number> = {};
  for (const step of lane.steps) {
    for (const [kind, count] of Object.entries(step.relation_counts ?? {})) {
      counts[kind] = (counts[kind] ?? 0) + count;
    }
  }
  return attemptsLabel({ attempts_total: lane.total, relation_counts: counts }, locale);
}

/** A closed lane says how many attempts it holds, what went wrong and how many are not loaded. */
function agentLane(data: Case, lane: AgentLane, step: Step, locale: Locale): LaneChartLane {
  const title = agentText(step, locale);
  const leading = <StepFace result={outcomeOf(data, step)} size={FACE} step={step} />;
  const attributes = { "data-nav": lane.id };
  const [row] = lane.rows;
  if (lane.total <= 1) {
    const time = row ? (attemptTime(row.attempt, locale) ?? undefined) : undefined;
    return { id: lane.id, title, leading, subtitle: time, attributes };
  }
  const attempts = attemptsText(lane, locale);
  const bad = badOutcomes(outcomesOf(lane.steps, null));
  const shown =
    lane.rows.length < lane.total
      ? m.cases_loaded_of(
          { loaded: number(lane.rows.length, locale), total: number(lane.total, locale) },
          { locale }
        )
      : null;
  return {
    id: lane.id,
    title,
    leading,
    attributes,
    ariaLabel: list(
      [
        title,
        attempts,
        ...bad.map(item => outcomeCount(item.status, item.count, locale)),
        ...(shown ? [shown] : []),
      ],
      locale
    ),
    summary: (
      <>
        <span className="truncate tabular-nums">{attempts}</span>
        <OutcomeCounts outcomes={bad} />
        {shown ? <span className="truncate tabular-nums">{shown}</span> : null}
      </>
    ),
  };
}

function attemptLane(lane: AgentLane, row: GroupRow, locale: Locale): LaneChartLane {
  const { attempt, step } = row;
  return {
    id: rowLaneId(lane, attempt.id),
    parent: lane.id,
    title: attemptTitle(attempt, locale) || agentText(step, locale),
    subtitle: attemptTime(attempt, locale) ?? undefined,
    attributes: { "data-nav": `row-${attempt.id}`, "data-nav-group": lane.id },
  };
}

/** The origin and a result are points in time, not work: each has one mark. */
function pointLane(data: Case, step: Step, locale: Locale) {
  const origin = step.kind === "origin";
  const outcome = origin ? null : outcomeOf(data, step);
  const { signals } = data.origin;
  let what: string | undefined;
  if (outcome) what = outcomeLabel(outcome, locale);
  else if (origin && data.origin.accessible) {
    what =
      signals.length === 1
        ? signals[0]?.title
        : plural(signals.length, m.cases_signals_one, m.cases_signals_other, locale);
  }
  const lane: LaneChartLane = {
    id: step.id,
    title: stepLabel(data, step, locale),
    subtitle: what,
    leading: <StepFace result={outcome} size={FACE} step={step} />,
    attributes: { "data-nav": step.id },
  };
  const at = origin ? data.opened_at : outcome?.at;
  const mark: LaneChartMark | null = at
    ? { id: `point-${step.id}`, lane: step.id, at, label: what ?? lane.title }
    : null;
  return { lane, mark };
}

/** The origin opens the list and the result ends it. */
export function laneRows(data: Case, agents: readonly AgentLane[], locale: Locale) {
  const points = (kind: Step["kind"]) =>
    data.steps.flatMap(step => (step.kind === kind ? [pointLane(data, step, locale)] : []));
  const origins = points("origin");
  const results = points("outcome");
  const work = agents.flatMap(lane => {
    const step = lane.steps.find(item => item.on_main_path) ?? lane.steps[0];
    if (!step) return [];
    const children = lane.total > 1 ? lane.rows.map(row => attemptLane(lane, row, locale)) : [];
    return [agentLane(data, lane, step, locale), ...children];
  });
  return {
    lanes: [...origins.map(item => item.lane), ...work, ...results.map(item => item.lane)],
    marks: [...origins, ...results].flatMap(item => (item.mark ? [item.mark] : [])),
  };
}
