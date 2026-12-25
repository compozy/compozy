"use client";

import * as React from "react";

import {
  hasCodeSelection,
  lineNumber,
  readCodeSelection,
  type CodeViewerSelection,
  type CodeViewerSelectionPlace,
} from "../code-viewer-selection";

/** A selection made with the keyboard has no end event: it counts when it rests this long. */
const SETTLE_MS = 150;

export const SELECTION_ACTION_SLOT = "code-viewer-selection-action";

type ShownSelection = CodeViewerSelection & CodeViewerSelectionPlace;

/** The line under a pointer event. Rows live in a shadow root, so `target` cannot name them. */
function eventLine(event: Event): number | null {
  for (const node of event.composedPath()) {
    if (node instanceof Element && node.hasAttribute("data-line")) return lineNumber(node);
  }
  return null;
}

function isOnAction(event: Event): boolean {
  return (
    event.target instanceof Element &&
    event.target.closest(`[data-slot="${SELECTION_ACTION_SLOT}"]`) !== null
  );
}

const SELECTION_KEY = /^(?:Arrow(?:Up|Down|Left|Right)|Home|End|PageUp|PageDown)$/;

/** Shift with a movement key, or Select all. */
function selectsWithKeyboard(event: KeyboardEvent): "extend" | "all" | null {
  if (event.shiftKey && SELECTION_KEY.test(event.key)) return "extend";
  return (event.metaKey || event.ctrlKey) && event.key.toLowerCase() === "a" ? "all" : null;
}

function samePlace(left: ShownSelection | null, right: ShownSelection | null): boolean {
  if (left === null || right === null) return left === right;
  return (
    left.startLine === right.startLine &&
    left.endLine === right.endLine &&
    left.left === right.left &&
    left.top === right.top
  );
}

/**
 * Follows the text selection in the viewer: the lines and the action's place once the selection
 * ends, null while it changes. Escape, `dismiss` and a new press hide it, and it stays hidden until
 * the selection changes. `contentKey` ends it when the file or its text is another one.
 */
export function useCodeViewerSelection(enabled: boolean, contentKey: string) {
  const [source, sourceRef] = React.useState<HTMLElement | null>(null);
  const [shown, setShown] = React.useState<{ key: string; selection: ShownSelection | null }>({
    key: contentKey,
    selection: null,
  });
  const dismissedRef = React.useRef(false);

  React.useEffect(() => {
    if (!source || !enabled) return;
    const doc = source.ownerDocument;
    let selecting = false;
    let anchorLine: number | null = null;
    let settling: ReturnType<typeof setTimeout> | undefined;
    let frame: number | null = null;

    const update = () => {
      const selection =
        selecting || dismissedRef.current ? null : readCodeSelection(source, anchorLine);
      setShown(current =>
        current.key === contentKey && samePlace(current.selection, selection)
          ? current
          : { key: contentKey, selection }
      );
    };
    const settle = (delay: number) => {
      clearTimeout(settling);
      settling = setTimeout(update, delay);
    };
    /** Scrolling moves the lines, not the selection: the action follows on the next frame. */
    const follow = () => {
      if (frame !== null) return;
      frame = requestAnimationFrame(() => {
        frame = null;
        update();
      });
    };
    const onPointerDown = (event: PointerEvent) => {
      if (event.button !== 0 || isOnAction(event)) return;
      selecting = true;
      dismissedRef.current = false;
      // Shift extends the selection from the line where it started.
      if (!event.shiftKey) anchorLine = eventLine(event);
      update();
    };
    const onPointerEnd = () => {
      if (!selecting) return;
      selecting = false;
      // The browser settles the selection after the event that ends it.
      settle(0);
    };
    /** A new selection from the keyboard does not start at the line of an earlier click. */
    const onSelectionKey = (event: KeyboardEvent) => {
      const kind = selectsWithKeyboard(event);
      if (kind === "all" || (kind === "extend" && !hasCodeSelection(source))) anchorLine = null;
    };
    const onSelectionChange = () => {
      if (selecting) return;
      dismissedRef.current = false;
      settle(SETTLE_MS);
    };
    const observer = new ResizeObserver(follow);
    observer.observe(source);
    source.addEventListener("pointerdown", onPointerDown);
    source.addEventListener("scroll", follow, true);
    doc.addEventListener("pointerup", onPointerEnd, true);
    doc.addEventListener("pointercancel", onPointerEnd, true);
    doc.addEventListener("keydown", onSelectionKey, true);
    doc.addEventListener("selectionchange", onSelectionChange);
    return () => {
      clearTimeout(settling);
      if (frame !== null) cancelAnimationFrame(frame);
      observer.disconnect();
      source.removeEventListener("pointerdown", onPointerDown);
      source.removeEventListener("scroll", follow, true);
      doc.removeEventListener("pointerup", onPointerEnd, true);
      doc.removeEventListener("pointercancel", onPointerEnd, true);
      doc.removeEventListener("keydown", onSelectionKey, true);
      doc.removeEventListener("selectionchange", onSelectionChange);
    };
  }, [source, enabled, contentKey]);

  const dismiss = React.useCallback(() => {
    dismissedRef.current = true;
    setShown(current => ({ ...current, selection: null }));
  }, []);
  const selection = enabled && shown.key === contentKey ? shown.selection : null;

  // Focus stays on the viewer's host after a selection, so Escape never passes through the code.
  // Capture: this Escape hides the action and does nothing else, such as closing Find.
  // Layout effect: the listener is ready when the action appears, so no Escape gets past it.
  const visible = selection !== null;
  React.useLayoutEffect(() => {
    if (!source || !visible) return;
    const doc = source.ownerDocument;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key !== "Escape" || !(event.target instanceof Node)) return;
      if (!event.target.contains(source) && !source.contains(event.target)) return;
      event.preventDefault();
      event.stopPropagation();
      dismiss();
    };
    doc.addEventListener("keydown", onKeyDown, true);
    return () => doc.removeEventListener("keydown", onKeyDown, true);
  }, [source, visible, dismiss]);

  return { sourceRef, selection, dismiss };
}
