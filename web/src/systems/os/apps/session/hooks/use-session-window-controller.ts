import * as m from "@compozy/i18n/messages/shell_apps";
import { useLocale } from "@compozy/i18n/react";
import { toast } from "@compozy/ui";
import { useEffect, useState } from "react";
import { isRemoteComputerId } from "@/lib/computer-scope";
import {
  computerCanOperateSessions,
  useComputers,
  type ComputerPayload,
} from "@/systems/computers";

import { useProfileReadScope } from "@/systems/profiles";
import {
  sessionAgentMovedAway,
  sessionMoveIsSealed,
  useSessionArchivePending,
  useSessionDeletedByOperator,
  useSessionDeletionPending,
  useSessionPresence,
} from "@/systems/session";
import { useWindowDataWorkspace } from "@/systems/workspace";

import { useOsShell } from "../../../hooks/use-os-shell";
import { sessionWindowInstanceKey } from "../../../lib/session-window-identity";
import { useSessionWindowResolution } from "./use-session-window-resolution";
import { useSessionWindowRuntime } from "./use-session-window-runtime";

/** Resolves the session window identity and retires it once its session is confirmed gone. */
export function useSessionWindowController(windowId: string) {
  const { aggregate } = useProfileReadScope();
  // The window's own scope (its binding, else its partition): a session of
  // another scope is hidden here; a catalog window on All projects hides none.
  const focusedScope = focusedWindowScope(useWindowDataWorkspace());
  const { computerId, focused, liveTailEnabled, presenceEnabled, sessionId, agentName } =
    useSessionWindowRuntime(windowId);
  const deletionPending = useSessionDeletionPending(sessionId, computerId);
  const archivePending = useSessionArchivePending(windowId);
  const deletedByOperator = useSessionDeletedByOperator(sessionId, computerId);
  const mayReadSession = !deletedByOperator && !deletionPending;
  const resolution = useSessionWindowResolution({
    computerId,
    sessionId,
    focusedScope,
    enabled: sessionId !== null && mayReadSession,
    liveTailEnabled: liveTailEnabled && mayReadSession,
  });
  const remote = isRemoteComputerId(computerId);
  const instanceKey = sessionId === null ? null : sessionWindowInstanceKey(sessionId, computerId);
  const remotelyGone = sessionRemotelyGone(sessionId, resolution, aggregate || remote);
  const archivedWhileOpen = useSessionArchivedWhileOpen(
    sessionId,
    instanceKey,
    resolution,
    archivePending
  );
  const deletedLocally = deletedByOperator || remotelyGone;
  const effectiveLiveTailEnabled =
    liveTailEnabled && !deletionPending && !deletedLocally && !resolution.crossesWorkspace;
  const { computers } = useComputers({ enabled: remote, passive: true });
  useSessionPresence(
    resolution.workspaceId,
    sessionId,
    sessionPresenceAllowed(resolution, { deletedLocally, deletionPending, presenceEnabled }) &&
      computerCanReportPresence(computers, computerId, remote),
    ...(remote ? ([computerId] as const) : [])
  );
  // A document's project lens cannot remove a valid shared window. Only a confirmed
  // missing session, one this client deleted, or one archived while open retires it;
  // scope mismatches render a local notice.
  useRetireSessionWindow(windowId, instanceKey, {
    deletionPending,
    deletedLocally,
    archivedWhileOpen,
    deletedByOperator,
  });

  return {
    ...resolution,
    agentName,
    computerId,
    deletedLocally,
    effectiveLiveTailEnabled,
    focused,
    liveTailEnabled,
    sessionId,
  };
}

type SessionWindowResolution = ReturnType<typeof useSessionWindowResolution>;

function focusedWindowScope(windowScope: ReturnType<typeof useWindowDataWorkspace>) {
  return windowScope === null || windowScope.kind === "all" ? null : windowScope;
}

function sessionRemotelyGone(
  sessionId: string | null,
  resolution: SessionWindowResolution,
  aggregate: boolean
): boolean {
  if (sessionId === null || !resolution.scopedMiss) return false;
  return aggregate || resolution.foreign.status === "missing";
}

function sessionPresenceAllowed(
  resolution: SessionWindowResolution,
  state: { deletedLocally: boolean; deletionPending: boolean; presenceEnabled: boolean }
) {
  if (!state.presenceEnabled || state.deletionPending || state.deletedLocally) return false;
  if (resolution.session === undefined || resolution.scopedMiss) return false;
  return !resolution.crossesWorkspace && resolution.foreign.status !== "loading";
}

function computerCanReportPresence(
  computers: readonly ComputerPayload[],
  computerId: string,
  remote: boolean
): boolean {
  if (!remote) return true;
  const computer = computers.find(row => row.id === computerId);
  return computer?.status === "connected" && computerCanOperateSessions(computer.scopes, false);
}

/**
 * True once the session this window showed unarchived turns archived, from any surface: the
 * catalog stream rereads the detail for a CLI or native-tool archive too. Only the transition
 * counts, so an archived session opened on purpose stays. A read in flight proves nothing: the
 * cache of a session archived earlier still says unarchived until its refetch lands. A copy that
 * a move sealed and archived stays open (`_uiux.md` S5, S8).
 */
function useSessionArchivedWhileOpen(
  sessionId: string | null,
  instanceKey: string | null,
  { shownSession, isFetching }: Pick<SessionWindowResolution, "shownSession" | "isFetching">,
  archivePending: boolean
): boolean {
  const [seenUnarchivedId, setSeenUnarchivedId] = useState<string | null>(null);
  const shown = shownSession?.id === sessionId ? shownSession : undefined;
  const seenUnarchived = shown?.archived_at === null && !isFetching;
  const next = seenUnarchived || seenUnarchivedId === instanceKey ? instanceKey : null;
  if (next !== seenUnarchivedId) setSeenUnarchivedId(next);
  // A move archives its sealed source copy: the window keeps it readable and follows the move.
  // An always-on agent that moved away also leaves its archived main session readable here.
  const sealedByMove =
    shown !== undefined &&
    (sessionMoveIsSealed(shown.computer_move) || sessionAgentMovedAway(shown));
  return (
    !archivePending &&
    next !== null &&
    shown !== undefined &&
    shown.archived_at !== null &&
    !sealedByMove
  );
}

function useRetireSessionWindow(
  windowId: string,
  sessionId: string | null,
  state: {
    deletionPending: boolean;
    deletedLocally: boolean;
    archivedWhileOpen: boolean;
    deletedByOperator: boolean;
  }
) {
  const locale = useLocale();
  const { coordinator } = useOsShell();
  const retire =
    sessionId !== null &&
    !state.deletionPending &&
    (state.deletedLocally || state.archivedWhileOpen);
  // A refused retarget can leave the window open after a delete. Retire it
  // without a missing-session alert, as with a session archived while open.
  const announce = !state.deletedByOperator && !state.archivedWhileOpen;
  useEffect(() => {
    if (!retire || sessionId === null) return;
    if (announce) toast.error(m.shell_apps_session_not_found({}, { locale }));
    // The shell may retarget before this effect runs; retire only the session we resolved.
    void coordinator.userRetireSession(windowId, sessionId);
  }, [locale, announce, coordinator, retire, sessionId, windowId]);
}
