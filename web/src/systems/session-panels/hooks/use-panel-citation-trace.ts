import { useLayoutEffect, useRef, useState } from "react";

import { citationIndex } from "@/systems/session-panels/lib/panel-citations";
import type { PanelBlock } from "@/systems/session-panels/types";

export function usePanelCitationTrace(block: PanelBlock) {
  const enabled = block.id === "swarm-messages" && block.rail === true;
  const entries = citationIndex(enabled ? (block.items ?? []) : []);
  const [origin, setOrigin] = useState<number | null>(null);
  const trigger = useRef<HTMLElement | null>(null);
  const feedRef = useRef<HTMLElement>(null);
  const open = (number: number, button: HTMLElement) => {
    trigger.current = button;
    setOrigin(number);
  };
  const close = () => setOrigin(null);
  useLayoutEffect(() => {
    if (origin === null && trigger.current) {
      const button = trigger.current;
      trigger.current = null;
      if (button.isConnected) button.focus({ preventScroll: true });
      // A row can remain mounted but stop accepting focus while the trace is open.
      if (button.ownerDocument.activeElement !== button) {
        feedRef.current?.focus({ preventScroll: true });
      }
    }
  }, [origin]);
  const actionFor = (number: number | null) => {
    if (number === null) return undefined;
    const entry = entries.get(number);
    return entry && (entry.cites.length || entry.citedBy.length) ? open : undefined;
  };
  return { enabled, feedRef, entries, origin, close, actionFor };
}
