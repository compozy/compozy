import * as m from "@compozy/i18n/messages/workspace";
import { useLocale } from "@compozy/i18n/react";
import { useId } from "react";
import { ShieldAlert } from "@compozy/ui/icons";

import {
  Alert,
  AlertDescription,
  Button,
  ConfirmDialog,
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Eyebrow,
  MonoId,
} from "@compozy/ui";

import type { WorktreeRefusal } from "../lib/worktree-refusal";
import type { DiscoveredWorktreePayload } from "../types";
import { WorktreePath } from "./worktree-path";

export interface WorktreeAdoptDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  discovered: DiscoveredWorktreePayload | null;
  /** Set when the daemon refused adoption; replaces the confirm entirely. */
  refusal: WorktreeRefusal | null;
  /** A failure that is no refusal, such as a lost connection. The confirm stays for a new try. */
  error?: string | null;
  isAdopting: boolean;
  onConfirm: () => void;
}

/**
 * Selecting a discovered row is the adoption gesture (ADR-002), so this is the
 * one consent moment. It states plainly what adoption does *not* do, because
 * the surprising outcomes would be a re-run bootstrap or a moved directory.
 */
export function WorktreeAdoptDialog({
  open,
  onOpenChange,
  discovered,
  refusal,
  error,
  isAdopting,
  onConfirm,
}: WorktreeAdoptDialogProps) {
  const locale = useLocale();

  const refusalId = useId();
  if (refusal) {
    return (
      <Dialog open={open} onOpenChange={onOpenChange}>
        <DialogContent
          aria-describedby={`${refusalId}-reason`}
          aria-labelledby={`${refusalId}-title`}
          className="max-h-[calc(100%-2rem)] auto-rows-max overflow-y-auto overscroll-contain wrap-anywhere sm:max-w-md"
          data-testid="worktree-adopt-refusal"
          role="alertdialog"
          showCloseButton={false}
          unframed
        >
          <DialogHeader variant="ruled">
            <Eyebrow className="text-warning">
              {m.workspace_adoption_blocked({}, { locale })}
            </Eyebrow>
            <DialogTitle id={`${refusalId}-title`}>
              {discovered
                ? m.workspace_name_cannot_be_adopted({ name: discovered.name }, { locale })
                : m.workspace_adoption_blocked({}, { locale })}
            </DialogTitle>
          </DialogHeader>
          <div className="flex min-w-0 flex-col gap-4 px-5 pt-4 pb-5">
            <Alert variant="destructive">
              <AlertDescription
                data-testid="worktree-adopt-refusal-reason"
                id={`${refusalId}-reason`}
              >
                {refusal.message}
              </AlertDescription>
            </Alert>
            <p className="text-form-hint text-subtle rtl:text-right rtl:[unicode-bidi:plaintext]">
              {m.workspace_the_directory_stays_exactly_where_it_is({}, { locale })}
            </p>
          </div>
          <DialogFooter variant="ruled">
            <Button onClick={() => onOpenChange(false)}>{m.workspace_close({}, { locale })}</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    );
  }

  return (
    <ConfirmDialog
      open={open}
      onOpenChange={onOpenChange}
      tone="neutral"
      title={
        discovered
          ? m.workspace_adopt_name({ name: discovered.name }, { locale })
          : m.workspace_adopt_worktree({}, { locale })
      }
      description={m.workspace_its_metadata_resolves_to_this_repository_compozyos_manages(
        {},
        { locale }
      )}
      note={m.workspace_sessions_and_runs_can_target_it_once_adopted({}, { locale })}
      noteTone="info"
      body={
        discovered ? (
          <div
            data-testid="worktree-adopt-target"
            className="flex min-w-0 flex-col gap-1 rounded-lg bg-card p-3 shadow-card"
          >
            <span className="min-w-0 wrap-anywhere text-body font-medium text-fg">
              {discovered.name}
            </span>
            <MonoId
              dir="ltr"
              className="w-full text-muted-foreground [&>[data-slot=mono-id-value]]:whitespace-normal [&>[data-slot=mono-id-value]]:wrap-anywhere"
              value={discovered.branch}
              preserveCase
              size="sm"
            />
            {/* Discovered externals keep their foreign path after adoption. */}
            <WorktreePath wrap path={discovered.path} />
          </div>
        ) : null
      }
      confirmLabel={m.workspace_adopt_worktree_9({}, { locale })}
      cancelLabel={m.workspace_cancel({}, { locale })}
      isPending={isAdopting}
      error={error}
      onConfirm={onConfirm}
      confirmIcon={ShieldAlert}
      contentProps={{ "data-testid": "worktree-adopt-confirm" }}
      confirmButtonProps={{ "data-testid": "worktree-adopt-submit" }}
    />
  );
}
