import type { ReactNode } from "react";

/** What a call did. It selects the icon of the call. */
export type TraceCallKind = "read" | "search" | "edit" | "run" | "web" | "message" | "other";

/**
 * How a call ended. `background` returned before its work ended. `unknown` has no recorded result,
 * so the charts show no length for it.
 */
export type TraceCallState = "running" | "done" | "failed" | "stopped" | "background" | "unknown";

/** All times in the run charts are epoch milliseconds. `end: null` means that no end is known. */
export interface TraceCall {
  id: string;
  kind: TraceCallKind;
  /** The visible words, for example "Read tokens.css". */
  label: string;
  /** Name of the tool. */
  tool?: string;
  state: TraceCallState;
  start: number;
  end: number | null;
  error?: string;
}

export type TraceTurnKind = "work" | "wait" | "ask";
export type TraceTurnState = "running" | "done" | "failed" | "stopped" | "unknown";

/** `unavailable` and `loading` turns show one text row and no calls. */
export type TraceTurnDetails = "ready" | "loading" | "unavailable";

export interface TraceTurn {
  id: string;
  kind: TraceTurnKind;
  label: string;
  state: TraceTurnState;
  start: number;
  end: number | null;
  /** The turn still holds at the shown moment, for example a stop. A running turn needs no flag. */
  holds?: boolean;
  calls: readonly TraceCall[];
  /** Defaults to `ready`. */
  details?: TraceTurnDetails;
  /** Text of an unavailable turn. The default text gives no cause. */
  detailsNote?: string;
  /** Older calls of this turn are not loaded, so the time before the first call stays empty. */
  partial?: boolean;
  error?: string;
}

/** One participant and its turns, in time order. */
export interface TraceRow {
  id: string;
  name: string;
  /** Muted words after the name. */
  detail?: string;
  /** Face or logo, at most 20 px. */
  mark?: ReactNode;
  /** CSS color of the row in every chart. */
  color: string;
  state: TraceTurnState;
  turns: readonly TraceTurn[];
  /** Starts closed, also while it runs. */
  startsClosed?: boolean;
}

export type TraceFilter = "all" | "calls" | "errors";

/** What a selected line stands for. The root line has no ID. */
export interface TraceTarget {
  rowId?: string;
  turnId?: string;
  callId?: string;
}
