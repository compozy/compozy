/** Where the name of each computer stands, and how much it says there. */
import type { Locale } from "@compozy/i18n";

import { labelBox, roughWidth, type LabelBox, type PlaceLabelForm } from "../computers/label-box";
import type { Detail, FleetComputer, FleetSnapshot } from "../contract";
import { computerById, stateCounts } from "../lib/selectors";
import type { CameraPose, Rect } from "./camera";
import { grown, isCut, moved, overlaps, scaled } from "./geometry";
import { Occupied } from "./occupied";
import { shareOn, type PlaceGround } from "./place-ground";
import { figureRect, type Scene, type ScenePlace, type SceneSeat } from "./scene";
import { textWidth } from "./text-width";

export interface PlaceLabelSpot extends Pick<LabelBox, "name" | "words" | "stack"> {
  form: PlaceLabelForm;
  /** Screen pixels from the top middle of the floor to the top middle of the label. */
  dx: number;
  dy: number;
  /** Where it stands, in screen pixels with the world origin as zero. */
  rect: Rect;
}

/** From the floor or a head to the label. */
const LABEL_GAP = 6;
/** Free pixels between two labels. */
const APART = 3;
/** From the edge of the view to a label that stays with its place there. */
const EDGE = 8;
/** Below the controls at the top of the view. */
const UNDER_CONTROLS = 54;
/** Steps to one side, in shares of the width. */
const SHIFTS = [0, -0.1, 0.1, -0.2, 0.2, -0.3, 0.3, -0.4, 0.4, -0.5, 0.5, -0.6, 0.6];
/** Places along the edge of the view, in shares of the free width around the middle. */
const ALONG = [0, -0.35, 0.35, -0.7, 0.7, -1, 1];
/** How many orders of the labels the plan compares. */
const TRIES = 3;
const FORMS: readonly PlaceLabelForm[] = ["full", "plain", "name"];
/** A view with less width than this shows one computer at a time. */
const NARROW = 640;
/** A place that shows less than this has no label. */
const LEAST_SEEN = { width: 120, height: 90 };
/**
 * What a spot pays. A label says less before it goes under its place. `strange` is for a label that
 * touches the floor of another place, and `strangeShare` for the part of it that lies there: a
 * corner on the next floor costs less than the words, and a label in the middle of it costs more.
 */
const COST = {
  shift: 0.05,
  lift: 0.8,
  form: 1.5,
  strange: 0.6,
  strangeShare: 3.5,
  edge: 0.05,
  below: 4,
  cover: 50,
} as const;
/** The art around a floor, in shares of its half size. A label of another place stays off it. */
const AROUND = 1.1;
/** A label can share this many pixels with a character, because its corners are round. */
const TOUCH = 2;
/** The part of a place, or of the view, that makes a place worth a label over a character. */
const MOSTLY = 0.5;

/** True when the label lies on the floor itself, not only on the empty corners of its box. */
function onFloor(label: Rect, floor: Rect): boolean {
  const center = { x: floor.x + floor.width / 2, y: floor.y + floor.height / 2 };
  const x = Math.min(label.x + label.width, Math.max(label.x, center.x));
  const y = Math.min(label.y + label.height, Math.max(label.y, center.y));
  const reach =
    Math.abs(x - center.x) / (floor.width / 2) + Math.abs(y - center.y) / (floor.height / 2);
  return reach < AROUND;
}

function strangeCost(label: Rect, others: readonly Rect[]): number {
  return others.reduce((sum, floor) => {
    if (!onFloor(label, floor)) return sum;
    return sum + COST.strange + shareOn(label, { floor, rise: 0 }) * COST.strangeShare;
  }, 0);
}

/** The lowest top that keeps the label above every head under it. */
function aboveHeads(rect: Rect, heads: readonly Rect[]): Rect {
  const under = heads.filter(head => head.x < rect.x + rect.width && rect.x < head.x + head.width);
  const y = Math.min(rect.y, ...under.map(head => head.y - LABEL_GAP - rect.height));
  return { ...rect, y };
}

const clamp = (value: number, min: number, max: number) =>
  Math.min(Math.max(min, max), Math.max(min, value));

/** Moves a label to the side, so the edge of the view does not cut it. */
function kept(rect: Rect, view: Rect | null): Rect {
  if (!view || !isCut(rect, view)) return rect;
  return { ...rect, x: clamp(rect.x, view.x + EDGE, view.x + view.width - EDGE - rect.width) };
}

