/** The shell of one office: the slab, the carpets, the two back walls and the fences. */
import type { FamilyPlan, PlacePlan } from "../contract";
import { at, line, polygon, SLAB, tile, WALL_HEIGHT, WALL_THICKNESS } from "./iso";

interface RoomSize {
  width: number;
  depth: number;
}

const SHADOW_DROP = 26;

export function Slab({ width, depth }: RoomSize) {
  const T = WALL_THICKNESS;
  return (
    <>
      <polygon
        fill="var(--of-shade)"
        points={polygon(
          at(-T, depth, -SHADOW_DROP),
          at(width, -T, -SHADOW_DROP),
          at(width, depth, -SHADOW_DROP - SLAB / 2)
        )}
      />
      <polygon
        className="of-edge"
        fill="var(--of-side-left)"
        points={polygon(
          at(-T, depth),
          at(width, depth),
          at(width, depth, -SLAB),
          at(-T, depth, -SLAB)
        )}
      />
      <polygon
        className="of-edge"
        fill="var(--of-side-right)"
        points={polygon(
          at(width, depth),
          at(width, -T),
          at(width, -T, -SLAB),
          at(width, depth, -SLAB)
        )}
      />
      <polygon
        className="of-edge"
        fill="var(--of-floor)"
        points={tile(-T, -T, width + T, depth + T)}
      />
    </>
  );
}

const CARPET_INSET = 0.2;

const CARPET_LINE = 0.38;

/** From the walls to the one carpet of an office without teams. */
const CARPET_FROM_WALL = 1;

function roomCarpet({ width, depth }: PlacePlan) {
  const area = {
    u: CARPET_FROM_WALL,
    v: CARPET_FROM_WALL,
    width: width - CARPET_FROM_WALL * 2,
    depth: depth - CARPET_FROM_WALL * 2,
  };
  return { id: "room", area };
}

/** Each family of a shared office has its own carpet, so a crowd reads as teams. */
export function Carpets({ plan, bare }: { plan: PlacePlan; bare: boolean }) {
  const teams: readonly Pick<FamilyPlan, "id" | "area">[] = plan.families.filter(
    family => family.leaderSeatId !== null && family.seatIds.length > 1
  );
  const carpets = teams.length > 0 ? teams : [roomCarpet(plan)];
  return (
    <>
      {carpets.map(({ id, area }) => {
        const inside = (inset: number) =>
          tile(area.u + inset, area.v + inset, area.width - inset * 2, area.depth - inset * 2);
        return (
          <g key={id}>
            <polygon className="of-carpet" points={inside(CARPET_INSET)} />
            {bare ? null : <polygon className="of-carpet-line" points={inside(CARPET_LINE)} />}
          </g>
        );
      })}
    </>
  );
}

/** From far the top of a wall is wider, and a shade at its foot holds it on the floor. */
const FAR_TOP = 0.3;
const FAR_FOOT = 0.42;

export function Walls({ width, depth, far = false }: RoomSize & { far?: boolean }) {
  const T = WALL_THICKNESS;
  const H = WALL_HEIGHT;
  const inner = far ? FAR_TOP : 0;
  return (
    <>
      {far ? (
        <polygon
          className="of-foot"
          points={polygon(
            at(0, 0),
            at(width, 0),
            at(width, FAR_FOOT),
            at(FAR_FOOT, FAR_FOOT),
            at(FAR_FOOT, depth),
            at(0, depth)
          )}
        />
      ) : null}
      <polygon
        className="of-edge"
        fill="var(--of-wall-left)"
        points={polygon(at(0, 0), at(0, depth), at(0, depth, H), at(0, 0, H))}
      />
      <polygon
        className="of-edge"
        fill="var(--of-wall-right)"
        points={polygon(at(0, 0), at(width, 0), at(width, 0, H), at(0, 0, H))}
      />
      <polygon
        className="of-edge"
        fill="var(--of-side-left)"
        points={polygon(
          at(0, depth, -SLAB),
          at(-T, depth, -SLAB),
          at(-T, depth, H),
          at(0, depth, H)
        )}
      />
      <polygon
        className="of-edge"
        fill="var(--of-side-right)"
        points={polygon(
          at(width, 0, -SLAB),
          at(width, -T, -SLAB),
          at(width, -T, H),
          at(width, 0, H)
        )}
      />
      <polygon
        className="of-edge"
        fill="var(--of-top)"
        points={polygon(
          at(-T, depth, H),
          at(-T, -T, H),
          at(width, -T, H),
          at(width, inner, H),
          at(inner, inner, H),
          at(inner, depth, H)
        )}
      />
    </>
  );
}

const RAIL_HEIGHT = 21;
const RAIL_LOW = 9;
const RAIL_INSET = 0.12;
const RAIL_LENGTH = 1.35;
/** The front corner has shorter pieces, so the name of the seat behind stays free. */
const FRONT_LENGTH = 0.95;
const POST_GAP = 0.33;

/** One piece of low fence. `along` is the side of the floor that it follows. */
interface RailProps {
  u: number;
  v: number;
  along: "u" | "v";
  length: number;
}

function Rail({ u, v, along, length }: RailProps) {
  const gaps = Math.round(length / POST_GAP);
  const point = (step: number, up: number) =>
    along === "u" ? at(u + step, v, up) : at(u, v + step, up);
  const posts = Array.from({ length: gaps + 1 }, (_, index) =>
    line(point((index * length) / gaps, 0), point((index * length) / gaps, RAIL_HEIGHT))
  ).join("");
  const bars =
    line(point(0, RAIL_HEIGHT), point(length, RAIL_HEIGHT)) +
    line(point(0, RAIL_LOW), point(length, RAIL_LOW));
  return (
    <g fill="none" strokeLinecap="round">
      <path d={posts + bars} stroke="var(--of-ink)" strokeWidth={6} />
      <path d={posts} stroke="var(--of-wood)" strokeWidth={3.2} />
      <path d={bars} stroke="var(--of-wood-light)" strokeWidth={3.4} />
    </g>
  );
}

/** Pieces of fence at the three open corners. The way in stays open. */
export function Fences({ width, depth }: RoomSize) {
  const u = width - RAIL_INSET;
  const v = depth - RAIL_INSET;
  return (
    <>
      <Rail along="u" length={RAIL_LENGTH} u={RAIL_INSET} v={v} />
      <Rail along="v" length={RAIL_LENGTH} u={u} v={RAIL_INSET} />
      <Rail along="v" length={FRONT_LENGTH} u={u} v={v - FRONT_LENGTH} />
      <Rail along="u" length={FRONT_LENGTH} u={u - FRONT_LENGTH} v={v} />
    </>
  );
}
