/**
 * Where each name stands. The place under the feet comes first, then a step to one side. A session
 * that needs the owner has more places, because its name must show at every zoom.
 */
import type { Detail } from "../contract";
import type { Rect } from "./camera";
import { grown, inside, isCut, moved, overlaps, scaled } from "./geometry";
import { Occupied } from "./occupied";
import {
  bodyRect,
  figureRect,
  headPoint,
  isDrawn,
  logoOf,
  secondLine,
  type SceneSeat,
} from "./scene";
import { stateMark } from "./state-mark";
import { textWidth } from "./text-width";
import { teamCountsWidth } from "./team-counts";

export interface NameSpot {
  /** Screen pixels from the place under the feet. */
  dx: number;
  dy: number;
  /** Largest width in screen pixels. */
  width: number;
  /** The tag itself, in screen pixels from the world origin. */
  rect: Rect;
  /** The provider logo has a place before the name. The words are more important than the logo. */
  logo: boolean;
}

const NAME_MAX = 176;
const NAME_MAX_NEAR = 232;
const NAME_HEIGHT = 22;
const NAME_HEIGHT_NEAR = 38;
const NAME_PADDING = 16;
const GLYPH_WIDTH = 18;
const LOGO_WIDTH = 18;
const FONT_SIZE = 12;
/** Free pixels around every name. */
const GAP = 3;
/** Places that a name tries: under the feet first, then to each side. Shares of its width. */
const SHIFTS = [0, -0.16, 0.16, -0.32, 0.32, -0.46, 0.46];
/** A main name can also step up over its own feet, when a child stands close in front. */
const LIFTS = [0, -7, -14];
/** Small steps up and down from the usual place of a name. */
const ASIDE_STEPS = [0, -7, 6, -14];
/** Small moves of a plate that gets its logo. It stays at its character. */
const LOGO_STEPS = [0, -5, 5];
const LOGO_SHIFTS = [0, 9, -9, 18, -18, 26, -26];
const PLAIN_SPOTS = SHIFTS.map(share => ({ share, dy: 0 }));
const MAIN_SPOTS = LIFTS.flatMap(dy => SHIFTS.map(share => ({ share, dy })));
const ASK_SHIFTS = [...SHIFTS, -0.6, 0.6];
const ASK_ROWS = [0, 1, 2, 3];
const ASK_ROWS_ABOVE = [0, 0.5, 1, 1.5, 2];
/** A name gets shorter in these steps before it moves away from its character or hides. */
const SHORTER = [Infinity, 136, 112, 92];
/** A name and a face can share this many pixels, because a tag has round corners. */
const FACE_TOUCH = 2;
/** A mark over a head that waits for the owner. */
const MARK = 30;

/** What each kind of bad place costs. */
const COST = { away: 1.2, leader: 1, row: 3, beside: 2.4, short: 0.9 } as const;

export function markRect(seat: SceneSeat, zoom: number): Rect {
  const head = headPoint(seat);
  return { x: head.x * zoom - MARK / 2, y: head.y * zoom - MARK, width: MARK, height: MARK };
}

function tagHeight(seat: SceneSeat, detail: Detail, over: boolean): number {
  return secondLine(seat, detail, over) || seat.counts ? NAME_HEIGHT_NEAR : NAME_HEIGHT;
}

/** The counts of a team never get shorter, only its name does. */
const countsWidth = ({ counts }: SceneSeat): number =>
  counts ? Math.ceil(teamCountsWidth(counts)) + NAME_PADDING : 0;

function nameWidth(seat: SceneSeat, detail: Detail, over: boolean, logo: boolean): number {
  const glyph = (stateMark(seat) ? GLYPH_WIDTH : 0) + (logo ? LOGO_WIDTH : 0);
  const title = textWidth(seat.name, FONT_SIZE) + glyph;
  const second = secondLine(seat, detail, over);
  const { counts } = seat;
  const text = Math.max(title, second ? textWidth(second, FONT_SIZE) : 0);
  const most = second || counts ? NAME_MAX_NEAR : NAME_MAX;
  return Math.max(Math.min(most, Math.ceil(text) + NAME_PADDING), countsWidth(seat));
}

