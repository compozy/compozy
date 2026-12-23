/** Hand-overs between lanes. Decoration: the text of each attempt carries the same facts. */
import { EVIDENCE_DASH, EVIDENCE_STROKE } from "../case-tracking-shared/evidence-style";
import type { HandOver, TimeAxis } from "./lane-layout";

/** Length of a loose end: it stops short of the lane above. */
const LOOSE = 0.8;

export function LaneConnectors({
  items,
  axis,
  width,
  laneHeight,
}: {
  items: readonly HandOver[];
  axis: TimeAxis;
  width: number;
  laneHeight: number;
}) {
  const middle = (lane: number) => lane * laneHeight + laneHeight / 2;
  return (
    <svg
      aria-hidden="true"
      className="pointer-events-none absolute inset-0 size-full overflow-visible"
    >
      {items.map(item => {
        const x = axis.at(item.at) * width;
        const down = item.fromLane === null || item.toLane > item.fromLane;
        const from =
          item.fromLane === null
            ? middle(item.toLane) - laneHeight * LOOSE
            : middle(item.fromLane) + (down ? 12 : -12);
        const to = middle(item.toLane) + (down ? -14 : 14);
        const back = down ? -4 : 4;
        return (
          <g key={item.id} opacity={item.main || item.evidence !== "recorded" ? 1 : 0.6}>
            <line
              stroke={EVIDENCE_STROKE[item.evidence]}
              strokeDasharray={EVIDENCE_DASH[item.evidence]}
              strokeLinecap="round"
              strokeWidth={item.evidence === "unknown" ? 2 : item.main ? 1.75 : 1.25}
              x1={x}
              x2={x}
              y1={from}
              y2={to}
            />
            <path
              d={`M${x - 3.5} ${to + back}L${x} ${to}L${x + 3.5} ${to + back}`}
              fill="none"
              stroke={EVIDENCE_STROKE[item.evidence]}
              strokeLinecap="round"
              strokeWidth="1.5"
            />
            {item.evidence === "unknown" ? (
              <text
                className="fill-muted-foreground text-xs"
                textAnchor="end"
                x={x - 6}
                y={from + 6}
              >
                ?
              </text>
            ) : null}
          </g>
        );
      })}
    </svg>
  );
}
