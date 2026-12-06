import { useState, type SetStateAction } from "react";

import { isSettingsStaleError, withExpectedRevision } from "../lib/revision";
import { useSettingsPage } from "./use-settings-page";

import {
  SettingsApiError,
  type SettingsAutomationSection,
  type SettingsUpdateAutomationRequest,
  useSettingsAutomation,
  useUpdateSettingsAutomation,
} from "@/systems/settings";

type AutomationConfig = SettingsAutomationSection["config"];

export function useSettingsAutomationPage() {
  const query = useSettingsAutomation();
  const mutation = useUpdateSettingsAutomation();
  const page = useSettingsPage({ currentSlug: "automation" });

  const envelope = query.data ?? null;

  const [draftState, setDraftState] = useState<{
    draft: AutomationConfig | null;
    baseRevision: string | undefined;
  }>();
  const [lastAppliedLabel, setLastAppliedLabel] = useState<string | null>(null);
  const draft = draftState === undefined ? (envelope?.config ?? null) : draftState.draft;
  const setDraft = (update: SetStateAction<AutomationConfig | null>) => {
    setDraftState(current => {
      const resolved = current === undefined ? (envelope?.config ?? null) : current.draft;
      return {
        draft: typeof update === "function" ? update(resolved) : update,
        baseRevision: current === undefined ? envelope?.revision : current.baseRevision,
      };
    });
  };

  const isDirty = envelope && draft ? !sameAutomationConfig(envelope.config, draft) : false;

  const handleReset = () => {
    setDraftState(undefined);
    mutation.reset();
  };

  const submitSave = (expectedRevision: string | undefined) => {
    if (!draft) return;
    const body: SettingsUpdateAutomationRequest = withExpectedRevision(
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

/**
 * Compares automation drafts by value. The daemon omits `timezone_inherited` when it is false and
 * a draft edit can add it in another key position, so the raw JSON of a saved draft can differ.
 */
function sameAutomationConfig(left: AutomationConfig, right: AutomationConfig): boolean {
  return (
    JSON.stringify(canonicalAutomationConfig(left)) ===
    JSON.stringify(canonicalAutomationConfig(right))
  );
}

function canonicalAutomationConfig(config: AutomationConfig) {
  return {
    enabled: config.enabled,
    timezone: config.timezone,
    timezone_inherited: Boolean(config.timezone_inherited),
    max_concurrent_jobs: config.max_concurrent_jobs,
    default_fire_limit: {
      max: config.default_fire_limit.max,
      window: config.default_fire_limit.window,
    },
  };
}
