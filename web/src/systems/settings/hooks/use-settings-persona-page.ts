import { useQuery } from "@tanstack/react-query";
import { useState, type SetStateAction } from "react";

import { useProfileReadScope } from "@/systems/profiles";

import { SettingsApiError } from "../adapters/settings-api";
import { isSettingsStaleError, withExpectedRevision } from "../lib/revision";
import { settingsPersonaFilterForProfile, settingsPersonaOptions } from "../lib/query-options";
import type { SettingsPersonaFilter, SettingsPersonaSection } from "../types";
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
  const query = useQuery(settingsPersonaOptions(filter));
  const envelope = query.data ?? null;
  const [draftState, setDraftState] = useState<{
    draft: PersonaConfig | null;
    baseRevision: string | undefined;
    filterKey: string;
  }>({ draft: null, baseRevision: undefined, filterKey });
  const sameFilterDraft = draftState.filterKey === filterKey;
  const draft = sameFilterDraft
    ? (draftState.draft ?? envelope?.config ?? null)
    : (envelope?.config ?? null);
  const draftBaseRevision =
    sameFilterDraft && draftState.draft !== null ? draftState.baseRevision : envelope?.revision;
  const setDraft = (update: SetStateAction<PersonaConfig | null>) => {
    setDraftState(current => {
      const sameFilter = current.filterKey === filterKey;
      const hasDraft = sameFilter && current.draft !== null;
      const currentDraft = hasDraft ? current.draft : (envelope?.config ?? null);
      const nextDraft = typeof update === "function" ? update(currentDraft) : update;
      return {
        draft: nextDraft,
        baseRevision:
          nextDraft === null ? undefined : hasDraft ? current.baseRevision : envelope?.revision,
        filterKey,
      };
    });
  };
  const mutation = useUpdateSettingsPersona();
  const mutationHere =
    mutation.variables !== undefined && profileFilterKey(mutation.variables.filter) === filterKey;
  const pendingHere = mutation.isPending && mutationHere;
  const isDirty =
    envelope !== null && draft !== null
      ? JSON.stringify(envelope.config) !== JSON.stringify(draft)
      : false;

  const submitSave = (expectedRevision: string | undefined) => {
    if (draft === null || pendingHere) return;
    const submitted = draft;
    mutation.mutate(
      {
        body: withExpectedRevision({ config: submitted }, expectedRevision),
        filter,
      },
      {
        onSuccess: () => {
          setDraftState(current =>
            current.filterKey === filterKey && current.draft === submitted
              ? { draft: null, baseRevision: undefined, filterKey }
              : current
          );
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
      setDraftState({ draft: null, baseRevision: undefined, filterKey });
      mutation.reset();
    },
    handleReloadLatest: () => {
      setDraftState({ draft: null, baseRevision: undefined, filterKey });
      mutation.reset();
      void query.refetch();
    },
    handleReapply: () => {
      if (draft === null || pendingHere) return;
      const fallbackRevision =
        mutationHere && isSettingsStaleError(mutation.error)
          ? mutation.error.currentRevision
          : undefined;
      void query.refetch().then(result => {
        const nextRevision = result.data?.revision ?? fallbackRevision ?? envelope?.revision;
        setDraftState(current =>
          current.filterKey === filterKey && current.draft !== null
            ? { ...current, baseRevision: nextRevision }
            : current
        );
        submitSave(nextRevision);
      });
    },
    handleSave: () => submitSave(draftBaseRevision),
    handleRetry: () => {
      void query.refetch();
    },
  };
}
