/**
 * Where a question card opens. It tries the free sides around its character and never covers
 * another character, a name or a mark. Of the free sides it takes one that leaves the lines free.
 * Without a free side only the mark shows, and the card opens for the pointer, the focus or a click.
 */
import { actionRows, showsFullQuestion } from "../lib/card-interaction";
import type { Rect } from "./camera";
import { grown, inside, overlaps, scaled } from "./geometry";
import type { Occupied } from "./occupied";
import { figureRect, type SceneSeat } from "./scene";
import { markRect, type NameSpot } from "./name-plan";
import { strangeShare, type PlaceGround } from "./place-ground";
import { textWidth } from "./text-width";

export type CardSide = "top" | "right" | "bottom" | "left";

export interface CardSpot {
  /** Where the card stands. The tail is on the opposite edge. */
  side: CardSide;
  /** Screen pixels from the head of the character to the top left corner of the card. */
  dx: number;
  dy: number;
  /** Where the tail leaves the card, as a share of its edge. */
  tail: number;
  /** Screen pixels from the card to the head. The tail alone fills the first ones. */
  rise: number;
  rect: Rect;
}

export const CARD_WIDTH = 204;
const CARD_PADDING = 24;
const LINE = 20;
/** Padding, the gap and the row of buttons. */
const CARD_REST = 54;
/** Three choices need a second row of buttons. */
const WRAPPED_CHOICES = 3;
const CARD_ROW = 30;
const MAX_LINES = 2;
/** One row of the action, and the gap above it. The note of an incomplete action has two rows. */
const ACTION_LINE = 16;
const ACTION_GAP = 8;
const NOTE_ROWS = 2;
const FONT_SIZE = 13;
/** From the character to the card. The tail fills it. */
const RISE = 10;
/** A card can stand this much higher to pass a crown or a line beside its character. */
const RISES = [RISE, 26, 44, 62, 80];
/** The only question of the map can stand higher, because its card always shows. */
const TALL_RISES = [...RISES, 104, 130, 160, 190];
/** The edge of the view stays this far away. */
const VIEW_GAP = 6;
const TAILS = [0.5, 0.82, 0.18, 0.86, 0.14, 0.93, 0.07];
const SIDE_TAILS = [0.5, 0.75, 0.25];
/** What an opened card pays to cover the name of its own character. */
const OWN_NAME = 4;
/** What a card pays for each part of a line that it covers. The start and the arrow cost more. */
const LINE_PART = 0.04;
const LINE_END = 2;
/** A card stays close to its character when no line is in the way. */
const RISE_STEP = 0.002;
/**
 * What a card pays to lie on the floor or the walls of another place, for its full area. It is more
 * than the name of its own character, so a card first looks for room in its own place.
 */
export const STRANGE_GROUND = 5;
/** Free width around the stem of a card. */
const STEM = 6;

type Span = Pick<Rect, "x" | "width">;

/** Cards to the right and to the left of `span`. */
function besideOf(span: Span, make: (side: CardSide, tail: number, x: number) => CardSpot) {
  return SIDE_TAILS.flatMap(tail => [
    make("right", tail, span.x + span.width + RISE),
    make("left", tail, span.x - CARD_WIDTH - RISE),
  ]);
}

const question = (seat: SceneSeat) => seat.session.question ?? "";

/** An approval shows its full question. The other cards cut a long one. */
function questionRows(seat: SceneSeat): number {
  const width = textWidth(question(seat), FONT_SIZE);
  const rows = Math.max(1, Math.ceil(width / (CARD_WIDTH - CARD_PADDING)));
  return showsFullQuestion(seat.session.interaction) ? rows : Math.min(rows, MAX_LINES);
}

function actionHeight(seat: SceneSeat): number {
  const { action, incomplete } = seat.session.interaction ?? {};
  const rows = incomplete ? NOTE_ROWS : action ? actionRows(action) : 0;
  return seat.online && rows > 0 ? ACTION_GAP + ACTION_LINE * rows : 0;
}

function cardHeight(seat: SceneSeat): number {
  const wraps = seat.online && seat.session.interaction?.choices?.length === WRAPPED_CHOICES;
  return CARD_REST + LINE * questionRows(seat) + actionHeight(seat) + (wraps ? CARD_ROW : 0);
}

/** Screen pixels that a card needs above the head of its character. */
export function cardRise(seat: SceneSeat): number {
  return cardHeight(seat) + RISE;
}

