import * as m from "@compozy/i18n/messages/shell_apps";
import { useLocale } from "@compozy/i18n/react";
import { useEffect, useEffectEvent, useRef } from "react";

import type { ComputerId } from "@/lib/computer-scope";
import { notifyUser } from "@/lib/user-feedback";
import { useEnsureAgentMain, type AgentInstancePayload } from "@/systems/agent";
import {
  fleetSessionKey,
  mapFocusTarget,
  parseFleetKey,
  sessionsIn,
  sessionsOn,
  type FleetSnapshot,
  type MapRoom,
} from "@/systems/fleet";
import {
  sessionHasUnsentInput,
  withoutSessionComposerFocus,
  type SessionListTarget,
} from "@/systems/session";
import { sessionComputerOf } from "@/systems/session/board";
import type { AllComputersSessionCatalog } from "@/systems/session/catalog";

import type { SessionListRemoval } from "../../../hooks/use-session-list-lifecycle-actions";
import {
  claimSessionBoardDrawerCycle,
  type SessionBoardDrawerCycleDirection,
} from "../../../lib/session-board-drawer-cycle";
import { useOpenSessionInDrawer } from "./use-open-session-in-drawer";
import { useSessionAgentLookup } from "./use-session-agent-lookup";
import { useSessionDrawerClose } from "./use-session-drawer-close";

export interface SessionMapDrawerInput {
  windowId: string;
  /** The session of the window, also while the drawer is closed. */
  sessionId: string | null;
  computerId: ComputerId;
  open: boolean;
  snapshot: FleetSnapshot;
  /** The room that the map shows. Previous and Next stay in it. */
  room: MapRoom | null;
  catalog: Pick<AllComputersSessionCatalog, "computers" | "sessions">;
}

const mainOf = (
  { agent_name, workspace_id }: AgentInstancePayload,
  id: string,
  computerId: ComputerId
): SessionListTarget => ({ id, agent_name, workspace_id, computerId });

/** The key that Previous or Next goes to. The order is the one of the map: place, then start. */
function steppedKey(
  snapshot: FleetSnapshot,
  room: MapRoom | null,
  current: string | null,
  direction: SessionBoardDrawerCycleDirection
): string | null {
  const inRoom = room && new Set(sessionsIn(snapshot, room).map(({ id }) => id));
  // An agent without a session has nothing to show in the drawer.
  const keys = snapshot.computers.flatMap(({ id }) =>
    sessionsOn(snapshot, id).flatMap(({ id: key }) =>
      parseFleetKey(key).kind === "session" && (!inRoom || inRoom.has(key)) ? [key] : []
    )
  );
  const at = current === null ? -1 : keys.indexOf(current);
  if (at < 0) return (direction === "next" ? keys[0] : keys.at(-1)) ?? null;
  if (keys.length < 2) return null;
  const offset = direction === "next" ? 1 : -1;
  return keys[(at + offset + keys.length) % keys.length] ?? null;
}

/**
 * The session panel beside the map. It is the drawer of the board: the route of the window holds
 * the session and the open drawer. The map gives the characters, and the focus goes back to them.
 */
export function useSessionMapDrawer({
  windowId,
  sessionId,
  computerId,
  open,
  snapshot,
  room,
  catalog,
}: SessionMapDrawerInput) {
  const locale = useLocale();
  const mapRef = useRef<HTMLDivElement | null>(null);
  const openInDrawer = useOpenSessionInDrawer(windowId, sessionId);
  const withAgent = useSessionAgentLookup();
  const { mutate: ensureMain } = useEnsureAgentMain();
  const closeDrawer = useSessionDrawerClose(windowId);
  const key = sessionId === null ? null : fleetSessionKey(computerId, sessionId);
  /** The character that the owner chose last. A slow start of an agent does not replace it. */
  const wanted = useRef<string | null>(null);
  /** The session in the drawer now. An archive or a delete reports back after renders moved on. */
  const shown = useRef<string | null>(null);

  // A character that is still starting must not open the drawer again after this.
  const close = () => {
    wanted.current = null;
    closeDrawer();
  };

  const openTarget = (chosen: string, session: SessionListTarget) =>
    withAgent(session, agentName => {
      if (wanted.current !== chosen) return;
      openInDrawer({
        sessionId: session.id,
        agentName,
        workspaceId: session.workspace_id ?? "",
        computerId: session.computerId,
      });
    });

  const openKey = (next: string) => {
    wanted.current = next;
    const ref = parseFleetKey(next);
    const owner = ref.computerId;
    const instances = catalog.computers.find(({ computer }) => computer.id === owner)?.instances;
    if (ref.kind === "session") {
      const { sessionId: id } = ref;
      const row = catalog.sessions.find(
        item => item.id === id && sessionComputerOf(item) === owner
      );
      const agent = instances?.find(({ main_session_id: mainId }) => mainId === id);
      const target = row ?? (agent && mainOf(agent, id, owner));
      if (target) openTarget(next, target);
      return;
    }
    const instance = instances?.find(({ id }) => id === ref.instanceId);
    if (!instance) return;
    ensureMain(
      { instance, computerId: owner },
      {
        onSuccess: ({ main_session_id: id }) => {
          if (id) openTarget(next, mainOf(instance, id, owner));
        },
      }
    );
  };

  const step = (direction: SessionBoardDrawerCycleDirection) => {
    const next = steppedKey(snapshot, room, key, direction);
    if (next === null) {
      notifyUser({ message: m.shell_apps_no_other_visible_session({}, { locale }), tone: "info" });
      return;
    }
    // A step is a walk over the map, so the keyboard stays where it is.
    withoutSessionComposerFocus(() => openKey(next));
  };

  // While the drawer is open, the shell's Previous/Next session shortcut steps the map.
  const cycle = useEffectEvent(step);
  useEffect(() => {
    if (!open) return undefined;
    return claimSessionBoardDrawerCycle(windowId, direction => cycle(direction));
  }, [open, windowId]);

  useEffect(() => {
    shown.current = open ? key : null;
  }, [open, key]);

  return {
    mapRef,
    close,
    step,
    openInDrawer: (target: Parameters<typeof openInDrawer>[0]) => {
      wanted.current = null;
      openInDrawer(target);
    },
    selectedKey: open ? key : null,
    /** Null: the owner left the session, with Escape or a press on free ground. */
    onOpenSession: (next: string | null) => {
      if (next !== null) {
        openKey(next);
        return;
      }
      wanted.current = null;
      // The text that the owner did not send stays on the screen.
      if (open && sessionId !== null && !sessionHasUnsentInput(sessionId, computerId)) close();
    },
    returnFocus: () =>
      mapFocusTarget(
        mapRef.current,
        snapshot.sessions.find(({ id }) => id === key)
      ),
    /** An archive or a delete takes the session of the window away, and the drawer with it. */
    onSessionRemoved: (
      session: { id: string; computerId?: ComputerId },
      action: SessionListRemoval
    ) => {
      const removed = fleetSessionKey(sessionComputerOf(session), session.id);
      if (action === "later" && removed === shown.current) close();
    },
  };
}
