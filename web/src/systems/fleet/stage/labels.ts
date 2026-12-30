/**
 * Decides which names, place names, lines and questions show. Everything here is in screen pixels
 * at one zoom, with the world origin as zero.
 */
import type { Locale } from "@compozy/i18n";

import type { Detail, FleetSnapshot } from "../contract";
import type { PlaceLink } from "../layout/links";
import type { Rect } from "./camera";
import {
  cardRise,
  openCard,
  placeCard,
  stemOf,
  type CardField,
  type CardSpot,
  type LineField,
} from "./card-plan";
import { cardLimit, reserveCards } from "./card-room";
import { grown, moved, overlaps, scaled } from "./geometry";
import { linkParts, planLinks, type LinkSpot } from "./link-plan";
import {
  figuresOf,
  markRect,
  placeAside,
  placeAsk,
  placeName,
  placeOver,
  tagRect,
  withLogo,
  type NameField,
  type NameSpot,
} from "./name-plan";
import { Occupied } from "./occupied";
import { groundsOf, type PlaceGround } from "./place-ground";
import { planPlaceLabels, type PlaceLabelSpot } from "./place-label-plan";
import {
  bodyRect,
  faceRect,
  figureRect,
  headPoint,
  isDrawn,
  logoOf,
  secondLine,
  type Scene,
  type SceneSeat,
} from "./scene";
import type { RestView } from "./hooks/use-rest-view";

export interface LabelPlan {
  names: ReadonlyMap<string, NameSpot>;
  cards: ReadonlyMap<string, CardSpot>;
  places: ReadonlyMap<string, PlaceLabelSpot>;
  links: ReadonlyMap<string, LinkSpot>;
  /** What a card must not cover. The card of the pointer uses it again. */
  field: CardField | null;
}

/** Before the font is here nothing has a known width, so no words show. */
export const NO_LABELS: LabelPlan = {
  names: new Map(),
  cards: new Map(),
  places: new Map(),
  links: new Map(),
  field: null,
};

/** Below this zoom only places, counts and the sessions that need the owner have words. */
export const CALM_ZOOM = 0.25;

/** Side of the mark that stands for agents at rest, in screen pixels. */
const REST_MARK = 30;

/** Screen pixels that the cards of the first questions need above the top of `area`. */
export function questionRise(seats: readonly SceneSeat[], area: Rect, zoom: number): number {
  return seats
    .filter(seat => seat.session.state === "needs_you")
    .reduce(
      (most, seat) => Math.max(most, cardRise(seat) - (headPoint(seat).y - area.y) * zoom),
      0
    );
}

/** Lower wins: leaders, then trouble, then everything else. */
function rank(seat: SceneSeat): number {
  if (seat.seat.kind === "leader") return seat.crown ? 0 : 1;
  if (seat.session.state === "failed") return 2;
  return seat.seat.kind === "group" ? 3 : 4;
}

export interface LabelInput {
  scene: Scene;
  snapshot: FleetSnapshot;
  links: readonly PlaceLink[];
  /** The language of the words on the lines. */
  locale: Locale;
  /** The zoom of the current step. A rest view brings the exact one. */
  zoom: number;
  detail: Detail;
  /** Screen pixels from side to side of the map, or 0 before it has a size. */
  width: number;
  rest: RestView | null;
  /** The drawn part of the world during a zoom, when only its names get a place. */
  window: Rect | null;
  /** The markers on the edge of a rest view, in screen pixels of the map. */
  markers: readonly Rect[];
  selectedId: string | null;
}

/** One order of work. No order is the best for every place, so the plan tries some. */
interface Order {
  /** Names ask for the place of their logo at once. */
  logos: boolean;
  /** Leaders with a crown take their places before the questions, which have more places. */
  leadersFirst: boolean;
  /** A name goes beside its character before it gets shorter. */
  whole: boolean;
}

const ORDERS: readonly Order[] = [
  { logos: true, leadersFirst: false, whole: false },
  { logos: true, leadersFirst: true, whole: false },
  { logos: false, leadersFirst: false, whole: false },
  { logos: false, leadersFirst: true, whole: false },
  { logos: false, leadersFirst: false, whole: true },
  { logos: true, leadersFirst: true, whole: true },
];

/** What a plan loses for each thing that it cannot show. */
const LOSS = { ask: 100, card: 40, name: 10, cut: 4, aside: 1.5, logo: 1 } as const;

interface Attempt {
  plan: LabelPlan;
  loss: number;
}

/**
 * The plan that shows the most. The first complete one wins, so most views need one try. While the
 * zoom moves there is no time to compare, so only a view at rest tries every order.
 */