/** The tag under the feet, in screen pixels. */
export function tagRect(
  seat: SceneSeat,
  zoom: number,
  detail: Detail,
  most = Infinity,
  over = false,
  logo = false
): Rect {
  const width = Math.min(most, nameWidth(seat, detail, over, logo));
  const height = tagHeight(seat, detail, over);
  return { x: seat.ground.x * zoom - width / 2, y: seat.nameTop * zoom, width, height };
}

/** What the names of one plan share. */
export interface NameField {
  zoom: number;
  detail: Detail;
  view: Rect | null;
  /** Everything that a name never touches. */
  taken: Occupied;
  faces: Occupied;
  /** Whole characters. Far away they are small, so a name first tries to leave them free. */
  bodies: Occupied;
  /** The places under the leaders. Other names step aside first. */
  leaders: Occupied;
  marks: Occupied;
  /** A name asks for the place of its logo at once, not after all other names. */
  logos: boolean;
  /** A name goes beside its character before it gets shorter. */
  whole: boolean;
  /** The screen rectangle of each place, by computer. */
  homes: ReadonlyMap<string, Rect>;
}

interface Option {
  dx: number;
  dy: number;
  extra: number;
}

function askOptions(seat: SceneSeat, tag: Rect, zoom: number): readonly Option[] {
  const under = ASK_ROWS.flatMap(row =>
    ASK_SHIFTS.map(share => ({
      dx: Math.round(share * tag.width),
      dy: row * (tag.height + GAP * 2),
      extra: row * COST.row + Math.abs(share) * 0.5,
    }))
  );
  const body = scaled(bodyRect(seat), zoom);
  const aside = Math.round(body.width / 2 + tag.width / 2 + GAP * 2);
  const level = Math.round(body.y + body.height / 2 - tag.height / 2 - tag.y);
  const above = Math.round(markRect(seat, zoom).y - tag.height - GAP * 2 - tag.y);
  return [
    ...under,
    { dx: aside, dy: level, extra: COST.beside },
    { dx: -aside, dy: level, extra: COST.beside },
    ...ASK_ROWS_ABOVE.flatMap(row =>
      ASK_SHIFTS.map(share => ({
        dx: Math.round(share * tag.width),
        dy: Math.round(above - row * (tag.height + GAP * 2)),
        extra: COST.beside * 2 + row * COST.row + Math.abs(share),
      }))
    ),
  ];
}

function costOf(seat: SceneSeat, rect: Rect, field: NameField): number {
  const home = field.homes.get(seat.computerId);
  const away = home && (rect.x < home.x || rect.x + rect.width > home.x + home.width);
  return (
    (away ? COST.away : 0) +
    (seat.seat.kind === "leader" ? 0 : COST.leader * field.leaders.hits(rect))
  );
}

interface Plate {
  tag: Rect;
  logo: boolean;
  /** How many steps shorter than the whole name. */
  step: number;
}

/** The plates that a name tries, best first. */
function platesOf(seat: SceneSeat, { zoom, detail, logos }: NameField): readonly Plate[] {
  const full = tagRect(seat, zoom, detail);
  const least = countsWidth(seat);
  const shorter = SHORTER.flatMap((width, step) => {
    const most = Math.max(width, least);
    return most < full.width ? [{ tag: tagRect(seat, zoom, detail, most), logo: false, step }] : [];
  });
  const plain = [{ tag: full, logo: false, step: 0 }, ...shorter];
  if (!logos || logoOf(seat) === null) return plain;
  return [
    { tag: tagRect(seat, zoom, detail, Infinity, false, true), logo: true, step: 0 },
    ...plain,
  ];
}

