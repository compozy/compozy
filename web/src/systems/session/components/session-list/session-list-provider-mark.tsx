import { useEffect, useState } from "react";

import { KindIcon, Tooltip, TooltipContent, providerKindIconRegistry } from "@compozy/ui";

import type { SessionRuntimeLabel } from "../../hooks/use-session-runtime-label";

export interface SessionListProviderMarkProps {
  sessionId: string;
  /** The row's resolved current, recorded, selected, or default runtime, and any pending switch. */
  runtime: SessionRuntimeLabel | null;
  /**
   * Set while the row holds keyboard focus, fresh for every focus, so the
   * tooltip a keyboard user dismissed with Escape stays closed only for that focus.
   */
  keyboardFocus?: number | null;
  /**
   * The glyph sits above the row's stretched target so mouse hover reaches its
   * tooltip; a click on it activates the row as the target would.
   */
  onClick?: (event: React.MouseEvent<HTMLElement>) => void;
  /** Hover delay before the tooltip opens, in ms; keyboard focus still opens it at once. */
  delay?: number;
}

/**
 * The row resolves current and recorded identity before next-prompt defaults.
 *
 * The glyph is decorative and never a tab stop: the row's accessible name
 * carries `Provider · Model` as text, and the tooltip opens on the glyph's hover
 * or on the row's keyboard focus. Brand inks stay on, as in the runtime selector,
 * so providers tell apart at a glance; the needs-you state never relies on hue
 * alone (its word and haloed mark carry it).
 */
function useDelayedHoverAnchor(delay: number | undefined) {
  const [hoverAnchor, setHoverAnchor] = useState<HTMLElement | null>(null);
  const [pendingAnchor, setPendingAnchor] = useState<HTMLElement | null>(null);
  const hoverDelay = delay && delay > 0 ? delay : 0;

  useEffect(() => {
    if (pendingAnchor === null) return undefined;
    const timer = setTimeout(() => {
      setHoverAnchor(pendingAnchor);
      setPendingAnchor(null);
    }, hoverDelay);
    return () => clearTimeout(timer);
  }, [hoverDelay, pendingAnchor]);

  const openHover = (event: React.MouseEvent<HTMLElement>) => {
    const target = event.currentTarget;
    if (hoverAnchor === target) return;
    if (hoverDelay === 0) {
      setHoverAnchor(target);
      return;
    }
    setPendingAnchor(target);
  };

  const closeHover = () => {
    setPendingAnchor(null);
    setHoverAnchor(null);
  };

  return { hoverAnchor, openHover, closeHover };
}

export function SessionListProviderMark({
  sessionId,
  runtime,
  keyboardFocus = null,
  onClick,
  delay,
}: SessionListProviderMarkProps) {
  const { hoverAnchor, openHover, closeHover } = useDelayedHoverAnchor(delay);
  const [focusAnchor, setFocusAnchor] = useState<HTMLSpanElement | null>(null);
  const [dismissedFocus, setDismissedFocus] = useState<number | null>(null);

  if (runtime === null) return null;
  const keyboardOpen = keyboardFocus !== null && keyboardFocus !== dismissedFocus;
  const tooltipAnchor = hoverAnchor ?? (keyboardOpen ? focusAnchor : null);
  const handleOpenChange = (next: boolean) => {
    if (!next) {
      closeHover();
      if (keyboardFocus !== null) setDismissedFocus(keyboardFocus);
    }
  };
  return (
    <>
      <KindIcon
        aria-hidden="true"
        className="relative z-10 shrink-0"
        data-testid={`session-provider-mark-${sessionId}`}
        kind={runtime.provider}
        onClick={onClick}
        onMouseEnter={openHover}
        onMouseLeave={closeHover}
        onPointerEnter={openHover}
        onPointerLeave={closeHover}
        ref={keyboardOpen ? setFocusAnchor : undefined}
        registry={providerKindIconRegistry}
        size="xs"
        tone="muted"
      />
      {tooltipAnchor !== null ? (
        <Tooltip onOpenChange={handleOpenChange} open>
          <TooltipContent anchor={tooltipAnchor}>
            {runtime.label}
            {runtime.next ? (
              <span className="block">Next message: {runtime.next.label}</span>
            ) : null}
          </TooltipContent>
        </Tooltip>
      ) : null}
    </>
  );
}
