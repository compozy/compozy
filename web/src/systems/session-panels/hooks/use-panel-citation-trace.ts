import { useLayoutEffect, useRef, useState } from "react";

import { citationIndex } from "../lib/panel-citations";
import type { PanelBlock } from "../types";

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
      // Paging and virtualization can remove the original row while the trace is open.
      const target = trigger.current.isConnected ? trigger.current : feedRef.current;
      target?.focus({ preventScroll: true });
      trigger.current = null;
    }
  }, [origin]);
  const actionFor = (number: number | null) => {
    if (number === null) return undefined;
    const entry = entries.get(number);
    return entry && (entry.cites.length || entry.citedBy.length) ? open : undefined;
  };
  return { enabled, feedRef, entries, origin, close, actionFor };
}
