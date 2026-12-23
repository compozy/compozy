import * as React from "react";

/** The message that the daemon's script in the page sends for a link that leaves the preview. */
const OPEN_LINK_MESSAGE = "compozy:preview-open-link";
/** A blocked navigation is reported just before its error page loads. */
const BLOCKED_LOAD_MS = 1_000;

function openLinkHref(data: unknown): string | null {
  if (typeof data !== "object" || data === null || Object.keys(data).length !== 2) return null;
  if (!("type" in data) || data.type !== OPEN_LINK_MESSAGE) return null;
  return "href" in data && typeof data.href === "string" ? data.href : null;
}

/**
 * What the page inside `stage` reports to the app. `onOpenLink` gets each link that the page on
 * screen asks to open. The returned function tells whether the load that calls it is the browser's
 * error page for a URL that the app's `frame-src` policy blocks.
 */
export function useHtmlLiveEvents(
  stageRef: React.RefObject<HTMLElement | null>,
  onOpenLink?: (href: string) => void
): () => boolean {
  const blockedAtRef = React.useRef(Number.NEGATIVE_INFINITY);
  const onMessage = React.useEffectEvent((event: MessageEvent) => {
    const shown = stageRef.current?.querySelector<HTMLIFrameElement>("iframe:not([inert])");
    if (!shown?.contentWindow || event.source !== shown.contentWindow) return;
    const href = openLinkHref(event.data);
    if (href !== null) onOpenLink?.(href);
  });
  React.useEffect(() => {
    const onWindowMessage = (event: MessageEvent) => onMessage(event);
    const onViolation = (event: SecurityPolicyViolationEvent) => {
      if (event.effectiveDirective === "frame-src") blockedAtRef.current = performance.now();
    };
    window.addEventListener("message", onWindowMessage);
    document.addEventListener("securitypolicyviolation", onViolation);
    return () => {
      window.removeEventListener("message", onWindowMessage);
      document.removeEventListener("securitypolicyviolation", onViolation);
    };
  }, []);
  return () => {
    const blocked = performance.now() - blockedAtRef.current < BLOCKED_LOAD_MS;
    blockedAtRef.current = Number.NEGATIVE_INFINITY;
    return blocked;
  };
}
