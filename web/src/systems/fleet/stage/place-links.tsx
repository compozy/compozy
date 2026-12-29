/** Lines between two places: recent messages with an envelope, and children started elsewhere. */
import { useLocale } from "@compozy/i18n/react";
import { useEffect, useRef } from "react";

import type { Detail } from "../contract";
import { MESSAGE_WINDOW_SECONDS } from "../lib/selectors";
import { curveAt, curvePath, type Curve } from "../layout/curve";
import type { PlaceLink } from "../layout/links";
import { arrowPath } from "./family-curve";
import type { LinkSpot } from "./link-plan";
import { wordOf } from "./link-word";

/** The oldest message that still draws keeps this much ink. */
const OLDEST_INK = 0.45;
const SPARK_MS = 3200;
const SPARK_STEPS = 24;
const ARROW_SCALE = 1.5;

function inkOf(link: PlaceLink): number {
  if (link.ageSeconds === null) return 0.7;
  return 1 - (1 - OLDEST_INK) * Math.min(1, link.ageSeconds / MESSAGE_WINDOW_SECONDS);
}

function Envelope() {
  return (
    <svg aria-hidden="true" className="fv-envelope" viewBox="0 0 36 27">
      <rect height="23" rx="3.5" width="32" x="2" y="2" />
      <path d="M3.5 5 18 15.5 32.5 5" />
      <path d="M4 23.5 13.5 13 M32 23.5 22.5 13" opacity="0.55" />
    </svg>
  );
}

/** A small light that runs along the line, in the direction of the message. */
function Spark({ curve }: { curve: Curve }) {
  const ref = useRef<HTMLSpanElement>(null);
  useEffect(() => {
    const node = ref.current;
    if (!node) return;
    const frames = Array.from({ length: SPARK_STEPS + 1 }, (_, index) => {
      const t = index / SPARK_STEPS;
      const { x, y } = curveAt(curve, t);
      return {
        transform: `translate(${x}px, ${y}px) scale(var(--fv-inv))`,
        opacity: index === 0 || index === SPARK_STEPS ? 0 : 1,
      };
    });
    const run = node.animate(frames, { duration: SPARK_MS, iterations: Infinity });
    return () => run.cancel();
  }, [curve]);
  return <span aria-hidden="true" className="fv-spark" ref={ref} />;
}

export interface PlaceLinksProps {
  links: readonly PlaceLink[];
  rootOfSeat: (seatId: string) => string;
  detail: Detail;
  world: { width: number; height: number };
  /** Newest lines that carry a moving light. Zero without motion and in a hidden window. */
  sparks: number;
  spots: ReadonlyMap<string, LinkSpot>;
}

export function PlaceLinks({ links, rootOfSeat, detail, world, sparks, spots }: PlaceLinksProps) {
  const locale = useLocale();
  if (links.length === 0) return null;
  const newest = (detail === "far" ? [] : [...links])
    .filter(link => link.type === "message")
    .sort((a, b) => (a.ageSeconds ?? 0) - (b.ageSeconds ?? 0))
    .slice(0, sparks);
  return (
    <div aria-hidden="true" className="fv-links">
      <svg
        className="absolute top-0 left-0 overflow-visible"
        height={world.height}
        width={world.width}
      >
        {links.map(link => (
          <g
            data-type={link.type}
            key={link.id}
            opacity={detail === "far" ? undefined : inkOf(link)}
            className="fv-link"
            data-from={link.fromComputerId}
            data-to={link.toComputerId}
            data-from-seat={link.fromSeatId}
            data-to-seat={link.toSeatId}
            data-root={rootOfSeat(link.fromSeatId)}
            data-root-to={rootOfSeat(link.toSeatId)}
          >
            <path className="fv-link-glow" d={curvePath(link.points)} />
            <path className="fv-link-line" d={curvePath(link.points)} />
            {detail === "far" && link.bothWays ? null : (
              <path className="fv-link-arrow" d={arrowPath(link.points, ARROW_SCALE)} />
            )}
          </g>
        ))}
      </svg>
      {newest.map(link => (
        <span
          data-root={rootOfSeat(link.fromSeatId)}
          data-root-to={rootOfSeat(link.toSeatId)}
          key={link.id}
        >
          <Spark curve={link.points} />
        </span>
      ))}
      {links.map(link => {
        const spot = spots.get(link.id);
        if (!spot) return null;
        const middle = curveAt(link.points, spot.at);
        if (link.type === "parent" && detail === "far") return null;
        return (
          <span
            className="fv-link-label"
            data-from={link.fromComputerId}
            data-to={link.toComputerId}
            data-root={rootOfSeat(link.fromSeatId)}
            data-root-to={rootOfSeat(link.toSeatId)}
            key={link.id}
            style={{ left: middle.x, top: middle.y }}
          >
            {link.type === "message" ? <Envelope /> : null}
            {spot.word ? (
              <span className="fv-link-word">{wordOf(link, detail, locale)}</span>
            ) : null}
          </span>
        );
      })}
    </div>
  );
}
