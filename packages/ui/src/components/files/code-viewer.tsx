"use client";
import * as m from "@compozy/i18n/messages/ui_content";
import { useLocale } from "@compozy/i18n/react";
import type { Locale } from "@compozy/i18n";

import { CodeView } from "@pierre/diffs/react";
import type * as React from "react";

import { InfoIcon } from "../../icons";
import { cn } from "../../lib/utils";
import { CodeViewerPlainText } from "./code-viewer-plain";
import type { CodeViewerSelection, CodeViewerSelectionPlace } from "./code-viewer-selection";
import { useCodeViewer } from "./hooks/use-code-viewer";
import type { CodeViewerMatch } from "./hooks/use-code-viewer-find";
import { SELECTION_ACTION_SLOT, useCodeViewerSelection } from "./hooks/use-code-viewer-selection";
import { SCROLLER_FOCUS_RING } from "./hooks/use-scroller-focus";

export type { CodeViewerSelection } from "./code-viewer-selection";
export type { CodeViewerMatch } from "./hooks/use-code-viewer-find";

export interface CodeViewerProps extends Omit<React.ComponentProps<"div">, "children"> {
  /** Root-relative path; names the file for language inference. */
  path: string;
  text: string;
  /** Shiki language override; inferred from `path` when omitted. */
  language?: string;
  /** 1-based line to scroll into view and highlight. */
  targetLine?: number | null;
  /** Changes to scroll to the same target again, such as a repeated Go to line. */
  targetKey?: string | number;
  /** Changes when the content changes, so the highlight cache stays correct. */
  cacheKey?: string;
  /** Header row above the code (path, size, actions). */
  header?: React.ReactNode;
  /** Inline notice between header and code, such as a truncation note. */
  notice?: React.ReactNode;
  /** Copy for a target past the end of the file. */
  pastEndNotice?: (requestedLine: number, lastLine: number) => React.ReactNode;
  /** Wraps long lines to the viewer's width instead of scrolling them sideways. */
  wrap?: boolean;
  /** Find matches to paint over the text; the caller computes them from `text`. */
  findMatches?: readonly CodeViewerMatch[];
  /** Index into `findMatches` of the current match; it scrolls into view with stronger emphasis. */
  activeFindMatch?: number | null;
  /**
   * One small action near a text selection, once the selection ends. It never covers the selected
   * lines, and Escape hides it. Call `dismiss` when the action is done.
   */
  selectionAction?: (selection: CodeViewerSelection, dismiss: () => void) => React.ReactNode;
}

function defaultPastEndNotice(
  requestedLine: number,
  lastLine: number,
  locale: Locale
): React.ReactNode {
  return m.ui_content_line_is_past_the_end_of_this_file(
    {
      requestedLine: requestedLine.toLocaleString(locale),
      lastLine: lastLine.toLocaleString(locale),
    },
    { locale }
  );
}

/**
 * Read-only, virtualized, highlighted single-file view with line numbers and a
 * highlighted target line. Domain states (loading, binary, sensitive, …) are
 * composed around it by the caller.
 */
function CodeViewer({
  path,
  text,
  language,
  targetLine,
  targetKey,
  cacheKey,
  header,
  notice,
  pastEndNotice,
  wrap = false,
  findMatches,
  activeFindMatch,
  selectionAction,
  className,
  ...props
}: CodeViewerProps) {
  const locale = useLocale();
  const viewer = useCodeViewer({
    activeFindMatch,
    cacheKey,
    findMatches,
    language,
    path,
    targetKey,
    targetLine,
    text,
    wrap,
  });
  const { handleRef, items, lineCount, options, painted, selectedLines, target } = viewer;
  const { sourceRef, selection, dismiss } = useCodeViewerSelection(
    selectionAction !== undefined,
    `${path}\u0000${viewer.version}`
  );
  const action =
    selection && selectionAction
      ? selectionAction({ startLine: selection.startLine, endLine: selection.endLine }, dismiss)
      : null;

  return (
    <div
      data-slot="code-viewer"
      data-line-count={lineCount}
      data-wrap={wrap || undefined}
      data-highlighted-line={target?.line}
      data-find-matches={findMatches ? findMatches.length : undefined}
      data-find-active-line={viewer.activeFindLine ?? undefined}
      className={cn("flex h-full min-h-0 flex-col bg-canvas", className)}
      {...props}
    >
      {header}
      {target?.pastEnd ? (
        <p
          role="status"
          data-slot="code-viewer-past-end"
          className="flex items-center gap-2 border-b border-line-soft px-3 py-1.5 text-xs text-muted-foreground"
        >
          <InfoIcon aria-hidden className="size-3.5 shrink-0" />
          {pastEndNotice
            ? pastEndNotice(target.requested, target.line)
            : defaultPastEndNotice(target.requested, target.line, locale)}
        </p>
      ) : null}
      {notice}
      <div
        ref={sourceRef}
        dir="ltr"
        data-slot="code-viewer-source"
        className={cn("relative flex min-h-0 flex-1 flex-col", SCROLLER_FOCUS_RING)}
      >
        <CodeView
          ref={handleRef}
          items={items}
          options={options}
          selectedLines={selectedLines}
          containerRef={viewer.containerRef}
          onScroll={viewer.onScroll}
          className="min-h-0 flex-1 overflow-auto outline-none"
        />
        {painted ? null : (
          <CodeViewerPlainText
            text={text}
            lineCount={lineCount}
            targetLine={target?.line ?? null}
            wrap={wrap}
          />
        )}
        {selection && action ? (
          <CodeViewerSelectionAction left={selection.left} top={selection.top}>
            {action}
          </CodeViewerSelectionAction>
        ) : null}
      </div>
    </div>
  );
}

/**
 * The action's row. The spacer gives way first, so the action stays inside a narrow viewer. A
 * selection that fills the view leaves no free row: the action then takes its own row under the code.
 */
function CodeViewerSelectionAction({
  left,
  top,
  children,
}: CodeViewerSelectionPlace & { children: React.ReactNode }) {
  const docked = top === null;
  return (
    <div
      data-slot={SELECTION_ACTION_SLOT}
      data-docked={docked || undefined}
      className={cn(
        "flex",
        docked
          ? "shrink-0 border-t border-line-soft px-3 py-1"
          : "pointer-events-none absolute inset-x-2 z-10"
      )}
      style={docked ? undefined : { top }}
    >
      {docked ? null : <span aria-hidden className="shrink" style={{ width: left }} />}
      <div
        className={cn(
          "pointer-events-auto shrink-0",
          !docked && "rounded-full border border-line bg-popover p-0.5 shadow-pop"
        )}
      >
        {children}
      </div>
    </div>
  );
}

export { CodeViewer };
