import * as m from "@compozy/i18n/messages/mobile_details";
import { useLocale } from "@compozy/i18n/react";
import { useEffect, useMemo, useRef } from "react";

import type { SessionRef, SessionSummary } from "@/data/sessions";
import { useComputers } from "@/features/computers/use-computers";
import { useNow } from "@/lib/use-now";

import { computerListAccess, loadedSession, staleLabelOf } from "../list/session-list-model";
import { sessionMenu, type SessionAction } from "../list/session-menu";
import type { SessionTarget } from "../list/session-sheet-routes";
import { useSessionActions } from "../list/use-session-actions";
import { useSessionsList } from "../list/use-sessions-list";
import type { SessionStore } from "../session-store";
import { openSessionStore } from "./open-sessions";

/** After these verbs, the session has no place on the screen. */
const CLOSES: ReadonlySet<SessionAction> = new Set(["archive", "delete"]);

const NO_SESSIONS: readonly SessionSummary[] = [];

interface OpenSessionInput {
  session: SessionRef;
  store: SessionStore;
  summary: SessionSummary | null;
  /** Leaves the session after it was archived or deleted. Not called when the user already left. */
  onClosed(): void;
}

/**
 * The verbs of an open session, for its header and its details sheet. The menu and the calls are
 * the ones of the session list, so a verb has one owner.
 */
export function useOpenSessionActions({ session, store, summary, onClosed }: OpenSessionInput) {
  const { state: computers } = useComputers();
  const { state: list } = useSessionsList();
  const run = useSessionActions();
  const now = useNow();
  const locale = useLocale();
  const { computerId, workspaceId, sessionId } = session;
  const shows = useRef(false);
  useEffect(() => {
    shows.current = true;
    return () => {
      shows.current = false;
    };
  }, []);

  const snapshot =
    computers.status === "ready"
      ? computers.snapshots.find(({ computer }) => computer.id === computerId)
      : undefined;
  const computerName = snapshot?.computer.name || m.mobile_details_your_computer({}, { locale });
  const live = snapshot !== undefined && computerListAccess(snapshot) === "live";
  /** The words of the session list for a computer that does not answer. Null while it does. */
  const staleLabel = snapshot ? staleLabelOf({ computer: snapshot, live }, now, locale) : null;
  const loaded =
    list.status === "ready"
      ? list.computers.find(({ computer }) => computer.computer.id === computerId)
      : undefined;
  const listed = loaded?.sessions ?? NO_SESSIONS;
  const row = loaded && loadedSession(loaded, sessionId);

  const target = useMemo<SessionTarget | null>(() => {
    if (!summary) return null;
    // Only the list read carries the labels, and the state of an always-on agent.
    return {
      ref: { computerId, workspaceId, sessionId },
      session: {
        ...summary,
        session_labels: summary.session_labels ?? row?.session_labels,
        instance_summary: summary.instance_summary ?? row?.instance_summary,
      },
    };
  }, [summary, row, computerId, workspaceId, sessionId]);

  const act = async (action: SessionAction) => {
    if (!target || action === "open") return;
    const closes = CLOSES.has(action);
    // The computer then answers "not found", and the screen must not show that as an error.
    if (closes) store.setLeaving(true);
    const done = await run(action, target);
    if (closes && done) {
      // A late answer must not close another screen. The session can still show under its details.
      if (shows.current || openSessionStore(session)) onClosed();
      return;
    }
    if (closes) store.setLeaving(false);
    store.refresh();
  };

  return {
    computerName,
    live,
    staleLabel,
    listed,
    target,
    verbs: target ? sessionMenu(target.session, live, locale) : [],
    onAction: (action: SessionAction) => void act(action),
  };
}
