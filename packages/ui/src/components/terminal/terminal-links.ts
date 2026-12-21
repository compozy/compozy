import type { IBuffer, IBufferRange, ILink } from "@xterm/xterm";

import type { TerminalInstance } from "./terminal-registry";

/** UTF-16 offsets into a logical line. The end is exclusive. */
export interface TerminalLink {
  start: number;
  end: number;
  hint: string;
  actionLabel: string;
  open(): void;
}

export type TerminalLinkProvider = (line: string) => readonly TerminalLink[];

interface CellSpan {
  start: number;
  end: number;
  x: number;
  y: number;
  width: number;
}

// Bound work on mouse movement. A partial token on either edge must not become a link.
const MAX_LINE_CELLS = 16384;

/** Convert wide cells, combining marks and wrapped rows to the provider's string coordinates. */
export function terminalLogicalLine(buffer: IBuffer, row: number, cols: number) {
  let first = row;
  let last = row;
  while (first > 0 && buffer.getLine(first)?.isWrapped) {
    first--;
    if ((last - first + 1) * cols > MAX_LINE_CELLS) return null;
  }
  while (buffer.getLine(last + 1)?.isWrapped) {
    last++;
    if ((last - first + 1) * cols > MAX_LINE_CELLS) return null;
  }
  if (buffer.getLine(first)?.isWrapped || cols > MAX_LINE_CELLS) return null;
  const spans: CellSpan[] = [];
  const cell = buffer.getNullCell();
  let text = "";
  for (let y = first; y <= last; y++) {
    const line = buffer.getLine(y);
    if (!line) return null;
    for (let x = 0; x < cols; x++) {
      const current = line.getCell(x, cell);
      const width = current?.getWidth();
      if (!current || !width) continue;
      const chars = current.getChars();
      // A wide glyph wrapped before the last empty cell leaves padding, not a space.
      if (
        !chars &&
        x === cols - 1 &&
        y < last &&
        buffer
          .getLine(y + 1)
          ?.getCell(0)
          ?.getWidth() === 2
      )
        continue;
      const start = text.length;
      text += chars || " ";
      const span = { start, end: text.length, x: x + 1, y: y + 1, width };
      for (let offset = start; offset < text.length; offset++) spans.push(span);
    }
  }
  return {
    text,
    range(start: number, end: number): IBufferRange | null {
      const a = spans[start];
      const b = spans[end - 1];
      if (!a || !b || a.start !== start || b.end !== end || end <= start) return null;
      return { start: { x: a.x, y: a.y }, end: { x: b.x + b.width - 1, y: b.y } };
    },
  };
}

export function bindTerminalLinks(instance: TerminalInstance, provide: TerminalLinkProvider) {
  const { terminal, host } = instance;
  function leave(link?: TerminalLink) {
    if (link && instance.hoveredLink !== link) return;
    instance.hoveredLink = null;
    host.removeAttribute("title");
  }

  const registration = terminal.registerLinkProvider({
    provideLinks(lineNumber, callback) {
      const line = terminalLogicalLine(terminal.buffer.active, lineNumber - 1, terminal.cols);
      if (!line) return callback(undefined);
      const links: ILink[] = [];
      for (const link of provide(line.text)) {
        const range = line.range(link.start, link.end);
        if (!range || range.start.y > lineNumber || range.end.y < lineNumber) continue;
        links.push({
          range,
          text: line.text.slice(link.start, link.end),
          activate(event) {
            if (event.button !== 0 || (!event.metaKey && !event.ctrlKey)) return;
            if (terminal.modes.mouseTrackingMode !== "none" && !event.shiftKey) return;
            event.preventDefault();
            link.open();
          },
          hover() {
            instance.hoveredLink = link;
            host.title = link.hint;
          },
          leave: () => leave(link),
          dispose: () => leave(link),
        });
      }
      callback(links.length ? links : undefined);
    },
  });
  return () => {
    registration.dispose();
    leave();
  };
}
