/** The building under one character: its roof is the seat. */
import type { SeatArtProps } from "../contract";
import { at, project, type Point } from "./geometry";
import { HomeBack } from "./home";
import { buildingTone } from "./palette";
import { CityProp } from "./prop";
import type { PropName } from "./prop-boxes";
import { sceneryOf } from "./scenery";
import { buildingOf } from "./sprites";
import { share } from "./stable";
import { themeOf } from "./themes";
import { Traffic } from "./traffic-art";
import { blocksOf } from "./view";

/** The two free corners of a roof, in shares of its side. The character stands between them. */
const CORNERS = { left: { u: -0.33, v: 0.29 }, right: { u: 0.29, v: -0.33 } };
const ROOF = { seed: 21, both: 0.55, left: 0.78 };

/** One or two things on the roof, stable for the seat. Two neighbors start at other places. */
function roofThings(plan: SeatArtProps["plan"], id: string, side: number) {
  const { roofs } = themeOf(plan.computerId);
  const index = plan.seats.findIndex(seat => seat.id === id);
  const value = share(id, ROOF.seed);
  const spots: { name: PropName; at: Point }[] = [];
  const add = (corner: keyof typeof CORNERS, step: number) => {
    const { u, v } = CORNERS[corner];
    spots.push({ name: roofs[(index + step) % roofs.length]!, at: at(u * side, v * side) });
  };
  if (value < ROOF.left) add("left", 0);
  if (value < ROOF.both || value >= ROOF.left) add("right", 3);
  return spots;
}

export function BuildingBack(props: SeatArtProps) {
  return props.seat.home ? <HomeBack {...props} /> : <SquareBack {...props} />;
}

function SquareBack({ plan, seat, session, detail }: SeatArtProps) {
  const tone = buildingTone(session);
  const { url, side, box, clip } = buildingOf(seat, tone, detail === "far");
  return (
    <span className="city-things" data-tone={tone}>
      <img
        alt=""
        className="city-prop"
        decoding="async"
        draggable={false}
        src={url}
        style={{ ...box, clipPath: clip }}
      />
      {detail === "far"
        ? null
        : roofThings(plan, seat.id, side).map(item => (
            <CityProp key={item.name} {...item} night={tone === "night"} />
          ))}
    </span>
  );
}

/** Everything that stands before this building and behind the next one. */
export function BuildingFront({ plan, seat, session, detail }: SeatArtProps) {
  const far = detail === "far";
  const things = (sceneryOf(plan).bySeat.get(seat.id) ?? []).filter(item => !far || item.tall);
  const last = !far && blocksOf(plan).at(-1)?.seat.id === seat.id;
  if (things.length === 0 && !last) return null;
  const night = session.state === "asleep";
  const { x, y } = project(seat.at);
  return (
    <span
      className={far ? "city-things" : "city-things city-scenery"}
      data-tone={night ? "night" : undefined}
      style={{ left: -x, top: -y }}
    >
      {things.map(({ key, ...item }) => (
        <CityProp far={far} key={key} {...item} night={night} />
      ))}
      {last ? <Traffic night={night} plan={plan} /> : null}
    </span>
  );
}
