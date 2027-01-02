import { useQueryClient } from "@tanstack/react-query";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/desktop_apps";

import {
  isSettingsStaleError,
  useSettingsGeneral,
  useUpdateSettingsGeneral,
  withExpectedRevision,
} from "@/systems/settings";

import { nativeAppKeys } from "../lib/query-keys";

/** The switch for all desktop apps. It applies at once and needs no save. */
export function useNativeAppsSwitch() {
  const locale = useLocale();
  const queryClient = useQueryClient();
  const settings = useSettingsGeneral();
  const update = useUpdateSettingsGeneral();
  const section = settings.data;
  const saved = section?.config.native_apps_enabled === true;
  const pending = update.isPending ? update.variables.config?.native_apps_enabled : undefined;
  const conflict = isSettingsStaleError(update.error);

  return {
    enabled: pending ?? saved,
    isPending: update.isPending,
    isLoading: settings.isLoading,
    loadError: section ? null : settings.error,
    error: conflict
      ? m.desktop_apps_enable_conflict({}, { locale })
      : (update.error?.message ?? undefined),
    reload: () => void settings.refetch(),
    setEnabled(enabled: boolean) {
      if (!section || update.isPending) return;
      const config = { ...section.config, native_apps_enabled: enabled };
      update.mutate(withExpectedRevision({ config }, section.revision), {
        onSettled: () => void queryClient.invalidateQueries({ queryKey: nativeAppKeys.statuses() }),
      });
    },
  };
}
