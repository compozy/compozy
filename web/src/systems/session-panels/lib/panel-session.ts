import { getLocale } from "@compozy/i18n";
import { SessionPanelApiError } from "../adapters/session-panels-api";
import type { PanelViewFrame } from "../types";

import { applyPanelFrame, type PanelSnapshot } from "./panel-tree";
import { holdTabs, NO_HELD_TABS, type HeldTabs } from "./team-run/tab-cache";

/** The program event that tells the panel which root tab the operator selected. */
export const PANEL_TAB_SELECT_HANDLER = "tab.select";

/**
 * The host state of one open panel (`_uiux.md` S3):
 * - `opening`: no tree yet; the skeleton shows.
 * - `open`: the tree is live.
 * - `reconnecting`: the stream dropped; the last good tree stays with a quiet cue and no band.
 * - `crashed`: the program stopped answering; the last good tree is dimmed under an error band.
 * - `timeout`: the first open passed the open limit.
 * - `mismatch`: the program speaks another protocol major version.
 * - `missing`: the panel requires a block or capability that this host lacks.
 * - `unavailable`: the first open failed for another reason.
 */
export type PanelPhase =
  | "opening"
  | "open"
  | "reconnecting"
  | "crashed"
  | "timeout"
  | "mismatch"
  | "missing"
  | "unavailable";

export interface PanelFailure {
  code: string;
  message?: string;
  details: Record<string, unknown>;
}

export interface PanelSessionContext {
  phase: PanelPhase;
  snapshot: PanelSnapshot | null;
  /** The last content of each tab of a team presentation, from this connection only. */
  heldTabs: HeldTabs;
  /** Program handlers that the latest frame declared live. */
  handlers: readonly string[];
  /**
   * A gap was seen: the host keeps the last good tree until a full tree arrives. `waiting`: the
   * last ask failed; the host asks again after a backoff, or after a new gap once every attempt
   * failed.
   */
  resync: "none" | "needed" | "sent" | "waiting";
  /** Failed full-tree asks since the gap. */
  resyncAttempts: number;
  failure: PanelFailure | null;
  /** Required blocks or capabilities that this host lacks (US-032 AC-3). */
  missing: readonly string[];
  /** Each value is one open attempt; the connection effect reopens when it changes. */
  openEpoch: number;
  /** Reopen attempts since the stream dropped. */
  reconnectAttempts: number;
}

/** Reopen attempts after a dropped stream before the panel reads as crashed. */
export const PANEL_RECONNECT_ATTEMPTS = 3;

/** Failed full-tree asks for one gap before the host waits for a new gap or a reconnect. */
export const PANEL_RESYNC_ATTEMPTS = 3;

export const INITIAL_PANEL_SESSION: PanelSessionContext = {
  phase: "opening",
  snapshot: null,
  heldTabs: NO_HELD_TABS,
  handlers: [],
  resync: "none",
  resyncAttempts: 0,
  failure: null,
  missing: [],
  openEpoch: 0,
  reconnectAttempts: 0,
};

/** The wait before reopen or full-tree ask `attempt` (0-based): 0.5 s, 1 s, 2 s. */
export function panelReconnectDelay(attempt: number): number {
  return 500 * 2 ** Math.min(attempt, 4);
}

/**
 * The operator's Retry. With a drawn tree the panel reconnects and keeps the tree; the reconnect
 * timer reopens it. Without a tree the first open runs again.
 */
function retriedPanelSession(context: PanelSessionContext): PanelSessionContext {
  const reset = {
    ...context,
    failure: null,
    resync: "none" as const,
    resyncAttempts: 0,
    reconnectAttempts: 0,
  };
  return context.snapshot
    ? { ...reset, phase: "reconnecting" }
    : { ...reset, phase: "opening", openEpoch: context.openEpoch + 1 };
}

/**
 * Asks once for a full tree. An ask that is in flight or in backoff stays as it is. After every
 * attempt failed, a new gap or reload asks again with a new attempt budget.
 */
function askedForFullTree(context: PanelSessionContext): PanelSessionContext {
  const exhausted = context.resync === "waiting" && context.resyncAttempts >= PANEL_RESYNC_ATTEMPTS;
  if (context.resync !== "none" && !exhausted) return context;
  return { ...context, resync: "needed", resyncAttempts: 0 };
}

