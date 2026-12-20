import { useLocale } from "@compozy/i18n/react";
import {
  createProfileErrors,
  isStalePlan,
  lifecycleErrorMessage,
} from "../hooks/use-profile-lifecycle";
import { useProfileLifecycleDialogs } from "../hooks/use-profile-lifecycle-dialogs";
import { useProfileIconCatalog } from "../hooks/use-profile-icon-catalog";
import { symbolPatch } from "../lib/profile-identity";
import { openProfileDialog } from "../stores/profile-dialog-store";
import type { ProfilePayload } from "../types";
import { ProfileArchiveDialog } from "./profile-archive-dialog";
import { ProfileCreateDialog } from "./profile-create-dialog";
import { ProfileDeleteDialog } from "./profile-delete-dialog";
import { ProfileIdentityDialog } from "./profile-identity-dialog";
import { ProfileRenameDialog } from "./profile-rename-dialog";
import { ProfileUnarchiveDialog } from "./profile-unarchive-dialog";

export interface ProfileLifecycleDialogsProps {
  profiles: readonly ProfilePayload[];
  onSetAutomationEnabled: (identity: string, profile: string, enabled: boolean) => Promise<void>;
  /** Rereads the work rows other systems label with the old profile name (#1220). */
  onProfileRenamed: () => Promise<unknown>;
}

function retryStalePlan(refetch: () => void): (error: unknown) => void {
  return error => {
    if (isStalePlan(error)) refetch();
  };
}

/**
 * The one host for every profile lifecycle dialog.
 *
 * Settings and the command palette both raise dialogs through the shared intent
 * store and land here, so there is exactly one place that reads a plan, quotes
 * its revision, and submits — the palette starts a flow, this owns it.
 */
export function ProfileLifecycleDialogs({
  profiles,
  onSetAutomationEnabled,
  onProfileRenamed,
}: ProfileLifecycleDialogsProps) {
  const locale = useLocale();

  const model = useProfileLifecycleDialogs(profiles, onProfileRenamed);
  const { lifecycle, target } = model;
  const intent = lifecycle.intent;
  const catalog = useProfileIconCatalog(intent?.flow === "create" || intent?.flow === "update");

  if (intent === null) return null;
  const dismiss = (open: boolean) => {
    if (!open) lifecycle.close();
  };

  if (intent.flow === "create") {
    const errors = createProfileErrors(model.create.error, model.create.variables?.name, locale);
    return (
      <ProfileCreateDialog
        catalog={catalog}
        key={intent.profile ?? "new-profile"}
        open
        onOpenChange={dismiss}
        existingCount={profiles.length}
        isPending={model.create.isPending}
        nameError={errors.nameError}
        error={errors.error}
        initialName={intent.profile}
        onCreate={input =>
          model.create.mutate(
            {
              name: input.name,
              color: input.color,
              ...symbolPatch(input.symbol),
              activate: input.activate,
            },
            { onSuccess: lifecycle.close }
          )
        }
      />
    );
  }

  if (intent.flow === "update") {
    if (model.profile === undefined) return null;
    return (
      <ProfileIdentityDialog
        catalog={catalog}
        key={model.profile.id}
        open
        onOpenChange={dismiss}
        profile={model.profile}
        isPending={model.update.isPending}
        error={lifecycleErrorMessage(model.update.error, locale)}
        onSave={patch =>
          model.update.mutate({ name: target, patch }, { onSuccess: lifecycle.close })
        }
      />
    );
  }

  if (intent.flow === "rename") {
    return (
      <ProfileRenameDialog
        open
        onOpenChange={dismiss}
        profile={target}
        newName={lifecycle.renameName}
        onNewNameChange={lifecycle.setRenameName}
        plan={model.renamePlan.data}
        planLoading={model.renamePlan.isFetching}
        acceptedRepos={model.acceptedRepos}
        onToggleRepo={lifecycle.toggleRepo}
        isPending={model.rename.isPending}
        error={
          lifecycleErrorMessage(model.rename.error, locale) ??
          lifecycleErrorMessage(model.renamePlan.error, locale)
        }
        onRename={planRevision =>
          model.rename.mutate(
            {
              name: target,
              newName: lifecycle.renameName.trim(),
              planRevision,
              repos: model.acceptedRepos,
            },
            {
              onSuccess: lifecycle.close,
              onError: retryStalePlan(model.renamePlan.refetch),
            }
          )
        }
      />
    );
  }

  if (intent.flow === "archive") {
    return (
      <ProfileArchiveDialog
        open
        onOpenChange={dismiss}
        profile={target}
        plan={model.archivePlan.data}
        planLoading={model.archivePlan.isFetching}
        isPending={model.archive.isPending}
        error={
          lifecycleErrorMessage(model.archive.error, locale) ??
          lifecycleErrorMessage(model.archivePlan.error, locale)
        }
        onArchive={planRevision =>
          model.archive.mutate(
            { name: target, planRevision },
            {
              onSuccess: lifecycle.close,
              onError: retryStalePlan(model.archivePlan.refetch),
            }
          )
        }
      />
    );
  }

  if (intent.flow === "unarchive") {
    return (
      <ProfileUnarchiveDialog
        open
        onOpenChange={dismiss}
        profile={target}
        pausedAutomations={lifecycle.unarchiveResult?.paused_automations ?? null}
        isPending={model.unarchive.isPending}
        error={lifecycleErrorMessage(model.unarchive.error, locale)}
        onUnarchive={() =>
          model.unarchive.mutate(target, { onSuccess: lifecycle.setUnarchiveResult })
        }
        onSetAutomationEnabled={(identity, enabled) =>
          onSetAutomationEnabled(identity, target, enabled)
        }
        onDone={lifecycle.close}
      />
    );
  }

  return (
    <ProfileDeleteDialog
      open
      onOpenChange={dismiss}
      profile={target}
      plan={model.deletePlan.data}
      planLoading={model.deletePlan.isFetching}
      workItems={model.workItems}
      isPending={model.remove.isPending}
      error={
        lifecycleErrorMessage(model.remove.error, locale) ??
        lifecycleErrorMessage(model.deletePlan.error, locale)
      }
      onDelete={planRevision =>
        model.remove.mutate(
          { name: target, planRevision },
          {
            onSuccess: lifecycle.close,
            onError: retryStalePlan(model.deletePlan.refetch),
          }
        )
      }
      onArchiveInstead={() => openProfileDialog({ flow: "archive", profile: target })}
    />
  );
}
