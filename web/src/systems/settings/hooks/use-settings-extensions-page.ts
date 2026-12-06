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
  type SettingsHooksExtensionsSection,
  type SettingsUpdateHooksExtensionsRequest,
  useSettingsHooksExtensions,
  useUpdateSettingsHooksExtensions,
} from "@/systems/settings";

type PolicyConfig = SettingsHooksExtensionsSection["config"];

function clonePolicy(config: PolicyConfig): PolicyConfig {
  return {
    dev: { ...config.dev },
    resources: {
      ...config.resources,
      allowed_kinds: [...(config.resources.allowed_kinds ?? [])],
      operator_write_rate_limit: { ...config.resources.operator_write_rate_limit },
      snapshot_rate_limit: { ...config.resources.snapshot_rate_limit },
    },
    sources: {
      git: { ...config.sources.git },
      github: { ...config.sources.github },
    },
    trust: { ...config.trust },
  };
}

function samePolicy(a: PolicyConfig, b: PolicyConfig): boolean {
  return (
    a.trust.allow_unverified === b.trust.allow_unverified &&
    a.sources.github.enabled === b.sources.github.enabled &&
    a.sources.github.base_url === b.sources.github.base_url &&
    a.sources.git.enabled === b.sources.git.enabled
  );
}

function errorMessage(error: unknown): string | null {
  if (error instanceof SettingsApiError || error instanceof Error) return error.message;
  return null;
}

export function useSettingsExtensionsPage() {
  const query = useSettingsHooksExtensions();
  const mutation = useUpdateSettingsHooksExtensions();
  const page = useSettingsPage({ currentSlug: "extensions" });
  const envelope = query.data ?? null;
  const fallbackDraft = envelope ? clonePolicy(envelope.config) : null;
  const draftStore = useSettingsDraftStore<PolicyConfig>(
    "settings-extensions",
    fallbackDraft,
    envelope?.revision
  );
  const draft = draftStore.draft;
  const isPolicyDirty = Boolean(envelope && draft && !samePolicy(envelope.config, draft));
  const submitSavePolicy = (submittedDraft: PolicyConfig, expectedRevision: string | undefined) => {
    const body: SettingsUpdateHooksExtensionsRequest = withExpectedRevision(
      { config: submittedDraft },
      expectedRevision
    );
    mutation.mutate(body, {
      onSuccess: result => {
        draftStore.markSaved(submittedDraft, result.revision);
      },
    });
  };
  const handleSavePolicy = () => {
    const currentDraft = draftStore.readDraft();
    if (!currentDraft) return;
    submitSavePolicy(currentDraft, draftStore.readBaseRevision());
  };
  const handleReloadPolicy = () => {
    draftStore.resetDraft();
    mutation.reset();
    void query.refetch();
  };
  const handleReapplyPolicy = () => {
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
      submitSavePolicy(latestDraft, nextRevision);
    });
  };
  return {
    canMutatePolicy: envelope?.transport_parity?.settings_http !== false,
    draft,
    envelope,
    error: query.error,
    handleResetPolicy: () => {
      draftStore.resetDraft();
      mutation.reset();
    },
    handleReloadPolicy,
    handleReapplyPolicy,
    handleRetry: () => void query.refetch(),
    handleSavePolicy,
    isLoading: query.isLoading,
    isPolicyDirty,
    isPolicyConflict: isSettingsStaleError(mutation.error),
    isSavingPolicy: mutation.isPending,
    policyWarnings: mutation.data?.warnings,
    restart: page.restart,
    savePolicyError: errorMessage(mutation.error),
    updatePolicyDraft: (updater: (current: PolicyConfig) => PolicyConfig) => {
      if (!draft) return;
      draftStore.setDraft(current => updater(current ?? draft));
    },
  };
}