export const panelSessionTransitions = {
  opened: (
    context: PanelSessionContext,
    event: { frame: PanelViewFrame; missing?: readonly string[] }
  ): PanelSessionContext => {
    const outcome = applyPanelFrame(null, event.frame, getLocale());
    if (outcome.kind !== "applied") {
      return {
        ...context,
        phase: context.snapshot ? "crashed" : "unavailable",
        failure: { code: "invalid_frame", message: outcome.reason, details: {} },
      };
    }
    const missing = event.missing ?? [];
    return {
      ...context,
      phase: missing.length > 0 ? "missing" : "open",
      snapshot: outcome.snapshot,
      heldTabs: holdTabs(NO_HELD_TABS, outcome.snapshot.tree),
      handlers: event.frame.handlers ?? [],
      resync: "none",
      resyncAttempts: 0,
      failure: null,
      missing,
      reconnectAttempts: 0,
    };
  },

  openFailed: (
    context: PanelSessionContext,
    event: { failure: PanelFailure }
  ): PanelSessionContext => {
    const { failure } = event;
    if (failure.code === "protocol_mismatch") return { ...context, phase: "mismatch", failure };
    if (context.phase === "reconnecting") {
      const attempts = context.reconnectAttempts + 1;
      if (attempts < PANEL_RECONNECT_ATTEMPTS) {
        return { ...context, reconnectAttempts: attempts };
      }
      return { ...context, phase: "crashed", failure, reconnectAttempts: attempts };
    }
    if (context.snapshot) return { ...context, phase: "crashed", failure };
    return {
      ...context,
      phase: failure.code === "panel_open_timeout" ? "timeout" : "unavailable",
      failure,
    };
  },

  frameReceived: (
    context: PanelSessionContext,
    event: { frame: PanelViewFrame }
  ): PanelSessionContext => {
    if (context.phase !== "open" && context.phase !== "missing") return context;
    const outcome = applyPanelFrame(context.snapshot, event.frame, getLocale());
    if (outcome.kind === "resync") {
      // Keep the last good tree; ask once until a full tree arrives.
      return askedForFullTree(context);
    }
    if (context.resync !== "none" && !event.frame.payload?.panel) return context;
    return {
      ...context,
      snapshot: outcome.snapshot,
      heldTabs: holdTabs(context.heldTabs, outcome.snapshot.tree),
      handlers: event.frame.handlers ?? [],
      resync: "none",
      resyncAttempts: 0,
    };
  },

  resyncSent: (context: PanelSessionContext): PanelSessionContext =>
    context.resync === "needed" ? { ...context, resync: "sent" } : context,

  /**
   * The send failed: wait instead of asking again at once (F1-10). The connection asks again after
   * a backoff while attempts remain; then a new gap, a reload or a reconnect asks again.
   */
  resyncFailed: (context: PanelSessionContext): PanelSessionContext =>
    context.resync === "sent"
      ? { ...context, resync: "waiting", resyncAttempts: context.resyncAttempts + 1 }
      : context,

  /** The backoff after a failed ask ended: ask again while attempts remain. */
  resyncRetried: (context: PanelSessionContext): PanelSessionContext =>
    context.resync === "waiting" && context.resyncAttempts < PANEL_RESYNC_ATTEMPTS
      ? { ...context, resync: "needed" }
      : context,

  /** The stream closed under a live panel: keep the tree and reconnect with no error state. */
  streamLost: (context: PanelSessionContext): PanelSessionContext =>
    context.phase === "open" || context.phase === "missing"
      ? { ...context, phase: "reconnecting", reconnectAttempts: 0 }
      : context,

  reopenRequested: (context: PanelSessionContext): PanelSessionContext =>
    context.phase === "reconnecting" ? { ...context, openEpoch: context.openEpoch + 1 } : context,

  retryRequested: retriedPanelSession,

  /** `action_stale`: a live panel asks for a full tree; any other state retries. */
  reloadRequested: (context: PanelSessionContext): PanelSessionContext => {
    if (context.phase === "open" || context.phase === "missing") return askedForFullTree(context);
    return retriedPanelSession(context);
  },
};

export function panelFailure(error: unknown): PanelFailure {
  if (error instanceof SessionPanelApiError) {
    return { code: error.code, message: error.message, details: error.details };
  }
  return {
    code: "unavailable",
    ...(error instanceof Error && error.message ? { message: error.message } : {}),
    details: {},
  };
}
