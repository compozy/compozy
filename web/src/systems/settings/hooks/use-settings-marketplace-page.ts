import * as m from "@compozy/i18n/messages/settings_forms";
import { useLocale } from "@compozy/i18n/react";
import {
  isSettingsStaleError,
  resolveRefetchedRevision,
  staleErrorCurrentRevision,
  withExpectedRevision,
} from "../lib/revision";
import {
  marketplaceCatalogDraftInvalid,
  sameMarketplaceCatalogConfig,
  type SettingsMarketplaceCatalogConfig,
} from "../components/marketplace-catalog-draft";
import { useSettingsDraftStore } from "./use-settings-draft-store";
import { useSettingsMarketplace, useUpdateSettingsMarketplace } from "./use-settings-marketplace";
import { useSettingsPage } from "./use-settings-page";

/**
 * Local draft over the catalog settings envelope: the page edits a copy, Save sends the whole
 * config through the section's apply semantics, Discard returns to the envelope.
 */
export function useSettingsMarketplacePage() {
  const locale = useLocale();

  const query = useSettingsMarketplace();
  const mutation = useUpdateSettingsMarketplace();
  const page = useSettingsPage({ currentSlug: "marketplace" });

  const envelope = query.data ?? null;
  const draftStore = useSettingsDraftStore<SettingsMarketplaceCatalogConfig>(
    "settings-marketplace",
    envelope?.config ?? null,
    envelope?.revision
  );
  const draft = draftStore.draft;
  const isDirty =
    envelope !== null && draft !== null && !sameMarketplaceCatalogConfig(envelope.config, draft);

  const submitSave = (
    submittedDraft: SettingsMarketplaceCatalogConfig,
    expectedRevision: string | undefined
  ) => {
    mutation.mutate(withExpectedRevision({ config: submittedDraft }, expectedRevision), {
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

  return {
    isLoading: query.isPending,
    error: query.error,
    envelope,
    draft,
    setDraft: (next: SettingsMarketplaceCatalogConfig) => draftStore.setDraft(next),
    isDirty,
    isInvalid: draft !== null && marketplaceCatalogDraftInvalid(draft),
    isSaving: mutation.isPending,
    isSaveConflict: isSettingsStaleError(mutation.error),
    saveError: mutation.error instanceof Error ? mutation.error.message : null,
    warnings: mutation.data?.warnings,
    lastAppliedLabel: draftStore.lastAppliedLabel,
    restart: page.restart,
    handleReset: () => {
      draftStore.resetDraft();
      mutation.reset();
    },
    handleReloadLatest: () => {
      draftStore.resetDraft();
      mutation.reset();
      void query.refetch();
    },
    handleReapply: () => {
      const clickedDraft = draftStore.readDirtyDraft();
      if (draft === null || !isDirty || clickedDraft === null) return;
      const clickedVersion = draftStore.readDraftVersion();
      const fallbackRevision = staleErrorCurrentRevision(mutation.error);
      void query.refetch().then(result => {
        if (!draftStore.isScopeActive()) return;
        const latestDraft = draftStore.readDirtyDraft();
        if (latestDraft !== clickedDraft || draftStore.readDraftVersion() !== clickedVersion)
          return;
        const nextRevision = resolveRefetchedRevision(result, fallbackRevision, envelope?.revision);
        draftStore.pinBaseRevision(nextRevision);
        submitSave(latestDraft, nextRevision);
      });
    },
    handleRetry: () => void query.refetch(),
    handleSave: () => {
      const currentDraft = draftStore.readDraft();
      if (currentDraft === null || !isDirty) return;
      submitSave(currentDraft, draftStore.readBaseRevision());
    },
  };
}
