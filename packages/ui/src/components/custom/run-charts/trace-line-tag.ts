/** The words beside a bar, for example "12 min", and the side where they fit. */
import type { Locale } from "@compozy/i18n";

import { tagSide, type TraceAxis, type TraceTagSide } from "./trace-axis-model";
import { spanEnd, type TraceNode } from "./trace-model";
import { nodeLengthText } from "./trace-texts";

/** Width of one character of the length text, and of the "Longest" chip with its gap. */
const CHAR_PX = 6.4;
const CHIP_PX = 58;

export interface TraceLineTag {
  /** The words beside the bar. */
  length: string | null;
  side: TraceTagSide;
}

interface LineTagInput {
  axis: TraceAxis;
  /** Width of the bars in px. */
  width: number;
  now: number;
  locale: Locale;
  longest: boolean;
}

/** The words of a line at the moment and their place. Both keep their value in most frames. */
export function lineTag(
  node: TraceNode,
  { axis, width, now, locale, longest }: LineTagInput
): TraceLineTag {
  const length = nodeLengthText(node, now, locale);
  if (length === null) return { length, side: "after" };
  const need = length.length * CHAR_PX + (longest ? CHIP_PX : 0) + 12;
  return { length, side: tagSide(axis, node.start, spanEnd(node, now), width, need) };
}
