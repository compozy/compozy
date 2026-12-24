import { useState } from "react";
import { agentPointer, currentPointer, type AgentPointer } from "../lib/browser-input";
import type { BrowserWireEvent } from "../lib/browser-wire-client";
import type { BrowserHighlight, BrowserTab } from "../types";

type MarkEvent = Extract<BrowserWireEvent, { type: "pointer" | "find_result" }>;

/** The agent pointer and the Find match that the viewer draws above the stream. */
export function usePageMarks(tab: BrowserTab, highlight: BrowserHighlight | undefined) {
  const [position, setPosition] = useState<BrowserHighlight>();
  const [pointer, setPointer] = useState<AgentPointer>();
  return {
    // Find gives each match an ID. A later position applies only to the match on screen.
    highlight: position && position.id === highlight?.id ? position : highlight,
    pointer: currentPointer(pointer, tab),
    hidePointer: () => setPointer(undefined),
    clear() {
      setPosition(undefined);
      setPointer(undefined);
    },
    onEvent(event: MarkEvent) {
      if (event.type === "find_result") {
        if (event.highlight) setPosition(event.highlight);
      } else if (event.active === false) setPointer(undefined);
      else if (event.active === undefined) setPointer(agentPointer(event));
    },
  };
}
