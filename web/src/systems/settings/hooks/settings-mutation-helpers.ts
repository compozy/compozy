import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_forms";
import type { QueryClient } from "@tanstack/react-query";

import { statusKeys } from "@/systems/status";

import { settingsKeys } from "../lib/query-keys";
import { settingsRestartStore } from "../stores/settings-restart-store";
import type { SettingsMutationResult } from "../types";

export function projectApprovalWarning(code: string | undefined, locale: Locale) {
  switch (code) {
    case "project_declaration_approval_failed":
      return m.settings_forms_project_approval_failed({}, { locale });
    case "project_hook_publication_failed":
      return m.settings_forms_project_hook_publication_failed({}, { locale });
    default:
      return undefined;
  }
}

export function settingsWarnings(result: SettingsMutationResult | undefined, locale: Locale) {
  return result?.warnings?.map(
    (warning, index) => projectApprovalWarning(result.warning_codes?.[index], locale) ?? warning
  );
}

export function recordSettingsMutation(result: SettingsMutationResult) {
  settingsRestartStore.trigger.settingsMutationRecorded({
    mutation: {
      section: result.section,
      restartRequired: Boolean(result.restart_required),
      restartScope: result.restart_scope,
      warnings: settingsWarnings(result, getLocale()) ?? [],
      lifecycle: result.lifecycle,
      nextAction: result.next_action,
      applyRecordId: result.apply_record_id,
      activeGeneration: result.active_generation,
      completedAt: new Date().toISOString(),
    },
  });
}

export function invalidateSettingsApplyRecords(queryClient: QueryClient) {
  return Promise.all([
    queryClient.invalidateQueries({ queryKey: settingsKeys.applyRoot() }),
    queryClient.invalidateQueries({ queryKey: statusKeys.current() }),
  ]);
}
