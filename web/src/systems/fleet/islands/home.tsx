/** The home of an always-on agent: a cabin at the back of a wooden deck. The agent stands on the deck. */
import type { FleetSession, SeatArtProps } from "../contract";
import { ownerIdOf } from "../layout/ids";
import { homeUrl, type HomeName } from "./art";
import type { Point } from "./geometry";
import { BOX, FEET, SCALE } from "./home-reach";
import { pick } from "./random";
import "./palette.css";
import "./art.css";

const SMOKE: Partial<Record<HomeName, Point>> = {
  "home-chimney": { x: 73, y: 7 },
  "home-flowers": { x: 113, y: 18 },
};

const NAMES: readonly HomeName[] = ["home-chimney", "home-pot", "home-flag", "home-flowers"];
/** Each home has a second roof tone. */
const HOMES = NAMES.flatMap(name => [
  { name, second: false },
  { name, second: true },
]);
/** Gives the homes of one computer different roofs as often as possible. */
const HOME_SALT = 1_530_866;

const outline = (...points: readonly (readonly [number, number])[]) =>
  `M${points.map(point => point.join(" ")).join("L")}Z`;

const WINDOW = outline([112, 78], [123, 73], [123, 89], [112, 94]);

/** The same home in five flat parts, for a view from far away. */
const FAR = {
  whole: outline(
    [0, 108],
    [31, 92],
    [31, 54],
    [62, 27],
    [116, 3],
    [150, 54],
    [142, 92],
    [176, 108],
    [176, 119],
    [88, 165],
    [0, 119]
  ),
  deck: outline([0, 108], [88, 65], [176, 108], [88, 153]),
  edge: outline([0, 108], [88, 153], [176, 108], [176, 119], [88, 165], [0, 119]),
  gable: outline([41, 94], [41, 50], [62, 27], [96, 80], [96, 117]),
  wall: outline([96, 80], [142, 56], [142, 94], [96, 117]),
  roof: outline([62, 27], [116, 3], [150, 54], [94, 81]),
  eave: outline([62, 27], [31, 54], [36, 58], [64, 34]),
};

/** The agent gives the id, so its home stays the same when it gets another session. */
const homeOf = (session: FleetSession) => pick(HOMES, ownerIdOf(session), "home", HOME_SALT);

function Smoke({ at }: { at: Point }) {
  return <path className="is-smoke" d={`M${at.x} ${at.y}c-7-6 6-10 1-17s6-9 2-15`} />;
}

export function HomeArt({ seat, session, detail }: SeatArtProps) {
  if (!seat.home) return null;
  const { name, second } = homeOf(session);
  const paused = session.alwaysOn?.pausedReason !== undefined;
  const quiet = session.state === "asleep" && !paused;
  const smoke = SMOKE[name];
  return (
    <svg
      aria-hidden="true"
      className="is-home absolute overflow-visible"
      data-paused={paused || undefined}
      data-quiet={quiet || undefined}
      data-roof={`${name}${second ? "-2" : ""}`}
      height={BOX.height * SCALE}
      style={{ left: -FEET.x * SCALE, top: -FEET.y * SCALE }}
      viewBox={`0 0 ${BOX.width} ${BOX.height}`}
      width={BOX.width * SCALE}
    >
      {detail === "far" ? (
        <>
          <path className="is-home-outline" d={FAR.whole} />
          <path className="is-home-edge" d={FAR.edge} />
          <path className="is-home-deck" d={FAR.deck} />
          <path className="is-home-gable" d={FAR.gable} />
          <path className="is-home-wall" d={FAR.wall} />
          <path className="is-home-roof" d={FAR.eave} />
          <path className="is-home-roof" d={FAR.roof} />
        </>
      ) : (
        <>
          {smoke && !paused && !quiet ? <Smoke at={smoke} /> : null}
          <image height={BOX.height} href={homeUrl(name, second)} width={BOX.width} />
          {paused || quiet ? <path className="is-home-dark" d={WINDOW} /> : null}
        </>
      )}
    </svg>
  );
}
