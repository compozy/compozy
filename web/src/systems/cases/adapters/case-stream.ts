/** The change stream of cases. A frame carries only an id and a revision, never content. */
import { createStreamEventSource } from "@/lib/ticketed-event-source";

import type { CaseChange } from "../types";

export interface CaseStreamHandlers {
  onChange: (change: CaseChange) => void;
  /** Every connection, the first one too: changes between a read and the stream are not replayed. */
  onOpen: () => void;
}

function parseChange(data: unknown): CaseChange | null {
  if (typeof data !== "string") return null;
  try {
    const value = JSON.parse(data) as Partial<CaseChange> | null;
    return typeof value?.case_id === "string" ? (value as CaseChange) : null;
  } catch {
    return null;
  }
}

export function openCaseStream({ onChange, onOpen }: CaseStreamHandlers): () => void {
  if (typeof EventSource === "undefined") return () => undefined;
  // A document-wide stream stays out of the browser's HTTP/1.1 request pool.
  const source = createStreamEventSource("/api/cases/stream", { transport: "websocket" });
  const onFrame = (event: Event) => {
    const change = event instanceof MessageEvent ? parseChange(event.data) : null;
    if (change) onChange(change);
  };
  source.onopen = () => onOpen();
  source.addEventListener("case_changed", onFrame);
  return () => {
    source.onopen = null;
    source.removeEventListener("case_changed", onFrame);
    source.close();
  };
}
