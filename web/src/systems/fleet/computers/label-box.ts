/**
 * The size of the name label of a place, in screen pixels. The layout keeps ground free for it, the
 * lines go around it and the stage draws it, so all of them read the size here.
 */
import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/computers";

import { troubleOf } from "../chrome/computer-trouble";
import type { Detail, FleetComputer, FleetSessionState } from "../contract";
import { modelLine } from "../lib/model-line";
import type { StateCounts } from "../lib/selectors";

/**
 * `full`: everything. `plain`: without the counts, or without the model when the computer does not
 * answer. `name`: the icon and the name, which always show.
 */
export type PlaceLabelForm = "full" | "plain" | "name";

/** The states with a count on the label, the important one first. */
export const COUNTED: readonly FleetSessionState[] = [
  "needs_you",
  "working",
  "failed",
  "waiting",
  "done",
];

interface LabelScale {
  icon: number;
  /** Font size of the name. */
  name: number;
  height: number;
}

const SMALL: LabelScale = { icon: 28, name: 15, height: 42 };
const LARGE: LabelScale = { icon: 36, name: 18, height: 50 };

export const labelScale = (detail: Detail): LabelScale => (detail === "far" ? SMALL : LARGE);

const TEXT = 12.5;
/** The longest name before it ends with dots. The CSS has the same number. */
export const NAME_MAX = 210;
/** Air at the two sides, and between the icon, the words and the button. */
const SIDES = 20;
const GAP = 10;
/** A glyph with its number, and the air before it. */
const COUNT = { glyph: 18, gap: 8 };
/** The dot or the spinner before a status. */
const STATUS_MARK = 20;
const BUTTON = 48;
/** The interface draws numbers and icons a little wider than the text measure. */
const SLACK = 4;

export type MeasureText = (text: string, size: number) => number;

/** For the layout, which runs before the interface font is here. Most letters are narrower. */
export const roughWidth: MeasureText = (text, size) => text.length * size * 0.56;

/** What stands in place of the counts when no session has one of the counted states. */
export function restWords(counts: StateCounts, locale: Locale = getLocale()): string {
  return counts.total > 0
    ? m.computers_label_at_rest({}, { locale })
    : m.computers_label_no_sessions({}, { locale });
}

/** The words under the name, or null. */
export function secondWords(
  computer: FleetComputer,
  form: PlaceLabelForm,
  locale: Locale = getLocale()
): string | null {
  if (form === "name") return null;
  const model = modelLine(computer);
  if (computer.link === "online") return model;
  const seen = computer.lastSeen
    ? m.computers_last_seen_when({ when: computer.lastSeen }, { locale })
    : null;
  const words = form === "full" ? [model, seen] : [seen];
  return words.filter(Boolean).join(" · ") || null;
}

/** The finished sessions that the map did not load, after the counts. */
export function moreFinishedSign({ moreFinished = 0 }: FleetComputer): string | null {
  return moreFinished > 0 ? `+${moreFinished}` : null;
}

export interface LabelBox {
  width: number;
  height: number;
}

export function labelBox(
  computer: FleetComputer,
  counts: StateCounts,
  form: PlaceLabelForm,
  detail: Detail,
  measure: MeasureText,
  locale: Locale = getLocale()
): LabelBox {
  const { icon, name, height } = labelScale(detail);
  const trouble = form === "name" ? null : troubleOf(computer, locale);
  let first = Math.min(NAME_MAX, measure(computer.name, name) * 1.04);
  if (trouble) {
    first += GAP + STATUS_MARK + measure(trouble.status, TEXT);
  } else if (form === "full") {
    const shown = COUNTED.filter(state => counts[state] > 0);
    const numbers = shown.reduce(
      (sum, state) => sum + COUNT.glyph + measure(String(counts[state]), TEXT) + COUNT.gap,
      0
    );
    first += GAP + (shown.length > 0 ? numbers : measure(restWords(counts, locale), TEXT));
    const more = moreFinishedSign(computer);
    if (more) first += COUNT.gap + measure(more, TEXT);
  }
  const second = secondWords(computer, form, locale);
  const words = Math.max(first, second ? measure(second, TEXT) : 0);
  const button = trouble?.action ? GAP + BUTTON + measure(trouble.action, TEXT) : 0;
  return { width: Math.ceil(SIDES + icon + GAP + words + button + SLACK), height };
}
