/** The graph that the server aggregates over every attempt of a case (BR-13). */
import type {
  Attempt,
  AttemptStatus,
  Case,
  CaseOutcome,
  GraphEdge,
  GraphNode,
  Link,
  Step,
} from "../model";

const NO_ACCESS = "n_no_access";
const agentId = (step: Step) => `n_${step.agent_name ?? step.id}_${step.role ?? "general"}`;
const outsideId = (title: string) => `n_outside_${title.toLowerCase().replaceAll(" ", "-")}`;

const node = (rest: Pick<GraphNode, "id" | "kind"> & Partial<GraphNode>): GraphNode => ({
  step_ids: [],
  path_positions: [],
  attempts_total: 0,
  status_totals: {},
  self_requests: 0,
  operator_requests: 0,
  unknown_callers: 0,
  waiting_operator: 0,
  ...rest,
});

export const outcomeNode = (outcome: CaseOutcome, index: number, position?: number): GraphNode =>
  node({
    id: `n_outcome_${index}`,
    kind: "outcome",
    outcome,
    path_positions: position === undefined ? [] : [position],
  });

interface GraphInput {
  steps: readonly Step[];
  links: readonly Link[];
  main_path: readonly string[];
  outcomes: readonly CaseOutcome[];
  signals: number;
  origin: string;
  rank: (attempt: Attempt) => AttemptStatus;
  worst: readonly AttemptStatus[];
}

/** The link that first brought a step of the path into the case. A message to it comes later. */
function entries({ steps, links, main_path }: GraphInput): ReadonlySet<string> {
  const path = new Set(main_path);
  return new Set(
    steps.flatMap(step => {
      if (!path.has(step.id)) return [];
      const own = new Set(step.attempts.map(item => item.id));
      const chosen = step.attempts.find(item => item.id === step.chosen_attempt_id);
      const first = chosen?.relation?.kind === "resumed" ? chosen.relation.to : chosen?.id;
      const inbound = links.filter(
        link => own.has(link.to) && !own.has(link.from) && link.kind !== "returned"
      );
      const entry = inbound.find(link => link.to === first) ?? inbound[0];
      return entry ? [entry.id] : [];
    })
  );
}

export function graphOf(input: GraphInput): Case["graph"] {
  const { steps, links, main_path, outcomes, rank, worst } = input;
  const position = (id: string) => main_path.indexOf(id) + 1;
  const nodes = new Map<string, GraphNode>();
  const edges = new Map<string, GraphEdge>();
  const owner = new Map<string, { nodeId: string; stepId: string }>();
  const put = (next: GraphNode) => {
    nodes.set(next.id, nodes.get(next.id) ?? next);
    return nodes.get(next.id) ?? next;
  };
  put(
    node({
      id: "origin",
      kind: "origin",
      label: input.origin,
      step_ids: ["origin"],
      path_positions: [1],
    })
  );
  for (const step of steps) {
    for (const attempt of step.attempts) {
      const denied = attempt.session?.accessible === false;
      const target = put(
        denied
          ? node({ id: NO_ACCESS, kind: "no_access" })
          : node({
              id: agentId(step),
              kind: "agent",
              label: step.label,
              agent_name: step.agent_name,
              role: step.role,
            })
      );
      owner.set(attempt.id, { nodeId: target.id, stepId: step.id });
      target.attempts_total += 1;
      if (attempt.waiting_on === "operator") target.waiting_operator += 1;
      const status = rank(attempt);
      target.status_totals[status] = (target.status_totals[status] ?? 0) + 1;
      if (target.step_ids.includes(step.id)) continue;
      target.step_ids.push(step.id);
      if (!denied && position(step.id) > 0) target.path_positions.push(position(step.id));
    }
  }
  outcomes.forEach((outcome, index) => {
    const place = index === 0 && position("outcome") > 0 ? position("outcome") : undefined;
    put(outcomeNode(outcome, index, place));
  });

  const main = entries(input);
  const connect = (
    edge: Pick<GraphEdge, "kind" | "from" | "to">,
    { count = 1, evidence, rule, onPath, stepId }: EdgeFact
  ) => {
    const id = `${edge.from}>${edge.to}`;
    const known = edges.get(id);
    const counts = { ...known?.evidence_counts };
    counts[evidence] = (counts[evidence] ?? 0) + count;
    edges.set(id, {
      ...edge,
      id,
      count: (known?.count ?? 0) + count,
      evidence: counts.derived ? "derived" : "recorded",
      evidence_counts: counts,
      rules: [...new Set([...(known?.rules ?? []), ...(rule ? [rule] : [])])],
      on_main_path: Boolean(known?.on_main_path) || onPath,
      step_ids: [...new Set([...(known?.step_ids ?? []), stepId])],
    });
  };

  for (const link of links) {
    const target = owner.get(link.to);
    if (!target || link.kind === "returned" || link.evidence === "unknown") continue;
    const fact: EdgeFact = {
      evidence: link.evidence,
      rule: link.rule,
      onPath: main.has(link.id),
      stepId: target.stepId,
    };
    if (link.kind === "collected") {
      const edge = { kind: "signals", from: "origin", to: target.nodeId } as const;
      if (!edges.has(`origin>${target.nodeId}`)) connect(edge, { ...fact, count: input.signals });
      continue;
    }
    // A proposal that was picked comes from the origin. Nobody asked the agent for it.
    if (link.kind === "picked" || link.kind === "queued") continue;
    const from = link.sender
      ? put(node({ id: outsideId(link.sender.title), kind: "outside", label: link.sender.title }))
          .id
      : owner.get(link.from)?.nodeId;
    if (!from) continue;
    if (from === target.nodeId) {
      const own = nodes.get(from);
      if (own) own.self_requests += 1;
      continue;
    }
    connect({ kind: "requests", from, to: target.nodeId }, fact);
  }

  const called = new Set(
    links.flatMap(link =>
      link.kind === "returned" || link.evidence === "unknown" ? [] : [link.to]
    )
  );
  for (const attempt of steps.flatMap(step => step.attempts)) {
    const target = nodes.get(owner.get(attempt.id)?.nodeId ?? "");
    if (target && !called.has(attempt.id)) target.unknown_callers += 1;
  }
  outcomes.forEach((outcome, index) => {
    const from = owner.get(outcome.attempt_id ?? "");
    if (!from) return;
    connect(
      { kind: "result", from: from.nodeId, to: `n_outcome_${index}` },
      {
        evidence: outcome.evidence === "recorded" ? "recorded" : "derived",
        rule: outcome.kind === "pull_request" ? "session_branch" : undefined,
        onPath: index === 0,
        stepId: from.stepId,
      }
    );
  });
  const list = [...nodes.values()].map(item => ({
    ...item,
    worst_status: worst.find(status => item.status_totals[status]),
  }));
  return { nodes: list, edges: [...edges.values()] };
}

interface EdgeFact {
  count?: number;
  evidence: "recorded" | "derived";
  rule?: string;
  onPath: boolean;
  stepId: string;
}
