/**
 * The private office of an always-on agent: a pale floor on a low base, glass on the two back
 * sides, a door sign, a desk with two screens and one personal object. It never moves and it looks
 * lived in while the agent rests. Paused, its lights are off.
 */
import type { GridPoint, SeatArtProps } from "../contract";
import { art, type ArtName } from "./art";
import { at, LEVEL, line, pick, polygon, tile } from "./iso";
import { toneOf } from "./tones";

type HomeSession = SeatArtProps["session"];

/** Half a side of the floor. Two homes side by side keep a narrow way between them. */
const HALF = 1.17;
/** What shows of the base when the seat stands on the floor of the room. World pixels. */
const BASE = 9;
const GLASS = 34;
const THICK = 0.09;
/** A frame post stands at each end and between two panes. */
const PANES = 2;

const DESKS: readonly ArtName[] = ["home-mug", "home-plant", "home-papers", "home-book"];
const OBJECTS: readonly ArtName[] = [
  "own-cactus",
  "own-globe",
  "own-guitar",
  "own-telescope",
  "own-rocket",
  "own-books",
  "own-radio",
  "own-easel",
  "own-cat",
];
/** These two give neighbors in the drafts different things. A production map needs a real rule. */
const OBJECT_SALT = "own-i7c:";
const DESK_SALT = "desk-18y:";
/** The desk stands at the front left, so the chest of the agent stays free. */
const DESK = { x: -78, bottom: 41 };
/** The ground point of the personal object, from the middle of the floor. Grid cells. */
const OBJECT = { u: 0.68, v: -0.84, sink: 5 };

/** The door sign over the left glass. World pixels, along the glass. */
const SIGN = { v: 0.88, width: 27, height: 21, lift: 7, letter: 15 };
const SLOPE = 23 / 42;

const isPaused = (session: HomeSession) => session.alwaysOn?.pausedReason !== undefined;

/** The floor of a home belongs to the room, so the family lines go over it. */
export function HomeFloor({ seat }: { seat: GridPoint }) {
  const { u, v } = seat;
  const up = seat.level * LEVEL;
  const foot = up > 0 ? 0 : -BASE;
  const [left, back] = [u - HALF, v - HALF];
  const [right, front] = [u + HALF, v + HALF];
  const side = HALF * 2;
  return (
    <g>
      <polygon
        className="of-edge"
        fill="var(--of-home-left)"
        points={polygon(
          at(left, front, up),
          at(right, front, up),
          at(right, front, foot),
          at(left, front, foot)
        )}
      />
      <polygon
        className="of-edge"
        fill="var(--of-home-right)"
        points={polygon(
          at(right, front, up),
          at(right, back, up),
          at(right, back, foot),
          at(right, front, foot)
        )}
      />
      <polygon
        className="of-edge"
        fill="var(--of-home-floor)"
        points={tile(left, back, side, side, up)}
      />
    </g>
  );
}

/** From far a home is a small open box. Each box covers a part of the one behind it. */
function FarWalls() {
  return (
    <>
      <polygon
        className="of-edge"
        fill="var(--of-home-wall-left)"
        points={polygon(
          at(-HALF, -HALF),
          at(-HALF, HALF),
          at(-HALF, HALF, GLASS),
          at(-HALF, -HALF, GLASS)
        )}
      />
      <polygon
        className="of-edge"
        fill="var(--of-home-wall-right)"
        points={polygon(
          at(-HALF, -HALF),
          at(HALF, -HALF),
          at(HALF, -HALF, GLASS),
          at(-HALF, -HALF, GLASS)
        )}
      />
    </>
  );
}

function Glass({ along }: { along: "u" | "v" }) {
  const T = THICK;
  const point = (step: number, up: number) =>
    along === "u" ? at(-HALF + step, -HALF, up) : at(-HALF, -HALF + step, up);
  const side = HALF * 2;
  const posts = Array.from({ length: PANES + 1 }, (_, index) => {
    const step = (side * index) / PANES;
    return line(point(step, 0), point(step, GLASS));
  }).join("");
  const cap =
    along === "u"
      ? tile(-HALF - T, -HALF - T, side + T, T, GLASS)
      : tile(-HALF - T, -HALF - T, T, side + T, GLASS);
  return (
    <g>
      <polygon
        className={along === "u" ? "of-glass-right" : "of-glass-left"}
        points={polygon(point(0, 0), point(side, 0), point(side, GLASS), point(0, GLASS))}
      />
      <path className="of-frame-edge" d={posts} />
      <path className="of-frame" d={posts} />
      <polygon className="of-edge" fill="var(--of-home-cap)" points={cap} />
    </g>
  );
}

/** The first letter of the name. The stage writes the whole name below the agent. */
function DoorSign({ title }: { title: string }) {
  const { v, width, height, lift, letter } = SIGN;
  const from = at(-HALF, v, GLASS + lift);
  return (
    <g transform={`matrix(1 ${-SLOPE} 0 1 ${from.x} ${from.y})`}>
      <path className="of-frame-edge" d={`M5 0V${lift}M${width - 5} 0V${lift}`} />
      <rect
        className="of-edge"
        fill="var(--of-home-sign)"
        height={height}
        rx={4}
        width={width}
        y={-height}
      />
      <text
        className="of-sign"
        dominantBaseline="central"
        fontSize={letter}
        textAnchor="middle"
        x={width / 2}
        y={-height / 2 + 1}
      >
        {[...title][0]?.toLocaleUpperCase()}
      </text>
    </g>
  );
}

export function HomeBack({ session, detail }: SeatArtProps) {
  const paused = isPaused(session);
  const shade = paused ? (
    <polygon className="of-dark" points={tile(-HALF, -HALF, HALF * 2, HALF * 2)} />
  ) : null;
  const tone = toneOf(session.computerId);
  if (detail === "far") {
    return (
      <svg
        aria-hidden="true"
        className="of-room"
        data-paused={paused || undefined}
        data-tone={tone}
        height="1"
        width="1"
      >
        {shade}
        <FarWalls />
      </svg>
    );
  }
  const { url, width, height } = art(pick(OBJECTS, OBJECT_SALT + session.id));
  const own = at(OBJECT.u, OBJECT.v);
  return (
    <svg
      aria-hidden="true"
      className="of-room"
      data-paused={paused || undefined}
      data-tone={tone}
      height="1"
      width="1"
    >
      {shade}
      <Glass along="v" />
      <Glass along="u" />
      <DoorSign title={session.title} />
      <image
        className="of-prop"
        height={height}
        href={url}
        width={width}
        x={own.x - width / 2}
        y={own.y + OBJECT.sink - height}
      />
    </svg>
  );
}

export function HomeFront({ session, detail }: SeatArtProps) {
  if (detail === "far") return null;
  const { url, width, height } = art(pick(DESKS, DESK_SALT + session.id));
  return (
    <img
      alt=""
      className="of-art of-home-desk"
      data-paused={isPaused(session) || undefined}
      decoding="async"
      draggable={false}
      height={height}
      src={url}
      style={{ left: DESK.x, top: DESK.bottom - height, width, height }}
      width={width}
    />
  );
}
