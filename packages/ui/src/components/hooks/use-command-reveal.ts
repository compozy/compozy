import * as React from "react";

/** Scrolls an option into view. The first option of a group also shows the group heading. */
function revealOption(root: HTMLElement, value: string): void {
  const option = Array.from(root.querySelectorAll<HTMLElement>("[cmdk-item]")).find(
    item => item.dataset.value === value
  );
  if (!option) return;
  if (option.parentElement?.firstElementChild === option) {
    const heading = option.closest("[cmdk-group]")?.querySelector("[cmdk-group-heading]");
    heading?.scrollIntoView({ block: "nearest" });
  }
  option.scrollIntoView({ block: "nearest" });
}

/**
 * Keeps the option that the keyboard selected in view. cmdk scrolls before the options render a
 * controlled `value`, so its scroll is one option late. The pointer is already on the option that
 * it selects, so the list stays still for it.
 */
export function useCommandReveal(
  rootRef: React.RefObject<HTMLElement | null>,
  value: string | undefined
): void {
  const keyboardRef = React.useRef(false);

  React.useEffect(() => {
    const root = rootRef.current;
    if (!root) return undefined;
    const onKeyDown = () => {
      keyboardRef.current = true;
    };
    const onPointerMove = () => {
      keyboardRef.current = false;
    };
    root.addEventListener("keydown", onKeyDown, true);
    root.addEventListener("pointermove", onPointerMove, true);
    return () => {
      root.removeEventListener("keydown", onKeyDown, true);
      root.removeEventListener("pointermove", onPointerMove, true);
    };
  }, [rootRef]);

  React.useLayoutEffect(() => {
    const root = rootRef.current;
    if (root && value && keyboardRef.current) revealOption(root, value.trim());
  }, [rootRef, value]);
}
