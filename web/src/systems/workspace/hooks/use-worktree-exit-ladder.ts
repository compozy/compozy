import { useLocale } from "@compozy/i18n/react";
import { useEffect, useState } from "react";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import type { ComputerId } from "@/lib/computer-scope";

import { toWorktreeExitLadder, type WorktreeExitLadder } from "../lib/worktree-exit-ladder";
import {
  observeWorktreeExit,
  reduceWorktreeExitEvent,
  WORKTREE_EXIT_OBSERVE_MS,
  type WorktreeExitProgress,
} from "../lib/worktree-exit-progress";
import type { WorktreeExitEventName, WorktreeExitEventPayload } from "../lib/worktree-events";
import type { WorktreeExitPlanPayload } from "../types";
import { useWorktreeExitPlan } from "./use-worktree-exit";
import { useWorktreeStream, type WorktreeEventSourceFactory } from "./use-worktree-stream";
import type { WorktreeStreamStatus } from "./worktree-stream-store";

export interface UseWorktreeExitLadderOptions {
  enabled?: boolean;
  computerId?: ComputerId;
  eventSourceFactory?: WorktreeEventSourceFactory;
}

export interface WorktreeExitLadderModel {
  /** The payload as returned, for callers that need fields the ladder does not project. */
  plan?: WorktreeExitPlanPayload;
  /** Undefined until the plan loads; the control renders nothing rather than guessing. */
  ladder?: WorktreeExitLadder;
  isLoading: boolean;
  error: Error | null;
  /**
   * The last operation of the stream. It can come from the replayed history, so a surface reports
   * it through `currentWorktreeExitProgress`. Terminal states stay until dismissed.
   */
  progress?: WorktreeExitProgress;
  /** Every operation that the stream announced since the last dismissal, not only the last one. */
  announcedOperationIDs: readonly string[];
  streamStatus: WorktreeStreamStatus;
  dismissProgress: () => void;
  refetch: () => void;
}

/** The folded operation and the worktree that it belongs to. */
interface TrackedExit {
  scope: string;
  progress?: WorktreeExitProgress;
  announcedOperationIDs: readonly string[];
}

const UNTRACKED_EXIT: TrackedExit = { scope: "", announcedOperationIDs: [] };

function foldExitEvent(
  tracked: TrackedExit,
  scope: string,
  name: WorktreeExitEventName,
  payload: WorktreeExitEventPayload
): TrackedExit {
  const { progress: current, announcedOperationIDs } =
    tracked.scope === scope ? tracked : UNTRACKED_EXIT;
  const progress = reduceWorktreeExitEvent(current, name, payload);
  if (!progress || progress === current) return tracked;
  return {
    scope,
    progress,
    announcedOperationIDs: announcedOperationIDs.includes(progress.operationID)
      ? announcedOperationIDs
      : [...announcedOperationIDs, progress.operationID],
  };
}

/**
 * Renders the daemon's exit ladder and follows the operation it starts.
 *
 * Every decision on screen — which action is primary, which rows are blocked and
 * why — comes from `GET .../exit`. This hook adds no logic of its own beyond
 * folding stream frames into a progress model.
 */
export function useWorktreeExitLadder(
  workspaceID: string,
  worktreeID: string,
  { enabled = true, computerId, eventSourceFactory }: UseWorktreeExitLadderOptions = {}
): WorktreeExitLadderModel {
  const scopedComputerId = useCurrentComputerId(computerId);
  const plan = useWorktreeExitPlan(workspaceID, worktreeID, {
    enabled,
    computerId: scopedComputerId,
  });
  const [tracked, setTracked] = useState<TrackedExit>(UNTRACKED_EXIT);
  // The operation of one worktree must never report beside the details of another one.
  const scope = JSON.stringify([scopedComputerId, workspaceID, worktreeID]);
  const { progress, announcedOperationIDs } = tracked.scope === scope ? tracked : UNTRACKED_EXIT;
  const unobservedID =
    progress?.status === "running" && !progress.observed ? progress.operationID : undefined;

  useEffect(() => {
    if (unobservedID === undefined) return undefined;
    const timer = setTimeout(() => {
      setTracked(current => ({
        ...current,
        progress: observeWorktreeExit(current.progress, unobservedID),
      }));
    }, WORKTREE_EXIT_OBSERVE_MS);
    return () => clearTimeout(timer);
  }, [unobservedID]);

  const handleExitEvent = (name: WorktreeExitEventName, payload: WorktreeExitEventPayload) => {
    setTracked(current => foldExitEvent(current, scope, name, payload));
  };

  const streamStatus = useWorktreeStream(workspaceID, worktreeID, {
    enabled,
    computerId: scopedComputerId,
    onExitEvent: handleExitEvent,
    eventSourceFactory,
  });

  const locale = useLocale();
  const ladder = plan.data ? toWorktreeExitLadder(plan.data, locale) : undefined;

  return {
    plan: plan.data,
    ladder,
    isLoading: plan.isPending,
    error: plan.error,
    progress,
    announcedOperationIDs,
    streamStatus,
    dismissProgress: () => setTracked(UNTRACKED_EXIT),
    refetch: () => {
      void plan.refetch();
    },
  };
}
