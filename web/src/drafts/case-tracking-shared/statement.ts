/** A result that the operator states, applied to a read as BR-01, BR-02 and BR-05 do on the server. */
import { outcomeNode } from "./fixtures/graph";
import type { Case, CaseEvent, CaseOutcome, CaseState, Step } from "./model";

export type StatementKind = "resolved" | "no_action";

export interface Statement {
  kind: StatementKind;
  note?: string;
}

/** The entry of an operator statement. It follows the path and belongs to no agent. */
const STATEMENT_STEP = "statement";
const DELAY_MS = 8 * 60_000;

const outcomes = (data: Case): CaseOutcome[] => [
  ...(data.outcome ? [data.outcome] : []),
  ...(data.other_outcomes ?? []),
];

export const operatorResult = (data: Case): CaseOutcome | null =>
  outcomes(data).find(item => item.stated_by === "operator") ?? null;

/** The result that one entry shows. The strongest result is not always the one of the path. */
export function outcomeOf(data: Case, step: Step): CaseOutcome | null {
  if (step.kind !== "outcome") return null;
  if (step.id === STATEMENT_STEP) return operatorResult(data);
  return outcomes(data).find(item => item.stated_by !== "operator") ?? null;
}

function strengthOf({ kind, artifact }: CaseOutcome): number {
  if (kind === "resolved") return 3;
  if (kind === "pull_request") return artifact?.state === "closed" ? 0 : 2;
  if (kind === "no_action" || kind === "spec_recommended") return 1;
  return kind === "failed" ? 0 : 2;
}

/** "No action needed" would not change a case that already has a stronger result. */
export const canStateNoAction = (data: Case) => outcomes(data).every(item => strengthOf(item) < 2);

const liveIn = (step: Step) =>
  (step.status_totals.running ?? 0) +
  (step.status_totals.queued ?? 0) +
  (step.status_totals.waiting ?? 0);

/** Sessions that a statement does not stop. */
export const liveSessions = (data: Case) => data.steps.reduce((sum, step) => sum + liveIn(step), 0);

export interface StatementLog {
  current: Statement | null;
  /** Statements that the operator took back. They stay in the complete tracking. */
  withdrawn: readonly Statement[];
}

const later = (data: Case, minutes: number) =>
  new Date(Date.parse(data.updated_at) + DELAY_MS + minutes * 60_000).toISOString();

export function withStatements(data: Case, { current, withdrawn }: StatementLog): Case {
  const toOutcome = (statement: Statement, at: string): CaseOutcome => ({
    ...statement,
    at,
    stated_by: "operator",
    evidence: "recorded",
  });
  const toEvent = (kind: "outcome" | "withdrawn", outcome: CaseOutcome, at: string): CaseEvent => ({
    id: `e_statement_${at}`,
    at,
    kind,
    summary: kind === "outcome" ? outcome.note : undefined,
    stated_by: "operator",
    outcome,
    evidence: "recorded",
  });
  const past = withdrawn.flatMap((statement, index) => {
    const stated = later(data, index * 2);
    const outcome = toOutcome(statement, stated);
    return [
      toEvent("outcome", outcome, stated),
      toEvent("withdrawn", outcome, later(data, index * 2 + 1)),
    ];
  });
  const total = data.events_total;
  const tracked = (events: CaseEvent[]) => ({
    events: [...data.events, ...events],
    events_total: total === undefined ? undefined : total + events.length,
  });
  if (!current) return { ...data, ...tracked(past) };

  const at = later(data, withdrawn.length * 2);
  const own = toOutcome(current, at);
  const ranked = [own, ...outcomes(data)].toSorted((a, b) => strengthOf(b) - strengthOf(a));
  const busy = data.state === "needs_operator" || data.state === "in_progress";
  const state: CaseState = busy ? data.state : current.kind;
  return {
    ...data,
    ...tracked([...past, toEvent("outcome", own, at)]),
    state,
    updated_at: busy ? data.updated_at : at,
    closed_at: busy ? undefined : at,
    path_kind: "main",
    outcome: ranked[0],
    other_outcomes: ranked.slice(1),
    main_path: [...data.main_path, STATEMENT_STEP],
    graph: {
      ...data.graph,
      nodes: [
        ...data.graph.nodes,
        { ...outcomeNode(own, -1, data.main_path.length + 1), id: "n_statement" },
      ],
    },
    steps: [
      ...data.steps,
      {
        id: STATEMENT_STEP,
        kind: "outcome",
        label: "",
        on_main_path: true,
        attached_to: null,
        attempts: [],
        attempts_total: 0,
        status_totals: {},
        waiting_operator: 0,
        worst_status: "completed",
      },
    ],
  };
}
