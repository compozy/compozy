import type { KeyboardEvent } from "react";

export function isTypeAheadKey(event: KeyboardEvent) {
  return event.key.trim().length === 1 && !event.metaKey && !event.ctrlKey && !event.altKey;
}

// Keep native button activation separate from cmdk’s Enter shortcut for the highlighted row.
export function handlePickerButtonKeyDown(event: KeyboardEvent<HTMLElement>) {
  if (event.key === "Enter" && event.target instanceof HTMLButtonElement) event.stopPropagation();
}
