import { type Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/shell";
import { useState } from "react";

import { isSessionRunning, useSessions } from "@/systems/session";
import {
  decodeWorktreeRefusal,
  describeBranchOutcome,
  selectWorktreeForScope,
  useAdoptWorktree,
  useDismissWorktree,
  useWorktreeDetailContext,
  WorktreeDetailDialog,
  WorktreeExitProgressSurface,
  useRemoveWorktree,
  useWorktreeCreateDialog,
  WorktreeAdoptDialog,
  WorktreeCreateDialog,
  WorktreeMissingResolutionDialog,
  WorktreeRemoveDialog,
  type DiscoveredWorktreePayload,
  type WorktreePayload,
  type WorktreesResponse,
} from "@/systems/workspace";

import { useOsShell } from "../hooks/use-os-shell";

function finishWorktreeSelection(
  scopeId: string,
  workspaceId: string,
  worktree: WorktreePayload,
  close: () => void
): void {
  selectWorktreeForScope(scopeId, workspaceId, worktree.id);
  close();
}

/**
 * Worktree lifecycle dialog boundaries for the desktop shell.
 *
 * Each mirrors `WorkspaceSetupDialogBoundary`: the domain hook runs in exactly
 * one place and only while its dialog is mounted, so a closed dialog holds no
 * mutation state. They live here rather than in `desktop-shell.tsx` so the shell
 * stays a composition root instead of also owning worktree lifecycle wiring.
 */

export function WorktreeCreateDialogBoundary({
  workspaceId,
  workspaceName,
  listing,
  scopeId,
  onOpenChange,
}: {
  workspaceId: string;
  workspaceName: string;
  listing: WorktreesResponse | undefined;
  scopeId: string;
  onOpenChange: (open: boolean) => void;
}) {
  const [suggestion] = useState(randomWorktreeName);
  const model = useWorktreeCreateDialog(workspaceId, listing, {
    generatedName: suggestWorktreeName(listing, suggestion),
    onCreated: worktree =>
      finishWorktreeSelection(scopeId, workspaceId, worktree, () => onOpenChange(false)),
  });
  return (
    <WorktreeCreateDialog
      open
      finalFocus={() => document.querySelector<HTMLElement>('[data-slot="os-menubar-workspace"]')}
      onOpenChange={onOpenChange}
      workspaceName={workspaceName}
      model={model}
      onSelectHoldingWorktree={worktreeId =>
        selectWorktreeForScope(scopeId, workspaceId, worktreeId)
      }
    />
  );
}

/**
 * Two-step removal. The force escalation is local state so the doorway must be
 * crossed deliberately; the refusal itself always comes from the daemon.
 */
export function WorktreeRemoveDialogBoundary({
  workspaceId,
  worktree,
  onClose,
}: {
  workspaceId: string;
  worktree: WorktreePayload;
  onClose: () => void;
}) {
  const locale = useLocale();

  const remove = useRemoveWorktree(workspaceId, worktree.profile_name);
  const [forceRequested, setForceRequested] = useState(false);
  const [deleteBranch, setDeleteBranch] = useState(false);
  const sessions = useSessions(workspaceId, { filters: { worktree: worktree.id } });
  const { coordinator } = useOsShell();
  const boundSessions = sessions.data ?? [];
  const running = boundSessions.filter(isSessionRunning).length;
  const firstSession = boundSessions[0] ?? null;
  const refusal = decodeWorktreeRefusal(remove.error, locale);
  // The refusal that opened the force step is answered there; it is no failure of the force try.
  const failure = remove.isError && remove.variables.force === forceRequested ? remove.error : null;

  return (
    <WorktreeRemoveDialog
      open
      onOpenChange={open => {
        if (!open) onClose();
      }}
      worktree={worktree}
      refusal={refusal}
      error={failure ? (refusal?.message ?? failure.message) : null}
      forceRequested={forceRequested}
      onRequestForce={() => setForceRequested(true)}
      boundSessions={{ running, idle: boundSessions.length - running }}
      isRemoving={remove.isPending}
      deleteBranch={deleteBranch}
      onDeleteBranchChange={setDeleteBranch}
      onConfirm={(force, confirmSubmodules) =>
        remove.mutate(
          {
            worktreeID: worktree.id,
            force,
            deleteBranch: confirmSubmodules ? false : deleteBranch,
            ...(confirmSubmodules ? { confirmSubmodules: true } : {}),
          },
          { onSuccess: onClose }
        )
      }
      onOpenSession={
        firstSession
          ? () => {
              void coordinator.userOpen({
                app: "session",
                instanceKey: firstSession.id,
                route: {
                  pathname: `/agents/${encodeURIComponent(firstSession.agent_name)}/sessions/${encodeURIComponent(firstSession.id)}`,
                  search: {},
                },
              });
              onClose();
            }
          : undefined
      }
    />
  );
}

/** Missing resolution: dismiss the record, or restore it through adoption. */
/**
 * The worktree context: status, the daemon's exit ladder, and its dialogs. It is
 * the only mount point for the exit control — the session header carries the
 * binding chip alone.
 */
export function WorktreeContextDialogBoundary({
  workspaceId,
  worktree,
  request,
  onClose,
  onCleanUp,
}: {
  workspaceId: string;
  worktree: WorktreePayload;
  /** Changes on each request for these details; a new value opens them again. */
  request: number;
  onClose: () => void;
  onCleanUp: () => void;
}) {
  const model = useWorktreeDetailContext({
    workspaceId,
    worktreeId: worktree.id,
    onCleanUp,
  });
  // The boundary stays mounted behind a progress report, so the close belongs to one request.
  const [closedRequest, setClosedRequest] = useState<number | null>(null);
  const open = closedRequest !== request;
  const progressModel = {
    ...model,
    onDismissProgress: () => {
      model.onDismissProgress();
      if (!open) onClose();
    },
  };

  return (
    <>
      <WorktreeDetailDialog
        model={model}
        onOpenChange={nextOpen => {
          if (nextOpen) return setClosedRequest(null);
          if (model.isRunning && !model.progress) return;
          if (model.progress) return setClosedRequest(request);
          onClose();
        }}
        open={open}
      />
      <WorktreeExitProgressSurface model={progressModel} />
    </>
  );
}

/** Keeps dismissal and Git-validated restoration bound to the selected record owner. */
export function WorktreeMissingDialogBoundary({
  workspaceId,
  worktree,
  onClose,
}: {
  workspaceId: string;
  worktree: WorktreePayload;
  onClose: () => void;
}) {
  const locale = useLocale();

  const dismiss = useDismissWorktree(workspaceId, worktree.profile_name);
  const restore = useAdoptWorktree(workspaceId, worktree.profile_name);
  const [deleteBranch, setDeleteBranch] = useState(false);

  return (
    <WorktreeMissingResolutionDialog
      open
      onOpenChange={open => {
        if (!open) onClose();
      }}
      worktree={worktree}
      outcome={
        dismiss.isSuccess
          ? dismiss.data
            ? `${WORKTREE_DISMISS_RECORD_OUTCOME(locale)} ${describeBranchOutcome(dismiss.data, locale)}`
            : WORKTREE_DISMISS_OUTCOME(locale)
          : null
      }
      refusal={decodeWorktreeRefusal(dismiss.error ?? restore.error, locale)}
      error={(dismiss.error ?? restore.error)?.message}
      isPending={dismiss.isPending || restore.isPending}
      deleteBranch={deleteBranch}
      onDeleteBranchChange={setDeleteBranch}
      onDismissRecord={() => dismiss.mutate({ worktreeID: worktree.id, deleteBranch })}
      // Adoption is the restore path: it revalidates Git identity and returns
      // this same record to ready.
      onRestore={() => restore.mutate({ path: worktree.path }, { onSuccess: onClose })}
    />
  );
}

const WORKTREE_DISMISS_OUTCOME = (locale: Locale) =>
  m.shell_record_dismissed_files_branches_sessions_and_run_history({}, { locale });

const WORKTREE_DISMISS_RECORD_OUTCOME = (locale: Locale) =>
  m.shell_record_dismissed_files_sessions_and_run_history_are({}, { locale });

/** Adoption confirm/refusal for a selected discovered row (ADR-002). */
export function WorktreeAdoptDialogBoundary({
  workspaceId,
  discovered,
  scopeId,
  onClose,
}: {
  workspaceId: string;
  discovered: DiscoveredWorktreePayload;
  scopeId: string;
  onClose: () => void;
}) {
  const locale = useLocale();

  const adopt = useAdoptWorktree(workspaceId);
  const refusal = decodeWorktreeRefusal(adopt.error, locale);
  return (
    <WorktreeAdoptDialog
      open
      onOpenChange={open => {
        if (!open) onClose();
      }}
      discovered={discovered}
      refusal={refusal}
      error={refusal ? null : adopt.error?.message}
      isAdopting={adopt.isPending}
      onConfirm={() =>
        adopt.mutate(
          { path: discovered.path },
          {
            onSuccess: worktree => {
              // Adoption completes the gesture the selection started.
              finishWorktreeSelection(scopeId, workspaceId, worktree, onClose);
            },
          }
        )
      }
    />
  );
}

function randomWorktreeName(): string {
  const adjectives = ["calm", "bright", "swift", "steady", "clear", "bold"];
  const nouns = ["badger", "falcon", "otter", "heron", "lynx", "wren"];
  const adjective = adjectives[Math.floor(Math.random() * adjectives.length)];
  const noun = nouns[Math.floor(Math.random() * nouns.length)];
  return `${adjective}-${noun}`;
}

function suggestWorktreeName(listing: WorktreesResponse | undefined, base: string): string {
  const taken = new Set(listing?.worktrees.flatMap(worktree => [worktree.name, worktree.branch]));
  for (const discovered of listing?.discovered ?? []) taken.add(discovered.branch);
  if (!taken.has(base)) return base;
  for (let suffix = 2; ; suffix += 1) {
    const candidate = `${base}-${suffix}`;
    if (!taken.has(candidate)) return candidate;
  }
}
