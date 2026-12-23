"use client";

import * as React from "react";

import { cn } from "../../lib/utils";

/** Lines the plain first paint shows: enough to fill a tall pane, cheap for a 1 MB file. */
const PLAIN_WINDOW = 120;
/** Lines kept above a target, so the plain paint sits near where the highlight scrolls. */
const PLAIN_LEAD = 20;

/** `count` lines of `text` from 1-based `first`, without splitting the whole file. */
function sliceLines(text: string, first: number, count: number): string[] {
  let start = 0;
  for (let line = 1; line < first; line += 1) {
    const newline = text.indexOf("\n", start);
    if (newline < 0) return [];
    start = newline + 1;
  }
  const lines: string[] = [];
  while (lines.length < count && start <= text.length) {
    const newline = text.indexOf("\n", start);
    lines.push(text.slice(start, newline < 0 ? text.length : newline));
    if (newline < 0) break;
    start = newline + 1;
  }
  return lines;
}

export interface CodeViewerPlainTextProps {
  text: string;
  lineCount: number;
  /** Clamped target line; the window starts a little above it. */
  targetLine: number | null;
  wrap: boolean;
}

/**
 * The viewer's first paint while the highlighter loads: a window of lines as plain text with
 * line numbers, the target line marked. It is replaced by the highlighted view on its first render.
 */
function CodeViewerPlainText({ text, lineCount, targetLine, wrap }: CodeViewerPlainTextProps) {
  const first =
    targetLine === null
      ? 1
      : Math.max(1, Math.min(targetLine - PLAIN_LEAD, lineCount - PLAIN_WINDOW + 1));
  const lines = React.useMemo(() => sliceLines(text, first, PLAIN_WINDOW), [text, first]);
  // Pierre's own gutter (one column per digit, then a 2 px gap), so nothing moves when it
  // replaces these lines.
  const numberWidth = `${String(lineCount).length}ch`;
  return (
    <div
      data-slot="code-viewer-plain"
      aria-busy="true"
      className="absolute inset-0 overflow-hidden bg-canvas pt-2 font-mono text-code-block leading-5 tracking-normal text-fg-2"
    >
      {lines.map((line, index) => {
        const number = first + index;
        return (
          <div
            key={number}
            data-line={number}
            data-target-line={number === targetLine || undefined}
            className={cn(
              "flex data-target-line:bg-brand-tint-strong data-target-line:shadow-[inset_2px_0_0_var(--color-brand)]",
              wrap ? "whitespace-pre-wrap" : "whitespace-pre"
            )}
          >
            <span
              className="me-0.5 box-content shrink-0 ps-[2ch] pe-[1ch] text-right text-indicator tabular-nums select-none"
              style={{ width: numberWidth }}
            >
              {number}
            </span>
            <span className={cn("min-w-0 ps-[1ch]", wrap && "wrap-break-word")}>{line}</span>
          </div>
        );
      })}
    </div>
  );
}

export { CodeViewerPlainText };
