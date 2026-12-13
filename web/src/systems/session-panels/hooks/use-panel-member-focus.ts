import { useEffect, useEffectEvent, useLayoutEffect, useRef } from "react";

import { panelMemberFocusArgs } from "../lib/panel-events";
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
    | { status: "admitted" | "refused" }
  );

function sameTarget(a: FocusTarget, b: FocusTarget) {
  return a.viewSession === b.viewSession && a.sessionId === b.sessionId && a.member === b.member;
}

interface PendingClear {
  target: FocusTarget;
  retry?: () => void;
  timer?: number;
}

/** Post before a tab jump. Only the same binding in the still-open view can retry. */
function useClearMemberFocus(
  viewSession: string | undefined,
  cells: readonly PanelMemberCell[],
  inspecting: boolean
) {
  const { trySendEvent, swarmId } = usePanelBlockHost();
  const pending = useRef<PendingClear | null>(null);

  useLayoutEffect(() => {
    const clear = pending.current;
    if (!clear) return;
    const { target } = clear;
    const cell = cells.find(
      entry => entry.row.id === target.member && entry.row.session_id === target.sessionId
    );
    if (inspecting || target.viewSession !== viewSession || !cell || !trySendEvent) {
      window.clearTimeout(clear.timer);
      pending.current = null;
      return;
    }
    // The transport reads the latest revision. A new frame can also move the roster row.
    clear.retry = () => void trySendEvent("focus", panelMemberFocusArgs(cell.blockId, "", swarmId));
  }, [cells, inspecting, swarmId, trySendEvent, viewSession]);

  useLayoutEffect(
    () => () => {
      window.clearTimeout(pending.current?.timer);
      pending.current = null;
    },
    []
  );

  return (target: FocusRequest) => {
    if (!trySendEvent || target.viewSession !== viewSession) return;
    const clear: PendingClear = { target };
    pending.current = clear;
    void trySendEvent("focus", panelMemberFocusArgs(target.block, "", swarmId)).then(admitted => {
      if (pending.current !== clear) return;
      if (admitted) {
        pending.current = null;
        return;
      }
      clear.timer = window.setTimeout(() => {
        if (pending.current !== clear) return;
        pending.current = null;
        clear.retry?.();
      }, panelReconnectDelay(0));
    });
  };
}

/** HTTP 202 admits an intent. Only a subsequent panel frame supplies member enrichment. */
export function usePanelMemberFocus(
  viewSession: string | undefined,
  selected: PanelMemberCell | undefined,
  cells: readonly PanelMemberCell[],
  inspecting: boolean
) {
  const { trySendEvent, swarmId } = usePanelBlockHost();
  const clear = useClearMemberFocus(viewSession, cells, inspecting);
  const latest = useRef<FocusRequest | null>(null);
  const member = selected?.row.id;
  const sessionId = selected?.row.session_id;

  // Roster pagination can move the same member between blocks while the POST is in flight.
  const post = useEffectEvent((target: FocusTarget) => {
    if (!trySendEvent || !selected || !viewSession || !member || !sessionId) return;
    if (!sameTarget(target, { viewSession, sessionId, member })) return;
    const previous = latest.current;
    if (previous && sameTarget(previous, target)) {
      if (previous.status === "admitted") return;
      if (previous.status === "pending") return previous;
    }
    const block = selected.blockId;
    const request = {
      ...target,
      block,
      status: "pending",
      response: trySendEvent("focus", panelMemberFocusArgs(block, member, swarmId)),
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
      const admitted = await attempt.response;
      if (disposed || latest.current !== attempt) return;
      const settled: FocusRequest = {
        ...target,
        block: attempt.block,
        status: admitted ? "admitted" : "refused",
      };
      latest.current = settled;
      if (!admitted && canRetry) {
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
    // A pending focus can still be admitted after Back.
    const previous = latest.current;
    latest.current = null;
    if (previous) clear(previous);
  };
}