export function planLabels(input: LabelInput): LabelPlan {
  const base = baseOf(input);
  let best: Attempt | null = null;
  for (const order of input.rest ? ORDERS : ORDERS.slice(0, 1)) {
    const next = attempt(input, base, order);
    if (!best || next.loss < best.loss) best = next;
    if (best.loss === 0) break;
  }
  return best!.plan;
}

interface Base {
  /** Controls, markers and the marks of agents at rest. */
  fixed: readonly Rect[];
  places: ReadonlyMap<string, PlaceLabelSpot>;
  /** The seats that can be on the screen. */
  seats: readonly SceneSeat[];
  asking: readonly SceneSeat[];
  /** The most cards of this view, and the ones that already have their ground. */
  limit: number;
  cards: ReadonlyMap<string, CardSpot>;
  lines: LineField;
  /** The ground of every place. A card stays off the ones that are not its own. */
  grounds: readonly PlaceGround[];
}

/** What is the same in every order: the questions come first, then the computer names. */
function baseOf({ scene, snapshot, detail, rest, markers, window, ...input }: LabelInput): Base {
  const zoom = rest?.zoom ?? input.zoom;
  const view = rest?.view ?? null;
  const fixed = view
    ? [...rest!.controls, ...markers].map(rect => moved(rect, view.x, view.y))
    : [];
  if (detail === "far") {
    for (const { rest: mark } of scene.places) {
      if (!mark) continue;
      const [x, y] = [mark.at.x * zoom - REST_MARK / 2, mark.at.y * zoom - REST_MARK];
      fixed.push({ x, y, width: REST_MARK, height: REST_MARK });
    }
  }
  const seats = window
    ? scene.places.flatMap(place =>
        overlaps(place.bounds, window)
          ? place.seats.filter(seat => overlaps(figureRect(seat), window))
          : []
      )
    : scene.places.flatMap(place => place.seats);
  const asking = seats.filter(seat => seat.session.state === "needs_you");
  const questions = snapshot.sessions.filter(
    ({ state, question }) => state === "needs_you" && question
  );
  const limit = cardLimit(detail, questions.length);
  const lines = linkParts(input.links, zoom);
  const grounds = groundsOf(scene, zoom);
  const { locale, width } = input;
  const size = { zoom, detail, width, view };
  const labelField = { scene, snapshot, locale, ...size, fixed, cards: [], grounds };
  const wanted = planPlaceLabels(labelField);
  const labels = [...wanted.values()].map(({ rect }) => rect);
  const room = { seats, asking, limit, zoom, detail, view, fixed, labels, lines, grounds };
  const cards = reserveCards(room);
  const ground = [...cards.values()].flatMap(card => [card.rect, stemOf(card)]);
  const isFree = ground.every(rect => labels.every(label => !overlaps(rect, label)));
  const places = isFree ? wanted : planPlaceLabels({ ...labelField, cards: ground });
  return { fixed: [...fixed, ...ground], places, seats, asking, limit, cards, lines, grounds };
}

