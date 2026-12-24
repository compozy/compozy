/** Nodes and connections of the case graph: the look of the Swarm graph, with totals and evidence. */
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";
import {
  BaseEdge,
  EdgeLabelRenderer,
  getSmoothStepPath,
  Handle,
  Position,
  type Edge,
  type EdgeProps,
  type Node,
  type NodeProps,
} from "@xyflow/react";

import { cn } from "@compozy/ui";

import { callerFacts, headOutcomes, nodeFacts, nodeName, positionText } from "../lib/case-graph";
import type { GraphDensity } from "../lib/case-graph-layout";
import { EVIDENCE_DASH } from "../lib/evidence-style";
import { number, plural } from "../lib/format";
import { outcomeCount, roleLabel } from "../lib/labels";
import type { Case, Evidence, GraphNode } from "../types";
import { OutcomeMark } from "./outcome-mark";
import { StepFace } from "./step-face";

export interface CaseNodeData extends Record<string, unknown> {
  data: Case;
  node: GraphNode;
  density: GraphDensity;
  vertical: boolean;
  width: number;
  height: number;
  dimmed: boolean;
  selected: boolean;
}

/** From the line to the center of its number. */
const LABEL_OFFSET = 14;

export interface CaseEdgeData extends Record<string, unknown> {
  evidence: Evidence;
  /** Shown on the line. Absent for one request: the arrow says it. */
  weight?: number;
  main: boolean;
  dimmed: boolean;
  selected: boolean;
  stroke: string;
  /** Moves the bend, so lines from two agents of one rank do not lie on each other. */
  bend: number;
  vertical: boolean;
}

export function NodeFace({ node, size }: { node: GraphNode; size: number }) {
  const kind = node.kind === "origin" || node.kind === "outcome" ? node.kind : "agent";
  return (
    <StepFace
      result={node.outcome}
      size={size}
      step={{
        kind,
        label: node.label ?? "",
        agent_name: node.agent_name ?? node.label,
        accessible: node.kind === "no_access" ? false : undefined,
      }}
    />
  );
}

/** Its place in the reading order of the path. It says nothing about who asked. */
function PathPosition({ node }: { node: GraphNode }) {
  const locale = useLocale();
  if (node.path_positions.length === 0) return null;
  return (
    <span className="absolute -top-2 -left-2 z-10 grid h-[1.7em] min-w-[1.7em] place-items-center rounded-pill bg-fg-2 px-[0.35em] text-micro font-semibold text-canvas tabular-nums">
      {positionText(node, locale)}
    </span>
  );
}

/** "Needs you" comes with the worst outcome, never in its place (BR-06). The second one has no room for words. */
function NodeOutcomes({ node, marksOnly }: { node: GraphNode; marksOnly: boolean }) {
  const locale = useLocale();
  return headOutcomes(node).map(({ status, count }, index) => {
    const text = outcomeCount(status, count, locale);
    return (
      <span
        className="inline-flex min-w-0 items-center gap-1 tabular-nums"
        key={status}
        title={text}
      >
        <OutcomeMark className="size-3 shrink-0" status={status} />
        {marksOnly ? null : (
          <span className="truncate">{index === 0 ? text : number(count, locale)}</span>
        )}
      </span>
    );
  });
}

const holdsAttempts = (node: GraphNode) => node.kind === "agent" || node.kind === "no_access";

function CardText({ view, asked }: { view: CaseNodeData; asked: readonly string[] }) {
  const locale = useLocale();
  const { data, node, dimmed } = view;
  const agent = holdsAttempts(node);
  const [fact] = nodeFacts(data, node, locale);
  const role = node.role ? roleLabel(node.role, locale) : null;
  return (
    <span className="flex min-w-0 flex-1 flex-col">
      <span
        className={cn(
          "truncate text-meta font-medium",
          dimmed ? "text-muted-foreground" : "text-fg-strong"
        )}
      >
        {role ? node.label : nodeName(data, node, locale)}
      </span>
      {role ? <span className="truncate text-micro text-muted-foreground">{role}</span> : null}
      {agent || fact ? (
        <span className="truncate text-micro text-muted-foreground">
          {agent
            ? plural(node.attempts_total, m.cases_attempts_one, m.cases_attempts_other, locale)
            : fact}
        </span>
      ) : null}
      {agent && asked.length > 0 ? (
        <span className="truncate text-micro text-muted-foreground">{asked.join(", ")}</span>
      ) : null}
      {agent ? (
        <span className="flex min-w-0 items-center gap-2 text-micro text-muted-foreground">
          <NodeOutcomes marksOnly={false} node={node} />
        </span>
      ) : null}
    </span>
  );
}

