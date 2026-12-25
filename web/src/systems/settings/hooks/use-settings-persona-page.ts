import { useWindowQuery } from "@/hooks/use-window-query";
import type { SetStateAction } from "react";

import { useProfileReadScope } from "@/systems/profiles";

import { SettingsApiError } from "../adapters/settings-api";
import {
  isSettingsStaleError,
  resolveRefetchedRevision,
  staleErrorCurrentRevision,
  withExpectedRevision,
} from "../lib/revision";
import { settingsPersonaFilterForProfile, settingsPersonaOptions } from "../lib/query-options";
import type { SettingsPersonaFilter, SettingsPersonaSection } from "../types";
import { useSettingsDraftStore } from "./use-settings-draft-store";
import { useSettingsPage } from "./use-settings-page";
import { useUpdateSettingsPersona } from "./use-settings-mutations";

type PersonaConfig = SettingsPersonaSection["config"];

function profileFilterKey(filter: SettingsPersonaFilter): string {
  return `${filter.scope ?? ""}:${filter.workspace_id ?? ""}:${filter.profile ?? ""}`;
}

export function useSettingsPersonaPage() {
  const profile = useProfileReadScope();
  const page = useSettingsPage({ currentSlug: "general" });
  const filter = settingsPersonaFilterForProfile(profile.destination);
  const filterKey = profileFilterKey(filter);
  const query = useWindowQuery(settingsPersonaOptions(filter));
  const envelope = query.data ?? null;
  const draftStore = useSettingsDraftStore<PersonaConfig>(
    filterKey,
    envelope?.config ?? null,
    envelope?.revision
  );
  const draft = draftStore.draft;
  const setDraft = (update: SetStateAction<PersonaConfig | null>) => {
    draftStore.setDraft(update);
  };
  const mutation = useUpdateSettingsPersona();
  const mutationHere =
    mutation.variables !== undefined && profileFilterKey(mutation.variables.filter) === filterKey;
  const pendingHere = mutation.isPending && mutationHere;
  const isDirty =
    envelope !== null && draft !== null
      ? JSON.stringify(envelope.config) !== JSON.stringify(draft)
      : false;

  const submitSave = (submitted: PersonaConfig, expectedRevision: string | undefined) => {
    if (pendingHere) return;
    mutation.mutate(
      {
        body: withExpectedRevision({ config: submitted }, expectedRevision),
        filter,
      },
      {
        onSuccess: result => {
          draftStore.markSaved(submitted, result.revision);
        },
      }
    );
  };

  return {
    envelope,
    draft,
    setDraft,
    profileName: profile.destination,
    isLoading: query.isLoading,
    error: query.error instanceof Error ? query.error : null,
    isDirty,
    isSaving: pendingHere,
    isSaveConflict: mutationHere && isSettingsStaleError(mutation.error),
    saveError:
      mutationHere && mutation.error instanceof SettingsApiError
        ? mutation.error.message
        : mutationHere && mutation.error instanceof Error
          ? mutation.error.message
          : null,
    warnings: mutationHere ? mutation.data?.warnings : undefined,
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
      if (pendingHere || clickedDraft === null) return;
      const clickedVersion = draftStore.readDraftVersion();
      const fallbackRevision = mutationHere ? staleErrorCurrentRevision(mutation.error) : undefined;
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
    handleSave: () => {
      const currentDraft = draftStore.readDraft();
      if (currentDraft === null) return;
      submitSave(currentDraft, draftStore.readBaseRevision());
    },
    handleRetry: () => {
      void query.refetch();
    },
  };
}
