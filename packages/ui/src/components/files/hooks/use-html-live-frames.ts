import * as React from "react";

/** A page that never fires `load` (a hung request) still replaces the old one after this time. */
const LOAD_LIMIT_MS = 10_000;

/** One load of the page. A new `src` or `version` is a refresh, a new `reload` a hard reload. */
export interface HtmlLivePage {
  src: string;
  version: string | number;
  reload: number;
}

export interface HtmlLiveFrame {
  id: string;
  src: string;
  reload: number;
}

function frameOf({ src, version, reload }: HtmlLivePage): HtmlLiveFrame {
  return { id: `${reload}:${version}:${src}`, src, reload };
}

/** The frame inside `stage` that holds the keyboard, if any. */
function focusedFrame(stage: HTMLElement | null): HTMLIFrameElement | null {
  const active = document.activeElement;
  return active instanceof HTMLIFrameElement && stage?.contains(active) ? active : null;
}

/**
 * The frames to mount for `page`. A refresh adds a second, hidden frame and shows it once it
 * loads, so the old page stays on screen meanwhile; a hard reload replaces the frame at once.
 * `onRevisit` reports a further load of the frame on screen: the page navigated itself, or the
 * browser loaded it again because its element moved in the document.
 */
export function useHtmlLiveFrames(
  stageRef: React.RefObject<HTMLElement | null>,
  page: HtmlLivePage,
  onRevisit?: () => void
) {
  const wanted = frameOf(page);
  const [shown, setShown] = React.useState<HtmlLiveFrame>(wanted);
  const [loadedId, setLoadedId] = React.useState<string | null>(null);
  const refocusRef = React.useRef(false);
  if (shown.reload !== wanted.reload) setShown(wanted);
  const current = shown.reload === wanted.reload ? shown : wanted;
  const next = current.id === wanted.id ? null : wanted;

  const reveal = (frame: HtmlLiveFrame) => {
    // The old frame leaves the document with the keyboard in it, so the new one takes over.
    refocusRef.current = focusedFrame(stageRef.current) !== null;
    setShown(frame);
  };
  const revealNext = React.useEffectEvent(() => {
    if (next) reveal(next);
  });
  const nextId = next?.id ?? null;
  React.useEffect(() => {
    if (nextId === null) return;
    const timer = setTimeout(() => revealNext(), LOAD_LIMIT_MS);
    return () => clearTimeout(timer);
  }, [nextId]);
  React.useEffect(() => {
    if (!refocusRef.current) return;
    refocusRef.current = false;
    stageRef.current?.querySelector("iframe")?.focus({ preventScroll: true });
  }, [current.id, stageRef]);

  const onFrameLoad = (frame: HtmlLiveFrame) => {
    if (frame.id === loadedId) {
      onRevisit?.();
      return;
    }
    if (frame.id !== current.id) reveal(frame);
    setLoadedId(frame.id);
  };
  return {
    frames: next ? [current, next] : [current],
    shownId: current.id,
    loading: next !== null || loadedId !== current.id,
    onFrameLoad,
  };
}