interface CardChoice {
  /** Adds the places beside the name, for a card that always opens. */
  clear?: boolean;
  /** Adds the places high above the character. */
  tall?: boolean;
}

export function optionsFor(
  seat: SceneSeat,
  zoom: number,
  name: NameSpot | undefined,
  { clear = false, tall = false }: CardChoice = {}
): CardSpot[] {
  const body = scaled(figureRect(seat), zoom);
  const head = { x: body.x + body.width / 2, y: body.y };
  const height = cardHeight(seat);
  const spot = (side: CardSide, tail: number, x: number, y: number, rise = RISE): CardSpot => ({
    side,
    tail,
    rise,
    dx: x - head.x,
    dy: y - head.y,
    rect: { x, y, width: CARD_WIDTH, height },
  });
  const middle = body.y + body.height / 2;
  const beside = (side: CardSide, tail: number, x: number) =>
    spot(side, tail, x, middle - height * tail);
  const floor = Math.max(body.y + body.height, name ? name.rect.y + name.rect.height : 0);
  return [
    ...(tall ? TALL_RISES : RISES).flatMap(rise =>
      TAILS.map(tail => spot("top", tail, head.x - CARD_WIDTH * tail, head.y - height - rise, rise))
    ),
    ...besideOf(body, beside),
    ...TAILS.map(tail => spot("bottom", tail, head.x - CARD_WIDTH * tail, floor + RISE)),
    ...(clear && name ? besideOf(name.rect, beside) : []),
  ];
}

/** The places that the edge of the view does not cut. */
export function placesInView(spots: readonly CardSpot[], view: Rect | null): readonly CardSpot[] {
  if (!view) return spots;
  const area = grown(view, -VIEW_GAP);
  return spots.filter(({ rect }) => inside(rect, area));
}

export interface LineField {
  /** Small parts of the lines between places. */
  lines: Occupied;
  /** The start and the arrow of each line. */
  lineEnds: Occupied;
}

export interface CardField extends LineField {
  zoom: number;
  view: Rect | null;
  /** Names, place labels, controls, markers and other cards. */
  taken: Occupied;
  /** Every character of the map. */
  figures: Occupied;
  marks: Occupied;
  /** The floor and the walls of every place. */
  grounds: readonly PlaceGround[];
}

export const onLines = (rect: Rect, { lines, lineEnds }: LineField) =>
  lines.hits(rect) * LINE_PART + lineEnds.hits(rect) * LINE_END;

/** The line from a card that stands higher down to its character. It is empty for other cards. */
export function stemOf({ side, rect, tail, rise }: CardSpot): Rect {
  const { x, y, width, height } = rect;
  const long = side === "top" && rise > RISE;
  return {
    x: x + width * tail - STEM / 2,
    y: y + height,
    width: long ? STEM : 0,
    height: long ? rise : 0,
  };
}

/** The free side that covers the least of the lines and of the other places, or null. */
export function placeCard(
  seat: SceneSeat,
  name: NameSpot | undefined,
  field: CardField
): CardSpot | null {
  const { zoom, view, taken, figures, marks, grounds } = field;
  const own = markRect(seat, zoom);
  const free = placesInView(optionsFor(seat, zoom, name), view).filter(spot => {
    const { rect } = spot;
    return (
      taken.hits(rect) === 0 &&
      taken.hits(stemOf(spot)) === 0 &&
      figures.hits(rect) === 0 &&
      marks.hits(rect) === (overlaps(own, rect) ? 1 : 0)
    );
  });
  const costs = free.map(
    ({ rect, rise }) =>
      onLines(rect, field) +
      rise * RISE_STEP +
      strangeShare(rect, grounds, seat.computerId) * STRANGE_GROUND
  );
  return free[costs.indexOf(Math.min(...costs))] ?? null;
}

/** The card that the owner opens with the pointer or the focus. It can lie over the map. */
export function openCard(seat: SceneSeat, name: NameSpot | undefined, field: CardField): CardSpot {
  const { zoom, view, taken, figures, grounds } = field;
  const options = optionsFor(seat, zoom, name, { clear: true }).map(option => ({
    option,
    cost:
      (view && !inside(option.rect, view) ? 100 : 0) +
      (name && overlaps(option.rect, name.rect) ? OWN_NAME : 0) +
      figures.covers(option.rect) +
      taken.hits(option.rect) +
      onLines(option.rect, field) +
      strangeShare(option.rect, grounds, seat.computerId),
  }));
  return options.reduce((best, item) => (item.cost < best.cost ? item : best)).option;
}
