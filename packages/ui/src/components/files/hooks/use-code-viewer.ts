"use client";

import type { CodeViewHandle, CodeViewItem, FileContents } from "@pierre/diffs/react";
import * as React from "react";

import { useResolvedCodeTheme } from "../../custom/hooks/use-code-block";
import { contentVersion, countLines, resolveTargetLine } from "../code-viewer-lines";
import type { ResolvedTargetLine } from "../code-viewer-lines";
import { PIERRE_CODE_THEMES } from "../pierre-theme";
import { useCodeViewerFind, type CodeViewerMatch } from "./use-code-viewer-find";
import { useScrollerFocus } from "./use-scroller-focus";

export interface UseCodeViewerOptions {
  cacheKey?: string;
  findMatches?: readonly CodeViewerMatch[];
  activeFindMatch?: number | null;
  language?: string;
  path: string;
  targetLine?: number | null;
  targetKey?: string | number;
  text: string;
  wrap: boolean;
}

const NO_MATCHES: readonly CodeViewerMatch[] = [];

/**
 * Air above the first line and below the last one. Pierre adds its own 8 px above the code, so
 * the first line starts close to the header, as the first row of a file tree does;
 * `CodeViewerPlainText` starts at the same place.
 */
const CODE_LAYOUT = { paddingTop: 0, paddingBottom: 48, gap: 8 };

/** What Pierre leaves to its host: the mark of the target line and the colour of a selection. */
const VIEWER_CSS = [
  "[data-column-number][data-selected-line] { box-shadow: inset 2px 0 0 var(--color-brand); color: var(--color-brand-strong); }",
  // The page's 10 % tint is lost on the dark canvas, and selected lines are what Add to chat takes.
  "::selection { background-color: color-mix(in srgb, var(--color-brand) 30%, transparent); }",
].join("\n");

export function useCodeViewer({
  cacheKey,
  findMatches = NO_MATCHES,
  activeFindMatch = null,
  language,
  path,
  targetLine,
  targetKey,
  text,
  wrap,
}: UseCodeViewerOptions) {
  const handleRef = React.useRef<CodeViewHandle<undefined, undefined>>(null);
  const themeType = useResolvedCodeTheme("auto");

  // Pierre's VirtualizedFile asserts the rendered file is the exact object it
  // laid out (`VirtualizedFile.render` identity check, unchanged in 1.6.4), so
  // the file object only changes when its content does.
  const file = React.useMemo<FileContents>(
    () => ({
      name: path,
      contents: text,
      ...(language ? { lang: language } : {}),
      ...(cacheKey ? { cacheKey } : {}),
    }),
    [path, text, language, cacheKey]
  );
  const version = React.useMemo(() => contentVersion(text), [text]);
  const items = React.useMemo<CodeViewItem<undefined>[]>(
    () => [{ id: path, type: "file", file, version }],
    [path, file, version]
  );

  const lineCount = React.useMemo(() => countLines(text), [text]);
  const target: ResolvedTargetLine | null = resolveTargetLine(targetLine, lineCount);
  const targetLineNumber = target?.line ?? null;
  const selectedLines = React.useMemo(
    () =>
      targetLineNumber === null
        ? null
        : { id: path, range: { start: targetLineNumber, end: targetLineNumber } },
    [path, targetLineNumber]
  );

  // A content refresh is not a jump: only a new target (or `targetKey`) moves the scroll.
  React.useEffect(() => {
    if (targetLineNumber === null) return;
    handleRef.current?.scrollTo({
      type: "line",
      id: path,
      lineNumber: targetLineNumber,
      align: "center",
    });
  }, [path, targetLineNumber, targetKey]);

  const find = useCodeViewerFind(findMatches, activeFindMatch, wrap, targetKey);
  useScrollerFocus(find.containerRef, path);
  const activeFind = activeFindMatch === null ? undefined : findMatches[activeFindMatch];
  // A location past the end has no line to show; the past-end notice covers it.
  const activeFindLine = activeFind && activeFind.line <= lineCount ? activeFind.line : null;
  // The current match scrolls into view even when its line was never rendered (US-015.AC-1).
  React.useEffect(() => {
    if (activeFindLine === null) return;
    handleRef.current?.scrollTo({
      type: "line",
      id: path,
      lineNumber: activeFindLine,
      align: "center",
    });
  }, [path, activeFindLine, activeFindMatch, targetKey]);

  const { scheduleSync, unsafeCSS } = find;
  // Pierre paints nothing until its highlighter (or worker pool) is ready; until its first
  // render the viewer shows the lines as plain text, so it is never blank.
  const [painted, setPainted] = React.useState(false);
  const onPostRender = React.useCallback(
    (_node: HTMLElement, _instance: unknown, phase: "mount" | "update" | "unmount") => {
      if (phase !== "unmount") setPainted(true);
      scheduleSync();
    },
    [scheduleSync]
  );
  const options = React.useMemo(
    () => ({
      theme: PIERRE_CODE_THEMES,
      themeType,
      disableFileHeader: true,
      layout: CODE_LAYOUT,
      overflow: wrap ? ("wrap" as const) : ("scroll" as const),
      onPostRender,
      unsafeCSS: `${VIEWER_CSS}\n${unsafeCSS}`,
    }),
    [themeType, wrap, onPostRender, unsafeCSS]
  );

  return {
    activeFindLine,
    containerRef: find.containerRef,
    handleRef,
    items,
    lineCount,
    onScroll: scheduleSync,
    options,
    painted,
    selectedLines,
    target,
    version,
  };
}
