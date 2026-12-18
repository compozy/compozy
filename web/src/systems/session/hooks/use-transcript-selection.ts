import { type RefObject, useEffect, useState } from "react";

/** A non-empty text selection inside a main transcript, and where it sits on screen. */
export interface TranscriptSelection {
  text: string;
  /** The selection's last line box, in viewport coordinates. */
  rect: { top: number; left: number; bottom: number };
}

const TRANSCRIPT = "[data-session-transcript]";
const SIDE_PANE = "[data-side-chat-pane]";

function elementOf(node: Node | null): Element | null {
  if (!node) return null;
  return node instanceof Element ? node : node.parentElement;
}

/** The selection, when it lies wholly in one main transcript inside `host` (never a side chat). */
function readSelection(host: HTMLElement | null): TranscriptSelection | null {
  const selection = host?.ownerDocument.getSelection();
  if (!host || !selection || selection.isCollapsed || selection.rangeCount === 0) return null;
  const text = selection.toString().trim();
  if (text === "") return null;
  const anchor = elementOf(selection.anchorNode);
  const focus = elementOf(selection.focusNode);
  const transcript = anchor?.closest(TRANSCRIPT);
  if (!transcript || !host.contains(transcript) || focus?.closest(TRANSCRIPT) !== transcript) {
    return null;
  }
  if (anchor?.closest(SIDE_PANE) || anchor?.closest("[contenteditable='true'], input, textarea")) {
    return null;
  }
  const rects = selection.getRangeAt(0).getClientRects();
  const last = rects.item(rects.length - 1);
  if (!last) return null;
  const first = rects.item(0) ?? last;
  return { text, rect: { top: first.top, left: first.left, bottom: last.bottom } };
}

/**
 * Follows the document selection while `enabled` (S6 "Ask in side chat"): it reports a selection
 * only inside a main transcript within `hostRef`, never inside the side chat panel or an input.
 * A scroll or a window resize rereads where it sits.
 */
export function useTranscriptSelection(
  hostRef: RefObject<HTMLElement | null>,
  enabled: boolean
): TranscriptSelection | null {
  const [selection, setSelection] = useState<TranscriptSelection | null>(null);
  useEffect(() => {
    if (!enabled) return;
    const document = hostRef.current?.ownerDocument;
    if (!document) return;
    const update = () => setSelection(readSelection(hostRef.current));
    const view = document.defaultView ?? window;
    document.addEventListener("selectionchange", update);
    view.addEventListener("scroll", update, true);
    // A resize moves the selection and the viewport edge: the toolbar re-measures from both.
    view.addEventListener("resize", update);
    return () => {
      document.removeEventListener("selectionchange", update);
      view.removeEventListener("scroll", update, true);
      view.removeEventListener("resize", update);
      setSelection(null);
    };
  }, [enabled, hostRef]);
  return enabled ? selection : null;
}