/** Spots at the top of the view, for a place whose own top is outside it. */
function atEdge({ width, height }: LabelBox, seen: Rect, view: Rect): readonly Rect[] {
  const middle = seen.x + seen.width / 2 - width / 2;
  const free = Math.max(0, (seen.width - width) / 2);
  return [EDGE, UNDER_CONTROLS].flatMap(top =>
    ALONG.map(share => ({
      x: clamp(middle + share * free, view.x + EDGE, view.x + view.width - EDGE - width),
      y: view.y + top,
      width,
      height,
    }))
  );
}

function common(a: Rect, b: Rect): Rect {
  const [x, y] = [Math.max(a.x, b.x), Math.max(a.y, b.y)];
  return {
    x,
    y,
    width: Math.min(a.x + a.width, b.x + b.width) - x,
    height: Math.min(a.y + a.height, b.y + b.height) - y,
  };
}

/** The widest label in a view. A view without a size yet has no limit. */
const roomOf = (width: number) => (width > 0 ? width - EDGE * 2 : Infinity);

/**
 * The place that fills a narrow view is what the owner looks at. No neighbour needs its room, so
 * its label keeps the counts, the state, the last contact and the button.
 */
function formsOf(computer: FleetComputer, floor: Rect, width: number): readonly PlaceLabelForm[] {
  if (width >= NARROW || floor.width < width * MOSTLY) return FORMS;
  const hasTrouble = computer.link !== "online" || computer.catalogFailed;
  return hasTrouble ? ["full", "plain"] : ["full"];
}

const areaOf = ({ width, height }: Rect) => width * height;

/** False for a neighbour that only looks into the view of another place. */
const isMostlySeen = (floor: Rect, seen: Rect, view: Rect) =>
  areaOf(seen) >= Math.min(areaOf(floor), areaOf(view)) * MOSTLY;

export interface PlaceField {
  scene: Scene;
  snapshot: FleetSnapshot;
  /** The language of the measured words. */
  locale: Locale;
  zoom: number;
  detail: Detail;
  /** Screen pixels from side to side of the map, or 0 before it has a size. */
  width: number;
  view: Rect | null;
  /** Controls and marks that no label covers. */
  fixed: readonly Rect[];
  /** Question cards with their stems. A label goes around them or above them. */
  cards: readonly Rect[];
  /** The ground of every place, in the order of the scene. */
  grounds: readonly PlaceGround[];
}

interface Attempt {
  spots: ReadonlyMap<string, PlaceLabelSpot>;
  cost: number;
  /** The places whose label has no room for all of its words. */
  short: ReadonlySet<string>;
}

/** A label that finds no room goes first in the next try. */
export function planPlaceLabels(field: PlaceField): ReadonlyMap<string, PlaceLabelSpot> {
  const place = placer(field);
  // The label of a computer that does not answer is the widest, so it goes first.
  const isAway = (id: string) => computerById(field.snapshot, id)?.link !== "online";
  let ids = field.scene.places
    .map(({ plan }) => plan.computerId)
    .sort((a, b) => Number(isAway(b)) - Number(isAway(a)));
  let best = place(ids);
  let last = best;
  for (let turn = 1; turn < TRIES && last.short.size > 0; turn += 1) {
    const { short } = last;
    ids = [...ids].sort((a, b) => Number(short.has(b)) - Number(short.has(a)));
    last = place(ids);
    if (last.cost < best.cost) best = last;
  }
  return best.spots;
}

