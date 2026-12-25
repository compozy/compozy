import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/workspace";
import { useState } from "react";

import { formatRelativeTime, toast, useRelativeTick } from "@compozy/ui";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import type { ComputerId } from "@/lib/computer-scope";

import type { WorktreeCommitDialog } from "../components/worktree-commit-dialog";
import type { WorktreePrDialog } from "../components/worktree-pr-dialog";
import type { WorktreeExitLadder, WorktreeExitLadderRow } from "../lib/worktree-exit-ladder";
import { currentWorktreeExitProgress } from "../lib/worktree-exit-progress";
import type { WorktreePrActionRow } from "../components/worktree-pr-action-rows";
import type { WorktreeGitStatus, WorktreeForgeStatus, WorktreePayload } from "../types";
import { useSessionPromptStaging } from "@/systems/session";

import {
  useCancelWorktreeExitAction,
  usePrepareWorktreeExitPlan,
  useRunWorktreeExitAction,
  useWorktreeStatus,
} from "./use-worktree-exit";
import { useWorktreeExitLadder } from "./use-worktree-exit-ladder";
import { useWorktrees } from "./use-worktrees";

export interface WorktreeDetailModel {
  worktree: WorktreePayload | undefined;
  /** Display title of the session bound to this worktree, when one is. */
  sessionTitle?: string;
  status: WorktreeGitStatus | undefined;
  forgeStatus: WorktreeForgeStatus | undefined;
  ladder: WorktreeExitLadder | undefined;
  state: "loading" | "ready" | "missing" | "error";
  error?: string;
  retry?: () => void;
  staleLabel?: string;
  isRunning: boolean;
  onAction: (row: WorktreeExitLadderRow) => void;
  onRemove?: () => void;
  onCleanUp?: () => void;
  commitDialog?: React.ComponentProps<typeof WorktreeCommitDialog>;
  prDialog?: React.ComponentProps<typeof WorktreePrDialog>;
  progress: ReturnType<typeof useWorktreeExitLadder>["progress"];
  onCancelProgress?: () => void;
  onDismissProgress: () => void;
  onProgressCta?: () => void;
}

interface UseWorktreeDetailContextParams {
  workspaceId: string;
  worktreeId: string;
  computerId?: ComputerId;
  enabled?: boolean;
  onRemove?: () => void;
  onCleanUp?: () => void;
  /**
   * Reports a failed PR preparation for a surface that has no inline error
   * slot. When set, the failure is reported here instead of as the model error.
   */
  onPrepareError?: (message: string) => void;
}

const COMMIT_ACTIONS = new Set(["commit", "commit_push"]);

/**
 * Assembles the worktree context from the daemon's own reads.
 *
 * Actions that need input open their dialog first; the rest run straight away.
 * Which is which comes from the plan projection, not from a local guess about
 * what each action means.
 */
