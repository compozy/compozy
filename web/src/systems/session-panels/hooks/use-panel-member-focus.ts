import { useEffect, useEffectEvent, useRef } from "react";

import type { PanelMemberCell } from "../lib/panel-member-roster";
import { panelReconnectDelay } from "../lib/panel-session";
import { usePanelBlockHost } from "./use-panel-block-host";

interface FocusTarget {
  viewSession: string;
  sessionId: string;
  member: string;
}

type FocusRequest = FocusTarget & { block: string } & (
    | { status: "pending"; response: Promise<boolean> }
    | { status: "acknowledged" | "refused" }
  );

function sameTarget(a: FocusTarget, b: FocusTarget) {
  return a.viewSession === b.viewSession && a.sessionId === b.sessionId && a.member === b.member;
}

/** The daemon holds member enrichment per view. A new frame alone must not request another. */
export function usePanelMemberFocus(viewSession: string | undefined, selected?: PanelMemberCell) {
  const { sendEvent, trySendEvent } = usePanelBlockHost();
  const latest = useRef<FocusRequest | null>(null);
  const member = selected?.row.id;
  const sessionId = selected?.row.session_id;

  // Roster pagination can move the same member between blocks while the POST is in flight.
  const post = useEffectEvent((target: FocusTarget) => {
    if (!trySendEvent || !selected || !viewSession || !member || !sessionId) return;
    if (!sameTarget(target, { viewSession, sessionId, member })) return;
    const previous = latest.current;
    if (previous && sameTarget(previous, target)) {
      if (previous.status === "acknowledged") return;
      if (previous.status === "pending") return previous;
    }
    const block = selected.blockId;
    const request = {
      ...target,
      block,
      status: "pending",
      response: trySendEvent("focus", [{ block, member }]),
    } satisfies FocusRequest;
    latest.current = request;
    return request;
  });

  useEffect(() => {
    if (!viewSession || !member || !sessionId) return;
    const target = { viewSession, sessionId, member };
    let disposed = false;
    let retry: number | undefined;
    const send = async (canRetry: boolean) => {
      const attempt = post(target);
      if (!attempt) return;
      const accepted = await attempt.response;
      if (disposed || latest.current !== attempt) return;
      const settled: FocusRequest = {
        ...target,
        block: attempt.block,
        status: accepted ? "acknowledged" : "refused",
      };
      latest.current = settled;
      if (!accepted && canRetry) {
        retry = window.setTimeout(() => {
          if (latest.current === settled) void send(false);
        }, panelReconnectDelay(0));
      }
    };
    void send(true);
    return () => {
      disposed = true;
      window.clearTimeout(retry);
    };
  }, [viewSession, member, sessionId]);

  return () => {
    // Clear even an unacknowledged request: the server may already have applied it.
    const previous = latest.current;
    latest.current = null;
    if (previous && previous.viewSession === viewSession) {
      sendEvent?.("focus", [{ block: previous.block, member: "" }]);
    }
  };
}
