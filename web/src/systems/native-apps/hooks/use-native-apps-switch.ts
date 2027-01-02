import { useQueryClient } from "@tanstack/react-query";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/desktop_apps";
import { useState } from "react";

import {
  isSettingsStaleError,
  secondsDuration,
  useSettingsGeneral,
  useUpdateSettingsGeneral,
  withExpectedRevision,
  type SettingsGeneralSection,
} from "@/systems/settings";

import { nativeAppKeys } from "../lib/query-keys";

type NativeAppsConfig = Pick<
  SettingsGeneralSection["config"],
  "native_apps_enabled" | "native_apps_operator_quiet" | "native_apps_action_timeout"
>;
type NativeAppsKey = keyof NativeAppsConfig;

/** The switch for all desktop apps and its two times. Each change applies at once, without a save. */
export function useNativeAppsSwitch() {
  const locale = useLocale();
  const queryClient = useQueryClient();
  const settings = useSettingsGeneral();
  const update = useUpdateSettingsGeneral();
  const [changed, setChanged] = useState<NativeAppsKey>("native_apps_enabled");
  const section = settings.data;
  const config = update.isPending ? update.variables.config : section?.config;
  const message = isSettingsStaleError(update.error)
    ? m.desktop_apps_enable_conflict({}, { locale })
    : update.error?.message;
  // The reason of a refused change belongs to the row that the person changed.
  const errorOf = (key: NativeAppsKey) => (changed === key ? message : undefined);

  function save(key: NativeAppsKey, change: NativeAppsConfig) {
    if (!section || update.isPending) return;
    setChanged(key);
    update.mutate(
      withExpectedRevision({ config: { ...section.config, ...change } }, section.revision),
      {
        onSettled: () => void queryClient.invalidateQueries({ queryKey: nativeAppKeys.statuses() }),
      }
    );
  }

  return {
    enabled: config?.native_apps_enabled === true,
    isPending: update.isPending,
    isLoading: settings.isLoading,
    loadError: section ? null : settings.error,
    error: errorOf("native_apps_enabled"),
    reload: () => void settings.refetch(),
    setEnabled(enabled: boolean) {
      save("native_apps_enabled", { native_apps_enabled: enabled });
    },
    quiet: {
      value: config?.native_apps_operator_quiet,
      error: errorOf("native_apps_operator_quiet"),
      onChange(seconds: number) {
        save("native_apps_operator_quiet", {
          native_apps_operator_quiet: secondsDuration(seconds),
        });
      },
    },
    timeout: {
      value: config?.native_apps_action_timeout,
      error: errorOf("native_apps_action_timeout"),
      onChange(seconds: number) {
        save("native_apps_action_timeout", {
          native_apps_action_timeout: secondsDuration(seconds),
        });
      },
    },
  };
}
