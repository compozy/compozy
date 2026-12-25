"use client";

import { useEffect, useState, type RefObject } from "react";

/** True from the moment the element comes within `margin` of the viewport. It never goes back. */
export function useNearViewport(ref: RefObject<Element | null>, margin = "800px 0px"): boolean {
  const [near, setNear] = useState(false);
  useEffect(() => {
    const element = ref.current;
    if (!element || near) return;
    const observer = new IntersectionObserver(
      entries => {
        if (entries.some(entry => entry.isIntersecting)) setNear(true);
      },
      { rootMargin: margin }
    );
    observer.observe(element);
    return () => observer.disconnect();
  }, [ref, near, margin]);
  return near;
}
