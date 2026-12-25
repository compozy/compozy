import type { KeyboardEvent } from "react";
import { useRef, useState } from "react";

import { isImeKey } from "@compozy/ui";

import { findStepOf } from "@/lib/find-step";

import type { FileViewerMode, TextPreviewKind } from "../lib/file-preview";
import type { ViewerFindSeed } from "../lib/file-viewer-target";
import {
  composesText,
  isFindChord,
  isGoToLineChord,
  isPreviewChord,
  isWrapChord,
} from "../lib/files-shortcuts";
import type { LineTarget } from "../lib/line-target";
import { useFileViewerMode } from "./use-file-viewer-mode";
import { useViewerFind } from "./use-viewer-find";
import { useViewerWrap } from "./use-viewer-wrap";

/**
 * The open text file's view state: its mode (remembered per preview kind; a file opened at a line
 * or a Find seed starts in Source so the target stays visible), Find and Go to line over the
 * source, word wrap, and the viewer-scoped chords.
 */
export function useFileTextView({
  text,
  previewKind,
  line,
  column,
  findSeed,
}: {
  text: string;
  previewKind: TextPreviewKind | null;
  line?: number;
  column?: number;
  findSeed?: ViewerFindSeed;
}) {
  const [rememberedMode, rememberMode] = useFileViewerMode(previewKind);
  const [override, setOverride] = useState<FileViewerMode | null>(
    previewKind && (line !== undefined || findSeed !== undefined) ? "source" : null
  );
  const mode: FileViewerMode = previewKind ? (override ?? rememberedMode) : "source";
  const [wrap, setWrap] = useViewerWrap();
  const find = useViewerFind(text, findSeed, line);
  // Go to line replaces the line the file was opened at; `key` makes a repeated jump a new one.
  const [jump, setJump] = useState<{ target: LineTarget; key: number } | null>(null);
  // Bumps on every open, so the bar takes focus again; `null` while the bar is closed.
  const [lineBar, setLineBar] = useState<number | null>(null);
  const viewerRef = useRef<HTMLDivElement | null>(null);
  const chooseMode = (next: FileViewerMode) => {
    setOverride(null);
    rememberMode(next);
  };
  const focusViewer = () => viewerRef.current?.focus({ preventScroll: true });
  const closeFind = () => {
    find.close();
    focusViewer();
  };
  const openLineBar = () => {
    // A line exists only in the source; the jump does not change the remembered mode.
    if (mode === "preview") setOverride("source");
    find.close();
    setLineBar(token => (token ?? 0) + 1);
  };
  const closeLineBar = () => {
    setLineBar(null);
    focusViewer();
  };
  const goToLine = (target: LineTarget) => {
    setJump(current => ({ target, key: (current?.key ?? 0) + 1 }));
    closeLineBar();
  };
  // Viewer-scoped: these chords only take over while focus is inside the viewer, so the
  // browser's find runs everywhere else (US-015.EC-3).
  const onKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    if (isImeKey(event) || composesText(event)) return;
    // Ctrl+G is Go to line on every platform, so only ⌘G steps the matches here.
    const step = find.open && !event.ctrlKey ? findStepOf(event) : null;
    if (isFindChord(event)) {
      event.preventDefault();
      // Find searches the source, so a rendered-only view shows it first.
      if (mode === "preview") chooseMode("source");
      setLineBar(null);
      find.show();
    } else if (step !== null) {
      event.preventDefault();
      if (step < 0) find.previous();
      else find.next();
    } else if (isGoToLineChord(event)) {
      event.preventDefault();
      openLineBar();
    } else if (mode !== "preview" && isWrapChord(event)) {
      event.preventDefault();
      setWrap(!wrap);
    } else if (previewKind && isPreviewChord(event)) {
      event.preventDefault();
      chooseMode(mode === "preview" ? "source" : "preview");
    } else if (event.key === "Escape" && find.open) {
      event.preventDefault();
      closeFind();
    } else if (event.key === "Escape" && lineBar !== null) {
      event.preventDefault();
      closeLineBar();
    }
  };
  return {
    mode,
    chooseMode,
    wrap,
    setWrap,
    find,
    closeFind,
    lineBar,
    openLineBar,
    closeLineBar,
    goToLine,
    /** The line on show: the last Go to line, else the one the file was opened at. */
    line: jump ? jump.target.line : line,
    column: jump ? jump.target.column : column,
    targetKey: jump?.key ?? 0,
    viewerRef,
    onKeyDown,
  };
}
