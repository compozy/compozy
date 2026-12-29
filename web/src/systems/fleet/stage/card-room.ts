/**
 * Keeps ground for the question cards before any word takes it. A question is more important than
 * the counts of a computer, a message word or a line, so those go around the card. The card itself
 * takes the ground that moves the fewest of them.
 */
import type { Detail } from "../contract";
import type { Rect } from "./camera";
import {
  onLines,
  STRANGE_GROUND,
  optionsFor,
  placesInView,
  stemOf,
  type CardSpot,
  type LineField,
} from "./card-plan";
import { grown, overlaps, scaled } from "./geometry";
import { figuresOf, markRect, tagRect } from "./name-plan";
import { Occupied } from "./occupied";
import { strangeShare, type PlaceGround } from "./place-ground";
import { faceRect, figureRect, type SceneSeat } from "./scene";

/** More open questions than this turn a calm view into a wall of cards. */
const MAX_CARDS: Readonly<Record<Detail, number>> = { far: 0, mid: 3, near: 5 };

/** A lone question has a card at every zoom. */
export const cardLimit = (detail: Detail, questions: number) =>
  questions === 1 ? 1 : MAX_CARDS[detail];

/** What a card pays for what it moves away or, when nothing else is left, covers. */
const COST = {
  face: 60,
  figure: 20,
  /** Any touch of a character. */
  touch: 8,
  /** A dot that stands for a session, far away. */
  dot: 0.3,
  label: 0.6,
  labelShare: 1.5,
  /** A stem through a label moves it by half of its width. */
  labelStem: 1.6,
  leaderName: 1.2,
  name: 0.6,
  ownName: 3,
  mark: 8,
  rise: 0.002,
  /** The most for a line, because a question is more important than its curve. */
  line: 2.5,
} as const;

const SMALL_DOT = 14;

export interface CardRoomInput {
  /** Every seat that can be on the screen. */
  seats: readonly SceneSeat[];
  asking: readonly SceneSeat[];
  limit: number;
  zoom: number;
  detail: Detail;
  view: Rect | null;
  /** Controls and marks that a card never covers. */
  fixed: readonly Rect[];
  /** Where the names of the computers want to stand. */
  labels: readonly Rect[];
  lines: LineField;
  /** The floor and the walls of every place. */
  grounds: readonly PlaceGround[];
}

/** The ground of the first questions. Only a lone question can cover a part of a character. */
export function reserveCards(input: CardRoomInput): ReadonlyMap<string, CardSpot> {
  const { seats, asking, limit, zoom, detail, view, lines, grounds } = input;
  const cards = new Map<string, CardSpot>();
  const isSeen = (seat: SceneSeat) => !view || overlaps(scaled(figureRect(seat), zoom), view);
  const first = asking.filter(seat => seat.session.question && isSeen(seat)).slice(0, limit);
  if (first.length === 0) return cards;

  const closed = new Occupied();
  closed.addAll(input.fixed);
  const figures = figuresOf(seats, zoom, detail, figureRect);
  const faces = figuresOf(seats, zoom, detail, faceRect);
  const labels = new Occupied();
  labels.addAll(input.labels);
  const [leaderNames, names, dots] = [new Occupied(), new Occupied(), new Occupied()];
  for (const seat of seats) {
    const leads = seat.seat.kind === "leader";
    if (detail !== "far" || leads) (leads ? leaderNames : names).add(tagRect(seat, zoom, detail));
    else {
      const [x, y] = [seat.feet.x * zoom, seat.feet.y * zoom];
      dots.add(grown({ x, y, width: 0, height: 0 }, SMALL_DOT / 2));
    }
  }
  const marks = new Occupied();
  marks.addAll(asking.map(seat => markRect(seat, zoom)));

  const isLone = limit === 1;
  for (const seat of first) {
    const tag = tagRect(seat, zoom, detail);
    const own = markRect(seat, zoom);
    const name = { dx: 0, dy: 0, width: tag.width, rect: tag, logo: false };
    let best: { spot: CardSpot; cost: number } | null = null;
    for (const spot of placesInView(optionsFor(seat, zoom, name, { tall: isLone }), view)) {
      const { rect, rise } = spot;
      const stem = stemOf(spot);
      if (closed.hits(rect) + closed.hits(stem) > 0) continue;
      const covered = figures.covers(rect);
      if (covered > 0 && !isLone) continue;
      const cost =
        covered * COST.figure +
        (covered > 0 ? COST.touch : 0) +
        faces.covers(rect) * COST.face +
        figures.hits(stem) * COST.figure +
        (marks.hits(rect) - (overlaps(own, rect) ? 1 : 0)) * COST.mark +
        (overlaps(tag, rect) ? COST.ownName : 0) +
        dots.hits(rect) * COST.dot +
        labels.hits(rect) * COST.label +
        labels.covers(rect) * COST.labelShare +
        labels.hits(stem) * COST.labelStem +
        leaderNames.hits(rect) * COST.leaderName +
        names.hits(rect) * COST.name +
        Math.min(COST.line, onLines(rect, lines)) +
        strangeShare(rect, grounds, seat.computerId) * STRANGE_GROUND +
        rise * COST.rise;
      if (!best || cost < best.cost) best = { spot, cost };
    }
    if (!best) continue;
    cards.set(seat.id, best.spot);
    closed.addAll([best.spot.rect, stemOf(best.spot)]);
  }
  return cards;
}
