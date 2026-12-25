import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/workspace";
import { useLocale } from "@compozy/i18n/react";
import { type RefObject, useId, useRef } from "react";
import { Trash2, TriangleAlert } from "@compozy/ui/icons";

import {
  Button,
  Checkbox,
  ConfirmDialog,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Field,
  FieldContent,
  FieldDescription,
  FieldLabel,
  cn,
} from "@compozy/ui";
import { useWorktreeRemovalBatch } from "@/systems/workspace/hooks/use-worktree-removal-batch";
import type { WorktreeRemovalBatch } from "@/systems/workspace/hooks/use-worktree-removal-selection";
import { isStaleDiscovered } from "@/systems/workspace/lib/worktree-display";

import { WorktreeRemovalTargetList } from "./worktree-removal-target-list";

function plural(count: number, one: string, many: string) {
  return `${count} ${count === 1 ? one : many}`;
}

/** Names only the consequences present in this batch; discovered rows keep their branch. */
function batchConsequences(batch: WorktreeRemovalBatch, locale: Locale = getLocale()) {
  const live = (batch.discovered ?? []).filter(discovered => !isStaleDiscovered(discovered));
  const stale = (batch.discovered ?? []).length - live.length;
  const removed = batch.worktrees.filter(row => row.state === "ready").length + live.length;
  const dismissed = batch.worktrees.filter(row => row.state !== "ready").length;
  const parts = [];
  if (removed > 0) {
    parts.push(
      m.workspace_plural_will_be_removed_through_git(
        {
          plural: String(plural(removed, "checkout", "checkouts")),
        },
        { locale }
      )
    );
  }
  if (dismissed > 0) {
    parts.push(
      m.workspace_plural_will_be_dismissed_files_at_those_paths(
        {
          plural: String(
            plural(
              dismissed,
              m.workspace_missing_one({}, { locale }),
              m.workspace_missing_many({}, { locale })
            )
          ),
        },
        { locale }
      )
    );
  }
  if (stale > 0) {
    parts.push(
      m.workspace_plural_will_be_cleared_from_gits_worktree_list(
        {
          plural: String(
            plural(
              stale,
              m.workspace_stale_one({}, { locale }),
              m.workspace_stale_many({}, { locale })
            )
          ),
        },
        { locale }
      )
    );
  }
  return parts.join(" ");
}

type BatchModel = ReturnType<typeof useWorktreeRemovalBatch>;

/** Running, partial and final tallies in one sentence; zero counts never pad it. */
function batchProgress(
  model: BatchModel,
  successes: number,
  failures: number,
  locale: Locale = getLocale()
) {
  const total = model.results.length;
  if (model.running)
    return m.workspace_removing_successes_of_total_done_so_far({ successes, total }, { locale });
  return failures > 0
    ? m.workspace_successes_of_total_done_failures_failed(
        { successes, total, failures },
        { locale }
      )
    : m.workspace_successes_of_total_done({ successes, total }, { locale });
}

/** The title names the outcome in words; the description below carries the tally. */
function batchTitle(model: BatchModel, successes: number, locale: Locale = getLocale()) {
  const total = model.results.length;
  const noun = total === 1 ? "worktree" : "worktrees";
  if (!model.attempted)
    return m.workspace_remove_plural(
      { plural: String(plural(total, "worktree", "worktrees")) },
      { locale }
    );
  if (model.running) return m.workspace_removing_noun({ noun }, { locale });
  if (successes === total)
    return total === 1
      ? m.workspace_worktree_cleaned_up({}, { locale })
      : m.workspace_worktrees_cleaned_up({}, { locale });
  return total === 1
    ? m.workspace_worktree_was_not_removed({}, { locale })
    : m.workspace_some_worktrees_were_not_removed({}, { locale });
}

/** The opt-in is part of the confirmed consequences, so it only shows before the run. */
function BranchOptIn({ model }: { model: BatchModel }) {
  const locale = useLocale();

  const branchId = useId();
  if (model.batch.worktrees.length === 0 || model.attempted) return null;
  const hasDiscovered = (model.batch.discovered ?? []).length > 0;
  return (
    <Field orientation="horizontal">
      <Checkbox
        id={branchId}
        aria-describedby={`${branchId}-hint`}
        checked={model.deleteBranch}
        data-testid="worktree-bulk-delete-branch"
        onCheckedChange={checked => model.setDeleteBranch(checked === true)}
      />
      <FieldContent>
        <FieldLabel htmlFor={branchId}>
          {m.workspace_also_delete_local_branches({}, { locale })}
        </FieldLabel>
        <FieldDescription
          className="rtl:text-right rtl:[unicode-bidi:plaintext]"
          id={`${branchId}-hint`}
        >
          {m.workspace_only_merged_branches_are_deleted_the_default_branch({}, { locale })}
          {hasDiscovered ? m.workspace_discovered_worktrees_keep_theirs({}, { locale }) : null}
        </FieldDescription>
      </FieldContent>
    </Field>
  );
}

