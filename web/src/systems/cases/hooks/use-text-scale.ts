import { useSyncExternalStore } from "react";

const readScale = () =>
  Number(getComputedStyle(document.documentElement).getPropertyValue("--user-text-scale")) || 1;

function subscribe(onChange: () => void) {
  const observer = new MutationObserver(onChange);
  observer.observe(document.documentElement, { attributeFilter: ["style"] });
  return () => observer.disconnect();
}

/** The Appearance text size, for a layout that must change before the text overflows. */
export const useTextScale = () => useSyncExternalStore(subscribe, readScale, () => 1);
