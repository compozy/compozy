/**
 * The home of an always-on agent: a low round tower with a roof terrace. Its light is on while the
 * agent is on, with or without work. A paused agent has a dark home.
 */
import type { SeatArtProps } from "../contract";
import { HALF_HEIGHT, HALF_WIDTH, HOME_LEVEL, HOME_RADIUS, rise, SHOP_HEIGHT } from "./geometry";
import { buildingTone } from "./palette";
import { artUrl, farUrl } from "./sprites";
import { pick } from "./stable";

/** A circle on the grid is an ellipse on the screen. */
const HALF = {
  x: HOME_RADIUS * Math.SQRT2 * HALF_WIDTH,
  y: HOME_RADIUS * Math.SQRT2 * HALF_HEIGHT,
};
/** World pixels from the roof to the street. */
const HEIGHT = SHOP_HEIGHT + rise(HOME_LEVEL);
/** World pixels of the wall around the terrace. */
const PARAPET = 8;
/** Free pixels around the tower in each file. */
const PAD = 2;
const BOX = {
  left: -HALF.x - PAD,
  top: -HALF.y - PARAPET - PAD,
  width: (HALF.x + PAD) * 2,
  height: HALF.y * 2 + PARAPET + HEIGHT + PAD * 2,
};
const FACADES = ["home-a", "home-b"] as const;
const FACADE_SEED = 7;
/** The one detail on the terrace. It says whose home it is. */
const DETAILS = [
  { name: "roof-mast", width: 27.5, height: 71.5 },
  { name: "roof-dish", width: 33, height: 51 },
  { name: "roof-vane", width: 34.5, height: 58.5 },
  { name: "roof-tank", width: 30.5, height: 56.5 },
] as const;
const DETAIL_SEED = 19;
/** The foot of the detail: the back of the terrace, beside the character. */
const DETAIL_FOOT = { x: -51, y: -9 };

const IMAGE = {
  alt: "",
  className: "city-prop",
  decoding: "async",
  draggable: false,
} as const;

export function HomeBack({ session, detail }: SeatArtProps) {
  const dark = session.alwaysOn?.pausedReason !== undefined || session.state === "asleep";
  const tone = dark ? "night" : buildingTone(session);
  const facade = pick(FACADES, session.id, FACADE_SEED);
  const top = pick(DETAILS, session.id, DETAIL_SEED);
  const wallUrl = detail === "far" ? farUrl : artUrl;
  return (
    <span className="city-things" data-tone={tone}>
      <img {...IMAGE} src={wallUrl(`${facade}-${tone}`)} style={BOX} />
      {dark ? null : <img {...IMAGE} src={wallUrl(`${facade}-lit`)} style={BOX} />}
      {detail === "far" ? null : (
        <img
          {...IMAGE}
          src={artUrl(dark ? `${top.name}-night` : top.name)}
          style={{
            left: DETAIL_FOOT.x - top.width / 2,
            top: DETAIL_FOOT.y - top.height,
            width: top.width,
            height: top.height,
          }}
        />
      )}
    </span>
  );
}
