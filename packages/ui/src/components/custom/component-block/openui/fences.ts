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
}

/** Each `openui` fence in reading order. An unclosed last fence is included. */
export function scanOpenUIFences(markdown: string): ScannedOpenUIFence[] {
  const fences: ScannedOpenUIFence[] = [];
  let open: OpenFence | null = null;
  for (const line of markdown.split("\n")) {
    if (open) {
      if (!closes(line, open)) {
        open.lines.push(line);
        continue;
      }
      if (open.openui) fences.push({ code: trimEnd(open.lines.join("\n")), closed: true });
      open = null;
      continue;
    }
    const match = FENCE_OPEN.exec(line);
    if (!match?.[1]) continue;
    const marker = match[1];
    if (marker[0] === "`" && line.slice(line.indexOf(marker) + marker.length).includes("`")) {
      continue;
    }
    open = { marker, openui: (match[2] ?? "").toLowerCase() === "openui", lines: [] };
  }
  if (open?.openui) fences.push({ code: trimEnd(open.lines.join("\n")), closed: false });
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
