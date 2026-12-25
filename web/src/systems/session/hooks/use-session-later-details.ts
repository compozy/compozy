import { useSyncExternalStore } from "react";

import type { SessionLaterDetails } from "../lib/session-later";
import type { SessionPayload } from "../types";

type Parser = (source: string) => string[];
let parser: Parser = source => [source];
let loading: Promise<void> | undefined;
const currentParser = () => parser;
const idle = () => () => undefined;

// Show the original note during the first import. An unavailable chunk leaves that text readable.
function subscribe(update: () => void) {
  let active = true;
  loading ??= import("../lib/session-later-reason").then(
    module => {
      parser = module.laterReasonLines;
    },
    () => {
      loading = undefined;
    }
  );
  void loading.then(() => {
    if (active) update();
  });
  return () => {
    active = false;
  };
}

/** The Later facts of a parked session, or `null` while it is in the normal flow. */
export function useSessionLaterDetails(
  session: Pick<SessionPayload, "later">
): SessionLaterDetails | null {
  const later = session.later;
  const source = later?.reason ?? "";
  const parse = useSyncExternalStore(source ? subscribe : idle, currentParser, currentParser);
  if (!later) return null;
  const reasonLines = source ? parse(source) : [];
  return {
    reason: reasonLines.length > 0 ? reasonLines.join(" · ") : null,
    reasonLines,
    returnAt: later.return_at ?? null,
    parkedAt: later.parked_at,
    pendingMessages: Math.max(0, later.pending_messages),
  };
}
