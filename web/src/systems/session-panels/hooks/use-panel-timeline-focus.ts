import { useLayoutEffect, useRef, useState, type KeyboardEvent } from "react";

import { hasKeyModifier } from "@compozy/ui";

import type { ReplayEntry } from "@/systems/session-panels/lib/panel-timeline-replay";

/** The DOM groups events by lane. Keyboard navigation follows the replay clock across lanes. */
export function usePanelTimelineFocus(entries: readonly ReplayEntry[]) {
  const buttons = useRef(new Map<string, HTMLButtonElement>());
  const detached = useRef<HTMLButtonElement | null>(null);
  const [cursor, setCursor] = useState<{ key: string; pinned: boolean } | null>(null);
  const active = entries.find(entry => entry.key === cursor?.key);
  const selected = cursor?.pinned ? active : undefined;
  const tabStop = active ?? entries[0];

  function register(key: string, button: HTMLButtonElement | null) {
    if (!button) return;
    if (detached.current === button) detached.current = null;
    buttons.current.set(key, button);
    return () => {
      if (button.ownerDocument.activeElement === button) detached.current = button;
      buttons.current.delete(key);
    };
  }

  // A window replacement may remove the focused event. Leave focus alone if the
  // user has already moved to a lane shortcut, replay control or another panel.
  useLayoutEffect(() => {
    const previous = detached.current;
    detached.current = null;
    if (!previous || previous.isConnected || !tabStop) return;
    const doc = previous.ownerDocument;
    if (doc.activeElement === doc.body) buttons.current.get(tabStop.key)?.focus();
  }, [tabStop]);

  function pinEvent(key: string | null) {
    if (key !== null) setCursor({ key, pinned: true });
    else if (tabStop) setCursor({ key: tabStop.key, pinned: false });
  }

  function rememberFocus(key: string) {
    if (!selected) setCursor({ key, pinned: false });
  }

  function focusEvent(key: string) {
    buttons.current.get(key)?.focus();
  }

  function navigate(event: KeyboardEvent<HTMLButtonElement>, entry: ReplayEntry) {
    if (hasKeyModifier(event)) return;
    const index = entries.indexOf(entry);
    let destination: ReplayEntry | undefined;
    switch (event.key) {
      case "ArrowLeft":
        destination = entries[index - 1];
        break;
      case "ArrowRight":
        destination = entries[index + 1];
        break;
      case "Home":
        destination = entries[0];
        break;
      case "End":
        destination = entries.at(-1);
        break;
      default:
        return;
    }
    event.preventDefault();
    event.stopPropagation();
    if (!destination) return;
    if (selected) pinEvent(destination.key);
    focusEvent(destination.key);
  }

  return { tabStop, selected, pinEvent, register, navigate, focusEvent, rememberFocus };
}
