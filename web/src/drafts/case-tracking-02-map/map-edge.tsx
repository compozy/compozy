import { BaseEdge, EdgeLabelRenderer, getBezierPath, type EdgeProps } from "@xyflow/react";

import { EVIDENCE_DASH } from "../case-tracking-shared/evidence-style";
import type { Evidence } from "../case-tracking-shared/model";
import { NODE_H } from "./map-layout";

export interface MapEdgeData extends Record<string, unknown> {
  evidence: Evidence;
  main: boolean;
  label?: string;
}

/** Longer than one column: the line would pass behind a card, so it runs between the rows. */
const LONG_PX = 120;
const RADIUS = 8;

function channelPath({ sourceX: x1, sourceY: y1, targetX: x2, targetY: y2 }: EdgeProps): string {
  const turn = x1 + 18;
  const channel = y2 - NODE_H / 2 - 10;
  const drop = x2 + 28;
  return [
    `M${x1} ${y1}H${turn - RADIUS}Q${turn} ${y1} ${turn} ${y1 + RADIUS}`,
    `V${channel - RADIUS}Q${turn} ${channel} ${turn + RADIUS} ${channel}`,
    `H${drop - RADIUS}Q${drop} ${channel} ${drop} ${channel + RADIUS}V${y2 - NODE_H / 2}`,
  ].join("");
}

export function MapEdge(props: EdgeProps) {
  const { evidence, main, label } = props.data as MapEdgeData;
  const [bezier, labelX, labelY] = getBezierPath({ ...props, curvature: 0.3 });
  const long = props.targetX - props.sourceX > LONG_PX && props.targetY > props.sourceY + 20;
  const path = long ? channelPath(props) : bezier;
  return (
    <>
      <BaseEdge
        id={props.id}
        path={path}
        style={{
          stroke: main ? "var(--color-fg-2)" : "var(--color-indicator)",
          strokeWidth: main ? 2 : 1.25,
          strokeDasharray: EVIDENCE_DASH[evidence],
          strokeLinecap: "round",
        }}
      />
      {label ? (
        <EdgeLabelRenderer>
          <span
            className="pointer-events-none absolute text-micro whitespace-nowrap text-muted-foreground"
            style={{
              // Above the line, so the label never covers the dashes that carry the evidence.
              transform: `translate(-50%, -100%) translate(${labelX}px, ${labelY - 5}px)`,
            }}
          >
            {label}
          </span>
        </EdgeLabelRenderer>
      ) : null}
    </>
  );
}
