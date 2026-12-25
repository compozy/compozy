import * as m from "@compozy/i18n/messages/settings_forms";
import { useLocale } from "@compozy/i18n/react";
import type { SetStateAction } from "react";

import {
  isSettingsStaleError,
  resolveRefetchedRevision,
  staleErrorCurrentRevision,
  withExpectedRevision,
} from "../lib/revision";
import { useSettingsDraftStore } from "./use-settings-draft-store";
import { useSettingsPage } from "./use-settings-page";

import {
  SettingsApiError,
  type SettingsObservabilitySection,
  type SettingsUpdateObservabilityRequest,
  useSettingsObservability,
  useUpdateSettingsObservability,
} from "@/systems/settings";

type ObservabilityConfig = SettingsObservabilitySection["config"];

export function useSettingsObservabilityPage() {
  const locale = useLocale();

  const query = useSettingsObservability();
  const mutation = useUpdateSettingsObservability();
  const page = useSettingsPage({ currentSlug: "observability" });

  const envelope = query.data ?? null;
  const draftStore = useSettingsDraftStore<ObservabilityConfig>(
    "settings-observability",
    envelope?.config ?? null,
    envelope?.revision
  );
  const draft = draftStore.draft;
  const setDraft = (update: SetStateAction<ObservabilityConfig | null>) => {
    draftStore.setDraft(update);
  };

  const isDirty =
    envelope && draft ? JSON.stringify(envelope.config) !== JSON.stringify(draft) : false;

  const handleReset = () => {
    draftStore.resetDraft();
    mutation.reset();
  };

  const submitSave = (
    submittedDraft: ObservabilityConfig,
    expectedRevision: string | undefined
  ) => {
    const body: SettingsUpdateObservabilityRequest = withExpectedRevision(
      { config: submittedDraft },
      expectedRevision
    );
    mutation.mutate(body, {
      onSuccess: result => {
        draftStore.markSaved(
          submittedDraft,
          result.revision,
          result.restart_required
            ? m.settings_forms_saved_restart_required_to_apply({}, { locale })
            : m.settings_forms_saved_applied_immediately({}, { locale })
        );
      },
    });
  };

  const handleSave = () => {
    const currentDraft = draftStore.readDraft();
    if (!currentDraft) return;
    submitSave(currentDraft, draftStore.readBaseRevision());
  };

  const handleReloadLatest = () => {
    draftStore.resetDraft();
    mutation.reset();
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

  const isSaveConflict = isSettingsStaleError(mutation.error);
  const saveError =
    mutation.error instanceof SettingsApiError
      ? mutation.error.message
      : mutation.error instanceof Error
        ? mutation.error.message
        : null;

  const handleRetry = () => {
    void query.refetch();
  };

  return {
    isLoading: query.isLoading,
    error: query.error,
    envelope,
    draft,
    setDraft,
    isDirty,
    handleReset,
    handleSave,
    handleReloadLatest,
    handleReapply,
    isSaving: mutation.isPending,
    isSaveConflict,
    saveError,
    warnings: mutation.data?.warnings,
    lastAppliedLabel: draftStore.lastAppliedLabel,
    handleRetry,
    restart: page.restart,
  };
}
