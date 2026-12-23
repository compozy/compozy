/** Nodes and connections of the case graph: the look of the Swarm graph, with totals and evidence. */
import { useLocale } from "@compozy/i18n/react";
import { Lock } from "@compozy/ui/icons";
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

import { EVIDENCE_DASH } from "../case-tracking-shared/evidence-style";
import { number } from "../case-tracking-shared/format";
import { attemptsCount, outcomeCount, roleLabel } from "../case-tracking-shared/labels";
import { OutcomeMark, StepFace } from "../case-tracking-shared/marks";
import type { Case, Evidence, GraphNode, Step } from "../case-tracking-shared/model";
import { callerFacts, headOutcomes, nodeFacts, nodeName, positionText } from "./graph-text";
import type { GraphDensity } from "./graph-layout";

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

const STEP_KIND: Record<GraphNode["kind"], Step["kind"]> = {
  origin: "origin",
  outcome: "outcome",
  agent: "agent",
  outside: "agent",
  no_access: "agent",
};

export function NodeFace({ node, size }: { node: GraphNode; size: number }) {
  if (node.kind === "no_access") {
    return (
      <span
        aria-hidden="true"
        className="grid shrink-0 place-items-center rounded-md bg-surface-2 text-fg-2"
        style={{ height: size, width: size }}
      >
        <Lock className="size-3" />
      </span>
    );
  }
  return (
    <StepFace
      result={node.outcome}
      size={size}
      step={{
        kind: STEP_KIND[node.kind],
        label: node.label ?? "",
        agent_name: node.agent_name ?? node.label,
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

/** "Needs you" comes with the worst outcome, never in its place (BR-06). Only the last one has room for its words. */
function NodeOutcomes({ data, node, marksOnly }: NodeOutcomesProps) {
  const locale = useLocale();
  const shown = headOutcomes(data, node);
  return shown.map(({ status, count }, index) => {
    const text = outcomeCount(status, count, locale);
    const short = marksOnly || index < shown.length - 1;
    return (
      <span
        className="inline-flex min-w-0 items-center gap-1 tabular-nums"
        key={status}
        title={text}
      >
        <OutcomeMark className="size-3 shrink-0" status={status} />
        {marksOnly ? null : (
          <span className="truncate">{short ? number(count, locale) : text}</span>
        )}
      </span>
    );
  });
}

interface NodeOutcomesProps {
  data: Case;
  node: GraphNode;
  marksOnly: boolean;
}

function CardNode({ data: view }: { data: CaseNodeData }) {
  const locale = useLocale();
  const { data, node, dimmed, selected } = view;
  const agent = node.kind === "agent" || node.kind === "no_access";
  const [fact] = nodeFacts(data, node, locale);
  const role = node.role ? roleLabel(node.role, locale) : null;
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
      <span className="flex min-w-0 flex-1 flex-col">
        <span
          className={cn(
            "text-meta font-medium",
            node.kind === "outcome" && !fact ? "line-clamp-2" : "truncate",
            dimmed ? "text-muted-foreground" : "text-fg-strong"
          )}
        >
          {role ? node.label : nodeName(data, node, locale)}
        </span>
        {role ? <span className="truncate text-micro text-muted-foreground">{role}</span> : null}
        {agent || fact ? (
          <span className="truncate text-micro text-muted-foreground">
            {agent ? attemptsCount(node.attempts_total, locale) : fact}
          </span>
        ) : null}
        {agent ? (
          <span className="flex min-w-0 items-center gap-2 text-micro text-muted-foreground">
            <NodeOutcomes data={data} marksOnly={false} node={node} />
          </span>
        ) : null}
      </span>
    </div>
  );
}

function AvatarNode({ data: view }: { data: CaseNodeData }) {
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
        <NodeOutcomes data={data} marksOnly node={node} />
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
      {data.density === "card" ? <CardNode data={data} /> : <AvatarNode data={data} />}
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
  const [path, x, y] = getSmoothStepPath({
    ...ends,
    borderRadius: 8,
    centerX: data.vertical ? undefined : (sourceX + targetX) / 2 + data.bend,
    centerY: data.vertical ? (sourceY + targetY) / 2 + data.bend : undefined,
  });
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
