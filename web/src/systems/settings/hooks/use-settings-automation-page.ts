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

  const [draftOverride, setDraftOverride] = useState<AutomationConfig | null>();
  const [lastAppliedLabel, setLastAppliedLabel] = useState<string | null>(null);
  const draft = draftOverride === undefined ? (envelope?.config ?? null) : draftOverride;
  const setDraft = (update: SetStateAction<AutomationConfig | null>) => {
    setDraftOverride(current => {
      const resolved = current === undefined ? (envelope?.config ?? null) : current;
      return typeof update === "function" ? update(resolved) : update;
    });
  };

  const isDirty = envelope && draft ? !sameAutomationConfig(envelope.config, draft) : false;

  const handleReset = () => {
    if (envelope) {
      setDraft(envelope.config);
    }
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
        setDraftOverride(undefined);
        setLastAppliedLabel(
          result.restart_required
            ? "Saved · restart required to apply"
            : "Saved · applied immediately"
        );
      },
    });
  };

  const handleSave = () => {
    submitSave(envelope?.revision);
  };

  const handleReloadLatest = () => {
    setDraftOverride(undefined);
    mutation.reset();
    void query.refetch();
  };

  const handleReapply = () => {
    if (!draft) return;
    const fallbackRevision = isSettingsStaleError(mutation.error)
      ? mutation.error.currentRevision
      : undefined;
    void query.refetch().then(result => {
      submitSave(result.data?.revision ?? fallbackRevision ?? envelope?.revision);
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
