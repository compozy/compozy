import { type RefObject, useLayoutEffect, useState } from "react";

import { isSessionWindowPhone } from "../lib/session-sidebar-width";

/**
 * Whether the element spanning the session window is narrower than phone layout. The first
 * read runs before paint, so the rail commits its controls on the first frame.
 */
export function useSessionWindowPhone(ref: RefObject<HTMLElement | null>): boolean {
  const [phone, setPhone] = useState(false);
  useLayoutEffect(() => {
    const element = ref.current;
    if (element === null) return undefined;
    const measure = () => setPhone(isSessionWindowPhone(element.getBoundingClientRect().width));
    measure();
    if (typeof ResizeObserver === "undefined") return undefined;
    const observer = new ResizeObserver(measure);
    observer.observe(element);
    return () => observer.disconnect();
  }, [ref]);
  return phone;
}
