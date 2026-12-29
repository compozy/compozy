/** Where the envelope and the word of a line stand. They touch no character, name or label. */
import type { Locale } from "@compozy/i18n";

import type { Detail } from "../contract";
import { curveAt } from "../layout/curve";
import type { PlaceLink } from "../layout/links";
import type { Rect } from "./camera";
import { isCut } from "./geometry";
import { wordOf } from "./link-word";
import { Occupied } from "./occupied";
import { textWidth } from "./text-width";

export interface LinkSpot {
  /** Where the envelope stands on its line, from 0 to 1. */
  at: number;
  /** The word shows only where it has a free place. */
  word: boolean;
}

const ENVELOPE = { width: 34, height: 26 };
const WORD = { padding: 16, height: 20 };
const FONT_SIZE = 12;
/** The middle comes first, then small steps to both ends. */
const SPOTS = Array.from(
  { length: 19 },
  (_, index) => 0.5 + Math.ceil(index / 2) * 0.04 * (index % 2 ? -1 : 1)
);

const PARTS = 48;
const PART = 8;
/** Parts at each end of a line that a card must leave free. */
const END_PARTS = 6;

/** Small rectangles along each line, and the ones at its start and its arrow. */
export function linkParts(links: readonly PlaceLink[], zoom: number) {
  const [lines, lineEnds] = [new Occupied(), new Occupied()];
  for (const { points } of links) {
    for (let index = 0; index <= PARTS; index += 1) {
      const { x, y } = curveAt(points, index / PARTS);
      const rect = { x: x * zoom - PART / 2, y: y * zoom - PART / 2, width: PART, height: PART };
      lines.add(rect);
      if (index < END_PARTS || index > PARTS - END_PARTS) lineEnds.add(rect);
    }
  }
  return { lines, lineEnds };
}

export function planLinks(
  links: readonly PlaceLink[],
  zoom: number,
  detail: Detail,
  taken: Occupied,
  figures: Occupied,
  view: Rect | null,
  locale: Locale
): ReadonlyMap<string, LinkSpot> {
  const spots = new Map<string, LinkSpot>();
  const heaviest = [...links].sort(
    (a, b) => b.count - a.count || (a.ageSeconds ?? 0) - (b.ageSeconds ?? 0)
  );
  for (const link of heaviest) {
    const word = wordOf(link, detail, locale);
    const words = textWidth(word, FONT_SIZE) + WORD.padding;
    const rectAt = (at: number, hasWord: boolean): Rect => {
      const { x, y } = curveAt(link.points, at);
      const isRow = hasWord && detail === "far";
      const beside = isRow ? ENVELOPE.width + words : Math.max(words, ENVELOPE.width);
      const width = hasWord ? beside : ENVELOPE.width;
      return {
        x: x * zoom - (isRow ? ENVELOPE.width : width) / 2,
        y: y * zoom - ENVELOPE.height / 2,
        width,
        height: ENVELOPE.height + (hasWord && !isRow ? WORD.height : 0),
      };
    };
    const free = (hasWord: boolean) =>
      SPOTS.find(at => {
        const rect = rectAt(at, hasWord);
        return !isCut(rect, view) && taken.hits(rect) === 0 && figures.hits(rect) === 0;
      });
    const full = word ? free(true) : undefined;
    const at = full ?? free(false);
    if (at === undefined) continue;
    spots.set(link.id, { at, word: full !== undefined });
    taken.add(rectAt(at, full !== undefined));
  }
  return spots;
}
