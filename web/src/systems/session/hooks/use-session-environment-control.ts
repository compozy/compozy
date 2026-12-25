import { useImperativeHandle, useState, type Ref } from "react";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import type { ComputerId } from "@/lib/computer-scope";
import { useWorktreeMaterialization } from "@/systems/workspace";

import type { SessionEnvironmentControlHandle } from "../components/session-environment-control";
import { useChangeSessionWorktree } from "./use-change-session-worktree";
import { useForkSessionToWorktree } from "./use-fork-session-to-worktree";

interface UseSessionEnvironmentControlParams {
  ref?: Ref<SessionEnvironmentControlHandle>;
  sessionId: string;
  workspaceId: string;
  computerId?: ComputerId;
  currentWorktreeId: string;
}

/** Coordinates environment changes and the existing independent fork flow. */
export function useSessionEnvironmentControl({
  ref,
  sessionId,
  workspaceId,
  computerId,
  currentWorktreeId,
}: UseSessionEnvironmentControlParams) {
  const scopedComputerId = useCurrentComputerId(computerId);
  const [mode, setMode] = useState<"fork" | "bind" | null>(null);
  const change = useChangeSessionWorktree(workspaceId, sessionId, scopedComputerId);
  const [expectedWorktreeId, setExpectedWorktreeId] = useState(currentWorktreeId);
  const [target, setTarget] = useState("");
  const fork = useForkSessionToWorktree(workspaceId, sessionId, scopedComputerId);
  const materialization = useWorktreeMaterialization(workspaceId, scopedComputerId);
  const resolvedTarget = materialization.worktree?.id ?? target;

  useImperativeHandle(ref, () => ({ openFork: () => setMode("fork") }), []);

  function close() {
    setMode(null);
    setTarget("");
    fork.reset();
    materialization.cancel();
    materialization.reset();
  }

  function setOpen(open: boolean) {
    if (open) {
      setMode(current => current ?? "fork");
      return;
    }
    // The dialog is the only place that shows the progress and the refusal of a fork.
    if (!fork.isPending) close();
  }

  return {
    confirm: () => fork.mutate({ confirmed: true, worktree: resolvedTarget }, { onSuccess: close }),
    /** Why the last fork failed. */
    forkError: fork.error?.message,
    forkOpen: mode === "fork",
    bindingOpen: mode === "bind",
    bindingPending: change.isPending,
    openBinding: () => {
      change.reset();
      setExpectedWorktreeId(currentWorktreeId);
      setMode("bind");
    },
    confirmBinding: () =>
      change.mutate({ worktree: resolvedTarget, expectedWorktreeId }, { onSuccess: close }),
    selectWorkspaceRoot: () =>
      change.mutate({ worktree: "", expectedWorktreeId: currentWorktreeId }),
    isPending: fork.isPending,
    materialization,
    startNewWorktree: () => {
      setTarget("");
      materialization.start("");
    },
    open: () => setMode("fork"),
    setOpen,
    setTarget: (nextTarget: string) => {
      materialization.reset();
      setTarget(nextTarget);
    },
    target: resolvedTarget,
  };
}