function CardNode({ view }: { view: CaseNodeData }) {
  const locale = useLocale();
  const { data, node, dimmed, selected } = view;
  const asked = callerFacts({ ...node, unknown_callers: 0 }, locale);
  return (
    <div
      className={cn(
        "relative flex items-center gap-2 rounded-md border px-2.5 transition-colors duration-fast ease-out motion-reduce:transition-none",
        selected
          ? "border-line-focus bg-canvas-soft ring-1 ring-line-focus"
          : dimmed
            ? "border-line bg-canvas"
            : "border-line-strong bg-canvas-soft hover:border-line-focus",
        node.kind === "outside" && "border-dashed bg-canvas"
      )}
      style={{ height: view.height, width: view.width }}
      title={[nodeName(data, node, locale), ...asked].join(". ")}
    >
      <PathPosition node={node} />
      <span className={cn("shrink-0", dimmed && "opacity-75")}>
        <NodeFace node={node} size={24} />
      </span>
      <CardText asked={asked} view={view} />
    </div>
  );
}

function AvatarNode({ view }: { view: CaseNodeData }) {
  const locale = useLocale();
  const { data, node, dimmed, selected } = view;
  return (
    <div
      className={cn(
        "relative grid place-items-center rounded-md border bg-canvas-soft",
        selected ? "border-line-focus ring-1 ring-line-focus" : "border-line-strong",
        node.kind === "outside" && "border-dashed",
        dimmed && "opacity-60"
      )}
      style={{ height: view.height, width: view.width }}
      title={nodeName(data, node, locale)}
    >
      <PathPosition node={node} />
      <NodeFace node={node} size={24} />
      <span className="absolute -right-1.5 -bottom-1.5 flex gap-0.5 rounded-pill bg-canvas empty:hidden">
        <NodeOutcomes marksOnly node={node} />
      </span>
    </div>
  );
}

const HANDLE = "!size-1 !min-h-0 !min-w-0 !border-0 !bg-transparent";

function Ends({ vertical }: { vertical: boolean }) {
  return (
    <>
      <Handle
        className={HANDLE}
        isConnectable={false}
        position={vertical ? Position.Top : Position.Left}
        type="target"
      />
      <Handle
        className={HANDLE}
        isConnectable={false}
        position={vertical ? Position.Bottom : Position.Right}
        type="source"
      />
    </>
  );
}

export function CaseNodeView({ data }: NodeProps<Node<CaseNodeData>>) {
  return (
    <>
      {data.density === "card" ? <CardNode view={data} /> : <AvatarNode view={data} />}
      <Ends vertical={data.vertical} />
    </>
  );
}

/** A request with no recorded caller. It never reaches an agent (BR-13). */
export function LooseEndView({ data }: NodeProps<Node<{ vertical: boolean }>>) {
  return (
    <>
      <span
        aria-hidden="true"
        className="grid size-[1.85em] place-items-center rounded-pill border border-dotted border-line-focus bg-canvas text-xs font-medium text-muted-foreground"
      >
        ?
      </span>
      <Ends vertical={data.vertical} />
    </>
  );
}

export function CaseEdgeView({ id, markerEnd, data, ...ends }: EdgeProps<Edge<CaseEdgeData>>) {
  const locale = useLocale();
  if (!data) return null;
  const { sourceX, sourceY, targetX, targetY } = ends;
  const bendX = (sourceX + targetX) / 2 + data.bend;
  const bendY = (sourceY + targetY) / 2 + data.bend;
  const [path] = getSmoothStepPath({
    ...ends,
    borderRadius: 8,
    centerX: data.vertical ? undefined : bendX,
    centerY: data.vertical ? bendY : undefined,
  });
  // Lines of one agent share the way to the bend, so the number goes beside the last stretch.
  const [x, y] = data.vertical
    ? [targetX + LABEL_OFFSET, (bendY + targetY) / 2]
    : [(bendX + targetX) / 2, targetY - LABEL_OFFSET];
  return (
    <>
      <BaseEdge
        id={id}
        interactionWidth={18}
        markerEnd={markerEnd}
        path={path}
        style={{
          stroke: data.stroke,
          strokeDasharray: EVIDENCE_DASH[data.evidence],
          strokeLinecap: "round",
          strokeWidth: data.main ? 2.25 : 1.25,
        }}
      />
      {data.weight ? (
        <EdgeLabelRenderer>
          <div
            className={cn(
              "nodrag nopan pointer-events-none absolute rounded-pill border bg-canvas px-1.5 py-0.5 text-micro tabular-nums",
              data.selected
                ? "border-brand-strong font-medium text-brand-strong"
                : data.dimmed
                  ? "border-line text-muted-foreground"
                  : "border-line-strong text-fg"
            )}
            style={{ transform: `translate(-50%, -50%) translate(${x}px, ${y}px)` }}
          >
            {number(data.weight, locale)}
          </div>
        </EdgeLabelRenderer>
      ) : null}
    </>
  );
}
