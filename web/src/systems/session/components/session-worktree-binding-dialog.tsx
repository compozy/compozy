import { worktreePhaseLabel } from "../lib/session-environment-target";
import * as m from "@compozy/i18n/messages/session_work";
import { useLocale } from "@compozy/i18n/react";
import { FolderGit2Icon, PlusIcon } from "@compozy/ui/icons";
import {
  Button,
  CommandItem,
  ConfirmDialog,
  Field,
  FieldDescription,
  FieldError,
  FieldLabel,
} from "@compozy/ui";
import {
  WorktreeRefSelect,
  WorktreeStateChip,
  type WorktreeMaterialization,
  type WorktreePayload,
} from "@/systems/workspace";

interface SessionWorktreeBindingDialogProps {
  worktrees: readonly WorktreePayload[];
  currentWorktreeId: string;
  target: string;
  onTargetChange: (value: string) => void;
  onConfirm: () => void;
  onOpenChange: (open: boolean) => void;
  onNewWorktree: () => void;
  isPending: boolean;
  blockedReason?: string;
  available: boolean;
  materialization: WorktreeMaterialization;
}

/** Selects an execution directory while preserving this conversation. */
export function SessionWorktreeBindingDialog({
  worktrees,
  currentWorktreeId,
  target,
  onTargetChange,
  onConfirm,
  onOpenChange,
  onNewWorktree,
  isPending,
  blockedReason,
  available,
  materialization,
}: SessionWorktreeBindingDialogProps) {
  const locale = useLocale();

  const materializing =
    materialization.status === "creating" || materialization.status === "pending";
  return (
    <ConfirmDialog
      open
      title={m.session_work_use_worktree({}, { locale })}
      body={
        <Field>
          <FieldDescription>
            {m.session_work_continue_this_conversation_in_the_selected_worktree_from(
              {},
              { locale }
            )}
          </FieldDescription>
          <FieldLabel>{m.session_work_worktree({}, { locale })}</FieldLabel>
          <WorktreeRefSelect
            ariaLabel={m.session_work_session_worktree({}, { locale })}
            disabled={!available || isPending || materializing}
            footer={
              <CommandItem
                onSelect={onNewWorktree}
                value={m.session_work_new_worktree({}, { locale: "en" })}
                keywords={[m.session_work_new_worktree({}, { locale })]}
              >
                <PlusIcon aria-hidden="true" />
                {m.session_work_new_worktree_2({}, { locale })}
              </CommandItem>
            }
            onChange={onTargetChange}
            value={target}
            worktrees={worktrees.filter(worktree => worktree.id !== currentWorktreeId)}
          />
          {materializing ? (
            <FieldDescription className="flex items-center gap-2">
              <WorktreeStateChip state="pending" />
              <span>
                {worktreePhaseLabel(materialization.phase, locale) ??
                  m.session_work_creating_worktree({}, { locale })}
              </span>
              <Button onClick={materialization.cancel} size="sm" variant="ghost">
                {m.session_work_cancel({}, { locale })}
              </Button>
            </FieldDescription>
          ) : null}
          {materialization.status === "failed" ? (
            <FieldError>
              {materialization.error ?? m.session_work_worktree_creation_failed({}, { locale })}
              <Button onClick={materialization.retry} size="sm" variant="ghost">
                {m.session_work_retry({}, { locale })}
              </Button>
            </FieldError>
          ) : null}
        </Field>
      }
      confirmIcon={FolderGit2Icon}
      confirmLabel={m.session_work_use_worktree({}, { locale })}
      cancelLabel={m.session_work_cancel({}, { locale })}
      confirmButtonProps={{ disabled: !available || materializing || !target }}
      isPending={isPending}
      note={blockedReason}
      onConfirm={onConfirm}
      onOpenChange={onOpenChange}
    />
  );
}
