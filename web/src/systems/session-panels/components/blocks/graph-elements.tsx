import { useLocale } from "@compozy/i18n/react";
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

import { formatGraphWeight } from "../../lib/panel-format";
import type { PanelGraphEdgeData, PanelGraphNodeData } from "../../lib/panel-graph-layout";
import { PanelMemberAvatar } from "./panel-member-avatar";

// Radial links start at the avatar center. The curve trims both tangents to the rim.
const CENTER_HANDLE = {
  top: "50%",
  bottom: "auto",
  transform: "none",
  width: 0,
  height: 0,
  minWidth: 0,
  minHeight: 0,
  border: 0,
};
const HANDLE_CLASS = "!size-1.5 !border-line !bg-indicator";

function AvatarNode({ data }: { data: PanelGraphNodeData }) {
  const { node, dimmed, selected, showName } = data;
  return (
    <div
      className={cn(
        "relative flex size-7 items-center justify-center rounded-pill bg-canvas ring-1 ring-line-strong",
        data.radial && "size-9",
        selected && "ring-1 ring-line-focus",
        dimmed && "opacity-60"
      )}
      title={node.title}
    >
      <PanelMemberAvatar name={node.title} size={data.radial ? 28 : 24} />
      {showName ? (
        <span
          className={cn(
            "pointer-events-none absolute left-1/2 max-w-20 -translate-x-1/2 truncate rounded-xs bg-canvas px-1 text-meta font-medium text-fg-strong",
            data.labelAbove ? "bottom-full mb-1" : "top-full mt-1"
          )}
        >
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
        style={nodeData.radial ? CENTER_HANDLE : undefined}
        className={nodeData.radial ? "opacity-0" : HANDLE_CLASS}
        isConnectable={false}
        position={Position.Top}
        type="target"
      />
      {nodeData.radial || nodeData.density === "avatar" ? (
        <AvatarNode data={nodeData} />
      ) : (
        <LabeledNode data={nodeData} />
      )}
      <Handle
        style={nodeData.radial ? CENTER_HANDLE : undefined}
        className={nodeData.radial ? "opacity-0" : HANDLE_CLASS}
        isConnectable={false}
        position={Position.Bottom}
        type="source"
      />
    </div>
  );
}

/** Bend along the directed normal so opposite messages take distinct routes. */
function mentionCurve(x1: number, y1: number, x2: number, y2: number): [string, number, number] {
  const dx = x2 - x1;
  const dy = y2 - y1;
  const distance = Math.hypot(dx, dy);
  if (distance < 1) {
    return [`M${x1 + 16} ${y1 - 11} c46 -30 46 52 0 22`, x1 + 48, y1];
  }
  const bend = Math.min(48, distance * 0.32);
  const cx = (x1 + x2) / 2 - (dy / distance) * bend;
  const cy = (y1 + y2) / 2 + (dx / distance) * bend;
  // Trim both ends along the tangents, clear of the avatar and its focus ring.
  const inset = 21 / Math.hypot(cx - x1, cy - y1);
  const ax = x1 + (cx - x1) * inset,
    ay = y1 + (cy - y1) * inset;
  const bx = x2 + (cx - x2) * inset,
    by = y2 + (cy - y2) * inset;
  return [`M${ax} ${ay} Q${cx} ${cy} ${bx} ${by}`, (ax + 2 * cx + bx) / 4, (ay + 2 * cy + by) / 4];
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
  markerEnd,
  data,
}: EdgeProps) {
  const locale = useLocale();

  const edgeData = data as PanelGraphEdgeData | undefined;
  const weight = edgeData?.link.weight ?? 1;
  const dimmed = edgeData?.dimmed === true;
  const selected = edgeData?.selected === true;
  const [path, labelX, labelY] = edgeData?.radial
    ? mentionCurve(sourceX, sourceY, targetX, targetY)
    : getSmoothStepPath({
        sourceX,
        sourceY,
        targetX,
        targetY,
        sourcePosition,
        targetPosition,
        borderRadius: 8,
      });
  const strokeWidth = dimmed && !selected ? 1.25 : Math.min(3.5, 1.2 + Math.max(0, weight) * 0.35);
  return (
    <>
      <BaseEdge
        id={id}
        path={path}
        markerEnd={markerEnd}
        style={{ stroke: edgeData?.stroke, strokeWidth }}
      />
      {edgeData?.showWeight ? (
        <EdgeLabelRenderer>
          <div
            className={cn(
              "nodrag nopan pointer-events-none absolute rounded-pill border bg-canvas px-1.5 py-0.5 text-micro tabular-nums",
              selected
                ? "border-brand-strong font-medium text-brand-strong"
                : dimmed
                  ? "border-line text-muted-foreground"
                  : "border-line-strong text-fg"
            )}
            data-graph-weight={formatGraphWeight(weight, locale)}
            style={{ transform: `translate(-50%, -50%) translate(${labelX}px, ${labelY}px)` }}
          >
            {formatGraphWeight(weight, locale)}
          </div>
        </EdgeLabelRenderer>
      ) : null}
    </>
  );
}
