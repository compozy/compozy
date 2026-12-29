/** The windows of an office. All windows of one office show the same place outside. */
import { useId } from "react";

import type { WindowKind, WindowView } from "./character";
import { at, HALF_WIDTH, polygon } from "./iso";
import type { WallThing } from "./wall-plan";
import { OnWall } from "./wall-finish";

const FRAME = 4;
const SILL = { over: 4, height: 5 };

interface ViewProps {
  name: WindowView;
  width: number;
  height: number;
}

const HOUSES = [0.3, 0.52, 0.38, 0.64, 0.26, 0.46, 0.58, 0.34];
const HOUSE = 13;

/** What stands outside, from the lower side of the glass. */
function View({ name, width, height }: ViewProps) {
  const count = Math.ceil(width / HOUSE);
  switch (name) {
    case "city":
      return (
        <>
          {[0, 1].map(row => (
            <path
              className={row === 0 ? "of-view-far" : "of-view-near"}
              d={Array.from({ length: count }, (_, index) => {
                const share = HOUSES[(index * 3 + row * 2) % HOUSES.length]! - row * 0.16;
                const x = index * HOUSE + row * (HOUSE / 2);
                return `M${x} 0v${(-height * share).toFixed(1)}h${HOUSE - 2}V0z`;
              }).join("")}
              key={row}
            />
          ))}
        </>
      );
    case "hills":
      return (
        <>
          <path
            className="of-view-far"
            d={`M0 0V${-height * 0.36}Q${width * 0.24} ${-height * 0.78} ${width * 0.5} ${-height * 0.38}T${width} ${-height * 0.44}V0z`}
          />
          <path
            className="of-view-near"
            d={`M0 0V${-height * 0.14}Q${width * 0.4} ${-height * 0.44} ${width} ${-height * 0.12}V0z`}
          />
        </>
      );
    case "trees":
      return (
        <>
          <path className="of-view-far" d={`M0 0V${-height * 0.3}H${width}V0z`} />
          {Array.from({ length: Math.ceil(width / 17) }, (_, index) => (
            <circle
              className="of-view-near"
              cx={index * 17 + 6}
              cy={-height * (0.16 + (index % 3) * 0.1)}
              key={index}
              r={11 + (index % 2) * 3}
            />
          ))}
        </>
      );
    case "sea":
      return (
        <>
          <path className="of-view-far" d={`M0 0V${-height * 0.4}H${width}V0z`} />
          <path
            className="of-view-boat"
            d={`M${width * 0.6} ${-height * 0.42}v${-height * 0.26}l9 ${height * 0.24}zM${width * 0.6 - 6} ${-height * 0.4}h17l-4 5h-9z`}
          />
          <path className="of-view-near" d={`M0 0V${-height * 0.13}H${width}V0z`} />
        </>
      );
  }
}

/** The outline of the glass. `grow` moves it out, for the frame. */
function outline(kind: WindowKind, width: number, height: number, grow: number): string {
  const [left, right] = [-grow, width + grow];
  const [top, low] = [-height - grow, grow];
  if (kind === "round") {
    const r = width / 2 + grow;
    return `M${left} ${-height / 2}a${r} ${r} 0 1 1 ${r * 2} 0a${r} ${r} 0 1 1 ${-r * 2} 0z`;
  }
  if (kind === "arch") {
    const r = width / 2 + grow;
    return `M${left} ${low}V${top + r * 0.8}A${r} ${r * 0.8} 0 0 1 ${right} ${top + r * 0.8}V${low}z`;
  }
  return `M${left} ${low}V${top}H${right}V${low}z`;
}

function bars(kind: WindowKind, width: number, height: number): string {
  const middle = -height / 2;
  switch (kind) {
    case "wide":
      return `M${width / 3} 0V${-height}M${(width * 2) / 3} 0V${-height}`;
    case "blind":
    case "curtain":
      return `M${width / 2} 0V${-height}`;
    case "round":
      return `M0 ${middle}H${width}M${width / 2} 0V${-height}`;
    case "grid":
      return `M0 ${middle}H${width}M${width / 2} 0V${-height}`;
    case "arch":
      return `M${width / 2} 0V${-height}M0 ${-height * 0.58}H${width}`;
  }
}