function put(tag: Rect, { dx, dy }: Option, field: NameField, logo = false): NameSpot {
  const rect = moved(tag, dx, dy);
  field.taken.add(grown(rect, GAP));
  return { dx, dy, width: tag.width, rect, logo };
}

/**
 * The name of a session that needs the owner. It has so many places that only a character behind a
 * control, on a full phone screen, can stay without one.
 */
export function placeAsk(seat: SceneSeat, field: NameField): NameSpot | null {
  const { zoom, view, taken, marks, faces } = field;
  const tries = platesOf(seat, field).flatMap(({ tag, logo, step }) => {
    const short = step * COST.short;
    return askOptions(seat, tag, zoom).map(option => {
      const rect = moved(tag, option.dx, option.dy);
      const cost = option.extra + short + costOf(seat, rect, field);
      return { tag, logo, option, rect, cost };
    });
  });
  const best = tries
    .sort((a, b) => a.cost - b.cost)
    .find(
      ({ rect }) =>
        !isCut(rect, view) &&
        taken.hits(grown(rect, GAP)) === 0 &&
        marks.hits(rect) === 0 &&
        faces.hits(grown(rect, -FACE_TOUCH)) === 0
    );
  return best ? put(best.tag, best.option, field, best.logo) : null;
}

/**
 * Any other name. It gets shorter, and then it hides, before it touches a word, a mark or a face.
 * A `main` name can leave its own place and stand under a leader.
 */
export function placeName(
  seat: SceneSeat,
  field: NameField,
  main: boolean,
  short = !field.whole
): NameSpot | null {
  // An agent can have a wide body, so its neighbour in the row first tries a small step aside.
  const roomy =
    field.detail === "far" || seat.agent ? tryName(seat, field, main, field.bodies, short) : null;
  return roomy ?? tryName(seat, field, main, null, short);
}

/**
 * A second try for a name without a place under its feet: a step up or down, a side of the
 * character, or over the head. It runs after all other names, so it moves none of them.
 */
export function placeAside(seat: SceneSeat, field: NameField, short: boolean): NameSpot | null {
  const { zoom, view, taken, marks, bodies } = field;
  const body = scaled(figureRect(seat), zoom);
  const home = field.homes.get(seat.computerId);
  for (const { tag, logo, step } of platesOf(seat, field)) {
    if (step > 0 && !short) break;
    // A plate over the head of a leader can stand a little higher than the wall behind it.
    const near = home ? grown(home, tag.height) : null;
    const beside = Math.round((body.width + tag.width) / 2 + GAP);
    const level = Math.round(body.y + body.height / 2 - tag.height / 2 - tag.y);
    const above = Math.round(body.y - tag.height - GAP - tag.y);
    const spots = [
      ...ASIDE_STEPS.flatMap(dy =>
        SHIFTS.map(share => ({ dx: Math.round(share * tag.width), dy }))
      ),
      { dx: beside, dy: level },
      { dx: -beside, dy: level },
      ...SHIFTS.map(share => ({ dx: Math.round(share * tag.width), dy: above })),
    ];
    for (const { dx, dy } of spots) {
      const rect = moved(tag, dx, dy);
      const free =
        !isCut(rect, view) &&
        (!near || inside(rect, near)) &&
        taken.hits(grown(rect, GAP)) === 0 &&
        marks.hits(rect) === 0 &&
        bodies.hits(grown(rect, -FACE_TOUCH)) ===
          (overlaps(grown(rect, -FACE_TOUCH), body) ? 1 : 0);
      if (free) return put(tag, { dx, dy, extra: 0 }, field, logo);
    }
  }
  return null;
}

/**
 * The same name with its provider logo, when the plate can grow without a new touch. A short name
 * gets its letters back too. It runs last, so no name hides or gets shorter because of a logo.
 */
