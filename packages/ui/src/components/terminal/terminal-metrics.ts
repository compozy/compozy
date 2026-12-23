/**
 * Type metrics for the emulator, read from CSS rather than hardcoded.
 *
 * The emulator needs numbers, but the numbers belong to the design system. The
 * consumer styles the container with tokens and this module translates whatever
 * CSS resolved into the shape the emulator wants, so the primitive carries no
 * product-specific type scale of its own.
 *
 * Line height needs a real conversion. CSS multiplies the font size; the
 * emulator multiplies the face's own content height, which already holds the
 * ascent and descent. Passing the CSS number through would count that space
 * twice and leave a gap between rows, where box drawing breaks.
 */

export interface TerminalTypeMetrics {
  fontFamily: string;
  fontSize: number;
  lineHeight: number;
  letterSpacing: number;
}

const FALLBACK_FONT_FAMILY = "monospace";
const FALLBACK_FONT_SIZE = 12;
const FALLBACK_LINE_HEIGHT = 1.3;
/** The emulator throws below this multiple. */
const MIN_LINE_HEIGHT = 1;

export function readTerminalMetrics(element: HTMLElement): TerminalTypeMetrics {
  const view = element.ownerDocument?.defaultView;
  if (!view) {
    return {
      fontFamily: FALLBACK_FONT_FAMILY,
      fontSize: FALLBACK_FONT_SIZE,
      lineHeight: FALLBACK_LINE_HEIGHT,
      letterSpacing: 0,
    };
  }
  const computed = view.getComputedStyle(element);
  const fontSize = parsePixels(computed.fontSize) ?? FALLBACK_FONT_SIZE;
  const fontFamily = computed.fontFamily.trim() || FALLBACK_FONT_FAMILY;
  const rowHeight = parseLineHeight(computed.lineHeight, fontSize) * fontSize;
  const contentHeight = measureContentHeight(fontFamily, fontSize) ?? fontSize;
  return {
    fontFamily,
    fontSize,
    lineHeight: Math.max(MIN_LINE_HEIGHT, rowHeight / contentHeight),
    letterSpacing: parsePixels(computed.letterSpacing) ?? 0,
  };
}

/** True when two metric sets would lay the grid out identically. */
export function terminalMetricsEqual(
  left: TerminalTypeMetrics,
  right: TerminalTypeMetrics
): boolean {
  return (
    left.fontFamily === right.fontFamily &&
    left.fontSize === right.fontSize &&
    left.lineHeight === right.lineHeight &&
    left.letterSpacing === right.letterSpacing
  );
}

function parsePixels(value: string): number | null {
  const parsed = Number.parseFloat(value);
  return Number.isFinite(parsed) ? parsed : null;
}

/** The height the emulator measures for one row of this face, before any multiplier. */
function measureContentHeight(fontFamily: string, fontSize: number): number | null {
  if (typeof OffscreenCanvas === "undefined") return null;
  const context = new OffscreenCanvas(1, 1).getContext("2d");
  if (!context) return null;
  context.font = `${fontSize}px ${fontFamily}`;
  const metrics = context.measureText("W");
  const height = metrics.fontBoundingBoxAscent + metrics.fontBoundingBoxDescent;
  return Number.isFinite(height) && height > 0 ? height : null;
}

/** The CSS line height as a multiple of the font size, whichever form CSS answers in. */
function parseLineHeight(value: string, fontSize: number): number {
  const trimmed = value.trim();
  if (trimmed === "" || trimmed === "normal") return FALLBACK_LINE_HEIGHT;
  const parsed = Number.parseFloat(trimmed);
  if (!Number.isFinite(parsed) || parsed <= 0) return FALLBACK_LINE_HEIGHT;
  if (trimmed.endsWith("px")) {
    return fontSize > 0 ? parsed / fontSize : FALLBACK_LINE_HEIGHT;
  }
  return parsed;
}