/** Presents the frozen removal/dismissal consequences and non-atomic per-item results. */
export function WorktreeBulkRemoveDialog({
  batch,
  onClose,
}: {
  batch: WorktreeRemovalBatch;
  onClose: () => void;
}) {
  const locale = useLocale();

  const model = useWorktreeRemovalBatch(batch);
  const total = model.results.length;
  const successes = model.results.filter(result => result.status === "success").length;
  const failures = model.results.filter(result => result.status === "failed").length;
  const done = successes === total;
  const forceCount = model.forceEligible.length;
  const dialogRef = useRef<HTMLDivElement | null>(null);
  const confirmingForce = model.forceTargets.length > 0;
  return (
    <Dialog
      open
      onOpenChange={open => {
        if (!open && !model.running) onClose();
      }}
    >
      {/* The batch stays mounted, but hidden, below its force confirmation. To replace it would
          return the focus to the opener of the batch, or to the last button of the confirmation. */}
      <DialogContent
        ref={dialogRef}
        showCloseButton={false}
        unframed
        className={cn(
          "max-h-[calc(100%-2rem)] auto-rows-max overflow-y-auto overscroll-contain wrap-anywhere sm:max-w-md",
          confirmingForce && "opacity-0"
        )}
        data-testid="worktree-bulk-remove-dialog"
        inert={confirmingForce}
      >
        <DialogHeader variant="ruled">
          <DialogTitle>{batchTitle(model, successes, locale)}</DialogTitle>
          {/* Before the run the description states the consequences; once it
              starts, the same line becomes the live tally. */}
          <DialogDescription
            role={model.attempted ? "status" : undefined}
            data-testid="worktree-bulk-progress"
            className="tabular-nums"
          >
            {model.attempted
              ? m.workspace_batch_progress_session_and_run_history_stay_readable(
                  { batch_progress: String(batchProgress(model, successes, failures, locale)) },
                  { locale }
                )
              : m.workspace_batch_consequences_session_and_run_history_stay_readable(
                  { batch_consequences: String(batchConsequences(model.batch, locale)) },
                  { locale }
                )}
          </DialogDescription>
        </DialogHeader>
        <div className="flex min-w-0 flex-col gap-4 px-5 pt-4 pb-5">
          <WorktreeRemovalTargetList results={model.results} />
          <BranchOptIn model={model} />
        </div>
        <DialogFooter variant="ruled" className="sm:items-center">
          <div className="flex min-w-0 flex-wrap items-center justify-end gap-2">
            <Button variant="ghost" disabled={model.running} onClick={onClose}>
              {model.attempted
                ? m.workspace_close({}, { locale })
                : m.workspace_cancel({}, { locale })}
            </Button>
            {!done && model.attempted ? (
              <Button
                variant={forceCount > 0 ? "ghost" : "outline"}
                disabled={model.running}
                data-testid="worktree-bulk-remove-submit"
                onClick={() => void model.run()}
              >
                {model.running
                  ? m.workspace_removing({}, { locale })
                  : m.workspace_retry_failed({}, { locale })}
              </Button>
            ) : null}
            {!model.attempted ? (
              <Button
                variant="destructive"
                data-testid="worktree-bulk-remove-submit"
                onClick={() => void model.run()}
              >
                <Trash2 />
                {m.workspace_remove_9({}, { locale })}
                {plural(total, "worktree", "worktrees")}
              </Button>
            ) : null}
            {forceCount > 0 ? (
              <Button variant="destructive" disabled={model.running} onClick={model.requestForce}>
                <TriangleAlert />
                {m.workspace_force_remove({}, { locale })}
              </Button>
            ) : null}
          </div>
        </DialogFooter>
        {confirmingForce ? (
          <WorktreeBulkForceConfirmation model={model} returnFocusRef={dialogRef} />
        ) : null}
      </DialogContent>
    </Dialog>
  );
}

function WorktreeBulkForceConfirmation({
  model,
  returnFocusRef,
}: {
  model: BatchModel;
  /** The batch dialog. The button that opened this confirmation is disabled while a run is active. */
  returnFocusRef: RefObject<HTMLDivElement | null>;
}) {
  const locale = useLocale();

  const count = model.forceTargets.length;
  return (
    <ConfirmDialog
      open
      onOpenChange={open => {
        if (!open && !model.running) model.cancelForce();
      }}
      tone="destructive"
      title={m.workspace_force_remove_plural(
        { plural: String(plural(count, "worktree", "worktrees")) },
        { locale }
      )}
      description={(count === 1 ? m.workspace_force_one : m.workspace_force_many)(
        {
          note: model.deleteBranch
            ? m.workspace_run_history_stays_in_the_workspace({}, { locale })
            : m.workspace_branch_and_run_history_stay_in_the_workspace({}, { locale }),
        },
        { locale }
      )}
      body={
        <>
          <WorktreeRemovalTargetList results={model.forceTargets} detailedRisk />
          {model.deleteBranch ? (
            <p className="text-form-hint text-subtle">
              {m.workspace_force_remove_also_deletes_this_branch_when_it({}, { locale })}
            </p>
          ) : null}
        </>
      }
      confirmLabel={m.workspace_force_remove_9({}, { locale })}
      confirmIcon={TriangleAlert}
      cancelLabel={m.workspace_cancel({}, { locale })}
      isPending={model.running}
      onConfirm={() => void model.confirmForce()}
      contentProps={{ "data-testid": "worktree-bulk-force-dialog", finalFocus: returnFocusRef }}
    />
  );
}