const BLIND = { slats: 6, step: 4.4 };
const CURTAIN = 15;

/** What hangs in front of the glass. */
function Cover({ kind, width, height }: { kind: WindowKind; width: number; height: number }) {
  if (kind === "blind") {
    const rows = Array.from({ length: BLIND.slats }, (_, i) => -height + i * BLIND.step);
    return (
      <>
        <rect
          className="of-blind"
          height={BLIND.slats * BLIND.step}
          width={width}
          x={0}
          y={-height}
        />
        <path className="of-wall-line" d={rows.map(y => `M0 ${y}H${width}`).join("")} />
      </>
    );
  }
  if (kind !== "curtain") return null;
  const [top, low, drop] = [-height - FRAME - 3, SILL.height + 3, CURTAIN];
  return (
    <>
      <path
        className="of-curtain"
        d={
          `M-7 ${top}H${drop}Q${drop - 1} ${-height * 0.4} ${drop - 9} ${low}H-7z` +
          `M${width + 7} ${top}H${width - drop}Q${width - drop + 1} ${-height * 0.4} ${width - drop + 9} ${low}H${width + 7}z`
        }
      />
      <path
        className="of-curtain-fold"
        d={`M0 ${top + 3}V${low - 3}M7 ${top + 3}Q7 -20 3 ${low - 3}M${width} ${top + 3}V${low - 3}M${width - 7} ${top + 3}Q${width - 7} -20 ${width - 3} ${low - 3}`}
      />
      <path className="of-rod" d={`M-10 ${top}H${width + 10}`} />
    </>
  );
}

interface WindowProps {
  pane: WallThing;
  kind: WindowKind;
  view: WindowView;
  far: boolean;
}

export function RoomWindow({ pane, kind, view, far }: WindowProps) {
  const id = useId();
  const outer = (pane.to - pane.from) * HALF_WIDTH;
  const tall = pane.high - pane.low;
  const width = outer - FRAME * 2;
  const height = kind === "round" ? width : tall - FRAME * 2;
  const glass = outline(kind, width, height, 0);
  const lift = pane.low + FRAME + (tall - FRAME * 2 - height) / 2;
  return (
    <OnWall from={pane.from} side={pane.side} to={pane.to}>
      <g transform={`translate(${FRAME} ${-lift})`}>
        <path className="of-window-frame" d={outline(kind, width, height, FRAME)} />
        <path className="of-window-sky" d={glass} />
        {far ? null : (
          <>
            <clipPath id={id}>
              <path d={glass} />
            </clipPath>
            <g clipPath={`url(#${id})`}>
              <View height={height} name={view} width={width} />
              <path
                className="of-window-shine"
                d={`M${width * 0.12} 0L${width * 0.42} ${-height}h9L${width * 0.12 + 9} 0z`}
              />
            </g>
            <path className="of-window-bar" d={bars(kind, width, height)} />
            <path className="of-window-line" d={glass} />
            {kind === "round" ? null : (
              <rect
                className="of-window-sill"
                height={SILL.height}
                rx={1.5}
                width={width + (FRAME + SILL.over) * 2}
                x={-FRAME - SILL.over}
                y={FRAME - 1}
              />
            )}
            <Cover height={height} kind={kind} width={width} />
          </>
        )}
      </g>
    </OnWall>
  );
}

/** Grid cells: where the light of a window starts on the floor, where it ends, and how it leans. */
const LIGHT = { start: 0.7, end: 2.7, lean: 0.55, inset: 0.12 };

export function WindowLight({ pane: { side, from, to } }: { pane: WallThing }) {
  const { start, end, lean, inset } = LIGHT;
  const point = (along: number, out: number) => (side === "left" ? at(out, along) : at(along, out));
  return (
    <polygon
      className="of-light"
      points={polygon(
        point(from + inset + lean * 0.4, start),
        point(to - inset + lean * 0.4, start),
        point(to - inset + lean, end),
        point(from + inset + lean, end)
      )}
    />
  );
}
