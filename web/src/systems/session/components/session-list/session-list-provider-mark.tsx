import { useState } from "react";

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
export function SessionListProviderMark({
  sessionId,
  runtime,
  keyboardFocus = null,
  onClick,
}: SessionListProviderMarkProps) {
  const [hoverAnchor, setHoverAnchor] = useState<HTMLElement | null>(null);
  const [dismissedFocus, setDismissedFocus] = useState<number | null>(null);
  if (runtime === null) return null;
  const open = hoverAnchor !== null || (keyboardFocus !== null && keyboardFocus !== dismissedFocus);
  const openHover = (event: React.MouseEvent<HTMLElement>) => setHoverAnchor(event.currentTarget);
  const closeHover = () => setHoverAnchor(null);
  const handleOpenChange = (next: boolean) => {
    if (!next) {
      setHoverAnchor(null);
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
        registry={providerKindIconRegistry}
        size="xs"
        tone="muted"
      />
      {open ? (
        <Tooltip onOpenChange={handleOpenChange} open>
          <TooltipContent anchor={hoverAnchor ?? undefined}>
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
