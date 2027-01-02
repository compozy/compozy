import * as m from "@compozy/i18n/messages/settings_forms";
import { useLocale } from "@compozy/i18n/react";
import type { SetStateAction } from "react";

import {
  isSettingsStaleError,
  resolveRefetchedRevision,
  staleErrorCurrentRevision,
  withExpectedRevision,
} from "../lib/revision";
import { parsePositiveDurationMilliseconds } from "../lib/terminal-settings-duration";
import { useSettingsDraftStore } from "./use-settings-draft-store";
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
  const locale = useLocale();

  const query = useSettingsAutomation();
  const mutation = useUpdateSettingsAutomation();
  const page = useSettingsPage({ currentSlug: "automation" });

  const envelope = query.data ?? null;
  const draftStore = useSettingsDraftStore<AutomationConfig>(
    "settings-automation",
    envelope?.config ?? null,
    envelope?.revision
  );
  const draft = draftStore.draft;
  const setDraft = (update: SetStateAction<AutomationConfig | null>) => {
    draftStore.setDraft(update);
  };

  const isDirty = envelope && draft ? !sameAutomationConfig(envelope.config, draft) : false;

  const handleReset = () => {
    draftStore.resetDraft();
    mutation.reset();
  };

  const submitSave = (submittedDraft: AutomationConfig, expectedRevision: string | undefined) => {
    const body: SettingsUpdateAutomationRequest = withExpectedRevision(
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
    resetRevision: draftStore.resetRevision,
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

/**
 * Compares automation drafts by value. The daemon omits `timezone_inherited` when it is false and
 * a draft edit can add it in another key position, so the raw JSON of a saved draft can differ.
 * A duration has more than one spelling: the page writes "60s" and the daemon answers "1m0s".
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
    prechecks_enabled: config.prechecks_enabled,
    prechecks_timeout: parsePositiveDurationMilliseconds(config.prechecks_timeout ?? undefined),
    prechecks_max_concurrent: config.prechecks_max_concurrent,
    prechecks_min_interval: parsePositiveDurationMilliseconds(
      config.prechecks_min_interval ?? undefined
    ),
    prechecks_failure_threshold: config.prechecks_failure_threshold,
  };
}
