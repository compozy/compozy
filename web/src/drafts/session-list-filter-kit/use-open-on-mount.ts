import { useEffect } from "react";

/** A control to press on mount: a selector, narrowed to the element whose text matches. */
export interface OpenStep {
  selector: string;
  text?: string;
  /** Click it, as a person picks a chip, instead of hovering it open. */
  click?: boolean;
}

function find(step: OpenStep): HTMLElement | null {
  const all = Array.from(document.querySelectorAll<HTMLElement>(step.selector));
  if (!step.text) return all[0] ?? null;
  return all.find(element => element.textContent?.trim().startsWith(step.text!)) ?? null;
}

/** Presses controls in order, for the review states that show a menu or submenu open. */
export function useOpenOnMount(steps: readonly OpenStep[] | undefined) {
  const key = steps
    ?.map(step => `${step.selector}~${step.text ?? ""}~${step.click ? "click" : ""}`)
    .join("|");
  useEffect(() => {
    if (!steps || steps.length === 0) return;
    const timers = steps.map((step, index) =>
      window.setTimeout(
        () => {
          const target = find(step);
          if (!target) return;
          if (index === 0 || step.click) {
            target.click();
            return;
          }
          // A submenu opens on pointer entry, like a person hovering it.
          target.dispatchEvent(new MouseEvent("mouseover", { bubbles: true }));
          target.dispatchEvent(new PointerEvent("pointermove", { bubbles: true }));
          target.focus();
          target.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowRight", bubbles: true }));
        },
        300 + index * 400
      )
    );
    return () => timers.forEach(timer => window.clearTimeout(timer));
    // The steps are literal per state; the joined key says when they change.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key]);
}
