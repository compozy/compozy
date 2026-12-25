import { useEffect, useEffectEvent, useState } from "react";

import {
  TERMINAL_INPUT_TOAST_PREFIX,
  type AttentionDelivery,
  type AttentionDeliveryContext,
} from "../lib/attention-delivery";
import type { OsAttentionSections } from "../lib/attention-model";
import { dismissAttentionNotice, shownAttentionNotices } from "../lib/attention-notices";
import {
  createTerminalInputTold,
  takeTerminalInputDeliveries,
  terminalInputRows,
} from "../lib/terminal-input-notices";

export interface TerminalInputNoticesOptions {
  sections: OsAttentionSections;
  /** The list is current: loaded, with no failed read since. */
  current: boolean;
  /** The list holds every item, so an absent request has ended. */
  complete: boolean;
  context: AttentionDeliveryContext;
  deliver: (batch: AttentionDelivery[]) => void;
}

/** Tells each new terminal request once, and takes its notice away when the request ends. */
export function useTerminalInputNotices({
  sections,
  current,
  complete,
  context,
  deliver,
}: TerminalInputNoticesOptions): void {
  const [told] = useState(createTerminalInputTold);
  const tell = useEffectEvent((needsYou: OsAttentionSections["needsYou"]) => {
    const batch = takeTerminalInputDeliveries(terminalInputRows(needsYou), told, context);
    // oxlint-disable-next-line react-doctor/no-pass-data-to-parent, react-doctor/no-pass-live-state-to-parent -- deliver is the notifier's imperative sink, not parent state: raising a notice once per new request is this effect's side effect; no parent state changes.
    if (batch.length > 0) deliver(batch);
  });
  useEffect(() => {
    if (!current) return;
    tell(sections.needsYou);
  }, [current, sections.needsYou]);

  useEffect(() => {
    if (!current || !complete) return;
    const open = new Set(terminalInputRows(sections.needsYou).map(row => row.id));
    for (const key of shownAttentionNotices()) {
      if (!key.startsWith(TERMINAL_INPUT_TOAST_PREFIX)) continue;
      if (!open.has(key.slice(TERMINAL_INPUT_TOAST_PREFIX.length))) dismissAttentionNotice(key);
    }
  }, [complete, current, sections.needsYou]);
}
