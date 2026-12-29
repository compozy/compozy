/** One painted thing of the city. Its file holds the light, so nothing here needs a filter. */
import type { CSSProperties } from "react";
import type { Point } from "./geometry";
import { PROP_BOXES, type PropName } from "./prop-boxes";
import { farUrl } from "./sprites";
import type { Motion } from "./zone-kit";

const FILES = import.meta.glob<string>("./art/props/*.webp", {
  eager: true,
  import: "default",
  query: "?url",
});

/** Maps a flat wheel to the plane that stands along the first or the second side of the grid. */
const UPRIGHT = { u: "matrix(0.877,0.48,0,1,0,0)", v: "matrix(0.877,-0.48,0,1,0,0)" };

export interface PropProps {
  name: PropName;
  at: Point;
  night?: boolean;
  /** The far view uses the small file and has no loops. */
  far?: boolean;
  motion?: Motion;
  /** The thing stands along the second side. Only a wheel needs it. */
  turned?: boolean;
  className?: string;
  style?: CSSProperties;
}

export function CityProp({ name, at, night, far, motion, turned, className, style }: PropProps) {
  const [left, top, width, height] = PROP_BOXES[name];
  const file = `${name}${night ? "-night" : ""}`;
  const url = far ? farUrl(file) : FILES[`./art/props/${file}.webp`];
  if (!url) throw new Error(`No city prop ${name}`);
  const wheel = name === "ferris-wheel";
  const image = (
    <img
      alt=""
      className={["city-prop", className].filter(Boolean).join(" ")}
      data-motion={far ? undefined : motion}
      decoding="async"
      draggable={false}
      src={url}
      style={
        wheel
          ? { left, top, width, height }
          : { left: at.x + left, top: at.y + top, width, height, ...style }
      }
    />
  );
  if (!wheel) return image;
  return (
    <span
      className="city-wheel"
      style={{ left: at.x, top: at.y, transform: turned ? UPRIGHT.v : UPRIGHT.u }}
    >
      {image}
    </span>
  );
}