export function withLogo(seat: SceneSeat, spot: NameSpot, field: NameField): NameSpot {
  if (spot.logo) return spot;
  const { zoom, detail, view, taken, marks, faces } = field;
  const full = tagRect(seat, zoom, detail).width;
  const extra = logoOf(seat) === null ? 0 : LOGO_WIDTH;
  const sizes = [
    { width: full + extra, logo: extra > 0 },
    { width: spot.width + extra, logo: extra > 0 },
    { width: full, logo: false },
  ].filter(({ width }) => width > spot.width);
  const touches = (rect: Rect) => marks.hits(rect) + faces.hits(grown(rect, -FACE_TOUCH));
  const least = touches(spot.rect);
  for (const { width, logo } of sizes) {
    const wide = { ...spot.rect, x: spot.rect.x - (width - spot.width) / 2, width };
    for (const dy of LOGO_STEPS) {
      for (const by of LOGO_SHIFTS) {
        const rect = moved(wide, by, dy);
        // The one hit is the plate itself.
        const free =
          !isCut(rect, view) && taken.hits(grown(rect, GAP)) === 1 && touches(rect) <= least;
        if (!free) continue;
        taken.add(grown(rect, GAP));
        return { dx: spot.dx + by, dy: spot.dy + dy, width, rect, logo };
      }
    }
  }
  return spot;
}

/** `bodies`: whole characters that the name also keeps free. */
function tryName(
  seat: SceneSeat,
  field: NameField,
  main: boolean,
  bodies: Occupied | null,
  short: boolean
): NameSpot | null {
  const { view, taken, marks, faces } = field;
  const far = field.detail === "far";
  const plates = platesOf(seat, field).filter(plate => short || plate.step === 0);
  const own = scaled(bodyRect(seat), field.zoom);
  // Beside a wide body only the whole name steps aside. A shorter one is worse than a touch.
  for (const { tag, logo } of bodies === null || far ? plates : plates.slice(0, 1)) {
    for (const { share, dy } of main ? MAIN_SPOTS : PLAIN_SPOTS) {
      const dx = Math.round(share * tag.width);
      const rect = moved(tag, dx, dy);
      const free =
        !isCut(rect, view) &&
        taken.hits(grown(rect, GAP)) === 0 &&
        marks.hits(rect) === 0 &&
        faces.hits(grown(rect, -FACE_TOUCH)) === 0 &&
        (bodies === null || bodies.hits(rect) === (!far && overlaps(rect, own) ? 1 : 0));
      if (free && (main || costOf(seat, rect, field) === 0)) {
        return put(tag, { dx, dy, extra: 0 }, field, logo);
      }
    }
  }
  return null;
}

/**
 * The name of the seat under the pointer when the plan has no place for it, or when it says more
 * than the plan shows. `at` keeps it where the plan put it.
 */
export function placeOver(
  seat: SceneSeat,
  { zoom, detail, view }: { zoom: number; detail: Detail; view: Rect | null },
  at: Pick<NameSpot, "dx" | "dy"> = { dx: 0, dy: 0 }
): NameSpot {
  const logo = logoOf(seat) !== null;
  const tag = moved(tagRect(seat, zoom, detail, Infinity, true, logo), at.dx, at.dy);
  const dx = view
    ? Math.round(
        Math.max(view.x + GAP - tag.x, 0) +
          Math.min(view.x + view.width - GAP - tag.x - tag.width, 0)
      )
    : 0;
  return { dx: at.dx + dx, dy: at.dy, width: tag.width, rect: moved(tag, dx, 0), logo };
}

/** The part of each drawn character that `rectOf` gives, in screen pixels. */
export function figuresOf(
  seats: readonly SceneSeat[],
  zoom: number,
  detail: Detail,
  rectOf: (seat: SceneSeat) => Rect
): Occupied {
  const figures = new Occupied();
  for (const seat of seats) {
    const stands =
      detail !== "far" || seat.seat.kind === "leader" || seat.session.state === "needs_you";
    if (stands && isDrawn(seat, detail)) figures.add(scaled(rectOf(seat), zoom));
  }
  return figures;
}
