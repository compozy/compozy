import { useState } from "react";

import { isSettingsStaleError, withExpectedRevision } from "../lib/revision";
import {
  marketplaceCatalogDraftInvalid,
  sameMarketplaceCatalogConfig,
  type SettingsMarketplaceCatalogConfig,
} from "../components/marketplace-catalog-draft";
import { useSettingsMarketplace, useUpdateSettingsMarketplace } from "./use-settings-marketplace";
import { useSettingsPage } from "./use-settings-page";

/**
 * Local draft over the catalog settings envelope: the page edits a copy, Save sends the whole
 * config through the section's apply semantics, Discard returns to the envelope.
 */
export function useSettingsMarketplacePage() {
  const query = useSettingsMarketplace();
  const mutation = useUpdateSettingsMarketplace();
  const page = useSettingsPage({ currentSlug: "marketplace" });
  const [draftState, setDraftState] = useState<{
    draft: SettingsMarketplaceCatalogConfig;
    baseRevision: string | undefined;
  } | null>(null);
  const [lastAppliedLabel, setLastAppliedLabel] = useState<string | null>(null);

  const envelope = query.data ?? null;
  const draft = draftState?.draft ?? envelope?.config ?? null;
  const isDirty =
    envelope !== null && draft !== null && !sameMarketplaceCatalogConfig(envelope.config, draft);

  const submitSave = (expectedRevision: string | undefined) => {
    if (draft === null || !isDirty) return;
    mutation.mutate(withExpectedRevision({ config: draft }, expectedRevision), {
      onSuccess: result => {
        setDraftState(null);
        setLastAppliedLabel(
          result.restart_required
            ? "Saved · restart required to apply"
            : "Saved · applied immediately"
        );
      },
    });
  };

  return {
    isLoading: query.isPending,
    error: query.error,
    envelope,
    draft,
    setDraft: (next: SettingsMarketplaceCatalogConfig) =>
      setDraftState(current => ({
        draft: next,
        baseRevision: current === null ? envelope?.revision : current.baseRevision,
      })),
    isDirty,
    isInvalid: draft !== null && marketplaceCatalogDraftInvalid(draft),
    isSaving: mutation.isPending,
    isSaveConflict: isSettingsStaleError(mutation.error),
    saveError: mutation.error instanceof Error ? mutation.error.message : null,
    warnings: mutation.data?.warnings,
    lastAppliedLabel,
    restart: page.restart,
    handleReset: () => {
      setDraftState(null);
      mutation.reset();
    },
    handleReloadLatest: () => {
      setDraftState(null);
      mutation.reset();
      void query.refetch();
    },
    handleReapply: () => {
      if (draft === null || !isDirty) return;
      const fallbackRevision = isSettingsStaleError(mutation.error)
        ? mutation.error.currentRevision
        : undefined;
      void query.refetch().then(result => {
        const nextRevision = result.data?.revision ?? fallbackRevision ?? envelope?.revision;
        setDraftState(current =>
          current === null ? current : { ...current, baseRevision: nextRevision }
        );
        submitSave(nextRevision);
      });
    },
    handleRetry: () => void query.refetch(),
    handleSave: () =>
      submitSave(draftState !== null ? draftState.baseRevision : envelope?.revision),
  };
}
