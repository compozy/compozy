import * as m from "@compozy/i18n/messages/session_moves";
import { useLocale } from "@compozy/i18n/react";
import { UserRound } from "@compozy/ui/icons";
import type { FormEvent } from "react";

import {
  Dialog,
  DialogContent,
  dialogShellClass,
  EntityDialogBody,
  EntityDialogFooter,
  EntityDialogHeader,
  Spinner,
} from "@compozy/ui";

export interface SessionProfileMoveDialogViewProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  /** The session's display title. */
  title: string;
  /** The profile the copy starts in. */
  targetName: string;
  /** The session's own profile, where its usage so far stays counted. */
  profileName: string;
  /** The session runs in a worktree, which moves with it. */
  hasWorktree: boolean;
  /** The root session currently carries labels, which stay with the source profile (`_uiux.md` §G). */
  hasLabels?: boolean;
  /** Why the move cannot be tried, as far as the row knows; null when it can. */
  refusal: string | null;
  /** The daemon's refusal or failure after submit. */
  error: string | null;
  pending: boolean;
  onSubmit: () => void;
}

/**
 * The Move to profile dialog: what moves where, why it cannot (before or after
 * submit), and the confirm. Data and the move itself come from its container.
 */
export function SessionProfileMoveDialogView({
  open,
  onOpenChange,
  title,
  targetName,
  profileName,
  hasWorktree,
  hasLabels = false,
  refusal,
  error,
  pending,
  onSubmit,
}: SessionProfileMoveDialogViewProps) {
  const locale = useLocale();

  const handleOpenChange = (nextOpen: boolean) => {
    if (pending && !nextOpen) return;
    onOpenChange(nextOpen);
  };

  const handleSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (refusal !== null || pending) return;
    onSubmit();
  };

  return (
    <Dialog onOpenChange={handleOpenChange} open={open}>
      <DialogContent
        aria-busy={pending || undefined}
        className={`grid-rows-[auto_minmax(0,1fr)_auto] text-fg ${dialogShellClass("sm")}`}
        data-testid="session-profile-move-dialog"
        showCloseButton={false}
        unframed
      >
        <EntityDialogHeader
          description={m.session_moves_a_copy_with_this_conversation_starts_in_target(
            { target_name: targetName },
            { locale }
          )}
          eyebrow={m.session_moves_operate_session({}, { locale })}
          icon={UserRound}
          onClose={pending ? undefined : () => handleOpenChange(false)}
          title={m.session_moves_move_to_profile({}, { locale })}
        />

        <form className="contents" onSubmit={handleSubmit}>
          <EntityDialogBody className="flex flex-col gap-3 text-form-hint text-subtle">
            <p data-testid="session-profile-move-usage-note">
              {m.session_moves_usage_so_far_stays_counted_in({}, { locale })} {profileName}.
            </p>
            {hasWorktree ? (
              <p data-testid="session-profile-move-worktree-note">
                {m.session_moves_its_worktree_moves_too_the_branch_is_checked({}, { locale })}{" "}
                {targetName}.{" "}
                {m.session_moves_ignored_files_such_as_env_local_are_copied({}, { locale })}
              </p>
            ) : null}
            {hasLabels ? (
              <p data-testid="session-profile-move-labels-note">
                {m.session_moves_labels_stay_with({}, { locale })} {profileName}.
              </p>
            ) : null}
            {refusal !== null ? (
              <p
                className="text-destructive"
                data-testid="session-profile-move-refusal"
                role="alert"
              >
                {refusal}
              </p>
            ) : null}
            {error !== null ? (
              <p
                className="wrap-anywhere text-destructive"
                data-testid="session-profile-move-error"
                role="alert"
              >
                {error}
              </p>
            ) : null}
            {pending ? (
              <p
                aria-live="polite"
                className="flex items-center gap-2"
                data-testid="session-profile-move-pending-status"
                role="status"
              >
                <Spinner aria-hidden="true" className="size-3" />
                {m.session_moves_moving_the_session({}, { locale })}
              </p>
            ) : null}
          </EntityDialogBody>

          <EntityDialogFooter
            cancelDisabled={pending}
            cancelTestId="session-profile-move-cancel"
            hint={
              <span className="wrap-anywhere" data-testid="session-profile-move-source-note">
                <b className="font-medium text-fg">{title}</b>
              </span>
            }
            isSaving={pending}
            onCancel={() => handleOpenChange(false)}
            primaryDisabled={refusal !== null || pending}
            primaryLabel={m.session_moves_move_to_name({ name: targetName }, { locale })}
            primaryTestId="session-profile-move-submit"
            primaryType="submit"
          />
        </form>
      </DialogContent>
    </Dialog>
  );
}
