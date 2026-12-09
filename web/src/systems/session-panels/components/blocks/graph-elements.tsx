import { cn } from "@compozy/ui";
import {
  BaseEdge,
  EdgeLabelRenderer,
  getSmoothStepPath,
  Handle,
  Position,
  type EdgeProps,
  type NodeProps,
} from "@xyflow/react";

import type { PanelGraphEdgeData, PanelGraphNodeData } from "../../lib/panel-graph-layout";
import { PanelMemberAvatar } from "./panel-member-avatar";

const HANDLE_CLASS = "!size-1.5 !border-line !bg-indicator";

/** A graph weight as a short count: integers plain, fractions to one decimal. */
export function formatGraphWeight(weight: number): string {
  return Number.isInteger(weight) ? String(weight) : weight.toFixed(1);
}

function AvatarNode({ data }: { data: PanelGraphNodeData }) {
  const { node, dimmed, selected, showName } = data;
  return (
    <div
      className={cn(
        "relative flex size-7 items-center justify-center rounded-pill",
        selected && "ring-1 ring-line-focus",
        dimmed && "opacity-60"
      )}
      title={node.title}
    >
      <PanelMemberAvatar name={node.title} size={24} />
      {showName ? (
        <span className="pointer-events-none absolute top-full left-1/2 mt-0.5 max-w-32 -translate-x-1/2 truncate rounded-xxs border border-line bg-popover px-1 text-micro text-fg-strong shadow-card">
          {node.title}
        </span>
      ) : null}
    </div>
  );
}

function LabeledNode({ data }: { data: PanelGraphNodeData }) {
  const { node, density, dimmed, selected } = data;
  const compact = density === "compact";
  return (
    <div
      className={cn(
        "flex items-center gap-2 rounded-md border px-2 transition-colors duration-fast ease-out",
        compact ? "h-7 w-[116px]" : "h-10 w-[166px]",
        selected
          ? "border-line-focus bg-canvas-soft ring-1 ring-line-focus"
          : dimmed
            ? "border-line bg-canvas"
            : "border-line-strong bg-canvas-soft hover:border-line-focus"
      )}
      title={node.title}
    >
      <span className={cn("shrink-0", dimmed && "opacity-75")}>
        <PanelMemberAvatar name={node.title} size={compact ? 18 : 20} />
      </span>
      <span
        className={cn(
          "min-w-0 flex-1 truncate font-medium",
          compact ? "text-micro" : "text-meta",
          dimmed ? "text-muted-foreground" : "text-fg-strong"
        )}
      >
        {node.title}
      </span>
    </div>
  );
}

/** A read-only graph node: member identity by name, with the name when it fits. */
export function PanelGraphNodeView({ data }: NodeProps) {
  const nodeData = data as PanelGraphNodeData;
  return (
    <div data-dimmed={nodeData.dimmed ? "true" : undefined} data-graph-node={nodeData.node.id}>
      <Handle
        className={HANDLE_CLASS}
        isConnectable={false}
        position={Position.Top}
        type="target"
      />
      {nodeData.density === "avatar" ? (
        <AvatarNode data={nodeData} />
      ) : (
        <LabeledNode data={nodeData} />
      )}
      <Handle
        className={HANDLE_CLASS}
        isConnectable={false}
        position={Position.Bottom}
        type="source"
      />
    </div>
  );
}

function edgeStroke(selected: boolean, dimmed: boolean): string {
  if (selected) return "var(--color-fg-strong)";
  return dimmed ? "var(--color-line)" : "var(--color-line-strong)";
}

/** A weighted edge: thicker with weight, with its count when above one or selected. */
export function PanelGraphEdgeView({
  id,
  sourceX,
  sourceY,
  targetX,
  targetY,
  sourcePosition,
  targetPosition,
  data,
}: EdgeProps) {
  const edgeData = data as PanelGraphEdgeData | undefined;
  const weight = edgeData?.link.weight ?? 1;
  const dimmed = edgeData?.dimmed === true;
  const selected = edgeData?.selected === true;
  const [path, labelX, labelY] = getSmoothStepPath({
    sourceX,
    sourceY,
    targetX,
    targetY,
    sourcePosition,
    targetPosition,
    borderRadius: 8,
  });
  const strokeWidth = dimmed && !selected ? 1.25 : Math.min(2.8, 1.2 + weight * 0.35);
  return (
    <>
      <BaseEdge id={id} path={path} style={{ stroke: edgeStroke(selected, dimmed), strokeWidth }} />
      {weight > 1 || selected ? (
        <EdgeLabelRenderer>
          <div
            className={cn(
              "nodrag nopan pointer-events-none absolute rounded-pill border bg-canvas px-1.5 py-0.5 text-micro tabular-nums",
              selected
                ? "border-line-strong font-medium text-fg-strong"
                : dimmed
                  ? "border-line text-muted-foreground"
                  : "border-line-strong text-fg"
            )}
            data-graph-weight={formatGraphWeight(weight)}
            style={{ transform: `translate(-50%, -50%) translate(${labelX}px, ${labelY}px)` }}
          >
            {formatGraphWeight(weight)}
          </div>
        </EdgeLabelRenderer>
      ) : null}
    </>
  );
}
