/**
 * Panel-tuned body clamp hook for `FeedItemRow`: clamps long markdown entries at 64 px
 * with a soft bottom fade mask and lifts on "Show more" so dense panel feeds keep long
 * reports and their toggle visible in the first viewport.
 */
import { useLayoutEffect, useRef, useState, type RefObject } from "react";

const CATALOG_CLAMP_MAX_PX = 64;
const CATALOG_CLAMP_SLACK_PX = 6;

export const CATALOG_CLAMPED_CLASS =
  "max-h-16 overflow-hidden [mask-image:linear-gradient(to_bottom,#000_calc(100%-22px),transparent)]";

export interface CatalogClamp {
  contentRef: RefObject<HTMLDivElement | null>;
  clampable: boolean;
  clamped: boolean;
  expanded: boolean;
  toggle: () => void;
}

export function useCatalogClamp(): CatalogClamp {
  const contentRef = useRef<HTMLDivElement | null>(null);
  const [clampable, setClampable] = useState(false);
  const [expanded, setExpanded] = useState(false);

  useLayoutEffect(() => {
    const node = contentRef.current;
    if (!node) return;
    const measure = () => {
      setClampable(node.scrollHeight > CATALOG_CLAMP_MAX_PX + CATALOG_CLAMP_SLACK_PX);
    };
    measure();
    if (typeof ResizeObserver === "undefined") return;
    const observer = new ResizeObserver(measure);
    observer.observe(node);
    return () => observer.disconnect();
  }, []);

  return {
    contentRef,
    clampable,
    clamped: clampable && !expanded,
    expanded,
    toggle: () => setExpanded(value => !value),
  };
}
