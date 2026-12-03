import type * as React from "react";
import { useEffect, useState } from "react";

export function useDelayedHoverAnchor(delay: number | undefined) {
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
