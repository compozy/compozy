import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/settings_forms";
import { useWindowQuery } from "@/hooks/use-window-query";
import { agentKeys } from "@/systems/agent";
import { settingsAlwaysOnOptions } from "../lib/query-options";
import { updateAlwaysOnSettings } from "../adapters/settings-always-on-api";
import {
  alwaysOnPatch,
  alwaysOnDraft,
  draftValues,
  type AlwaysOnPanel,
} from "../lib/always-on-settings";
import { isSettingsStaleError, withExpectedRevision } from "../lib/revision";
import { useSettingsDraftStore } from "./use-settings-draft-store";
import { useSettingsSaveBarState } from "./use-settings-save-bar-state";
import {
  recordSettingsMutation,
  invalidateSettingsApplyRecords,
  settingsWarnings,
} from "./settings-mutation-helpers";

export function useAlwaysOnSettings(panel: AlwaysOnPanel) {
  const locale = useLocale();
  const client = useQueryClient();
  const options = settingsAlwaysOnOptions();
  const query = useWindowQuery(options);
  const section = query.data;
  const baseline = section ? alwaysOnDraft(section.config, locale) : null;
  const form = useSettingsDraftStore("always-on-" + panel, baseline, section?.revision);
  const mutation = useMutation({
    mutationFn: updateAlwaysOnSettings,
    onSuccess: recordSettingsMutation,
    onSettled: () =>
      Promise.all([
        client.invalidateQueries({ queryKey: options.queryKey }),
        invalidateSettingsApplyRecords(client),
        ...(panel === "agents"
          ? [client.invalidateQueries({ queryKey: agentKeys.instanceLists() })]
          : []),
      ]),
  });
  const draft = form.draft;
  const { errors } = draft ? alwaysOnPatch(panel, draft, locale) : { errors: {} };
  const dirty =
    form.hasDraft && JSON.stringify(draftValues(draft)) !== JSON.stringify(draftValues(baseline));
  const invalid = Object.keys(errors).length > 0;
  const saveState = useSettingsSaveBarState({
    isDirty: dirty,
    isInvalid: invalid,
    isSaving: mutation.isPending,
    isConflict: isSettingsStaleError(mutation.error),
    error: mutation.error?.message,
    warnings: settingsWarnings(mutation.data, locale),
    lastAppliedLabel: form.lastAppliedLabel,
  });
  function reset() {
    form.resetDraft();
    mutation.reset();
  }
  function submit(revision: string | undefined) {
    const submitted = form.readDirtyDraft();
    if (!submitted || !dirty || mutation.isPending) return;
    const patch = alwaysOnPatch(panel, submitted, locale);
    if (Object.keys(patch.errors).length) return;
    mutation.mutate(withExpectedRevision({ config: patch.config }, revision), {
      onSuccess: result =>
        form.markSaved(
          submitted,
          result.revision,
          result.restart_required
            ? m.settings_forms_saved_restart_required_to_apply({}, { locale })
            : m.settings_forms_saved_applied_immediately({}, { locale })
        ),
    });
  }
  const save = () => submit(form.readBaseRevision());
  function reapply() {
    const clicked = form.readDraftVersion();
    void query.refetch().then(result => {
      if (
        !result.isError &&
        result.data?.revision &&
        form.isScopeActive() &&
        clicked === form.readDraftVersion()
      ) {
        form.pinBaseRevision(result.data.revision);
        submit(result.data.revision);
      }
    });
  }
  return {
    draft,
    config: section?.config,
    errors,
    loading: query.isLoading,
    reapply,
    setDraft: form.setDraft,
    saveState,
    save,
    reset,
    reload: () => {
      reset();
      void query.refetch();
    },
  };
}
