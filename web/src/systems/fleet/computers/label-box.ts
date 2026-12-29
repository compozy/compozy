/**
 * The size of the name label of a place, in screen pixels. The layout keeps ground free for it, the
 * lines go around it and the stage draws it, so all of them read the size here.
 */
import type { Detail, FleetComputer, FleetComputerLink, FleetSessionState } from "../contract";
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

/** What the label says about a computer that does not answer. */
export const LINK_WORDS: Readonly<Record<Exclude<FleetComputerLink, "online">, string>> = {
  connecting: "Connecting",
  reconnecting: "Connecting",
  offline: "Offline",
  failed: "Needs attention",
  incompatible: "Incompatible",
  needs_pro: "Needs Pro",
};

/** What the owner can do about it. */
export const LINK_ACTION: Readonly<Partial<Record<FleetComputerLink, string>>> = {
  offline: "Reconnect",
  failed: "Retry",
  incompatible: "Update",
  needs_pro: "Upgrade",
};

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

/** The words under the name, or null. */
export function secondWords(computer: FleetComputer, form: PlaceLabelForm): string | null {
  if (form === "name") return null;
  const model = modelLine(computer);
  if (computer.link === "online") return model;
  const seen = computer.lastSeen ? `Last seen ${computer.lastSeen}` : null;
  const words = form === "full" ? [model, seen] : [seen];
  return words.filter(Boolean).join(" · ") || null;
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
  measure: MeasureText
): LabelBox {
  const { icon, name, height } = labelScale(detail);
  const online = computer.link === "online";
  let first = Math.min(NAME_MAX, measure(computer.name, name) * 1.04);
  if (online && form === "full") {
    const shown = COUNTED.filter(state => counts[state] > 0);
    const rest = counts.total > 0 ? "At rest" : "No sessions";
    const numbers = shown.reduce(
      (sum, state) => sum + COUNT.glyph + measure(String(counts[state]), TEXT) + COUNT.gap,
      0
    );
    first += GAP + (shown.length > 0 ? numbers : measure(rest, TEXT));
  }
  if (computer.link !== "online" && form !== "name") {
    first += GAP + STATUS_MARK + measure(LINK_WORDS[computer.link], TEXT);
  }
  const second = secondWords(computer, form);
  const words = Math.max(first, second ? measure(second, TEXT) : 0);
  const action = form === "name" ? undefined : LINK_ACTION[computer.link];
  const button = action ? GAP + BUTTON + measure(action, TEXT) : 0;
  return { width: Math.ceil(SIDES + icon + GAP + words + button + SLACK), height };
}
