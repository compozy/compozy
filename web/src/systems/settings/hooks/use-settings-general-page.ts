import { type Locale, getLocale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/settings_forms";
import type { SetStateAction } from "react";

import {
  isSettingsStaleError,
  resolveRefetchedRevision,
  staleErrorCurrentRevision,
  withExpectedRevision,
} from "../lib/revision";
import { withoutDesktopAppKeys } from "../lib/general-config";
import { useSettingsDraftStore } from "./use-settings-draft-store";
import { useSettingsPage } from "./use-settings-page";
import { useCheckSettingsUpdate } from "./use-settings-update-mutations";

import {
  type SettingsGeneralSection,
  type SettingsUpdateGeneralRequest,
  useCancelSettingsUpdate,
  useProductUpdate,
  useReloadSettings,
  useSettingsApplyRecords,
  useSettingsGeneral,
  useUpdateSettingsGeneral,
} from "@/systems/settings";
import { useActiveWorkspace } from "@/systems/workspace";

type GeneralConfig = SettingsGeneralSection["config"];

function applyResultLabel(
  result: {
    active_generation: number;
    next_action: string;
    restart_required?: boolean;
    skipped?: boolean;
    skipped_reason?: string;
  },
  locale: Locale = getLocale()
) {
  if (result.skipped) {
    return result.skipped_reason ?? m.settings_forms_no_config_changes_detected({}, { locale });
  }
  if (result.restart_required || result.next_action === "restart-daemon") {
    return m.settings_forms_saved_restart_required_to_apply({}, { locale });
  }
  if (result.next_action === "new-session") {
    return m.settings_forms_saved_new_sessions_use_this_config({}, { locale });
  }
  if (result.next_action === "retry") {
    return m.settings_forms_saved_reload_required({}, { locale });
  }
  return m.settings_forms_saved_active_generation_active_generation(
    {
      active_generation: result.active_generation,
    },
    { locale }
  );
}

function updateActionError(error: unknown): string | null {
  return error instanceof Error ? error.message : null;
}

function buildUpdateActions(
  productUpdate: ReturnType<typeof useProductUpdate>,
  updateCheck: ReturnType<typeof useCheckSettingsUpdate>,
  updateCancel: ReturnType<typeof useCancelSettingsUpdate>
) {
  const update = productUpdate.query;
  return {
    check: () => updateCheck.mutate(),
    isChecking: updateCheck.isPending,
    checkError:
      updateCheck.context?.checkedAt === update.data?.runtime.checked_at
        ? updateActionError(updateCheck.error)
        : null,
    apply: productUpdate.apply,
    cancel: () => updateCancel.mutate(),
    isApplying: productUpdate.applying,
    isCanceling: updateCancel.isPending,
    result: productUpdate.applyResult,
    cancelResult: updateCancel.data ?? null,
    error: productUpdate.applyError ?? updateActionError(updateCancel.error),
  };
}

export function useSettingsGeneralPage() {
  const locale = useLocale();

  const query = useSettingsGeneral();
  const productUpdate = useProductUpdate();
  const updateCancel = useCancelSettingsUpdate();
  const updateCheck = useCheckSettingsUpdate();
  const applyRecords = useSettingsApplyRecords({ limit: 8 });
  const mutation = useUpdateSettingsGeneral();
  const reload = useReloadSettings();
  const page = useSettingsPage({ currentSlug: "general" });
  const { activeWorkspaceId } = useActiveWorkspace();

  const envelope = query.data ?? null;
  const workspaceContextKey = activeWorkspaceId ?? "__none__";
  const draftStore = useSettingsDraftStore<GeneralConfig>(
    workspaceContextKey,
    envelope?.config ?? null,
    envelope?.revision
  );
  const draft = draftStore.draft;
  const isDirty =
    envelope && draft ? JSON.stringify(envelope.config) !== JSON.stringify(draft) : false;

  const setDraft = (update: SetStateAction<GeneralConfig | null>) => {
    draftStore.setDraft(update);
  };

  const handleReset = () => {
    draftStore.resetDraft();
    mutation.reset();
  };

  const submitSave = (submittedDraft: GeneralConfig, expectedRevision: string | undefined) => {
    const body: SettingsUpdateGeneralRequest = withExpectedRevision(
      { config: withoutDesktopAppKeys(submittedDraft) },
      expectedRevision
    );
    mutation.mutate(body, {
      onSuccess: result => {
        // The mutation awaits the canonical refetch before releasing its submitted draft.
        draftStore.markSaved(submittedDraft, result.revision, applyResultLabel(result, locale));
      },
    });
  };

  const handleReloadLatest = () => {
    handleReset();
    void query.refetch();
  };

  const handleReapply = () => {
    const clickedDraft = draftStore.readDirtyDraft();
    if (!clickedDraft) return;
    const clickedVersion = draftStore.readDraftVersion();
    const fallbackRevision = staleErrorCurrentRevision(mutation.error);
    void query.refetch().then(result => {
      if (!draftStore.isScopeActive()) return;
      const latestDraft = draftStore.readDirtyDraft();
      if (latestDraft !== clickedDraft || draftStore.readDraftVersion() !== clickedVersion) return;
      const nextRevision = resolveRefetchedRevision(result, fallbackRevision, envelope?.revision);
      draftStore.pinBaseRevision(nextRevision);
      submitSave(latestDraft, nextRevision);
    });
  };

  const handleReload = () => {
    reload.mutate(undefined, {
      onSuccess: result => {
        draftStore.setLastAppliedLabel(applyResultLabel(result, locale));
      },
    });
  };

  return {
    isLoading: query.isLoading,
    error: query.error,
    envelope,
    draft,
    setDraft,
    resetRevision: draftStore.resetRevision,
    isDirty,
    handleReset,
    handleSave: () => {
      const currentDraft = draftStore.readDraft();
      if (!currentDraft) return;
      submitSave(currentDraft, draftStore.readBaseRevision());
    },
    handleReloadLatest,
    handleReapply,
    isSaving: mutation.isPending,
    isSaveConflict: isSettingsStaleError(mutation.error),
    saveError: updateActionError(mutation.error),
    warnings: mutation.data?.warnings,
    lastAppliedLabel: draftStore.lastAppliedLabel,
    handleRetry: () => {
      void query.refetch();
    },
    restart: page.restart,
    update: productUpdate.query,
    // Apply/cancel only acknowledge acquisition. `result` carries the daemon's
    // own answer (`accepted` or `blocked` with its holder) so the surface can
    // report it verbatim; terminal truth still comes from the `update` read.
    updateActions: buildUpdateActions(productUpdate, updateCheck, updateCancel),
    applyRecords,
    handleReload,
    isReloading: reload.isPending,
    reloadError: updateActionError(reload.error),
    reloadResult: reload.data ?? null,
  };
}
