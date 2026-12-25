import { worktreePhaseLabel } from "../lib/session-environment-target";
import * as m from "@compozy/i18n/messages/session_work";
import { useLocale } from "@compozy/i18n/react";
import { CheckIcon, FileDiffIcon, GitBranchPlusIcon, PlusIcon } from "@compozy/ui/icons";
import type { ReactNode } from "react";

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

interface SessionWorktreeForkDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  sessionTitle: string;
  worktrees: readonly WorktreePayload[];
  /** The session's current binding, excluded from the target list. */
  currentWorktreeId?: string;
  targetWorktreeId: string;
  onTargetChange: (worktreeId: string) => void;
  onConfirm: () => void | Promise<void>;
  isPending?: boolean;
  /** Verbatim daemon reason. Present ⇒ the fork cannot run right now. */
  blockedReason?: string;
  /** Why the last fork failed. The dialog stays open for another try. */
  error?: string;
  onNewWorktree?: () => void;
  materialization?: WorktreeMaterialization;
}

function Fact({ children, icon, slot }: { children: ReactNode; icon: ReactNode; slot: string }) {
  return (
    <li
      className="flex items-start gap-2 text-small-body leading-normal text-muted-foreground [&+&]:mt-2 [&_svg]:mt-0.5 [&_svg]:size-3.5 [&_svg]:shrink-0 [&_svg]:text-subtle"
      data-fact={slot}
    >
      {icon}
      <span>{children}</span>
    </li>
  );
}

/**
 * Confirms forking a live session into a worktree.
 *
 * The three facts are the whole point of the dialog: forking creates a second
 * session rather than moving this one, and nothing on disk changes. The new
 * session starts clean — the transcript does not travel with it — so the copy
 * says exactly that.
 */
export function SessionWorktreeForkDialog({
  open,
  onOpenChange,
  sessionTitle,
  worktrees,
  currentWorktreeId,
  targetWorktreeId,
  onTargetChange,
  onConfirm,
  isPending = false,
  blockedReason,
  error,
  onNewWorktree,
  materialization,
}: SessionWorktreeForkDialogProps) {
  const locale = useLocale();

  const blocked = Boolean(blockedReason);
  const materializing =
    materialization?.status === "creating" || materialization?.status === "pending";
  const targets = worktrees.filter(worktree => worktree.id !== currentWorktreeId);

  return (
    <ConfirmDialog
      body={
        <div data-slot="session-fork-body" data-state={blocked ? "blocked" : "default"}>
          <ul className="mb-4" data-slot="session-fork-facts">
            <Fact icon={<PlusIcon aria-hidden="true" />} slot="new-session">
              {m.session_work_a({}, { locale })}{" "}
              <span className="font-medium text-fg">
                {m.session_work_new_session({}, { locale })}
              </span>{" "}
              {m.session_work_is_created_in_the_worktree_starting_clean({}, { locale })}
            </Fact>
            <Fact icon={<CheckIcon aria-hidden="true" />} slot="untouched">
              {m.session_work_this_session({}, { locale })}{" "}
              <span className="font-medium text-fg">
                {m.session_work_stays_untouched({}, { locale })}
              </span>{" "}
              {m.session_work_and_keeps_running_here({}, { locale })}
            </Fact>
            <Fact icon={<FileDiffIcon aria-hidden="true" />} slot="changes-stay">
              {m.session_work_uncommitted_changes({}, { locale })}{" "}
              <span className="font-medium text-fg">
                {m.session_work_stay_where_they_are({}, { locale })}
              </span>{" "}
              {m.session_work_nothing_moves_on_disk({}, { locale })}
            </Fact>
          </ul>
          <Field data-slot="session-fork-target">
            <FieldLabel>{m.session_work_target({}, { locale })}</FieldLabel>
            <WorktreeRefSelect
              ariaLabel={m.session_work_fork_target_worktree({}, { locale })}
              disabled={blocked || isPending || materializing}
              footer={
                onNewWorktree ? (
                  <CommandItem
                    onSelect={onNewWorktree}
                    value={m.session_work_new_worktree({}, { locale: "en" })}
                    keywords={[m.session_work_new_worktree({}, { locale })]}
                  >
                    <PlusIcon aria-hidden="true" className="size-3" />
                    {m.session_work_new_worktree_2({}, { locale })}
                  </CommandItem>
                ) : undefined
              }
              onChange={onTargetChange}
              testId="session-fork-target"
              value={targetWorktreeId}
              worktrees={targets}
            />
            {materializing ? (
              <FieldDescription className="flex items-center gap-2">
                <WorktreeStateChip state="pending" />
                <span className="font-mono text-mono-id">
                  {worktreePhaseLabel(materialization?.phase, locale) ??
                    m.session_work_phase_creating({}, { locale })}
                </span>
                <Button onClick={materialization?.cancel} size="sm" type="button" variant="ghost">
                  {m.session_work_cancel({}, { locale })}
                </Button>
              </FieldDescription>
            ) : null}
            {materialization?.status === "failed" ? (
              <FieldError className="flex items-center gap-2">
                <span>
                  {materialization.error ?? m.session_work_worktree_creation_failed({}, { locale })}
                </span>
                <Button onClick={materialization.retry} size="sm" type="button" variant="ghost">
                  {m.session_work_retry({}, { locale })}
                </Button>
              </FieldError>
            ) : null}
          </Field>
        </div>
      }
      cancelButtonProps={{ disabled: isPending }}
      cancelLabel={m.session_work_cancel({}, { locale })}
      confirmButtonProps={{ disabled: blocked || materializing || targetWorktreeId === "" }}
      confirmIcon={GitBranchPlusIcon}
      confirmLabel={m.session_work_fork_session({}, { locale })}
      error={error}
      isPending={isPending}
      note={blockedReason}
      noteTone={blocked ? "warning" : "neutral"}
      onConfirm={onConfirm}
      onOpenChange={onOpenChange}
      open={open}
      title={m.session_work_fork_session_title_to_a_worktree(
        { session_title: sessionTitle },
        { locale }
      )}
      tone={blocked ? "neutral" : "brand"}
    />
  );
}
