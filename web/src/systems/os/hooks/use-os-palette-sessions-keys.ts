import type { KeyboardEvent } from "react";
import { isImeKey } from "@compozy/ui";

/** The preview steps that the keyboard can take now. */
export interface PaletteMatchSteps {
  /** No match comes before the one on screen. */
  readonly first: boolean;
  readonly next?: () => void;
  readonly previous?: () => void;
}

export interface UseOsPaletteSessionsKeysOptions {
  /** Absent while the preview shows another row, or none. */
  readonly steps: PaletteMatchSteps | null;
  /** Accepts the selected value of a filter. Absent without values. */
  readonly accept?: () => void;
  /** The view has something to give back before the level closes. */
  readonly onEmptyBackspace: () => boolean;
  readonly onPop: () => void;
}

function hasModifier(event: KeyboardEvent): boolean {
  return event.shiftKey || event.altKey || event.ctrlKey || event.metaKey;
}

function caretAtEnd({ selectionEnd, selectionStart, value }: HTMLInputElement): boolean {
  return selectionStart === value.length && selectionEnd === value.length;
}

/**
 * The keys of the Sessions field that a list does not have. ↑ and ↓ stay with the list: they always
 * move between results. → and ← go through the matches of the selected result, and only from the
 * end of the text, so they still move the caret inside it.
 */
export function useOsPaletteSessionsKeys({
  steps,
  accept,
  onEmptyBackspace,
  onPop,
}: UseOsPaletteSessionsKeysOptions) {
  const actionOf = (event: KeyboardEvent<HTMLInputElement>): (() => void) | undefined => {
    const input = event.currentTarget;
    if (event.key === "Backspace" && input.value === "") {
      return () => {
        if (!onEmptyBackspace()) onPop();
      };
    }
    if (hasModifier(event)) return undefined;
    if (event.key === "Tab") return accept;
    if (steps === null || !caretAtEnd(input)) return undefined;
    if (event.key === "ArrowRight") return steps.next;
    return event.key === "ArrowLeft" && !steps.first ? steps.previous : undefined;
  };
  return (event: KeyboardEvent<HTMLInputElement>) => {
    // An input method uses the same keys to choose its text.
    if (isImeKey(event)) return;
    const action = actionOf(event);
    if (action === undefined) return;
    event.preventDefault();
    action();
  };
}
