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
/** One line of the facts or the words below the name, in a label that has no room beside it. */
const LINE = 18;
/** The longest name before it ends with dots. */
const NAME_MAX = 210;
/** A shorter name says too little, so the facts go below it. */
const NAME_MIN = 80;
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
function secondWords(computer: FleetComputer, form: PlaceLabelForm, locale: Locale): string | null {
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
  /** The most pixels of the name. */
  name: number;
  /** The words under the name, or null. */
  words: string | null;
  /** The lines below the name when the facts have no room beside it, or 0. */
  stack: number;
}

export interface LabelBoxOptions {
  locale?: Locale;
  /** The widest label that the view has room for. */
  room?: number;
}

/** The width of what the label says beside the name, or 0. */
function factsWidth(
  computer: FleetComputer,
  counts: StateCounts,
  form: PlaceLabelForm,
  measure: MeasureText,
  locale: Locale
): number {
  const trouble = form === "name" ? null : troubleOf(computer, locale);
  if (trouble) return STATUS_MARK + measure(trouble.status, TEXT);
  if (form !== "full") return 0;
  const shown = COUNTED.filter(state => counts[state] > 0);
  const numbers = shown.reduce(
    (sum, state) => sum + COUNT.glyph + measure(String(counts[state]), TEXT) + COUNT.gap,
    0
  );
  const more = moreFinishedSign(computer);
  return (
    (shown.length > 0 ? numbers : measure(restWords(counts, locale), TEXT)) +
    (more ? COUNT.gap + measure(more, TEXT) : 0)
  );
}

/**
 * In a view with less `room`, the name gets shorter first. When too little of it is left, the facts
 * and the words go below it, so the state, the last contact and the button always show.
 */
export function labelBox(
  computer: FleetComputer,
  counts: StateCounts,
  form: PlaceLabelForm,
  detail: Detail,
  measure: MeasureText,
  { locale = getLocale(), room = Infinity }: LabelBoxOptions = {}
): LabelBox {
  const { icon, name: size, height } = labelScale(detail);
  const natural = Math.min(NAME_MAX, measure(computer.name, size) * 1.04);
  const facts = factsWidth(computer, counts, form, measure, locale);
  const beside = facts > 0 ? GAP + facts : 0;
  const words = secondWords(computer, form, locale);
  const second = words ? measure(words, TEXT) : 0;
  const action = form === "name" ? null : troubleOf(computer, locale)?.action;
  const button = action ? GAP + BUTTON + measure(action, TEXT) : 0;
  const rest = SIDES + icon + GAP + button + SLACK;
  const width = Math.ceil(rest + Math.max(natural + beside, second));
  if (width <= room) return { width, height, name: NAME_MAX, words, stack: 0 };

  const full = Math.floor(room);
  const free = full - rest;
  const short = free - beside;
  if (form === "name" || (short >= Math.min(natural, NAME_MIN) && second <= free)) {
    return { width: full, height, name: Math.max(0, short), words, stack: 0 };
  }
  const line = full - SIDES - SLACK;
  // The last contact is more important than the model.
  const below = second > line ? secondWords(computer, "plain", locale) : words;
  const isOneLine = !below || beside + measure(below, TEXT) <= line;
  const stack = facts > 0 && !isOneLine ? 2 : 1;
  return {
    width: full,
    height: height + stack * LINE,
    name: Math.max(0, free),
    words: below,
    stack,
  };
}
