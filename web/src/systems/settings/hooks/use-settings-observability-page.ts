import { useState, type SetStateAction } from "react";

import { isSettingsStaleError, withExpectedRevision } from "../lib/revision";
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
  const query = useSettingsObservability();
  const mutation = useUpdateSettingsObservability();
  const page = useSettingsPage({ currentSlug: "observability" });

  const envelope = query.data ?? null;

  const [draftState, setDraftState] = useState<{
    draft: ObservabilityConfig | null;
    baseRevision: string | undefined;
  }>();
  const [lastAppliedLabel, setLastAppliedLabel] = useState<string | null>(null);
  const draft = draftState === undefined ? (envelope?.config ?? null) : draftState.draft;
  const setDraft = (update: SetStateAction<ObservabilityConfig | null>) => {
    setDraftState(current => {
      const resolved = current === undefined ? (envelope?.config ?? null) : current.draft;
      return {
        draft: typeof update === "function" ? update(resolved) : update,
        baseRevision: current === undefined ? envelope?.revision : current.baseRevision,
      };
    });
  };

  const isDirty =
    envelope && draft ? JSON.stringify(envelope.config) !== JSON.stringify(draft) : false;

  const handleReset = () => {
    setDraftState(undefined);
    mutation.reset();
  };

  const submitSave = (expectedRevision: string | undefined) => {
    if (!draft) return;
    const body: SettingsUpdateObservabilityRequest = withExpectedRevision(
      { config: draft },
      expectedRevision
    );
    mutation.mutate(body, {
      onSuccess: result => {
        setDraftState(undefined);
        setLastAppliedLabel(
          result.restart_required
            ? "Saved · restart required to apply"
            : "Saved · applied immediately"
        );
      },
    });
  };

  const handleSave = () => {
    submitSave(draftState !== undefined ? draftState.baseRevision : envelope?.revision);
  };

  const handleReloadLatest = () => {
    setDraftState(undefined);
    mutation.reset();
    void query.refetch();
  };

  const handleReapply = () => {
    if (!draft) return;
    const fallbackRevision = isSettingsStaleError(mutation.error)
      ? mutation.error.currentRevision
      : undefined;
    void query.refetch().then(result => {
      const nextRevision = result.data?.revision ?? fallbackRevision ?? envelope?.revision;
      setDraftState(current =>
        current === undefined ? current : { ...current, baseRevision: nextRevision }
      );
      submitSave(nextRevision);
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
    lastAppliedLabel,
    handleRetry,
    restart: page.restart,
  };
}
