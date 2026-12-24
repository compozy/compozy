import { useEffect, useState, type RefObject } from "react";

import { useDocumentVisible } from "@/hooks/use-document-visible";

/** The element is on the screen: its panel is open, and the browser window is visible. */
export function useElementShown(ref: RefObject<HTMLElement | null>): boolean {
  const documentVisible = useDocumentVisible();
  const [onScreen, setOnScreen] = useState(true);
  useEffect(() => {
    const element = ref.current;
    if (!element || typeof IntersectionObserver === "undefined") return undefined;
    const observer = new IntersectionObserver(entries => {
      const last = entries.at(-1);
      if (last) setOnScreen(last.isIntersecting);
    });
    observer.observe(element);
    return () => observer.disconnect();
  }, [ref]);
  return documentVisible && onScreen;
}