function placer(field: PlaceField): (ids: readonly string[]) => Attempt {
  const { scene, snapshot, locale, zoom, detail, width, view, fixed, cards } = field;
  const room = roomOf(width);
  const floors = field.grounds.map(({ floor }) => floor);
  // Far away most sessions are dots, and only the others have a head.
  const hasHead = ({ seat, session, joined }: SceneSeat) =>
    detail !== "far" || session.state === "needs_you" || (seat.kind === "leader" && !joined);
  const heads = new Occupied();
  const placeHeads = scene.places.map(place =>
    place.seats.flatMap(seat => (hasHead(seat) ? [scaled(figureRect(seat), zoom)] : []))
  );
  heads.addAll(placeHeads.flat());
  let taken = new Occupied();

  const spotFor = (place: ScenePlace, computer: FleetComputer, index: number) => {
    const floor = floors[index]!;
    const seen = view ? common(floor, view) : floor;
    if (view && (seen.width < LEAST_SEEN.width || seen.height < LEAST_SEEN.height)) {
      if (!overlaps(floor, view) || floor.width > LEAST_SEEN.width * 2) return null;
    }
    const counts = stateCounts(snapshot, computer.id);
    const others = floors.filter((_, other) => other !== index);
    const forms = formsOf(computer, floor, width);
    const options = forms
      .flatMap((form, rank) => {
        const box = labelBox(computer, counts, form, detail, textWidth, { locale, room });
        const home = {
          x: floor.x + floor.width / 2 - box.width / 2,
          y: floor.y - place.artRise * zoom - LABEL_GAP - box.height,
          width: box.width,
          height: box.height,
        };
        const below = { ...home, y: floor.y + floor.height + LABEL_GAP * 2 };
        const above = SHIFTS.map((share, step) => ({
          rect: kept(aboveHeads(moved(home, share * box.width, 0), placeHeads[index]!), view),
          cost: step * COST.shift,
        }));
        const lifted = cards.flatMap(card => {
          if (!overlaps(card, grown(home, home.height))) return [];
          const over = { ...home, y: card.y - LABEL_GAP - box.height };
          return SHIFTS.map((share, step) => ({
            rect: kept(moved(over, share * box.width, 0), view),
            cost: COST.lift + step * COST.shift,
          }));
        });
        const top = view && home.y < view.y + EDGE ? atEdge(box, seen, view) : [];
        return [
          ...above,
          ...lifted,
          ...top.map((rect, step) => ({ rect, cost: step * COST.edge })),
          ...SHIFTS.map((share, step) => ({
            rect: kept(moved(below, share * box.width, 0), view),
            cost: COST.below + step * COST.shift,
          })),
        ].map(({ rect, cost }) => {
          const strange = strangeCost(rect, others);
          return { form, box, home, rect, cost: cost + rank * COST.form + strange };
        });
      })
      .filter(({ rect }) => !isCut(rect, view) && (!view || overlaps(rect, view)));
    options.sort((a, b) => a.cost - b.cost);
    const free = options.find(
      ({ rect }) => taken.hits(grown(rect, APART)) === 0 && heads.hits(grown(rect, -TOUCH)) === 0
    );
    if (free) return free;
    if (view && !isMostlySeen(floor, seen, view)) return null;
    // The name of a place in view always shows. Without a free spot it covers as little as it can.
    const least = forms.at(-1);
    const covered = options
      .flatMap(option => {
        if (option.form !== least) return [];
        const hits = taken.hits(option.rect) * 2 + heads.hits(option.rect);
        return [{ option, cost: option.cost + hits * COST.cover }];
      })
      .sort((a, b) => a.cost - b.cost);
    return covered[0]?.option ?? null;
  };

  return ids => {
    taken = new Occupied();
    taken.addAll([...fixed, ...cards]);
    const spots = new Map<string, PlaceLabelSpot>();
    const short = new Set<string>();
    let cost = 0;
    for (const id of ids) {
      const index = scene.places.findIndex(({ plan }) => plan.computerId === id);
      const computer = computerById(snapshot, id);
      const best = computer && spotFor(scene.places[index]!, computer, index);
      if (!best) continue;
      const { rect, home, form, box } = best;
      taken.add(grown(rect, APART));
      cost += best.cost;
      if (form !== "full") short.add(id);
      const { name, words, stack } = box;
      const [dx, dy] = [rect.x - home.x, rect.y - floors[index]!.y];
      spots.set(id, { form, name, words, stack, dx, dy, rect });
    }
    return { spots, cost, short };
  };
}

export interface TopRoom {
  scene: Scene;
  snapshot: FleetSnapshot;
  /** The part of the world that the camera shows. */
  area: Rect;
  pose: CameraPose;
  detail: Detail;
  /** Screen pixels from side to side of the map, or 0 before it has a size. */
  width: number;
  /** Screen pixels that the controls use in the top left corner. */
  corner: { width: number; height: number };
}

/** The distance from the top of the view to `area` that leaves room for every label above it. */
export function topRoom(input: TopRoom): number {
  const { scene, snapshot, area, pose, detail, corner } = input;
  const { x, zoom } = pose;
  const room = roomOf(input.width);
  const rooms = scene.places.flatMap(place => {
    const computer = computerById(snapshot, place.plan.computerId);
    const { floor, artRise, seats } = place;
    if (!computer || !overlaps(floor, area)) return [];
    const counts = stateCounts(snapshot, computer.id);
    const { width, height } = labelBox(computer, counts, "full", detail, roughWidth, { room });
    const middle = floor.x + floor.width / 2;
    const half = width / zoom / 2;
    const under = seats.flatMap(seat => {
      const head = figureRect(seat);
      return head.x < middle + half && head.x + head.width > middle - half ? [head.y] : [];
    });
    const top = Math.min(floor.y - artRise, ...under);
    const inCorner = x + (middle - half) * zoom < corner.width;
    return [height + LABEL_GAP - (top - area.y) * zoom + (inCorner ? corner.height : EDGE)];
  });
  return Math.max(0, ...rooms);
}
