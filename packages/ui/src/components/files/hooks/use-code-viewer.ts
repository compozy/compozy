"use client";

import type { LineExpansion } from "@pierre/diffs";
import type { CodeViewHandle, CodeViewItem, FileContents } from "@pierre/diffs/react";
import * as React from "react";

import { useResolvedCodeTheme } from "../../custom/hooks/use-code-block";
import { CODE_LINE_CUT_LENGTH } from "../code-highlight-pool-store";
import { contentVersion, countLines, resolveTargetLine } from "../code-viewer-lines";
import type { ResolvedTargetLine } from "../code-viewer-lines";
import { PIERRE_CODE_THEMES } from "../pierre-theme";
import { useCodeViewerFind, type CodeViewerMatch } from "./use-code-viewer-find";
import { useScrollerFocus } from "./use-scroller-focus";
import { usePierreLocale } from "./use-pierre-locale";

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

/** A rendered Pierre file: it can show a cut line in full. */
interface LineOpener {
  expandLine(target: LineExpansion): void;
}

function isLineOpener(instance: unknown): instance is LineOpener {
  return typeof (instance as Partial<LineOpener> | null)?.expandLine === "function";
}

/**
 * The viewer owns Find in file, so Pierre's own Cmd/Ctrl+F panel stays off. Its root takes the
 * shortcut in the capture phase and stops it, so the viewer's handler would never see it.
 */
const SEARCH_OPTIONS = { disableShortcuts: true };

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
  usePierreLocale();
  const themeType = useResolvedCodeTheme("auto");

  // Pierre's VirtualizedFile compares the rendered file with the one it laid
  // out (`VirtualizedFile.render`) and lays out again when they differ, so the
  // file object only changes when its content does.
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

  // Pierre shows a line longer than the cut length only up to the cut, with a "Show full line"
  // button. The current match must be in the DOM to paint and scroll into view, so a match past
  // the cut opens its line. `expandedRef` keeps each viewer instance from opening a line twice.
  const cutLine =
    activeFind && activeFindLine !== null && activeFind.end >= CODE_LINE_CUT_LENGTH
      ? activeFindLine
      : null;
  const cutLineRef = React.useRef<number | null>(null);
  const expandedRef = React.useRef(new WeakMap<LineOpener, Set<number>>());
  const expandCutLine = React.useCallback((instance: LineOpener) => {
    const line = cutLineRef.current;
    if (line === null) return;
    const expanded = expandedRef.current.get(instance) ?? new Set<number>();
    if (expanded.has(line)) return;
    expanded.add(line);
    expandedRef.current.set(instance, expanded);
    // Opening a line renders again, so it waits until Pierre's current render ends.
    queueMicrotask(() => instance.expandLine({ additionLineNumber: line }));
  }, []);
  React.useEffect(() => {
    cutLineRef.current = cutLine;
    for (const rendered of handleRef.current?.getInstance()?.getRenderedItems() ?? []) {
      if (rendered.type === "file") expandCutLine(rendered.instance);
    }
  }, [cutLine, expandCutLine]);

  const { scheduleSync, unsafeCSS } = find;
  // Pierre paints nothing until its highlighter (or worker pool) is ready; until its first
  // render the viewer shows the lines as plain text, so it is never blank.
  const [painted, setPainted] = React.useState(false);
  const onPostRender = React.useCallback(
    (_node: HTMLElement, instance: unknown, phase: "mount" | "update" | "unmount") => {
      if (phase !== "unmount") {
        setPainted(true);
        if (isLineOpener(instance)) expandCutLine(instance);
      }
      scheduleSync();
    },
    [expandCutLine, scheduleSync]
  );
  const options = React.useMemo(
    () => ({
      theme: PIERRE_CODE_THEMES,
      themeType,
      disableFileHeader: true,
      layout: CODE_LAYOUT,
      overflow: wrap ? ("wrap" as const) : ("scroll" as const),
      tokenizeMaxLineLength: CODE_LINE_CUT_LENGTH,
      searchOptions: SEARCH_OPTIONS,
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
