/** The answer of the server after the operator states or withdraws a result (BR-01, BR-02 and BR-05). */
import type { Case, CaseEvent, CaseOutcome, CaseState } from "../model";
import { outcomesIn, STATEMENT_STEP, type Statement } from "../statement";
import { outcomeNode } from "./graph";

const DELAY_MS = 8 * 60_000;
const STRENGTH = { resolved: 3, no_action: 1 } as const;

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
    strength: STRENGTH[statement.kind],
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
  const ranked = [own, ...outcomesIn(data)].toSorted((a, b) => b.strength - a.strength);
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
