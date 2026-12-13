import { computerQueryKey, LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";
import { hashKey, queryOptions, type QueryClient, type QueryState } from "@tanstack/react-query";

import {
  fetchSessionMove,
  previewSessionMove,
  resolveSessionMoveChain,
  type SessionMovePreflightResponse,
  type SessionMoveStatusResponse,
} from "../adapters/session-move-api";
import { fetchReleaseCheckoutPreview } from "../adapters/session-release-checkout-api";
import { sessionKeys } from "./query-keys";

/**
 * Session move reads. The controller (this client's daemon) runs every move, so the preflight and
 * the move record key under the local scope. The source computer is a key segment, because the
 * same session id on two computers is two sessions. The release preview reads from the computer
 * that keeps the worktree and keys under that computer.
 */
export const sessionMoveKeys = {
  all: computerQueryKey(LOCAL_COMPUTER_ID, "session-moves"),
  preflight: (sourceComputer: ComputerId, sessionId: string) =>
    [...sessionMoveKeys.all, "preflight", sourceComputer, sessionId] as const,
  targetPreflight: (
    sourceComputer: ComputerId,
    sessionId: string,
    targetComputer: string,
    profileId: string
  ) =>
    [
      ...sessionMoveKeys.preflight(sourceComputer, sessionId),
      "target",
      targetComputer,
      profileId,
    ] as const,
  chains: () => [...sessionMoveKeys.all, "chain"] as const,
  chain: (sourceComputer: ComputerId, sessionId: string) =>
    [...sessionMoveKeys.chains(), sourceComputer, sessionId] as const,
  status: (moveId: string) => [...sessionMoveKeys.all, "status", moveId] as const,
  releasePreview: (computerId: ComputerId, sessionId: string) =>
    [...computerQueryKey(computerId, "session-moves"), "release-preview", sessionId] as const,
};

const SOURCE_TERMINAL_PHASES: ReadonlySet<string> = new Set(["moved", "aborted", "active"]);

/** A move record that no longer changes: moved, aborted, or active on the target. */
export function isSessionMoveSettled(phase: string | null | undefined): boolean {
  return phase !== null && phase !== undefined && SOURCE_TERMINAL_PHASES.has(phase);
}

/** How often the open dialog rereads the move while it runs (`session.move.progress` is ≥ 2 s). */
export const SESSION_MOVE_STATUS_POLL_MS = 1_000;

// Either preflight can observe a queued message. Stop refreshing once it drains.
function queuedInputInterval(state: QueryState<SessionMovePreflightResponse>) {
  return state.status === "success" && state.data?.refusal?.code === "move_queued_input"
    ? 3_000
    : false;
}

/**
 * The dialog's facts for one session (`POST /api/session-moves/preflight`). It changes nothing on
 * the source, so it reads like a query. Each open of the dialog reads it fresh.
 */
export function sessionMovePreflightOptions(
  sourceComputer: ComputerId,
  sessionId: string,
  enabled = true
) {
  return queryOptions({
    queryKey: sessionMoveKeys.preflight(sourceComputer, sessionId),
    queryFn: ({ signal }) =>
      previewSessionMove(
        {
          source: { computer: sourceComputer, session_id: sessionId },
          target: { computer: "" },
        },
        signal
      ),
    enabled: enabled && sessionId !== "",
    staleTime: 0,
    gcTime: 0,
    retry: false,
    refetchInterval: query => queuedInputInterval(query.state),
    refetchOnWindowFocus: false,
  });
}

/**
 * One target's facts for the profile the operator chose (C3): the same preflight, named to that
 * computer and profile. The start request then sends the profile this read resolved.
 */
export function sessionMoveTargetPreflightOptions(
  sourceComputer: ComputerId,
  sessionId: string,
  targetComputer: string,
  profileId: string,
  enabled = true
) {
  return queryOptions({
    queryKey: sessionMoveKeys.targetPreflight(sourceComputer, sessionId, targetComputer, profileId),
    queryFn: ({ signal }) =>
      previewSessionMove(
        {
          source: { computer: sourceComputer, session_id: sessionId },
          target: { computer: targetComputer, profile: profileId },
        },
        signal
      ),
    enabled: enabled && sessionId !== "" && targetComputer !== "" && profileId !== "",
    staleTime: 0,
    gcTime: 0,
    retry: false,
    refetchInterval: query => queuedInputInterval(query.state),
    refetchOnWindowFocus: false,
  });
}

/** The move record while the dialog follows it; the poll stops once the move settles. */
export function sessionMoveStatusOptions(moveId: string | null) {
  return queryOptions({
    queryKey: sessionMoveKeys.status(moveId ?? ""),
    queryFn: ({ signal }) => fetchSessionMove(moveId ?? "", signal),
    enabled: moveId !== null && moveId !== "",
    retry: 1,
    refetchOnWindowFocus: false,
    refetchInterval: query =>
      isSessionMoveSettled(query.state.data?.phase) ? false : SESSION_MOVE_STATUS_POLL_MS,
  });
}

/**
 * Where a moved copy's session is now (C2): the controller follows the chain from this copy. The
 * banner reads it each time it shows, every move event this client sees rereads it, and "Open on"
 * resolves it again at the click, so a later hop is never stale.
 */
export function sessionMoveChainOptions(
  sourceComputer: ComputerId,
  sessionId: string,
  enabled = true
) {
  return queryOptions({
    queryKey: sessionMoveKeys.chain(sourceComputer, sessionId),
    queryFn: ({ signal }) => resolveSessionMoveChain(sourceComputer, sessionId, signal),
    enabled: enabled && sessionId !== "",
    staleTime: 0,
    retry: false,
    refetchOnWindowFocus: false,
  });
}

/** A window follows the destination once, using the same status record as its progress view. */
export function subscribeSessionMoveArrival(
  queryClient: QueryClient,
  moveId: string,
  onArrival: (move: SessionMoveStatusResponse) => void
): () => void {
  const queryKey = sessionMoveKeys.status(moveId);
  const queryHash = hashKey(queryKey);
  let arrived = false;
  const checkArrival = () => {
    if (arrived) return;
    const move = queryClient.getQueryData<SessionMoveStatusResponse>(queryKey);
    if (move?.phase !== "moved" && move?.phase !== "active") return;
    arrived = true;
    onArrival(move);
  };
  const unsubscribe = queryClient.getQueryCache().subscribe(event => {
    if (event.type === "updated" && event.query.queryHash === queryHash) checkArrival();
  });
  checkArrival();
  return unsubscribe;
}

/** The kept worktree's removal preview (`_uiux.md` S10). Each open reads it fresh. */
export function sessionReleasePreviewOptions(
  computerId: ComputerId,
  sessionId: string,
  enabled = true
) {
  return queryOptions({
    queryKey: sessionMoveKeys.releasePreview(computerId, sessionId),
    queryFn: ({ signal }) => fetchReleaseCheckoutPreview(sessionId, computerId, signal),
    enabled: enabled && sessionId !== "",
    staleTime: 0,
    gcTime: 0,
    retry: false,
    refetchOnWindowFocus: false,
  });
}

export interface SessionMoveSide {
  computerId: ComputerId;
  sessionId: string;
  /** Empty when this client does not know the session's workspace on that computer. */
  workspaceId?: string;
}

/**
 * A move that reached `moved` changed sessions on two computers: the source copy is archived and
 * sealed, the target copy is active. Both computers' session reads and catalogs reread (UT-061).
 */
export function invalidateSessionMoveQueries(
  queryClient: QueryClient,
  source: SessionMoveSide,
  target: SessionMoveSide | null
): Promise<void> {
  const reads = [source, ...(target && target.sessionId ? [target] : [])].flatMap(side => {
    const keys = sessionKeys.forComputer(side.computerId);
    const workspaceId = side.workspaceId?.trim() ?? "";
    return [
      keys.byIdRoot(side.sessionId),
      ...(workspaceId ? [keys.detail(workspaceId, side.sessionId)] : []),
      keys.lists(),
    ];
  });
  return Promise.all(reads.map(queryKey => queryClient.invalidateQueries({ queryKey }))).then(
    () => undefined
  );
}
