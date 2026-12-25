import { useEffect, useState } from "react";

type AnchorRect = Pick<
  DOMRect,
  "x" | "y" | "width" | "height" | "top" | "right" | "bottom" | "left"
>;

/** A Floating UI virtual element. Base UI popovers accept it as `anchor`. */
export interface LivePopoverAnchor {
  getBoundingClientRect: () => AnchorRect;
  contextElement?: Element;
}

const EMPTY_RECT: AnchorRect = {
  x: 0,
  y: 0,
  width: 0,
  height: 0,
  top: 0,
  right: 0,
  bottom: 0,
  left: 0,
};

function connected(element: HTMLElement | null | undefined): HTMLElement | null {
  return element?.isConnected ? element : null;
}

function createLiveAnchor(element: HTMLElement | null, lastRect: AnchorRect): LivePopoverAnchor {
  let rect = lastRect;
  return {
    contextElement: element ?? undefined,
    getBoundingClientRect() {
      if (element?.isConnected) rect = element.getBoundingClientRect();
      return rect;
    },
  };
}

/**
 * Keeps a popover next to an anchor that React can remount while the popover is open.
 *
 * Base UI resolves a function anchor one time. A row that moves to another list section remounts,
 * so the old element leaves the DOM, its rect becomes zero, and the popover jumps to the top-left
 * corner (#2337). This hook resolves the anchor again after each DOM change. While no anchor is
 * connected, the popover keeps the last known position.
 */
export function useLivePopoverAnchor(
  primary: (() => HTMLElement | null) | undefined,
  fallback?: (() => HTMLElement | null) | undefined
): LivePopoverAnchor {
  const [anchor, setAnchor] = useState(() => {
    const element = connected(primary?.()) ?? connected(fallback?.());
    return createLiveAnchor(element, element?.getBoundingClientRect() ?? EMPTY_RECT);
  });

  useEffect(() => {
    if (!primary && !fallback) return undefined;
    const observer = new MutationObserver(() => {
      setAnchor(current => {
        if (current.contextElement?.isConnected) return current;
        const next = connected(primary?.()) ?? connected(fallback?.());
        return next ? createLiveAnchor(next, current.getBoundingClientRect()) : current;
      });
    });
    observer.observe(document.body, { childList: true, subtree: true });
    return () => observer.disconnect();
  }, [primary, fallback]);

  return anchor;
}
