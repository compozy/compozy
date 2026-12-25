import { useState } from "react";

import type { ComputerId } from "@/lib/computer-scope";
import type {
  DiscoveredWorktreePayload,
  WorktreeNestEntry,
  WorktreePayload,
  WorktreeRemovalBatch,
} from "@/systems/workspace";

interface DiscoveredTarget {
  workspaceId: string;
  discovered: DiscoveredWorktreePayload;
}

interface WorktreeTarget {
  workspaceId: string;
  worktree: WorktreePayload;
  computerId?: ComputerId;
}

interface WorktreeContextTarget extends WorktreeTarget {
  /** Grows on each request, so a second request opens details that the operator closed. */
  request: number;
}

export interface WorktreeDialogTargets {
  removalBatch: WorktreeRemovalBatch | null;
  requestRemoveBatch: (batch: WorktreeRemovalBatch) => void;
  closeRemoveBatch: () => void;
  adoptTarget: DiscoveredTarget | null;
  removeTarget: WorktreeTarget | null;
  missingTarget: WorktreeTarget | null;
  /** The worktree whose context (status + assisted exit) is open. */
  contextTarget: WorktreeContextTarget | null;
  /**
   * Selecting a discovered row opens the adoption confirm instead of scoping to
   * it — adoption is a consent moment, not a side effect of selection.
   */
  requestAdopt: (workspaceId: string, entry: WorktreeNestEntry) => boolean;
  requestRemove: (workspaceId: string, entry: WorktreeNestEntry) => void;
  requestResolveMissing: (workspaceId: string, entry: WorktreeNestEntry) => void;
  requestContext: (workspaceId: string, entry: WorktreeNestEntry) => void;
  requestResolveMissingWorktree: (
    workspaceId: string,
    worktree: WorktreePayload,
    computerId?: ComputerId
  ) => void;
  requestContextWorktree: (
    workspaceId: string,
    worktree: WorktreePayload,
    computerId?: ComputerId
  ) => void;
  requestContextCleanup: () => void;
  closeAdopt: () => void;
  closeRemove: () => void;
  closeMissing: () => void;
  closeContext: () => void;
}

/** Which worktree lifecycle dialog the shell currently has open, if any. */
export function useWorktreeDialogTargets(): WorktreeDialogTargets {
  const [removalBatch, setRemovalBatch] = useState<WorktreeRemovalBatch | null>(null);
  const [adoptTarget, setAdoptTarget] = useState<DiscoveredTarget | null>(null);
  const [removeTarget, setRemoveTarget] = useState<WorktreeTarget | null>(null);
  const [missingTarget, setMissingTarget] = useState<WorktreeTarget | null>(null);
  const [contextTarget, setContextTarget] = useState<WorktreeContextTarget | null>(null);
  const openContext = (target: WorktreeTarget) =>
    setContextTarget(current => ({ ...target, request: (current?.request ?? 0) + 1 }));

  return {
    removalBatch,
    requestRemoveBatch: setRemovalBatch,
    closeRemoveBatch: () => setRemovalBatch(null),
    adoptTarget,
    removeTarget,
    missingTarget,
    contextTarget,
    /** Returns true when the selection was consumed by the adoption gesture. */
    requestAdopt: (workspaceId, entry) => {
      if (entry.kind !== "discovered" || !entry.discovered) return false;
      setAdoptTarget({ workspaceId, discovered: entry.discovered });
      return true;
    },
    requestRemove: (workspaceId, entry) => {
      if (entry.worktree) setRemoveTarget({ workspaceId, worktree: entry.worktree });
      // A discovered checkout has no record; the batch flow removes it by its
      // Git path with the same refusal and force escalation.
      else if (entry.discovered) {
        setRemovalBatch({ workspaceId, worktrees: [], discovered: [entry.discovered] });
      }
    },
    requestResolveMissing: (workspaceId, entry) => {
      if (entry.worktree) setMissingTarget({ workspaceId, worktree: entry.worktree });
    },
    requestContext: (workspaceId, entry) => {
      // Only an adopted, ready worktree has a status to read or an exit to run.
      if (entry.worktree?.state === "ready") {
        openContext({ workspaceId, worktree: entry.worktree });
      }
    },
    requestResolveMissingWorktree: (workspaceId, worktree, computerId) => {
      setMissingTarget({ workspaceId, worktree, ...(computerId ? { computerId } : {}) });
    },
    requestContextWorktree: (workspaceId, worktree, computerId) => {
      if (worktree.state === "ready") {
        openContext({ workspaceId, worktree, ...(computerId ? { computerId } : {}) });
      }
    },
    requestContextCleanup: () => {
      if (!contextTarget) return;
      setRemoveTarget(contextTarget);
      setContextTarget(null);
    },
    closeAdopt: () => setAdoptTarget(null),
    closeRemove: () => setRemoveTarget(null),
    closeMissing: () => setMissingTarget(null),
    closeContext: () => setContextTarget(null),
  };
}
