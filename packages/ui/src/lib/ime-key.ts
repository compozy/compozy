import type { KeyboardEvent as ReactKeyboardEvent } from "react";

/**
 * Whether the key belongs to an input method that still composes a word. A field must not save,
 * send or cancel on that key. Safari ends the composition before it sends the Enter that accepts
 * the word, and only key code 229 marks that Enter.
 */
export function isImeKey(event: KeyboardEvent | ReactKeyboardEvent): boolean {
  const { isComposing, keyCode } = "nativeEvent" in event ? event.nativeEvent : event;
  return isComposing || keyCode === 229;
}
