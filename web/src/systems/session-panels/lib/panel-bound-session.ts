import { type Locale, getLocale } from "@compozy/i18n";
import {
  isSessionUnavailable,
  SessionApiError,
} from "@/systems/session/adapters/session-api-errors";
import { sessionBadgeOf, sessionBadgeSignal } from "@/systems/session/lib/session-badge";
import type { SessionPayload } from "@/systems/session/types";

/**
 * A session that a panel row or attention item binds by id, as the host sees it (ADR-007
 * decisions 8 and 11). Only a `live` binding carries session data.
 */
export type PanelBoundSession =
  | { kind: "loading" }
  | { kind: "deleted" }
  | { kind: "unavailable" }
  | { kind: "live"; session: SessionPayload };

/** The parts of a session read that decide the binding. */
export interface PanelSessionRead {
  data?: SessionPayload;
  error: unknown;
  fetchStatus: "fetching" | "paused" | "idle";
}

/** Fetch rejects with TypeError on a network failure. Unknown errors fail closed. */
export function transientSessionReadError(error: unknown): boolean {
  return (
    error instanceof TypeError ||
    (error instanceof SessionApiError && error.status >= 500 && error.status < 600)
  );
}

/**
 * A 404 or 410 means the session no longer exists. A session of another workspace, or a read
 * that the daemon refuses, is unavailable. A read that never starts is a session the operator
 * deleted, because `useSession` turns its read off then.
 */
export function panelBoundSession(
  read: PanelSessionRead,
  workspaceId: string | undefined,
  sessionId: string | undefined,
  verified?: SessionPayload
): PanelBoundSession {
  // Only a caller that witnessed a successful read for this binding may keep it.
  if (read.error && !(verified && verified === read.data && transientSessionReadError(read.error)))
    return isSessionUnavailable(read.error) ? { kind: "deleted" } : { kind: "unavailable" };
  if (read.data) {
    return workspaceId && read.data.workspace_id === workspaceId && read.data.id === sessionId
      ? { kind: "live", session: read.data }
      : { kind: "unavailable" };
  }
  return read.fetchStatus === "idle" ? { kind: "deleted" } : { kind: "loading" };
}

/** The live facts the host draws on a session-bound row. */
export interface PanelSessionFacts {
  badge: string;
  waitingOn: SessionPayload["waiting_on"];
  /** The plain state word of the session badge dictionary. */
  word: string;
  needsYou: boolean;
  failed: boolean;
  /** The model the session runs, or its provider before the first bind. */
  runtime: string;
  branch: string;
  lastActivity: string;
}

export function panelSessionFacts(
  session: SessionPayload,
  locale: Locale = getLocale()
): PanelSessionFacts {
  const badge = sessionBadgeOf(session);
  const signal = sessionBadgeSignal(badge, session.waiting_on, locale);
  const runtime = session.runtime?.effective ?? session.runtime?.last_known ?? null;
  return {
    badge,
    waitingOn: session.waiting_on,
    word: signal.displayLabel,
    needsYou: signal.state === "attention",
    failed: signal.state === "failed",
    runtime: runtime?.model?.trim() || runtime?.provider?.trim() || "",
    branch: session.branch?.trim() ?? "",
    lastActivity: session.updated_at,
  };
}