function attempt(input: LabelInput, base: Base, order: Order): Attempt {
  const { fixed, places, seats, asking, limit, lines, grounds } = base;
  const { scene, links, detail, rest, selectedId } = input;
  const zoom = rest?.zoom ?? input.zoom;
  const view = rest?.view ?? null;
  const taken = new Occupied();
  taken.addAll(fixed);
  taken.addAll([...places.values()].map(({ rect }) => rect));
  const leaders = new Occupied();
  if (detail !== "far") {
    for (const seat of seats) {
      if (seat.seat.kind === "leader") leaders.add(tagRect(seat, zoom, detail));
    }
  }
  const marks = new Occupied();
  marks.addAll(asking.map(seat => markRect(seat, zoom)));
  const field: NameField = {
    zoom,
    detail,
    view,
    taken,
    faces: figuresOf(seats, zoom, detail, faceRect),
    bodies: figuresOf(seats, zoom, detail, bodyRect),
    leaders,
    marks,
    logos: order.logos,
    whole: order.whole,
    homes: new Map(
      scene.places.map(item => [item.plan.computerId, scaled(grown(item.bounds, 20), zoom)])
    ),
  };
  const names = new Map<string, NameSpot>();
  /** Names that do not stand under their character. */
  const asides = new Set<string>();
  const keep = (seat: SceneSeat, spot: NameSpot | null) => {
    if (spot) names.set(seat.id, spot);
  };

  // A name near a side of the view has the fewest places, so it goes first.
  const [start, end] = view
    ? [view.x / zoom, (view.x + view.width) / zoom]
    : [0, scene.world.width];
  const toSide = (seat: SceneSeat) => Math.min(seat.ground.x - start, end - seat.ground.x);
  const shows = (seat: SceneSeat) =>
    seat.id === selectedId ||
    (detail !== "far" && !seat.quiet) ||
    (seat.seat.kind === "leader" && !seat.joined && zoom >= CALM_ZOOM);
  const others = seats.filter(seat => seat.session.state !== "needs_you" && shows(seat));
  const first = (seat: SceneSeat) => (seat.id === selectedId ? -1 : rank(seat));
  const ahead = order.leadersFirst ? others.filter(seat => first(seat) < 1) : [];
  for (const seat of ahead) keep(seat, placeName(seat, field, true));
  for (const seat of [...asking].sort((a, b) => toSide(a) - toSide(b))) {
    keep(seat, placeAsk(seat, field));
  }
  for (const seat of [...others].sort((a, b) => first(a) - first(b))) {
    if (!names.has(seat.id)) keep(seat, placeName(seat, field, first(seat) < 2));
  }

  const figures = new Occupied();
  for (const seat of seats) {
    if (isDrawn(seat, detail)) figures.add(scaled(figureRect(seat), zoom));
  }
  const cardField: CardField = {
    zoom,
    view,
    taken,
    figures,
    marks,
    grounds,
    ...lines,
  };
  const cards = new Map(base.cards);
  for (const seat of asking) {
    if (cards.size >= limit) break;
    if (!seat.session.question || cards.has(seat.id)) continue;
    const card = placeCard(seat, names.get(seat.id), cardField);
    if (!card) continue;
    cards.set(seat.id, card);
    taken.addAll([card.rect, stemOf(card)]);
  }
  for (const seat of asking) {
    if (!cards.has(seat.id)) taken.add(markRect(seat, zoom));
  }
  // The names that found no place under their feet try the free places around the character. They
  // come after the questions, because an open question is more important.
  if (detail !== "far") {
    const beside = { ...field, bodies: figures };
    for (const seat of others) {
      if (names.has(seat.id)) continue;
      const spot =
        placeAside(seat, beside, !order.whole) ??
        (order.whole
          ? (placeName(seat, field, first(seat) < 2, true) ?? placeAside(seat, beside, true))
          : null);
      if (spot) asides.add(seat.id);
      keep(seat, spot);
    }
  }
  for (const seat of seats) {
    const spot = names.get(seat.id);
    if (spot) names.set(seat.id, withLogo(seat, spot, field));
  }
  const wanted = Math.min(limit, asking.filter(seat => seat.session.question).length);
  const loss =
    asking.reduce((sum, seat) => {
      const spot = names.get(seat.id);
      return sum + (spot ? lossOf(seat, spot, zoom, detail) : LOSS.ask);
    }, 0) +
    (wanted - cards.size) * LOSS.card +
    asides.size * LOSS.aside +
    others.reduce((sum, seat) => sum + lossOf(seat, names.get(seat.id), zoom, detail), 0);
  return {
    plan: {
      names,
      cards,
      places,
      links: planLinks(links, zoom, detail, taken, figures, view, input.locale),
      field: cardField,
    },
    loss,
  };
}

function lossOf(seat: SceneSeat, spot: NameSpot | undefined, zoom: number, detail: Detail): number {
  if (!spot) return LOSS.name * (seat.crown ? 2 : 1);
  const cut = spot.width < tagRect(seat, zoom, detail).width;
  return (cut ? LOSS.cut : 0) + (!spot.logo && logoOf(seat) !== null ? LOSS.logo : 0);
}

export interface Focused {
  /** Names of this plan that make place for the one under the pointer. */
  hidden: ReadonlySet<string>;
  name: NameSpot | null;
  card: CardSpot | null;
}

/**
 * What the seat under the pointer or the focus adds to a plan. No other word moves for it, so the
 * map stays still while the pointer crosses it.
 */
export function focusLabels(
  plan: LabelPlan,
  seat: SceneSeat | null,
  detail: Detail,
  /** False after the owner closed the card with Escape. */
  hasCard = true
): Focused {
  const { field } = plan;
  if (!seat || !field) return { hidden: new Set(), name: null, card: null };
  const known = plan.names.get(seat.id);
  const more = secondLine(seat, detail, true) !== secondLine(seat, detail);
  const { zoom, view } = field;
  const name = known && !more ? null : placeOver(seat, { zoom, detail, view }, known);
  const asks = hasCard && seat.session.state === "needs_you" && seat.session.question;
  const card = asks && !plan.cards.has(seat.id) ? openCard(seat, name ?? known!, field) : null;
  const over = [name?.rect, card?.rect].flatMap(rect => rect ?? []);
  const hidden = [...plan.names].flatMap(([id, spot]) =>
    id !== seat.id && over.some(rect => overlaps(rect, spot.rect)) ? [id] : []
  );
  return { hidden: new Set(hidden), name, card };
}
