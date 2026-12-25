import { useLayoutEffect, useRef, useState } from "react";

import { useDisclosureChoice } from "@/systems/session/hooks/use-disclosure-choice";

// A long message clamps with a bottom mask at 176px: text is never truncated,
// the mask lifts on "Show more". Slack beyond the cap avoids flapping on rounding.
export const MESSAGE_CLAMP_MAX_PX = 44 * 4;
const MESSAGE_CLAMP_SLACK_PX = 8;

/** The mask a clamped body wears: `max-h-44` with a 28px bottom fade. */
export const MESSAGE_CLAMPED_CLASS =
  "max-h-44 overflow-hidden [mask-image:linear-gradient(to_bottom,#000_calc(100%-28px),transparent)]";

/** The compact clamp of dense panel feeds: 64px with a 22px bottom fade. */
export const MESSAGE_CLAMP_COMPACT_PX = 64;
export const MESSAGE_CLAMPED_COMPACT_CLASS =
  "max-h-16 overflow-hidden [mask-image:linear-gradient(to_bottom,#000_calc(100%-22px),transparent)]";

export interface MessageClamp {
  contentRef: React.RefObject<HTMLDivElement | null>;
  /** The body is taller than the cap: the toggle exists. */
  clampable: boolean;
  /** The mask is on now. */
  clamped: boolean;
  expanded: boolean;
  toggle: () => void;
}

/**
 * The clamp shared by the operator bubble and the session message cards (S1,
 * S2): measures the body and keeps measuring as it reflows. A panel feed
 * passes `MESSAGE_CLAMP_COMPACT_PX` with `MESSAGE_CLAMPED_COMPACT_CLASS`.
 */
export function useMessageClamp(maxPx: number = MESSAGE_CLAMP_MAX_PX): MessageClamp {
  const contentRef = useRef<HTMLDivElement | null>(null);
  const [clampable, setClampable] = useState(false);
  const [choice, choose] = useDisclosureChoice("message");
  const expanded = choice === true;

  useLayoutEffect(() => {
    const node = contentRef.current;
    if (!node) return;
    const measure = () => {
      setClampable(node.scrollHeight > maxPx + MESSAGE_CLAMP_SLACK_PX);
    };
    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(node);
    return () => observer.disconnect();
  }, [maxPx]);

  return {
    contentRef,
    clampable,
    clamped: clampable && !expanded,
    expanded,
    toggle: () => choose(!expanded),
  };
}
