import * as m from "@compozy/i18n/messages/workspace";
import { useLocale } from "@compozy/i18n/react";
import { useId } from "react";
import { Archive, FolderX, History, RotateCcw } from "@compozy/ui/icons";

import {
  Alert,
  AlertDescription,
  Button,
  Checkbox,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Eyebrow,
  Field,
  FieldContent,
  FieldDescription,
  FieldLabel,
  Icon,
  Item,
  ItemContent,
  ItemDescription,
  ItemMedia,
  ItemTitle,
  MetadataList,
  MonoId,
} from "@compozy/ui";

import type { WorktreeRefusal } from "../lib/worktree-refusal";
import type { WorktreePayload } from "../types";
import { WorktreePath } from "./worktree-path";

export interface WorktreeMissingResolutionDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  worktree: WorktreePayload;
  /** Verbatim daemon outcome for an already-clean dismissal (idempotent no-op). */
  outcome: string | null;
  /** Set when re-verification found a different repository, or none. */
  refusal: WorktreeRefusal | null;
  error?: string | null;
  isPending: boolean;
  /** Opt-in: dismissing also deletes the recorded local branch. */
  deleteBranch: boolean;
  onDeleteBranchChange: (deleteBranch: boolean) => void;
  onDismissRecord: () => void;
  /**
   * Re-verifies the recorded path. Adoption is the restore path: it revalidates
   * Git identity and restores this same record to ready.
   */
  onRestore: () => void;
}

/**
 * Out-of-band removal is reported, never punished (ADR-006). Neither action
 * touches session or task history, and the dialog says so before either choice.
 */
export function WorktreeMissingResolutionDialog({
  open,
  onOpenChange,
  worktree,
  outcome,
  refusal,
  error,
  isPending,
  deleteBranch,
  onDeleteBranchChange,
  onDismissRecord,
  onRestore,
}: WorktreeMissingResolutionDialogProps) {
  const locale = useLocale();

  const branchId = useId();
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        className="max-h-[calc(100%-2rem)] auto-rows-max overflow-y-auto overscroll-contain wrap-anywhere"
        data-testid="worktree-missing-dialog"
        showCloseButton={false}
        unframed
      >
        <DialogHeader variant="ruled">
          <span className="flex items-center gap-2">
            <Icon as={FolderX} size="sm" className="text-info" />
            <Eyebrow className="text-info">{m.workspace_missing_worktree({}, { locale })}</Eyebrow>
          </span>
          <DialogTitle>
            {worktree.name}
            {m.workspace_is_missing_from_disk({}, { locale })}
          </DialogTitle>
          <DialogDescription>
            {m.workspace_the_directory_was_removed_outside_compozyos_run_history({}, { locale })}
          </DialogDescription>
        </DialogHeader>

        <div className="flex flex-col gap-4 px-5 py-4">
          <MetadataList data-testid="worktree-missing-facts">
            {worktree.branch ? (
              <MetadataList.Row label={m.workspace_branch({}, { locale })}>
                <MonoId
                  dir="ltr"
                  className="max-w-full text-muted-foreground [&>[data-slot=mono-id-value]]:whitespace-normal [&>[data-slot=mono-id-value]]:wrap-anywhere"
                  value={worktree.branch}
                  preserveCase
                  size="sm"
                />
              </MetadataList.Row>
            ) : null}
            <MetadataList.Row label={m.workspace_expected_path({}, { locale })}>
              <WorktreePath wrap path={worktree.path} />
            </MetadataList.Row>
          </MetadataList>

          {refusal || error ? (
            <Alert variant="destructive" data-testid="worktree-missing-refusal">
              <AlertDescription>{refusal?.message ?? error}</AlertDescription>
            </Alert>
          ) : null}

          {outcome ? (
            <Alert variant="default" data-testid="worktree-missing-outcome">
              <AlertDescription>{outcome}</AlertDescription>
            </Alert>
          ) : (
            <div className="flex flex-col gap-2">
              <Item
                as="button"
                disabled={isPending}
                data-testid="worktree-missing-dismiss"
                onClick={onDismissRecord}
              >
                <ItemMedia variant="icon">
                  <Icon as={Archive} size="sm" />
                </ItemMedia>
                <ItemContent>
                  <ItemTitle>{m.workspace_dismiss_record({}, { locale })}</ItemTitle>
                  <ItemDescription className="line-clamp-none rtl:text-right rtl:[unicode-bidi:plaintext]">
                    {deleteBranch
                      ? m.workspace_removes_this_entry_and_its_local_branch_run({}, { locale })
                      : m.workspace_removes_this_entry_from_the_list_run_history({}, { locale })}
                  </ItemDescription>
                </ItemContent>
              </Item>

              {worktree.branch ? (
                <Field orientation="horizontal" className="px-3 py-1">
                  <Checkbox
                    id={branchId}
                    aria-describedby={`${branchId}-hint`}
                    checked={deleteBranch}
                    disabled={isPending}
                    data-testid="worktree-missing-delete-branch"
                    onCheckedChange={checked => onDeleteBranchChange(checked === true)}
                  />
                  <FieldContent>
                    <FieldLabel htmlFor={branchId}>
                      {m.workspace_also_delete_local_branch_when_dismissing({}, { locale })}
                    </FieldLabel>
                    <FieldDescription
                      className="rtl:text-right rtl:[unicode-bidi:plaintext]"
                      id={`${branchId}-hint`}
                    >
                      {m.workspace_kept_if_it_is_the_main_checkouts_branch({}, { locale })}
                    </FieldDescription>
                  </FieldContent>
                </Field>
              ) : null}

              <Item
                as="button"
                disabled={isPending}
                data-testid="worktree-missing-restore"
                onClick={onRestore}
              >
                <ItemMedia variant="icon">
                  <Icon as={RotateCcw} size="sm" />
                </ItemMedia>
                <ItemContent>
                  <ItemTitle>{m.workspace_its_back({}, { locale })}</ItemTitle>
                  <ItemDescription className="line-clamp-none rtl:text-right rtl:[unicode-bidi:plaintext]">
                    {m.workspace_re_checks_the_expected_path_and_restores_the({}, { locale })}
                  </ItemDescription>
                </ItemContent>
              </Item>
            </div>
          )}

          <p className="inline-flex items-center gap-1.5 text-form-hint text-subtle">
            <History className="size-3.5 shrink-0" />
            <bdi>
              {m.workspace_sessions_and_task_runs_bound_to({}, { locale })}
              {worktree.name}
              {m.workspace_stay_readable_either_way({}, { locale })}
            </bdi>
          </p>
        </div>

        <DialogFooter variant="ruled">
          <Button variant="ghost" onClick={() => onOpenChange(false)}>
            {outcome ? m.workspace_close({}, { locale }) : m.workspace_cancel({}, { locale })}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
