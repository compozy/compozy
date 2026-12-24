import { findFoldedOccurrences } from "@/systems/session/lib/session-find-text";

/*
 * DOM ranges for find (S8): every occurrence of the searched texts inside the
 * rendered rows, cut in the original text with the daemon's folding, plus the
 * one range a jump lands on. A literal search has one text, a word search has
 * one or more for each word. Pure DOM reads; nothing here mutates React's tree.
 */

function textNodeRanges(node: Text, needle: string): Range[] {
  return findFoldedOccurrences(node.data, needle).map(span => {
    const range = new Range();
    range.setStart(node, span.start);
    range.setEnd(node, span.end);
    return range;
  });
}

/** The range that starts first in one text node, whatever the needle. */
function earliestRange(node: Text, needles: readonly string[]): Range | null {
  let earliest: Range | null = null;
  for (const needle of needles) {
    const range = textNodeRanges(node, needle)[0];
    if (range && (earliest === null || range.startOffset < earliest.startOffset)) earliest = range;
  }
  return earliest;
}

/**
 * Content a row hosts but does not own: a derived child's inherited
 * conversation sits in its first row and is the source's text, never a match
 * of the child's find (#1885 C4).
 */
const FIND_SKIP_SELECTOR = "[data-find-skip]";

function insideSkipped(node: Node): boolean {
  const element = node instanceof Element ? node : node.parentElement;
  return element?.closest(FIND_SKIP_SELECTOR) != null;
}

function* textNodes(scope: Node): Generator<Text> {
  const walker = document.createTreeWalker(scope, NodeFilter.SHOW_TEXT, {
    acceptNode: node => (insideSkipped(node) ? NodeFilter.FILTER_REJECT : NodeFilter.FILTER_ACCEPT),
  });
  for (let node = walker.nextNode(); node; node = walker.nextNode()) {
    yield node as Text;
  }
}

export interface FindRanges {
  matches: Range[];
  active: Range[];
}

/**
 * All occurrences under `root`'s message rows. In the active row, the first occurrence of each
 * searched text is the active mark: the words of one match can be apart.
 */
export function collectFindRanges(
  root: ParentNode,
  needles: readonly string[],
  activeMessageId: string | null
): FindRanges {
  const matches: Range[] = [];
  const active = new Map<string, Range>();
  for (const row of root.querySelectorAll<HTMLElement>("[data-message-id]")) {
    const isActiveRow = activeMessageId !== null && row.dataset.messageId === activeMessageId;
    for (const node of textNodes(row)) {
      for (const needle of needles) {
        const ranges = textNodeRanges(node, needle);
        const first = ranges[0];
        if (isActiveRow && first && !active.has(needle)) active.set(needle, first);
        matches.push(...ranges);
      }
    }
  }
  return { active: [...active.values()], matches };
}

/** The first occurrence of any needle under `scope`, or `null`. */
export function firstFindRange(scope: Node, needles: readonly string[]): Range | null {
  for (const node of textNodes(scope)) {
    const range = earliestRange(node, needles);
    if (range) return range;
  }
  return null;
}

/**
 * Where a jump lands inside a message row: the matched text inside the matched
 * part when both are on screen, else the part itself, else the first
 * occurrence anywhere in the row, else nothing (the row's top edge lands).
 */
export function locateFindTarget(
  row: HTMLElement,
  partIndex: number | null,
  needles: readonly string[]
): Range | null {
  const part =
    partIndex === null
      ? null
      : (Array.from(
          row.querySelectorAll<HTMLElement>(
            `[data-part-index="${partIndex}"], [data-part-indices~="${partIndex}"]`
          )
        ).find(candidate => !insideSkipped(candidate)) ?? null);
  if (part) {
    const inPart = firstFindRange(part, needles);
    if (inPart) return inPart;
    const whole = new Range();
    whole.selectNodeContents(part);
    return whole;
  }
  return firstFindRange(row, needles);
}