export function useWorktreeDetailContext({
  workspaceId,
  worktreeId,
  computerId,
  enabled = true,
  onRemove,
  onCleanUp,
  onPrepareError,
}: UseWorktreeDetailContextParams): WorktreeDetailModel {
  const locale = useLocale();

  const scopedComputerId = useCurrentComputerId(computerId);
  const worktrees = useWorktrees(workspaceId || null, { enabled, computerId: scopedComputerId });
  const status = useWorktreeStatus(workspaceId, worktreeId, {
    enabled,
    computerId: scopedComputerId,
  });
  const exit = useWorktreeExitLadder(workspaceId, worktreeId, {
    enabled,
    computerId: scopedComputerId,
  });
  const run = useRunWorktreeExitAction(workspaceId, worktreeId, scopedComputerId);
  const prepare = usePrepareWorktreeExitPlan(workspaceId, worktreeId, scopedComputerId);
  const cancel = useCancelWorktreeExitAction(workspaceId, worktreeId, scopedComputerId);
  const staging = useSessionPromptStaging({
    workspaceId,
    worktreeId,
    enabled,
    computerId: scopedComputerId,
  });
  const [dialog, setDialog] = useState<"commit" | "pr" | null>(null);

  function openDialog(next: "commit" | "pr") {
    if (run.isError) run.reset();
    setDialog(next);
  }

  function onAction(row: WorktreeExitLadderRow) {
    if (row.action === "open_pr") {
      if (prepare.isPending) return;
      prepare.mutate(undefined, {
        onSuccess: () => openDialog("pr"),
        onError: error =>
          onPrepareError?.(
            error instanceof Error && error.message
              ? error.message
              : m.workspace_couldnt_prepare_the_pull_request({}, { locale })
          ),
      });
      return;
    }
    if (row.opensURL && row.url) {
      window.open(row.url, "_blank", "noreferrer");
      return;
    }
    if (COMMIT_ACTIONS.has(row.action)) return openDialog("commit");
    // No dialog shows the refusal of these actions, and the stream carries none.
    run.mutate(
      { action: row.action },
      {
        onError: error =>
          toast.error(error.message || m.workspace_failed_to_start_the_exit_action({}, { locale })),
      }
    );
  }

  const ladder = exit.ladder;
  const worktree = worktrees.data?.worktrees.find(entry => entry.id === worktreeId);
  const progress = currentWorktreeExitProgress(exit.progress, run.data);
  const progressRunning = progress?.status === "running";
  // A later operation of another client can replace the progress of the operation started here.
  const waitingForProgress =
    run.data !== undefined && !exit.announcedOperationIDs.includes(run.data);
  const progressOperationID = progressRunning ? progress.operationID : undefined;
  const progressCtaRow = ladder?.rows.find(row => row.action === progress?.cta?.action);
  const onProgressCta =
    progress?.cta?.action === "remove"
      ? onCleanUp
      : progressCtaRow
        ? () => onAction(progressCtaRow)
        : undefined;
  const forgeFetchedAt = status.data?.forge?.fetched_at;
  const now = useRelativeTick(forgeFetchedAt ?? "");
  const staleLabel =
    ladder?.cleanup.stale && forgeFetchedAt
      ? formatRelativeTime(forgeFetchedAt, now, locale)
      : undefined;
  const prepareError = onPrepareError ? null : prepare.error;
  const detailError = worktrees.error ?? status.error ?? exit.error ?? prepareError;
  const detailLoading = worktrees.isPending || status.isPending || exit.isLoading;
  const state: WorktreeDetailModel["state"] = detailError
    ? "error"
    : detailLoading
      ? "loading"
      : worktree
        ? "ready"
        : "missing";
  const refusal = run.error
    ? run.error.message || m.workspace_failed_to_start_the_exit_action({}, { locale })
    : undefined;
  const retry = () => {
    prepare.reset();
    void worktrees.refetch();
    void status.refetch();
    exit.refetch();
  };

  return {
    worktree,
    state,
    error: detailError instanceof Error ? detailError.message : undefined,
    retry,
    sessionTitle: staging.session?.name ?? staging.session?.id,
    status: status.data?.status,
    forgeStatus: status.data?.forge ?? undefined,
    ladder,
    staleLabel,
    isRunning: prepare.isPending || run.isPending || waitingForProgress || progressRunning,
    onAction,
    onRemove,
    onCleanUp,
    progress,
    onCancelProgress:
      progressOperationID && !cancel.isPending
        ? () =>
            cancel.mutate(progressOperationID, {
              onError: error =>
                toast.error(
                  error.message || m.workspace_failed_to_cancel_the_exit_action({}, { locale })
                ),
            })
        : undefined,
    onDismissProgress: () => {
      exit.dismissProgress();
      run.reset();
    },
    onProgressCta,
    commitDialog:
      dialog === "commit" && ladder && worktree
        ? {
            open: true,
            onOpenChange: open => {
              // The typed message lives in the dialog, so it stays until the daemon answers.
              if (run.isPending) return;
              setDialog(open ? "commit" : null);
              if (!open) staging.reset();
            },
            worktreeName: worktree.name,
            branch: status.data?.status.branch ?? undefined,
            scope: ladder.commitScope,
            actions: ladder.rows.filter(row => COMMIT_ACTIONS.has(row.action)),
            blockedReason: ladder.rows.find(row => row.action === "commit")?.blockedReason,
            isSubmitting: run.isPending,
            error: refusal,
            onStagePrompt: staging.stagePrompt,
            onStartSession: staging.startSession,
            promptStaged: staging.staged,
            onCommit: (row, message) => {
              run.mutate(
                { action: row.action, ...(message.trim() ? { message } : {}) },
                {
                  onSuccess: () => {
                    staging.reset();
                    setDialog(null);
                  },
                }
              );
            },
          }
        : undefined,
    prDialog:
      dialog === "pr" && ladder && worktree
        ? {
            open: true,
            onOpenChange: open => {
              if (run.isPending) return;
              setDialog(open ? "pr" : null);
            },
            worktreeName: worktree.name,
            branch: status.data?.status.branch ?? undefined,
            ladder,
            prefill: exit.plan?.pr_prefill ?? undefined,
            submittingKey: run.isPending ? (run.variables.draft ? "draft" : "create") : undefined,
            error: refusal,
            onSubmit: (row: WorktreePrActionRow, fields) => {
              if (row.url) {
                window.open(row.url, "_blank", "noreferrer");
                setDialog(null);
                return;
              }
              run.mutate(
                {
                  action: "open_pr",
                  draft: row.key === "draft",
                  ...(fields.title.trim() ? { title: fields.title } : {}),
                  ...(fields.body.trim() ? { body: fields.body } : {}),
                  ...(ladder.base ? { base: ladder.base } : {}),
                },
                { onSuccess: () => setDialog(null) }
              );
            },
          }
        : undefined,
  };
}
