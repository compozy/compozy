/**
 * Locates `openui` fences in markdown text. The fence index of the resolve contract is the
 * zero-based order of `openui` fences in the message, so a fenced code renderer maps its code
 * back to that order.
 */

const FENCE_OPEN = /^ {0,3}(`{3,}|~{3,})[ \t]*([^\s`]*)/;
const FENCE_CLOSE = /^ {0,3}(`{3,}|~{3,})[ \t]*$/;

interface OpenFence {
  marker: string;
  openui: boolean;
  line: number;
  lines: string[];
}

function trimEnd(code: string): string {
  return code.replace(/\s+$/, "");
}

function closes(line: string, fence: OpenFence): boolean {
  const match = FENCE_CLOSE.exec(line);
  const marker = match?.[1];
  return !!marker && marker[0] === fence.marker[0] && marker.length >= fence.marker.length;
}

export interface ScannedOpenUIFence {
  code: string;
  /** The closing marker arrived: the fence text is final even while the message streams. */
  closed: boolean;
  /** The zero-based line of the opening marker in the scanned text. */
  line: number;
}

function scanned(fence: OpenFence, closed: boolean): ScannedOpenUIFence {
  return { code: trimEnd(fence.lines.join("\n")), closed, line: fence.line };
}

/** Each `openui` fence in reading order. An unclosed last fence is included. */
export function scanOpenUIFences(markdown: string): ScannedOpenUIFence[] {
  const fences: ScannedOpenUIFence[] = [];
  let open: OpenFence | null = null;
  for (const [index, line] of markdown.split("\n").entries()) {
    if (open) {
      if (!closes(line, open)) {
        open.lines.push(line);
        continue;
      }
      if (open.openui) fences.push(scanned(open, true));
      open = null;
      continue;
    }
    const match = FENCE_OPEN.exec(line);
    if (!match?.[1]) continue;
    const marker = match[1];
    if (marker[0] === "`" && line.slice(line.indexOf(marker) + marker.length).includes("`")) {
      continue;
    }
    open = { marker, openui: (match[2] ?? "").toLowerCase() === "openui", line: index, lines: [] };
  }
  if (open?.openui) fences.push(scanned(open, false));
  return fences;
}

/**
 * The index of `code` among `fences`: the exact fence, else the last fence it starts (a fence
 * that is still streaming), else the last fence.
 */
export function fenceIndexOf(fences: readonly ScannedOpenUIFence[], code: string): number {
  const target = trimEnd(code);
  const exact = fences.findIndex(fence => fence.code === target);
  if (exact >= 0) return exact;
  for (let index = fences.length - 1; index >= 0; index -= 1) {
    const fence = fences[index]?.code ?? "";
    if (fence.startsWith(target) || (fence !== "" && target.startsWith(fence))) return index;
  }
  return Math.max(0, fences.length - 1);
}

/**
 * The index of a placed fence among `fences`. A placement knows the line of its opening marker,
 * so identical fences keep separate indexes. Without a matching line it falls back to
 * `fenceIndexOf`.
 */
export function placedFenceIndex(
  fences: readonly ScannedOpenUIFence[],
  code: string,
  line: number | undefined
): number {
  const placed = line === undefined ? -1 : fences.findIndex(fence => fence.line === line);
  return placed >= 0 ? placed : fenceIndexOf(fences, code);
}

/** The number of `openui` fences before each block of a document split into blocks. */
export function blockFenceStarts(blocks: readonly (readonly ScannedOpenUIFence[])[]): number[] {
  const starts: number[] = [];
  let count = 0;
  for (const fences of blocks) {
    starts.push(count);
    count += fences.length;
  }
  return starts;
}
