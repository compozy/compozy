/** Lines that the operator selected in the viewer, 1-based and inclusive. */
export interface CodeViewerSelection {
  startLine: number;
  endLine: number;
}

/** Where the selection's action goes, in pixels from the start edges of the source area. */
export interface CodeViewerSelectionPlace {
  left: number;
  /** Null when the selection leaves no free row: the action docks under the code. */
  top: number | null;
}

/** An action row and its gap. The first line has 20 px above it, so its action goes below. */
export const SELECTION_ACTION_SPACE = 40;
const SELECTION_ACTION_GAP = 6;

// Both lookups are missing in some engine.
type SelectingShadowRoot = ShadowRoot & { getSelection?: () => Selection | null };
type ComposedSelection = Omit<Selection, "getComposedRanges"> &
  Partial<Pick<Selection, "getComposedRanges">>;

/** Rendered content lines (`[data-line]`) inside the viewer's Pierre shadow roots. */
export function renderedLines(container: HTMLElement): Element[] {
  const lines: Element[] = [];
  for (const host of container.querySelectorAll("diffs-container")) {
    const root = host.shadowRoot ?? host;
    lines.push(...root.querySelectorAll("[data-line]"));
  }
  return lines;
}

export function lineNumber(line: Element): number {
  return Number(line.getAttribute("data-line"));
}

function liveRange(doc: Document, range: AbstractRange): Range | null {
  if (range.collapsed) return null;
  const live = doc.createRange();
  live.setStart(range.startContainer, range.startOffset);
  live.setEnd(range.endContainer, range.endOffset);
  return live.collapsed ? null : live;
}

/**
 * The text selection inside the viewer. The code is in a shadow root, which hides it from
 * `document.getSelection()`: Chromium answers on the root itself, other engines with
 * `getComposedRanges`.
 */
function selectedRange(container: HTMLElement): Range | null {
  const doc = container.ownerDocument;
  const shadowRoots: SelectingShadowRoot[] = [];
  for (const host of container.querySelectorAll("diffs-container")) {
    if (host.shadowRoot) shadowRoots.push(host.shadowRoot);
  }
  for (const root of shadowRoots) {
    const selection = root.getSelection?.();
    if (selection && selection.rangeCount > 0 && !selection.isCollapsed) {
      return liveRange(doc, selection.getRangeAt(0));
    }
  }
  const selection: ComposedSelection | null = doc.getSelection();
  const [range] = selection?.getComposedRanges?.({ shadowRoots }) ?? [];
  return range ? liveRange(doc, range) : null;
}

/**
 * Whether the range only touches an end of `line`, without a character of it. A blank line has no
 * character: it counts as selected unless the range stops in it, before its line break.
 */
function touchesOnly(range: Range, line: Element): boolean {
  const part = line.ownerDocument.createRange();
  part.selectNodeContents(line);
  const blank = part.toString().replaceAll("\n", "") === "";
  const endsHere = part.comparePoint(range.endContainer, range.endOffset) === 0;
  if (part.comparePoint(range.startContainer, range.startOffset) === 0) {
    part.setStart(range.startContainer, range.startOffset);
  }
  if (endsHere) part.setEnd(range.endContainer, range.endOffset);
  if (blank) return endsHere && part.toString() === "";
  return part.toString().replaceAll("\n", "") === "";
}

/** Whether any text in the viewer is selected, on screen or not. */
export function hasCodeSelection(source: HTMLElement): boolean {
  return selectedRange(source) !== null;
}

/**
 * The selected lines and the place of their action. Line numbers come from the rows. `anchorLine`
 * is where a drag started: the viewer renders only the rows near the viewport, so a long drag can
 * leave that row out of the document while the selection still includes it.
 */
export function readCodeSelection(
  source: HTMLElement,
  anchorLine: number | null
): (CodeViewerSelection & CodeViewerSelectionPlace) | null {
  const range = selectedRange(source);
  if (!range) return null;
  const rendered = renderedLines(source);
  const rows = rendered.filter(line => range.intersectsNode(line));
  while (rows.length > 1 && touchesOnly(range, rows.at(-1)!)) rows.pop();
  while (rows.length > 1 && touchesOnly(range, rows[0]!)) rows.shift();
  const first = rows[0];
  const last = rows.at(-1);
  if (!first || !last) return null;

  const frame = source.getBoundingClientRect();
  const top = first.getBoundingClientRect();
  const { bottom } = last.getBoundingClientRect();
  // Scrolled out of view: the action comes back with its lines.
  if (bottom <= frame.top || top.top >= frame.bottom) return null;

  const numbers = [lineNumber(first), lineNumber(last)];
  if (anchorLine !== null && !rendered.some(line => lineNumber(line) === anchorLine)) {
    numbers.push(anchorLine);
  }
  const roomAbove = top.top - frame.top;
  const roomBelow = frame.bottom - bottom;
  return {
    startLine: Math.min(...numbers),
    endLine: Math.max(...numbers),
    left: Math.max(0, Math.round(top.left - frame.left)),
    top:
      roomAbove >= SELECTION_ACTION_SPACE
        ? Math.round(roomAbove - SELECTION_ACTION_SPACE + SELECTION_ACTION_GAP)
        : roomBelow >= SELECTION_ACTION_SPACE
          ? Math.round(bottom - frame.top + SELECTION_ACTION_GAP)
          : null,
  };
}
