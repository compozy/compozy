import { useState } from "react";

import { isSettingsStaleError, withExpectedRevision } from "../lib/revision";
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
  const [draftState, setDraftState] = useState<{
    draft: PolicyConfig;
    baseRevision: string | undefined;
  }>();
  const draft = draftState?.draft ?? (envelope ? clonePolicy(envelope.config) : null);
  const isPolicyDirty = Boolean(envelope && draft && !samePolicy(envelope.config, draft));
  const submitSavePolicy = (expectedRevision: string | undefined) => {
    if (!draft) return;
    const body: SettingsUpdateHooksExtensionsRequest = withExpectedRevision(
      { config: draft },
      expectedRevision
    );
    mutation.mutate(body, {
      onSuccess: () => setDraftState(undefined),
    });
  };
  const handleSavePolicy = () => {
    submitSavePolicy(draftState !== undefined ? draftState.baseRevision : envelope?.revision);
  };
  const handleReloadPolicy = () => {
    setDraftState(undefined);
    mutation.reset();
    void query.refetch();
  };
  const handleReapplyPolicy = () => {
    if (!draft) return;
    const fallbackRevision = isSettingsStaleError(mutation.error)
      ? mutation.error.currentRevision
      : undefined;
    void query.refetch().then(result => {
      const nextRevision = result.data?.revision ?? fallbackRevision ?? envelope?.revision;
      setDraftState(current =>
        current === undefined ? current : { ...current, baseRevision: nextRevision }
      );
      submitSavePolicy(nextRevision);
    });
  };
  return {
    canMutatePolicy: envelope?.transport_parity?.settings_http !== false,
    draft,
    envelope,
    error: query.error,
    handleResetPolicy: () => {
      setDraftState(undefined);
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
      setDraftState(current => ({
        draft: updater(current?.draft ?? draft),
        baseRevision: current === undefined ? envelope?.revision : current.baseRevision,
      }));
    },
  };
}
