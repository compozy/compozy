/** A group of picks that is one tab stop. The arrows move the focus in it. */
import type { ComponentProps, KeyboardEvent } from "react";

/** The picks in the first line, so up and down also work when the lines wrap. */
function lineLength(picks: readonly HTMLElement[]): number {
  const top = picks[0]?.offsetTop;
  const next = picks.findIndex(pick => pick.offsetTop !== top);
  return next < 0 ? picks.length : next;
}

function moveFocus(event: KeyboardEvent<HTMLDivElement>) {
  const picks = [
    ...event.currentTarget.querySelectorAll<HTMLButtonElement>("button:not(:disabled)"),
  ];
  const at = picks.findIndex(pick => pick === document.activeElement);
  const line = lineLength(picks);
  const steps: Readonly<Record<string, number>> = {
    ArrowRight: 1,
    ArrowLeft: -1,
    ArrowDown: line,
    ArrowUp: -line,
  };
  const step = steps[event.key];
  if (at < 0 || step === undefined) return;
  event.preventDefault();
  picks[at + step]?.focus();
}

/** Give each button `tabIndex={tabStop(…)}`, so Tab goes to the pick of now. */
export function ArrowGroup(props: Omit<ComponentProps<"div">, "onKeyDown" | "role">) {
  return <div {...props} onKeyDown={moveFocus} role="group" />;
}
